import Foundation

public enum AgentCockpitPolicy {
    public static let maxArtifactChunk = 32 * 1024
    public static let maxArtifactBytes: Int64 = 20 * 1024 * 1024
    public static let maxFilePreviewBytes = 36 * 1024
    public static let maxFilePreviewLines = 400
    public static let maxSearchFilesLimit = 100

    public static let approvalPolicyBalanced = "balanced"
    public static let approvalPolicySafeAuto = "safe_auto"
    public static let approvalPolicyStrict = "strict"

    public static let approvalAllowOnce = "allow_once"
    public static let approvalAllowSession = "allow_session"
    public static let approvalAllowAlways = "allow_always"
    public static let approvalDeny = "deny"

    public static let questionStatusSubmitted = "submitted"
    public static let questionStatusCancelled = "cancelled"

    public static let riskLow = "low"
    public static let riskMedium = "medium"
    public static let riskHigh = "high"

    public static let taskStatusRunning = "running"
    public static let taskStatusAwaitingApproval = "awaiting_approval"
    public static let taskStatusAwaitingInput = "awaiting_input"
    public static let taskStatusDone = "done"
    public static let taskStatusError = "error"
    public static let taskStatusCancelled = "cancelled"

    public static let reviewSeverityCritical = "critical"
    public static let reviewSeverityHigh = "high"
    public static let reviewSeverityMedium = "medium"
    public static let reviewSeverityLow = "low"
    public static let reviewSeverityInfo = "info"

    public static let escalateDesktop = "desktop"
    public static let escalateFiles = "files"
    public static let escalateShell = "shell"

    public static func normalizeApprovalPolicy(_ raw: String?) -> String {
        switch (raw ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case approvalPolicySafeAuto:
            return approvalPolicySafeAuto
        case approvalPolicyStrict:
            return approvalPolicyStrict
        default:
            return approvalPolicyBalanced
        }
    }

    public static func localizedApprovalPolicyLabel(_ raw: String) -> String {
        switch normalizeApprovalPolicy(raw) {
        case approvalPolicySafeAuto:
            return CoreL10n.t("安全自动")
        case approvalPolicyStrict:
            return CoreL10n.t("严格确认")
        default:
            return CoreL10n.t("均衡模式")
        }
    }

    public static func localizedTaskStatus(_ raw: String) -> String {
        switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case taskStatusRunning:
            return CoreL10n.t("运行中")
        case taskStatusAwaitingApproval:
            return CoreL10n.t("待审批")
        case taskStatusAwaitingInput:
            return CoreL10n.t("待回复")
        case taskStatusDone:
            return CoreL10n.t("已完成")
        case taskStatusError:
            return CoreL10n.t("出错")
        case taskStatusCancelled:
            return CoreL10n.t("已取消")
        default:
            return raw
        }
    }

    public static func decodeArtifactData(_ encoded: String) throws -> Data {
        if encoded.isEmpty {
            return Data()
        }
        let estimatedDecoded = (encoded.utf8.count / 4) * 3
        if estimatedDecoded > maxArtifactChunk + 4 {
            throw TerminalError.payloadTooLarge(maxBytes: maxArtifactChunk)
        }
        guard let raw = Data(base64Encoded: encoded) else {
            throw TerminalError.invalidBase64
        }
        if raw.count > maxArtifactChunk {
            throw TerminalError.payloadTooLarge(maxBytes: maxArtifactChunk)
        }
        return raw
    }
}

public struct AgentGitDiffHunk: Codable, Equatable, Sendable {
    public var header: String
    public var oldStart: Int
    public var oldLines: Int
    public var newStart: Int
    public var newLines: Int
    public var lines: [String]

    enum CodingKeys: String, CodingKey {
        case header, lines
        case oldStart = "old_start"
        case oldLines = "old_lines"
        case newStart = "new_start"
        case newLines = "new_lines"
    }

