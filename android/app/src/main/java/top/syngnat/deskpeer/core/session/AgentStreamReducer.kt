package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.AgentApprovalRequest
import top.syngnat.deskpeer.core.model.AgentArenaEntry
import top.syngnat.deskpeer.core.model.AgentArtifact
import top.syngnat.deskpeer.core.model.AgentCatalog
import top.syngnat.deskpeer.core.model.AgentDescriptor
import top.syngnat.deskpeer.core.model.AgentDirEntry
import top.syngnat.deskpeer.core.model.AgentDiscoveredWorkspace
import top.syngnat.deskpeer.core.model.AgentEscalateHint
import top.syngnat.deskpeer.core.model.AgentFileMatch
import top.syngnat.deskpeer.core.model.AgentFilePreview
import top.syngnat.deskpeer.core.model.AgentGitDiff
import top.syngnat.deskpeer.core.model.AgentGitStatus
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.model.AgentHostEntry
import top.syngnat.deskpeer.core.model.AgentHostRoot
import top.syngnat.deskpeer.core.model.AgentMessage
import top.syngnat.deskpeer.core.model.AgentQuestionRequest
import top.syngnat.deskpeer.core.model.AgentReviewResult
import top.syngnat.deskpeer.core.model.AgentStreamEvent
import top.syngnat.deskpeer.core.model.AgentTaskSummary
import top.syngnat.deskpeer.core.model.AgentWorkspaceContext
import top.syngnat.deskpeer.core.model.AgentWorktreeInfo
import top.syngnat.deskpeer.core.model.Wire

enum class AgentInteractionMode {
    CHAT,
    PTY,
}

enum class AgentMessageRole {
    USER,
    ASSISTANT,
}

enum class AgentToolStatus {
    RUNNING,
    DONE,
    ERROR,
}

data class AgentToolCard(
    val id: String,
    val name: String,
    val summary: String = "",
    val output: String = "",
    val status: AgentToolStatus = AgentToolStatus.RUNNING,
)

data class AgentAttachmentItem(
    val id: String,
    val name: String,
    val mimeType: String = "",
    val size: Long = 0L,
    val isImage: Boolean = false,
    val relPath: String = "",
    val hostPath: String = "",
    val uploading: Boolean = false,
    val progress: Float = 0f,
    val ready: Boolean = false,
    val error: String? = null,
)

data class AgentChatMessage(
    val id: String,
    val role: AgentMessageRole,
    val runId: String? = null,
    val agentId: String = "",
    val agentName: String = "",
    val text: String = "",
    val attachments: List<AgentAttachmentItem> = emptyList(),
    val thinking: String = "",
    val tools: List<AgentToolCard> = emptyList(),
    val model: String = "",
    val statusText: String = "",
    val error: String? = null,
    val durationMs: Long = 0L,
    val inputTokens: Int = 0,
    val outputTokens: Int = 0,
    val streaming: Boolean = false,
    val checkpointId: String = "",
    val changedFiles: Int = 0,
    val additions: Int = 0,
    val deletions: Int = 0,
    val pendingApproval: AgentApprovalRequest? = null,
    val approvals: List<AgentApprovalRequest> = emptyList(),
    val pendingQuestion: AgentQuestionRequest? = null,
    val questions: List<AgentQuestionRequest> = emptyList(),
    val artifacts: List<AgentArtifact> = emptyList(),
    val escalateHint: AgentEscalateHint? = null,
    val activePhase: String = "",
    val startedAtMs: Long = 0L,
    val cancelled: Boolean = false,
) {
    val effectiveApprovals: List<AgentApprovalRequest>
        get() = if (approvals.isNotEmpty()) approvals else listOfNotNull(pendingApproval)

    val effectiveQuestions: List<AgentQuestionRequest>
        get() = if (questions.isNotEmpty()) questions else listOfNotNull(pendingQuestion)
}

data class AgentSessionSnapshot(
    val selectedAgentId: String = "",
    val selectedCwd: String = "",
    val selectedMode: String = "",
    val selectedModelByAgent: Map<String, String> = emptyMap(),
    val selectedEffortByAgent: Map<String, String> = emptyMap(),
    val conversationId: String = "",
    val messages: List<AgentChatMessage> = emptyList(),
    val interactionMode: AgentInteractionMode = AgentInteractionMode.CHAT,
    val activeTaskId: String = "",
    val lastTaskSeq: Long = 0L,
    val approvalPolicy: String = Wire.AGENT_APPROVAL_POLICY_BALANCED,
    val activeWorktreePath: String = "",
    val activeWorktreeBranch: String = "",
)

data class AgentSessionState(
    val catalogLoaded: Boolean = false,
    val catalogLoading: Boolean = false,
    val catalogError: String? = null,
    val agents: List<AgentDescriptor> = emptyList(),
    val allowedRoots: List<String> = emptyList(),
    val discoveredWorkspaces: List<AgentDiscoveredWorkspace> = emptyList(),
    val canManageRoots: Boolean = false,
    val addingRootPath: String? = null,
    val dirs: List<AgentDirEntry> = emptyList(),
    val browsingDir: String = "",
    val dirsLoadedFor: String = "",
    val dirsLoading: Boolean = false,
    val history: List<AgentHistoryItem> = emptyList(),
    val selectedAgentId: String = "",
    val selectedCwd: String = "",
    val selectedMode: String = "",
    val selectedModelByAgent: Map<String, String> = emptyMap(),
    val selectedEffortByAgent: Map<String, String> = emptyMap(),
    val conversationId: String = "",
    val interactionMode: AgentInteractionMode = AgentInteractionMode.CHAT,
    val messages: List<AgentChatMessage> = emptyList(),
    val pendingAttachments: List<AgentAttachmentItem> = emptyList(),
    val activeRunId: String? = null,
    val discardedRunIds: Set<String> = emptySet(),
    val status: String = "",
    val error: String? = null,
    val ptyOpening: Boolean = false,
    val ptyReady: Boolean = false,
    val ptyExited: Boolean = false,
    val ptyExitCode: Int? = null,
    val ptyLines: List<String> = emptyList(),
    val ptyTitle: String = "",
    val ptyModel: String = "",
    val ptyEffort: String = "",
    val ptyAppCursorKeys: Boolean = false,
    val approvalPolicy: String = Wire.AGENT_APPROVAL_POLICY_BALANCED,
    val supportsSnapshot: Boolean = false,
    val supportsTasks: Boolean = false,
    val tasks: List<AgentTaskSummary> = emptyList(),
    val activeTaskId: String = "",
    val lastTaskSeq: Long = 0L,
    val tasksLoading: Boolean = false,
    val gitDiff: AgentGitDiff? = null,
    val gitDiffLoading: Boolean = false,
    val revertingPath: String? = null,
    val rollingBackCheckpointId: String? = null,
    val filePreview: AgentFilePreview? = null,
    val filePreviewLoading: Boolean = false,
    val fileSearchQuery: String = "",
    val fileSearchResults: List<AgentFileMatch> = emptyList(),
    val fileSearchLoading: Boolean = false,
    val snapshotLoading: Boolean = false,
    val pendingHostSnapshot: AgentArtifactDownload? = null,
    val downloadedArtifacts: Map<String, AgentArtifactDownload> = emptyMap(),
    val reviewResult: AgentReviewResult? = null,
    val reviewLoading: Boolean = false,
    val handoffLoading: Boolean = false,
    val hostBrowsePath: String = "",
    val hostBrowseParent: String = "",
    val hostBrowseRoots: List<AgentHostRoot> = emptyList(),
    val hostBrowseEntries: List<AgentHostEntry> = emptyList(),
    val hostBrowseLoading: Boolean = false,
    val hostBrowseTruncated: Boolean = false,
    val hostBrowseError: String? = null,
    val canManageAgents: Boolean = false,
    val allowExternalGuest: Boolean = false,
    val agentEnabled: Boolean = false,
    val manageBusy: Boolean = false,
    val manageStatus: String = "",
    val manageError: String? = null,
    val queuedPrompts: List<String> = emptyList(),
    val pendingSteerPrompt: String = "",
    val externalInProgress: Boolean = false,
    val useWorktree: Boolean = false,
    val activeWorktreePath: String = "",
    val activeWorktreeBranch: String = "",
    val gitStatus: AgentGitStatus? = null,
    val gitStatusLoading: Boolean = false,
    val gitActionBusy: Boolean = false,
    val gitActionNotice: String = "",
    val worktrees: List<AgentWorktreeInfo> = emptyList(),
    val worktreesLoading: Boolean = false,
    val worktreeActionBusy: Boolean = false,
    val arenaRunning: Boolean = false,
    val arenaEntries: List<AgentArenaEntry> = emptyList(),
    val arenaError: String? = null,
    val workspaceContext: AgentWorkspaceContext? = null,
    val workspaceContextLoading: Boolean = false,
) {
    val selectedAgent: AgentDescriptor?
        get() = agents.firstOrNull { it.id == selectedAgentId }

    val selectedModel: String
        get() = selectedModelByAgent[selectedAgentId].orEmpty()

    val selectedEffort: String
        get() = selectedEffortByAgent[selectedAgentId].orEmpty()

    val effectiveReasoningEfforts: List<String>
        get() = selectedAgent?.effectiveEffortsFor(selectedModel)?.first.orEmpty()

    val effectiveDefaultEffort: String
        get() = selectedAgent?.effectiveEffortsFor(selectedModel)?.second.orEmpty()

    val ptyModelOrEffortChanged: Boolean
        get() = ptyReady && !ptyExited && (selectedModel != ptyModel || selectedEffort != ptyEffort)

    val hasSelectableAgent: Boolean
        get() = selectedAgent?.isSelectable == true

    val hasUploadingAttachments: Boolean
        get() = pendingAttachments.any { it.uploading }

    val hasReadyAttachments: Boolean
        get() = pendingAttachments.any { it.ready && it.error.isNullOrBlank() }

    val canSend: Boolean
        get() = hasSelectableAgent && selectedCwd.isNotBlank() && !isRunning && !hasUploadingAttachments

    val supportsStream: Boolean
        get() = selectedAgent?.supportsStream ?: true

    val supportsPty: Boolean
        get() = selectedAgent?.supportsPty ?: true

    val isRunning: Boolean
        get() = !activeRunId.isNullOrBlank()

    val effectiveInspectionCwd: String
        get() = activeWorktreePath.trim().ifEmpty { selectedCwd.trim() }
}

