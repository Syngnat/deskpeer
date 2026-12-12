package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AddComment
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Code
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.ViewAgenda
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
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
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.session.AgentInteractionMode
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.core.session.SessionUiState
import top.syngnat.deskpeer.core.session.shortPathLabel
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
internal fun N4AgentTopBar(
    sessionState: SessionUiState,
    agentState: AgentSessionState,
    isForceTurn: Boolean,
    onOpenPicker: (Int) -> Unit,
    onSwitchMode: (AgentInteractionMode) -> Unit,
    onNewChat: () -> Unit,
    onOpenDiff: () -> Unit,
    onOpenTasks: () -> Unit,
    onOpenCollab: () -> Unit,
    onCycleApprovalPolicy: () -> Unit,
    onEscalate: (String) -> Unit,
    onExit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    var escalateOpen by remember { mutableStateOf(false) }
    val activeTaskCount = agentState.tasks.count {
        it.status == Wire.AGENT_TASK_STATUS_RUNNING || it.status == Wire.AGENT_TASK_STATUS_AWAITING_APPROVAL
    }
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.stageSurface)
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Row(
                modifier = Modifier.weight(1f),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = sessionState.targetName,
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextBase,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                DesignStatusPill(
                    text = stringResource(R.string.agent_mode_badge),
                    foregroundColor = n4.stageAccent,
                    backgroundColor = n4.stageAccent.copy(alpha = 0.16f),
                    dot = false,
                )
            }
            N4AgentTopIconButton(
                icon = Icons.Outlined.ViewAgenda,
                contentDescription = stringResource(R.string.agent_tasks_open_desc),
                tint = if (activeTaskCount > 0) n4.stageAccent else n4.stageMuted,
                onClick = onOpenTasks,
            )
            N4AgentTopIconButton(Icons.Outlined.Code, stringResource(R.string.agent_diff_open_desc), n4.stageMuted, onOpenDiff)
            N4AgentTopIconButton(Icons.Outlined.SwapHoriz, stringResource(R.string.agent_collab_title), n4.stageMuted, onOpenCollab)
            N4AgentTopIconButton(Icons.Outlined.History, stringResource(R.string.agent_open_history_desc), n4.stageMuted) {
                onOpenPicker(2)
            }
            N4AgentTopIconButton(Icons.Outlined.AddComment, stringResource(R.string.agent_new_chat), n4.stageMuted, onNewChat)
            Box {
                N4AgentTopIconButton(Icons.Outlined.MoreVert, stringResource(R.string.agent_escalate_desc), n4.stageMuted) {
                    escalateOpen = true
                }
                DropdownMenu(
                    expanded = escalateOpen,
                    onDismissRequest = { escalateOpen = false },
                    containerColor = n4.stageSurface,
                ) {
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.agent_escalate_desktop), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                        leadingIcon = { Icon(Icons.Outlined.Computer, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                        onClick = { escalateOpen = false; onEscalate(SessionKind.DESKTOP) },
                    )
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.agent_escalate_files), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                        leadingIcon = { Icon(Icons.Outlined.Folder, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                        onClick = { escalateOpen = false; onEscalate(SessionKind.FILES) },
                    )
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.agent_escalate_shell), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                        leadingIcon = { Icon(Icons.Outlined.Terminal, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                        onClick = { escalateOpen = false; onEscalate(SessionKind.SHELL) },
                    )
                }
            }
            N4AgentTopIconButton(Icons.Outlined.PowerSettingsNew, stringResource(R.string.accessibility_disconnect), n4.stageDanger, onExit)
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            val agentTitle = agentState.selectedAgent?.name?.ifBlank { agentState.selectedAgentId }
                ?: agentState.selectedAgentId.ifBlank { stringResource(R.string.agent_select_agent) }
            val cwdShort = shortPathLabel(agentState.selectedCwd).ifBlank { stringResource(R.string.agent_select_workspace) }
            val agentWarn = agentState.catalogLoaded && !agentState.hasSelectableAgent
            val workspaceWarn = agentState.catalogLoaded && agentState.selectedCwd.isBlank()

            N4AgentPickerChip(
                icon = Icons.Outlined.Terminal,
                label = agentTitle,
                contentDesc = stringResource(R.string.agent_open_agents_desc),
                warn = agentWarn,
                modifier = Modifier.weight(0.42f),
                onClick = { onOpenPicker(0) },
            )
            N4AgentPickerChip(
                icon = Icons.Outlined.FolderOpen,
                label = cwdShort,
                contentDesc = stringResource(R.string.agent_open_workspace_desc),
                warn = workspaceWarn,
                modifier = Modifier.weight(0.48f),
                onClick = { onOpenPicker(1) },
            )
            N4AgentPolicyChip(
                policy = agentState.approvalPolicy,
                onClick = onCycleApprovalPolicy,
            )
            N4AgentModeToggle(
                mode = agentState.interactionMode,
                supportsStream = agentState.supportsStream,
                supportsPty = agentState.supportsPty,
                hasWorkspace = agentState.selectedCwd.isNotBlank(),
                onSelect = onSwitchMode,
            )
        }
    }
}

