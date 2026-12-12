package top.syngnat.deskpeer.ui.n4.screens

import android.view.WindowManager
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.DeleteSweep
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.delay
import top.syngnat.deskpeer.AppViewModel
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.core.session.SessionUiState
import top.syngnat.deskpeer.core.session.TerminalKeys
import top.syngnat.deskpeer.core.session.TerminalLayoutMath
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

private const val TERMINAL_RESIZE_DEBOUNCE_MS = 140L

@Composable
fun N4TerminalSessionView(
    viewModel: AppViewModel,
    engine: SessionEngine,
    onExit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val state by engine.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val clipboard = LocalClipboardManager.current
    val activity = remember(context) { context.findN4Activity() }
    val density = LocalDensity.current
    val outputScroll = rememberScrollState()
    val horizontalOutputScroll = rememberScrollState()
    var command by rememberSaveable { mutableStateOf("") }
    var ctrlLatched by remember { mutableStateOf(false) }
    var showShellPicker by rememberSaveable { mutableStateOf(false) }
    var targetCols by remember { mutableIntStateOf(80) }
    var targetRows by remember { mutableIntStateOf(28) }
    var followOutput by remember { mutableStateOf(true) }

    val inputEnabled = state.terminalReady && !state.terminalExited

    BackHandler {
        if (showShellPicker) showShellPicker = false else onExit()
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
    LaunchedEffect(inputEnabled) {
        if (!inputEnabled) ctrlLatched = false
    }
    LaunchedEffect(targetCols, targetRows) {
        delay(TERMINAL_RESIZE_DEBOUNCE_MS)
        viewModel.resizeTerminal(targetCols, targetRows)
    }
    LaunchedEffect(outputScroll.value, outputScroll.isScrollInProgress) {
        if (outputScroll.isScrollInProgress) {
            followOutput = outputScroll.maxValue == 0 || (outputScroll.maxValue - outputScroll.value) <= 80
        }
    }

    val outputText = remember(state.terminalLines) { state.terminalLines.joinToString("\n") }
    LaunchedEffect(outputText, outputScroll.maxValue) {
        if (followOutput && !outputScroll.isScrollInProgress) {
            outputScroll.scrollTo(outputScroll.maxValue)
        }
    }

    fun submitCommand() {
        if (!inputEnabled) return
        if (command.isEmpty()) {
            viewModel.sendTerminalBytes(TerminalKeys.ENTER)
        } else if (viewModel.sendTerminalText(TerminalKeys.formatCommandInput(command))) {
            command = ""
            followOutput = true
        }
    }

    Column(modifier = Modifier.fillMaxSize().background(n4.stageBg).imePadding()) {
        N4TerminalTopBar(
            state = state,
            isForceTurn = engine.isForceTurn,
            onOpenShellPicker = { showShellPicker = true },
            onRestart = {
                followOutput = true
                viewModel.restartTerminal()
            },
            onClear = viewModel::clearTerminal,
            onExit = onExit,
        )
        HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)

        state.terminalError?.let { errText ->
            Box(Modifier.fillMaxWidth().background(n4.stageDanger.copy(alpha = 0.16f)).padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2)) {
                Text(errText, color = n4.stageDanger, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.Medium)
            }
        }
        if (state.terminalExited) {
            Row(
                modifier = Modifier.fillMaxWidth().background(n4.stageSurface).padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(stringResource(R.string.terminal_exited_code, state.terminalExitCode ?: 0), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
                N4TerminalKeyChip(
                    label = stringResource(R.string.terminal_restart),
                    accent = true,
                    onClick = {
                        followOutput = true
                        viewModel.restartTerminal()
                    },
                )
            }
            HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f)
                .onSizeChanged { size ->
                    if (size.width > 0 && size.height > 0) {
                        val (cols, rows) = TerminalLayoutMath.calculateGridSize(
                            widthPx = size.width,
                            heightPx = size.height,
                            density = density.density,
                            fontScale = density.fontScale,
                        )
                        targetCols = cols
                        targetRows = rows
                    }
                }
                .verticalScroll(outputScroll)
                .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
        ) {
            if (!state.terminalReady && outputText.isBlank()) {
                Text(stringResource(R.string.terminal_starting_shell), color = n4.stageMuted, fontFamily = FontFamily.Monospace, fontSize = N4TokensGen.TextSm)
            } else {
                SelectionContainer {
                    Text(
                        text = outputText,
                        color = n4.stageText,
                        fontFamily = FontFamily.Monospace,
                        fontSize = N4TokensGen.TextSm,
                        lineHeight = 18.sp,
                        softWrap = false,
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(horizontalOutputScroll),
                    )
                }
            }
        }

        HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
        N4TerminalSoftKeyStrip(
            inputEnabled = inputEnabled,
            ctrlLatched = ctrlLatched,
            onToggleCtrl = { ctrlLatched = !ctrlLatched },
            onSendBytes = { viewModel.sendTerminalBytes(it) },
            onPaste = {
                val text = clipboard.getText()?.text
                if (!text.isNullOrEmpty()) viewModel.sendTerminalText(TerminalKeys.formatPasteInput(text))
            },
            onClear = viewModel::clearTerminal,
            appCursorKeys = state.terminalAppCursorKeys,
            showRestart = state.terminalExited,
            restartAccent = state.terminalExited,
            onRestart = {
                followOutput = true
                viewModel.restartTerminal()
            },
        )
        N4TerminalCommandInputBar(
            command = command,
            enabled = inputEnabled,
            placeholder = stringResource(R.string.terminal_input_placeholder),
            ctrlLatched = ctrlLatched,
            onCommandChange = { command = it },
            onSendCtrlBytes = viewModel::sendTerminalBytes,
            onClearCtrl = { ctrlLatched = false },
            onSubmit = ::submitCommand,
            applyImeInsets = false,
        )
    }

    if (showShellPicker) {
        N4ShellPickerSheet(
            shells = state.terminalShells,
            activeShellId = state.terminalShellId,
            defaultShellId = state.terminalDefaultShell,
            canManageShells = state.canManageShells,
            onSelectShell = { shellId ->
                followOutput = true
                viewModel.switchTerminalShell(shellId)
            },
            onSetDefaultShell = { shellId -> viewModel.setDefaultTerminalShell(shellId) },
            onDismiss = { showShellPicker = false },
        )
    }
}

