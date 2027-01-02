package top.syngnat.deskpeer.core.session

import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.AgentCatalog
import top.syngnat.deskpeer.core.model.AgentDescriptor
import top.syngnat.deskpeer.core.model.AgentDirEntry
import top.syngnat.deskpeer.core.model.AgentDiscoveredWorkspace
import top.syngnat.deskpeer.core.model.AgentHistoryItem
import top.syngnat.deskpeer.core.model.AgentMessage
import top.syngnat.deskpeer.core.model.AgentStreamEvent
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.Permissions
import top.syngnat.deskpeer.core.model.SessionAcceptPayload
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.model.Wire

class AgentStreamReducerTest {
    private val agyAgent = AgentDescriptor(
        id = "agy",
        name = "Antigravity CLI",
        kind = "agy",
        version = "1.2.3",
        available = true,
        supportsStream = true,
        supportsPty = true,
        modes = listOf("accept-edits", "plan", "auto"),
        defaultMode = "accept-edits",
    )
    private val customPtyOnly = AgentDescriptor(
        id = "custom-tui",
        name = "Custom TUI",
        kind = "custom",
        available = true,
        supportsStream = false,
        supportsPty = true,
    )

    @Test fun catalogSelectsDefaultAgentWorkspaceAndModes() {
        val catalogMsg = AgentMessage(
            type = Wire.AGENT_MSG_CATALOG,
            catalog = AgentCatalog(
                agents = listOf(agyAgent, customPtyOnly),
                allowedRoots = listOf("/Users/dev/WorkSpace", "/Users/dev/Projects"),
                defaultAgentId = "agy",
                defaultCwd = "/Users/dev/WorkSpace/deskpeer",
                recentSessions = listOf(
                    AgentHistoryItem(
                        agentId = "agy",
                        cwd = "/Users/dev/WorkSpace/deskpeer",
                        conversationId = "conv-1",
                        title = "Fix Android UI",
                        updatedAt = 1796520000L,
                    ),
                ),
            ),
        )
        val state = AgentStreamReducer.reduce(AgentSessionState(), catalogMsg)
        assertTrue(state.catalogLoaded)
        assertEquals("agy", state.selectedAgentId)
        assertEquals("/Users/dev/WorkSpace/deskpeer", state.selectedCwd)
        assertEquals("accept-edits", state.selectedMode)
        assertEquals(AgentInteractionMode.CHAT, state.interactionMode)
        assertEquals(1, state.history.size)

        // Switching to a PTY-only agent auto-switches interactionMode to PTY and resets conversationId.
        val withConv = state.copy(conversationId = "conv-old")
        val ptySelected = AgentStreamReducer.onSelectAgent(withConv, "custom-tui")
        assertEquals("custom-tui", ptySelected.selectedAgentId)
        assertEquals("", ptySelected.conversationId)
        assertEquals(AgentInteractionMode.PTY, ptySelected.interactionMode)
        assertFalse(ptySelected.supportsStream)
        assertTrue(ptySelected.supportsPty)
    }

