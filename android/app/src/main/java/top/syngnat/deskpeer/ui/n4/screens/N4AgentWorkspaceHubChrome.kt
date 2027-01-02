package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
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
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentWorkspaceHubTopBar(
    agentState: AgentSessionState,
    searchOpen: Boolean,
    onSelectAgent: (String) -> Unit,
    onToggleSearch: () -> Unit,
    onRefresh: () -> Unit,
    onExit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    var agentMenuOpen by remember { mutableStateOf(false) }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.stageSurface)
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box {
            val pillShape = RoundedCornerShape(N4TokensGen.RadiusPill)
            val agentLabel = agentState.selectedAgent?.name?.ifBlank { agentState.selectedAgentId }
                ?: agentState.selectedAgentId.ifBlank { stringResource(R.string.agent_select_agent) }
            Row(
                modifier = Modifier
                    .clip(pillShape)
                    .background(n4.stageRaised, pillShape)
                    .border(1.dp, n4.stageBorder, pillShape)
                    .clickable(role = Role.Button) { agentMenuOpen = true }
                    .padding(horizontal = 12.dp, vertical = 7.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Box(Modifier.size(7.dp).clip(CircleShape).background(if (agentState.hasSelectableAgent) n4.success else n4.warning))
                Text(
                    text = agentLabel,
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextSm,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Icon(Icons.Outlined.KeyboardArrowDown, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(16.dp))
            }
            DropdownMenu(
                expanded = agentMenuOpen,
                onDismissRequest = { agentMenuOpen = false },
                containerColor = n4.stageSurface,
            ) {
                agentState.agents.filter { it.isSelectable }.forEach { opt ->
                    val selected = opt.id.equals(agentState.selectedAgentId, ignoreCase = true)
                    DropdownMenuItem(
                        text = {
                            Text(
                                text = opt.name.ifBlank { opt.id },
                                color = if (selected) n4.stageAccent else n4.stageText,
                                fontSize = N4TokensGen.TextSm,
                                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                            )
                        },
                        trailingIcon = if (selected) {
                            { Icon(Icons.Outlined.Check, null, tint = n4.stageAccent, modifier = Modifier.size(16.dp)) }
                        } else null,
                        onClick = {
                            agentMenuOpen = false
                            onSelectAgent(opt.id)
                        },
                    )
                }
            }
        }
        Spacer(modifier = Modifier.weight(1f))
        N4AgentTopIconButton(
            icon = if (searchOpen) Icons.Outlined.Close else Icons.Outlined.Search,
            contentDescription = stringResource(R.string.agent_search_projects_placeholder),
            tint = if (searchOpen) n4.stageAccent else n4.stageMuted,
            onClick = onToggleSearch,
        )
        N4AgentTopIconButton(
            icon = Icons.Outlined.Refresh,
            contentDescription = stringResource(R.string.action_refresh),
            tint = n4.stageMuted,
            onClick = onRefresh,
        )
        N4AgentTopIconButton(
            icon = Icons.Outlined.PowerSettingsNew,
            contentDescription = stringResource(R.string.accessibility_disconnect),
            tint = n4.stageDanger,
            onClick = onExit,
        )
    }
    HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
}

@Composable
internal fun N4AgentWorkspaceHubSearchBar(
    searchQuery: String,
    onSearchQueryChange: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val boxShape = RoundedCornerShape(N4TokensGen.RadiusSm)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.stageSurface)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = 8.dp)
            .clip(boxShape)
            .background(n4.stageRaised, boxShape)
            .border(1.dp, n4.stageBorder, boxShape)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(Icons.Outlined.Search, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(16.dp))
        Box(modifier = Modifier.weight(1f)) {
            if (searchQuery.isEmpty()) {
                Text(
                    text = stringResource(R.string.agent_search_projects_placeholder),
                    color = n4.stageMuted,
                    fontSize = N4TokensGen.TextSm,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            BasicTextField(
                value = searchQuery,
                onValueChange = onSearchQueryChange,
                singleLine = true,
                textStyle = TextStyle(color = n4.stageText, fontSize = N4TokensGen.TextSm),
                cursorBrush = SolidColor(n4.stageAccent),
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
    HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
}

@Composable
internal fun N4AgentWorkspaceOriginFilterRow(
    originFilter: String,
    onSelectOrigin: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        listOf(
            "" to stringResource(R.string.agent_history_filter_all),
            "cli" to "CLI",
            "client" to stringResource(R.string.agent_history_source_client),
        ).forEach { (value, label) ->
            val active = originFilter.equals(value, ignoreCase = true)
            val pill = RoundedCornerShape(N4TokensGen.RadiusPill)
            Text(
                text = label,
                color = if (active) n4.stageAccentText else n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier
                    .clip(pill)
                    .background(if (active) n4.stageAccent else n4.stageRaised, pill)
                    .clickable(role = Role.Button) { onSelectOrigin(value) }
                    .padding(horizontal = 10.dp, vertical = 5.dp),
            )
        }
    }
}

@Composable
internal fun N4AgentWorkspaceReturnToChatBar(onBackToChat: () -> Unit) {
    val n4 = LocalN4Palette.current
    HorizontalDivider(color = n4.stageBorder, thickness = 1.dp)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.stageSurface)
            .clickable(role = Role.Button, onClick = onBackToChat)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(
            text = stringResource(R.string.agent_return_to_chat),
            color = n4.stageAccent,
            fontSize = N4TokensGen.TextSm,
            fontWeight = FontWeight.SemiBold,
        )
        Icon(Icons.Outlined.Add, contentDescription = null, tint = n4.stageAccent, modifier = Modifier.size(18.dp))
    }
}
