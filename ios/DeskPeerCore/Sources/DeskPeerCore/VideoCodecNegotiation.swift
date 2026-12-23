import Foundation

public enum VideoCodec: String, CaseIterable, Sendable {
    case auto = "auto"
    case hevc = "hevc"
    case av1 = "av1"
    case h264 = "h264"
    case vp9 = "vp9"
    case vp8 = "vp8"

    public var wireValue: String {
        rawValue
    }

    public var transport: String {
        switch self {
        case .auto: return ""
        case .hevc: return "hevc-rtp"
        case .av1: return "av1-rtp"
        case .h264: return "h264-rtp"
        case .vp9: return "vp9-rtp"
        case .vp8: return "vp8-rtp"
        }
    }

    public var isRtp: Bool {
        self != .auto
    }

    public var hudLabel: String {
        self == .auto ? "—" : rawValue.uppercased()
    }

    public static func fromWire(_ value: String?) -> VideoCodec? {
        guard let v = value?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(), !v.isEmpty else {
            return nil
        }
        if let direct = VideoCodec(rawValue: v) {
            return direct
        }
        switch v {
        case "h265", "h.265": return .hevc
        case "h.264", "avc": return .h264
        default: return nil
        }
    }

    public static func fromTransport(_ value: String?) -> VideoCodec? {
        guard let v = value?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(), !v.isEmpty else {
            return nil
        }
        return allCases.first { !$0.transport.isEmpty && $0.transport == v }
    }

    public static func fromRtpName(_ value: String?) -> VideoCodec? {
        guard var normalized = value?.trimmingCharacters(in: .whitespacesAndNewlines).uppercased(),
              !normalized.isEmpty else {
            return nil
        }
        if normalized.hasPrefix("VIDEO/") {
            normalized = String(normalized.dropFirst("VIDEO/".count))
        }
        switch normalized {
        case "HEVC", "H265", "H.265": return .hevc
        case "AV1", "AV1X": return .av1
        case "H264", "H.264", "AVC": return .h264
        case "VP9": return .vp9
        case "VP8": return .vp8
        default: return nil
        }
    }
}

public struct HostCodecRecommendation: Equatable, Sendable {
    public let activeCodec: VideoCodec
    public let hostUsesSoftwareEncoding: Bool
    public let localUsesSoftwareDecode: Bool

    public init(
        activeCodec: VideoCodec,
        hostUsesSoftwareEncoding: Bool,
        localUsesSoftwareDecode: Bool
    ) {
        self.activeCodec = activeCodec
        self.hostUsesSoftwareEncoding = hostUsesSoftwareEncoding
        self.localUsesSoftwareDecode = localUsesSoftwareDecode
    }
}

public enum VideoCodecNegotiation {
    public static let zeroPlayoutDelayFieldTrialKey = "WebRTC-ZeroPlayoutDelay"
    public static let zeroPlayoutDelayFieldTrialValue = "min_pacing:0ms,max_decode_queue_size:4"
    /// RFC 7798 / draft-ietf-avtcore-hevc-webrtc H.265 Main profile parameters
    /// compatible with DeskPeer's Pion host (`profile-id=1`, tier 0, SRST; level 5.2 = 156).
    public static let h265CodecParameters: [String: String] = [
        "profile-id": "1",
        "tier-flag": "0",
        "level-id": "156",
        "tx-mode": "SRST"
    ]

    public static func isHostHardwareEncoded(
        _ codec: VideoCodec,
        remoteHardwareEncoders: [VideoCodec]
    ) -> (hardware: Bool, known: Bool) {
        guard codec.isRtp else { return (false, false) }
        if !remoteHardwareEncoders.isEmpty {
            return (remoteHardwareEncoders.contains(codec), true)
        }
        switch codec {
        case .hevc, .h264:
            // Route B enforces OS/GPU native hardware encoding on DeskPeer hosts.
            return (true, true)
        case .vp9, .vp8:
            return (false, true)
        case .av1, .auto:
            // Legacy hosts that omit `hardware_encoders` stay unknown for AV1 so
            // RTX 40/50 hosts are never mislabeled as CPU software encoders.
            return (false, false)
        }
    }

    public static func resolveHostCodecRecommendation(
        selectedCodec: VideoCodec,
        activeCodec: VideoCodec,
        negotiatedCodecs: [VideoCodec],
        remoteHardwareEncoders: [VideoCodec],
        localHardwareDecodeCodecs: Set<VideoCodec>
    ) -> HostCodecRecommendation? {
        let target = selectedCodec.isRtp ? selectedCodec : activeCodec
        guard target.isRtp, target != .hevc else { return nil }
        guard negotiatedCodecs.contains(.hevc) else { return nil }
        let hevcStatus = isHostHardwareEncoded(.hevc, remoteHardwareEncoders: remoteHardwareEncoders)
        guard !hevcStatus.known || hevcStatus.hardware else { return nil }

        let targetHost = isHostHardwareEncoded(target, remoteHardwareEncoders: remoteHardwareEncoders)
        let hostSoft = targetHost.known && !targetHost.hardware
        let localSoft = target == .av1 && !localHardwareDecodeCodecs.isEmpty && !localHardwareDecodeCodecs.contains(.av1)
        guard hostSoft || localSoft else { return nil }

        return HostCodecRecommendation(
            activeCodec: target,
            hostUsesSoftwareEncoding: hostSoft,
            localUsesSoftwareDecode: localSoft
        )
    }

    public static func negotiationOrder(local: [VideoCodec], remote: [VideoCodec]) -> [VideoCodec] {
        let localSet = Set(local)
        let remoteSet = Set(remote)
        return [VideoCodec.hevc, .av1, .h264, .vp9, .vp8].filter { localSet.contains($0) && remoteSet.contains($0) }
    }

    public static func automaticCodec(negotiated: [VideoCodec]) -> VideoCodec? {
        if negotiated.contains(.hevc) { return .hevc }
        if negotiated.contains(.av1) { return .av1 }
        if negotiated.contains(.h264) { return .h264 }
        if negotiated.contains(.vp9) { return .vp9 }
        if negotiated.contains(.vp8) { return .vp8 }
        return nil
    }

