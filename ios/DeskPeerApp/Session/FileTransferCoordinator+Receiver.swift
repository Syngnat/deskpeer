import CryptoKit
import DeskPeerCore
import Foundation

// MARK: - FileTransferCoordinator Serial Receiver & Resume Probe

extension FileTransferCoordinator {
    func handleIncomingFrame(_ data: Data) {
        rxQueue.async { [weak self] in
            guard let self else { return }
            let isClosed = self.lock.withLock { self.closed }
            guard !isClosed, let frame = try? FileTransferWire.decodeFrame(data) else { return }
            switch frame {
            case .manifest(let manifest):
                self.handleIncomingManifestOnRxQueue(manifest)
            case .chunk(let id, let offset, let payload):
                self.handleIncomingChunkOnRxQueue(id: id, offset: offset, payload: payload)
            case .complete(let complete):
                self.handleIncomingCompleteOnRxQueue(complete)
            case .cancel(let cancel):
                self.handleIncomingCancelOnRxQueue(cancel)
            }
        }
    }

    /// Runs `sweepStaleResumes` and `probeResume` on `rxQueue` so active incoming
    /// resume keys are checked atomically against `handleIncomingManifestOnRxQueue`
    /// with zero TOCTOU and zero disk I/O under `lock`.
    func probeAndSweepForResumeQuery(
        approvedDir: URL,
        relPath: String?,
        name: String,
        size: Int64,
        fingerprint: String,
        completion: @escaping (Result<ResumeProbeResult, Error>) -> Void
    ) {
        rxQueue.async { [weak self] in
            guard let self else { return }
            let isClosed = self.lock.withLock { self.closed }
            guard !isClosed else { return }
            let activeKeys = Set(self.rxActiveResumeKeys.keys)
            FileTransferResume.sweepStaleResumes(in: approvedDir, activeKeys: activeKeys)
            do {
                let probe = try FileTransferResume.probeResume(
                    approvedBase: approvedDir,
                    relPath: relPath,
                    name: name,
                    size: size,
                    fingerprint: fingerprint,
                    activeKeys: activeKeys
                )
                completion(.success(probe))
            } catch {
                completion(.failure(error))
            }
        }
    }

