import CryptoKit
import DeskPeerCore
import Foundation
import WebRTC

final class FileTransferCoordinator: @unchecked Sendable {
    private struct IncomingFileState {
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

    private struct PendingUploadBatch {
        let transferId: String
        let items: [LocalTransferItem]
        let remoteDestDir: String
        let remoteSeparator: String
        let totalBytes: Int64
    }

    private struct ResumableUploadSpec {
        let items: [LocalTransferItem]
        let remoteDestDir: String
        let remoteSeparator: String
        let totalBytes: Int64
        var completedRelPaths: Set<String>
    }

    private struct ResumableDownloadSpec {
        let remotePaths: [String]
        let localDir: URL
    }

    private static let maxCanceledTransferIds = 256
    private static let resumeQueryTimeoutNs: UInt64 = 5_000_000_000

    private weak var engine: WebRTCSessionEngine?
    private let lock = NSLock()
    private var closed = false
    private var incomingFiles: [String: IncomingFileState] = [:]
    private var activeResumeKeys: [String: String] = [:]
    private var approvedDownloadDirs: [String: URL] = [:]
    private var downloadCompletedBytes: [String: Int64] = [:]
    private var resumableUploads: [String: ResumableUploadSpec] = [:]
    private var resumableDownloads: [String: ResumableDownloadSpec] = [:]
    private var resumeWaiters: [String: CheckedContinuation<FSMessage?, Never>] = [:]
    private var canceledTransferIds: Set<String> = []
    private var canceledTransferOrder: [String] = []
    private var disconnectInterruptedIds: Set<String> = []
    private var failReasonByTransferId: [String: String] = [:]
    private var pendingUploads: [PendingUploadBatch] = []
    private var activeUploadTask: Task<Void, Never>?
    private var activeUploadTransferId: String?
    private var lastProgressEmitUptime: TimeInterval = 0

    init(engine: WebRTCSessionEngine) {
        self.engine = engine
    }

