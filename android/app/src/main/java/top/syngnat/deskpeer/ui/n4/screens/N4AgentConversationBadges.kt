package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.NotificationsActive
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.session.AgentBackgroundNeedsYouItem
import top.syngnat.deskpeer.core.session.AgentConversationLiveStatus
import top.syngnat.deskpeer.core.session.sanitizeAgentConversationTitle
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

internal fun AgentBackgroundNeedsYouItem.toHistoryItem(): AgentHistoryItem = AgentHistoryItem(
    agentId = agentId,
    conversationId = conversationId,
    title = title,
    cwd = cwd,
)

@Composable
internal fun N4AgentConversationLiveBadge(
    status: AgentConversationLiveStatus,
    stageTheme: Boolean = true,
) {
    if (status == AgentConversationLiveStatus.NONE) return
    val n4 = LocalN4Palette.current
    val (labelRes, fg, bg) = when (status) {
        AgentConversationLiveStatus.AWAITING_APPROVAL -> Triple(
            R.string.agent_tasks_status_approval,
            n4.warning,
            if (stageTheme) n4.warning.copy(alpha = 0.16f) else n4.warningSoft,
        )
        AgentConversationLiveStatus.AWAITING_INPUT -> Triple(
            R.string.agent_tasks_status_input,
            n4.warning,
            if (stageTheme) n4.warning.copy(alpha = 0.16f) else n4.warningSoft,
        )
        AgentConversationLiveStatus.RUNNING -> Triple(
            R.string.agent_tasks_status_running,
            if (stageTheme) n4.stageAccent else n4.focusRing,
            if (stageTheme) n4.stageAccent.copy(alpha = 0.16f) else n4.grooveStart,
        )
        AgentConversationLiveStatus.UNREAD_DONE -> Triple(
            R.string.agent_bg_done_unread_badge,
            n4.success,
            if (stageTheme) n4.success.copy(alpha = 0.16f) else n4.successSoft,
        )
        AgentConversationLiveStatus.NONE -> return
    }
    val shape = RoundedCornerShape(N4TokensGen.RadiusPill)
    Row(
        modifier = Modifier
            .clip(shape)
            .background(bg, shape)
            .padding(horizontal = 7.dp, vertical = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Box(
            modifier = Modifier
                .size(6.dp)
                .clip(CircleShape)
                .background(fg),
        )
        Text(
            text = stringResource(labelRes),
            color = fg,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
        )
    }
}

@Composable
internal fun N4AgentBackgroundNeedsYouBanner(
    item: AgentBackgroundNeedsYouItem,
    onSwitch: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val cleanTitle = sanitizeAgentConversationTitle(
        rawTitle = item.title,
        fallback = stringResource(R.string.agent_history_untitled),
    )
    val bannerText = if (item.status == AgentConversationLiveStatus.AWAITING_INPUT) {
        stringResource(R.string.agent_bg_needs_input_banner, cleanTitle)
    } else {
        stringResource(R.string.agent_bg_needs_approval_banner, cleanTitle)
    }
    val pillShape = RoundedCornerShape(N4TokensGen.RadiusPill)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(n4.warning.copy(alpha = 0.16f))
            .border(1.dp, n4.warning.copy(alpha = 0.35f))
            .clickable(role = Role.Button, onClick = onSwitch)
            .padding(horizontal = N4TokensGen.SpaceS3, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(
            imageVector = Icons.Outlined.NotificationsActive,
            contentDescription = null,
            tint = n4.warning,
            modifier = Modifier.size(16.dp),
        )
        Text(
            text = bannerText,
            color = n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Text(
            text = stringResource(R.string.agent_bg_switch_action),
            color = n4.stageBg,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            modifier = Modifier
                .clip(pillShape)
                .background(n4.warning, pillShape)
                .padding(horizontal = 10.dp, vertical = 4.dp),
        )
    }
}
