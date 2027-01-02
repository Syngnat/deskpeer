import Foundation

public enum AgentInteractionMode: String, Equatable, Sendable {
    case chat
    case pty
}

public enum AgentMessageRole: String, Equatable, Sendable {
    case user
    case assistant
    case system
}

public enum AgentToolStatus: String, Equatable, Sendable {
    case running
    case succeeded
    case failed
}

public struct AgentToolItem: Identifiable, Equatable, Sendable {
    public var id: String
    public var name: String
    public var summary: String
    public var output: String
    public var status: AgentToolStatus

    public init(
        id: String,
        name: String,
        summary: String = "",
        output: String = "",
        status: AgentToolStatus = .running
    ) {
        self.id = id
        self.name = name
        self.summary = summary
        self.output = output
        self.status = status
    }
}

public struct AgentAttachmentItem: Identifiable, Equatable, Sendable {
    public var id: String
    public var name: String
    public var mimeType: String
    public var size: Int64
    public var isImage: Bool
    public var relPath: String
    public var hostPath: String
    public var uploading: Bool
    public var progress: Double
    public var ready: Bool
    public var error: String?

    public init(
        id: String,
        name: String,
        mimeType: String = "",
        size: Int64 = 0,
        isImage: Bool = false,
        relPath: String = "",
        hostPath: String = "",
        uploading: Bool = false,
        progress: Double = 0,
        ready: Bool = false,
        error: String? = nil
    ) {
        self.id = id
        self.name = name
        self.mimeType = mimeType
        self.size = size
        self.isImage = isImage
        self.relPath = relPath
        self.hostPath = hostPath
        self.uploading = uploading
        self.progress = progress
        self.ready = ready
        self.error = error
    }
}

public enum AgentAttachmentHelper {
    private static let imageExtensions: Set<String> = [
        "png", "jpg", "jpeg", "gif", "webp", "bmp", "heic", "heif", "tif", "tiff", "avif", "svg",
    ]

    public static func sanitizeFileName(_ raw: String) -> String {
        let base = raw
            .split(whereSeparator: { $0 == "/" || $0 == "\\" })
            .last
            .map(String.init)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        var out = ""
        out.reserveCapacity(base.count)
        for ch in base {
            if let ascii = ch.asciiValue, ascii < 0x20 {
                out.append("_")
            } else if "/\\:*?\"<>|".contains(ch) {
                out.append("_")
            } else {
                out.append(ch)
            }
        }
        let cleaned = out.trimmingCharacters(in: CharacterSet.whitespacesAndNewlines.union(CharacterSet(charactersIn: ".")))
        if cleaned.isEmpty { return "attachment" }
        if cleaned.count > 120 { return String(cleaned.prefix(120)) }
        return cleaned
    }

    public static func isImage(name: String, mimeType: String) -> Bool {
        if mimeType.trimmingCharacters(in: .whitespacesAndNewlines).lowercased().hasPrefix("image/") {
            return true
        }
        let ext = (name as NSString).pathExtension.lowercased()
        return imageExtensions.contains(ext)
    }

    public static func formatCompactFileSize(_ bytes: Int64) -> String {
        let clamped = max(0, bytes)
        if clamped < 1024 { return "\(clamped) B" }
        let kb = Double(clamped) / 1024.0
        if kb < 1024.0 { return String(format: "%.1f KB", kb) }
        return String(format: "%.1f MB", kb / 1024.0)
    }
}

public enum AgentPermissionMode {
    public static let ask = "ask"
    public static let approveForMe = "approve-for-me"
    public static let fullAccess = "full-access"
    public static let allTiers: [String] = [ask, approveForMe, fullAccess]

    public static func normalizeTier(_ raw: String) -> String {
        switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case fullAccess, "danger-full-access", "bypasspermissions", "always-approve", "yolo":
            return fullAccess
        case approveForMe, "full-auto", "auto", "dontask":
            return approveForMe
        default:
            return ask
        }
    }

    public static func isFullAccess(_ raw: String) -> Bool {
        normalizeTier(raw) == fullAccess
    }

    public static func resolveWireValue(tier: String, advertisedModes: [String]) -> String {
        let canon = normalizeTier(tier)
        if advertisedModes.isEmpty {
            return canon
        }
        let hasCanonical = advertisedModes.contains {
            let trimmed = $0.trimmingCharacters(in: .whitespacesAndNewlines)
            return trimmed == ask || trimmed == fullAccess
        }
        if hasCanonical {
            return canon
        }
        let prefs: [String]
        switch canon {
        case fullAccess:
            prefs = [fullAccess, "always-approve", "yolo", "bypassPermissions", approveForMe, "full-auto", "auto", "dontAsk"]
        case approveForMe:
            prefs = [approveForMe, "full-auto", "auto", "auto_edit", "dontAsk", "accept-edits", "acceptEdits", "workspace-write"]
        default:
            prefs = [ask, "workspace-write", "accept-edits", "acceptEdits", "default", "read-only"]
        }
        for want in prefs {
            if let hit = advertisedModes.first(where: {
                $0.trimmingCharacters(in: .whitespacesAndNewlines).caseInsensitiveCompare(want) == .orderedSame
            }) {
                return hit.trimmingCharacters(in: .whitespacesAndNewlines)
            }
        }
        return advertisedModes[0].trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

public enum AgentModeLabel {
    public static func localized(for mode: String) -> String {
        switch AgentPermissionMode.normalizeTier(mode) {
        case AgentPermissionMode.fullAccess:
            return CoreL10n.t("完全访问权限")
        case AgentPermissionMode.approveForMe:
            return CoreL10n.t("帮我批准")
        default:
            return CoreL10n.t("请求批准")
        }
    }

    public static func localizedDescription(for mode: String) -> String {
        switch AgentPermissionMode.normalizeTier(mode) {
        case AgentPermissionMode.fullAccess:
            return CoreL10n.t("可不受限制地访问互联网和你电脑上的任何文件")
        case AgentPermissionMode.approveForMe:
            return CoreL10n.t("仅对检测到的风险操作请求批准")
        default:
            return CoreL10n.t("编辑外部文件和使用互联网时始终询问")
        }
    }
}

public enum AgentEffortLabel {
    public static func localized(for effort: String) -> String {
        switch effort.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "":
            return CoreL10n.t("默认")
        case "none":
            return CoreL10n.t("关闭")
        case "minimal":
            return CoreL10n.t("极低")
        case "low":
            return CoreL10n.t("低")
        case "medium":
            return CoreL10n.t("中")
        case "high":
            return CoreL10n.t("高")
        case "xhigh":
            return CoreL10n.t("超高")
        case "max":
            return CoreL10n.t("最高")
        case "ultra":
            return CoreL10n.t("极致")
        default:
            return effort.trimmingCharacters(in: .whitespacesAndNewlines)
        }
    }
}

public struct AgentChatMessage: Identifiable, Equatable, Sendable {
    public var id: String
    public var runId: String
    public var role: AgentMessageRole
    public var text: String
    public var attachments: [AgentAttachmentItem]
    public var thinking: String
    public var tools: [AgentToolItem]
    public var statusText: String
    public var model: String
    public var isStreaming: Bool
    public var durationMs: Int64
    public var inputTokens: Int
    public var outputTokens: Int
    public var exitCode: Int?
    public var error: String?
    public var agentId: String
    public var agentName: String
    public var checkpointId: String
    public var changedFiles: Int
    public var additions: Int
    public var deletions: Int
    public var approval: AgentApprovalRequest?
    public var approvals: [AgentApprovalRequest]
    public var question: AgentQuestionRequest?
    public var questions: [AgentQuestionRequest]
    public var artifacts: [AgentArtifact]
    public var escalateHint: AgentEscalateHint?
    public var activePhase: String
    public var startedAt: Date?
    public var isCancelled: Bool
    public var blocks: [AgentMessageBlock]

    public init(
        id: String,
        runId: String = "",
        role: AgentMessageRole,
        text: String = "",
        attachments: [AgentAttachmentItem] = [],
        thinking: String = "",
        tools: [AgentToolItem] = [],
        statusText: String = "",
        model: String = "",
        isStreaming: Bool = false,
        durationMs: Int64 = 0,
        inputTokens: Int = 0,
        outputTokens: Int = 0,
        exitCode: Int? = nil,
        error: String? = nil,
        agentId: String = "",
        agentName: String = "",
        checkpointId: String = "",
        changedFiles: Int = 0,
        additions: Int = 0,
        deletions: Int = 0,
        approval: AgentApprovalRequest? = nil,
        approvals: [AgentApprovalRequest]? = nil,
        question: AgentQuestionRequest? = nil,
        questions: [AgentQuestionRequest]? = nil,
        artifacts: [AgentArtifact] = [],
        escalateHint: AgentEscalateHint? = nil,
        activePhase: String = "",
        startedAt: Date? = nil,
        isCancelled: Bool = false,
        blocks: [AgentMessageBlock] = []
    ) {
        self.id = id
        self.runId = runId
        self.role = role
        self.text = text
        self.attachments = attachments
        self.thinking = thinking
        self.tools = tools
        self.statusText = statusText
        self.model = model
        self.isStreaming = isStreaming
        self.durationMs = durationMs
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.exitCode = exitCode
        self.error = error
        self.agentId = agentId
        self.agentName = agentName
        self.checkpointId = checkpointId
        self.changedFiles = changedFiles
        self.additions = additions
        self.deletions = deletions
        let resolvedApprovals = approvals ?? (approval.map { [$0] } ?? [])
        let resolvedQuestions = questions ?? (question.map { [$0] } ?? [])
        self.approvals = resolvedApprovals
        self.approval = approval ?? resolvedApprovals.last(where: { $0.decision.isEmpty }) ?? resolvedApprovals.last
        self.questions = resolvedQuestions
        self.question = question ?? resolvedQuestions.last(where: { $0.status.isEmpty }) ?? resolvedQuestions.last
        self.artifacts = artifacts
        self.escalateHint = escalateHint
        self.activePhase = activePhase
        self.startedAt = startedAt
        self.isCancelled = isCancelled
        self.blocks = blocks
    }

    public var effectiveApprovals: [AgentApprovalRequest] {
        if !approvals.isEmpty { return approvals }
        if let approval { return [approval] }
        return []
    }

    public var effectiveQuestions: [AgentQuestionRequest] {
        if !questions.isEmpty { return questions }
        if let question { return [question] }
        return []
    }
}

public enum AgentSendError: Error, Equatable, Sendable {
    case channelNotOpen
    case payloadTooLarge(maxBytes: Int)
    case encodeFailed

    public var localizedMessage: String {
        switch self {
        case .channelNotOpen:
            return CoreL10n.t("Agent 通道未就绪，请稍候重试。")
        case .payloadTooLarge(let maxBytes):
            return CoreL10n.f("消息内容超过单帧上限（%ld KiB），请精简后重试。", max(1, maxBytes / 1024))
        case .encodeFailed:
            return CoreL10n.t("编码 Agent 消息失败。")
        }
    }
}

public enum AgentErrorText {
    public static var attachmentTooLarge: String { CoreL10n.t("单个附件不能超过 20 MB。") }
    public static var workspaceRequired: String { CoreL10n.t("请先选择一个已授权的工作目录。") }
    public static var attachmentLimitReached: String { CoreL10n.t("每条消息最多附加 8 个文件。") }
    public static var attachmentsStillUploading: String { CoreL10n.t("请等待附件上传完成后再发送。") }

    public static func localized(code: String?, fallback: String?) -> String {
        let normCode = code?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
        switch normCode {
        case "disabled":
            return CoreL10n.t("目标设备已关闭远程 AI Agent 或禁止访客访问，请在电脑端检查设置。")
        case "forbidden":
            return CoreL10n.t("当前会话没有执行该操作的权限。")
        case "frame_too_large":
            return CoreL10n.t("远端返回的单帧数据过大，已拦截该消息。")
        case "conversation_not_allowed":
            return CoreL10n.t("无法续接该历史会话，请新建对话后重试。")
        case "pty_input_backpressure":
            return CoreL10n.t("终端输入队列繁忙，请稍候再试。")
        case "no_allowed_roots":
            return CoreL10n.t("被控端尚未配置允许的工作目录。")
        case "workspace_not_allowed":
            return CoreL10n.t("所选目录不在被控端允许的工作目录白名单内。")
        case "agent_not_allowed":
            return CoreL10n.t("所选 AI Agent 未启用或不在白名单内。")
        case "stream_not_supported":
            return CoreL10n.t("当前 AI Agent 不支持结构化对话模式，请切换至终端模式。")
        case "pty_not_supported":
            return CoreL10n.t("当前 AI Agent 不支持交互终端模式，请切换至对话模式。")
        case "run_already_active":
            return CoreL10n.t("当前已有正在执行的任务，请等待完成或先停止。")
        case "pty_not_active":
            return CoreL10n.t("远程终端尚未启动或已退出，请重启终端后重试。")
        case "no_active_console_user":
            return CoreL10n.t("被控端当前没有活动的桌面登录用户，无法启动远程会话。")
        case "too_many_requests":
            return CoreL10n.t("请求过于频繁，请稍候重试。")
        case "invalid_workspace":
            return CoreL10n.t("工作目录路径无效或不存在，请检查路径后重试。")
        case "policy_error":
            return CoreL10n.t("无法加载目标设备的 AI Agent 策略配置，请检查电脑端配置后重试。")
        case "agent_not_enabled":
            return CoreL10n.t("目标设备已关闭远程 AI Agent 模式或无权访问，请检查账号登录或宿主机策略后重试。")
        case "invalid_message":
            return CoreL10n.t("消息格式无效，请升级两侧 DeskPeer 后重试。")
        case "pty_resize_failed":
            return CoreL10n.t("调整远程终端窗口尺寸失败。")
        case "invalid_pty_input":
            return CoreL10n.t("发送的终端输入数据无效。")
        case "attachment_too_large":
            return CoreL10n.t("附件超过被控端大小上限（20 MB）。")
        case "attachment_limit":
            return CoreL10n.t("本次会话的附件数量或总大小已达上限。")
        case "attachment_not_found":
            return CoreL10n.t("部分附件在被控端已失效，请重新上传后再发送。")
        case "upload_failed":
            return CoreL10n.t("上传附件到被控端工作区失败。")
        case "upload_not_found":
            return CoreL10n.t("附件上传会话已过期，请重新选择上传。")
        case "upload_exists":
            return CoreL10n.t("被控端拒绝了重复的附件上传 ID。")
        case "not_git_repo":
            return CoreL10n.t("当前工作目录不是 Git 仓库，无法执行该操作。")
        case "file_not_found":
            return CoreL10n.t("未找到目标文件。")
        case "file_too_large":
            return CoreL10n.t("目标文件过大，超出预览上限。")
        case "binary_file":
            return CoreL10n.t("目标文件为二进制文件，无法以文本预览。")
        case "snapshot_unavailable":
            return CoreL10n.t("当前无法截取被控端桌面画面。")
        case "artifact_not_found":
            return CoreL10n.t("未找到对应的输出产物或文件已失效。")
        case "checkpoint_not_found":
            return CoreL10n.t("未找到对应的 Git 检查点，无法回滚。")
        case "approval_not_found":
            return CoreL10n.t("该审批请求已失效或已处理。")
        case "task_not_found":
            return CoreL10n.t("未找到对应的后台任务。")
        case "task_limit":
            return CoreL10n.t("被控端后台任务数量已达上限，请先清理已完成任务。")
        case "no_reviewer_available":
            return CoreL10n.t("没有可用于交叉审查的其他已启用 AI Agent。")
        case "browse_failed":
            return CoreL10n.t("无法打开远端目录。")
        case "path_forbidden":
            return CoreL10n.t("该远端路径不在允许访问的目录范围内。")
        case "invalid_path":
            return CoreL10n.t("所选远端文件无法作为附件添加。")
        default:
            let trimmed = fallback?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            return trimmed.isEmpty ? CoreL10n.t("远程 AI Agent 发生错误") : trimmed
        }
    }

    public static func hostBrowseError(code: String?, fallback: String?) -> String {
        let normCode = code?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
        let lowerMsg = fallback?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
        if normCode == "invalid_message" && lowerMsg.contains("unknown agent message type") {
            return CoreL10n.t("被控端需要更新至新版 DeskPeer，才能直接浏览并附加远端电脑文件。")
        }
        return localized(code: code, fallback: fallback)
    }
}

