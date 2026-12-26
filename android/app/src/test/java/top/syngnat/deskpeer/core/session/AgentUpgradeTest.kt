package top.syngnat.deskpeer.core.session

import kotlinx.serialization.decodeFromString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.AgentArenaEntry
import top.syngnat.deskpeer.core.model.AgentCatalog
import top.syngnat.deskpeer.core.model.AgentDescriptor
import top.syngnat.deskpeer.core.model.AgentGitStatus
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.model.AgentMessage
import top.syngnat.deskpeer.core.model.AgentStreamEvent
import top.syngnat.deskpeer.core.model.AgentWorkspaceContext
import top.syngnat.deskpeer.core.model.AgentWorkspaceRuleFile
import top.syngnat.deskpeer.core.model.AgentWorktreeInfo
import top.syngnat.deskpeer.core.model.Wire

class AgentUpgradeTest {
    private fun encode(msg: AgentMessage): String =
        Wire.json.encodeToString(AgentMessage.serializer(), msg)

    private fun newController(sent: MutableList<AgentMessage>): AgentSessionController {
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(
                            AgentDescriptor(id = "opencode", name = "OpenCode", kind = "opencode", available = true, supportsStream = true, supportsAcp = true),
                            AgentDescriptor(id = "claude", name = "Claude Code", kind = "claude", available = true, supportsStream = true),
                        ),
                        allowedRoots = listOf("/repo"),
                        defaultAgentId = "opencode",
                        defaultCwd = "/repo",
                        canManageAgents = true,
                        allowExternalGuest = false,
                        agentEnabled = true,
                        recentSessions = listOf(
                            AgentHistoryItem(agentId = "opencode", cwd = "/repo", conversationId = "c1", title = "First", updatedAt = 100),
                            AgentHistoryItem(agentId = "opencode", cwd = "/repo", conversationId = "c2", title = "Second", updatedAt = 200),
                        ),
                    ),
                ),
            ),
        )
        return controller
    }

    @Test fun queueAndSteerAutoDrainOnTurnDone() {
        val sent = mutableListOf<AgentMessage>()
        val controller = newController(sent)

        controller.setUseWorktree(true)
        assertTrue(controller.sendAgentPrompt("initial task"))
        assertEquals(true, sent.last().useWorktree)
        val firstRunId = sent.last().runId!!

        assertTrue(controller.enqueuePrompt("queued step 1"))
        assertTrue(controller.enqueuePrompt("queued step 2"))
        assertEquals(listOf("queued step 1", "queued step 2"), controller.state.value.queuedPrompts)

        // Finish initial turn -> auto-drains queued step 1
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_EVENT, runId = firstRunId, event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TURN_DONE))),
        )
        val secondRunMsg = sent.last { it.type == Wire.AGENT_MSG_RUN }
        assertEquals("queued step 1", secondRunMsg.prompt)
        assertEquals(listOf("queued step 2"), controller.state.value.queuedPrompts)

        // Steer sends CANCEL first and waits for host turn_done(cancelled) before firing steered RUN (prevents run_already_active).
        assertTrue(controller.steerPrompt("urgent redirect"))
        assertEquals(Wire.AGENT_MSG_CANCEL, sent.last().type)
        assertEquals(secondRunMsg.runId, sent.last().runId)
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = secondRunMsg.runId,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TURN_DONE, status = "cancelled"),
                ),
            ),
        )
        val steeredRunMsg = sent.last { it.type == Wire.AGENT_MSG_RUN }
        assertEquals("urgent redirect", steeredRunMsg.prompt)
        assertEquals(listOf("queued step 2"), controller.state.value.queuedPrompts)

        // Manual Stop cancels without auto-draining remaining queuedPrompts; switching agent clears queue.
        controller.cancelAgentRun()
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = steeredRunMsg.runId,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TURN_DONE, status = "cancelled"),
                ),
            ),
        )
        assertEquals("urgent redirect", sent.last { it.type == Wire.AGENT_MSG_RUN }.prompt)
        assertEquals(listOf("queued step 2"), controller.state.value.queuedPrompts)
    }

    @Test fun errorResetsModalBusyFlagsAndArenaIsolatesEvents() {
        val sent = mutableListOf<AgentMessage>()
        val controller = newController(sent)

        assertTrue(controller.manageRedetect())
        val mgrReq = sent.last().requestId!!
        assertTrue(controller.state.value.manageBusy)
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_ERROR, requestId = mgrReq, errorCode = "forbidden", error = "Owner only")),
        )
        assertFalse(controller.state.value.manageBusy)

        assertTrue(controller.requestGitStatus())
        assertTrue(controller.requestWorktrees())
        assertTrue(controller.requestWorkspaceContext())
        assertTrue(controller.state.value.gitStatusLoading)
        assertTrue(controller.state.value.worktreesLoading)
        assertTrue(controller.state.value.workspaceContextLoading)
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_ERROR, errorCode = "not_git_repo", error = "Not a git repo")),
        )
        assertFalse(controller.state.value.gitStatusLoading)
        assertFalse(controller.state.value.worktreesLoading)
        assertFalse(controller.state.value.workspaceContextLoading)

        // Arena contestant turn_done updates arenaEntries without adding main chat bubbles.
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_ARENA_RESULT,
                    ok = true,
                    arenaEntries = listOf(AgentArenaEntry(agentId = "opencode", runId = "arena-1-opencode", taskId = "arena-1-opencode", status = "running")),
                ),
            ),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = "arena-1-opencode",
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TURN_DONE, exitCode = 0),
                ),
            ),
        )
        assertEquals("done", controller.state.value.arenaEntries.first().status)
        assertTrue(controller.state.value.messages.isEmpty())
    }

    @Test fun manageGitArenaContextAndSessionMetaRoundTrip() {
        val sent = mutableListOf<AgentMessage>()
        val controller = newController(sent)
        assertTrue(controller.state.value.canManageAgents)

        assertTrue(controller.manageToggleAgent("claude", false))
        assertEquals(Wire.AGENT_MSG_MANAGE_AGENT, sent.last().type)
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_MANAGE_AGENT_RESULT, ok = true, message = "Updated")),
        )
        assertFalse(controller.state.value.manageBusy)
        assertEquals("Updated", controller.state.value.manageStatus)

        assertTrue(controller.requestGitStatus())
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_GIT_STATUS_RESULT,
                    gitStatus = AgentGitStatus(isGitRepo = true, branch = "feat", stagedFiles = listOf("a.kt")),
                ),
            ),
        )
        assertEquals(listOf("a.kt"), controller.state.value.gitStatus?.stagedFiles)

        assertTrue(controller.commitGit("feat: test"))
        assertEquals(Wire.AGENT_MSG_GIT_COMMIT, sent.last().type)
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_GIT_ACTION_RESULT, ok = true, message = "Committed")),
        )
        assertEquals("Committed", controller.state.value.gitActionNotice)

        assertTrue(controller.launchArena(listOf("opencode", "claude"), "compare"))
        assertEquals(Wire.AGENT_MSG_ARENA_RUN, sent.last().type)
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_ARENA_RESULT,
                    ok = true,
                    arenaEntries = listOf(AgentArenaEntry(agentId = "opencode", branch = "deskpeer/wt-1", status = "running")),
                ),
            ),
        )
        assertEquals(1, controller.state.value.arenaEntries.size)

        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_WORKTREE_LIST_RESULT,
                    worktrees = listOf(AgentWorktreeInfo(id = "wt1", path = "/repo/.wt/1", branch = "deskpeer/wt-1", additions = 12)),
                ),
            ),
        )
        assertEquals(1, controller.state.value.worktrees.size)

        assertTrue(controller.requestWorkspaceContext())
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_WORKSPACE_CONTEXT_RESULT,
                    workspaceContext = AgentWorkspaceContext(
                        cwd = "/repo",
                        isGitRepo = true,
                        branch = "feat",
                        ruleFiles = listOf(AgentWorkspaceRuleFile(name = "AGENTS.md", relPath = "AGENTS.md")),
                        mcpServerNames = listOf("deskpeer"),
                        skills = listOf("deskpeer"),
                    ),
                ),
            ),
        )
        assertEquals(listOf("deskpeer"), controller.state.value.workspaceContext?.mcpServerNames)

        // Pin older session c1 -> moves to top of history
        val c1 = controller.state.value.history.first { it.conversationId == "c1" }
        assertTrue(controller.togglePinSession(c1))
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_SESSION_META_RESULT, agentId = "opencode", conversationId = "c1", pinned = true)),
        )
        assertEquals("c1", controller.state.value.history.first().conversationId)
        assertTrue(controller.state.value.history.first().pinned)

        // Delete c2 -> removed from history
        val c2 = controller.state.value.history.first { it.conversationId == "c2" }
        assertTrue(controller.deleteSession(c2))
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_SESSION_META_RESULT, agentId = "opencode", conversationId = "c2", deleted = true)),
        )
        assertEquals(1, controller.state.value.history.size)

        // Markdown export works
        assertTrue(controller.formatTranscriptMarkdown().contains("# DeskPeer AI Agent Transcript"))
    }
}
