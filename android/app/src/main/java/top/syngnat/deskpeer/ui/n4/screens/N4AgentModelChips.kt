package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.CallSplit
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentDescriptor
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

internal fun modelEffortsFor(agent: AgentDescriptor?, modelId: String): Pair<List<String>, String> =
    agent?.effectiveEffortsFor(modelId) ?: (emptyList<String>() to "")

@Composable
internal fun N4AgentEffortPill(
    label: String,
    active: Boolean,
    shape: RoundedCornerShape,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    Box(
        modifier = Modifier
            .clip(shape)
            .background(if (active) n4.stageAccent else n4.stageRaised, shape)
            .border(1.dp, if (active) n4.stageAccent else n4.stageBorder, shape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 6.dp),
    ) {
        Text(
            text = label,
            color = if (active) n4.stageAccentText else n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
        )
    }
}

@Composable
internal fun formatAgentEffortLabel(effort: String): String = when (effort.trim().lowercase()) {
    "" -> stringResource(R.string.agent_effort_default)
    "none" -> stringResource(R.string.agent_effort_off)
    "minimal" -> stringResource(R.string.agent_effort_minimal)
    "low" -> stringResource(R.string.agent_effort_low)
    "medium" -> stringResource(R.string.agent_effort_medium)
    "high" -> stringResource(R.string.agent_effort_high)
    "xhigh" -> stringResource(R.string.agent_effort_xhigh)
    "max" -> stringResource(R.string.agent_effort_max)
    "ultra" -> stringResource(R.string.agent_effort_ultra)
    else -> effort.trim()
}

@Composable
internal fun formatSelectedAgentModelChipLabel(
    agent: AgentDescriptor?,
    selectedModel: String,
): String {
    val models = agent?.effectiveModels.orEmpty()
    fun lookup(id: String): String {
        val trimmed = id.trim()
        if (trimmed.isEmpty()) return ""
        val match = models.firstOrNull { it.id.equals(trimmed, ignoreCase = true) }
        return match?.label?.takeIf { it.isNotBlank() } ?: match?.id ?: trimmed
    }
    val chosen = lookup(selectedModel)
    if (chosen.isNotEmpty()) return chosen
    val defModel = lookup(agent?.defaultModel.orEmpty())
    if (defModel.isNotEmpty()) return defModel
    return stringResource(R.string.agent_model_default_short)
}

@Composable
internal fun N4AgentModelEffortPill(
    agentState: AgentSessionState,
    disabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val n4 = LocalN4Palette.current
    val chipShape = RoundedCornerShape(N4TokensGen.RadiusPill)
    val modelLabel = formatSelectedAgentModelChipLabel(agentState.selectedAgent, agentState.selectedModel)
    val efforts = agentState.effectiveReasoningEfforts
    val activeEffort = agentState.selectedEffort.ifBlank { agentState.effectiveDefaultEffort }
    val hasOverride = agentState.selectedModel.isNotBlank() || agentState.selectedEffort.isNotBlank()
    val combinedLabel = if (efforts.isNotEmpty()) {
        "$modelLabel · ${formatAgentEffortLabel(activeEffort)}"
    } else {
        modelLabel
    }
    Row(
        modifier = modifier
            .clip(chipShape)
            .background(if (hasOverride) n4.stageAccent.copy(alpha = 0.16f) else n4.stageRaised, chipShape)
            .border(1.dp, if (hasOverride) n4.stageAccent else n4.stageBorder, chipShape)
            .clickable(enabled = !disabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Icon(
            imageVector = Icons.Outlined.Memory,
            contentDescription = null,
            tint = if (hasOverride) n4.stageAccent else n4.stageMuted,
            modifier = Modifier.size(13.dp),
        )
        Text(
            text = combinedLabel,
            color = if (hasOverride) n4.stageAccent else n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        Icon(
            imageVector = Icons.Outlined.KeyboardArrowDown,
            contentDescription = null,
            tint = if (hasOverride) n4.stageAccent else n4.stageMuted,
            modifier = Modifier.size(14.dp),
        )
    }
}

@Composable
internal fun N4AgentComposerConfigRow(
    agentState: AgentSessionState,
    availableModes: List<String>,
    selectedMode: String,
    isRunning: Boolean,
    onOpenModelSheet: () -> Unit,
    onSelectMode: (String) -> Unit,
) {
    if (agentState.selectedAgent == null) return
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier.weight(1f),
            contentAlignment = Alignment.CenterStart,
        ) {
            N4AgentModelEffortPill(
                agentState = agentState,
                disabled = isRunning,
                onClick = onOpenModelSheet,
            )
        }
        N4AgentModePickerChip(
            availableModes = availableModes,
            selectedMode = selectedMode,
            disabled = isRunning,
            onSelectMode = onSelectMode,
        )
    }
}