public struct AgentSessionState: Equatable, Sendable {
    public var catalogLoaded: Bool
    public var awaitingFreshCatalog: Bool
    public var agents: [AgentDescriptor]
    public var allowedRoots: [String]
    public var discoveredWorkspaces: [AgentDiscoveredWorkspace]
    public var canManageRoots: Bool
    public var recentSessions: [AgentHistoryItem]
    public var selectedAgentId: String
    public var selectedCwd: String
    public var selectedMode: String
    public var selectedModelByAgent: [String: String]
    public var selectedEffortByAgent: [String: String]
    public var conversationId: String
    public var interactionMode: AgentInteractionMode
    public var dirsByPath: [String: [AgentDirEntry]]
    public var browsingDir: String
    public var isLoadingDirs: Bool
    public var pendingListDirsRequestId: String?
    public var pendingHistoryLoadRequestId: String?
    public var pendingTaskSubscribeRequestId: String?
    public var isRefreshingCatalog: Bool
    public var addingRootPath: String?
    public var pendingAddRootRequestId: String?
    public var messages: [AgentChatMessage]
    public var pendingAttachments: [AgentAttachmentItem]
    public var activeRunId: String?
    public var awaitingReattachReplay: Bool
    public var discardedRunIds: Set<String>
    public var detachedRuns: [String: AgentDetachedRun]
    var detachedRunOrder: [String]
    var discardedRunOrder: [String]
    var staleListDirsRequestIds: [String]
    public var ptyGeneration: UInt64
    public var ptyReady: Bool
    public var ptyExited: Bool
    public var ptyExitCode: Int?
    public var ptyError: String?
    public var ptyLines: [String]
    public var ptyTitle: String
    public var ptyModel: String
    public var ptyEffort: String
    public var statusBanner: String?
    public var errorBanner: String?
    public var approvalPolicy: String
    public var supportsSnapshot: Bool
    public var supportsTasks: Bool
    public var activeTaskId: String?
    public var lastSeq: Int64
    public var tasks: [AgentTaskSummary]
    public var isLoadingTasks: Bool
    public var latestDiff: AgentGitDiff?
    public var isLoadingDiff: Bool
    public var diffError: String?
    public var filePreview: AgentFilePreview?
    public var isLoadingFilePreview: Bool
    public var filePreviewError: String?
    public var searchFilesResults: [AgentFileMatch]
    public var isSearchingFiles: Bool
    public var downloadedArtifacts: [String: AgentDownloadedArtifact]
    public var latestSnapshot: AgentDownloadedArtifact?
    public var isCapturingSnapshot: Bool
    public var reviewResult: AgentReviewResult?
    public var isRunningReview: Bool
    public var reviewError: String?
    public var pendingApproval: AgentApprovalRequest?
    public var pendingQuestion: AgentQuestionRequest?
    public var cockpitNotice: String?
    public var hostBrowsePath: String
    public var hostBrowseParent: String
    public var hostBrowseRoots: [AgentHostRoot]
    public var hostBrowseEntries: [AgentHostEntry]
    public var isLoadingHostBrowse: Bool
    public var hostBrowseTruncated: Bool
    public var hostBrowseError: String?
    public var pendingHostBrowseRequestId: String?
    public var canManageAgents: Bool
    public var allowExternalGuest: Bool
    public var agentEnabled: Bool
    public var manageBusy: Bool
    public var manageStatus: String
    public var manageError: String?
    public var queuedPrompts: [String]
    public var pendingSteerPrompt: String
    public var pendingSteerRequested: Bool
    public var externalInProgress: Bool
    public var useWorktree: Bool
    public var activeWorktreePath: String
    public var activeWorktreeBranch: String
    public var gitStatus: AgentGitStatus?
    public var isLoadingGitStatus: Bool
    public var gitActionBusy: Bool
    public var gitActionNotice: String
    public var worktrees: [AgentWorktreeInfo]
    public var isLoadingWorktrees: Bool
    public var worktreeActionBusy: Bool
    public var arenaRunning: Bool
    public var arenaEntries: [AgentArenaEntry]
    public var arenaError: String?
    public var workspaceContext: AgentWorkspaceContext?
    public var isLoadingWorkspaceContext: Bool
    public var supportsCrew: Bool
    public var crewModeEnabled: Bool
    public var crewAllowedAgents: [String]
    public var crewMaxParallel: Int
    public var activeCrew: AgentCrewRunSummary?
    public var crewHistory: [AgentCrewRunSummary]
    public var crewSheetOpen: Bool
    public var steerTargetDispatchId: String?
    public var steerInterrupt: Bool
    public var armedCrewAction: String
    public var armedCrewActionAtMs: Int64
    public var diffCwdOverride: String
    public var unreadDoneConversationIds: Set<String>

    public init(
        catalogLoaded: Bool = false,
        awaitingFreshCatalog: Bool = false,
        agents: [AgentDescriptor] = [],
        allowedRoots: [String] = [],
        discoveredWorkspaces: [AgentDiscoveredWorkspace] = [],
        canManageRoots: Bool = false,
        recentSessions: [AgentHistoryItem] = [],
        selectedAgentId: String = "",
        selectedCwd: String = "",
        selectedMode: String = "",
        selectedModelByAgent: [String: String] = [:],
        selectedEffortByAgent: [String: String] = [:],
        conversationId: String = "",
        interactionMode: AgentInteractionMode = .chat,
        dirsByPath: [String: [AgentDirEntry]] = [:],
        browsingDir: String = "",
        isLoadingDirs: Bool = false,
        isRefreshingCatalog: Bool = false,
        addingRootPath: String? = nil,
        pendingAddRootRequestId: String? = nil,
        messages: [AgentChatMessage] = [],
        pendingAttachments: [AgentAttachmentItem] = [],
        activeRunId: String? = nil,
        awaitingReattachReplay: Bool = false,
        discardedRunIds: Set<String> = [],
        detachedRuns: [String: AgentDetachedRun] = [:],
        ptyGeneration: UInt64 = 0,
        ptyReady: Bool = false,
        ptyExited: Bool = false,
        ptyExitCode: Int? = nil,
        ptyError: String? = nil,
        ptyLines: [String] = [],
        ptyTitle: String = "",
        ptyModel: String = "",
        ptyEffort: String = "",
        statusBanner: String? = nil,
        errorBanner: String? = nil,
        pendingListDirsRequestId: String? = nil,
        pendingHistoryLoadRequestId: String? = nil,
        approvalPolicy: String = AgentCockpitPolicy.approvalPolicyBalanced,
        supportsSnapshot: Bool = false,
        supportsTasks: Bool = false,
        activeTaskId: String? = nil,
        lastSeq: Int64 = 0,
        tasks: [AgentTaskSummary] = [],
        isLoadingTasks: Bool = false,
        latestDiff: AgentGitDiff? = nil,
        isLoadingDiff: Bool = false,
        diffError: String? = nil,
        filePreview: AgentFilePreview? = nil,
        isLoadingFilePreview: Bool = false,
        filePreviewError: String? = nil,
        searchFilesResults: [AgentFileMatch] = [],
        isSearchingFiles: Bool = false,
        downloadedArtifacts: [String: AgentDownloadedArtifact] = [:],
        latestSnapshot: AgentDownloadedArtifact? = nil,
        isCapturingSnapshot: Bool = false,
        reviewResult: AgentReviewResult? = nil,
        isRunningReview: Bool = false,
        reviewError: String? = nil,
        pendingApproval: AgentApprovalRequest? = nil,
        pendingQuestion: AgentQuestionRequest? = nil,
        cockpitNotice: String? = nil,
        hostBrowsePath: String = "",
        hostBrowseParent: String = "",
        hostBrowseRoots: [AgentHostRoot] = [],
        hostBrowseEntries: [AgentHostEntry] = [],
        isLoadingHostBrowse: Bool = false,
        hostBrowseTruncated: Bool = false,
        hostBrowseError: String? = nil,
        pendingHostBrowseRequestId: String? = nil,
        canManageAgents: Bool = false,
        allowExternalGuest: Bool = false,
        agentEnabled: Bool = false,
        manageBusy: Bool = false,
        manageStatus: String = "",
        manageError: String? = nil,
        queuedPrompts: [String] = [],
        pendingSteerPrompt: String = "",
        pendingSteerRequested: Bool = false,
        externalInProgress: Bool = false,
        useWorktree: Bool = false,
        activeWorktreePath: String = "",
        activeWorktreeBranch: String = "",
        gitStatus: AgentGitStatus? = nil,
        isLoadingGitStatus: Bool = false,
        gitActionBusy: Bool = false,
        gitActionNotice: String = "",
        worktrees: [AgentWorktreeInfo] = [],
        isLoadingWorktrees: Bool = false,
        worktreeActionBusy: Bool = false,
        arenaRunning: Bool = false,
        arenaEntries: [AgentArenaEntry] = [],
        arenaError: String? = nil,
        workspaceContext: AgentWorkspaceContext? = nil,
        isLoadingWorkspaceContext: Bool = false,
        supportsCrew: Bool = false,
        crewModeEnabled: Bool = false,
        crewAllowedAgents: [String] = [],
        crewMaxParallel: Int = AgentCrewPolicy.defaultMaxParallel,
        activeCrew: AgentCrewRunSummary? = nil,
        crewHistory: [AgentCrewRunSummary] = [],
        crewSheetOpen: Bool = false,
        steerTargetDispatchId: String? = nil,
        steerInterrupt: Bool = true,
        armedCrewAction: String = "",
        armedCrewActionAtMs: Int64 = 0,
        diffCwdOverride: String = "",
        pendingTaskSubscribeRequestId: String? = nil,
        unreadDoneConversationIds: Set<String> = []
    ) {
        self.catalogLoaded = catalogLoaded
        self.awaitingFreshCatalog = awaitingFreshCatalog
        self.agents = agents
        self.allowedRoots = allowedRoots
        self.discoveredWorkspaces = discoveredWorkspaces
        self.canManageRoots = canManageRoots
        self.recentSessions = recentSessions
        self.selectedAgentId = selectedAgentId
        self.selectedCwd = selectedCwd
        self.selectedMode = selectedMode
        self.selectedModelByAgent = selectedModelByAgent
        self.selectedEffortByAgent = selectedEffortByAgent
        self.conversationId = conversationId
        self.interactionMode = interactionMode
        self.dirsByPath = dirsByPath
        self.browsingDir = browsingDir
        self.isLoadingDirs = isLoadingDirs
        self.pendingListDirsRequestId = pendingListDirsRequestId
        self.pendingHistoryLoadRequestId = pendingHistoryLoadRequestId
        self.pendingTaskSubscribeRequestId = pendingTaskSubscribeRequestId
        self.isRefreshingCatalog = isRefreshingCatalog
        self.addingRootPath = addingRootPath
        self.pendingAddRootRequestId = pendingAddRootRequestId
        self.messages = messages
        self.pendingAttachments = pendingAttachments
        self.activeRunId = activeRunId
        self.awaitingReattachReplay = awaitingReattachReplay
        self.discardedRunIds = discardedRunIds
        self.detachedRuns = detachedRuns
        self.detachedRunOrder = Array(detachedRuns.keys)
        self.discardedRunOrder = Array(discardedRunIds)
        self.staleListDirsRequestIds = []
        self.ptyGeneration = ptyGeneration
        self.ptyReady = ptyReady
        self.ptyExited = ptyExited
        self.ptyExitCode = ptyExitCode
        self.ptyError = ptyError
        self.ptyLines = ptyLines
        self.ptyTitle = ptyTitle
        self.ptyModel = ptyModel
        self.ptyEffort = ptyEffort
        self.statusBanner = statusBanner
        self.errorBanner = errorBanner
        self.approvalPolicy = AgentCockpitPolicy.normalizeApprovalPolicy(approvalPolicy)
        self.supportsSnapshot = supportsSnapshot
        self.supportsTasks = supportsTasks
        self.activeTaskId = activeTaskId
        self.lastSeq = lastSeq
        self.tasks = tasks
        self.isLoadingTasks = isLoadingTasks
        self.latestDiff = latestDiff
        self.isLoadingDiff = isLoadingDiff
        self.diffError = diffError
        self.filePreview = filePreview
        self.isLoadingFilePreview = isLoadingFilePreview
        self.filePreviewError = filePreviewError
        self.searchFilesResults = searchFilesResults
        self.isSearchingFiles = isSearchingFiles
        self.downloadedArtifacts = downloadedArtifacts
        self.latestSnapshot = latestSnapshot
        self.isCapturingSnapshot = isCapturingSnapshot
        self.reviewResult = reviewResult
        self.isRunningReview = isRunningReview
        self.reviewError = reviewError
        self.pendingApproval = pendingApproval
        self.pendingQuestion = pendingQuestion
        self.cockpitNotice = cockpitNotice
        self.hostBrowsePath = hostBrowsePath
        self.hostBrowseParent = hostBrowseParent
        self.hostBrowseRoots = hostBrowseRoots
        self.hostBrowseEntries = hostBrowseEntries
        self.isLoadingHostBrowse = isLoadingHostBrowse
        self.hostBrowseTruncated = hostBrowseTruncated
        self.hostBrowseError = hostBrowseError
        self.pendingHostBrowseRequestId = pendingHostBrowseRequestId
        self.canManageAgents = canManageAgents
        self.allowExternalGuest = allowExternalGuest
        self.agentEnabled = agentEnabled
        self.manageBusy = manageBusy
        self.manageStatus = manageStatus
        self.manageError = manageError
        self.queuedPrompts = queuedPrompts
        self.pendingSteerPrompt = pendingSteerPrompt
        self.pendingSteerRequested = pendingSteerRequested
        self.externalInProgress = externalInProgress
        self.useWorktree = useWorktree
        self.activeWorktreePath = activeWorktreePath
        self.activeWorktreeBranch = activeWorktreeBranch
        self.gitStatus = gitStatus
        self.isLoadingGitStatus = isLoadingGitStatus
        self.gitActionBusy = gitActionBusy
        self.gitActionNotice = gitActionNotice
        self.worktrees = worktrees
        self.isLoadingWorktrees = isLoadingWorktrees
        self.worktreeActionBusy = worktreeActionBusy
        self.arenaRunning = arenaRunning
        self.arenaEntries = arenaEntries
        self.arenaError = arenaError
        self.workspaceContext = workspaceContext
        self.isLoadingWorkspaceContext = isLoadingWorkspaceContext
        self.supportsCrew = supportsCrew
        self.crewModeEnabled = crewModeEnabled
        self.crewAllowedAgents = crewAllowedAgents
        self.crewMaxParallel = AgentCrewReducer.clampMaxParallel(crewMaxParallel)
        self.activeCrew = activeCrew
        self.crewHistory = crewHistory
        self.crewSheetOpen = crewSheetOpen
        self.steerTargetDispatchId = steerTargetDispatchId
        self.steerInterrupt = steerInterrupt
        self.armedCrewAction = armedCrewAction
        self.armedCrewActionAtMs = armedCrewActionAtMs
        self.diffCwdOverride = diffCwdOverride
        self.unreadDoneConversationIds = unreadDoneConversationIds
    }

    public var isRunning: Bool { activeRunId != nil }

