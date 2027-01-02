package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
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
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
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
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.core.session.conversationLiveStatus
import top.syngnat.deskpeer.core.session.pathsEqual
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant
import top.syngnat.deskpeer.ui.design.components.StatusPill as DesignStatusPill
import top.syngnat.deskpeer.ui.design.components.Segmented as DesignSegmented
import top.syngnat.deskpeer.ui.design.components.SegmentItem

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun N4AgentPickerSheet(
    state: AgentSessionState,
    initialTab: Int = 0,
    onSelectAgent: (String) -> Unit,
    onRefreshCatalog: () -> Unit,
    onListDirs: (String) -> Unit,
    onSelectWorkspace: (String) -> Unit,
    onAddRoot: (String) -> Unit,
    onOpenConversation: (AgentHistoryItem) -> Boolean,
    onTogglePinSession: (AgentHistoryItem) -> Unit = {},
    onDeleteSession: (AgentHistoryItem) -> Unit = {},
    onNewConversation: () -> Unit,
    onRefreshHistory: () -> Unit,
    onClearError: () -> Unit,
    onDismiss: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    var activeTab by rememberSaveable(initialTab) { mutableIntStateOf(initialTab.coerceIn(0, 2)) }

    LaunchedEffect(activeTab, state.browsingDir, state.dirsLoadedFor) {
        if (activeTab == 1) {
            val targetDir = state.browsingDir.ifBlank {
                state.selectedCwd.ifBlank { state.allowedRoots.firstOrNull().orEmpty() }
            }
            if (targetDir.isNotBlank() && !state.dirsLoading && !pathsEqual(state.dirsLoadedFor, targetDir)) {
                onListDirs(targetDir)
            }
        }
    }

    LaunchedEffect(activeTab) {
        if (activeTab == 2) {
            onRefreshHistory()
        }
    }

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
                    text = stringResource(R.string.agent_picker_title),
                    color = n4.textPrimary,
                    fontSize = N4TokensGen.TextLg,
                    fontWeight = FontWeight.Bold,
                )
                if (state.catalogLoading) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(16.dp),
                        strokeWidth = 2.dp,
                        color = n4.focusRing,
                    )
                }
            }

            DesignSegmented(
                items = listOf(
                    SegmentItem(label = stringResource(R.string.agent_picker_tab_agents)),
                    SegmentItem(label = stringResource(R.string.agent_picker_tab_workspace)),
                    SegmentItem(label = stringResource(R.string.agent_picker_tab_history)),
                ),
                selectedIndex = activeTab,
                onSelect = { activeTab = it },
            )

            state.error?.takeIf { it.isNotBlank() }?.let { errText ->
                val errShape = RoundedCornerShape(N4TokensGen.RadiusSm)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(errShape)
                        .background(n4.dangerSoft, errShape)
                        .border(1.dp, n4.danger.copy(alpha = 0.45f), errShape)
                        .clickable(role = Role.Button, onClick = onClearError)
                        .padding(horizontal = N4TokensGen.SpaceS3, vertical = N4TokensGen.SpaceS2),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(Icons.Outlined.ErrorOutline, contentDescription = null, tint = n4.danger, modifier = Modifier.size(16.dp))
                    Text(
                        text = errText,
                        color = n4.danger,
                        fontSize = N4TokensGen.TextXs,
                        modifier = Modifier.weight(1f),
                    )
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = stringResource(R.string.agent_dismiss_error),
                        tint = n4.textMuted,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }

            when (activeTab) {
                0 -> N4AgentListTab(
                    agents = state.agents,
                    selectedId = state.selectedAgentId,
                    refreshing = state.catalogLoading,
                    onRefreshCatalog = onRefreshCatalog,
                    onSelect = { id ->
                        onSelectAgent(id)
                        onDismiss()
                    },
                )
                1 -> N4WorkspaceBrowserTab(
                    state = state,
                    onListDirs = onListDirs,
                    onUseFolder = { dir ->
                        onSelectWorkspace(dir)
                        onDismiss()
                    },
                    onAddRoot = onAddRoot,
                )
                else -> N4HistoryListTab(
                    history = state.history,
                    agents = state.agents,
                    selectedAgentId = state.selectedAgentId,
                    selectedCwd = state.selectedCwd,
                    activeConversationId = state.conversationId,
                    liveStatusOf = { item ->
                        conversationLiveStatus(state, item.conversationId, item.agentId)
                    },
                    onNewChat = {
                        onNewConversation()
                        onDismiss()
                    },
                    onOpen = { item ->
                        if (onOpenConversation(item)) {
                            onDismiss()
                        }
                    },
                    onTogglePin = onTogglePinSession,
                    onDeleteSession = onDeleteSession,
                )
            }
            Spacer(Modifier.height(N4TokensGen.SpaceS4))
        }
    }
}

