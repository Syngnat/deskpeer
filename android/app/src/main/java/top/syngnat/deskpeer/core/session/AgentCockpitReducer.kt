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
        Wire.AGENT_MSG_TASK_LIST_RESULT -> state.copy(
            tasks = sortTasks(message.tasks.orEmpty()),
            tasksLoading = false,
        )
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
            val nextSeq = maxOf(state.lastTaskSeq, message.lastSeq ?: 0L, task?.lastSeq ?: 0L)
            val nextActiveRunId = if (task != null && (task.status == Wire.AGENT_TASK_STATUS_RUNNING ||
                    task.status == Wire.AGENT_TASK_STATUS_AWAITING_APPROVAL ||
                    task.status == Wire.AGENT_TASK_STATUS_AWAITING_INPUT)
            ) {
                task.runId.ifBlank { task.taskId }
            } else if (task != null) {
                if (state.activeRunId == task.runId || state.activeRunId == task.taskId) null else state.activeRunId
            } else {
                state.activeRunId
            }
            val nextDiscarded = state.discardedRunIds
                .minus(listOfNotNull(task?.runId?.takeIf { it.isNotBlank() }, task?.taskId?.takeIf { it.isNotBlank() }, nextActiveTaskId.takeIf { it.isNotBlank() }).toSet())
            val hydratedMessages = if (task?.pendingApproval != null || task?.pendingQuestion != null) {
                val targetRun = task.runId.ifBlank { task.taskId }
                val idx = state.messages.indexOfLast { it.role == AgentMessageRole.ASSISTANT && (it.runId == targetRun || targetRun.isBlank()) }
                if (idx >= 0) {
                    state.messages.toMutableList().apply {
                        this[idx] = this[idx].copy(
                            pendingApproval = task.pendingApproval ?: this[idx].pendingApproval,
                            pendingQuestion = task.pendingQuestion ?: this[idx].pendingQuestion,
                            streaming = true,
                        )
                    }
                } else {
                    state.messages + AgentChatMessage(
                        id = "assistant-$targetRun",
                        role = AgentMessageRole.ASSISTANT,
                        runId = targetRun,
                        agentId = task.agentId,
                        agentName = task.agentName.ifBlank { task.agentId },
                        pendingApproval = task.pendingApproval,
                        pendingQuestion = task.pendingQuestion,
                        streaming = true,
                    )
                }
            } else {
                state.messages
            }
            state.copy(
                tasks = nextTasks,
                activeTaskId = nextActiveTaskId,
                activeRunId = nextActiveRunId,
                discardedRunIds = nextDiscarded,
                messages = hydratedMessages,
                lastTaskSeq = nextSeq,
                selectedAgentId = task?.agentId?.takeIf { it.isNotBlank() } ?: state.selectedAgentId,
                selectedCwd = task?.cwd?.takeIf { it.isNotBlank() } ?: state.selectedCwd,
                conversationId = task?.conversationId?.takeIf { it.isNotBlank() } ?: state.conversationId,
            )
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
        else -> null
    }

    fun upsertTask(state: AgentSessionState, task: AgentTaskSummary): AgentSessionState {
        val nextTasks = upsertTaskList(state.tasks, task)
        val isCurrent = state.activeTaskId.isNotBlank() && state.activeTaskId == task.taskId
        val nextSeq = if (isCurrent) maxOf(state.lastTaskSeq, task.lastSeq) else state.lastTaskSeq
        return state.copy(
            tasks = nextTasks,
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
