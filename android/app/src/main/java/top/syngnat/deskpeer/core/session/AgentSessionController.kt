package top.syngnat.deskpeer.core.session

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.flow.updateAndGet
import kotlinx.serialization.decodeFromString
import top.syngnat.deskpeer.core.model.AgentApprovalRequest
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.model.AgentHostEntry
import top.syngnat.deskpeer.core.model.AgentManagePayload
import top.syngnat.deskpeer.core.model.AgentMessage
import top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem
import top.syngnat.deskpeer.core.model.AgentReviewFinding
import top.syngnat.deskpeer.core.model.TerminalMessage
import top.syngnat.deskpeer.core.model.Wire
import java.security.MessageDigest
import kotlin.math.min

internal class AgentSessionController(
    private val isClosed: () -> Boolean,
    private val isChannelOpen: () -> Boolean = { !isClosed() },
    private val sendRaw: (ByteArray) -> Boolean,
    private val postDelayedMain: (Long, () -> Unit) -> Unit,
    initialSnapshot: AgentSessionSnapshot? = null,
    private val genericErrorMessage: () -> String = { "AI Agent error." },
    private val channelClosedErrorMessage: () -> String = { "Agent channel is not ready." },
    private val promptTooLargeErrorMessage: () -> String = { "Message exceeds the single-frame limit (58 KB)." },
    private val workspaceRequiredErrorMessage: () -> String = { "Select an allowed workspace directory first." },
    private val agentUnavailableErrorMessage: () -> String = { "Selected AI Agent is not available." },
    private val attachmentTooLargeErrorMessage: () -> String = { "Attachment exceeds the 20 MB limit." },
    private val attachmentLimitErrorMessage: () -> String = { "You can attach up to 8 files per message." },
    private val attachmentsUploadingErrorMessage: () -> String = { "Wait for attachments to finish uploading before sending." },
    private val agentBufferedAmount: () -> Long = { 0L },
    private val resolveErrorCode: (String?) -> String? = { null },
    private val onApprovalRequested: ((AgentApprovalRequest) -> Unit)? = null,
) {
    private val lock = Any()
    private val stateFlow = MutableStateFlow(AgentStreamReducer.fromSnapshot(initialSnapshot))
    val state: StateFlow<AgentSessionState> = stateFlow

    private val terminalScreen = TerminalScreen(initialCols = 80, initialRows = 28)
    private var ptyCols = 80
    private var ptyRows = 28
    private var ptyOpenedCols = 80
    private var ptyOpenedRows = 28
    private var ptyOpenActive = false
    private var ptyOpening = false
    private var ptyReady = false
    private var activePtyRequestId: String? = null
    private var ptyOpenedAgentId: String = ""
    private var ptyOpenedCwd: String = ""
    private var ptyOpenedConvId: String = ""
    private var ptyGeneration = 0L
    private var ptyPublishScheduledGen = -1L

    private var catalogRequested = false
    private var pendingCatalogRequestId: String? = null
    private var pendingListDirsRequestId: String? = null
    private var pendingHostBrowseRequestId: String? = null
    private var pendingHistoryLoadRequestId: String? = null
    private var pendingAddRootRequestId: String? = null
    private var pendingAddRootPath: String? = null
    private val cancelledUploadIds = HashSet<String>()
    private val artifactAssembler = AgentArtifactAssembler()
    private var lastSnapshotRequestId: String? = null

    fun exportSnapshot(): AgentSessionSnapshot = AgentStreamReducer.toSnapshot(stateFlow.value)

    fun clearError() {
        stateFlow.update { it.copy(error = null) }
    }

    fun onChannelOpen() {
        if (isClosed() || !isChannelOpen()) return
        val catalogReqId = synchronized(lock) {
            if (!stateFlow.value.catalogLoaded && !catalogRequested) {
                val id = Wire.newId()
                catalogRequested = true
                pendingCatalogRequestId = id
                id
            } else {
                null
            }
        }
        if (catalogReqId != null) {
            stateFlow.update { it.copy(catalogLoading = true, catalogError = null) }
            val sent = sendMessage(AgentMessage(type = Wire.AGENT_MSG_CATALOG, requestId = catalogReqId))
            if (!sent) {
                synchronized(lock) {
                    if (pendingCatalogRequestId == catalogReqId) {
                        catalogRequested = false
                        pendingCatalogRequestId = null
                    }
                }
                val err = channelClosedErrorMessage()
                stateFlow.update {
                    it.copy(
                        catalogLoading = false,
                        catalogError = if (!it.catalogLoaded) err else it.catalogError,
                        error = err,
                    )
                }
            }
        }
        val cur = stateFlow.value
        val shouldOpenPty = synchronized(lock) {
            cur.catalogLoaded &&
                cur.interactionMode == AgentInteractionMode.PTY &&
                cur.hasSelectableAgent &&
                cur.selectedCwd.isNotBlank() &&
                !ptyOpenActive
        }
        if (shouldOpenPty) {
            openPtyInternal(cur)
        }
        if (cur.catalogLoaded) {
            if (cur.supportsTasks && cur.activeTaskId.isNotBlank()) {
                subscribeTask(cur.activeTaskId, cur.lastTaskSeq)
            } else if (cur.conversationId.isNotBlank() && cur.activeTaskId.isBlank() && !cur.isRunning) {
                reloadActiveConversationHistory(cur)
            }
        }
    }

    fun onChannelClosed() {
        synchronized(lock) {
            ptyOpenActive = false
            ptyOpening = false
            ptyReady = false
            activePtyRequestId = null
            ptyOpenedAgentId = ""
            ptyOpenedCwd = ""
            ptyOpenedConvId = ""
            ptyGeneration++
            ptyPublishScheduledGen = -1L
            catalogRequested = false
            pendingCatalogRequestId = null
            pendingListDirsRequestId = null
            pendingHostBrowseRequestId = null
            pendingHistoryLoadRequestId = null
            pendingAddRootRequestId = null
            pendingAddRootPath = null
            lastSnapshotRequestId = null
            artifactAssembler.clear()
        }
        val err = channelClosedErrorMessage()
        stateFlow.update { AgentStreamReducer.onChannelClosed(it, err) }
    }

    fun onSendFailed(payload: ByteArray, channelClosed: Boolean) {
        if (channelClosed) {
            onChannelClosed()
        }
        val err = channelClosedErrorMessage()
        val msg = runCatching {
            Wire.json.decodeFromString<AgentMessage>(String(payload, Charsets.UTF_8))
        }.getOrNull()
        when (msg?.type?.trim()?.lowercase()) {
            Wire.AGENT_MSG_RUN -> {
                val failedRunId = msg.runId
                stateFlow.update { curState ->
                    curState.copy(
                        messages = if (!failedRunId.isNullOrBlank()) {
                            curState.messages.filterNot { it.runId == failedRunId }
                        } else {
                            curState.messages
                        },
                        activeRunId = if (curState.activeRunId == failedRunId) null else curState.activeRunId,
                        error = err,
                    )
                }
            }
            Wire.AGENT_MSG_CATALOG -> {
                synchronized(lock) {
                    if (msg.requestId == null || msg.requestId == pendingCatalogRequestId) {
                        catalogRequested = false
                        pendingCatalogRequestId = null
                    }
                }
                stateFlow.update {
                    it.copy(
                        catalogLoading = false,
                        catalogError = if (!it.catalogLoaded) err else it.catalogError,
                        error = err,
                    )
                }
            }
            Wire.AGENT_MSG_LIST_DIRS -> {
                synchronized(lock) {
                    if (msg.requestId == null || msg.requestId == pendingListDirsRequestId) {
                        pendingListDirsRequestId = null
                    }
                }
                stateFlow.update { it.copy(dirsLoading = false, error = err) }
            }
            Wire.AGENT_MSG_HOST_BROWSE -> {
                synchronized(lock) {
                    if (msg.requestId == null || msg.requestId == pendingHostBrowseRequestId) {
                        pendingHostBrowseRequestId = null
                    }
                }
                stateFlow.update { it.copy(hostBrowseLoading = false, hostBrowseError = err) }
            }
            Wire.AGENT_MSG_ATTACH_HOST_FILE -> {
                val failedUploadId = msg.uploadId
                stateFlow.update { st ->
                    st.copy(
                        pendingAttachments = if (!failedUploadId.isNullOrBlank()) {
                            st.pendingAttachments.filterNot { it.id == failedUploadId }
                        } else {
                            st.pendingAttachments
                        },
                        hostBrowseError = err,
                    )
                }
            }
            Wire.AGENT_MSG_ADD_ROOT -> {
                synchronized(lock) {
                    if (msg.requestId == null || msg.requestId == pendingAddRootRequestId) {
                        pendingAddRootRequestId = null
                        pendingAddRootPath = null
                    }
                }
                stateFlow.update { it.copy(addingRootPath = null, error = err) }
            }
            Wire.AGENT_MSG_PTY_OPEN -> {
                synchronized(lock) {
                    if (msg.requestId == null || msg.requestId == activePtyRequestId) {
                        ptyOpenActive = false
                        ptyOpening = false
                        ptyReady = false
                        activePtyRequestId = null
                        ptyGeneration++
                        ptyPublishScheduledGen = -1L
                    }
                }
                stateFlow.update { it.copy(ptyOpening = false, ptyReady = false, error = err) }
            }
            Wire.AGENT_MSG_UPLOAD_START,
            Wire.AGENT_MSG_UPLOAD_CHUNK,
            Wire.AGENT_MSG_UPLOAD_FINISH,
            -> {
                val failedUploadId = msg.uploadId
                if (!failedUploadId.isNullOrBlank()) {
                    stateFlow.update { AgentStreamReducer.onAttachmentUploadFailed(it, failedUploadId, err) }
                } else {
                    stateFlow.update { it.copy(error = err) }
                }
            }
            else -> {
                stateFlow.update { it.copy(error = err) }
            }
        }
    }

    fun refreshCatalog(): Boolean {
        if (isClosed()) return false
        if (!isChannelOpen()) {
            val err = channelClosedErrorMessage()
            stateFlow.update {
                it.copy(
                    catalogLoading = false,
                    catalogError = if (!it.catalogLoaded) err else it.catalogError,
                    error = err,
                )
            }
            return false
        }
        val reqId = Wire.newId()
        synchronized(lock) {
            catalogRequested = true
            pendingCatalogRequestId = reqId
        }
        stateFlow.update { it.copy(catalogLoading = true, catalogError = null, error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_CATALOG,
                requestId = reqId,
                refresh = true,
            ),
        )
        if (!sent) {
            synchronized(lock) {
                if (pendingCatalogRequestId == reqId) {
                    catalogRequested = false
                    pendingCatalogRequestId = null
                }
            }
            val err = channelClosedErrorMessage()
            stateFlow.update {
                it.copy(
                    catalogLoading = false,
                    catalogError = if (!it.catalogLoaded) err else it.catalogError,
                    error = err,
                )
            }
            return false
        }
        return true
    }

    fun addAgentRoot(path: String): Boolean {
        if (isClosed()) return false
        val trimmed = path.trim()
        if (trimmed.isEmpty() || !stateFlow.value.canManageRoots) return false
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(addingRootPath = null, error = channelClosedErrorMessage()) }
            return false
        }
        val reqId = Wire.newId()
        synchronized(lock) {
            pendingAddRootRequestId = reqId
            pendingAddRootPath = trimmed
        }
        stateFlow.update { it.copy(addingRootPath = trimmed, error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_ADD_ROOT,
                requestId = reqId,
                cwd = trimmed,
            ),
        )
        if (!sent) {
            synchronized(lock) {
                if (pendingAddRootRequestId == reqId) {
                    pendingAddRootRequestId = null
                    pendingAddRootPath = null
                }
            }
            stateFlow.update { it.copy(addingRootPath = null, error = channelClosedErrorMessage()) }
            return false
        }
        return true
    }

    fun handleRawMessage(raw: String) {
        if (isClosed()) return
        if (raw.toByteArray(Charsets.UTF_8).size > Wire.AGENT_MAX_MESSAGE_BYTES) return
        val msg = runCatching {
            Wire.json.decodeFromString<AgentMessage>(raw)
        }.getOrNull() ?: return

        when (msg.type.trim().lowercase()) {
            Wire.AGENT_MSG_PTY_OUTPUT -> {
                val bytes = runCatching { AgentMessage.decodePtyData(msg.data) }.getOrNull() ?: return
                if (bytes.isEmpty()) return
                val gen = synchronized(lock) {
                    val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
                    val reqMatches = incomingReq == null || activePtyRequestId == null || incomingReq == activePtyRequestId
                    if (ptyOpenActive && ptyReady && !ptyOpening && reqMatches) ptyGeneration else -1L
                }
                if (gen < 0L) return
                terminalScreen.write(bytes)
                schedulePtySnapshotPublish(gen)
            }
            Wire.AGENT_MSG_PTY_READY -> {
                val deferredResize: Pair<Int, Int>? = synchronized(lock) {
                    if (!ptyOpenActive) return
                    val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
                    if (incomingReq != null && activePtyRequestId != null && incomingReq != activePtyRequestId) {
                        return
                    }
                    ptyOpening = false
                    ptyReady = true
                    val readyCols = msg.cols?.takeIf { it > 0 } ?: ptyOpenedCols
                    val readyRows = msg.rows?.takeIf { it > 0 } ?: ptyOpenedRows
                    if (ptyCols != readyCols || ptyRows != readyRows) {
                        ptyCols to ptyRows
                    } else {
                        null
                    }
                }
                stateFlow.update {
                    AgentStreamReducer.reduce(it, msg, genericErrorMessage(), resolveErrorCode)
                }
                if (deferredResize != null && isChannelOpen()) {
                    sendMessage(
                        AgentMessage(
                            type = Wire.AGENT_MSG_PTY_RESIZE,
                            cols = deferredResize.first,
                            rows = deferredResize.second,
                        ),
                    )
                }
            }
            Wire.AGENT_MSG_PTY_EXIT -> {
                val accepted = synchronized(lock) {
                    if (!ptyOpenActive) {
                        false
                    } else {
                        val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
                        if (incomingReq != null && activePtyRequestId != null && incomingReq != activePtyRequestId) {
                            false
                        } else {
                            ptyOpenActive = false
                            ptyOpening = false
                            ptyReady = false
                            activePtyRequestId = null
                            ptyGeneration++
                            ptyPublishScheduledGen = -1L
                            true
                        }
                    }
                }
                if (!accepted) return
                val snap = terminalScreen.snapshot()
                stateFlow.update { cur ->
                    AgentStreamReducer.reduce(cur, msg, genericErrorMessage(), resolveErrorCode).copy(
                        ptyLines = snap.lines,
                        ptyTitle = snap.title,
                        ptyAppCursorKeys = false,
                    )
                }
            }
            Wire.AGENT_MSG_CATALOG -> {
                val prev = stateFlow.value
                val addedRoot = synchronized(lock) {
                    catalogRequested = false
                    pendingCatalogRequestId = null
                    val pendingPath = pendingAddRootPath
                    val pendingReq = pendingAddRootRequestId
                    val roots = msg.catalog?.allowedRoots.orEmpty()
                    val resolvedRoot = matchAuthorizedRoot(
                        prevRoots = prev.allowedRoots,
                        nextRoots = roots,
                        requestedPath = pendingPath,
                    )
                    val matched = pendingPath != null && (
                        (!msg.requestId.isNullOrBlank() && msg.requestId == pendingReq) ||
                            resolvedRoot != null
                        )
                    if (matched) {
                        pendingAddRootRequestId = null
                        pendingAddRootPath = null
                        resolvedRoot ?: pendingPath
                    } else {
                        null
                    }
                }
                val next = stateFlow.updateAndGet {
                    AgentStreamReducer.reduce(
                        state = it,
                        message = msg,
                        defaultErrorMessage = genericErrorMessage(),
                        resolveErrorCode = resolveErrorCode,
                        preferredAddedRoot = addedRoot,
                    )
                }
                if (next.interactionMode == AgentInteractionMode.PTY) {
                    val contextChanged = (prev.selectedAgentId.isNotBlank() && prev.selectedAgentId != next.selectedAgentId) ||
                        (prev.selectedCwd.isNotBlank() && !pathsEqual(prev.selectedCwd, next.selectedCwd))
                    if (contextChanged) {
                        resetAndClosePtyState()
                    }
                    if (next.hasSelectableAgent && next.selectedCwd.isNotBlank()) {
                        val shouldOpen = synchronized(lock) { !ptyOpenActive }
                        if (shouldOpen && isChannelOpen()) {
                            openPtyInternal(next)
                        }
                    }
                }
                if (next.supportsTasks && next.activeTaskId.isNotBlank() && prev.activeTaskId == next.activeTaskId) {
                    subscribeTask(next.activeTaskId, next.lastTaskSeq)
                } else if (next.conversationId.isNotBlank() && next.activeTaskId.isBlank() && !next.isRunning) {
                    reloadActiveConversationHistory(next)
                }
            }
            Wire.AGENT_MSG_DIRS -> {
                val accepted = synchronized(lock) {
                    val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
                    val expectedReq = pendingListDirsRequestId
                    if (expectedReq != null && incomingReq != null && incomingReq != expectedReq) {
                        false
                    } else {
                        if (expectedReq != null && (incomingReq == null || incomingReq == expectedReq)) {
                            pendingListDirsRequestId = null
                        }
                        true
                    }
                }
                if (!accepted) return
                val next = stateFlow.updateAndGet {
                    AgentStreamReducer.reduce(it, msg, genericErrorMessage(), resolveErrorCode)
                }
                if (!next.externalInProgress && !next.isRunning && next.queuedPrompts.isNotEmpty()) {
                    drainNextQueuedOrSteerPrompt(wasCancelled = false)
                }
            }
            Wire.AGENT_MSG_HOST_BROWSE_RESULT -> {
                val accepted = synchronized(lock) {
                    val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
                    val expectedReq = pendingHostBrowseRequestId
                    if (expectedReq != null && incomingReq != null && incomingReq != expectedReq) {
                        false
                    } else {
                        if (expectedReq != null && (incomingReq == null || incomingReq == expectedReq)) {
                            pendingHostBrowseRequestId = null
                        }
                        true
                    }
                }
                if (!accepted) return
                val next = stateFlow.updateAndGet {
                    AgentStreamReducer.reduce(it, msg, genericErrorMessage(), resolveErrorCode)
                }
                if (!next.externalInProgress && !next.isRunning && next.queuedPrompts.isNotEmpty()) {
                    drainNextQueuedOrSteerPrompt(wasCancelled = false)
                }
            }
            Wire.AGENT_MSG_HISTORY_MESSAGES -> {
                val accepted = synchronized(lock) {
                    val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
                    val expectedReq = pendingHistoryLoadRequestId
                    val isRefresh = msg.refresh == true
                    val incomingConv = msg.conversationId?.trim().orEmpty()
                    val currentConv = stateFlow.value.conversationId.trim()
                    if (expectedReq != null && incomingReq != null && incomingReq != expectedReq) {
                        false
                    } else if (!isRefresh && incomingConv.isNotEmpty() && currentConv.isNotEmpty() && incomingConv != currentConv) {
                        false
                    } else {
                        if (expectedReq != null && ((!isRefresh && incomingReq == null) || incomingReq == expectedReq)) {
                            pendingHistoryLoadRequestId = null
                        }
                        true
                    }
                }
                if (!accepted) return
                val next = stateFlow.updateAndGet {
                    AgentStreamReducer.reduce(it, msg, genericErrorMessage(), resolveErrorCode)
                }
                if (!next.externalInProgress && !next.isRunning && next.queuedPrompts.isNotEmpty()) {
                    drainNextQueuedOrSteerPrompt(wasCancelled = false)
                }
            }
            Wire.AGENT_MSG_EVENT -> {
                val prev = stateFlow.value
                val incomingRunId = msg.runId?.takeIf { it.isNotBlank() }
                val kind = msg.event?.kind?.trim()?.lowercase()
                val isArenaEntry = incomingRunId != null && (
                    prev.arenaEntries.any { it.runId == incomingRunId || it.taskId == incomingRunId } ||
                        (incomingRunId.startsWith("arena-") && incomingRunId != prev.activeRunId)
                    )
                if (isArenaEntry) {
                    val ev = msg.event
                    if (ev != null && (kind == Wire.AGENT_EVENT_TURN_DONE || kind == Wire.AGENT_EVENT_ERROR)) {
                        val cancelled = ev.status.trim().equals("cancelled", ignoreCase = true)
                        val nextStatus = when {
                            cancelled -> Wire.AGENT_TASK_STATUS_CANCELLED
                            kind == Wire.AGENT_EVENT_ERROR || ev.exitCode != 0 || ev.error.isNotBlank() -> Wire.AGENT_TASK_STATUS_ERROR
                            else -> Wire.AGENT_TASK_STATUS_DONE
                        }
                        val errMsg = ev.error.ifBlank { if (kind == Wire.AGENT_EVENT_ERROR) ev.text else "" }
                        stateFlow.update { st ->
                            st.copy(
                                arenaEntries = st.arenaEntries.map { entry ->
                                    if (entry.runId == incomingRunId || entry.taskId == incomingRunId) {
                                        entry.copy(status = nextStatus, error = errMsg.ifBlank { entry.error })
                                    } else {
                                        entry
                                    }
                                },
                            )
                        }
                        requestWorktrees()
                    }
                    return
                }
                val ignored = incomingRunId != null &&
                    (incomingRunId in prev.discardedRunIds || (prev.activeRunId != null && incomingRunId != prev.activeRunId))
                if (ignored) return
                stateFlow.update {
                    AgentStreamReducer.reduce(it, msg, genericErrorMessage(), resolveErrorCode)
                }
                if (kind == Wire.AGENT_EVENT_APPROVAL_REQUEST) {
                    msg.event?.approval?.let { req -> onApprovalRequested?.invoke(req) }
                } else if (kind == Wire.AGENT_EVENT_TURN_DONE) {
                    val wasCancelled = msg.event?.status?.trim().equals("cancelled", ignoreCase = true)
                    refreshHistory()
                    drainNextQueuedOrSteerPrompt(wasCancelled = wasCancelled)
                } else if (kind == Wire.AGENT_EVENT_ERROR) {
                    drainNextQueuedOrSteerPrompt(wasCancelled = false)
                }
            }
            Wire.AGENT_MSG_ARTIFACT_META -> handleArtifactMeta(msg)
            Wire.AGENT_MSG_ARTIFACT_CHUNK -> handleArtifactChunk(msg)
            Wire.AGENT_MSG_ARTIFACT_DONE -> handleArtifactDone(msg)
            Wire.AGENT_MSG_ERROR -> {
                val swallowedHistoryLoadError = synchronized(lock) {
                    val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
                    if (incomingReq != null && incomingReq == pendingHistoryLoadRequestId) {
                        pendingHistoryLoadRequestId = null
                        msg.errorCode.equals("invalid_message", ignoreCase = true)
                    } else {
                        false
                    }
                }
                if (swallowedHistoryLoadError) return
                val match = synchronized(lock) {
                    val incomingReq = msg.requestId?.takeIf { it.isNotBlank() }
                    val isRunLess = msg.runId.isNullOrBlank()
                    val isScopedNonPtyReq = incomingReq != null && (
                        incomingReq == pendingListDirsRequestId ||
                            incomingReq == pendingHostBrowseRequestId ||
                            incomingReq == pendingAddRootRequestId
                        )
                    val isGlobalPolicyRevocation = msg.errorCode.equals("disabled", ignoreCase = true) ||
                        msg.errorCode.equals("agent_not_enabled", ignoreCase = true) ||
                        msg.errorCode.equals("agent_not_allowed", ignoreCase = true) ||
                        msg.errorCode.equals("no_allowed_roots", ignoreCase = true)
                    val isWorkspaceRevocation = msg.errorCode.equals("workspace_not_allowed", ignoreCase = true) &&
                        !isScopedNonPtyReq
                    val ptyRevokedCode = msg.errorCode.equals("pty_not_active", ignoreCase = true) ||
                        msg.errorCode.equals("pty_not_supported", ignoreCase = true) ||
                        (ptyOpenActive && isRunLess && (isGlobalPolicyRevocation || isWorkspaceRevocation))
                    val matchesPty = (incomingReq != null && incomingReq == activePtyRequestId) ||
                        (ptyOpening && isRunLess && incomingReq == null) ||
                        ptyRevokedCode
                    if (matchesPty) {
                        ptyOpenActive = false
                        ptyOpening = false
                        ptyReady = false
                        activePtyRequestId = null
                        ptyGeneration++
                        ptyPublishScheduledGen = -1L
                    }
                    val matchesListDirs = isRunLess && (
                        (incomingReq != null && incomingReq == pendingListDirsRequestId) ||
                            (incomingReq == null && pendingListDirsRequestId != null)
                        )
                    if (matchesListDirs) {
                        pendingListDirsRequestId = null
                    }
                    val matchesCatalog = isRunLess && (
                        (incomingReq != null && incomingReq == pendingCatalogRequestId) ||
                            (incomingReq == null && (pendingCatalogRequestId != null || catalogRequested))
                        )
                    if (matchesCatalog) {
                        catalogRequested = false
                        pendingCatalogRequestId = null
                    }
                    val matchesAddRoot = isRunLess && (
                        (incomingReq != null && incomingReq == pendingAddRootRequestId) ||
                            (incomingReq == null && pendingAddRootRequestId != null)
                        )
                    if (matchesAddRoot) {
                        pendingAddRootRequestId = null
                        pendingAddRootPath = null
                    }
                    val matchesHostBrowse = isRunLess && (
                        (incomingReq != null && incomingReq == pendingHostBrowseRequestId) ||
                            (incomingReq == null && pendingHostBrowseRequestId != null)
                        )
                    if (matchesHostBrowse) {
                        pendingHostBrowseRequestId = null
                    }
                    AgentErrorMatch(
                        matchesPty = matchesPty,
                        matchesListDirs = matchesListDirs,
                        matchesCatalog = matchesCatalog,
                        matchesAddRoot = matchesAddRoot,
                        matchesHostBrowse = matchesHostBrowse,
                    )
                }
                stateFlow.update {
                    AgentStreamReducer.reduce(
                        state = it,
                        message = msg,
                        defaultErrorMessage = genericErrorMessage(),
                        resolveErrorCode = resolveErrorCode,
                        errorMatch = match,
                    )
                }
            }
            else -> {
                stateFlow.update {
                    AgentStreamReducer.reduce(it, msg, genericErrorMessage(), resolveErrorCode)
                }
                val lowerType = msg.type.trim().lowercase()
                if ((lowerType == Wire.AGENT_MSG_GIT_REVERT_RESULT || lowerType == Wire.AGENT_MSG_ROLLBACK_RESULT) &&
                    msg.ok != false &&
                    stateFlow.value.gitDiff != null
                ) {
                    requestGitDiff()
                } else if (lowerType == Wire.AGENT_MSG_GIT_ACTION_RESULT && msg.ok != false) {
                    requestGitDiff()
                    requestGitStatus()
                } else if (lowerType == Wire.AGENT_MSG_WORKTREE_ACTION_RESULT && msg.ok != false) {
                    requestWorktrees()
                    requestGitDiff()
                }
            }
        }
    }

    fun selectAgent(agentId: String) {
        if (isClosed()) return
        val prev = stateFlow.value
        val target = prev.agents.firstOrNull { it.id == agentId } ?: return
        if (!target.isSelectable) {
            stateFlow.update {
                it.copy(error = target.statusReason.ifBlank { agentUnavailableErrorMessage() })
            }
            return
        }
        val changed = target.id != prev.selectedAgentId
        if (changed && prev.isRunning) {
            cancelAgentRun()
        }
        val next = stateFlow.updateAndGet { AgentStreamReducer.onSelectAgent(it, agentId) }
        val shouldResetPty = changed && (
            synchronized(lock) { ptyOpenActive } ||
                prev.interactionMode == AgentInteractionMode.PTY ||
                next.interactionMode == AgentInteractionMode.PTY ||
                prev.ptyExited ||
                prev.ptyLines.isNotEmpty()
            )
        if (shouldResetPty) {
            resetAndClosePtyState()
        }
        if (changed) {
            synchronized(lock) { pendingHistoryLoadRequestId = null }
            refreshHistory()
        }
        if (next.interactionMode == AgentInteractionMode.PTY && next.hasSelectableAgent && next.selectedCwd.isNotBlank()) {
            val needOpen = synchronized(lock) { !ptyOpenActive }
            if (needOpen) {
                resetPtyVisualState()
                openPtyInternal(next)
            }
        }
    }

    fun selectAgentMode(mode: String) {
        if (isClosed()) return
        stateFlow.update { AgentStreamReducer.onSelectAgentMode(it, mode) }
    }

    fun selectAgentModel(model: String) {
        if (isClosed()) return
        stateFlow.update { AgentStreamReducer.onSelectAgentModel(it, model) }
    }

    fun selectAgentEffort(effort: String) {
        if (isClosed()) return
        stateFlow.update { AgentStreamReducer.onSelectAgentEffort(it, effort) }
    }

    fun selectAgentWorkspace(cwd: String) {
        if (isClosed()) return
        val prev = stateFlow.value
        val trimmed = cwd.trim()
        if (trimmed.isEmpty()) return
        val changed = !pathsEqual(trimmed, prev.selectedCwd)
        if (changed && prev.isRunning) {
            cancelAgentRun()
        }
        if (changed) {
            synchronized(lock) { pendingHistoryLoadRequestId = null }
            cancelPendingUploadsOnHost(prev.pendingAttachments)
        }
        val next = stateFlow.updateAndGet { AgentStreamReducer.onSelectWorkspace(it, trimmed) }
        val shouldResetPty = changed && (next.interactionMode == AgentInteractionMode.PTY || synchronized(lock) { ptyOpenActive } || prev.ptyExited)
        if (shouldResetPty) {
            resetAndClosePtyState()
        }
        if (changed) {
            synchronized(lock) { pendingHistoryLoadRequestId = null }
            refreshHistory()
        }
        if (shouldResetPty && next.interactionMode == AgentInteractionMode.PTY && next.hasSelectableAgent && next.selectedCwd.isNotBlank()) {
            openPtyInternal(next)
        }
    }

    fun listAgentDirs(cwd: String) {
        if (isClosed()) return
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(dirsLoading = false, error = channelClosedErrorMessage()) }
            return
        }
        val target = cwd.trim().ifEmpty {
            stateFlow.value.browsingDir.ifEmpty {
                stateFlow.value.selectedCwd.ifEmpty {
                    stateFlow.value.allowedRoots.firstOrNull().orEmpty()
                }
            }
        }
        val reqId = Wire.newId()
        synchronized(lock) {
            pendingListDirsRequestId = reqId
        }
        stateFlow.update { AgentStreamReducer.onRequestListDirs(it, target) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_LIST_DIRS,
                requestId = reqId,
                cwd = target.ifEmpty { null },
            ),
        )
        if (!sent) {
            synchronized(lock) {
                if (pendingListDirsRequestId == reqId) pendingListDirsRequestId = null
            }
            stateFlow.update { it.copy(dirsLoading = false, error = channelClosedErrorMessage()) }
        }
    }

    fun refreshHistory() {
        if (isClosed() || !isChannelOpen()) return
        val cur = stateFlow.value
        sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_HISTORY_LIST,
                requestId = Wire.newId(),
                agentId = cur.selectedAgentId.ifBlank { null },
                limit = 100,
            ),
        )
    }

    fun uploadAgentAttachment(name: String, mimeType: String, bytes: ByteArray): String? {
        if (isClosed()) return null
        if (bytes.size.toLong() > Wire.AGENT_MAX_ATTACHMENT_BYTES) {
            stateFlow.update { it.copy(error = attachmentTooLargeErrorMessage()) }
            return null
        }
        val cur = stateFlow.value
        val cwd = cur.selectedCwd.trim()
        if (cwd.isEmpty()) {
            stateFlow.update { it.copy(error = workspaceRequiredErrorMessage()) }
            return null
        }
        if (cur.pendingAttachments.size >= Wire.AGENT_MAX_ATTACHMENTS_PER_RUN) {
            stateFlow.update { it.copy(error = attachmentLimitErrorMessage()) }
            return null
        }
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(error = channelClosedErrorMessage()) }
            return null
        }
        val safeName = sanitizeAttachmentFileName(name)
        val cleanMime = mimeType.trim()
        val isImage = isImageAttachmentFile(safeName, cleanMime)
        val uploadId = Wire.newId()
        if (isImage && bytes.isNotEmpty()) {
            AgentAttachmentPreviewStore.put(uploadId, bytes)
        }
        val item = AgentAttachmentItem(
            id = uploadId,
            name = safeName,
            mimeType = cleanMime,
            size = bytes.size.toLong(),
            isImage = isImage,
            uploading = true,
            progress = 0f,
            ready = false,
        )
        stateFlow.update { AgentStreamReducer.onAttachmentUploadStarted(it, item) }

        val started = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_UPLOAD_START,
                requestId = Wire.newId(),
                uploadId = uploadId,
                cwd = cwd,
                fileName = safeName,
                mimeType = cleanMime.ifEmpty { null },
                size = bytes.size.toLong(),
            ),
        )
        if (!started) {
            stateFlow.update {
                AgentStreamReducer.onAttachmentUploadFailed(it, uploadId, channelClosedErrorMessage())
            }
            return null
        }

        val digest = MessageDigest.getInstance("SHA-256")
        var offset = 0
        val total = bytes.size
        while (offset < total) {
            if (isClosed() || isUploadCancelled(uploadId)) {
                return null
            }
            waitUploadBackpressure(uploadId)
            if (isClosed() || isUploadCancelled(uploadId)) {
                return null
            }
            val end = min(total, offset + Wire.AGENT_MAX_UPLOAD_CHUNK)
            val slice = bytes.copyOfRange(offset, end)
            digest.update(slice)
            val sent = sendMessage(
                AgentMessage(
                    type = Wire.AGENT_MSG_UPLOAD_CHUNK,
                    uploadId = uploadId,
                    offset = offset.toLong(),
                    data = AgentMessage.encodeUploadData(slice),
                ),
            )
            if (!sent) {
                stateFlow.update {
                    AgentStreamReducer.onAttachmentUploadFailed(it, uploadId, channelClosedErrorMessage())
                }
                return null
            }
            offset = end
            val progress = if (total > 0) offset.toFloat() / total.toFloat() else 1f
            stateFlow.update { AgentStreamReducer.onAttachmentUploadProgress(it, uploadId, progress) }
        }

        if (isClosed() || isUploadCancelled(uploadId)) {
            return null
        }
        val sha256Hex = digest.digest().joinToString(separator = "") { b -> "%02x".format(b) }
        val finished = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_UPLOAD_FINISH,
                requestId = Wire.newId(),
                uploadId = uploadId,
                sha256 = sha256Hex,
            ),
        )
        if (!finished) {
            stateFlow.update {
                AgentStreamReducer.onAttachmentUploadFailed(it, uploadId, channelClosedErrorMessage())
            }
            return null
        }
        return uploadId
    }

    fun removeAgentAttachment(uploadId: String) {
        val trimmed = uploadId.trim()
        if (trimmed.isEmpty()) return
        synchronized(lock) {
            cancelledUploadIds.add(trimmed)
        }
        stateFlow.update { AgentStreamReducer.onAttachmentRemoved(it, trimmed) }
        if (!isClosed() && isChannelOpen()) {
            sendMessage(
                AgentMessage(
                    type = Wire.AGENT_MSG_UPLOAD_CANCEL,
                    requestId = Wire.newId(),
                    uploadId = trimmed,
                ),
            )
        }
    }

    fun retryAgentMessage(messageId: String): Boolean {
        if (isClosed()) return false
        val cur = stateFlow.value
        if (cur.isRunning) return false
        val idx = cur.messages.indexOfFirst { it.id == messageId }
        if (idx < 0) return false
        val target = cur.messages[idx]
        val userMsg = when {
            target.role == AgentMessageRole.USER -> target
            !target.runId.isNullOrBlank() -> cur.messages.lastOrNull {
                it.role == AgentMessageRole.USER && it.runId == target.runId
            }
            else -> cur.messages.take(idx).lastOrNull { it.role == AgentMessageRole.USER }
        } ?: return false
        val reuseAttachments = userMsg.attachments.filter { it.id.isNotBlank() }
        return sendAgentPromptInternal(
            prompt = userMsg.text,
            overrideAttachments = reuseAttachments,
        )
    }

    private fun waitUploadBackpressure(uploadId: String) {
        val deadline = System.currentTimeMillis() + 3000L
        while (!isClosed() && isChannelOpen() && !isUploadCancelled(uploadId) && agentBufferedAmount() > 256L * 1024L) {
            if (System.currentTimeMillis() >= deadline) return
            try {
                Thread.sleep(10L)
            } catch (_: InterruptedException) {
                Thread.currentThread().interrupt()
                return
            }
        }
    }

    fun sendAgentPrompt(prompt: String): Boolean {
        val trimmed = prompt.trim()
        val cur = stateFlow.value
        if (cur.externalInProgress && !cur.hasReadyAttachments && trimmed.isNotEmpty()) {
            return enqueuePrompt(trimmed)
        }
        return sendAgentPromptInternal(prompt, overrideAttachments = null)
    }

    fun sendAgentPromptNow(prompt: String): Boolean {
        val trimmed = prompt.trim()
        val cur = stateFlow.value
        if (trimmed.isNotEmpty() || cur.hasReadyAttachments) {
            return sendAgentPromptInternal(trimmed, overrideAttachments = null)
        }
        if (cur.queuedPrompts.isEmpty()) return false
        val first = cur.queuedPrompts.first()
        stateFlow.update { it.copy(queuedPrompts = it.queuedPrompts.drop(1)) }
        return sendAgentPromptInternal(first, overrideAttachments = null)
    }

    private fun sendAgentPromptInternal(
        prompt: String,
        overrideAttachments: List<AgentAttachmentItem>?,
    ): Boolean {
        if (isClosed()) return false
        val trimmed = prompt.trim()
        val cur = stateFlow.value
        if (cur.isRunning) return false
        val pendingBeforeSend = cur.pendingAttachments
        val attachmentsToSend = if (overrideAttachments != null) {
            overrideAttachments
        } else {
            if (cur.hasUploadingAttachments) {
                stateFlow.update { it.copy(error = attachmentsUploadingErrorMessage()) }
                return false
            }
            cur.pendingAttachments.filter { it.ready && it.error.isNullOrBlank() }
        }
        if (trimmed.isEmpty() && attachmentsToSend.isEmpty()) return false
        val selected = cur.selectedAgent
        if (selected == null || !selected.isSelectable) {
            stateFlow.update {
                it.copy(error = selected?.statusReason?.ifBlank { null } ?: agentUnavailableErrorMessage())
            }
            return false
        }
        if (cur.selectedCwd.isBlank()) {
            stateFlow.update { it.copy(error = workspaceRequiredErrorMessage()) }
            return false
        }
        val attachmentIds = attachmentsToSend.map { it.id }.filter { it.isNotBlank() }
        val runId = Wire.newId()
        val msg = AgentMessage(
            type = Wire.AGENT_MSG_RUN,
            requestId = Wire.newId(),
            runId = runId,
            agentId = selected.id,
            cwd = cur.selectedCwd,
            prompt = trimmed,
            conversationId = cur.conversationId.ifEmpty { null },
            mode = cur.selectedMode.ifEmpty { null },
            model = cur.selectedModel.ifEmpty { null },
            reasoningEffort = cur.selectedEffort.ifEmpty { null },
            approvalPolicy = cur.approvalPolicy.ifEmpty { null },
            attachmentIds = attachmentIds.takeIf { it.isNotEmpty() },
            useWorktree = cur.useWorktree.takeIf { it },
        )
        val payload = encodeChecked(msg)
        if (payload == null) {
            stateFlow.update { it.copy(error = promptTooLargeErrorMessage()) }
            return false
        }
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(error = channelClosedErrorMessage()) }
            return false
        }
        synchronized(lock) { pendingHistoryLoadRequestId = null }
        stateFlow.update {
            AgentStreamReducer.onPromptSubmitted(
                state = it,
                runId = runId,
                prompt = trimmed,
                attachments = attachmentsToSend,
                clearPendingAttachments = overrideAttachments == null,
            )
        }
        if (!sendRaw(payload)) {
            stateFlow.update { curState ->
                curState.copy(
                    messages = curState.messages.filterNot { it.runId == runId },
                    pendingAttachments = if (overrideAttachments == null) pendingBeforeSend else curState.pendingAttachments,
                    activeRunId = if (curState.activeRunId == runId) null else curState.activeRunId,
                    error = channelClosedErrorMessage(),
                )
            }
            return false
        }
        return true
    }

    fun cancelAgentRun() {
        if (isClosed()) return
        val activeRun = stateFlow.value.activeRunId ?: return
        stateFlow.update { AgentStreamReducer.onCancelRequested(it).copy(pendingSteerPrompt = "") }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_CANCEL,
                requestId = Wire.newId(),
                runId = activeRun,
            ),
        )
        if (!sent && !isChannelOpen()) {
            stateFlow.update { it.copy(error = channelClosedErrorMessage()) }
        }
    }

    fun switchAgentMode(mode: AgentInteractionMode) {
        if (isClosed()) return
        val prev = stateFlow.value
        if (mode == AgentInteractionMode.CHAT && !prev.supportsStream) return
        if (mode == AgentInteractionMode.PTY && !prev.supportsPty) return

        if (mode == AgentInteractionMode.PTY && prev.selectedCwd.isBlank()) {
            stateFlow.update {
                it.copy(
                    ptyOpening = false,
                    ptyReady = false,
                    error = workspaceRequiredErrorMessage(),
                )
            }
            return
        }

        if (prev.interactionMode == mode) {
            if (mode == AgentInteractionMode.PTY && prev.hasSelectableAgent && prev.selectedCwd.isNotBlank()) {
                val shouldOpen = synchronized(lock) { !ptyOpenActive }
                if (shouldOpen) {
                    resetPtyVisualState()
                    openPtyInternal(prev)
                }
            }
            return
        }

        if (mode == AgentInteractionMode.PTY) {
            val canReuse = synchronized(lock) {
                ptyOpenActive &&
                    !prev.ptyExited &&
                    ptyOpenedAgentId == prev.selectedAgentId &&
                    pathsEqual(ptyOpenedCwd, prev.selectedCwd) &&
                    ptyOpenedConvId == prev.conversationId
            }
            if (canReuse) {
                stateFlow.update { AgentStreamReducer.onSwitchInteractionMode(it, mode) }
            } else {
                closePtyInternal()
                terminalScreen.reset()
                val next = stateFlow.updateAndGet {
                    AgentStreamReducer.onSwitchInteractionMode(it, mode).copy(
                        ptyLines = emptyList(),
                        ptyTitle = "",
                        ptyOpening = false,
                        ptyReady = false,
                        ptyExited = false,
                        ptyExitCode = null,
                    )
                }
                if (next.hasSelectableAgent && next.selectedCwd.isNotBlank()) {
                    openPtyInternal(next)
                }
            }
        } else {
            // Preserve live PTY across view toggles; only explicit exit/restart/context switches close it.
            stateFlow.update { AgentStreamReducer.onSwitchInteractionMode(it, mode) }
            refreshHistory()
        }
    }

    fun exitAgentPty() {
        if (isClosed()) return
        closePtyInternal()
        stateFlow.update { cur ->
            val nextMode = if (cur.supportsStream) AgentInteractionMode.CHAT else cur.interactionMode
            cur.copy(
                interactionMode = nextMode,
                ptyOpening = false,
                ptyReady = false,
                ptyExited = true,
                ptyExitCode = 0,
                error = null,
            )
        }
    }

    fun openAgentConversation(item: AgentHistoryItem): Boolean {
        if (isClosed()) return false
        val prev = stateFlow.value
        val targetAgent = if (item.agentId.isNotBlank()) {
            prev.agents.firstOrNull { it.id == item.agentId }
        } else {
            prev.selectedAgent
        }
        if (targetAgent == null || !targetAgent.isSelectable) {
            stateFlow.update {
                AgentStreamReducer.onOpenConversation(it, item, agentUnavailableErrorMessage())
            }
            return false
        }
        if (prev.isRunning) {
            cancelAgentRun()
        }
        cancelPendingUploadsOnHost(prev.pendingAttachments)
        closePtyInternal()
        terminalScreen.reset()
        val next = stateFlow.updateAndGet {
            AgentStreamReducer.onOpenConversation(it, item, agentUnavailableErrorMessage()).copy(
                ptyLines = emptyList(),
                ptyTitle = "",
                ptyOpening = false,
                ptyReady = false,
                ptyExited = false,
                ptyExitCode = null,
            )
        }
        val convId = next.conversationId.trim()
        if (convId.isNotEmpty() && isChannelOpen()) {
            val reqId = Wire.newId()
            synchronized(lock) { pendingHistoryLoadRequestId = reqId }
            val sent = sendMessage(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_LOAD,
                    requestId = reqId,
                    agentId = next.selectedAgentId.ifBlank { null },
                    cwd = next.selectedCwd.ifBlank { null },
                    conversationId = convId,
                    limit = 40,
                ),
            )
            if (!sent) {
                synchronized(lock) {
                    if (pendingHistoryLoadRequestId == reqId) pendingHistoryLoadRequestId = null
                }
            }
        } else {
            synchronized(lock) { pendingHistoryLoadRequestId = null }
        }
        if (next.interactionMode == AgentInteractionMode.PTY && next.hasSelectableAgent && next.selectedCwd.isNotBlank()) {
            openPtyInternal(next)
        }
        return true
    }

    private fun reloadActiveConversationHistory(cur: AgentSessionState) {
        if (isClosed() || !isChannelOpen()) return
        val convId = cur.conversationId.trim()
        if (convId.isEmpty()) return
        val reqId = Wire.newId()
        synchronized(lock) { pendingHistoryLoadRequestId = reqId }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_HISTORY_LOAD,
                requestId = reqId,
                agentId = cur.selectedAgentId.ifBlank { null },
                cwd = cur.selectedCwd.ifBlank { null },
                conversationId = convId,
                limit = 40,
            ),
        )
        if (!sent) {
            synchronized(lock) {
                if (pendingHistoryLoadRequestId == reqId) pendingHistoryLoadRequestId = null
            }
        }
    }

    fun newAgentConversation() {
        if (isClosed()) return
        synchronized(lock) { pendingHistoryLoadRequestId = null }
        if (stateFlow.value.isRunning) {
            cancelAgentRun()
        }
        cancelPendingUploadsOnHost(stateFlow.value.pendingAttachments)
        closePtyInternal()
        terminalScreen.reset()
        val next = stateFlow.updateAndGet {
            AgentStreamReducer.onNewConversation(it).copy(
                ptyLines = emptyList(),
                ptyTitle = "",
            )
        }
        if (next.interactionMode == AgentInteractionMode.PTY && next.hasSelectableAgent && next.selectedCwd.isNotBlank()) {
            openPtyInternal(next)
        }
    }

    fun sendAgentPtyText(text: String): Boolean {
        if (text.isEmpty()) return false
        return sendAgentPtyBytes(text.toByteArray(Charsets.UTF_8))
    }

    fun sendAgentPtyBytes(bytes: ByteArray): Boolean {
        if (isClosed() || bytes.isEmpty()) return false
        val ready = synchronized(lock) { ptyOpenActive && ptyReady && !ptyOpening }
        if (!ready) return false
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(error = channelClosedErrorMessage()) }
            return false
        }
        var offset = 0
        val maxStep = min(16 * 1024, Wire.AGENT_MAX_PTY_CHUNK)
        while (offset < bytes.size) {
            val end = min(bytes.size, offset + maxStep)
            val slice = bytes.copyOfRange(offset, end)
            val sent = sendMessage(
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_INPUT,
                    data = AgentMessage.encodePtyData(slice),
                ),
            )
            if (!sent) {
                stateFlow.update { it.copy(error = channelClosedErrorMessage()) }
                return false
            }
            offset = end
        }
        return true
    }

    fun resizeAgentPty(cols: Int, rows: Int) {
        val (clampedCols, clampedRows) = TerminalMessage.clampSize(cols, rows)
        val (changed, isReady) = synchronized(lock) {
            val dimsChanged = ptyCols != clampedCols || ptyRows != clampedRows
            if (dimsChanged) {
                ptyCols = clampedCols
                ptyRows = clampedRows
            }
            dimsChanged to (ptyOpenActive && ptyReady && !ptyOpening)
        }
        if (!changed) return
        terminalScreen.resize(clampedCols, clampedRows)
        val snap = terminalScreen.snapshot()
        stateFlow.update { AgentStreamReducer.onPtySnapshot(it, snap) }
        if (isReady && isChannelOpen()) {
            sendMessage(
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_RESIZE,
                    cols = clampedCols,
                    rows = clampedRows,
                ),
            )
        }
    }

    fun clearAgentPty() {
        terminalScreen.clear()
        val snap = terminalScreen.snapshot()
        stateFlow.update { AgentStreamReducer.onPtySnapshot(it, snap) }
    }

    fun restartAgentPty() {
        if (isClosed()) return
        resetAndClosePtyState()
        val cur = stateFlow.value
        if (cur.hasSelectableAgent && cur.selectedCwd.isNotBlank()) {
            openPtyInternal(cur)
        } else if (cur.selectedCwd.isBlank()) {
            stateFlow.update { it.copy(error = workspaceRequiredErrorMessage()) }
        } else {
            stateFlow.update {
                it.copy(error = cur.selectedAgent?.statusReason?.ifBlank { null } ?: agentUnavailableErrorMessage())
            }
        }
    }

    fun buildClosePtyFrameIfOpen(): ByteArray? {
        val wasOpen = synchronized(lock) {
            val active = ptyOpenActive
            ptyOpenActive = false
            ptyOpening = false
            ptyReady = false
            activePtyRequestId = null
            ptyOpenedAgentId = ""
            ptyOpenedCwd = ""
            ptyOpenedConvId = ""
            ptyGeneration++
            ptyPublishScheduledGen = -1L
            active
        }
        if (!wasOpen) return null
        return encodeChecked(AgentMessage(type = Wire.AGENT_MSG_PTY_CLOSE))
    }

    fun setApprovalPolicy(policy: String) {
        if (isClosed()) return
        stateFlow.update { it.copy(approvalPolicy = normalizeApprovalPolicy(policy)) }
    }

    fun sendApprovalDecision(
        approvalId: String,
        decision: String,
        taskId: String? = null,
        runId: String? = null,
        optionId: String? = null,
    ): Boolean {
        if (isClosed() || approvalId.isBlank()) return false
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(error = channelClosedErrorMessage()) }
            return false
        }
        val cur = stateFlow.value
        val resolvedTaskId = taskId?.takeIf { it.isNotBlank() } ?: cur.activeTaskId.ifBlank { null }
        val resolvedRunId = runId?.takeIf { it.isNotBlank() } ?: cur.activeRunId
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_APPROVAL_DECISION,
                requestId = Wire.newId(),
                taskId = resolvedTaskId,
                runId = resolvedRunId,
                approvalId = approvalId,
                decision = decision,
                optionId = optionId?.takeIf { it.isNotBlank() },
            ),
        )
        if (sent) {
            stateFlow.update { st ->
                st.copy(
                    messages = st.messages.map { msg ->
                        val hasMatch = msg.pendingApproval?.id == approvalId || msg.approvals.any { it.id == approvalId }
                        if (hasMatch) {
                            val baseItem = msg.approvals.firstOrNull { it.id == approvalId } ?: msg.pendingApproval
                            val updatedItem = baseItem?.copy(
                                decision = decision,
                                optionId = optionId?.takeIf { it.isNotBlank() } ?: baseItem.optionId,
                            )
                            val nextApprovals = if (updatedItem != null) {
                                AgentStreamReducer.upsertApprovalList(msg.approvals, updatedItem)
                            } else {
                                msg.approvals
                            }
                            msg.copy(
                                approvals = nextApprovals,
                                pendingApproval = nextApprovals.lastOrNull { it.decision.isBlank() },
                            )
                        } else {
                            msg
                        }
                    },
                )
            }
        }
        return sent
    }

    fun sendQuestionAnswer(
        questionId: String,
        answers: List<AgentQuestionAnswerItem>,
        cancelled: Boolean = false,
        taskId: String? = null,
        runId: String? = null,
    ): Boolean {
        if (isClosed() || questionId.isBlank()) return false
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(error = channelClosedErrorMessage()) }
            return false
        }
        val cur = stateFlow.value
        val resolvedTaskId = taskId?.takeIf { it.isNotBlank() } ?: cur.activeTaskId.ifBlank { null }
        val resolvedRunId = runId?.takeIf { it.isNotBlank() } ?: cur.activeRunId
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_QUESTION_ANSWER,
                requestId = Wire.newId(),
                taskId = resolvedTaskId,
                runId = resolvedRunId,
                questionId = questionId,
                answers = if (cancelled) null else answers,
                cancelled = cancelled,
            ),
        )
        if (sent) {
            val resolvedStatus = if (cancelled) Wire.AGENT_QUESTION_STATUS_CANCELLED else Wire.AGENT_QUESTION_STATUS_SUBMITTED
            stateFlow.update { st ->
                st.copy(
                    messages = st.messages.map { msg ->
                        val hasMatch = msg.pendingQuestion?.id == questionId || msg.questions.any { it.id == questionId }
                        if (hasMatch) {
                            val baseItem = msg.questions.firstOrNull { it.id == questionId } ?: msg.pendingQuestion
                            val updatedItem = baseItem?.copy(
                                status = resolvedStatus,
                                answers = if (cancelled) emptyList() else answers,
                            )
                            val nextQuestions = if (updatedItem != null) {
                                AgentStreamReducer.upsertQuestionList(msg.questions, updatedItem)
                            } else {
                                msg.questions
                            }
                            msg.copy(
                                questions = nextQuestions,
                                pendingQuestion = nextQuestions.lastOrNull { it.status.isBlank() },
                            )
                        } else {
                            msg
                        }
                    },
                )
            }
        }
        return sent
    }

    fun requestGitDiff(path: String? = null, checkpointId: String? = null): Boolean {
        if (isClosed()) return false
        val cwd = stateFlow.value.effectiveInspectionCwd
        if (cwd.isEmpty()) {
            stateFlow.update { it.copy(error = workspaceRequiredErrorMessage()) }
            return false
        }
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(error = channelClosedErrorMessage()) }
            return false
        }
        stateFlow.update { it.copy(gitDiffLoading = true, error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_GIT_DIFF,
                requestId = Wire.newId(),
                cwd = cwd,
                path = path?.takeIf { it.isNotBlank() },
                checkpointId = checkpointId?.takeIf { it.isNotBlank() },
            ),
        )
        if (!sent) {
            stateFlow.update { it.copy(gitDiffLoading = false, error = channelClosedErrorMessage()) }
        }
        return sent
    }

    fun revertGitFile(path: String, checkpointId: String? = null): Boolean {
        if (isClosed() || path.isBlank()) return false
        val cwd = stateFlow.value.effectiveInspectionCwd
        if (cwd.isEmpty() || !isChannelOpen()) return false
        stateFlow.update { it.copy(revertingPath = path, error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_GIT_REVERT_FILE,
                requestId = Wire.newId(),
                cwd = cwd,
                path = path,
                checkpointId = checkpointId?.takeIf { it.isNotBlank() },
            ),
        )
        if (!sent) {
            stateFlow.update { it.copy(revertingPath = null, error = channelClosedErrorMessage()) }
        }
        return sent
    }

    fun rollbackCheckpoint(checkpointId: String): Boolean {
        if (isClosed() || checkpointId.isBlank()) return false
        val cwd = stateFlow.value.effectiveInspectionCwd
        if (cwd.isEmpty() || !isChannelOpen()) return false
        stateFlow.update { it.copy(rollingBackCheckpointId = checkpointId, error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_ROLLBACK_CHECKPOINT,
                requestId = Wire.newId(),
                cwd = cwd,
                checkpointId = checkpointId,
            ),
        )
        if (!sent) {
            stateFlow.update { it.copy(rollingBackCheckpointId = null, error = channelClosedErrorMessage()) }
        }
        return sent
    }

    fun readWorkspaceFile(path: String, startLine: Int = 1, maxLines: Int = 200): Boolean {
        if (isClosed() || path.isBlank()) return false
        val cwd = stateFlow.value.effectiveInspectionCwd
        if (cwd.isEmpty() || !isChannelOpen()) return false
        stateFlow.update { it.copy(filePreviewLoading = true, error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_READ_FILE,
                requestId = Wire.newId(),
                cwd = cwd,
                path = path,
                startLine = startLine.coerceAtLeast(1),
                maxLines = maxLines.coerceIn(1, Wire.AGENT_MAX_FILE_PREVIEW_LINES),
            ),
        )
        if (!sent) {
            stateFlow.update { it.copy(filePreviewLoading = false, error = channelClosedErrorMessage()) }
        }
        return sent
    }

    fun clearFilePreview() {
        stateFlow.update { it.copy(filePreview = null, filePreviewLoading = false) }
    }

    fun searchWorkspaceFiles(query: String, limit: Int = 30): Boolean {
        if (isClosed()) return false
        val cwd = stateFlow.value.effectiveInspectionCwd
        if (cwd.isEmpty() || !isChannelOpen()) return false
        stateFlow.update { it.copy(fileSearchQuery = query, fileSearchLoading = true) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_SEARCH_FILES,
                requestId = Wire.newId(),
                cwd = cwd,
                query = query,
                limit = limit.coerceIn(1, Wire.AGENT_MAX_SEARCH_FILES_LIMIT),
            ),
        )
        if (!sent) {
            stateFlow.update { it.copy(fileSearchLoading = false) }
        }
        return sent
    }

    fun browseHostFiles(path: String? = null, allDisks: Boolean = false): Boolean {
        if (isClosed()) return false
        val cwd = stateFlow.value.selectedCwd.trim()
        if (cwd.isEmpty()) {
            stateFlow.update { it.copy(hostBrowseLoading = false, hostBrowseError = workspaceRequiredErrorMessage()) }
            return false
        }
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(hostBrowseLoading = false, hostBrowseError = channelClosedErrorMessage()) }
            return false
        }
        val reqId = Wire.newId()
        synchronized(lock) { pendingHostBrowseRequestId = reqId }
        stateFlow.update { it.copy(hostBrowseLoading = true, hostBrowseError = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_HOST_BROWSE,
                requestId = reqId,
                cwd = cwd,
                path = if (allDisks) null else path?.trim()?.ifEmpty { null },
                query = if (allDisks) "all_disks" else null,
            ),
        )
        if (!sent) {
            synchronized(lock) {
                if (pendingHostBrowseRequestId == reqId) pendingHostBrowseRequestId = null
            }
            stateFlow.update { it.copy(hostBrowseLoading = false, hostBrowseError = channelClosedErrorMessage()) }
        }
        return sent
    }

    fun attachHostFile(entry: AgentHostEntry): Boolean {
        if (isClosed() || entry.isDir || entry.path.isBlank()) return false
        val cur = stateFlow.value
        val cwd = cur.selectedCwd.trim()
        if (cwd.isEmpty()) {
            stateFlow.update { it.copy(hostBrowseError = workspaceRequiredErrorMessage()) }
            return false
        }
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(hostBrowseError = channelClosedErrorMessage()) }
            return false
        }
        if (cur.pendingAttachments.any { it.hostPath == entry.path && (it.ready || it.uploading) }) {
            return true
        }
        if (cur.pendingAttachments.size >= Wire.AGENT_MAX_ATTACHMENTS_PER_RUN) {
            stateFlow.update { it.copy(hostBrowseError = attachmentLimitErrorMessage()) }
            return false
        }
        if (entry.size > Wire.AGENT_MAX_ATTACHMENT_BYTES) {
            stateFlow.update { it.copy(hostBrowseError = attachmentTooLargeErrorMessage()) }
            return false
        }
        val uploadId = Wire.newId()
        val item = AgentAttachmentItem(
            id = uploadId,
            name = entry.name.ifBlank { entry.path.substringAfterLast('/').substringAfterLast('\\') },
            size = entry.size,
            isImage = entry.isImage,
            hostPath = entry.path,
            uploading = true,
            progress = 0.5f,
        )
        stateFlow.update {
            it.copy(
                pendingAttachments = it.pendingAttachments + item,
                hostBrowseError = null,
            )
        }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_ATTACH_HOST_FILE,
                requestId = Wire.newId(),
                uploadId = uploadId,
                cwd = cwd,
                path = entry.path,
            ),
        )
        if (!sent) {
            stateFlow.update { st ->
                st.copy(
                    pendingAttachments = st.pendingAttachments.filterNot { it.id == uploadId },
                    hostBrowseError = channelClosedErrorMessage(),
                )
            }
        }
        return sent
    }

    fun requestHostSnapshot(monitorId: Int? = null, maxWidth: Int = 1280): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        val reqId = Wire.newId()
        synchronized(lock) { lastSnapshotRequestId = reqId }
        stateFlow.update { it.copy(snapshotLoading = true, error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_HOST_SNAPSHOT,
                requestId = reqId,
                cwd = stateFlow.value.selectedCwd.ifBlank { null },
                monitorId = monitorId,
                maxWidth = maxWidth,
            ),
        )
        if (!sent) {
            stateFlow.update { it.copy(snapshotLoading = false, error = channelClosedErrorMessage()) }
        }
        return sent
    }

    fun downloadArtifact(artifactId: String? = null, path: String? = null): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        if (artifactId.isNullOrBlank() && path.isNullOrBlank()) return false
        val artId = artifactId?.takeIf { it.isNotBlank() }
        if (artId != null) {
            stateFlow.update { st ->
                val existing = st.messages.flatMap { it.artifacts }.firstOrNull { it.id == artId }
                if (existing != null) {
                    st.copy(downloadedArtifacts = st.downloadedArtifacts + (artId to AgentArtifactDownload(artifact = existing, downloading = true)))
                } else {
                    st
                }
            }
        }
        return sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_DOWNLOAD_ARTIFACT,
                requestId = Wire.newId(),
                cwd = stateFlow.value.selectedCwd.ifBlank { null },
                artifactId = artId,
                path = path?.takeIf { it.isNotBlank() },
            ),
        )
    }

    fun attachHostSnapshot(): Boolean {
        val snap = stateFlow.value.pendingHostSnapshot ?: return false
        val attId = snap.attachment?.id?.takeIf { it.isNotBlank() }
            ?: snap.artifact.attachmentId.takeIf { it.isNotBlank() }
            ?: return false
        val attName = snap.attachment?.name?.ifBlank { snap.artifact.name } ?: snap.artifact.name.ifBlank { "snapshot.png" }
        val attMime = snap.attachment?.mimeType?.ifBlank { snap.artifact.mimeType } ?: snap.artifact.mimeType.ifBlank { "image/png" }
        if (snap.bytes.isNotEmpty()) {
            AgentAttachmentPreviewStore.put(attId, snap.bytes)
        }
        val item = AgentAttachmentItem(
            id = attId,
            name = attName,
            mimeType = attMime,
            size = snap.artifact.size.takeIf { it > 0L } ?: snap.bytes.size.toLong(),
            isImage = true,
            relPath = snap.attachment?.relPath ?: snap.artifact.relPath,
            uploading = false,
            progress = 1f,
            ready = true,
        )
        stateFlow.update { st ->
            if (st.pendingAttachments.size >= Wire.AGENT_MAX_ATTACHMENTS_PER_RUN) {
                st.copy(error = attachmentLimitErrorMessage())
            } else {
                st.copy(
                    pendingAttachments = st.pendingAttachments.filterNot { it.id == attId } + item,
                    pendingHostSnapshot = null,
                    error = null,
                )
            }
        }
        return true
    }

    fun clearPendingHostSnapshot() {
        stateFlow.update { it.copy(pendingHostSnapshot = null, snapshotLoading = false) }
    }

    fun refreshTasks(): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        stateFlow.update { it.copy(tasksLoading = true) }
        val sent = sendMessage(AgentMessage(type = Wire.AGENT_MSG_TASK_LIST, requestId = Wire.newId()))
        if (!sent) stateFlow.update { it.copy(tasksLoading = false) }
        return sent
    }

    fun subscribeTask(taskId: String, sinceSeq: Long = 0L): Boolean {
        if (isClosed() || taskId.isBlank() || !isChannelOpen()) return false
        val cur = stateFlow.value
        val switchingTask = cur.activeTaskId.isNotBlank() && cur.activeTaskId != taskId
        if (switchingTask) {
            stateFlow.update {
                it.copy(
                    activeTaskId = taskId,
                    activeRunId = null,
                    messages = emptyList(),
                    lastTaskSeq = 0L,
                    error = null,
                )
            }
        }
        return sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_TASK_SUBSCRIBE,
                requestId = Wire.newId(),
                taskId = taskId,
                sinceSeq = sinceSeq.coerceAtLeast(0L),
            ),
        )
    }

    fun cancelTask(taskId: String): Boolean {
        if (isClosed() || taskId.isBlank() || !isChannelOpen()) return false
        return sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_TASK_CANCEL,
                requestId = Wire.newId(),
                taskId = taskId,
            ),
        )
    }

    fun deleteTask(taskId: String): Boolean {
        if (isClosed() || taskId.isBlank() || !isChannelOpen()) return false
        return sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_TASK_DELETE,
                requestId = Wire.newId(),
                taskId = taskId,
            ),
        )
    }

    fun handoffAgent(targetAgentId: String, prompt: String? = null): Boolean {
        if (isClosed() || targetAgentId.isBlank()) return false
        val cur = stateFlow.value
        val cwd = cur.selectedCwd.trim()
        if (cwd.isEmpty()) {
            stateFlow.update { it.copy(error = workspaceRequiredErrorMessage()) }
            return false
        }
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(error = channelClosedErrorMessage()) }
            return false
        }
        stateFlow.update { it.copy(handoffLoading = true, error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_HANDOFF,
                requestId = Wire.newId(),
                agentId = targetAgentId,
                sourceTaskId = cur.activeTaskId.ifBlank { null },
                sourceAgentId = cur.selectedAgentId.ifBlank { null },
                conversationId = cur.conversationId.ifBlank { null },
                cwd = cwd,
                prompt = prompt?.trim()?.takeIf { it.isNotEmpty() },
                approvalPolicy = cur.approvalPolicy.ifBlank { null },
            ),
        )
        if (!sent) {
            stateFlow.update { it.copy(handoffLoading = false, error = channelClosedErrorMessage()) }
        }
        return sent
    }

    fun crossReview(reviewerAgentId: String? = null, prompt: String? = null): Boolean {
        if (isClosed()) return false
        val cur = stateFlow.value
        val cwd = cur.selectedCwd.trim()
        if (cwd.isEmpty()) {
            stateFlow.update { it.copy(error = workspaceRequiredErrorMessage()) }
            return false
        }
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(error = channelClosedErrorMessage()) }
            return false
        }
        stateFlow.update { it.copy(reviewLoading = true, error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_CROSS_REVIEW,
                requestId = Wire.newId(),
                cwd = cwd,
                agentId = reviewerAgentId?.takeIf { it.isNotBlank() },
                sourceAgentId = cur.selectedAgentId.ifBlank { null },
                prompt = prompt?.trim()?.takeIf { it.isNotEmpty() },
            ),
        )
        if (!sent) {
            stateFlow.update { it.copy(reviewLoading = false, error = channelClosedErrorMessage()) }
        }
        return sent
    }

    fun clearReviewResult() {
        stateFlow.update { it.copy(reviewResult = null, reviewLoading = false) }
    }

    fun fixReviewFindings(findings: List<AgentReviewFinding>): Boolean {
        val prompt = buildReviewFixPrompt(findings)
        if (prompt.isEmpty()) return false
        return sendAgentPrompt(prompt)
    }

    fun enqueuePrompt(prompt: String): Boolean {
        if (isClosed()) return false
        val trimmed = prompt.trim()
        if (trimmed.isEmpty()) return false
        if (!stateFlow.value.isRunning && !stateFlow.value.externalInProgress) {
            return sendAgentPrompt(trimmed)
        }
        stateFlow.update { st ->
            if (st.queuedPrompts.size >= 8) st else st.copy(queuedPrompts = st.queuedPrompts + trimmed)
        }
        return true
    }

    fun removeQueuedPrompt(index: Int) {
        stateFlow.update { st ->
            if (index !in st.queuedPrompts.indices) st
            else st.copy(queuedPrompts = st.queuedPrompts.toMutableList().apply { removeAt(index) })
        }
    }

    fun clearQueuedPrompts() {
        stateFlow.update { it.copy(queuedPrompts = emptyList(), pendingSteerPrompt = "") }
    }

    fun steerPrompt(prompt: String): Boolean {
        if (isClosed()) return false
        val trimmed = prompt.trim()
        if (trimmed.isEmpty()) return false
        val activeRun = stateFlow.value.activeRunId
        if (activeRun.isNullOrBlank()) {
            return sendAgentPrompt(trimmed)
        }
        // Keep activeRunId intact until the host acknowledges cancel via turn_done/error
        // so the steered run never races with the host's in-flight teardown (run_already_active).
        stateFlow.update { it.copy(pendingSteerPrompt = trimmed) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_CANCEL,
                requestId = Wire.newId(),
                runId = activeRun,
            ),
        )
        if (!sent) {
            stateFlow.update {
                AgentStreamReducer.onCancelRequested(it).copy(
                    pendingSteerPrompt = "",
                    error = channelClosedErrorMessage(),
                )
            }
        }
        return sent
    }

    private fun drainNextQueuedOrSteerPrompt(wasCancelled: Boolean = false) {
        if (isClosed() || !isChannelOpen()) return
        val cur = stateFlow.value
        if (cur.isRunning || cur.externalInProgress) return
        val nextPrompt: String? = when {
            cur.pendingSteerPrompt.isNotBlank() -> {
                val p = cur.pendingSteerPrompt
                stateFlow.update { it.copy(pendingSteerPrompt = "") }
                p
            }
            !wasCancelled && cur.queuedPrompts.isNotEmpty() -> {
                val p = cur.queuedPrompts.first()
                stateFlow.update { it.copy(queuedPrompts = it.queuedPrompts.drop(1)) }
                p
            }
            else -> null
        }
        if (!nextPrompt.isNullOrBlank()) {
            sendAgentPrompt(nextPrompt)
        }
    }

    fun setUseWorktree(enabled: Boolean) {
        stateFlow.update { it.copy(useWorktree = enabled) }
    }

    fun manageAgent(action: String, payload: AgentManagePayload? = null): Boolean {
        if (isClosed()) return false
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(manageBusy = false, manageError = channelClosedErrorMessage()) }
            return false
        }
        stateFlow.update { it.copy(manageBusy = true, manageError = null, manageStatus = "") }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_MANAGE_AGENT,
                requestId = "mgr-" + Wire.newId().take(12),
                manageAction = action,
                managePayload = payload,
            ),
        )
        if (!sent) {
            stateFlow.update { it.copy(manageBusy = false, manageError = channelClosedErrorMessage()) }
        }
        return sent
    }

    fun manageToggleAgent(agentId: String, enabled: Boolean): Boolean =
        manageAgent(Wire.AGENT_MANAGE_TOGGLE_AGENT, AgentManagePayload(agentId = agentId, enabled = enabled))

    fun manageAddCustomAgent(name: String, binaryPath: String, customMode: String, argsRaw: String): Boolean {
        val cleanName = name.trim()
        val cleanBin = binaryPath.trim()
        if (cleanName.isEmpty() || cleanBin.isEmpty()) return false
        val tokens = argsRaw.trim().split(Regex("\\s+")).filter { it.isNotEmpty() }
        val payload = when (customMode.trim().lowercase()) {
            "acp" -> AgentManagePayload(name = cleanName, binaryPath = cleanBin, customMode = "acp", acpArgs = tokens, enabled = true)
            "prompt_flag" -> AgentManagePayload(name = cleanName, binaryPath = cleanBin, customMode = "prompt_flag", promptArgs = tokens, enabled = true)
            else -> AgentManagePayload(name = cleanName, binaryPath = cleanBin, customMode = "pty_only", ptyArgs = tokens, enabled = true)
        }
        return manageAgent(Wire.AGENT_MANAGE_UPSERT_CUSTOM, payload)
    }

    fun manageRemoveCustomAgent(agentId: String): Boolean =
        manageAgent(Wire.AGENT_MANAGE_REMOVE_CUSTOM, AgentManagePayload(agentId = agentId))

    fun manageSetExternalGuest(allow: Boolean): Boolean =
        manageAgent(Wire.AGENT_MANAGE_SET_POLICY, AgentManagePayload(allowExternalGuest = allow))

    fun manageRedetect(): Boolean = manageAgent(Wire.AGENT_MANAGE_REDETECT, null)

    fun requestGitStatus(): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        val cwd = stateFlow.value.effectiveInspectionCwd
        if (cwd.isEmpty()) return false
        stateFlow.update { it.copy(gitStatusLoading = true) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_GIT_STATUS,
                requestId = "git-" + Wire.newId().take(12),
                cwd = cwd,
            ),
        )
        if (!sent) stateFlow.update { it.copy(gitStatusLoading = false) }
        return sent
    }

    fun stageGitFile(path: String, staged: Boolean): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        val cwd = stateFlow.value.effectiveInspectionCwd
        if (cwd.isEmpty()) return false
        stateFlow.update { it.copy(gitActionBusy = true, gitActionNotice = "", error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_GIT_STAGE,
                requestId = "git-" + Wire.newId().take(12),
                cwd = cwd,
                path = path.trim().ifEmpty { null },
                staged = staged,
            ),
        )
        if (!sent) stateFlow.update { it.copy(gitActionBusy = false, error = channelClosedErrorMessage()) }
        return sent
    }

    fun commitGit(message: String): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        val cwd = stateFlow.value.effectiveInspectionCwd
        val clean = message.trim()
        if (cwd.isEmpty() || clean.isEmpty()) return false
        stateFlow.update { it.copy(gitActionBusy = true, gitActionNotice = "", error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_GIT_COMMIT,
                requestId = "git-" + Wire.newId().take(12),
                cwd = cwd,
                commitMessage = clean,
            ),
        )
        if (!sent) stateFlow.update { it.copy(gitActionBusy = false, error = channelClosedErrorMessage()) }
        return sent
    }

    fun checkoutGitBranch(branch: String, create: Boolean): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        val cwd = stateFlow.value.effectiveInspectionCwd
        val clean = branch.trim()
        if (cwd.isEmpty() || clean.isEmpty()) return false
        stateFlow.update { it.copy(gitActionBusy = true, gitActionNotice = "", error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_GIT_CHECKOUT,
                requestId = "git-" + Wire.newId().take(12),
                cwd = cwd,
                branch = clean,
                createBranch = create,
            ),
        )
        if (!sent) stateFlow.update { it.copy(gitActionBusy = false, error = channelClosedErrorMessage()) }
        return sent
    }

    fun launchArena(agentIds: List<String>, prompt: String): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        val cur = stateFlow.value
        val cwd = cur.selectedCwd.trim()
        val cleanPrompt = prompt.trim()
        if (cwd.isEmpty() || cleanPrompt.isEmpty() || agentIds.size < 2) return false
        stateFlow.update { it.copy(arenaRunning = true, arenaError = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_ARENA_RUN,
                requestId = "arn-" + Wire.newId().take(12),
                cwd = cwd,
                agentIds = agentIds,
                prompt = cleanPrompt,
                approvalPolicy = cur.approvalPolicy.ifBlank { null },
            ),
        )
        if (!sent) stateFlow.update { it.copy(arenaRunning = false, arenaError = channelClosedErrorMessage()) }
        return sent
    }

    fun requestWorktrees(): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        val cwd = stateFlow.value.selectedCwd.trim()
        if (cwd.isEmpty()) return false
        stateFlow.update { it.copy(worktreesLoading = true) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_WORKTREE_LIST,
                requestId = "wkt-" + Wire.newId().take(12),
                cwd = cwd,
            ),
        )
        if (!sent) stateFlow.update { it.copy(worktreesLoading = false) }
        return sent
    }

    fun applyWorktree(path: String): Boolean {
        if (isClosed() || !isChannelOpen() || path.isBlank()) return false
        val cwd = stateFlow.value.selectedCwd.trim()
        if (cwd.isEmpty()) return false
        stateFlow.update { it.copy(worktreeActionBusy = true, error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_WORKTREE_APPLY,
                requestId = "wkt-" + Wire.newId().take(12),
                cwd = cwd,
                worktreePath = path,
            ),
        )
        if (!sent) stateFlow.update { it.copy(worktreeActionBusy = false, error = channelClosedErrorMessage()) }
        return sent
    }

    fun removeWorktree(path: String): Boolean {
        if (isClosed() || !isChannelOpen() || path.isBlank()) return false
        val cwd = stateFlow.value.selectedCwd.trim()
        if (cwd.isEmpty()) return false
        stateFlow.update { it.copy(worktreeActionBusy = true, error = null) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_WORKTREE_REMOVE,
                requestId = "wkt-" + Wire.newId().take(12),
                cwd = cwd,
                worktreePath = path,
            ),
        )
        if (!sent) stateFlow.update { it.copy(worktreeActionBusy = false, error = channelClosedErrorMessage()) }
        return sent
    }

    fun requestWorkspaceContext(): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        val cwd = stateFlow.value.selectedCwd.trim()
        if (cwd.isEmpty()) return false
        stateFlow.update { it.copy(workspaceContextLoading = true) }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_WORKSPACE_CONTEXT,
                requestId = "ctx-" + Wire.newId().take(12),
                cwd = cwd,
            ),
        )
        if (!sent) stateFlow.update { it.copy(workspaceContextLoading = false) }
        return sent
    }

    fun togglePinSession(item: AgentHistoryItem): Boolean {
        if (isClosed() || !isChannelOpen() || item.conversationId.isBlank()) return false
        return sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_SESSION_META_UPDATE,
                requestId = Wire.newId(),
                agentId = item.agentId.ifBlank { stateFlow.value.selectedAgentId },
                conversationId = item.conversationId,
                pinned = !item.pinned,
            ),
        )
    }

    fun deleteSession(item: AgentHistoryItem): Boolean {
        if (isClosed() || !isChannelOpen() || item.conversationId.isBlank()) return false
        return sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_SESSION_META_UPDATE,
                requestId = Wire.newId(),
                agentId = item.agentId.ifBlank { stateFlow.value.selectedAgentId },
                conversationId = item.conversationId,
                deleted = true,
            ),
        )
    }

    fun formatTranscriptMarkdown(): String = formatAgentTranscriptMarkdown(stateFlow.value)

    private fun handleArtifactMeta(msg: AgentMessage) {
        val dl = synchronized(lock) { artifactAssembler.onMeta(msg) } ?: return
        val isSnap = synchronized(lock) {
            !msg.requestId.isNullOrBlank() && msg.requestId == lastSnapshotRequestId
        } || dl.artifact.kind.equals("snapshot", ignoreCase = true)
        stateFlow.update { st ->
            val nextMap = st.downloadedArtifacts + (dl.artifact.id to dl)
            if (isSnap) {
                st.copy(pendingHostSnapshot = dl, downloadedArtifacts = nextMap)
            } else {
                st.copy(downloadedArtifacts = nextMap)
            }
        }
    }

    private fun handleArtifactChunk(msg: AgentMessage) {
        val errDl = synchronized(lock) { artifactAssembler.onChunk(msg) } ?: return
        stateFlow.update { st ->
            val nextMap = st.downloadedArtifacts + (errDl.artifact.id to errDl)
            val isSnap = st.pendingHostSnapshot?.artifact?.id == errDl.artifact.id
            st.copy(
                downloadedArtifacts = nextMap,
                pendingHostSnapshot = if (isSnap) errDl else st.pendingHostSnapshot,
                snapshotLoading = if (isSnap) false else st.snapshotLoading,
                error = errDl.error ?: st.error,
            )
        }
    }

    private fun handleArtifactDone(msg: AgentMessage) {
        val dl = synchronized(lock) { artifactAssembler.onDone(msg) } ?: return
        stateFlow.update { st ->
            val nextMap = st.downloadedArtifacts + (dl.artifact.id to dl)
            val isSnap = st.pendingHostSnapshot?.artifact?.id == dl.artifact.id ||
                dl.artifact.kind.equals("snapshot", ignoreCase = true)
            st.copy(
                downloadedArtifacts = nextMap,
                pendingHostSnapshot = if (isSnap) dl else st.pendingHostSnapshot,
                snapshotLoading = if (isSnap) false else st.snapshotLoading,
                error = dl.error ?: st.error,
            )
        }
    }

    private fun resetAndClosePtyState() {
        closePtyInternal()
        resetPtyVisualState()
    }

    private fun resetPtyVisualState() {
        terminalScreen.reset()
        stateFlow.update {
            it.copy(
                ptyOpening = false,
                ptyReady = false,
                ptyExited = false,
                ptyExitCode = null,
                ptyLines = emptyList(),
                ptyTitle = "",
                ptyAppCursorKeys = false,
                error = null,
            )
        }
    }

    private fun openPtyInternal(cur: AgentSessionState) {
        val selected = cur.selectedAgent
        if (selected == null || !selected.isSelectable || cur.selectedCwd.isBlank() || isClosed()) return
        if (!isChannelOpen()) {
            stateFlow.update { it.copy(ptyOpening = false, ptyReady = false, error = channelClosedErrorMessage()) }
            return
        }
        val reqId = Wire.newId()
        val (cols, rows, gen) = synchronized(lock) {
            ptyOpenActive = true
            ptyOpening = true
            ptyReady = false
            activePtyRequestId = reqId
            ptyOpenedAgentId = selected.id
            ptyOpenedCwd = cur.selectedCwd
            ptyOpenedConvId = cur.conversationId
            ptyOpenedCols = ptyCols
            ptyOpenedRows = ptyRows
            ptyGeneration++
            ptyPublishScheduledGen = -1L
            Triple(ptyCols, ptyRows, ptyGeneration)
        }
        stateFlow.update {
            it.copy(
                ptyOpening = true,
                ptyReady = false,
                ptyExited = false,
                ptyExitCode = null,
                ptyModel = cur.selectedModel,
                ptyEffort = cur.selectedEffort,
                error = null,
            )
        }
        val sent = sendMessage(
            AgentMessage(
                type = Wire.AGENT_MSG_PTY_OPEN,
                requestId = reqId,
                agentId = selected.id,
                cwd = cur.selectedCwd,
                conversationId = cur.conversationId.ifEmpty { null },
                mode = cur.selectedMode.ifEmpty { null },
                model = cur.selectedModel.ifEmpty { null },
                reasoningEffort = cur.selectedEffort.ifEmpty { null },
                cols = cols,
                rows = rows,
            ),
        )
        if (!sent) {
            synchronized(lock) {
                if (ptyGeneration == gen) {
                    ptyOpenActive = false
                    ptyOpening = false
                    ptyReady = false
                    activePtyRequestId = null
                    ptyGeneration++
                    ptyPublishScheduledGen = -1L
                }
            }
            stateFlow.update { it.copy(ptyOpening = false, ptyReady = false, error = channelClosedErrorMessage()) }
        }
    }

    private fun closePtyInternal() {
        val wasOpen = synchronized(lock) {
            val active = ptyOpenActive
            ptyOpenActive = false
            ptyOpening = false
            ptyReady = false
            activePtyRequestId = null
            ptyOpenedAgentId = ""
            ptyOpenedCwd = ""
            ptyOpenedConvId = ""
            ptyGeneration++
            ptyPublishScheduledGen = -1L
            active
        }
        if (wasOpen) {
            sendMessage(AgentMessage(type = Wire.AGENT_MSG_PTY_CLOSE))
        }
    }

    private fun schedulePtySnapshotPublish(gen: Long) {
        val shouldSchedule = synchronized(lock) {
            if (!ptyOpenActive || !ptyReady || ptyOpening || ptyGeneration != gen || ptyPublishScheduledGen == gen) {
                false
            } else {
                ptyPublishScheduledGen = gen
                true
            }
        }
        if (!shouldSchedule) return
        postDelayedMain(33L) {
            val stillCurrent = synchronized(lock) {
                if (ptyPublishScheduledGen == gen) {
                    ptyPublishScheduledGen = -1L
                }
                ptyOpenActive && ptyReady && !ptyOpening && ptyGeneration == gen
            }
            if (!stillCurrent || isClosed()) return@postDelayedMain
            val snap = terminalScreen.snapshot()
            stateFlow.update { AgentStreamReducer.onPtySnapshot(it, snap) }
        }
    }

    private fun isUploadCancelled(uploadId: String): Boolean =
        synchronized(lock) { uploadId in cancelledUploadIds }

    private fun cancelPendingUploadsOnHost(attachments: List<AgentAttachmentItem>) {
        if (attachments.isEmpty()) return
        synchronized(lock) {
            attachments.forEach { cancelledUploadIds.add(it.id) }
        }
        if (isClosed() || !isChannelOpen()) return
        attachments.forEach { att ->
            sendMessage(
                AgentMessage(
                    type = Wire.AGENT_MSG_UPLOAD_CANCEL,
                    requestId = Wire.newId(),
                    uploadId = att.id,
                ),
            )
        }
    }

    private fun sendMessage(msg: AgentMessage): Boolean {
        if (isClosed() || !isChannelOpen()) return false
        val payload = encodeChecked(msg) ?: return false
        return sendRaw(payload)
    }

    private fun encodeChecked(msg: AgentMessage): ByteArray? {
        val encoded = Wire.json.encodeToString(AgentMessage.serializer(), msg)
        val bytes = encoded.toByteArray(Charsets.UTF_8)
        if (bytes.size > Wire.AGENT_MAX_MESSAGE_BYTES) return null
        return bytes
    }
}

private val AGENT_IMAGE_EXTS = setOf(
    "png", "jpg", "jpeg", "gif", "webp", "bmp", "heic", "heif", "tif", "tiff", "avif", "svg",
)

internal fun sanitizeAttachmentFileName(raw: String): String {
    val base = raw.substringAfterLast('/').substringAfterLast('\\').trim()
    val sb = StringBuilder(base.length)
    for (ch in base) {
        if (ch.code < 0x20 || ch == '/' || ch == '\\' || ch == ':' || ch == '*' || ch == '?' || ch == '"' || ch == '<' || ch == '>' || ch == '|') {
            sb.append('_')
        } else {
            sb.append(ch)
        }
    }
    val cleaned = sb.toString().trim().trim('.')
    if (cleaned.isEmpty()) return "attachment"
    return if (cleaned.length > 120) cleaned.take(120) else cleaned
}

internal fun isImageAttachmentFile(name: String, mimeType: String): Boolean {
    if (mimeType.trim().lowercase().startsWith("image/")) return true
    val ext = name.substringAfterLast('.', "").lowercase()
    return ext in AGENT_IMAGE_EXTS
}