    public init(
        header: String = "",
        oldStart: Int = 0,
        oldLines: Int = 0,
        newStart: Int = 0,
        newLines: Int = 0,
        lines: [String] = []
    ) {
        self.header = header
        self.oldStart = oldStart
        self.oldLines = oldLines
        self.newStart = newStart
        self.newLines = newLines
        self.lines = lines
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        header = try c.decodeIfPresent(String.self, forKey: .header) ?? ""
        oldStart = try c.decodeIfPresent(Int.self, forKey: .oldStart) ?? 0
        oldLines = try c.decodeIfPresent(Int.self, forKey: .oldLines) ?? 0
        newStart = try c.decodeIfPresent(Int.self, forKey: .newStart) ?? 0
        newLines = try c.decodeIfPresent(Int.self, forKey: .newLines) ?? 0
        lines = try c.decodeIfPresent([String].self, forKey: .lines) ?? []
    }
}

public struct AgentGitFileDiff: Codable, Identifiable, Equatable, Sendable {
    public var path: String
    public var oldPath: String
    public var status: String
    public var additions: Int
    public var deletions: Int
    public var binary: Bool
    public var truncated: Bool
    public var hunks: [AgentGitDiffHunk]

    public var id: String { path }

    enum CodingKeys: String, CodingKey {
        case path, status, additions, deletions, binary, truncated, hunks
        case oldPath = "old_path"
    }

    public init(
        path: String = "",
        oldPath: String = "",
        status: String = "M",
        additions: Int = 0,
        deletions: Int = 0,
        binary: Bool = false,
        truncated: Bool = false,
        hunks: [AgentGitDiffHunk] = []
    ) {
        self.path = path
        self.oldPath = oldPath
        self.status = status
        self.additions = additions
        self.deletions = deletions
        self.binary = binary
        self.truncated = truncated
        self.hunks = hunks
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        oldPath = try c.decodeIfPresent(String.self, forKey: .oldPath) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? "M"
        additions = try c.decodeIfPresent(Int.self, forKey: .additions) ?? 0
        deletions = try c.decodeIfPresent(Int.self, forKey: .deletions) ?? 0
        binary = try c.decodeIfPresent(Bool.self, forKey: .binary) ?? false
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
        hunks = try c.decodeIfPresent([AgentGitDiffHunk].self, forKey: .hunks) ?? []
    }
}

public struct AgentGitDiff: Codable, Equatable, Sendable {
    public var isGitRepo: Bool
    public var branch: String
    public var headSha: String
    public var totalFiles: Int
    public var totalAdditions: Int
    public var totalDeletions: Int
    public var truncated: Bool
    public var files: [AgentGitFileDiff]

    enum CodingKeys: String, CodingKey {
        case branch, truncated, files
        case isGitRepo = "is_git_repo"
        case headSha = "head_sha"
        case totalFiles = "total_files"
        case totalAdditions = "total_additions"
        case totalDeletions = "total_deletions"
    }

    public init(
        isGitRepo: Bool = false,
        branch: String = "",
        headSha: String = "",
        totalFiles: Int = 0,
        totalAdditions: Int = 0,
        totalDeletions: Int = 0,
        truncated: Bool = false,
        files: [AgentGitFileDiff] = []
    ) {
        self.isGitRepo = isGitRepo
        self.branch = branch
        self.headSha = headSha
        self.totalFiles = totalFiles
        self.totalAdditions = totalAdditions
        self.totalDeletions = totalDeletions
        self.truncated = truncated
        self.files = files
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        isGitRepo = try c.decodeIfPresent(Bool.self, forKey: .isGitRepo) ?? false
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        headSha = try c.decodeIfPresent(String.self, forKey: .headSha) ?? ""
        totalFiles = try c.decodeIfPresent(Int.self, forKey: .totalFiles) ?? 0
        totalAdditions = try c.decodeIfPresent(Int.self, forKey: .totalAdditions) ?? 0
        totalDeletions = try c.decodeIfPresent(Int.self, forKey: .totalDeletions) ?? 0
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
        files = try c.decodeIfPresent([AgentGitFileDiff].self, forKey: .files) ?? []
    }
}

public struct AgentFilePreview: Codable, Equatable, Sendable {
    public var path: String
    public var content: String
    public var startLine: Int
    public var endLine: Int
    public var totalLines: Int
    public var size: Int64
    public var truncated: Bool
    public var binary: Bool
    public var language: String

    enum CodingKeys: String, CodingKey {
        case path, content, size, truncated, binary, language
        case startLine = "start_line"
        case endLine = "end_line"
        case totalLines = "total_lines"
    }

