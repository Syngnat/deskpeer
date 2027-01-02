import Foundation

public struct AgentDetachedRun: Equatable, Sendable {
    public var runId: String
    public var taskId: String
    public var agentId: String
    public var agentName: String
    public var cwd: String
    public var conversationId: String
    public var prompt: String
    public var attachments: [AgentAttachmentItem]
    public var startedAt: Date?

    public init(
        runId: String,
        taskId: String = "",
        agentId: String = "",
        agentName: String = "",
        cwd: String = "",
        conversationId: String = "",
        prompt: String = "",
        attachments: [AgentAttachmentItem] = [],
        startedAt: Date? = nil
    ) {
        self.runId = runId
        self.taskId = taskId.isEmpty ? runId : taskId
        self.agentId = agentId
        self.agentName = agentName
        self.cwd = cwd
        self.conversationId = conversationId
        self.prompt = prompt
        self.attachments = attachments
        self.startedAt = startedAt
    }
}

public enum AgentBackgroundReattach {
    static let maxDetachedRuns = 32

    public static func isActiveTaskStatus(_ status: String) -> Bool {
        let norm = status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return norm == AgentCockpitPolicy.taskStatusRunning ||
            norm == AgentCockpitPolicy.taskStatusAwaitingApproval ||
            norm == AgentCockpitPolicy.taskStatusAwaitingInput
    }

    public static func isTerminalTaskStatus(_ status: String) -> Bool {
        let norm = status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return !norm.isEmpty && !isActiveTaskStatus(norm)
    }

    static func findActiveTaskForConversation(
        tasks: [AgentTaskSummary],
        agentId: String,
        conversationId: String
    ) -> AgentTaskSummary? {
        let conv = conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !conv.isEmpty else { return nil }
        let ag = agentId.trimmingCharacters(in: .whitespacesAndNewlines)
        return tasks.first { task in
            isActiveTaskStatus(task.status) &&
                task.crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "worker" &&
                task.conversationId.trimmingCharacters(in: .whitespacesAndNewlines) == conv &&
                (ag.isEmpty || task.agentId.isEmpty || task.agentId.caseInsensitiveCompare(ag) == .orderedSame)
        }
    }

    static func findDetachedRun(
        in state: AgentSessionState,
        runId: String?,
        taskId: String? = nil
    ) -> AgentDetachedRun? {
        let cleanRun = runId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let cleanTask = taskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !cleanRun.isEmpty, let direct = state.detachedRuns[cleanRun] {
            return direct
        }
        if !cleanTask.isEmpty, let byTask = state.detachedRuns[cleanTask] {
            return byTask
        }
        guard !cleanRun.isEmpty || !cleanTask.isEmpty else { return nil }
        for key in state.detachedRunOrder.reversed() {
            guard let item = state.detachedRuns[key] else { continue }
            if (!cleanRun.isEmpty && (item.runId == cleanRun || item.taskId == cleanRun)) ||
                (!cleanTask.isEmpty && (item.taskId == cleanTask || item.runId == cleanTask)) {
                return item
            }
        }
        return state.detachedRuns.values.first { item in
            (!cleanRun.isEmpty && (item.runId == cleanRun || item.taskId == cleanRun)) ||
                (!cleanTask.isEmpty && (item.taskId == cleanTask || item.runId == cleanTask))
        }
    }

    static func recordDetachedRun(_ item: AgentDetachedRun, in state: inout AgentSessionState) {
        let key = item.runId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty else { return }
        state.detachedRuns[key] = item
        state.detachedRunOrder.removeAll { $0 == key }
        state.detachedRunOrder.append(key)
        while state.detachedRunOrder.count > maxDetachedRuns {
            let oldest = state.detachedRunOrder.removeFirst()
            state.detachedRuns.removeValue(forKey: oldest)
        }
    }

