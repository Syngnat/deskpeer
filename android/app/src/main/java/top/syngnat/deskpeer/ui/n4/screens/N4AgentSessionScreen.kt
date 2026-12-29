package top.syngnat.deskpeer.ui.n4.screens

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.view.WindowManager
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.HorizontalDivider
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import top.syngnat.deskpeer.AppViewModel
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.session.AgentInteractionMode
import top.syngnat.deskpeer.core.session.AgentSlashCommand
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette

@Composable
fun N4AgentSessionScreen(
    viewModel: AppViewModel,
    engine: SessionEngine,
    onExit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val sessionState by engine.state.collectAsStateWithLifecycle()
    val agentState by engine.agentState.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val clipboard = LocalClipboardManager.current
    val activity = remember(context) { context.findN4Activity() }
    val ioScope = rememberCoroutineScope()
    val copiedLabel = stringResource(R.string.agent_copied)
    val exportCopiedLabel = stringResource(R.string.agent_export_markdown_copied)
    val noCheckpointMsg = stringResource(R.string.agent_checkpoint_none)
    val savedNoticeFmt = stringResource(R.string.agent_artifact_saved_notice)
    val saveFailedMsg = stringResource(R.string.agent_artifact_save_failed)

    var prompt by rememberSaveable { mutableStateOf("") }
    var showWorkspaceHub by rememberSaveable { mutableStateOf(false) }
    var showPicker by rememberSaveable { mutableStateOf(false) }
    var pickerInitialTab by rememberSaveable { mutableIntStateOf(0) }
    var showDiff by rememberSaveable { mutableStateOf(false) }
    var showTasks by rememberSaveable { mutableStateOf(false) }
    var showCollab by rememberSaveable { mutableStateOf(false) }
    var showModelSheet by rememberSaveable { mutableStateOf(false) }
    var showHostFiles by rememberSaveable { mutableStateOf(false) }
    var upgradeSheet by rememberSaveable { mutableStateOf("") }
    var collabInitialTab by rememberSaveable { mutableIntStateOf(0) }
    var annotateTarget by remember { mutableStateOf<N4AnnotateTarget?>(null) }
    var pendingAnnotateAttachmentId by remember { mutableStateOf<String?>(null) }
    val cachedImageBitmaps = remember { mutableMapOf<String, Bitmap>() }

    val photoPicker = rememberLauncherForActivityResult(
        ActivityResultContracts.PickMultipleVisualMedia(Wire.AGENT_MAX_ATTACHMENTS_PER_RUN),
    ) { uris ->
        if (uris.isNotEmpty()) {
            uris.forEach { uri ->
                resolveAnnotateTargetFromUri(context, uri)?.let { target ->
                    cachedImageBitmaps[target.fileName] = target.bitmap
                }
            }
            viewModel.attachAgentUris(uris)
        }
    }
    val annotatePicker = rememberLauncherForActivityResult(
        ActivityResultContracts.PickVisualMedia(),
    ) { uri ->
        val pendingId = pendingAnnotateAttachmentId
        pendingAnnotateAttachmentId = null
        if (uri != null) {
            resolveAnnotateTargetFromUri(context, uri)?.let { target ->
                annotateTarget = target.copy(attachmentId = pendingId)
            }
        }
    }
    val filePicker = rememberLauncherForActivityResult(
        ActivityResultContracts.OpenMultipleDocuments(),
    ) { uris -> if (uris.isNotEmpty()) viewModel.attachAgentUris(uris) }

    BackHandler {
        when {
            annotateTarget != null -> annotateTarget = null
            upgradeSheet.isNotEmpty() -> upgradeSheet = ""
            showHostFiles -> showHostFiles = false
            showModelSheet -> showModelSheet = false
            showCollab -> showCollab = false
            showTasks -> showTasks = false
            showDiff -> showDiff = false
            showPicker -> showPicker = false
            !showWorkspaceHub && agentState.catalogLoaded -> {
                showWorkspaceHub = true
                viewModel.refreshAgentHistory()
            }
            else -> onExit()
        }
    }

    DisposableEffect(activity) {
        if (activity == null) return@DisposableEffect onDispose { }
        activity.window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        onDispose { activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON) }
    }

    DisposableEffect(lifecycleOwner, engine) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE) engine.onHostPause()
            if (event == Lifecycle.Event.ON_RESUME) engine.onHostResume()
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    fun copyToClipboard(text: String) {
        if (text.isEmpty()) return
        clipboard.setText(AnnotatedString(text))
        viewModel.showNotice(copiedLabel)
    }

    fun openPickerTab(tab: Int) {
        pickerInitialTab = tab.coerceIn(0, 2)
        showPicker = true
    }

    fun handleSlashCommand(cmd: AgentSlashCommand) {
        prompt = ""
        when (cmd) {
            AgentSlashCommand.DIFF -> {
                showDiff = true
                viewModel.requestAgentGitDiff()
            }
            AgentSlashCommand.TEST -> viewModel.sendAgentPrompt("Run the project tests and summarize any failures.")
            AgentSlashCommand.UNDO -> {
                val cp = agentState.messages.lastOrNull { it.checkpointId.isNotBlank() }?.checkpointId.orEmpty()
                if (cp.isNotBlank()) viewModel.rollbackAgentCheckpoint(cp) else viewModel.showNotice(noCheckpointMsg)
            }
            AgentSlashCommand.STATUS -> {
                showTasks = true
                viewModel.refreshAgentTasks()
            }
            AgentSlashCommand.SCREENSHOT -> viewModel.requestAgentHostSnapshot()
            AgentSlashCommand.REVIEW -> {
                collabInitialTab = 1
                showCollab = true
            }
            AgentSlashCommand.HANDOFF -> {
                collabInitialTab = 0
                showCollab = true
            }
        }
    }

    if (showWorkspaceHub && agentState.catalogLoaded && agentState.agents.isNotEmpty()) {
        N4AgentWorkspaceHub(
            agentState = agentState,
            onSelectAgent = viewModel::selectAgent,
            onOpenConversation = { item ->
                viewModel.openAgentConversation(item)
                showWorkspaceHub = false
            },
            onNewChatInProject = { path ->
                viewModel.selectAgentWorkspace(path)
                viewModel.newAgentConversation()
                showWorkspaceHub = false
            },
            onAddRoot = { path -> viewModel.addAgentRoot(path) },
            onOpenDirBrowser = { openPickerTab(1) },
            onRefresh = {
                viewModel.refreshAgentCatalog()
                viewModel.refreshAgentHistory()
            },
            onRefreshHistory = { viewModel.refreshAgentHistory() },
            onBackToChat = { showWorkspaceHub = false },
            onExit = onExit,
        )
    } else {
    Column(modifier = Modifier.fillMaxSize().background(n4.stageBg)) {
        N4AgentTopBar(
            agentState = agentState,
            onBackToWorkspaces = {
                showWorkspaceHub = true
                viewModel.refreshAgentHistory()
            },
            onSwitchMode = viewModel::switchAgentMode,
            onNewChat = viewModel::newAgentConversation,
            onOpenDiff = {
                showDiff = true
                viewModel.requestAgentGitDiff()
                viewModel.requestAgentGitStatus()
            },
            onOpenTasks = { showTasks = true },
            onOpenCollab = { collabInitialTab = 0; showCollab = true },
            onOpenUpgradeSheet = { upgradeSheet = it },
            onExportMarkdown = {
                val md = viewModel.formatAgentTranscriptMarkdown()
                if (md.isNotBlank()) { clipboard.setText(AnnotatedString(md)); viewModel.showNotice(exportCopiedLabel) }
            },
            onCycleApprovalPolicy = { viewModel.setAgentApprovalPolicy(nextApprovalPolicy(agentState.approvalPolicy)) },
            onEscalate = { targetKind -> viewModel.escalateAgentSession(targetKind, agentState.selectedCwd) },
            onExit = onExit,
        )
        HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
        N4AgentSessionBanners(
            warning = sessionState.warning,
            agentState = agentState,
            onClearWarning = engine::clearWarning,
            onOpenPickerTab = ::openPickerTab,
            onClearAgentError = viewModel::clearAgentError,
        )

        when {
            !agentState.catalogLoaded -> {
                N4AgentCatalogLoadingPane(
                    agentState = agentState,
                    onRetry = { viewModel.refreshAgentCatalog() },
                    modifier = Modifier.weight(1f),
                )
            }
            agentState.agents.isEmpty() -> {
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
                    onOpenWorkspacePicker = { openPickerTab(1) },
                    onOpenModelSheet = { showModelSheet = true },
                    onSendText = viewModel::sendAgentPtyText,
                    onSendBytes = viewModel::sendAgentPtyBytes,
                    onResize = viewModel::resizeAgentPty,
                    onClear = viewModel::clearAgentPty,
                    onRestart = viewModel::restartAgentPty,
                    onCopyOutput = ::copyToClipboard,
                    modifier = Modifier.weight(1f),
                )
            }
            else -> {
                N4AgentChatBody(
                    agentState = agentState,
                    onCopyText = ::copyToClipboard,
                    onRetryMessage = { viewModel.retryAgentMessage(it) },
                    onApprovalDecision = { id, dec, optId -> viewModel.sendAgentApprovalDecision(id, dec, optionId = optId) },
                    onQuestionAnswer = { qid, ans, cancel -> viewModel.sendAgentQuestionAnswer(qid, ans, cancel) },
                    onUndoCheckpoint = { cpId -> viewModel.rollbackAgentCheckpoint(cpId) },
                    onOpenDiff = {
                        showDiff = true
                        viewModel.requestAgentGitDiff()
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
                    modifier = Modifier.weight(1f),
                )
                HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
                val modes = agentState.selectedAgent?.modes.orEmpty()
                val agentDisplayName = agentState.selectedAgent?.name?.ifBlank { agentState.selectedAgentId }
                    ?: agentState.selectedAgentId
                N4AgentComposerBar(
                    agentState = agentState,
                    prompt = prompt,
                    onPromptChange = { prompt = it },
                    agentName = agentDisplayName,
                    availableModes = modes,
                    selectedMode = agentState.selectedMode,
                    pendingAttachments = agentState.pendingAttachments,
                    fileSearchResults = agentState.fileSearchResults,
                    fileSearchLoading = agentState.fileSearchLoading,
                    supportsSnapshot = agentState.supportsSnapshot,
                    snapshotLoading = agentState.snapshotLoading,
                    pendingSnapshot = agentState.pendingHostSnapshot,
                    onPickPhotos = {
                        photoPicker.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
                    },
                    onPickFiles = { filePicker.launch(arrayOf("*/*")) },
                    onPickRemoteFiles = {
                        showHostFiles = true
                        viewModel.browseAgentHostFiles(agentState.selectedCwd)
                    },
                    onAnnotateAttachment = { att ->
                        val bmp = cachedImageBitmaps[att.name]
                            ?: agentState.downloadedArtifacts.values.firstOrNull { it.artifact.attachmentId == att.id }
                                ?.bytes?.let { BitmapFactory.decodeByteArray(it, 0, it.size) }
                        if (bmp != null) {
                            annotateTarget = N4AnnotateTarget(att.id, att.name, bmp)
                        } else {
                            pendingAnnotateAttachmentId = att.id
                            annotatePicker.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
                        }
                    },
                    onRemoveAttachment = viewModel::removeAgentAttachment,
                    onSearchFiles = { q -> viewModel.searchAgentWorkspaceFiles(q) },
                    onSlashSuggestion = { item ->
                        if (item.builtIn != null) handleSlashCommand(item.builtIn) else prompt = "${item.command} "
                    },
                    onOpenModelSheet = { showModelSheet = true },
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
                    onVoiceUnavailable = { msg -> viewModel.showNotice(msg) },
                    onSelectMode = viewModel::selectAgentMode,
                    onToggleWorktree = viewModel::setAgentUseWorktree,
                    isRunning = agentState.isRunning,
                    canSend = agentState.canSend,
                    hasReadyAttachments = agentState.hasReadyAttachments,
                    canAttach = agentState.selectedCwd.isNotBlank() && !agentState.isRunning,
                    onSend = {
                        val toSend = AgentSlashCommand.normalizeSlashInput(prompt).trim()
                        val exactSlash = AgentSlashCommand.entries.firstOrNull { it.command.equals(toSend, ignoreCase = true) }
                        if (exactSlash != null) {
                            handleSlashCommand(exactSlash)
                        } else if ((toSend.isNotEmpty() || agentState.hasReadyAttachments) && viewModel.sendAgentPrompt(toSend)) {
                            prompt = ""
                        }
                    },
                    onStop = viewModel::cancelAgentRun,
                    queueBar = { N4AgentQueueBarBinding(viewModel, agentState, prompt) { prompt = "" } },
                )
            }
        }
    }
    }

    N4AgentCockpitSheets(
        viewModel = viewModel,
        agentState = agentState,
        showPicker = showPicker,
        pickerInitialTab = pickerInitialTab,
        onDismissPicker = { showPicker = false },
        showDiff = showDiff,
        onDismissDiff = { showDiff = false },
        showTasks = showTasks,
        onDismissTasks = { showTasks = false },
        showCollab = showCollab,
        collabInitialTab = collabInitialTab,
        onDismissCollab = { showCollab = false },
        showModelSheet = showModelSheet,
        onDismissModelSheet = { showModelSheet = false },
        showHostFiles = showHostFiles,
        onDismissHostFiles = { showHostFiles = false },
        upgradeSheet = upgradeSheet,
        onDismissUpgradeSheet = { upgradeSheet = "" },
        annotateTarget = annotateTarget,
        onDismissAnnotate = { annotateTarget = null },
        onCopyText = ::copyToClipboard,
    )
}
