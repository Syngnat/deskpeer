import CryptoKit
import Darwin
import Foundation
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

    func testCodecNegotiationAndCandidateFiltering() throws {
        let all = VideoCodecNegotiation.negotiationOrder(local: [.vp8, .vp9, .av1], remote: [.vp8, .vp9, .av1])
        XCTAssertEqual(all, [.av1, .vp9, .vp8])
        XCTAssertEqual(VideoCodecNegotiation.automaticCodec(negotiated: all), .av1)
        XCTAssertEqual(VideoCodecNegotiation.nextFallback(active: .av1, negotiated: all), .vp9)
        XCTAssertEqual(VideoCodecNegotiation.nextFallback(active: .av1, negotiated: [.av1, .vp8]), .vp8)
        XCTAssertEqual(VideoCodecNegotiation.nextFallback(active: .vp9, negotiated: all), .vp8)
        XCTAssertNil(VideoCodecNegotiation.nextFallback(active: .vp8, negotiated: all))
        XCTAssertEqual(VideoCodecNegotiation.firstFrameWatchdogSeconds(for: .av1), 17.0)
        XCTAssertEqual(VideoCodecNegotiation.firstFrameWatchdogSeconds(for: .vp9), 12.0)
        XCTAssertEqual(VideoCodecNegotiation.firstFrameWatchdogSeconds(for: .vp8), 12.0)
        XCTAssertEqual(VideoCodecNegotiation.supportedFpsOptions, [30, 60, 90, 120])
        XCTAssertEqual(VideoCodecNegotiation.normalizeFps(30), 30)
        XCTAssertEqual(VideoCodecNegotiation.normalizeFps(60), 60)
        XCTAssertEqual(VideoCodecNegotiation.normalizeFps(90), 90)
        XCTAssertEqual(VideoCodecNegotiation.normalizeFps(120), 120)
        XCTAssertEqual(VideoCodecNegotiation.normalizeFps(144), 60)
        XCTAssertEqual(VideoCodecNegotiation.normalizeFps(0), 60)
        XCTAssertEqual(SessionMediaPolicy.normalizeBitrateCapMbps(0), 0)
        XCTAssertEqual(SessionMediaPolicy.normalizeBitrateCapMbps(-1), 0)
        XCTAssertEqual(SessionMediaPolicy.normalizeBitrateCapMbps(2), 4)
        XCTAssertEqual(SessionMediaPolicy.normalizeBitrateCapMbps(4), 4)
        XCTAssertEqual(SessionMediaPolicy.normalizeBitrateCapMbps(24), 24)
        XCTAssertEqual(SessionMediaPolicy.normalizeBitrateCapMbps(100), 100)
        XCTAssertEqual(SessionMediaPolicy.normalizeBitrateCapMbps(500), 100)
        XCTAssertTrue(VideoCodecNegotiation.shouldIgnoreStalePendingCodecStatus(
            reported: .vp9, pending: .av1, previous: .vp9, statusCodecs: [.av1, .vp9, .vp8], elapsedSeconds: 0.3
        ))
        XCTAssertTrue(VideoCodecNegotiation.shouldIgnoreStalePendingCodecStatus(
            reported: .vp9, pending: .av1, previous: .vp9, statusCodecs: [], elapsedSeconds: 0.3
        ))
        XCTAssertFalse(VideoCodecNegotiation.shouldIgnoreStalePendingCodecStatus(
            reported: .vp9, pending: .av1, previous: .vp9, statusCodecs: [.vp9, .vp8], elapsedSeconds: 0.3
        ))
        XCTAssertFalse(VideoCodecNegotiation.shouldIgnoreStalePendingCodecStatus(
            reported: .vp9, pending: .av1, previous: .vp9, statusCodecs: [.av1, .vp9], elapsedSeconds: 1.6
        ))
        XCTAssertFalse(VideoCodecNegotiation.shouldIgnoreStalePendingCodecStatus(
            reported: .vp8, pending: .av1, previous: .vp9, statusCodecs: [.av1, .vp9, .vp8], elapsedSeconds: 0.3
        ))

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
        let macStrip = InputMappings.quickStrip(forPlatform: "darwin")
        XCTAssertTrue(macStrip.contains(where: { $0.modifiers.isEmpty && $0.key == "enter" }))
        XCTAssertTrue(macStrip.contains(where: { $0.modifiers == ["win"] && $0.key == "c" }))
        XCTAssertTrue(macStrip.contains(where: { $0.modifiers == ["win"] && $0.key == "tab" }))
        XCTAssertFalse(macStrip.contains(where: { $0.modifiers.contains("ctrl") || $0.key == "delete" }))
        XCTAssertTrue(InputMappings.quickStrip(forPlatform: "windows").contains(where: { $0.modifiers == ["ctrl", "alt"] && $0.key == "delete" }))
        XCTAssertEqual(InputMappings.quickStrip(forPlatform: "unknown").map(\.label), InputMappings.quickStrip(forPlatform: "windows").map(\.label))
        XCTAssertEqual(InputMappings.systemActionFallbackShortcut(forPlatform: "windows", action: InputMappings.systemActionShowAllWindows)?.modifiers, ["win"])
        XCTAssertEqual(InputMappings.systemActionFallbackShortcut(forPlatform: "windows", action: InputMappings.systemActionShowAllWindows)?.key, "tab")
        XCTAssertEqual(InputMappings.systemActionFallbackShortcut(forPlatform: "windows", action: InputMappings.systemActionShowDesktop)?.key, "d")
        XCTAssertEqual(InputMappings.systemActionFallbackShortcut(forPlatform: "darwin", action: InputMappings.systemActionShowAllWindows)?.modifiers, ["ctrl"])
        XCTAssertEqual(InputMappings.systemActionFallbackShortcut(forPlatform: "darwin", action: InputMappings.systemActionShowAllWindows)?.key, "up")
        XCTAssertEqual(InputMappings.systemActionFallbackShortcut(forPlatform: "macos", action: InputMappings.systemActionShowDesktop)?.key, "f11")
        XCTAssertEqual(InputMappings.systemActionFallbackShortcut(forPlatform: "linux", action: InputMappings.systemActionShowAllWindows)?.key, "win")
        XCTAssertEqual(InputMappings.systemActionFallbackShortcut(forPlatform: "linux", action: InputMappings.systemActionShowDesktop)?.modifiers, ["win"])
        XCTAssertEqual(InputMappings.systemActionFallbackShortcut(forPlatform: "linux", action: InputMappings.systemActionShowDesktop)?.key, "d")
        XCTAssertEqual(InputMappings.systemActionFallbackShortcut(forPlatform: "darwin", action: InputMappings.systemActionRevealPasswordPrompt)?.key, "enter")
        XCTAssertEqual(InputMappings.systemActionFallbackShortcut(forPlatform: "windows", action: InputMappings.systemActionRevealPasswordPrompt)?.key, "enter")
        XCTAssertNil(InputMappings.systemActionFallbackShortcut(forPlatform: "windows", action: "unknown"))
        XCTAssertEqual(
            InputMappings.resolveSystemActionDispatch(
                supportedActions: [InputMappings.systemActionShowAllWindows, InputMappings.systemActionShowDesktop],
                controlReady: true,
                action: InputMappings.systemActionShowDesktop
            ),
            .controlChannel
        )
        XCTAssertEqual(
            InputMappings.resolveSystemActionDispatch(
                supportedActions: [],
                controlReady: true,
                action: InputMappings.systemActionShowDesktop
            ),
            .keyboardFallback
        )
        XCTAssertTrue(InputMappings.shouldAllowSystemAction(lastTriggeredAt: nil, now: 10.0))
        XCTAssertFalse(InputMappings.shouldAllowSystemAction(lastTriggeredAt: 10.0, now: 10.2))
        XCTAssertTrue(InputMappings.shouldAllowSystemAction(lastTriggeredAt: 10.0, now: 10.35))
        XCTAssertEqual(ScrollHoldPolicy.tapDelta, 120)
        XCTAssertEqual(ScrollHoldPolicy.repeatDelta(direction: 0, tickIndex: 0), 0)
        XCTAssertEqual(ScrollHoldPolicy.repeatDelta(direction: 1, tickIndex: 0), 120)
        XCTAssertEqual(ScrollHoldPolicy.repeatDelta(direction: -1, tickIndex: 5), -120)
        XCTAssertEqual(ScrollHoldPolicy.repeatDelta(direction: 1, tickIndex: 6), 180)
        XCTAssertEqual(ScrollHoldPolicy.repeatDelta(direction: -1, tickIndex: 15), -180)
        XCTAssertEqual(ScrollHoldPolicy.repeatDelta(direction: 1, tickIndex: 16), 240)
        XCTAssertEqual(ScrollHoldPolicy.repeatDelta(direction: -1, tickIndex: 30), -240)
        let encodedSystemAction = try Wire.encoder.encode(ControlMessage(type: "system.action", action: InputMappings.systemActionShowAllWindows))
        let decodedSystemAction = try Wire.decoder.decode(ControlMessage.self, from: encodedSystemAction)
        XCTAssertEqual(decodedSystemAction.type, "system.action")
        XCTAssertEqual(decodedSystemAction.action, InputMappings.systemActionShowAllWindows)
        let permsWithActions = try Wire.decoder.decode(
            ControlMessage.self,
            from: Data("""
            {"type":"permissions","permissions":{"screen":true,"mouse":true,"keyboard":true},"system_actions":["show_all_windows","show_desktop"]}
            """.utf8)
        )
        XCTAssertEqual(permsWithActions.systemActions, ["show_all_windows", "show_desktop"])
        let legacyPerms = try Wire.decoder.decode(
            ControlMessage.self,
            from: Data("""
            {"type":"permissions","permissions":{"screen":true,"mouse":true,"keyboard":true}}
            """.utf8)
        )
        XCTAssertNil(legacyPerms.systemActions)
        let encodedLockState = try Wire.encoder.encode(ControlMessage(type: Wire.controlScreenLockState, locked: true))
        let decodedLockState = try Wire.decoder.decode(ControlMessage.self, from: encodedLockState)
        XCTAssertEqual(decodedLockState.type, Wire.controlScreenLockState)
        XCTAssertEqual(decodedLockState.locked, true)
        let decodedUnlockState = try Wire.decoder.decode(
            ControlMessage.self,
            from: Data("""
            {"type":"screen.lock_state","locked":false}
            """.utf8)
        )
        XCTAssertEqual(decodedUnlockState.locked, false)
        let encodedClipApplied = try Wire.encoder.encode(
            ControlMessage(type: Wire.controlClipboardApplied, enabled: true, clipboardHash: "0123456789abcdef")
        )
        let decodedClipApplied = try Wire.decoder.decode(ControlMessage.self, from: encodedClipApplied)
        XCTAssertEqual(decodedClipApplied.type, Wire.controlClipboardApplied)
        XCTAssertEqual(decodedClipApplied.enabled, true)
        XCTAssertEqual(decodedClipApplied.clipboardHash, "0123456789abcdef")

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

        XCTAssertTrue(
            FloatingDockMath.shouldShowEdgeMouseHoldBar(
                isLandscape: true, canControlMouse: true, keyboardOpen: false,
                showEdgeMouseButtons: true, portraitSplitDeckVisible: false,
                stageWidth: 852, stageHeight: 393
            )
        )
        XCTAssertFalse(
            FloatingDockMath.shouldShowEdgeMouseHoldBar(
                isLandscape: false, canControlMouse: true, keyboardOpen: false,
                showEdgeMouseButtons: true, portraitSplitDeckVisible: false,
                stageWidth: 393, stageHeight: 852
            )
        )
        XCTAssertFalse(
            FloatingDockMath.shouldShowEdgeMouseHoldBar(
                isLandscape: true, canControlMouse: true, keyboardOpen: true,
                showEdgeMouseButtons: true, portraitSplitDeckVisible: false,
                stageWidth: 852, stageHeight: 393
            )
        )
        XCTAssertFalse(
            FloatingDockMath.shouldShowEdgeMouseHoldBar(
                isLandscape: true, canControlMouse: true, keyboardOpen: false,
                showEdgeMouseButtons: true, portraitSplitDeckVisible: false,
                stageWidth: 852, stageHeight: 393, isVirtualMouse: true
            )
        )
        XCTAssertTrue(FloatingDockMath.edgeMouseHoldOnLeftEdge(dockOnRight: true))
        XCTAssertFalse(FloatingDockMath.edgeMouseHoldOnLeftEdge(dockOnRight: false))

        XCTAssertEqual(DecoderMode.fromPref(nil), .hardware)
        XCTAssertEqual(DecoderMode.fromPref("unknown"), .hardware)
        XCTAssertEqual(DecoderMode.fromPref("auto"), .hardware)
        XCTAssertEqual(DecoderMode.fromPref("HARDWARE"), .hardware)
        XCTAssertEqual(DecoderMode.fromPref(" software "), .software)
        XCTAssertEqual(DecoderMode.uiChoices, [.hardware, .software])
        let store = InMemorySecureStore()
        XCTAssertEqual(store.themePreset(defaultPreset: "12t"), "12t")
        XCTAssertEqual(store.trackpadSensitivity(), 1.0, accuracy: 0.001)
        XCTAssertTrue(store.hapticFeedback())
        XCTAssertEqual(store.decoderMode(defaultMode: .hardware), .hardware)
        store.setDecoderMode(.hardware)
        XCTAssertEqual(store.decoderMode(defaultMode: .hardware), .hardware)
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

        let acceptPayload = SessionAcceptPayload(
            accepted: true,
            videoCodecs: ["av1"],
            natType: NatProbeResult.typeSymmetricSequential,
            natPortStep: 2
        )
        let acceptData = try Wire.encoder.encode(acceptPayload)
        let decodedAccept = try Wire.decoder.decode(SessionAcceptPayload.self, from: acceptData)
        XCTAssertEqual(decodedAccept.natType, NatProbeResult.typeSymmetricSequential)
        XCTAssertEqual(decodedAccept.natPortStep, 2)

        let omittedAccept = try Wire.decoder.decode(SessionAcceptPayload.self, from: Data(#"{"accepted":true}"#.utf8))
        XCTAssertNil(omittedAccept.natType)
        XCTAssertNil(omittedAccept.natPortStep)
    }

    func testSessionOrientationDefaultsToPortraitAndToggles() {
        XCTAssertEqual(SessionOrientation.default, .auto)
        XCTAssertTrue(SessionOrientation.default.isAuto)
        XCTAssertFalse(SessionOrientation.default.isLandscape)
        XCTAssertFalse(SessionOrientation.auto.isEffectivelyLandscape(viewportIsLandscape: false))
        XCTAssertTrue(SessionOrientation.auto.isEffectivelyLandscape(viewportIsLandscape: true))
        XCTAssertEqual(SessionOrientation.auto.toggled(currentlyLandscape: false), .landscape)
        XCTAssertEqual(SessionOrientation.auto.toggled(currentlyLandscape: true), .portrait)
        let landscape = SessionOrientation.portrait.toggled()
        XCTAssertEqual(landscape, .landscape)
        XCTAssertTrue(landscape.isLandscape)
        XCTAssertEqual(landscape.toggled(), .portrait)
        XCTAssertEqual(SessionOrientation.portrait.withAutoRotate(true, currentlyLandscape: false), .auto)
        XCTAssertEqual(SessionOrientation.auto.withAutoRotate(false, currentlyLandscape: true), .landscape)
        XCTAssertEqual(SessionOrientation.auto.withAutoRotate(false, currentlyLandscape: false), .portrait)
        XCTAssertEqual(SessionOrientation.auto.withRotationLock(true), .locked)
        XCTAssertTrue(SessionOrientation.locked.isLocked)
        XCTAssertFalse(SessionOrientation.locked.isAuto)
        XCTAssertTrue(SessionOrientation.locked.isEffectivelyLandscape(viewportIsLandscape: true))
        XCTAssertFalse(SessionOrientation.locked.isEffectivelyLandscape(viewportIsLandscape: false))
        XCTAssertEqual(SessionOrientation.locked.withRotationLock(false), .auto)
    }

    func testSessionBackgroundPolicyTransitionsAndAutoReconnect() {
        var preConnect = SessionBackgroundPolicy()
        preConnect.onEnterBackground()
        XCTAssertEqual(preConnect.onTransportEvent(.failed), .handleNormally)
        XCTAssertEqual(preConnect.onEnterForeground(isPeerConnected: false), .none)

        var dropped = SessionBackgroundPolicy()
        dropped.markConnected()
        dropped.onEnterBackground()
        XCTAssertEqual(dropped.onTransportEvent(.disconnected), .deferUntilForeground)
        XCTAssertEqual(dropped.onTransportEvent(.failed), .deferUntilForeground)
        XCTAssertEqual(dropped.onEnterForeground(isPeerConnected: true), .reconnectSession)

        var intact = SessionBackgroundPolicy()
        intact.markConnected()
        intact.onEnterBackground()
        XCTAssertEqual(intact.onEnterForeground(isPeerConnected: true), .resumeInPlace)
        XCTAssertEqual(intact.onEnterForeground(isPeerConnected: false), .reconnectSession)

        XCTAssertTrue(SessionBackgroundPolicy.shouldAutoReconnect(isGuest: false, hasPin: false))
        XCTAssertTrue(SessionBackgroundPolicy.shouldAutoReconnect(isGuest: true, hasPin: true))
        XCTAssertFalse(SessionBackgroundPolicy.shouldAutoReconnect(isGuest: true, hasPin: false))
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

        let zeroDelta = VirtualMouseMath.padTrackpadNormalizedDelta(dx: 10, dy: 10, padWidth: 0, padHeight: 82, sensitivity: 1.0)
        XCTAssertEqual(zeroDelta.dx, 0, accuracy: 0.0001)
        XCTAssertEqual(zeroDelta.dy, 0, accuracy: 0.0001)
        let d1 = VirtualMouseMath.padTrackpadNormalizedDelta(dx: 200, dy: 82, padWidth: 200, padHeight: 82, sensitivity: 1.0)
        XCTAssertEqual(d1.dx, 1.0 / 1.15, accuracy: 0.001)
        XCTAssertEqual(d1.dy, 1.0 / 1.35, accuracy: 0.001)
        let d2 = VirtualMouseMath.padTrackpadNormalizedDelta(dx: 100, dy: -41, padWidth: 200, padHeight: 82, sensitivity: 2.0)
        XCTAssertEqual(d2.dx, d1.dx, accuracy: 0.001)
        XCTAssertEqual(d2.dy, -d1.dy, accuracy: 0.001)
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

        let verboseNotes = """
        ### 中文

        - 优化远程画面流畅度与清晰度：
          - **被控端零拷贝**：`rawFramePacer` 队列收紧为 `cap = 3` 并减少锁争用。
        - 新增多标签远控功能。

        #### 技术细节
        - 重构 `internal/wol/l2_linux.go` 与 `AF_PACKET`。

        ### English

        - Improved remote desktop smoothness:
          - Tightened `rawFramePacer` queue to `cap = 3`.
        - Added multi-tab remote control.

        #### Technical Details
        - Refactored `internal/wol/l2_linux.go`.
        """
        XCTAssertEqual(
            AppUpdateChecker.formatReleaseNotes(verboseNotes, locale: "zh-Hans"),
            "• 优化远程画面流畅度与清晰度\n• 新增多标签远控功能。"
        )
        XCTAssertEqual(
            AppUpdateChecker.formatReleaseNotes(verboseNotes, locale: "en-US"),
            "• Improved remote desktop smoothness\n• Added multi-tab remote control."
        )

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
            size: 5,
            ipaUrl: "https://example.com/44.ipa"
        )
        let encodedMeta = try BackgroundIpaDownloader.encodePendingMeta(meta)
        let decodedMeta = try BackgroundIpaDownloader.decodePendingMeta(encodedMeta)
        XCTAssertEqual(decodedMeta, meta)

        let rel44 = AppReleaseInfo(
            version: "0.0.44",
            tag: "v0.0.44",
            ipaName: "deskpeer-ios-0.0.44-unsigned.ipa",
            ipaUrl: URL(string: "https://example.com/44.ipa")!,
            size: 5,
            sha256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
        )
        XCTAssertTrue(meta.matches(rel44))

        let bgDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-bg-test-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: bgDir) }
        let downloader = BackgroundIpaDownloader(sessionIdentifier: "top.syngnat.deskpeer.test.\(UUID().uuidString)", updatesDirectoryURL: bgDir)
        try downloader.saveResumeDataForTesting(Data("resume".utf8), release: rel44)
        XCTAssertTrue(downloader.hasResumeData(for: rel44))
        downloader.cancelDownload()
        XCTAssertFalse(downloader.hasResumeData(for: rel44))

        let tempFile = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-verify-\(UUID().uuidString).bin")
        defer { try? FileManager.default.removeItem(at: tempFile) }
        try Data("hello".utf8).write(to: tempFile)
        XCTAssertTrue(try BackgroundIpaDownloader.verifyFileSha256(at: tempFile, expected: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"))
        XCTAssertFalse(try BackgroundIpaDownloader.verifyFileSha256(at: tempFile, expected: "0000000000000000000000000000000000000000000000000000000000000000"))
    }

    func testResumableUpdateAndBackgroundDownloaderHardening() async throws {
        // Parse Content-Range bounds & strong ETag & safe path validation
        let validRange = AppUpdateChecker.parseContentRange("bytes 900-999/1000")
        XCTAssertEqual(validRange?.start, 900)
        XCTAssertEqual(validRange?.end, 999)
        XCTAssertEqual(validRange?.total, 1000)
        XCTAssertNil(AppUpdateChecker.parseContentRange("bytes 0-10/10"))
        XCTAssertNil(AppUpdateChecker.parseContentRange("bytes 0-0/0"))
        XCTAssertNil(AppUpdateChecker.parseContentRange("bytes 10-5/20"))
        XCTAssertNil(AppUpdateChecker.parseContentRange("bytes 0-\(Int64.max)/*"))

        XCTAssertFalse(AppUpdateChecker.isStrongETag("W/\"weak\""))
        XCTAssertFalse(AppUpdateChecker.isStrongETag("w/\"weak\""))
        XCTAssertFalse(AppUpdateChecker.isStrongETag(""))
        XCTAssertTrue(AppUpdateChecker.isStrongETag("\"strong\""))

        let workDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-xctest-upd-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: workDir) }
        try FileManager.default.createDirectory(at: workDir, withIntermediateDirectories: true)

        for unsafeName in ["", " ", ".", "..", "../evil.ipa", "sub/evil.ipa", "sub\\evil.ipa", "a..b.ipa", "bad\0.ipa"] {
            XCTAssertFalse(AppUpdateChecker.isSafeUpdateFileName(unsafeName))
            XCTAssertNil(AppUpdateChecker.resolveSafeUpdateFileURL(in: workDir, fileName: unsafeName))
        }
        XCTAssertNotNil(AppUpdateChecker.resolveSafeUpdateFileURL(in: workDir, fileName: "deskpeer-ios-0.0.53-unsigned.ipa"))

        let defaultDir = try AppUpdateChecker.defaultUpdatesDirectory()
        XCTAssertTrue(defaultDir.path.contains("Application Support"))
        XCTAssertEqual(defaultDir.lastPathComponent, "deskpeer-updates")
        let excluded = (try? defaultDir.resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup) ?? false
        XCTAssertTrue(excluded)

        let sampleBytes = Data((0..<4096).map { UInt8(($0 * 17 + 5) & 0xff) })
        let sampleSha = SHA256.hash(data: sampleBytes).map { String(format: "%02x", $0) }.joined()
        XCTAssertEqual(
            AppUpdateChecker.parseSha256Sums("\(sampleSha)  deskpeer-ios-0.0.53-unsigned.ipa\n", assetName: "deskpeer-ios-0.0.53-unsigned.ipa"),
            sampleSha
        )

        let nilMeta = BackgroundIpaDownloader.PendingDownloadMeta(version: "0.0.53", ipaName: "a.ipa", sha256: nil, size: 10, ipaUrl: "https://example.com/a.ipa")
        let nilRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "a.ipa", ipaUrl: URL(string: "https://example.com/a.ipa")!, size: 10, sha256: nil)
        XCTAssertFalse(nilMeta.matches(nilRel))

        final class TestStubURLProtocol: URLProtocol, @unchecked Sendable {
            nonisolated(unsafe) static var handler: (@Sendable (URLRequest, TestStubURLProtocol, URLProtocolClient) -> Void)?
            override class func canInit(with request: URLRequest) -> Bool { true }
            override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
            override func startLoading() {
                guard let client, let h = Self.handler else { return }
                h(request, self, client)
            }
            override func stopLoading() {}
        }

        final class CounterBox: @unchecked Sendable {
            let lock = NSLock()
            var count = 0
            var ifRanges: [String] = []
            var encodings: [String] = []
        }

        let cfg = URLSessionConfiguration.ephemeral
        cfg.protocolClasses = [TestStubURLProtocol.self]
        let session = URLSession(configuration: cfg)
        defer { session.invalidateAndCancel() }
        let checker = AppUpdateChecker(repo: "Syngnat/deskpeer", urlSession: session)

        // 1. checkForUpdate fails closed when digest and SHA256SUMS are absent
        TestStubURLProtocol.handler = { req, proto, client in
            let body = Data("""
            [{"tag_name":"v0.0.99","draft":false,"prerelease":false,"assets":[{"name":"deskpeer-ios-0.0.99-unsigned.ipa","browser_download_url":"https://example.com/99.ipa","size":100}]}]
            """.utf8)
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: body)
            client.urlProtocolDidFinishLoading(proto)
        }
        do {
            _ = try await checker.checkForUpdate(currentVersion: "0.0.50")
            XCTFail("Expected checksumMismatch when no checksum source exists")
        } catch AppUpdateError.checksumMismatch {
        }

        // 2. checkForUpdate does NOT swallow SHA256SUMS HTTP 500
        TestStubURLProtocol.handler = { req, proto, client in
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
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: body)
            client.urlProtocolDidFinishLoading(proto)
        }
        do {
            _ = try await checker.checkForUpdate(currentVersion: "0.0.50")
            XCTFail("Expected network error when SHA256SUMS returns 500")
        } catch AppUpdateError.network {
        }

        // 3. checkForUpdate resolves SHA256SUMS cleanly
        TestStubURLProtocol.handler = { req, proto, client in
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
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: body)
            client.urlProtocolDidFinishLoading(proto)
        }
        let resolved = try await checker.checkForUpdate(currentVersion: "0.0.50")
        XCTAssertEqual(resolved?.sha256, sampleSha)

        // 4. downloadIpa fails closed on nil sha256 and unsafe ipaName
        do {
            _ = try await checker.downloadIpa(nilRel, updatesDirectory: workDir, maxAutoRetries: 0) { _ in }
            XCTFail("Expected checksumMismatch on nil sha256")
        } catch AppUpdateError.checksumMismatch {
        }

        let badNameRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "../evil.ipa", ipaUrl: URL(string: "https://example.com/evil.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        do {
            _ = try await checker.downloadIpa(badNameRel, updatesDirectory: workDir, maxAutoRetries: 0) { _ in }
            XCTFail("Expected downloadFailed on unsafe ipaName")
        } catch AppUpdateError.downloadFailed {
        }

        // 5. Weak ETag + empty ETag fallback to Last-Modified, Accept-Encoding: identity, bounded sub-range 206
        let lastMod = "Wed, 02 Dec 2026 10:00:00 GMT"
        let chunkRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "chunk.ipa", ipaUrl: URL(string: "https://example.com/chunk.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        try sampleBytes.prefix(1024).write(to: workDir.appendingPathComponent("chunk.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(
            url: chunkRel.ipaUrl.absoluteString,
            sha256: sampleSha,
            totalSize: Int64(sampleBytes.count),
            etag: "W/\"weak\"",
            lastModified: lastMod
        )).write(to: workDir.appendingPathComponent("chunk.ipa.part.meta"))
        let box = CounterBox()
        TestStubURLProtocol.handler = { req, proto, client in
            box.lock.withLock {
                box.count += 1
                box.ifRanges.append(req.value(forHTTPHeaderField: "If-Range") ?? "")
                box.encodings.append(req.value(forHTTPHeaderField: "Accept-Encoding") ?? "")
            }
            let rng = req.value(forHTTPHeaderField: "Range") ?? "bytes=0-"
            let start = Int(rng.replacingOccurrences(of: "bytes=", with: "").replacingOccurrences(of: "-", with: "")) ?? 0
            let end = min(start + 1023, sampleBytes.count - 1)
            let slice = sampleBytes[start...end]
            let resp = HTTPURLResponse(
                url: req.url!,
                statusCode: 206,
                httpVersion: "HTTP/1.1",
                headerFields: [
                    "ETag": "W/\"weak\"",
                    "Last-Modified": lastMod,
                    "Content-Range": "bytes \(start)-\(end)/\(sampleBytes.count)",
                    "Content-Length": "\(slice.count)"
                ]
            )!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: Data(slice))
            client.urlProtocolDidFinishLoading(proto)
        }
        let chunked = try await checker.downloadIpa(chunkRel, updatesDirectory: workDir, maxAutoRetries: 0, retryBackoffMs: []) { _ in }
        XCTAssertEqual(try Data(contentsOf: chunked), sampleBytes)
        XCTAssertEqual(box.count, 3)
        XCTAssertEqual(box.ifRanges.first, lastMod)
        XCTAssertTrue(box.encodings.allSatisfy { $0 == "identity" })

        // 6. Corrupt 100%-sized .part auto-recovers once
        let corruptRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "corrupt.ipa", ipaUrl: URL(string: "https://example.com/corrupt.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        try Data(repeating: 0xCD, count: sampleBytes.count).write(to: workDir.appendingPathComponent("corrupt.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(url: corruptRel.ipaUrl.absoluteString, sha256: sampleSha, totalSize: Int64(sampleBytes.count))).write(to: workDir.appendingPathComponent("corrupt.ipa.part.meta"))
        TestStubURLProtocol.handler = { req, proto, client in
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let recovered = try await checker.downloadIpa(corruptRel, updatesDirectory: workDir, maxAutoRetries: 0) { _ in }
        XCTAssertEqual(try Data(contentsOf: recovered), sampleBytes)

        // 7. 206 strong ETag mismatch & 416 expectedSize mismatch recover cleanly
        let etagRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "etag.ipa", ipaUrl: URL(string: "https://example.com/etag.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        try sampleBytes.prefix(1024).write(to: workDir.appendingPathComponent("etag.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(url: etagRel.ipaUrl.absoluteString, sha256: sampleSha, totalSize: Int64(sampleBytes.count), etag: "\"old\"")).write(to: workDir.appendingPathComponent("etag.ipa.part.meta"))
        let etagCounter = CounterBox()
        TestStubURLProtocol.handler = { req, proto, client in
            let n = etagCounter.lock.withLock { etagCounter.count += 1; return etagCounter.count }
            if n == 1 {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 206, httpVersion: "HTTP/1.1", headerFields: ["ETag": "\"new\"", "Content-Range": "bytes 1024-\(sampleBytes.count - 1)/\(sampleBytes.count)"])!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: Data(sampleBytes.dropFirst(1024)))
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["ETag": "\"new\"", "Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let etagFile = try await checker.downloadIpa(etagRel, updatesDirectory: workDir, maxAutoRetries: 0) { _ in }
        XCTAssertEqual(etagCounter.count, 2)
        XCTAssertEqual(try Data(contentsOf: etagFile), sampleBytes)

        let rel416 = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "m416.ipa", ipaUrl: URL(string: "https://example.com/m416.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        try sampleBytes.prefix(2048).write(to: workDir.appendingPathComponent("m416.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(url: rel416.ipaUrl.absoluteString, sha256: sampleSha, totalSize: Int64(sampleBytes.count))).write(to: workDir.appendingPathComponent("m416.ipa.part.meta"))
        let c416 = CounterBox()
        TestStubURLProtocol.handler = { req, proto, client in
            let n = c416.lock.withLock { c416.count += 1; return c416.count }
            if n == 1 {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 416, httpVersion: "HTTP/1.1", headerFields: ["Content-Range": "bytes */2048"])!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let f416 = try await checker.downloadIpa(rel416, updatesDirectory: workDir, maxAutoRetries: 0) { _ in }
        XCTAssertEqual(c416.count, 2)
        XCTAssertEqual(try Data(contentsOf: f416), sampleBytes)

        // 8. Max bytes cap & Task cancellation cleanup
        let cappedRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "cap.ipa", ipaUrl: URL(string: "https://example.com/cap.ipa")!, size: 0, sha256: sampleSha)
        TestStubURLProtocol.handler = { req, proto, client in
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        do {
            _ = try await checker.downloadIpa(cappedRel, updatesDirectory: workDir, maxAutoRetries: 0, maxBytes: 1024) { _ in }
            XCTFail("Expected downloadFailed when exceeding maxBytes")
        } catch AppUpdateError.downloadFailed {
        }

        let cancelRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "cancel.ipa", ipaUrl: URL(string: "https://example.com/cancel.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        TestStubURLProtocol.handler = { req, proto, client in
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes.prefix(512))
            DispatchQueue.global().asyncAfter(deadline: .now() + 0.4) {
                client.urlProtocol(proto, didFailWithError: URLError(.cancelled))
            }
        }
        let cancelTask = Task {
            try await checker.downloadIpa(cancelRel, updatesDirectory: workDir, maxAutoRetries: 2, retryBackoffMs: []) { _ in }
        }
        try await Task.sleep(nanoseconds: 50_000_000)
        cancelTask.cancel()
        do {
            _ = try await cancelTask.value
            XCTFail("Expected CancellationError")
        } catch is CancellationError {
        }
        XCTAssertFalse(FileManager.default.fileExists(atPath: workDir.appendingPathComponent("cancel.ipa.part").path))

        // 8b. Parallel multi-range download & segmented resume
        let parPayload: Data = {
            var buf = [UInt8](repeating: 0, count: 256 * 1024)
            for i in 0..<buf.count {
                buf[i] = UInt8((i &* 41 &+ (i / 251) &+ 9) & 0xFF)
            }
            return Data(buf)
        }()
        let parSha = SHA256.hash(data: parPayload).map { String(format: "%02x", $0) }.joined()
        final class TestParStats: @unchecked Sendable {
            let lock = NSLock()
            var rangeReqs = 0
        }
        let parStats = TestParStats()
        TestStubURLProtocol.handler = { req, proto, client in
            if let rng = req.value(forHTTPHeaderField: "Range"), rng.hasPrefix("bytes=") {
                parStats.lock.withLock { parStats.rangeReqs += 1 }
                let parts = String(rng.dropFirst(6)).split(separator: "-", maxSplits: 1, omittingEmptySubsequences: false)
                let start = Int(parts[0]) ?? 0
                let end = (parts.count > 1 && !parts[1].isEmpty) ? (Int(parts[1]) ?? (parPayload.count - 1)) : (parPayload.count - 1)
                let slice = Data(parPayload[start...end])
                let resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 206,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "Accept-Ranges": "bytes",
                        "ETag": "\"ios-test-par\"",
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
                        "ETag": "\"ios-test-par\"",
                        "Content-Length": "\(parPayload.count)"
                    ]
                )!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: parPayload)
                client.urlProtocolDidFinishLoading(proto)
            }
        }
        let parRel = AppReleaseInfo(
            version: "0.0.57",
            tag: "v0.0.57",
            ipaName: "par-test.ipa",
            ipaUrl: URL(string: "https://example.com/par-test.ipa")!,
            size: Int64(parPayload.count),
            sha256: parSha
        )
        let parOut = try await checker.downloadIpa(
            parRel,
            updatesDirectory: workDir,
            maxAutoRetries: 0,
            concurrency: 4,
            parallelThresholdBytes: 64 * 1024,
            chunkSizeBytes: 64 * 1024
        ) { _ in }
        XCTAssertEqual(try Data(contentsOf: parOut), parPayload)
        XCTAssertGreaterThanOrEqual(parStats.lock.withLock { parStats.rangeReqs }, 3)

        // 9. BackgroundIpaDownloader fail-closed missing meta, cancel+restart, and 403 resume retry
        final class TestEventCollector: @unchecked Sendable {
            let lock = NSLock()
            var events: [BackgroundIpaDownloader.Event] = []
            func push(_ e: BackgroundIpaDownloader.Event) {
                lock.withLock { events.append(e) }
            }
            func reset() {
                lock.withLock { events.removeAll() }
            }
            func waitUntil(timeout: TimeInterval = 5.0, predicate: ([BackgroundIpaDownloader.Event]) -> Bool) async -> [BackgroundIpaDownloader.Event] {
                let deadline = Date().addingTimeInterval(timeout)
                while Date() < deadline {
                    let snapshot = lock.withLock { events }
                    if predicate(snapshot) { return snapshot }
                    try? await Task.sleep(nanoseconds: 25_000_000)
                }
                return lock.withLock { events }
            }
        }

        let bgDir = workDir.appendingPathComponent("bg", isDirectory: true)
        let bgCfg = URLSessionConfiguration.ephemeral
        bgCfg.protocolClasses = [TestStubURLProtocol.self]
        let bg = BackgroundIpaDownloader(
            sessionIdentifier: "top.syngnat.deskpeer.xctest.\(UUID().uuidString)",
            updatesDirectoryURL: bgDir,
            sessionConfiguration: bgCfg
        )
        defer { bg.invalidate() }
        let collector = TestEventCollector()
        bg.setEventHandler { collector.push($0) }

        bg.startDownload(release: nilRel)
        let nilEvs = await collector.waitUntil { $0.contains { if case .failed = $0 { return true }; return false } }
        XCTAssertTrue(nilEvs.contains { if case .failed = $0 { return true }; return false })

        collector.reset()
        try FileManager.default.createDirectory(at: bgDir, withIntermediateDirectories: true)
        let orphanFile = bgDir.appendingPathComponent("orphan.tmp")
        try sampleBytes.write(to: orphanFile)
        let dummySession = URLSession(configuration: .ephemeral)
        let dummyTask = dummySession.downloadTask(with: URL(string: "https://example.com/orphan.ipa")!)
        bg.urlSession(dummySession, downloadTask: dummyTask, didFinishDownloadingTo: orphanFile)
        let orphanEvs = await collector.waitUntil { $0.contains { if case .failed = $0 { return true }; return false } }
        XCTAssertTrue(orphanEvs.contains { if case .failed = $0 { return true }; return false })
        XCTAssertFalse(FileManager.default.fileExists(atPath: orphanFile.path))
        dummySession.invalidateAndCancel()

        // Cancel + immediate restart
        collector.reset()
        let bgRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "bg53.ipa", ipaUrl: URL(string: "https://example.com/bg53.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        let bgCounter = CounterBox()
        let bgStarted = CounterBox()
        TestStubURLProtocol.handler = { req, proto, client in
            let n = bgCounter.lock.withLock { bgCounter.count += 1; return bgCounter.count }
            if n == 1 {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: sampleBytes.prefix(256))
                bgStarted.lock.withLock { bgStarted.count = 1 }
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
        bg.startDownload(release: bgRel)
        for _ in 0..<60 {
            if bgStarted.lock.withLock({ bgStarted.count > 0 }) { break }
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        bg.cancelDownload()
        bg.startDownload(release: bgRel)
        let restartEvs = await collector.waitUntil { $0.contains { if case .completed = $0 { return true }; return false } }
        let completedURL: URL? = restartEvs.compactMap { if case .completed(let u, _) = $0 { return u }; return nil }.first
        XCTAssertNotNil(completedURL)
        XCTAssertEqual(try Data(contentsOf: completedURL!), sampleBytes)
        XCTAssertFalse(restartEvs.contains { if case .failed = $0 { return true }; return false })

        // Expired resumeData 403 -> auto fresh retry -> completed
        let bg403Dir = workDir.appendingPathComponent("bg403", isDirectory: true)
        let bg403Cfg = URLSessionConfiguration.ephemeral
        bg403Cfg.protocolClasses = [TestStubURLProtocol.self]
        let bg403 = BackgroundIpaDownloader(
            sessionIdentifier: "top.syngnat.deskpeer.xctest403.\(UUID().uuidString)",
            updatesDirectoryURL: bg403Dir,
            sessionConfiguration: bg403Cfg
        )
        defer { bg403.invalidate() }
        collector.reset()
        bg403.setEventHandler { collector.push($0) }

        let rel403 = AppReleaseInfo(version: "0.0.54", tag: "v0.0.54", ipaName: "bg54.ipa", ipaUrl: URL(string: "https://example.com/bg54.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        let s403Counter = CounterBox()
        TestStubURLProtocol.handler = { req, proto, client in
            let n = s403Counter.lock.withLock { s403Counter.count += 1; return s403Counter.count }
            if n == 1 {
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
        let fakeTmp = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-xctest-resume-\(UUID().uuidString).tmp")
        try sampleBytes.prefix(512).write(to: fakeTmp)
        defer { try? FileManager.default.removeItem(at: fakeTmp) }
        let plistDict: [String: Any] = [
            "NSURLSessionResumeInfoVersion": 2,
            "NSURLSessionDownloadURL": rel403.ipaUrl.absoluteString,
            "NSURLSessionResumeBytesReceived": 512,
            "NSURLSessionResumeInfoTempFileName": fakeTmp.lastPathComponent,
            "NSURLSessionResumeEntityTag": "\"s3-v1\""
        ]
        let syntheticResume = try PropertyListSerialization.data(fromPropertyList: plistDict, format: .binary, options: 0)
        try bg403.saveResumeDataForTesting(syntheticResume, release: rel403)
        bg403.startDownload(release: rel403)
        let evs403 = await collector.waitUntil { $0.contains { if case .completed = $0 { return true }; return false } }
        let url403: URL? = evs403.compactMap { if case .completed(let u, _) = $0 { return u }; return nil }.first
        XCTAssertNotNil(url403)
        XCTAssertEqual(try Data(contentsOf: url403!), sampleBytes)
        XCTAssertEqual(s403Counter.count, 2)
    }

    func testSignalErrorFormatter() {
        XCTAssertEqual(
            SignalErrorFormatter.format(" target device is offline "),
            "目标设备当前未连接到信令服务器，请检查目标电脑的网络、代理设置或 DeskPeer 运行状态。"
        )
        XCTAssertTrue(SignalErrorFormatter.format("identity is incomplete").contains("重启 DeskPeer 即可自动重建"))
        XCTAssertTrue(SignalErrorFormatter.format("Session security verification failed (DTLS fingerprint mismatch).").contains("请重启本机和目标电脑上的 DeskPeer"))
        XCTAssertTrue(SignalErrorFormatter.format("Remote device authentication expired. Sign in again on the target PC.").contains("请在目标电脑上重新登录"))
        XCTAssertTrue(SignalErrorFormatter.format("target device has no encryption key").contains("请重启对方电脑上的 DeskPeer"))
        XCTAssertEqual(SignalErrorFormatter.format(nil), "信令服务返回错误")
        XCTAssertEqual(SignalErrorFormatter.format("   "), "信令服务返回错误")
        XCTAssertEqual(SignalErrorFormatter.format(" custom error "), "custom error")

        let validId = SecureMessageCrypto.generateIdentity()
        let otherId = SecureMessageCrypto.generateIdentity()
        XCTAssertTrue(SecureMessageCrypto.isValidIdentity(validId))
        XCTAssertFalse(SecureMessageCrypto.isValidIdentity(GeneratedIdentity(ed25519Private: "", ed25519Public: validId.ed25519Public, x25519Private: validId.x25519Private, x25519Public: validId.x25519Public, createdAt: 0)))
        XCTAssertFalse(SecureMessageCrypto.isValidIdentity(GeneratedIdentity(ed25519Private: validId.ed25519Private, ed25519Public: otherId.ed25519Public, x25519Private: validId.x25519Private, x25519Public: validId.x25519Public, createdAt: 0)))
        XCTAssertFalse(SecureMessageCrypto.isValidIdentity(GeneratedIdentity(ed25519Private: validId.ed25519Private, ed25519Public: validId.ed25519Public, x25519Private: validId.x25519Private, x25519Public: otherId.x25519Public, createdAt: 0)))

        let brokenStore = InMemorySecureStore(
            identity: GeneratedIdentity(ed25519Private: "", ed25519Public: "", x25519Private: "", x25519Public: "", createdAt: 0)
        )
        let recovered = brokenStore.loadOrCreateIdentity()
        XCTAssertTrue(SecureMessageCrypto.isValidIdentity(recovered))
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
        let p1440 = ResolutionPreset.p1440.targetDimensions(monitorWidth: 3840, monitorHeight: 2160)
        XCTAssertEqual(p1440.width, 2560)
        XCTAssertEqual(p1440.height, 1440)
        let p2160 = ResolutionPreset.p2160.targetDimensions(monitorWidth: 3840, monitorHeight: 2160)
        XCTAssertEqual(p2160.width, 3840)
        XCTAssertEqual(p2160.height, 2160)
        let p2160Clamped = ResolutionPreset.p2160.targetDimensions(monitorWidth: 1920, monitorHeight: 1080)
        XCTAssertEqual(p2160Clamped.width, 1920)
        XCTAssertEqual(p2160Clamped.height, 1080)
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

    func testNatProbeDualHostAndFakeIpRepair() {
        let dual = NatProbe.resolveStunPair(iceUrls: [
            "stun:43.139.148.5:3478",
            "stun:43.139.148.5:3479",
            "stun:23.132.252.108:3478",
        ])
        XCTAssertEqual(dual?.primary, StunEndpoint(host: "43.139.148.5", port: 3478))
        XCTAssertEqual(dual?.secondary, StunEndpoint(host: "23.132.252.108", port: 3478))

        let repaired = NatProbe.repairFakeIceUrls([
            "stun:stun.syngnat.top:3478",
            "turn:turn.syngnat.top:3478?transport=udp",
        ]) { host in
            if host.lowercased() == "turn.syngnat.top" { return ["198.18.0.5"] }
            if host.lowercased() == "stun.syngnat.top" { return ["23.132.252.108"] }
            return []
        }
        XCTAssertEqual(repaired, [
            "stun:stun.syngnat.top:3478",
            "turn:23.132.252.108:3478?transport=udp",
        ])
    }

    func testPeerNatPunchPlannerSequentialAndDiagnostics() {
        let cand = "candidate:2 1 udp 1686052607 203.0.113.10 40000 typ srflx raddr 192.168.1.5 rport 51000"
        let waves = PeerNatPunchPlanner.planSequentialSrflxCandidates(
            peerNatType: NatProbeResult.typeSymmetricSequential,
            peerNatPortStep: 2,
            candidateSdp: cand,
            sdpMid: "0",
            sdpMLineIndex: 0
        )
        XCTAssertEqual(waves.count, 2)
        let w1Ports = waves[0].compactMap { Int($0.candidateSdp.split(separator: " ")[5]) }
        XCTAssertEqual(w1Ports, [40002, 40004, 40006, 40008, 40010, 40012, 40014, 40016, 40018, 40020, 39999, 40001])

        XCTAssertEqual(
            PeerNatPunchPlanner.remainingP2PPunchGraceMs(
                forceTurn: false,
                everConnected: false,
                remoteAnswerAtUptime: 100.0,
                nowUptime: 103.5
            ),
            14500
        )
        XCTAssertEqual(
            PeerNatPunchPlanner.formatP2PDiagnosticSuffix(
                localNat: "symmetric-random",
                peerNat: "cone",
                localSrflx: 1,
                remoteSrflx: 1,
                multiIp: true
            ),
            " [NAT: local=symmetric-random, remote=cone; srflx: local=1, remote=1, multi-ip]"
        )
    }

    private struct SplitMix64TestRNG: RandomNumberGenerator {
        var state: UInt64
        mutating func next() -> UInt64 {
            state &+= 0x9e3779b97f4a7c15
            var z = state
            z = (z ^ (z >> 30)) &* 0xbf58476d1ce4e5b9
            z = (z ^ (z >> 27)) &* 0x94d049bb133111eb
            return z ^ (z >> 31)
        }
    }

    func testPeerNatPunchPlannerRandomAndMultiIpWaves() {
        let wan1Cand = "candidate:2 1 udp 1686052607 203.0.113.10 40000 typ srflx raddr 192.168.1.5 rport 51000"
        let wan2Cand = "candidate:3 1 udp 1686052607 198.51.100.20 50000 typ srflx raddr 192.168.1.5 rport 51001"
        XCTAssertEqual(PeerNatPunchPlanner.extractPublicIPv4FromSrflx(wan1Cand), "203.0.113.10")
        XCTAssertEqual(PeerNatPunchPlanner.extractPublicIPv4FromSrflx(wan2Cand), "198.51.100.20")

        var rng1 = SplitMix64TestRNG(state: 42)
        let wan1Waves = PeerNatPunchPlanner.planPeerPunchWaves(
            localNatType: NatProbeResult.typeCone,
            peerNatType: NatProbeResult.typeSymmetricRandom,
            peerNatPortStep: 0,
            candidateSdp: wan1Cand,
            targetIpIndex: 0,
            using: &rng1
        )
        XCTAssertEqual(wan1Waves.count, 5)
        let wan1Ports = wan1Waves.flatMap { w in w.candidates.compactMap { Int($0.candidateSdp.split(separator: " ")[5]) } }
        XCTAssertEqual(wan1Ports.count, 320)
        XCTAssertEqual(Set(wan1Ports).count, 320)
        XCTAssertFalse(wan1Ports.contains(40000))

        var rng2 = SplitMix64TestRNG(state: 99)
        let wan2Waves = PeerNatPunchPlanner.planPeerPunchWaves(
            localNatType: NatProbeResult.typeCone,
            peerNatType: NatProbeResult.typeSymmetricRandom,
            peerNatPortStep: 0,
            candidateSdp: wan2Cand,
            targetIpIndex: 1,
            using: &rng2
        )
        XCTAssertEqual(wan2Waves.count, 5)
        let wan2Ports = wan2Waves.flatMap { w in w.candidates.compactMap { Int($0.candidateSdp.split(separator: " ")[5]) } }
        XCTAssertEqual(wan2Ports.count, 160)
        XCTAssertEqual(Set(wan2Ports).count, 160)
        XCTAssertFalse(wan2Ports.contains(50000))

        var rng3 = SplitMix64TestRNG(state: 7)
        XCTAssertTrue(
            PeerNatPunchPlanner.planPeerPunchWaves(
                localNatType: NatProbeResult.typeSymmetricRandom,
                peerNatType: NatProbeResult.typeSymmetricRandom,
                peerNatPortStep: 0,
                candidateSdp: wan1Cand,
                using: &rng3
            ).isEmpty
        )
        XCTAssertTrue(
            PeerNatPunchPlanner.planPeerPunchWaves(
                localNatType: NatProbeResult.typeCone,
                peerNatType: NatProbeResult.typeCone,
                peerNatPortStep: 0,
                candidateSdp: wan1Cand,
                using: &rng3
            ).isEmpty
        )

        var rng4 = SplitMix64TestRNG(state: 13)
        let unknownWaves = PeerNatPunchPlanner.planPeerPunchWaves(
            localNatType: NatProbeResult.typeCone,
            peerNatType: NatProbeResult.typeUnknown,
            peerNatPortStep: 0,
            candidateSdp: wan1Cand,
            using: &rng4
        )
        XCTAssertEqual(unknownWaves.count, 3)
        XCTAssertGreaterThanOrEqual(unknownWaves.first?.delaySeconds ?? 0, 1.5)
        let unknownPorts = unknownWaves.flatMap { w in w.candidates.compactMap { Int($0.candidateSdp.split(separator: " ")[5]) } }
        XCTAssertEqual(unknownPorts.count, Set(unknownPorts).count)
    }

    func testVideoSettingsEncodesAndDecodesMaxBitrateKbps() throws {
        let msg = ControlMessage(
            type: "video.settings",
            video: VideoSettings(fps: 60, width: 2560, height: 1440, codec: "av1", maxBitrateKbps: 50_000)
        )
        let encoded = try Wire.encoder.encode(msg)
        let json = String(data: encoded, encoding: .utf8) ?? ""
        XCTAssertTrue(json.contains("\"max_bitrate_kbps\":50000"))
        let decoded = try Wire.decoder.decode(ControlMessage.self, from: encoded)
        XCTAssertEqual(decoded.video?.maxBitrateKbps, 50_000)
    }

    func testIceIpv6PolicyAllowsGlobalUnicastAndPrioritizesOverIpv4() {
        let globalV6Host = "candidate:10 1 udp 2122194687 240e:3b0:1234::1 50000 typ host"
        let ipv4Host = "candidate:12 1 udp 2122260223 192.168.1.142 50002 typ host"
        let globalV6Srflx = "candidate:13 1 udp 1685987071 2409:8a00:1::5 50003 typ srflx raddr :: rport 0"
        let ipv4Srflx = "candidate:14 1 udp 1686052607 14.216.58.66 12452 typ srflx raddr 192.168.1.142 rport 50002"
        let ipv4TcpHost = "candidate:15 1 tcp 2128609279 192.168.1.142 50004 typ host tcptype active"
        let ipv6TcpHost = "candidate:16 1 tcp 2128609279 240e:3b0:1234::1 50005 typ host tcptype active"
        let mdnsHost = "candidate:17 1 udp 2122260223 abcdef01-2345.local 50006 typ host"
        let zonedGlobalV6 = "candidate:18 1 udp 2122194687 240e:3b0::1%en0 50007 typ host"

        XCTAssertTrue(VideoCodecNegotiation.isIceCandidateAllowed(globalV6Host, forceTurn: false))
        XCTAssertTrue(VideoCodecNegotiation.isIceCandidateAllowed(zonedGlobalV6, forceTurn: false))
        XCTAssertTrue(IceIpv6Policy.isGlobalIpv6Candidate(globalV6Host))
        XCTAssertTrue(IceIpv6Policy.isGlobalIpv6Candidate(zonedGlobalV6))
        XCTAssertFalse(IceIpv6Policy.isGlobalIpv6Candidate(ipv4Host))
        XCTAssertFalse(IceIpv6Policy.isIpv4Literal("abcdef01-2345.local"))
        XCTAssertTrue(IceIpv6Policy.isIpv4Literal("192.168.1.142"))
        for bad in [
            "candidate:20 1 udp 2122260223 fdfe:dcba:9876::1 50000 typ host",
            "candidate:21 1 udp 2122260223 fc00::1 50000 typ host",
            "candidate:22 1 udp 2122260223 fe80::1 50000 typ host",
            "candidate:22a 1 udp 2122260223 fe80::1%en0 50000 typ host",
            "candidate:22b 1 udp 2122260223 fd00::1%utun0 50000 typ host",
            "candidate:22c 1 udp 2122260223 ::1%lo0 50000 typ host",
            "candidate:23 1 udp 2122260223 2001:0:4136:e378::1 50000 typ host",
            "candidate:24 1 udp 2122260223 2002:c000:204::1 50000 typ host",
            "candidate:25 1 udp 2122260223 2001:2::1 50000 typ host",
            "candidate:26 1 udp 2122260223 2001:10::1 50000 typ host",
            "candidate:27 1 udp 2122260223 2001:20::1 50000 typ host",
            "candidate:28 1 udp 2122260223 2001:db8::1 50000 typ host",
            "candidate:29 1 udp 2122260223 3fff::1 50000 typ host",
            "candidate:30 1 udp 2122260223 ::ffff:192.168.1.10 50000 typ host",
            "candidate:31 1 udp 2122260223 ::ffff:c0a8:010a 50000 typ host",
        ] {
            XCTAssertTrue(IceIpv6Policy.isDisallowedIpv6Candidate(bad), "expected disallowed: \(bad)")
            XCTAssertFalse(VideoCodecNegotiation.isIceCandidateAllowed(bad, forceTurn: false), "expected blocked: \(bad)")
        }
        XCTAssertEqual(IceIpv6Policy.prioritizeIceCandidateSdp(ipv6TcpHost), ipv6TcpHost)
        XCTAssertEqual(IceIpv6Policy.prioritizeIceCandidateSdp(mdnsHost), mdnsHost)

        func prio(_ sdp: String) -> UInt32 {
            UInt32(sdp.split(whereSeparator: { $0.isWhitespace })[3]) ?? 0
        }
        let shapedV6Host = prio(IceIpv6Policy.prioritizeIceCandidateSdp(globalV6Host))
        let shapedV6Srflx = prio(IceIpv6Policy.prioritizeIceCandidateSdp(globalV6Srflx))
        let shapedV4Host = prio(IceIpv6Policy.prioritizeIceCandidateSdp(ipv4Host))
        let shapedV4TcpHost = prio(IceIpv6Policy.prioritizeIceCandidateSdp(ipv4TcpHost))
        let rfcPrflx: UInt32 = (110 << 24) | (65535 << 8) | 255
        XCTAssertGreaterThan(shapedV6Host, shapedV6Srflx)
        XCTAssertGreaterThan(shapedV6Srflx, shapedV4Host)
        XCTAssertGreaterThan(shapedV4Host, rfcPrflx)
        XCTAssertGreaterThan(shapedV4Host, prio(ipv4Srflx))
        XCTAssertLessThan(shapedV4TcpHost, prio(ipv4Srflx))
    }

    func testPrioritizeAndFilterSdpPreservesLineEndingsAndFiltersCandidates() {
        for eol in ["\r\n", "\n"] {
            let lines = [
                "v=0",
                "a=fingerprint:sha-256 AA:BB:CC",
                "a=candidate:1 1 udp 2122260223 192.168.1.10 50000 typ host",
                "a=candidate:2 1 udp 2122194687 240e:3b0:1234::1 50001 typ host",
                "a=candidate:3 1 udp 2122260223 fe80::1%en0 50002 typ host",
                "a=candidate:4 1 udp 2122260223 2001:db8::1 50003 typ host",
                "a=candidate:5 1 udp 2122260223 ::ffff:192.168.1.10 50004 typ host",
                "a=candidate:6 1 udp 41885439 23.132.252.108 50005 typ relay",
                "a=candidate:7 1 tcp 2128609279 192.168.1.10 50006 typ host tcptype active",
                "a=end-of-candidates",
            ]
            let raw = lines.joined(separator: eol) + eol
            let p2pSdp = IceIpv6Policy.prioritizeAndFilterSdp(sdp: raw, forceRelay: false, p2pOnly: true)
            if eol == "\n" {
                XCTAssertFalse(p2pSdp.contains("\r\n"))
            } else {
                XCTAssertFalse(p2pSdp.replacingOccurrences(of: "\r\n", with: "").contains("\n"))
            }
            XCTAssertTrue(p2pSdp.contains("a=fingerprint:sha-256 AA:BB:CC\(eol)"))
            XCTAssertFalse(p2pSdp.contains("fe80::1%en0"))
            XCTAssertFalse(p2pSdp.contains("2001:db8::1"))
            XCTAssertFalse(p2pSdp.contains("::ffff:192.168.1.10"))
            XCTAssertFalse(p2pSdp.contains("typ relay"))

            let kept = p2pSdp.components(separatedBy: eol).filter { $0.hasPrefix("a=candidate:") }
            XCTAssertEqual(kept.count, 3)
            let v4Prio = UInt32(kept[0].split(whereSeparator: { $0.isWhitespace })[3]) ?? 0
            let v6Prio = UInt32(kept[1].split(whereSeparator: { $0.isWhitespace })[3]) ?? 0
            let tcp4Prio = UInt32(kept[2].split(whereSeparator: { $0.isWhitespace })[3]) ?? 0
            XCTAssertGreaterThan(v6Prio, v4Prio)
            XCTAssertLessThan(tcp4Prio, v4Prio)

            let relaySdp = IceIpv6Policy.prioritizeAndFilterSdp(sdp: raw, forceRelay: true, p2pOnly: false)
            let relayKept = relaySdp.components(separatedBy: eol).filter { $0.hasPrefix("a=candidate:") }
            XCTAssertEqual(relayKept.count, 1)
            XCTAssertTrue(relayKept[0].contains("typ relay"))
        }
    }

    func testNatProbeMultiIpSameHostNotErasedAndGenerationSafety() async {
        let makeXorStunResponse: @Sendable ([UInt8], [UInt8], Int) -> [UInt8] = { txId, ip4, port in
            let cookie: UInt32 = 0x2112_A442
            var pkt = [UInt8](repeating: 0, count: 32)
            pkt[0] = 0x01; pkt[1] = 0x01
            pkt[2] = 0x00; pkt[3] = 0x0c
            pkt[4] = 0x21; pkt[5] = 0x12; pkt[6] = 0xa4; pkt[7] = 0x42
            for i in 0..<12 { pkt[8 + i] = txId[i] }
            pkt[20] = 0x00; pkt[21] = 0x20
            pkt[22] = 0x00; pkt[23] = 0x08
            pkt[24] = 0x00; pkt[25] = 0x01
            let xPort = UInt16(port) ^ UInt16((cookie >> 16) & 0xffff)
            pkt[26] = UInt8((xPort >> 8) & 0xff)
            pkt[27] = UInt8(xPort & 0xff)
            pkt[28] = ip4[0] ^ 0x21
            pkt[29] = ip4[1] ^ 0x12
            pkt[30] = ip4[2] ^ 0xa4
            pkt[31] = ip4[3] ^ 0x42
            return pkt
        }

        let startMockStun: @Sendable (Int, @escaping @Sendable (UInt16) -> ([UInt8], Int)) -> (fd: Int32, port: Int) = { port, handler in
            let fd = Darwin.socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP)
            var sa = sockaddr_in()
            sa.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
            sa.sin_family = sa_family_t(AF_INET)
            sa.sin_addr.s_addr = inet_addr("127.0.0.1")
            sa.sin_port = UInt16(port).bigEndian
            _ = withUnsafePointer(to: &sa) { ptr in
                ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    Darwin.bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
                }
            }
            var len = socklen_t(MemoryLayout<sockaddr_in>.size)
            _ = withUnsafeMutablePointer(to: &sa) { ptr in
                ptr.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    Darwin.getsockname(fd, $0, &len)
                }
            }
            let boundPort = Int(UInt16(bigEndian: sa.sin_port))
            DispatchQueue.global(qos: .userInitiated).async {
                var buf = [UInt8](repeating: 0, count: 512)
                var src = sockaddr_in()
                var srcLen = socklen_t(MemoryLayout<sockaddr_in>.size)
                while true {
                    srcLen = socklen_t(MemoryLayout<sockaddr_in>.size)
                    let n = buf.withUnsafeMutableBytes { raw in
                        withUnsafeMutablePointer(to: &src) { srcPtr in
                            srcPtr.withMemoryRebound(to: sockaddr.self, capacity: 1) { saPtr in
                                Darwin.recvfrom(fd, raw.baseAddress, raw.count, 0, saPtr, &srcLen)
                            }
                        }
                    }
                    if n <= 0 { break }
                    guard n >= 20 else { continue }
                    let txId = Array(buf[8..<20])
                    let (ip4, mappedPort) = handler(UInt16(bigEndian: src.sin_port))
                    let resp = makeXorStunResponse(txId, ip4, mappedPort)
                    _ = resp.withUnsafeBytes { raw in
                        withUnsafePointer(to: &src) { srcPtr in
                            srcPtr.withMemoryRebound(to: sockaddr.self, capacity: 1) { saPtr in
                                Darwin.sendto(fd, raw.baseAddress, resp.count, 0, saPtr, srcLen)
                            }
                        }
                    }
                }
            }
            return (fd, boundPort)
        }

        // 1. Multi-IP CGNAT on same-IP primary/secondary must NOT be erased by fallback.
        let s1 = startMockStun(0) { _ in ([198, 51, 100, 10], 41000) }
        let s2 = startMockStun(0) { _ in ([203, 0, 113, 99], 52000) }
        let fb = startMockStun(0) { _ in ([198, 51, 100, 10], 41000) }
        defer {
            Darwin.close(s1.fd)
            Darwin.close(s2.fd)
            Darwin.close(fb.fd)
        }
        let multiIpRes = NatProbe.probeEndpoints(
            primary: StunEndpoint(host: "127.0.0.1", port: s1.port),
            secondary: StunEndpoint(host: "127.0.0.1", port: s2.port),
            timeoutMs: 1200,
            fallbackEndpoints: [StunEndpoint(host: "127.0.0.1", port: fb.port)]
        )
        XCTAssertEqual(multiIpRes.type, NatProbeResult.typeSymmetricRandom)
        XCTAssertTrue(multiIpRes.isMultiIp)

        // 2. Generation counter + inflight deduplication in NatProbe.probeCached.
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
        let gateStarted = AsyncGate()
        let gateRelease = DispatchSemaphore(value: 0)
        let counter = CounterBox()
        let prober = NatProbe { _, _, _ in
            if counter.next() == 1 {
                gateStarted.open()
                _ = gateRelease.wait(timeout: .now() + .seconds(2))
                return NatProbeResult(type: NatProbeResult.typeSymmetricRandom, publicIp: "198.51.100.10")
            }
            return NatProbeResult(type: NatProbeResult.typeCone, publicIp: "198.51.100.20")
        }
        let urls = ["stun:127.0.0.1:3478"]
        let staleTask = Task.detached { await prober.probeCached(iceUrls: urls, timeoutMs: 1500) }
        await gateStarted.wait()
        let joinTask = Task.detached { await prober.probeCached(iceUrls: urls, timeoutMs: 1500) }
        try? await Task.sleep(nanoseconds: 30_000_000)
        XCTAssertEqual(counter.total(), 1)
        prober.invalidate()

        let fresh = await prober.probeCached(iceUrls: urls, timeoutMs: 1500)
        XCTAssertEqual(fresh.type, NatProbeResult.typeCone)
        XCTAssertEqual(fresh.publicIp, "198.51.100.20")

        gateRelease.signal()
        _ = await staleTask.value
        _ = await joinTask.value

        let afterStale = await prober.probeCached(iceUrls: urls, timeoutMs: 1500)
        XCTAssertEqual(afterStale.type, NatProbeResult.typeCone)
        XCTAssertEqual(afterStale.publicIp, "198.51.100.20")
        XCTAssertEqual(counter.total(), 2)
        XCTAssertFalse(NatProbe.localIPFingerprint().contains(":"))
    }

    func testEncoderSpeedWireAndSingleLegTurnFiltering() throws {
        XCTAssertEqual(EncoderSpeed.fromWire(nil), .auto)
        XCTAssertEqual(EncoderSpeed.fromWire("auto"), .auto)
        XCTAssertEqual(EncoderSpeed.fromWire("unknown"), .auto)
        XCTAssertEqual(EncoderSpeed.fromWire(" quality "), .quality)
        XCTAssertEqual(EncoderSpeed.fromWire("BALANCED"), .balanced)
        XCTAssertEqual(EncoderSpeed.fromWire("fast"), .fast)
        XCTAssertNil(EncoderSpeed.fromWireActive("auto"))
        XCTAssertEqual(EncoderSpeed.fromWireActive("quality"), .quality)

        let autoSettings = VideoSettings(fps: 60, width: 1920, height: 1080, codec: "auto", encoderSpeed: EncoderSpeed.auto.wireValue)
        let autoJSON = String(data: try Wire.encoder.encode(autoSettings), encoding: .utf8) ?? ""
        XCTAssertFalse(autoJSON.contains("encoder_speed"))

        let manualSettings = VideoSettings(fps: 60, width: 1920, height: 1080, codec: "av1", encoderSpeed: EncoderSpeed.quality.wireValue)
        let manualJSON = String(data: try Wire.encoder.encode(manualSettings), encoding: .utf8) ?? ""
        XCTAssertTrue(manualJSON.contains("\"encoder_speed\":\"quality\""))

        let legacyStatus = try Wire.decoder.decode(
            ControlMessage.self,
            from: Data(#"{"type":"video.status","codec":"av1","video":{"fps":60,"width":1920,"height":1080,"codec":"av1"}}"#.utf8)
        )
        XCTAssertNil(legacyStatus.video?.encoderSpeedActive)

        let activeStatus = try Wire.decoder.decode(
            ControlMessage.self,
            from: Data(#"{"type":"video.status","codec":"av1","video":{"fps":60,"width":1920,"height":1080,"codec":"av1","encoder_speed_active":"balanced"}}"#.utf8)
        )
        XCTAssertEqual(EncoderSpeed.fromWireActive(activeStatus.video?.encoderSpeedActive), .balanced)

        let remoteSrflx = "candidate:1 1 udp 1686052607 14.216.58.66 21287 typ srflx raddr 192.168.1.10 rport 50000"
        let remoteRelay = "candidate:2 1 udp 41885439 43.139.148.5 49500 typ relay"
        let fakeIp = "candidate:3 1 udp 2122260223 198.18.0.5 50000 typ host"
        XCTAssertTrue(VideoCodecNegotiation.isRemoteIceCandidateAllowed(remoteSrflx, forceTurn: true))
        XCTAssertTrue(VideoCodecNegotiation.isRemoteIceCandidateAllowed(remoteRelay, forceTurn: true))
        XCTAssertFalse(VideoCodecNegotiation.isRemoteIceCandidateAllowed(fakeIp, forceTurn: true))
        XCTAssertFalse(VideoCodecNegotiation.isIceCandidateAllowed(remoteSrflx, forceTurn: true))
        XCTAssertFalse(VideoCodecNegotiation.isRemoteIceCandidateAllowed(remoteRelay, forceTurn: false))

        let answerSdp = "v=0\r\na=\(remoteSrflx)\r\na=\(remoteRelay)\r\na=\(fakeIp)\r\n"
        let remoteFiltered = IceIpv6Policy.prioritizeAndFilterRemoteSdp(sdp: answerSdp, p2pOnly: false)
        XCTAssertTrue(remoteFiltered.contains("14.216.58.66"))
        XCTAssertTrue(remoteFiltered.contains("43.139.148.5"))
        XCTAssertFalse(remoteFiltered.contains("198.18.0.5"))
        let localFiltered = IceIpv6Policy.prioritizeAndFilterSdp(sdp: answerSdp, forceRelay: true, p2pOnly: false)
        XCTAssertFalse(localFiltered.contains("14.216.58.66"))
        XCTAssertTrue(localFiltered.contains("43.139.148.5"))
    }

    func testMultiTurnNodeModelsSelectionAndStorePersistence() throws {
        let multiIceJSON = Data(#"""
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
        let multiCreds = try Wire.decoder.decode(IceCredentials.self, from: multiIceJSON)
        XCTAssertEqual(multiCreds.turnNodes?.count, 2)
        XCTAssertEqual(multiCreds.turnNodes?.first?.displayName, "广州 1")

        let omittedNode = try Wire.decoder.decode(TurnNodeInfo.self, from: Data(#"{"host":"10.0.0.1"}"#.utf8))
        XCTAssertEqual(omittedNode.host, "10.0.0.1")
        XCTAssertNil(omittedNode.label)
        XCTAssertEqual(omittedNode.urls, [])
        XCTAssertEqual(omittedNode.displayName, "10.0.0.1")

        let legacyIceJSON = Data(#"""
        {
          "urls": [
            "stun:43.139.148.5:3478",
            "turn:43.139.148.5:3478?transport=udp",
            "turn:43.139.148.5:3478?transport=tcp",
            "turns:TURN.EXAMPLE.COM:5349?transport=tcp"
          ]
        }
        """#.utf8)
        let legacyCreds = try Wire.decoder.decode(IceCredentials.self, from: legacyIceJSON)
        XCTAssertNil(legacyCreds.turnNodes)

        let reqWithTurn = SessionRequestPayload(
            mode: Wire.modeTrusted,
            capabilities: ["screen"],
            transport: "turn",
            turnHost: "129.204.155.85"
        )
        let reqData = try Wire.encoder.encode(reqWithTurn)
        XCTAssertTrue((String(data: reqData, encoding: .utf8) ?? "").contains("\"turn_host\":\"129.204.155.85\""))
        let decodedReq = try Wire.decoder.decode(SessionRequestPayload.self, from: reqData)
        XCTAssertEqual(decodedReq.turnHost, "129.204.155.85")

        let reqWithoutTurn = SessionRequestPayload(mode: Wire.modeTrusted, capabilities: ["screen"], transport: "p2p")
        let noTurnData = try Wire.encoder.encode(reqWithoutTurn)
        XCTAssertFalse((String(data: noTurnData, encoding: .utf8) ?? "").contains("turn_host"))
        let legacyReq = try Wire.decoder.decode(SessionRequestPayload.self, from: Data(#"{"mode":"trusted","capabilities":["screen"]}"#.utf8))
        XCTAssertNil(legacyReq.turnHost)

        XCTAssertEqual(TurnNodeSelector.normalizeHost(" [2001:DB8::1] "), "2001:db8::1")
        XCTAssertEqual(TurnNodeSelector.normalizeHost("invalid host/path"), "")

        let legacyNodes = TurnNodeSelector.extractNodes(from: legacyCreds)
        XCTAssertEqual(legacyNodes.map(\.host), ["43.139.148.5", "turn.example.com"])
        XCTAssertEqual(legacyNodes[0].urls.count, 2)
        XCTAssertEqual(legacyNodes[1].urls.count, 1)

        let structuredNodes = TurnNodeSelector.extractNodes(from: multiCreds)
        XCTAssertEqual(structuredNodes.map(\.displayName), ["广州 1", "广州 MH"])

        let eps = TurnNodeSelector.probeEndpoints(for: structuredNodes[0])
        XCTAssertEqual(eps.udp?.0, "43.139.148.5")
        XCTAssertEqual(eps.udp?.1, 3478)
        XCTAssertEqual(eps.tcp?.0, "43.139.148.5")
        XCTAssertEqual(eps.tcp?.1, 3478)

        let probes = [
            TurnNodeProbeResult(host: "43.139.148.5", reachable: true, rttMs: 35, transport: "udp"),
            TurnNodeProbeResult(host: "129.204.155.85", reachable: true, rttMs: 9, transport: "udp"),
        ]
        let (autoCreds, autoHost) = TurnNodeSelector.selectCredentials(multiCreds, preferredHost: "", probes: probes)
        XCTAssertEqual(autoHost, "129.204.155.85")
        XCTAssertEqual(autoCreds.urls, [
            "stun:43.139.148.5:3478",
            "stun:129.204.155.85:3478",
            "turn:129.204.155.85:3478?transport=udp",
            "turn:129.204.155.85:3478?transport=tcp",
        ])

        let (_, udpWinner) = TurnNodeSelector.selectCredentials(multiCreds, preferredHost: "", probes: [
            TurnNodeProbeResult(host: "43.139.148.5", reachable: true, rttMs: 15, transport: "tcp"),
            TurnNodeProbeResult(host: "129.204.155.85", reachable: true, rttMs: 15, transport: "udp"),
        ])
        XCTAssertEqual(udpWinner, "129.204.155.85")

        let (_, orderWinner) = TurnNodeSelector.selectCredentials(multiCreds, preferredHost: "", probes: [
            TurnNodeProbeResult(host: "129.204.155.85", reachable: true, rttMs: 15, transport: "udp"),
            TurnNodeProbeResult(host: "43.139.148.5", reachable: true, rttMs: 15, transport: "udp"),
        ])
        XCTAssertEqual(orderWinner, "43.139.148.5")

        let (manualCreds, manualHost) = TurnNodeSelector.selectCredentials(multiCreds, preferredHost: "43.139.148.5", probes: probes)
        XCTAssertEqual(manualHost, "43.139.148.5")
        XCTAssertTrue(manualCreds.urls.contains("turn:43.139.148.5:3478?transport=udp"))
        XCTAssertFalse(manualCreds.urls.contains("turn:129.204.155.85:3478?transport=udp"))

        let (staleCreds, staleHost) = TurnNodeSelector.selectCredentials(multiCreds, preferredHost: "9.9.9.9", probes: probes)
        XCTAssertEqual(staleHost, "129.204.155.85")
        XCTAssertEqual(staleCreds.urls, autoCreds.urls)

        let (fallbackCreds, fallbackHost) = TurnNodeSelector.selectCredentials(multiCreds, preferredHost: "", probes: [
            TurnNodeProbeResult(host: "43.139.148.5", reachable: false),
            TurnNodeProbeResult(host: "129.204.155.85", reachable: false),
        ])
        XCTAssertEqual(fallbackHost, "")
        XCTAssertEqual(fallbackCreds.urls, multiCreds.urls)

        let fakeCreds = IceCredentials(
            urls: ["turn:turn.example.com:3478?transport=udp"],
            turnNodes: [TurnNodeInfo(host: "turn.example.com", label: "Node A", urls: ["turn:turn.example.com:3478?transport=udp"])]
        )
        let repaired = NatProbe.repairFakeIceCredentials(fakeCreds) { host in
            if host == "turn.example.com" { return ["198.18.0.5"] }
            if host == "stun.example.com" { return ["203.0.113.55"] }
            return []
        }
        XCTAssertEqual(repaired.urls, ["turn:203.0.113.55:3478?transport=udp"])
        XCTAssertEqual(repaired.turnNodes?.first?.host, "203.0.113.55")

        let memStore = InMemorySecureStore()
        XCTAssertEqual(memStore.preferredTurnNode(), "")
        memStore.setPreferredTurnNode(" 129.204.155.85 ")
        XCTAssertEqual(memStore.preferredTurnNode(), "129.204.155.85")
        memStore.setPreferredTurnNode("invalid host/path")
        XCTAssertEqual(memStore.preferredTurnNode(), "")

        let suiteName = "top.syngnat.deskpeer.xctest.\(UUID().uuidString)"
        if let defaults = UserDefaults(suiteName: suiteName) {
            defer { defaults.removePersistentDomain(forName: suiteName) }
            let kcStore = KeychainSecureStore(service: suiteName, defaults: defaults)
            XCTAssertEqual(kcStore.preferredTurnNode(), "")
            kcStore.setPreferredTurnNode(" 43.139.148.5 ")
            XCTAssertEqual(kcStore.preferredTurnNode(), "43.139.148.5")
            kcStore.setPreferredTurnNode("bad/host")
            XCTAssertEqual(kcStore.preferredTurnNode(), "")
        }
    }

    func testPerTurnNodeBitrateRangeEffectiveCapAndSharpTextPolicy() throws {
        let cappedJSON = Data(#"""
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
        let creds = try Wire.decoder.decode(IceCredentials.self, from: cappedJSON)
        XCTAssertEqual(creds.turnNodes?.map(\.maxKbps), [3200, 2400, 160000, 800000])

        let omittedMaxNode = try Wire.decoder.decode(TurnNodeInfo.self, from: Data(#"{"host":"10.0.0.1"}"#.utf8))
        XCTAssertEqual(omittedMaxNode.maxKbps, 0)

        let extracted = TurnNodeSelector.extractNodes(from: creds)
        XCTAssertEqual(extracted.map(\.maxKbps), [3200, 2400, 160000, 800000])

        let (selected, _) = TurnNodeSelector.selectCredentials(creds, preferredHost: "129.204.155.85", probes: [])
        XCTAssertEqual(selected.turnNodes?.first?.maxKbps, 2400)

        let noUrlCreds = IceCredentials(
            urls: [],
            turnNodes: [
                TurnNodeInfo(host: "43.139.148.5", urls: [], maxKbps: 3200),
                TurnNodeInfo(host: "129.204.155.85", urls: [], maxKbps: 2400),
                TurnNodeInfo(host: "hk-200m.example", urls: [], maxKbps: 160000),
                TurnNodeInfo(host: "sg-1g.example", urls: [], maxKbps: 800000),
            ]
        )
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: noUrlCreds, host: "43.139.148.5"), 3200)
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: noUrlCreds, host: "129.204.155.85"), 2400)
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: noUrlCreds, host: "HK-200M.EXAMPLE"), 160000)
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: noUrlCreds, host: "sg-1g.example"), 800000)
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: noUrlCreds, host: "unknown.example"), 0)
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: noUrlCreds, host: ""), 2400)

        XCTAssertEqual(SessionMediaPolicy.turnVideoPayloadCapKbps(2400), 2040)
        XCTAssertEqual(SessionMediaPolicy.turnVideoPayloadCapKbps(3200), 2720)
        XCTAssertEqual(SessionMediaPolicy.turnVideoPayloadCapKbps(4000), 3400)
        XCTAssertEqual(SessionMediaPolicy.turnVideoPayloadCapKbps(6000), 5100)
        XCTAssertEqual(SessionMediaPolicy.turnVideoPayloadCapKbps(6001), 6001)
        XCTAssertEqual(SessionMediaPolicy.turnVideoPayloadCapKbps(0), 0)

        let r3m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 2400)
        XCTAssertEqual(r3m, SessionBitrateRange(minMbps: 1, maxMbps: 2, autoMbps: 2, presets: [1, 2], capLabel: "TURN ≤ 2.4 Mbps", relayCapKbps: 2400, isLowBandwidthRelay: true))

        let r4m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 3200)
        XCTAssertEqual(r4m, SessionBitrateRange(minMbps: 1, maxMbps: 2, autoMbps: 2, presets: [1, 2], capLabel: "TURN ≤ 3.2 Mbps", relayCapKbps: 3200, isLowBandwidthRelay: true))
        XCTAssertEqual(SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 0), r4m)

        let r5m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 4000)
        XCTAssertEqual(r5m, SessionBitrateRange(minMbps: 1, maxMbps: 3, autoMbps: 3, presets: [1, 2, 3], capLabel: "TURN ≤ 4 Mbps", relayCapKbps: 4000, isLowBandwidthRelay: true))

        let r75m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 6000)
        XCTAssertEqual(r75m, SessionBitrateRange(minMbps: 4, maxMbps: 5, autoMbps: 5, presets: [4, 5], capLabel: "TURN ≤ 6 Mbps", relayCapKbps: 6000, isLowBandwidthRelay: false))

        let r20m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 16000)
        XCTAssertEqual(r20m, SessionBitrateRange(minMbps: 4, maxMbps: 16, autoMbps: 14, presets: [4, 8, 16], capLabel: "TURN ≤ 16 Mbps", relayCapKbps: 16000, isLowBandwidthRelay: false))

        let r200m = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 160000)
        XCTAssertEqual(r200m, SessionBitrateRange(minMbps: 4, maxMbps: 100, autoMbps: 16, presets: [8, 24, 50, 100], capLabel: "TURN ≤ 100 Mbps", relayCapKbps: 160000, isLowBandwidthRelay: false))

        let r1g = SessionMediaPolicy.bitrateRange(isTurn: true, relayNodeMaxKbps: 800000)
        XCTAssertEqual(r1g, SessionBitrateRange(minMbps: 4, maxMbps: 100, autoMbps: 16, presets: [8, 24, 50, 100], capLabel: "TURN ≤ 100 Mbps", relayCapKbps: 800000, isLowBandwidthRelay: false))

        let rP2P = SessionMediaPolicy.bitrateRange(isTurn: false, relayNodeMaxKbps: 2400)
        XCTAssertEqual(rP2P, SessionBitrateRange(minMbps: 4, maxMbps: 100, autoMbps: 16, presets: [8, 24, 50, 100], capLabel: nil, relayCapKbps: 0, isLowBandwidthRelay: false))

        XCTAssertEqual(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 0, range: r3m), 0)
        XCTAssertEqual(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 1, range: r3m), 1000)
        XCTAssertEqual(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 3, range: r4m), 2000)
        XCTAssertEqual(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 0, range: r75m), 5100)
        XCTAssertEqual(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 0, range: r20m), 16000)
        XCTAssertEqual(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 0, range: r200m), 50000)
        XCTAssertEqual(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 100, relayBitrateCapMbps: 0, range: r1g), 100000)
        XCTAssertEqual(SessionMediaPolicy.effectiveMaxBitrateKbps(savedP2PCapMbps: 50, relayBitrateCapMbps: 1, range: rP2P), 50000)

        XCTAssertFalse(SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: false, relayNodeMaxKbps: 2400))
        XCTAssertTrue(SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 0))
        XCTAssertTrue(SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 2400))
        XCTAssertTrue(SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 6000))
        XCTAssertFalse(SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 12000))
        XCTAssertFalse(SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 16000))
        XCTAssertFalse(SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 160000))
        XCTAssertFalse(SessionMediaPolicy.sharpTextDisabledForRelay(isTurn: true, relayNodeMaxKbps: 800000))
    }

    func testRemoteSessionPolicyTransientErrorsAndPrimaryMonitorSelection() {
        let transientMsg = "Remote desktop is temporarily unavailable (UAC or lock screen). Waiting to resume..."
        XCTAssertFalse(RemoteSessionPolicy.isFatalRemoteError(code: RemoteSessionPolicy.errorCodeDesktopUnavailable, message: transientMsg))
        XCTAssertTrue(RemoteSessionPolicy.isTransientDesktopUnavailableError(code: RemoteSessionPolicy.errorCodeDesktopUnavailable, message: transientMsg))
        XCTAssertEqual(
            RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeDesktopUnavailable, message: transientMsg),
            RemoteSessionPolicy.desktopUnavailableWarningText
        )

        // Legacy v0.0.55 agent sent transient warning under video_failed -> must not disconnect.
        XCTAssertFalse(RemoteSessionPolicy.isFatalRemoteError(code: "video_failed", message: transientMsg))
        XCTAssertTrue(RemoteSessionPolicy.isTransientDesktopUnavailableError(code: "video_failed", message: transientMsg))

        // Real video failure stays fatal.
        XCTAssertTrue(RemoteSessionPolicy.isFatalRemoteError(code: "video_failed", message: "RTP screen video failed: encoder crashed"))
        XCTAssertTrue(RemoteSessionPolicy.isFatalRemoteError(code: "screen_capture_failed", message: "capture failed"))
        XCTAssertFalse(RemoteSessionPolicy.isFatalRemoteError(code: RemoteSessionPolicy.errorCodeInputSASService, message: "service required"))
        XCTAssertEqual(
            RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeInputSASService, message: "service required"),
            RemoteSessionPolicy.sasRequiresServiceWarningText
        )
        XCTAssertFalse(RemoteSessionPolicy.isFatalRemoteError(code: RemoteSessionPolicy.errorCodeInputSecureDesktop, message: "lock screen"))
        XCTAssertEqual(
            RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeInputSecureDesktop, message: "lock screen"),
            RemoteSessionPolicy.secureDesktopRequiresServiceWarningText
        )
        XCTAssertFalse(RemoteSessionPolicy.isFatalRemoteError(code: RemoteSessionPolicy.errorCodeInputSecureInput, message: "secure keyboard entry"))
        XCTAssertEqual(
            RemoteSessionPolicy.localizedRemoteError(code: RemoteSessionPolicy.errorCodeInputSecureInput, message: "secure keyboard entry"),
            RemoteSessionPolicy.secureInputWarningText
        )
        XCTAssertEqual(
            RemoteSessionPolicy.localizedRemoteError(code: "input_privilege_required", message: "Remote PC is on the Windows lock screen or UAC prompt."),
            RemoteSessionPolicy.secureDesktopRequiresServiceWarningText
        )
        XCTAssertFalse(RemoteSessionPolicy.secureDesktopRequiresServiceWarningText.contains("设置"))
        XCTAssertFalse(RemoteSessionPolicy.sasRequiresServiceWarningText.contains("设置"))
        XCTAssertTrue(RemoteSessionPolicy.isSecureDesktopBlockedError(code: RemoteSessionPolicy.errorCodeInputSecureDesktop, message: nil))
        XCTAssertTrue(RemoteSessionPolicy.isSecureDesktopBlockedError(code: "input_privilege_required", message: "background service is not running"))
        XCTAssertFalse(RemoteSessionPolicy.isSecureDesktopBlockedError(code: "input_privilege_required", message: "UIPI elevated window"))
        XCTAssertTrue(RemoteSessionPolicy.shouldShowRemoteScreenLockPrompt(remoteScreenLocked: true, keyboardAllowed: true, keyboardOpen: false, secureDesktopBlocked: false))
        XCTAssertFalse(RemoteSessionPolicy.shouldShowRemoteScreenLockPrompt(remoteScreenLocked: true, keyboardAllowed: true, keyboardOpen: false, secureDesktopBlocked: true))

        let display2Primary = [
            MonitorInfo(id: 0, name: "Display 1", width: 1920, height: 1080, primary: false),
            MonitorInfo(id: 1, name: "Display 2", width: 2560, height: 1440, primary: true),
        ]
        XCTAssertEqual(
            RemoteSessionPolicy.resolveSelectedMonitor(monitors: display2Primary, currentSelected: nil, reportedMonitorId: 1),
            MonitorSelectionResult(selectedId: 1, shouldRequestSelect: false)
        )
        XCTAssertEqual(
            RemoteSessionPolicy.resolveSelectedMonitor(monitors: display2Primary, currentSelected: nil, reportedMonitorId: nil),
            MonitorSelectionResult(selectedId: 1, shouldRequestSelect: true)
        )
        XCTAssertEqual(
            RemoteSessionPolicy.resolveSelectedMonitor(monitors: display2Primary, currentSelected: 0, reportedMonitorId: 1),
            MonitorSelectionResult(selectedId: 0, shouldRequestSelect: false)
        )
        XCTAssertEqual(
            RemoteSessionPolicy.resolveSelectedMonitor(monitors: display2Primary, currentSelected: 9, reportedMonitorId: 1),
            MonitorSelectionResult(selectedId: 1, shouldRequestSelect: false)
        )
        XCTAssertTrue(RemoteSessionPolicy.shouldDeferCodecStallWatchdog(transientDesktopWarningActive: true))
        XCTAssertFalse(RemoteSessionPolicy.shouldDeferCodecStallWatchdog(transientDesktopWarningActive: false))
    }

    func testRemoteImeAutoTrigger() {
        var trigger = RemoteImeAutoTrigger()
        // Passive hover over text must never open IME.
        XCTAssertEqual(trigger.onCursorShapeChanged(shape: "text", nowMs: 1_000), .none)
        XCTAssertEqual(trigger.onCursorShapeChanged(shape: "default", nowMs: 1_050), .none)

        // Direct tap on an input box opens once host publishes "text".
        XCTAssertEqual(
            trigger.onPrimaryTap(nowMs: 1_000, isTrackpad: false, currentCursorShape: "default", tapX: 0.50, tapY: 0.80, prevCursorX: 0.20, prevCursorY: 0.20),
            .none
        )
        XCTAssertEqual(trigger.onCursorShapeChanged(shape: "text", nowMs: 1_080), .openNow)
        XCTAssertEqual(trigger.onCursorShapeChanged(shape: "text", nowMs: 1_120), .none)

        // Re-tapping the same input box re-opens immediately even when cursor stays "text".
        XCTAssertEqual(
            trigger.onPrimaryTap(nowMs: 4_000, isTrackpad: false, currentCursorShape: "text", tapX: 0.52, tapY: 0.80, prevCursorX: 0.50, prevCursorY: 0.80),
            .openNow
        )

        // Tapping a distant non-text button while cursor is stale "text" waits and cancels on "pointer".
        let farButton = trigger.onPrimaryTap(nowMs: 6_000, isTrackpad: false, currentCursorShape: "text", tapX: 0.08, tapY: 0.12, prevCursorX: 0.52, prevCursorY: 0.80, rttMs: 40)
        guard case .waitConfirm(let delayMs, let token) = farButton else {
            XCTFail("expected waitConfirm, got \(farButton)")
            return
        }
        XCTAssertEqual(delayMs, 200)
        XCTAssertEqual(trigger.onCursorShapeChanged(shape: "pointer", nowMs: 6_060), .none)
        XCTAssertEqual(trigger.onConfirmTimeout(token: token, currentCursorShape: "pointer"), .none)

        // Tapping a second distant text input confirms and opens after delay.
        let farInput = trigger.onPrimaryTap(nowMs: 8_000, isTrackpad: false, currentCursorShape: "text", tapX: 0.85, tapY: 0.10, prevCursorX: 0.08, prevCursorY: 0.12, rttMs: 120)
        guard case .waitConfirm(let delay2, let token2) = farInput else {
            XCTFail("expected waitConfirm, got \(farInput)")
            return
        }
        XCTAssertEqual(delay2, 280)
        XCTAssertEqual(trigger.onConfirmTimeout(token: token2, currentCursorShape: "text"), .openNow)

        // Trackpad tap opens immediately on "text" and waits otherwise.
        XCTAssertEqual(trigger.onPrimaryTap(nowMs: 9_000, isTrackpad: true, currentCursorShape: "text"), .openNow)
        XCTAssertEqual(trigger.onPrimaryTap(nowMs: 9_500, isTrackpad: true, currentCursorShape: "pointer"), .none)
        XCTAssertEqual(trigger.onCursorShapeChanged(shape: "text", nowMs: 9_700), .openNow)

        // Expired or cleared pending taps never open.
        _ = trigger.onPrimaryTap(nowMs: 10_000, isTrackpad: false, currentCursorShape: "default", tapX: 0.5, tapY: 0.5, prevCursorX: 0.1, prevCursorY: 0.1)
        XCTAssertEqual(trigger.onCursorShapeChanged(shape: "text", nowMs: 10_000 + Int64(RemoteImeAutoTrigger.awaitTextWindowMs) + 1), .none)
        _ = trigger.onPrimaryTap(nowMs: 12_000, isTrackpad: false, currentCursorShape: "default", tapX: 0.5, tapY: 0.5, prevCursorX: 0.1, prevCursorY: 0.1)
        trigger.clearPending()
        XCTAssertEqual(trigger.onCursorShapeChanged(shape: "text", nowMs: 12_050), .none)
    }

    func testKeyboardViewportLiftKeepsRemoteInputVisibleAboveDockedIme() {
        // Floating iPad keyboard (< 85% window width) reports zero overlap.
        XCTAssertEqual(
            TouchGestureMath.keyboardOverlapInView(
                containerMaxYInWindow: 820, containerHeight: 820,
                keyboardMinYInWindow: 500, keyboardWidth: 320, windowWidth: 1180
            ),
            0.0,
            accuracy: 0.001
        )
        // Docked iPhone landscape Doubao IME (~270pt of 393pt height).
        let overlap = TouchGestureMath.keyboardOverlapInView(
            containerMaxYInWindow: 393, containerHeight: 393,
            keyboardMinYInWindow: 123, keyboardWidth: 852, windowWidth: 852
        )
        XCTAssertEqual(overlap, 270.0, accuracy: 0.001)

        // Bottom input box (ny=0.85 -> y=334pt) lifts into the visible 123pt band.
        let liftBottom = TouchGestureMath.computeKeyboardViewportLift(
            viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080,
            zoomScale: 1.0, panY: 0.0, cursorNormY: 0.85, keyboardOverlapHeight: overlap
        )
        XCTAssertGreaterThan(liftBottom, 240.0)
        XCTAssertLessThanOrEqual(liftBottom, overlap)
        let visibleCursorY = 0.85 * 393.0 - liftBottom
        XCTAssertGreaterThan(visibleCursorY, 20.0)
        XCTAssertLessThan(visibleCursorY, 123.0 - 20.0)

        // Top address bar (ny=0.08 -> y=31pt) is already above the keyboard: zero lift.
        let liftTop = TouchGestureMath.computeKeyboardViewportLift(
            viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080,
            zoomScale: 1.0, panY: 0.0, cursorNormY: 0.08, keyboardOverlapHeight: overlap
        )
        XCTAssertEqual(liftTop, 0.0, accuracy: 0.001)

        // Unzoomed portrait with tall keyboard clamps to keep video bottom flush with keyboard top.
        let portraitLift = TouchGestureMath.computeKeyboardViewportLift(
            viewWidth: 393, viewHeight: 852, remoteWidth: 1920, remoteHeight: 1080,
            zoomScale: 1.0, panY: 0.0, cursorNormY: 0.92, keyboardOverlapHeight: 350.0
        )
        XCTAssertGreaterThan(portraitLift, 30.0)
        XCTAssertLessThanOrEqual(portraitLift, 36.0)

        // iPhone landscape safe-area-inset / Doubao keyboard (<85% width) must still report overlap when isPhone=true.
        let narrowLandscapeOverlap = TouchGestureMath.keyboardOverlapInView(
            containerMaxYInWindow: 393, containerHeight: 393,
            keyboardMinYInWindow: 108, keyboardWidth: 700, windowWidth: 852,
            isPhone: true
        )
        XCTAssertEqual(narrowLandscapeOverlap, 285.0, accuracy: 0.001)

        // Lock-screen focus anchor: when user taps "Reveal password box" without tapping canvas,
        // default cursor (0.50) or upper wallpaper tap (0.20) must clamp up to the host OS password field.
        let winLockY = TouchGestureMath.effectiveKeyboardFocusNormY(cursorNormY: 0.50, remoteScreenLocked: true, targetPlatform: "windows")
        XCTAssertEqual(winLockY, 0.68, accuracy: 0.001)
        let macLockY = TouchGestureMath.effectiveKeyboardFocusNormY(cursorNormY: 0.20, remoteScreenLocked: true, targetPlatform: "darwin")
        XCTAssertEqual(macLockY, 0.86, accuracy: 0.001)
        let unlockedY = TouchGestureMath.effectiveKeyboardFocusNormY(cursorNormY: 0.20, remoteScreenLocked: false, targetPlatform: "darwin")
        XCTAssertEqual(unlockedY, 0.20, accuracy: 0.001)

        // With lock-screen anchor in iPhone landscape, both Windows (ny=0.68) and macOS (ny=0.86)
        // password boxes lift cleanly inside the visible strip above the 285pt Doubao keyboard.
        let winLockLift = TouchGestureMath.computeKeyboardViewportLift(
            viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080,
            zoomScale: 1.0, panY: 0.0, cursorNormY: winLockY, keyboardOverlapHeight: narrowLandscapeOverlap
        )
        let winVisibleY = 0.68 * 393.0 - winLockLift
        XCTAssertGreaterThan(winVisibleY, 20.0)
        XCTAssertLessThan(winVisibleY, 108.0 - 20.0)

        let macLockLift = TouchGestureMath.computeKeyboardViewportLift(
            viewWidth: 852, viewHeight: 393, remoteWidth: 1920, remoteHeight: 1080,
            zoomScale: 1.0, panY: 0.0, cursorNormY: macLockY, keyboardOverlapHeight: narrowLandscapeOverlap
        )
        let macVisibleY = 0.86 * 393.0 - macLockLift
        XCTAssertGreaterThan(macVisibleY, 20.0)
        XCTAssertLessThan(macVisibleY, 108.0 - 20.0)
    }

    func testHeadlessTerminalProtocolAndPolicy() throws {
        XCTAssertEqual(Wire.channelTerminal, "terminal")
        XCTAssertEqual(DataChannelLabels.terminal, "terminal")
        XCTAssertEqual(Wire.controlTerminalMode, "terminal.mode")

        let acceptHeadless = try Wire.decoder.decode(
            SessionAcceptPayload.self,
            from: Data(#"{"accepted":true,"headless":true}"#.utf8)
        )
        XCTAssertTrue(acceptHeadless.accepted)
        XCTAssertTrue(acceptHeadless.headless)

        let acceptLegacy = try Wire.decoder.decode(
            SessionAcceptPayload.self,
            from: Data(#"{"accepted":true,"video_codecs":["vp9"]}"#.utf8)
        )
        XCTAssertTrue(acceptLegacy.accepted)
        XCTAssertFalse(acceptLegacy.headless)

        let permsTerminal = try Wire.decoder.decode(
            Permissions.self,
            from: Data(#"{"clipboard":true,"files":true,"terminal":true}"#.utf8)
        )
        XCTAssertTrue(permsTerminal.terminal)
        XCTAssertTrue(permsTerminal.files)
        XCTAssertFalse(permsTerminal.screen)

        let permsLegacy = try Wire.decoder.decode(
            Permissions.self,
            from: Data(#"{"screen":true,"mouse":true,"keyboard":true}"#.utf8)
        )
        XCTAssertFalse(permsLegacy.terminal)
        XCTAssertTrue(permsLegacy.screen)

        let msg = TerminalMessage(type: TerminalMessage.typeOpen, cols: 80, rows: 28)
        let decoded = try Wire.decoder.decode(TerminalMessage.self, from: try Wire.encoder.encode(msg))
        XCTAssertEqual(decoded, msg)

        let clampedDefault = TerminalPolicy.clampSize(cols: 0, rows: -1)
        XCTAssertEqual(clampedDefault.cols, 100)
        XCTAssertEqual(clampedDefault.rows, 30)
        let clampedMin = TerminalPolicy.clampSize(cols: 5, rows: 2)
        XCTAssertEqual(clampedMin.cols, 20)
        XCTAssertEqual(clampedMin.rows, 5)
        let clampedMax = TerminalPolicy.clampSize(cols: 500, rows: 300)
        XCTAssertEqual(clampedMax.cols, 300)
        XCTAssertEqual(clampedMax.rows, 120)

        let payload = Data("\u{1B}[32mhello\u{1B}[0m 中文\r\n".utf8)
        let encoded = TerminalPolicy.encodeData(payload)
        XCTAssertEqual(try TerminalPolicy.decodeData(encoded), payload)
        XCTAssertEqual(TerminalPolicy.encodeData(Data()), "")
        XCTAssertTrue(try TerminalPolicy.decodeData("").isEmpty)

        let exactLimit = Data(repeating: 0x41, count: TerminalPolicy.maxChunkBytes)
        XCTAssertEqual(try TerminalPolicy.decodeData(TerminalPolicy.encodeData(exactLimit)).count, TerminalPolicy.maxChunkBytes)

        let overLimit = Data(repeating: 0x42, count: TerminalPolicy.maxChunkBytes + 1)
        XCTAssertThrowsError(try TerminalPolicy.decodeData(TerminalPolicy.encodeData(overLimit))) { error in
            XCTAssertEqual(error as? TerminalError, .payloadTooLarge(maxBytes: TerminalPolicy.maxChunkBytes))
        }
        XCTAssertThrowsError(try TerminalPolicy.decodeData("!!!invalid!!!")) { error in
            XCTAssertEqual(error as? TerminalError, .invalidBase64)
        }
    }

    func testTerminalScreenVT100AndUTF8Chunks() {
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

        let snap = screen.snapshot()
        XCTAssertEqual(snap.title, "ops@prod")
        let joined = snap.lines.joined(separator: "\n")
        XCTAssertTrue(joined.contains("hello world"))
        XCTAssertTrue(joined.contains("loading 100%"))
        XCTAssertFalse(joined.contains("loading 10%"))
        XCTAssertTrue(joined.contains("abc"))
        XCTAssertTrue(joined.contains("a       b"))
        XCTAssertTrue(joined.contains("中文测试"))
        XCTAssertFalse(joined.contains("\u{1B}"))

        screen.write(Data("\u{1B}]2;deploy@edge\u{1B}\\".utf8))
        screen.write(Data("\u{1B}[2J\u{1B}[Hfresh".utf8))
        let cleared = screen.snapshot()
        XCTAssertEqual(cleared.title, "deploy@edge")
        XCTAssertEqual(cleared.lines.last, "fresh")

        screen.resize(cols: 40, rows: 10)
        XCTAssertEqual(screen.snapshot().cols, 40)
        XCTAssertEqual(screen.snapshot().rows, 10)

        screen.clear()
        XCTAssertEqual(screen.snapshot().lines, [""])

        let scrollScreen = TerminalScreen(cols: 40, rows: 5)
        var bulk = ""
        for i in 1...2060 {
            bulk += "L\(i)\r\n"
        }
        scrollScreen.write(Data(bulk.utf8))
        let scrollSnap = scrollScreen.snapshot()
        XCTAssertLessThanOrEqual(scrollSnap.lines.count, TerminalScreen.defaultMaxScrollback + 5)
        XCTAssertTrue(scrollSnap.lines.contains("L2060"))
        XCTAssertFalse(scrollSnap.lines.contains("L1"))
    }

    func testCustomIceModelsPerNodeCredentialsAndServerSpecs() async throws {
        // 1. TurnNodeInfo with username/credential/custom present & omitted
        let customNodeJSON = Data(#"{"host":"203.0.113.50","label":"香港自建","urls":["turn:203.0.113.50:3478?transport=udp","turn:203.0.113.50:3478?transport=tcp"],"max_kbps":200000,"username":"custom-u","credential":"custom-c","custom":true}"#.utf8)
        let customNode = try Wire.decoder.decode(TurnNodeInfo.self, from: customNodeJSON)
        XCTAssertEqual(customNode.host, "203.0.113.50")
        XCTAssertEqual(customNode.displayName, "香港自建")
        XCTAssertEqual(customNode.maxKbps, 200000)
        XCTAssertEqual(customNode.username, "custom-u")
        XCTAssertEqual(customNode.credential, "custom-c")
        XCTAssertTrue(customNode.custom)

        let legacyNode = try Wire.decoder.decode(
            TurnNodeInfo.self,
            from: Data(#"{"host":"43.139.148.5","urls":["turn:43.139.148.5:3478?transport=udp"]}"#.utf8)
        )
        XCTAssertNil(legacyNode.username)
        XCTAssertNil(legacyNode.credential)
        XCTAssertFalse(legacyNode.custom)
        XCTAssertEqual(legacyNode.maxKbps, 0)

        // 2. CustomIceRequest & CustomIceResponse JSON round-trip & Go omitempty compatibility
        let req = CustomIceRequest(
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
        let reqData = try Wire.encoder.encode(req)
        let reqJSON = String(data: reqData, encoding: .utf8) ?? ""
        XCTAssertTrue(reqJSON.contains("\"stun_urls\""))
        XCTAssertTrue(reqJSON.contains("\"turn_nodes\""))
        XCTAssertTrue(reqJSON.contains("\"max_kbps\":200000"))
        XCTAssertTrue(reqJSON.contains("\"auth_secret\":\"super-secret-key\""))
        XCTAssertEqual(try Wire.decoder.decode(CustomIceRequest.self, from: reqData), req)

        let respJSON = Data(#"""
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
        let resp = try Wire.decoder.decode(CustomIceResponse.self, from: respJSON)
        XCTAssertEqual(resp.mode, "merge")
        XCTAssertEqual(resp.stunUrls, ["stun:203.0.113.50:3478"])
        XCTAssertEqual(resp.turnNodes.count, 2)
        XCTAssertTrue(resp.turnNodes[0].hasSecret)
        XCTAssertFalse(resp.turnNodes[0].hasPassword)
        XCTAssertEqual(resp.turnNodes[1].username, "alice")
        XCTAssertTrue(resp.turnNodes[1].hasPassword)
        XCTAssertEqual(resp.turnNodes[1].maxKbps, 0)
        XCTAssertEqual(try Wire.decoder.decode(CustomIceResponse.self, from: try Wire.encoder.encode(resp)), resp)
        XCTAssertEqual(
            try Wire.decoder.decode(CustomIceResponse.self, from: Data(#"{"mode":"off"}"#.utf8)),
            CustomIceResponse(mode: "off")
        )

        // 3. selectCredentials & extractNodes & repairFakeIceCredentials preserve per-node credentials & custom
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
        let extracted = TurnNodeSelector.extractNodes(from: mergeCreds)
        XCTAssertEqual(extracted.count, 2)
        XCTAssertTrue(extracted[0].custom)
        XCTAssertEqual(extracted[0].username, "custom-u")
        XCTAssertEqual(extracted[0].credential, "custom-c")
        XCTAssertFalse(extracted[1].custom)

        let (selected, chosenHost) = TurnNodeSelector.selectCredentials(mergeCreds, preferredHost: "203.0.113.50", probes: [])
        XCTAssertEqual(chosenHost, "203.0.113.50")
        XCTAssertEqual(selected.username, "custom-u")
        XCTAssertEqual(selected.credential, "custom-c")
        XCTAssertEqual(selected.turnNodes?.count, 1)
        XCTAssertEqual(selected.turnNodes?.first?.custom, true)
        XCTAssertEqual(selected.turnNodes?.first?.username, "custom-u")
        XCTAssertFalse(selected.urls.contains("turn:43.139.148.5:3478?transport=udp"))

        let fakeCustom = IceCredentials(
            urls: ["turn:turn.custom.example:3478?transport=udp"],
            username: "official-u",
            credential: "official-c",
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
        let repairedCustom = NatProbe.repairFakeIceCredentials(fakeCustom) { host in
            if host == "turn.custom.example" { return ["198.18.0.9"] }
            if host == "stun.custom.example" { return ["203.0.113.99"] }
            return []
        }
        XCTAssertEqual(repairedCustom.turnNodes?.first?.host, "203.0.113.99")
        XCTAssertEqual(repairedCustom.turnNodes?.first?.username, "custom-u")
        XCTAssertEqual(repairedCustom.turnNodes?.first?.credential, "custom-c")
        XCTAssertEqual(repairedCustom.turnNodes?.first?.custom, true)

        // 4. buildIceServerSpecs splits custom + official TURN nodes with distinct credentials
        XCTAssertEqual(
            TurnNodeSelector.buildIceServerSpecs(creds: mergeCreds, forceTurn: false),
            [IceServerSpec(urls: ["stun:203.0.113.50:3478", "stun:43.139.148.5:3478"], username: nil, credential: nil)]
        )
        XCTAssertEqual(
            TurnNodeSelector.buildIceServerSpecs(creds: mergeCreds, forceTurn: true),
            [
                IceServerSpec(
                    urls: ["turn:203.0.113.50:3478?transport=udp", "turn:203.0.113.50:3478?transport=tcp"],
                    username: "custom-u",
                    credential: "custom-c"
                ),
                IceServerSpec(
                    urls: ["turn:43.139.148.5:3478?transport=udp"],
                    username: "official-u",
                    credential: "official-c"
                ),
            ]
        )
        XCTAssertEqual(
            TurnNodeSelector.buildIceServerSpecs(creds: selected, forceTurn: true),
            [
                IceServerSpec(
                    urls: ["turn:203.0.113.50:3478?transport=udp", "turn:203.0.113.50:3478?transport=tcp"],
                    username: "custom-u",
                    credential: "custom-c"
                ),
            ]
        )
        XCTAssertTrue(
            TurnNodeSelector.buildIceServerSpecs(
                creds: IceCredentials(urls: ["stun:203.0.113.50:3478"], turnNodes: []),
                forceTurn: true
            ).isEmpty
        )

        // 5. CustomIceFormHelper validation & ApiClient 404 fallback
        let drafts = CustomIceFormHelper.drafts(from: resp.turnNodes)
        XCTAssertEqual(drafts.count, 2)
        XCTAssertTrue(drafts[0].hasSavedSecret)
        XCTAssertTrue(drafts[1].hasSavedPassword)
        let preserved = CustomIceFormHelper.validateAndMakeDraft(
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
        switch preserved {
        case .success(let d):
            XCTAssertEqual(d.toInput().maxKbps, 200000)
            XCTAssertEqual(d.toInput().authSecret, "")
        case .failure(let err):
            XCTFail("Unexpected failure: \(err.message)")
        }

        var editorDrafts = drafts
        var editorState = CustomIceEditorState()
        XCTAssertFalse(editorState.isEditing)
        editorState.load(from: editorDrafts[0])
        XCTAssertTrue(editorState.isEditing)
        XCTAssertTrue(editorState.canPreserveSecret)
        editorState.label = "香港 200M 更新"
        switch editorState.commit(into: &editorDrafts) {
        case .success:
            XCTAssertEqual(editorDrafts[0].label, "香港 200M 更新")
        case .failure(let err):
            XCTFail("Unexpected editor commit failure: \(err.message)")
        }
        editorState.address = "203.0.113.50:3478"
        editorState.secret = "another-secret-123"
        if case .success = editorState.commit(into: &editorDrafts) {
            XCTFail("Duplicate host should fail")
        }
        editorState.reset()
        XCTAssertFalse(editorState.hasAddressInput)

        final class CustomIceStubURLProtocol: URLProtocol, @unchecked Sendable {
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
        cfg.protocolClasses = [CustomIceStubURLProtocol.self]
        let session = URLSession(configuration: cfg)
        defer { session.invalidateAndCancel() }
        let client = ApiClient(secureStore: InMemorySecureStore(), defaultServerURL: "http://127.0.0.1:8080", urlSession: session)
        CustomIceStubURLProtocol.handler = { req in
            let path = req.url?.path ?? ""
            if path == "/api/v1/auth/login" {
                return (200, Data(#"{"access_token":"tok","refresh_token":"ref","expires_in":3600,"user":{"id":"u1","email":"a@b.com","role":"user"}}"#.utf8))
            }
            if path == "/api/v1/ice/custom" && req.httpMethod == "GET" {
                return (404, Data(#"{"error":{"code":"not_found","message":"not found"}}"#.utf8))
            }
            if path == "/api/v1/ice/custom" && req.httpMethod == "PUT" {
                return (200, respJSON)
            }
            if path == "/api/v1/ice/custom" && req.httpMethod == "DELETE" {
                return (200, Data(#"{"mode":"off"}"#.utf8))
            }
            return (500, Data())
        }
        _ = try await client.login(email: "a@b.com", password: "password123")
        let fallbackOff = try await client.getCustomIce()
        XCTAssertEqual(fallbackOff, CustomIceResponse(mode: "off"))
        let savedResp = try await client.updateCustomIce(req)
        XCTAssertEqual(savedResp.mode, "merge")
        let resetResp = try await client.deleteCustomIce()
        XCTAssertEqual(resetResp, CustomIceResponse(mode: "off"))
    }

    func testAppLanguageNormalizeAndSystemResolution() {
        XCTAssertEqual(AppLanguage.normalize("zh-Hans"), .zhHans)
        XCTAssertEqual(AppLanguage.normalize(" ZH-CN "), .zhHans)
        XCTAssertEqual(AppLanguage.normalize("zh"), .zhHans)
        XCTAssertEqual(AppLanguage.normalize("en"), .english)
        XCTAssertEqual(AppLanguage.normalize("EN-us"), .english)
        XCTAssertEqual(AppLanguage.normalize("system"), .system)
        XCTAssertEqual(AppLanguage.normalize(""), .system)
        XCTAssertEqual(AppLanguage.normalize(nil), .system)
        XCTAssertEqual(AppLanguage.normalize("fr"), .system)

        XCTAssertTrue(AppLanguage.zhHans.usesChinese(systemPreferred: ["en-US"]))
        XCTAssertFalse(AppLanguage.english.usesChinese(systemPreferred: ["zh-Hans-CN"]))
        XCTAssertTrue(AppLanguage.system.usesChinese(systemPreferred: ["zh-Hans-CN", "en-US"]))
        XCTAssertFalse(AppLanguage.system.usesChinese(systemPreferred: ["en-US", "zh-Hans-CN"]))
        XCTAssertFalse(AppLanguage.system.usesChinese(systemPreferred: []))
        XCTAssertEqual(AppLanguage.allCases.map { $0.rawValue }, ["system", "zh-Hans", "en"])

        defer { CoreL10n.reset() }
        CoreL10n.reset()
        XCTAssertEqual(SignalErrorFormatter.format(nil), "信令服务返回错误")
        CoreL10n.install { key in
            key == "信令服务返回错误" ? "Signaling server returned an error" : key
        }
        XCTAssertEqual(SignalErrorFormatter.format(nil), "Signaling server returned an error")
    }

    func testAgentProtocolModelsRoundTripAndOmitemptyDefaults() throws {
        XCTAssertEqual(SessionKind.normalize("agent"), .agent)
        XCTAssertEqual(SessionKind.normalize(" AGENT "), .agent)
        XCTAssertEqual(SessionKind.normalize("desktop"), .desktop)
        XCTAssertEqual(SessionKind.normalize(nil), .desktop)
        XCTAssertEqual(DataChannelLabels.agent, "agent")
        XCTAssertEqual(ControlMessageType.agentMode, "agent.mode")

        let agentPerms = Permissions.agentOnly()
        XCTAssertTrue(agentPerms.agentCLI)
        XCTAssertFalse(agentPerms.screen)
        XCTAssertFalse(agentPerms.mouse)
        XCTAssertFalse(agentPerms.keyboard)
        XCTAssertFalse(agentPerms.terminal)

        // SessionRequestPayload & SessionAcceptPayload round-trip with session_kind
        let req = SessionRequestPayload(
            mode: Wire.modeTrusted,
            sessionKind: Wire.sessionKindAgent,
            capabilities: [Wire.capabilityAgentCLI],
            requestedPermissions: agentPerms
        )
        let reqData = try Wire.encoder.encode(req)
        let reqDecoded = try Wire.decoder.decode(SessionRequestPayload.self, from: reqData)
        XCTAssertEqual(reqDecoded.sessionKind, "agent")
        XCTAssertEqual(reqDecoded.requestedPermissions, agentPerms)

        let acceptJson = Data(#"{"accepted":true,"headless":true,"session_kind":"agent"}"#.utf8)
        let accept = try Wire.decoder.decode(SessionAcceptPayload.self, from: acceptJson)
        XCTAssertTrue(accept.accepted)
        XCTAssertTrue(accept.headless)
        XCTAssertTrue(accept.isAgentSession)

        // Minimal Go omitempty JSON payloads must decode safely
        let minimalCatalogJson = Data("""
        {
          "type": "catalog",
          "catalog": {
            "agents": [
              {"id": "agy", "name": "Antigravity CLI", "available": true, "supports_stream": true, "supports_pty": true, "modes": ["accept-edits", "plan"], "default_mode": "accept-edits"}
            ],
            "allowed_roots": ["/Users/dev/WorkSpace"],
            "default_agent_id": "agy",
            "default_cwd": "/Users/dev/WorkSpace",
            "recent_sessions": [
              {"agent_id": "agy", "cwd": "/Users/dev/WorkSpace", "conversation_id": "conv-1", "title": "Fix build", "updated_at": 1765000000}
            ]
          }
        }
        """.utf8)
        let catalogMsg = try Wire.decoder.decode(AgentMessage.self, from: minimalCatalogJson)
        XCTAssertEqual(catalogMsg.type, AgentMessage.typeCatalog)
        XCTAssertEqual(catalogMsg.catalog?.agents.count, 1)
        XCTAssertEqual(catalogMsg.catalog?.agents.first?.modes, ["accept-edits", "plan"])
        XCTAssertEqual(catalogMsg.catalog?.recentSessions.first?.conversationId, "conv-1")

        // AgentMessage + AgentStreamEvent round-trip preserving nullable tool_success
        let evNil = try Wire.decoder.decode(AgentStreamEvent.self, from: Data(#"{"kind":"tool_start","tool_id":"t1","tool_name":"bash"}"#.utf8))
        XCTAssertNil(evNil.toolSuccess)
        XCTAssertEqual(evNil.toolName, "bash")

        let evMsg = AgentMessage(
            type: AgentMessage.typeEvent,
            runId: "run-42",
            event: AgentStreamEvent(
                kind: AgentStreamEvent.kindToolEnd,
                toolId: "t1",
                toolName: "bash",
                toolSummary: "go test",
                toolOutput: "ok",
                toolSuccess: false,
                durationMs: 1250,
                inputTokens: 120,
                outputTokens: 45,
                exitCode: 1
            )
        )
        let evWire = try Wire.encoder.encode(evMsg)
        let evDecoded = try Wire.decoder.decode(AgentMessage.self, from: evWire)
        XCTAssertEqual(evDecoded, evMsg)
        XCTAssertEqual(evDecoded.event?.toolSuccess, false)

        // AgentPolicy base64 PTY helpers & chunk cap
        let rawPty = Data("hello agent pty\r\n".utf8)
        let encoded = AgentPolicy.encodePtyData(rawPty)
        XCTAssertEqual(try AgentPolicy.decodePtyData(encoded), rawPty)
        let oversized = Data(repeating: 0x41, count: AgentPolicy.maxPtyChunk + 1).base64EncodedString()
        XCTAssertThrowsError(try AgentPolicy.decodePtyData(oversized))
    }

    func testAgentStreamReducerAndMarkdownSplitter() {
        var state = AgentSessionState()
        let catalogMsg = AgentMessage(
            type: AgentMessage.typeCatalog,
            catalog: AgentCatalog(
                agents: [
                    AgentDescriptor(id: "agy", name: "Antigravity CLI", kind: "agy", version: "1.2.0", available: true, supportsStream: true, supportsPty: true, modes: ["accept-edits", "plan", "auto"], defaultMode: "accept-edits"),
                    AgentDescriptor(id: "tui", name: "Custom TUI", kind: "custom", available: true, supportsStream: false, supportsPty: true),
                ],
                allowedRoots: ["/workspace"],
                defaultAgentId: "agy",
                defaultCwd: "/workspace/app",
                recentSessions: [
                    AgentHistoryItem(agentId: "agy", cwd: "/workspace/app", conversationId: "old-conv", title: "Previous task", updatedAt: 100),
                ]
            )
        )
        state = AgentStreamReducer.reduce(state: state, message: catalogMsg)
        XCTAssertTrue(state.catalogLoaded)
        XCTAssertEqual(state.selectedAgentId, "agy")
        XCTAssertEqual(state.selectedCwd, "/workspace/app")
        XCTAssertEqual(state.selectedMode, "accept-edits")
        XCTAssertEqual(state.interactionMode, .chat)

        // Dirs response
        state = AgentStreamReducer.reduce(
            state: state,
            message: AgentMessage(
                type: AgentMessage.typeDirs,
                cwd: "/workspace",
                dirs: [AgentDirEntry(name: "app", path: "/workspace/app", hasChildren: true)]
            )
        )
        XCTAssertEqual(state.dirsByPath["/workspace"]?.first?.path, "/workspace/app")

        // Streaming turn lifecycle
        state = AgentStreamReducer.appendUserPrompt(state: state, runId: "r1", prompt: "Fix bug")
        XCTAssertEqual(state.messages.count, 2)
        XCTAssertEqual(state.activeRunId, "r1")

        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindSessionInit, conversationId: "conv-99", model: "gemini-2.5")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindThinkingDelta, text: "Checking code...")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t1", toolName: "read_file", toolSummary: "main.go")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t1", toolOutput: "line 1\n")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t1", toolOutput: "line 2", toolSuccess: true)
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Done:\n```swift\nlet x = 1\n```")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, durationMs: 840, inputTokens: 200, outputTokens: 50, exitCode: 0)
        ))

        XCTAssertNil(state.activeRunId)
        XCTAssertEqual(state.conversationId, "conv-99")
        let assistant = state.messages.last!
        XCTAssertFalse(assistant.isStreaming)
        XCTAssertEqual(assistant.model, "gemini-2.5")
        XCTAssertEqual(assistant.thinking, "Checking code...")
        XCTAssertEqual(assistant.tools.count, 1)
        XCTAssertEqual(assistant.tools[0].status, .succeeded)
        XCTAssertTrue(assistant.tools[0].output.contains("line 1"))
        XCTAssertTrue(assistant.tools[0].output.contains("line 2"))
        XCTAssertEqual(assistant.durationMs, 840)
        XCTAssertEqual(assistant.inputTokens, 200)
        XCTAssertEqual(assistant.outputTokens, 50)

        // Markdown splitter extracts prose + fenced code block
        let segments = AgentMarkdownSplitter.split(assistant.text)
        XCTAssertEqual(segments, [.text("Done:"), .code(language: "swift", content: "let x = 1")])

        // Switching to PTY-only agent auto-switches mode to .pty and resets conversationId
        state = AgentStreamReducer.selectAgent(state: state, agentId: "tui")
        XCTAssertEqual(state.interactionMode, .pty)
        XCTAssertEqual(state.conversationId, "")

        // PTY ready & exit
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typePtyReady, conversationId: "pty-conv"))
        XCTAssertTrue(state.ptyReady)
        XCTAssertFalse(state.ptyExited)
        XCTAssertEqual(state.conversationId, "pty-conv")

        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typePtyExit, exitCode: 130))
        XCTAssertFalse(state.ptyReady)
        XCTAssertTrue(state.ptyExited)
        XCTAssertEqual(state.ptyExitCode, 130)

        // Opening history restores agent, cwd, conversationId
        state = AgentStreamReducer.openHistory(state: state, item: state.recentSessions[0])
        XCTAssertEqual(state.selectedAgentId, "agy")
        XCTAssertEqual(state.conversationId, "old-conv")
        XCTAssertTrue(state.messages.isEmpty)
    }

    func testAgentReducerStaleRunsModeSymmetryAndPtyGenerationGuard() {
        var state = AgentStreamReducer.reduce(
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

        // 1. Discarded run ignores late session_init, text_delta, tool_start, turn_done, and error
        state = AgentStreamReducer.appendUserPrompt(state: state, runId: "r-cancel", prompt: "Slow task")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-cancel",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-run", toolName: "bash")
        ))
        state = AgentStreamReducer.discardActiveRun(state: state, error: "Channel failed")
        XCTAssertNil(state.activeRunId)
        XCTAssertTrue(state.discardedRunIds.contains("r-cancel"))
        XCTAssertEqual(state.errorBanner, "Channel failed")
        XCTAssertEqual(state.messages.last?.isStreaming, false)
        XCTAssertEqual(state.messages.last?.error, "Channel failed")
        XCTAssertEqual(state.messages.last?.tools.first?.status, .failed)

        let snapshotBeforeStale = state
        for staleMsg in [
            AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindSessionInit, conversationId: "stale-conv")),
            AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost")),
            AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "ghost-t", toolName: "bash")),
            AgentMessage(type: AgentMessage.typeEvent, runId: "r-cancel", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "stale-conv-2")),
            AgentMessage(type: AgentMessage.typeError, runId: "r-cancel", error: "stale err"),
        ] {
            state = AgentStreamReducer.reduce(state: state, message: staleMsg)
        }
        XCTAssertEqual(state, snapshotBeforeStale)

        // 2. Switching workspace, opening history, starting new conversation, and switching agent detach active runs to background (not cancelled, isolated from live events, and background session_init upserts recentSessions)
        state = AgentStreamReducer.appendUserPrompt(state: state, runId: "r-ws", prompt: "In ws1")
        state = AgentStreamReducer.selectWorkspace(state: state, cwd: "/other")
        XCTAssertNil(state.activeRunId)
        XCTAssertTrue(state.messages.isEmpty)
        XCTAssertEqual(state.detachedRuns["r-ws"]?.prompt, "In ws1")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-ws",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "late ws1")
        ))
        XCTAssertTrue(state.messages.isEmpty)

        state = AgentStreamReducer.appendUserPrompt(state: state, runId: "r-hist", prompt: "Before history")
        state = AgentStreamReducer.openHistory(
            state: state,
            item: AgentHistoryItem(agentId: "tui", cwd: "/workspace/app", conversationId: "hist-tui", title: "TUI Session")
        )
        XCTAssertEqual(state.interactionMode, .pty)
        XCTAssertEqual(state.conversationId, "hist-tui")
        XCTAssertTrue(state.messages.isEmpty)
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-hist",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindSessionInit, conversationId: "bg-new-conv")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-hist",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost after history")
        ))
        XCTAssertTrue(state.messages.isEmpty)
        XCTAssertEqual(state.conversationId, "hist-tui")
        XCTAssertTrue(state.recentSessions.contains(where: { $0.conversationId == "bg-new-conv" && $0.title == "Before history" }))

        // 3. Mode symmetry: opening stream-only history or selecting stream-only agent from .pty returns to .chat
        state = AgentStreamReducer.openHistory(
            state: state,
            item: AgentHistoryItem(agentId: "chatonly", cwd: "/workspace/app", conversationId: "hist-chat", title: "Chat Session")
        )
        XCTAssertEqual(state.interactionMode, .chat)
        XCTAssertEqual(state.selectedAgentId, "chatonly")

        state = AgentStreamReducer.selectAgent(state: state, agentId: "tui")
        XCTAssertEqual(state.interactionMode, .pty)
        state = AgentStreamReducer.selectAgent(state: state, agentId: "chatonly")
        XCTAssertEqual(state.interactionMode, .chat)

        // New conversation discards active run cleanly
        state = AgentStreamReducer.appendUserPrompt(state: state, runId: "r-new", prompt: "Before reset")
        state = AgentStreamReducer.startNewConversation(state: state)
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-new",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost after reset")
        ))
        XCTAssertTrue(state.messages.isEmpty)
        XCTAssertEqual(state.conversationId, "")

        // 4. PTY generation guard & markReady behavior
        state.ptyGeneration = 3
        state.ptyReady = false
        state.ptyExited = false
        state.ptyLines = []
        state.ptyTitle = ""

        // Stale generation snapshot is dropped completely
        let staleSnap = AgentStreamReducer.applyPtySnapshot(
            state: state, generation: 2, lines: ["stale-out"], title: "old-title", markReady: true
        )
        XCTAssertEqual(staleSnap, state)

        // Resize snapshot (markReady: false) updates lines without falsely marking ptyReady
        state = AgentStreamReducer.applyPtySnapshot(
            state: state, generation: 3, lines: ["resized-empty"], title: "", markReady: false
        )
        XCTAssertEqual(state.ptyLines, ["resized-empty"])
        XCTAssertFalse(state.ptyReady)

        // Real PTY output snapshot (markReady: true) marks ptyReady
        state = AgentStreamReducer.applyPtySnapshot(
            state: state, generation: 3, lines: ["prompt$"], title: "zsh", markReady: true
        )
        XCTAssertEqual(state.ptyLines, ["prompt$"])
        XCTAssertEqual(state.ptyTitle, "zsh")
        XCTAssertTrue(state.ptyReady)

        // After pty_exit, snapshot with markReady: true never flips ptyReady back on
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typePtyExit, exitCode: 0))
        state = AgentStreamReducer.applyPtySnapshot(
            state: state, generation: 3, lines: ["prompt$", "exit"], title: "", markReady: true
        )
        XCTAssertFalse(state.ptyReady)
        XCTAssertTrue(state.ptyExited)
        XCTAssertEqual(state.ptyLines, ["prompt$", "exit"])

        // 5. AgentSendError localized messages
        XCTAssertFalse(AgentSendError.channelNotOpen.localizedMessage.isEmpty)
        XCTAssertTrue(AgentSendError.payloadTooLarge(maxBytes: AgentPolicy.maxMessageBytes).localizedMessage.contains("58"))
        XCTAssertFalse(AgentSendError.encodeFailed.localizedMessage.isEmpty)
    }

    func testTerminalScreenAltScreenAndScrollRegions() {
        let screen = TerminalScreen(cols: 40, rows: 5)
        screen.write(Data("main-0\r\nmain-1\r\nmain-2\r\nmain-3\r\nmain-4\r\nmain-5".utf8))
        let beforeAlt = screen.snapshot()
        XCTAssertFalse(beforeAlt.inAltScreen)
        XCTAssertEqual(beforeAlt.lines, ["main-0", "main-1", "main-2", "main-3", "main-4", "main-5"])

        // Enter alt screen (?1049h): scrollback hidden, alt output stays isolated
        screen.write(Data("\u{1B}[?1049h\u{1B}[1;1HALT-HEADER\r\nALT-BODY".utf8))
        let inAlt = screen.snapshot()
        XCTAssertTrue(inAlt.inAltScreen)
        XCTAssertEqual(inAlt.lines, ["ALT-HEADER", "ALT-BODY"])

        // Leave alt screen (?1049l): main screen + scrollback restored intact
        screen.write(Data("\u{1B}[?1049l".utf8))
        let afterAlt = screen.snapshot()
        XCTAssertFalse(afterAlt.inAltScreen)
        XCTAssertEqual(afterAlt.lines, ["main-0", "main-1", "main-2", "main-3", "main-4", "main-5"])

        // DECSTBM scroll region (rows 2..4, 1-based) keeps row 1 header and row 5 footer pinned
        let regionScreen = TerminalScreen(cols: 30, rows: 5)
        regionScreen.write(Data("HDR\r\nR1\r\nR2\r\nR3\r\nFTR".utf8))
        regionScreen.write(Data("\u{1B}[2;4r\u{1B}[4;1H\nR4".utf8))
        let regSnap = regionScreen.snapshot()
        XCTAssertEqual(regSnap.lines, ["HDR", "R2", "R3", "R4", "FTR"])

        // CSI L (insert line) and CSI M (delete line) inside scroll region
        regionScreen.write(Data("\u{1B}[2;1H\u{1B}[1LINS".utf8))
        XCTAssertEqual(regionScreen.snapshot().lines, ["HDR", "INS", "R2", "R3", "FTR"])
        regionScreen.write(Data("\u{1B}[2;1H\u{1B}[1M".utf8))
        XCTAssertEqual(regionScreen.snapshot().lines, ["HDR", "R2", "R3", "", "FTR"])

        // Reverse index (ESC M) at top of scroll region scrolls region down
        regionScreen.write(Data("\u{1B}[2;1H\u{1B}MTOP".utf8))
        XCTAssertEqual(regionScreen.snapshot().lines, ["HDR", "TOP", "R2", "R3", "FTR"])

        // CSI @ (insert chars), CSI P (delete chars), CSI X (erase chars), CSI d (VPA)
        let editScreen = TerminalScreen(cols: 20, rows: 5)
        editScreen.write(Data("abcdef\u{1B}[1;3H\u{1B}[2@XY".utf8))
        XCTAssertEqual(editScreen.snapshot().lines, ["abXYcdef"])
        editScreen.write(Data("\u{1B}[1;3H\u{1B}[2P".utf8))
        XCTAssertEqual(editScreen.snapshot().lines, ["abcdef"])
        editScreen.write(Data("\u{1B}[1;2H\u{1B}[2X".utf8))
        XCTAssertEqual(editScreen.snapshot().lines, ["a  def"])
        editScreen.write(Data("\u{1B}[3d\u{1B}[1Gline3\u{1B}Pignored-dcs\u{1B}\\OK".utf8))
        XCTAssertEqual(editScreen.snapshot().lines[2], "line3OK")

        // Cross-platform AgentPathHelper (POSIX + Windows)
        XCTAssertEqual(AgentPathHelper.lastComponent(of: "/Users/dev/WorkSpace/app/"), "app")
        XCTAssertEqual(AgentPathHelper.lastComponent(of: "C:\\Users\\dev\\WorkSpace\\app\\"), "app")
        XCTAssertEqual(AgentPathHelper.parentPath(of: "/Users/dev/WorkSpace/app", withinRoots: ["/Users/dev/WorkSpace"]), "/Users/dev/WorkSpace")
        XCTAssertNil(AgentPathHelper.parentPath(of: "/Users/dev/WorkSpace", withinRoots: ["/Users/dev/WorkSpace"]))
        XCTAssertEqual(AgentPathHelper.parentPath(of: "C:\\Users\\dev\\WorkSpace\\app", withinRoots: ["C:\\Users\\dev\\WorkSpace"]), "C:\\Users\\dev\\WorkSpace")
        XCTAssertNil(AgentPathHelper.parentPath(of: "C:\\Users\\dev\\WorkSpace", withinRoots: ["C:\\Users\\dev\\WorkSpace"]))
    }

    func testAgentCliWireContractExtensionsAndOmitemptySafety() throws {
        // 1. Omitted fields decode with safe defaults (Go omitempty compatibility)
        let minimalAgent = try Wire.decoder.decode(AgentDescriptor.self, from: Data(#"{"id":"claude","name":"Claude Code","available":true}"#.utf8))
        XCTAssertFalse(minimalAgent.disabled)
        XCTAssertEqual(minimalAgent.statusReason, "")
        XCTAssertTrue(minimalAgent.isSelectable)

        let disabledAgent = try Wire.decoder.decode(
            AgentDescriptor.self,
            from: Data(#"{"id":"codex","name":"Codex","available":true,"disabled":true,"status_reason":"Disabled in host settings"}"#.utf8)
        )
        XCTAssertTrue(disabledAgent.disabled)
        XCTAssertEqual(disabledAgent.statusReason, "Disabled in host settings")
        XCTAssertFalse(disabledAgent.isSelectable)

        let unavailableAgent = AgentDescriptor(id: "gemini", name: "Gemini", available: false, disabled: false, statusReason: "Not found in PATH")
        XCTAssertFalse(unavailableAgent.isSelectable)

        // 2. AgentDiscoveredWorkspace empty & full JSON decoding
        let emptyWs = try Wire.decoder.decode(AgentDiscoveredWorkspace.self, from: Data("{}".utf8))
        XCTAssertEqual(emptyWs.path, "")
        XCTAssertEqual(emptyWs.agentIds, [])
        XCTAssertFalse(emptyWs.allowed)
        XCTAssertEqual(emptyWs.sessionCount, 0)
        XCTAssertEqual(emptyWs.lastUsedAt, 0)

        let fullCatalogJson = Data("""
        {
          "agents": [{"id":"claude","name":"Claude Code","available":true,"supports_stream":true,"supports_pty":true}],
          "allowed_roots": ["/workspace"],
          "default_agent_id": "claude",
          "default_cwd": "/workspace",
          "discovered_workspaces": [
            {"path":"/workspace/repo","agent_ids":["claude","codex"],"allowed":true,"session_count":4,"last_used_at":1765001234},
            {"path":"/Users/dev/unallowed","agent_ids":["claude"]}
          ],
          "can_manage_roots": true,
          "recent_sessions": [
            {"agent_id":"claude","cwd":"/workspace","conversation_id":"c1","title":"Native chat","source":"native"},
            {"agent_id":"claude","cwd":"/workspace","conversation_id":"c2","title":"Legacy item"}
          ]
        }
        """.utf8)
        let cat = try Wire.decoder.decode(AgentCatalog.self, from: fullCatalogJson)
        XCTAssertTrue(cat.canManageRoots)
        XCTAssertEqual(cat.discoveredWorkspaces.count, 2)
        XCTAssertEqual(cat.discoveredWorkspaces[0].id, "/workspace/repo")
        XCTAssertEqual(cat.discoveredWorkspaces[0].agentIds, ["claude", "codex"])
        XCTAssertTrue(cat.discoveredWorkspaces[0].allowed)
        XCTAssertEqual(cat.discoveredWorkspaces[0].sessionCount, 4)
        XCTAssertEqual(cat.discoveredWorkspaces[0].lastUsedAt, 1765001234)
        XCTAssertFalse(cat.discoveredWorkspaces[1].allowed)
        XCTAssertEqual(cat.recentSessions[0].source, "native")
        XCTAssertEqual(cat.recentSessions[1].source, "")

        let bareCatalog = try Wire.decoder.decode(AgentCatalog.self, from: Data("{}".utf8))
        XCTAssertEqual(bareCatalog.discoveredWorkspaces, [])
        XCTAssertFalse(bareCatalog.canManageRoots)

        // 3. AgentMessage typeAddRoot & refresh round-trip
        XCTAssertEqual(AgentMessage.typeAddRoot, "add_root")
        let refreshMsg = AgentMessage(type: AgentMessage.typeCatalog, requestId: "req-1", refresh: true)
        let refreshWire = try Wire.encoder.encode(refreshMsg)
        XCTAssertTrue((String(data: refreshWire, encoding: .utf8) ?? "").contains("\"refresh\":true"))
        let decodedRefresh = try Wire.decoder.decode(AgentMessage.self, from: refreshWire)
        XCTAssertEqual(decodedRefresh.refresh, true)

        let addRootMsg = AgentMessage(type: AgentMessage.typeAddRoot, requestId: "req-2", cwd: "/Users/dev/repo")
        let decodedAddRoot = try Wire.decoder.decode(AgentMessage.self, from: try Wire.encoder.encode(addRootMsg))
        XCTAssertEqual(decodedAddRoot.type, "add_root")
        XCTAssertEqual(decodedAddRoot.cwd, "/Users/dev/repo")
        XCTAssertNil(decodedAddRoot.refresh)
    }

    func testAgentPathHelperDriveRootsAndBoundarySafety() {
        XCTAssertTrue(AgentPathHelper.isPath("C:\\workspace", withinRoot: "C:\\"))
        XCTAssertTrue(AgentPathHelper.isPath("C:/workspace/sub", withinRoot: "C:\\"))
        XCTAssertTrue(AgentPathHelper.isPath("c:\\", withinRoot: "C:\\"))
        XCTAssertFalse(AgentPathHelper.isPath("D:\\workspace", withinRoot: "C:\\"))
        XCTAssertFalse(AgentPathHelper.isPath("C:\\work2", withinRoot: "C:\\work"))
        XCTAssertTrue(AgentPathHelper.isPath("C:\\work\\sub", withinRoot: "C:\\work"))

        XCTAssertTrue(AgentPathHelper.isPath("/Users/dev/app", withinRoot: "/"))
        XCTAssertTrue(AgentPathHelper.isPath("/", withinRoot: "/"))
        XCTAssertFalse(AgentPathHelper.isPath("/workspace2", withinRoot: "/workspace"))
        XCTAssertTrue(AgentPathHelper.isPath("/workspace/sub", withinRoot: "/workspace"))
    }

    func testAgentReducerRunlessErrorTrailingTurnDoneParallelToolsOutputCapAndAgentLabels() {
        // Initial empty state: no selectable agent -> canUseChat/canUsePty/canSendPrompt must all be false
        let emptyState = AgentSessionState()
        XCTAssertFalse(emptyState.hasSelectableAgent)
        XCTAssertFalse(emptyState.canUseChat)
        XCTAssertFalse(emptyState.canUsePty)
        XCTAssertFalse(emptyState.canSendPrompt)

        var state = AgentStreamReducer.reduce(
            state: emptyState,
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                catalog: AgentCatalog(
                    agents: [
                        AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true),
                        AgentDescriptor(id: "codex", name: "OpenAI Codex", available: true, supportsStream: true, supportsPty: true),
                        AgentDescriptor(id: "disabled-cli", name: "Disabled CLI", available: true, disabled: true, statusReason: "Disabled in host settings", supportsStream: true, supportsPty: true),
                        AgentDescriptor(id: "ptyonly", name: "PTY Only", available: true, supportsStream: false, supportsPty: true),
                        AgentDescriptor(id: "chatonly", name: "Chat Only", available: true, supportsStream: true, supportsPty: false),
                    ],
                    allowedRoots: ["/workspace"],
                    defaultAgentId: "claude",
                    defaultCwd: "/workspace"
                )
            )
        )
        XCTAssertTrue(state.hasSelectableAgent)
        XCTAssertTrue(state.canUseChat)
        XCTAssertTrue(state.canUsePty)
        XCTAssertTrue(state.canSendPrompt)

        // 1. Selecting disabled agent is rejected; opening history for disabled agent sets errorBanner without wiping state
        let beforeDisabled = state
        state = AgentStreamReducer.selectAgent(state: state, agentId: "disabled-cli")
        XCTAssertEqual(state.selectedAgentId, beforeDisabled.selectedAgentId)

        state = AgentStreamReducer.openHistory(
            state: state,
            item: AgentHistoryItem(agentId: "disabled-cli", cwd: "/workspace", conversationId: "c-dis", title: "Old")
        )
        XCTAssertEqual(state.selectedAgentId, "claude")
        XCTAssertTrue(state.errorBanner?.contains("Disabled in host settings") == true)

        // 2. Run-less typeError does NOT kill activeRunId or streaming assistant message
        state = AgentStreamReducer.appendUserPrompt(state: state, runId: "r-live", prompt: "Analyze repo")
        XCTAssertEqual(state.messages.last?.agentId, "claude")
        XCTAssertEqual(state.messages.last?.agentName, "Claude Code")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t1", toolName: "bash")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeError, error: "list_dirs failed"
        ))
        XCTAssertEqual(state.errorBanner, "list_dirs failed")
        XCTAssertEqual(state.activeRunId, "r-live")
        XCTAssertEqual(state.messages.last?.isStreaming, true)
        XCTAssertNil(state.messages.last?.error)
        XCTAssertEqual(state.messages.last?.tools.first?.status, .running)

        // 3. Parallel tools: unknown non-empty toolId creates a separate tool instead of hijacking running t1
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t2", toolName: "grep", toolOutput: "match-1")
        ))
        XCTAssertEqual(state.messages.last?.tools.count, 2)
        XCTAssertEqual(state.messages.last?.tools[0].id, "t1")
        XCTAssertEqual(state.messages.last?.tools[0].output, "")
        XCTAssertEqual(state.messages.last?.tools[0].status, .running)
        XCTAssertEqual(state.messages.last?.tools[1].id, "t2")
        XCTAssertEqual(state.messages.last?.tools[1].output, "match-1")

        // Cumulative update deduplication & split chunks without spurious "\n"
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t2", toolOutput: "match-1\nmatch-2")
        ))
        XCTAssertEqual(state.messages.last?.tools[1].output, "match-1\nmatch-2")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t2", toolOutput: "match-1\nmatch-2\ndone", toolSuccess: true)
        ))
        XCTAssertEqual(state.messages.last?.tools[1].output, "match-1\nmatch-2\ndone")
        XCTAssertEqual(state.messages.last?.tools[1].status, .succeeded)
        XCTAssertEqual(state.messages.last?.tools[0].status, .running)

        // Empty toolId falls back to last running tool (t1); split chunks join without inserting "\n"
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "", toolOutput: "hel")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t1", toolOutput: "lo", toolSuccess: true)
        ))
        XCTAssertEqual(state.messages.last?.tools[0].output, "hello")

        // Repeated identical streaming chunks on kindToolUpdate (e.g. "." or "ok\n") must NOT be dropped
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-dots", toolName: "test")
        ))
        for _ in 0..<3 {
            state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
                type: AgentMessage.typeEvent, runId: "r-live",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-dots", toolOutput: ".")
            ))
        }
        XCTAssertEqual(state.messages.last?.tools.first(where: { $0.id == "t-dots" })?.output, "...")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-ok", toolName: "test")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-ok", toolOutput: "ok\n")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-ok", toolOutput: "ok\n")
        ))
        XCTAssertEqual(state.messages.last?.tools.first(where: { $0.id == "t-ok" })?.output, "ok\nok\n")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, toolId: "t-ok", toolOutput: "ok\nok\n", toolSuccess: true)
        ))
        XCTAssertEqual(state.messages.last?.tools.first(where: { $0.id == "t-ok" })?.output, "ok\nok\n")

        // 4. 64 KiB cap on tool output (including multi-byte UTF-8)
        let bigChunk = String(repeating: "日志输出0123456789\n", count: 4000) // > 90 KiB UTF-8
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t-big", toolName: "shell", toolOutput: bigChunk)
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolUpdate, toolId: "t-big", toolOutput: "TAIL_MARKER")
        ))
        let bigOut = state.messages.last?.tools.first(where: { $0.id == "t-big" })?.output ?? ""
        XCTAssertLessThanOrEqual(bigOut.utf8.count, AgentStreamReducer.maxToolOutputBytes)
        XCTAssertTrue(bigOut.hasSuffix("TAIL_MARKER"))

        let hugeThinking = String(repeating: "思考过程ABCD", count: 12000)
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindThinkingDelta, text: hugeThinking)
        ))
        XCTAssertLessThanOrEqual(state.messages.last?.thinking.utf8.count ?? 0, AgentStreamReducer.maxThinkingBytes)

        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, exitCode: 0)
        ))

        // 5. Switching agents clears stale messages while detached runs capture original agentName; prepareForReconnect keeps chat/agent
        XCTAssertEqual(state.messages.first(where: { $0.runId == "r-live" && $0.role == .assistant })?.agentName, "Claude Code")
        state = AgentStreamReducer.selectAgent(state: state, agentId: "codex")
        XCTAssertTrue(state.messages.isEmpty)
        state = AgentStreamReducer.appendUserPrompt(state: state, runId: "r-codex", prompt: "Second task")
        let secondAssistant = state.messages.first(where: { $0.runId == "r-codex" && $0.role == .assistant })
        XCTAssertEqual(secondAssistant?.agentName, "OpenAI Codex")

        let reconnected = AgentStreamReducer.prepareForReconnect(state: state)
        XCTAssertEqual(reconnected.messages.count, state.messages.count)
        XCTAssertEqual(reconnected.selectedAgentId, "codex")
        XCTAssertEqual(reconnected.activeRunId, "r-codex")
        XCTAssertFalse(reconnected.discardedRunIds.contains("r-codex"))
        XCTAssertEqual(reconnected.messages.last?.statusText, AgentStreamReducer.reconnectingBackgroundStatusText)

        // 6. kindError adds runId to discardedRunIds so trailing turn_done after New Chat never creates ghost messages
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-codex",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindError, error: "CLI crashed")
        ))
        XCTAssertTrue(state.discardedRunIds.contains("r-codex"))
        XCTAssertNil(state.activeRunId)
        state = AgentStreamReducer.startNewConversation(state: state)
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "r-codex",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "ghost-conv", exitCode: 1)
        ))
        XCTAssertTrue(state.messages.isEmpty)
        XCTAssertEqual(state.conversationId, "")

        // 7. pty_ready clears both ptyError and errorBanner; switching PTY-only -> Chat-only clears pty* state; add_root auto-selects root
        state = AgentStreamReducer.selectAgent(state: state, agentId: "ptyonly")
        XCTAssertEqual(state.interactionMode, .pty)
        state.ptyError = "open failed"
        state.errorBanner = "open failed"
        state.ptyTitle = "old-shell"
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typePtyReady, conversationId: "p1"))
        XCTAssertTrue(state.ptyReady)
        XCTAssertNil(state.ptyError)
        XCTAssertNil(state.errorBanner)

        state = AgentStreamReducer.selectAgent(state: state, agentId: "chatonly")
        XCTAssertEqual(state.interactionMode, .chat)
        XCTAssertFalse(state.ptyReady)
        XCTAssertEqual(state.ptyTitle, "")
        XCTAssertTrue(state.ptyLines.isEmpty)
        XCTAssertNil(state.ptyError)

        state.addingRootPath = "/new-repo"
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeCatalog,
            catalog: AgentCatalog(
                agents: [AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true)],
                allowedRoots: ["/workspace", "/new-repo"],
                defaultAgentId: "claude",
                defaultCwd: "/workspace"
            )
        ))
        XCTAssertEqual(state.selectedCwd, "/new-repo")
        XCTAssertNil(state.addingRootPath)

        // 8. TerminalScreen.clear() preserves alt-screen & OSC title; reset() performs full teardown
        let screen = TerminalScreen(cols: 40, rows: 10)
        screen.write(Data("\u{1B}]2;claude-pty\u{07}hello".utf8))
        XCTAssertEqual(screen.snapshot().title, "claude-pty")
        screen.clear()
        XCTAssertEqual(screen.snapshot().title, "claude-pty")
        XCTAssertEqual(screen.snapshot().lines.joined().trimmingCharacters(in: .whitespaces), "")
        screen.reset()
        XCTAssertEqual(screen.snapshot().title, "")

        // 9. SignalErrorFormatter localizes AI Agent & Remote Shell host rejections
        XCTAssertTrue(SignalErrorFormatter.format("Remote Agent CLI mode is not enabled on this device.").contains("AI Agent"))
        XCTAssertTrue(SignalErrorFormatter.format("External guest access to Agent CLI is disabled on this device.").contains("外部访客"))
        XCTAssertTrue(SignalErrorFormatter.format("No enabled and available Agent CLIs on this device.").contains("白名单"))
        XCTAssertTrue(SignalErrorFormatter.format("Agent CLI policy could not be loaded on this device.").contains("策略配置"))
        XCTAssertTrue(SignalErrorFormatter.format("Remote Shell mode is not enabled on this device.").contains("Shell"))
        XCTAssertTrue(SignalErrorFormatter.format("External guest access to Remote Shell is disabled on this device.").contains("Shell"))
    }

    func testRemoteShellWireContractAndHelpers() throws {
        // 1. SessionKind + Permissions.shellOnly + SessionAcceptPayload.isShellSession
        XCTAssertEqual(SessionKind.normalize("shell"), .shell)
        XCTAssertEqual(SessionKind.normalize("SHELL"), .shell)
        XCTAssertEqual(SessionKind.normalize("agent"), .agent)
        XCTAssertEqual(SessionKind.normalize("unknown"), .desktop)

        let shellPerms = Permissions.shellOnly()
        XCTAssertFalse(shellPerms.screen)
        XCTAssertFalse(shellPerms.mouse)
        XCTAssertFalse(shellPerms.keyboard)
        XCTAssertTrue(shellPerms.clipboard)
        XCTAssertFalse(shellPerms.clipboardFiles)
        XCTAssertFalse(shellPerms.files)
        XCTAssertFalse(shellPerms.audioSystem)
        XCTAssertFalse(shellPerms.audioMic)
        XCTAssertTrue(shellPerms.terminal)
        XCTAssertFalse(shellPerms.agentCLI)

        let shellAccept = SessionAcceptPayload(accepted: true, sessionKind: Wire.sessionKindShell)
        XCTAssertTrue(shellAccept.isShellSession)
        XCTAssertFalse(shellAccept.isAgentSession)
        let desktopAccept = SessionAcceptPayload(accepted: true, sessionKind: nil)
        XCTAssertFalse(desktopAccept.isShellSession)

        // 2. ShellProfile + extended TerminalMessage JSON wire round-trip & backward compatibility
        let shellsMsg = TerminalMessage(
            type: Wire.terminalMsgShells,
            requestId: "req-1",
            shellId: "pwsh",
            defaultShell: "pwsh",
            shells: [
                ShellProfile(id: "pwsh", name: "PowerShell 7", path: "C:\\Program Files\\PowerShell\\7\\pwsh.exe", isDefault: true),
                ShellProfile(id: "cmd", name: "Command Prompt", path: "C:\\Windows\\System32\\cmd.exe", isDefault: false)
            ],
            canManageShells: true,
            errorCode: nil
        )
        let encoded = try JSONEncoder().encode(shellsMsg)
        let jsonObj = try XCTUnwrap(try JSONSerialization.jsonObject(with: encoded) as? [String: Any])
        XCTAssertEqual(jsonObj["type"] as? String, "shells")
        XCTAssertEqual(jsonObj["request_id"] as? String, "req-1")
        XCTAssertEqual(jsonObj["shell_id"] as? String, "pwsh")
        XCTAssertEqual(jsonObj["default_shell"] as? String, "pwsh")
        XCTAssertEqual(jsonObj["can_manage_shells"] as? Bool, true)
        let decoded = try JSONDecoder().decode(TerminalMessage.self, from: encoded)
        XCTAssertEqual(decoded.shells?.count, 2)
        XCTAssertEqual(decoded.shells?.first?.isDefault, true)

        let legacyJson = Data("{\"type\":\"ready\",\"shell\":\"/bin/zsh\",\"cols\":80,\"rows\":24}".utf8)
        let decodedLegacy = try JSONDecoder().decode(TerminalMessage.self, from: legacyJson)
        XCTAssertEqual(decodedLegacy.type, TerminalMessage.typeReady)
        XCTAssertEqual(decodedLegacy.shell, "/bin/zsh")
        XCTAssertNil(decodedLegacy.requestId)
        XCTAssertNil(decodedLegacy.shells)

        // 3. Stale request_id filtering & display helpers
        XCTAssertTrue(TerminalFramePolicy.shouldAcceptFrame(messageRequestId: "req-2", activeRequestId: "req-2"))
        XCTAssertFalse(TerminalFramePolicy.shouldAcceptFrame(messageRequestId: "req-1", activeRequestId: "req-2"))
        XCTAssertTrue(TerminalFramePolicy.shouldAcceptFrame(messageRequestId: "", activeRequestId: "req-2"))
        XCTAssertTrue(TerminalFramePolicy.shouldAcceptFrame(messageRequestId: nil, activeRequestId: "req-2"))

        XCTAssertEqual(
            TerminalFramePolicy.displayShellName(shells: shellsMsg.shells ?? [], shellId: "pwsh", defaultShell: "cmd", fallbackShell: "/bin/sh"),
            "PowerShell 7"
        )
        XCTAssertEqual(
            TerminalFramePolicy.effectiveDefaultShellId(shells: shellsMsg.shells ?? [], defaultShell: ""),
            "pwsh"
        )

        // 4. Ctrl latching input encoder & localized terminal errors
        XCTAssertEqual(TerminalInputHelper.encodeCtrlText("c"), Data([0x03]))
        XCTAssertEqual(TerminalInputHelper.encodeCtrlText("Z"), Data([0x1A]))
        XCTAssertEqual(TerminalInputHelper.encodeCtrlText("["), Data([0x1B]))
        XCTAssertNil(TerminalInputHelper.encodeCtrlText("ab"))
        XCTAssertNil(TerminalInputHelper.encodeCtrlText("中"))

        XCTAssertTrue(TerminalErrorText.localized(code: "shell_not_available", fallback: nil).contains("Shell"))
        XCTAssertTrue(TerminalErrorText.localized(code: "forbidden", fallback: nil).contains("权限"))
        XCTAssertEqual(TerminalErrorText.localized(code: "unknown_code", fallback: "raw err"), "raw err")
    }

    func testAgentCliCRv2RegressionsAndVTWidthHandling() {
        // 1.1: applyCatalog clears conversationId when agent or normalized cwd changes
        let catA = AgentCatalog(
            agents: [
                AgentDescriptor(id: "claude", name: "Claude", available: true, supportsStream: true, supportsPty: true),
                AgentDescriptor(id: "codex", name: "Codex", available: true, supportsStream: true, supportsPty: true)
            ],
            allowedRoots: ["/work/a", "/work/b"],
            defaultAgentId: "claude",
            defaultCwd: "/work/a",
            recentSessions: [AgentHistoryItem(agentId: "claude", cwd: "/work/a", conversationId: "conv-1", title: "Old", updatedAt: 100)]
        )
        var state = AgentStreamReducer.reduce(state: AgentSessionState(), message: AgentMessage(type: AgentMessage.typeCatalog, catalog: catA))
        state.conversationId = "conv-1"
        state.selectedCwd = "/work/a"
        // Same agent & same cwd -> conversationId preserved
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: catA))
        XCTAssertEqual(state.conversationId, "conv-1")
        // Root revoked -> cwd falls back to /work/b -> conversationId cleared; recentSessions=[] replaces old list (1.6)
        let catB = AgentCatalog(
            agents: catA.agents,
            allowedRoots: ["/work/b"],
            defaultAgentId: "claude",
            defaultCwd: "/work/b",
            recentSessions: []
        )
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: catB))
        XCTAssertEqual(state.selectedCwd, "/work/b")
        XCTAssertEqual(state.conversationId, "")
        XCTAssertTrue(state.recentSessions.isEmpty)

        // 1.2 & 1.3: Symlink-resolved add_root match + dirsByPath invalidation
        state.dirsByPath[AgentPathHelper.normalizedKey("/work/b")] = [AgentDirEntry(name: "sub", path: "/work/b/sub")]
        state.addingRootPath = "/var/link-repo"
        let catSym = AgentCatalog(
            agents: catA.agents,
            allowedRoots: ["/work/b", "/private/var/link-repo"],
            defaultAgentId: "claude",
            defaultCwd: "/work/b"
        )
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: catSym))
        XCTAssertEqual(state.selectedCwd, "/private/var/link-repo")
        XCTAssertTrue(state.dirsByPath.isEmpty)

        // 1.4: Out-of-order dirs and stale list_dirs error dropped
        state = AgentStreamReducer.beginListDirs(state: state, cwd: "/private/var/link-repo", requestId: "dir-1")
        state = AgentStreamReducer.beginListDirs(state: state, cwd: "/private/var/link-repo/sub", requestId: "dir-2")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeDirs,
            requestId: "dir-1",
            cwd: "/private/var/link-repo",
            dirs: [AgentDirEntry(name: "stale", path: "/private/var/link-repo/stale")]
        ))
        XCTAssertTrue(state.dirsByPath.isEmpty)
        XCTAssertTrue(state.isLoadingDirs)
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeError,
            requestId: "dir-1",
            error: "stale dir error"
        ))
        XCTAssertNil(state.errorBanner)
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeDirs,
            requestId: "dir-2",
            cwd: "/private/var/link-repo/sub",
            dirs: [AgentDirEntry(name: "fresh", path: "/private/var/link-repo/sub/fresh")]
        ))
        XCTAssertFalse(state.isLoadingDirs)
        XCTAssertEqual(state.currentDirEntries.first?.name, "fresh")

        // 1.5: Windows & POSIX path normalization
        XCTAssertTrue(AgentPathHelper.pathsEqual("C:\\Users\\Dev\\Repo\\", "c:/users/dev/repo"))
        XCTAssertTrue(AgentPathHelper.pathsEqual("\\\\?\\C:\\Work\\App", "C:/work/app/"))
        XCTAssertTrue(AgentPathHelper.pathsEqual("\\\\SERVER\\Share\\Dir\\", "//server/share/dir"))
        XCTAssertFalse(AgentPathHelper.pathsEqual("/Users/Alice/Repo", "/Users/alice/Repo"))

        // 2.2: Strict runId guard + no ghost bubble when activeRunId == nil + bounded discardedRunIds (cap 32)
        state = AgentStreamReducer.startNewConversation(state: state)
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent,
            runId: "orphan-run",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "ghost")
        ))
        XCTAssertTrue(state.messages.isEmpty)

        state = AgentStreamReducer.appendUserPrompt(state: state, runId: "run-active", prompt: "Hi")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent,
            runId: "run-other",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "wrong run")
        ))
        XCTAssertEqual(state.messages.last?.text, "")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent,
            runId: "run-active",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "c-done", exitCode: 0)
        ))
        XCTAssertTrue(state.discardedRunIds.contains("run-active"))
        for i in 0..<40 {
            state = AgentStreamReducer.appendUserPrompt(state: state, runId: "cap-\(i)", prompt: "p")
            state = AgentStreamReducer.startNewConversation(state: state)
        }
        XCTAssertLessThanOrEqual(state.discardedRunIds.count, 32)

        // 2.4: Localized error codes cover all 20 host error codes
        let allCodes = [
            "disabled", "forbidden", "frame_too_large", "conversation_not_allowed", "pty_input_backpressure",
            "no_allowed_roots", "workspace_not_allowed", "agent_not_allowed", "stream_not_supported",
            "pty_not_supported", "run_already_active", "pty_not_active", "no_active_console_user",
            "too_many_requests", "invalid_workspace", "policy_error", "agent_not_enabled",
            "invalid_message", "pty_resize_failed", "invalid_pty_input"
        ]
        for code in allCodes {
            let text = AgentErrorText.localized(code: code, fallback: "RAW_FALLBACK")
            XCTAssertNotEqual(text, "RAW_FALLBACK", "Expected localized string for \(code)")
            XCTAssertFalse(text.isEmpty)
        }

        // 3.1: Alt-screen clear preserves scrollback & alt-screen; CSI L / CSI M resets cursorCol to 0
        let vt = TerminalScreen(cols: 20, rows: 6)
        vt.write(Data("line1\r\nline2\r\nline3\r\nline4\r\nline5\r\nline6\r\nline7\r\nline8".utf8))
        vt.write(Data("\u{1B}[?1049halt-content".utf8))
        vt.clear()
        XCTAssertTrue(vt.snapshot().inAltScreen)
        vt.write(Data("\u{1B}[?1049l".utf8))
        XCTAssertFalse(vt.snapshot().inAltScreen)
        XCTAssertTrue(vt.snapshot().lines.contains("line1"))

        vt.reset()
        vt.write(Data("abcde\u{1B}[1L".utf8))
        XCTAssertEqual(vt.snapshot().cursorCol, 0)
        vt.write(Data("xyz\u{1B}[1M".utf8))
        XCTAssertEqual(vt.snapshot().cursorCol, 0)

        // 3.2: East Asian Wide CJK & combining marks
        XCTAssertEqual(TerminalScreen.scalarDisplayWidth("中".unicodeScalars.first!), 2)
        XCTAssertEqual(TerminalScreen.scalarDisplayWidth("A".unicodeScalars.first!), 1)
        XCTAssertEqual(TerminalScreen.scalarDisplayWidth("\u{0301}".unicodeScalars.first!), 0)
        let cjkVt = TerminalScreen(cols: 24, rows: 6)
        cjkVt.write(Data("你好A".utf8))
        let cjkSnap = cjkVt.snapshot()
        XCTAssertEqual(cjkSnap.lines.first, "你好A")
        XCTAssertEqual(cjkSnap.cursorCol, 5)
        // Combining accent does not advance cursor beyond base char
        let combVt = TerminalScreen(cols: 24, rows: 6)
        combVt.write(Data("e\u{0301}x".utf8))
        XCTAssertEqual(combVt.snapshot().cursorCol, 2)
        // Resize clipping wide glyph at right edge (col 19 + continuation at col 20 -> resize to 20) replaces orphan half with space
        let clipVt = TerminalScreen(cols: 24, rows: 6)
        let prefix19 = String(repeating: "a", count: 19)
        clipVt.write(Data((prefix19 + "你").utf8))
        XCTAssertEqual(clipVt.snapshot().lines.first, prefix19 + "你")
        clipVt.resize(cols: 20, rows: 6)
        XCTAssertEqual(clipVt.snapshot().lines.first, prefix19)

        // 4.3: Background foreground reconnect checks agent/shell data channel readiness
        XCTAssertTrue(SessionBackgroundPolicy.isPeerConnectedForForeground(
            peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false,
            shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false
        ))
        XCTAssertFalse(SessionBackgroundPolicy.isPeerConnectedForForeground(
            peerConnected: true, iceConnected: true, agentMode: true, agentChannelPresent: true, agentChannelOpen: false,
            shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false
        ))
        XCTAssertTrue(SessionBackgroundPolicy.isPeerConnectedForForeground(
            peerConnected: true, iceConnected: true, agentMode: true, agentChannelPresent: true, agentChannelOpen: true,
            shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false
        ))
        XCTAssertFalse(SessionBackgroundPolicy.isPeerConnectedForForeground(
            peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false,
            shellOrHeadlessMode: true, terminalChannelPresent: true, terminalChannelOpen: false
        ))
        XCTAssertTrue(SessionBackgroundPolicy.isPeerConnectedForForeground(
            peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false,
            shellOrHeadlessMode: true, terminalChannelPresent: true, terminalChannelOpen: true
        ))

        // 4.4: GuestSession reuse validity
        let now: Int64 = 1_700_000_000
        let validGuest = GuestSession(
            deviceId: "guest-1",
            token: "tok",
            target: Device(id: "dev-1", name: "Host", platform: "darwin"),
            code: "123456789",
            expiresAt: now + 300,
            allowUnattended: true
        )
        XCTAssertTrue(validGuest.isValid(forCode: "123-456-789", nowSeconds: now))
        XCTAssertFalse(validGuest.isValid(forCode: "999999999", nowSeconds: now))
        XCTAssertFalse(validGuest.isValid(forCode: "123456789", nowSeconds: now + 295))
    }

    func testFileTransferSessionKindWireProtocolAndBreadcrumbs() throws {
        XCTAssertEqual(SessionKind.normalize("files"), .files)
        XCTAssertEqual(SessionKind.normalize(" FILES "), .files)
        XCTAssertEqual(Wire.sessionKindFiles, "files")
        XCTAssertEqual(Wire.capabilityFiles, "files")
        XCTAssertEqual(Wire.controlFilesMode, "files.mode")
        XCTAssertEqual(DataChannelLabels.fs, "fs")

        let perms = Permissions.filesOnly()
        XCTAssertTrue(perms.files)
        XCTAssertFalse(perms.screen)
        XCTAssertFalse(perms.mouse)
        XCTAssertFalse(perms.keyboard)
        XCTAssertFalse(perms.clipboard)
        XCTAssertFalse(perms.clipboardFiles)
        XCTAssertFalse(perms.audioSystem)
        XCTAssertFalse(perms.audioMic)
        XCTAssertFalse(perms.terminal)
        XCTAssertFalse(perms.agentCLI)

        XCTAssertTrue(SessionAcceptPayload(accepted: true, sessionKind: "files").isFilesSession)
        XCTAssertFalse(SessionAcceptPayload(accepted: true, sessionKind: "desktop").isFilesSession)

        // FSMessage JSON round-trip with Go omitempty compatibility
        let hello = FSMessage(
            type: FSMessageType.hello,
            requestId: "req-1",
            ok: true,
            platform: "windows",
            deviceName: "Office-PC",
            separator: "\\",
            homeDir: "C:\\Users\\Alice",
            downloadDir: "C:\\Users\\Alice\\Downloads",
            roots: [
                FSRoot(id: "all_disks", label: "All Disks", path: "", kind: "all"),
                FSRoot(id: "drive_e", label: "E:\\", path: "E:\\", kind: "drive", totalBytes: 1_000_000, freeBytes: 500_000),
            ]
        )
        let encodedHello = try Wire.encoder.encode(hello)
        let decodedHello = try Wire.decoder.decode(FSMessage.self, from: encodedHello)
        XCTAssertEqual(decodedHello, hello)
        XCTAssertTrue(decodedHello.isOK)

        let minimalEntry = try Wire.decoder.decode(
            FSEntry.self,
            from: Data(#"{"name":"doc.pdf","path":"/doc.pdf","is_dir":false,"size":100,"mod_time":1700000000}"#.utf8)
        )
        XCTAssertFalse(minimalEntry.hidden)
        XCTAssertFalse(minimalEntry.readOnly)
        XCTAssertEqual(minimalEntry.size, 100)

        let ack = try Wire.decoder.decode(
            FSMessage.self,
            from: Data(#"{"type":"download_ack","transfer_id":"tid-42","ok":true,"file_count":2,"total_bytes":2048,"empty_dirs":["sub/empty"]}"#.utf8)
        )
        XCTAssertTrue(ack.isOK)
        XCTAssertEqual(ack.transferId, "tid-42")
        XCTAssertEqual(ack.fileCount, 2)
        XCTAssertEqual(ack.totalBytes, 2048)
        XCTAssertEqual(ack.emptyDirs, ["sub/empty"])

        // Binary "files" frames round-trip with dest_dir, rel_path, transfer_id
        let fileId = "0123456789abcdef0123456789abcdef"
        let sha = String(repeating: "f", count: 64)
        let manifest = FileTransferManifest(
            id: fileId,
            name: "archive.zip",
            size: 4096,
            sha256: sha,
            modified: "2026-12-06T14:00:00Z",
            destDir: "E:\\Desktop",
            relPath: "pkg/archive.zip",
            transferId: "tid-42"
        )
        let manifestFrame = try FileTransferWire.encodeManifest(manifest)
        XCTAssertEqual(manifestFrame.first, FileTransferWire.frameManifest)
        if case .manifest(let decodedManifest) = try FileTransferWire.decodeFrame(manifestFrame) {
            XCTAssertEqual(decodedManifest, manifest)
        } else {
            XCTFail("Expected decoded manifest frame")
        }

        let payload = Data("hello world".utf8)
        let chunkFrame = try FileTransferWire.encodeChunk(id: fileId, offset: 120_000, payload: payload)
        XCTAssertEqual(chunkFrame.count, FileTransferWire.chunkHeaderSize + payload.count)
        if case .chunk(let cid, let offset, let decodedPayload) = try FileTransferWire.decodeFrame(chunkFrame) {
            XCTAssertEqual(cid, fileId)
            XCTAssertEqual(offset, 120_000)
            XCTAssertEqual(decodedPayload, payload)
        } else {
            XCTFail("Expected decoded chunk frame")
        }

        // Chunked list reassembly out-of-order
        var assembler = FSListAssembler()
        let e0 = FSEntry(name: "0.txt", path: "/0.txt")
        let e1 = FSEntry(name: "1.txt", path: "/1.txt")
        let e2 = FSEntry(name: "2.txt", path: "/2.txt")
        XCTAssertNil(assembler.add(FSMessage(type: FSMessageType.list, requestId: "req-chunk", entries: [e2], chunkIdx: 2, chunkCnt: 3)))
        XCTAssertNil(assembler.add(FSMessage(type: FSMessageType.list, requestId: "req-chunk", entries: [e0], chunkIdx: 0, chunkCnt: 3)))
        XCTAssertEqual(
            assembler.add(FSMessage(type: FSMessageType.list, requestId: "req-chunk", entries: [e1], chunkIdx: 1, chunkCnt: 3)),
            [e0, e1, e2]
        )

        // Windows & POSIX breadcrumbs
        let win = FSPathHelper.buildBreadcrumbs(path: "E:\\Desktop\\Reports", separator: "\\", allLabel: "All")
        XCTAssertEqual(win.map(\.label), ["All", "E:", "Desktop", "Reports"])
        XCTAssertEqual(win.map(\.path), ["", "E:\\", "E:\\Desktop", "E:\\Desktop\\Reports"])

        let unc = FSPathHelper.buildBreadcrumbs(path: "\\\\srv\\share\\dir", separator: "\\", allLabel: "All")
        XCTAssertEqual(unc.map(\.label), ["All", "\\\\srv\\share", "dir"])
        XCTAssertEqual(unc.map(\.path), ["", "\\\\srv\\share", "\\\\srv\\share\\dir"])

        let posix = FSPathHelper.buildBreadcrumbs(path: "/Users/foo/Desktop", separator: "/", allLabel: "All")
        XCTAssertEqual(posix.map(\.label), ["All", "Users", "foo", "Desktop"])
        XCTAssertEqual(posix.map(\.path), ["", "/Users", "/Users/foo", "/Users/foo/Desktop"])
    }

    func testPortForwardWireConstantsAndPermissionsOmitEmpty() throws {
        XCTAssertEqual(Wire.sessionKindPortForward, "port_forward")
        XCTAssertEqual(Wire.capabilityPortForward, "port_forward")
        XCTAssertEqual(DataChannelLabels.portForward, "port-forward")
        XCTAssertEqual(ControlMessageType.portForwardMode, "port_forward.mode")

        let omitted = try Wire.decoder.decode(Permissions.self, from: Data(#"{"screen":true,"mouse":true}"#.utf8))
        XCTAssertFalse(omitted.portForward)

        let explicit = try Wire.decoder.decode(Permissions.self, from: Data(#"{"port_forward":true}"#.utf8))
        XCTAssertTrue(explicit.portForward)

        let pfOnly = Permissions.portForwardOnly()
        XCTAssertTrue(pfOnly.portForward)
        XCTAssertFalse(pfOnly.screen)
        XCTAssertFalse(pfOnly.files)
    }

    func testFileTransferSafetyQueueAndBackgroundPolicy() {
        // Traversal & unsafe path rejection
        XCTAssertEqual(FileTransferSafety.safeRelPath("folder/sub/file.txt"), "folder/sub/file.txt")
        for unsafe in ["", "../etc/passwd", "a/../b", "/abs/path", "trailing/", "win\\slash", "C:drive", "a/b:c", "a//b", "."] {
            XCTAssertNil(FileTransferSafety.safeRelPath(unsafe), "Expected rejection for \(unsafe)")
        }
        XCTAssertNil(FileTransferSafety.safeRelPath((1...17).map { "d\($0)" }.joined(separator: "/")))
        XCTAssertNotNil(FileTransferSafety.safeRelPath((1...16).map { "d\($0)" }.joined(separator: "/")))

        let container = URL(fileURLWithPath: "/tmp/deskpeer-sandbox", isDirectory: true)
        XCTAssertTrue(FileTransferSafety.isPathInsideContainer(container.appendingPathComponent("a/b.txt"), container: container))
        XCTAssertFalse(FileTransferSafety.isPathInsideContainer(container.appendingPathComponent("../escape.txt"), container: container))

        // Transfer queue transitions
        var queue = FileTransferQueueState()
        queue.enqueue(FileTransferJob(id: "t1", direction: .download, title: "bundle", fileCount: 2, status: .queued))
        XCTAssertEqual(queue.activeCount, 1)
        queue.markDownloadAck(transferId: "t1", fileCount: 2, totalBytes: 1000, ok: true, error: nil)
        XCTAssertEqual(queue.jobs[0].status, .running)
        queue.updateProgress(transferId: "t1", transferredBytes: 400, currentFileName: "a.bin")
        XCTAssertEqual(queue.jobs[0].progress, 0.4, accuracy: 0.001)
        queue.markFileCompleted(transferId: "t1", completedBytesTotal: 400)
        XCTAssertEqual(queue.jobs[0].status, .running)
        queue.markFileCompleted(transferId: "t1", completedBytesTotal: 1000)
        XCTAssertEqual(queue.jobs[0].status, .completed)
        XCTAssertEqual(queue.activeCount, 0)

        queue.enqueue(FileTransferJob(id: "t-empty", direction: .download, title: "empty", fileCount: 0, status: .queued))
        queue.markDownloadAck(transferId: "t-empty", fileCount: 0, totalBytes: 0, ok: true, error: nil)
        XCTAssertEqual(queue.jobs.first(where: { $0.id == "t-empty" })?.status, .completed)

        // Out-of-order cross-channel race: file completes on "files" before "download_ack" arrives on "fs"
        queue.enqueue(FileTransferJob(id: "t-ooo", direction: .download, title: "folder", fileCount: 0, status: .queued))
        queue.markFileCompleted(transferId: "t-ooo", completedBytesTotal: 256)
        XCTAssertNotEqual(queue.jobs.first(where: { $0.id == "t-ooo" })?.status, .completed)
        queue.markDownloadAck(transferId: "t-ooo", fileCount: 1, totalBytes: 256, ok: true, error: nil)
        XCTAssertEqual(queue.jobs.first(where: { $0.id == "t-ooo" })?.status, .completed)

        queue.enqueue(FileTransferJob(id: "t-cancel", direction: .upload, title: "big.mov", fileCount: 1, totalBytes: 5000, status: .running))
        queue.markCanceled(transferId: "t-cancel")
        queue.updateProgress(transferId: "t-cancel", transferredBytes: 3000)
        XCTAssertEqual(queue.jobs.first(where: { $0.id == "t-cancel" })?.status, .canceled)

        queue.enqueue(FileTransferJob(id: "t-active", direction: .upload, title: "active.zip", fileCount: 1, totalBytes: 100, status: .running))
        queue.clearCompleted()
        XCTAssertEqual(queue.jobs.map(\.id), ["t-active"])

        // Background policy for .files mode
        XCTAssertFalse(SessionBackgroundPolicy.isPeerConnectedForForeground(
            peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false,
            shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false,
            filesMode: true, fsChannelPresent: true, fsChannelOpen: false, filesChannelPresent: true, filesChannelOpen: true
        ))
        XCTAssertFalse(SessionBackgroundPolicy.isPeerConnectedForForeground(
            peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false,
            shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false,
            filesMode: true, fsChannelPresent: true, fsChannelOpen: true, filesChannelPresent: true, filesChannelOpen: false
        ))
        XCTAssertTrue(SessionBackgroundPolicy.isPeerConnectedForForeground(
            peerConnected: true, iceConnected: true, agentMode: false, agentChannelPresent: false, agentChannelOpen: false,
            shellOrHeadlessMode: false, terminalChannelPresent: false, terminalChannelOpen: false,
            filesMode: true, fsChannelPresent: true, fsChannelOpen: true, filesChannelPresent: true, filesChannelOpen: true
        ))
    }

    func testCRv3SecurityQueueTerminalAndAgentRegressions() {
        // 1. Strict 32-char hex file ID validation rejects path traversal
        XCTAssertTrue(FileTransferSafety.isValidFileId("0123456789abcdef0123456789abcdef"))
        XCTAssertTrue(FileTransferSafety.isValidFileId("0123456789ABCDEF0123456789ABCDEF"))
        XCTAssertFalse(FileTransferSafety.isValidFileId("../../../../etc/passwd0123456789"))
        XCTAssertFalse(FileTransferSafety.isValidFileId("0123456789abcdef/123456789abcdef"))
        XCTAssertFalse(FileTransferSafety.isValidFileId("0123456789abcdefg123456789abcdef"))
        XCTAssertFalse(FileTransferSafety.isValidFileId("0123456789abcdef"))

        // 2. FSListAssembler rejects chunkCnt > 4096 and out-of-range chunkIdx
        var assembler = FSListAssembler()
        XCTAssertNil(assembler.add(FSMessage(
            type: FSMessageType.list,
            requestId: "req-dos",
            entries: [FSEntry(name: "x", path: "/x")],
            chunkIdx: 0,
            chunkCnt: FSListAssembler.maxChunkCount + 1
        )))
        XCTAssertNil(assembler.add(FSMessage(
            type: FSMessageType.list,
            requestId: "req-bad",
            entries: [FSEntry(name: "x", path: "/x")],
            chunkIdx: 4,
            chunkCnt: 4
        )))

        // 3. Late download_ack(ok: false) & failAllActive
        var queue = FileTransferQueueState()
        queue.enqueue(FileTransferJob(id: "dl-1", direction: .download, title: "dir", fileCount: 2, status: .queued))
        queue.markDownloadAck(transferId: "dl-1", fileCount: 2, totalBytes: 2048, ok: true, error: nil)
        XCTAssertEqual(queue.jobs.first(where: { $0.id == "dl-1" })?.status, .running)
        queue.markDownloadAck(transferId: "dl-1", fileCount: 2, totalBytes: 2048, ok: false, error: "io_error")
        XCTAssertEqual(queue.jobs.first(where: { $0.id == "dl-1" })?.status, .failed)

        queue.enqueue(FileTransferJob(id: "up-1", direction: .upload, title: "a.bin", fileCount: 1, totalBytes: 100, status: .running))
        queue.enqueue(FileTransferJob(id: "done-1", direction: .upload, title: "b.bin", fileCount: 1, totalBytes: 100, status: .completed))
        queue.failAllActive(error: FileManagerErrorText.channelClosed)
        XCTAssertEqual(queue.jobs.first(where: { $0.id == "up-1" })?.status, .failed)
        XCTAssertEqual(queue.jobs.first(where: { $0.id == "done-1" })?.status, .completed)

        // 4. Ctrl+Space encodes NUL
        XCTAssertEqual(TerminalInputHelper.encodeCtrlText(" "), Data([0x00]))
        XCTAssertNil(TerminalInputHelper.encodeCtrlText("  "))

        // 5. AgentStreamReducer ptyReady clearing & addingRootPath preservation
        var state = AgentStreamReducer.reduce(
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
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typePtyReady, conversationId: "c1"))
        XCTAssertTrue(state.ptyReady)
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typeError, error: "busy", errorCode: "pty_input_backpressure"))
        XCTAssertTrue(state.ptyReady)
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typeError, error: "revoked", errorCode: "no_allowed_roots"))
        XCTAssertFalse(state.ptyReady)
        XCTAssertNotNil(state.ptyError)

        state = AgentStreamReducer.beginAddRoot(state: state, cwd: "/extra/new-repo", requestId: "req-add-1")
        state = AgentStreamReducer.reduce(
            state: state,
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                requestId: "req-other",
                catalog: AgentCatalog(agents: state.agents, allowedRoots: ["/work"], defaultAgentId: "claude", defaultCwd: "/work")
            )
        )
        XCTAssertEqual(state.addingRootPath, "/extra/new-repo")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typeError, requestId: "req-add-1", error: "denied"))
        XCTAssertNil(state.addingRootPath)
        XCTAssertNil(state.pendingAddRootRequestId)

        // 6. SignalErrorFormatter, TerminalErrorText & RemoteSessionPolicy localizations
        XCTAssertTrue(SignalErrorFormatter.format("Remote shell terminal is disabled on this device.").contains("远程 Shell"))
        XCTAssertTrue(SignalErrorFormatter.format("Remote shell terminal is not supported on this operating system.").contains("操作系统"))
        XCTAssertTrue(TerminalErrorText.localized(code: "terminal_unsupported", fallback: nil).contains("操作系统"))
        XCTAssertTrue(TerminalErrorText.localized(code: "policy_error", fallback: nil).contains("策略配置"))
        XCTAssertTrue(TerminalErrorText.localized(code: "terminal_not_active", fallback: nil).contains("尚未启动"))
        XCTAssertTrue(RemoteSessionPolicy.localizedRemoteError(code: Wire.errorCodeFileTransfer, message: "File transfer is disabled on this device.").contains("文件传输"))
        XCTAssertTrue(RemoteSessionPolicy.localizedRemoteError(code: Wire.errorCodeFileTransfer, message: "permission_denied").contains("文件传输"))
        XCTAssertTrue(RemoteSessionPolicy.localizedRemoteError(code: Wire.errorCodeFileTransfer, message: "").contains("文件"))
    }

    func testUpdateErrorGuideCoversAllCategoriesAndLocalization() {
        let customReleaseURL = URL(string: "https://github.com/Syngnat/deskpeer/releases/tag/v0.0.64")!

        // 1. Timeout (direct URLError, localized wrapped tag, raw deadline)
        let gTimeoutDirect = UpdateErrorGuide.classify(error: URLError(.timedOut), hasRelease: false)
        XCTAssertEqual(gTimeoutDirect.category, .timeout)
        XCTAssertFalse(gTimeoutDirect.canResume)
        XCTAssertEqual(gTimeoutDirect.steps.count, 2)
        XCTAssertTrue(gTimeoutDirect.technicalDetail.contains("[NSURLErrorDomain:-1001]"))
        XCTAssertEqual(gTimeoutDirect.manualDownloadURL, AppUpdateChecker.defaultReleasesURL)

        let gTimeoutWrapped = UpdateErrorGuide.classify(
            error: AppUpdateError.network("无法连接更新服务器：请求超时。 [NSURLErrorDomain:-1001]"),
            hasRelease: true,
            releaseURL: customReleaseURL
        )
        XCTAssertEqual(gTimeoutWrapped.category, .timeout)
        XCTAssertTrue(gTimeoutWrapped.canResume)
        XCTAssertEqual(gTimeoutWrapped.manualDownloadURL, customReleaseURL)
        XCTAssertTrue(gTimeoutWrapped.steps[0].contains("断点续传"))
        XCTAssertEqual(UpdateErrorGuide.classify(rawMessage: "context deadline exceeded").category, .timeout)

        // 2. Offline
        XCTAssertEqual(UpdateErrorGuide.classify(error: URLError(.notConnectedToInternet)).category, .offline)
        XCTAssertEqual(UpdateErrorGuide.classify(error: URLError(.dataNotAllowed)).category, .offline)
        XCTAssertEqual(UpdateErrorGuide.classify(rawMessage: "The Internet connection appears to be offline.").category, .offline)

        // 3. DNS
        XCTAssertEqual(UpdateErrorGuide.classify(error: URLError(.cannotFindHost)).category, .dns)
        XCTAssertEqual(UpdateErrorGuide.classify(error: URLError(.dnsLookupFailed)).category, .dns)
        XCTAssertEqual(UpdateErrorGuide.classify(rawMessage: "lookup api.github.com: no such host").category, .dns)

        // 4. TLS / Certificate
        XCTAssertEqual(UpdateErrorGuide.classify(error: URLError(.serverCertificateUntrusted)).category, .tlsCertificate)
        XCTAssertEqual(UpdateErrorGuide.classify(error: URLError(.secureConnectionFailed)).category, .tlsCertificate)
        XCTAssertEqual(UpdateErrorGuide.classify(rawMessage: "x509: certificate has expired").category, .tlsCertificate)

        // 5. Connection reset / interrupted
        let gReset = UpdateErrorGuide.classify(error: URLError(.networkConnectionLost), hasRelease: true)
        XCTAssertEqual(gReset.category, .connectionReset)
        XCTAssertTrue(gReset.canResume)
        let gInterrupted = UpdateErrorGuide.classify(rawMessage: CoreL10n.t("下载已中断，点击可断点续传。"), hasRelease: true)
        XCTAssertEqual(gInterrupted.category, .connectionReset)
        XCTAssertTrue(gInterrupted.canResume)
        let gCheckReset = UpdateErrorGuide.classify(rawMessage: "connection reset by peer", hasRelease: false)
        XCTAssertEqual(gCheckReset.category, .connectionReset)
        XCTAssertFalse(gCheckReset.canResume)

        // 6. HTTP 403 / 429 / 5xx & badServerResponse
        for msg in ["检查更新失败（HTTP 403）。", "检查更新失败（HTTP 429）。", "下载安装包失败（HTTP 502）。", "HTTP 503 Service Unavailable"] {
            XCTAssertEqual(UpdateErrorGuide.classify(rawMessage: msg).category, .httpRateLimitOrServer)
        }
        XCTAssertEqual(UpdateErrorGuide.classify(error: URLError(.badServerResponse)).category, .httpRateLimitOrServer)

        // 7. Integrity / checksum
        XCTAssertEqual(UpdateErrorGuide.classify(error: AppUpdateError.checksumMismatch).category, .integrity)
        XCTAssertEqual(UpdateErrorGuide.classify(error: AppUpdateError.noRelease).category, .integrity)
        XCTAssertEqual(UpdateErrorGuide.classify(rawMessage: CoreL10n.t("下载安装包失败（HTTP 206 Range 校验失败）。")).category, .integrity)
        XCTAssertEqual(UpdateErrorGuide.classify(rawMessage: "SHA-256 checksum mismatch").category, .integrity)

        // 8. Disk space / permission
        XCTAssertEqual(UpdateErrorGuide.classify(error: NSError(domain: NSCocoaErrorDomain, code: NSFileWriteOutOfSpaceError)).category, .diskSpaceOrPermission)
        XCTAssertEqual(UpdateErrorGuide.classify(error: NSError(domain: NSPOSIXErrorDomain, code: 28)).category, .diskSpaceOrPermission)
        XCTAssertEqual(UpdateErrorGuide.classify(rawMessage: "准备下载目录失败：No space left on device [NSPOSIXErrorDomain:28]").category, .diskSpaceOrPermission)

        // 9. Fallback / unknown + localization hook
        let gUnknownCheck = UpdateErrorGuide.classify(rawMessage: "unexpected glitch", hasRelease: false)
        let gUnknownDl = UpdateErrorGuide.classify(rawMessage: "unexpected glitch", hasRelease: true)
        XCTAssertEqual(gUnknownCheck.category, .unknown)
        XCTAssertEqual(gUnknownCheck.title, "检查更新失败")
        XCTAssertEqual(gUnknownDl.title, "下载更新安装包失败")
        XCTAssertEqual(gUnknownCheck.technicalDetail, "unexpected glitch")
        XCTAssertEqual(gUnknownCheck.steps.count, 2)

        defer { CoreL10n.reset() }
        CoreL10n.install { key in
            key == "连接 GitHub 超时" ? "Connection to GitHub timed out" : key
        }
        XCTAssertEqual(UpdateErrorGuide.classify(error: URLError(.timedOut)).title, "Connection to GitHub timed out")
    }

    func testUpdateProxyConfigNormalizationAndStorage() {
        let def = UpdateProxyConfig.default
        XCTAssertEqual(def.normalized().mode, UpdateProxyConfig.modeSystem)
        XCTAssertNil(def.connectionProxyDictionary())
        XCTAssertNil(def.validationError())

        let direct = UpdateProxyConfig(mode: UpdateProxyConfig.modeDirect)
        XCTAssertEqual(direct.connectionProxyDictionary()?.isEmpty, true)
        XCTAssertNil(direct.validationError())

        let pasted = UpdateProxyConfig(
            mode: "MANUAL",
            scheme: "http",
            address: "socks5h://alice:s3cr3t@127.0.0.1:1080/",
            username: "",
            password: ""
        ).normalized()
        XCTAssertEqual(pasted.mode, UpdateProxyConfig.modeManual)
        XCTAssertEqual(pasted.scheme, UpdateProxyConfig.schemeSOCKS5)
        XCTAssertEqual(pasted.address, "127.0.0.1:1080")
        XCTAssertEqual(pasted.username, "alice")
        XCTAssertEqual(pasted.password, "s3cr3t")
        XCTAssertNil(pasted.validationError())
        XCTAssertEqual(pasted.displaySummary(), "socks5://127.0.0.1:1080")
        XCTAssertFalse(pasted.displaySummary().contains("s3cr3t"))
        XCTAssertEqual(pasted.redactMessage("auth failed: s3cr3t"), "auth failed: ***")

        let socksDict = pasted.connectionProxyDictionary()
        XCTAssertEqual(socksDict?["SOCKSEnable"] as? Int, 1)
        XCTAssertEqual(socksDict?["SOCKSProxy"] as? String, "127.0.0.1")
        XCTAssertEqual(socksDict?["SOCKSPort"] as? Int, 1080)
        XCTAssertEqual(socksDict?["SOCKSUser"] as? String, "alice")
        XCTAssertEqual(socksDict?["SOCKSPassword"] as? String, "s3cr3t")

        let ipv6 = UpdateProxyConfig(mode: UpdateProxyConfig.modeManual, scheme: UpdateProxyConfig.schemeHTTP, address: "[::1]:7890")
        XCTAssertEqual(ipv6.parseHostPort()?.host, "::1")
        XCTAssertEqual(ipv6.parseHostPort()?.port, 7890)
        XCTAssertNil(ipv6.validationError())
        let httpDict = ipv6.connectionProxyDictionary()
        XCTAssertEqual(httpDict?["HTTPEnable"] as? Int, 1)
        XCTAssertEqual(httpDict?["HTTPSEnable"] as? Int, 1)
        XCTAssertEqual(httpDict?["HTTPSProxy"] as? String, "::1")
        XCTAssertEqual(httpDict?["HTTPSPort"] as? Int, 7890)

        XCTAssertNotNil(UpdateProxyConfig(mode: UpdateProxyConfig.modeManual, address: "").validationError())
        XCTAssertNotNil(UpdateProxyConfig(mode: UpdateProxyConfig.modeManual, address: "127.0.0.1").validationError())
        XCTAssertNotNil(UpdateProxyConfig(mode: UpdateProxyConfig.modeManual, address: "127.0.0.1:70000").validationError())

        let store = InMemorySecureStore()
        XCTAssertEqual(store.loadUpdateProxy(), .default)
        store.saveUpdateProxy(pasted)
        XCTAssertEqual(store.loadUpdateProxy(), pasted)
    }

    func testTurnNodeMaxKbpsUncappedCustomNodeParity() {
        let uncappedCustom = TurnNodeInfo(host: "203.0.113.10", label: "Custom Unlimited", urls: ["turn:203.0.113.10:3478?transport=udp"], maxKbps: 0, custom: true)
        let cappedCustom = TurnNodeInfo(host: "203.0.113.11", label: "Custom 20M", urls: ["turn:203.0.113.11:3478?transport=udp"], maxKbps: 20_000, custom: true)
        let official3M = TurnNodeInfo(host: "43.139.148.5", label: "Official 4M", urls: ["turn:43.139.148.5:3478?transport=udp"], maxKbps: 3_200, custom: false)
        let officialLegacy = TurnNodeInfo(host: "43.139.148.6", label: "Official Legacy", urls: ["turn:43.139.148.6:3478?transport=udp"], maxKbps: 0, custom: false)

        let mixedCreds = IceCredentials(urls: [], turnNodes: [uncappedCustom, cappedCustom, official3M, officialLegacy])
        XCTAssertEqual(TurnNodeSelector.defaultUncappedCustomTURNMaxKbps, 100_000)
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "203.0.113.10"), 100_000)
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "203.0.113.11"), 20_000)
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "43.139.148.5"), 3_200)
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: "43.139.148.6"), 0)

        let customOnlyCreds = IceCredentials(urls: [], turnNodes: [uncappedCustom])
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: customOnlyCreds, host: ""), 100_000)

        let mergedCreds = IceCredentials(urls: [], turnNodes: [uncappedCustom, official3M])
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: mergedCreds, host: ""), 3_200)
        XCTAssertEqual(TurnNodeSelector.nodeMaxKbps(in: mixedCreds, host: ""), 0)
    }

    func testTerminalInputHelperFormatsMultiLineCommandAndPaste() {
        XCTAssertEqual(TerminalInputHelper.formatCommandInput("cmd1\ncmd2\r\ncmd3\r\n"), "cmd1\rcmd2\rcmd3\r")
        XCTAssertEqual(TerminalInputHelper.formatCommandInput("cmd1\ncmd2\ncmd3"), "cmd1\rcmd2\rcmd3\r")
        XCTAssertEqual(TerminalInputHelper.formatCommandInput("cmd1\r\ncmd2"), "cmd1\rcmd2\r")
        XCTAssertEqual(TerminalInputHelper.formatCommandInput(""), "\r")
        XCTAssertEqual(TerminalInputHelper.formatPasteInput("a\r\nb\nc"), "a\rb\rc")
        XCTAssertEqual(TerminalInputHelper.formatPasteInput("a\r\nb"), "a\rb")
    }

    func testMobileControllersRemainVisibleWhenOnlineOrOffline() {
        let selfPhone = Device(id: "self-1", name: "This iPhone", platform: "ios", role: "controller", online: true)
        let deskCtrl = Device(id: "desk-ctrl", name: "Mac (controller)", platform: "darwin", role: "controller", online: true)
        let androidOld = Device(id: "and-old", name: "OPPO PME110 (controller)", platform: "android", role: "controller", lastSeenAt: "2026-11-30T17:11:00Z", online: false)
        let androidOff = Device(id: "and-off", name: "OPPO PME110 (controller)", platform: "android", role: "controller", lastSeenAt: "2026-12-07T15:18:00Z", online: false)
        let iosOff = Device(id: "ios-off", name: "Old iPhone", platform: "ios", role: "controller", online: false)
        let winOff = Device(id: "win-off", name: "Workstation", platform: "windows", role: "target", online: false)

        XCTAssertFalse(selfPhone.isVisibleInDeviceList(selfControllerId: "self-1"))
        XCTAssertFalse(deskCtrl.isVisibleInDeviceList(selfControllerId: "self-1"))
        XCTAssertTrue(androidOff.isVisibleInDeviceList(selfControllerId: "self-1"))
        XCTAssertTrue(iosOff.isVisibleInDeviceList(selfControllerId: "self-1"))
        XCTAssertTrue(winOff.isVisibleInDeviceList(selfControllerId: "self-1"))

        let deduped = Device.filterVisibleDevices([selfPhone, deskCtrl, androidOld, androidOff, iosOff, winOff], selfControllerId: "self-1")
        XCTAssertEqual(deduped.map(\.id), ["and-off", "ios-off", "win-off"])
        XCTAssertEqual(deduped.first?.name, "OPPO PME110")
    }

    func testMobileMediaCrAutoCodecAndVideoToolboxRecoveryAndGestures() {
        let autoDecision = VideoCodecNegotiation.resolveAutoVideoStatusDecision(
            reported: .vp9,
            negotiated: [.av1, .vp9, .vp8]
        )
        XCTAssertEqual(autoDecision?.activateCodec, .vp9)
        XCTAssertEqual(autoDecision?.preserveAutoPreference, true)
        XCTAssertEqual(autoDecision?.emitFallbackWarning, false)
        XCTAssertNil(autoDecision?.sendCodecOverride)

        var resets = 0
        var kfFails = 0
        XCTAssertEqual(
            VideoToolboxErrorPolicy.classify(
                status: VideoToolboxErrorPolicy.videoDecoderReferenceMissingErr,
                isKeyframe: false,
                consecutiveResetFailures: &resets,
                consecutiveKeyframeFailures: &kfFails
            ),
            .requestKeyframe
        )
        XCTAssertEqual(
            VideoToolboxErrorPolicy.classify(
                status: VideoToolboxErrorPolicy.codecBadDataErr,
                isKeyframe: false,
                consecutiveResetFailures: &resets,
                consecutiveKeyframeFailures: &kfFails
            ),
            .requestKeyframe
        )
        XCTAssertEqual(resets, 0)
        XCTAssertEqual(kfFails, 0)
        XCTAssertEqual(
            VideoToolboxErrorPolicy.classify(
                status: VideoToolboxErrorPolicy.videoDecoderReferenceMissingErr,
                isKeyframe: true,
                consecutiveResetFailures: &resets,
                consecutiveKeyframeFailures: &kfFails
            ),
            .resetSessionAndRequestKeyframe
        )
        XCTAssertEqual(
            VideoToolboxErrorPolicy.classify(
                status: VideoToolboxErrorPolicy.codecBadDataErr,
                isKeyframe: true,
                consecutiveResetFailures: &resets,
                consecutiveKeyframeFailures: &kfFails
            ),
            .resetSessionAndRequestKeyframe
        )
        XCTAssertEqual(
            VideoToolboxErrorPolicy.classify(
                status: VideoToolboxErrorPolicy.codecBadDataErr,
                isKeyframe: true,
                consecutiveResetFailures: &resets,
                consecutiveKeyframeFailures: &kfFails
            ),
            .permanentFailure
        )

        let layout4x = TouchGestureMath.zoomedMetalRendererLayout(
            viewWidth: 390,
            viewHeight: 844,
            zoomScale: 4.0,
            panX: 0,
            panY: 0,
            screenScale: 3.0
        )
        XCTAssertEqual(layout4x.width, 1560, accuracy: 0.01)
        XCTAssertEqual(layout4x.height, 3376, accuracy: 0.01)
        XCTAssertLessThanOrEqual(layout4x.height * layout4x.contentScaleFactor, 4096.5)

        XCTAssertEqual(TouchGestureMath.twoFingerScrollStepPt, 9.0)
        XCTAssertEqual(TouchGestureMath.classifyTwoFingerIntent(centroidDistPt: 16, spanDeltaPt: 2), .scroll)
        XCTAssertEqual(TouchGestureMath.classifyTwoFingerIntent(centroidDistPt: 4, spanDeltaPt: 22), .zoom)
        let (sdx, sdy) = TouchGestureMath.splitDeckNormalizedDelta(dxPt: 20, dyPt: 20, padWidthPt: 390, padHeightPt: 146, sensitivity: 1.0)
        XCTAssertEqual(sdx, sdy, accuracy: 1e-9)

        let vp9LimitedBytes: [UInt8] = [0x82, 0x49, 0x83, 0x42, 0x40, 0x77, 0xF0, 0x43, 0x70, 0x00]
        let parsedVp9 = VideoCodecConfigParser.parseVP9Keyframe(Data(vp9LimitedBytes))
        XCTAssertEqual(parsedVp9?.colourPrimaries, 1)
        XCTAssertEqual(parsedVp9?.transferCharacteristics, 1)
        XCTAssertEqual(parsedVp9?.matrixCoefficients, 1)
        XCTAssertEqual(parsedVp9?.fullRange, false)

        var dedup = PointerMoveDeduplicator()
        XCTAssertTrue(dedup.shouldSend(x: 0.5, y: 0.5, remoteWidth: 1920, remoteHeight: 1080))
        XCTAssertFalse(dedup.shouldSend(x: 0.5001, y: 0.5001, remoteWidth: 1920, remoteHeight: 1080))
        XCTAssertTrue(dedup.shouldSend(x: 0.501, y: 0.5, remoteWidth: 1920, remoteHeight: 1080))
    }

    func testRound2VideoToolboxLifecycleGateMetalUvCropFieldTrialAndVp9ColorSpaces() {
        // P0-3: VideoToolboxLifecycleGate suppresses decode while backgrounded and requests keyframe on resume
        var gate = VideoToolboxLifecycleGate()
        XCTAssertEqual(gate.preDecode(isKeyframe: false), .proceed)
        XCTAssertTrue(gate.setBackgrounded(true))
        XCTAssertFalse(gate.setBackgrounded(true)) // idempotent
        XCTAssertEqual(gate.preDecode(isKeyframe: true), .dropWhileBackgrounded)
        XCTAssertEqual(gate.preDecode(isKeyframe: false), .dropWhileBackgrounded)
        XCTAssertFalse(gate.setBackgrounded(false))
        XCTAssertTrue(gate.needsKeyframeAfterResume)
        XCTAssertEqual(gate.preDecode(isKeyframe: false), .requestKeyframeAfterResume)
        XCTAssertEqual(gate.preDecode(isKeyframe: true), .proceed)
        XCTAssertFalse(gate.needsKeyframeAfterResume)
        XCTAssertEqual(gate.preDecode(isKeyframe: false), .proceed)

        // P0-3: configureSession failures retry via VideoToolboxErrorPolicy before permanent failure
        var cfgResets = 0
        var cfgKfFails = 0
        XCTAssertEqual(
            VideoToolboxErrorPolicy.classifyConfigureFailure(
                status: VideoToolboxErrorPolicy.invalidSessionErr,
                consecutiveResetFailures: &cfgResets,
                consecutiveKeyframeFailures: &cfgKfFails
            ),
            .resetSessionAndRequestKeyframe
        )
        XCTAssertEqual(
            VideoToolboxErrorPolicy.classifyConfigureFailure(
                status: VideoToolboxErrorPolicy.invalidSessionErr,
                consecutiveResetFailures: &cfgResets,
                consecutiveKeyframeFailures: &cfgKfFails
            ),
            .resetSessionAndRequestKeyframe
        )
        XCTAssertEqual(
            VideoToolboxErrorPolicy.classifyConfigureFailure(
                status: VideoToolboxErrorPolicy.invalidSessionErr,
                consecutiveResetFailures: &cfgResets,
                consecutiveKeyframeFailures: &cfgKfFails
            ),
            .permanentFailure
        )

        // P1-1: Custom Metal UV-crop matches RemoteViewport.mapZoomedLocalToRemote pixel-for-pixel
        let crop1x = TouchGestureMath.computeMetalViewportCrop(
            viewWidth: 390,
            viewHeight: 844,
            frameWidth: 1920,
            frameHeight: 1080,
            zoomScale: 1.0,
            panX: 0,
            panY: 0
        )
        XCTAssertNotNil(crop1x)
        XCTAssertEqual(crop1x!.u0, 0.0, accuracy: 1e-6)
        XCTAssertEqual(crop1x!.u1, 1.0, accuracy: 1e-6)
        XCTAssertEqual(crop1x!.v0, 0.0, accuracy: 1e-6)
        XCTAssertEqual(crop1x!.v1, 1.0, accuracy: 1e-6)
        XCTAssertEqual(crop1x!.ndcLeft, -1.0, accuracy: 1e-6)
        XCTAssertEqual(crop1x!.ndcRight, 1.0, accuracy: 1e-6)

        let crop2x = TouchGestureMath.computeMetalViewportCrop(
            viewWidth: 390,
            viewHeight: 844,
            frameWidth: 1920,
            frameHeight: 1080,
            zoomScale: 2.0,
            panX: 0,
            panY: 0
        )
        XCTAssertNotNil(crop2x)
        XCTAssertEqual(crop2x!.u0, 0.25, accuracy: 1e-4)
        XCTAssertEqual(crop2x!.u1, 0.75, accuracy: 1e-4)
        XCTAssertEqual(crop2x!.v0, 0.0, accuracy: 1e-4)
        XCTAssertEqual(crop2x!.v1, 1.0, accuracy: 1e-4)

        // Verify zoomed + panned UV matches RemoteViewport.mapZoomedLocalToRemote at screen center
        let cropZoomPan = TouchGestureMath.computeMetalViewportCrop(
            viewWidth: 390,
            viewHeight: 844,
            frameWidth: 1920,
            frameHeight: 1080,
            zoomScale: 3.0,
            panX: -80,
            panY: 40
        )!
        let centerMapped = RemoteViewport.mapZoomedLocalToRemote(
            localX: 195,
            localY: 422,
            viewWidth: 390,
            viewHeight: 844,
            remoteWidth: 1920,
            remoteHeight: 1080,
            zoomScale: 3.0,
            panX: -80,
            panY: 40
        )!
        let tX = (0.0 - cropZoomPan.ndcLeft) / (cropZoomPan.ndcRight - cropZoomPan.ndcLeft)
        let tY = (cropZoomPan.ndcTop - 0.0) / (cropZoomPan.ndcTop - cropZoomPan.ndcBottom)
        let sampledU = cropZoomPan.u0 + tX * (cropZoomPan.u1 - cropZoomPan.u0)
        let sampledV = cropZoomPan.v0 + tY * (cropZoomPan.v1 - cropZoomPan.v0)
        XCTAssertEqual(sampledU, centerMapped.x, accuracy: 1e-5)
        XCTAssertEqual(sampledV, centerMapped.y, accuracy: 1e-5)

        // P1-2: ZeroPlayoutDelay field trial syntax
        XCTAssertEqual(VideoCodecNegotiation.zeroPlayoutDelayFieldTrialKey, "WebRTC-ZeroPlayoutDelay")
        XCTAssertEqual(VideoCodecNegotiation.zeroPlayoutDelayFieldTrialValue, "min_pacing:0ms,max_decode_queue_size:4")

        // P2-3: VP9 CS_SMPTE_170 (colorSpace=3) and CS_BT_2020 (colorSpace=5)
        let vp9Smpte170: [UInt8] = [0x82, 0x49, 0x83, 0x42, 0x60, 0x77, 0xF0, 0x43, 0x70, 0x00]
        let parsedSmpte170 = VideoCodecConfigParser.parseVP9Keyframe(Data(vp9Smpte170))
        XCTAssertEqual(parsedSmpte170?.colourPrimaries, 6)
        XCTAssertEqual(parsedSmpte170?.transferCharacteristics, 6)
        XCTAssertEqual(parsedSmpte170?.matrixCoefficients, 6)

        let vp9Bt2020: [UInt8] = [0x82, 0x49, 0x83, 0x42, 0xA0, 0x77, 0xF0, 0x43, 0x70, 0x00]
        let parsedBt2020 = VideoCodecConfigParser.parseVP9Keyframe(Data(vp9Bt2020))
        XCTAssertEqual(parsedBt2020?.colourPrimaries, 9)
        XCTAssertEqual(parsedBt2020?.transferCharacteristics, 14)
        XCTAssertEqual(parsedBt2020?.matrixCoefficients, 9)

        // P2-4: Zoomed cursor edge auto-pan
        XCTAssertNil(
            TouchGestureMath.autoPanForZoomedCursor(
                normalizedX: 0.95,
                normalizedY: 0.5,
                viewWidth: 390,
                viewHeight: 844,
                remoteWidth: 1920,
                remoteHeight: 1080,
                zoomScale: 1.0,
                panX: 0,
                panY: 0
            )
        )
        let autoPan = TouchGestureMath.autoPanForZoomedCursor(
            normalizedX: 0.95,
            normalizedY: 0.5,
            viewWidth: 390,
            viewHeight: 844,
            remoteWidth: 1920,
            remoteHeight: 1080,
            zoomScale: 2.0,
            panX: 0,
            panY: 0
        )
        XCTAssertNotNil(autoPan)
        XCTAssertLessThan(autoPan!.0, 0.0)
    }

    func testHevcH264NegotiationAndVideoCapsOmitEmpty() throws {
        let all: [VideoCodec] = [.vp8, .vp9, .h264, .av1, .hevc]
        XCTAssertEqual(VideoCodecNegotiation.negotiationOrder(local: all, remote: all), [.hevc, .av1, .h264, .vp9, .vp8])
        XCTAssertEqual(VideoCodecNegotiation.automaticCodec(negotiated: all), .hevc)
        XCTAssertEqual(VideoCodecNegotiation.nextFallback(active: .hevc, negotiated: all), .av1)
        XCTAssertEqual(VideoCodecNegotiation.nextFallback(active: .av1, negotiated: all), .h264)
        XCTAssertEqual(VideoCodecNegotiation.nextFallback(active: .h264, negotiated: all), .vp9)

        XCTAssertEqual(VideoCodec.fromWire("h265"), .hevc)
        XCTAssertEqual(VideoCodec.fromWire("H.265"), .hevc)
        XCTAssertEqual(VideoCodec.fromWire("h.264"), .h264)
        XCTAssertEqual(VideoCodec.fromWire("avc"), .h264)
        XCTAssertEqual(VideoCodec.fromRtpName("video/H265"), .hevc)
        XCTAssertEqual(VideoCodec.fromRtpName("video/H264"), .h264)
        XCTAssertEqual(VideoCodec.fromTransport("hevc-rtp"), .hevc)
        XCTAssertEqual(VideoCodec.fromTransport("h264-rtp"), .h264)

        let legacyReq = try Wire.decoder.decode(
            SessionRequestPayload.self,
            from: Data(#"{"mode":"trusted","video_codecs":["vp9","vp8"]}"#.utf8)
        )
        XCTAssertNil(legacyReq.videoCaps)

        let richAccept = try Wire.decoder.decode(
            SessionAcceptPayload.self,
            from: Data(#"{"accepted":true,"video_codecs":["hevc","av1","h264"],"video_caps":{"hevc_444":true,"h264_high":true,"hardware_encoders":["hevc","h264"]}}"#.utf8)
        )
        XCTAssertEqual(richAccept.videoCodecs, ["hevc", "av1", "h264"])
        XCTAssertEqual(richAccept.videoCaps?.hevc444, true)
        XCTAssertEqual(richAccept.videoCaps?.h264High, true)
        XCTAssertEqual(richAccept.videoCaps?.hardwareEncoders, ["hevc", "h264"])

        let partialCaps = try Wire.decoder.decode(VideoCodecCapabilities.self, from: Data(#"{"hevc_444":true}"#.utf8))
        XCTAssertTrue(partialCaps.hevc444)
        XCTAssertFalse(partialCaps.h264High)
        XCTAssertEqual(partialCaps.hardwareEncoders, [])

        let ctrl = try Wire.decoder.decode(
            ControlMessage.self,
            from: Data(#"{"type":"video.status","transport":"hevc-rtp","codec":"hevc","video_caps":{"hevc_444":true}}"#.utf8)
        )
        XCTAssertEqual(ctrl.transport, "hevc-rtp")
        XCTAssertEqual(ctrl.codec, "hevc")
        XCTAssertEqual(ctrl.videoCaps?.hevc444, true)

        let statsCtrl = try Wire.decoder.decode(
            ControlMessage.self,
            from: Data(#"{"type":"video.stats","host_video_stats":{"encoder":"nvenc-d3d11","capture":"dxgi-d3d11-zerocopy","serialized":true,"target_fps":60,"encode_fps":60.0,"empty_packets":1,"pipe_dropped":3}}"#.utf8)
        )
        XCTAssertEqual(statsCtrl.type, ControlMessageType.videoStats)
        XCTAssertEqual(statsCtrl.hostVideoStats?.encoder, "nvenc-d3d11")
        XCTAssertEqual(statsCtrl.hostVideoStats?.serialized, true)
        XCTAssertEqual(statsCtrl.hostVideoStats?.emptyPackets, 1)
        XCTAssertEqual(statsCtrl.hostVideoStats?.pipeDropped, 3)
        XCTAssertEqual(statsCtrl.hostVideoStats?.captureMeanMs, 0)
    }

    func testAgentAttachmentsWireReducerAndNonDuplicatedRunErrors() throws {
        // 1. Wire round-trip & Go omitempty decode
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
        XCTAssertEqual(decoded, ackMsg)

        let minimalAtt = try Wire.decoder.decode(
            AgentAttachment.self,
            from: Data(#"{"id":"a1","name":"notes.txt"}"#.utf8)
        )
        XCTAssertEqual(minimalAtt.id, "a1")
        XCTAssertEqual(minimalAtt.name, "notes.txt")
        XCTAssertEqual(minimalAtt.size, 0)
        XCTAssertFalse(minimalAtt.isImage)

        // 2. Upload lifecycle -> ack -> attachment-only prompt -> non-duplicated run error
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
        XCTAssertTrue(st.hasUploadingAttachments)
        XCTAssertFalse(st.canSendPrompt)

        st = AgentStreamReducer.updateAttachmentProgress(state: st, uploadId: "up-1", progress: 0.5)
        XCTAssertEqual(st.pendingAttachments.first?.progress ?? 0, 0.5, accuracy: 0.001)

        st = AgentStreamReducer.reduce(state: st, message: ackMsg)
        XCTAssertFalse(st.hasUploadingAttachments)
        XCTAssertTrue(st.hasReadyAttachments)
        XCTAssertTrue(st.canSendPrompt)

        let ready = st.pendingAttachments
        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "run-1", prompt: "", attachments: ready)
        XCTAssertTrue(st.pendingAttachments.isEmpty)
        XCTAssertEqual(st.messages.first?.attachments.count, 1)

        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindError, text: "agent exited with code 2")
            )
        )
        XCTAssertNil(st.errorBanner)
        XCTAssertEqual(st.messages.last?.error, "agent exited with code 2")

        // 3. Upload-scoped error marks pending item failed; helper checks
        st = AgentStreamReducer.beginAttachmentUpload(
            state: st,
            item: AgentAttachmentItem(id: "up-2", name: "big.bin", uploading: true)
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(type: AgentMessage.typeError, uploadId: "up-2", error: "too big", errorCode: "attachment_too_large")
        )
        XCTAssertFalse(st.pendingAttachments.first?.uploading ?? true)
        XCTAssertNotNil(st.pendingAttachments.first?.error)
        XCTAssertEqual(AgentModeLabel.localized(for: AgentPermissionMode.ask), "请求批准")
        XCTAssertEqual(AgentModeLabel.localizedDescription(for: AgentPermissionMode.ask), "编辑外部文件和使用互联网时始终询问")
        XCTAssertEqual(AgentModeLabel.localized(for: "full-auto"), "帮我批准")
        XCTAssertEqual(AgentModeLabel.localized(for: "dontAsk"), "帮我批准")
        XCTAssertEqual(AgentModeLabel.localizedDescription(for: AgentPermissionMode.approveForMe), "仅对检测到的风险操作请求批准")
        XCTAssertEqual(AgentModeLabel.localized(for: AgentPermissionMode.fullAccess), "完全访问权限")
        XCTAssertEqual(AgentModeLabel.localizedDescription(for: AgentPermissionMode.fullAccess), "可不受限制地访问互联网和你电脑上的任何文件")
        XCTAssertEqual(AgentModeLabel.localized(for: "auto_edit"), "请求批准")
        XCTAssertEqual(AgentPermissionMode.resolveWireValue(tier: AgentPermissionMode.fullAccess, advertisedModes: ["ask", "approve-for-me", "full-access"]), "full-access")
        XCTAssertEqual(AgentPermissionMode.resolveWireValue(tier: AgentPermissionMode.fullAccess, advertisedModes: ["workspace-write", "read-only", "approve-for-me"]), "approve-for-me")
        XCTAssertEqual(AgentPermissionMode.resolveWireValue(tier: AgentPermissionMode.ask, advertisedModes: ["acceptEdits", "plan", "dontAsk", "default"]), "acceptEdits")
        // Retry with clearPendingAttachments: false preserves unrelated composer attachments.
        st = AgentStreamReducer.beginAttachmentUpload(
            state: st,
            item: AgentAttachmentItem(id: "up-3", name: "keep.txt", ready: true)
        )
        st = AgentStreamReducer.appendUserPrompt(
            state: st,
            runId: "run-retry",
            prompt: "retry me",
            attachments: [],
            clearPendingAttachments: false
        )
        XCTAssertTrue(st.pendingAttachments.contains(where: { $0.id == "up-3" }))
        XCTAssertEqual(AgentAttachmentHelper.sanitizeFileName("../a:b?.png"), "a_b_.png")
        XCTAssertTrue(AgentAttachmentHelper.isImage(name: "shot.PNG", mimeType: ""))
        for code in ["attachment_too_large", "attachment_limit", "attachment_not_found", "upload_failed", "upload_not_found", "upload_exists"] {
            XCTAssertNotEqual(AgentErrorText.localized(code: code, fallback: "RAW"), "RAW")
        }
    }

    func testCockpitWireOmitemptyDecodingAndRoundTrip() throws {
        // Minimal omitempty payloads must decode safely with defaults (L-002).
        let minDiff = try Wire.decoder.decode(AgentGitDiff.self, from: Data("{}".utf8))
        XCTAssertFalse(minDiff.isGitRepo)
        XCTAssertEqual(minDiff.files, [])

        let minPreview = try Wire.decoder.decode(AgentFilePreview.self, from: Data("{\"path\":\"a.swift\"}".utf8))
        XCTAssertEqual(minPreview.path, "a.swift")
        XCTAssertEqual(minPreview.startLine, 1)

        let minTask = try Wire.decoder.decode(AgentTaskSummary.self, from: Data("{\"task_id\":\"t1\",\"agent_id\":\"codex\",\"cwd\":\"/repo\",\"status\":\"running\"}".utf8))
        XCTAssertEqual(minTask.taskId, "t1")
        XCTAssertEqual(minTask.changedFiles, 0)
        XCTAssertNil(minTask.pendingApproval)

        let minReview = try Wire.decoder.decode(AgentReviewResult.self, from: Data("{\"reviewer_agent_id\":\"claude\"}".utf8))
        XCTAssertEqual(minReview.reviewerAgentId, "claude")
        XCTAssertEqual(minReview.findings, [])

        // SessionRequestPayload initial_cwd + TerminalMessage cwd round-trip
        let req = SessionRequestPayload(mode: Wire.modeTrusted, sessionKind: Wire.sessionKindFiles, capabilities: [Wire.capabilityFiles], initialCwd: "/work/repo")
        let reqWire = try Wire.encoder.encode(req)
        let reqObj = try XCTUnwrap(try JSONSerialization.jsonObject(with: reqWire) as? [String: Any])
        XCTAssertEqual(reqObj["initial_cwd"] as? String, "/work/repo")
        let reqDecoded = try Wire.decoder.decode(SessionRequestPayload.self, from: reqWire)
        XCTAssertEqual(reqDecoded.initialCwd, "/work/repo")

        let termOpen = TerminalMessage(type: TerminalMessage.typeOpen, cols: 100, rows: 30, requestId: "r1", cwd: "/work/repo")
        let termDecoded = try Wire.decoder.decode(TerminalMessage.self, from: try Wire.encoder.encode(termOpen))
        XCTAssertEqual(termDecoded.cwd, "/work/repo")

        // AgentMessage cockpit types & sub-structs
        let diffPayload = Data("""
        {"type":"git_diff_result","git_diff":{"is_git_repo":true,"branch":"main","total_files":1,"total_additions":2,"total_deletions":1,"files":[{"path":"src/app.swift","status":"M","additions":2,"deletions":1,"hunks":[{"header":"@@ -1,2 +1,3 @@","old_start":1,"new_start":1,"lines":["+let x = 1","-let x = 0"]}]}]}}
        """.utf8)
        let diffMsg = try Wire.decoder.decode(AgentMessage.self, from: diffPayload)
        XCTAssertEqual(diffMsg.type, AgentMessage.typeGitDiffResult)
        XCTAssertEqual(diffMsg.gitDiff?.branch, "main")
        XCTAssertEqual(diffMsg.gitDiff?.files.first?.hunks.first?.lines.count, 2)
    }

    func testCockpitReducerApprovalReplayHandoffAndHelpers() throws {
        var st = AgentSessionState(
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
        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "r1", prompt: "Fix bug")
        st.activeTaskId = "t1"

        // Approval request & resolved
        let req = AgentApprovalRequest(id: "ap-1", action: "shell", title: "Run rm", risk: AgentCockpitPolicy.riskHigh)
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindApprovalRequest, seq: 1, approval: req),
                taskId: "t1"
            )
        )
        XCTAssertEqual(st.pendingApproval?.id, "ap-1")
        XCTAssertEqual(st.messages.last?.approval?.id, "ap-1")
        XCTAssertEqual(st.lastSeq, 1)

        var resolvedReq = req
        resolvedReq.decision = AgentCockpitPolicy.approvalAllowOnce
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindApprovalResolved, seq: 2, approval: resolvedReq),
                taskId: "t1"
            )
        )
        XCTAssertNil(st.pendingApproval)
        XCTAssertEqual(st.messages.last?.approval?.decision, AgentCockpitPolicy.approvalAllowOnce)

        // Interactive question request & resolved + task_subscribed hydration
        let qReq = AgentQuestionRequest(
            id: "q-1",
            title: "Choose env",
            questions: [
                AgentQuestionItem(
                    id: "env",
                    header: "Target",
                    question: "Which environment?",
                    allowOther: true,
                    options: [AgentQuestionChoice(id: "staging", label: "Staging", recommended: true)]
                )
            ]
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindQuestionRequest, seq: 3, question: qReq),
                taskId: "t1"
            )
        )
        XCTAssertEqual(st.pendingQuestion?.id, "q-1")
        XCTAssertEqual(st.messages.last?.question?.questions.first?.options.first?.recommended, true)

        var qResolved = qReq
        qResolved.status = AgentCockpitPolicy.questionStatusSubmitted
        qResolved.answers = [AgentQuestionAnswerItem(questionId: "env", selected: ["staging"])]
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindQuestionResolved, seq: 4, question: qResolved),
                taskId: "t1"
            )
        )
        XCTAssertNil(st.pendingQuestion)
        XCTAssertEqual(st.messages.last?.question?.status, AgentCockpitPolicy.questionStatusSubmitted)

        // Turn done with checkpoint, artifacts, escalate hint
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(
                    kind: AgentStreamEvent.kindTurnDone,
                    seq: 3,
                    checkpointId: "cp-1",
                    changedFiles: 2,
                    additions: 10,
                    deletions: 3,
                    artifacts: [AgentArtifact(id: "art-1", name: "chart.png", isImage: true)],
                    escalateHint: AgentEscalateHint(target: "desktop", cwd: "/work/repo", reason: "Check UI")
                ),
                taskId: "t1"
            )
        )
        XCTAssertEqual(st.messages.last?.checkpointId, "cp-1")
        XCTAssertEqual(st.messages.last?.changedFiles, 2)
        XCTAssertEqual(st.messages.last?.artifacts.first?.id, "art-1")
        XCTAssertEqual(st.messages.last?.escalateHint?.target, "desktop")

        // Duplicate replay seq <= 3 must be ignored
        let beforeText = st.messages.last?.text ?? ""
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "DUP", seq: 2),
                taskId: "t1",
                replay: true
            )
        )
        XCTAssertEqual(st.messages.last?.text ?? "", beforeText)

        // Handoff result switches active agent & appends streaming message
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeHandoffResult,
                runId: "r2",
                agentId: "claude",
                cwd: "/work/repo",
                prompt: "Continue review",
                taskId: "t2",
                task: AgentTaskSummary(taskId: "t2", runId: "r2", agentId: "claude", cwd: "/work/repo", status: AgentCockpitPolicy.taskStatusRunning)
            )
        )
        XCTAssertEqual(st.selectedAgentId, "claude")
        XCTAssertEqual(st.activeTaskId, "t2")
        XCTAssertEqual(st.activeRunId, "r2")
        XCTAssertEqual(st.tasks.first?.taskId, "t2")

        // Slash, @ query, and file:line parser
        XCTAssertEqual(AgentSlashCommand.matching("/di").map(\.rawValue), ["/diff"])
        XCTAssertEqual(AgentSlashCommand.activeAtQuery(in: "check @AppView"), "AppView")
        XCTAssertEqual(AgentSlashCommand.replacingActiveAtQuery(in: "check @AppView", with: "ios/AppViewModel.swift"), "check @ios/AppViewModel.swift ")
        let refs = AgentFileLinkParser.extractReferences(from: "See ios/DeskPeerApp/AppViewModel.swift:42 and README.md")
        XCTAssertEqual(refs.first?.path, "ios/DeskPeerApp/AppViewModel.swift")
        XCTAssertEqual(refs.first?.line, 42)
        let explicitRef = AgentFileReference(path: "ios/DeskPeerApp/AppViewModel.swift", line: 99)
        XCTAssertEqual(explicitRef.displayLabel, "ios/DeskPeerApp/AppViewModel.swift:99")

        // Catalog refresh preserves user-selected approvalPolicy when catalogLoaded == true
        st.approvalPolicy = AgentCockpitPolicy.approvalPolicyStrict
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                catalog: AgentCatalog(
                    agents: st.agents,
                    allowedRoots: ["/work/repo"],
                    defaultAgentId: "codex",
                    defaultCwd: "/work/repo",
                    defaultApprovalPolicy: AgentCockpitPolicy.approvalPolicySafeAuto
                )
            )
        )
        XCTAssertEqual(st.approvalPolicy, AgentCockpitPolicy.approvalPolicyStrict)

        // Artifact assembler SHA-256 verification
        let assembler = AgentArtifactAssembler()
        let rawBytes = Data("hello-png".utf8)
        let b64 = rawBytes.base64EncodedString()
        assembler.begin(
            artifactId: "snap-1",
            artifact: AgentArtifact(id: "snap-1", name: "snap.png", mimeType: "image/png", isImage: true, kind: "snapshot", attachmentId: "att-1"),
            attachment: AgentAttachment(id: "att-1", name: "snap.png", mimeType: "image/png", size: Int64(rawBytes.count), isImage: true)
        )
        XCTAssertTrue(assembler.appendChunk(artifactId: "snap-1", encodedData: b64))
        let badRes = assembler.finish(artifactId: "snap-1", expectedSha256: "0000")
        if case .success = badRes {
            XCTFail("Expected SHA-256 mismatch failure")
        }

        assembler.begin(
            artifactId: "snap-2",
            artifact: AgentArtifact(id: "snap-2", name: "snap.png", mimeType: "image/png", isImage: true, kind: "snapshot", attachmentId: "att-2"),
            attachment: AgentAttachment(id: "att-2", name: "snap.png", mimeType: "image/png", size: Int64(rawBytes.count), isImage: true)
        )
        XCTAssertTrue(assembler.appendChunk(artifactId: "snap-2", encodedData: b64))
        let okRes = assembler.finish(artifactId: "snap-2", expectedSha256: nil)
        guard case .success(let art) = okRes else {
            return XCTFail("Expected artifact success")
        }
        XCTAssertEqual(art.data, rawBytes)
        XCTAssertTrue(art.toAttachmentItem().ready)
    }

    func testUpdateSourceModeMirrorPolicyAndProbe() async throws {
        XCTAssertEqual(UpdateSourceMode.fromWire(nil), .auto)
        XCTAssertEqual(UpdateSourceMode.fromWire("mirror"), .mirror)
        XCTAssertEqual(UpdateSourceMode.fromWire("GITHUB"), .github)
        XCTAssertEqual(UpdateSourceMode.fromWire("unknown"), .auto)

        let mirrorBase = "http://203.0.113.10:8080/mirror/"
        let ghURL = URL(string: "https://github.com/Syngnat/deskpeer/releases/download/v0.1.19/deskpeer-ios-0.1.19-unsigned.ipa")!
        let mirrored = UpdateMirrorPolicy.mirrorURL(for: ghURL, mirrorBase: mirrorBase)
        XCTAssertEqual(
            mirrored?.absoluteString,
            "http://203.0.113.10:8080/mirror/Syngnat/deskpeer/releases/download/v0.1.19/deskpeer-ios-0.1.19-unsigned.ipa"
        )
        XCTAssertNil(UpdateMirrorPolicy.mirrorURL(for: URL(string: "https://example.com/Syngnat/deskpeer/releases/download/v1/a.ipa")!, mirrorBase: mirrorBase))
        XCTAssertEqual(
            UpdateMirrorPolicy.mobileManifestURL(repo: "Syngnat/deskpeer", mirrorBase: mirrorBase)?.absoluteString,
            "http://203.0.113.10:8080/mirror/Syngnat/deskpeer/releases/latest/download/mobile-release.json"
        )
        XCTAssertEqual(
            UpdateMirrorPolicy.assetDownloadCandidates(for: ghURL, mirrorBase: mirrorBase, mode: .auto),
            [mirrored!, ghURL]
        )
        XCTAssertEqual(
            UpdateMirrorPolicy.assetDownloadCandidates(for: ghURL, mirrorBase: "", mode: .mirror),
            []
        )
        XCTAssertEqual(
            UpdateMirrorPolicy.assetDownloadCandidates(for: ghURL, mirrorBase: mirrorBase, mode: .github),
            [ghURL]
        )

        let ep = UpdateMirrorPolicy.parseDialHostPort(mirrorBase)
        XCTAssertEqual(ep?.host, "203.0.113.10")
        XCTAssertEqual(ep?.port, 8080)

        let summary = await UpdateMirrorPolicy.probeSources(mirrorBase: mirrorBase) { host, _, _ in
            host == "203.0.113.10" ? 21 : 138
        }
        XCTAssertTrue(summary.mirror.configured)
        XCTAssertTrue(summary.mirror.reachable)
        XCTAssertEqual(summary.mirror.rttMs, 21)
        XCTAssertTrue(summary.github.configured)
        XCTAssertTrue(summary.github.reachable)
        XCTAssertEqual(summary.github.rttMs, 138)

        let store = InMemorySecureStore()
        XCTAssertEqual(store.loadUpdateSourceMode(), .auto)
        store.saveUpdateSourceMode(.github)
        XCTAssertEqual(store.loadUpdateSourceMode(), .github)

        let sha = String(repeating: "a", count: 64)
        let manifest = Data("""
        {"tag_name":"v0.1.19","draft":false,"prerelease":false,"assets":[
          {"name":"deskpeer-ios-0.1.19-unsigned.ipa","browser_download_url":"\(ghURL.absoluteString)","size":10,"digest":"sha256:\(sha)"}
        ]}
        """.utf8)
        let info = try AppUpdateChecker.selectLatestIosRelease(from: manifest, currentVersion: "0.1.18", locale: "en-US")
        XCTAssertEqual(info?.version, "0.1.19")
        XCTAssertEqual(info?.sha256, sha)

        let untaggedIpa = URL(string: "https://github.com/Syngnat/deskpeer/releases/download/untagged-1f6f0ed42ca79b4a0568/deskpeer-ios-0.1.20-unsigned.ipa")!
        let untaggedTag = URL(string: "https://github.com/Syngnat/deskpeer/releases/tag/untagged-1f6f0ed42ca79b4a0568")!
        XCTAssertEqual(
            UpdateMirrorPolicy.canonicalizeReleaseURL(untaggedIpa, tagName: "v0.1.20").absoluteString,
            "https://github.com/Syngnat/deskpeer/releases/download/v0.1.20/deskpeer-ios-0.1.20-unsigned.ipa"
        )
        XCTAssertEqual(
            UpdateMirrorPolicy.canonicalizeReleaseURL(untaggedTag, tagName: "v0.1.20").absoluteString,
            "https://github.com/Syngnat/deskpeer/releases/tag/v0.1.20"
        )
        XCTAssertTrue(UpdateMirrorPolicy.isMirrorURL(mirrored!, mirrorBase: mirrorBase))
        XCTAssertFalse(UpdateMirrorPolicy.isMirrorURL(ghURL, mirrorBase: mirrorBase))

        let untaggedManifest = Data("""
        {"tag_name":"v0.1.20","html_url":"\(untaggedTag.absoluteString)","draft":false,"prerelease":false,"assets":[
          {"name":"deskpeer-ios-0.1.20-unsigned.ipa","browser_download_url":"\(untaggedIpa.absoluteString)","size":10,"digest":"sha256:\(sha)"}
        ]}
        """.utf8)
        let canonInfo = try AppUpdateChecker.selectLatestIosRelease(from: untaggedManifest, currentVersion: "0.1.19", locale: "en-US")
        XCTAssertEqual(canonInfo?.ipaUrl.absoluteString, "https://github.com/Syngnat/deskpeer/releases/download/v0.1.20/deskpeer-ios-0.1.20-unsigned.ipa")
        XCTAssertEqual(canonInfo?.releaseUrl?.absoluteString, "https://github.com/Syngnat/deskpeer/releases/tag/v0.1.20")

        let mirrorErr = UpdateErrorGuide.classify(error: URLError(.timedOut), hasRelease: false, sourceMode: .mirror)
        XCTAssertFalse(mirrorErr.title.contains("GitHub"))

        XCTAssertEqual(UpdateMirrorPolicy.clampedProgress(.nan), 0.0)
        XCTAssertEqual(UpdateMirrorPolicy.clampedProgress(.infinity), 0.0)
        XCTAssertEqual(UpdateMirrorPolicy.clampedProgress(-.infinity), 0.0)
        XCTAssertEqual(UpdateMirrorPolicy.clampedProgress(-0.2), 0.0)
        XCTAssertEqual(UpdateMirrorPolicy.clampedProgress(1.5), 1.0)
        XCTAssertEqual(UpdateMirrorPolicy.progressPercent(.nan), 0)
        XCTAssertEqual(UpdateMirrorPolicy.progressPercent(0.426), 43)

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
        XCTAssertEqual(descriptions.count, 24)
        XCTAssertTrue(descriptions.allSatisfy { !$0.isEmpty })
        let autoErr = UpdateErrorGuide.classify(error: URLError(.timedOut), hasRelease: false, sourceMode: .auto)
        XCTAssertNotEqual(autoErr.title, UpdateErrorGuide.classify(error: URLError(.timedOut), hasRelease: false, sourceMode: .github).title)
    }

    func testRemoteHostUpdatePolicyAndWireDecoding() throws {
        XCTAssertEqual(RemoteHostUpdatePolicy.normalizeVersion("v0.1.18"), "0.1.18")
        XCTAssertEqual(RemoteHostUpdatePolicy.normalizeVersion("dev"), "")
        XCTAssertEqual(RemoteHostUpdatePolicy.maxVersion("0.1.18", "v0.1.19"), "0.1.19")
        XCTAssertTrue(RemoteHostUpdatePolicy.isOutdated(hostVersion: "", latestVersion: "0.1.18"))
        XCTAssertTrue(RemoteHostUpdatePolicy.isOutdated(hostVersion: "0.1.16", latestVersion: "0.1.18"))
        XCTAssertFalse(RemoteHostUpdatePolicy.isOutdated(hostVersion: "0.1.18", latestVersion: "0.1.18"))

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
        XCTAssertEqual(summary.targetVersion, "0.1.18")
        XCTAssertEqual(summary.outdatedCount, 6)
        XCTAssertEqual(summary.updatableOnlineCount, 2)
        XCTAssertEqual(summary.updatingCount, 1)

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
        XCTAssertEqual(decoded.appVersion, "0.1.16")
        XCTAssertTrue(decoded.remoteUpdateCapable)
        XCTAssertEqual(decoded.updateStatus?.phase, "downloading")
        XCTAssertEqual(decoded.updateStatus?.progress, 64)
        XCTAssertEqual(decoded.updateStatus?.isInFlight, true)

        let rawPresence = Data("""
        {"device_id":"dev-1","online":true,"app_version":"0.1.18","remote_update_capable":true}
        """.utf8)
        let presence = try Wire.decoder.decode(PresencePayload.self, from: rawPresence)
        XCTAssertEqual(presence.appVersion, "0.1.18")
        XCTAssertTrue(presence.remoteUpdateCapable)
    }

    func testPasswordAuthModelsAndErrors() throws {
        let reqData = try Wire.encoder.encode(PasswordResetRequestBody(email: "alice@example.com", locale: "zh-Hans"))
        let reqStr = String(decoding: reqData, as: UTF8.self)
        XCTAssertTrue(reqStr.contains("\"email\":\"alice@example.com\""))
        XCTAssertTrue(reqStr.contains("\"locale\":\"zh-Hans\""))

        let confirmData = try Wire.encoder.encode(PasswordResetConfirmBody(email: "alice@example.com", code: "482910", newPassword: "new-password-123"))
        let confirmStr = String(decoding: confirmData, as: UTF8.self)
        XCTAssertTrue(confirmStr.contains("\"new_password\":\"new-password-123\""))

        let changeData = try Wire.encoder.encode(ChangePasswordBody(currentPassword: "old-password", newPassword: "new-password"))
        let changeStr = String(decoding: changeData, as: UTF8.self)
        XCTAssertTrue(changeStr.contains("\"current_password\":\"old-password\""))
        XCTAssertTrue(changeStr.contains("\"new_password\":\"new-password\""))

        let caps = try Wire.decoder.decode(
            AuthCapabilitiesResponse.self,
            from: Data("""
            {"password_reset_enabled":true,"register_email_verification_required":true,"registration_open":true}
            """.utf8)
        )
        XCTAssertTrue(caps.passwordResetEnabled)
        XCTAssertTrue(caps.registerEmailVerificationRequired)
        XCTAssertTrue(caps.registrationOpen)

        let resetResp = try Wire.decoder.decode(
            PasswordResetRequestResponse.self,
            from: Data("""
            {"ok":true,"cooldown_sec":60,"expires_in_sec":600}
            """.utf8)
        )
        XCTAssertTrue(resetResp.ok)
        XCTAssertEqual(resetResp.cooldownSec, 60)
        XCTAssertEqual(resetResp.expiresInSec, 600)

        let changeResp = try Wire.decoder.decode(
            ChangePasswordResponse.self,
            from: Data("""
            {"ok":true,"access_token":"acc-new","refresh_token":"ref-new","token_type":"Bearer","expires_in":900,"user":{"id":"u1","email":"alice@example.com","role":"user"}}
            """.utf8)
        )
        let auth = changeResp.toAuthResponse()
        XCTAssertEqual(auth.accessToken, "acc-new")
        XCTAssertEqual(auth.refreshToken, "ref-new")
        XCTAssertEqual(auth.expiresIn, 900)
        XCTAssertEqual(auth.user.email, "alice@example.com")

        let coolErr = ApiClient.parseApiError(
            status: 429,
            data: Data("""
            {"error":{"code":"cooldown_active","message":"please wait 42 seconds"},"retry_after_sec":42}
            """.utf8),
            retryAfterHeader: "40"
        )
        XCTAssertEqual(coolErr.status, 429)
        XCTAssertEqual(coolErr.code, "cooldown_active")
        XCTAssertEqual(coolErr.retryAfterSec, 42)

        let headerOnlyErr = ApiClient.parseApiError(
            status: 429,
            data: Data("""
            {"error":{"code":"cooldown_active","message":"please wait"}}
            """.utf8),
            retryAfterHeader: "35"
        )
        XCTAssertEqual(headerOnlyErr.code, "cooldown_active")
        XCTAssertEqual(headerOnlyErr.retryAfterSec, 35)

        let wrongCur = ApiClient.parseApiError(
            status: 401,
            data: Data("""
            {"error":{"code":"invalid_current_password","message":"current password is incorrect"}}
            """.utf8)
        )
        XCTAssertEqual(wrongCur.status, 401)
        XCTAssertEqual(wrongCur.code, "invalid_current_password")
        XCTAssertNil(wrongCur.retryAfterSec)
    }

    func testAgentHistoryMessagesDecodeAndRestoreReducer() throws {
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
        XCTAssertEqual(msg.type, AgentMessage.typeHistoryMessages)
        XCTAssertEqual(msg.hasMore, true)
        XCTAssertEqual(msg.totalMessages, 6)
        XCTAssertEqual(msg.messages?.count, 2)
        XCTAssertEqual(msg.messages?[1].tools.first?.name, "run_command")

        let agy = AgentDescriptor(id: "agy", name: "Antigravity CLI", kind: "agy", available: true, supportsStream: true, supportsPty: true)
        var st = AgentSessionState(agents: [agy], allowedRoots: ["/work"], selectedAgentId: "agy", selectedCwd: "/work")
        st = AgentStreamReducer.openHistory(state: st, item: AgentHistoryItem(agentId: "agy", cwd: "/work", conversationId: "conv-agy-1", title: "Pull Code"))
        st.pendingHistoryLoadRequestId = "req-hl-9"

        // Stale request id is ignored.
        let stale = AgentStreamReducer.reduce(state: st, message: AgentMessage(
            type: AgentMessage.typeHistoryMessages,
            requestId: "other-req",
            conversationId: "conv-agy-1",
            messages: [AgentHistoryMessage(role: "user", text: "stale")]
        ))
        XCTAssertTrue(stale.messages.isEmpty)

        // Matching response restores user + assistant messages.
        let restored = AgentStreamReducer.reduce(state: st, message: msg)
        XCTAssertNil(restored.pendingHistoryLoadRequestId)
        XCTAssertEqual(restored.messages.count, 2)
        XCTAssertEqual(restored.messages[0].role, .user)
        XCTAssertEqual(restored.messages[0].text, "Pull code and install DeskPeer")
        XCTAssertEqual(restored.messages[1].role, .assistant)
        XCTAssertEqual(restored.messages[1].text, "Installed cleanly.")
        XCTAssertEqual(restored.messages[1].tools.count, 1)

        // Live server-pushed refresh updates active external conversation in-place with streaming & running tool status.
        let liveRaw = Data("""
        {
          "type": "history_messages",
          "refresh": true,
          "in_progress": true,
          "agent_id": "codex",
          "conversation_id": "conv-agy-1",
          "messages": [
            {"role": "user", "text": "Pull code and install DeskPeer"},
            {
              "role": "assistant",
              "text": "Running tests…",
              "in_progress": true,
              "tools": [
                {"name": "file_change", "summary": "main.go", "status": "success"},
                {"name": "commandExecution", "summary": "go test ./...", "status": "running"}
              ]
            }
          ]
        }
        """.utf8)
        let liveMsg = try Wire.decoder.decode(AgentMessage.self, from: liveRaw)
        XCTAssertEqual(liveMsg.inProgress, true)
        let omittedInProgress = try Wire.decoder.decode(AgentMessage.self, from: Data(#"{"type":"history_messages","conversation_id":"conv-agy-1"}"#.utf8))
        XCTAssertNil(omittedInProgress.inProgress)

        // Mismatched non-refresh response (different conversationId, nil requestId) must NOT clear pendingHistoryLoadRequestId.
        let wrongConvInit = AgentStreamReducer.reduce(state: st, message: AgentMessage(
            type: AgentMessage.typeHistoryMessages,
            conversationId: "other-conv",
            messages: [AgentHistoryMessage(role: "user", text: "wrong")]
        ))
        XCTAssertEqual(wrongConvInit.pendingHistoryLoadRequestId, "req-hl-9")
        XCTAssertTrue(wrongConvInit.messages.isEmpty)

        let refreshed = AgentStreamReducer.reduce(state: restored, message: liveMsg)
        XCTAssertEqual(refreshed.messages.count, 2)
        XCTAssertTrue(refreshed.messages[1].isStreaming)
        XCTAssertEqual(refreshed.messages[1].text, "Running tests…")
        XCTAssertEqual(refreshed.messages[1].tools[1].status, .running)
        let summary = AgentToolActivityHelper.summarize(tools: refreshed.messages[1].tools, isStreaming: true)
        XCTAssertTrue(summary.contains("运行中") && summary.contains("已编辑 1 个文件") && summary.contains("已运行 1 条命令"))

        // Multi-file comma-joined summary counts distinct files and filters internal meta-tools.
        let multiTools = [
            AgentToolItem(id: "m1", name: "update_focus", summary: "focus", status: .succeeded),
            AgentToolItem(id: "m2", name: "update_steps", summary: "steps", status: .succeeded),
            AgentToolItem(id: "e1", name: "fileChange", summary: "a.go, b.go", status: .succeeded),
        ]
        XCTAssertEqual(AgentToolActivityHelper.visibleTools(multiTools).count, 1)
        let multiSummary = AgentToolActivityHelper.summarize(tools: multiTools, isStreaming: false)
        XCTAssertTrue(multiSummary.contains("已编辑 2 个文件"))

        // Trailing-user in_progress=true retains settled hist-1..hist-2 prefix, synthesizes hist-live placeholder, and anchors IDs to totalMessages.
        let userOnlyActive = AgentStreamReducer.reduce(state: refreshed, message: AgentMessage(
            type: AgentMessage.typeHistoryMessages,
            agentId: "codex",
            conversationId: "conv-agy-1",
            refresh: true,
            messages: [AgentHistoryMessage(role: "user", text: "Next task")],
            totalMessages: 10,
            inProgress: true
        ))
        XCTAssertEqual(userOnlyActive.messages.count, 4)
        XCTAssertEqual(userOnlyActive.messages[0].id, "hist-1")
        XCTAssertEqual(userOnlyActive.messages[1].id, "hist-2")
        XCTAssertFalse(userOnlyActive.messages[1].isStreaming)
        XCTAssertEqual(userOnlyActive.messages[2].id, "hist-10")
        XCTAssertEqual(userOnlyActive.messages[3].id, "hist-live")
        XCTAssertTrue(userOnlyActive.messages[3].isStreaming)

        // Completion push settles streaming=false while retaining hist-1..hist-2 prefix.
        let settled = AgentStreamReducer.reduce(state: userOnlyActive, message: AgentMessage(
            type: AgentMessage.typeHistoryMessages,
            agentId: "codex",
            conversationId: "conv-agy-1",
            refresh: true,
            messages: [
                AgentHistoryMessage(role: "user", text: "Next task"),
                AgentHistoryMessage(role: "assistant", text: "Done.", inProgress: false),
            ],
            totalMessages: 11,
            inProgress: false
        ))
        XCTAssertEqual(settled.messages.count, 4)
        XCTAssertEqual(settled.messages[3].id, "hist-11")
        XCTAssertFalse(settled.messages[3].isStreaming)

        // Active run & mismatched conversationId reject refresh pushes.
        var runningSt = settled
        runningSt.activeRunId = "run-local-1"
        XCTAssertEqual(AgentStreamReducer.reduce(state: runningSt, message: liveMsg).messages.count, settled.messages.count)
        let wrongConvRefresh = AgentStreamReducer.reduce(state: settled, message: AgentMessage(
            type: AgentMessage.typeHistoryMessages,
            conversationId: "wrong-conv",
            refresh: true,
            messages: [AgentHistoryMessage(role: "user", text: "leak")],
            inProgress: true
        ))
        XCTAssertEqual(wrongConvRefresh.messages[3].text, "Done.")

        // Starting a new chat ignores late refresh pushes from the previous conversation.
        let freshChat = AgentStreamReducer.startNewConversation(state: refreshed)
        let afterStaleRefresh = AgentStreamReducer.reduce(state: freshChat, message: liveMsg)
        XCTAssertTrue(afterStaleRefresh.messages.isEmpty)

        // Older host returning invalid_message for pending history_load is ignored silently.
        var oldHost = st
        oldHost = AgentStreamReducer.reduce(state: oldHost, message: AgentMessage(
            type: AgentMessage.typeError,
            requestId: "req-hl-9",
            error: "unknown agent message type",
            errorCode: "invalid_message"
        ))
        XCTAssertNil(oldHost.pendingHistoryLoadRequestId)
        XCTAssertNil(oldHost.errorBanner)
    }

    func testAgentModelEffortAndSlashCommands() throws {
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
        XCTAssertEqual(st.selectedAgent?.models.count, 2)
        XCTAssertEqual(st.selectedAgent?.slashCommands.count, 1)

        st = AgentStreamReducer.selectModel(state: st, model: "gpt-5.4")
        st = AgentStreamReducer.selectEffort(state: st, effort: "xhigh")
        XCTAssertEqual(st.selectedModel, "gpt-5.4")
        XCTAssertEqual(st.selectedEffort, "xhigh")

        st = AgentStreamReducer.selectModel(state: st, model: "gpt-5.4-mini")
        XCTAssertEqual(st.selectedModel, "gpt-5.4-mini")
        XCTAssertEqual(st.selectedEffort, "")

        st = AgentStreamReducer.selectAgent(state: st, agentId: "claude")
        XCTAssertEqual(st.selectedModel, "")
        st = AgentStreamReducer.selectAgent(state: st, agentId: "codex")
        XCTAssertEqual(st.selectedModel, "gpt-5.4-mini")

        let runWire = try Wire.encoder.encode(AgentMessage(type: AgentMessage.typeRun, model: "gpt-5.4", reasoningEffort: "xhigh"))
        let runDecoded = try Wire.decoder.decode(AgentMessage.self, from: runWire)
        XCTAssertEqual(runDecoded.model, "gpt-5.4")
        XCTAssertEqual(runDecoded.reasoningEffort, "xhigh")

        let matches = AgentSlashCommand.matchingAll("／", cliCommands: st.selectedAgent?.slashCommands ?? [])
        XCTAssertTrue(matches.contains(where: { $0.command == "/plan" && $0.isCli }))
        XCTAssertTrue(matches.contains(where: { $0.command == "/diff" && !$0.isCli }))
        let filtered = AgentSlashCommand.matchingAll("／pl", cliCommands: st.selectedAgent?.slashCommands ?? [])
        XCTAssertEqual(filtered.map(\.command), ["/plan"])
    }

    func testAgentMarkdownParser() {
        let sample = """
        ---

        ### 修复方案建议

        1. **方案 A（推荐，保持统一格式 `YYYY-MM-DD_HH-MM-SS-startup.log`） **
          - 归档时间戳改为取**被归档文件最后一条日志的写入时间**（跟踪 `lastWriteTime`）。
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
        XCTAssertEqual(blocks.count, 8)
        XCTAssertEqual(blocks[0], .horizontalRule)
        XCTAssertEqual(blocks[1], .heading(level: 3, text: "修复方案建议"))
        if case let .orderedItem(_, marker, text) = blocks[2] {
            XCTAssertEqual(marker, "1.")
            let spans = AgentMarkdownParser.parseInline(text)
            XCTAssertTrue(spans.contains(where: { $0.bold && $0.code && $0.text == "YYYY-MM-DD_HH-MM-SS-startup.log" }))
            XCTAssertFalse(spans.contains(where: { $0.text.contains("**") }))
        } else {
            XCTFail("expected ordered item")
        }
        if case let .taskItem(_, checked, text) = blocks[4] {
            XCTAssertTrue(checked)
            let spans = AgentMarkdownParser.parseInline(text)
            XCTAssertTrue(spans.contains(where: { $0.strike && $0.text == "旧逻辑" }))
            XCTAssertTrue(spans.contains(where: { $0.linkURL == "https://example.com" && $0.text == "文档" }))
        } else {
            XCTFail("expected task item")
        }
        XCTAssertEqual(blocks[7], .codeBlock(language: "swift", code: "print(\"ok\")"))
    }

    func testAgentProjectTree() {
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
        XCTAssertEqual(groups.count, 2)
        XCTAssertEqual(groups[0].name, "deskpeer")
        XCTAssertTrue(groups[0].isCurrent)
        XCTAssertEqual(groups[0].sessions.map(\.conversationId), ["c1", "c2"])
        XCTAssertEqual(groups[1].name, "gonavi")
        XCTAssertEqual(groups[1].sessions.map(\.conversationId), ["c3"])
        XCTAssertFalse(groups.contains(where: { $0.name == "other" || $0.name == "cross-agent-root" }))

        let cliOnly = AgentProjectTreeBuilder.build(state: st, originFilter: "cli")
        XCTAssertEqual(cliOnly.first?.sessions.map(\.conversationId), ["c2"])

        let searched = AgentProjectTreeBuilder.build(state: st, query: "GoNavi")
        XCTAssertEqual(searched.map(\.name), ["gonavi"])

        let emptyAgy = AgentSessionState(
            catalogLoaded: true,
            allowedRoots: ["/Users/alice/work/alpha", "/Users/alice/work/beta", "C:\\", "D:\\", "/"],
            discoveredWorkspaces: [],
            selectedAgentId: "agy"
        )
        XCTAssertEqual(AgentProjectTreeBuilder.build(state: emptyAgy).map(\.name), ["alpha", "beta"])

        let otherAgentOnly = AgentSessionState(
            catalogLoaded: true,
            allowedRoots: ["/Users/alice/work/alpha", "/Users/alice/work/beta"],
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice/work/other", agentIds: ["codex"], allowed: true, sessionCount: 1, lastUsedAt: 700),
            ],
            selectedAgentId: "agy"
        )
        XCTAssertTrue(AgentProjectTreeBuilder.build(state: otherAgentOnly).isEmpty)

        let umbrella = AgentSessionState(
            catalogLoaded: true,
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice", agentIds: ["claude"], allowed: true, sessionCount: 0, lastUsedAt: 0),
                AgentDiscoveredWorkspace(path: "/Users/alice/work/deskpeer", agentIds: ["claude"], allowed: true, sessionCount: 1, lastUsedAt: 100),
            ],
            selectedAgentId: "claude"
        )
        XCTAssertEqual(AgentProjectTreeBuilder.build(state: umbrella).map(\.name), ["deskpeer"])

        let archiveState = AgentSessionState(
            catalogLoaded: true,
            allowedRoots: ["/Users/alice/work/active", "/Users/alice/work/empty"],
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice/work/active", agentIds: ["codex"], allowed: true, sessionCount: 1, lastUsedAt: 200),
                AgentDiscoveredWorkspace(path: "/Users/alice/work/empty", agentIds: ["codex"], allowed: true, sessionCount: 0, lastUsedAt: 0),
            ],
            canManageRoots: true,
            recentSessions: [
                AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/active", conversationId: "active-1", title: "Active", updatedAt: 300),
                AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/old", conversationId: "archived-1", title: "Archived", updatedAt: 250, archived: true),
            ],
            selectedAgentId: "codex",
            selectedCwd: "/Users/alice/work/active"
        )
        XCTAssertEqual(AgentProjectTreeBuilder.build(state: archiveState).map(\.name), ["active", "empty"])
        XCTAssertEqual(AgentProjectTreeBuilder.build(state: archiveState, hideEmptyWorkspaces: true).map(\.name), ["active"])
        XCTAssertEqual(AgentProjectTreeBuilder.build(state: archiveState, archiveFilter: "archived").map(\.name), ["old"])
        XCTAssertEqual(
            Set(AgentProjectTreeBuilder.build(state: archiveState, archiveFilter: "all").map(\.name)),
            Set(["active", "empty", "old"])
        )
        var nonOwnerArchiveState = archiveState
        nonOwnerArchiveState.canManageRoots = false
        XCTAssertTrue(AgentProjectTreeBuilder.build(state: nonOwnerArchiveState, archiveFilter: "archived").isEmpty)
        let knownSessionCountState = AgentSessionState(
            catalogLoaded: true,
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "/Users/alice/work/has-history", agentIds: ["codex"], allowed: true, sessionCount: 3),
            ],
            selectedAgentId: "codex"
        )
        XCTAssertEqual(
            AgentProjectTreeBuilder.build(state: knownSessionCountState, hideEmptyWorkspaces: true).map(\.name),
            ["has-history"]
        )
        let mergedCatalog = AgentHistoryMerge.mergeCatalog(
            [AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/active", conversationId: "active-1", title: "Active")],
            existing: [AgentHistoryItem(agentId: "codex", cwd: "/Users/alice/work/old", conversationId: "archived-1", title: "Archived", archived: true)]
        )
        XCTAssertEqual(mergedCatalog.count, 2)
        XCTAssertTrue(mergedCatalog.contains(where: { $0.archived && $0.conversationId == "archived-1" }))

        XCTAssertEqual(AgentProjectTreeBuilder.currentConversationTitle(state: st), "Continue Open Code Session")
        XCTAssertEqual(AgentProjectTreeBuilder.formatRelativeAge(unixSec: 100_000 - 30, nowSec: 100_000), "now")
        XCTAssertEqual(AgentProjectTreeBuilder.formatRelativeAge(unixSec: 100_000 - 7200, nowSec: 100_000), "2h")
        XCTAssertEqual(AgentProjectTreeBuilder.formatRelativeAge(unixSec: 1_000_000 - 86_400 * 3, nowSec: 1_000_000), "3d")
    }

    func testWakeOutcomePolicyAndDiagnosticsDecoding() throws {
        let full = try Wire.decoder.decode(
            WakeDeviceResponse.self,
            from: Data(#"{"target_device_id":"win-1","mac_address":"AC:DE:48:11:22:33","relays_tried":1,"relays_succeeded":1,"results":[{"relay_device_id":"gw-1","relay_device_name":"iStoreOS","relay_role":"wol_relay","ok":true,"method":"l2+udp"}],"offline_gateways":["Lab"],"target_mac_wired":false,"wired_mac_available":"70:85:C2:11:22:33"}"#.utf8)
        )
        XCTAssertEqual(full.results.first?.relayRole, "wol_relay")
        XCTAssertEqual(full.offlineGateways, ["Lab"])
        XCTAssertEqual(full.targetMacWired, false)
        XCTAssertEqual(full.wiredMacAvailable, "70:85:C2:11:22:33")

        let wifiPC = Device(
            id: "win-1",
            name: "Home-PC",
            platform: "windows",
            macAddress: "AC:DE:48:11:22:33",
            macCandidates: [
                DeviceMACCandidate(mac: "AC:DE:48:11:22:33", interfaceName: "WLAN", wired: false, primary: true),
                DeviceMACCandidate(mac: "70:85:C2:11:22:33", interfaceName: "Ethernet", wired: true, primary: false),
            ]
        )
        XCTAssertTrue(wifiPC.isSelectedMacWireless)

        let okEval = WakeOutcomePolicy.evaluate(response: full, device: wifiPC)
        XCTAssertFalse(okEval.isError)
        XCTAssertEqual(okEval.succeededVia, "iStoreOS")
        XCTAssertTrue(okEval.offlineGateways.isEmpty, "succeeded gateway hides secondary offline gateways")
        XCTAssertTrue(okEval.wirelessMacWarning)

        let gwFailed = WakeOutcomePolicy.evaluate(
            response: WakeDeviceResponse(
                targetDeviceId: "win-1",
                macAddress: "AC:DE:48:11:22:33",
                relaysTried: 2,
                relaysSucceeded: 1,
                results: [
                    WakeRelayResult(relayDeviceId: "gw-1", relayDeviceName: "iStoreOS", relayRole: "wol_relay", ok: false, error: "timeout"),
                    WakeRelayResult(relayDeviceId: "peer-1", relayDeviceName: "Mac", relayRole: "target", ok: true, method: "udp"),
                ]
            ),
            device: wifiPC
        )
        XCTAssertTrue(gwFailed.isError)
        XCTAssertTrue(gwFailed.failedDetail.contains("iStoreOS: timeout"))
        XCTAssertTrue(gwFailed.wirelessMacWarning)
    }

    func testAgentHostFilesBrowseAndAttachReducer() throws {
        let raw = Data(#"{"type":"host_browse_result","request_id":"hb-1","cwd":"/repo","path":"/Users/me/Desktop","parent_path":"/Users/me","host_roots":[{"id":"workspace","label":"Workspace","path":"/repo","kind":"workspace"},{"id":"all_disks","label":"All Disks","kind":"all"}],"host_entries":[{"name":"shot.png","path":"/Users/me/Desktop/shot.png","size":2048,"is_image":true}]}"#.utf8)
        let msg = try Wire.decoder.decode(AgentMessage.self, from: raw)
        XCTAssertEqual(msg.parentPath, "/Users/me")
        XCTAssertEqual(msg.hostRoots?.count, 2)
        XCTAssertEqual(msg.hostEntries?.first?.isImage, true)

        var state = AgentSessionState(selectedCwd: "/repo", isLoadingHostBrowse: true, pendingHostBrowseRequestId: "hb-1")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typeHostBrowseResult, requestId: "hb-other", path: "/old"))
        XCTAssertTrue(state.isLoadingHostBrowse)
        state = AgentStreamReducer.reduce(state: state, message: msg)
        XCTAssertFalse(state.isLoadingHostBrowse)
        XCTAssertEqual(state.hostBrowsePath, "/Users/me/Desktop")
        XCTAssertEqual(state.hostBrowseEntries.count, 1)

        state.pendingAttachments = [
            AgentAttachmentItem(id: "up-h1", name: "shot.png", size: 2048, isImage: true, hostPath: "/Users/me/Desktop/shot.png", uploading: true),
        ]
        state = AgentStreamReducer.reduce(
            state: state,
            message: AgentMessage(type: AgentMessage.typeError, uploadId: "up-h1", error: "forbidden", errorCode: "path_forbidden")
        )
        XCTAssertTrue(state.pendingAttachments.isEmpty)
        XCTAssertNotNil(state.hostBrowseError)

        state.isLoadingHostBrowse = true
        state.pendingHostBrowseRequestId = "hb-old"
        state = AgentStreamReducer.reduce(
            state: state,
            message: AgentMessage(type: AgentMessage.typeError, requestId: "hb-old", error: "unknown agent message type \"host_browse\"", errorCode: "invalid_message")
        )
        XCTAssertFalse(state.isLoadingHostBrowse)
        XCTAssertTrue((state.hostBrowseError ?? "").contains("DeskPeer"))
    }

    func testRemoteImeAutoTriggerHostTextInputFocusAndWireDecoding() throws {
        let raw = Data(#"{"type":"input.text_focus","enabled":true}"#.utf8)
        let msg = try Wire.decoder.decode(ControlMessage.self, from: raw)
        XCTAssertEqual(msg.type, Wire.controlTextInputFocus)
        XCTAssertEqual(msg.enabled, true)

        var trigger = RemoteImeAutoTrigger()
        XCTAssertEqual(trigger.onTextInputFocus(focused: true, nowMs: 1_000), .none)
        XCTAssertEqual(
            trigger.onPrimaryTap(
                nowMs: 2_000,
                isTrackpad: false,
                currentCursorShape: "none",
                tapX: 0.5,
                tapY: 0.8,
                prevCursorX: 0.5,
                prevCursorY: 0.8
            ),
            .none
        )
        XCTAssertEqual(trigger.onTextInputFocus(focused: true, nowMs: 2_120), .openNow)
        XCTAssertEqual(trigger.onTextInputFocus(focused: true, nowMs: 2_180), .none)

        _ = trigger.onPrimaryTap(
            nowMs: 4_000,
            isTrackpad: false,
            currentCursorShape: "default",
            tapX: 0.3,
            tapY: 0.4,
            prevCursorX: 0.1,
            prevCursorY: 0.1
        )
        XCTAssertEqual(
            trigger.onTextInputFocus(focused: true, nowMs: 4_000 + Int64(RemoteImeAutoTrigger.awaitTextWindowMs) + 1),
            .none
        )
    }

    func testHevcAnnexBParserAndHostCodecRecommendation() throws {
        // 1. H.265 Main profile SDP parameters must match Pion HEVCMainFmtp (profile-id=1, tier-flag=0, tx-mode=SRST).
        XCTAssertEqual(VideoCodecNegotiation.h265CodecParameters["profile-id"], "1")
        XCTAssertEqual(VideoCodecNegotiation.h265CodecParameters["tier-flag"], "0")
        XCTAssertEqual(VideoCodecNegotiation.h265CodecParameters["tx-mode"], "SRST")

        // 2. Annex-B HEVC keyframe parsing (mixed 4-byte/3-byte start codes, trailing zero padding on VPS, AUD skipped, IDR -> HVCC).
        let vps = Data([0x40, 0x01, 0x0c, 0x01, 0xff, 0xff, 0x01, 0x60])
        let sps = Data([0x42, 0x01, 0x01, 0x01, 0x60, 0x00, 0x00, 0x03])
        let pps = Data([0x44, 0x01, 0xc1, 0x72, 0x86, 0x0c, 0x42, 0x24])
        let aud = Data([0x46, 0x01, 0x50]) // type 35 -> skipped
        let idr = Data([0x26, 0x01, 0xaf, 0x11, 0x22, 0x33]) // type 19 (IDR_W_RADL)

        var keyAnnexB = Data()
        keyAnnexB.append(contentsOf: [0x00, 0x00, 0x00, 0x01])
        keyAnnexB.append(vps)
        keyAnnexB.append(contentsOf: [0x00]) // extra Annex-B trailing zero padding before next start code
        keyAnnexB.append(contentsOf: [0x00, 0x00, 0x01])
        keyAnnexB.append(sps)
        keyAnnexB.append(contentsOf: [0x00, 0x00, 0x00, 0x01])
        keyAnnexB.append(pps)
        keyAnnexB.append(contentsOf: [0x00, 0x00, 0x00, 0x01])
        keyAnnexB.append(aud)
        keyAnnexB.append(contentsOf: [0x00, 0x00, 0x00, 0x01])
        keyAnnexB.append(idr)

        let parsedKey = VideoCodecConfigParser.parseHEVCAnnexBFrame(keyAnnexB)
        XCTAssertEqual(parsedKey.vps, vps)
        XCTAssertEqual(parsedKey.sps, sps)
        XCTAssertEqual(parsedKey.pps, pps)
        XCTAssertTrue(parsedKey.containsIRAP)
        XCTAssertTrue(parsedKey.hasVCLSlice)
        var expectedHvcc = Data([0x00, 0x00, 0x00, UInt8(idr.count)])
        expectedHvcc.append(idr)
        XCTAssertEqual(parsedKey.hvccPayload, expectedHvcc)

        // Delta frame (TRAIL_R, type 1)
        let trail = Data([0x02, 0x01, 0xaa, 0xbb])
        var deltaAnnexB = Data([0x00, 0x00, 0x00, 0x01])
        deltaAnnexB.append(trail)
        let parsedDelta = VideoCodecConfigParser.parseHEVCAnnexBFrame(deltaAnnexB)
        XCTAssertNil(parsedDelta.vps)
        XCTAssertNil(parsedDelta.sps)
        XCTAssertNil(parsedDelta.pps)
        XCTAssertFalse(parsedDelta.containsIRAP)
        XCTAssertTrue(parsedDelta.hasVCLSlice)
        XCTAssertEqual(parsedDelta.hvccPayload, Data([0x00, 0x00, 0x00, 0x04, 0x02, 0x01, 0xaa, 0xbb]))

        // Non-Annex-B input safely returns empty and requests keyframe when needed
        let parsedCorrupt = VideoCodecConfigParser.parseHEVCAnnexBFrame(Data([0x12, 0x34, 0x56, 0x78, 0x9a]))
        XCTAssertEqual(parsedCorrupt, ParsedHEVCAnnexBFrame())
        XCTAssertEqual(parsedKey.preDecodeAction(isKeyframe: true, hasActiveSession: false), .decode)
        XCTAssertEqual(parsedDelta.preDecodeAction(isKeyframe: false, hasActiveSession: true), .decode)
        XCTAssertEqual(parsedCorrupt.preDecodeAction(isKeyframe: true, hasActiveSession: true), .requestKeyframe)
        XCTAssertEqual(parsedCorrupt.preDecodeAction(isKeyframe: false, hasActiveSession: false), .requestKeyframe)
        XCTAssertEqual(parsedCorrupt.preDecodeAction(isKeyframe: false, hasActiveSession: true), .acceptWithoutDecode)

        // Parameter sets + SEI without VCL slice must not be fed to VTDecompressionSession
        let sei = Data([0x4e, 0x01, 0x05, 0x01, 0xaa]) // PREFIX_SEI_NUT (type 39)
        var paramsAndSei = Data([0x00, 0x00, 0x00, 0x01])
        paramsAndSei.append(vps)
        paramsAndSei.append(contentsOf: [0x00, 0x00, 0x00, 0x01])
        paramsAndSei.append(sei)
        let parsedParamsSei = VideoCodecConfigParser.parseHEVCAnnexBFrame(paramsAndSei)
        XCTAssertFalse(parsedParamsSei.hasVCLSlice)
        XCTAssertFalse(parsedParamsSei.hvccPayload.isEmpty)
        XCTAssertEqual(parsedParamsSei.preDecodeAction(isKeyframe: true, hasActiveSession: false), .acceptWithoutDecode)

        var seiOnly = Data([0x00, 0x00, 0x00, 0x01])
        seiOnly.append(sei)
        let parsedSeiOnly = VideoCodecConfigParser.parseHEVCAnnexBFrame(seiOnly)
        XCTAssertFalse(parsedSeiOnly.hasVCLSlice)
        XCTAssertEqual(parsedSeiOnly.preDecodeAction(isKeyframe: false, hasActiveSession: false), .requestKeyframe)
        XCTAssertEqual(parsedSeiOnly.preDecodeAction(isKeyframe: false, hasActiveSession: true), .acceptWithoutDecode)

        // 3. Host hardware-encoder & local decode HEVC recommendation policy
        let macHwEncoders: [VideoCodec] = [.hevc, .h264]
        let negotiated: [VideoCodec] = [.hevc, .av1, .h264, .vp9, .vp8]

        // MacBook Pro (CPU AV1) + A17+ iPhone (HW AV1 decode): warn host software AV1
        let recMacA17 = VideoCodecNegotiation.resolveHostCodecRecommendation(
            selectedCodec: .av1,
            activeCodec: .av1,
            negotiatedCodecs: negotiated,
            remoteHardwareEncoders: macHwEncoders,
            localHardwareDecodeCodecs: [.hevc, .av1, .h264]
        )
        XCTAssertEqual(
            recMacA17,
            HostCodecRecommendation(activeCodec: .av1, hostUsesSoftwareEncoding: true, localUsesSoftwareDecode: false)
        )

        // MacBook Pro (CPU AV1) + pre-A17 iPhone (SW AV1 decode): warn both
        let recMacPreA17 = VideoCodecNegotiation.resolveHostCodecRecommendation(
            selectedCodec: .av1,
            activeCodec: .av1,
            negotiatedCodecs: negotiated,
            remoteHardwareEncoders: macHwEncoders,
            localHardwareDecodeCodecs: [.hevc, .h264]
        )
        XCTAssertEqual(
            recMacPreA17,
            HostCodecRecommendation(activeCodec: .av1, hostUsesSoftwareEncoding: true, localUsesSoftwareDecode: true)
        )

        // RTX 4090 (HW AV1) + A17+ iPhone (HW AV1 decode): no warning
        XCTAssertNil(
            VideoCodecNegotiation.resolveHostCodecRecommendation(
                selectedCodec: .av1,
                activeCodec: .av1,
                negotiatedCodecs: negotiated,
                remoteHardwareEncoders: [.hevc, .av1, .h264],
                localHardwareDecodeCodecs: [.hevc, .av1, .h264]
            )
        )

        // Legacy host omitting hardware_encoders: never mislabel AV1 on A17+
        XCTAssertNil(
            VideoCodecNegotiation.resolveHostCodecRecommendation(
                selectedCodec: .av1,
                activeCodec: .av1,
                negotiatedCodecs: negotiated,
                remoteHardwareEncoders: [],
                localHardwareDecodeCodecs: [.hevc, .av1, .h264]
            )
        )

        // Already on HEVC or HEVC not negotiated: no recommendation
        XCTAssertNil(
            VideoCodecNegotiation.resolveHostCodecRecommendation(
                selectedCodec: .hevc,
                activeCodec: .hevc,
                negotiatedCodecs: negotiated,
                remoteHardwareEncoders: macHwEncoders,
                localHardwareDecodeCodecs: [.hevc, .h264]
            )
        )
        XCTAssertNil(
            VideoCodecNegotiation.resolveHostCodecRecommendation(
                selectedCodec: .av1,
                activeCodec: .av1,
                negotiatedCodecs: [.av1, .h264, .vp9],
                remoteHardwareEncoders: macHwEncoders,
                localHardwareDecodeCodecs: [.hevc, .h264]
            )
        )
    }

    func testSoftwareFrameUploadRingRetiresSlotsUntilGPUFinishes() throws {
        var ring = SoftwareFrameUploadRing(capacity: 3)
        XCTAssertEqual(ring.freeSlotCount, 3)

        let first = try XCTUnwrap(ring.acquire())
        let second = try XCTUnwrap(ring.acquire())
        let third = try XCTUnwrap(ring.acquire())
        XCTAssertEqual(Set([first, second, third]).count, 3)
        XCTAssertNil(ring.acquire())
        XCTAssertEqual(ring.freeSlotCount, 0)

        ring.cancelAcquire(third)
        XCTAssertEqual(ring.freeSlotCount, 1)
        XCTAssertEqual(try XCTUnwrap(ring.acquire()), third)
        XCTAssertEqual(ring.freeSlotCount, 0)
        ring.cancelAcquire(third)
        XCTAssertEqual(ring.freeSlotCount, 1)

        ring.activate(first)
        XCTAssertEqual(ring.activeSlot, first)
        XCTAssertEqual(ring.freeSlotCount, 1)

        // An active upload slot sampled by two command buffers must stay
        // retired after the next frame replaces it until both GPU reads finish.
        ring.retainForDraw(first)
        ring.retainForDraw(first)
        ring.activate(second)
        XCTAssertEqual(ring.activeSlot, second)
        XCTAssertEqual(ring.freeSlotCount, 1)
        XCTAssertFalse(ring.releaseAfterDraw(first))
        XCTAssertEqual(ring.freeSlotCount, 1)
        XCTAssertTrue(ring.releaseAfterDraw(first))
        XCTAssertEqual(ring.freeSlotCount, 2)

        // Switching to a hardware NV12 frame retires the active software slot,
        // but still waits for its in-flight draw before allowing reuse.
        ring.retainForDraw(second)
        XCTAssertFalse(ring.clearActive())
        XCTAssertNil(ring.activeSlot)
        XCTAssertEqual(ring.freeSlotCount, 2)
        XCTAssertTrue(ring.releaseAfterDraw(second))
        XCTAssertEqual(ring.freeSlotCount, 3)

        // Replacing an idle active slot frees it immediately.
        let idle = try XCTUnwrap(ring.acquire())
        ring.activate(idle)
        let replacement = try XCTUnwrap(ring.acquire())
        XCTAssertTrue(ring.activate(replacement))
        XCTAssertEqual(ring.activeSlot, replacement)
        XCTAssertEqual(ring.freeSlotCount, 2)
    }

    func testAgentUpgradeProtocolAndReducerRoundTrip() throws {
        let catalogJson = Data("""
        {
          "type": "catalog",
          "catalog": {
            "agents": [
              {"id": "opencode", "name": "OpenCode", "kind": "opencode", "available": true, "supports_stream": true, "supports_acp": true, "supports_images": true},
              {"id": "claude", "name": "Claude Code", "kind": "claude", "available": true, "supports_stream": true}
            ],
            "allowed_roots": ["/repo"],
            "default_agent_id": "opencode",
            "default_cwd": "/repo",
            "can_manage_agents": true,
            "allow_external_guest": false,
            "agent_enabled": true,
            "recent_sessions": [
              {"agent_id": "opencode", "cwd": "/repo", "conversation_id": "c1", "title": "Older", "updated_at": 100},
              {"agent_id": "opencode", "cwd": "/repo", "conversation_id": "c2", "title": "Newer", "updated_at": 200}
            ]
          }
        }
        """.utf8)
        let catMsg = try Wire.decoder.decode(AgentMessage.self, from: catalogJson)
        var st = AgentStreamReducer.reduce(state: AgentSessionState(), message: catMsg)
        XCTAssertTrue(st.canManageAgents)
        XCTAssertEqual(st.selectedAgentId, "opencode")
        XCTAssertEqual(st.agents.first?.supportsAcp, true)

        let manageRes = AgentMessage(type: AgentMessage.typeManageAgentResult, ok: true, message: "Saved")
        st = AgentStreamReducer.reduce(state: st, message: manageRes)
        XCTAssertFalse(st.manageBusy)
        XCTAssertEqual(st.manageStatus, "Saved")

        let gitStatusMsg = AgentMessage(
            type: AgentMessage.typeGitStatusResult,
            gitStatus: AgentGitStatus(isGitRepo: true, branch: "feat", stagedFiles: ["a.swift"], dirty: true)
        )
        st = AgentStreamReducer.reduce(state: st, message: gitStatusMsg)
        XCTAssertEqual(st.gitStatus?.stagedFiles, ["a.swift"])

        let arenaMsg = AgentMessage(
            type: AgentMessage.typeArenaResult,
            ok: true,
            arenaEntries: [AgentArenaEntry(agentId: "opencode", branch: "deskpeer/wt-1", status: "running")]
        )
        st = AgentStreamReducer.reduce(state: st, message: arenaMsg)
        XCTAssertEqual(st.arenaEntries.count, 1)

        let wtMsg = AgentMessage(
            type: AgentMessage.typeWorktreeListResult,
            worktrees: [AgentWorktreeInfo(id: "wt1", path: "/repo/.wt/1", branch: "deskpeer/wt-1", additions: 5)]
        )
        st = AgentStreamReducer.reduce(state: st, message: wtMsg)
        XCTAssertEqual(st.worktrees.first?.additions, 5)

        let ctxMsg = AgentMessage(
            type: AgentMessage.typeWorkspaceContextResult,
            workspaceContext: AgentWorkspaceContext(
                cwd: "/repo",
                isGitRepo: true,
                branch: "feat",
                ruleFiles: [AgentWorkspaceRuleFile(name: "AGENTS.md", relPath: "AGENTS.md")],
                mcpServerNames: ["deskpeer"],
                skills: ["deskpeer"]
            )
        )
        st = AgentStreamReducer.reduce(state: st, message: ctxMsg)
        XCTAssertEqual(st.workspaceContext?.mcpServerNames, ["deskpeer"])

        let pinMsg = AgentMessage(
            type: AgentMessage.typeSessionMetaResult,
            agentId: "opencode",
            conversationId: "c1",
            pinned: true
        )
        st = AgentStreamReducer.reduce(state: st, message: pinMsg)
        XCTAssertEqual(st.recentSessions.first?.conversationId, "c1")
        XCTAssertEqual(st.recentSessions.first?.pinned, true)

        let delMsg = AgentMessage(
            type: AgentMessage.typeSessionMetaResult,
            agentId: "opencode",
            conversationId: "c2",
            deleted: true
        )
        st = AgentStreamReducer.reduce(state: st, message: delMsg)
        XCTAssertEqual(st.recentSessions.count, 1)

        let md = AgentTranscriptFormatter.markdown(from: st)
        XCTAssertTrue(md.contains("# DeskPeer AI Agent Transcript"))

        // Generic AgentMsgError resets modal busy/loading flags & routes modal errors by requestId prefix.
        st.manageBusy = true
        st.isLoadingGitStatus = true
        st.gitActionBusy = true
        st.arenaRunning = true
        st.isLoadingWorktrees = true
        st.worktreeActionBusy = true
        st.isLoadingWorkspaceContext = true
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(type: AgentMessage.typeError, requestId: "mgr-abc", error: "Owner only", errorCode: "forbidden")
        )
        XCTAssertFalse(st.manageBusy)
        XCTAssertFalse(st.isLoadingGitStatus)
        XCTAssertFalse(st.gitActionBusy)
        XCTAssertFalse(st.arenaRunning)
        XCTAssertFalse(st.isLoadingWorktrees)
        XCTAssertFalse(st.worktreeActionBusy)
        XCTAssertFalse(st.isLoadingWorkspaceContext)
        XCTAssertNotNil(st.manageError)

        // Arena contestant turn_done updates arenaEntries without adding main chat bubbles.
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeArenaResult,
                ok: true,
                arenaEntries: [AgentArenaEntry(agentId: "opencode", taskId: "arena-1-oc", runId: "arena-1-oc", status: "running")]
            )
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "arena-1-oc",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, exitCode: 0)
            )
        )
        XCTAssertEqual(st.arenaEntries.first?.status, "done")
        XCTAssertTrue(st.messages.isEmpty)

        // Context reset clears queuedPrompts & pendingSteerPrompt.
        st.queuedPrompts = ["q1"]
        st.pendingSteerPrompt = "s1"
        st = AgentStreamReducer.startNewConversation(state: st)
        XCTAssertTrue(st.queuedPrompts.isEmpty)
        XCTAssertEqual(st.pendingSteerPrompt, "")
    }

    func testAgentTopBarSubtitleFormatsContextWithoutDuplicatingTitle() {
        let claude = AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true)
        let full = AgentSessionState(
            agents: [claude],
            recentSessions: [
                AgentHistoryItem(agentId: "claude", cwd: "/work/deskpeer", conversationId: "c1", title: "Fix layout", updatedAt: 100)
            ],
            selectedAgentId: "claude",
            selectedCwd: "/work/deskpeer",
            conversationId: "c1"
        )
        XCTAssertEqual(AgentProjectTreeBuilder.currentTopBarSubtitle(state: full), "Claude Code · deskpeer")

        let agentOnly = AgentSessionState(
            agents: [claude],
            selectedAgentId: "claude",
            selectedCwd: "",
            messages: [AgentChatMessage(id: "u1", role: .user, text: "Hello")]
        )
        XCTAssertEqual(AgentProjectTreeBuilder.currentTopBarSubtitle(state: agentOnly), "Claude Code")

        let agentFallbackTitle = AgentSessionState(
            agents: [claude],
            selectedAgentId: "claude",
            selectedCwd: ""
        )
        XCTAssertEqual(AgentProjectTreeBuilder.currentTopBarSubtitle(state: agentFallbackTitle), "")

        let workspaceFallback = AgentSessionState(
            selectedAgentId: "",
            selectedCwd: "/work/deskpeer"
        )
        XCTAssertEqual(AgentProjectTreeBuilder.currentTopBarSubtitle(state: workspaceFallback), "")

        let workspaceWithTitle = AgentSessionState(
            selectedAgentId: "",
            selectedCwd: "/work/deskpeer",
            messages: [AgentChatMessage(id: "u1", role: .user, text: "Inspect tests")]
        )
        XCTAssertEqual(AgentProjectTreeBuilder.currentTopBarSubtitle(state: workspaceWithTitle), "deskpeer")
    }

    func testAgentLiveProgressHelpersAndCancelledTurnState() {
        XCTAssertEqual(
            AgentLiveProgressHelper.unwrapShellCommand(#""C:\Program Files\PowerShell\7\pwsh.exe" -Command 'git status'"#),
            "git status"
        )
        XCTAssertEqual(
            AgentLiveProgressHelper.unwrapShellCommand(#"/bin/zsh -lc 'go test ./...'"#),
            "go test ./..."
        )
        let disp = AgentLiveProgressHelper.displayTool(
            AgentToolItem(
                id: "c1",
                name: "commandExecution",
                summary: #"cmd.exe /c "git diff --stat""#,
                status: .running
            )
        )
        XCTAssertEqual(disp.name, "Shell")
        XCTAssertEqual(disp.summary, "git diff --stat")

        let preview = AgentLiveProgressHelper.liveTailPreview("a\nb\nc\nd\ne", maxLines: 2, maxChars: 80)
        XCTAssertTrue(preview.hasPrefix("… "))
        XCTAssertTrue(preview.contains("d") && preview.contains("e") && !preview.contains("b"))
        XCTAssertEqual(AgentLiveProgressHelper.formatElapsed(seconds: 0), "")
        XCTAssertEqual(AgentLiveProgressHelper.formatElapsed(seconds: 12), "12s")
        XCTAssertEqual(AgentLiveProgressHelper.formatElapsed(seconds: 65), "1m 05s")

        let codex = AgentDescriptor(id: "codex", name: "Codex", available: true, supportsStream: true)
        var st = AgentSessionState(agents: [codex], selectedAgentId: "codex", selectedCwd: "/work")
        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "r-live", prompt: "Check repo")
        XCTAssertEqual(st.messages.last?.activePhase, "starting")
        XCTAssertNotNil(st.messages.last?.startedAt)

        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindThinkingDelta, text: "Inspecting"))
        )
        XCTAssertEqual(st.messages.last?.activePhase, "thinking")
        XCTAssertTrue(AgentLiveProgressHelper.liveActivityText(for: st.messages.last!).contains("思考"))

        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "r-live",
                event: AgentStreamEvent(
                    kind: AgentStreamEvent.kindToolStart,
                    toolId: "t1",
                    toolName: "commandExecution",
                    toolSummary: #""C:\Program Files\PowerShell\7\pwsh.exe" -Command 'git status'"#
                )
            )
        )
        XCTAssertEqual(st.messages.last?.activePhase, "tool")
        XCTAssertTrue(AgentLiveProgressHelper.liveActivityText(for: st.messages.last!).contains("git status"))

        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(type: AgentMessage.typeEvent, runId: "r-live", event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, status: "cancelled"))
        )
        XCTAssertFalse(st.messages.last!.isStreaming)
        XCTAssertEqual(st.messages.last?.activePhase, "")
        XCTAssertTrue(st.messages.last!.isCancelled)
        XCTAssertEqual(st.messages.last?.tools.first?.status, .failed)
    }

    func testBatchAMultiTurnTaskIdWorktreeSyncEscalationAndDirsHistoryRequestGuard() throws {
        // 1. SessionKind.portForward wire parity + Permissions.forSessionKind guest escalation mapping
        XCTAssertEqual(SessionKind.normalize("port_forward"), .portForward)
        XCTAssertEqual(SessionKind.normalize(" PORT_FORWARD "), .portForward)
        let filesEsc = Permissions.forSessionKind(.files)
        XCTAssertTrue(filesEsc.files && !filesEsc.agentCLI && !filesEsc.screen)
        let shellEsc = Permissions.forSessionKind(.shell)
        XCTAssertTrue(shellEsc.terminal && !shellEsc.agentCLI && !shellEsc.screen)
        let desktopEsc = Permissions.forSessionKind(.desktop)
        XCTAssertTrue(desktopEsc.screen && desktopEsc.mouse && desktopEsc.keyboard && desktopEsc.files && !desktopEsc.agentCLI)
        let pfEsc = Permissions.forSessionKind(.portForward)
        XCTAssertTrue(pfEsc.portForward && !pfEsc.agentCLI && !pfEsc.screen)

        // 2. P0-1 Multi-turn activeTaskId / lastSeq lifecycle: Turn 2 must get its own taskId and accept seq=1..N
        let claude = AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true)
        let codex = AgentDescriptor(id: "codex", name: "Codex", available: true, supportsStream: true)
        var st = AgentSessionState(
            catalogLoaded: true,
            agents: [claude, codex],
            allowedRoots: ["/repo", "/repo2"],
            selectedAgentId: "claude",
            selectedCwd: "/repo",
            useWorktree: true
        )

        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "run-1", prompt: "Turn 1")
        XCTAssertEqual(st.activeRunId, "run-1")
        XCTAssertEqual(st.activeTaskId, "run-1")
        XCTAssertEqual(st.lastSeq, 0)

        // Single-run worktree event populates activeWorktreePath / activeWorktreeBranch & effectiveInspectionCwd
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-1",
                cwd: "/repo/.deskpeer-worktrees/wt-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindStatus, status: "Isolated Git worktree ready: dp/wt-1", seq: 1),
                taskId: "run-1",
                seq: 1,
                branch: "dp/wt-1",
                worktreePath: "/repo/.deskpeer-worktrees/wt-1"
            )
        )
        XCTAssertEqual(st.activeWorktreePath, "/repo/.deskpeer-worktrees/wt-1")
        XCTAssertEqual(st.activeWorktreeBranch, "dp/wt-1")
        XCTAssertEqual(st.effectiveInspectionCwd, "/repo/.deskpeer-worktrees/wt-1")

        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "conv-1", seq: 15),
                taskId: "run-1",
                seq: 15
            )
        )
        XCTAssertNil(st.activeRunId)
        XCTAssertTrue(st.discardedRunIds.contains("run-1"))
        XCTAssertEqual(st.lastSeq, 15)
        // Worktree remains inspectable after Turn 1 finishes until applied/removed or switched
        XCTAssertEqual(st.effectiveInspectionCwd, "/repo/.deskpeer-worktrees/wt-1")

        // Turn 2 in the same conversation updates activeTaskId to run-2 and resets lastSeq to 0
        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "run-2", prompt: "Turn 2")
        XCTAssertEqual(st.activeRunId, "run-2")
        XCTAssertEqual(st.activeTaskId, "run-2")
        XCTAssertEqual(st.lastSeq, 0)

        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-2",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Turn 2 live reply", seq: 1),
                taskId: "run-2",
                seq: 1
            )
        )
        XCTAssertEqual(st.messages.last?.text, "Turn 2 live reply")

        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-2",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "conv-1", seq: 2),
                taskId: "run-2",
                seq: 2
            )
        )
        XCTAssertNil(st.activeRunId)
        XCTAssertFalse(st.messages.last!.isStreaming)

        // Worktree apply/remove clears activeWorktreePath back to selectedCwd
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeWorktreeActionResult,
                cwd: "/repo",
                ok: true,
                message: "Applied worktree",
                worktreePath: "/repo/.deskpeer-worktrees/wt-1",
                worktrees: []
            )
        )
        XCTAssertEqual(st.activeWorktreePath, "")
        XCTAssertEqual(st.effectiveInspectionCwd, "/repo")

        // Conversation/workspace/agent switches all reset activeTaskId, lastSeq, and activeWorktreePath
        st.activeWorktreePath = "/repo/.deskpeer-worktrees/wt-2"
        let newChat = AgentStreamReducer.startNewConversation(state: st)
        XCTAssertNil(newChat.activeTaskId)
        XCTAssertEqual(newChat.lastSeq, 0)
        XCTAssertEqual(newChat.activeWorktreePath, "")

        let openedHist = AgentStreamReducer.openHistory(
            state: st,
            item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-hist", title: "Old")
        )
        XCTAssertNil(openedHist.activeTaskId)
        XCTAssertEqual(openedHist.lastSeq, 0)
        XCTAssertEqual(openedHist.activeWorktreePath, "")

        let switchedWs = AgentStreamReducer.selectWorkspace(state: st, cwd: "/repo2")
        XCTAssertNil(switchedWs.activeTaskId)
        XCTAssertEqual(switchedWs.lastSeq, 0)
        XCTAssertEqual(switchedWs.activeWorktreePath, "")

        let switchedAg = AgentStreamReducer.selectAgent(state: st, agentId: "codex")
        XCTAssertNil(switchedAg.activeTaskId)
        XCTAssertEqual(switchedAg.lastSeq, 0)
        XCTAssertEqual(switchedAg.activeWorktreePath, "")

        // 3. Concurrent typeDirs / list_dirs error must NOT wipe pendingHistoryLoadRequestId
        var histSt = openedHist
        histSt.pendingHistoryLoadRequestId = "hist-req-42"
        histSt.pendingListDirsRequestId = "dirs-req-1"
        histSt = AgentStreamReducer.reduce(
            state: histSt,
            message: AgentMessage(type: AgentMessage.typeDirs, requestId: "dirs-req-1", cwd: "/repo", dirs: [])
        )
        XCTAssertEqual(histSt.pendingHistoryLoadRequestId, "hist-req-42")

        histSt.pendingListDirsRequestId = "dirs-req-2"
        histSt = AgentStreamReducer.reduce(
            state: histSt,
            message: AgentMessage(type: AgentMessage.typeError, requestId: "dirs-req-2", error: "dir error", errorCode: "not_found")
        )
        XCTAssertEqual(histSt.pendingHistoryLoadRequestId, "hist-req-42")
    }

    func testBatchBTotalToolsPrefixRetentionExternalWatchReconnectClassifierMultiApprovalsAndProjectTree() throws {
        // 1. total_tools wire decode + ID anchoring + prefix retention + empty-refresh guard + externalInProgress
        let rawHm = Data(#"{"role":"assistant","text":"working","total_tools":90,"in_progress":true,"tools":[{"name":"edit_file","summary":"./src/a.swift","status":"running"}]}"#.utf8)
        let decodedHm = try Wire.decoder.decode(AgentHistoryMessage.self, from: rawHm)
        XCTAssertEqual(decodedHm.totalTools, 90)

        let claude = AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true)
        var st = AgentSessionState(
            catalogLoaded: true,
            agents: [claude],
            allowedRoots: ["/repo"],
            canManageRoots: true,
            selectedAgentId: "claude",
            selectedCwd: "/repo",
            conversationId: "conv-live"
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                conversationId: "conv-live",
                messages: [
                    AgentHistoryMessage(role: "user", text: "Turn 1"),
                    AgentHistoryMessage(role: "assistant", text: "Reply 1"),
                    decodedHm
                ],
                totalMessages: 3,
                inProgress: true
            )
        )
        XCTAssertTrue(st.externalInProgress)
        XCTAssertEqual(st.messages.map(\.id), ["hist-1", "hist-2", "hist-3"])
        XCTAssertEqual(st.messages.last?.tools.first?.id, "ht-3-90")

        // Prefix retention when refresh=true drops front messages (msgBaseOffset = 2)
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                conversationId: "conv-live",
                refresh: true,
                messages: [
                    AgentHistoryMessage(
                        role: "assistant",
                        text: "Updated tail",
                        tools: [AgentHistoryToolItem(name: "edit_file", summary: "src/b.swift", status: "running")],
                        totalTools: 91,
                        inProgress: true
                    )
                ],
                totalMessages: 3,
                inProgress: true
            )
        )
        XCTAssertEqual(st.messages.map(\.id), ["hist-1", "hist-2", "hist-3"])
        XCTAssertEqual(st.messages.last?.tools.first?.id, "ht-3-91")

        // Empty refresh=true preserves messages and settles externalInProgress when inProgress=false
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                conversationId: "conv-live",
                refresh: true,
                messages: [],
                inProgress: false
            )
        )
        XCTAssertEqual(st.messages.count, 3)
        XCTAssertFalse(st.externalInProgress)
        XCTAssertFalse(st.messages.last!.isStreaming)

        // Takeover while external hist-live is streaming removes hist-live and settles prior hist-* bubbles
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                conversationId: "conv-live",
                refresh: true,
                messages: [AgentHistoryMessage(role: "user", text: "Turn 2")],
                totalMessages: 4,
                inProgress: true
            )
        )
        XCTAssertEqual(st.messages.last?.id, "hist-live")
        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "takeover-1", prompt: "Take over")
        XCTAssertFalse(st.externalInProgress)
        XCTAssertFalse(st.messages.contains(where: { $0.id == "hist-live" }))
        XCTAssertTrue(st.messages.filter { $0.runId.isEmpty }.allSatisfy { !$0.isStreaming })

        // 2. prepareForReconnect preserves non-cancelled message & running tools when activeTaskId exists, and task_subscribed restores isStreaming
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "takeover-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t1", toolName: "terminal", toolSummary: "/bin/zsh -lc 'go test'", seq: 1),
                taskId: "takeover-1",
                seq: 1
            )
        )
        let reconnecting = AgentStreamReducer.prepareForReconnect(state: st)
        let pausedMsg = reconnecting.messages.last!
        XCTAssertFalse(pausedMsg.isCancelled)
        XCTAssertEqual(pausedMsg.tools.first?.status, .running)

        let resub = AgentStreamReducer.reduce(
            state: reconnecting,
            message: AgentMessage(
                type: AgentMessage.typeTaskSubscribed,
                taskId: "takeover-1",
                task: AgentTaskSummary(taskId: "takeover-1", runId: "takeover-1", agentId: "claude", cwd: "/repo", status: "running")
            )
        )
        XCTAssertTrue(resub.messages.last!.isStreaming)
        XCTAssertFalse(resub.messages.last!.isCancelled)
        XCTAssertEqual(resub.activeRunId, "takeover-1")

        // 3. Multi-approval list, tool classifier/summary/unwrap parity, LocalizeAgentStatus, and ProjectTree pinned sort + allowedRoots
        var multi = resub
        multi = AgentStreamReducer.reduce(
            state: multi,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "takeover-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindApprovalRequest, seq: 2, approval: AgentApprovalRequest(id: "a1", title: "First")),
                taskId: "takeover-1",
                seq: 2
            )
        )
        multi = AgentStreamReducer.reduce(
            state: multi,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "takeover-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindApprovalResolved, seq: 3, approval: AgentApprovalRequest(id: "a1", title: "First", decision: "allow_once")),
                taskId: "takeover-1",
                seq: 3
            )
        )
        multi = AgentStreamReducer.reduce(
            state: multi,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "takeover-1",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindApprovalRequest, seq: 4, approval: AgentApprovalRequest(id: "a2", title: "Second")),
                taskId: "takeover-1",
                seq: 4
            )
        )
        XCTAssertEqual(multi.messages.last?.effectiveApprovals.count, 2)
        XCTAssertEqual(multi.messages.last?.effectiveApprovals.first?.decision, "allow_once")

        XCTAssertEqual(AgentToolActivityHelper.classify("listfiles"), "search")
        XCTAssertEqual(AgentToolActivityHelper.classify("create"), "edit")
        XCTAssertEqual(AgentToolActivityHelper.cleanToolSummary(#""C:\\work\\a.swift…""#), #"C:\work\a.swift…"#)
        let dedupSummary = AgentToolActivityHelper.summarize(
            tools: [
                AgentToolItem(id: "1", name: "edit_file", summary: "./a.swift", status: .succeeded),
                AgentToolItem(id: "2", name: "write_file", summary: "a.swift", status: .succeeded),
                AgentToolItem(id: "3", name: "terminal", summary: "/bin/zsh -lc 'npm test'", status: .running)
            ],
            isStreaming: true
        )
        XCTAssertTrue(dedupSummary.contains("1 个文件") && dedupSummary.contains("npm test"))
        XCTAssertEqual(
            AgentLiveProgressHelper.displayTool(AgentToolItem(id: "3", name: "write_stdin", summary: "/bin/sh -c 'ls -la'", status: .running)).summary,
            "ls -la"
        )
        XCTAssertTrue(AgentLiveProgressHelper.localizeStatus("Starting MCP server: linear").contains("linear"))
        XCTAssertTrue(AgentLiveProgressHelper.localizeStatus("Step 1/3: Build").contains("1/3"))

        var treeState = st
        treeState.recentSessions = [
            AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "c-pin", title: "Pinned", updatedAt: 50, pinned: true),
            AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "c-new", title: "Newer", updatedAt: 100, pinned: false),
            AgentHistoryItem(agentId: "claude", cwd: "/outside/arch", conversationId: "c-arch", title: "Out", updatedAt: 200, archived: true)
        ]
        let activeGroups = AgentProjectTreeBuilder.build(state: treeState, archiveFilter: "active")
        XCTAssertEqual(activeGroups.first(where: { $0.path == "/repo" })?.sessions.map(\.conversationId), ["c-pin", "c-new"])
        let archivedGroups = AgentProjectTreeBuilder.build(state: treeState, archiveFilter: "archived")
        XCTAssertEqual(archivedGroups.first(where: { $0.path == "/outside/arch" })?.allowed, false)
    }

    func testBatchCMarkdownStreamingPrefixCacheByteBoundedPreviewCacheAndHapticCueKey() {
        // 1. Streaming prefix cache matches full AgentMarkdownParser output at every incremental step & memoizes 1Hz ticks
        let mdCache = AgentMarkdownCache(maxEntries: 16)
        let fullDoc = """
        # Release Plan

        First paragraph with `inline code` and [link](https://example.com).

        - [x] Verify wire parity
        - [ ] Run Android lintDebug

        ```swift
        func greet() -> String {
            return "hello"
        }
        ```

        | Platform | Budget |
        | :--- | ---: |
        | iOS | 32 MiB |
        | Android | 32 MiB |

        > Final blockquote summary across
        > two lines of streaming text.
        """
        let chars = Array(fullDoc)
        var step = 5
        while step <= chars.count {
            let prefix = String(chars.prefix(step))
            let cachedBlocks = mdCache.parseBlocks(prefix)
            let expectedBlocks = AgentMarkdownParser.parseBlocks(prefix)
            XCTAssertEqual(cachedBlocks, expectedBlocks, "Mismatch at streaming length \(step)")
            step += 9
        }
        let finalBlocks = mdCache.parseBlocks(fullDoc)
        XCTAssertEqual(finalBlocks, AgentMarkdownParser.parseBlocks(fullDoc))
        let beforeTickStats = mdCache.stats
        XCTAssertGreaterThan(beforeTickStats.prefixHits, 0)

        // Simulated 1Hz TimelineView elapsed ticks hit exact cache with zero additional full/prefix parses
        for _ in 0..<5 {
            XCTAssertEqual(mdCache.parseBlocks(fullDoc), finalBlocks)
        }
        let afterTickStats = mdCache.stats
        XCTAssertEqual(afterTickStats.exactHits, beforeTickStats.exactHits + 5)
        XCTAssertEqual(afterTickStats.fullParses, beforeTickStats.fullParses)

        // 2. 32 MiB AgentByteBoundedCache LRU eviction, touch-on-read, replacement accounting, and clear()
        let maxBytes = 32 * 1024 * 1024
        let twelveMiB = 12 * 1024 * 1024
        let previewCache = AgentByteBoundedCache<String>(maxBytes: maxBytes, maxEntries: 32)
        XCTAssertTrue(previewCache.put(id: "img-a", byteCost: twelveMiB, value: "decoded-a"))
        XCTAssertTrue(previewCache.put(id: "img-b", byteCost: twelveMiB, value: "decoded-b"))
        XCTAssertEqual(previewCache.totalBytes, 24 * 1024 * 1024)
        // Touch img-a so img-b is evicted when img-c pushes total > 32 MiB
        XCTAssertEqual(previewCache.value(for: "img-a"), "decoded-a")
        XCTAssertTrue(previewCache.put(id: "img-c", byteCost: twelveMiB, value: "decoded-c"))
        XCTAssertLessThanOrEqual(previewCache.totalBytes, maxBytes)
        XCTAssertEqual(previewCache.value(for: "img-a"), "decoded-a")
        XCTAssertNil(previewCache.value(for: "img-b"))
        XCTAssertEqual(previewCache.value(for: "img-c"), "decoded-c")
        XCTAssertFalse(previewCache.put(id: "oversize", byteCost: maxBytes + 1, value: "nope"))
        previewCache.clear()
        XCTAssertEqual(previewCache.totalBytes, 0)
        XCTAssertEqual(previewCache.entryCount, 0)

        // 3. Pending approval / question haptic cue key helper
        var cueState = AgentSessionState()
        XCTAssertNil(AgentLiveProgressHelper.latestPendingPromptCueKey(in: cueState))
        cueState.messages = [
            AgentChatMessage(
                id: "m-cue",
                role: .assistant,
                text: "",
                approvals: [
                    AgentApprovalRequest(id: "ap-done", decision: "allow_once"),
                    AgentApprovalRequest(id: "ap-live", decision: "")
                ]
            )
        ]
        XCTAssertEqual(AgentLiveProgressHelper.latestPendingPromptCueKey(in: cueState), "ap:ap-live")
    }

    func testAgentCrewProtocolModelsAndReducerLifecycle() throws {
        // 1. Sparse Go omitempty JSON defaults
        let sparseCrew = try JSONDecoder().decode(AgentCrewRunSummary.self, from: Data(#"{"crew_id":"c-empty"}"#.utf8))
        XCTAssertEqual(sparseCrew.crewId, "c-empty")
        XCTAssertFalse(sparseCrew.mergeClean)
        XCTAssertEqual(sparseCrew.maxParallel, 0)
        XCTAssertTrue(sparseCrew.tasks.isEmpty)
        XCTAssertTrue(sparseCrew.workers.isEmpty)
        XCTAssertTrue(sparseCrew.gates.isEmpty)

        let sparseTask = try JSONDecoder().decode(AgentTaskSummary.self, from: Data(#"{"task_id":"t-1","status":"running"}"#.utf8))
        XCTAssertEqual(sparseTask.crewId, "")
        XCTAssertEqual(sparseTask.dispatchId, "")
        XCTAssertEqual(sparseTask.crewRole, "")

        // 2. Full wire JSON round-trip for crew_start & crew_snapshot
        let startMsg = AgentMessage(
            type: AgentMessage.typeCrewStart,
            runId: "r-crew-1",
            agentId: "claude",
            cwd: "/work/repo",
            prompt: "Coordinate mobile UI + wire tests",
            allowedAgents: ["claude", "codex"],
            maxParallel: 4
        )
        let startData = try JSONEncoder().encode(startMsg)
        let decodedStart = try JSONDecoder().decode(AgentMessage.self, from: startData)
        XCTAssertEqual(decodedStart.type, AgentMessage.typeCrewStart)
        XCTAssertEqual(decodedStart.allowedAgents, ["claude", "codex"])
        XCTAssertEqual(decodedStart.maxParallel, 4)

        let crewSummary = AgentCrewRunSummary(
            crewId: "crew-ios-1",
            objective: "Coordinate mobile UI + wire tests",
            coordinatorId: "claude",
            coordinatorName: "Claude Code",
            coordinatorTaskId: "bg-brain-1",
            conversationId: "conv-ios-1",
            allowedAgents: ["claude", "codex"],
            cwd: "/work/repo",
            baseRef: "HEAD",
            integrationPath: "/work/repo/.deskpeer-wt/crew-ios-1-int",
            integrationBranch: "deskpeer/crew-ios-1-int",
            mergeClean: false,
            totalChangedFiles: 3,
            totalAdditions: 95,
            totalDeletions: 12,
            status: AgentCrewPolicy.statusWaitingWorkers,
            statusNote: "Sleeping for workers (0 tokens)",
            maxParallel: 4,
            needsYouCount: 2,
            tasks: [
                AgentCrewTask(taskId: "t1", title: "Wire parity", status: AgentCrewPolicy.taskCompleted),
                AgentCrewTask(taskId: "t2", title: "N4 UI", deps: ["t1"], assignedDispatchId: "d2", agentId: "codex", role: "builder", status: AgentCrewPolicy.taskDispatched)
            ],
            workers: [
                AgentCrewWorker(
                    dispatchId: "d2",
                    taskId: "t2",
                    backgroundTaskId: "bg-w2",
                    label: "n4-ui",
                    role: "builder",
                    agentId: "codex",
                    agentName: "Codex",
                    worktreeMode: "new-child",
                    worktreePath: "/work/repo/.deskpeer-wt/d2",
                    branch: "deskpeer/d2",
                    lifecycle: AgentCrewPolicy.workerRunning,
                    changedFiles: 2,
                    additions: 60,
                    deletions: 4,
                    progressNote: "Building dock",
                    pendingApproval: AgentApprovalRequest(id: "ap-w2", action: "shell", title: "swift test")
                )
            ],
            gates: [
                AgentCrewGate(
                    gateId: "gate-1",
                    taskId: "t2",
                    dispatchId: "d2",
                    workerLabel: "n4-ui",
                    question: "Apply compact pill layout?",
                    options: ["Yes", "No"],
                    status: AgentCrewPolicy.gateOpen
                )
            ],
            createdAt: 1000,
            updatedAt: 1020
        )
        let snapData = try JSONEncoder().encode(AgentMessage(type: AgentMessage.typeCrewSnapshot, crew: crewSummary))
        let decodedSnap = try JSONDecoder().decode(AgentMessage.self, from: snapData)
        XCTAssertEqual(decodedSnap.crew, crewSummary)

        // 3. Slash command & reconnect catalog restoration
        XCTAssertEqual(AgentCrewReducer.parseCrewSlashGoal("/crew Ship it"), "Ship it")
        XCTAssertEqual(AgentCrewReducer.parseCrewSlashGoal("／CREW"), "")
        XCTAssertNil(AgentCrewReducer.parseCrewSlashGoal("/crews nope"))
        XCTAssertTrue(AgentSlashCommand.matching("/cr").contains(.crew))

        let claude = AgentDescriptor(id: "claude", name: "Claude", available: true, supportsStream: true, supportsPty: true)
        var state = AgentStreamReducer.reduce(
            state: AgentSessionState(),
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                catalog: AgentCatalog(
                    agents: [claude],
                    allowedRoots: ["/work/repo"],
                    defaultAgentId: "claude",
                    defaultCwd: "/work/repo",
                    supportsCrew: true,
                    activeCrews: [crewSummary]
                )
            )
        )
        XCTAssertTrue(state.supportsCrew)
        XCTAssertEqual(state.activeCrew?.crewId, "crew-ios-1")
        XCTAssertTrue(AgentCrewReducer.isCrewComputeActive(state.activeCrew))
        XCTAssertEqual(AgentCrewReducer.completedTaskCount(crewSummary), 1)
        XCTAssertEqual(AgentCrewReducer.effectiveNeedsYouCount(state.activeCrew), 2)
        XCTAssertTrue(AgentCrewReducer.shouldTriggerNeedsYouHaptic(prevCount: 0, nextCount: 2))

        // Optimistic Needs You resolution
        AgentCrewReducer.resolveGateOptimistic(crewId: "crew-ios-1", gateId: "gate-1", resolution: "Yes", in: &state)
        AgentCrewReducer.resolveWorkerApprovalOptimistic(approvalId: "ap-w2", decision: AgentCockpitPolicy.approvalAllowOnce, optionId: nil, in: &state)
        XCTAssertEqual(AgentCrewReducer.effectiveNeedsYouCount(state.activeCrew), 0)

        // 4. Ready to apply & virtual-clock two-tap confirmation (L-108)
        var readyCrew = crewSummary
        readyCrew.status = AgentCrewPolicy.statusReadyToApply
        readyCrew.mergeClean = true
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(type: AgentMessage.typeCrewSnapshot, crew: readyCrew))
        XCTAssertTrue(AgentCrewReducer.isCrewReadyToApply(state.activeCrew))

        XCTAssertFalse(AgentCrewReducer.armOrConfirmTwoTapAction(AgentCrewPolicy.actionApplyIntegration, nowMs: 1_000, in: &state))
        XCTAssertEqual(state.armedCrewAction, AgentCrewPolicy.actionApplyIntegration)
        // Expired window (> 4000ms) re-arms instead of confirming
        XCTAssertFalse(AgentCrewReducer.armOrConfirmTwoTapAction(AgentCrewPolicy.actionApplyIntegration, nowMs: 7_000, in: &state))
        // Second tap within 4000ms confirms
        XCTAssertTrue(AgentCrewReducer.armOrConfirmTwoTapAction(AgentCrewPolicy.actionApplyIntegration, nowMs: 9_000, in: &state))
        XCTAssertEqual(state.armedCrewAction, "")
    }

    func testBackgroundRunPersistenceAcrossConversationSwitchesAndSeamlessLiveReattach() {
        let claude = AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true)
        let codex = AgentDescriptor(id: "codex", name: "Codex", available: true, supportsStream: true, supportsPty: true)
        var st = AgentStreamReducer.reduce(
            state: AgentSessionState(),
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                catalog: AgentCatalog(
                    agents: [claude, codex],
                    allowedRoots: ["/repo", "/other"],
                    defaultAgentId: "claude",
                    defaultCwd: "/repo",
                    recentSessions: [
                        AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-a", title: "Conv A", updatedAt: 100),
                    ],
                    supportsTasks: true
                )
            )
        )

        // 1. Open Conv A with prior history and start Run A
        st = AgentStreamReducer.openHistory(
            state: st,
            item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-a", title: "Conv A")
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                agentId: "claude",
                conversationId: "conv-a",
                messages: [
                    AgentHistoryMessage(role: "user", text: "Prior Q1"),
                    AgentHistoryMessage(role: "assistant", text: "Prior A1"),
                ],
                totalMessages: 2
            )
        )
        XCTAssertEqual(st.messages.count, 2)

        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "run-a", prompt: "Implement feature A")
        XCTAssertEqual(st.activeRunId, "run-a")
        XCTAssertTrue(st.isRunning)

        // 2. Switch to New Chat -> Run A is detached (not cancelled), Run B can start concurrently, Run A events do not leak
        st = AgentStreamReducer.startNewConversation(state: st)
        XCTAssertNil(st.activeRunId)
        XCTAssertFalse(st.isRunning)
        XCTAssertTrue(st.discardedRunIds.contains("run-a"))
        XCTAssertEqual(st.detachedRuns["run-a"]?.prompt, "Implement feature A")

        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "run-b", prompt: "Parallel bugfix B")
        XCTAssertEqual(st.activeRunId, "run-b")
        XCTAssertEqual(st.lastSeq, 0)

        // Live event from background Run A (high seq = 40) must neither leak text nor pollute Run B's lastSeq!
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-a",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "BG_LEAK", seq: 40),
                taskId: "run-a",
                seq: 40
            )
        )
        XCTAssertEqual(st.lastSeq, 0)
        XCTAssertFalse(st.messages.contains(where: { $0.text.contains("BG_LEAK") }))

        // task_update for Run A populates st.tasks while keeping Run B active in foreground
        let taskA = AgentTaskSummary(
            taskId: "run-a",
            runId: "run-a",
            agentId: "claude",
            agentName: "Claude Code",
            cwd: "/repo",
            conversationId: "conv-a",
            title: "Implement feature A",
            status: AgentCockpitPolicy.taskStatusRunning,
            lastSeq: 3,
            createdAt: 1_700_000_010,
            updatedAt: 1_700_000_020
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(type: AgentMessage.typeTaskUpdate, taskId: "run-a", task: taskA)
        )
        XCTAssertEqual(st.activeRunId, "run-b")

        // 3. Switch back to Conv A -> pre-attaches activeRunId="run-a" from st.tasks (un-ignoring "run-a", lastSeq=0)
        st = AgentStreamReducer.openHistory(
            state: st,
            item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-a", title: "Conv A")
        )
        XCTAssertEqual(st.activeRunId, "run-a")
        XCTAssertEqual(st.activeTaskId, "run-a")
        XCTAssertEqual(st.lastSeq, 0)
        XCTAssertFalse(st.discardedRunIds.contains("run-a"))
        XCTAssertTrue(st.isRunning)

        // Brand-new background Run B receives session_init(conv-b) while detached -> upserted into recentSessions without clobbering Conv A!
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-b",
                agentId: "claude",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindSessionInit, conversationId: "conv-b"),
                taskId: "run-b"
            )
        )
        XCTAssertEqual(st.conversationId, "conv-a")
        XCTAssertTrue(st.recentSessions.contains(where: { $0.conversationId == "conv-b" && $0.title == "Parallel bugfix B" }))

        // 4. Test Order A: task_subscribed + replay arrive BEFORE history_messages (with duplicate replay batch + trailing partial disk assistant)
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(type: AgentMessage.typeTaskSubscribed, taskId: "run-a", lastSeq: 3, task: taskA)
        )
        let replayBatch: [AgentMessage] = [
            AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-a",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindThinkingDelta, text: "Analyzing A...", seq: 1),
                taskId: "run-a",
                seq: 1,
                replay: true
            ),
            AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-a",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, toolId: "t1", toolName: "bash", toolSummary: "swift test", seq: 2),
                taskId: "run-a",
                seq: 2,
                replay: true
            ),
            AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-a",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Halfway through A", seq: 3),
                taskId: "run-a",
                seq: 3,
                replay: true
            ),
        ]
        for evMsg in replayBatch {
            st = AgentStreamReducer.reduce(state: st, message: evMsg)
        }
        // Duplicate task_subscribed + replay batch must not duplicate text
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(type: AgentMessage.typeTaskSubscribed, taskId: "run-a", lastSeq: 3, task: taskA)
        )
        for evMsg in replayBatch {
            st = AgentStreamReducer.reduce(state: st, message: evMsg)
        }

        // Now history_messages arrives while activeRunId == "run-a" is already streaming
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                agentId: "claude",
                conversationId: "conv-a",
                messages: [
                    AgentHistoryMessage(role: "user", text: "Prior Q1"),
                    AgentHistoryMessage(role: "assistant", text: "Prior A1"),
                    AgentHistoryMessage(role: "user", text: "Implement feature A"),
                    AgentHistoryMessage(role: "assistant", text: "Partial disk assistant", inProgress: true),
                ],
                totalMessages: 4,
                inProgress: false
            )
        )
        XCTAssertEqual(st.messages.count, 4)
        XCTAssertEqual(st.messages[0].text, "Prior Q1")
        XCTAssertEqual(st.messages[1].text, "Prior A1")
        XCTAssertFalse(st.messages[1].isStreaming)
        XCTAssertEqual(st.messages[2].role, .user)
        XCTAssertEqual(st.messages[2].text, "Implement feature A")
        XCTAssertEqual(st.messages[3].role, .assistant)
        XCTAssertEqual(st.messages[3].runId, "run-a")
        XCTAssertTrue(st.messages[3].isStreaming)
        XCTAssertNotNil(st.messages[3].startedAt)
        XCTAssertEqual(st.messages[3].thinking, "Analyzing A...")
        XCTAssertEqual(st.messages[3].text, "Halfway through A")
        XCTAssertEqual(st.messages[3].tools.count, 1)
        XCTAssertEqual(st.messages[3].tools[0].status, .running)

        // Explicit Stop (discardActiveRun) settles Run A as cancelled
        st = AgentStreamReducer.discardActiveRun(state: st)
        XCTAssertNil(st.activeRunId)
        XCTAssertFalse(st.isRunning)
        XCTAssertTrue(st.messages[3].isCancelled)

        // 5. Test Order B on Conv B: history_messages arrives FIRST, followed by host-pushed task_subscribed + replay
        st = AgentStreamReducer.openHistory(
            state: st,
            item: st.recentSessions.first(where: { $0.conversationId == "conv-b" })!
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                agentId: "claude",
                conversationId: "conv-b",
                messages: [],
                inProgress: false
            )
        )
        let taskB = AgentTaskSummary(
            taskId: "run-b",
            runId: "run-b",
            agentId: "claude",
            cwd: "/repo",
            conversationId: "conv-b",
            title: "Parallel bugfix B",
            status: AgentCockpitPolicy.taskStatusRunning,
            lastSeq: 1
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(type: AgentMessage.typeTaskSubscribed, taskId: "run-b", lastSeq: 1, task: taskB)
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-b",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Run B live stream", seq: 1),
                taskId: "run-b",
                seq: 1,
                replay: true
            )
        )
        XCTAssertEqual(st.activeRunId, "run-b")
        XCTAssertTrue(st.isRunning)
        XCTAssertEqual(st.messages.count, 2)
        XCTAssertEqual(st.messages[0].text, "Parallel bugfix B")
        XCTAssertEqual(st.messages[1].text, "Run B live stream")
        XCTAssertTrue(st.messages[1].isStreaming)

        // 6. Race test #1 (rapid Conv B -> New Chat before task_subscribed must not hijack) & Race test #2 (pre-replay live seq=4 + task_update before task_subscribed + replay 1..4)
        st = AgentStreamReducer.startNewConversation(state: st)
        let convBItem = st.recentSessions.first(where: { $0.conversationId == "conv-b" })!
        st = AgentStreamReducer.openHistory(state: st, item: convBItem)
        st = AgentStreamReducer.startNewConversation(state: st)
        var taskB4 = taskB
        taskB4.lastSeq = 4
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(type: AgentMessage.typeTaskSubscribed, taskId: "run-b", lastSeq: 4, task: taskB4)
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-b",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "STALE_HIJACK", seq: 1),
                taskId: "run-b",
                seq: 1,
                replay: true
            )
        )
        XCTAssertEqual(st.conversationId, "")
        XCTAssertNil(st.activeRunId)
        XCTAssertTrue(st.messages.isEmpty)

        // Re-open Conv B (st.tasks lists run-b -> awaitingReattachReplay = true), inject live seq=4 + task_update(lastSeq=4) BEFORE task_subscribed + replay(1..4)
        st = AgentStreamReducer.openHistory(state: st, item: convBItem)
        XCTAssertTrue(st.awaitingReattachReplay)
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-b",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "4", seq: 4),
                taskId: "run-b",
                seq: 4,
                replay: false
            )
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(type: AgentMessage.typeTaskUpdate, taskId: "run-b", task: taskB4)
        )
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(type: AgentMessage.typeTaskSubscribed, taskId: "run-b", lastSeq: 4, task: taskB4)
        )
        for s in Int64(1)...Int64(4) {
            st = AgentStreamReducer.reduce(
                state: st,
                message: AgentMessage(
                    type: AgentMessage.typeEvent,
                    runId: "run-b",
                    event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "\(s)", seq: s),
                    taskId: "run-b",
                    seq: s,
                    replay: true
                )
            )
        }
        XCTAssertFalse(st.awaitingReattachReplay)
        XCTAssertEqual(st.messages.last?.text, "1234")
        XCTAssertEqual(st.lastSeq, 4)
    }

    func testCR1AndCR7BackgroundCompletionFastFinishHistoryRaceTaskNotFoundAndSwitchCleanup() {
        let claude = AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true)
        let codex = AgentDescriptor(id: "codex", name: "OpenAI Codex", available: true, supportsStream: true, supportsPty: true)
        let base = AgentStreamReducer.reduce(
            state: AgentSessionState(),
            message: AgentMessage(
                type: AgentMessage.typeCatalog,
                catalog: AgentCatalog(
                    agents: [claude, codex],
                    allowedRoots: ["/repo", "/other"],
                    defaultAgentId: "claude",
                    defaultCwd: "/repo",
                    supportsTasks: true
                )
            )
        )

        // 1. CR #1A: Background turn_done / error updates state.tasks to terminal and removes finished run from detachedRuns
        var st = AgentStreamReducer.openHistory(
            state: base,
            item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-bg", title: "BG Conv")
        )
        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "run-bg-done", prompt: "Background task")
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeTaskUpdate,
                taskId: "run-bg-done",
                task: AgentTaskSummary(
                    taskId: "run-bg-done",
                    runId: "run-bg-done",
                    agentId: "claude",
                    cwd: "/repo",
                    conversationId: "conv-bg",
                    title = "Background task",
                    status: AgentCockpitPolicy.taskStatusRunning
                )
            )
        )
        st = AgentStreamReducer.startNewConversation(state: st)
        XCTAssertNotNil(st.detachedRuns["run-bg-done"])
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-bg-done",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "conv-bg", exitCode: 0),
                taskId: "run-bg-done"
            )
        )
        XCTAssertNil(st.detachedRuns["run-bg-done"])
        XCTAssertEqual(st.tasks.first(where: { $0.taskId == "run-bg-done" })?.status, AgentCockpitPolicy.taskStatusDone)

        // Re-opening conv-bg must NOT re-attach the already-finished task!
        st = AgentStreamReducer.openHistory(
            state: st,
            item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-bg", title: "BG Conv")
        )
        XCTAssertNil(st.activeRunId)
        XCTAssertFalse(st.awaitingReattachReplay)
        XCTAssertTrue(st.messages.isEmpty)

        // Terminal task_list_result / task_update also purge detachedRuns
        st = AgentStreamReducer.appendUserPrompt(state: st, runId: "run-bg-list", prompt: "List cleanup")
        st = AgentStreamReducer.startNewConversation(state: st)
        XCTAssertNotNil(st.detachedRuns["run-bg-list"])
        st = AgentStreamReducer.reduce(
            state: st,
            message: AgentMessage(
                type: AgentMessage.typeTaskListResult,
                tasks: [AgentTaskSummary(taskId: "run-bg-list", runId: "run-bg-list", agentId: "claude", cwd: "/repo", status: AgentCockpitPolicy.taskStatusCancelled)]
            )
        )
        XCTAssertNil(st.detachedRuns["run-bg-list"])

        // 2. CR #1B: history_messages vs fast-finish race (task_subscribed(done) arrives BEFORE history_messages)
        var fastSt = base
        fastSt.tasks = [
            AgentTaskSummary(
                taskId: "run-fast",
                runId: "run-fast",
                agentId: "claude",
                cwd: "/repo",
                conversationId: "conv-fast",
                title: "Fast prompt",
                status: AgentCockpitPolicy.taskStatusRunning
            )
        ]
        fastSt = AgentStreamReducer.openHistory(
            state: fastSt,
            item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-fast", title: "Fast Conv")
        )
        fastSt.pendingHistoryLoadRequestId = "req-fast-hist"
        XCTAssertEqual(fastSt.activeRunId, "run-fast")
        XCTAssertEqual(fastSt.messages.count, 2)

        fastSt = AgentStreamReducer.reduce(
            state: fastSt,
            message: AgentMessage(
                type: AgentMessage.typeTaskSubscribed,
                taskId: "run-fast",
                task: AgentTaskSummary(
                    taskId: "run-fast",
                    runId: "run-fast",
                    agentId: "claude",
                    cwd: "/repo",
                    conversationId: "conv-fast",
                    title: "Fast prompt",
                    status: AgentCockpitPolicy.taskStatusDone
                )
            )
        )
        XCTAssertNil(fastSt.activeRunId)
        fastSt = AgentStreamReducer.reduce(
            state: fastSt,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                requestId: "req-fast-hist",
                agentId: "claude",
                conversationId: "conv-fast",
                messages: [
                    AgentHistoryMessage(role: "user", text: "Prior Q"),
                    AgentHistoryMessage(role: "assistant", text: "Prior A"),
                    AgentHistoryMessage(role: "user", text: "Fast prompt"),
                    AgentHistoryMessage(role: "assistant", text: "Full disk answer"),
                ],
                totalMessages: 4
            )
        )
        XCTAssertEqual(fastSt.messages.map(\.text), ["Prior Q", "Prior A", "Fast prompt", "Full disk answer"])

        // 3. CR #1C: task_not_found during awaitingReattachReplay clears activeRunId, awaitingReattachReplay, stale detachedRuns/tasks, and settles placeholders
        var evSt = base
        evSt.tasks = [
            AgentTaskSummary(
                taskId: "run-evicted",
                runId: "run-evicted",
                agentId: "claude",
                cwd: "/repo",
                conversationId: "conv-evicted",
                title: "Evicted prompt",
                status: AgentCockpitPolicy.taskStatusRunning
            )
        ]
        evSt.detachedRuns["run-evicted"] = AgentDetachedRun(runId: "run-evicted", agentId: "claude", cwd: "/repo", conversationId: "conv-evicted", prompt: "Evicted prompt")
        evSt = AgentStreamReducer.openHistory(
            state: evSt,
            item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-evicted", title: "Evicted Conv")
        )
        evSt.pendingHistoryLoadRequestId = "req-ev-hist"
        evSt.pendingTaskSubscribeRequestId = "req-ev-sub"
        XCTAssertTrue(evSt.awaitingReattachReplay)

        evSt = AgentStreamReducer.reduce(
            state: evSt,
            message: AgentMessage(type: AgentMessage.typeError, requestId: "req-ev-sub", error: "task not found", errorCode: "task_not_found")
        )
        XCTAssertNil(evSt.activeRunId)
        XCTAssertFalse(evSt.awaitingReattachReplay)
        XCTAssertTrue(evSt.detachedRuns.isEmpty)
        XCTAssertTrue(evSt.tasks.isEmpty)
        XCTAssertNil(evSt.errorBanner)
        XCTAssertTrue(evSt.messages.allSatisfy { !$0.isStreaming })

        evSt = AgentStreamReducer.reduce(
            state: evSt,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                requestId: "req-ev-hist",
                agentId: "claude",
                conversationId: "conv-evicted",
                messages: [
                    AgentHistoryMessage(role: "user", text: "Evicted prompt"),
                    AgentHistoryMessage(role: "assistant", text: "Disk reply"),
                ],
                totalMessages: 2
            )
        )
        XCTAssertEqual(evSt.messages.map(\.text), ["Evicted prompt", "Disk reply"])

        // 4. CR #7: selectAgent detaches BEFORE mutating selectedAgentId, and selectAgent/selectWorkspace/openHistory/startNewConversation/turnDone/error clear pendingApproval & pendingQuestion
        var switchSt = base
        switchSt.activeRunId = "run-orig-agent"
        switchSt.activeTaskId = "run-orig-agent"
        switchSt.messages = [
            AgentChatMessage(id: "run-orig-agent-user", runId: "run-orig-agent", role: .user, text: "Original Claude prompt"),
            // Assistant bubble with empty agentId verifies detachActiveRunInPlace reads state.selectedAgentId BEFORE selectAgent mutates it!
            AgentChatMessage(id: "run-orig-agent", runId: "run-orig-agent", role: .assistant, isStreaming: true, agentId: "", agentName: ""),
        ]
        switchSt.statusBanner = "Old banner"
        switchSt.pendingApproval = AgentApprovalRequest(id: "ap-1", title: "Approve?")
        switchSt.pendingQuestion = AgentQuestionRequest(id: "q-1", title: "Question?")
        switchSt.steerTargetDispatchId = "disp-1"
        switchSt.armedCrewAction = AgentCrewPolicy.actionApplyIntegration
        switchSt.armedCrewActionAtMs = 999

        let afterSelectAgent = AgentStreamReducer.selectAgent(state: switchSt, agentId: "codex")
        XCTAssertEqual(afterSelectAgent.selectedAgentId, "codex")
        XCTAssertEqual(afterSelectAgent.detachedRuns["run-orig-agent"]?.agentId, "claude")
        XCTAssertEqual(afterSelectAgent.detachedRuns["run-orig-agent"]?.agentName, "Claude Code")
        XCTAssertTrue(afterSelectAgent.messages.isEmpty)
        XCTAssertNil(afterSelectAgent.statusBanner)
        XCTAssertNil(afterSelectAgent.pendingApproval)
        XCTAssertNil(afterSelectAgent.pendingQuestion)
        XCTAssertNil(afterSelectAgent.steerTargetDispatchId)
        XCTAssertEqual(afterSelectAgent.armedCrewAction, "")
        XCTAssertEqual(afterSelectAgent.armedCrewActionAtMs, 0)

        let afterSelectWs = AgentStreamReducer.selectWorkspace(state: switchSt, cwd: "/other")
        XCTAssertEqual(afterSelectWs.selectedCwd, "/other")
        XCTAssertTrue(afterSelectWs.messages.isEmpty)
        XCTAssertNil(afterSelectWs.statusBanner)
        XCTAssertNil(afterSelectWs.pendingApproval)
        XCTAssertNil(afterSelectWs.pendingQuestion)
        XCTAssertNil(afterSelectWs.steerTargetDispatchId)
        XCTAssertEqual(afterSelectWs.armedCrewAction, "")
        XCTAssertEqual(afterSelectWs.armedCrewActionAtMs, 0)

        // openHistory (when activeTask == nil), startNewConversation, kindTurnDone, and kindError all clear pendingApproval & pendingQuestion
        var apSt = AgentStreamReducer.appendUserPrompt(state: base, runId: "run-ap", prompt: "Needs approval")
        apSt = AgentStreamReducer.reduce(
            state: apSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-ap",
                event: AgentStreamEvent(
                    kind: AgentStreamEvent.kindApprovalRequest,
                    approval: AgentApprovalRequest(id: "ap-turn", title: "Run cmd")
                )
            )
        )
        apSt = AgentStreamReducer.reduce(
            state: apSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-ap",
                event: AgentStreamEvent(
                    kind: AgentStreamEvent.kindQuestionRequest,
                    question: AgentQuestionRequest(id: "q-turn", title: "Pick option")
                )
            )
        )
        XCTAssertNotNil(apSt.pendingApproval)
        XCTAssertNotNil(apSt.pendingQuestion)

        let afterTurnDone = AgentStreamReducer.reduce(
            state: apSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-ap",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, exitCode: 0)
            )
        )
        XCTAssertNil(afterTurnDone.pendingApproval)
        XCTAssertNil(afterTurnDone.pendingQuestion)

        let afterTurnErr = AgentStreamReducer.reduce(
            state: apSt,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "run-ap",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindError, error: "failed")
            )
        )
        XCTAssertNil(afterTurnErr.pendingApproval)
        XCTAssertNil(afterTurnErr.pendingQuestion)

        var idleWithStaleModal = afterTurnDone
        idleWithStaleModal.pendingApproval = AgentApprovalRequest(id: "ap-stale", title: "Stale")
        idleWithStaleModal.pendingQuestion = AgentQuestionRequest(id: "q-stale", title: "Stale")
        let openedInactive = AgentStreamReducer.openHistory(
            state: idleWithStaleModal,
            item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-inactive", title: "Inactive")
        )
        XCTAssertNil(openedInactive.pendingApproval)
        XCTAssertNil(openedInactive.pendingQuestion)

        let freshNew = AgentStreamReducer.startNewConversation(state: idleWithStaleModal)
        XCTAssertNil(freshNew.pendingApproval)
        XCTAssertNil(freshNew.pendingQuestion)
    }

    func testAgentChronologicalInterleavedTimelineAndHistoryBlocks() {
        let claude = AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true)
        var state = AgentSessionState(
            catalogLoaded: true,
            agents: [claude],
            allowedRoots: ["/repo"],
            selectedAgentId: "claude",
            selectedCwd: "/repo",
            conversationId: "conv-1"
        )
        state = AgentStreamReducer.appendUserPrompt(state: state, runId: "run-1", prompt: "Fix build")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindThinkingDelta, text: "Inspecting target…")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "First I will read the files.")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, tool: AgentToolCall(id: "tool-1", name: "read_file", summary: "a.swift", status: "running"))
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, tool: AgentToolCall(id: "tool-2", name: "read_file", summary: "b.swift", status: "running"))
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, tool: AgentToolCall(id: "tool-1", status: "success"))
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolEnd, tool: AgentToolCall(id: "tool-2", status: "success"))
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Now running tests.")
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindApprovalRequest, approval: AgentApprovalRequest(id: "ap-1", title: "Allow swift test"))
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, tool: AgentToolCall(id: "tool-3", name: "bash", summary: "swift test", status: "running"))
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindQuestionRequest, question: AgentQuestionRequest(id: "q-1", title: "Deploy now?"))
        ))
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-1",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Done!")
        ))

        let assistant = state.messages.last!
        XCTAssertEqual(assistant.text, "First I will read the files.\n\nNow running tests.\n\nDone!")
        let items = AgentMessageTimelineBuilder.build(from: assistant)
        XCTAssertEqual(items.count, 8)
        XCTAssertEqual(items[0], .thinking(id: "run-1-think-0", text: "Inspecting target…"))
        XCTAssertEqual(items[1], .text(id: "run-1-text-0", text: "First I will read the files."))
        if case .toolGroup(_, let group1) = items[2] {
            XCTAssertEqual(group1.map(\.id), ["tool-1", "tool-2"])
        } else {
            XCTFail("Expected contiguous toolGroup of 2 tools at index 2")
        }
        XCTAssertEqual(items[3], .text(id: "run-1-text-1", text: "Now running tests."))
        if case .approval(_, let ap) = items[4] {
            XCTAssertEqual(ap.id, "ap-1")
        } else {
            XCTFail("Expected approval at index 4")
        }
        if case .toolGroup(_, let group2) = items[5] {
            XCTAssertEqual(group2.map(\.id), ["tool-3"])
        } else {
            XCTFail("Expected single toolGroup at index 5")
        }
        if case .question(_, let q) = items[6] {
            XCTAssertEqual(q.id, "q-1")
        } else {
            XCTFail("Expected question at index 6")
        }
        XCTAssertEqual(items[7], .text(id: "run-1-text-2", text: "Done!"))

        // History restore: 1:1 blocks with empty-id fallback ("ht-1") + empty-blocks legacy fallback
        var histState = AgentStreamReducer.openHistory(
            state: state,
            item: AgentHistoryItem(agentId: "claude", cwd: "/repo", conversationId: "conv-hist", title: "Hist")
        )
        histState.pendingHistoryLoadRequestId = "req-blocks"
        histState = AgentStreamReducer.reduce(
            state: histState,
            message: AgentMessage(
                type: AgentMessage.typeHistoryMessages,
                requestId: "req-blocks",
                agentId: "claude",
                conversationId: "conv-hist",
                messages: [
                    AgentHistoryMessage(role: "user", text: "Run check"),
                    AgentHistoryMessage(
                        role: "assistant",
                        text: "Intro\n\nSummary",
                        thinking: "Thought",
                        tools: [
                            AgentHistoryToolItem(id: "", name: "read", summary: "a.go", status: "success"),
                            AgentHistoryToolItem(id: "tc-2", name: "bash", summary: "go test", status: "success"),
                        ],
                        blocks: [
                            AgentHistoryBlock(kind: "thinking", text: "Thought"),
                            AgentHistoryBlock(kind: "text", text: "Intro"),
                            AgentHistoryBlock(kind: "tool", toolId: "ht-1"),
                            AgentHistoryBlock(kind: "tool", toolId: "tc-2"),
                            AgentHistoryBlock(kind: "text", text: "Summary"),
                        ]
                    ),
                    AgentHistoryMessage(
                        role: "assistant",
                        text: "Legacy reply",
                        thinking: "Legacy think",
                        tools: [AgentHistoryToolItem(id: "", name: "grep", summary: "foo", status: "success")],
                        blocks: []
                    ),
                ]
            )
        )
        XCTAssertEqual(histState.messages.count, 3)
        let restoredTimeline = AgentMessageTimelineBuilder.build(from: histState.messages[1])
        XCTAssertEqual(restoredTimeline.count, 4)
        if case .toolGroup(_, let tools) = restoredTimeline[2] {
            XCTAssertEqual(tools.map(\.id), ["ht-1", "tc-2"])
        } else {
            XCTFail("Expected restored toolGroup at index 2")
        }
        let fallbackTimeline = AgentMessageTimelineBuilder.build(from: histState.messages[2])
        XCTAssertEqual(fallbackTimeline.count, 3)
        if case .thinking = fallbackTimeline[0], case .toolGroup = fallbackTimeline[1], case .text = fallbackTimeline[2] {
            // exact fallback order thinking -> tools -> text
        } else {
            XCTFail("Expected legacy fallback order thinking -> tools -> text")
        }
    }

    func testAgentNonDestructiveDisconnectAutoResumeAndLastSessionStore() {
        let claude = AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true)
        var state = AgentSessionState(
            catalogLoaded: true,
            agents: [claude],
            allowedRoots: ["/repo", "/other"],
            selectedAgentId: "claude",
            selectedCwd: "/repo",
            conversationId: "conv-live",
            supportsTasks: true
        )
        state = AgentStreamReducer.appendUserPrompt(state: state, runId: "run-live", prompt: "Long build")
        state = AgentStreamReducer.reduce(state: state, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindToolStart, seq: 3, tool: AgentToolCall(id: "t-build", name: "bash", summary: "cargo build", status: "running")),
            seq: 3
        ))
        state.detachedRuns["bg-1"] = AgentDetachedRun(runId: "bg-1", taskId: "bg-1", agentId: "claude", cwd: "/other", conversationId: "conv-bg", prompt: "BG")
        state.tasks = [
            AgentTaskSummary(taskId: "run-live", runId: "run-live", agentId: "claude", cwd: "/repo", conversationId: "conv-live", title: "Long build", status: "running"),
            AgentTaskSummary(taskId: "bg-1", runId: "bg-1", agentId: "claude", cwd: "/other", conversationId: "conv-bg", title: "BG", status: "running"),
        ]

        let paused = AgentStreamReducer.pauseForTransportDisconnect(state: state)
        let reconnected = AgentStreamReducer.prepareForReconnect(state: paused)
        XCTAssertEqual(reconnected.activeRunId, "run-live")
        XCTAssertEqual(reconnected.activeTaskId, "run-live")
        XCTAssertFalse(reconnected.discardedRunIds.contains("run-live"))
        XCTAssertNotNil(reconnected.detachedRuns["bg-1"])
        XCTAssertEqual(reconnected.tasks.count, 2)
        XCTAssertEqual(reconnected.messages.last?.isStreaming, true)
        XCTAssertNil(reconnected.messages.last?.error)
        XCTAssertEqual(reconnected.messages.last?.tools.first?.status, .running)
        XCTAssertEqual(reconnected.messages.last?.statusText, AgentStreamReducer.reconnectingBackgroundStatusText)

        let cat = AgentCatalog(
            agents: [claude],
            allowedRoots: ["/repo", "/other"],
            defaultAgentId: "claude",
            defaultCwd: "/repo",
            supportsTasks: true,
            activeTasks: reconnected.tasks
        )
        let afterCat = AgentStreamReducer.reduce(state: reconnected, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: cat))
        let plan = AgentPostCatalogPlan.plan(beforeCatalog: reconnected, afterCatalog: afterCat, catalog: cat)
        XCTAssertEqual(plan.subscribeTaskId, "run-live")
        XCTAssertEqual(plan.subscribeSinceSeq, 3)

        // Streaming resumes cleanly without dropping events
        let resumed = AgentStreamReducer.reduce(state: afterCat, message: AgentMessage(
            type: AgentMessage.typeEvent, runId: "run-live",
            event: AgentStreamEvent(kind: AgentStreamEvent.kindTextDelta, text: "Build succeeded!", seq: 4),
            seq: 4
        ))
        XCTAssertEqual(resumed.messages.last?.text, "Build succeeded!")
        XCTAssertEqual(resumed.messages.last?.statusText, "")

        // Fresh session open auto-attaches active non-worker task while skipping worker tasks
        let workerTask = AgentTaskSummary(taskId: "w-1", runId: "w-1", agentId: "claude", cwd: "/repo", conversationId: "conv-w", title: "Worker", status: "running", crewRole: "worker")
        let leadTask = AgentTaskSummary(taskId: "lead-1", runId: "lead-1", agentId: "claude", cwd: "/other", conversationId: "conv-lead", title: "Lead task", status: "running", updatedAt: 99)
        let reopenCat = AgentCatalog(agents: [claude], allowedRoots: ["/repo", "/other"], defaultAgentId: "claude", defaultCwd: "/repo", supportsTasks: true, activeTasks: [workerTask, leadTask])
        let freshAfter = AgentStreamReducer.reduce(state: AgentSessionState(), message: AgentMessage(type: AgentMessage.typeCatalog, catalog: reopenCat))
        let reopenPlan = AgentPostCatalogPlan.plan(beforeCatalog: AgentSessionState(), afterCatalog: freshAfter, catalog: reopenCat)
        XCTAssertEqual(reopenPlan.adoptTask?.taskId, "lead-1")
        XCTAssertEqual(reopenPlan.subscribeTaskId, "lead-1")
        XCTAssertEqual(reopenPlan.loadHistoryConversationId, "conv-lead")

        // Per-device UserDefaults last-session persistence & restore
        let suiteName = "deskpeer.tests.lastsession.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suiteName)!
        defer { defaults.removePersistentDomain(forName: suiteName) }
        AgentLastSessionStore.save(deviceId: "host-42", cwd: "/other", agentId: "claude", conversationId: "conv-saved-42", defaults: defaults)
        let record = AgentLastSessionStore.load(deviceId: "host-42", defaults: defaults)
        let seeded = AgentLastSessionStore.seedInitialState(from: record)
        XCTAssertEqual(seeded?.selectedCwd, "/other")
        XCTAssertEqual(seeded?.selectedAgentId, "claude")
        XCTAssertEqual(seeded?.conversationId, "conv-saved-42")
        let idleCat = AgentCatalog(agents: [claude], allowedRoots: ["/repo", "/other"], defaultAgentId: "claude", defaultCwd: "/repo", supportsTasks: true)
        let idleAfter = AgentStreamReducer.reduce(state: seeded!, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: idleCat))
        let idlePlan = AgentPostCatalogPlan.plan(beforeCatalog: seeded!, afterCatalog: idleAfter, catalog: idleCat)
        XCTAssertNil(idlePlan.subscribeTaskId)
        XCTAssertEqual(idlePlan.loadHistoryConversationId, "conv-saved-42")
    }

    func testAgentBackgroundBadgesNeedsYouBannerAndWorkspaceHygiene() {
        let claude = AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true)
        var state = AgentSessionState(
            catalogLoaded: true,
            agents: [claude],
            allowedRoots: ["C:\\", "C:\\Projects\\Alpha", "C:\\Projects\\Beta", "C:\\Projects\\EmptyDir"],
            discoveredWorkspaces: [
                AgentDiscoveredWorkspace(path: "C:\\", agentIds: ["claude"], sessionCount: 0, lastUsedAt: 999, allowed: true),
                AgentDiscoveredWorkspace(path: "C:\\Projects\\Alpha", agentIds: ["claude"], sessionCount: 2, lastUsedAt: 100, allowed: true),
                AgentDiscoveredWorkspace(path: "C:\\Projects\\Beta", agentIds: ["claude"], sessionCount: 1, lastUsedAt: 50, allowed: true),
                AgentDiscoveredWorkspace(path: "C:\\Projects\\EmptyDir", agentIds: ["claude"], sessionCount: 0, lastUsedAt: 10, allowed: true),
            ],
            recentSessions: [
                AgentHistoryItem(agentId: "claude", cwd: "C:\\Projects\\Alpha", conversationId: "conv-alpha", title: "<USER_REQUEST>Refactor auth</USER_REQUEST>", updatedAt: 100),
                AgentHistoryItem(agentId: "claude", cwd: "C:\\Projects\\Beta", conversationId: "conv-beta", title: "550e8400-e29b-41d4-a716-446655440000", updatedAt: 50),
            ],
            selectedAgentId: "claude",
            selectedCwd: "C:\\Projects\\Alpha",
            conversationId: "conv-alpha",
            supportsTasks: true,
            tasks: [
                AgentTaskSummary(taskId: "t-beta", runId: "t-beta", agentId: "claude", cwd: "C:\\Projects\\Beta", conversationId: "conv-beta", title: "<USER_REQUEST>Deploy staging</USER_REQUEST>", status: "awaiting_input", updatedAt: 120),
                AgentTaskSummary(taskId: "t-done-bg", runId: "t-done-bg", agentId: "claude", cwd: "C:\\Projects\\Beta", conversationId: "conv-bg-2", title: "Agent task", status: "running", updatedAt: 110),
            ]
        )

        XCTAssertEqual(AgentBackgroundStatusHelper.badge(forConversationId: "conv-beta", in: state), .awaitingInput)
        XCTAssertEqual(AgentBackgroundStatusHelper.badge(forConversationId: "conv-bg-2", in: state), .running)
        let banner = AgentBackgroundStatusHelper.backgroundNeedsYouBanner(in: state)
        XCTAssertEqual(banner?.conversationId, "conv-beta")
        XCTAssertEqual(banner?.title, "Deploy staging")
        XCTAssertEqual(banner?.isAwaitingApproval, false)

        // Detached background completion marks unreadDone, cleared when opened
        state = AgentStreamReducer.reduce(
            state: state,
            message: AgentMessage(
                type: AgentMessage.typeEvent,
                runId: "t-done-bg",
                event: AgentStreamEvent(kind: AgentStreamEvent.kindTurnDone, conversationId: "conv-bg-2", exitCode: 0),
                taskId: "t-done-bg"
            )
        )
        XCTAssertTrue(state.unreadDoneConversationIds.contains("conv-bg-2"))
        XCTAssertEqual(AgentBackgroundStatusHelper.badge(forConversationId: "conv-bg-2", in: state), .unreadDone)
        let openedBg = AgentStreamReducer.openHistory(
            state: state,
            item: AgentHistoryItem(agentId: "claude", cwd: "C:\\Projects\\Beta", conversationId: "conv-bg-2", title: "BG")
        )
        XCTAssertFalse(openedBg.unreadDoneConversationIds.contains("conv-bg-2"))

        // Clean workspace list: filters bare 0-session C:\ root and hides EmptyDir when hideEmptyWorkspaces == true
        let groups = AgentProjectTreeBuilder.build(state: state, hideEmptyWorkspaces: true)
        XCTAssertEqual(groups.map(\.path), ["C:\\Projects\\Alpha", "C:\\Projects\\Beta"])
        XCTAssertFalse(groups.contains(where: { $0.path == "C:\\" }))

        // Sanitizer + elapsed clock + localized stage statuses
        XCTAssertEqual(AgentProjectTreeBuilder.currentConversationTitle(state: state), "Refactor auth")
        XCTAssertEqual(AgentTitleSanitizer.displayTitle("550e8400-e29b-41d4-a716-446655440000", fallback: "Fallback"), "Fallback")
        XCTAssertEqual(AgentTitleSanitizer.displayTitle("Agent task", fallback: "Fallback"), "Fallback")
        XCTAssertEqual(AgentLiveProgressHelper.formatElapsedClock(seconds: 5), "00:05")
        XCTAssertEqual(AgentLiveProgressHelper.formatElapsedClock(seconds: 65), "01:05")
        XCTAssertEqual(AgentLiveProgressHelper.formatElapsedClock(seconds: 3665), "1:01:05")
        XCTAssertEqual(AgentLiveProgressHelper.localizeStatus("Preparing workspace checkpoint…"), CoreL10n.t("正在准备工作区检查点…"))
        XCTAssertEqual(AgentLiveProgressHelper.localizeStatus("Waiting for model response…"), CoreL10n.t("正在等待模型响应…"))
        XCTAssertEqual(AgentLiveProgressHelper.localizeStatus("Starting Claude Code…"), CoreL10n.f("正在启动 %@…", "Claude Code"))
    }

    func testAgentCr2PublicStatusFreshCatalogGateStickyScrollAndDecidedApprovalClassification() {
        // 1) Public AgentBackgroundReattach task status helpers
        XCTAssertTrue(AgentBackgroundReattach.isActiveTaskStatus("running"))
        XCTAssertTrue(AgentBackgroundReattach.isActiveTaskStatus("awaiting_approval"))
        XCTAssertTrue(AgentBackgroundReattach.isActiveTaskStatus("awaiting_input"))
        XCTAssertFalse(AgentBackgroundReattach.isActiveTaskStatus("done"))
        XCTAssertTrue(AgentBackgroundReattach.isTerminalTaskStatus("done"))
        XCTAssertTrue(AgentBackgroundReattach.isTerminalTaskStatus("cancelled"))
        XCTAssertTrue(AgentBackgroundReattach.isTerminalTaskStatus("error"))
        XCTAssertFalse(AgentBackgroundReattach.isTerminalTaskStatus("running"))
        XCTAssertFalse(AgentBackgroundReattach.isTerminalTaskStatus(""))

        // 2) awaitingFreshCatalog prevents premature agentAutoReconnectAttempt reset while keeping catalogLoaded=true
        let claude = AgentDescriptor(id: "claude", name: "Claude Code", available: true, supportsStream: true, supportsPty: true)
        let loaded = AgentSessionState(
            catalogLoaded: true,
            agents: [claude],
            allowedRoots: ["/repo"],
            selectedAgentId: "claude",
            selectedCwd: "/repo",
            conversationId: "conv-1"
        )
        XCTAssertTrue(AgentAutoReconnectPolicy.shouldResetReconnectAttempt(phaseConnected: true, agentState: loaded))
        let paused = AgentStreamReducer.pauseForTransportDisconnect(state: loaded)
        XCTAssertTrue(paused.catalogLoaded)
        XCTAssertTrue(paused.awaitingFreshCatalog)
        XCTAssertFalse(AgentAutoReconnectPolicy.shouldResetReconnectAttempt(phaseConnected: true, agentState: paused))
        let prepped = AgentStreamReducer.prepareForReconnect(state: paused)
        XCTAssertTrue(prepped.catalogLoaded)
        XCTAssertTrue(prepped.awaitingFreshCatalog)
        XCTAssertFalse(AgentAutoReconnectPolicy.shouldResetReconnectAttempt(phaseConnected: true, agentState: prepped))
        let freshCat = AgentCatalog(agents: [claude], allowedRoots: ["/repo"], defaultAgentId: "claude", defaultCwd: "/repo")
        let afterCat = AgentStreamReducer.reduce(state: prepped, message: AgentMessage(type: AgentMessage.typeCatalog, catalog: freshCat))
        XCTAssertTrue(afterCat.catalogLoaded)
        XCTAssertFalse(afterCat.awaitingFreshCatalog)
        XCTAssertTrue(AgentAutoReconnectPolicy.shouldResetReconnectAttempt(phaseConnected: true, agentState: afterCat))

        // 3) Sticky-scroll state machine: horizontal dominance ignored, tool collapse never snaps back, downward drag re-engages
        var scroll = AgentStickyScrollState()
        scroll.handleDrag(translationWidth: 48, translationHeight: 14, now: 10.0)
        XCTAssertTrue(scroll.autoFollowBottom, "Horizontal scroll over code block must not pause auto-follow")
        scroll.handleDrag(translationWidth: 0, translationHeight: 8, now: 10.5)
        XCTAssertTrue(scroll.autoFollowBottom, "Small vertical jitter <= 10pt must not pause auto-follow")
        scroll.handleDrag(translationWidth: 4, translationHeight: 18, now: 11.0)
        XCTAssertFalse(scroll.autoFollowBottom, "Vertical-dominant scroll up pauses auto-follow")
        scroll.handleBottomVisibilityChanged(visible: false, now: 11.1)
        // Tool card collapses and bottom sentinel appears without a user downward drag
        scroll.handleBottomVisibilityChanged(visible: true, now: 12.0)
        XCTAssertFalse(scroll.autoFollowBottom, "Tool-card collapse must not snap back to auto-follow")
        scroll.handleBottomVisibilityChanged(visible: false, now: 12.5)
        // Stale downward drag (> 1.8s earlier) must not allow a later tool collapse to snap back
        scroll.handleDrag(translationWidth: 2, translationHeight: -20, now: 13.0)
        scroll.handleBottomVisibilityChanged(visible: true, now: 15.5)
        XCTAssertFalse(scroll.autoFollowBottom, "Expired downward drag window must not re-engage on later appearance")
        scroll.handleBottomVisibilityChanged(visible: false, now: 15.6)
        // Active downward drag + bottom sentinel appearance within momentum window cleanly re-engages
        scroll.handleDrag(translationWidth: 2, translationHeight: -24, now: 16.0)
        scroll.handleBottomVisibilityChanged(visible: true, now: 16.5)
        XCTAssertTrue(scroll.autoFollowBottom, "Manually scrolling back to bottom re-engages auto-follow")
        // Already-visible bottom sentinel + downward drag after slight upward scroll re-engages immediately
        scroll.handleDrag(translationWidth: 0, translationHeight: 16, now: 17.0)
        XCTAssertFalse(scroll.autoFollowBottom)
        scroll.handleDrag(translationWidth: 0, translationHeight: -16, now: 17.2)
        XCTAssertTrue(scroll.autoFollowBottom)
        // Conversation switch resets cleanly
        scroll.handleDrag(translationWidth: 0, translationHeight: 20, now: 18.0)
        XCTAssertFalse(scroll.autoFollowBottom)
        scroll.resetToBottom()
        XCTAssertTrue(scroll.autoFollowBottom)
        XCTAssertFalse(scroll.userDraggedTowardBottom)

        // 4) backgroundNeedsYouBanner: decided approval + pending question classifies as awaiting_input, ranked below genuine awaiting_approval
        let decidedApproval = AgentApprovalRequest(id: "ap-old", title: "Old bash", decision: "approve")
        let pendingQuestion = AgentQuestionRequest(id: "q-new", title: "Pick env", status: "")
        let pendingApproval = AgentApprovalRequest(id: "ap-live", title: "Deploy prod", decision: "")
        let taskDecidedApPlusQuestion = AgentTaskSummary(
            taskId: "t-q",
            runId: "t-q",
            agentId: "claude",
            cwd: "/repo",
            conversationId: "conv-q",
            title: "Question task",
            status: AgentCockpitPolicy.taskStatusRunning,
            updatedAt: 500,
            pendingApproval: decidedApproval,
            pendingQuestion: pendingQuestion
        )
        let stOnlyQuestion = AgentSessionState(
            catalogLoaded: true,
            agents: [claude],
            selectedAgentId: "claude",
            selectedCwd: "/repo",
            conversationId: "conv-fg",
            supportsTasks: true,
            tasks: [taskDecidedApPlusQuestion]
        )
        let qBanner = AgentBackgroundStatusHelper.backgroundNeedsYouBanner(in: stOnlyQuestion)
        XCTAssertEqual(qBanner?.conversationId, "conv-q")
        XCTAssertEqual(qBanner?.status, AgentCockpitPolicy.taskStatusAwaitingInput)
        XCTAssertEqual(qBanner?.isAwaitingApproval, false)

        let taskTrueApproval = AgentTaskSummary(
            taskId: "t-ap",
            runId: "t-ap",
            agentId: "claude",
            cwd: "/repo",
            conversationId: "conv-ap",
            title: "Approval task",
            status: AgentCockpitPolicy.taskStatusRunning,
            updatedAt: 100,
            pendingApproval: pendingApproval
        )
        let stBoth = AgentSessionState(
            catalogLoaded: true,
            agents: [claude],
            selectedAgentId: "claude",
            selectedCwd: "/repo",
            conversationId: "conv-fg",
            supportsTasks: true,
            tasks: [taskDecidedApPlusQuestion, taskTrueApproval]
        )
        let prioritized = AgentBackgroundStatusHelper.backgroundNeedsYouBanner(in: stBoth)
        XCTAssertEqual(prioritized?.conversationId, "conv-ap")
        XCTAssertEqual(prioritized?.status, AgentCockpitPolicy.taskStatusAwaitingApproval)
        XCTAssertEqual(prioritized?.isAwaitingApproval, true)
    }

}