    public static func resolveAutoVideoStatusDecision(
        reported: VideoCodec,
        negotiated: [VideoCodec]
    ) -> AutoVideoStatusDecision? {
        guard reported.isRtp else { return nil }
        if !negotiated.isEmpty && !negotiated.contains(reported) && automaticCodec(negotiated: negotiated) == nil {
            return nil
        }
        return AutoVideoStatusDecision(
            activateCodec: reported,
            preserveAutoPreference: true,
            emitFallbackWarning: false,
            sendCodecOverride: nil
        )
    }

    public static let supportedFpsOptions: [Int] = [30, 60, 90, 120]

    public static func normalizeFps(_ fps: Int) -> Int {
        supportedFpsOptions.contains(fps) ? fps : 60
    }

    public static func firstFrameWatchdogSeconds(for codec: VideoCodec) -> TimeInterval {
        codec == .av1 ? 17.0 : 12.0
    }

    public static func shouldIgnoreStalePendingCodecStatus(
        reported: VideoCodec,
        pending: VideoCodec?,
        previous: VideoCodec?,
        statusCodecs: [VideoCodec],
        elapsedSeconds: TimeInterval,
        windowSeconds: TimeInterval = 1.5
    ) -> Bool {
        guard let pending, let previous else { return false }
        guard reported == previous else { return false }
        guard elapsedSeconds >= 0 && elapsedSeconds <= windowSeconds else { return false }
        return statusCodecs.isEmpty || statusCodecs.contains(pending)
    }

    public static func nextFallback(active: VideoCodec, negotiated: [VideoCodec]) -> VideoCodec? {
        switch active {
        case .hevc:
            if negotiated.contains(.av1) { return .av1 }
            if negotiated.contains(.h264) { return .h264 }
            if negotiated.contains(.vp9) { return .vp9 }
            if negotiated.contains(.vp8) { return .vp8 }
            return nil
        case .av1:
            if negotiated.contains(.h264) { return .h264 }
            if negotiated.contains(.vp9) { return .vp9 }
            if negotiated.contains(.vp8) { return .vp8 }
            return nil
        case .h264:
            if negotiated.contains(.vp9) { return .vp9 }
            if negotiated.contains(.vp8) { return .vp8 }
            return nil
        case .vp9:
            return negotiated.contains(.vp8) ? .vp8 : nil
        default:
            return nil
        }
    }

    /// Inspects an SDP string and returns the set of supported RTP video codecs present in active `m=video` sections.
    public static func codecsPresentInOfferSdp(_ sdp: String) -> Set<VideoCodec> {
        var found = Set<VideoCodec>()
        let normalized = sdp
            .replacingOccurrences(of: "\r\n", with: "\n")
            .replacingOccurrences(of: "\r", with: "\n")
        var inVideoSection = false
        for rawLine in normalized.split(separator: "\n", omittingEmptySubsequences: false) {
            let line = String(rawLine)
            let lower = line.lowercased()
            if lower.hasPrefix("m=") {
                inVideoSection = lower.hasPrefix("m=video ")
                continue
            }
            guard inVideoSection, lower.hasPrefix("a=rtpmap:") else { continue }
            let rest = String(line.dropFirst("a=rtpmap:".count))
            let fields = rest.split(separator: " ", maxSplits: 1, omittingEmptySubsequences: true)
            guard fields.count == 2 else { continue }
            let encoding = fields[1].split(separator: "/", maxSplits: 1).first.map(String.init) ?? ""
            if let codec = VideoCodec.fromRtpName(encoding)?.takeIfNonAuto {
                found.insert(codec)
            }
        }
        return found
    }

    /// Extracts the primary negotiated codec from each `m=video` section following the `m=video` payload order (RFC 4566), deduplicated.
    public static func firstCodecsPerVideoSection(sdp: String) -> [VideoCodec] {
        var result: [VideoCodec] = []
        var seen = Set<VideoCodec>()
        let normalized = sdp
            .replacingOccurrences(of: "\r\n", with: "\n")
            .replacingOccurrences(of: "\r", with: "\n")

        var sectionPts: [String] = []
        var sectionRtpmap: [String: VideoCodec] = [:]
        var inVideoSection = false

        func flushSection() {
            guard inVideoSection else { return }
            for pt in sectionPts {
                if let codec = sectionRtpmap[pt] {
                    if !seen.contains(codec) {
                        seen.insert(codec)
                        result.append(codec)
                    }
                    break
                }
            }
            sectionPts.removeAll(keepingCapacity: true)
            sectionRtpmap.removeAll(keepingCapacity: true)
        }

        for rawLine in normalized.split(separator: "\n", omittingEmptySubsequences: false) {
            let line = String(rawLine)
            let lower = line.lowercased()
            if lower.hasPrefix("m=") {
                flushSection()
                inVideoSection = lower.hasPrefix("m=video ")
                if inVideoSection {
                    let parts = line.split(separator: " ", omittingEmptySubsequences: true)
                    if parts.count > 3 {
                        sectionPts = parts.dropFirst(3).map(String.init)
                    }
                }
                continue
            }
            guard inVideoSection, lower.hasPrefix("a=rtpmap:") else { continue }
            let rest = String(line.dropFirst("a=rtpmap:".count))
            let fields = rest.split(separator: " ", maxSplits: 1, omittingEmptySubsequences: true)
            guard fields.count == 2 else { continue }
            let pt = String(fields[0])
            let encoding = fields[1].split(separator: "/", maxSplits: 1).first.map(String.init) ?? ""
            if let codec = VideoCodec.fromRtpName(encoding)?.takeIfNonAuto {
                sectionRtpmap[pt] = codec
            }
        }
        flushSection()
        return result
    }

