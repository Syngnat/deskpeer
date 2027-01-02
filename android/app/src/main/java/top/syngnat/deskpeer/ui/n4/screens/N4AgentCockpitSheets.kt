package top.syngnat.deskpeer.ui.n4.screens

import android.graphics.Bitmap
import androidx.compose.runtime.Composable
import top.syngnat.deskpeer.AppViewModel
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.session.AgentAttachmentItem
import top.syngnat.deskpeer.core.session.AgentSessionState

internal data class N4AnnotateTarget(
    val attachmentId: String?,
    val fileName: String,
    val bitmap: Bitmap,
)

@Composable
internal fun N4AgentCockpitSheets(
    viewModel: AppViewModel,
    agentState: AgentSessionState,
    showPicker: Boolean,
    pickerInitialTab: Int,
    onDismissPicker: () -> Unit,
    showDiff: Boolean,
    onOpenDiff: () -> Unit = {},
    onDismissDiff: () -> Unit,
    showTasks: Boolean,
    onDismissTasks: () -> Unit,
    showCollab: Boolean,
    collabInitialTab: Int,
    onDismissCollab: () -> Unit,
    showModelSheet: Boolean,
    onDismissModelSheet: () -> Unit,
    showHostFiles: Boolean,
    onDismissHostFiles: () -> Unit,
    upgradeSheet: String = "",
    onDismissUpgradeSheet: () -> Unit = {},
    annotateTarget: N4AnnotateTarget?,
    onDismissAnnotate: () -> Unit,
    onCopyText: (String) -> Unit,
) {
    if (showPicker) {
        N4AgentPickerSheet(
            state = agentState,
            initialTab = pickerInitialTab,
            onSelectAgent = viewModel::selectAgent,
            onRefreshCatalog = { viewModel.refreshAgentCatalog() },
            onListDirs = viewModel::listAgentDirs,
            onSelectWorkspace = viewModel::selectAgentWorkspace,
            onAddRoot = { viewModel.addAgentRoot(it) },
            onOpenConversation = viewModel::openAgentConversation,
            onTogglePinSession = { viewModel.togglePinAgentSession(it) },
            onDeleteSession = { viewModel.deleteAgentSession(it) },
            onNewConversation = viewModel::newAgentConversation,
            onRefreshHistory = viewModel::refreshAgentHistory,
            onClearError = viewModel::clearAgentError,
            onDismiss = onDismissPicker,
        )
    }

    if (showDiff) {
        N4AgentDiffSheet(
            state = agentState,
            onRefresh = {
                viewModel.requestAgentGitDiff()
                viewModel.requestAgentGitStatus()
            },
            onRevertFile = { path -> viewModel.revertAgentGitFile(path) },
            onStageFile = { path, staged -> viewModel.stageAgentGitFile(path, staged) },
            onStageAll = { viewModel.stageAgentGitFile("", true) },
            onUnstageAll = { viewModel.stageAgentGitFile("", false) },
            onCommit = { msg -> viewModel.commitAgentGit(msg) },
            onCheckoutBranch = { br, create -> viewModel.checkoutAgentGitBranch(br, create) },
            onOpenFile = { path ->
                onDismissDiff()
                viewModel.readAgentWorkspaceFile(path, startLine = 1, maxLines = 200)
            },
            onRollbackCheckpoint = { cpId -> viewModel.rollbackAgentCheckpoint(cpId) },
            onDismiss = {
                viewModel.clearAgentGitDiffOverride()
                onDismissDiff()
            },
        )
    }

    if (agentState.crewSheetOpen) {
        N4AgentCrewSheet(
            state = agentState,
            onToggleCrewMode = viewModel::setAgentCrewModeEnabled,
            onSetAutoPool = { viewModel.setAgentCrewAllowedAgents(emptyList()) },
            onTogglePoolAgent = viewModel::toggleAgentCrewAllowedAgent,
            onSelectMaxParallel = viewModel::setAgentCrewMaxParallel,
            onRefreshCrews = { viewModel.requestAgentCrewList() },
            onSelectCrew = viewModel::selectActiveAgentCrew,
            onInspectWorker = { worker -> viewModel.inspectAgentCrewWorkerStream(worker) },
            onSteerWorker = { worker ->
                viewModel.setAgentCrewSteerTarget(worker.dispatchId, agentState.steerInterrupt)
            },
            onStopWorker = { worker ->
                viewModel.sendAgentCrewAction(Wire.AGENT_CREW_ACTION_STOP_WORKER, dispatchId = worker.dispatchId)
            },
            onPreviewDiffCwd = { wtPath ->
                onOpenDiff()
                viewModel.requestAgentGitDiffForCwd(wtPath)
            },
            onConfirmOrArmAction = { action -> viewModel.confirmOrArmAgentCrewAction(action) },
            onDismiss = { viewModel.setAgentCrewSheetOpen(false) },
        )
    }

    if (agentState.filePreviewLoading || agentState.filePreview != null) {
        N4AgentFilePreviewSheet(
            preview = agentState.filePreview,
            loading = agentState.filePreviewLoading,
            onCopy = onCopyText,
            onLoadNextLines = { path, startLine -> viewModel.readAgentWorkspaceFile(path, startLine, 200) },
            onDismiss = viewModel::clearAgentFilePreview,
        )
    }

    if (showTasks) {
        N4AgentTaskBoardSheet(
            state = agentState,
            onRefresh = { viewModel.refreshAgentTasks() },
            onSelectTask = { task ->
                if (task.taskId != agentState.activeTaskId &&
                    task.conversationId.isNotBlank() &&
                    !task.crewRole.equals("worker", ignoreCase = true)
                ) {
                    viewModel.openAgentConversation(
                        AgentHistoryItem(
                            agentId = task.agentId,
                            cwd = task.cwd,
                            conversationId = task.conversationId,
                            title = task.title,
                            updatedAt = maxOf(task.updatedAt, task.createdAt),
                        ),
                    )
                } else {
                    val since = if (task.taskId == agentState.activeTaskId) agentState.lastTaskSeq else 0L
                    viewModel.subscribeAgentTask(task.taskId, sinceSeq = since)
                }
            },
            onCancelTask = { taskId -> viewModel.cancelAgentTask(taskId) },
            onDeleteTask = { taskId -> viewModel.deleteAgentTask(taskId) },
            onDismiss = onDismissTasks,
        )
    }

    if (showCollab) {
        N4AgentReviewHandoffSheet(
            state = agentState,
            initialTab = collabInitialTab,
            onHandoff = { targetId, note -> viewModel.handoffAgent(targetId, note) },
            onCrossReview = { reviewerId, prompt -> viewModel.crossReviewAgent(reviewerId, prompt) },
            onFixSelected = { findings -> viewModel.fixAgentReviewFindings(findings) },
            onOpenFile = { path, line ->
                onDismissCollab()
                viewModel.readAgentWorkspaceFile(path, startLine = line, maxLines = 200)
            },
            onDismiss = onDismissCollab,
        )
    }

    if (showModelSheet) {
        N4AgentModelEffortSheet(
            state = agentState,
            onSelectModel = viewModel::selectAgentModel,
            onSelectEffort = viewModel::selectAgentEffort,
            onDismiss = onDismissModelSheet,
        )
    }

    if (showHostFiles) {
        N4AgentHostFileSheet(
            state = agentState,
            onBrowse = { path, allDisks -> viewModel.browseAgentHostFiles(path, allDisks) },
            onAttach = { entry -> viewModel.attachAgentHostFile(entry) },
            onDismiss = onDismissHostFiles,
        )
    }

    when (upgradeSheet) {
        "manage" -> N4AgentManageSheet(
            state = agentState,
            onToggleAgent = { id, on -> viewModel.manageAgentToggle(id, on) },
            onAddCustom = { n, b, m, a -> viewModel.manageAgentAddCustom(n, b, m, a) },
            onRemoveCustom = { id -> viewModel.manageAgentRemoveCustom(id) },
            onSetExternalGuest = { allow -> viewModel.manageAgentSetExternalGuest(allow) },
            onRedetect = { viewModel.manageAgentRedetect() },
            onDismiss = onDismissUpgradeSheet,
        )
        "arena" -> N4AgentArenaSheet(
            state = agentState,
            onLaunchArena = { ids, p -> viewModel.launchAgentArena(ids, p) },
            onRefreshWorktrees = { viewModel.requestAgentWorktrees() },
            onApplyWorktree = { path -> viewModel.applyAgentWorktree(path) },
            onRemoveWorktree = { path -> viewModel.removeAgentWorktree(path) },
            onDismiss = onDismissUpgradeSheet,
        )
        "context" -> N4AgentContextSheet(
            state = agentState,
            onRefresh = { viewModel.requestAgentWorkspaceContext() },
            onDismiss = onDismissUpgradeSheet,
        )
    }

    if (annotateTarget != null) {
        N4AgentImageAnnotatorDialog(
            bitmap = annotateTarget.bitmap,
            fileName = annotateTarget.fileName,
            onConfirmPng = { name, bytes ->
                annotateTarget.attachmentId?.let { viewModel.removeAgentAttachment(it) }
                viewModel.uploadAgentBytes(name, "image/png", bytes)
                onDismissAnnotate()
            },
            onDismiss = onDismissAnnotate,
        )
    }
}

