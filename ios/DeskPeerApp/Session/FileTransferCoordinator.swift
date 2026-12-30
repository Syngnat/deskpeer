import CryptoKit
import DeskPeerCore
import Foundation
import WebRTC

struct FileTransferReconnectSnapshot: Sendable {
    let jobs: [FileTransferJob]
    let uploads: [String: FileTransferCoordinator.ResumableUploadSpec]
    let downloads: [String: FileTransferCoordinator.ResumableDownloadSpec]
}

final class FileTransferCoordinator: @unchecked Sendable {
    struct IncomingFileState {
        let manifest: FileTransferManifest
        let transferId: String
        let targetDir: URL
        let fileName: String
        let tempURL: URL
        let metaURL: URL?
        let resumeKey: String
        let fileHandle: FileHandle
        let streamingHash: Bool
        let startOffset: Int64
        var received: Int64
        var lastCheckpoint: Int64
        var hasher: SHA256
    }

    struct PendingUploadBatch {
        let transferId: String
        let runGen: UInt64
        let items: [LocalTransferItem]
        let remoteDestDir: String
        let remoteSeparator: String
        let totalBytes: Int64
        let stagedCleanupDir: String?
    }

    struct ResumableUploadSpec: Sendable {
        let items: [LocalTransferItem]
        let remoteDestDir: String
        let remoteSeparator: String
        let totalBytes: Int64
        var completedRelPaths: Set<String>
        var runGen: UInt64
        var stagedCleanupDir: String?
    }

    struct ResumableDownloadSpec: Sendable {
        let remotePaths: [String]
        let localDir: URL
        var completedRelPaths: Set<String>
        var completedFiles: Int
        var completedBytes: Int64
    }

    struct ActiveDownloadMeta {
        let approvedDir: URL
        let resumeBaseFiles: Int
        let resumeBaseBytes: Int64
        var completedFiles: Int
        var completedBytes: Int64
    }

    struct ResumeWaiter {
        let transferId: String
        let continuation: CheckedContinuation<FSMessage?, Never>
    }

    enum ResumeQueryOutcome {
        case ok(ResumeProbeResult)
        case conflict
        case transientFailure(String)
    }

    static let maxCanceledTransferIds = 256
    static let resumeQueryTimeoutNs: UInt64 = 5_000_000_000
    static let rxQueueKey = DispatchSpecificKey<UInt8>()

    weak var engine: WebRTCSessionEngine?
    let lock = NSLock()
    /// Serial queue owning all incoming file-handle disk I/O (`write`, `synchronize`,
    /// `writeMetaAtomic`, `probeResume`, `sweepStaleResumes`) so `lock` is never held
    /// during blocking filesystem calls and `probeResume` never races with `manifest`.
    let rxQueue: DispatchQueue = {
        let q = DispatchQueue(label: "top.syngnat.deskpeer.filetransfer.rx", qos: .userInitiated)
        q.setSpecific(key: rxQueueKey, value: 1)
        return q
    }()

    var closed = false
    /// Owned exclusively by `rxQueue`.
    var rxIncomingFiles: [String: IncomingFileState] = [:]
    /// Owned exclusively by `rxQueue`.
    var rxActiveResumeKeys: [String: String] = [:]

    /// Guarded by `lock`.
    var activeDownloads: [String: ActiveDownloadMeta] = [:]
    var resumableUploads: [String: ResumableUploadSpec] = [:]
    var resumableDownloads: [String: ResumableDownloadSpec] = [:]
    var resumeWaiters: [String: ResumeWaiter] = [:]
    var canceledTransferIds: Set<String> = []
    var canceledTransferOrder: [String] = []
    var disconnectInterruptedIds: Set<String> = []
    var failReasonByTransferId: [String: String] = [:]
    var pendingUploads: [PendingUploadBatch] = []
    var activeUploadTask: Task<Void, Never>?
    var activeUploadTransferId: String?
    var activeUploadGen: UInt64 = 0
    var lastProgressEmitUptime: TimeInterval = 0

    init(engine: WebRTCSessionEngine) {
        self.engine = engine
    }

    func runSyncOnRxQueue<T>(_ body: () -> T) -> T {
        if DispatchQueue.getSpecific(key: Self.rxQueueKey) != nil {
            return body()
        }
        return rxQueue.sync(execute: body)
    }

