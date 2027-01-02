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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentCrewGate
import top.syngnat.deskpeer.core.model.AgentCrewRunSummary
import top.syngnat.deskpeer.core.model.AgentCrewWorker
import top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.session.AgentCrewReducer
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun crewStatusLabel(status: String): String = when (status.trim().lowercase()) {
    Wire.AGENT_CREW_STATUS_PLANNING -> stringResource(R.string.agent_crew_status_planning)
    Wire.AGENT_CREW_STATUS_WAITING_WORKERS -> stringResource(R.string.agent_crew_status_waiting_workers)
    Wire.AGENT_CREW_STATUS_WAKING_BRAIN -> stringResource(R.string.agent_crew_status_waking_brain)
    Wire.AGENT_CREW_STATUS_REVIEWING -> stringResource(R.string.agent_crew_status_reviewing)
    Wire.AGENT_CREW_STATUS_NEEDS_YOU -> stringResource(R.string.agent_crew_status_needs_you)
    Wire.AGENT_CREW_STATUS_READY_TO_APPLY -> stringResource(R.string.agent_crew_status_ready_to_apply)
    Wire.AGENT_CREW_STATUS_APPLIED -> stringResource(R.string.agent_crew_status_applied)
    Wire.AGENT_CREW_STATUS_FAILED -> stringResource(R.string.agent_crew_status_failed)
    Wire.AGENT_CREW_STATUS_CANCELLED -> stringResource(R.string.agent_crew_status_cancelled)
    else -> status.ifBlank { stringResource(R.string.agent_crew_title) }
}

@Composable
internal fun crewTaskStatusLabel(status: String): String = when (status.trim().lowercase()) {
    Wire.AGENT_CREW_TASK_PENDING -> stringResource(R.string.agent_crew_task_pending)
    Wire.AGENT_CREW_TASK_READY -> stringResource(R.string.agent_crew_task_ready)
    Wire.AGENT_CREW_TASK_DISPATCHED -> stringResource(R.string.agent_crew_task_dispatched)
    Wire.AGENT_CREW_TASK_COMPLETED -> stringResource(R.string.agent_crew_task_completed)
    Wire.AGENT_CREW_TASK_FAILED -> stringResource(R.string.agent_crew_task_failed)
    Wire.AGENT_CREW_TASK_BLOCKED -> stringResource(R.string.agent_crew_task_blocked)
    else -> status
}

