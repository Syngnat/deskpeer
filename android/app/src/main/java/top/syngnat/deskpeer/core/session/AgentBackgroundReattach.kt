package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.AgentApprovalRequest
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.model.AgentQuestionRequest
import top.syngnat.deskpeer.core.model.AgentTaskSummary
import top.syngnat.deskpeer.core.model.Wire

data class AgentDetachedRun(
    val runId: String,
    val taskId: String = runId,
    val agentId: String = "",
    val agentName: String = "",
    val cwd: String = "",
    val conversationId: String = "",
    val prompt: String = "",
    val attachments: List<AgentAttachmentItem> = emptyList(),
    val startedAtMs: Long = 0L,
)

enum class AgentConversationLiveStatus {
    NONE,
    AWAITING_APPROVAL,
    AWAITING_INPUT,
    RUNNING,
    UNREAD_DONE,
}

data class AgentBackgroundNeedsYouItem(
    val task: AgentTaskSummary,
    val conversationId: String,
    val agentId: String,
    val cwd: String,
    val title: String,
    val needsApproval: Boolean,
) {
    val status: AgentConversationLiveStatus
        get() = if (needsApproval) {
            AgentConversationLiveStatus.AWAITING_APPROVAL
        } else {
            AgentConversationLiveStatus.AWAITING_INPUT
        }
}

fun conversationLiveStatus(
    state: AgentSessionState,
    conversationId: String,
    agentId: String = "",
): AgentConversationLiveStatus {
    val cid = conversationId.trim()
    if (cid.isEmpty()) return AgentConversationLiveStatus.NONE
    val ag = agentId.trim()

    val matchingActiveTasks = state.tasks.filter { task ->
        !task.crewRole.equals("worker", ignoreCase = true) &&
            AgentBackgroundReattach.isActiveTaskStatus(task.status) &&
            task.conversationId.trim() == cid &&
            (ag.isEmpty() || task.agentId.isBlank() || task.agentId.equals(ag, ignoreCase = true))
    }
    if (matchingActiveTasks.any {
            it.status.equals(Wire.AGENT_TASK_STATUS_AWAITING_APPROVAL, ignoreCase = true) ||
                (it.pendingApproval != null && it.pendingApproval.decision.isBlank())
        }
    ) {
        return AgentConversationLiveStatus.AWAITING_APPROVAL
    }
    if (matchingActiveTasks.any {
            it.status.equals(Wire.AGENT_TASK_STATUS_AWAITING_INPUT, ignoreCase = true) ||
                (it.pendingQuestion != null && (it.pendingQuestion.status.isBlank() || it.pendingQuestion.status.equals("pending", ignoreCase = true)))
        }
    ) {
        return AgentConversationLiveStatus.AWAITING_INPUT
    }
    if (matchingActiveTasks.isNotEmpty()) {
        return AgentConversationLiveStatus.RUNNING
    }

    if (state.isRunning && state.conversationId.trim() == cid &&
        (ag.isEmpty() || state.selectedAgentId.isBlank() || state.selectedAgentId.equals(ag, ignoreCase = true))
    ) {
        val lastAsst = state.messages.lastOrNull { it.role == AgentMessageRole.ASSISTANT }
        if (lastAsst?.effectiveApprovals?.any { it.decision.isBlank() } == true) {
            return AgentConversationLiveStatus.AWAITING_APPROVAL
        }
        if (lastAsst?.effectiveQuestions?.any { it.status.isBlank() || it.status.equals("pending", ignoreCase = true) } == true) {
            return AgentConversationLiveStatus.AWAITING_INPUT
        }
        return AgentConversationLiveStatus.RUNNING
    }

    if (state.detachedRuns.values.any {
            it.conversationId.trim() == cid &&
                (ag.isEmpty() || it.agentId.isBlank() || it.agentId.equals(ag, ignoreCase = true))
        }
    ) {
        return AgentConversationLiveStatus.RUNNING
    }

    if (cid != state.conversationId.trim() && cid in state.unreadDoneConversationIds) {
        return AgentConversationLiveStatus.UNREAD_DONE
    }
    return AgentConversationLiveStatus.NONE
}

