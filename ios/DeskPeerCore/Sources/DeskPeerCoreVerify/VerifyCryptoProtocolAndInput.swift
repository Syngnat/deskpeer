import CryptoKit
import Darwin
import DeskPeerCore
import Foundation

extension DeskPeerCoreVerify {
    static func verifyCryptoAndProtocol() throws {
        // 1. X25519 + HKDF + AES-GCM round trip
        let targetId = SecureMessageCrypto.generateIdentity()
        let bundle = try SecureMessageCrypto.publicBundle(for: targetId)
        expect(SecureMessageCrypto.hasEd25519PublicKey(publicBundle: bundle), "hasEd25519PublicKey")

        let ctx = SecureMessageCrypto.sessionContext(sessionId: "sess-1", controllerId: "ctrl-1", targetId: "tgt-1")
        let secret = Data("482910".utf8)
        let sealed = try SecureMessageCrypto.encrypt(publicBundle: bundle, plaintext: secret, context: ctx)
        let opened = try SecureMessageCrypto.decrypt(identity: targetId, encoded: sealed, context: ctx)
        expect(opened == secret, "AES-GCM decrypt matches plaintext")

        var wrongCtxFailed = false
        do {
            _ = try SecureMessageCrypto.decrypt(identity: targetId, encoded: sealed, context: "wrong")
        } catch {
            wrongCtxFailed = true
        }
        expect(wrongCtxFailed, "wrong AAD context rejected")

        // 2. Ed25519 SDP fingerprint sign & verify (including standard RFC 4566 CRLF SDPs)
        let sdp = "v=0\r\no=- 123 2 IN IP4 127.0.0.1\r\nm=video 9 UDP/TLS/RTP/SAVPF 96 98 45\r\na=rtpmap:45 video/AV1X/90000\r\na=fingerprint:sha-256 AA:BB:CC:DD:11:22:33:44\r\n"
        let pinnedCrlfOffer = VideoCodecNegotiation.pinVideoOfferSdp(sdp: sdp, codecs: [.av1])
        let sig = try SecureMessageCrypto.signSdpFingerprint(
            identity: targetId,
            sessionId: "s-1",
            fromDeviceId: "dev-a",
            toDeviceId: "dev-b",
            role: "offer",
            sdp: pinnedCrlfOffer
        )
        expect(
            SecureMessageCrypto.verifySdpFingerprint(
                publicBundle: bundle,
                sessionId: "s-1",
                fromDeviceId: "dev-a",
                toDeviceId: "dev-b",
                role: "offer",
                sdp: pinnedCrlfOffer,
                signature: sig
            ),
            "valid CRLF SDP signature verifies"
        )
        expect(
            !SecureMessageCrypto.verifySdpFingerprint(
                publicBundle: bundle,
                sessionId: "s-1",
                fromDeviceId: "dev-a",
                toDeviceId: "dev-b",
                role: "answer",
                sdp: pinnedCrlfOffer,
                signature: sig
            ),
            "mismatched role fails verification"
        )
        expect(VideoCodec.fromRtpName("video/AV1X") == .av1, "fromRtpName handles MIME prefix and AV1X")
        expect(CryptoError.missingSdpFingerprint.errorDescription?.isEmpty == false, "CryptoError provides localized error description")

        // 2b. SessionBackgroundPolicy transitions & auto-reconnect eligibility
        var bgPolicy = SessionBackgroundPolicy()
        expect(bgPolicy.onTransportEvent(.failed) == .handleNormally, "pre-connect failures are not deferred")
        bgPolicy.markConnected()
        bgPolicy.onEnterBackground()
        expect(bgPolicy.onTransportEvent(.disconnected) == .deferUntilForeground, "background disconnected defers until foreground")
        expect(bgPolicy.onTransportEvent(.closed) == .deferUntilForeground, "background closed defers until foreground")
        expect(bgPolicy.onEnterForeground(isPeerConnected: false) == .reconnectSession, "foreground triggers reconnect after background drop")
        var activePolicy = SessionBackgroundPolicy()
        activePolicy.markConnected()
        activePolicy.onEnterBackground()
        expect(activePolicy.onEnterForeground(isPeerConnected: true) == .resumeInPlace, "foreground resumes in place while peer still connected")
        expect(SessionBackgroundPolicy.shouldAutoReconnect(isGuest: false, hasPin: false), "trusted account auto-reconnects")
        expect(SessionBackgroundPolicy.shouldAutoReconnect(isGuest: true, hasPin: true), "unattended PIN guest auto-reconnects")
        expect(!SessionBackgroundPolicy.shouldAutoReconnect(isGuest: true, hasPin: false), "manual approval guest skips silent reconnect")

        // 3. Protocol models + Device fingerprint
        let dev = Device(id: "dev-1", name: "Office-PC", platform: "windows", publicKey: "{\"ed25519\":\"abc\"}")
        expect(dev.fingerprintShort() != "UNVERIFIED", "device fingerprint non-empty")
        expect(dev.fingerprintShort().split(separator: "·").count == 4, "device fingerprint formatted as 4 blocks")
        let env = try Envelope.make(
            type: Wire.typeSessionRequest,
            sessionId: "s-99",
            deviceId: "ctrl-1",
            targetDeviceId: "dev-1",
            payloadObject: SessionRequestPayload(mode: Wire.modeTrusted, capabilities: ["screen", "input"], videoCodecs: ["vp9", "vp8"], transport: "p2p")
        )
        let decoded = try env.decodePayload(SessionRequestPayload.self)
        expect(decoded?.mode == Wire.modeTrusted && decoded?.videoCodecs == ["vp9", "vp8"], "envelope payload round-trip")

        // 3b. Defensive Go-omitempty decoding checks
        let iceData = Data(#"{"candidate":"candidate:1 1 udp 2122 203.0.113.10 50000 typ srflx","sdp_mid":"0"}"#.utf8)
        let decodedIce = try Wire.decoder.decode(IcePayload.self, from: iceData)
        expect(decodedIce.sdpMLineIndex == 0 && decodedIce.sdpMid == "0", "IcePayload defaults omitted sdp_mline_index to 0")

        let permsData = Data(#"{"accepted":true,"permissions":{"screen":true,"mouse":true}}"#.utf8)
        let acceptEnvData = Data(#"{"type":"session.accept","payload":{"accepted":true,"video_codecs":["av1","vp9"]}}"#.utf8)
        let decodedAcceptEnv = try Wire.decoder.decode(Envelope.self, from: acceptEnvData)
        let decodedAccept = try decodedAcceptEnv.decodePayload(SessionAcceptPayload.self)
        expect(
            decodedAccept?.accepted == true && decodedAccept?.videoCodecs == ["av1", "vp9"] && decodedAccept?.natType == nil && decodedAccept?.natPortStep == nil,
            "SessionAcceptPayload decodes without optional fields"
        )
        let acceptWithNatData = Data(#"{"type":"session.accept","payload":{"accepted":true,"video_codecs":["av1"],"nat_type":"symmetric-sequential","nat_port_step":2}}"#.utf8)
        let decodedAcceptWithNat = try Wire.decoder.decode(Envelope.self, from: acceptWithNatData).decodePayload(SessionAcceptPayload.self)
        expect(
            decodedAcceptWithNat?.accepted == true && decodedAcceptWithNat?.natType == "symmetric-sequential" && decodedAcceptWithNat?.natPortStep == 2,
            "SessionAcceptPayload decodes nat_type and nat_port_step"
        )
        _ = permsData

        let partialPerms = try Wire.decoder.decode(Permissions.self, from: Data(#"{"screen":true,"mouse":true}"#.utf8))
        expect(partialPerms.screen && partialPerms.mouse && !partialPerms.keyboard && !partialPerms.clipboard && !partialPerms.files && !partialPerms.audioSystem, "Permissions defaults omitted Go omitempty bools to false")

        let stunOnlyIce = try Wire.decoder.decode(IceCredentials.self, from: Data(#"{"urls":["stun:stun.example:3478"]}"#.utf8))
        expect(stunOnlyIce.urls == ["stun:stun.example:3478"] && stunOnlyIce.username.isEmpty && stunOnlyIce.credential.isEmpty && stunOnlyIce.expiresAt == 0, "IceCredentials handles omitted credentials")

        let ctrlMsg = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"monitors","monitors":[{"name":"Display 1","width":1920,"height":1080,"primary":true}]}"#.utf8))
        expect(ctrlMsg.monitors?.count == 1 && ctrlMsg.monitors?.first?.id == 0 && ctrlMsg.monitors?.first?.name == "Display 1", "MonitorInfo defaults omitted id 0")

        let relayStatusMsg = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"video.status","relay":true,"codec":"vp9"}"#.utf8))
        expect(relayStatusMsg.relay == true && relayStatusMsg.codec == "vp9", "ControlMessage decodes relay field")

        let reqWithMeta = SessionRequestPayload(
            mode: Wire.modeTrusted,
            capabilities: ["screen", "input"],
            controllerName: "iPhone 16",
            controllerOS: "iOS",
            controllerEmail: "user@example.com"
        )
        let reqData = try Wire.encoder.encode(reqWithMeta)
        let decodedReqMeta = try Wire.decoder.decode(SessionRequestPayload.self, from: reqData)
        expect(decodedReqMeta.controllerName == "iPhone 16" && decodedReqMeta.controllerOS == "iOS" && decodedReqMeta.controllerEmail == "user@example.com", "SessionRequestPayload round-trips controller metadata")

        let iosCtrlDevice = Device(id: "ios-1", name: "iPhone", platform: "ios", role: "controller", online: true)
        let androidOldCtrl = Device(id: "and-old", name: "OPPO PME110 (controller)", platform: "android", role: "controller", lastSeenAt: "2026-11-30T17:11:00Z", online: false)
        let androidOfflineCtrl = Device(id: "and-off", name: "OPPO PME110 (controller)", platform: "android", role: "controller", lastSeenAt: "2026-12-07T15:18:00Z", online: false)
        let desktopCtrl = Device(id: "desk-ctrl", name: "Mac (controller)", platform: "darwin", role: "controller", online: true)
        let winTargetDevice = Device(id: "win-1", name: "Workstation", platform: "windows", role: "target", online: true, deviceCode: "482910374")
        let wolRelayDevice = Device(id: "router-1", name: "iStoreOS", platform: "linux", role: "wol_relay", online: true)
        expect(iosCtrlDevice.isMobilePlatform && !iosCtrlDevice.isRemoteControllable, "iOS controller is mobile & not controllable")
        expect(androidOfflineCtrl.isVisibleInDeviceList(selfControllerId: "self-1"), "offline Android controller stays visible in device list")
        expect(!iosCtrlDevice.isVisibleInDeviceList(selfControllerId: "ios-1"), "self controller device is excluded from device list")
        expect(!desktopCtrl.isVisibleInDeviceList(selfControllerId: "self-1"), "desktop controller device stays hidden")
        let dedupedMobile: [Device] = Device.filterVisibleDevices([iosCtrlDevice, androidOldCtrl, androidOfflineCtrl, desktopCtrl, winTargetDevice], selfControllerId: "ios-1")
        let dedupedMobileIDs: [String] = dedupedMobile.map { (d: Device) -> String in d.id }
        let dedupedFirstName: String = dedupedMobile.first?.name ?? ""
        expect(dedupedMobileIDs == ["and-off", "win-1"] && dedupedFirstName == "OPPO PME110", "duplicate mobile controllers collapse to freshest record with clean name")
        expect(!winTargetDevice.isMobilePlatform && winTargetDevice.isRemoteControllable && winTargetDevice.deviceCode == "482910374", "Windows target is controllable with deviceCode")
        expect(wolRelayDevice.isWoLRelay && !wolRelayDevice.isRemoteControllable, "wol_relay device is identified and not remote controllable")

        let decodedWakeFull = try Wire.decoder.decode(
            WakeDeviceResponse.self,
            from: Data(#"{"target_device_id":"win-1","mac_address":"AA:BB:CC:DD:EE:FF","relays_tried":1,"relays_succeeded":1,"results":[{"relay_device_id":"router-1","relay_device_name":"iStoreOS","relay_role":"wol_relay","ok":true,"method":"l2+udp"}],"offline_gateways":["LabRouter"],"target_mac_wired":false,"wired_mac_available":"70:85:C2:AA:BB:CC"}"#.utf8)
        )
        let decodedWakeMinimal = try Wire.decoder.decode(
            WakeDeviceResponse.self,
            from: Data(#"{"target_device_id":"win-1","mac_address":"AA:BB:CC:DD:EE:FF"}"#.utf8)
        )
        expect(
            decodedWakeFull.relaysSucceeded == 1 &&
            decodedWakeFull.results.first?.relayDeviceName == "iStoreOS" &&
            decodedWakeFull.results.first?.relayRole == "wol_relay" &&
            decodedWakeFull.results.first?.ok == true &&
            decodedWakeFull.offlineGateways == ["LabRouter"] &&
            decodedWakeFull.targetMacWired == false &&
            decodedWakeFull.wiredMacAvailable == "70:85:C2:AA:BB:CC",
            "WakeDeviceResponse decodes relay role, offline gateways, and MAC wiring diagnostics"
        )
        expect(
            decodedWakeMinimal.relaysTried == 0 &&
            decodedWakeMinimal.results.isEmpty &&
            decodedWakeMinimal.offlineGateways.isEmpty &&
            decodedWakeMinimal.targetMacWired == nil,
            "WakeDeviceResponse tolerates Go omitempty zero fields"
        )
        let wifiPC = Device(
            id: "win-wifi",
            name: "WiFi-PC",
            platform: "windows",
            macAddress: "AC:DE:48:11:22:33",
            macCandidates: [
                DeviceMACCandidate(mac: "AC:DE:48:11:22:33", interfaceName: "WLAN", wired: false, primary: true),
                DeviceMACCandidate(mac: "70:85:C2:AA:BB:CC", interfaceName: "Ethernet", wired: true, primary: false),
            ]
        )
        expect(wifiPC.isSelectedMacWireless, "Device.isSelectedMacWireless flags wireless selected MAC")
        let evalGwFailed = WakeOutcomePolicy.evaluate(
            response: WakeDeviceResponse(
                targetDeviceId: "win-wifi",
                macAddress: "AC:DE:48:11:22:33",
                relaysTried: 2,
                relaysSucceeded: 1,
                results: [
                    WakeRelayResult(relayDeviceId: "gw-1", relayDeviceName: "iStoreOS", relayRole: "wol_relay", ok: false, error: "timeout"),
                    WakeRelayResult(relayDeviceId: "p-1", relayDeviceName: "Peer", relayRole: "target", ok: true, method: "udp"),
                ],
                offlineGateways: ["LabRouter"]
            ),
            device: wifiPC
        )
        expect(
            evalGwFailed.isError &&
            evalGwFailed.failedDetail.contains("iStoreOS: timeout") &&
            evalGwFailed.wirelessMacWarning,
            "WakeOutcomePolicy flags dedicated gateway failure and wireless MAC warning"
        )
        let evalOfflineOnly = WakeOutcomePolicy.evaluate(
            response: WakeDeviceResponse(
                targetDeviceId: "win-wifi",
                macAddress: "AC:DE:48:11:22:33",
                relaysTried: 0,
                relaysSucceeded: 0,
                offlineGateways: ["iStoreOS"]
            ),
            device: wifiPC
        )
        expect(
            evalOfflineOnly.isError && evalOfflineOnly.noRelaysTried && evalOfflineOnly.offlineGateways == ["iStoreOS"],
            "WakeOutcomePolicy marks offline dedicated gateways as error when relaysTried==0"
        )

        let decodedDeviceWithCode = try Wire.decoder.decode(
            Device.self,
            from: Data(#"{"id":"dev-9","name":"Studio-Mac","platform":"darwin","device_code":"482910374","mac_candidates":[{"mac":"70:85:C2:AA:BB:CC","interface":"en0","ipv4":"192.168.1.10","wired":true,"primary":true}]}"#.utf8)
        )
        let decodedDeviceWithoutCode = try Wire.decoder.decode(
            Device.self,
            from: Data(#"{"id":"dev-ctrl","name":"iPhone","platform":"ios"}"#.utf8)
        )
        expect(decodedDeviceWithCode.deviceCode == "482910374" && decodedDeviceWithoutCode.deviceCode.isEmpty, "Device decodes device_code when present and defaults empty when omitted")
        expect(decodedDeviceWithCode.macCandidates.count == 1 && decodedDeviceWithCode.macCandidates[0].interfaceName == "en0" && decodedDeviceWithCode.macCandidates[0].wired && decodedDeviceWithoutCode.macCandidates.isEmpty, "Device decodes mac_candidates when present and defaults empty when omitted")

        let decodedGuestJoinTrue = try Wire.decoder.decode(
            GuestJoinResponse.self,
            from: Data(#"{"device_id":"guest-1","token":"tok-1","expires_at":1700000000,"target":{"id":"dev-9","name":"Studio-Mac","device_code":"482910374"},"allow_unattended":true}"#.utf8)
        )
        let decodedGuestJoinOmitted = try Wire.decoder.decode(
            GuestJoinResponse.self,
            from: Data(#"{"device_id":"guest-2","token":"tok-2","target":{"id":"dev-2","name":"Temp-PC"}}"#.utf8)
        )
        let constructedGuestJoin = GuestJoinResponse(deviceId: "guest-3", token: "tok-3", target: winTargetDevice)
        expect(decodedGuestJoinTrue.allowUnattended && decodedGuestJoinTrue.target.deviceCode == "482910374", "GuestJoinResponse decodes allow_unattended=true")
        expect(!decodedGuestJoinOmitted.allowUnattended && decodedGuestJoinOmitted.expiresAt == 0 && decodedGuestJoinOmitted.target.deviceCode.isEmpty && !constructedGuestJoin.allowUnattended, "GuestJoinResponse defaults omitted allow_unattended=false for Go omitempty")

    }

    static func verifyInputViewportAndUrls() throws {
        // 4. Remote code formatting, Touch math, Codec negotiation & ICE filtering
        expect(RemoteCodeFormatter.normalize("482-910-374abc") == "482910374", "normalize guest code")
        expect(RemoteCodeFormatter.format("482910374") == "482-910-374", "format guest code")
        expect(RemoteCodeFormatter.formatSpaced("482910374") == "482 910 374", "spaced guest code")

        let wheel = TouchGestureMath.naturalWheelSteps(accumX: 5, accumY: -90, stepPx: 40, deltaPerStep: 60)
        expect(wheel.deltaY == -120 && wheel.deltaX == 0, "natural wheel step")

        let allOrder = VideoCodecNegotiation.negotiationOrder(local: [.vp8, .vp9, .av1], remote: [.vp8, .vp9, .av1])
        expect(allOrder == [.av1, .vp9, .vp8] && VideoCodecNegotiation.automaticCodec(negotiated: allOrder) == .av1, "AV1-first codec negotiation")
        expect(VideoCodecNegotiation.nextFallback(active: .av1, negotiated: allOrder) == .vp9, "AV1 -> VP9 fallback")
        expect(VideoCodecNegotiation.nextFallback(active: .vp9, negotiated: allOrder) == .vp8, "VP9 -> VP8 fallback")
        expect(VideoCodecNegotiation.nextFallback(active: .vp8, negotiated: allOrder) == nil, "VP8 fallback terminates")
        expect(
            VideoCodecNegotiation.firstFrameWatchdogSeconds(for: .av1) == 17.0 &&
            VideoCodecNegotiation.firstFrameWatchdogSeconds(for: .vp9) == 12.0 &&
            VideoCodecNegotiation.firstFrameWatchdogSeconds(for: .vp8) == 12.0,
            "firstFrameWatchdogSeconds stays above agent first-frame timeouts"
        )
        expect(
            VideoCodecNegotiation.supportedFpsOptions == [30, 60, 90, 120] &&
            VideoCodecNegotiation.normalizeFps(30) == 30 &&
            VideoCodecNegotiation.normalizeFps(60) == 60 &&
            VideoCodecNegotiation.normalizeFps(90) == 90 &&
            VideoCodecNegotiation.normalizeFps(120) == 120 &&
            VideoCodecNegotiation.normalizeFps(144) == 60 &&
            VideoCodecNegotiation.normalizeFps(0) == 60,
            "supportedFpsOptions and normalizeFps support 30/60/90/120"
        )
        expect(
            SessionMediaPolicy.normalizeBitrateCapMbps(0) == 0 &&
            SessionMediaPolicy.normalizeBitrateCapMbps(-1) == 0 &&
            SessionMediaPolicy.normalizeBitrateCapMbps(2) == 4 &&
            SessionMediaPolicy.normalizeBitrateCapMbps(4) == 4 &&
            SessionMediaPolicy.normalizeBitrateCapMbps(24) == 24 &&
            SessionMediaPolicy.normalizeBitrateCapMbps(100) == 100 &&
            SessionMediaPolicy.normalizeBitrateCapMbps(500) == 100,
            "normalizeBitrateCapMbps allows 0 (auto) and clamps manual cap to 4..100"
        )
        expect(
            VideoCodecNegotiation.shouldIgnoreStalePendingCodecStatus(
                reported: .vp9, pending: .av1, previous: .vp9, statusCodecs: [.av1, .vp9, .vp8], elapsedSeconds: 0.3
            ) &&
            VideoCodecNegotiation.shouldIgnoreStalePendingCodecStatus(
                reported: .vp9, pending: .av1, previous: .vp9, statusCodecs: [], elapsedSeconds: 0.3
            ) &&
            !VideoCodecNegotiation.shouldIgnoreStalePendingCodecStatus(
                reported: .vp9, pending: .av1, previous: .vp9, statusCodecs: [.vp9, .vp8], elapsedSeconds: 0.3
            ) &&
            !VideoCodecNegotiation.shouldIgnoreStalePendingCodecStatus(
                reported: .vp9, pending: .av1, previous: .vp9, statusCodecs: [.av1, .vp9], elapsedSeconds: 1.6
            ) &&
            !VideoCodecNegotiation.shouldIgnoreStalePendingCodecStatus(
                reported: .vp8, pending: .av1, previous: .vp9, statusCodecs: [.av1, .vp9, .vp8], elapsedSeconds: 0.3
            ),
            "shouldIgnoreStalePendingCodecStatus allows fast host fallback when pending codec is removed"
        )

        let order = VideoCodecNegotiation.negotiationOrder(local: [.vp8, .vp9, .av1], remote: [.vp8, .vp9])
        expect(order == [.vp9, .vp8] && VideoCodecNegotiation.automaticCodec(negotiated: order) == .vp9, "VP9/VP8 fallback order")

        let sampleSdp = "v=0\r\nm=video 9 UDP/TLS/RTP/SAVPF 96 98 45 46\r\na=rtcp-fb:* transport-cc\r\na=rtpmap:96 VP8/90000\r\na=rtpmap:98 VP9/90000\r\na=rtpmap:45 AV1/90000\r\na=rtpmap:46 rtx/90000\r\na=fmtp:46 apt=45\r\n"
        expect(VideoCodecNegotiation.codecsPresentInOfferSdp(sampleSdp) == [.vp8, .vp9, .av1], "codecsPresentInOfferSdp parses active video codecs")
        let pinnedSdp = VideoCodecNegotiation.pinVideoOfferSdp(sdp: sampleSdp, codecs: [.av1])
        expect(pinnedSdp.contains("m=video 9 UDP/TLS/RTP/SAVPF 45 46\r\n") && pinnedSdp.contains("a=rtcp-fb:* transport-cc") && !pinnedSdp.contains("VP8/90000"), "SDP pinning keeps target codec, RTX, and wildcard rtcp-fb")

        // 7. RemoteViewport aspect-fit & zoomed mapping
        // Portrait screen (400x800) displaying 1920x1080 (16:9) -> fitted rect: 400x225 at top=(800-225)/2 = 287.5
        let fit = RemoteViewport.fitRect(viewWidth: 400, viewHeight: 800, remoteWidth: 1920, remoteHeight: 1080)
        expect(abs(fit.left - 0) < 0.01 && abs(fit.top - 287.5) < 0.01 && abs(fit.width - 400) < 0.01 && abs(fit.height - 225) < 0.01, "portrait letterbox fitRect")
        let topLeft = RemoteViewport.mapLocalToRemote(localX: 0, localY: 287.5, viewWidth: 400, viewHeight: 800, remoteWidth: 1920, remoteHeight: 1080)
        expect(topLeft != nil && abs(topLeft!.x) < 0.01 && abs(topLeft!.y) < 0.01, "portrait letterbox top-left maps to (0, 0)")
        expect(RemoteViewport.mapLocalToRemote(localX: 200, localY: 100, viewWidth: 400, viewHeight: 800, remoteWidth: 1920, remoteHeight: 1080) == nil, "letterbox bar outside tolerance returns nil")
        // Zoom 2x centered (pan=0,0) on 400x800: view center (200, 400) maps to (0.5, 0.5)
        let zoomedCenter = RemoteViewport.mapZoomedLocalToRemote(localX: 200, localY: 400, viewWidth: 400, viewHeight: 800, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 2.0, panX: 0, panY: 0)
        expect(zoomedCenter != nil && abs(zoomedCenter!.x - 0.5) < 0.01 && abs(zoomedCenter!.y - 0.5) < 0.01, "zoomed center maps to (0.5, 0.5)")
        // Landscape pillarbox (1000x400 displaying 400x400 square -> 400x400 centered at left=300)
        let pillar = RemoteViewport.fitRect(viewWidth: 1000, viewHeight: 400, remoteWidth: 400, remoteHeight: 400)
        expect(abs(pillar.left - 300) < 0.01 && abs(pillar.width - 400) < 0.01, "landscape pillarbox fitRect")
        expect(RemoteViewport.mapLocalToRemote(localX: 50, localY: 200, viewWidth: 1000, viewHeight: 400, remoteWidth: 400, remoteHeight: 400) == nil, "pillarbox bar returns nil")

        // 8. TextInputHelper & platform-specific modifiers/shortcuts
        expect(TextInputHelper.splitCommitEvents("hello") == [.text("hello")], "single line text")
        expect(TextInputHelper.splitCommitEvents("hello\n") == [.text("hello"), .enter], "trailing newline splits enter")
        expect(TextInputHelper.splitCommitEvents("a\r\nb\nc") == [.text("a"), .enter, .text("b"), .enter, .text("c")], "multiline CRLF+LF text splits chunks")
        expect(TextInputHelper.splitCommitEvents("\r\n") == [.enter], "lone CRLF emits enter")
        expect(InputMappings.modifiers(forPlatform: "darwin").first?.label == "Cmd" && InputMappings.modifiers(forPlatform: "darwin").first?.wire == "win", "macOS displays Cmd with win wire")
        expect(InputMappings.modifiers(forPlatform: "macos").first?.label == "Cmd" && InputMappings.shortcuts(forPlatform: "macos").contains(where: { $0.label == "Cmd+C" }), "macos alias also resolves Cmd shortcuts")
        expect(InputMappings.shortcuts(forPlatform: "darwin").contains(where: { $0.label == "Cmd+C" && $0.modifiers == ["win"] && $0.key == "c" }), "macOS shortcut Cmd+C")
        expect(InputMappings.modifiers(forPlatform: "windows").first?.label == "Ctrl", "Windows displays Ctrl first")
        expect(InputMappings.shortcuts(forPlatform: "linux").contains(where: { $0.label == "Ctrl+C" && $0.modifiers == ["ctrl"] && $0.key == "c" }), "Linux shortcut Ctrl+C")
        let macStrip = InputMappings.quickStrip(forPlatform: "darwin")
        expect(macStrip.contains(where: { $0.modifiers.isEmpty && $0.key == "enter" }), "macOS quick strip includes Enter")
        expect(macStrip.contains(where: { $0.modifiers == ["win"] && $0.key == "c" }) && macStrip.contains(where: { $0.modifiers == ["win"] && $0.key == "v" }), "macOS quick strip uses Cmd+C / Cmd+V")
        expect(macStrip.contains(where: { $0.modifiers == ["win"] && $0.key == "tab" }), "macOS quick strip uses Cmd+Tab")
        expect(!macStrip.contains(where: { $0.modifiers.contains("ctrl") || $0.key == "delete" }), "macOS quick strip has no Ctrl/CAD combos")
        expect(InputMappings.quickStrip(forPlatform: "macos").map(\.label) == macStrip.map(\.label), "macos alias resolves mac quick strip")
        let winStrip = InputMappings.quickStrip(forPlatform: "windows")
        expect(winStrip.contains(where: { $0.modifiers == ["ctrl"] && $0.key == "c" }) && winStrip.contains(where: { $0.modifiers == ["ctrl", "alt"] && $0.key == "delete" }), "Windows quick strip keeps Ctrl+C and Ctrl+Alt+Del")
        expect(InputMappings.quickStrip(forPlatform: "unknown").map(\.label) == winStrip.map(\.label), "unknown platform quick strip falls back to Windows")
        expect(!InputMappings.quickStrip(forPlatform: "linux").contains(where: { $0.key == "delete" }) && InputMappings.quickStrip(forPlatform: "linux").contains(where: { $0.label == "Super" && $0.key == "win" }), "Linux quick strip uses Super without CAD")
        expect(
            InputMappings.systemActionFallbackShortcut(forPlatform: "windows", action: InputMappings.systemActionShowAllWindows)?.modifiers == ["win"] &&
                InputMappings.systemActionFallbackShortcut(forPlatform: "windows", action: InputMappings.systemActionShowAllWindows)?.key == "tab",
            "Windows fallback show_all_windows is Win+Tab"
        )
        expect(
            InputMappings.systemActionFallbackShortcut(forPlatform: "windows", action: InputMappings.systemActionShowDesktop)?.modifiers == ["win"] &&
                InputMappings.systemActionFallbackShortcut(forPlatform: "windows", action: InputMappings.systemActionShowDesktop)?.key == "d",
            "Windows fallback show_desktop is Win+D"
        )
        expect(
            InputMappings.systemActionFallbackShortcut(forPlatform: "darwin", action: InputMappings.systemActionShowAllWindows)?.modifiers == ["ctrl"] &&
                InputMappings.systemActionFallbackShortcut(forPlatform: "darwin", action: InputMappings.systemActionShowAllWindows)?.key == "up",
            "macOS fallback show_all_windows is Ctrl+Up"
        )
        expect(
            InputMappings.systemActionFallbackShortcut(forPlatform: "macos", action: InputMappings.systemActionShowDesktop)?.key == "f11",
            "macOS fallback show_desktop is F11"
        )
        expect(
            InputMappings.systemActionFallbackShortcut(forPlatform: "linux", action: InputMappings.systemActionShowAllWindows)?.key == "win" &&
                InputMappings.systemActionFallbackShortcut(forPlatform: "linux", action: InputMappings.systemActionShowDesktop)?.modifiers == ["win"] &&
                InputMappings.systemActionFallbackShortcut(forPlatform: "linux", action: InputMappings.systemActionShowDesktop)?.key == "d",
            "Linux fallback system actions"
        )
        expect(
            InputMappings.systemActionFallbackShortcut(forPlatform: "darwin", action: InputMappings.systemActionRevealPasswordPrompt)?.key == "enter" &&
                InputMappings.systemActionFallbackShortcut(forPlatform: "windows", action: InputMappings.systemActionRevealPasswordPrompt)?.key == "enter",
            "reveal_password_prompt fallback is Enter across platforms"
        )
        expect(
            InputMappings.resolveSystemActionDispatch(
                supportedActions: [InputMappings.systemActionShowAllWindows, InputMappings.systemActionShowDesktop],
                controlReady: true,
                action: InputMappings.systemActionShowAllWindows
            ) == .controlChannel,
            "advertised system action dispatches on control channel"
        )
        expect(
            InputMappings.resolveSystemActionDispatch(
                supportedActions: [],
                controlReady: true,
                action: InputMappings.systemActionShowAllWindows
            ) == .keyboardFallback,
            "legacy agent falls back to keyboard shortcut"
        )
        expect(
            InputMappings.shouldAllowSystemAction(lastTriggeredAt: nil, now: 10.0) &&
                !InputMappings.shouldAllowSystemAction(lastTriggeredAt: 10.0, now: 10.2) &&
                InputMappings.shouldAllowSystemAction(lastTriggeredAt: 10.0, now: 10.35),
            "system action cooldown prevents double-tap animation stalls"
        )
        expect(
            ScrollHoldPolicy.tapDelta == 120 &&
                ScrollHoldPolicy.repeatDelta(direction: 0, tickIndex: 0) == 0 &&
                ScrollHoldPolicy.repeatDelta(direction: 1, tickIndex: 0) == 120 &&
                ScrollHoldPolicy.repeatDelta(direction: -1, tickIndex: 5) == -120 &&
                ScrollHoldPolicy.repeatDelta(direction: 1, tickIndex: 6) == 180 &&
                ScrollHoldPolicy.repeatDelta(direction: -1, tickIndex: 15) == -180 &&
                ScrollHoldPolicy.repeatDelta(direction: 1, tickIndex: 16) == 240 &&
                ScrollHoldPolicy.repeatDelta(direction: -1, tickIndex: 30) == -240,
            "ScrollHoldPolicy ramps signed wheel deltas cleanly"
        )
        let systemActionData = try Wire.encoder.encode(ControlMessage(type: "system.action", action: InputMappings.systemActionShowDesktop))
        let decodedSystemAction = try Wire.decoder.decode(ControlMessage.self, from: systemActionData)
        expect(decodedSystemAction.type == "system.action" && decodedSystemAction.action == InputMappings.systemActionShowDesktop, "ControlMessage roundtrips system.action")
        let permsWithActions = try Wire.decoder.decode(
            ControlMessage.self,
            from: Data(#"{"type":"permissions","permissions":{"screen":true,"mouse":true,"keyboard":true},"system_actions":["show_all_windows","show_desktop"]}"#.utf8)
        )
        expect(permsWithActions.systemActions == ["show_all_windows", "show_desktop"], "ControlMessage decodes system_actions")
        let legacyPermsMsg = try Wire.decoder.decode(
            ControlMessage.self,
            from: Data(#"{"type":"permissions","permissions":{"screen":true,"mouse":true,"keyboard":true}}"#.utf8)
        )
        expect(legacyPermsMsg.systemActions == nil, "ControlMessage decodes legacy permissions without system_actions")
        let lockStateData = try Wire.encoder.encode(ControlMessage(type: Wire.controlScreenLockState, locked: true))
        let decodedLockState = try Wire.decoder.decode(ControlMessage.self, from: lockStateData)
        expect(decodedLockState.type == Wire.controlScreenLockState && decodedLockState.locked == true, "ControlMessage roundtrips screen.lock_state")
        let decodedUnlockState = try Wire.decoder.decode(
            ControlMessage.self,
            from: Data(#"{"type":"screen.lock_state","locked":false}"#.utf8)
        )
        expect(decodedUnlockState.locked == false, "ControlMessage decodes screen.lock_state false")
        let hwCapsAccept = try Wire.decoder.decode(
            SessionAcceptPayload.self,
            from: Data(#"{"accepted":true,"video_codecs":["hevc","av1","h264"],"video_caps":{"hevc_444":true,"h264_high":true,"hardware_encoders":["hevc","h264"]}}"#.utf8)
        )
        expect(hwCapsAccept.videoCaps?.hardwareEncoders == ["hevc", "h264"], "VideoCodecCapabilities decodes hardware_encoders")
        let legacyCapsOnly = try Wire.decoder.decode(
            VideoCodecCapabilities.self,
            from: Data(#"{"hevc_444":true}"#.utf8)
        )
        expect(legacyCapsOnly.hardwareEncoders.isEmpty, "VideoCodecCapabilities tolerates omitted hardware_encoders")

        let urls = ["turn:turn.syngnat.top:3478?transport=udp", "turns:turn.syngnat.top:5349?transport=tcp"]
        expect(VideoCodecNegotiation.selectIceUrls(urls: urls, forceTurn: false) == ["stun:stun.syngnat.top:3478"], "STUN derivation")
        expect(VideoCodecNegotiation.selectIceUrls(urls: urls, forceTurn: true) == urls, "TURN URL selection")
        expect(!VideoCodecNegotiation.isIceCandidateAllowed("candidate:1 1 udp 2122 198.18.0.1 50000 typ host", forceTurn: false), "reject fake-ip")
        expect(VideoCodecNegotiation.isIceCandidateAllowed("candidate:1 1 udp 2122 203.0.113.10 50000 typ srflx", forceTurn: false), "allow srflx")

        // 5. URL validation
        expect((try ApiClient.validateAndNormalizeBaseURL("https://signal.syngnat.top:8443/")) == "https://signal.syngnat.top:8443", "HTTPS URL normalization")
        expect((try ApiClient.validateAndNormalizeBaseURL("https://43.139.148.5/")) == "https://43.139.148.5", "HTTPS IP URL normalization")
        expect((try ApiClient.validateAndNormalizeBaseURL("http://127.0.0.1:8080/")) == "http://127.0.0.1:8080", "local HTTP allowed")
        expect(ApiClient.isDefaultServerURL(""), "empty URL counts as default")
        expect(ApiClient.isDefaultServerURL("https://43.139.148.5/"), "default URL recognized")
        expect(ApiClient.editableServerURL("https://43.139.148.5/") == "", "default URL hidden from input")
        expect(ApiClient.editableServerURL("https://custom.example:8443/") == "https://custom.example:8443", "custom URL preserved")
        expect((try ApiClient.resolveBaseURL("")) == ApiClient.defaultServerURL, "empty URL resolves to default")
        for legacy in [
            "https://signal.syngnat.top:8443",
            "HTTPS://SIGNAL.SYNGNAT.TOP:8443/",
            "https://signal.syngnat.top",
            "https://signal-direct.syngnat.top:8443",
            "https://signal-direct.syngnat.top/",
        ] {
            expect(ApiClient.isLegacyDefaultServerURL(legacy), "legacy URL recognized: \(legacy)")
            expect(ApiClient.isDefaultServerURL(legacy), "legacy URL counts as default: \(legacy)")
            expect(ApiClient.editableServerURL(legacy) == "", "legacy URL hidden from input: \(legacy)")
            expect((try ApiClient.resolveBaseURL(legacy)) == ApiClient.defaultServerURL, "legacy URL resolves to default: \(legacy)")
        }
        expect(!ApiClient.isLegacyDefaultServerURL("https://custom.example:8443"), "custom URL not legacy")
        expect((try ApiClient.resolveBaseURL("https://custom.example:8443/")) == "https://custom.example:8443", "custom URL resolves unchanged")
        let migratedStore = InMemorySecureStore()
        migratedStore.setServerUrl("https://signal.syngnat.top:8443")
        _ = ApiClient(secureStore: migratedStore)
        expect(migratedStore.serverUrl(defaultURL: ApiClient.defaultServerURL) == ApiClient.defaultServerURL, "ApiClient init clears stored legacy URL")
        var insecureRejected = false
        do {
            _ = try ApiClient.validateAndNormalizeBaseURL("http://signal.syngnat.top:8443")
        } catch {
            insecureRejected = true
        }
        expect(insecureRejected, "non-local HTTP rejected")

        // 6. QR session ID extraction
        expect(ApiClient.extractQrSessionId("deskpeer://qr-approve?id=qr_1234567890") == "qr_1234567890", "extract qr-approve scheme")
        expect(ApiClient.extractQrSessionId("deskpeer://qr-auth?id=qr-session-42") == "qr-session-42", "extract qr-auth scheme")
        expect(ApiClient.extractQrSessionId("https://signal.syngnat.top:8443/qr?id=web.qr.99") == "web.qr.99", "extract https query param")
        expect(ApiClient.extractQrSessionId("raw_qr_id_01") == "raw_qr_id_01", "extract raw id")
        expect(ApiClient.extractQrSessionId("https://example.com/nope") == nil, "reject unrelated url")
        expect(ApiClient.extractQrSessionId("deskpeer://qr-approve?id=ab") == nil, "reject short id")

        // 9. FloatingDockMath & SecureStore extensions
        let snappedLeft = FloatingDockMath.snapToEdge(
            x: 80, y: 120, containerWidth: 800, containerHeight: 400, dockWidth: 50, dockHeight: 108,
            insetLeft: 20, insetTop: 10, insetRight: 20, insetBottom: 10, margin: 12
        )
        expect(!snappedLeft.onRightEdge && snappedLeft.yFraction > 0 && snappedLeft.yFraction < 1, "dock snaps left")
        let snappedRight = FloatingDockMath.snapToEdge(
            x: 700, y: 1000, containerWidth: 800, containerHeight: 400, dockWidth: 50, dockHeight: 108,
            insetLeft: 20, insetTop: 10, insetRight: 20, insetBottom: 10, margin: 12
        )
        expect(snappedRight.onRightEdge && abs(snappedRight.yFraction - 1.0) < 0.001, "dock snaps right & clamps bottom")
        let rightPos = FloatingDockMath.anchorToOffset(
            anchor: snappedRight, containerWidth: 800, containerHeight: 400, dockWidth: 50, dockHeight: 108,
            insetLeft: 20, insetTop: 10, insetRight: 20, insetBottom: 10, margin: 12
        )
        expect(abs(rightPos.x - 718.0) < 0.01 && abs(rightPos.y - 270.0) < 0.01, "dock anchorToOffset respects safe insets")
        expect(
            FloatingDockMath.shouldShowEdgeMouseHoldBar(
                isLandscape: true, canControlMouse: true, keyboardOpen: false,
                showEdgeMouseButtons: true, portraitSplitDeckVisible: false,
                stageWidth: 852, stageHeight: 393
            ),
            "edge mouse hold bar shows in landscape with mouse permission"
        )
        expect(
            !FloatingDockMath.shouldShowEdgeMouseHoldBar(
                isLandscape: false, canControlMouse: true, keyboardOpen: false,
                showEdgeMouseButtons: true, portraitSplitDeckVisible: false,
                stageWidth: 393, stageHeight: 852
            ),
            "edge mouse hold bar hides in portrait"
        )
        expect(
            !FloatingDockMath.shouldShowEdgeMouseHoldBar(
                isLandscape: true, canControlMouse: true, keyboardOpen: false,
                showEdgeMouseButtons: true, portraitSplitDeckVisible: false,
                stageWidth: 852, stageHeight: 393, isVirtualMouse: true
            ),
            "edge mouse hold bar hides in virtual mouse pointer mode"
        )
        expect(
            FloatingDockMath.edgeMouseHoldOnLeftEdge(dockOnRight: true) &&
                !FloatingDockMath.edgeMouseHoldOnLeftEdge(dockOnRight: false),
            "edge mouse hold bar stays on left edge when menu dock is right and mirrors when dock moves left"
        )

        let memStore = InMemorySecureStore()
        expect(memStore.themePreset(defaultPreset: "12t") == "12t" && memStore.trackpadSensitivity() == 1.0 && memStore.hapticFeedback(), "default 12T store values")
        expect(DecoderMode.fromPref("HARDWARE") == .hardware && DecoderMode.fromPref("bogus") == .hardware && DecoderMode.fromPref("auto") == .hardware && DecoderMode.uiChoices == [.hardware, .software], "decoder mode parsing")
        expect(memStore.decoderMode(defaultMode: .hardware) == .hardware, "default decoder mode")
        memStore.setThemePreset("n4")
        memStore.setTrackpadSensitivity(5.0)
        memStore.setHapticFeedback(false)
        memStore.setDecoderMode(.software)
        expect(memStore.themePreset(defaultPreset: "12t") == "n4" && memStore.trackpadSensitivity() == 2.5 && !memStore.hapticFeedback(), "store clamps sensitivity & persists preset/haptic")
        expect(memStore.decoderMode(defaultMode: .auto) == .software, "store persists decoder mode")

        // 9b. UpdateProxyConfig normalization, proxy dictionary, redaction & persistence
        let defaultProxy = UpdateProxyConfig.default
        expect(defaultProxy.normalized().mode == UpdateProxyConfig.modeSystem && defaultProxy.connectionProxyDictionary() == nil, "default update proxy follows system")
        let directProxy = UpdateProxyConfig(mode: UpdateProxyConfig.modeDirect)
        expect(directProxy.connectionProxyDictionary()?.isEmpty == true && directProxy.validationError() == nil, "direct update proxy sets empty proxy dictionary")
        let pastedProxy = UpdateProxyConfig(
            mode: "MANUAL",
            scheme: "http",
            address: "socks5h://alice:s3cr3t@127.0.0.1:1080/",
            username: "",
            password: ""
        ).normalized()
        expect(pastedProxy.mode == UpdateProxyConfig.modeManual && pastedProxy.scheme == UpdateProxyConfig.schemeSOCKS5, "pasted URL updates scheme to socks5")
        expect(pastedProxy.address == "127.0.0.1:1080" && pastedProxy.username == "alice" && pastedProxy.password == "s3cr3t", "pasted URL extracts host:port and credentials")
        expect(pastedProxy.validationError() == nil, "normalized socks5 proxy validates")
        expect(pastedProxy.displaySummary() == "socks5://127.0.0.1:1080" && !pastedProxy.displaySummary().contains("s3cr3t"), "displaySummary omits password")
        expect(pastedProxy.redactMessage("auth failed for s3cr3t") == "auth failed for ***", "redactMessage strips password")
        let socksDict = pastedProxy.connectionProxyDictionary()
        expect((socksDict?["SOCKSEnable"] as? Int) == 1 && (socksDict?["SOCKSProxy"] as? String) == "127.0.0.1" && (socksDict?["SOCKSPort"] as? Int) == 1080, "socks5 proxy dictionary populated")
        expect((socksDict?["SOCKSUser"] as? String) == "alice" && (socksDict?["SOCKSPassword"] as? String) == "s3cr3t", "socks5 proxy dictionary includes credentials")
        let ipv6Proxy = UpdateProxyConfig(mode: UpdateProxyConfig.modeManual, scheme: UpdateProxyConfig.schemeHTTP, address: "[::1]:7890")
        let ipv6Parsed = ipv6Proxy.parseHostPort()
        expect(ipv6Parsed?.host == "::1" && ipv6Parsed?.port == 7890 && ipv6Proxy.validationError() == nil, "IPv6 bracketed proxy parses cleanly")
        let httpDict = ipv6Proxy.connectionProxyDictionary()
        expect((httpDict?["HTTPEnable"] as? Int) == 1 && (httpDict?["HTTPSEnable"] as? Int) == 1 && (httpDict?["HTTPSPort"] as? Int) == 7890, "HTTP manual proxy sets both HTTP and HTTPS CFNetwork keys")
        expect(UpdateProxyConfig(mode: UpdateProxyConfig.modeManual, address: "bad-host").validationError() != nil, "missing port fails validation")
        expect(UpdateProxyConfig(mode: UpdateProxyConfig.modeManual, address: "127.0.0.1:99999").validationError() != nil, "out-of-range port fails validation")
        memStore.saveUpdateProxy(pastedProxy)
        expect(memStore.loadUpdateProxy() == pastedProxy, "InMemorySecureStore persists update proxy config")

    }

    static func verifyNatProbeAndVirtualMouse() async throws {
        // 10. NatProbe STUN packet/parser & SessionRequestPayload NAT hints
        let txId: [UInt8] = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]
        let (stunReq, gotTx) = NatProbe.buildBindingRequest(txId: txId)
        expect(stunReq.count == 20 && gotTx == txId, "NatProbe builds 20-byte RFC 5389 binding request")
        // Build mock XOR-MAPPED-ADDRESS response for 198.51.100.42:40001
        let xorPort = UInt16(40001 ^ 0x2112)
        let xorHeader: [UInt8] = [
            0x01, 0x01, 0x00, 0x0c,
            0x21, 0x12, 0xa4, 0x42,
        ]
        let xorAttr: [UInt8] = [
            0x00, 0x20, 0x00, 0x08,
            0x00, 0x01, UInt8(xorPort >> 8), UInt8(xorPort & 0xff),
            198 ^ 0x21, 51 ^ 0x12, 100 ^ 0xa4, 42 ^ 0x42,
        ]
        var xorResp: [UInt8] = xorHeader + txId + xorAttr
        let parsedXor = NatProbe.parseBindingResponse(xorResp, expectedTxId: txId)
        expect(parsedXor?.host == "198.51.100.42" && parsedXor?.port == 40001, "NatProbe decodes XOR-MAPPED-ADDRESS")
        xorResp[8] = 99
        expect(NatProbe.parseBindingResponse(xorResp, expectedTxId: txId) == nil, "NatProbe rejects mismatched transaction ID")
        let mappedHeader: [UInt8] = [
            0x01, 0x01, 0x00, 0x0c,
            0x21, 0x12, 0xa4, 0x42,
        ]
        let mappedAttr: [UInt8] = [
            0x00, 0x01, 0x00, 0x08,
            0x00, 0x01, 0x9c, 0x41, // 40001
            203, 0, 113, 9,
        ]
        let mappedResp: [UInt8] = mappedHeader + txId + mappedAttr
        let parsedMapped = NatProbe.parseBindingResponse(mappedResp, expectedTxId: txId)
        expect(parsedMapped?.host == "203.0.113.9" && parsedMapped?.port == 40001, "NatProbe decodes MAPPED-ADDRESS")
        let stunPair = NatProbe.resolveStunPair(iceUrls: ["turn:turn.syngnat.top:3478?transport=udp"])
        expect(stunPair?.primary == StunEndpoint(host: "stun.syngnat.top", port: 3478) && stunPair?.secondary == StunEndpoint(host: "stun.syngnat.top", port: 3479), "NatProbe resolves STUN pair from TURN URL")
        expect(NatProbe.resolveStunPair(iceUrls: []) == nil, "NatProbe returns nil on empty ICE URLs")
        expect(NatProbe.resolveStunPair(iceUrls: ["turn:stun.example.com:3478"])?.primary == StunEndpoint(host: "stun.example.com", port: 3478), "NatProbe avoids double stun.stun. prefix")
        expect(NatProbe.resolveStunPair(iceUrls: ["turn:turn.example.com?transport=udp"])?.primary == StunEndpoint(host: "stun.example.com", port: 3478), "NatProbe supports portless TURN URL")

        expect(VideoCodecNegotiation.selectIceUrls(urls: ["turn:turn.example.com?transport=udp"], forceTurn: false) == ["stun:stun.example.com:3478"], "selectIceUrls supports portless TURN")
        expect(VideoCodecNegotiation.selectIceUrls(urls: ["turn:stun.example.com:3478"], forceTurn: false) == ["stun:stun.example.com:3478"], "selectIceUrls avoids stun.stun.")
        expect(VideoCodecNegotiation.selectIceUrls(urls: ["stuns:stun.example.com:5349"], forceTurn: false) == ["stuns:stun.example.com:5349", "stun:stun.example.com:3478"], "selectIceUrls adds UDP stun:3478 alongside stuns")
        let fallbackOfferSdp = "v=0\r\nm=video 9 UDP/TLS/RTP/SAVPF 96 98\r\na=rtpmap:98 VP9/90000\r\na=rtpmap:96 VP8/90000\r\nm=video 9 UDP/TLS/RTP/SAVPF 98 96\r\na=rtpmap:96 VP8/90000\r\na=rtpmap:98 VP9/90000\r\n"
        expect(VideoCodecNegotiation.firstCodecsPerVideoSection(sdp: fallbackOfferSdp) == [.vp8, .vp9], "firstCodecsPerVideoSection extracts primary codec in m=video payload order")

        // Parallel fallback test using loopback mock STUN sockets
        let sockPrimary = Darwin.socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP)
        let sockSilent = Darwin.socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP)
        expect(sockPrimary >= 0 && sockSilent >= 0, "open loopback UDP sockets")
        var sa1 = sockaddr_in()
        sa1.sin_family = sa_family_t(AF_INET)
        sa1.sin_addr.s_addr = inet_addr("127.0.0.1")
        sa1.sin_port = 0
        var sa2 = sa1
        _ = withUnsafePointer(to: &sa1) { ptr in
            ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.bind(sockPrimary, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) }
        }
        _ = withUnsafePointer(to: &sa2) { ptr in
            ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.bind(sockSilent, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) }
        }
        var len1 = socklen_t(MemoryLayout<sockaddr_in>.size)
        _ = withUnsafeMutablePointer(to: &sa1) { ptr in
            ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.getsockname(sockPrimary, $0, &len1) }
        }
        var len2 = socklen_t(MemoryLayout<sockaddr_in>.size)
        _ = withUnsafeMutablePointer(to: &sa2) { ptr in
            ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.getsockname(sockSilent, $0, &len2) }
        }
        let silentPort = Int(UInt16(bigEndian: sa2.sin_port))
        let primaryPort = Int(UInt16(bigEndian: sa1.sin_port))
        Darwin.close(sockPrimary)
        Darwin.close(sockSilent)
        let quickTimeout = NatProbe.probeEndpoints(
            primary: StunEndpoint(host: "127.0.0.1", port: primaryPort),
            secondary: StunEndpoint(host: "127.0.0.1", port: silentPort),
            timeoutMs: 250
        )
        expect(quickTimeout.type == NatProbeResult.typeUnknown, "NatProbe unknown when primary has no listener")

        let natReq = SessionRequestPayload(
            mode: Wire.modeTrusted,
            capabilities: ["screen"],
            transport: "p2p",
            natType: NatProbeResult.typeSymmetricSequential,
            natPortStep: 2
        )
        let natReqData = try Wire.encoder.encode(natReq)
        let natReqJson = String(data: natReqData, encoding: .utf8) ?? ""
        expect(natReqJson.contains("\"nat_type\":\"symmetric-sequential\"") && natReqJson.contains("\"nat_port_step\":2"), "SessionRequestPayload encodes NAT hints")
        let noNatReqData = try Wire.encoder.encode(SessionRequestPayload(mode: Wire.modeTrusted, capabilities: ["screen"]))
        let noNatReqJson = String(data: noNatReqData, encoding: .utf8) ?? ""
        expect(!noNatReqJson.contains("nat_type") && !noNatReqJson.contains("nat_port_step"), "SessionRequestPayload omits nil NAT hints")

        expect(SessionOrientation.default == .auto && SessionOrientation.default.isAuto && !SessionOrientation.default.isLandscape, "SessionOrientation defaults to auto")
        expect(SessionOrientation.auto.isEffectivelyLandscape(viewportIsLandscape: true) && !SessionOrientation.auto.isEffectivelyLandscape(viewportIsLandscape: false), "SessionOrientation auto follows viewport orientation")
        expect(SessionOrientation.auto.toggled(currentlyLandscape: false) == .landscape && SessionOrientation.auto.toggled(currentlyLandscape: true) == .portrait, "SessionOrientation auto toggles opposite")
        expect(SessionOrientation.portrait.toggled() == .landscape && SessionOrientation.landscape.isLandscape, "SessionOrientation toggles to landscape")
        expect(SessionOrientation.landscape.toggled() == .portrait, "SessionOrientation toggles back to portrait")
        expect(SessionOrientation.portrait.withAutoRotate(true, currentlyLandscape: false) == .auto && SessionOrientation.auto.withAutoRotate(false, currentlyLandscape: true) == .landscape, "SessionOrientation withAutoRotate transitions cleanly")
        expect(SessionOrientation.auto.withRotationLock(true) == .locked && SessionOrientation.auto.withRotationLock(true).isLocked, "SessionOrientation lock freezes rotation")
        expect(SessionOrientation.locked.isEffectivelyLandscape(viewportIsLandscape: true) && !SessionOrientation.locked.isEffectivelyLandscape(viewportIsLandscape: false), "SessionOrientation locked keeps the existing axis")
        expect(SessionOrientation.locked.withRotationLock(false) == .auto, "SessionOrientation unlock resumes sensor rotation")

        expect(PointerControlMode.default == .directTouch && !PointerControlMode.default.isVirtualMouse, "PointerControlMode defaults to directTouch")
        expect(PointerControlMode.directTouch.toggled() == .virtualMouse && PointerControlMode.virtualMouse.isVirtualMouse, "PointerControlMode toggles to virtualMouse")
        let clampedPad = VirtualMouseMath.clampPadOffset(x: -50, y: 9999, containerWidth: 390, containerHeight: 844, padWidth: 216, padHeight: 120, margin: 12)
        expect(abs(clampedPad.x - 12) < 0.01 && abs(clampedPad.y - (844 - 12 - 120)) < 0.01, "VirtualMouseMath clamps pad offset within viewport")
        let projectedCursor = VirtualMouseMath.cursorScreenPosition(normalizedX: 0.5, normalizedY: 0.5, viewWidth: 1000, viewHeight: 500, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 2.0, panX: 40, panY: -20)
        expect(projectedCursor != nil && abs(projectedCursor!.x - 540) < 0.5 && abs(projectedCursor!.y - 230) < 0.5, "VirtualMouseMath projects zoomed cursor accurately")
        let padDelta1 = VirtualMouseMath.padTrackpadNormalizedDelta(dx: 200, dy: 82, padWidth: 200, padHeight: 82, sensitivity: 1.0)
        let padDelta2 = VirtualMouseMath.padTrackpadNormalizedDelta(dx: 100, dy: -41, padWidth: 200, padHeight: 82, sensitivity: 2.0)
        expect(abs(padDelta1.dx - 1.0 / 1.15) < 0.001 && abs(padDelta1.dy - 1.0 / 1.35) < 0.001 && abs(padDelta2.dx - padDelta1.dx) < 0.001 && abs(padDelta2.dy + padDelta1.dy) < 0.001, "VirtualMouseMath padTrackpadNormalizedDelta scales smoothly with sensitivity")

    }
}
