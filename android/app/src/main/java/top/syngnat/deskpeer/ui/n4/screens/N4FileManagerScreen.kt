package top.syngnat.deskpeer.ui.n4.screens

import android.view.WindowManager
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AndroidLocalFsProvider
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

private val DUAL_PANE_MIN_WIDTH = 680.dp

@Composable
fun N4FileManagerScreen(
    engine: SessionEngine,
    isOverlay: Boolean,
    onCloseOrExit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val context = LocalContext.current
    val activity = remember(context) { context.findN4Activity() }
    val coroutineScope = rememberCoroutineScope()
    val controller = remember(engine) { engine.fileManager() }
    val sessionState by engine.state.collectAsStateWithLifecycle()
    val fmState by controller.state.collectAsStateWithLifecycle()
    var activeTab by rememberSaveable { mutableIntStateOf(0) } // 0 = Local, 1 = Remote
    var dialog by remember { mutableStateOf<N4FileDialogState>(N4FileDialogState.None) }

    DisposableEffect(activity, isOverlay) {
        if (isOverlay || activity == null) return@DisposableEffect onDispose { }
        activity.window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        onDispose { activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON) }
    }

    val pickFilesLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenMultipleDocuments(),
    ) { uris ->
        if (uris.isNotEmpty()) {
            val appCtx = context.applicationContext
            coroutineScope.launch {
                val sources = withContext(Dispatchers.IO) {
                    AndroidLocalFsProvider.resolveExternalSources(appCtx, uris)
                }
                if (sources.isNotEmpty()) {
                    controller.uploadExternalFiles(sources)
                }
            }
        }
    }

    BackHandler {
        if (dialog != N4FileDialogState.None) {
            dialog = N4FileDialogState.None
        } else {
            onCloseOrExit()
        }
    }

    val remoteName = fmState.remoteDeviceName.ifBlank { sessionState.targetName }
        .ifBlank { stringResource(R.string.files_pane_remote_fallback) }
    val localTitle = stringResource(R.string.files_pane_local_title)
    val remoteTitle = stringResource(R.string.files_pane_remote_title, remoteName)
    val transferReady = fmState.fsReady && fmState.filesReady && fmState.filePermissionGranted

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(n4.canvasBg)
            .pointerInput(Unit) {
                awaitPointerEventScope {
                    while (true) {
                        awaitPointerEvent().changes.forEach { it.consume() }
                    }
                }
            }
            .imePadding(),
    ) {
        // Dedicated Top Bar
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(n4.heroStart)
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            if (isOverlay) {
                val backDesc = stringResource(R.string.files_back_to_desktop)
                val btnShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                Row(
                    modifier = Modifier
                        .clip(btnShape)
                        .background(n4.keycapStart, btnShape)
                        .border(1.dp, n4.divider, btnShape)
                        .clickable(role = Role.Button, onClick = onCloseOrExit)
                        .semantics { contentDescription = backDesc }
                        .padding(horizontal = N4TokensGen.SpaceS2, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(Icons.AutoMirrored.Outlined.ArrowBack, contentDescription = null, tint = n4.textPrimary, modifier = Modifier.size(16.dp))
                    Text(
                        text = stringResource(R.string.files_back_to_desktop),
                        color = n4.textPrimary,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
            Text(
                text = sessionState.targetName.ifBlank { remoteName },
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextBase,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            DesignStatusPill(
                text = stringResource(R.string.files_mode_badge),
                foregroundColor = n4.focusRing,
                backgroundColor = n4.thumbStart,
                dot = false,
            )
            val routeLabel = buildString {
                append(sessionState.pathLabel.ifBlank { if (engine.isForceTurn) "TURN" else "P2P" })
                sessionState.rttMs?.let { append(" · ${it}ms") }
            }
            DesignStatusPill(
                text = routeLabel,
                foregroundColor = n4.textSecondary,
                backgroundColor = n4.grooveStart,
                dot = false,
            )
            if (!isOverlay) {
                val disconnectDesc = stringResource(R.string.accessibility_disconnect)
                val btnShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                Box(
                    modifier = Modifier
                        .size(34.dp)
                        .clip(btnShape)
                        .background(n4.dangerSoft, btnShape)
                        .border(1.dp, n4.danger.copy(alpha = 0.35f), btnShape)
                        .clickable(role = Role.Button, onClick = onCloseOrExit)
                        .semantics { contentDescription = disconnectDesc },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(Icons.Outlined.PowerSettingsNew, contentDescription = null, tint = n4.danger, modifier = Modifier.size(17.dp))
                }
            }
        }
        HorizontalDivider(color = n4.divider, thickness = 1.dp)

        // Optional Session Warning (standalone mode or distinct from file banner)
        sessionState.warning?.takeIf { it.isNotBlank() && it != fmState.bannerMessage }?.let { warn ->
            N4FileBannerRow(
                message = warn,
                fg = n4.warning,
                bg = n4.warningSoft,
                onDismiss = engine::clearWarning,
            )
        }

        // Optional File Manager Banner
        fmState.bannerMessage?.takeIf { it.isNotBlank() }?.let { banner ->
            N4FileBannerRow(
                message = banner,
                fg = if (fmState.bannerIsError) n4.danger else n4.success,
                bg = if (fmState.bannerIsError) n4.dangerSoft else n4.successSoft,
                onDismiss = controller::dismissBanner,
            )
        }

        // Responsive Dual-Pane (>= 680dp) or 2-Tab Portrait (< 680dp)
        BoxWithConstraints(
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f)
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal)),
        ) {
            if (maxWidth >= DUAL_PANE_MIN_WIDTH) {
                Row(modifier = Modifier.fillMaxSize()) {
                    N4FileManagerPane(
                        isRemote = false,
                        title = localTitle,
                        pane = fmState.localPane,
                        transferEnabled = transferReady,
                        channelReady = true,
                        permissionGranted = true,
                        onNavigate = controller::navigateLocal,
                        onNavigateUp = controller::navigateLocalUp,
                        onRefresh = controller::refreshLocal,
                        onFilterChange = controller::setLocalFilter,
                        onToggleSelect = controller::toggleLocalSelect,
                        onToggleSelectAll = controller::toggleLocalSelectAll,
                        onPrimaryTransfer = controller::uploadSelectedLocalToRemote,
                        onPickSystemFiles = { pickFilesLauncher.launch(arrayOf("*/*")) },
                        onNewFolder = { dialog = N4FileDialogState.NewFolder(isRemote = false) },
                        onRename = { entry -> dialog = N4FileDialogState.Rename(false, entry.path, entry.name) },
                        onDelete = { dialog = N4FileDialogState.DeleteConfirm(false, fmState.localPane.selectedPaths.size) },
                        modifier = Modifier.weight(1f).fillMaxHeight(),
                    )
                    Box(modifier = Modifier.width(1.dp).fillMaxHeight().background(n4.divider))
                    N4FileManagerPane(
                        isRemote = true,
                        title = remoteTitle,
                        pane = fmState.remotePane,
                        transferEnabled = transferReady,
                        channelReady = fmState.fsReady,
                        permissionGranted = fmState.filePermissionGranted,
                        onNavigate = controller::navigateRemote,
                        onNavigateUp = controller::navigateRemoteUp,
                        onRefresh = controller::refreshRemote,
                        onFilterChange = controller::setRemoteFilter,
                        onToggleSelect = controller::toggleRemoteSelect,
                        onToggleSelectAll = controller::toggleRemoteSelectAll,
                        onPrimaryTransfer = controller::downloadSelectedRemoteToLocal,
                        onNewFolder = { dialog = N4FileDialogState.NewFolder(isRemote = true) },
                        onRename = { entry -> dialog = N4FileDialogState.Rename(true, entry.path, entry.name) },
                        onDelete = { dialog = N4FileDialogState.DeleteConfirm(true, fmState.remotePane.selectedPaths.size) },
                        modifier = Modifier.weight(1f).fillMaxHeight(),
                    )
                }
            } else {
                Column(modifier = Modifier.fillMaxSize()) {
                    val localTabText = buildString {
                        append(stringResource(R.string.files_tab_local))
                        if (fmState.localPane.selectedPaths.isNotEmpty()) append(" (${fmState.localPane.selectedPaths.size})")
                    }
                    val remoteTabText = buildString {
                        append(stringResource(R.string.files_tab_remote))
                        if (fmState.remotePane.selectedPaths.isNotEmpty()) append(" (${fmState.remotePane.selectedPaths.size})")
                    }
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .background(n4.heroStart)
                            .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
                    ) {
                        DesignSegmented(
                            items = listOf(SegmentItem(label = localTabText), SegmentItem(label = remoteTabText)),
                            selectedIndex = activeTab,
                            onSelect = { activeTab = it },
                        )
                    }
                    HorizontalDivider(color = n4.divider, thickness = 1.dp)
                    if (activeTab == 0) {
                        N4FileManagerPane(
                            isRemote = false,
                            title = localTitle,
                            pane = fmState.localPane,
                            transferEnabled = transferReady,
                            channelReady = true,
                            permissionGranted = true,
                            onNavigate = controller::navigateLocal,
                            onNavigateUp = controller::navigateLocalUp,
                            onRefresh = controller::refreshLocal,
                            onFilterChange = controller::setLocalFilter,
                            onToggleSelect = controller::toggleLocalSelect,
                            onToggleSelectAll = controller::toggleLocalSelectAll,
                            onPrimaryTransfer = controller::uploadSelectedLocalToRemote,
                            onPickSystemFiles = { pickFilesLauncher.launch(arrayOf("*/*")) },
                            onNewFolder = { dialog = N4FileDialogState.NewFolder(isRemote = false) },
                            onRename = { entry -> dialog = N4FileDialogState.Rename(false, entry.path, entry.name) },
                            onDelete = { dialog = N4FileDialogState.DeleteConfirm(false, fmState.localPane.selectedPaths.size) },
                            modifier = Modifier.fillMaxWidth().weight(1f),
                        )
                    } else {
                        N4FileManagerPane(
                            isRemote = true,
                            title = remoteTitle,
                            pane = fmState.remotePane,
                            transferEnabled = transferReady,
                            channelReady = fmState.fsReady,
                            permissionGranted = fmState.filePermissionGranted,
                            onNavigate = controller::navigateRemote,
                            onNavigateUp = controller::navigateRemoteUp,
                            onRefresh = controller::refreshRemote,
                            onFilterChange = controller::setRemoteFilter,
                            onToggleSelect = controller::toggleRemoteSelect,
                            onToggleSelectAll = controller::toggleRemoteSelectAll,
                            onPrimaryTransfer = controller::downloadSelectedRemoteToLocal,
                            onNewFolder = { dialog = N4FileDialogState.NewFolder(isRemote = true) },
                            onRename = { entry -> dialog = N4FileDialogState.Rename(true, entry.path, entry.name) },
                            onDelete = { dialog = N4FileDialogState.DeleteConfirm(true, fmState.remotePane.selectedPaths.size) },
                            modifier = Modifier.fillMaxWidth().weight(1f),
                        )
                    }
                }
            }
        }

        // Bottom Collapsible Transfer Queue Bar
        N4FileTransferQueueBar(
            transfers = fmState.transfers,
            expanded = fmState.queueExpanded,
            canResume = transferReady,
            onToggleExpanded = controller::toggleQueueExpanded,
            onCancelTransfer = controller::cancelTransfer,
            onResumeTransfer = { controller.resumeTransfer(it) },
            onResumeAll = { controller.resumeAllTransfers() },
            onClearCompleted = controller::clearCompletedTransfers,
        )
    }

    N4FileManagerDialogHost(
        dialog = dialog,
        onDismiss = { dialog = N4FileDialogState.None },
        onCreateFolder = { isRemote, name ->
            if (isRemote) controller.createRemoteDir(name) else controller.createLocalDir(name)
        },
        onRename = { isRemote, path, newName ->
            if (isRemote) controller.renameRemote(path, newName) else controller.renameLocal(path, newName)
        },
        onConfirmDelete = { isRemote ->
            if (isRemote) controller.deleteRemoteSelected() else controller.deleteLocalSelected()
        },
    )
}
