import Foundation

/// Bridges `URLSessionDataDelegate` into a chunked `AsyncThrowingStream<Data, Error>`
/// so downloads process kernel-sized `Data` chunks instead of awaiting one byte at a time.
private final class ChunkedURLStreamDelegate: NSObject, URLSessionDataDelegate, @unchecked Sendable {
    private let lock = NSLock()
    private let proxyCredential: URLCredential?
    private var responseContinuation: CheckedContinuation<URLResponse, Error>?
    private var streamContinuation: AsyncThrowingStream<Data, Error>.Continuation?
    private var finished = false
    private var bufferedChunks: [Data] = []
    private var terminalError: Error?

    init(proxyCredential: URLCredential? = nil) {
        self.proxyCredential = proxyCredential
        super.init()
    }

    func makeStream() -> AsyncThrowingStream<Data, Error> {
        AsyncThrowingStream { continuation in
            self.lock.lock()
            self.streamContinuation = continuation
            let pending = self.bufferedChunks
            self.bufferedChunks.removeAll()
            let done = self.finished
            let err = self.terminalError
            self.lock.unlock()

            for chunk in pending {
                continuation.yield(chunk)
            }
            if done {
                if let err {
                    continuation.finish(throwing: err)
                } else {
                    continuation.finish()
                }
            }
        }
    }

    func waitForResponse(task: URLSessionDataTask) async throws -> URLResponse {
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                self.lock.lock()
                if self.finished {
                    let err = self.terminalError ?? URLError(.unknown)
                    self.lock.unlock()
                    continuation.resume(throwing: err)
                    return
                }
                self.responseContinuation = continuation
                self.lock.unlock()
                task.resume()
            }
        } onCancel: {
            task.cancel()
        }
    }

    func urlSession(
        _ session: URLSession,
        didReceive challenge: URLAuthenticationChallenge,
        completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void
    ) {
        if let cred = proxyCredential, challenge.protectionSpace.isProxy(), challenge.previousFailureCount == 0 {
            completionHandler(.useCredential, cred)
            return
        }
        completionHandler(.performDefaultHandling, nil)
    }

    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        didReceive challenge: URLAuthenticationChallenge,
        completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void
    ) {
        if let cred = proxyCredential, challenge.protectionSpace.isProxy(), challenge.previousFailureCount == 0 {
            completionHandler(.useCredential, cred)
            return
        }
        completionHandler(.performDefaultHandling, nil)
    }

    func urlSession(
        _ session: URLSession,
        dataTask: URLSessionDataTask,
        didReceive response: URLResponse,
        completionHandler: @escaping (URLSession.ResponseDisposition) -> Void
    ) {
        lock.lock()
        let cont = responseContinuation
        responseContinuation = nil
        lock.unlock()
        cont?.resume(returning: response)
        completionHandler(.allow)
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        guard !data.isEmpty else { return }
        lock.lock()
        if let cont = streamContinuation {
            lock.unlock()
            cont.yield(data)
        } else {
            bufferedChunks.append(data)
            lock.unlock()
        }
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        lock.lock()
        finished = true
        terminalError = error
        let respCont = responseContinuation
        responseContinuation = nil
        let streamCont = streamContinuation
        streamContinuation = nil
        lock.unlock()

        if let respCont {
            respCont.resume(throwing: error ?? URLError(.badServerResponse))
        }
        if let streamCont {
            if let error {
                streamCont.finish(throwing: error)
            } else {
                streamCont.finish()
            }
        }
        session.finishTasksAndInvalidate()
    }
}

/// Thread-safe state box coordinating parallel Range workers for a single IPA download.
private final class ParallelIpaDownloadState: @unchecked Sendable {
    private let lock = NSLock()
    let totalSize: Int64
    let rawURL: URL
    let partURL: URL
    let metaURL: URL
    let expectedSha256: String
    let etag: String?
    let lastModified: String?
    let retriesAllowed: Int
    let totalRecoveryCap: Int

    private var completed: [AppUpdateChecker.ByteRange]
    private var queue: [AppUpdateChecker.ByteRange]
    private var resolvedURL: URL
    private var totalRecoveries: Int = 0
    private var initial200Active: Bool
    private var fallbackSingle: Bool = false
    private var purged: Bool = false
    private var aborted: Bool = false
    private var firstError: Error?
    private var lastBucket: Int = -1
    private var activeTasks: [Int: URLSessionTask] = [:]
    private var handle: FileHandle

    init(
        totalSize: Int64,
        rawURL: URL,
        resolvedURL: URL,
        partURL: URL,
        metaURL: URL,
        expectedSha256: String,
        etag: String?,
        lastModified: String?,
        initialCompleted: [AppUpdateChecker.ByteRange],
        queue: [AppUpdateChecker.ByteRange],
        initial200Active: Bool,
        retriesAllowed: Int,
        totalRecoveryCap: Int,
        handle: FileHandle
    ) {
        self.totalSize = totalSize
        self.rawURL = rawURL
        self.resolvedURL = resolvedURL
        self.partURL = partURL
        self.metaURL = metaURL
        self.expectedSha256 = expectedSha256
        self.etag = etag
        self.lastModified = lastModified
        self.completed = initialCompleted
        self.queue = queue
        self.initial200Active = initial200Active
        self.retriesAllowed = retriesAllowed
        self.totalRecoveryCap = totalRecoveryCap
        self.handle = handle
    }

    func registerTask(_ task: URLSessionTask) {
        lock.lock()
        let shouldCancel = aborted
        if !shouldCancel {
            activeTasks[task.taskIdentifier] = task
        }
        lock.unlock()
        if shouldCancel {
            task.cancel()
        }
    }

    func unregisterTask(_ task: URLSessionTask) {
        lock.lock()
        activeTasks.removeValue(forKey: task.taskIdentifier)
        lock.unlock()
    }

    func cancelAllTasks() {
        lock.lock()
        aborted = true
        let tasks = Array(activeTasks.values)
        activeTasks.removeAll()
        lock.unlock()
        for t in tasks {
            t.cancel()
        }
    }

