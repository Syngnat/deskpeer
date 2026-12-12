package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AddComment
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.History
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentDescriptor
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.session.shortPathLabel
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import java.text.DateFormat
import java.util.Date
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

@Composable
internal fun N4HistoryListTab(
    history: List<AgentHistoryItem>,
    agents: List<AgentDescriptor>,
    selectedAgentId: String,
    activeConversationId: String,
    onNewChat: () -> Unit,
    onOpen: (AgentHistoryItem) -> Unit,
) {
    val n4 = LocalN4Palette.current
    Column(verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
        DesignButton(
            label = stringResource(R.string.agent_new_chat),
            onClick = onNewChat,
            icon = Icons.Outlined.AddComment,
            variant = DesignButtonVariant.Secondary,
        )
        if (history.isEmpty()) {
            Box(
                modifier = Modifier.fillMaxWidth().padding(vertical = N4TokensGen.SpaceS4),
                contentAlignment = Alignment.Center,
            ) {
                Text(stringResource(R.string.agent_history_empty), color = n4.textMuted, fontSize = N4TokensGen.TextSm)
            }
            return
        }
        LazyColumn(
            modifier = Modifier.fillMaxWidth().heightIn(max = 300.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            items(history, key = { "${it.agentId}:${it.conversationId}:${it.source}" }) { item ->
                val agentObj = agents.firstOrNull { it.id == item.agentId }
                val canOpen = if (item.agentId.isNotBlank()) {
                    agentObj?.isSelectable == true
                } else {
                    agents.any { it.id == selectedAgentId && it.isSelectable }
                }
                val isActive = activeConversationId.isNotBlank() &&
                    item.conversationId == activeConversationId &&
                    (item.agentId.isBlank() || item.agentId == selectedAgentId)
                val agentDisplay = agentObj?.name?.ifBlank { item.agentId } ?: item.agentId
                val isNative = item.source.equals("native", ignoreCase = true)
                val rowShape = RoundedCornerShape(N4TokensGen.RadiusMd)

                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .alpha(if (canOpen) 1f else 0.58f)
                        .clip(rowShape)
                        .background(if (isActive) n4.grooveStart else n4.raisedStart, rowShape)
                        .border(1.dp, if (isActive) n4.focusRing else n4.divider, rowShape)
                        .clickable(enabled = canOpen, role = Role.Button) { onOpen(item) }
                        .padding(N4TokensGen.SpaceS3),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.History,
                        contentDescription = null,
                        tint = if (isActive) n4.focusRing else n4.textMuted,
                        modifier = Modifier.size(18.dp),
                    )
                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Text(
                                text = item.title.ifBlank { stringResource(R.string.agent_history_untitled) },
                                color = if (canOpen) n4.textPrimary else n4.textMuted,
                                fontSize = N4TokensGen.TextSm,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                            if (isNative) {
                                DesignStatusPill(
                                    text = stringResource(R.string.agent_history_source_native),
                                    foregroundColor = n4.focusRing,
                                    backgroundColor = n4.grooveStart,
                                    dot = false,
                                )
                            }
                            if (isActive) {
                                DesignStatusPill(
                                    text = stringResource(R.string.agent_history_active_badge),
                                    foregroundColor = n4.success,
                                    backgroundColor = n4.successSoft,
                                    dot = false,
                                )
                            }
                        }
                        val timeText = if (item.updatedAt > 0L) {
                            DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT).format(Date(item.updatedAt * 1000L))
                        } else {
                            ""
                        }
                        val meta = buildString {
                            if (agentDisplay.isNotBlank()) append(agentDisplay)
                            if (item.cwd.isNotBlank()) {
                                if (isNotEmpty()) append(" · ")
                                append(shortPathLabel(item.cwd))
                            }
                            if (timeText.isNotBlank()) {
                                if (isNotEmpty()) append(" · ")
                                append(timeText)
                            }
                        }
                        Text(
                            text = meta,
                            color = n4.textMuted,
                            fontSize = N4TokensGen.TextXs,
                            fontFamily = FontFamily.Monospace,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        if (!canOpen) {
                            val reason = agentObj?.statusReason?.ifBlank { null }
                                ?: stringResource(
                                    if (agentObj?.disabled == true) R.string.agent_badge_disabled else R.string.agent_badge_unavailable,
                                )
                            Text(
                                text = reason,
                                color = n4.textMuted,
                                fontSize = N4TokensGen.TextXs,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    if (isActive) {
                        Icon(Icons.Outlined.Check, contentDescription = null, tint = n4.focusRing, modifier = Modifier.size(18.dp))
                    }
                }
            }
        }
    }
}
