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
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.PushPin
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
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
import top.syngnat.deskpeer.core.session.pathsEqual
import top.syngnat.deskpeer.core.session.shortPathLabel
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import java.text.DateFormat
import java.util.Date
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.SegmentItem
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill

private fun pathMatchesWorkspace(itemCwd: String, currentCwd: String): Boolean {
    val item = itemCwd.trim()
    val base = currentCwd.trim()
    if (item.isEmpty() || base.isEmpty()) return false
    if (pathsEqual(item, base)) return true
    val sep = if (base.contains('\\') && !base.contains('/')) "\\" else "/"
    val normBase = base.trimEnd('/', '\\') + sep
    val normItem = item.replace('/', sep[0]).replace('\\', sep[0])
    return if (sep == "\\") {
        normItem.startsWith(normBase, ignoreCase = true)
    } else {
        normItem.startsWith(normBase)
    }
}

@Composable
internal fun N4HistoryListTab(
    history: List<AgentHistoryItem>,
    agents: List<AgentDescriptor>,
    selectedAgentId: String,
    selectedCwd: String,
    activeConversationId: String,
    onNewChat: () -> Unit,
    onOpen: (AgentHistoryItem) -> Unit,
    onTogglePin: (AgentHistoryItem) -> Unit = {},
    onDeleteSession: (AgentHistoryItem) -> Unit = {},
) {
    val n4 = LocalN4Palette.current
    var scopeIdx by rememberSaveable(selectedAgentId) { mutableIntStateOf(0) }
    var originFilter by rememberSaveable(selectedAgentId) { mutableStateOf("") }
    var archiveFilter by rememberSaveable(selectedAgentId) { mutableStateOf("active") }
    var armedDeleteKey by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(armedDeleteKey) {
        if (armedDeleteKey != null) {
            kotlinx.coroutines.delay(3_000L)
            armedDeleteKey = null
        }
    }

    val agentItems = history.filter { item ->
        selectedAgentId.isBlank() || item.agentId.equals(selectedAgentId, ignoreCase = true)
    }
    val workspaceItems = if (selectedCwd.isNotBlank()) {
        agentItems.filter { pathMatchesWorkspace(it.cwd, selectedCwd) }
    } else {
        agentItems
    }
    val scopeBase = if (scopeIdx == 0 && selectedCwd.isNotBlank()) workspaceItems else agentItems
    val activeCount = scopeBase.count { !it.archived }
    val archivedCount = scopeBase.count { it.archived }
    val hasArchived = agentItems.any { it.archived }
    val workspaceArchiveItems = filterByArchive(workspaceItems, archiveFilter)
    val agentArchiveItems = filterByArchive(agentItems, archiveFilter)
    val scoped = if (scopeIdx == 0 && selectedCwd.isNotBlank()) workspaceArchiveItems else agentArchiveItems
    val cliCount = scoped.count { it.effectiveOrigin == "cli" }
    val clientCount = scoped.count { it.effectiveOrigin == "client" }
    val visibleItems = if (originFilter.isBlank()) {
        scoped
    } else {
        scoped.filter { it.effectiveOrigin == originFilter }
    }

    Column(verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
        DesignButton(
            label = stringResource(R.string.agent_new_chat),
            onClick = onNewChat,
            icon = Icons.Outlined.AddComment,
            variant = DesignButtonVariant.Secondary,
        )
        if (selectedCwd.isNotBlank()) {
            DesignSegmented(
                items = listOf(
                    SegmentItem(label = stringResource(R.string.agent_history_scope_current, workspaceArchiveItems.size)),
                    SegmentItem(label = stringResource(R.string.agent_history_scope_all, agentArchiveItems.size)),
                ),
                selectedIndex = scopeIdx,
                onSelect = { scopeIdx = it },
            )
        }
        if (hasArchived || archiveFilter != "active") {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                val chipShape = RoundedCornerShape(N4TokensGen.RadiusPill)
                listOf(
                    "active" to "${stringResource(R.string.agent_history_filter_active)} ($activeCount)",
                    "archived" to "${stringResource(R.string.agent_history_filter_archived)} ($archivedCount)",
                    "all" to "${stringResource(R.string.agent_history_filter_all)} (${activeCount + archivedCount})",
                ).forEach { (key, label) ->
                    val active = archiveFilter == key
                    Text(
                        text = label,
                        color = if (active) n4.textOnPrimary else n4.textSecondary,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                        modifier = Modifier
                            .clip(chipShape)
                            .background(if (active) n4.primaryStart else n4.grooveStart, chipShape)
                            .border(1.dp, if (active) n4.primaryStart else n4.divider, chipShape)
                            .clickable(role = Role.Button) { archiveFilter = key }
                            .padding(horizontal = 10.dp, vertical = 5.dp),
                    )
                }
            }
        }
        if (selectedAgentId.equals("agy", ignoreCase = true) || clientCount > 0) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                val chipShape = RoundedCornerShape(N4TokensGen.RadiusPill)
                listOf(
                    "" to stringResource(R.string.agent_history_filter_all),
                    "cli" to "${stringResource(R.string.agent_history_source_cli)} ($cliCount)",
                    "client" to "${stringResource(R.string.agent_history_source_client)} ($clientCount)",
                ).forEach { (key, label) ->
                    val active = originFilter == key
                    Text(
                        text = label,
                        color = if (active) n4.textOnPrimary else n4.textSecondary,
                        fontSize = N4TokensGen.TextXs,
                        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                        modifier = Modifier
                            .clip(chipShape)
                            .background(if (active) n4.primaryStart else n4.grooveStart, chipShape)
                            .border(1.dp, if (active) n4.primaryStart else n4.divider, chipShape)
                            .clickable(role = Role.Button) { originFilter = key }
                            .padding(horizontal = 10.dp, vertical = 5.dp),
                    )
                }
            }
        }
        if (visibleItems.isEmpty()) {
            Column(
                modifier = Modifier.fillMaxWidth().padding(vertical = N4TokensGen.SpaceS4),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
            ) {
                val hasActiveFilters = archiveFilter != "active" || originFilter.isNotBlank()
                Text(
                    stringResource(if (hasActiveFilters) R.string.agent_history_no_matching else R.string.agent_history_empty),
                    color = n4.textMuted,
                    fontSize = N4TokensGen.TextSm,
                )
                if (scopeIdx == 0 && selectedCwd.isNotBlank() && agentArchiveItems.isNotEmpty()) {
                    DesignButton(
                        label = stringResource(R.string.agent_history_show_all_workspaces, agentArchiveItems.size),
                        onClick = { scopeIdx = 1 },
                        variant = DesignButtonVariant.Primary,
                    )
                }
                if (hasActiveFilters) {
                    DesignButton(
                        label = stringResource(R.string.agent_reset_filters),
                        onClick = {
                            originFilter = ""
                            archiveFilter = "active"
                        },
                        variant = DesignButtonVariant.Secondary,
                    )
                }
            }
            return
        }
        LazyColumn(
            modifier = Modifier.fillMaxWidth().heightIn(max = 300.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            items(visibleItems, key = { "${it.agentId}:${it.conversationId}:${it.effectiveOrigin}:${it.archived}" }) { item ->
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
                val origin = item.effectiveOrigin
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
                            val (originLabel, originFg, originBg) = when (origin) {
                                "cli" -> Triple(stringResource(R.string.agent_history_source_cli), n4.focusRing, n4.grooveStart)
                                "client" -> Triple(stringResource(R.string.agent_history_source_client), n4.success, n4.successSoft)
                                else -> Triple("DeskPeer", n4.textMuted, n4.grooveStart)
                            }
                            DesignStatusPill(
                                text = originLabel,
                                foregroundColor = originFg,
                                backgroundColor = originBg,
                                dot = false,
                            )
                            if (item.pinned) {
                                DesignStatusPill(
                                    text = stringResource(R.string.agent_session_pinned_badge),
                                    foregroundColor = n4.warning,
                                    backgroundColor = n4.warningSoft,
                                    dot = false,
                                )
                            }
                            if (item.archived) {
                                DesignStatusPill(
                                    text = stringResource(R.string.agent_history_filter_archived),
                                    foregroundColor = n4.textSecondary,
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
                    IconButton(onClick = { onTogglePin(item) }, modifier = Modifier.size(28.dp)) {
                        Icon(
                            imageVector = Icons.Outlined.PushPin,
                            contentDescription = stringResource(if (item.pinned) R.string.agent_session_unpin else R.string.agent_session_pin),
                            tint = if (item.pinned) n4.warning else n4.textMuted,
                            modifier = Modifier.size(16.dp),
                        )
                    }
                    val delKey = "${item.agentId}:${item.conversationId}"
                    if (armedDeleteKey == delKey) {
                        val pillShape = RoundedCornerShape(N4TokensGen.RadiusXs)
                        Text(
                            text = stringResource(R.string.agent_confirm_delete_short),
                            color = n4.danger,
                            fontSize = N4TokensGen.TextXs,
                            fontWeight = androidx.compose.ui.text.font.FontWeight.Bold,
                            modifier = Modifier
                                .clip(pillShape)
                                .background(n4.dangerSoft, pillShape)
                                .clickable { armedDeleteKey = null; onDeleteSession(item) }
                                .padding(horizontal = 7.dp, vertical = 4.dp),
                        )
                    } else {
                        IconButton(onClick = { armedDeleteKey = delKey }, modifier = Modifier.size(28.dp)) {
                            Icon(
                                imageVector = Icons.Outlined.DeleteOutline,
                                contentDescription = stringResource(R.string.agent_session_delete),
                                tint = n4.danger,
                                modifier = Modifier.size(16.dp),
                            )
                        }
                    }
                }
            }
        }
    }
}

private fun filterByArchive(
    items: List<AgentHistoryItem>,
    archiveFilter: String,
): List<AgentHistoryItem> = when (archiveFilter.trim().lowercase()) {
    "archived" -> items.filter { it.archived }
    "all" -> items
    else -> items.filter { !it.archived }
}
