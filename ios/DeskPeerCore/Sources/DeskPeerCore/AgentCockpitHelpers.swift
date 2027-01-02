import CryptoKit
import Foundation

public struct AgentDownloadedArtifact: Identifiable, Equatable, Sendable {
    public var id: String
    public var artifact: AgentArtifact
    public var attachment: AgentAttachment?
    public var data: Data
    public var receivedAt: Int64

    public init(
        id: String,
        artifact: AgentArtifact,
        attachment: AgentAttachment? = nil,
        data: Data,
        receivedAt: Int64 = Wire.nowSeconds()
    ) {
        self.id = id
        self.artifact = artifact
        self.attachment = attachment
        self.data = data
        self.receivedAt = receivedAt
    }

    public func toAttachmentItem() -> AgentAttachmentItem {
        let attId = attachment?.id.isEmpty == false ? attachment!.id : artifact.attachmentId
        let name = attachment?.name.isEmpty == false ? attachment!.name : artifact.name
        let mime = attachment?.mimeType.isEmpty == false ? attachment!.mimeType : artifact.mimeType
        let size = (attachment?.size ?? 0) > 0 ? attachment!.size : Int64(data.count)
        let isImg = attachment?.isImage ?? artifact.isImage
        let rel = attachment?.relPath.isEmpty == false ? attachment!.relPath : artifact.relPath
        return AgentAttachmentItem(
            id: attId.isEmpty ? id : attId,
            name: name.isEmpty ? "snapshot.png" : name,
            mimeType: mime.isEmpty ? "image/png" : mime,
            size: size,
            isImage: isImg,
            relPath: rel,
            uploading: false,
            progress: 1.0,
            ready: !attId.isEmpty
        )
    }
}

