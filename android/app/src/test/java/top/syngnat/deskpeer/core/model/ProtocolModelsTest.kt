package top.syngnat.deskpeer.core.model

import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ProtocolModelsTest {
    @Test fun envelopeRoundTripsSessionRequest() {
        val payload = SessionRequestPayload(
            mode = Wire.MODE_ATTENDED,
            capabilities = listOf("screen", "input"),
            videoCodecs = listOf("vp9", "vp8", "av1"),
            videoCodec = "auto",
        )
        val envelope = protocolEnvelope(
            type = Wire.TYPE_SESSION_REQUEST,
            sessionId = "session-1",
            deviceId = "device-1",
            targetDeviceId = "target-1",
            payload = payloadOf(payload),
        )
        val encoded = Wire.json.encodeToString(Envelope.serializer(), envelope)
        assertTrue(encoded.contains("\"v\":1"))
        assertTrue(encoded.contains("\"id\":\""))
        assertTrue(encoded.contains("\"ts\":"))
        val decoded = Wire.json.decodeFromString<Envelope>(encoded)
        val request = Wire.json.decodeFromString<SessionRequestPayload>(decoded.payload.toString())
        assertEquals(Wire.TYPE_SESSION_REQUEST, decoded.type)
        assertEquals(Wire.MODE_ATTENDED, request.mode)
        assertEquals(listOf("screen", "input"), request.capabilities)
        assertEquals(listOf("vp9", "vp8", "av1"), request.videoCodecs)
        assertEquals("auto", request.videoCodec)
    }

    @Test fun sessionAcceptAndVideoStatusDecodeCodecFields() {
        val accept = Wire.json.decodeFromString<SessionAcceptPayload>(
            """{"accepted":true,"video_codecs":["vp9","vp8"],"video_codec":"vp9"}""",
        )
        assertEquals(listOf("vp9", "vp8"), accept.videoCodecs)
        assertEquals("vp9", accept.videoCodec)

        val status = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"video.status","transport":"vp8-rtp","codec":"vp8","codecs":["vp9","vp8"],"video":{"fps":60,"width":1920,"height":1080,"codec":"vp8"}}""",
        )
        assertEquals("vp8-rtp", status.transport)
        assertEquals("vp8", status.codec)
        assertEquals(listOf("vp9", "vp8"), status.codecs)
        assertEquals("vp8", status.video?.codec)

        val settingsJson = Wire.json.encodeToString(
            ControlMessage.serializer(),
            ControlMessage(
                type = "video.settings",
                video = VideoSettings(
                    fps = 60,
                    width = 1920,
                    height = 1080,
                    codec = "vp9",
                    maxBitrateKbps = 24_000,
                    hideRemoteCursor = true,
                    forceHideRemoteCursor = true,
                ),
            ),
        )
        assertTrue(settingsJson.contains("\"max_bitrate_kbps\":24000"))
        assertTrue(settingsJson.contains("\"hide_remote_cursor\":true"))
        assertTrue(settingsJson.contains("\"force_hide_remote_cursor\":true"))
        val decodedSettings = Wire.json.decodeFromString<ControlMessage>(settingsJson)
        assertEquals(24_000, decodedSettings.video?.maxBitrateKbps)
        assertEquals(true, decodedSettings.video?.hideRemoteCursor)
        assertEquals(true, decodedSettings.video?.forceHideRemoteCursor)
    }

    @Test fun inputEventOmitsUnusedFields() {
        val encoded = Wire.json.encodeToString(InputEvent.serializer(), InputEvent(type = "text", text = "你好"))
        assertTrue(encoded.contains("\"text\""))
        assertFalse(encoded.contains("\"x\""))
        assertFalse(encoded.contains("null"))
    }

    @Test fun remoteCodeDisplayGroupsDigits() {
        assertEquals("123-456-789", top.syngnat.deskpeer.core.net.ApiClient.displayRemoteCode("123 456 789"))
    }

    @Test fun deviceAndGuestJoinDecodeOmittedAndPresentFields() {
        val deviceOmitted = Wire.json.decodeFromString<Device>(
            """{"id":"dev-1","name":"Workstation","platform":"windows"}""",
        )
        assertEquals("", deviceOmitted.deviceCode)

        val devicePresent = Wire.json.decodeFromString<Device>(
            """{"id":"dev-1","name":"Workstation","platform":"windows","device_code":"987654321"}""",
        )
        assertEquals("987654321", devicePresent.deviceCode)

        val joinOmitted = Wire.json.decodeFromString<GuestJoinResponse>(
            """{"device_id":"guest-1","token":"tok-1","expires_at":1795847247,"target":{"id":"dev-1","name":"Workstation"}}""",
        )
        assertFalse(joinOmitted.allowUnattended)
        assertEquals("", joinOmitted.target.deviceCode)

        val joinPresent = Wire.json.decodeFromString<GuestJoinResponse>(
            """{"device_id":"guest-2","token":"tok-2","expires_at":1795847247,"allow_unattended":true,"target":{"id":"dev-2","name":"Mini","device_code":"112233445"}}""",
        )
        assertTrue(joinPresent.allowUnattended)
        assertEquals("112233445", joinPresent.target.deviceCode)
    }

    @Test fun controlMessageRoundTripsSystemActionsAndLegacyPermissions() {
        val actionJson = Wire.json.encodeToString(
            ControlMessage.serializer(),
            ControlMessage(type = "system.action", action = "show_all_windows"),
        )
        assertTrue(actionJson.contains("\"action\":\"show_all_windows\""))
        assertFalse(actionJson.contains("null"))
        val decodedAction = Wire.json.decodeFromString<ControlMessage>(actionJson)
        assertEquals("system.action", decodedAction.type)
        assertEquals("show_all_windows", decodedAction.action)

        val permsWithActions = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"permissions","permissions":{"screen":true,"mouse":true,"keyboard":true},"system_actions":["show_all_windows","show_desktop"]}""",
        )
        assertEquals(listOf("show_all_windows", "show_desktop"), permsWithActions.systemActions)

        val legacyPerms = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"permissions","permissions":{"screen":true,"mouse":true,"keyboard":true}}""",
        )
        assertEquals(null, legacyPerms.systemActions)

        val lockStateJson = Wire.json.encodeToString(
            ControlMessage.serializer(),
            ControlMessage(type = Wire.CONTROL_SCREEN_LOCK_STATE, locked = true),
        )
        val decodedLockState = Wire.json.decodeFromString<ControlMessage>(lockStateJson)
        assertEquals(Wire.CONTROL_SCREEN_LOCK_STATE, decodedLockState.type)
        assertEquals(true, decodedLockState.locked)
        val decodedUnlockState = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"screen.lock_state","locked":false}""",
        )
        assertEquals(false, decodedUnlockState.locked)
    }

    @Test fun iceCredentialsAndSessionRequestDecodeTurnNodesAndTurnHost() {
        val legacyIce = Wire.json.decodeFromString<IceCredentials>(
            """{"urls":["turn:43.139.148.5:3478?transport=udp"],"username":"u","credential":"c","expires_at":123}""",
        )
        assertTrue(legacyIce.turnNodes.isEmpty())

        val multiIce = Wire.json.decodeFromString<IceCredentials>(
            """{"urls":["turn:43.139.148.5:3478?transport=udp"],"username":"u","credential":"c","expires_at":123,"turn_nodes":[{"host":"43.139.148.5","label":"广州 1","urls":["turn:43.139.148.5:3478?transport=udp"],"max_kbps":3200},{"host":"129.204.155.85","label":"广州 MH","urls":["turn:129.204.155.85:3478?transport=udp"]}]}""",
        )
        assertEquals(2, multiIce.turnNodes.size)
        assertEquals("广州 1", multiIce.turnNodes[0].displayName())
        assertEquals(3200, multiIce.turnNodes[0].maxKbps)
        assertEquals("广州 MH", multiIce.turnNodes[1].displayName())
        assertEquals(0, multiIce.turnNodes[1].maxKbps)

        val reqWithTurnHost = Wire.json.encodeToString(
            SessionRequestPayload.serializer(),
            SessionRequestPayload(
                mode = Wire.MODE_TRUSTED,
                capabilities = listOf("screen"),
                transport = "turn",
                turnHost = "43.139.148.5",
            ),
        )
        assertTrue(reqWithTurnHost.contains("\"turn_host\":\"43.139.148.5\""))
        val decodedReq = Wire.json.decodeFromString<SessionRequestPayload>(reqWithTurnHost)
        assertEquals("43.139.148.5", decodedReq.turnHost)

        val reqWithoutTurnHost = Wire.json.encodeToString(
            SessionRequestPayload.serializer(),
            SessionRequestPayload(
                mode = Wire.MODE_TRUSTED,
                capabilities = listOf("screen"),
                transport = "p2p",
            ),
        )
        assertFalse(reqWithoutTurnHost.contains("turn_host"))
    }

    @Test fun turnNodeInfoDecodesPerNodeCredentialsAndCustomWhenPresentOrOmitted() {
        val omitted = Wire.json.decodeFromString<TurnNodeInfo>(
            """{"host":"43.139.148.5","label":"Official GZ","urls":["turn:43.139.148.5:3478?transport=udp"]}""",
        )
        assertEquals("43.139.148.5", omitted.host)
        assertEquals("", omitted.username)
        assertEquals("", omitted.credential)
        assertFalse(omitted.custom)

        val present = Wire.json.decodeFromString<TurnNodeInfo>(
            """{"host":"203.0.113.50","label":"My HK 200M","urls":["turn:203.0.113.50:3478?transport=udp","turn:203.0.113.50:3478?transport=tcp"],"max_kbps":200000,"username":"1795847247:u1:abc","credential":"hmac-cred","custom":true}""",
        )
        assertEquals("203.0.113.50", present.host)
        assertEquals("My HK 200M", present.displayName())
        assertEquals(200000, present.maxKbps)
        assertEquals("1795847247:u1:abc", present.username)
        assertEquals("hmac-cred", present.credential)
        assertTrue(present.custom)
    }

    @Test fun customIceModelsDecodeOmittedAndPresentFieldsAndEncodeRequest() {
        val omittedResp = Wire.json.decodeFromString<CustomIceResponse>("""{"mode":"off"}""")
        assertEquals(CustomIceConstants.MODE_OFF, omittedResp.mode)
        assertTrue(omittedResp.stunUrls.isEmpty())
        assertTrue(omittedResp.turnNodes.isEmpty())
        assertEquals("", omittedResp.updatedAt)

        val fullResp = Wire.json.decodeFromString<CustomIceResponse>(
            """{"mode":"merge","stun_urls":["stun:203.0.113.50:3478"],"turn_nodes":[{"host":"203.0.113.50","label":"HK 200M","urls":["turn:203.0.113.50:3478?transport=udp"],"max_kbps":200000,"auth_type":"secret","has_secret":true},{"host":"198.51.100.10","urls":["turns:198.51.100.10:5349?transport=tcp"],"auth_type":"static","username":"alice","has_password":true}],"updated_at":"2026-12-05T08:00:00Z"}""",
        )
        assertEquals(CustomIceConstants.MODE_MERGE, fullResp.mode)
        assertEquals(listOf("stun:203.0.113.50:3478"), fullResp.stunUrls)
        assertEquals(2, fullResp.turnNodes.size)
        assertEquals("HK 200M", fullResp.turnNodes[0].displayName())
        assertEquals(200000, fullResp.turnNodes[0].maxKbps)
        assertEquals(CustomIceConstants.AUTH_SECRET, fullResp.turnNodes[0].authType)
        assertTrue(fullResp.turnNodes[0].hasSecret)
        assertFalse(fullResp.turnNodes[0].hasPassword)
        assertEquals("198.51.100.10", fullResp.turnNodes[1].displayName())
        assertEquals(CustomIceConstants.AUTH_STATIC, fullResp.turnNodes[1].authType)
        assertEquals("alice", fullResp.turnNodes[1].username)
        assertTrue(fullResp.turnNodes[1].hasPassword)
        assertEquals("2026-12-05T08:00:00Z", fullResp.updatedAt)

        val req = CustomIceRequest(
            mode = CustomIceConstants.MODE_CUSTOM_ONLY,
            stunUrls = listOf("stun:203.0.113.50:3478"),
            turnNodes = listOf(
                CustomTurnNodeInput(
                    host = "203.0.113.50:3478",
                    label = "HK 200M",
                    maxKbps = 200000,
                    authType = CustomIceConstants.AUTH_SECRET,
                    authSecret = "super-secret-value",
                ),
                CustomTurnNodeInput(
                    urls = listOf("turns:198.51.100.10:5349?transport=tcp"),
                    authType = CustomIceConstants.AUTH_STATIC,
                    username = "alice",
                    password = "pw-value",
                ),
            ),
        )
        val encoded = Wire.json.encodeToString(CustomIceRequest.serializer(), req)
        assertTrue(encoded.contains("\"mode\":\"custom_only\""))
        assertTrue(encoded.contains("\"stun_urls\":[\"stun:203.0.113.50:3478\"]"))
        assertTrue(encoded.contains("\"max_kbps\":200000"))
        assertTrue(encoded.contains("\"auth_type\":\"secret\""))
        assertTrue(encoded.contains("\"auth_secret\":\"super-secret-value\""))
        assertTrue(encoded.contains("\"auth_type\":\"static\""))
        val roundTripped = Wire.json.decodeFromString<CustomIceRequest>(encoded)
        assertEquals(req, roundTripped)
    }

    @Test fun androidPreferencesUpdateOmitsHostAutoLockOnDisconnect() {
        val prefs = AccountPreferences(
            themePreset = "n4",
            colorMode = "dark",
            autoLockOnDisconnect = false,
        )
        val encoded = Wire.json.encodeToString(
            UpdatePreferencesRequest.serializer(),
            prefs.toUpdateRequest(),
        )
        assertFalse(
            "Android preferences update must omit auto_lock_on_disconnect so mobile theme edits never disable Windows host auto-lock",
            encoded.contains("auto_lock_on_disconnect"),
        )
    }

    @Test fun agentCliModelsRoundTripAndHandleGoOmitEmptyFields() {
        assertEquals(SessionKind.DESKTOP, SessionKind.normalize(null))
        assertEquals(SessionKind.DESKTOP, SessionKind.normalize("desktop"))
        assertEquals(SessionKind.AGENT, SessionKind.normalize("AGENT"))

        val agentPerms = Permissions.agentOnly()
        assertFalse(agentPerms.screen)
        assertFalse(agentPerms.mouse)
        assertFalse(agentPerms.keyboard)
        assertFalse(agentPerms.terminal)
        assertTrue(agentPerms.agentCli)

        val omittedPerms = Wire.json.decodeFromString<Permissions>("""{"screen":true,"mouse":true,"keyboard":true}""")
        assertFalse(omittedPerms.agentCli)

        val agentAccept = Wire.json.decodeFromString<SessionAcceptPayload>(
            """{"accepted":true,"headless":true,"session_kind":"agent"}""",
        )
        assertTrue(agentAccept.accepted)
        assertTrue(agentAccept.headless)
        assertEquals(SessionKind.AGENT, agentAccept.sessionKind)

        val agentReqJson = Wire.json.encodeToString(
            SessionRequestPayload.serializer(),
            SessionRequestPayload(
                mode = Wire.MODE_TRUSTED,
                sessionKind = SessionKind.AGENT,
                capabilities = listOf(Wire.CAPABILITY_AGENT_CLI),
                requestedPermissions = Permissions.agentOnly(),
            ),
        )
        assertTrue(agentReqJson.contains("\"session_kind\":\"agent\""))
        assertTrue(agentReqJson.contains("\"agent_cli\":true"))

        // Decode minimal Go omitempty catalog & stream event payloads
        val catalogWire = """{"type":"catalog","catalog":{"agents":[{"id":"agy","name":"Antigravity","available":true,"supports_stream":true,"supports_pty":true,"modes":["accept-edits","plan"],"default_mode":"accept-edits"}],"allowed_roots":["/work"],"default_agent_id":"agy","default_cwd":"/work","recent_sessions":[{"agent_id":"agy","cwd":"/work","conversation_id":"c-1","updated_at":1796520000}]}}"""
        val decodedCatalog = Wire.json.decodeFromString<AgentMessage>(catalogWire)
        assertEquals(Wire.AGENT_MSG_CATALOG, decodedCatalog.type)
        val cat = decodedCatalog.catalog!!
        assertEquals(1, cat.agents.size)
        assertEquals("", cat.agents[0].version)
        assertEquals(listOf("accept-edits", "plan"), cat.agents[0].modes)
        assertEquals("accept-edits", cat.agents[0].defaultMode)
        assertEquals(1, cat.recentSessions.size)
        assertEquals("", cat.recentSessions[0].title)

        val eventOmittedToolSuccess = Wire.json.decodeFromString<AgentMessage>(
            """{"type":"event","run_id":"r1","event":{"kind":"tool_start","tool_id":"t1","tool_name":"bash"}}""",
        )
        assertEquals(null, eventOmittedToolSuccess.event?.toolSuccess)
        assertEquals(0L, eventOmittedToolSuccess.event?.durationMs)

        val eventFailedTool = Wire.json.decodeFromString<AgentMessage>(
            """{"type":"event","run_id":"r1","event":{"kind":"tool_end","tool_id":"t1","tool_success":false,"exit_code":2,"error":"boom"}}""",
        )
        assertEquals(false, eventFailedTool.event?.toolSuccess)
        assertEquals(2, eventFailedTool.event?.exitCode)

        // Verify PTY base64 round-trip and 42 KiB chunk limit
        val raw = "hello agent\r\n".toByteArray(Charsets.UTF_8)
        val encodedPty = AgentMessage.encodePtyData(raw)
        assertEquals("hello agent\r\n", String(AgentMessage.decodePtyData(encodedPty), Charsets.UTF_8))

        val oversized = ByteArray(Wire.AGENT_MAX_PTY_CHUNK + 1) { 0x41 }
        val oversizedEncoded = AgentMessage.encodePtyData(oversized)
        var threw = false
        try {
            AgentMessage.decodePtyData(oversizedEncoded)
        } catch (_: IllegalArgumentException) {
            threw = true
        }
        assertTrue("expected decodePtyData to reject >42 KiB chunk", threw)
    }

    @Test fun agentCliAdditiveWireFieldsDecodeOmittedAndPresentValues() {
        assertEquals("add_root", Wire.AGENT_MSG_ADD_ROOT)

        // Omitted additive fields default safely for older hosts
        val legacyCatalog = Wire.json.decodeFromString<AgentMessage>(
            """{"type":"catalog","catalog":{"agents":[{"id":"claude","name":"Claude","available":true}],"allowed_roots":["/work"],"recent_sessions":[{"agent_id":"claude","cwd":"/work","conversation_id":"c1"}]}}""",
        ).catalog!!
        assertFalse(legacyCatalog.agents[0].disabled)
        assertEquals("", legacyCatalog.agents[0].statusReason)
        assertTrue(legacyCatalog.agents[0].isSelectable)
        assertTrue(legacyCatalog.discoveredWorkspaces.isEmpty())
        assertFalse(legacyCatalog.canManageRoots)
        assertEquals("", legacyCatalog.recentSessions[0].source)
        assertFalse(legacyCatalog.recentSessions[0].archived)

        // Present additive fields decode cleanly
        val richCatalog = Wire.json.decodeFromString<AgentMessage>(
            """{"type":"catalog","catalog":{"agents":[{"id":"codex","name":"Codex","available":true,"disabled":true,"status_reason":"Disabled in host settings"},{"id":"broken","name":"Broken","available":false,"status_reason":"Binary check failed"}],"allowed_roots":["/work"],"discovered_workspaces":[{"path":"/work/app","agent_ids":["claude","codex"],"allowed":true,"session_count":4,"last_used_at":1796520000},{"path":"/other/repo","agent_ids":["claude"],"allowed":false,"session_count":2,"last_used_at":1796510000}],"can_manage_roots":true,"recent_sessions":[{"agent_id":"codex","cwd":"/work/app","conversation_id":"c2","source":"native","archived":true}]}}""",
        ).catalog!!
        assertTrue(richCatalog.agents[0].disabled)
        assertEquals("Disabled in host settings", richCatalog.agents[0].statusReason)
        assertFalse(richCatalog.agents[0].isSelectable)
        assertFalse(richCatalog.agents[1].isSelectable)
        assertEquals("Binary check failed", richCatalog.agents[1].statusReason)
        assertTrue(richCatalog.canManageRoots)
        assertEquals(2, richCatalog.discoveredWorkspaces.size)
        assertEquals("/work/app", richCatalog.discoveredWorkspaces[0].path)
        assertEquals(listOf("claude", "codex"), richCatalog.discoveredWorkspaces[0].agentIds)
        assertTrue(richCatalog.discoveredWorkspaces[0].allowed)
        assertEquals(4, richCatalog.discoveredWorkspaces[0].sessionCount)
        assertEquals(1796520000L, richCatalog.discoveredWorkspaces[0].lastUsedAt)
        assertFalse(richCatalog.discoveredWorkspaces[1].allowed)
        assertEquals("native", richCatalog.recentSessions[0].source)
        assertTrue(richCatalog.recentSessions[0].archived)

        // Refresh flag omitted when null, serialized when true
        val plainCatalogReq = Wire.json.encodeToString(
            AgentMessage.serializer(),
            AgentMessage(type = Wire.AGENT_MSG_CATALOG, requestId = "r1"),
        )
        assertFalse(plainCatalogReq.contains("\"refresh\""))

        val refreshCatalogReq = Wire.json.encodeToString(
            AgentMessage.serializer(),
            AgentMessage(type = Wire.AGENT_MSG_CATALOG, requestId = "r2", refresh = true),
        )
        assertTrue(refreshCatalogReq.contains("\"refresh\":true"))

        val addRootReq = Wire.json.encodeToString(
            AgentMessage.serializer(),
            AgentMessage(type = Wire.AGENT_MSG_ADD_ROOT, requestId = "r3", cwd = "/other/repo"),
        )
        assertTrue(addRootReq.contains("\"type\":\"add_root\""))
        assertTrue(addRootReq.contains("\"cwd\":\"/other/repo\""))
    }

    @Test fun remoteShellModelsAndTerminalMessageExtensionsRoundTrip() {
        assertEquals("shell", SessionKind.SHELL)
        assertEquals(SessionKind.SHELL, SessionKind.normalize("shell"))
        assertEquals(SessionKind.SHELL, SessionKind.normalize(" SHELL "))
        assertEquals(SessionKind.AGENT, SessionKind.normalize("agent"))
        assertEquals(SessionKind.DESKTOP, SessionKind.normalize("unknown"))
        assertEquals(SessionKind.DESKTOP, SessionKind.normalize(null))

        val shellPerms = Permissions.shellOnly()
        assertFalse(shellPerms.screen)
        assertFalse(shellPerms.mouse)
        assertFalse(shellPerms.keyboard)
        assertTrue(shellPerms.clipboard)
        assertFalse(shellPerms.clipboardFiles)
        assertFalse(shellPerms.files)
        assertFalse(shellPerms.audioSystem)
        assertFalse(shellPerms.audioMic)
        assertTrue(shellPerms.terminal)
        assertFalse(shellPerms.agentCli)

        val shellAccept = Wire.json.decodeFromString<SessionAcceptPayload>(
            """{"accepted":true,"headless":true,"session_kind":"shell"}""",
        )
        assertTrue(shellAccept.isShellSession)
        val desktopAccept = Wire.json.decodeFromString<SessionAcceptPayload>(
            """{"accepted":true,"session_kind":"desktop"}""",
        )
        assertFalse(desktopAccept.isShellSession)

        // Extended TerminalMessage with shells, default_shell, can_manage_shells, request_id, shell_id, error_code
        val shellsWire = """{"type":"shells","request_id":"req-1","default_shell":"pwsh","can_manage_shells":true,"shells":[{"id":"pwsh","name":"PowerShell 7","path":"C:\\Program Files\\PowerShell\\7\\pwsh.exe","is_default":true},{"id":"cmd","name":"Command Prompt","path":"C:\\Windows\\System32\\cmd.exe"}]}"""
        val decodedShells = Wire.json.decodeFromString<TerminalMessage>(shellsWire)
        assertEquals(Wire.TERMINAL_MSG_SHELLS, decodedShells.type)
        assertEquals("req-1", decodedShells.requestId)
        assertEquals("pwsh", decodedShells.defaultShell)
        assertEquals(true, decodedShells.canManageShells)
        assertEquals(2, decodedShells.shells?.size)
        assertTrue(decodedShells.shells!![0].isDefault)
        assertFalse(decodedShells.shells!![1].isDefault)
        assertEquals("PowerShell 7", decodedShells.shells!![0].name)

        // Omitted optional fields stay null / default safely
        val legacyReady = Wire.json.decodeFromString<TerminalMessage>("""{"type":"ready","shell":"/bin/zsh","cols":80,"rows":24}""")
        assertEquals(null, legacyReady.requestId)
        assertEquals(null, legacyReady.shellId)
        assertEquals(null, legacyReady.shells)
        assertEquals(null, legacyReady.canManageShells)
        assertEquals(null, legacyReady.errorCode)

        val setDefaultJson = Wire.json.encodeToString(
            TerminalMessage.serializer(),
            TerminalMessage(type = Wire.TERMINAL_MSG_SET_DEFAULT, requestId = "req-2", shellId = "cmd"),
        )
        assertTrue(setDefaultJson.contains("\"type\":\"set_default\""))
        assertTrue(setDefaultJson.contains("\"request_id\":\"req-2\""))
        assertTrue(setDefaultJson.contains("\"shell_id\":\"cmd\""))
        assertFalse(setDefaultJson.contains("null"))

        val errDecoded = Wire.json.decodeFromString<TerminalMessage>(
            """{"type":"error","request_id":"req-2","error_code":"forbidden","error":"Only owner can set default shell"}""",
        )
        assertEquals("forbidden", errDecoded.errorCode)
        assertEquals("req-2", errDecoded.requestId)
    }

    @Test fun fileTransferSessionKindFsMessagesAndBinaryFramingRoundTrip() {
        assertEquals("files", SessionKind.FILES)
        assertEquals(SessionKind.FILES, SessionKind.normalize("files"))
        assertEquals(SessionKind.FILES, SessionKind.normalize(" FILES "))
        assertEquals("fs", Wire.CHANNEL_FS)
        assertEquals("files.mode", Wire.CONTROL_FILES_MODE)
        assertEquals("files", Wire.CAPABILITY_FILES)

        val filesPerms = Permissions.filesOnly()
        assertFalse(filesPerms.screen)
        assertFalse(filesPerms.mouse)
        assertFalse(filesPerms.keyboard)
        assertFalse(filesPerms.clipboard)
        assertFalse(filesPerms.clipboardFiles)
        assertTrue(filesPerms.files)
        assertFalse(filesPerms.audioSystem)
        assertFalse(filesPerms.audioMic)
        assertFalse(filesPerms.terminal)
        assertFalse(filesPerms.agentCli)

        val filesAccept = Wire.json.decodeFromString<SessionAcceptPayload>(
            """{"accepted":true,"headless":true,"session_kind":"files"}""",
        )
        assertTrue(filesAccept.isFilesSession)
        assertFalse(filesAccept.isShellSession)

        val desktopAccept = Wire.json.decodeFromString<SessionAcceptPayload>(
            """{"accepted":true,"session_kind":"desktop"}""",
        )
        assertFalse(desktopAccept.isFilesSession)

        val progressCtrl = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"file.progress","file_id":"0123456789abcdef0123456789abcdef","file_name":"demo.txt","file_path":"/tmp/demo.txt","file_done":true,"sent":12,"total":12}""",
        )
        assertEquals(Wire.CONTROL_FILE_PROGRESS, progressCtrl.type)
        assertEquals(true, progressCtrl.fileDone)
        assertEquals("/tmp/demo.txt", progressCtrl.filePath)
        assertEquals(12L, progressCtrl.sent)

        // Go omitempty hello payload decoding
        val helloWire = """{"type":"hello","ok":true,"platform":"windows","device_name":"OfficePC","separator":"\\","home_dir":"C:\\Users\\Alice","download_dir":"C:\\Users\\Alice\\Downloads\\DeskPeer","roots":[{"id":"all_disks","label":"All Disks","path":"","kind":"all"},{"id":"drive:C:","label":"C:","path":"C:\\","kind":"drive","total_bytes":500000000000,"free_bytes":120000000000}]}"""
        val hello = FsMessage.decode(helloWire.toByteArray(Charsets.UTF_8))
        assertTrue(hello.isOk)
        assertEquals("windows", hello.platform)
        assertEquals("OfficePC", hello.deviceName)
        assertEquals("\\", hello.separator)
        assertEquals(2, hello.roots?.size)
        assertEquals(500000000000L, hello.roots!![1].totalBytes)

        // Outgoing request omits unset null fields
        val listReq = String(FsMessage(type = FileTransferWire.FS_MSG_LIST, requestId = "r1", path = "C:\\Users").encode(), Charsets.UTF_8)
        assertTrue(listReq.contains("\"type\":\"list\""))
        assertTrue(listReq.contains("\"request_id\":\"r1\""))
        assertFalse(listReq.contains("\"ok\""))
        assertFalse(listReq.contains("null"))

        // Binary framing round-trip (manifest, chunk, complete, cancel)
        val fid = "0123456789abcdef0123456789abcdef"
        val sha = "a".repeat(64)
        val manifest = FileManifest(
            id = fid,
            name = "report.pdf",
            size = 5L,
            sha256 = sha,
            destDir = "/remote/inbox",
            relPath = "sub/report.pdf",
            transferId = "tr-1",
        )
        val manifestFrame = FileTransferCodec.encodeManifest(manifest)
        assertEquals(FileTransferWire.FRAME_MANIFEST, manifestFrame[0])
        val decManifest = FileTransferCodec.decode(manifestFrame) as DecodedFileFrame.Manifest
        assertEquals(manifest, decManifest.manifest)

        val payload = byteArrayOf(1, 2, 3, 4, 5)
        val chunkFrame = FileTransferCodec.encodeChunk(fid, 1024L, payload)
        assertEquals(FileTransferWire.FRAME_CHUNK, chunkFrame[0])
        assertEquals(FileTransferWire.CHUNK_HEADER_SIZE + 5, chunkFrame.size)
        val decChunk = FileTransferCodec.decode(chunkFrame) as DecodedFileFrame.Chunk
        assertEquals(fid, decChunk.id)
        assertEquals(1024L, decChunk.offset)
        assertEquals(payload.toList(), decChunk.payload.toList())

        val completeFrame = FileTransferCodec.encodeComplete(FileComplete(fid))
        assertEquals(FileTransferWire.FRAME_COMPLETE, completeFrame[0])
        assertEquals(fid, (FileTransferCodec.decode(completeFrame) as DecodedFileFrame.Complete).complete.id)

        val cancelFrame = FileTransferCodec.encodeCancel(FileCancel(fid, "user canceled"))
        assertEquals(FileTransferWire.FRAME_CANCEL, cancelFrame[0])
        val decCancel = FileTransferCodec.decode(cancelFrame) as DecodedFileFrame.Cancel
        assertEquals(fid, decCancel.cancel.id)
        assertEquals("user canceled", decCancel.cancel.reason)
    }

    @Test fun sessionRequestPayloadRoundTripsControllerIdentityAndOmitsWhenNull() {
        val withMeta = SessionRequestPayload(
            mode = Wire.MODE_ATTENDED,
            sessionKind = SessionKind.AGENT,
            capabilities = listOf(Wire.CAPABILITY_AGENT_CLI),
            controllerName = "Pixel 9 Pro",
            controllerOs = "android",
        )
        val encoded = Wire.json.encodeToString(SessionRequestPayload.serializer(), withMeta)
        assertTrue(encoded.contains("\"controller_name\":\"Pixel 9 Pro\""))
        assertTrue(encoded.contains("\"controller_os\":\"android\""))
        val decoded = Wire.json.decodeFromString<SessionRequestPayload>(encoded)
        assertEquals("Pixel 9 Pro", decoded.controllerName)
        assertEquals("android", decoded.controllerOs)

        val withoutMeta = Wire.json.encodeToString(
            SessionRequestPayload.serializer(),
            SessionRequestPayload(mode = Wire.MODE_TRUSTED, capabilities = listOf("screen")),
        )
        assertFalse(withoutMeta.contains("controller_name"))
        assertFalse(withoutMeta.contains("controller_os"))

        val built = top.syngnat.deskpeer.core.session.buildSessionRequestPayload(
            guest = true,
            pin = null,
            target = Device(id = "t1", name = "Mac", platform = "darwin"),
            sessionId = "s1",
            localDeviceId = "c1",
            capabilities = listOf("screen"),
            videoCodecs = listOf("vp9"),
            videoCodec = "auto",
            transport = "p2p",
            sessionKind = SessionKind.AGENT,
            controllerName = "Pixel 9 Pro",
            controllerOs = "android",
        )
        assertEquals("Pixel 9 Pro", built.controllerName)
        assertEquals("android", built.controllerOs)
    }

    @Test fun wolRelayRoleAndWakeResponseDecodeOmitEmptyFields() {
        val router = Device(id = "r1", name = "iStoreOS", platform = "linux", role = "wol_relay", online = true)
        assertTrue(router.isWoLRelay)
        assertFalse(router.isRemoteControllable)

        val full = Wire.json.decodeFromString<WakeDeviceResponse>(
            """{"target_device_id":"pc1","mac_address":"AA:BB:CC:DD:EE:FF","relays_tried":1,"relays_succeeded":1,"results":[{"relay_device_id":"r1","relay_device_name":"iStoreOS","ok":true,"method":"l2+udp"}]}""",
        )
        assertEquals("pc1", full.targetDeviceId)
        assertEquals("AA:BB:CC:DD:EE:FF", full.macAddress)
        assertEquals(1, full.relaysSucceeded)
        assertEquals("iStoreOS", full.results.single().relayDeviceName)
        assertTrue(full.results.single().ok)

        val omitted = Wire.json.decodeFromString<WakeDeviceResponse>(
            """{"target_device_id":"pc1","mac_address":"AA:BB:CC:DD:EE:FF"}""",
        )
        assertEquals(0, omitted.relaysTried)
        assertTrue(omitted.results.isEmpty())

        val devWithCands = Wire.json.decodeFromString<Device>(
            """{"id":"pc1","name":"MacMini","platform":"darwin","mac_address":"70:85:C2:AA:BB:CC","mac_candidates":[{"mac":"70:85:C2:AA:BB:CC","interface":"en0","ipv4":"192.168.1.10","wired":true,"primary":true},{"mac":"AC:DE:48:11:22:33","interface":"en1"}]}""",
        )
        assertEquals(2, devWithCands.macCandidates.size)
        assertEquals("en0", devWithCands.macCandidates[0].iface)
        assertTrue(devWithCands.macCandidates[0].wired)
        val devWithoutCands = Wire.json.decodeFromString<Device>(
            """{"id":"pc2","name":"LegacyPC","platform":"windows"}""",
        )
        assertTrue(devWithoutCands.macCandidates.isEmpty())
    }

    @Test fun mobileControllersRemainVisibleWhenOnlineOrOffline() {
        val selfPhone = Device(id = "self-1", name = "This Phone", platform = "android", role = "controller", online = true)
        val deskCtrl = Device(id = "desk-ctrl", name = "Mac (controller)", platform = "darwin", role = "controller", online = true)
        val androidOld = Device(id = "and-old", name = "OPPO PME110 (controller)", platform = "android", role = "controller", online = false, lastSeenAt = "2026-11-30T17:11:00Z")
        val androidNew = Device(id = "and-new", name = "OPPO PME110 (controller)", platform = "android", role = "controller", online = false, lastSeenAt = "2026-12-07T15:18:00Z")
        val iosOffline = Device(id = "ios-off", name = "iPhone 16", platform = "ios", role = "controller", online = false)
        val winOffline = Device(id = "win-off", name = "Desktop", platform = "windows", role = "target", online = false)

        assertFalse(selfPhone.isVisibleInDeviceList("self-1"))
        assertFalse(deskCtrl.isVisibleInDeviceList("self-1"))
        assertTrue(androidNew.isVisibleInDeviceList("self-1"))
        assertTrue(iosOffline.isVisibleInDeviceList("self-1"))
        assertTrue(winOffline.isVisibleInDeviceList("self-1"))

        val deduped = Device.filterVisibleDevices(
            listOf(selfPhone, deskCtrl, androidOld, androidNew, iosOffline, winOffline),
            "self-1",
        )
        assertEquals(listOf("and-new", "ios-off", "win-off"), deduped.map { it.id })
        assertEquals("OPPO PME110", deduped.first { it.id == "and-new" }.name)
    }

    @Test fun videoCapsAndHevcH264DecodeWithOmitEmptyTolerance() {
        val legacyReq = Wire.json.decodeFromString<SessionRequestPayload>(
            """{"mode":"trusted","capabilities":["screen"],"video_codecs":["vp9","vp8"]}""",
        )
        assertEquals(null, legacyReq.videoCaps)

        val richAccept = Wire.json.decodeFromString<SessionAcceptPayload>(
            """{"accepted":true,"video_codecs":["hevc","av1","h264","vp9"],"video_caps":{"hevc_444":true,"h264_high":true,"hardware_encoders":["hevc","h264"]}}""",
        )
        assertEquals(listOf("hevc", "av1", "h264", "vp9"), richAccept.videoCodecs)
        assertEquals(true, richAccept.videoCaps?.hevc444)
        assertEquals(true, richAccept.videoCaps?.h264High)
        assertEquals(listOf("hevc", "h264"), richAccept.videoCaps?.hardwareEncoders)

        val partialCaps = Wire.json.decodeFromString<VideoCodecCapabilities>("""{"hevc_444":true}""")
        assertTrue(partialCaps.hevc444)
        assertFalse(partialCaps.h264High)
        assertTrue(partialCaps.hardwareEncoders.isEmpty())

        val statusWithCaps = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"video.status","transport":"hevc-rtp","codec":"hevc","video_caps":{"hevc_444":true}}""",
        )
        assertEquals("hevc-rtp", statusWithCaps.transport)
        assertEquals("hevc", statusWithCaps.codec)
        assertEquals(true, statusWithCaps.videoCaps?.hevc444)
    }

    @Test fun agentCockpitModelsDecodeOmitEmptyAndFullPayloads() {
        // Minimal omitted payloads (Go omitempty safety per L-002)
        val minCatalog = Wire.json.decodeFromString<AgentCatalog>("""{}""")
        assertEquals("", minCatalog.defaultApprovalPolicy)
        assertFalse(minCatalog.supportsSnapshot)
        assertFalse(minCatalog.supportsTasks)
        assertTrue(minCatalog.activeTasks.isEmpty())

        val minDiff = Wire.json.decodeFromString<AgentGitDiff>("""{}""")
        assertFalse(minDiff.isGitRepo)
        assertTrue(minDiff.files.isEmpty())

        val minFileDiff = Wire.json.decodeFromString<AgentGitFileDiff>("""{"path":"a.kt","status":"M"}""")
        assertEquals("a.kt", minFileDiff.path)
        assertEquals("M", minFileDiff.status)
        assertTrue(minFileDiff.hunks.isEmpty())

        val minPreview = Wire.json.decodeFromString<AgentFilePreview>("""{"path":"a.kt"}""")
        assertEquals("a.kt", minPreview.path)
        assertEquals(0, minPreview.startLine)

        val minApproval = Wire.json.decodeFromString<AgentApprovalRequest>("""{"id":"ap-1","action":"bash","title":"Run rm"}""")
        assertEquals("ap-1", minApproval.id)
        assertEquals("", minApproval.risk)

        val minTask = Wire.json.decodeFromString<AgentTaskSummary>("""{"task_id":"t-1","agent_id":"claude","cwd":"/repo","status":"running"}""")
        assertEquals("t-1", minTask.taskId)
        assertEquals(0L, minTask.lastSeq)
        assertEquals(null, minTask.pendingApproval)

        val minReview = Wire.json.decodeFromString<AgentReviewResult>("""{"reviewer_agent_id":"codex"}""")
        assertEquals("codex", minReview.reviewerAgentId)
        assertTrue(minReview.findings.isEmpty())

        // Full round-trip
        val fullMsg = AgentMessage(
            type = Wire.AGENT_MSG_TASK_SUBSCRIBED,
            taskId = "t-1",
            lastSeq = 12L,
            truncated = false,
            task = AgentTaskSummary(
                taskId = "t-1",
                runId = "r-1",
                agentId = "claude",
                agentName = "Claude Code",
                cwd = "/repo",
                status = Wire.AGENT_TASK_STATUS_AWAITING_APPROVAL,
                approvalPolicy = Wire.AGENT_APPROVAL_POLICY_STRICT,
                changedFiles = 3,
                checkpointId = "cp-9",
                lastSeq = 12L,
                pendingApproval = AgentApprovalRequest(
                    id = "ap-9",
                    action = "git_push",
                    title = "Push to origin",
                    risk = Wire.AGENT_RISK_HIGH,
                ),
            ),
        )
        val encoded = Wire.json.encodeToString(AgentMessage.serializer(), fullMsg)
        val decoded = Wire.json.decodeFromString<AgentMessage>(encoded)
        assertEquals(Wire.AGENT_MSG_TASK_SUBSCRIBED, decoded.type)
        assertEquals(12L, decoded.lastSeq)
        assertEquals("cp-9", decoded.task?.checkpointId)
        assertEquals("ap-9", decoded.task?.pendingApproval?.id)

        // Artifact base64 chunk encode/decode
        val sample = "hello-artifact".toByteArray(Charsets.UTF_8)
        val b64 = AgentMessage.encodeArtifactData(sample)
        assertEquals("hello-artifact", String(AgentMessage.decodeArtifactData(b64), Charsets.UTF_8))

        // Escalation initial_cwd in SessionRequestPayload / TerminalMessage
        val reqJson = Wire.json.encodeToString(
            SessionRequestPayload.serializer(),
            SessionRequestPayload(
                mode = Wire.MODE_TRUSTED,
                sessionKind = SessionKind.SHELL,
                capabilities = listOf(Wire.CAPABILITY_SHELL),
                initialCwd = "/repo/sub",
            ),
        )
        assertTrue(reqJson.contains("\"initial_cwd\":\"/repo/sub\""))
        val termJson = Wire.json.encodeToString(
            TerminalMessage.serializer(),
            TerminalMessage(type = Wire.TERMINAL_MSG_OPEN, cwd = "/repo/sub"),
        )
        assertTrue(termJson.contains("\"cwd\":\"/repo/sub\""))
    }

    @Test fun clipboardFilesControlMessagesDecodeOmitEmpty() {
        val offer = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"clipboard.files.offer","clipboard_offer_id":"off-1","file_count":2,"total":2048,"clipboard_files":[{"name":"report.pdf","size":1024},{"name":"docs","is_dir":true}]}""",
        )
        assertEquals(Wire.CONTROL_CLIPBOARD_FILES_OFFER, offer.type)
        assertEquals("off-1", offer.clipboardOfferId)
        assertEquals(2, offer.fileCount)
        assertEquals(2048L, offer.total)
        assertEquals(2, offer.clipboardFiles?.size)
        assertEquals("report.pdf", offer.clipboardFiles?.get(0)?.name)
        assertFalse(offer.clipboardFiles?.get(0)?.isDir ?: true)
        assertTrue(offer.clipboardFiles?.get(1)?.isDir ?: false)
        assertEquals(0L, offer.clipboardFiles?.get(1)?.size)

        val ready = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"clipboard.files.ready","clipboard_batch_id":"batch-1","enabled":true}""",
        )
        assertEquals(Wire.CONTROL_CLIPBOARD_FILES_READY, ready.type)
        assertEquals("batch-1", ready.clipboardBatchId)
        assertEquals(true, ready.enabled)

        val applied = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"clipboard.applied","clipboard_hash":"abcd1234","enabled":true}""",
        )
        assertEquals(Wire.CONTROL_CLIPBOARD_APPLIED, applied.type)
        assertEquals("abcd1234", applied.clipboardHash)
        assertEquals(true, applied.enabled)
        assertEquals(null, ready.clipboardHash)
    }

    @Test fun hostVideoStatsControlMessageDecodesFullAndOmitEmpty() {
        val full = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"video.stats","host_video_stats":{"encoder":"nvenc-d3d11","capture":"dxgi-d3d11-zerocopy","serialized":true,"target_fps":60,"encode_fps":60.0,"capture_fps":12.5,"repeat_fps":47.5,"empty_packets":1,"pipe_dropped":4,"encode_mean_ms":1.4,"encode_p95_ms":2.3,"capture_mean_ms":2.1,"bitrate_kbps":66355}}""",
        )
        assertEquals(Wire.CONTROL_VIDEO_STATS, full.type)
        assertEquals("nvenc-d3d11", full.hostVideoStats?.encoder)
        assertEquals("dxgi-d3d11-zerocopy", full.hostVideoStats?.capture)
        assertEquals(true, full.hostVideoStats?.serialized)
        assertEquals(60, full.hostVideoStats?.targetFps)
        assertEquals(60.0, full.hostVideoStats?.encodeFps)
        assertEquals(1L, full.hostVideoStats?.emptyPackets)
        assertEquals(4L, full.hostVideoStats?.pipeDropped)
        assertEquals(66355, full.hostVideoStats?.bitrateKbps)

        val sparse = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"video.stats","host_video_stats":{"encoder":"libsvtav1","encode_fps":58.2}}""",
        )
        assertEquals("libsvtav1", sparse.hostVideoStats?.encoder)
        assertEquals("", sparse.hostVideoStats?.capture)
        assertEquals(false, sparse.hostVideoStats?.serialized)
        assertEquals(0L, sparse.hostVideoStats?.emptyPackets)
        assertEquals(0L, sparse.hostVideoStats?.pipeDropped)
        assertEquals(58.2, sparse.hostVideoStats?.encodeFps)
    }

    @Test fun portForwardProtocolModelsDecodeWithOmitEmptySafety() {
        assertEquals(SessionKind.PORT_FORWARD, SessionKind.normalize(" PORT_FORWARD "))
        assertEquals("port-forward", Wire.CHANNEL_PORT_FORWARD)
        assertEquals("port_forward.mode", Wire.CONTROL_PORT_FORWARD_MODE)

        val omitted = Wire.json.decodeFromString<Permissions>("""{"screen":true,"mouse":true}""")
        assertFalse(omitted.portForward)

        val explicit = Wire.json.decodeFromString<Permissions>("""{"port_forward":true}""")
        assertTrue(explicit.portForward)

        val pfOnly = Permissions.portForwardOnly()
        assertTrue(pfOnly.portForward)
        assertFalse(pfOnly.screen)
        assertFalse(pfOnly.files)
    }
}
