package top.syngnat.deskpeer.core.session

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.AgentDiscoveredWorkspace
import top.syngnat.deskpeer.core.model.AgentHistoryItem

class AgentProjectTreeTest {
    @Test
    fun groupsWorkspacesAndSessionsIsolatedBySelectedAgent() {
        val state = AgentSessionState(
            selectedAgentId = "agy",
            selectedCwd = "/work/deskpeer",
            canManageRoots = true,
            allowedRoots = listOf("/work", "/work/deskpeer", "/work/gonavi", "/work/cross-agent-root"),
            discoveredWorkspaces = listOf(
                AgentDiscoveredWorkspace(path = "/work/deskpeer", agentIds = listOf("agy"), allowed = true, sessionCount = 2, lastUsedAt = 200),
                AgentDiscoveredWorkspace(path = "/work/gonavi", agentIds = listOf("agy"), allowed = true, sessionCount = 1, lastUsedAt = 150),
                AgentDiscoveredWorkspace(path = "/work/codex-only", agentIds = listOf("codex"), allowed = true, sessionCount = 4, lastUsedAt = 300),
            ),
            history = listOf(
                AgentHistoryItem(agentId = "agy", cwd = "/work/deskpeer", conversationId = "c1", title = "Fix markdown", updatedAt = 210, origin = "client"),
                AgentHistoryItem(agentId = "agy", cwd = "/work/gonavi", conversationId = "c2", title = "Query plan", updatedAt = 160, origin = "cli"),
                AgentHistoryItem(agentId = "codex", cwd = "/work/deskpeer", conversationId = "c3", title = "Codex only", updatedAt = 300, origin = "cli"),
                AgentHistoryItem(agentId = "codex", cwd = "/work/codex-only", conversationId = "c4", title = "Codex workspace", updatedAt = 320, origin = "cli"),
            ),
        )

        val groups = buildAgentProjectTree(state)
        assertEquals(listOf("deskpeer", "gonavi"), groups.map { it.name })
        assertFalse(groups.any { it.name == "codex-only" || it.name == "cross-agent-root" })
        assertTrue(groups[0].isCurrent)
        assertEquals(listOf("c1"), groups[0].sessions.map { it.conversationId })
        assertEquals(listOf("c2"), groups[1].sessions.map { it.conversationId })
        assertFalse(groups.flatMap { it.sessions }.any { it.conversationId == "c3" })

        val searched = buildAgentProjectTree(state, query = "Query")
        assertEquals(listOf("gonavi"), searched.map { it.name })

        assertEquals("now", formatRelativeAge(1000L, 1020L))
        assertEquals("5m", formatRelativeAge(1000L, 1300L))
        assertEquals("2h", formatRelativeAge(1000L, 8200L))
        assertEquals("3d", formatRelativeAge(1000L, 1000L + 3 * 86400L))
    }

    @Test
    fun fallsBackToAllowedRootsOnlyWhenCatalogHasNoDiscoveredWorkspaces() {
        val state = AgentSessionState(
            selectedAgentId = "agy",
            canManageRoots = true,
            allowedRoots = listOf("/work/alpha", "/work/beta", "C:\\", "D:\\", "/"),
            discoveredWorkspaces = emptyList(),
        )
        val groups = buildAgentProjectTree(state)
        assertEquals(listOf("alpha", "beta"), groups.map { it.name })
    }

    @Test
    fun doesNotLeakAllowedRootsWhenOnlyOtherAgentsHaveWorkspaces() {
        val state = AgentSessionState(
            selectedAgentId = "agy",
            canManageRoots = true,
            allowedRoots = listOf("/work/alpha", "/work/beta"),
            discoveredWorkspaces = listOf(
                AgentDiscoveredWorkspace(path = "/work/codex-only", agentIds = listOf("codex"), allowed = true, sessionCount = 1, lastUsedAt = 100),
            ),
        )
        assertTrue(buildAgentProjectTree(state).isEmpty())
    }

    @Test
    fun hidesEmptyUmbrellaParentEvenWhenAgentMatches() {
        val state = AgentSessionState(
            selectedAgentId = "claude",
            canManageRoots = true,
            discoveredWorkspaces = listOf(
                AgentDiscoveredWorkspace(path = "/work", agentIds = listOf("claude"), allowed = true),
                AgentDiscoveredWorkspace(path = "/work/deskpeer", agentIds = listOf("claude"), allowed = true, sessionCount = 1, lastUsedAt = 100),
            ),
        )
        val groups = buildAgentProjectTree(state)
        assertEquals(listOf("deskpeer"), groups.map { it.name })
    }

