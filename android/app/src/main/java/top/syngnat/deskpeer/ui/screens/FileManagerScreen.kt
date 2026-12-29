package top.syngnat.deskpeer.ui.screens

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.graphics.Color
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
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette

private val CLASSIC_DUAL_PANE_MIN_WIDTH = 680.dp

@Composable
fun FileManagerScreen(
    engine: SessionEngine,
    isOverlay: Boolean,
    onCloseOrExit: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val context = LocalContext.current
    val activity = remember(context) { context.findFileManagerActivity() }
    val coroutineScope = rememberCoroutineScope()
    val controller = remember(engine) { engine.fileManager() }
    val sessionState by engine.state.collectAsStateWithLifecycle()
    val fmState by controller.state.collectAsStateWithLifecycle()
    var activeTab by rememberSaveable { mutableIntStateOf(0) }
    var dialog by remember { mutableStateOf<ClassicFileDialogState>(ClassicFileDialogState.None) }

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
        if (dialog != ClassicFileDialogState.None) {
            dialog = ClassicFileDialogState.None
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
            .background(p.bg)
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
                .background(p.surface)
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                .padding(horizontal = 12.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (isOverlay) {
                val backDesc = stringResource(R.string.files_back_to_desktop)
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(10.dp))
                        .background(p.surfaceAlt)
                        .border(1.dp, p.border, RoundedCornerShape(10.dp))
                        .clickable(role = Role.Button, onClick = onCloseOrExit)
                        .semantics { contentDescription = backDesc }
                        .padding(horizontal = 9.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(Icons.AutoMirrored.Outlined.ArrowBack, contentDescription = null, tint = p.textPrimary, modifier = Modifier.size(16.dp))
                    Text(stringResource(R.string.files_back_to_desktop), color = p.textPrimary, style = MaterialTheme.typography.labelMedium)
                }
            }
            Text(
                text = sessionState.targetName.ifBlank { remoteName },
                color = p.textPrimary,
                style = MaterialTheme.typography.titleMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            DesignStatusPill(text = stringResource(R.string.files_mode_badge), tint = p.accent)
            val routeLabel = buildString {
                append(sessionState.pathLabel.ifBlank { if (engine.isForceTurn) "TURN" else "P2P" })
                sessionState.rttMs?.let { append(" · ${it}ms") }
            }
            DesignStatusPill(text = routeLabel, tint = p.textSecondary)
            if (!isOverlay) {
                val disconnectDesc = stringResource(R.string.accessibility_disconnect)
                Box(
                    modifier = Modifier
                        .size(36.dp)
                        .clip(RoundedCornerShape(10.dp))
                        .background(p.dangerSoft)
                        .border(1.dp, p.danger.copy(alpha = 0.4f), RoundedCornerShape(10.dp))
                        .clickable(role = Role.Button, onClick = onCloseOrExit)
                        .semantics { contentDescription = disconnectDesc },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(Icons.Outlined.PowerSettingsNew, contentDescription = null, tint = p.danger, modifier = Modifier.size(18.dp))
                }
            }
        }
        HorizontalDivider(color = p.border, thickness = 1.dp)

        // Optional Session Warning Banner
        sessionState.warning?.takeIf { it.isNotBlank() && it != fmState.bannerMessage }?.let { warn ->
            ClassicFileBannerRow(
                message = warn,
                fg = p.warning,
                bg = p.warningSoft,
                onDismiss = engine::clearWarning,
            )
        }

        // Optional File Manager Banner
        fmState.bannerMessage?.takeIf { it.isNotBlank() }?.let { banner ->
            ClassicFileBannerRow(
                message = banner,
                fg = if (fmState.bannerIsError) p.danger else p.success,
                bg = if (fmState.bannerIsError) p.dangerSoft else p.successSoft,
                onDismiss = controller::dismissBanner,
            )
        }

        // Responsive Dual-Pane (>= 680dp) or 2-Tab (< 680dp)
        BoxWithConstraints(
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f)
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal)),
        ) {
            if (maxWidth >= CLASSIC_DUAL_PANE_MIN_WIDTH) {
                Row(modifier = Modifier.fillMaxSize()) {
                    ClassicFileManagerPane(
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
                        onNewFolder = { dialog = ClassicFileDialogState.NewFolder(false) },
                        onRename = { e -> dialog = ClassicFileDialogState.Rename(false, e.path, e.name) },
                        onDelete = { dialog = ClassicFileDialogState.DeleteConfirm(false, fmState.localPane.selectedPaths.size) },
                        modifier = Modifier.weight(1f).fillMaxHeight(),
                    )
                    Box(modifier = Modifier.width(1.dp).fillMaxHeight().background(p.border))
                    ClassicFileManagerPane(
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
                        onNewFolder = { dialog = ClassicFileDialogState.NewFolder(true) },
                        onRename = { e -> dialog = ClassicFileDialogState.Rename(true, e.path, e.name) },
                        onDelete = { dialog = ClassicFileDialogState.DeleteConfirm(true, fmState.remotePane.selectedPaths.size) },
                        modifier = Modifier.weight(1f).fillMaxHeight(),
                    )
                }
            } else {
                Column(modifier = Modifier.fillMaxSize()) {
                    val localLabel = buildString {
                        append(stringResource(R.string.files_tab_local))
                        if (fmState.localPane.selectedPaths.isNotEmpty()) append(" (${fmState.localPane.selectedPaths.size})")
                    }
                    val remoteLabel = buildString {
                        append(stringResource(R.string.files_tab_remote))
                        if (fmState.remotePane.selectedPaths.isNotEmpty()) append(" (${fmState.remotePane.selectedPaths.size})")
                    }
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .background(p.surface)
                            .padding(horizontal = 12.dp, vertical = 8.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        ClassicPaneTabPill(localLabel, activeTab == 0, Modifier.weight(1f)) { activeTab = 0 }
                        ClassicPaneTabPill(remoteLabel, activeTab == 1, Modifier.weight(1f)) { activeTab = 1 }
                    }
                    HorizontalDivider(color = p.border, thickness = 1.dp)
                    if (activeTab == 0) {
                        ClassicFileManagerPane(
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
                            onNewFolder = { dialog = ClassicFileDialogState.NewFolder(false) },
                            onRename = { e -> dialog = ClassicFileDialogState.Rename(false, e.path, e.name) },
                            onDelete = { dialog = ClassicFileDialogState.DeleteConfirm(false, fmState.localPane.selectedPaths.size) },
                            modifier = Modifier.fillMaxWidth().weight(1f),
                        )
                    } else {
                        ClassicFileManagerPane(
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
                            onNewFolder = { dialog = ClassicFileDialogState.NewFolder(true) },
                            onRename = { e -> dialog = ClassicFileDialogState.Rename(true, e.path, e.name) },
                            onDelete = { dialog = ClassicFileDialogState.DeleteConfirm(true, fmState.remotePane.selectedPaths.size) },
                            modifier = Modifier.fillMaxWidth().weight(1f),
                        )
                    }
                }
            }
        }

        ClassicFileTransferQueueBar(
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

    ClassicFileManagerDialogHost(
        dialog = dialog,
        onDismiss = { dialog = ClassicFileDialogState.None },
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

@Composable
private fun ClassicPaneTabPill(
    label: String,
    selected: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    Box(
        modifier = modifier
            .clip(CircleShape)
            .background(if (selected) p.accentSoft else p.surfaceAlt)
            .border(1.dp, if (selected) p.accentBorder else p.border, CircleShape)
            .clickable(role = Role.Tab, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = if (selected) p.accent else p.textSecondary,
            style = MaterialTheme.typography.labelLarge,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun ClassicFileBannerRow(
    message: String,
    fg: Color,
    bg: Color,
    onDismiss: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val dismissDesc = stringResource(R.string.files_dismiss_banner_desc)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(bg)
            .clickable(role = Role.Button, onClick = onDismiss)
            .padding(horizontal = 12.dp, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(Icons.Outlined.ErrorOutline, contentDescription = null, tint = fg, modifier = Modifier.size(16.dp))
        Text(text = message, color = fg, style = MaterialTheme.typography.labelMedium, modifier = Modifier.weight(1f))
        Icon(Icons.Outlined.Close, contentDescription = dismissDesc, tint = p.textMuted, modifier = Modifier.size(15.dp))
    }
}

private tailrec fun Context.findFileManagerActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findFileManagerActivity()
    else -> null
}