@Composable
internal fun N4AgentCrewNeedsYouSection(
    crew: AgentCrewRunSummary,
    onResolveGate: (gateId: String, resolution: String) -> Unit,
    onWorkerApprovalDecision: (worker: AgentCrewWorker, approvalId: String, decision: String, optionId: String?) -> Unit,
    onWorkerQuestionAnswer: (worker: AgentCrewWorker, questionId: String, answers: List<AgentQuestionAnswerItem>, cancelled: Boolean) -> Unit,
) {
    val gates = remember(crew.gates) { AgentCrewReducer.openGates(crew) }
    val approvalWorkers = remember(crew.workers) { AgentCrewReducer.workersWithPendingApproval(crew) }
    val questionWorkers = remember(crew.workers) { AgentCrewReducer.workersWithPendingQuestion(crew) }
    if (gates.isEmpty() && approvalWorkers.isEmpty() && questionWorkers.isEmpty()) return

    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        gates.forEach { gate ->
            N4CrewGateInlineCard(
                gate = gate,
                onResolve = { res -> onResolveGate(gate.gateId, res) },
            )
        }
        approvalWorkers.forEach { worker ->
            val ap = worker.pendingApproval ?: return@forEach
            N4CrewWorkerApprovalInlineCard(
                worker = worker,
                onDecision = { dec, optId -> onWorkerApprovalDecision(worker, ap.id, dec, optId) },
            )
        }
        questionWorkers.forEach { worker ->
            val q = worker.pendingQuestion ?: return@forEach
            N4CrewWorkerQuestionInlineCard(
                worker = worker,
                onAnswer = { ans, cancel -> onWorkerQuestionAnswer(worker, q.id, ans, cancel) },
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun N4CrewGateInlineCard(
    gate: AgentCrewGate,
    onResolve: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    var customReply by remember(gate.gateId) { mutableStateOf("") }
    val tagLabel = gate.workerLabel.ifBlank { gate.dispatchId }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.warning.copy(alpha = 0.12f), shape)
            .border(1.dp, n4.warning.copy(alpha = 0.55f), shape)
            .padding(8.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (tagLabel.isNotBlank()) {
                Text(
                    text = stringResource(R.string.agent_crew_worker_tag, tagLabel),
                    color = n4.warning,
                    fontSize = N4TokensGen.TextXs,
                    fontFamily = FontFamily.Monospace,
                    fontWeight = FontWeight.Bold,
                )
            }
            Text(
                text = stringResource(R.string.agent_crew_status_needs_you),
                color = n4.warning,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
            )
        }
        Text(
            text = gate.question,
            color = n4.stageText,
            fontSize = N4TokensGen.TextXs,
            maxLines = 4,
            overflow = TextOverflow.Ellipsis,
        )
        if (gate.options.isNotEmpty()) {
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                gate.options.forEach { opt ->
                    N4CrewSmallActionPill(
                        label = opt,
                        fg = n4.stageAccent,
                        bg = n4.stageAccent.copy(alpha = 0.16f),
                        borderColor = n4.stageAccent,
                        onClick = { onResolve(opt) },
                    )
                }
            }
        }
        val inputShape = RoundedCornerShape(N4TokensGen.RadiusXs)
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .clip(inputShape)
                    .background(n4.stageSurface, inputShape)
                    .border(1.dp, n4.stageBorder, inputShape)
                    .padding(horizontal = 8.dp, vertical = 5.dp),
            ) {
                if (customReply.isEmpty()) {
                    Text(
                        text = stringResource(R.string.agent_crew_gate_reply_placeholder),
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        maxLines = 1,
                    )
                }
                BasicTextField(
                    value = customReply,
                    onValueChange = { customReply = it },
                    singleLine = true,
                    textStyle = TextStyle(color = n4.stageText, fontSize = N4TokensGen.TextXs),
                    cursorBrush = SolidColor(n4.stageAccent),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            val canReply = customReply.trim().isNotEmpty()
            N4CrewSmallActionPill(
                label = stringResource(R.string.agent_crew_gate_send),
                fg = if (canReply) n4.stageAccentText else n4.stageMuted,
                bg = if (canReply) n4.stageAccent else n4.stageRaised,
                borderColor = if (canReply) n4.stageAccent else n4.stageBorder,
                enabled = canReply,
                onClick = {
                    val text = customReply.trim()
                    if (text.isNotEmpty()) {
                        customReply = ""
                        onResolve(text)
                    }
                },
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun N4CrewWorkerApprovalInlineCard(
    worker: AgentCrewWorker,
    onDecision: (decision: String, optionId: String?) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val ap = worker.pendingApproval ?: return
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val tag = worker.label.ifBlank { worker.agentName.ifBlank { worker.dispatchId } }
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.warning.copy(alpha = 0.12f), shape)
            .border(1.dp, n4.warning.copy(alpha = 0.55f), shape)
            .padding(8.dp),
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Text(
            text = "${stringResource(R.string.agent_crew_worker_tag, tag)} · ${ap.title.ifBlank { ap.action }}",
            color = n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
        if (ap.detail.isNotBlank()) {
            Text(
                text = ap.detail,
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (ap.options.isNotEmpty()) {
                ap.options.forEach { opt ->
                    val isDeny = opt.decision.equals(Wire.AGENT_APPROVAL_DENY, ignoreCase = true)
                    val fg = if (isDeny) n4.stageDanger else n4.success
                    N4CrewSmallActionPill(
                        label = opt.label.ifBlank { opt.id },
                        fg = fg,
                        bg = fg.copy(alpha = 0.16f),
                        borderColor = fg,
                        onClick = {
                            onDecision(opt.decision.ifBlank { Wire.AGENT_APPROVAL_ALLOW_ONCE }, opt.id)
                        },
                    )
                }
            } else {
                N4CrewSmallActionPill(
                    label = stringResource(R.string.agent_crew_approve_once),
                    fg = n4.success,
                    bg = n4.success.copy(alpha = 0.16f),
                    borderColor = n4.success,
                    onClick = { onDecision(Wire.AGENT_APPROVAL_ALLOW_ONCE, null) },
                )
                N4CrewSmallActionPill(
                    label = stringResource(R.string.agent_crew_deny),
                    fg = n4.stageDanger,
                    bg = n4.stageDanger.copy(alpha = 0.16f),
                    borderColor = n4.stageDanger,
                    onClick = { onDecision(Wire.AGENT_APPROVAL_DENY, null) },
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun N4CrewWorkerQuestionInlineCard(
    worker: AgentCrewWorker,
    onAnswer: (List<AgentQuestionAnswerItem>, Boolean) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val q = worker.pendingQuestion ?: return
    val firstItem = q.questions.firstOrNull()
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val tag = worker.label.ifBlank { worker.agentName.ifBlank { worker.dispatchId } }
    val promptText = firstItem?.question?.ifBlank { q.title.ifBlank { q.message } }
        ?: q.title.ifBlank { q.message }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageAccent.copy(alpha = 0.10f), shape)
            .border(1.dp, n4.stageAccent.copy(alpha = 0.50f), shape)
            .padding(8.dp),
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Text(
            text = "${stringResource(R.string.agent_crew_worker_tag, tag)} · $promptText",
            color = n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            maxLines = 3,
            overflow = TextOverflow.Ellipsis,
        )
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            firstItem?.options.orEmpty().forEach { opt ->
                val valToSend = opt.id.ifBlank { opt.label }
                N4CrewSmallActionPill(
                    label = opt.label.ifBlank { opt.id },
                    fg = n4.stageAccent,
                    bg = n4.stageAccent.copy(alpha = 0.16f),
                    borderColor = n4.stageAccent,
                    onClick = {
                        onAnswer(
                            listOf(AgentQuestionAnswerItem(questionId = firstItem?.id.orEmpty(), selected = listOf(valToSend))),
                            false,
                        )
                    },
                )
            }
            N4CrewSmallActionPill(
                label = stringResource(R.string.agent_crew_skip_question),
                fg = n4.stageMuted,
                bg = n4.stageRaised,
                borderColor = n4.stageBorder,
                onClick = { onAnswer(emptyList(), true) },
            )
        }
    }
}

@Composable
internal fun N4CrewSmallActionPill(
    label: String,
    fg: Color,
    bg: Color,
    borderColor: Color,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    val pill = RoundedCornerShape(N4TokensGen.RadiusPill)
    Box(
        modifier = Modifier
            .clip(pill)
            .background(bg, pill)
            .border(1.dp, borderColor, pill)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 9.dp, vertical = 4.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = fg,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
