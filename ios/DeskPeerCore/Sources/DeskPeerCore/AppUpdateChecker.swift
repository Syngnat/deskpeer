import CryptoKit
import Foundation

public struct AppReleaseInfo: Equatable, Sendable {
    public let version: String
    public let tag: String
    public let ipaName: String
    public let ipaUrl: URL
    public let releaseUrl: URL?
    public let size: Int64
    public let sha256: String?
    public let releaseNotes: String

    public init(
        version: String,
        tag: String,
        ipaName: String,
        ipaUrl: URL,
        releaseUrl: URL? = nil,
        size: Int64 = 0,
        sha256: String? = nil,
        releaseNotes: String = ""
    ) {
        self.version = version
        self.tag = tag
        self.ipaName = ipaName
        self.ipaUrl = ipaUrl
        self.releaseUrl = releaseUrl
        self.size = size
        self.sha256 = sha256
        self.releaseNotes = releaseNotes
    }
}

public enum AppUpdateError: Error, LocalizedError, Equatable, Sendable {
    case network(String)
    case noRelease
    case checksumMismatch
    case downloadFailed(String)

    public var errorDescription: String? {
        switch self {
        case .network(let detail):
            return detail.isEmpty ? CoreL10n.t("检查或下载更新失败，请检查网络。") : detail
        case .noRelease:
            return CoreL10n.t("未找到可用的 iOS 发布包。")
        case .checksumMismatch:
            return CoreL10n.t("安装包校验和不一致或缺失，已取消打开。")
        case .downloadFailed(let detail):
            return detail.isEmpty ? CoreL10n.t("下载安装包失败。") : detail
        }
    }
}

public struct AppUpdateChecker: Sendable {
    public static let defaultRepo = "Syngnat/deskpeer"
    public static let defaultReleasesURL = URL(string: "https://github.com/Syngnat/deskpeer/releases/latest")!
    public static let defaultMaxUpdateBytes: Int64 = 1 << 30 // 1 GiB hard cap
    static let maxSubRangeChunks = 4096

    let repo: String
    let urlSession: URLSession
    let mirrorURLSession: URLSession?
    let proxyCredential: URLCredential?
    let mirrorBase: String
    let sourceMode: UpdateSourceMode

    public init(
        repo: String = AppUpdateChecker.defaultRepo,
        urlSession: URLSession = .shared,
        mirrorURLSession: URLSession? = nil,
        proxyCredential: URLCredential? = nil,
        mirrorBase: String = "",
        sourceMode: UpdateSourceMode = .auto
    ) {
        self.repo = repo
        self.urlSession = urlSession
        self.mirrorURLSession = mirrorURLSession
        self.proxyCredential = proxyCredential
        self.mirrorBase = UpdateMirrorPolicy.normalizeMirrorBase(mirrorBase)
        self.sourceMode = sourceMode
    }

    func withSession(_ session: URLSession, proxyCredential: URLCredential?) -> AppUpdateChecker {
        AppUpdateChecker(
            repo: repo,
            urlSession: session,
            mirrorURLSession: nil,
            proxyCredential: proxyCredential,
            mirrorBase: mirrorBase,
            sourceMode: sourceMode
        )
    }

    public static func testProxy(
        _ config: UpdateProxyConfig,
        repo: String = AppUpdateChecker.defaultRepo,
        testURL: URL? = nil
    ) async throws -> Int {
        let norm = config.normalized()
        if let errMsg = norm.validationError() {
            throw AppUpdateError.network(errMsg)
        }
        let target: URL
        if let testURL {
            target = testURL
        } else if let defaultURL = URL(string: "https://api.github.com/repos/\(repo)/releases?per_page=1") {
            target = defaultURL
        } else {
            throw AppUpdateError.network(CoreL10n.t("无效的更新检测地址"))
        }

        let session = norm.makeURLSession(timeoutForRequest: 8, timeoutForResource: 10)
        defer { session.finishTasksAndInvalidate() }

        var req = URLRequest(url: target)
        req.httpMethod = "HEAD"
        req.timeoutInterval = 8
        req.setValue("application/vnd.github+json", forHTTPHeaderField: "Accept")
        req.setValue("DeskPeer-iOS", forHTTPHeaderField: "User-Agent")

        let start = Date()
        do {
            let (_, resp) = try await session.data(for: req)
            var status = (resp as? HTTPURLResponse)?.statusCode ?? 0
            if status == 405 {
                req.httpMethod = "GET"
                req.setValue("bytes=0-0", forHTTPHeaderField: "Range")
                let (_, getResp) = try await session.data(for: req)
                status = (getResp as? HTTPURLResponse)?.statusCode ?? 0
            }
            let rttMs = max(1, Int(Date().timeIntervalSince(start) * 1000))
            guard (200...399).contains(status) else {
                throw AppUpdateError.network("HTTP \(status)")
            }
            return rttMs
        } catch let updateErr as AppUpdateError {
            throw updateErr
        } catch {
            throw AppUpdateError.network(norm.redactMessage(error.localizedDescription))
        }
    }