fun findBackgroundNeedsYouConversation(state: AgentSessionState): AgentBackgroundNeedsYouItem? {
    val activeConv = state.conversationId.trim()
    val candidates = state.tasks.mapNotNull { task ->
        if (task.crewRole.equals("worker", ignoreCase = true)) return@mapNotNull null
        val cid = task.conversationId.trim()
        if (cid.isEmpty() || cid == activeConv) return@mapNotNull null
        val needsApproval = task.status.equals(Wire.AGENT_TASK_STATUS_AWAITING_APPROVAL, ignoreCase = true) ||
            (task.pendingApproval != null && task.pendingApproval.decision.isBlank())
        val needsInput = task.status.equals(Wire.AGENT_TASK_STATUS_AWAITING_INPUT, ignoreCase = true) ||
            (task.pendingQuestion != null && (task.pendingQuestion.status.isBlank() || task.pendingQuestion.status.equals("pending", ignoreCase = true)))
        if (!needsApproval && !needsInput) return@mapNotNull null
        val histTitle = state.history.firstOrNull { it.conversationId.trim() == cid }
            ?.let { sanitizeAgentConversationTitle(it.title) }
            .orEmpty()
        val cleanTitle = histTitle
            .ifEmpty { sanitizeAgentConversationTitle(task.title, maxChars = 48) }
            .ifEmpty { shortPathLabel(task.cwd) }
        AgentBackgroundNeedsYouItem(
            task = task,
            conversationId = cid,
            agentId = task.agentId.ifBlank { state.selectedAgentId },
            cwd = task.cwd.ifBlank { state.selectedCwd },
            title = cleanTitle,
            needsApproval = needsApproval,
        )
    }
    return candidates.sortedWith(
        compareByDescending<AgentBackgroundNeedsYouItem> { it.needsApproval }
            .thenByDescending { maxOf(it.task.updatedAt, it.task.createdAt) },
    ).firstOrNull()
}

internal object AgentBackgroundReattach {
    private const val MAX_DETACHED_RUNS = 32
    private val WHITESPACE_RE = Regex("\\s+")

    fun isActiveTaskStatus(status: String): Boolean {
        val norm = status.trim().lowercase()
        return norm == Wire.AGENT_TASK_STATUS_RUNNING ||
            norm == Wire.AGENT_TASK_STATUS_AWAITING_APPROVAL ||
            norm == Wire.AGENT_TASK_STATUS_AWAITING_INPUT
    }

    fun isTerminalTaskStatus(status: String): Boolean {
        val norm = status.trim().lowercase()
        return norm.isNotEmpty() && !isActiveTaskStatus(norm)
    }

    fun findActiveTaskForConversation(
        tasks: List<AgentTaskSummary>,
        agentId: String,
        conversationId: String,
    ): AgentTaskSummary? {
        val conv = conversationId.trim()
        if (conv.isEmpty()) return null
        val ag = agentId.trim()
        return tasks.firstOrNull { task ->
            isActiveTaskStatus(task.status) &&
                !task.crewRole.equals("worker", ignoreCase = true) &&
                task.conversationId.trim() == conv &&
                (ag.isEmpty() || task.agentId.isBlank() || task.agentId.equals(ag, ignoreCase = true))
        }
    }

    fun findDetachedRun(
        detachedRuns: Map<String, AgentDetachedRun>,
        runId: String?,
        taskId: String? = null,
    ): AgentDetachedRun? {
        val cleanRun = runId?.trim()?.takeIf { it.isNotEmpty() }
        val cleanTask = taskId?.trim()?.takeIf { it.isNotEmpty() }
        if (cleanRun != null) {
            detachedRuns[cleanRun]?.let { return it }
        }
        if (cleanTask != null) {
            detachedRuns[cleanTask]?.let { return it }
        }
        if (cleanRun == null && cleanTask == null) return null
        return detachedRuns.values.lastOrNull { item ->
            (cleanRun != null && (item.runId == cleanRun || item.taskId == cleanRun)) ||
                (cleanTask != null && (item.taskId == cleanTask || item.runId == cleanTask))
        }
    }

    fun recordDetachedRun(
        existing: Map<String, AgentDetachedRun>,
        item: AgentDetachedRun,
    ): Map<String, AgentDetachedRun> {
        if (item.runId.isBlank()) return existing
        val next = LinkedHashMap<String, AgentDetachedRun>(existing.size + 1)
        next.putAll(existing)
        next.remove(item.runId)
        next[item.runId] = item
        while (next.size > MAX_DETACHED_RUNS) {
            val oldestKey = next.keys.first()
            next.remove(oldestKey)
        }
        return next
    }

