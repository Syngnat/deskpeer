import Foundation

public enum AgentCrewPolicy {
    public static let defaultMaxParallel = 4
    public static let minMaxParallel = 1
    public static let maxMaxParallel = 6
    public static let maxAllowedAgents = 14
    public static let maxCrewHistory = 32
    public static let twoTapConfirmWindowMs: Int64 = 4000

    public static let statusPlanning = "planning"
    public static let statusWaitingWorkers = "waiting_workers"
    public static let statusWakingBrain = "waking_brain"
    public static let statusReviewing = "reviewing"
    public static let statusNeedsYou = "needs_you"
    public static let statusReadyToApply = "ready_to_apply"
    public static let statusApplied = "applied"
    public static let statusFailed = "failed"
    public static let statusCancelled = "cancelled"

    public static let taskPending = "pending"
    public static let taskReady = "ready"
    public static let taskDispatched = "dispatched"
    public static let taskCompleted = "completed"
    public static let taskFailed = "failed"
    public static let taskBlocked = "blocked"

    public static let workerRunning = "running"
    public static let workerDormant = "dormant"
    public static let workerExited = "exited"

    public static let gateOpen = "open"
    public static let gateResolved = "resolved"

    public static let actionCancel = "cancel"
    public static let actionStopWorker = "stop_worker"
    public static let actionKeepOpen = "keep_open"
    public static let actionRelease = "release"
    public static let actionMergeCheck = "merge_check"
    public static let actionApplyIntegration = "apply_integration"
    public static let actionDiscard = "discard"

    public static func localizedStatus(_ raw: String) -> String {
        switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case statusPlanning:
            return CoreL10n.t("规划拆解中")
        case statusWaitingWorkers:
            return CoreL10n.t("休眠等待子任务 (0 Token)")
        case statusWakingBrain:
            return CoreL10n.t("唤醒主脑汇总")
        case statusReviewing:
            return CoreL10n.t("审查合并中")
        case statusNeedsYou:
            return CoreL10n.t("待你决策")
        case statusReadyToApply:
            return CoreL10n.t("预集成就绪")
        case statusApplied:
            return CoreL10n.t("已应用到工作区")
        case statusFailed:
            return CoreL10n.t("协同失败")
        case statusCancelled:
            return CoreL10n.t("已停止协同")
        default:
            return raw.isEmpty ? CoreL10n.t("智脑协同") : raw
        }
    }

    public static func localizedTaskStatus(_ raw: String) -> String {
        switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case taskPending:
            return CoreL10n.t("待前置")
        case taskReady:
            return CoreL10n.t("就绪")
        case taskDispatched:
            return CoreL10n.t("执行中")
        case taskCompleted:
            return CoreL10n.t("已完成")
        case taskFailed:
            return CoreL10n.t("失败")
        case taskBlocked:
            return CoreL10n.t("受阻")
        default:
            return raw
        }
    }
}

public enum AgentCrewReducer {
    private static let computeActiveStatuses: Set<String> = [
        AgentCrewPolicy.statusPlanning,
        AgentCrewPolicy.statusWaitingWorkers,
        AgentCrewPolicy.statusWakingBrain,
        AgentCrewPolicy.statusReviewing,
    ]

    private static let terminalStatuses: Set<String> = [
        AgentCrewPolicy.statusApplied,
        AgentCrewPolicy.statusFailed,
        AgentCrewPolicy.statusCancelled,
    ]

    public static func clampMaxParallel(_ value: Int) -> Int {
        if value <= 0 { return AgentCrewPolicy.defaultMaxParallel }
        return min(AgentCrewPolicy.maxMaxParallel, max(AgentCrewPolicy.minMaxParallel, value))
    }

    public static func parseCrewSlashGoal(_ rawPrompt: String) -> String? {
        let normalized = AgentSlashCommand.normalizeSlashInput(rawPrompt)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard !normalized.isEmpty else { return nil }
        if normalized.caseInsensitiveCompare("/crew") == .orderedSame {
            return ""
        }
        if normalized.count > 5 {
            let prefixEnd = normalized.index(normalized.startIndex, offsetBy: 5)
            let head = String(normalized[..<prefixEnd])
            let sep = normalized[prefixEnd]
            if head.caseInsensitiveCompare("/crew") == .orderedSame && sep.isWhitespace {
                return String(normalized[normalized.index(after: prefixEnd)...])
                    .trimmingCharacters(in: .whitespacesAndNewlines)
            }
        }
        return nil
    }

