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

public struct AgentChatMessage: Identifiable, Equatable, Sendable {
    public var id: String
    public var runId: String
    public var role: AgentMessageRole
    public var text: String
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

    public init(
        id: String,
        runId: String = "",
        role: AgentMessageRole,
        text: String = "",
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
        agentName: String = ""
    ) {
        self.id = id
        self.runId = runId
        self.role = role
        self.text = text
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
    public static func localized(code: String?, fallback: String?) -> String {
        let normCode = code?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
        switch normCode {
        case "disabled":
            return CoreL10n.t("目标设备已关闭远程 Agent CLI 或禁止访客访问，请在电脑端检查设置。")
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
            return CoreL10n.t("所选 Agent CLI 未启用或不在白名单内。")
        case "stream_not_supported":
            return CoreL10n.t("当前 Agent CLI 不支持结构化对话模式，请切换至终端模式。")
        case "pty_not_supported":
            return CoreL10n.t("当前 Agent CLI 不支持交互终端模式，请切换至对话模式。")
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
            return CoreL10n.t("无法加载目标设备的 Agent CLI 策略配置，请检查电脑端配置后重试。")
        case "agent_not_enabled":
            return CoreL10n.t("目标设备尚未开启远程 Agent CLI 模式，请在电脑端“设置 → 安全与托管”中开启后重试。")
        case "invalid_message":
            return CoreL10n.t("消息格式无效，请升级两侧 DeskPeer 后重试。")
        case "pty_resize_failed":
            return CoreL10n.t("调整远程终端窗口尺寸失败。")
        case "invalid_pty_input":
            return CoreL10n.t("发送的终端输入数据无效。")
        default:
            let trimmed = fallback?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            return trimmed.isEmpty ? CoreL10n.t("远程 Agent CLI 发生错误") : trimmed
        }
    }
}

public struct AgentSessionState: Equatable, Sendable {
    public var catalogLoaded: Bool
    public var agents: [AgentDescriptor]
    public var allowedRoots: [String]
    public var discoveredWorkspaces: [AgentDiscoveredWorkspace]
    public var canManageRoots: Bool
    public var recentSessions: [AgentHistoryItem]
    public var selectedAgentId: String
    public var selectedCwd: String
    public var selectedMode: String
    public var conversationId: String
    public var interactionMode: AgentInteractionMode
    public var dirsByPath: [String: [AgentDirEntry]]
    public var browsingDir: String
    public var isLoadingDirs: Bool
    public var pendingListDirsRequestId: String?
    public var isRefreshingCatalog: Bool
    public var addingRootPath: String?
    public var pendingAddRootRequestId: String?
    public var messages: [AgentChatMessage]
    public var activeRunId: String?
    public var discardedRunIds: Set<String>
    var discardedRunOrder: [String]
    var staleListDirsRequestIds: [String]
    public var ptyGeneration: UInt64
    public var ptyReady: Bool
    public var ptyExited: Bool
    public var ptyExitCode: Int?
    public var ptyError: String?
    public var ptyLines: [String]
    public var ptyTitle: String
    public var statusBanner: String?
    public var errorBanner: String?