internal fun nextApprovalPolicy(current: String): String = when (current) {
    Wire.AGENT_APPROVAL_POLICY_BALANCED -> Wire.AGENT_APPROVAL_POLICY_SAFE_AUTO
    Wire.AGENT_APPROVAL_POLICY_SAFE_AUTO -> Wire.AGENT_APPROVAL_POLICY_STRICT
    else -> Wire.AGENT_APPROVAL_POLICY_BALANCED
}

internal fun resolveAnnotateTargetFromUri(
    context: android.content.Context,
    uri: android.net.Uri,
): N4AnnotateTarget? = runCatching {
    context.contentResolver.openInputStream(uri)?.use { stream ->
        val bmp = android.graphics.BitmapFactory.decodeStream(stream) ?: return null
        val name = uri.lastPathSegment?.substringAfterLast('/')?.ifBlank { "image.png" } ?: "image.png"
        N4AnnotateTarget(attachmentId = null, fileName = name, bitmap = bmp)
    }
}.getOrNull()

internal fun resolveAnnotateTargetFromAttachment(
    att: AgentAttachmentItem,
    cachedBitmaps: Map<String, android.graphics.Bitmap>,
): N4AnnotateTarget? {
    val bmp = cachedBitmaps[att.id] ?: return null
    return N4AnnotateTarget(attachmentId = att.id, fileName = att.name, bitmap = bmp)
}