public enum AgentCockpitReducer {
    public static func reduce(message: AgentMessage, state: inout AgentSessionState) {
        let msgType = message.type.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        switch msgType {
        case AgentMessage.typeGitDiffResult:
            state.isLoadingDiff = false
            state.diffError = nil
            state.latestDiff = message.gitDiff

        case AgentMessage.typeGitRevertResult:
            let ok = message.ok ?? false
            let msg = message.message?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if ok {
                let path = message.path ?? ""
                state.cockpitNotice = msg.isEmpty
                    ? CoreL10n.f("已还原文件：%@", path)
                    : msg
                state.diffError = nil
            } else {
                state.diffError = msg.isEmpty ? CoreL10n.t("还原文件失败") : msg
            }

        case AgentMessage.typeFilePreview:
            state.isLoadingFilePreview = false
            state.filePreviewError = nil
            state.filePreview = message.filePreview

        case AgentMessage.typeSearchFilesResult:
            state.isSearchingFiles = false
            state.searchFilesResults = message.files ?? []

        case AgentMessage.typeRollbackResult:
            let ok = message.ok ?? false
            let msg = message.message?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if ok {
                let restored = message.restoredFiles?.count ?? 0
                let removed = message.removedFiles?.count ?? 0
                state.cockpitNotice = msg.isEmpty
                    ? CoreL10n.f("已回滚检查点（恢复 %ld 个，移除 %ld 个文件）", restored, removed)
                    : msg
            } else {
                state.errorBanner = msg.isEmpty ? CoreL10n.t("检查点回滚失败") : msg
            }

        case AgentMessage.typeTaskListResult:
            state.isLoadingTasks = false
            if let tasks = message.tasks {
                state.tasks = tasks
                for t in tasks where AgentBackgroundReattach.isTerminalTaskStatus(t.status) {
                    AgentBackgroundReattach.removeDetachedRun(
                        runId: t.runId.isEmpty ? t.taskId : t.runId,
                        taskId: t.taskId,
                        in: &state
                    )
                }
            }

        case AgentMessage.typeTaskSubscribed:
            state.isLoadingTasks = false
            let msgReqId = message.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if msgReqId.isEmpty || msgReqId == state.pendingTaskSubscribeRequestId {
                state.pendingTaskSubscribeRequestId = nil
            }
            if let task = message.task {
                let rid = task.runId.isEmpty ? task.taskId : task.runId
                if !task.conversationId.isEmpty && task.crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() != "worker" {
                    AgentBackgroundReattach.onBackgroundConversationDiscovered(
                        runId: rid,
                        taskId: task.taskId,
                        agentId: task.agentId,
                        cwd: task.cwd,
                        conversationId: task.conversationId,
                        titleHint: task.title,
                        updatedAtSec: max(task.updatedAt, task.createdAt),
                        in: &state
                    )
                }
                if AgentBackgroundReattach.isTerminalTaskStatus(task.status) {
                    AgentBackgroundReattach.removeDetachedRun(runId: rid, taskId: task.taskId, in: &state)
                }
                upsertTask(task, in: &state.tasks)
                let taskConv = task.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
                let curConv = state.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
                let isStaleHijack = ((!rid.isEmpty && state.discardedRunIds.contains(rid)) ||
                    (!task.taskId.isEmpty && state.discardedRunIds.contains(task.taskId))) &&
                    state.activeTaskId != task.taskId &&
                    (taskConv.isEmpty || curConv != taskConv)
                if isStaleHijack {
                    return
                }
                let switchedConv = !curConv.isEmpty && !taskConv.isEmpty && curConv != taskConv
                let switchedTask = (state.activeTaskId != nil && !state.activeTaskId!.isEmpty && state.activeTaskId != task.taskId)
                let wasAwaitingInitialReplay = state.awaitingReattachReplay
                let alreadyReplayedForThisTask = !wasAwaitingInitialReplay &&
                    !switchedConv &&
                    !switchedTask &&
                    state.activeTaskId == task.taskId &&
                    state.lastSeq > 0 &&
                    !rid.isEmpty &&
                    state.messages.contains(where: { $0.role == .assistant && ($0.runId == rid || $0.id == rid) })
                state.lastSeq = alreadyReplayedForThisTask ? state.lastSeq : 0
                state.awaitingReattachReplay = false
                if switchedTask || switchedConv {
                    state.activeWorktreePath = ""
                    state.activeWorktreeBranch = ""
                    AgentStreamReducer.settleExternalLiveHistoryInPlace(&state)
                }
                state.activeTaskId = task.taskId
                if !task.agentId.isEmpty {
                    state.selectedAgentId = task.agentId
                }
                if !task.cwd.isEmpty {
                    state.selectedCwd = task.cwd
                    state.browsingDir = task.cwd
                }
                if !task.conversationId.isEmpty {
                    state.conversationId = task.conversationId
                    state.unreadDoneConversationIds.remove(taskConv)
                }
                if state.statusBanner == AgentStreamReducer.reconnectingBackgroundStatusText {
                    state.statusBanner = nil
                }
                if !task.approvalPolicy.isEmpty {
                    state.approvalPolicy = AgentCockpitPolicy.normalizeApprovalPolicy(task.approvalPolicy)
                }
                state.pendingApproval = task.pendingApproval
                state.pendingQuestion = task.pendingQuestion
                let isActiveTask = AgentBackgroundReattach.isActiveTaskStatus(task.status)
                AgentBackgroundReattach.unignoreRunIds([rid, task.runId, task.taskId], in: &state)
                if isActiveTask {
                    let priorSource: [AgentChatMessage]
                    if switchedConv || (switchedTask && task.conversationId.isEmpty) {
                        priorSource = []
                    } else {
                        priorSource = state.messages.filter { $0.runId != rid }
                    }
                    let settledPrior = AgentBackgroundReattach.stripTrailingPartialHistoryAssistant(
                        priorSource,
                        stripTrailingStreamingAssistant: true
                    )
                    let existingActiveTurn: [AgentChatMessage]
                    if switchedConv {
                        existingActiveTurn = []
                    } else if wasAwaitingInitialReplay {
                        existingActiveTurn = state.messages.filter { $0.runId == rid && $0.role == .user }
                    } else {
                        existingActiveTurn = state.messages.filter { $0.runId == rid }
                    }
                    let preReplayStartedAt = state.messages
                        .last(where: { $0.runId == rid && $0.role == .assistant })?
                        .startedAt
                    var detached = AgentBackgroundReattach.findDetachedRun(in: state, runId: rid, taskId: task.taskId)
                    if detached?.startedAt == nil, let preReplayStartedAt, var d = detached {
                        d.startedAt = preReplayStartedAt
                        detached = d
                    }
                    let displayName = state.agents.first(where: { $0.id == task.agentId })?.name.isEmpty == false
                        ? state.agents.first(where: { $0.id == task.agentId })!.name
                        : (task.agentName.isEmpty ? task.agentId : task.agentName)
                    state.messages = AgentBackgroundReattach.hydrateActiveTaskTurn(
                        priorMessages: settledPrior,
                        existingActiveTurn: existingActiveTurn,
                        targetRun: rid,
                        agentId: task.agentId,
                        agentName: displayName,
                        taskTitle: task.title,
                        taskCreatedAtSec: task.createdAt,
                        pendingApproval: task.pendingApproval,
                        pendingQuestion: task.pendingQuestion,
                        detached: detached
                    )
                    state.externalInProgress = false
                    state.activeRunId = rid
                } else {
                    state.pendingApproval = nil
                    state.pendingQuestion = nil
                    if state.activeRunId == rid || state.activeRunId == task.taskId {
                        state.activeRunId = nil
                    }
                    if let idx = state.messages.lastIndex(where: { $0.role == .assistant && ($0.runId == rid || $0.id == rid) }) {
                        state.messages[idx].isStreaming = false
                        state.messages[idx].activePhase = ""
                        state.messages[idx].statusText = ""
                        if task.status == AgentCockpitPolicy.taskStatusDone {
                            state.messages[idx].isCancelled = false
                            for tIdx in state.messages[idx].tools.indices where state.messages[idx].tools[tIdx].status == .running {
                                state.messages[idx].tools[tIdx].status = .succeeded
                            }
                        } else if task.status == AgentCockpitPolicy.taskStatusCancelled {
                            state.messages[idx].isCancelled = true
                            for tIdx in state.messages[idx].tools.indices where state.messages[idx].tools[tIdx].status == .running {
                                state.messages[idx].tools[tIdx].status = .failed
                            }
                        } else if task.status == AgentCockpitPolicy.taskStatusError {
                            state.messages[idx].isCancelled = false
                            if !task.error.isEmpty && (state.messages[idx].error?.isEmpty ?? true) {
                                state.messages[idx].error = task.error
                            }
                            for tIdx in state.messages[idx].tools.indices where state.messages[idx].tools[tIdx].status == .running {
                                state.messages[idx].tools[tIdx].status = .failed
                            }
                        }
                    }
                }
            } else if let tid = message.taskId, !tid.isEmpty {
                if state.activeTaskId != tid {
                    state.lastSeq = 0
                }
                state.activeTaskId = tid
                AgentBackgroundReattach.unignoreRunIds([tid], in: &state)
            }
            if message.truncated == true {
                state.cockpitNotice = CoreL10n.t("部分早期任务输出已被主机裁剪，已同步最新片段。")
            }

        case AgentMessage.typeTaskUpdate:
            if let task = message.task {
                let rid = task.runId.isEmpty ? task.taskId : task.runId
                let isWorker = task.crewRole.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "worker"
                let prevStatus = state.tasks.first(where: { $0.taskId == task.taskId })?.status ?? ""
                let wasTerminal = AgentBackgroundReattach.isTerminalTaskStatus(prevStatus)
                let hadDetached = AgentBackgroundReattach.findDetachedRun(in: state, runId: rid, taskId: task.taskId) != nil
                if !task.conversationId.isEmpty && !isWorker {
                    AgentBackgroundReattach.onBackgroundConversationDiscovered(
                        runId: rid,
                        taskId: task.taskId,
                        agentId: task.agentId,
                        cwd: task.cwd,
                        conversationId: task.conversationId,
                        titleHint: task.title,
                        updatedAtSec: max(task.updatedAt, task.createdAt),
                        in: &state
                    )
                }
                let isTerminal = AgentBackgroundReattach.isTerminalTaskStatus(task.status)
                if isTerminal {
                    AgentBackgroundReattach.removeDetachedRun(runId: rid, taskId: task.taskId, in: &state)
                }
                upsertTask(task, in: &state.tasks)
                let taskConv = task.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
                let curConv = state.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
                let matchesCurrent = state.activeTaskId == task.taskId ||
                    (state.activeRunId != nil && (state.activeRunId == task.runId || state.activeRunId == task.taskId)) ||
                    (!taskConv.isEmpty && taskConv == curConv)
                if !matchesCurrent &&
                    !isWorker &&
                    isTerminal &&
                    (!wasTerminal || hadDetached) &&
                    !taskConv.isEmpty &&
                    (task.status == AgentCockpitPolicy.taskStatusDone || task.status == AgentCockpitPolicy.taskStatusError) {
                    state.unreadDoneConversationIds.insert(taskConv)
                }
                if state.activeTaskId == task.taskId ||
                    (state.activeRunId != nil && (state.activeRunId == task.runId || state.activeRunId == task.taskId)) {
                    if isTerminal {
                        state.pendingApproval = nil
                        state.pendingQuestion = nil
                        state.awaitingReattachReplay = false
                        if state.activeRunId == task.runId || state.activeRunId == task.taskId {
                            state.activeRunId = nil
                        }
                        if let idx = state.messages.lastIndex(where: { $0.role == .assistant && ($0.runId == rid || $0.id == rid) }),
                           state.messages[idx].isStreaming {
                            state.messages[idx].isStreaming = false
                            state.messages[idx].activePhase = ""
                            state.messages[idx].statusText = ""
                            let isDone = task.status == AgentCockpitPolicy.taskStatusDone
                            let isCancelled = task.status == AgentCockpitPolicy.taskStatusCancelled
                            state.messages[idx].isCancelled = isDone ? false : (isCancelled || state.messages[idx].isCancelled)
                            if !isDone && !isCancelled && !task.error.isEmpty && (state.messages[idx].error?.isEmpty ?? true) {
                                state.messages[idx].error = task.error
                            }
                            for tIdx in state.messages[idx].tools.indices where state.messages[idx].tools[tIdx].status == .running {
                                state.messages[idx].tools[tIdx].status = isDone ? .succeeded : .failed
                            }
                        }
                    } else {
                        state.pendingApproval = task.pendingApproval
                        state.pendingQuestion = task.pendingQuestion
                    }
                }
            }

        case AgentMessage.typeHandoffResult:
            AgentStreamReducer.settleExternalLiveHistoryInPlace(&state)
            if let task = message.task {
                upsertTask(task, in: &state.tasks)
            }
            let targetAgent = message.agentId ?? message.task?.agentId ?? ""
            let targetCwd = message.cwd ?? message.task?.cwd ?? state.selectedCwd
            let newTaskId = message.taskId ?? message.task?.taskId ?? ""
            let newRunId = message.runId ?? message.task?.runId ?? newTaskId
            if !targetAgent.isEmpty {
                state.selectedAgentId = targetAgent
            }
            if !targetCwd.isEmpty {
                state.selectedCwd = targetCwd
                state.browsingDir = targetCwd
            }
            if !newTaskId.isEmpty {
                state.activeTaskId = newTaskId
            }
            state.activeWorktreePath = message.worktreePath?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            state.activeWorktreeBranch = message.branch?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            state.conversationId = message.task?.conversationId ?? ""
            state.lastSeq = 0
            state.awaitingReattachReplay = false
            if !newRunId.isEmpty {
                state.discardedRunIds.remove(newRunId)
                let promptText = message.prompt?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                if !promptText.isEmpty {
                    state.messages.append(
                        AgentChatMessage(
                            id: "\(newRunId)-user",
                            runId: newRunId,
                            role: .user,
                            text: promptText,
                            isStreaming: false
                        )
                    )
                }
                let aname = state.agents.first(where: { $0.id == targetAgent })?.name ?? targetAgent
                state.messages.append(
                    AgentChatMessage(
                        id: newRunId,
                        runId: newRunId,
                        role: .assistant,
                        isStreaming: true,
                        agentId: targetAgent,
                        agentName: aname,
                        activePhase: "starting",
                        startedAt: Date()
                    )
                )
                state.activeRunId = newRunId
            }
            state.cockpitNotice = CoreL10n.f("已交接至 %@", targetAgent.isEmpty ? "Agent" : targetAgent)

        case AgentMessage.typeReviewResult:
            state.isRunningReview = false
            state.reviewError = nil
            state.reviewResult = message.review

        case AgentMessage.typeHostBrowseResult:
            let reqId = message.requestId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if let expected = state.pendingHostBrowseRequestId, !expected.isEmpty, !reqId.isEmpty, reqId != expected {
                return
            }
            state.pendingHostBrowseRequestId = nil
            state.isLoadingHostBrowse = false
            state.hostBrowseError = nil
            state.hostBrowsePath = message.path ?? ""
            state.hostBrowseParent = message.parentPath ?? ""
            state.hostBrowseRoots = message.hostRoots ?? []
            state.hostBrowseEntries = message.hostEntries ?? []
            state.hostBrowseTruncated = message.truncated ?? false

        case AgentMessage.typeManageAgentResult:
            if let cat = message.catalog {
                AgentStreamReducer.applyCatalogFromManage(cat, to: &state)
            }
            state.manageBusy = false
            if message.ok == false {
                let err = message.error?.trimmingCharacters(in: .whitespacesAndNewlines)
                    ?? message.message?.trimmingCharacters(in: .whitespacesAndNewlines)
                    ?? ""
                state.manageError = err.isEmpty ? CoreL10n.t("更新远端 Agent 设置失败") : err
                state.manageStatus = ""
            } else {
                state.manageError = nil
                state.manageStatus = message.message?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            }

        case AgentMessage.typeGitStatusResult:
            state.isLoadingGitStatus = false
            state.gitStatus = message.gitStatus

        case AgentMessage.typeGitActionResult:
            state.gitActionBusy = false
            if let st = message.gitStatus {
                state.gitStatus = st
            }
            if message.ok == false {
                let err = message.error?.trimmingCharacters(in: .whitespacesAndNewlines)
                    ?? message.message?.trimmingCharacters(in: .whitespacesAndNewlines)
                    ?? ""
                state.diffError = err.isEmpty ? CoreL10n.t("Git 操作失败") : err
                state.gitActionNotice = ""
            } else {
                state.diffError = nil
                let rawNotice = message.message?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                state.gitActionNotice = AgentLiveProgressHelper.localizeGitNotice(rawNotice)
            }

        case AgentMessage.typeArenaResult:
            state.arenaRunning = false
            state.arenaEntries = message.arenaEntries ?? []
            if message.ok == false {
                let err = message.error?.trimmingCharacters(in: .whitespacesAndNewlines)
                    ?? message.message?.trimmingCharacters(in: .whitespacesAndNewlines)
                    ?? ""
                state.arenaError = err.isEmpty ? CoreL10n.t("竞技场启动失败") : err
            } else {
                state.arenaError = nil
            }

        case AgentMessage.typeWorktreeListResult:
            state.isLoadingWorktrees = false
            state.worktrees = message.worktrees ?? []

        case AgentMessage.typeWorktreeActionResult:
            state.worktreeActionBusy = false
            if let list = message.worktrees {
                state.worktrees = list
            }
            if message.ok == false {
                let err = message.error?.trimmingCharacters(in: .whitespacesAndNewlines)
                    ?? message.message?.trimmingCharacters(in: .whitespacesAndNewlines)
                    ?? ""
                state.errorBanner = err.isEmpty ? CoreL10n.t("工作树操作失败") : err
            } else {
                if !state.activeWorktreePath.isEmpty {
                    let targetWt = message.worktreePath?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                    let matchesTarget = !targetWt.isEmpty && AgentPathHelper.pathsEqual(state.activeWorktreePath, targetWt)
                    let missingFromList = message.worktrees.map { list in
                        !list.contains(where: { AgentPathHelper.pathsEqual($0.path, state.activeWorktreePath) })
                    } ?? false
                    if matchesTarget || missingFromList {
                        state.activeWorktreePath = ""
                        state.activeWorktreeBranch = ""
                    }
                }
                if let msg = message.message?.trimmingCharacters(in: .whitespacesAndNewlines), !msg.isEmpty {
                    state.cockpitNotice = AgentLiveProgressHelper.localizeGitNotice(msg)
                }
            }

        case AgentMessage.typeWorkspaceContextResult:
            state.isLoadingWorkspaceContext = false
            state.workspaceContext = message.workspaceContext

        case AgentMessage.typeSessionMetaResult:
            let convId = message.conversationId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            let agId = message.agentId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            guard !convId.isEmpty else { break }
            if message.deleted == true {
                state.recentSessions.removeAll { item in
                    item.conversationId == convId && (agId.isEmpty || item.agentId.caseInsensitiveCompare(agId) == .orderedSame)
                }
            } else {
                for idx in state.recentSessions.indices {
                    if state.recentSessions[idx].conversationId == convId &&
                        (agId.isEmpty || state.recentSessions[idx].agentId.caseInsensitiveCompare(agId) == .orderedSame) {
                        if let pinned = message.pinned {
                            state.recentSessions[idx].pinned = pinned
                        }
                        if let title = message.title?.trimmingCharacters(in: .whitespacesAndNewlines), !title.isEmpty {
                            state.recentSessions[idx].title = title
                        }
                    }
                }
                state.recentSessions = AgentStreamReducer.sortHistoryPinnedFirst(state.recentSessions)
            }

        default:
            break
        }
    }

