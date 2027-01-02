package top.syngnat.deskpeer.ui.n4.screens

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.material3.HorizontalDivider
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.syngnat.deskpeer.AppViewModel
import top.syngnat.deskpeer.core.session.AgentAttachmentItem
import top.syngnat.deskpeer.core.session.AgentInteractionMode
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.core.session.AgentSlashCommand
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette

internal fun executeAgentSlashCommand(
    cmd: AgentSlashCommand,
    viewModel: AppViewModel,
    agentState: AgentSessionState,
    noCheckpointMsg: String,
    onOpenDiff: () -> Unit,
    onOpenTasks: () -> Unit,
    onOpenCollabTab: (Int) -> Unit,
) {
    when (cmd) {
        AgentSlashCommand.DIFF -> {
            onOpenDiff()
            viewModel.requestAgentGitDiff()
            viewModel.requestAgentGitStatus()
        }
        AgentSlashCommand.TEST -> viewModel.sendAgentPrompt("Run the project tests and summarize any failures.")
        AgentSlashCommand.UNDO -> {
            val cp = agentState.messages.lastOrNull { it.checkpointId.isNotBlank() }?.checkpointId.orEmpty()
            if (cp.isNotBlank()) viewModel.rollbackAgentCheckpoint(cp) else viewModel.showNotice(noCheckpointMsg)
        }
        AgentSlashCommand.STATUS -> {
            onOpenTasks()
            viewModel.refreshAgentTasks()
        }
        AgentSlashCommand.SCREENSHOT -> viewModel.requestAgentHostSnapshot()
        AgentSlashCommand.REVIEW -> onOpenCollabTab(1)
        AgentSlashCommand.HANDOFF -> onOpenCollabTab(0)
        AgentSlashCommand.CREW -> {
            viewModel.setAgentCrewModeEnabled(true)
            viewModel.setAgentCrewSheetOpen(true)
        }
    }
}

