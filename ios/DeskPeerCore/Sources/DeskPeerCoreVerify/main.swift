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
    static func main() throws {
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
        expect(decodedAccept?.accepted == true && decodedAccept?.videoCodecs == ["av1", "vp9"], "SessionAcceptPayload decodes without optional fields")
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
        let winTargetDevice = Device(id: "win-1", name: "Workstation", platform: "windows", role: "target", online: true, deviceCode: "482910374")
        expect(iosCtrlDevice.isMobilePlatform && !iosCtrlDevice.isRemoteControllable, "iOS controller is mobile & not controllable")
        expect(!winTargetDevice.isMobilePlatform && winTargetDevice.isRemoteControllable && winTargetDevice.deviceCode == "482910374", "Windows target is controllable with deviceCode")

        let decodedDeviceWithCode = try Wire.decoder.decode(
            Device.self,
            from: Data(#"{"id":"dev-9","name":"Studio-Mac","platform":"darwin","device_code":"482910374"}"#.utf8)
        )
        let decodedDeviceWithoutCode = try Wire.decoder.decode(
            Device.self,
            from: Data(#"{"id":"dev-ctrl","name":"iPhone","platform":"ios"}"#.utf8)
        )
        expect(decodedDeviceWithCode.deviceCode == "482910374" && decodedDeviceWithoutCode.deviceCode.isEmpty, "Device decodes device_code when present and defaults empty when omitted")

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

        let memStore = InMemorySecureStore()
        expect(memStore.themePreset(defaultPreset: "12t") == "12t" && memStore.trackpadSensitivity() == 1.0 && memStore.hapticFeedback(), "default 12T store values")
        memStore.setThemePreset("classic")
        memStore.setTrackpadSensitivity(5.0)
        memStore.setHapticFeedback(false)
        expect(memStore.themePreset(defaultPreset: "12t") == "classic" && memStore.trackpadSensitivity() == 2.5 && !memStore.hapticFeedback(), "store clamps sensitivity & persists preset/haptic")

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

        expect(SessionOrientation.default == .portrait && !SessionOrientation.default.isLandscape, "SessionOrientation defaults to portrait")
        expect(SessionOrientation.portrait.toggled() == .landscape && SessionOrientation.landscape.isLandscape, "SessionOrientation toggles to landscape")
        expect(SessionOrientation.landscape.toggled() == .portrait, "SessionOrientation toggles back to portrait")

        expect(PointerControlMode.default == .directTouch && !PointerControlMode.default.isVirtualMouse, "PointerControlMode defaults to directTouch")
        expect(PointerControlMode.directTouch.toggled() == .virtualMouse && PointerControlMode.virtualMouse.isVirtualMouse, "PointerControlMode toggles to virtualMouse")
        let clampedPad = VirtualMouseMath.clampPadOffset(x: -50, y: 9999, containerWidth: 390, containerHeight: 844, padWidth: 216, padHeight: 120, margin: 12)
        expect(abs(clampedPad.x - 12) < 0.01 && abs(clampedPad.y - (844 - 12 - 120)) < 0.01, "VirtualMouseMath clamps pad offset within viewport")
        let projectedCursor = VirtualMouseMath.cursorScreenPosition(normalizedX: 0.5, normalizedY: 0.5, viewWidth: 1000, viewHeight: 500, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 2.0, panX: 40, panY: -20)
        expect(projectedCursor != nil && abs(projectedCursor!.x - 540) < 0.5 && abs(projectedCursor!.y - 230) < 0.5, "VirtualMouseMath projects zoomed cursor accurately")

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
            size: 5
        )
        let bgMetaData = try BackgroundIpaDownloader.encodePendingMeta(bgMeta)
        expect(try BackgroundIpaDownloader.decodePendingMeta(bgMetaData) == bgMeta, "PendingDownloadMeta round-trips cleanly")
        let shaFile = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-verify-\(UUID().uuidString).bin")
        defer { try? FileManager.default.removeItem(at: shaFile) }
        try Data("hello".utf8).write(to: shaFile)
        expect(try BackgroundIpaDownloader.verifyFileSha256(at: shaFile, expected: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"), "verifyFileSha256 accepts matching digest")
        expect(!(try BackgroundIpaDownloader.verifyFileSha256(at: shaFile, expected: "0000000000000000000000000000000000000000000000000000000000000000")), "verifyFileSha256 rejects wrong digest")

        expect(
            SignalErrorFormatter.format("target device is offline").contains("未连接到信令服务器"),
            "SignalErrorFormatter translates target device is offline"
        )
        expect(SignalErrorFormatter.format(nil) == "信令服务返回错误", "SignalErrorFormatter handles nil")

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

        print("DeskPeerCoreVerify: all checks passed")
    }
}