    public var effectiveInspectionCwd: String {
        let diffOverride = diffCwdOverride.trimmingCharacters(in: .whitespacesAndNewlines)
        if !diffOverride.isEmpty { return diffOverride }
        let wt = activeWorktreePath.trimmingCharacters(in: .whitespacesAndNewlines)
        if !wt.isEmpty { return wt }
        return selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    public var selectedAgent: AgentDescriptor? {
        agents.first { $0.id == selectedAgentId }
    }

    public var selectedModel: String {
        selectedModelByAgent[selectedAgentId] ?? ""
    }

    public var selectedEffort: String {
        selectedEffortByAgent[selectedAgentId] ?? ""
    }

    public var effectiveReasoningEfforts: [String] {
        selectedAgent?.effectiveEfforts(for: selectedModel).0 ?? []
    }

    public var effectiveDefaultEffort: String {
        selectedAgent?.effectiveEfforts(for: selectedModel).1 ?? ""
    }

    public var ptyModelOrEffortChanged: Bool {
        ptyReady && !ptyExited && (selectedModel != ptyModel || selectedEffort != ptyEffort)
    }

    public var hasSelectableAgent: Bool {
        selectedAgent?.isSelectable == true
    }

    public var canUseChat: Bool {
        guard let agent = selectedAgent, agent.isSelectable else { return false }
        return agent.supportsStream
    }

    public var canUsePty: Bool {
        guard let agent = selectedAgent, agent.isSelectable else { return false }
        return agent.supportsPty
    }

    public var hasUploadingAttachments: Bool {
        pendingAttachments.contains { $0.uploading }
    }

    public var hasReadyAttachments: Bool {
        pendingAttachments.contains { $0.ready && ($0.error?.isEmpty ?? true) }
    }

    public var canSendPrompt: Bool {
        let hasSteerTarget = !(steerTargetDispatchId?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
        return hasSelectableAgent && !selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && (!isRunning || hasSteerTarget) && !hasUploadingAttachments
    }

    public var currentDirEntries: [AgentDirEntry] {
        let raw = browsingDir.isEmpty ? selectedCwd : browsingDir
        let key = AgentPathHelper.normalizedKey(raw)
        if !key.isEmpty, let found = dirsByPath[key] {
            return found
        }
        return dirsByPath[raw] ?? []
    }
}

public enum AgentStreamReducer {
    public static let maxToolOutputBytes = 64 * 1024
    public static let maxThinkingBytes = 128 * 1024
    public static let maxMessageTextBytes = 512 * 1024
    public static let maxDiscardedRunIds = 32
    public static let transientPtyErrorCodes: Set<String> = [
        "pty_backpressure",
        "pty_input_backpressure",
        "pty_resize_failed",
        "invalid_pty_input",
    ]
    public static let globalRevocationErrorCodes: Set<String> = [
        "disabled",
        "agent_not_enabled",
        "no_allowed_roots",
    ]
    public static let fatalPtyErrorCodes: Set<String> = [
        "disabled",
        "forbidden",
        "no_allowed_roots",
        "workspace_not_allowed",
        "agent_not_allowed",
        "pty_not_supported",
        "pty_not_active",
        "no_active_console_user",
        "policy_error",
        "agent_not_enabled",
    ]
    private static let maxStaleListDirsRequestIds = 16
    private static let truncationPrefix = "…(truncated)\n"
    private static let truncationSuffix = "\n…(truncated)"

    public static var reconnectingBackgroundStatusText: String {
        CoreL10n.t("网络重连中，后台任务仍在主机继续运行…")
    }

    public static func beginAddRoot(state: AgentSessionState, cwd: String, requestId: String) -> AgentSessionState {
        let trimmed = cwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return state }
        var next = state
        let req = requestId.trimmingCharacters(in: .whitespacesAndNewlines)
        next.addingRootPath = trimmed
        next.pendingAddRootRequestId = req.isEmpty ? nil : req
        next.errorBanner = nil
        return next
    }

    public static func beginListDirs(state: AgentSessionState, cwd: String, requestId: String) -> AgentSessionState {
        let trimmed = cwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return state }
        var next = state
        let req = requestId.trimmingCharacters(in: .whitespacesAndNewlines)
        if let prev = next.pendingListDirsRequestId, !prev.isEmpty, prev != req {
            recordStaleListDirsRequestId(prev, in: &next)
        }
        next.browsingDir = trimmed
        next.isLoadingDirs = true
        next.pendingListDirsRequestId = req.isEmpty ? nil : req
        next.errorBanner = nil
        return next
    }

    public static func reduce(state: AgentSessionState, message: AgentMessage) -> AgentSessionState {
        var next = state
        let msgType = message.type.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()

        switch msgType {
        case AgentMessage.typeCatalog:
            let msgReqId = message.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if let catalog = message.catalog {
                applyCatalog(catalog, requestId: msgReqId, to: &next)
            }
            next.isRefreshingCatalog = false
            next.errorBanner = nil
            if next.statusBanner == reconnectingBackgroundStatusText &&
                next.activeRunId == nil &&
                !next.tasks.contains(where: { AgentBackgroundReattach.isActiveTaskStatus($0.status) }) {
                next.statusBanner = nil
            }
            if next.interactionMode == .pty && next.hasSelectableAgent && !next.selectedCwd.isEmpty {
                next.ptyError = nil
            }

        case AgentMessage.typeDirs:
            let msgReqId = message.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if !msgReqId.isEmpty {
                if next.staleListDirsRequestIds.contains(msgReqId) {
                    return next
                }
                if let pending = next.pendingListDirsRequestId, !pending.isEmpty, pending != msgReqId {
                    return next
                }
            }
            next.isLoadingDirs = false
            next.pendingListDirsRequestId = nil
            let dirKey = (message.cwd?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 } ?? next.browsingDir
            if !dirKey.isEmpty {
                let normKey = AgentPathHelper.normalizedKey(dirKey)
                next.dirsByPath[normKey.isEmpty ? dirKey : normKey] = message.dirs ?? []
                if next.browsingDir.isEmpty {
                    next.browsingDir = dirKey
                }
            }

        case AgentMessage.typeHistory:
            next.recentSessions = sortHistoryPinnedFirst(message.sessions ?? [])

        case AgentMessage.typeHistoryMessages:
            let msgReqId = message.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let incomingConv = message.conversationId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let isRefresh = message.refresh == true
            let hasHistMessages = next.messages.contains(where: { parseHistMessageIndex($0.id) != nil || $0.id == "hist-live" })
            let reattachingRunId: String = {
                guard !isRefresh, let rid = next.activeRunId?.trimmingCharacters(in: .whitespacesAndNewlines), !rid.isEmpty else {
                    return ""
                }
                return rid
            }()
            let matchedLoadReq = !msgReqId.isEmpty && msgReqId == next.pendingHistoryLoadRequestId
            let hasSettledTaskTurnOnly = !isRefresh &&
                reattachingRunId.isEmpty &&
                next.messages.contains(where: { !$0.runId.isEmpty && !$0.id.hasPrefix("hist-") }) &&
                (matchedLoadReq || (
                    !incomingConv.isEmpty &&
                        !next.conversationId.isEmpty &&
                        incomingConv == next.conversationId &&
                        (!hasHistMessages && next.messages.allSatisfy({ !$0.runId.isEmpty }))
                ))
            if isRefresh {
                if incomingConv.isEmpty || next.conversationId.isEmpty || incomingConv != next.conversationId || next.isRunning {
                    return next
                }
                if let pending = next.pendingHistoryLoadRequestId, !pending.isEmpty, !msgReqId.isEmpty, pending != msgReqId {
                    return next
                }
                if !msgReqId.isEmpty && msgReqId == next.pendingHistoryLoadRequestId {
                    next.pendingHistoryLoadRequestId = nil
                }
            } else {
                if let pending = next.pendingHistoryLoadRequestId, !pending.isEmpty, !msgReqId.isEmpty, pending != msgReqId {
                    return next
                }
                if !incomingConv.isEmpty && !next.conversationId.isEmpty && incomingConv != next.conversationId {
                    return next
                }
                if !incomingConv.isEmpty && next.conversationId.isEmpty {
                    return next
                }
                if msgReqId.isEmpty || msgReqId == next.pendingHistoryLoadRequestId {
                    next.pendingHistoryLoadRequestId = nil
                }
                if hasHistMessages && !matchedLoadReq {
                    return next
                }
                if reattachingRunId.isEmpty && !next.messages.isEmpty && !hasSettledTaskTurnOnly && !matchedLoadReq {
                    return next
                }
                if !reattachingRunId.isEmpty && next.messages.contains(where: { $0.runId != reattachingRunId }) && !matchedLoadReq {
                    return next
                }
            }
            let aid = message.agentId?.trimmingCharacters(in: .whitespacesAndNewlines)
            let resolvedAgentId = (aid?.isEmpty == false) ? aid! : next.selectedAgentId
            let resolvedAgentName = resolvedAgentDisplayName(in: next, agentId: resolvedAgentId)
            var prevStartedById: [String: Date] = [:]
            for old in next.messages {
                if let s = old.startedAt {
                    prevStartedById[old.id] = s
                }
            }
            let rawMessages = message.messages ?? []
            let convInProgress = message.inProgress == true
            if isRefresh && rawMessages.isEmpty && !next.messages.isEmpty {
                if !convInProgress {
                    settleExternalLiveHistoryInPlace(&next)
                } else {
                    next.externalInProgress = !next.isRunning
                }
                next.errorBanner = nil
                return next
            }
            let msgBaseOffset = max(0, (message.totalMessages ?? rawMessages.count) - rawMessages.count)
            let lastAssistantIdx = rawMessages.lastIndex(where: { $0.role.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "user" })
            var restored: [AgentChatMessage] = []
            for (idx, hm) in rawMessages.enumerated() {
                let absNum = msgBaseOffset + idx + 1
                let role: AgentMessageRole = hm.role.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "user" ? .user : .assistant
                var text = hm.text.trimmingCharacters(in: .whitespacesAndNewlines)
                var thinking = hm.thinking.trimmingCharacters(in: .whitespacesAndNewlines)
                let isStreaming = role == .assistant && (hm.inProgress || (convInProgress && idx == lastAssistantIdx))
                let toolBaseOffset = max(0, hm.totalTools - hm.tools.count)
                let tools: [AgentToolItem] = role == .assistant ? hm.tools.enumerated().map { tIdx, t in
                    let rawStatus = t.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                    let status: AgentToolStatus
                    switch rawStatus {
                    case "error":
                        status = .failed
                    case "running":
                        status = .running
                    default:
                        status = .succeeded
                    }
                    let name = t.name.trimmingCharacters(in: .whitespacesAndNewlines)
                    let cleanId = t.id.trimmingCharacters(in: .whitespacesAndNewlines)
                    let simpleId = "ht-\(tIdx + 1)"
                    let referencedSimple = hm.blocks.contains {
                        $0.kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "tool" &&
                            $0.toolId.trimmingCharacters(in: .whitespacesAndNewlines) == simpleId
                    }
                    let resolvedId: String
                    if !cleanId.isEmpty {
                        resolvedId = cleanId
                    } else if referencedSimple || hm.totalTools <= 0 {
                        resolvedId = simpleId
                    } else {
                        resolvedId = "ht-\(absNum)-\(toolBaseOffset + tIdx + 1)"
                    }
                    return AgentToolItem(
                        id: resolvedId,
                        name: name.isEmpty ? "tool" : name,
                        summary: t.summary.trimmingCharacters(in: .whitespacesAndNewlines),
                        output: t.output.trimmingCharacters(in: .whitespacesAndNewlines),
                        status: status
                    )
                } : []
                let chatBlocks: [AgentMessageBlock] = {
                    guard role == .assistant else { return [] }
                    if !hm.blocks.isEmpty {
                        var converted: [AgentMessageBlock] = []
                        var seenToolIds = Set<String>()
                        for hb in hm.blocks {
                            switch hb.kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
                            case AgentMessageBlock.kindThinking:
                                let bt = hb.text.trimmingCharacters(in: .whitespacesAndNewlines)
                                guard !bt.isEmpty else { continue }
                                if converted.last?.kind == AgentMessageBlock.kindThinking {
                                    converted[converted.count - 1].text += "\n\n" + bt
                                } else {
                                    converted.append(AgentMessageBlock(kind: AgentMessageBlock.kindThinking, text: bt))
                                }
                            case AgentMessageBlock.kindText:
                                let bt = hb.text.trimmingCharacters(in: .whitespacesAndNewlines)
                                guard !bt.isEmpty else { continue }
                                if converted.last?.kind == AgentMessageBlock.kindText {
                                    converted[converted.count - 1].text += "\n\n" + bt
                                } else {
                                    converted.append(AgentMessageBlock(kind: AgentMessageBlock.kindText, text: bt))
                                }
                            case AgentMessageBlock.kindTool:
                                let tid = hb.toolId.trimmingCharacters(in: .whitespacesAndNewlines)
                                if !tid.isEmpty && tools.contains(where: { $0.id == tid }) && seenToolIds.insert(tid).inserted {
                                    converted.append(AgentMessageBlock(kind: AgentMessageBlock.kindTool, toolId: tid))
                                }
                            default:
                                break
                            }
                        }
                        for tool in tools where seenToolIds.insert(tool.id).inserted {
                            converted.append(AgentMessageBlock(kind: AgentMessageBlock.kindTool, toolId: tool.id))
                        }
                        if !converted.isEmpty {
                            return converted
                        }
                    }
                    var fallback: [AgentMessageBlock] = []
                    if !thinking.isEmpty {
                        fallback.append(AgentMessageBlock(kind: AgentMessageBlock.kindThinking, text: thinking))
                    }
                    for tool in tools {
                        fallback.append(AgentMessageBlock(kind: AgentMessageBlock.kindTool, toolId: tool.id))
                    }
                    if !text.isEmpty {
                        fallback.append(AgentMessageBlock(kind: AgentMessageBlock.kindText, text: text))
                    }
                    return fallback
                }()
                if role == .assistant {
                    if text.isEmpty {
                        text = chatBlocks
                            .filter { $0.kind == AgentMessageBlock.kindText && !$0.text.isEmpty }
                            .map(\.text)
                            .joined(separator: "\n\n")
                    }
                    if thinking.isEmpty {
                        thinking = chatBlocks
                            .filter { $0.kind == AgentMessageBlock.kindThinking && !$0.text.isEmpty }
                            .map(\.text)
                            .joined(separator: "\n\n")
                    }
                }
                if text.isEmpty && thinking.isEmpty && tools.isEmpty && chatBlocks.isEmpty && !isStreaming {
                    continue
                }
                let msgId = "hist-\(absNum)"
                let startedAt: Date?
                if isStreaming {
                    if let prev = prevStartedById[msgId] {
                        startedAt = prev
                    } else if role == .assistant && idx == lastAssistantIdx, let prevLive = prevStartedById["hist-live"] {
                        startedAt = prevLive
                    } else if hm.timestamp > 0 {
                        startedAt = Date(timeIntervalSince1970: TimeInterval(hm.timestamp))
                    } else {
                        startedAt = Date()
                    }
                } else {
                    startedAt = nil
                }
                restored.append(AgentChatMessage(
                    id: msgId,
                    role: role,
                    text: text,
                    thinking: thinking,
                    tools: tools,
                    model: hm.model.trimmingCharacters(in: .whitespacesAndNewlines),
                    isStreaming: isStreaming,
                    agentId: role == .assistant ? resolvedAgentId : "",
                    agentName: role == .assistant ? resolvedAgentName : "",
                    startedAt: startedAt,
                    blocks: chatBlocks
                ))
            }
            if convInProgress && (restored.isEmpty || restored.last?.role == .user) {
                restored.append(AgentChatMessage(
                    id: "hist-live",
                    role: .assistant,
                    text: "",
                    isStreaming: true,
                    agentId: resolvedAgentId,
                    agentName: resolvedAgentName,
                    startedAt: prevStartedById["hist-live"] ?? Date()
                ))
            }
            if !reattachingRunId.isEmpty {
                let settledHist = AgentBackgroundReattach.stripTrailingPartialHistoryAssistant(
                    restored,
                    stripTrailingStreamingAssistant: true
                )
                let activeTurnMsgs = next.messages.filter { $0.runId == reattachingRunId }
                let matchedTask = next.tasks.first(where: {
                    $0.taskId == next.activeTaskId || $0.runId == reattachingRunId || $0.taskId == reattachingRunId
                })
                let detached = AgentBackgroundReattach.findDetachedRun(in: next, runId: reattachingRunId, taskId: next.activeTaskId)
                next.messages = AgentBackgroundReattach.hydrateActiveTaskTurn(
                    priorMessages: settledHist,
                    existingActiveTurn: activeTurnMsgs,
                    targetRun: reattachingRunId,
                    agentId: resolvedAgentId,
                    agentName: resolvedAgentName,
                    taskTitle: matchedTask?.title ?? "",
                    taskCreatedAtSec: matchedTask?.createdAt ?? 0,
                    pendingApproval: matchedTask?.pendingApproval,
                    pendingQuestion: matchedTask?.pendingQuestion,
                    detached: detached
                )
                next.externalInProgress = false
                next.errorBanner = nil
                return next
            }
            if hasSettledTaskTurnOnly {
                let trailingRunMsgs = next.messages.filter { !$0.runId.isEmpty && !$0.id.hasPrefix("hist-") }
                next.messages = AgentBackgroundReattach.mergeFinishedTurnWithDiskHistory(
                    restored: restored,
                    existingMessages: trailingRunMsgs
                )
            } else {
                if isRefresh && msgBaseOffset > 0 {
                    var retainedPrefix: [AgentChatMessage] = []
                    for var old in next.messages {
                        guard let k = parseHistMessageIndex(old.id), k <= msgBaseOffset else { continue }
                        if old.isStreaming || old.tools.contains(where: { $0.status == .running }) {
                            old.isStreaming = false
                            old.activePhase = ""
                            old.statusText = ""
                            finishRunningTools(in: &old, failed: false)
                        }
                        retainedPrefix.append(old)
                    }
                    if !retainedPrefix.isEmpty {
                        restored = retainedPrefix + restored
                    }
                }
                next.messages = restored
            }
            next.externalInProgress = convInProgress && !next.isRunning
            if next.statusBanner == reconnectingBackgroundStatusText && !next.isRunning {
                next.statusBanner = nil
            }
            next.errorBanner = nil

        case AgentMessage.typeEvent:
            if let ev = message.event {
                applyStreamEvent(
                    ev,
                    runId: message.runId,
                    taskId: message.taskId,
                    agentId: message.agentId,
                    messageConvId: message.conversationId,
                    messageSeq: message.seq ?? 0,
                    worktreePath: message.worktreePath,
                    branch: message.branch,
                    replay: message.replay ?? false,
                    to: &next
                )
            }

        case AgentMessage.typePtyReady:
            next.ptyReady = true
            next.ptyExited = false
            next.ptyExitCode = nil
            next.ptyError = nil
            next.errorBanner = nil
            if let cid = message.conversationId?.trimmingCharacters(in: .whitespacesAndNewlines), !cid.isEmpty {
                next.conversationId = cid
                next.unreadDoneConversationIds.remove(cid)
            }

        case AgentMessage.typePtyExit:
            next.ptyReady = false
            next.ptyExited = true
            next.ptyExitCode = message.exitCode ?? 0

        case AgentMessage.typeUploadAck:
            applyUploadAck(message, to: &next)

        case AgentMessage.typeGitDiffResult,
             AgentMessage.typeGitRevertResult,
             AgentMessage.typeFilePreview,
             AgentMessage.typeSearchFilesResult,
             AgentMessage.typeRollbackResult,
             AgentMessage.typeTaskListResult,
             AgentMessage.typeTaskSubscribed,
             AgentMessage.typeTaskUpdate,
             AgentMessage.typeHandoffResult,
             AgentMessage.typeReviewResult,
             AgentMessage.typeHostBrowseResult,
             AgentMessage.typeManageAgentResult,
             AgentMessage.typeGitStatusResult,
             AgentMessage.typeGitActionResult,
             AgentMessage.typeArenaResult,
             AgentMessage.typeWorktreeListResult,
             AgentMessage.typeWorktreeActionResult,
             AgentMessage.typeWorkspaceContextResult,
             AgentMessage.typeSessionMetaResult:
            AgentCockpitReducer.reduce(message: message, state: &next)

        case AgentMessage.typeCrewSnapshot,
             AgentMessage.typeCrewListResult:
            AgentCrewReducer.reduce(message: message, state: &next)

        case AgentMessage.typeError:
            let rawRunId = message.runId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let rawTaskId = message.taskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let msgReqId = message.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let errCodeLower = message.errorCode?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
            let matchedSubReq = !msgReqId.isEmpty && msgReqId == next.pendingTaskSubscribeRequestId
            if matchedSubReq {
                next.pendingTaskSubscribeRequestId = nil
            }
            if errCodeLower == "task_not_found" {
                let resolvedTaskErr = AgentErrorText.localized(code: message.errorCode, fallback: message.error)
                let activeTaskNonEmpty = !(next.activeTaskId?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
                let matchesReattachOrActive = next.awaitingReattachReplay ||
                    matchedSubReq ||
                    (!rawTaskId.isEmpty && (rawTaskId == next.activeTaskId || rawTaskId == next.activeRunId)) ||
                    (!rawRunId.isEmpty && (rawRunId == next.activeTaskId || rawRunId == next.activeRunId)) ||
                    (rawRunId.isEmpty && rawTaskId.isEmpty && activeTaskNonEmpty)
                if matchesReattachOrActive {
                    AgentBackgroundReattach.recoverFromTaskNotFound(
                        runId: rawRunId,
                        taskId: rawTaskId,
                        resolvedError: resolvedTaskErr,
                        in: &next
                    )
                    return next
                }
                if !rawRunId.isEmpty || !rawTaskId.isEmpty {
                    AgentBackgroundReattach.removeDetachedRun(runId: rawRunId, taskId: rawTaskId, in: &next)
                    next.tasks.removeAll { t in
                        (!rawTaskId.isEmpty && (t.taskId == rawTaskId || t.runId == rawTaskId)) ||
                            (!rawRunId.isEmpty && (t.runId == rawRunId || t.taskId == rawRunId))
                    }
                    if !rawRunId.isEmpty && next.discardedRunIds.contains(rawRunId) {
                        return next
                    }
                }
            }
            if !rawRunId.isEmpty && next.discardedRunIds.contains(rawRunId) {
                let hasBgEntry = AgentBackgroundReattach.findDetachedRun(in: next, runId: rawRunId, taskId: rawTaskId) != nil ||
                    next.tasks.contains(where: { $0.runId == rawRunId || $0.taskId == rawRunId })
                if hasBgEntry {
                    let resolvedBg = AgentErrorText.localized(code: message.errorCode, fallback: message.error)
                    AgentBackgroundReattach.markTaskFinished(
                        runId: rawRunId,
                        taskId: rawTaskId,
                        terminalStatus: AgentCockpitPolicy.taskStatusError,
                        errorText: resolvedBg,
                        in: &next
                    )
                }
                return next
            }
            if rawRunId.isEmpty && !msgReqId.isEmpty && next.staleListDirsRequestIds.contains(msgReqId) {
                return next
            }
            if rawRunId.isEmpty && !msgReqId.isEmpty,
               let pendingHist = next.pendingHistoryLoadRequestId,
               pendingHist == msgReqId {
                next.pendingHistoryLoadRequestId = nil
                let code = message.errorCode?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
                if code == "invalid_message" {
                    return next
                }
            }
            if rawRunId.isEmpty && !msgReqId.isEmpty,
               let pendingHostBrowse = next.pendingHostBrowseRequestId,
               pendingHostBrowse == msgReqId {
                next.pendingHostBrowseRequestId = nil
                next.isLoadingHostBrowse = false
                next.hostBrowseError = AgentErrorText.hostBrowseError(code: message.errorCode, fallback: message.error)
                return next
            }
            let resolved = AgentErrorText.localized(code: message.errorCode, fallback: message.error)
            let matchedListDirsError: Bool
            if rawRunId.isEmpty && !msgReqId.isEmpty {
                if let pending = next.pendingListDirsRequestId, !pending.isEmpty {
                    if pending == msgReqId {
                        next.isLoadingDirs = false
                        next.pendingListDirsRequestId = nil
                        matchedListDirsError = true
                    } else {
                        matchedListDirsError = false
                    }
                } else {
                    next.isLoadingDirs = false
                    matchedListDirsError = false
                }
            } else if rawRunId.isEmpty {
                next.isLoadingDirs = false
                next.pendingListDirsRequestId = nil
                matchedListDirsError = false
            } else {
                matchedListDirsError = false
            }
            next.isRefreshingCatalog = false
            let matchedAddRootError: Bool
            if rawRunId.isEmpty {
                if let pendingAddReq = next.pendingAddRootRequestId, !pendingAddReq.isEmpty {
                    if msgReqId.isEmpty || msgReqId == pendingAddReq {
                        next.addingRootPath = nil
                        next.pendingAddRootRequestId = nil
                        matchedAddRootError = !msgReqId.isEmpty
                    } else {
                        matchedAddRootError = false
                    }
                } else if !matchedListDirsError {
                    next.addingRootPath = nil
                    matchedAddRootError = false
                } else {
                    matchedAddRootError = false
                }
            } else {
                matchedAddRootError = false
            }
            let incomingUploadId = message.uploadId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if !incomingUploadId.isEmpty,
               let attIdx = next.pendingAttachments.firstIndex(where: { $0.id == incomingUploadId }) {
                if !next.pendingAttachments[attIdx].hostPath.isEmpty {
                    next.pendingAttachments.remove(at: attIdx)
                    next.hostBrowseError = AgentErrorText.hostBrowseError(code: message.errorCode, fallback: message.error)
                    return next
                }
                next.pendingAttachments[attIdx].uploading = false
                next.pendingAttachments[attIdx].ready = false
                next.pendingAttachments[attIdx].error = resolved
                next.errorBanner = resolved
                return next
            }
            if !rawRunId.isEmpty {
                if let arenaIdx = next.arenaEntries.firstIndex(where: { $0.runId == rawRunId || $0.taskId == rawRunId }) {
                    next.arenaEntries[arenaIdx].status = "error"
                    next.arenaEntries[arenaIdx].error = resolved
                    return next
                }
                recordDiscardedRunId(rawRunId, in: &next)
                if let idx = next.messages.lastIndex(where: { $0.role == .assistant && $0.runId == rawRunId }) {
                    next.messages[idx].isStreaming = false
                    next.messages[idx].activePhase = ""
                    next.messages[idx].statusText = ""
                    next.messages[idx].error = resolved
                    finishRunningTools(in: &next.messages[idx], failed: true)
                } else {
                    next.errorBanner = resolved
                }
                if next.activeRunId == rawRunId {
                    next.activeRunId = nil
                    next.pendingApproval = nil
                    next.pendingQuestion = nil
                }
                AgentBackgroundReattach.markTaskFinished(
                    runId: rawRunId,
                    taskId: rawTaskId.isEmpty ? next.activeTaskId : rawTaskId,
                    terminalStatus: AgentCockpitPolicy.taskStatusError,
                    errorText: resolved,
                    in: &next
                )
            } else {
                next.manageBusy = false
                next.isLoadingGitStatus = false
                next.gitActionBusy = false
                next.arenaRunning = false
                next.isLoadingWorktrees = false
                next.worktreeActionBusy = false
                next.isLoadingWorkspaceContext = false
                if msgReqId.hasPrefix("mgr-") {
                    next.manageError = resolved
                } else if msgReqId.hasPrefix("git-") {
                    next.diffError = resolved
                } else if msgReqId.hasPrefix("arn-") || msgReqId.hasPrefix("wkt-") {
                    next.arenaError = resolved
                }
                next.errorBanner = resolved
                let errCode = message.errorCode?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
                let isTransientPty = Self.transientPtyErrorCodes.contains(errCode)
                let isGlobalRevocation = Self.globalRevocationErrorCodes.contains(errCode)
                let isFatalPtyCode = Self.fatalPtyErrorCodes.contains(errCode) || (errCode.contains("pty") && !isTransientPty)
                if isGlobalRevocation || isFatalPtyCode {
                    next.ptyReady = false
                    next.ptyError = resolved
                } else if next.interactionMode == .pty && !matchedListDirsError && !matchedAddRootError {
                    if isTransientPty && next.ptyReady {
                        // Keep live PTY active; errorBanner surfaces the transient warning.
                    } else {
                        next.ptyError = resolved
                        next.ptyReady = false
                    }
                }
            }

        default:
            break
        }

        return next
    }

