package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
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
import top.syngnat.deskpeer.ui.design.components.SegmentItem
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun N4AgentManageSheet(
    state: AgentSessionState,
    onToggleAgent: (String, Boolean) -> Unit,
    onAddCustom: (String, String, String, String) -> Unit,
    onRemoveCustom: (String) -> Unit,
    onSetExternalGuest: (Boolean) -> Unit,
    onRedetect: () -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    var showAddForm by rememberSaveable { mutableStateOf(false) }
    var draftName by rememberSaveable { mutableStateOf("") }
    var draftBinary by rememberSaveable { mutableStateOf("") }
    var draftArgs by rememberSaveable { mutableStateOf("") }
    var draftModeIdx by rememberSaveable { mutableIntStateOf(0) }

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
                    text = stringResource(R.string.agent_manage_title),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextLg,
                    fontWeight = FontWeight.Bold,
                    modifier = Modifier.weight(1f),
                )
                DesignButton(
                    label = stringResource(R.string.agent_manage_redetect),
                    onClick = onRedetect,
                    disabled = state.manageBusy,
                    icon = Icons.Outlined.Refresh,
                    variant = DesignButtonVariant.Secondary,
                )
            }

            state.manageError?.takeIf { it.isNotBlank() }?.let { err ->
                Text(text = err, color = n4.danger, fontSize = N4TokensGen.TextXs)
            }
            if (state.manageStatus.isNotBlank()) {
                Text(text = state.manageStatus, color = n4.success, fontSize = N4TokensGen.TextXs)
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = stringResource(R.string.agent_manage_external_guest),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextSm,
                    modifier = Modifier.weight(1f),
                )
                Switch(
                    checked = state.allowExternalGuest,
                    enabled = !state.manageBusy,
                    onCheckedChange = onSetExternalGuest,
                )
            }

            HorizontalDivider(color = n4.divider)

            LazyColumn(
                modifier = Modifier.fillMaxWidth().heightIn(max = 260.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                items(state.agents, key = { it.id }) { agent ->
                    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(shape)
                            .background(n4.raisedStart, shape)
                            .border(1.dp, n4.divider, shape)
                            .padding(horizontal = 10.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Text(
                                    text = agent.name.ifBlank { agent.id },
                                    color = n4.textPrimary,
                                    fontSize = N4TokensGen.TextSm,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                if (agent.available) {
                                    DesignStatusPill(
                                        text = agent.version.ifBlank { stringResource(R.string.agent_badge_available) },
                                        foregroundColor = n4.success,
                                        backgroundColor = n4.successSoft,
                                        dot = false,
                                    )
                                } else {
                                    DesignStatusPill(
                                        text = stringResource(R.string.agent_badge_unavailable),
                                        foregroundColor = n4.textMuted,
                                        backgroundColor = n4.grooveStart,
                                        dot = false,
                                    )
                                }
                                if (agent.supportsAcp) {
                                    DesignStatusPill(
                                        text = stringResource(R.string.agent_manage_mode_acp),
                                        foregroundColor = n4.focusRing,
                                        backgroundColor = n4.grooveStart,
                                        dot = false,
                                    )
                                }
                            }
                            if (agent.binaryPath.isNotBlank()) {
                                Text(
                                    text = agent.binaryPath,
                                    color = n4.textMuted,
                                    fontSize = N4TokensGen.TextXs,
                                    fontFamily = FontFamily.Monospace,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                        if (agent.custom) {
                            IconButton(
                                onClick = { onRemoveCustom(agent.id) },
                                enabled = !state.manageBusy,
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.DeleteOutline,
                                    contentDescription = stringResource(R.string.agent_manage_remove),
                                    tint = n4.danger,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                        }
                        Switch(
                            checked = !agent.disabled,
                            enabled = !state.manageBusy && (agent.available || !agent.disabled || agent.custom),
                            onCheckedChange = { on -> onToggleAgent(agent.id, on) },
                        )
                    }
                }
            }

            DesignButton(
                label = stringResource(R.string.agent_manage_add_custom),
                onClick = { showAddForm = !showAddForm },
                icon = Icons.Outlined.Add,
                variant = DesignButtonVariant.Secondary,
            )

            if (showAddForm) {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(
                        value = draftName,
                        onValueChange = { draftName = it },
                        label = { Text(stringResource(R.string.agent_manage_name_label)) },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = draftBinary,
                        onValueChange = { draftBinary = it },
                        label = { Text(stringResource(R.string.agent_manage_binary_label)) },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    DesignSegmented(
                        items = listOf(
                            SegmentItem(label = stringResource(R.string.agent_manage_mode_acp)),
                            SegmentItem(label = stringResource(R.string.agent_manage_mode_prompt)),
                            SegmentItem(label = stringResource(R.string.agent_manage_mode_pty)),
                        ),
                        selectedIndex = draftModeIdx,
                        onSelect = { draftModeIdx = it },
                    )
                    OutlinedTextField(
                        value = draftArgs,
                        onValueChange = { draftArgs = it },
                        label = { Text(stringResource(R.string.agent_manage_args_label)) },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                    DesignButton(
                        label = stringResource(R.string.agent_manage_add_submit),
                        onClick = {
                            val mode = when (draftModeIdx) {
                                0 -> "acp"
                                1 -> "prompt_flag"
                                else -> "pty_only"
                            }
                            onAddCustom(draftName, draftBinary, mode, draftArgs)
                            draftName = ""
                            draftBinary = ""
                            draftArgs = ""
                            showAddForm = false
                        },
                        disabled = state.manageBusy || draftName.isBlank() || draftBinary.isBlank(),
                        modifier = Modifier.fillMaxWidth(),
                        variant = DesignButtonVariant.Primary,
                    )
                }
            }

            Spacer(Modifier.height(N4TokensGen.SpaceS4))
        }
    }
}
