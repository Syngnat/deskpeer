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
            let msg = AgentMessage(
                type: AgentMessage.typeApprovalDecision,
                requestId: Wire.newId(),
                runId: runId ?? cur.activeRunId,
                taskId: taskId ?? cur.activeTaskId,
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
            let msg = AgentMessage(
                type: AgentMessage.typeQuestionAnswer,
                requestId: Wire.newId(),
                runId: runId ?? cur.activeRunId,
                taskId: taskId ?? cur.activeTaskId,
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
            self.state = next
        }
    }

    public func requestAgentGitDiff(path: String? = nil, checkpointId: String? = nil) {
        DispatchQueue.main.async {
            guard !self.isClosed() else { return }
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
            let switching = self.state.agentState.activeTaskId != trimmed
            if switching {
                var next = self.state
                next.agentState.activeTaskId = trimmed
                next.agentState.lastSeq = sinceSeq
                next.agentState.messages = []
                self.state = next
            }
            if case .failure(let err) = self.sendAgentMessage(
                AgentMessage(
                    type: AgentMessage.typeTaskSubscribe,
                    requestId: Wire.newId(),
                    taskId: trimmed,
                    sinceSeq: sinceSeq
                )
            ) {
                var failed = self.state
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
