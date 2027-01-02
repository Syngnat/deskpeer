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
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.AddComment
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Code
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.FolderOff
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material.icons.outlined.ViewAgenda
import androidx.compose.material.icons.outlined.Workspaces
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.model.Wire
import top.syngnat.deskpeer.core.session.AgentInteractionMode
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.core.session.currentAgentConversationTitle
import top.syngnat.deskpeer.core.session.currentAgentTopBarSubtitle
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentTopBar(
    agentState: AgentSessionState,
    onBackToWorkspaces: () -> Unit,
    onSwitchMode: (AgentInteractionMode) -> Unit,
    onNewChat: () -> Unit,
    onOpenDiff: () -> Unit,
    onOpenTasks: () -> Unit,
    onOpenCollab: () -> Unit,
    onOpenUpgradeSheet: (String) -> Unit = {},
    onExportMarkdown: () -> Unit = {},
    onCycleApprovalPolicy: () -> Unit,
    onEscalate: (String) -> Unit,
    onExit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    var moreOpen by remember { mutableStateOf(false) }
    val title = remember(agentState.conversationId, agentState.history, agentState.messages, agentState.selectedCwd) {
        currentAgentConversationTitle(agentState)
    }.ifBlank {
        agentState.selectedAgent?.name?.ifBlank { agentState.selectedAgentId }
            ?: stringResource(R.string.session_kind_agent)
    }
    val subtitle = remember(agentState.selectedAgent, agentState.selectedAgentId, agentState.selectedCwd, agentState.conversationId, agentState.history, agentState.messages) {
        currentAgentTopBarSubtitle(agentState)
    }
    val inPty = agentState.interactionMode == AgentInteractionMode.PTY
    val policyLabelRes = when (agentState.approvalPolicy) {
        Wire.AGENT_APPROVAL_POLICY_SAFE_AUTO -> R.string.agent_policy_safe_auto
        Wire.AGENT_APPROVAL_POLICY_STRICT -> R.string.agent_policy_strict
        else -> R.string.agent_policy_balanced
    }

    // AGY mobile single-row conversation header: ← | Title | ⋮ | Terminal | + New Chat
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.stageSurface)
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
            .padding(horizontal = N4TokensGen.SpaceS2, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        N4AgentTopIconButton(
            icon = Icons.AutoMirrored.Outlined.ArrowBack,
            contentDescription = stringResource(R.string.agent_back_to_workspaces_desc),
            tint = n4.stageText,
            onClick = onBackToWorkspaces,
        )
        Column(
            modifier = Modifier
                .weight(1f)
                .clickable(role = Role.Button, onClick = onBackToWorkspaces)
                .padding(horizontal = 4.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(1.dp),
        ) {
            Text(
                text = title,
                color = n4.stageText,
                fontSize = N4TokensGen.TextBase,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (subtitle.isNotBlank()) {
                Text(
                    text = subtitle,
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextXs,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Box {
            N4AgentTopIconButton(
                icon = Icons.Outlined.MoreVert,
                contentDescription = stringResource(R.string.agent_more_actions_desc),
                tint = n4.stageMuted,
                onClick = { moreOpen = true },
            )
            DropdownMenu(
                expanded = moreOpen,
                onDismissRequest = { moreOpen = false },
                containerColor = n4.stageSurface,
            ) {
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.agent_diff_open_desc), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.Code, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onOpenDiff() },
                )
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.agent_tasks_open_desc), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.ViewAgenda, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onOpenTasks() },
                )
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.agent_collab_title), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.SwapHoriz, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onOpenCollab() },
                )
                if (agentState.canManageAgents) {
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.agent_manage_menu), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                        leadingIcon = { Icon(Icons.Outlined.Tune, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                        onClick = { moreOpen = false; onOpenUpgradeSheet("manage") },
                    )
                }
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.agent_arena_menu), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.Workspaces, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onOpenUpgradeSheet("arena") },
                )
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.agent_crew_menu), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.Workspaces, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onOpenUpgradeSheet("crew") },
                )
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.agent_context_menu), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.Info, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onOpenUpgradeSheet("context") },
                )
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.agent_export_markdown), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.ContentCopy, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onExportMarkdown() },
                )
                DropdownMenuItem(
                    text = { Text(stringResource(policyLabelRes), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.Shield, null, tint = n4.stageAccent, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onCycleApprovalPolicy() },
                )
                HorizontalDivider(color = n4.stageBorder)
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.agent_escalate_desktop), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.Computer, null, tint = n4.stageMuted, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onEscalate(SessionKind.DESKTOP) },
                )
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.agent_escalate_files), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.Folder, null, tint = n4.stageMuted, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onEscalate(SessionKind.FILES) },
                )
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.agent_escalate_shell), color = n4.stageText, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.Terminal, null, tint = n4.stageMuted, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onEscalate(SessionKind.SHELL) },
                )
                HorizontalDivider(color = n4.stageBorder)
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.accessibility_disconnect), color = n4.stageDanger, fontSize = N4TokensGen.TextSm) },
                    leadingIcon = { Icon(Icons.Outlined.PowerSettingsNew, null, tint = n4.stageDanger, modifier = Modifier.size(18.dp)) },
                    onClick = { moreOpen = false; onExit() },
                )
            }
        }
        if (agentState.supportsPty || inPty) {
            N4AgentTopIconButton(
                icon = if (inPty) Icons.Outlined.ChatBubbleOutline else Icons.Outlined.Terminal,
                contentDescription = stringResource(R.string.agent_toggle_terminal_desc),
                tint = if (inPty) n4.stageAccent else n4.stageMuted,
                onClick = {
                    onSwitchMode(if (inPty) AgentInteractionMode.CHAT else AgentInteractionMode.PTY)
                },
            )
        }
        N4AgentTopIconButton(
            icon = Icons.Outlined.AddComment,
            contentDescription = stringResource(R.string.agent_new_chat),
            tint = n4.stageMuted,
            onClick = onNewChat,
        )
    }
}

