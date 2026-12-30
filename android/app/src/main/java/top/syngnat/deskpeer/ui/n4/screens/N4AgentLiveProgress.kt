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
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Psychology
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentChatMessage
import top.syngnat.deskpeer.core.session.AgentToolStatus
import top.syngnat.deskpeer.core.session.formatAgentElapsed
import top.syngnat.deskpeer.core.session.formatAgentToolDisplay
import top.syngnat.deskpeer.core.session.liveTailPreview
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentThinkingSection(
    messageId: String,
    thinking: String,
    streaming: Boolean,
    activePhase: String,
) {
    val n4 = LocalN4Palette.current
    var expanded by remember(messageId) { mutableStateOf(false) }
    var userToggled by remember(messageId) { mutableStateOf(false) }
    LaunchedEffect(streaming) {
        if (!streaming && !userToggled) {
            expanded = false
        }
    }
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val activelyThinking = streaming && (activePhase == "thinking" || activePhase.isBlank())
    val preview = remember(thinking, streaming, expanded, userToggled) {
        if (streaming && !expanded && !userToggled) {
            liveTailPreview(thinking, maxLines = 4, maxChars = 320)
        } else {
            ""
        }
    }
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .clickable {
                userToggled = true
                expanded = !expanded
            }
            .padding(horizontal = N4TokensGen.SpaceS2, vertical = 6.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                if (activelyThinking) {
                    CircularProgressIndicator(modifier = Modifier.size(12.dp), strokeWidth = 1.6.dp, color = n4.stageAccent)
                } else {
                    Icon(Icons.Outlined.Psychology, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(15.dp))
                }
                Text(
                    text = stringResource(if (activelyThinking) R.string.agent_phase_thinking else R.string.agent_thinking_label),
                    color = if (activelyThinking) n4.stageAccent else n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.Medium,
                )
            }
            Icon(
                imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                contentDescription = null,
                tint = n4.stageMuted,
                modifier = Modifier.size(16.dp),
            )
        }
        if (preview.isNotBlank()) {
            Text(
                text = preview,
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                lineHeight = 16.sp,
                maxLines = 4,
                overflow = TextOverflow.Ellipsis,
            )
        }
        AnimatedVisibility(visible = expanded) {
            SelectionContainer {
                Text(
                    text = thinking.trim(),
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    lineHeight = 17.sp,
                    modifier = Modifier.padding(top = 2.dp),
                )
            }
        }
    }
}

@Composable
internal fun N4AgentLiveToolOutputPreview(output: String) {
    val preview = remember(output) { liveTailPreview(output, maxLines = 6, maxChars = 480) }
    if (preview.isBlank()) return
    val n4 = LocalN4Palette.current
    Text(
        text = preview,
        color = n4.stageMuted,
        fontSize = N4TokensGen.TextXs,
        fontFamily = FontFamily.Monospace,
        lineHeight = 15.sp,
        maxLines = 6,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
            .background(n4.stageBg)
            .padding(horizontal = 8.dp, vertical = 6.dp),
    )
}

@Composable
internal fun N4AgentLiveActivityFooter(message: AgentChatMessage) {
    if (!message.streaming) return
    val n4 = LocalN4Palette.current
    val baseStartMs = remember(message.id, message.startedAtMs) {
        if (message.startedAtMs > 0L) message.startedAtMs else System.currentTimeMillis()
    }
    var elapsedMs by remember(message.id, baseStartMs) {
        mutableLongStateOf((System.currentTimeMillis() - baseStartMs).coerceAtLeast(0L))
    }
    LaunchedEffect(message.id, message.streaming, baseStartMs) {
        while (message.streaming) {
            elapsedMs = (System.currentTimeMillis() - baseStartMs).coerceAtLeast(0L)
            delay(1000L)
        }
    }

    val toolFallback = stringResource(R.string.agent_tool_fallback)
    val runningTool = message.tools.lastOrNull { it.status == AgentToolStatus.RUNNING }
    val activityText = when {
        message.pendingApproval != null -> {
            val base = stringResource(R.string.agent_phase_waiting_approval)
            val title = message.pendingApproval.title.trim()
            if (title.isNotEmpty()) "$base · $title" else base
        }
        message.pendingQuestion != null -> stringResource(R.string.agent_phase_waiting_answer)
        runningTool != null -> {
            val (name, summary) = formatAgentToolDisplay(runningTool, toolFallback)
            stringResource(R.string.agent_phase_running_cmd, summary.ifBlank { name })
        }
        message.activePhase == "thinking" -> stringResource(R.string.agent_phase_thinking)
        message.activePhase == "text" && message.text.isNotBlank() -> stringResource(R.string.agent_phase_writing)
        message.statusText.isNotBlank() -> message.statusText
        message.thinking.isNotBlank() && message.text.isBlank() -> stringResource(R.string.agent_phase_thinking)
        message.text.isNotBlank() -> stringResource(R.string.agent_phase_writing)
        else -> stringResource(R.string.agent_phase_starting)
    }
    val elapsedLabel = formatAgentElapsed(elapsedMs)
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .padding(horizontal = N4TokensGen.SpaceS2, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        CircularProgressIndicator(
            modifier = Modifier.size(12.dp),
            strokeWidth = 1.6.dp,
            color = if (runningTool != null) n4.warning else n4.stageAccent,
        )
        Text(
            text = activityText,
            color = n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.Medium,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (elapsedLabel.isNotEmpty()) {
            Text(
                text = elapsedLabel,
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
            )
        }
    }
}

@Composable
internal fun N4AgentTerminalStatusBadge(message: AgentChatMessage) {
    if (message.streaming) return
    val n4 = LocalN4Palette.current
    val (resId, color) = when {
        message.cancelled -> R.string.agent_status_stopped to n4.stageMuted
        !message.error.isNullOrBlank() -> R.string.agent_status_failed to n4.stageDanger
        else -> R.string.agent_status_completed to n4.stageAccent
    }
    Text(
        text = stringResource(resId),
        color = color,
        fontSize = N4TokensGen.TextXs,
        fontWeight = FontWeight.SemiBold,
    )
}
