package top.syngnat.deskpeer.core.session

import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.AgentApprovalOption
import top.syngnat.deskpeer.core.model.AgentApprovalRequest
import top.syngnat.deskpeer.core.model.AgentArtifact
import top.syngnat.deskpeer.core.model.AgentAttachment
import top.syngnat.deskpeer.core.model.AgentCatalog
import top.syngnat.deskpeer.core.model.AgentDescriptor
import top.syngnat.deskpeer.core.model.AgentFileMatch
import top.syngnat.deskpeer.core.model.AgentFilePreview
import top.syngnat.deskpeer.core.model.AgentGitDiff
import top.syngnat.deskpeer.core.model.AgentGitFileDiff
import top.syngnat.deskpeer.core.model.AgentMessage
import top.syngnat.deskpeer.core.model.AgentQuestionAnswerItem
import top.syngnat.deskpeer.core.model.AgentQuestionChoice
import top.syngnat.deskpeer.core.model.AgentQuestionItem
import top.syngnat.deskpeer.core.model.AgentQuestionRequest
import top.syngnat.deskpeer.core.model.AgentReviewFinding
import top.syngnat.deskpeer.core.model.AgentReviewResult
import top.syngnat.deskpeer.core.model.AgentStreamEvent
import top.syngnat.deskpeer.core.model.AgentTaskSummary
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.FsMessage
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.model.TerminalMessage
import top.syngnat.deskpeer.core.model.Wire
import java.io.File
import java.security.MessageDigest

class AgentCockpitTest {
    private val claude = AgentDescriptor(
        id = "claude",
        name = "Claude Code",
        available = true,
        supportsStream = true,
        supportsPty = true,
    )
    private val codex = AgentDescriptor(
        id = "codex",
        name = "Codex CLI",
        available = true,
        supportsStream = true,
        supportsPty = true,
    )

    private fun encode(msg: AgentMessage): String =
        Wire.json.encodeToString(AgentMessage.serializer(), msg)