sealed interface AgentContentBlock {
    data class Prose(val text: String) : AgentContentBlock
    data class Code(val language: String, val code: String) : AgentContentBlock
}

data class AgentErrorMatch(
    val matchesPty: Boolean = false,
    val matchesListDirs: Boolean = false,
    val matchesCatalog: Boolean = false,
    val matchesAddRoot: Boolean = false,
    val matchesHostBrowse: Boolean = false,
)

object AgentStreamReducer {
    const val MAX_TOOL_OUTPUT_BYTES = 64 * 1024
    const val MAX_THINKING_BYTES = 128 * 1024
    const val MAX_MESSAGE_TEXT_BYTES = 512 * 1024
    private const val TRUNCATION_PREFIX = "…(truncated)\n"
    private const val TRUNCATION_SUFFIX = "\n…(truncated)"
    private val TRUNCATION_PREFIX_BYTES = TRUNCATION_PREFIX.toByteArray(Charsets.UTF_8).size
    private val TRUNCATION_SUFFIX_BYTES = TRUNCATION_SUFFIX.toByteArray(Charsets.UTF_8).size
    private const val MAX_DISCARDED_RUN_IDS = 32

    fun fromSnapshot(snapshot: AgentSessionSnapshot?): AgentSessionState {
        if (snapshot == null) return AgentSessionState()
        val keepRunningTools = snapshot.activeTaskId.isNotBlank()
        val settledMessages = snapshot.messages.map { msg ->
            if (msg.streaming) {
                msg.copy(
                    streaming = false,
                    activePhase = "",
                    statusText = "",
                    tools = if (keepRunningTools) {
                        msg.tools
                    } else {
                        msg.tools.map { t ->
                            if (t.status == AgentToolStatus.RUNNING) t.copy(status = AgentToolStatus.ERROR) else t
                        }
                    },
                )
            } else {
                msg
            }
        }
        return AgentSessionState(
            selectedAgentId = snapshot.selectedAgentId,
            selectedCwd = snapshot.selectedCwd,
            browsingDir = snapshot.selectedCwd,
            selectedMode = snapshot.selectedMode,
            selectedModelByAgent = snapshot.selectedModelByAgent,
            selectedEffortByAgent = snapshot.selectedEffortByAgent,
            conversationId = snapshot.conversationId,
            messages = settledMessages,
            interactionMode = snapshot.interactionMode,
            activeTaskId = snapshot.activeTaskId,
            lastTaskSeq = snapshot.lastTaskSeq,
            approvalPolicy = normalizeApprovalPolicy(snapshot.approvalPolicy),
            activeWorktreePath = snapshot.activeWorktreePath,
            activeWorktreeBranch = snapshot.activeWorktreeBranch,
        )
    }

    fun toSnapshot(state: AgentSessionState): AgentSessionSnapshot = AgentSessionSnapshot(
        selectedAgentId = state.selectedAgentId,
        selectedCwd = state.selectedCwd,
        selectedMode = state.selectedMode,
        selectedModelByAgent = state.selectedModelByAgent,
        selectedEffortByAgent = state.selectedEffortByAgent,
        conversationId = state.conversationId,
        messages = state.messages,
        interactionMode = state.interactionMode,
        activeTaskId = state.activeTaskId,
        lastTaskSeq = state.lastTaskSeq,
        approvalPolicy = state.approvalPolicy,
        activeWorktreePath = state.activeWorktreePath,
        activeWorktreeBranch = state.activeWorktreeBranch,
    )

    fun reduce(
        state: AgentSessionState,
        message: AgentMessage,
        defaultErrorMessage: String = "",
        resolveErrorCode: (String?) -> String? = { null },
        preferredAddedRoot: String? = null,
        errorMatch: AgentErrorMatch? = null,
    ): AgentSessionState {
        return when (message.type.trim().lowercase()) {
            Wire.AGENT_MSG_CATALOG -> reduceCatalog(state, message, preferredAddedRoot)
            Wire.AGENT_MSG_DIRS -> {
                val resolvedDir = message.cwd?.takeIf { it.isNotBlank() } ?: state.browsingDir
                state.copy(
                    dirs = message.dirs.orEmpty(),
                    browsingDir = resolvedDir,
                    dirsLoadedFor = resolvedDir,
                    dirsLoading = false,
                    error = null,
                )
            }
            Wire.AGENT_MSG_HISTORY -> state.copy(
                history = sortHistoryPinnedFirst(message.sessions.orEmpty()),
            )
            Wire.AGENT_MSG_HISTORY_MESSAGES -> reduceHistoryMessages(state, message)
            Wire.AGENT_MSG_EVENT -> reduceEvent(state, message, defaultErrorMessage)
            Wire.AGENT_MSG_PTY_READY -> state.copy(
                ptyOpening = false,
                ptyReady = true,
                ptyExited = false,
                ptyExitCode = null,
                error = null,
                status = "",
            )
            Wire.AGENT_MSG_PTY_EXIT -> state.copy(
                ptyOpening = false,
                ptyReady = false,
                ptyExited = true,
                ptyExitCode = message.exitCode ?: 0,
            )
            Wire.AGENT_MSG_UPLOAD_ACK -> reduceUploadAck(state, message)
            Wire.AGENT_MSG_ERROR -> reduceError(state, message, defaultErrorMessage, resolveErrorCode, errorMatch)
            else -> AgentCockpitReducer.reduceCockpitMessage(state, message, defaultErrorMessage) ?: state
        }
    }

    fun onAttachmentUploadStarted(
        state: AgentSessionState,
        item: AgentAttachmentItem,
    ): AgentSessionState = state.copy(
        pendingAttachments = state.pendingAttachments.filterNot { it.id == item.id } + item,
        error = null,
    )

    fun onAttachmentUploadProgress(
        state: AgentSessionState,
        uploadId: String,
        progress: Float,
    ): AgentSessionState = state.copy(
        pendingAttachments = state.pendingAttachments.map { att ->
            if (att.id == uploadId && att.uploading) {
                att.copy(progress = progress.coerceIn(0f, 1f))
            } else {
                att
            }
        },
    )

    fun onAttachmentUploadFailed(
        state: AgentSessionState,
        uploadId: String,
        errText: String,
    ): AgentSessionState {
        val cleaned = errText.trim().ifBlank { null }
        return state.copy(
            pendingAttachments = state.pendingAttachments.map { att ->
                if (att.id == uploadId) {
                    att.copy(uploading = false, ready = false, error = cleaned)
                } else {
                    att
                }
            },
            error = cleaned ?: state.error,
        )
    }

    fun onAttachmentRemoved(
        state: AgentSessionState,
        uploadId: String,
    ): AgentSessionState = state.copy(
        pendingAttachments = state.pendingAttachments.filterNot { it.id == uploadId },
    )

    fun onPromptSubmitted(
        state: AgentSessionState,
        runId: String,
        prompt: String,
        attachments: List<AgentAttachmentItem> = emptyList(),
        clearPendingAttachments: Boolean = true,
    ): AgentSessionState {
        val trimmed = prompt.trim()
        if (trimmed.isEmpty() && attachments.isEmpty()) return state
        val agentId = state.selectedAgentId
        val agentName = state.selectedAgent?.name?.ifBlank { agentId } ?: agentId
        val userMsg = AgentChatMessage(
            id = "user-$runId",
            role = AgentMessageRole.USER,
            runId = runId,
            text = trimmed,
            attachments = attachments,
            streaming = false,
        )
        val assistantMsg = AgentChatMessage(
            id = "assistant-$runId",
            role = AgentMessageRole.ASSISTANT,
            runId = runId,
            agentId = agentId,
            agentName = agentName,
            streaming = true,
            activePhase = "starting",
            startedAtMs = System.currentTimeMillis(),
        )
        return state.copy(
            messages = settleExternalLiveHistory(state.messages) + userMsg + assistantMsg,
            pendingAttachments = if (clearPendingAttachments) emptyList() else state.pendingAttachments,
            activeRunId = runId,
            activeTaskId = runId,
            lastTaskSeq = 0L,
            externalInProgress = false,
            activeWorktreePath = if (state.useWorktree) state.activeWorktreePath else "",
            activeWorktreeBranch = if (state.useWorktree) state.activeWorktreeBranch else "",
            error = null,
            status = "",
        )
    }

    fun onSelectAgent(state: AgentSessionState, agentId: String): AgentSessionState {
        val target = state.agents.firstOrNull { it.id == agentId } ?: return state
        if (!target.isSelectable) return state
        val changed = target.id != state.selectedAgentId
        val nextMode = when {
            !changed && state.selectedMode.isNotBlank() && (target.modes.isEmpty() || state.selectedMode in target.modes) -> state.selectedMode
            target.defaultMode.isNotBlank() -> target.defaultMode
            target.modes.isNotEmpty() -> target.modes.first()
            else -> AgentPermissionMode.ASK
        }
        val nextInteractionMode = when {
            !target.supportsStream && target.supportsPty -> AgentInteractionMode.PTY
            target.supportsStream && !target.supportsPty -> AgentInteractionMode.CHAT
            else -> state.interactionMode
        }
        val base = if (changed) discardActiveRun(state) else state
        return base.copy(
            selectedAgentId = target.id,
            selectedMode = nextMode,
            conversationId = if (changed) "" else base.conversationId,
            activeTaskId = if (changed) "" else base.activeTaskId,
            lastTaskSeq = if (changed) 0L else base.lastTaskSeq,
            externalInProgress = if (changed) false else base.externalInProgress,
            activeWorktreePath = if (changed) "" else base.activeWorktreePath,
            activeWorktreeBranch = if (changed) "" else base.activeWorktreeBranch,
            queuedPrompts = if (changed) emptyList() else base.queuedPrompts,
            pendingSteerPrompt = if (changed) "" else base.pendingSteerPrompt,
            interactionMode = nextInteractionMode,
            error = null,
        )
    }