    @Test fun streamingEventsReduceThinkingToolsTextAndTurnDone() {
        val initial = AgentStreamReducer.reduce(
            AgentSessionState(),
            AgentMessage(
                type = Wire.AGENT_MSG_CATALOG,
                catalog = AgentCatalog(
                    agents = listOf(agyAgent),
                    allowedRoots = listOf("/repo"),
                    defaultAgentId = "agy",
                    defaultCwd = "/repo",
                ),
            ),
        )

        var st = AgentStreamReducer.onPromptSubmitted(initial, runId = "run-1", prompt = "Inspect git status")
        assertEquals("run-1", st.activeRunId)
        assertEquals(2, st.messages.size)
        assertEquals(AgentMessageRole.USER, st.messages[0].role)
        assertEquals("Inspect git status", st.messages[0].text)
        assertTrue(st.messages[1].streaming)

        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-1",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_SESSION_INIT,
                    conversationId = "conv-xyz",
                    model = "gemini-2.5-pro",
                ),
            ),
        )
        assertEquals("conv-xyz", st.conversationId)
        assertEquals("gemini-2.5-pro", st.messages[1].model)

        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-1",
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_THINKING_DELTA, text = "Checking "),
            ),
        )
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-1",
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_THINKING_DELTA, text = "repo state"),
            ),
        )
        assertEquals("Checking repo state", st.messages[1].thinking)

        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-1",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_TOOL_START,
                    toolId = "t-1",
                    toolName = "shell",
                    toolSummary = "git status",
                ),
            ),
        )
        assertEquals(1, st.messages[1].tools.size)
        assertEquals(AgentToolStatus.RUNNING, st.messages[1].tools[0].status)

        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-1",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_TOOL_UPDATE,
                    toolId = "t-1",
                    toolOutput = "M README.md\n",
                ),
            ),
        )
        assertEquals("M README.md\n", st.messages[1].tools[0].output)

        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-1",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_TOOL_END,
                    toolId = "t-1",
                    toolOutput = "M README.md\n",
                    toolSuccess = true,
                ),
            ),
        )
        assertEquals(AgentToolStatus.DONE, st.messages[1].tools[0].status)
        assertEquals("M README.md\n", st.messages[1].tools[0].output)

        // Second tool fails
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-1",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_TOOL_START,
                    toolId = "t-2",
                    toolName = "test",
                ),
            ),
        )
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-1",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_TOOL_END,
                    toolId = "t-2",
                    toolOutput = "exit 1",
                    toolSuccess = false,
                ),
            ),
        )
        assertEquals(AgentToolStatus.ERROR, st.messages[1].tools[1].status)

        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-1",
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "Repo has 1 modified file."),
            ),
        )
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-1",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_TURN_DONE,
                    durationMs = 1420L,
                    inputTokens = 500,
                    outputTokens = 120,
                ),
            ),
        )
        assertNull(st.activeRunId)
        assertFalse(st.messages[1].streaming)
        assertEquals("Repo has 1 modified file.", st.messages[1].text)
        assertEquals(1420L, st.messages[1].durationMs)
        assertEquals(500, st.messages[1].inputTokens)
        assertEquals(120, st.messages[1].outputTokens)
    }

    @Test fun errorDirsHistoryCancelAndConversationSwitchWork() {
        var st = AgentSessionState(
            catalogLoaded = true,
            agents = listOf(agyAgent),
            allowedRoots = listOf("/work"),
            selectedAgentId = "agy",
            selectedCwd = "/work",
        )
        st = AgentStreamReducer.onRequestListDirs(st, "/work")
        assertTrue(st.dirsLoading)
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_DIRS,
                cwd = "/work",
                dirs = listOf(AgentDirEntry("deskpeer", "/work/deskpeer", hasChildren = true)),
            ),
        )
        assertFalse(st.dirsLoading)
        assertEquals(1, st.dirs.size)

        st = AgentStreamReducer.onPromptSubmitted(st, "run-err", "Do something")
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(type = Wire.AGENT_MSG_ERROR, runId = "run-err", error = "Workspace outside allowed roots"),
        )
        assertNull(st.activeRunId)
        assertEquals("Workspace outside allowed roots", st.error)
        assertFalse(st.messages.last().streaming)

        val item = AgentHistoryItem(agentId = "agy", cwd = "/work/deskpeer", conversationId = "conv-99", title = "Past chat")
        st = AgentStreamReducer.onOpenConversation(st, item)
        assertEquals("conv-99", st.conversationId)
        assertEquals("/work/deskpeer", st.selectedCwd)
        assertTrue(st.messages.isEmpty())

        st = AgentStreamReducer.onNewConversation(st)
        assertEquals("", st.conversationId)
    }

    @Test fun controllerForwardsConversationIdToPtyAndHandlesPtyOutput() {
        val sentFrames = mutableListOf<AgentMessage>()
        val scheduled = mutableListOf<() -> Unit>()
        val controller = AgentSessionController(
            isClosed = { false },
            sendRaw = { bytes ->
                sentFrames += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> scheduled += block },
        )

        controller.onChannelOpen()
        assertEquals(Wire.AGENT_MSG_CATALOG, sentFrames.last().type)

        val catalogJson = Wire.json.encodeToString(
            AgentMessage.serializer(),
            AgentMessage(
                type = Wire.AGENT_MSG_CATALOG,
                catalog = AgentCatalog(
                    agents = listOf(agyAgent),
                    allowedRoots = listOf("/work"),
                    defaultAgentId = "agy",
                    defaultCwd = "/work",
                ),
            ),
        )
        controller.handleRawMessage(catalogJson)
        controller.sendAgentPrompt("hello")
        val runFrame = sentFrames.last()
        assertEquals(Wire.AGENT_MSG_RUN, runFrame.type)
        assertEquals("agy", runFrame.agentId)
        assertEquals("/work", runFrame.cwd)
        assertEquals("hello", runFrame.prompt)

        val initJson = Wire.json.encodeToString(
            AgentMessage.serializer(),
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = runFrame.runId,
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_SESSION_INIT, conversationId = "conv-42"),
            ),
        )
        controller.handleRawMessage(initJson)
        assertEquals("conv-42", controller.state.value.conversationId)

        controller.switchAgentMode(AgentInteractionMode.PTY)
        val ptyOpen = sentFrames.last()
        assertEquals(Wire.AGENT_MSG_PTY_OPEN, ptyOpen.type)
        assertEquals("agy", ptyOpen.agentId)
        assertEquals("/work", ptyOpen.cwd)
        assertEquals("conv-42", ptyOpen.conversationId)

        controller.handleRawMessage(
            Wire.json.encodeToString(
                AgentMessage.serializer(),
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_READY,
                    requestId = ptyOpen.requestId,
                    cols = ptyOpen.cols,
                    rows = ptyOpen.rows,
                ),
            ),
        )
        val ptyOutJson = Wire.json.encodeToString(
            AgentMessage.serializer(),
            AgentMessage(
                type = Wire.AGENT_MSG_PTY_OUTPUT,
                data = AgentMessage.encodePtyData("agy> ready".toByteArray(Charsets.UTF_8)),
            ),
        )
        controller.handleRawMessage(ptyOutJson)
        scheduled.forEach { it() }
        assertEquals(listOf("agy> ready"), controller.state.value.ptyLines)

        controller.switchAgentMode(AgentInteractionMode.CHAT)
        assertTrue(sentFrames.none { it.type == Wire.AGENT_MSG_PTY_CLOSE })
        controller.switchAgentMode(AgentInteractionMode.PTY)
        assertEquals(1, sentFrames.count { it.type == Wire.AGENT_MSG_PTY_OPEN })
        assertEquals(listOf("agy> ready"), controller.state.value.ptyLines)

        controller.exitAgentPty()
        assertTrue(sentFrames.any { it.type == Wire.AGENT_MSG_PTY_CLOSE })
    }

    @Test fun markdownBlocksAndParentDirWithinRootsWork() {
        val md = "Intro line\n```kotlin\nval x = 1\n```\nOutro"
        val blocks = parseAgentMarkdownBlocks(md)
        assertEquals(3, blocks.size)
        assertEquals(AgentContentBlock.Prose("Intro line"), blocks[0])
        assertEquals(AgentContentBlock.Code("kotlin", "val x = 1"), blocks[1])
        assertEquals(AgentContentBlock.Prose("Outro"), blocks[2])

        assertNull(parentDirWithinRoots("/Users/dev/WorkSpace", listOf("/Users/dev/WorkSpace")))
        assertEquals(
            "/Users/dev/WorkSpace",
            parentDirWithinRoots("/Users/dev/WorkSpace/deskpeer", listOf("/Users/dev/WorkSpace")),
        )
        assertNull(parentDirWithinRoots("/Users/dev", listOf("/Users/dev/WorkSpace")))
        assertEquals(
            "C:\\Work",
            parentDirWithinRoots("C:\\Work\\repo", listOf("C:\\Work")),
        )
    }

    @Test fun sessionRequestBuilderSetsAgentKindAndAgentOnlyPermissions() {
        val target = Device(id = "target-1", name = "Mac", platform = "darwin")
        val payload = buildSessionRequestPayload(
            guest = false,
            pin = null,
            target = target,
            sessionId = "sess-agent-1",
            localDeviceId = "ctrl-1",
            capabilities = listOf("screen", "input"),
            videoCodecs = listOf("vp9", "vp8"),
            videoCodec = "auto",
            transport = "p2p",
            sessionKind = SessionKind.AGENT,
        )
        assertEquals(SessionKind.AGENT, payload.sessionKind)
        assertNull(payload.videoCodecs)
        assertNull(payload.videoCodec)
        assertEquals(Permissions.agentOnly(), payload.requestedPermissions)
        assertTrue(Wire.CAPABILITY_AGENT_CLI in payload.capabilities)
    }

    @Test fun staleEventsForCancelledOrSwitchedRunAreIgnored() {
        val sentFrames = mutableListOf<AgentMessage>()
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sentFrames += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
        )
        val codexAgent = agyAgent.copy(id = "codex", name = "Codex")
        controller.handleRawMessage(
            Wire.json.encodeToString(
                AgentMessage.serializer(),
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(agyAgent, codexAgent),
                        allowedRoots = listOf("/work", "/other"),
                        defaultAgentId = "agy",
                        defaultCwd = "/work",
                    ),
                ),
            ),
        )

        // Start a run, then cancel and start a new conversation.
        controller.sendAgentPrompt("first task")
        val firstRunId = controller.state.value.activeRunId!!
        controller.cancelAgentRun()
        controller.newAgentConversation()
        assertNull(controller.state.value.activeRunId)
        assertTrue(controller.state.value.messages.isEmpty())

        // Stale events for firstRunId arriving over SCTP must not create ghost messages or leak conversation_id.
        val staleEvents = listOf(
            AgentMessage(type = Wire.AGENT_MSG_EVENT, runId = firstRunId, event = AgentStreamEvent(kind = Wire.AGENT_EVENT_SESSION_INIT, conversationId = "stale-conv")),
            AgentMessage(type = Wire.AGENT_MSG_EVENT, runId = firstRunId, event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "ghost output")),
            AgentMessage(type = Wire.AGENT_MSG_EVENT, runId = firstRunId, event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TURN_DONE)),
            AgentMessage(type = Wire.AGENT_MSG_ERROR, runId = firstRunId, error = "stale error"),
        )
        staleEvents.forEach { msg ->
            controller.handleRawMessage(Wire.json.encodeToString(AgentMessage.serializer(), msg))
        }
        assertTrue(controller.state.value.messages.isEmpty())
        assertEquals("", controller.state.value.conversationId)
        assertNull(controller.state.value.error)

        // Mid-run agent switch must cancel active run and discard late events from old agent.
        controller.sendAgentPrompt("second task")
        val secondRunId = controller.state.value.activeRunId!!
        controller.selectAgent("codex")
        assertTrue(sentFrames.any { it.type == Wire.AGENT_MSG_CANCEL && it.runId == secondRunId })
        assertNull(controller.state.value.activeRunId)
        assertEquals("codex", controller.state.value.selectedAgentId)
        controller.handleRawMessage(
            Wire.json.encodeToString(
                AgentMessage.serializer(),
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = secondRunId,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_SESSION_INIT, conversationId = "agy-conv"),
                ),
            ),
        )
        assertEquals("", controller.state.value.conversationId)

        // Mid-run workspace switch must also cancel active run and discard late events.
        controller.sendAgentPrompt("third task")
        val thirdRunId = controller.state.value.activeRunId!!
        controller.selectAgentWorkspace("/other")
        assertTrue(sentFrames.any { it.type == Wire.AGENT_MSG_CANCEL && it.runId == thirdRunId })
        assertNull(controller.state.value.activeRunId)
        assertEquals("/other", controller.state.value.selectedCwd)
    }

    @Test fun closedChannelAndOversizePromptFailWithoutLockingRunState() {
        var channelOpen = false
        val sentFrames = mutableListOf<AgentMessage>()
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { channelOpen },
            sendRaw = { bytes ->
                if (!channelOpen) return@AgentSessionController false
                sentFrames += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
            channelClosedErrorMessage = { "CHANNEL_CLOSED_LOCALIZED" },
            promptTooLargeErrorMessage = { "PROMPT_TOO_LARGE_LOCALIZED" },
        )

        // onChannelOpen before channel is open must not poison catalogRequested.
        controller.onChannelOpen()
        assertTrue(sentFrames.isEmpty())

        channelOpen = true
        controller.onChannelOpen()
        assertEquals(1, sentFrames.size)
        assertEquals(Wire.AGENT_MSG_CATALOG, sentFrames.first().type)

        controller.handleRawMessage(
            Wire.json.encodeToString(
                AgentMessage.serializer(),
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(agents = listOf(agyAgent), allowedRoots = listOf("/work"), defaultAgentId = "agy", defaultCwd = "/work"),
                ),
            ),
        )

        // Oversize prompt (>58 KiB) must fail cleanly without mutating messages or activeRunId.
        controller.sendAgentPrompt("x".repeat(Wire.AGENT_MAX_MESSAGE_BYTES + 100))
        assertEquals("PROMPT_TOO_LARGE_LOCALIZED", controller.state.value.error)
        assertNull(controller.state.value.activeRunId)
        assertTrue(controller.state.value.messages.isEmpty())

        // Closed channel must fail cleanly without mutating messages or activeRunId.
        channelOpen = false
        controller.sendAgentPrompt("hello")
        assertEquals("CHANNEL_CLOSED_LOCALIZED", controller.state.value.error)
        assertNull(controller.state.value.activeRunId)
        assertTrue(controller.state.value.messages.isEmpty())
    }

    @Test fun ptyGenerationPreventsPrematureReadyAndStaleQueuedSnapshots() {
        val sentFrames = mutableListOf<AgentMessage>()
        val scheduled = mutableListOf<() -> Unit>()
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sentFrames += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> scheduled += block },
        )
        controller.handleRawMessage(
            Wire.json.encodeToString(
                AgentMessage.serializer(),
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(agents = listOf(agyAgent), allowedRoots = listOf("/work"), defaultAgentId = "agy", defaultCwd = "/work"),
                ),
            ),
        )

        controller.switchAgentMode(AgentInteractionMode.PTY)
        val firstOpen = sentFrames.last()
        assertFalse(controller.state.value.ptyReady)
        assertTrue(controller.state.value.ptyOpening)

        // Resizing or clearing before pty_ready must NOT prematurely mark ptyReady = true.
        controller.resizeAgentPty(100, 32)
        controller.clearAgentPty()
        assertFalse(controller.state.value.ptyReady)

        // Confirm generation 1 ready, queue a 33ms snapshot publish, then restart PTY (generation 2) before timer fires.
        controller.handleRawMessage(
            Wire.json.encodeToString(
                AgentMessage.serializer(),
                AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = firstOpen.requestId, cols = 100, rows = 32),
            ),
        )
        assertTrue(controller.state.value.ptyReady)
        controller.handleRawMessage(
            Wire.json.encodeToString(
                AgentMessage.serializer(),
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_OUTPUT,
                    data = AgentMessage.encodePtyData("old-gen".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        assertEquals(1, scheduled.size)
        controller.restartAgentPty()
        val secondOpen = sentFrames.last()
        assertFalse(controller.state.value.ptyReady)
        assertTrue(controller.state.value.ptyOpening)

        // Firing generation 1's stale timer must be ignored completely.
        scheduled.removeAt(0).invoke()
        assertFalse(controller.state.value.ptyReady)
        assertTrue(controller.state.value.ptyLines.isEmpty())

        // Stale output arriving before generation 2's pty_ready must also be ignored.
        controller.handleRawMessage(
            Wire.json.encodeToString(
                AgentMessage.serializer(),
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_OUTPUT,
                    data = AgentMessage.encodePtyData("stale-before-ready".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        assertTrue(scheduled.isEmpty())

        // Confirm generation 2 ready, then genuine output renders cleanly.
        controller.handleRawMessage(
            Wire.json.encodeToString(
                AgentMessage.serializer(),
                AgentMessage(type = Wire.AGENT_MSG_PTY_READY, requestId = secondOpen.requestId, cols = secondOpen.cols, rows = secondOpen.rows),
            ),
        )
        assertTrue(controller.state.value.ptyReady)
        controller.handleRawMessage(
            Wire.json.encodeToString(
                AgentMessage.serializer(),
                AgentMessage(
                    type = Wire.AGENT_MSG_PTY_OUTPUT,
                    data = AgentMessage.encodePtyData("new-gen".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        scheduled.removeAt(0).invoke()
        assertTrue(controller.state.value.ptyReady)
        assertEquals(listOf("new-gen"), controller.state.value.ptyLines)
    }

    @Test fun oldHostAcceptWithoutAgentSessionKindIsRejected() {
        assertFalse(
            isAgentAcceptCompatible(
                requestedAgent = true,
                accept = SessionAcceptPayload(accepted = true, headless = false, sessionKind = null),
            ),
        )
        assertFalse(
            isAgentAcceptCompatible(
                requestedAgent = true,
                accept = SessionAcceptPayload(accepted = true, headless = true, sessionKind = ""),
            ),
        )
        assertTrue(
            isAgentAcceptCompatible(
                requestedAgent = true,
                accept = SessionAcceptPayload(accepted = true, headless = true, sessionKind = SessionKind.AGENT),
            ),
        )
        assertTrue(
            isAgentAcceptCompatible(
                requestedAgent = false,
                accept = SessionAcceptPayload(accepted = true, headless = false, sessionKind = null),
            ),
        )
    }

    @Test fun runLessErrorPreservesActiveRunAndClearsTransientLoaders() {
        val base = AgentSessionState(
            catalogLoaded = true,
            agents = listOf(agyAgent),
            allowedRoots = listOf("/work"),
            selectedAgentId = "agy",
            selectedCwd = "/work",
            dirsLoading = true,
            ptyOpening = true,
            status = "Thinking",
        )
        val running = AgentStreamReducer.onPromptSubmitted(base, "run-live", "Build project")
        val afterRunLessErr = AgentStreamReducer.reduce(
            running,
            AgentMessage(type = Wire.AGENT_MSG_ERROR, errorCode = "workspace_not_allowed", error = "raw"),
            resolveErrorCode = { code -> if (code == "workspace_not_allowed") "LOCALIZED_WS_ERR" else null },
        )
        assertEquals("run-live", afterRunLessErr.activeRunId)
        assertTrue(afterRunLessErr.messages.last().streaming)
        assertNull(afterRunLessErr.messages.last().error)
        assertFalse(afterRunLessErr.dirsLoading)
        assertFalse(afterRunLessErr.ptyOpening)
        assertEquals("LOCALIZED_WS_ERR", afterRunLessErr.error)
    }

    @Test fun eventErrorDiscardsRunIdSoTrailingTurnDoneNeverInjectsGhostMessage() {
        val base = AgentSessionState(
            catalogLoaded = true,
            agents = listOf(agyAgent),
            allowedRoots = listOf("/work"),
            selectedAgentId = "agy",
            selectedCwd = "/work",
        )
        var st = AgentStreamReducer.onPromptSubmitted(base, "run-boom", "Run tests")
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-boom",
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_ERROR, error = "CLI crashed"),
            ),
        )
        assertNull(st.activeRunId)
        assertTrue("run-boom" in st.discardedRunIds)

        st = AgentStreamReducer.onNewConversation(st)
        assertTrue(st.messages.isEmpty())
        assertEquals("", st.conversationId)

        // Trailing turn_done for the already-errored run must be ignored.
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-boom",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_TURN_DONE,
                    conversationId = "hijacked-conv",
                    text = "ghost reply",
                ),
            ),
        )
        assertTrue(st.messages.isEmpty())
        assertEquals("", st.conversationId)
    }

    @Test fun findToolIndexDoesNotHijackParallelToolsAndMergeToolOutputPreservesRepeatedChunks() {
        val base = AgentSessionState(
            catalogLoaded = true,
            agents = listOf(agyAgent),
            allowedRoots = listOf("/work"),
            selectedAgentId = "agy",
            selectedCwd = "/work",
        )
        var st = AgentStreamReducer.onPromptSubmitted(base, "run-tools", "Run parallel checks")

        // Tool 1 starts running
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-tools",
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TOOL_START, toolId = "t-1", toolName = "bash"),
            ),
        )
        // Tool 2 arrives directly via TOOL_UPDATE with an unseen non-blank toolId: must NOT hijack t-1!
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-tools",
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TOOL_UPDATE, toolId = "t-2", toolName = "grep", toolOutput = "hit\n"),
            ),
        )
        val toolsAfterParallel = st.messages.last().tools
        assertEquals(2, toolsAfterParallel.size)
        assertEquals("t-1", toolsAfterParallel[0].id)
        assertEquals("", toolsAfterParallel[0].output)
        assertEquals("t-2", toolsAfterParallel[1].id)
        assertEquals("hit\n", toolsAfterParallel[1].output)

        // Blank toolId still falls back to last RUNNING tool (t-2)
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-tools",
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TOOL_UPDATE, toolId = "", toolOutput = "\n"),
            ),
        )
        assertEquals("hit\n\n", st.messages.last().tools[1].output)

        // Repeated incremental chunks (".", ".", "\n", "ok\n", "ok\n") must NOT be dropped on TOOL_UPDATE
        listOf(".", ".", ".", "\n", "\n", "ok\n", "ok\n").forEach { chunk ->
            st = AgentStreamReducer.reduce(
                st,
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = "run-tools",
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TOOL_UPDATE, toolId = "t-1", toolOutput = chunk),
                ),
            )
        }
        assertEquals("...\n\nok\nok\n", st.messages.last().tools[0].output)

        // Cumulative replacement on TOOL_UPDATE replaces cleanly without duplicating prefix
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-tools",
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TOOL_UPDATE, toolId = "t-1", toolOutput = "...\n\nok\nok\ndone\n"),
            ),
        )
        assertEquals("...\n\nok\nok\ndone\n", st.messages.last().tools[0].output)

        // Identical full echo on TOOL_END does not duplicate output
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-tools",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_TOOL_END,
                    toolId = "t-1",
                    toolOutput = "...\n\nok\nok\ndone\n",
                    toolSuccess = true,
                ),
            ),
        )
        assertEquals("...\n\nok\nok\ndone\n", st.messages.last().tools[0].output)
        assertEquals(AgentToolStatus.DONE, st.messages.last().tools[0].status)
    }

    @Test fun windowsDriveRootAndUnixRootPathHelpersWork() {
        // Windows drive roots
        assertEquals("C:\\", parentDirWithinRoots("C:\\Work", listOf("C:\\")))
        assertEquals("C:\\Work", parentDirWithinRoots("C:\\Work\\repo", listOf("C:\\")))
        assertNull(parentDirWithinRoots("C:\\", listOf("C:\\")))
        assertEquals("C:\\", shortPathLabel("C:\\"))
        assertEquals("C:\\", shortPathLabel("C:\\\\"))
        assertEquals("Work", shortPathLabel("C:\\Work"))
        assertEquals("Work", shortPathLabel("C:\\Work\\"))

        // Unix root
        assertEquals("/", parentDirWithinRoots("/work", listOf("/")))
        assertEquals("/work", parentDirWithinRoots("/work/repo", listOf("/")))
        assertNull(parentDirWithinRoots("/", listOf("/")))
        assertEquals("/", shortPathLabel("/"))
        assertEquals("/", shortPathLabel("///"))
        assertEquals("work", shortPathLabel("/work"))
        assertEquals("work", shortPathLabel("/work/"))
    }

    @Test fun disabledAgentsDiscoveredWorkspacesAndPerMessageAgentIdentityWork() {
        val disabledClaude = AgentDescriptor(
            id = "claude",
            name = "Claude Code",
            available = true,
            disabled = true,
            statusReason = "Disabled in host settings",
            supportsStream = true,
            supportsPty = true,
        )
        val codex = AgentDescriptor(
            id = "codex",
            name = "OpenAI Codex",
            available = true,
            disabled = false,
            supportsStream = true,
            supportsPty = true,
        )
        val ws = AgentDiscoveredWorkspace(
            path = "/repo",
            agentIds = listOf("codex"),
            allowed = true,
            sessionCount = 3,
            lastUsedAt = 1796520000L,
        )
        var st = AgentStreamReducer.reduce(
            AgentSessionState(),
            AgentMessage(
                type = Wire.AGENT_MSG_CATALOG,
                catalog = AgentCatalog(
                    agents = listOf(disabledClaude, codex),
                    allowedRoots = listOf("/repo"),
                    defaultAgentId = "claude",
                    defaultCwd = "/repo",
                    discoveredWorkspaces = listOf(ws),
                    canManageRoots = true,
                ),
            ),
        )
        // Disabled default agent must be skipped in favor of selectable codex
        assertEquals("codex", st.selectedAgentId)
        assertTrue(st.canSend)
        assertTrue(st.canManageRoots)
        assertEquals(listOf(ws), st.discoveredWorkspaces)

        // Selecting disabled agent is rejected
        st = AgentStreamReducer.onSelectAgent(st, "claude")
        assertEquals("codex", st.selectedAgentId)

        // Messages capture agentId & agentName at submission so switching agents never relabels old bubbles
        st = AgentStreamReducer.onPromptSubmitted(st, "run-1", "Hi Codex")
        assertEquals("codex", st.messages.last().agentId)
        assertEquals("OpenAI Codex", st.messages.last().agentName)

        // Opening history item for disabled agent is rejected and preserves existing state
        val badHistory = AgentHistoryItem(agentId = "claude", cwd = "/repo", conversationId = "c-disabled", source = "native")
        val afterBadOpen = AgentStreamReducer.onOpenConversation(st, badHistory, unavailableError = "UNAVAILABLE")
        assertEquals("codex", afterBadOpen.selectedAgentId)
        assertEquals(2, afterBadOpen.messages.size)
        assertEquals("Disabled in host settings", afterBadOpen.error)

        // Empty allowed roots disables canSend
        val noRoots = AgentStreamReducer.reduce(
            AgentSessionState(),
            AgentMessage(
                type = Wire.AGENT_MSG_CATALOG,
                catalog = AgentCatalog(agents = listOf(codex), allowedRoots = emptyList(), defaultAgentId = "codex"),
            ),
        )
        assertEquals("", noRoots.selectedCwd)
        assertFalse(noRoots.canSend)
    }

    @Test fun utf8ByteCapsEnforceLimitsWithTruncationNoticeAndNoBrokenSurrogates() {
        val base = AgentSessionState(
            catalogLoaded = true,
            agents = listOf(agyAgent),
            allowedRoots = listOf("/work"),
            selectedAgentId = "agy",
            selectedCwd = "/work",
        )
        var st = AgentStreamReducer.onPromptSubmitted(base, "run-cap", "Stream lots of data")

        // 1) Thinking cap (128 KiB UTF-8) with 3-byte CJK + 4-byte emoji
        val cjkChunk = "汉".repeat(4096) + "🚀".repeat(1024) // 16384 UTF-8 bytes per chunk
        repeat(10) {
            st = AgentStreamReducer.reduce(
                st,
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = "run-cap",
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_THINKING_DELTA, text = cjkChunk),
                ),
            )
        }
        val thinking = st.messages.last().thinking
        val thinkingBytes = thinking.toByteArray(Charsets.UTF_8).size
        assertTrue("thinking bytes $thinkingBytes exceeded ${AgentStreamReducer.MAX_THINKING_BYTES}", thinkingBytes <= AgentStreamReducer.MAX_THINKING_BYTES)
        assertTrue(thinking.endsWith("\n…(truncated)"))
        assertEquals(thinking, String(thinking.toByteArray(Charsets.UTF_8), Charsets.UTF_8))

        // 2) Message text cap (512 KiB UTF-8)
        val bigTextChunk = "中".repeat(16384) // 49152 UTF-8 bytes per chunk
        repeat(12) {
            st = AgentStreamReducer.reduce(
                st,
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = "run-cap",
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = bigTextChunk),
                ),
            )
        }
        val text = st.messages.last().text
        val textBytes = text.toByteArray(Charsets.UTF_8).size
        assertTrue("text bytes $textBytes exceeded ${AgentStreamReducer.MAX_MESSAGE_TEXT_BYTES}", textBytes <= AgentStreamReducer.MAX_MESSAGE_TEXT_BYTES)
        assertTrue(text.endsWith("\n…(truncated)"))
        assertEquals(text, String(text.toByteArray(Charsets.UTF_8), Charsets.UTF_8))

        // 3) Tool output tail cap (64 KiB UTF-8)
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-cap",
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TOOL_START, toolId = "t-big", toolName = "cat"),
            ),
        )
        repeat(6) {
            st = AgentStreamReducer.reduce(
                st,
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = "run-cap",
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TOOL_UPDATE, toolId = "t-big", toolOutput = cjkChunk),
                ),
            )
        }
        val toolOut = st.messages.last().tools.single().output
        val toolBytes = toolOut.toByteArray(Charsets.UTF_8).size
        assertTrue("tool output bytes $toolBytes exceeded ${AgentStreamReducer.MAX_TOOL_OUTPUT_BYTES}", toolBytes <= AgentStreamReducer.MAX_TOOL_OUTPUT_BYTES)
        assertTrue(toolOut.startsWith("…(truncated)\n"))
        assertEquals(toolOut, String(toolOut.toByteArray(Charsets.UTF_8), Charsets.UTF_8))
    }

    @Test fun matchAuthorizedRootHandlesExactNormalizedAndSymlinkResolvedRoots() {
        // Exact match
        assertEquals(
            "/work/app",
            matchAuthorizedRoot(
                prevRoots = listOf("/work"),
                nextRoots = listOf("/work", "/work/app"),
                requestedPath = "/work/app",
            ),
        )
        // Symlink resolution: requested /tmp/link, host canonicalized to /private/tmp/real
        assertEquals(
            "/private/tmp/real",
            matchAuthorizedRoot(
                prevRoots = listOf("/work"),
                nextRoots = listOf("/work", "/private/tmp/real"),
                requestedPath = "/tmp/link",
            ),
        )
        // Already existed under normalized form with trailing slash
        assertEquals(
            "/work/app",
            matchAuthorizedRoot(
                prevRoots = listOf("/work/app"),
                nextRoots = listOf("/work/app"),
                requestedPath = "/work/app/",
            ),
        )
        // Nothing matching or newly added
        assertNull(
            matchAuthorizedRoot(
                prevRoots = listOf("/work"),
                nextRoots = listOf("/work"),
                requestedPath = "/other/missing",
            ),
        )
    }

    @Test fun liveProgressPhaseCancellationAndToolHelpersWork() {
        val base = AgentSessionState(
            catalogLoaded = true,
            agents = listOf(agyAgent),
            allowedRoots = listOf("/work"),
            selectedAgentId = "agy",
            selectedCwd = "/work",
        )
        var st = AgentStreamReducer.onPromptSubmitted(base, "run-live", "Check repo")
        assertEquals("starting", st.messages.last().activePhase)
        assertTrue(st.messages.last().startedAtMs > 0L)

        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(type = Wire.AGENT_MSG_EVENT, runId = "run-live", event = AgentStreamEvent(kind = Wire.AGENT_EVENT_STATUS, status = "Thinking…")),
        )
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(type = Wire.AGENT_MSG_EVENT, runId = "run-live", event = AgentStreamEvent(kind = Wire.AGENT_EVENT_THINKING_DELTA, text = "Inspecting files")),
        )
        assertEquals("thinking", st.messages.last().activePhase)
        assertEquals("", st.messages.last().statusText)

        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-live",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_TOOL_START,
                    toolId = "c1",
                    toolName = "commandExecution",
                    toolSummary = "\"C:\\Program Files\\PowerShell\\7\\pwsh.exe\" -Command 'git status'",
                ),
            ),
        )
        assertEquals("tool", st.messages.last().activePhase)
        val (toolName, toolSummary) = formatAgentToolDisplay(st.messages.last().tools.single())
        assertEquals("Shell", toolName)
        assertEquals("git status", toolSummary)

        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(type = Wire.AGENT_MSG_EVENT, runId = "run-live", event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TURN_DONE, status = "cancelled")),
        )
        assertFalse(st.messages.last().streaming)
        assertEquals("", st.messages.last().activePhase)
        assertTrue(st.messages.last().cancelled)
        assertEquals(AgentToolStatus.ERROR, st.messages.last().tools.single().status)
    }

    @Test fun singleRunWorktreeTracksInspectionCwdClearsOnSwitchAndSessionAcceptIsAgentSessionDecodes() {
        val acceptWire = Wire.json.decodeFromString<SessionAcceptPayload>("""{"accepted":true,"is_agent_session":true}""")
        assertEquals(true, acceptWire.isAgentSession)
        assertTrue(acceptWire.isAgentKind)
        val acceptKind = Wire.json.decodeFromString<SessionAcceptPayload>("""{"accepted":true,"session_kind":"agent"}""")
        assertNull(acceptKind.isAgentSession)
        assertTrue(acceptKind.isAgentKind)

        val base = AgentSessionState(
            catalogLoaded = true,
            agents = listOf(agyAgent, customPtyOnly),
            allowedRoots = listOf("/repo", "/repo2"),
            selectedAgentId = "agy",
            selectedCwd = "/repo",
            useWorktree = true,
        )
        var st = AgentStreamReducer.onPromptSubmitted(base, "run-wt-1", "Implement in worktree")
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-wt-1",
                taskId = "run-wt-1",
                cwd = "/repo/.deskpeer-worktrees/wt-1",
                worktreePath = "/repo/.deskpeer-worktrees/wt-1",
                branch = "dp/wt-1",
                event = AgentStreamEvent(kind = Wire.AGENT_EVENT_STATUS, status = "Isolated Git worktree ready: dp/wt-1"),
            ),
        )
        assertEquals("/repo/.deskpeer-worktrees/wt-1", st.activeWorktreePath)
        assertEquals("dp/wt-1", st.activeWorktreeBranch)
        assertEquals("/repo/.deskpeer-worktrees/wt-1", st.effectiveInspectionCwd)

        // Worktree survives snapshot round-trip across reconnect
        val restored = AgentStreamReducer.fromSnapshot(AgentStreamReducer.toSnapshot(st))
        assertEquals("/repo/.deskpeer-worktrees/wt-1", restored.effectiveInspectionCwd)

        // Worktree apply clears activeWorktreePath back to selectedCwd
        val applied = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_WORKTREE_ACTION_RESULT,
                cwd = "/repo",
                worktreePath = "/repo/.deskpeer-worktrees/wt-1",
                ok = true,
                message = "Applied worktree",
                worktrees = emptyList(),
            ),
        )
        assertEquals("", applied.activeWorktreePath)
        assertEquals("/repo", applied.effectiveInspectionCwd)

        // Switching conversation / workspace / agent clears activeWorktreePath and activeTaskId
        assertEquals("", AgentStreamReducer.onNewConversation(st).activeWorktreePath)
        assertEquals("", AgentStreamReducer.onNewConversation(st).activeTaskId)
        assertEquals("", AgentStreamReducer.onSelectWorkspace(st, "/repo2").activeWorktreePath)
        assertEquals("", AgentStreamReducer.onSelectAgent(st, "custom-tui").activeWorktreePath)
    }

    @Test fun batchBTotalToolsPrefixRetentionToolClassifierMultiApprovalReconnectAndProjectTree() {
        // 1. total_tools ID anchoring, msgBaseOffset > 0 prefix retention, and empty-refresh guard
        val base = AgentSessionState(
            catalogLoaded = true,
            agents = listOf(agyAgent),
            allowedRoots = listOf("/repo"),
            selectedAgentId = "agy",
            selectedCwd = "/repo",
            conversationId = "conv-live",
        )
        var st = AgentStreamReducer.reduce(
            base,
            AgentMessage(
                type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                conversationId = "conv-live",
                totalMessages = 3,
                inProgress = true,
                messages = listOf(
                    top.syngnat.deskpeer.core.model.AgentHistoryMessage(role = "user", text = "Turn 1"),
                    top.syngnat.deskpeer.core.model.AgentHistoryMessage(role = "assistant", text = "Reply 1"),
                    top.syngnat.deskpeer.core.model.AgentHistoryMessage(
                        role = "assistant",
                        text = "Working...",
                        inProgress = true,
                        totalTools = 85,
                        tools = listOf(
                            top.syngnat.deskpeer.core.model.AgentHistoryToolItem(name = "edit_file", summary = "a.kt", status = "running"),
                        ),
                    ),
                ),
            ),
        )
        assertTrue(st.externalInProgress)
        assertEquals(listOf("hist-1", "hist-2", "hist-3"), st.messages.map { it.id })
        assertEquals("ht-3-85", st.messages.last().tools.single().id)

        // Frame-fit refresh sheds prefix (msgBaseOffset = 2) -> retains hist-1 and hist-2
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                conversationId = "conv-live",
                refresh = true,
                totalMessages = 3,
                inProgress = true,
                messages = listOf(
                    top.syngnat.deskpeer.core.model.AgentHistoryMessage(
                        role = "assistant",
                        text = "Still working...",
                        inProgress = true,
                        totalTools = 86,
                        tools = listOf(
                            top.syngnat.deskpeer.core.model.AgentHistoryToolItem(name = "edit_file", summary = "b.kt", status = "running"),
                        ),
                    ),
                ),
            ),
        )
        assertEquals(listOf("hist-1", "hist-2", "hist-3"), st.messages.map { it.id })
        assertEquals("ht-3-86", st.messages.last().tools.single().id)

        // Empty refresh=true never wipes non-empty messages and settles externalInProgress when inProgress=false
        st = AgentStreamReducer.reduce(
            st,
            AgentMessage(
                type = Wire.AGENT_MSG_HISTORY_MESSAGES,
                conversationId = "conv-live",
                refresh = true,
                inProgress = false,
                messages = emptyList(),
            ),
        )
        assertEquals(3, st.messages.size)
        assertFalse(st.externalInProgress)
        assertFalse(st.messages.last().streaming)

        // 2. Exact tool classifier & cleanAgentToolSummary
        assertEquals(AgentToolCategory.OTHER, classifyAgentToolKind("TodoWrite"))
        assertEquals(AgentToolCategory.OTHER, classifyAgentToolKind("review"))
        assertEquals(AgentToolCategory.OTHER, classifyAgentToolKind("open_browser"))
        assertEquals(AgentToolCategory.EDIT, classifyAgentToolKind("create"))
        assertEquals(AgentToolCategory.SEARCH, classifyAgentToolKind("listfiles"))
        assertEquals("C:\\work\\a.go…", cleanAgentToolSummary("\"C:\\\\work\\\\a.go…\""))
        assertEquals("C:\\work\\b.go", cleanAgentToolSummary("\"C:\\\\work\\\\b.go"))
        val summary = summarizeAgentToolActivity(
            listOf(
                AgentToolCard(id = "1", name = "TodoWrite", summary = "task.md", status = AgentToolStatus.DONE),
                AgentToolCard(id = "2", name = "edit_file", summary = "./src/main.kt", status = AgentToolStatus.DONE),
                AgentToolCard(id = "3", name = "write_file", summary = "src\\main.kt", status = AgentToolStatus.DONE),
            ),
        )
        assertEquals(1, summary.editedFiles)

        // 3. Multi-approval audit trail & fromSnapshot preserving RUNNING tools when activeTaskId non-blank
        var runSt = AgentStreamReducer.onPromptSubmitted(base.copy(conversationId = ""), "run-m1", "Deploy")
        runSt = AgentStreamReducer.reduce(
            runSt,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-m1",
                taskId = "run-m1",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_TOOL_START,
                    toolId = "t1",
                    toolName = "bash",
                    toolSummary = "echo 1",
                ),
            ),
        )
        runSt = AgentStreamReducer.reduce(
            runSt,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-m1",
                taskId = "run-m1",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_APPROVAL_REQUEST,
                    approval = top.syngnat.deskpeer.core.model.AgentApprovalRequest(id = "ap-1", title = "First"),
                ),
            ),
        )
        runSt = AgentStreamReducer.reduce(
            runSt,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-m1",
                taskId = "run-m1",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_APPROVAL_RESOLVED,
                    approval = top.syngnat.deskpeer.core.model.AgentApprovalRequest(id = "ap-1", title = "First", decision = "allow_once"),
                ),
            ),
        )
        runSt = AgentStreamReducer.reduce(
            runSt,
            AgentMessage(
                type = Wire.AGENT_MSG_EVENT,
                runId = "run-m1",
                taskId = "run-m1",
                event = AgentStreamEvent(
                    kind = Wire.AGENT_EVENT_APPROVAL_REQUEST,
                    approval = top.syngnat.deskpeer.core.model.AgentApprovalRequest(id = "ap-2", title = "Second"),
                ),
            ),
        )
        assertEquals(2, runSt.messages.last().approvals.size)
        assertEquals("allow_once", runSt.messages.last().approvals[0].decision)
        assertEquals("ap-2", runSt.messages.last().pendingApproval?.id)

        val snapRestored = AgentStreamReducer.fromSnapshot(AgentStreamReducer.toSnapshot(runSt))
        assertEquals(AgentToolStatus.RUNNING, snapRestored.messages.last().tools.single().status)
        val resubscribed = AgentStreamReducer.reduce(
            snapRestored,
            AgentMessage(
                type = Wire.AGENT_MSG_TASK_SUBSCRIBED,
                taskId = "run-m1",
                task = top.syngnat.deskpeer.core.model.AgentTaskSummary(
                    taskId = "run-m1",
                    runId = "run-m1",
                    agentId = "agy",
                    cwd = "/repo",
                    status = Wire.AGENT_TASK_STATUS_RUNNING,
                ),
            ),
        )
        assertTrue(resubscribed.messages.last().streaming)

        // 4. LocalizeAgentStatus & AgentProjectTree pinned-first + allowedRoots check
        val tmpl = AgentStatusTemplates(
            startingMcp = { "MCP:$it" },
            mcpReady = { "READY:$it" },
            retrying = { "RETRY:$it" },
            planProgress = { "PLAN:$it" },
            stepProgress = { f, s -> "STEP:$f->$s" },
            worktreeReady = { "WT:$it" },
            thinking = "THINK",
            planning = "PLANNING",
            running = "RUN",
            waitingApproval = "WAIT_AP",
            waitingAnswer = "WAIT_Q",
        )
        assertEquals("MCP:github", localizeAgentStatus("Starting MCP server: github", tmpl))
        assertEquals("STEP:2/5->Run tests", localizeAgentStatus("Step 2/5: Run tests", tmpl))

        val treeState = base.copy(
            canManageRoots = true,
            allowedRoots = listOf("/repo"),
            history = listOf(
                AgentHistoryItem(agentId = "agy", cwd = "/repo", conversationId = "c-old-pinned", title = "Pinned", updatedAt = 100L, pinned = true),
                AgentHistoryItem(agentId = "agy", cwd = "/repo", conversationId = "c-newer", title = "Newer", updatedAt = 200L, pinned = false),
                AgentHistoryItem(agentId = "agy", cwd = "/unallowed/arch", conversationId = "c-arch", title = "Archived", updatedAt = 300L, archived = true),
            ),
        )
        val activeTree = buildAgentProjectTree(treeState, archiveFilter = "active")
        assertEquals(listOf("c-old-pinned", "c-newer"), activeTree.first { it.path == "/repo" }.sessions.map { it.conversationId })
        val archivedTree = buildAgentProjectTree(treeState, archiveFilter = "archived")
        assertFalse(archivedTree.single { it.path == "/unallowed/arch" }.allowed)
    }

    @Test
    fun batchCVirtualDiffRowsDefaultCollapsesSecondaryFilesAndCapsHugeHunks() {
        val hugeLines = (1..350).map { idx -> if (idx % 2 == 0) "+line $idx" else " context $idx" }
        val files = listOf(
            top.syngnat.deskpeer.core.model.AgentGitFileDiff(
                path = "src/Primary.kt",
                status = "M",
                additions = 175,
                deletions = 0,
                hunks = listOf(
                    top.syngnat.deskpeer.core.model.AgentGitDiffHunk(
                        header = "@@ -1,175 +1,350 @@",
                        lines = hugeLines,
                    ),
                ),
            ),
            top.syngnat.deskpeer.core.model.AgentGitFileDiff(
                path = "src/Secondary.kt",
                status = "A",
                additions = 10,
                hunks = listOf(
                    top.syngnat.deskpeer.core.model.AgentGitDiffHunk(
                        header = "@@ -0,0 +1,10 @@",
                        lines = (1..10).map { "+sec $it" },
                    ),
                ),
            ),
        )

        // Default: only 1st file expanded, capped at 200 diff lines + ShowAllLinesToggle; 2nd file collapsed to header
        val initialRows = top.syngnat.deskpeer.ui.n4.screens.buildVirtualDiffRows(
            files = files,
            expandedFiles = setOf(files[0].path),
            showAllLinesFiles = emptySet(),
            stagedFiles = setOf("src/Primary.kt"),
        )
        val headers = initialRows.filterIsInstance<top.syngnat.deskpeer.ui.n4.screens.N4VirtualDiffRow.FileHeader>()
        assertEquals(2, headers.size)
        assertTrue(headers[0].expanded)
        assertTrue(headers[0].isStaged)
        assertFalse(headers[1].expanded)
        assertEquals(
            top.syngnat.deskpeer.ui.n4.screens.DEFAULT_DIFF_FILE_LINE_CAP,
            initialRows.count { it is top.syngnat.deskpeer.ui.n4.screens.N4VirtualDiffRow.DiffLine },
        )
        val showAllRow = initialRows.filterIsInstance<top.syngnat.deskpeer.ui.n4.screens.N4VirtualDiffRow.ShowAllLinesToggle>().single()
        assertEquals(350, showAllRow.totalLines)
        assertEquals(initialRows.size, initialRows.map { it.key }.distinct().size)

        // Clicking "Show all 350 lines" expands all 350 lines for Primary.kt without affecting collapsed Secondary.kt
        val expandedRows = top.syngnat.deskpeer.ui.n4.screens.buildVirtualDiffRows(
            files = files,
            expandedFiles = setOf(files[0].path),
            showAllLinesFiles = setOf(files[0].path),
        )
        assertEquals(350, expandedRows.count { it is top.syngnat.deskpeer.ui.n4.screens.N4VirtualDiffRow.DiffLine })
        assertTrue(expandedRows.none { it is top.syngnat.deskpeer.ui.n4.screens.N4VirtualDiffRow.ShowAllLinesToggle })
    }
}