    public static func upsertTask(_ task: AgentTaskSummary, in tasks: inout [AgentTaskSummary]) {
        guard !task.taskId.isEmpty else { return }
        if let idx = tasks.firstIndex(where: { $0.taskId == task.taskId }) {
            tasks[idx] = task
        } else {
            tasks.insert(task, at: 0)
        }
        tasks.sort { $0.updatedAt > $1.updatedAt }
    }
}

public struct AgentSlashSuggestion: Identifiable, Equatable, Sendable {
    public var command: String
    public var description: String
    public var isCli: Bool
    public var builtIn: AgentSlashCommand?

    public var id: String { "\(isCli ? "cli" : "dp"):\(command)" }

    public init(command: String, description: String = "", isCli: Bool = false, builtIn: AgentSlashCommand? = nil) {
        self.command = command
        self.description = description
        self.isCli = isCli
        self.builtIn = builtIn
    }
}

public enum AgentSlashCommand: String, CaseIterable, Identifiable, Sendable {
    case diff = "/diff"
    case test = "/test"
    case undo = "/undo"
    case status = "/status"
    case screenshot = "/screenshot"
    case review = "/review"
    case handoff = "/handoff"
    case crew = "/crew"

    public var id: String { rawValue }

    public var title: String { rawValue }

    public var subtitle: String {
        switch self {
        case .diff:
            return CoreL10n.t("查看工作区 Git 变更差异")
        case .test:
            return CoreL10n.t("让 Agent 运行项目测试")
        case .undo:
            return CoreL10n.t("回滚到最近一次检查点")
        case .status:
            return CoreL10n.t("查看当前 Git 与工作区状态")
        case .screenshot:
            return CoreL10n.t("截取被控端当前桌面画面")
        case .review:
            return CoreL10n.t("发起多 Agent 交叉代码审查")
        case .handoff:
            return CoreL10n.t("将当前任务交接给其他 Agent")
        case .crew:
            return CoreL10n.t("启动智脑多 Agent 协同编排")
        }
    }