    fun onSelectAgentMode(state: AgentSessionState, mode: String): AgentSessionState =
        state.copy(selectedMode = mode.trim())

    private fun clampEffortForDescriptor(
        descriptor: AgentDescriptor?,
        model: String,
        effort: String,
    ): String {
        val norm = effort.trim().lowercase()
        if (norm.isEmpty() || descriptor == null) return norm
        val supported = descriptor.effectiveEffortsFor(model).first
        if (supported.isEmpty()) return ""
        return supported.firstOrNull { it.equals(norm, ignoreCase = true) }?.trim()?.lowercase().orEmpty()
    }

    fun onSelectAgentModel(state: AgentSessionState, model: String): AgentSessionState {
        val agentId = state.selectedAgentId
        if (agentId.isBlank()) return state
        val trimmed = model.trim()
        val nextModels = state.selectedModelByAgent.toMutableMap()
        if (trimmed.isEmpty()) nextModels.remove(agentId) else nextModels[agentId] = trimmed
        val curEffort = state.selectedEffortByAgent[agentId].orEmpty()
        val clampedEffort = clampEffortForDescriptor(state.selectedAgent, trimmed, curEffort)
        val nextEfforts = state.selectedEffortByAgent.toMutableMap()
        if (clampedEffort.isEmpty()) nextEfforts.remove(agentId) else nextEfforts[agentId] = clampedEffort
        return state.copy(
            selectedModelByAgent = nextModels,
            selectedEffortByAgent = nextEfforts,
        )
    }

    fun onSelectAgentEffort(state: AgentSessionState, effort: String): AgentSessionState {
        val agentId = state.selectedAgentId
        if (agentId.isBlank()) return state
        val clamped = clampEffortForDescriptor(state.selectedAgent, state.selectedModel, effort)
        val nextEfforts = state.selectedEffortByAgent.toMutableMap()
        if (clamped.isEmpty()) nextEfforts.remove(agentId) else nextEfforts[agentId] = clamped
        return state.copy(selectedEffortByAgent = nextEfforts)
    }

    fun onSelectWorkspace(state: AgentSessionState, cwd: String): AgentSessionState {
        val trimmed = cwd.trim()
        if (trimmed.isEmpty()) return state
        val changed = !pathsEqual(trimmed, state.selectedCwd)
        val base = if (changed) discardActiveRun(state) else state
        return base.copy(
            selectedCwd = trimmed,
            browsingDir = trimmed,
            conversationId = if (changed) "" else base.conversationId,
            activeTaskId = if (changed) "" else base.activeTaskId,
            lastTaskSeq = if (changed) 0L else base.lastTaskSeq,
            externalInProgress = if (changed) false else base.externalInProgress,
            activeWorktreePath = if (changed) "" else base.activeWorktreePath,
            activeWorktreeBranch = if (changed) "" else base.activeWorktreeBranch,
            pendingAttachments = if (changed) emptyList() else base.pendingAttachments,
            queuedPrompts = if (changed) emptyList() else base.queuedPrompts,
            pendingSteerPrompt = if (changed) "" else base.pendingSteerPrompt,
            error = null,
        )
    }

    fun onRequestListDirs(state: AgentSessionState, cwd: String): AgentSessionState {
        val target = cwd.trim().ifEmpty { state.browsingDir }
        val changed = !pathsEqual(target, state.browsingDir)
        return state.copy(
            browsingDir = target,
            dirs = if (changed) emptyList() else state.dirs,
            dirsLoading = true,
            error = null,
        )
    }

    fun onOpenConversation(
        state: AgentSessionState,
        item: AgentHistoryItem,
        unavailableError: String = "",
    ): AgentSessionState {
        val targetAgent = if (item.agentId.isNotBlank()) {
            state.agents.firstOrNull { it.id == item.agentId }
        } else {
            state.selectedAgent
        }
        if (targetAgent == null || !targetAgent.isSelectable) {
            val err = targetAgent?.statusReason?.takeIf { it.isNotBlank() }
                ?: unavailableError.takeIf { it.isNotBlank() }
                ?: state.error
            return state.copy(error = err)
        }
        val base = discardActiveRun(state)
        val nextMode = targetAgent.defaultMode.ifBlank { targetAgent.modes.firstOrNull().orEmpty() }
            .ifBlank { base.selectedMode }
        val nextInteractionMode = when {
            !targetAgent.supportsStream && targetAgent.supportsPty -> AgentInteractionMode.PTY
            targetAgent.supportsStream && !targetAgent.supportsPty -> AgentInteractionMode.CHAT
            else -> AgentInteractionMode.CHAT
        }
        return base.copy(
            selectedAgentId = targetAgent.id,
            selectedCwd = item.cwd.ifBlank { base.selectedCwd },
            browsingDir = item.cwd.ifBlank { base.browsingDir },
            selectedMode = nextMode,
            conversationId = item.conversationId,
            interactionMode = nextInteractionMode,
            messages = emptyList(),
            pendingAttachments = emptyList(),
            queuedPrompts = emptyList(),
            pendingSteerPrompt = "",
            activeRunId = null,
            activeTaskId = "",
            lastTaskSeq = 0L,
            externalInProgress = false,
            activeWorktreePath = "",
            activeWorktreeBranch = "",
            status = "",
            error = null,
        )
    }

    fun onNewConversation(state: AgentSessionState): AgentSessionState {
        val base = discardActiveRun(state)
        return base.copy(
            conversationId = "",
            messages = emptyList(),
            pendingAttachments = emptyList(),
            queuedPrompts = emptyList(),
            pendingSteerPrompt = "",
            activeRunId = null,
            activeTaskId = "",
            lastTaskSeq = 0L,
            externalInProgress = false,
            activeWorktreePath = "",
            activeWorktreeBranch = "",
            status = "",
            error = null,
            ptyOpening = false,
            ptyReady = false,
            ptyExited = false,
            ptyExitCode = null,
        )
    }

    fun onSwitchInteractionMode(
        state: AgentSessionState,
        mode: AgentInteractionMode,
    ): AgentSessionState {
        if (mode == AgentInteractionMode.CHAT && !state.supportsStream) return state
        if (mode == AgentInteractionMode.PTY && !state.supportsPty) return state
        return state.copy(
            interactionMode = mode,
            error = null,
        )
    }

    fun onCancelRequested(state: AgentSessionState): AgentSessionState =
        discardActiveRun(state)

    fun onChannelClosed(
        state: AgentSessionState,
        channelClosedError: String,
    ): AgentSessionState {
        val active = state.activeRunId?.takeIf { it.isNotBlank() }
        val hadActiveStreaming = active != null || state.messages.any { it.streaming }
        val errText = channelClosedError.takeIf { it.isNotBlank() }
        val updatedMessages = if (hadActiveStreaming) {
            state.messages.map { msg ->
                val isTarget = msg.streaming ||
                    (active != null && msg.runId == active && msg.role == AgentMessageRole.ASSISTANT)
                if (isTarget) {
                    msg.copy(
                        streaming = false,
                        activePhase = "",
                        statusText = "",
                        error = msg.error?.takeIf { it.isNotBlank() } ?: errText,
                        tools = msg.tools.map { t ->
                            if (t.status == AgentToolStatus.RUNNING) t.copy(status = AgentToolStatus.ERROR) else t
                        },
                    )
                } else {
                    msg
                }
            }
        } else {
            state.messages
        }
        val nextDiscarded = if (active != null) {
            recordDiscardedRun(state.discardedRunIds, active)
        } else {
            state.discardedRunIds
        }
        val updatedAttachments = state.pendingAttachments.map { att ->
            if (att.uploading) {
                att.copy(uploading = false, ready = false, error = att.error ?: errText)
            } else {
                att
            }
        }
        return state.copy(
            messages = updatedMessages,
            pendingAttachments = updatedAttachments,
            activeRunId = null,
            discardedRunIds = nextDiscarded,
            status = if (hadActiveStreaming) "" else state.status,
            error = if (hadActiveStreaming) errText ?: state.error else state.error,
            ptyOpening = false,
            ptyReady = false,
            ptyAppCursorKeys = false,
            dirsLoading = false,
            catalogLoading = false,
            addingRootPath = null,
            hostBrowseLoading = false,
            queuedPrompts = emptyList(),
            pendingSteerPrompt = "",
            manageBusy = false,
            gitStatusLoading = false,
            gitActionBusy = false,
            arenaRunning = false,
            worktreesLoading = false,
            worktreeActionBusy = false,
            workspaceContextLoading = false,
        )
    }

    fun onPtySnapshot(
        state: AgentSessionState,
        snap: TerminalSnapshot,
    ): AgentSessionState =
        state.copy(
            ptyLines = snap.lines,
            ptyTitle = snap.title,
            ptyAppCursorKeys = snap.appCursorKeys,
        )

    private fun discardActiveRun(state: AgentSessionState): AgentSessionState {
        val active = state.activeRunId?.takeIf { it.isNotBlank() } ?: return state
        val updated = state.messages.map { msg ->
            if (msg.runId == active && msg.streaming) {
                msg.copy(
                    streaming = false,
                    activePhase = "",
                    cancelled = true,
                    statusText = "",
                    tools = msg.tools.map { t ->
                        if (t.status == AgentToolStatus.RUNNING) t.copy(status = AgentToolStatus.ERROR) else t
                    },
                )
            } else {
                msg
            }
        }
        return state.copy(
            messages = updated,
            activeRunId = null,
            discardedRunIds = recordDiscardedRun(state.discardedRunIds, active),
            status = "",
        )
    }

