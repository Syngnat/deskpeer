import Foundation

public struct AgentMessageBlock: Equatable, Sendable {
    public static let kindThinking = "thinking"
    public static let kindText = "text"
    public static let kindTool = "tool"
    public static let kindApproval = "approval"
    public static let kindQuestion = "question"

    public var kind: String
    public var text: String
    public var toolId: String
    public var approvalId: String
    public var questionId: String

    public init(
        kind: String,
        text: String = "",
        toolId: String = "",
        approvalId: String = "",
        questionId: String = ""
    ) {
        self.kind = kind
        self.text = text
        self.toolId = toolId
        self.approvalId = approvalId
        self.questionId = questionId
    }
}

public enum AgentMessageTimelineItem: Identifiable, Equatable, Sendable {
    case thinking(id: String, text: String)
    case text(id: String, text: String)
    case toolGroup(id: String, tools: [AgentToolItem])
    case approval(id: String, approval: AgentApprovalRequest)
    case question(id: String, question: AgentQuestionRequest)

    public var id: String {
        switch self {
        case .thinking(let id, _),
             .text(let id, _),
             .toolGroup(let id, _),
             .approval(let id, _),
             .question(let id, _):
            return id
        }
    }
}

public enum AgentMessageTimelineBuilder {
    public static func build(from message: AgentChatMessage) -> [AgentMessageTimelineItem] {
        let visibleTools = AgentToolActivityHelper.visibleTools(message.tools)
        var toolById: [String: AgentToolItem] = [:]
        for tool in visibleTools where toolById[tool.id] == nil {
            toolById[tool.id] = tool
        }
        let approvals = message.effectiveApprovals
        var approvalById: [String: AgentApprovalRequest] = [:]
        for ap in approvals where !ap.id.isEmpty && approvalById[ap.id] == nil {
            approvalById[ap.id] = ap
        }
        let questions = message.effectiveQuestions
        var questionById: [String: AgentQuestionRequest] = [:]
        for q in questions where !q.id.isEmpty && questionById[q.id] == nil {
            questionById[q.id] = q
        }

        var items: [AgentMessageTimelineItem] = []
        var pendingTools: [AgentToolItem] = []
        var emittedToolIds = Set<String>()
        var emittedApprovalIds = Set<String>()
        var emittedQuestionIds = Set<String>()
        var thinkIdx = 0
        var textIdx = 0
        var groupIdx = 0
        var apIdx = 0
        var qIdx = 0

        func flushPendingTools() {
            guard !pendingTools.isEmpty else { return }
            let anchorId = pendingTools[0].id.isEmpty ? "\(groupIdx)" : pendingTools[0].id
            items.append(.toolGroup(id: "\(message.id)-tg-\(anchorId)", tools: pendingTools))
            groupIdx += 1
            pendingTools.removeAll(keepingCapacity: true)
        }

        if !message.blocks.isEmpty {
            for block in message.blocks {
                switch block.kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
                case AgentMessageBlock.kindThinking:
                    let clean = block.text.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !clean.isEmpty else { continue }
                    flushPendingTools()
                    if case .thinking(let prevId, let prevText) = items.last {
                        items[items.count - 1] = .thinking(id: prevId, text: prevText + "\n\n" + block.text)
                    } else {
                        items.append(.thinking(id: "\(message.id)-think-\(thinkIdx)", text: block.text))
                        thinkIdx += 1
                    }

                case AgentMessageBlock.kindText:
                    let clean = block.text.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !clean.isEmpty else { continue }
                    flushPendingTools()
                    if case .text(let prevId, let prevText) = items.last {
                        items[items.count - 1] = .text(id: prevId, text: prevText + "\n\n" + block.text)
                    } else {
                        items.append(.text(id: "\(message.id)-text-\(textIdx)", text: block.text))
                        textIdx += 1
                    }

                case AgentMessageBlock.kindTool:
                    let tid = block.toolId.trimmingCharacters(in: .whitespacesAndNewlines)
                    if let tool = toolById[tid], emittedToolIds.insert(tool.id).inserted {
                        pendingTools.append(tool)
                    }

                case AgentMessageBlock.kindApproval:
                    let aid = block.approvalId.trimmingCharacters(in: .whitespacesAndNewlines)
                    if let ap = approvalById[aid], emittedApprovalIds.insert(ap.id).inserted {
                        flushPendingTools()
                        items.append(.approval(id: "\(message.id)-ap-\(ap.id.isEmpty ? "\(apIdx)" : ap.id)", approval: ap))
                        apIdx += 1
                    }

                case AgentMessageBlock.kindQuestion:
                    let qid = block.questionId.trimmingCharacters(in: .whitespacesAndNewlines)
                    if let q = questionById[qid], emittedQuestionIds.insert(q.id).inserted {
                        flushPendingTools()
                        items.append(.question(id: "\(message.id)-q-\(q.id.isEmpty ? "\(qIdx)" : q.id)", question: q))
                        qIdx += 1
                    }

                default:
                    break
                }
            }
            flushPendingTools()

            for tool in visibleTools where emittedToolIds.insert(tool.id).inserted {
                pendingTools.append(tool)
            }
            flushPendingTools()

            for ap in approvals {
                if ap.id.isEmpty || emittedApprovalIds.insert(ap.id).inserted {
                    items.append(.approval(id: "\(message.id)-ap-\(ap.id.isEmpty ? "\(apIdx)" : ap.id)", approval: ap))
                    apIdx += 1
                }
            }
            for q in questions {
                if q.id.isEmpty || emittedQuestionIds.insert(q.id).inserted {
                    items.append(.question(id: "\(message.id)-q-\(q.id.isEmpty ? "\(qIdx)" : q.id)", question: q))
                    qIdx += 1
                }
            }
            return items
        }

