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
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlinx.coroutines.delay
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentChatMessage
import top.syngnat.deskpeer.core.session.AgentStatusTemplates
import top.syngnat.deskpeer.core.session.AgentToolStatus
import top.syngnat.deskpeer.core.session.formatAgentElapsedClock
import top.syngnat.deskpeer.core.session.formatAgentToolDisplay
import top.syngnat.deskpeer.core.session.liveTailPreview
import top.syngnat.deskpeer.core.session.localizeAgentGitNotice
import top.syngnat.deskpeer.core.session.localizeAgentStatus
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

internal const val MAX_INLINE_TOOL_PREVIEW_CHARS = 280
internal const val MAX_INLINE_TOOL_PREVIEW_LINES = 4

@Composable
internal fun N4AgentLiveToolOutputPreview(output: String) {
    val preview = remember(output) {
        liveTailPreview(
            output,
            maxLines = MAX_INLINE_TOOL_PREVIEW_LINES,
            maxChars = MAX_INLINE_TOOL_PREVIEW_CHARS,
        )
    }
    if (preview.isBlank()) return
    val n4 = LocalN4Palette.current
    Text(
        text = preview,
        color = n4.stageMuted,
        fontSize = N4TokensGen.TextXs,
        fontFamily = FontFamily.Monospace,
        lineHeight = 15.sp,
        maxLines = MAX_INLINE_TOOL_PREVIEW_LINES,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
            .background(n4.stageBg)
            .padding(horizontal = 8.dp, vertical = 6.dp),
    )
}

@Composable
internal fun localizeAgentStatusUi(raw: String): String {
    if (raw.isBlank()) return ""
    val startingFmt = stringResource(R.string.agent_status_starting_mcp)
    val readyFmt = stringResource(R.string.agent_status_mcp_ready)
    val retryFmt = stringResource(R.string.agent_status_retrying)
    val planFmt = stringResource(R.string.agent_status_plan_progress)
    val stepFmt = stringResource(R.string.agent_status_step_progress)
    val wtFmt = stringResource(R.string.agent_status_worktree_ready)
    val startingAgentFmt = stringResource(R.string.agent_status_starting_agent)
    val thinking = stringResource(R.string.agent_phase_thinking)
    val planning = stringResource(R.string.agent_status_planning)
    val running = stringResource(R.string.agent_streaming_label)
    val waitingApproval = stringResource(R.string.agent_phase_waiting_approval)
    val waitingAnswer = stringResource(R.string.agent_phase_waiting_answer)
    val preparingCheckpoint = stringResource(R.string.agent_status_preparing_checkpoint)
    val startingGeneric = stringResource(R.string.agent_status_starting_generic)
    val waitingModel = stringResource(R.string.agent_status_waiting_model)
    val reconnectingTask = stringResource(R.string.agent_status_reconnecting_task)
    return localizeAgentStatus(
        raw = raw,
        templates = AgentStatusTemplates(
            startingMcp = { String.format(startingFmt, it) },
            mcpReady = { String.format(readyFmt, it) },
            retrying = { String.format(retryFmt, it) },
            planProgress = { String.format(planFmt, it) },
            stepProgress = { frac, step -> String.format(stepFmt, frac, step) },
            worktreeReady = { String.format(wtFmt, it) },
            thinking = thinking,
            planning = planning,
            running = running,
            waitingApproval = waitingApproval,
            waitingAnswer = waitingAnswer,
            preparingCheckpoint = preparingCheckpoint,
            startingAgent = { String.format(startingAgentFmt, it) },
            startingGeneric = startingGeneric,
            waitingModelResponse = waitingModel,
            reconnectingTask = reconnectingTask,
        ),
    )
}

@Composable
internal fun localizeAgentGitNoticeUi(raw: String): String {
    if (raw.isBlank()) return ""
    val committedFmt = stringResource(R.string.agent_git_notice_committed)
    val switchedFmt = stringResource(R.string.agent_git_notice_switched_branch)
    return localizeAgentGitNotice(
        raw = raw,
        staged = stringResource(R.string.agent_git_notice_staged),
        unstaged = stringResource(R.string.agent_git_notice_unstaged),
        removedWorktree = stringResource(R.string.agent_git_notice_removed_worktree),
        committed = { String.format(committedFmt, it) },
        switchedBranch = { String.format(switchedFmt, it) },
    )
}

@Composable
internal fun N4AgentStreamingElapsedClock(
    messageId: String,
    streaming: Boolean,
    startedAtMs: Long,
) {
    if (!streaming) return
    val n4 = LocalN4Palette.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val baseStartMs = remember(messageId, startedAtMs) {
        if (startedAtMs > 0L) startedAtMs else System.currentTimeMillis()
    }
    var elapsedMs by remember(messageId, baseStartMs) {
        mutableLongStateOf((System.currentTimeMillis() - baseStartMs).coerceAtLeast(0L))
    }
    LaunchedEffect(lifecycleOwner, messageId, streaming, baseStartMs) {
        lifecycleOwner.lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (streaming) {
                elapsedMs = (System.currentTimeMillis() - baseStartMs).coerceAtLeast(0L)
                delay(1000L)
            }
        }
    }
    Text(
        text = formatAgentElapsedClock(elapsedMs),
        color = n4.stageMuted,
        fontSize = N4TokensGen.TextXs,
        fontFamily = FontFamily.Monospace,
        maxLines = 1,
    )
}

@Composable
internal fun N4AgentLiveActivityFooter(message: AgentChatMessage) {
    if (!message.streaming) return
    val n4 = LocalN4Palette.current
    val toolFallback = stringResource(R.string.agent_tool_fallback)
    val runningTool = message.tools.lastOrNull { it.status == AgentToolStatus.RUNNING }
    val pendingApproval = message.effectiveApprovals.lastOrNull { it.decision.isBlank() }
    val hasPendingQuestion = message.effectiveQuestions.any { it.status.isBlank() || it.status.equals("pending", ignoreCase = true) }
    val activityText = when {
        pendingApproval != null -> {
            val base = stringResource(R.string.agent_phase_waiting_approval)
            val title = pendingApproval.title.trim()
            if (title.isNotEmpty()) "$base · $title" else base
        }
        hasPendingQuestion -> stringResource(R.string.agent_phase_waiting_answer)
        runningTool != null -> {
            val (name, summary) = formatAgentToolDisplay(runningTool, toolFallback)
            stringResource(R.string.agent_phase_running_cmd, summary.ifBlank { name })
        }
        message.activePhase == "thinking" -> stringResource(R.string.agent_phase_thinking)
        message.activePhase == "text" && message.text.isNotBlank() -> stringResource(R.string.agent_phase_writing)
        message.statusText.isNotBlank() -> localizeAgentStatusUi(message.statusText)
        message.thinking.isNotBlank() && message.text.isBlank() -> stringResource(R.string.agent_phase_thinking)
        message.text.isNotBlank() -> stringResource(R.string.agent_phase_writing)
        else -> stringResource(R.string.agent_phase_starting)
    }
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
        N4AgentStreamingElapsedClock(
            messageId = message.id,
            streaming = message.streaming,
            startedAtMs = message.startedAtMs,
        )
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