    fun removeDetachedRun(
        existing: Map<String, AgentDetachedRun>,
        runId: String?,
        taskId: String? = null,
    ): Map<String, AgentDetachedRun> {
        if (existing.isEmpty()) return existing
        val cleanRun = runId?.trim()?.takeIf { it.isNotEmpty() }
        val cleanTask = taskId?.trim()?.takeIf { it.isNotEmpty() }
        if (cleanRun == null && cleanTask == null) return existing
        val next = LinkedHashMap<String, AgentDetachedRun>(existing.size)
        for ((k, v) in existing) {
            val matches = (cleanRun != null && (k == cleanRun || v.runId == cleanRun || v.taskId == cleanRun)) ||
                (cleanTask != null && (k == cleanTask || v.taskId == cleanTask || v.runId == cleanTask))
            if (!matches) {
                next[k] = v
            }
        }
        return next
    }

    fun markTaskFinished(
        state: AgentSessionState,
        runId: String?,
        taskId: String?,
        terminalStatus: String,
        errorText: String = "",
        conversationId: String = "",
    ): AgentSessionState {
        val cleanRun = runId?.trim()?.takeIf { it.isNotEmpty() }
        val cleanTask = taskId?.trim()?.takeIf { it.isNotEmpty() }
        val detached = findDetachedRun(state.detachedRuns, cleanRun, cleanTask)
        val effRun = cleanRun ?: detached?.runId?.takeIf { it.isNotBlank() }
        val effTask = cleanTask ?: detached?.taskId?.takeIf { it.isNotBlank() }
        if (effRun == null && effTask == null) return state

        var nextDetached = removeDetachedRun(state.detachedRuns, effRun, effTask)
        if (detached != null) {
            nextDetached = removeDetachedRun(nextDetached, detached.runId, detached.taskId)
        }
        val cleanConv = conversationId.trim()
        val cleanErr = errorText.trim()
        var tasksChanged = false
        var matchedConvId = cleanConv.ifEmpty { detached?.conversationId?.trim().orEmpty() }
        var matchedWasWorker = false
        var wasTrackedBackground = detached != null
        val updatedTasks = state.tasks.map { t ->
            val matches = (effTask != null && (t.taskId == effTask || t.runId == effTask)) ||
                (effRun != null && (t.runId == effRun || t.taskId == effRun)) ||
                (detached != null && (t.taskId == detached.taskId || t.runId == detached.runId))
            if (matches) {
                tasksChanged = true
                if (t.crewRole.equals("worker", ignoreCase = true)) matchedWasWorker = true
                if (isActiveTaskStatus(t.status)) wasTrackedBackground = true
                if (matchedConvId.isEmpty()) matchedConvId = t.conversationId.trim()
                t.copy(
                    status = terminalStatus,
                    conversationId = t.conversationId.ifBlank { cleanConv },
                    pendingApproval = null,
                    pendingQuestion = null,
                    error = if (terminalStatus == Wire.AGENT_TASK_STATUS_ERROR && cleanErr.isNotEmpty()) {
                        cleanErr
                    } else {
                        t.error
                    },
                )
            } else {
                t
            }
        }
        val shouldMarkUnreadDone = !matchedWasWorker &&
            wasTrackedBackground &&
            terminalStatus == Wire.AGENT_TASK_STATUS_DONE &&
            matchedConvId.isNotEmpty() &&
            matchedConvId != state.conversationId.trim()
        val nextUnread = if (shouldMarkUnreadDone) {
            state.unreadDoneConversationIds + matchedConvId
        } else {
            state.unreadDoneConversationIds
        }
        val nextTasks = if (tasksChanged) AgentCockpitReducer.sortTasks(updatedTasks) else state.tasks
        return if (nextDetached !== state.detachedRuns || tasksChanged || nextUnread !== state.unreadDoneConversationIds) {
            state.copy(
                tasks = nextTasks,
                detachedRuns = nextDetached,
                unreadDoneConversationIds = nextUnread,
            )
        } else {
            state
        }
    }