        if !message.thinking.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            items.append(.thinking(id: "\(message.id)-think-0", text: message.thinking))
        }
        if !visibleTools.isEmpty {
            let anchorId = visibleTools[0].id.isEmpty ? "0" : visibleTools[0].id
            items.append(.toolGroup(id: "\(message.id)-tg-\(anchorId)", tools: visibleTools))
        }
        if !message.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            items.append(.text(id: "\(message.id)-text-0", text: message.text))
        }
        for (idx, ap) in approvals.enumerated() {
            items.append(.approval(id: "\(message.id)-ap-\(ap.id.isEmpty ? "\(idx)" : ap.id)", approval: ap))
        }
        for (idx, q) in questions.enumerated() {
            items.append(.question(id: "\(message.id)-q-\(q.id.isEmpty ? "\(idx)" : q.id)", question: q))
        }
        return items
    }
}

public enum AgentTitleSanitizer {
    private static let metadataBlockRegex: NSRegularExpression? = {
        let tags = "system-reminder|system_message|ide_opened_file|ide_selection|environment_context|local-command-stdout|command-message"
        return try? NSRegularExpression(
            pattern: "<(\(tags))\\b[^<>]*>[\\s\\S]*?</\\1>",
            options: [.caseInsensitive]
        )
    }()

    private static let closingXmlTagRegex: NSRegularExpression? = {
        try? NSRegularExpression(pattern: "</[A-Za-z_][A-Za-z0-9_.:-]*\\s*>", options: [])
    }()

    private static let promptXmlTagRegex: NSRegularExpression? = {
        let known = "user_request|user-request|user_query|user-query|user_prompt|user-prompt|system_message|system-reminder|ide_opened_file|ide_selection|environment_context|command-name|command-message|command-args|local-command-stdout|user|assistant|system|context|prompt|query|task|request|instructions|message|thinking|thought|artifact"
        let pattern = "<(?:(?:\(known))|[A-Za-z_][A-Za-z0-9]*[_:-][A-Za-z0-9_.:-]*)(?:\\s+[^<>]*)?/?>"
        return try? NSRegularExpression(pattern: pattern, options: [.caseInsensitive])
    }()

    private static let boundaryXmlTagRegex: NSRegularExpression? = {
        try? NSRegularExpression(
            pattern: "(?:^|(?<=\\s)|(?<=>))<[A-Za-z_][A-Za-z0-9_.:-]*(?:\\s+[^<>]*)?/?>",
            options: []
        )
    }()

    private static let uuidRegex: NSRegularExpression? = {
        try? NSRegularExpression(
            pattern: "^(?:[A-Za-z0-9]+[-_])?[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$",
            options: []
        )
    }()

    private static let hexHashRegex: NSRegularExpression? = {
        try? NSRegularExpression(pattern: "^(?:[A-Za-z0-9]+[-_])?[0-9a-fA-F]{24,64}$", options: [])
    }()

