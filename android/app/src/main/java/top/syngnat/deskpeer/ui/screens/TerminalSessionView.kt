package top.syngnat.deskpeer.ui.screens

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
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
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.DeleteSweep
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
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
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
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
import top.syngnat.deskpeer.core.model.ShellProfile
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.core.session.TerminalKeys
import top.syngnat.deskpeer.core.session.TerminalLayoutMath
import top.syngnat.deskpeer.ui.n4.screens.resolveActiveShellLabel
import top.syngnat.deskpeer.ui.theme.DeskPeer12TDarkPalette
import top.syngnat.deskpeer.ui.theme.StageBlack

private const val LEGACY_TERMINAL_RESIZE_DEBOUNCE_MS = 140L

@Composable
fun TerminalSessionView(
    viewModel: AppViewModel,
    engine: SessionEngine,
    onExit: () -> Unit,
) {
    val p = DeskPeer12TDarkPalette
    val state by engine.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val clipboard = LocalClipboardManager.current
    val activity = remember(context) { context.findTerminalActivity() }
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
    val fallbackShell = stringResource(R.string.terminal_shell_default_label)
    val activeShellLabel = resolveActiveShellLabel(state, fallbackShell)
    val switchShellDesc = stringResource(R.string.terminal_shell_switch_desc)

    BackHandler {
        if (showShellPicker) showShellPicker = false else onExit()
    }

    DisposableEffect(activity) {
        if (activity == null) return@DisposableEffect onDispose { }
        activity.window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        onDispose {
            activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        }
    }

    DisposableEffect(lifecycleOwner, engine) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_PAUSE -> engine.onHostPause()
                Lifecycle.Event.ON_RESUME -> engine.onHostResume()
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    LaunchedEffect(inputEnabled) {
        if (!inputEnabled) ctrlLatched = false
    }

    LaunchedEffect(targetCols, targetRows) {
        delay(LEGACY_TERMINAL_RESIZE_DEBOUNCE_MS)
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
        } else if (viewModel.sendTerminalText("$command\r")) {
            command = ""
            followOutput = true
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(StageBlack)
            .imePadding(),
    ) {
        // Top status bar
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .background(p.stageSurface)
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = state.targetName,
                            color = p.stageText,
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        TerminalBadge(
                            text = stringResource(if (state.shellMode) R.string.terminal_shell_badge else R.string.terminal_mode_badge),
                            fg = p.stageAccent,
                            bg = p.accentSoft,
                            border = p.accentBorder,
                        )
                        val routeLabel = buildString {
                            append(state.pathLabel.ifBlank { if (engine.isForceTurn) "TURN" else "P2P" })
                            state.rttMs?.let { append(" · ${it}ms") }
                        }
                        TerminalBadge(text = routeLabel, fg = p.stageMuted, bg = p.stageRaised, border = p.stageBorder)
                    }
                    if (state.terminalTitle.isNotBlank() || (!state.shellMode && state.terminalShells.isEmpty())) {
                        Text(
                            text = state.terminalTitle.ifBlank {
                                state.terminalShell.ifBlank { stringResource(R.string.terminal_connecting) }
                            },
                            color = p.stageMuted,
                            style = MaterialTheme.typography.labelSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                if (state.terminalExited) {
                    TerminalIconButton(
                        icon = Icons.Outlined.Refresh,
                        contentDescription = stringResource(R.string.terminal_restart),
                        tint = p.stageAccent,
                        onClick = {
                            followOutput = true
                            viewModel.restartTerminal()
                        },
                    )
                }
                TerminalIconButton(
                    icon = Icons.Outlined.DeleteSweep,
                    contentDescription = stringResource(R.string.terminal_clear),
                    tint = p.stageMuted,
                    onClick = viewModel::clearTerminal,
                )
                TerminalIconButton(
                    icon = Icons.Outlined.PowerSettingsNew,
                    contentDescription = stringResource(R.string.accessibility_disconnect),
                    tint = p.stageDanger,
                    onClick = onExit,
                )
            }

            if (state.terminalShells.isNotEmpty() || state.shellMode) {
                val pillShape = RoundedCornerShape(10.dp)
                val canPick = state.terminalShells.isNotEmpty()
                Row(
                    modifier = Modifier
                        .clip(pillShape)
                        .background(p.stageRaised)
                        .border(1.dp, p.stageBorder, pillShape)
                        .clickable(enabled = canPick, role = Role.Button) { showShellPicker = true }
                        .semantics { contentDescription = switchShellDesc }
                        .padding(horizontal = 9.dp, vertical = 5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Icon(Icons.Outlined.Terminal, contentDescription = null, tint = p.stageAccent, modifier = Modifier.size(14.dp))
                    Text(
                        text = activeShellLabel,
                        color = p.stageText,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (canPick) {
                        Icon(Icons.Outlined.KeyboardArrowDown, contentDescription = null, tint = p.stageMuted, modifier = Modifier.size(15.dp))
                    }
                }
            }
        }
        HorizontalDivider(color = p.stageBorder, thickness = 1.dp)

        // Optional error or exit banner
        state.terminalError?.let { errText ->
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(p.stageDanger.copy(alpha = 0.16f))
                    .padding(horizontal = 14.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(text = errText, color = p.stageDanger, style = MaterialTheme.typography.bodySmall)
            }
        }
        if (state.terminalExited) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(p.stageSurface)
                    .padding(horizontal = 14.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = stringResource(R.string.terminal_exited_code, state.terminalExitCode ?: 0),
                    color = p.stageMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
                TerminalKeyChip(
                    label = stringResource(R.string.terminal_restart),
                    accent = true,
                    onClick = {
                        followOutput = true
                        viewModel.restartTerminal()
                    },
                )
            }
            HorizontalDivider(color = p.stageBorder, thickness = 1.dp)
        }

        // Scrollable monospace terminal output canvas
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
                .padding(horizontal = 12.dp, vertical = 10.dp),
        ) {
            if (!state.terminalReady && outputText.isBlank()) {
                Text(
                    text = stringResource(R.string.terminal_starting_shell),
                    color = p.stageMuted,
                    fontFamily = FontFamily.Monospace,
                    fontSize = 13.sp,
                )
            } else {
                SelectionContainer {
                    Text(
                        text = outputText,
                        color = p.stageText,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 13.sp,
                        lineHeight = 18.sp,
                        softWrap = false,
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(horizontalOutputScroll),
                    )
                }
            }
        }

        HorizontalDivider(color = p.stageBorder, thickness = 1.dp)

        // Quick terminal key strip
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(p.stageSurface)
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 10.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TerminalKeyChip(
                label = stringResource(R.string.terminal_key_ctrl),
                accent = ctrlLatched,
                enabled = inputEnabled,
            ) { ctrlLatched = !ctrlLatched }
            TerminalKeys.quickKeys(state.terminalAppCursorKeys).forEach { (label, bytes) ->
                TerminalKeyChip(label = label, enabled = inputEnabled) { viewModel.sendTerminalBytes(bytes) }
            }
            TerminalKeyChip(label = stringResource(R.string.terminal_key_paste), enabled = inputEnabled) {
                val text = clipboard.getText()?.text
                if (!text.isNullOrEmpty()) viewModel.sendTerminalText(text)
            }
            TerminalKeyChip(label = stringResource(R.string.terminal_key_clear)) { viewModel.clearTerminal() }
        }

        // Command input bar
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(p.stageSurface)
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom))
                .padding(start = 10.dp, end = 10.dp, top = 4.dp, bottom = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = 42.dp)
                    .clip(RoundedCornerShape(12.dp))
                    .background(if (inputEnabled) p.stageRaised else StageBlack)
                    .border(1.dp, if (ctrlLatched && inputEnabled) p.stageAccent else p.stageBorder, RoundedCornerShape(12.dp))
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                contentAlignment = Alignment.CenterStart,
            ) {
                if (command.isEmpty()) {
                    Text(
                        text = stringResource(R.string.terminal_input_placeholder),
                        color = p.stageMuted,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 13.sp,
                    )
                }
                BasicTextField(
                    value = command,
                    onValueChange = { next ->
                        if (ctrlLatched && inputEnabled && next.length == command.length + 1 && next.startsWith(command)) {
                            val ctrlBytes = TerminalKeys.ctrlByteForChar(next.last())
                            if (ctrlBytes != null) {
                                if (viewModel.sendTerminalBytes(ctrlBytes)) {
                                    ctrlLatched = false
                                }
                                return@BasicTextField
                            }
                        }
                        command = next
                    },
                    enabled = inputEnabled,
                    singleLine = true,
                    textStyle = TextStyle(
                        color = if (inputEnabled) p.stageText else p.stageMuted,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 13.sp,
                    ),
                    cursorBrush = SolidColor(p.stageAccent),
                    keyboardOptions = KeyboardOptions(
                        autoCorrectEnabled = false,
                        imeAction = ImeAction.Send,
                    ),
                    keyboardActions = KeyboardActions(onSend = {
                        if (ctrlLatched && inputEnabled && command.length == 1) {
                            val ctrlBytes = TerminalKeys.ctrlByteForChar(command[0])
                            if (ctrlBytes != null) {
                                if (viewModel.sendTerminalBytes(ctrlBytes)) {
                                    ctrlLatched = false
                                    command = ""
                                }
                                return@KeyboardActions
                            }
                        }
                        submitCommand()
                    }),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            val sendDesc = stringResource(R.string.terminal_send)
            Box(
                modifier = Modifier
                    .size(42.dp)
                    .clip(RoundedCornerShape(12.dp))
                    .background(if (inputEnabled) p.accentSoft else p.stageRaised)
                    .border(1.dp, if (inputEnabled) p.accentBorder else p.stageBorder, RoundedCornerShape(12.dp))
                    .clickable(enabled = inputEnabled, role = Role.Button, onClick = ::submitCommand)
                    .semantics { contentDescription = sendDesc },
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    Icons.AutoMirrored.Outlined.Send,
                    contentDescription = null,
                    tint = if (inputEnabled) p.stageAccent else p.stageMuted,
                    modifier = Modifier.size(18.dp),
                )
            }
        }
    }

    if (showShellPicker) {
        LegacyShellPickerSheet(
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

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun LegacyShellPickerSheet(
    shells: List<ShellProfile>,
    activeShellId: String,
    defaultShellId: String,
    canManageShells: Boolean,
    onSelectShell: (String) -> Unit,
    onSetDefaultShell: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val p = DeskPeer12TDarkPalette
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = p.stageSurface,
        contentColor = p.stageText,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = stringResource(R.string.terminal_shell_picker_title),
                color = p.stageText,
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.Bold,
            )
            Text(
                text = stringResource(R.string.terminal_shell_picker_subtitle),
                color = p.stageMuted,
                style = MaterialTheme.typography.bodySmall,
            )
            if (shells.isEmpty()) {
                Text(
                    text = stringResource(R.string.terminal_shell_empty),
                    color = p.stageMuted,
                    style = MaterialTheme.typography.bodyMedium,
                    modifier = Modifier.padding(vertical = 12.dp),
                )
            } else {
                LazyColumn(
                    modifier = Modifier.fillMaxWidth().heightIn(max = 320.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    items(shells, key = { it.id }) { profile ->
                        val isActive = profile.id.isNotBlank() && profile.id == activeShellId
                        val isDefault = profile.isDefault || (defaultShellId.isNotBlank() && profile.id == defaultShellId)
                        val rowShape = RoundedCornerShape(12.dp)
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(rowShape)
                                .background(if (isActive) p.accentSoft else p.stageRaised)
                                .border(1.dp, if (isActive) p.accentBorder else p.stageBorder, rowShape)
                                .clickable(role = Role.Button) {
                                    onSelectShell(profile.id)
                                    onDismiss()
                                }
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Terminal,
                                contentDescription = null,
                                tint = if (isActive) p.stageAccent else p.stageMuted,
                                modifier = Modifier.size(18.dp),
                            )
                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Text(
                                        text = profile.name.ifBlank { profile.id },
                                        color = p.stageText,
                                        style = MaterialTheme.typography.titleSmall,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f, fill = false),
                                    )
                                    if (isDefault) {
                                        TerminalBadge(
                                            text = stringResource(R.string.terminal_shell_default_badge),
                                            fg = p.success,
                                            bg = p.stageSurface,
                                            border = p.success,
                                        )
                                    }
                                }
                                if (profile.path.isNotBlank()) {
                                    Text(
                                        text = profile.path,
                                        color = p.stageMuted,
                                        fontFamily = FontFamily.Monospace,
                                        fontSize = 11.sp,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                            if (canManageShells && !isDefault) {
                                val btnShape = RoundedCornerShape(8.dp)
                                Box(
                                    modifier = Modifier
                                        .defaultMinSize(minHeight = 32.dp)
                                        .clip(btnShape)
                                        .background(p.stageSurface)
                                        .border(1.dp, p.stageBorder, btnShape)
                                        .clickable(role = Role.Button) { onSetDefaultShell(profile.id) }
                                        .padding(horizontal = 8.dp, vertical = 5.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = stringResource(R.string.terminal_shell_set_default),
                                        color = p.stageAccent,
                                        style = MaterialTheme.typography.labelSmall,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                    )
                                }
                            }
                            if (isActive) {
                                Icon(Icons.Outlined.Check, contentDescription = null, tint = p.stageAccent, modifier = Modifier.size(18.dp))
                            }
                        }
                    }
                }
            }
            Spacer(Modifier.height(20.dp))
        }
    }
}