    fun mergeFinishedTurnWithDiskHistory(
        restored: List<AgentChatMessage>,
        existingMessages: List<AgentChatMessage>,
    ): List<AgentChatMessage> {
        val existingUser = existingMessages.firstOrNull { it.role == AgentMessageRole.USER }
        val existingAssistant = existingMessages.lastOrNull { it.role == AgentMessageRole.ASSISTANT }
        val hasMeaningfulAssistant = existingAssistant != null && (
            existingAssistant.text.isNotBlank() ||
                existingAssistant.thinking.isNotBlank() ||
                existingAssistant.tools.isNotEmpty() ||
                !existingAssistant.error.isNullOrBlank() ||
                existingAssistant.cancelled
            )
        if (!hasMeaningfulAssistant) {
            if (restored.isNotEmpty() && existingUser != null && existingUser.attachments.isNotEmpty()) {
                val matchIdx = restored.indexOfLast {
                    it.role == AgentMessageRole.USER && promptsMatchActiveTurn(it.text, existingUser.text)
                }
                if (matchIdx >= 0 && restored[matchIdx].attachments.isEmpty()) {
                    return restored.toMutableList().apply {
                        this[matchIdx] = this[matchIdx].copy(attachments = existingUser.attachments)
                    }
                }
            }
            return restored
        }
        val settledAssistant = existingAssistant!!.let { msg ->
            val failed = msg.cancelled || !msg.error.isNullOrBlank()
            msg.copy(
                streaming = false,
                activePhase = "",
                statusText = "",
                pendingApproval = null,
                pendingQuestion = null,
                tools = msg.tools.map { t ->
                    if (t.status == AgentToolStatus.RUNNING) {
                        t.copy(status = if (failed) AgentToolStatus.ERROR else AgentToolStatus.DONE)
                    } else {
                        t
                    }
                },
            )
        }
        val lastUserIdx = restored.indexOfLast { it.role == AgentMessageRole.USER }
        val matchesDiskTailUser = lastUserIdx >= 0 &&
            (existingUser == null || promptsMatchActiveTurn(restored[lastUserIdx].text, existingUser.text))
        if (matchesDiskTailUser) {
            val diskTailAssistants = restored.subList(lastUserIdx + 1, restored.size)
            val diskHasSettledReply = diskTailAssistants.any {
                it.role == AgentMessageRole.ASSISTANT &&
                    !it.streaming &&
                    (it.text.isNotBlank() || it.thinking.isNotBlank() || it.tools.isNotEmpty())
            }
            if (diskHasSettledReply) {
                val out = restored.toMutableList()
                if (existingUser != null && existingUser.attachments.isNotEmpty() && out[lastUserIdx].attachments.isEmpty()) {
                    out[lastUserIdx] = out[lastUserIdx].copy(attachments = existingUser.attachments)
                }
                val lastAsstIdx = out.indexOfLast { it.role == AgentMessageRole.ASSISTANT }
                if (lastAsstIdx > lastUserIdx) {
                    val cur = out[lastAsstIdx]
                    if (cur.error.isNullOrBlank() && !settledAssistant.error.isNullOrBlank()) {
                        out[lastAsstIdx] = cur.copy(error = settledAssistant.error)
                    } else if (!cur.cancelled && settledAssistant.cancelled) {
                        out[lastAsstIdx] = cur.copy(cancelled = true)
                    }
                }
                return out
            }
            val prefix = restored.take(lastUserIdx + 1).toMutableList()
            if (existingUser != null && existingUser.attachments.isNotEmpty() && prefix[lastUserIdx].attachments.isEmpty()) {
                prefix[lastUserIdx] = prefix[lastUserIdx].copy(attachments = existingUser.attachments)
            }
            prefix += settledAssistant
            return prefix
        }
        val settledPrior = stripTrailingPartialHistoryAssistant(restored, stripTrailingStreamingAssistant = false)
        return settledPrior + listOfNotNull(
            existingUser?.copy(streaming = false),
            settledAssistant,
        )
    }

