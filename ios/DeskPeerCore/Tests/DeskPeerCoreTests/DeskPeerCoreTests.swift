import XCTest
@testable import DeskPeerCore

final class DeskPeerCoreTests: XCTestCase {
    func testIdentityEncryptDecryptRoundTrip() throws {
        let targetId = SecureMessageCrypto.generateIdentity()
        let bundle = try SecureMessageCrypto.publicBundle(for: targetId)
        XCTAssertTrue(SecureMessageCrypto.hasEd25519PublicKey(publicBundle: bundle))

        let ctx = SecureMessageCrypto.sessionContext(sessionId: "sess-1", controllerId: "ctrl-1", targetId: "tgt-1")
        let secret = Data("482910".utf8)
        let sealed = try SecureMessageCrypto.encrypt(publicBundle: bundle, plaintext: secret, context: ctx)
        let opened = try SecureMessageCrypto.decrypt(identity: targetId, encoded: sealed, context: ctx)
        XCTAssertEqual(opened, secret)

        XCTAssertThrowsError(try SecureMessageCrypto.decrypt(identity: targetId, encoded: sealed, context: "wrong-context"))
    }

    func testSdpFingerprintSignAndVerify() throws {
        let id = SecureMessageCrypto.generateIdentity()
        let bundle = try SecureMessageCrypto.publicBundle(for: id)
        let sdp = [
            "v=0",
            "o=- 123 2 IN IP4 127.0.0.1",
            "a=fingerprint:sha-256 AA:BB:CC:DD:11:22:33:44",
            "m=video 9 UDP/TLS/RTP/SAVPF 96",
        ].joined(separator: "\r\n") + "\r\n"
        let sig = try SecureMessageCrypto.signSdpFingerprint(
            identity: id,
            sessionId: "s-1",
            fromDeviceId: "dev-a",
            toDeviceId: "dev-b",
            role: "offer",
            sdp: sdp
        )
        XCTAssertTrue(SecureMessageCrypto.verifySdpFingerprint(
            publicBundle: bundle,
            sessionId: "s-1",
            fromDeviceId: "dev-a",
            toDeviceId: "dev-b",
            role: "offer",
            sdp: sdp,
            signature: sig
        ))
        XCTAssertFalse(SecureMessageCrypto.verifySdpFingerprint(
            publicBundle: bundle,
            sessionId: "s-1",
            fromDeviceId: "dev-a",
            toDeviceId: "dev-b",
            role: "answer",
            sdp: sdp,
            signature: sig
        ))
        XCTAssertEqual(VideoCodec.fromRtpName("video/AV1X"), .av1)
    }

