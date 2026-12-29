import DeskPeerCore
import PhotosUI
import SwiftUI

struct N4AgentTopBar: View {
    @Environment(\.n4Palette) private var n4
    let agentState: AgentSessionState
    let activeAgentTitle: String
    let hasWorkspace: Bool
    let onBackToWorkspaces: () -> Void
    let onSwitchMode: (AgentInteractionMode) -> Void
    let onNewConversation: () -> Void
    let onOpenTaskBoard: () -> Void
    let onOpenDiff: () -> Void
    let onOpenReview: () -> Void
    let onOpenHandoff: () -> Void
    var onOpenUpgradeSheet: (N4AgentUpgradeSheet) -> Void = { _ in }
    var onExportMarkdown: () -> Void = {}
    let onSelectApprovalPolicy: (String) -> Void
    let onEscalate: (SessionKind) -> Void
    let onDisconnect: () -> Void

    private let approvalPolicies = [
        AgentCockpitPolicy.approvalPolicyBalanced,
        AgentCockpitPolicy.approvalPolicySafeAuto,
        AgentCockpitPolicy.approvalPolicyStrict,
    ]

    private var headerTitle: String {
        let title = AgentProjectTreeBuilder.currentConversationTitle(state: agentState)
        return title.isEmpty ? activeAgentTitle : title
    }

    private var headerSubtitle: String {
        AgentProjectTreeBuilder.currentTopBarSubtitle(state: agentState)
    }