@Composable
private fun TerminalBadge(text: String, fg: Color, bg: Color, border: Color) {
    Box(
        modifier = Modifier
            .clip(CircleShape)
            .background(bg)
            .border(1.dp, border, CircleShape)
            .padding(horizontal = 7.dp, vertical = 2.dp),
    ) {
        Text(
            text = text,
            color = fg,
            style = MaterialTheme.typography.labelSmall,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            softWrap = false,
        )
    }
}

@Composable
private fun TerminalIconButton(
    icon: ImageVector,
    contentDescription: String,
    tint: Color,
    onClick: () -> Unit,
) {
    val p = DeskPeer12TDarkPalette
    Box(
        modifier = Modifier
            .size(36.dp)
            .clip(RoundedCornerShape(10.dp))
            .background(p.stageRaised)
            .border(1.dp, p.stageBorder, RoundedCornerShape(10.dp))
            .clickable(role = Role.Button, onClick = onClick)
            .semantics { this.contentDescription = contentDescription },
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(18.dp))
    }
}

@Composable
private fun TerminalKeyChip(
    label: String,
    accent: Boolean = false,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    val p = DeskPeer12TDarkPalette
    Box(
        modifier = Modifier
            .defaultMinSize(minHeight = 36.dp)
            .clip(RoundedCornerShape(9.dp))
            .background(
                when {
                    !enabled -> StageBlack
                    accent -> p.accentSoft
                    else -> p.stageRaised
                },
            )
            .border(
                1.dp,
                when {
                    !enabled -> p.stageBorder.copy(alpha = 0.5f)
                    accent -> p.accentBorder
                    else -> p.stageBorder
                },
                RoundedCornerShape(9.dp),
            )
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = when {
                !enabled -> p.stageMuted.copy(alpha = 0.5f)
                accent -> p.stageAccent
                else -> p.stageText
            },
            fontFamily = FontFamily.Monospace,
            fontSize = 12.sp,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            softWrap = false,
        )
    }
}

private tailrec fun Context.findTerminalActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findTerminalActivity()
    else -> null
}