@Composable
internal fun N4AgentTopIconButton(
    icon: ImageVector,
    contentDescription: String,
    tint: Color,
    onClick: () -> Unit,
) {
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Box(
        modifier = Modifier
            .size(36.dp)
            .clip(shape)
            .clickable(role = Role.Button, onClick = onClick)
            .semantics { this.contentDescription = contentDescription },
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(20.dp))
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

@Composable
internal fun N4AgentSessionBanners(
    reconnectingStatus: String? = null,
    warning: String?,
    agentState: AgentSessionState,
    onClearWarning: () -> Unit,
    onOpenPickerTab: (Int) -> Unit,
    onClearAgentError: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    reconnectingStatus?.takeIf { it.isNotBlank() }?.let { reconnText ->
        N4AgentBannerRow(
            text = reconnText,
            icon = Icons.Outlined.Refresh,
            tint = n4.stageAccent,
            bg = n4.stageAccent.copy(alpha = 0.16f),
            dismissible = false,
            onClick = {},
        )
        HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
    }
    warning?.takeIf { it.isNotBlank() }?.let { warnText ->
        N4AgentBannerRow(
            text = warnText,
            icon = Icons.Outlined.ErrorOutline,
            tint = n4.warning,
            bg = n4.warning.copy(alpha = 0.16f),
            dismissible = true,
            onClick = onClearWarning,
        )
        HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
    }
    if (agentState.catalogLoaded && agentState.allowedRoots.isEmpty()) {
        N4AgentBannerRow(
            text = stringResource(R.string.agent_no_roots_banner),
            icon = Icons.Outlined.FolderOff,
            tint = n4.warning,
            bg = n4.warning.copy(alpha = 0.16f),
            dismissible = false,
            onClick = { onOpenPickerTab(1) },
        )
        HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
    } else if (agentState.catalogLoaded && agentState.agents.isNotEmpty() && !agentState.hasSelectableAgent) {
        N4AgentBannerRow(
            text = stringResource(R.string.agent_no_selectable_agent_banner),
            icon = Icons.Outlined.ErrorOutline,
            tint = n4.warning,
            bg = n4.warning.copy(alpha = 0.16f),
            dismissible = false,
            onClick = { onOpenPickerTab(0) },
        )
        HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
    }
    val lastCardError = if (agentState.interactionMode == AgentInteractionMode.CHAT) agentState.messages.lastOrNull()?.error else null
    agentState.error?.takeIf { it.isNotBlank() && it != lastCardError }?.let { errText ->
        N4AgentBannerRow(
            text = errText,
            icon = Icons.Outlined.ErrorOutline,
            tint = n4.stageDanger,
            bg = n4.stageDanger.copy(alpha = 0.16f),
            dismissible = true,
            onClick = onClearAgentError,
        )
        HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
    }
}