    public static func beginAttachmentUpload(state: AgentSessionState, item: AgentAttachmentItem) -> AgentSessionState {
        var next = state
        next.pendingAttachments.removeAll { $0.id == item.id }
        next.pendingAttachments.append(item)
        next.errorBanner = nil
        return next
    }

    public static func updateAttachmentProgress(state: AgentSessionState, uploadId: String, progress: Double) -> AgentSessionState {
        var next = state
        if let idx = next.pendingAttachments.firstIndex(where: { $0.id == uploadId && $0.uploading }) {
            next.pendingAttachments[idx].progress = min(1.0, max(0.0, progress))
        }
        return next
    }

    public static func failAttachmentUpload(state: AgentSessionState, uploadId: String, error: String) -> AgentSessionState {
        var next = state
        let cleaned = error.trimmingCharacters(in: .whitespacesAndNewlines)
        if let idx = next.pendingAttachments.firstIndex(where: { $0.id == uploadId }) {
            next.pendingAttachments[idx].uploading = false
            next.pendingAttachments[idx].ready = false
            next.pendingAttachments[idx].error = cleaned.isEmpty ? CoreL10n.t("上传附件失败") : cleaned
        }
        if !cleaned.isEmpty {
            next.errorBanner = cleaned
        }
        return next
    }

    public static func removeAttachment(state: AgentSessionState, uploadId: String) -> AgentSessionState {
        var next = state
        next.pendingAttachments.removeAll { $0.id == uploadId }
        return next
    }

    public static func appendUserPrompt(
        state: AgentSessionState,
        runId: String,
        prompt: String,
        attachments: [AgentAttachmentItem] = [],
        clearPendingAttachments: Bool = true
    ) -> AgentSessionState {
        var next = state
        settleExternalLiveHistoryInPlace(&next)
        next.discardedRunIds.remove(runId)
        next.discardedRunOrder.removeAll { $0 == runId }
        let aid = state.selectedAgentId
        let aname = resolvedAgentDisplayName(in: state, agentId: aid)
        let userMsg = AgentChatMessage(
            id: "\(runId)-user",
            runId: runId,
            role: .user,
            text: prompt,
            attachments: attachments,
            isStreaming: false
        )
        let assistantMsg = AgentChatMessage(
            id: runId,
            runId: runId,
            role: .assistant,
            text: "",
            isStreaming: true,
            agentId: aid,
            agentName: aname,
            activePhase: "starting",
            startedAt: Date()
        )
        next.messages.append(userMsg)
        next.messages.append(assistantMsg)
        if clearPendingAttachments {
            next.pendingAttachments = []
        }
        next.activeRunId = runId
        next.activeTaskId = runId
        next.lastSeq = 0
        next.awaitingReattachReplay = false
        if !next.useWorktree {
            next.activeWorktreePath = ""
            next.activeWorktreeBranch = ""
        }
        next.pendingHistoryLoadRequestId = nil
        next.errorBanner = nil
        next.statusBanner = nil
        return next
    }

    public static func discardActiveRun(state: AgentSessionState, error: String? = nil) -> AgentSessionState {
        var next = state
        discardActiveRunInPlace(&next, messageError: error)
        if let error, !error.isEmpty {
            next.errorBanner = error
        }
        return next
    }

    public static func pauseForTransportDisconnect(state: AgentSessionState) -> AgentSessionState {
        var next = state
        applyNonDestructiveReconnectStatus(&next)
        if !next.ptyExited {
            next.ptyReady = false
        }
        next.awaitingFreshCatalog = true
        next.isLoadingDirs = false
        next.pendingListDirsRequestId = nil
        next.isRefreshingCatalog = false
        next.addingRootPath = nil
        next.pendingAddRootRequestId = nil
        return next
    }

    public static func prepareForReconnect(state: AgentSessionState) -> AgentSessionState {
        var next = state
        applyNonDestructiveReconnectStatus(&next)
        settleExternalLiveHistoryInPlace(&next)
        clearPtyStateInPlace(&next)
        next.ptyGeneration &+= 1
        next.awaitingFreshCatalog = true
        next.dirsByPath = [:]
        next.isLoadingDirs = false
        next.pendingListDirsRequestId = nil
        next.pendingHistoryLoadRequestId = nil
        next.pendingTaskSubscribeRequestId = nil
        next.staleListDirsRequestIds.removeAll()
        next.isRefreshingCatalog = false
        next.addingRootPath = nil
        next.pendingAddRootRequestId = nil
        next.pendingAttachments = []
        next.pendingSteerPrompt = ""
        next.pendingSteerRequested = false
        next.manageBusy = false
        next.isLoadingGitStatus = false
        next.gitActionBusy = false
        next.arenaRunning = false
        next.isLoadingWorktrees = false
        next.worktreeActionBusy = false
        next.isLoadingWorkspaceContext = false
        next.errorBanner = nil
        return next
    }

    private static func applyNonDestructiveReconnectStatus(_ state: inout AgentSessionState) {
        let activeRun = state.activeRunId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let activeTask = state.activeTaskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let hasActiveForeground = !activeRun.isEmpty || !activeTask.isEmpty
        if hasActiveForeground {
            let resolvedRun = !activeRun.isEmpty ? activeRun : activeTask
            let resolvedTask = !activeTask.isEmpty ? activeTask : activeRun
            state.activeRunId = resolvedRun
            state.activeTaskId = resolvedTask
            AgentBackgroundReattach.unignoreRunIds([resolvedRun, resolvedTask], in: &state)
            if let idx = state.messages.lastIndex(where: { $0.role == .assistant && ($0.runId == resolvedRun || $0.id == resolvedRun) }) {
                state.messages[idx].isStreaming = true
                state.messages[idx].isCancelled = false
                state.messages[idx].statusText = reconnectingBackgroundStatusText
            }
            state.statusBanner = reconnectingBackgroundStatusText
        } else if !state.detachedRuns.isEmpty ||
            state.tasks.contains(where: { AgentBackgroundReattach.isActiveTaskStatus($0.status) }) {
            state.statusBanner = reconnectingBackgroundStatusText
        }
    }