    private func recordCanceledTransferIdLocked(_ transferId: String) {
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

    private func isTransferCanceled(_ transferId: String) -> Bool {
        guard !transferId.isEmpty else { return false }
        return lock.withLock { canceledTransferIds.contains(transferId) }
    }

    private func takeFailReason(for transferId: String) -> String? {
        lock.withLock { failReasonByTransferId.removeValue(forKey: transferId) }
    }

    func activeResumeKeysSnapshot() -> Set<String> {
        lock.withLock { Set(activeResumeKeys.keys) }
    }

    private func isDisconnectInterrupted(_ transferId: String) -> Bool {
        guard !transferId.isEmpty else { return false }
        return lock.withLock { disconnectInterruptedIds.contains(transferId) }
    }

    private func isTransferResumableLocked(_ transferId: String) -> Bool {
        resumableUploads[transferId] != nil || resumableDownloads[transferId] != nil
    }

    private func checkpointState(_ state: IncomingFileState) {
        guard !state.resumeKey.isEmpty, let metaURL = state.metaURL else { return }
        try? state.fileHandle.synchronize()
        guard let tail = try? FileTransferResume.tailSHA256(handle: state.fileHandle, endOffset: state.received) else {
            return
        }
        let meta = ResumeMeta(
            resumeKey: state.resumeKey,
            name: state.fileName,
            relPath: state.manifest.relPath?.trimmingCharacters(in: .whitespacesAndNewlines),
            size: state.manifest.size,
            fingerprint: state.manifest.fingerprint?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "",
            received: state.received,
            tailSha256: tail,
            updatedAt: Wire.nowSeconds()
        )
        try? FileTransferResume.writeMetaAtomic(meta, to: metaURL)
    }

    private func flushPreserveResumable(_ files: [IncomingFileState]) {
        for inc in files {
            if !inc.resumeKey.isEmpty && inc.received > 0 {
                checkpointState(inc)
                try? inc.fileHandle.close()
            } else {
                try? inc.fileHandle.close()
                try? FileManager.default.removeItem(at: inc.tempURL)
                if let metaURL = inc.metaURL {
                    try? FileManager.default.removeItem(at: metaURL)
                }
            }
        }
    }

    private func deleteIncomingFiles(_ files: [IncomingFileState]) {
        for inc in files {
            try? inc.fileHandle.close()
            try? FileManager.default.removeItem(at: inc.tempURL)
            if let metaURL = inc.metaURL {
                try? FileManager.default.removeItem(at: metaURL)
            }
        }
    }

    func failAllResumeWaiters() {
        let waiters: [CheckedContinuation<FSMessage?, Never>] = lock.withLock {
            let list = Array(resumeWaiters.values)
            resumeWaiters.removeAll()
            return list
        }
        for cont in waiters {
            cont.resume(returning: nil)
        }
    }

    func handleResumeAck(_ msg: FSMessage) {
        let reqId = msg.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard !reqId.isEmpty else { return }
        let cont: CheckedContinuation<FSMessage?, Never>? = lock.withLock {
            resumeWaiters.removeValue(forKey: reqId)
        }
        cont?.resume(returning: msg)
    }

    func close() {
        let (task, activeIncoming, waiters) = lock.withLock { () -> (Task<Void, Never>?, [IncomingFileState], [CheckedContinuation<FSMessage?, Never>]) in
            closed = true
            let t = activeUploadTask
            activeUploadTask = nil
            activeUploadTransferId = nil
            pendingUploads.removeAll()
            let files = Array(incomingFiles.values)
            incomingFiles.removeAll()
            activeResumeKeys.removeAll()
            approvedDownloadDirs.removeAll()
            downloadCompletedBytes.removeAll()
            resumableUploads.removeAll()
            resumableDownloads.removeAll()
            let w = Array(resumeWaiters.values)
            resumeWaiters.removeAll()
            canceledTransferIds.removeAll()
            canceledTransferOrder.removeAll()
            disconnectInterruptedIds.removeAll()
            failReasonByTransferId.removeAll()
            return (t, files, w)
        }
        task?.cancel()
        for cont in waiters { cont.resume(returning: nil) }
        flushPreserveResumable(activeIncoming)
    }

    func handleChannelClosed(reason: String = FileManagerErrorText.channelClosed) {
        abortAllActiveTransfers(reason: reason, notifyHostForDownloads: false, preserveResumable: true)
    }

    func handleRemoteTransferError(_ errorText: String) {
        abortAllActiveTransfers(reason: errorText, notifyHostForDownloads: false, preserveResumable: false)
    }

    func handleFilesPermissionRevoked() {
        abortAllActiveTransfers(reason: FileManagerErrorText.permissionDisabled, notifyHostForDownloads: true, preserveResumable: false)
    }

    private func abortAllActiveTransfers(reason: String, notifyHostForDownloads: Bool, preserveResumable: Bool) {
        let (task, activeIncoming, abortedItems, downloadIdsToNotify, waiters) = lock.withLock {
            () -> (Task<Void, Never>?, [IncomingFileState], [(String, Bool)], [String], [CheckedContinuation<FSMessage?, Never>]) in
            let t = activeUploadTask
            var affected: [(String, Bool)] = []
            if let activeTid = activeUploadTransferId {
                let canRes = preserveResumable && isTransferResumableLocked(activeTid)
                affected.append((activeTid, canRes))
                if preserveResumable {
                    disconnectInterruptedIds.insert(activeTid)
                } else {
                    recordCanceledTransferIdLocked(activeTid)
                    resumableUploads.removeValue(forKey: activeTid)
                }
                failReasonByTransferId[activeTid] = reason
            }
            for batch in pendingUploads {
                let canRes = preserveResumable && isTransferResumableLocked(batch.transferId)
                affected.append((batch.transferId, canRes))
                if preserveResumable {
                    disconnectInterruptedIds.insert(batch.transferId)
                } else {
                    recordCanceledTransferIdLocked(batch.transferId)
                    resumableUploads.removeValue(forKey: batch.transferId)
                }
                failReasonByTransferId[batch.transferId] = reason
            }
            pendingUploads.removeAll()

            let files = Array(incomingFiles.values)
            incomingFiles.removeAll()
            activeResumeKeys.removeAll()
            var downloadIds = Array(approvedDownloadDirs.keys)
            for inc in files {
                let effectiveTid = inc.transferId.isEmpty ? inc.manifest.id : inc.transferId
                if !effectiveTid.isEmpty && !downloadIds.contains(effectiveTid) {
                    downloadIds.append(effectiveTid)
                }
            }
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
            let notifyIds = Array(approvedDownloadDirs.keys)
            approvedDownloadDirs.removeAll()
            downloadCompletedBytes.removeAll()
            if !preserveResumable {
                resumableUploads.removeAll()
                resumableDownloads.removeAll()
            }
            let w = Array(resumeWaiters.values)
            resumeWaiters.removeAll()
            return (t, files, affected, notifyIds, w)
        }
        task?.cancel()
        for cont in waiters { cont.resume(returning: nil) }
        if preserveResumable {
            flushPreserveResumable(activeIncoming)
        } else {
            deleteIncomingFiles(activeIncoming)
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
        var seen = Set<String>()
        engine.updateState {
            for (tid, canRes) in abortedItems where seen.insert(tid).inserted {
                $0.fileManagerState.queue.markFailed(transferId: tid, error: reason, resumable: canRes)
            }
            $0.fileManagerState.queue.failAllActive(error: reason, resumable: false)
        }
    }

    func failDownloadTransfer(transferId: String, error: String, notifyHost: Bool) {
        let incomingToClean: [IncomingFileState] = lock.withLock {
            if !transferId.isEmpty {
                recordCanceledTransferIdLocked(transferId)
                approvedDownloadDirs.removeValue(forKey: transferId)
                downloadCompletedBytes.removeValue(forKey: transferId)
                resumableDownloads.removeValue(forKey: transferId)
            }
            var matched: [IncomingFileState] = []
            for (fid, inc) in incomingFiles where !transferId.isEmpty && (inc.transferId == transferId || fid == transferId) {
                matched.append(inc)
                incomingFiles.removeValue(forKey: fid)
                if !inc.resumeKey.isEmpty {
                    activeResumeKeys.removeValue(forKey: inc.resumeKey)
                }
            }
            return matched
        }
        deleteIncomingFiles(incomingToClean)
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

    func registerApprovedDownload(transferId: String, localDir: URL, remotePaths: [String] = []) {
        lock.withLock {
            guard !closed else { return }
            approvedDownloadDirs[transferId] = localDir
            downloadCompletedBytes[transferId] = 0
            if !remotePaths.isEmpty {
                resumableDownloads[transferId] = ResumableDownloadSpec(remotePaths: remotePaths, localDir: localDir)
            }
            canceledTransferIds.remove(transferId)
            canceledTransferOrder.removeAll { $0 == transferId }
            disconnectInterruptedIds.remove(transferId)
            failReasonByTransferId.removeValue(forKey: transferId)
        }
    }

    func approvedDownloadDir(for transferId: String) -> URL? {
        lock.withLock {
            approvedDownloadDirs[transferId]
        }
    }

    func removeApprovedDownload(transferId: String, clearResumable: Bool = true) {
        lock.withLock {
            approvedDownloadDirs.removeValue(forKey: transferId)
            downloadCompletedBytes.removeValue(forKey: transferId)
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
        totalBytes: Int64
    ) {
        let shouldStart: Bool = lock.withLock {
            guard !closed else { return false }
            canceledTransferIds.remove(transferId)
            canceledTransferOrder.removeAll { $0 == transferId }
            disconnectInterruptedIds.remove(transferId)
            failReasonByTransferId.removeValue(forKey: transferId)
            if resumableUploads[transferId] == nil {
                resumableUploads[transferId] = ResumableUploadSpec(
                    items: items,
                    remoteDestDir: remoteDestDir,
                    remoteSeparator: remoteSeparator,
                    totalBytes: totalBytes,
                    completedRelPaths: []
                )
            }
            pendingUploads.append(PendingUploadBatch(
                transferId: transferId,
                items: items,
                remoteDestDir: remoteDestDir,
                remoteSeparator: remoteSeparator,
                totalBytes: totalBytes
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
                totalBytes: up.totalBytes
            )
            return true
        }
        if let dl = downloadSpec {
            guard engine.isFSChannelOpen(), engine.filesChannelBufferedAmount() != nil else { return false }
            registerApprovedDownload(transferId: transferId, localDir: dl.localDir, remotePaths: dl.remotePaths)
            engine.updateState {
                $0.fileManagerState.queue.markResuming(transferId: transferId)
            }
            let sent = engine.sendFSMessage(FSMessage(
                type: FSMessageType.download,
                requestId: Wire.newId(),
                paths: dl.remotePaths,
                transferId: transferId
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
        lock.withLock {
            for id in transferIds {
                resumableUploads.removeValue(forKey: id)
                resumableDownloads.removeValue(forKey: id)
                disconnectInterruptedIds.remove(id)
            }
        }
    }

    func cancelTransfer(transferId: String) -> Bool {
        let (wasUpload, taskToCancel, incomingToClean) = lock.withLock { () -> (Bool, Task<Void, Never>?, [IncomingFileState]) in
            recordCanceledTransferIdLocked(transferId)
            disconnectInterruptedIds.remove(transferId)
            failReasonByTransferId.removeValue(forKey: transferId)
            resumableUploads.removeValue(forKey: transferId)
            resumableDownloads.removeValue(forKey: transferId)
            if activeUploadTransferId == transferId {
                let t = activeUploadTask
                return (true, t, [])
            }
            if let idx = pendingUploads.firstIndex(where: { $0.transferId == transferId }) {
                pendingUploads.remove(at: idx)
                return (true, nil, [])
            }
            approvedDownloadDirs.removeValue(forKey: transferId)
            downloadCompletedBytes.removeValue(forKey: transferId)
            var matched: [IncomingFileState] = []
            for (fid, inc) in incomingFiles where inc.transferId == transferId || fid == transferId {
                matched.append(inc)
                incomingFiles.removeValue(forKey: fid)
                if !inc.resumeKey.isEmpty {
                    activeResumeKeys.removeValue(forKey: inc.resumeKey)
                }
            }
            return (false, nil, matched)
        }
        taskToCancel?.cancel()
        deleteIncomingFiles(incomingToClean)
        return wasUpload
    }

    // MARK: - Upload Runner

    private func pumpNextUpload() {
        let batch: PendingUploadBatch? = lock.withLock {
            guard !closed, activeUploadTransferId == nil, activeUploadTask == nil, !pendingUploads.isEmpty else { return nil }
            let next = pendingUploads.removeFirst()
            activeUploadTransferId = next.transferId
            return next
        }
        guard let batch else { return }
        let task = Task.detached(priority: .userInitiated) { [weak self] in
            guard let self else { return }
            await self.runUploadBatch(batch)
            self.lock.withLock {
                if self.activeUploadTransferId == batch.transferId {
                    self.activeUploadTask = nil
                    self.activeUploadTransferId = nil
                }
            }
            self.pumpNextUpload()
        }
        var shouldCancelTask = false
        lock.withLock {
            if closed {
                shouldCancelTask = true
            } else if activeUploadTransferId == batch.transferId {
                activeUploadTask = task
                if canceledTransferIds.contains(batch.transferId) {
                    shouldCancelTask = true
                }
            }
        }
        if shouldCancelTask {
            task.cancel()
        }
    }

    private func runUploadBatch(_ batch: PendingUploadBatch) async {
        guard let engine else { return }
        let tid = batch.transferId
        engine.updateState {
            $0.fileManagerState.queue.markRunning(transferId: tid)
        }

        let fileItems = batch.items.filter { !$0.isDir }
        let emptyDirs = batch.items.filter { $0.isDir }

        if !emptyDirs.isEmpty {
            guard engine.hasFilesPermission() else {
                let err = FileManagerErrorText.permissionDisabled
                engine.updateState {
                    $0.fileManagerState.queue.markFailed(transferId: tid, error: err)
                    $0.fileManagerState.bannerError = err
                }
                return
            }
            guard engine.isFSChannelOpen() else {
                let err = FileManagerErrorText.channelNotOpen
                engine.updateState {
                    $0.fileManagerState.queue.markFailed(transferId: tid, error: err)
                    $0.fileManagerState.bannerError = err
                }
                return
            }
            let dirsToCreate = deduplicatedMkdirSteps(
                baseDir: batch.remoteDestDir,
                relPaths: emptyDirs.map(\.relPath),
                separator: batch.remoteSeparator
            )
            for step in dirsToCreate {
                if Task.isCancelled || engine.isClosed() || isTransferCanceled(tid) {
                    finishAbortedUpload(transferId: tid, engine: engine)
                    return
                }
                guard engine.hasFilesPermission() else {
                    let err = FileManagerErrorText.permissionDisabled
                    engine.updateState {
                        $0.fileManagerState.queue.markFailed(transferId: tid, error: err)
                        $0.fileManagerState.bannerError = err
                    }
                    return
                }
                let reqId = Wire.newId()
                engine.registerInternalBatchMkdir(requestId: reqId)
                let sent = engine.sendFSMessage(FSMessage(
                    type: FSMessageType.mkdir,
                    requestId: reqId,
                    path: step.parent,
                    name: step.name
                ))
                if !sent {
                    _ = engine.consumeInternalBatchMkdir(requestId: reqId)
                    let err = FileManagerErrorText.channelNotOpen
                    engine.updateState {
                        $0.fileManagerState.queue.markFailed(transferId: tid, error: err)
                        $0.fileManagerState.bannerError = err
                    }
                    return
                }
            }
        }

        var completedBytesBeforeCurrent: Int64 = 0
        for item in fileItems {
            let alreadyDone: Bool = lock.withLock {
                resumableUploads[tid]?.completedRelPaths.contains(item.relPath) == true
            }
            if alreadyDone {
                completedBytesBeforeCurrent += item.size
                let snapshotCompleted = completedBytesBeforeCurrent
                engine.updateState {
                    $0.fileManagerState.queue.markFileCompleted(
                        transferId: tid,
                        completedBytesTotal: snapshotCompleted
                    )
                }
                continue
            }
            if Task.isCancelled || engine.isClosed() || isTransferCanceled(tid) {
                finishAbortedUpload(transferId: tid, engine: engine)
                return
            }
            guard engine.hasFilesPermission() else {
                let err = FileManagerErrorText.permissionDisabled
                engine.updateState {
                    $0.fileManagerState.queue.markFailed(transferId: tid, error: err, resumable: false)
                    $0.fileManagerState.bannerError = err
                }
                return
            }
            do {
                try await streamSingleFile(
                    item: item,
                    transferId: tid,
                    remoteDestDir: batch.remoteDestDir,
                    completedBytesBeforeCurrent: completedBytesBeforeCurrent,
                    batchTotalBytes: batch.totalBytes,
                    engine: engine
                )
                lock.withLock {
                    resumableUploads[tid]?.completedRelPaths.insert(item.relPath)
                }
                completedBytesBeforeCurrent += item.size
                let snapshotCompleted = completedBytesBeforeCurrent
                engine.updateState {
                    $0.fileManagerState.queue.markFileCompleted(
                        transferId: tid,
                        completedBytesTotal: snapshotCompleted
                    )
                }
            } catch is CancellationError {
                finishAbortedUpload(transferId: tid, engine: engine)
                return
            } catch {
                let errText = error.localizedDescription.isEmpty
                    ? FileManagerErrorText.localized(code: nil, fallback: nil)
                    : error.localizedDescription
                let canRes = lock.withLock { isTransferResumableLocked(tid) }
                engine.updateState {
                    $0.fileManagerState.queue.markFailed(transferId: tid, error: errText, resumable: canRes)
                    $0.fileManagerState.bannerError = errText
                }
                return
            }
        }

        if Task.isCancelled || engine.isClosed() || isTransferCanceled(tid) {
            finishAbortedUpload(transferId: tid, engine: engine)
            return
        }
        lock.withLock {
            resumableUploads.removeValue(forKey: tid)
            disconnectInterruptedIds.remove(tid)
        }
        engine.updateState {
            $0.fileManagerState.queue.markCompleted(transferId: tid)
        }
        engine.refreshRemoteDirIfMatches(batch.remoteDestDir)
    }

    private func finishAbortedUpload(transferId: String, engine: WebRTCSessionEngine) {
        let canRes = lock.withLock { disconnectInterruptedIds.contains(transferId) && isTransferResumableLocked(transferId) }
        if let reason = takeFailReason(for: transferId) {
            engine.updateState {
                $0.fileManagerState.queue.markFailed(transferId: transferId, error: reason, resumable: canRes)
            }
        } else if canRes {
            engine.updateState {
                $0.fileManagerState.queue.markFailed(transferId: transferId, error: FileManagerErrorText.channelClosed, resumable: true)
            }
        } else {
            engine.updateState {
                $0.fileManagerState.queue.markCanceled(transferId: transferId)
            }
        }
    }

    private func deduplicatedMkdirSteps(
        baseDir: String,
        relPaths: [String],
        separator: String
    ) -> [(parent: String, name: String)] {
        let sep = separator == "\\" ? "\\" : "/"
        var seen: Set<String> = []
        var steps: [(depth: Int, order: Int, parent: String, name: String)] = []
        var orderCounter = 0

        for rawRel in relPaths {
            guard let safeRel = FileTransferSafety.safeRelPath(rawRel) else { continue }
            var parent = baseDir
            for (depth, seg) in safeRel.split(separator: "/").map(String.init).enumerated() {
                let full = parent.hasSuffix(sep) ? (parent + seg) : (parent + sep + seg)
                let key = (sep == "\\") ? full.lowercased() : full
                if seen.insert(key).inserted {
                    steps.append((depth: depth, order: orderCounter, parent: parent, name: seg))
                    orderCounter += 1
                }
                parent = full
            }
        }
        steps.sort { a, b in
            if a.depth != b.depth { return a.depth < b.depth }
            return a.order < b.order
        }
        return steps.map { ($0.parent, $0.name) }
    }

    private func queryResumeFromHost(
        transferId: String,
        remoteDestDir: String,
        relPath: String,
        fileName: String,
        size: Int64,
        fingerprint: String,
        engine: WebRTCSessionEngine
    ) async -> ResumeProbeResult? {
        guard engine.isFSChannelOpen() else { return nil }
        let reqId = Wire.newId()
        let ack: FSMessage? = await withCheckedContinuation { cont in
            let registered: Bool = lock.withLock {
                guard !closed else { return false }
                resumeWaiters[reqId] = cont
                return true
            }
            guard registered else {
                cont.resume(returning: nil)
                return
            }
            let sent = engine.sendFSMessage(FSMessage(
                type: FSMessageType.resumeQuery,
                requestId: reqId,
                name: fileName,
                transferId: transferId,
                fingerprint: fingerprint,
                fileSize: size,
                destDir: remoteDestDir,
                relPath: relPath
            ))
            if !sent {
                let removed = lock.withLock { resumeWaiters.removeValue(forKey: reqId) }
                removed?.resume(returning: nil)
                return
            }
            Task.detached { [weak self] in
                try? await Task.sleep(nanoseconds: Self.resumeQueryTimeoutNs)
                guard let self else { return }
                let timedOut = self.lock.withLock { self.resumeWaiters.removeValue(forKey: reqId) }
                timedOut?.resume(returning: nil)
            }
        }
        guard let ack, ack.isOK,
              let key = ack.resumeKey?.trimmingCharacters(in: .whitespacesAndNewlines),
              FileTransferSafety.isValidFileId(key) else {
            return nil
        }
        return ResumeProbeResult(
            resumeKey: key,
            resumeOffset: max(Int64(0), ack.resumeOffset ?? 0),
            tailSha256: ack.tailSha256 ?? ""
        )
    }

    private func streamSingleFile(
        item: LocalTransferItem,
        transferId: String,
        remoteDestDir: String,
        completedBytesBeforeCurrent: Int64,
        batchTotalBytes: Int64,
        engine: WebRTCSessionEngine
    ) async throws {
        let fileURL = URL(fileURLWithPath: item.localPath)
        let attrs = try FileManager.default.attributesOfItem(atPath: fileURL.path)
        let size = (attrs[.size] as? NSNumber)?.int64Value ?? item.size
        let maxLimit = engine.peerSupportsFSCapability(FSCapability.largeFiles)
            ? FileTransferWire.maxFileSize
            : FileTransferWire.legacyMaxFileSize
        guard size >= 0 && size <= maxLimit else {
            throw LocalSandboxFSError.fileTooLarge(item.relPath)
        }
        let modDate = (attrs[.modificationDate] as? Date) ?? Date()
        let modFormatter = ISO8601DateFormatter()
        modFormatter.formatOptions = [.withInternetDateTime]

        let useStreaming = engine.peerSupportsFSCapability(FSCapability.streamingSHA256)
        let fileId = Wire.newId()
        let fileName = fileURL.lastPathComponent
        var shaHex = ""
        var startOffset: Int64 = 0
        var resumeKey: String? = nil
        var fingerprint: String? = nil

        if useStreaming {
            let fp = try FileTransferResume.fastFingerprint(url: fileURL, expectedSize: size)
            fingerprint = fp
            if size > 0 && engine.peerSupportsFSCapability(FSCapability.resumeV1) {
                if let probe = await queryResumeFromHost(
                    transferId: transferId,
                    remoteDestDir: remoteDestDir,
                    relPath: item.relPath,
                    fileName: fileName,
                    size: size,
                    fingerprint: fp,
                    engine: engine
                ) {
                    resumeKey = probe.resumeKey
                    if probe.resumeOffset > 0 && probe.resumeOffset < size && !probe.tailSha256.isEmpty {
                        if let localTail = try? FileTransferResume.tailSHA256(url: fileURL, endOffset: probe.resumeOffset),
                           localTail.lowercased() == probe.tailSha256.lowercased() {
                            startOffset = probe.resumeOffset
                        }
                    }
                }
            }
        } else {
            shaHex = try computeSHA256(url: fileURL, expectedSize: size)
        }

        try Task.checkCancellation()
        if engine.isClosed() || isTransferCanceled(transferId) {
            throw CancellationError()
        }
        guard engine.hasFilesPermission() else {
            throw LocalSandboxFSError.ioFailed(FileManagerErrorText.permissionDisabled)
        }

        let manifest = FileTransferManifest(
            id: fileId,
            name: fileName,
            size: size,
            sha256: shaHex,
            modified: modFormatter.string(from: modDate),
            destDir: remoteDestDir,
            relPath: item.relPath,
            transferId: transferId,
            offset: startOffset > 0 ? startOffset : nil,
            resumeKey: resumeKey,
            fingerprint: fingerprint
        )

        let manifestFrame = try FileTransferWire.encodeManifest(manifest)
        guard engine.sendFilesBinaryFrame(manifestFrame) else {
            throw LocalSandboxFSError.ioFailed(FileManagerErrorText.channelNotOpen)
        }

        engine.updateState {
            $0.fileManagerState.queue.updateProgress(
                transferId: transferId,
                transferredBytes: completedBytesBeforeCurrent + startOffset,
                totalBytes: batchTotalBytes,
                currentFileName: fileName
            )
        }

        let handle = try FileHandle(forReadingFrom: fileURL)
        defer { try? handle.close() }
        if startOffset > 0 {
            try handle.seek(toOffset: UInt64(startOffset))
        }

        var rangeHasher = SHA256()
        var offset: Int64 = startOffset
        do {
            while offset < size {
                if Task.isCancelled || engine.isClosed() || isTransferCanceled(transferId) {
                    throw CancellationError()
                }
                guard engine.hasFilesPermission() else {
                    throw LocalSandboxFSError.ioFailed(FileManagerErrorText.permissionDisabled)
                }

                while true {
                    if Task.isCancelled || engine.isClosed() || isTransferCanceled(transferId) {
                        throw CancellationError()
                    }
                    guard engine.hasFilesPermission() else {
                        throw LocalSandboxFSError.ioFailed(FileManagerErrorText.permissionDisabled)
                    }
                    guard let buffered = engine.filesChannelBufferedAmount() else {
                        throw LocalSandboxFSError.ioFailed(FileManagerErrorText.channelClosed)
                    }
                    if buffered <= FileTransferWire.maxBufferedBytes {
                        break
                    }
                    try await Task.sleep(nanoseconds: 10_000_000)
                }

                let remaining = Int(min(Int64(FileTransferWire.chunkSize), size - offset))
                let chunkOffset = offset
                let sentCount: Int = try autoreleasepool {
                    let chunkData = try readChunk(from: handle, count: remaining)
                    if chunkData.isEmpty { return 0 }
                    if useStreaming {
                        rangeHasher.update(data: chunkData)
                    }
                    let chunkFrame = try FileTransferWire.encodeChunk(id: fileId, offset: chunkOffset, payload: chunkData)
                    guard engine.sendFilesBinaryFrame(chunkFrame) else {
                        throw LocalSandboxFSError.ioFailed(FileManagerErrorText.channelClosed)
                    }
                    return chunkData.count
                }
                if sentCount == 0 { break }

                offset += Int64(sentCount)
                let curTotalSent = completedBytesBeforeCurrent + offset
                if shouldEmitProgress(force: offset >= size) {
                    engine.updateState {
                        $0.fileManagerState.queue.updateProgress(
                            transferId: transferId,
                            transferredBytes: curTotalSent,
                            totalBytes: batchTotalBytes,
                            currentFileName: fileName
                        )
                    }
                }
            }
            guard offset == size else {
                throw LocalSandboxFSError.ioFailed(FileManagerErrorText.fileIncomplete)
            }
            let comp: FileTransferComplete
            if useStreaming {
                let digestHex = rangeHasher.finalize().map { String(format: "%02x", $0) }.joined()
                comp = FileTransferComplete(
                    id: fileId,
                    sha256: startOffset == 0 ? digestHex : nil,
                    rangeSha256: startOffset > 0 ? digestHex : nil
                )
            } else {
                comp = FileTransferComplete(id: fileId)
            }
            let completeFrame = try FileTransferWire.encodeComplete(comp)
            guard engine.sendFilesBinaryFrame(completeFrame) else {
                throw LocalSandboxFSError.ioFailed(FileManagerErrorText.channelClosed)
            }
        } catch {
            if !isDisconnectInterrupted(transferId),
               engine.filesChannelBufferedAmount() != nil,
               let cancelFrame = try? FileTransferWire.encodeCancel(FileTransferCancel(id: fileId, reason: error.localizedDescription)) {
                _ = engine.sendFilesBinaryFrame(cancelFrame)
            }
            throw error
        }
    }

    private func computeSHA256(url: URL, expectedSize: Int64) throws -> String {
        let handle = try FileHandle(forReadingFrom: url)
        defer { try? handle.close() }
        var hasher = SHA256()
        var hashed: Int64 = 0
        while hashed < expectedSize {
            try Task.checkCancellation()
            let count = Int(min(Int64(FileTransferWire.chunkSize), expectedSize - hashed))
            let readCount: Int = try autoreleasepool {
                let chunk = try readChunk(from: handle, count: count)
                if chunk.isEmpty { return 0 }
                hasher.update(data: chunk)
                return chunk.count
            }
            if readCount == 0 { break }
            hashed += Int64(readCount)
        }
        guard hashed == expectedSize else {
            throw LocalSandboxFSError.ioFailed(FileManagerErrorText.fileIncomplete)
        }
        return hasher.finalize().map { String(format: "%02x", $0) }.joined()
    }

    private func readChunk(from handle: FileHandle, count: Int) throws -> Data {
        if let data = try handle.read(upToCount: count) {
            return data
        }
        return Data()
    }

    // MARK: - Incoming File Receiver

    func handleIncomingFrame(_ data: Data) {
        guard let frame = try? FileTransferWire.decodeFrame(data) else { return }
        switch frame {
        case .manifest(let manifest):
            handleIncomingManifest(manifest)
        case .chunk(let id, let offset, let payload):
            handleIncomingChunk(id: id, offset: offset, payload: payload)
        case .complete(let complete):
            handleIncomingComplete(complete)
        case .cancel(let cancel):
            handleIncomingCancel(cancel)
        }
    }

    private func handleIncomingManifest(_ manifest: FileTransferManifest) {
        guard let engine else { return }
        // Fail-closed: reject any non-empty purpose (e.g. clipboard or unknown automated transfers).
        let purpose = manifest.purpose?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !purpose.isEmpty {
            return
        }
        guard engine.hasFilesPermission() else {
            return
        }
        let tid = manifest.transferId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !tid.isEmpty && isTransferCanceled(tid) {
            return
        }

        // Security invariant: NEVER trust remote manifest.destDir, and NEVER accept unrecognized non-empty transferIds!
        let approvedBase: URL
        if !tid.isEmpty {
            guard let mapped = approvedDownloadDir(for: tid) else {
                return
            }
            approvedBase = mapped
        } else {
            approvedBase = LocalSandboxFS.downloadsURL
        }

        func failDownload(_ msg: String) {
            failDownloadTransfer(transferId: tid, error: msg, notifyHost: !tid.isEmpty)
        }

        let reqOffset = manifest.resolvedOffset
        let rawRK = manifest.resumeKey?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let rawFP = manifest.fingerprint?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let shaTrimmed = manifest.sha256.trimmingCharacters(in: .whitespacesAndNewlines)
        guard FileTransferSafety.isValidFileId(manifest.id),
              manifest.size >= 0 && manifest.size <= FileTransferWire.maxFileSize,
              reqOffset >= 0 && reqOffset <= manifest.size,
              (rawRK.isEmpty || FileTransferSafety.isValidFileId(rawRK)),
              (rawFP.isEmpty || FileTransferResume.isValidFingerprint(rawFP)),
              (reqOffset == 0 || (!rawRK.isEmpty && !rawFP.isEmpty && shaTrimmed.isEmpty)),
              (shaTrimmed.isEmpty || FileTransferSafety.isValidSHA256Hex(shaTrimmed)),
              let safeBaseName = FileTransferSafety.safeName(manifest.name) else {
            failDownload(FileManagerErrorText.invalidFileName)
            return
        }

        guard FileTransferSafety.isPathInsideContainer(approvedBase, container: LocalSandboxFS.documentsURL) else {
            failDownload(FileManagerErrorText.invalidRelPath)
            return
        }

        var targetDir = approvedBase
        var finalFileName = safeBaseName
        let rawRel = manifest.relPath?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !rawRel.isEmpty {
            guard let cleanRel = FileTransferSafety.safeRelPath(rawRel) else {
                failDownload(FileManagerErrorText.invalidRelPath)
                return
            }
            let parts = cleanRel.split(separator: "/").map(String.init)
            if let last = parts.last {
                finalFileName = last
            }
            if parts.count > 1 {
                for seg in parts.dropLast() {
                    targetDir = targetDir.appendingPathComponent(seg, isDirectory: true)
                }
            }
        }

        guard FileTransferSafety.isPathInsideContainer(targetDir, container: approvedBase),
              FileTransferSafety.isPathInsideContainer(targetDir, container: LocalSandboxFS.documentsURL) else {
            failDownload(FileManagerErrorText.invalidRelPath)
            return
        }

        // Dynamic storage free-space guard (remaining + activeRemaining + 128 MiB headroom).
        let activeRemaining: Int64 = lock.withLock {
            incomingFiles.values.reduce(0) { acc, st in acc + max(Int64(0), st.manifest.size - st.received) }
        }
        let needed = max(Int64(0), manifest.size - reqOffset) + activeRemaining
        if needed > 0, let freeBytes = FileTransferResume.availableDiskSpace(at: targetDir) {
            let required = needed + FileTransferWire.resumeFreeSpaceHeadroom
            if required < needed || freeBytes < required {
                failDownload(FileManagerErrorText.insufficientDiskSpace)
                return
            }
        }

        let fm = FileManager.default
        do {
            try fm.createDirectory(at: targetDir, withIntermediateDirectories: true)
            let isResumable = !rawRK.isEmpty || !rawFP.isEmpty
            let tempURL: URL
            let metaURL: URL?
            let resolvedKey: String
            let handle: FileHandle
            let startOffset: Int64

            if isResumable {
                var key = rawRK.lowercased()
                if !rawFP.isEmpty {
                    let canonical = FileTransferResume.computeResumeKey(
                        targetDir: targetDir,
                        fileName: finalFileName,
                        size: manifest.size,
                        fingerprint: rawFP
                    )
                    if !key.isEmpty && key != canonical {
                        if reqOffset > 0 {
                            failDownload(FileManagerErrorText.fileIncomplete)
                            return
                        }
                        key = canonical
                    } else if key.isEmpty {
                        key = canonical
                    }
                }
                guard let part = FileTransferResume.partURL(in: targetDir, resumeKey: key),
                      let meta = FileTransferResume.metaURL(in: targetDir, resumeKey: key),
                      FileTransferSafety.isPathInsideContainer(part, container: targetDir),
                      FileTransferSafety.isPathInsideContainer(part, container: approvedBase),
                      FileTransferSafety.isPathInsideContainer(part, container: LocalSandboxFS.documentsURL) else {
                    failDownload(FileManagerErrorText.invalidRelPath)
                    return
                }
                let conflict: Bool = lock.withLock { activeResumeKeys[key] != nil }
                if conflict {
                    failDownload(FileManagerErrorText.resumeConflict)
                    return
                }
                if reqOffset > 0 {
                    guard let existingMeta = FileTransferResume.readMeta(from: meta),
                          existingMeta.version == ResumeMeta.currentVersion,
                          existingMeta.resumeKey.lowercased() == key,
                          existingMeta.size == manifest.size,
                          existingMeta.fingerprint == rawFP,
                          existingMeta.received >= reqOffset,
                          let partAttrs = try? fm.attributesOfItem(atPath: part.path),
                          let partLen = (partAttrs[.size] as? NSNumber)?.int64Value,
                          partLen >= reqOffset else {
                        failDownload(FileManagerErrorText.fileIncomplete)
                        return
                    }
                    let fh = try FileHandle(forUpdating: part)
                    if partLen > reqOffset {
                        try fh.truncate(atOffset: UInt64(reqOffset))
                    }
                    try fh.seek(toOffset: UInt64(reqOffset))
                    handle = fh
                    startOffset = reqOffset
                } else {
                    _ = fm.createFile(atPath: part.path, contents: nil)
                    let fh = try FileHandle(forUpdating: part)
                    try fh.truncate(atOffset: 0)
                    let initMeta = ResumeMeta(
                        resumeKey: key,
                        name: finalFileName,
                        relPath: rawRel.isEmpty ? nil : rawRel,
                        size: manifest.size,
                        fingerprint: rawFP,
                        received: 0,
                        updatedAt: Wire.nowSeconds()
                    )
                    try FileTransferResume.writeMetaAtomic(initMeta, to: meta)
                    handle = fh
                    startOffset = 0
                }
                tempURL = part
                metaURL = meta
                resolvedKey = key
            } else {
                let localPartId = Wire.newId()
                let part = targetDir.appendingPathComponent(".deskpeer-\(localPartId).part").standardizedFileURL
                guard FileTransferSafety.isPathInsideContainer(part, container: targetDir),
                      FileTransferSafety.isPathInsideContainer(part, container: approvedBase),
                      FileTransferSafety.isPathInsideContainer(part, container: LocalSandboxFS.documentsURL) else {
                    failDownload(FileManagerErrorText.invalidRelPath)
                    return
                }
                _ = fm.createFile(atPath: part.path, contents: nil)
                handle = try FileHandle(forWritingTo: part)
                tempURL = part
                metaURL = nil
                resolvedKey = ""
                startOffset = 0
            }

            let state = IncomingFileState(
                manifest: manifest,
                transferId: tid,
                targetDir: targetDir,
                fileName: finalFileName,
                tempURL: tempURL,
                metaURL: metaURL,
                resumeKey: resolvedKey,
                fileHandle: handle,
                streamingHash: shaTrimmed.isEmpty,
                startOffset: startOffset,
                received: startOffset,
                lastCheckpoint: startOffset,
                hasher: SHA256()
            )
            let inserted: Bool = lock.withLock {
                guard !closed,
                      (tid.isEmpty || (!canceledTransferIds.contains(tid) && approvedDownloadDirs[tid] != nil)),
                      incomingFiles[manifest.id] == nil,
                      incomingFiles.count < 16,
                      (resolvedKey.isEmpty || activeResumeKeys[resolvedKey] == nil) else {
                    return false
                }
                incomingFiles[manifest.id] = state
                if !resolvedKey.isEmpty {
                    activeResumeKeys[resolvedKey] = manifest.id
                }
                return true
            }
            if !inserted {
                try? handle.close()
                if startOffset == 0 {
                    try? fm.removeItem(at: tempURL)
                    if let metaURL { try? fm.removeItem(at: metaURL) }
                }
                return
            }
            let effectiveTid = tid.isEmpty ? manifest.id : tid
            let displayFileName = finalFileName
            let destLabel = LocalSandboxFS.displayLabel(for: approvedBase.path)
            let baseBytes = lock.withLock { downloadCompletedBytes[effectiveTid] ?? 0 }
            engine.updateState {
                if tid.isEmpty && !$0.fileManagerState.queue.jobs.contains(where: { $0.id == effectiveTid }) {
                    $0.fileManagerState.queue.enqueue(FileTransferJob(
                        id: effectiveTid,
                        direction: .download,
                        title: displayFileName,
                        fileCount: 1,
                        transferredBytes: startOffset,
                        totalBytes: manifest.size,
                        currentFileName: displayFileName,
                        destSummary: destLabel,
                        status: .running
                    ))
                } else {
                    $0.fileManagerState.queue.markRunning(transferId: effectiveTid, currentFileName: displayFileName)
                    if startOffset > 0 {
                        $0.fileManagerState.queue.updateProgress(
                            transferId: effectiveTid,
                            transferredBytes: baseBytes + startOffset,
                            currentFileName: displayFileName
                        )
                    }
                }
            }
        } catch {
            failDownload(error.localizedDescription)
        }
    }

    private func handleIncomingChunk(id: String, offset: Int64, payload: Data) {
        guard let engine else { return }
        enum ChunkOutcome {
            case ok(transferId: String, fileName: String, totalBytesSoFar: Int64, forceEmit: Bool)
            case failed(transferId: String, notifyHost: Bool, message: String, filesToClean: [IncomingFileState])
            case ignore
        }

        let outcome: ChunkOutcome = lock.withLock {
            guard !closed, var state = incomingFiles[id] else { return .ignore }
            let rawTid = state.transferId
            let effectiveTid = rawTid.isEmpty ? id : rawTid

            func failLocked(_ message: String) -> ChunkOutcome {
                incomingFiles.removeValue(forKey: id)
                if !state.resumeKey.isEmpty {
                    activeResumeKeys.removeValue(forKey: state.resumeKey)
                }
                var toClean = [state]
                if !rawTid.isEmpty {
                    recordCanceledTransferIdLocked(rawTid)
                    approvedDownloadDirs.removeValue(forKey: rawTid)
                    downloadCompletedBytes.removeValue(forKey: rawTid)
                    resumableDownloads.removeValue(forKey: rawTid)
                    for (fid, inc) in incomingFiles where inc.transferId == rawTid {
                        toClean.append(inc)
                        incomingFiles.removeValue(forKey: fid)
                        if !inc.resumeKey.isEmpty {
                            activeResumeKeys.removeValue(forKey: inc.resumeKey)
                        }
                    }
                } else {
                    downloadCompletedBytes.removeValue(forKey: id)
                }
                return .failed(transferId: effectiveTid, notifyHost: !rawTid.isEmpty, message: message, filesToClean: toClean)
            }

            if offset != state.received || payload.isEmpty || state.received + Int64(payload.count) > state.manifest.size {
                return failLocked(FileManagerErrorText.fileIncomplete)
            }
            do {
                try state.fileHandle.seek(toOffset: UInt64(offset))
                try state.fileHandle.write(contentsOf: payload)
            } catch {
                return failLocked(error.localizedDescription)
            }
            state.hasher.update(data: payload)
            state.received += Int64(payload.count)
            if !state.resumeKey.isEmpty && state.received - state.lastCheckpoint >= FileTransferWire.resumeCheckpointBytes {
                checkpointState(state)
                state.lastCheckpoint = state.received
            }
            incomingFiles[id] = state
            let baseBytes = downloadCompletedBytes[effectiveTid] ?? 0
            return .ok(
                transferId: effectiveTid,
                fileName: state.fileName,
                totalBytesSoFar: baseBytes + state.received,
                forceEmit: state.received >= state.manifest.size
            )
        }

        switch outcome {
        case .ignore:
            break
        case .failed(let tid, let notifyHost, let msg, let filesToClean):
            deleteIncomingFiles(filesToClean)
            if notifyHost && !tid.isEmpty {
                _ = engine.sendFSMessage(FSMessage(
                    type: FSMessageType.cancelTransfer,
                    requestId: Wire.newId(),
                    transferId: tid
                ))
            }
            engine.updateState {
                $0.fileManagerState.queue.markFailed(transferId: tid, error: msg, resumable: false)
                $0.fileManagerState.bannerError = msg
            }
        case .ok(let tid, let fileName, let totalSoFar, let force):
            if shouldEmitProgress(force: force) {
                engine.updateState {
                    $0.fileManagerState.queue.updateProgress(
                        transferId: tid,
                        transferredBytes: totalSoFar,
                        currentFileName: fileName
                    )
                }
            }
        }
    }

    private func handleIncomingComplete(_ complete: FileTransferComplete) {
        guard let engine else { return }
        let removed: IncomingFileState? = lock.withLock {
            let st = incomingFiles.removeValue(forKey: complete.id)
            if let st, !st.resumeKey.isEmpty {
                activeResumeKeys.removeValue(forKey: st.resumeKey)
            }
            return st
        }
        guard let state = removed else { return }
        let rawTid = state.transferId
        let tid = rawTid.isEmpty ? complete.id : rawTid

        func removeArtifacts() {
            try? FileManager.default.removeItem(at: state.tempURL)
            if let metaURL = state.metaURL {
                try? FileManager.default.removeItem(at: metaURL)
            }
        }

        do {
            if !state.resumeKey.isEmpty {
                try? state.fileHandle.synchronize()
            }
            try state.fileHandle.close()
            guard state.received == state.manifest.size else {
                removeArtifacts()
                throw LocalSandboxFSError.ioFailed(FileManagerErrorText.fileIncomplete)
            }
            let sum = state.hasher.finalize().map { String(format: "%02x", $0) }.joined()
            let expectedChecksum: String
            if !state.streamingHash {
                expectedChecksum = state.manifest.sha256
            } else if state.startOffset == 0 {
                expectedChecksum = complete.sha256 ?? ""
            } else {
                expectedChecksum = complete.rangeSha256 ?? ""
            }
            guard FileTransferSafety.isValidSHA256Hex(expectedChecksum),
                  sum.lowercased() == expectedChecksum.lowercased() else {
                removeArtifacts()
                throw LocalSandboxFSError.ioFailed(FileManagerErrorText.checksumMismatch)
            }
            let destURL = FileTransferSafety.uniqueDestinationURL(in: state.targetDir, fileName: state.fileName)
            guard FileTransferSafety.isPathInsideContainer(destURL, container: state.targetDir),
                  FileTransferSafety.isPathInsideContainer(destURL, container: LocalSandboxFS.documentsURL) else {
                removeArtifacts()
                throw LocalSandboxFSError.outsideSandbox
            }
            try FileManager.default.moveItem(at: state.tempURL, to: destURL)
            if let metaURL = state.metaURL {
                try? FileManager.default.removeItem(at: metaURL)
            }
            let newCompletedTotal: Int64 = lock.withLock {
                if rawTid.isEmpty {
                    downloadCompletedBytes.removeValue(forKey: tid)
                    return state.received
                }
                let updated = (downloadCompletedBytes[tid] ?? 0) + state.received
                downloadCompletedBytes[tid] = updated
                return updated
            }
            engine.updateState {
                $0.fileManagerState.queue.markFileCompleted(transferId: tid, completedBytesTotal: newCompletedTotal)
                let finished = $0.fileManagerState.queue.jobs.first(where: { $0.id == tid })?.status == .completed
                if finished {
                    self.removeApprovedDownload(transferId: tid)
                }
            }
            engine.refreshLocalDir()
        } catch {
            removeArtifacts()
            let msg = error.localizedDescription
            failDownloadTransfer(transferId: tid, error: msg, notifyHost: !rawTid.isEmpty)
        }
    }

    private func handleIncomingCancel(_ cancel: FileTransferCancel) {
        guard let engine else { return }
        let isDisconnect = cancel.reason?.trimmingCharacters(in: .whitespacesAndNewlines) == FileTransferWire.cancelReasonDisconnect
        let (removed, siblingsToClean): (IncomingFileState?, [IncomingFileState]) = lock.withLock {
            guard let state = incomingFiles.removeValue(forKey: cancel.id) else {
                return (nil, [])
            }
            if !state.resumeKey.isEmpty {
                activeResumeKeys.removeValue(forKey: state.resumeKey)
            }
            let rawTid = state.transferId
            let tid = rawTid.isEmpty ? cancel.id : rawTid
            var siblings: [IncomingFileState] = []
            if !rawTid.isEmpty {
                if !isDisconnect {
                    recordCanceledTransferIdLocked(rawTid)
                    resumableDownloads.removeValue(forKey: rawTid)
                }
                approvedDownloadDirs.removeValue(forKey: rawTid)
                downloadCompletedBytes.removeValue(forKey: rawTid)
                for (fid, inc) in incomingFiles where inc.transferId == rawTid {
                    siblings.append(inc)
                    incomingFiles.removeValue(forKey: fid)
                    if !inc.resumeKey.isEmpty {
                        activeResumeKeys.removeValue(forKey: inc.resumeKey)
                    }
                }
            } else {
                downloadCompletedBytes.removeValue(forKey: tid)
            }
            return (state, siblings)
        }
        guard let state = removed else { return }
        let tid = state.transferId.isEmpty ? cancel.id : state.transferId
        if isDisconnect {
            flushPreserveResumable([state] + siblingsToClean)
            let canRes = lock.withLock { isTransferResumableLocked(tid) }
            engine.updateState {
                $0.fileManagerState.queue.markFailed(transferId: tid, error: FileManagerErrorText.channelClosed, resumable: canRes)
            }
        } else {
            deleteIncomingFiles([state] + siblingsToClean)
            engine.updateState {
                $0.fileManagerState.queue.markCanceled(transferId: tid)
            }
        }
    }

    private func shouldEmitProgress(force: Bool) -> Bool {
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

// MARK: - WebRTCSessionEngine File Manager & FS DataChannel Extension

extension WebRTCSessionEngine {
    public func prepareFileManager() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            if self.state.fileManagerState.local.roots.isEmpty {
                self.loadLocalDir(LocalSandboxFS.downloadsURL.path)
            }
            let needsHello = self.withStateLock {
                !self.closed && self.fsChannel?.readyState == .open && !self.fsHelloRequested
            }
            if needsHello {
                self.onFSChannelOpen()
            }
        }
    }

    // MARK: Local Pane Actions

    public func loadLocalDir(_ path: String) {
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            guard let self, !self.isClosed() else { return }
            let roots = LocalSandboxFS.roots()
            do {
                let res = try LocalSandboxFS.listDir(path: path)
                self.updateState {
                    var pane = $0.fileManagerState.local
                    pane.roots = roots
                    pane.currentPath = res.resolved
                    pane.parentPath = res.parent
                    pane.separator = "/"
                    pane.entries = res.entries
                    pane.isLoading = false
                    pane.error = nil
                    let validPaths = Set(res.entries.map(\.path))
                    pane.selectedPaths = pane.selectedPaths.intersection(validPaths)
                    $0.fileManagerState.local = pane
                }
            } catch {
                self.updateState {
                    var pane = $0.fileManagerState.local
                    pane.roots = roots
                    pane.isLoading = false
                    pane.error = error.localizedDescription
                    $0.fileManagerState.local = pane
                }
            }
        }
    }

    public func refreshLocalDir() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let current = self.state.fileManagerState.local.currentPath
            let target = self.state.fileManagerState.local.roots.isEmpty
                ? LocalSandboxFS.downloadsURL.path
                : current
            self.loadLocalDir(target)
        }
    }

    public func goUpLocalDir() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let parent = self.state.fileManagerState.local.parentPath
            self.loadLocalDir(parent)
        }
    }

    public func toggleLocalSelection(_ path: String) {
        updateState {
            if $0.fileManagerState.local.selectedPaths.contains(path) {
                $0.fileManagerState.local.selectedPaths.remove(path)
            } else {
                $0.fileManagerState.local.selectedPaths.insert(path)
            }
        }
    }

    public func toggleLocalSelectAll() {
        updateState {
            let visible = Set($0.fileManagerState.local.filteredEntries.map(\.path))
            if !visible.isEmpty && visible.isSubset(of: $0.fileManagerState.local.selectedPaths) {
                $0.fileManagerState.local.selectedPaths.subtract(visible)
            } else {
                $0.fileManagerState.local.selectedPaths.formUnion(visible)
            }
        }
    }

    public func setLocalFilter(_ query: String) {
        updateState {
            $0.fileManagerState.local.filterQuery = query
        }
    }

    public func createLocalDir(name: String) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let parent = self.state.fileManagerState.local.currentPath
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                guard let self, !self.isClosed() else { return }
                do {
                    _ = try LocalSandboxFS.makeDir(parentPath: parent, name: name)
                    let target = parent.isEmpty ? LocalSandboxFS.downloadsURL.path : parent
                    self.loadLocalDir(target)
                } catch {
                    self.updateState { $0.fileManagerState.bannerError = error.localizedDescription }
                }
            }
        }
    }

