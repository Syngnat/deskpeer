package top.syngnat.deskpeer.ui.n4.screens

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
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.AppViewModel
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant

@Composable
internal fun N4AgentQueueBarBinding(
    viewModel: AppViewModel,
    state: AgentSessionState,
    prompt: String,
    onClearPrompt: () -> Unit,
) {
    N4AgentQueueAndSteerStrip(
        state = state,
        prompt = prompt,
        onEnqueue = { if (viewModel.enqueueAgentPrompt(prompt)) onClearPrompt() },
        onSteer = { if (viewModel.steerAgentPrompt(prompt)) onClearPrompt() },
        onSendNow = {
            if (viewModel.sendAgentPromptNow(prompt)) {
                if (prompt.isNotBlank()) onClearPrompt()
            }
        },
        onRemoveQueued = viewModel::removeQueuedAgentPrompt,
        onClearQueue = viewModel::clearQueuedAgentPrompts,
    )
}

@Composable
internal fun N4AgentQueueAndSteerStrip(
    state: AgentSessionState,
    prompt: String,
    onEnqueue: () -> Unit,
    onSteer: () -> Unit,
    onSendNow: () -> Unit = {},
    onRemoveQueued: (Int) -> Unit,
    onClearQueue: () -> Unit,
) {
    val showRunningActions = state.isRunning && prompt.isNotBlank()
    val showExternalRunning = state.externalInProgress && !state.isRunning
    if (!showExternalRunning && state.pendingSteerPrompt.isBlank() && state.queuedPrompts.isEmpty() && !showRunningActions) {
        return
    }
    val n4 = LocalN4Palette.current
    val chipShape = RoundedCornerShape(N4TokensGen.RadiusPill)

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        if (showExternalRunning) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = stringResource(R.string.agent_external_cli_running_banner),
                    color = n4.warning,
                    fontSize = N4TokensGen.TextXs,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (prompt.isNotBlank() || state.queuedPrompts.isNotEmpty()) {
                    Text(
                        text = stringResource(R.string.agent_queue_send_now),
                        color = n4.warning,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier
                            .clip(chipShape)
                            .background(n4.warning.copy(alpha = 0.16f), chipShape)
                            .border(1.dp, n4.warning.copy(alpha = 0.5f), chipShape)
                            .clickable(role = Role.Button, onClick = onSendNow)
                            .padding(horizontal = 10.dp, vertical = 5.dp),
                    )
                }
            }
        }
        if (state.pendingSteerPrompt.isNotBlank()) {
            Text(
                text = "${stringResource(R.string.agent_queue_steering_status)} ${state.pendingSteerPrompt}",
                color = n4.warning,
                fontSize = N4TokensGen.TextXs,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (state.queuedPrompts.isNotEmpty()) {
            val boxShape = RoundedCornerShape(N4TokensGen.RadiusSm)
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(boxShape)
                    .background(n4.stageSurface, boxShape)
                    .border(1.dp, n4.stageBorder, boxShape)
                    .padding(horizontal = 8.dp, vertical = 6.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = stringResource(R.string.agent_queue_title, state.queuedPrompts.size),
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = stringResource(R.string.agent_queue_clear),
                        color = n4.stageAccent,
                        fontSize = N4TokensGen.TextXs,
                        modifier = Modifier.clickable(role = Role.Button, onClick = onClearQueue),
                    )
                }
                state.queuedPrompts.forEachIndexed { idx, item ->
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = "${idx + 1}. $item",
                            color = n4.stageText,
                            fontSize = N4TokensGen.TextXs,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        Icon(
                            imageVector = Icons.Outlined.Close,
                            contentDescription = null,
                            tint = n4.stageMuted,
                            modifier = Modifier
                                .size(14.dp)
                                .clickable(role = Role.Button) { onRemoveQueued(idx) },
                        )
                    }
                }
            }
        }

        if (showRunningActions) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = stringResource(R.string.agent_queue_add),
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.Medium,
                    modifier = Modifier
                        .clip(chipShape)
                        .background(n4.stageRaised, chipShape)
                        .border(1.dp, n4.stageBorder, chipShape)
                        .clickable(role = Role.Button, onClick = onEnqueue)
                        .padding(horizontal = 10.dp, vertical = 5.dp),
                )
                Text(
                    text = stringResource(R.string.agent_queue_steer),
                    color = n4.warning,
                    fontSize = N4TokensGen.TextXs,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier
                        .clip(chipShape)
                        .background(n4.warning.copy(alpha = 0.16f), chipShape)
                        .border(1.dp, n4.warning.copy(alpha = 0.5f), chipShape)
                        .clickable(role = Role.Button, onClick = onSteer)
                        .padding(horizontal = 10.dp, vertical = 5.dp),
                )
            }
        }
    }
}

