package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.session.AgentConversationLiveStatus
import top.syngnat.deskpeer.core.session.AgentProjectGroup
import top.syngnat.deskpeer.core.session.formatRelativeAge
import top.syngnat.deskpeer.core.session.sanitizeAgentConversationTitle
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

internal const val HUB_DEFAULT_SESSIONS_PER_PROJECT = 5

@Composable
internal fun N4AgentHubProjectSection(
    group: AgentProjectGroup,
    activeConversationId: String,
    expandedAll: Boolean,
    nowSec: Long,
    liveStatusOf: (AgentHistoryItem) -> AgentConversationLiveStatus = { AgentConversationLiveStatus.NONE },
    onNewChatInProject: () -> Unit,
    onOpenConversation: (AgentHistoryItem) -> Unit,
    onToggleExpandAll: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val addDesc = stringResource(R.string.agent_new_chat_in_project_desc)
    val untitled = stringResource(R.string.agent_history_untitled)
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(N4TokensGen.RadiusSm))
                .clickable(role = Role.Button, onClick = onNewChatInProject)
                .padding(horizontal = 4.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.Folder,
                contentDescription = null,
                tint = if (group.isCurrent) n4.stageAccent else n4.stageMuted,
                modifier = Modifier.size(17.dp),
            )
            Text(
                text = group.name,
                color = if (group.isCurrent) n4.stageText else n4.stageMuted,
                fontSize = N4TokensGen.TextSm,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Box(
                modifier = Modifier
                    .size(30.dp)
                    .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
                    .clickable(role = Role.Button, onClick = onNewChatInProject)
                    .semantics { contentDescription = addDesc },
                contentAlignment = Alignment.Center,
            ) {
                Icon(Icons.Outlined.Add, contentDescription = null, tint = n4.stageMuted, modifier = Modifier.size(18.dp))
            }
        }

        val visible = if (expandedAll || group.sessions.size <= HUB_DEFAULT_SESSIONS_PER_PROJECT) {
            group.sessions
        } else {
            group.sessions.take(HUB_DEFAULT_SESSIONS_PER_PROJECT)
        }
        visible.forEach { item ->
            val active = activeConversationId.isNotBlank() && activeConversationId == item.conversationId
            val title = sanitizeAgentConversationTitle(item.title, fallback = untitled)
            val liveStatus = liveStatusOf(item)
            val age = formatRelativeAge(item.updatedAt, nowSec)
            val rowShape = RoundedCornerShape(N4TokensGen.RadiusSm)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(rowShape)
                    .background(if (active) n4.stageRaised else n4.stageBg, rowShape)
                    .clickable(role = Role.Button) { onOpenConversation(item) }
                    .padding(start = 26.dp, end = 8.dp, top = 9.dp, bottom = 9.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    text = title,
                    color = n4.stageText,
                    fontSize = N4TokensGen.TextBase,
                    fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                N4AgentConversationLiveBadge(status = liveStatus, stageTheme = true)
                if (item.archived) {
                    Text(
                        text = stringResource(R.string.agent_history_filter_archived),
                        color = n4.stageAccent,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = FontWeight.Medium,
                    )
                }
                if (age.isNotEmpty()) {
                    Text(
                        text = age,
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextXs,
                    )
                }
            }
        }
        if (group.sessions.size > HUB_DEFAULT_SESSIONS_PER_PROJECT) {
            Text(
                text = stringResource(if (expandedAll) R.string.agent_show_less else R.string.agent_show_more),
                color = n4.stageMuted,
                fontSize = N4TokensGen.TextXs,
                fontWeight = FontWeight.Medium,
                modifier = Modifier
                    .clip(RoundedCornerShape(N4TokensGen.RadiusXs))
                    .clickable(role = Role.Button, onClick = onToggleExpandAll)
                    .padding(start = 26.dp, top = 4.dp, bottom = 4.dp, end = 8.dp),
            )
        }
    }
}
