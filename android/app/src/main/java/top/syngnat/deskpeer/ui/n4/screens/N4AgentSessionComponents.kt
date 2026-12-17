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
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Psychology
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentArtifact
import top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem
import top.syngnat.deskpeer.core.session.AgentArtifactDownload
import top.syngnat.deskpeer.core.session.AgentChatMessage
import top.syngnat.deskpeer.core.session.AgentMessageRole
import top.syngnat.deskpeer.core.session.extractWorkspaceFileRefs
import top.syngnat.deskpeer.core.session.groupAgentTools
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentMessageItem(
    message: AgentChatMessage,
    agentLabel: String,
    canRetry: Boolean,
    rollingBackCheckpointId: String?,
    downloadedArtifacts: Map<String, AgentArtifactDownload>,
    onCopyText: (String) -> Unit,
    onRetry: () -> Unit,
    onApprovalDecision: (String, String, String?) -> Unit,
    onQuestionAnswer: (String, List<AgentQuestionAnswerItem>, Boolean) -> Unit,
    onUndoCheckpoint: (String) -> Unit,
    onOpenDiff: () -> Unit,
    onOpenFile: (String, Int) -> Unit,
    onDownloadArtifact: (AgentArtifact) -> Unit,
    onSaveArtifact: (AgentArtifact, ByteArray) -> Unit,
    onEscalate: (String, String) -> Unit,
) {
    if (message.role == AgentMessageRole.USER) {
        N4AgentUserBubble(message)
    } else {
        N4AgentAssistantCard(
            message = message,
            agentLabel = agentLabel,
            canRetry = canRetry,
            rollingBackCheckpointId = rollingBackCheckpointId,
            downloadedArtifacts = downloadedArtifacts,
            onCopyText = onCopyText,
            onRetry = onRetry,
            onApprovalDecision = onApprovalDecision,
            onQuestionAnswer = onQuestionAnswer,
            onUndoCheckpoint = onUndoCheckpoint,
            onOpenDiff = onOpenDiff,
            onOpenFile = onOpenFile,
            onDownloadArtifact = onDownloadArtifact,
            onSaveArtifact = onSaveArtifact,
            onEscalate = onEscalate,
        )
    }
}

@Composable
private fun N4AgentUserBubble(message: AgentChatMessage) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(
        topStart = N4TokensGen.RadiusLg,
        topEnd = N4TokensGen.RadiusXs,
        bottomStart = N4TokensGen.RadiusLg,
        bottomEnd = N4TokensGen.RadiusLg,
    )
    Box(modifier = Modifier.fillMaxWidth(), contentAlignment = Alignment.CenterEnd) {
        Column(
            modifier = Modifier
                .widthIn(max = 320.dp)
                .clip(shape)
                .background(n4.stageAccent.copy(alpha = 0.16f), shape)
                .border(1.dp, n4.stageAccent.copy(alpha = 0.45f), shape)
                .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                text = stringResource(R.string.agent_role_user),
                color = n4.stageAccent,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
            )
            if (message.attachments.isNotEmpty()) {
                N4AgentMessageAttachments(message.attachments)
            }
            if (message.text.isNotBlank()) {
                SelectionContainer {
                    Text(
                        text = message.text,
                        color = n4.stageText,
                        fontSize = N4TokensGen.TextBase,
                        lineHeight = 20.sp,
                    )
                }
            }
        }
    }
}

