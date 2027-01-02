package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.OpenInFull
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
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
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentCrewWorker
import top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.session.AgentCrewReducer
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentCrewDock(
    agentState: AgentSessionState,
    onOpenSheet: () -> Unit,
    onInspectWorker: (AgentCrewWorker) -> Unit,
    onBackToBrainStream: () -> Unit,
    onSteerWorker: (AgentCrewWorker) -> Unit,
    onPreviewDiffCwd: (String) -> Unit,
    onResolveGate: (gateId: String, resolution: String) -> Unit,
    onWorkerApprovalDecision: (worker: AgentCrewWorker, approvalId: String, decision: String, optionId: String?) -> Unit,
    onWorkerQuestionAnswer: (worker: AgentCrewWorker, questionId: String, answers: List<AgentQuestionAnswerItem>, cancelled: Boolean) -> Unit,
    onConfirmOrArmAction: (String) -> Unit,
    onDismissFinished: () -> Unit,
) {
    val crew = agentState.activeCrew ?: return
    val n4 = LocalN4Palette.current
    var expanded by rememberSaveable(crew.crewId) { mutableStateOf(true) }
    val cardShape = RoundedCornerShape(N4TokensGen.RadiusMd)
    val needsYou = AgentCrewReducer.effectiveNeedsYouCount(crew)
    val isReady = AgentCrewReducer.isCrewReadyToApply(crew)
    val isTerminal = AgentCrewReducer.isCrewTerminal(crew.status)
    val doneTasks = AgentCrewReducer.completedTaskCount(crew)
    val totalTasks = crew.tasks.size
    val statusColor = when {
        needsYou > 0 || crew.status.equals(Wire.AGENT_CREW_STATUS_NEEDS_YOU, ignoreCase = true) -> n4.warning
        isReady || crew.status.equals(Wire.AGENT_CREW_STATUS_APPLIED, ignoreCase = true) -> n4.success
        crew.status.equals(Wire.AGENT_CREW_STATUS_FAILED, ignoreCase = true) -> n4.stageDanger
        else -> n4.stageAccent
    }
    val brainName = crew.coordinatorName.ifBlank { crew.coordinatorId.ifBlank { "Brain" } }
    val viewingWorker = crew.coordinatorTaskId.isNotBlank() &&
        agentState.activeTaskId.isNotBlank() &&
        agentState.activeTaskId != crew.coordinatorTaskId &&
        crew.workers.any { it.backgroundTaskId == agentState.activeTaskId || it.taskId == agentState.activeTaskId }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.stageBg)
            .padding(horizontal = 10.dp, vertical = 4.dp),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(cardShape)
                .background(n4.stageSurface, cardShape)
                .border(1.dp, statusColor.copy(alpha = 0.55f), cardShape)
                .padding(horizontal = 10.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Row(
                    modifier = Modifier
                        .weight(1f)
                        .clickable(role = Role.Button, onClick = onOpenSheet),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(text = "✦", color = statusColor, fontSize = N4TokensGen.TextSm, fontWeight = FontWeight.Bold)
                    Text(text = brainName, color = n4.stageText, fontSize = N4TokensGen.TextXs, fontWeight = FontWeight.Bold, maxLines = 1)
                    Text(
                        text = crewStatusLabel(crew.status),
                        color = statusColor,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (totalTasks > 0) {
                        Text(
                            text = stringResource(R.string.agent_crew_dag_progress, doneTasks, totalTasks),
                            color = n4.stageMuted,
                            fontSize = N4TokensGen.TextXs,
                            fontFamily = FontFamily.Monospace,
                            maxLines = 1,
                        )
                    }
                }
                if (viewingWorker) {
                    N4CrewSmallActionPill(
                        label = stringResource(R.string.agent_crew_back_to_brain),
                        fg = n4.stageAccent,
                        bg = n4.stageAccent.copy(alpha = 0.16f),
                        borderColor = n4.stageAccent,
                        onClick = onBackToBrainStream,
                    )
                }
                Box(
                    modifier = Modifier.size(26.dp).clickable(role = Role.Button, onClick = onOpenSheet),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.OpenInFull,
                        contentDescription = stringResource(R.string.agent_crew_open_sheet_desc),
                        tint = n4.stageMuted,
                        modifier = Modifier.size(14.dp),
                    )
                }
                Box(
                    modifier = Modifier.size(26.dp).clickable(role = Role.Button) { expanded = !expanded },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                        contentDescription = null,
                        tint = n4.stageMuted,
                        modifier = Modifier.size(18.dp),
                    )
                }
                if (isTerminal) {
                    Box(
                        modifier = Modifier.size(24.dp).clickable(role = Role.Button, onClick = onDismissFinished),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(Icons.Outlined.Close, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(14.dp))
                    }
                }
            }

            N4AgentCrewNeedsYouSection(
                crew = crew,
                onResolveGate = onResolveGate,
                onWorkerApprovalDecision = onWorkerApprovalDecision,
                onWorkerQuestionAnswer = onWorkerQuestionAnswer,
            )

            if (expanded) {
                if (crew.statusNote.isNotBlank() || crew.error.isNotBlank()) {
                    Text(
                        text = crew.error.ifBlank { crew.statusNote },
                        color = if (crew.error.isNotBlank()) n4.stageDanger else n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (crew.workers.isNotEmpty()) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(max = 160.dp)
                            .verticalScroll(rememberScrollState()),
                        verticalArrangement = Arrangement.spacedBy(5.dp),
                    ) {
                        crew.workers.forEach { worker ->
                            N4CrewDockWorkerRow(
                                worker = worker,
                                onInspect = { onInspectWorker(worker) },
                                onSteer = { onSteerWorker(worker) },
                                onDiff = { onPreviewDiffCwd(worker.worktreePath) },
                            )
                        }
                    }
                }
                if (crew.conflictFiles.isNotEmpty()) {
                    Text(
                        text = stringResource(
                            R.string.agent_crew_conflicts_warning,
                            crew.conflictFiles.size,
                            crew.conflictFiles.take(3).joinToString(", "),
                        ),
                        color = n4.stageDanger,
                        fontSize = N4TokensGen.TextXs,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            if (isReady) {
                HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
                N4CrewReadyActionBar(
                    crew = crew,
                    armedAction = agentState.armedCrewAction,
                    onPreviewTotalDiff = { onPreviewDiffCwd(crew.integrationPath.ifBlank { crew.cwd }) },
                    onConfirmOrArmAction = onConfirmOrArmAction,
                )
            } else if (expanded && !isTerminal) {
                val cancelArmed = agentState.armedCrewAction == Wire.AGENT_CREW_ACTION_CANCEL
                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                    N4CrewSmallActionPill(
                        label = stringResource(if (cancelArmed) R.string.agent_crew_cancel_confirm else R.string.agent_crew_cancel),
                        fg = n4.stageDanger,
                        bg = n4.stageDanger.copy(alpha = if (cancelArmed) 0.24f else 0.12f),
                        borderColor = n4.stageDanger,
                        onClick = { onConfirmOrArmAction(Wire.AGENT_CREW_ACTION_CANCEL) },
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun N4CrewDockWorkerRow(
    worker: AgentCrewWorker,
    onInspect: () -> Unit,
    onSteer: () -> Unit,
    onDiff: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val dotColor = when {
        worker.error.isNotBlank() || worker.outcome.equals("failed", ignoreCase = true) -> n4.stageDanger
        worker.lifecycle.equals(Wire.AGENT_CREW_WORKER_RUNNING, ignoreCase = true) -> n4.stageAccent
        worker.lifecycle.equals(Wire.AGENT_CREW_WORKER_DORMANT, ignoreCase = true) -> n4.warning
        else -> n4.success
    }
    val title = listOf(worker.label.ifBlank { worker.dispatchId }, worker.agentName.ifBlank { worker.agentId })
        .filter { it.isNotBlank() }
        .joinToString(" · ")
    val note = worker.error.ifBlank { worker.progressNote.ifBlank { worker.latestMail } }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .padding(horizontal = 8.dp, vertical = 6.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box(modifier = Modifier.size(7.dp).clip(CircleShape).background(dotColor, CircleShape))
            Text(
                text = title,
                color = n4.stageText,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (worker.changedFiles > 0 || worker.additions > 0 || worker.deletions > 0) {
                Text(
                    text = "+${worker.additions}/-${worker.deletions}",
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    fontFamily = FontFamily.Monospace,
                    maxLines = 1,
                )
            }
        }
        if (note.isNotBlank()) {
            Text(
                text = note,
                color = if (worker.error.isNotBlank()) n4.stageDanger else n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            if (worker.backgroundTaskId.isNotBlank() || worker.taskId.isNotBlank()) {
                N4CrewSmallActionPill(
                    label = stringResource(R.string.agent_crew_inspect_stream),
                    fg = n4.stageAccent,
                    bg = n4.stageAccent.copy(alpha = 0.14f),
                    borderColor = n4.stageAccent.copy(alpha = 0.55f),
                    onClick = onInspect,
                )
            }
            if (!worker.lifecycle.equals(Wire.AGENT_CREW_WORKER_EXITED, ignoreCase = true)) {
                N4CrewSmallActionPill(
                    label = stringResource(R.string.agent_crew_steer),
                    fg = n4.warning,
                    bg = n4.warning.copy(alpha = 0.14f),
                    borderColor = n4.warning.copy(alpha = 0.55f),
                    onClick = onSteer,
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
