import DeskPeerCore
import Foundation
import WebRTC

extension WebRTCSessionEngine {
    public func sendTerminalText(_ text: String) {
        guard !text.isEmpty else { return }
        sendTerminalData(Data(text.utf8))
    }

    public func sendTerminalData(_ data: Data) {
        guard !data.isEmpty else { return }
        let (ch, cols, rows, reqId) = withStateLock { () -> (RTCDataChannel?, Int, Int, String) in
            if closed { return (nil, terminalCols, terminalRows, "") }
            return (terminalChannel, terminalCols, terminalRows, terminalActiveRequestId)
        }
        guard let ch, ch.readyState == .open else {
            updateState {
                if !$0.terminalExited {
                    $0.terminalError = TerminalErrorText.channelNotOpen
                }
            }
            return
        }
        let chunkLimit = min(16 * 1024, TerminalPolicy.maxChunkBytes)
        var offset = data.startIndex
        while offset < data.endIndex {
            let nextEnd = data.index(offset, offsetBy: chunkLimit, limitedBy: data.endIndex) ?? data.endIndex
            let slice = Data(data[offset..<nextEnd])
            let encoded = TerminalPolicy.encodeData(slice)
            let sent = sendTerminalMessage(
                TerminalMessage(
                    type: TerminalMessage.typeInput,
                    data: encoded,
                    cols: cols,
                    rows: rows,
                    requestId: reqId.isEmpty ? nil : reqId
                ),
                on: ch
            )
            if !sent {
                updateState {
                    $0.terminalError = TerminalErrorText.channelNotOpen
                }
                return
            }
            offset = nextEnd
        }
    }

    public func resizeTerminal(cols: Int, rows: Int) {
        let clamped = TerminalPolicy.clampSize(cols: cols, rows: rows)
        let (changed, ch, gen, reqId) = withStateLock { () -> (Bool, RTCDataChannel?, UInt64, String) in
            if closed { return (false, nil, terminalGeneration, "") }
            terminalHasMeasuredViewport = true
            if terminalCols == clamped.cols && terminalRows == clamped.rows {
                return (false, nil, terminalGeneration, "")
            }
            terminalCols = clamped.cols
            terminalRows = clamped.rows
            return (true, terminalChannel, terminalGeneration, terminalActiveRequestId)
        }
        guard changed else { return }
        terminalScreen.resize(cols: clamped.cols, rows: clamped.rows)
        scheduleTerminalSnapshotPublish(expectedGeneration: gen)
        if let ch, ch.readyState == .open {
            _ = sendTerminalMessage(
                TerminalMessage(
                    type: TerminalMessage.typeResize,
                    cols: clamped.cols,
                    rows: clamped.rows,
                    requestId: reqId.isEmpty ? nil : reqId
                ),
                on: ch
            )
        }
    }

