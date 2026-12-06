package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.HelpOutline
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.FolderCopy
import androidx.compose.material.icons.outlined.GridView
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.Monitor
import androidx.compose.material.icons.outlined.Mouse
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.ScreenRotation
import androidx.compose.material.icons.outlined.Splitscreen
import androidx.compose.material.icons.outlined.TouchApp
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import top.syngnat.deskpeer.AppViewModel
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.InputMappings
import top.syngnat.deskpeer.core.session.PointerControlMode
import top.syngnat.deskpeer.core.session.SessionChromeState
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.core.session.SessionOrientation
import top.syngnat.deskpeer.core.session.SessionPhase
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
fun N4SessionTopHud(
    viewModel: AppViewModel,
    onDisconnect: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val live by viewModel.sessionState.collectAsStateWithLifecycle()
    val state = live ?: return
    val shape = RoundedCornerShape(N4TokensGen.RadiusPill)

    Row(
        modifier = Modifier
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
            .padding(top = N4TokensGen.SpaceS2, start = N4TokensGen.SpaceS3, end = N4TokensGen.SpaceS3)
            .clip(shape)
            .background(n4.stageSurface.copy(alpha = 0.94f), shape)
            .border(1.dp, n4.stageBorder, shape)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        Box(Modifier.size(8.dp).clip(CircleShape).background(n4.stageAccent))
        Text(
            text = state.targetName,
            color = n4.stageText,
            fontSize = N4TokensGen.TextSm,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = 150.dp),
        )
        val badge = buildString {
            append(state.pathLabel.ifBlank { "P2P" })
            state.rttMs?.let { append(" · ${it}ms") }
            state.fps?.let { append(" · ${it}fps") }
        }
        Text(text = badge, color = n4.stageAccent, fontSize = N4TokensGen.TextXs, fontFamily = FontFamily.Monospace)
        if (!state.permissions.mouse && !state.permissions.keyboard) {
            Icon(Icons.Outlined.Visibility, contentDescription = null, tint = n4.warning, modifier = Modifier.size(15.dp))
        }
        Box(
            modifier = Modifier
                .clip(CircleShape)
                .background(n4.stageDanger.copy(alpha = 0.2f), CircleShape)
                .clickable(onClick = onDisconnect)
                .padding(horizontal = 8.dp, vertical = 4.dp),
        ) {
            Icon(Icons.Outlined.PowerSettingsNew, contentDescription = stringResource(R.string.session_disconnect), tint = n4.stageDanger, modifier = Modifier.size(15.dp))
        }
    }
}

@Composable
fun N4SessionWarningBanner(
    warning: String?,
    controlsVisible: Boolean,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val text = warning?.takeIf { it.isNotBlank() } ?: return
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
    Row(
        modifier = modifier
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
            .padding(top = if (controlsVisible) 58.dp else 14.dp, start = 16.dp, end = 16.dp)
            .widthIn(max = 460.dp)
            .clip(shape)
            .background(n4.stageSurface.copy(alpha = 0.96f), shape)
            .border(1.dp, n4.warning, shape)
            .clickable(onClick = onDismiss)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(Icons.Outlined.ErrorOutline, contentDescription = null, tint = n4.warning, modifier = Modifier.size(16.dp))
        Text(
            text = text,
            color = n4.stageText,
            fontSize = N4TokensGen.TextSm,
            modifier = Modifier.weight(1f, fill = false),
        )
        Icon(Icons.Outlined.Close, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(15.dp))
    }
}

@Composable
fun N4ShortcutStrip(engine: SessionEngine) {
    val n4 = LocalN4Palette.current
    val pill = RoundedCornerShape(N4TokensGen.RadiusSm)
    Row(
        modifier = Modifier
            .padding(horizontal = 14.dp, vertical = 2.dp)
            .horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        InputMappings.quickStrip(engine.targetPlatform).forEach { shortcut ->
            Text(
                text = shortcut.label,
                color = n4.stageText,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier
                    .clip(pill)
                    .background(n4.stageSurface.copy(alpha = 0.94f), pill)
                    .border(1.dp, n4.stageBorder, pill)
                    .clickable { engine.sendShortcut(shortcut.modifiers, shortcut.key) }
                    .padding(horizontal = 10.dp, vertical = 6.dp),
            )
        }
    }
}

