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
            allowedRoots = listOf("/work", "/work/deskpeer", "/work/gonavi"),
            discoveredWorkspaces = listOf(
                AgentDiscoveredWorkspace(path = "/work/deskpeer", agentIds = listOf("agy"), allowed = true, sessionCount = 2, lastUsedAt = 200),
                AgentDiscoveredWorkspace(path = "/work/gonavi", agentIds = listOf("agy"), allowed = true, sessionCount = 1, lastUsedAt = 150),
            ),
            history = listOf(
                AgentHistoryItem(agentId = "agy", cwd = "/work/deskpeer", conversationId = "c1", title = "Fix markdown", updatedAt = 210, origin = "client"),
                AgentHistoryItem(agentId = "agy", cwd = "/work/gonavi", conversationId = "c2", title = "Query plan", updatedAt = 160, origin = "cli"),
                AgentHistoryItem(agentId = "codex", cwd = "/work/deskpeer", conversationId = "c3", title = "Codex only", updatedAt = 300, origin = "cli"),
            ),
        )

        val groups = buildAgentProjectTree(state)
        assertEquals(listOf("deskpeer", "gonavi"), groups.map { it.name })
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
}