    func isAborted() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        return aborted
    }

    func recordError(_ err: Error) {
        lock.lock()
        if firstError == nil {
            firstError = err
        }
        aborted = true
        let tasks = Array(activeTasks.values)
        activeTasks.removeAll()
        lock.unlock()
        for t in tasks {
            t.cancel()
        }
    }

    func storedError() -> Error? {
        lock.lock()
        defer { lock.unlock() }
        return firstError
    }

    func markPurged() {
        lock.lock()
        purged = true
        lock.unlock()
    }

    func setInitial200Inactive() {
        lock.lock()
        initial200Active = false
        lock.unlock()
    }

    func isFallbackSingle() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        return fallbackSingle
    }

    func tryActivateFallbackSingle() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        if initial200Active {
            fallbackSingle = true
            queue.removeAll()
            return true
        }
        return false
    }

    func popChunk() -> AppUpdateChecker.ByteRange? {
        lock.lock()
        defer { lock.unlock() }
        guard !aborted, !fallbackSingle, !queue.isEmpty else { return nil }
        return queue.removeFirst()
    }

    func popAdjacentChunk(startingAt offset: Int64) -> AppUpdateChecker.ByteRange? {
        lock.lock()
        defer { lock.unlock() }
        guard !aborted, let first = queue.first, first.s == offset else { return nil }
        return queue.removeFirst()
    }

    func requeueFront(_ range: AppUpdateChecker.ByteRange) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        guard retriesAllowed > 0, totalRecoveries < totalRecoveryCap else { return false }
        totalRecoveries += 1
        queue.insert(range, at: 0)
        return true
    }

    func consumeTotalRecovery() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        guard retriesAllowed > 0, totalRecoveries < totalRecoveryCap else { return false }
        totalRecoveries += 1
        return true
    }

    func currentResolvedURL() -> URL {
        lock.lock()
        defer { lock.unlock() }
        return resolvedURL
    }

    func setResolvedURL(_ url: URL) {
        lock.lock()
        resolvedURL = url
        lock.unlock()
    }

    func resetResolvedURL() {
        lock.lock()
        resolvedURL = rawURL
        lock.unlock()
    }

    func writeChunk(_ data: Data, at offset: Int64, onProgress: @Sendable (Double) -> Void) throws {
        guard !data.isEmpty else { return }
        let progressToEmit: Double?
        lock.lock()
        do {
            try handle.seek(toOffset: UInt64(offset))
            try handle.write(contentsOf: data)
        } catch {
            lock.unlock()
            throw error
        }
        let end = offset + Int64(data.count) - 1
        completed = AppUpdateChecker.normalizeRanges(completed + [AppUpdateChecker.ByteRange(s: offset, e: end)], totalSize: totalSize)
        let done = AppUpdateChecker.completedBytes(completed)
        let progress = min(1.0, max(0.0, Double(done) / Double(totalSize)))
        let bucket = Int(progress * 100.0)
        if bucket != lastBucket {
            lastBucket = bucket
            progressToEmit = progress
        } else {
            progressToEmit = nil
        }
        lock.unlock()

        if let progressToEmit {
            onProgress(progressToEmit)
        }
    }

    func persistMeta(synchronize: Bool) {
        lock.lock()
        let isPurged = purged
        if synchronize {
            try? handle.synchronize()
        }
        let snapshot = completed
        lock.unlock()
        guard !isPurged else { return }
        let meta = AppUpdateChecker.PartMeta(
            url: rawURL.absoluteString,
            sha256: expectedSha256,
            totalSize: totalSize,
            etag: etag,
            lastModified: lastModified,
            segmented: true,
            completedRanges: snapshot
        )
        if let data = try? JSONEncoder().encode(meta) {
            try? data.write(to: metaURL, options: .atomic)
        }
    }

    func completedTotalBytes() -> Int64 {
        lock.lock()
        defer { lock.unlock() }
        return AppUpdateChecker.completedBytes(completed)
    }

    func closeHandle() {
        lock.lock()
        try? handle.synchronize()
        try? handle.close()
        lock.unlock()
    }
}

extension AppUpdateChecker {
    public struct ByteRange: Codable, Equatable, Sendable {
        public let s: Int64
        public let e: Int64

        public init(s: Int64, e: Int64) {
            self.s = s
            self.e = e
        }
    }

    public struct PartMeta: Codable, Equatable, Sendable {
        public let url: String
        public let sha256: String?
        public let totalSize: Int64
        public let etag: String?
        public let lastModified: String?
        public let segmented: Bool?
        public let completedRanges: [ByteRange]?

        public init(
            url: String,
            sha256: String?,
            totalSize: Int64,
            etag: String? = nil,
            lastModified: String? = nil,
            segmented: Bool? = nil,
            completedRanges: [ByteRange]? = nil
        ) {
            self.url = url
            self.sha256 = sha256
            self.totalSize = totalSize
            self.etag = etag
            self.lastModified = lastModified
            self.segmented = segmented
            self.completedRanges = completedRanges
        }
    }

    public static let defaultDownloadConcurrency: Int = 4
    public static let defaultParallelThresholdBytes: Int64 = 2 * 1024 * 1024 // 2 MiB
    public static let defaultParallelChunkSizeBytes: Int64 = 2 * 1024 * 1024 // 2 MiB
    private static let minParallelChunkSizeBytes: Int64 = 32 * 1024
    private static let retryProgressResetBytes: Int64 = 64 * 1024
    private static let maxTotalRecoveries: Int = 24
    private static let requestTimeoutSeconds: TimeInterval = 20

    public static func isSafeUpdateFileName(_ name: String) -> Bool {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, trimmed == name else { return false }
        guard name != ".", name != ".." else { return false }
        if name.contains("/") || name.contains("\\") || name.contains("..") || name.contains("\0") {
            return false
        }
        return true
    }

    public static func resolveSafeUpdateFileURL(in updatesDir: URL, fileName: String) -> URL? {
        guard isSafeUpdateFileName(fileName) else { return nil }
        let base = updatesDir.standardizedFileURL.resolvingSymlinksInPath()
        let candidate = base.appendingPathComponent(fileName, isDirectory: false).standardizedFileURL
        guard candidate.deletingLastPathComponent() == base,
              candidate.lastPathComponent == fileName else {
            return nil
        }
        return candidate
    }

