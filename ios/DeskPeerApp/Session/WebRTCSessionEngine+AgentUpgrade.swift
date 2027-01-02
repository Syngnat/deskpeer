import DeskPeerCore
import Foundation

extension WebRTCSessionEngine {
    @MainActor
    @discardableResult
    public func enqueueAgentPrompt(_ rawPrompt: String) -> Bool {
        let trimmed = rawPrompt.trimmingCharacters(in: .whitespacesAndNewlines)
        let hasReadyAtt = state.agentState.hasReadyAttachments && !state.agentState.hasUploadingAttachments
        guard !isClosed(), (!trimmed.isEmpty || hasReadyAtt) else { return false }
        if !state.agentState.isRunning && !state.agentState.externalInProgress {
            return sendAgentPrompt(trimmed)
        }
        var next = state
        if next.agentState.queuedPrompts.count < 8 {
            next.agentState.queuedPrompts.append(trimmed)
            state = next
        }
        return true
    }

    @MainActor
    public func removeQueuedAgentPrompt(at index: Int) {
        guard !isClosed(), state.agentState.queuedPrompts.indices.contains(index) else { return }
        var next = state
        next.agentState.queuedPrompts.remove(at: index)
        state = next
    }

    @MainActor
    public func clearQueuedAgentPrompts() {
        guard !isClosed() else { return }
        var next = state
        next.agentState.queuedPrompts = []
        next.agentState.pendingSteerPrompt = ""
        next.agentState.pendingSteerRequested = false
        state = next
    }

    @MainActor
    @discardableResult
    public func steerAgentPrompt(_ rawPrompt: String) -> Bool {
        let trimmed = rawPrompt.trimmingCharacters(in: .whitespacesAndNewlines)
        let hasReadyAtt = state.agentState.hasReadyAttachments && !state.agentState.hasUploadingAttachments
        guard !isClosed(), (!trimmed.isEmpty || hasReadyAtt) else { return false }
        guard let activeRunId = state.agentState.activeRunId, !activeRunId.isEmpty else {
            return sendAgentPrompt(trimmed)
        }
        // Keep activeRunId intact until the host finishes cancelling and sends turn_done/error
        // so the steered prompt never collides with the tearing-down subprocess (run_already_active).
        var next = state
        next.agentState.pendingSteerPrompt = trimmed
        next.agentState.pendingSteerRequested = true
        let sendRes = sendAgentMessage(AgentMessage(type: AgentMessage.typeCancel, requestId: Wire.newId(), runId: activeRunId))
        if case .failure(let err) = sendRes {
            next.agentState.pendingSteerPrompt = ""
            next.agentState.pendingSteerRequested = false
            next.agentState = AgentStreamReducer.discardActiveRun(state: next.agentState, error: err.localizedMessage)
            state = next
            return false
        }
        state = next
        return true
    }

    func drainNextQueuedOrSteerAgentPromptOnMain(wasCancelled: Bool = false) {
        Task { @MainActor [weak self] in
            guard let self, !self.isClosed(), !self.state.agentState.isRunning, !self.state.agentState.externalInProgress else { return }
            var next = self.state
            let nextPrompt: String
            if next.agentState.pendingSteerRequested || !next.agentState.pendingSteerPrompt.isEmpty {
                nextPrompt = next.agentState.pendingSteerPrompt
                next.agentState.pendingSteerPrompt = ""
                next.agentState.pendingSteerRequested = false
            } else if !wasCancelled && !next.agentState.queuedPrompts.isEmpty {
                nextPrompt = next.agentState.queuedPrompts.removeFirst()
            } else {
                return
            }
            self.state = next
            _ = self.sendAgentPrompt(nextPrompt)
        }
    }

