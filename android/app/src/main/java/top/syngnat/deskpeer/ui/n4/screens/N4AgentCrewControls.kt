package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentCrewRunSummary
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.session.AgentCrewReducer
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun N4AgentCrewToggleButton(
    active: Boolean,
    disabled: Boolean,
    onToggle: () -> Unit,
    onOpenSheet: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val desc = stringResource(if (active) R.string.agent_crew_toggle_on else R.string.agent_crew_toggle_off)
    if (active) {
        val pillShape = RoundedCornerShape(N4TokensGen.RadiusPill)
        Row(
            modifier = Modifier
                .height(32.dp)
                .clip(pillShape)
                .background(n4.stageAccent.copy(alpha = 0.16f), pillShape)
                .border(1.dp, n4.stageAccent, pillShape)
                .combinedClickable(
                    enabled = !disabled,
                    role = Role.Switch,
                    onClick = onToggle,
                    onLongClick = onOpenSheet,
                )
                .padding(horizontal = 9.dp)
                .semantics { contentDescription = desc },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(text = "✦", color = n4.stageAccent, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.Bold)
            Text(
                text = stringResource(R.string.agent_crew_short),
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
                .combinedClickable(
                    enabled = !disabled,
                    role = Role.Switch,
                    onClick = onToggle,
                    onLongClick = onOpenSheet,
                )
                .semantics { contentDescription = desc },
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = "✦",
                color = if (disabled) n4.stageMuted.copy(alpha = 0.45f) else n4.stageMuted,
                fontSize = N4TokensGen.TextMd,
                fontWeight = FontWeight.Bold,
            )
        }
    }
}

@Composable
internal fun N4AgentCrewPoolHeaderBar(
    agentState: AgentSessionState,
    onOpenCrewSheet: () -> Unit,
) {
    if (!agentState.crewModeEnabled || agentState.activeCrew != null) return
    val n4 = LocalN4Palette.current
    val streamCount = remember(agentState.agents) {
        AgentCrewReducer.selectableStreamAgents(agentState.agents).size
    }
    val summary = if (agentState.crewAllowedAgents.isEmpty()) {
        stringResource(R.string.agent_crew_pool_header_auto, streamCount, agentState.crewMaxParallel)
    } else {
        stringResource(R.string.agent_crew_pool_header_custom, agentState.crewAllowedAgents.size, agentState.crewMaxParallel)
    }
    val shape = RoundedCornerShape(N4TokensGen.RadiusPill)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageSurface, shape)
            .border(1.dp, n4.stageAccent.copy(alpha = 0.55f), shape)
            .clickable(role = Role.Button, onClick = onOpenCrewSheet)
            .padding(horizontal = 10.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Text(text = "✦", color = n4.stageAccent, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.Bold)
        Text(
            text = summary,
            color = n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Text(text = "▾", color = n4.stageAccent, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.Bold)
    }
}

@Composable
internal fun N4AgentCrewSteerStrip(
    agentState: AgentSessionState,
    onToggleInterrupt: (Boolean) -> Unit,
    onClearSteer: () -> Unit,
) {
    val targetId = agentState.steerTargetDispatchId?.takeIf { it.isNotBlank() } ?: return
    val crew = agentState.activeCrew ?: return
    val worker = crew.workers.firstOrNull { it.dispatchId == targetId }
    val label = worker?.label?.ifBlank { worker.agentName.ifBlank { targetId } } ?: targetId
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.warning.copy(alpha = 0.14f), shape)
            .border(1.dp, n4.warning.copy(alpha = 0.55f), shape)
            .padding(horizontal = 9.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Text(
            text = stringResource(R.string.agent_crew_steer_target_banner, label),
            color = n4.warning,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        N4CrewSmallActionPill(
            label = stringResource(R.string.agent_crew_steer_interrupt),
            fg = if (agentState.steerInterrupt) n4.warning else n4.stageMuted,
            bg = if (agentState.steerInterrupt) n4.warning.copy(alpha = 0.18f) else n4.stageRaised,
            borderColor = if (agentState.steerInterrupt) n4.warning else n4.stageBorder,
            onClick = { onToggleInterrupt(!agentState.steerInterrupt) },
        )
        Box(
            modifier = Modifier.size(22.dp).clickable(role = Role.Button, onClick = onClearSteer),
            contentAlignment = Alignment.Center,
        ) {
            Icon(Icons.Outlined.Close, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(14.dp))
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun N4CrewReadyActionBar(
    crew: AgentCrewRunSummary,
    armedAction: String,
    onPreviewTotalDiff: () -> Unit,
    onConfirmOrArmAction: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val applyArmed = armedAction == Wire.AGENT_CREW_ACTION_APPLY_INTEGRATION
    val discardArmed = armedAction == Wire.AGENT_CREW_ACTION_DISCARD
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(
            text = stringResource(
                R.string.agent_crew_changed_summary,
                crew.totalChangedFiles,
                crew.totalAdditions,
                crew.totalDeletions,
            ),
            color = n4.stageMuted,
            fontSize = N4TokensGen.TextXs,
            fontFamily = FontFamily.Monospace,
        )
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            N4CrewSmallActionPill(
                label = stringResource(R.string.agent_crew_total_diff),
                fg = n4.stageText,
                bg = n4.stageRaised,
                borderColor = n4.stageBorder,
                onClick = onPreviewTotalDiff,
            )
            N4CrewSmallActionPill(
                label = stringResource(
                    if (applyArmed) R.string.agent_crew_apply_confirm else R.string.agent_crew_apply_workspace,
                ),
                fg = n4.stageAccentText,
                bg = if (applyArmed) n4.warning else n4.success,
                borderColor = if (applyArmed) n4.warning else n4.success,
                onClick = { onConfirmOrArmAction(Wire.AGENT_CREW_ACTION_APPLY_INTEGRATION) },
            )
            N4CrewSmallActionPill(
                label = stringResource(
                    if (discardArmed) R.string.agent_crew_discard_confirm else R.string.agent_crew_discard,
                ),
                fg = n4.stageDanger,
                bg = n4.stageDanger.copy(alpha = if (discardArmed) 0.24f else 0.14f),
                borderColor = n4.stageDanger,
                onClick = { onConfirmOrArmAction(Wire.AGENT_CREW_ACTION_DISCARD) },
            )
        }
    }
}