@Composable
internal fun N4AgentWorktreeToggleButton(
    active: Boolean,
    disabled: Boolean,
    onToggle: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val desc = stringResource(if (active) R.string.agent_worktree_active else R.string.agent_worktree_toggle)
    if (active) {
        val pillShape = RoundedCornerShape(N4TokensGen.RadiusPill)
        Row(
            modifier = Modifier
                .height(32.dp)
                .clip(pillShape)
                .background(n4.stageAccent.copy(alpha = 0.16f), pillShape)
                .border(1.dp, n4.stageAccent, pillShape)
                .clickable(enabled = !disabled, role = Role.Switch, onClick = onToggle)
                .padding(horizontal = 9.dp)
                .semantics { contentDescription = desc },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Icon(
                imageVector = Icons.AutoMirrored.Outlined.CallSplit,
                contentDescription = null,
                tint = n4.stageAccent,
                modifier = Modifier.size(14.dp),
            )
            Text(
                text = stringResource(R.string.agent_worktree_short_active),
                color = n4.stageAccent,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
            )
        }
    } else {
        val iconShape = RoundedCornerShape(N4TokensGen.RadiusSm)
        Box(
            modifier = Modifier
                .size(36.dp)
                .clip(iconShape)
                .clickable(enabled = !disabled, role = Role.Switch, onClick = onToggle)
                .semantics { contentDescription = desc },
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = Icons.AutoMirrored.Outlined.CallSplit,
                contentDescription = null,
                tint = if (disabled) n4.stageMuted.copy(alpha = 0.45f) else n4.stageMuted,
                modifier = Modifier.size(19.dp),
            )
        }
    }
}

@Composable
internal fun N4AgentSlashTriggerButton(
    disabled: Boolean,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val desc = stringResource(R.string.agent_slash_trigger_label)
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Box(
        modifier = Modifier
            .size(36.dp)
            .clip(shape)
            .clickable(enabled = !disabled, role = Role.Button, onClick = onClick)
            .semantics { contentDescription = desc },
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = "/",
            color = if (disabled) n4.stageMuted.copy(alpha = 0.45f) else n4.stageAccent,
            fontSize = N4TokensGen.TextBase,
            fontFamily = FontFamily.Monospace,
            fontWeight = FontWeight.Bold,
        )
    }
}

@Composable
internal fun N4AgentPtySubHeader(
    agentState: AgentSessionState,
    hasOutput: Boolean,
    canRestart: Boolean,
    onBackToChat: () -> Unit,
    onOpenModelSheet: () -> Unit,
    onCopyOutput: () -> Unit,
    onRestart: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val backDesc = stringResource(R.string.agent_pty_back_to_chat)
    val copyDesc = stringResource(R.string.agent_pty_copy_output)
    val restartDesc = stringResource(R.string.agent_pty_restart)
    val statusLine = agentState.ptyTitle.ifBlank { agentState.selectedCwd }
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.stageSurface)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = 7.dp),
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (agentState.supportsStream) {
                val backShape = RoundedCornerShape(N4TokensGen.RadiusPill)
                Row(
                    modifier = Modifier
                        .clip(backShape)
                        .background(n4.stageAccent.copy(alpha = 0.16f), backShape)
                        .border(1.dp, n4.stageAccent, backShape)
                        .clickable(role = Role.Button, onClick = onBackToChat)
                        .padding(horizontal = 9.dp, vertical = 6.dp)
                        .semantics { contentDescription = backDesc },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(Icons.AutoMirrored.Outlined.ArrowBack, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(13.dp))
                    Text(
                        text = stringResource(R.string.agent_pty_back_short),
                        color = n4.stageAccent,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                    )
                }
            }
            Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                if (agentState.selectedAgent != null) {
                    N4AgentModelEffortPill(
                        agentState = agentState,
                        disabled = false,
                        onClick = onOpenModelSheet,
                    )
                }
            }
            N4AgentPtyActionIcon(
                icon = Icons.Outlined.ContentCopy,
                contentDescription = copyDesc,
                enabled = hasOutput,
                onClick = onCopyOutput,
            )
            N4AgentPtyActionIcon(
                icon = Icons.Outlined.Refresh,
                contentDescription = restartDesc,
                enabled = canRestart,
                onClick = onRestart,
            )
        }
        if (statusLine.isNotBlank()) {
            Text(
                text = statusLine,
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun N4AgentPtyActionIcon(
    icon: ImageVector,
    contentDescription: String,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Box(
        modifier = Modifier
            .size(32.dp)
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics { this.contentDescription = contentDescription },
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = icon,
            contentDescription = null,
            tint = if (enabled) n4.stageText else n4.stageMuted.copy(alpha = 0.45f),
            modifier = Modifier.size(15.dp),
        )
    }
}