    public func setAgentUseWorktree(_ enabled: Bool) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState.useWorktree = enabled
            self.state = next
        }
    }

    public func manageAgent(action: String, payload: AgentManagePayload? = nil) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState.manageBusy = true
            next.agentState.manageError = nil
            next.agentState.manageStatus = ""
            self.state = next
            let msg = AgentMessage(
                type: AgentMessage.typeManageAgent,
                requestId: "mgr-" + String(Wire.newId().prefix(12)),
                manageAction: action,
                managePayload: payload
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.manageBusy = false
                failed.agentState.manageError = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func manageToggleAgent(_ agentId: String, enabled: Bool) {
        manageAgent(action: "toggle_agent", payload: AgentManagePayload(agentId: agentId, enabled: enabled))
    }

    public func manageAddCustomAgent(name: String, binaryPath: String, customMode: String, argsRaw: String) {
        let cleanName = name.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanBin = binaryPath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleanName.isEmpty, !cleanBin.isEmpty else { return }
        let tokens = argsRaw.split(whereSeparator: { $0.isWhitespace }).map(String.init)
        let payload: AgentManagePayload
        switch customMode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "acp":
            payload = AgentManagePayload(name: cleanName, enabled: true, binaryPath: cleanBin, customMode: "acp", acpArgs: tokens)
        case "prompt_flag":
            payload = AgentManagePayload(name: cleanName, enabled: true, binaryPath: cleanBin, customMode: "prompt_flag", promptArgs: tokens)
        default:
            payload = AgentManagePayload(name: cleanName, enabled: true, binaryPath: cleanBin, customMode: "pty_only", ptyArgs: tokens)
        }
        manageAgent(action: "upsert_custom", payload: payload)
    }

    public func manageRemoveCustomAgent(_ agentId: String) {
        manageAgent(action: "remove_custom", payload: AgentManagePayload(agentId: agentId))
    }

    public func manageSetExternalGuest(_ allow: Bool) {
        manageAgent(action: "set_policy", payload: AgentManagePayload(allowExternalGuest: allow))
    }

    public func manageRedetectAgents() {
        manageAgent(action: "redetect", payload: nil)
    }

    public func requestAgentGitStatus() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.effectiveInspectionCwd
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.isLoadingGitStatus = true
            self.state = next
            if case .failure = self.sendAgentMessage(
                AgentMessage(type: AgentMessage.typeGitStatus, requestId: "git-" + String(Wire.newId().prefix(12)), cwd: cwd)
            ) {
                var failed = self.state
                failed.agentState.isLoadingGitStatus = false
                self.state = failed
            }
        }
    }

    public func stageAgentGitFile(path: String, staged: Bool) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.effectiveInspectionCwd
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.gitActionBusy = true
            next.agentState.gitActionNotice = ""
            self.state = next
            let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
            let msg = AgentMessage(
                type: AgentMessage.typeGitStage,
                requestId: "git-" + String(Wire.newId().prefix(12)),
                cwd: cwd,
                path: trimmed.isEmpty ? nil : trimmed,
                staged: staged
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.gitActionBusy = false
                failed.agentState.diffError = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func commitAgentGit(message: String) {
        let clean = message.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.effectiveInspectionCwd
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.gitActionBusy = true
            next.agentState.gitActionNotice = ""
            self.state = next
            let msg = AgentMessage(
                type: AgentMessage.typeGitCommit,
                requestId: "git-" + String(Wire.newId().prefix(12)),
                cwd: cwd,
                commitMessage: clean
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.gitActionBusy = false
                failed.agentState.diffError = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func checkoutAgentGitBranch(_ branch: String, create: Bool) {
        let clean = branch.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.effectiveInspectionCwd
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.gitActionBusy = true
            next.agentState.gitActionNotice = ""
            self.state = next
            let msg = AgentMessage(
                type: AgentMessage.typeGitCheckout,
                requestId: "git-" + String(Wire.newId().prefix(12)),
                cwd: cwd,
                branch: clean,
                createBranch: create
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.gitActionBusy = false
                failed.agentState.diffError = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func launchAgentArena(agentIds: [String], prompt: String) {
        let cleanPrompt = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
        guard agentIds.count >= 2, !cleanPrompt.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cur = self.state.agentState
            let cwd = cur.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.arenaRunning = true
            next.agentState.arenaError = nil
            self.state = next
            let msg = AgentMessage(
                type: AgentMessage.typeArenaRun,
                requestId: "arn-" + String(Wire.newId().prefix(12)),
                cwd: cwd,
                prompt: cleanPrompt,
                approvalPolicy: cur.approvalPolicy,
                agentIds: agentIds
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.arenaRunning = false
                failed.agentState.arenaError = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func requestAgentWorktrees() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.isLoadingWorktrees = true
            self.state = next
            if case .failure = self.sendAgentMessage(
                AgentMessage(type: AgentMessage.typeWorktreeList, requestId: "wkt-" + String(Wire.newId().prefix(12)), cwd: cwd)
            ) {
                var failed = self.state
                failed.agentState.isLoadingWorktrees = false
                self.state = failed
            }
        }
    }

    public func applyAgentWorktree(path: String) {
        let clean = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.worktreeActionBusy = true
            self.state = next
            let msg = AgentMessage(type: AgentMessage.typeWorktreeApply, requestId: "wkt-" + String(Wire.newId().prefix(12)), cwd: cwd, worktreePath: clean)
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.worktreeActionBusy = false
                failed.agentState.errorBanner = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func removeAgentWorktree(path: String) {
        let clean = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.worktreeActionBusy = true
            self.state = next
            let msg = AgentMessage(type: AgentMessage.typeWorktreeRemove, requestId: "wkt-" + String(Wire.newId().prefix(12)), cwd: cwd, worktreePath: clean)
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.worktreeActionBusy = false
                failed.agentState.errorBanner = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func requestAgentWorkspaceContext() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.isLoadingWorkspaceContext = true
            self.state = next
            if case .failure = self.sendAgentMessage(
                AgentMessage(type: AgentMessage.typeWorkspaceContext, requestId: "ctx-" + String(Wire.newId().prefix(12)), cwd: cwd)
            ) {
                var failed = self.state
                failed.agentState.isLoadingWorkspaceContext = false
                self.state = failed
            }
        }
    }

    public func togglePinAgentSession(_ item: AgentHistoryItem) {
        guard !item.conversationId.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let agId = item.agentId.isEmpty ? self.state.agentState.selectedAgentId : item.agentId
            _ = self.sendAgentMessage(
                AgentMessage(
                    type: AgentMessage.typeSessionMetaUpdate,
                    requestId: Wire.newId(),
                    agentId: agId,
                    conversationId: item.conversationId,
                    pinned: !item.pinned
                )
            )
        }
    }

    public func deleteAgentSession(_ item: AgentHistoryItem) {
        guard !item.conversationId.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let agId = item.agentId.isEmpty ? self.state.agentState.selectedAgentId : item.agentId
            _ = self.sendAgentMessage(
                AgentMessage(
                    type: AgentMessage.typeSessionMetaUpdate,
                    requestId: Wire.newId(),
                    agentId: agId,
                    conversationId: item.conversationId,
                    deleted: true
                )
            )
        }
    }

    @MainActor
    public func formatAgentTranscriptMarkdown() -> String {
        AgentTranscriptFormatter.markdown(from: state.agentState)
    }

    @MainActor
    public func showAgentCockpitNotice(_ text: String) {
        guard !isClosed() else { return }
        var next = state
        next.agentState.cockpitNotice = text
        state = next
    }
}