@Composable
private fun N4AgentPolicyChip(
    policy: String,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val (labelRes, tint) = when (policy) {
        Wire.AGENT_APPROVAL_POLICY_SAFE_AUTO -> R.string.agent_policy_safe_auto to n4.success
        Wire.AGENT_APPROVAL_POLICY_STRICT -> R.string.agent_policy_strict to n4.stageDanger
        else -> R.string.agent_policy_balanced to n4.stageAccent
    }
    Row(
        modifier = Modifier
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 6.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        Icon(Icons.Outlined.Shield, contentDescription = null, tint = tint, modifier = Modifier.size(13.dp))
        Text(
            text = stringResource(labelRes),
            color = n4.stageText,
            fontSize = N4TokensGen.TextXs,
            maxLines = 1,
        )
    }
}

@Composable
private fun N4AgentPickerChip(
    icon: ImageVector,
    label: String,
    contentDesc: String,
    warn: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val chipShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Row(
        modifier = modifier
            .clip(chipShape)
            .background(n4.stageRaised, chipShape)
            .border(1.dp, if (warn) n4.warning else n4.stageBorder, chipShape)
            .clickable(role = Role.Button, onClick = onClick)
            .semantics { contentDescription = contentDesc }
            .padding(horizontal = 8.dp, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Icon(icon, contentDescription = null, tint = if (warn) n4.warning else n4.stageAccent, modifier = Modifier.size(14.dp))
        Text(
            text = label,
            color = if (warn) n4.warning else n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontFamily = FontFamily.Monospace,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Icon(Icons.Outlined.KeyboardArrowDown, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(15.dp))
    }
}

@Composable
private fun N4AgentModeToggle(
    mode: AgentInteractionMode,
    supportsStream: Boolean,
    supportsPty: Boolean,
    hasWorkspace: Boolean,
    onSelect: (AgentInteractionMode) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val outer = RoundedCornerShape(N4TokensGen.RadiusSm)
    val pill = RoundedCornerShape(N4TokensGen.RadiusXs)
    Row(
        modifier = Modifier
            .clip(outer)
            .background(n4.stageBg, outer)
            .border(1.dp, n4.stageBorder, outer)
            .padding(2.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        val chatSelected = mode == AgentInteractionMode.CHAT
        Text(
            text = stringResource(R.string.agent_tab_chat),
            color = when {
                chatSelected -> n4.stageAccentText
                supportsStream -> n4.stageText
                else -> n4.stageMuted.copy(alpha = 0.45f)
            },
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            modifier = Modifier
                .clip(pill)
                .background(if (chatSelected) n4.stageAccent else Color.Transparent, pill)
                .clickable(enabled = supportsStream, role = Role.Tab) { onSelect(AgentInteractionMode.CHAT) }
                .padding(horizontal = 9.dp, vertical = 5.dp),
        )
        val ptySelected = mode == AgentInteractionMode.PTY
        val ptyAvailable = supportsPty && hasWorkspace
        Text(
            text = stringResource(R.string.agent_tab_terminal),
            color = when {
                ptySelected -> n4.stageAccentText
                ptyAvailable -> n4.stageText
                else -> n4.stageMuted.copy(alpha = 0.45f)
            },
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            modifier = Modifier
                .clip(pill)
                .background(if (ptySelected) n4.stageAccent else Color.Transparent, pill)
                .clickable(enabled = supportsPty, role = Role.Tab) { onSelect(AgentInteractionMode.PTY) }
                .padding(horizontal = 9.dp, vertical = 5.dp),
        )
    }
}

@Composable
private fun N4AgentTopIconButton(
    icon: ImageVector,
    contentDescription: String,
    tint: Color,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Box(
        modifier = Modifier
            .size(34.dp)
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .clickable(role = Role.Button, onClick = onClick)
            .semantics { this.contentDescription = contentDescription },
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(17.dp))
    }
}

@Composable
internal fun N4AgentBannerRow(
    text: String,
    icon: ImageVector,
    tint: Color,
    bg: Color,
    dismissible: Boolean,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(bg)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(15.dp))
        Text(
            text = text,
            color = if (tint == n4.stageDanger) n4.stageDanger else n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.Medium,
            modifier = Modifier.weight(1f),
        )
        if (dismissible) {
            Icon(
                imageVector = Icons.Outlined.Close,
                contentDescription = stringResource(R.string.agent_dismiss_error),
                tint = n4.stageMuted,
                modifier = Modifier.size(16.dp),
            )
        }
    }
}