    public static func adoptActiveCatalogTask(_ task: AgentTaskSummary, in state: AgentSessionState) -> AgentSessionState {
        var next = state
        let targetRun = task.runId.isEmpty ? task.taskId : task.runId
        guard !targetRun.isEmpty else { return next }
        AgentBackgroundReattach.unignoreRunIds([targetRun, task.taskId], in: &next)
        if !task.agentId.isEmpty {
            next.selectedAgentId = task.agentId
        }
        if !task.cwd.isEmpty {
            next.selectedCwd = task.cwd
            next.browsingDir = task.cwd
        }
        let cleanConv = task.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cleanConv.isEmpty {
            next.conversationId = cleanConv
            next.unreadDoneConversationIds.remove(cleanConv)
        }
        let detached = AgentBackgroundReattach.findDetachedRun(in: next, runId: targetRun, taskId: task.taskId)
        let aname = resolvedAgentDisplayName(in: next, agentId: next.selectedAgentId)
        let priorHist = next.messages.filter { $0.id.hasPrefix("hist-") }
        let existingActive = next.messages.filter { $0.runId == targetRun }
        next.messages = AgentBackgroundReattach.hydrateActiveTaskTurn(
            priorMessages: priorHist,
            existingActiveTurn: existingActive,
            targetRun: targetRun,
            agentId: next.selectedAgentId,
            agentName: aname,
            taskTitle: task.title,
            taskCreatedAtSec: task.createdAt,
            pendingApproval: task.pendingApproval,
            pendingQuestion: task.pendingQuestion,
            detached: detached
        )
        next.activeRunId = targetRun
        next.activeTaskId = task.taskId
        next.lastSeq = 0
        next.awaitingReattachReplay = true
        next.pendingApproval = task.pendingApproval
        next.pendingQuestion = task.pendingQuestion
        next.externalInProgress = false
        return next
    }

    public static func applyPtySnapshot(
        state: AgentSessionState,
        generation: UInt64,
        lines: [String],
        title: String,
        markReady: Bool
    ) -> AgentSessionState {
        guard generation == state.ptyGeneration else { return state }
        var next = state
        next.ptyLines = lines
        if !title.isEmpty {
            next.ptyTitle = title
        }
        if markReady && !next.ptyExited {
            next.ptyReady = true
        }
        return next
    }

    public static func detachActiveRunForTaskSwitch(state: AgentSessionState, targetTaskId: String, sinceSeq: Int64 = 0) -> AgentSessionState {
        var next = state
        AgentBackgroundReattach.detachActiveRunInPlace(&next)
        let targetRun = next.tasks.first(where: { $0.taskId == targetTaskId })?.runId ?? ""
        AgentBackgroundReattach.unignoreRunIds([targetTaskId, targetRun], in: &next)
        next.activeTaskId = targetTaskId
        next.lastSeq = sinceSeq
        next.awaitingReattachReplay = (sinceSeq <= 0)
        next.messages = []
        next.errorBanner = nil
        return next
    }

