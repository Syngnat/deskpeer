package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.session.AgentSessionState
import top.syngnat.deskpeer.core.session.buildAgentProjectTree
import top.syngnat.deskpeer.core.session.conversationLiveStatus
import top.syngnat.deskpeer.core.session.shouldEffectiveHideEmptyWorkspaces
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen

@Composable
internal fun N4AgentWorkspaceHub(
    agentState: AgentSessionState,
    onSelectAgent: (String) -> Unit,
    onOpenConversation: (AgentHistoryItem) -> Unit,
    onNewChatInProject: (String) -> Unit,
    onAddRoot: (String) -> Unit,
    onOpenDirBrowser: () -> Unit,
    onRefresh: () -> Unit,
    onRefreshHistory: () -> Unit,
    onBackToChat: () -> Unit,
    onExit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    var searchOpen by rememberSaveable { mutableStateOf(false) }
    var searchQuery by rememberSaveable { mutableStateOf("") }
    var addRootOpen by rememberSaveable { mutableStateOf(false) }
    var originFilter by rememberSaveable { mutableStateOf("") }
    var archiveFilter by rememberSaveable { mutableStateOf("active") }
    var hideEmptyWorkspaces by rememberSaveable { mutableStateOf(true) }
    val expandedAll = remember { mutableStateMapOf<String, Boolean>() }

    val effectiveHideEmpty = remember(agentState, hideEmptyWorkspaces, originFilter, searchQuery, archiveFilter) {
        shouldEffectiveHideEmptyWorkspaces(
            state = agentState,
            hideEmptyRequested = hideEmptyWorkspaces,
            originFilter = originFilter,
            query = searchQuery,
            archiveFilter = archiveFilter,
        )
    }
    val groups = remember(agentState, originFilter, searchQuery, archiveFilter, effectiveHideEmpty) {
        buildAgentProjectTree(
            state = agentState,
            originFilter = originFilter,
            query = searchQuery,
            archiveFilter = archiveFilter,
            hideEmptyWorkspaces = effectiveHideEmpty,
        )
    }
    val hasActiveFilters = archiveFilter != "active" ||
        effectiveHideEmpty ||
        originFilter.isNotBlank() ||
        searchQuery.isNotBlank()
    val hasClientHistory = remember(agentState.history, agentState.selectedAgentId) {
        agentState.selectedAgentId.equals("agy", ignoreCase = true) ||
            agentState.history.any {
                (agentState.selectedAgentId.isBlank() || it.agentId.equals(agentState.selectedAgentId, ignoreCase = true)) &&
                    it.origin.equals("client", ignoreCase = true)
            }
    }
    val nowSec = remember(agentState.history.size) { System.currentTimeMillis() / 1000L }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(n4.stageBg)
            .windowInsetsPadding(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom)),
    ) {
        N4AgentWorkspaceHubTopBar(
            agentState = agentState,
            searchOpen = searchOpen,
            onSelectAgent = onSelectAgent,
            onToggleSearch = {
                searchOpen = !searchOpen
                if (!searchOpen) searchQuery = ""
            },
            onRefresh = onRefresh,
            onExit = onExit,
        )

        if (searchOpen) {
            N4AgentWorkspaceHubSearchBar(
                searchQuery = searchQuery,
                onSearchQueryChange = { searchQuery = it },
            )
        }

        LazyColumn(
            modifier = Modifier.weight(1f).fillMaxWidth(),
            contentPadding = PaddingValues(horizontal = N4TokensGen.SpaceS3, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // Projects header row with + Add directory & Browse icons
            item(key = "__projects_hdr__") {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = stringResource(R.string.agent_projects_heading),
                        color = n4.stageMuted,
                        fontSize = N4TokensGen.TextSm,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.weight(1f),
                    )
                    if (agentState.canManageRoots) {
                        N4AgentTopIconButton(
                            icon = Icons.Outlined.CreateNewFolder,
                            contentDescription = stringResource(R.string.agent_add_workspace_desc),
                            tint = if (addRootOpen) n4.stageAccent else n4.stageMuted,
                            onClick = { addRootOpen = !addRootOpen },
                        )
                    }
                    N4AgentTopIconButton(
                        icon = Icons.Outlined.FolderOpen,
                        contentDescription = stringResource(R.string.agent_open_workspace_desc),
                        tint = n4.stageMuted,
                        onClick = onOpenDirBrowser,
                    )
                }
            }

            if (agentState.canManageRoots && addRootOpen) {
                item(key = "__add_root_card__") {
                    N4ManualAddRootCard(
                        addingRootPath = agentState.addingRootPath,
                        error = agentState.error,
                        onAddRoot = onAddRoot,
                    )
                }
            }

            item(key = "__archive_filter__") {
                N4AgentArchiveFilterRow(
                    archiveFilter = archiveFilter,
                    onSelectArchiveFilter = { next ->
                        archiveFilter = next
                        if (!next.equals("active", ignoreCase = true)) {
                            onRefreshHistory()
                        }
                    },
                    hideEmptyWorkspaces = hideEmptyWorkspaces,
                    onToggleHideEmpty = { hideEmptyWorkspaces = !hideEmptyWorkspaces },
                )
            }

            if (hasClientHistory) {
                item(key = "__origin_filter__") {
                    N4AgentWorkspaceOriginFilterRow(
                        originFilter = originFilter,
                        onSelectOrigin = { originFilter = it },
                    )
                }
            }

            if (groups.isEmpty()) {
                item(key = "__empty__") {
                    N4AgentWorkspaceEmptyState(
                        hasActiveFilters = hasActiveFilters,
                        onResetFilters = {
                            archiveFilter = "active"
                            hideEmptyWorkspaces = false
                            originFilter = ""
                            searchQuery = ""
                        }
                    )
                }
            } else {
                groups.forEach { group ->
                    item(key = "grp:${group.path}") {
                        N4AgentHubProjectSection(
                            group = group,
                            activeConversationId = agentState.conversationId,
                            expandedAll = expandedAll[group.path] == true,
                            nowSec = nowSec,
                            liveStatusOf = { item ->
                                conversationLiveStatus(agentState, item.conversationId, item.agentId)
                            },
                            onNewChatInProject = {
                                if (group.allowed) {
                                    onNewChatInProject(group.path)
                                } else if (agentState.canManageRoots) {
                                    onAddRoot(group.path)
                                }
                            },
                            onOpenConversation = onOpenConversation,
                            onToggleExpandAll = { expandedAll[group.path] = !(expandedAll[group.path] == true) },
                        )
                    }
                }
            }
        }

        if (agentState.selectedCwd.isNotBlank()) {
            N4AgentWorkspaceReturnToChatBar(onBackToChat = onBackToChat)
        }
    }
}
