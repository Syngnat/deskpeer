import CryptoKit
import Darwin
import DeskPeerCore
import Foundation

func expect(_ condition: Bool, _ message: String) {
    if !condition {
        fputs("FAIL: \(message)\n", stderr)
        exit(1)
    }
}

@main
struct DeskPeerCoreVerify {
    static func main() async throws {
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

        // 7. AppUpdateChecker version comparison, markdown cleanup, and release selection
        expect(AppUpdateChecker.compareVersions("0.0.44", "0.0.43") == 1, "compareVersions 0.0.44 > 0.0.43")
        expect(AppUpdateChecker.compareVersions("0.0.43", "v0.0.43") == 0, "compareVersions strips v prefix")
        expect(AppUpdateChecker.compareVersions("0.0.10", "0.0.9") == 1, "compareVersions orders numeric components")
        expect(AppUpdateChecker.compareVersions("0.1.0", "0.0.99") == 1, "compareVersions orders minor > patch")
        let formattedNotes = AppUpdateChecker.formatReleaseNotes("## Header\n- **Bold** [Link](https://example.com)\n\n\nBody")
        expect(formattedNotes == "Header\n• Bold Link\n\nBody", "formatReleaseNotes cleans Markdown")
        expect(AppUpdateChecker.formatReleaseNotes(" \r\n ") == "", "formatReleaseNotes collapses blank notes")
        let bilingualBody = """
        ## Downloads

        Windows x64: [DeskPeer 0.0.48 installer](https://example.com/setup.exe)
        iOS (unsigned IPA): [DeskPeer 0.0.48 unsigned IPA](https://example.com/48.ipa)

        ### 中文

        - 修复双端在线状态。

        ### English

        - Fix asymmetric presence.
        """
        expect(AppUpdateChecker.formatReleaseNotes(bilingualBody, locale: "zh-Hans") == "• 修复双端在线状态。", "formatReleaseNotes selects Chinese section and strips Downloads")
        expect(AppUpdateChecker.formatReleaseNotes(bilingualBody, locale: "en-US") == "• Fix asymmetric presence.", "formatReleaseNotes selects English section and strips Downloads")
        expect(AppUpdateChecker.formatReleaseNotes("### 中文\n\n- 仅中文", locale: "en") == "• 仅中文", "formatReleaseNotes falls back to Chinese when English missing")
        expect(AppUpdateChecker.formatReleaseNotes("### English\n\n- English only", locale: "zh-Hans") == "• English only", "formatReleaseNotes falls back to English when Chinese missing")
        let verboseNotes = """
        ### 中文

        - 优化远程画面流畅度：
          - 内部收紧 `rawFramePacer` 为 `cap = 3`。
        - 新增跨公网远程开机。

        #### 技术细节
        - 新增 `internal/wol/l2_linux.go`。

        ### English

        - Improved frame smoothness:
          - Tightened `rawFramePacer` to `cap = 3`.
        - Added cross-network Wake-on-LAN.

        #### Technical Details
        - Added `internal/wol/l2_linux.go`.
        """
        expect(
            AppUpdateChecker.formatReleaseNotes(verboseNotes, locale: "zh-Hans") == "• 优化远程画面流畅度\n• 新增跨公网远程开机。",
            "formatReleaseNotes strips Chinese developer sub-bullets and technical details"
        )
        expect(
            AppUpdateChecker.formatReleaseNotes(verboseNotes, locale: "en-US") == "• Improved frame smoothness\n• Added cross-network Wake-on-LAN.",
            "formatReleaseNotes strips English developer sub-bullets and technical details"
        )
        let mockSums = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef *deskpeer-ios-0.0.44-unsigned.ipa\n"
        expect(
            AppUpdateChecker.parseSha256Sums(mockSums, assetName: "deskpeer-ios-0.0.44-unsigned.ipa") == "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
            "parseSha256Sums extracts IPA checksum"
        )
        let releaseJSON = Data("""
        [
          {"tag_name":"v0.0.45","draft":true,"prerelease":false,"assets":[{"name":"deskpeer-ios-0.0.45-unsigned.ipa","browser_download_url":"https://example.com/45.ipa"}]},
          {"tag_name":"v0.0.44","draft":false,"prerelease":false,"body":"### 更新\\n- 优化更新弹窗","html_url":"https://github.com/Syngnat/deskpeer/releases/tag/v0.0.44","assets":[{"name":"deskpeer-ios-0.0.44-unsigned.ipa","browser_download_url":"https://example.com/44.ipa","size":1234,"digest":"sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}]}
        ]
        """.utf8)
        let pickedRelease = try AppUpdateChecker.selectLatestIosRelease(from: releaseJSON, currentVersion: "0.0.43")
        expect(
            pickedRelease?.version == "0.0.44" &&
            pickedRelease?.releaseNotes == "更新\n• 优化更新弹窗" &&
            pickedRelease?.size == 1234,
            "selectLatestIosRelease picks latest non-draft IPA with notes"
        )
        expect(try AppUpdateChecker.selectLatestIosRelease(from: releaseJSON, currentVersion: "0.0.44") == nil, "selectLatestIosRelease returns nil when up to date")
        let bilingualJSON = Data("""
        [
          {"tag_name":"v0.0.48","draft":false,"prerelease":false,"body":"## Downloads\\n\\nWindows x64: [Setup](https://example.com/setup.exe)\\n\\n### 中文\\n\\n- 中文条目\\n\\n### English\\n\\n- English item","assets":[{"name":"deskpeer-ios-0.0.48-unsigned.ipa","browser_download_url":"https://example.com/48.ipa","size":1234}]}
        ]
        """.utf8)
        expect(try AppUpdateChecker.selectLatestIosRelease(from: bilingualJSON, currentVersion: "0.0.47", locale: "zh-Hans")?.releaseNotes == "• 中文条目", "selectLatestIosRelease filters zh notes")
        expect(try AppUpdateChecker.selectLatestIosRelease(from: bilingualJSON, currentVersion: "0.0.47", locale: "en")?.releaseNotes == "• English item", "selectLatestIosRelease filters en notes")

        let bgMeta = BackgroundIpaDownloader.PendingDownloadMeta(
            version: "0.0.44",
            ipaName: "deskpeer-ios-0.0.44-unsigned.ipa",
            sha256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
            size: 5,
            ipaUrl: "https://example.com/44.ipa"
        )
        let bgMetaData = try BackgroundIpaDownloader.encodePendingMeta(bgMeta)
        expect(try BackgroundIpaDownloader.decodePendingMeta(bgMetaData) == bgMeta, "PendingDownloadMeta round-trips cleanly")
        let legacyMetaData = Data(#"{"version":"0.0.44","ipaName":"deskpeer-ios-0.0.44-unsigned.ipa","sha256":"2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824","size":5}"#.utf8)
        let decodedLegacyMeta = try BackgroundIpaDownloader.decodePendingMeta(legacyMetaData)
        let rel44 = AppReleaseInfo(
            version: "0.0.44",
            tag: "v0.0.44",
            ipaName: "deskpeer-ios-0.0.44-unsigned.ipa",
            ipaUrl: URL(string: "https://example.com/44.ipa")!,
            size: 5,
            sha256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
        )
        expect(bgMeta.matches(rel44) && decodedLegacyMeta.matches(rel44), "PendingDownloadMeta matches equivalent release")
        let rel44WrongUrl = AppReleaseInfo(
            version: "0.0.44",
            tag: "v0.0.44",
            ipaName: "deskpeer-ios-0.0.44-unsigned.ipa",
            ipaUrl: URL(string: "https://example.com/44-alt.ipa")!,
            size: 5,
            sha256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
        )
        expect(!bgMeta.matches(rel44WrongUrl), "PendingDownloadMeta rejects different ipaUrl")

        let bgDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-bg-verify-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: bgDir) }
        let bgDownloader = BackgroundIpaDownloader(sessionIdentifier: "top.syngnat.deskpeer.verify.\(UUID().uuidString)", updatesDirectoryURL: bgDir)
        try bgDownloader.saveResumeDataForTesting(Data("resume-plist-bytes".utf8), release: rel44)
        expect(bgDownloader.hasResumeData(for: rel44), "BackgroundIpaDownloader keeps matching resume data")
        expect(!bgDownloader.hasResumeData(for: rel44WrongUrl), "BackgroundIpaDownloader rejects mismatched release resume data")
        bgDownloader.cancelDownload()
        expect(!bgDownloader.hasResumeData(for: rel44), "cancelDownload clears persisted resume data")

