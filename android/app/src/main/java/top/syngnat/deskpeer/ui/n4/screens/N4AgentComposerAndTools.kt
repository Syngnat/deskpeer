package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.animation.AnimatedVisibility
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
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.ScreenshotMonitor
import androidx.compose.material.icons.outlined.Stop
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentFileMatch
import top.syngnat.deskpeer.core.session.AgentArtifactDownload
import top.syngnat.deskpeer.core.session.AgentAttachmentItem
import top.syngnat.deskpeer.core.session.AgentSlashCommand
import top.syngnat.deskpeer.core.session.AgentToolCard
import top.syngnat.deskpeer.core.session.AgentToolStatus
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
internal fun N4AgentToolCallCard(
    tool: AgentToolCard,
    onCopyText: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    var expanded by remember(tool.id) { mutableStateOf(false) }
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val badgeFg = when (tool.status) {
        AgentToolStatus.RUNNING -> n4.warning
        AgentToolStatus.DONE -> n4.stageAccent
        AgentToolStatus.ERROR -> n4.stageDanger
    }
    val badgeLabel = stringResource(
        when (tool.status) {
            AgentToolStatus.RUNNING -> R.string.agent_tool_running
            AgentToolStatus.DONE -> R.string.agent_tool_done
            AgentToolStatus.ERROR -> R.string.agent_tool_error
        },
    )

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .clickable { expanded = !expanded }
            .padding(horizontal = N4TokensGen.SpaceS2, vertical = 7.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            val displayToolName = tool.name.ifBlank { stringResource(R.string.agent_tool_fallback) }
            Icon(Icons.Outlined.Build, contentDescription = null, tint = badgeFg, modifier = Modifier.size(14.dp))
            Row(
                modifier = Modifier.weight(1f),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = displayToolName,
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextXs,
                    fontFamily = FontFamily.Monospace,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = if (tool.summary.isNotBlank()) Modifier.widthIn(max = 140.dp) else Modifier,
                )
                if (tool.summary.isNotBlank()) {
                    Text(
                        text = tool.summary,
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                }
            }
            DesignStatusPill(
                text = badgeLabel,
                foregroundColor = badgeFg,
                backgroundColor = badgeFg.copy(alpha = 0.16f),
                dot = false,
            )
            Icon(
                imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                contentDescription = null,
                tint = n4.stageMuted,
                modifier = Modifier.size(16.dp),
            )
        }
        AnimatedVisibility(visible = expanded) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp), modifier = Modifier.padding(top = 4.dp)) {
                if (tool.summary.isNotBlank()) {
                    Text(tool.summary, color = n4.stageMuted, fontSize = N4TokensGen.TextXs, fontFamily = FontFamily.Monospace)
                }
                val outputText = tool.output.trim()
                if (outputText.isEmpty()) {
                    Text(stringResource(R.string.agent_tool_output_empty), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)
                } else {
                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                        N4AgentCopyButton(onClick = { onCopyText(outputText) })
                    }
                    SelectionContainer {
                        Text(
                            text = outputText,
                            color = n4.stageText,
                            fontSize = N4TokensGen.TextXs,
                            fontFamily = FontFamily.Monospace,
                            lineHeight = 16.sp,
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
                                .background(n4.stageBg)
                                .horizontalScroll(rememberScrollState())
                                .padding(8.dp),
                        )
                    }
                }
            }
        }
    }
}