    /// Pins each `m=video` section in an SDP offer to the corresponding codec in `codecs`
    /// plus its associated `RTX` (`apt=<pt>`) payload types, preserving line endings.
    public static func pinVideoOfferSdp(sdp: String, codecs: [VideoCodec]) -> String {
        guard !codecs.isEmpty else { return sdp }
        let lineBreak = sdp.contains("\r\n") ? "\r\n" : "\n"
        let hasTrailingNewline = sdp.hasSuffix("\n")
        var rawLines = sdp.replacingOccurrences(of: "\r\n", with: "\n").split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
        if hasTrailingNewline && rawLines.last == "" {
            rawLines.removeLast()
        }

        var sections: [[String]] = []
        var current: [String] = []
        for line in rawLines {
            if line.hasPrefix("m=") && !current.isEmpty {
                sections.append(current)
                current = [line]
            } else {
                current.append(line)
            }
        }
        if !current.isEmpty {
            sections.append(current)
        }

        var videoIndex = 0
        for idx in sections.indices {
            guard let first = sections[idx].first, first.lowercased().hasPrefix("m=video ") else {
                continue
            }
            if videoIndex < codecs.count {
                sections[idx] = pinVideoSection(lines: sections[idx], target: codecs[videoIndex])
            }
            videoIndex += 1
        }

        let joined = sections.flatMap { $0 }.joined(separator: lineBreak)
        return hasTrailingNewline ? joined + lineBreak : joined
    }

    private static func pinVideoSection(lines: [String], target: VideoCodec) -> [String] {
        guard let mLine = lines.first else { return lines }
        let mParts = mLine.split(separator: " ", omittingEmptySubsequences: true).map(String.init)
        guard mParts.count >= 4 else { return lines }

        var primaryPts: [String] = []
        var rtxPtsByApt: [String: String] = [:]

        for line in lines.dropFirst() {
            let lower = line.lowercased()
            if lower.hasPrefix("a=rtpmap:") {
                let rest = String(line.dropFirst("a=rtpmap:".count))
                let fields = rest.split(separator: " ", maxSplits: 1, omittingEmptySubsequences: true).map(String.init)
                guard fields.count == 2 else { continue }
                let pt = fields[0]
                let encoding = fields[1].split(separator: "/", maxSplits: 1).first.map(String.init) ?? ""
                if VideoCodec.fromRtpName(encoding) == target {
                    primaryPts.append(pt)
                } else if encoding.caseInsensitiveCompare("rtx") == .orderedSame {
                    rtxPtsByApt[pt] = rtxPtsByApt[pt] ?? ""
                }
            }
        }
        guard !primaryPts.isEmpty else { return lines }

        var keptPts = primaryPts
        let primarySet = Set(primaryPts)
        for line in lines.dropFirst() {
            let lower = line.lowercased()
            guard lower.hasPrefix("a=fmtp:") else { continue }
            let rest = String(line.dropFirst("a=fmtp:".count))
            let fields = rest.split(separator: " ", maxSplits: 1, omittingEmptySubsequences: true).map(String.init)
            guard fields.count == 2 else { continue }
            let pt = fields[0]
            guard rtxPtsByApt[pt] != nil else { continue }
            if let apt = extractAptParameter(fields[1]), primarySet.contains(apt), !keptPts.contains(pt) {
                keptPts.append(pt)
            }
        }

        let keptSet = Set(keptPts)
        var out: [String] = [(mParts.prefix(3) + keptPts).joined(separator: " ")]
        for line in lines.dropFirst() {
            if let pt = payloadTypeAttributePrefix(line), pt != "*", !keptSet.contains(pt) {
                continue
            }
            out.append(line)
        }
        return out
    }

    private static func extractAptParameter(_ params: String) -> String? {
        for part in params.split(separator: ";") {
            let trimmed = part.trimmingCharacters(in: .whitespaces)
            if trimmed.lowercased().hasPrefix("apt=") {
                return String(trimmed.dropFirst(4)).trimmingCharacters(in: .whitespaces)
            }
        }
        return nil
    }

    private static func payloadTypeAttributePrefix(_ line: String) -> String? {
        let lower = line.lowercased()
        for prefix in ["a=rtpmap:", "a=fmtp:", "a=rtcp-fb:"] {
            if lower.hasPrefix(prefix) {
                let rest = line.dropFirst(prefix.count)
                if let pt = rest.split(separator: " ", maxSplits: 1, omittingEmptySubsequences: true).first {
                    return String(pt)
                }
            }
        }
        return nil
    }

    public static func selectIceUrls(urls: [String], forceTurn: Bool) -> [String] {
        var selected = urls.filter { raw in
            let v = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            return forceTurn
                ? (v.hasPrefix("turn:") || v.hasPrefix("turns:"))
                : (v.hasPrefix("stun:") || v.hasPrefix("stuns:"))
        }
        if !forceTurn {
            let hasUdpStun = selected.contains { $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased().hasPrefix("stun:") }
            if !hasUdpStun,
               let stunsUrl = selected.first(where: { $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased().hasPrefix("stuns:") }) {
                let hostPort = String(stunsUrl.trimmingCharacters(in: .whitespacesAndNewlines).dropFirst("stuns:".count).split(separator: "?", maxSplits: 1).first ?? "")
                if let host = extractIceHost(hostPort), !host.isEmpty {
                    selected.append("stun:\(host):3478")
                }
            }
            if selected.isEmpty, let derived = stunUrlFromTurn(urls: urls) {
                return [derived]
            }
        }
        return selected
    }

    private static func stunUrlFromTurn(urls: [String]) -> String? {
        for raw in urls {
            let value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            let lower = value.lowercased()
            let rest: String
            if lower.hasPrefix("turns:") {
                rest = String(value.dropFirst("turns:".count))
            } else if lower.hasPrefix("turn:") {
                rest = String(value.dropFirst("turn:".count))
            } else {
                continue
            }
            let hostPort = String(rest.split(separator: "?", maxSplits: 1).first ?? "")
            guard let host = extractIceHost(hostPort), !host.isEmpty else { continue }
            let stunHost: String
            if isIpLiteral(host) {
                stunHost = host
            } else {
                let lowerHost = host.lowercased()
                if lowerHost.hasPrefix("stun.") {
                    stunHost = lowerHost
                } else {
                    let stripped = lowerHost.hasPrefix("turn.") ? String(lowerHost.dropFirst("turn.".count)) : lowerHost
                    stunHost = "stun.\(stripped)"
                }
            }
            return "stun:\(stunHost):3478"
        }
        return nil
    }

