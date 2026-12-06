import DeskPeerCore
import Foundation
import WebRTC

extension WebRTCSessionEngine {
    public func requestAgentCatalog(refresh: Bool = false) {
        updateState {
            $0.agentState.isRefreshingCatalog = true
            if refresh || !$0.agentState.catalogLoaded {
                $0.agentState.errorBanner = nil
            }
        }
        let msg = AgentMessage(
            type: AgentMessage.typeCatalog,
            requestId: Wire.newId(),
            refresh: refresh ? true : nil
        )
        if case .failure(let err) = sendAgentMessage(msg) {
            updateState {
                $0.agentState.isRefreshingCatalog = false
                $0.agentState.errorBanner = err.localizedMessage
            }
        }
    }

    public func addAgentRoot(_ cwd: String) {
        let trimmed = cwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        let reqId = Wire.newId()
        updateState {
            $0.agentState = AgentStreamReducer.beginAddRoot(state: $0.agentState, cwd: trimmed, requestId: reqId)
        }
        let msg = AgentMessage(
            type: AgentMessage.typeAddRoot,
            requestId: reqId,
            cwd: trimmed
        )
        if case .failure(let err) = sendAgentMessage(msg) {
            updateState {
                if $0.agentState.pendingAddRootRequestId == reqId {
                    $0.agentState.addingRootPath = nil
                    $0.agentState.pendingAddRootRequestId = nil
                }
                $0.agentState.errorBanner = err.localizedMessage
            }
        }
    }

    public func listAgentDirs(cwd: String) {
        let trimmed = cwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        let reqId = Wire.newId()
        withStateLock {
            if let prev = agentPendingListDirsRequestId, !prev.isEmpty, prev != reqId {
                agentStaleListDirsRequestIds.removeAll { $0 == prev }
                agentStaleListDirsRequestIds.append(prev)
                if agentStaleListDirsRequestIds.count > 16 {
                    agentStaleListDirsRequestIds.removeFirst(agentStaleListDirsRequestIds.count - 16)
                }
            }
            agentPendingListDirsRequestId = reqId
        }
        updateState {
            $0.agentState = AgentStreamReducer.beginListDirs(state: $0.agentState, cwd: trimmed, requestId: reqId)
        }
        if case .failure(let err) = sendAgentMessage(
            AgentMessage(
                type: AgentMessage.typeListDirs,
                requestId: reqId,
                cwd: trimmed
            )
        ) {
            withStateLock {
                if agentPendingListDirsRequestId == reqId {
                    agentPendingListDirsRequestId = nil
                }
            }
            updateState {
                if $0.agentState.pendingListDirsRequestId == reqId {
                    $0.agentState.pendingListDirsRequestId = nil
                    $0.agentState.isLoadingDirs = false
                }
                $0.agentState.errorBanner = err.localizedMessage
            }
        }
    }

