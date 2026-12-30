package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.animation.AnimatedVisibility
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
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.AgentToolCategory
import top.syngnat.deskpeer.core.session.AgentToolGroup
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentToolGroupCard(
    group: AgentToolGroup,
    onCopyText: (String) -> Unit,
) {
    if (group.tools.size <= 1) {
        group.tools.firstOrNull()?.let { N4AgentToolCallCard(tool = it, onCopyText = onCopyText) }
        return
    }
    val n4 = LocalN4Palette.current
    var expanded by remember(group.id) { mutableStateOf(group.isRunning || group.hasError) }
    var userToggled by remember(group.id) { mutableStateOf(false) }
    LaunchedEffect(group.isRunning, group.hasError) {
        if (!userToggled) {
            expanded = group.isRunning || group.hasError
        }
    }
    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val badgeFg = when {
        group.hasError -> n4.stageDanger
        group.isRunning -> n4.warning
        else -> n4.stageAccent
    }
    val summaryRes = if (group.isRunning) {
        when (group.category) {
            AgentToolCategory.READ -> R.string.agent_tool_group_read
            AgentToolCategory.EDIT -> R.string.agent_tool_group_edit
            AgentToolCategory.SEARCH -> R.string.agent_tool_group_search
            AgentToolCategory.RUN -> R.string.agent_tool_group_run
            AgentToolCategory.OTHER -> R.string.agent_tool_group_other
        }
    } else {
        when (group.category) {
            AgentToolCategory.READ -> R.string.agent_tool_group_done_read
            AgentToolCategory.EDIT -> R.string.agent_tool_group_done_edit
            AgentToolCategory.SEARCH -> R.string.agent_tool_group_done_search
            AgentToolCategory.RUN -> R.string.agent_tool_group_done_run
            AgentToolCategory.OTHER -> R.string.agent_tool_group_done_other
        }
    }
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(n4.stageRaised, shape)
            .border(1.dp, n4.stageBorder, shape)
            .clickable {
                userToggled = true
                expanded = !expanded
            }
            .padding(horizontal = N4TokensGen.SpaceS2, vertical = 7.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (group.isRunning) {
                CircularProgressIndicator(modifier = Modifier.size(13.dp), strokeWidth = 1.6.dp, color = badgeFg)
            } else {
                Icon(Icons.Outlined.Build, contentDescription = null, tint = badgeFg, modifier = Modifier.size(14.dp))
            }
            Text(
                text = stringResource(summaryRes, group.tools.size),
                color = n4.stageText,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.weight(1f),
            )
            Icon(
                imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                contentDescription = null,
                tint = n4.stageMuted,
                modifier = Modifier.size(16.dp),
            )
        }
        AnimatedVisibility(visible = expanded) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                group.tools.forEach { tool ->
                    N4AgentToolCallCard(tool = tool, onCopyText = onCopyText)
                }
            }
        }
    }
}
