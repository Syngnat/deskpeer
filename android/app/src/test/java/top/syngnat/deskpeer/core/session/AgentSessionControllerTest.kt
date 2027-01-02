package top.syngnat.deskpeer.core.session

import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.AgentCatalog
import top.syngnat.deskpeer.core.model.AgentDescriptor
import top.syngnat.deskpeer.core.model.AgentDirEntry
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.model.AgentHistoryMessage
import top.syngnat.deskpeer.core.model.AgentHistoryToolItem
import top.syngnat.deskpeer.core.model.AgentMessage
import top.syngnat.deskpeer.core.model.AgentStreamEvent
import top.syngnat.deskpeer.core.model.Wire

class AgentSessionControllerTest {
    private val claude = AgentDescriptor(
        id = "claude",
        name = "Claude Code",
        available = true,
        supportsStream = true,
        supportsPty = true,
        modes = listOf("acceptEdits", "plan"),
        defaultMode = "acceptEdits",
    )
    private val codex = AgentDescriptor(
        id = "codex",
        name = "Codex CLI",
        available = true,
        supportsStream = true,
        supportsPty = true,
        modes = listOf("workspace-write", "read-only"),
        defaultMode = "workspace-write",
    )
    private val disabledGemini = AgentDescriptor(
        id = "gemini",
        name = "Gemini CLI",
        available = true,
        disabled = true,
        statusReason = "Disabled in host settings",
        supportsStream = true,
        supportsPty = true,
    )

    private fun encode(msg: AgentMessage): String =
        Wire.json.encodeToString(AgentMessage.serializer(), msg)