    public static func selectAgent(state: AgentSessionState, agentId: String) -> AgentSessionState {
        var next = state
        let trimmed = agentId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return next }
        if let target = next.agents.first(where: { $0.id == trimmed }), !target.isSelectable {
            return next
        }
        let previousMode = next.interactionMode
        let changed = (next.selectedAgentId != trimmed)
        if changed {
            AgentBackgroundReattach.detachActiveRunInPlace(&next)
            for msg in next.messages where !msg.runId.isEmpty {
                recordDiscardedRunId(msg.runId, in: &next)
            }
        }
        next.selectedAgentId = trimmed
        if let agent = next.agents.first(where: { $0.id == trimmed }) {
            if changed || next.selectedMode.isEmpty || (!agent.modes.isEmpty && !agent.modes.contains(next.selectedMode)) {
                next.selectedMode = !agent.defaultMode.isEmpty ? agent.defaultMode : (agent.modes.first ?? AgentPermissionMode.ask)
            }
            enforceInteractionMode(for: agent, state: &next)
        }
        if previousMode == .pty && next.interactionMode == .chat {
            clearPtyStateInPlace(&next)
        }
        if changed {
            next.conversationId = ""
            next.messages = []
            next.activeTaskId = nil
            next.lastSeq = 0
            next.externalInProgress = false
            next.activeWorktreePath = ""
            next.activeWorktreeBranch = ""
            next.pendingHistoryLoadRequestId = nil
            next.pendingTaskSubscribeRequestId = nil
            next.queuedPrompts = []
            next.pendingSteerPrompt = ""
            next.activeCrew = AgentCrewReducer.pickCrewForWorkspace(history: next.crewHistory, cwd: next.selectedCwd)
            next.pendingApproval = nil
            next.pendingQuestion = nil
            next.steerTargetDispatchId = nil
            next.armedCrewAction = ""
            next.armedCrewActionAtMs = 0
            next.diffCwdOverride = ""
            next.statusBanner = nil
            next.errorBanner = nil
        }
        return next
    }

    public static func selectWorkspace(state: AgentSessionState, cwd: String) -> AgentSessionState {
        var next = state
        let trimmed = cwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return next }
        if !AgentPathHelper.pathsEqual(next.selectedCwd, trimmed) {
            AgentBackgroundReattach.detachActiveRunInPlace(&next)
            for msg in next.messages where !msg.runId.isEmpty {
                recordDiscardedRunId(msg.runId, in: &next)
            }
            next.selectedCwd = trimmed
            next.browsingDir = trimmed
            next.conversationId = ""
            next.messages = []
            next.activeTaskId = nil
            next.lastSeq = 0
            next.externalInProgress = false
            next.activeWorktreePath = ""
            next.activeWorktreeBranch = ""
            next.pendingHistoryLoadRequestId = nil
            next.pendingTaskSubscribeRequestId = nil
            next.pendingAttachments = []
            next.queuedPrompts = []
            next.pendingSteerPrompt = ""
            next.activeCrew = AgentCrewReducer.pickCrewForWorkspace(history: next.crewHistory, cwd: trimmed)
            next.pendingApproval = nil
            next.pendingQuestion = nil
            next.steerTargetDispatchId = nil
            next.armedCrewAction = ""
            next.armedCrewActionAtMs = 0
            next.diffCwdOverride = ""
            next.statusBanner = nil
            next.errorBanner = nil
        }
        return next
    }

    public static func selectMode(state: AgentSessionState, mode: String) -> AgentSessionState {
        var next = state
        next.selectedMode = mode.trimmingCharacters(in: .whitespacesAndNewlines)
        return next
    }

    private static func clampEffort(for agent: AgentDescriptor?, model: String, effort: String) -> String {
        let norm = effort.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !norm.isEmpty, let agent else { return norm }
        let supported = agent.effectiveEfforts(for: model).0
        guard !supported.isEmpty else { return "" }
        return supported.first(where: { $0.caseInsensitiveCompare(norm) == .orderedSame })?
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased() ?? ""
    }

    public static func selectModel(state: AgentSessionState, model: String) -> AgentSessionState {
        var next = state
        let aid = next.selectedAgentId
        guard !aid.isEmpty else { return next }
        let trimmed = model.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            next.selectedModelByAgent.removeValue(forKey: aid)
        } else {
            next.selectedModelByAgent[aid] = trimmed
        }
        let curEff = next.selectedEffortByAgent[aid] ?? ""
        let clamped = clampEffort(for: next.selectedAgent, model: trimmed, effort: curEff)
        if clamped.isEmpty {
            next.selectedEffortByAgent.removeValue(forKey: aid)
        } else {
            next.selectedEffortByAgent[aid] = clamped
        }
        return next
    }

    public static func selectEffort(state: AgentSessionState, effort: String) -> AgentSessionState {
        var next = state
        let aid = next.selectedAgentId
        guard !aid.isEmpty else { return next }
        let clamped = clampEffort(for: next.selectedAgent, model: next.selectedModel, effort: effort)
        if clamped.isEmpty {
            next.selectedEffortByAgent.removeValue(forKey: aid)
        } else {
            next.selectedEffortByAgent[aid] = clamped
        }
        return next
    }

    public static func openHistory(state: AgentSessionState, item: AgentHistoryItem) -> AgentSessionState {
        var next = state
        let targetAgentId = item.agentId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !targetAgentId.isEmpty && !next.agents.isEmpty {
            guard let agent = next.agents.first(where: { $0.id == targetAgentId }), agent.isSelectable else {
                let existing = next.agents.first(where: { $0.id == targetAgentId })
                let display = (existing?.name.isEmpty == false) ? existing!.name : targetAgentId
                let reason = existing?.statusReason.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                if !reason.isEmpty {
                    next.errorBanner = CoreL10n.f("Agent %@ 当前不可用：%@", display, reason)
                } else {
                    next.errorBanner = CoreL10n.f("Agent %@ 当前不可用，无法打开该历史会话。", display)
                }
                return next
            }
        }
        let previousMode = next.interactionMode
        AgentBackgroundReattach.detachActiveRunInPlace(&next)
        for msg in next.messages where !msg.runId.isEmpty {
            recordDiscardedRunId(msg.runId, in: &next)
        }
        if !targetAgentId.isEmpty {
            next.selectedAgentId = targetAgentId
            if let agent = next.agents.first(where: { $0.id == targetAgentId }) {
                if !agent.defaultMode.isEmpty {
                    next.selectedMode = agent.defaultMode
                } else {
                    next.selectedMode = agent.modes.first ?? ""
                }
                enforceInteractionMode(for: agent, state: &next)
            }
        }
        if previousMode == .pty && next.interactionMode == .chat {
            clearPtyStateInPlace(&next)
        }
        if !item.cwd.isEmpty {
            next.selectedCwd = item.cwd
            next.browsingDir = item.cwd
        }
        next.conversationId = item.conversationId
        next.unreadDoneConversationIds.remove(item.conversationId.trimmingCharacters(in: .whitespacesAndNewlines))
        next.pendingHistoryLoadRequestId = nil
        next.pendingTaskSubscribeRequestId = nil
        next.pendingAttachments = []
        next.queuedPrompts = []
        next.pendingSteerPrompt = ""
        next.pendingSteerRequested = false
        if let activeTask = AgentBackgroundReattach.findActiveTaskForConversation(
            tasks: next.tasks,
            agentId: next.selectedAgentId,
            conversationId: item.conversationId
        ) {
            let targetRun = activeTask.runId.isEmpty ? activeTask.taskId : activeTask.runId
            AgentBackgroundReattach.unignoreRunIds([targetRun, activeTask.taskId], in: &next)
            let detached = AgentBackgroundReattach.findDetachedRun(in: next, runId: targetRun, taskId: activeTask.taskId)
            let aname = resolvedAgentDisplayName(in: next, agentId: next.selectedAgentId)
            next.messages = AgentBackgroundReattach.hydrateActiveTaskTurn(
                priorMessages: [],
                existingActiveTurn: [],
                targetRun: targetRun,
                agentId: next.selectedAgentId,
                agentName: aname,
                taskTitle: activeTask.title,
                taskCreatedAtSec: activeTask.createdAt,
                pendingApproval: activeTask.pendingApproval,
                pendingQuestion: activeTask.pendingQuestion,
                detached: detached
            )
            next.activeRunId = targetRun
            next.activeTaskId = activeTask.taskId
            next.awaitingReattachReplay = true
            next.pendingApproval = activeTask.pendingApproval
            next.pendingQuestion = activeTask.pendingQuestion
        } else {
            next.messages = []
            next.activeRunId = nil
            next.activeTaskId = nil
            next.awaitingReattachReplay = false
            next.pendingApproval = nil
            next.pendingQuestion = nil
        }
        next.lastSeq = 0
        next.externalInProgress = false
        next.activeWorktreePath = ""
        next.activeWorktreeBranch = ""
        next.activeCrew = AgentCrewReducer.pickCrewForWorkspace(
            history: next.crewHistory,
            cwd: next.selectedCwd,
            conversationId: item.conversationId
        )
        next.steerTargetDispatchId = nil
        next.armedCrewAction = ""
        next.armedCrewActionAtMs = 0
        next.diffCwdOverride = ""
        next.errorBanner = nil
        let cleanItemTitle = AgentTitleSanitizer.sanitize(item.title, conversationId: item.conversationId)
        next.statusBanner = cleanItemTitle.isEmpty ? nil : cleanItemTitle
        return next
    }

    public static func startNewConversation(state: AgentSessionState) -> AgentSessionState {
        var next = state
        AgentBackgroundReattach.detachActiveRunInPlace(&next)
        for msg in next.messages where !msg.runId.isEmpty {
            recordDiscardedRunId(msg.runId, in: &next)
        }
        next.conversationId = ""
        next.pendingHistoryLoadRequestId = nil
        next.pendingTaskSubscribeRequestId = nil
        next.messages = []
        next.pendingAttachments = []
        next.queuedPrompts = []
        next.pendingSteerPrompt = ""
        next.pendingSteerRequested = false
        next.activeRunId = nil
        next.activeTaskId = nil
        next.lastSeq = 0
        next.awaitingReattachReplay = false
        next.pendingApproval = nil
        next.pendingQuestion = nil
        next.externalInProgress = false
        next.activeWorktreePath = ""
        next.activeWorktreeBranch = ""
        next.activeCrew = nil
        next.steerTargetDispatchId = nil
        next.armedCrewAction = ""
        next.armedCrewActionAtMs = 0
        next.diffCwdOverride = ""
        next.errorBanner = nil
        next.statusBanner = nil
        return next
    }

    // MARK: - Private Reducers

    private static func resolvedAgentDisplayName(in state: AgentSessionState, agentId: String) -> String {
        if let agent = state.agents.first(where: { $0.id == agentId }), !agent.name.isEmpty {
            return agent.name
        }
        return agentId
    }

    private static func clearPtyStateInPlace(_ state: inout AgentSessionState) {
        state.ptyReady = false
        state.ptyExited = false
        state.ptyExitCode = nil
        state.ptyError = nil
        state.ptyLines = []
        state.ptyTitle = ""
    }

    private static func enforceInteractionMode(for agent: AgentDescriptor, state: inout AgentSessionState) {
        let previous = state.interactionMode
        if !agent.supportsStream && agent.supportsPty {
            state.interactionMode = .pty
        } else if agent.supportsStream && !agent.supportsPty {
            state.interactionMode = .chat
        }
        if previous == .pty && state.interactionMode == .chat {
            clearPtyStateInPlace(&state)
        }
    }

    internal static func recordDiscardedRunIdInternal(_ runId: String, in state: inout AgentSessionState) {
        recordDiscardedRunId(runId, in: &state)
    }

    private static func recordDiscardedRunId(_ runId: String, in state: inout AgentSessionState) {
        let trimmed = runId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        if state.discardedRunIds.contains(trimmed) {
            state.discardedRunOrder.removeAll { $0 == trimmed }
            state.discardedRunOrder.append(trimmed)
            return
        }
        state.discardedRunIds.insert(trimmed)
        state.discardedRunOrder.append(trimmed)
        while state.discardedRunOrder.count > maxDiscardedRunIds {
            let oldest = state.discardedRunOrder.removeFirst()
            state.discardedRunIds.remove(oldest)
        }
        while state.discardedRunIds.count > maxDiscardedRunIds {
            if let victim = state.discardedRunIds.first(where: { $0 != trimmed }) {
                state.discardedRunIds.remove(victim)
            } else {
                break
            }
        }
    }

    private static func recordStaleListDirsRequestId(_ requestId: String, in state: inout AgentSessionState) {
        let trimmed = requestId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        state.staleListDirsRequestIds.removeAll { $0 == trimmed }
        state.staleListDirsRequestIds.append(trimmed)
        if state.staleListDirsRequestIds.count > maxStaleListDirsRequestIds {
            state.staleListDirsRequestIds.removeFirst(state.staleListDirsRequestIds.count - maxStaleListDirsRequestIds)
        }
    }

    private static func discardActiveRunInPlace(_ state: inout AgentSessionState, messageError: String?) {
        guard let active = state.activeRunId, !active.isEmpty else { return }
        recordDiscardedRunId(active, in: &state)
        AgentBackgroundReattach.removeDetachedRun(runId: active, taskId: state.activeTaskId, in: &state)
        if let idx = state.messages.lastIndex(where: { $0.role == .assistant && $0.runId == active }) {
            state.messages[idx].isStreaming = false
            state.messages[idx].activePhase = ""
            state.messages[idx].statusText = ""
            if let messageError, !messageError.isEmpty {
                state.messages[idx].error = messageError
            } else {
                state.messages[idx].isCancelled = true
            }
            finishRunningTools(in: &state.messages[idx], failed: true)
        }
        state.activeRunId = nil
        state.awaitingReattachReplay = false
        state.pendingApproval = nil
        state.pendingQuestion = nil
    }

    internal static func settleExternalLiveHistoryInPlace(_ state: inout AgentSessionState) {
        state.externalInProgress = false
        state.messages.removeAll { msg in
            msg.id == "hist-live" &&
                msg.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
                msg.thinking.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
                msg.tools.isEmpty
        }
        for idx in state.messages.indices where state.messages[idx].runId.isEmpty {
            if state.messages[idx].isStreaming || state.messages[idx].tools.contains(where: { $0.status == .running }) {
                state.messages[idx].isStreaming = false
                state.messages[idx].activePhase = ""
                state.messages[idx].statusText = ""
                finishRunningTools(in: &state.messages[idx], failed: false)
            }
        }
    }

    internal static func upsertApproval(_ req: AgentApprovalRequest, in message: inout AgentChatMessage) {
        if let idx = message.approvals.firstIndex(where: { !$0.id.isEmpty && $0.id == req.id }) {
            message.approvals[idx] = req
        } else {
            message.approvals.append(req)
        }
        message.approval = message.approvals.last(where: { $0.decision.isEmpty }) ?? message.approvals.last
        let cleanId = req.id.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cleanId.isEmpty && !message.blocks.contains(where: { $0.kind == AgentMessageBlock.kindApproval && $0.approvalId == cleanId }) {
            message.blocks.append(AgentMessageBlock(kind: AgentMessageBlock.kindApproval, approvalId: cleanId))
        }
    }

    internal static func upsertQuestion(_ req: AgentQuestionRequest, in message: inout AgentChatMessage) {
        if let idx = message.questions.firstIndex(where: { !$0.id.isEmpty && $0.id == req.id }) {
            message.questions[idx] = req
        } else {
            message.questions.append(req)
        }
        message.question = message.questions.last(where: { $0.status.isEmpty }) ?? message.questions.last
        let cleanId = req.id.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cleanId.isEmpty && !message.blocks.contains(where: { $0.kind == AgentMessageBlock.kindQuestion && $0.questionId == cleanId }) {
            message.blocks.append(AgentMessageBlock(kind: AgentMessageBlock.kindQuestion, questionId: cleanId))
        }
    }

    private static func parseHistMessageIndex(_ id: String) -> Int? {
        guard id.hasPrefix("hist-") else { return nil }
        let raw = String(id.dropFirst(5))
        guard let num = Int(raw), num > 0 else { return nil }
        return num
    }

    internal static func sortHistoryPinnedFirst(_ items: [AgentHistoryItem]) -> [AgentHistoryItem] {
        items.sorted { lhs, rhs in
            if lhs.pinned != rhs.pinned { return lhs.pinned }
            return lhs.updatedAt > rhs.updatedAt
        }
    }

    internal static func applyCatalogFromManage(_ catalog: AgentCatalog, to state: inout AgentSessionState) {
        applyCatalog(catalog, requestId: "", to: &state)
    }

    private static func applyCatalog(_ catalog: AgentCatalog, requestId: String, to state: inout AgentSessionState) {
        let prevAgentId = state.selectedAgentId
        let prevCwd = state.selectedCwd
        let prevRoots = state.allowedRoots
        let pendingRoot = state.addingRootPath?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let pendingAddReq = state.pendingAddRootRequestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let matchedAddReq = !pendingAddReq.isEmpty && !requestId.isEmpty && requestId == pendingAddReq
        let isUnrelatedCatalogReply = !pendingAddReq.isEmpty && !requestId.isEmpty && !matchedAddReq
        let pendingExplicitlyInRoots = !pendingRoot.isEmpty &&
            catalog.allowedRoots.contains(where: { AgentPathHelper.pathsEqual($0, pendingRoot) })
        let wasLoaded = state.catalogLoaded
        state.catalogLoaded = true
        state.awaitingFreshCatalog = false
        state.agents = catalog.agents
        state.allowedRoots = catalog.allowedRoots
        state.discoveredWorkspaces = catalog.discoveredWorkspaces
        state.canManageRoots = catalog.canManageRoots
        state.canManageAgents = catalog.canManageAgents
        state.allowExternalGuest = catalog.allowExternalGuest
        state.agentEnabled = catalog.agentEnabled
        state.recentSessions = sortHistoryPinnedFirst(AgentHistoryMerge.mergeCatalog(catalog.recentSessions, existing: state.recentSessions))
        if (!wasLoaded || state.approvalPolicy.isEmpty) && !catalog.defaultApprovalPolicy.isEmpty {
            state.approvalPolicy = AgentCockpitPolicy.normalizeApprovalPolicy(catalog.defaultApprovalPolicy)
        }
        state.supportsSnapshot = catalog.supportsSnapshot
        state.supportsTasks = catalog.supportsTasks
        if catalog.supportsTasks {
            let activeIds = Set(catalog.activeTasks.map(\.taskId))
            let curCid = state.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
            var retainedTerminal: [AgentTaskSummary] = []
            for var old in state.tasks where !activeIds.contains(old.taskId) {
                if AgentBackgroundReattach.isActiveTaskStatus(old.status) {
                    old.status = AgentCockpitPolicy.taskStatusDone
                    let oldCid = old.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
                    if wasLoaded && !oldCid.isEmpty && oldCid != curCid &&
                        old.crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "worker" {
                        state.unreadDoneConversationIds.insert(oldCid)
                    }
                }
                retainedTerminal.append(old)
            }
            state.tasks = catalog.activeTasks + retainedTerminal
            if wasLoaded {
                let activeRunIds = Set(catalog.activeTasks.flatMap { [$0.taskId, $0.runId] }.filter { !$0.isEmpty })
                let fgRun = state.activeRunId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                let fgTask = state.activeTaskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                for (key, detached) in state.detachedRuns {
                    if !activeRunIds.contains(detached.taskId) &&
                        !activeRunIds.contains(detached.runId) &&
                        detached.runId != fgRun &&
                        detached.taskId != fgTask {
                        let dCid = detached.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
                        if !dCid.isEmpty && dCid != curCid {
                            state.unreadDoneConversationIds.insert(dCid)
                        }
                        state.detachedRuns.removeValue(forKey: key)
                        state.detachedRunOrder.removeAll { $0 == key }
                    }
                }
            }
        } else if !catalog.activeTasks.isEmpty {
            state.tasks = catalog.activeTasks
        }
        state.dirsByPath = [:]
        state.pendingListDirsRequestId = nil
        state.isLoadingDirs = false

        let currentValid = !state.selectedAgentId.isEmpty &&
            catalog.agents.contains(where: { $0.id == state.selectedAgentId && $0.isSelectable })
        if !currentValid {
            if !catalog.defaultAgentId.isEmpty,
               catalog.agents.contains(where: { $0.id == catalog.defaultAgentId && $0.isSelectable }) {
                state.selectedAgentId = catalog.defaultAgentId
            } else if let firstSelectable = catalog.agents.first(where: { $0.isSelectable }) {
                state.selectedAgentId = firstSelectable.id
            } else {
                state.selectedAgentId = ""
            }
        }

        let modeAgentChanged = !prevAgentId.isEmpty && state.selectedAgentId != prevAgentId
        if let agent = state.selectedAgent {
            if modeAgentChanged || state.selectedMode.isEmpty {
                state.selectedMode = !agent.defaultMode.isEmpty ? agent.defaultMode : (agent.modes.first ?? AgentPermissionMode.ask)
            } else if !agent.modes.isEmpty && !agent.modes.contains(state.selectedMode) {
                state.selectedMode = AgentPermissionMode.resolveWireValue(tier: state.selectedMode, advertisedModes: agent.modes)
            }
            enforceInteractionMode(for: agent, state: &state)
        } else if state.interactionMode == .pty {
            state.interactionMode = .chat
            clearPtyStateInPlace(&state)
        }

        if catalog.allowedRoots.isEmpty {
            state.selectedCwd = ""
            state.browsingDir = ""
            if matchedAddReq {
                state.addingRootPath = nil
                state.pendingAddRootRequestId = nil
            }
        } else {
            if !pendingRoot.isEmpty && (!isUnrelatedCatalogReply || pendingExplicitlyInRoots),
               let matchedRoot = AgentPathHelper.matchAuthorizedRoot(
                   prevRoots: prevRoots,
                   nextRoots: catalog.allowedRoots,
                   requestedPath: pendingRoot
               ) {
                let targetCwd = (!AgentPathHelper.pathsEqual(pendingRoot, matchedRoot) &&
                    AgentPathHelper.isPath(pendingRoot, withinRoot: matchedRoot))
                    ? pendingRoot
                    : matchedRoot
                state.selectedCwd = targetCwd
                state.browsingDir = targetCwd
                state.addingRootPath = nil
                state.pendingAddRootRequestId = nil
            } else {
                if matchedAddReq {
                    state.addingRootPath = nil
                    state.pendingAddRootRequestId = nil
                }
                let currentCwdValid = !state.selectedCwd.isEmpty &&
                    catalog.allowedRoots.contains(where: { AgentPathHelper.isPath(state.selectedCwd, withinRoot: $0) })
                if !currentCwdValid {
                    if !catalog.defaultCwd.isEmpty &&
                        catalog.allowedRoots.contains(where: { AgentPathHelper.isPath(catalog.defaultCwd, withinRoot: $0) }) {
                        state.selectedCwd = catalog.defaultCwd
                    } else if let firstRoot = catalog.allowedRoots.first {
                        state.selectedCwd = firstRoot
                    }
                }
                if state.browsingDir.isEmpty ||
                    !catalog.allowedRoots.contains(where: { AgentPathHelper.isPath(state.browsingDir, withinRoot: $0) }) {
                    state.browsingDir = state.selectedCwd
                }
            }
        }

        let agentChanged = (state.selectedAgentId != prevAgentId)
        let cwdChanged = !AgentPathHelper.pathsEqual(state.selectedCwd, prevCwd)
        if agentChanged || cwdChanged {
            state.conversationId = ""
        }
        if agentChanged || cwdChanged || catalog.allowedRoots.isEmpty {
            state.queuedPrompts = []
            state.pendingSteerPrompt = ""
            state.pendingSteerRequested = false
        }
        if cwdChanged || catalog.allowedRoots.isEmpty {
            state.pendingAttachments = []
        }
        AgentCrewReducer.applyCatalog(catalog, to: &state)
    }

    private static func applyUploadAck(_ message: AgentMessage, to state: inout AgentSessionState) {
        let uploadId = (message.uploadId?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 }
            ?? message.attachment?.id.trimmingCharacters(in: .whitespacesAndNewlines)
            ?? ""
        guard !uploadId.isEmpty else { return }
        guard let idx = state.pendingAttachments.firstIndex(where: { $0.id == uploadId }) else { return }
        if let meta = message.attachment {
            if !meta.name.isEmpty { state.pendingAttachments[idx].name = meta.name }
            if !meta.mimeType.isEmpty { state.pendingAttachments[idx].mimeType = meta.mimeType }
            if meta.size >= 0 { state.pendingAttachments[idx].size = meta.size }
            state.pendingAttachments[idx].isImage = meta.isImage
            if !meta.relPath.isEmpty { state.pendingAttachments[idx].relPath = meta.relPath }
        }
        state.pendingAttachments[idx].uploading = false
        state.pendingAttachments[idx].progress = 1.0
        state.pendingAttachments[idx].ready = true
        state.pendingAttachments[idx].error = nil
    }

    private static func applyStreamEvent(
        _ ev: AgentStreamEvent,
        runId rawRunId: String?,
        taskId rawTaskId: String? = nil,
        agentId rawAgentId: String? = nil,
        messageConvId: String? = nil,
        messageSeq: Int64 = 0,
        worktreePath rawWorktreePath: String? = nil,
        branch rawBranch: String? = nil,
        replay: Bool = false,
        to state: inout AgentSessionState
    ) {
        let trimmedRawRunId = rawRunId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let trimmedRawTaskId = rawTaskId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let kind = ev.kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let crewCoordTaskId = state.activeCrew?.coordinatorTaskId.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let matchesCrewCoordinator = !crewCoordTaskId.isEmpty &&
            (trimmedRawRunId == crewCoordTaskId || trimmedRawTaskId == crewCoordTaskId)

        let bgConv = !ev.conversationId.isEmpty
            ? ev.conversationId
            : (messageConvId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "")

        func handleDetachedBackgroundEventIfNeeded() {
            guard !replay else { return }
            let detached = AgentBackgroundReattach.findDetachedRun(in: state, runId: trimmedRawRunId, taskId: trimmedRawTaskId)
            let matchedTask = state.tasks.first { t in
                (!trimmedRawTaskId.isEmpty && (t.taskId == trimmedRawTaskId || t.runId == trimmedRawTaskId)) ||
                    (!trimmedRawRunId.isEmpty && (t.runId == trimmedRawRunId || t.taskId == trimmedRawRunId))
            }
            guard detached != nil || matchedTask != nil else { return }
            if (kind == AgentStreamEvent.kindSessionInit || kind == AgentStreamEvent.kindTurnDone) &&
                !bgConv.isEmpty {
                let effCwd = (detached?.cwd.isEmpty == false) ? detached!.cwd : (matchedTask?.cwd ?? "")
                let effTitle = (detached?.prompt.isEmpty == false) ? detached!.prompt : (matchedTask?.title ?? "")
                AgentBackgroundReattach.onBackgroundConversationDiscovered(
                    runId: trimmedRawRunId,
                    taskId: trimmedRawTaskId,
                    agentId: rawAgentId ?? detached?.agentId ?? matchedTask?.agentId,
                    cwd: effCwd,
                    conversationId: bgConv,
                    titleHint: effTitle,
                    in: &state
                )
            }
            if kind == AgentStreamEvent.kindApprovalRequest, let ap = ev.approval {
                AgentBackgroundReattach.updateBackgroundTaskPromptState(
                    runId: trimmedRawRunId,
                    taskId: trimmedRawTaskId,
                    agentId: rawAgentId,
                    conversationId: bgConv,
                    approval: ap,
                    question: nil,
                    resolvedApprovalId: nil,
                    resolvedQuestionId: nil,
                    in: &state
                )
            } else if kind == AgentStreamEvent.kindQuestionRequest, let q = ev.question {
                AgentBackgroundReattach.updateBackgroundTaskPromptState(
                    runId: trimmedRawRunId,
                    taskId: trimmedRawTaskId,
                    agentId: rawAgentId,
                    conversationId: bgConv,
                    approval: nil,
                    question: q,
                    resolvedApprovalId: nil,
                    resolvedQuestionId: nil,
                    in: &state
                )
            } else if kind == AgentStreamEvent.kindApprovalResolved, let ap = ev.approval {
                AgentBackgroundReattach.updateBackgroundTaskPromptState(
                    runId: trimmedRawRunId,
                    taskId: trimmedRawTaskId,
                    agentId: rawAgentId,
                    conversationId: bgConv,
                    approval: nil,
                    question: nil,
                    resolvedApprovalId: ap.id,
                    resolvedQuestionId: nil,
                    in: &state
                )
            } else if kind == AgentStreamEvent.kindQuestionResolved, let q = ev.question {
                AgentBackgroundReattach.updateBackgroundTaskPromptState(
                    runId: trimmedRawRunId,
                    taskId: trimmedRawTaskId,
                    agentId: rawAgentId,
                    conversationId: bgConv,
                    approval: nil,
                    question: nil,
                    resolvedApprovalId: nil,
                    resolvedQuestionId: q.id,
                    in: &state
                )
            } else if kind == AgentStreamEvent.kindTurnDone {
                let cancelled = ev.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "cancelled"
                let terminalStatus: String
                if cancelled {
                    terminalStatus = AgentCockpitPolicy.taskStatusCancelled
                } else if ev.exitCode != 0 || !ev.error.isEmpty {
                    terminalStatus = AgentCockpitPolicy.taskStatusError
                } else {
                    terminalStatus = AgentCockpitPolicy.taskStatusDone
                }
                AgentBackgroundReattach.markTaskFinished(
                    runId: trimmedRawRunId,
                    taskId: trimmedRawTaskId,
                    terminalStatus: terminalStatus,
                    errorText: ev.error,
                    conversationId: bgConv,
                    in: &state
                )
            } else if kind == AgentStreamEvent.kindError {
                let errText = !ev.error.isEmpty ? ev.error : ev.text
                AgentBackgroundReattach.markTaskFinished(
                    runId: trimmedRawRunId,
                    taskId: trimmedRawTaskId,
                    terminalStatus: AgentCockpitPolicy.taskStatusError,
                    errorText: errText,
                    conversationId: bgConv,
                    in: &state
                )
            }
        }

        if !replay && !trimmedRawRunId.isEmpty && state.discardedRunIds.contains(trimmedRawRunId) {
            handleDetachedBackgroundEventIfNeeded()
            return
        }
        if !replay && trimmedRawRunId.isEmpty && !trimmedRawTaskId.isEmpty && state.discardedRunIds.contains(trimmedRawTaskId) {
            handleDetachedBackgroundEventIfNeeded()
            return
        }
        let resolvedRunId: String
        if !trimmedRawRunId.isEmpty {
            resolvedRunId = trimmedRawRunId
        } else if !trimmedRawTaskId.isEmpty && (state.activeTaskId != trimmedRawTaskId || state.activeRunId == nil) {
            resolvedRunId = trimmedRawTaskId
        } else if let active = state.activeRunId, !active.isEmpty {
            resolvedRunId = active
        } else if !trimmedRawTaskId.isEmpty {
            resolvedRunId = trimmedRawTaskId
        } else {
            return
        }
        if !replay && state.discardedRunIds.contains(resolvedRunId) {
            handleDetachedBackgroundEventIfNeeded()
            return
        }
        if let arenaIdx = state.arenaEntries.firstIndex(where: { $0.runId == resolvedRunId || $0.taskId == resolvedRunId }) {
            if kind == AgentStreamEvent.kindApprovalRequest, let ap = ev.approval {
                AgentBackgroundReattach.updateBackgroundTaskPromptState(
                    runId: trimmedRawRunId,
                    taskId: trimmedRawTaskId,
                    agentId: rawAgentId,
                    conversationId: bgConv,
                    approval: ap,
                    question: nil,
                    resolvedApprovalId: nil,
                    resolvedQuestionId: nil,
                    in: &state
                )
            } else if kind == AgentStreamEvent.kindQuestionRequest, let q = ev.question {
                AgentBackgroundReattach.updateBackgroundTaskPromptState(
                    runId: trimmedRawRunId,
                    taskId: trimmedRawTaskId,
                    agentId: rawAgentId,
                    conversationId: bgConv,
                    approval: nil,
                    question: q,
                    resolvedApprovalId: nil,
                    resolvedQuestionId: nil,
                    in: &state
                )
            } else if kind == AgentStreamEvent.kindApprovalResolved, let ap = ev.approval {
                AgentBackgroundReattach.updateBackgroundTaskPromptState(
                    runId: trimmedRawRunId,
                    taskId: trimmedRawTaskId,
                    agentId: rawAgentId,
                    conversationId: bgConv,
                    approval: nil,
                    question: nil,
                    resolvedApprovalId: ap.id,
                    resolvedQuestionId: nil,
                    in: &state
                )
            } else if kind == AgentStreamEvent.kindQuestionResolved, let q = ev.question {
                AgentBackgroundReattach.updateBackgroundTaskPromptState(
                    runId: trimmedRawRunId,
                    taskId: trimmedRawTaskId,
                    agentId: rawAgentId,
                    conversationId: bgConv,
                    approval: nil,
                    question: nil,
                    resolvedApprovalId: nil,
                    resolvedQuestionId: q.id,
                    in: &state
                )
            } else if kind == AgentStreamEvent.kindTurnDone {
                let cancelled = ev.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "cancelled"
                if cancelled {
                    state.arenaEntries[arenaIdx].status = "cancelled"
                } else if ev.exitCode != 0 || !ev.error.isEmpty {
                    state.arenaEntries[arenaIdx].status = "error"
                    state.arenaEntries[arenaIdx].error = ev.error
                } else {
                    state.arenaEntries[arenaIdx].status = "done"
                }
            } else if kind == AgentStreamEvent.kindError {
                state.arenaEntries[arenaIdx].status = "error"
                state.arenaEntries[arenaIdx].error = !ev.error.isEmpty ? ev.error : ev.text
            }
            return
        }
        if resolvedRunId.hasPrefix("arena-") && resolvedRunId != state.activeRunId {
            return
        }
        if !replay, let active = state.activeRunId, !active.isEmpty, resolvedRunId != active, !matchesCrewCoordinator {
            handleDetachedBackgroundEventIfNeeded()
            return
        }
        let effectiveRunId = (matchesCrewCoordinator && state.activeRunId != nil) ? state.activeRunId! : resolvedRunId
        let matchesReplayTarget = replay && (
            (!trimmedRawTaskId.isEmpty && state.activeTaskId == trimmedRawTaskId) ||
                (state.activeRunId != nil && state.activeRunId == effectiveRunId)
        )
        if replay && !matchesReplayTarget && !matchesCrewCoordinator {
            return
        }
        let eventSeq = max(ev.seq, messageSeq)
        let allowTrack = matchesReplayTarget || (state.activeRunId == effectiveRunId) || matchesCrewCoordinator || (!trimmedRawTaskId.isEmpty && state.activeTaskId == trimmedRawTaskId && state.activeRunId != nil)
        if !allowTrack {
            handleDetachedBackgroundEventIfNeeded()
            return
        }
        if eventSeq > 0 {
            if replay && eventSeq <= state.lastSeq {
                return
            }
            if eventSeq > state.lastSeq {
                state.lastSeq = eventSeq
            }
        }
        if let wt = rawWorktreePath?.trimmingCharacters(in: .whitespacesAndNewlines), !wt.isEmpty {
            state.activeWorktreePath = wt
        }
        if let br = rawBranch?.trimmingCharacters(in: .whitespacesAndNewlines), !br.isEmpty {
            state.activeWorktreeBranch = br
        }

        let msgIndex: Int
        if let existing = state.messages.lastIndex(where: { $0.role == .assistant && $0.runId == effectiveRunId }) {
            if !replay && state.activeRunId == nil && !state.messages[existing].isStreaming {
                return
            }
            msgIndex = existing
        } else {
            let aid = state.selectedAgentId
            let aname = resolvedAgentDisplayName(in: state, agentId: aid)
            state.messages.append(
                AgentChatMessage(
                    id: effectiveRunId,
                    runId: effectiveRunId,
                    role: .assistant,
                    isStreaming: true,
                    agentId: aid,
                    agentName: aname,
                    activePhase: "starting",
                    startedAt: Date()
                )
            )
            msgIndex = state.messages.count - 1
        }

        if state.statusBanner == reconnectingBackgroundStatusText {
            state.statusBanner = nil
        }

        switch kind {
        case AgentStreamEvent.kindSessionInit:
            state.messages[msgIndex].isStreaming = true
            state.messages[msgIndex].isCancelled = false
            if !ev.conversationId.isEmpty {
                state.conversationId = ev.conversationId
                state.unreadDoneConversationIds.remove(ev.conversationId)
            }
            if !ev.model.isEmpty {
                state.messages[msgIndex].model = ev.model
            }
            if !ev.status.isEmpty {
                state.messages[msgIndex].statusText = ev.status
            } else if state.messages[msgIndex].statusText == reconnectingBackgroundStatusText {
                state.messages[msgIndex].statusText = ""
            }
            if state.messages[msgIndex].startedAt == nil {
                state.messages[msgIndex].startedAt = Date()
            }

        case AgentStreamEvent.kindThinkingDelta:
            state.messages[msgIndex].isStreaming = true
            state.messages[msgIndex].isCancelled = false
            if !ev.text.isEmpty &&
                !state.messages[msgIndex].thinking.isEmpty &&
                state.messages[msgIndex].blocks.last?.kind != AgentMessageBlock.kindThinking &&
                !state.messages[msgIndex].thinking.hasSuffix("\n") &&
                !ev.text.hasPrefix("\n") {
                appendCappedHead(&state.messages[msgIndex].thinking, delta: "\n\n", maxBytes: maxThinkingBytes)
            }
            appendCappedHead(&state.messages[msgIndex].thinking, delta: ev.text, maxBytes: maxThinkingBytes)
            appendThinkingBlock(ev.text, to: &state.messages[msgIndex].blocks)
            state.messages[msgIndex].activePhase = "thinking"
            clearTransientStatus(&state.messages[msgIndex].statusText)

        case AgentStreamEvent.kindTextDelta:
            state.messages[msgIndex].isStreaming = true
            state.messages[msgIndex].isCancelled = false
            if !ev.text.isEmpty &&
                !state.messages[msgIndex].text.isEmpty &&
                state.messages[msgIndex].blocks.last?.kind != AgentMessageBlock.kindText {
                let curText = state.messages[msgIndex].text
                if !curText.hasSuffix("\n\n") && !ev.text.hasPrefix("\n\n") {
                    if curText.hasSuffix("\n") && ev.text.hasPrefix("\n") {
                        // Combined already yields a double-newline paragraph break.
                    } else if curText.hasSuffix("\n") || ev.text.hasPrefix("\n") {
                        appendCappedHead(&state.messages[msgIndex].text, delta: "\n", maxBytes: maxMessageTextBytes)
                    } else {
                        appendCappedHead(&state.messages[msgIndex].text, delta: "\n\n", maxBytes: maxMessageTextBytes)
                    }
                }
            }
            appendCappedHead(&state.messages[msgIndex].text, delta: ev.text, maxBytes: maxMessageTextBytes)
            appendTextBlock(ev.text, to: &state.messages[msgIndex].blocks)
            state.messages[msgIndex].activePhase = "text"
            clearTransientStatus(&state.messages[msgIndex].statusText)

        case AgentStreamEvent.kindToolStart:
            state.messages[msgIndex].isStreaming = true
            state.messages[msgIndex].isCancelled = false
            let tid = ev.toolId.isEmpty ? "tool-\(state.messages[msgIndex].tools.count + 1)" : ev.toolId
            let tname = ev.toolName.isEmpty ? "tool" : ev.toolName
            let initialOutput = ev.toolOutput.isEmpty ? "" : clampUTF8Tail(ev.toolOutput, maxBytes: maxToolOutputBytes)
            if let existingTool = state.messages[msgIndex].tools.firstIndex(where: { $0.id == tid }) {
                state.messages[msgIndex].tools[existingTool].name = tname
                if !ev.toolSummary.isEmpty {
                    state.messages[msgIndex].tools[existingTool].summary = ev.toolSummary
                }
                if !initialOutput.isEmpty {
                    state.messages[msgIndex].tools[existingTool].output = initialOutput
                }
                state.messages[msgIndex].tools[existingTool].status = .running
            } else {
                state.messages[msgIndex].tools.append(
                    AgentToolItem(
                        id: tid,
                        name: tname,
                        summary: ev.toolSummary,
                        output: initialOutput,
                        status: .running
                    )
                )
            }
            appendToolBlockIfNeeded(toolId: tid, to: &state.messages[msgIndex].blocks)
            state.messages[msgIndex].activePhase = "tool"
            clearTransientStatus(&state.messages[msgIndex].statusText)

        case AgentStreamEvent.kindToolUpdate:
            state.messages[msgIndex].isStreaming = true
            state.messages[msgIndex].isCancelled = false
            let delta = !ev.toolOutput.isEmpty ? ev.toolOutput : ev.text
            if let idx = findToolIndex(in: state.messages[msgIndex].tools, toolId: ev.toolId) {
                if !ev.toolSummary.isEmpty {
                    state.messages[msgIndex].tools[idx].summary = ev.toolSummary
                }
                if !delta.isEmpty {
                    state.messages[msgIndex].tools[idx].output = mergeToolOutput(
                        existing: state.messages[msgIndex].tools[idx].output,
                        incoming: delta,
                        dedupeSuffix: false,
                        maxBytes: maxToolOutputBytes
                    )
                }
            } else {
                let tid = ev.toolId.isEmpty ? "tool-\(state.messages[msgIndex].tools.count + 1)" : ev.toolId
                state.messages[msgIndex].tools.append(
                    AgentToolItem(
                        id: tid,
                        name: ev.toolName.isEmpty ? "tool" : ev.toolName,
                        summary: ev.toolSummary,
                        output: clampUTF8Tail(delta, maxBytes: maxToolOutputBytes),
                        status: .running
                    )
                )
                appendToolBlockIfNeeded(toolId: tid, to: &state.messages[msgIndex].blocks)
            }
            state.messages[msgIndex].activePhase = "tool"
            clearTransientStatus(&state.messages[msgIndex].statusText)

        case AgentStreamEvent.kindToolEnd:
            state.messages[msgIndex].isStreaming = true
            state.messages[msgIndex].isCancelled = false
            let finalStatus: AgentToolStatus = (ev.toolSuccess == false) ? .failed : .succeeded
            let finalOut = !ev.toolOutput.isEmpty ? ev.toolOutput : ev.text
            if let idx = findToolIndex(in: state.messages[msgIndex].tools, toolId: ev.toolId) {
                if !ev.toolName.isEmpty {
                    state.messages[msgIndex].tools[idx].name = ev.toolName
                }
                if !ev.toolSummary.isEmpty {
                    state.messages[msgIndex].tools[idx].summary = ev.toolSummary
                }
                if !finalOut.isEmpty {
                    state.messages[msgIndex].tools[idx].output = mergeToolOutput(
                        existing: state.messages[msgIndex].tools[idx].output,
                        incoming: finalOut,
                        dedupeSuffix: true,
                        maxBytes: maxToolOutputBytes
                    )
                }
                state.messages[msgIndex].tools[idx].status = finalStatus
            } else {
                let tid = ev.toolId.isEmpty ? "tool-\(state.messages[msgIndex].tools.count + 1)" : ev.toolId
                state.messages[msgIndex].tools.append(
                    AgentToolItem(
                        id: tid,
                        name: ev.toolName.isEmpty ? "tool" : ev.toolName,
                        summary: ev.toolSummary,
                        output: clampUTF8Tail(finalOut, maxBytes: maxToolOutputBytes),
                        status: finalStatus
                    )
                )
                appendToolBlockIfNeeded(toolId: tid, to: &state.messages[msgIndex].blocks)
            }
            state.messages[msgIndex].activePhase = state.messages[msgIndex].tools.contains(where: { $0.status == .running }) ? "tool" : ""

        case AgentStreamEvent.kindStatus:
            let statusLine = !ev.status.isEmpty ? ev.status : ev.text
            state.messages[msgIndex].statusText = statusLine

        case AgentStreamEvent.kindApprovalRequest:
            if let req = ev.approval {
                state.messages[msgIndex].isStreaming = true
                state.messages[msgIndex].isCancelled = false
                upsertApproval(req, in: &state.messages[msgIndex])
                state.pendingApproval = req
            }

        case AgentStreamEvent.kindApprovalResolved:
            if let req = ev.approval {
                upsertApproval(req, in: &state.messages[msgIndex])
                if state.pendingApproval?.id == req.id {
                    state.pendingApproval = state.messages[msgIndex].approvals.last(where: { $0.decision.isEmpty })
                }
            }

        case AgentStreamEvent.kindQuestionRequest:
            if let req = ev.question {
                state.messages[msgIndex].isStreaming = true
                state.messages[msgIndex].isCancelled = false
                upsertQuestion(req, in: &state.messages[msgIndex])
                state.pendingQuestion = req
            }

        case AgentStreamEvent.kindQuestionResolved:
            if let req = ev.question {
                upsertQuestion(req, in: &state.messages[msgIndex])
                if state.pendingQuestion?.id == req.id {
                    state.pendingQuestion = state.messages[msgIndex].questions.last(where: { $0.status.isEmpty })
                }
            }

        case AgentStreamEvent.kindTurnDone:
            let cancelled = ev.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "cancelled"
            state.messages[msgIndex].isStreaming = false
            state.messages[msgIndex].activePhase = ""
            state.messages[msgIndex].isCancelled = cancelled
            state.messages[msgIndex].statusText = ""
            if !ev.conversationId.isEmpty {
                state.conversationId = ev.conversationId
            }
            if !ev.model.isEmpty {
                state.messages[msgIndex].model = ev.model
            }
            if ev.durationMs > 0 {
                state.messages[msgIndex].durationMs = ev.durationMs
            }
            if ev.inputTokens > 0 {
                state.messages[msgIndex].inputTokens = ev.inputTokens
            }
            if ev.outputTokens > 0 {
                state.messages[msgIndex].outputTokens = ev.outputTokens
            }
            if !ev.checkpointId.isEmpty {
                state.messages[msgIndex].checkpointId = ev.checkpointId
            }
            if ev.changedFiles > 0 {
                state.messages[msgIndex].changedFiles = ev.changedFiles
            }
            if ev.additions > 0 {
                state.messages[msgIndex].additions = ev.additions
            }
            if ev.deletions > 0 {
                state.messages[msgIndex].deletions = ev.deletions
            }
            if !ev.artifacts.isEmpty {
                state.messages[msgIndex].artifacts = ev.artifacts
            }
            if let hint = ev.escalateHint {
                state.messages[msgIndex].escalateHint = hint
            }
            state.messages[msgIndex].exitCode = ev.exitCode
            if !ev.error.isEmpty {
                state.messages[msgIndex].error = ev.error
            }
            let failed = cancelled || ev.exitCode != 0 || !ev.error.isEmpty
            finishRunningTools(in: &state.messages[msgIndex], failed: failed)
            recordDiscardedRunId(effectiveRunId, in: &state)
            if state.activeRunId == effectiveRunId {
                state.activeRunId = nil
                state.pendingApproval = nil
                state.pendingQuestion = nil
            }
            let terminalStatus: String
            if cancelled {
                terminalStatus = AgentCockpitPolicy.taskStatusCancelled
            } else if failed {
                terminalStatus = AgentCockpitPolicy.taskStatusError
            } else {
                terminalStatus = AgentCockpitPolicy.taskStatusDone
            }
            AgentBackgroundReattach.markTaskFinished(
                runId: effectiveRunId,
                taskId: trimmedRawTaskId.isEmpty ? state.activeTaskId : trimmedRawTaskId,
                terminalStatus: terminalStatus,
                errorText: ev.error,
                conversationId: state.conversationId,
                in: &state
            )

        case AgentStreamEvent.kindError:
            let errText = !ev.error.isEmpty ? ev.error : (!ev.text.isEmpty ? ev.text : CoreL10n.t("远程 AI Agent 执行失败"))
            recordDiscardedRunId(effectiveRunId, in: &state)
            state.messages[msgIndex].isStreaming = false
            state.messages[msgIndex].activePhase = ""
            state.messages[msgIndex].statusText = ""
            state.messages[msgIndex].error = errText
            finishRunningTools(in: &state.messages[msgIndex], failed: true)
            if state.activeRunId == effectiveRunId {
                state.activeRunId = nil
                state.pendingApproval = nil
                state.pendingQuestion = nil
            }
            AgentBackgroundReattach.markTaskFinished(
                runId: effectiveRunId,
                taskId: trimmedRawTaskId.isEmpty ? state.activeTaskId : trimmedRawTaskId,
                terminalStatus: AgentCockpitPolicy.taskStatusError,
                errorText: errText,
                conversationId: state.conversationId,
                in: &state
            )

        default:
            break
        }
    }

    private static func findToolIndex(in tools: [AgentToolItem], toolId: String) -> Int? {
        if !toolId.isEmpty {
            return tools.lastIndex(where: { $0.id == toolId })
        }
        return tools.lastIndex(where: { $0.status == .running })
    }

    private static func mergeToolOutput(
        existing: String,
        incoming: String,
        dedupeSuffix: Bool,
        maxBytes: Int
    ) -> String {
        guard !incoming.isEmpty else { return existing }
        let wasTruncated = existing.hasPrefix(truncationPrefix)
        let rawExisting = wasTruncated ? String(existing.dropFirst(truncationPrefix.count)) : existing
        let combined: String
        if rawExisting.isEmpty {
            combined = incoming
        } else if !wasTruncated && incoming.utf8.count > rawExisting.utf8.count && incoming.hasPrefix(rawExisting) {
            combined = incoming
        } else if dedupeSuffix && (rawExisting == incoming || rawExisting.hasSuffix(incoming)) {
            combined = rawExisting
        } else if wasTruncated && incoming.utf8.count > rawExisting.utf8.count && incoming.contains(rawExisting) {
            combined = incoming
        } else {
            combined = rawExisting + incoming
        }
        if !wasTruncated && combined.utf8.count <= maxBytes {
            return combined
        }
        return clampUTF8Tail(combined, maxBytes: maxBytes, forceMarker: wasTruncated)
    }

    private static func clampUTF8Tail(_ text: String, maxBytes: Int, forceMarker: Bool = false) -> String {
        guard maxBytes > 0 else { return "" }
        let utf8 = text.utf8
        if !forceMarker && utf8.count <= maxBytes {
            return text
        }
        let marker = truncationPrefix
        let markerBytes = marker.utf8.count
        let budget = max(0, maxBytes - markerBytes)
        if budget == 0 {
            return clampUTF8Prefix(marker, maxBytes: maxBytes)
        }
        if utf8.count <= budget {
            return marker + text
        }
        let dropCount = utf8.count - budget
        var idx = utf8.index(utf8.startIndex, offsetBy: dropCount)
        while idx < utf8.endIndex && idx.samePosition(in: text) == nil {
            idx = utf8.index(after: idx)
        }
        if let charIdx = idx.samePosition(in: text) {
            return marker + String(text[charIdx...])
        }
        return marker
    }

    private static func appendCappedHead(_ current: inout String, delta: String, maxBytes: Int) {
        guard !delta.isEmpty, maxBytes > 0 else { return }
        if current.hasSuffix(truncationSuffix) && current.utf8.count >= maxBytes - truncationSuffix.utf8.count {
            return
        }
        let combined = current + delta
        if combined.utf8.count <= maxBytes {
            current = combined
            return
        }
        let suffix = truncationSuffix
        let budget = max(0, maxBytes - suffix.utf8.count)
        current = clampUTF8Prefix(combined, maxBytes: budget) + suffix
    }

    private static func clampUTF8Prefix(_ text: String, maxBytes: Int) -> String {
        guard maxBytes > 0 else { return "" }
        let utf8 = text.utf8
        if utf8.count <= maxBytes {
            return text
        }
        var idx = utf8.index(utf8.startIndex, offsetBy: maxBytes)
        while idx > utf8.startIndex && idx.samePosition(in: text) == nil {
            idx = utf8.index(before: idx)
        }
        if let charIdx = idx.samePosition(in: text) {
            return String(text[..<charIdx])
        }
        return ""
    }

    private static func appendThinkingBlock(_ delta: String, to blocks: inout [AgentMessageBlock]) {
        guard !delta.isEmpty else { return }
        if blocks.last?.kind == AgentMessageBlock.kindThinking {
            appendCappedHead(&blocks[blocks.count - 1].text, delta: delta, maxBytes: maxThinkingBytes)
        } else {
            var created = ""
            appendCappedHead(&created, delta: delta, maxBytes: maxThinkingBytes)
            blocks.append(AgentMessageBlock(kind: AgentMessageBlock.kindThinking, text: created))
        }
    }

    private static func appendTextBlock(_ delta: String, to blocks: inout [AgentMessageBlock]) {
        guard !delta.isEmpty else { return }
        if blocks.last?.kind == AgentMessageBlock.kindText {
            appendCappedHead(&blocks[blocks.count - 1].text, delta: delta, maxBytes: maxMessageTextBytes)
        } else {
            var created = ""
            appendCappedHead(&created, delta: delta, maxBytes: maxMessageTextBytes)
            blocks.append(AgentMessageBlock(kind: AgentMessageBlock.kindText, text: created))
        }
    }

    private static func appendToolBlockIfNeeded(toolId: String, to blocks: inout [AgentMessageBlock]) {
        let clean = toolId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return }
        if !blocks.contains(where: { $0.kind == AgentMessageBlock.kindTool && $0.toolId == clean }) {
            blocks.append(AgentMessageBlock(kind: AgentMessageBlock.kindTool, toolId: clean))
        }
    }

    private static func finishRunningTools(in message: inout AgentChatMessage, failed: Bool) {
        for idx in message.tools.indices where message.tools[idx].status == .running {
            message.tools[idx].status = failed ? .failed : .succeeded
        }
    }

    private static func clearTransientStatus(_ statusText: inout String) {
        if statusText == reconnectingBackgroundStatusText {
            statusText = ""
            return
        }
        let norm = statusText.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if norm == "running" || norm == "running…" || norm == "running..." ||
            norm == "thinking…" || norm == "thinking..." ||
            norm == "planning…" || norm == "planning..." ||
            norm == "preparing workspace checkpoint…" || norm == "preparing workspace checkpoint..." ||
            norm == "waiting for model response…" || norm == "waiting for model response..." ||
            norm == "starting…" || norm == "starting..." || norm.hasPrefix("starting ") {
            statusText = ""
        }
    }
}