    public init(
        path: String = "",
        content: String = "",
        startLine: Int = 1,
        endLine: Int = 0,
        totalLines: Int = 0,
        size: Int64 = 0,
        truncated: Bool = false,
        binary: Bool = false,
        language: String = ""
    ) {
        self.path = path
        self.content = content
        self.startLine = startLine
        self.endLine = endLine
        self.totalLines = totalLines
        self.size = size
        self.truncated = truncated
        self.binary = binary
        self.language = language
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        content = try c.decodeIfPresent(String.self, forKey: .content) ?? ""
        startLine = try c.decodeIfPresent(Int.self, forKey: .startLine) ?? 1
        endLine = try c.decodeIfPresent(Int.self, forKey: .endLine) ?? 0
        totalLines = try c.decodeIfPresent(Int.self, forKey: .totalLines) ?? 0
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
        binary = try c.decodeIfPresent(Bool.self, forKey: .binary) ?? false
        language = try c.decodeIfPresent(String.self, forKey: .language) ?? ""
    }
}

public struct AgentFileMatch: Codable, Identifiable, Equatable, Sendable {
    public var path: String
    public var name: String
    public var size: Int64
    public var score: Int

    public var id: String { path }

    public init(path: String = "", name: String = "", size: Int64 = 0, score: Int = 0) {
        self.path = path
        self.name = name
        self.size = size
        self.score = score
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        score = try c.decodeIfPresent(Int.self, forKey: .score) ?? 0
    }
}

public struct AgentArtifact: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var name: String
    public var mimeType: String
    public var size: Int64
    public var sha256: String
    public var isImage: Bool
    public var relPath: String
    public var kind: String
    public var width: Int
    public var height: Int
    public var attachmentId: String

    enum CodingKeys: String, CodingKey {
        case id, name, size, sha256, kind, width, height
        case mimeType = "mime_type"
        case isImage = "is_image"
        case relPath = "rel_path"
        case attachmentId = "attachment_id"
    }

    public init(
        id: String = "",
        name: String = "",
        mimeType: String = "",
        size: Int64 = 0,
        sha256: String = "",
        isImage: Bool = false,
        relPath: String = "",
        kind: String = "",
        width: Int = 0,
        height: Int = 0,
        attachmentId: String = ""
    ) {
        self.id = id
        self.name = name
        self.mimeType = mimeType
        self.size = size
        self.sha256 = sha256
        self.isImage = isImage
        self.relPath = relPath
        self.kind = kind
        self.width = width
        self.height = height
        self.attachmentId = attachmentId
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        mimeType = try c.decodeIfPresent(String.self, forKey: .mimeType) ?? ""
        size = try c.decodeIfPresent(Int64.self, forKey: .size) ?? 0
        sha256 = try c.decodeIfPresent(String.self, forKey: .sha256) ?? ""
        isImage = try c.decodeIfPresent(Bool.self, forKey: .isImage) ?? false
        relPath = try c.decodeIfPresent(String.self, forKey: .relPath) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
        width = try c.decodeIfPresent(Int.self, forKey: .width) ?? 0
        height = try c.decodeIfPresent(Int.self, forKey: .height) ?? 0
        attachmentId = try c.decodeIfPresent(String.self, forKey: .attachmentId) ?? ""
    }
}

public struct AgentApprovalOption: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var label: String
    public var description: String
    public var decision: String

    public init(
        id: String = "",
        label: String = "",
        description: String = "",
        decision: String = ""
    ) {
        self.id = id
        self.label = label
        self.description = description
        self.decision = decision
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        description = try c.decodeIfPresent(String.self, forKey: .description) ?? ""
        decision = try c.decodeIfPresent(String.self, forKey: .decision) ?? ""
    }
}