    private static func extractIceHost(_ hostPort: String) -> String? {
        let trimmed = hostPort.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        if trimmed.hasPrefix("["), let end = trimmed.firstIndex(of: "]") {
            return String(trimmed[trimmed.startIndex...end])
        }
        guard let colon = trimmed.firstIndex(of: ":") else {
            return trimmed
        }
        let after = trimmed.index(after: colon)
        if trimmed[after...].contains(":") {
            return nil
        }
        let host = String(trimmed[..<colon]).trimmingCharacters(in: .whitespacesAndNewlines)
        return host.isEmpty ? nil : host
    }

    private static func isIpLiteral(_ host: String) -> Bool {
        if (host.hasPrefix("[") && host.hasSuffix("]")) || host.contains(":") {
            return true
        }
        let parts = host.split(separator: ".")
        guard parts.count == 4 else { return false }
        return parts.allSatisfy { p in
            if let v = Int(p), v >= 0 && v <= 255 { return true }
            return false
        }
    }

    public static func isIceCandidateAllowed(_ candidate: String, forceTurn: Bool) -> Bool {
        if isFakeIpIceCandidate(candidate) || isLoopbackOrUnspecifiedIceCandidate(candidate) || IceIpv6Policy.isDisallowedIpv6Candidate(candidate) {
            return false
        }
        let isRelay = candidate.lowercased().contains(" typ relay")
        return forceTurn ? isRelay : !isRelay
    }

    /// Filters an incoming remote trickle ICE candidate. When `forceTurn` is true,
    /// local gathering is `.relay` only, so remote host/srflx/relay candidates
    /// are accepted to allow single-leg TURN (local relay <-> remote srflx) with
    /// relay <-> relay as fallback.
    public static func isRemoteIceCandidateAllowed(_ candidate: String, forceTurn: Bool) -> Bool {
        if isFakeIpIceCandidate(candidate) || isLoopbackOrUnspecifiedIceCandidate(candidate) || IceIpv6Policy.isDisallowedIpv6Candidate(candidate) {
            return false
        }
        let isRelay = candidate.lowercased().contains(" typ relay")
        return forceTurn ? true : !isRelay
    }

    public static func isFakeIpIceCandidate(_ candidate: String) -> Bool {
        let tokens = candidate.trimmingCharacters(in: .whitespacesAndNewlines).split(whereSeparator: { $0.isWhitespace })
        guard tokens.count > 4 else { return false }
        let parts = tokens[4].split(separator: ".").compactMap { Int($0) }
        guard parts.count == 4, parts.allSatisfy({ (0...255).contains($0) }) else { return false }
        return parts[0] == 198 && (parts[1] == 18 || parts[1] == 19)
    }

    public static func isLoopbackOrUnspecifiedIceCandidate(_ candidate: String) -> Bool {
        let tokens = candidate.trimmingCharacters(in: .whitespacesAndNewlines).split(whereSeparator: { $0.isWhitespace })
        guard tokens.count > 4 else { return false }
        var host = String(tokens[4])
            .trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
            .lowercased()
        if let zoneIdx = host.firstIndex(of: "%") {
            host = String(host[..<zoneIdx])
        }
        if ["::1", "::", "0:0:0:0:0:0:0:1", "0:0:0:0:0:0:0:0"].contains(host) {
            return true
        }
        let parts = host.split(separator: ".").compactMap { Int($0) }
        guard parts.count == 4, parts.allSatisfy({ (0...255).contains($0) }) else { return false }
        return parts[0] == 127 || parts.allSatisfy { $0 == 0 }
    }
}

public struct AutoVideoStatusDecision: Equatable, Sendable {
    public let activateCodec: VideoCodec
    public let preserveAutoPreference: Bool
    public let emitFallbackWarning: Bool
    public let sendCodecOverride: VideoCodec?

    public init(
        activateCodec: VideoCodec,
        preserveAutoPreference: Bool,
        emitFallbackWarning: Bool,
        sendCodecOverride: VideoCodec?
    ) {
        self.activateCodec = activateCodec
        self.preserveAutoPreference = preserveAutoPreference
        self.emitFallbackWarning = emitFallbackWarning
        self.sendCodecOverride = sendCodecOverride
    }
}

public enum TouchGestureMath {
    public static let minZoom: Double = 1.0
    public static let maxZoom: Double = 4.0
    public static let zoomSnapThreshold: Double = 1.03
    public static let twoFingerScrollStepPt: Double = 9.0
    public static let twoFingerScrollSlopPt: Double = 12.0
    public static let twoFingerPinchSlopPt: Double = 18.0

    public enum TwoFingerIntent: Equatable, Sendable {
        case undecided
        case scroll
        case zoom
    }

    public static func classifyTwoFingerIntent(
        centroidDistPt: Double,
        spanDeltaPt: Double,
        scrollSlopPt: Double = twoFingerScrollSlopPt,
        pinchSlopPt: Double = twoFingerPinchSlopPt
    ) -> TwoFingerIntent {
        let absSpan = abs(spanDeltaPt)
        if absSpan >= pinchSlopPt && absSpan > centroidDistPt * 0.65 {
            return .zoom
        }
        if centroidDistPt >= scrollSlopPt && absSpan <= centroidDistPt * 0.65 {
            return .scroll
        }
        return .undecided
    }

    public static func splitDeckNormalizedDelta(
        dxPt: Double,
        dyPt: Double,
        padWidthPt: Double,
        padHeightPt: Double,
        sensitivity: Double
    ) -> (Double, Double) {
        let scale = max(min(padWidthPt, padHeightPt), 120.0)
        let factor = sensitivity * 1.4 / scale
        return (dxPt * factor, dyPt * factor)
    }

