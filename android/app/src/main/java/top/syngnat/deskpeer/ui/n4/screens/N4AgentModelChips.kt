package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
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
internal fun N4AgentComposerChipStrip(
    agentState: AgentSessionState,
    availableModes: List<String>,
    selectedMode: String,
    isRunning: Boolean,
    onInsertSlash: () -> Unit,
    onOpenModelSheet: () -> Unit,
    onCycleMode: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val chipShape = RoundedCornerShape(N4TokensGen.RadiusPill)
    val selectedAgent = agentState.selectedAgent
    val modelLabel = formatSelectedAgentModelChipLabel(selectedAgent, agentState.selectedModel)
    val efforts = agentState.effectiveReasoningEfforts
    val activeEffort = agentState.selectedEffort.ifBlank { agentState.effectiveDefaultEffort }
    val hasOverride = agentState.selectedModel.isNotBlank() || agentState.selectedEffort.isNotBlank()
    val combinedLabel = if (efforts.isNotEmpty()) {
        "$modelLabel · ${formatAgentEffortLabel(activeEffort)}"
    } else {
        modelLabel
    }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .clip(chipShape)
                .background(n4.stageRaised, chipShape)
                .border(1.dp, n4.stageBorder, chipShape)
                .clickable(enabled = !isRunning, role = Role.Button, onClick = onInsertSlash)
                .padding(horizontal = 9.dp, vertical = 4.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = "/ " + stringResource(R.string.agent_slash_trigger_label),
                color = n4.stageAccent,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
            )
        }

        if (selectedAgent != null) {
            // Unified AGY-style Model · Effort trigger pill
            Row(
                modifier = Modifier
                    .clip(chipShape)
                    .background(if (hasOverride) n4.stageAccent.copy(alpha = 0.16f) else n4.stageRaised, chipShape)
                    .border(1.dp, if (hasOverride) n4.stageAccent else n4.stageBorder, chipShape)
                    .clickable(enabled = !isRunning, role = Role.Button, onClick = onOpenModelSheet)
                    .padding(horizontal = 9.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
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
                )
                Icon(
                    imageVector = Icons.Outlined.KeyboardArrowDown,
                    contentDescription = null,
                    tint = n4.stageMuted,
                    modifier = Modifier.size(14.dp),
                )
            }
        }

        if (availableModes.size > 1 && selectedMode.isNotBlank()) {
            Text(
                text = stringResource(R.string.agent_cli_mode_label, formatAgentModeLabel(selectedMode)),
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                modifier = Modifier
                    .clip(chipShape)
                    .background(n4.stageRaised, chipShape)
                    .border(1.dp, n4.stageBorder, chipShape)
                    .clickable(enabled = !isRunning, role = Role.Button, onClick = onCycleMode)
                    .padding(horizontal = 10.dp, vertical = 4.dp),
            )
        }
    }
}