    private fun recordDiscardedRun(existing: Set<String>, runId: String): Set<String> {
        val next = LinkedHashSet<String>(existing.size + 1)
        next.addAll(existing)
        next.remove(runId)
        next.add(runId)
        while (next.size > MAX_DISCARDED_RUN_IDS) {
            val first = next.iterator().next()
            next.remove(first)
        }
        return next
    }

    internal fun applyCatalog(
        state: AgentSessionState,
        catalog: AgentCatalog,
        preferredAddedRoot: String? = null,
    ): AgentSessionState = reduceCatalog(
        state = state,
        message = AgentMessage(type = Wire.AGENT_MSG_CATALOG, catalog = catalog),
        preferredAddedRoot = preferredAddedRoot,
    )

    internal fun sortHistoryPinnedFirst(items: List<AgentHistoryItem>): List<AgentHistoryItem> =
        items.sortedWith(compareByDescending<AgentHistoryItem> { it.pinned }.thenByDescending { it.updatedAt })

    private fun reduceCatalog(
        state: AgentSessionState,
        message: AgentMessage,
        preferredAddedRoot: String?,
    ): AgentSessionState {
        val catalog = message.catalog ?: return state
        val agents = catalog.agents
        val prevAgentId = state.selectedAgentId
        val chosenAgent = agents.firstOrNull { it.id == prevAgentId && it.isSelectable }
            ?: agents.firstOrNull { it.id == catalog.defaultAgentId && it.isSelectable }
            ?: agents.firstOrNull { it.isSelectable }
            ?: agents.firstOrNull { it.id == prevAgentId }
            ?: agents.firstOrNull { it.id == catalog.defaultAgentId }
            ?: agents.firstOrNull()
        val nextAgentId = chosenAgent?.id.orEmpty()
        val agentChanged = prevAgentId.isNotBlank() && nextAgentId != prevAgentId

        val roots = catalog.allowedRoots
        val matchedAdded = matchAuthorizedRoot(
            prevRoots = state.allowedRoots,
            nextRoots = roots,
            requestedPath = preferredAddedRoot,
        ).orEmpty()
        val nextCwd = when {
            roots.isEmpty() -> ""
            matchedAdded.isNotEmpty() -> matchedAdded
            state.selectedCwd.isNotBlank() && isPathWithinAnyRoot(state.selectedCwd, roots) ->
                state.selectedCwd
            catalog.defaultCwd.isNotBlank() && isPathWithinAnyRoot(catalog.defaultCwd, roots) ->
                catalog.defaultCwd
            else -> roots.firstOrNull().orEmpty()
        }
        val cwdChanged = state.selectedCwd.isNotBlank() && !pathsEqual(state.selectedCwd, nextCwd)
        val nextBrowsingDir = when {
            roots.isEmpty() -> ""
            matchedAdded.isNotEmpty() && nextCwd.isNotBlank() -> nextCwd
            state.browsingDir.isNotBlank() && isPathWithinAnyRoot(state.browsingDir, roots) -> state.browsingDir
            else -> nextCwd
        }
        val browsingDirChanged = !pathsEqual(state.browsingDir, nextBrowsingDir)
        val nextDirs = if (browsingDirChanged || roots.isEmpty()) emptyList() else state.dirs
        val nextMode = when {
            chosenAgent == null -> ""
            !agentChanged && state.selectedMode.isNotBlank() && (chosenAgent.modes.isEmpty() || state.selectedMode in chosenAgent.modes) -> state.selectedMode
            !agentChanged && state.selectedMode.isNotBlank() && chosenAgent.modes.isNotEmpty() ->
                AgentPermissionMode.resolveWireValue(state.selectedMode, chosenAgent.modes)
            chosenAgent.defaultMode.isNotBlank() -> chosenAgent.defaultMode
            chosenAgent.modes.isNotEmpty() -> chosenAgent.modes.first()
            else -> AgentPermissionMode.ASK
        }
        val nextInteractionMode = when {
            chosenAgent != null && !chosenAgent.supportsStream && chosenAgent.supportsPty -> AgentInteractionMode.PTY
            chosenAgent != null && chosenAgent.supportsStream && !chosenAgent.supportsPty -> AgentInteractionMode.CHAT
            else -> state.interactionMode
        }
        val nextApprovalPolicy = if (state.catalogLoaded) {
            state.approvalPolicy
        } else {
            normalizeApprovalPolicy(catalog.defaultApprovalPolicy)
        }
        val mergedTasks = if (catalog.activeTasks.isNotEmpty()) {
            AgentCockpitReducer.sortTasks(catalog.activeTasks)
        } else {
            state.tasks
        }
        val mergedHistory = sortHistoryPinnedFirst(mergeCatalogHistory(catalog.recentSessions, state.history))
        return state.copy(
            catalogLoaded = true,
            catalogLoading = false,
            catalogError = null,
            agents = agents,
            allowedRoots = roots,
            discoveredWorkspaces = catalog.discoveredWorkspaces,
            canManageRoots = catalog.canManageRoots,
            canManageAgents = catalog.canManageAgents,
            allowExternalGuest = catalog.allowExternalGuest,
            agentEnabled = catalog.agentEnabled,
            addingRootPath = null,
            dirs = nextDirs,
            dirsLoadedFor = "",
            history = mergedHistory,
            selectedAgentId = nextAgentId,
            selectedCwd = nextCwd,
            browsingDir = nextBrowsingDir,
            selectedMode = nextMode,
            conversationId = if (agentChanged || cwdChanged) "" else state.conversationId,
            pendingAttachments = if (cwdChanged || roots.isEmpty()) emptyList() else state.pendingAttachments,
            queuedPrompts = if (agentChanged || cwdChanged || roots.isEmpty()) emptyList() else state.queuedPrompts,
            pendingSteerPrompt = if (agentChanged || cwdChanged || roots.isEmpty()) "" else state.pendingSteerPrompt,
            interactionMode = nextInteractionMode,
            approvalPolicy = nextApprovalPolicy,
            supportsSnapshot = catalog.supportsSnapshot,
            supportsTasks = catalog.supportsTasks,
            tasks = mergedTasks,
            error = null,
        )
    }

    private fun reduceUploadAck(
        state: AgentSessionState,
        message: AgentMessage,
    ): AgentSessionState {
        val uploadId = message.uploadId?.takeIf { it.isNotBlank() }
            ?: message.attachment?.id?.takeIf { it.isNotBlank() }
            ?: return state
        val attMeta = message.attachment
        val updated = state.pendingAttachments.map { att ->
            if (att.id == uploadId) {
                att.copy(
                    name = attMeta?.name?.takeIf { it.isNotBlank() } ?: att.name,
                    mimeType = attMeta?.mimeType?.takeIf { it.isNotBlank() } ?: att.mimeType,
                    size = attMeta?.size?.takeIf { it >= 0L } ?: att.size,
                    isImage = attMeta?.isImage ?: att.isImage,
                    relPath = attMeta?.relPath?.takeIf { it.isNotBlank() } ?: att.relPath,
                    uploading = false,
                    progress = 1f,
                    ready = true,
                    error = null,
                )
            } else {
                att
            }
        }
        return state.copy(pendingAttachments = updated)
    }