@Composable
private fun N4AgentListTab(
    agents: List<AgentDescriptor>,
    selectedId: String,
    refreshing: Boolean,
    onRefreshCatalog: () -> Unit,
    onSelect: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    Column(verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
        DesignButton(
            label = stringResource(R.string.agent_refresh_catalog),
            onClick = onRefreshCatalog,
            disabled = refreshing,
            icon = Icons.Outlined.Refresh,
            variant = DesignButtonVariant.Secondary,
        )
        if (agents.isEmpty()) {
            Text(
                text = stringResource(R.string.agent_no_agents_body),
                color = n4.textSecondary,
                fontSize = N4TokensGen.TextSm,
                modifier = Modifier.padding(vertical = N4TokensGen.SpaceS3),
            )
            return
        }
        LazyColumn(
            modifier = Modifier.fillMaxWidth().heightIn(max = 320.dp),
            verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
        ) {
            items(agents, key = { it.id }) { agent ->
                val selectable = agent.isSelectable
                val selected = agent.id == selectedId
                val shape = RoundedCornerShape(N4TokensGen.RadiusMd)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .alpha(if (selectable) 1f else 0.62f)
                        .clip(shape)
                        .background(if (selected) n4.grooveStart else n4.raisedStart, shape)
                        .border(1.dp, if (selected) n4.focusRing else n4.divider, shape)
                        .clickable(enabled = selectable, role = Role.Button) { onSelect(agent.id) }
                        .padding(N4TokensGen.SpaceS3),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS3),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Terminal,
                        contentDescription = null,
                        tint = if (selected && selectable) n4.focusRing else n4.textSecondary,
                        modifier = Modifier.size(20.dp),
                    )
                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Text(
                                text = agent.name.ifBlank { agent.id },
                                color = if (selectable) n4.textPrimary else n4.textMuted,
                                fontSize = N4TokensGen.TextBase,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                            if (agent.version.isNotBlank()) {
                                Text(
                                    text = agent.version,
                                    color = n4.textMuted,
                                    fontSize = N4TokensGen.TextXs,
                                    fontFamily = FontFamily.Monospace,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            val (statusText, statusFg, statusBg) = when {
                                agent.disabled -> Triple(
                                    stringResource(R.string.agent_badge_disabled),
                                    n4.warning,
                                    n4.grooveStart,
                                )
                                agent.available -> Triple(
                                    stringResource(R.string.agent_badge_available),
                                    n4.success,
                                    n4.successSoft,
                                )
                                else -> Triple(
                                    stringResource(R.string.agent_badge_unavailable),
                                    n4.textMuted,
                                    n4.grooveStart,
                                )
                            }
                            DesignStatusPill(
                                text = statusText,
                                foregroundColor = statusFg,
                                backgroundColor = statusBg,
                                dot = false,
                            )
                            if (agent.supportsStream) {
                                DesignStatusPill(
                                    text = stringResource(R.string.agent_badge_stream),
                                    foregroundColor = n4.textSecondary,
                                    backgroundColor = n4.grooveStart,
                                    dot = false,
                                )
                            }
                            if (agent.supportsPty) {
                                DesignStatusPill(
                                    text = stringResource(R.string.agent_badge_pty),
                                    foregroundColor = n4.textSecondary,
                                    backgroundColor = n4.grooveStart,
                                    dot = false,
                                )
                            }
                        }
                        if (!selectable && agent.statusReason.isNotBlank()) {
                            Text(
                                text = agent.statusReason,
                                color = n4.textMuted,
                                fontSize = N4TokensGen.TextXs,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    if (selected && selectable) {
                        Icon(Icons.Outlined.Check, contentDescription = null, tint = n4.focusRing, modifier = Modifier.size(20.dp))
                    }
                }
            }
        }
    }
}