    @Test
    fun filtersArchivedSessionsAndHidesEmptyWorkspaces() {
        val state = AgentSessionState(
            selectedAgentId = "codex",
            selectedCwd = "/work/active",
            canManageRoots = true,
            allowedRoots = listOf("/work/fallback"),
            discoveredWorkspaces = listOf(
                AgentDiscoveredWorkspace(path = "/work/active", agentIds = listOf("codex"), allowed = true, sessionCount = 1, lastUsedAt = 200),
                AgentDiscoveredWorkspace(path = "/work/empty", agentIds = listOf("codex"), allowed = true, sessionCount = 0),
            ),
            history = listOf(
                AgentHistoryItem(agentId = "codex", cwd = "/work/active", conversationId = "active-1", title = "Active", updatedAt = 300),
                AgentHistoryItem(agentId = "codex", cwd = "/work/active", conversationId = "archived-active", title = "Archived Active", updatedAt = 280, archived = true),
                AgentHistoryItem(agentId = "codex", cwd = "/work/old", conversationId = "archived-old", title = "Archived Old", updatedAt = 250, archived = true),
            ),
        )

        val activeGroups = buildAgentProjectTree(state)
        assertEquals(listOf("active", "empty"), activeGroups.map { it.name })
        assertEquals(listOf("active-1"), activeGroups.first { it.name == "active" }.sessions.map { it.conversationId })

        val hideEmpty = buildAgentProjectTree(state, hideEmptyWorkspaces = true)
        assertEquals(listOf("active"), hideEmpty.map { it.name })

        val archived = buildAgentProjectTree(state, archiveFilter = "archived")
        assertEquals(setOf("active", "old"), archived.map { it.name }.toSet())
        assertTrue(archived.all { group -> group.sessions.all { it.archived } })

        val all = buildAgentProjectTree(state, archiveFilter = "all", hideEmptyWorkspaces = true)
        assertEquals(setOf("active", "old"), all.map { it.name }.toSet())
        assertEquals(2, all.first { it.name == "active" }.sessions.size)

        val noArchived = buildAgentProjectTree(
            state.copy(history = emptyList()),
            archiveFilter = "archived",
        )
        assertTrue(noArchived.isEmpty())
    }

    @Test
    fun mergeCatalogHistoryPreservesArchivedRowsAndKeepsCatalogActiveRows() {
        val catalog = listOf(
            AgentHistoryItem(agentId = "codex", cwd = "/work/a", conversationId = "active-1", title = "Active"),
            AgentHistoryItem(agentId = "codex", cwd = "/work/b", conversationId = "now-active", title = "Active Now"),
        )
        val existing = listOf(
            AgentHistoryItem(agentId = "codex", cwd = "/work/b", conversationId = "now-active", title = "Stale"),
            AgentHistoryItem(agentId = "codex", cwd = "/work/old", conversationId = "archived-1", title = "Archived", archived = true),
            AgentHistoryItem(agentId = "claude", cwd = "/work/old", conversationId = "archived-2", title = "Claude Archived", archived = true),
        )
        val merged = mergeCatalogHistory(catalog, existing)
        assertEquals(4, merged.size)
        assertEquals("Active Now", merged.first { it.conversationId == "now-active" }.title)
        assertTrue(merged.first { it.conversationId == "archived-1" }.archived)
        assertTrue(merged.first { it.conversationId == "archived-2" }.archived)
    }

    @Test
    fun hideEmptyKeepsWorkspacesWithKnownSessionCountEvenWhenRowsAreNotLoaded() {
        val state = AgentSessionState(
            selectedAgentId = "codex",
            canManageRoots = true,
            discoveredWorkspaces = listOf(
                AgentDiscoveredWorkspace(
                    path = "/work/has-history",
                    agentIds = listOf("codex"),
                    allowed = true,
                    sessionCount = 3,
                ),
            ),
        )
        val groups = buildAgentProjectTree(state, hideEmptyWorkspaces = true)
        assertEquals(listOf("has-history"), groups.map { it.name })
    }

    @Test
    fun buildsTopBarSubtitleWithAgentAndWorkspaceAndSuppressesDuplicates() {
        val claude = top.syngnat.deskpeer.core.model.AgentDescriptor(
            id = "claude",
            name = "Claude Code",
            available = true,
            supportsStream = true,
        )
        val full = AgentSessionState(
            agents = listOf(claude),
            selectedAgentId = "claude",
            selectedCwd = "/work/deskpeer",
            conversationId = "c1",
            history = listOf(
                AgentHistoryItem(agentId = "claude", cwd = "/work/deskpeer", conversationId = "c1", title = "Fix layout", updatedAt = 100),
            ),
        )
        assertEquals("Claude Code · deskpeer", currentAgentTopBarSubtitle(full))

        val agentOnly = AgentSessionState(
            agents = listOf(claude),
            selectedAgentId = "claude",
            selectedCwd = "",
            messages = listOf(AgentChatMessage(id = "u1", role = AgentMessageRole.USER, text = "Hello")),
        )
        assertEquals("Claude Code", currentAgentTopBarSubtitle(agentOnly))

        val agentFallbackTitle = AgentSessionState(
            agents = listOf(claude),
            selectedAgentId = "claude",
            selectedCwd = "",
        )
        assertEquals("", currentAgentTopBarSubtitle(agentFallbackTitle))

        val workspaceFallbackTitle = AgentSessionState(
            selectedAgentId = "",
            selectedCwd = "/work/deskpeer",
        )
        assertEquals("", currentAgentTopBarSubtitle(workspaceFallbackTitle))

        val workspaceWithChatTitle = AgentSessionState(
            selectedAgentId = "",
            selectedCwd = "/work/deskpeer",
            messages = listOf(AgentChatMessage(id = "u1", role = AgentMessageRole.USER, text = "Inspect tests")),
        )
        assertEquals("deskpeer", currentAgentTopBarSubtitle(workspaceWithChatTitle))
    }