    public static func defaultUpdatesDirectory() throws -> URL {
        let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? FileManager.default.temporaryDirectory
        var dir = base.appendingPathComponent("deskpeer-updates", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? dir.setResourceValues(values)
        return dir
    }

    public static func isStrongETag(_ etag: String?) -> Bool {
        guard let trimmed = etag?.trimmingCharacters(in: .whitespacesAndNewlines),
              trimmed.count >= 2 else {
            return false
        }
        if trimmed.hasPrefix("W/") || trimmed.hasPrefix("w/") {
            return false
        }
        return trimmed.hasPrefix("\"") && trimmed.hasSuffix("\"")
    }

    static func strongETagsConflict(_ cached: String?, _ resp: String?) -> Bool {
        guard isStrongETag(cached), isStrongETag(resp),
              let c = cached?.trimmingCharacters(in: .whitespacesAndNewlines),
              let r = resp?.trimmingCharacters(in: .whitespacesAndNewlines) else {
            return false
        }
        return c != r
    }

    static func trimmedNonEmpty(_ value: String?) -> String? {
        guard let trimmed = value?.trimmingCharacters(in: .whitespacesAndNewlines),
              !trimmed.isEmpty else {
            return nil
        }
        return trimmed
    }

    static func isCancellationError(_ error: Error) -> Bool {
        if Task.isCancelled || error is CancellationError {
            return true
        }
        if let urlErr = error as? URLError, urlErr.code == .cancelled {
            return true
        }
        let nsErr = error as NSError
        return nsErr.domain == NSURLErrorDomain && nsErr.code == NSURLErrorCancelled
    }

    public static func parseContentRange(_ header: String?) -> (start: Int64, end: Int64, total: Int64)? {
        guard let raw = header?.trimmingCharacters(in: .whitespacesAndNewlines),
              raw.count > 6,
              raw.prefix(6).lowercased() == "bytes " else {
            return nil
        }
        let spec = String(raw.dropFirst(6)).trimmingCharacters(in: .whitespacesAndNewlines)
        let slashParts = spec.split(separator: "/", maxSplits: 1, omittingEmptySubsequences: false)
        guard slashParts.count == 2 else { return nil }
        let rangePart = String(slashParts[0]).trimmingCharacters(in: .whitespacesAndNewlines)
        let totalPart = String(slashParts[1]).trimmingCharacters(in: .whitespacesAndNewlines)

        let total: Int64
        if totalPart == "*" {
            total = -1
        } else if let parsedTotal = Int64(totalPart), parsedTotal >= 0 {
            total = parsedTotal
        } else {
            return nil
        }

        if rangePart == "*" {
            guard total >= 0 else { return nil }
            return (-1, -1, total)
        }
        let dashParts = rangePart.split(separator: "-", maxSplits: 1, omittingEmptySubsequences: false)
        guard dashParts.count == 2,
              let start = Int64(String(dashParts[0]).trimmingCharacters(in: .whitespacesAndNewlines)),
              let end = Int64(String(dashParts[1]).trimmingCharacters(in: .whitespacesAndNewlines)),
              start >= 0,
              end >= start,
              end < Int64.max else {
            return nil
        }
        if total >= 0 && (total == 0 || end >= total) {
            return nil
        }
        return (start, end, total)
    }

    static func normalizeRanges(_ ranges: [ByteRange], totalSize: Int64) -> [ByteRange] {
        guard !ranges.isEmpty, totalSize > 0 else { return [] }
        let sorted = ranges.compactMap { r -> ByteRange? in
            guard r.s >= 0, r.e >= r.s, r.s < totalSize else { return nil }
            return ByteRange(s: r.s, e: min(r.e, totalSize - 1))
        }.sorted { lhs, rhs in
            if lhs.s != rhs.s { return lhs.s < rhs.s }
            return lhs.e < rhs.e
        }
        guard !sorted.isEmpty else { return [] }
        var merged: [ByteRange] = []
        merged.reserveCapacity(sorted.count)
        var cur = sorted[0]
        for next in sorted.dropFirst() {
            if next.s <= cur.e + 1 {
                cur = ByteRange(s: cur.s, e: max(cur.e, next.e))
            } else {
                merged.append(cur)
                cur = next
            }
        }
        merged.append(cur)
        return merged
    }

    static func completedBytes(_ normalized: [ByteRange]) -> Int64 {
        normalized.reduce(Int64(0)) { $0 + ($1.e - $1.s + 1) }
    }

    static func missingRanges(_ normalized: [ByteRange], totalSize: Int64) -> [ByteRange] {
        guard totalSize > 0 else { return [] }
        var out: [ByteRange] = []
        var cursor: Int64 = 0
        for r in normalized {
            if r.s > cursor {
                out.append(ByteRange(s: cursor, e: r.s - 1))
            }
            if r.e + 1 > cursor {
                cursor = r.e + 1
            }
        }
        if cursor < totalSize {
            out.append(ByteRange(s: cursor, e: totalSize - 1))
        }
        return out
    }

    private static func planChunks(_ missing: [ByteRange], chunkSize: Int64) -> [ByteRange] {
        let step = max(chunkSize, minParallelChunkSizeBytes)
        var out: [ByteRange] = []
        for gap in missing {
            var pos = gap.s
            while pos <= gap.e {
                let end = min(gap.e, pos + step - 1)
                out.append(ByteRange(s: pos, e: end))
                pos = end + 1
            }
        }
        return out
    }

    private static func supportsByteRanges(_ http: HTTPURLResponse) -> Bool {
        if http.statusCode == 206 { return true }
        return http.value(forHTTPHeaderField: "Accept-Ranges")?.lowercased().contains("bytes") == true
    }

    private func openChunkedStream(
        for request: URLRequest
    ) async throws -> (AsyncThrowingStream<Data, Error>, URLResponse, URLSessionDataTask, URLSession) {
        let cfg = (urlSession.configuration.copy() as? URLSessionConfiguration) ?? .ephemeral
        cfg.timeoutIntervalForRequest = max(Self.requestTimeoutSeconds, request.timeoutInterval)
        cfg.httpMaximumConnectionsPerHost = max(cfg.httpMaximumConnectionsPerHost, 6)
        let delegate = ChunkedURLStreamDelegate(proxyCredential: proxyCredential)
        let streamSession = URLSession(configuration: cfg, delegate: delegate, delegateQueue: nil)
        let stream = delegate.makeStream()
        let task = streamSession.dataTask(with: request)
        do {
            let response = try await delegate.waitForResponse(task: task)
            return (stream, response, task, streamSession)
        } catch {
            task.cancel()
            streamSession.invalidateAndCancel()
            throw error
        }
    }

    public func downloadIpa(
        _ release: AppReleaseInfo,
        updatesDirectory: URL? = nil,
        maxAutoRetries: Int = 5,
        retryBackoffMs: [UInt64] = [300, 800, 1500, 3000, 5000],
        maxBytes: Int64 = AppUpdateChecker.defaultMaxUpdateBytes,
        concurrency: Int = AppUpdateChecker.defaultDownloadConcurrency,
        parallelThresholdBytes: Int64 = AppUpdateChecker.defaultParallelThresholdBytes,
        chunkSizeBytes: Int64 = AppUpdateChecker.defaultParallelChunkSizeBytes,
        onProgress: @escaping @Sendable (Double) -> Void
    ) async throws -> URL {
        let canonicalIpaURL = UpdateMirrorPolicy.canonicalizeReleaseURL(release.ipaUrl, tagName: release.tag)
        let candidates = UpdateMirrorPolicy.assetDownloadCandidates(
            for: canonicalIpaURL,
            mirrorBase: mirrorBase,
            mode: sourceMode
        )
        if candidates.isEmpty {
            throw AppUpdateError.downloadFailed(CoreL10n.t("未配置阿里云深圳镜像源。"))
        }
        var lastError: Error = AppUpdateError.downloadFailed(CoreL10n.t("下载安装包失败。"))
        var candidateErrors: [String] = []
        for (idx, candidateURL) in candidates.enumerated() {
            let hasFallback = idx + 1 < candidates.count
            if idx > 0 {
                onProgress(0.0)
            }
            let candidateRelease = AppReleaseInfo(
                version: release.version,
                tag: release.tag,
                ipaName: release.ipaName,
                ipaUrl: candidateURL,
                releaseUrl: release.releaseUrl,
                size: release.size,
                sha256: release.sha256,
                releaseNotes: release.releaseNotes
            )
            let isMirror = UpdateMirrorPolicy.isMirrorURL(candidateURL, mirrorBase: mirrorBase)
            let label = isMirror ? "Mirror" : "GitHub"
            let runners: [AppUpdateChecker]
            if isMirror, let directSession = mirrorURLSession {
                runners = [self.withSession(directSession, proxyCredential: nil), self]
            } else {
                runners = [self]
            }
            var candidateErr: Error?
            for (rIdx, runner) in runners.enumerated() {
                let runnerRetries = (hasFallback || rIdx + 1 < runners.count) ? min(maxAutoRetries, 1) : maxAutoRetries
                do {
                    return try await runner.downloadIpaSingleURL(
                        candidateRelease,
                        updatesDirectory: updatesDirectory,
                        maxAutoRetries: runnerRetries,
                        retryBackoffMs: retryBackoffMs,
                        maxBytes: maxBytes,
                        concurrency: concurrency,
                        parallelThresholdBytes: parallelThresholdBytes,
                        chunkSizeBytes: chunkSizeBytes,
                        onProgress: onProgress
                    )
                } catch {
                    if Self.isCancellationError(error) {
                        throw error
                    }
                    candidateErr = error
                }
            }
            if let err = candidateErr {
                lastError = err
                candidateErrors.append("\(label): \(UpdateErrorGuide.formatRawError(err))")
                if !hasFallback {
                    if candidateErrors.count > 1 {
                        throw AppUpdateError.downloadFailed(candidateErrors.joined(separator: " | "))
                    }
                    throw err
                }
            }
        }
        if candidateErrors.count > 1 {
            throw AppUpdateError.downloadFailed(candidateErrors.joined(separator: " | "))
        }
        throw lastError
    }

    private func downloadIpaSingleURL(
        _ release: AppReleaseInfo,
        updatesDirectory: URL?,
        maxAutoRetries: Int,
        retryBackoffMs: [UInt64],
        maxBytes: Int64,
        concurrency: Int,
        parallelThresholdBytes: Int64,
        chunkSizeBytes: Int64,
        onProgress: @escaping @Sendable (Double) -> Void
    ) async throws -> URL {
        // Fail closed: never download or accept an IPA without a valid 64-hex SHA-256 checksum.
        guard let expectedSha256 = Self.normalizedValidSha256(release.sha256) else {
            throw AppUpdateError.checksumMismatch
        }
        let hardCap = max(Int64(1), min(maxBytes, Self.defaultMaxUpdateBytes))
        if release.size > hardCap {
            throw AppUpdateError.downloadFailed(CoreL10n.t("安装包体积超过允许上限。"))
        }

        var updatesDir: URL
        if let updatesDirectory {
            updatesDir = updatesDirectory
            try FileManager.default.createDirectory(at: updatesDir, withIntermediateDirectories: true)
            var values = URLResourceValues()
            values.isExcludedFromBackup = true
            try? updatesDir.setResourceValues(values)
        } else {
            updatesDir = try Self.defaultUpdatesDirectory()
        }

        guard let targetURL = Self.resolveSafeUpdateFileURL(in: updatesDir, fileName: release.ipaName),
              let partURL = Self.resolveSafeUpdateFileURL(in: updatesDir, fileName: "\(release.ipaName).part"),
              let metaURL = Self.resolveSafeUpdateFileURL(in: updatesDir, fileName: "\(release.ipaName).part.meta") else {
            throw AppUpdateError.downloadFailed(CoreL10n.t("安装包文件名无效。"))
        }

        let clearPartAndMeta: @Sendable () -> Void = {
            try? FileManager.default.removeItem(at: partURL)
            try? FileManager.default.removeItem(at: metaURL)
        }

        func readPartMeta() -> PartMeta? {
            guard let data = try? Data(contentsOf: metaURL) else { return nil }
            return try? JSONDecoder().decode(PartMeta.self, from: data)
        }

        func writePartMeta(_ meta: PartMeta) {
            if let data = try? JSONEncoder().encode(meta) {
                try? data.write(to: metaURL, options: .atomic)
            }
        }

        func inspectExistingBytes() -> (Int64, PartMeta?) {
            guard let meta = readPartMeta(),
                  meta.url == release.ipaUrl.absoluteString,
                  Self.normalizedValidSha256(meta.sha256) == expectedSha256,
                  let attrs = try? FileManager.default.attributesOfItem(atPath: partURL.path),
                  (attrs[.type] as? FileAttributeType) == .typeRegular,
                  let size = (attrs[.size] as? NSNumber)?.int64Value,
                  size > 0,
                  size <= hardCap else {
                clearPartAndMeta()
                return (0, nil)
            }
            let limit = release.size > 0 ? release.size : meta.totalSize
            if meta.segmented == true {
                guard limit > 0, limit <= hardCap, size == limit else {
                    clearPartAndMeta()
                    return (0, nil)
                }
                let normalized = Self.normalizeRanges(meta.completedRanges ?? [], totalSize: limit)
                let done = Self.completedBytes(normalized)
                guard done > 0 else {
                    clearPartAndMeta()
                    return (0, nil)
                }
                let updated = PartMeta(
                    url: meta.url,
                    sha256: meta.sha256,
                    totalSize: limit,
                    etag: meta.etag,
                    lastModified: meta.lastModified,
                    segmented: true,
                    completedRanges: normalized
                )
                return (done, updated)
            }
            if limit > hardCap || (limit > 0 && size > limit) {
                clearPartAndMeta()
                return (0, nil)
            }
            return (size, meta)
        }

        func finalizeVerifiedPart() throws -> URL {
            let valid = try BackgroundIpaDownloader.verifyFileSha256(at: partURL, expected: expectedSha256)
            if !valid {
                clearPartAndMeta()
                throw AppUpdateError.checksumMismatch
            }
            try? FileManager.default.removeItem(at: targetURL)
            try FileManager.default.moveItem(at: partURL, to: targetURL)
            clearPartAndMeta()
            onProgress(1.0)
            return targetURL
        }

        if FileManager.default.fileExists(atPath: targetURL.path) {
            if (try? BackgroundIpaDownloader.verifyFileSha256(at: targetURL, expected: expectedSha256)) == true {
                clearPartAndMeta()
                onProgress(1.0)
                return targetURL
            }
            try? FileManager.default.removeItem(at: targetURL)
        }

        let effectiveConcurrency = max(1, min(concurrency, 8))
        let effectiveChunkSize = max(chunkSizeBytes, Self.minParallelChunkSizeBytes)
        let retriesAllowed = max(0, maxAutoRetries)
        let totalRecoveryCap = retriesAllowed > 0 ? max(retriesAllowed, Self.maxTotalRecoveries) : 0

        var (existingBytes, meta) = inspectExistingBytes()
        let knownTotal = release.size > 0 ? release.size : (meta?.totalSize ?? 0)
        if existingBytes > 0 && knownTotal > 0 && existingBytes == knownTotal {
            let valid = (try? BackgroundIpaDownloader.verifyFileSha256(at: partURL, expected: expectedSha256)) ?? false
            if valid {
                try? FileManager.default.removeItem(at: targetURL)
                try FileManager.default.moveItem(at: partURL, to: targetURL)
                clearPartAndMeta()
                onProgress(1.0)
                return targetURL
            }
            clearPartAndMeta()
            existingBytes = 0
            meta = nil
        }

        // Resume previously segmented parallel download if present.
        if let segMeta = meta, segMeta.segmented == true, knownTotal > 0 {
            let resumed = try await resumeSegmentedDownload(
                release: release,
                expectedSha256: expectedSha256,
                partURL: partURL,
                metaURL: metaURL,
                meta: segMeta,
                totalSize: knownTotal,
                concurrency: effectiveConcurrency,
                chunkSize: effectiveChunkSize,
                retriesAllowed: retriesAllowed,
                totalRecoveryCap: totalRecoveryCap,
                retryBackoffMs: retryBackoffMs,
                clearPartAndMeta: clearPartAndMeta,
                onProgress: onProgress
            )
            if resumed {
                return try finalizeVerifiedPart()
            }
            existingBytes = 0
            meta = nil
        }

        var consecutiveFailures = 0
        var totalRecoveries = 0
        var fallbacks = 0
        var subRangeChunks = 0

        while true {
            do {
                try Task.checkCancellation()
            } catch {
                clearPartAndMeta()
                throw CancellationError()
            }

            var req = URLRequest(url: release.ipaUrl)
            req.timeoutInterval = Self.requestTimeoutSeconds
            req.setValue("DeskPeer-iOS/\(release.version)", forHTTPHeaderField: "User-Agent")
            req.setValue("identity", forHTTPHeaderField: "Accept-Encoding")
            if existingBytes > 0 {
                req.setValue("bytes=\(existingBytes)-", forHTTPHeaderField: "Range")
                if let etag = Self.trimmedNonEmpty(meta?.etag), Self.isStrongETag(etag) {
                    req.setValue(etag, forHTTPHeaderField: "If-Range")
                } else if let lastMod = Self.trimmedNonEmpty(meta?.lastModified) {
                    req.setValue(lastMod, forHTTPHeaderField: "If-Range")
                }
            }

            let bytesBeforeCall = existingBytes
            do {
                let (chunkStream, response, streamTask, streamSession) = try await openChunkedStream(for: req)
                guard let http = response as? HTTPURLResponse else {
                    streamTask.cancel()
                    streamSession.invalidateAndCancel()
                    throw AppUpdateError.downloadFailed(CoreL10n.t("下载安装包失败：无效响应。"))
                }

                var append = false
                var initialBytes: Int64 = 0
                var expectedBytes: Int64 = 0
                var rangeEnd: Int64 = -1

                switch http.statusCode {
                case 206:
                    let respETag = Self.trimmedNonEmpty(http.value(forHTTPHeaderField: "ETag"))
                    let parsed = Self.parseContentRange(http.value(forHTTPHeaderField: "Content-Range"))
                    var computedExpected: Int64 = 0
                    var overflowed = false
                    if let parsed {
                        if parsed.total > 0 {
                            computedExpected = parsed.total
                        } else if response.expectedContentLength > 0 {
                            let (sum, ovf) = existingBytes.addingReportingOverflow(response.expectedContentLength)
                            overflowed = ovf
                            computedExpected = sum
                        } else if release.size > 0 {
                            computedExpected = release.size
                        } else {
                            computedExpected = meta?.totalSize ?? 0
                        }
                    }

                    let invalid206: Bool = {
                        guard existingBytes > 0, let parsed, parsed.start == existingBytes else { return true }
                        if overflowed || Self.strongETagsConflict(meta?.etag, respETag) { return true }
                        if release.size > 0 && computedExpected > 0 && computedExpected != release.size { return true }
                        if let cachedTotal = meta?.totalSize, cachedTotal > 0, computedExpected > 0, computedExpected != cachedTotal { return true }
                        if computedExpected > 0 && parsed.end >= computedExpected { return true }
                        return false
                    }()

                    if invalid206 {
                        streamTask.cancel()
                        streamSession.invalidateAndCancel()
                        clearPartAndMeta()
                        existingBytes = 0
                        meta = nil
                        if fallbacks < 1 {
                            fallbacks += 1
                            continue
                        }
                        throw AppUpdateError.downloadFailed(CoreL10n.t("下载安装包失败（HTTP 206 Range 校验失败）。"))
                    }
                    guard let parsed else {
                        streamTask.cancel()
                        streamSession.invalidateAndCancel()
                        throw AppUpdateError.downloadFailed(CoreL10n.t("下载安装包失败（HTTP 206 Range 校验失败）。"))
                    }
                    if computedExpected > hardCap || parsed.end >= hardCap {
                        streamTask.cancel()
                        streamSession.invalidateAndCancel()
                        clearPartAndMeta()
                        throw AppUpdateError.downloadFailed(CoreL10n.t("安装包体积超过允许上限。"))
                    }

                    let newMeta = PartMeta(
                        url: release.ipaUrl.absoluteString,
                        sha256: expectedSha256,
                        totalSize: computedExpected,
                        etag: respETag ?? meta?.etag,
                        lastModified: Self.trimmedNonEmpty(http.value(forHTTPHeaderField: "Last-Modified")) ?? meta?.lastModified
                    )
                    if effectiveConcurrency > 1,
                       computedExpected >= parallelThresholdBytes,
                       computedExpected - existingBytes > effectiveChunkSize {
                        try await runParallelDownload(
                            release: release,
                            expectedSha256: expectedSha256,
                            resolvedURL: response.url ?? release.ipaUrl,
                            partURL: partURL,
                            metaURL: metaURL,
                            meta: newMeta,
                            totalSize: computedExpected,
                            initialCompleted: [ByteRange(s: 0, e: existingBytes - 1)],
                            initialStream: chunkStream,
                            initialTask: streamTask,
                            initialSession: streamSession,
                            initialStatusCode: 206,
                            initialStart: existingBytes,
                            initialEnd: parsed.end,
                            truncateFresh: false,
                            concurrency: effectiveConcurrency,
                            chunkSize: effectiveChunkSize,
                            retriesAllowed: retriesAllowed,
                            totalRecoveryCap: totalRecoveryCap,
                            retryBackoffMs: retryBackoffMs,
                            clearPartAndMeta: clearPartAndMeta,
                            onProgress: onProgress
                        )
                        return try finalizeVerifiedPart()
                    }

                    append = true
                    initialBytes = existingBytes
                    expectedBytes = computedExpected
                    rangeEnd = parsed.end
                    writePartMeta(newMeta)
                    meta = newMeta

                case 200:
                    let total = response.expectedContentLength > 0 ? response.expectedContentLength : release.size
                    if total > hardCap {
                        streamTask.cancel()
                        streamSession.invalidateAndCancel()
                        clearPartAndMeta()
                        throw AppUpdateError.downloadFailed(CoreL10n.t("安装包体积超过允许上限。"))
                    }
                    clearPartAndMeta()
                    existingBytes = 0
                    let newMeta = PartMeta(
                        url: release.ipaUrl.absoluteString,
                        sha256: expectedSha256,
                        totalSize: total,
                        etag: Self.trimmedNonEmpty(http.value(forHTTPHeaderField: "ETag")),
                        lastModified: Self.trimmedNonEmpty(http.value(forHTTPHeaderField: "Last-Modified"))
                    )
                    if effectiveConcurrency > 1,
                       total >= parallelThresholdBytes,
                       Self.supportsByteRanges(http) {
                        try await runParallelDownload(
                            release: release,
                            expectedSha256: expectedSha256,
                            resolvedURL: response.url ?? release.ipaUrl,
                            partURL: partURL,
                            metaURL: metaURL,
                            meta: newMeta,
                            totalSize: total,
                            initialCompleted: [],
                            initialStream: chunkStream,
                            initialTask: streamTask,
                            initialSession: streamSession,
                            initialStatusCode: 200,
                            initialStart: 0,
                            initialEnd: total - 1,
                            truncateFresh: true,
                            concurrency: effectiveConcurrency,
                            chunkSize: effectiveChunkSize,
                            retriesAllowed: retriesAllowed,
                            totalRecoveryCap: totalRecoveryCap,
                            retryBackoffMs: retryBackoffMs,
                            clearPartAndMeta: clearPartAndMeta,
                            onProgress: onProgress
                        )
                        return try finalizeVerifiedPart()
                    }

                    append = false
                    initialBytes = 0
                    expectedBytes = total
                    rangeEnd = -1
                    writePartMeta(newMeta)
                    meta = newMeta

                case 416:
                    streamTask.cancel()
                    streamSession.invalidateAndCancel()
                    let parsed = Self.parseContentRange(http.value(forHTTPHeaderField: "Content-Range"))
                    if let parsed,
                       parsed.start == -1,
                       parsed.total > 0,
                       existingBytes == parsed.total,
                       (release.size <= 0 || parsed.total == release.size),
                       parsed.total <= hardCap {
                        let valid = (try? BackgroundIpaDownloader.verifyFileSha256(at: partURL, expected: expectedSha256)) ?? false
                        if valid {
                            try? FileManager.default.removeItem(at: targetURL)
                            try FileManager.default.moveItem(at: partURL, to: targetURL)
                            clearPartAndMeta()
                            onProgress(1.0)
                            return targetURL
                        }
                        clearPartAndMeta()
                        existingBytes = 0
                        meta = nil
                        if fallbacks < 1 {
                            fallbacks += 1
                            continue
                        }
                        throw AppUpdateError.checksumMismatch
                    }
                    clearPartAndMeta()
                    existingBytes = 0
                    meta = nil
                    if fallbacks < 1 {
                        fallbacks += 1
                        continue
                    }
                    throw AppUpdateError.downloadFailed(CoreL10n.t("下载安装包失败（HTTP 416）。"))

                case 404, 410:
                    streamTask.cancel()
                    streamSession.invalidateAndCancel()
                    clearPartAndMeta()
                    throw AppUpdateError.downloadFailed(CoreL10n.f("下载安装包失败（HTTP %ld）。", http.statusCode))

                case 408, 429, 500...599:
                    streamTask.cancel()
                    streamSession.invalidateAndCancel()
                    throw NSError(domain: NSURLErrorDomain, code: NSURLErrorBadServerResponse, userInfo: [
                        NSLocalizedDescriptionKey: "HTTP \(http.statusCode)"
                    ])

                default:
                    streamTask.cancel()
                    streamSession.invalidateAndCancel()
                    throw AppUpdateError.downloadFailed(CoreL10n.f("下载安装包失败（HTTP %ld）。", http.statusCode))
                }

                let handle: FileHandle
                if append {
                    guard let attrs = try? FileManager.default.attributesOfItem(atPath: partURL.path),
                          (attrs[.type] as? FileAttributeType) == .typeRegular,
                          let currentSize = (attrs[.size] as? NSNumber)?.int64Value,
                          currentSize >= initialBytes else {
                        streamTask.cancel()
                        streamSession.invalidateAndCancel()
                        clearPartAndMeta()
                        existingBytes = 0
                        meta = nil
                        throw URLError(.cannotOpenFile)
                    }
                    handle = try FileHandle(forWritingTo: partURL)
                    if currentSize > initialBytes {
                        try handle.truncate(atOffset: UInt64(initialBytes))
                    }
                    try handle.seek(toOffset: UInt64(initialBytes))
                } else {
                    FileManager.default.createFile(atPath: partURL.path, contents: nil)
                    handle = try FileHandle(forWritingTo: partURL)
                    try handle.truncate(atOffset: 0)
                    try handle.seek(toOffset: 0)
                }

                var received = initialBytes
                var lastBucket = -1
                var handleClosed = false
                defer {
                    if !handleClosed {
                        try? handle.close()
                    }
                }
                if append && expectedBytes > 0 {
                    let initialProgress = min(1.0, max(0.0, Double(received) / Double(expectedBytes)))
                    lastBucket = Int(initialProgress * 100.0)
                    onProgress(initialProgress)
                }

                var streamLimit = expectedBytes > 0 ? min(expectedBytes, hardCap) : hardCap
                if rangeEnd >= 0 && rangeEnd + 1 < streamLimit {
                    streamLimit = rangeEnd + 1
                }

                // Stream whole kernel-sized Data chunks (zero per-byte async overhead!).
                do {
                    try await withTaskCancellationHandler {
                        for try await chunk in chunkStream {
                            try Task.checkCancellation()
                            if chunk.isEmpty { continue }
                            if received + Int64(chunk.count) > streamLimit {
                                streamTask.cancel()
                                streamSession.invalidateAndCancel()
                                try? handle.close()
                                handleClosed = true
                                clearPartAndMeta()
                                throw AppUpdateError.downloadFailed(CoreL10n.t("下载安装包超过允许的大小上限。"))
                            }
                            try handle.write(contentsOf: chunk)
                            received += Int64(chunk.count)
                            if expectedBytes > 0 {
                                let progress = min(1.0, max(0.0, Double(received) / Double(expectedBytes)))
                                let bucket = Int(progress * 100.0)
                                if bucket != lastBucket {
                                    lastBucket = bucket
                                    onProgress(progress)
                                }
                            }
                        }
                    } onCancel: {
                        streamTask.cancel()
                        streamSession.invalidateAndCancel()
                    }
                } catch {
                    streamTask.cancel()
                    streamSession.invalidateAndCancel()
                    if !Self.isCancellationError(error), !(error is AppUpdateError) {
                        try? handle.synchronize()
                    }
                    throw error
                }
                try handle.synchronize()
                try handle.close()
                handleClosed = true

                if rangeEnd >= 0 && expectedBytes > 0 && received == rangeEnd + 1 && received < expectedBytes {
                    subRangeChunks += 1
                    if subRangeChunks > Self.maxSubRangeChunks {
                        clearPartAndMeta()
                        throw AppUpdateError.downloadFailed(CoreL10n.t("下载安装包失败（206 分段数超限）。"))
                    }
                    existingBytes = received
                    continue
                }

                if expectedBytes > 0 && received < expectedBytes {
                    throw URLError(.networkConnectionLost)
                }

                return try finalizeVerifiedPart()
            } catch let err as AppUpdateError {
                throw err
            } catch where Self.isCancellationError(error) {
                clearPartAndMeta()
                throw CancellationError()
            } catch {
                (existingBytes, meta) = inspectExistingBytes()
                if meta?.segmented == true {
                    throw AppUpdateError.downloadFailed(CoreL10n.f("下载安装包失败：%@", UpdateErrorGuide.formatRawError(error)))
                }
                if existingBytes - bytesBeforeCall >= Self.retryProgressResetBytes {
                    consecutiveFailures = 0
                }
                if consecutiveFailures >= retriesAllowed || totalRecoveries >= totalRecoveryCap {
                    throw AppUpdateError.downloadFailed(CoreL10n.f("下载安装包失败：%@", UpdateErrorGuide.formatRawError(error)))
                }
                let delayMs: UInt64 = retryBackoffMs.isEmpty ? 1500 : retryBackoffMs[min(consecutiveFailures, retryBackoffMs.count - 1)]
                consecutiveFailures += 1
                totalRecoveries += 1
                do {
                    try await Task.sleep(nanoseconds: delayMs * 1_000_000)
                } catch {
                    clearPartAndMeta()
                    throw CancellationError()
                }
            }
        }
    }

    private func resumeSegmentedDownload(
        release: AppReleaseInfo,
        expectedSha256: String,
        partURL: URL,
        metaURL: URL,
        meta: PartMeta,
        totalSize: Int64,
        concurrency: Int,
        chunkSize: Int64,
        retriesAllowed: Int,
        totalRecoveryCap: Int,
        retryBackoffMs: [UInt64],
        clearPartAndMeta: @escaping @Sendable () -> Void,
        onProgress: @escaping @Sendable (Double) -> Void
    ) async throws -> Bool {
        let completed = Self.normalizeRanges(meta.completedRanges ?? [], totalSize: totalSize)
        let missing = Self.missingRanges(completed, totalSize: totalSize)
        if missing.isEmpty {
            onProgress(1.0)
            return true
        }
        let first = Self.planChunks(missing, chunkSize: chunkSize)[0]
        var consecutive = 0

        while true {
            try Task.checkCancellation()
            var req = URLRequest(url: release.ipaUrl)
            req.timeoutInterval = Self.requestTimeoutSeconds
            req.setValue("DeskPeer-iOS/\(release.version)", forHTTPHeaderField: "User-Agent")
            req.setValue("identity", forHTTPHeaderField: "Accept-Encoding")
            req.setValue("bytes=\(first.s)-\(first.e)", forHTTPHeaderField: "Range")
            if let etag = Self.trimmedNonEmpty(meta.etag), Self.isStrongETag(etag) {
                req.setValue(etag, forHTTPHeaderField: "If-Range")
            } else if let lastMod = Self.trimmedNonEmpty(meta.lastModified) {
                req.setValue(lastMod, forHTTPHeaderField: "If-Range")
            }

            do {
                let (stream, response, task, session) = try await openChunkedStream(for: req)
                guard let http = response as? HTTPURLResponse else {
                    task.cancel()
                    session.invalidateAndCancel()
                    throw AppUpdateError.downloadFailed(CoreL10n.t("下载安装包失败：无效响应。"))
                }
                switch http.statusCode {
                case 206:
                    let parsed = Self.parseContentRange(http.value(forHTTPHeaderField: "Content-Range"))
                    let respETag = Self.trimmedNonEmpty(http.value(forHTTPHeaderField: "ETag"))
                    guard let parsed,
                          parsed.start == first.s,
                          parsed.end >= parsed.start,
                          parsed.end <= first.e,
                          (parsed.total <= 0 || parsed.total == totalSize),
                          !Self.strongETagsConflict(meta.etag, respETag) else {
                        task.cancel()
                        session.invalidateAndCancel()
                        clearPartAndMeta()
                        return false
                    }
                    let updatedMeta = PartMeta(
                        url: release.ipaUrl.absoluteString,
                        sha256: expectedSha256,
                        totalSize: totalSize,
                        etag: respETag ?? meta.etag,
                        lastModified: Self.trimmedNonEmpty(http.value(forHTTPHeaderField: "Last-Modified")) ?? meta.lastModified,
                        segmented: true,
                        completedRanges: completed
                    )
                    try await runParallelDownload(
                        release: release,
                        expectedSha256: expectedSha256,
                        resolvedURL: response.url ?? release.ipaUrl,
                        partURL: partURL,
                        metaURL: metaURL,
                        meta: updatedMeta,
                        totalSize: totalSize,
                        initialCompleted: completed,
                        initialStream: stream,
                        initialTask: task,
                        initialSession: session,
                        initialStatusCode: 206,
                        initialStart: parsed.start,
                        initialEnd: parsed.end,
                        truncateFresh: false,
                        concurrency: concurrency,
                        chunkSize: chunkSize,
                        retriesAllowed: retriesAllowed,
                        totalRecoveryCap: totalRecoveryCap,
                        retryBackoffMs: retryBackoffMs,
                        clearPartAndMeta: clearPartAndMeta,
                        onProgress: onProgress
                    )
                    return true
                case 200, 416:
                    task.cancel()
                    session.invalidateAndCancel()
                    clearPartAndMeta()
                    return false
                case 404, 410:
                    task.cancel()
                    session.invalidateAndCancel()
                    clearPartAndMeta()
                    throw AppUpdateError.downloadFailed(CoreL10n.f("下载安装包失败（HTTP %ld）。", http.statusCode))
                case 408, 429, 500...599:
                    task.cancel()
                    session.invalidateAndCancel()
                    throw URLError(.badServerResponse)
                default:
                    task.cancel()
                    session.invalidateAndCancel()
                    throw AppUpdateError.downloadFailed(CoreL10n.f("下载安装包失败（HTTP %ld）。", http.statusCode))
                }
            } catch let err as AppUpdateError {
                throw err
            } catch where Self.isCancellationError(error) {
                clearPartAndMeta()
                throw CancellationError()
            } catch {
                if consecutive >= retriesAllowed {
                    throw AppUpdateError.downloadFailed(CoreL10n.f("下载安装包失败：%@", UpdateErrorGuide.formatRawError(error)))
                }
                let delayMs: UInt64 = retryBackoffMs.isEmpty ? 1500 : retryBackoffMs[min(consecutive, retryBackoffMs.count - 1)]
                consecutive += 1
                try await Task.sleep(nanoseconds: delayMs * 1_000_000)
            }
        }
    }

    private func runParallelDownload(
        release: AppReleaseInfo,
        expectedSha256: String,
        resolvedURL: URL,
        partURL: URL,
        metaURL: URL,
        meta: PartMeta,
        totalSize: Int64,
        initialCompleted: [ByteRange],
        initialStream: AsyncThrowingStream<Data, Error>,
        initialTask: URLSessionDataTask,
        initialSession: URLSession,
        initialStatusCode: Int,
        initialStart: Int64,
        initialEnd: Int64,
        truncateFresh: Bool,
        concurrency: Int,
        chunkSize: Int64,
        retriesAllowed: Int,
        totalRecoveryCap: Int,
        retryBackoffMs: [UInt64],
        clearPartAndMeta: @escaping @Sendable () -> Void,
        onProgress: @escaping @Sendable (Double) -> Void
    ) async throws {
        let normalized = Self.normalizeRanges(initialCompleted, totalSize: totalSize)

        // Persist segmented=true BEFORE pre-allocating .part to totalSize so an
        // interrupted download can never be mistaken for a complete contiguous file.
        let segmentedMeta = PartMeta(
            url: release.ipaUrl.absoluteString,
            sha256: expectedSha256,
            totalSize: totalSize,
            etag: meta.etag,
            lastModified: meta.lastModified,
            segmented: true,
            completedRanges: normalized
        )
        if let encoded = try? JSONEncoder().encode(segmentedMeta) {
            try? encoded.write(to: metaURL, options: .atomic)
        }

        if truncateFresh || !FileManager.default.fileExists(atPath: partURL.path) {
            FileManager.default.createFile(atPath: partURL.path, contents: nil)
        }
        let handle = try FileHandle(forWritingTo: partURL)
        try handle.truncate(atOffset: UInt64(totalSize))

        let missing = Self.missingRanges(normalized, totalSize: totalSize)
        let planned = Self.planChunks(missing, chunkSize: chunkSize)
        if planned.isEmpty {
            try? handle.close()
            initialTask.cancel()
            initialSession.invalidateAndCancel()
            onProgress(1.0)
            return
        }

        var firstChunk: ByteRange
        var queue: [ByteRange]
        if planned[0].s == initialStart {
            if initialEnd < planned[0].e {
                firstChunk = ByteRange(s: initialStart, e: initialEnd)
                queue = [ByteRange(s: initialEnd + 1, e: planned[0].e)] + Array(planned.dropFirst())
            } else {
                firstChunk = planned[0]
                queue = Array(planned.dropFirst())
            }
        } else {
            firstChunk = ByteRange(s: initialStart, e: initialEnd)
            queue = planned
        }

        let state = ParallelIpaDownloadState(
            totalSize: totalSize,
            rawURL: release.ipaUrl,
            resolvedURL: resolvedURL,
            partURL: partURL,
            metaURL: metaURL,
            expectedSha256: expectedSha256,
            etag: meta.etag,
            lastModified: meta.lastModified,
            initialCompleted: normalized,
            queue: queue,
            initial200Active: initialStatusCode == 200,
            retriesAllowed: retriesAllowed,
            totalRecoveryCap: totalRecoveryCap,
            handle: handle
        )
        state.registerTask(initialTask)

        let initialDone = Self.completedBytes(normalized)
        if initialDone > 0 {
            onProgress(min(1.0, max(0.0, Double(initialDone) / Double(totalSize))))
        }

        func runRangeWorker() async throws {
            while !state.isAborted() {
                try Task.checkCancellation()
                guard let chunk = state.popChunk() else { return }

                var curStart = chunk.s
                let curEnd = chunk.e
                var consecutive = 0
                var refreshed = false

                while curStart <= curEnd && !state.isAborted() {
                    try Task.checkCancellation()
                    let targetURL = state.currentResolvedURL()
                    var req = URLRequest(url: targetURL)
                    req.timeoutInterval = Self.requestTimeoutSeconds
                    req.setValue("DeskPeer-iOS/\(release.version)", forHTTPHeaderField: "User-Agent")
                    req.setValue("identity", forHTTPHeaderField: "Accept-Encoding")
                    req.setValue("bytes=\(curStart)-\(curEnd)", forHTTPHeaderField: "Range")
                    if let etag = Self.trimmedNonEmpty(state.etag), Self.isStrongETag(etag) {
                        req.setValue(etag, forHTTPHeaderField: "If-Range")
                    } else if let lastMod = Self.trimmedNonEmpty(state.lastModified) {
                        req.setValue(lastMod, forHTTPHeaderField: "If-Range")
                    }

                    var spanWritten: Int64 = 0
                    do {
                        let (stream, response, task, session) = try await self.openChunkedStream(for: req)
                        state.registerTask(task)
                        defer {
                            state.unregisterTask(task)
                        }
                        guard let http = response as? HTTPURLResponse else {
                            task.cancel()
                            session.invalidateAndCancel()
                            throw URLError(.badServerResponse)
                        }

                        if [401, 403, 404, 410].contains(http.statusCode) && targetURL != state.rawURL && !refreshed {
                            task.cancel()
                            session.invalidateAndCancel()
                            refreshed = true
                            state.resetResolvedURL()
                            continue
                        }

                        switch http.statusCode {
                        case 206:
                            let parsed = Self.parseContentRange(http.value(forHTTPHeaderField: "Content-Range"))
                            let respETag = Self.trimmedNonEmpty(http.value(forHTTPHeaderField: "ETag"))
                            guard let parsed,
                                  parsed.start == curStart,
                                  parsed.end >= parsed.start,
                                  parsed.end <= curEnd,
                                  (parsed.total <= 0 || parsed.total == totalSize),
                                  !Self.strongETagsConflict(state.etag, respETag) else {
                                task.cancel()
                                session.invalidateAndCancel()
                                state.markPurged()
                                clearPartAndMeta()
                                let err = AppUpdateError.downloadFailed(CoreL10n.t("下载安装包失败（HTTP 206 Range 校验失败）。"))
                                state.recordError(err)
                                throw err
                            }
                            if targetURL == state.rawURL, let finalURL = response.url {
                                state.setResolvedURL(finalURL)
                            }
                            var pos = parsed.start
                            do {
                                for try await data in stream {
                                    try Task.checkCancellation()
                                    if state.isAborted() {
                                        task.cancel()
                                        session.invalidateAndCancel()
                                        return
                                    }
                                    if data.isEmpty { continue }
                                    let remain = parsed.end - pos + 1
                                    if remain <= 0 { break }
                                    let slice = Int64(data.count) > remain ? data.prefix(Int(remain)) : data
                                    try state.writeChunk(Data(slice), at: pos, onProgress: onProgress)
                                    pos += Int64(slice.count)
                                    spanWritten += Int64(slice.count)
                                    if pos > parsed.end { break }
                                }
                            } catch {
                                task.cancel()
                                session.invalidateAndCancel()
                                curStart = pos
                                state.persistMeta(synchronize: true)
                                throw error
                            }
                            if pos <= parsed.end {
                                curStart = pos
                                state.persistMeta(synchronize: true)
                                throw URLError(.networkConnectionLost)
                            }
                            curStart = parsed.end + 1
                            consecutive = 0
                            refreshed = false
                            state.persistMeta(synchronize: false)

                        case 200:
                            task.cancel()
                            session.invalidateAndCancel()
                            let respETag = Self.trimmedNonEmpty(http.value(forHTTPHeaderField: "ETag"))
                            if Self.strongETagsConflict(state.etag, respETag) ||
                                (response.expectedContentLength > 0 && response.expectedContentLength != totalSize) {
                                state.markPurged()
                                clearPartAndMeta()
                                let err = AppUpdateError.downloadFailed(CoreL10n.t("安装包内容已更新，请重试下载。"))
                                state.recordError(err)
                                throw err
                            }
                            if state.tryActivateFallbackSingle() {
                                return
                            }
                            let err = AppUpdateError.downloadFailed(CoreL10n.t("服务器不支持分段下载（HTTP 200）。"))
                            state.recordError(err)
                            throw err

                        case 404, 410:
                            task.cancel()
                            session.invalidateAndCancel()
                            state.markPurged()
                            clearPartAndMeta()
                            let err = AppUpdateError.downloadFailed(CoreL10n.f("下载安装包失败（HTTP %ld）。", http.statusCode))
                            state.recordError(err)
                            throw err

                        case 408, 429, 500...599:
                            task.cancel()
                            session.invalidateAndCancel()
                            throw URLError(.badServerResponse)

                        default:
                            task.cancel()
                            session.invalidateAndCancel()
                            let err = AppUpdateError.downloadFailed(CoreL10n.f("下载安装包失败（HTTP %ld）。", http.statusCode))
                            state.recordError(err)
                            throw err
                        }
                    } catch let err as AppUpdateError {
                        state.recordError(err)
                        throw err
                    } catch where Self.isCancellationError(error) {
                        throw CancellationError()
                    } catch {
                        if targetURL != state.rawURL && !refreshed {
                            refreshed = true
                            state.resetResolvedURL()
                            continue
                        }
                        if spanWritten >= Self.retryProgressResetBytes {
                            consecutive = 0
                        }
                        guard consecutive < retriesAllowed, state.consumeTotalRecovery() else {
                            let wrapped = AppUpdateError.downloadFailed(CoreL10n.f("下载安装包失败：%@", UpdateErrorGuide.formatRawError(error)))
                            state.recordError(wrapped)
                            throw wrapped
                        }
                        let delayMs: UInt64 = retryBackoffMs.isEmpty ? 1500 : retryBackoffMs[min(consecutive, retryBackoffMs.count - 1)]
                        consecutive += 1
                        try await Task.sleep(nanoseconds: delayMs * 1_000_000)
                    }
                }
            }
        }

        let extraWorkers = min(max(0, concurrency - 1), queue.count)
        do {
            try await withTaskCancellationHandler {
                try await withThrowingTaskGroup(of: Void.self) { group in
                    // Worker 0 consumes the already-open initialStream directly.
                    group.addTask {
                        var cur = firstChunk
                        var pos = initialStart
                        var spanWritten: Int64 = 0
                        defer {
                            state.setInitial200Inactive()
                            state.unregisterTask(initialTask)
                            initialTask.cancel()
                            initialSession.invalidateAndCancel()
                        }
                        do {
                            for try await data in initialStream {
                                try Task.checkCancellation()
                                if state.isAborted() { return }
                                if data.isEmpty { continue }
                                var dataOffset = 0
                                while dataOffset < data.count {
                                    if state.isFallbackSingle() && initialStatusCode == 200 {
                                        cur = ByteRange(s: cur.s, e: initialEnd)
                                    }
                                    let remaining = cur.e - pos + 1
                                    if remaining <= 0 {
                                        state.persistMeta(synchronize: false)
                                        if pos <= initialEnd, let next = state.popAdjacentChunk(startingAt: pos) {
                                            cur = next
                                            spanWritten = 0
                                            continue
                                        }
                                        // Finished adjacent span; close initial stream and assist remaining chunks.
                                        initialTask.cancel()
                                        initialSession.invalidateAndCancel()
                                        try await runRangeWorker()
                                        return
                                    }
                                    let take = min(data.count - dataOffset, Int(remaining))
                                    let sIdx = data.index(data.startIndex, offsetBy: dataOffset)
                                    let eIdx = data.index(sIdx, offsetBy: take)
                                    let slice = data[sIdx..<eIdx]
                                    try state.writeChunk(Data(slice), at: pos, onProgress: onProgress)
                                    pos += Int64(take)
                                    spanWritten += Int64(take)
                                    dataOffset += take
                                }
                                if pos > cur.e {
                                    state.persistMeta(synchronize: false)
                                    if pos <= initialEnd, let next = state.popAdjacentChunk(startingAt: pos) {
                                        cur = next
                                        spanWritten = 0
                                    } else {
                                        initialTask.cancel()
                                        initialSession.invalidateAndCancel()
                                        try await runRangeWorker()
                                        return
                                    }
                                }
                            }
                        } catch where Self.isCancellationError(error) {
                            throw CancellationError()
                        } catch {
                            if pos <= cur.e {
                                state.persistMeta(synchronize: true)
                                guard state.requeueFront(ByteRange(s: pos, e: cur.e)) else {
                                    let wrapped = AppUpdateError.downloadFailed(CoreL10n.f("下载安装包失败：%@", UpdateErrorGuide.formatRawError(error)))
                                    state.recordError(wrapped)
                                    throw wrapped
                                }
                                let backoffIdx = spanWritten >= Self.retryProgressResetBytes ? 0 : 1
                                let delayMs: UInt64 = retryBackoffMs.isEmpty ? 800 : retryBackoffMs[min(backoffIdx, retryBackoffMs.count - 1)]
                                try await Task.sleep(nanoseconds: delayMs * 1_000_000)
                            }
                        }
                        if !state.isAborted() && pos <= cur.e {
                            state.persistMeta(synchronize: true)
                            guard state.requeueFront(ByteRange(s: pos, e: cur.e)) else {
                                let wrapped = AppUpdateError.downloadFailed(CoreL10n.t("下载安装包中断。"))
                                state.recordError(wrapped)
                                throw wrapped
                            }
                        }
                        try await runRangeWorker()
                    }

                    for _ in 0..<extraWorkers {
                        group.addTask {
                            try await runRangeWorker()
                        }
                    }

                    try await group.waitForAll()
                }
            } onCancel: {
                state.cancelAllTasks()
                initialTask.cancel()
                initialSession.invalidateAndCancel()
            }
        } catch {
            state.cancelAllTasks()
            state.persistMeta(synchronize: true)
            state.closeHandle()
            if Self.isCancellationError(error) {
                clearPartAndMeta()
                throw CancellationError()
            }
            throw state.storedError() ?? error
        }

        state.persistMeta(synchronize: true)
        state.closeHandle()
        if state.completedTotalBytes() != totalSize {
            throw AppUpdateError.downloadFailed(CoreL10n.t("分段下载未完整完成。"))
        }
    }
}
