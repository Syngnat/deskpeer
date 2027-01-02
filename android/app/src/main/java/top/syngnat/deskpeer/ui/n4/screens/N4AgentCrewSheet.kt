package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentCrewWorker
import top.syngnat.deskpeer.core.session.AgentCrewReducer
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
internal fun N4AgentCrewSheet(
    state: AgentSessionState,
    onToggleCrewMode: (Boolean) -> Unit,
    onSetAutoPool: () -> Unit,
    onTogglePoolAgent: (String) -> Unit,
    onSelectMaxParallel: (Int) -> Unit,
    onRefreshCrews: () -> Unit,
    onSelectCrew: (String) -> Unit,
    onInspectWorker: (AgentCrewWorker) -> Unit,
    onSteerWorker: (AgentCrewWorker) -> Unit,
    onStopWorker: (AgentCrewWorker) -> Unit,
    onPreviewDiffCwd: (String) -> Unit,
    onConfirmOrArmAction: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val streamAgents = remember(state.agents) {
        AgentCrewReducer.selectableStreamAgents(state.agents)
    }
    val brainName = state.selectedAgent?.name?.ifBlank { state.selectedAgentId }
        ?: state.selectedAgentId.ifBlank { "AI Agent" }
    val cardShape = RoundedCornerShape(N4TokensGen.RadiusMd)

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = n4.stageSurface,
        contentColor = n4.stageText,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom))
                .verticalScroll(rememberScrollState())
                .padding(horizontal = N4TokensGen.SpaceS4)
                .padding(bottom = N4TokensGen.SpaceS5),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = stringResource(R.string.agent_crew_title),
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextLg,
                    fontWeight = FontWeight.Bold,
                )
                IconButton(onClick = onRefreshCrews) {
                    Icon(Icons.Outlined.Refresh, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(18.dp))
                }
            }
            Text(text = stringResource(R.string.agent_crew_subtitle), color = n4.stageMuted, fontSize = N4TokensGen.TextXs)

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(cardShape)
                    .background(n4.stageRaised, cardShape)
                    .border(1.dp, n4.stageBorder, cardShape)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        text = stringResource(R.string.agent_crew_mode_switch),
                        color = n4.stageText,
                        fontSize = N4TokensGen.TextSm,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = stringResource(R.string.agent_crew_brain_label, brainName),
                        color = n4.stageAccent,
                        fontSize = N4TokensGen.TextXs,
                    )
                }
                Switch(checked = state.crewModeEnabled, onCheckedChange = onToggleCrewMode)
            }

            Text(
                text = stringResource(R.string.agent_crew_pool_title),
                color = n4.stageText,
                fontSize = N4TokensGen.TextSm,
                fontWeight = FontWeight.SemiBold,
            )
            FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                val isAuto = state.crewAllowedAgents.isEmpty()
                N4CrewSmallActionPill(
                    label = stringResource(R.string.agent_crew_pool_auto),
                    fg = if (isAuto) n4.stageAccentText else n4.stageText,
                    bg = if (isAuto) n4.stageAccent else n4.stageRaised,
                    borderColor = if (isAuto) n4.stageAccent else n4.stageBorder,
                    onClick = onSetAutoPool,
                )
                streamAgents.forEach { ag ->
                    val selected = ag.id in state.crewAllowedAgents
                    N4CrewSmallActionPill(
                        label = ag.name.ifBlank { ag.id },
                        fg = if (selected) n4.stageAccent else n4.stageText,
                        bg = if (selected) n4.stageAccent.copy(alpha = 0.16f) else n4.stageRaised,
                        borderColor = if (selected) n4.stageAccent else n4.stageBorder,
                        onClick = { onTogglePoolAgent(ag.id) },
                    )
                }
            }

            Text(
                text = stringResource(R.string.agent_crew_max_parallel_label),
                color = n4.stageText,
                fontSize = N4TokensGen.TextSm,
                fontWeight = FontWeight.SemiBold,
            )
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                (1..6).forEach { count ->
                    val active = state.crewMaxParallel == count
                    N4CrewSmallActionPill(
                        label = "$count",
                        fg = if (active) n4.stageAccentText else n4.stageText,
                        bg = if (active) n4.stageAccent else n4.stageRaised,
                        borderColor = if (active) n4.stageAccent else n4.stageBorder,
                        onClick = { onSelectMaxParallel(count) },
                    )
                }
            }

            val crew = state.activeCrew
            if (crew != null) {
                HorizontalDivider(color = n4.stageBorder)
                Text(
                    text = crew.objective.ifBlank { crewStatusLabel(crew.status) },
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextSm,
                    fontWeight = FontWeight.SemiBold,
                )
                if (crew.tasks.isNotEmpty()) {
                    Text(
                        text = stringResource(R.string.agent_crew_tasks_section, crew.tasks.size),
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        crew.tasks.forEach { task -> N4CrewSheetTaskRow(task = task) }
                    }
                }
                if (crew.workers.isNotEmpty()) {
                    Text(
                        text = stringResource(R.string.agent_crew_workers_section, crew.workers.size),
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        crew.workers.forEach { worker ->
                            N4CrewSheetWorkerCard(
                                worker = worker,
                                onInspect = { onInspectWorker(worker); onDismiss() },
                                onSteer = { onSteerWorker(worker); onDismiss() },
                                onDiff = { onPreviewDiffCwd(worker.worktreePath); onDismiss() },
                                onStop = { onStopWorker(worker) },
                            )
                        }
                    }
                }
                if (AgentCrewReducer.isCrewReadyToApply(crew)) {
                    N4CrewReadyActionBar(
                        crew = crew,
                        armedAction = state.armedCrewAction,
                        onPreviewTotalDiff = {
                            onPreviewDiffCwd(crew.integrationPath.ifBlank { crew.cwd })
                            onDismiss()
                        },
                        onConfirmOrArmAction = onConfirmOrArmAction,
                    )
                }
            }

            if (state.crewHistory.size > 1 || (crew == null && state.crewHistory.isNotEmpty())) {
                HorizontalDivider(color = n4.stageBorder)
                N4CrewSheetHistorySection(
                    history = state.crewHistory,
                    activeCrewId = crew?.crewId,
                    onSelectCrew = onSelectCrew,
                )
            }
            Spacer(modifier = Modifier.height(N4TokensGen.SpaceS2))
        }
    }
}
