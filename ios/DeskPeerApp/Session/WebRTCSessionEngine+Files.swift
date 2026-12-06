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
        let fileHandle: FileHandle
        var received: Int64
        var hasher: SHA256
    }

    private struct PendingUploadBatch {
        let transferId: String
        let items: [LocalTransferItem]
        let remoteDestDir: String
        let remoteSeparator: String
        let totalBytes: Int64
    }

    private static let maxCanceledTransferIds = 256

    private weak var engine: WebRTCSessionEngine?
    private let lock = NSLock()
    private var closed = false
    private var incomingFiles: [String: IncomingFileState] = [:]
    private var approvedDownloadDirs: [String: URL] = [:]
    private var downloadCompletedBytes: [String: Int64] = [:]
    private var canceledTransferIds: Set<String> = []
    private var canceledTransferOrder: [String] = []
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

    func close() {
        let (task, activeIncoming) = lock.withLock { () -> (Task<Void, Never>?, [IncomingFileState]) in
            closed = true
            let t = activeUploadTask
            activeUploadTask = nil
            activeUploadTransferId = nil
            pendingUploads.removeAll()
            let files = Array(incomingFiles.values)
            incomingFiles.removeAll()
            approvedDownloadDirs.removeAll()
            downloadCompletedBytes.removeAll()
            canceledTransferIds.removeAll()
            canceledTransferOrder.removeAll()
            failReasonByTransferId.removeAll()
            return (t, files)
        }
        task?.cancel()
        for inc in activeIncoming {
            try? inc.fileHandle.close()
            try? FileManager.default.removeItem(at: inc.tempURL)
        }
    }

    func handleChannelClosed(reason: String = FileManagerErrorText.channelClosed) {
        abortAllActiveTransfers(reason: reason, notifyHostForDownloads: false)
    }

    func handleRemoteTransferError(_ errorText: String) {
        abortAllActiveTransfers(reason: errorText, notifyHostForDownloads: false)
    }

    func handleFilesPermissionRevoked() {
        abortAllActiveTransfers(reason: FileManagerErrorText.permissionDisabled, notifyHostForDownloads: true)
    }

    private func abortAllActiveTransfers(reason: String, notifyHostForDownloads: Bool) {
        let (task, activeIncoming, abortedIds, downloadIdsToNotify) = lock.withLock {
            () -> (Task<Void, Never>?, [IncomingFileState], [String], [String]) in
            let t = activeUploadTask
            var affected: [String] = []
            if let activeTid = activeUploadTransferId {
                affected.append(activeTid)
                recordCanceledTransferIdLocked(activeTid)
                failReasonByTransferId[activeTid] = reason
            }
            for batch in pendingUploads {
                affected.append(batch.transferId)
                recordCanceledTransferIdLocked(batch.transferId)
                failReasonByTransferId[batch.transferId] = reason
            }
            pendingUploads.removeAll()

            let files = Array(incomingFiles.values)
            incomingFiles.removeAll()
            var downloadIds = Array(approvedDownloadDirs.keys)
            for inc in files {
                let effectiveTid = inc.transferId.isEmpty ? inc.manifest.id : inc.transferId
                if !effectiveTid.isEmpty && !downloadIds.contains(effectiveTid) {
                    downloadIds.append(effectiveTid)
                }
            }
            for tid in downloadIds {
                recordCanceledTransferIdLocked(tid)
                failReasonByTransferId[tid] = reason
                affected.append(tid)
            }
            let notifyIds = Array(approvedDownloadDirs.keys)
            approvedDownloadDirs.removeAll()
            downloadCompletedBytes.removeAll()
            return (t, files, affected, notifyIds)
        }
        task?.cancel()
        for inc in activeIncoming {
            try? inc.fileHandle.close()
            try? FileManager.default.removeItem(at: inc.tempURL)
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
        let uniqueIds = Set(abortedIds)
        engine.updateState {
            for tid in uniqueIds {
                $0.fileManagerState.queue.markFailed(transferId: tid, error: reason)
            }
            $0.fileManagerState.queue.failAllActive(error: reason)
        }
    }

    func failDownloadTransfer(transferId: String, error: String, notifyHost: Bool) {
        let incomingToClean: [IncomingFileState] = lock.withLock {
            if !transferId.isEmpty {
                recordCanceledTransferIdLocked(transferId)
                approvedDownloadDirs.removeValue(forKey: transferId)
                downloadCompletedBytes.removeValue(forKey: transferId)
            }
            var matched: [IncomingFileState] = []
            for (fid, inc) in incomingFiles where !transferId.isEmpty && (inc.transferId == transferId || fid == transferId) {
                matched.append(inc)
                incomingFiles.removeValue(forKey: fid)
            }
            return matched
        }
        for inc in incomingToClean {
            try? inc.fileHandle.close()
            try? FileManager.default.removeItem(at: inc.tempURL)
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
                $0.fileManagerState.queue.markFailed(transferId: transferId, error: error)
            }
            $0.fileManagerState.bannerError = error
        }
    }

    func registerApprovedDownload(transferId: String, localDir: URL) {
        lock.withLock {
            guard !closed else { return }
            approvedDownloadDirs[transferId] = localDir
            downloadCompletedBytes[transferId] = 0
            canceledTransferIds.remove(transferId)
            canceledTransferOrder.removeAll { $0 == transferId }
            failReasonByTransferId.removeValue(forKey: transferId)
        }
    }

    func approvedDownloadDir(for transferId: String) -> URL? {
        lock.withLock {
            approvedDownloadDirs[transferId]
        }
    }

    func removeApprovedDownload(transferId: String) {
        lock.withLock {
            approvedDownloadDirs.removeValue(forKey: transferId)
            downloadCompletedBytes.removeValue(forKey: transferId)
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

    func cancelTransfer(transferId: String) -> Bool {
        let (wasUpload, taskToCancel, incomingToClean) = lock.withLock { () -> (Bool, Task<Void, Never>?, [IncomingFileState]) in
            recordCanceledTransferIdLocked(transferId)
            failReasonByTransferId.removeValue(forKey: transferId)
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
            }
            return (false, nil, matched)
        }
        taskToCancel?.cancel()
        for inc in incomingToClean {
            try? inc.fileHandle.close()
            try? FileManager.default.removeItem(at: inc.tempURL)
        }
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
            do {
                try await streamSingleFile(
                    item: item,
                    transferId: tid,
                    remoteDestDir: batch.remoteDestDir,
                    completedBytesBeforeCurrent: completedBytesBeforeCurrent,
                    batchTotalBytes: batch.totalBytes,
                    engine: engine
                )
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
                engine.updateState {
                    $0.fileManagerState.queue.markFailed(transferId: tid, error: errText)
                    $0.fileManagerState.bannerError = errText
                }
                return
            }
        }

        if Task.isCancelled || engine.isClosed() || isTransferCanceled(tid) {
            finishAbortedUpload(transferId: tid, engine: engine)
            return
        }
        engine.updateState {
            $0.fileManagerState.queue.markCompleted(transferId: tid)
        }
        engine.refreshRemoteDirIfMatches(batch.remoteDestDir)
    }

    private func finishAbortedUpload(transferId: String, engine: WebRTCSessionEngine) {
        if let reason = takeFailReason(for: transferId) {
            engine.updateState {
                $0.fileManagerState.queue.markFailed(transferId: transferId, error: reason)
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
        guard size >= 0 && size <= FileTransferWire.maxFileSize else {
            throw LocalSandboxFSError.fileTooLarge(item.relPath)
        }
        let modDate = (attrs[.modificationDate] as? Date) ?? Date()
        let modFormatter = ISO8601DateFormatter()
        modFormatter.formatOptions = [.withInternetDateTime]

        let shaHex = try computeSHA256(url: fileURL, expectedSize: size)
        try Task.checkCancellation()
        if engine.isClosed() || isTransferCanceled(transferId) {
            throw CancellationError()
        }
        guard engine.hasFilesPermission() else {
            throw LocalSandboxFSError.ioFailed(FileManagerErrorText.permissionDisabled)
        }

        let fileId = Wire.newId()
        let fileName = fileURL.lastPathComponent
        let manifest = FileTransferManifest(
            id: fileId,
            name: fileName,
            size: size,
            sha256: shaHex,
            modified: modFormatter.string(from: modDate),
            destDir: remoteDestDir,
            relPath: item.relPath,
            transferId: transferId
        )

        let manifestFrame = try FileTransferWire.encodeManifest(manifest)
        guard engine.sendFilesBinaryFrame(manifestFrame) else {
            throw LocalSandboxFSError.ioFailed(FileManagerErrorText.channelNotOpen)
        }

        engine.updateState {
            $0.fileManagerState.queue.updateProgress(
                transferId: transferId,
                transferredBytes: completedBytesBeforeCurrent,
                totalBytes: batchTotalBytes,
                currentFileName: fileName
            )
        }

        let handle = try FileHandle(forReadingFrom: fileURL)
        defer { try? handle.close() }

        var offset: Int64 = 0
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
            let completeFrame = try FileTransferWire.encodeComplete(FileTransferComplete(id: fileId))
            guard engine.sendFilesBinaryFrame(completeFrame) else {
                throw LocalSandboxFSError.ioFailed(FileManagerErrorText.channelClosed)
            }
        } catch {
            if let cancelFrame = try? FileTransferWire.encodeCancel(FileTransferCancel(id: fileId, reason: error.localizedDescription)) {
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

        guard FileTransferSafety.isValidFileId(manifest.id),
              manifest.size >= 0 && manifest.size <= FileTransferWire.maxFileSize,
              FileTransferSafety.isValidSHA256Hex(manifest.sha256),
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

        let fm = FileManager.default
        do {
            try fm.createDirectory(at: targetDir, withIntermediateDirectories: true)
            let localPartId = Wire.newId()
            let tempURL = targetDir.appendingPathComponent(".deskpeer-\(localPartId).part").standardizedFileURL
            guard FileTransferSafety.isPathInsideContainer(tempURL, container: targetDir),
                  FileTransferSafety.isPathInsideContainer(tempURL, container: approvedBase),
                  FileTransferSafety.isPathInsideContainer(tempURL, container: LocalSandboxFS.documentsURL) else {
                failDownload(FileManagerErrorText.invalidRelPath)
                return
            }
            _ = fm.createFile(atPath: tempURL.path, contents: nil)
            let handle = try FileHandle(forWritingTo: tempURL)
            let state = IncomingFileState(
                manifest: manifest,
                transferId: tid,
                targetDir: targetDir,
                fileName: finalFileName,
                tempURL: tempURL,
                fileHandle: handle,
                received: 0,
                hasher: SHA256()
            )
            let inserted: Bool = lock.withLock {
                guard !closed,
                      (tid.isEmpty || (!canceledTransferIds.contains(tid) && approvedDownloadDirs[tid] != nil)),
                      incomingFiles[manifest.id] == nil,
                      incomingFiles.count < 16 else {
                    return false
                }
                incomingFiles[manifest.id] = state
                return true
            }
            if !inserted {
                try? handle.close()
                try? fm.removeItem(at: tempURL)
                return
            }
            let effectiveTid = tid.isEmpty ? manifest.id : tid
            let displayFileName = finalFileName
            let destLabel = LocalSandboxFS.displayLabel(for: approvedBase.path)
            engine.updateState {
                if tid.isEmpty && !$0.fileManagerState.queue.jobs.contains(where: { $0.id == effectiveTid }) {
                    $0.fileManagerState.queue.enqueue(FileTransferJob(
                        id: effectiveTid,
                        direction: .download,
                        title: displayFileName,
                        fileCount: 1,
                        totalBytes: manifest.size,
                        currentFileName: displayFileName,
                        destSummary: destLabel,
                        status: .running
                    ))
                } else {
                    $0.fileManagerState.queue.markRunning(transferId: effectiveTid, currentFileName: displayFileName)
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
                var toClean = [state]
                if !rawTid.isEmpty {
                    recordCanceledTransferIdLocked(rawTid)
                    approvedDownloadDirs.removeValue(forKey: rawTid)
                    downloadCompletedBytes.removeValue(forKey: rawTid)
                    for (fid, inc) in incomingFiles where inc.transferId == rawTid {
                        toClean.append(inc)
                        incomingFiles.removeValue(forKey: fid)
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
                try state.fileHandle.write(contentsOf: payload)
            } catch {
                return failLocked(error.localizedDescription)
            }
            state.hasher.update(data: payload)
            state.received += Int64(payload.count)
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
            for inc in filesToClean {
                try? inc.fileHandle.close()
                try? FileManager.default.removeItem(at: inc.tempURL)
            }
            if notifyHost && !tid.isEmpty {
                _ = engine.sendFSMessage(FSMessage(
                    type: FSMessageType.cancelTransfer,
                    requestId: Wire.newId(),
                    transferId: tid
                ))
            }
            engine.updateState {
                $0.fileManagerState.queue.markFailed(transferId: tid, error: msg)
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
            incomingFiles.removeValue(forKey: complete.id)
        }
        guard let state = removed else { return }
        let rawTid = state.transferId
        let tid = rawTid.isEmpty ? complete.id : rawTid

        do {
            try state.fileHandle.close()
            guard state.received == state.manifest.size else {
                try? FileManager.default.removeItem(at: state.tempURL)
                throw LocalSandboxFSError.ioFailed(FileManagerErrorText.fileIncomplete)
            }
            let sum = state.hasher.finalize().map { String(format: "%02x", $0) }.joined()
            guard sum.lowercased() == state.manifest.sha256.lowercased() else {
                try? FileManager.default.removeItem(at: state.tempURL)
                throw LocalSandboxFSError.ioFailed(FileManagerErrorText.checksumMismatch)
            }
            let destURL = FileTransferSafety.uniqueDestinationURL(in: state.targetDir, fileName: state.fileName)
            guard FileTransferSafety.isPathInsideContainer(destURL, container: state.targetDir),
                  FileTransferSafety.isPathInsideContainer(destURL, container: LocalSandboxFS.documentsURL) else {
                try? FileManager.default.removeItem(at: state.tempURL)
                throw LocalSandboxFSError.outsideSandbox
            }
            try FileManager.default.moveItem(at: state.tempURL, to: destURL)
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
            try? FileManager.default.removeItem(at: state.tempURL)
            let msg = error.localizedDescription
            failDownloadTransfer(transferId: tid, error: msg, notifyHost: !rawTid.isEmpty)
        }
    }

    private func handleIncomingCancel(_ cancel: FileTransferCancel) {
        guard let engine else { return }
        let (removed, siblingsToClean): (IncomingFileState?, [IncomingFileState]) = lock.withLock {
            guard let state = incomingFiles.removeValue(forKey: cancel.id) else {
                return (nil, [])
            }
            let rawTid = state.transferId
            let tid = rawTid.isEmpty ? cancel.id : rawTid
            var siblings: [IncomingFileState] = []
            if !rawTid.isEmpty {
                recordCanceledTransferIdLocked(rawTid)
                approvedDownloadDirs.removeValue(forKey: rawTid)
                downloadCompletedBytes.removeValue(forKey: rawTid)
                for (fid, inc) in incomingFiles where inc.transferId == rawTid {
                    siblings.append(inc)
                    incomingFiles.removeValue(forKey: fid)
                }
            } else {
                downloadCompletedBytes.removeValue(forKey: tid)
            }
            return (state, siblings)
        }
        guard let state = removed else { return }
        try? state.fileHandle.close()
        try? FileManager.default.removeItem(at: state.tempURL)
        for inc in siblingsToClean {
            try? inc.fileHandle.close()
            try? FileManager.default.removeItem(at: inc.tempURL)
        }
        let tid = state.transferId.isEmpty ? cancel.id : state.transferId
        engine.updateState {
            $0.fileManagerState.queue.markCanceled(transferId: tid)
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
                let importedPaths = result.importedPaths
                let firstErr = result.firstErrorMessage
                if !importedPaths.isEmpty {
                    self.loadLocalDir(targetLocalDir)
                    if autoUpload {
                        self.uploadLocalPaths(importedPaths)
                        if let firstErr {
                            self.updateState { $0.fileManagerState.bannerError = firstErr }
                        }
                    } else {
                        let notice = String(format: FileManagerErrorText.importedNoticeFormat, importedPaths.count)
                        self.updateState {
                            $0.fileManagerState.local.selectedPaths = Set(importedPaths)
                            $0.fileManagerState.bannerNotice = notice
                            $0.fileManagerState.bannerError = firstErr
                        }
                    }
                } else {
                    self.updateState {
                        $0.fileManagerState.bannerError = firstErr ?? FileManagerErrorText.localImportFailed
                    }
                }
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
                    let collected = try LocalSandboxFS.collectTransferItems(paths: paths)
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
            self.fileTransferCoordinator?.registerApprovedDownload(transferId: tid, localDir: approvedDir)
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

    public func clearCompletedTransfers() {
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
        if !sendFSMessage(FSMessage(type: FSMessageType.hello, requestId: Wire.newId())) {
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
                    let initialPath = !home.isEmpty ? home : dl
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

        default:
            break
        }
    }
}