@Composable
private fun N4AgentAssistantCard(
    message: AgentChatMessage,
    agentLabel: String,
    canRetry: Boolean,
    rollingBackCheckpointId: String?,
    downloadedArtifacts: Map<String, AgentArtifactDownload>,
    onCopyText: (String) -> Unit,
    onRetry: () -> Unit,
    onApprovalDecision: (String, String, String?) -> Unit,
    onQuestionAnswer: (String, List<AgentQuestionAnswerItem>, Boolean) -> Unit,
    onUndoCheckpoint: (String) -> Unit,
    onOpenDiff: () -> Unit,
    onOpenFile: (String, Int) -> Unit,
    onDownloadArtifact: (AgentArtifact) -> Unit,
    onSaveArtifact: (AgentArtifact, ByteArray) -> Unit,
    onEscalate: (String, String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusLg)
    val toolGroups = remember(message.tools) { groupAgentTools(message.tools) }
    val fileRefs = remember(message.text, message.tools) {
        extractWorkspaceFileRefs(message.text + "\n" + message.tools.joinToString("\n") { it.summary })
    }
    val resolvedAgentLabel = message.agentName.ifBlank { message.agentId.ifBlank { agentLabel } }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageSurface, shape)
            .border(1.dp, n4.stageBorder, shape)
            .padding(N4TokensGen.SpaceS3),
        verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.weight(1f),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Box(Modifier.size(7.dp).clip(CircleShape).background(if (message.streaming) n4.stageAccent else n4.stageMuted))
                Text(
                    text = resolvedAgentLabel,
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (message.model.isNotBlank()) {
                    Text(
                        text = message.model,
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        fontFamily = FontFamily.Monospace,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                }
            }
            if (message.streaming) {
                Row(
                    modifier = Modifier.widthIn(max = 156.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    CircularProgressIndicator(modifier = Modifier.size(12.dp), strokeWidth = 1.6.dp, color = n4.stageAccent)
                    Text(
                        text = message.statusText.ifBlank { stringResource(R.string.agent_streaming_label) },
                        color = n4.stageAccent,
                        fontSize = N4TokensGen.TextXs,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            } else if (message.text.isNotBlank()) {
                N4AgentCopyButton(onClick = { onCopyText(message.text) })
            }
        }

        if (message.thinking.isNotBlank()) {
            N4AgentThinkingSection(thinking = message.thinking)
        }

        if (toolGroups.isNotEmpty()) {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                toolGroups.forEach { group ->
                    N4AgentToolGroupCard(group = group, onCopyText = onCopyText)
                }
            }
        }

        message.pendingApproval?.let { approval ->
            N4AgentApprovalCard(
                approval = approval,
                onDecision = { decision, optionId -> onApprovalDecision(approval.id, decision, optionId) },
            )
        }

        message.pendingQuestion?.let { question ->
            N4AgentQuestionCard(
                question = question,
                onSubmit = { answers -> onQuestionAnswer(question.id, answers, false) },
                onCancel = { onQuestionAnswer(question.id, emptyList(), true) },
            )
        }

        if (message.text.isNotBlank()) {
            N4AgentMarkdownView(
                markdown = message.text,
                onCopyText = onCopyText,
            )
        }

        if (fileRefs.isNotEmpty()) {
            N4AgentFileRefStrip(refs = fileRefs, onOpenFile = onOpenFile)
        }

        if (message.artifacts.isNotEmpty()) {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                message.artifacts.forEach { artifact ->
                    N4AgentArtifactCard(
                        artifact = artifact,
                        downloaded = downloadedArtifacts[artifact.id],
                        onDownload = { onDownloadArtifact(artifact) },
                        onSaveToDownloads = onSaveArtifact,
                    )
                }
            }
        }

        if (!message.streaming) {
            N4AgentCheckpointRow(
                checkpointId = message.checkpointId,
                changedFiles = message.changedFiles,
                additions = message.additions,
                deletions = message.deletions,
                rollingBack = rollingBackCheckpointId == message.checkpointId && message.checkpointId.isNotBlank(),
                onUndoTurn = { onUndoCheckpoint(message.checkpointId) },
                onOpenDiff = onOpenDiff,
            )
            message.escalateHint?.let { hint ->
                N4AgentEscalateHintChip(hint = hint, onEscalate = onEscalate)
            }
        }

        message.error?.takeIf { it.isNotBlank() }?.let { err ->
            N4AgentErrorCard(
                errorText = err,
                canRetry = canRetry && !message.streaming,
                onRetry = onRetry,
                onCopy = { onCopyText(err) },
            )
        }

        val hasMeta = !message.streaming && (message.durationMs > 0L || message.inputTokens > 0 || message.outputTokens > 0)
        if (hasMeta) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (message.durationMs > 0L) {
                    val durationText = if (message.durationMs >= 1000L) {
                        stringResource(R.string.agent_meta_duration_s, message.durationMs / 1000.0)
                    } else {
                        stringResource(R.string.agent_meta_duration_ms, message.durationMs)
                    }
                    Text(durationText, color = n4.stageMuted, fontSize = N4TokensGen.TextXs, fontFamily = FontFamily.Monospace)
                }
                if (message.inputTokens > 0 || message.outputTokens > 0) {
                    Text(
                        text = stringResource(R.string.agent_meta_tokens, message.inputTokens, message.outputTokens),
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        fontFamily = FontFamily.Monospace,
                    )
                }
            }
        }
    }
}

@Composable
private fun N4AgentThinkingSection(thinking: String) {
    val n4 = LocalN4Palette.current
    var expanded by remember { mutableStateOf(false) }
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .clickable { expanded = !expanded }
            .padding(horizontal = N4TokensGen.SpaceS2, vertical = 6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Icon(Icons.Outlined.Psychology, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(15.dp))
                Text(stringResource(R.string.agent_thinking_label), color = n4.stageMuted, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.Medium)
            }
            Icon(
                imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                contentDescription = null,
                tint = n4.stageMuted,
                modifier = Modifier.size(16.dp),
            )
        }
        AnimatedVisibility(visible = expanded) {
            SelectionContainer {
                Text(
                    text = thinking.trim(),
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    lineHeight = 17.sp,
                    modifier = Modifier.padding(top = 6.dp),
                )
            }
        }
    }
}
