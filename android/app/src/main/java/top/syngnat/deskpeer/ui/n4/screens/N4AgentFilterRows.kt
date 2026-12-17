package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentArchiveFilterRow(
    archiveFilter: String,
    onSelectArchiveFilter: (String) -> Unit,
    hideEmptyWorkspaces: Boolean,
    onToggleHideEmpty: () -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            listOf(
                "active" to stringResource(R.string.agent_history_filter_active),
                "archived" to stringResource(R.string.agent_history_filter_archived),
                "all" to stringResource(R.string.agent_history_filter_all),
            ).forEach { (value, label) ->
                N4HubFilterChip(
                    label = label,
                    active = archiveFilter.equals(value, ignoreCase = true),
                    role = Role.Button,
                    onClick = { onSelectArchiveFilter(value) },
                )
            }
        }
        val emptyLabel = stringResource(
            if (hideEmptyWorkspaces) {
                R.string.agent_show_empty_workspaces
            } else {
                R.string.agent_hide_empty_workspaces
            },
        )
        N4HubFilterChip(
            label = emptyLabel,
            active = hideEmptyWorkspaces,
            role = Role.Switch,
            onClick = onToggleHideEmpty,
        )
    }
}

@Composable
internal fun N4AgentWorkspaceEmptyState(
    hasActiveFilters: Boolean,
    onResetFilters: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    Column(
        modifier = Modifier.padding(vertical = 24.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text(
            text = stringResource(
                if (hasActiveFilters) R.string.agent_no_matching_workspaces else R.string.agent_workspace_empty_hub,
            ),
            color = n4.stageMuted,
            fontSize = N4TokensGen.TextSm,
        )
        if (hasActiveFilters) {
            val resetShape = RoundedCornerShape(N4TokensGen.RadiusPill)
            Text(
                text = stringResource(R.string.agent_reset_filters),
                color = n4.stageAccent,
                fontSize = N4TokensGen.TextSm,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier
                    .clip(resetShape)
                    .background(n4.stageRaised, resetShape)
                    .border(1.dp, n4.stageBorder, resetShape)
                    .clickable(role = Role.Button, onClick = onResetFilters)
                    .padding(horizontal = 12.dp, vertical = 7.dp),
            )
        }
    }
}

@Composable
private fun N4HubFilterChip(
    label: String,
    active: Boolean,
    role: Role,
    onClick: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusPill)
    Text(
        text = label,
        color = if (active) n4.stageAccentText else n4.stageMuted,
        fontSize = N4TokensGen.TextXs,
        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
        modifier = Modifier
            .clip(shape)
            .background(if (active) n4.stageAccent else n4.stageRaised, shape)
            .border(1.dp, if (active) n4.stageAccent else n4.stageBorder, shape)
            .clickable(role = role, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 5.dp),
    )
}