    private fun reduceEvent(
        state: AgentSessionState,
        message: AgentMessage,
        defaultErrorMessage: String,
    ): AgentSessionState {
        val event = message.event ?: return state
        val incomingRunId = message.runId?.takeIf { it.isNotBlank() }
        if (incomingRunId != null && incomingRunId in state.discardedRunIds) {
            return state
        }
        if (incomingRunId != null && state.activeRunId != null && incomingRunId != state.activeRunId) {
            return state
        }
        val runId = incomingRunId ?: state.activeRunId
        val nextConvId = event.conversationId.takeIf { it.isNotBlank() }
            ?: message.conversationId?.takeIf { it.isNotBlank() }
            ?: state.conversationId
        val fallbackAgentId = message.agentId?.takeIf { it.isNotBlank() } ?: state.selectedAgentId
        val fallbackAgentName = state.agents.firstOrNull { it.id == fallbackAgentId }?.name?.ifBlank { fallbackAgentId }
            ?: fallbackAgentId
        val eventSeq = maxOf(event.seq, message.seq ?: 0L)
        val nextTaskId = message.taskId?.takeIf { it.isNotBlank() } ?: state.activeTaskId
        if (message.replay == true && eventSeq > 0L && eventSeq <= state.lastTaskSeq && nextTaskId == state.activeTaskId) {
            return state
        }
        val nextTaskSeq = if (eventSeq > state.lastTaskSeq) eventSeq else state.lastTaskSeq
        val isArenaEvent = (runId != null && runId.startsWith("arena-")) ||
            (runId != null && state.arenaEntries.any { it.runId == runId || it.taskId == runId })
        val nextWorktreePath = if (!isArenaEvent) {
            message.worktreePath?.trim()?.takeIf { it.isNotEmpty() } ?: state.activeWorktreePath
        } else {
            state.activeWorktreePath
        }
        val nextWorktreeBranch = if (!isArenaEvent) {
            message.branch?.trim()?.takeIf { it.isNotEmpty() } ?: state.activeWorktreeBranch
        } else {
            state.activeWorktreeBranch
        }

        val reduced = when (event.kind.trim().lowercase()) {
            Wire.AGENT_EVENT_SESSION_INIT -> {
                val updated = updateOrAppendAssistant(state.messages, runId, fallbackAgentId, fallbackAgentName) { msg ->
                    msg.copy(
                        model = event.model.ifBlank { msg.model },
                        statusText = event.status.ifBlank { msg.statusText },
                        startedAtMs = if (msg.startedAtMs > 0L) msg.startedAtMs else System.currentTimeMillis(),
                        streaming = true,
                    )
                }
                state.copy(
                    conversationId = nextConvId,
                    messages = updated,
                    status = event.status.ifBlank { state.status },
                    activeTaskId = nextTaskId,
                    lastTaskSeq = nextTaskSeq,
                    error = null,
                )
            }
            Wire.AGENT_EVENT_THINKING_DELTA -> {
                val updated = updateOrAppendAssistant(state.messages, runId, fallbackAgentId, fallbackAgentName) { msg ->
                    msg.copy(
                        thinking = appendCappedHead(msg.thinking, event.text, MAX_THINKING_BYTES),
                        activePhase = "thinking",
                        statusText = clearTransientStatus(msg.statusText),
                        streaming = true,
                    )
                }
                state.copy(conversationId = nextConvId, messages = updated, activeTaskId = nextTaskId, lastTaskSeq = nextTaskSeq)
            }
            Wire.AGENT_EVENT_TEXT_DELTA -> {
                val updated = updateOrAppendAssistant(state.messages, runId, fallbackAgentId, fallbackAgentName) { msg ->
                    msg.copy(
                        text = appendCappedHead(msg.text, event.text, MAX_MESSAGE_TEXT_BYTES),
                        activePhase = "text",
                        statusText = clearTransientStatus(msg.statusText),
                        streaming = true,
                    )
                }
                state.copy(conversationId = nextConvId, messages = updated, activeTaskId = nextTaskId, lastTaskSeq = nextTaskSeq)
            }
            Wire.AGENT_EVENT_TOOL_START -> {
                val updated = updateOrAppendAssistant(state.messages, runId, fallbackAgentId, fallbackAgentName) { msg ->
                    msg.copy(
                        tools = upsertToolStart(msg.tools, event),
                        activePhase = "tool",
                        statusText = clearTransientStatus(msg.statusText),
                        streaming = true,
                    )
                }
                state.copy(conversationId = nextConvId, messages = updated, activeTaskId = nextTaskId, lastTaskSeq = nextTaskSeq)
            }
            Wire.AGENT_EVENT_TOOL_UPDATE -> {
                val updated = updateOrAppendAssistant(state.messages, runId, fallbackAgentId, fallbackAgentName) { msg ->
                    msg.copy(
                        tools = updateToolProgress(msg.tools, event),
                        activePhase = "tool",
                        streaming = true,
                    )
                }
                state.copy(conversationId = nextConvId, messages = updated, activeTaskId = nextTaskId, lastTaskSeq = nextTaskSeq)
            }
            Wire.AGENT_EVENT_TOOL_END -> {
                val updated = updateOrAppendAssistant(state.messages, runId, fallbackAgentId, fallbackAgentName) { msg ->
                    val finished = finishTool(msg.tools, event)
                    msg.copy(
                        tools = finished,
                        activePhase = if (finished.any { it.status == AgentToolStatus.RUNNING }) "tool" else "",
                        streaming = true,
                    )
                }
                state.copy(conversationId = nextConvId, messages = updated, activeTaskId = nextTaskId, lastTaskSeq = nextTaskSeq)
            }
            Wire.AGENT_EVENT_STATUS -> {
                val text = event.status.ifBlank { event.text }
                val updated = if (runId != null) {
                    updateOrAppendAssistant(state.messages, runId, fallbackAgentId, fallbackAgentName) { msg ->
                        msg.copy(statusText = text)
                    }
                } else {
                    state.messages
                }
                state.copy(
                    conversationId = nextConvId,
                    messages = updated,
                    status = text,
                    activeTaskId = nextTaskId,
                    lastTaskSeq = nextTaskSeq,
                )
            }
            Wire.AGENT_EVENT_APPROVAL_REQUEST -> {
                val req = event.approval
                val updated = updateOrAppendAssistant(state.messages, runId, fallbackAgentId, fallbackAgentName) { msg ->
                    val nextApprovals = if (req != null) upsertApprovalList(msg.approvals, req) else msg.approvals
                    msg.copy(
                        approvals = nextApprovals,
                        pendingApproval = req ?: msg.pendingApproval,
                        statusText = req?.title?.ifBlank { event.status } ?: event.status,
                        streaming = true,
                    )
                }
                state.copy(
                    conversationId = nextConvId,
                    messages = updated,
                    activeTaskId = nextTaskId,
                    lastTaskSeq = nextTaskSeq,
                )
            }
            Wire.AGENT_EVENT_APPROVAL_RESOLVED -> {
                val req = event.approval
                val resolvedId = req?.id?.takeIf { it.isNotBlank() }
                val updated = state.messages.map { msg ->
                    val matchesPending = msg.pendingApproval != null && (resolvedId == null || msg.pendingApproval.id == resolvedId)
                    val matchesList = resolvedId != null && msg.approvals.any { it.id == resolvedId }
                    if (matchesPending || matchesList) {
                        val resolvedObj = req?.copy(decision = req.decision.ifBlank { Wire.AGENT_APPROVAL_ALLOW_ONCE })
                            ?: msg.pendingApproval?.copy(decision = Wire.AGENT_APPROVAL_ALLOW_ONCE)
                        val nextApprovals = if (resolvedObj != null) upsertApprovalList(msg.approvals, resolvedObj) else msg.approvals
                        msg.copy(
                            approvals = nextApprovals,
                            pendingApproval = nextApprovals.lastOrNull { it.decision.isBlank() },
                        )
                    } else {
                        msg
                    }
                }
                state.copy(
                    conversationId = nextConvId,
                    messages = updated,
                    activeTaskId = nextTaskId,
                    lastTaskSeq = nextTaskSeq,
                )
            }
            Wire.AGENT_EVENT_QUESTION_REQUEST -> {
                val req = event.question
                val updated = updateOrAppendAssistant(state.messages, runId, fallbackAgentId, fallbackAgentName) { msg ->
                    val nextQuestions = if (req != null) upsertQuestionList(msg.questions, req) else msg.questions
                    msg.copy(
                        questions = nextQuestions,
                        pendingQuestion = req ?: msg.pendingQuestion,
                        statusText = req?.title?.ifBlank { event.status } ?: event.status,
                        streaming = true,
                    )
                }
                state.copy(
                    conversationId = nextConvId,
                    messages = updated,
                    activeTaskId = nextTaskId,
                    lastTaskSeq = nextTaskSeq,
                )
            }
            Wire.AGENT_EVENT_QUESTION_RESOLVED -> {
                val req = event.question
                val resolvedId = req?.id?.takeIf { it.isNotBlank() }
                val updated = state.messages.map { msg ->
                    val matchesPending = msg.pendingQuestion != null && (resolvedId == null || msg.pendingQuestion.id == resolvedId)
                    val matchesList = resolvedId != null && msg.questions.any { it.id == resolvedId }
                    if (matchesPending || matchesList) {
                        val resolvedObj = req?.copy(status = req.status.ifBlank { Wire.AGENT_QUESTION_STATUS_SUBMITTED })
                            ?: msg.pendingQuestion?.copy(status = Wire.AGENT_QUESTION_STATUS_SUBMITTED)
                        val nextQuestions = if (resolvedObj != null) upsertQuestionList(msg.questions, resolvedObj) else msg.questions
                        msg.copy(
                            questions = nextQuestions,
                            pendingQuestion = nextQuestions.lastOrNull { it.status.isBlank() },
                        )
                    } else {
                        msg
                    }
                }
                state.copy(
                    conversationId = nextConvId,
                    messages = updated,
                    activeTaskId = nextTaskId,
                    lastTaskSeq = nextTaskSeq,
                )
            }
            Wire.AGENT_EVENT_TURN_DONE -> {
                val isCancelled = event.status.trim().equals("cancelled", ignoreCase = true)
                val turnError = event.error.takeIf { it.isNotBlank() }
                val failed = isCancelled || event.exitCode != 0 || turnError != null
                val updated = updateOrAppendAssistant(state.messages, runId, fallbackAgentId, fallbackAgentName) { msg ->
                    val settledTools = msg.tools.map { tool ->
                        if (tool.status == AgentToolStatus.RUNNING) {
                            tool.copy(status = if (failed) AgentToolStatus.ERROR else AgentToolStatus.DONE)
                        } else {
                            tool
                        }
                    }
                    msg.copy(
                        text = if (msg.text.isEmpty() && event.text.isNotEmpty()) {
                            appendCappedHead("", event.text, MAX_MESSAGE_TEXT_BYTES)
                        } else {
                            msg.text
                        },
                        model = event.model.ifBlank { msg.model },
                        tools = settledTools,
                        durationMs = if (event.durationMs > 0L) event.durationMs else msg.durationMs,
                        inputTokens = if (event.inputTokens > 0) event.inputTokens else msg.inputTokens,
                        outputTokens = if (event.outputTokens > 0) event.outputTokens else msg.outputTokens,
                        checkpointId = event.checkpointId.ifBlank { msg.checkpointId },
                        changedFiles = if (event.changedFiles > 0) event.changedFiles else msg.changedFiles,
                        additions = if (event.additions > 0) event.additions else msg.additions,
                        deletions = if (event.deletions > 0) event.deletions else msg.deletions,
                        pendingApproval = null,
                        pendingQuestion = null,
                        artifacts = if (event.artifacts.isNotEmpty()) event.artifacts else msg.artifacts,
                        escalateHint = event.escalateHint ?: msg.escalateHint,
                        error = turnError ?: msg.error,
                        activePhase = "",
                        cancelled = isCancelled,
                        statusText = "",
                        streaming = false,
                    )
                }
                val nextActiveRun = if (state.activeRunId == null || runId == null || state.activeRunId == runId) {
                    null
                } else {
                    state.activeRunId
                }
                val nextDiscarded = if (!runId.isNullOrBlank()) {
                    recordDiscardedRun(state.discardedRunIds, runId)
                } else {
                    state.discardedRunIds
                }
                state.copy(
                    conversationId = nextConvId,
                    messages = updated,
                    activeRunId = nextActiveRun,
                    activeTaskId = nextTaskId,
                    lastTaskSeq = nextTaskSeq,
                    discardedRunIds = nextDiscarded,
                    status = "",
                )
            }
            Wire.AGENT_EVENT_ERROR -> {
                val errText = event.error.ifBlank { event.text }.ifBlank { defaultErrorMessage }
                val updated = updateOrAppendAssistant(state.messages, runId, fallbackAgentId, fallbackAgentName) { msg ->
                    val settledTools = msg.tools.map { tool ->
                        if (tool.status == AgentToolStatus.RUNNING) {
                            tool.copy(status = AgentToolStatus.ERROR)
                        } else {
                            tool
                        }
                    }
                    msg.copy(
                        tools = settledTools,
                        error = errText.ifBlank { msg.error },
                        activePhase = "",
                        statusText = "",
                        streaming = false,
                    )
                }
                val nextActiveRun = if (state.activeRunId == null || runId == null || state.activeRunId == runId) {
                    null
                } else {
                    state.activeRunId
                }
                val nextDiscarded = if (!runId.isNullOrBlank()) {
                    recordDiscardedRun(state.discardedRunIds, runId)
                } else {
                    state.discardedRunIds
                }
                state.copy(
                    conversationId = nextConvId,
                    messages = updated,
                    activeRunId = nextActiveRun,
                    activeTaskId = nextTaskId,
                    lastTaskSeq = nextTaskSeq,
                    discardedRunIds = nextDiscarded,
                    status = "",
                )
            }
            else -> state.copy(conversationId = nextConvId, activeTaskId = nextTaskId, lastTaskSeq = nextTaskSeq)
        }
        return if (reduced.activeWorktreePath != nextWorktreePath || reduced.activeWorktreeBranch != nextWorktreeBranch) {
            reduced.copy(activeWorktreePath = nextWorktreePath, activeWorktreeBranch = nextWorktreeBranch)
        } else {
            reduced
        }
    }