    public var iconName: String {
        switch self {
        case .diff: return "doc.text.magnifyingglass"
        case .test: return "checkmark.shield"
        case .undo: return "arrow.uturn.backward"
        case .status: return "info.circle"
        case .screenshot: return "camera.viewfinder"
        case .review: return "eye.circle"
        case .handoff: return "arrow.triangle.branch"
        case .crew: return "sparkles"
        }
    }

    public static func normalizeSlashInput(_ input: String) -> String {
        let trimmed = input.drop(while: { $0.isWhitespace })
        guard let first = trimmed.first else { return "" }
        if first == "／" || first == "、" {
            return "/" + String(trimmed.dropFirst())
        }
        return String(trimmed)
    }

    public static func matching(_ input: String) -> [AgentSlashCommand] {
        let trimmed = normalizeSlashInput(input).trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.hasPrefix("/"), !trimmed.contains(" "), !trimmed.contains("\n") else {
            return []
        }
        let lower = trimmed.lowercased()
        if lower == "/" {
            return allCases
        }
        return allCases.filter { $0.rawValue.hasPrefix(lower) }
    }

    public static func matchingAll(_ input: String, cliCommands: [AgentSlashCommandInfo]) -> [AgentSlashSuggestion] {
        let trimmed = normalizeSlashInput(input).trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.hasPrefix("/"), !trimmed.contains(" "), !trimmed.contains("\n") else {
            return []
        }
        let lower = trimmed.lowercased()
        var out: [AgentSlashSuggestion] = []
        var seen = Set<String>()
        for cli in cliCommands {
            var cmd = cli.command.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cmd.isEmpty else { continue }
            if !cmd.hasPrefix("/") { cmd = "/" + cmd }
            let key = cmd.lowercased()
            if (lower == "/" || key.hasPrefix(lower)) && seen.insert(key).inserted {
                out.append(AgentSlashSuggestion(
                    command: cmd,
                    description: cli.description.trimmingCharacters(in: .whitespacesAndNewlines),
                    isCli: true,
                    builtIn: nil
                ))
            }
        }
        for item in allCases {
            let key = item.rawValue.lowercased()
            if (lower == "/" || key.hasPrefix(lower)) && seen.insert(key).inserted {
                out.append(AgentSlashSuggestion(
                    command: item.rawValue,
                    description: item.subtitle,
                    isCli: false,
                    builtIn: item
                ))
            }
        }
        return out
    }