@Composable
internal fun N4AgentGitActionsPanel(
    state: AgentSessionState,
    onStageAll: () -> Unit,
    onUnstageAll: () -> Unit,
    onCommit: (String) -> Unit,
    onCheckoutBranch: (String, Boolean) -> Unit,
) {
    val n4 = LocalN4Palette.current
    var commitMsg by rememberSaveable { mutableStateOf("") }
    var branchName by rememberSaveable { mutableStateOf("") }
    val stagedCount = state.gitStatus?.stagedFiles?.size ?: 0
    val boxShape = RoundedCornerShape(N4TokensGen.RadiusSm)

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(boxShape)
            .background(n4.stageSurface, boxShape)
            .border(1.dp, n4.stageBorder, boxShape)
            .padding(10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = "${stringResource(R.string.agent_git_actions_title)} · ${stringResource(R.string.agent_git_staged_count, stagedCount)}",
                color = n4.stageText,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                DesignButton(
                    label = stringResource(R.string.agent_git_stage_all),
                    onClick = onStageAll,
                    disabled = state.gitActionBusy,
                    variant = DesignButtonVariant.Secondary,
                )
                DesignButton(
                    label = stringResource(R.string.agent_git_unstage_all),
                    onClick = onUnstageAll,
                    disabled = state.gitActionBusy,
                    variant = DesignButtonVariant.Secondary,
                )
            }
        }
        if (state.gitActionNotice.isNotBlank()) {
            Text(text = localizeAgentGitNoticeUi(state.gitActionNotice), color = n4.success, fontSize = N4TokensGen.TextXs)
        }
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            OutlinedTextField(
                value = commitMsg,
                onValueChange = { commitMsg = it },
                placeholder = { Text(stringResource(R.string.agent_git_commit_placeholder), fontSize = N4TokensGen.TextXs) },
                singleLine = true,
                modifier = Modifier.weight(1f),
            )
            DesignButton(
                label = stringResource(R.string.agent_git_commit_submit),
                onClick = {
                    onCommit(commitMsg)
                    commitMsg = ""
                },
                disabled = state.gitActionBusy || commitMsg.isBlank(),
                variant = DesignButtonVariant.Primary,
            )
        }
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            OutlinedTextField(
                value = branchName,
                onValueChange = { branchName = it },
                placeholder = { Text(stringResource(R.string.agent_git_branch_placeholder), fontSize = N4TokensGen.TextXs) },
                singleLine = true,
                modifier = Modifier.weight(1f),
            )
            DesignButton(
                label = stringResource(R.string.agent_git_branch_switch),
                onClick = {
                    onCheckoutBranch(branchName, false)
                    branchName = ""
                },
                disabled = state.gitActionBusy || branchName.isBlank(),
                variant = DesignButtonVariant.Secondary,
            )
            DesignButton(
                label = stringResource(R.string.agent_git_branch_create),
                onClick = {
                    onCheckoutBranch(branchName, true)
                    branchName = ""
                },
                disabled = state.gitActionBusy || branchName.isBlank(),
                variant = DesignButtonVariant.Secondary,
            )
        }
    }
}