@Composable
fun N4SessionToolRail(
    state: SessionChromeState,
    pointerMode: PointerControlMode,
    orientation: SessionOrientation,
    portraitSplitDeck: Boolean,
    onTogglePointerMode: () -> Unit,
    onToggleSplitDeck: () -> Unit,
    onToggleOrientation: () -> Unit,
    onShowAllWindows: () -> Unit,
    onShowDesktop: () -> Unit,
    onKeyboard: () -> Unit,
    onFiles: () -> Unit,
    onMonitor: () -> Unit,
    onQuality: () -> Unit,
    onGestures: () -> Unit,
    onDisconnect: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusLg)
    Row(
        modifier = Modifier
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2)
            .clip(shape)
            .background(n4.stageSurface.copy(alpha = 0.94f), shape)
            .border(1.dp, n4.stageBorder, shape)
            .horizontalScroll(rememberScrollState())
            .padding(horizontal = N4TokensGen.SpaceS2, vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS1),
    ) {
        if (state.permissions.mouse) {
            N4RailButton(
                label = stringResource(if (pointerMode.isVirtualMouse) R.string.session_tool_trackpad else R.string.session_tool_direct),
                icon = if (pointerMode.isVirtualMouse) Icons.Outlined.Mouse else Icons.Outlined.TouchApp,
                active = pointerMode.isVirtualMouse,
                onClick = onTogglePointerMode,
            )
        }
        if (!orientation.isLandscape && state.permissions.mouse) {
            N4RailButton(stringResource(R.string.portrait_deck_toggle), Icons.Outlined.Splitscreen, portraitSplitDeck, onToggleSplitDeck)
        }
        if (state.permissions.keyboard) {
            N4RailButton(stringResource(R.string.session_tool_all_windows), Icons.Outlined.GridView, false, onShowAllWindows)
            N4RailButton(stringResource(R.string.session_tool_show_desktop), Icons.Outlined.DesktopWindows, false, onShowDesktop)
            N4RailButton(stringResource(R.string.session_tool_keyboard), Icons.Outlined.Keyboard, false, onKeyboard)
        }
        if (state.permissions.files) {
            N4RailButton(stringResource(R.string.session_tool_files), Icons.Outlined.FolderCopy, false, onFiles)
        }
        N4RailButton(stringResource(R.string.session_tool_rotate), Icons.Outlined.ScreenRotation, false, onToggleOrientation)
        if (state.monitors.isNotEmpty()) {
            N4RailButton(stringResource(R.string.session_tool_monitor), Icons.Outlined.Monitor, false, onMonitor)
        }
        N4RailButton(stringResource(R.string.session_tool_quality), Icons.Outlined.Tune, false, onQuality)
        N4RailButton(stringResource(R.string.session_tool_gestures), Icons.AutoMirrored.Outlined.HelpOutline, false, onGestures)
        N4RailButton(stringResource(R.string.session_tool_disconnect), Icons.Outlined.PowerSettingsNew, false, onDisconnect, danger = true)
    }
}