    var body: some View {
        let inPty = agentState.interactionMode == .pty
        // AGY mobile single-row conversation header: ← | Title | ⋮ | Terminal | + New Chat
        HStack(spacing: 4) {
            Button(action: onBackToWorkspaces) {
                Image(systemName: "arrow.backward")
                    .font(.system(size: 16, weight: .medium))
                    .foregroundStyle(n4.stageText)
                    .frame(width: 36, height: 36)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L10n.t("返回工作区"))

            Button(action: onBackToWorkspaces) {
                VStack(alignment: .leading, spacing: 1) {
                    Text(headerTitle)
                        .font(.system(size: N4TokensGen.textBase, weight: .semibold))
                        .foregroundStyle(n4.stageText)
                        .lineLimit(1)
                    if !headerSubtitle.isEmpty {
                        Text(headerSubtitle)
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.stageMuted)
                            .lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, 4)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            moreActionsMenu

            if agentState.canUsePty || inPty {
                Button {
                    onSwitchMode(inPty ? .chat : .pty)
                } label: {
                    Image(systemName: inPty ? "bubble.left" : "terminal")
                        .font(.system(size: 15, weight: .medium))
                        .foregroundStyle(inPty ? n4.stageAccent : n4.stageMuted)
                        .frame(width: 34, height: 34)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(!inPty && !hasWorkspace)
                .accessibilityLabel(L10n.t("切换终端模式"))
            }

            Button(action: onNewConversation) {
                Image(systemName: "square.and.pencil")
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(n4.stageMuted)
                    .frame(width: 34, height: 34)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L10n.t("新对话"))
        }
        .padding(.horizontal, N4TokensGen.spaceS2)
        .padding(.vertical, 8)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }

    private var moreActionsMenu: some View {
        Menu {
            if agentState.interactionMode == .chat && hasWorkspace {
                Button(action: onOpenDiff) {
                    Label(L10n.t("代码变更差异"), systemImage: "doc.text.magnifyingglass")
                }
                Button(action: onOpenTaskBoard) {
                    Label(L10n.t("后台任务看板"), systemImage: "rectangle.stack")
                }
                Section(L10n.t("多 Agent 协作")) {
                    Button(action: onOpenReview) {
                        Label(L10n.t("交叉代码审查"), systemImage: "eye.circle")
                    }
                    Button(action: onOpenHandoff) {
                        Label(L10n.t("交接给其他 Agent"), systemImage: "arrow.triangle.branch")
                    }
                    Button { onOpenUpgradeSheet(.arena) } label: {
                        Label(L10n.t("多 Agent 竞技场"), systemImage: "square.grid.2x2")
                    }
                }
                if agentState.canManageAgents {
                    Button { onOpenUpgradeSheet(.manage) } label: {
                        Label(L10n.t("管理远端 Agent"), systemImage: "slider.horizontal.3")
                    }
                }
                Button { onOpenUpgradeSheet(.context) } label: {
                    Label(L10n.t("工作区上下文"), systemImage: "info.circle")
                }
                Button(action: onExportMarkdown) {
                    Label(L10n.t("导出 Markdown"), systemImage: "doc.on.doc")
                }
            }
            Menu {
                ForEach(approvalPolicies, id: \.self) { pol in
                    Button {
                        onSelectApprovalPolicy(pol)
                    } label: {
                        if pol == agentState.approvalPolicy {
                            Label(AgentCockpitPolicy.localizedApprovalPolicyLabel(pol), systemImage: "checkmark")
                        } else {
                            Text(AgentCockpitPolicy.localizedApprovalPolicyLabel(pol))
                        }
                    }
                }
            } label: {
                Label(
                    AgentCockpitPolicy.localizedApprovalPolicyLabel(agentState.approvalPolicy),
                    systemImage: "shield.checkered"
                )
            }
            Section(L10n.t("无缝切换模式")) {
                Button { onEscalate(.desktop) } label: {
                    Label(L10n.t("切换到远程桌面"), systemImage: "desktopcomputer")
                }
                Button { onEscalate(.files) } label: {
                    Label(L10n.t("打开工作区文件"), systemImage: "folder")
                }
                Button { onEscalate(.shell) } label: {
                    Label(L10n.t("打开同目录终端"), systemImage: "terminal")
                }
            }
            Button(role: .destructive, action: onDisconnect) {
                Label(L10n.t("断开"), systemImage: "power")
            }
        } label: {
            Image(systemName: "ellipsis")
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(n4.stageMuted)
                .frame(width: 34, height: 34)
                .contentShape(Rectangle())
        }
        .accessibilityLabel(L10n.t("更多操作"))
    }
}

struct N4AgentChatComposer: View {
    @Environment(\.n4Palette) private var n4
    @Binding var promptText: String
    @Binding var photoItems: [PhotosPickerItem]
    let modes: [String]
    let selectedMode: String
    let agentState: AgentSessionState
    let pendingAttachments: [AgentAttachmentItem]
    let searchFilesResults: [AgentFileMatch]
    let isSearchingFiles: Bool
    let isCapturingSnapshot: Bool
    let isDictating: Bool
    let hasAgent: Bool
    let hasWorkspace: Bool
    let isRunning: Bool
    let canSendPrompt: Bool
    let hasReadyAttachments: Bool
    let onSelectMode: (String) -> Void
    let onOpenModelSheet: () -> Void
    let onOpenFileImporter: () -> Void
    let onBrowseHostFiles: (String?, Bool) -> Void
    let onAttachHostFile: (AgentHostEntry) -> Void
    let onRemoveAttachment: (String) -> Void
    let onSelectSlashSuggestion: (AgentSlashSuggestion) -> Void
    let onSelectAtFile: (AgentFileMatch) -> Void
    let onPeekHost: () -> Void
    let onToggleDictation: () -> Void
    let onSend: () -> Void
    let onCancel: () -> Void
    var onEnqueue: () -> Void = {}
    var onSteer: () -> Void = {}
    var onRemoveQueued: (Int) -> Void = { _ in }
    var onClearQueue: () -> Void = {}
    var onToggleWorktree: (Bool) -> Void = { _ in }
    @FocusState private var composerFocused: Bool

    var body: some View {
        let cardShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusLg, style: .continuous)
        let ready = hasAgent && hasWorkspace
        let canSend = (!promptText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || hasReadyAttachments) && canSendPrompt && !isRunning
        let placeholder = !hasAgent
            ? L10n.t("请先选择可用的远程 Agent")
            : (!hasWorkspace ? L10n.t("请先配置或选择允许的工作目录") : L10n.t("输入任务或问题，发送给远程 Agent…"))

        VStack(spacing: 6) {
            N4AgentSlashAtMenus(
                promptText: promptText,
                cliSlashCommands: agentState.selectedAgent?.slashCommands ?? [],
                fileMatches: searchFilesResults,
                isSearchingFiles: isSearchingFiles,
                onSelectSlash: onSelectSlashSuggestion,
                onSelectFileMatch: onSelectAtFile
            )

            N4AgentPendingAttachmentStrip(
                attachments: pendingAttachments,
                onRemove: onRemoveAttachment
            )

            N4AgentQueueAndSteerStrip(
                agentState: agentState,
                promptText: promptText,
                onEnqueue: onEnqueue,
                onSteer: onSteer,
                onRemoveQueued: onRemoveQueued,
                onClearQueue: onClearQueue
            )

            // Zero-clipping two-row composer card
            VStack(alignment: .leading, spacing: 8) {
                TextField(placeholder, text: $promptText, axis: .vertical)
                    .font(.system(size: N4TokensGen.textBase))
                    .foregroundStyle(n4.stageText)
                    .lineLimit(1...5)
                    .focused($composerFocused)
                    .disabled(!ready && !isRunning)
                    .frame(minHeight: 30, alignment: .leading)

                if hasAgent {
                    N4AgentComposerConfigRow(
                        agentState: agentState,
                        modes: modes,
                        selectedMode: selectedMode,
                        disabled: isRunning,
                        onOpenModelSheet: onOpenModelSheet,
                        onSelectMode: onSelectMode
                    )
                }

                Rectangle().fill(n4.stageBorder.opacity(0.45)).frame(height: 1)

                HStack(spacing: 4) {
                    compactAttachControls
                    N4AgentSlashTriggerButton(disabled: !ready || isRunning) {
                        promptText = "/"
                        composerFocused = true
                    }
                    N4AgentWorktreeToggleButton(
                        active: agentState.useWorktree,
                        disabled: !ready || isRunning
                    ) {
                        onToggleWorktree(!agentState.useWorktree)
                    }

                    Spacer(minLength: 4)

                    Button(action: onToggleDictation) {
                        Image(systemName: isDictating ? "mic.fill" : "mic")
                            .font(.system(size: 15, weight: .medium))
                            .foregroundStyle(isDictating ? n4.stageDanger : (ready ? n4.stageMuted : n4.stageMuted.opacity(0.45)))
                            .frame(width: 32, height: 32)
                            .background(
                                isDictating ? n4.stageDanger.opacity(0.18) : Color.clear,
                                in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                            )
                            .overlay(
                                RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                                    .strokeBorder(isDictating ? n4.stageDanger : Color.clear, lineWidth: 1)
                            )
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(!ready || isRunning)
                    .accessibilityLabel(L10n.t("语音输入"))

                    if isRunning {
                        Button(action: onCancel) {
                            Image(systemName: "stop.fill")
                                .font(.system(size: 12, weight: .bold))
                                .foregroundStyle(n4.stageAccentText)
                                .frame(width: 34, height: 34)
                                .background(n4.stageDanger, in: Circle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(L10n.t("停止"))
                    } else {
                        Button {
                            composerFocused = false
                            onSend()
                        } label: {
                            Image(systemName: "arrow.up")
                                .font(.system(size: 14, weight: .bold))
                                .foregroundStyle(canSend ? n4.stageAccentText : n4.stageMuted)
                                .frame(width: 34, height: 34)
                                .background(canSend ? n4.stageAccent : n4.stageRaised, in: Circle())
                        }
                        .buttonStyle(.plain)
                        .disabled(!canSend)
                        .accessibilityLabel(L10n.t("发送"))
                    }
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
            .background(n4.stageSurface, in: cardShape)
            .overlay(cardShape.strokeBorder(composerFocused ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .background(n4.stageBg)
    }

    private var compactAttachControls: some View {
        let enabled = hasWorkspace && !isRunning
        return HStack(spacing: 2) {
            PhotosPicker(
                selection: $photoItems,
                maxSelectionCount: AgentPolicy.maxAttachmentsPerRun,
                matching: .images
            ) {
                Image(systemName: "photo")
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(enabled ? n4.stageMuted : n4.stageMuted.opacity(0.45))
                    .frame(width: 30, height: 32)
            }
            .disabled(!enabled)
            .accessibilityLabel(L10n.t("相册图片 / 截图"))

            N4AgentAttachMenuButton(
                agentState: agentState,
                enabled: enabled,
                onOpenLocalFiles: onOpenFileImporter,
                onBrowseHostFiles: onBrowseHostFiles,
                onAttachHostFile: onAttachHostFile
            )

            if hasWorkspace && !isRunning {
                Button(action: onPeekHost) {
                    Group {
                        if isCapturingSnapshot {
                            ProgressView().tint(n4.stageAccent).controlSize(.mini)
                        } else {
                            Image(systemName: "camera.viewfinder")
                                .font(.system(size: 15, weight: .medium))
                                .foregroundStyle(n4.stageMuted)
                        }
                    }
                    .frame(width: 30, height: 32)
                }
                .buttonStyle(.plain)
                .disabled(isCapturingSnapshot)
                .accessibilityLabel(L10n.t("看一眼桌面"))
            }
        }
    }
}