    private fun reduceHistoryMessages(
        state: AgentSessionState,
        message: AgentMessage,
    ): AgentSessionState {
        val incomingConv = message.conversationId?.trim().orEmpty()
        val isRefresh = message.refresh == true
        if (isRefresh) {
            if (incomingConv.isEmpty() || state.conversationId.isEmpty() || incomingConv != state.conversationId || state.isRunning) {
                return state
            }
        } else {
            if (incomingConv.isNotEmpty() && state.conversationId.isNotEmpty() && incomingConv != state.conversationId) {
                return state
            }
            if (incomingConv.isNotEmpty() && state.conversationId.isEmpty()) {
                return state
            }
            if (state.messages.isNotEmpty() || state.isRunning) {
                return state
            }
        }
        val rawMessages = message.messages.orEmpty()
        val convInProgress = message.inProgress == true
        if (isRefresh && rawMessages.isEmpty() && state.messages.isNotEmpty()) {
            val nextMsgs = if (!convInProgress) settleExternalLiveHistory(state.messages) else state.messages
            return state.copy(
                messages = nextMsgs,
                externalInProgress = convInProgress && !state.isRunning,
                error = null,
            )
        }
        val fallbackAgentId = message.agentId?.takeIf { it.isNotBlank() } ?: state.selectedAgentId
        val fallbackAgentName = state.agents.firstOrNull { it.id == fallbackAgentId }?.name?.ifBlank { fallbackAgentId }
            ?: fallbackAgentId
        val prevStartedById = state.messages.associate { it.id to it.startedAtMs }
        val msgBaseOffset = maxOf(0, (message.totalMessages ?: rawMessages.size) - rawMessages.size)
        val lastAssistantIdx = rawMessages.indexOfLast { !it.role.trim().equals("user", ignoreCase = true) }
        val restored = rawMessages.mapIndexedNotNull { idx, hm ->
            val absNum = msgBaseOffset + idx + 1
            val role = if (hm.role.trim().equals("user", ignoreCase = true)) {
                AgentMessageRole.USER
            } else {
                AgentMessageRole.ASSISTANT
            }
            val text = hm.text.trim()
            val thinking = hm.thinking.trim()
            val isStreaming = role == AgentMessageRole.ASSISTANT && (hm.inProgress || (convInProgress && idx == lastAssistantIdx))
            val toolBaseOffset = maxOf(0, hm.totalTools - hm.tools.size)
            val tools = if (role == AgentMessageRole.ASSISTANT) {
                hm.tools.mapIndexed { tIdx, t ->
                    val status = when (t.status.trim().lowercase()) {
                        "error" -> AgentToolStatus.ERROR
                        "running" -> AgentToolStatus.RUNNING
                        else -> AgentToolStatus.DONE
                    }
                    AgentToolCard(
                        id = "ht-$absNum-${toolBaseOffset + tIdx + 1}",
                        name = t.name.trim().ifEmpty { "tool" },
                        summary = t.summary.trim(),
                        output = t.output.trim(),
                        status = status,
                    )
                }
            } else {
                emptyList()
            }
            if (text.isEmpty() && thinking.isEmpty() && tools.isEmpty() && !isStreaming) {
                return@mapIndexedNotNull null
            }
            val msgId = "hist-$absNum"
            val prevStarted = prevStartedById[msgId]
                ?.takeIf { it > 0L }
                ?: if (role == AgentMessageRole.ASSISTANT && idx == lastAssistantIdx) prevStartedById["hist-live"]?.takeIf { it > 0L } else null
            val startedAtMs = when {
                !isStreaming -> 0L
                prevStarted != null -> prevStarted
                hm.timestamp > 0L -> hm.timestamp * 1000L
                else -> System.currentTimeMillis()
            }
            AgentChatMessage(
                id = msgId,
                role = role,
                agentId = if (role == AgentMessageRole.ASSISTANT) fallbackAgentId else "",
                agentName = if (role == AgentMessageRole.ASSISTANT) fallbackAgentName else "",
                text = text,
                thinking = thinking,
                tools = tools,
                model = hm.model.trim(),
                streaming = isStreaming,
                startedAtMs = startedAtMs,
            )
        }.toMutableList()
        if (convInProgress && (restored.isEmpty() || restored.last().role == AgentMessageRole.USER)) {
            restored += AgentChatMessage(
                id = "hist-live",
                role = AgentMessageRole.ASSISTANT,
                agentId = fallbackAgentId,
                agentName = fallbackAgentName,
                streaming = true,
                startedAtMs = prevStartedById["hist-live"]?.takeIf { it > 0L } ?: System.currentTimeMillis(),
            )
        }
        val merged = if (isRefresh && msgBaseOffset > 0) {
            val retainedPrefix = state.messages.mapNotNull { old ->
                val k = parseHistMessageIndex(old.id) ?: return@mapNotNull null
                if (k > msgBaseOffset) return@mapNotNull null
                if (old.streaming || old.tools.any { it.status == AgentToolStatus.RUNNING }) {
                    old.copy(
                        streaming = false,
                        activePhase = "",
                        statusText = "",
                        tools = old.tools.map { t ->
                            if (t.status == AgentToolStatus.RUNNING) t.copy(status = AgentToolStatus.DONE) else t
                        },
                    )
                } else {
                    old
                }
            }
            retainedPrefix + restored
        } else {
            restored
        }
        return state.copy(
            messages = merged,
            externalInProgress = convInProgress && !state.isRunning,
            error = null,
        )
    }

    internal fun settleExternalLiveHistory(messages: List<AgentChatMessage>): List<AgentChatMessage> =
        messages.mapNotNull { msg ->
            if (msg.id == "hist-live" && msg.text.isBlank() && msg.thinking.isBlank() && msg.tools.isEmpty()) {
                return@mapNotNull null
            }
            if (msg.runId.isNullOrBlank() && (msg.streaming || msg.tools.any { it.status == AgentToolStatus.RUNNING })) {
                msg.copy(
                    streaming = false,
                    activePhase = "",
                    statusText = "",
                    tools = msg.tools.map { t ->
                        if (t.status == AgentToolStatus.RUNNING) t.copy(status = AgentToolStatus.DONE) else t
                    },
                )
            } else {
                msg
            }
        }

    internal fun upsertApprovalList(
        existing: List<AgentApprovalRequest>,
        item: AgentApprovalRequest,
    ): List<AgentApprovalRequest> {
        val idx = if (item.id.isNotBlank()) existing.indexOfFirst { it.id == item.id } else -1
        return if (idx >= 0) {
            existing.toMutableList().apply { this[idx] = item }
        } else {
            existing + item
        }
    }

    internal fun upsertQuestionList(
        existing: List<AgentQuestionRequest>,
        item: AgentQuestionRequest,
    ): List<AgentQuestionRequest> {
        val idx = if (item.id.isNotBlank()) existing.indexOfFirst { it.id == item.id } else -1
        return if (idx >= 0) {
            existing.toMutableList().apply { this[idx] = item }
        } else {
            existing + item
        }
    }

    private fun parseHistMessageIndex(id: String): Int? {
        if (!id.startsWith("hist-")) return null
        val num = id.removePrefix("hist-").toIntOrNull() ?: return null
        return num.takeIf { it > 0 }
    }