    public static func compareVersions(_ left: String, _ right: String) -> Int {
        let a = versionParts(left)
        let b = versionParts(right)
        let count = max(a.count, b.count)
        for idx in 0..<count {
            let av = idx < a.count ? a[idx] : 0
            let bv = idx < b.count ? b[idx] : 0
            if av < bv { return -1 }
            if av > bv { return 1 }
        }
        return 0
    }

    private static func versionParts(_ raw: String) -> [Int] {
        var cleaned = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if cleaned.hasPrefix("v") || cleaned.hasPrefix("V") {
            cleaned.removeFirst()
        }
        if let plus = cleaned.firstIndex(of: "+") {
            cleaned = String(cleaned[..<plus])
        }
        return cleaned
            .split(whereSeparator: { $0 == "." || $0 == "-" })
            .map { Int($0) ?? 0 }
    }

    public static func currentLocaleIdentifier() -> String {
        Locale.preferredLanguages.first ?? Locale.current.identifier
    }

    private static func parseMarkdownHeading(_ trimmedLine: String) -> String? {
        guard trimmedLine.hasPrefix("##") else { return nil }
        let rest = trimmedLine.drop(while: { $0 == "#" })
        guard rest.count < trimmedLine.count, let first = rest.first, first == " " || first == "\t" else {
            return nil
        }
        return String(rest).trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private static func classifyReleaseNotesHeading(_ title: String) -> String {
        switch title.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "中文", "简体中文", "中文说明", "更新说明", "zh", "zh-cn", "zh-hans":
            return "zh"
        case "english", "en", "en-us":
            return "en"
        default:
            return ""
        }
    }