    public struct WheelStepResult: Equatable, Sendable {
        public let deltaY: Int
        public let deltaX: Int
        public let remainderX: Double
        public let remainderY: Double
    }

    public struct ViewportTransform: Equatable, Sendable {
        public let zoomScale: Double
        public let panX: Double
        public let panY: Double
    }

    public struct MetalRendererLayout: Equatable, Sendable {
        public let originX: Double
        public let originY: Double
        public let width: Double
        public let height: Double
        public let contentScaleFactor: Double
    }

    /// Computes the frame and capped `contentScaleFactor` for an `RTCMTLVideoView`
    /// clipped inside its stage container so Metal rasterizes zoomed content directly
    /// from the native video texture without CoreAnimation upscaling blur or exceeding
    /// Metal's maximum drawable dimensions.
    public struct MetalViewportCrop: Equatable, Sendable {
        public let ndcLeft: Double
        public let ndcRight: Double
        public let ndcTop: Double
        public let ndcBottom: Double
        public let u0: Double
        public let u1: Double
        public let v0: Double
        public let v1: Double

        public init(
            ndcLeft: Double,
            ndcRight: Double,
            ndcTop: Double,
            ndcBottom: Double,
            u0: Double,
            u1: Double,
            v0: Double,
            v1: Double
        ) {
            self.ndcLeft = ndcLeft
            self.ndcRight = ndcRight
            self.ndcTop = ndcTop
            self.ndcBottom = ndcBottom
            self.u0 = u0
            self.u1 = u1
            self.v0 = v0
            self.v1 = v1
        }
    }

    /// Computes exact Metal NDC quad bounds and top-left-origin UV sub-rectangle for an
    /// aspect-fitted video scaled around stage center by `zoomScale` and translated by
    /// `(panX, panY)`. Matches `RemoteViewport.mapZoomedLocalToRemote` and
    /// `VirtualMouseMath.cursorScreenPosition` pixel-for-pixel while keeping `MTKView`
    /// permanently sized to `container.bounds` at native Retina scale.
    public static func computeMetalViewportCrop(
        viewWidth: Double,
        viewHeight: Double,
        frameWidth: Int,
        frameHeight: Int,
        zoomScale: Double,
        panX: Double,
        panY: Double
    ) -> MetalViewportCrop? {
        guard viewWidth > 0, viewHeight > 0, frameWidth > 0, frameHeight > 0 else {
            return nil
        }
        let fit = RemoteViewport.fitRect(
            viewWidth: viewWidth,
            viewHeight: viewHeight,
            remoteWidth: frameWidth,
            remoteHeight: frameHeight
        )
        guard fit.width > 0, fit.height > 0 else { return nil }

        let zoomed = zoomScale.isFinite && zoomScale > zoomSnapThreshold
        let scale = zoomed ? min(max(zoomScale, minZoom), maxZoom) : minZoom
        let px = zoomed && panX.isFinite ? panX : 0.0
        let py = zoomed && panY.isFinite ? panY : 0.0

        let cx = viewWidth / 2.0
        let cy = viewHeight / 2.0
        let vidLeft = cx + px + (fit.left - cx) * scale
        let vidTop = cy + py + (fit.top - cy) * scale
        let vidWidth = fit.width * scale
        let vidHeight = fit.height * scale
        let vidRight = vidLeft + vidWidth
        let vidBottom = vidTop + vidHeight

        let visLeft = min(max(vidLeft, 0.0), viewWidth)
        let visRight = min(max(vidRight, 0.0), viewWidth)
        let visTop = min(max(vidTop, 0.0), viewHeight)
        let visBottom = min(max(vidBottom, 0.0), viewHeight)
        guard visRight > visLeft, visBottom > visTop else { return nil }

        let ndcLeft = (visLeft / viewWidth) * 2.0 - 1.0
        let ndcRight = (visRight / viewWidth) * 2.0 - 1.0
        let ndcTop = 1.0 - (visTop / viewHeight) * 2.0
        let ndcBottom = 1.0 - (visBottom / viewHeight) * 2.0

        let u0 = min(max((visLeft - vidLeft) / vidWidth, 0.0), 1.0)
        let u1 = min(max((visRight - vidLeft) / vidWidth, 0.0), 1.0)
        let v0 = min(max((visTop - vidTop) / vidHeight, 0.0), 1.0)
        let v1 = min(max((visBottom - vidTop) / vidHeight, 0.0), 1.0)

        return MetalViewportCrop(
            ndcLeft: ndcLeft,
            ndcRight: ndcRight,
            ndcTop: ndcTop,
            ndcBottom: ndcBottom,
            u0: u0,
            u1: u1,
            v0: v0,
            v1: v1
        )
    }

    /// Computes adjusted `(panX, panY)` when a zoomed virtual cursor approaches the
    /// visible viewport edge; returns `nil` if no pan adjustment is needed.
    public static func autoPanForZoomedCursor(
        normalizedX: Double,
        normalizedY: Double,
        viewWidth: Double,
        viewHeight: Double,
        remoteWidth: Int,
        remoteHeight: Int,
        zoomScale: Double,
        panX: Double,
        panY: Double,
        edgeMarginPt: Double = 36.0
    ) -> (Double, Double)? {
        guard zoomScale.isFinite && zoomScale > zoomSnapThreshold,
              viewWidth > 0, viewHeight > 0 else {
            return nil
        }
        guard let screenPt = VirtualMouseMath.cursorScreenPosition(
            normalizedX: normalizedX,
            normalizedY: normalizedY,
            viewWidth: viewWidth,
            viewHeight: viewHeight,
            remoteWidth: remoteWidth,
            remoteHeight: remoteHeight,
            zoomScale: zoomScale,
            panX: panX,
            panY: panY
        ) else {
            return nil
        }
        let margin = max(0.0, min(edgeMarginPt, min(viewWidth, viewHeight) * 0.25))
        var adjustX = 0.0
        var adjustY = 0.0
        if screenPt.x < margin {
            adjustX = margin - screenPt.x
        } else if screenPt.x > viewWidth - margin {
            adjustX = (viewWidth - margin) - screenPt.x
        }
        if screenPt.y < margin {
            adjustY = margin - screenPt.y
        } else if screenPt.y > viewHeight - margin {
            adjustY = (viewHeight - margin) - screenPt.y
        }
        guard adjustX != 0.0 || adjustY != 0.0 else { return nil }
        let (clampedX, clampedY) = clampViewportPan(
            zoom: zoomScale,
            panX: panX + adjustX,
            panY: panY + adjustY,
            viewWidth: viewWidth,
            viewHeight: viewHeight
        )
        if abs(clampedX - panX) < 1e-6 && abs(clampedY - panY) < 1e-6 {
            return nil
        }
        return (clampedX, clampedY)
    }

