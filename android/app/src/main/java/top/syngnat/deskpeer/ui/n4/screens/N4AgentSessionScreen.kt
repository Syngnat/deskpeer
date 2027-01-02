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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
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
import top.syngnat.deskpeer.core.session.AgentCrewReducer
import top.syngnat.deskpeer.core.session.AgentSlashCommand
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.core.session.SessionPhase
import top.syngnat.deskpeer.core.session.latestPendingPromptCueKey
import top.syngnat.deskpeer.core.session.shouldKeepAgentScreenOn
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette

@Composable
fun N4AgentSessionScreen(
    viewModel: AppViewModel,
    engine: SessionEngine,
    onExit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val sessionState by engine.state.collectAsStateWithLifecycle()
    val chromeState by viewModel.sessionChromeState.collectAsStateWithLifecycle()
    val agentState by engine.agentState.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val clipboard = LocalClipboardManager.current
    val haptic = LocalHapticFeedback.current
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
            agentState.crewSheetOpen -> viewModel.setAgentCrewSheetOpen(false)
            upgradeSheet.isNotEmpty() -> upgradeSheet = ""
            showHostFiles -> showHostFiles = false
            showModelSheet -> showModelSheet = false
            showCollab -> showCollab = false
            showTasks -> showTasks = false
            showDiff -> {
                viewModel.clearAgentGitDiffOverride()
                showDiff = false
            }
            showPicker -> showPicker = false
            !showWorkspaceHub && agentState.catalogLoaded -> {
                showWorkspaceHub = true
                viewModel.refreshAgentHistory()
            }
            else -> onExit()
        }
    }

    val keepScreenOn = shouldKeepAgentScreenOn(agentState)
    DisposableEffect(activity, keepScreenOn) {
        if (activity == null) return@DisposableEffect onDispose { }
        if (keepScreenOn) {
            activity.window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        } else {
            activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        }
        onDispose { activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON) }
    }

    var lastCuedPromptKey by rememberSaveable { mutableStateOf("") }
    val pendingCueKey = latestPendingPromptCueKey(agentState)
    LaunchedEffect(pendingCueKey) {
        if (!pendingCueKey.isNullOrEmpty() && pendingCueKey != lastCuedPromptKey) {
            lastCuedPromptKey = pendingCueKey
            haptic.performHapticFeedback(HapticFeedbackType.LongPress)
        }
    }

    var lastCrewNeedsYouCount by rememberSaveable { mutableIntStateOf(0) }
    val crewNeedsYouCount = AgentCrewReducer.effectiveNeedsYouCount(agentState.activeCrew)
    LaunchedEffect(crewNeedsYouCount) {
        if (AgentCrewReducer.shouldTriggerNeedsYouHaptic(lastCrewNeedsYouCount, crewNeedsYouCount)) {
            haptic.performHapticFeedback(HapticFeedbackType.LongPress)
        }
        lastCrewNeedsYouCount = crewNeedsYouCount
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
        executeAgentSlashCommand(
            cmd = cmd,
            viewModel = viewModel,
            agentState = agentState,
            noCheckpointMsg = noCheckpointMsg,
            onOpenDiff = { showDiff = true },
            onOpenTasks = { showTasks = true },
            onOpenCollabTab = { tab ->
                collabInitialTab = tab
                showCollab = true
            },
        )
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
                viewModel.clearAgentGitDiffOverride()
                showDiff = true
                viewModel.requestAgentGitDiff()
                viewModel.requestAgentGitStatus()
            },
            onOpenTasks = { showTasks = true },
            onOpenCollab = { collabInitialTab = 0; showCollab = true },
            onOpenUpgradeSheet = { sheet ->
                if (sheet == "crew") viewModel.setAgentCrewSheetOpen(true) else upgradeSheet = sheet
            },
            onExportMarkdown = {
                val md = viewModel.formatAgentTranscriptMarkdown()
                if (md.isNotBlank()) { clipboard.setText(AnnotatedString(md)); viewModel.showNotice(exportCopiedLabel) }
            },
            onCycleApprovalPolicy = { viewModel.setAgentApprovalPolicy(nextApprovalPolicy(agentState.approvalPolicy)) },
            onEscalate = { targetKind -> viewModel.escalateAgentSession(targetKind, agentState.selectedCwd) },
            onExit = onExit,
        )
        HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
        val reconnectBanner = if (sessionState.phase != SessionPhase.CONNECTED || chromeState?.reconnectingAgent == true) {
            chromeState?.statusDetail?.takeIf { it.isNotBlank() }
                ?: sessionState.statusDetail.ifBlank { stringResource(R.string.agent_status_reconnecting_task) }
        } else {
            null
        }
        N4AgentSessionBanners(
            reconnectingStatus = reconnectBanner,
            warning = sessionState.warning,
            agentState = agentState,
            onClearWarning = engine::clearWarning,
            onOpenPickerTab = ::openPickerTab,
            onClearAgentError = viewModel::clearAgentError,
        )

        N4AgentSessionActiveBody(
            viewModel = viewModel,
            agentState = agentState,
            prompt = prompt,
            onPromptChange = { prompt = it },
            context = context,
            ioScope = ioScope,
            savedNoticeFmt = savedNoticeFmt,
            saveFailedMsg = saveFailedMsg,
            cachedImageBitmaps = cachedImageBitmaps,
            onCopyText = ::copyToClipboard,
            onOpenWorkspacePicker = { openPickerTab(1) },
            onOpenModelSheet = { showModelSheet = true },
            onOpenDiff = { showDiff = true },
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
            onSlashCommand = ::handleSlashCommand,
        )
    }
    }

    N4AgentCockpitSheets(
        viewModel = viewModel,
        agentState = agentState,
        showPicker = showPicker,
        pickerInitialTab = pickerInitialTab,
        onDismissPicker = { showPicker = false },
        showDiff = showDiff,
        onOpenDiff = { showDiff = true },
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