    private fun newController(
        sent: MutableList<AgentMessage>,
        snapshot: AgentSessionSnapshot? = null,
        onApproval: ((AgentApprovalRequest) -> Unit)? = null,
    ): AgentSessionController {
        val controller = AgentSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sent += Wire.json.decodeFromString<AgentMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
            initialSnapshot = snapshot,
            onApprovalRequested = onApproval,
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_CATALOG,
                    catalog = AgentCatalog(
                        agents = listOf(claude, codex),
                        allowedRoots = listOf("/repo"),
                        defaultAgentId = "claude",
                        defaultCwd = "/repo",
                        defaultApprovalPolicy = Wire.AGENT_APPROVAL_POLICY_BALANCED,
                        supportsSnapshot = true,
                        supportsTasks = true,
                    ),
                ),
            ),
        )
        return controller
    }

    @Test fun toolGroupingSlashCommandsAndFileRefExtractionWork() {
        val groups = groupAgentTools(
            listOf(
                AgentToolCard(id = "t1", name = "read_file", status = AgentToolStatus.DONE),
                AgentToolCard(id = "t2", name = "view_file", status = AgentToolStatus.DONE),
                AgentToolCard(id = "t3", name = "bash", status = AgentToolStatus.RUNNING),
            ),
        )
        assertEquals(2, groups.size)
        assertEquals(AgentToolCategory.READ, groups[0].category)
        assertEquals(2, groups[0].tools.size)
        assertEquals(AgentToolCategory.RUN, groups[1].category)
        assertTrue(groups[1].isRunning)

        assertEquals(listOf(AgentSlashCommand.DIFF), AgentSlashCommand.matching("/di"))
        assertEquals(AgentSlashCommand.entries, AgentSlashCommand.matching("/"))
        assertTrue(AgentSlashCommand.matching("hello").isEmpty())

        val refs = extractWorkspaceFileRefs("Check `src/Main.kt:42` and internal/protocol/agent.go, ignore https://example.com/a.png")
        assertEquals(listOf("src/Main.kt:42", "internal/protocol/agent.go"), refs.map { it.raw })
    }

    @Test fun diffRevertPreviewAndSearchFilesRoundTrip() {
        val sent = mutableListOf<AgentMessage>()
        val controller = newController(sent)

        assertTrue(controller.requestGitDiff())
        assertEquals(Wire.AGENT_MSG_GIT_DIFF, sent.last().type)
        assertTrue(controller.state.value.gitDiffLoading)

        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_GIT_DIFF_RESULT,
                    gitDiff = AgentGitDiff(
                        isGitRepo = true,
                        branch = "main",
                        totalFiles = 1,
                        totalAdditions = 3,
                        files = listOf(AgentGitFileDiff(path = "a.kt", status = "M", additions = 3)),
                    ),
                ),
            ),
        )
        assertFalse(controller.state.value.gitDiffLoading)
        assertEquals("main", controller.state.value.gitDiff?.branch)

        assertTrue(controller.revertGitFile("a.kt"))
        assertEquals(Wire.AGENT_MSG_GIT_REVERT_FILE, sent.last().type)
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_GIT_REVERT_RESULT, path = "a.kt", ok = true)))
        assertNull(controller.state.value.revertingPath)

        assertTrue(controller.readWorkspaceFile("a.kt", startLine = 10, maxLines = 100))
        assertEquals(Wire.AGENT_MSG_READ_FILE, sent.last().type)
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_FILE_PREVIEW,
                    filePreview = AgentFilePreview(path = "a.kt", content = "line 10", startLine = 10, endLine = 10, totalLines = 20),
                ),
            ),
        )
        assertEquals("line 10", controller.state.value.filePreview?.content)

        assertTrue(controller.searchWorkspaceFiles("Main"))
        assertEquals(Wire.AGENT_MSG_SEARCH_FILES, sent.last().type)
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_SEARCH_FILES_RESULT,
                    files = listOf(AgentFileMatch(path = "src/Main.kt", name = "Main.kt")),
                ),
            ),
        )
        assertEquals("src/Main.kt", controller.state.value.fileSearchResults.single().path)
    }

    @Test fun hostSnapshotArtifactAssemblyAndAttachWork() {
        val sent = mutableListOf<AgentMessage>()
        val controller = newController(sent)

        assertTrue(controller.requestHostSnapshot())
        val reqId = sent.last().requestId!!
        assertEquals(Wire.AGENT_MSG_HOST_SNAPSHOT, sent.last().type)
        assertTrue(controller.state.value.snapshotLoading)

        val pngBytes = "fake-png-bytes".toByteArray(Charsets.UTF_8)
        val sha = MessageDigest.getInstance("SHA-256").digest(pngBytes).joinToString("") { "%02x".format(it) }

        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_ARTIFACT_META,
                    requestId = reqId,
                    artifactId = "art-1",
                    artifact = AgentArtifact(id = "art-1", name = "screen.png", mimeType = "image/png", isImage = true, kind = "snapshot", attachmentId = "att-snap-1"),
                    attachment = AgentAttachment(id = "att-snap-1", name = "screen.png", mimeType = "image/png", isImage = true),
                ),
            ),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_ARTIFACT_CHUNK,
                    artifactId = "art-1",
                    offset = 0L,
                    data = AgentMessage.encodeArtifactData(pngBytes),
                ),
            ),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_ARTIFACT_DONE,
                    artifactId = "art-1",
                    sha256 = sha,
                    size = pngBytes.size.toLong(),
                ),
            ),
        )

        val snap = controller.state.value.pendingHostSnapshot
        assertNotNull(snap)
        assertFalse(controller.state.value.snapshotLoading)
        assertTrue(pngBytes.contentEquals(snap!!.bytes))

        assertTrue(controller.attachHostSnapshot())
        assertNull(controller.state.value.pendingHostSnapshot)
        assertEquals("att-snap-1", controller.state.value.pendingAttachments.single().id)
        assertTrue(controller.state.value.pendingAttachments.single().ready)
    }

    @Test fun approvalsCheckpointsAndTaskReplayWork() {
        val sent = mutableListOf<AgentMessage>()
        val notified = mutableListOf<AgentApprovalRequest>()
        val controller = newController(sent, onApproval = { notified += it })

        controller.setApprovalPolicy(Wire.AGENT_APPROVAL_POLICY_STRICT)
        assertTrue(controller.sendAgentPrompt("fix bug"))
        val runMsg = sent.last()
        assertEquals(Wire.AGENT_APPROVAL_POLICY_STRICT, runMsg.approvalPolicy)
        val runId = runMsg.runId!!

        val approval = AgentApprovalRequest(id = "ap-1", action = "bash", title = "Run rm -rf", risk = Wire.AGENT_RISK_HIGH)
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    taskId = runId,
                    seq = 3L,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_APPROVAL_REQUEST, seq = 3L, approval = approval),
                ),
            ),
        )
        assertEquals(1, notified.size)
        assertEquals("ap-1", controller.state.value.messages.last().pendingApproval?.id)

        assertTrue(controller.sendApprovalDecision("ap-1", Wire.AGENT_APPROVAL_ALLOW_ONCE))
        assertEquals(Wire.AGENT_MSG_APPROVAL_DECISION, sent.last().type)
        assertNull(controller.state.value.messages.last().pendingApproval)

        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    taskId = runId,
                    seq = 4L,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TURN_DONE, seq = 4L, checkpointId = "cp-42", changedFiles = 2),
                ),
            ),
        )
        assertEquals("cp-42", controller.state.value.messages.last().checkpointId)
        assertEquals(4L, controller.state.value.lastTaskSeq)

        // Reconnect with exported snapshot auto-subscribes with since_seq = 4
        val snap = controller.exportSnapshot()
        val replayedSent = mutableListOf<AgentMessage>()
        val restored = newController(replayedSent, snapshot = snap)
        restored.onChannelOpen()
        val subMsg = replayedSent.firstOrNull { it.type == Wire.AGENT_MSG_TASK_SUBSCRIBE }
        assertNotNull(subMsg)
        assertEquals(runId, subMsg!!.taskId)
        assertEquals(4L, subMsg.sinceSeq)

        assertTrue(controller.rollbackCheckpoint("cp-42"))
        assertEquals(Wire.AGENT_MSG_ROLLBACK_CHECKPOINT, sent.last().type)
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_ROLLBACK_RESULT, checkpointId = "cp-42", ok = true)))
        assertNull(controller.state.value.rollingBackCheckpointId)
    }

    @Test fun taskBoardHandoffCrossReviewAndEscalationWork() {
        val sent = mutableListOf<AgentMessage>()
        val controller = newController(sent)

        assertTrue(controller.refreshTasks())
        assertEquals(Wire.AGENT_MSG_TASK_LIST, sent.last().type)
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_TASK_LIST_RESULT,
                    tasks = listOf(AgentTaskSummary(taskId = "t-9", agentId = "codex", cwd = "/repo", status = Wire.AGENT_TASK_STATUS_RUNNING)),
                ),
            ),
        )
        assertEquals(1, controller.state.value.tasks.size)

        assertTrue(controller.handoffAgent("codex", "continue"))
        assertEquals(Wire.AGENT_MSG_HANDOFF, sent.last().type)
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_HANDOFF_RESULT,
                    taskId = "t-handoff",
                    runId = "r-handoff",
                    agentId = "codex",
                    cwd = "/repo",
                    prompt = "continue",
                ),
            ),
        )
        assertEquals("codex", controller.state.value.selectedAgentId)
        assertEquals("t-handoff", controller.state.value.activeTaskId)

        assertTrue(controller.crossReview(reviewerAgentId = "claude"))
        assertEquals(Wire.AGENT_MSG_CROSS_REVIEW, sent.last().type)
        val finding = AgentReviewFinding(id = "f-1", severity = Wire.AGENT_REVIEW_SEVERITY_HIGH, file = "a.kt", line = 5, title = "Null check")
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_REVIEW_RESULT,
                    review = AgentReviewResult(reviewerAgentId = "claude", findings = listOf(finding)),
                ),
            ),
        )
        assertEquals(1, controller.state.value.reviewResult?.findings?.size)

        // Cancel active handoff run before sending fix prompt
        controller.cancelAgentRun()
        assertTrue(controller.fixReviewFindings(listOf(finding)))
        assertEquals(Wire.AGENT_MSG_RUN, sent.last().type)
        assertTrue(sent.last().prompt!!.contains("a.kt:5"))

        // Escalation initial_cwd in SessionRequestPayload, TerminalSessionController, FileManagerController
        val reqPayload = buildSessionRequestPayload(
            guest = false,
            pin = null,
            target = Device(id = "d1", name = "PC", platform = "linux"),
            sessionId = "s1",
            localDeviceId = "c1",
            capabilities = listOf("screen"),
            videoCodecs = listOf("vp9"),
            videoCodec = "auto",
            transport = "p2p",
            sessionKind = SessionKind.SHELL,
            initialCwd = "/repo/sub",
        )
        assertEquals("/repo/sub", reqPayload.initialCwd)

        val termSent = mutableListOf<TerminalMessage>()
        val termCtrl = TerminalSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                termSent += Wire.json.decodeFromString<TerminalMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
            initialCwd = "/repo/sub",
        )
        termCtrl.onChannelOpen()
        assertEquals("/repo/sub", termSent.single().cwd)

        val fsSent = mutableListOf<FsMessage>()
        val fmCtrl = FileManagerController(
            localFs = JvmLocalFsProvider(File("/tmp")),
            isClosed = { false },
            isFsOpen = { true },
            isFilesOpen = { true },
            sendFsRaw = { bytes ->
                fsSent += Wire.json.decodeFromString<FsMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            sendFilesBinary = { true },
            filesBufferedAmount = { 0L },
            initialCwd = "/repo/sub",
            syncIncomingForTest = true,
        )
        fmCtrl.handleFsRawMessage(Wire.json.encodeToString(FsMessage.serializer(), FsMessage(type = "hello", ok = true, homeDir = "/home/user")).toByteArray(Charsets.UTF_8))
        assertEquals("/repo/sub", fsSent.lastOrNull { it.type == "list" }?.path)
    }

    @Test fun midStreamSeqPersistedReplayDeduplicatedAndRevertRefreshesDiff() {
        val sent = mutableListOf<AgentMessage>()
        val controller = newController(sent)

        assertTrue(controller.sendAgentPrompt("stream task"))
        val runId = controller.state.value.activeRunId!!
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    taskId = runId,
                    seq = 2L,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "Hello", seq = 2L),
                ),
            ),
        )
        assertEquals(2L, controller.state.value.lastTaskSeq)

        // Duplicate replay (seq <= lastTaskSeq) must be dropped, while seq > lastTaskSeq is applied
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    taskId = runId,
                    seq = 2L,
                    replay = true,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = "Hello", seq = 2L),
                ),
            ),
        )
        assertEquals("Hello", controller.state.value.messages.last().text)

        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    taskId = runId,
                    seq = 3L,
                    replay = true,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_TEXT_DELTA, text = " World", seq = 3L),
                ),
            ),
        )
        assertEquals("Hello World", controller.state.value.messages.last().text)
        assertEquals(3L, controller.state.value.lastTaskSeq)

        // Successful revert auto-refreshes git_diff when gitDiff was previously loaded
        controller.requestGitDiff()
        controller.handleRawMessage(
            encode(AgentMessage(type = Wire.AGENT_MSG_GIT_DIFF_RESULT, gitDiff = AgentGitDiff(isGitRepo = true))),
        )
        val beforeRevertCount = sent.count { it.type == Wire.AGENT_MSG_GIT_DIFF }
        controller.revertGitFile("a.kt")
        controller.handleRawMessage(encode(AgentMessage(type = Wire.AGENT_MSG_GIT_REVERT_RESULT, path = "a.kt", ok = true)))
        assertEquals(beforeRevertCount + 1, sent.count { it.type == Wire.AGENT_MSG_GIT_DIFF })
    }

    @Test fun interactiveApprovalOptionsAndQuestionsRoundTrip() {
        val sent = mutableListOf<AgentMessage>()
        val controller = newController(sent)
        assertTrue(controller.sendAgentPrompt("Run command and confirm"))
        val runId = sent.last { it.type == Wire.AGENT_MSG_RUN }.runId!!

        val approval = AgentApprovalRequest(
            id = "ap-opt-1",
            action = "run_command",
            toolName = "run_command",
            title = "Run shell command",
            detail = "sc.exe query DeskPeerService",
            risk = Wire.AGENT_RISK_MEDIUM,
            options = listOf(
                AgentApprovalOption(id = "opt-1", label = "Yes, run command", decision = Wire.AGENT_APPROVAL_ALLOW_ONCE),
                AgentApprovalOption(id = "opt-3", label = "Yes, always allow", decision = Wire.AGENT_APPROVAL_ALLOW_ALWAYS),
            ),
        )
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_EVENT,
                    runId = runId,
                    taskId = runId,
                    seq = 1L,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_APPROVAL_REQUEST, seq = 1L, approval = approval),
                ),
            ),
        )
        assertEquals(2, controller.state.value.messages.last().pendingApproval?.options?.size)
        assertTrue(controller.sendApprovalDecision("ap-opt-1", Wire.AGENT_APPROVAL_ALLOW_ALWAYS, optionId = "opt-3"))
        val apSent = sent.last { it.type == Wire.AGENT_MSG_APPROVAL_DECISION }
        assertEquals(Wire.AGENT_APPROVAL_ALLOW_ALWAYS, apSent.decision)
        assertEquals("opt-3", apSent.optionId)
        assertNull(controller.state.value.messages.last().pendingApproval)

        val question = AgentQuestionRequest(
            id = "q-1",
            title = "Confirm target",
            questions = listOf(
                AgentQuestionItem(
                    id = "env",
                    header = "Env",
                    question = "Which environment?",
                    allowOther = true,
                    options = listOf(
                        AgentQuestionChoice(id = "staging", label = "Staging", recommended = true),
                        AgentQuestionChoice(id = "prod", label = "Production"),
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
                    seq = 2L,
                    event = AgentStreamEvent(kind = Wire.AGENT_EVENT_QUESTION_REQUEST, seq = 2L, question = question),
                ),
            ),
        )
        assertEquals("q-1", controller.state.value.messages.last().pendingQuestion?.id)

        val answers = listOf(AgentQuestionAnswerItem(questionId = "env", selected = listOf("staging")))
        assertTrue(controller.sendQuestionAnswer("q-1", answers, cancelled = false))
        val qSent = sent.last { it.type == Wire.AGENT_MSG_QUESTION_ANSWER }
        assertEquals("q-1", qSent.questionId)
        assertEquals(false, qSent.cancelled)
        assertEquals(listOf("staging"), qSent.answers?.first()?.selected)
        assertNull(controller.state.value.messages.last().pendingQuestion)

        // Task subscribe hydrates PendingQuestion and awaiting_input active run
        controller.handleRawMessage(
            encode(
                AgentMessage(
                    type = Wire.AGENT_MSG_TASK_SUBSCRIBED,
                    taskId = "t-q",
                    lastSeq = 5L,
                    task = AgentTaskSummary(
                        taskId = "t-q",
                        runId = "r-q",
                        agentId = "codex",
                        cwd = "/repo",
                        status = Wire.AGENT_TASK_STATUS_AWAITING_INPUT,
                        pendingQuestion = question.copy(id = "q-replay"),
                    ),
                ),
            ),
        )
        assertEquals("r-q", controller.state.value.activeRunId)
        assertEquals("q-replay", controller.state.value.messages.last().pendingQuestion?.id)
    }

    @Test fun codexToolClassificationUnwrapPreviewAndElapsedHelpersWork() {
        assertEquals(AgentToolCategory.EDIT, classifyAgentTool(AgentToolCard(id = "1", name = "fileChange")))
        assertEquals(AgentToolCategory.RUN, classifyAgentTool(AgentToolCard(id = "2", name = "commandExecution")))
        assertEquals(AgentToolCategory.READ, classifyAgentTool(AgentToolCard(id = "3", name = "imageView")))
        assertEquals(AgentToolCategory.SEARCH, classifyAgentTool(AgentToolCard(id = "4", name = "webSearch")))

        assertEquals(
            "git rev-parse --short HEAD",
            unwrapAgentShellCommand("\"C:\\Program Files\\PowerShell\\7\\pwsh.exe\" -Command 'git rev-parse --short HEAD'"),
        )
        assertEquals("go test ./...", unwrapAgentShellCommand("/bin/zsh -lc 'go test ./...'"))
        assertEquals("dir /b", unwrapAgentShellCommand("cmd.exe /d /c \"dir /b\""))

        val preview = liveTailPreview("l1\nl2\nl3\nl4\nl5", maxLines = 2, maxChars = 100)
        assertTrue(preview.startsWith("… "))
        assertTrue(preview.contains("l4") && preview.contains("l5") && !preview.contains("l2"))

        assertEquals("", formatAgentElapsed(400L))
        assertEquals("9s", formatAgentElapsed(9_000L))
        assertEquals("1m 05s", formatAgentElapsed(65_000L))
        assertEquals("1h 02m", formatAgentElapsed(3_720_000L))
    }
}