@Composable
internal fun N4AgentComposerBar(
    prompt: String,
    onPromptChange: (String) -> Unit,
    agentName: String,
    availableModes: List<String>,
    selectedMode: String,
    pendingAttachments: List<AgentAttachmentItem>,
    fileSearchResults: List<AgentFileMatch>,
    fileSearchLoading: Boolean,
    supportsSnapshot: Boolean,
    snapshotLoading: Boolean,
    pendingSnapshot: AgentArtifactDownload?,
    onPickPhotos: () -> Unit,
    onPickFiles: () -> Unit,
    onAnnotateAttachment: (AgentAttachmentItem) -> Unit,
    onRemoveAttachment: (String) -> Unit,
    onSearchFiles: (String) -> Unit,
    onSlashCommand: (AgentSlashCommand) -> Unit,
    onPeekHostSnapshot: () -> Unit,
    onAttachHostSnapshot: () -> Unit,
    onDismissHostSnapshot: () -> Unit,
    onVoiceUnavailable: () -> Unit,
    onCycleMode: () -> Unit,
    isRunning: Boolean,
    canSend: Boolean,
    hasReadyAttachments: Boolean,
    canAttach: Boolean,
    onSend: () -> Unit,
    onStop: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val inputShape = RoundedCornerShape(N4TokensGen.RadiusMd)
    val sendDesc = stringResource(if (isRunning) R.string.agent_stop else R.string.agent_send)
    val placeholder = if (agentName.isNotBlank()) {
        stringResource(R.string.agent_composer_placeholder, agentName)
    } else {
        stringResource(R.string.agent_composer_placeholder_generic)
    }
    val slashMatches = remember(prompt) {
        if (!prompt.contains('\n')) AgentSlashCommand.matching(prompt) else emptyList()
    }
    val atQuery = remember(prompt) { extractActiveAtQuery(prompt) }
    LaunchedEffect(atQuery) {
        if (atQuery != null) {
            onSearchFiles(atQuery)
        }
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.stageSurface)
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal))
            .windowInsetsPadding(WindowInsets.ime.union(WindowInsets.navigationBars).only(WindowInsetsSides.Bottom))
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (slashMatches.isNotEmpty()) {
            N4AgentSlashCommandMenu(commands = slashMatches, onSelect = onSlashCommand)
        } else if (atQuery != null) {
            N4AgentAtFileMenu(
                files = fileSearchResults,
                loading = fileSearchLoading,
                onSelectFile = { match -> onPromptChange(applyAtFileSelection(prompt, match.path)) },
            )
        }
        N4AgentHostSnapshotCard(
            snapshot = pendingSnapshot,
            loading = snapshotLoading,
            onAttach = onAttachHostSnapshot,
            onDismiss = onDismissHostSnapshot,
        )
        if (availableModes.size > 1 && selectedMode.isNotBlank()) {
            val modeShape = RoundedCornerShape(N4TokensGen.RadiusPill)
            Text(
                text = stringResource(R.string.agent_cli_mode_label, formatAgentModeLabel(selectedMode)),
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                modifier = Modifier
                    .clip(modeShape)
                    .background(n4.stageRaised, modeShape)
                    .border(1.dp, n4.stageBorder, modeShape)
                    .clickable(onClick = onCycleMode)
                    .padding(horizontal = 10.dp, vertical = 4.dp),
            )
        }
        N4AgentPendingAttachmentStrip(
            attachments = pendingAttachments,
            onAnnotate = onAnnotateAttachment,
            onRemove = onRemoveAttachment,
        )
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Bottom,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            N4AgentAttachButton(
                enabled = canAttach,
                onPickPhotos = onPickPhotos,
                onPickFiles = onPickFiles,
            )
            if (supportsSnapshot) {
                val snapDesc = stringResource(R.string.agent_snapshot_button)
                Box(
                    modifier = Modifier
                        .size(44.dp)
                        .clip(inputShape)
                        .background(n4.stageRaised, inputShape)
                        .border(1.dp, n4.stageBorder, inputShape)
                        .clickable(enabled = !snapshotLoading, role = Role.Button, onClick = onPeekHostSnapshot)
                        .semantics { contentDescription = snapDesc },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(Icons.Outlined.ScreenshotMonitor, contentDescription = null, tint = n4.stageText, modifier = Modifier.size(19.dp))
                }
            }
            N4AgentVoiceInputButton(
                enabled = !isRunning,
                onTranscribed = { spoken ->
                    val sep = if (prompt.isNotBlank() && !prompt.endsWith(' ')) " " else ""
                    onPromptChange(prompt + sep + spoken)
                },
                onUnavailable = onVoiceUnavailable,
            )
            Box(
                modifier = Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = 44.dp)
                    .clip(inputShape)
                    .background(n4.stageRaised, inputShape)
                    .border(1.dp, n4.stageBorder, inputShape)
                    .padding(horizontal = N4TokensGen.SpaceS3, vertical = 10.dp),
                contentAlignment = Alignment.CenterStart,
            ) {
                if (prompt.isEmpty()) {
                    Text(placeholder, color = n4.stageMuted, fontSize = N4TokensGen.TextBase, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                BasicTextField(
                    value = prompt,
                    onValueChange = onPromptChange,
                    maxLines = 5,
                    textStyle = TextStyle(color = n4.stageText, fontSize = N4TokensGen.TextBase, lineHeight = 20.sp),
                    cursorBrush = SolidColor(n4.stageAccent),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            val actionColor = if (isRunning) n4.stageDanger else n4.stageAccent
            val actionEnabled = isRunning || (canSend && (prompt.isNotBlank() || hasReadyAttachments))
            Box(
                modifier = Modifier
                    .size(44.dp)
                    .clip(inputShape)
                    .background(actionColor.copy(alpha = if (actionEnabled) 0.2f else 0.08f), inputShape)
                    .border(1.dp, if (actionEnabled) actionColor else n4.stageBorder, inputShape)
                    .clickable(enabled = actionEnabled, role = Role.Button) {
                        if (isRunning) onStop() else onSend()
                    }
                    .semantics { contentDescription = sendDesc },
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = if (isRunning) Icons.Outlined.Stop else Icons.AutoMirrored.Outlined.Send,
                    contentDescription = null,
                    tint = if (actionEnabled) actionColor else n4.stageMuted,
                    modifier = Modifier.size(19.dp),
                )
            }
        }
    }
}