public enum AgentContentSegment: Equatable, Sendable {
    case text(String)
    case code(language: String, content: String)
}

public enum AgentMarkdownSplitter {
    /// Splits streaming or completed markdown text into prose and fenced code blocks
    /// so mobile chat bubbles can render copyable monospaced code cards cleanly.
    public static func split(_ raw: String) -> [AgentContentSegment] {
        guard !raw.isEmpty else { return [] }
        let normalized = raw.replacingOccurrences(of: "\r\n", with: "\n")
        let lines = normalized.split(separator: "\n", omittingEmptySubsequences: false)
        var segments: [AgentContentSegment] = []
        var textLines: [Substring] = []
        var codeLines: [Substring] = []
        var inCode = false
        var codeLang = ""

        func flushText() {
            guard !textLines.isEmpty else { return }
            let joined = textLines.joined(separator: "\n").trimmingCharacters(in: .newlines)
            if !joined.isEmpty {
                segments.append(.text(joined))
            }
            textLines.removeAll(keepingCapacity: true)
        }

        func flushCode() {
            let joined = codeLines.joined(separator: "\n")
            segments.append(.code(language: codeLang, content: joined))
            codeLines.removeAll(keepingCapacity: true)
            codeLang = ""
        }

        for line in lines {
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("```") {
                if !inCode {
                    flushText()
                    inCode = true
                    codeLang = String(trimmed.dropFirst(3)).trimmingCharacters(in: .whitespaces)
                } else {
                    flushCode()
                    inCode = false
                }
            } else if inCode {
                codeLines.append(line)
            } else {
                textLines.append(line)
            }
        }
        if inCode {
            flushCode()
        } else {
            flushText()
        }
        return segments
    }
}

