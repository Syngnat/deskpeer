import CryptoKit
import Darwin
import DeskPeerCore
import Foundation

extension DeskPeerCoreVerify {
    static func verifyVideoCodecAndMediaPolicy() throws {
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

    }

    static func verifyNatProbeAdvanced() async throws {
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

    }

    static func verifyEncoderAndTurnNodes() async throws {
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

    }
}
