import Foundation

public enum UpdateErrorCategory: String, Equatable, Sendable, CaseIterable {
    case timeout
    case offline
    case dns
    case tlsCertificate
    case connectionReset
    case httpRateLimitOrServer
    case integrity
    case diskSpaceOrPermission
    case unknown
}

public struct UpdateErrorGuide: Equatable, Sendable {
    public let category: UpdateErrorCategory
    public let title: String
    public let summary: String
    public let steps: [String]
    public let technicalDetail: String
    public let canResume: Bool
    public let manualDownloadURL: URL

    public init(
        category: UpdateErrorCategory,
        title: String,
        summary: String,
        steps: [String],
        technicalDetail: String,
        canResume: Bool,
        manualDownloadURL: URL
    ) {
        self.category = category
        self.title = title
        self.summary = summary
        self.steps = steps
        self.technicalDetail = technicalDetail
        self.canResume = canResume
        self.manualDownloadURL = manualDownloadURL
    }

    public static func formatRawError(_ error: Error) -> String {
        let base = error.localizedDescription.trimmingCharacters(in: .whitespacesAndNewlines)
        if error is AppUpdateError {
            return base
        }
        let nsError = error as NSError
        let primaryTag = nsError.domain.isEmpty ? "" : "[\(nsError.domain):\(nsError.code)]"
        var parts: [String] = []
        if !base.isEmpty {
            parts.append(base)
        }
        if !primaryTag.isEmpty && !base.contains(primaryTag) {
            parts.append(primaryTag)
        }
        if let underlying = nsError.userInfo[NSUnderlyingErrorKey] as? NSError,
           !underlying.domain.isEmpty {
            let underlyingTag = "[\(underlying.domain):\(underlying.code)]"
            if !parts.joined(separator: " ").contains(underlyingTag) {
                parts.append(underlyingTag)
            }
        }
        return parts.isEmpty ? primaryTag : parts.joined(separator: " ")
    }

    public static func classify(
        error: Error,
        hasRelease: Bool = false,
        releaseURL: URL? = nil,
        sourceMode: UpdateSourceMode = .github
    ) -> UpdateErrorGuide {
        let detail = formatRawError(error)
        if let updateError = error as? AppUpdateError {
            switch updateError {
            case .checksumMismatch, .noRelease:
                return buildGuide(
                    category: .integrity,
                    technicalDetail: detail,
                    hasRelease: hasRelease,
                    releaseURL: releaseURL,
                    rawHint: detail,
                    sourceMode: sourceMode
                )
            case .network, .downloadFailed:
                return classify(rawMessage: detail, hasRelease: hasRelease, releaseURL: releaseURL, sourceMode: sourceMode)
            }
        }
        if let directCategory = classifyNSErrorChain(error as NSError) {
            return buildGuide(
                category: directCategory,
                technicalDetail: detail,
                hasRelease: hasRelease,
                releaseURL: releaseURL,
                rawHint: detail,
                sourceMode: sourceMode
            )
        }
        return classify(rawMessage: detail, hasRelease: hasRelease, releaseURL: releaseURL, sourceMode: sourceMode)
    }

    public static func classify(
        rawMessage: String,
        hasRelease: Bool = false,
        releaseURL: URL? = nil,
        sourceMode: UpdateSourceMode = .github
    ) -> UpdateErrorGuide {
        let trimmed = rawMessage.trimmingCharacters(in: .whitespacesAndNewlines)
        let category = detectCategory(from: trimmed)
        return buildGuide(
            category: category,
            technicalDetail: trimmed,
            hasRelease: hasRelease,
            releaseURL: releaseURL,
            rawHint: trimmed,
            sourceMode: sourceMode
        )
    }

    // MARK: - Classification Helpers

    private static func classifyNSErrorChain(_ error: NSError) -> UpdateErrorCategory? {
        var current: NSError? = error
        var depth = 0
        while let err = current, depth < 6 {
            if let cat = categoryFor(domain: err.domain, code: err.code) {
                return cat
            }
            current = err.userInfo[NSUnderlyingErrorKey] as? NSError
            depth += 1
        }
        return nil
    }

