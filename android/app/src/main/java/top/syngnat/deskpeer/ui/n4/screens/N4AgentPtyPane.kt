package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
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
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.core.session.AgentSlashCommand
import top.syngnat.deskpeer.core.session.TerminalKeys
import top.syngnat.deskpeer.core.session.TerminalLayoutMath
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

private const val PTY_RESIZE_DEBOUNCE_MS = 140L

@Composable
internal fun N4AgentPtyPane(
    agentState: AgentSessionState,
    onBackToChat: () -> Unit,
    onOpenWorkspacePicker: () -> Unit,
    onOpenModelSheet: () -> Unit,
    onSendText: (String) -> Boolean,
    onSendBytes: (ByteArray) -> Boolean,
    onResize: (Int, Int) -> Unit,
    onClear: () -> Unit,
    onRestart: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val n4 = LocalN4Palette.current
    val density = LocalDensity.current
    val clipboard = LocalClipboardManager.current
    val outputScroll = rememberScrollState()
    val horizontalOutputScroll = rememberScrollState()
    var command by rememberSaveable { mutableStateOf("") }
    var ctrlLatched by remember { mutableStateOf(false) }
    var targetCols by remember { mutableIntStateOf(80) }
    var targetRows by remember { mutableIntStateOf(28) }
    var followOutput by remember { mutableStateOf(true) }

    val inputEnabled = agentState.ptyReady && !agentState.ptyExited
    val canRestart = agentState.hasSelectableAgent && agentState.selectedCwd.isNotBlank()

    LaunchedEffect(inputEnabled) {
        if (!inputEnabled) ctrlLatched = false
    }

    LaunchedEffect(targetCols, targetRows) {
        delay(PTY_RESIZE_DEBOUNCE_MS)
        onResize(targetCols, targetRows)
    }

    LaunchedEffect(outputScroll.value, outputScroll.isScrollInProgress) {
        if (outputScroll.isScrollInProgress) {
            followOutput = outputScroll.maxValue == 0 || (outputScroll.maxValue - outputScroll.value) <= 80
        }
    }

    val outputText = remember(agentState.ptyLines) { agentState.ptyLines.joinToString("\n") }
    LaunchedEffect(outputText, outputScroll.maxValue) {
        if (followOutput && !outputScroll.isScrollInProgress) {
            outputScroll.scrollTo(outputScroll.maxValue)
        }
    }

    fun submitLine() {
        if (!inputEnabled) return
        if (command.isEmpty()) {
            onSendBytes(TerminalKeys.ENTER)
        } else if (onSendText(TerminalKeys.formatCommandInput(command))) {
            command = ""
            followOutput = true
        }
    }

    Column(modifier = modifier.fillMaxWidth()) {
        val modelChipLabel = formatSelectedAgentModelChipLabel(agentState.selectedAgent, agentState.selectedModel)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(n4.stageSurface)
                .padding(horizontal = N4TokensGen.SpaceS3, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (agentState.supportsStream) {
                val backShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                Row(
                    modifier = Modifier
                        .clip(backShape)
                        .background(n4.stageAccent.copy(alpha = 0.16f), backShape)
                        .border(1.dp, n4.stageAccent.copy(alpha = 0.6f), backShape)
                        .clickable(role = Role.Button, onClick = onBackToChat)
                        .padding(horizontal = 10.dp, vertical = 5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Icon(Icons.AutoMirrored.Outlined.ArrowBack, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(14.dp))
                    Text(
                        text = stringResource(R.string.agent_pty_back_to_chat),
                        color = n4.stageAccent,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
            if (agentState.selectedAgent != null) {
                N4TerminalKeyChip(
                    label = modelChipLabel,
                    accent = agentState.selectedModel.isNotBlank() || agentState.selectedEffort.isNotBlank(),
                    onClick = onOpenModelSheet,
                )
            }
            if (agentState.ptyTitle.isNotBlank()) {
                Text(
                    text = agentState.ptyTitle,
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    fontFamily = FontFamily.Monospace,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }
        }
        HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
        if (agentState.ptyModelOrEffortChanged) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(n4.stageAccent.copy(alpha = 0.14f))
                    .padding(horizontal = N4TokensGen.SpaceS3, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = stringResource(R.string.agent_pty_restart_to_apply_model),
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextXs,
                    modifier = Modifier.weight(1f),
                )
                N4TerminalKeyChip(
                    label = stringResource(R.string.agent_pty_restart),
                    accent = true,
                    onClick = {
                        followOutput = true
                        onRestart()
                    },
                )
            }
            HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
        }

        if (agentState.ptyExited) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(n4.stageSurface)
                    .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = stringResource(R.string.agent_pty_exited_code, agentState.ptyExitCode ?: 0),
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    modifier = Modifier.weight(1f).padding(end = 8.dp),
                )
                N4TerminalKeyChip(
                    label = stringResource(R.string.agent_pty_restart),
                    accent = true,
                    enabled = canRestart,
                    onClick = {
                        followOutput = true
                        onRestart()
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
            when {
                agentState.selectedCwd.isBlank() && outputText.isBlank() -> {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(vertical = N4TokensGen.SpaceS5),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.FolderOpen,
                            contentDescription = null,
                            tint = n4.warning,
                            modifier = Modifier.size(28.dp),
                        )
                        Text(
                            text = stringResource(R.string.agent_pty_workspace_required_hint),
                            color = n4.stageMuted,
                            fontSize = N4TokensGen.TextSm,
                            textAlign = TextAlign.Center,
                            modifier = Modifier.widthIn(max = 320.dp),
                        )
                        N4TerminalKeyChip(
                            label = stringResource(R.string.agent_select_workspace),
                            accent = true,
                            onClick = onOpenWorkspacePicker,
                        )
                    }
                }
                !agentState.ptyReady && outputText.isBlank() -> {
                    if (agentState.ptyOpening) {
                        val defaultLabel = stringResource(R.string.agent_default_label)
                        val label = agentState.selectedAgent?.name?.ifBlank { agentState.selectedAgentId }
                            ?: agentState.selectedAgentId.ifBlank { defaultLabel }
                        Text(
                            text = stringResource(R.string.agent_pty_starting, label),
                            color = n4.stageMuted,
                            fontFamily = FontFamily.Monospace,
                            fontSize = N4TokensGen.TextSm,
                        )
                    } else {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = N4TokensGen.SpaceS4),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                        ) {
                            Text(
                                text = stringResource(
                                    if (!agentState.hasSelectableAgent) {
                                        R.string.agent_error_agent_unavailable
                                    } else {
                                        R.string.agent_pty_not_started
                                    },
                                ),
                                color = n4.stageMuted,
                                fontSize = N4TokensGen.TextSm,
                                textAlign = TextAlign.Center,
                            )
                            if (canRestart) {
                                N4TerminalKeyChip(
                                    label = stringResource(R.string.agent_pty_restart),
                                    accent = true,
                                    onClick = {
                                        followOutput = true
                                        onRestart()
                                    },
                                )
                            }
                        }
                    }
                }
                else -> {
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
        }

        HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
        N4TerminalSoftKeyStrip(
            inputEnabled = inputEnabled,
            ctrlLatched = ctrlLatched,
            onToggleCtrl = { ctrlLatched = !ctrlLatched },
            onSendBytes = { bytes -> onSendBytes(bytes) },
            onPaste = {
                val text = clipboard.getText()?.text
                if (!text.isNullOrEmpty()) onSendText(TerminalKeys.formatPasteInput(text))
            },
            onClear = onClear,
            appCursorKeys = agentState.ptyAppCursorKeys,
            showRestart = true,
            restartAccent = agentState.ptyExited,
            restartEnabled = canRestart,
            onRestart = {
                followOutput = true
                onRestart()
            },
        )
        val ptySlashMatches = remember(command, agentState.selectedAgent) {
            AgentSlashCommand.matchingAll(command, agentState.selectedAgent?.slashCommands.orEmpty())
                .filter { it.isCli }
        }
        if (ptySlashMatches.isNotEmpty() && inputEnabled) {
            N4AgentSlashCommandMenu(
                commands = ptySlashMatches,
                onSelect = { item -> command = "${item.command} " },
            )
        }
        N4TerminalCommandInputBar(
            command = command,
            enabled = inputEnabled,
            placeholder = stringResource(R.string.agent_pty_input_placeholder),
            ctrlLatched = ctrlLatched,
            onCommandChange = { command = it },
            onSendCtrlBytes = { bytes -> onSendBytes(bytes) },
            onClearCtrl = { ctrlLatched = false },
            onSubmit = ::submitLine,
            applyImeInsets = true,
        )
    }
}