@Composable
private fun N4TerminalTopBar(
    state: SessionUiState,
    isForceTurn: Boolean,
    onOpenShellPicker: () -> Unit,
    onRestart: () -> Unit,
    onClear: () -> Unit,
    onExit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val fallbackShell = stringResource(R.string.terminal_shell_default_label)
    val activeShellLabel = resolveActiveShellLabel(state, fallbackShell)
    val switchShellDesc = stringResource(R.string.terminal_shell_switch_desc)

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.stageSurface)
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(
                        text = state.targetName,
                        color = n4.stageText,
                        fontSize = N4TokensGen.TextBase,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    DesignStatusPill(
                        text = stringResource(if (state.shellMode) R.string.terminal_shell_badge else R.string.terminal_mode_badge),
                        foregroundColor = n4.stageAccent,
                        backgroundColor = n4.stageAccent.copy(alpha = 0.16f),
                        dot = false,
                    )
                    val route = buildString {
                        append(state.pathLabel.ifBlank { if (isForceTurn) "TURN" else "P2P" })
                        state.rttMs?.let { append(" · ${it}ms") }
                    }
                    DesignStatusPill(
                        text = route,
                        foregroundColor = n4.stageMuted,
                        backgroundColor = n4.stageRaised,
                        dot = false,
                    )
                }
                if (state.terminalTitle.isNotBlank() || (!state.shellMode && state.terminalShells.isEmpty())) {
                    Text(
                        text = state.terminalTitle.ifBlank { state.terminalShell.ifBlank { stringResource(R.string.terminal_connecting) } },
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            if (state.terminalExited) {
                N4TerminalIconButton(Icons.Outlined.Refresh, stringResource(R.string.terminal_restart), n4.stageAccent, onRestart)
            }
            N4TerminalIconButton(Icons.Outlined.DeleteSweep, stringResource(R.string.terminal_clear), n4.stageMuted, onClear)
            N4TerminalIconButton(Icons.Outlined.PowerSettingsNew, stringResource(R.string.accessibility_disconnect), n4.stageDanger, onExit)
        }

        if (state.terminalShells.isNotEmpty() || state.shellMode) {
            val pillShape = RoundedCornerShape(N4TokensGen.RadiusSm)
            val clickable = state.terminalShells.isNotEmpty()
            Row(
                modifier = Modifier
                    .clip(pillShape)
                    .background(n4.stageRaised, pillShape)
                    .border(1.dp, n4.stageBorder, pillShape)
                    .clickable(enabled = clickable, role = Role.Button, onClick = onOpenShellPicker)
                    .semantics { contentDescription = switchShellDesc }
                    .padding(horizontal = 9.dp, vertical = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                Icon(Icons.Outlined.Terminal, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(14.dp))
                Text(
                    text = activeShellLabel,
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextXs,
                    fontFamily = FontFamily.Monospace,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (clickable) {
                    Icon(Icons.Outlined.KeyboardArrowDown, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(15.dp))
                }
            }
        }
    }
}

@Composable
private fun N4TerminalIconButton(icon: ImageVector, contentDescription: String, tint: Color, onClick: () -> Unit) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Box(
        modifier = Modifier
            .size(36.dp)
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .clickable(role = Role.Button, onClick = onClick)
            .semantics { this.contentDescription = contentDescription },
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(18.dp))
    }
}
