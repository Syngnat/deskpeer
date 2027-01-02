import CryptoKit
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
            let aid = self.state.agentState.selectedAgentId.trimmingCharacters(in: .whitespacesAndNewlines)
            _ = self.sendAgentMessage(
                AgentMessage(
                    type: AgentMessage.typeHistoryList,
                    requestId: Wire.newId(),
                    agentId: aid.isEmpty ? nil : aid,
                    limit: 100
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
            let nextAgentState = AgentStreamReducer.selectAgent(state: self.state.agentState, agentId: trimmed)
            var next = self.state
            next.agentState = nextAgentState
            self.state = next

            if previousMode == .pty && nextAgentState.interactionMode == .chat {
                self.closeAgentPtyChannelOnMain()
            } else if nextAgentState.interactionMode == .pty &&
                (previousMode != .pty || previousAgent != nextAgentState.selectedAgentId) {
                self.reopenAgentPtyOnMain()
            } else if previousAgent != nextAgentState.selectedAgentId {
                self.closeAgentPtyChannelOnMain()
            }
            if previousAgent != nextAgentState.selectedAgentId {
                self.requestAgentHistory()
            }
        }
    }

    public func selectAgentWorkspace(_ cwd: String) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let previousCwd = self.state.agentState.selectedCwd
            let trimmed = cwd.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty && !AgentPathHelper.pathsEqual(previousCwd, trimmed) {
                self.cancelPendingAgentUploadsOnHost(self.state.agentState.pendingAttachments)
            }
            let nextAgentState = AgentStreamReducer.selectWorkspace(state: self.state.agentState, cwd: cwd)
            var next = self.state
            next.agentState = nextAgentState
            self.state = next

            let cwdChanged = !AgentPathHelper.pathsEqual(previousCwd, nextAgentState.selectedCwd)
            if cwdChanged {
                if nextAgentState.interactionMode == .pty {
                    self.reopenAgentPtyOnMain()
                } else {
                    self.closeAgentPtyChannelOnMain()
                }
                self.requestAgentHistory()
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

    public func selectAgentModel(_ model: String) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState = AgentStreamReducer.selectModel(state: next.agentState, model: model)
            self.state = next
        }
    }

    public func selectAgentEffort(_ effort: String) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState = AgentStreamReducer.selectEffort(state: next.agentState, effort: effort)
            self.state = next
        }
    }

    @MainActor
    public func reportAgentAttachmentError(_ message: String) {
        let trimmed = message.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !isClosed() else { return }
        var next = state
        next.agentState.errorBanner = trimmed
        state = next
    }

    @MainActor
    public func uploadAgentAttachment(name: String, mimeType: String, data: Data) {
        guard !isClosed() else { return }
        if Int64(data.count) > AgentPolicy.maxAttachmentBytes {
            var next = state
            next.agentState.errorBanner = AgentErrorText.attachmentTooLarge
            state = next
            return
        }
        let current = state.agentState
        let cwd = current.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cwd.isEmpty else {
            var next = state
            next.agentState.errorBanner = AgentErrorText.workspaceRequired
            state = next
            return
        }
        if current.pendingAttachments.count >= AgentPolicy.maxAttachmentsPerRun {
            var next = state
            next.agentState.errorBanner = AgentErrorText.attachmentLimitReached
            state = next
            return
        }
        let safeName = AgentAttachmentHelper.sanitizeFileName(name)
        let cleanMime = mimeType.trimmingCharacters(in: .whitespacesAndNewlines)
        let isImg = AgentAttachmentHelper.isImage(name: safeName, mimeType: cleanMime)
        let uploadId = Wire.newId()
        if isImg, !data.isEmpty {
            AgentAttachmentPreviewStore.shared.put(id: uploadId, data: data)
        }
        let item = AgentAttachmentItem(
            id: uploadId,
            name: safeName,
            mimeType: cleanMime,
            size: Int64(data.count),
            isImage: isImg,
            uploading: true,
            progress: 0,
            ready: false
        )
        var next = state
        next.agentState = AgentStreamReducer.beginAttachmentUpload(state: current, item: item)
        state = next

        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            guard let self else { return }
            self.streamAgentAttachmentUpload(
                uploadId: uploadId,
                cwd: cwd,
                fileName: safeName,
                mimeType: cleanMime,
                data: data
            )
        }
    }

    @MainActor
    public func removeAgentAttachment(_ uploadId: String) {
        let trimmed = uploadId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        withStateLock {
            agentCancelledUploadIds.insert(trimmed)
        }
        var next = state
        next.agentState = AgentStreamReducer.removeAttachment(state: next.agentState, uploadId: trimmed)
        state = next
        guard !isClosed() else { return }
        _ = sendAgentMessage(
            AgentMessage(
                type: AgentMessage.typeUploadCancel,
                requestId: Wire.newId(),
                uploadId: trimmed
            )
        )
    }

    @MainActor
    @discardableResult
    public func retryAgentMessage(_ messageId: String) -> Bool {
        guard !isClosed() else { return false }
        let current = state.agentState
        guard !current.isRunning else { return false }
        guard let idx = current.messages.firstIndex(where: { $0.id == messageId }) else { return false }
        let target = current.messages[idx]
        let userMsg: AgentChatMessage?
        if target.role == .user {
            userMsg = target
        } else if !target.runId.isEmpty {
            userMsg = current.messages.last(where: { $0.role == .user && $0.runId == target.runId })
        } else {
            userMsg = current.messages[..<idx].last(where: { $0.role == .user })
        }
        guard let userMsg else { return false }
        let reuse = userMsg.attachments.filter { !$0.id.isEmpty }
        return sendAgentPromptInternal(
            userMsg.text,
            overrideAttachments: reuse
        )
    }

    @MainActor
    @discardableResult
    public func sendAgentPrompt(_ rawPrompt: String) -> Bool {
        let trimmed = rawPrompt.trimmingCharacters(in: .whitespacesAndNewlines)
        let cur = state.agentState
        if cur.externalInProgress && (!trimmed.isEmpty || cur.hasReadyAttachments) && !cur.hasUploadingAttachments {
            return enqueueAgentPrompt(trimmed)
        }
        return sendAgentPromptInternal(rawPrompt, overrideAttachments: nil)
    }

    @MainActor
    @discardableResult
    public func sendAgentPromptNow(_ rawPrompt: String) -> Bool {
        let trimmed = rawPrompt.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmed.isEmpty || state.agentState.hasReadyAttachments {
            return sendAgentPromptInternal(trimmed, overrideAttachments: nil)
        }
        guard !state.agentState.queuedPrompts.isEmpty else { return false }
        var next = state
        let queued = next.agentState.queuedPrompts.removeFirst()
        state = next
        return sendAgentPromptInternal(queued, overrideAttachments: nil)
    }

    @MainActor
    private func sendAgentPromptInternal(
        _ rawPrompt: String,
        overrideAttachments: [AgentAttachmentItem]?
    ) -> Bool {
        let prompt = rawPrompt.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !isClosed() else { return false }
        let current = state.agentState
        let slashCrewGoal = AgentCrewReducer.parseCrewSlashGoal(prompt)
        if let slashCrewGoal, slashCrewGoal.isEmpty, overrideAttachments == nil, !current.hasReadyAttachments {
            var next = state
            next.agentState.crewModeEnabled = true
            next.agentState.crewSheetOpen = true
            next.agentState.errorBanner = nil
            state = next
            return true
        }
        if slashCrewGoal == nil,
           let steerDispatchId = current.steerTargetDispatchId?.trimmingCharacters(in: .whitespacesAndNewlines),
           !steerDispatchId.isEmpty,
           let activeCrew = current.activeCrew {
            guard !prompt.isEmpty else { return false }
            let ok = sendAgentCrewMessageSync(
                prompt: prompt,
                dispatchId: steerDispatchId,
                interrupt: current.steerInterrupt,
                crewId: activeCrew.crewId
            )
            if ok {
                var next = state
                next.agentState.steerTargetDispatchId = nil
                state = next
            }
            return ok
        }
        let cwd = current.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !current.isRunning,
              current.hasSelectableAgent,
              !cwd.isEmpty else {
            return false
        }
        let attachmentsToSend: [AgentAttachmentItem]
        if let overrideAttachments {
            attachmentsToSend = overrideAttachments
        } else {
            if current.hasUploadingAttachments {
                var next = state
                next.agentState.errorBanner = AgentErrorText.attachmentsStillUploading
                state = next
                return false
            }
            attachmentsToSend = current.pendingAttachments.filter { $0.ready && ($0.error?.isEmpty ?? true) }
        }
        let effectivePrompt = slashCrewGoal ?? prompt
        guard !effectivePrompt.isEmpty || !attachmentsToSend.isEmpty else { return false }
        let attachmentIds = attachmentsToSend.map(\.id).filter { !$0.isEmpty }
        let shouldStartCrew = (slashCrewGoal != nil) ||
            (current.crewModeEnabled && !AgentCrewReducer.isCrewRunningOnThread(current.activeCrew))
        if !shouldStartCrew && current.crewModeEnabled && AgentCrewReducer.isCrewRunningOnThread(current.activeCrew) {
            let activeCrewId = current.activeCrew?.crewId ?? ""
            let ok = sendAgentCrewMessageSync(
                prompt: effectivePrompt,
                dispatchId: nil,
                interrupt: false,
                crewId: activeCrewId,
                attachmentIds: attachmentIds.isEmpty ? nil : attachmentIds
            )
            if ok {
                let uid = Wire.newId()
                var next = state
                next.agentState.messages.append(
                    AgentChatMessage(
                        id: "\(uid)-user",
                        runId: uid,
                        role: .user,
                        text: effectivePrompt,
                        attachments: attachmentsToSend,
                        isStreaming: false
                    )
                )
                if overrideAttachments == nil {
                    next.agentState.pendingAttachments = []
                }
                next.agentState.errorBanner = nil
                state = next
            }
            return ok
        }
        let runId = Wire.newId()
        let taskId = runId
        let allowedPool = shouldStartCrew
            ? AgentCrewReducer.sanitizeAllowedAgents(current.crewAllowedAgents, agents: current.agents)
            : []
        let msg: AgentMessage
        if shouldStartCrew {
            msg = AgentMessage(
                type: AgentMessage.typeCrewStart,
                requestId: Wire.newId(),
                runId: runId,
                agentId: current.selectedAgentId,
                cwd: cwd,
                prompt: effectivePrompt,
                conversationId: current.conversationId.isEmpty ? nil : current.conversationId,
                mode: current.selectedMode.isEmpty ? nil : current.selectedMode,
                model: current.selectedModel.isEmpty ? nil : current.selectedModel,
                reasoningEffort: current.selectedEffort.isEmpty ? nil : current.selectedEffort,
                attachmentIds: attachmentIds.isEmpty ? nil : attachmentIds,
                taskId: taskId,
                approvalPolicy: current.approvalPolicy,
                allowedAgents: allowedPool.isEmpty ? nil : allowedPool,
                maxParallel: AgentCrewReducer.clampMaxParallel(current.crewMaxParallel)
            )
        } else {
            msg = AgentMessage(
                type: AgentMessage.typeRun,
                requestId: Wire.newId(),
                runId: runId,
                agentId: current.selectedAgentId,
                cwd: cwd,
                prompt: effectivePrompt,
                conversationId: current.conversationId.isEmpty ? nil : current.conversationId,
                mode: current.selectedMode.isEmpty ? nil : current.selectedMode,
                model: current.selectedModel.isEmpty ? nil : current.selectedModel,
                reasoningEffort: current.selectedEffort.isEmpty ? nil : current.selectedEffort,
                attachmentIds: attachmentIds.isEmpty ? nil : attachmentIds,
                taskId: taskId,
                approvalPolicy: current.approvalPolicy,
                useWorktree: current.useWorktree ? true : nil
            )
        }
        switch sendAgentMessage(msg) {
        case .success:
            var baseState = current
            if slashCrewGoal != nil {
                baseState.crewModeEnabled = true
            }
            var next = state
            next.agentState = AgentStreamReducer.appendUserPrompt(
                state: baseState,
                runId: runId,
                prompt: effectivePrompt,
                attachments: attachmentsToSend,
                clearPendingAttachments: overrideAttachments == nil
            )
            next.agentState.activeTaskId = taskId
            state = next
            return true
        case .failure(let err):
            var next = state
            next.agentState.errorBanner = err.localizedMessage
            state = next
            return false
        }
    }

    private func streamAgentAttachmentUpload(
        uploadId: String,
        cwd: String,
        fileName: String,
        mimeType: String,
        data: Data
    ) {
        let fail: (String) -> Void = { [weak self] msg in
            guard let self else { return }
            self.updateState {
                $0.agentState = AgentStreamReducer.failAttachmentUpload(
                    state: $0.agentState,
                    uploadId: uploadId,
                    error: msg
                )
            }
        }
        let isCancelled: () -> Bool = { [weak self] in
            guard let self else { return true }
            return self.withStateLock { self.closed || self.agentCancelledUploadIds.contains(uploadId) }
        }

        if case .failure(let err) = sendAgentMessage(
            AgentMessage(
                type: AgentMessage.typeUploadStart,
                requestId: Wire.newId(),
                cwd: cwd,
                uploadId: uploadId,
                fileName: fileName,
                mimeType: mimeType.isEmpty ? nil : mimeType,
                size: Int64(data.count)
            )
        ) {
            fail(err.localizedMessage)
            return
        }

        var hasher = SHA256()
        let total = data.count
        var offset = 0
        while offset < total {
            if isCancelled() { return }
            waitAgentUploadBackpressure(isCancelled: isCancelled)
            if isCancelled() { return }
            let end = min(total, offset + AgentPolicy.maxUploadChunk)
            let chunk = Data(data[offset..<end])
            hasher.update(data: chunk)
            if case .failure(let err) = sendAgentMessage(
                AgentMessage(
                    type: AgentMessage.typeUploadChunk,
                    data: AgentPolicy.encodeUploadData(chunk),
                    uploadId: uploadId,
                    offset: Int64(offset)
                )
            ) {
                fail(err.localizedMessage)
                return
            }
            offset = end
            let progress = total > 0 ? Double(offset) / Double(total) : 1.0
            updateState {
                $0.agentState = AgentStreamReducer.updateAttachmentProgress(
                    state: $0.agentState,
                    uploadId: uploadId,
                    progress: progress
                )
            }
        }

        if isCancelled() { return }
        let digest = hasher.finalize()
        let shaHex = digest.map { String(format: "%02x", $0) }.joined()
        if case .failure(let err) = sendAgentMessage(
            AgentMessage(
                type: AgentMessage.typeUploadFinish,
                requestId: Wire.newId(),
                uploadId: uploadId,
                sha256: shaHex
            )
        ) {
            fail(err.localizedMessage)
        }
    }

    private func waitAgentUploadBackpressure(isCancelled: () -> Bool) {
        let deadline = Date().addingTimeInterval(3.0)
        while !isCancelled() && Date() < deadline {
            let buffered = withStateLock { () -> UInt64 in
                guard !closed, let ch = agentChannel, ch.readyState == .open else { return 0 }
                return ch.bufferedAmount
            }
            if buffered <= 256 * 1024 {
                return
            }
            Thread.sleep(forTimeInterval: 0.01)
        }
    }

    private func cancelPendingAgentUploadsOnHost(_ attachments: [AgentAttachmentItem]) {
        guard !attachments.isEmpty else { return }
        withStateLock {
            for att in attachments {
                agentCancelledUploadIds.insert(att.id)
            }
        }
        guard !isClosed() else { return }
        for att in attachments {
            _ = sendAgentMessage(
                AgentMessage(
                    type: AgentMessage.typeUploadCancel,
                    requestId: Wire.newId(),
                    uploadId: att.id
                )
            )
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
            next.agentState.pendingSteerPrompt = ""
            next.agentState.pendingSteerRequested = false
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
                let canReuse = self.withStateLock {
                    (self.agentPtyOpenSent || self.agentPtyOpening || self.agentPtyReady) &&
                        !current.ptyExited &&
                        self.agentPtyOpenedAgentId == current.selectedAgentId &&
                        AgentPathHelper.pathsEqual(self.agentPtyOpenedCwd, current.selectedCwd) &&
                        self.agentPtyOpenedConvId == current.conversationId
                }
                var next = self.state
                next.agentState.interactionMode = .pty
                next.agentState.errorBanner = nil
                self.state = next
                if !canReuse {
                    self.reopenAgentPtyOnMain()
                }
            } else {
                // Keep live PTY alive in background across view switches.
                var next = self.state
                next.agentState.interactionMode = .chat
                next.agentState.errorBanner = nil
                self.state = next
            }
        }
    }

    public func exitAgentPty() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            self.closeAgentPtyChannelOnMain()
            var next = self.state
            if next.agentState.canUseChat {
                next.agentState.interactionMode = .chat
            }
            next.agentState.ptyReady = false
            next.agentState.ptyExited = true
            next.agentState.ptyExitCode = 0
            next.agentState.ptyError = nil
            next.agentState.errorBanner = nil
            self.state = next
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
            self.cancelPendingAgentUploadsOnHost(self.state.agentState.pendingAttachments)
            var next = self.state
            next.agentState = AgentStreamReducer.openHistory(state: next.agentState, item: item)
            let convId = next.agentState.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
            var historyLoadMsg: AgentMessage?
            var taskSubscribeMsg: AgentMessage?
            if !convId.isEmpty {
                let reqId = Wire.newId()
                next.agentState.pendingHistoryLoadRequestId = reqId
                historyLoadMsg = AgentMessage(
                    type: AgentMessage.typeHistoryLoad,
                    requestId: reqId,
                    agentId: next.agentState.selectedAgentId.isEmpty ? nil : next.agentState.selectedAgentId,
                    cwd: next.agentState.selectedCwd.isEmpty ? nil : next.agentState.selectedCwd,
                    conversationId: convId,
                    limit: 40
                )
                if let activeTaskId = next.agentState.activeTaskId,
                   !activeTaskId.isEmpty,
                   next.agentState.isRunning {
                    let subReqId = Wire.newId()
                    next.agentState.pendingTaskSubscribeRequestId = subReqId
                    taskSubscribeMsg = AgentMessage(
                        type: AgentMessage.typeTaskSubscribe,
                        requestId: subReqId,
                        taskId: activeTaskId,
                        sinceSeq: 0
                    )
                }
            }
            self.state = next
            if let historyLoadMsg {
                _ = self.sendAgentMessage(historyLoadMsg)
            }
            if let taskSubscribeMsg {
                _ = self.sendAgentMessage(taskSubscribeMsg)
            }
            if next.agentState.interactionMode == .pty {
                self.reopenAgentPtyOnMain()
            } else {
                self.closeAgentPtyChannelOnMain()
            }
        }
    }

    public func newAgentConversation() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            self.cancelPendingAgentUploadsOnHost(self.state.agentState.pendingAttachments)
            var next = self.state
            next.agentState = AgentStreamReducer.startNewConversation(state: next.agentState)
            self.state = next
            if next.agentState.interactionMode == .pty {
                self.reopenAgentPtyOnMain()
            } else {
                self.closeAgentPtyChannelOnMain()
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
            if st.catalogLoaded {
                if st.supportsCrew {
                    self.requestAgentCrewList()
                }
                if st.supportsTasks, let tid = st.activeTaskId, !tid.isEmpty {
                    self.subscribeToAgentTask(tid, sinceSeq: st.lastSeq)
                } else if !st.conversationId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
                    (st.activeTaskId?.isEmpty ?? true) &&
                    !st.isRunning {
                    self.reloadActiveAgentHistoryOnMain()
                }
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

        if msgType == AgentMessage.typeArtifactMeta ||
            msgType == AgentMessage.typeArtifactChunk ||
            msgType == AgentMessage.typeArtifactDone {
            handleArtifactCockpitMessage(msg)
            return
        }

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
            let beforeState = self.state.agentState
            let previousMode = beforeState.interactionMode
            let prevAgentId = beforeState.selectedAgentId
            let prevCwd = beforeState.selectedCwd
            let prevBrowsingDir = beforeState.browsingDir
            let prevActiveRunId = beforeState.activeRunId
            let prevDiscardedRunIds = beforeState.discardedRunIds
            let prevDetachedRuns = beforeState.detachedRuns
            let prevTasks = beforeState.tasks
            let prevCrewCoordTaskId = beforeState.activeCrew?.coordinatorTaskId.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let hadAddingRoot = (beforeState.addingRootPath != nil)
            let previousPtyError = beforeState.ptyError
            let wasPtyReady = beforeState.ptyReady
            var reduced = AgentStreamReducer.reduce(state: beforeState, message: msg)
            let catalogPlan: AgentPostCatalogPlan? = (msgType == AgentMessage.typeCatalog)
                ? msg.catalog.map {
                    AgentPostCatalogPlan.plan(
                        beforeCatalog: beforeState,
                        afterCatalog: reduced,
                        catalog: $0,
                        hasExplicitInitialCwd: self.initialCwd != nil
                    )
                }
                : nil
            if let adopt = catalogPlan?.adoptTask {
                reduced = AgentStreamReducer.adoptActiveCatalogTask(adopt, in: reduced)
            }
            if let subId = catalogPlan?.subscribeTaskId, !subId.isEmpty, reduced.activeTaskId == nil {
                reduced.activeTaskId = subId
            }
            if msgType == AgentMessage.typeError {
                reduced.isLoadingDiff = false
                reduced.isLoadingFilePreview = false
                reduced.isSearchingFiles = false
                reduced.isCapturingSnapshot = false
                reduced.isLoadingTasks = false
                reduced.isRunningReview = false
                reduced.manageBusy = false
                reduced.isLoadingGitStatus = false
                reduced.gitActionBusy = false
                reduced.arenaRunning = false
                reduced.isLoadingWorktrees = false
                reduced.worktreeActionBusy = false
                reduced.isLoadingWorkspaceContext = false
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
                if reduced.supportsCrew {
                    self.requestAgentCrewList()
                }
                if let subId = catalogPlan?.subscribeTaskId, !subId.isEmpty {
                    self.subscribeToAgentTask(subId, sinceSeq: catalogPlan?.subscribeSinceSeq ?? 0)
                }
                if let histCid = catalogPlan?.loadHistoryConversationId,
                   !histCid.isEmpty,
                   self.state.agentState.pendingHistoryLoadRequestId == nil {
                    self.reloadActiveAgentHistoryOnMain()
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
            } else if msgType == AgentMessage.typeCrewSnapshot {
                if self.state.agentState.activeCrew?.status.caseInsensitiveCompare(AgentCrewPolicy.statusApplied) == .orderedSame {
                    self.requestAgentGitStatus()
                    if self.state.agentState.latestDiff != nil {
                        self.requestAgentGitDiff()
                    }
                }
            } else if (msgType == AgentMessage.typeGitRevertResult || msgType == AgentMessage.typeRollbackResult),
                      msg.ok == true,
                      self.state.agentState.latestDiff != nil {
                self.requestAgentGitDiff()
            } else if msgType == AgentMessage.typeGitActionResult, msg.ok == true {
                self.requestAgentGitDiff()
                self.requestAgentGitStatus()
            } else if msgType == AgentMessage.typeWorktreeActionResult, msg.ok == true {
                self.requestAgentWorktrees()
                self.requestAgentGitDiff()
            } else if msgType == AgentMessage.typeEvent, let ev = msg.event {
                let kind = ev.kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                let evRunId = msg.runId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                let isArenaRun = !evRunId.isEmpty &&
                    (self.state.agentState.arenaEntries.contains(where: { $0.runId == evRunId || $0.taskId == evRunId }) ||
                        (evRunId.hasPrefix("arena-") && evRunId != self.state.agentState.activeRunId))
                let evTaskId = msg.taskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                let matchesCrewCoord = !prevCrewCoordTaskId.isEmpty && (evRunId == prevCrewCoordTaskId || evTaskId == prevCrewCoordTaskId)
                let wasForegroundRun = prevActiveRunId != nil &&
                    !(msg.replay != true && !evRunId.isEmpty && prevDiscardedRunIds.contains(evRunId)) &&
                    (evRunId.isEmpty || evRunId == prevActiveRunId || matchesCrewCoord)
                if isArenaRun {
                    if kind == AgentStreamEvent.kindTurnDone || kind == AgentStreamEvent.kindError {
                        self.requestAgentWorktrees()
                    }
                } else if kind == AgentStreamEvent.kindTurnDone {
                    let wasDetached = (!evRunId.isEmpty && prevDetachedRuns[evRunId] != nil) ||
                        (!evTaskId.isEmpty && prevDetachedRuns[evTaskId] != nil) ||
                        prevDetachedRuns.values.contains(where: {
                            (!evRunId.isEmpty && ($0.runId == evRunId || $0.taskId == evRunId)) ||
                                (!evTaskId.isEmpty && ($0.taskId == evTaskId || $0.runId == evTaskId))
                        }) ||
                        prevTasks.contains(where: {
                            (!evTaskId.isEmpty && ($0.taskId == evTaskId || $0.runId == evTaskId)) ||
                                (!evRunId.isEmpty && ($0.runId == evRunId || $0.taskId == evRunId))
                        })
                    if wasForegroundRun || wasDetached {
                        self.requestAgentHistory()
                    }
                    if wasForegroundRun {
                        let wasCancelled = ev.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "cancelled"
                        self.drainNextQueuedOrSteerAgentPromptOnMain(wasCancelled: wasCancelled)
                    }
                } else if kind == AgentStreamEvent.kindError {
                    if wasForegroundRun {
                        self.drainNextQueuedOrSteerAgentPromptOnMain(wasCancelled: false)
                    }
                }
            } else if msgType == AgentMessage.typeTaskSubscribed {
                if let task = msg.task,
                   AgentBackgroundReattach.isTerminalTaskStatus(task.status),
                   !self.state.agentState.conversationId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                   self.state.agentState.pendingHistoryLoadRequestId == nil {
                    self.reloadActiveAgentHistoryOnMain()
                }
            } else if msgType == AgentMessage.typeError {
                let errCode = msg.errorCode?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
                if errCode == "task_not_found",
                   !self.state.agentState.conversationId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                   !self.state.agentState.isRunning,
                   self.state.agentState.pendingHistoryLoadRequestId == nil {
                    self.reloadActiveAgentHistoryOnMain()
                }
            } else if msgType == AgentMessage.typeHistoryMessages {
                if !self.state.agentState.externalInProgress &&
                    !self.state.agentState.isRunning &&
                    !self.state.agentState.queuedPrompts.isEmpty {
                    self.drainNextQueuedOrSteerAgentPromptOnMain(wasCancelled: false)
                }
            }
        }
    }

    private func reloadActiveAgentHistoryOnMain() {
        guard !isClosed() else { return }
        let cur = state.agentState
        let convId = cur.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !convId.isEmpty else { return }
        let reqId = Wire.newId()
        var next = state
        next.agentState.pendingHistoryLoadRequestId = reqId
        state = next
        _ = sendAgentMessage(
            AgentMessage(
                type: AgentMessage.typeHistoryLoad,
                requestId: reqId,
                agentId: cur.selectedAgentId.isEmpty ? nil : cur.selectedAgentId,
                cwd: cur.selectedCwd.isEmpty ? nil : cur.selectedCwd,
                conversationId: convId,
                limit: 40
            )
        )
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
            agentPtyOpenedAgentId = ""
            agentPtyOpenedCwd = ""
            agentPtyOpenedConvId = ""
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
            agentPtyOpenedAgentId = current.selectedAgentId
            agentPtyOpenedCwd = cwd
            agentPtyOpenedConvId = current.conversationId
            return (ch, agentPtyCols, agentPtyRows, gen)
        }
        agentTerminalScreen.reset()
        var next = state
        next.agentState.ptyGeneration = nextGen
        next.agentState.ptyLines = []
        next.agentState.ptyTitle = ""
        next.agentState.ptyModel = current.selectedModel
        next.agentState.ptyEffort = current.selectedEffort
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
            model: current.selectedModel.isEmpty ? nil : current.selectedModel,
            reasoningEffort: current.selectedEffort.isEmpty ? nil : current.selectedEffort,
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
    func sendAgentMessage(_ message: AgentMessage, on channel: RTCDataChannel? = nil) -> Result<Void, AgentSendError> {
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
