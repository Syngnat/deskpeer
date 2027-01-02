package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.AgentMessage
import top.syngnat.deskpeer.core.model.AgentTaskSummary
import top.syngnat.deskpeer.core.model.Wire

internal object AgentCockpitReducer {
    fun reduceCockpitMessage(
        state: AgentSessionState,
        message: AgentMessage,
        defaultErrorMessage: String,
    ): AgentSessionState? = when (message.type.trim().lowercase()) {
        Wire.AGENT_MSG_GIT_DIFF_RESULT -> state.copy(
            gitDiff = message.gitDiff,
            gitDiffLoading = false,
            error = null,
        )
        Wire.AGENT_MSG_GIT_REVERT_RESULT -> {
            val err = if (message.ok == false) {
                message.message?.takeIf { it.isNotBlank() } ?: defaultErrorMessage
            } else {
                null
            }
            state.copy(
                revertingPath = null,
                error = err ?: state.error,
            )
        }
        Wire.AGENT_MSG_FILE_PREVIEW -> state.copy(
            filePreview = message.filePreview,
            filePreviewLoading = false,
            error = null,
        )
        Wire.AGENT_MSG_SEARCH_FILES_RESULT -> state.copy(
            fileSearchResults = message.files.orEmpty(),
            fileSearchLoading = false,
        )
        Wire.AGENT_MSG_ROLLBACK_RESULT -> {
            val err = if (message.ok == false) {
                message.message?.takeIf { it.isNotBlank() } ?: defaultErrorMessage
            } else {
                null
            }
            state.copy(
                rollingBackCheckpointId = null,
                error = err ?: state.error,
            )
        }
        Wire.AGENT_MSG_TASK_LIST_RESULT -> {
            val incomingTasks = message.tasks.orEmpty()
            var nextDetached = state.detachedRuns
            var nextUnread = state.unreadDoneConversationIds
            for (t in incomingTasks) {
                if (AgentBackgroundReattach.isTerminalTaskStatus(t.status)) {
                    val targetRun = t.runId.ifBlank { t.taskId }
                    val prevTask = state.tasks.firstOrNull { it.taskId == t.taskId || (targetRun.isNotEmpty() && it.runId == targetRun) }
                    val detached = AgentBackgroundReattach.findDetachedRun(nextDetached, targetRun, t.taskId)
                    val wasActive = detached != null || (prevTask != null && AgentBackgroundReattach.isActiveTaskStatus(prevTask.status))
                    val cid = t.conversationId.trim().ifEmpty { detached?.conversationId?.trim().orEmpty() }
                    if (!t.crewRole.equals("worker", ignoreCase = true) &&
                        wasActive &&
                        t.status == Wire.AGENT_TASK_STATUS_DONE &&
                        cid.isNotEmpty() &&
                        cid != state.conversationId.trim()
                    ) {
                        nextUnread = nextUnread + cid
                    }
                    nextDetached = AgentBackgroundReattach.removeDetachedRun(
                        nextDetached,
                        targetRun,
                        t.taskId,
                    )
                }
            }
            state.copy(
                tasks = sortTasks(incomingTasks),
                detachedRuns = nextDetached,
                unreadDoneConversationIds = nextUnread,
                tasksLoading = false,
            )
        }
        Wire.AGENT_MSG_TASK_UPDATE -> {
            val updated = message.task ?: return state
            upsertTask(state, updated)
        }
        Wire.AGENT_MSG_TASK_SUBSCRIBED -> {
            val task = message.task
            val nextTasks = if (task != null) upsertTaskList(state.tasks, task) else state.tasks
            val nextActiveTaskId = message.taskId?.takeIf { it.isNotBlank() }
                ?: task?.taskId?.takeIf { it.isNotBlank() }
                ?: state.activeTaskId
            val targetRun = task?.let { it.runId.ifBlank { it.taskId } }.orEmpty()
            var stateWithHistory = state
            if (task != null && !task.crewRole.equals("worker", ignoreCase = true) && task.conversationId.isNotBlank()) {
                stateWithHistory = AgentBackgroundReattach.onBackgroundConversationDiscovered(
                    state = stateWithHistory,
                    runId = targetRun,
                    taskId = task.taskId,
                    agentId = task.agentId,
                    cwd = task.cwd,
                    conversationId = task.conversationId,
                    titleHint = task.title,
                    updatedAtSec = maxOf(task.updatedAt, task.createdAt),
                )
            }
            if (task != null && AgentBackgroundReattach.isTerminalTaskStatus(task.status)) {
                stateWithHistory = stateWithHistory.copy(
                    detachedRuns = AgentBackgroundReattach.removeDetachedRun(
                        stateWithHistory.detachedRuns,
                        targetRun,
                        task.taskId,
                    ),
                )
            }
            val isStaleHijack = task != null &&
                ((targetRun.isNotEmpty() && targetRun in stateWithHistory.discardedRunIds) ||
                    (task.taskId.isNotEmpty() && task.taskId in stateWithHistory.discardedRunIds)) &&
                stateWithHistory.activeTaskId != task.taskId &&
                (task.conversationId.isBlank() || stateWithHistory.conversationId.trim() != task.conversationId.trim())
            if (isStaleHijack) {
                stateWithHistory.copy(tasks = nextTasks)
            } else {
                val switchedConv = task != null &&
                    stateWithHistory.conversationId.isNotBlank() &&
                    task.conversationId.isNotBlank() &&
                    stateWithHistory.conversationId.trim() != task.conversationId.trim()
                val switchedTask = stateWithHistory.activeTaskId.isNotBlank() && nextActiveTaskId != stateWithHistory.activeTaskId
                val wasAwaitingInitialReplay = stateWithHistory.awaitingReattachReplay
                val alreadyReplayedForThisTask = !wasAwaitingInitialReplay &&
                    !switchedConv &&
                    !switchedTask &&
                    stateWithHistory.activeTaskId.isNotBlank() &&
                    stateWithHistory.activeTaskId == nextActiveTaskId &&
                    stateWithHistory.lastTaskSeq > 0L &&
                    targetRun.isNotEmpty() &&
                    stateWithHistory.messages.any { it.role == AgentMessageRole.ASSISTANT && it.runId == targetRun }
                val nextSeq = if (alreadyReplayedForThisTask) stateWithHistory.lastTaskSeq else 0L
                val isTaskActive = task != null && AgentBackgroundReattach.isActiveTaskStatus(task.status)
                val nextActiveRunId = if (isTaskActive) {
                    targetRun
                } else if (task != null) {
                    if (stateWithHistory.activeRunId == task.runId || stateWithHistory.activeRunId == task.taskId) null else stateWithHistory.activeRunId
                } else {
                    stateWithHistory.activeRunId
                }
                val nextDiscarded = stateWithHistory.discardedRunIds
                    .minus(
                        listOfNotNull(
                            targetRun.takeIf { it.isNotBlank() },
                            task?.runId?.takeIf { it.isNotBlank() },
                            task?.taskId?.takeIf { it.isNotBlank() },
                            nextActiveTaskId.takeIf { it.isNotBlank() },
                        ).toSet(),
                    )
                val hydratedMessages = if (task != null && isTaskActive) {
                    val priorSource = if (switchedConv || (switchedTask && task.conversationId.isBlank())) {
                        emptyList()
                    } else {
                        stateWithHistory.messages.filterNot { it.runId == targetRun }
                    }
                    val settledPrior = AgentBackgroundReattach.stripTrailingPartialHistoryAssistant(
                        messages = priorSource,
                        stripTrailingStreamingAssistant = true,
                    )
                    val existingActiveTurn = when {
                        switchedConv -> emptyList()
                        wasAwaitingInitialReplay -> stateWithHistory.messages.filter {
                            it.runId == targetRun && it.role == AgentMessageRole.USER
                        }
                        else -> stateWithHistory.messages.filter { it.runId == targetRun }
                    }
                    val preReplayStartedAt = stateWithHistory.messages
                        .lastOrNull { it.runId == targetRun && it.role == AgentMessageRole.ASSISTANT }
                        ?.startedAtMs
                        ?.takeIf { it > 0L }
                    val rawDetached = AgentBackgroundReattach.findDetachedRun(stateWithHistory.detachedRuns, targetRun, task.taskId)
                    val detached = if (rawDetached != null && rawDetached.startedAtMs <= 0L && preReplayStartedAt != null) {
                        rawDetached.copy(startedAtMs = preReplayStartedAt)
                    } else {
                        rawDetached
                    }
                    val agentDisplayName = stateWithHistory.agents.firstOrNull { it.id == task.agentId }
                        ?.name
                        ?.takeIf { it.isNotBlank() }
                        ?: task.agentName.ifBlank { task.agentId }
                    AgentBackgroundReattach.hydrateActiveTaskTurn(
                        priorMessages = settledPrior,
                        existingActiveTurn = existingActiveTurn,
                        targetRun = targetRun,
                        agentId = task.agentId,
                        agentName = agentDisplayName,
                        taskTitle = task.title,
                        taskCreatedAtSec = task.createdAt,
                        pendingApproval = task.pendingApproval,
                        pendingQuestion = task.pendingQuestion,
                        detached = detached,
                    )
                } else if (task != null) {
                    val baseMessages = if (switchedTask || switchedConv) {
                        AgentStreamReducer.settleExternalLiveHistory(stateWithHistory.messages)
                    } else {
                        stateWithHistory.messages
                    }
                    val idx = baseMessages.indexOfLast { it.role == AgentMessageRole.ASSISTANT && it.runId == targetRun }
                    if (idx >= 0) {
                        val isDone = task.status == Wire.AGENT_TASK_STATUS_DONE
                        val isCancelled = task.status == Wire.AGENT_TASK_STATUS_CANCELLED
                        baseMessages.toMutableList().apply {
                            val curMsg = this[idx]
                            this[idx] = curMsg.copy(
                                streaming = false,
                                activePhase = "",
                                statusText = "",
                                cancelled = if (isDone) false else (isCancelled || curMsg.cancelled),
                                error = if (!isDone && !isCancelled && task.error.isNotBlank() && curMsg.error.isNullOrBlank()) task.error else curMsg.error,
                                tools = curMsg.tools.map { t ->
                                    if (t.status == AgentToolStatus.RUNNING) {
                                        t.copy(status = if (isDone) AgentToolStatus.DONE else AgentToolStatus.ERROR)
                                    } else {
                                        t
                                    }
                                },
                            )
                        }
                    } else {
                        baseMessages
                    }
                } else {
                    stateWithHistory.messages
                }
                val resolvedConvId = task?.conversationId?.takeIf { it.isNotBlank() } ?: stateWithHistory.conversationId
                stateWithHistory.copy(
                    tasks = nextTasks,
                    activeTaskId = nextActiveTaskId,
                    activeRunId = nextActiveRunId,
                    awaitingReattachReplay = false,
                    discardedRunIds = nextDiscarded,
                    unreadDoneConversationIds = if (resolvedConvId.isNotBlank()) {
                        stateWithHistory.unreadDoneConversationIds - resolvedConvId.trim()
                    } else {
                        stateWithHistory.unreadDoneConversationIds
                    },
                    messages = hydratedMessages,
                    lastTaskSeq = nextSeq,
                    externalInProgress = if (isTaskActive || switchedTask || switchedConv) false else stateWithHistory.externalInProgress,
                    selectedAgentId = task?.agentId?.takeIf { it.isNotBlank() } ?: stateWithHistory.selectedAgentId,
                    selectedCwd = task?.cwd?.takeIf { it.isNotBlank() } ?: stateWithHistory.selectedCwd,
                    conversationId = resolvedConvId,
                    activeWorktreePath = if (switchedTask || switchedConv) "" else stateWithHistory.activeWorktreePath,
                    activeWorktreeBranch = if (switchedTask || switchedConv) "" else stateWithHistory.activeWorktreeBranch,
                    status = if (stateWithHistory.status == AgentStreamReducer.RECONNECTING_TASK_STATUS) "" else stateWithHistory.status,
                )
            }
        }
        Wire.AGENT_MSG_HANDOFF_RESULT -> {
            val task = message.task
            val nextTasks = if (task != null) upsertTaskList(state.tasks, task) else state.tasks
            val nextAgentId = message.agentId?.takeIf { it.isNotBlank() }
                ?: task?.agentId?.takeIf { it.isNotBlank() }
                ?: state.selectedAgentId
            val nextCwd = message.cwd?.takeIf { it.isNotBlank() }
                ?: task?.cwd?.takeIf { it.isNotBlank() }
                ?: state.selectedCwd
            val nextRunId = message.runId?.takeIf { it.isNotBlank() }
                ?: task?.runId?.takeIf { it.isNotBlank() }
                ?: task?.taskId?.takeIf { it.isNotBlank() }
                ?: Wire.newId()
            val nextTaskId = message.taskId?.takeIf { it.isNotBlank() }
                ?: task?.taskId?.takeIf { it.isNotBlank() }
                ?: nextRunId
            val base = state.copy(
                selectedAgentId = nextAgentId,
                selectedCwd = nextCwd,
                activeTaskId = nextTaskId,
                tasks = nextTasks,
                handoffLoading = false,
                lastTaskSeq = 0L,
                activeWorktreePath = message.worktreePath?.trim().orEmpty(),
                activeWorktreeBranch = message.branch?.trim().orEmpty(),
            )
            val promptText = message.prompt?.takeIf { it.isNotBlank() } ?: task?.title.orEmpty()
            AgentStreamReducer.onPromptSubmitted(
                state = base,
                runId = nextRunId,
                prompt = promptText.ifBlank { "Handoff" },
                attachments = emptyList(),
                clearPendingAttachments = false,
            ).copy(activeTaskId = nextTaskId)
        }
        Wire.AGENT_MSG_REVIEW_RESULT -> state.copy(
            reviewResult = message.review,
            reviewLoading = false,
            error = null,
        )
        Wire.AGENT_MSG_HOST_BROWSE_RESULT -> state.copy(
            hostBrowsePath = message.path.orEmpty(),
            hostBrowseParent = message.parentPath.orEmpty(),
            hostBrowseRoots = message.hostRoots.orEmpty(),
            hostBrowseEntries = message.hostEntries.orEmpty(),
            hostBrowseLoading = false,
            hostBrowseTruncated = message.truncated == true,
            hostBrowseError = null,
        )
        Wire.AGENT_MSG_MANAGE_AGENT_RESULT -> {
            val base = message.catalog?.let { AgentStreamReducer.applyCatalog(state, it) } ?: state
            if (message.ok == false) {
                val err = message.error?.takeIf { it.isNotBlank() }
                    ?: message.message?.takeIf { it.isNotBlank() }
                    ?: defaultErrorMessage
                base.copy(manageBusy = false, manageError = err, manageStatus = "")
            } else {
                base.copy(
                    manageBusy = false,
                    manageError = null,
                    manageStatus = message.message.orEmpty(),
                )
            }
        }
        Wire.AGENT_MSG_GIT_STATUS_RESULT -> state.copy(
            gitStatus = message.gitStatus,
            gitStatusLoading = false,
        )
        Wire.AGENT_MSG_GIT_ACTION_RESULT -> {
            val err = if (message.ok == false) {
                message.error?.takeIf { it.isNotBlank() }
                    ?: message.message?.takeIf { it.isNotBlank() }
                    ?: defaultErrorMessage
            } else {
                null
            }
            state.copy(
                gitActionBusy = false,
                gitStatus = message.gitStatus ?: state.gitStatus,
                gitActionNotice = if (err == null) message.message.orEmpty() else "",
                error = err ?: state.error,
            )
        }
        Wire.AGENT_MSG_ARENA_RESULT -> {
            val err = if (message.ok == false) {
                message.error?.takeIf { it.isNotBlank() }
                    ?: message.message?.takeIf { it.isNotBlank() }
                    ?: defaultErrorMessage
            } else {
                null
            }
            state.copy(
                arenaRunning = false,
                arenaEntries = message.arenaEntries.orEmpty(),
                arenaError = err,
            )
        }
        Wire.AGENT_MSG_WORKTREE_LIST_RESULT -> state.copy(
            worktrees = message.worktrees.orEmpty(),
            worktreesLoading = false,
        )
        Wire.AGENT_MSG_WORKTREE_ACTION_RESULT -> {
            val err = if (message.ok == false) {
                message.error?.takeIf { it.isNotBlank() }
                    ?: message.message?.takeIf { it.isNotBlank() }
                    ?: defaultErrorMessage
            } else {
                null
            }
            val nextWorktrees = message.worktrees ?: state.worktrees
            val shouldClearActiveWt = err == null && state.activeWorktreePath.isNotBlank() && (
                (!message.worktreePath.isNullOrBlank() && pathsEqual(message.worktreePath, state.activeWorktreePath)) ||
                    (message.worktrees != null && message.worktrees.none { pathsEqual(it.path, state.activeWorktreePath) })
                )
            state.copy(
                worktreeActionBusy = false,
                worktrees = nextWorktrees,
                activeWorktreePath = if (shouldClearActiveWt) "" else state.activeWorktreePath,
                activeWorktreeBranch = if (shouldClearActiveWt) "" else state.activeWorktreeBranch,
                gitActionNotice = if (err == null) message.message.orEmpty() else state.gitActionNotice,
                error = err ?: state.error,
            )
        }
        Wire.AGENT_MSG_WORKSPACE_CONTEXT_RESULT -> state.copy(
            workspaceContext = message.workspaceContext,
            workspaceContextLoading = false,
        )
        Wire.AGENT_MSG_SESSION_META_RESULT -> {
            val convId = message.conversationId.orEmpty()
            val agId = message.agentId.orEmpty()
            if (convId.isBlank()) {
                state
            } else if (message.deleted == true) {
                val filtered = state.history.filterNot {
                    it.conversationId == convId && (agId.isBlank() || it.agentId.equals(agId, ignoreCase = true))
                }
                state.copy(history = filtered)
            } else {
                val updated = state.history.map { item ->
                    if (item.conversationId == convId && (agId.isBlank() || item.agentId.equals(agId, ignoreCase = true))) {
                        item.copy(
                            pinned = message.pinned ?: item.pinned,
                            title = message.title?.takeIf { it.isNotBlank() } ?: item.title,
                        )
                    } else {
                        item
                    }
                }
                state.copy(history = AgentStreamReducer.sortHistoryPinnedFirst(updated))
            }
        }
        else -> null
    }