    static func removeDetachedRun(runId: String?, taskId: String? = nil, in state: inout AgentSessionState) {
        guard !state.detachedRuns.isEmpty else { return }
        let cleanRun = runId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let cleanTask = taskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard !cleanRun.isEmpty || !cleanTask.isEmpty else { return }
        var keysToRemove: [String] = []
        for (k, v) in state.detachedRuns {
            if (!cleanRun.isEmpty && (k == cleanRun || v.runId == cleanRun || v.taskId == cleanRun)) ||
                (!cleanTask.isEmpty && (k == cleanTask || v.taskId == cleanTask || v.runId == cleanTask)) {
                keysToRemove.append(k)
            }
        }
        for k in keysToRemove {
            state.detachedRuns.removeValue(forKey: k)
            state.detachedRunOrder.removeAll { $0 == k }
        }
    }

    static func markTaskFinished(
        runId: String?,
        taskId: String?,
        terminalStatus: String,
        errorText: String = "",
        conversationId: String = "",
        in state: inout AgentSessionState
    ) {
        let cleanRun = runId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let cleanTask = taskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let detached = findDetachedRun(in: state, runId: cleanRun, taskId: cleanTask)
        let effRun = !cleanRun.isEmpty ? cleanRun : (detached?.runId ?? "")
        let effTask = !cleanTask.isEmpty ? cleanTask : (detached?.taskId ?? "")
        guard !effRun.isEmpty || !effTask.isEmpty else { return }

        removeDetachedRun(runId: effRun, taskId: effTask, in: &state)
        if let detached {
            removeDetachedRun(runId: detached.runId, taskId: detached.taskId, in: &state)
        }
        let cleanConv = conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanErr = errorText.trimmingCharacters(in: .whitespacesAndNewlines)
        var resolvedConv = cleanConv.isEmpty ? (detached?.conversationId.trimmingCharacters(in: .whitespacesAndNewlines) ?? "") : cleanConv
        var isWorkerTask = false
        var matchedBackgroundTask = detached != nil
        for idx in state.tasks.indices {
            let t = state.tasks[idx]
            let matches = (!effTask.isEmpty && (t.taskId == effTask || t.runId == effTask)) ||
                (!effRun.isEmpty && (t.runId == effRun || t.taskId == effRun)) ||
                (detached != nil && (t.taskId == detached!.taskId || t.runId == detached!.runId))
            if matches {
                matchedBackgroundTask = true
                if t.crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "worker" {
                    isWorkerTask = true
                }
                state.tasks[idx].status = terminalStatus
                if state.tasks[idx].conversationId.isEmpty && !cleanConv.isEmpty {
                    state.tasks[idx].conversationId = cleanConv
                }
                if resolvedConv.isEmpty {
                    resolvedConv = state.tasks[idx].conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
                }
                state.tasks[idx].pendingApproval = nil
                state.tasks[idx].pendingQuestion = nil
                if terminalStatus == AgentCockpitPolicy.taskStatusError && !cleanErr.isEmpty {
                    state.tasks[idx].error = cleanErr
                }
            }
        }
        let fgConv = state.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        if matchedBackgroundTask &&
            !isWorkerTask &&
            !resolvedConv.isEmpty &&
            resolvedConv != fgConv &&
            (terminalStatus == AgentCockpitPolicy.taskStatusDone || terminalStatus == AgentCockpitPolicy.taskStatusError) {
            state.unreadDoneConversationIds.insert(resolvedConv)
        }
    }