    private static func isExcludedReleaseHeading(_ title: String) -> Bool {
        switch title.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "downloads", "download", "下载", "安装包下载":
            return true
        case "技术细节", "开发者说明", "内部改动", "完整提交记录":
            return true
        case "technical details", "developer notes", "engineering details", "internal changes", "full changelog":
            return true
        default:
            return false
        }
    }

    private static func stripNonUserSections(_ normalized: String) -> String {
        var kept: [String] = []
        var skipping = false
        for raw in normalized.components(separatedBy: "\n") {
            let trimmed = raw.trimmingCharacters(in: .whitespaces)
            if let heading = parseMarkdownHeading(trimmed) {
                if isExcludedReleaseHeading(heading) {
                    skipping = true
                    continue
                }
                skipping = false
            }
            if !skipping {
                kept.append(raw)
            }
        }
        return kept.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private static let technicalCodeTokenRegex = try? NSRegularExpression(
        pattern: "\\b(?:[A-Z]{2,}_[A-Z0-9_]{2,}|[a-z]+_[a-z]+_[a-z]+|[a-zA-Z0-9_-]+\\.(?:go|kt|swift|sh|yml|json|exe|dll|inf|cat)|(?:internal|cmd|android|ios|deploy)/[a-zA-Z0-9_./-]+)\\b",
        options: []
    )

    private static func isTechnicalSubBullet(_ rawTrimmedBullet: String) -> Bool {
        if rawTrimmedBullet.contains("`") {
            return true
        }
        if let regex = technicalCodeTokenRegex {
            let range = NSRange(rawTrimmedBullet.startIndex..<rawTrimmedBullet.endIndex, in: rawTrimmedBullet)
            if regex.firstMatch(in: rawTrimmedBullet, options: [], range: range) != nil {
                return true
            }
        }
        var cleaned = rawTrimmedBullet
        if let bulletRegex = try? NSRegularExpression(pattern: "^[-*]\\s+", options: []) {
            let range = NSRange(cleaned.startIndex..<cleaned.endIndex, in: cleaned)
            cleaned = bulletRegex.stringByReplacingMatches(in: cleaned, options: [], range: range, withTemplate: "")
        }
        if let linkRegex = try? NSRegularExpression(pattern: "\\[([^\\]]+)\\]\\(([^)]+)\\)", options: []) {
            let range = NSRange(cleaned.startIndex..<cleaned.endIndex, in: cleaned)
            cleaned = linkRegex.stringByReplacingMatches(in: cleaned, options: [], range: range, withTemplate: "$1")
        }
        cleaned = cleaned
            .replacingOccurrences(of: "**", with: "")
            .replacingOccurrences(of: "__", with: "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return cleaned.count > 90
    }

    private static func nextNonBlankLineIsTechnicalSubBullet(_ lines: [String], start: Int, bulletRegex: NSRegularExpression?) -> Bool {
        guard start < lines.count else { return false }
        for idx in start..<lines.count {
            let trimmedRight = lines[idx].replacingOccurrences(of: "\\s+$", with: "", options: .regularExpression)
            let trimmedStart = trimmedRight.drop(while: { $0 == " " || $0 == "\t" })
            if trimmedStart.isEmpty { continue }
            let hasIndent = trimmedStart.startIndex > trimmedRight.startIndex
            let candidate = String(trimmedStart)
            let isBullet: Bool
            if let bulletRegex {
                let range = NSRange(candidate.startIndex..<candidate.endIndex, in: candidate)
                isBullet = bulletRegex.firstMatch(in: candidate, options: [], range: range) != nil
            } else {
                isBullet = candidate.hasPrefix("- ") || candidate.hasPrefix("* ")
            }
            return hasIndent && isBullet && isTechnicalSubBullet(candidate)
        }
        return false
    }

    public static func selectLocalizedReleaseNotes(_ raw: String, locale: String = AppUpdateChecker.currentLocaleIdentifier()) -> String {
        let normalized = raw
            .replacingOccurrences(of: "\r\n", with: "\n")
            .replacingOccurrences(of: "\r", with: "\n")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        if normalized.isEmpty {
            return ""
        }

        var zhLines: [String] = []
        var enLines: [String] = []
        var hasZh = false
        var hasEn = false
        var section = ""

        for line in normalized.components(separatedBy: "\n") {
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if let heading = parseMarkdownHeading(trimmed) {
                switch classifyReleaseNotesHeading(heading) {
                case "zh":
                    section = "zh"
                    hasZh = true
                case "en":
                    section = "en"
                    hasEn = true
                default:
                    section = ""
                }
                continue
            }
            switch section {
            case "zh":
                zhLines.append(line)
            case "en":
                enLines.append(line)
            default:
                break
            }
        }

        if !hasZh && !hasEn {
            return stripNonUserSections(normalized)
        }

        let zhBody = zhLines.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        let enBody = enLines.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        let preferZh = locale.trimmingCharacters(in: .whitespacesAndNewlines).lowercased().hasPrefix("zh")
        if preferZh {
            if !zhBody.isEmpty { return zhBody }
            if !enBody.isEmpty { return enBody }
            return ""
        }
        if !enBody.isEmpty { return enBody }
        if !zhBody.isEmpty { return zhBody }
        return ""
    }

    public static func formatReleaseNotes(_ raw: String, locale: String = AppUpdateChecker.currentLocaleIdentifier()) -> String {
        let localized = selectLocalizedReleaseNotes(raw, locale: locale)
        if localized.isEmpty {
            return ""
        }

        let headingRegex = try? NSRegularExpression(pattern: "^#{1,6}\\s+", options: [])
        let bulletRegex = try? NSRegularExpression(pattern: "^[-*]\\s+", options: [])
        let linkRegex = try? NSRegularExpression(pattern: "\\[([^\\]]+)\\]\\(([^)]+)\\)", options: [])

        let rawLines = localized.components(separatedBy: "\n")
        var lines: [String] = []
        for (idx, rawLine) in rawLines.enumerated() {
            let trimmedRight = rawLine.replacingOccurrences(of: "\\s+$", with: "", options: .regularExpression)
            let trimmedStart = trimmedRight.drop(while: { $0 == " " || $0 == "\t" })
            let hasIndent = trimmedStart.startIndex > trimmedRight.startIndex
            var content = String(trimmedStart)
            let isBullet: Bool
            if let bulletRegex {
                let range = NSRange(content.startIndex..<content.endIndex, in: content)
                isBullet = bulletRegex.firstMatch(in: content, options: [], range: range) != nil
            } else {
                isBullet = content.hasPrefix("- ") || content.hasPrefix("* ")
            }
            if hasIndent && isBullet && isTechnicalSubBullet(content) {
                continue
            }

            if let headingRegex {
                let range = NSRange(content.startIndex..<content.endIndex, in: content)
                content = headingRegex.stringByReplacingMatches(in: content, options: [], range: range, withTemplate: "")
            }
            if let bulletRegex {
                let range = NSRange(content.startIndex..<content.endIndex, in: content)
                content = bulletRegex.stringByReplacingMatches(in: content, options: [], range: range, withTemplate: "• ")
            }
            if let linkRegex {
                let range = NSRange(content.startIndex..<content.endIndex, in: content)
                content = linkRegex.stringByReplacingMatches(in: content, options: [], range: range, withTemplate: "$1")
            }
            content = content
                .replacingOccurrences(of: "**", with: "")
                .replacingOccurrences(of: "__", with: "")
                .replacingOccurrences(of: "`", with: "")

            if !hasIndent && isBullet && nextNonBlankLineIsTechnicalSubBullet(rawLines, start: idx + 1, bulletRegex: bulletRegex) {
                content = content.trimmingCharacters(in: .whitespaces)
                while content.hasSuffix("：") || content.hasSuffix(":") {
                    content.removeLast()
                }
                content = content.trimmingCharacters(in: .whitespaces)
            }

            if hasIndent && !content.trimmingCharacters(in: .whitespaces).isEmpty {
                lines.append("  " + content)
            } else {
                lines.append(content)
            }
        }

        var collapsed: [String] = []
        var blankRun = 0
        for line in lines {
            if line.trimmingCharacters(in: .whitespaces).isEmpty {
                blankRun += 1
                if blankRun <= 1 {
                    collapsed.append("")
                }
            } else {
                blankRun = 0
                collapsed.append(line)
            }
        }
        return collapsed.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
    }

    public static func parseSha256Sums(_ text: String, assetName: String) -> String? {
        for rawLine in text.split(whereSeparator: \.isNewline) {
            let trimmed = rawLine.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.isEmpty { continue }
            let parts = trimmed.split(maxSplits: 1, omittingEmptySubsequences: true, whereSeparator: { $0 == " " || $0 == "\t" })
            guard parts.count == 2 else { continue }
            let hash = parts[0].lowercased()
            let file = parts[1]
                .trimmingCharacters(in: .whitespaces)
                .drop(while: { $0 == "*" })
            if String(file) == assetName, let valid = normalizedValidSha256(hash) {
                return valid
            }
        }
        return nil
    }

    public static func normalizedValidSha256(_ raw: String?) -> String? {
        guard let raw else { return nil }
        let lowered = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard lowered.count == 64 else { return nil }
        guard lowered.unicodeScalars.allSatisfy({
            ($0.value >= 48 && $0.value <= 57) || ($0.value >= 97 && $0.value <= 102)
        }) else {
            return nil
        }
        return lowered
    }

    public static func selectLatestIosRelease(
        from data: Data,
        currentVersion: String,
        locale: String = AppUpdateChecker.currentLocaleIdentifier()
    ) throws -> AppReleaseInfo? {
        let candidate = try selectLatestReleaseCandidate(from: data, currentVersion: currentVersion, locale: locale)
        return candidate?.info
    }

    private struct ReleaseCandidate {
        let info: AppReleaseInfo
        let checksumSumsUrl: URL?
    }

    private static func selectLatestReleaseCandidate(
        from data: Data,
        currentVersion: String,
        locale: String = AppUpdateChecker.currentLocaleIdentifier()
    ) throws -> ReleaseCandidate? {
        let releases: [GitHubRelease]
        if let list = try? JSONDecoder().decode([GitHubRelease].self, from: data) {
            releases = list
        } else {
            releases = [try JSONDecoder().decode(GitHubRelease.self, from: data)]
        }
        let eligible: [(release: GitHubRelease, version: String, ipa: GitHubAsset, ipaUrl: URL)] = releases.compactMap { release in
            guard !(release.draft ?? false),
                  !(release.prerelease ?? false),
                  release.tagName.hasPrefix("v") else {
                return nil
            }
            let assets = release.assets ?? []
            guard let ipa = selectIosIpaAsset(from: assets),
                  isSafeUpdateFileName(ipa.name),
                  let ipaUrl = URL(string: ipa.browserDownloadUrl) else {
                return nil
            }
            let ver = String(release.tagName.dropFirst())
            return (release, ver, ipa, ipaUrl)
        }
        guard let latest = eligible.max(by: { compareVersions($0.version, $1.version) < 0 }) else {
            throw AppUpdateError.noRelease
        }
        if compareVersions(latest.version, currentVersion) <= 0 {
            return nil
        }

        let canonicalIpaUrl = UpdateMirrorPolicy.canonicalizeReleaseURL(latest.ipaUrl, tagName: latest.release.tagName)
        let releaseUrl = latest.release.htmlUrl
            .flatMap { URL(string: $0) }
            .map { UpdateMirrorPolicy.canonicalizeReleaseURL($0, tagName: latest.release.tagName) }
        let digest = extractSha256(from: latest.ipa.digest)
        let sumsUrl = (latest.release.assets ?? [])
            .first(where: { $0.name == "SHA256SUMS" })
            .flatMap { URL(string: $0.browserDownloadUrl) }
            .map { UpdateMirrorPolicy.canonicalizeReleaseURL($0, tagName: latest.release.tagName) }

        let info = AppReleaseInfo(
            version: latest.version,
            tag: latest.release.tagName,
            ipaName: latest.ipa.name,
            ipaUrl: canonicalIpaUrl,
            releaseUrl: releaseUrl,
            size: latest.ipa.size ?? 0,
            sha256: digest,
            releaseNotes: formatReleaseNotes(latest.release.body ?? "", locale: locale)
        )
        return ReleaseCandidate(info: info, checksumSumsUrl: sumsUrl)
    }

    private static func selectIosIpaAsset(from assets: [GitHubAsset]) -> GitHubAsset? {
        if let preferred = assets.first(where: { $0.name.hasPrefix("deskpeer-ios-") && $0.name.hasSuffix(".ipa") }) {
            return preferred
        }
        return assets.first(where: { $0.name.hasSuffix(".ipa") })
    }

    private static func extractSha256(from raw: String?) -> String? {
        guard let raw else { return nil }
        let lowered = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let hex = lowered.hasPrefix("sha256:") ? String(lowered.dropFirst(7)) : lowered
        return normalizedValidSha256(hex)
    }

    private func dataWithRetry(
        for request: URLRequest,
        session: URLSession? = nil,
        maxAttempts: Int = 3
    ) async throws -> (Data, URLResponse) {
        let activeSession = session ?? urlSession
        let backoffsMs: [UInt64] = [400, 1000]
        var lastError: Error?
        for attempt in 0..<max(1, maxAttempts) {
            try Task.checkCancellation()
            do {
                let (data, response) = try await activeSession.data(for: request)
                if let http = response as? HTTPURLResponse,
                   (http.statusCode == 408 || http.statusCode == 429 || (500...599).contains(http.statusCode)),
                   attempt + 1 < maxAttempts {
                    let delayMs = backoffsMs[min(attempt, backoffsMs.count - 1)]
                    try await Task.sleep(nanoseconds: delayMs * 1_000_000)
                    continue
                }
                return (data, response)
            } catch {
                if Self.isCancellationError(error) {
                    throw error
                }
                lastError = error
                if attempt + 1 < maxAttempts {
                    let delayMs = backoffsMs[min(attempt, backoffsMs.count - 1)]
                    try await Task.sleep(nanoseconds: delayMs * 1_000_000)
                }
            }
        }
        throw lastError ?? URLError(.cannotConnectToHost)
    }

    /// For domestic Shenzhen mirror URLs, try the direct `mirrorURLSession` first
    /// (matching `UpdateMirrorPolicy.probeSources` so overseas/system proxies do not
    /// break domestic mirror IP access), falling back to `urlSession` if direct fails.
    private func dataForCandidateURL(
        for request: URLRequest,
        url: URL,
        maxAttempts: Int
    ) async throws -> (Data, URLResponse) {
        if let directSession = mirrorURLSession,
           UpdateMirrorPolicy.isMirrorURL(url, mirrorBase: mirrorBase) {
            do {
                return try await dataWithRetry(for: request, session: directSession, maxAttempts: maxAttempts)
            } catch {
                if Self.isCancellationError(error) { throw error }
                do {
                    return try await dataWithRetry(for: request, session: urlSession, maxAttempts: 1)
                } catch {
                    if Self.isCancellationError(error) { throw error }
                    throw error
                }
            }
        }
        return try await dataWithRetry(for: request, session: urlSession, maxAttempts: maxAttempts)
    }

    private func fetchManifestData(
        url: URL,
        isGitHubAPI: Bool,
        currentVersion: String,
        maxAttempts: Int = 3
    ) async throws -> Data {
        var req = URLRequest(url: url)
        req.timeoutInterval = isGitHubAPI ? 20 : 12
        req.setValue("DeskPeer-iOS/\(currentVersion)", forHTTPHeaderField: "User-Agent")
        if isGitHubAPI {
            req.setValue("application/vnd.github+json", forHTTPHeaderField: "Accept")
            req.setValue("2022-11-28", forHTTPHeaderField: "X-GitHub-Api-Version")
        } else {
            req.setValue("application/json", forHTTPHeaderField: "Accept")
        }
        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await dataForCandidateURL(for: req, url: url, maxAttempts: maxAttempts)
        } catch {
            if Self.isCancellationError(error) { throw error }
            throw AppUpdateError.network(CoreL10n.f("无法连接更新服务器：%@", UpdateErrorGuide.formatRawError(error)))
        }
        if let http = response as? HTTPURLResponse, !(200...299).contains(http.statusCode) {
            throw AppUpdateError.network(CoreL10n.f("检查更新失败（HTTP %ld）。", http.statusCode))
        }
        return data
    }

    private func resolveCandidateFromManifest(
        url: URL,
        isGitHubAPI: Bool,
        currentVersion: String,
        locale: String,
        maxAttempts: Int = 3
    ) async throws -> ReleaseCandidate? {
        let data = try await fetchManifestData(
            url: url,
            isGitHubAPI: isGitHubAPI,
            currentVersion: currentVersion,
            maxAttempts: maxAttempts
        )
        return try Self.selectLatestReleaseCandidate(from: data, currentVersion: currentVersion, locale: locale)
    }

    public func checkForUpdate(
        currentVersion: String,
        locale: String = AppUpdateChecker.currentLocaleIdentifier()
    ) async throws -> AppReleaseInfo? {
        guard let githubURL = URL(string: "https://api.github.com/repos/\(repo)/releases?per_page=30") else {
            throw AppUpdateError.network(CoreL10n.t("更新源地址无效。"))
        }
        let mirrorURL = UpdateMirrorPolicy.mobileManifestURL(repo: repo, mirrorBase: mirrorBase)

        let candidate: ReleaseCandidate?
        switch sourceMode {
        case .mirror:
            guard let mirrorURL else {
                throw AppUpdateError.network(CoreL10n.t("未配置阿里云深圳镜像源。"))
            }
            candidate = try await resolveCandidateFromManifest(
                url: mirrorURL,
                isGitHubAPI: false,
                currentVersion: currentVersion,
                locale: locale,
                maxAttempts: 2
            )
        case .github:
            candidate = try await resolveCandidateFromManifest(
                url: githubURL,
                isGitHubAPI: true,
                currentVersion: currentVersion,
                locale: locale,
                maxAttempts: 3
            )
        case .auto:
            if let mirrorURL {
                do {
                    candidate = try await resolveCandidateFromManifest(
                        url: mirrorURL,
                        isGitHubAPI: false,
                        currentVersion: currentVersion,
                        locale: locale,
                        maxAttempts: 2
                    )
                } catch let mirrorErr {
                    if Self.isCancellationError(mirrorErr) { throw mirrorErr }
                    do {
                        candidate = try await resolveCandidateFromManifest(
                            url: githubURL,
                            isGitHubAPI: true,
                            currentVersion: currentVersion,
                            locale: locale,
                            maxAttempts: 3
                        )
                    } catch let ghErr {
                        if Self.isCancellationError(ghErr) { throw ghErr }
                        let mDetail = UpdateErrorGuide.formatRawError(mirrorErr)
                        let gDetail = UpdateErrorGuide.formatRawError(ghErr)
                        throw AppUpdateError.network("Mirror: \(mDetail) | GitHub: \(gDetail)")
                    }
                }
            } else {
                candidate = try await resolveCandidateFromManifest(
                    url: githubURL,
                    isGitHubAPI: true,
                    currentVersion: currentVersion,
                    locale: locale,
                    maxAttempts: 3
                )
            }
        }

        guard let candidate else {
            return nil
        }

        if let validSha = Self.normalizedValidSha256(candidate.info.sha256) {
            return AppReleaseInfo(
                version: candidate.info.version,
                tag: candidate.info.tag,
                ipaName: candidate.info.ipaName,
                ipaUrl: candidate.info.ipaUrl,
                releaseUrl: candidate.info.releaseUrl,
                size: candidate.info.size,
                sha256: validSha,
                releaseNotes: candidate.info.releaseNotes
            )
        }

        guard let sumsUrl = candidate.checksumSumsUrl else {
            throw AppUpdateError.checksumMismatch
        }
        let resolvedHash = try await fetchChecksum(
            url: sumsUrl,
            assetName: candidate.info.ipaName,
            currentVersion: currentVersion
        )
        return AppReleaseInfo(
            version: candidate.info.version,
            tag: candidate.info.tag,
            ipaName: candidate.info.ipaName,
            ipaUrl: candidate.info.ipaUrl,
            releaseUrl: candidate.info.releaseUrl,
            size: candidate.info.size,
            sha256: resolvedHash,
            releaseNotes: candidate.info.releaseNotes
        )
    }

    private func fetchChecksum(url: URL, assetName: String, currentVersion: String) async throws -> String {
        let candidates = UpdateMirrorPolicy.assetDownloadCandidates(
            for: url,
            mirrorBase: mirrorBase,
            mode: sourceMode
        )
        if candidates.isEmpty {
            throw AppUpdateError.network(CoreL10n.t("未配置阿里云深圳镜像源。"))
        }
        var lastError: Error = AppUpdateError.checksumMismatch
        var candidateErrors: [String] = []
        for (idx, candidateURL) in candidates.enumerated() {
            var req = URLRequest(url: candidateURL)
            req.timeoutInterval = 15
            req.setValue("DeskPeer-iOS/\(currentVersion)", forHTTPHeaderField: "User-Agent")
            let attempts = idx + 1 < candidates.count ? 2 : 3
            let label = UpdateMirrorPolicy.isMirrorURL(candidateURL, mirrorBase: mirrorBase) ? "Mirror" : "GitHub"
            do {
                let (data, response) = try await dataForCandidateURL(for: req, url: candidateURL, maxAttempts: attempts)
                if let http = response as? HTTPURLResponse, !(200...299).contains(http.statusCode) {
                    let err = AppUpdateError.network(CoreL10n.f("获取更新校验和失败（HTTP %ld）。", http.statusCode))
                    lastError = err
                    candidateErrors.append("\(label): \(UpdateErrorGuide.formatRawError(err))")
                    continue
                }
                guard let text = String(data: data, encoding: .utf8),
                      let parsed = Self.parseSha256Sums(text, assetName: assetName) else {
                    lastError = AppUpdateError.checksumMismatch
                    candidateErrors.append("\(label): checksum mismatch")
                    continue
                }
                return parsed
            } catch {
                if Self.isCancellationError(error) { throw error }
                let err = AppUpdateError.network(CoreL10n.f("获取更新校验和失败：%@", UpdateErrorGuide.formatRawError(error)))
                lastError = err
                candidateErrors.append("\(label): \(UpdateErrorGuide.formatRawError(error))")
            }
        }
        if candidateErrors.count > 1 {
            throw AppUpdateError.network(candidateErrors.joined(separator: " | "))
        }
        throw lastError
    }

    private struct GitHubRelease: Decodable {
        let tagName: String
        let name: String?
        let body: String?
        let htmlUrl: String?
        let draft: Bool?
        let prerelease: Bool?
        let assets: [GitHubAsset]?

        enum CodingKeys: String, CodingKey {
            case tagName = "tag_name"
            case name
            case body
            case htmlUrl = "html_url"
            case draft
            case prerelease
            case assets
        }
    }

    private struct GitHubAsset: Decodable {
        let name: String
        let browserDownloadUrl: String
        let size: Int64?
        let digest: String?

        enum CodingKeys: String, CodingKey {
            case name
            case browserDownloadUrl = "browser_download_url"
            case size
            case digest
        }
    }
}
