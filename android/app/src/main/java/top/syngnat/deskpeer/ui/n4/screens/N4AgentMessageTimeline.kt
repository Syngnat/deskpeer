package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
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
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem
import top.syngnat.deskpeer.core.session.AgentChatMessage
import top.syngnat.deskpeer.core.session.AgentTimelineItem
import top.syngnat.deskpeer.core.session.AgentToolCard
import top.syngnat.deskpeer.core.session.AgentToolStatus
import top.syngnat.deskpeer.core.session.buildAgentMessageTimeline
import top.syngnat.deskpeer.core.session.summarizeAgentToolActivity
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentMessageTimelineView(
    message: AgentChatMessage,
    onCopyText: (String) -> Unit,
    onApprovalDecision: (String, String, String?) -> Unit,
    onQuestionAnswer: (String, List<AgentQuestionAnswerItem>, Boolean) -> Unit,
) {
    val timeline = remember(
        message.blocks,
        message.thinking,
        message.tools,
        message.text,
        message.approvals,
        message.pendingApproval,
        message.questions,
        message.pendingQuestion,
    ) {
        buildAgentMessageTimeline(message)
    }
    val lastThinkingIdx = remember(timeline) {
        timeline.indexOfLast { it.kind == AgentTimelineItem.KIND_THINKING }
    }

    timeline.forEachIndexed { idx, item ->
        when (item.kind) {
            AgentTimelineItem.KIND_THINKING -> {
                N4AgentThinkingSection(
                    messageId = item.id,
                    thinking = item.text,
                    streaming = message.streaming && idx == lastThinkingIdx,
                    activePhase = message.activePhase,
                )
            }
            AgentTimelineItem.KIND_TEXT -> {
                if (item.text.isNotBlank()) {
                    N4AgentMarkdownView(
                        markdown = item.text,
                        onCopyText = onCopyText,
                    )
                }
            }
            AgentTimelineItem.KIND_TOOL_GROUP -> {
                if (item.tools.size == 1) {
                    N4AgentToolCallCard(
                        tool = item.tools[0],
                        onCopyText = onCopyText,
                    )
                } else if (item.tools.size >= 2) {
                    N4AgentCollapsibleToolStepGroup(
                        groupKey = item.id,
                        tools = item.tools,
                        streaming = message.streaming,
                        onCopyText = onCopyText,
                    )
                }
            }
            AgentTimelineItem.KIND_APPROVAL -> {
                item.approval?.let { approval ->
                    N4AgentApprovalCard(
                        approval = approval,
                        onDecision = { decision, optionId ->
                            onApprovalDecision(approval.id, decision, optionId)
                        },
                    )
                }
            }
            AgentTimelineItem.KIND_QUESTION -> {
                item.question?.let { question ->
                    N4AgentQuestionCard(
                        question = question,
                        onSubmit = { answers -> onQuestionAnswer(question.id, answers, false) },
                        onCancel = { onQuestionAnswer(question.id, emptyList(), true) },
                    )
                }
            }
        }
    }
}

@Composable
internal fun N4AgentCollapsibleToolStepGroup(
    groupKey: String,
    tools: List<AgentToolCard>,
    streaming: Boolean,
    onCopyText: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val summary = remember(tools, streaming) { summarizeAgentToolActivity(tools, streaming) }
    var expanded by remember(groupKey) { mutableStateOf(false) }
    val pinnedTools = remember(tools) {
        tools.filter { it.status == AgentToolStatus.RUNNING || it.status == AgentToolStatus.ERROR }
    }
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val summaryText = formatAgentToolActivitySummary(summary)
    val indicatorColor = when {
        summary.failedCount > 0 -> n4.stageDanger
        summary.isActive -> n4.stageAccent
        else -> n4.stageMuted
    }

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clip(shape)
                .background(n4.stageRaised, shape)
                .border(1.dp, n4.stageBorder, shape)
                .clickable(role = Role.Button) { expanded = !expanded }
                .padding(horizontal = N4TokensGen.SpaceS2, vertical = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (summary.isActive) {
                CircularProgressIndicator(
                    modifier = Modifier.size(12.dp),
                    strokeWidth = 1.6.dp,
                    color = n4.stageAccent,
                )
            } else {
                Icon(
                    imageVector = Icons.Outlined.Build,
                    contentDescription = null,
                    tint = indicatorColor,
                    modifier = Modifier.size(14.dp),
                )
            }
            Text(
                text = summaryText,
                color = if (summary.isActive || summary.failedCount > 0) n4.stageText else n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Icon(
                imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                contentDescription = null,
                tint = n4.stageMuted,
                modifier = Modifier.size(16.dp),
            )
        }

        if (!expanded && pinnedTools.isNotEmpty()) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                pinnedTools.forEach { tool ->
                    N4AgentToolCallCard(tool = tool, onCopyText = onCopyText)
                }
            }
        }

        AnimatedVisibility(visible = expanded) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                tools.forEach { tool ->
                    N4AgentToolCallCard(tool = tool, onCopyText = onCopyText)
                }
            }
        }
    }
}