    func recordCanceledTransferIdLocked(_ transferId: String) {
        guard !transferId.isEmpty else { return }
        if canceledTransferIds.contains(transferId) {
            canceledTransferOrder.removeAll { $0 == transferId }
            canceledTransferOrder.append(transferId)
            return
        }
        canceledTransferIds.insert(transferId)
        canceledTransferOrder.append(transferId)
        while canceledTransferOrder.count > Self.maxCanceledTransferIds {
            let oldest = canceledTransferOrder.removeFirst()
            canceledTransferIds.remove(oldest)
            failReasonByTransferId.removeValue(forKey: oldest)
        }
    }

    func isTransferCanceled(_ transferId: String) -> Bool {
        guard !transferId.isEmpty else { return false }
        return lock.withLock { canceledTransferIds.contains(transferId) }
    }

    func takeFailReason(for transferId: String) -> String? {
        lock.withLock { failReasonByTransferId.removeValue(forKey: transferId) }
    }

    func isDisconnectInterrupted(_ transferId: String) -> Bool {
        guard !transferId.isEmpty else { return false }
        return lock.withLock { disconnectInterruptedIds.contains(transferId) }
    }

    func isTransferResumableLocked(_ transferId: String) -> Bool {
        resumableUploads[transferId] != nil || resumableDownloads[transferId] != nil
    }

    func isCurrentUploadGen(_ transferId: String, gen: UInt64) -> Bool {
        lock.withLock {
            guard let spec = resumableUploads[transferId] else { return true }
            return spec.runGen == gen
        }
    }

    func failAllResumeWaiters() {
        let waiters: [ResumeWaiter] = lock.withLock {
            let list = Array(resumeWaiters.values)
            resumeWaiters.removeAll()
            return list
        }
        for waiter in waiters {
            waiter.continuation.resume(returning: nil)
        }
    }

    func wakeResumeWaiters(for transferId: String) {
        let matched: [ResumeWaiter] = lock.withLock {
            var out: [ResumeWaiter] = []
            for (reqId, waiter) in resumeWaiters where waiter.transferId == transferId {
                out.append(waiter)
                resumeWaiters.removeValue(forKey: reqId)
            }
            return out
        }
        for waiter in matched {
            waiter.continuation.resume(returning: nil)
        }
    }

    func handleResumeAck(_ msg: FSMessage) {
        let reqId = msg.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard !reqId.isEmpty else { return }
        let waiter: ResumeWaiter? = lock.withLock {
            resumeWaiters.removeValue(forKey: reqId)
        }
        waiter?.continuation.resume(returning: msg)
    }

    func captureResumeSnapshot(from jobs: [FileTransferJob]) -> FileTransferReconnectSnapshot? {
        // Flush any in-flight resumable incoming partials cleanly before snapshot.
        runSyncOnRxQueue {
            let files = Array(rxIncomingFiles.values)
            rxIncomingFiles.removeAll()
            rxActiveResumeKeys.removeAll()
            flushPreserveResumableOnRxQueue(files)
        }
        return lock.withLock {
            var capturedJobs: [FileTransferJob] = []
            var capturedUploads: [String: ResumableUploadSpec] = [:]
            var capturedDownloads: [String: ResumableDownloadSpec] = [:]

            for job in jobs {
                let isCandidate = job.canResume || job.isActive
                guard isCandidate else { continue }
                if job.direction == .upload, var spec = resumableUploads[job.id] {
                    spec.runGen &+= 1
                    capturedUploads[job.id] = spec
                    // Transfer ownership of staged photo directory and bump old runGen so old engine close()/completion cannot delete it.
                    resumableUploads[job.id]?.runGen &+= 1
                    resumableUploads[job.id]?.stagedCleanupDir = nil
                    var paused = job
                    paused.status = .failed
                    paused.resumable = true
                    if (paused.error ?? "").isEmpty {
                        paused.error = FileManagerErrorText.channelClosed
                    }
                    capturedJobs.append(paused)
                } else if job.direction == .download, let spec = resumableDownloads[job.id] {
                    capturedDownloads[job.id] = spec
                    var paused = job
                    paused.status = .failed
                    paused.resumable = true
                    if (paused.error ?? "").isEmpty {
                        paused.error = FileManagerErrorText.channelClosed
                    }
                    capturedJobs.append(paused)
                }
            }
            guard !capturedJobs.isEmpty else { return nil }
            return FileTransferReconnectSnapshot(
                jobs: capturedJobs,
                uploads: capturedUploads,
                downloads: capturedDownloads
            )
        }
    }

