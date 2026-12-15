import Darwin
import Foundation

public enum UpdateSourceMode: String, Codable, CaseIterable, Sendable {
    case auto
    case mirror
    case github

    public static func fromWire(_ raw: String?) -> UpdateSourceMode {
        switch raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "mirror":
            return .mirror
        case "github":
            return .github
        default:
            return .auto
        }
    }
}

public struct UpdateSourceProbeResult: Equatable, Sendable {
    public let configured: Bool
    public let reachable: Bool
    public let rttMs: Int?
    public let error: String?

    public init(configured: Bool, reachable: Bool, rttMs: Int? = nil, error: String? = nil) {
        self.configured = configured
        self.reachable = reachable
        self.rttMs = rttMs
        self.error = error
    }
}

public struct UpdateSourceProbeSummary: Equatable, Sendable {
    public let mirror: UpdateSourceProbeResult
    public let github: UpdateSourceProbeResult

    public init(mirror: UpdateSourceProbeResult, github: UpdateSourceProbeResult) {
        self.mirror = mirror
        self.github = github
    }
}

public enum UpdateMirrorPolicy {
    public static let githubProbeHost = "github.com"
    public static let githubProbePort: UInt16 = 443
    public static let defaultProbeTimeoutMs = 3000

    public static func normalizeMirrorBase(_ raw: String?) -> String {
        var s = (raw ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        while s.hasSuffix("/") {
            s.removeLast()
        }
        return s
    }

    /// Rewrites draft `untagged-<hash>` GitHub release URLs into canonical
    /// `/releases/download/<tag>/<asset>` or `/releases/tag/<tag>` URLs so
    /// both the Shenzhen mirror and GitHub resolve them reliably.
    public static func canonicalizeReleaseURL(_ rawURL: URL, tagName: String) -> URL {
        let cleanTag = tagName.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleanTag.isEmpty,
              !cleanTag.hasPrefix("untagged-"),
              !cleanTag.contains("/"),
              !cleanTag.contains(".."),
              rawURL.scheme?.lowercased() == "https",
              rawURL.host?.lowercased() == "github.com" else {
            return rawURL
        }
        let segments = rawURL.path.split(separator: "/", omittingEmptySubsequences: true).map(String.init)
        guard segments.count >= 5,
              segments[0].lowercased() == "syngnat",
              (segments[1].lowercased() == "deskpeer" || segments[1].lowercased() == "deskpeer-updates"),
              segments[2] == "releases" else {
            return rawURL
        }
        if segments[3] == "download", segments[4].hasPrefix("untagged-") {
            let tail = segments.dropFirst(5).joined(separator: "/")
            return URL(string: "https://github.com/\(segments[0])/\(segments[1])/releases/download/\(cleanTag)/\(tail)") ?? rawURL
        }
        if segments[3] == "tag", segments[4].hasPrefix("untagged-") {
            return URL(string: "https://github.com/\(segments[0])/\(segments[1])/releases/tag/\(cleanTag)") ?? rawURL
        }
        return rawURL
    }

    /// Reports whether `url` targets the configured domestic mirror host.
    public static func isMirrorURL(_ url: URL, mirrorBase: String) -> Bool {
        let base = normalizeMirrorBase(mirrorBase)
        guard !base.isEmpty,
              let baseURL = URL(string: base),
              let targetHost = url.host?.lowercased(),
              let baseHost = baseURL.host?.lowercased(),
              let targetScheme = url.scheme?.lowercased(),
              let baseScheme = baseURL.scheme?.lowercased(),
              targetScheme == baseScheme,
              targetHost == baseHost else {
            return false
        }
        let targetPort = url.port ?? (targetScheme == "http" ? 80 : 443)
        let basePort = baseURL.port ?? (baseScheme == "http" ? 80 : 443)
        return targetPort == basePort
    }

    /// Rewrites a DeskPeer GitHub Releases URL onto the configured mirror host
    /// while preserving the exact path layout. Non-DeskPeer URLs return nil.
    public static func mirrorURL(for rawURL: URL, mirrorBase: String) -> URL? {
        let base = normalizeMirrorBase(mirrorBase)
        guard !base.isEmpty,
              rawURL.scheme?.lowercased() == "https",
              rawURL.host?.lowercased() == "github.com" else {
            return nil
        }
        let path = rawURL.path
        let segments = path.split(separator: "/", omittingEmptySubsequences: true)
        guard segments.count >= 4,
              segments[0].lowercased() == "syngnat",
              (segments[1].lowercased() == "deskpeer" || segments[1].lowercased() == "deskpeer-updates"),
              segments[2] == "releases" else {
            return nil
        }
        return URL(string: base + path)
    }

    public static func mobileManifestURL(repo: String, mirrorBase: String) -> URL? {
        let base = normalizeMirrorBase(mirrorBase)
        let cleanRepo = repo.trimmingCharacters(in: CharacterSet(charactersIn: "/ "))
        guard !base.isEmpty, !cleanRepo.isEmpty else { return nil }
        return URL(string: "\(base)/\(cleanRepo)/releases/latest/download/mobile-release.json")
    }

    /// Returns download URLs to attempt in priority order for `rawURL` under `mode`.
    /// - `.auto`: Shenzhen mirror first (when configured), then GitHub fallback.
    /// - `.mirror`: Shenzhen mirror only (empty when mirrorBase is unconfigured).
    /// - `.github`: GitHub only.
    public static func assetDownloadCandidates(
        for rawURL: URL,
        mirrorBase: String,
        mode: UpdateSourceMode
    ) -> [URL] {
        switch mode {
        case .github:
            return [rawURL]
        case .mirror:
            if let mirrored = mirrorURL(for: rawURL, mirrorBase: mirrorBase) {
                return [mirrored]
            }
            return []
        case .auto:
            if let mirrored = mirrorURL(for: rawURL, mirrorBase: mirrorBase), mirrored != rawURL {
                return [mirrored, rawURL]
            }
            return [rawURL]
        }
    }

    public static func parseDialHostPort(_ mirrorBase: String) -> (host: String, port: UInt16)? {
        let base = normalizeMirrorBase(mirrorBase)
        guard !base.isEmpty,
              let comps = URLComponents(string: base),
              let host = comps.host?.trimmingCharacters(in: .whitespacesAndNewlines),
              !host.isEmpty else {
            return nil
        }
        let port: UInt16
        if let explicit = comps.port, explicit > 0 && explicit <= 65535 {
            port = UInt16(explicit)
        } else if comps.scheme?.lowercased() == "http" {
            port = 80
        } else {
            port = 443
        }
        return (host, port)
    }

    public static func probeSources(
        mirrorBase: String,
        timeoutMs: Int = defaultProbeTimeoutMs,
        tcpDial: (@Sendable (String, UInt16, Int) throws -> Int)? = nil
    ) async -> UpdateSourceProbeSummary {
        let dialer: @Sendable (String, UInt16, Int) throws -> Int = tcpDial ?? { host, port, ms in
            try Self.defaultTCPConnectRTTMs(host: host, port: port, timeoutMs: ms)
        }
        let mirrorEndpoint = parseDialHostPort(mirrorBase)
        async let mirrorRes: UpdateSourceProbeResult = Task.detached(priority: .utility) {
            guard let endpoint = mirrorEndpoint else {
                return UpdateSourceProbeResult(configured: false, reachable: false)
            }
            return probeSingle(host: endpoint.host, port: endpoint.port, timeoutMs: timeoutMs, dialer: dialer)
        }.value
        async let githubRes: UpdateSourceProbeResult = Task.detached(priority: .utility) {
            probeSingle(host: githubProbeHost, port: githubProbePort, timeoutMs: timeoutMs, dialer: dialer)
        }.value
        return await UpdateSourceProbeSummary(mirror: mirrorRes, github: githubRes)
    }

    private static func probeSingle(
        host: String,
        port: UInt16,
        timeoutMs: Int,
        dialer: @Sendable (String, UInt16, Int) throws -> Int
    ) -> UpdateSourceProbeResult {
        do {
            let rtt = max(1, try dialer(host, port, timeoutMs))
            return UpdateSourceProbeResult(configured: true, reachable: true, rttMs: rtt)
        } catch {
            return UpdateSourceProbeResult(configured: true, reachable: false, error: error.localizedDescription)
        }
    }

    public static func clampedProgress(_ raw: Double) -> Double {
        guard raw.isFinite else { return 0.0 }
        return min(max(raw, 0.0), 1.0)
    }

    public static func progressPercent(_ raw: Double) -> Int {
        Int((clampedProgress(raw) * 100.0).rounded())
    }

    public static func posixErrorDescription(_ code: Int32) -> String {
        var buffer = [CChar](repeating: 0, count: 128)
        if strerror_r(code, &buffer, buffer.count) == 0 {
            let text = String(cString: buffer).trimmingCharacters(in: .whitespacesAndNewlines)
            if !text.isEmpty {
                return text
            }
        }
        return "POSIX error \(code)"
    }

    private enum TCPProbeError: LocalizedError {
        case dnsFailed
        case socketFailed
        case timedOut
        case connectFailed(Int32)

        var errorDescription: String? {
            switch self {
            case .dnsFailed: return "DNS lookup failed"
            case .socketFailed: return "Socket creation failed"
            case .timedOut: return "Connection timed out"
            case .connectFailed(let code): return UpdateMirrorPolicy.posixErrorDescription(code)
            }
        }
    }

    private static func elapsedMilliseconds(since startedNs: UInt64) -> Int {
        let nowNs = DispatchTime.now().uptimeNanoseconds
        guard nowNs > startedNs else { return 1 }
        return max(1, Int((nowNs - startedNs) / 1_000_000))
    }

    private static func defaultTCPConnectRTTMs(host: String, port: UInt16, timeoutMs: Int) throws -> Int {
        var hints = addrinfo()
        hints.ai_socktype = SOCK_STREAM
        hints.ai_family = AF_UNSPEC
        var res: UnsafeMutablePointer<addrinfo>?
        let portStr = String(port)
        let rc = getaddrinfo(host, portStr, &hints, &res)
        guard rc == 0, let head = res else {
            throw TCPProbeError.dnsFailed
        }
        defer { freeaddrinfo(head) }

        var lastError: Error = TCPProbeError.timedOut
        var cur: UnsafeMutablePointer<addrinfo>? = head
        while let entry = cur {
            let info = entry.pointee
            cur = info.ai_next
            guard let addr = info.ai_addr else {
                continue
            }
            let fd = Darwin.socket(info.ai_family, info.ai_socktype, info.ai_protocol)
            if fd < 0 {
                lastError = TCPProbeError.socketFailed
                continue
            }
            defer { Darwin.close(fd) }

            var noSigPipe: Int32 = 1
            _ = setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &noSigPipe, socklen_t(MemoryLayout<Int32>.size))

            let flags = fcntl(fd, F_GETFL, 0)
            if flags >= 0 {
                _ = fcntl(fd, F_SETFL, flags | O_NONBLOCK)
            }

            let startedNs = DispatchTime.now().uptimeNanoseconds
            let connRC = Darwin.connect(fd, addr, info.ai_addrlen)
            if connRC == 0 {
                return elapsedMilliseconds(since: startedNs)
            }
            if errno != EINPROGRESS {
                lastError = TCPProbeError.connectFailed(errno)
                continue
            }

            var pfd = pollfd(fd: fd, events: Int16(POLLOUT), revents: 0)
            let pollRC = Darwin.poll(&pfd, 1, Int32(max(100, timeoutMs)))
            if pollRC <= 0 {
                lastError = TCPProbeError.timedOut
                continue
            }

            var soErr: Int32 = 0
            var soLen = socklen_t(MemoryLayout<Int32>.size)
            if getsockopt(fd, SOL_SOCKET, SO_ERROR, &soErr, &soLen) != 0 || soErr != 0 {
                lastError = TCPProbeError.connectFailed(soErr != 0 ? soErr : errno)
                continue
            }
            return elapsedMilliseconds(since: startedNs)
        }
        throw lastError
    }
}