public struct AgentApprovalRequest: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var action: String
    public var toolName: String
    public var title: String
    public var detail: String
    public var risk: String
    public var reason: String
    public var expiresAt: Int64
    public var decision: String
    public var optionId: String
    public var options: [AgentApprovalOption]

    enum CodingKeys: String, CodingKey {
        case id, action, title, detail, risk, reason, decision, options
        case toolName = "tool_name"
        case expiresAt = "expires_at"
        case optionId = "option_id"
    }

    public init(
        id: String = "",
        action: String = "",
        toolName: String = "",
        title: String = "",
        detail: String = "",
        risk: String = AgentCockpitPolicy.riskMedium,
        reason: String = "",
        expiresAt: Int64 = 0,
        decision: String = "",
        optionId: String = "",
        options: [AgentApprovalOption] = []
    ) {
        self.id = id
        self.action = action
        self.toolName = toolName
        self.title = title
        self.detail = detail
        self.risk = risk
        self.reason = reason
        self.expiresAt = expiresAt
        self.decision = decision
        self.optionId = optionId
        self.options = options
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        action = try c.decodeIfPresent(String.self, forKey: .action) ?? ""
        toolName = try c.decodeIfPresent(String.self, forKey: .toolName) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        detail = try c.decodeIfPresent(String.self, forKey: .detail) ?? ""
        risk = try c.decodeIfPresent(String.self, forKey: .risk) ?? ""
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
        expiresAt = try c.decodeIfPresent(Int64.self, forKey: .expiresAt) ?? 0
        decision = try c.decodeIfPresent(String.self, forKey: .decision) ?? ""
        optionId = try c.decodeIfPresent(String.self, forKey: .optionId) ?? ""
        options = try c.decodeIfPresent([AgentApprovalOption].self, forKey: .options) ?? []
    }
}

public struct AgentQuestionChoice: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var label: String
    public var description: String
    public var recommended: Bool

    public init(
        id: String = "",
        label: String = "",
        description: String = "",
        recommended: Bool = false
    ) {
        self.id = id
        self.label = label
        self.description = description
        self.recommended = recommended
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        label = try c.decodeIfPresent(String.self, forKey: .label) ?? ""
        description = try c.decodeIfPresent(String.self, forKey: .description) ?? ""
        recommended = try c.decodeIfPresent(Bool.self, forKey: .recommended) ?? false
    }
}

public struct AgentQuestionItem: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var header: String
    public var question: String
    public var multiSelect: Bool
    public var allowOther: Bool
    public var secret: Bool
    public var options: [AgentQuestionChoice]

    enum CodingKeys: String, CodingKey {
        case id, header, question, secret, options
        case multiSelect = "multi_select"
        case allowOther = "allow_other"
    }

    public init(
        id: String = "",
        header: String = "",
        question: String = "",
        multiSelect: Bool = false,
        allowOther: Bool = false,
        secret: Bool = false,
        options: [AgentQuestionChoice] = []
    ) {
        self.id = id
        self.header = header
        self.question = question
        self.multiSelect = multiSelect
        self.allowOther = allowOther
        self.secret = secret
        self.options = options
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        header = try c.decodeIfPresent(String.self, forKey: .header) ?? ""
        question = try c.decodeIfPresent(String.self, forKey: .question) ?? ""
        multiSelect = try c.decodeIfPresent(Bool.self, forKey: .multiSelect) ?? false
        allowOther = try c.decodeIfPresent(Bool.self, forKey: .allowOther) ?? false
        secret = try c.decodeIfPresent(Bool.self, forKey: .secret) ?? false
        options = try c.decodeIfPresent([AgentQuestionChoice].self, forKey: .options) ?? []
    }
}

public struct AgentQuestionAnswerItem: Codable, Equatable, Sendable {
    public var questionId: String
    public var selected: [String]
    public var otherText: String

    enum CodingKeys: String, CodingKey {
        case selected
        case questionId = "question_id"
        case otherText = "other_text"
    }

    public init(
        questionId: String = "",
        selected: [String] = [],
        otherText: String = ""
    ) {
        self.questionId = questionId
        self.selected = selected
        self.otherText = otherText
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        questionId = try c.decodeIfPresent(String.self, forKey: .questionId) ?? ""
        selected = try c.decodeIfPresent([String].self, forKey: .selected) ?? []
        otherText = try c.decodeIfPresent(String.self, forKey: .otherText) ?? ""
    }
}