    public static func isRawIdentifierOrPlaceholder(_ raw: String, conversationId: String = "") -> Bool {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return true }
        if trimmed.caseInsensitiveCompare("Agent task") == .orderedSame {
            return true
        }
        let ns = trimmed as NSString
        let fullRange = NSRange(location: 0, length: ns.length)
        if let uuidRegex, uuidRegex.firstMatch(in: trimmed, options: [], range: fullRange) != nil {
            return true
        }
        if let hexHashRegex, hexHashRegex.firstMatch(in: trimmed, options: [], range: fullRange) != nil {
            return true
        }
        let cleanConv = conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cleanConv.isEmpty && trimmed.caseInsensitiveCompare(cleanConv) == .orderedSame && looksLikeOpaqueIdentifier(cleanConv) {
            return true
        }
        return false
    }

    public static func sanitize(_ raw: String, conversationId: String = "", maxChars: Int = 80) -> String {
        var text = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return "" }
        if let metadataBlockRegex {
            let ns = text as NSString
            let stripped = metadataBlockRegex.stringByReplacingMatches(
                in: text,
                options: [],
                range: NSRange(location: 0, length: ns.length),
                withTemplate: " "
            )
            if !stripped.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                text = stripped
            }
        }
        for regex in [promptXmlTagRegex, boundaryXmlTagRegex, closingXmlTagRegex].compactMap({ $0 }) {
            let ns = text as NSString
            text = regex.stringByReplacingMatches(
                in: text,
                options: [],
                range: NSRange(location: 0, length: ns.length),
                withTemplate: " "
            )
        }
        let collapsed = text.split(whereSeparator: { $0.isWhitespace }).joined(separator: " ")
        guard !isRawIdentifierOrPlaceholder(collapsed, conversationId: conversationId) else {
            return ""
        }
        if maxChars > 0 && collapsed.count > maxChars {
            return String(collapsed.prefix(maxChars)) + "…"
        }
        return collapsed
    }

    public static func displayTitle(_ raw: String, conversationId: String = "", fallback: String? = nil) -> String {
        let clean = sanitize(raw, conversationId: conversationId)
        if !clean.isEmpty {
            return clean
        }
        return fallback ?? CoreL10n.t("新对话")
    }

    private static func looksLikeOpaqueIdentifier(_ id: String) -> Bool {
        if id.contains(" ") { return false }
        let ns = id as NSString
        let range = NSRange(location: 0, length: ns.length)
        if let uuidRegex, uuidRegex.firstMatch(in: id, options: [], range: range) != nil {
            return true
        }
        if let hexHashRegex, hexHashRegex.firstMatch(in: id, options: [], range: range) != nil {
            return true
        }
        let hasDigit = id.contains(where: \.isNumber)
        let asciiIdOnly = id.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "-" || $0 == "_" || $0 == ":") }
        return hasDigit && asciiIdOnly
    }
}

public enum AgentConversationLiveBadge: String, Equatable, Sendable {
    case awaitingApproval
    case awaitingInput
    case running
    case unreadDone
}

public struct AgentNeedsYouBannerItem: Equatable, Sendable {
    public var taskId: String
    public var runId: String
    public var agentId: String
    public var agentName: String
    public var cwd: String
    public var conversationId: String
    public var title: String
    public var status: String
    public var totalCount: Int
    public var updatedAt: Int64

    public init(
        taskId: String,
        runId: String = "",
        agentId: String = "",
        agentName: String = "",
        cwd: String = "",
        conversationId: String = "",
        title: String = "",
        status: String,
        totalCount: Int = 1,
        updatedAt: Int64 = 0
    ) {
        self.taskId = taskId
        self.runId = runId
        self.agentId = agentId
        self.agentName = agentName
        self.cwd = cwd
        self.conversationId = conversationId
        self.title = title
        self.status = status
        self.totalCount = totalCount
        self.updatedAt = updatedAt
    }

    public var isAwaitingApproval: Bool {
        status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == AgentCockpitPolicy.taskStatusAwaitingApproval
    }
}

public enum AgentBackgroundStatusHelper {
    public static func badge(
        forConversationId conversationId: String,
        agentId: String = "",
        in state: AgentSessionState
    ) -> AgentConversationLiveBadge? {
        let cid = conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cid.isEmpty else { return nil }
        let aid = agentId.trimmingCharacters(in: .whitespacesAndNewlines)
        let curCid = state.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)