    func checkpointStateOnRxQueue(_ state: IncomingFileState) {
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

    func flushPreserveResumableOnRxQueue(_ files: [IncomingFileState]) {
        for inc in files {
            if !inc.resumeKey.isEmpty && inc.received > 0 {
                checkpointStateOnRxQueue(inc)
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

    func deleteIncomingFilesOnRxQueue(_ files: [IncomingFileState]) {
        for inc in files {
            try? inc.fileHandle.close()
            try? FileManager.default.removeItem(at: inc.tempURL)
            if let metaURL = inc.metaURL {
                try? FileManager.default.removeItem(at: metaURL)
            }
        }
    }

    private func handleIncomingManifestOnRxQueue(_ manifest: FileTransferManifest) {
        guard let engine else { return }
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

        // Security invariant: NEVER trust remote manifest.destDir, and NEVER accept unrecognized non-empty transferIds.
        let approvedBase: URL
        if !tid.isEmpty {
            guard let mapped = approvedDownloadDir(for: tid) else {
                return
            }
            approvedBase = mapped
        } else {
            approvedBase = LocalSandboxFS.downloadsURL
        }

        func failNonResumable(_ msg: String) {
            failDownloadTransfer(transferId: tid, error: msg, notifyHost: !tid.isEmpty)
        }

        func failResumable(_ msg: String) {
            if tid.isEmpty {
                failDownloadTransfer(transferId: "", error: msg, notifyHost: false)
            } else {
                failResumableDownloadTransfer(transferId: tid, error: msg, notifyHost: true)
            }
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
            failNonResumable(FileManagerErrorText.invalidFileName)
            return
        }

        guard FileTransferSafety.isPathInsideContainer(approvedBase, container: LocalSandboxFS.documentsURL) else {
            failNonResumable(FileManagerErrorText.invalidRelPath)
            return
        }

        var targetDir = approvedBase
        var finalFileName = safeBaseName
        let rawRel = manifest.relPath?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !rawRel.isEmpty {
            guard let cleanRel = FileTransferSafety.safeRelPath(rawRel) else {
                failNonResumable(FileManagerErrorText.invalidRelPath)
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
            failNonResumable(FileManagerErrorText.invalidRelPath)
            return
        }

        let activeRemaining: Int64 = rxIncomingFiles.values.reduce(0) { acc, st in
            acc + max(Int64(0), st.manifest.size - st.received)
        }
        let needed = max(Int64(0), manifest.size - reqOffset) + activeRemaining
        if needed > 0, let freeBytes = FileTransferResume.availableDiskSpace(at: targetDir) {
            let required = needed + FileTransferWire.resumeFreeSpaceHeadroom
            if required < needed || freeBytes < required {
                failResumable(FileManagerErrorText.insufficientDiskSpace)
                return
            }
        }

        guard rxIncomingFiles[manifest.id] == nil, rxIncomingFiles.count < 16 else {
            return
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
                            failNonResumable(FileManagerErrorText.fileIncomplete)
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
                    failNonResumable(FileManagerErrorText.invalidRelPath)
                    return
                }
                if rxActiveResumeKeys[key] != nil {
                    failResumable(FileManagerErrorText.resumeConflict)
                    return
                }
                if FileTransferResume.isSymlink(part) || FileTransferResume.isSymlink(meta) {
                    failNonResumable(FileManagerErrorText.invalidRelPath)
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
                          (partAttrs[.type] as? FileAttributeType) == .typeRegular,
                          let partLen = (partAttrs[.size] as? NSNumber)?.int64Value,
                          partLen >= reqOffset else {
                        failNonResumable(FileManagerErrorText.fileIncomplete)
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
                    failNonResumable(FileManagerErrorText.invalidRelPath)
                    return
                }
                _ = fm.createFile(atPath: part.path, contents: nil)
                handle = try FileHandle(forWritingTo: part)
                tempURL = part
                metaURL = nil
                resolvedKey = ""
                startOffset = 0
            }

            let stillAuthorized: Bool = lock.withLock {
                !closed && (tid.isEmpty || (!canceledTransferIds.contains(tid) && activeDownloads[tid] != nil))
            }
            guard stillAuthorized else {
                try? handle.close()
                if startOffset == 0 {
                    try? fm.removeItem(at: tempURL)
                    if let metaURL { try? fm.removeItem(at: metaURL) }
                }
                return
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
            rxIncomingFiles[manifest.id] = state
            if !resolvedKey.isEmpty {
                rxActiveResumeKeys[resolvedKey] = manifest.id
            }

            let effectiveTid = tid.isEmpty ? manifest.id : tid
            let displayFileName = finalFileName
            let destLabel = LocalSandboxFS.displayLabel(for: approvedBase.path)
            let baseBytes = lock.withLock { activeDownloads[effectiveTid]?.completedBytes ?? 0 }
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
            failNonResumable(error.localizedDescription)
        }
    }

    private func handleIncomingChunkOnRxQueue(id: String, offset: Int64, payload: Data) {
        guard let engine else { return }
        guard var state = rxIncomingFiles[id] else { return }
        let rawTid = state.transferId
        let effectiveTid = rawTid.isEmpty ? id : rawTid

        func failChunk(_ message: String) {
            rxIncomingFiles.removeValue(forKey: id)
            if !state.resumeKey.isEmpty {
                rxActiveResumeKeys.removeValue(forKey: state.resumeKey)
            }
            var toClean = [state]
            if !rawTid.isEmpty {
                for (fid, inc) in rxIncomingFiles where inc.transferId == rawTid {
                    toClean.append(inc)
                    rxIncomingFiles.removeValue(forKey: fid)
                    if !inc.resumeKey.isEmpty {
                        rxActiveResumeKeys.removeValue(forKey: inc.resumeKey)
                    }
                }
            }
            deleteIncomingFilesOnRxQueue(toClean)
            failDownloadTransfer(transferId: effectiveTid, error: message, notifyHost: !rawTid.isEmpty)
        }

        if offset != state.received || payload.isEmpty || state.received + Int64(payload.count) > state.manifest.size {
            failChunk(FileManagerErrorText.fileIncomplete)
            return
        }
        do {
            try state.fileHandle.seek(toOffset: UInt64(offset))
            try state.fileHandle.write(contentsOf: payload)
        } catch {
            failChunk(error.localizedDescription)
            return
        }
        state.hasher.update(data: payload)
        state.received += Int64(payload.count)
        if !state.resumeKey.isEmpty && state.received - state.lastCheckpoint >= FileTransferWire.resumeCheckpointBytes {
            checkpointStateOnRxQueue(state)
            state.lastCheckpoint = state.received
        }
        rxIncomingFiles[id] = state

        let baseBytes = lock.withLock { activeDownloads[effectiveTid]?.completedBytes ?? 0 }
        let totalSoFar = baseBytes + state.received
        if shouldEmitProgress(force: state.received >= state.manifest.size) {
            let fileName = state.fileName
            engine.updateState {
                $0.fileManagerState.queue.updateProgress(
                    transferId: effectiveTid,
                    transferredBytes: totalSoFar,
                    currentFileName: fileName
                )
            }
        }
    }

    private func handleIncomingCompleteOnRxQueue(_ complete: FileTransferComplete) {
        guard let engine else { return }
        guard let state = rxIncomingFiles.removeValue(forKey: complete.id) else { return }
        if !state.resumeKey.isEmpty {
            rxActiveResumeKeys.removeValue(forKey: state.resumeKey)
        }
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
            let completedRel = state.manifest.relPath?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let relKey = completedRel.isEmpty ? state.fileName : completedRel
            let newCompletedTotal: Int64 = lock.withLock {
                if rawTid.isEmpty {
                    return state.received
                }
                if var meta = activeDownloads[tid] {
                    meta.completedFiles += 1
                    meta.completedBytes += state.received
                    activeDownloads[tid] = meta
                    if var spec = resumableDownloads[tid] {
                        if !relKey.isEmpty { spec.completedRelPaths.insert(relKey) }
                        spec.completedFiles = meta.completedFiles
                        spec.completedBytes = meta.completedBytes
                        resumableDownloads[tid] = spec
                    }
                    return meta.completedBytes
                }
                return state.received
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
            failDownloadTransfer(transferId: tid, error: error.localizedDescription, notifyHost: !rawTid.isEmpty)
        }
    }

    private func handleIncomingCancelOnRxQueue(_ cancel: FileTransferCancel) {
        guard let engine else { return }
        guard let state = rxIncomingFiles.removeValue(forKey: cancel.id) else { return }
        if !state.resumeKey.isEmpty {
            rxActiveResumeKeys.removeValue(forKey: state.resumeKey)
        }
        let isDisconnect = cancel.reason?.trimmingCharacters(in: .whitespacesAndNewlines) == FileTransferWire.cancelReasonDisconnect
        let rawTid = state.transferId
        let tid = rawTid.isEmpty ? cancel.id : rawTid
        var siblings: [IncomingFileState] = []
        if !rawTid.isEmpty {
            for (fid, inc) in rxIncomingFiles where inc.transferId == rawTid {
                siblings.append(inc)
                rxIncomingFiles.removeValue(forKey: fid)
                if !inc.resumeKey.isEmpty {
                    rxActiveResumeKeys.removeValue(forKey: inc.resumeKey)
                }
            }
            lock.withLock {
                if !isDisconnect {
                    recordCanceledTransferIdLocked(rawTid)
                    resumableDownloads.removeValue(forKey: rawTid)
                }
                activeDownloads.removeValue(forKey: rawTid)
            }
        }
        if isDisconnect {
            flushPreserveResumableOnRxQueue([state] + siblings)
            let canRes = lock.withLock { isTransferResumableLocked(tid) }
            engine.updateState {
                $0.fileManagerState.queue.markFailed(transferId: tid, error: FileManagerErrorText.channelClosed, resumable: canRes)
            }
        } else {
            deleteIncomingFilesOnRxQueue([state] + siblings)
            engine.updateState {
                $0.fileManagerState.queue.markCanceled(transferId: tid)
            }
        }
    }
}
