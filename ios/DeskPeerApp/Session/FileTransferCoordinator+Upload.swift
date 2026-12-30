import CryptoKit
import DeskPeerCore
import Foundation

extension FileTransferCoordinator {
    // MARK: - Upload Runner

    func pumpNextUpload() {
        let batch: PendingUploadBatch? = lock.withLock {
            guard !closed, activeUploadTransferId == nil, activeUploadTask == nil else { return nil }
            while !pendingUploads.isEmpty {
                let next = pendingUploads.removeFirst()
                if let spec = resumableUploads[next.transferId], spec.runGen != next.runGen {
                    continue
                }
                activeUploadTransferId = next.transferId
                activeUploadGen = next.runGen
                return next
            }
            return nil
        }
        guard let batch else { return }
        let task = Task.detached(priority: .userInitiated) { [weak self] in
            guard let self else { return }
            await self.runUploadBatch(batch)
            self.lock.withLock {
                if self.activeUploadTransferId == batch.transferId && self.activeUploadGen == batch.runGen {
                    self.activeUploadTask = nil
                    self.activeUploadTransferId = nil
                    self.activeUploadGen = 0
                }
            }
            self.pumpNextUpload()
        }
        var shouldCancelTask = false
        lock.withLock {
            if closed {
                shouldCancelTask = true
            } else if activeUploadTransferId == batch.transferId && activeUploadGen == batch.runGen {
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
        guard isCurrentUploadGen(tid, gen: batch.runGen) else { return }
        engine.updateState {
            $0.fileManagerState.queue.markRunning(transferId: tid)
        }

        let fileItems = batch.items.filter { !$0.isDir }
        let emptyDirs = batch.items.filter { $0.isDir }

        if !emptyDirs.isEmpty {
            guard engine.hasFilesPermission() else {
                let err = FileManagerErrorText.permissionDisabled
                if isCurrentUploadGen(tid, gen: batch.runGen) {
                    engine.updateState {
                        $0.fileManagerState.queue.markFailed(transferId: tid, error: err)
                        $0.fileManagerState.bannerError = err
                    }
                }
                return
            }
            guard engine.isFSChannelOpen() else {
                let err = FileManagerErrorText.channelNotOpen
                if isCurrentUploadGen(tid, gen: batch.runGen) {
                    let canRes = lock.withLock { isTransferResumableLocked(tid) }
                    engine.updateState {
                        $0.fileManagerState.queue.markFailed(transferId: tid, error: err, resumable: canRes)
                        $0.fileManagerState.bannerError = err
                    }
                }
                return
            }
            let dirsToCreate = deduplicatedMkdirSteps(
                baseDir: batch.remoteDestDir,
                relPaths: emptyDirs.map(\.relPath),
                separator: batch.remoteSeparator
            )
            for step in dirsToCreate {
                if Task.isCancelled || engine.isClosed() || isTransferCanceled(tid) || !isCurrentUploadGen(tid, gen: batch.runGen) {
                    finishAbortedUpload(transferId: tid, gen: batch.runGen, engine: engine)
                    return
                }
                guard engine.hasFilesPermission() else {
                    let err = FileManagerErrorText.permissionDisabled
                    if isCurrentUploadGen(tid, gen: batch.runGen) {
                        engine.updateState {
                            $0.fileManagerState.queue.markFailed(transferId: tid, error: err)
                            $0.fileManagerState.bannerError = err
                        }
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
                    if isCurrentUploadGen(tid, gen: batch.runGen) {
                        let canRes = lock.withLock { isTransferResumableLocked(tid) }
                        engine.updateState {
                            $0.fileManagerState.queue.markFailed(transferId: tid, error: err, resumable: canRes)
                            $0.fileManagerState.bannerError = err
                        }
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
                if isCurrentUploadGen(tid, gen: batch.runGen) {
                    engine.updateState {
                        $0.fileManagerState.queue.markFileCompleted(
                            transferId: tid,
                            completedBytesTotal: snapshotCompleted
                        )
                    }
                }
                continue
            }
            if Task.isCancelled || engine.isClosed() || isTransferCanceled(tid) || !isCurrentUploadGen(tid, gen: batch.runGen) {
                finishAbortedUpload(transferId: tid, gen: batch.runGen, engine: engine)
                return
            }
            guard engine.hasFilesPermission() else {
                let err = FileManagerErrorText.permissionDisabled
                if isCurrentUploadGen(tid, gen: batch.runGen) {
                    engine.updateState {
                        $0.fileManagerState.queue.markFailed(transferId: tid, error: err, resumable: false)
                        $0.fileManagerState.bannerError = err
                    }
                }
                return
            }
            do {
                try await streamSingleFile(
                    item: item,
                    transferId: tid,
                    runGen: batch.runGen,
                    remoteDestDir: batch.remoteDestDir,
                    completedBytesBeforeCurrent: completedBytesBeforeCurrent,
                    batchTotalBytes: batch.totalBytes,
                    engine: engine
                )
                lock.withLock {
                    if resumableUploads[tid]?.runGen == batch.runGen {
                        resumableUploads[tid]?.completedRelPaths.insert(item.relPath)
                    }
                }
                completedBytesBeforeCurrent += item.size
                let snapshotCompleted = completedBytesBeforeCurrent
                if isCurrentUploadGen(tid, gen: batch.runGen) {
                    engine.updateState {
                        $0.fileManagerState.queue.markFileCompleted(
                            transferId: tid,
                            completedBytesTotal: snapshotCompleted
                        )
                    }
                }
            } catch is CancellationError {
                finishAbortedUpload(transferId: tid, gen: batch.runGen, engine: engine)
                return
            } catch {
                guard isCurrentUploadGen(tid, gen: batch.runGen) else { return }
                if isDisconnectInterrupted(tid) {
                    finishAbortedUpload(transferId: tid, gen: batch.runGen, engine: engine)
                    return
                }
                let errText = error.localizedDescription.isEmpty
                    ? FileManagerErrorText.localized(code: nil, fallback: nil)
                    : error.localizedDescription
                let isPermanent = isPermanentUploadError(error)
                let canRes = !isPermanent && lock.withLock { isTransferResumableLocked(tid) }
                engine.updateState {
                    $0.fileManagerState.queue.markFailed(transferId: tid, error: errText, resumable: canRes)
                    $0.fileManagerState.bannerError = errText
                }
                return
            }
        }

        if Task.isCancelled || engine.isClosed() || isTransferCanceled(tid) || !isCurrentUploadGen(tid, gen: batch.runGen) {
            finishAbortedUpload(transferId: tid, gen: batch.runGen, engine: engine)
            return
        }
        let completedCleanupDir: String? = lock.withLock {
            let removed = resumableUploads.removeValue(forKey: tid)
            disconnectInterruptedIds.remove(tid)
            return removed?.stagedCleanupDir
        }
        PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(completedCleanupDir)
        engine.updateState {
            $0.fileManagerState.queue.markCompleted(transferId: tid)
        }
        engine.refreshRemoteDirIfMatches(batch.remoteDestDir)
    }

    private func isPermanentUploadError(_ error: Error) -> Bool {
        if let fsErr = error as? LocalSandboxFSError {
            switch fsErr {
            case .invalidName, .protectedPath, .outsideSandbox, .fileTooLarge, .tooManyFiles, .batchTooLarge:
                return true
            case .alreadyExists, .noTransferableFiles, .ioFailed:
                return false
            }
        }
        return false
    }

    private func finishAbortedUpload(transferId: String, gen: UInt64, engine: WebRTCSessionEngine) {
        guard isCurrentUploadGen(transferId, gen: gen) else { return }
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
    ) async throws -> ResumeQueryOutcome {
        guard engine.isFSChannelOpen() else {
            return .transientFailure(FileManagerErrorText.channelNotOpen)
        }
        let reqId = Wire.newId()
        let ack: FSMessage? = await withTaskCancellationHandler {
            await withCheckedContinuation { cont in
                let registered: Bool = lock.withLock {
                    guard !closed,
                          !canceledTransferIds.contains(transferId),
                          !disconnectInterruptedIds.contains(transferId),
                          !Task.isCancelled else {
                        return false
                    }
                    resumeWaiters[reqId] = ResumeWaiter(transferId: transferId, continuation: cont)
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
                    removed?.continuation.resume(returning: nil)
                    return
                }
                Task.detached { [weak self] in
                    try? await Task.sleep(nanoseconds: Self.resumeQueryTimeoutNs)
                    guard let self else { return }
                    let timedOut = self.lock.withLock { self.resumeWaiters.removeValue(forKey: reqId) }
                    timedOut?.continuation.resume(returning: nil)
                }
            }
        } onCancel: { [weak self] in
            guard let self else { return }
            let cancelled = self.lock.withLock { self.resumeWaiters.removeValue(forKey: reqId) }
            cancelled?.continuation.resume(returning: nil)
        }
        if Task.isCancelled || isTransferCanceled(transferId) {
            throw CancellationError()
        }
        guard let ack else {
            return .transientFailure(FileManagerErrorText.channelNotOpen)
        }
        if !ack.isOK {
            let code = ack.errorCode?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
            if code == "resume_conflict" {
                return .conflict
            }
            let errText = FileManagerErrorText.localized(code: ack.errorCode, fallback: ack.error)
            return .transientFailure(errText)
        }
        guard let key = ack.resumeKey?.trimmingCharacters(in: .whitespacesAndNewlines),
              FileTransferSafety.isValidFileId(key) else {
            return .transientFailure(FileManagerErrorText.fileIncomplete)
        }
        return .ok(ResumeProbeResult(
            resumeKey: key,
            resumeOffset: max(Int64(0), ack.resumeOffset ?? 0),
            tailSha256: ack.tailSha256 ?? ""
        ))
    }

    private func streamSingleFile(
        item: LocalTransferItem,
        transferId: String,
        runGen: UInt64,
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
                let outcome = try await queryResumeFromHost(
                    transferId: transferId,
                    remoteDestDir: remoteDestDir,
                    relPath: item.relPath,
                    fileName: fileName,
                    size: size,
                    fingerprint: fp,
                    engine: engine
                )
                switch outcome {
                case .ok(let probe):
                    resumeKey = probe.resumeKey
                    if probe.resumeOffset > 0 && probe.resumeOffset < size && !probe.tailSha256.isEmpty {
                        // Propagate local TailSHA256 read errors instead of truncating existing remote .part.
                        let localTail = try FileTransferResume.tailSHA256(url: fileURL, endOffset: probe.resumeOffset)
                        if localTail.lowercased() == probe.tailSha256.lowercased() {
                            startOffset = probe.resumeOffset
                        }
                    }
                case .conflict:
                    throw LocalSandboxFSError.ioFailed(FileManagerErrorText.resumeConflict)
                case .transientFailure(let reason):
                    throw LocalSandboxFSError.ioFailed(reason)
                }
            }
        } else {
            shaHex = try computeSHA256(url: fileURL, expectedSize: size)
        }

        try Task.checkCancellation()
        if engine.isClosed() || isTransferCanceled(transferId) || !isCurrentUploadGen(transferId, gen: runGen) {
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

        if isCurrentUploadGen(transferId, gen: runGen) {
            let initialTransferred = completedBytesBeforeCurrent + startOffset
            engine.updateState {
                $0.fileManagerState.queue.updateProgress(
                    transferId: transferId,
                    transferredBytes: initialTransferred,
                    totalBytes: batchTotalBytes,
                    currentFileName: fileName
                )
            }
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
                if Task.isCancelled || engine.isClosed() || isTransferCanceled(transferId) || !isCurrentUploadGen(transferId, gen: runGen) {
                    throw CancellationError()
                }
                guard engine.hasFilesPermission() else {
                    throw LocalSandboxFSError.ioFailed(FileManagerErrorText.permissionDisabled)
                }

                while true {
                    if Task.isCancelled || engine.isClosed() || isTransferCanceled(transferId) || !isCurrentUploadGen(transferId, gen: runGen) {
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
                if shouldEmitProgress(force: offset >= size) && isCurrentUploadGen(transferId, gen: runGen) {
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
            if engine.filesChannelBufferedAmount() != nil {
                let reason = isDisconnectInterrupted(transferId)
                    ? FileTransferWire.cancelReasonDisconnect
                    : error.localizedDescription
                if let cancelFrame = try? FileTransferWire.encodeCancel(FileTransferCancel(id: fileId, reason: reason)) {
                    _ = engine.sendFilesBinaryFrame(cancelFrame)
                }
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

}
