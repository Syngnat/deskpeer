package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentCrewRunSummary
import top.syngnat.deskpeer.core.model.AgentCrewTask
import top.syngnat.deskpeer.core.model.AgentCrewWorker
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4CrewSheetTaskRow(task: AgentCrewTask) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .padding(horizontal = 8.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Text(
            text = task.title.ifBlank { task.taskId },
            color = n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (task.circuitBroken) {
            Text(
                text = stringResource(R.string.agent_crew_circuit_broken),
                color = n4.stageDanger,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.Bold,
            )
        }
        Text(
            text = crewTaskStatusLabel(task.status),
            color = if (task.status.equals(Wire.AGENT_CREW_TASK_COMPLETED, ignoreCase = true)) n4.success else n4.stageMuted,
            fontSize = N4TokensGen.TextXs,
            fontFamily = FontFamily.Monospace,
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun N4CrewSheetWorkerCard(
    worker: AgentCrewWorker,
    onInspect: () -> Unit,
    onSteer: () -> Unit,
    onDiff: () -> Unit,
    onStop: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val running = !worker.lifecycle.equals(Wire.AGENT_CREW_WORKER_EXITED, ignoreCase = true)
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .padding(8.dp),
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "${worker.label.ifBlank { worker.dispatchId }} · ${worker.agentName.ifBlank { worker.agentId }}",
                color = n4.stageText,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Text(
                text = "+${worker.additions}/-${worker.deletions}",
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
            )
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            if (worker.backgroundTaskId.isNotBlank() || worker.taskId.isNotBlank()) {
                N4CrewSmallActionPill(
                    label = stringResource(R.string.agent_crew_inspect_stream),
                    fg = n4.stageAccent,
                    bg = n4.stageAccent.copy(alpha = 0.14f),
                    borderColor = n4.stageAccent,
                    onClick = onInspect,
                )
            }
            if (running) {
                N4CrewSmallActionPill(
                    label = stringResource(R.string.agent_crew_steer),
                    fg = n4.warning,
                    bg = n4.warning.copy(alpha = 0.14f),
                    borderColor = n4.warning,
                    onClick = onSteer,
                )
                N4CrewSmallActionPill(
                    label = stringResource(R.string.agent_crew_stop_worker),
                    fg = n4.stageDanger,
                    bg = n4.stageDanger.copy(alpha = 0.14f),
                    borderColor = n4.stageDanger,
                    onClick = onStop,
                )
            }
            if (worker.worktreePath.isNotBlank()) {
                N4CrewSmallActionPill(
                    label = stringResource(R.string.agent_crew_diff),
                    fg = n4.stageText,
                    bg = n4.stageSurface,
                    borderColor = n4.stageBorder,
                    onClick = onDiff,
                )
            }
        }
    }
}

@Composable
internal fun N4CrewSheetHistorySection(
    history: List<AgentCrewRunSummary>,
    activeCrewId: String?,
    onSelectCrew: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    Text(
        text = stringResource(R.string.agent_crew_history_section),
        color = n4.stageMuted,
        fontSize = N4TokensGen.TextXs,
        fontWeight = FontWeight.SemiBold,
    )
    history.take(8).forEach { item ->
        val isCurrent = item.crewId == activeCrewId
        val rowShape = RoundedCornerShape(N4TokensGen.RadiusSm)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clip(rowShape)
                .background(if (isCurrent) n4.stageAccent.copy(alpha = 0.14f) else n4.stageRaised, rowShape)
                .border(1.dp, if (isCurrent) n4.stageAccent else n4.stageBorder, rowShape)
                .clickable(role = Role.Button) { onSelectCrew(item.crewId) }
                .padding(horizontal = 10.dp, vertical = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = item.objective.ifBlank { item.crewId },
                color = n4.stageText,
                fontSize = N4TokensGen.TextXs,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Text(
                text = crewStatusLabel(item.status),
                color = n4.stageAccent,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
            )
        }
    }
}