    public func renameLocal(path: String, newName: String) {
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            guard let self, !self.isClosed() else { return }
            do {
                _ = try LocalSandboxFS.rename(path: path, newName: newName)
                self.updateState { $0.fileManagerState.local.selectedPaths.remove(path) }
                self.refreshLocalDir()
            } catch {
                self.updateState { $0.fileManagerState.bannerError = error.localizedDescription }
            }
        }
    }

    public func deleteLocal(paths: [String]) {
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            guard let self, !self.isClosed() else { return }
            do {
                try LocalSandboxFS.delete(paths: paths)
                let removed = Set(paths)
                self.updateState { $0.fileManagerState.local.selectedPaths.subtract(removed) }
                self.refreshLocalDir()
            } catch {
                self.updateState { $0.fileManagerState.bannerError = error.localizedDescription }
            }
        }
    }

    public func importLocalFiles(urls: [URL], autoUpload: Bool = false) {
        guard !urls.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let curLocal = self.state.fileManagerState.local.currentPath
            let targetLocalDir = curLocal.isEmpty ? LocalSandboxFS.downloadsURL.path : curLocal
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                guard let self, !self.isClosed() else { return }
                let result = LocalSandboxFS.importExternalURLs(urls, into: targetLocalDir)
                self.applyImportedLocalPaths(
                    result.importedPaths,
                    in: targetLocalDir,
                    firstErrorMessage: result.firstErrorMessage,
                    autoUpload: autoUpload
                )
            }
        }
    }

    internal func applyImportedLocalPaths(
        _ importedPaths: [String],
        in targetLocalDir: String,
        firstErrorMessage: String?,
        autoUpload: Bool
    ) {
        if !importedPaths.isEmpty {
            self.loadLocalDir(targetLocalDir)
            if autoUpload {
                self.uploadLocalPaths(importedPaths)
                if let firstErrorMessage {
                    self.updateState { $0.fileManagerState.bannerError = firstErrorMessage }
                }
            } else {
                let notice = String(format: FileManagerErrorText.importedNoticeFormat, importedPaths.count)
                self.updateState {
                    $0.fileManagerState.local.selectedPaths = Set(importedPaths)
                    $0.fileManagerState.bannerNotice = notice
                    $0.fileManagerState.bannerError = firstErrorMessage
                }
            }
        } else {
            self.updateState {
                $0.fileManagerState.bannerError = firstErrorMessage ?? FileManagerErrorText.localImportFailed
            }
        }
    }

    // MARK: Remote Pane Actions

    public func requestRemoteRoots() {
        let sent = sendFSMessage(FSMessage(type: FSMessageType.roots, requestId: Wire.newId()))
        if !sent {
            updateState { $0.fileManagerState.bannerError = FileManagerErrorText.channelNotOpen }
        }
    }

    public func listRemoteDir(_ path: String) {
        let reqId = Wire.newId()
        withStateLock {
            fsPendingListRequestId = reqId
        }
        updateState {
            $0.fileManagerState.remote.isLoading = true
            $0.fileManagerState.remote.error = nil
            $0.fileManagerState.bannerError = nil
        }
        let sent = sendFSMessage(FSMessage(type: FSMessageType.list, requestId: reqId, path: path))
        if !sent {
            updateState {
                $0.fileManagerState.remote.isLoading = false
                $0.fileManagerState.remote.error = FileManagerErrorText.channelNotOpen
            }
        }
    }

    public func refreshRemoteDir() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let path = self.state.fileManagerState.remote.currentPath
            self.listRemoteDir(path)
        }
    }

    func refreshRemoteDirIfMatches(_ path: String) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cur = self.state.fileManagerState.remote.currentPath
            if cur == path || (cur.isEmpty && path == self.state.fileManagerState.remoteDownloadDir) {
                self.listRemoteDir(cur)
            }
        }
    }

    public func goUpRemoteDir() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let parent = self.state.fileManagerState.remote.parentPath
            self.listRemoteDir(parent)
        }
    }

    public func toggleRemoteSelection(_ path: String) {
        updateState {
            if $0.fileManagerState.remote.selectedPaths.contains(path) {
                $0.fileManagerState.remote.selectedPaths.remove(path)
            } else {
                $0.fileManagerState.remote.selectedPaths.insert(path)
            }
        }
    }

    public func toggleRemoteSelectAll() {
        updateState {
            let visible = Set($0.fileManagerState.remote.filteredEntries.map(\.path))
            if !visible.isEmpty && visible.isSubset(of: $0.fileManagerState.remote.selectedPaths) {
                $0.fileManagerState.remote.selectedPaths.subtract(visible)
            } else {
                $0.fileManagerState.remote.selectedPaths.formUnion(visible)
            }
        }
    }

    public func setRemoteFilter(_ query: String) {
        updateState {
            $0.fileManagerState.remote.filterQuery = query
        }
    }

    public func createRemoteDir(name: String) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            guard self.state.permissions.files else {
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.permissionDisabled
                self.state = next
                return
            }
            let parent = self.state.fileManagerState.remote.currentPath.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !parent.isEmpty else {
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.selectRemoteDirectoryFirst
                self.state = next
                return
            }
            guard let safeName = FileTransferSafety.safeName(name) else {
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.invalidFileName
                self.state = next
                return
            }
            if !self.sendFSMessage(FSMessage(type: FSMessageType.mkdir, requestId: Wire.newId(), path: parent, name: safeName)) {
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.channelNotOpen
                self.state = next
            }
        }
    }

    public func renameRemote(path: String, newName: String) {
        guard hasFilesPermission() else {
            updateState { $0.fileManagerState.bannerError = FileManagerErrorText.permissionDisabled }
            return
        }
        guard let safeName = FileTransferSafety.safeName(newName) else {
            updateState { $0.fileManagerState.bannerError = FileManagerErrorText.invalidFileName }
            return
        }
        if !sendFSMessage(FSMessage(type: FSMessageType.rename, requestId: Wire.newId(), path: path, name: safeName)) {
            updateState { $0.fileManagerState.bannerError = FileManagerErrorText.channelNotOpen }
        }
    }

    public func deleteRemote(paths: [String]) {
        guard !paths.isEmpty else { return }
        guard hasFilesPermission() else {
            updateState { $0.fileManagerState.bannerError = FileManagerErrorText.permissionDisabled }
            return
        }
        if !sendFSMessage(FSMessage(type: FSMessageType.delete, requestId: Wire.newId(), paths: paths)) {
            updateState { $0.fileManagerState.bannerError = FileManagerErrorText.channelNotOpen }
        }
    }

    // MARK: Upload / Download / Queue Actions

    public func uploadSelectedLocal() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let paths = Array(self.state.fileManagerState.local.selectedPaths)
            guard !paths.isEmpty else {
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.selectFilesFirst
                self.state = next
                return
            }
            self.uploadLocalPaths(paths)
        }
    }

    public func uploadLocalPaths(_ paths: [String]) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            guard self.state.permissions.files else {
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.permissionDisabled
                self.state = next
                return
            }
            let filesOpen = self.withStateLock { !self.closed && self.filesChannel?.readyState == .open }
            guard filesOpen else {
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.channelNotOpen
                self.state = next
                return
            }
            let currentRemote = self.state.fileManagerState.remote.currentPath.trimmingCharacters(in: .whitespacesAndNewlines)
            let targetRemoteDir = currentRemote.isEmpty ? self.state.fileManagerState.remoteDownloadDir : currentRemote
            guard !targetRemoteDir.isEmpty else {
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.selectRemoteDirectoryFirst
                self.state = next
                return
            }
            let remoteSep = self.state.fileManagerState.remote.separator
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                guard let self, !self.isClosed() else { return }
                guard self.hasFilesPermission() else {
                    self.updateState { $0.fileManagerState.bannerError = FileManagerErrorText.permissionDisabled }
                    return
                }
                do {
                    let maxFile = self.peerSupportsFSCapability(FSCapability.largeFiles)
                        ? FileTransferWire.maxFileSize
                        : FileTransferWire.legacyMaxFileSize
                    let maxBatch = self.peerSupportsFSCapability(FSCapability.largeFiles)
                        ? FileTransferWire.maxFolderTransferBytes
                        : FileTransferWire.legacyMaxFolderTransferBytes
                    let collected = try LocalSandboxFS.collectTransferItems(
                        paths: paths,
                        maxFileSize: maxFile,
                        maxFolderBytes: maxBatch
                    )
                    let fileCount = collected.items.filter { !$0.isDir }.count
                    let tid = Wire.newId()
                    let firstName = URL(fileURLWithPath: paths[0]).lastPathComponent
                    let title = paths.count == 1
                        ? firstName
                        : String(format: FileManagerErrorText.batchItemTitleFormat, firstName, paths.count)
                    let destLabel = FSPathHelper.lastPathComponent(targetRemoteDir, separator: remoteSep)
                    let job = FileTransferJob(
                        id: tid,
                        direction: .upload,
                        title: title,
                        fileCount: max(fileCount, 1),
                        totalBytes: collected.totalBytes,
                        destSummary: destLabel.isEmpty ? targetRemoteDir : destLabel,
                        status: .queued
                    )
                    let notice = String(format: FileManagerErrorText.queuedUploadNoticeFormat, max(fileCount, collected.items.count))
                    self.updateState {
                        $0.fileManagerState.queue.enqueue(job)
                        $0.fileManagerState.local.selectedPaths.removeAll()
                        $0.fileManagerState.bannerNotice = notice
                        $0.fileManagerState.bannerError = nil
                    }
                    self.fileTransferCoordinator?.enqueueUpload(
                        transferId: tid,
                        items: collected.items,
                        remoteDestDir: targetRemoteDir,
                        remoteSeparator: remoteSep,
                        totalBytes: collected.totalBytes
                    )
                } catch {
                    self.updateState { $0.fileManagerState.bannerError = error.localizedDescription }
                }
            }
        }
    }

    public func downloadSelectedRemote() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            guard self.state.permissions.files else {
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.permissionDisabled
                self.state = next
                return
            }
            let paths = Array(self.state.fileManagerState.remote.selectedPaths)
            guard !paths.isEmpty else {
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.selectFilesFirst
                self.state = next
                return
            }
            let channelsOpen = self.withStateLock {
                !self.closed && self.fsChannel?.readyState == .open && self.filesChannel?.readyState == .open
            }
            guard channelsOpen else {
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.channelNotOpen
                self.state = next
                return
            }
            let approvedDir = LocalSandboxFS.approvedLocalDir(for: self.state.fileManagerState.local.currentPath)
            let tid = Wire.newId()
            let sep = self.state.fileManagerState.remote.separator
            let firstName = FSPathHelper.lastPathComponent(paths[0], separator: sep)
            let title = paths.count == 1
                ? firstName
                : String(format: FileManagerErrorText.batchItemTitleFormat, firstName, paths.count)
            let job = FileTransferJob(
                id: tid,
                direction: .download,
                title: title,
                fileCount: 0,
                destSummary: LocalSandboxFS.displayLabel(for: approvedDir.path),
                status: .queued
            )
            self.fileTransferCoordinator?.registerApprovedDownload(transferId: tid, localDir: approvedDir, remotePaths: paths)
            let sent = self.sendFSMessage(FSMessage(
                type: FSMessageType.download,
                requestId: Wire.newId(),
                paths: paths,
                transferId: tid
            ))
            if sent {
                let notice = String(format: FileManagerErrorText.queuedDownloadNoticeFormat, paths.count)
                var next = self.state
                next.fileManagerState.queue.enqueue(job)
                next.fileManagerState.remote.selectedPaths.removeAll()
                next.fileManagerState.bannerNotice = notice
                next.fileManagerState.bannerError = nil
                self.state = next
            } else {
                self.fileTransferCoordinator?.removeApprovedDownload(transferId: tid)
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.channelNotOpen
                self.state = next
            }
        }
    }

    public func cancelFileTransfer(id transferId: String) {
        let wasUpload = fileTransferCoordinator?.cancelTransfer(transferId: transferId) ?? false
        if !wasUpload {
            _ = sendFSMessage(FSMessage(
                type: FSMessageType.cancelTransfer,
                requestId: Wire.newId(),
                transferId: transferId
            ))
        }
        updateState {
            $0.fileManagerState.queue.markCanceled(transferId: transferId)
        }
    }

    @discardableResult
    public func resumeFileTransfer(id transferId: String) -> Bool {
        guard !isClosed(), hasFilesPermission() else { return false }
        return fileTransferCoordinator?.resumeTransfer(transferId: transferId) ?? false
    }

    @discardableResult
    public func resumeAllFileTransfers() -> Int {
        guard !isClosed(), hasFilesPermission() else { return 0 }
        let ids: [String] = state.fileManagerState.queue.jobs.filter(\.canResume).map(\.id)
        var resumed = 0
        for id in ids {
            if resumeFileTransfer(id: id) {
                resumed += 1
            }
        }
        return resumed
    }

    public func clearCompletedTransfers() {
        let terminalIds = state.fileManagerState.queue.jobs.filter(\.isTerminal).map(\.id)
        fileTransferCoordinator?.clearResumableSpecs(for: terminalIds)
        updateState {
            $0.fileManagerState.queue.clearCompleted()
        }
    }

    public func setTransferQueueExpanded(_ expanded: Bool) {
        updateState {
            $0.fileManagerState.queue.expanded = expanded
        }
    }

    public func dismissFileManagerBanner() {
        updateState {
            $0.fileManagerState.bannerError = nil
            $0.fileManagerState.bannerNotice = nil
        }
    }

    // MARK: Internal Channel Hooks

    func peerSupportsFSCapability(_ cap: String) -> Bool {
        let caps = withStateLock { fsRemoteCapabilities }
        return FSCapability.has(caps, cap)
    }

    func hasFilesPermission() -> Bool {
        withStateLock { latestPermissions.files }
    }

    func isFSChannelOpen() -> Bool {
        withStateLock { !closed && fsChannel?.readyState == .open }
    }

    func registerInternalBatchMkdir(requestId: String) {
        guard !requestId.isEmpty else { return }
        withStateLock {
            if fsInternalBatchMkdirIds.insert(requestId).inserted {
                fsInternalBatchMkdirOrder.append(requestId)
                while fsInternalBatchMkdirOrder.count > 512 {
                    let oldest = fsInternalBatchMkdirOrder.removeFirst()
                    fsInternalBatchMkdirIds.remove(oldest)
                }
            }
        }
    }

    func consumeInternalBatchMkdir(requestId: String) -> Bool {
        guard !requestId.isEmpty else { return false }
        return withStateLock {
            guard fsInternalBatchMkdirIds.remove(requestId) != nil else { return false }
            fsInternalBatchMkdirOrder.removeAll { $0 == requestId }
            return true
        }
    }

    func handleFilesPermissionChangedOnMain(allowed: Bool) {
        if !allowed {
            fileTransferCoordinator?.handleFilesPermissionRevoked()
            var next = state
            next.fileManagerState.bannerError = FileManagerErrorText.permissionDisabled
            next.fileManagerState.remote.isLoading = false
            state = next
            return
        }
        var next = state
        if next.fileManagerState.bannerError == FileManagerErrorText.permissionDisabled {
            next.fileManagerState.bannerError = nil
        }
        if next.fileManagerState.remote.error == FileManagerErrorText.permissionDisabled {
            next.fileManagerState.remote.error = nil
        }
        state = next
        if next.fileManagerState.fsReady {
            if next.fileManagerState.remote.roots.isEmpty {
                requestRemoteRoots()
            } else {
                refreshRemoteDir()
            }
        }
    }

    func enableFilesModeOnMain() {
        withStateLock {
            filesModeFlag = true
        }
        videoWatchdog?.cancel()
        videoWatchdog = nil
        var next = state
        next.filesMode = true
        next.sessionKind = .files
        state = next
        prepareFileManager()
    }

    func onFSChannelOpen() {
        let shouldSendHello = withStateLock { () -> Bool in
            guard !closed, let ch = fsChannel, ch.readyState == .open else { return false }
            if fsHelloRequested { return false }
            fsHelloRequested = true
            fsHelloReceived = false
            return true
        }
        updateState {
            $0.fileManagerState.remote.error = nil
            if !$0.fileManagerState.fsReady {
                $0.fileManagerState.remote.isLoading = true
            }
            if $0.fileManagerState.local.roots.isEmpty {
                self.loadLocalDir(LocalSandboxFS.downloadsURL.path)
            }
        }
        guard shouldSendHello else { return }
        if !sendFSMessage(FSMessage(
            type: FSMessageType.hello,
            requestId: Wire.newId(),
            capabilities: FSCapability.defaults
        )) {
            withStateLock { fsHelloRequested = false }
            updateState { $0.fileManagerState.remote.isLoading = false }
            return
        }
        let timeoutWork = DispatchWorkItem { [weak self] in
            guard let self else { return }
            let timedOut = self.withStateLock { () -> Bool in
                guard !self.closed, self.fsChannel?.readyState == .open, !self.fsHelloReceived else {
                    return false
                }
                self.fsHelloTimeoutWorkItem = nil
                return true
            }
            guard timedOut else { return }
            self.updateState {
                $0.fileManagerState.fsReady = false
                $0.fileManagerState.remote.isLoading = false
                $0.fileManagerState.remote.error = FileManagerErrorText.fsNotSupported
                $0.fileManagerState.bannerError = FileManagerErrorText.fsNotSupported
            }
        }
        withStateLock {
            fsHelloTimeoutWorkItem?.cancel()
            if closed || fsHelloReceived {
                timeoutWork.cancel()
                fsHelloTimeoutWorkItem = nil
            } else {
                fsHelloTimeoutWorkItem = timeoutWork
                DispatchQueue.global(qos: .userInitiated).asyncAfter(deadline: .now() + 6.0, execute: timeoutWork)
            }
        }
    }

    func onFSChannelStateChanged(isOpen: Bool, readyState: RTCDataChannelState) {
        if isOpen {
            onFSChannelOpen()
        } else if readyState == .closed || readyState == .closing {
            withStateLock {
                fsHelloRequested = false
                fsHelloReceived = false
                fsHelloTimeoutWorkItem?.cancel()
                fsHelloTimeoutWorkItem = nil
                fsPendingListRequestId = nil
                fsInternalBatchMkdirIds.removeAll()
                fsInternalBatchMkdirOrder.removeAll()
                fsListAssembler.reset()
                if filesModeFlag && backgroundPolicy.isBackgrounded {
                    _ = backgroundPolicy.onTransportEvent(.disconnected)
                }
            }
            fileTransferCoordinator?.failAllResumeWaiters()
            updateState {
                $0.fileManagerState.fsReady = false
                $0.fileManagerState.remote.isLoading = false
            }
        }
    }

    func onFilesChannelStateChanged(isOpen: Bool, readyState: RTCDataChannelState) {
        if !isOpen && (readyState == .closed || readyState == .closing) {
            withStateLock {
                if filesModeFlag && backgroundPolicy.isBackgrounded {
                    _ = backgroundPolicy.onTransportEvent(.disconnected)
                }
            }
            fileTransferCoordinator?.handleChannelClosed()
        }
        updateState {
            $0.fileManagerState.filesChannelReady = isOpen
        }
    }

    @discardableResult
    func sendFSMessage(_ msg: FSMessage) -> Bool {
        let ch = withStateLock { closed ? nil : fsChannel }
        guard let ch, ch.readyState == .open,
              let data = try? Wire.encoder.encode(msg) else {
            return false
        }
        return ch.sendData(RTCDataBuffer(data: data, isBinary: false))
    }

    @discardableResult
    func sendFilesBinaryFrame(_ data: Data) -> Bool {
        let ch = withStateLock { closed ? nil : filesChannel }
        guard let ch, ch.readyState == .open else { return false }
        return ch.sendData(RTCDataBuffer(data: data, isBinary: true))
    }

    func filesChannelBufferedAmount() -> UInt64? {
        let ch = withStateLock { closed ? nil : filesChannel }
        guard let ch, ch.readyState == .open else { return nil }
        return ch.bufferedAmount
    }

    func handleFilesBuffer(_ data: Data) {
        fileTransferCoordinator?.handleIncomingFrame(data)
    }

    func handleControlFileProgressOnMain(_ msg: ControlMessage) {
        if msg.fileDone == true {
            refreshRemoteDir()
        }
    }

    func handleFSBuffer(_ data: Data) {
        guard let msg = try? Wire.decoder.decode(FSMessage.self, from: data) else { return }
        let msgType = msg.type.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()

        switch msgType {
        case FSMessageType.hello, FSMessageType.roots:
            withStateLock {
                fsHelloReceived = true
                fsHelloTimeoutWorkItem?.cancel()
                fsHelloTimeoutWorkItem = nil
                if msgType == FSMessageType.hello {
                    fsRemoteCapabilities = msg.capabilities ?? []
                }
            }
            if !msg.isOK {
                let err = FileManagerErrorText.localized(code: msg.errorCode, fallback: msg.error)
                updateState {
                    $0.fileManagerState.fsReady = false
                    $0.fileManagerState.remote.error = err
                    $0.fileManagerState.remote.isLoading = false
                    $0.fileManagerState.bannerError = err
                }
                return
            }
            let platform = msg.platform ?? ""
            let devName = msg.deviceName ?? ""
            let sep = (msg.separator?.isEmpty == false) ? msg.separator! : (platform.lowercased() == "windows" ? "\\" : "/")
            let home = msg.homeDir ?? ""
            let dl = msg.downloadDir ?? ""
            let roots = msg.roots ?? []
            DispatchQueue.main.async {
                guard !self.isClosed() else { return }
                let hadInitialPath = !self.state.fileManagerState.remote.currentPath.isEmpty || !self.state.fileManagerState.remote.entries.isEmpty
                var next = self.state
                next.fileManagerState.fsReady = true
                if !platform.isEmpty { next.fileManagerState.remotePlatform = platform }
                if !devName.isEmpty { next.fileManagerState.remoteDeviceName = devName }
                next.fileManagerState.remoteHomeDir = home
                next.fileManagerState.remoteDownloadDir = dl
                next.fileManagerState.remote.separator = sep
                next.fileManagerState.remote.roots = roots
                next.fileManagerState.remote.error = nil
                if hadInitialPath {
                    next.fileManagerState.remote.isLoading = false
                }
                self.state = next
                if !hadInitialPath {
                    let msgPath = msg.path?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                    let engineInitialCwd = self.initialCwd?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                    let initialPath = [msgPath, engineInitialCwd, home, dl].first(where: { !$0.isEmpty }) ?? ""
                    self.listRemoteDir(initialPath)
                } else {
                    self.refreshRemoteDir()
                }
            }

        case FSMessageType.list:
            let reqId = msg.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if !msg.isOK {
                let stale = withStateLock { () -> Bool in
                    if !reqId.isEmpty, let pending = fsPendingListRequestId, pending != reqId {
                        return true
                    }
                    fsPendingListRequestId = nil
                    return false
                }
                guard !stale else { return }
                let err = FileManagerErrorText.localized(code: msg.errorCode, fallback: msg.error)
                updateState {
                    $0.fileManagerState.remote.isLoading = false
                    $0.fileManagerState.remote.error = err
                    $0.fileManagerState.bannerError = err
                }
                return
            }
            let assembled: [FSEntry]? = withStateLock {
                guard !closed else { return nil }
                return fsListAssembler.add(msg)
            }
            guard let entries = assembled else { return }
            let accepted = withStateLock { () -> Bool in
                if !reqId.isEmpty, let pending = fsPendingListRequestId, pending != reqId {
                    return false
                }
                fsPendingListRequestId = nil
                return true
            }
            guard accepted else { return }
            let resolvedPath = msg.path ?? ""
            let parentPath = msg.parent ?? ""
            updateState {
                var pane = $0.fileManagerState.remote
                pane.currentPath = resolvedPath
                pane.parentPath = parentPath
                pane.entries = entries
                pane.isLoading = false
                pane.error = nil
                let validPaths = Set(entries.map(\.path))
                pane.selectedPaths = pane.selectedPaths.intersection(validPaths)
                $0.fileManagerState.remote = pane
            }

        case FSMessageType.mkdir, FSMessageType.rename, FSMessageType.delete:
            let reqId = msg.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let isInternalMkdir = (msgType == FSMessageType.mkdir) && consumeInternalBatchMkdir(requestId: reqId)
            if !msg.isOK {
                if isInternalMkdir {
                    let lowerErr = (msg.error ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                    let lowerCode = (msg.errorCode ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                    if lowerCode == "already_exists" || lowerErr.contains("already exists") || lowerErr.contains("file exists") {
                        return
                    }
                }
                let err = FileManagerErrorText.localized(code: msg.errorCode, fallback: msg.error)
                updateState { $0.fileManagerState.bannerError = err }
                return
            }
            if isInternalMkdir {
                return
            }
            if msgType == FSMessageType.delete, let deleted = msg.paths {
                let deletedSet = Set(deleted)
                updateState { $0.fileManagerState.remote.selectedPaths.subtract(deletedSet) }
            } else if msgType == FSMessageType.rename, let oldPath = msg.path {
                updateState { $0.fileManagerState.remote.selectedPaths.remove(oldPath) }
            }
            refreshRemoteDir()

        case FSMessageType.downloadAck:
            let tid = (msg.transferId?.isEmpty == false ? msg.transferId! : (msg.requestId ?? ""))
            guard !tid.isEmpty else { return }
            if !msg.isOK {
                let err = FileManagerErrorText.localized(code: msg.errorCode, fallback: msg.error)
                fileTransferCoordinator?.failDownloadTransfer(transferId: tid, error: err, notifyHost: false)
                return
            }
            let fileCount = msg.fileCount ?? 0
            let totalBytes = msg.totalBytes ?? 0
            let emptyDirs = msg.emptyDirs ?? []
            if !emptyDirs.isEmpty, let approvedBase = fileTransferCoordinator?.approvedDownloadDir(for: tid) {
                let fm = FileManager.default
                for rel in emptyDirs {
                    guard let safeRel = FileTransferSafety.safeRelPath(rel) else { continue }
                    var dirURL = approvedBase
                    for seg in safeRel.split(separator: "/").map(String.init) {
                        dirURL = dirURL.appendingPathComponent(seg, isDirectory: true)
                    }
                    if FileTransferSafety.isPathInsideContainer(dirURL, container: approvedBase),
                       FileTransferSafety.isPathInsideContainer(dirURL, container: LocalSandboxFS.documentsURL) {
                        try? fm.createDirectory(at: dirURL, withIntermediateDirectories: true)
                    }
                }
            }
            updateState {
                $0.fileManagerState.queue.markDownloadAck(
                    transferId: tid,
                    fileCount: fileCount,
                    totalBytes: totalBytes,
                    ok: true,
                    error: nil
                )
                let finished = $0.fileManagerState.queue.jobs.first(where: { $0.id == tid })?.status == .completed
                if finished {
                    self.fileTransferCoordinator?.removeApprovedDownload(transferId: tid)
                    self.refreshLocalDir()
                }
            }

        case FSMessageType.resumeQuery:
            let reqId = msg.requestId ?? ""
            let tid = msg.transferId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            // Security boundary: NEVER trust remote msg.destDir; resolve strictly from approvedDownloadDir(for: tid).
            guard !tid.isEmpty,
                  let approvedDir = fileTransferCoordinator?.approvedDownloadDir(for: tid) else {
                _ = sendFSMessage(FSMessage(
                    type: FSMessageType.resumeAck,
                    requestId: reqId,
                    transferId: tid,
                    ok: false,
                    error: "download transfer is not authorized"
                ))
                return
            }
            let activeKeys = fileTransferCoordinator?.activeResumeKeysSnapshot() ?? []
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                guard let self, !self.isClosed() else { return }
                FileTransferResume.sweepStaleResumes(in: approvedDir, activeKeys: activeKeys)
                do {
                    let probe = try FileTransferResume.probeResume(
                        approvedBase: approvedDir,
                        relPath: msg.relPath,
                        name: msg.name ?? "",
                        size: msg.fileSize ?? -1,
                        fingerprint: msg.fingerprint ?? ""
                    )
                    _ = self.sendFSMessage(FSMessage(
                        type: FSMessageType.resumeAck,
                        requestId: reqId,
                        transferId: tid,
                        ok: true,
                        resumeKey: probe.resumeKey,
                        resumeOffset: probe.resumeOffset,
                        tailSha256: probe.tailSha256.isEmpty ? nil : probe.tailSha256
                    ))
                } catch {
                    _ = self.sendFSMessage(FSMessage(
                        type: FSMessageType.resumeAck,
                        requestId: reqId,
                        transferId: tid,
                        ok: false,
                        error: error.localizedDescription
                    ))
                }
            }

        case FSMessageType.resumeAck:
            fileTransferCoordinator?.handleResumeAck(msg)

        default:
            break
        }
    }
}