    private static func categoryFor(domain: String, code: Int) -> UpdateErrorCategory? {
        switch domain {
        case NSURLErrorDomain:
            switch code {
            case NSURLErrorTimedOut:
                return .timeout
            case NSURLErrorNotConnectedToInternet,
                 NSURLErrorInternationalRoamingOff,
                 NSURLErrorDataNotAllowed:
                return .offline
            case NSURLErrorCannotFindHost,
                 NSURLErrorDNSLookupFailed:
                return .dns
            case NSURLErrorSecureConnectionFailed,
                 NSURLErrorServerCertificateHasBadDate,
                 NSURLErrorServerCertificateUntrusted,
                 NSURLErrorServerCertificateHasUnknownRoot,
                 NSURLErrorServerCertificateNotYetValid,
                 NSURLErrorClientCertificateRejected,
                 NSURLErrorClientCertificateRequired:
                return .tlsCertificate
            case NSURLErrorBadServerResponse:
                return .httpRateLimitOrServer
            case NSURLErrorCannotConnectToHost,
                 NSURLErrorNetworkConnectionLost,
                 NSURLErrorCannotLoadFromNetwork,
                 NSURLErrorCallIsActive:
                return .connectionReset
            default:
                return nil
            }
        case NSCocoaErrorDomain:
            switch code {
            case NSFileWriteOutOfSpaceError,
                 NSFileWriteNoPermissionError,
                 NSFileWriteVolumeReadOnlyError,
                 NSFileReadNoPermissionError:
                return .diskSpaceOrPermission
            default:
                return nil
            }
        case NSPOSIXErrorDomain:
            switch code {
            case 28, 13, 1, 30: // ENOSPC, EACCES, EPERM, EROFS
                return .diskSpaceOrPermission
            case 60: // ETIMEDOUT
                return .timeout
            case 50, 51, 65: // ENETDOWN, ENETUNREACH, EHOSTUNREACH
                return .offline
            case 53, 54, 32, 61: // ECONNABORTED, ECONNRESET, EPIPE, ECONNREFUSED
                return .connectionReset
            default:
                return nil
            }
        default:
            return nil
        }
    }