@Composable
internal fun ColumnScope.N4AgentSessionActiveBody(
    viewModel: AppViewModel,
    agentState: AgentSessionState,
    prompt: String,
    onPromptChange: (String) -> Unit,
    context: Context,
    ioScope: CoroutineScope,
    savedNoticeFmt: String,
    saveFailedMsg: String,
    cachedImageBitmaps: MutableMap<String, Bitmap>,
    onCopyText: (String) -> Unit,
    onOpenWorkspacePicker: () -> Unit,
    onOpenModelSheet: () -> Unit,
    onOpenDiff: () -> Unit,
    onPickPhotos: () -> Unit,
    onPickFiles: () -> Unit,
    onPickRemoteFiles: () -> Unit,
    onAnnotateAttachment: (AgentAttachmentItem) -> Unit,
    onSlashCommand: (AgentSlashCommand) -> Unit,
) {
    val n4 = LocalN4Palette.current
    when {
        !agentState.catalogLoaded && agentState.messages.isEmpty() && agentState.agents.isEmpty() -> {
            N4AgentCatalogLoadingPane(
                agentState = agentState,
                onRetry = { viewModel.refreshAgentCatalog() },
                modifier = Modifier.weight(1f),
            )
        }
        agentState.catalogLoaded && agentState.agents.isEmpty() -> {
            N4AgentNoAgentsPane(
                catalogLoading = agentState.catalogLoading,
                onRefresh = { viewModel.refreshAgentCatalog() },
                modifier = Modifier.weight(1f),
            )
        }
        agentState.interactionMode == AgentInteractionMode.PTY -> {
            N4AgentPtyPane(
                agentState = agentState,
                onBackToChat = { viewModel.switchAgentMode(AgentInteractionMode.CHAT) },
                onOpenWorkspacePicker = onOpenWorkspacePicker,
                onOpenModelSheet = onOpenModelSheet,
                onSendText = viewModel::sendAgentPtyText,
                onSendBytes = viewModel::sendAgentPtyBytes,
                onResize = viewModel::resizeAgentPty,
                onClear = viewModel::clearAgentPty,
                onRestart = viewModel::restartAgentPty,
                onCopyOutput = onCopyText,
                modifier = Modifier.weight(1f),
            )
        }
        else -> {
            N4AgentChatBody(
                agentState = agentState,
                onCopyText = onCopyText,
                onRetryMessage = { viewModel.retryAgentMessage(it) },
                onApprovalDecision = { id, dec, optId -> viewModel.sendAgentApprovalDecision(id, dec, optionId = optId) },
                onQuestionAnswer = { qid, ans, cancel -> viewModel.sendAgentQuestionAnswer(qid, ans, cancel) },
                onUndoCheckpoint = { cpId -> viewModel.rollbackAgentCheckpoint(cpId) },
                onOpenDiff = {
                    viewModel.clearAgentGitDiffOverride()
                    onOpenDiff()
                    viewModel.requestAgentGitDiff()
                    viewModel.requestAgentGitStatus()
                },
                onOpenFile = { path, line ->
                    viewModel.readAgentWorkspaceFile(path, startLine = line, maxLines = 200)
                },
                onDownloadArtifact = { artifact ->
                    viewModel.downloadAgentArtifact(artifactId = artifact.id, path = artifact.relPath.ifBlank { null })
                },
                onSaveArtifact = { artifact, bytes ->
                    ioScope.launch {
                        val ok = withContext(Dispatchers.IO) { saveArtifactBytesToDownloads(context, artifact, bytes) }
                        viewModel.showNotice(if (ok) String.format(savedNoticeFmt, artifact.name) else saveFailedMsg)
                    }
                },
                onEscalate = { target, cwd ->
                    viewModel.escalateAgentSession(target, cwd.ifBlank { agentState.selectedCwd })
                },
                onSwitchConversation = { item -> viewModel.openAgentConversation(item) },
                modifier = Modifier.weight(1f),
            )
            HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
            if (agentState.activeCrew != null) {
                N4AgentCrewDock(
                    agentState = agentState,
                    onOpenSheet = { viewModel.setAgentCrewSheetOpen(true) },
                    onInspectWorker = { worker -> viewModel.inspectAgentCrewWorkerStream(worker) },
                    onBackToBrainStream = { viewModel.inspectAgentCrewCoordinatorStream() },
                    onSteerWorker = { worker ->
                        viewModel.setAgentCrewSteerTarget(worker.dispatchId, agentState.steerInterrupt)
                    },
                    onPreviewDiffCwd = { wtPath ->
                        onOpenDiff()
                        viewModel.requestAgentGitDiffForCwd(wtPath)
                    },
                    onResolveGate = { gateId, res -> viewModel.resolveAgentCrewGate(gateId, res) },
                    onWorkerApprovalDecision = { worker, apId, dec, optId ->
                        val tid = worker.backgroundTaskId.ifBlank { worker.taskId }
                        viewModel.sendAgentApprovalDecision(apId, dec, taskId = tid, optionId = optId)
                    },
                    onWorkerQuestionAnswer = { worker, qId, ans, cancel ->
                        val tid = worker.backgroundTaskId.ifBlank { worker.taskId }
                        viewModel.sendAgentQuestionAnswer(qId, ans, cancel, taskId = tid)
                    },
                    onConfirmOrArmAction = { action -> viewModel.confirmOrArmAgentCrewAction(action) },
                    onDismissFinished = { viewModel.dismissFinishedAgentCrew() },
                )
            }
            val modes = agentState.selectedAgent?.modes.orEmpty()
            val agentDisplayName = agentState.selectedAgent?.name?.ifBlank { agentState.selectedAgentId }
                ?: agentState.selectedAgentId
            N4AgentComposerBar(
                agentState = agentState,
                prompt = prompt,
                onPromptChange = onPromptChange,
                agentName = agentDisplayName,
                availableModes = modes,
                selectedMode = agentState.selectedMode,
                pendingAttachments = agentState.pendingAttachments,
                fileSearchResults = agentState.fileSearchResults,
                fileSearchLoading = agentState.fileSearchLoading,
                supportsSnapshot = agentState.supportsSnapshot,
                snapshotLoading = agentState.snapshotLoading,
                pendingSnapshot = agentState.pendingHostSnapshot,
                onPickPhotos = onPickPhotos,
                onPickFiles = onPickFiles,
                onPickRemoteFiles = onPickRemoteFiles,
                onAnnotateAttachment = onAnnotateAttachment,
                onRemoveAttachment = viewModel::removeAgentAttachment,
                onSearchFiles = { q -> viewModel.searchAgentWorkspaceFiles(q) },
                onSlashSuggestion = { item ->
                    if (item.builtIn != null) onSlashCommand(item.builtIn) else onPromptChange("${item.command} ")
                },
                onOpenModelSheet = onOpenModelSheet,
                onPeekHostSnapshot = { viewModel.requestAgentHostSnapshot() },
                onAttachHostSnapshot = {
                    agentState.pendingHostSnapshot?.bytes?.let { bytes ->
                        BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.let { bmp ->
                            val name = agentState.pendingHostSnapshot?.artifact?.name ?: "snapshot.png"
                            cachedImageBitmaps[name] = bmp
                        }
                    }
                    viewModel.attachAgentHostSnapshot()
                },
                onDismissHostSnapshot = viewModel::clearAgentPendingHostSnapshot,
                onSelectMode = viewModel::selectAgentMode,
                onToggleWorktree = viewModel::setAgentUseWorktree,
                onToggleCrewMode = viewModel::setAgentCrewModeEnabled,
                onOpenCrewSheet = { viewModel.setAgentCrewSheetOpen(true) },
                onToggleSteerInterrupt = { intr ->
                    viewModel.setAgentCrewSteerTarget(agentState.steerTargetDispatchId, intr)
                },
                onClearSteerTarget = { viewModel.setAgentCrewSteerTarget(null) },
                isRunning = agentState.isRunning,
                canSend = agentState.canSend,
                hasReadyAttachments = agentState.hasReadyAttachments,
                canAttach = agentState.selectedCwd.isNotBlank(),
                onSend = {
                    val toSend = AgentSlashCommand.normalizeSlashInput(prompt).trim()
                    val exactSlash = AgentSlashCommand.entries.firstOrNull { it.command.equals(toSend, ignoreCase = true) }
                    if (exactSlash != null) {
                        onSlashCommand(exactSlash)
                    } else if ((toSend.isNotEmpty() || agentState.hasReadyAttachments) && viewModel.sendAgentPrompt(toSend)) {
                        onPromptChange("")
                    }
                },
                onStop = viewModel::cancelAgentRun,
                queueBar = { N4AgentQueueBarBinding(viewModel, agentState, prompt) { onPromptChange("") } },
            )
        }
    }
}