        var sawRunning = false
        var sawAwaitingInput = false
        for task in state.tasks {
            guard task.crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "worker" else { continue }
            guard task.conversationId.trimmingCharacters(in: .whitespacesAndNewlines) == cid else { continue }
            if !aid.isEmpty && !task.agentId.isEmpty && task.agentId.caseInsensitiveCompare(aid) != .orderedSame {
                continue
            }
            let st = task.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            if st == AgentCockpitPolicy.taskStatusAwaitingApproval ||
                (AgentBackgroundReattach.isActiveTaskStatus(st) && task.pendingApproval != nil && (task.pendingApproval?.decision.isEmpty ?? false)) {
                return .awaitingApproval
            }
            if st == AgentCockpitPolicy.taskStatusAwaitingInput ||
                (AgentBackgroundReattach.isActiveTaskStatus(st) && task.pendingQuestion != nil && (task.pendingQuestion?.status.isEmpty ?? false)) {
                sawAwaitingInput = true
            } else if st == AgentCockpitPolicy.taskStatusRunning {
                sawRunning = true
            }
        }
        if sawAwaitingInput { return .awaitingInput }
        if sawRunning { return .running }

        for detached in state.detachedRuns.values {
            guard detached.conversationId.trimmingCharacters(in: .whitespacesAndNewlines) == cid else { continue }
            if !aid.isEmpty && !detached.agentId.isEmpty && detached.agentId.caseInsensitiveCompare(aid) != .orderedSame {
                continue
            }
            return .running
        }

        if cid == curCid && (state.isRunning || state.externalInProgress) {
            if let ap = state.pendingApproval, ap.decision.isEmpty {
                return .awaitingApproval
            }
            if let q = state.pendingQuestion, q.status.isEmpty {
                return .awaitingInput
            }
            return .running
        }

        if cid != curCid && state.unreadDoneConversationIds.contains(cid) {
            return .unreadDone
        }
        return nil
    }

    public static func hasActiveTask(
        inWorkspace cwd: String,
        agentId: String = "",
        in state: AgentSessionState
    ) -> Bool {
        let cleanCwd = cwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cleanCwd.isEmpty else { return false }
        let aid = agentId.trimmingCharacters(in: .whitespacesAndNewlines)
        for task in state.tasks {
            guard task.crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "worker" else { continue }
            guard AgentBackgroundReattach.isActiveTaskStatus(task.status) else { continue }
            if !aid.isEmpty && !task.agentId.isEmpty && task.agentId.caseInsensitiveCompare(aid) != .orderedSame {
                continue
            }
            if AgentPathHelper.pathsEqual(task.cwd, cleanCwd) || AgentPathHelper.isPath(task.cwd, withinRoot: cleanCwd) {
                return true
            }
        }
        for detached in state.detachedRuns.values {
            if !aid.isEmpty && !detached.agentId.isEmpty && detached.agentId.caseInsensitiveCompare(aid) != .orderedSame {
                continue
            }
            if AgentPathHelper.pathsEqual(detached.cwd, cleanCwd) || AgentPathHelper.isPath(detached.cwd, withinRoot: cleanCwd) {
                return true
            }
        }
        return false
    }

    public static func backgroundNeedsYouBanner(in state: AgentSessionState) -> AgentNeedsYouBannerItem? {
        let curCid = state.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        let curTaskId = state.activeTaskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let curRunId = state.activeRunId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""

        let candidates: [AgentTaskSummary] = state.tasks.filter { task in
            guard task.crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "worker" else { return false }
            let st = task.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let needsApproval = st == AgentCockpitPolicy.taskStatusAwaitingApproval ||
                (AgentBackgroundReattach.isActiveTaskStatus(st) && task.pendingApproval != nil && (task.pendingApproval?.decision.isEmpty ?? false))
            let needsInput = st == AgentCockpitPolicy.taskStatusAwaitingInput ||
                (AgentBackgroundReattach.isActiveTaskStatus(st) && task.pendingQuestion != nil && (task.pendingQuestion?.status.isEmpty ?? false))
            guard needsApproval || needsInput else { return false }
            let taskCid = task.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
            if !taskCid.isEmpty && taskCid == curCid {
                return false
            }
            if taskCid.isEmpty {
                if (!curTaskId.isEmpty && task.taskId == curTaskId) ||
                    (!curRunId.isEmpty && (task.runId == curRunId || task.taskId == curRunId)) {
                    return false
                }
            }
            return true
        }
        guard !candidates.isEmpty else { return nil }
        let sorted = candidates.sorted { lhs, rhs in
            let lAp = lhs.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == AgentCockpitPolicy.taskStatusAwaitingApproval ||
                (lhs.pendingApproval?.decision.isEmpty == true)
            let rAp = rhs.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == AgentCockpitPolicy.taskStatusAwaitingApproval ||
                (rhs.pendingApproval?.decision.isEmpty == true)
            if lAp != rAp { return lAp }
            return max(lhs.updatedAt, lhs.createdAt) > max(rhs.updatedAt, rhs.createdAt)
        }
        let chosen = sorted[0]
        let cid = chosen.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        let sessionTitle = !cid.isEmpty
            ? (state.recentSessions.first(where: { $0.conversationId == cid })?.title ?? "")
            : ""
        let resolvedStatus: String = {
            let st = chosen.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            if st == AgentCockpitPolicy.taskStatusAwaitingApproval || (chosen.pendingApproval?.decision.isEmpty == true) {
                return AgentCockpitPolicy.taskStatusAwaitingApproval
            }
            return AgentCockpitPolicy.taskStatusAwaitingInput
        }()
        let agentDisplay = !chosen.agentName.isEmpty
            ? chosen.agentName
            : (state.agents.first(where: { $0.id == chosen.agentId })?.name ?? chosen.agentId)
        let cleanTitle: String = {
            let fromSession = AgentTitleSanitizer.sanitize(sessionTitle, conversationId: cid, maxChars: 42)
            if !fromSession.isEmpty { return fromSession }
            let fromTask = AgentTitleSanitizer.sanitize(chosen.title, conversationId: cid, maxChars: 42)
            if !fromTask.isEmpty { return fromTask }
            return agentDisplay.isEmpty ? CoreL10n.t("新对话") : agentDisplay
        }()
        return AgentNeedsYouBannerItem(
            taskId: chosen.taskId,
            runId: chosen.runId.isEmpty ? chosen.taskId : chosen.runId,
            agentId: chosen.agentId,
            agentName: agentDisplay,
            cwd: chosen.cwd,
            conversationId: cid,
            title: cleanTitle,
            status: resolvedStatus,
            totalCount: candidates.count,
            updatedAt: max(chosen.updatedAt, chosen.createdAt)
        )
    }
}