    private static func detectCategory(from raw: String) -> UpdateErrorCategory {
        guard !raw.isEmpty else { return .unknown }
        let lower = raw.lowercased()

        // 1. Embedded [Domain:Code] tags preserve exact Apple Foundation error codes across all OS locales.
        for (domain, code) in extractDomainCodeTags(from: raw) {
            if let cat = categoryFor(domain: domain, code: code) {
                return cat
            }
        }

        // 2. Integrity / checksum / release package mismatch (before generic HTTP so HTTP 206 Range stays integrity).
        if matchesAnyLocalized(raw, keys: [
            CoreL10n.key("安装包校验和不一致或缺失，已取消打开。"),
            CoreL10n.key("未找到可用的 iOS 发布包。"),
            CoreL10n.key("安装包文件名无效。"),
            CoreL10n.key("安装包体积超过允许上限。"),
            CoreL10n.key("下载安装包超过允许的大小上限。"),
            CoreL10n.key("安装包内容已更新，请重试下载。"),
            CoreL10n.key("下载安装包失败（HTTP 206 Range 校验失败）。"),
            CoreL10n.key("下载安装包失败（206 分段数超限）。"),
        ]) || containsAny(lower, [
            "checksum", "sha256", "sha-256", "signature", "ed25519",
            "corrupt", "206 range", "invalid installer filename",
            "no ios release package", "exceeds the allowed",
        ]) {
            return .integrity
        }

        // 3. GitHub HTTP rate-limit / server errors (403 / 404 / 408 / 416 / 429 / 5xx).
        if let status = extractHttpStatusCode(from: raw),
           status == 403 || status == 404 || status == 408 || status == 410 ||
            status == 416 || status == 429 || (500...599).contains(status) {
            return .httpRateLimitOrServer
        }
        if containsAny(lower, [
            "rate limit", "too many requests", "forbidden",
            "bad gateway", "service unavailable", "gateway timeout",
            "bad server response",
        ]) {
            return .httpRateLimitOrServer
        }

        // 4. TLS / SSL / Certificate errors.
        if containsAny(lower, [
            "x509", "certificate", "tls", "ssl", "untrusted",
            "secure connection failed", "nsurlerrorsecureconnectionfailed",
        ]) {
            return .tlsCertificate
        }

        // 5. Timeout errors.
        if matchesAnyLocalized(raw, keys: [
            CoreL10n.key("请求超时，请检查网络后重试。"),
        ]) || containsAny(lower, [
            "timed out", "timeout", "context deadline exceeded",
            "deadline exceeded", "etimedout",
        ]) {
            return .timeout
        }

        // 6. Offline / No internet.
        if containsAny(lower, [
            "not connected to the internet", "internet connection appears to be offline",
            "offline", "network is unreachable", "no route to host",
            "data not allowed", "international roaming",
        ]) {
            return .offline
        }

        // 7. DNS lookup failures.
        if containsAny(lower, [
            "cannot find host", "specified hostname could not be found",
            "no such host", "dns", "lookup ", "name resolution",
        ]) {
            return .dns
        }

        // 8. Local disk space / write permission failures.
        if matchesAnyLocalizedPrefix(raw, formatKeys: [
            CoreL10n.key("准备下载目录失败：%@"),
            CoreL10n.key("保存或校验安装包失败：%@"),
        ]) || containsAny(lower, [
            "no space left", "disk full", "not enough space", "out of space",
            "permission denied", "operation not permitted", "read-only",
            "enospc", "eacces", "erofs",
        ]) {
            return .diskSpaceOrPermission
        }

        // 9. Connection reset / interrupted transfer / refused.
        if matchesAnyLocalized(raw, keys: [
            CoreL10n.key("下载已中断，点击可断点续传。"),
            CoreL10n.key("下载安装包中断。"),
            CoreL10n.key("分段下载未完整完成。"),
        ]) || containsAny(lower, [
            "connection reset", "network connection was lost",
            "could not connect to the server", "cannot connect to host",
            "connection refused", "broken pipe", "unexpected eof",
            "forcibly closed", "econnreset", "econnrefused", "epipe",
            "download interrupted", "download was interrupted",
        ]) {
            return .connectionReset
        }

        return .unknown
    }

