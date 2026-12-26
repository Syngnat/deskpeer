import DeskPeerCore
import SwiftUI

enum N4AgentUpgradeSheet: String, Identifiable {
    case manage
    case arena
    case context

    var id: String { rawValue }
}

struct N4AgentQueueAndSteerStrip: View {
    @Environment(\.n4Palette) private var n4
    let agentState: AgentSessionState
    let promptText: String
    let onEnqueue: () -> Void
    let onSteer: () -> Void
    let onRemoveQueued: (Int) -> Void
    let onClearQueue: () -> Void
    let onToggleWorktree: (Bool) -> Void

    var body: some View {
        let trimmed = promptText.trimmingCharacters(in: .whitespacesAndNewlines)
        VStack(alignment: .leading, spacing: 5) {
            if !agentState.pendingSteerPrompt.isEmpty {
                Text(L10n.t("正在打断并转向下一轮…") + " " + agentState.pendingSteerPrompt)
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageWarning)
                    .lineLimit(1)
            }
            if !agentState.queuedPrompts.isEmpty {
                queuedBox
            }
            HStack(spacing: 6) {
                Button {
                    onToggleWorktree(!agentState.useWorktree)
                } label: {
                    Text(agentState.useWorktree ? L10n.t("隔离分支已开") : L10n.t("隔离分支"))
                        .font(.system(size: N4TokensGen.textXs, weight: .medium))
                        .foregroundStyle(agentState.useWorktree ? n4.stageAccentText : n4.stageMuted)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(agentState.useWorktree ? n4.stageAccent : n4.stageSurface, in: Capsule())
                }
                .buttonStyle(.plain)

                if agentState.isRunning && !trimmed.isEmpty {
                    Button(action: onEnqueue) {
                        Text(L10n.t("加入队列"))
                            .font(.system(size: N4TokensGen.textXs, weight: .medium))
                            .foregroundStyle(n4.stageText)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 4)
                            .background(n4.stageRaised, in: Capsule())
                    }
                    .buttonStyle(.plain)

                    Button(action: onSteer) {
                        Text(L10n.t("立即转向"))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.stageWarning)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 4)
                            .background(n4.stageWarning.opacity(0.16), in: Capsule())
                    }
                    .buttonStyle(.plain)
                }
                Spacer(minLength: 0)
            }
        }
    }

    private var queuedBox: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(L10n.f("待发队列 (%ld)", agentState.queuedPrompts.count))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.stageMuted)
                Spacer()
                Button(L10n.t("清空"), action: onClearQueue)
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.stageAccent)
                    .buttonStyle(.plain)
            }
            ForEach(Array(agentState.queuedPrompts.enumerated()), id: \.offset) { idx, item in
                HStack(spacing: 6) {
                    Text("\(idx + 1). \(item)")
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.stageText)
                        .lineLimit(1)
                    Spacer()
                    Button {
                        onRemoveQueued(idx)
                    } label: {
                        Image(systemName: "xmark")
                            .font(.system(size: 10, weight: .bold))
                            .foregroundStyle(n4.stageMuted)
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
        .background(n4.stageSurface, in: shape)
        .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
    }
}

struct N4AgentGitActionsPanel: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore

    @State private var commitMessage = ""
    @State private var branchName = ""

    private var st: AgentSessionState { agentStore.state }

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let stagedCount = st.gitStatus?.stagedFiles.count ?? 0
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text(L10n.t("Git 提交与分支") + " · " + L10n.f("%ld 已暂存", stagedCount))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.textPrimary)
                Spacer()
                Button(L10n.t("全部暂存")) {
                    agentStore.stageGitFile(path: "", staged: true)
                }
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.focusRing)
                .disabled(st.gitActionBusy)
                Button(L10n.t("全部取消暂存")) {
                    agentStore.stageGitFile(path: "", staged: false)
                }
                .font(.system(size: N4TokensGen.textXs))
                .foregroundStyle(n4.textSecondary)
                .disabled(st.gitActionBusy)
            }
            if !st.gitActionNotice.isEmpty {
                Text(st.gitActionNotice)
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.success)
            }
            HStack(spacing: 6) {
                TextField(L10n.t("输入 Git 提交说明…"), text: $commitMessage)
                    .textFieldStyle(.roundedBorder)
                Button(L10n.t("提交")) {
                    agentStore.commitGit(message: commitMessage)
                    commitMessage = ""
                }
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.textOnPrimary)
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(n4.primaryStart, in: Capsule())
                .disabled(st.gitActionBusy || commitMessage.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            HStack(spacing: 6) {
                TextField(L10n.t("输入分支名…"), text: $branchName)
                    .textFieldStyle(.roundedBorder)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                Button(L10n.t("切换")) {
                    agentStore.checkoutGitBranch(branchName, create: false)
                    branchName = ""
                }
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.focusRing)
                .disabled(st.gitActionBusy || branchName.trimmingCharacters(in: .whitespaces).isEmpty)
                Button(L10n.t("新建分支")) {
                    agentStore.checkoutGitBranch(branchName, create: true)
                    branchName = ""
                }
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.focusRing)
                .disabled(st.gitActionBusy || branchName.trimmingCharacters(in: .whitespaces).isEmpty)
            }
        }
        .padding(N4TokensGen.spaceS3)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.stroke(n4.divider, lineWidth: 1))
    }
}