    func restoreResumeSnapshot(_ snapshot: FileTransferReconnectSnapshot) {
        lock.withLock {
            guard !closed else { return }
            for (tid, spec) in snapshot.uploads where resumableUploads[tid] == nil {
                resumableUploads[tid] = spec
            }
            for (tid, spec) in snapshot.downloads where resumableDownloads[tid] == nil {
                resumableDownloads[tid] = spec
            }
        }
    }

    func close() {
        let (task, waiters, cleanupDirs) = lock.withLock { () -> (Task<Void, Never>?, [ResumeWaiter], [String]) in
            closed = true
            let t = activeUploadTask
            activeUploadTask = nil
            activeUploadTransferId = nil
            var dirs: [String] = []
            for spec in resumableUploads.values {
                if let d = spec.stagedCleanupDir { dirs.append(d) }
            }
            pendingUploads.removeAll()
            activeDownloads.removeAll()
            resumableUploads.removeAll()
            resumableDownloads.removeAll()
            let w = Array(resumeWaiters.values)
            resumeWaiters.removeAll()
            canceledTransferIds.removeAll()
            canceledTransferOrder.removeAll()
            disconnectInterruptedIds.removeAll()
            failReasonByTransferId.removeAll()
            return (t, w, dirs)
        }
        task?.cancel()
        for waiter in waiters { waiter.continuation.resume(returning: nil) }
        runSyncOnRxQueue {
            let files = Array(rxIncomingFiles.values)
            rxIncomingFiles.removeAll()
            rxActiveResumeKeys.removeAll()
            flushPreserveResumableOnRxQueue(files)
        }
        for dir in cleanupDirs {
            PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(dir)
        }
    }

    func handleChannelClosed(reason: String = FileManagerErrorText.channelClosed) {
        abortAllActiveTransfers(reason: reason, notifyHostForDownloads: false, preserveResumable: true)
    }

    func handleRemoteTransferError(_ errorText: String, rawMessage: String? = nil) {
        let rawLower = (rawMessage ?? "").lowercased()
        let localizedLower = errorText.lowercased()
        let recoverable = rawLower.contains("insufficient disk space") ||
            rawLower.contains("resume is already active") ||
            localizedLower.contains("insufficient disk space") ||
            localizedLower.contains("resume is already active") ||
            errorText == FileManagerErrorText.insufficientDiskSpace ||
            errorText == FileManagerErrorText.resumeConflict
        abortAllActiveTransfers(reason: errorText, notifyHostForDownloads: false, preserveResumable: recoverable)
    }

    func handleFilesPermissionRevoked() {
        abortAllActiveTransfers(reason: FileManagerErrorText.permissionDisabled, notifyHostForDownloads: true, preserveResumable: false)
    }