    public init(
        catalogLoaded: Bool = false,
        agents: [AgentDescriptor] = [],
        allowedRoots: [String] = [],
        discoveredWorkspaces: [AgentDiscoveredWorkspace] = [],
        canManageRoots: Bool = false,
        recentSessions: [AgentHistoryItem] = [],
        selectedAgentId: String = "",
        selectedCwd: String = "",
        selectedMode: String = "",
        conversationId: String = "",
        interactionMode: AgentInteractionMode = .chat,
        dirsByPath: [String: [AgentDirEntry]] = [:],
        browsingDir: String = "",
        isLoadingDirs: Bool = false,
        isRefreshingCatalog: Bool = false,
        addingRootPath: String? = nil,
        pendingAddRootRequestId: String? = nil,
        messages: [AgentChatMessage] = [],
        activeRunId: String? = nil,
        discardedRunIds: Set<String> = [],
        ptyGeneration: UInt64 = 0,
        ptyReady: Bool = false,
        ptyExited: Bool = false,
        ptyExitCode: Int? = nil,
        ptyError: String? = nil,
        ptyLines: [String] = [],
        ptyTitle: String = "",
        statusBanner: String? = nil,
        errorBanner: String? = nil,
        pendingListDirsRequestId: String? = nil
    ) {
        self.catalogLoaded = catalogLoaded
        self.agents = agents
        self.allowedRoots = allowedRoots
        self.discoveredWorkspaces = discoveredWorkspaces
        self.canManageRoots = canManageRoots
        self.recentSessions = recentSessions
        self.selectedAgentId = selectedAgentId
        self.selectedCwd = selectedCwd
        self.selectedMode = selectedMode
        self.conversationId = conversationId
        self.interactionMode = interactionMode
        self.dirsByPath = dirsByPath
        self.browsingDir = browsingDir
        self.isLoadingDirs = isLoadingDirs
        self.pendingListDirsRequestId = pendingListDirsRequestId
        self.isRefreshingCatalog = isRefreshingCatalog
        self.addingRootPath = addingRootPath
        self.pendingAddRootRequestId = pendingAddRootRequestId
        self.messages = messages
        self.activeRunId = activeRunId
        self.discardedRunIds = discardedRunIds
        self.discardedRunOrder = Array(discardedRunIds)
        self.staleListDirsRequestIds = []
        self.ptyGeneration = ptyGeneration
        self.ptyReady = ptyReady
        self.ptyExited = ptyExited
        self.ptyExitCode = ptyExitCode
        self.ptyError = ptyError
        self.ptyLines = ptyLines
        self.ptyTitle = ptyTitle
        self.statusBanner = statusBanner
        self.errorBanner = errorBanner
    }

    public var isRunning: Bool { activeRunId != nil }

