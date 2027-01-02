package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import top.syngnat.deskpeer.core.model.AgentTaskSummary
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.core.session.sanitizeAgentConversationTitle
import top.syngnat.deskpeer.core.session.shortPathLabel
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun N4AgentTaskBoardSheet(
    state: AgentSessionState,
    onRefresh: () -> Unit,
    onSelectTask: (AgentTaskSummary) -> Unit,
    onCancelTask: (String) -> Unit,
    onDeleteTask: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current

    LaunchedEffect(Unit) {
        onRefresh()
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = n4.heroStart,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = N4TokensGen.SpaceS4, vertical = N4TokensGen.SpaceS2),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = stringResource(R.string.agent_tasks_title),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextLg,
                    fontWeight = FontWeight.Bold,
                )
                if (state.tasksLoading) {
                    CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp, color = n4.focusRing)
                } else {
                    Icon(
                        imageVector = Icons.Outlined.Refresh,
                        contentDescription = null,
                        tint = n4.textMuted,
                        modifier = Modifier.size(22.dp).clickable(role = Role.Button, onClick = onRefresh),
                    )
                }
            }

            if (state.tasks.isEmpty()) {
                Box(modifier = Modifier.fillMaxWidth().padding(vertical = N4TokensGen.SpaceS5), contentAlignment = Alignment.Center) {
                    Text(stringResource(R.string.agent_tasks_empty), color = n4.textMuted, fontSize = N4TokensGen.TextSm)
                }
            } else {
                LazyColumn(
                    modifier = Modifier.fillMaxWidth().heightIn(max = 420.dp),
                    verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                ) {
                    items(state.tasks, key = { it.taskId }) { task ->
                        N4AgentTaskRow(
                            task = task,
                            isActive = task.taskId == state.activeTaskId,
                            onSelect = {
                                onSelectTask(task)
                                onDismiss()
                            },
                            onCancel = { onCancelTask(task.taskId) },
                            onDelete = { onDeleteTask(task.taskId) },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun N4AgentTaskRow(
    task: AgentTaskSummary,
    isActive: Boolean,
    onSelect: () -> Unit,
    onCancel: () -> Unit,
    onDelete: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val isRunning = task.status == Wire.AGENT_TASK_STATUS_RUNNING ||
        task.status == Wire.AGENT_TASK_STATUS_AWAITING_APPROVAL ||
        task.status == Wire.AGENT_TASK_STATUS_AWAITING_INPUT
    val statusColor = when (task.status) {
        Wire.AGENT_TASK_STATUS_AWAITING_APPROVAL,
        Wire.AGENT_TASK_STATUS_AWAITING_INPUT,
        -> n4.warning
        Wire.AGENT_TASK_STATUS_RUNNING -> n4.stageAccent
        Wire.AGENT_TASK_STATUS_DONE -> n4.success
        Wire.AGENT_TASK_STATUS_ERROR -> n4.stageDanger
        else -> n4.stageMuted
    }
    val statusLabel = when (task.status) {
        Wire.AGENT_TASK_STATUS_AWAITING_APPROVAL -> stringResource(R.string.agent_tasks_status_approval)
        Wire.AGENT_TASK_STATUS_AWAITING_INPUT -> stringResource(R.string.agent_tasks_status_input)
        Wire.AGENT_TASK_STATUS_RUNNING -> stringResource(R.string.agent_tasks_status_running)
        Wire.AGENT_TASK_STATUS_DONE -> if (task.changedFiles > 0) {
            stringResource(R.string.agent_tasks_status_done_files, task.changedFiles)
        } else {
            stringResource(R.string.agent_tasks_status_done)
        }
        Wire.AGENT_TASK_STATUS_ERROR -> stringResource(R.string.agent_tasks_status_error)
        else -> stringResource(R.string.agent_tasks_status_cancelled)
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageSurface, shape)
            .border(1.dp, if (isActive) n4.stageAccent else n4.stageBorder, shape)
            .clickable(role = Role.Button, onClick = onSelect)
            .padding(N4TokensGen.SpaceS2),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = task.agentName.ifBlank { task.agentId },
                color = n4.stageText,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
            )
            DesignStatusPill(
                text = statusLabel,
                foregroundColor = statusColor,
                backgroundColor = statusColor.copy(alpha = 0.16f),
                dot = false,
            )
        }
        val cleanTitle = sanitizeAgentConversationTitle(task.title)
        if (cleanTitle.isNotBlank()) {
            Text(
                text = cleanTitle,
                color = n4.stageText,
                fontSize = N4TokensGen.TextSm,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = shortPathLabel(task.cwd),
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                fontFamily = FontFamily.Monospace,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                if (isRunning) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = stringResource(R.string.agent_tasks_cancel),
                        tint = n4.stageDanger,
                        modifier = Modifier.size(18.dp).clickable(role = Role.Button, onClick = onCancel),
                    )
                } else {
                    Icon(
                        imageVector = Icons.Outlined.DeleteOutline,
                        contentDescription = stringResource(R.string.agent_tasks_delete),
                        tint = n4.stageMuted,
                        modifier = Modifier.size(18.dp).clickable(role = Role.Button, onClick = onDelete),
                    )
                }
            }
        }
    }
}