public struct AgentLastSessionRecord: Codable, Equatable, Sendable {
    public var cwd: String
    public var agentId: String
    public var conversationId: String
    public var updatedAt: Int64

    public init(cwd: String = "", agentId: String = "", conversationId: String = "", updatedAt: Int64 = Wire.nowSeconds()) {
        self.cwd = cwd
        self.agentId = agentId
        self.conversationId = conversationId
        self.updatedAt = updatedAt
    }
}

public enum AgentLastSessionStore {
    public static let storageKey = "deskpeer.agent.lastSessionByDevice.v1"
    private static let maxDevices = 64

    public static func load(deviceId: String, defaults: UserDefaults = .standard) -> AgentLastSessionRecord? {
        let key = deviceId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty,
              let data = defaults.data(forKey: storageKey),
              let map = try? Wire.decoder.decode([String: AgentLastSessionRecord].self, from: data) else {
            return nil
        }
        return map[key]
    }

    public static func save(
        deviceId: String,
        cwd: String,
        agentId: String,
        conversationId: String,
        updatedAt: Int64 = Wire.nowSeconds(),
        defaults: UserDefaults = .standard
    ) {
        let key = deviceId.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanCwd = cwd.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanAgent = agentId.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanConv = conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty, (!cleanCwd.isEmpty || !cleanAgent.isEmpty || !cleanConv.isEmpty) else { return }

        var map: [String: AgentLastSessionRecord] = [:]
        if let data = defaults.data(forKey: storageKey),
           let decoded = try? Wire.decoder.decode([String: AgentLastSessionRecord].self, from: data) {
            map = decoded
        }
        map[key] = AgentLastSessionRecord(
            cwd: cleanCwd,
            agentId: cleanAgent,
            conversationId: cleanConv,
            updatedAt: updatedAt
        )
        if map.count > maxDevices {
            let sortedKeys = map.sorted { $0.value.updatedAt > $1.value.updatedAt }.prefix(maxDevices).map(\.key)
            let keep = Set(sortedKeys)
            map = map.filter { keep.contains($0.key) }
        }
        if let encoded = try? Wire.encoder.encode(map) {
            defaults.set(encoded, forKey: storageKey)
        }
    }