public enum AgentPathHelper {
    public static func isBareFilesystemRoot(_ rawPath: String) -> Bool {
        let s = rawPath.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.isEmpty || s == "/" || s == "\\" { return true }
        let chars = Array(s)
        let isDrive = chars.count >= 2 && chars[1] == ":" && chars[0].isLetter
        if chars.count == 2 && isDrive { return true }
        return chars.count == 3 && isDrive && (chars[2] == "\\" || chars[2] == "/")
    }

    public static func normalizedKey(_ rawPath: String) -> String {
        var trimmed = rawPath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        if trimmed.hasPrefix("\\\\?\\UNC\\") || trimmed.hasPrefix("\\\\?\\unc\\") {
            trimmed = "\\\\" + String(trimmed.dropFirst(8))
        } else if trimmed.hasPrefix("\\\\?\\") {
            trimmed = String(trimmed.dropFirst(4))
        }
        if isWindowsPath(trimmed) {
            var norm = trimmed.replacingOccurrences(of: "/", with: "\\")
            if norm.hasPrefix("\\\\") {
                let tail = String(norm.dropFirst(2))
                norm = "\\\\" + collapseSeparators(tail, separator: "\\")
            } else {
                norm = collapseSeparators(norm, separator: "\\")
            }
            norm = trimTrailingSeparators(norm)
            if norm.count == 2 && norm.last == ":" {
                norm += "\\"
            }
            return norm.lowercased()
        } else {
            let collapsed = collapseSeparators(trimmed, separator: "/")
            return trimTrailingSeparators(collapsed)
        }
    }

    public static func pathsEqual(_ lhs: String, _ rhs: String) -> Bool {
        normalizedKey(lhs) == normalizedKey(rhs)
    }

    public static func matchAuthorizedRoot(
        prevRoots: [String],
        nextRoots: [String],
        requestedPath: String
    ) -> String? {
        let req = requestedPath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !req.isEmpty, !nextRoots.isEmpty else { return nil }
        if let exact = nextRoots.first(where: { pathsEqual($0, req) }) {
            return exact
        }
        let newlyAdded = nextRoots.filter { candidate in
            !prevRoots.contains(where: { pathsEqual($0, candidate) })
        }
        if newlyAdded.count == 1 {
            return newlyAdded[0]
        }
        if !newlyAdded.isEmpty {
            let reqLast = lastComponent(of: req).lowercased()
            if !reqLast.isEmpty,
               let byName = newlyAdded.first(where: { lastComponent(of: $0).lowercased() == reqLast }) {
                return byName
            }
            if let containing = newlyAdded
                .filter({ isPath(req, withinRoot: $0) })
                .max(by: { normalizedKey($0).count < normalizedKey($1).count }) {
                return containing
            }
            return newlyAdded.last
        }
        if let containing = nextRoots
            .filter({ isPath(req, withinRoot: $0) })
            .max(by: { normalizedKey($0).count < normalizedKey($1).count }) {
            return containing
        }
        let reqLast = lastComponent(of: req).lowercased()
        if !reqLast.isEmpty {
            let matches = nextRoots.filter { lastComponent(of: $0).lowercased() == reqLast }
            if matches.count == 1 {
                return matches[0]
            }
        }
        return nil
    }

    public static func lastComponent(of rawPath: String) -> String {
        let trimmed = rawPath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        let stripped = trimTrailingSeparators(trimmed)
        guard !stripped.isEmpty else { return trimmed }
        if let idx = stripped.lastIndex(where: { $0 == "/" || $0 == "\\" }) {
            let tail = String(stripped[stripped.index(after: idx)...])
            return tail.isEmpty ? stripped : tail
        }
        return stripped
    }

    public static func isPath(_ rawPath: String, withinRoot rawRoot: String) -> Bool {
        let normPath = normalizedKey(rawPath)
        let normRoot = normalizedKey(rawRoot)
        guard !normPath.isEmpty, !normRoot.isEmpty else { return false }
        if normPath == normRoot { return true }
        let sep = isWindowsPath(normRoot) ? "\\" : "/"
        if normRoot.hasSuffix(sep) {
            return normPath.hasPrefix(normRoot)
        }
        return normPath.hasPrefix(normRoot + sep)
    }

    public static func parentPath(of rawPath: String, withinRoots roots: [String]) -> String? {
        let trimmed = rawPath.trimmingCharacters(in: .whitespacesAndNewlines)
        let stripped = trimTrailingSeparators(trimmed)
        guard !stripped.isEmpty,
              let idx = stripped.lastIndex(where: { $0 == "/" || $0 == "\\" }) else {
            return nil
        }
        let prefix = String(stripped[..<idx])
        let candidate: String
        if prefix.isEmpty {
            candidate = String(stripped[idx])
        } else if prefix.count == 2 && prefix.hasSuffix(":") {
            candidate = prefix + String(stripped[idx])
        } else {
            candidate = prefix
        }
        guard !pathsEqual(candidate, stripped) else { return nil }
        for root in roots {
            if isPath(candidate, withinRoot: root) {
                return candidate
            }
        }
        return nil
    }

    private static func isWindowsPath(_ path: String) -> Bool {
        if path.hasPrefix("\\\\") || path.hasPrefix("//") || path.contains("\\") {
            return true
        }
        if path.count >= 2 {
            let first = path[path.startIndex]
            let second = path[path.index(after: path.startIndex)]
            if second == ":" && ((first >= "A" && first <= "Z") || (first >= "a" && first <= "z")) {
                return true
            }
        }
        return false
    }

    private static func collapseSeparators(_ path: String, separator: Character) -> String {
        var out = ""
        out.reserveCapacity(path.count)
        var prevWasSep = false
        for ch in path {
            if ch == separator {
                if !prevWasSep {
                    out.append(ch)
                    prevWasSep = true
                }
            } else {
                out.append(ch)
                prevWasSep = false
            }
        }
        return out
    }

    private static func trimTrailingSeparators(_ path: String) -> String {
        var s = path
        while s.count > 1, let last = s.last, (last == "/" || last == "\\") {
            if s.count == 3 && s[s.index(s.startIndex, offsetBy: 1)] == ":" {
                break
            }
            if s == "\\\\" {
                break
            }
            s.removeLast()
        }
        return s
    }
}