    public func requestAgentHistory() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            _ = self.sendAgentMessage(
                AgentMessage(
                    type: AgentMessage.typeHistoryList,
                    requestId: Wire.newId()
                )
            )
        }
    }

    public func selectAgent(_ agentId: String) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let trimmed = agentId.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmed.isEmpty else { return }
            if let target = self.state.agentState.agents.first(where: { $0.id == trimmed }),
               !target.isSelectable {
                return
            }
            let previousMode = self.state.agentState.interactionMode
            let previousAgent = self.state.agentState.selectedAgentId
            if previousAgent != trimmed,
               let activeRun = self.state.agentState.activeRunId, !activeRun.isEmpty {
                _ = self.sendAgentMessage(AgentMessage(type: AgentMessage.typeCancel, requestId: Wire.newId(), runId: activeRun))
            }
            let nextAgentState = AgentStreamReducer.selectAgent(state: self.state.agentState, agentId: trimmed)
            var next = self.state
            next.agentState = nextAgentState
            self.state = next

            if previousMode == .pty && nextAgentState.interactionMode == .chat {
                self.closeAgentPtyChannelOnMain()
            } else if nextAgentState.interactionMode == .pty &&
                (previousMode != .pty || previousAgent != nextAgentState.selectedAgentId) {
                self.reopenAgentPtyOnMain()
            }
        }
    }

    public func selectAgentWorkspace(_ cwd: String) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let previousCwd = self.state.agentState.selectedCwd
            let trimmed = cwd.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty && !AgentPathHelper.pathsEqual(previousCwd, trimmed),
               let activeRun = self.state.agentState.activeRunId, !activeRun.isEmpty {
                _ = self.sendAgentMessage(AgentMessage(type: AgentMessage.typeCancel, requestId: Wire.newId(), runId: activeRun))
            }
            let nextAgentState = AgentStreamReducer.selectWorkspace(state: self.state.agentState, cwd: cwd)
            var next = self.state
            next.agentState = nextAgentState
            self.state = next

            if nextAgentState.interactionMode == .pty && !AgentPathHelper.pathsEqual(previousCwd, nextAgentState.selectedCwd) {
                self.reopenAgentPtyOnMain()
            }
        }
    }

    public func selectAgentModeOption(_ mode: String) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState = AgentStreamReducer.selectMode(state: next.agentState, mode: mode)
            self.state = next
        }
    }

    @MainActor
    @discardableResult
    public func sendAgentPrompt(_ rawPrompt: String) -> Bool {
        let prompt = rawPrompt.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !prompt.isEmpty, !isClosed() else { return false }
        let current = state.agentState
        let cwd = current.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !current.isRunning,
              current.hasSelectableAgent,
              !cwd.isEmpty else {
            return false
        }
        let runId = Wire.newId()
        let msg = AgentMessage(
            type: AgentMessage.typeRun,
            requestId: Wire.newId(),
            runId: runId,
            agentId: current.selectedAgentId,
            cwd: cwd,
            prompt: prompt,
            conversationId: current.conversationId.isEmpty ? nil : current.conversationId,
            mode: current.selectedMode.isEmpty ? nil : current.selectedMode
        )
        switch sendAgentMessage(msg) {
        case .success:
            var next = state
            next.agentState = AgentStreamReducer.appendUserPrompt(state: current, runId: runId, prompt: prompt)
            state = next
            return true
        case .failure(let err):
            var next = state
            next.agentState.errorBanner = err.localizedMessage
            state = next
            return false
        }
    }

    public func cancelAgentRun() {
        DispatchQueue.main.async {
            guard !self.isClosed(), let activeRunId = self.state.agentState.activeRunId, !activeRunId.isEmpty else {
                return
            }
            let sendResult = self.sendAgentMessage(
                AgentMessage(
                    type: AgentMessage.typeCancel,
                    requestId: Wire.newId(),
                    runId: activeRunId
                )
            )
            let errText: String?
            if case .failure(let err) = sendResult {
                errText = err.localizedMessage
            } else {
                errText = nil
            }
            var next = self.state
            next.agentState = AgentStreamReducer.discardActiveRun(state: next.agentState, error: errText)
            self.state = next
        }
    }

    public func switchAgentInteractionMode(_ mode: AgentInteractionMode) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let current = self.state.agentState
            if current.interactionMode == mode {
                if mode == .pty && !current.ptyReady &&
                    !self.withStateLock({ self.agentPtyOpening || self.agentPtyReady }) {
                    self.reopenAgentPtyOnMain()
                }
                return
            }
            if mode == .chat && !current.canUseChat { return }
            if mode == .pty && (!current.canUsePty || current.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty) {
                return
            }

            if mode == .pty {
                if let activeRun = current.activeRunId, !activeRun.isEmpty {
                    _ = self.sendAgentMessage(AgentMessage(type: AgentMessage.typeCancel, requestId: Wire.newId(), runId: activeRun))
                }
                var next = self.state
                next.agentState = AgentStreamReducer.discardActiveRun(state: current, error: nil)
                next.agentState.interactionMode = .pty
                next.agentState.errorBanner = nil
                self.state = next
                self.reopenAgentPtyOnMain()
            } else {
                self.closeAgentPtyChannelOnMain()
                var next = self.state
                next.agentState.interactionMode = .chat
                next.agentState.ptyReady = false
                next.agentState.ptyExited = false
                next.agentState.ptyExitCode = nil
                next.agentState.ptyError = nil
                next.agentState.ptyLines = []
                next.agentState.ptyTitle = ""
                next.agentState.errorBanner = nil
                self.state = next
            }
        }
    }

    public func openAgentHistory(_ item: AgentHistoryItem) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let targetAgentId = item.agentId.trimmingCharacters(in: .whitespacesAndNewlines)
            if !targetAgentId.isEmpty && !self.state.agentState.agents.isEmpty {
                let existing = self.state.agentState.agents.first(where: { $0.id == targetAgentId })
                if existing == nil || existing?.isSelectable != true {
                    var next = self.state
                    next.agentState = AgentStreamReducer.openHistory(state: next.agentState, item: item)
                    self.state = next
                    return
                }
            }
            let previousMode = self.state.agentState.interactionMode
            if let activeRun = self.state.agentState.activeRunId, !activeRun.isEmpty {
                _ = self.sendAgentMessage(AgentMessage(type: AgentMessage.typeCancel, requestId: Wire.newId(), runId: activeRun))
            }
            var next = self.state
            next.agentState = AgentStreamReducer.openHistory(state: next.agentState, item: item)
            self.state = next
            if previousMode == .pty && next.agentState.interactionMode == .chat {
                self.closeAgentPtyChannelOnMain()
            } else if next.agentState.interactionMode == .pty {
                self.reopenAgentPtyOnMain()
            }
        }
    }

    public func newAgentConversation() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            if let activeRun = self.state.agentState.activeRunId, !activeRun.isEmpty {
                _ = self.sendAgentMessage(AgentMessage(type: AgentMessage.typeCancel, requestId: Wire.newId(), runId: activeRun))
            }
            var next = self.state
            next.agentState = AgentStreamReducer.startNewConversation(state: next.agentState)
            self.state = next
            if next.agentState.interactionMode == .pty {
                self.reopenAgentPtyOnMain()
            }
        }
    }

    public func sendAgentPtyText(_ text: String) {
        guard !text.isEmpty else { return }
        sendAgentPtyBytes(Data(text.utf8))
    }

    public func sendAgentPtyBytes(_ data: Data) {
        guard !data.isEmpty else { return }
        let (readyToSend, ch) = withStateLock { () -> (Bool, RTCDataChannel?) in
            guard !closed, agentPtyReady, !agentPtyOpening else { return (false, nil) }
            return (true, agentChannel)
        }
        guard readyToSend else { return }
        guard let ch, ch.readyState == .open else {
            let msg = AgentSendError.channelNotOpen.localizedMessage
            updateState {
                $0.agentState.ptyError = msg
                $0.agentState.errorBanner = msg
            }
            return
        }
        let chunkLimit = min(16 * 1024, AgentPolicy.maxPtyChunk)
        var offset = data.startIndex
        while offset < data.endIndex {
            let nextEnd = data.index(offset, offsetBy: chunkLimit, limitedBy: data.endIndex) ?? data.endIndex
            let slice = Data(data[offset..<nextEnd])
            let encoded = AgentPolicy.encodePtyData(slice)
            if case .failure(let err) = sendAgentMessage(
                AgentMessage(type: AgentMessage.typePtyInput, data: encoded),
                on: ch
            ) {
                updateState {
                    $0.agentState.ptyError = err.localizedMessage
                    $0.agentState.errorBanner = err.localizedMessage
                }
                return
            }
            offset = nextEnd
        }
    }

    public func resizeAgentPty(cols: Int, rows: Int) {
        let clamped = TerminalPolicy.clampSize(cols: cols, rows: rows)
        let (changed, canSendResize, gen) = withStateLock { () -> (Bool, Bool, UInt64) in
            if closed { return (false, false, agentPtyGeneration) }
            agentPtyHasMeasuredViewport = true
            if agentPtyCols == clamped.cols && agentPtyRows == clamped.rows {
                return (false, false, agentPtyGeneration)
            }
            agentPtyCols = clamped.cols
            agentPtyRows = clamped.rows
            return (true, agentPtyReady && !agentPtyOpening, agentPtyGeneration)
        }
        guard changed else { return }
        agentTerminalScreen.resize(cols: clamped.cols, rows: clamped.rows)
        scheduleAgentPtySnapshotPublish(markReady: false, expectedGeneration: gen)
        guard canSendResize else { return }
        scheduleDebouncedPtyResize(expectedGeneration: gen)
    }

    public func clearAgentPty() {
        agentTerminalScreen.clear()
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let snap = self.agentTerminalScreen.snapshot()
            var next = self.state
            next.agentState.ptyLines = snap.lines
            self.state = next
        }
    }

    public func restartAgentPty() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            self.reopenAgentPtyOnMain()
        }
    }

    public func clearAgentError() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState.errorBanner = nil
            next.agentState.ptyError = nil
            self.state = next
        }
    }

    // MARK: - Internal Agent Channel Hooks

    func onAgentChannelOpen() {
        let (chToRequest, awaitingFreshCatalog) = withStateLock { () -> (RTCDataChannel?, Bool) in
            guard !closed, let ch = agentChannel, ch.readyState == .open else {
                return (nil, agentAwaitingFreshCatalog)
            }
            if !agentCatalogRequested {
                agentCatalogRequested = true
                agentAwaitingFreshCatalog = true
                return (ch, true)
            }
            return (nil, agentAwaitingFreshCatalog)
        }
        if let ch = chToRequest {
            if case .failure(let err) = sendAgentMessage(
                AgentMessage(type: AgentMessage.typeCatalog, requestId: Wire.newId()),
                on: ch
            ) {
                withStateLock {
                    agentCatalogRequested = false
                }
                updateState {
                    $0.agentState.isRefreshingCatalog = false
                    $0.agentState.errorBanner = err.localizedMessage
                }
            }
            // Wait for the fresh catalog response before auto-opening PTY on connect/reconnect.
            return
        }
        guard !awaitingFreshCatalog else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let st = self.state.agentState
            if st.interactionMode == .pty &&
                st.hasSelectableAgent &&
                !st.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
                !self.withStateLock({ self.agentPtyOpening || self.agentPtyReady }) {
                self.reopenAgentPtyOnMain()
            }
        }
    }

    func enableAgentModeOnMain() {
        withStateLock {
            agentModeFlag = true
        }
        videoWatchdog?.cancel()
        videoWatchdog = nil
        var next = state
        next.agentMode = true
        state = next
        onAgentChannelOpen()
    }

    func handleAgentBuffer(_ data: Data) {
        guard let msg = try? Wire.decoder.decode(AgentMessage.self, from: data) else {
            return
        }
        let msgType = msg.type.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let msgReqId = msg.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let capturedGen = withStateLock { agentPtyGeneration }

        if msgType == AgentMessage.typePtyOutput {
            guard let encoded = msg.data, !encoded.isEmpty,
                  let raw = try? AgentPolicy.decodePtyData(encoded),
                  !raw.isEmpty else {
                return
            }
            let canAcceptOutput = withStateLock {
                !closed &&
                    agentPtyGeneration == capturedGen &&
                    agentPtyReady &&
                    !agentPtyOpening &&
                    (msgReqId.isEmpty || agentPtyActiveRequestId == msgReqId)
            }
            guard canAcceptOutput else { return }
            agentTerminalScreen.write(raw)
            scheduleAgentPtySnapshotPublish(markReady: false, expectedGeneration: capturedGen)
            return
        }

        var followUpResize: (ch: RTCDataChannel, cols: Int, rows: Int)? = nil
        var isNonPtyRequestError = false
        var isPtyFailure = false

        if msgType == AgentMessage.typeCatalog {
            withStateLock {
                agentAwaitingFreshCatalog = false
                agentPendingListDirsRequestId = nil
                agentStaleListDirsRequestIds.removeAll()
            }
        } else if msgType == AgentMessage.typeDirs {
            let acceptedDirs = withStateLock { () -> Bool in
                guard !closed else { return false }
                if !msgReqId.isEmpty {
                    if agentStaleListDirsRequestIds.contains(msgReqId) {
                        return false
                    }
                    if let pending = agentPendingListDirsRequestId, !pending.isEmpty, pending != msgReqId {
                        return false
                    }
                }
                agentPendingListDirsRequestId = nil
                return true
            }
            guard acceptedDirs else { return }
        } else if msgType == AgentMessage.typePtyReady {
            let result = withStateLock { () -> (accepted: Bool, screenSize: (Int, Int)?, resize: (RTCDataChannel, Int, Int)?) in
                guard !closed, agentPtyGeneration == capturedGen else {
                    return (false, nil, nil)
                }
                if !msgReqId.isEmpty {
                    guard agentPtyActiveRequestId == msgReqId else {
                        return (false, nil, nil)
                    }
                } else if !agentPtyOpening && agentPtyActiveRequestId == nil {
                    return (false, nil, nil)
                }
                agentPtyOpening = false
                agentPtyReady = true
                agentPtyOpenSent = true
                agentPtyResizeWorkItem?.cancel()
                agentPtyResizeWorkItem = nil

                if agentPtyHasMeasuredViewport {
                    let localCols = agentPtyCols
                    let localRows = agentPtyRows
                    var pendingResize: (RTCDataChannel, Int, Int)? = nil
                    if let c = msg.cols, let r = msg.rows, c > 0, r > 0 {
                        let readySize = TerminalPolicy.clampSize(cols: c, rows: r)
                        if (readySize.cols != localCols || readySize.rows != localRows),
                           let ch = agentChannel, ch.readyState == .open {
                            pendingResize = (ch, localCols, localRows)
                        }
                    }
                    return (true, (localCols, localRows), pendingResize)
                } else if let c = msg.cols, let r = msg.rows, c > 0, r > 0 {
                    let readySize = TerminalPolicy.clampSize(cols: c, rows: r)
                    agentPtyCols = readySize.cols
                    agentPtyRows = readySize.rows
                    return (true, (readySize.cols, readySize.rows), nil)
                }
                return (true, nil, nil)
            }
            guard result.accepted else { return }
            if let size = result.screenSize {
                agentTerminalScreen.resize(cols: size.0, rows: size.1)
            }
            followUpResize = result.resize
        } else if msgType == AgentMessage.typePtyExit {
            let accepted = withStateLock { () -> Bool in
                guard !closed, agentPtyGeneration == capturedGen else { return false }
                if !msgReqId.isEmpty {
                    guard agentPtyActiveRequestId == msgReqId else { return false }
                } else if !agentPtyOpening && !agentPtyReady && agentPtyActiveRequestId == nil {
                    return false
                }
                agentPtyOpenSent = false
                agentPtyOpening = false
                agentPtyReady = false
                agentPtyActiveRequestId = nil
                agentPtyResizeWorkItem?.cancel()
                agentPtyResizeWorkItem = nil
                return true
            }
            guard accepted else { return }
        } else if msgType == AgentMessage.typeError {
            let (dropStaleError, nonPtyError, ptyFailed) = withStateLock { () -> (Bool, Bool, Bool) in
                let activeReq = agentPtyActiveRequestId
                let runIdEmpty = (msg.runId?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
                if runIdEmpty && !msgReqId.isEmpty && agentStaleListDirsRequestIds.contains(msgReqId) {
                    return (true, true, false)
                }
                if runIdEmpty && !msgReqId.isEmpty && agentPendingListDirsRequestId == msgReqId {
                    agentPendingListDirsRequestId = nil
                }
                let matchesPtyReq = (!msgReqId.isEmpty && activeReq == msgReqId)
                let errCode = msg.errorCode?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
                let isTransientPtyError = AgentStreamReducer.transientPtyErrorCodes.contains(errCode)
                let isGlobalRevocation = AgentStreamReducer.globalRevocationErrorCodes.contains(errCode)
                let isFatalPtyCode = AgentStreamReducer.fatalPtyErrorCodes.contains(errCode) || (errCode.contains("pty") && !isTransientPtyError)
                let failed = isGlobalRevocation ||
                    (matchesPtyReq && (!agentPtyReady || !isTransientPtyError)) ||
                    (agentPtyOpening && msgReqId.isEmpty && runIdEmpty && !isTransientPtyError) ||
                    (isFatalPtyCode && (activeReq == nil || msgReqId.isEmpty || activeReq == msgReqId))
                if failed {
                    agentPtyOpenSent = false
                    agentPtyOpening = false
                    agentPtyReady = false
                    agentPtyActiveRequestId = nil
                    agentPtyResizeWorkItem?.cancel()
                    agentPtyResizeWorkItem = nil
                    return (false, false, true)
                }
                return (false, !msgReqId.isEmpty && activeReq != nil && msgReqId != activeReq, false)
            }
            guard !dropStaleError else { return }
            isNonPtyRequestError = nonPtyError
            isPtyFailure = ptyFailed
        }

        if let resize = followUpResize {
            _ = sendAgentMessage(
                AgentMessage(type: AgentMessage.typePtyResize, cols: resize.cols, rows: resize.rows),
                on: resize.ch
            )
        }

        let isPtyLifecycle = (msgType == AgentMessage.typePtyReady || msgType == AgentMessage.typePtyExit)
        let snap: TerminalSnapshot? = isPtyLifecycle ? agentTerminalScreen.snapshot() : nil
        let capturedNonPtyError = isNonPtyRequestError
        let capturedPtyFailure = isPtyFailure

        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            if isPtyLifecycle {
                let currentGen = self.withStateLock { self.agentPtyGeneration }
                guard currentGen == capturedGen else { return }
            }
            let previousMode = self.state.agentState.interactionMode
            let prevAgentId = self.state.agentState.selectedAgentId
            let prevCwd = self.state.agentState.selectedCwd
            let prevBrowsingDir = self.state.agentState.browsingDir
            let hadAddingRoot = (self.state.agentState.addingRootPath != nil)
            let previousPtyError = self.state.agentState.ptyError
            let wasPtyReady = self.state.agentState.ptyReady
            var reduced = AgentStreamReducer.reduce(state: self.state.agentState, message: msg)
            if msgType == AgentMessage.typeError {
                if capturedPtyFailure {
                    reduced.ptyReady = false
                    if reduced.interactionMode == .pty {
                        reduced.ptyError = AgentErrorText.localized(code: msg.errorCode, fallback: msg.error)
                    }
                } else if capturedNonPtyError && wasPtyReady {
                    reduced.ptyError = previousPtyError
                    reduced.ptyReady = wasPtyReady
                }
            }
            if let snap {
                reduced = AgentStreamReducer.applyPtySnapshot(
                    state: reduced,
                    generation: capturedGen,
                    lines: snap.lines,
                    title: snap.title,
                    markReady: msgType == AgentMessage.typePtyReady
                )
            }
            var next = self.state
            next.agentMode = true
            next.agentState = reduced
            self.state = next

            if msgType == AgentMessage.typeCatalog {
                let contextChanged = (reduced.selectedAgentId != prevAgentId) ||
                    !AgentPathHelper.pathsEqual(reduced.selectedCwd, prevCwd)
                let browsingChanged = !AgentPathHelper.pathsEqual(reduced.browsingDir, prevBrowsingDir)
                let finishedAddingRoot = hadAddingRoot && (reduced.addingRootPath == nil)
                if !reduced.browsingDir.isEmpty && (browsingChanged || finishedAddingRoot) {
                    self.listAgentDirs(cwd: reduced.browsingDir)
                }
                if previousMode == .pty && reduced.interactionMode == .chat {
                    self.closeAgentPtyChannelOnMain()
                } else if reduced.interactionMode == .pty {
                    if reduced.hasSelectableAgent && !reduced.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                        if previousMode != .pty || contextChanged || !self.withStateLock({ self.agentPtyOpening || self.agentPtyReady }) {
                            self.reopenAgentPtyOnMain()
                        }
                    } else {
                        self.closeAgentPtyChannelOnMain()
                        var failed = self.state
                        failed.agentState.ptyError = !reduced.hasSelectableAgent
                            ? CoreL10n.t("请先选择可用的远程 Agent")
                            : CoreL10n.t("请先配置或选择允许的工作目录")
                        self.state = failed
                    }
                }
            }
        }
    }

    private func scheduleDebouncedPtyResize(expectedGeneration: UInt64) {
        let work = DispatchWorkItem { [weak self] in
            guard let self else { return }
            let target = self.withStateLock { () -> (RTCDataChannel, Int, Int)? in
                guard !self.closed,
                      self.agentPtyGeneration == expectedGeneration,
                      self.agentPtyReady,
                      !self.agentPtyOpening,
                      let ch = self.agentChannel,
                      ch.readyState == .open else {
                    return nil
                }
                self.agentPtyResizeWorkItem = nil
                return (ch, self.agentPtyCols, self.agentPtyRows)
            }
            guard let target else { return }
            _ = self.sendAgentMessage(
                AgentMessage(type: AgentMessage.typePtyResize, cols: target.1, rows: target.2),
                on: target.0
            )
        }
        withStateLock {
            agentPtyResizeWorkItem?.cancel()
            agentPtyResizeWorkItem = work
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(140), execute: work)
    }

    private func closeAgentPtyChannelOnMain() {
        let (wasActive, ch, nextGen) = withStateLock { () -> (Bool, RTCDataChannel?, UInt64) in
            let active = agentPtyOpenSent || agentPtyOpening || agentPtyReady
            agentPtyOpenSent = false
            agentPtyOpening = false
            agentPtyReady = false
            agentPtyActiveRequestId = nil
            agentPtyPendingReady = false
            agentPtyPublishScheduled = false
            agentPtyResizeWorkItem?.cancel()
            agentPtyResizeWorkItem = nil
            agentPtyGeneration &+= 1
            return (active, closed ? nil : agentChannel, agentPtyGeneration)
        }
        var next = state
        next.agentState.ptyGeneration = nextGen
        state = next
        if wasActive, let ch, ch.readyState == .open {
            _ = sendAgentMessage(AgentMessage(type: AgentMessage.typePtyClose, requestId: Wire.newId()), on: ch)
        }
    }

    private func reopenAgentPtyOnMain() {
        let current = state.agentState
        let cwd = current.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard current.hasSelectableAgent else {
            var failed = state
            failed.agentState.ptyReady = false
            failed.agentState.ptyError = CoreL10n.t("请先选择可用的远程 Agent")
            state = failed
            return
        }
        guard !cwd.isEmpty else {
            var failed = state
            failed.agentState.ptyReady = false
            failed.agentState.ptyError = CoreL10n.t("请先配置或选择允许的工作目录")
            state = failed
            return
        }
        closeAgentPtyChannelOnMain()

        let reqId = Wire.newId()
        let (ch, cols, rows, nextGen) = withStateLock { () -> (RTCDataChannel?, Int, Int, UInt64) in
            agentPtyGeneration &+= 1
            agentPtyPendingReady = false
            agentPtyPublishScheduled = false
            agentPtyResizeWorkItem?.cancel()
            agentPtyResizeWorkItem = nil
            let gen = agentPtyGeneration
            guard !closed, let ch = agentChannel, ch.readyState == .open else {
                agentPtyOpenSent = false
                agentPtyOpening = false
                agentPtyReady = false
                agentPtyActiveRequestId = nil
                return (nil, agentPtyCols, agentPtyRows, gen)
            }
            agentPtyOpenSent = true
            agentPtyOpening = true
            agentPtyReady = false
            agentPtyActiveRequestId = reqId
            return (ch, agentPtyCols, agentPtyRows, gen)
        }
        agentTerminalScreen.reset()
        var next = state
        next.agentState.ptyGeneration = nextGen
        next.agentState.ptyLines = []
        next.agentState.ptyTitle = ""
        next.agentState.ptyReady = false
        next.agentState.ptyExited = false
        next.agentState.ptyExitCode = nil
        next.agentState.ptyError = nil
        next.agentState.errorBanner = nil
        state = next

        guard let ch else {
            var failed = state
            failed.agentState.ptyError = AgentSendError.channelNotOpen.localizedMessage
            state = failed
            return
        }
        let msg = AgentMessage(
            type: AgentMessage.typePtyOpen,
            requestId: reqId,
            agentId: current.selectedAgentId,
            cwd: cwd,
            conversationId: current.conversationId.isEmpty ? nil : current.conversationId,
            mode: current.selectedMode.isEmpty ? nil : current.selectedMode,
            cols: cols,
            rows: rows
        )
        if case .failure(let err) = sendAgentMessage(msg, on: ch) {
            withStateLock {
                if agentPtyGeneration == nextGen {
                    agentPtyOpenSent = false
                    agentPtyOpening = false
                    agentPtyReady = false
                    agentPtyActiveRequestId = nil
                }
            }
            var failed = state
            failed.agentState.ptyError = err.localizedMessage
            state = failed
        }
    }

    private func scheduleAgentPtySnapshotPublish(markReady: Bool, expectedGeneration: UInt64) {
        let shouldDispatch = withStateLock { () -> Bool in
            if closed || agentPtyGeneration != expectedGeneration { return false }
            if markReady {
                agentPtyPendingReady = true
            }
            if agentPtyPublishScheduled { return false }
            agentPtyPublishScheduled = true
            return true
        }
        guard shouldDispatch else { return }
        DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(33)) { [weak self] in
            guard let self else { return }
            let (shouldPublish, currentGen, shouldMarkReady) = self.withStateLock { () -> (Bool, UInt64, Bool) in
                guard !self.closed, self.agentPtyGeneration == expectedGeneration else {
                    return (false, self.agentPtyGeneration, false)
                }
                self.agentPtyPublishScheduled = false
                let ready = self.agentPtyPendingReady
                self.agentPtyPendingReady = false
                return (true, self.agentPtyGeneration, ready)
            }
            guard shouldPublish else { return }
            let snap = self.agentTerminalScreen.snapshot()
            var next = self.state
            next.agentState = AgentStreamReducer.applyPtySnapshot(
                state: next.agentState,
                generation: currentGen,
                lines: snap.lines,
                title: snap.title,
                markReady: shouldMarkReady
            )
            self.state = next
        }
    }

    @discardableResult
    private func sendAgentMessage(_ message: AgentMessage, on channel: RTCDataChannel? = nil) -> Result<Void, AgentSendError> {
        let ch = channel ?? withStateLock { closed ? nil : agentChannel }
        guard let ch, ch.readyState == .open else {
            return .failure(.channelNotOpen)
        }
        guard let data = try? Wire.encoder.encode(message) else {
            return .failure(.encodeFailed)
        }
        guard data.count <= AgentPolicy.maxMessageBytes else {
            return .failure(.payloadTooLarge(maxBytes: AgentPolicy.maxMessageBytes))
        }
        let sent = ch.sendData(RTCDataBuffer(data: data, isBinary: false))
        return sent ? .success(()) : .failure(.channelNotOpen)
    }
}