    public static func seedInitialState(
        from record: AgentLastSessionRecord?,
        initialCwd: String? = nil
    ) -> AgentSessionState? {
        let explicitCwd = initialCwd?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !explicitCwd.isEmpty {
            return AgentSessionState(
                selectedAgentId: record?.agentId.trimmingCharacters(in: .whitespacesAndNewlines) ?? "",
                selectedCwd: explicitCwd,
                conversationId: (record != nil && AgentPathHelper.pathsEqual(record!.cwd, explicitCwd))
                    ? record!.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
                    : "",
                browsingDir: explicitCwd
            )
        }
        guard let record else { return nil }
        let cwd = record.cwd.trimmingCharacters(in: .whitespacesAndNewlines)
        let aid = record.agentId.trimmingCharacters(in: .whitespacesAndNewlines)
        let cid = record.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cwd.isEmpty || !aid.isEmpty || !cid.isEmpty else { return nil }
        return AgentSessionState(
            selectedAgentId: aid,
            selectedCwd: cwd,
            conversationId: cid,
            browsingDir: cwd
        )
    }
}

public enum AgentAutoReconnectPolicy {
    public static let maxAttempts = 3

    public static func backoffMilliseconds(forAttempt attempt: Int) -> Int {
        switch attempt {
        case ...1: return 600
        case 2: return 1500
        default: return 3000
        }
    }

    public static func shouldAutoReconnectAgentDrop(
        everConnected: Bool,
        attempt: Int,
        isGuest: Bool,
        hasPin: Bool,
        isUnexpectedDrop: Bool
    ) -> Bool {
        guard everConnected, isUnexpectedDrop, attempt < maxAttempts else { return false }
        return SessionBackgroundPolicy.shouldAutoReconnect(isGuest: isGuest, hasPin: hasPin)
    }

    public static func shouldForceTurn(
        wasForceTurn: Bool,
        attempt: Int,
        hasTurnAvailable: Bool
    ) -> Bool {
        if wasForceTurn { return true }
        return attempt >= 2 && hasTurnAvailable
    }

    public static func shouldResetReconnectAttempt(
        phaseConnected: Bool,
        agentState: AgentSessionState
    ) -> Bool {
        phaseConnected && agentState.catalogLoaded && !agentState.awaitingFreshCatalog
    }
}

public struct AgentStickyScrollState: Equatable, Sendable {
    public static let dragThreshold: Double = 10.0
    public static let momentumWindowSeconds: Double = 1.8

    public var autoFollowBottom: Bool
    public var isBottomVisible: Bool
    public var userDraggedTowardBottom: Bool
    public var lastDownwardDragAt: Double

    public init(
        autoFollowBottom: Bool = true,
        isBottomVisible: Bool = true,
        userDraggedTowardBottom: Bool = false,
        lastDownwardDragAt: Double = -.infinity
    ) {
        self.autoFollowBottom = autoFollowBottom
        self.isBottomVisible = isBottomVisible
        self.userDraggedTowardBottom = userDraggedTowardBottom
        self.lastDownwardDragAt = lastDownwardDragAt
    }

    public mutating func handleDrag(translationWidth: Double, translationHeight: Double, now: Double) {
        let absH = abs(translationHeight)
        let absW = abs(translationWidth)
        guard absH > Self.dragThreshold && absH > absW else { return }
        if translationHeight > Self.dragThreshold {
            // Finger dragged downward => content scrolls up toward older messages (leave bottom).
            autoFollowBottom = false
            userDraggedTowardBottom = false
        } else if translationHeight < -Self.dragThreshold {
            // Finger dragged upward => content scrolls down toward bottom.
            userDraggedTowardBottom = true
            lastDownwardDragAt = now
            if !autoFollowBottom && isBottomVisible {
                autoFollowBottom = true
                userDraggedTowardBottom = false
            }
        }
    }

    public mutating func handleBottomVisibilityChanged(visible: Bool, now: Double) {
        isBottomVisible = visible
        guard visible else { return }
        if !autoFollowBottom && userDraggedTowardBottom && (now - lastDownwardDragAt) <= Self.momentumWindowSeconds {
            autoFollowBottom = true
            userDraggedTowardBottom = false
        }
    }

