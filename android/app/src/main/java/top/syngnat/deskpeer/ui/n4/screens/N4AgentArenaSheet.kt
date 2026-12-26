package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun N4AgentArenaSheet(
    state: AgentSessionState,
    onLaunchArena: (List<String>, String) -> Unit,
    onRefreshWorktrees: () -> Unit,
    onApplyWorktree: (String) -> Unit,
    onRemoveWorktree: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val selectable = remember(state.agents) { state.agents.filter { it.isSelectable } }
    val selectedIds = remember(selectable) {
        mutableStateListOf<String>().apply {
            selectable.take(2).forEach { add(it.id) }
        }
    }
    var arenaPrompt by rememberSaveable { mutableStateOf("") }

    LaunchedEffect(Unit) {
        onRefreshWorktrees()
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
            Text(
                text = stringResource(R.string.agent_arena_title),
                color = n4.textPrimary,
                fontSize = N4TokensGen.TextLg,
                fontWeight = FontWeight.Bold,
            )
            Text(
                text = stringResource(R.string.agent_arena_subtitle),
                color = n4.textMuted,
                fontSize = N4TokensGen.TextXs,
            )

            state.arenaError?.takeIf { it.isNotBlank() }?.let { err ->
                Text(text = err, color = n4.danger, fontSize = N4TokensGen.TextXs)
            }

            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                selectable.forEach { agent ->
                    val checked = agent.id in selectedIds
                    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(shape)
                            .background(if (checked) n4.grooveStart else n4.raisedStart, shape)
                            .border(1.dp, if (checked) n4.focusRing else n4.divider, shape)
                            .clickable {
                                if (checked) {
                                    selectedIds.remove(agent.id)
                                } else if (selectedIds.size < 4) {
                                    selectedIds.add(agent.id)
                                }
                            }
                            .padding(horizontal = 8.dp, vertical = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Checkbox(
                            checked = checked,
                            onCheckedChange = { on ->
                                if (!on) selectedIds.remove(agent.id)
                                else if (selectedIds.size < 4 && agent.id !in selectedIds) selectedIds.add(agent.id)
                            },
                        )
                        Text(
                            text = agent.name.ifBlank { agent.id },
                            color = n4.textPrimary,
                            fontSize = N4TokensGen.TextSm,
                            fontWeight = FontWeight.Medium,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }

            OutlinedTextField(
                value = arenaPrompt,
                onValueChange = { arenaPrompt = it },
                placeholder = { Text(stringResource(R.string.agent_arena_prompt_placeholder)) },
                maxLines = 3,
                modifier = Modifier.fillMaxWidth(),
            )

            DesignButton(
                label = stringResource(R.string.agent_arena_launch),
                onClick = { onLaunchArena(selectedIds.toList(), arenaPrompt) },
                disabled = state.arenaRunning || selectedIds.size < 2 || arenaPrompt.isBlank(),
                modifier = Modifier.fillMaxWidth(),
                variant = DesignButtonVariant.Primary,
            )

            if (state.arenaEntries.isNotEmpty()) {
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    state.arenaEntries.forEach { entry ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text(
                                text = entry.agentName.ifBlank { entry.agentId },
                                color = n4.textPrimary,
                                fontSize = N4TokensGen.TextXs,
                                fontWeight = FontWeight.SemiBold,
                            )
                            DesignStatusPill(
                                text = entry.error.ifBlank { entry.status.ifBlank { entry.branch } },
                                foregroundColor = if (entry.error.isNotBlank()) n4.danger else n4.success,
                                backgroundColor = if (entry.error.isNotBlank()) n4.dangerSoft else n4.successSoft,
                                dot = false,
                            )
                        }
                    }
                }
            }

            HorizontalDivider(color = n4.divider)

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = stringResource(R.string.agent_arena_worktrees_title),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextSm,
                    fontWeight = FontWeight.SemiBold,
                )
                IconButton(onClick = onRefreshWorktrees, enabled = !state.worktreesLoading) {
                    Icon(Icons.Outlined.Refresh, contentDescription = null, tint = n4.textMuted, modifier = Modifier.size(18.dp))
                }
            }

            if (state.worktrees.isEmpty()) {
                Text(
                    text = stringResource(R.string.agent_arena_empty_worktrees),
                    color = n4.textMuted,
                    fontSize = N4TokensGen.TextXs,
                )
            } else {
                LazyColumn(
                    modifier = Modifier.fillMaxWidth().heightIn(max = 200.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    items(state.worktrees, key = { it.path }) { wt ->
                        val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(shape)
                                .background(n4.raisedStart, shape)
                                .border(1.dp, n4.divider, shape)
                                .padding(10.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = wt.branch.ifBlank { wt.id },
                                    color = n4.textPrimary,
                                    fontSize = N4TokensGen.TextXs,
                                    fontFamily = FontFamily.Monospace,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                Text(
                                    text = "+${wt.additions} -${wt.deletions}",
                                    color = n4.textMuted,
                                    fontSize = N4TokensGen.TextXs,
                                    fontFamily = FontFamily.Monospace,
                                )
                            }
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                DesignButton(
                                    label = stringResource(R.string.agent_arena_apply),
                                    onClick = { onApplyWorktree(wt.path) },
                                    disabled = state.worktreeActionBusy,
                                    variant = DesignButtonVariant.Primary,
                                )
                                DesignButton(
                                    label = stringResource(R.string.agent_arena_remove),
                                    onClick = { onRemoveWorktree(wt.path) },
                                    disabled = state.worktreeActionBusy,
                                    variant = DesignButtonVariant.Secondary,
                                )
                            }
                        }
                    }
                }
            }

            Spacer(Modifier.height(N4TokensGen.SpaceS4))
        }
    }
}