    @Test
    fun filtersBareDriveRootsUnlessSelectedSortsActiveWorkspacesTopAndSanitizesTitles() {
        val state = AgentSessionState(
            selectedAgentId = "codex",
            selectedCwd = "D:\\",
            canManageRoots = true,
            allowedRoots = listOf("C:\\", "D:\\", "/", "/work/idle-older", "/work/active-task"),
            discoveredWorkspaces = listOf(
                AgentDiscoveredWorkspace(path = "C:\\", agentIds = listOf("codex"), allowed = true, sessionCount = 0),
                AgentDiscoveredWorkspace(path = "D:\\", agentIds = listOf("codex"), allowed = true, sessionCount = 0),
                AgentDiscoveredWorkspace(path = "/", agentIds = listOf("codex"), allowed = true, sessionCount = 0),
                AgentDiscoveredWorkspace(path = "/work/idle-recent", agentIds = listOf("codex"), allowed = true, sessionCount = 2, lastUsedAt = 500),
                AgentDiscoveredWorkspace(path = "/work/active-task", agentIds = listOf("codex"), allowed = true, sessionCount = 1, lastUsedAt = 100),
                AgentDiscoveredWorkspace(path = "/work/empty-dir", agentIds = listOf("codex"), allowed = true, sessionCount = 0),
            ),
            tasks = listOf(
                top.syngnat.deskpeer.core.model.AgentTaskSummary(
                    taskId = "t-live",
                    agentId = "codex",
                    cwd = "/work/active-task",
                    status = top.syngnat.deskpeer.core.model.Wire.AGENT_TASK_STATUS_RUNNING,
                ),
            ),
        )

        // Selected bare drive D:\ stays visible while unselected 0-session C:\ and / are filtered out;
        // current workspace is first, followed by active-task workspace, then recent non-empty workspace!
        val groups = buildAgentProjectTree(state, hideEmptyWorkspaces = false)
        assertEquals(listOf("D:\\", "active-task", "idle-recent", "empty-dir"), groups.map { it.name })
        assertFalse(groups.any { it.path == "C:\\" || it.path == "/" })

        val visibleDiscovered = filterVisibleDiscoveredWorkspaces(state)
        assertFalse(visibleDiscovered.any { it.path == "C:\\" || it.path == "/" })
        assertTrue(visibleDiscovered.any { it.path == "D:\\" })

        assertTrue(shouldEffectiveHideEmptyWorkspaces(state, hideEmptyRequested = true, query = ""))
        val brandNewHost = AgentSessionState(
            selectedAgentId = "codex",
            allowedRoots = listOf("/work/new-repo"),
        )
        assertFalse(shouldEffectiveHideEmptyWorkspaces(brandNewHost, hideEmptyRequested = true, query = ""))

        // Conversation title sanitization: strip <USER_REQUEST> / XML metadata, reject "Agent task" & raw UUIDs
        assertEquals(
            "Fix reconnect bug",
            sanitizeAgentConversationTitle(
                "<system-reminder>internal</system-reminder><USER_REQUEST>\n  Fix   reconnect bug \n</USER_REQUEST>",
                fallback = "Untitled",
            ),
        )
        assertEquals(
            "Refactor timeline",
            sanitizeAgentConversationTitle("<context>Refactor timeline</context>", fallback = "Untitled"),
        )
        assertEquals(
            "Untitled",
            sanitizeAgentConversationTitle("Agent task", fallback = "Untitled"),
        )
        assertEquals(
            "Untitled",
            sanitizeAgentConversationTitle("3d61a9d3-d8a4-4580-9ff8-9e3f85e71c75", fallback = "Untitled"),
        )
        assertEquals(
            "Untitled",
            sanitizeAgentConversationTitle("conv_9f8a7b6c5d4e3f2a1b0c", fallback = "Untitled"),
        )
    }
}