    /// Computes how many points of the bottom of a video container are covered by
    /// a docked software keyboard. Returns `0` for iPad floating/split keyboards
    /// (width < 85% of window) or when the keyboard is off-screen. On iPhone
    /// (`isPhone == true`), landscape safe-area-inset / third-party keyboards are
    /// always docked and must not be discarded by the iPad floating-width check.
    public static func keyboardOverlapInView(
        containerMaxYInWindow: Double,
        containerHeight: Double,
        keyboardMinYInWindow: Double,
        keyboardWidth: Double,
        windowWidth: Double,
        isPhone: Bool = false
    ) -> Double {
        guard containerHeight > 1.0, windowWidth > 1.0, keyboardWidth > 0.0 else {
            return 0.0
        }
        if !isPhone && keyboardWidth < windowWidth * 0.85 {
            return 0.0
        }
        let overlap = containerMaxYInWindow - keyboardMinYInWindow
        if overlap <= 1.0 {
            return 0.0
        }
        return min(containerHeight, overlap)
    }

    /// Returns the normalized vertical anchor (`0...1`) that keyboard viewport
    /// lifting must keep visible. When the remote host is on its lock screen and
    /// the user opens the keyboard via "Reveal password box" or the dock button
    /// (or tapped upper wallpaper to dismiss the lock curtain), `cursorNormY`
    /// still sits at the default `0.5` or upper screen; clamp up to the host OS
    /// lock-screen password field region so the password box is lifted above the
    /// docked keyboard.
    public static func effectiveKeyboardFocusNormY(
        cursorNormY: Double,
        remoteScreenLocked: Bool,
        targetPlatform: String
    ) -> Double {
        let clamped = min(max(cursorNormY.isFinite ? cursorNormY : 0.5, 0.0), 1.0)
        guard remoteScreenLocked else { return clamped }
        let platform = targetPlatform.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let lockFloor: Double = (platform == "darwin" || platform == "macos") ? 0.86 : 0.68
        return max(clamped, lockFloor)
    }

    /// Computes upward vertical translation (in view points/pixels, `>= 0`) so the
    /// remote cursor / tapped input box stays comfortably visible above a docked
    /// software keyboard without shrinking the desktop into an unreadable strip.
    public static func computeKeyboardViewportLift(
        viewWidth: Double,
        viewHeight: Double,
        remoteWidth: Int,
        remoteHeight: Int,
        zoomScale: Double,
        panY: Double,
        cursorNormY: Double,
        keyboardOverlapHeight: Double
    ) -> Double {
        guard keyboardOverlapHeight.isFinite, keyboardOverlapHeight > 1.0,
              viewWidth > 1.0, viewHeight > 1.0 else {
            return 0.0
        }
        let clampedOverlap = min(keyboardOverlapHeight, viewHeight)
        let visibleHeight = viewHeight - clampedOverlap
        guard visibleHeight > 1.0 else { return 0.0 }

        let fit = RemoteViewport.fitRect(
            viewWidth: viewWidth,
            viewHeight: viewHeight,
            remoteWidth: remoteWidth,
            remoteHeight: remoteHeight
        )
        guard fit.width > 0, fit.height > 0 else { return 0.0 }

        let zoomed = zoomScale.isFinite && zoomScale > zoomSnapThreshold
        let scale = zoomed ? min(max(zoomScale, minZoom), maxZoom) : minZoom
        let effPanY = zoomed && panY.isFinite ? panY : 0.0
        let cy = viewHeight / 2.0
        let vidTop = cy + effPanY + (fit.top - cy) * scale
        let vidHeight = fit.height * scale
        let vidBottom = vidTop + vidHeight
        guard vidBottom > visibleHeight else { return 0.0 }

        let ny = min(max(cursorNormY.isFinite ? cursorNormY : 0.5, 0.0), 1.0)
        let cursorY = vidTop + ny * vidHeight
        let bottomMargin = min(28.0, visibleHeight * 0.25)
        if cursorY <= visibleHeight - bottomMargin {
            return 0.0
        }

        let targetY = min(visibleHeight - bottomMargin, max(min(20.0, visibleHeight * 0.4), visibleHeight * 0.62))
        let maxLift = min(clampedOverlap, vidBottom - visibleHeight)
        return min(max(cursorY - targetY, 0.0), max(0.0, maxLift))
    }

    public static func zoomedMetalRendererLayout(
        viewWidth: Double,
        viewHeight: Double,
        zoomScale: Double,
        panX: Double,
        panY: Double,
        screenScale: Double,
        maxDrawableDimensionPx: Double = 4096.0
    ) -> MetalRendererLayout {
        let safeW = max(viewWidth, 1.0)
        let safeH = max(viewHeight, 1.0)
        let safeScreenScale = max(screenScale, 1.0)
        let zoomed = zoomScale.isFinite && zoomScale > zoomSnapThreshold
        let z = zoomed ? min(max(zoomScale, minZoom), maxZoom) : minZoom
        let px = zoomed && panX.isFinite ? panX : 0.0
        let py = zoomed && panY.isFinite ? panY : 0.0
        let width = safeW * z
        let height = safeH * z
        let originX = (safeW / 2.0) + px - (width / 2.0)
        let originY = (safeH / 2.0) + py - (height / 2.0)
        let maxAxis = max(width, height)
        let cappedScale = min(safeScreenScale, maxDrawableDimensionPx / max(maxAxis, 1.0))
        let effectiveScale = max(1.0, cappedScale)
        return MetalRendererLayout(
            originX: originX,
            originY: originY,
            width: width,
            height: height,
            contentScaleFactor: effectiveScale
        )
    }