    public var selectedAgent: AgentDescriptor? {
        agents.first { $0.id == selectedAgentId }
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

    public var canSendPrompt: Bool {
        hasSelectableAgent && !selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !isRunning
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
            next.recentSessions = message.sessions ?? []

        case AgentMessage.typeEvent:
            if let ev = message.event {
                applyStreamEvent(ev, runId: message.runId, to: &next)
            }

        case AgentMessage.typePtyReady:
            next.ptyReady = true
            next.ptyExited = false
            next.ptyExitCode = nil
            next.ptyError = nil
            next.errorBanner = nil
            if let cid = message.conversationId?.trimmingCharacters(in: .whitespacesAndNewlines), !cid.isEmpty {
                next.conversationId = cid
            }

        case AgentMessage.typePtyExit:
            next.ptyReady = false
            next.ptyExited = true
            next.ptyExitCode = message.exitCode ?? 0

        case AgentMessage.typeError:
            let rawRunId = message.runId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let msgReqId = message.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if !rawRunId.isEmpty && next.discardedRunIds.contains(rawRunId) {
                return next
            }
            if rawRunId.isEmpty && !msgReqId.isEmpty && next.staleListDirsRequestIds.contains(msgReqId) {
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
            next.errorBanner = resolved
            if !rawRunId.isEmpty {
                recordDiscardedRunId(rawRunId, in: &next)
                if let idx = next.messages.lastIndex(where: { $0.role == .assistant && $0.runId == rawRunId }) {
                    next.messages[idx].isStreaming = false
                    next.messages[idx].statusText = ""
                    next.messages[idx].error = resolved
                    finishRunningTools(in: &next.messages[idx], failed: true)
                }
                if next.activeRunId == rawRunId {
                    next.activeRunId = nil
                }
            } else {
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

    public static func appendUserPrompt(state: AgentSessionState, runId: String, prompt: String) -> AgentSessionState {
        var next = state
        next.discardedRunIds.remove(runId)
        next.discardedRunOrder.removeAll { $0 == runId }
        let aid = state.selectedAgentId
        let aname = resolvedAgentDisplayName(in: state, agentId: aid)
        let userMsg = AgentChatMessage(
            id: "\(runId)-user",
            runId: runId,
            role: .user,
            text: prompt,
            isStreaming: false
        )
        let assistantMsg = AgentChatMessage(
            id: runId,
            runId: runId,
            role: .assistant,
            text: "",
            isStreaming: true,
            agentId: aid,
            agentName: aname
        )
        next.messages.append(userMsg)
        next.messages.append(assistantMsg)
        next.activeRunId = runId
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

    public static func prepareForReconnect(state: AgentSessionState) -> AgentSessionState {
        var next = state
        discardActiveRunInPlace(&next, messageError: nil)
        clearPtyStateInPlace(&next)
        next.ptyGeneration &+= 1
        next.dirsByPath = [:]
        next.isLoadingDirs = false
        next.pendingListDirsRequestId = nil
        next.staleListDirsRequestIds.removeAll()
        next.isRefreshingCatalog = false
        next.addingRootPath = nil
        next.pendingAddRootRequestId = nil
        next.errorBanner = nil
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

    public static func selectAgent(state: AgentSessionState, agentId: String) -> AgentSessionState {
        var next = state
        let trimmed = agentId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return next }
        if let target = next.agents.first(where: { $0.id == trimmed }), !target.isSelectable {
            return next
        }
        let previousMode = next.interactionMode
        let changed = (next.selectedAgentId != trimmed)
        next.selectedAgentId = trimmed
        if let agent = next.agents.first(where: { $0.id == trimmed }) {
            if changed || next.selectedMode.isEmpty || (!agent.modes.isEmpty && !agent.modes.contains(next.selectedMode)) {
                next.selectedMode = !agent.defaultMode.isEmpty ? agent.defaultMode : (agent.modes.first ?? "")
            }
            enforceInteractionMode(for: agent, state: &next)
        }
        if previousMode == .pty && next.interactionMode == .chat {
            clearPtyStateInPlace(&next)
        }
        if changed {
            discardActiveRunInPlace(&next, messageError: nil)
            next.conversationId = ""
            next.errorBanner = nil
        }
        return next
    }

    public static func selectWorkspace(state: AgentSessionState, cwd: String) -> AgentSessionState {
        var next = state
        let trimmed = cwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return next }
        if !AgentPathHelper.pathsEqual(next.selectedCwd, trimmed) {
            discardActiveRunInPlace(&next, messageError: nil)
            next.selectedCwd = trimmed
            next.browsingDir = trimmed
            next.conversationId = ""
            next.errorBanner = nil
        }
        return next
    }

    public static func selectMode(state: AgentSessionState, mode: String) -> AgentSessionState {
        var next = state
        next.selectedMode = mode.trimmingCharacters(in: .whitespacesAndNewlines)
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
        discardActiveRunInPlace(&next, messageError: nil)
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
        next.messages = []
        next.activeRunId = nil
        next.errorBanner = nil
        next.statusBanner = item.title.isEmpty ? nil : item.title
        return next
    }

    public static func startNewConversation(state: AgentSessionState) -> AgentSessionState {
        var next = state
        discardActiveRunInPlace(&next, messageError: nil)
        for msg in next.messages where !msg.runId.isEmpty {
            recordDiscardedRunId(msg.runId, in: &next)
        }
        next.conversationId = ""
        next.messages = []
        next.activeRunId = nil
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
        if let idx = state.messages.lastIndex(where: { $0.role == .assistant && $0.runId == active }) {
            state.messages[idx].isStreaming = false
            state.messages[idx].statusText = ""
            if let messageError, !messageError.isEmpty {
                state.messages[idx].error = messageError
            }
            finishRunningTools(in: &state.messages[idx], failed: true)
        }
        state.activeRunId = nil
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
        state.catalogLoaded = true
        state.agents = catalog.agents
        state.allowedRoots = catalog.allowedRoots
        state.discoveredWorkspaces = catalog.discoveredWorkspaces
        state.canManageRoots = catalog.canManageRoots
        state.recentSessions = catalog.recentSessions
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

        if let agent = state.selectedAgent {
            if state.selectedMode.isEmpty || (!agent.modes.isEmpty && !agent.modes.contains(state.selectedMode)) {
                state.selectedMode = !agent.defaultMode.isEmpty ? agent.defaultMode : (agent.modes.first ?? "")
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
    }

    private static func applyStreamEvent(_ ev: AgentStreamEvent, runId rawRunId: String?, to state: inout AgentSessionState) {
        let trimmedRawRunId = rawRunId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !trimmedRawRunId.isEmpty && state.discardedRunIds.contains(trimmedRawRunId) {
            return
        }
        let resolvedRunId: String
        if !trimmedRawRunId.isEmpty {
            resolvedRunId = trimmedRawRunId
        } else if let active = state.activeRunId, !active.isEmpty {
            resolvedRunId = active
        } else {
            return
        }
        if state.discardedRunIds.contains(resolvedRunId) {
            return
        }
        if let active = state.activeRunId, !active.isEmpty, resolvedRunId != active {
            return
        }

        let msgIndex: Int
        if let existing = state.messages.lastIndex(where: { $0.role == .assistant && $0.runId == resolvedRunId }) {
            if state.activeRunId == nil && !state.messages[existing].isStreaming {
                return
            }
            msgIndex = existing
        } else {
            guard let active = state.activeRunId, !active.isEmpty, active == resolvedRunId else {
                return
            }
            let aid = state.selectedAgentId
            let aname = resolvedAgentDisplayName(in: state, agentId: aid)
            state.messages.append(
                AgentChatMessage(
                    id: resolvedRunId,
                    runId: resolvedRunId,
                    role: .assistant,
                    isStreaming: true,
                    agentId: aid,
                    agentName: aname
                )
            )
            msgIndex = state.messages.count - 1
        }

        let kind = ev.kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        switch kind {
        case AgentStreamEvent.kindSessionInit:
            if !ev.conversationId.isEmpty {
                state.conversationId = ev.conversationId
            }
            if !ev.model.isEmpty {
                state.messages[msgIndex].model = ev.model
            }
            if !ev.status.isEmpty {
                state.messages[msgIndex].statusText = ev.status
            }

        case AgentStreamEvent.kindThinkingDelta:
            appendCappedHead(&state.messages[msgIndex].thinking, delta: ev.text, maxBytes: maxThinkingBytes)

        case AgentStreamEvent.kindTextDelta:
            appendCappedHead(&state.messages[msgIndex].text, delta: ev.text, maxBytes: maxMessageTextBytes)

        case AgentStreamEvent.kindToolStart:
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

        case AgentStreamEvent.kindToolUpdate:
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
            }

        case AgentStreamEvent.kindToolEnd:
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
            }

        case AgentStreamEvent.kindStatus:
            let statusLine = !ev.status.isEmpty ? ev.status : ev.text
            state.messages[msgIndex].statusText = statusLine

        case AgentStreamEvent.kindTurnDone:
            state.messages[msgIndex].isStreaming = false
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
            state.messages[msgIndex].exitCode = ev.exitCode
            if !ev.error.isEmpty {
                state.messages[msgIndex].error = ev.error
            }
            finishRunningTools(in: &state.messages[msgIndex], failed: ev.exitCode != 0 || !ev.error.isEmpty)
            recordDiscardedRunId(resolvedRunId, in: &state)
            if state.activeRunId == resolvedRunId {
                state.activeRunId = nil
            }

        case AgentStreamEvent.kindError:
            let errText = !ev.error.isEmpty ? ev.error : (!ev.text.isEmpty ? ev.text : CoreL10n.t("远程 Agent CLI 执行失败"))
            recordDiscardedRunId(resolvedRunId, in: &state)
            state.messages[msgIndex].isStreaming = false
            state.messages[msgIndex].statusText = ""
            state.messages[msgIndex].error = errText
            finishRunningTools(in: &state.messages[msgIndex], failed: true)
            state.errorBanner = errText
            if state.activeRunId == resolvedRunId {
                state.activeRunId = nil
            }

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

    private static func finishRunningTools(in message: inout AgentChatMessage, failed: Bool) {
        for idx in message.tools.indices where message.tools[idx].status == .running {
            message.tools[idx].status = failed ? .failed : .succeeded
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