public struct AgentQuestionRequest: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var title: String
    public var message: String
    public var questions: [AgentQuestionItem]
    public var expiresAt: Int64
    public var status: String
    public var answers: [AgentQuestionAnswerItem]

    enum CodingKeys: String, CodingKey {
        case id, title, message, questions, status, answers
        case expiresAt = "expires_at"
    }

    public init(
        id: String = "",
        title: String = "",
        message: String = "",
        questions: [AgentQuestionItem] = [],
        expiresAt: Int64 = 0,
        status: String = "",
        answers: [AgentQuestionAnswerItem] = []
    ) {
        self.id = id
        self.title = title
        self.message = message
        self.questions = questions
        self.expiresAt = expiresAt
        self.status = status
        self.answers = answers
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
        questions = try c.decodeIfPresent([AgentQuestionItem].self, forKey: .questions) ?? []
        expiresAt = try c.decodeIfPresent(Int64.self, forKey: .expiresAt) ?? 0
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        answers = try c.decodeIfPresent([AgentQuestionAnswerItem].self, forKey: .answers) ?? []
    }
}

public struct AgentTaskSummary: Codable, Identifiable, Equatable, Sendable {
    public var taskId: String
    public var runId: String
    public var agentId: String
    public var agentName: String
    public var cwd: String
    public var conversationId: String
    public var title: String
    public var status: String
    public var mode: String
    public var approvalPolicy: String
    public var changedFiles: Int
    public var checkpointId: String
    public var lastSeq: Int64
    public var createdAt: Int64
    public var updatedAt: Int64
    public var error: String
    public var pendingApproval: AgentApprovalRequest?
    public var pendingQuestion: AgentQuestionRequest?
    public var crewId: String
    public var dispatchId: String
    public var crewRole: String

    public var id: String { taskId }

    enum CodingKeys: String, CodingKey {
        case cwd, title, status, mode, error
        case taskId = "task_id"
        case runId = "run_id"
        case agentId = "agent_id"
        case agentName = "agent_name"
        case conversationId = "conversation_id"
        case approvalPolicy = "approval_policy"
        case changedFiles = "changed_files"
        case checkpointId = "checkpoint_id"
        case lastSeq = "last_seq"
        case createdAt = "created_at"
        case updatedAt = "updated_at"
        case pendingApproval = "pending_approval"
        case pendingQuestion = "pending_question"
        case crewId = "crew_id"
        case dispatchId = "dispatch_id"
        case crewRole = "crew_role"
    }

    public init(
        taskId: String = "",
        runId: String = "",
        agentId: String = "",
        agentName: String = "",
        cwd: String = "",
        conversationId: String = "",
        title: String = "",
        status: String = AgentCockpitPolicy.taskStatusRunning,
        mode: String = "",
        approvalPolicy: String = "",
        changedFiles: Int = 0,
        checkpointId: String = "",
        lastSeq: Int64 = 0,
        createdAt: Int64 = 0,
        updatedAt: Int64 = 0,
        error: String = "",
        pendingApproval: AgentApprovalRequest? = nil,
        pendingQuestion: AgentQuestionRequest? = nil,
        crewId: String = "",
        dispatchId: String = "",
        crewRole: String = ""
    ) {
        self.taskId = taskId
        self.runId = runId
        self.agentId = agentId
        self.agentName = agentName
        self.cwd = cwd
        self.conversationId = conversationId
        self.title = title
        self.status = status
        self.mode = mode
        self.approvalPolicy = approvalPolicy
        self.changedFiles = changedFiles
        self.checkpointId = checkpointId
        self.lastSeq = lastSeq
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.error = error
        self.pendingApproval = pendingApproval
        self.pendingQuestion = pendingQuestion
        self.crewId = crewId
        self.dispatchId = dispatchId
        self.crewRole = crewRole
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        taskId = try c.decodeIfPresent(String.self, forKey: .taskId) ?? ""
        runId = try c.decodeIfPresent(String.self, forKey: .runId) ?? ""
        agentId = try c.decodeIfPresent(String.self, forKey: .agentId) ?? ""
        agentName = try c.decodeIfPresent(String.self, forKey: .agentName) ?? ""
        cwd = try c.decodeIfPresent(String.self, forKey: .cwd) ?? ""
        conversationId = try c.decodeIfPresent(String.self, forKey: .conversationId) ?? ""
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        approvalPolicy = try c.decodeIfPresent(String.self, forKey: .approvalPolicy) ?? ""
        changedFiles = try c.decodeIfPresent(Int.self, forKey: .changedFiles) ?? 0
        checkpointId = try c.decodeIfPresent(String.self, forKey: .checkpointId) ?? ""
        lastSeq = try c.decodeIfPresent(Int64.self, forKey: .lastSeq) ?? 0
        createdAt = try c.decodeIfPresent(Int64.self, forKey: .createdAt) ?? 0
        updatedAt = try c.decodeIfPresent(Int64.self, forKey: .updatedAt) ?? 0
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        pendingApproval = try c.decodeIfPresent(AgentApprovalRequest.self, forKey: .pendingApproval)
        pendingQuestion = try c.decodeIfPresent(AgentQuestionRequest.self, forKey: .pendingQuestion)
        crewId = try c.decodeIfPresent(String.self, forKey: .crewId) ?? ""
        dispatchId = try c.decodeIfPresent(String.self, forKey: .dispatchId) ?? ""
        crewRole = try c.decodeIfPresent(String.self, forKey: .crewRole) ?? ""
    }
}

