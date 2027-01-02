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

    @Test fun onChannelClosedPreservesActiveRunAndToolsNonDestructivelyAndFailsUploadingAttachments() {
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
                    catalog = AgentCatalog(
                        agents = listOf(claude),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        supportsTasks = true,
                    ),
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
                    taskId = runId,
                    seq = 2L,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TOOL_START, toolId = "t-build", toolName = "gradle"),
                ),
            ),
        )
        assertTrue(controller.state.value.messages.last().streaming)
        assertEquals(AgentToolStatus.RUNNING, controller.state.value.messages.last().tools.single().status)

        // Channel drops mid-run -> DO NOT discard run or mark bubble/tools ERROR; show calm reconnecting status!
        controller.onChannelClosed()
        val afterClose = controller.state.value
        assertEquals(runId, afterClose.activeRunId)
        assertEquals(runId, afterClose.activeTaskId)
        assertTrue(afterClose.isRunning)
        assertNull(afterClose.error)
        assertFalse(runId in afterClose.discardedRunIds)
        assertEquals(AgentStreamReducer.RECONNECTING_TASK_STATUS, afterClose.status)
        val reconnectingAssistant = afterClose.messages.last()
        assertTrue(reconnectingAssistant.streaming)
        assertNull(reconnectingAssistant.error)
        assertEquals(AgentStreamReducer.RECONNECTING_TASK_STATUS, reconnectingAssistant.statusText)
        assertEquals(AgentToolStatus.RUNNING, reconnectingAssistant.tools.single().status)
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

    @Test
    fun crewStartSlashReconnectWorkerApprovalsGatesSteerInspectAndTwoTapApplyWork() {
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

        val liveCrewOnReconnect = top.syngnat.deskpeer.core.model.AgentCrewRunSummary(
            crewId = "crew-restored",
            objective = "Restore running crew after background reconnect",
            coordinatorId = "claude",
            coordinatorName = "Claude",
            coordinatorTaskId = "bg-brain-0",
            cwd = "/work",
            status = Wire.AGENT_CREW_STATUS_WAITING_WORKERS,
            workers = listOf(
                top.syngnat.deskpeer.core.model.AgentCrewWorker(
                    dispatchId = "disp-1",
                    taskId = "t-1",
                    backgroundTaskId = "bg-worker-1",
                    label = "worker-api",
                    agentId = "codex",
                    agentName = "Codex",
                    worktreePath = "/work/.deskpeer-wt/disp-1",
                    lifecycle = Wire.AGENT_CREW_WORKER_RUNNING,
                    pendingApproval = top.syngnat.deskpeer.core.model.AgentApprovalRequest(
                        id = "ap-worker-1",
                        action = "command",
                        title = "go test ./...",
                    ),
                ),
            ),
            gates = listOf(
                top.syngnat.deskpeer.core.model.AgentCrewGate(
                    gateId = "gate-arch",
                    dispatchId = "disp-1",
                    workerLabel = "worker-api",
                    question = "Which migration strategy?",
                    options = listOf("Zero-downtime", "Offline"),
                    status = Wire.AGENT_CREW_GATE_OPEN,
                ),
            ),
            needsYouCount = 2,
        )

        // 1. Reconnect catalog with supports_crew=true restores active_crews AND auto-requests crew_list
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(claude, codex),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        supportsCrew = true,
                        activeCrews = listOf(liveCrewOnReconnect),
                    ),
                ),
            ),
        )
        assertTrue(controller.state.value.supportsCrew)
        assertEquals("crew-restored", controller.state.value.activeCrew?.crewId)
        assertEquals(Wire.AGENT_MSG_CREW_LIST, sent.last().type)

        // 2. Bubbled Worker approval routes to worker.backgroundTaskId WITHOUT leaking any Brain run_id
        assertTrue(
            controller.sendApprovalDecision(
                approvalId = "ap-worker-1",
                decision = Wire.AGENT_APPROVAL_ALLOW_ONCE,
                taskId = "bg-worker-1",
                optionId = "opt-once",
            ),
        )
        val apFrame = sent.last()
        assertEquals(Wire.AGENT_MSG_APPROVAL_DECISION, apFrame.type)
        assertEquals("ap-worker-1", apFrame.approvalId)
        assertEquals("bg-worker-1", apFrame.taskId)
        assertEquals("bg-worker-1", apFrame.runId)

        // 3. Open Crew gate resolution supports >64-byte custom answers without exceeding Decision cap
        val longCustomResolution = "Use zero-downtime dual-read migration and keep backwards compatibility with v0.1.75 peers."
        assertTrue(controller.resolveCrewGate(gateId = "gate-arch", resolution = longCustomResolution))
        val gateFrame = sent.last()
        assertEquals(Wire.AGENT_MSG_CREW_GATE_RESOLVE, gateFrame.type)
        assertEquals("crew-restored", gateFrame.crewId)
        assertEquals("gate-arch", gateFrame.gateId)
        assertEquals(longCustomResolution, gateFrame.prompt)
        assertEquals(null, gateFrame.decision)

        // 4. Inspect Worker stream + preview Worker worktree diff + Mid-turn Steer Worker
        assertTrue(controller.inspectCrewWorkerStream(liveCrewOnReconnect.workers.first()))
        assertEquals(Wire.AGENT_MSG_TASK_SUBSCRIBE, sent.last().type)
        assertEquals("bg-worker-1", sent.last().taskId)

        assertTrue(controller.requestGitDiff(cwdOverride = "/work/.deskpeer-wt/disp-1"))
        assertEquals(Wire.AGENT_MSG_GIT_DIFF, sent.last().type)
        assertEquals("/work/.deskpeer-wt/disp-1", sent.last().cwd)

        controller.setSteerTarget("disp-1", interrupt = true)
        assertTrue(controller.sendAgentPrompt("Focus on edge-case error handling"))
        val steerFrame = sent.last()
        assertEquals(Wire.AGENT_MSG_CREW_SEND, steerFrame.type)
        assertEquals("crew-restored", steerFrame.crewId)
        assertEquals("disp-1", steerFrame.dispatchId)
        assertEquals(true, steerFrame.interrupt)
        assertEquals("Focus on edge-case error handling", steerFrame.prompt)
        assertEquals(null, controller.state.value.steerTargetDispatchId)

        // 5. Ready-to-apply two-tap confirmation (virtual clock timestamps)
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CREW_SNAPSHOT,
                    crew = liveCrewOnReconnect.copy(
                        status = Wire.AGENT_CREW_STATUS_READY_TO_APPLY,
                        integrationPath = "/work/.deskpeer-wt/crew-restored-int",
                        mergeClean = true,
                    ),
                ),
            ),
        )
        val countBeforeArm = sent.size
        assertFalse(controller.confirmOrArmCrewAction(Wire.AGENT_CREW_ACTION_APPLY_INTEGRATION, nowMs = 1_000L))
        assertEquals(countBeforeArm, sent.size)
        assertTrue(controller.confirmOrArmCrewAction(Wire.AGENT_CREW_ACTION_APPLY_INTEGRATION, nowMs = 2_200L))
        val applyFrame = sent.last()
        assertEquals(Wire.AGENT_MSG_CREW_ACTION, applyFrame.type)
        assertEquals("crew-restored", applyFrame.crewId)
        assertEquals(Wire.AGENT_CREW_ACTION_APPLY_INTEGRATION, applyFrame.crewAction)

        // Mark restored crew applied, then test crewModeEnabled + /crew <goal> starting fresh crew_start!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CREW_SNAPSHOT,
                    crew = liveCrewOnReconnect.copy(status = Wire.AGENT_CREW_STATUS_APPLIED),
                ),
            ),
        )
        controller.setCrewAllowedAgents(listOf("claude", "codex"))
        controller.setCrewMaxParallel(4)
        controller.setCrewModeEnabled(true)
        assertTrue(controller.sendAgentPrompt("Implement end-to-end Crew mobile support"))
        val startFrame = sent.last()
        assertEquals(Wire.AGENT_MSG_CREW_START, startFrame.type)
        assertEquals("claude", startFrame.agentId)
        assertEquals("/work", startFrame.cwd)
        assertEquals(listOf("claude", "codex"), startFrame.allowedAgents)
        assertEquals(4, startFrame.maxParallel)
        assertEquals("Implement end-to-end Crew mobile support", startFrame.prompt)

        // Complete that run and verify `/crew <goal>` slash command dispatches crew_start even when crewModeEnabled is false
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CREW_SNAPSHOT,
                    crew = liveCrewOnReconnect.copy(crewId = "crew-2", status = Wire.AGENT_CREW_STATUS_CANCELLED),
                ),
            ),
        )
        controller.setCrewModeEnabled(false)
        assertTrue(controller.sendAgentPrompt("/crew Audit wire protocol parity"))
        val slashStartFrame = sent.last()
        assertEquals(Wire.AGENT_MSG_CREW_START, slashStartFrame.type)
        assertEquals("Audit wire protocol parity", slashStartFrame.prompt)
        assertTrue(controller.state.value.crewModeEnabled)
    }

    @Test
    fun conversationSwitchKeepsBackgroundRunAliveIsolatesEventsAndSeamlesslyReattachesWithStop() {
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
                        allowedRoots = listOf("/work", "/other"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        supportsTasks = true,
                        recentSessions = listOf(
                            AgentHistoryItem(
                                agentId = "claude",
                                cwd = "/work",
                                conversationId = "conv-a",
                                title = "Existing Conv A",
                                updatedAt = 100L,
                            ),
                        ),
                    ),
                ),
            ),
        )

        // 1. Open Conv A (with prior history) and start Run A
        assertTrue(
            controller.openAgentConversation(
                AgentHistoryItem(agentId = "claude", cwd = "/work", conversationId = "conv-a", title = "Existing Conv A"),
            ),
        )
        val initLoadA = sent.last { it.type == Wire.AGENT_MSG_HISTORY_LOAD }
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    requestId = initLoadA.requestId,
                    agentId = "claude",
                    conversationId = "conv-a",
                    totalMessages = 2,
                    messages = listOf(
                        AgentHistoryMessage(role = "user", text = "Prior question A0"),
                        AgentHistoryMessage(role = "assistant", text = "Prior answer A0"),
                    ),
                ),
            ),
        )
        assertEquals(2, controller.state.value.messages.size)

        sent.clear()
        assertTrue(controller.sendAgentPrompt("Run A long refactor"))
        val runA = controller.state.value.activeRunId!!
        assertEquals(Wire.AGENT_MSG_RUN, sent.single().type)

        // 2. Switch to New Chat while Run A is running -> ZERO cancel sent!
        sent.clear()
        controller.newAgentConversation()
        assertFalse("New Chat must never cancel background Run A", sent.any { it.type == Wire.AGENT_MSG_CANCEL })
        assertNull(controller.state.value.activeRunId)
        assertFalse(controller.state.value.isRunning)
        assertTrue(controller.state.value.messages.isEmpty())

        // 3. Start Run B in New Chat -> concurrent Run B runs cleanly while Run A live events stay 100% isolated!
        assertTrue(controller.sendAgentPrompt("Run B parallel feature"))
        val runB = controller.state.value.activeRunId!!
        assertFalse(sent.any { it.type == Wire.AGENT_MSG_CANCEL })

        // Live non-replay events from background Run A must NOT leak into Run B's chat
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runA,
                    taskId = runA,
                    seq = 1L,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "LEAK_FROM_A", seq = 1L),
                ),
            ),
        )
        assertTrue(controller.state.value.messages.none { it.text.contains("LEAK_FROM_A") })

        // Host task_update for Run A lists it as running in state.tasks; Run B discovers brand-new conv-b after detaching
        val taskASummary = top.syngnat.deskpeer.core.model.AgentTaskSummary(
            taskId = runA,
            runId = runA,
            agentId = "claude",
            agentName = "Claude Code",
            cwd = "/work",
            conversationId = "conv-a",
            title = "Run A long refactor",
            status = Wire.AGENT_TASK_STATUS_RUNNING,
            lastSeq = 3L,
            createdAt = 1_700_000_010L,
            updatedAt = 1_700_000_020L,
        )
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_TASK_UPDATE, taskId = runA, task = taskASummary)),
        )

        // 4. Switch back to Conv A -> NO cancel sent for Run B! Both history_load and proactive task_subscribe(since_seq=0) sent!
        sent.clear()
        assertTrue(
            controller.openAgentConversation(
                AgentHistoryItem(agentId = "claude", cwd = "/work", conversationId = "conv-a", title = "Existing Conv A"),
            ),
        )
        assertFalse("Switching back to Conv A must not cancel Run B", sent.any { it.type == Wire.AGENT_MSG_CANCEL })
        val reloadA = sent.firstOrNull { it.type == Wire.AGENT_MSG_HISTORY_LOAD }
        val subA = sent.firstOrNull { it.type == Wire.AGENT_MSG_TASK_SUBSCRIBE }
        assertNotNull(reloadA)
        assertNotNull("Client must proactively subscribe when state.tasks lists active task for conv-a", subA)
        assertEquals(runA, subA!!.taskId)
        assertEquals(0L, subA.sinceSeq)
        assertEquals(runA, controller.state.value.activeRunId)
        assertTrue(controller.state.value.isRunning)

        // Brand-new background Run B emits session_init(conv-b) while detached -> does NOT leak into Conv A, upserts conv-b into history!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runB,
                    taskId = runB,
                    agentId = "claude",
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_SESSION_INIT, conversationId = "conv-b"),
                ),
            ),
        )
        assertEquals("conv-a", controller.state.value.conversationId)
        assertTrue(
            "Brand-new background conversation must be upserted into history",
            controller.state.value.history.any { it.conversationId == "conv-b" && it.title.contains("Run B parallel feature") },
        )

        // 5. Simulate task_subscribed + replay arriving BEFORE history_messages (and duplicate replay batch dedup),
        //    AND history_messages containing trailing user prompt + partial inProgress assistant bubble on disk!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_TASK_SUBSCRIBED,
                    taskId = runA,
                    lastSeq = 3L,
                    task = taskASummary,
                ),
            ),
        )
        val replayEvents = listOf(
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = runA,
                taskId = runA,
                seq = 1L,
                replay = true,
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_THINKING_DELTA, text = "Planning refactor...", seq = 1L),
            ),
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = runA,
                taskId = runA,
                seq = 2L,
                replay = true,
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TOOL_START, toolId = "t-edit", toolName = "edit_file", toolSummary = "auth.go", seq = 2L),
            ),
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = runA,
                taskId = runA,
                seq = 3L,
                replay = true,
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "Applying changes to auth.go", seq = 3L),
            ),
        )
        replayEvents.forEach { controller.handleRawMessage(encode(it)) }
        // Second auto-pushed task_subscribed + replay batch must deduplicate cleanly without double-appending text!
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_TASK_SUBSCRIBED, taskId = runA, lastSeq = 3L, task = taskASummary)),
        )
        replayEvents.forEach { controller.handleRawMessage(encode(it)) }

        // Now history_messages arrives (while activeRunId == runA is already streaming!) with prior turn + disk user prompt + partial disk assistant
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    requestId = reloadA!!.requestId,
                    agentId = "claude",
                    conversationId = "conv-a",
                    inProgress = false,
                    totalMessages = 4,
                    messages = listOf(
                        AgentHistoryMessage(role = "user", text = "Prior question A0"),
                        AgentHistoryMessage(role = "assistant", text = "Prior answer A0"),
                        AgentHistoryMessage(role = "user", text = "Run A long refactor"),
                        AgentHistoryMessage(role = "assistant", text = "Partial disk flush", inProgress = true),
                    ),
                ),
            ),
        )

        val restoredA = controller.state.value
        assertEquals(runA, restoredA.activeRunId)
        assertTrue(restoredA.isRunning)
        assertEquals(4, restoredA.messages.size)
        assertEquals("Prior question A0", restoredA.messages[0].text)
        assertEquals("Prior answer A0", restoredA.messages[1].text)
        assertFalse(restoredA.messages[1].streaming)
        assertEquals(AgentMessageRole.USER, restoredA.messages[2].role)
        assertEquals("Run A long refactor", restoredA.messages[2].text)
        val liveBubble = restoredA.messages[3]
        assertEquals(AgentMessageRole.ASSISTANT, liveBubble.role)
        assertEquals(runA, liveBubble.runId)
        assertTrue("Reattached assistant bubble must be live streaming", liveBubble.streaming)
        assertTrue("Reattached assistant bubble must preserve startedAtMs for elapsed timer", liveBubble.startedAtMs > 0L)
        assertEquals("Planning refactor...", liveBubble.thinking)
        assertEquals("Applying changes to auth.go", liveBubble.text)
        assertEquals(1, liveBubble.tools.size)
        assertEquals(AgentToolStatus.RUNNING, liveBubble.tools.single().status)

        // Live post-replay event (seq = 4) continues streaming seamlessly
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runA,
                    taskId = runA,
                    seq = 4L,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = " — tests green!", seq = 4L),
                ),
            ),
        )
        assertEquals("Applying changes to auth.go — tests green!", controller.state.value.messages.last().text)

        // 6. Explicit Stop button (cancelAgentRun) sends AGENT_MSG_CANCEL for Run A!
        sent.clear()
        controller.cancelAgentRun()
        val cancelFrame = sent.singleOrNull { it.type == Wire.AGENT_MSG_CANCEL }
        assertNotNull("Explicit Stop must send AGENT_MSG_CANCEL", cancelFrame)
        assertEquals(runA, cancelFrame!!.runId)
        assertFalse(controller.state.value.isRunning)
        assertTrue(controller.state.value.messages.last().cancelled)

        // 7. Also verify Order B (history_messages arriving FIRST without active turn on disk, followed by host-pushed task_subscribed + replay) on Conv B!
        assertTrue(
            controller.openAgentConversation(
                controller.state.value.history.first { it.conversationId == "conv-b" },
            ),
        )
        val loadB = sent.last { it.type == Wire.AGENT_MSG_HISTORY_LOAD }
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    requestId = loadB.requestId,
                    agentId = "claude",
                    conversationId = "conv-b",
                    inProgress = false,
                    messages = emptyList(),
                ),
            ),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_TASK_SUBSCRIBED,
                    taskId = runB,
                    lastSeq = 1L,
                    task = top.syngnat.deskpeer.core.model.AgentTaskSummary(
                        taskId = runB,
                        runId = runB,
                        agentId = "claude",
                        cwd = "/work",
                        conversationId = "conv-b",
                        title = "Run B parallel feature",
                        status = Wire.AGENT_TASK_STATUS_RUNNING,
                        lastSeq = 1L,
                    ),
                ),
            ),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runB,
                    taskId = runB,
                    seq = 1L,
                    replay = true,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "Run B live output", seq = 1L),
                ),
            ),
        )
        val stB = controller.state.value
        assertEquals(runB, stB.activeRunId)
        assertTrue(stB.isRunning)
        assertEquals(2, stB.messages.size)
        assertEquals("Run B parallel feature", stB.messages[0].text)
        assertEquals("Run B live output", stB.messages[1].text)
        assertTrue(stB.messages[1].streaming)

        // 8. Race test #1 (pre-replay live event + task_update before task_subscribed) & Race test #2 (stale task_subscribed hijack after rapid navigation)
        controller.newAgentConversation()
        val taskBSummary4 = top.syngnat.deskpeer.core.model.AgentTaskSummary(
            taskId = runB,
            runId = runB,
            agentId = "claude",
            cwd = "/work",
            conversationId = "conv-b",
            title = "Run B parallel feature",
            status = Wire.AGENT_TASK_STATUS_RUNNING,
            lastSeq = 3L,
        )
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_TASK_UPDATE, taskId = runB, task = taskBSummary4)))

        // Rapid click Conv B -> immediately click New Chat BEFORE host's task_subscribed(conv-b) arrives: must NOT hijack New Chat!
        assertTrue(controller.openAgentConversation(controller.state.value.history.first { it.conversationId == "conv-b" }))
        controller.newAgentConversation()
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_TASK_SUBSCRIBED, taskId = runB, lastSeq = 4L, task = taskBSummary4.copy(lastSeq = 4L))),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runB,
                    taskId = runB,
                    seq = 1L,
                    replay = true,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "STALE_HIJACK", seq = 1L),
                ),
            ),
        )
        assertEquals("", controller.state.value.conversationId)
        assertNull(controller.state.value.activeRunId)
        assertTrue("Stale task_subscribed after rapid New Chat must not hijack view", controller.state.value.messages.isEmpty())

        // Re-open Conv B (state.tasks already lists runB), then inject live seq=4 + task_update(lastSeq=4) BEFORE task_subscribed + replay(1..4)!
        assertTrue(controller.openAgentConversation(controller.state.value.history.first { it.conversationId == "conv-b" }))
        assertTrue(controller.state.value.awaitingReattachReplay)
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runB,
                    taskId = runB,
                    seq = 4L,
                    replay = false,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "4", seq = 4L),
                ),
            ),
        )
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_TASK_UPDATE, taskId = runB, task = taskBSummary4.copy(lastSeq = 4L))),
        )
        // Now authoritative task_subscribed + replay(1..4) arrives -> must render full "1234" with zero loss of 1..3 and zero duplicate "4"!
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_TASK_SUBSCRIBED, taskId = runB, lastSeq = 4L, task = taskBSummary4.copy(lastSeq = 4L))),
        )
        for (s in 1L..4L) {
            controller.handleRawMessage(
                encode(
                    AgentMessage(
                        type = Wire.AGENT_MSG_EVENT,
                        runId = runB,
                        taskId = runB,
                        seq = s,
                        replay = true,
                        event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = s.toString(), seq = s),
                    ),
                ),
            )
        }
        assertFalse(controller.state.value.awaitingReattachReplay)
        assertEquals("1234", controller.state.value.messages.last().text)
        assertEquals(4L, controller.state.value.lastTaskSeq)
    }

    @Test
    fun cr1AndCr7ControllerFastFinishRaceTaskNotFoundRecoveryAndSwitchMessageClear() {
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
                        allowedRoots = listOf("/work", "/other"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        supportsTasks = true,
                        activeTasks = listOf(
                            top.syngnat.deskpeer.core.model.AgentTaskSummary(
                                taskId = "task-fast",
                                runId = "task-fast",
                                agentId = "claude",
                                cwd = "/work",
                                conversationId = "conv-fast",
                                title = "Finish right before reattach",
                                status = Wire.AGENT_TASK_STATUS_RUNNING,
                            ),
                            top.syngnat.deskpeer.core.model.AgentTaskSummary(
                                taskId = "task-evicted",
                                runId = "task-evicted",
                                agentId = "claude",
                                cwd = "/work",
                                conversationId = "conv-evicted",
                                title = "Evicted before subscribe",
                                status = Wire.AGENT_TASK_STATUS_RUNNING,
                            ),
                        ),
                    ),
                ),
            ),
        )

        // 1. Fast-finish race: openAgentConversation sends history_load + task_subscribe; task_subscribed(done) arrives BEFORE history_messages
        sent.clear()
        assertTrue(
            controller.openAgentConversation(
                AgentHistoryItem(agentId = "claude", cwd = "/work", conversationId = "conv-fast", title = "Fast Conv"),
            ),
        )
        val fastHistReq = sent.first { it.type == Wire.AGENT_MSG_HISTORY_LOAD }.requestId
        assertNotNull(sent.firstOrNull { it.type == Wire.AGENT_MSG_TASK_SUBSCRIBE && it.taskId == "task-fast" })
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_TASK_SUBSCRIBED,
                    taskId = "task-fast",
                    task = top.syngnat.deskpeer.core.model.AgentTaskSummary(
                        taskId = "task-fast",
                        runId = "task-fast",
                        agentId = "claude",
                        cwd = "/work",
                        conversationId = "conv-fast",
                        title = "Finish right before reattach",
                        status = Wire.AGENT_TASK_STATUS_DONE,
                    ),
                ),
            ),
        )
        assertNull(controller.state.value.activeRunId)
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    requestId = fastHistReq,
                    agentId = "claude",
                    conversationId = "conv-fast",
                    totalMessages = 4,
                    messages = listOf(
                        AgentHistoryMessage(role = "user", text = "Turn 1 Q"),
                        AgentHistoryMessage(role = "assistant", text = "Turn 1 A"),
                        AgentHistoryMessage(role = "user", text = "Finish right before reattach"),
                        AgentHistoryMessage(role = "assistant", text = "Turn 2 complete answer"),
                    ),
                ),
            ),
        )
        assertEquals(
            listOf("Turn 1 Q", "Turn 1 A", "Finish right before reattach", "Turn 2 complete answer"),
            controller.state.value.messages.map { it.text },
        )

        // 2. Evicted task_not_found race: task_not_found arrives BEFORE history_messages -> settles spinner, no error banner, history_messages loads cleanly
        sent.clear()
        assertTrue(
            controller.openAgentConversation(
                AgentHistoryItem(agentId = "claude", cwd = "/work", conversationId = "conv-evicted", title = "Evicted Conv"),
            ),
        )
        val evictedHistReq = sent.first { it.type == Wire.AGENT_MSG_HISTORY_LOAD }.requestId
        val evictedSubReq = sent.first { it.type == Wire.AGENT_MSG_TASK_SUBSCRIBE }.requestId
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_ERROR,
                    requestId = evictedSubReq,
                    errorCode = "task_not_found",
                    error = "task not found",
                ),
            ),
        )
        assertNull(controller.state.value.activeRunId)
        assertFalse(controller.state.value.awaitingReattachReplay)
        assertNull(controller.state.value.error)
        assertTrue(controller.state.value.messages.none { it.streaming })

        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                    requestId = evictedHistReq,
                    agentId = "claude",
                    conversationId = "conv-evicted",
                    totalMessages = 2,
                    messages = listOf(
                        AgentHistoryMessage(role = "user", text = "Evicted before subscribe"),
                        AgentHistoryMessage(role = "assistant", text = "Persisted disk reply"),
                    ),
                ),
            ),
        )
        assertEquals(listOf("Evicted before subscribe", "Persisted disk reply"), controller.state.value.messages.map { it.text })
        assertNull(controller.state.value.error)

        // 3. selectAgent and selectAgentWorkspace clear messages and transient status
        controller.selectAgent("codex")
        assertTrue("selectAgent(changed) must clear previous conversation messages", controller.state.value.messages.isEmpty())

        assertTrue(controller.sendAgentPrompt("Workspace 1 task"))
        val ws1Run = controller.state.value.activeRunId!!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = ws1Run,
                    taskId = ws1Run,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TURN_DONE, conversationId = "conv-ws1", text = "Done ws1"),
                ),
            ),
        )
        assertEquals(2, controller.state.value.messages.size)
        controller.selectAgentWorkspace("/other")
        assertTrue("selectAgentWorkspace(changed) must clear previous workspace messages", controller.state.value.messages.isEmpty())
    }

    @Test
    fun autoReconnectResubscribesActiveTaskReloadsOfflineCompletionReclaimsPtyAndRestoresPersistedSession() {
        val sent = mutableListOf<AgentMessage>()
        val persistedUpdates = mutableListOf<AgentPersistedSession>()
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
            onSessionContextChanged = { persistedUpdates += it },
        )
        val ptyCapableClaude = claude.copy(supportsPty = true)
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(ptyCapableClaude, codex),
                        allowedRoots = listOf("/work", "/other"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        supportsTasks = true,
                    ),
                ),
            ),
        )
        assertTrue(controller.sendAgentPrompt("Long host refactor"))
        val runId = controller.state.value.activeRunId!!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    taskId = runId,
                    seq = 4L,
                    event = AgentStreamEvent(
                        kind = Wire.AGENT_EVENT_SESSION_INIT,
                        conversationId = "conv-live-1",
                    ),
                ),
            ),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    taskId = runId,
                    seq = 5L,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "Part 1 "),
                ),
            ),
        )
        assertEquals("conv-live-1", persistedUpdates.last().conversationId)
        val encodedPref = AgentPersistedSession.encode(persistedUpdates.last())
        assertEquals(persistedUpdates.last(), AgentPersistedSession.decode(encodedPref))

        // Drop DataChannel -> export snapshot -> verify full reattach fields survive snapshot round-trip
        controller.onChannelClosed()
        val snap = controller.exportSnapshot()
        assertEquals(runId, snap.activeRunId)
        assertEquals(runId, snap.activeTaskId)
        assertEquals(5L, snap.lastTaskSeq)

        // 1) Reconnect while host task is STILL RUNNING -> auto subscribeTask(runId, sinceSeq = 5)
        val reconnectSent = mutableListOf<AgentMessage>()
        val reconnected = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                reconnectSent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
            initialSnapshot = snap,
        )
        reconnected.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(ptyCapableClaude, codex),
                        allowedRoots = listOf("/work", "/other"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        supportsTasks = true,
                        activeTasks = listOf(
                            top.syngnat.deskpeer.core.model.AgentTaskSummary(
                                taskId = runId,
                                runId = runId,
                                agentId = "claude",
                                cwd = "/work",
                                conversationId = "conv-live-1",
                                status = Wire.AGENT_TASK_STATUS_RUNNING,
                                lastSeq = 6L,
                            ),
                        ),
                    ),
                ),
            ),
        )
        val subMsg = reconnectSent.single { it.type == Wire.AGENT_MSG_TASK_SUBSCRIBE }
        assertEquals(runId, subMsg.taskId)
        assertEquals(5L, subMsg.sinceSeq)
        reconnected.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    taskId = runId,
                    seq = 6L,
                    replay = true,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "Part 2"),
                ),
            ),
        )
        assertEquals("Part 1 Part 2", reconnected.state.value.messages.last().text)

        // 2) Reconnect when host task FINISHED while offline -> settles bubble & reloads history automatically!
        val offlineDoneSent = mutableListOf<AgentMessage>()
        val offlineDoneController = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                offlineDoneSent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
            initialSnapshot = snap,
        )
        offlineDoneController.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(ptyCapableClaude, codex),
                        allowedRoots = listOf("/work", "/other"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        supportsTasks = true,
                        activeTasks = emptyList(),
                    ),
                ),
            ),
        )
        assertFalse(offlineDoneController.state.value.isRunning)
        val histReload = offlineDoneSent.single { it.type == Wire.AGENT_MSG_HISTORY_LOAD }
        assertEquals("conv-live-1", histReload.conversationId)

        // 3) PTY mode active across drop -> auto-reopens PTY on catalog arrival to reclaim 90s parked PTY
        offlineDoneController.switchAgentMode(AgentInteractionMode.PTY)
        offlineDoneController.onChannelClosed()
        val ptySnap = offlineDoneController.exportSnapshot()
        val ptyReconnectSent = mutableListOf<AgentMessage>()
        val ptyReconnected = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                ptyReconnectSent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
            initialSnapshot = ptySnap,
        )
        ptyReconnected.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(ptyCapableClaude),
                        allowedRoots = listOf("/work"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                    ),
                ),
            ),
        )
        assertTrue(ptyReconnectSent.any { it.type == Wire.AGENT_MSG_PTY_OPEN && it.cwd == "/work" })

        // 4) Fresh manual reopen with persistedSession restores (lastCwd, lastAgentId, lastConversationId) & loads history
        val freshSent = mutableListOf<AgentMessage>()
        val freshController = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                freshSent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
            initialPersistedSession = AgentPersistedSession(
                cwd = "/other",
                agentId = "codex",
                conversationId = "conv-persisted-9",
            ),
        )
        freshController.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(ptyCapableClaude, codex),
                        allowedRoots = listOf("/work", "/other"),
                        defaultAgentId = "claude",
                        defaultCwd = "/work",
                        supportsTasks = true,
                    ),
                ),
            ),
        )
        assertEquals("codex", freshController.state.value.selectedAgentId)
        assertEquals("/other", freshController.state.value.selectedCwd)
        assertEquals("conv-persisted-9", freshController.state.value.conversationId)
        assertEquals("conv-persisted-9", freshSent.single { it.type == Wire.AGENT_MSG_HISTORY_LOAD }.conversationId)

        // 5) AgentReconnectPolicy: P2P drops fall back to TURN up to 3 attempts, suppressed on user disconnect
        val d1 = AgentReconnectPolicy.decide(
            isAgentMode = true,
            userDisconnected = false,
            remoteExplicitlyEnded = false,
            everConnected = true,
            attemptSoFar = 0,
            wasForceTurn = false,
            isGuest = false,
            hasPin = false,
        )
        assertTrue(d1.shouldReconnect)
        assertEquals(1, d1.nextAttempt)
        assertTrue("P2P drop must fall back to TURN relay", d1.forceTurn)

        val d2 = AgentReconnectPolicy.decide(
            isAgentMode = true,
            userDisconnected = false,
            remoteExplicitlyEnded = false,
            everConnected = false,
            attemptSoFar = 1,
            wasForceTurn = true,
            isGuest = false,
            hasPin = false,
        )
        assertTrue(d2.shouldReconnect)
        assertEquals(2, d2.nextAttempt)

        val dExhausted = AgentReconnectPolicy.decide(
            isAgentMode = true,
            userDisconnected = false,
            remoteExplicitlyEnded = false,
            everConnected = true,
            attemptSoFar = 3,
            wasForceTurn = true,
            isGuest = false,
            hasPin = false,
        )
        assertFalse(dExhausted.shouldReconnect)

        val dUserExit = AgentReconnectPolicy.decide(
            isAgentMode = true,
            userDisconnected = true,
            remoteExplicitlyEnded = false,
            everConnected = true,
            attemptSoFar = 0,
            wasForceTurn = false,
            isGuest = false,
            hasPin = false,
        )
        assertFalse(dUserExit.shouldReconnect)
    }

    @Test
    fun backgroundConversationLiveStatusUnreadDoneAndNeedsYouBannerSwitchLifecycle() {
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { true },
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
                        supportsTasks = true,
                    ),
                ),
            ),
        )
        assertTrue(controller.sendAgentPrompt("Background task A"))
        val runA = controller.state.value.activeRunId!!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runA,
                    taskId = runA,
                    seq = 1L,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_SESSION_INIT, conversationId = "conv-bg-a"),
                ),
            ),
        )

        // Detach conv-bg-a by opening a new foreground chat
        controller.newAgentConversation()
        assertEquals(
            AgentConversationLiveStatus.RUNNING,
            conversationLiveStatus(controller.state.value, "conv-bg-a", "claude"),
        )
        assertNull(findBackgroundNeedsYouConversation(controller.state.value))

        // Background task enters awaiting_approval -> row badge & cross-conversation banner appear!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_TASK_UPDATE,
                    task = top.syngnat.deskpeer.core.model.AgentTaskSummary(
                        taskId = runA,
                        runId = runA,
                        agentId = "claude",
                        cwd = "/work",
                        conversationId = "conv-bg-a",
                        title = "<USER_REQUEST>Deploy staging service</USER_REQUEST>",
                        status = Wire.AGENT_TASK_STATUS_AWAITING_APPROVAL,
                    ),
                ),
            ),
        )
        assertEquals(
            AgentConversationLiveStatus.AWAITING_APPROVAL,
            conversationLiveStatus(controller.state.value, "conv-bg-a", "claude"),
        )
        val bannerItem = findBackgroundNeedsYouConversation(controller.state.value)
        assertNotNull(bannerItem)
        assertEquals("conv-bg-a", bannerItem!!.conversationId)
        assertEquals("Deploy staging service", bannerItem.title)
        assertEquals(AgentConversationLiveStatus.AWAITING_APPROVAL, bannerItem.status)

        // Background task finishes while still in another chat -> marked UNREAD_DONE!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_TASK_UPDATE,
                    task = top.syngnat.deskpeer.core.model.AgentTaskSummary(
                        taskId = runA,
                        runId = runA,
                        agentId = "claude",
                        cwd = "/work",
                        conversationId = "conv-bg-a",
                        title = "Deploy staging service",
                        status = Wire.AGENT_TASK_STATUS_DONE,
                    ),
                ),
            ),
        )
        assertTrue("conv-bg-a" in controller.state.value.unreadDoneConversationIds)
        assertEquals(
            AgentConversationLiveStatus.UNREAD_DONE,
            conversationLiveStatus(controller.state.value, "conv-bg-a", "claude"),
        )
        assertNull(findBackgroundNeedsYouConversation(controller.state.value))

        // Opening conv-bg-a clears UNREAD_DONE immediately
        assertTrue(
            controller.openAgentConversation(
                AgentHistoryItem(agentId = "claude", cwd = "/work", conversationId = "conv-bg-a", title = "Deploy staging service"),
            ),
        )
        assertFalse("conv-bg-a" in controller.state.value.unreadDoneConversationIds)
        assertEquals(
            AgentConversationLiveStatus.NONE,
            conversationLiveStatus(controller.state.value, "conv-bg-a", "claude"),
        )
    }

    @Test
    fun channelReopenOnSameControllerFetchesFreshCatalogBeforeResubscribeOrPtyOpen() {
        val sent = mutableListOf<AgentMessage>()
        var channelOpen = true
        val ptyCapableClaude = claude.copy(supportsPty = true)
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { channelOpen },
            sendRaw = { bytes ->
                sent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
        )

        // Initial channel open -> fetches catalog
        controller.onChannelOpen()
        assertEquals(listOf(Wire.AGENT_MSG_CATALOG), sent.map { it.type })
        val initialCat = AgentCatalog(
            agents = listOf(ptyCapableClaude),
            allowedRoots = listOf("/work"),
            defaultAgentId = "claude",
            defaultCwd = "/work",
            supportsTasks = true,
            supportsCrew = true,
        )
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_CATALOG, catalog = initialCat)))
        assertTrue(controller.state.value.catalogLoaded)

        // Start active task with seq=5
        assertTrue(controller.sendAgentPrompt("Run full build"))
        val runId = controller.state.value.activeRunId!!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    taskId = runId,
                    seq = 5L,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_SESSION_INIT, conversationId = "conv-reopen-1"),
                ),
            ),
        )

        // 1) Channel closes (e.g. peer teardown/recreation) then reopens on the SAME controller
        channelOpen = false
        controller.onChannelClosed()
        sent.clear()
        channelOpen = true
        controller.onChannelOpen()

        // Must request fresh catalog first and defer task_subscribe / crew_list / history_load
        assertEquals(listOf(Wire.AGENT_MSG_CATALOG), sent.map { it.type })
        val reopenCatalogReqId = sent.single().requestId

        // Duplicate onChannelOpen while fresh catalog is in-flight must not bypass gate
        controller.onChannelOpen()
        assertEquals(listOf(Wire.AGENT_MSG_CATALOG), sent.map { it.type })

        // If fresh catalog fails with error, awaitingFreshCatalog stays true so a retry still fetches catalog
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_ERROR, requestId = reopenCatalogReqId, errorCode = "busy")),
        )
        sent.clear()
        controller.onChannelOpen()
        assertEquals(listOf(Wire.AGENT_MSG_CATALOG), sent.map { it.type })

        // Once fresh catalog arrives, post-catalog crew_list + task_subscribe(sinceSeq=5) execute
        sent.clear()
        val liveTask = top.syngnat.deskpeer.core.model.AgentTaskSummary(
            taskId = runId,
            runId = runId,
            agentId = "claude",
            cwd = "/work",
            conversationId = "conv-reopen-1",
            title = "Run full build",
            status = Wire.AGENT_TASK_STATUS_RUNNING,
            lastSeq = 7L,
        )
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_CATALOG, catalog = initialCat.copy(activeTasks = listOf(liveTask)))),
        )
        assertTrue(sent.any { it.type == Wire.AGENT_MSG_CREW_LIST })
        val sub = sent.single { it.type == Wire.AGENT_MSG_TASK_SUBSCRIBE }
        assertEquals(runId, sub.taskId)
        assertEquals(5L, sub.sinceSeq)

        // 2) Same controller in PTY mode across channel close/reopen defers pty_open until fresh catalog
        controller.switchAgentMode(AgentInteractionMode.PTY)
        channelOpen = false
        controller.onChannelClosed()
        sent.clear()
        channelOpen = true
        controller.onChannelOpen()
        assertEquals(listOf(Wire.AGENT_MSG_CATALOG), sent.map { it.type })
        assertFalse(sent.any { it.type == Wire.AGENT_MSG_PTY_OPEN })

        sent.clear()
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_CATALOG, catalog = initialCat)))
        assertTrue(sent.any { it.type == Wire.AGENT_MSG_PTY_OPEN && it.cwd == "/work" })
    }
}