    public static func naturalWheelSteps(
        accumX: Double,
        accumY: Double,
        stepPx: Double,
        deltaPerStep: Int = 60
    ) -> WheelStepResult {
        guard stepPx > 0, deltaPerStep > 0 else {
            return WheelStepResult(deltaY: 0, deltaX: 0, remainderX: accumX, remainderY: accumY)
        }
        let absX = abs(accumX)
        let absY = abs(accumY)
        let suppressX = absY >= stepPx && absY > absX * 2.0
        let suppressY = absX >= stepPx && absX > absY * 2.0

        var remY = suppressY ? 0.0 : accumY
        var remX = suppressX ? 0.0 : accumX

        let stepsY = abs(remY) >= stepPx ? Int(trunc(remY / stepPx)) : 0
        if stepsY != 0 {
            remY -= Double(stepsY) * stepPx
        }
        let stepsX = abs(remX) >= stepPx ? Int(trunc(remX / stepPx)) : 0
        if stepsX != 0 {
            remX -= Double(stepsX) * stepPx
        }
        return WheelStepResult(
            deltaY: stepsY * deltaPerStep,
            deltaX: -stepsX * deltaPerStep,
            remainderX: remX,
            remainderY: remY
        )
    }

    public static func clampViewportPan(
        zoom: Double,
        panX: Double,
        panY: Double,
        viewWidth: Double,
        viewHeight: Double
    ) -> (Double, Double) {
        guard zoom > zoomSnapThreshold, viewWidth > 0, viewHeight > 0 else {
            return (0, 0)
        }
        let maxPanX = ((zoom - 1.0) * viewWidth) / 2.0
        let maxPanY = ((zoom - 1.0) * viewHeight) / 2.0
        return (min(max(panX, -maxPanX), maxPanX), min(max(panY, -maxPanY), maxPanY))
    }

    public static func computeZoomPan(
        oldZoom: Double,
        oldPanX: Double,
        oldPanY: Double,
        scaleFactor: Double,
        centroidDeltaX: Double,
        centroidDeltaY: Double,
        focalX: Double,
        focalY: Double,
        viewWidth: Double,
        viewHeight: Double
    ) -> ViewportTransform {
        let clampedOldZoom = max(minZoom, oldZoom)
        let safeFactor = scaleFactor.isFinite && scaleFactor > 0 ? scaleFactor : 1.0
        let nextZoom = min(max(clampedOldZoom * safeFactor, minZoom), maxZoom)
        if nextZoom <= zoomSnapThreshold {
            return ViewportTransform(zoomScale: minZoom, panX: 0, panY: 0)
        }
        let cx = viewWidth / 2.0
        let cy = viewHeight / 2.0
        let ratio = nextZoom / clampedOldZoom
        let rawPanX = centroidDeltaX + (focalX - cx) * (1.0 - ratio) + oldPanX * ratio
        let rawPanY = centroidDeltaY + (focalY - cy) * (1.0 - ratio) + oldPanY * ratio
        let (clampedX, clampedY) = clampViewportPan(
            zoom: nextZoom,
            panX: rawPanX,
            panY: rawPanY,
            viewWidth: viewWidth,
            viewHeight: viewHeight
        )
        return ViewportTransform(zoomScale: nextZoom, panX: clampedX, panY: clampedY)
    }
}

private extension VideoCodec {
    var takeIfNonAuto: VideoCodec? {
        self == .auto ? nil : self
    }
}

public enum RemoteViewport {
    public struct NormalizedPoint: Equatable, Sendable {
        public let x: Double
        public let y: Double

        public init(x: Double, y: Double) {
            self.x = x
            self.y = y
        }
    }

    public struct ViewportRect: Equatable, Sendable {
        public let left: Double
        public let top: Double
        public let width: Double
        public let height: Double

        public init(left: Double, top: Double, width: Double, height: Double) {
            self.left = left
            self.top = top
            self.width = width
            self.height = height
        }
    }

    public static func fitRect(
        viewWidth: Double,
        viewHeight: Double,
        remoteWidth: Int,
        remoteHeight: Int
    ) -> ViewportRect {
        guard viewWidth > 0, viewHeight > 0 else {
            return ViewportRect(left: 0, top: 0, width: 0, height: 0)
        }
        let rw = Double(max(1, remoteWidth))
        let rh = Double(max(1, remoteHeight))
        let scale = min(viewWidth / rw, viewHeight / rh)
        let width = rw * scale
        let height = rh * scale
        return ViewportRect(
            left: (viewWidth - width) / 2.0,
            top: (viewHeight - height) / 2.0,
            width: width,
            height: height
        )
    }

    public static func mapLocalToRemote(
        localX: Double,
        localY: Double,
        viewWidth: Double,
        viewHeight: Double,
        remoteWidth: Int,
        remoteHeight: Int,
        edgeTolerance: Double = 4.0
    ) -> NormalizedPoint? {
        let rect = fitRect(
            viewWidth: viewWidth,
            viewHeight: viewHeight,
            remoteWidth: remoteWidth,
            remoteHeight: remoteHeight
        )
        guard rect.width > 0, rect.height > 0 else { return nil }
        if localX < rect.left - edgeTolerance || localY < rect.top - edgeTolerance { return nil }
        if localX > rect.left + rect.width + edgeTolerance || localY > rect.top + rect.height + edgeTolerance { return nil }
        let nx = min(max((localX - rect.left) / rect.width, 0.0), 1.0)
        let ny = min(max((localY - rect.top) / rect.height, 0.0), 1.0)
        return NormalizedPoint(x: nx, y: ny)
    }