        let resumableDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-resumable-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: resumableDir) }
        let sampleBytes = Data((0..<4096).map { UInt8(($0 * 17 + 5) & 0xff) })
        let sampleSha = SHA256.hash(data: sampleBytes).map { String(format: "%02x", $0) }.joined()
        let resumeSplit = (sampleBytes.count * 9) / 10
        final class ResumableStubURLProtocol: URLProtocol, @unchecked Sendable {
            nonisolated(unsafe) static var fullData = Data()
            nonisolated(unsafe) static var splitOffset = 0
            nonisolated(unsafe) static var callCount = 0
            nonisolated(unsafe) static var sawRangeHeader = ""

            override class func canInit(with request: URLRequest) -> Bool { true }
            override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
            override func startLoading() {
                Self.callCount += 1
                let url = request.url!
                if Self.splitOffset == 0 {
                    let resp = HTTPURLResponse(
                        url: url,
                        statusCode: 200,
                        httpVersion: "HTTP/1.1",
                        headerFields: ["ETag": "\"ios-v1\"", "Content-Length": "\(Self.fullData.count)"]
                    )!
                    client?.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
                    client?.urlProtocol(self, didLoad: Self.fullData)
                    client?.urlProtocolDidFinishLoading(self)
                    return
                }
                if Self.callCount == 1 {
                    let resp = HTTPURLResponse(
                        url: url,
                        statusCode: 200,
                        httpVersion: "HTTP/1.1",
                        headerFields: ["ETag": "\"ios-v1\"", "Content-Length": "\(Self.fullData.count)"]
                    )!
                    client?.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
                    client?.urlProtocol(self, didLoad: Self.fullData.prefix(Self.splitOffset))
                    DispatchQueue.global().asyncAfter(deadline: .now() + 0.03) { [weak self] in
                        guard let self else { return }
                        self.client?.urlProtocol(self, didFailWithError: URLError(.networkConnectionLost))
                    }
                    return
                }
                Self.sawRangeHeader = request.value(forHTTPHeaderField: "Range") ?? ""
                let rest = Self.fullData.dropFirst(Self.splitOffset)
                let resp = HTTPURLResponse(
                    url: url,
                    statusCode: 206,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "ETag": "\"ios-v1\"",
                        "Content-Range": "bytes \(Self.splitOffset)-\(Self.fullData.count - 1)/\(Self.fullData.count)",
                        "Content-Length": "\(rest.count)"
                    ]
                )!
                client?.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client?.urlProtocol(self, didLoad: Data(rest))
                client?.urlProtocolDidFinishLoading(self)
            }
            override func stopLoading() {}
        }
        ResumableStubURLProtocol.fullData = sampleBytes
        ResumableStubURLProtocol.splitOffset = resumeSplit
        ResumableStubURLProtocol.callCount = 0
        ResumableStubURLProtocol.sawRangeHeader = ""

        let stubConfig = URLSessionConfiguration.ephemeral
        stubConfig.protocolClasses = [ResumableStubURLProtocol.self]
        let stubChecker = AppUpdateChecker(urlSession: URLSession(configuration: stubConfig))
        let resumeRelease = AppReleaseInfo(
            version: "0.0.51",
            tag: "v0.0.51",
            ipaName: "deskpeer-ios-0.0.51-unsigned.ipa",
            ipaUrl: URL(string: "https://example.com/51.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        var firstFailed = false
        do {
            _ = try await stubChecker.downloadIpa(resumeRelease, updatesDirectory: resumableDir, maxAutoRetries: 0) { _ in }
        } catch {
            firstFailed = true
        }
        expect(firstFailed, "downloadIpa surfaces error on truncated first attempt when retries=0")
        let partFile = resumableDir.appendingPathComponent("deskpeer-ios-0.0.51-unsigned.ipa.part")
        let preservedSize = ((try? FileManager.default.attributesOfItem(atPath: partFile.path)[.size] as? NSNumber)?.intValue) ?? 0
        expect(preservedSize == resumeSplit, "downloadIpa preserves 90% partial file after network drop")

        let resumedFileURL = try await stubChecker.downloadIpa(resumeRelease, updatesDirectory: resumableDir, maxAutoRetries: 0) { _ in }
        expect(ResumableStubURLProtocol.sawRangeHeader == "bytes=\(resumeSplit)-", "downloadIpa sends exact Range header on retry")
        expect(try Data(contentsOf: resumedFileURL) == sampleBytes, "downloadIpa produces exact SHA-256 verified IPA after 90% resume")

        // Checksum mismatch removes corrupted .part/.meta files rather than preserving poisoned cache.
        ResumableStubURLProtocol.callCount = 99
        ResumableStubURLProtocol.splitOffset = 0
        let wrongShaRelease = AppReleaseInfo(
            version: "0.0.51",
            tag: "v0.0.51",
            ipaName: "deskpeer-ios-0.0.51-bad.ipa",
            ipaUrl: URL(string: "https://example.com/51-bad.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: String(repeating: "0", count: 64)
        )
        var mismatchCaught = false
        do {
            _ = try await stubChecker.downloadIpa(wrongShaRelease, updatesDirectory: resumableDir, maxAutoRetries: 0) { _ in }
        } catch AppUpdateError.checksumMismatch {
            mismatchCaught = true
        }
        expect(mismatchCaught, "downloadIpa throws checksumMismatch when SHA-256 differs")
        expect(!FileManager.default.fileExists(atPath: resumableDir.appendingPathComponent("deskpeer-ios-0.0.51-bad.ipa.part").path), "downloadIpa cleans .part after checksumMismatch")

        let parsedRange = AppUpdateChecker.parseContentRange("bytes 900-999/1000")
        expect(parsedRange?.start == 900 && parsedRange?.end == 999 && parsedRange?.total == 1000, "parseContentRange handles valid 206 Content-Range")
        expect(AppUpdateChecker.parseContentRange("bytes 0-10/10") == nil, "parseContentRange rejects end >= total")
        expect(AppUpdateChecker.parseContentRange("bytes 0-0/0") == nil, "parseContentRange rejects total == 0")
        expect(AppUpdateChecker.parseContentRange("bytes 10-5/20") == nil, "parseContentRange rejects end < start")
        expect(AppUpdateChecker.parseContentRange("bytes 0-\(Int64.max)/*") == nil, "parseContentRange rejects Int64.max end")
        expect(!AppUpdateChecker.isStrongETag("W/\"weak\"") && !AppUpdateChecker.isStrongETag("w/\"weak\"") && !AppUpdateChecker.isStrongETag("") && AppUpdateChecker.isStrongETag("\"strong\""), "isStrongETag distinguishes strong and weak tags")

        // Safe update filename and default Application Support directory checks
        for unsafeName in ["", " ", ".", "..", "../evil.ipa", "sub/evil.ipa", "sub\\evil.ipa", "a..b.ipa", "bad\0.ipa"] {
            expect(!AppUpdateChecker.isSafeUpdateFileName(unsafeName), "isSafeUpdateFileName rejects \(unsafeName)")
            expect(AppUpdateChecker.resolveSafeUpdateFileURL(in: resumableDir, fileName: unsafeName) == nil, "resolveSafeUpdateFileURL rejects \(unsafeName)")
        }
        expect(AppUpdateChecker.resolveSafeUpdateFileURL(in: resumableDir, fileName: "deskpeer-ios-0.0.53-unsigned.ipa") != nil, "resolveSafeUpdateFileURL accepts safe ipa name")

        let defaultUpdatesDir = try AppUpdateChecker.defaultUpdatesDirectory()
        expect(defaultUpdatesDir.path.contains("Application Support") && defaultUpdatesDir.lastPathComponent == "deskpeer-updates", "defaultUpdatesDirectory uses Application Support/deskpeer-updates")
        let backupExcluded = (try? defaultUpdatesDir.resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup) ?? false
        expect(backupExcluded, "defaultUpdatesDirectory sets isExcludedFromBackup = true")

        // PendingDownloadMeta must NEVER treat nil == nil sha256 as a match
        let nilShaMeta = BackgroundIpaDownloader.PendingDownloadMeta(version: "0.0.53", ipaName: "a.ipa", sha256: nil, size: 10, ipaUrl: "https://example.com/a.ipa")
        let nilShaRelease = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "a.ipa", ipaUrl: URL(string: "https://example.com/a.ipa")!, size: 10, sha256: nil)
        expect(!nilShaMeta.matches(nilShaRelease), "PendingDownloadMeta never matches nil == nil sha256")

        // Hardening URLProtocol stub for checkForUpdate, downloadIpa, and BackgroundIpaDownloader
        final class HardeningStubURLProtocol: URLProtocol, @unchecked Sendable {
            nonisolated(unsafe) static var handler: (@Sendable (URLRequest, HardeningStubURLProtocol, URLProtocolClient) -> Void)?
            override class func canInit(with request: URLRequest) -> Bool { true }
            override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
            override func startLoading() {
                guard let client, let h = Self.handler else { return }
                h(request, self, client)
            }
            override func stopLoading() {}
        }

        let hardConfig = URLSessionConfiguration.ephemeral
        hardConfig.protocolClasses = [HardeningStubURLProtocol.self]
        let hardSession = URLSession(configuration: hardConfig)
        let hardChecker = AppUpdateChecker(repo: "Syngnat/deskpeer", urlSession: hardSession)

        // 7a. checkForUpdate fails closed when release lacks both digest and SHA256SUMS
        HardeningStubURLProtocol.handler = { req, proto, client in
            let body = Data("""
            [{"tag_name":"v0.0.99","draft":false,"prerelease":false,"assets":[{"name":"deskpeer-ios-0.0.99-unsigned.ipa","browser_download_url":"https://example.com/99.ipa","size":100}]}]
            """.utf8)
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: body)
            client.urlProtocolDidFinishLoading(proto)
        }
        var missingChecksumThrew = false
        do {
            _ = try await hardChecker.checkForUpdate(currentVersion: "0.0.50")
        } catch AppUpdateError.checksumMismatch {
            missingChecksumThrew = true
        }
        expect(missingChecksumThrew, "checkForUpdate fails closed with checksumMismatch when digest and SHA256SUMS are absent")

        // 7b. checkForUpdate does NOT swallow SHA256SUMS HTTP 500 error
        HardeningStubURLProtocol.handler = { req, proto, client in
            if req.url!.absoluteString.contains("SHA256SUMS") {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 500, httpVersion: "HTTP/1.1", headerFields: nil)!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let body = Data("""
            [{"tag_name":"v0.0.99","draft":false,"prerelease":false,"assets":[
              {"name":"deskpeer-ios-0.0.99-unsigned.ipa","browser_download_url":"https://example.com/99.ipa","size":100},
              {"name":"SHA256SUMS","browser_download_url":"https://example.com/SHA256SUMS","size":100}
            ]}]
            """.utf8)
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: body)
            client.urlProtocolDidFinishLoading(proto)
        }
        var sumsHttp500Threw = false
        do {
            _ = try await hardChecker.checkForUpdate(currentVersion: "0.0.50")
        } catch AppUpdateError.network {
            sumsHttp500Threw = true
        }
        expect(sumsHttp500Threw, "checkForUpdate fails closed when SHA256SUMS fetch returns HTTP 500")

        // 7c. checkForUpdate resolves valid SHA256SUMS cleanly
        HardeningStubURLProtocol.handler = { req, proto, client in
            if req.url!.absoluteString.contains("SHA256SUMS") {
                let body = Data("\(sampleSha)  deskpeer-ios-0.0.99-unsigned.ipa\n".utf8)
                let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: body)
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let body = Data("""
            [{"tag_name":"v0.0.99","draft":false,"prerelease":false,"assets":[
              {"name":"deskpeer-ios-0.0.99-unsigned.ipa","browser_download_url":"https://example.com/99.ipa","size":100},
              {"name":"SHA256SUMS","browser_download_url":"https://example.com/SHA256SUMS","size":100}
            ]}]
            """.utf8)
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: body)
            client.urlProtocolDidFinishLoading(proto)
        }
        let resolvedRel = try await hardChecker.checkForUpdate(currentVersion: "0.0.50")
        expect(resolvedRel?.sha256 == sampleSha, "checkForUpdate resolves SHA256SUMS cleanly")

        // 7d. downloadIpa fails closed when sha256 is nil or ipaName is unsafe
        var nilShaDownloadThrew = false
        do {
            _ = try await hardChecker.downloadIpa(nilShaRelease, updatesDirectory: resumableDir, maxAutoRetries: 0) { _ in }
        } catch AppUpdateError.checksumMismatch {
            nilShaDownloadThrew = true
        }
        expect(nilShaDownloadThrew, "downloadIpa fails closed when release.sha256 is nil")

        let unsafeNameRelease = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "../escape.ipa", ipaUrl: URL(string: "https://example.com/escape.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        var unsafeNameThrew = false
        do {
            _ = try await hardChecker.downloadIpa(unsafeNameRelease, updatesDirectory: resumableDir, maxAutoRetries: 0) { _ in }
        } catch AppUpdateError.downloadFailed {
            unsafeNameThrew = true
        }
        expect(unsafeNameThrew, "downloadIpa rejects path traversal ipaName")

        // 7e. Weak ETag skipped in If-Range (falls back to Last-Modified) + Accept-Encoding: identity + bounded sub-range 206
        let chunkDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-subrange-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: chunkDir) }
        try FileManager.default.createDirectory(at: chunkDir, withIntermediateDirectories: true)
        let chunkRel = AppReleaseInfo(
            version: "0.0.53",
            tag: "v0.0.53",
            ipaName: "chunk.ipa",
            ipaUrl: URL(string: "https://example.com/chunk.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        let chunkPart = chunkDir.appendingPathComponent("chunk.ipa.part")
        let chunkMeta = chunkDir.appendingPathComponent("chunk.ipa.part.meta")
        try sampleBytes.prefix(1024).write(to: chunkPart)
        let lastModHeader = "Wed, 02 Dec 2026 10:00:00 GMT"
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(
            url: chunkRel.ipaUrl.absoluteString,
            sha256: sampleSha,
            totalSize: Int64(sampleBytes.count),
            etag: "W/\"weak-tag\"",
            lastModified: lastModHeader
        )).write(to: chunkMeta)

        final class HeaderBox: @unchecked Sendable {
            let lock = NSLock()
            var ifRanges: [String] = []
            var encodings: [String] = []
            var count = 0
        }
        let headerBox = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            headerBox.lock.lock()
            headerBox.count += 1
            headerBox.ifRanges.append(req.value(forHTTPHeaderField: "If-Range") ?? "")
            headerBox.encodings.append(req.value(forHTTPHeaderField: "Accept-Encoding") ?? "")
            headerBox.lock.unlock()
            let rng = req.value(forHTTPHeaderField: "Range") ?? "bytes=0-"
            let start = Int(rng.replacingOccurrences(of: "bytes=", with: "").replacingOccurrences(of: "-", with: "")) ?? 0
            let end = min(start + 1023, sampleBytes.count - 1)
            let slice = sampleBytes[start...end]
            let resp = HTTPURLResponse(
                url: req.url!,
                statusCode: 206,
                httpVersion: "HTTP/1.1",
                headerFields: [
                    "ETag": "W/\"weak-tag\"",
                    "Last-Modified": lastModHeader,
                    "Content-Range": "bytes \(start)-\(end)/\(sampleBytes.count)",
                    "Content-Length": "\(slice.count)"
                ]
            )!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: Data(slice))
            client.urlProtocolDidFinishLoading(proto)
        }
        let chunkedURL = try await hardChecker.downloadIpa(chunkRel, updatesDirectory: chunkDir, maxAutoRetries: 0, retryBackoffMs: []) { _ in }
        expect(try Data(contentsOf: chunkedURL) == sampleBytes, "downloadIpa completes across 3 bounded 206 sub-range chunks with 0 retries")
        expect(headerBox.count == 3, "expected 3 bounded 206 sub-range requests")
        expect(headerBox.ifRanges.first == lastModHeader, "weak ETag falls back to Last-Modified in If-Range")
        expect(headerBox.encodings.allSatisfy { $0 == "identity" }, "downloadIpa sends Accept-Encoding: identity")

        // 7f. Corrupt 100%-sized .part auto-recovers by clearing and downloading fresh once
        let corruptDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-corrupt-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: corruptDir) }
        try FileManager.default.createDirectory(at: corruptDir, withIntermediateDirectories: true)
        let corruptRel = AppReleaseInfo(
            version: "0.0.53",
            tag: "v0.0.53",
            ipaName: "recover.ipa",
            ipaUrl: URL(string: "https://example.com/recover.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        try Data(repeating: 0xAB, count: sampleBytes.count).write(to: corruptDir.appendingPathComponent("recover.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(
            url: corruptRel.ipaUrl.absoluteString,
            sha256: sampleSha,
            totalSize: Int64(sampleBytes.count)
        )).write(to: corruptDir.appendingPathComponent("recover.ipa.part.meta"))
        HardeningStubURLProtocol.handler = { req, proto, client in
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let recoveredURL = try await hardChecker.downloadIpa(corruptRel, updatesDirectory: corruptDir, maxAutoRetries: 0) { _ in }
        expect(try Data(contentsOf: recoveredURL) == sampleBytes, "downloadIpa auto-recovers corrupt 100%-sized .part by downloading fresh")

        // 7g. 206 strong ETag mismatch & 416 expectedSize mismatch discard .part and restart cleanly
        let mismatchDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-mismatch-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: mismatchDir) }
        try FileManager.default.createDirectory(at: mismatchDir, withIntermediateDirectories: true)
        let mismatchRel = AppReleaseInfo(
            version: "0.0.53",
            tag: "v0.0.53",
            ipaName: "etag-mismatch.ipa",
            ipaUrl: URL(string: "https://example.com/etag-mismatch.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        try sampleBytes.prefix(1024).write(to: mismatchDir.appendingPathComponent("etag-mismatch.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(
            url: mismatchRel.ipaUrl.absoluteString,
            sha256: sampleSha,
            totalSize: Int64(sampleBytes.count),
            etag: "\"old-strong\""
        )).write(to: mismatchDir.appendingPathComponent("etag-mismatch.ipa.part.meta"))
        let mismatchCounter = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            mismatchCounter.lock.lock()
            mismatchCounter.count += 1
            let n = mismatchCounter.count
            mismatchCounter.lock.unlock()
            if n == 1 {
                let resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 206,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "ETag": "\"new-strong\"",
                        "Content-Range": "bytes 1024-\(sampleBytes.count - 1)/\(sampleBytes.count)"
                    ]
                )!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: Data(sampleBytes.dropFirst(1024)))
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["ETag": "\"new-strong\"", "Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let etagRecovered = try await hardChecker.downloadIpa(mismatchRel, updatesDirectory: mismatchDir, maxAutoRetries: 0) { _ in }
        let etagRecoveredData = try Data(contentsOf: etagRecovered)
        expect(mismatchCounter.count == 2 && etagRecoveredData == sampleBytes, "downloadIpa discards stale .part on 206 strong ETag mismatch and restarts cleanly")

        // 7g-2. 416 with total mismatching release.size discards .part and downloads fresh cleanly
        let mismatch416Rel = AppReleaseInfo(
            version: "0.0.53",
            tag: "v0.0.53",
            ipaName: "range416-mismatch.ipa",
            ipaUrl: URL(string: "https://example.com/range416-mismatch.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        let halfBytes = sampleBytes.prefix(2048)
        try halfBytes.write(to: mismatchDir.appendingPathComponent("range416-mismatch.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(
            url: mismatch416Rel.ipaUrl.absoluteString,
            sha256: sampleSha,
            totalSize: Int64(sampleBytes.count)
        )).write(to: mismatchDir.appendingPathComponent("range416-mismatch.ipa.part.meta"))
        let counter416 = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            counter416.lock.lock()
            counter416.count += 1
            let n = counter416.count
            counter416.lock.unlock()
            if n == 1 && req.value(forHTTPHeaderField: "Range") != nil {
                let resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 416,
                    httpVersion: "HTTP/1.1",
                    headerFields: ["Content-Range": "bytes */\(halfBytes.count)"]
                )!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let recovered416 = try await hardChecker.downloadIpa(mismatch416Rel, updatesDirectory: mismatchDir, maxAutoRetries: 0) { _ in }
        let recovered416Data = try Data(contentsOf: recovered416)
        expect(counter416.count == 2 && recovered416Data == sampleBytes, "downloadIpa rejects 416 when total mismatches expectedSize and downloads fresh")

        // 7h. Max bytes cap rejects oversized download and cleans .part
        var maxBytesThrew = false
        HardeningStubURLProtocol.handler = { req, proto, client in
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let cappedRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "capped.ipa", ipaUrl: URL(string: "https://example.com/capped.ipa")!, size: 0, sha256: sampleSha)
        do {
            _ = try await hardChecker.downloadIpa(cappedRel, updatesDirectory: mismatchDir, maxAutoRetries: 0, maxBytes: 1024) { _ in }
        } catch AppUpdateError.downloadFailed {
            maxBytesThrew = true
        }
        expect(maxBytesThrew, "downloadIpa enforces maxBytes cap on streamed body")

        // 7i. Task cancellation cleans .part/.meta and throws CancellationError
        let cancelDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-cancel-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: cancelDir) }
        let cancelRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "cancel.ipa", ipaUrl: URL(string: "https://example.com/cancel.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        HardeningStubURLProtocol.handler = { req, proto, client in
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes.prefix(512))
            DispatchQueue.global().asyncAfter(deadline: .now() + 0.4) {
                client.urlProtocol(proto, didFailWithError: URLError(.cancelled))
            }
        }
        let cancelTask = Task {
            try await hardChecker.downloadIpa(cancelRel, updatesDirectory: cancelDir, maxAutoRetries: 2, retryBackoffMs: []) { _ in }
        }
        try await Task.sleep(nanoseconds: 50_000_000)
        cancelTask.cancel()
        var cancelledCleanly = false
        do {
            _ = try await cancelTask.value
        } catch is CancellationError {
            cancelledCleanly = true
        }
        expect(cancelledCleanly, "downloadIpa throws CancellationError on Task cancellation")
        expect(!FileManager.default.fileExists(atPath: cancelDir.appendingPathComponent("cancel.ipa.part").path), "downloadIpa cleans .part on cancellation")

        // 7j. BackgroundIpaDownloader fail-closed missing meta/sha256, 403 expired resume retry, and cancel+restart task ID isolation
        let bgHardDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-bghard-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: bgHardDir) }
        let bgSessionConfig = URLSessionConfiguration.ephemeral
        bgSessionConfig.protocolClasses = [HardeningStubURLProtocol.self]
        let bgHard = BackgroundIpaDownloader(
            sessionIdentifier: "top.syngnat.deskpeer.bghard.\(UUID().uuidString)",
            updatesDirectoryURL: bgHardDir,
            sessionConfiguration: bgSessionConfig
        )
        defer { bgHard.invalidate() }

        final class EventCollector: @unchecked Sendable {
            let lock = NSLock()
            var events: [BackgroundIpaDownloader.Event] = []
            var semaphore = DispatchSemaphore(value: 0)
            func push(_ e: BackgroundIpaDownloader.Event) {
                lock.lock()
                events.append(e)
                lock.unlock()
                semaphore.signal()
            }
            func reset() {
                lock.lock()
                events.removeAll()
                semaphore = DispatchSemaphore(value: 0)
                lock.unlock()
            }
            func waitUntil(timeout: TimeInterval = 5.0, predicate: ([BackgroundIpaDownloader.Event]) -> Bool) -> [BackgroundIpaDownloader.Event] {
                let deadline = Date().addingTimeInterval(timeout)
                while Date() < deadline {
                    lock.lock()
                    let snapshot = events
                    lock.unlock()
                    if predicate(snapshot) {
                        return snapshot
                    }
                    _ = semaphore.wait(timeout: .now() + 0.05)
                }
                lock.lock()
                defer { lock.unlock() }
                return events
            }
        }
        let collector = EventCollector()
        bgHard.setEventHandler { collector.push($0) }

        // Fail closed when release.sha256 is nil
        bgHard.startDownload(release: nilShaRelease)
        let nilEvents = collector.waitUntil { $0.contains { if case .failed = $0 { return true }; return false } }
        expect(nilEvents.contains { if case .failed = $0 { return true }; return false }, "BackgroundIpaDownloader fails closed when release.sha256 is nil")

        // Fail closed when pending-download.json is missing on didFinishDownloadingTo
        collector.reset()
        let orphanTmp = bgHardDir.appendingPathComponent("orphan.tmp")
        try FileManager.default.createDirectory(at: bgHardDir, withIntermediateDirectories: true)
        try sampleBytes.write(to: orphanTmp)
        let dummySession = URLSession(configuration: .ephemeral)
        let dummyTask = dummySession.downloadTask(with: URL(string: "https://example.com/orphan.ipa")!)
        bgHard.urlSession(dummySession, downloadTask: dummyTask, didFinishDownloadingTo: orphanTmp)
        let orphanEvents = collector.waitUntil { $0.contains { if case .failed = $0 { return true }; return false } }
        expect(orphanEvents.contains { if case .failed = $0 { return true }; return false }, "BackgroundIpaDownloader fails closed when pending metadata is missing")
        expect(!FileManager.default.fileExists(atPath: orphanTmp.path), "BackgroundIpaDownloader deletes file when pending metadata is missing")
        dummySession.invalidateAndCancel()

        // Cancel + immediate restart ignores superseded/cancelled task callbacks and completes new download cleanly
        collector.reset()
        let bgRel = AppReleaseInfo(
            version: "0.0.53",
            tag: "v0.0.53",
            ipaName: "deskpeer-ios-0.0.53-unsigned.ipa",
            ipaUrl: URL(string: "https://example.com/bg53.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        let bgReqCounter = HeaderBox()
        let firstBgStartedBox = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            bgReqCounter.lock.lock()
            bgReqCounter.count += 1
            let n = bgReqCounter.count
            bgReqCounter.lock.unlock()
            if n == 1 {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: sampleBytes.prefix(256))
                firstBgStartedBox.lock.lock()
                firstBgStartedBox.count = 1
                firstBgStartedBox.lock.unlock()
                DispatchQueue.global().asyncAfter(deadline: .now() + 0.15) {
                    client.urlProtocol(proto, didFailWithError: URLError(.cancelled))
                }
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        bgHard.startDownload(release: bgRel)
        for _ in 0..<60 {
            let started = firstBgStartedBox.lock.withLock { firstBgStartedBox.count > 0 }
            if started { break }
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        bgHard.cancelDownload()
        bgHard.startDownload(release: bgRel)
        let restartEvents = collector.waitUntil { evs in
            evs.contains { if case .completed = $0 { return true }; return false }
        }
        let completedURL: URL? = restartEvents.compactMap {
            if case .completed(let u, _) = $0 { return u }
            return nil
        }.first
        expect(completedURL != nil && (try? Data(contentsOf: completedURL!)) == sampleBytes, "BackgroundIpaDownloader cancel + immediate restart completes cleanly without old task interference")
        expect(!restartEvents.contains { if case .failed = $0 { return true }; return false }, "cancelled old task must not emit .failed after restart")

        // Expired resumeData returning HTTP 403 triggers single fresh retry and completes
        let bg403Dir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-bg403-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: bg403Dir) }
        let bg403Config = URLSessionConfiguration.ephemeral
        bg403Config.protocolClasses = [HardeningStubURLProtocol.self]
        let bg403 = BackgroundIpaDownloader(
            sessionIdentifier: "top.syngnat.deskpeer.bg403.\(UUID().uuidString)",
            updatesDirectoryURL: bg403Dir,
            sessionConfiguration: bg403Config
        )
        defer { bg403.invalidate() }
        collector.reset()
        bg403.setEventHandler { collector.push($0) }

        let rel403 = AppReleaseInfo(
            version: "0.0.54",
            tag: "v0.0.54",
            ipaName: "deskpeer-ios-0.0.54-unsigned.ipa",
            ipaUrl: URL(string: "https://example.com/bg54-fresh.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        // Create a real URLSession resumeData blob pointing to an expired URL, then return 403 on resume and 200 on fresh retry.
        let stageCounter = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            stageCounter.lock.lock()
            stageCounter.count += 1
            let n = stageCounter.count
            stageCounter.lock.unlock()
            if n == 1 {
                let resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 200,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "ETag": "\"s3-v1\"",
                        "Accept-Ranges": "bytes",
                        "Content-Length": "\(sampleBytes.count)"
                    ]
                )!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: sampleBytes.prefix(1024))
                DispatchQueue.global().asyncAfter(deadline: .now() + 0.05) {
                    client.urlProtocol(proto, didFailWithError: URLError(.networkConnectionLost))
                }
                return
            }
            if n == 2 {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 403, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/xml"])!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: Data("<Error><Code>AccessDenied</Code></Error>".utf8))
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        bg403.startDownload(release: rel403)
        let firstFailEvents = collector.waitUntil { evs in
            evs.contains { if case .failed = $0 { return true }; return false }
        }
        expect(firstFailEvents.contains { if case .failed = $0 { return true }; return false }, "first drop emits failed")
        if bg403.hasResumeData(for: rel403) {
            collector.reset()
            bg403.startDownload(release: rel403)
            let retry403Events = collector.waitUntil { evs in
                evs.contains { if case .completed = $0 { return true }; return false }
            }
            let file403: URL? = retry403Events.compactMap {
                if case .completed(let u, _) = $0 { return u }
                return nil
            }.first
            expect(file403 != nil && (try? Data(contentsOf: file403!)) == sampleBytes, "BackgroundIpaDownloader auto-retries fresh URL once when saved resumeData hits HTTP 403")
            expect(stageCounter.count == 3, "expected 3 requests (initial drop + 403 resume + fresh 200 retry)")
        } else {
            // Even if ephemeral URLProtocol did not produce OS resumeData, explicitly verify 403 fallback path via a valid synthetic plist.
            let fakeTemp = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-fake-resume-\(UUID().uuidString).tmp")
            try sampleBytes.prefix(512).write(to: fakeTemp)
            defer { try? FileManager.default.removeItem(at: fakeTemp) }
            let plistDict: [String: Any] = [
                "NSURLSessionResumeInfoVersion": 2,
                "NSURLSessionDownloadURL": rel403.ipaUrl.absoluteString,
                "NSURLSessionResumeBytesReceived": 512,
                "NSURLSessionResumeInfoTempFileName": fakeTemp.lastPathComponent,
                "NSURLSessionResumeEntityTag": "\"s3-v1\""
            ]
            let syntheticResume = try PropertyListSerialization.data(fromPropertyList: plistDict, format: .binary, options: 0)
            try bg403.saveResumeDataForTesting(syntheticResume, release: rel403)
            collector.reset()
            bg403.startDownload(release: rel403)
            let retry403Events = collector.waitUntil { evs in
                evs.contains { if case .completed = $0 { return true }; return false }
            }
            let file403: URL? = retry403Events.compactMap {
                if case .completed(let u, _) = $0 { return u }
                return nil
            }.first
            expect(file403 != nil && (try? Data(contentsOf: file403!)) == sampleBytes, "BackgroundIpaDownloader auto-retries fresh URL once when resumeData hits HTTP 403")
            expect(stageCounter.count == 3, "expected 3 requests in synthetic 403 fallback path (drop + 403 resume + fresh 200 retry)")
        }

        // Verify empty string etag == "" still falls back to non-empty lastModified in If-Range
        let emptyEtagDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-emptyetag-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: emptyEtagDir) }
        try FileManager.default.createDirectory(at: emptyEtagDir, withIntermediateDirectories: true)
        let emptyEtagRel = AppReleaseInfo(
            version: "0.0.55",
            tag: "v0.0.55",
            ipaName: "empty-etag.ipa",
            ipaUrl: URL(string: "https://example.com/empty-etag.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        try sampleBytes.prefix(1024).write(to: emptyEtagDir.appendingPathComponent("empty-etag.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(
            url: emptyEtagRel.ipaUrl.absoluteString,
            sha256: sampleSha,
            totalSize: Int64(sampleBytes.count),
            etag: "",
            lastModified: lastModHeader
        )).write(to: emptyEtagDir.appendingPathComponent("empty-etag.ipa.part.meta"))
        let emptyEtagHeaders = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            emptyEtagHeaders.lock.withLock {
                emptyEtagHeaders.ifRanges.append(req.value(forHTTPHeaderField: "If-Range") ?? "")
            }
            let rest = sampleBytes.dropFirst(1024)
            let resp = HTTPURLResponse(
                url: req.url!,
                statusCode: 206,
                httpVersion: "HTTP/1.1",
                headerFields: [
                    "Content-Range": "bytes 1024-\(sampleBytes.count - 1)/\(sampleBytes.count)",
                    "Content-Length": "\(rest.count)"
                ]
            )!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: Data(rest))
            client.urlProtocolDidFinishLoading(proto)
        }
        let emptyEtagURL = try await hardChecker.downloadIpa(emptyEtagRel, updatesDirectory: emptyEtagDir, maxAutoRetries: 0) { _ in }
        let emptyEtagData = try Data(contentsOf: emptyEtagURL)
        expect(emptyEtagData == sampleBytes && emptyEtagHeaders.ifRanges.first == lastModHeader, "empty etag falls back to non-empty Last-Modified in If-Range")

        // 7l. Parallel multi-range IPA download, segmented resume, and progress-resetting retries
        let parPayload: Data = {
            var buf = [UInt8](repeating: 0, count: 256 * 1024)
            for i in 0..<buf.count {
                buf[i] = UInt8((i &* 41 &+ (i / 251) &+ 9) & 0xFF)
            }
            return Data(buf)
        }()
        let parSha = SHA256.hash(data: parPayload).map { String(format: "%02x", $0) }.joined()
        let parDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-par-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: parDir) }
        final class ParallelProbeStats: @unchecked Sendable {
            let lock = NSLock()
            var rangeRequests = 0
            var failMiddle = false
            var resumedBytesServed = 0
            var flakyRequests = 0
        }
        let parStats = ParallelProbeStats()
        HardeningStubURLProtocol.handler = { req, proto, client in
            let rangeHdr = req.value(forHTTPHeaderField: "Range")
            if let rangeHdr, rangeHdr.hasPrefix("bytes=") {
                let spec = String(rangeHdr.dropFirst(6))
                let parts = spec.split(separator: "-", maxSplits: 1, omittingEmptySubsequences: false)
                let start = Int(parts[0]) ?? 0
                let end = (parts.count > 1 && !parts[1].isEmpty) ? (Int(parts[1]) ?? (parPayload.count - 1)) : (parPayload.count - 1)
                let shouldFail = parStats.lock.withLock { () -> Bool in
                    parStats.rangeRequests += 1
                    return parStats.failMiddle && start >= 64 * 1024 && start < 128 * 1024
                }
                if shouldFail {
                    let resp = HTTPURLResponse(url: req.url!, statusCode: 502, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "0"])!
                    client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                    client.urlProtocolDidFinishLoading(proto)
                    return
                }
                let slice = Data(parPayload[start...end])
                parStats.lock.withLock {
                    if !parStats.failMiddle {
                        parStats.resumedBytesServed += slice.count
                    }
                }
                let resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 206,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "Accept-Ranges": "bytes",
                        "ETag": "\"ios-par-v1\"",
                        "Content-Range": "bytes \(start)-\(end)/\(parPayload.count)",
                        "Content-Length": "\(slice.count)"
                    ]
                )!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: slice)
                client.urlProtocolDidFinishLoading(proto)
            } else {
                let resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 200,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "Accept-Ranges": "bytes",
                        "ETag": "\"ios-par-v1\"",
                        "Content-Length": "\(parPayload.count)"
                    ]
                )!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                if parStats.lock.withLock({ parStats.failMiddle }) {
                    client.urlProtocol(proto, didLoad: Data(parPayload.prefix(64 * 1024)))
                    DispatchQueue.global().asyncAfter(deadline: .now() + 0.08) {
                        client.urlProtocol(proto, didLoad: Data(parPayload.dropFirst(64 * 1024)))
                        client.urlProtocolDidFinishLoading(proto)
                    }
                } else {
                    client.urlProtocol(proto, didLoad: parPayload)
                    client.urlProtocolDidFinishLoading(proto)
                }
            }
        }

        let parRel = AppReleaseInfo(
            version: "0.0.57",
            tag: "v0.0.57",
            ipaName: "parallel.ipa",
            ipaUrl: URL(string: "https://example.com/parallel.ipa")!,
            size: Int64(parPayload.count),
            sha256: parSha
        )
        let parFile = try await hardChecker.downloadIpa(
            parRel,
            updatesDirectory: parDir,
            maxAutoRetries: 0,
            concurrency: 4,
            parallelThresholdBytes: 64 * 1024,
            chunkSizeBytes: 64 * 1024
        ) { _ in }
        expect(try Data(contentsOf: parFile) == parPayload, "parallel multi-range IPA matches exact payload and SHA-256")
        expect(parStats.lock.withLock { parStats.rangeRequests } >= 3, "parallel IPA download issued concurrent Range requests")

        // Segmented failure + resume only missing chunks
        let segRel = AppReleaseInfo(
            version: "0.0.57",
            tag: "v0.0.57",
            ipaName: "segmented.ipa",
            ipaUrl: URL(string: "https://example.com/segmented.ipa")!,
            size: Int64(parPayload.count),
            sha256: parSha
        )
        parStats.lock.withLock {
            parStats.failMiddle = true
            parStats.resumedBytesServed = 0
        }
        var segFailed = false
        do {
            _ = try await hardChecker.downloadIpa(
                segRel,
                updatesDirectory: parDir,
                maxAutoRetries: 0,
                concurrency: 4,
                parallelThresholdBytes: 64 * 1024,
                chunkSizeBytes: 64 * 1024
            ) { _ in }
        } catch {
            segFailed = true
        }
        expect(segFailed, "segmented download surfaces error when middle chunk fails with maxAutoRetries=0")
        let segMetaURL = parDir.appendingPathComponent("segmented.ipa.part.meta")
        let segMeta = try? JSONDecoder().decode(AppUpdateChecker.PartMeta.self, from: Data(contentsOf: segMetaURL))
        expect(segMeta?.segmented == true && !(segMeta?.completedRanges ?? []).isEmpty, "segmented failure persists completedRanges metadata")

        parStats.lock.withLock {
            parStats.failMiddle = false
            parStats.resumedBytesServed = 0
        }
        let segResumedFile = try await hardChecker.downloadIpa(
            segRel,
            updatesDirectory: parDir,
            maxAutoRetries: 0,
            concurrency: 4,
            parallelThresholdBytes: 64 * 1024,
            chunkSizeBytes: 64 * 1024
        ) { _ in }
        expect(try Data(contentsOf: segResumedFile) == parPayload, "segmented resume produces exact full IPA")
        expect(parStats.lock.withLock { parStats.resumedBytesServed } < parPayload.count, "segmented resume downloads only missing bytes")

        // Progress-resetting retries survive 5 drops with maxAutoRetries=2
        let flakyPayload: Data = {
            var buf = [UInt8](repeating: 0, count: 440 * 1024)
            for i in 0..<buf.count {
                buf[i] = UInt8((i &* 17 &+ (i / 131) &+ 5) & 0xFF)
            }
            return Data(buf)
        }()
        let flakySha = SHA256.hash(data: flakyPayload).map { String(format: "%02x", $0) }.joined()
        let dropEvery = 80 * 1024
        HardeningStubURLProtocol.handler = { req, proto, client in
            parStats.lock.withLock { parStats.flakyRequests += 1 }
            let start: Int
            if let rng = req.value(forHTTPHeaderField: "Range"), rng.hasPrefix("bytes=") {
                start = Int(rng.dropFirst(6).split(separator: "-", maxSplits: 1).first ?? "0") ?? 0
            } else {
                start = 0
            }
            let end = min(start + dropEvery, flakyPayload.count)
            let slice = Data(flakyPayload[start..<end])
            let resp: HTTPURLResponse
            if start == 0 {
                resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 200,
                    httpVersion: "HTTP/1.1",
                    headerFields: ["ETag": "\"ios-flaky\"", "Content-Length": "\(flakyPayload.count)"]
                )!
            } else {
                resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 206,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "ETag": "\"ios-flaky\"",
                        "Content-Range": "bytes \(start)-\(flakyPayload.count - 1)/\(flakyPayload.count)",
                        "Content-Length": "\(flakyPayload.count - start)"
                    ]
                )!
            }
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: slice)
            if end < flakyPayload.count {
                DispatchQueue.global().asyncAfter(deadline: .now() + 0.02) {
                    client.urlProtocol(proto, didFailWithError: URLError(.networkConnectionLost))
                }
            } else {
                client.urlProtocolDidFinishLoading(proto)
            }
        }
        let flakyRel = AppReleaseInfo(
            version: "0.0.57",
            tag: "v0.0.57",
            ipaName: "flaky.ipa",
            ipaUrl: URL(string: "https://example.com/flaky.ipa")!,
            size: Int64(flakyPayload.count),
            sha256: flakySha
        )
        let flakyFile = try await hardChecker.downloadIpa(
            flakyRel,
            updatesDirectory: parDir,
            maxAutoRetries: 2,
            retryBackoffMs: [5],
            concurrency: 1
        ) { _ in }
        expect(try Data(contentsOf: flakyFile) == flakyPayload, "progress-resetting retries survive 5 mid-stream drops with maxAutoRetries=2")
        expect(parStats.lock.withLock { parStats.flakyRequests } >= 6, "flaky download completed across >= 6 requests")

        let shaFile = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-verify-\(UUID().uuidString).bin")
        defer { try? FileManager.default.removeItem(at: shaFile) }
        try Data("hello".utf8).write(to: shaFile)
        expect(try BackgroundIpaDownloader.verifyFileSha256(at: shaFile, expected: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"), "verifyFileSha256 accepts matching digest")
        expect(!(try BackgroundIpaDownloader.verifyFileSha256(at: shaFile, expected: "0000000000000000000000000000000000000000000000000000000000000000")), "verifyFileSha256 rejects wrong digest")

        expect(
            SignalErrorFormatter.format("target device is offline").contains("未连接到信令服务器"),
            "SignalErrorFormatter translates target device is offline"
        )
        expect(
            SignalErrorFormatter.format("identity is incomplete").contains("重启 DeskPeer 即可自动重建"),
            "SignalErrorFormatter translates identity is incomplete"
        )
        expect(
            SignalErrorFormatter.format("Session security verification failed (DTLS fingerprint mismatch).").contains("请重启本机和目标电脑上的 DeskPeer"),
            "SignalErrorFormatter translates DTLS fingerprint mismatch"
        )
        expect(
            SignalErrorFormatter.format("Remote device authentication expired. Sign in again on the target PC.").contains("请在目标电脑上重新登录"),
            "SignalErrorFormatter translates remote auth expired"
        )
        expect(
            SignalErrorFormatter.format("target device has no encryption key").contains("请重启对方电脑上的 DeskPeer"),
            "SignalErrorFormatter translates missing encryption key"
        )
        expect(SignalErrorFormatter.format(nil) == "信令服务返回错误", "SignalErrorFormatter handles nil")

        let validVerifyId = SecureMessageCrypto.generateIdentity()
        let otherVerifyId = SecureMessageCrypto.generateIdentity()
        expect(SecureMessageCrypto.isValidIdentity(validVerifyId), "isValidIdentity accepts generated identity")
        expect(!SecureMessageCrypto.isValidIdentity(GeneratedIdentity(ed25519Private: "", ed25519Public: "", x25519Private: "", x25519Public: "", createdAt: 0)), "isValidIdentity rejects zero identity")
        expect(!SecureMessageCrypto.isValidIdentity(GeneratedIdentity(ed25519Private: validVerifyId.ed25519Private, ed25519Public: otherVerifyId.ed25519Public, x25519Private: validVerifyId.x25519Private, x25519Public: validVerifyId.x25519Public, createdAt: 0)), "isValidIdentity rejects mismatched public key")
        let brokenVerifyStore = InMemorySecureStore(
            identity: GeneratedIdentity(ed25519Private: "", ed25519Public: "", x25519Private: "", x25519Public: "", createdAt: 0)
        )
        expect(SecureMessageCrypto.isValidIdentity(brokenVerifyStore.loadOrCreateIdentity()), "InMemorySecureStore recovers invalid identity")

        // 8. VideoCodecConfigParser, ResolutionPreset, and SessionMediaPolicy
        let vp9Key = Data([0x83, 0x49, 0x83, 0x42, 0x20, 0x77, 0xF0, 0x43, 0x70, 0x00])
        let parsedVP9 = VideoCodecConfigParser.parseVP9Keyframe(vp9Key)
        expect(parsedVP9?.width == 1920 && parsedVP9?.height == 1080 && parsedVP9?.configBox.count == 12 && parsedVP9?.configAtomName == "vpcC", "parseVP9Keyframe extracts 1920x1080 and vpcC box")
        let vp9Delta = Data([0x87, 0x49, 0x83, 0x42, 0x20, 0x77, 0xF0, 0x43, 0x70, 0x00])
        expect(VideoCodecConfigParser.parseVP9Keyframe(vp9Delta) == nil, "parseVP9Keyframe ignores inter frames")

        let av1Seq = Data([0x0A, 0x07, 0x0A, 0x2E, 0xE7, 0xFD, 0x67, 0xC0, 0x00])
        let parsedAV1 = VideoCodecConfigParser.parseAV1SequenceHeader(av1Seq)
        expect(parsedAV1?.width == 2560 && parsedAV1?.height == 1440 && parsedAV1?.configAtomName == "av1C" && parsedAV1?.configBox.first == 0x81, "parseAV1SequenceHeader extracts 2560x1440 and av1C box")
        let prefixedAV1 = Data([0xFF, 0xEE, 0xDD]) + av1Seq
        expect(VideoCodecConfigParser.parseAV1SequenceHeader(prefixedAV1.dropFirst(3)) == parsedAV1, "parseAV1SequenceHeader handles non-zero startIndex Data slices")
        let prefixedVP9 = Data([0xFF, 0xEE, 0xDD]) + vp9Key
        expect(VideoCodecConfigParser.parseVP9Keyframe(prefixedVP9.dropFirst(3)) == parsedVP9, "parseVP9Keyframe handles non-zero startIndex Data slices")
        let vp9FourK = Data([0x82, 0x49, 0x83, 0x42, 0x20, 0xEF, 0xF0, 0x86, 0xF0, 0x00])
        let parsedFourK = VideoCodecConfigParser.parseVP9Keyframe(vp9FourK)
        expect(parsedFourK?.width == 3840 && parsedFourK?.height == 2160 && parsedFourK?.configBox[5] == 51 && parsedFourK?.configBox[7] == 6 && parsedFourK?.configBox[8] == 6 && parsedFourK?.configBox[9] == 6, "parseVP9Keyframe maps 4K level 51 and BT.601 CICP")

        var prof2Bits = [Int]()
        func appendSeqBits(_ val: Int, _ count: Int) {
            for shift in stride(from: count - 1, through: 0, by: -1) {
                prof2Bits.append((val >> shift) & 1)
            }
        }
        appendSeqBits(2, 3)
        appendSeqBits(1, 1)
        appendSeqBits(1, 1)
        appendSeqBits(0, 5)
        appendSeqBits(7, 4)
        appendSeqBits(7, 4)
        appendSeqBits(127, 8)
        appendSeqBits(127, 8)
        appendSeqBits(0, 3)
        appendSeqBits(0, 3)
        appendSeqBits(1, 1)
        appendSeqBits(0, 1)
        appendSeqBits(0, 1)
        appendSeqBits(0, 1)
        appendSeqBits(0, 1)
        while prof2Bits.count % 8 != 0 { prof2Bits.append(0) }
        var prof2Payload = Data()
        for idx in stride(from: 0, to: prof2Bits.count, by: 8) {
            var b: UInt8 = 0
            for j in 0..<8 { b = (b << 1) | UInt8(prof2Bits[idx + j]) }
            prof2Payload.append(b)
        }
        let prof2OBU = Data([0x0A, UInt8(prof2Payload.count)]) + prof2Payload
        let parsedProf2 = VideoCodecConfigParser.parseAV1SequenceHeader(prof2OBU)
        expect(parsedProf2?.width == 128 && parsedProf2?.height == 128 && parsedProf2?.configBox[2] == 0x48, "parseAV1SequenceHeader handles Profile 2 10-bit defaults")

        let p720 = ResolutionPreset.p720.targetDimensions(monitorWidth: 2560, monitorHeight: 1440)
        expect(p720.width == 1280 && p720.height == 720, "ResolutionPreset.p720 scales 1440p cleanly")
        let p1080 = ResolutionPreset.p1080.targetDimensions(monitorWidth: 3840, monitorHeight: 2160)
        expect(p1080.width == 1920 && p1080.height == 1080, "ResolutionPreset.p1080 scales 4K cleanly")
        let p1440 = ResolutionPreset.p1440.targetDimensions(monitorWidth: 3840, monitorHeight: 2160)
        expect(p1440.width == 2560 && p1440.height == 1440, "ResolutionPreset.p1440 scales 4K to 2K cleanly")
        let p2160 = ResolutionPreset.p2160.targetDimensions(monitorWidth: 3840, monitorHeight: 2160)
        expect(p2160.width == 3840 && p2160.height == 2160, "ResolutionPreset.p2160 preserves 4K cleanly")
        let p2160Clamped = ResolutionPreset.p2160.targetDimensions(monitorWidth: 1920, monitorHeight: 1080)
        expect(p2160Clamped.width == 1920 && p2160Clamped.height == 1080, "ResolutionPreset.p2160 clamps safely to 1080p monitor")
        expect(!SessionMediaPolicy.shouldApplyPolicyFps(videoFrameSeen: true, currentFps: 19), "SessionMediaPolicy preserves measured FPS after first frame")
        expect(SessionMediaPolicy.shouldApplyPolicyFps(videoFrameSeen: false, currentFps: nil), "SessionMediaPolicy accepts initial policy FPS before first frame")

        expect(ApiClient.parseCloudflareRayPop("a64218703bd29afc-AMS") == "AMS", "parseCloudflareRayPop extracts AMS")
        expect(ApiClient.parseCloudflareRayPop(" a640c9507c4c66a2-hkg ") == "HKG", "parseCloudflareRayPop uppercases POP")
        expect(ApiClient.parseCloudflareRayPop("abc-123") == nil, "parseCloudflareRayPop rejects digits")
        let coldPing = HealthPingResult(rttMs: 900, edgePop: "AMS")
        let warmPing = ApiClient.selectWarmPingResult(
            first: coldPing,
            warmSamples: [HealthPingResult(rttMs: 310, edgePop: "AMS"), HealthPingResult(rttMs: 220, edgePop: "HKG")]
        )
        expect(warmPing == HealthPingResult(rttMs: 220, edgePop: "HKG"), "selectWarmPingResult picks min warm sample and POP")
        expect(ApiClient.formatRttBadge(rttMs: 220, edgePop: nil) == "220 ms", "formatRttBadge without POP")
        expect(ApiClient.formatRttBadge(rttMs: 220, edgePop: "HKG") == "220 ms · HKG", "formatRttBadge with POP")

        let dualStun = NatProbe.resolveStunPair(iceUrls: ["stun:43.139.148.5:3478", "stun:23.132.252.108:3478"])
        expect(dualStun?.primary.host == "43.139.148.5" && dualStun?.secondary.host == "23.132.252.108", "NatProbe dual-host resolveStunPair")
        let repairedUrls = NatProbe.repairFakeIceUrls(["stun:stun.syngnat.top:3478", "turn:turn.syngnat.top:3478?transport=udp"]) { host in
            host.lowercased() == "turn.syngnat.top" ? ["198.18.0.5"] : ["23.132.252.108"]
        }
        expect(repairedUrls[1] == "turn:23.132.252.108:3478?transport=udp", "NatProbe repairs Fake-IP TURN URL")
        let waves = PeerNatPunchPlanner.planSequentialSrflxCandidates(
            peerNatType: NatProbeResult.typeSymmetricSequential,
            peerNatPortStep: 2,
            candidateSdp: "candidate:2 1 udp 1686052607 203.0.113.10 40000 typ srflx raddr 192.168.1.5 rport 51000"
        )
        expect(waves.count == 2 && waves[0].count == 12, "PeerNatPunchPlanner sequential waves")
        expect(
            PeerNatPunchPlanner.formatP2PDiagnosticSuffix(localNat: "symmetric-random", peerNat: "cone", localSrflx: 1, remoteSrflx: 1)
                == " [NAT: local=symmetric-random, remote=cone; srflx: local=1, remote=1]",
            "PeerNatPunchPlanner diagnostic suffix"
        )
        let videoCfgMsg = ControlMessage(
            type: "video.settings",
            video: VideoSettings(
                fps: 60, width: 1920, height: 1080, codec: "vp9", maxBitrateKbps: 24_000,
                hideRemoteCursor: true, forceHideRemoteCursor: true
            )
        )
        let videoCfgData = try Wire.encoder.encode(videoCfgMsg)
        let videoCfgJson = String(data: videoCfgData, encoding: .utf8) ?? ""
        expect(videoCfgJson.contains("\"max_bitrate_kbps\":24000"), "VideoSettings encodes max_bitrate_kbps")
        expect(videoCfgJson.contains("\"hide_remote_cursor\":true") && videoCfgJson.contains("\"force_hide_remote_cursor\":true"), "VideoSettings encodes remote cursor hide flags")
        let videoCfgDecoded = try Wire.decoder.decode(ControlMessage.self, from: videoCfgData)
        expect(videoCfgDecoded.video?.maxBitrateKbps == 24_000, "VideoSettings decodes max_bitrate_kbps")
        expect(videoCfgDecoded.video?.hideRemoteCursor == true && videoCfgDecoded.video?.forceHideRemoteCursor == true, "VideoSettings decodes remote cursor hide flags")

        let globalV6Host = "candidate:10 1 udp 2122194687 240e:3b0:1234::1 50000 typ host"
        let ipv4Host = "candidate:12 1 udp 2122260223 192.168.1.142 50002 typ host"
        let globalV6Srflx = "candidate:13 1 udp 1685987071 2409:8a00:1::5 50003 typ srflx raddr :: rport 0"
        let ipv4Srflx = "candidate:14 1 udp 1686052607 14.216.58.66 12452 typ srflx raddr 192.168.1.142 rport 50002"
        let ipv4TcpHost = "candidate:15 1 tcp 2128609279 192.168.1.142 50004 typ host tcptype active"
        let ipv6TcpHost = "candidate:16 1 tcp 2128609279 240e:3b0:1234::1 50005 typ host tcptype active"
        let mdnsHost = "candidate:17 1 udp 2122260223 abcdef01-2345.local 50006 typ host"
        expect(VideoCodecNegotiation.isIceCandidateAllowed(globalV6Host, forceTurn: false), "allow global unicast IPv6 host")
        expect(VideoCodecNegotiation.isIceCandidateAllowed("candidate:18 1 udp 2122194687 240e:3b0::1%en0 50007 typ host", forceTurn: false), "allow zoned global IPv6")
        for bad in [
            "candidate:20 1 udp 2122 2001:0::1 50000 typ host",
            "candidate:21 1 udp 2122 fdfe:dcba::1 50000 typ host",
            "candidate:22 1 udp 2122 fe80::1%en0 50000 typ host",
            "candidate:23 1 udp 2122 fd00::1%utun0 50000 typ host",
            "candidate:24 1 udp 2122 ::1%lo0 50000 typ host",
            "candidate:25 1 udp 2122 2001:2::1 50000 typ host",
            "candidate:26 1 udp 2122 2001:10::1 50000 typ host",
            "candidate:27 1 udp 2122 2001:20::1 50000 typ host",
            "candidate:28 1 udp 2122 2001:db8::1 50000 typ host",
            "candidate:29 1 udp 2122 3fff::1 50000 typ host",
            "candidate:30 1 udp 2122 ::ffff:192.168.1.10 50000 typ host",
        ] {
            expect(!VideoCodecNegotiation.isIceCandidateAllowed(bad, forceTurn: false), "reject disallowed IPv6 \(bad)")
        }
        expect(!IceIpv6Policy.isIpv4Literal("abcdef01-2345.local"), "reject .local as IPv4 literal")
        expect(IceIpv6Policy.prioritizeIceCandidateSdp(mdnsHost) == mdnsHost, "preserve mDNS .local candidate")
        expect(IceIpv6Policy.prioritizeIceCandidateSdp(ipv6TcpHost) == ipv6TcpHost, "preserve TCP IPv6 host")
        func candPrio(_ cand: String) -> UInt32 {
            UInt32(cand.split(whereSeparator: { $0.isWhitespace })[3]) ?? 0
        }
        let v6HostPrio = candPrio(IceIpv6Policy.prioritizeIceCandidateSdp(globalV6Host))
        let v6SrflxPrio = candPrio(IceIpv6Policy.prioritizeIceCandidateSdp(globalV6Srflx))
        let v4HostPrio = candPrio(IceIpv6Policy.prioritizeIceCandidateSdp(ipv4Host))
        let v4SrflxPrio = candPrio(ipv4Srflx)
        let v4TcpPrio = candPrio(IceIpv6Policy.prioritizeIceCandidateSdp(ipv4TcpHost))
        let rfcPrflxPrio: UInt32 = (110 << 24) | (65535 << 8) | 255
        expect(v6HostPrio > v6SrflxPrio && v6SrflxPrio > v4HostPrio && v4HostPrio > rfcPrflxPrio && v4HostPrio > v4SrflxPrio && v4TcpPrio < v4SrflxPrio, "strict IPv6-first priority hierarchy")

        for eol in ["\r\n", "\n"] {
            let sampleSdp = [
                "v=0",
                "a=fingerprint:sha-256 AA:BB:CC",
                "a=\(ipv4Host)",
                "a=\(globalV6Host)",
                "a=candidate:31 1 udp 2122260223 fe80::1%en0 50010 typ host",
                "a=candidate:32 1 udp 2122260223 2001:db8::1 50011 typ host",
                "a=candidate:33 1 udp 41885439 23.132.252.108 50012 typ relay",
                "a=end-of-candidates",
            ].joined(separator: eol) + eol
            let filteredP2P = IceIpv6Policy.prioritizeAndFilterSdp(sdp: sampleSdp, forceRelay: false, p2pOnly: true)
            expect(filteredP2P.contains("a=fingerprint:sha-256 AA:BB:CC\(eol)"), "prioritizeAndFilterSdp preserves fingerprint and line ending")
            expect(!filteredP2P.contains("fe80::1%en0") && !filteredP2P.contains("2001:db8::1") && !filteredP2P.contains("typ relay"), "prioritizeAndFilterSdp drops disallowed embedded candidates")
            if eol == "\n" {
                expect(!filteredP2P.contains("\r\n"), "LF SDP stays LF")
            } else {
                expect(!filteredP2P.replacingOccurrences(of: "\r\n", with: "").contains("\n"), "CRLF SDP stays CRLF")
            }
            let filteredRelay = IceIpv6Policy.prioritizeAndFilterSdp(sdp: sampleSdp, forceRelay: true, p2pOnly: false)
            expect(filteredRelay.contains("typ relay") && !filteredRelay.contains("192.168.1.142"), "forceRelay keeps only relay embedded candidates")
        }

        // NatProbe Multi-IP CGNAT single-IP protection + :3479 fallback updating pAddr + gen safety
        let makeXorResp: @Sendable ([UInt8], [UInt8], Int) -> [UInt8] = { txId, ip4, port in
            let cookie: UInt32 = 0x2112_A442
            var pkt = [UInt8](repeating: 0, count: 32)
            pkt[0] = 0x01; pkt[1] = 0x01; pkt[3] = 0x0c
            pkt[4] = 0x21; pkt[5] = 0x12; pkt[6] = 0xa4; pkt[7] = 0x42
            for i in 0..<12 { pkt[8 + i] = txId[i] }
            pkt[21] = 0x20; pkt[23] = 0x08; pkt[25] = 0x01
            let xPort = UInt16(port) ^ UInt16((cookie >> 16) & 0xffff)
            pkt[26] = UInt8((xPort >> 8) & 0xff); pkt[27] = UInt8(xPort & 0xff)
            pkt[28] = ip4[0] ^ 0x21; pkt[29] = ip4[1] ^ 0x12; pkt[30] = ip4[2] ^ 0xa4; pkt[31] = ip4[3] ^ 0x42
            return pkt
        }
        let startLoopbackStun: @Sendable (Int, @escaping @Sendable (UInt16) -> ([UInt8], Int)) -> (fd: Int32, port: Int)? = { fixedPort, responder in
            let fd = Darwin.socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP)
            guard fd >= 0 else { return nil }
            var sa = sockaddr_in()
            sa.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
            sa.sin_family = sa_family_t(AF_INET)
            sa.sin_addr.s_addr = inet_addr("127.0.0.1")
            sa.sin_port = UInt16(fixedPort).bigEndian
            let bound = withUnsafePointer(to: &sa) { ptr in
                ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    Darwin.bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
                }
            }
            if bound != 0 {
                Darwin.close(fd)
                return nil
            }
            var len = socklen_t(MemoryLayout<sockaddr_in>.size)
            _ = withUnsafeMutablePointer(to: &sa) { ptr in
                ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    Darwin.getsockname(fd, $0, &len)
                }
            }
            let actualPort = Int(UInt16(bigEndian: sa.sin_port))
            DispatchQueue.global(qos: .userInitiated).async {
                var buf = [UInt8](repeating: 0, count: 512)
                var src = sockaddr_in()
                while true {
                    var srcLen = socklen_t(MemoryLayout<sockaddr_in>.size)
                    let n = buf.withUnsafeMutableBytes { raw in
                        withUnsafeMutablePointer(to: &src) { sPtr in
                            sPtr.withMemoryRebound(to: sockaddr.self, capacity: 1) { saPtr in
                                Darwin.recvfrom(fd, raw.baseAddress, raw.count, 0, saPtr, &srcLen)
                            }
                        }
                    }
                    if n <= 0 { break }
                    guard n >= 20 else { continue }
                    let (ip4, mappedPort) = responder(UInt16(bigEndian: src.sin_port))
                    let resp = makeXorResp(Array(buf[8..<20]), ip4, mappedPort)
                    _ = resp.withUnsafeBytes { raw in
                        withUnsafePointer(to: &src) { sPtr in
                            sPtr.withMemoryRebound(to: sockaddr.self, capacity: 1) { saPtr in
                                Darwin.sendto(fd, raw.baseAddress, resp.count, 0, saPtr, srcLen)
                            }
                        }
                    }
                }
            }
            return (fd, actualPort)
        }

        if let m1 = startLoopbackStun(0, { _ in ([198, 51, 100, 10], 41000) }),
           let m2 = startLoopbackStun(0, { _ in ([203, 0, 113, 99], 52000) }),
           let mfb = startLoopbackStun(0, { _ in ([198, 51, 100, 10], 41000) }) {
            defer { Darwin.close(m1.fd); Darwin.close(m2.fd); Darwin.close(mfb.fd) }
            let multiRes = NatProbe.probeEndpoints(
                primary: StunEndpoint(host: "127.0.0.1", port: m1.port),
                secondary: StunEndpoint(host: "127.0.0.1", port: m2.port),
                timeoutMs: 1200,
                fallbackEndpoints: [StunEndpoint(host: "127.0.0.1", port: mfb.port)]
            )
            expect(multiRes.type == NatProbeResult.typeSymmetricRandom && multiRes.isMultiIp, "same-IP Multi-IP CGNAT not erased by fallback")
        } else {
            expect(false, "failed to start loopback mock STUN servers")
        }

        // Verify :3478 -> :3479 primary fallback updates pAddr so Symmetric NAT is not misclassified as Cone.
        var silentFd: Int32 = -1
        var silentP = 0
        var altServer: (fd: Int32, port: Int)?
        final class FirstPortBox: @unchecked Sendable {
            private let lock = NSLock()
            private var first: UInt16 = 0
            func recordAndCheck(_ p: UInt16) -> Bool {
                lock.withLock {
                    if first == 0 { first = p }
                    return first == p
                }
            }
        }
        let firstPortBox = FirstPortBox()
        for _ in 0..<64 {
            let fd = Darwin.socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP)
            guard fd >= 0 else { continue }
            var sa = sockaddr_in()
            sa.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
            sa.sin_family = sa_family_t(AF_INET)
            sa.sin_addr.s_addr = inet_addr("127.0.0.1")
            sa.sin_port = 0
            let b = withUnsafePointer(to: &sa) { ptr in
                ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    Darwin.bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
                }
            }
            if b != 0 { Darwin.close(fd); continue }
            var len = socklen_t(MemoryLayout<sockaddr_in>.size)
            _ = withUnsafeMutablePointer(to: &sa) { ptr in
                ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    Darwin.getsockname(fd, $0, &len)
                }
            }
            let p = Int(UInt16(bigEndian: sa.sin_port))
            if p < 65535, let alt = startLoopbackStun(p + 1, { srcPort in
                if firstPortBox.recordAndCheck(srcPort) {
                    return ([198, 51, 100, 81], 45000)
                }
                return ([198, 51, 100, 81], 45004)
            }) {
                silentFd = fd
                silentP = p
                altServer = alt
                break
            }
            Darwin.close(fd)
        }
        if let alt = altServer, let fb2 = startLoopbackStun(0, { _ in ([198, 51, 100, 81], 45002) }) {
            defer { Darwin.close(silentFd); Darwin.close(alt.fd); Darwin.close(fb2.fd) }
            let altRes = NatProbe.probeEndpoints(
                primary: StunEndpoint(host: "127.0.0.1", port: silentP),
                secondary: StunEndpoint(host: "127.0.0.1", port: alt.port),
                timeoutMs: 2200,
                fallbackEndpoints: [StunEndpoint(host: "127.0.0.1", port: fb2.port)],
                primaryFallbackPort: silentP
            )
            expect(altRes.type == NatProbeResult.typeSymmetricSequential && altRes.portStep == 2, "primary alt-port fallback updates pAddr for Symmetric NAT")
        } else {
            if silentFd >= 0 { Darwin.close(silentFd) }
            expect(false, "failed to allocate consecutive loopback ports for iOS NatProbe test")
        }

        // Verify generation counter & deduplication in NatProbe.probeCached.
        final class CounterBox: @unchecked Sendable {
            private let lock = NSLock()
            private var n = 0
            func next() -> Int { lock.withLock { n += 1; return n } }
            func total() -> Int { lock.withLock { n } }
        }
        final class AsyncGate: @unchecked Sendable {
            private let lock = NSLock()
            private var fired = false
            private var waiters: [CheckedContinuation<Void, Never>] = []
            func open() {
                let pending: [CheckedContinuation<Void, Never>] = lock.withLock {
                    guard !fired else { return [] }
                    fired = true
                    let copy = waiters
                    waiters.removeAll()
                    return copy
                }
                for w in pending { w.resume() }
            }
            func wait() async {
                await withCheckedContinuation { cont in
                    let already: Bool = lock.withLock {
                        if fired { return true }
                        waiters.append(cont)
                        return false
                    }
                    if already { cont.resume() }
                }
            }
        }
        let genStarted = AsyncGate()
        let genRelease = DispatchSemaphore(value: 0)
        let counter = CounterBox()
        let testProber = NatProbe { _, _, _ in
            if counter.next() == 1 {
                genStarted.open()
                _ = genRelease.wait(timeout: .now() + .seconds(2))
                return NatProbeResult(type: NatProbeResult.typeSymmetricRandom, publicIp: "198.51.100.10")
            }
            return NatProbeResult(type: NatProbeResult.typeCone, publicIp: "198.51.100.20")
        }
        let t1 = Task.detached { await testProber.probeCached(iceUrls: ["stun:127.0.0.1:3478"], timeoutMs: 1500) }
        await genStarted.wait()
        let t2 = Task.detached { await testProber.probeCached(iceUrls: ["stun:127.0.0.1:3478"], timeoutMs: 1500) }
        try? await Task.sleep(nanoseconds: 30_000_000)
        expect(counter.total() == 1, "concurrent probeCached calls deduplicate into one inflight probe")
        testProber.invalidate()
        let freshRes = await testProber.probeCached(iceUrls: ["stun:127.0.0.1:3478"], timeoutMs: 1500)
        expect(freshRes.type == NatProbeResult.typeCone && freshRes.publicIp == "198.51.100.20", "post-invalidate probe refreshes cleanly")
        genRelease.signal()
        _ = await t1.value
        _ = await t2.value
        let cachedAfterStale = await testProber.probeCached(iceUrls: ["stun:127.0.0.1:3478"], timeoutMs: 1500)
        expect(cachedAfterStale.type == NatProbeResult.typeCone && cachedAfterStale.publicIp == "198.51.100.20", "stale inflight did not overwrite cache after invalidate")
        expect(counter.total() == 2, "stale completion did not trigger extra probe")
        expect(!NatProbe.localIPFingerprint().contains(":"), "localIPFingerprint excludes IPv6")

        // Encoder speed wire parsing, omitempty JSON, store persistence, and single-leg TURN remote filtering
        do {
            expect(EncoderSpeed.fromWire(nil) == .auto, "nil encoder speed normalizes to auto")
            expect(EncoderSpeed.fromWire("auto") == .auto, "auto encoder speed normalizes to auto")
            expect(EncoderSpeed.fromWire("unknown") == .auto, "unknown encoder speed normalizes to auto")
            expect(EncoderSpeed.fromWire(" quality ") == .quality, "quality encoder speed parses")
            expect(EncoderSpeed.fromWire("BALANCED") == .balanced, "balanced encoder speed parses")
            expect(EncoderSpeed.fromWire("fast") == .fast, "fast encoder speed parses")
            expect(EncoderSpeed.fromWireActive("auto") == nil, "auto active level is nil")
            expect(EncoderSpeed.fromWireActive("quality") == .quality, "active quality parses")

            let autoSettings = VideoSettings(fps: 60, width: 1920, height: 1080, codec: "auto", encoderSpeed: EncoderSpeed.auto.wireValue)
            let autoJSON = String(data: try Wire.encoder.encode(autoSettings), encoding: .utf8) ?? ""
            expect(!autoJSON.contains("encoder_speed"), "auto encoder_speed is omitted on wire")

            let manualSettings = VideoSettings(fps: 60, width: 1920, height: 1080, codec: "av1", encoderSpeed: EncoderSpeed.quality.wireValue)
            let manualJSON = String(data: try Wire.encoder.encode(manualSettings), encoding: .utf8) ?? ""
            expect(manualJSON.contains("\"encoder_speed\":\"quality\""), "manual encoder_speed encodes")

            let legacyStatus = try Wire.decoder.decode(
                ControlMessage.self,
                from: Data(#"{"type":"video.status","codec":"av1","video":{"fps":60,"width":1920,"height":1080,"codec":"av1"}}"#.utf8)
            )
            expect(legacyStatus.video?.encoderSpeedActive == nil, "legacy video.status without encoder_speed_active decodes")

            let activeStatus = try Wire.decoder.decode(
                ControlMessage.self,
                from: Data(#"{"type":"video.status","codec":"av1","video":{"fps":60,"width":1920,"height":1080,"codec":"av1","encoder_speed_active":"balanced"}}"#.utf8)
            )
            expect(EncoderSpeed.fromWireActive(activeStatus.video?.encoderSpeedActive) == .balanced, "video.status encoder_speed_active decodes")

            let memStore = InMemorySecureStore()
            expect(memStore.encoderSpeed() == "", "default stored encoderSpeed is empty (auto)")
            memStore.setEncoderSpeed("quality")
            expect(memStore.encoderSpeed() == "quality", "stored encoderSpeed persists")

            let remoteSrflx = "candidate:1 1 udp 1686052607 14.216.58.66 21287 typ srflx raddr 192.168.1.10 rport 50000"
            let remoteRelay = "candidate:2 1 udp 41885439 43.139.148.5 49500 typ relay"
            let fakeIp = "candidate:3 1 udp 2122260223 198.18.0.5 50000 typ host"
            expect(VideoCodecNegotiation.isRemoteIceCandidateAllowed(remoteSrflx, forceTurn: true), "single-leg TURN allows remote srflx")
            expect(VideoCodecNegotiation.isRemoteIceCandidateAllowed(remoteRelay, forceTurn: true), "single-leg TURN allows remote relay")
            expect(!VideoCodecNegotiation.isRemoteIceCandidateAllowed(fakeIp, forceTurn: true), "single-leg TURN blocks Fake-IP")
            expect(!VideoCodecNegotiation.isIceCandidateAllowed(remoteSrflx, forceTurn: true), "local TURN filter still rejects non-relay")
            expect(!VideoCodecNegotiation.isRemoteIceCandidateAllowed(remoteRelay, forceTurn: false), "P2P remote filter rejects relay")

            let answerSdp = "v=0\r\na=\(remoteSrflx)\r\na=\(remoteRelay)\r\na=\(fakeIp)\r\n"
            let remoteFiltered = IceIpv6Policy.prioritizeAndFilterRemoteSdp(sdp: answerSdp, p2pOnly: false)
            expect(remoteFiltered.contains("14.216.58.66") && remoteFiltered.contains("43.139.148.5") && !remoteFiltered.contains("198.18.0.5"), "remote SDP in TURN keeps srflx + relay and drops Fake-IP")
            let localFiltered = IceIpv6Policy.prioritizeAndFilterSdp(sdp: answerSdp, forceRelay: true, p2pOnly: false)
            expect(!localFiltered.contains("14.216.58.66") && localFiltered.contains("43.139.148.5"), "local SDP in TURN keeps only relay")
        }

        // Multi-TURN node models, selection, fallback, fake-IP repair, and SecureStore persistence
        do {
            // 1. IceCredentials decoding with and without turn_nodes
            let multiIceJson = Data(#"""
            {
              "urls": [
                "stun:43.139.148.5:3478",
                "stun:129.204.155.85:3478",
                "turn:43.139.148.5:3478?transport=udp",
                "turn:43.139.148.5:3478?transport=tcp",
                "turn:129.204.155.85:3478?transport=udp",
                "turn:129.204.155.85:3478?transport=tcp"
              ],
              "username": "u1",
              "credential": "p1",
              "expires_at": 1800000000,
              "turn_nodes": [
                {"host": "43.139.148.5", "label": " 广州 1 ", "urls": ["turn:43.139.148.5:3478?transport=udp", "turn:43.139.148.5:3478?transport=tcp"]},
                {"host": "129.204.155.85", "label": "广州 MH", "urls": ["turn:129.204.155.85:3478?transport=udp", "turn:129.204.155.85:3478?transport=tcp"]}
              ]
            }
            """#.utf8)
            let decodedMultiIce = try Wire.decoder.decode(IceCredentials.self, from: multiIceJson)
            expect(decodedMultiIce.turnNodes?.count == 2, "IceCredentials decodes turn_nodes")
            expect(decodedMultiIce.turnNodes?.first?.displayName == "广州 1", "TurnNodeInfo trims displayName")

            let minimalNode = try Wire.decoder.decode(TurnNodeInfo.self, from: Data(#"{"host":"10.0.0.1"}"#.utf8))
            expect(minimalNode.host == "10.0.0.1" && minimalNode.label == nil && minimalNode.urls.isEmpty && minimalNode.displayName == "10.0.0.1", "TurnNodeInfo decodeIfPresent defaults label nil and urls empty")

            let legacyIceJson = Data(#"""
            {
              "urls": [
                "stun:43.139.148.5:3478",
                "turn:43.139.148.5:3478?transport=udp",
                "turn:43.139.148.5:3478?transport=tcp",
                "turns:TURN.EXAMPLE.COM:5349?transport=tcp"
              ],
              "username": "u1",
              "credential": "p1"
            }
            """#.utf8)
            let decodedLegacyIce = try Wire.decoder.decode(IceCredentials.self, from: legacyIceJson)
            expect(decodedLegacyIce.turnNodes == nil, "legacy IceCredentials decodes without turn_nodes")

            // 2. SessionRequestPayload turn_host encode/decode & omitempty
            let turnReq = SessionRequestPayload(
                mode: Wire.modeTrusted,
                capabilities: ["screen"],
                transport: "turn",
                turnHost: "129.204.155.85"
            )
            let turnReqData = try Wire.encoder.encode(turnReq)
            let turnReqStr = String(data: turnReqData, encoding: .utf8) ?? ""
            expect(turnReqStr.contains("\"turn_host\":\"129.204.155.85\""), "SessionRequestPayload encodes turn_host")
            let decodedTurnReq = try Wire.decoder.decode(SessionRequestPayload.self, from: turnReqData)
            expect(decodedTurnReq.turnHost == "129.204.155.85", "SessionRequestPayload decodes turn_host")
            let noTurnReqData = try Wire.encoder.encode(SessionRequestPayload(mode: Wire.modeTrusted, capabilities: ["screen"], transport: "p2p"))
            let noTurnReqStr = String(data: noTurnReqData, encoding: .utf8) ?? ""
            expect(!noTurnReqStr.contains("turn_host"), "SessionRequestPayload omits nil turn_host")
            let legacyReq = try Wire.decoder.decode(SessionRequestPayload.self, from: Data(#"{"mode":"trusted","capabilities":["screen"]}"#.utf8))
            expect(legacyReq.turnHost == nil, "SessionRequestPayload decodes legacy payload without turn_host")

            // 3. normalizeHost & extractNodes
            expect(TurnNodeSelector.normalizeHost(" [2001:DB8::1] ") == "2001:db8::1", "normalizeHost trims brackets and lowercases")
            expect(TurnNodeSelector.normalizeHost("invalid host/path") == "", "normalizeHost rejects invalid host")
            expect(TurnNodeSelector.normalizeHost("user@host") == "", "normalizeHost rejects @")

            let legacyNodes = TurnNodeSelector.extractNodes(from: decodedLegacyIce)
            expect(legacyNodes.count == 2 && legacyNodes[0].host == "43.139.148.5" && legacyNodes[0].urls.count == 2 && legacyNodes[1].host == "turn.example.com" && legacyNodes[1].urls.count == 1, "extractNodes groups legacy URLs by lowercase host in insertion order")

            let structuredNodes = TurnNodeSelector.extractNodes(from: decodedMultiIce)
            expect(structuredNodes.count == 2 && structuredNodes[0].displayName == "广州 1" && structuredNodes[1].displayName == "广州 MH", "extractNodes preserves structured turn_nodes labels")

            // 4. probeEndpoints
            let eps = TurnNodeSelector.probeEndpoints(for: structuredNodes[0])
            expect(eps.udp?.0 == "43.139.148.5" && eps.udp?.1 == 3478 && eps.tcp?.0 == "43.139.148.5" && eps.tcp?.1 == 3478, "probeEndpoints extracts udp and tcp")
            let udpOnlyEps = TurnNodeSelector.probeEndpoints(for: TurnNodeInfo(host: "43.139.148.5", urls: ["turn:43.139.148.5:3478?transport=udp"]))
            expect(udpOnlyEps.udp?.1 == 3478 && udpOnlyEps.tcp?.0 == "43.139.148.5" && udpOnlyEps.tcp?.1 == 3478, "probeEndpoints falls back tcp to udp endpoint")
            let turnsEps = TurnNodeSelector.probeEndpoints(for: TurnNodeInfo(host: "turn.example.com", urls: ["turns:turn.example.com"]))
            expect(turnsEps.udp == nil && turnsEps.tcp?.0 == "turn.example.com" && turnsEps.tcp?.1 == 5349, "probeEndpoints handles default turns port 5349/tcp")

            // 5. selectCredentials: auto, tiebreak, manual pin, stale fallback, unreachable fallback
            let probes = [
                TurnNodeProbeResult(host: "43.139.148.5", reachable: true, rttMs: 35, transport: "udp"),
                TurnNodeProbeResult(host: "129.204.155.85", reachable: true, rttMs: 9, transport: "udp"),
            ]
            let (autoCreds, autoHost) = TurnNodeSelector.selectCredentials(decodedMultiIce, preferredHost: "", probes: probes)
            expect(
                autoHost == "129.204.155.85" &&
                autoCreds.urls == [
                    "stun:43.139.148.5:3478",
                    "stun:129.204.155.85:3478",
                    "turn:129.204.155.85:3478?transport=udp",
                    "turn:129.204.155.85:3478?transport=tcp",
                ] &&
                autoCreds.turnNodes?.count == 1 &&
                autoCreds.turnNodes?.first?.host == "129.204.155.85",
                "Auto selects lowest-RTT reachable node and preserves STUN URLs"
            )

            // Equal RTT tiebreak: UDP beats TCP
            let tieUdpVsTcp = [
                TurnNodeProbeResult(host: "43.139.148.5", reachable: true, rttMs: 15, transport: "tcp"),
                TurnNodeProbeResult(host: "129.204.155.85", reachable: true, rttMs: 15, transport: "udp"),
            ]
            let (_, udpWinner) = TurnNodeSelector.selectCredentials(decodedMultiIce, preferredHost: "", probes: tieUdpVsTcp)
            expect(udpWinner == "129.204.155.85", "Auto prefers UDP over TCP on equal RTT")

            // Equal RTT + same transport tiebreak: configured node order wins
            let tieOrder = [
                TurnNodeProbeResult(host: "129.204.155.85", reachable: true, rttMs: 15, transport: "udp"),
                TurnNodeProbeResult(host: "43.139.148.5", reachable: true, rttMs: 15, transport: "udp"),
            ]
            let (_, orderWinner) = TurnNodeSelector.selectCredentials(decodedMultiIce, preferredHost: "", probes: tieOrder)
            expect(orderWinner == "43.139.148.5", "Auto tiebreaks equal RTT + transport by configured order")

            // Manual pin overrides faster node
            let (manualCreds, manualHost) = TurnNodeSelector.selectCredentials(decodedMultiIce, preferredHost: " 43.139.148.5 ", probes: probes)
            expect(
                manualHost == "43.139.148.5" &&
                manualCreds.urls.contains("turn:43.139.148.5:3478?transport=udp") &&
                !manualCreds.urls.contains("turn:129.204.155.85:3478?transport=udp"),
                "Manual mode pins requested host even if slower"
            )

            // Stale manual host falls back to best probed Auto node
            let (staleCreds, staleHost) = TurnNodeSelector.selectCredentials(decodedMultiIce, preferredHost: "9.9.9.9", probes: probes)
            expect(staleHost == "129.204.155.85" && staleCreds.urls == autoCreds.urls, "Stale manual host falls back to auto lowest-RTT")

            // Unreachable fallback returns original creds unchanged and empty chosen host
            let (fallbackCreds, fallbackHost) = TurnNodeSelector.selectCredentials(
                decodedMultiIce,
                preferredHost: "",
                probes: [
                    TurnNodeProbeResult(host: "43.139.148.5", reachable: false),
                    TurnNodeProbeResult(host: "129.204.155.85", reachable: false),
                ]
            )
            expect(fallbackHost.isEmpty && fallbackCreds.urls == decodedMultiIce.urls, "Unreachable fallback preserves all original URLs")

            // 6. Fake-IP repair updates turnNodes alongside urls
            let fakeCreds = IceCredentials(
                urls: ["turn:turn.example.com:3478?transport=udp"],
                turnNodes: [TurnNodeInfo(host: "turn.example.com", label: "Node A", urls: ["turn:turn.example.com:3478?transport=udp"])]
            )
            let repairedCreds = NatProbe.repairFakeIceCredentials(fakeCreds) { host in
                if host == "turn.example.com" { return ["198.18.0.5"] }
                if host == "stun.example.com" { return ["203.0.113.55"] }
                return []
            }
            expect(
                repairedCreds.urls == ["turn:203.0.113.55:3478?transport=udp"] &&
                repairedCreds.turnNodes?.first?.host == "203.0.113.55" &&
                repairedCreds.turnNodes?.first?.urls == ["turn:203.0.113.55:3478?transport=udp"],
                "repairFakeIceCredentials rewrites fake-IP hosts in both urls and turnNodes"
            )

            // 7. SecureStore persistence (InMemory & Keychain/UserDefaults)
            let memTurnStore = InMemorySecureStore()
            expect(memTurnStore.preferredTurnNode() == "", "InMemorySecureStore preferredTurnNode defaults empty")
            memTurnStore.setPreferredTurnNode(" 129.204.155.85 ")
            expect(memTurnStore.preferredTurnNode() == "129.204.155.85", "InMemorySecureStore persists normalized preferredTurnNode")
            memTurnStore.setPreferredTurnNode("invalid host/path")
            expect(memTurnStore.preferredTurnNode() == "", "InMemorySecureStore clears invalid preferredTurnNode")

            let suiteName = "top.syngnat.deskpeer.verify.\(UUID().uuidString)"
            if let defaults = UserDefaults(suiteName: suiteName) {
                defer { defaults.removePersistentDomain(forName: suiteName) }
                let kcStore = KeychainSecureStore(service: suiteName, defaults: defaults)
                expect(kcStore.preferredTurnNode() == "", "KeychainSecureStore preferredTurnNode defaults empty")
                kcStore.setPreferredTurnNode(" 43.139.148.5 ")
                expect(kcStore.preferredTurnNode() == "43.139.148.5", "KeychainSecureStore persists normalized preferredTurnNode")
                kcStore.setPreferredTurnNode("bad/host")
                expect(kcStore.preferredTurnNode() == "", "KeychainSecureStore clears invalid preferredTurnNode")
            }

            // 8. Per-TURN-node max_kbps decoding, propagation, nodeMaxKbps, bitrateRange, effectiveMaxBitrateKbps & Sharp Text policy
            let cappedIceJson = Data(#"""
            {
              "urls": [
                "turn:43.139.148.5:3478?transport=udp",
                "turn:129.204.155.85:3478?transport=udp",
                "turn:hk-200m.example:3478?transport=udp",
                "turn:sg-1g.example:3478?transport=udp"
              ],
              "turn_nodes": [
                {"host": "43.139.148.5", "label": "广州 1 (4M)", "urls": ["turn:43.139.148.5:3478?transport=udp"], "max_kbps": 3200},
                {"host": "129.204.155.85", "label": "广州 MH (3M)", "urls": ["turn:129.204.155.85:3478?transport=udp"], "max_kbps": 2400},
                {"host": "hk-200m.example", "label": "香港 (200M)", "urls": ["turn:hk-200m.example:3478?transport=udp"], "max_kbps": 160000},
                {"host": "sg-1g.example", "label": "新加坡 (1G)", "urls": ["turn:sg-1g.example:3478?transport=udp"], "max_kbps": 800000}
              ]
            }
            """#.utf8)
            let cappedCreds = try Wire.decoder.decode(IceCredentials.self, from: cappedIceJson)
            expect(cappedCreds.turnNodes?[0].maxKbps == 3200 && cappedCreds.turnNodes?[1].maxKbps == 2400, "TurnNodeInfo decodes max_kbps")
            expect(minimalNode.maxKbps == 0, "TurnNodeInfo defaults omitted max_kbps to 0")

            let extractedCapped = TurnNodeSelector.extractNodes(from: cappedCreds)
            expect(extractedCapped[0].maxKbps == 3200 && extractedCapped[1].maxKbps == 2400 && extractedCapped[2].maxKbps == 160000 && extractedCapped[3].maxKbps == 800000, "extractNodes preserves maxKbps")
            let (selectedCapped, _) = TurnNodeSelector.selectCredentials(cappedCreds, preferredHost: "129.204.155.85", probes: [])
            expect(selectedCapped.turnNodes?.first?.maxKbps == 2400, "selectCredentials preserves maxKbps")

            let fakeCapped = IceCredentials(
                urls: ["turn:turn.example.com:3478?transport=udp"],
                turnNodes: [TurnNodeInfo(host: "turn.example.com", label: "Node 20M", urls: ["turn:turn.example.com:3478?transport=udp"], maxKbps: 16000)]
            )
            let repairedCapped = NatProbe.repairFakeIceCredentials(fakeCapped) { host in
                if host == "turn.example.com" { return ["198.18.0.5"] }
                if host == "stun.example.com" { return ["203.0.113.55"] }
                return []
            }
            expect(repairedCapped.turnNodes?.first?.maxKbps == 16000, "repairFakeIceCredentials preserves maxKbps")

            // nodeMaxKbps lookup (including nodes without URLs) and conservative fallback
            let noUrlNodesCreds = IceCredentials(
                urls: [],
                turnNodes: [
                    TurnNodeInfo(host: "43.139.148.5", label: "4M", urls: [], maxKbps: 3200),
                    TurnNodeInfo(host: "129.204.155.85", label: "3M", urls: [], maxKbps: 2400),
                    TurnNodeInfo(host: "hk-200m.example", label: "200M", urls: [], maxKbps: 160000),
                    TurnNodeInfo(host: "sg-1g.example", label: "1G", urls: [], maxKbps: 800000),
                ]
            )
            expect(TurnNodeSelector.nodeMaxKbps(in: noUrlNodesCreds, host: "43.139.148.5") == 3200, "nodeMaxKbps finds 4M node even without urls")
            expect(TurnNodeSelector.nodeMaxKbps(in: noUrlNodesCreds, host: "129.204.155.85") == 2400, "nodeMaxKbps finds 3M node")
            expect(TurnNodeSelector.nodeMaxKbps(in: noUrlNodesCreds, host: "HK-200M.EXAMPLE") == 160000, "nodeMaxKbps normalizes host")
            expect(TurnNodeSelector.nodeMaxKbps(in: noUrlNodesCreds, host: "sg-1g.example") == 800000, "nodeMaxKbps finds 1G node")
            expect(TurnNodeSelector.nodeMaxKbps(in: noUrlNodesCreds, host: "missing.example") == 0, "nodeMaxKbps returns 0 for unknown host")
            expect(TurnNodeSelector.nodeMaxKbps(in: noUrlNodesCreds, host: "") == 2400, "nodeMaxKbps returns conservative min when host empty")
            let partialCapCreds = IceCredentials(
                urls: [],
                turnNodes: [
                    TurnNodeInfo(host: "43.139.148.5", urls: [], maxKbps: 3200),
                    TurnNodeInfo(host: "uncapped.example", urls: [], maxKbps: 0),
                ]
            )
            expect(TurnNodeSelector.nodeMaxKbps(in: partialCapCreds, host: "") == 0, "nodeMaxKbps returns 0 when any node lacks valid cap")
            let outOfRangeCreds = IceCredentials(
                urls: [],
                turnNodes: [
                    TurnNodeInfo(host: "too-low.example", urls: [], maxKbps: 500),
                    TurnNodeInfo(host: "too-high.example", urls: [], maxKbps: 2_000_000),
                ]
            )
            expect(TurnNodeSelector.nodeMaxKbps(in: outOfRangeCreds, host: "too-low.example") == 0 && TurnNodeSelector.nodeMaxKbps(in: outOfRangeCreds, host: "too-high.example") == 0, "nodeMaxKbps rejects caps outside 1_000...1_000_000")

            // SessionMediaPolicy.turnVideoPayloadCapKbps & bitrateRange across all bandwidth tiers
            expect(
                SessionMediaPolicy.turnVideoPayloadCapKbps(2400) == 2040 &&
                SessionMediaPolicy.turnVideoPayloadCapKbps(3200) == 2720 &&
                SessionMediaPolicy.turnVideoPayloadCapKbps(4000) == 3400 &&
                SessionMediaPolicy.turnVideoPayloadCapKbps(6000) == 5100 &&
                SessionMediaPolicy.turnVideoPayloadCapKbps(6001) == 6001 &&
                SessionMediaPolicy.turnVideoPayloadCapKbps(0) == 0,
                "turnVideoPayloadCapKbps applies 85% video payload ceiling on tight <= 6 Mbps TURN relays"
            )

            let r3m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 2400)
            expect(r3m.minMbps == 1 && r3m.maxMbps == 2 && r3m.autoMbps == 2 && r3m.presets == [1, 2] && r3m.capLabel == "TURN ≤ 2.4 Mbps" && r3m.relayCapKbps == 2400 && r3m.isLowBandwidthRelay, "3M TURN bitrateRange")

            let r4m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 3200)
            expect(r4m.minMbps == 1 && r4m.maxMbps == 2 && r4m.autoMbps == 2 && r4m.presets == [1, 2] && r4m.capLabel == "TURN ≤ 3.2 Mbps" && r4m.relayCapKbps == 3200 && r4m.isLowBandwidthRelay, "4M TURN bitrateRange")

            let rFallback = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 0)
            expect(rFallback == r4m, "unset TURN max_kbps falls back to 3200 kbps (4M)")

            let r5m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 4000)
            expect(r5m.minMbps == 1 && r5m.maxMbps == 3 && r5m.autoMbps == 3 && r5m.presets == [1, 2, 3] && r5m.capLabel == "TURN ≤ 4 Mbps" && r5m.isLowBandwidthRelay, "5M TURN bitrateRange")

            let r75m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 6000)
            expect(r75m.minMbps == 4 && r75m.maxMbps == 5 && r75m.autoMbps == 5 && r75m.presets == [4, 5] && r75m.capLabel == "TURN ≤ 6 Mbps" && !r75m.isLowBandwidthRelay, "7.5M TURN bitrateRange")

            let r20m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 16000)
            expect(r20m.minMbps == 4 && r20m.maxMbps == 16 && r20m.autoMbps == 14 && r20m.presets == [4, 8, 16] && r20m.capLabel == "TURN ≤ 16 Mbps" && !r20m.isLowBandwidthRelay, "20M TURN bitrateRange")

            let r200m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 160000)
            expect(r200m.minMbps == 4 && r200m.maxMbps == 100 && r200m.autoMbps == 16 && r200m.presets == [8, 24, 50, 100] && r200m.capLabel == "TURN ≤ 100 Mbps" && !r200m.isLowBandwidthRelay, "200M TURN bitrateRange")

            let r1g = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 800000)
            expect(r1g.minMbps == 4 && r1g.maxMbps == 100 && r1g.autoMbps == 16 && r1g.presets == [8, 24, 50, 100] && r1g.capLabel == "TURN ≤ 100 Mbps" && !r1g.isLowBandwidthRelay, "1G TURN bitrateRange")

            let rP2P = SessionMediaPolicy.bitrateRange(isTurn: false, relayNodeMaxKbps: 2400)
            expect(rP2P.minMbps == 4 && rP2P.maxMbps == 100 && rP2P.autoMbps == 16 && rP2P.presets == [8, 24, 50, 100] && rP2P.capLabel == nil && rP2P.relayCapKbps == 0 && !rP2P.isLowBandwidthRelay, "P2P bitrateRange ignores relayNodeMaxKbps")

            // effectiveMaxBitrateKbps & normalizeBitrateCapMbps(_, range:)
            expect(SessionMediaPolicy.normalizeBitrateCapMbps(0, range: r3m) == 0 && SessionMediaPolicy.normalizeBitrateCapMbps(1, range: r3m) == 1 && SessionMediaPolicy.normalizeBitrateCapMbps(10, range: r3m) == 2, "normalizeBitrateCapMbps clamps to 3M TURN range")
            expect(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 0, range: r3m) == 0, "low-BW TURN Auto ignores saved 50M P2P cap")
            expect(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 1, range: r3m) == 1000, "low-BW TURN manual 1M uses relayBitrateCapMbps")
            expect(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 3, range: r4m) == 2000, "4M TURN clamps 3M request to 2000 kbps video payload cap")
            expect(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 0, range: r75m) == 5100, "6M TURN clamps saved 50M P2P cap to 5100 kbps (85%)")
            expect(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 0, range: r20m) == 16000, "20M TURN clamps saved 50M P2P cap to 16000 kbps")
            expect(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 8, relayBitrateCapMbps: 0, range: r20m) == 8000, "20M TURN honors lower saved 8M P2P cap")
            expect(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 0, range: r200m) == 50000, "200M TURN preserves saved 50M cap")
            expect(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 100, relayBitrateCapMbps: 0, range: r1g) == 100000, "1G TURN unlocks full 100M cap")
            expect(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 1, range: rP2P) == 50000, "P2P uses saved P2P cap")

            // sharpTextDisabledForRelay
            expect(!SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: false, relayNodeMaxKbps: 2400), "Sharp Text enabled on P2P")
            expect(SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 0), "Sharp Text disabled on default 3.2M TURN")
            expect(SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 2400), "Sharp Text disabled on 3M TURN")
            expect(SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 6000), "Sharp Text disabled on 7.5M TURN")
            expect(!SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 12000), "Sharp Text unlocked at 12000 kbps TURN")
            expect(!SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 16000), "Sharp Text unlocked on 20M TURN")
            expect(!SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 160000), "Sharp Text unlocked on 200M TURN")
            expect(!SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 800000), "Sharp Text unlocked on 1G TURN")
        }

        // Non-fatal desktop_unavailable warnings & primary monitor default selection
        do {
            let transientMsg = "Remote desktop is temporarily unavailable (UAC or lock screen). Waiting to resume..."
            expect(!RemoteSessionPolicy.isFatalRemoteError(code: RemoteSessionPolicy.errorCodeDesktopUnavailable, message: transientMsg), "desktop_unavailable is non-fatal")
            expect(RemoteSessionPolicy.isTransientDesktopUnavailableError(code: RemoteSessionPolicy.errorCodeDesktopUnavailable, message: transientMsg), "desktop_unavailable classified transient")
            expect(!RemoteSessionPolicy.isFatalRemoteError(code: "video_failed", message: transientMsg), "legacy v0.0.55 video_failed transient warning does not disconnect")
            expect(RemoteSessionPolicy.isFatalRemoteError(code: "video_failed", message: "RTP screen video failed: encoder crashed"), "real video_failed remains fatal")
            expect(RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeDesktopUnavailable, message: transientMsg) == RemoteSessionPolicy.desktopUnavailableWarningText, "desktop_unavailable localized")
            expect(RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeInputSASService, message: "service required") == RemoteSessionPolicy.sasRequiresServiceWarningText, "SAS error localized")
            expect(!RemoteSessionPolicy.sasRequiresServiceWarningText.contains("设置") && !RemoteSessionPolicy.sasRequiresServiceWarningText.lowercased().contains("settings"), "SAS warning omits manual Settings guidance")
            expect(RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeInputSecureDesktop, message: "lock screen") == RemoteSessionPolicy.secureDesktopRequiresServiceWarningText, "secure desktop error localized")
            expect(!RemoteSessionPolicy.secureDesktopRequiresServiceWarningText.contains("设置") && !RemoteSessionPolicy.secureDesktopRequiresServiceWarningText.lowercased().contains("settings"), "secure desktop warning omits manual Settings guidance")
            expect(!RemoteSessionPolicy.isFatalRemoteError(code: RemoteSessionPolicy.errorCodeInputSecureInput, message: "secure keyboard entry"), "secure input error is non-fatal")
            expect(RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeInputSecureInput, message: "secure keyboard entry") == RemoteSessionPolicy.secureInputWarningText, "secure input error localized")
            expect(RemoteSessionPolicy.localizedRemoteError(code: "input_privilege_required", message: "Remote PC is on the Windows lock screen or UAC prompt.") == RemoteSessionPolicy.secureDesktopRequiresServiceWarningText, "legacy lock screen input_privilege_required localized")
            expect(RemoteSessionPolicy.isSecureDesktopBlockedError(code: RemoteSessionPolicy.errorCodeInputSecureDesktop, message: nil), "secure desktop code recognized")
            expect(RemoteSessionPolicy.isSecureDesktopBlockedError(code: "input_privilege_required", message: "background service is not running"), "legacy background service message recognized")
            expect(!RemoteSessionPolicy.isSecureDesktopBlockedError(code: "input_privilege_required", message: "UIPI elevated window"), "UIPI is not secure desktop")
            expect(RemoteSessionPolicy.shouldShowRemoteScreenLockPrompt(remoteScreenLocked: true, keyboardAllowed: true, keyboardOpen: false, secureDesktopBlocked: false), "lock prompt shown when unlocked by error")
            expect(!RemoteSessionPolicy.shouldShowRemoteScreenLockPrompt(remoteScreenLocked: true, keyboardAllowed: true, keyboardOpen: false, secureDesktopBlocked: true), "lock prompt hidden when secure desktop blocked")

            let display2Primary = [
                MonitorInfo(id: 0, name: "Display 1", width: 1920, height: 1080, primary: false),
                MonitorInfo(id: 1, name: "Display 2", width: 2560, height: 1440, primary: true),
            ]
            expect(
                RemoteSessionPolicy.resolveSelectedMonitor(monitors: display2Primary, currentSelected: nil, reportedMonitorId: 1) == MonitorSelectionResult(selectedId: 1, shouldRequestSelect: false),
                "primary display 2 selected without extra select on new agent"
            )
            expect(
                RemoteSessionPolicy.resolveSelectedMonitor(monitors: display2Primary, currentSelected: nil, reportedMonitorId: nil) == MonitorSelectionResult(selectedId: 1, shouldRequestSelect: true),
                "primary display 2 selected and requests switch on legacy agent"
            )
            expect(
                RemoteSessionPolicy.resolveSelectedMonitor(monitors: display2Primary, currentSelected: 0, reportedMonitorId: 1) == MonitorSelectionResult(selectedId: 0, shouldRequestSelect: false),
                "explicit display 1 selection preserved"
            )
            expect(
                RemoteSessionPolicy.shouldDeferCodecStallWatchdog(transientDesktopWarningActive: true),
                "codec stall watchdog defers during transient desktop unavailable warning"
            )
            expect(
                !RemoteSessionPolicy.shouldDeferCodecStallWatchdog(transientDesktopWarningActive: false),
                "codec stall watchdog fires normally without transient desktop warning"
            )

            // RemoteImeAutoTrigger: passive hover never opens, tap opens on text, far button cancels.
            var imeTrigger = RemoteImeAutoTrigger()
            expect(imeTrigger.onCursorShapeChanged(shape: "text", nowMs: 1_000) == .none, "passive text hover does not open IME")
            expect(imeTrigger.onPrimaryTap(nowMs: 1_000, isTrackpad: false, currentCursorShape: "default", tapX: 0.5, tapY: 0.8, prevCursorX: 0.2, prevCursorY: 0.2) == .none, "direct tap waits for host text cursor")
            expect(imeTrigger.onCursorShapeChanged(shape: "text", nowMs: 1_080) == .openNow, "host text cursor after direct tap opens IME")
            expect(imeTrigger.onPrimaryTap(nowMs: 4_000, isTrackpad: false, currentCursorShape: "text", tapX: 0.52, tapY: 0.8, prevCursorX: 0.5, prevCursorY: 0.8) == .openNow, "same-spot re-tap re-opens IME immediately")
            if case .waitConfirm(let delayMs, let token) = imeTrigger.onPrimaryTap(nowMs: 6_000, isTrackpad: false, currentCursorShape: "text", tapX: 0.08, tapY: 0.12, prevCursorX: 0.52, prevCursorY: 0.8, rttMs: 40) {
                expect(delayMs == 200, "far-tap confirm delay respects RTT lower bound")
                expect(imeTrigger.onCursorShapeChanged(shape: "pointer", nowMs: 6_060) == .none, "non-text cursor cancels far-tap confirmation")
                expect(imeTrigger.onConfirmTimeout(token: token, currentCursorShape: "pointer") == .none, "cancelled far-tap token does not open IME")
            } else {
                expect(false, "far tap from stale text cursor returns waitConfirm")
            }
            expect(imeTrigger.onPrimaryTap(nowMs: 9_000, isTrackpad: true, currentCursorShape: "text") == .openNow, "trackpad click on text opens IME immediately")

            // Keyboard viewport lift: ignores floating iPad keyboard, lifts landscape bottom input into visible strip, leaves top input untouched.
            expect(
                TouchGestureMath.keyboardOverlapInView(containerMaxYInWindow: 820, containerHeight: 820, keyboardMinYInWindow: 500, keyboardWidth: 320, windowWidth: 1180) == 0,
                "floating iPad keyboard produces zero overlap"
            )
            let kbOverlap = TouchGestureMath.keyboardOverlapInView(containerMaxYInWindow: 393, containerHeight: 393, keyboardMinYInWindow: 123, keyboardWidth: 852, windowWidth: 852)
            expect(abs(kbOverlap - 270) < 0.01, "docked landscape keyboard overlap computed accurately")
            let liftedY = TouchGestureMath.computeKeyboardViewportLift(viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 1.0, panY: 0.0, cursorNormY: 0.85, keyboardOverlapHeight: kbOverlap)
            let apparentCursorY = 0.85 * 393.0 - liftedY
            expect(liftedY > 240 && liftedY <= kbOverlap && apparentCursorY > 20 && apparentCursorY < 103, "landscape keyboard lift places bottom input inside visible strip")
            expect(
                TouchGestureMath.computeKeyboardViewportLift(viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 1.0, panY: 0.0, cursorNormY: 0.08, keyboardOverlapHeight: kbOverlap) == 0,
                "top input already above keyboard needs no lift"
            )
            // Safe-area-inset iPhone landscape keyboard (<85% width) and lock-screen password box anchor
            let phoneNarrowOverlap = TouchGestureMath.keyboardOverlapInView(
                containerMaxYInWindow: 393, containerHeight: 393,
                keyboardMinYInWindow: 108, keyboardWidth: 700, windowWidth: 852,
                isPhone: true
            )
            expect(abs(phoneNarrowOverlap - 285.0) < 0.01, "iPhone landscape inset keyboard keeps full docked overlap")
            let winLockFocusY = TouchGestureMath.effectiveKeyboardFocusNormY(cursorNormY: 0.50, remoteScreenLocked: true, targetPlatform: "windows")
            let macLockFocusY = TouchGestureMath.effectiveKeyboardFocusNormY(cursorNormY: 0.20, remoteScreenLocked: true, targetPlatform: "darwin")
            expect(abs(winLockFocusY - 0.68) < 0.001 && abs(macLockFocusY - 0.86) < 0.001, "lock screen clamps focus anchor to host OS password field")
            let winLockLift = TouchGestureMath.computeKeyboardViewportLift(viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 1.0, panY: 0.0, cursorNormY: winLockFocusY, keyboardOverlapHeight: phoneNarrowOverlap)
            let winLockVisibleY = 0.68 * 393.0 - winLockLift
            expect(winLockVisibleY > 20 && winLockVisibleY < 88, "Windows lock-screen password box lifts cleanly above iPhone landscape keyboard")
            let macLockLift = TouchGestureMath.computeKeyboardViewportLift(viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 1.0, panY: 0.0, cursorNormY: macLockFocusY, keyboardOverlapHeight: phoneNarrowOverlap)
            let macLockVisibleY = 0.86 * 393.0 - macLockLift
            expect(macLockVisibleY > 20 && macLockVisibleY < 88, "macOS lock-screen password box lifts cleanly above iPhone landscape keyboard")
        }

        // Headless CLI terminal wire protocol & VT100/ANSI screen buffer
        do {
            expect(Wire.channelTerminal == "terminal" && DataChannelLabels.terminal == "terminal", "terminal DataChannel label matches wire spec")
            expect(Wire.controlTerminalMode == "terminal.mode", "terminal.mode control label matches wire spec")

            // SessionAcceptPayload.headless (present true / omitted -> false)
            let acceptHeadless = try Wire.decoder.decode(
                SessionAcceptPayload.self,
                from: Data(#"{"accepted":true,"headless":true}"#.utf8)
            )
            expect(acceptHeadless.accepted && acceptHeadless.headless, "SessionAcceptPayload decodes headless=true")

            let acceptLegacy = try Wire.decoder.decode(
                SessionAcceptPayload.self,
                from: Data(#"{"accepted":true,"video_codecs":["vp9"]}"#.utf8)
            )
            expect(acceptLegacy.accepted && !acceptLegacy.headless, "SessionAcceptPayload omits headless -> defaults false")

            // Permissions.terminal (present true / omitted -> false)
            let permsTerminal = try Wire.decoder.decode(
                Permissions.self,
                from: Data(#"{"clipboard":true,"files":true,"terminal":true}"#.utf8)
            )
            expect(permsTerminal.terminal && permsTerminal.files && permsTerminal.clipboard && !permsTerminal.screen, "Permissions decodes terminal=true")

            let permsLegacy = try Wire.decoder.decode(
                Permissions.self,
                from: Data(#"{"screen":true,"mouse":true,"keyboard":true}"#.utf8)
            )
            expect(!permsLegacy.terminal && permsLegacy.screen, "Permissions omits terminal -> defaults false")

            // TerminalMessage JSON round-trip & optional field defaults
            let openMsg = TerminalMessage(type: TerminalMessage.typeOpen, cols: 80, rows: 28)
            let openData = try Wire.encoder.encode(openMsg)
            let decodedOpen = try Wire.decoder.decode(TerminalMessage.self, from: openData)
            expect(decodedOpen == openMsg, "TerminalMessage open round-trip")

            let readyMsg = try Wire.decoder.decode(
                TerminalMessage.self,
                from: Data(#"{"type":"ready","shell":"/bin/bash","cols":100,"rows":30}"#.utf8)
            )
            expect(readyMsg.type == "ready" && readyMsg.shell == "/bin/bash" && readyMsg.cols == 100 && readyMsg.rows == 30 && readyMsg.data == nil, "TerminalMessage ready decodes cleanly")

            // TerminalPolicy.clampSize & Base64 round-trip / 64 KiB limit
            let defSize = TerminalPolicy.clampSize(cols: 0, rows: -5)
            expect(defSize.cols == 100 && defSize.rows == 30, "clampSize <=0 uses defaults 100x30")
            let minSize = TerminalPolicy.clampSize(cols: 5, rows: 1)
            expect(minSize.cols == 20 && minSize.rows == 5, "clampSize clamps minimums 20x5")
            let maxSize = TerminalPolicy.clampSize(cols: 999, rows: 500)
            expect(maxSize.cols == 300 && maxSize.rows == 120, "clampSize clamps maximums 300x120")

            let sampleBytes = Data("\u{1B}[32mhello\u{1B}[0m 中文\r\n".utf8)
            let encodedSample = TerminalPolicy.encodeData(sampleBytes)
            let decodedSample = try TerminalPolicy.decodeData(encodedSample)
            expect(decodedSample == sampleBytes, "TerminalPolicy Base64 round-trip preserves ANSI and UTF-8 bytes")
            let emptyDecoded = try TerminalPolicy.decodeData("")
            expect(TerminalPolicy.encodeData(Data()) == "" && emptyDecoded.isEmpty, "TerminalPolicy handles empty payload")

            let exactLimit = Data(repeating: 0x41, count: TerminalPolicy.maxChunkBytes)
            let decodedExact = try TerminalPolicy.decodeData(TerminalPolicy.encodeData(exactLimit))
            expect(decodedExact.count == TerminalPolicy.maxChunkBytes, "TerminalPolicy accepts exact 64 KiB chunk")

            let overLimit = Data(repeating: 0x42, count: TerminalPolicy.maxChunkBytes + 1)
            var overLimitThrew = false
            do {
                _ = try TerminalPolicy.decodeData(TerminalPolicy.encodeData(overLimit))
            } catch TerminalError.payloadTooLarge {
                overLimitThrew = true
            }
            expect(overLimitThrew, "TerminalPolicy rejects >64 KiB chunk")

            var invalidB64Threw = false
            do {
                _ = try TerminalPolicy.decodeData("!!!not-valid-base64!!!")
            } catch TerminalError.invalidBase64 {
                invalidB64Threw = true
            }
            expect(invalidB64Threw, "TerminalPolicy rejects malformed Base64")

            // TerminalScreen: ANSI SGR strip, \r overwrite, \b backspace, \t tab, OSC BEL & ST title, split UTF-8, CSI 2J+H, scrollback cap
            let screen = TerminalScreen(cols: 80, rows: 24)
            screen.write(Data("\u{1B}]0;ops@prod\u{07}".utf8))
            screen.write(Data("\u{1B}[32mhello\u{1B}[0m\u{1B}(B world\u{1B})0\r\n".utf8))
            screen.write(Data("loading 10%\rloading 100%\r\n".utf8))
            screen.write(Data("abx\u{08} \u{08}c\r\n".utf8))
            screen.write(Data("a\tb\r\n".utf8))
            let zh = [UInt8]("中文测试".utf8)
            screen.write(Data(zh[0..<2]))
            screen.write(Data(zh[2..<5]))
            screen.write(Data(zh[5..<zh.count]))

            let snap1 = screen.snapshot()
            expect(snap1.title == "ops@prod", "OSC BEL sets title")
            let joined1 = snap1.lines.joined(separator: "\n")
            expect(joined1.contains("hello world"), "ANSI SGR stripped cleanly")
            expect(joined1.contains("loading 100%") && !joined1.contains("loading 10%"), "carriage return overwrites line")
            expect(joined1.contains("abc"), "backspace edits line")
            expect(joined1.contains("a       b"), "tab expands to 8-col stop")
            expect(joined1.contains("中文测试"), "UTF-8 split across chunks decodes intact")
            expect(!joined1.contains("\u{1B}"), "no raw ESC leaked into snapshot")

            // OSC ST terminator + CSI 2J + H clear
            screen.write(Data("\u{1B}]2;deploy@edge\u{1B}\\".utf8))
            screen.write(Data("\u{1B}[2J\u{1B}[Hfresh".utf8))
            let snap2 = screen.snapshot()
            expect(snap2.title == "deploy@edge", "OSC ST updates title")
            expect(snap2.lines.last == "fresh", "CSI 2J + H clears screen and starts at origin")

            // Cursor moves + erase line + resize + clear
            screen.write(Data("\r\nline2\u{1B}[1A\u{1B}[3GXX\u{1B}[K".utf8))
            let snap3 = screen.snapshot()
            expect(snap3.lines.contains("frXX"), "CSI A/G/K cursor movement and line erase work")
            screen.resize(cols: 40, rows: 10)
            let snapResized = screen.snapshot()
            expect(snapResized.cols == 40 && snapResized.rows == 10, "resize updates dimensions")
            screen.clear()
            let snapCleared = screen.snapshot()
            expect(snapCleared.lines == [""] && snapCleared.cursorRow == 0 && snapCleared.cursorCol == 0, "clear resets grid and scrollback")

            // Scrollback cap (max 2000 lines + visible grid)
            let scrollScreen = TerminalScreen(cols: 40, rows: 5)
            var bulk = ""
            for i in 1...2060 {
                bulk += "L\(i)\r\n"
            }
            scrollScreen.write(Data(bulk.utf8))
            let scrollSnap = scrollScreen.snapshot()
            expect(scrollSnap.lines.count <= TerminalScreen.defaultMaxScrollback + 5, "scrollback capped at 2000 lines plus visible rows")
            expect(scrollSnap.lines.contains("L2060") && !scrollSnap.lines.contains("L1"), "oldest lines evicted beyond scrollback cap")
        }

        // Account-scoped Custom STUN/TURN & Per-Node ICE credentials
        do {
            // 1. TurnNodeInfo backward-compatible decoding (username/credential/custom present & omitted)
            let customNodeJson = Data(#"{"host":"203.0.113.50","label":"香港自建","urls":["turn:203.0.113.50:3478?transport=udp","turn:203.0.113.50:3478?transport=tcp"],"max_kbps":200000,"username":"custom-u","credential":"custom-c","custom":true}"#.utf8)
            let decodedCustomNode = try Wire.decoder.decode(TurnNodeInfo.self, from: customNodeJson)
            expect(
                decodedCustomNode.host == "203.0.113.50" &&
                decodedCustomNode.displayName == "香港自建" &&
                decodedCustomNode.maxKbps == 200000 &&
                decodedCustomNode.username == "custom-u" &&
                decodedCustomNode.credential == "custom-c" &&
                decodedCustomNode.custom == true,
                "TurnNodeInfo decodes username, credential, and custom=true"
            )

            let legacyNodeJson = Data(#"{"host":"43.139.148.5","urls":["turn:43.139.148.5:3478?transport=udp"]}"#.utf8)
            let decodedLegacyNode = try Wire.decoder.decode(TurnNodeInfo.self, from: legacyNodeJson)
            expect(
                decodedLegacyNode.username == nil &&
                decodedLegacyNode.credential == nil &&
                decodedLegacyNode.custom == false &&
                decodedLegacyNode.maxKbps == 0,
                "TurnNodeInfo defaults omitted username/credential to nil and custom to false"
            )

            // 2. CustomIceRequest & CustomIceResponse JSON round-trip & Go omitempty decoding
            let customReq = CustomIceRequest(
                mode: CustomIceRequest.modeMerge,
                stunUrls: ["stun:203.0.113.50:3478"],
                turnNodes: [
                    CustomTurnNodeInput(
                        host: "203.0.113.50:3478",
                        label: "香港自建",
                        urls: [],
                        maxKbps: 200000,
                        authType: CustomIceRequest.authTypeSecret,
                        authSecret: "super-secret-key"
                    ),
                    CustomTurnNodeInput(
                        host: "",
                        label: "备用静态",
                        urls: ["turns:turn.backup.example:5349?transport=tcp"],
                        maxKbps: 20000,
                        authType: CustomIceRequest.authTypeStatic,
                        username: "alice",
                        password: "pw-123"
                    ),
                ]
            )
            let encodedReq = try Wire.encoder.encode(customReq)
            let encodedReqStr = String(data: encodedReq, encoding: .utf8) ?? ""
            expect(
                encodedReqStr.contains("\"stun_urls\"") &&
                encodedReqStr.contains("\"turn_nodes\"") &&
                encodedReqStr.contains("\"max_kbps\":200000") &&
                encodedReqStr.contains("\"auth_type\":\"secret\"") &&
                encodedReqStr.contains("\"auth_secret\":\"super-secret-key\""),
                "CustomIceRequest encodes snake_case wire keys"
            )
            let decodedReq = try Wire.decoder.decode(CustomIceRequest.self, from: encodedReq)
            expect(decodedReq == customReq, "CustomIceRequest JSON round-trip preserves all fields")

            let wireRespJson = Data(#"""
            {
              "mode": "merge",
              "stun_urls": ["stun:203.0.113.50:3478"],
              "turn_nodes": [
                {
                  "host": "203.0.113.50",
                  "label": "香港自建",
                  "urls": ["turn:203.0.113.50:3478?transport=udp", "turn:203.0.113.50:3478?transport=tcp"],
                  "max_kbps": 200000,
                  "auth_type": "secret",
                  "has_secret": true
                },
                {
                  "host": "turn.backup.example",
                  "urls": ["turns:turn.backup.example:5349?transport=tcp"],
                  "auth_type": "static",
                  "username": "alice",
                  "has_password": true
                }
              ],
              "updated_at": "2026-12-05T08:00:00Z"
            }
            """#.utf8)
            let decodedResp = try Wire.decoder.decode(CustomIceResponse.self, from: wireRespJson)
            expect(
                decodedResp.mode == "merge" &&
                decodedResp.stunUrls == ["stun:203.0.113.50:3478"] &&
                decodedResp.turnNodes.count == 2 &&
                decodedResp.turnNodes[0].hasSecret &&
                !decodedResp.turnNodes[0].hasPassword &&
                decodedResp.turnNodes[0].maxKbps == 200000 &&
                decodedResp.turnNodes[1].authType == "static" &&
                decodedResp.turnNodes[1].username == "alice" &&
                decodedResp.turnNodes[1].hasPassword &&
                decodedResp.turnNodes[1].maxKbps == 0 &&
                decodedResp.updatedAt == "2026-12-05T08:00:00Z",
                "CustomIceResponse decodes masked server JSON and omitted fields"
            )
            let roundTrippedResp = try Wire.decoder.decode(CustomIceResponse.self, from: try Wire.encoder.encode(decodedResp))
            expect(roundTrippedResp == decodedResp, "CustomIceResponse JSON round-trip matches")

            let minimalResp = try Wire.decoder.decode(CustomIceResponse.self, from: Data(#"{"mode":"off"}"#.utf8))
            expect(minimalResp == CustomIceResponse(mode: "off"), "CustomIceResponse decodes minimal off payload")

            // 3. TurnNodeSelector.extractNodes, selectCredentials & repairFakeIceCredentials preserve per-node credentials & custom
            let mergeCreds = IceCredentials(
                urls: [
                    "stun:203.0.113.50:3478",
                    "stun:43.139.148.5:3478",
                    "turn:203.0.113.50:3478?transport=udp",
                    "turn:203.0.113.50:3478?transport=tcp",
                    "turn:43.139.148.5:3478?transport=udp",
                ],
                username: "official-u",
                credential: "official-c",
                expiresAt: 1800000000,
                turnNodes: [
                    TurnNodeInfo(
                        host: "203.0.113.50",
                        label: "香港自建",
                        urls: ["turn:203.0.113.50:3478?transport=udp", "turn:203.0.113.50:3478?transport=tcp"],
                        maxKbps: 200000,
                        username: "custom-u",
                        credential: "custom-c",
                        custom: true
                    ),
                    TurnNodeInfo(
                        host: "43.139.148.5",
                        label: "官方广州",
                        urls: ["turn:43.139.148.5:3478?transport=udp"],
                        maxKbps: 3200,
                        username: "official-u",
                        credential: "official-c",
                        custom: false
                    ),
                ]
            )
            let extractedMerge = TurnNodeSelector.extractNodes(from: mergeCreds)
            expect(
                extractedMerge.count == 2 &&
                extractedMerge[0].custom &&
                extractedMerge[0].username == "custom-u" &&
                extractedMerge[0].credential == "custom-c" &&
                !extractedMerge[1].custom &&
                extractedMerge[1].username == "official-u",
                "extractNodes preserves username, credential, and custom flag"
            )

            let (selectedCustom, chosenCustomHost) = TurnNodeSelector.selectCredentials(mergeCreds, preferredHost: "203.0.113.50", probes: [])
            expect(
                chosenCustomHost == "203.0.113.50" &&
                selectedCustom.username == "custom-u" &&
                selectedCustom.credential == "custom-c" &&
                selectedCustom.turnNodes?.count == 1 &&
                selectedCustom.turnNodes?.first?.custom == true &&
                selectedCustom.turnNodes?.first?.username == "custom-u" &&
                selectedCustom.turnNodes?.first?.credential == "custom-c" &&
                !selectedCustom.urls.contains("turn:43.139.148.5:3478?transport=udp"),
                "selectCredentials narrows to custom node and copies per-node credentials to top-level"
            )

            let fakeCustomCreds = IceCredentials(
                urls: ["turn:turn.custom.example:3478?transport=udp"],
                username: "fallback-u",
                credential: "fallback-c",
                turnNodes: [
                    TurnNodeInfo(
                        host: "turn.custom.example",
                        label: "自建域名",
                        urls: ["turn:turn.custom.example:3478?transport=udp"],
                        maxKbps: 100000,
                        username: "custom-u",
                        credential: "custom-c",
                        custom: true
                    ),
                ]
            )
            let repairedCustom = NatProbe.repairFakeIceCredentials(fakeCustomCreds) { host in
                if host == "turn.custom.example" { return ["198.18.0.9"] }
                if host == "stun.custom.example" { return ["203.0.113.99"] }
                return []
            }
            expect(
                repairedCustom.turnNodes?.first?.host == "203.0.113.99" &&
                repairedCustom.turnNodes?.first?.username == "custom-u" &&
                repairedCustom.turnNodes?.first?.credential == "custom-c" &&
                repairedCustom.turnNodes?.first?.custom == true,
                "repairFakeIceCredentials preserves per-node credentials and custom flag"
            )

            // 4. buildIceServerSpecs splits custom + official TURN nodes with distinct credentials
            let p2pSpecs = TurnNodeSelector.buildIceServerSpecs(creds: mergeCreds, forceTurn: false)
            expect(
                p2pSpecs.count == 1 &&
                p2pSpecs[0] == IceServerSpec(urls: ["stun:203.0.113.50:3478", "stun:43.139.148.5:3478"], username: nil, credential: nil),
                "buildIceServerSpecs(forceTurn: false) emits credential-less STUN spec"
            )

            let mergeTurnSpecs = TurnNodeSelector.buildIceServerSpecs(creds: mergeCreds, forceTurn: true)
            expect(
                mergeTurnSpecs.count == 2 &&
                mergeTurnSpecs[0] == IceServerSpec(
                    urls: ["turn:203.0.113.50:3478?transport=udp", "turn:203.0.113.50:3478?transport=tcp"],
                    username: "custom-u",
                    credential: "custom-c"
                ) &&
                mergeTurnSpecs[1] == IceServerSpec(
                    urls: ["turn:43.139.148.5:3478?transport=udp"],
                    username: "official-u",
                    credential: "official-c"
                ),
                "buildIceServerSpecs(forceTurn: true) splits custom and official TURN servers with distinct credentials"
            )

            let narrowedSpecs = TurnNodeSelector.buildIceServerSpecs(creds: selectedCustom, forceTurn: true)
            expect(
                narrowedSpecs.count == 1 &&
                narrowedSpecs[0].username == "custom-u" &&
                narrowedSpecs[0].credential == "custom-c" &&
                narrowedSpecs[0].urls == ["turn:203.0.113.50:3478?transport=udp", "turn:203.0.113.50:3478?transport=tcp"],
                "buildIceServerSpecs on narrowed custom creds emits single custom TURN spec"
            )

            let legacyOnlyCreds = IceCredentials(
                urls: ["stun:43.139.148.5:3478", "turn:43.139.148.5:3478?transport=udp"],
                username: "legacy-u",
                credential: "legacy-c",
                turnNodes: nil
            )
            let legacyTurnSpecs = TurnNodeSelector.buildIceServerSpecs(creds: legacyOnlyCreds, forceTurn: true)
            expect(
                legacyTurnSpecs == [IceServerSpec(urls: ["turn:43.139.148.5:3478?transport=udp"], username: "legacy-u", credential: "legacy-c")],
                "buildIceServerSpecs falls back to top-level credentials without turnNodes"
            )

            let stunOnlyCustomCreds = IceCredentials(urls: ["stun:203.0.113.50:3478"], turnNodes: [])
            expect(TurnNodeSelector.buildIceServerSpecs(creds: stunOnlyCustomCreds, forceTurn: true).isEmpty, "buildIceServerSpecs returns empty for forceTurn when no TURN URLs exist")

            // 5. CustomIceFormHelper validation & conversion
            let drafts = CustomIceFormHelper.drafts(from: decodedResp.turnNodes)
            expect(drafts.count == 2 && drafts[0].hasSavedSecret && drafts[1].hasSavedPassword && drafts[0].maxKbps == 200000, "CustomIceFormHelper.drafts preserves masked saved flags")
            let preservedSecretDraft = CustomIceFormHelper.validateAndMakeDraft(
                addressInput: drafts[0].addressInput,
                savedHost: drafts[0].savedHost,
                label: "香港 200M",
                authType: CustomIceRequest.authTypeSecret,
                authSecret: "",
                hasSavedSecret: true,
                username: "",
                savedUsername: "",
                password: "",
                hasSavedPassword: false,
                maxMbpsInput: "200"
            )
            if case .success(let d) = preservedSecretDraft {
                let inp = d.toInput()
                expect(inp.maxKbps == 200000 && inp.authSecret.isEmpty && inp.urls.count == 2, "Blank secret preserves saved secret for unchanged host and converts Mbps -> maxKbps")
            } else {
                expect(false, "Expected preservedSecretDraft to succeed")
            }
            let invalidOffEmpty = CustomIceFormHelper.buildRequest(mode: CustomIceRequest.modeCustomOnly, stunInput: "", nodes: [])
            if case .failure = invalidOffEmpty {
                // expected
            } else {
                expect(false, "custom_only without STUN or TURN must fail validation")
            }

            // 5b. CustomIceEditorState load/commit/duplicate-host/preserve checks (verifies cross-module public API)
            var editorDrafts = drafts
            var editorState = CustomIceEditorState()
            expect(!editorState.isEditing && !editorState.hasAddressInput, "CustomIceEditorState starts clean")
            editorState.load(from: editorDrafts[0])
            expect(editorState.isEditing && editorState.hasAddressInput && editorState.canPreserveSecret && !editorState.canPreservePassword, "CustomIceEditorState loads saved secret node")
            editorState.label = "香港 200M 更新"
            editorState.maxMbps = "200"
            if case .success = editorState.commit(into: &editorDrafts) {
                expect(!editorState.isEditing && editorDrafts[0].label == "香港 200M 更新" && editorDrafts[0].maxKbps == 200000, "CustomIceEditorState updates existing node in place")
            } else {
                expect(false, "Expected CustomIceEditorState commit to succeed")
            }
            editorState.address = "203.0.113.50:3478"
            editorState.secret = "another-secret-123"
            if case .failure = editorState.commit(into: &editorDrafts) {
                // duplicate host rejected as expected
            } else {
                expect(false, "CustomIceEditorState must reject duplicate host")
            }
            editorState.reset()
            expect(!editorState.hasAddressInput, "CustomIceEditorState reset clears fields")

            // 6. ApiClient custom ICE HTTP endpoints & 404 fallback on getCustomIce()
            final class CustomIceStubProtocol: URLProtocol, @unchecked Sendable {
                nonisolated(unsafe) static var handler: (@Sendable (URLRequest) -> (Int, Data))?
                override class func canInit(with request: URLRequest) -> Bool { true }
                override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
                override func startLoading() {
                    guard let client, let h = Self.handler else { return }
                    let (status, data) = h(request)
                    let resp = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
                    client.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
                    client.urlProtocol(self, didLoad: data)
                    client.urlProtocolDidFinishLoading(self)
                }
                override func stopLoading() {}
            }
            let cfg = URLSessionConfiguration.ephemeral
            cfg.protocolClasses = [CustomIceStubProtocol.self]
            let stubSession = URLSession(configuration: cfg)
            defer { stubSession.invalidateAndCancel() }
            let stubStore = InMemorySecureStore()
            let stubClient = ApiClient(secureStore: stubStore, defaultServerURL: "http://127.0.0.1:8080", urlSession: stubSession)
            CustomIceStubProtocol.handler = { req in
                let path = req.url?.path ?? ""
                if path == "/api/v1/auth/login" {
                    return (200, Data(#"{"access_token":"tok","refresh_token":"ref","expires_in":3600,"user":{"id":"u1","email":"a@b.com","role":"user"}}"#.utf8))
                }
                if path == "/api/v1/ice/custom" && req.httpMethod == "GET" {
                    return (404, Data(#"{"error":{"code":"not_found","message":"not found"}}"#.utf8))
                }
                if path == "/api/v1/ice/custom" && req.httpMethod == "PUT" {
                    return (200, wireRespJson)
                }
                if path == "/api/v1/ice/custom" && req.httpMethod == "DELETE" {
                    return (200, Data(#"{"mode":"off"}"#.utf8))
                }
                return (500, Data())
            }
            _ = try await stubClient.login(email: "a@b.com", password: "password123")
            let got404 = try await stubClient.getCustomIce()
            expect(got404 == CustomIceResponse(mode: "off"), "ApiClient.getCustomIce treats HTTP 404 as mode=off")
            let updatedIce = try await stubClient.updateCustomIce(customReq)
            expect(updatedIce.mode == "merge" && updatedIce.turnNodes.count == 2, "ApiClient.updateCustomIce decodes PUT response")
            let deletedIce = try await stubClient.deleteCustomIce()
            expect(deletedIce == CustomIceResponse(mode: "off"), "ApiClient.deleteCustomIce resets to mode=off")
        }

        // AppLanguage wire values stay aligned with desktop `normalizeLangTag`.
        expect(AppLanguage.normalize("zh-CN") == .zhHans && AppLanguage.normalize("en-US") == .english, "AppLanguage normalizes zh/en aliases")
        expect(AppLanguage.normalize("fr") == .system && AppLanguage.normalize(nil) == .system, "AppLanguage unknown values follow system")
        expect(AppLanguage.system.usesChinese(systemPreferred: ["zh-Hans-CN"]) && !AppLanguage.system.usesChinese(systemPreferred: ["en-US"]), "AppLanguage system follows first preferred language")
        CoreL10n.install { $0 == "信令服务返回错误" ? "Signaling server returned an error" : $0 }
        expect(SignalErrorFormatter.format(nil) == "Signaling server returned an error", "CoreL10n hook translates core error messages")
        CoreL10n.reset()
        expect(SignalErrorFormatter.format(nil) == "信令服务返回错误", "CoreL10n.reset restores default Chinese source strings")

        // Remote Agent CLI models, reducer, markdown splitter & TerminalScreen alt-screen/DECSTBM
        do {
            expect(SessionKind.normalize("agent") == .agent && SessionKind.normalize("desktop") == .desktop && SessionKind.normalize(nil) == .desktop, "SessionKind normalizes agent/desktop")
            expect(DataChannelLabels.agent == "agent" && ControlMessageType.agentMode == "agent.mode", "Agent DataChannel & Control constants match wire contract")

            let agentPerms = Permissions.agentOnly()
            expect(agentPerms.agentCLI && !agentPerms.screen && !agentPerms.mouse && !agentPerms.keyboard && !agentPerms.terminal, "Permissions.agentOnly locks out screen/input/terminal")

            let req = SessionRequestPayload(
                mode: Wire.modeTrusted,
                sessionKind: Wire.sessionKindAgent,
                capabilities: [Wire.capabilityAgentCLI],
                requestedPermissions: agentPerms
            )
            let reqRoundTrip = try Wire.decoder.decode(SessionRequestPayload.self, from: try Wire.encoder.encode(req))
            expect(reqRoundTrip.sessionKind == "agent" && reqRoundTrip.requestedPermissions == agentPerms, "SessionRequestPayload preserves session_kind and agent_cli permissions")

            let accept = try Wire.decoder.decode(SessionAcceptPayload.self, from: Data(#"{"accepted":true,"headless":true,"session_kind":"agent"}"#.utf8))
            expect(accept.accepted && accept.headless && accept.isAgentSession, "SessionAcceptPayload decodes session_kind=agent")

            let catalogWire = Data("""
            {
              "type": "catalog",
              "catalog": {
                "agents": [
                  {"id": "agy", "name": "Antigravity CLI", "available": true, "supports_stream": true, "supports_pty": true, "modes": ["accept-edits", "plan"], "default_mode": "accept-edits"},
                  {"id": "tui", "name": "Custom TUI", "available": true, "supports_stream": false, "supports_pty": true}
                ],
                "allowed_roots": ["/workspace"],
                "default_agent_id": "agy",
                "default_cwd": "/workspace/app",
                "recent_sessions": [
                  {"agent_id": "agy", "cwd": "/workspace/app", "conversation_id": "conv-0", "title": "Init", "updated_at": 1765000000}
                ]
              }
            }
            """.utf8)
            let catalogMsg = try Wire.decoder.decode(AgentMessage.self, from: catalogWire)
            expect(catalogMsg.type == AgentMessage.typeCatalog && catalogMsg.catalog?.agents.count == 2, "AgentMessage decodes Go omitempty catalog")

            let evNil = try Wire.decoder.decode(AgentStreamEvent.self, from: Data(#"{"kind":"tool_start","tool_id":"t1","tool_name":"bash"}"#.utf8))
            expect(evNil.toolSuccess == nil && evNil.toolName == "bash", "AgentStreamEvent decodes omitted tool_success as nil")

            let evRound = AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t1", toolName: "bash", toolOutput: "ok", toolSuccess: false, durationMs: 500, inputTokens: 10, outputTokens: 20, exitCode: 1)
            )
            expect(try Wire.decoder.decode(AgentMessage.self, from: try Wire.encoder.encode(evRound)) == evRound, "AgentMessage event round-trips identically")

            let rawPty = Data("hello agent pty\r\n".utf8)
            expect((try? AgentPolicy.decodePtyData(AgentPolicy.encodePtyData(rawPty))) == rawPty, "AgentPolicy base64 PTY round-trip")
            let oversized = Data(repeating: 0x41, count: AgentPolicy.maxPtyChunk + 1).base64EncodedString()
            var oversizedRejected = false
            do { _ = try AgentPolicy.decodePtyData(oversized) } catch { oversizedRejected = true }
            expect(oversizedRejected, "AgentPolicy rejects oversized PTY chunk")

            var st = AgentStreamReducer.reduce(state: AgentSessionState(), message: catalogMsg)
            expect(st.catalogLoaded && st.selectedAgentId == "agy" && st.selectedCwd == "/workspace/app" && st.selectedMode == "accept-edits" && st.interactionMode == .chat, "AgentStreamReducer applies catalog defaults")

            st = AgentStreamReducer.appendUserPrompt(state: st, runId: "r1", prompt: "Fix bug")
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindSessionInit, conversationId: "conv-99", model: "gemini-2.5")))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindThinkingDelta, text: "Thinking")))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t1", toolName: "read_file", toolSummary: "main.go")))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t1", toolOutput: "a\n")))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t1", toolOutput: "b", toolSuccess: true)))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Fixed:\n```go\nfmt.Println()\n```")))
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r1", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, durationMs: 840, inputTokens: 100, outputTokens: 40, exitCode: 0)))
            let lastMsg = st.messages.last
            expect(st.activeRunId == nil && st.conversationId == "conv-99" && lastMsg?.isStreaming == false && lastMsg?.tools.first?.status == .succeeded && lastMsg?.durationMs == 840, "AgentStreamReducer reduces streaming chat, tools, thinking, and turn_done")
            expect(AgentMarkdownSplitter.split(lastMsg?.text ?? "") == [.text("Fixed:"), .code(language: "go", content: "fmt.Println()")], "AgentMarkdownSplitter splits prose and fenced code")

            st = AgentStreamReducer.selectAgent(state: st, agentId: "tui")
            expect(st.interactionMode == .pty && st.conversationId.isEmpty, "Selecting PTY-only agent switches mode to pty")
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typePtyReady, conversationId: "pty-c1"))
            expect(st.ptyReady && !st.ptyExited && st.conversationId == "pty-c1", "Reducer handles pty_ready")
            st = AgentStreamReducer.reduce(state: st, message: AgentMessage(type: AgentMessage.typePtyExit, exitCode: 130))
            expect(!st.ptyReady && st.ptyExited && st.ptyExitCode == 130, "Reducer handles pty_exit")

            // Stale runId ignoring, mode symmetry on openHistory/selectAgent, PTY generation guard & AgentSendError
            var guardState = AgentStreamReducer.reduce(
                state: AgentSessionState(),
                message: AgentMessage(
                    type: AgentMessage.typeCatalog,
                    catalog: AgentCatalog(
                        agents: [
                            AgentDescriptor(id: "agy", name: "Antigravity CLI", kind: "agy", available: true, supportsStream: true, supportsPty: true, modes: ["accept-edits"], defaultMode: "accept-edits"),
                            AgentDescriptor(id: "tui", name: "PTY Only", kind: "tui", available: true, supportsStream: false, supportsPty: true),
                            AgentDescriptor(id: "chatonly", name: "Chat Only", kind: "chat", available: true, supportsStream: true, supportsPty: false),
                        ],
                        allowedRoots: ["/workspace", "/other"],
                        defaultAgentId: "agy",
                        defaultCwd: "/workspace/app"
                    )
                )
            )
            guardState = AgentStreamReducer.appendUserPrompt(state: guardState, runId: "r-cancel", prompt: "Slow task")
            guardState = AgentStreamReducer.reduce(state: guardState, message: AgentMessage(
                type: AgentMessage.typeEvent, runId: "r-cancel",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-run", toolName: "bash")
            ))
            guardState = AgentStreamReducer.discardActiveRun(state: guardState, error: "Channel failed")
            expect(
                guardState.activeRunId == nil &&
                guardState.discardedRunIds.contains("r-cancel") &&
                guardState.errorBanner == "Channel failed" &&
                guardState.messages.last?.isStreaming == false &&
                guardState.messages.last?.tools.first?.status == .failed,
                "discardActiveRun clears activeRunId, stops streaming, and marks running tools failed"
            )
            let beforeStale = guardState
            for staleMsg in [
                AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindSessionInit, conversationId: "stale-conv")),
                AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost")),
                AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "ghost-t", toolName: "bash")),
                AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "stale-conv-2")),
                AgentMessage(type: AgentMessage.typeError, runId: "r-cancel", error: "stale err"),
            ] {
                guardState = AgentStreamReducer.reduce(state: guardState, message: staleMsg)
            }
            expect(guardState == beforeStale, "Reducer drops all stale events and errors for discarded runId")

            guardState = AgentStreamReducer.appendUserPrompt(state: guardState, runId: "r-hist", prompt: "Before history")
            guardState = AgentStreamReducer.openHistory(
                state: guardState,
                item: AgentHistoryItem(agentId: "tui", cwd: "/workspace/app", conversationId: "hist-tui", title: "TUI Session")
            )
            expect(guardState.interactionMode == .pty && guardState.conversationId == "hist-tui" && guardState.messages.isEmpty, "openHistory enforces PTY mode for PTY-only agent and discards active run")
            guardState = AgentStreamReducer.reduce(state: guardState, message: AgentMessage(
                type: AgentMessage.typeEvent, runId: "r-hist",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost")
            ))
            expect(guardState.messages.isEmpty && guardState.conversationId == "hist-tui", "Late event from pre-history run does not recreate ghost message")

            guardState = AgentStreamReducer.openHistory(
                state: guardState,
                item: AgentHistoryItem(agentId: "chatonly", cwd: "/workspace/app", conversationId: "hist-chat", title: "Chat Session")
            )
            expect(guardState.interactionMode == .chat && guardState.selectedAgentId == "chatonly", "openHistory symmetrically switches back to chat for stream-only agent")

            guardState = AgentStreamReducer.selectAgent(state: guardState, agentId: "tui")
            expect(guardState.interactionMode == .pty, "selectAgent switches to pty for PTY-only agent")
            guardState = AgentStreamReducer.selectAgent(state: guardState, agentId: "chatonly")
            expect(guardState.interactionMode == .chat, "selectAgent symmetrically switches to chat for stream-only agent")

            guardState = AgentStreamReducer.appendUserPrompt(state: guardState, runId: "r-new", prompt: "Before new")
            guardState = AgentStreamReducer.startNewConversation(state: guardState)
            guardState = AgentStreamReducer.reduce(state: guardState, message: AgentMessage(
                type: AgentMessage.typeEvent, runId: "r-new",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost new")
            ))
            expect(guardState.messages.isEmpty && guardState.conversationId.isEmpty, "startNewConversation discards active run and drops late events")

            guardState.ptyGeneration = 3
            guardState.ptyReady = false
            guardState.ptyExited = false
            guardState.ptyLines = []
            guardState.ptyTitle = ""
            expect(
                AgentStreamReducer.applyPtySnapshot(state: guardState, generation: 2, lines: ["stale"], title: "old", markReady: true) == guardState,
                "applyPtySnapshot ignores stale generation"
            )
            guardState = AgentStreamReducer.applyPtySnapshot(state: guardState, generation: 3, lines: ["resized"], title: "", markReady: false)
            expect(guardState.ptyLines == ["resized"] && !guardState.ptyReady, "applyPtySnapshot(markReady: false) updates lines without setting ptyReady")
            guardState = AgentStreamReducer.applyPtySnapshot(state: guardState, generation: 3, lines: ["prompt$"], title: "zsh", markReady: true)
            expect(guardState.ptyLines == ["prompt$"] && guardState.ptyTitle == "zsh" && guardState.ptyReady, "applyPtySnapshot(markReady: true) sets ptyReady for matching generation")
            guardState = AgentStreamReducer.reduce(state: guardState, message: AgentMessage(type: AgentMessage.typePtyExit, exitCode: 0))
            guardState = AgentStreamReducer.applyPtySnapshot(state: guardState, generation: 3, lines: ["prompt$", "exit"], title: "", markReady: true)
            expect(!guardState.ptyReady && guardState.ptyExited && guardState.ptyLines == ["prompt$", "exit"], "applyPtySnapshot never sets ptyReady after pty_exit")

            expect(
                !AgentSendError.channelNotOpen.localizedMessage.isEmpty &&
                AgentSendError.payloadTooLarge(maxBytes: AgentPolicy.maxMessageBytes).localizedMessage.contains("58") &&
                !AgentSendError.encodeFailed.localizedMessage.isEmpty,
                "AgentSendError provides localized error messages"
            )

            // TerminalScreen alt-screen (?1049h/l), DECSTBM scroll region, CSI L/M/@/P/X/d, ESC M
            let altScreen = TerminalScreen(cols: 40, rows: 5)
            altScreen.write(Data("m0\r\nm1\r\nm2\r\nm3\r\nm4\r\nm5".utf8))
            altScreen.write(Data("\u{1B}[?1049h\u{1B}[1;1HALT1\r\nALT2".utf8))
            let inAlt = altScreen.snapshot()
            expect(inAlt.inAltScreen && inAlt.lines == ["ALT1", "ALT2"], "TerminalScreen enters alt-screen isolating scrollback")
            altScreen.write(Data("\u{1B}[?1049l".utf8))
            let outAlt = altScreen.snapshot()
            expect(!outAlt.inAltScreen && outAlt.lines == ["m0", "m1", "m2", "m3", "m4", "m5"], "TerminalScreen restores main screen and scrollback after ?1049l")

            let regScreen = TerminalScreen(cols: 30, rows: 5)
            regScreen.write(Data("HDR\r\nR1\r\nR2\r\nR3\r\nFTR".utf8))
            regScreen.write(Data("\u{1B}[2;4r\u{1B}[4;1H\nR4".utf8))
            expect(regScreen.snapshot().lines == ["HDR", "R2", "R3", "R4", "FTR"], "TerminalScreen honors DECSTBM scroll region")
            regScreen.write(Data("\u{1B}[2;1H\u{1B}[1LINS".utf8))
            expect(regScreen.snapshot().lines == ["HDR", "INS", "R2", "R3", "FTR"], "TerminalScreen handles CSI L insert lines")
            regScreen.write(Data("\u{1B}[2;1H\u{1B}[1M".utf8))
            expect(regScreen.snapshot().lines == ["HDR", "R2", "R3", "", "FTR"], "TerminalScreen handles CSI M delete lines")
            regScreen.write(Data("\u{1B}[2;1H\u{1B}MTOP".utf8))
            expect(regScreen.snapshot().lines == ["HDR", "TOP", "R2", "R3", "FTR"], "TerminalScreen handles ESC M reverse index")
            let chScreen = TerminalScreen(cols: 20, rows: 5)
            chScreen.write(Data("abcdef\u{1B}[1;3H\u{1B}[2@XY\u{1B}[1;3H\u{1B}[2P\u{1B}[1;2H\u{1B}[2X\u{1B}[3d\u{1B}[1Gline3\u{1B}Pignored-dcs\u{1B}\\OK".utf8))
            expect(chScreen.snapshot().lines == ["a  def", "", "line3OK"], "TerminalScreen handles CSI @/P/X/d and absorbs DCS control strings")

            // Cross-platform AgentPathHelper (POSIX + Windows paths)
            expect(AgentPathHelper.lastComponent(of: "/Users/dev/WorkSpace/app/") == "app", "AgentPathHelper extracts POSIX last component")
            expect(AgentPathHelper.lastComponent(of: "C:\\Users\\dev\\WorkSpace\\app\\") == "app", "AgentPathHelper extracts Windows last component")
            expect(AgentPathHelper.parentPath(of: "/Users/dev/WorkSpace/app", withinRoots: ["/Users/dev/WorkSpace"]) == "/Users/dev/WorkSpace", "AgentPathHelper navigates up inside POSIX root")
            expect(AgentPathHelper.parentPath(of: "/Users/dev/WorkSpace", withinRoots: ["/Users/dev/WorkSpace"]) == nil, "AgentPathHelper blocks escaping above POSIX root")
            expect(AgentPathHelper.parentPath(of: "C:\\Users\\dev\\WorkSpace\\app", withinRoots: ["C:\\Users\\dev\\WorkSpace"]) == "C:\\Users\\dev\\WorkSpace", "AgentPathHelper navigates up inside Windows root")
            expect(AgentPathHelper.parentPath(of: "C:\\Users\\dev\\WorkSpace", withinRoots: ["C:\\Users\\dev\\WorkSpace"]) == nil, "AgentPathHelper blocks escaping above Windows root")
        }

        try verifyAgentCliFixes()
        try await verifyUpdateMirrorPolicy()
        try verifyRemoteHostUpdate()
        try verifyPasswordAuthModelsAndErrors()
        try verifyAgentHistoryMessagesRestore()
        try verifyAgentModelEffortAndSlashCommands()
        verifyAgentMarkdownParser()
        verifyAgentProjectTree()

        print("DeskPeerCoreVerify: all checks passed")
    }

    private static func verifyAgentCliFixes() throws {
        // 1. AgentPathHelper Windows drive root & Unix root
        expect(AgentPathHelper.isPath("C:\\workspace", withinRoot: "C:\\"), "AgentPathHelper matches Windows drive root C:\\")
        expect(AgentPathHelper.isPath("C:/workspace/sub", withinRoot: "C:\\"), "AgentPathHelper matches mixed slash under C:\\")
        expect(!AgentPathHelper.isPath("D:\\workspace", withinRoot: "C:\\"), "AgentPathHelper rejects different Windows drive")
        expect(!AgentPathHelper.isPath("C:\\work2", withinRoot: "C:\\work"), "AgentPathHelper enforces Windows boundary")
        expect(AgentPathHelper.isPath("/Users/dev/app", withinRoot: "/"), "AgentPathHelper matches Unix root /")
        expect(!AgentPathHelper.isPath("/workspace2", withinRoot: "/workspace"), "AgentPathHelper enforces Unix boundary")

        // 2. Additive wire contract & omitempty safety
        let minAgent = try Wire.decoder.decode(AgentDescriptor.self, from: Data(#"{"id":"claude","name":"Claude Code","available":true}"#.utf8))
        expect(!minAgent.disabled, "AgentDescriptor defaults disabled=false")
        expect(minAgent.statusReason.isEmpty, "AgentDescriptor defaults statusReason empty")
        expect(minAgent.isSelectable, "AgentDescriptor isSelectable=true when available && !disabled")

        let disAgent = try Wire.decoder.decode(AgentDescriptor.self, from: Data(#"{"id":"codex","name":"Codex","available":true,"disabled":true,"status_reason":"Disabled in host settings"}"#.utf8))
        expect(disAgent.disabled, "AgentDescriptor decodes disabled=true")
        expect(disAgent.statusReason == "Disabled in host settings", "AgentDescriptor decodes status_reason")
        expect(!disAgent.isSelectable, "Disabled AgentDescriptor is not selectable")

        let emptyWs = try Wire.decoder.decode(AgentDiscoveredWorkspace.self, from: Data("{}".utf8))
        expect(emptyWs.path.isEmpty && emptyWs.agentIds.isEmpty && !emptyWs.allowed && emptyWs.sessionCount == 0 && emptyWs.lastUsedAt == 0, "AgentDiscoveredWorkspace decodes empty JSON safely")

        let richCat = try Wire.decoder.decode(AgentCatalog.self, from: Data("""
        {
          "agents":[{"id":"claude","name":"Claude Code","available":true,"supports_stream":true,"supports_pty":true}],
          "allowed_roots":["/workspace"],
          "default_agent_id":"claude",
          "default_cwd":"/workspace",
          "discovered_workspaces":[{"path":"/workspace/repo","agent_ids":["claude"],"allowed":true,"session_count":3,"last_used_at":1765001000}],
          "can_manage_roots":true,
          "recent_sessions":[{"agent_id":"claude","cwd":"/workspace","conversation_id":"c1","title":"Native","source":"native","archived":true}]
        }
        """.utf8))
        expect(richCat.canManageRoots, "AgentCatalog decodes can_manage_roots")
        expect(richCat.discoveredWorkspaces.count == 1, "AgentCatalog decodes discovered_workspaces")
        expect(richCat.discoveredWorkspaces[0].sessionCount == 3, "AgentDiscoveredWorkspace decodes session_count")
        expect(richCat.recentSessions[0].source == "native", "AgentHistoryItem decodes source")
        expect(richCat.recentSessions[0].archived, "AgentHistoryItem decodes archived")
        let legacyHistory = try Wire.decoder.decode(AgentHistoryItem.self, from: Data(#"{"agent_id":"claude","cwd":"/workspace","conversation_id":"legacy"}"#.utf8))
        expect(!legacyHistory.archived, "AgentHistoryItem defaults archived=false for legacy hosts")

        let refreshWire = try Wire.encoder.encode(AgentMessage(type: AgentMessage.typeCatalog, requestId: "r1", refresh: true))
        let refreshMsg = try Wire.decoder.decode(AgentMessage.self, from: refreshWire)
        expect(refreshMsg.refresh == true, "AgentMessage round-trips refresh=true")
        expect(AgentMessage.typeAddRoot == "add_root", "AgentMessage.typeAddRoot matches wire value")

        // 3. Empty state guards
        let emptyAg = AgentSessionState()
        expect(!emptyAg.hasSelectableAgent, "Empty state has no selectable agent")
        expect(!emptyAg.canUseChat, "Empty state disables chat")
        expect(!emptyAg.canUsePty, "Empty state disables pty")
        expect(!emptyAg.canSendPrompt, "Empty state disables send")

        var adv = AgentStreamReducer.reduce(
            state: emptyAg,
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                catalog: AgentCatalog(
                    agents: [
                        AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true),
                        AgentDescriptor(id: "codex", name: "OpenAI Codex", available: true, supportsStream: true, supportsPty: true),
                        AgentDescriptor(id: "off", name: "Off CLI", available: true, disabled: true, statusReason: "Disabled in host settings", supportsStream: true, supportsPty: true),
                        AgentDescriptor(id: "ptyonly", name: "PTY Only", available: true, supportsStream: false, supportsPty: true),
                        AgentDescriptor(id: "chatonly", name: "Chat Only", available: true, supportsStream: true, supportsPty: false),
                    ],
                    allowedRoots: ["/workspace"],
                    defaultAgentId: "claude",
                    defaultCwd: "/workspace"
                )
            )
        )
        adv = AgentStreamReducer.selectAgent(state: adv, agentId: "off")
        expect(adv.selectedAgentId == "claude", "selectAgent ignores disabled agent")
        adv = AgentStreamReducer.openHistory(state: adv, item: AgentHistoryItem(agentId: "off", cwd: "/workspace", conversationId: "c-off"))
        expect(adv.selectedAgentId == "claude", "openHistory rejects disabled agent")
        expect(adv.errorBanner?.contains("Disabled in host settings") == true, "openHistory reports disabled statusReason")

        // 4. Run-less typeError preserves active streaming run
        adv = AgentStreamReducer.appendUserPrompt(state: adv, runId: "r-live", prompt: "Check repo")
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t1", toolName: "bash")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeError, error: "list_dirs failed"))
        expect(adv.activeRunId == "r-live", "Run-less typeError keeps activeRunId")
        expect(adv.messages.last?.isStreaming == true, "Run-less typeError keeps streaming state")
        expect(adv.messages.last?.tools.first?.status == .running, "Run-less typeError keeps tool running")
        expect(adv.errorBanner == "list_dirs failed", "Run-less typeError sets errorBanner")

        // 5. Parallel tool isolation + cumulative output dedup + split chunk join + 64 KiB cap
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t2", toolName: "grep", toolOutput: "m1")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t2", toolOutput: "m1\nm2")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t2", toolOutput: "m1\nm2\nend", toolSuccess: true)))
        expect(adv.messages.last?.tools.count == 2, "Parallel unknown toolId creates second tool")
        expect(adv.messages.last?.tools[0].status == .running, "Parallel tool does not hijack running t1")
        expect(adv.messages.last?.tools[1].output == "m1\nm2\nend", "Cumulative tool updates deduplicate prefix cleanly")

        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "", toolOutput: "hel")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t1", toolOutput: "lo", toolSuccess: true)))
        expect(adv.messages.last?.tools[0].output == "hello", "tool_end joins split chunks without spurious newline")

        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-dots", toolName: "test")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-dots", toolOutput: ".")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-dots", toolOutput: ".")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-dots", toolOutput: ".")))
        expect(adv.messages.last?.tools.first(where: { $0.id == "t-dots" })?.output == "...", "kindToolUpdate preserves repeated identical '.' chunks")

        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-ok", toolName: "test")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-ok", toolOutput: "ok\n")))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-ok", toolOutput: "ok\n")))
        expect(adv.messages.last?.tools.first(where: { $0.id == "t-ok" })?.output == "ok\nok\n", "kindToolUpdate preserves repeated identical 'ok\\n' chunks")
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t-ok", toolOutput: "ok\nok\n", toolSuccess: true)))
        expect(adv.messages.last?.tools.first(where: { $0.id == "t-ok" })?.output == "ok\nok\n", "kindToolEnd still deduplicates final identical output")

        let hugeOut = String(repeating: "日志0123456789\n", count: 5000)
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-cap", toolName: "sh", toolOutput: hugeOut)))
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-cap", toolOutput: "END_CAP")))
        let cappedOut = adv.messages.last?.tools.first(where: { $0.id == "t-cap" })?.output ?? ""
        expect(cappedOut.utf8.count <= AgentStreamReducer.maxToolOutputBytes, "tool output capped at 64 KiB")
        expect(cappedOut.hasSuffix("END_CAP"), "tool output keeps tail when capped")

        let hugeThinking = String(repeating: "思考过程ABCD", count: 12000)
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindThinkingDelta, text: hugeThinking)))
        let thinkingLen = adv.messages.last?.thinking.utf8.count ?? 0
        expect(thinkingLen <= AgentStreamReducer.maxThinkingBytes, "thinking capped at maxThinkingBytes")

        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, exitCode: 0)))

        // 6. Per-message agentName survives agent switch + prepareForReconnect preserves conversation
        adv = AgentStreamReducer.selectAgent(state: adv, agentId: "codex")
        adv = AgentStreamReducer.appendUserPrompt(state: adv, runId: "r-codex", prompt: "Second")
        let a1 = adv.messages.first(where: { $0.runId == "r-live" && $0.role == .assistant })
        let a2 = adv.messages.first(where: { $0.runId == "r-codex" && $0.role == .assistant })
        expect(a1?.agentName == "Claude Code", "First assistant keeps original agentName")
        expect(a2?.agentName == "OpenAI Codex", "Second assistant gets new agentName")

        let recon = AgentStreamReducer.prepareForReconnect(state: adv)
        expect(recon.messages.count == adv.messages.count && recon.selectedAgentId == "codex" && recon.activeRunId == nil, "prepareForReconnect preserves messages/agent while settling activeRunId")

        // 7. kindError discards runId so trailing turn_done after New Chat is ignored
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-codex", event: AgentStreamEvent(kind: AgentStreamEvent.kindError, error: "boom")))
        expect(adv.discardedRunIds.contains("r-codex") && adv.activeRunId == nil, "kindError inserts runId into discardedRunIds")
        adv = AgentStreamReducer.startNewConversation(state: adv)
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-codex", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "ghost")))
        expect(adv.messages.isEmpty && adv.conversationId.isEmpty, "Trailing turn_done after kindError+NewChat never creates ghost message")

        // 8. pty_ready clears errorBanner+ptyError; PTY->Chat clears pty* state; addingRootPath auto-selects newly allowed root
        adv = AgentStreamReducer.selectAgent(state: adv, agentId: "ptyonly")
        adv.ptyError = "err"
        adv.errorBanner = "err"
        adv.ptyTitle = "old"
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(type: AgentMessage.typePtyReady, conversationId: "p1"))
        expect(adv.ptyReady && adv.ptyError == nil && adv.errorBanner == nil, "pty_ready clears ptyError and errorBanner")
        adv = AgentStreamReducer.selectAgent(state: adv, agentId: "chatonly")
        expect(adv.interactionMode == .chat && !adv.ptyReady && adv.ptyTitle.isEmpty && adv.ptyLines.isEmpty, "PTY-only -> Chat-only clears pty* state")

        adv.addingRootPath = "/new-repo"
        adv = AgentStreamReducer.reduce(state: adv, message: AgentMessage(
            type: AgentMessage.typeCatalog,
            catalog: AgentCatalog(
                agents: [AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true)],
                allowedRoots: ["/workspace", "/new-repo"],
                defaultAgentId: "claude",
                defaultCwd: "/workspace"
            )
        ))
        expect(adv.selectedCwd == "/new-repo" && adv.addingRootPath == nil, "Catalog after add_root auto-selects newly authorized root")

        // 9. TerminalScreen.clear preserves OSC title & alt-screen; reset performs full teardown
        let titleScreen = TerminalScreen(cols: 40, rows: 10)
        titleScreen.write(Data("\u{1B}]2;agent-title\u{07}hi".utf8))
        expect(titleScreen.snapshot().title == "agent-title", "TerminalScreen captures OSC title")
        titleScreen.clear()
        expect(titleScreen.snapshot().title == "agent-title", "TerminalScreen.clear preserves OSC title")
        expect(titleScreen.snapshot().lines.joined().trimmingCharacters(in: .whitespaces).isEmpty, "TerminalScreen.clear wipes grid")
        titleScreen.reset()
        expect(titleScreen.snapshot().title.isEmpty, "TerminalScreen.reset clears OSC title")

        // 10. SignalErrorFormatter localizes Agent CLI & Remote Shell host rejections
        expect(SignalErrorFormatter.format("Remote Agent CLI mode is not enabled on this device.").contains("Agent CLI"), "SignalErrorFormatter localizes disabled Agent CLI")
        expect(SignalErrorFormatter.format("External guest access to Agent CLI is disabled on this device.").contains("外部访客"), "SignalErrorFormatter localizes guest Agent CLI denial")
        expect(SignalErrorFormatter.format("No enabled and available Agent CLIs on this device.").contains("白名单"), "SignalErrorFormatter localizes no enabled Agent CLI")
        expect(SignalErrorFormatter.format("Agent CLI policy could not be loaded on this device.").contains("策略配置"), "SignalErrorFormatter localizes Agent CLI policy load error")
        expect(SignalErrorFormatter.format("Remote Shell mode is not enabled on this device.").contains("Shell"), "SignalErrorFormatter localizes disabled Remote Shell")
        expect(SignalErrorFormatter.format("External guest access to Remote Shell is disabled on this device.").contains("Shell"), "SignalErrorFormatter localizes guest Remote Shell denial")

        // 11. Remote Shell wire contract & helpers
        expect(SessionKind.normalize("shell") == .shell && SessionKind.normalize("SHELL") == .shell, "SessionKind normalizes shell")
        let shellPerms = Permissions.shellOnly()
        expect(!shellPerms.screen && !shellPerms.mouse && !shellPerms.keyboard && shellPerms.clipboard && !shellPerms.clipboardFiles && !shellPerms.files && !shellPerms.audioSystem && !shellPerms.audioMic && shellPerms.terminal && !shellPerms.agentCLI, "Permissions.shellOnly matches exact contract")
        expect(SessionAcceptPayload(accepted: true, sessionKind: Wire.sessionKindShell).isShellSession, "SessionAcceptPayload.isShellSession recognizes shell")

        let shellsMsg = TerminalMessage(
            type: Wire.terminalMsgShells,
            requestId: "req-1",
            shellId: "pwsh",
            defaultShell: "pwsh",
            shells: [ShellProfile(id: "pwsh", name: "PowerShell 7", path: "C:\\pwsh.exe", isDefault: true)],
            canManageShells: true
        )
        let encShells = try! JSONEncoder().encode(shellsMsg)
        let decShells = try! JSONDecoder().decode(TerminalMessage.self, from: encShells)
        expect(decShells.type == "shells" && decShells.requestId == "req-1" && decShells.shellId == "pwsh" && decShells.defaultShell == "pwsh" && decShells.canManageShells == true && decShells.shells?.first?.isDefault == true, "TerminalMessage shells wire round-trip matches contract")
        expect(TerminalFramePolicy.shouldAcceptFrame(messageRequestId: "req-2", activeRequestId: "req-2"), "Matching requestId accepted")
        expect(!TerminalFramePolicy.shouldAcceptFrame(messageRequestId: "req-1", activeRequestId: "req-2"), "Stale requestId dropped")
        expect(TerminalFramePolicy.shouldAcceptFrame(messageRequestId: "", activeRequestId: "req-2"), "Legacy empty requestId accepted")
        expect(TerminalInputHelper.encodeCtrlText("c") == Data([0x03]) && TerminalInputHelper.encodeCtrlText("[") == Data([0x1B]) && TerminalInputHelper.encodeCtrlText("中") == nil, "TerminalInputHelper encodes Ctrl bytes safely")
        expect(TerminalErrorText.localized(code: "shell_not_available", fallback: nil).contains("Shell"), "TerminalErrorText localizes shell_not_available")

        // 12. Agent CLI CR v2 regressions (1.1, 1.2/1.3, 1.4, 1.5, 1.6, 2.2, 2.4)
        let crCatA = AgentCatalog(
            agents: [AgentDescriptor(id: "claude", name: "Claude", available: true, supportsStream: true, supportsPty: true)],
            allowedRoots: ["/work/a", "/work/b"],
            defaultAgentId: "claude",
            defaultCwd: "/work/a",
            recentSessions: [AgentHistoryItem(agentId: "claude", cwd: "/work/a", conversationId: "conv-1", title: "Old", updatedAt: 100)]
        )
        var cr = AgentStreamReducer.reduce(state: AgentSessionState(), message: AgentMessage(type: AgentMessage.typeCatalog, catalog: crCatA))
        cr.conversationId = "conv-1"
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: crCatA))
        expect(cr.conversationId == "conv-1", "1.1: unchanged agent/cwd preserves conversationId")
        let crCatB = AgentCatalog(agents: crCatA.agents, allowedRoots: ["/work/b"], defaultAgentId: "claude", defaultCwd: "/work/b", recentSessions: [])
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: crCatB))
        expect(cr.selectedCwd == "/work/b" && cr.conversationId.isEmpty && cr.recentSessions.isEmpty, "1.1 & 1.6: changed cwd clears conversationId and empty recentSessions replaces old list")

        cr.dirsByPath[AgentPathHelper.normalizedKey("/work/b")] = [AgentDirEntry(name: "sub", path: "/work/b/sub")]
        cr.addingRootPath = "/var/link-repo"
        let crCatSym = AgentCatalog(agents: crCatA.agents, allowedRoots: ["/work/b", "/private/var/link-repo"], defaultAgentId: "claude", defaultCwd: "/work/b")
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: crCatSym))
        expect(cr.selectedCwd == "/private/var/link-repo" && cr.dirsByPath.isEmpty, "1.2 & 1.3: symlink add_root matches newly added root and invalidates dirsByPath")

        cr = AgentStreamReducer.beginListDirs(state: cr, cwd: "/private/var/link-repo", requestId: "d-1")
        cr = AgentStreamReducer.beginListDirs(state: cr, cwd: "/private/var/link-repo/sub", requestId: "d-2")
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeDirs, requestId: "d-1", cwd: "/private/var/link-repo", dirs: [AgentDirEntry(name: "stale", path: "/private/var/link-repo/stale")]))
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeError, requestId: "d-1", error: "stale err"))
        expect(cr.dirsByPath.isEmpty && cr.isLoadingDirs && cr.errorBanner == nil, "1.4: out-of-order dirs and stale list_dirs errors are dropped")
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeDirs, requestId: "d-2", cwd: "/private/var/link-repo/sub", dirs: [AgentDirEntry(name: "fresh", path: "/private/var/link-repo/sub/fresh")]))
        expect(!cr.isLoadingDirs && cr.currentDirEntries.first?.name == "fresh", "1.4: matching dirs request updates cache")

        expect(AgentPathHelper.pathsEqual("C:\\Users\\Dev\\Repo\\", "c:/users/dev/repo"), "1.5: Windows path normalization is case/slash-insensitive")
        expect(AgentPathHelper.pathsEqual("\\\\?\\C:\\Work\\App", "C:/work/app/"), "1.5: Windows extended prefix normalized")
        expect(!AgentPathHelper.pathsEqual("/Users/Alice/Repo", "/Users/alice/Repo"), "1.5: POSIX path comparison remains case-sensitive")

        cr = AgentStreamReducer.startNewConversation(state: cr)
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeEvent, runId: "orphan", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost")))
        expect(cr.messages.isEmpty, "2.2: refuses to spawn bubble when activeRunId == nil")
        cr = AgentStreamReducer.appendUserPrompt(state: cr, runId: "active-1", prompt: "hi")
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeEvent, runId: "wrong-1", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "wrong")))
        expect(cr.messages.last?.text == "", "2.2: rejects event with mismatched runId")
        cr = AgentStreamReducer.reduce(state: cr, message: AgentMessage(type: AgentMessage.typeEvent, runId: "active-1", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, exitCode: 0)))
        expect(cr.discardedRunIds.contains("active-1"), "2.2: records runId on turn_done")
        for i in 0..<40 {
            cr = AgentStreamReducer.appendUserPrompt(state: cr, runId: "cap-\(i)", prompt: "p")
            cr = AgentStreamReducer.startNewConversation(state: cr)
        }
        expect(cr.discardedRunIds.count <= 32, "2.2: discardedRunIds bounded to 32")

        let allAgentCodes = [
            "disabled", "forbidden", "frame_too_large", "conversation_not_allowed", "pty_input_backpressure",
            "no_allowed_roots", "workspace_not_allowed", "agent_not_allowed", "stream_not_supported",
            "pty_not_supported", "run_already_active", "pty_not_active", "no_active_console_user",
            "too_many_requests", "invalid_workspace", "policy_error", "agent_not_enabled",
            "invalid_message", "pty_resize_failed", "invalid_pty_input"
        ]
        for code in allAgentCodes {
            expect(AgentErrorText.localized(code: code, fallback: "RAW") != "RAW", "2.4: localized error mapped for \(code)")
        }

        // 13. VT alt-screen clear, CSI L/M col reset, CJK width & combining marks (3.1, 3.2)
        let vt3 = TerminalScreen(cols: 20, rows: 6)
        vt3.write(Data("line1\r\nline2\r\nline3\r\nline4\r\nline5\r\nline6\r\nline7\r\nline8".utf8))
        vt3.write(Data("\u{1B}[?1049halt".utf8))
        vt3.clear()
        expect(vt3.snapshot().inAltScreen, "3.1: clear() preserves alt-screen mode")
        vt3.write(Data("\u{1B}[?1049l".utf8))
        expect(vt3.snapshot().lines.contains("line1"), "3.1: alt-screen clear preserves main scrollback")
        vt3.reset()
        vt3.write(Data("abcde\u{1B}[1L".utf8))
        expect(vt3.snapshot().cursorCol == 0, "3.1: CSI L resets cursorCol to 0")
        vt3.write(Data("xyz\u{1B}[1M".utf8))
        expect(vt3.snapshot().cursorCol == 0, "3.1: CSI M resets cursorCol to 0")

        let cjk = TerminalScreen(cols: 24, rows: 6)
        cjk.write(Data("你好A".utf8))
        expect(cjk.snapshot().lines.first == "你好A" && cjk.snapshot().cursorCol == 5, "3.2: CJK characters occupy 2 cells each")
        let clipVt = TerminalScreen(cols: 24, rows: 6)
        let prefix19 = String(repeating: "a", count: 19)
        clipVt.write(Data((prefix19 + "你").utf8))
        clipVt.resize(cols: 20, rows: 6)
        expect(clipVt.snapshot().lines.first == prefix19, "3.2: resize clears split wide glyph at right edge")
        let comb = TerminalScreen(cols: 24, rows: 6)
        comb.write(Data("e\u{0301}x".utf8))
        expect(comb.snapshot().cursorCol == 2, "3.2: combining mark has width 0")

        // 14. Background policy channel readiness (4.3) & GuestSession reuse (4.4)
        expect(!SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: true, agentChannelPresent: true, agentChannelOpen: false, shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false), "4.3: agent mode requires open agent channel")
        expect(!SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false, shellOrHeadlessMode: true, terminalChannelPresent: true, terminalChannelOpen: false), "4.3: shell mode requires open terminal channel")
        expect(SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false, shellOrHeadlessMode: true, terminalChannelPresent: true, terminalChannelOpen: true), "4.3: shell mode healthy when ICE & terminal channel open")
        let gNow: Int64 = 1_700_000_000
        let gs = GuestSession(deviceId: "guest-1", token: "t", target: Device(id: "d1", name: "Host", platform: "darwin"), code: "123456789", expiresAt: gNow + 300, allowUnattended: true)
        expect(gs.isValid(forCode: "123-456-789", nowSeconds: gNow) && !gs.isValid(forCode: "123456789", nowSeconds: gNow + 295), "4.4: GuestSession validates code and expiry before reuse")

        // 15. Dual-Pane File Transfer Protocol, Chunk Reassembly, Breadcrumbs, Traversal Guard, Transfer Queue & Background Policy
        do {
            // SessionKind.files & wire constants & FilesOnly permissions
            expect(SessionKind.normalize("files") == .files && SessionKind.normalize(" FILES ") == .files, "SessionKind normalizes files")
            expect(Wire.sessionKindFiles == "files" && Wire.capabilityFiles == "files" && Wire.controlFilesMode == "files.mode" && DataChannelLabels.fs == "fs", "Files wire constants match Go")
            let fp = Permissions.filesOnly()
            expect(fp.files && !fp.screen && !fp.mouse && !fp.keyboard && !fp.clipboard && !fp.clipboardFiles && !fp.audioSystem && !fp.audioMic && !fp.terminal && !fp.agentCLI, "Permissions.filesOnly sets files=true only")
            expect(SessionAcceptPayload(accepted: true, sessionKind: "files").isFilesSession && !SessionAcceptPayload(accepted: true, sessionKind: "desktop").isFilesSession, "SessionAcceptPayload.isFilesSession checks files kind")

            let ctrlProg = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"file.progress","file_id":"0123456789abcdef0123456789abcdef","file_name":"a.txt","file_path":"/tmp/a.txt","file_done":true,"sent":12,"total":12}"#.utf8))
            expect(ctrlProg.type == ControlMessageType.fileProgress && ctrlProg.fileDone == true && ctrlProg.filePath == "/tmp/a.txt" && ctrlProg.sent == 12, "ControlMessage decodes file.progress")
            let clipOffer = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"clipboard.files.offer","clipboard_offer_id":"off-1","file_count":2,"total":2048,"clipboard_files":[{"name":"report.pdf","size":1024},{"name":"docs","is_dir":true}]}"#.utf8))
            expect(clipOffer.type == ControlMessageType.clipboardFilesOffer && clipOffer.clipboardOfferId == "off-1" && clipOffer.fileCount == 2 && clipOffer.clipboardFiles?.count == 2 && clipOffer.clipboardFiles?[1].isDir == true && clipOffer.clipboardFiles?[1].size == 0, "ControlMessage decodes clipboard.files.offer with omitempty")
            let clipReady = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"clipboard.files.ready","clipboard_batch_id":"batch-1","enabled":true}"#.utf8))
            expect(clipReady.type == ControlMessageType.clipboardFilesReady && clipReady.clipboardBatchId == "batch-1" && clipReady.enabled == true && clipReady.clipboardHash == nil, "ControlMessage decodes clipboard.files.ready")
            let clipApplied = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"clipboard.applied","clipboard_hash":"abcd1234","enabled":true}"#.utf8))
            expect(clipApplied.type == ControlMessageType.clipboardApplied && clipApplied.clipboardHash == "abcd1234" && clipApplied.enabled == true, "ControlMessage decodes clipboard.applied")
            let hostStatsFull = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"video.stats","host_video_stats":{"encoder":"nvenc-d3d11","capture":"dxgi-d3d11-zerocopy","serialized":true,"target_fps":60,"encode_fps":60.0,"capture_fps":12.5,"repeat_fps":47.5,"empty_packets":1,"pipe_dropped":4,"encode_mean_ms":1.4,"encode_p95_ms":2.3,"capture_mean_ms":2.1,"bitrate_kbps":66355}}"#.utf8))
            expect(hostStatsFull.type == ControlMessageType.videoStats && hostStatsFull.hostVideoStats?.encoder == "nvenc-d3d11" && hostStatsFull.hostVideoStats?.serialized == true && hostStatsFull.hostVideoStats?.emptyPackets == 1 && hostStatsFull.hostVideoStats?.pipeDropped == 4 && hostStatsFull.hostVideoStats?.bitrateKbps == 66355, "ControlMessage decodes full video.stats")
            let hostStatsSparse = try Wire.decoder.decode(ControlMessage.self, from: Data(#"{"type":"video.stats","host_video_stats":{"encoder":"libsvtav1","encode_fps":58.2}}"#.utf8))
            expect(hostStatsSparse.hostVideoStats?.encoder == "libsvtav1" && hostStatsSparse.hostVideoStats?.serialized == false && hostStatsSparse.hostVideoStats?.emptyPackets == 0 && hostStatsSparse.hostVideoStats?.pipeDropped == 0 && hostStatsSparse.hostVideoStats?.capture == "", "ControlMessage decodes sparse video.stats with Go omitempty")

            // FSMessage JSON round-trip + Go omitempty minimal decode
            let helloMsg = FSMessage(
                type: FSMessageType.hello,
                requestId: "req-h1",
                ok: true,
                platform: "windows",
                deviceName: "Work-PC",
                separator: "\\",
                homeDir: "C:\\Users\\Alice",
                downloadDir: "C:\\Users\\Alice\\Downloads",
                roots: [
                    FSRoot(id: "all_disks", label: "All Disks", path: "", kind: "all"),
                    FSRoot(id: "drive_c", label: "C:\\", path: "C:\\", kind: "drive", totalBytes: 500_000_000_000, freeBytes: 120_000_000_000),
                ]
            )
            let helloData = try Wire.encoder.encode(helloMsg)
            let helloDec = try Wire.decoder.decode(FSMessage.self, from: helloData)
            expect(helloDec == helloMsg && helloDec.isOK && helloDec.roots?.count == 2 && helloDec.roots?[1].freeBytes == 120_000_000_000, "FSMessage hello round-trips cleanly")

            let minEntry = try Wire.decoder.decode(FSEntry.self, from: Data(#"{"name":"readme.md","path":"/readme.md","is_dir":false,"size":42,"mod_time":1700000000}"#.utf8))
            expect(!minEntry.hidden && !minEntry.readOnly && minEntry.size == 42, "FSEntry decodes Go omitempty fields safely")
            let minAck = try Wire.decoder.decode(FSMessage.self, from: Data(#"{"type":"download_ack","transfer_id":"tid-1","ok":true,"file_count":3,"total_bytes":4096,"empty_dirs":["empty/sub"]}"#.utf8))
            expect(minAck.isOK && minAck.transferId == "tid-1" && minAck.fileCount == 3 && minAck.totalBytes == 4096 && minAck.emptyDirs == ["empty/sub"], "FSMessage download_ack decodes cleanly")

            // Binary file frame round-trip including dest_dir, rel_path, transfer_id
            let fileId = "0123456789abcdef0123456789abcdef"
            let sha = String(repeating: "a", count: 64)
            let manifest = FileTransferManifest(
                id: fileId,
                name: "report.pdf",
                size: 1024,
                sha256: sha,
                modified: "2026-12-06T12:00:00Z",
                destDir: "/Users/foo/Desktop",
                relPath: "docs/report.pdf",
                transferId: "tx-99"
            )
            let mFrame = try FileTransferWire.encodeManifest(manifest)
            expect(mFrame.first == FileTransferWire.frameManifest, "Manifest frame starts with byte 1")
            if case .manifest(let mDec) = try FileTransferWire.decodeFrame(mFrame) {
                expect(mDec == manifest && mDec.destDir == "/Users/foo/Desktop" && mDec.relPath == "docs/report.pdf" && mDec.transferId == "tx-99", "Manifest frame round-trips extended fields")
            } else {
                expect(false, "Expected manifest frame")
            }
            let payloadBytes = Data([0xDE, 0xAD, 0xBE, 0xEF])
            let cFrame = try FileTransferWire.encodeChunk(id: fileId, offset: 65536, payload: payloadBytes)
            expect(cFrame.count == FileTransferWire.chunkHeaderSize + 4, "Chunk frame has exact 41-byte header + payload")
            if case .chunk(let cid, let off, let pl) = try FileTransferWire.decodeFrame(cFrame) {
                expect(cid == fileId && off == 65536 && pl == payloadBytes, "Chunk frame decodes ID, big-endian offset, and payload")
            } else {
                expect(false, "Expected chunk frame")
            }
            if case .complete(let comp) = try FileTransferWire.decodeFrame(try FileTransferWire.encodeComplete(FileTransferComplete(id: fileId))) {
                expect(comp.id == fileId, "Complete frame round-trips")
            } else {
                expect(false, "Expected complete frame")
            }
            if case .cancel(let canc) = try FileTransferWire.decodeFrame(try FileTransferWire.encodeCancel(FileTransferCancel(id: fileId, reason: "user"))) {
                expect(canc.id == fileId && canc.reason == "user", "Cancel frame round-trips")
            } else {
                expect(false, "Expected cancel frame")
            }

            // Chunked list reassembly (out-of-order + interleaved request IDs)
            var assembler = FSListAssembler()
            let e0 = FSEntry(name: "a.txt", path: "/a.txt", isDir: false, size: 1, modTime: 1)
            let e1 = FSEntry(name: "b.txt", path: "/b.txt", isDir: false, size: 2, modTime: 2)
            let e2 = FSEntry(name: "c.txt", path: "/c.txt", isDir: false, size: 3, modTime: 3)
            expect(assembler.add(FSMessage(type: FSMessageType.list, requestId: "r-single", entries: [e0], chunkIdx: 0, chunkCnt: 1)) == [e0], "Single-chunk list resolves immediately")
            expect(assembler.add(FSMessage(type: FSMessageType.list, requestId: "r-multi", entries: [e2], chunkIdx: 2, chunkCnt: 3)) == nil, "Chunk 2/3 waits")
            expect(assembler.add(FSMessage(type: FSMessageType.list, requestId: "r-multi", entries: [e0], chunkIdx: 0, chunkCnt: 3)) == nil, "Chunk 0/3 waits")
            let assembled = assembler.add(FSMessage(type: FSMessageType.list, requestId: "r-multi", entries: [e1], chunkIdx: 1, chunkCnt: 3))
            expect(assembled == [e0, e1, e2], "Chunked list reassembles strictly in chunkIdx order")

            // Windows & POSIX breadcrumbs
            let winCrumbs = FSPathHelper.buildBreadcrumbs(path: "E:\\Desktop\\Docs", separator: "\\", allLabel: "All")
            expect(
                winCrumbs.map(\.label) == ["All", "E:", "Desktop", "Docs"] &&
                winCrumbs.map(\.path) == ["", "E:\\", "E:\\Desktop", "E:\\Desktop\\Docs"],
                "Windows breadcrumbs split drive and folders"
            )
            let winDriveRoot = FSPathHelper.buildBreadcrumbs(path: "C:\\", separator: "\\", allLabel: "All")
            expect(winDriveRoot.map(\.label) == ["All", "C:"] && winDriveRoot.map(\.path) == ["", "C:\\"], "Windows drive root breadcrumb")
            let uncCrumbs = FSPathHelper.buildBreadcrumbs(path: "\\\\nas\\media\\photos", separator: "\\", allLabel: "All")
            expect(uncCrumbs.map(\.label) == ["All", "\\\\nas\\media", "photos"] && uncCrumbs.map(\.path) == ["", "\\\\nas\\media", "\\\\nas\\media\\photos"], "Windows UNC breadcrumbs")
            let posixCrumbs = FSPathHelper.buildBreadcrumbs(path: "/Users/foo/Desktop", separator: "/", allLabel: "All")
            expect(
                posixCrumbs.map(\.label) == ["All", "Users", "foo", "Desktop"] &&
                posixCrumbs.map(\.path) == ["", "/Users", "/Users/foo", "/Users/foo/Desktop"],
                "POSIX breadcrumbs split segments cleanly"
            )
            let posixRoot = FSPathHelper.buildBreadcrumbs(path: "/", separator: "/", allLabel: "All")
            expect(posixRoot.map(\.label) == ["All", "/"] && posixRoot.map(\.path) == ["", "/"], "POSIX root breadcrumb")

            // safeRelPath traversal & injection rejection
            expect(FileTransferSafety.safeRelPath("project/src/main.swift") == "project/src/main.swift", "safeRelPath accepts clean nested path")
            let badRelPaths = ["", "../evil.txt", "a/../b", "/etc/passwd", "dir/", "a\\b", "C:evil.txt", "a/b:c", "a//b", "./a", (1...17).map { "d\($0)" }.joined(separator: "/")]
            for bad in badRelPaths {
                expect(FileTransferSafety.safeRelPath(bad) == nil, "safeRelPath rejects \(bad)")
            }
            expect(FileTransferSafety.safeRelPath((1...16).map { "d\($0)" }.joined(separator: "/")) != nil, "safeRelPath accepts max depth 16")
            let baseContainer = URL(fileURLWithPath: "/tmp/deskpeer-box", isDirectory: true)
            expect(FileTransferSafety.isPathInsideContainer(baseContainer.appendingPathComponent("sub/file.txt"), container: baseContainer), "isPathInsideContainer allows inside path")
            expect(!FileTransferSafety.isPathInsideContainer(baseContainer.appendingPathComponent("../escape.txt"), container: baseContainer), "isPathInsideContainer rejects parent escape")

            // Transfer queue state transitions
            var q = FileTransferQueueState()
            q.enqueue(FileTransferJob(id: "dl-1", direction: .download, title: "docs", fileCount: 2, status: .queued))
            expect(q.activeCount == 1 && !q.hasClearableJobs, "Queued job is active")
            q.markDownloadAck(transferId: "dl-1", fileCount: 2, totalBytes: 1000, ok: true, error: nil)
            expect(q.jobs[0].status == .running && q.jobs[0].totalBytes == 1000, "download_ack starts running download")
            q.updateProgress(transferId: "dl-1", transferredBytes: 500, currentFileName: "a.pdf")
            expect(abs(q.jobs[0].progress - 0.5) < 0.001 && q.jobs[0].currentFileName == "a.pdf", "updateProgress advances ratio")
            q.markFileCompleted(transferId: "dl-1", completedBytesTotal: 500)
            expect(q.jobs[0].status == .running && q.jobs[0].completedFiles == 1, "1/2 file keeps job running")
            q.markFileCompleted(transferId: "dl-1", completedBytesTotal: 1000)
            expect(q.jobs[0].status == .completed && q.jobs[0].progress == 1.0 && q.activeCount == 0 && q.hasClearableJobs, "2/2 file completes download job")

            q.enqueue(FileTransferJob(id: "dl-empty", direction: .download, title: "emptyFolder", fileCount: 0, status: .queued))
            q.markDownloadAck(transferId: "dl-empty", fileCount: 0, totalBytes: 0, ok: true, error: nil)
            expect(q.jobs.first(where: { $0.id == "dl-empty" })?.status == .completed, "Empty-dir-only download_ack completes immediately")

            // Out-of-order cross-channel race: file completes on "files" before "download_ack" arrives on "fs"
            q.enqueue(FileTransferJob(id: "dl-ooo", direction: .download, title: "folder", fileCount: 0, status: .queued))
            q.markFileCompleted(transferId: "dl-ooo", completedBytesTotal: 256)
            expect(q.jobs.first(where: { $0.id == "dl-ooo" })?.status != .completed, "Download with fileCount=0 stays active until download_ack arrives")
            q.markDownloadAck(transferId: "dl-ooo", fileCount: 1, totalBytes: 256, ok: true, error: nil)
            expect(q.jobs.first(where: { $0.id == "dl-ooo" })?.status == .completed, "Late download_ack completes job when completedFiles >= fileCount")

            q.enqueue(FileTransferJob(id: "up-1", direction: .upload, title: "video.mp4", fileCount: 1, totalBytes: 2000, status: .running))
            q.markCanceled(transferId: "up-1")
            q.updateProgress(transferId: "up-1", transferredBytes: 1500)
            expect(q.jobs.first(where: { $0.id == "up-1" })?.status == .canceled, "Canceled terminal job ignores late progress")

            q.enqueue(FileTransferJob(id: "up-live", direction: .upload, title: "live.zip", fileCount: 1, totalBytes: 500, status: .running))
            q.clearCompleted()
            expect(q.jobs.count == 1 && q.jobs[0].id == "up-live", "clearCompleted retains active jobs and purges terminal ones")

            // SessionBackgroundPolicy for .files mode
            expect(!SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false, shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false, filesMode: true, fsChannelPresent: true, fsChannelOpen: false, filesChannelPresent: true, filesChannelOpen: true), "files mode requires open fs channel")
            expect(!SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false, shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false, filesMode: true, fsChannelPresent: true, fsChannelOpen: true, filesChannelPresent: true, filesChannelOpen: false), "files mode requires open files channel")
            expect(SessionBackgroundPolicy.isPeerConnectedForForeground(peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false, shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false, filesMode: true, fsChannelPresent: true, fsChannelOpen: true, filesChannelPresent: true, filesChannelOpen: true), "files mode healthy when peer + ICE + fs + files channels open")
            expect(SignalErrorFormatter.format("File transfer is disabled on the remote device.").contains("文件传输"), "SignalErrorFormatter localizes file transfer disabled")

            // CR-v3 regression checks
            // 1. FileTransferSafety.isValidFileId strict 32-char hex
            expect(FileTransferSafety.isValidFileId("0123456789abcdef0123456789abcdef"), "isValidFileId accepts 32-char lower hex")
            expect(FileTransferSafety.isValidFileId("0123456789ABCDEF0123456789ABCDEF"), "isValidFileId accepts 32-char upper hex")
            expect(!FileTransferSafety.isValidFileId("../../../../etc/passwd0123456789"), "isValidFileId rejects 32-byte path traversal")
            expect(!FileTransferSafety.isValidFileId("0123456789abcdef/123456789abcdef"), "isValidFileId rejects slash")
            expect(!FileTransferSafety.isValidFileId("0123456789abcdefg123456789abcdef"), "isValidFileId rejects non-hex char")
            expect(!FileTransferSafety.isValidFileId("0123456789abcdef"), "isValidFileId rejects short id")

            // 2. FSListAssembler chunkCnt > 4096 DoS rejection
            var dosAssembler = FSListAssembler()
            let dosMsg = FSMessage(
                type: FSMessageType.list,
                requestId: "req-dos",
                entries: [FSEntry(name: "a", path: "/a")],
                chunkIdx: 0,
                chunkCnt: FSListAssembler.maxChunkCount + 1
            )
            expect(dosAssembler.add(dosMsg) == nil, "FSListAssembler rejects chunkCnt > 4096")
            let badIdxMsg = FSMessage(
                type: FSMessageType.list,
                requestId: "req-bad-idx",
                entries: [FSEntry(name: "a", path: "/a")],
                chunkIdx: 3,
                chunkCnt: 3
            )
            expect(dosAssembler.add(badIdxMsg) == nil, "FSListAssembler rejects out-of-range chunkIdx")

            // 3. FileTransferQueueState failAllActive & late download_ack(ok: false)
            var q3 = FileTransferQueueState()
            q3.enqueue(FileTransferJob(id: "dl-late", direction: .download, title: "docs", fileCount: 2, status: .queued))
            q3.markDownloadAck(transferId: "dl-late", fileCount: 2, totalBytes: 1000, ok: true, error: nil)
            expect(q3.jobs.first(where: { $0.id == "dl-late" })?.status == .running, "dl-late starts running after ok ack")
            q3.markDownloadAck(transferId: "dl-late", fileCount: 2, totalBytes: 1000, ok: false, error: "io_error")
            expect(q3.jobs.first(where: { $0.id == "dl-late" })?.status == .failed, "late download_ack(ok:false) fails running download")

            q3.enqueue(FileTransferJob(id: "up-1", direction: .upload, title: "a.bin", fileCount: 1, totalBytes: 100, status: .running))
            q3.enqueue(FileTransferJob(id: "dl-2", direction: .download, title: "b.bin", fileCount: 1, totalBytes: 200, status: .queued))
            q3.enqueue(FileTransferJob(id: "done-1", direction: .upload, title: "c.bin", fileCount: 1, totalBytes: 50, status: .completed))
            q3.failAllActive(error: FileManagerErrorText.channelClosed)
            expect(q3.jobs.first(where: { $0.id == "up-1" })?.status == .failed, "failAllActive fails running upload")
            expect(q3.jobs.first(where: { $0.id == "dl-2" })?.status == .failed, "failAllActive fails queued download")
            expect(q3.jobs.first(where: { $0.id == "done-1" })?.status == .completed, "failAllActive preserves completed jobs")

            // 4. Ctrl+Space encoding
            expect(TerminalInputHelper.encodeCtrlText(" ") == Data([0x00]), "Ctrl+Space encodes NUL 0x00")
            expect(TerminalInputHelper.encodeCtrlText("  ") == nil, "Ctrl+double-space rejected")

            // 5. AgentStreamReducer ptyReady on fatal vs transient error + addingRootPath preservation
            var agState = AgentStreamReducer.reduce(
                state: AgentSessionState(),
                message: AgentMessage(
                    type: AgentMessage.typeCatalog,
                    catalog: AgentCatalog(
                        agents: [AgentDescriptor(id: "claude", name: "Claude", available: true, supportsStream: true, supportsPty: true)],
                        allowedRoots: ["/work"],
                        defaultAgentId: "claude",
                        defaultCwd: "/work"
                    )
                )
            )
            agState = AgentStreamReducer.reduce(state: agState, message: AgentMessage(type: AgentMessage.typePtyReady, conversationId: "c-pty"))
            expect(agState.ptyReady, "PTY becomes ready")
            // Transient PTY backpressure error preserves ptyReady
            agState = AgentStreamReducer.reduce(state: agState, message: AgentMessage(type: AgentMessage.typeError, error: "busy", errorCode: "pty_input_backpressure"))
            expect(agState.ptyReady, "transient PTY error preserves ptyReady")
            // Fatal revocation error clears ptyReady
            agState = AgentStreamReducer.reduce(state: agState, message: AgentMessage(type: AgentMessage.typeError, error: "revoked", errorCode: "no_allowed_roots"))
            expect(!agState.ptyReady, "no_allowed_roots clears ptyReady")
            expect(agState.ptyError != nil, "no_allowed_roots sets ptyError")

            agState = AgentStreamReducer.beginAddRoot(state: agState, cwd: "/extra/new-repo", requestId: "req-add-1")
            // Unrelated concurrent catalog refresh without /extra/new-repo preserves addingRootPath
            agState = AgentStreamReducer.reduce(
                state: agState,
                message: AgentMessage(
                    type: AgentMessage.typeCatalog,
                    requestId: "req-other-catalog",
                    catalog: AgentCatalog(
                        agents: agState.agents,
                        allowedRoots: ["/work"],
                        defaultAgentId: "claude",
                        defaultCwd: "/work"
                    )
                )
            )
            expect(agState.addingRootPath == "/extra/new-repo", "unrelated catalog refresh preserves addingRootPath")
            // Unrelated list_dirs error preserves addingRootPath
            agState = AgentStreamReducer.reduce(state: agState, message: AgentMessage(type: AgentMessage.typeError, requestId: "req-dirs-9", error: "not found"))
            expect(agState.addingRootPath == "/extra/new-repo", "unrelated error preserves addingRootPath")
            // Matching add_root error clears addingRootPath
            agState = AgentStreamReducer.reduce(state: agState, message: AgentMessage(type: AgentMessage.typeError, requestId: "req-add-1", error: "denied"))
            expect(agState.addingRootPath == nil && agState.pendingAddRootRequestId == nil, "matching add_root error clears addingRootPath")

            agState = AgentStreamReducer.beginAddRoot(state: agState, cwd: "/extra/new-repo-2", requestId: "req-add-2")
            agState = AgentStreamReducer.reduce(
                state: agState,
                message: AgentMessage(
                    type: AgentMessage.typeCatalog,
                    requestId: "req-add-2",
                    catalog: AgentCatalog(
                        agents: agState.agents,
                        allowedRoots: ["/work", "/extra/new-repo-2"],
                        defaultAgentId: "claude",
                        defaultCwd: "/work"
                    )
                )
            )
            expect(agState.addingRootPath == nil && agState.selectedCwd == "/extra/new-repo-2", "catalog with authorized root clears addingRootPath and selects it")

            // 6. SignalErrorFormatter, TerminalErrorText, RemoteSessionPolicy new error localizations
            expect(SignalErrorFormatter.format("Remote shell terminal is disabled on this device.").contains("远程 Shell"), "SignalErrorFormatter localizes Go shell disabled")
            expect(SignalErrorFormatter.format("Remote shell terminal is not supported on this operating system.").contains("操作系统"), "SignalErrorFormatter localizes Go shell unsupported OS")
            expect(TerminalErrorText.localized(code: "terminal_unsupported", fallback: nil).contains("操作系统"), "TerminalErrorText localizes terminal_unsupported")
            expect(TerminalErrorText.localized(code: "policy_error", fallback: nil).contains("策略配置"), "TerminalErrorText localizes policy_error")
            expect(TerminalErrorText.localized(code: "terminal_not_active", fallback: nil).contains("尚未启动"), "TerminalErrorText localizes terminal_not_active")
            expect(RemoteSessionPolicy.localizedRemoteError(code: Wire.errorCodeFileTransfer, message: "File transfer is disabled on this device.").contains("文件传输"), "RemoteSessionPolicy localizes file_transfer_failed disabled")
            expect(RemoteSessionPolicy.localizedRemoteError(code: Wire.errorCodeFileTransfer, message: "permission_denied").contains("文件传输"), "RemoteSessionPolicy localizes file_transfer_failed permission_denied")
            expect(RemoteSessionPolicy.localizedRemoteError(code: Wire.errorCodeFileTransfer, message: "").contains("文件"), "RemoteSessionPolicy localizes empty file_transfer_failed")
        }

        // 16. Guided update error classifier (all 9 categories, OS-locale tag preservation, resume hint, and CoreL10n)
        do {
            let customReleaseURL = URL(string: "https://github.com/Syngnat/deskpeer/releases/tag/v0.0.64")!

            // 1. Timeout (direct URLError, localized wrapped tag, and raw deadline)
            let gTimeoutDirect = UpdateErrorGuide.classify(error: URLError(.timedOut), hasRelease: false)
            expect(
                gTimeoutDirect.category == .timeout &&
                !gTimeoutDirect.canResume &&
                gTimeoutDirect.steps.count == 2 &&
                gTimeoutDirect.technicalDetail.contains("[NSURLErrorDomain:-1001]") &&
                gTimeoutDirect.manualDownloadURL == AppUpdateChecker.defaultReleasesURL,
                "UpdateErrorGuide classifies URLError.timedOut with domain:code tag and default releases URL"
            )
            let gTimeoutWrappedZh = UpdateErrorGuide.classify(
                error: AppUpdateError.network("无法连接更新服务器：请求超时。 [NSURLErrorDomain:-1001]"),
                hasRelease: true,
                releaseURL: customReleaseURL
            )
            expect(
                gTimeoutWrappedZh.category == .timeout &&
                gTimeoutWrappedZh.canResume &&
                gTimeoutWrappedZh.manualDownloadURL == customReleaseURL &&
                gTimeoutWrappedZh.steps[0].contains("断点续传"),
                "UpdateErrorGuide classifies wrapped localized timeout tag and preserves releaseURL + resume step"
            )
            expect(
                UpdateErrorGuide.classify(rawMessage: "Get https://github.com: context deadline exceeded").category == .timeout,
                "UpdateErrorGuide classifies context deadline exceeded as timeout"
            )

            // 2. Offline
            expect(UpdateErrorGuide.classify(error: URLError(.notConnectedToInternet)).category == .offline, "UpdateErrorGuide classifies notConnectedToInternet as offline")
            expect(UpdateErrorGuide.classify(error: URLError(.dataNotAllowed)).category == .offline, "UpdateErrorGuide classifies dataNotAllowed as offline")
            expect(UpdateErrorGuide.classify(rawMessage: "The Internet connection appears to be offline.").category == .offline, "UpdateErrorGuide classifies offline string")

            // 3. DNS
            expect(UpdateErrorGuide.classify(error: URLError(.cannotFindHost)).category == .dns, "UpdateErrorGuide classifies cannotFindHost as dns")
            expect(UpdateErrorGuide.classify(error: URLError(.dnsLookupFailed)).category == .dns, "UpdateErrorGuide classifies dnsLookupFailed as dns")
            expect(UpdateErrorGuide.classify(rawMessage: "lookup api.github.com: no such host").category == .dns, "UpdateErrorGuide classifies no such host as dns")

            // 4. TLS / Certificate
            expect(UpdateErrorGuide.classify(error: URLError(.serverCertificateUntrusted)).category == .tlsCertificate, "UpdateErrorGuide classifies serverCertificateUntrusted as tlsCertificate")
            expect(UpdateErrorGuide.classify(error: URLError(.secureConnectionFailed)).category == .tlsCertificate, "UpdateErrorGuide classifies secureConnectionFailed as tlsCertificate")
            expect(UpdateErrorGuide.classify(rawMessage: "x509: certificate signed by unknown authority").category == .tlsCertificate, "UpdateErrorGuide classifies x509 certificate error")

            // 5. Connection reset / interrupted
            let gReset = UpdateErrorGuide.classify(error: URLError(.networkConnectionLost), hasRelease: true)
            expect(gReset.category == .connectionReset && gReset.canResume, "UpdateErrorGuide classifies networkConnectionLost with hasRelease as resumable connectionReset")
            let gInterrupted = UpdateErrorGuide.classify(rawMessage: CoreL10n.t("下载已中断，点击可断点续传。"), hasRelease: true)
            expect(gInterrupted.category == .connectionReset && gInterrupted.canResume, "UpdateErrorGuide classifies interrupted download notice as resumable connectionReset")
            let gCheckReset = UpdateErrorGuide.classify(rawMessage: "connection reset by peer", hasRelease: false)
            expect(gCheckReset.category == .connectionReset && !gCheckReset.canResume, "UpdateErrorGuide classifies check connection reset without resume")

            // 6. HTTP 403 / 429 / 5xx & badServerResponse
            for msg in ["检查更新失败（HTTP 403）。", "检查更新失败（HTTP 429）。", "下载安装包失败（HTTP 502）。", "HTTP 503 Service Unavailable"] {
                expect(UpdateErrorGuide.classify(rawMessage: msg).category == .httpRateLimitOrServer, "UpdateErrorGuide classifies \(msg) as httpRateLimitOrServer")
            }
            expect(UpdateErrorGuide.classify(error: URLError(.badServerResponse)).category == .httpRateLimitOrServer, "UpdateErrorGuide classifies badServerResponse as httpRateLimitOrServer")

            // 7. Integrity / checksum (takes precedence over HTTP 206 Range)
            expect(UpdateErrorGuide.classify(error: AppUpdateError.checksumMismatch).category == .integrity, "UpdateErrorGuide classifies checksumMismatch as integrity")
            expect(UpdateErrorGuide.classify(error: AppUpdateError.noRelease).category == .integrity, "UpdateErrorGuide classifies noRelease as integrity")
            expect(UpdateErrorGuide.classify(rawMessage: CoreL10n.t("下载安装包失败（HTTP 206 Range 校验失败）。")).category == .integrity, "UpdateErrorGuide classifies HTTP 206 Range failure as integrity")
            expect(UpdateErrorGuide.classify(rawMessage: "SHA-256 checksum mismatch").category == .integrity, "UpdateErrorGuide classifies SHA-256 mismatch as integrity")

            // 8. Disk space / permission
            let outOfSpace = NSError(domain: NSCocoaErrorDomain, code: NSFileWriteOutOfSpaceError, userInfo: nil)
            expect(UpdateErrorGuide.classify(error: outOfSpace).category == .diskSpaceOrPermission, "UpdateErrorGuide classifies NSFileWriteOutOfSpaceError as diskSpaceOrPermission")
            let posixNoSpace = NSError(domain: NSPOSIXErrorDomain, code: 28, userInfo: nil)
            expect(UpdateErrorGuide.classify(error: posixNoSpace).category == .diskSpaceOrPermission, "UpdateErrorGuide classifies POSIX ENOSPC as diskSpaceOrPermission")
            expect(UpdateErrorGuide.classify(rawMessage: "准备下载目录失败：No space left on device [NSPOSIXErrorDomain:28]").category == .diskSpaceOrPermission, "UpdateErrorGuide classifies wrapped ENOSPC tag as diskSpaceOrPermission")

            // 9. Fallback / unknown + localization hook
            let gUnknownCheck = UpdateErrorGuide.classify(rawMessage: "unexpected glitch", hasRelease: false)
            let gUnknownDl = UpdateErrorGuide.classify(rawMessage: "unexpected glitch", hasRelease: true)
            expect(
                gUnknownCheck.category == .unknown &&
                gUnknownCheck.title == "检查更新失败" &&
                gUnknownDl.title == "下载更新安装包失败" &&
                gUnknownCheck.technicalDetail == "unexpected glitch" &&
                gUnknownCheck.steps.count == 2,
                "UpdateErrorGuide classifies fallback unknown errors with phase-appropriate title and raw detail"
            )

            CoreL10n.install { key in
                key == "连接 GitHub 超时" ? "Connection to GitHub timed out" : key
            }
            let translatedGuide = UpdateErrorGuide.classify(error: URLError(.timedOut))
            CoreL10n.reset()
            expect(translatedGuide.title == "Connection to GitHub timed out", "UpdateErrorGuide routes titles through CoreL10n")
        }

        // 17. Uncapped custom TURN node maxKbps parity with Go client.DefaultUncappedCustomTURNMaxKbps
        do {
            let uncappedCustom = TurnNodeInfo(host: "203.0.113.10", label: "Custom Unlimited", urls: ["turn:203.0.113.10:3478?transport=udp"], maxKbps: 0, custom: true)
            let cappedCustom = TurnNodeInfo(host: "203.0.113.11", label: "Custom 20M", urls: ["turn:203.0.113.11:3478?transport=udp"], maxKbps: 20_000, custom: true)
            let official3M = TurnNodeInfo(host: "43.139.148.5", label: "Official 4M", urls: ["turn:43.139.148.5:3478?transport=udp"], maxKbps: 3_200, custom: false)
            let officialLegacy = TurnNodeInfo(host: "43.139.148.6", label: "Official Legacy", urls: ["turn:43.139.148.6:3478?transport=udp"], maxKbps: 0, custom: false)

            let mixedCreds = IceCredentials(urls: [], turnNodes: [uncappedCustom, cappedCustom, official3M, officialLegacy])
            expect(TurnNodeSelector.defaultUncappedCustomTURNMaxKbps == 100_000, "defaultUncappedCustomTURNMaxKbps is 100_000")
            expect(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "203.0.113.10") == 100_000, "Uncapped custom TURN resolves to 100_000 kbps")
            expect(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "203.0.113.11") == 20_000, "Explicitly capped custom TURN preserves 20_000 kbps")
            expect(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "43.139.148.5") == 3_200, "Official TURN preserves 3_200 kbps")
            expect(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "43.139.148.6") == 0, "Legacy official TURN with maxKbps=0 returns 0")

            let customOnlyCreds = IceCredentials(urls: [], turnNodes: [uncappedCustom])
            expect(TurnNodeSelector.nodeMaxKbps(in: customOnlyCreds, host: "") == 100_000, "Empty host with uncapped custom node resolves to 100_000 kbps")
            let mergedCreds = IceCredentials(urls: [], turnNodes: [uncappedCustom, official3M])
            expect(TurnNodeSelector.nodeMaxKbps(in: mergedCreds, host: "") == 3_200, "Empty host across uncapped custom + 3.2M official uses conservative minimum 3_200")
            expect(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "") == 0, "Empty host returns 0 when any non-custom node lacks a cap")
        }

        // 18. Multi-line terminal command & paste CR normalization
        do {
            let threeLines = "cmd1\ncmd2\r\ncmd3\r\n"
            expect(TerminalInputHelper.formatCommandInput(threeLines) == "cmd1\rcmd2\rcmd3\r", "formatCommandInput normalizes CRLF/LF and strips duplicate trailing CR")
            expect(TerminalInputHelper.formatCommandInput("cmd1\ncmd2\ncmd3") == "cmd1\rcmd2\rcmd3\r", "formatCommandInput preserves 3 lines as CR-separated commands")
            expect(TerminalInputHelper.formatCommandInput("cmd1\r\ncmd2") == "cmd1\rcmd2\r", "formatCommandInput normalizes pure CRLF without bare LF/CR")
            expect(TerminalInputHelper.formatCommandInput("") == "\r", "formatCommandInput on empty string returns CR")
            expect(TerminalInputHelper.formatPasteInput("a\r\nb\nc") == "a\rb\rc", "formatPasteInput normalizes CRLF and LF to CR")
            expect(TerminalInputHelper.formatPasteInput("a\r\nb") == "a\rb", "formatPasteInput normalizes pure CRLF to CR")
        }

        // 19. Mobile Media CR Fixes (P0-8 auto codec, P0-9 VT recovery, P0-10 Metal zoom, P1-15 touch/scroll, P2 color & pointer dedup)
        do {
            // P0-8: Auto mode trusts host-selected VP9 without forcing AV1 or emitting fallback warning
            let autoDecision = VideoCodecNegotiation.resolveAutoVideoStatusDecision(
                reported: .vp9,
                negotiated: [.av1, .vp9, .vp8]
            )
            expect(autoDecision?.activateCodec == .vp9, "Auto video.status activates host-selected VP9")
            expect(autoDecision?.preserveAutoPreference == true, "Auto video.status preserves AUTO preference")
            expect(autoDecision?.emitFallbackWarning == false, "Auto video.status emits no false fallback warning")
            expect(autoDecision?.sendCodecOverride == nil, "Auto video.status sends no codec override")
            expect(VideoCodecNegotiation.resolveAutoVideoStatusDecision(reported: .auto, negotiated: [.av1, .vp9]) == nil, "Non-RTP auto status yields nil")

            // P0-9: VideoToolbox -17694 / -8969 delta recovery & repeated keyframe threshold
            var resets = 0
            var kfFails = 0
            expect(
                VideoToolboxErrorPolicy.classify(
                    status: VideoToolboxErrorPolicy.videoDecoderReferenceMissingErr,
                    isKeyframe: false,
                    consecutiveResetFailures: &resets,
                    consecutiveKeyframeFailures: &kfFails
                ) == .requestKeyframe && resets == 0 && kfFails == 0,
                "VT -17694 on non-keyframe requests keyframe without permanent failure"
            )
            expect(
                VideoToolboxErrorPolicy.classify(
                    status: VideoToolboxErrorPolicy.codecBadDataErr,
                    isKeyframe: false,
                    consecutiveResetFailures: &resets,
                    consecutiveKeyframeFailures: &kfFails
                ) == .requestKeyframe && resets == 0 && kfFails == 0,
                "VT -8969 on non-keyframe requests keyframe without permanent failure"
            )
            expect(
                VideoToolboxErrorPolicy.classify(
                    status: VideoToolboxErrorPolicy.videoDecoderReferenceMissingErr,
                    isKeyframe: true,
                    consecutiveResetFailures: &resets,
                    consecutiveKeyframeFailures: &kfFails
                ) == .resetSessionAndRequestKeyframe && kfFails == 1,
                "First VT keyframe failure resets session and requests keyframe"
            )
            expect(
                VideoToolboxErrorPolicy.classify(
                    status: VideoToolboxErrorPolicy.codecBadDataErr,
                    isKeyframe: true,
                    consecutiveResetFailures: &resets,
                    consecutiveKeyframeFailures: &kfFails
                ) == .resetSessionAndRequestKeyframe && kfFails == 2,
                "Second VT keyframe failure resets session and requests keyframe"
            )
            expect(
                VideoToolboxErrorPolicy.classify(
                    status: VideoToolboxErrorPolicy.codecBadDataErr,
                    isKeyframe: true,
                    consecutiveResetFailures: &resets,
                    consecutiveKeyframeFailures: &kfFails
                ) == .permanentFailure && kfFails == 3,
                "Third consecutive VT keyframe failure trips permanent software fallback"
            )

            // P0-10: Metal native-resolution zoom layout caps drawable dimension to <= 4096px
            let layout1x = TouchGestureMath.zoomedMetalRendererLayout(
                viewWidth: 390, viewHeight: 844, zoomScale: 1.0, panX: 0, panY: 0, screenScale: 3.0
            )
            expect(layout1x.originX == 0 && layout1x.originY == 0 && layout1x.width == 390 && layout1x.height == 844 && layout1x.contentScaleFactor == 3.0, "1x Metal layout matches container at full @3x scale")
            let layout4x = TouchGestureMath.zoomedMetalRendererLayout(
                viewWidth: 390, viewHeight: 844, zoomScale: 4.0, panX: 0, panY: 0, screenScale: 3.0
            )
            expect(abs(layout4x.width - 1560) < 0.01 && abs(layout4x.height - 3376) < 0.01, "4x Metal layout scales frame to 4x container")
            expect(layout4x.height * layout4x.contentScaleFactor <= 4096.5 && layout4x.contentScaleFactor >= 1.0, "4x Metal layout caps drawable size safely within 4096px")

            // P1-15: Two-finger scroll step = 9pt, pinch/scroll intent disambiguation, uniform split-deck delta
            expect(TouchGestureMath.twoFingerScrollStepPt == 9.0, "iOS two-finger scroll step is 9pt")
            expect(TouchGestureMath.classifyTwoFingerIntent(centroidDistPt: 16, spanDeltaPt: 2) == .scroll, "Two-finger parallel drag classifies as scroll")
            expect(TouchGestureMath.classifyTwoFingerIntent(centroidDistPt: 4, spanDeltaPt: 22) == .zoom, "Two-finger pinch classifies as zoom")
            expect(TouchGestureMath.classifyTwoFingerIntent(centroidDistPt: 5, spanDeltaPt: 5) == .undecided, "Small two-finger motion stays undecided")
            let (sdx, sdy) = TouchGestureMath.splitDeckNormalizedDelta(dxPt: 20, dyPt: 20, padWidthPt: 390, padHeightPt: 146, sensitivity: 1.0)
            expect(abs(sdx - sdy) < 1e-9, "Split deck applies uniform X/Y normalization scale without vertical skew")

            // P2: VP9 color metadata parsing (BT.709 limited vs BT.601 full-range)
            // Construct minimal VP9 profile 0 keyframe (1920x1080): BT.709 (colorSpace=2), limited range (0)
            let vp9LimitedBytes: [UInt8] = [
                0x82,             // marker=2, profile=0, show_existing=0, keyframe=0, show=1, error_resilient=0
                0x49, 0x83, 0x42, // sync code
                0x40,             // color_space=2 (010), color_range=0 (0), width_minus_1 high 4 bits = 0000
                0x77, 0xF0,       // width_minus_1 = 1919 (0x077F), height_minus_1 high 4 bits = 0000
                0x43, 0x70,       // height_minus_1 = 1079 (0x0437), trailing bits
                0x00,
            ]
            let parsedVp9 = VideoCodecConfigParser.parseVP9Keyframe(Data(vp9LimitedBytes))
            expect(parsedVp9?.width == 1920 && parsedVp9?.height == 1080, "VP9 parser extracts 1920x1080")
            expect(parsedVp9?.colourPrimaries == 1 && parsedVp9?.transferCharacteristics == 1 && parsedVp9?.matrixCoefficients == 1 && parsedVp9?.fullRange == false, "VP9 parser preserves BT.709 limited range metadata")

            // BT.601 (colorSpace=1), full range (1)
            let vp9FullBytes: [UInt8] = [
                0x82,
                0x49, 0x83, 0x42,
                0x30,             // color_space=1 (001), color_range=1 (1), width high 4 bits = 0000
                0x77, 0xF0,
                0x43, 0x70,
                0x00,
            ]
            let parsedVp9Full = VideoCodecConfigParser.parseVP9Keyframe(Data(vp9FullBytes))
            expect(parsedVp9Full?.colourPrimaries == 6 && parsedVp9Full?.matrixCoefficients == 6 && parsedVp9Full?.fullRange == true, "VP9 parser preserves BT.601 full range metadata")

            // P2: Pointer move pixel deduplication
            var dedup = PointerMoveDeduplicator()
            expect(dedup.shouldSend(x: 0.5, y: 0.5, remoteWidth: 1920, remoteHeight: 1080), "First pointer move sends")
            expect(!dedup.shouldSend(x: 0.5001, y: 0.5001, remoteWidth: 1920, remoteHeight: 1080), "Same-pixel sub-pixel jitter is deduplicated")
            expect(dedup.shouldSend(x: 0.501, y: 0.5, remoteWidth: 1920, remoteHeight: 1080), "Distinct remote pixel sends")
            dedup.reset()
            expect(dedup.shouldSend(x: 0.501, y: 0.5, remoteWidth: 1920, remoteHeight: 1080), "Reset allows resending same pixel")

            // Round 2 P0-3: VideoToolboxLifecycleGate & configureSession retry policy
            var vtGate = VideoToolboxLifecycleGate()
            expect(vtGate.preDecode(isKeyframe: false) == .proceed, "Foreground gate proceeds normally")
            expect(vtGate.setBackgrounded(true) == true, "Entering background requests VT session teardown once")
            expect(vtGate.setBackgrounded(true) == false, "Repeated background notification is idempotent")
            expect(vtGate.preDecode(isKeyframe: true) == .dropWhileBackgrounded, "Background gate drops keyframes without calling VT")
            expect(vtGate.preDecode(isKeyframe: false) == .dropWhileBackgrounded, "Background gate drops delta frames without calling VT")
            expect(vtGate.setBackgrounded(false) == false, "Returning to foreground arms needsKeyframeAfterResume")
            expect(vtGate.needsKeyframeAfterResume, "needsKeyframeAfterResume is armed on foreground resume")
            expect(vtGate.preDecode(isKeyframe: false) == .requestKeyframeAfterResume, "Delta frame after resume requests keyframe")
            expect(vtGate.preDecode(isKeyframe: true) == .proceed && !vtGate.needsKeyframeAfterResume, "Keyframe after resume clears flag and proceeds")

            var cfgResets = 0
            var cfgKf = 0
            expect(
                VideoToolboxErrorPolicy.classifyConfigureFailure(
                    status: VideoToolboxErrorPolicy.invalidSessionErr,
                    consecutiveResetFailures: &cfgResets,
                    consecutiveKeyframeFailures: &cfgKf
                ) == .resetSessionAndRequestKeyframe,
                "First configureSession failure retries cleanly instead of instant permanent failure"
            )
            expect(
                VideoToolboxErrorPolicy.classifyConfigureFailure(
                    status: VideoToolboxErrorPolicy.invalidSessionErr,
                    consecutiveResetFailures: &cfgResets,
                    consecutiveKeyframeFailures: &cfgKf
                ) == .resetSessionAndRequestKeyframe,
                "Second configureSession failure retries cleanly"
            )
            expect(
                VideoToolboxErrorPolicy.classifyConfigureFailure(
                    status: VideoToolboxErrorPolicy.invalidSessionErr,
                    consecutiveResetFailures: &cfgResets,
                    consecutiveKeyframeFailures: &cfgKf
                ) == .permanentFailure,
                "Third consecutive configureSession failure trips permanent software fallback"
            )

            // Round 2 P1-1: Metal UV-crop math matches RemoteViewport.mapZoomedLocalToRemote pixel-for-pixel
            let crop1x = TouchGestureMath.computeMetalViewportCrop(
                viewWidth: 390, viewHeight: 844, frameWidth: 1920, frameHeight: 1080,
                zoomScale: 1.0, panX: 0, panY: 0
            )
            expect(crop1x != nil && abs(crop1x!.u0) < 1e-6 && abs(crop1x!.u1 - 1.0) < 1e-6, "1x Metal UV crop covers full width")
            let crop2x = TouchGestureMath.computeMetalViewportCrop(
                viewWidth: 390, viewHeight: 844, frameWidth: 1920, frameHeight: 1080,
                zoomScale: 2.0, panX: 0, panY: 0
            )
            expect(crop2x != nil && abs(crop2x!.u0 - 0.25) < 1e-4 && abs(crop2x!.u1 - 0.75) < 1e-4, "2x centered Metal UV crop samples [0.25..0.75]")
            let cropZP = TouchGestureMath.computeMetalViewportCrop(
                viewWidth: 390, viewHeight: 844, frameWidth: 1920, frameHeight: 1080,
                zoomScale: 3.0, panX: -80, panY: 40
            )!
            let mappedCenter = RemoteViewport.mapZoomedLocalToRemote(
                localX: 195, localY: 422, viewWidth: 390, viewHeight: 844,
                remoteWidth: 1920, remoteHeight: 1080, zoomScale: 3.0, panX: -80, panY: 40
            )!
            let tX = (0.0 - cropZP.ndcLeft) / (cropZP.ndcRight - cropZP.ndcLeft)
            let tY = (cropZP.ndcTop - 0.0) / (cropZP.ndcTop - cropZP.ndcBottom)
            let uCenter = cropZP.u0 + tX * (cropZP.u1 - cropZP.u0)
            let vCenter = cropZP.v0 + tY * (cropZP.v1 - cropZP.v0)
            expect(abs(uCenter - mappedCenter.x) < 1e-5 && abs(vCenter - mappedCenter.y) < 1e-5, "Metal UV crop aligns pixel-for-pixel with RemoteViewport touch mapping")

            // Round 2 P1-2: ZeroPlayoutDelay field trial exact parameter syntax
            expect(
                VideoCodecNegotiation.zeroPlayoutDelayFieldTrialKey == "WebRTC-ZeroPlayoutDelay" &&
                    VideoCodecNegotiation.zeroPlayoutDelayFieldTrialValue == "min_pacing:0ms,max_decode_queue_size:4",
                "iOS ZeroPlayoutDelay field trial uses min_pacing:0ms,max_decode_queue_size:4"
            )

            // Round 2 P2-3: VP9 CS_SMPTE_170 (3) and CS_BT_2020 (5) color space mapping
            let vp9Smpte170: [UInt8] = [0x82, 0x49, 0x83, 0x42, 0x60, 0x77, 0xF0, 0x43, 0x70, 0x00]
            let parsedSmpte = VideoCodecConfigParser.parseVP9Keyframe(Data(vp9Smpte170))
            expect(parsedSmpte?.colourPrimaries == 6 && parsedSmpte?.transferCharacteristics == 6 && parsedSmpte?.matrixCoefficients == 6, "VP9 CS_SMPTE_170 maps to BT.601 (6,6,6)")
            let vp9Bt2020: [UInt8] = [0x82, 0x49, 0x83, 0x42, 0xA0, 0x77, 0xF0, 0x43, 0x70, 0x00]
            let parsed2020 = VideoCodecConfigParser.parseVP9Keyframe(Data(vp9Bt2020))
            expect(parsed2020?.colourPrimaries == 9 && parsed2020?.transferCharacteristics == 14 && parsed2020?.matrixCoefficients == 9, "VP9 CS_BT_2020 maps to BT.2020 (9,14,9)")

            // Round 2 P2-4: Zoomed virtual-cursor edge auto-pan
            expect(
                TouchGestureMath.autoPanForZoomedCursor(
                    normalizedX: 0.95, normalizedY: 0.5, viewWidth: 390, viewHeight: 844,
                    remoteWidth: 1920, remoteHeight: 1080, zoomScale: 1.0, panX: 0, panY: 0
                ) == nil,
                "1x viewport does not edge auto-pan"
            )
            let edgePan = TouchGestureMath.autoPanForZoomedCursor(
                normalizedX: 0.95, normalizedY: 0.5, viewWidth: 390, viewHeight: 844,
                remoteWidth: 1920, remoteHeight: 1080, zoomScale: 2.0, panX: 0, panY: 0
            )
            expect(edgePan != nil && edgePan!.0 < 0.0, "2x zoomed cursor near right edge pans viewport negatively")

            // v0.0.72: HEVC/H264 negotiation & video_caps omitempty tolerance
            let allCodecs: [VideoCodec] = [.vp8, .vp9, .h264, .av1, .hevc]
            expect(VideoCodecNegotiation.negotiationOrder(local: allCodecs, remote: allCodecs) == [.hevc, .av1, .h264, .vp9, .vp8], "negotiationOrder prioritizes hevc->av1->h264->vp9->vp8")
            expect(VideoCodec.fromWire("h265") == .hevc && VideoCodec.fromWire("avc") == .h264, "fromWire aliases h265/avc")
            expect(VideoCodec.fromRtpName("video/H265") == .hevc && VideoCodec.fromRtpName("video/H264") == .h264, "fromRtpName maps H265/H264")
            let legacyReqCaps = try Wire.decoder.decode(SessionRequestPayload.self, from: Data(#"{"mode":"trusted","video_codecs":["vp9"]}"#.utf8))
            expect(legacyReqCaps.videoCaps == nil, "SessionRequestPayload tolerates omitted video_caps")
            let richAcceptCaps = try Wire.decoder.decode(SessionAcceptPayload.self, from: Data(#"{"accepted":true,"video_codecs":["hevc","av1"],"video_caps":{"hevc_444":true}}"#.utf8))
            expect(richAcceptCaps.videoCaps?.hevc444 == true && richAcceptCaps.videoCaps?.h264High == false, "SessionAcceptPayload decodes partial video_caps with omitempty bool defaults")
        }

        // 20. Agent CLI attachment upload wire protocol, reducer, and Pocket Local AI Cockpit
        try verifyAgentAttachments()
    }

    private static func verifyAgentAttachments() throws {
        let ackMsg = AgentMessage(
            type: AgentMessage.typeUploadAck,
            uploadId: "up-1",
            attachment: AgentAttachment(
                id: "up-1",
                name: "bug.png",
                mimeType: "image/png",
                size: 2048,
                isImage: true,
                relPath: ".deskpeer-attachments/up-1_bug.png"
            )
        )
        let encoded = try Wire.encoder.encode(ackMsg)
        let decoded = try Wire.decoder.decode(AgentMessage.self, from: encoded)
        expect(decoded == ackMsg, "AgentMessage upload_ack round-trips cleanly")

        var st = AgentSessionState(
            catalogLoaded: true,
            agents: [AgentDescriptor(id: "codex", name: "Codex", available: true, supportsStream: true, supportsPty: true, modes: ["approve-for-me"], defaultMode: "approve-for-me")],
            allowedRoots: ["/work/repo"],
            selectedAgentId: "codex",
            selectedCwd: "/work/repo",
            selectedMode: "approve-for-me"
        )
        st = AgentStreamReducer.beginAttachmentUpload(
            state: st,
            item: AgentAttachmentItem(id: "up-1", name: "bug.png", mimeType: "image/png", size: 2048, isImage: true, uploading: true, progress: 0)
        )
        expect(st.hasUploadingAttachments && !st.canSendPrompt, "Uploading attachment blocks send")
        st = AgentStreamReducer.reduce(state: st, message: ackMsg)
        expect(!st.hasUploadingAttachments && st.hasReadyAttachments && st.canSendPrompt, "upload_ack marks attachment ready")
        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "run-1", prompt: "", attachments: st.pendingAttachments)
        expect(st.pendingAttachments.isEmpty && st.messages.first?.attachments.count == 1, "Attachment-only prompt transfers pending attachments to user message")
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindError, text: "agent exited with code 2")
            )
        )
        expect(st.errorBanner == nil && st.messages.last?.error == "agent exited with code 2", "Run-scoped CLI error does not duplicate into top errorBanner")
        expect(AgentModeLabel.localized(for: AgentPermissionMode.ask) == "请求批准", "AgentModeLabel translates ask")
        expect(AgentModeLabel.localizedDescription(for: AgentPermissionMode.ask) == "编辑外部文件和使用互联网时始终询问", "AgentModeLabel ask subtitle matches")
        expect(AgentModeLabel.localized(for: "full-auto") == "帮我批准", "AgentModeLabel translates full-auto to approve-for-me")
        expect(AgentModeLabel.localized(for: "dontAsk") == "帮我批准", "AgentModeLabel translates dontAsk to approve-for-me")
        expect(AgentModeLabel.localizedDescription(for: AgentPermissionMode.approveForMe) == "仅对检测到的风险操作请求批准", "AgentModeLabel approve-for-me subtitle matches")
        expect(AgentModeLabel.localized(for: AgentPermissionMode.fullAccess) == "完全访问权限", "AgentModeLabel translates full-access")
        expect(AgentModeLabel.localizedDescription(for: AgentPermissionMode.fullAccess) == "可不受限制地访问互联网和你电脑上的任何文件", "AgentModeLabel full-access subtitle matches")
        expect(AgentModeLabel.localized(for: "auto_edit") == "请求批准", "AgentModeLabel maps legacy auto_edit")
        expect(AgentPermissionMode.resolveWireValue(tier: AgentPermissionMode.fullAccess, advertisedModes: ["ask", "approve-for-me", "full-access"]) == "full-access", "Modern host receives canonical full-access")
        expect(AgentPermissionMode.resolveWireValue(tier: AgentPermissionMode.fullAccess, advertisedModes: ["workspace-write", "read-only", "approve-for-me"]) == "approve-for-me", "Legacy codex host maps full-access to closest supported mode")
        expect(AgentPermissionMode.resolveWireValue(tier: AgentPermissionMode.ask, advertisedModes: ["acceptEdits", "plan", "dontAsk", "default"]) == "acceptEdits", "Legacy claude host maps ask to acceptEdits")
        st = AgentStreamReducer.beginAttachmentUpload(
            state: st,
            item: AgentAttachmentItem(id: "up-keep", name: "keep.txt", ready: true)
        )
        st = AgentStreamReducer.appendUserPrompt(
            state: st,
            runId: "run-retry",
            prompt: "retry",
            attachments: [],
            clearPendingAttachments: false
        )
        expect(st.pendingAttachments.contains(where: { $0.id == "up-keep" }), "Retry with clearPendingAttachments=false preserves composer attachments")
        expect(AgentAttachmentHelper.sanitizeFileName("../a:b?.png") == "a_b_.png", "AgentAttachmentHelper sanitizes filename")
        for code in ["attachment_too_large", "attachment_limit", "attachment_not_found", "upload_failed", "upload_not_found", "upload_exists"] {
            expect(AgentErrorText.localized(code: code, fallback: "RAW") != "RAW", "Attachment error code \(code) localized")
        }

        // Pocket Local AI Cockpit tests
        let minDiff = try Wire.decoder.decode(AgentGitDiff.self, from: Data("{}".utf8))
        expect(!minDiff.isGitRepo && minDiff.files.isEmpty, "AgentGitDiff omitempty safe defaults")
        let reqEsc = SessionRequestPayload(mode: Wire.modeTrusted, sessionKind: Wire.sessionKindShell, capabilities: [Wire.capabilityShell], initialCwd: "/work/repo")
        let reqEscDecoded = try Wire.decoder.decode(SessionRequestPayload.self, from: try Wire.encoder.encode(reqEsc))
        expect(reqEscDecoded.initialCwd == "/work/repo", "SessionRequestPayload initial_cwd roundtrip")
        let termOpenEsc = TerminalMessage(type: TerminalMessage.typeOpen, cols: 80, rows: 24, cwd: "/work/repo")
        let termEscDecoded = try Wire.decoder.decode(TerminalMessage.self, from: try Wire.encoder.encode(termOpenEsc))
        expect(termEscDecoded.cwd == "/work/repo", "TerminalMessage cwd roundtrip")

        var cockpitSt = AgentSessionState(
            catalogLoaded: true,
            agents: [
                AgentDescriptor(id: "codex", name: "Codex", available: true, supportsStream: true),
                AgentDescriptor(id: "claude", name: "Claude", available: true, supportsStream: true),
            ],
            allowedRoots: ["/work/repo"],
            selectedAgentId: "codex",
            selectedCwd: "/work/repo",
            supportsSnapshot: true,
            supportsTasks: true
        )
        cockpitSt = AgentStreamReducer.appendUserPrompt(state: cockpitSt, runId: "r1", prompt: "Fix")
        cockpitSt.activeTaskId = "t1"
        let apReq = AgentApprovalRequest(
            id: "ap-1",
            action: "bash",
            toolName: "run_command",
            title: "Run rm",
            risk: AgentCockpitPolicy.riskHigh,
            options: [
                AgentApprovalOption(id: "opt-1", label: "Yes, run command", decision: AgentCockpitPolicy.approvalAllowOnce),
                AgentApprovalOption(id: "opt-3", label: "Yes, always allow", decision: AgentCockpitPolicy.approvalAllowAlways)
            ]
        )
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindApprovalRequest, seq: 1, approval: apReq),
                taskId: "t1"
            )
        )
        expect(cockpitSt.pendingApproval?.id == "ap-1" && cockpitSt.pendingApproval?.options.count == 2 && cockpitSt.lastSeq == 1, "Cockpit approval_request sets pendingApproval with options and seq")

        let qReq = AgentQuestionRequest(
            id: "q-1",
            title: "Confirm target",
            questions: [
                AgentQuestionItem(
                    id: "env",
                    header: "Target",
                    question: "Which env?",
                    allowOther: true,
                    options: [AgentQuestionChoice(id: "staging", label: "Staging", recommended: true)]
                )
            ]
        )
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindQuestionRequest, seq: 2, question: qReq),
                taskId: "t1"
            )
        )
        expect(cockpitSt.pendingQuestion?.id == "q-1" && cockpitSt.messages.last?.question?.questions.count == 1, "Cockpit question_request sets pendingQuestion")
        var qResolved = qReq
        qResolved.status = AgentCockpitPolicy.questionStatusSubmitted
        qResolved.answers = [AgentQuestionAnswerItem(questionId: "env", selected: ["staging"])]
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindQuestionResolved, seq: 3, question: qResolved),
                taskId: "t1"
            )
        )
        expect(cockpitSt.pendingQuestion == nil && cockpitSt.messages.last?.question?.status == AgentCockpitPolicy.questionStatusSubmitted, "Cockpit question_resolved clears pendingQuestion and stores submitted status")
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, seq: 2, checkpointId: "cp-1", changedFiles: 1, artifacts: [AgentArtifact(id: "a1", name: "out.png", isImage: true)], escalateHint: AgentEscalateHint(target: "files", cwd: "/work/repo")),
                taskId: "t1"
            )
        )
        expect(cockpitSt.messages.last?.checkpointId == "cp-1" && cockpitSt.messages.last?.escalateHint?.target == "files", "Cockpit turn_done captures checkpoint and escalate_hint")
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeHandoffResult,
                runId: "r2",
                agentId: "claude",
                cwd: "/work/repo",
                prompt: "Next",
                taskId: "t2",
                task: AgentTaskSummary(taskId: "t2", runId: "r2", agentId: "claude", cwd: "/work/repo", status: AgentCockpitPolicy.taskStatusRunning)
            )
        )
        expect(cockpitSt.selectedAgentId == "claude" && cockpitSt.activeTaskId == "t2" && cockpitSt.activeRunId == "r2", "Cockpit handoff_result switches active agent and task")
        expect(AgentSlashCommand.matching("/sc").map(\.rawValue) == ["/screenshot"], "AgentSlashCommand matches /screenshot")
        expect(AgentSlashCommand.activeAtQuery(in: "edit @Main") == "Main", "AgentSlashCommand extracts @ query")
        let parsedRefs = AgentFileLinkParser.extractReferences(from: "Check Sources/App.swift:18")
        expect(parsedRefs.first?.path == "Sources/App.swift" && parsedRefs.first?.line == 18, "AgentFileLinkParser extracts file:line")
        let explicitRef = AgentFileReference(path: "Sources/App.swift", line: 42)
        expect(explicitRef.displayLabel == "Sources/App.swift:42", "AgentFileReference public init")

        // Subsequent catalog refresh must preserve user-selected approvalPolicy
        cockpitSt.approvalPolicy = AgentCockpitPolicy.approvalPolicyStrict
        cockpitSt = AgentStreamReducer.reduce(
            state: cockpitSt,
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                catalog: AgentCatalog(
                    agents: cockpitSt.agents,
                    allowedRoots: ["/work/repo"],
                    defaultAgentId: "codex",
                    defaultCwd: "/work/repo",
                    defaultApprovalPolicy: AgentCockpitPolicy.approvalPolicySafeAuto
                )
            )
        )
        expect(cockpitSt.approvalPolicy == AgentCockpitPolicy.approvalPolicyStrict, "Catalog refresh preserves user approvalPolicy")
        let asm = AgentArtifactAssembler()
        let rawSnap = Data("png-bytes".utf8)
        asm.begin(artifactId: "s1", artifact: AgentArtifact(id: "s1", name: "s.png", isImage: true, kind: "snapshot", attachmentId: "att-s1"), attachment: AgentAttachment(id: "att-s1", name: "s.png", size: Int64(rawSnap.count), isImage: true))
        expect(asm.appendChunk(artifactId: "s1", encodedData: rawSnap.base64EncodedString()), "AgentArtifactAssembler appends chunk")
        if case .success(let dl) = asm.finish(artifactId: "s1", expectedSha256: nil) {
            expect(dl.data == rawSnap && dl.toAttachmentItem().ready, "AgentArtifactAssembler finishes snapshot and converts to attachment")
        } else {
            expect(false, "AgentArtifactAssembler finish failed")
        }
        for code in ["not_git_repo", "file_not_found", "checkpoint_not_found", "task_limit", "no_reviewer_available"] {
            expect(AgentErrorText.localized(code: code, fallback: "RAW") != "RAW", "Cockpit error code \(code) localized")
        }
    }

    private static func verifyUpdateMirrorPolicy() async throws {
        // Update mirror policy, probe, SecureStore persistence, and auto mirror->GitHub fallback
        expect(UpdateSourceMode.fromWire(nil) == .auto, "UpdateSourceMode defaults to .auto")
        expect(UpdateSourceMode.fromWire("MIRROR") == .mirror, "UpdateSourceMode parses mirror")
        expect(UpdateSourceMode.fromWire("github") == .github, "UpdateSourceMode parses github")
        let mirrorBase = "http://203.0.113.10:8080/mirror/"
        let ghIpaURL = URL(string: "https://github.com/Syngnat/deskpeer/releases/download/v0.1.19/deskpeer-ios-0.1.19-unsigned.ipa")!
        let rewritten = UpdateMirrorPolicy.mirrorURL(for: ghIpaURL, mirrorBase: mirrorBase)
        expect(
            rewritten?.absoluteString == "http://203.0.113.10:8080/mirror/Syngnat/deskpeer/releases/download/v0.1.19/deskpeer-ios-0.1.19-unsigned.ipa",
            "UpdateMirrorPolicy rewrites DeskPeer GitHub asset URL"
        )
        expect(
            UpdateMirrorPolicy.mirrorURL(for: URL(string: "https://example.com/Syngnat/deskpeer/releases/download/v1/a.ipa")!, mirrorBase: mirrorBase) == nil,
            "UpdateMirrorPolicy rejects non-GitHub URL"
        )
        expect(
            UpdateMirrorPolicy.mobileManifestURL(repo: "Syngnat/deskpeer", mirrorBase: mirrorBase)?.absoluteString == "http://203.0.113.10:8080/mirror/Syngnat/deskpeer/releases/latest/download/mobile-release.json",
            "UpdateMirrorPolicy builds mobile-release.json mirror URL"
        )
        let autoCandidates = UpdateMirrorPolicy.assetDownloadCandidates(for: ghIpaURL, mirrorBase: mirrorBase, mode: .auto)
        expect(autoCandidates.count == 2 && autoCandidates[0] == rewritten && autoCandidates[1] == ghIpaURL, "Auto candidates try mirror then GitHub")
        expect(UpdateMirrorPolicy.assetDownloadCandidates(for: ghIpaURL, mirrorBase: "", mode: .mirror).isEmpty, "Mirror mode yields empty when mirrorBase unset")
        expect(UpdateMirrorPolicy.assetDownloadCandidates(for: ghIpaURL, mirrorBase: mirrorBase, mode: .github) == [ghIpaURL], "GitHub mode pins GitHub")
        let parsedEndpoint = UpdateMirrorPolicy.parseDialHostPort(mirrorBase)
        expect(parsedEndpoint?.host == "203.0.113.10" && parsedEndpoint?.port == 8080, "parseDialHostPort parses host and port")

        let probeSummary = await UpdateMirrorPolicy.probeSources(mirrorBase: mirrorBase) { host, _, _ in
            if host == "203.0.113.10" { return 24 }
            return 145
        }
        expect(probeSummary.mirror.configured && probeSummary.mirror.reachable && probeSummary.mirror.rttMs == 24, "probeSources measures mirror RTT")
        expect(probeSummary.github.configured && probeSummary.github.reachable && probeSummary.github.rttMs == 145, "probeSources measures GitHub RTT")

        let modeStore = InMemorySecureStore()
        expect(modeStore.loadUpdateSourceMode() == .auto, "SecureStore update source mode defaults to .auto")
        modeStore.saveUpdateSourceMode(.mirror)
        expect(modeStore.loadUpdateSourceMode() == .mirror, "SecureStore persists update source mode")

        let mirrorSampleBytes = Data(repeating: 0x5A, count: 4096)
        let mirrorSampleSha = SHA256.hash(data: mirrorSampleBytes).map { String(format: "%02x", $0) }.joined()
        let singleManifest = Data("""
        {"tag_name":"v0.1.19","draft":false,"prerelease":false,"body":"## 中文\\n- 修复更新源","assets":[
          {"name":"deskpeer-ios-0.1.19-unsigned.ipa","browser_download_url":"https://github.com/Syngnat/deskpeer/releases/download/v0.1.19/deskpeer-ios-0.1.19-unsigned.ipa","size":123,"digest":"sha256:\(mirrorSampleSha)"}
        ]}
        """.utf8)
        let singleRel = try AppUpdateChecker.selectLatestIosRelease(from: singleManifest, currentVersion: "0.1.18", locale: "zh-CN")
        expect(singleRel?.version == "0.1.19" && singleRel?.sha256 == mirrorSampleSha, "selectLatestIosRelease decodes single-object mobile-release.json")

        // Verify AUTO mode tries mirror first then falls back to GitHub on HTTP 502 (both checkForUpdate and downloadIpa)
        final class MirrorFallbackStubURLProtocol: URLProtocol, @unchecked Sendable {
            nonisolated(unsafe) static var handler: (@Sendable (URLRequest, MirrorFallbackStubURLProtocol, URLProtocolClient) -> Void)?
            override class func canInit(with request: URLRequest) -> Bool { true }
            override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
            override func startLoading() {
                guard let client, let h = Self.handler else { return }
                h(request, self, client)
            }
            override func stopLoading() {}
        }
        final class FallbackTraceBox: @unchecked Sendable {
            let lock = NSLock()
            var urls: [String] = []
            func append(_ s: String) {
                lock.lock()
                urls.append(s)
                lock.unlock()
            }
            func snapshot() -> [String] {
                lock.lock(); defer { lock.unlock() }
                return urls
            }
        }
        let fbTrace = FallbackTraceBox()
        MirrorFallbackStubURLProtocol.handler = { req, proto, client in
            let urlStr = req.url!.absoluteString
            fbTrace.append(urlStr)
            if req.url?.host == "203.0.113.10" {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 502, httpVersion: "HTTP/1.1", headerFields: nil)!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            if urlStr.contains("api.github.com") {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: Data("[\(String(decoding: singleManifest, as: UTF8.self))]".utf8))
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(mirrorSampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: mirrorSampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let fbConfig = URLSessionConfiguration.ephemeral
        fbConfig.protocolClasses = [MirrorFallbackStubURLProtocol.self]
        let fbSession = URLSession(configuration: fbConfig)
        let autoChecker = AppUpdateChecker(repo: "Syngnat/deskpeer", urlSession: fbSession, mirrorBase: mirrorBase, sourceMode: .auto)
        let fbRel = try await autoChecker.checkForUpdate(currentVersion: "0.1.18", locale: "zh-CN")
        expect(fbRel?.version == "0.1.19", "checkForUpdate falls back to GitHub when mirror fails in AUTO mode")
        let fbDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-fb-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: fbDir) }
        let fbRelSized = AppReleaseInfo(version: "0.1.19", tag: "v0.1.19", ipaName: "deskpeer-ios-0.1.19-unsigned.ipa", ipaUrl: ghIpaURL, size: Int64(mirrorSampleBytes.count), sha256: mirrorSampleSha)
        let fbFile = try await autoChecker.downloadIpa(fbRelSized, updatesDirectory: fbDir, maxAutoRetries: 0, retryBackoffMs: []) { _ in }
        expect(try Data(contentsOf: fbFile) == mirrorSampleBytes, "downloadIpa falls back to GitHub when mirror returns 502 in AUTO mode")
        let traced = fbTrace.snapshot()
        expect(traced.contains(where: { $0.contains("203.0.113.10") && $0.contains("mobile-release.json") }), "AUTO checkForUpdate tried Shenzhen mirror first")
        expect(traced.contains(where: { $0.contains("api.github.com") }), "AUTO checkForUpdate fell back to GitHub API")
        expect(traced.contains(where: { $0.contains("203.0.113.10") && $0.contains(".ipa") }), "AUTO downloadIpa tried Shenzhen mirror first")
        expect(traced.contains(where: { $0.contains("github.com/Syngnat/deskpeer") && $0.contains(".ipa") }), "AUTO downloadIpa fell back to GitHub asset")

        // Verify draft untagged-<hash> release URLs are canonicalized to the release tag.
        let untaggedIpa = URL(string: "https://github.com/Syngnat/deskpeer/releases/download/untagged-1f6f0ed42ca79b4a0568/deskpeer-ios-0.1.20-unsigned.ipa")!
        let untaggedTag = URL(string: "https://github.com/Syngnat/deskpeer/releases/tag/untagged-1f6f0ed42ca79b4a0568")!
        expect(
            UpdateMirrorPolicy.canonicalizeReleaseURL(untaggedIpa, tagName: "v0.1.20").absoluteString ==
                "https://github.com/Syngnat/deskpeer/releases/download/v0.1.20/deskpeer-ios-0.1.20-unsigned.ipa",
            "canonicalizeReleaseURL rewrites untagged asset URL to tag"
        )
        expect(
            UpdateMirrorPolicy.canonicalizeReleaseURL(untaggedTag, tagName: "v0.1.20").absoluteString ==
                "https://github.com/Syngnat/deskpeer/releases/tag/v0.1.20",
            "canonicalizeReleaseURL rewrites untagged tag URL to tag"
        )
        expect(
            UpdateMirrorPolicy.isMirrorURL(URL(string: "http://203.0.113.10:8080/mirror/Syngnat/deskpeer/releases/latest/download/mobile-release.json")!, mirrorBase: mirrorBase),
            "isMirrorURL matches mirror origin"
        )
        expect(!UpdateMirrorPolicy.isMirrorURL(ghIpaURL, mirrorBase: mirrorBase), "isMirrorURL rejects GitHub URL")
        let untaggedManifest = Data("""
        {"tag_name":"v0.1.20","html_url":"\(untaggedTag.absoluteString)","draft":false,"prerelease":false,"assets":[
          {"name":"deskpeer-ios-0.1.20-unsigned.ipa","browser_download_url":"\(untaggedIpa.absoluteString)","size":123,"digest":"sha256:\(mirrorSampleSha)"}
        ]}
        """.utf8)
        let canonRel = try AppUpdateChecker.selectLatestIosRelease(from: untaggedManifest, currentVersion: "0.1.19", locale: "zh-CN")
        expect(
            canonRel?.ipaUrl.absoluteString == "https://github.com/Syngnat/deskpeer/releases/download/v0.1.20/deskpeer-ios-0.1.20-unsigned.ipa",
            "selectLatestIosRelease canonicalizes untagged ipaUrl"
        )
        expect(
            canonRel?.releaseUrl?.absoluteString == "https://github.com/Syngnat/deskpeer/releases/tag/v0.1.20",
            "selectLatestIosRelease canonicalizes untagged releaseUrl"
        )

        // Verify finite progress clamping & thread-safe POSIX error descriptions (L-166).
        expect(UpdateMirrorPolicy.clampedProgress(.nan) == 0.0, "clampedProgress handles NaN")
        expect(UpdateMirrorPolicy.clampedProgress(.infinity) == 0.0, "clampedProgress handles +Inf")
        expect(UpdateMirrorPolicy.clampedProgress(-.infinity) == 0.0, "clampedProgress handles -Inf")
        expect(UpdateMirrorPolicy.clampedProgress(-0.25) == 0.0, "clampedProgress clamps negative to 0")
        expect(UpdateMirrorPolicy.clampedProgress(1.4) == 1.0, "clampedProgress clamps >1 to 1")
        expect(UpdateMirrorPolicy.progressPercent(.nan) == 0, "progressPercent handles NaN safely")
        expect(UpdateMirrorPolicy.progressPercent(0.426) == 43, "progressPercent rounds finite progress")
        let posixCodes: [Int32] = [ECONNREFUSED, ETIMEDOUT, ENETUNREACH, EHOSTUNREACH]
        let descriptions = await withTaskGroup(of: String.self) { group in
            for i in 0..<24 {
                let code = posixCodes[i % posixCodes.count]
                group.addTask { UpdateMirrorPolicy.posixErrorDescription(code) }
            }
            var collected: [String] = []
            for await text in group {
                collected.append(text)
            }
            return collected
        }
        expect(descriptions.count == 24 && descriptions.allSatisfy { !$0.isEmpty }, "concurrent posixErrorDescription returns non-empty descriptions")

        // Verify direct mirrorURLSession runs before proxied urlSession for mirror requests,
        // and AUTO mode preserves both Mirror and GitHub errors when both fail.
        final class DirectMirrorStubURLProtocol: URLProtocol, @unchecked Sendable {
            nonisolated(unsafe) static var handler: (@Sendable (URLRequest, DirectMirrorStubURLProtocol, URLProtocolClient) -> Void)?
            override class func canInit(with request: URLRequest) -> Bool { true }
            override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
            override func startLoading() {
                guard let client, let h = Self.handler else { return }
                h(request, self, client)
            }
            override func stopLoading() {}
        }
        let sessionTrace = FallbackTraceBox()
        DirectMirrorStubURLProtocol.handler = { req, proto, client in
            sessionTrace.append("direct:\(req.url!.absoluteString)")
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: singleManifest)
            client.urlProtocolDidFinishLoading(proto)
        }
        MirrorFallbackStubURLProtocol.handler = { req, proto, client in
            sessionTrace.append("proxy:\(req.url!.absoluteString)")
            let resp = HTTPURLResponse(url: req.url!, statusCode: 502, httpVersion: "HTTP/1.1", headerFields: nil)!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocolDidFinishLoading(proto)
        }
        let directConfig = URLSessionConfiguration.ephemeral
        directConfig.protocolClasses = [DirectMirrorStubURLProtocol.self]
        let directSession = URLSession(configuration: directConfig)
        let dualChecker = AppUpdateChecker(
            repo: "Syngnat/deskpeer",
            urlSession: fbSession,
            mirrorURLSession: directSession,
            mirrorBase: mirrorBase,
            sourceMode: .auto
        )
        let directRel = try await dualChecker.checkForUpdate(currentVersion: "0.1.18", locale: "zh-CN")
        expect(directRel?.version == "0.1.19", "mirrorURLSession succeeded directly without touching broken proxy session")
        expect(sessionTrace.snapshot().allSatisfy { $0.hasPrefix("direct:") }, "domestic mirror used direct mirrorURLSession first")

        // When both mirror and GitHub fail in AUTO mode, combined error preserves both causes.
        DirectMirrorStubURLProtocol.handler = { req, proto, client in
            let resp = HTTPURLResponse(url: req.url!, statusCode: 503, httpVersion: "HTTP/1.1", headerFields: nil)!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocolDidFinishLoading(proto)
        }
        var combinedErrText = ""
        do {
            _ = try await dualChecker.checkForUpdate(currentVersion: "0.1.18", locale: "zh-CN")
        } catch {
            combinedErrText = error.localizedDescription
        }
        expect(
            combinedErrText.contains("Mirror:") && combinedErrText.contains("GitHub:"),
            "AUTO mode preserves both Mirror and GitHub errors when both fail (got: \(combinedErrText))"
        )

        // Verify source-aware UpdateErrorGuide avoids blaming GitHub only for mirror/auto modes.
        let mirrorGuide = UpdateErrorGuide.classify(error: URLError(.timedOut), hasRelease: false, sourceMode: .mirror)
        expect(
            !mirrorGuide.title.contains("GitHub"),
            "MIRROR timeout title should not blame GitHub (got: \(mirrorGuide.title))"
        )
        let autoGuide = UpdateErrorGuide.classify(error: URLError(.timedOut), hasRelease: false, sourceMode: .auto)
        expect(
            !autoGuide.title.contains("GitHub") &&
                (autoGuide.summary.contains("镜像") || autoGuide.summary.lowercased().contains("mirror")),
            "AUTO timeout guide should avoid blaming GitHub alone and explain mirror+GitHub fallback (got title=\(autoGuide.title), summary=\(autoGuide.summary))"
        )
    }

    static func verifyRemoteHostUpdate() throws {
        expect(RemoteHostUpdatePolicy.normalizeVersion("v0.1.18") == "0.1.18", "normalizeVersion strips v prefix")
        expect(RemoteHostUpdatePolicy.normalizeVersion("dev") == "", "normalizeVersion rejects non-semver")
        expect(RemoteHostUpdatePolicy.maxVersion("0.1.18", "v0.1.19") == "0.1.19", "maxVersion selects higher version")
        expect(RemoteHostUpdatePolicy.isOutdated(hostVersion: "", latestVersion: "0.1.18"), "empty host version is outdated")
        expect(RemoteHostUpdatePolicy.isOutdated(hostVersion: "0.1.16", latestVersion: "0.1.18"), "older host version is outdated")
        expect(!RemoteHostUpdatePolicy.isOutdated(hostVersion: "0.1.18", latestVersion: "0.1.18"), "equal host version is up to date")

        let devices: [Device] = [
            Device(id: "win-1", name: "WinHost", platform: "windows", online: true, appVersion: "0.1.15", remoteUpdateCapable: true),
            Device(
                id: "mac-updating",
                name: "MacHost",
                platform: "darwin",
                online: true,
                appVersion: "0.1.16",
                remoteUpdateCapable: true,
                updateStatus: DeviceUpdateStatus(deviceId: "mac-updating", phase: "downloading", progress: 55)
            ),
            Device(id: "linux-off", name: "LinuxOff", platform: "linux", online: false, appVersion: "0.1.14"),
            Device(id: "win-legacy", name: "LegacyWin", platform: "windows", online: true, appVersion: "0.1.12", remoteUpdateCapable: false),
            Device(id: "mac-latest", name: "LatestMac", platform: "darwin", online: true, appVersion: "0.1.18", remoteUpdateCapable: true),
            Device(id: "ext-1", name: "ExternalPC", platform: "windows", online: true, appVersion: "0.1.10", remoteUpdateCapable: true, accessScope: "external"),
            Device(id: "wol-capable", name: "RouterNew", platform: "linux", role: "wol_relay", online: true, appVersion: "0.1.15", remoteUpdateCapable: true),
            Device(id: "wol-legacy", name: "RouterOld", platform: "linux", role: "wol_relay", online: true, appVersion: "0.1.10", remoteUpdateCapable: false),
        ]
        let summary = RemoteHostUpdatePolicy.summarize(devices: devices, latestVersion: "0.1.18")
        expect(summary.targetVersion == "0.1.18", "summary targetVersion")
        expect(summary.outdatedCount == 6, "summary outdatedCount")
        expect(summary.updatableOnlineCount == 2, "summary updatableOnlineCount")
        expect(summary.updatingCount == 1, "summary updatingCount")

        let rawDevice = Data("""
        {
          "id": "dev-1",
          "name": "Studio Mac",
          "platform": "darwin",
          "role": "target",
          "online": true,
          "app_version": "0.1.16",
          "remote_update_capable": true,
          "update_status": {
            "request_id": "req-1",
            "device_id": "dev-1",
            "phase": "downloading",
            "current_version": "0.1.16",
            "target_version": "0.1.18",
            "progress": 64,
            "updated_at": 1700000000
          }
        }
        """.utf8)
        let decoded = try Wire.decoder.decode(Device.self, from: rawDevice)
        expect(decoded.appVersion == "0.1.16", "decoded Device appVersion")
        expect(decoded.remoteUpdateCapable, "decoded Device remoteUpdateCapable")
        expect(decoded.updateStatus?.phase == "downloading", "decoded Device updateStatus phase")
        expect(decoded.updateStatus?.progress == 64, "decoded Device updateStatus progress")
        expect(decoded.updateStatus?.isInFlight == true, "decoded Device updateStatus isInFlight")

        let rawPresence = Data("""
        {"device_id":"dev-1","online":true,"app_version":"0.1.18","remote_update_capable":true}
        """.utf8)
        let presence = try Wire.decoder.decode(PresencePayload.self, from: rawPresence)
        expect(presence.appVersion == "0.1.18" && presence.remoteUpdateCapable, "decoded PresencePayload update fields")
    }

    static func verifyPasswordAuthModelsAndErrors() throws {
        let reqData = try Wire.encoder.encode(PasswordResetRequestBody(email: "alice@example.com", locale: "zh-Hans"))
        let reqStr = String(decoding: reqData, as: UTF8.self)
        expect(reqStr.contains("\"email\":\"alice@example.com\""), "PasswordResetRequestBody encodes email")
        expect(reqStr.contains("\"locale\":\"zh-Hans\""), "PasswordResetRequestBody encodes locale")

        let confirmData = try Wire.encoder.encode(PasswordResetConfirmBody(email: "alice@example.com", code: "482910", newPassword: "new-password-123"))
        let confirmStr = String(decoding: confirmData, as: UTF8.self)
        expect(confirmStr.contains("\"new_password\":\"new-password-123\""), "PasswordResetConfirmBody encodes new_password")

        let changeData = try Wire.encoder.encode(ChangePasswordBody(currentPassword: "old-password", newPassword: "new-password"))
        let changeStr = String(decoding: changeData, as: UTF8.self)
        expect(changeStr.contains("\"current_password\":\"old-password\""), "ChangePasswordBody encodes current_password")
        expect(changeStr.contains("\"new_password\":\"new-password\""), "ChangePasswordBody encodes new_password")

        let caps = try Wire.decoder.decode(
            AuthCapabilitiesResponse.self,
            from: Data("""
            {"password_reset_enabled":true,"register_email_verification_required":true,"registration_open":true}
            """.utf8)
        )
        expect(caps.passwordResetEnabled && caps.registerEmailVerificationRequired && caps.registrationOpen, "AuthCapabilitiesResponse decodes fields")

        let resetResp = try Wire.decoder.decode(
            PasswordResetRequestResponse.self,
            from: Data("""
            {"ok":true,"cooldown_sec":60,"expires_in_sec":600}
            """.utf8)
        )
        expect(resetResp.ok && resetResp.cooldownSec == 60 && resetResp.expiresInSec == 600, "PasswordResetRequestResponse decodes fields")

        let changeResp = try Wire.decoder.decode(
            ChangePasswordResponse.self,
            from: Data("""
            {"ok":true,"access_token":"acc-new","refresh_token":"ref-new","token_type":"Bearer","expires_in":900,"user":{"id":"u1","email":"alice@example.com","role":"user"}}
            """.utf8)
        )
        let auth = changeResp.toAuthResponse()
        expect(auth.accessToken == "acc-new" && auth.refreshToken == "ref-new" && auth.expiresIn == 900 && auth.user.email == "alice@example.com", "ChangePasswordResponse converts to AuthResponse")

        let coolErr = ApiClient.parseApiError(
            status: 429,
            data: Data("""
            {"error":{"code":"cooldown_active","message":"please wait 42 seconds"},"retry_after_sec":42}
            """.utf8),
            retryAfterHeader: "40"
        )
        expect(coolErr.status == 429 && coolErr.code == "cooldown_active" && coolErr.retryAfterSec == 42, "parseApiError extracts retry_after_sec")

        let headerOnlyErr = ApiClient.parseApiError(
            status: 429,
            data: Data("""
            {"error":{"code":"cooldown_active","message":"please wait"}}
            """.utf8),
            retryAfterHeader: "35"
        )
        expect(headerOnlyErr.code == "cooldown_active" && headerOnlyErr.retryAfterSec == 35, "parseApiError falls back to Retry-After header")

        let wrongCur = ApiClient.parseApiError(
            status: 401,
            data: Data("""
            {"error":{"code":"invalid_current_password","message":"current password is incorrect"}}
            """.utf8)
        )
        expect(wrongCur.status == 401 && wrongCur.code == "invalid_current_password" && wrongCur.retryAfterSec == nil, "parseApiError parses invalid_current_password")
    }

    static func verifyAgentHistoryMessagesRestore() throws {
        let raw = Data("""
        {
          "type": "history_messages",
          "request_id": "req-hl-9",
          "agent_id": "agy",
          "conversation_id": "conv-agy-1",
          "has_more": true,
          "total_messages": 6,
          "messages": [
            {"role": "user", "text": "Pull code and install DeskPeer"},
            {"role": "assistant", "text": "Installed cleanly.", "thinking": "Checked repo", "model": "gemini-4", "tools": [{"name": "run_command", "summary": "git pull"}]}
          ]
        }
        """.utf8)
        let msg = try Wire.decoder.decode(AgentMessage.self, from: raw)
        expect(msg.type == AgentMessage.typeHistoryMessages && msg.messages?.count == 2 && msg.hasMore == true && msg.totalMessages == 6, "AgentMessage decodes history_messages with omitempty defaults")

        let agy = AgentDescriptor(id: "agy", name: "Antigravity CLI", kind: "agy", available: true, supportsStream: true, supportsPty: true)
        var st = AgentSessionState(agents: [agy], allowedRoots: ["/work"], selectedAgentId: "agy", selectedCwd: "/work")
        st = AgentStreamReducer.openHistory(state: st, item: AgentHistoryItem(agentId: "agy", cwd: "/work", conversationId: "conv-agy-1", title: "Pull Code"))
        st.pendingHistoryLoadRequestId = "req-hl-9"

        let stale = AgentStreamReducer.reduce(state: st, message: AgentMessage(
            type: AgentMessage.typeHistoryMessages,
            requestId: "other-req",
            conversationId: "conv-agy-1",
            messages: [AgentHistoryMessage(role: "user", text: "stale")]
        ))
        expect(stale.messages.isEmpty, "history_messages ignores stale request_id")

        let restored = AgentStreamReducer.reduce(state: st, message: msg)
        expect(restored.pendingHistoryLoadRequestId == nil && restored.messages.count == 2 && restored.messages[0].text == "Pull code and install DeskPeer" && restored.messages[1].tools.count == 1, "history_messages restores user and assistant messages")

        let oldHost = AgentStreamReducer.reduce(state: st, message: AgentMessage(
            type: AgentMessage.typeError,
            requestId: "req-hl-9",
            error: "unknown agent message type",
            errorCode: "invalid_message"
        ))
        expect(oldHost.pendingHistoryLoadRequestId == nil && oldHost.errorBanner == nil, "history_load invalid_message from older host fails silently")
    }

    static func verifyAgentModelEffortAndSlashCommands() throws {
        let raw = Data("""
        {
          "type": "catalog",
          "catalog": {
            "default_agent_id": "codex",
            "default_cwd": "/work",
            "allowed_roots": ["/work"],
            "agents": [
              {
                "id": "codex",
                "name": "Codex CLI",
                "kind": "codex",
                "available": true,
                "supports_stream": true,
                "supports_pty": true,
                "default_model": "gpt-5.4",
                "reasoning_efforts": ["low", "medium", "high", "xhigh"],
                "default_effort": "medium",
                "models": [
                  {"id": "gpt-5.4", "label": "GPT-5.4", "supported_efforts": ["low", "medium", "high", "xhigh"], "default_effort": "medium"},
                  {"id": "gpt-5.4-mini", "label": "GPT-5.4 Mini", "supported_efforts": ["low", "medium"], "default_effort": "low"}
                ],
                "slash_commands": [
                  {"command": "/plan", "description": "Plan mode"}
                ]
              },
              {
                "id": "claude",
                "name": "Claude Code",
                "kind": "claude",
                "available": true,
                "supports_stream": true,
                "supports_pty": true
              }
            ]
          }
        }
        """.utf8)
        let msg = try Wire.decoder.decode(AgentMessage.self, from: raw)
        var st = AgentStreamReducer.reduce(state: AgentSessionState(), message: msg)
        expect(st.selectedAgent?.models.count == 2 && st.selectedAgent?.slashCommands.count == 1, "AgentDescriptor decodes models, efforts, and slash_commands")

        st = AgentStreamReducer.selectModel(state: st, model: "gpt-5.4")
        st = AgentStreamReducer.selectEffort(state: st, effort: "xhigh")
        expect(st.selectedModel == "gpt-5.4" && st.selectedEffort == "xhigh", "selectModel and selectEffort update per-agent state")

        st = AgentStreamReducer.selectModel(state: st, model: "gpt-5.4-mini")
        expect(st.selectedModel == "gpt-5.4-mini" && st.selectedEffort == "", "selectModel clamps unsupported reasoning effort")

        st = AgentStreamReducer.selectAgent(state: st, agentId: "claude")
        expect(st.selectedModel == "", "per-agent model state is isolated across agents")
        st = AgentStreamReducer.selectAgent(state: st, agentId: "codex")
        expect(st.selectedModel == "gpt-5.4-mini", "returning to agent restores its selected model")

        let runWire = try Wire.encoder.encode(AgentMessage(type: AgentMessage.typeRun, model: "gpt-5.4", reasoningEffort: "xhigh"))
        let runDecoded = try Wire.decoder.decode(AgentMessage.self, from: runWire)
        expect(runDecoded.model == "gpt-5.4" && runDecoded.reasoningEffort == "xhigh", "AgentMessage round-trips reasoning_effort")

        let matches = AgentSlashCommand.matchingAll("／", cliCommands: st.selectedAgent?.slashCommands ?? [])
        expect(matches.contains(where: { $0.command == "/plan" && $0.isCli }) && matches.contains(where: { $0.command == "/diff" && !$0.isCli }), "matchingAll handles full-width Chinese slash and merges CLI commands")
        let filtered = AgentSlashCommand.matchingAll("／pl", cliCommands: st.selectedAgent?.slashCommands ?? [])
        expect(filtered.map(\.command) == ["/plan"], "matchingAll filters CLI slash commands with full-width slash")
    }

    static func verifyAgentMarkdownParser() {
        let sample = """
        ---

        ### 修复方案建议

        无需改动 `release.sh` 和 `.env`，只需统一调整。

        1. **方案 A（推荐，保持统一格式 `YYYY-MM-DD_HH-MM-SS-startup.log`） **
          - 归档时间戳改为取**被归档文件最后一条日志的写入时间**（跟踪 `lastWriteTime`）。
            - 跨天切割 → `2026-12-11_23-59-59-startup.log`
        - [x] 完成 `snake_case_name` 校验与 ~~旧逻辑~~ 清理，详见 [文档](https://example.com)

        > 引用说明：保持 *向后兼容*

        | 方案 | 命名示例 |
        | --- | :---: |
        | **A** | `startup.log` |

        ```swift
        print("ok")
        ```
        """
        let blocks = AgentMarkdownParser.parseBlocks(sample)
        expect(blocks.count == 10, "AgentMarkdownParser parses 10 GFM blocks")
        expect(blocks[0] == .horizontalRule, "HR parsed")
        expect(blocks[1] == .heading(level: 3, text: "修复方案建议"), "H3 parsed")
        if case let .orderedItem(_, marker, text) = blocks[3] {
            expect(marker == "1.", "ordered marker parsed")
            let spans = AgentMarkdownParser.parseInline(text)
            expect(spans.contains(where: { $0.bold && !$0.code && $0.text.contains("方案 A") }), "bold text parsed even with space before closing **")
            expect(spans.contains(where: { $0.bold && $0.code && $0.text == "YYYY-MM-DD_HH-MM-SS-startup.log" }), "nested inline code inside bold")
            expect(!spans.contains(where: { $0.text.contains("**") }), "no raw ** left")
        } else {
            expect(false, "expected ordered item at index 3")
        }
        if case let .bulletItem(indent, text) = blocks[4] {
            expect(indent == 1, "nested bullet indent level 1")
            let spans = AgentMarkdownParser.parseInline(text)
            expect(spans.contains(where: { $0.bold && $0.text == "被归档文件最后一条日志的写入时间" }), "CJK-adjacent bold parsed")
        } else {
            expect(false, "expected bullet item at index 4")
        }
        if case let .taskItem(_, checked, text) = blocks[6] {
            expect(checked, "checked task parsed")
            let spans = AgentMarkdownParser.parseInline(text)
            expect(spans.contains(where: { $0.code && $0.text == "snake_case_name" && !$0.italic }), "snake_case code preserved")
            expect(spans.contains(where: { $0.strike && $0.text == "旧逻辑" }), "strikethrough parsed")
            expect(spans.contains(where: { $0.linkURL == "https://example.com" && $0.text == "文档" }), "link parsed")
        } else {
            expect(false, "expected task item at index 6")
        }
        if case let .table(headers, aligns, rows) = blocks[8] {
            expect(headers == ["方案", "命名示例"] && aligns == ["left", "center"] && rows.count == 1, "GFM table parsed")
        } else {
            expect(false, "expected table at index 8")
        }
        expect(blocks[9] == .codeBlock(language: "swift", code: "print(\"ok\")"), "fenced code block parsed")
        let plainSnake = AgentMarkdownParser.parseInline("check my_var_name and *em*")
        expect(plainSnake.contains(where: { !$0.italic && $0.text.contains("my_var_name") }) && plainSnake.contains(where: { $0.italic && $0.text == "em" }), "plain snake_case stays unitalicized")
    }

    static func verifyAgentProjectTree() {
        let st = AgentSessionState(
            catalogLoaded: true,
            allowedRoots: ["/Users/alice", "/Users/alice/work/deskpeer", "/Users/alice/work/cross-agent-root"],
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice/work/deskpeer", agentIds: ["agy"], allowed: true, sessionCount: 2, lastUsedAt: 200),
                AgentDiscoveredWorkspace(path: "/Users/alice/work/gonavi", agentIds: ["agy"], allowed: true, sessionCount: 1, lastUsedAt: 300),
                AgentDiscoveredWorkspace(path: "/Users/alice/work/other", agentIds: ["codex"], allowed: true, sessionCount: 1, lastUsedAt: 700),
            ],
            canManageRoots: true,
            recentSessions: [
                AgentHistoryItem(agentId: "agy", cwd: "/Users/alice/work/deskpeer", conversationId: "c1", title: "Continue Open Code Session", updatedAt: 500, source: "native", origin: "client"),
                AgentHistoryItem(agentId: "agy", cwd: "/Users/alice/work/deskpeer", conversationId: "c2", title: "CLI Debug Run", updatedAt: 450, source: "native", origin: "cli"),
                AgentHistoryItem(agentId: "agy", cwd: "/Users/alice/work/gonavi", conversationId: "c3", title: "GoNavi Issue", updatedAt: 600, source: "native", origin: "client"),
                AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/other", conversationId: "c4", title: "Codex Session", updatedAt: 700, source: "native", origin: "cli"),
            ],
            selectedAgentId: "agy",
            selectedCwd: "/Users/alice/work/deskpeer",
            conversationId: "c1"
        )
        let groups = AgentProjectTreeBuilder.build(state: st)
        expect(groups.count == 2, "AgentProjectTreeBuilder hides umbrella home root and filters by selected agent")
        expect(groups[0].name == "deskpeer" && groups[0].isCurrent && groups[0].sessions.map(\.conversationId) == ["c1", "c2"], "current project pinned first with sorted sessions")
        expect(groups[1].name == "gonavi" && groups[1].sessions.map(\.conversationId) == ["c3"], "second project grouped cleanly")
        expect(!groups.contains(where: { $0.name == "other" || $0.name == "cross-agent-root" }), "selected agent sidebar excludes other agent and global allowed roots")

        let cliOnly = AgentProjectTreeBuilder.build(state: st, originFilter: "cli")
        expect(cliOnly.first?.sessions.map(\.conversationId) == ["c2"], "originFilter cli keeps only CLI sessions")

        let searched = AgentProjectTreeBuilder.build(state: st, query: "GoNavi")
        expect(searched.count == 1 && searched[0].name == "gonavi", "query filters projects and sessions")

        let emptyAgy = AgentSessionState(
            catalogLoaded: true,
            allowedRoots: ["/Users/alice/work/alpha", "/Users/alice/work/beta"],
            discoveredWorkspaces: [],
            selectedAgentId: "agy"
        )
        expect(AgentProjectTreeBuilder.build(state: emptyAgy).map(\.name) == ["alpha", "beta"], "allowed roots used as fallback when selected agent has no projects")

        let otherAgentOnly = AgentSessionState(
            catalogLoaded: true,
            allowedRoots: ["/Users/alice/work/alpha", "/Users/alice/work/beta"],
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice/work/other", agentIds: ["codex"], allowed: true, sessionCount: 1, lastUsedAt: 700),
            ],
            selectedAgentId: "agy"
        )
        expect(AgentProjectTreeBuilder.build(state: otherAgentOnly).isEmpty, "allowed roots do not leak when another agent has discovered workspaces")

        let umbrella = AgentSessionState(
            catalogLoaded: true,
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice", agentIds: ["claude"], allowed: true, sessionCount: 0, lastUsedAt: 0),
                AgentDiscoveredWorkspace(path: "/Users/alice/work/deskpeer", agentIds: ["claude"], allowed: true, sessionCount: 1, lastUsedAt: 100),
            ],
            selectedAgentId: "claude"
        )
        expect(AgentProjectTreeBuilder.build(state: umbrella).map(\.name) == ["deskpeer"], "empty umbrella parent hidden even when agent matches")

        let archiveState = AgentSessionState(
            catalogLoaded: true,
            allowedRoots: ["/Users/alice/work/active", "/Users/alice/work/empty"],
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice/work/active", agentIds: ["codex"], allowed: true, sessionCount: 1, lastUsedAt: 200),
                AgentDiscoveredWorkspace(path: "/Users/alice/work/empty", agentIds: ["codex"], allowed: true, sessionCount: 0, lastUsedAt: 0),
            ],
            recentSessions: [
                AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/active", conversationId: "active-1", title: "Active", updatedAt: 300),
                AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/old", conversationId: "archived-1", title: "Archived", updatedAt: 250, archived: true),
            ],
            selectedAgentId: "codex",
            selectedCwd: "/Users/alice/work/active"
        )
        expect(AgentProjectTreeBuilder.build(state: archiveState).map(\.name) == ["active", "empty"], "default tree shows active workspaces and hides archived ones")
        expect(AgentProjectTreeBuilder.build(state: archiveState, hideEmptyWorkspaces: true).map(\.name) == ["active"], "hideEmptyWorkspaces removes zero-session workspaces")
        expect(AgentProjectTreeBuilder.build(state: archiveState, archiveFilter: "archived").map(\.name) == ["old"], "archiveFilter archived shows only archived sessions")
        expect(Set(AgentProjectTreeBuilder.build(state: archiveState, archiveFilter: "all").map(\.name)) == Set(["active", "empty", "old"]), "archiveFilter all merges active, archived, and discovered workspaces")
        let knownSessionCountState = AgentSessionState(
            catalogLoaded: true,
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice/work/has-history", agentIds: ["codex"], allowed: true, sessionCount: 3),
            ],
            selectedAgentId: "codex"
        )
        expect(
            AgentProjectTreeBuilder.build(state: knownSessionCountState, hideEmptyWorkspaces: true).map(\.name) == ["has-history"],
            "hideEmptyWorkspaces keeps workspaces with known sessions even when rows are not loaded"
        )
        let mergedCatalog = AgentHistoryMerge.mergeCatalog(
            [AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/active", conversationId: "active-1", title: "Active")],
            existing: [AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/old", conversationId: "archived-1", title: "Archived", archived: true)]
        )
        expect(mergedCatalog.count == 2 && mergedCatalog.contains(where: { $0.archived && $0.conversationId == "archived-1" }), "catalog merge preserves archived history rows")

        expect(AgentProjectTreeBuilder.currentConversationTitle(state: st) == "Continue Open Code Session", "currentConversationTitle resolves active history title")
        expect(AgentProjectTreeBuilder.formatRelativeAge(unixSec: 100_000 - 30, nowSec: 100_000) == "now", "relative age now")
        expect(AgentProjectTreeBuilder.formatRelativeAge(unixSec: 100_000 - 7200, nowSec: 100_000) == "2h", "relative age hours")
        expect(AgentProjectTreeBuilder.formatRelativeAge(unixSec: 1000000 - 86400 * 3, nowSec: 1000000) == "3d", "relative age days")

        // Remote host file browse & attach wire + reducer verification
        let hostBrowseMsg = try! Wire.decoder.decode(
            AgentMessage.self,
            from: Data(#"{"type":"host_browse_result","request_id":"hb-1","cwd":"/repo","path":"/Users/me/Desktop","parent_path":"/Users/me","host_roots":[{"id":"workspace","label":"Workspace","path":"/repo","kind":"workspace"},{"id":"all_disks","label":"All Disks","kind":"all"}],"host_entries":[{"name":"shot.png","path":"/Users/me/Desktop/shot.png","size":2048,"is_image":true}]}"#.utf8)
        )
        expect(
            hostBrowseMsg.type == AgentMessage.typeHostBrowseResult &&
            hostBrowseMsg.parentPath == "/Users/me" &&
            hostBrowseMsg.hostRoots?.count == 2 &&
            hostBrowseMsg.hostEntries?.first?.isImage == true,
            "AgentMessage decodes host_browse_result with omitempty tolerance"
        )
        var hfState = AgentSessionState(
            selectedCwd: "/repo",
            isLoadingHostBrowse: true,
            pendingHostBrowseRequestId: "hb-1"
        )
        // Stale reply ignored
        let staleBrowse = AgentMessage(type: AgentMessage.typeHostBrowseResult, requestId: "hb-stale", path: "/stale")
        hfState = AgentStreamReducer.reduce(state: hfState, message: staleBrowse)
        expect(hfState.isLoadingHostBrowse && hfState.hostBrowsePath.isEmpty, "stale host_browse_result ignored")
        // Matching reply applied
        hfState = AgentStreamReducer.reduce(state: hfState, message: hostBrowseMsg)
        expect(!hfState.isLoadingHostBrowse && hfState.hostBrowsePath == "/Users/me/Desktop" && hfState.hostBrowseEntries.count == 1, "matching host_browse_result populates state")
        // Host attach error removes failed host attachment and sets hostBrowseError
        hfState.pendingAttachments = [
            AgentAttachmentItem(id: "up-h1", name: "shot.png", size: 2048, isImage: true, hostPath: "/Users/me/Desktop/shot.png", uploading: true),
        ]
        hfState = AgentStreamReducer.reduce(
            state: hfState,
            message: AgentMessage(type: AgentMessage.typeError, uploadId: "up-h1", error: "forbidden", errorCode: "path_forbidden")
        )
        expect(hfState.pendingAttachments.isEmpty && !(hfState.hostBrowseError ?? "").isEmpty, "failed host file attach removes pending chip and sets hostBrowseError")
        // Old-host invalid_message maps to upgrade message
        hfState.isLoadingHostBrowse = true
        hfState.pendingHostBrowseRequestId = "hb-old"
        hfState = AgentStreamReducer.reduce(
            state: hfState,
            message: AgentMessage(type: AgentMessage.typeError, requestId: "hb-old", error: "unknown agent message type \"host_browse\"", errorCode: "invalid_message")
        )
        expect(!hfState.isLoadingHostBrowse && (hfState.hostBrowseError ?? "").contains("DeskPeer"), "old host invalid_message maps to upgrade hint")

        // Windows/macOS host-confirmed text focus -> mobile tap-gated IME open
        let textFocusMsg = try! Wire.decoder.decode(
            ControlMessage.self,
            from: Data(#"{"type":"input.text_focus","enabled":true}"#.utf8)
        )
        expect(textFocusMsg.type == Wire.controlTextInputFocus && textFocusMsg.enabled == true, "ControlMessage decodes input.text_focus")
        var imeFocusTrigger = RemoteImeAutoTrigger()
        expect(imeFocusTrigger.onTextInputFocus(focused: true, nowMs: 1_000) == .none, "passive input.text_focus never opens IME")
        expect(
            imeFocusTrigger.onPrimaryTap(nowMs: 2_000, isTrackpad: false, currentCursorShape: "none", tapX: 0.5, tapY: 0.8, prevCursorX: 0.5, prevCursorY: 0.8) == .none,
            "tap while cursor is hidden arms pending wait"
        )
        expect(imeFocusTrigger.onTextInputFocus(focused: true, nowMs: 2_140) == .openNow, "host input.text_focus opens IME even when cursor stayed none/default")
        expect(imeFocusTrigger.onTextInputFocus(focused: true, nowMs: 2_200) == .none, "consumed tap does not double-open on duplicate focus pulse")

        // iOS VideoToolbox HEVC Annex-B parser & hardware-encoder recommendation policy
        expect(
            VideoCodecNegotiation.h265CodecParameters["profile-id"] == "1" &&
            VideoCodecNegotiation.h265CodecParameters["tier-flag"] == "0" &&
            VideoCodecNegotiation.h265CodecParameters["tx-mode"] == "SRST",
            "h265CodecParameters matches Pion HEVCMainFmtp"
        )
        let sampleVPS = Data([0x40, 0x01, 0x0c, 0x01, 0xff, 0xff, 0x01, 0x60])
        let sampleSPS = Data([0x42, 0x01, 0x01, 0x01, 0x60, 0x00, 0x00, 0x03])
        let samplePPS = Data([0x44, 0x01, 0xc1, 0x72, 0x86, 0x0c, 0x42, 0x24])
        let sampleIDR = Data([0x26, 0x01, 0xaf, 0x11, 0x22, 0x33])
        var hevcKey = Data([0x00, 0x00, 0x00, 0x01])
        hevcKey.append(sampleVPS)
        hevcKey.append(contentsOf: [0x00, 0x00, 0x01])
        hevcKey.append(sampleSPS)
        hevcKey.append(contentsOf: [0x00, 0x00, 0x00, 0x01])
        hevcKey.append(samplePPS)
        hevcKey.append(contentsOf: [0x00, 0x00, 0x00, 0x01, 0x46, 0x01, 0x50]) // AUD skipped
        hevcKey.append(contentsOf: [0x00, 0x00, 0x00, 0x01])
        hevcKey.append(sampleIDR)
        let parsedHevc = VideoCodecConfigParser.parseHEVCAnnexBFrame(hevcKey)
        expect(
            parsedHevc.vps == sampleVPS &&
            parsedHevc.sps == sampleSPS &&
            parsedHevc.pps == samplePPS &&
            parsedHevc.containsIRAP &&
            parsedHevc.hasVCLSlice &&
            parsedHevc.hvccPayload == Data([0x00, 0x00, 0x00, 0x06]) + sampleIDR &&
            parsedHevc.preDecodeAction(isKeyframe: true, hasActiveSession: false) == .decode,
            "parseHEVCAnnexBFrame extracts VPS/SPS/PPS, skips AUD, and emits 4-byte HVCC payload"
        )
        let corruptHevc = VideoCodecConfigParser.parseHEVCAnnexBFrame(Data([0x12, 0x34, 0x56, 0x78, 0x9a]))
        expect(
            corruptHevc.preDecodeAction(isKeyframe: true, hasActiveSession: true) == .requestKeyframe &&
            corruptHevc.preDecodeAction(isKeyframe: false, hasActiveSession: false) == .requestKeyframe &&
            corruptHevc.preDecodeAction(isKeyframe: false, hasActiveSession: true) == .acceptWithoutDecode,
            "corrupt/non-Annex-B HEVC requests keyframe when needed"
        )
        let seiAndParams = VideoCodecConfigParser.parseHEVCAnnexBFrame(
            Data([0x00, 0x00, 0x00, 0x01]) + sampleVPS + Data([0x00, 0x00, 0x00, 0x01, 0x4e, 0x01, 0x05, 0x01, 0xaa])
        )
        expect(
            !seiAndParams.hasVCLSlice &&
            seiAndParams.preDecodeAction(isKeyframe: true, hasActiveSession: false) == .acceptWithoutDecode,
            "VPS+SEI without VCL slice is accepted without calling VideoToolbox"
        )
        let macRec = VideoCodecNegotiation.resolveHostCodecRecommendation(
            selectedCodec: .av1,
            activeCodec: .av1,
            negotiatedCodecs: [.hevc, .av1, .h264],
            remoteHardwareEncoders: [.hevc, .h264],
            localHardwareDecodeCodecs: [.hevc, .av1, .h264]
        )
        expect(
            macRec == HostCodecRecommendation(activeCodec: .av1, hostUsesSoftwareEncoding: true, localUsesSoftwareDecode: false),
            "recommends hardware HEVC when Mac host encodes AV1 on CPU"
        )
        expect(
            VideoCodecNegotiation.resolveHostCodecRecommendation(
                selectedCodec: .av1,
                activeCodec: .av1,
                negotiatedCodecs: [.hevc, .av1, .h264],
                remoteHardwareEncoders: [.hevc, .av1, .h264],
                localHardwareDecodeCodecs: [.hevc, .av1, .h264]
            ) == nil,
            "does not warn when both host and client have hardware AV1"
        )

        // iOS software I420 upload ring keeps GPU-busy slots retired until completion.
        var uploadRing = SoftwareFrameUploadRing(capacity: 3)
        expect(uploadRing.freeSlotCount == 3, "upload ring starts with three free slots")
        let slotA = uploadRing.acquire()
        let slotB = uploadRing.acquire()
        let slotC = uploadRing.acquire()
        expect(
            slotA != nil && slotB != nil && slotC != nil &&
            Set([slotA!, slotB!, slotC!]).count == 3 &&
            uploadRing.acquire() == nil,
            "upload ring hand out three distinct slots without blocking"
        )
        uploadRing.cancelAcquire(slotC!)
        expect(
            uploadRing.freeSlotCount == 1 &&
            uploadRing.acquire() == slotC &&
            uploadRing.freeSlotCount == 0,
            "cancelAcquire returns an unpublished upload slot"
        )
        uploadRing.cancelAcquire(slotC!)
        uploadRing.activate(slotA!)
        uploadRing.retainForDraw(slotA!)
        uploadRing.retainForDraw(slotA!)
        uploadRing.activate(slotB!)
        expect(
            uploadRing.activeSlot == slotB &&
            uploadRing.freeSlotCount == 1 &&
            !uploadRing.releaseAfterDraw(slotA!) &&
            uploadRing.releaseAfterDraw(slotA!) &&
            uploadRing.freeSlotCount == 2,
            "replaced upload slot stays retired until all GPU draws finish"
        )
        uploadRing.retainForDraw(slotB!)
        expect(
            !uploadRing.clearActive() &&
            uploadRing.activeSlot == nil &&
            uploadRing.freeSlotCount == 2 &&
            uploadRing.releaseAfterDraw(slotB!) &&
            uploadRing.freeSlotCount == 3,
            "hardware frame transition retires software slot until GPU completes"
        )
        let idle = uploadRing.acquire()!
        uploadRing.activate(idle)
        let replacement = uploadRing.acquire()!
        expect(
            uploadRing.activate(replacement) &&
            uploadRing.activeSlot == replacement &&
            uploadRing.freeSlotCount == 2,
            "replacing idle active upload slot frees it immediately"
        )
    }
}