    public mutating func resetToBottom() {
        autoFollowBottom = true
        userDraggedTowardBottom = false
        lastDownwardDragAt = -.infinity
    }
}

public struct AgentPostCatalogPlan: Equatable, Sendable {
    public var adoptTask: AgentTaskSummary?
    public var subscribeTaskId: String?
    public var subscribeSinceSeq: Int64
    public var loadHistoryConversationId: String?

    public init(
        adoptTask: AgentTaskSummary? = nil,
        subscribeTaskId: String? = nil,
        subscribeSinceSeq: Int64 = 0,
        loadHistoryConversationId: String? = nil
    ) {
        self.adoptTask = adoptTask
        self.subscribeTaskId = subscribeTaskId
        self.subscribeSinceSeq = subscribeSinceSeq
        self.loadHistoryConversationId = loadHistoryConversationId
    }

    public static func plan(
        beforeCatalog: AgentSessionState,
        afterCatalog: AgentSessionState,
        catalog: AgentCatalog,
        hasExplicitInitialCwd: Bool = false
    ) -> AgentPostCatalogPlan {
        let existingTask = nonEmpty(afterCatalog.activeTaskId) ?? nonEmpty(afterCatalog.activeRunId)
        let curConv = nonEmpty(afterCatalog.conversationId)

        if let tid = existingTask {
            if afterCatalog.supportsTasks {
                let hasHist = afterCatalog.messages.contains { $0.id.hasPrefix("hist-") }
                return AgentPostCatalogPlan(
                    adoptTask: nil,
                    subscribeTaskId: tid,
                    subscribeSinceSeq: max(0, afterCatalog.lastSeq),
                    loadHistoryConversationId: (!hasHist ? curConv : nil)
                )
            }
            return AgentPostCatalogPlan(loadHistoryConversationId: curConv)
        }

        if afterCatalog.supportsTasks, let cid = curConv,
           let matched = AgentBackgroundReattach.findActiveTaskForConversation(
               tasks: catalog.activeTasks,
               agentId: afterCatalog.selectedAgentId,
               conversationId: cid
           ) {
            return AgentPostCatalogPlan(
                adoptTask: matched,
                subscribeTaskId: matched.taskId,
                subscribeSinceSeq: 0,
                loadHistoryConversationId: nonEmpty(matched.conversationId) ?? cid
            )
        }

        let isFreshOpen = !beforeCatalog.catalogLoaded && beforeCatalog.messages.isEmpty
        if isFreshOpen && afterCatalog.supportsTasks && !hasExplicitInitialCwd {
            let candidates = catalog.activeTasks.filter { task in
                guard AgentBackgroundReattach.isActiveTaskStatus(task.status) else { return false }
                guard task.crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "worker" else { return false }
                if !task.agentId.isEmpty && !afterCatalog.agents.isEmpty {
                    guard afterCatalog.agents.contains(where: { $0.id == task.agentId && $0.isSelectable }) else {
                        return false
                    }
                }
                if !task.cwd.isEmpty && !afterCatalog.allowedRoots.isEmpty {
                    guard afterCatalog.allowedRoots.contains(where: { AgentPathHelper.isPath(task.cwd, withinRoot: $0) }) else {
                        return false
                    }
                }
                return true
            }
            if let picked = candidates.sorted(by: { lhs, rhs in
                let lMatch = lhs.agentId == afterCatalog.selectedAgentId && AgentPathHelper.pathsEqual(lhs.cwd, afterCatalog.selectedCwd)
                let rMatch = rhs.agentId == afterCatalog.selectedAgentId && AgentPathHelper.pathsEqual(rhs.cwd, afterCatalog.selectedCwd)
                if lMatch != rMatch { return lMatch }
                return max(lhs.updatedAt, lhs.createdAt) > max(rhs.updatedAt, rhs.createdAt)
            }).first {
                return AgentPostCatalogPlan(
                    adoptTask: picked,
                    subscribeTaskId: picked.taskId,
                    subscribeSinceSeq: 0,
                    loadHistoryConversationId: nonEmpty(picked.conversationId)
                )
            }
        }

        if let cid = curConv, !afterCatalog.isRunning {
            return AgentPostCatalogPlan(loadHistoryConversationId: cid)
        }
        return AgentPostCatalogPlan()
    }

    private static func nonEmpty(_ raw: String?) -> String? {
        guard let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty else {
            return nil
        }
        return trimmed
    }
}