    public static func mapZoomedLocalToRemote(
        localX: Double,
        localY: Double,
        viewWidth: Double,
        viewHeight: Double,
        remoteWidth: Int,
        remoteHeight: Int,
        zoomScale: Double,
        panX: Double,
        panY: Double,
        edgeTolerance: Double = 4.0
    ) -> NormalizedPoint? {
        let scale = max(1.0, zoomScale)
        let cx = viewWidth / 2.0
        let cy = viewHeight / 2.0
        let unzoomedX = (localX - cx - panX) / scale + cx
        let unzoomedY = (localY - cy - panY) / scale + cy
        return mapLocalToRemote(
            localX: unzoomedX,
            localY: unzoomedY,
            viewWidth: viewWidth,
            viewHeight: viewHeight,
            remoteWidth: remoteWidth,
            remoteHeight: remoteHeight,
            edgeTolerance: edgeTolerance
        )
    }
}

public enum FloatingDockMath {
    public struct DockAnchor: Equatable, Sendable {
        public let onRightEdge: Bool
        public let yFraction: Double

        public init(onRightEdge: Bool, yFraction: Double) {
            self.onRightEdge = onRightEdge
            self.yFraction = yFraction
        }
    }

    public struct DockOffset: Equatable, Sendable {
        public let x: Double
        public let y: Double

        public init(x: Double, y: Double) {
            self.x = x
            self.y = y
        }
    }

    private struct Bounds {
        let minX: Double
        let maxX: Double
        let minY: Double
        let maxY: Double
    }

    private static func bounds(
        containerWidth: Double,
        containerHeight: Double,
        dockWidth: Double,
        dockHeight: Double,
        insetLeft: Double,
        insetTop: Double,
        insetRight: Double,
        insetBottom: Double,
        margin: Double
    ) -> Bounds {
        let minX = insetLeft + margin
        let maxX = max(minX, containerWidth - insetRight - margin - dockWidth)
        let minY = insetTop + margin
        let maxY = max(minY, containerHeight - insetBottom - margin - dockHeight)
        return Bounds(minX: minX, maxX: maxX, minY: minY, maxY: maxY)
    }

    public static func clampOffset(
        x: Double,
        y: Double,
        containerWidth: Double,
        containerHeight: Double,
        dockWidth: Double,
        dockHeight: Double,
        insetLeft: Double,
        insetTop: Double,
        insetRight: Double,
        insetBottom: Double,
        margin: Double
    ) -> DockOffset {
        let b = bounds(
            containerWidth: containerWidth,
            containerHeight: containerHeight,
            dockWidth: dockWidth,
            dockHeight: dockHeight,
            insetLeft: insetLeft,
            insetTop: insetTop,
            insetRight: insetRight,
            insetBottom: insetBottom,
            margin: margin
        )
        return DockOffset(
            x: min(max(x, b.minX), b.maxX),
            y: min(max(y, b.minY), b.maxY)
        )
    }

    public static func snapToEdge(
        x: Double,
        y: Double,
        containerWidth: Double,
        containerHeight: Double,
        dockWidth: Double,
        dockHeight: Double,
        insetLeft: Double,
        insetTop: Double,
        insetRight: Double,
        insetBottom: Double,
        margin: Double
    ) -> DockAnchor {
        let b = bounds(
            containerWidth: containerWidth,
            containerHeight: containerHeight,
            dockWidth: dockWidth,
            dockHeight: dockHeight,
            insetLeft: insetLeft,
            insetTop: insetTop,
            insetRight: insetRight,
            insetBottom: insetBottom,
            margin: margin
        )
        let clampedY = min(max(y, b.minY), b.maxY)
        let spanY = max(b.maxY - b.minY, 1.0)
        let yFraction = b.maxY <= b.minY ? 0.5 : min(max((clampedY - b.minY) / spanY, 0.0), 1.0)
        let centerDockX = x + dockWidth / 2.0
        let midAvailableX = (b.minX + b.maxX + dockWidth) / 2.0
        return DockAnchor(
            onRightEdge: centerDockX >= midAvailableX,
            yFraction: yFraction
        )
    }

    public static func anchorToOffset(
        anchor: DockAnchor,
        containerWidth: Double,
        containerHeight: Double,
        dockWidth: Double,
        dockHeight: Double,
        insetLeft: Double,
        insetTop: Double,
        insetRight: Double,
        insetBottom: Double,
        margin: Double
    ) -> DockOffset {
        let b = bounds(
            containerWidth: containerWidth,
            containerHeight: containerHeight,
            dockWidth: dockWidth,
            dockHeight: dockHeight,
            insetLeft: insetLeft,
            insetTop: insetTop,
            insetRight: insetRight,
            insetBottom: insetBottom,
            margin: margin
        )
        let clampedFraction = min(max(anchor.yFraction, 0.0), 1.0)
        return DockOffset(
            x: anchor.onRightEdge ? b.maxX : b.minX,
            y: b.minY + clampedFraction * (b.maxY - b.minY)
        )
    }

    public static func shouldShowEdgeMouseHoldBar(
        isLandscape: Bool,
        canControlMouse: Bool,
        keyboardOpen: Bool,
        showEdgeMouseButtons: Bool,
        portraitSplitDeckVisible: Bool,
        stageWidth: Double,
        stageHeight: Double,
        isVirtualMouse: Bool = false
    ) -> Bool {
        guard canControlMouse, showEdgeMouseButtons, !keyboardOpen, !portraitSplitDeckVisible, !isVirtualMouse else {
            return false
        }
        return isLandscape || (stageWidth > 0 && stageHeight > 0 && stageWidth > stageHeight)
    }

    public static func edgeMouseHoldOnLeftEdge(dockOnRight: Bool) -> Bool {
        dockOnRight
    }
}