    public func clearTerminal() {
        terminalScreen.clear()
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let snap = self.terminalScreen.snapshot()
            var next = self.state
            next.terminalLines = snap.lines
            self.state = next
        }
    }

    public func clearTerminalError() {
        DispatchQueue.main.async {
            guard !self.isClosed(), self.state.terminalError != nil else { return }
            var next = self.state
            next.terminalError = nil
            self.state = next
        }
    }

    public func restartTerminal() {
        let currentShellId = withStateLock { terminalRequestedShellId }
        switchTerminalShell(shellId: currentShellId)
    }

    public func switchTerminalShell(shellId: String) {
        let trimmed = shellId.trimmingCharacters(in: .whitespacesAndNewlines)
        let reqId = Wire.newId()
        let spec = withStateLock { () -> (RTCDataChannel?, Int, Int, String, UInt64)? in
            if closed { return nil }
            if !terminalActiveRequestId.isEmpty {
                recordStaleTerminalOpenRequestLocked(terminalActiveRequestId)
            }
            terminalRequestedShellId = trimmed
            terminalActiveRequestId = reqId
            terminalOpenSent = true
            terminalPublishScheduled = false
            terminalGeneration &+= 1
            return (terminalChannel, terminalCols, terminalRows, trimmed, terminalGeneration)
        }
        guard let (ch, cols, rows, targetShellId, gen) = spec else { return }
        terminalScreen.reset()
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let curGen = self.withStateLock { self.terminalGeneration }
            guard curGen == gen else { return }
            var next = self.state
            next.terminalLines = []
            next.terminalTitle = ""
            next.terminalExited = false
            next.terminalExitCode = nil
            next.terminalError = nil
            next.terminalReady = false
            next.terminalActiveRequestId = reqId
            if !targetShellId.isEmpty {
                next.terminalShellId = targetShellId
                if let profile = next.terminalShells.first(where: { $0.id == targetShellId }),
                   !profile.name.isEmpty {
                    next.terminalShell = profile.name
                }
            }
            self.state = next
        }
        guard let ch, ch.readyState == .open else {
            withStateLock {
                if terminalGeneration == gen {
                    terminalOpenSent = false
                }
            }
            updateState {
                $0.terminalError = TerminalErrorText.channelNotOpen
            }
            return
        }
        let sent = sendTerminalMessage(
            TerminalMessage(
                type: TerminalMessage.typeOpen,
                cols: cols,
                rows: rows,
                requestId: reqId,
                shellId: targetShellId.isEmpty ? nil : targetShellId,
                cwd: initialCwd
            ),
            on: ch
        )
        if !sent {
            withStateLock {
                if terminalGeneration == gen {
                    terminalOpenSent = false
                }
            }
            updateState {
                $0.terminalError = TerminalErrorText.channelNotOpen
            }
        }
    }

    public func setDefaultTerminalShell(shellId: String) {
        let trimmed = shellId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed(), self.state.terminalCanManageShells else { return }
            let ch = self.withStateLock { self.closed ? nil : self.terminalChannel }
            guard let ch, ch.readyState == .open else {
                var next = self.state
                next.terminalError = TerminalErrorText.channelNotOpen
                self.state = next
                return
            }
            let sent = self.sendTerminalMessage(
                TerminalMessage(
                    type: TerminalMessage.typeSetDefault,
                    requestId: Wire.newId(),
                    shellId: trimmed
                ),
                on: ch
            )
            if !sent {
                var next = self.state
                next.terminalError = TerminalErrorText.channelNotOpen
                self.state = next
            }
        }
    }

    @discardableResult
    func sendTerminalMessage(_ message: TerminalMessage, on channel: RTCDataChannel? = nil) -> Bool {
        let ch = channel ?? withStateLock { closed ? nil : terminalChannel }
        guard let ch, ch.readyState == .open,
              let data = try? Wire.encoder.encode(message) else {
            return false
        }
        return ch.sendData(RTCDataBuffer(data: data, isBinary: false))
    }

    func maybeOpenTerminal() {
        let openSpec = withStateLock { () -> (RTCDataChannel, Int, Int, String, String)? in
            guard !closed, !agentModeFlag, (headlessMode || shellModeFlag), !terminalOpenSent,
                  let ch = terminalChannel, ch.readyState == .open else {
                return nil
            }
            let reqId = Wire.newId()
            terminalOpenSent = true
            terminalActiveRequestId = reqId
            terminalGeneration &+= 1
            return (ch, terminalCols, terminalRows, reqId, terminalRequestedShellId)
        }
        guard let (ch, cols, rows, reqId, requestedShellId) = openSpec else { return }
        updateState {
            $0.terminalActiveRequestId = reqId
        }
        let sent = sendTerminalMessage(
            TerminalMessage(
                type: TerminalMessage.typeOpen,
                cols: cols,
                rows: rows,
                requestId: reqId,
                shellId: requestedShellId.isEmpty ? nil : requestedShellId,
                cwd: initialCwd
            ),
            on: ch
        )
        if !sent {
            withStateLock {
                if terminalActiveRequestId == reqId {
                    terminalOpenSent = false
                }
            }
            updateState {
                $0.terminalError = TerminalErrorText.channelNotOpen
            }
        }
    }

    func enableHeadlessModeOnMain(shellHint: String?) {
        let shouldEnable = withStateLock { () -> Bool in
            if closed || agentModeFlag { return false }
            if !shellModeFlag {
                headlessMode = true
            }
            return true
        }
        guard shouldEnable else { return }
        videoWatchdog?.cancel()
        videoWatchdog = nil
        var next = state
        if !next.shellMode {
            next.headlessMode = true
        }
        if let hint = shellHint?.trimmingCharacters(in: .whitespacesAndNewlines),
           !hint.isEmpty,
           next.terminalShell.isEmpty {
            next.terminalShell = hint
        }
        state = next
        maybeOpenTerminal()
    }

    func scheduleTerminalSnapshotPublish(expectedGeneration: UInt64) {
        let shouldDispatch = withStateLock { () -> Bool in
            if closed || terminalPublishScheduled || terminalGeneration != expectedGeneration { return false }
            terminalPublishScheduled = true
            return true
        }
        guard shouldDispatch else { return }
        DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(33)) { [weak self] in
            guard let self else { return }
            let canPublish = self.withStateLock { () -> Bool in
                guard !self.closed, self.terminalGeneration == expectedGeneration else {
                    self.terminalPublishScheduled = false
                    return false
                }
                self.terminalPublishScheduled = false
                return true
            }
            guard canPublish else { return }
            let snap = self.terminalScreen.snapshot()
            var next = self.state
            next.terminalLines = snap.lines
            if !snap.title.isEmpty {
                next.terminalTitle = snap.title
            }
            if !next.terminalReady && !next.terminalExited {
                next.terminalReady = true
            }
            self.state = next
        }
    }

    func handleTerminalBuffer(_ data: Data) {
        guard let msg = try? Wire.decoder.decode(TerminalMessage.self, from: data) else {
            return
        }
        let msgType = msg.type.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let msgReqId = msg.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""

        switch msgType {
        case TerminalMessage.typeShells:
            let incomingShells = msg.shells
            let incomingDefault = msg.defaultShell?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let incomingCanManage = msg.canManageShells
            DispatchQueue.main.async {
                guard !self.isClosed() else { return }
                var next = self.state
                if let incomingShells {
                    next.terminalShells = incomingShells
                }
                if !incomingDefault.isEmpty {
                    next.terminalDefaultShell = incomingDefault
                } else if let defFromList = incomingShells?.first(where: { $0.isDefault == true })?.id, !defFromList.isEmpty {
                    next.terminalDefaultShell = defFromList
                }
                if let incomingCanManage {
                    next.terminalCanManageShells = incomingCanManage
                }
                self.state = next
            }

        case TerminalMessage.typeReady:
            let (accepted, resizeSpec, followUpResize, gen) = withStateLock { () -> (Bool, (Int, Int)?, (RTCDataChannel, Int, Int, String)?, UInt64) in
                guard !closed,
                      TerminalFramePolicy.shouldAcceptFrame(messageRequestId: msgReqId, activeRequestId: terminalActiveRequestId) else {
                    return (false, nil, nil, terminalGeneration)
                }
                if !shellModeFlag && !agentModeFlag && !filesModeFlag {
                    headlessMode = true
                }
                if let sid = msg.shellId?.trimmingCharacters(in: .whitespacesAndNewlines), !sid.isEmpty {
                    terminalRequestedShellId = sid
                }
                if terminalHasMeasuredViewport {
                    let localCols = terminalCols
                    let localRows = terminalRows
                    var pendingResize: (RTCDataChannel, Int, Int, String)? = nil
                    if let c = msg.cols, let r = msg.rows, c > 0, r > 0 {
                        let readySize = TerminalPolicy.clampSize(cols: c, rows: r)
                        if (readySize.cols != localCols || readySize.rows != localRows),
                           let ch = terminalChannel, ch.readyState == .open {
                            pendingResize = (ch, localCols, localRows, terminalActiveRequestId)
                        }
                    }
                    return (true, (localCols, localRows), pendingResize, terminalGeneration)
                } else if let c = msg.cols, let r = msg.rows, c > 0, r > 0 {
                    let readySize = TerminalPolicy.clampSize(cols: c, rows: r)
                    terminalCols = readySize.cols
                    terminalRows = readySize.rows
                    return (true, (readySize.cols, readySize.rows), nil, terminalGeneration)
                }
                return (true, nil, nil, terminalGeneration)
            }
            guard accepted else { return }
            if let size = resizeSpec {
                terminalScreen.resize(cols: size.0, rows: size.1)
            }
            if let r = followUpResize {
                _ = sendTerminalMessage(
                    TerminalMessage(
                        type: TerminalMessage.typeResize,
                        cols: r.1,
                        rows: r.2,
                        requestId: r.3.isEmpty ? nil : r.3
                    ),
                    on: r.0
                )
            }
            let shell = msg.shell?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let shellId = msg.shellId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let defaultShell = msg.defaultShell?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let incomingShells = msg.shells
            let canManage = msg.canManageShells
            let snap = terminalScreen.snapshot()
            DispatchQueue.main.async {
                guard !self.isClosed() else { return }
                let curGen = self.withStateLock { self.terminalGeneration }
                guard curGen == gen else { return }
                var next = self.state
                if !next.shellMode && !next.agentMode && !next.filesMode {
                    next.headlessMode = true
                }
                next.terminalReady = true
                next.terminalExited = false
                next.terminalExitCode = nil
                next.terminalError = nil
                if !shell.isEmpty {
                    next.terminalShell = shell
                }
                if !shellId.isEmpty {
                    next.terminalShellId = shellId
                }
                if let incomingShells {
                    next.terminalShells = incomingShells
                }
                if !defaultShell.isEmpty {
                    next.terminalDefaultShell = defaultShell
                } else if let defFromList = incomingShells?.first(where: { $0.isDefault == true })?.id, !defFromList.isEmpty {
                    next.terminalDefaultShell = defFromList
                }
                if let canManage {
                    next.terminalCanManageShells = canManage
                }
                next.terminalLines = snap.lines
                if !snap.title.isEmpty {
                    next.terminalTitle = snap.title
                }
                self.state = next
            }

        case TerminalMessage.typeOutput:
            let (accepted, gen) = withStateLock { () -> (Bool, UInt64) in
                guard !closed,
                      TerminalFramePolicy.shouldAcceptFrame(messageRequestId: msgReqId, activeRequestId: terminalActiveRequestId) else {
                    return (false, terminalGeneration)
                }
                return (true, terminalGeneration)
            }
            guard accepted,
                  let encoded = msg.data, !encoded.isEmpty,
                  let raw = try? TerminalPolicy.decodeData(encoded),
                  !raw.isEmpty else {
                return
            }
            terminalScreen.write(raw)
            scheduleTerminalSnapshotPublish(expectedGeneration: gen)

        case TerminalMessage.typeExit:
            let (accepted, gen) = withStateLock { () -> (Bool, UInt64) in
                guard !closed,
                      TerminalFramePolicy.shouldAcceptFrame(messageRequestId: msgReqId, activeRequestId: terminalActiveRequestId) else {
                    return (false, terminalGeneration)
                }
                terminalOpenSent = false
                return (true, terminalGeneration)
            }
            guard accepted else { return }
            let snap = terminalScreen.snapshot()
            let code = msg.code ?? 0
            DispatchQueue.main.async {
                guard !self.isClosed() else { return }
                let curGen = self.withStateLock { self.terminalGeneration }
                guard curGen == gen else { return }
                var next = self.state
                next.terminalLines = snap.lines
                if !snap.title.isEmpty {
                    next.terminalTitle = snap.title
                }
                next.terminalReady = false
                next.terminalExited = true
                next.terminalExitCode = code
                self.state = next
            }

        case TerminalMessage.typeError:
            let (dropError, isActiveOpenError) = withStateLock { () -> (Bool, Bool) in
                if closed { return (true, false) }
                if !msgReqId.isEmpty && terminalStaleOpenRequestIds.contains(msgReqId) {
                    return (true, false)
                }
                let matchesActive = msgReqId.isEmpty || (!terminalActiveRequestId.isEmpty && msgReqId == terminalActiveRequestId)
                if matchesActive {
                    terminalOpenSent = false
                }
                return (false, matchesActive)
            }
            guard !dropError else { return }
            let errText = TerminalErrorText.localized(code: msg.errorCode, fallback: msg.error)
            DispatchQueue.main.async {
                guard !self.isClosed() else { return }
                var next = self.state
                next.terminalError = errText
                if isActiveOpenError {
                    next.terminalReady = false
                }
                self.state = next
            }

        default:
            break
        }
    }

    private func recordStaleTerminalOpenRequestLocked(_ reqId: String) {
        terminalStaleOpenRequestIds.removeAll { $0 == reqId }
        terminalStaleOpenRequestIds.append(reqId)
        if terminalStaleOpenRequestIds.count > 16 {
            terminalStaleOpenRequestIds.removeFirst(terminalStaleOpenRequestIds.count - 16)
        }
    }
}