    private static func buildGuide(
        category: UpdateErrorCategory,
        technicalDetail: String,
        hasRelease: Bool,
        releaseURL: URL?,
        rawHint: String,
        sourceMode: UpdateSourceMode = .github
    ) -> UpdateErrorGuide {
        let manualURL = releaseURL ?? AppUpdateChecker.defaultReleasesURL
        let resumeHint = matchesLocalized(rawHint, key: CoreL10n.key("下载已中断，点击可断点续传。")) ||
            rawHint.lowercased().contains("resume")
        let canResume = hasRelease && (category == .connectionReset || category == .timeout || resumeHint)
        let mirrorSwitchStep = CoreL10n.t("可在设置中将下载源切换为“自动（镜像优先）”或“GitHub”，再点击“重试”。")

        switch category {
        case .timeout:
            let title: String
            let summary: String
            switch sourceMode {
            case .mirror:
                title = CoreL10n.t("连接阿里云深圳镜像超时")
                summary = CoreL10n.t("阿里云深圳镜像长时间未响应，可能是当前网络波动或节点临时不可达。")
            case .auto:
                title = CoreL10n.t("连接更新服务器超时")
                summary = CoreL10n.t("优先尝试阿里云深圳镜像及自动回退 GitHub 均响应超时，可展开下方技术详情查看双源失败原因。")
            case .github:
                title = CoreL10n.t("连接 GitHub 超时")
                summary = CoreL10n.t("直连 GitHub 服务器响应超时，常见于当前网络访问 GitHub 不稳定或代理超时。")
            }
            return UpdateErrorGuide(
                category: .timeout,
                title: title,
                summary: summary,
                steps: [
                    sourceMode == .mirror
                        ? mirrorSwitchStep
                        : (canResume
                            ? CoreL10n.t("检查网络、Wi-Fi 或 VPN/代理连接后点击“重试”，支持从已下载进度断点续传。")
                            : CoreL10n.t("切换稳定网络或调整 VPN/代理后，点击“重试”重新检查更新。")),
                    CoreL10n.t("或点击“前往 GitHub 手动下载”，在 Safari 中下载最新 .ipa 安装包并覆盖安装（登录与设置会保留）。"),
                ],
                technicalDetail: technicalDetail,
                canResume: canResume,
                manualDownloadURL: manualURL
            )

        case .offline:
            return UpdateErrorGuide(
                category: .offline,
                title: CoreL10n.t("当前设备未连接网络"),
                summary: CoreL10n.t("系统报告当前无法访问互联网，可能处于飞行模式、蜂窝数据受限或未接入可用网络。"),
                steps: [
                    CoreL10n.t("确认已连接 Wi-Fi 或蜂窝网络，并允许 DeskPeer 使用无线数据后点击“重试”。"),
                    CoreL10n.t("网络恢复后，也可点击“前往 GitHub 手动下载”在 Safari 中直接获取 .ipa 安装包。"),
                ],
                technicalDetail: technicalDetail,
                canResume: false,
                manualDownloadURL: manualURL
            )

        case .dns:
            let title: String
            let summary: String
            switch sourceMode {
            case .mirror:
                title = CoreL10n.t("无法连接阿里云深圳镜像")
                summary = CoreL10n.t("当前网络无法连接到阿里云深圳镜像节点，可能是网络受限或代理配置异常。")
            case .auto:
                title = CoreL10n.t("无法连接更新服务器")
                summary = CoreL10n.t("当前网络未能连接到阿里云深圳镜像与 GitHub，常见于 DNS 异常、公共 Wi-Fi 未认证或代理异常。")
            case .github:
                title = CoreL10n.t("无法解析 GitHub 域名")
                summary = CoreL10n.t("当前网络的 DNS 未能解析 GitHub 地址，常见于局域网 DNS 异常、公共 Wi-Fi 未认证或代理配置异常。")
            }
            return UpdateErrorGuide(
                category: .dns,
                title: title,
                summary: summary,
                steps: [
                    sourceMode == .mirror
                        ? mirrorSwitchStep
                        : CoreL10n.t("切换蜂窝数据或其他 Wi-Fi，或检查系统 DNS 与 VPN/代理配置后点击“重试”。"),
                    CoreL10n.t("或点击“前往 GitHub 手动下载”，在 Safari 中打开 GitHub Releases 下载最新 .ipa。"),
                ],
                technicalDetail: technicalDetail,
                canResume: false,
                manualDownloadURL: manualURL
            )

        case .tlsCertificate:
            let summary: String
            switch sourceMode {
            case .mirror:
                summary = CoreL10n.t("与阿里云深圳镜像建立 TLS 加密连接时证书校验未通过，常见于设备时间不准、公共 Wi-Fi 劫持或抓包代理。")
            case .auto:
                summary = CoreL10n.t("与更新服务器建立 TLS 加密连接时证书校验未通过，常见于设备时间不准、公共 Wi-Fi 劫持或抓包代理。")
            case .github:
                summary = CoreL10n.t("与 GitHub 建立 TLS 加密连接时证书校验未通过，常见于设备时间不准、公共 Wi-Fi 劫持或抓包代理。")
            }
            return UpdateErrorGuide(
                category: .tlsCertificate,
                title: CoreL10n.t("HTTPS 安全证书校验失败"),
                summary: summary,
                steps: [
                    CoreL10n.t("前往系统“设置 → 通用 → 日期与时间”开启自动设置，并关闭异常代理或公共 Wi-Fi 劫持后点击“重试”。"),
                    CoreL10n.t("若仍受当前网络限制，请切换蜂窝网络后点击“前往 GitHub 手动下载”。"),
                ],
                technicalDetail: technicalDetail,
                canResume: false,
                manualDownloadURL: manualURL
            )

        case .connectionReset:
            let title: String
            let checkSummary: String
            switch sourceMode {
            case .mirror:
                title = CoreL10n.t("与阿里云深圳镜像的连接意外中断")
                checkSummary = CoreL10n.t("与阿里云深圳镜像通信时连接被中断或拒绝，通常由网络波动或节点临时异常导致。")
            case .auto:
                title = CoreL10n.t("与更新服务器的连接意外中断")
                checkSummary = CoreL10n.t("尝试阿里云深圳镜像与回退 GitHub 时连接均被中断，可展开下方技术详情查看具体原因。")
            case .github:
                title = CoreL10n.t("与 GitHub 的连接意外中断")
                checkSummary = CoreL10n.t("与 GitHub 服务器通信时连接被中断或拒绝，通常由网络波动或代理断流导致。")
            }
            return UpdateErrorGuide(
                category: .connectionReset,
                title: title,
                summary: canResume
                    ? CoreL10n.t("下载传输中途被网络断开或重置，已下载的分段缓存已保留，可继续断点续传。")
                    : checkSummary,
                steps: [
                    sourceMode == .mirror && !canResume
                        ? mirrorSwitchStep
                        : (canResume
                            ? CoreL10n.t("点击“重试”继续断点续传；若反复中断，请切换更稳定的 Wi-Fi 或 VPN/代理。")
                            : CoreL10n.t("确认网络或 VPN/代理稳定后点击“重试”。")),
                    CoreL10n.t("或点击“前往 GitHub 手动下载”，在 Safari 中下载 .ipa 安装包并安装。"),
                ],
                technicalDetail: technicalDetail,
                canResume: canResume,
                manualDownloadURL: manualURL
            )

        case .httpRateLimitOrServer:
            let title: String
            let summary: String
            switch sourceMode {
            case .mirror:
                title = CoreL10n.t("阿里云深圳镜像暂不可用或同步中")
                summary = CoreL10n.t("阿里云深圳镜像返回了 HTTP 异常，或最新版本的安装包仍在同步中。")
            case .auto:
                title = CoreL10n.t("更新服务器暂不可用或触发限流")
                summary = CoreL10n.t("阿里云深圳镜像与 GitHub 均返回了 HTTP 异常或限流，可稍后重试或展开下方技术详情查看。")
            case .github:
                title = CoreL10n.t("GitHub 服务暂不可用或触发限流")
                summary = CoreL10n.t("GitHub 接口或下载节点返回了限流（403/429）或服务端临时错误（5xx），常见于共享代理 IP 请求频繁或 GitHub 波动。")
            }
            return UpdateErrorGuide(
                category: .httpRateLimitOrServer,
                title: title,
                summary: summary,
                steps: [
                    sourceMode == .mirror
                        ? mirrorSwitchStep
                        : CoreL10n.t("稍候 1–2 分钟或切换其他出口节点后点击“重试”。"),
                    CoreL10n.t("或点击“前往 GitHub 手动下载”，在 Safari 中直接打开 Releases 页面下载 .ipa。"),
                ],
                technicalDetail: technicalDetail,
                canResume: false,
                manualDownloadURL: manualURL
            )

        case .integrity:
            return UpdateErrorGuide(
                category: .integrity,
                title: CoreL10n.t("安装包完整性校验未通过"),
                summary: CoreL10n.t("下载的安装包不完整、校验和（SHA-256）缺失或不匹配，出于安全考虑已自动取消打开并清理损坏缓存。"),
                steps: [
                    CoreL10n.t("点击“重试”重新下载完整的官方安装包。"),
                    CoreL10n.t("若多次失败，请点击“前往 GitHub 手动下载”在 Safari 中下载官方 .ipa。"),
                ],
                technicalDetail: technicalDetail,
                canResume: false,
                manualDownloadURL: manualURL
            )

        case .diskSpaceOrPermission:
            return UpdateErrorGuide(
                category: .diskSpaceOrPermission,
                title: CoreL10n.t("本机存储空间不足或写入受限"),
                summary: CoreL10n.t("无法在设备本地准备或保存安装包文件，通常是 iPhone/iPad 剩余空间不足或本地目录写入受限。"),
                steps: [
                    CoreL10n.t("清理设备可用存储空间后，返回此处点击“重试”。"),
                    CoreL10n.t("也可点击“前往 GitHub 手动下载”，在 Safari 中下载并交由 TrollStore / AltStore 安装。"),
                ],
                technicalDetail: technicalDetail,
                canResume: false,
                manualDownloadURL: manualURL
            )

        case .unknown:
            return UpdateErrorGuide(
                category: .unknown,
                title: hasRelease ? CoreL10n.t("下载更新安装包失败") : CoreL10n.t("检查更新失败"),
                summary: CoreL10n.t("获取更新时遇到未预期的错误，可先重试或复制下方技术详情用于反馈问题。"),
                steps: [
                    CoreL10n.t("检查当前网络与 VPN/代理状态后点击“重试”。"),
                    CoreL10n.t("或点击“前往 GitHub 手动下载”，在 Safari 中下载最新 .ipa 覆盖安装。"),
                ],
                technicalDetail: technicalDetail,
                canResume: false,
                manualDownloadURL: manualURL
            )
        }
    }