    private fun reduceError(
        state: AgentSessionState,
        message: AgentMessage,
        defaultErrorMessage: String,
        resolveErrorCode: (String?) -> String?,
        errorMatch: AgentErrorMatch?,
    ): AgentSessionState {
        val incomingRunId = message.runId?.takeIf { it.isNotBlank() }
        if (incomingRunId != null && incomingRunId in state.discardedRunIds) {
            return state
        }
        val errText = resolveErrorCode(message.errorCode)?.takeIf { it.isNotBlank() }
            ?: message.error?.takeIf { it.isNotBlank() }
            ?: message.errorCode?.takeIf { it.isNotBlank() }
            ?: defaultErrorMessage
        val resolvedErr = errText.ifBlank { state.error }
        if (incomingRunId != null && state.arenaEntries.any { it.runId == incomingRunId || it.taskId == incomingRunId }) {
            return state.copy(
                arenaEntries = state.arenaEntries.map { entry ->
                    if (entry.runId == incomingRunId || entry.taskId == incomingRunId) {
                        entry.copy(status = Wire.AGENT_TASK_STATUS_ERROR, error = errText)
                    } else {
                        entry
                    }
                },
            )
        }
        val matchesActive = incomingRunId != null &&
            state.activeRunId != null &&
            incomingRunId == state.activeRunId
        if (matchesActive) {
            val fallbackAgentId = message.agentId?.takeIf { it.isNotBlank() } ?: state.selectedAgentId
            val fallbackAgentName = state.agents.firstOrNull { it.id == fallbackAgentId }?.name?.ifBlank { fallbackAgentId }
                ?: fallbackAgentId
            val updatedMessages = updateOrAppendAssistant(
                state.messages,
                state.activeRunId,
                fallbackAgentId,
                fallbackAgentName,
            ) { msg ->
                msg.copy(
                    error = errText.ifBlank { msg.error },
                    activePhase = "",
                    statusText = "",
                    streaming = false,
                    tools = msg.tools.map { t ->
                        if (t.status == AgentToolStatus.RUNNING) t.copy(status = AgentToolStatus.ERROR) else t
                    },
                )
            }
            return state.copy(
                messages = updatedMessages,
                activeRunId = null,
                discardedRunIds = recordDiscardedRun(state.discardedRunIds, incomingRunId!!),
                status = "",
                error = resolvedErr,
            )
        }
        val incomingUploadId = message.uploadId?.takeIf { it.isNotBlank() }
        if (incomingUploadId != null && state.pendingAttachments.any { it.id == incomingUploadId }) {
            val matched = state.pendingAttachments.firstOrNull { it.id == incomingUploadId }
            if (matched != null && matched.hostPath.isNotBlank()) {
                val hostErr = formatHostBrowseError(message, resolvedErr.orEmpty(), resolveErrorCode)
                return state.copy(
                    pendingAttachments = state.pendingAttachments.filterNot { it.id == incomingUploadId },
                    hostBrowseError = hostErr,
                )
            }
            return onAttachmentUploadFailed(state, incomingUploadId, resolvedErr.orEmpty())
        }
        val isRunLess = incomingRunId == null
        val ptyInactive = message.errorCode.equals("pty_not_active", ignoreCase = true)
        val effectiveMatch = errorMatch ?: AgentErrorMatch(
            matchesPty = (isRunLess && state.ptyOpening) || ptyInactive,
            matchesListDirs = isRunLess,
            matchesCatalog = isRunLess,
            matchesAddRoot = isRunLess,
            matchesHostBrowse = isRunLess && state.hostBrowseLoading,
        )
        if (effectiveMatch.matchesHostBrowse) {
            return state.copy(
                hostBrowseLoading = false,
                hostBrowseError = formatHostBrowseError(message, resolvedErr.orEmpty(), resolveErrorCode),
            )
        }
        val reqId = message.requestId?.trim().orEmpty()
        return state.copy(
            dirsLoading = if (effectiveMatch.matchesListDirs) false else state.dirsLoading,
            addingRootPath = if (effectiveMatch.matchesAddRoot) null else state.addingRootPath,
            catalogLoading = if (effectiveMatch.matchesCatalog) false else state.catalogLoading,
            catalogError = if (effectiveMatch.matchesCatalog && !state.catalogLoaded) resolvedErr else state.catalogError,
            ptyOpening = if (effectiveMatch.matchesPty) false else state.ptyOpening,
            ptyReady = if (effectiveMatch.matchesPty) false else state.ptyReady,
            gitDiffLoading = if (isRunLess) false else state.gitDiffLoading,
            revertingPath = if (isRunLess) null else state.revertingPath,
            rollingBackCheckpointId = if (isRunLess) null else state.rollingBackCheckpointId,
            filePreviewLoading = if (isRunLess) false else state.filePreviewLoading,
            fileSearchLoading = if (isRunLess) false else state.fileSearchLoading,
            snapshotLoading = if (isRunLess) false else state.snapshotLoading,
            tasksLoading = if (isRunLess) false else state.tasksLoading,
            reviewLoading = if (isRunLess) false else state.reviewLoading,
            handoffLoading = if (isRunLess) false else state.handoffLoading,
            manageBusy = if (isRunLess) false else state.manageBusy,
            manageError = if (isRunLess && reqId.startsWith("mgr-")) resolvedErr else state.manageError,
            gitStatusLoading = if (isRunLess) false else state.gitStatusLoading,
            gitActionBusy = if (isRunLess) false else state.gitActionBusy,
            arenaRunning = if (isRunLess) false else state.arenaRunning,
            arenaError = if (isRunLess && (reqId.startsWith("arn-") || reqId.startsWith("wkt-"))) resolvedErr else state.arenaError,
            worktreesLoading = if (isRunLess) false else state.worktreesLoading,
            worktreeActionBusy = if (isRunLess) false else state.worktreeActionBusy,
            workspaceContextLoading = if (isRunLess) false else state.workspaceContextLoading,
            error = resolvedErr,
        )
    }

    private fun formatHostBrowseError(
        message: AgentMessage,
        fallback: String,
        resolveErrorCode: (String?) -> String?,
    ): String {
        val code = message.errorCode?.trim()?.lowercase().orEmpty()
        val raw = message.error?.trim()?.lowercase().orEmpty()
        if (code == "invalid_message" && raw.contains("unknown agent message type")) {
            return resolveErrorCode("host_browse_unsupported")?.takeIf { it.isNotBlank() }
                ?: "The remote host needs a newer version of DeskPeer to browse remote files."
        }
        return fallback.ifBlank { "Unable to access remote files right now." }
    }

    private fun updateOrAppendAssistant(
        messages: List<AgentChatMessage>,
        runId: String?,
        agentId: String,
        agentName: String,
        transform: (AgentChatMessage) -> AgentChatMessage,
    ): List<AgentChatMessage> {
        val idx = when {
            !runId.isNullOrBlank() -> messages.indexOfLast {
                it.role == AgentMessageRole.ASSISTANT && it.runId == runId
            }
            else -> messages.indexOfLast {
                it.role == AgentMessageRole.ASSISTANT && it.streaming
            }
        }
        if (idx >= 0) {
            val mutable = messages.toMutableList()
            mutable[idx] = transform(mutable[idx])
            return mutable
        }
        val created = transform(
            AgentChatMessage(
                id = if (!runId.isNullOrBlank()) "assistant-$runId" else "assistant-${messages.size + 1}",
                role = AgentMessageRole.ASSISTANT,
                runId = runId,
                agentId = agentId,
                agentName = agentName,
                streaming = true,
                activePhase = "starting",
                startedAtMs = System.currentTimeMillis(),
            ),
        )
        return messages + created
    }

    private fun clearTransientStatus(cur: String): String {
        val norm = cur.trim().lowercase()
        return if (norm == "running" || norm == "running…" || norm == "thinking…" || norm == "planning…") "" else cur
    }

    private fun upsertToolStart(
        tools: List<AgentToolCard>,
        event: AgentStreamEvent,
    ): List<AgentToolCard> {
        val id = event.toolId.ifBlank { "tool-${tools.size + 1}" }
        val name = event.toolName.trim()
        val existingIdx = if (event.toolId.isNotBlank()) tools.indexOfLast { it.id == id } else -1
        if (existingIdx >= 0) {
            val mutable = tools.toMutableList()
            val cur = mutable[existingIdx]
            mutable[existingIdx] = cur.copy(
                name = name.ifBlank { cur.name },
                summary = event.toolSummary.ifBlank { cur.summary },
                output = mergeToolOutput(cur.output, event.toolOutput, isEnd = false),
                status = AgentToolStatus.RUNNING,
            )
            return mutable
        }
        return tools + AgentToolCard(
            id = id,
            name = name,
            summary = event.toolSummary,
            output = capOutput(event.toolOutput),
            status = AgentToolStatus.RUNNING,
        )
    }

    private fun updateToolProgress(
        tools: List<AgentToolCard>,
        event: AgentStreamEvent,
    ): List<AgentToolCard> {
        val idx = findToolIndex(tools, event.toolId)
        if (idx < 0) return upsertToolStart(tools, event)
        val mutable = tools.toMutableList()
        val cur = mutable[idx]
        mutable[idx] = cur.copy(
            name = event.toolName.trim().ifBlank { cur.name },
            summary = event.toolSummary.ifBlank { cur.summary },
            output = mergeToolOutput(cur.output, event.toolOutput, isEnd = false),
        )
        return mutable
    }

    private fun finishTool(
        tools: List<AgentToolCard>,
        event: AgentStreamEvent,
    ): List<AgentToolCard> {
        val nextStatus = if (event.toolSuccess == false) AgentToolStatus.ERROR else AgentToolStatus.DONE
        val idx = findToolIndex(tools, event.toolId)
        if (idx < 0) {
            val id = event.toolId.ifBlank { "tool-${tools.size + 1}" }
            return tools + AgentToolCard(
                id = id,
                name = event.toolName.trim(),
                summary = event.toolSummary,
                output = capOutput(event.toolOutput),
                status = nextStatus,
            )
        }
        val mutable = tools.toMutableList()
        val cur = mutable[idx]
        mutable[idx] = cur.copy(
            name = event.toolName.trim().ifBlank { cur.name },
            summary = event.toolSummary.ifBlank { cur.summary },
            output = mergeToolOutput(cur.output, event.toolOutput, isEnd = true),
            status = nextStatus,
        )
        return mutable
    }

    private fun findToolIndex(tools: List<AgentToolCard>, toolId: String): Int {
        if (toolId.isNotBlank()) {
            return tools.indexOfLast { it.id == toolId }
        }
        return tools.indexOfLast { it.status == AgentToolStatus.RUNNING }
    }