    @Test fun ptyResizeIsDeferredUntilReadyAndStaleReadyExitOutputAreDropped() {
        val sent = mutableListOf<AgentMessage>()
        val scheduled = mutableListOf<() -> Unit>()
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> scheduled += block },
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(claude, codex),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                    ),
                ),
            ),
        )

        controller.switchAgentMode(AgentInteractionMode.PTY)
        val openMsg = sent.last()
        assertEquals(Wire.AGENT_MSG_PTY_OPEN, openMsg.type)
        assertTrue(controller.state.value.ptyOpening)
        assertFalse(controller.state.value.ptyReady)

        // Input before pty_ready must be rejected
        assertFalse(controller.sendAgentPtyText("ls\r"))
        assertFalse(sent.any { it.type == Wire.AGENT_MSG_PTY_INPUT })

        // Resize while ptyOpening must NOT send pty_resize immediately
        controller.resizeAgentPty(120, 40)
        assertFalse(sent.any { it.type == Wire.AGENT_MSG_PTY_RESIZE })

        // Stale pty_ready with wrong requestId is ignored
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = "stale-req", cols = 80, rows = 28)),
        )
        assertFalse(controller.state.value.ptyReady)
        assertTrue(controller.state.value.ptyOpening)

        // Stale pty_exit with wrong requestId is ignored
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_PTY_EXIT, requestId = "stale-req", exitCode = 9)),
        )
        assertFalse(controller.state.value.ptyExited)
        assertTrue(controller.state.value.ptyOpening)

        // Stale pty_output while waiting for fresh pty_ready is ignored
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_OUTPUT,
                    data = AgentMessage.encodePtyData("stale-frame".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        assertTrue(scheduled.isEmpty())

        // Matching pty_ready flips ptyReady=true and emits ONE deferred resize (80x28 -> 120x40)
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = openMsg.requestId, cols = 80, rows = 28)),
        )
        assertTrue(controller.state.value.ptyReady)
        assertFalse(controller.state.value.ptyOpening)
        val resizeFrames = sent.filter { it.type == Wire.AGENT_MSG_PTY_RESIZE }
        assertEquals(1, resizeFrames.size)
        assertEquals(120, resizeFrames[0].cols)
        assertEquals(40, resizeFrames[0].rows)

        // Input works once ptyReady is true
        assertTrue(controller.sendAgentPtyText("pwd\r"))
        assertEquals(Wire.AGENT_MSG_PTY_INPUT, sent.last().type)

        // Matching pty_exit marks exited and blocks subsequent PTY input
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_PTY_EXIT, requestId = openMsg.requestId, exitCode = 0)),
        )
        assertTrue(controller.state.value.ptyExited)
        assertFalse(controller.state.value.ptyReady)
        assertFalse(controller.sendAgentPtyText("after-exit\r"))
    }

    @Test fun selectAgentAfterPtyExitResetsTerminalStateBeforeOpeningNewPty() {
        val sent = mutableListOf<AgentMessage>()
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
                        agents = listOf(claude, codex),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                    ),
                ),
            ),
        )
        controller.switchAgentMode(AgentInteractionMode.PTY)
        val open1 = sent.last()
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = open1.requestId, cols = 80, rows = 28)))
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_OUTPUT,
                    data = AgentMessage.encodePtyData("old claude output".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_PTY_EXIT, requestId = open1.requestId, exitCode = 1)))
        assertTrue(controller.state.value.ptyExited)
        assertEquals(1, controller.state.value.ptyExitCode)
        assertTrue(controller.state.value.ptyLines.any { it.contains("old claude output") })

        // Switch to codex after PTY exited (ptyOpenActive was false!): must clear exited state & old output
        controller.selectAgent("codex")
        val st = controller.state.value
        assertEquals("codex", st.selectedAgentId)
        assertFalse(st.ptyExited)
        assertNull(st.ptyExitCode)
        assertTrue(st.ptyLines.isEmpty())
        assertTrue(st.ptyOpening)
        assertEquals(Wire.AGENT_MSG_PTY_OPEN, sent.last().type)
        assertEquals("codex", sent.last().agentId)
    }

    @Test fun ptyOpenErrorAndChannelCloseClearOpeningAndReadyFlags() {
        val sent = mutableListOf<AgentMessage>()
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
                    catalog = AgentCatalog(agents = listOf(claude), allowedRoots = listOf("/work"), defaultAgentId = "claude", defaultCwd = "/work"),
                ),
            ),
        )
        controller.switchAgentMode(AgentInteractionMode.PTY)
        val open1 = sent.last()
        assertTrue(controller.state.value.ptyOpening)

        // Host fails pty_open with AGENT_MSG_ERROR
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_ERROR, requestId = open1.requestId, errorCode = "pty_not_supported", error = "no pty")),
        )
        assertFalse(controller.state.value.ptyOpening)
        assertFalse(controller.state.value.ptyReady)

        // Reopen succeeds, then channel closes -> must clear ptyReady/ptyOpening
        controller.restartAgentPty()
        val open2 = sent.last()
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = open2.requestId, cols = 80, rows = 28)))
        assertTrue(controller.state.value.ptyReady)

        controller.onChannelClosed()
        assertFalse(controller.state.value.ptyReady)
        assertFalse(controller.state.value.ptyOpening)
    }

    @Test fun catalogErrorRetryRefreshAddRootAndListDirsRequestIdWork() {
        val sent = mutableListOf<AgentMessage>()
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
            resolveErrorCode = { code -> if (code == "disabled") "LOCALIZED_DISABLED" else null },
        )

        // Initial catalog fails -> stops spinner, exposes catalogError
        controller.onChannelOpen()
        val initialReq = sent.last()
        assertTrue(controller.state.value.catalogLoading)
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_ERROR, requestId = initialReq.requestId, errorCode = "disabled")),
        )
        assertFalse(controller.state.value.catalogLoaded)
        assertFalse(controller.state.value.catalogLoading)
        assertEquals("LOCALIZED_DISABLED", controller.state.value.catalogError)

        // Retry via refreshCatalog sends refresh = true
        assertTrue(controller.refreshCatalog())
        val refreshReq = sent.last()
        assertEquals(Wire.AGENT_MSG_CATALOG, refreshReq.type)
        assertEquals(true, refreshReq.refresh)

        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    requestId = refreshReq.requestId,
                    catalog = AgentCatalog(
                        agents = listOf(claude, disabledGemini),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        canManageRoots = true,
                    ),
                ),
            ),
        )
        assertTrue(controller.state.value.catalogLoaded)
        assertNull(controller.state.value.catalogError)

        // list_dirs tracks requestId and drops out-of-order stale response
        controller.listAgentDirs("/work/a")
        val reqA = sent.last().requestId!!
        controller.listAgentDirs("/work/b")
        val reqB = sent.last().requestId!!

        // Stale response for reqA arrives AFTER reqB was issued -> dropped!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_DIRS,
                    requestId = reqA,
                    cwd = "/work/a",
                    dirs = listOf(AgentDirEntry("stale", "/work/a/stale")),
                ),
            ),
        )
        assertTrue(controller.state.value.dirsLoading)
        assertTrue(controller.state.value.dirs.isEmpty())

        // Fresh response for reqB arrives -> applied!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_DIRS,
                    requestId = reqB,
                    cwd = "/work/b",
                    dirs = listOf(AgentDirEntry("fresh", "/work/b/fresh")),
                ),
            ),
        )
        assertFalse(controller.state.value.dirsLoading)
        assertEquals(listOf("fresh"), controller.state.value.dirs.map { it.name })

        // add_root sends AGENT_MSG_ADD_ROOT and auto-selects newly authorized root upon catalog update
        assertTrue(controller.addAgentRoot("/extra/project"))
        val addRootReq = sent.last()
        assertEquals(Wire.AGENT_MSG_ADD_ROOT, addRootReq.type)
        assertEquals("/extra/project", addRootReq.cwd)
        assertEquals("/extra/project", controller.state.value.addingRootPath)

        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    requestId = addRootReq.requestId,
                    catalog = AgentCatalog(
                        agents = listOf(claude),
                        allowedRoots = listOf("/work", "/extra/project"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        canManageRoots = true,
                    ),
                ),
            ),
        )
        assertNull(controller.state.value.addingRootPath)
        assertEquals("/extra/project", controller.state.value.selectedCwd)
    }

    @Test fun sendFailureRollbackOversizeInboundAndSnapshotRestoreWork() {
        var allowSend = true
        val sent = mutableListOf<ByteArray>()
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                if (!allowSend) return@AgentSessionController false
                sent += bytes
                true
            },
            postDelayedMain = { _, block -> block() },
            channelClosedErrorMessage = { "CH_CLOSED" },
            workspaceRequiredErrorMessage = { "NEED_WS" },
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(claude, codex),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                    ),
                ),
            ),
        )

        // Synchronous send failure returns false and rolls back cleanly
        allowSend = false
        assertFalse(controller.sendAgentPrompt("hello"))
        assertTrue(controller.state.value.messages.isEmpty())
        assertNull(controller.state.value.activeRunId)
        assertEquals("CH_CLOSED", controller.state.value.error)

        // Async onSendFailed rolls back failed run without losing prior state
        allowSend = true
        assertTrue(controller.sendAgentPrompt("first"))
        val firstPayload = sent.last()
        controller.onSendFailed(firstPayload, channelClosed = false)
        assertTrue(controller.state.value.messages.isEmpty())
        assertNull(controller.state.value.activeRunId)

        // Successful run + conversation context + snapshot restore across reconnect
        assertTrue(controller.sendAgentPrompt("persist me"))
        val runId = controller.state.value.activeRunId!!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_SESSION_INIT, conversationId = "conv-keep"),
                ),
            ),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "partial answer"),
                ),
            ),
        )

        // Oversized inbound frame (>58 KiB) must be dropped cleanly
        val hugeText = "a".repeat(Wire.AGENT_MAX_MESSAGE_BYTES + 200)
        controller.handleRawMessage("""{"type":"event","run_id":"$runId","event":{"kind":"text_delta","text":"$hugeText"}}""")
        assertEquals("partial answer", controller.state.value.messages.last().text)

        // Export snapshot & restore into fresh controller (simulating foreground reconnect)
        val snap = controller.exportSnapshot()
        val restored = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { true },
            postDelayedMain = { _, block -> block() },
            initialSnapshot = snap,
        )
        assertEquals("claude", restored.state.value.selectedAgentId)
        assertEquals("/work", restored.state.value.selectedCwd)
        assertEquals("conv-keep", restored.state.value.conversationId)
        assertEquals(2, restored.state.value.messages.size)
        // Interrupted streaming message settled on restore
        assertFalse(restored.state.value.messages.last().streaming)

        // After reconnect catalog arrives, preserved conversation & agent remain intact
        restored.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(claude, codex),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "codex",
                        defaultCwd = "/work",
                    ),
                ),
            ),
        )
        assertEquals("claude", restored.state.value.selectedAgentId)
        assertEquals("conv-keep", restored.state.value.conversationId)
        assertEquals(2, restored.state.value.messages.size)

        // History item with disabled agent is rejected by controller
        assertFalse(
            restored.openAgentConversation(
                AgentHistoryItem(agentId = "gemini", cwd = "/work", conversationId = "c-bad"),
            ),
        )
        assertNotNull(agentErrorStringRes("workspace_not_allowed"))
        assertNotNull(agentErrorStringRes("forbidden"))
        assertNotNull(agentErrorStringRes("pty_not_active"))
        assertNull(agentErrorStringRes("unknown_custom_code"))
    }

    @Test fun onChannelClosedSettlesActiveRunAndToolsAndDiscardsLateEvents() {
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { true },
            postDelayedMain = { _, block -> block() },
            channelClosedErrorMessage = { "CHANNEL_LOST" },
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(agents = listOf(claude), allowedRoots = listOf("/work"), defaultAgentId = "claude", defaultCwd = "/work"),
                ),
            ),
        )
        assertTrue(controller.sendAgentPrompt("run build"))
        val runId = controller.state.value.activeRunId!!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TOOL_START, toolId = "t-build", toolName = "gradle"),
                ),
            ),
        )
        assertTrue(controller.state.value.messages.last().streaming)
        assertEquals(AgentToolStatus.RUNNING, controller.state.value.messages.last().tools.single().status)

        // 2.1: Channel closes mid-run -> active run and running tools settle immediately!
        controller.onChannelClosed()
        val afterClose = controller.state.value
        assertNull(afterClose.activeRunId)
        assertFalse(afterClose.isRunning)
        assertEquals("CHANNEL_LOST", afterClose.error)
        assertTrue(runId in afterClose.discardedRunIds)
        val settledAssistant = afterClose.messages.last()
        assertFalse(settledAssistant.streaming)
        assertEquals("CHANNEL_LOST", settledAssistant.error)
        assertEquals(AgentToolStatus.ERROR, settledAssistant.tools.single().status)

        // Late event from the settled run must be ignored
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "late ghost"),
                ),
            ),
        )
        assertEquals("", controller.state.value.messages.last().text)
    }

    @Test fun symlinkResolvedAddRootAutoSelectsCanonicalRootAndClearsStaleDirs() {
        val sent = mutableListOf<AgentMessage>()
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
                        agents = listOf(claude),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        canManageRoots = true,
                    ),
                ),
            ),
        )
        controller.listAgentDirs("/work")
        val dirsReq = sent.last().requestId!!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_DIRS,
                    requestId = dirsReq,
                    cwd = "/work",
                    dirs = listOf(AgentDirEntry("old-sub", "/work/old-sub")),
                ),
            ),
        )
        assertEquals("/work", controller.state.value.dirsLoadedFor)
        assertEquals(1, controller.state.value.dirs.size)

        // 1.2 & 1.3: Request /tmp/link, host resolves symlink to /private/tmp/real
        assertTrue(controller.addAgentRoot("/tmp/link"))
        val addReq = sent.last()
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    requestId = addReq.requestId,
                    catalog = AgentCatalog(
                        agents = listOf(claude),
                        allowedRoots = listOf("/work", "/private/tmp/real"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        canManageRoots = true,
                    ),
                ),
            ),
        )
        val st = controller.state.value
        assertNull(st.addingRootPath)
        assertEquals("/private/tmp/real", st.selectedCwd)
        assertEquals("/private/tmp/real", st.browsingDir)
        assertTrue("stale dirs from previous root must be cleared on browsingDir change", st.dirs.isEmpty())
        assertEquals("", st.dirsLoadedFor)
    }

    @Test fun requestScopedErrorIsolationAndEmptyWorkspacePtyGuardWork() {
        val sent = mutableListOf<AgentMessage>()
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
            workspaceRequiredErrorMessage = { "SELECT_WORKSPACE_FIRST" },
        )

        // 3.6: Empty workspace blocks switching to PTY instead of hanging on "Starting terminal..."
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(agents = listOf(claude), allowedRoots = emptyList(), defaultAgentId = "claude"),
                ),
            ),
        )
        controller.switchAgentMode(AgentInteractionMode.PTY)
        assertEquals(AgentInteractionMode.CHAT, controller.state.value.interactionMode)
        assertFalse(controller.state.value.ptyOpening)
        assertEquals("SELECT_WORKSPACE_FIRST", controller.state.value.error)
        assertFalse(sent.any { it.type == Wire.AGENT_MSG_PTY_OPEN })

        // Authorize workspace and enter PTY
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(agents = listOf(claude), allowedRoots = listOf("/work"), defaultAgentId = "claude", defaultCwd = "/work"),
                ),
            ),
        )
        controller.switchAgentMode(AgentInteractionMode.PTY)
        val openMsg = sent.last()
        assertTrue(controller.state.value.ptyOpening)

        // 2.3: Non-PTY list_dirs error arriving while ptyOpening == true MUST NOT clobber ptyOpening!
        controller.listAgentDirs("/forbidden")
        val listReq = sent.last().requestId!!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_ERROR,
                    requestId = listReq,
                    errorCode = "workspace_not_allowed",
                    error = "bad dir",
                ),
            ),
        )
        assertFalse(controller.state.value.dirsLoading)
        assertTrue("non-PTY error must not clear ptyOpening", controller.state.value.ptyOpening)

        // Matching pty_ready brings PTY online
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = openMsg.requestId, cols = 80, rows = 28)),
        )
        assertTrue(controller.state.value.ptyReady)

        // Non-PTY error while ptyReady == true MUST NOT disable active PTY!
        controller.listAgentDirs("/forbidden2")
        val listReq2 = sent.last().requestId!!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_ERROR,
                    requestId = listReq2,
                    errorCode = "workspace_not_allowed",
                    error = "bad dir 2",
                ),
            ),
        )
        assertTrue("non-PTY error must not kill ptyReady", controller.state.value.ptyReady)
        assertTrue(controller.sendAgentPtyText("ok\r"))

        // Mid-PTY revocation (un-tagged disabled error while PTY active) MUST clear ptyReady and disable input!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_ERROR,
                    errorCode = "disabled",
                    error = "Agent disabled",
                ),
            ),
        )
        assertFalse(controller.state.value.ptyReady)
        assertFalse(controller.state.value.ptyOpening)
        assertFalse(controller.sendAgentPtyText("blocked\r"))
    }

    @Test fun stalePtyOutputDroppedPolicyRevocationWithRequestIdClearsPtyAndDecckmSynced() {
        val sent = mutableListOf<AgentMessage>()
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
                        agents = listOf(claude, codex),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                    ),
                ),
            ),
        )

        // Open PTY #1 (claude), then switch to PTY #2 (codex)
        controller.switchAgentMode(AgentInteractionMode.PTY)
        val open1Req = sent.last().requestId!!
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = open1Req, cols = 80, rows = 28)))
        controller.selectAgent("codex")
        val open2Req = sent.last().requestId!!
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = open2Req, cols = 80, rows = 28)))
        assertTrue(controller.state.value.ptyReady)

        // Stale pty_output tagged with open1Req MUST be dropped while open2Req is active
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_OUTPUT,
                    requestId = open1Req,
                    data = AgentMessage.encodePtyData("stale-claude-output".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        assertTrue(controller.state.value.ptyLines.isEmpty())

        // Matching pty_output renders cleanly and DECCKM toggles ptyAppCursorKeys
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_OUTPUT,
                    requestId = open2Req,
                    data = AgentMessage.encodePtyData("\u001b[?1hcodex-live".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        assertEquals(listOf("codex-live"), controller.state.value.ptyLines)
        assertTrue(controller.state.value.ptyAppCursorKeys)

        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_OUTPUT,
                    requestId = open2Req,
                    data = AgentMessage.encodePtyData("\u001b[?1l".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        assertFalse(controller.state.value.ptyAppCursorKeys)

        // Policy revocation error codes clear active PTY even when tagged with a non-null requestId!
        for (code in listOf("disabled", "agent_not_enabled", "agent_not_allowed", "no_allowed_roots", "workspace_not_allowed")) {
            controller.restartAgentPty()
            val req = sent.last().requestId!!
            controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = req, cols = 80, rows = 28)))
            assertTrue("expected ready before $code", controller.state.value.ptyReady)

            controller.handleRawMessage(
                encode(
                    AgentMessage(
                        type = Wire.AGENT_MSG_ERROR,
                        requestId = "other-req-$code",
                        errorCode = code,
                        error = "revoked: $code",
                    ),
                ),
            )
            assertFalse("policy revocation '$code' must clear ptyReady", controller.state.value.ptyReady)
            assertFalse("policy revocation '$code' must block PTY input", controller.sendAgentPtyText("x\r"))
        }
    }

    @Test fun switchAgentModePreservesRunningStreamAndLivePtyUntilExplicitExit() {
        val sent = mutableListOf<AgentMessage>()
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
                        agents = listOf(claude, codex),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                    ),
                ),
            ),
        )

        // Start a streaming turn in Chat mode, then switch to PTY and back:
        // neither active stream nor live PTY may be killed across view switches.
        assertTrue(controller.sendAgentPrompt("keep streaming"))
        val activeRun = controller.state.value.activeRunId
        assertTrue(!activeRun.isNullOrBlank())

        controller.switchAgentMode(AgentInteractionMode.PTY)
        assertFalse("switching to PTY must not cancel running stream", sent.any { it.type == Wire.AGENT_MSG_CANCEL })
        assertEquals(activeRun, controller.state.value.activeRunId)
        val open1 = sent.last { it.type == Wire.AGENT_MSG_PTY_OPEN }
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = open1.requestId, cols = 80, rows = 28)))
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_OUTPUT,
                    requestId = open1.requestId,
                    data = AgentMessage.encodePtyData("live-pty-screen".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        assertTrue(controller.state.value.ptyReady)

        // Toggle back to Chat: PTY must stay alive (no pty_close), stream stays running, history requested for selected agent.
        sent.clear()
        controller.switchAgentMode(AgentInteractionMode.CHAT)
        assertFalse("switching back to Chat must not close PTY", sent.any { it.type == Wire.AGENT_MSG_PTY_CLOSE })
        assertTrue(controller.state.value.ptyReady)
        assertEquals(activeRun, controller.state.value.activeRunId)
        val histReq = sent.lastOrNull { it.type == Wire.AGENT_MSG_HISTORY_LIST }
        assertEquals("claude", histReq?.agentId)

        // Toggle back to PTY: reuses existing live PTY without sending a second pty_open!
        sent.clear()
        controller.switchAgentMode(AgentInteractionMode.PTY)
        assertFalse("returning to PTY must reuse live process", sent.any { it.type == Wire.AGENT_MSG_PTY_OPEN })
        assertTrue(controller.state.value.ptyLines.any { it.contains("live-pty-screen") })

        // Explicit exitAgentPty() closes the PTY and returns to Chat.
        sent.clear()
        controller.exitAgentPty()
        assertTrue("explicit exit must send pty_close", sent.any { it.type == Wire.AGENT_MSG_PTY_CLOSE })
        assertEquals(AgentInteractionMode.CHAT, controller.state.value.interactionMode)
        assertFalse(controller.state.value.ptyReady)
    }

    @Test fun openAgentConversationLoadsHistoryTranscriptAndRestartsPtyOnConvChange() {
        val sent = mutableListOf<AgentMessage>()
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { raw ->
                sent += Wire.json.decodeFromString<AgentMessage>(String(raw, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, _ -> },
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(claude),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                    ),
                ),
            ),
        )

        // Open blank PTY first, then return to Chat.
        controller.switchAgentMode(AgentInteractionMode.PTY)
        val firstOpen = sent.last { it.type == Wire.AGENT_MSG_PTY_OPEN }
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = firstOpen.requestId, cols = 80, rows = 28)))
        controller.switchAgentMode(AgentInteractionMode.CHAT)

        // Open a history conversation -> sends history_load and restores messages when history_messages arrives.
        sent.clear()
        assertTrue(
            controller.openAgentConversation(
                AgentHistoryItem(
                    agentId = "claude",
                    cwd = "/work",
                    conversationId = "conv-hist-42",
                    title = "Pull Code And Install Deskpeer",
                    source = "native",
                    origin = "client",
                ),
            ),
        )
        val loadReq = sent.lastOrNull { it.type == Wire.AGENT_MSG_HISTORY_LOAD }
        assertNotNull(loadReq)
        assertEquals("conv-hist-42", loadReq!!.conversationId)

        // Mismatched requestId is ignored.
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    requestId = "stale-req",
                    agentId = "claude",
                    conversationId = "conv-hist-42",
                    messages = listOf(AgentHistoryMessage(role = "user", text = "stale")),
                ),
            ),
        )
        assertTrue(controller.state.value.messages.isEmpty())

        // Matching history_messages populates chat timeline.
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    requestId = loadReq.requestId,
                    agentId = "claude",
                    conversationId = "conv-hist-42",
                    hasMore = false,
                    totalMessages = 2,
                    messages = listOf(
                        AgentHistoryMessage(role = "user", text = "Pull code and build"),
                        AgentHistoryMessage(
                            role = "assistant",
                            text = "Done building DeskPeer.",
                            thinking = "Inspecting workspace.",
                            model = "claude-sonnet",
                            tools = listOf(AgentHistoryToolItem(name = "bash", summary = "git pull", status = "success")),
                        ),
                    ),
                ),
            ),
        )
        assertEquals(2, controller.state.value.messages.size)
        assertEquals(AgentMessageRole.USER, controller.state.value.messages[0].role)
        assertEquals("Pull code and build", controller.state.value.messages[0].text)
        assertEquals(AgentMessageRole.ASSISTANT, controller.state.value.messages[1].role)
        assertEquals("Done building DeskPeer.", controller.state.value.messages[1].text)
        assertEquals(1, controller.state.value.messages[1].tools.size)

        // Live server-pushed refresh updates active external conversation in-place and preserves RUNNING tool status.
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    refresh = true,
                    inProgress = true,
                    agentId = "claude",
                    conversationId = "conv-hist-42",
                    messages = listOf(
                        AgentHistoryMessage(role = "user", text = "Pull code and build"),
                        AgentHistoryMessage(
                            role = "assistant",
                            text = "Still running full test suite…",
                            inProgress = true,
                            tools = listOf(
                                AgentHistoryToolItem(name = "file_change", summary = "main.go", status = "success"),
                                AgentHistoryToolItem(name = "commandExecution", summary = "go test ./...", status = "running"),
                            ),
                        ),
                    ),
                ),
            ),
        )
        assertTrue(controller.state.value.messages[1].streaming)
        assertEquals("Still running full test suite…", controller.state.value.messages[1].text)
        assertEquals(AgentToolStatus.RUNNING, controller.state.value.messages[1].tools[1].status)
        assertEquals(AgentToolCategory.EDIT, classifyAgentTool(controller.state.value.messages[1].tools[0]))
        assertEquals(AgentToolCategory.RUN, classifyAgentTool(controller.state.value.messages[1].tools[1]))
        assertEquals(AgentToolCategory.RUN, classifyAgentTool(AgentToolCard(id = "ws", name = "write_stdin")))
        assertEquals(AgentToolCategory.READ, classifyAgentTool(AgentToolCard(id = "gf", name = "get_file")))

        // Tool activity summary filters meta-tools, counts comma-joined multi-file edits, and tracks active state.
        val actSummary = summarizeAgentToolActivity(
            tools = listOf(
                AgentToolCard(id = "m1", name = "update_focus", summary = "Running"),
                AgentToolCard(id = "m2", name = "update_steps", summary = "step 1"),
                AgentToolCard(id = "e1", name = "fileChange", summary = "a.go, b.go", status = AgentToolStatus.DONE),
                AgentToolCard(id = "r1", name = "write_stdin", summary = "go test ./...", status = AgentToolStatus.RUNNING),
            ),
            streaming = false,
        )
        assertEquals(2, actSummary.visibleCount)
        assertEquals(2, actSummary.editedFiles)
        assertEquals(1, actSummary.commandsRun)
        assertTrue(actSummary.isActive)

        // Mismatched conversation refresh must be ignored.
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    refresh = true,
                    inProgress = false,
                    agentId = "claude",
                    conversationId = "other-conv-99",
                    messages = listOf(AgentHistoryMessage(role = "user", text = "wrong conv")),
                ),
            ),
        )
        assertEquals(2, controller.state.value.messages.size)
        assertTrue(controller.state.value.messages[1].streaming)

        // Trailing-user active snapshot retains settled hist-1..hist-2 prefix, synthesizes hist-live placeholder, and anchors IDs to totalMessages.
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    refresh = true,
                    inProgress = true,
                    totalMessages = 10,
                    agentId = "claude",
                    conversationId = "conv-hist-42",
                    messages = listOf(AgentHistoryMessage(role = "user", text = "Next prompt")),
                ),
            ),
        )
        assertEquals(4, controller.state.value.messages.size)
        assertEquals("hist-1", controller.state.value.messages[0].id)
        assertEquals("hist-2", controller.state.value.messages[1].id)
        assertFalse(controller.state.value.messages[1].streaming)
        assertEquals("hist-10", controller.state.value.messages[2].id)
        assertEquals("hist-live", controller.state.value.messages[3].id)
        assertTrue(controller.state.value.messages[3].streaming)

        // Final completion refresh settles streaming to false while retaining hist-1..hist-2 prefix.
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    refresh = true,
                    inProgress = false,
                    totalMessages = 11,
                    agentId = "claude",
                    conversationId = "conv-hist-42",
                    messages = listOf(
                        AgentHistoryMessage(role = "user", text = "Next prompt"),
                        AgentHistoryMessage(role = "assistant", text = "All settled.", inProgress = false),
                    ),
                ),
            ),
        )
        assertEquals(4, controller.state.value.messages.size)
        assertEquals("hist-11", controller.state.value.messages[3].id)
        assertFalse(controller.state.value.messages[3].streaming)

        // Active DeskPeer run rejects incoming history refresh pushes.
        assertTrue(controller.sendAgentPrompt("run locally"))
        val countDuringRun = controller.state.value.messages.size
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    refresh = true,
                    inProgress = false,
                    agentId = "claude",
                    conversationId = "conv-hist-42",
                    messages = listOf(AgentHistoryMessage(role = "user", text = "clobber")),
                ),
            ),
        )
        assertEquals(countDuringRun, controller.state.value.messages.size)
        controller.cancelAgentRun()

        // Switch to PTY -> must open with conversationId = conv-hist-42.
        sent.clear()
        controller.switchAgentMode(AgentInteractionMode.PTY)
        val ptyOpen = sent.lastOrNull { it.type == Wire.AGENT_MSG_PTY_OPEN }
        assertNotNull(ptyOpen)
        assertEquals("conv-hist-42", ptyOpen!!.conversationId)

        // Starting a new chat must ignore late refresh pushes from the previous conversation.
        controller.newAgentConversation()
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    refresh = true,
                    inProgress = true,
                    agentId = "claude",
                    conversationId = "conv-hist-42",
                    messages = listOf(AgentHistoryMessage(role = "user", text = "stale push")),
                ),
            ),
        )
        assertTrue(controller.state.value.messages.isEmpty())
    }

    @Test fun modelAndReasoningEffortSelectionClampsAndSendsInRunAndPty() {
        val sent = mutableListOf<AgentMessage>()
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { raw ->
                sent += Wire.json.decodeFromString<AgentMessage>(String(raw, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, _ -> },
        )
        val codexDesc = AgentDescriptor(
            id = "codex",
            name = "Codex CLI",
            kind = "codex",
            available = true,
            supportsStream = true,
            supportsPty = true,
            defaultModel = "gpt-5.4",
            reasoningEfforts = listOf("low", "medium", "high", "xhigh"),
            defaultEffort = "medium",
            models = listOf(
                top.syngnat.deskpeer.core.model.AgentModelOption(
                    id = "gpt-5.4",
                    label = "GPT-5.4",
                    supportedEfforts = listOf("low", "medium", "high", "xhigh"),
                    defaultEffort = "medium",
                ),
                top.syngnat.deskpeer.core.model.AgentModelOption(
                    id = "gpt-5.4-mini",
                    label = "GPT-5.4 Mini",
                    supportedEfforts = listOf("low", "medium"),
                    defaultEffort = "low",
                ),
            ),
            slashCommands = listOf(
                top.syngnat.deskpeer.core.model.AgentSlashCommandInfo(command = "/plan", description = "Enter planning mode"),
            ),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(codexDesc, claude),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "codex",
                        defaultCwd = "/work",
                    ),
                ),
            ),
        )

        controller.selectAgentModel("gpt-5.4")
        controller.selectAgentEffort("xhigh")
        assertEquals("gpt-5.4", controller.state.value.selectedModel)
        assertEquals("xhigh", controller.state.value.selectedEffort)

        assertTrue(controller.sendAgentPrompt("check model flag"))
        val runMsg = sent.lastOrNull { it.type == Wire.AGENT_MSG_RUN }
        assertNotNull(runMsg)
        assertEquals("gpt-5.4", runMsg!!.model)
        assertEquals("xhigh", runMsg.reasoningEffort)

        sent.clear()
        controller.switchAgentMode(AgentInteractionMode.PTY)
        val ptyOpen = sent.lastOrNull { it.type == Wire.AGENT_MSG_PTY_OPEN }
        assertNotNull(ptyOpen)
        assertEquals("gpt-5.4", ptyOpen!!.model)
        assertEquals("xhigh", ptyOpen.reasoningEffort)

        // Switching to narrower model clamps unsupported xhigh effort.
        controller.selectAgentModel("gpt-5.4-mini")
        assertEquals("gpt-5.4-mini", controller.state.value.selectedModel)
        assertEquals("", controller.state.value.selectedEffort)

        // Switching to another agent isolates model/effort per agent.
        controller.selectAgent("claude")
        assertEquals("", controller.state.value.selectedModel)
        controller.selectAgent("codex")
        assertEquals("gpt-5.4-mini", controller.state.value.selectedModel)

        // Slash matching supports Chinese full-width slash '／' and merges CLI commands.
        val fullWidthMatches = AgentSlashCommand.matchingAll("／", codexDesc.slashCommands)
        assertTrue(fullWidthMatches.any { it.command == "/plan" && it.isCli })
        assertTrue(fullWidthMatches.any { it.command == "/diff" && !it.isCli })
        val planOnly = AgentSlashCommand.matchingAll("／pl", codexDesc.slashCommands)
        assertEquals(listOf("/plan"), planOnly.map { it.command })
    }

    @Test fun singleRunWorktreeRoutesGitDiffStatusCommitAndReadFileToWorktreeCwd() {
        val sent = mutableListOf<AgentMessage>()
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
                        agents = listOf(claude),
                        allowedRoots = listOf("/repo"),
                        defaultAgentId = "claude",
                        defaultCwd = "/repo",
                    ),
                ),
            ),
        )

        controller.setUseWorktree(true)
        assertTrue(controller.sendAgentPrompt("Edit files in isolated worktree"))
        val runMsg = sent.last { it.type == Wire.AGENT_MSG_RUN }
        assertEquals("/repo", runMsg.cwd)
        assertEquals(true, runMsg.useWorktree)

        val wtPath = "/repo/.deskpeer-worktrees/claude-wt-99"
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runMsg.runId,
                    taskId = runMsg.runId,
                    cwd = wtPath,
                    worktreePath = wtPath,
                    branch = "dp/claude-wt-99",
                    event = AgentStreamEvent(
                        kind = Wire.AGENT_EVENT_STATUS,
                        status = "Isolated Git worktree ready: dp/claude-wt-99",
                    ),
                ),
            ),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runMsg.runId,
                    taskId = runMsg.runId,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TURN_DONE, conversationId = "conv-wt"),
                ),
            ),
        )
        assertEquals(wtPath, controller.state.value.activeWorktreePath)

        sent.clear()
        assertTrue(controller.requestGitDiff())
        assertEquals(wtPath, sent.last { it.type == Wire.AGENT_MSG_GIT_DIFF }.cwd)

        assertTrue(controller.requestGitStatus())
        assertEquals(wtPath, sent.last { it.type == Wire.AGENT_MSG_GIT_STATUS }.cwd)

        assertTrue(controller.stageGitFile("a.kt", staged = true))
        assertEquals(wtPath, sent.last { it.type == Wire.AGENT_MSG_GIT_STAGE }.cwd)

        assertTrue(controller.commitGit("feat: worktree commit"))
        assertEquals(wtPath, sent.last { it.type == Wire.AGENT_MSG_GIT_COMMIT }.cwd)

        assertTrue(controller.readWorkspaceFile("a.kt", startLine = 1, maxLines = 50))
        assertEquals(wtPath, sent.last { it.type == Wire.AGENT_MSG_READ_FILE }.cwd)

        // Worktree apply itself still targets main repo selectedCwd with worktreePath = wtPath
        assertTrue(controller.applyWorktree(wtPath))
        val applyMsg = sent.last { it.type == Wire.AGENT_MSG_WORKTREE_APPLY }
        assertEquals("/repo", applyMsg.cwd)
        assertEquals(wtPath, applyMsg.worktreePath)

        // After worktree_action_result ok=true, inspection routes back to /repo
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_WORKTREE_ACTION_RESULT,
                    cwd = "/repo",
                    worktreePath = wtPath,
                    ok = true,
                    message = "Applied isolated worktree",
                    worktrees = emptyList(),
                ),
            ),
        )
        assertEquals("", controller.state.value.activeWorktreePath)
        assertTrue(controller.requestGitDiff())
        assertEquals("/repo", sent.last { it.type == Wire.AGENT_MSG_GIT_DIFF }.cwd)
    }

    @Test fun externalInProgressQueuesDefaultSendAutoDrainsOnCompletionAndSendNowSettlesLiveBubble() {
        val sent = mutableListOf<AgentMessage>()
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
                        agents = listOf(claude),
                        allowedRoots = listOf("/repo"),
                        defaultAgentId = "claude",
                        defaultCwd = "/repo",
                        supportsTasks = true,
                    ),
                ),
            ),
        )

        // Open an externally running conversation
        assertTrue(
            controller.openAgentConversation(
                AgentHistoryItem(agentId = "claude", cwd = "/repo", conversationId = "conv-ext", title = "External"),
            ),
        )
        val loadReq = sent.last { it.type == Wire.AGENT_MSG_HISTORY_LOAD }
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    requestId = loadReq.requestId,
                    conversationId = "conv-ext",
                    inProgress = true,
                    totalMessages = 2,
                    messages = listOf(
                        AgentHistoryMessage(role = "user", text = "External prompt"),
                        AgentHistoryMessage(
                            role = "assistant",
                            text = "External streaming...",
                            inProgress = true,
                            tools = listOf(AgentHistoryToolItem(name = "bash", summary = "sleep 5", status = "running")),
                        ),
                    ),
                ),
            ),
        )
        assertTrue(controller.state.value.externalInProgress)
        assertTrue(controller.state.value.messages.last().streaming)

        // Default send queues while external CLI is running instead of spawning colliding run
        sent.clear()
        assertTrue(controller.sendAgentPrompt("Queued follow-up"))
        assertTrue(sent.none { it.type == Wire.AGENT_MSG_RUN })
        assertEquals(listOf("Queued follow-up"), controller.state.value.queuedPrompts)

        // When refresh=true reports inProgress=false, queued prompt auto-drains into AgentMsgRun
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    conversationId = "conv-ext",
                    refresh = true,
                    inProgress = false,
                    totalMessages = 2,
                    messages = listOf(
                        AgentHistoryMessage(role = "user", text = "External prompt"),
                        AgentHistoryMessage(role = "assistant", text = "External done", inProgress = false),
                    ),
                ),
            ),
        )
        val drainedRun = sent.lastOrNull { it.type == Wire.AGENT_MSG_RUN }
        assertNotNull(drainedRun)
        assertEquals("Queued follow-up", drainedRun!!.prompt)
        assertTrue(controller.state.value.queuedPrompts.isEmpty())

        // Finish drained run, re-enter externalInProgress, and verify sendAgentPromptNow settles hist-* & hist-live
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = drainedRun.runId,
                    taskId = drainedRun.runId,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TURN_DONE, conversationId = "conv-ext"),
                ),
            ),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    conversationId = "conv-ext",
                    refresh = true,
                    inProgress = true,
                    totalMessages = 3,
                    messages = listOf(
                        AgentHistoryMessage(role = "user", text = "External turn 2"),
                    ),
                ),
            ),
        )
        assertTrue(controller.state.value.externalInProgress)
        assertEquals("hist-live", controller.state.value.messages.last().id)

        sent.clear()
        assertTrue(controller.sendAgentPromptNow("Take over immediately"))
        assertNotNull(sent.lastOrNull { it.type == Wire.AGENT_MSG_RUN })
        assertFalse(controller.state.value.externalInProgress)
        assertTrue(controller.state.value.messages.none { it.id == "hist-live" })
        assertTrue(controller.state.value.messages.filter { it.runId.isNullOrBlank() }.none { it.streaming })
    }

    @Test
    fun batchCPreviewStore32MiBLruCapDownsampleAndDynamicWakeHapticPolicy() {
        AgentAttachmentPreviewStore.clear()
        try {
            val twelveMiB = 12 * 1024 * 1024
            AgentAttachmentPreviewStore.put("img-a", ByteArray(twelveMiB) { 1 })
            AgentAttachmentPreviewStore.put("img-b", ByteArray(twelveMiB) { 2 })
            assertEquals(24 * 1024 * 1024, AgentAttachmentPreviewStore.totalBytes())

            // Touch img-a so img-b becomes the LRU victim when img-c exceeds 32 MiB
            assertNotNull(AgentAttachmentPreviewStore.get("img-a"))
            AgentAttachmentPreviewStore.put("img-c", ByteArray(twelveMiB) { 3 })
            assertTrue(AgentAttachmentPreviewStore.totalBytes() <= AgentAttachmentPreviewStore.MAX_TOTAL_BYTES)
            assertNotNull(AgentAttachmentPreviewStore.get("img-a"))
            assertEquals(null, AgentAttachmentPreviewStore.get("img-b"))
            assertNotNull(AgentAttachmentPreviewStore.get("img-c"))

            //Replacing existing key accounts byte delta accurately; >32 MiB single item is rejected
            AgentAttachmentPreviewStore.put("img-a", ByteArray(1024) { 4 })
            assertEquals(twelveMiB + 1024, AgentAttachmentPreviewStore.totalBytes())
            AgentAttachmentPreviewStore.put("too-big", ByteArray(AgentAttachmentPreviewStore.MAX_TOTAL_BYTES + 1))
            assertEquals(null, AgentAttachmentPreviewStore.get("too-big"))

            // Downsample factor for 4K host snapshot into THUMB (384) and FULL (1920)
            assertEquals(8, AgentAttachmentPreviewStore.calculateInSampleSize(3840, 2160, 384))
            assertEquals(2, AgentAttachmentPreviewStore.calculateInSampleSize(3840, 2160, 1920))
            assertEquals(1, AgentAttachmentPreviewStore.calculateInSampleSize(320, 240, 384))

            AgentAttachmentPreviewStore.clear()
            assertEquals(0, AgentAttachmentPreviewStore.totalBytes())
            assertEquals(0, AgentAttachmentPreviewStore.entryCount())
        } finally {
            AgentAttachmentPreviewStore.clear()
        }

        // Dynamic wake-lock policy & pending approval/question haptic cue keys
        val idle = AgentSessionState()
        assertFalse(shouldKeepAgentScreenOn(idle))
        assertTrue(shouldKeepAgentScreenOn(idle.copy(activeRunId = "run-1")))
        assertTrue(shouldKeepAgentScreenOn(idle.copy(externalInProgress = true)))
        assertTrue(shouldKeepAgentScreenOn(idle.copy(interactionMode = AgentInteractionMode.PTY)))

        assertEquals(null, latestPendingPromptCueKey(idle))
        val withPendingAp = idle.copy(
            messages = listOf(
                AgentChatMessage(
                    id = "m1",
                    role = AgentMessageRole.ASSISTANT,
                    approvals = listOf(
                        top.syngnat.deskpeer.core.model.AgentApprovalRequest(id = "ap-1", decision = "allow_once"),
                        top.syngnat.deskpeer.core.model.AgentApprovalRequest(id = "ap-2", decision = ""),
                    ),
                ),
            ),
        )
        assertEquals("ap:ap-2", latestPendingPromptCueKey(withPendingAp))
        val withPendingQ = idle.copy(
            messages = listOf(
                AgentChatMessage(
                    id = "m2",
                    role = AgentMessageRole.ASSISTANT,
                    questions = listOf(
                        top.syngnat.deskpeer.core.model.AgentQuestionRequest(id = "q-9", status = ""),
                    ),
                ),
            ),
        )
        assertEquals("q:q-9", latestPendingPromptCueKey(withPendingQ))
    }
}
