import DeskPeerCore
import Foundation
import WebRTC

// MARK: - WebRTCSessionEngine File Manager & FS DataChannel Extension

extension WebRTCSessionEngine {
    func captureFileTransferResumeSnapshot() -> FileTransferReconnectSnapshot? {
        guard let coordinator = fileTransferCoordinator else { return nil }
        let jobs = state.fileManagerState.queue.jobs
        return coordinator.captureResumeSnapshot(from: jobs)
    }

    func restoreFileTransferResumeSnapshot(_ snapshot: FileTransferReconnectSnapshot) {
        fileTransferCoordinator?.restoreResumeSnapshot(snapshot)
        updateState {
            for job in snapshot.jobs.reversed() {
                if !$0.fileManagerState.queue.jobs.contains(where: { $0.id == job.id }) {
                    $0.fileManagerState.queue.enqueue(job)
                }
            }
        }
    }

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
                    autoUpload: autoUpload,
                    stagedCleanupDir: nil
                )
            }
        }
    }

    internal func applyImportedLocalPaths(
        _ importedPaths: [String],
        in targetLocalDir: String,
        firstErrorMessage: String?,
        autoUpload: Bool,
        stagedCleanupDir: String? = nil
    ) {
        if !importedPaths.isEmpty {
            if stagedCleanupDir == nil {
                self.loadLocalDir(targetLocalDir)
            }
            if autoUpload {
                self.uploadLocalPaths(importedPaths, stagedCleanupDir: stagedCleanupDir)
                if let firstErrorMessage {
                    self.updateState { $0.fileManagerState.bannerError = firstErrorMessage }
                }
            } else {
                PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(stagedCleanupDir)
                let notice = String(format: FileManagerErrorText.importedNoticeFormat, importedPaths.count)
                self.updateState {
                    $0.fileManagerState.local.selectedPaths = Set(importedPaths)
                    $0.fileManagerState.bannerNotice = notice
                    $0.fileManagerState.bannerError = firstErrorMessage
                }
            }
        } else {
            PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(stagedCleanupDir)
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

    public func uploadLocalPaths(_ paths: [String], stagedCleanupDir: String? = nil) {
        DispatchQueue.main.async {
            guard !self.isClosed() else {
                PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(stagedCleanupDir)
                return
            }
            guard self.state.permissions.files else {
                PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(stagedCleanupDir)
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.permissionDisabled
                self.state = next
                return
            }
            let filesOpen = self.withStateLock { !self.closed && self.filesChannel?.readyState == .open }
            guard filesOpen else {
                PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(stagedCleanupDir)
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.channelNotOpen
                self.state = next
                return
            }
            let currentRemote = self.state.fileManagerState.remote.currentPath.trimmingCharacters(in: .whitespacesAndNewlines)
            let targetRemoteDir = currentRemote.isEmpty ? self.state.fileManagerState.remoteDownloadDir : currentRemote
            guard !targetRemoteDir.isEmpty else {
                PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(stagedCleanupDir)
                var next = self.state
                next.fileManagerState.bannerError = FileManagerErrorText.selectRemoteDirectoryFirst
                self.state = next
                return
            }
            let remoteSep = self.state.fileManagerState.remote.separator
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                guard let self, !self.isClosed() else {
                    PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(stagedCleanupDir)
                    return
                }
                guard self.hasFilesPermission() else {
                    PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(stagedCleanupDir)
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
                        totalBytes: collected.totalBytes,
                        stagedCleanupDir: stagedCleanupDir
                    )
                } catch {
                    PhotoLibraryFileImporter.removeStagedBatchDirectoryIfSafe(stagedCleanupDir)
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
                let errCode = msg.errorCode?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
                let err = FileManagerErrorText.localized(code: msg.errorCode, fallback: msg.error)
                let recoverableCodes: Set<String> = [
                    "too_many_requests",
                    "resume_conflict",
                    "resume_probe_transient",
                    "insufficient_disk_space",
                ]
                if recoverableCodes.contains(errCode) {
                    fileTransferCoordinator?.failResumableDownloadTransfer(transferId: tid, error: err, notifyHost: false)
                } else {
                    fileTransferCoordinator?.failDownloadTransfer(transferId: tid, error: err, notifyHost: false)
                }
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
            let resumeBase: (files: Int, bytes: Int64) = fileTransferCoordinator?.downloadResumeBase(for: tid) ?? (files: 0, bytes: 0)
            updateState {
                $0.fileManagerState.queue.markDownloadAck(
                    transferId: tid,
                    fileCount: fileCount,
                    totalBytes: totalBytes,
                    ok: true,
                    error: nil,
                    baseCompletedFiles: resumeBase.files,
                    baseCompletedBytes: resumeBase.bytes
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
            fileTransferCoordinator?.probeAndSweepForResumeQuery(
                approvedDir: approvedDir,
                relPath: msg.relPath,
                name: msg.name ?? "",
                size: msg.fileSize ?? -1,
                fingerprint: msg.fingerprint ?? ""
            ) { [weak self] result in
                guard let self, !self.isClosed() else { return }
                switch result {
                case .success(let probe):
                    _ = self.sendFSMessage(FSMessage(
                        type: FSMessageType.resumeAck,
                        requestId: reqId,
                        transferId: tid,
                        ok: true,
                        resumeKey: probe.resumeKey,
                        resumeOffset: probe.resumeOffset,
                        tailSha256: probe.tailSha256.isEmpty ? nil : probe.tailSha256
                    ))
                case .failure(let error):
                    let isConflict = (error as? FileTransferResumeError) == .resumeConflict
                    _ = self.sendFSMessage(FSMessage(
                        type: FSMessageType.resumeAck,
                        requestId: reqId,
                        transferId: tid,
                        ok: false,
                        error: error.localizedDescription,
                        errorCode: isConflict ? "resume_conflict" : nil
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