    fun upsertTask(state: AgentSessionState, task: AgentTaskSummary): AgentSessionState {
        var base = state
        if (!task.crewRole.equals("worker", ignoreCase = true) && task.conversationId.isNotBlank()) {
            base = AgentBackgroundReattach.onBackgroundConversationDiscovered(
                state = base,
                runId = task.runId.ifBlank { task.taskId },
                taskId = task.taskId,
                agentId = task.agentId,
                cwd = task.cwd,
                conversationId = task.conversationId,
                titleHint = task.title,
                updatedAtSec = maxOf(task.updatedAt, task.createdAt),
            )
        }
        val nextTasks = upsertTaskList(base.tasks, task)
        val isCurrent = base.activeTaskId.isNotBlank() && base.activeTaskId == task.taskId
        val nextSeq = if (isCurrent && !base.awaitingReattachReplay) maxOf(base.lastTaskSeq, task.lastSeq) else base.lastTaskSeq
        val isTerminal = AgentBackgroundReattach.isTerminalTaskStatus(task.status)
        val targetRun = task.runId.ifBlank { task.taskId }
        val prevTask = base.tasks.firstOrNull { it.taskId == task.taskId || (targetRun.isNotEmpty() && it.runId == targetRun) }
        val detached = AgentBackgroundReattach.findDetachedRun(base.detachedRuns, targetRun, task.taskId)
        val wasTrackedActive = detached != null || (prevTask != null && AgentBackgroundReattach.isActiveTaskStatus(prevTask.status))
        val taskConv = task.conversationId.trim().ifEmpty { detached?.conversationId?.trim().orEmpty() }
        val nextUnread = when {
            !task.crewRole.equals("worker", ignoreCase = true) &&
                isTerminal &&
                wasTrackedActive &&
                task.status == Wire.AGENT_TASK_STATUS_DONE &&
                taskConv.isNotEmpty() &&
                taskConv != base.conversationId.trim() -> base.unreadDoneConversationIds + taskConv
            !isTerminal && taskConv.isNotEmpty() -> base.unreadDoneConversationIds - taskConv
            else -> base.unreadDoneConversationIds
        }
        val nextDetached = if (isTerminal) {
            AgentBackgroundReattach.removeDetachedRun(base.detachedRuns, targetRun, task.taskId)
        } else {
            base.detachedRuns
        }
        val matchesForegroundRun = base.activeRunId == task.runId || base.activeRunId == task.taskId
        val nextActiveRunId = if (isTerminal && matchesForegroundRun) {
            null
        } else {
            base.activeRunId
        }
        val nextAwaitingReplay = if (isTerminal && (isCurrent || matchesForegroundRun)) {
            false
        } else {
            base.awaitingReattachReplay
        }
        val nextMessages = if (isTerminal && (isCurrent || matchesForegroundRun) && targetRun.isNotBlank()) {
            val isDone = task.status == Wire.AGENT_TASK_STATUS_DONE
            val isCancelled = task.status == Wire.AGENT_TASK_STATUS_CANCELLED
            base.messages.map { curMsg ->
                if (curMsg.role == AgentMessageRole.ASSISTANT && curMsg.runId == targetRun && curMsg.streaming) {
                    curMsg.copy(
                        streaming = false,
                        activePhase = "",
                        statusText = "",
                        pendingApproval = null,
                        pendingQuestion = null,
                        cancelled = if (isDone) false else (isCancelled || curMsg.cancelled),
                        error = if (!isDone && !isCancelled && task.error.isNotBlank() && curMsg.error.isNullOrBlank()) {
                            task.error
                        } else {
                            curMsg.error
                        },
                        tools = curMsg.tools.map { t ->
                            if (t.status == AgentToolStatus.RUNNING) {
                                t.copy(status = if (isDone) AgentToolStatus.DONE else AgentToolStatus.ERROR)
                            } else {
                                t
                            }
                        },
                    )
                } else {
                    curMsg
                }
            }
        } else {
            base.messages
        }
        return base.copy(
            tasks = nextTasks,
            detachedRuns = nextDetached,
            unreadDoneConversationIds = nextUnread,
            activeRunId = nextActiveRunId,
            awaitingReattachReplay = nextAwaitingReplay,
            messages = nextMessages,
            lastTaskSeq = nextSeq,
        )
    }

    fun upsertTaskList(existing: List<AgentTaskSummary>, task: AgentTaskSummary): List<AgentTaskSummary> {
        val mutable = existing.filterNot { it.taskId == task.taskId }.toMutableList()
        mutable.add(0, task)
        return sortTasks(mutable)
    }

    fun sortTasks(tasks: List<AgentTaskSummary>): List<AgentTaskSummary> =
        tasks.sortedWith(
            compareByDescending<AgentTaskSummary> {
                it.status == Wire.AGENT_TASK_STATUS_AWAITING_APPROVAL ||
                    it.status == Wire.AGENT_TASK_STATUS_AWAITING_INPUT ||
                    it.status == Wire.AGENT_TASK_STATUS_RUNNING
            }.thenByDescending { maxOf(it.updatedAt, it.createdAt) },
        )
}