public struct AgentReviewFinding: Codable, Identifiable, Equatable, Sendable {
    public var id: String
    public var severity: String
    public var file: String
    public var line: Int
    public var title: String
    public var detail: String
    public var suggestion: String

    public init(
        id: String = "",
        severity: String = AgentCockpitPolicy.reviewSeverityMedium,
        file: String = "",
        line: Int = 0,
        title: String = "",
        detail: String = "",
        suggestion: String = ""
    ) {
        self.id = id
        self.severity = severity
        self.file = file
        self.line = line
        self.title = title
        self.detail = detail
        self.suggestion = suggestion
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        severity = try c.decodeIfPresent(String.self, forKey: .severity) ?? ""
        file = try c.decodeIfPresent(String.self, forKey: .file) ?? ""
        line = try c.decodeIfPresent(Int.self, forKey: .line) ?? 0
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
        detail = try c.decodeIfPresent(String.self, forKey: .detail) ?? ""
        suggestion = try c.decodeIfPresent(String.self, forKey: .suggestion) ?? ""
    }
}

public struct AgentReviewResult: Codable, Equatable, Sendable {
    public var reviewerAgentId: String
    public var reviewerAgentName: String
    public var summary: String
    public var rawOutput: String
    public var durationMs: Int64
    public var findings: [AgentReviewFinding]

    enum CodingKeys: String, CodingKey {
        case summary, findings
        case reviewerAgentId = "reviewer_agent_id"
        case reviewerAgentName = "reviewer_agent_name"
        case rawOutput = "raw_output"
        case durationMs = "duration_ms"
    }

    public init(
        reviewerAgentId: String = "",
        reviewerAgentName: String = "",
        summary: String = "",
        rawOutput: String = "",
        durationMs: Int64 = 0,
        findings: [AgentReviewFinding] = []
    ) {
        self.reviewerAgentId = reviewerAgentId
        self.reviewerAgentName = reviewerAgentName
        self.summary = summary
        self.rawOutput = rawOutput
        self.durationMs = durationMs
        self.findings = findings
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        reviewerAgentId = try c.decodeIfPresent(String.self, forKey: .reviewerAgentId) ?? ""
        reviewerAgentName = try c.decodeIfPresent(String.self, forKey: .reviewerAgentName) ?? ""
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
        rawOutput = try c.decodeIfPresent(String.self, forKey: .rawOutput) ?? ""
        durationMs = try c.decodeIfPresent(Int64.self, forKey: .durationMs) ?? 0
        findings = try c.decodeIfPresent([AgentReviewFinding].self, forKey: .findings) ?? []
    }
}

public struct AgentEscalateHint: Codable, Equatable, Sendable {
    public var target: String
    public var cwd: String
    public var reason: String

    public init(target: String = "", cwd: String = "", reason: String = "") {
        self.target = target
        self.cwd = cwd
        self.reason = reason
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        target = try c.decodeIfPresent(String.self, forKey: .target) ?? ""
        cwd = try c.decodeIfPresent(String.self, forKey: .cwd) ?? ""
        reason = try c.decodeIfPresent(String.self, forKey: .reason) ?? ""
    }
}