    private static func extractDomainCodeTags(from raw: String) -> [(String, Int)] {
        guard let regex = try? NSRegularExpression(pattern: "\\[([A-Za-z0-9._-]+):(-?\\d+)\\]", options: []) else {
            return []
        }
        let ns = raw as NSString
        let matches = regex.matches(in: raw, options: [], range: NSRange(location: 0, length: ns.length))
        return matches.compactMap { m -> (String, Int)? in
            guard m.numberOfRanges >= 3 else { return nil }
            let domain = ns.substring(with: m.range(at: 1))
            guard let code = Int(ns.substring(with: m.range(at: 2))) else { return nil }
            return (domain, code)
        }
    }

    private static func extractHttpStatusCode(from raw: String) -> Int? {
        guard let regex = try? NSRegularExpression(pattern: "\\bHTTP\\s*:?\\s*(\\d{3})\\b", options: [.caseInsensitive]) else {
            return nil
        }
        let ns = raw as NSString
        guard let match = regex.firstMatch(in: raw, options: [], range: NSRange(location: 0, length: ns.length)),
              match.numberOfRanges >= 2 else {
            return nil
        }
        return Int(ns.substring(with: match.range(at: 1)))
    }

    private static func containsAny(_ haystack: String, _ needles: [String]) -> Bool {
        needles.contains { haystack.contains($0) }
    }

    private static func matchesLocalized(_ raw: String, key: String) -> Bool {
        if raw.contains(key) { return true }
        let translated = CoreL10n.t(key)
        return !translated.isEmpty && raw.contains(translated)
    }

    private static func matchesAnyLocalized(_ raw: String, keys: [String]) -> Bool {
        keys.contains { matchesLocalized(raw, key: $0) }
    }

    private static func matchesAnyLocalizedPrefix(_ raw: String, formatKeys: [String]) -> Bool {
        for key in formatKeys {
            for variant in [key, CoreL10n.t(key)] {
                if let prefix = variant.components(separatedBy: "%@").first?.trimmingCharacters(in: .whitespaces),
                   !prefix.isEmpty,
                   raw.contains(prefix) {
                    return true
                }
            }
        }
        return false
    }
}