    func testDeviceFingerprintAndProtocolEnvelope() throws {
        let dev = Device(id: "dev-1", name: "Office-PC", platform: "windows", publicKey: "{\"ed25519\":\"abc\"}")
        XCTAssertNotEqual(dev.fingerprintShort(), "UNVERIFIED")
        XCTAssertEqual(dev.fingerprintShort().split(separator: "·").count, 4)

        let req = SessionRequestPayload(
            mode: Wire.modeTrusted,
            capabilities: ["screen", "input"],
            videoCodecs: ["vp9", "vp8"],
            transport: "p2p"
        )
        let env = try Envelope.make(
            type: Wire.typeSessionRequest,
            sessionId: "s-99",
            deviceId: "ctrl-1",
            targetDeviceId: "dev-1",
            payloadObject: req
        )
        let decoded = try env.decodePayload(SessionRequestPayload.self)
        XCTAssertEqual(decoded?.mode, Wire.modeTrusted)
        XCTAssertEqual(decoded?.videoCodecs, ["vp9", "vp8"])

        let ice = try Wire.decoder.decode(
            IcePayload.self,
            from: Data(#"{"candidate":"candidate:1 1 udp 2122 203.0.113.10 50000 typ srflx"}"#.utf8)
        )
        XCTAssertEqual(ice.sdpMLineIndex, 0)

        let perms = try Wire.decoder.decode(Permissions.self, from: Data(#"{"screen":true,"clipboard":true}"#.utf8))
        XCTAssertTrue(perms.screen)
        XCTAssertTrue(perms.clipboard)
        XCTAssertFalse(perms.mouse)
        XCTAssertFalse(perms.keyboard)
        XCTAssertFalse(perms.files)

        let iceCreds = try Wire.decoder.decode(IceCredentials.self, from: Data(#"{"urls":["stun:stun.example:3478"]}"#.utf8))
        XCTAssertEqual(iceCreds.urls, ["stun:stun.example:3478"])
        XCTAssertEqual(iceCreds.username, "")
        XCTAssertEqual(iceCreds.expiresAt, 0)

        let ctrl = try Wire.decoder.decode(
            ControlMessage.self,
            from: Data(#"{"type":"monitors","monitors":[{"name":"Main","width":2560,"height":1440,"primary":true}],"relay":true}"#.utf8)
        )
        XCTAssertEqual(ctrl.monitors?.first?.id, 0)
        XCTAssertEqual(ctrl.monitors?.first?.name, "Main")
        XCTAssertEqual(ctrl.relay, true)
    }

    func testDeviceCodeAndGuestJoinResponseOmitemptyDecoding() throws {
        let fullDevice = try Wire.decoder.decode(
            Device.self,
            from: Data(#"{"id":"dev-9","name":"Studio-Mac","platform":"darwin","device_code":"482910374"}"#.utf8)
        )
        XCTAssertEqual(fullDevice.deviceCode, "482910374")

        let omittedDevice = try Wire.decoder.decode(
            Device.self,
            from: Data(#"{"id":"dev-ctrl","name":"iPhone","platform":"ios"}"#.utf8)
        )
        XCTAssertEqual(omittedDevice.deviceCode, "")

        let fullGuestJoin = try Wire.decoder.decode(
            GuestJoinResponse.self,
            from: Data(#"{"device_id":"guest-1","token":"tok-1","expires_at":1700000000,"target":{"id":"dev-9","name":"Studio-Mac","device_code":"482910374"},"allow_unattended":true}"#.utf8)
        )
        XCTAssertTrue(fullGuestJoin.allowUnattended)
        XCTAssertEqual(fullGuestJoin.target.deviceCode, "482910374")

        let omittedGuestJoin = try Wire.decoder.decode(
            GuestJoinResponse.self,
            from: Data(#"{"device_id":"guest-2","token":"tok-2","target":{"id":"dev-2","name":"Temp-PC"}}"#.utf8)
        )
        XCTAssertFalse(omittedGuestJoin.allowUnattended)
        XCTAssertEqual(omittedGuestJoin.expiresAt, 0)
        XCTAssertEqual(omittedGuestJoin.target.deviceCode, "")

        let constructed = GuestJoinResponse(
            deviceId: "guest-3",
            token: "tok-3",
            target: Device(id: "dev-3", name: "Host", deviceCode: "111222333")
        )
        XCTAssertFalse(constructed.allowUnattended)
        XCTAssertEqual(constructed.target.deviceCode, "111222333")
    }

    func testRemoteCodeFormatterAndTouchMath() {
        XCTAssertEqual(RemoteCodeFormatter.normalize("482-910-374abc"), "482910374")
        XCTAssertEqual(RemoteCodeFormatter.format("482910374"), "482-910-374")
        XCTAssertEqual(RemoteCodeFormatter.formatSpaced("482910374"), "482 910 374")

        let wheel = TouchGestureMath.naturalWheelSteps(accumX: 5, accumY: -90, stepPx: 40, deltaPerStep: 60)
        XCTAssertEqual(wheel.deltaY, -120)
        XCTAssertEqual(wheel.deltaX, 0)

        let zp = TouchGestureMath.computeZoomPan(
            oldZoom: 1.0,
            oldPanX: 0,
            oldPanY: 0,
            scaleFactor: 2.0,
            centroidDeltaX: 0,
            centroidDeltaY: 0,
            focalX: 200,
            focalY: 150,
            viewWidth: 400,
            viewHeight: 300
        )
        XCTAssertEqual(zp.zoomScale, 2.0)
    }

    func testCodecNegotiationAndCandidateFiltering() {
        let all = VideoCodecNegotiation.negotiationOrder(local: [.vp8, .vp9, .av1], remote: [.vp8, .vp9, .av1])
        XCTAssertEqual(all, [.av1, .vp9, .vp8])
        XCTAssertEqual(VideoCodecNegotiation.automaticCodec(negotiated: all), .av1)
        XCTAssertEqual(VideoCodecNegotiation.nextFallback(active: .av1, negotiated: all), .vp9)
        XCTAssertEqual(VideoCodecNegotiation.nextFallback(active: .av1, negotiated: [.av1, .vp8]), .vp8)
        XCTAssertEqual(VideoCodecNegotiation.nextFallback(active: .vp9, negotiated: all), .vp8)
        XCTAssertNil(VideoCodecNegotiation.nextFallback(active: .vp8, negotiated: all))

        let order = VideoCodecNegotiation.negotiationOrder(local: [.vp8, .vp9, .av1], remote: [.vp8, .vp9])
        XCTAssertEqual(order, [.vp9, .vp8])
        XCTAssertEqual(VideoCodecNegotiation.automaticCodec(negotiated: order), .vp9)
        XCTAssertEqual(VideoCodecNegotiation.negotiationOrder(local: [.av1], remote: [.av1]), [.av1])

        let offer = [
            "v=0",
            "m=video 9 UDP/TLS/RTP/SAVPF 96 97 98 99 45 46",
            "a=rtcp-fb:* transport-cc",
            "a=rtpmap:96 VP8/90000",
            "a=rtpmap:97 rtx/90000",
            "a=fmtp:97 apt=96",
            "a=rtpmap:98 VP9/90000",
            "a=rtpmap:99 rtx/90000",
            "a=fmtp:99 apt=98",
            "a=rtpmap:45 AV1/90000",
            "a=rtpmap:46 rtx/90000",
            "a=fmtp:46 apt=45",
            "m=video 9 UDP/TLS/RTP/SAVPF 96 97 98 99",
            "a=rtpmap:96 VP8/90000",
            "a=rtpmap:97 rtx/90000",
            "a=fmtp:97 apt=96",
            "a=rtpmap:98 VP9/90000",
            "a=rtpmap:99 rtx/90000",
            "a=fmtp:99 apt=98",
        ].joined(separator: "\r\n") + "\r\n"
        XCTAssertEqual(VideoCodecNegotiation.codecsPresentInOfferSdp(offer), [.vp8, .vp9, .av1])
        let pinned = VideoCodecNegotiation.pinVideoOfferSdp(sdp: offer, codecs: [.av1, .vp9])
        XCTAssertTrue(pinned.contains("m=video 9 UDP/TLS/RTP/SAVPF 45 46\r\n"))
        XCTAssertTrue(pinned.contains("a=rtcp-fb:* transport-cc\r\n"))
        XCTAssertTrue(pinned.contains("a=rtpmap:45 AV1/90000\r\n"))
        XCTAssertTrue(pinned.contains("a=fmtp:46 apt=45\r\n"))
        XCTAssertTrue(pinned.contains("m=video 9 UDP/TLS/RTP/SAVPF 98 99\r\n"))
        XCTAssertTrue(pinned.contains("a=rtpmap:98 VP9/90000\r\n"))
        XCTAssertFalse(pinned.contains("VP8/90000"))

        let fit = RemoteViewport.fitRect(viewWidth: 400, viewHeight: 800, remoteWidth: 1920, remoteHeight: 1080)
        XCTAssertEqual(fit.left, 0, accuracy: 0.01)
        XCTAssertEqual(fit.top, 287.5, accuracy: 0.01)
        XCTAssertEqual(fit.width, 400, accuracy: 0.01)
        XCTAssertEqual(fit.height, 225, accuracy: 0.01)
        let mappedTopLeft = RemoteViewport.mapLocalToRemote(localX: 0, localY: 287.5, viewWidth: 400, viewHeight: 800, remoteWidth: 1920, remoteHeight: 1080)
        XCTAssertNotNil(mappedTopLeft)
        XCTAssertEqual(mappedTopLeft?.x ?? -1, 0, accuracy: 0.01)
        XCTAssertEqual(mappedTopLeft?.y ?? -1, 0, accuracy: 0.01)
        XCTAssertNil(RemoteViewport.mapLocalToRemote(localX: 200, localY: 100, viewWidth: 400, viewHeight: 800, remoteWidth: 1920, remoteHeight: 1080))
        let zoomed = RemoteViewport.mapZoomedLocalToRemote(localX: 200, localY: 400, viewWidth: 400, viewHeight: 800, remoteWidth: 1920, remoteHeight: 1080, zoomScale: 2.0, panX: 0, panY: 0)
        XCTAssertEqual(zoomed?.x ?? -1, 0.5, accuracy: 0.01)
        XCTAssertEqual(zoomed?.y ?? -1, 0.5, accuracy: 0.01)

        XCTAssertEqual(TextInputHelper.splitCommitEvents("a\r\nb\n"), [.text("a"), .enter, .text("b"), .enter])
        XCTAssertEqual(InputMappings.modifiers(forPlatform: "darwin").first?.label, "Cmd")
        XCTAssertEqual(InputMappings.modifiers(forPlatform: "macos").first?.label, "Cmd")
        XCTAssertEqual(InputMappings.modifiers(forPlatform: "windows").first?.label, "Ctrl")

        let urls = ["turn:turn.syngnat.top:3478?transport=udp", "turns:turn.syngnat.top:5349?transport=tcp"]
        XCTAssertEqual(VideoCodecNegotiation.selectIceUrls(urls: urls, forceTurn: false), ["stun:stun.syngnat.top:3478"])
        XCTAssertEqual(VideoCodecNegotiation.selectIceUrls(urls: urls, forceTurn: true), urls)

        XCTAssertFalse(VideoCodecNegotiation.isIceCandidateAllowed("candidate:1 1 udp 2122 198.18.0.1 50000 typ host", forceTurn: false))
        XCTAssertFalse(VideoCodecNegotiation.isIceCandidateAllowed("candidate:1 1 udp 2122 127.0.0.1 50000 typ host", forceTurn: false))
        XCTAssertTrue(VideoCodecNegotiation.isIceCandidateAllowed("candidate:1 1 udp 2122 203.0.113.10 50000 typ srflx", forceTurn: false))
        XCTAssertFalse(VideoCodecNegotiation.isIceCandidateAllowed("candidate:1 1 udp 1677 23.132.252.108 50000 typ relay", forceTurn: false))
        XCTAssertTrue(VideoCodecNegotiation.isIceCandidateAllowed("candidate:1 1 udp 1677 23.132.252.108 50000 typ relay", forceTurn: true))

        let anchor = FloatingDockMath.snapToEdge(
            x: 700, y: 200, containerWidth: 800, containerHeight: 400, dockWidth: 50, dockHeight: 108,
            insetLeft: 20, insetTop: 10, insetRight: 20, insetBottom: 10, margin: 12
        )
        XCTAssertTrue(anchor.onRightEdge)
        let clamped = FloatingDockMath.clampOffset(
            x: -50, y: 900, containerWidth: 800, containerHeight: 400, dockWidth: 50, dockHeight: 108,
            insetLeft: 20, insetTop: 10, insetRight: 20, insetBottom: 10, margin: 12
        )
        XCTAssertEqual(clamped.x, 32, accuracy: 0.01)
        XCTAssertEqual(clamped.y, 270, accuracy: 0.01)

        let store = InMemorySecureStore()
        XCTAssertEqual(store.themePreset(defaultPreset: "12t"), "12t")
        XCTAssertEqual(store.trackpadSensitivity(), 1.0, accuracy: 0.001)
        XCTAssertTrue(store.hapticFeedback())
        store.setTrackpadSensitivity(0.1)
        XCTAssertEqual(store.trackpadSensitivity(), 0.5, accuracy: 0.001)
    }

    func testApiBaseURLValidation() throws {
        XCTAssertEqual(try ApiClient.validateAndNormalizeBaseURL("https://signal.syngnat.top:8443/"), "https://signal.syngnat.top:8443")
        XCTAssertEqual(try ApiClient.validateAndNormalizeBaseURL("https://43.139.148.5/"), "https://43.139.148.5")
        XCTAssertEqual(try ApiClient.validateAndNormalizeBaseURL("http://127.0.0.1:8080/"), "http://127.0.0.1:8080")
        XCTAssertThrowsError(try ApiClient.validateAndNormalizeBaseURL("http://signal.syngnat.top:8443"))
        XCTAssertTrue(ApiClient.isDefaultServerURL(""))
        XCTAssertTrue(ApiClient.isDefaultServerURL("https://43.139.148.5/"))
        XCTAssertEqual(ApiClient.editableServerURL("https://43.139.148.5/"), "")
        XCTAssertEqual(ApiClient.editableServerURL("https://custom.example:8443/"), "https://custom.example:8443")
        XCTAssertEqual(try ApiClient.resolveBaseURL(""), ApiClient.defaultServerURL)
        for legacy in [
            "https://signal.syngnat.top:8443",
            "HTTPS://SIGNAL.SYNGNAT.TOP:8443/",
            "https://signal.syngnat.top",
            "https://signal-direct.syngnat.top:8443",
            "https://signal-direct.syngnat.top/",
        ] {
            XCTAssertTrue(ApiClient.isLegacyDefaultServerURL(legacy))
            XCTAssertTrue(ApiClient.isDefaultServerURL(legacy))
            XCTAssertEqual(ApiClient.editableServerURL(legacy), "")
            XCTAssertEqual(try ApiClient.resolveBaseURL(legacy), ApiClient.defaultServerURL)
        }
        XCTAssertFalse(ApiClient.isLegacyDefaultServerURL("https://custom.example:8443"))
        XCTAssertEqual(try ApiClient.resolveBaseURL("https://custom.example:8443/"), "https://custom.example:8443")
    }

    func testApiClientMigratesLegacyDefaultServerURL() async {
        let store = InMemorySecureStore()
        store.setServerUrl("https://signal.syngnat.top:8443")
        let client = ApiClient(secureStore: store)
        let currentURL = await client.currentBaseUrl()
        XCTAssertEqual(currentURL, ApiClient.defaultServerURL)
        XCTAssertEqual(store.serverUrl(defaultURL: ApiClient.defaultServerURL), ApiClient.defaultServerURL)
    }

    func testQrSessionIdExtraction() {
        XCTAssertEqual(ApiClient.extractQrSessionId("deskpeer://qr-approve?id=qr_1234567890"), "qr_1234567890")
        XCTAssertEqual(ApiClient.extractQrSessionId("  deskpeer://qr-auth?id=qr-session-42&server=https://signal.syngnat.top  "), "qr-session-42")
        XCTAssertEqual(ApiClient.extractQrSessionId("https://signal.syngnat.top:8443/qr?id=web.qr.99"), "web.qr.99")
        XCTAssertEqual(ApiClient.extractQrSessionId("raw_qr_id_01"), "raw_qr_id_01")
        XCTAssertNil(ApiClient.extractQrSessionId(""))
        XCTAssertNil(ApiClient.extractQrSessionId("https://example.com/nope"))
        XCTAssertNil(ApiClient.extractQrSessionId("deskpeer://qr-approve?id=ab"))
    }

    func testNatProbeAndSessionRequestHints() throws {
        let txId: [UInt8] = [10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120]
        let (req, gotTx) = NatProbe.buildBindingRequest(txId: txId)
        XCTAssertEqual(req.count, 20)
        XCTAssertEqual(gotTx, txId)

        let xorPort = UInt16(41234 ^ 0x2112)
        let respHeader: [UInt8] = [
            0x01, 0x01, 0x00, 0x0c,
            0x21, 0x12, 0xa4, 0x42,
        ]
        let respAttr: [UInt8] = [
            0x00, 0x20, 0x00, 0x08,
            0x00, 0x01, UInt8(xorPort >> 8), UInt8(xorPort & 0xff),
            198 ^ 0x21, 51 ^ 0x12, 100 ^ 0xa4, 5 ^ 0x42,
        ]
        var resp: [UInt8] = respHeader + txId + respAttr
        let parsed = NatProbe.parseBindingResponse(resp, expectedTxId: txId)
        XCTAssertEqual(parsed?.host, "198.51.100.5")
        XCTAssertEqual(parsed?.port, 41234)
        resp[19] ^= 0xff
        XCTAssertNil(NatProbe.parseBindingResponse(resp, expectedTxId: txId))

        let pair = NatProbe.resolveStunPair(iceUrls: ["stun:stun.syngnat.top:3478", "turn:turn.syngnat.top:3478"])
        XCTAssertEqual(pair?.primary, StunEndpoint(host: "stun.syngnat.top", port: 3478))
        XCTAssertEqual(pair?.secondary, StunEndpoint(host: "stun.syngnat.top", port: 3479))

        let portlessPair = NatProbe.resolveStunPair(iceUrls: ["turn:turn.example.com?transport=udp"])
        XCTAssertEqual(portlessPair?.primary, StunEndpoint(host: "stun.example.com", port: 3478))
        let doubleStunPair = NatProbe.resolveStunPair(iceUrls: ["turn:stun.example.com:3478"])
        XCTAssertEqual(doubleStunPair?.primary, StunEndpoint(host: "stun.example.com", port: 3478))

        XCTAssertEqual(
            VideoCodecNegotiation.selectIceUrls(urls: ["turn:turn.example.com?transport=udp"], forceTurn: false),
            ["stun:stun.example.com:3478"]
        )
        XCTAssertEqual(
            VideoCodecNegotiation.selectIceUrls(urls: ["stuns:stun.example.com:5349"], forceTurn: false),
            ["stuns:stun.example.com:5349", "stun:stun.example.com:3478"]
        )
        let sampleVideoSdp = "v=0\r\nm=video 9 UDP/TLS/RTP/SAVPF 98 96\r\na=rtpmap:96 VP8/90000\r\na=rtpmap:98 VP9/90000\r\n"
        XCTAssertEqual(
            VideoCodecNegotiation.firstCodecsPerVideoSection(sdp: sampleVideoSdp),
            [.vp9]
        )

        let payload = SessionRequestPayload(
            mode: Wire.modeTrusted,
            capabilities: ["screen"],
            transport: "p2p",
            natType: NatProbeResult.typeCone
        )
        let data = try Wire.encoder.encode(payload)
        let decoded = try Wire.decoder.decode(SessionRequestPayload.self, from: data)
        XCTAssertEqual(decoded.natType, NatProbeResult.typeCone)
        XCTAssertNil(decoded.natPortStep)
    }

    func testSessionOrientationDefaultsToPortraitAndToggles() {
        XCTAssertEqual(SessionOrientation.default, .portrait)
        XCTAssertFalse(SessionOrientation.default.isLandscape)
        let landscape = SessionOrientation.portrait.toggled()
        XCTAssertEqual(landscape, .landscape)
        XCTAssertTrue(landscape.isLandscape)
        XCTAssertEqual(landscape.toggled(), .portrait)
    }

    func testVirtualMouseMathAndPointerMode() {
        XCTAssertEqual(PointerControlMode.default, .directTouch)
        XCTAssertEqual(PointerControlMode.directTouch.toggled(), .virtualMouse)
        XCTAssertTrue(PointerControlMode.virtualMouse.isVirtualMouse)

        let clamped = VirtualMouseMath.clampPadOffset(
            x: -20,
            y: 2000,
            containerWidth: 390,
            containerHeight: 844,
            padWidth: 216,
            padHeight: 120,
            margin: 12
        )
        XCTAssertEqual(clamped.x, 12, accuracy: 0.01)
        XCTAssertEqual(clamped.y, 712, accuracy: 0.01)

        let pt = VirtualMouseMath.cursorScreenPosition(
            normalizedX: 0.5,
            normalizedY: 0.5,
            viewWidth: 1000,
            viewHeight: 500,
            remoteWidth: 1920,
            remoteHeight: 1080,
            zoomScale: 2.0,
            panX: 40,
            panY: -20
        )
        XCTAssertNotNil(pt)
        XCTAssertEqual(pt?.x ?? 0, 540, accuracy: 0.5)
        XCTAssertEqual(pt?.y ?? 0, 230, accuracy: 0.5)
    }

    func testAppUpdateCheckerReleaseParsingAndFormatting() throws {
        XCTAssertEqual(AppUpdateChecker.compareVersions("0.0.44", "0.0.43"), 1)
        XCTAssertEqual(AppUpdateChecker.compareVersions("0.0.43", "v0.0.43"), 0)
        XCTAssertEqual(AppUpdateChecker.compareVersions("0.0.10", "0.0.9"), 1)
        XCTAssertEqual(AppUpdateChecker.compareVersions("0.1.0", "0.0.99"), 1)

        let notes = AppUpdateChecker.formatReleaseNotes("""
        ## 更新亮点
        - **iOS**: 新增 [应用内检查更新](https://example.com)
        * `Android`: 一键下载并安装


        ### 说明
        普通描述
        """)
        XCTAssertEqual(notes, "更新亮点\n• iOS: 新增 应用内检查更新\n• Android: 一键下载并安装\n\n说明\n普通描述")
        XCTAssertEqual(AppUpdateChecker.formatReleaseNotes(" \r\n "), "")

        let bilingualReleaseBody = """
        ## Downloads

        Windows x64: [DeskPeer 0.0.48 installer](https://github.com/Syngnat/deskpeer/releases/download/v0.0.48/deskpeer-setup-0.0.48-amd64.exe)
        iOS (unsigned IPA): [DeskPeer 0.0.48 unsigned IPA](https://github.com/Syngnat/deskpeer/releases/download/v0.0.48/deskpeer-ios-0.0.48-unsigned.ipa)

        ### 中文

        - 自动迁移历史默认信令地址。
        - 修复双端在线状态不同步。

        ### English

        - Automatically migrate legacy default signaling URLs.
        - Fix asymmetric online presence.
        """
        XCTAssertEqual(
            AppUpdateChecker.formatReleaseNotes(bilingualReleaseBody, locale: "zh-Hans"),
            "• 自动迁移历史默认信令地址。\n• 修复双端在线状态不同步。"
        )
        XCTAssertEqual(
            AppUpdateChecker.formatReleaseNotes(bilingualReleaseBody, locale: "en-US"),
            "• Automatically migrate legacy default signaling URLs.\n• Fix asymmetric online presence."
        )
        XCTAssertEqual(
            AppUpdateChecker.formatReleaseNotes(bilingualReleaseBody, locale: ""),
            "• Automatically migrate legacy default signaling URLs.\n• Fix asymmetric online presence."
        )
        XCTAssertEqual(AppUpdateChecker.formatReleaseNotes("### 中文\n\n- 仅中文", locale: "en"), "• 仅中文")
        XCTAssertEqual(AppUpdateChecker.formatReleaseNotes("### English\n\n- English only", locale: "zh-Hans"), "• English only")

        let sums = """
        deadbeef  deskpeer-windows-0.0.44.exe
        0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef *deskpeer-ios-0.0.44-unsigned.ipa
        """
        XCTAssertEqual(
            AppUpdateChecker.parseSha256Sums(sums, assetName: "deskpeer-ios-0.0.44-unsigned.ipa"),
            "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
        )
        XCTAssertNil(AppUpdateChecker.parseSha256Sums(sums, assetName: "missing.ipa"))

        let json = """
        [
          {
            "tag_name": "v0.0.45",
            "draft": true,
            "prerelease": false,
            "body": "draft release",
            "assets": [
              {"name": "deskpeer-ios-0.0.45-unsigned.ipa", "browser_download_url": "https://example.com/45.ipa", "size": 100}
            ]
          },
          {
            "tag_name": "v0.0.44",
            "draft": false,
            "prerelease": false,
            "body": "### 新增\\n- 支持更新弹窗",
            "html_url": "https://github.com/Syngnat/deskpeer/releases/tag/v0.0.44",
            "assets": [
              {"name": "deskpeer-android-0.0.44-universal.apk", "browser_download_url": "https://example.com/44.apk", "size": 200},
              {"name": "deskpeer-ios-0.0.44-unsigned.ipa", "browser_download_url": "https://example.com/44.ipa", "size": 300, "digest": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}
            ]
          }
        ]
        """.data(using: .utf8)!

        let available = try AppUpdateChecker.selectLatestIosRelease(from: json, currentVersion: "0.0.43")
        XCTAssertEqual(available?.version, "0.0.44")
        XCTAssertEqual(available?.ipaName, "deskpeer-ios-0.0.44-unsigned.ipa")
        XCTAssertEqual(available?.size, 300)
        XCTAssertEqual(available?.sha256, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
        XCTAssertEqual(available?.releaseNotes, "新增\n• 支持更新弹窗")

        let bilingualJson = """
        [
          {
            "tag_name": "v0.0.48",
            "draft": false,
            "prerelease": false,
            "body": "## Downloads\\n\\nWindows x64: [Setup](https://example.com/setup.exe)\\n\\n### 中文\\n\\n- 中文要点\\n\\n### English\\n\\n- English highlight",
            "assets": [
              {"name": "deskpeer-ios-0.0.48-unsigned.ipa", "browser_download_url": "https://example.com/48.ipa", "size": 300}
            ]
          }
        ]
        """.data(using: .utf8)!
        XCTAssertEqual(try AppUpdateChecker.selectLatestIosRelease(from: bilingualJson, currentVersion: "0.0.47", locale: "zh-CN")?.releaseNotes, "• 中文要点")
        XCTAssertEqual(try AppUpdateChecker.selectLatestIosRelease(from: bilingualJson, currentVersion: "0.0.47", locale: "en-US")?.releaseNotes, "• English highlight")

        let upToDate = try AppUpdateChecker.selectLatestIosRelease(from: json, currentVersion: "0.0.44")
        XCTAssertNil(upToDate)

        let meta = BackgroundIpaDownloader.PendingDownloadMeta(
            version: "0.0.44",
            ipaName: "deskpeer-ios-0.0.44-unsigned.ipa",
            sha256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
            size: 5
        )
        let encodedMeta = try BackgroundIpaDownloader.encodePendingMeta(meta)
        let decodedMeta = try BackgroundIpaDownloader.decodePendingMeta(encodedMeta)
        XCTAssertEqual(decodedMeta, meta)

        let tempFile = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-verify-\(UUID().uuidString).bin")
        defer { try? FileManager.default.removeItem(at: tempFile) }
        try Data("hello".utf8).write(to: tempFile)
        XCTAssertTrue(try BackgroundIpaDownloader.verifyFileSha256(at: tempFile, expected: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"))
        XCTAssertFalse(try BackgroundIpaDownloader.verifyFileSha256(at: tempFile, expected: "0000000000000000000000000000000000000000000000000000000000000000"))
    }

    func testSignalErrorFormatter() {
        XCTAssertEqual(
            SignalErrorFormatter.format(" target device is offline "),
            "目标设备当前未连接到信令服务器，请检查目标电脑的网络、代理设置或 DeskPeer 运行状态。"
        )
        XCTAssertEqual(SignalErrorFormatter.format(nil), "信令服务返回错误")
        XCTAssertEqual(SignalErrorFormatter.format("   "), "信令服务返回错误")
        XCTAssertEqual(SignalErrorFormatter.format(" custom error "), "custom error")
    }

    func testVideoCodecConfigParserAndSessionMediaPolicy() {
        // VP9 keyframe header (profile 0, BT.709, 1920x1080)
        let vp9Key = Data([0x83, 0x49, 0x83, 0x42, 0x20, 0x77, 0xF0, 0x43, 0x70, 0x00])
        let parsedVP9 = VideoCodecConfigParser.parseVP9Keyframe(vp9Key)
        XCTAssertNotNil(parsedVP9)
        XCTAssertEqual(parsedVP9?.width, 1920)
        XCTAssertEqual(parsedVP9?.height, 1080)
        XCTAssertEqual(parsedVP9?.configAtomName, "vpcC")
        XCTAssertEqual(parsedVP9?.configBox.count, 12)

        // Inter-frame (frame_type=1) must return nil
        let vp9Delta = Data([0x87, 0x49, 0x83, 0x42, 0x20, 0x77, 0xF0, 0x43, 0x70, 0x00])
        XCTAssertNil(VideoCodecConfigParser.parseVP9Keyframe(vp9Delta))

        // AV1 Sequence Header OBU (reduced still header, 2560x1440)
        let av1Seq = Data([0x0A, 0x07, 0x0A, 0x2E, 0xE7, 0xFD, 0x67, 0xC0, 0x00])
        let parsedAV1 = VideoCodecConfigParser.parseAV1SequenceHeader(av1Seq)
        XCTAssertNotNil(parsedAV1)
        XCTAssertEqual(parsedAV1?.width, 2560)
        XCTAssertEqual(parsedAV1?.height, 1440)
        XCTAssertEqual(parsedAV1?.configAtomName, "av1C")
        XCTAssertEqual(parsedAV1?.configBox.first, 0x81)

        // Non-zero startIndex Data slices must parse without crashing
        let prefixedAV1 = Data([0xFF, 0xEE, 0xDD]) + av1Seq
        let slicedAV1 = prefixedAV1.dropFirst(3)
        let parsedSlicedAV1 = VideoCodecConfigParser.parseAV1SequenceHeader(slicedAV1)
        XCTAssertEqual(parsedSlicedAV1, parsedAV1)

        let prefixedVP9 = Data([0xFF, 0xEE, 0xDD]) + vp9Key
        let parsedSlicedVP9 = VideoCodecConfigParser.parseVP9Keyframe(prefixedVP9.dropFirst(3))
        XCTAssertEqual(parsedSlicedVP9, parsedVP9)

        // VP9 4K (3840x2160) with colorSpace=1 (BT.601) -> level 51 and CICP (6, 6, 6)
        let vp9FourK = Data([0x82, 0x49, 0x83, 0x42, 0x20, 0xEF, 0xF0, 0x86, 0xF0, 0x00])
        let parsedFourK = VideoCodecConfigParser.parseVP9Keyframe(vp9FourK)
        XCTAssertEqual(parsedFourK?.width, 3840)
        XCTAssertEqual(parsedFourK?.height, 2160)
        XCTAssertEqual(parsedFourK?.configBox[5], 51)
        XCTAssertEqual(parsedFourK?.configBox[7], 6)
        XCTAssertEqual(parsedFourK?.configBox[8], 6)
        XCTAssertEqual(parsedFourK?.configBox[9], 6)

        // AV1 Profile 2 10-bit (high_bitdepth=1, twelve_bit=0, seq_profile=2):
        // subsampling defaults to 4:2:2 (1, 0) without reading extra subsampling bits.
        var bits = [Int]()
        func appendBits(_ val: Int, _ count: Int) {
            for shift in stride(from: count - 1, through: 0, by: -1) {
                bits.append((val >> shift) & 1)
            }
        }
        appendBits(2, 3)      // seq_profile = 2
        appendBits(1, 1)      // still_picture = 1
        appendBits(1, 1)      // reduced_still_picture_header = 1
        appendBits(0, 5)      // seq_level_idx[0] = 0
        appendBits(7, 4)      // frame_width_bits_minus_1 = 7 (8 bits)
        appendBits(7, 4)      // frame_height_bits_minus_1 = 7 (8 bits)
        appendBits(127, 8)    // width = 128
        appendBits(127, 8)    // height = 128
        appendBits(0, 3)      // superblock, filter_intra, intra_edge_filter
        appendBits(0, 3)      // superres, cdef, restoration
        appendBits(1, 1)      // high_bitdepth = 1
        appendBits(0, 1)      // twelve_bit = 0 (10-bit!)
        appendBits(0, 1)      // mono_chrome = 0
        appendBits(0, 1)      // color_description_present_flag = 0
        appendBits(0, 1)      // color_range = 0
        // Pack bits into bytes (pad trailing zeros to byte boundary + trailing bit style)
        while bits.count % 8 != 0 { bits.append(0) }
        var seqPayload = Data()
        for idx in stride(from: 0, to: bits.count, by: 8) {
            var b: UInt8 = 0
            for j in 0..<8 { b = (b << 1) | UInt8(bits[idx + j]) }
            seqPayload.append(b)
        }
        let prof2OBU = Data([0x0A, UInt8(seqPayload.count)]) + seqPayload
        let parsedProf2 = VideoCodecConfigParser.parseAV1SequenceHeader(prof2OBU)
        XCTAssertNotNil(parsedProf2)
        XCTAssertEqual(parsedProf2?.width, 128)
        XCTAssertEqual(parsedProf2?.height, 128)
        // byte2 bits: tier=0, high=1, twelve=0, mono=0, subX=1, subY=0, csp=0 -> 0x48
        XCTAssertEqual(parsedProf2?.configBox[2], 0x48)

        // Resolution presets & policy guard
        let p720 = ResolutionPreset.p720.targetDimensions(monitorWidth: 2560, monitorHeight: 1440)
        XCTAssertEqual(p720.width, 1280)
        XCTAssertEqual(p720.height, 720)
        let p1080 = ResolutionPreset.p1080.targetDimensions(monitorWidth: 3840, monitorHeight: 2160)
        XCTAssertEqual(p1080.width, 1920)
        XCTAssertEqual(p1080.height, 1080)
        let native = ResolutionPreset.native.targetDimensions(monitorWidth: 2560, monitorHeight: 1440)
        XCTAssertEqual(native.width, 2560)
        XCTAssertEqual(native.height, 1440)

        XCTAssertTrue(SessionMediaPolicy.shouldApplyPolicyFps(videoFrameSeen: false, currentFps: nil))
        XCTAssertFalse(SessionMediaPolicy.shouldApplyPolicyFps(videoFrameSeen: true, currentFps: 19))
        XCTAssertFalse(SessionMediaPolicy.shouldApplyPolicyFps(videoFrameSeen: true, currentFps: 0))
        XCTAssertFalse(SessionMediaPolicy.shouldApplyPolicyDimensions(videoFrameSeen: true, currentWidth: 2560, currentHeight: 1440))
    }

    func testHealthPingHelpers() {
        XCTAssertEqual(ApiClient.parseCloudflareRayPop("a64218703bd29afc-AMS"), "AMS")
        XCTAssertEqual(ApiClient.parseCloudflareRayPop(" a640c9507c4c66a2-hkg "), "HKG")
        XCTAssertNil(ApiClient.parseCloudflareRayPop(nil))
        XCTAssertNil(ApiClient.parseCloudflareRayPop("abc-123"))
        XCTAssertNil(ApiClient.parseCloudflareRayPop("abc-ABCD"))

        let cold = HealthPingResult(rttMs: 920, edgePop: "AMS")
        let warm = [
            HealthPingResult(rttMs: 310, edgePop: "AMS"),
            HealthPingResult(rttMs: 245, edgePop: "HKG"),
        ]
        let selected = ApiClient.selectWarmPingResult(first: cold, warmSamples: warm)
        XCTAssertEqual(selected, HealthPingResult(rttMs: 245, edgePop: "HKG"))
        XCTAssertEqual(ApiClient.selectWarmPingResult(first: cold, warmSamples: []), cold)

        XCTAssertEqual(ApiClient.formatRttBadge(rttMs: 245, edgePop: nil), "245 ms")
        XCTAssertEqual(ApiClient.formatRttBadge(rttMs: 245, edgePop: "HKG"), "245 ms · HKG")
    }
}