    fun recoverFromTaskNotFound(
        state: AgentSessionState,
        runId: String?,
        taskId: String?,
        resolvedError: String?,
    ): AgentSessionState {
        val cleanRun = runId?.trim()?.takeIf { it.isNotEmpty() }
            ?: state.activeRunId?.takeIf { it.isNotBlank() }
            ?: taskId?.trim()?.takeIf { it.isNotEmpty() }
            ?: state.activeTaskId.takeIf { it.isNotBlank() }
        val cleanTask = taskId?.trim()?.takeIf { it.isNotEmpty() }
            ?: state.activeTaskId.takeIf { it.isNotBlank() }
            ?: cleanRun
        val detached = findDetachedRun(state.detachedRuns, cleanRun, cleanTask)
        var nextDetached = removeDetachedRun(state.detachedRuns, cleanRun, cleanTask)
        if (detached != null) {
            nextDetached = removeDetachedRun(nextDetached, detached.runId, detached.taskId)
        }
        val nextTasks = state.tasks.filterNot { t ->
            (cleanTask != null && (t.taskId == cleanTask || t.runId == cleanTask)) ||
                (cleanRun != null && (t.runId == cleanRun || t.taskId == cleanRun)) ||
                (detached != null && (t.taskId == detached.taskId || t.runId == detached.runId))
        }
        var nextDiscarded = state.discardedRunIds
        if (cleanRun != null) {
            nextDiscarded = AgentStreamReducer.recordDiscardedRun(nextDiscarded, cleanRun)
        }
        if (cleanTask != null && cleanTask != cleanRun) {
            nextDiscarded = AgentStreamReducer.recordDiscardedRun(nextDiscarded, cleanTask)
        }
        val hasHistMessages = state.messages.any {
            it.id == "hist-live" || (it.id.startsWith("hist-") && it.id.removePrefix("hist-").toIntOrNull()?.let { n -> n > 0 } == true)
        }
        val cleanedMessages = if (hasHistMessages) {
            val histUsers = state.messages.filter {
                it.id.startsWith("hist-") && it.role == AgentMessageRole.USER
            }
            val emptyPlaceholderRunIds = state.messages
                .filter { msg ->
                    msg.role == AgentMessageRole.ASSISTANT &&
                        !msg.runId.isNullOrBlank() &&
                        (cleanRun == null || msg.runId == cleanRun) &&
                        msg.text.isBlank() &&
                        msg.thinking.isBlank() &&
                        msg.tools.isEmpty() &&
                        msg.error.isNullOrBlank()
                }
                .mapNotNull { it.runId }
                .toSet()
            state.messages.mapNotNull { msg ->
                if (msg.role == AgentMessageRole.ASSISTANT && msg.runId != null && msg.runId in emptyPlaceholderRunIds) {
                    return@mapNotNull null
                }
                if (msg.role == AgentMessageRole.USER &&
                    msg.runId != null &&
                    msg.runId in emptyPlaceholderRunIds &&
                    (histUsers.isEmpty() || histUsers.any { promptsMatchActiveTurn(it.text, msg.text) })
                ) {
                    return@mapNotNull null
                }
                if (msg.streaming || msg.tools.any { it.status == AgentToolStatus.RUNNING }) {
                    msg.copy(
                        streaming = false,
                        activePhase = "",
                        statusText = "",
                        pendingApproval = null,
                        pendingQuestion = null,
                        tools = msg.tools.map { t ->
                            if (t.status == AgentToolStatus.RUNNING) t.copy(status = AgentToolStatus.DONE) else t
                        },
                    )
                } else {
                    msg
                }
            }
        } else {
            state.messages.map { msg ->
                val matchesTarget = msg.streaming ||
                    (cleanRun != null && msg.runId == cleanRun && msg.role == AgentMessageRole.ASSISTANT)
                if (matchesTarget) {
                    msg.copy(
                        streaming = false,
                        activePhase = "",
                        statusText = "",
                        pendingApproval = null,
                        pendingQuestion = null,
                        tools = msg.tools.map { t ->
                            if (t.status == AgentToolStatus.RUNNING) t.copy(status = AgentToolStatus.ERROR) else t
                        },
                    )
                } else {
                    msg
                }
            }
        }
        val keepCleanHistory = hasHistMessages || state.conversationId.isNotBlank()
        return state.copy(
            messages = cleanedMessages,
            activeRunId = null,
            activeTaskId = "",
            awaitingReattachReplay = false,
            discardedRunIds = nextDiscarded,
            detachedRuns = nextDetached,
            tasks = nextTasks,
            tasksLoading = false,
            status = "",
            error = if (keepCleanHistory) null else resolvedError,
        )
    }