    private func abortAllActiveTransfers(reason: String, notifyHostForDownloads: Bool, preserveResumable: Bool) {
        let (task, abortedItems, downloadIdsToNotify, waiters, cleanupDirs) = lock.withLock {
            () -> (Task<Void, Never>?, [(String, Bool)], [String], [ResumeWaiter], [String]) in
            let t = activeUploadTask
            var affected: [(String, Bool)] = []
            var dirsToClean: [String] = []

            if let activeTid = activeUploadTransferId {
                let canRes = preserveResumable && isTransferResumableLocked(activeTid)
                affected.append((activeTid, canRes))
                resumableUploads[activeTid]?.runGen &+= 1
                if preserveResumable {
                    disconnectInterruptedIds.insert(activeTid)
                } else {
                    recordCanceledTransferIdLocked(activeTid)
                    if let removed = resumableUploads.removeValue(forKey: activeTid),
                       let d = removed.stagedCleanupDir {
                        dirsToClean.append(d)
                    }
                }
                failReasonByTransferId[activeTid] = reason
            }
            for batch in pendingUploads {
                let canRes = preserveResumable && isTransferResumableLocked(batch.transferId)
                affected.append((batch.transferId, canRes))
                resumableUploads[batch.transferId]?.runGen &+= 1
                if preserveResumable {
                    disconnectInterruptedIds.insert(batch.transferId)
                } else {
                    recordCanceledTransferIdLocked(batch.transferId)
                    if let removed = resumableUploads.removeValue(forKey: batch.transferId),
                       let d = removed.stagedCleanupDir {
                        dirsToClean.append(d)
                    }
                }
                failReasonByTransferId[batch.transferId] = reason
            }
            pendingUploads.removeAll()

            let downloadIds = Array(activeDownloads.keys)
            for tid in downloadIds {
                let canRes = preserveResumable && isTransferResumableLocked(tid)
                if preserveResumable {
                    disconnectInterruptedIds.insert(tid)
                } else {
                    recordCanceledTransferIdLocked(tid)
                    resumableDownloads.removeValue(forKey: tid)
                }
                failReasonByTransferId[tid] = reason
                affected.append((tid, canRes))
            }
            activeDownloads.removeAll()
            if !preserveResumable {
                for spec in resumableUploads.values {
                    if let d = spec.stagedCleanupDir { dirsToClean.append(d) }
                }
                resumableUploads.removeAll()
                resumableDownloads.removeAll()
            }
            let w = Array(resumeWaiters.values)
            resumeWaiters.removeAll()
            return (t, affected, downloadIds, w, dirsToClean)
        }

        task?.cancel()
        for waiter in waiters { waiter.continuation.resume(returning: nil) }
        for dir in cleanupDirs {
            PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(dir)
        }
        rxQueue.async { [weak self] in
            guard let self else { return }
            let files = Array(self.rxIncomingFiles.values)
            self.rxIncomingFiles.removeAll()
            self.rxActiveResumeKeys.removeAll()
            if preserveResumable {
                self.flushPreserveResumableOnRxQueue(files)
            } else {
                self.deleteIncomingFilesOnRxQueue(files)
            }
        }
        if notifyHostForDownloads, let engine {
            for tid in downloadIdsToNotify where !tid.isEmpty {
                _ = engine.sendFSMessage(FSMessage(
                    type: FSMessageType.cancelTransfer,
                    requestId: Wire.newId(),
                    transferId: tid
                ))
            }
        }
        guard let engine else { return }
        var seenIds = Set<String>()
        let uniqueAborted = abortedItems.filter { seenIds.insert($0.0).inserted }
        engine.updateState {
            for (tid, canRes) in uniqueAborted {
                $0.fileManagerState.queue.markFailed(transferId: tid, error: reason, resumable: canRes)
            }
            $0.fileManagerState.queue.failAllActive(error: reason, resumable: false)
        }
    }

    func failResumableDownloadTransfer(transferId: String, error: String, notifyHost: Bool) {
        let shouldFail: Bool = lock.withLock {
            guard !transferId.isEmpty else { return false }
            if activeDownloads[transferId] == nil && resumableDownloads[transferId] == nil {
                return false
            }
            activeDownloads.removeValue(forKey: transferId)
            return true
        }
        guard shouldFail else { return }
        rxQueue.async { [weak self] in
            guard let self else { return }
            var matched: [IncomingFileState] = []
            for (fid, inc) in self.rxIncomingFiles where inc.transferId == transferId || fid == transferId {
                matched.append(inc)
                self.rxIncomingFiles.removeValue(forKey: fid)
                if !inc.resumeKey.isEmpty {
                    self.rxActiveResumeKeys.removeValue(forKey: inc.resumeKey)
                }
            }
            self.flushPreserveResumableOnRxQueue(matched)
        }
        guard let engine else { return }
        if notifyHost {
            _ = engine.sendFSMessage(FSMessage(
                type: FSMessageType.cancelTransfer,
                requestId: Wire.newId(),
                transferId: transferId
            ))
        }
        let canRes = lock.withLock { isTransferResumableLocked(transferId) }
        engine.updateState {
            $0.fileManagerState.queue.markFailed(transferId: transferId, error: error, resumable: canRes)
            $0.fileManagerState.bannerError = error
        }
    }

    func failDownloadTransfer(transferId: String, error: String, notifyHost: Bool) {
        lock.withLock {
            if !transferId.isEmpty {
                recordCanceledTransferIdLocked(transferId)
                activeDownloads.removeValue(forKey: transferId)
                resumableDownloads.removeValue(forKey: transferId)
            }
        }
        if !transferId.isEmpty {
            rxQueue.async { [weak self] in
                guard let self else { return }
                var matched: [IncomingFileState] = []
                for (fid, inc) in self.rxIncomingFiles where inc.transferId == transferId || fid == transferId {
                    matched.append(inc)
                    self.rxIncomingFiles.removeValue(forKey: fid)
                    if !inc.resumeKey.isEmpty {
                        self.rxActiveResumeKeys.removeValue(forKey: inc.resumeKey)
                    }
                }
                self.deleteIncomingFilesOnRxQueue(matched)
            }
        }
        guard let engine else { return }
        if notifyHost && !transferId.isEmpty {
            _ = engine.sendFSMessage(FSMessage(
                type: FSMessageType.cancelTransfer,
                requestId: Wire.newId(),
                transferId: transferId
            ))
        }
        engine.updateState {
            if !transferId.isEmpty {
                $0.fileManagerState.queue.markFailed(transferId: transferId, error: error, resumable: false)
            }
            $0.fileManagerState.bannerError = error
        }
    }

