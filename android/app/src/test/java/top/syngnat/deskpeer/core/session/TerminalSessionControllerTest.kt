package top.syngnat.deskpeer.core.session

import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.Permissions
import top.syngnat.deskpeer.core.model.SessionAcceptPayload
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.model.ShellProfile
import top.syngnat.deskpeer.core.model.TerminalMessage
import top.syngnat.deskpeer.core.model.Wire

class TerminalSessionControllerTest {
    private val pwsh = ShellProfile(id = "pwsh", name = "PowerShell 7", path = "C:\\Program Files\\PowerShell\\7\\pwsh.exe", isDefault = true)
    private val cmd = ShellProfile(id = "cmd", name = "Command Prompt", path = "C:\\Windows\\System32\\cmd.exe", isDefault = false)
    private val zsh = ShellProfile(id = "zsh", name = "Zsh", path = "/bin/zsh", isDefault = true)

    private fun encode(msg: TerminalMessage): String =
        Wire.json.encodeToString(TerminalMessage.serializer(), msg)

    @Test fun sessionRequestBuilderSetsShellKindShellOnlyPermissionsAndNoVideo() {
        val target = Device(id = "target-win", name = "Office PC", platform = "windows")
        val payload = buildSessionRequestPayload(
            guest = false,
            pin = null,
            target = target,
            sessionId = "sess-shell-1",
            localDeviceId = "ctrl-1",
            capabilities = listOf("screen", "input"),
            videoCodecs = listOf("vp9", "vp8"),
            videoCodec = "auto",
            transport = "p2p",
            sessionKind = SessionKind.SHELL,
        )
        assertEquals(SessionKind.SHELL, payload.sessionKind)
        assertNull(payload.videoCodecs)
        assertNull(payload.videoCodec)
        assertEquals(Permissions.shellOnly(), payload.requestedPermissions)
        assertTrue(Wire.CAPABILITY_SHELL in payload.capabilities)

        // Shell accept compatibility
        assertTrue(isShellAcceptCompatible(true, SessionAcceptPayload(accepted = true, sessionKind = SessionKind.SHELL)))
        assertTrue(isShellAcceptCompatible(true, SessionAcceptPayload(accepted = true, headless = true)))
        assertFalse(isShellAcceptCompatible(true, SessionAcceptPayload(accepted = true, headless = false, sessionKind = SessionKind.DESKTOP)))
        assertTrue(isShellAcceptCompatible(false, SessionAcceptPayload(accepted = true, headless = false, sessionKind = SessionKind.DESKTOP)))
    }