    static func updateBackgroundTaskPromptState(
        runId: String?,
        taskId: String?,
        agentId: String?,
        conversationId: String,
        approval: AgentApprovalRequest?,
        question: AgentQuestionRequest?,
        resolvedApprovalId: String?,
        resolvedQuestionId: String?,
        in state: inout AgentSessionState
    ) {
        let cleanRun = runId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let cleanTask = taskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let detached = findDetachedRun(in: state, runId: cleanRun, taskId: cleanTask)
        let effRun = !cleanRun.isEmpty ? cleanRun : (detached?.runId ?? "")
        let effTask = !cleanTask.isEmpty ? cleanTask : (detached?.taskId ?? effRun)
        guard !effRun.isEmpty || !effTask.isEmpty else { return }

        let matchedIdx = state.tasks.firstIndex { t in
            (!effTask.isEmpty && (t.taskId == effTask || t.runId == effTask)) ||
                (!effRun.isEmpty && (t.runId == effRun || t.taskId == effRun))
        }
        var targetIdx: Int
        if let matchedIdx {
            targetIdx = matchedIdx
        } else if approval != nil || question != nil {
            let cleanConv = conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
            let created = AgentTaskSummary(
                taskId: effTask.isEmpty ? effRun : effTask,
                runId: effRun,
                agentId: agentId ?? detached?.agentId ?? state.selectedAgentId,
                agentName: detached?.agentName ?? "",
                cwd: detached?.cwd ?? state.selectedCwd,
                conversationId: cleanConv.isEmpty ? (detached?.conversationId ?? "") : cleanConv,
                title: AgentTitleSanitizer.sanitize(detached?.prompt ?? "", conversationId: cleanConv),
                status: AgentCockpitPolicy.taskStatusRunning,
                createdAt: Wire.nowSeconds(),
                updatedAt: Wire.nowSeconds()
            )
            state.tasks.insert(created, at: 0)
            targetIdx = 0
        } else {
            return
        }
        if !conversationId.isEmpty && state.tasks[targetIdx].conversationId.isEmpty {
            state.tasks[targetIdx].conversationId = conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        }
        if let approval {
            state.tasks[targetIdx].pendingApproval = approval
            state.tasks[targetIdx].status = AgentCockpitPolicy.taskStatusAwaitingApproval
        }
        if let question {
            state.tasks[targetIdx].pendingQuestion = question
            if state.tasks[targetIdx].pendingApproval == nil {
                state.tasks[targetIdx].status = AgentCockpitPolicy.taskStatusAwaitingInput
            }
        }
        if let resolvedApprovalId, state.tasks[targetIdx].pendingApproval?.id == resolvedApprovalId {
            state.tasks[targetIdx].pendingApproval = nil
        }
        if let resolvedQuestionId, state.tasks[targetIdx].pendingQuestion?.id == resolvedQuestionId {
            state.tasks[targetIdx].pendingQuestion = nil
        }
        if (resolvedApprovalId != nil || resolvedQuestionId != nil) &&
            state.tasks[targetIdx].pendingApproval == nil &&
            state.tasks[targetIdx].pendingQuestion == nil &&
            isActiveTaskStatus(state.tasks[targetIdx].status) {
            state.tasks[targetIdx].status = AgentCockpitPolicy.taskStatusRunning
        }
        state.tasks[targetIdx].updatedAt = Wire.nowSeconds()
    }

