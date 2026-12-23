package top.syngnat.deskpeer.core.session

import org.webrtc.RtpCapabilities
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class VideoCodecNegotiationTest {
    private val local = listOf(VideoCodec.VP9, VideoCodec.VP8, VideoCodec.AV1)
    private val agent = listOf(VideoCodec.VP9, VideoCodec.VP8, VideoCodec.AV1)

    @Test fun negotiationAdvertisesAllCommonCodecsInAv1Vp9Vp8Order() {
        assertEquals(
            listOf(VideoCodec.AV1, VideoCodec.VP9, VideoCodec.VP8),
            videoCodecNegotiationOrder(local, agent),
        )
    }

    @Test fun negotiationFiltersCodecsMissingFromEitherSide() {
        assertEquals(
            listOf(VideoCodec.VP9, VideoCodec.VP8),
            videoCodecNegotiationOrder(local, listOf(VideoCodec.VP9, VideoCodec.VP8)),
        )
        assertEquals(
            listOf(VideoCodec.VP8),
            videoCodecNegotiationOrder(listOf(VideoCodec.VP8), listOf(VideoCodec.VP8, VideoCodec.AV1)),
        )
    }

    @Test fun negotiationAllowsAv1AsOnlyCodec() {
        assertEquals(
            listOf(VideoCodec.AV1),
            videoCodecNegotiationOrder(listOf(VideoCodec.AV1), listOf(VideoCodec.AV1)),
        )
    }

    @Test fun automaticCodecPrefersAv1ThenVp9ThenVp8() {
        assertEquals(VideoCodec.AV1, automaticVideoCodec(listOf(VideoCodec.VP9, VideoCodec.VP8, VideoCodec.AV1)))
        assertEquals(VideoCodec.VP9, automaticVideoCodec(listOf(VideoCodec.VP9, VideoCodec.VP8)))
        assertEquals(VideoCodec.VP8, automaticVideoCodec(listOf(VideoCodec.VP8)))
        assertEquals(VideoCodec.AV1, automaticVideoCodec(listOf(VideoCodec.AV1)))
        assertNull(automaticVideoCodec(emptyList()))
    }

    @Test fun fallbackMovesAv1ToVp9ToVp8ThenStops() {
        val all = listOf(VideoCodec.AV1, VideoCodec.VP9, VideoCodec.VP8)
        assertEquals(VideoCodec.VP9, nextVideoCodecFallback(VideoCodec.AV1, all))
        assertEquals(VideoCodec.VP8, nextVideoCodecFallback(VideoCodec.AV1, listOf(VideoCodec.VP8, VideoCodec.AV1)))
        assertEquals(VideoCodec.VP8, nextVideoCodecFallback(VideoCodec.VP9, all))
        assertNull(nextVideoCodecFallback(VideoCodec.VP9, listOf(VideoCodec.AV1, VideoCodec.VP9)))
        assertNull(nextVideoCodecFallback(VideoCodec.VP8, all))
    }

    @Test fun legacyJpegWireValuesAreNotVideoCodecs() {
        assertNull(VideoCodec.fromWire("jpeg"))
        assertNull(VideoCodec.fromTransport("jpeg-datachannel"))
    }

    @Test fun rtpCapabilityNamesAreFilteredStrictly() {
        assertEquals(VideoCodec.VP9, VideoCodec.fromRtpName("VP9"))
        assertEquals(VideoCodec.VP8, VideoCodec.fromRtpName("vp8"))
        assertEquals(VideoCodec.AV1, VideoCodec.fromRtpName("AV1"))
        assertEquals(VideoCodec.VP9, VideoCodec.fromRtpName("video/VP9"))
        assertEquals(VideoCodec.VP8, VideoCodec.fromRtpName("video/vp8"))
        assertEquals(VideoCodec.AV1, VideoCodec.fromRtpName("video/AV1"))
        assertEquals(VideoCodec.AV1, VideoCodec.fromRtpName("AV1X"))
        assertEquals(VideoCodec.HEVC, VideoCodec.fromRtpName("HEVC"))
        assertEquals(VideoCodec.HEVC, VideoCodec.fromRtpName("video/H265"))
        assertEquals(VideoCodec.H264, VideoCodec.fromRtpName("H264"))
        assertEquals(VideoCodec.H264, VideoCodec.fromRtpName("video/AVC"))
        assertNull(VideoCodec.fromRtpName("RTX"))
        assertNull(VideoCodec.fromRtpName("video/x-deskpeer-fec"))
    }

    @Test fun hevcAndH264NegotiationOrderAndAliasesWork() {
        val all = listOf(VideoCodec.VP8, VideoCodec.VP9, VideoCodec.H264, VideoCodec.AV1, VideoCodec.HEVC)
        assertEquals(
            listOf(VideoCodec.HEVC, VideoCodec.AV1, VideoCodec.H264, VideoCodec.VP9, VideoCodec.VP8),
            videoCodecNegotiationOrder(all, all),
        )
        assertEquals(VideoCodec.HEVC, automaticVideoCodec(all))
        assertEquals(VideoCodec.AV1, nextVideoCodecFallback(VideoCodec.HEVC, all))
        assertEquals(VideoCodec.H264, nextVideoCodecFallback(VideoCodec.AV1, all))
        assertEquals(VideoCodec.VP9, nextVideoCodecFallback(VideoCodec.H264, all))

        assertEquals(VideoCodec.HEVC, VideoCodec.fromWire("h265"))
        assertEquals(VideoCodec.HEVC, VideoCodec.fromWire("H.265"))
        assertEquals(VideoCodec.H264, VideoCodec.fromWire("h.264"))
        assertEquals(VideoCodec.H264, VideoCodec.fromWire("avc"))
        assertEquals(VideoCodec.HEVC, VideoCodec.fromTransport("hevc-rtp"))
        assertEquals(VideoCodec.H264, VideoCodec.fromTransport("h264-rtp"))
        assertTrue(VideoCodec.HEVC.isRtp && VideoCodec.H264.isRtp)
    }

    @Test fun eachMlineKeepsOnlyItsPrimaryCodecAndMatchingRtx() {
        val codec = { payloadType: Int, name: String, apt: Int? ->
            RtpCapabilities.CodecCapability().apply {
                preferredPayloadType = payloadType
                this.name = name
                parameters = if (apt == null) emptyMap() else mapOf("apt" to apt.toString())
            }
        }
        val vp9 = codec(98, "VP9", null)
        val vp9Alt = codec(100, "VP9", null)
        val vp9Rtx = codec(99, "RTX", 98)
        val vp8 = codec(96, "VP8", null)
        val vp8Rtx = codec(97, "RTX", 96)
        val all = listOf(vp9, vp9Rtx, vp9Alt, vp8, vp8Rtx)

        assertEquals(
            listOf(98, 100, 99),
            videoCodecPreferences(listOf(vp9, vp9Alt), all).map { it.preferredPayloadType },
        )
        assertEquals(
            listOf(96, 97),
            videoCodecPreferences(listOf(vp8), all).map { it.preferredPayloadType },
        )

        val attempts = videoCodecPreferenceAttempts(listOf(vp9, vp9Alt), all)
        assertEquals(
            listOf(
                listOf(98, 100, 99),
                listOf(98, 100),
                listOf(98),
            ),
            attempts.map { list -> list.map { it.preferredPayloadType } },
        )
        assertEquals(
            listOf(listOf(96)),
            videoCodecPreferenceAttempts(listOf(vp8), listOf(vp8)).map { list -> list.map { it.preferredPayloadType } },
        )
    }

    @Test fun videoCodecFailureDiagnosticsClassifyMissingSideAndFormatSummary() {
        val vp9AndVp8 = listOf(VideoCodec.VP9, VideoCodec.VP8)
        assertEquals(
            VideoCodecFailureReason.REMOTE_EMPTY,
            diagnoseVideoCodecFailure(local = vp9AndVp8, remote = emptyList(), negotiated = emptyList()),
        )
        assertEquals(
            VideoCodecFailureReason.LOCAL_EMPTY,
            diagnoseVideoCodecFailure(local = emptyList(), remote = vp9AndVp8, negotiated = emptyList()),
        )
        assertEquals(
            VideoCodecFailureReason.NO_OVERLAP,
            diagnoseVideoCodecFailure(
                local = listOf(VideoCodec.VP8),
                remote = listOf(VideoCodec.AV1),
                negotiated = emptyList(),
            ),
        )
        assertEquals(
            VideoCodecFailureReason.TRANSCEIVER_FAILED,
            diagnoseVideoCodecFailure(local = vp9AndVp8, remote = vp9AndVp8, negotiated = vp9AndVp8),
        )
        assertEquals("AV1/VP9", formatVideoCodecSummary(listOf(VideoCodec.AUTO, VideoCodec.AV1, VideoCodec.VP9, VideoCodec.AV1), "none"))
        assertEquals("none", formatVideoCodecSummary(emptyList(), "none"))
    }

    @Test fun selectIceUrlsPrefersStunOrDerivesFromTurnForP2P() {
        val turnOnly = listOf(
            "turn:turn.syngnat.top:3478?transport=udp",
            "turns:turn.syngnat.top:5349?transport=tcp",
        )
        assertEquals(listOf("stun:stun.syngnat.top:3478"), selectIceUrls(turnOnly, forceTurn = false))
        assertEquals(turnOnly, selectIceUrls(turnOnly, forceTurn = true))

        val mixed = listOf("stun:stun.example.com:3478") + turnOnly
        assertEquals(listOf("stun:stun.example.com:3478"), selectIceUrls(mixed, forceTurn = false))

        val ipTurnOnly = listOf(
            "turn:23.132.252.108:3478?transport=udp",
            "turns:turn.syngnat.top:5349?transport=tcp",
        )
        assertEquals(listOf("stun:23.132.252.108:3478"), selectIceUrls(ipTurnOnly, forceTurn = false))

        val ipv6TurnOnly = listOf("turn:[2001:db8::1]:3478?transport=udp")
        assertEquals(listOf("stun:[2001:db8::1]:3478"), selectIceUrls(ipv6TurnOnly, forceTurn = false))
    }

    @Test fun iceCandidateFilteringRejectsFakeIpAndRespectsTransportMode() {
        val fakeHost = "candidate:1 1 udp 2122260223 198.18.0.1 50000 typ host"
        val fakeHigh = "candidate:1 1 udp 2122260223 198.19.255.254 50000 typ host"
        val realHost = "candidate:1 1 udp 2122260223 192.168.1.142 50000 typ host"
        val realSrflx = "candidate:2 1 udp 1686052607 14.216.58.66 12452 typ srflx raddr 192.168.1.142 rport 50000"
        val relay = "candidate:3 1 udp 41885439 23.132.252.108 50002 typ relay raddr 14.216.58.66 rport 12452"

        assertTrue(isFakeIpIceCandidate(fakeHost))
        assertTrue(isFakeIpIceCandidate(fakeHigh))
        assertFalse(isFakeIpIceCandidate(realHost))
        assertFalse(isFakeIpIceCandidate("candidate:1 1 udp 2122260223 198.20.0.1 50000 typ host"))

        assertFalse(isIceCandidateAllowed(fakeHost, forceTurn = false))
        assertFalse(isIceCandidateAllowed(fakeHost, forceTurn = true))
        assertTrue(isIceCandidateAllowed(realHost, forceTurn = false))
        assertTrue(isIceCandidateAllowed(realSrflx, forceTurn = false))
        assertFalse(isIceCandidateAllowed(relay, forceTurn = false))

        assertFalse(isIceCandidateAllowed(realHost, forceTurn = true))
        assertFalse(isIceCandidateAllowed(realSrflx, forceTurn = true))
        assertTrue(isIceCandidateAllowed(relay, forceTurn = true))

        assertTrue(isTurnIceUrl("turn:turn.syngnat.top:3478?transport=udp"))
        assertTrue(isTurnIceUrl("turns:turn.syngnat.top:5349?transport=tcp"))
        assertFalse(isTurnIceUrl("stun:stun.syngnat.top:3478"))
        assertFalse(isTurnIceUrl("stuns:stun.syngnat.top:5349"))

        val loopbackV4 = "candidate:4 1 udp 2122260223 127.0.0.1 60095 typ host"
        val loopbackV4Other = "candidate:4 1 udp 2122260223 127.0.1.1 60096 typ host"
        val unspecifiedV4 = "candidate:5 1 udp 2122260223 0.0.0.0 60097 typ host"
        val loopbackV6 = "candidate:6 1 tcp 2122260223 ::1 35914 typ host tcptype active"
        val unspecifiedV6 = "candidate:7 1 udp 2122260223 :: 35915 typ host"
        for (c in listOf(loopbackV4, loopbackV4Other, unspecifiedV4, loopbackV6, unspecifiedV6)) {
            assertTrue(isLoopbackOrUnspecifiedIceCandidate(c))
            assertFalse(isIceCandidateAllowed(c, forceTurn = false))
            assertFalse(isIceCandidateAllowed(c, forceTurn = true))
        }
        assertFalse(isLoopbackOrUnspecifiedIceCandidate(realHost))
        assertFalse(isLoopbackOrUnspecifiedIceCandidate(realSrflx))
        assertFalse(isLoopbackOrUnspecifiedIceCandidate(relay))
    }

    @Test fun p2pIceServerUrlsPreservesConfiguredStunAndAddsFallbackOnlyWhenEmpty() {
        val urls = listOf(
            "stun:stun.syngnat.top:3478",
            "turn:turn.syngnat.top:3478?transport=udp",
            "turns:turn.syngnat.top:5349?transport=tcp",
        )
        assertEquals(
            listOf("stun:stun.syngnat.top:3478"),
            p2pIceServerUrls(urls, forceTurn = false),
        )
        val dualStun = listOf("stun:43.139.148.5:3478", "stun:23.132.252.108:3478")
        assertEquals(dualStun, p2pIceServerUrls(dualStun, forceTurn = false))

        assertEquals(
            listOf("stun:stun.chat.bilibili.com:3478"),
            p2pIceServerUrls(emptyList(), forceTurn = false),
        )

        assertEquals(
            listOf(
                "turn:turn.syngnat.top:3478?transport=udp",
                "turns:turn.syngnat.top:5349?transport=tcp",
            ),
            p2pIceServerUrls(urls, forceTurn = true),
        )
        val loopbackOnly = listOf("stun:127.0.0.1:3478")
        assertEquals(loopbackOnly, p2pIceServerUrls(loopbackOnly, forceTurn = false))
    }

    @Test fun remainingP2PPunchGraceMsProtectsActivePunchWindow() {
        assertEquals(0L, remainingP2PPunchGraceMs(forceTurn = true, everConnected = false, remoteAnswerAtMs = 1_000L, nowMs = 2_000L))
        assertEquals(0L, remainingP2PPunchGraceMs(forceTurn = false, everConnected = true, remoteAnswerAtMs = 1_000L, nowMs = 2_000L))
        assertEquals(0L, remainingP2PPunchGraceMs(forceTurn = false, everConnected = false, remoteAnswerAtMs = 0L, nowMs = 2_000L))
        assertEquals(14_500L, remainingP2PPunchGraceMs(forceTurn = false, everConnected = false, remoteAnswerAtMs = 1_000L, nowMs = 4_500L))
        assertEquals(0L, remainingP2PPunchGraceMs(forceTurn = false, everConnected = false, remoteAnswerAtMs = 1_000L, nowMs = 20_000L))
    }

    @Test fun iceIpv6PolicyAllowsGlobalUnicastAndPrioritizesOverIpv4() {
        val globalV6Host = "candidate:10 1 udp 2122194687 240e:3b0:1234::1 50000 typ host"
        val mobileV6Host = "candidate:11 1 udp 2122194687 2409:8a00:1::5 50001 typ host"
        val ipv4Host = "candidate:12 1 udp 2122260223 192.168.1.142 50002 typ host"
        val globalV6Srflx = "candidate:13 1 udp 1685987071 2409:8a00:1::5 50003 typ srflx raddr :: rport 0"
        val ipv4Srflx = "candidate:14 1 udp 1686052607 14.216.58.66 12452 typ srflx raddr 192.168.1.142 rport 50002"

        assertTrue(isIceCandidateAllowed(globalV6Host, forceTurn = false))
        assertTrue(isIceCandidateAllowed(mobileV6Host, forceTurn = false))
        assertTrue(IceIpv6Policy.isGlobalIpv6Candidate(globalV6Host))
        assertFalse(IceIpv6Policy.isGlobalIpv6Candidate(ipv4Host))

        for (bad in listOf(
            "candidate:20 1 udp 2122260223 fdfe:dcba:9876::1 50000 typ host",
            "candidate:21 1 udp 2122260223 fc00::1 50000 typ host",
            "candidate:22 1 udp 2122260223 fe80::1 50000 typ host",
            "candidate:22a 1 udp 2122260223 fe80::1%wlan0 50000 typ host",
            "candidate:22b 1 udp 2122260223 fd00::1%tun0 50000 typ host",
            "candidate:22c 1 udp 2122260223 ::1%lo 50000 typ host",
            "candidate:23 1 udp 2122260223 2001:0:4136:e378::1 50000 typ host",
            "candidate:24 1 udp 2122260223 2002:c000:204::1 50000 typ host",
            "candidate:25 1 udp 2122260223 2001:2::1 50000 typ host",
            "candidate:26 1 udp 2122260223 2001:10::1 50000 typ host",
            "candidate:27 1 udp 2122260223 2001:20::1 50000 typ host",
            "candidate:28 1 udp 2122260223 2001:db8::1 50000 typ host",
            "candidate:29 1 udp 2122260223 3fff::1 50000 typ host",
            "candidate:30 1 udp 2122260223 ::ffff:192.168.1.10 50000 typ host",
            "candidate:31 1 udp 2122260223 ::ffff:c0a8:010a 50000 typ host",
        )) {
            assertTrue("expected disallowed: $bad", IceIpv6Policy.isDisallowedIpv6Candidate(bad))
            assertFalse("expected blocked: $bad", isIceCandidateAllowed(bad, forceTurn = false))
        }

        // Strict ASCII parsing: reject non-ASCII digits, leading zeros, and + signs; preserve .local mDNS hostnames.
        assertFalse(IceIpv6Policy.isGlobalUnicastIpv6("240e::+1"))
        assertFalse(IceIpv6Policy.isGlobalUnicastIpv6("240e::192.168.01.1"))
        assertFalse(IceIpv6Policy.isGlobalUnicastIpv6("240e::١٩٢.168.1.1"))
        assertFalse(IceIpv6Policy.isIpv4Literal("abcdef01-2345.local"))
        assertFalse(IceIpv6Policy.isIpv4Literal("192.168.01.1"))
        assertTrue(IceIpv6Policy.isIpv4Literal("192.168.1.1"))

        val mdnsHost = "candidate:32 1 udp 2122260223 abcdef01-2345.local 50008 typ host"
        assertEquals(mdnsHost, IceIpv6Policy.prioritizeIceCandidateSdp(mdnsHost))

        val ipv4TcpHost = "candidate:33 1 tcp 2128609279 192.168.1.142 50009 typ host tcptype active"
        val ipv6TcpHost = "candidate:34 1 tcp 2128609279 240e:3b0:1234::1 50010 typ host tcptype active"
        assertEquals(ipv6TcpHost, IceIpv6Policy.prioritizeIceCandidateSdp(ipv6TcpHost))

        fun prio(sdp: String): Long = sdp.split(Regex("\\s+"))[3].toLong()
        val shapedV6Host = IceIpv6Policy.prioritizeIceCandidateSdp(globalV6Host)
        val shapedV4Host = IceIpv6Policy.prioritizeIceCandidateSdp(ipv4Host)
        val shapedV6Srflx = IceIpv6Policy.prioritizeIceCandidateSdp(globalV6Srflx)
        val shapedV4TcpHost = IceIpv6Policy.prioritizeIceCandidateSdp(ipv4TcpHost)
        val rfcPrflx = (110L shl 24) or (65535L shl 8) or 255L
        assertTrue(prio(shapedV6Host) > prio(shapedV6Srflx))
        assertTrue(prio(shapedV6Srflx) > prio(shapedV4Host))
        assertTrue(prio(shapedV4Host) > rfcPrflx)
        assertTrue(prio(shapedV4Host) > prio(ipv4Srflx))
        assertTrue(prio(shapedV4TcpHost) < prio(ipv4Srflx))
    }

    @Test fun prioritizeAndFilterSdpPreservesLineEndingsAndFiltersEmbeddedCandidates() {
        for (eol in listOf("\r\n", "\n")) {
            val raw = listOf(
                "v=0",
                "a=fingerprint:sha-256 11:22:33",
                "a=candidate:1 1 udp 2122260223 192.168.1.10 50000 typ host",
                "a=candidate:2 1 udp 2122194687 240e:3b0:1234::1 50001 typ host",
                "a=candidate:3 1 udp 2122260223 fe80::1%wlan0 50002 typ host",
                "a=candidate:4 1 udp 2122260223 2001:db8::1 50003 typ host",
                "a=candidate:5 1 udp 2122260223 ::ffff:192.168.1.10 50004 typ host",
                "a=candidate:6 1 udp 41885439 23.132.252.108 50005 typ relay",
                "a=candidate:7 1 tcp 2128609279 192.168.1.10 50006 typ host tcptype active",
                "a=end-of-candidates",
            ).joinToString(eol) + eol

            val p2pSdp = IceIpv6Policy.prioritizeAndFilterSdp(raw, forceRelay = false, p2pOnly = true)
            if (eol == "\n") {
                assertFalse(p2pSdp.contains("\r\n"))
            } else {
                assertFalse(p2pSdp.replace("\r\n", "").contains("\n"))
            }
            assertTrue(p2pSdp.contains("a=fingerprint:sha-256 11:22:33$eol"))
            assertFalse(p2pSdp.contains("fe80::1%wlan0"))
            assertFalse(p2pSdp.contains("2001:db8::1"))
            assertFalse(p2pSdp.contains("::ffff:192.168.1.10"))
            assertFalse(p2pSdp.contains("typ relay"))

            val keptLines = p2pSdp.split(eol).filter { it.startsWith("a=candidate:") }
            assertEquals(3, keptLines.size)
            val v4Prio = keptLines[0].split(Regex("\\s+"))[3].toLong()
            val v6Prio = keptLines[1].split(Regex("\\s+"))[3].toLong()
            val tcp4Prio = keptLines[2].split(Regex("\\s+"))[3].toLong()
            assertTrue(v6Prio > v4Prio)
            assertTrue(tcp4Prio < v4Prio)

            val relaySdp = IceIpv6Policy.prioritizeAndFilterSdp(raw, forceRelay = true, p2pOnly = false)
            val relayKept = relaySdp.split(eol).filter { it.startsWith("a=candidate:") }
            assertEquals(1, relayKept.size)
            assertTrue(relayKept[0].contains("typ relay"))
        }
    }

    @Test fun videoFirstFrameWatchdogTimeoutMatchesAgentTimeout() {
        assertEquals(17_000L, videoFirstFrameWatchdogTimeoutMs(VideoCodec.AV1))
        assertEquals(12_000L, videoFirstFrameWatchdogTimeoutMs(VideoCodec.VP9))
        assertEquals(12_000L, videoFirstFrameWatchdogTimeoutMs(VideoCodec.VP8))
        assertEquals(12_000L, videoFirstFrameWatchdogTimeoutMs(VideoCodec.AUTO))
    }

    @Test fun normalizeVideoFpsAllowsSupportedRatesAndDefaultsOthers() {
        assertEquals(listOf(30, 60, 90, 120), SUPPORTED_VIDEO_FPS_OPTIONS)
        assertEquals(30, normalizeVideoFps(30))
        assertEquals(60, normalizeVideoFps(60))
        assertEquals(90, normalizeVideoFps(90))
        assertEquals(120, normalizeVideoFps(120))
        assertEquals(60, normalizeVideoFps(144))
        assertEquals(60, normalizeVideoFps(0))
    }

    @Test fun normalizeSessionBitrateCapMbpsClampsManualRangeAndAllowsAuto() {
        assertEquals(0, SessionQuality().maxBitrateMbps)
        assertEquals(0, normalizeSessionBitrateCapMbps(0))
        assertEquals(0, normalizeSessionBitrateCapMbps(-5))
        assertEquals(4, normalizeSessionBitrateCapMbps(1))
        assertEquals(4, normalizeSessionBitrateCapMbps(4))
        assertEquals(24, normalizeSessionBitrateCapMbps(24))
        assertEquals(100, normalizeSessionBitrateCapMbps(100))
        assertEquals(100, normalizeSessionBitrateCapMbps(250))
    }

    @Test fun stalePendingCodecStatusAllowsFastHostFallbackWhenPendingRemoved() {
        // In-flight stale status while host still advertises pending codec: ignore within window.
        assertTrue(
            shouldIgnoreStalePendingCodecStatus(
                reported = VideoCodec.VP9,
                pending = VideoCodec.AV1,
                previous = VideoCodec.VP9,
                statusCodecs = listOf(VideoCodec.AV1, VideoCodec.VP9, VideoCodec.VP8),
                elapsedMs = 300L,
            ),
        )
        // Legacy host omitting codecs list: ignore within window.
        assertTrue(
            shouldIgnoreStalePendingCodecStatus(
                reported = VideoCodec.VP9,
                pending = VideoCodec.AV1,
                previous = VideoCodec.VP9,
                statusCodecs = emptyList(),
                elapsedMs = 300L,
            ),
        )
        // Fast host fallback removed AV1 from statusCodecs: must NOT be ignored!
        assertFalse(
            shouldIgnoreStalePendingCodecStatus(
                reported = VideoCodec.VP9,
                pending = VideoCodec.AV1,
                previous = VideoCodec.VP9,
                statusCodecs = listOf(VideoCodec.VP9, VideoCodec.VP8),
                elapsedMs = 300L,
            ),
        )
        // Window expired or different codec reported: must NOT be ignored.
        assertFalse(
            shouldIgnoreStalePendingCodecStatus(
                reported = VideoCodec.VP9,
                pending = VideoCodec.AV1,
                previous = VideoCodec.VP9,
                statusCodecs = listOf(VideoCodec.AV1, VideoCodec.VP9),
                elapsedMs = 1_600L,
            ),
        )
        assertFalse(
            shouldIgnoreStalePendingCodecStatus(
                reported = VideoCodec.VP8,
                pending = VideoCodec.AV1,
                previous = VideoCodec.VP9,
                statusCodecs = listOf(VideoCodec.AV1, VideoCodec.VP9, VideoCodec.VP8),
                elapsedMs = 300L,
            ),
        )
    }

    @Test fun singleLegTurnAcceptsRemoteDirectCandidatesWhileKeepingLocalRelayOnly() {
        val remoteSrflx = "candidate:1 1 udp 1686052607 14.216.58.66 21287 typ srflx raddr 192.168.1.10 rport 50000"
        val remoteHostV6 = "candidate:2 1 udp 2122260223 240e:3b0:1234::1 50020 typ host"
        val remoteRelay = "candidate:3 1 udp 41885439 43.139.148.5 49500 typ relay"
        val fakeIp = "candidate:4 1 udp 2122260223 198.18.0.5 50000 typ host"
        val linkLocal = "candidate:5 1 udp 2122260223 fe80::1%wlan0 50001 typ host"

        // Forced TURN remote trickle accepts srflx/host/relay while blocking Fake-IP and link-local.
        assertTrue(isRemoteIceCandidateAllowed(remoteSrflx, forceTurn = true))
        assertTrue(isRemoteIceCandidateAllowed(remoteHostV6, forceTurn = true))
        assertTrue(isRemoteIceCandidateAllowed(remoteRelay, forceTurn = true))
        assertFalse(isRemoteIceCandidateAllowed(fakeIp, forceTurn = true))
        assertFalse(isRemoteIceCandidateAllowed(linkLocal, forceTurn = true))

        // Forced TURN local filter still strictly rejects non-relay candidates.
        assertFalse(isIceCandidateAllowed(remoteSrflx, forceTurn = true))
        assertTrue(isIceCandidateAllowed(remoteRelay, forceTurn = true))

        // P2P-only remote filter still rejects relay candidates.
        assertFalse(isRemoteIceCandidateAllowed(remoteRelay, forceTurn = false))
        assertTrue(isRemoteIceCandidateAllowed(remoteSrflx, forceTurn = false))

        // Forced TURN remote SDP keeps remote srflx + relay while stripping disallowed IPs.
        val answerSdp = listOf(
            "v=0",
            "a=$remoteSrflx",
            "a=$remoteRelay",
            "a=$fakeIp",
            "a=$linkLocal",
        ).joinToString("\r\n") + "\r\n"
        val remoteFiltered = IceIpv6Policy.prioritizeAndFilterRemoteSdp(answerSdp, p2pOnly = false)
        assertTrue(remoteFiltered.contains("14.216.58.66"))
        assertTrue(remoteFiltered.contains("43.139.148.5"))
        assertFalse(remoteFiltered.contains("198.18.0.5"))
        assertFalse(remoteFiltered.contains("fe80::1"))

        // Local Offer SDP in forced TURN keeps ONLY relay.
        val localFiltered = IceIpv6Policy.prioritizeAndFilterSdp(answerSdp, forceRelay = true, p2pOnly = false)
        assertFalse(localFiltered.contains("14.216.58.66"))
        assertTrue(localFiltered.contains("43.139.148.5"))
    }

    @Test fun transientDesktopWarningDefersCodecFallbackWatchdog() {
        assertTrue(shouldDeferCodecStallWatchdog(transientDesktopWarningActive = true))
        assertFalse(shouldDeferCodecStallWatchdog(transientDesktopWarningActive = false))
    }

    @Test fun resolveHostCodecRecommendationDistinguishesHostSoftwareAndHardwareAV1() {
        val negotiated = listOf(VideoCodec.HEVC, VideoCodec.AV1, VideoCodec.H264, VideoCodec.VP9)
        val macHw = listOf(VideoCodec.HEVC, VideoCodec.H264)

        assertEquals(
            HostCodecRecommendation(
                activeCodec = VideoCodec.AV1,
                hostUsesSoftwareEncoding = true,
                localUsesSoftwareDecode = false,
            ),
            resolveHostCodecRecommendation(
                selectedCodec = VideoCodec.AV1,
                activeCodec = VideoCodec.AV1,
                negotiatedCodecs = negotiated,
                remoteHardwareEncoders = macHw,
                localHardwareDecodeCodecs = setOf(VideoCodec.HEVC, VideoCodec.AV1, VideoCodec.H264),
            ),
        )
        assertEquals(
            HostCodecRecommendation(
                activeCodec = VideoCodec.AV1,
                hostUsesSoftwareEncoding = true,
                localUsesSoftwareDecode = true,
            ),
            resolveHostCodecRecommendation(
                selectedCodec = VideoCodec.AV1,
                activeCodec = VideoCodec.AV1,
                negotiatedCodecs = negotiated,
                remoteHardwareEncoders = macHw,
                localHardwareDecodeCodecs = setOf(VideoCodec.HEVC, VideoCodec.H264),
            ),
        )
        assertNull(
            resolveHostCodecRecommendation(
                selectedCodec = VideoCodec.AV1,
                activeCodec = VideoCodec.AV1,
                negotiatedCodecs = negotiated,
                remoteHardwareEncoders = listOf(VideoCodec.HEVC, VideoCodec.AV1, VideoCodec.H264),
                localHardwareDecodeCodecs = setOf(VideoCodec.HEVC, VideoCodec.AV1, VideoCodec.H264),
            ),
        )
        // Legacy host omitting hardware_encoders stays unknown for AV1 on hardware-decode client.
        assertNull(
            resolveHostCodecRecommendation(
                selectedCodec = VideoCodec.AV1,
                activeCodec = VideoCodec.AV1,
                negotiatedCodecs = negotiated,
                remoteHardwareEncoders = emptyList(),
                localHardwareDecodeCodecs = setOf(VideoCodec.HEVC, VideoCodec.AV1, VideoCodec.H264),
            ),
        )
        assertNull(
            resolveHostCodecRecommendation(
                selectedCodec = VideoCodec.HEVC,
                activeCodec = VideoCodec.HEVC,
                negotiatedCodecs = negotiated,
                remoteHardwareEncoders = macHw,
                localHardwareDecodeCodecs = setOf(VideoCodec.HEVC, VideoCodec.H264),
            ),
        )
        assertNull(
            resolveHostCodecRecommendation(
                selectedCodec = VideoCodec.AV1,
                activeCodec = VideoCodec.AV1,
                negotiatedCodecs = listOf(VideoCodec.AV1, VideoCodec.H264),
                remoteHardwareEncoders = macHw,
                localHardwareDecodeCodecs = setOf(VideoCodec.HEVC, VideoCodec.H264),
            ),
        )
    }
}