    public static func activeAtQuery(in input: String) -> String? {
        guard let lastAt = input.lastIndex(of: "@") else { return nil }
        if lastAt > input.startIndex {
            let prev = input[input.index(before: lastAt)]
            if !prev.isWhitespace && prev != "\n" {
                return nil
            }
        }
        let tail = String(input[input.index(after: lastAt)...])
        if tail.contains(where: { $0.isWhitespace || $0 == "\n" }) {
            return nil
        }
        return tail
    }

    public static func replacingActiveAtQuery(in input: String, with path: String) -> String {
        guard let lastAt = input.lastIndex(of: "@") else { return input }
        let prefix = String(input[..<lastAt])
        return prefix + "@" + path + " "
    }
}

public struct AgentFileReference: Identifiable, Equatable, Sendable {
    public var path: String
    public var line: Int?

    public init(path: String, line: Int? = nil) {
        self.path = path
        self.line = line
    }

    public var id: String {
        if let line { return "\(path):\(line)" }
        return path
    }

    public var displayLabel: String {
        id
    }
}

public enum AgentFileLinkParser {
    private static let truncatedRegex: NSRegularExpression? = {
        try? NSRegularExpression(pattern: #"[^\s\[\]()]*\s*<truncated\s+\d+\s+bytes>\s*[^\s\[\]()]*"#, options: [])
    }()

    private static let mdFileLinkRegex: NSRegularExpression? = {
        try? NSRegularExpression(pattern: #"\[([^\]]+?)\]\((file://[^)\s]+)\)"#, options: [])
    }()

    private static let regex: NSRegularExpression? = {
        let pattern = #"(?:^|[\s`(\["'])([A-Za-z0-9_.\-/\\]+?\.[A-Za-z0-9]{1,10})(?::(\d{1,6}))?(?=$|[\s`)\]"',.;])"#
        return try? NSRegularExpression(pattern: pattern, options: [])
    }()

    public static func extractReferences(from text: String, limit: Int = 8) -> [AgentFileReference] {
        guard !text.isEmpty, let regex else { return [] }
        var cleaned = text
        if let truncatedRegex {
            let nsClean = cleaned as NSString
            cleaned = truncatedRegex.stringByReplacingMatches(in: cleaned, options: [], range: NSRange(location: 0, length: nsClean.length), withTemplate: " ")
        }
        var seen: Set<String> = []
        var seenBase: Set<String> = []
        var out: [AgentFileReference] = []

        var masked = cleaned
        if let mdFileLinkRegex {
            let ns = cleaned as NSString
            let mdMatches = mdFileLinkRegex.matches(in: cleaned, options: [], range: NSRange(location: 0, length: ns.length))
            for m in mdMatches where m.numberOfRanges >= 3 {
                let urlStr = ns.substring(with: m.range(at: 2))
                var pathPart = urlStr
                var lineNum: Int? = nil
                if let hashIdx = pathPart.firstIndex(of: "#") {
                    let frag = String(pathPart[pathPart.index(after: hashIdx)...])
                        .trimmingCharacters(in: .whitespacesAndNewlines)
                    let stripped = frag.hasPrefix("L") || frag.hasPrefix("l") ? String(frag.dropFirst()) : frag
                    let startPart = stripped.split(separator: "-").first.map(String.init) ?? stripped
                    if let parsed = Int(startPart), parsed > 0 { lineNum = parsed }
                    pathPart = String(pathPart[..<hashIdx])
                }
                if pathPart.lowercased().hasPrefix("file://") {
                    pathPart = String(pathPart.dropFirst("file://".count))
                }
                pathPart = pathPart.removingPercentEncoding ?? pathPart
                if pathPart.count >= 3, pathPart.first == "/" {
                    let idx1 = pathPart.index(after: pathPart.startIndex)
                    let idx2 = pathPart.index(after: idx1)
                    if pathPart[idx1].isLetter && pathPart[idx2] == ":" {
                        pathPart = String(pathPart.dropFirst())
                    }
                }
                guard !pathPart.isEmpty else { continue }
                let ref = AgentFileReference(path: pathPart, line: lineNum)
                if seen.insert(ref.id.lowercased()).inserted {
                    let base = (pathPart as NSString).lastPathComponent.lowercased()
                    if !base.isEmpty { seenBase.insert(base) }
                    out.append(ref)
                    if out.count >= limit { return out }
                }
            }
            masked = mdFileLinkRegex.stringByReplacingMatches(in: cleaned, options: [], range: NSRange(location: 0, length: ns.length), withTemplate: " ")
        }

        let ns = masked as NSString
        let range = NSRange(location: 0, length: ns.length)
        let matches = regex.matches(in: masked, options: [], range: range)
        for match in matches {
            guard match.numberOfRanges >= 2 else { continue }
            let pathRange = match.range(at: 1)
            guard pathRange.location != NSNotFound else { continue }
            let rawPath = ns.substring(with: pathRange)
            guard !rawPath.hasPrefix("http"), !rawPath.contains("://"), rawPath.contains("/") || rawPath.contains(".") else {
                continue
            }
            if !rawPath.contains("/") && !rawPath.contains("\\") && seenBase.contains(rawPath.lowercased()) {
                continue
            }
            let ext = (rawPath as NSString).pathExtension.lowercased()
            if ext.isEmpty || ext.allSatisfy(\.isNumber) {
                continue
            }
            var lineNum: Int? = nil
            if match.numberOfRanges >= 3 {
                let lineRange = match.range(at: 2)
                if lineRange.location != NSNotFound, let parsed = Int(ns.substring(with: lineRange)), parsed > 0 {
                    lineNum = parsed
                }
            }
            let ref = AgentFileReference(path: rawPath, line: lineNum)
            if seen.insert(ref.id.lowercased()).inserted {
                out.append(ref)
                if out.count >= limit { break }
            }
        }
        return out
    }
}

public final class AgentArtifactAssembler: @unchecked Sendable {
    private struct InFlight {
        let artifact: AgentArtifact
        let attachment: AgentAttachment?
        var buffer: Data
    }

    private let lock = NSLock()
    private var transfers: [String: InFlight] = [:]

    public init() {}

    public func reset() {
        lock.withLock {
            transfers.removeAll()
        }
    }

    public func begin(artifactId: String, artifact: AgentArtifact, attachment: AgentAttachment?) {
        guard !artifactId.isEmpty else { return }
        lock.withLock {
            transfers[artifactId] = InFlight(artifact: artifact, attachment: attachment, buffer: Data())
        }
    }

    public func appendChunk(artifactId: String, encodedData: String) -> Bool {
        guard !artifactId.isEmpty,
              let chunk = try? AgentCockpitPolicy.decodeArtifactData(encodedData) else {
            return false
        }
        return lock.withLock {
            guard var entry = transfers[artifactId] else { return false }
            if Int64(entry.buffer.count + chunk.count) > AgentCockpitPolicy.maxArtifactBytes {
                transfers.removeValue(forKey: artifactId)
                return false
            }
            entry.buffer.append(chunk)
            transfers[artifactId] = entry
            return true
        }
    }

    public func finish(artifactId: String, expectedSha256: String?) -> Result<AgentDownloadedArtifact, Error> {
        let entryOpt = lock.withLock { transfers.removeValue(forKey: artifactId) }
        guard let entry = entryOpt else {
            return .failure(NSError(domain: "DeskPeerCore", code: 404, userInfo: [NSLocalizedDescriptionKey: CoreL10n.t("未找到对应的输出产物或文件已失效。")]))
        }
        let expected = (expectedSha256?.isEmpty == false ? expectedSha256! : entry.artifact.sha256)
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        if !expected.isEmpty {
            let digest = SHA256.hash(data: entry.buffer)
            let actual = digest.map { String(format: "%02x", $0) }.joined()
            if actual != expected {
                return .failure(NSError(domain: "DeskPeerCore", code: 422, userInfo: [NSLocalizedDescriptionKey: CoreL10n.t("产物校验失败（SHA-256 不匹配）。")]))
            }
        }
        return .success(
            AgentDownloadedArtifact(
                id: artifactId,
                artifact: entry.artifact,
                attachment: entry.attachment,
                data: entry.buffer
            )
        )
    }
}

public enum AgentTranscriptFormatter {
    public static func markdown(from state: AgentSessionState) -> String {
        var lines: [String] = ["# DeskPeer AI Agent Transcript", ""]
        let agentName = (state.selectedAgent?.name.isEmpty == false) ? state.selectedAgent!.name : state.selectedAgentId
        if !agentName.isEmpty { lines.append("- **Agent**: \(agentName)") }
        if !state.selectedCwd.isEmpty { lines.append("- **Workspace**: `\(state.selectedCwd)`") }
        if !state.conversationId.isEmpty { lines.append("- **Conversation**: `\(state.conversationId)`") }
        lines.append("")
        for msg in state.messages {
            switch msg.role {
            case .user:
                lines.append("## User")
                lines.append("")
                lines.append(msg.text.trimmingCharacters(in: .whitespacesAndNewlines))
                lines.append("")
            case .assistant:
                let title = msg.agentName.isEmpty ? (agentName.isEmpty ? "Assistant" : agentName) : msg.agentName
                lines.append("## \(title)")
                lines.append("")
                if !msg.thinking.isEmpty {
                    lines.append("<details><summary>Thinking</summary>")
                    lines.append("")
                    lines.append(msg.thinking.trimmingCharacters(in: .whitespacesAndNewlines))
                    lines.append("")
                    lines.append("</details>")
                    lines.append("")
                }
                if !msg.text.isEmpty {
                    lines.append(msg.text.trimmingCharacters(in: .whitespacesAndNewlines))
                    lines.append("")
                }
                if !msg.tools.isEmpty {
                    lines.append("### Tools")
                    for tool in msg.tools {
                        let summary = tool.summary.isEmpty ? "" : ": \(tool.summary)"
                        lines.append("- **\(tool.name)**\(summary) (\(tool.status.rawValue))")
                    }
                    lines.append("")
                }
                if let err = msg.error, !err.isEmpty {
                    lines.append("> Error: \(err)")
                    lines.append("")
                }
            case .system:
                break
            }
        }
        return lines.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

public enum AgentToolActivityHelper {
    public static func visibleTools(_ tools: [AgentToolItem]) -> [AgentToolItem] {
        tools.filter { tool in
            let n = tool.name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            return n != "update_focus" && n != "update_steps"
        }
    }

    public static func classify(_ name: String) -> String {
        switch name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "create", "edit", "edit_file", "write", "write_file", "write_to_file",
             "replace_file_content", "multi_replace_file_content",
             "multiedit", "notebookedit", "file_change", "filechange",
             "apply_patch", "patch", "str_replace_editor", "str_replace",
             "create_file", "delete_file", "save_file", "update_file", "modify_file":
            return "edit"
        case "bash", "shell", "run_command", "exec", "execute",
             "command_execution", "commandexecution", "exec_command", "shell_command",
             "local_shell", "local_shell_call", "run_shell_command", "execute_command",
             "terminal", "write_stdin", "command", "cmd":
            return "run"
        case "read", "read_file", "view_file", "view_file_outline", "view_code_item",
             "open_file", "view_image", "imageview", "cat", "get_file":
            return "read"
        case "grep", "grep_search", "search", "find_by_name", "glob", "list_dir",
             "ls", "list_files", "listfiles", "web_search", "websearch", "web_search_call",
             "webfetch", "fetch", "search_web":
            return "search"
        default:
            return "other"
        }
    }

    public static func summarize(tools: [AgentToolItem], isStreaming: Bool) -> String {
        let visible = visibleTools(tools)
        guard !visible.isEmpty else { return "" }
        var running = 0
        var failed = 0
        var commandsRun = 0
        var editActions = 0
        var editedFilesSet = Set<String>()
        var unlabelledEdits = 0
        var activeTool: AgentToolItem? = nil
        for tc in visible {
            switch tc.status {
            case .running:
                running += 1
                activeTool = tc
            case .failed:
                failed += 1
            case .succeeded:
                break
            }
            switch classify(tc.name) {
            case "edit":
                editActions += 1
                let clean = cleanToolSummary(tc.summary)
                if clean.isEmpty {
                    unlabelledEdits += 1
                } else {
                    for part in splitMultiFileSummary(clean) {
                        var normPath = part.replacingOccurrences(of: "\\", with: "/")
                        while normPath.hasPrefix("./") {
                            normPath.removeFirst(2)
                        }
                        if !normPath.isEmpty {
                            editedFilesSet.insert(normPath.lowercased())
                        }
                    }
                }
            case "run":
                commandsRun += 1
            default:
                break
            }
        }
        let activeToolSummary: String = {
            guard let tc = activeTool else { return "" }
            let clean = cleanToolSummary(tc.summary)
            guard !clean.isEmpty else { return "" }
            return classify(tc.name) == "run" ? AgentLiveProgressHelper.unwrapShellCommand(clean) : clean
        }()
        let editedFiles = editedFilesSet.count + unlabelledEdits
        var parts: [String] = []
        if editedFiles == 1 {
            parts.append(CoreL10n.t("已编辑 1 个文件"))
        } else if editedFiles > 1 {
            parts.append(CoreL10n.f("已编辑 %ld 个文件", editedFiles))
        }
        if commandsRun == 1 {
            parts.append(CoreL10n.t("已运行 1 条命令"))
        } else if commandsRun > 1 {
            parts.append(CoreL10n.f("已运行 %ld 条命令", commandsRun))
        }
        let breakdown = parts.joined(separator: " · ")
        if running > 0 || isStreaming {
            let runningLabel = CoreL10n.t("运行中")
            if !breakdown.isEmpty && !activeToolSummary.isEmpty {
                return "\(runningLabel) · \(breakdown) · \(activeToolSummary)"
            }
            if !breakdown.isEmpty {
                return "\(runningLabel) · \(breakdown)"
            }
            if !activeToolSummary.isEmpty {
                return "\(runningLabel) · \(activeToolSummary)"
            }
            let actionsLabel = CoreL10n.f("%ld 项操作", visible.count)
            return "\(runningLabel) · \(actionsLabel)"
        }
        if failed > 0 {
            let base = CoreL10n.f("%ld 项操作（%ld 项失败）", visible.count, failed)
            return breakdown.isEmpty ? base : "\(base) · \(breakdown)"
        }
        if !breakdown.isEmpty {
            let other = visible.count - editActions - commandsRun
            if other > 0 {
                let doneLabel = CoreL10n.f("已完成 %ld 项操作", visible.count)
                return "\(doneLabel) · \(breakdown)"
            }
            return breakdown
        }
        return CoreL10n.f("已完成 %ld 项操作", visible.count)
    }

    public static func cleanToolSummary(_ raw: String) -> String {
        var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !s.isEmpty else { return "" }
        if s.count >= 2 && s.hasPrefix("\"") && s.hasSuffix("\"") && !s.hasSuffix("…\"") {
            s = String(s.dropFirst().dropLast())
                .replacingOccurrences(of: "\\\\", with: "\\")
                .replacingOccurrences(of: "\\\"", with: "\"")
        } else if s.hasPrefix("\"") && s.hasSuffix("…\"") {
            let inner = String(s.dropFirst().dropLast(2))
                .replacingOccurrences(of: "\\\\", with: "\\")
                .replacingOccurrences(of: "\\\"", with: "\"")
            s = inner + "…"
        } else if s.hasPrefix("\"") && s.contains("\\\\") {
            s = String(s.dropFirst())
                .replacingOccurrences(of: "\\\\", with: "\\")
                .replacingOccurrences(of: "\\\"", with: "\"")
        }
        s = s.replacingOccurrences(of: "\r", with: " ")
            .replacingOccurrences(of: "\n", with: " ")
        return s.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private static func splitMultiFileSummary(_ clean: String) -> [String] {
        guard clean.contains(", ") else { return [clean] }
        let items = clean.components(separatedBy: ", ")
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
        return items.isEmpty ? [clean] : items
    }
}