    fun detachActiveRun(state: AgentSessionState): AgentSessionState {
        val active = state.activeRunId?.takeIf { it.isNotBlank() }
            ?: return if (state.awaitingReattachReplay) state.copy(awaitingReattachReplay = false) else state
        val userMsg = state.messages.lastOrNull { it.role == AgentMessageRole.USER && it.runId == active }
        val asstMsg = state.messages.lastOrNull { it.role == AgentMessageRole.ASSISTANT && it.runId == active }
        val activeTask = state.activeTaskId.takeIf { it.isNotBlank() }
        val prev = findDetachedRun(state.detachedRuns, active, activeTask)
        val resolvedAgentId = asstMsg?.agentId?.takeIf { it.isNotBlank() }
            ?: state.selectedAgentId.ifBlank { prev?.agentId.orEmpty() }
        val resolvedAgentName = asstMsg?.agentName?.takeIf { it.isNotBlank() }
            ?: state.agents.firstOrNull { it.id == resolvedAgentId }?.name?.takeIf { it.isNotBlank() }
            ?: prev?.agentName?.takeIf { it.isNotBlank() }
            ?: resolvedAgentId
        val detached = AgentDetachedRun(
            runId = active,
            taskId = activeTask ?: prev?.taskId?.ifBlank { active } ?: active,
            agentId = resolvedAgentId,
            agentName = resolvedAgentName,
            cwd = state.selectedCwd.ifBlank { prev?.cwd.orEmpty() },
            conversationId = state.conversationId.ifBlank { prev?.conversationId.orEmpty() },
            prompt = userMsg?.text?.takeIf { it.isNotBlank() } ?: prev?.prompt.orEmpty(),
            attachments = userMsg?.attachments?.takeIf { it.isNotEmpty() } ?: prev?.attachments.orEmpty(),
            startedAtMs = asstMsg?.startedAtMs?.takeIf { it > 0L }
                ?: prev?.startedAtMs?.takeIf { it > 0L }
                ?: System.currentTimeMillis(),
        )
        val updatedMessages = state.messages.map { msg ->
            if (msg.runId == active && msg.streaming) {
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
        var nextDiscarded = AgentStreamReducer.recordDiscardedRun(state.discardedRunIds, active)
        if (activeTask != null && activeTask != active) {
            nextDiscarded = AgentStreamReducer.recordDiscardedRun(nextDiscarded, activeTask)
        }
        return state.copy(
            messages = updatedMessages,
            activeRunId = null,
            awaitingReattachReplay = false,
            discardedRunIds = nextDiscarded,
            detachedRuns = recordDetachedRun(state.detachedRuns, detached),
            status = "",
        )
    }

    fun onBackgroundConversationDiscovered(
        state: AgentSessionState,
        runId: String?,
        taskId: String?,
        agentId: String?,
        cwd: String?,
        conversationId: String,
        titleHint: String = "",
        updatedAtSec: Long = 0L,
    ): AgentSessionState {
        val conv = conversationId.trim()
        if (conv.isEmpty()) return state
        val detached = findDetachedRun(state.detachedRuns, runId, taskId)
        val nextDetachedRuns = if (detached != null) {
            recordDetachedRun(
                state.detachedRuns,
                detached.copy(
                    conversationId = conv,
                    agentId = detached.agentId.ifBlank { agentId?.trim().orEmpty() },
                    cwd = detached.cwd.ifBlank { cwd?.trim().orEmpty() },
                ),
            )
        } else {
            state.detachedRuns
        }
        val cleanRun = runId?.trim().orEmpty()
        val cleanTask = taskId?.trim().orEmpty()
        val matchedTask = state.tasks.firstOrNull { t ->
            (cleanTask.isNotEmpty() && t.taskId == cleanTask) ||
                (cleanRun.isNotEmpty() && (t.runId == cleanRun || t.taskId == cleanRun))
        }
        if (matchedTask?.crewRole?.equals("worker", ignoreCase = true) == true) {
            return state.copy(detachedRuns = nextDetachedRuns)
        }
        val nextTasks = if (matchedTask != null && matchedTask.conversationId != conv) {
            state.tasks.map { t ->
                if (t.taskId == matchedTask.taskId) t.copy(conversationId = conv) else t
            }
        } else {
            state.tasks
        }
        val effAgentId = agentId?.trim()?.takeIf { it.isNotEmpty() }
            ?: detached?.agentId?.takeIf { it.isNotBlank() }
            ?: matchedTask?.agentId?.takeIf { it.isNotBlank() }
            ?: state.selectedAgentId
        val effCwd = cwd?.trim()?.takeIf { it.isNotEmpty() }
            ?: detached?.cwd?.takeIf { it.isNotBlank() }
            ?: matchedTask?.cwd?.takeIf { it.isNotBlank() }
            ?: state.selectedCwd
        val rawTitle = sanitizeAgentConversationTitle(titleHint, maxChars = 80)
            .ifEmpty { sanitizeAgentConversationTitle(detached?.prompt.orEmpty(), maxChars = 80) }
            .ifEmpty { sanitizeAgentConversationTitle(matchedTask?.title.orEmpty(), maxChars = 80) }
        val ts = updatedAtSec.takeIf { it > 0L } ?: (System.currentTimeMillis() / 1000L)
        val nextHistory = upsertHistorySession(
            existing = state.history,
            agentId = effAgentId,
            cwd = effCwd,
            conversationId = conv,
            title = rawTitle,
            updatedAt = ts,
        )
        return state.copy(
            detachedRuns = nextDetachedRuns,
            tasks = nextTasks,
            history = nextHistory,
        )
    }

    fun upsertHistorySession(
        existing: List<AgentHistoryItem>,
        agentId: String,
        cwd: String,
        conversationId: String,
        title: String,
        updatedAt: Long,
    ): List<AgentHistoryItem> {
        val conv = conversationId.trim()
        if (conv.isEmpty()) return existing
        val ag = agentId.trim()
        val idx = existing.indexOfFirst { item ->
            item.conversationId.trim() == conv &&
                (ag.isEmpty() || item.agentId.isBlank() || item.agentId.equals(ag, ignoreCase = true))
        }
        val updatedList = if (idx >= 0) {
            val cur = existing[idx]
            val merged = cur.copy(
                agentId = cur.agentId.ifBlank { ag },
                cwd = cur.cwd.ifBlank { cwd.trim() },
                title = cur.title.ifBlank { title },
                updatedAt = maxOf(cur.updatedAt, updatedAt),
            )
            existing.toMutableList().apply { this[idx] = merged }
        } else {
            existing + AgentHistoryItem(
                agentId = ag,
                cwd = cwd.trim(),
                conversationId = conv,
                title = title,
                updatedAt = updatedAt,
            )
        }
        return AgentStreamReducer.sortHistoryPinnedFirst(updatedList)
    }

    fun stripTrailingPartialHistoryAssistant(
        messages: List<AgentChatMessage>,
        stripTrailingStreamingAssistant: Boolean,
    ): List<AgentChatMessage> {
        val mutable = messages.filterNot { it.id == "hist-live" }.toMutableList()
        if (stripTrailingStreamingAssistant) {
            while (mutable.isNotEmpty()) {
                val last = mutable.last()
                val isHistPartialAssistant = last.runId.isNullOrBlank() &&
                    last.role == AgentMessageRole.ASSISTANT &&
                    (last.streaming || last.tools.any { it.status == AgentToolStatus.RUNNING })
                if (isHistPartialAssistant) {
                    mutable.removeAt(mutable.lastIndex)
                } else {
                    break
                }
            }
        }
        return AgentStreamReducer.settleExternalLiveHistory(mutable)
    }

    fun promptsMatchActiveTurn(histUserText: String, activePrompt: String): Boolean {
        val normHist = histUserText.replace("\r\n", "\n").trim()
        val normActive = activePrompt.replace("\r\n", "\n").trim()
        if (normHist.isEmpty() || normActive.isEmpty()) return false
        if (normHist == normActive) return true
        val collapsedHist = normHist.replace(WHITESPACE_RE, " ")
        val collapsedActive = normActive.replace(WHITESPACE_RE, " ")
        if (collapsedHist == collapsedActive) return true
        val truncatedPrefix = when {
            collapsedActive.endsWith("...") -> collapsedActive.removeSuffix("...").trimEnd()
            collapsedActive.endsWith("…") -> collapsedActive.removeSuffix("…").trimEnd()
            else -> ""
        }
        if (truncatedPrefix.length >= 16 && collapsedHist.startsWith(truncatedPrefix)) {
            return true
        }
        return normActive.length >= 16 && normHist.contains(normActive)
    }

    fun hydrateActiveTaskTurn(
        priorMessages: List<AgentChatMessage>,
        existingActiveTurn: List<AgentChatMessage>,
        targetRun: String,
        agentId: String,
        agentName: String,
        taskTitle: String,
        taskCreatedAtSec: Long,
        pendingApproval: AgentApprovalRequest?,
        pendingQuestion: AgentQuestionRequest?,
        detached: AgentDetachedRun?,
    ): List<AgentChatMessage> {
        val existingUser = existingActiveTurn.firstOrNull { it.role == AgentMessageRole.USER }
        val existingAssistant = existingActiveTurn.lastOrNull { it.role == AgentMessageRole.ASSISTANT }
        val cleanTaskTitle = sanitizeAgentConversationTitle(taskTitle)
        val promptText = detached?.prompt?.trim()?.takeIf { it.isNotEmpty() }
            ?: existingUser?.text?.trim()?.takeIf { it.isNotEmpty() }
            ?: cleanTaskTitle
        val attachments = detached?.attachments?.takeIf { it.isNotEmpty() }
            ?: existingUser?.attachments.orEmpty()

        val prefixOut = priorMessages.toMutableList()
        val lastPrior = prefixOut.lastOrNull()
        val reuseTrailingHistUser = lastPrior != null &&
            lastPrior.role == AgentMessageRole.USER &&
            (promptText.isEmpty() || promptsMatchActiveTurn(lastPrior.text, promptText))

        if (reuseTrailingHistUser) {
            if (lastPrior!!.attachments.isEmpty() && attachments.isNotEmpty()) {
                prefixOut[prefixOut.lastIndex] = lastPrior.copy(attachments = attachments)
            }
        } else if (promptText.isNotEmpty() || attachments.isNotEmpty()) {
            val userBubble = existingUser?.copy(
                text = promptText.ifEmpty { existingUser.text },
                attachments = attachments.ifEmpty { existingUser.attachments },
                streaming = false,
            ) ?: AgentChatMessage(
                id = "user-$targetRun",
                role = AgentMessageRole.USER,
                runId = targetRun,
                text = promptText,
                attachments = attachments,
                streaming = false,
            )
            prefixOut += userBubble
        }

        val resolvedStartedAtMs = existingAssistant?.startedAtMs?.takeIf { it > 0L }
            ?: detached?.startedAtMs?.takeIf { it > 0L }
            ?: taskCreatedAtSec.takeIf { it > 0L }?.times(1000L)
            ?: System.currentTimeMillis()
        val effAgentId = existingAssistant?.agentId?.ifBlank { agentId } ?: agentId
        val effAgentName = existingAssistant?.agentName?.ifBlank { agentName } ?: agentName.ifBlank { effAgentId }

        val assistantBubble = if (existingAssistant != null) {
            val nextApprovals = pendingApproval?.let {
                AgentStreamReducer.upsertApprovalList(existingAssistant.approvals, it)
            } ?: existingAssistant.approvals
            val nextQuestions = pendingQuestion?.let {
                AgentStreamReducer.upsertQuestionList(existingAssistant.questions, it)
            } ?: existingAssistant.questions
            var nextBlocks = existingAssistant.blocks
            if (pendingApproval != null && pendingApproval.id.isNotBlank() &&
                nextBlocks.none { it.kind == AgentMessageBlock.KIND_APPROVAL && it.approvalId == pendingApproval.id }
            ) {
                nextBlocks = nextBlocks + AgentMessageBlock(
                    kind = AgentMessageBlock.KIND_APPROVAL,
                    approvalId = pendingApproval.id,
                )
            }
            if (pendingQuestion != null && pendingQuestion.id.isNotBlank() &&
                nextBlocks.none { it.kind == AgentMessageBlock.KIND_QUESTION && it.questionId == pendingQuestion.id }
            ) {
                nextBlocks = nextBlocks + AgentMessageBlock(
                    kind = AgentMessageBlock.KIND_QUESTION,
                    questionId = pendingQuestion.id,
                )
            }
            val cleanedStatus = if (existingAssistant.statusText == AgentStreamReducer.RECONNECTING_TASK_STATUS) {
                ""
            } else {
                existingAssistant.statusText
            }
            existingAssistant.copy(
                agentId = effAgentId,
                agentName = effAgentName,
                blocks = nextBlocks,
                approvals = nextApprovals,
                pendingApproval = pendingApproval ?: existingAssistant.pendingApproval,
                questions = nextQuestions,
                pendingQuestion = pendingQuestion ?: existingAssistant.pendingQuestion,
                statusText = cleanedStatus,
                startedAtMs = resolvedStartedAtMs,
                cancelled = false,
                streaming = true,
            )
        } else {
            val initialBlocks = buildList {
                if (pendingApproval != null && pendingApproval.id.isNotBlank()) {
                    add(AgentMessageBlock(kind = AgentMessageBlock.KIND_APPROVAL, approvalId = pendingApproval.id))
                }
                if (pendingQuestion != null && pendingQuestion.id.isNotBlank()) {
                    add(AgentMessageBlock(kind = AgentMessageBlock.KIND_QUESTION, questionId = pendingQuestion.id))
                }
            }
            AgentChatMessage(
                id = "assistant-$targetRun",
                role = AgentMessageRole.ASSISTANT,
                runId = targetRun,
                agentId = effAgentId,
                agentName = effAgentName,
                blocks = initialBlocks,
                approvals = listOfNotNull(pendingApproval),
                pendingApproval = pendingApproval,
                questions = listOfNotNull(pendingQuestion),
                pendingQuestion = pendingQuestion,
                streaming = true,
                activePhase = "starting",
                startedAtMs = resolvedStartedAtMs,
            )
        }

        prefixOut += assistantBubble
        return prefixOut
    }

    private fun truncateHistoryTitle(raw: String, maxChars: Int = 80): String {
        val single = raw.replace(WHITESPACE_RE, " ").trim()
        if (single.length <= maxChars) return single
        return single.take(maxChars) + "..."
    }
}
