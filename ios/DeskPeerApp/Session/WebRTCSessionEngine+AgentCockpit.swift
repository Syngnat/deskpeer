import DeskPeerCore
import Foundation
import WebRTC

extension WebRTCSessionEngine {
    public func setAgentApprovalPolicy(_ policy: String) {
        let norm = AgentCockpitPolicy.normalizeApprovalPolicy(policy)
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState.approvalPolicy = norm
            self.state = next
        }
    }

    public func sendAgentApprovalDecision(
        approvalId: String,
        decision: String,
        taskId: String? = nil,
        runId: String? = nil,
        optionId: String? = nil
    ) {
        let cleanId = approvalId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleanId.isEmpty else { return }
        let cleanOptId = optionId?.trimmingCharacters(in: .whitespacesAndNewlines)
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cur = self.state.agentState
            let explicitTask = taskId?.trimmingCharacters(in: .whitespacesAndNewlines)
            let resolvedTask = (explicitTask?.isEmpty == false) ? explicitTask : cur.activeTaskId
            let cleanRun = runId?.trimmingCharacters(in: .whitespacesAndNewlines)
            let resolvedRun: String?
            if let cleanRun, !cleanRun.isEmpty {
                resolvedRun = cleanRun
            } else if let explicitTask, !explicitTask.isEmpty, explicitTask != cur.activeTaskId {
                resolvedRun = explicitTask
            } else {
                resolvedRun = cur.activeRunId
            }
            let msg = AgentMessage(
                type: AgentMessage.typeApprovalDecision,
                requestId: Wire.newId(),
                runId: resolvedRun,
                taskId: resolvedTask,
                approvalId: cleanId,
                decision: decision,
                optionId: (cleanOptId?.isEmpty == false) ? cleanOptId : nil
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var next = self.state
                next.agentState.errorBanner = err.localizedMessage
                self.state = next
                return
            }
            var next = self.state
            for i in next.agentState.messages.indices {
                for j in next.agentState.messages[i].approvals.indices where next.agentState.messages[i].approvals[j].id == cleanId {
                    next.agentState.messages[i].approvals[j].decision = decision
                    if let opt = cleanOptId, !opt.isEmpty {
                        next.agentState.messages[i].approvals[j].optionId = opt
                    }
                }
                if next.agentState.messages[i].approval?.id == cleanId {
                    next.agentState.messages[i].approval?.decision = decision
                    if let opt = cleanOptId, !opt.isEmpty {
                        next.agentState.messages[i].approval?.optionId = opt
                    }
                }
                if !next.agentState.messages[i].approvals.isEmpty {
                    next.agentState.messages[i].approval = next.agentState.messages[i].approvals.last(where: { $0.decision.isEmpty }) ?? next.agentState.messages[i].approvals.last
                }
            }
            if next.agentState.pendingApproval?.id == cleanId {
                next.agentState.pendingApproval = nil
            }
            AgentCrewReducer.resolveWorkerApprovalOptimistic(
                approvalId: cleanId,
                decision: decision,
                optionId: cleanOptId,
                in: &next.agentState
            )
            self.state = next
        }
    }

    public func sendAgentQuestionAnswer(
        questionId: String,
        answers: [AgentQuestionAnswerItem],
        cancelled: Bool = false,
        taskId: String? = nil,
        runId: String? = nil
    ) {
        let cleanId = questionId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleanId.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cur = self.state.agentState
            let explicitTask = taskId?.trimmingCharacters(in: .whitespacesAndNewlines)
            let resolvedTask = (explicitTask?.isEmpty == false) ? explicitTask : cur.activeTaskId
            let cleanRun = runId?.trimmingCharacters(in: .whitespacesAndNewlines)
            let resolvedRun: String?
            if let cleanRun, !cleanRun.isEmpty {
                resolvedRun = cleanRun
            } else if let explicitTask, !explicitTask.isEmpty, explicitTask != cur.activeTaskId {
                resolvedRun = explicitTask
            } else {
                resolvedRun = cur.activeRunId
            }
            let msg = AgentMessage(
                type: AgentMessage.typeQuestionAnswer,
                requestId: Wire.newId(),
                runId: resolvedRun,
                taskId: resolvedTask,
                questionId: cleanId,
                answers: cancelled ? nil : answers,
                cancelled: cancelled
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var next = self.state
                next.agentState.errorBanner = err.localizedMessage
                self.state = next
                return
            }
            let status = cancelled ? AgentCockpitPolicy.questionStatusCancelled : AgentCockpitPolicy.questionStatusSubmitted
            var next = self.state
            for i in next.agentState.messages.indices {
                for j in next.agentState.messages[i].questions.indices where next.agentState.messages[i].questions[j].id == cleanId {
                    next.agentState.messages[i].questions[j].status = status
                    if !cancelled {
                        next.agentState.messages[i].questions[j].answers = answers
                    }
                }
                if next.agentState.messages[i].question?.id == cleanId {
                    next.agentState.messages[i].question?.status = status
                    if !cancelled {
                        next.agentState.messages[i].question?.answers = answers
                    }
                }
                if !next.agentState.messages[i].questions.isEmpty {
                    next.agentState.messages[i].question = next.agentState.messages[i].questions.last(where: { $0.status.isEmpty }) ?? next.agentState.messages[i].questions.last
                }
            }
            if next.agentState.pendingQuestion?.id == cleanId {
                next.agentState.pendingQuestion = nil
            }
            AgentCrewReducer.resolveWorkerQuestionOptimistic(
                questionId: cleanId,
                answers: answers,
                cancelled: cancelled,
                in: &next.agentState
            )
            self.state = next
        }
    }

    public func requestAgentGitDiff(path: String? = nil, checkpointId: String? = nil, cwdOverride: String? = nil) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            if let cwdOverride {
                var pre = self.state
                pre.agentState.diffCwdOverride = cwdOverride.trimmingCharacters(in: .whitespacesAndNewlines)
                self.state = pre
            }
            let cwd = self.state.agentState.effectiveInspectionCwd
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.isLoadingDiff = true
            next.agentState.diffError = nil
            self.state = next
            let msg = AgentMessage(
                type: AgentMessage.typeGitDiff,
                requestId: Wire.newId(),
                cwd: cwd,
                path: path,
                checkpointId: checkpointId
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.isLoadingDiff = false
                failed.agentState.diffError = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func clearAgentGitDiffOverride() {
        DispatchQueue.main.async {
            guard !self.isClosed(), !self.state.agentState.diffCwdOverride.isEmpty else { return }
            var next = self.state
            next.agentState.diffCwdOverride = ""
            self.state = next
        }
    }

    public func revertAgentGitFile(path: String, checkpointId: String? = nil) {
        let trimmedPath = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedPath.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.effectiveInspectionCwd
            guard !cwd.isEmpty else { return }
            let msg = AgentMessage(
                type: AgentMessage.typeGitRevertFile,
                requestId: Wire.newId(),
                cwd: cwd,
                path: trimmedPath,
                checkpointId: checkpointId
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.diffError = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func rollbackAgentCheckpoint(_ checkpointId: String) {
        let trimmed = checkpointId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.effectiveInspectionCwd
            guard !cwd.isEmpty else { return }
            let msg = AgentMessage(
                type: AgentMessage.typeRollbackCheckpoint,
                requestId: Wire.newId(),
                cwd: cwd,
                checkpointId: trimmed
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.errorBanner = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func readAgentWorkspaceFile(path: String, startLine: Int = 1, maxLines: Int = 200) {
        let trimmedPath = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedPath.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.effectiveInspectionCwd
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.isLoadingFilePreview = true
            next.agentState.filePreviewError = nil
            self.state = next
            let msg = AgentMessage(
                type: AgentMessage.typeReadFile,
                requestId: Wire.newId(),
                cwd: cwd,
                path: trimmedPath,
                startLine: max(1, startLine),
                maxLines: min(max(1, maxLines), AgentCockpitPolicy.maxFilePreviewLines)
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.isLoadingFilePreview = false
                failed.agentState.filePreviewError = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func searchAgentWorkspaceFiles(query: String, limit: Int = 30) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.effectiveInspectionCwd
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.isSearchingFiles = true
            self.state = next
            let msg = AgentMessage(
                type: AgentMessage.typeSearchFiles,
                requestId: Wire.newId(),
                cwd: cwd,
                query: query,
                limit: min(max(1, limit), AgentCockpitPolicy.maxSearchFilesLimit)
            )
            if case .failure = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.isSearchingFiles = false
                self.state = failed
            }
        }
    }

    public func browseAgentHostFiles(path: String? = nil, allDisks: Bool = false) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cwd.isEmpty else {
                var next = self.state
                next.agentState.isLoadingHostBrowse = false
                next.agentState.hostBrowseError = AgentErrorText.workspaceRequired
                self.state = next
                return
            }
            let reqId = Wire.newId()
            var next = self.state
            next.agentState.isLoadingHostBrowse = true
            next.agentState.hostBrowseError = nil
            next.agentState.pendingHostBrowseRequestId = reqId
            self.state = next
            let trimmedPath = path?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let msg = AgentMessage(
                type: AgentMessage.typeHostBrowse,
                requestId: reqId,
                cwd: cwd,
                path: allDisks ? nil : (trimmedPath.isEmpty ? nil : trimmedPath),
                query: allDisks ? "all_disks" : nil
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                if failed.agentState.pendingHostBrowseRequestId == reqId {
                    failed.agentState.pendingHostBrowseRequestId = nil
                }
                failed.agentState.isLoadingHostBrowse = false
                failed.agentState.hostBrowseError = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func attachAgentHostFile(_ entry: AgentHostEntry) {
        DispatchQueue.main.async {
            guard !self.isClosed(), !entry.isDir else { return }
            let targetPath = entry.path.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !targetPath.isEmpty else { return }
            let cur = self.state.agentState
            let cwd = cur.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cwd.isEmpty else {
                var next = self.state
                next.agentState.hostBrowseError = AgentErrorText.workspaceRequired
                self.state = next
                return
            }
            if cur.pendingAttachments.contains(where: { $0.hostPath == targetPath && ($0.ready || $0.uploading) }) {
                return
            }
            if cur.pendingAttachments.count >= AgentPolicy.maxAttachmentsPerRun {
                var next = self.state
                next.agentState.hostBrowseError = AgentErrorText.attachmentLimitReached
                self.state = next
                return
            }
            if entry.size > AgentPolicy.maxAttachmentBytes {
                var next = self.state
                next.agentState.hostBrowseError = AgentErrorText.attachmentTooLarge
                self.state = next
                return
            }
            let uploadId = Wire.newId()
            let fallbackName = targetPath.split(whereSeparator: { $0 == "/" || $0 == "\\" }).last.map(String.init) ?? "file"
            let item = AgentAttachmentItem(
                id: uploadId,
                name: entry.name.isEmpty ? fallbackName : entry.name,
                size: entry.size,
                isImage: entry.isImage,
                hostPath: targetPath,
                uploading: true,
                progress: 0.5,
                ready: false
            )
            var next = self.state
            next.agentState.pendingAttachments.append(item)
            next.agentState.hostBrowseError = nil
            self.state = next
            let msg = AgentMessage(
                type: AgentMessage.typeAttachHostFile,
                requestId: Wire.newId(),
                cwd: cwd,
                uploadId: uploadId,
                path: targetPath
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.pendingAttachments.removeAll { $0.id == uploadId }
                failed.agentState.hostBrowseError = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func requestAgentHostSnapshot(monitorId: Int = 0, maxWidth: Int = 1280) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
            var next = self.state
            next.agentState.isCapturingSnapshot = true
            next.agentState.errorBanner = nil
            self.state = next
            let msg = AgentMessage(
                type: AgentMessage.typeHostSnapshot,
                requestId: Wire.newId(),
                cwd: cwd.isEmpty ? nil : cwd,
                monitorId: monitorId,
                maxWidth: maxWidth
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.isCapturingSnapshot = false
                failed.agentState.errorBanner = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func downloadAgentArtifact(artifactId: String? = nil, path: String? = nil) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
            let msg = AgentMessage(
                type: AgentMessage.typeDownloadArtifact,
                requestId: Wire.newId(),
                cwd: cwd.isEmpty ? nil : cwd,
                path: path,
                artifactId: artifactId
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.errorBanner = err.localizedMessage
                self.state = failed
            }
        }
    }

    @MainActor
    public func attachDownloadedSnapshotToPrompt(_ snapshot: AgentDownloadedArtifact) {
        guard !isClosed() else { return }
        let attId = snapshot.attachment?.id ?? snapshot.artifact.attachmentId
        if !attId.isEmpty {
            if !snapshot.data.isEmpty {
                AgentAttachmentPreviewStore.shared.put(id: attId, data: snapshot.data)
            }
            let item = snapshot.toAttachmentItem()
            var next = state
            next.agentState = AgentStreamReducer.beginAttachmentUpload(state: next.agentState, item: item)
            state = next
        } else if !snapshot.data.isEmpty {
            let name = snapshot.artifact.name.isEmpty ? "host-snapshot.png" : snapshot.artifact.name
            let mime = snapshot.artifact.mimeType.isEmpty ? "image/png" : snapshot.artifact.mimeType
            uploadAgentAttachment(name: name, mimeType: mime, data: snapshot.data)
        }
    }

    public func requestAgentTaskList() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState.isLoadingTasks = true
            self.state = next
            if case .failure(let err) = self.sendAgentMessage(
                AgentMessage(type: AgentMessage.typeTaskList, requestId: Wire.newId())
            ) {
                var failed = self.state
                failed.agentState.isLoadingTasks = false
                failed.agentState.errorBanner = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func subscribeToAgentTask(_ taskId: String, sinceSeq: Int64 = 0) {
        let trimmed = taskId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let subReqId = Wire.newId()
            let switching = self.state.agentState.activeTaskId != trimmed
            var next = self.state
            if switching {
                next.agentState = AgentStreamReducer.detachActiveRunForTaskSwitch(
                    state: next.agentState,
                    targetTaskId: trimmed,
                    sinceSeq: sinceSeq
                )
            }
            next.agentState.pendingTaskSubscribeRequestId = subReqId
            self.state = next
            if case .failure(let err) = self.sendAgentMessage(
                AgentMessage(
                    type: AgentMessage.typeTaskSubscribe,
                    requestId: subReqId,
                    taskId: trimmed,
                    sinceSeq: sinceSeq
                )
            ) {
                var failed = self.state
                if failed.agentState.pendingTaskSubscribeRequestId == subReqId {
                    failed.agentState.pendingTaskSubscribeRequestId = nil
                }
                failed.agentState.errorBanner = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func cancelAgentTask(_ taskId: String) {
        let trimmed = taskId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            _ = self.sendAgentMessage(
                AgentMessage(type: AgentMessage.typeTaskCancel, requestId: Wire.newId(), taskId: trimmed)
            )
        }
    }

    public func deleteAgentTask(_ taskId: String) {
        let trimmed = taskId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            if case .success = self.sendAgentMessage(
                AgentMessage(type: AgentMessage.typeTaskDelete, requestId: Wire.newId(), taskId: trimmed)
            ) {
                var next = self.state
                next.agentState.tasks.removeAll { $0.taskId == trimmed }
                if next.agentState.activeTaskId == trimmed {
                    next.agentState.activeTaskId = nil
                }
                self.state = next
            }
        }
    }

    public func handoffAgent(targetAgentId: String, prompt: String, mode: String? = nil) {
        let trimmedAgent = targetAgentId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedAgent.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cur = self.state.agentState
            let msg = AgentMessage(
                type: AgentMessage.typeHandoff,
                requestId: Wire.newId(),
                agentId: trimmedAgent,
                cwd: cur.selectedCwd.isEmpty ? nil : cur.selectedCwd,
                prompt: prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? nil : prompt,
                conversationId: cur.conversationId.isEmpty ? nil : cur.conversationId,
                mode: mode,
                approvalPolicy: cur.approvalPolicy,
                sourceTaskId: cur.activeTaskId,
                sourceAgentId: cur.selectedAgentId.isEmpty ? nil : cur.selectedAgentId
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.errorBanner = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func runAgentCrossReview(reviewerAgentId: String? = nil, prompt: String? = nil) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cur = self.state.agentState
            let cwd = cur.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cwd.isEmpty else { return }
            var next = self.state
            next.agentState.isRunningReview = true
            next.agentState.reviewError = nil
            self.state = next
            let msg = AgentMessage(
                type: AgentMessage.typeCrossReview,
                requestId: Wire.newId(),
                agentId: reviewerAgentId,
                cwd: cwd,
                prompt: prompt,
                sourceAgentId: cur.selectedAgentId.isEmpty ? nil : cur.selectedAgentId
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.isRunningReview = false
                failed.agentState.reviewError = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func clearAgentCockpitNotice() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState.cockpitNotice = nil
            self.state = next
        }
    }

    // MARK: - Agent Crew Multi-Agent Orchestration Actions

    public func setAgentCrewModeEnabled(_ enabled: Bool) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState.crewModeEnabled = enabled
            if !enabled {
                next.agentState.steerTargetDispatchId = nil
            }
            self.state = next
        }
    }

    public func setAgentCrewAllowedAgents(_ agentIds: [String]) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState.crewAllowedAgents = AgentCrewReducer.sanitizeAllowedAgents(
                agentIds,
                agents: next.agentState.agents
            )
            self.state = next
        }
    }

    public func toggleAgentCrewAllowedAgent(_ agentId: String) {
        let clean = agentId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            var pool = next.agentState.crewAllowedAgents
            if let idx = pool.firstIndex(of: clean) {
                pool.remove(at: idx)
            } else {
                pool.append(clean)
            }
            next.agentState.crewAllowedAgents = AgentCrewReducer.sanitizeAllowedAgents(
                pool,
                agents: next.agentState.agents
            )
            self.state = next
        }
    }

    public func setAgentCrewMaxParallel(_ value: Int) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState.crewMaxParallel = AgentCrewReducer.clampMaxParallel(value)
            self.state = next
        }
    }

    public func setAgentCrewSheetOpen(_ open: Bool) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            next.agentState.crewSheetOpen = open
            self.state = next
            if open && self.state.agentState.supportsCrew {
                self.requestAgentCrewList()
            }
        }
    }

    public func setAgentCrewSteerTarget(dispatchId: String?, interrupt: Bool = true) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let clean = dispatchId?.trimmingCharacters(in: .whitespacesAndNewlines)
            var next = self.state
            next.agentState.steerTargetDispatchId = (clean?.isEmpty == false) ? clean : nil
            next.agentState.steerInterrupt = interrupt
            self.state = next
        }
    }

    public func selectActiveAgentCrew(_ crewId: String) {
        let clean = crewId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            guard let found = next.agentState.crewHistory.first(where: { $0.crewId == clean }) else { return }
            next.agentState.activeCrew = found
            next.agentState.armedCrewAction = ""
            next.agentState.armedCrewActionAtMs = 0
            self.state = next
        }
    }

    public func dismissFinishedAgentCrew() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            var next = self.state
            if let cur = next.agentState.activeCrew, AgentCrewReducer.isCrewTerminal(cur.status) {
                next.agentState.activeCrew = nil
                next.agentState.armedCrewAction = ""
                next.agentState.armedCrewActionAtMs = 0
                next.agentState.steerTargetDispatchId = nil
                self.state = next
            }
        }
    }

    public func requestAgentCrewList() {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let cwd = self.state.agentState.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
            let msg = AgentMessage(
                type: AgentMessage.typeCrewList,
                requestId: "crw-" + String(Wire.newId().prefix(12)),
                cwd: cwd.isEmpty ? nil : cwd
            )
            _ = self.sendAgentMessage(msg)
        }
    }

    @MainActor
    @discardableResult
    public func startAgentCrew(prompt: String, allowedAgents: [String]? = nil, maxParallel: Int? = nil) -> Bool {
        guard !isClosed() else { return false }
        let cleanPrompt = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
        var next = state
        next.agentState.crewModeEnabled = true
        if let allowedAgents {
            next.agentState.crewAllowedAgents = AgentCrewReducer.sanitizeAllowedAgents(allowedAgents, agents: next.agentState.agents)
        }
        if let maxParallel {
            next.agentState.crewMaxParallel = AgentCrewReducer.clampMaxParallel(maxParallel)
        }
        state = next
        return sendAgentPrompt("/crew \(cleanPrompt)")
    }

    public func sendAgentCrewAction(_ crewAction: String, crewId: String? = nil, dispatchId: String? = nil) {
        let cleanAction = crewAction.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !cleanAction.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let resolvedCrewId = (crewId?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 }
                ?? self.state.agentState.activeCrew?.crewId
                ?? ""
            guard !resolvedCrewId.isEmpty else { return }
            let cleanDispatch = (dispatchId?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 }
            let msg = AgentMessage(
                type: AgentMessage.typeCrewAction,
                requestId: "crw-" + String(Wire.newId().prefix(12)),
                crewId: resolvedCrewId,
                dispatchId: cleanDispatch,
                crewAction: cleanAction
            )
            if case .failure(let err) = self.sendAgentMessage(msg) {
                var failed = self.state
                failed.agentState.errorBanner = err.localizedMessage
                self.state = failed
            }
        }
    }

    @MainActor
    @discardableResult
    public func confirmOrArmAgentCrewAction(
        _ crewAction: String,
        crewId: String? = nil,
        dispatchId: String? = nil,
        nowMs: Int64 = Int64(Date().timeIntervalSince1970 * 1000)
    ) -> Bool {
        guard !isClosed() else { return false }
        var next = state
        let confirmed = AgentCrewReducer.armOrConfirmTwoTapAction(crewAction, nowMs: nowMs, in: &next.agentState)
        state = next
        if confirmed {
            sendAgentCrewAction(crewAction, crewId: crewId, dispatchId: dispatchId)
        }
        return confirmed
    }

    @MainActor
    @discardableResult
    func sendAgentCrewMessageSync(
        prompt: String,
        dispatchId: String? = nil,
        interrupt: Bool = true,
        crewId: String? = nil,
        attachmentIds: [String]? = nil
    ) -> Bool {
        guard !isClosed() else { return false }
        let cleanPrompt = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
        let resolvedCrewId = (crewId?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 }
            ?? state.agentState.activeCrew?.crewId
            ?? ""
        guard !resolvedCrewId.isEmpty, (!cleanPrompt.isEmpty || !(attachmentIds?.isEmpty ?? true)) else { return false }
        let cleanDispatch = (dispatchId?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 }
        let msg = AgentMessage(
            type: AgentMessage.typeCrewSend,
            requestId: "crw-" + String(Wire.newId().prefix(12)),
            prompt: cleanPrompt,
            attachmentIds: (attachmentIds?.isEmpty == false) ? attachmentIds : nil,
            crewId: resolvedCrewId,
            dispatchId: cleanDispatch,
            interrupt: interrupt ? true : nil
        )
        switch sendAgentMessage(msg) {
        case .success:
            return true
        case .failure(let err):
            var failed = state
            failed.agentState.errorBanner = err.localizedMessage
            state = failed
            return false
        }
    }

    public func sendAgentCrewMessage(
        prompt: String,
        dispatchId: String? = nil,
        interrupt: Bool = true,
        crewId: String? = nil
    ) {
        Task { @MainActor [weak self] in
            _ = self?.sendAgentCrewMessageSync(
                prompt: prompt,
                dispatchId: dispatchId,
                interrupt: interrupt,
                crewId: crewId
            )
        }
    }

    public func resolveAgentCrewGate(gateId: String, resolution: String, crewId: String? = nil) {
        let cleanGate = gateId.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanRes = resolution.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleanGate.isEmpty, !cleanRes.isEmpty else { return }
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
            let resolvedCrewId = (crewId?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 }
                ?? self.state.agentState.activeCrew?.crewId
                ?? ""
            guard !resolvedCrewId.isEmpty else { return }
            let shortDecision = (cleanRes.utf8.count <= 64) ? cleanRes : nil
            let msg = AgentMessage(
                type: AgentMessage.typeCrewGateResolve,
                requestId: "crw-" + String(Wire.newId().prefix(12)),
                prompt: cleanRes,
                decision: shortDecision,
                message: cleanRes,
                crewId: resolvedCrewId,
                gateId: cleanGate
            )
            switch self.sendAgentMessage(msg) {
            case .success:
                var next = self.state
                AgentCrewReducer.resolveGateOptimistic(
                    crewId: resolvedCrewId,
                    gateId: cleanGate,
                    resolution: cleanRes,
                    in: &next.agentState
                )
                self.state = next
            case .failure(let err):
                var failed = self.state
                failed.agentState.errorBanner = err.localizedMessage
                self.state = failed
            }
        }
    }

    public func inspectAgentCrewWorkerStream(_ worker: AgentCrewWorker) {
        let bg = worker.backgroundTaskId.trimmingCharacters(in: .whitespacesAndNewlines)
        let fallback = worker.taskId.trimmingCharacters(in: .whitespacesAndNewlines)
        let target = bg.isEmpty ? fallback : bg
        guard !target.isEmpty else { return }
        subscribeToAgentTask(target, sinceSeq: 0)
    }

    public func inspectAgentCrewCoordinatorStream() {
        let coord = state.agentState.activeCrew?.coordinatorTaskId.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard !coord.isEmpty else { return }
        subscribeToAgentTask(coord, sinceSeq: 0)
    }

    func handleArtifactCockpitMessage(_ msg: AgentMessage) {
        let msgType = msg.type.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let aid = msg.artifactId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? msg.artifact?.id ?? ""
        guard !aid.isEmpty else { return }

        switch msgType {
        case AgentMessage.typeArtifactMeta:
            guard let art = msg.artifact else { return }
            agentArtifactAssembler.begin(artifactId: aid, artifact: art, attachment: msg.attachment)

        case AgentMessage.typeArtifactChunk:
            guard let encoded = msg.data else { return }
            _ = agentArtifactAssembler.appendChunk(artifactId: aid, encodedData: encoded)

        case AgentMessage.typeArtifactDone:
            let res = agentArtifactAssembler.finish(artifactId: aid, expectedSha256: msg.sha256)
            DispatchQueue.main.async {
                guard !self.isClosed() else { return }
                var next = self.state
                next.agentState.isCapturingSnapshot = false
                switch res {
                case .success(let downloaded):
                    next.agentState.downloadedArtifacts[downloaded.id] = downloaded
                    if downloaded.artifact.kind == "snapshot" {
                        next.agentState.latestSnapshot = downloaded
                    }
                case .failure(let err):
                    next.agentState.errorBanner = err.localizedDescription
                }
                self.state = next
            }

        default:
            break
        }
    }
}