@Composable
private fun N4RailButton(
    label: String,
    icon: ImageVector,
    active: Boolean,
    onClick: () -> Unit,
    danger: Boolean = false,
) {
    val n4 = LocalN4Palette.current
    val fg = when {
        danger -> n4.stageDanger
        active -> n4.stageAccent
        else -> n4.stageText
    }
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Column(
        modifier = Modifier
            .defaultMinSize(minWidth = 54.dp, minHeight = 46.dp)
            .clip(shape)
            .background(if (active) n4.stageAccent.copy(alpha = 0.16f) else n4.stageRaised, shape)
            .clickable(onClick = onClick)
            .padding(horizontal = 8.dp, vertical = 5.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Icon(icon, contentDescription = null, tint = fg, modifier = Modifier.size(18.dp))
        Text(label, color = fg, fontSize = N4TokensGen.TextXs, maxLines = 1)
    }
}

@Composable
fun N4SessionLifecycleOverlay(
    state: SessionChromeState,
    onRetryWithTurn: () -> Unit,
    onExit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val isTerminal = state.phase == SessionPhase.ERROR || state.phase == SessionPhase.ENDED
    val cardShape = RoundedCornerShape(N4TokensGen.RadiusXl)

    Box(
        modifier = Modifier.fillMaxSize().background(n4.stageBg.copy(alpha = 0.92f)),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            modifier = Modifier
                .widthIn(max = 460.dp)
                .padding(N4TokensGen.SpaceS5)
                .clip(cardShape)
                .background(n4.stageSurface, cardShape)
                .border(1.dp, n4.stageBorder, cardShape)
                .padding(N4TokensGen.SpaceS5),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
        ) {
            if (!isTerminal) {
                CircularProgressIndicator(color = n4.stageAccent, strokeWidth = 2.5.dp, modifier = Modifier.size(28.dp))
                val title = when (state.phase) {
                    SessionPhase.WAITING_APPROVAL -> stringResource(
                        when {
                            state.filesMode -> R.string.files_session_waiting_title
                            state.agentMode -> R.string.agent_session_waiting_title
                            state.shellMode -> R.string.shell_session_waiting_title
                            else -> R.string.session_waiting_title
                        },
                    )
                    SessionPhase.NEGOTIATING -> stringResource(R.string.session_negotiating_title)
                    else -> stringResource(R.string.session_preparing)
                }
                Text(title, color = n4.stageText, fontSize = N4TokensGen.TextLg, fontWeight = FontWeight.Bold, textAlign = TextAlign.Center)
                val fallbackBodyRes = when {
                    state.phase == SessionPhase.WAITING_APPROVAL && state.filesMode -> R.string.files_session_waiting_body
                    state.phase == SessionPhase.WAITING_APPROVAL && state.agentMode -> R.string.agent_session_waiting_body
                    state.phase == SessionPhase.WAITING_APPROVAL && state.shellMode -> R.string.shell_session_waiting_body
                    state.filesMode -> R.string.files_session_negotiating_body
                    state.agentMode -> R.string.agent_session_negotiating_body
                    state.shellMode -> R.string.shell_session_negotiating_body
                    else -> R.string.session_negotiating_body
                }
                Text(
                    text = state.warning?.takeIf { it.isNotBlank() }
                        ?: state.statusDetail.ifBlank { stringResource(fallbackBodyRes) },
                    color = if (!state.warning.isNullOrBlank()) n4.warning else n4.stageMuted,
                    fontSize = N4TokensGen.TextSm,
                    textAlign = TextAlign.Center,
                )
            } else {
                val isError = state.phase == SessionPhase.ERROR
                Icon(
                    if (isError) Icons.Outlined.ErrorOutline else Icons.Outlined.CheckCircle,
                    contentDescription = null,
                    tint = if (isError) n4.stageDanger else n4.stageAccent,
                    modifier = Modifier.size(34.dp),
                )
                Text(
                    text = stringResource(if (isError) R.string.session_error_title else R.string.session_ended_title),
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextLg,
                    fontWeight = FontWeight.Bold,
                    textAlign = TextAlign.Center,
                )
                Text(text = state.error ?: state.statusDetail, color = n4.stageMuted, fontSize = N4TokensGen.TextSm, textAlign = TextAlign.Center)
                Spacer(Modifier.height(N4TokensGen.SpaceS1))
                if (isError && state.canRetryWithTurn) {
                    val btnShape = RoundedCornerShape(N4TokensGen.RadiusMd)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(btnShape)
                            .background(n4.stageAccent, btnShape)
                            .clickable(onClick = onRetryWithTurn)
                            .padding(vertical = N4TokensGen.SpaceS3),
                        horizontalArrangement = Arrangement.Center,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(Icons.Outlined.Refresh, contentDescription = null, tint = n4.stageBg, modifier = Modifier.size(18.dp))
                        Spacer(Modifier.width(8.dp))
                        Text(stringResource(R.string.session_retry_turn), color = n4.stageBg, fontSize = N4TokensGen.TextBase, fontWeight = FontWeight.Bold)
                    }
                }
                val backShape = RoundedCornerShape(N4TokensGen.RadiusMd)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(backShape)
                        .background(n4.stageRaised, backShape)
                        .border(1.dp, n4.stageBorder, backShape)
                        .clickable(onClick = onExit)
                        .padding(vertical = N4TokensGen.SpaceS3),
                    horizontalArrangement = Arrangement.Center,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(Icons.AutoMirrored.Outlined.ArrowBack, contentDescription = null, tint = n4.stageText, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(8.dp))
                    Text(stringResource(R.string.session_return), color = n4.stageText, fontSize = N4TokensGen.TextBase, fontWeight = FontWeight.SemiBold)
                }
            }
        }
    }
}