    func registerApprovedDownload(
        transferId: String,
        localDir: URL,
        remotePaths: [String] = [],
        baseCompletedFiles: Int = 0,
        baseCompletedBytes: Int64 = 0
    ) {
        lock.withLock {
            guard !closed else { return }
            activeDownloads[transferId] = ActiveDownloadMeta(
                approvedDir: localDir,
                resumeBaseFiles: baseCompletedFiles,
                resumeBaseBytes: baseCompletedBytes,
                completedFiles: baseCompletedFiles,
                completedBytes: baseCompletedBytes
            )
            if !remotePaths.isEmpty && resumableDownloads[transferId] == nil {
                resumableDownloads[transferId] = ResumableDownloadSpec(
                    remotePaths: remotePaths,
                    localDir: localDir,
                    completedRelPaths: [],
                    completedFiles: 0,
                    completedBytes: 0
                )
            }
            canceledTransferIds.remove(transferId)
            canceledTransferOrder.removeAll { $0 == transferId }
            disconnectInterruptedIds.remove(transferId)
            failReasonByTransferId.removeValue(forKey: transferId)
        }
    }

    func approvedDownloadDir(for transferId: String) -> URL? {
        lock.withLock { activeDownloads[transferId]?.approvedDir }
    }

    func downloadResumeBase(for transferId: String) -> (files: Int, bytes: Int64) {
        lock.withLock {
            guard let meta = activeDownloads[transferId] else { return (0, 0) }
            return (meta.resumeBaseFiles, meta.resumeBaseBytes)
        }
    }

    func removeApprovedDownload(transferId: String, clearResumable: Bool = true) {
        lock.withLock {
            activeDownloads.removeValue(forKey: transferId)
            if clearResumable {
                resumableDownloads.removeValue(forKey: transferId)
            }
        }
    }

    func enqueueUpload(
        transferId: String,
        items: [LocalTransferItem],
        remoteDestDir: String,
        remoteSeparator: String,
        totalBytes: Int64,
        stagedCleanupDir: String? = nil
    ) {
        let shouldStart: Bool = lock.withLock {
            guard !closed else { return false }
            canceledTransferIds.remove(transferId)
            canceledTransferOrder.removeAll { $0 == transferId }
            disconnectInterruptedIds.remove(transferId)
            failReasonByTransferId.removeValue(forKey: transferId)
            let gen: UInt64
            let effectiveCleanupDir: String?
            if var existing = resumableUploads[transferId] {
                existing.runGen &+= 1
                if existing.stagedCleanupDir == nil {
                    existing.stagedCleanupDir = stagedCleanupDir
                }
                resumableUploads[transferId] = existing
                gen = existing.runGen
                effectiveCleanupDir = existing.stagedCleanupDir
            } else {
                gen = 1
                effectiveCleanupDir = stagedCleanupDir
                resumableUploads[transferId] = ResumableUploadSpec(
                    items: items,
                    remoteDestDir: remoteDestDir,
                    remoteSeparator: remoteSeparator,
                    totalBytes: totalBytes,
                    completedRelPaths: [],
                    runGen: gen,
                    stagedCleanupDir: stagedCleanupDir
                )
            }
            pendingUploads.append(PendingUploadBatch(
                transferId: transferId,
                runGen: gen,
                items: items,
                remoteDestDir: remoteDestDir,
                remoteSeparator: remoteSeparator,
                totalBytes: totalBytes,
                stagedCleanupDir: effectiveCleanupDir
            ))
            return activeUploadTransferId == nil && activeUploadTask == nil
        }
        if shouldStart {
            pumpNextUpload()
        }
    }