    public static func isCrewComputeActive(_ crew: AgentCrewRunSummary?) -> Bool {
        guard let crew else { return false }
        let st = crew.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return computeActiveStatuses.contains(st)
    }

    public static func isCrewTerminal(_ status: String?) -> Bool {
        let st = (status ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return terminalStatuses.contains(st)
    }

    public static func isCrewRunningOnThread(_ crew: AgentCrewRunSummary?) -> Bool {
        guard let crew, !crew.crewId.isEmpty else { return false }
        return !isCrewTerminal(crew.status)
    }

    public static func isCrewReadyToApply(_ crew: AgentCrewRunSummary?) -> Bool {
        guard let crew, !isCrewTerminal(crew.status) else { return false }
        let st = crew.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return st == AgentCrewPolicy.statusReadyToApply ||
            (crew.mergeClean && !crew.integrationPath.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
    }

    public static func completedTaskCount(_ crew: AgentCrewRunSummary) -> Int {
        crew.tasks.filter {
            $0.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == AgentCrewPolicy.taskCompleted
        }.count
    }

    public static func openGates(_ crew: AgentCrewRunSummary?) -> [AgentCrewGate] {
        guard let crew else { return [] }
        return crew.gates.filter { gate in
            let st = gate.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            return !gate.gateId.isEmpty && (st.isEmpty || st == AgentCrewPolicy.gateOpen)
        }
    }

    public static func workersWithPendingApproval(_ crew: AgentCrewRunSummary?) -> [AgentCrewWorker] {
        guard let crew else { return [] }
        return crew.workers.filter { worker in
            guard let ap = worker.pendingApproval else { return false }
            return !ap.id.isEmpty && ap.decision.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        }
    }

    public static func workersWithPendingQuestion(_ crew: AgentCrewRunSummary?) -> [AgentCrewWorker] {
        guard let crew else { return [] }
        return crew.workers.filter { worker in
            guard let q = worker.pendingQuestion else { return false }
            let st = q.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            return !q.id.isEmpty && (st.isEmpty || st == "pending")
        }
    }

    public static func effectiveNeedsYouCount(_ crew: AgentCrewRunSummary?) -> Int {
        guard let crew else { return 0 }
        let computed = openGates(crew).count +
            workersWithPendingApproval(crew).count +
            workersWithPendingQuestion(crew).count
        return max(crew.needsYouCount, computed)
    }

    public static func shouldTriggerNeedsYouHaptic(prevCount: Int, nextCount: Int) -> Bool {
        nextCount > 0 && nextCount > prevCount
    }

    public static func selectableStreamAgents(_ agents: [AgentDescriptor]) -> [AgentDescriptor] {
        agents.filter { $0.isSelectable && $0.supportsStream }
    }

    public static func sanitizeAllowedAgents(_ selected: [String], agents: [AgentDescriptor]) -> [String] {
        guard !selected.isEmpty else { return [] }
        let validIds: Set<String>? = agents.isEmpty ? nil : Set(selectableStreamAgents(agents).map(\.id))
        var seen = Set<String>()
        var out: [String] = []
        for raw in selected {
            let id = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !id.isEmpty else { continue }
            if validIds == nil || validIds!.contains(id) {
                if seen.insert(id).inserted {
                    out.append(id)
                    if out.count >= AgentCrewPolicy.maxAllowedAgents { break }
                }
            }
        }
        return out
    }

    @discardableResult
    public static func reduce(message: AgentMessage, state: inout AgentSessionState) -> Bool {
        let msgType = message.type.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        switch msgType {
        case AgentMessage.typeCrewSnapshot:
            guard let summary = message.crew, !summary.crewId.isEmpty else { return true }
            state.crewHistory = upsertCrewList(existing: state.crewHistory, incoming: [summary])
            let shouldAdopt = state.activeCrew == nil ||
                state.activeCrew?.crewId == summary.crewId ||
                isCrewTerminal(state.activeCrew?.status) ||
                matchesCrewContext(state: state, summary: summary)
            let prevStatus = state.activeCrew?.status
            if shouldAdopt {
                state.activeCrew = summary
                if state.conversationId.isEmpty && !summary.conversationId.isEmpty {
                    state.conversationId = summary.conversationId
                }
                if !summary.coordinatorTaskId.isEmpty,
                   (state.activeTaskId ?? "").isEmpty || state.activeTaskId == state.activeRunId {
                    state.activeTaskId = summary.coordinatorTaskId
                }
            }
            if let steerId = state.steerTargetDispatchId,
               state.activeCrew?.workers.contains(where: { $0.dispatchId == steerId }) != true {
                state.steerTargetDispatchId = nil
            }
            if prevStatus != state.activeCrew?.status {
                state.armedCrewAction = ""
                state.armedCrewActionAtMs = 0
            }
            state.errorBanner = nil
            let lowerStatus = summary.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let brainParkedOrDone = isCrewTerminal(lowerStatus) ||
                lowerStatus == AgentCrewPolicy.statusWaitingWorkers ||
                lowerStatus == AgentCrewPolicy.statusNeedsYou ||
                lowerStatus == AgentCrewPolicy.statusReadyToApply
            if shouldAdopt, brainParkedOrDone, let activeRun = state.activeRunId, !activeRun.isEmpty {
                let belongsToCrew = state.crewModeEnabled ||
                    prevStatus != nil ||
                    activeRun == summary.coordinatorTaskId ||
                    activeRun == summary.crewId ||
                    state.activeTaskId == summary.coordinatorTaskId
                if belongsToCrew {
                    let isCancelled = lowerStatus == AgentCrewPolicy.statusCancelled
                    let isFailed = lowerStatus == AgentCrewPolicy.statusFailed
                    state.activeRunId = nil
                    for idx in state.messages.indices where state.messages[idx].role == .assistant && (state.messages[idx].runId == activeRun || state.messages[idx].isStreaming) {
                        state.messages[idx].isStreaming = false
                        state.messages[idx].activePhase = ""
                        state.messages[idx].statusText = ""
                        if isCancelled { state.messages[idx].isCancelled = true }
                        if isFailed && !summary.error.isEmpty && (state.messages[idx].error?.isEmpty ?? true) {
                            state.messages[idx].error = summary.error
                        }
                    }
                }
            }
            return true

        case AgentMessage.typeCrewListResult:
            let incoming = (message.crews ?? []).filter { !$0.crewId.isEmpty }
            state.crewHistory = upsertCrewList(existing: state.crewHistory, incoming: incoming)
            state.activeCrew = resolveActiveCrew(state: state, incoming: incoming, mergedHistory: state.crewHistory)
            if let steerId = state.steerTargetDispatchId,
               state.activeCrew?.workers.contains(where: { $0.dispatchId == steerId }) != true {
                state.steerTargetDispatchId = nil
            }
            return true

        default:
            return false
        }
    }

    public static func applyCatalog(_ catalog: AgentCatalog, to state: inout AgentSessionState) {
        state.supportsCrew = catalog.supportsCrew
        state.crewAllowedAgents = sanitizeAllowedAgents(state.crewAllowedAgents, agents: catalog.agents)
        let incoming = catalog.activeCrews.filter { !$0.crewId.isEmpty }
        if !incoming.isEmpty {
            state.crewHistory = upsertCrewList(existing: state.crewHistory, incoming: incoming)
            state.activeCrew = resolveActiveCrew(state: state, incoming: incoming, mergedHistory: state.crewHistory)
        }
    }

    public static func pickCrewForWorkspace(
        history: [AgentCrewRunSummary],
        cwd: String,
        conversationId: String = ""
    ) -> AgentCrewRunSummary? {
        let nonTerminal = history.filter { !isCrewTerminal($0.status) }
        if !conversationId.isEmpty,
           let byConv = nonTerminal.first(where: { $0.conversationId == conversationId }) {
            return byConv
        }
        if !cwd.isEmpty,
           let byCwd = nonTerminal.first(where: { !$0.cwd.isEmpty && AgentPathHelper.pathsEqual($0.cwd, cwd) }) {
            return byCwd
        }
        return nil
    }

    public static func resolveGateOptimistic(
        crewId: String,
        gateId: String,
        resolution: String,
        in state: inout AgentSessionState
    ) {
        func patch(_ crew: inout AgentCrewRunSummary) {
            if !crewId.isEmpty && crew.crewId != crewId { return }
            var changed = false
            for idx in crew.gates.indices where crew.gates[idx].gateId == gateId {
                crew.gates[idx].status = AgentCrewPolicy.gateResolved
                crew.gates[idx].resolution = resolution
                changed = true
            }
            if changed {
                crew.needsYouCount = max(0, crew.needsYouCount - 1)
            }
        }
        if var active = state.activeCrew {
            patch(&active)
            state.activeCrew = active
        }
        for idx in state.crewHistory.indices {
            patch(&state.crewHistory[idx])
        }
    }

    public static func resolveWorkerApprovalOptimistic(
        approvalId: String,
        decision: String,
        optionId: String?,
        in state: inout AgentSessionState
    ) {
        func patch(_ crew: inout AgentCrewRunSummary) {
            var changed = false
            for idx in crew.workers.indices where crew.workers[idx].pendingApproval?.id == approvalId {
                crew.workers[idx].pendingApproval?.decision = decision
                if let opt = optionId, !opt.isEmpty {
                    crew.workers[idx].pendingApproval?.optionId = opt
                }
                changed = true
            }
            if changed {
                crew.needsYouCount = max(0, crew.needsYouCount - 1)
            }
        }
        if var active = state.activeCrew {
            patch(&active)
            state.activeCrew = active
        }
        for idx in state.crewHistory.indices {
            patch(&state.crewHistory[idx])
        }
    }

    public static func resolveWorkerQuestionOptimistic(
        questionId: String,
        answers: [AgentQuestionAnswerItem],
        cancelled: Bool,
        in state: inout AgentSessionState
    ) {
        let status = cancelled ? AgentCockpitPolicy.questionStatusCancelled : AgentCockpitPolicy.questionStatusSubmitted
        func patch(_ crew: inout AgentCrewRunSummary) {
            var changed = false
            for idx in crew.workers.indices where crew.workers[idx].pendingQuestion?.id == questionId {
                crew.workers[idx].pendingQuestion?.status = status
                crew.workers[idx].pendingQuestion?.answers = cancelled ? [] : answers
                changed = true
            }
            if changed {
                crew.needsYouCount = max(0, crew.needsYouCount - 1)
            }
        }
        if var active = state.activeCrew {
            patch(&active)
            state.activeCrew = active
        }
        for idx in state.crewHistory.indices {
            patch(&state.crewHistory[idx])
        }
    }

    public static func armOrConfirmTwoTapAction(
        _ action: String,
        nowMs: Int64,
        in state: inout AgentSessionState
    ) -> Bool {
        let clean = action.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !clean.isEmpty else { return false }
        if state.armedCrewAction == clean &&
            state.armedCrewActionAtMs > 0 &&
            nowMs >= state.armedCrewActionAtMs &&
            (nowMs - state.armedCrewActionAtMs) <= AgentCrewPolicy.twoTapConfirmWindowMs {
            state.armedCrewAction = ""
            state.armedCrewActionAtMs = 0
            return true
        }
        state.armedCrewAction = clean
        state.armedCrewActionAtMs = nowMs
        return false
    }

    private static func resolveActiveCrew(
        state: AgentSessionState,
        incoming: [AgentCrewRunSummary],
        mergedHistory: [AgentCrewRunSummary]
    ) -> AgentCrewRunSummary? {
        if let cur = state.activeCrew, !cur.crewId.isEmpty {
            if let hit = incoming.first(where: { $0.crewId == cur.crewId }) {
                return hit
            }
            if !isCrewTerminal(cur.status) {
                return cur
            }
        }
        let pool = incoming.isEmpty ? mergedHistory : incoming
        if let picked = pickCrewForWorkspace(history: pool, cwd: state.selectedCwd, conversationId: state.conversationId) {
            return picked
        }
        if state.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
           let firstLive = pool.first(where: { !isCrewTerminal($0.status) }) {
            return firstLive
        }
        return state.activeCrew
    }

    private static func matchesCrewContext(state: AgentSessionState, summary: AgentCrewRunSummary) -> Bool {
        if !state.conversationId.isEmpty && summary.conversationId == state.conversationId {
            return true
        }
        if state.selectedCwd.isEmpty || summary.cwd.isEmpty {
            return true
        }
        return AgentPathHelper.pathsEqual(state.selectedCwd, summary.cwd)
    }

    public static func upsertCrewList(
        existing: [AgentCrewRunSummary],
        incoming: [AgentCrewRunSummary]
    ) -> [AgentCrewRunSummary] {
        guard !incoming.isEmpty else { return existing }
        var byId: [String: AgentCrewRunSummary] = [:]
        var order: [String] = []
        for item in incoming where !item.crewId.isEmpty {
            if byId[item.crewId] == nil { order.append(item.crewId) }
            byId[item.crewId] = item
        }
        for old in existing where !old.crewId.isEmpty && byId[old.crewId] == nil {
            order.append(old.crewId)
            byId[old.crewId] = old
        }
        let merged = order.compactMap { byId[$0] }.sorted { lhs, rhs in
            let lLive = !isCrewTerminal(lhs.status)
            let rLive = !isCrewTerminal(rhs.status)
            if lLive != rLive { return lLive }
            return max(lhs.updatedAt, lhs.createdAt) > max(rhs.updatedAt, rhs.createdAt)
        }
        return Array(merged.prefix(AgentCrewPolicy.maxCrewHistory))
    }
}