    private fun mergeToolOutput(existing: String, incoming: String, isEnd: Boolean): String {
        if (incoming.isEmpty()) return existing
        val wasTruncated = existing.startsWith(TRUNCATION_PREFIX)
        val rawExisting = if (wasTruncated) existing.removePrefix(TRUNCATION_PREFIX) else existing
        val combined = when {
            rawExisting.isEmpty() -> incoming
            !wasTruncated && incoming.length > rawExisting.length && incoming.startsWith(rawExisting) -> incoming
            isEnd && (rawExisting == incoming || rawExisting.endsWith(incoming)) -> rawExisting
            wasTruncated && incoming.length > rawExisting.length && incoming.contains(rawExisting) -> incoming
            else -> rawExisting + incoming
        }
        if (!wasTruncated && utf8ByteLength(combined) <= MAX_TOOL_OUTPUT_BYTES) {
            return combined
        }
        return clampUtf8Tail(combined, MAX_TOOL_OUTPUT_BYTES, forceMarker = wasTruncated)
    }

    private fun capOutput(raw: String): String =
        clampUtf8Tail(raw, MAX_TOOL_OUTPUT_BYTES, forceMarker = false)

    internal fun appendCappedHead(current: String, delta: String, maxBytes: Int): String {
        if (delta.isEmpty() || maxBytes <= 0) return current
        if (current.endsWith(TRUNCATION_SUFFIX) && utf8ByteLength(current) >= maxBytes - TRUNCATION_SUFFIX_BYTES) {
            return current
        }
        val combined = current + delta
        if (utf8ByteLength(combined) <= maxBytes) return combined
        val budget = maxOf(0, maxBytes - TRUNCATION_SUFFIX_BYTES)
        return clampUtf8Prefix(combined, budget) + TRUNCATION_SUFFIX
    }

    internal fun clampUtf8Tail(text: String, maxBytes: Int, forceMarker: Boolean = false): String {
        if (maxBytes <= 0) return ""
        val totalBytes = utf8ByteLength(text)
        if (!forceMarker && totalBytes <= maxBytes) return text
        val budget = maxOf(0, maxBytes - TRUNCATION_PREFIX_BYTES)
        if (budget == 0) {
            return clampUtf8Prefix(TRUNCATION_PREFIX, maxBytes)
        }
        if (totalBytes <= budget) {
            return TRUNCATION_PREFIX + text
        }
        var keptBytes = 0
        var startIdx = text.length
        while (startIdx > 0) {
            val cp = Character.codePointBefore(text, startIdx)
            val cpBytes = utf8CodePointBytes(cp)
            if (keptBytes + cpBytes > budget) break
            keptBytes += cpBytes
            startIdx -= Character.charCount(cp)
        }
        return TRUNCATION_PREFIX + text.substring(startIdx)
    }

    private fun clampUtf8Prefix(text: String, maxBytes: Int): String {
        if (maxBytes <= 0) return ""
        var usedBytes = 0
        var idx = 0
        while (idx < text.length) {
            val cp = Character.codePointAt(text, idx)
            val cpBytes = utf8CodePointBytes(cp)
            if (usedBytes + cpBytes > maxBytes) break
            usedBytes += cpBytes
            idx += Character.charCount(cp)
        }
        return if (idx == text.length) text else text.substring(0, idx)
    }

    internal fun utf8ByteLength(text: String): Int {
        var bytes = 0
        var idx = 0
        while (idx < text.length) {
            val cp = Character.codePointAt(text, idx)
            bytes += utf8CodePointBytes(cp)
            idx += Character.charCount(cp)
        }
        return bytes
    }

    private fun utf8CodePointBytes(cp: Int): Int = when {
        cp <= 0x7F -> 1
        cp <= 0x7FF -> 2
        cp <= 0xFFFF -> 3
        else -> 4
    }
}

internal fun matchAuthorizedRoot(
    prevRoots: List<String>,
    nextRoots: List<String>,
    requestedPath: String?,
): String? {
    val target = trimTrailingSep(requestedPath?.trim().orEmpty())
    if (target.isEmpty() || nextRoots.isEmpty()) return null
    nextRoots.firstOrNull { pathsEqual(it, target) }?.let { return it }
    if (isPathWithinAnyRoot(target, nextRoots)) return target
    for (i in nextRoots.lastIndex downTo 0) {
        val candidate = nextRoots[i]
        if (prevRoots.none { pathsEqual(it, candidate) }) {
            return candidate
        }
    }
    return null
}

fun parseAgentMarkdownBlocks(text: String): List<AgentContentBlock> {
    if (text.isEmpty()) return emptyList()
    val normalized = text.replace("\r\n", "\n")
    val lines = normalized.split('\n')
    val blocks = mutableListOf<AgentContentBlock>()
    val proseBuf = StringBuilder()
    val codeBuf = StringBuilder()
    var inCode = false
    var codeLang = ""

    fun flushProse() {
        val content = proseBuf.toString().trim('\n')
        proseBuf.setLength(0)
        if (content.isNotEmpty()) {
            blocks += AgentContentBlock.Prose(content)
        }
    }

    fun flushCode() {
        val content = codeBuf.toString().trimEnd('\n')
        codeBuf.setLength(0)
        blocks += AgentContentBlock.Code(codeLang, content)
    }

    for (line in lines) {
        val trimmed = line.trimStart()
        if (trimmed.startsWith("```")) {
            if (!inCode) {
                flushProse()
                inCode = true
                codeLang = trimmed.removePrefix("```").trim()
            } else {
                flushCode()
                inCode = false
                codeLang = ""
            }
        } else if (inCode) {
            if (codeBuf.isNotEmpty()) codeBuf.append('\n')
            codeBuf.append(line)
        } else {
            if (proseBuf.isNotEmpty()) proseBuf.append('\n')
            proseBuf.append(line)
        }
    }
    if (inCode) {
        flushCode()
    } else {
        flushProse()
    }
    return blocks
}

fun parentDirWithinRoots(currentDir: String, allowedRoots: List<String>): String? {
    val cleanCurrent = trimTrailingSep(currentDir.trim())
    if (cleanCurrent.isEmpty()) return null
    val cleanRoots = allowedRoots.map { trimTrailingSep(it.trim()) }.filter { it.isNotEmpty() }
    if (cleanRoots.any { pathsEqual(it, cleanCurrent) }) {
        return null
    }
    if (cleanCurrent == "/" || isWindowsDriveRoot(cleanCurrent)) {
        return null
    }
    val sepIdx = maxOf(cleanCurrent.lastIndexOf('/'), cleanCurrent.lastIndexOf('\\'))
    val parent = when {
        sepIdx < 0 -> return null
        sepIdx == 0 && cleanCurrent.startsWith("/") -> "/"
        sepIdx == 0 -> return null
        else -> {
            val raw = cleanCurrent.substring(0, sepIdx)
            if (isWindowsPath(raw) && raw.length == 2) {
                raw + cleanCurrent[sepIdx]
            } else {
                trimTrailingSep(raw)
            }
        }
    }
    if (parent.isEmpty()) return null
    val withinRoot = cleanRoots.any { root ->
        isPathWithinRoot(parent, root)
    }
    return if (withinRoot) parent else null
}

fun shortPathLabel(path: String): String {
    val trimmed = path.trim()
    if (trimmed.isEmpty()) return ""
    val clean = trimTrailingSep(trimmed)
    if (clean == "/" || isWindowsDriveRoot(clean)) return clean
    val sep = maxOf(clean.lastIndexOf('/'), clean.lastIndexOf('\\'))
    return if (sep >= 0 && sep + 1 < clean.length) clean.substring(sep + 1) else clean
}

fun isPathWithinAnyRoot(candidate: String, allowedRoots: List<String>): Boolean {
    val cleanCandidate = trimTrailingSep(candidate.trim())
    if (cleanCandidate.isEmpty()) return false
    return allowedRoots.any { root ->
        val cleanRoot = trimTrailingSep(root.trim())
        cleanRoot.isNotEmpty() && isPathWithinRoot(cleanCandidate, cleanRoot)
    }
}

internal fun pathsEqual(a: String, b: String): Boolean {
    val ca = trimTrailingSep(a.trim())
    val cb = trimTrailingSep(b.trim())
    if (ca.isEmpty() || cb.isEmpty()) return ca == cb
    val ignoreCase = isWindowsPath(ca) || isWindowsPath(cb)
    return ca.replace('\\', '/').equals(cb.replace('\\', '/'), ignoreCase = ignoreCase)
}

private fun isWindowsPath(path: String): Boolean =
    path.length >= 2 && path[1] == ':' && path[0].isLetter()

private fun isWindowsDriveRoot(path: String): Boolean =
    path.length == 3 && isWindowsPath(path) && (path[2] == '\\' || path[2] == '/')

private fun trimTrailingSep(path: String): String {
    if (path.isEmpty()) return ""
    val stripped = path.trimEnd('/', '\\')
    if (stripped.isEmpty()) {
        return if (path.startsWith("/")) "/" else ""
    }
    if (isWindowsPath(stripped) && stripped.length == 2) {
        val sep = if (path.length >= 3 && (path[2] == '\\' || path[2] == '/')) path[2] else '\\'
        return "$stripped$sep"
    }
    return stripped
}

internal fun isPathWithinRoot(candidate: String, root: String): Boolean {
    val cleanCand = trimTrailingSep(candidate.trim())
    val cleanRoot = trimTrailingSep(root.trim())
    if (cleanCand.isEmpty() || cleanRoot.isEmpty()) return false
    val ignoreCase = isWindowsPath(cleanRoot) || isWindowsPath(cleanCand)
    if (pathsEqual(cleanCand, cleanRoot)) return true
    val normalizedCand = cleanCand.replace('\\', '/')
    val normalizedRoot = cleanRoot.replace('\\', '/')
    if (normalizedRoot == "/") {
        return normalizedCand.startsWith("/")
    }
    val prefix = normalizedRoot.trimEnd('/') + "/"
    return normalizedCand.startsWith(prefix, ignoreCase = ignoreCase)
}