    @Test fun openShellsReadySwitchShellDropsStaleRequestIdsAndPreservesShellId() {
        val sent = mutableListOf<TerminalMessage>()
        val scheduled = mutableListOf<() -> Unit>()
        val controller = TerminalSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sent += Wire.json.decodeFromString<TerminalMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> scheduled += block },
            initialShellId = "pwsh",
            resolveErrorCode = { code -> if (code == "forbidden") "FORBIDDEN_LOCALIZED" else null },
        )

        // Initial open carries preserved shellId and fresh requestId
        controller.onChannelOpen()
        val open1 = sent.last()
        assertEquals(Wire.TERMINAL_MSG_OPEN, open1.type)
        assertEquals("pwsh", open1.shellId)
        assertNotNull(open1.requestId)
        assertEquals("pwsh", controller.exportShellId())

        // Host advertises shells list + owner management permission
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_SHELLS,
                    shells = listOf(pwsh, cmd),
                    defaultShell = "pwsh",
                    canManageShells = true,
                ),
            ),
        )
        assertEquals(2, controller.state.value.shells.size)
        assertEquals("pwsh", controller.state.value.defaultShell)
        assertTrue(controller.state.value.canManageShells)

        // Host confirms ready for open1
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_READY,
                    requestId = open1.requestId,
                    shellId = "pwsh",
                    shell = "PowerShell 7",
                    cols = 80,
                    rows = 28,
                ),
            ),
        )
        assertTrue(controller.state.value.ready)
        assertEquals("pwsh", controller.state.value.shellId)
        assertEquals("PowerShell 7", controller.state.value.shell)

        // Output arrives on generation 1 and schedules a 33ms publish timer
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_OUTPUT,
                    requestId = open1.requestId,
                    data = TerminalMessage.encodeData("PS C:\\> ".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        assertEquals(1, scheduled.size)

        // Switch shell to "cmd" BEFORE timer fires -> resets VT, sends new open with new request_id
        assertTrue(controller.switchShell("cmd"))
        val open2 = sent.last()
        assertEquals(Wire.TERMINAL_MSG_OPEN, open2.type)
        assertEquals("cmd", open2.shellId)
        assertNotEquals(open1.requestId, open2.requestId)
        assertEquals("cmd", controller.exportShellId())
        assertFalse(controller.state.value.ready)
        assertTrue(controller.state.value.lines.isEmpty())

        // Firing generation 1's stale timer must be ignored!
        scheduled.removeAt(0).invoke()
        assertTrue(controller.state.value.lines.isEmpty())
        assertFalse(controller.state.value.ready)

        // L-054: Stale output/exit/ready from open1's request_id must be dropped!
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_OUTPUT,
                    requestId = open1.requestId,
                    data = TerminalMessage.encodeData("stale pwsh output".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_EXIT,
                    requestId = open1.requestId,
                    code = 1,
                ),
            ),
        )
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_READY,
                    requestId = open1.requestId,
                    shellId = "pwsh",
                    shell = "PowerShell 7",
                ),
            ),
        )
        assertTrue(scheduled.isEmpty())
        assertFalse(controller.state.value.exited)
        assertFalse(controller.state.value.ready)
        assertEquals("cmd", controller.state.value.shellId)

        // Resize while awaiting ready for open2 is deferred until open2 ready arrives
        controller.resize(110, 32)
        assertFalse(sent.any { it.type == Wire.TERMINAL_MSG_RESIZE })

        // Matching ready for open2 emits deferred resize and marks ready
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_READY,
                    requestId = open2.requestId,
                    shellId = "cmd",
                    shell = "Command Prompt",
                    cols = 80,
                    rows = 28,
                ),
            ),
        )
        assertTrue(controller.state.value.ready)
        val resizeFrames = sent.filter { it.type == Wire.TERMINAL_MSG_RESIZE }
        assertEquals(1, resizeFrames.size)
        assertEquals(110, resizeFrames[0].cols)
        assertEquals(32, resizeFrames[0].rows)
        assertEquals(open2.requestId, resizeFrames[0].requestId)

        // Fresh output for open2 renders cleanly
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_OUTPUT,
                    requestId = open2.requestId,
                    data = TerminalMessage.encodeData("C:\\>".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        scheduled.removeAt(0).invoke()
        assertEquals(listOf("C:\\>"), controller.state.value.lines)
    }

    @Test fun setDefaultShellRequiresPermissionAndErrorDoesNotBreakActiveShell() {
        val sent = mutableListOf<TerminalMessage>()
        val controller = TerminalSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sent += Wire.json.decodeFromString<TerminalMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
            resolveErrorCode = { code -> if (code == "forbidden") "OWNER_ONLY" else null },
        )

        controller.onChannelOpen()
        val openReq = sent.last().requestId!!
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_READY,
                    requestId = openReq,
                    shellId = "pwsh",
                    shell = "PowerShell 7",
                    shells = listOf(pwsh, cmd),
                    defaultShell = "pwsh",
                    canManageShells = false,
                ),
            ),
        )

        // Refused when canManageShells == false (e.g., guest/non-owner)
        assertFalse(controller.setDefaultShell("cmd"))
        assertFalse(sent.any { it.type == Wire.TERMINAL_MSG_SET_DEFAULT })

        // Enable canManageShells (owner)
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_SHELLS,
                    shells = listOf(pwsh, cmd),
                    defaultShell = "pwsh",
                    canManageShells = true,
                ),
            ),
        )
        assertTrue(controller.setDefaultShell("cmd"))
        val setDefMsg = sent.last()
        assertEquals(Wire.TERMINAL_MSG_SET_DEFAULT, setDefMsg.type)
        assertEquals("cmd", setDefMsg.shellId)
        assertNotNull(setDefMsg.requestId)

        // Error on set_default shows localized error WITHOUT killing ready active shell
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_ERROR,
                    requestId = setDefMsg.requestId,
                    errorCode = "forbidden",
                ),
            ),
        )
        assertEquals("OWNER_ONLY", controller.state.value.error)
        assertTrue("set_default failure must not disable active shell", controller.state.value.ready)

        // Subsequent successful set_default updates defaultShell and normalizes isDefault flags
        assertTrue(controller.setDefaultShell("cmd"))
        val setDefMsg2 = sent.last()
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_SHELLS,
                    requestId = setDefMsg2.requestId,
                    defaultShell = "cmd",
                    shells = listOf(pwsh.copy(isDefault = false), cmd.copy(isDefault = true)),
                    canManageShells = true,
                ),
            ),
        )
        assertNull(controller.state.value.error)
        assertEquals("cmd", controller.state.value.defaultShell)
        assertTrue(controller.state.value.shells.first { it.id == "cmd" }.isDefault)
        assertFalse(controller.state.value.shells.first { it.id == "pwsh" }.isDefault)

        // Close frame emitted exactly once
        val closeBytes = controller.buildCloseFrameIfOpen()
        assertNotNull(closeBytes)
        val decodedClose = Wire.json.decodeFromString<TerminalMessage>(String(closeBytes!!, Charsets.UTF_8))
        assertEquals(Wire.TERMINAL_MSG_CLOSE, decodedClose.type)
        assertEquals(openReq, decodedClose.requestId)
        assertNull(controller.buildCloseFrameIfOpen())
    }

    @Test fun legacyHostWithoutRequestIdStillWorks() {
        val sent = mutableListOf<TerminalMessage>()
        val controller = TerminalSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                sent += Wire.json.decodeFromString<TerminalMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
        )
        controller.onChannelOpen()
        controller.handleRawMessage(
            encode(TerminalMessage(type = Wire.TERMINAL_MSG_READY, shell = "/bin/zsh", shells = listOf(zsh))),
        )
        assertTrue(controller.state.value.ready)
        assertEquals("/bin/zsh", controller.state.value.shell)
        controller.handleRawMessage(
            encode(TerminalMessage(type = Wire.TERMINAL_MSG_OUTPUT, data = TerminalMessage.encodeData("zsh% ".toByteArray(Charsets.UTF_8)))),
        )
        assertEquals(listOf("zsh%"), controller.state.value.lines)
        controller.handleRawMessage(encode(TerminalMessage(type = Wire.TERMINAL_MSG_EXIT, code = 0)))
        assertTrue(controller.state.value.exited)
        assertEquals(0, controller.state.value.exitCode)
    }

    @Test fun inputBlockedBeforeReadyOrOnSendFailureAndDecckmSyncedToState() {
        var allowSend = true
        val sent = mutableListOf<TerminalMessage>()
        val controller = TerminalSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { bytes ->
                if (!allowSend) return@TerminalSessionController false
                sent += Wire.json.decodeFromString<TerminalMessage>(String(bytes, Charsets.UTF_8))
                true
            },
            postDelayedMain = { _, block -> block() },
        )

        // Before channel open and before TERMINAL_MSG_READY, input MUST be rejected
        assertFalse(controller.sendText("early\r"))
        controller.onChannelOpen()
        val openReq = sent.last().requestId!!
        assertFalse(controller.sendText("before-ready\r"))
        assertFalse(sent.any { it.type == Wire.TERMINAL_MSG_INPUT })

        // After ready, input succeeds
        controller.handleRawMessage(
            encode(TerminalMessage(type = Wire.TERMINAL_MSG_READY, requestId = openReq, shell = "/bin/zsh", cols = 80, rows = 28)),
        )
        assertTrue(controller.sendText("ls\r"))
        assertEquals(Wire.TERMINAL_MSG_INPUT, sent.last().type)

        // When sendRaw returns false, sendText returns false so UI preserves typed command
        allowSend = false
        assertFalse(controller.sendText("keep-me\r"))
        allowSend = true

        // DECCKM output toggles TerminalSessionState.appCursorKeys
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_OUTPUT,
                    requestId = openReq,
                    data = TerminalMessage.encodeData("\u001b[?1h".toByteArray(Charsets.UTF_8)),
                ),
            ),
        )
        assertTrue(controller.state.value.appCursorKeys)

        // Channel close resets appCursorKeys and blocks further input
        controller.onChannelClosed()
        assertFalse(controller.state.value.appCursorKeys)
        assertFalse(controller.state.value.ready)
        assertFalse(controller.sendText("after-close\r"))
    }

    @Test fun desktopSessionDoesNotPromoteToHeadlessOnUnsolicitedShellsFrame() {
        val controller = TerminalSessionController(
            isClosed = { false },
            isChannelOpen = { true },
            sendRaw = { true },
            postDelayedMain = { _, block -> block() },
        )

        // Receiving unsolicited `shells` catalog on a desktop session must NOT flip ready or promote to headless mode.
        controller.handleRawMessage(
            encode(
                TerminalMessage(
                    type = Wire.TERMINAL_MSG_SHELLS,
                    shells = listOf(pwsh, cmd),
                    defaultShell = "pwsh",
                    canManageShells = true,
                ),
            ),
        )
        assertFalse(controller.state.value.ready)
        assertTrue(controller.state.value.lines.isEmpty())
        assertFalse(
            shouldPromoteDesktopToHeadlessOnTerminalState(
                shellMode = false,
                agentMode = false,
                filesMode = false,
                state = controller.state.value,
            ),
        )

        // An actual active PTY `ready` frame still allows legacy headless promotion when not in shell/agent/files mode.
        controller.handleRawMessage(
            encode(TerminalMessage(type = Wire.TERMINAL_MSG_READY, shell = "/bin/bash", cols = 80, rows = 24)),
        )
        assertTrue(
            shouldPromoteDesktopToHeadlessOnTerminalState(
                shellMode = false,
                agentMode = false,
                filesMode = false,
                state = controller.state.value,
            ),
        )
        assertFalse(
            shouldPromoteDesktopToHeadlessOnTerminalState(
                shellMode = true,
                agentMode = false,
                filesMode = false,
                state = controller.state.value,
            ),
        )
        assertFalse(
            shouldPromoteDesktopToHeadlessOnTerminalState(
                shellMode = false,
                agentMode = true,
                filesMode = false,
                state = controller.state.value,
            ),
        )
        assertFalse(
            shouldPromoteDesktopToHeadlessOnTerminalState(
                shellMode = false,
                agentMode = false,
                filesMode = true,
                state = controller.state.value,
            ),
        )

        // Non-empty terminal output lines without ready=true still promote desktop sessions,
        // while keeping dedicated shell/agent/files modes isolated.
        val outputOnlyState = TerminalSessionState(ready = false, lines = listOf("user@host:~$ "))
        assertTrue(
            shouldPromoteDesktopToHeadlessOnTerminalState(
                shellMode = false,
                agentMode = false,
                filesMode = false,
                state = outputOnlyState,
            ),
        )
        assertFalse(
            shouldPromoteDesktopToHeadlessOnTerminalState(
                shellMode = false,
                agentMode = true,
                filesMode = false,
                state = outputOnlyState,
            ),
        )
        assertFalse(
            shouldPromoteDesktopToHeadlessOnTerminalState(
                shellMode = false,
                agentMode = false,
                filesMode = true,
                state = outputOnlyState,
            ),
        )
    }
}