    func resumeTransfer(transferId: String) -> Bool {
        guard let engine, !engine.isClosed(), engine.hasFilesPermission() else { return false }
        let (uploadSpec, downloadSpec): (ResumableUploadSpec?, ResumableDownloadSpec?) = lock.withLock {
            guard !closed else { return (nil, nil) }
            return (resumableUploads[transferId], resumableDownloads[transferId])
        }
        if let up = uploadSpec {
            guard engine.filesChannelBufferedAmount() != nil else { return false }
            engine.updateState {
                $0.fileManagerState.queue.markResuming(transferId: transferId)
            }
            enqueueUpload(
                transferId: transferId,
                items: up.items,
                remoteDestDir: up.remoteDestDir,
                remoteSeparator: up.remoteSeparator,
                totalBytes: up.totalBytes,
                stagedCleanupDir: up.stagedCleanupDir
            )
            return true
        }
        if let dl = downloadSpec {
            guard engine.isFSChannelOpen(), engine.filesChannelBufferedAmount() != nil else { return false }
            registerApprovedDownload(
                transferId: transferId,
                localDir: dl.localDir,
                remotePaths: dl.remotePaths,
                baseCompletedFiles: dl.completedFiles,
                baseCompletedBytes: dl.completedBytes
            )
            engine.updateState {
                $0.fileManagerState.queue.markResuming(transferId: transferId)
            }
            let skipPaths = dl.completedRelPaths.sorted()
            let sent = engine.sendFSMessage(FSMessage(
                type: FSMessageType.download,
                requestId: Wire.newId(),
                paths: dl.remotePaths,
                transferId: transferId,
                skipRelPaths: skipPaths.isEmpty ? nil : skipPaths
            ))
            if !sent {
                removeApprovedDownload(transferId: transferId, clearResumable: false)
                engine.updateState {
                    $0.fileManagerState.queue.markFailed(
                        transferId: transferId,
                        error: FileManagerErrorText.channelNotOpen,
                        resumable: true
                    )
                }
                return false
            }
            return true
        }
        return false
    }

    func clearResumableSpecs(for transferIds: [String]) {
        let cleanupDirs: [String] = lock.withLock {
            var dirs: [String] = []
            for id in transferIds {
                if let removed = resumableUploads.removeValue(forKey: id),
                   let d = removed.stagedCleanupDir {
                    dirs.append(d)
                }
                resumableDownloads.removeValue(forKey: id)
                disconnectInterruptedIds.remove(id)
            }
            return dirs
        }
        for dir in cleanupDirs {
            PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(dir)
        }
    }

    func cancelTransfer(transferId: String) -> Bool {
        let (wasUpload, taskToCancel, cleanupDir) = lock.withLock { () -> (Bool, Task<Void, Never>?, String?) in
            recordCanceledTransferIdLocked(transferId)
            disconnectInterruptedIds.remove(transferId)
            failReasonByTransferId.removeValue(forKey: transferId)
            let removedUpload = resumableUploads.removeValue(forKey: transferId)
            resumableDownloads.removeValue(forKey: transferId)
            if activeUploadTransferId == transferId {
                return (true, activeUploadTask, removedUpload?.stagedCleanupDir)
            }
            if let idx = pendingUploads.firstIndex(where: { $0.transferId == transferId }) {
                pendingUploads.remove(at: idx)
                return (true, nil, removedUpload?.stagedCleanupDir)
            }
            activeDownloads.removeValue(forKey: transferId)
            return (false, nil, removedUpload?.stagedCleanupDir)
        }
        wakeResumeWaiters(for: transferId)
        taskToCancel?.cancel()
        PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(cleanupDir)
        if !wasUpload {
            rxQueue.async { [weak self] in
                guard let self else { return }
                var matched: [IncomingFileState] = []
                for (fid, inc) in self.rxIncomingFiles where inc.transferId == transferId || fid == transferId {
                    matched.append(inc)
                    self.rxIncomingFiles.removeValue(forKey: fid)
                    if !inc.resumeKey.isEmpty {
                        self.rxActiveResumeKeys.removeValue(forKey: inc.resumeKey)
                    }
                }
                self.deleteIncomingFilesOnRxQueue(matched)
            }
        }
        return wasUpload
    }

    func shouldEmitProgress(force: Bool) -> Bool {
        let now = ProcessInfo.processInfo.systemUptime
        return lock.withLock {
            if force || (now - lastProgressEmitUptime) >= 0.08 {
                lastProgressEmitUptime = now
                return true
            }
            return false
        }
    }
}