    static func mergeFinishedTurnWithDiskHistory(
        restored: [AgentChatMessage],
        existingMessages: [AgentChatMessage]
    ) -> [AgentChatMessage] {
        let existingUser = existingMessages.first(where: { $0.role == .user })
        let existingAssistant = existingMessages.last(where: { $0.role == .assistant })
        let hasMeaningfulAssistant: Bool
        if let asst = existingAssistant {
            hasMeaningfulAssistant = !asst.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ||
                !asst.thinking.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ||
                !asst.tools.isEmpty ||
                !(asst.error?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true) ||
                asst.isCancelled
        } else {
            hasMeaningfulAssistant = false
        }
        if !hasMeaningfulAssistant {
            if !restored.isEmpty, let existingUser, !existingUser.attachments.isEmpty {
                var out = restored
                if let matchIdx = out.lastIndex(where: {
                    $0.role == .user && promptsMatchActiveTurn(histUserText: $0.text, activePrompt: existingUser.text)
                }), out[matchIdx].attachments.isEmpty {
                    out[matchIdx].attachments = existingUser.attachments
                }
                return out
            }
            return restored
        }
        var settledAssistant = existingAssistant!
        let failed = settledAssistant.isCancelled || !(settledAssistant.error?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
        settledAssistant.isStreaming = false
        settledAssistant.activePhase = ""
        settledAssistant.statusText = ""
        for tIdx in settledAssistant.tools.indices where settledAssistant.tools[tIdx].status == .running {
            settledAssistant.tools[tIdx].status = failed ? .failed : .succeeded
        }
        let lastUserIdx = restored.lastIndex(where: { $0.role == .user })
        let matchesDiskTailUser: Bool
        if let lastUserIdx {
            matchesDiskTailUser = (existingUser == nil) ||
                promptsMatchActiveTurn(histUserText: restored[lastUserIdx].text, activePrompt: existingUser!.text)
        } else {
            matchesDiskTailUser = false
        }
        if let lastUserIdx, matchesDiskTailUser {
            let diskTailAssistants = restored[(lastUserIdx + 1)...]
            let diskHasSettledReply = diskTailAssistants.contains {
                $0.role == .assistant &&
                    !$0.isStreaming &&
                    (!$0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ||
                        !$0.thinking.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ||
                        !$0.tools.isEmpty)
            }
            if diskHasSettledReply {
                var out = restored
                if let existingUser, !existingUser.attachments.isEmpty, out[lastUserIdx].attachments.isEmpty {
                    out[lastUserIdx].attachments = existingUser.attachments
                }
                if let lastAsstIdx = out.lastIndex(where: { $0.role == .assistant }), lastAsstIdx > lastUserIdx {
                    if (out[lastAsstIdx].error?.isEmpty ?? true),
                       let err = settledAssistant.error, !err.isEmpty {
                        out[lastAsstIdx].error = err
                    } else if !out[lastAsstIdx].isCancelled && settledAssistant.isCancelled {
                        out[lastAsstIdx].isCancelled = true
                    }
                }
                return out
            }
            var prefix = Array(restored.prefix(lastUserIdx + 1))
            if let existingUser, !existingUser.attachments.isEmpty, prefix[lastUserIdx].attachments.isEmpty {
                prefix[lastUserIdx].attachments = existingUser.attachments
            }
            prefix.append(settledAssistant)
            return prefix
        }
        var out = stripTrailingPartialHistoryAssistant(restored, stripTrailingStreamingAssistant: false)
        if var userBubble = existingUser {
            userBubble.isStreaming = false
            out.append(userBubble)
        }
        out.append(settledAssistant)
        return out
    }

    static func recoverFromTaskNotFound(
        runId: String?,
        taskId: String?,
        resolvedError: String,
        in state: inout AgentSessionState
    ) {
        let rawRun = runId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let rawTask = taskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let activeRun = state.activeRunId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let activeTask = state.activeTaskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let cleanRun = !rawRun.isEmpty ? rawRun : (!activeRun.isEmpty ? activeRun : (!rawTask.isEmpty ? rawTask : activeTask))
        let cleanTask = !rawTask.isEmpty ? rawTask : (!activeTask.isEmpty ? activeTask : cleanRun)
        let detached = findDetachedRun(in: state, runId: cleanRun, taskId: cleanTask)

        removeDetachedRun(runId: cleanRun, taskId: cleanTask, in: &state)
        if let detached {
            removeDetachedRun(runId: detached.runId, taskId: detached.taskId, in: &state)
        }
        state.tasks.removeAll { t in
            (!cleanTask.isEmpty && (t.taskId == cleanTask || t.runId == cleanTask)) ||
                (!cleanRun.isEmpty && (t.runId == cleanRun || t.taskId == cleanRun)) ||
                (detached != nil && (t.taskId == detached!.taskId || t.runId == detached!.runId))
        }
        if !cleanRun.isEmpty {
            AgentStreamReducer.recordDiscardedRunIdInternal(cleanRun, in: &state)
        }
        if !cleanTask.isEmpty && cleanTask != cleanRun {
            AgentStreamReducer.recordDiscardedRunIdInternal(cleanTask, in: &state)
        }
        let hasHistMessages = state.messages.contains { msg in
            if msg.id == "hist-live" { return true }
            guard msg.id.hasPrefix("hist-"), let n = Int(msg.id.dropFirst(5)) else { return false }
            return n > 0
        }
        if hasHistMessages {
            let histUsers = state.messages.filter { $0.id.hasPrefix("hist-") && $0.role == .user }
            var emptyPlaceholderRunIds = Set<String>()
            for msg in state.messages where msg.role == .assistant && !msg.runId.isEmpty {
                let matchesRun = cleanRun.isEmpty || msg.runId == cleanRun
                let isEmptyPlaceholder = msg.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
                    msg.thinking.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
                    msg.tools.isEmpty &&
                    (msg.error?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
                if matchesRun && isEmptyPlaceholder {
                    emptyPlaceholderRunIds.insert(msg.runId)
                }
            }
            var nextMessages: [AgentChatMessage] = []
            for var msg in state.messages {
                if msg.role == .assistant && emptyPlaceholderRunIds.contains(msg.runId) {
                    continue
                }
                if msg.role == .user &&
                    emptyPlaceholderRunIds.contains(msg.runId) &&
                    (histUsers.isEmpty || histUsers.contains(where: { promptsMatchActiveTurn(histUserText: $0.text, activePrompt: msg.text) })) {
                    continue
                }
                if msg.isStreaming || msg.tools.contains(where: { $0.status == .running }) {
                    msg.isStreaming = false
                    msg.activePhase = ""
                    msg.statusText = ""
                    for tIdx in msg.tools.indices where msg.tools[tIdx].status == .running {
                        msg.tools[tIdx].status = .succeeded
                    }
                }
                nextMessages.append(msg)
            }
            state.messages = nextMessages
        } else {
            for idx in state.messages.indices {
                let matchesTarget = state.messages[idx].isStreaming ||
                    (!cleanRun.isEmpty && state.messages[idx].runId == cleanRun && state.messages[idx].role == .assistant)
                if matchesTarget {
                    state.messages[idx].isStreaming = false
                    state.messages[idx].activePhase = ""
                    state.messages[idx].statusText = ""
                    for tIdx in state.messages[idx].tools.indices where state.messages[idx].tools[tIdx].status == .running {
                        state.messages[idx].tools[tIdx].status = .failed
                    }
                }
            }
        }
        state.activeRunId = nil
        state.activeTaskId = nil
        state.awaitingReattachReplay = false
        state.pendingApproval = nil
        state.pendingQuestion = nil
        state.isLoadingTasks = false
        let keepCleanHistory = hasHistMessages || !state.conversationId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        if keepCleanHistory {
            state.errorBanner = nil
        } else {
            state.errorBanner = resolvedError
        }
    }

    static func unignoreRunIds(_ ids: [String], in state: inout AgentSessionState) {
        for raw in ids {
            let clean = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !clean.isEmpty else { continue }
            state.discardedRunIds.remove(clean)
            state.discardedRunOrder.removeAll { $0 == clean }
        }
    }

    static func detachActiveRunInPlace(_ state: inout AgentSessionState) {
        state.awaitingReattachReplay = false
        state.pendingApproval = nil
        state.pendingQuestion = nil
        guard let active = state.activeRunId?.trimmingCharacters(in: .whitespacesAndNewlines),
              !active.isEmpty else {
            return
        }
        let userMsg = state.messages.last(where: { $0.role == .user && $0.runId == active })
        let asstMsg = state.messages.last(where: { $0.role == .assistant && $0.runId == active })
        let activeTask = state.activeTaskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let prev = findDetachedRun(in: state, runId: active, taskId: activeTask)
        let resolvedAgentId: String
        if let aid = asstMsg?.agentId, !aid.isEmpty {
            resolvedAgentId = aid
        } else if !state.selectedAgentId.isEmpty {
            resolvedAgentId = state.selectedAgentId
        } else {
            resolvedAgentId = prev?.agentId ?? ""
        }
        let resolvedAgentName: String
        if let aname = asstMsg?.agentName, !aname.isEmpty {
            resolvedAgentName = aname
        } else if let found = state.agents.first(where: { $0.id == resolvedAgentId }), !found.name.isEmpty {
            resolvedAgentName = found.name
        } else if let pname = prev?.agentName, !pname.isEmpty {
            resolvedAgentName = pname
        } else {
            resolvedAgentName = resolvedAgentId
        }
        let prompt = (userMsg?.text.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 }
            ?? prev?.prompt
            ?? ""
        let attachments: [AgentAttachmentItem]
        if let userAtts = userMsg?.attachments, !userAtts.isEmpty {
            attachments = userAtts
        } else {
            attachments = prev?.attachments ?? []
        }
        let detached = AgentDetachedRun(
            runId: active,
            taskId: !activeTask.isEmpty ? activeTask : (prev?.taskId ?? active),
            agentId: resolvedAgentId,
            agentName: resolvedAgentName,
            cwd: !state.selectedCwd.isEmpty ? state.selectedCwd : (prev?.cwd ?? ""),
            conversationId: !state.conversationId.isEmpty ? state.conversationId : (prev?.conversationId ?? ""),
            prompt: prompt,
            attachments: attachments,
            startedAt: asstMsg?.startedAt ?? prev?.startedAt ?? Date()
        )
        recordDetachedRun(detached, in: &state)
        AgentStreamReducer.recordDiscardedRunIdInternal(active, in: &state)
        if !activeTask.isEmpty && activeTask != active {
            AgentStreamReducer.recordDiscardedRunIdInternal(activeTask, in: &state)
        }
        if let idx = state.messages.lastIndex(where: { $0.role == .assistant && $0.runId == active }) {
            state.messages[idx].isStreaming = false
            state.messages[idx].activePhase = ""
            state.messages[idx].statusText = ""
            for tIdx in state.messages[idx].tools.indices where state.messages[idx].tools[tIdx].status == .running {
                state.messages[idx].tools[tIdx].status = .succeeded
            }
        }
        state.activeRunId = nil
        state.awaitingReattachReplay = false
    }

    static func onBackgroundConversationDiscovered(
        runId: String?,
        taskId: String?,
        agentId: String?,
        cwd: String?,
        conversationId: String,
        titleHint: String = "",
        updatedAtSec: Int64 = 0,
        in state: inout AgentSessionState
    ) {
        let conv = conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !conv.isEmpty else { return }
        var detached = findDetachedRun(in: state, runId: runId, taskId: taskId)
        if var updatedDetached = detached {
            updatedDetached.conversationId = conv
            if updatedDetached.agentId.isEmpty, let aid = agentId?.trimmingCharacters(in: .whitespacesAndNewlines), !aid.isEmpty {
                updatedDetached.agentId = aid
            }
            if updatedDetached.cwd.isEmpty, let c = cwd?.trimmingCharacters(in: .whitespacesAndNewlines), !c.isEmpty {
                updatedDetached.cwd = c
            }
            recordDetachedRun(updatedDetached, in: &state)
            detached = updatedDetached
        }
        let cleanRun = runId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let cleanTask = taskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let matchedIdx = state.tasks.firstIndex { t in
            (!cleanTask.isEmpty && t.taskId == cleanTask) ||
                (!cleanRun.isEmpty && (t.runId == cleanRun || t.taskId == cleanRun))
        }
        if let matchedIdx, state.tasks[matchedIdx].crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "worker" {
            return
        }
        if let matchedIdx, state.tasks[matchedIdx].conversationId != conv {
            state.tasks[matchedIdx].conversationId = conv
        }
        let matchedTask = matchedIdx.map { state.tasks[$0] }
        let effAgentId: String
        if let aid = agentId?.trimmingCharacters(in: .whitespacesAndNewlines), !aid.isEmpty {
            effAgentId = aid
        } else if let daid = detached?.agentId, !daid.isEmpty {
            effAgentId = daid
        } else if let taid = matchedTask?.agentId, !taid.isEmpty {
            effAgentId = taid
        } else {
            effAgentId = state.selectedAgentId
        }
        let effCwd: String
        if let c = cwd?.trimmingCharacters(in: .whitespacesAndNewlines), !c.isEmpty {
            effCwd = c
        } else if let dc = detached?.cwd, !dc.isEmpty {
            effCwd = dc
        } else if let tc = matchedTask?.cwd, !tc.isEmpty {
            effCwd = tc
        } else {
            effCwd = state.selectedCwd
        }
        let cleanHint = AgentTitleSanitizer.sanitize(titleHint, conversationId: conv)
        let rawTitle: String
        if !cleanHint.isEmpty {
            rawTitle = cleanHint
        } else {
            let fromDetached = AgentTitleSanitizer.sanitize(detached?.prompt ?? "", conversationId: conv)
            rawTitle = !fromDetached.isEmpty
                ? fromDetached
                : AgentTitleSanitizer.sanitize(matchedTask?.title ?? "", conversationId: conv)
        }
        let ts = updatedAtSec > 0 ? updatedAtSec : Wire.nowSeconds()
        upsertRecentSession(
            agentId: effAgentId,
            cwd: effCwd,
            conversationId: conv,
            title: rawTitle,
            updatedAt: ts,
            in: &state
        )
    }

    static func upsertRecentSession(
        agentId: String,
        cwd: String,
        conversationId: String,
        title: String,
        updatedAt: Int64,
        in state: inout AgentSessionState
    ) {
        let conv = conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !conv.isEmpty else { return }
        let ag = agentId.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanCwd = cwd.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanTitle = AgentTitleSanitizer.sanitize(title, conversationId: conv)
        if let idx = state.recentSessions.firstIndex(where: { item in
            item.conversationId.trimmingCharacters(in: .whitespacesAndNewlines) == conv &&
                (ag.isEmpty || item.agentId.isEmpty || item.agentId.caseInsensitiveCompare(ag) == .orderedSame)
        }) {
            if state.recentSessions[idx].agentId.isEmpty {
                state.recentSessions[idx].agentId = ag
            }
            if state.recentSessions[idx].cwd.isEmpty {
                state.recentSessions[idx].cwd = cleanCwd
            }
            let existingClean = AgentTitleSanitizer.sanitize(state.recentSessions[idx].title, conversationId: conv)
            if existingClean.isEmpty && !cleanTitle.isEmpty {
                state.recentSessions[idx].title = cleanTitle
            }
            if updatedAt > state.recentSessions[idx].updatedAt {
                state.recentSessions[idx].updatedAt = updatedAt
            }
        } else {
            state.recentSessions.append(
                AgentHistoryItem(
                    agentId: ag,
                    cwd: cleanCwd,
                    conversationId: conv,
                    title: cleanTitle,
                    updatedAt: updatedAt
                )
            )
        }
        state.recentSessions = AgentStreamReducer.sortHistoryPinnedFirst(state.recentSessions)
    }

    static func stripTrailingPartialHistoryAssistant(
        _ messages: [AgentChatMessage],
        stripTrailingStreamingAssistant: Bool
    ) -> [AgentChatMessage] {
        var out = messages.filter { $0.id != "hist-live" }
        if stripTrailingStreamingAssistant {
            while let last = out.last {
                let isHistPartial = last.runId.isEmpty &&
                    last.role == .assistant &&
                    (last.isStreaming || last.tools.contains(where: { $0.status == .running }))
                if isHistPartial {
                    out.removeLast()
                } else {
                    break
                }
            }
        }
        for idx in out.indices where out[idx].runId.isEmpty {
            if out[idx].isStreaming || out[idx].tools.contains(where: { $0.status == .running }) {
                out[idx].isStreaming = false
                out[idx].activePhase = ""
                out[idx].statusText = ""
                for tIdx in out[idx].tools.indices where out[idx].tools[tIdx].status == .running {
                    out[idx].tools[tIdx].status = .succeeded
                }
            }
        }
        return out
    }

    static func promptsMatchActiveTurn(histUserText: String, activePrompt: String) -> Bool {
        let normHist = histUserText.replacingOccurrences(of: "\r\n", with: "\n")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        let normActive = activePrompt.replacingOccurrences(of: "\r\n", with: "\n")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard !normHist.isEmpty, !normActive.isEmpty else { return false }
        if normHist == normActive { return true }
        let collapsedHist = collapseWhitespace(normHist)
        let collapsedActive = collapseWhitespace(normActive)
        if collapsedHist == collapsedActive { return true }
        let truncatedPrefix: String
        if collapsedActive.hasSuffix("...") {
            truncatedPrefix = String(collapsedActive.dropLast(3)).trimmingCharacters(in: .whitespaces)
        } else if collapsedActive.hasSuffix("…") {
            truncatedPrefix = String(collapsedActive.dropLast(1)).trimmingCharacters(in: .whitespaces)
        } else {
            truncatedPrefix = ""
        }
        if truncatedPrefix.count >= 16 && collapsedHist.hasPrefix(truncatedPrefix) {
            return true
        }
        return normActive.count >= 16 && normHist.contains(normActive)
    }

    static func hydrateActiveTaskTurn(
        priorMessages: [AgentChatMessage],
        existingActiveTurn: [AgentChatMessage],
        targetRun: String,
        agentId: String,
        agentName: String,
        taskTitle: String,
        taskCreatedAtSec: Int64,
        pendingApproval: AgentApprovalRequest?,
        pendingQuestion: AgentQuestionRequest?,
        detached: AgentDetachedRun?
    ) -> [AgentChatMessage] {
        let existingUser = existingActiveTurn.first(where: { $0.role == .user })
        let existingAssistant = existingActiveTurn.last(where: { $0.role == .assistant })
        let nonDefaultTaskTitle = AgentTitleSanitizer.sanitize(taskTitle, maxChars: 0)
        let promptText: String
        if let dp = detached?.prompt.trimmingCharacters(in: .whitespacesAndNewlines), !dp.isEmpty {
            promptText = dp
        } else if let ep = existingUser?.text.trimmingCharacters(in: .whitespacesAndNewlines), !ep.isEmpty {
            promptText = ep
        } else {
            promptText = nonDefaultTaskTitle
        }
        let attachments: [AgentAttachmentItem]
        if let da = detached?.attachments, !da.isEmpty {
            attachments = da
        } else {
            attachments = existingUser?.attachments ?? []
        }

        var prefixOut = priorMessages
        let reuseTrailingHistUser: Bool
        if let lastPrior = prefixOut.last, lastPrior.role == .user {
            reuseTrailingHistUser = promptText.isEmpty || promptsMatchActiveTurn(histUserText: lastPrior.text, activePrompt: promptText)
        } else {
            reuseTrailingHistUser = false
        }

        if reuseTrailingHistUser {
            let lastIdx = prefixOut.count - 1
            if prefixOut[lastIdx].attachments.isEmpty && !attachments.isEmpty {
                prefixOut[lastIdx].attachments = attachments
            }
        } else if !promptText.isEmpty || !attachments.isEmpty {
            if var userBubble = existingUser {
                if !promptText.isEmpty { userBubble.text = promptText }
                if !attachments.isEmpty { userBubble.attachments = attachments }
                userBubble.isStreaming = false
                prefixOut.append(userBubble)
            } else {
                prefixOut.append(
                    AgentChatMessage(
                        id: "\(targetRun)-user",
                        runId: targetRun,
                        role: .user,
                        text: promptText,
                        attachments: attachments,
                        isStreaming: false
                    )
                )
            }
        }

        let resolvedStartedAt: Date = existingAssistant?.startedAt
            ?? detached?.startedAt
            ?? (taskCreatedAtSec > 0 ? Date(timeIntervalSince1970: TimeInterval(taskCreatedAtSec)) : Date())
        let effAgentId = (existingAssistant?.agentId.isEmpty == false) ? existingAssistant!.agentId : agentId
        let effAgentName = (existingAssistant?.agentName.isEmpty == false)
            ? existingAssistant!.agentName
            : (agentName.isEmpty ? effAgentId : agentName)

        if var asst = existingAssistant {
            asst.agentId = effAgentId
            asst.agentName = effAgentName
            asst.startedAt = resolvedStartedAt
            asst.isStreaming = true
            asst.isCancelled = false
            if asst.statusText == AgentStreamReducer.reconnectingBackgroundStatusText {
                asst.statusText = ""
            }
            if let apr = pendingApproval {
                AgentStreamReducer.upsertApproval(apr, in: &asst)
            }
            if let q = pendingQuestion {
                AgentStreamReducer.upsertQuestion(q, in: &asst)
            }
            prefixOut.append(asst)
        } else {
            var created = AgentChatMessage(
                id: targetRun,
                runId: targetRun,
                role: .assistant,
                isStreaming: true,
                agentId: effAgentId,
                agentName: effAgentName,
                activePhase: "starting",
                startedAt: resolvedStartedAt
            )
            if let apr = pendingApproval {
                AgentStreamReducer.upsertApproval(apr, in: &created)
            }
            if let q = pendingQuestion {
                AgentStreamReducer.upsertQuestion(q, in: &created)
            }
            prefixOut.append(created)
        }

        return prefixOut
    }

    private static func collapseWhitespace(_ raw: String) -> String {
        raw.split(whereSeparator: { $0.isWhitespace }).joined(separator: " ")
    }

    private static func truncateHistoryTitle(_ raw: String, maxChars: Int = 80) -> String {
        let single = collapseWhitespace(raw)
        if single.count <= maxChars { return single }
        return String(single.prefix(maxChars)) + "..."
    }
}
