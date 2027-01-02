import DeskPeerCore
import SwiftUI

struct N4AgentArenaSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore

    @State private var selectedIds: Set<String> = []
    @State private var arenaPrompt = ""

    private var st: AgentSessionState { agentStore.state }
    private var selectable: [AgentDescriptor] { st.agents.filter(\.isSelectable) }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    Text(L10n.t("将同一任务并发派发给 2–4 个 AI Agent 在独立 Git Worktree 中实现，对比后一键应用。"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textMuted)
                    if let err = st.arenaError, !err.isEmpty {
                        Text(err)
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.danger)
                    }
                    agentSelectionSection
                    launchSection
                    arenaResultsSection
                    Divider().background(n4.divider)
                    worktreesSection
                }
                .padding(N4TokensGen.spaceS4)
            }
            .background(n4.canvasBg.ignoresSafeArea())
            .navigationTitle(L10n.t("多 Agent 竞技场与隔离工作树"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        agentStore.requestWorktrees()
                    } label: {
                        Image(systemName: "arrow.clockwise")
                            .foregroundStyle(n4.focusRing)
                    }
                    .disabled(st.isLoadingWorktrees)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.t("关闭")) { dismiss() }
                        .foregroundStyle(n4.textPrimary)
                }
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
        .onAppear {
            if selectedIds.isEmpty {
                selectedIds = Set(selectable.prefix(2).map(\.id))
            }
            agentStore.requestWorktrees()
        }
    }

    private var agentSelectionSection: some View {
        VStack(spacing: 6) {
            ForEach(selectable, id: \.id) { agent in
                let checked = selectedIds.contains(agent.id)
                let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                Button {
                    if checked {
                        selectedIds.remove(agent.id)
                    } else if selectedIds.count < 4 {
                        selectedIds.insert(agent.id)
                    }
                } label: {
                    HStack(spacing: 8) {
                        Image(systemName: checked ? "checkmark.circle.fill" : "circle")
                            .foregroundStyle(checked ? n4.focusRing : n4.textMuted)
                        Text(agent.name.isEmpty ? agent.id : agent.name)
                            .font(.system(size: N4TokensGen.textSm, weight: .medium))
                            .foregroundStyle(n4.textPrimary)
                        Spacer()
                    }
                    .padding(10)
                    .background(checked ? n4.grooveStart : n4.raisedStart, in: shape)
                    .overlay(shape.strokeBorder(checked ? n4.focusRing : n4.divider, lineWidth: 1))
                }
                .buttonStyle(.plain)
            }
        }
    }

    private var launchSection: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return VStack(spacing: 8) {
            TextField(L10n.t("输入要多 Agent 并发执行的任务…"), text: $arenaPrompt, axis: .vertical)
                .lineLimit(2...4)
                .textFieldStyle(.roundedBorder)
            Button {
                agentStore.launchArena(agentIds: Array(selectedIds), prompt: arenaPrompt)
            } label: {
                Text(L10n.t("并发启动竞技场"))
                    .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                    .foregroundStyle(n4.textOnPrimary)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 10)
                    .background(n4.primaryStart, in: shape)
            }
            .buttonStyle(.plain)
            .disabled(st.arenaRunning || selectedIds.count < 2 || arenaPrompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        }
    }

    @ViewBuilder
    private var arenaResultsSection: some View {
        if !st.arenaEntries.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                ForEach(st.arenaEntries) { entry in
                    HStack {
                        Text(entry.agentName.isEmpty ? entry.agentId : entry.agentName)
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                            .foregroundStyle(n4.textPrimary)
                        Spacer()
                        Text(entry.error.isEmpty ? (entry.status.isEmpty ? entry.branch : entry.status) : entry.error)
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(entry.error.isEmpty ? n4.success : n4.danger)
                    }
                }
            }
        }
    }

    private var worktreesSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(L10n.t("隔离工作树"))
                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                .foregroundStyle(n4.textPrimary)
            if st.worktrees.isEmpty {
                Text(L10n.t("暂无隔离工作树。"))
                    .font(.system(size: N4TokensGen.textXs))
                    .foregroundStyle(n4.textMuted)
            } else {
                ForEach(st.worktrees) { wt in
                    worktreeCard(wt)
                }
            }
        }
    }

    private func worktreeCard(_ wt: AgentWorktreeInfo) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(wt.branch.isEmpty ? wt.id : wt.branch)
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                    .foregroundStyle(n4.textPrimary)
                    .lineLimit(1)
                Spacer()
                Text("+\(wt.additions) -\(wt.deletions)")
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(n4.textMuted)
            }
            HStack(spacing: 8) {
                Button {
                    agentStore.applyWorktree(path: wt.path)
                } label: {
                    Text(L10n.t("应用"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.textOnPrimary)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .background(n4.primaryStart, in: Capsule())
                }
                .buttonStyle(.plain)
                .disabled(st.worktreeActionBusy)

                Button {
                    agentStore.removeWorktree(path: wt.path)
                } label: {
                    Text(L10n.t("移除"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.danger)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .background(n4.dangerSoft, in: Capsule())
                }
                .buttonStyle(.plain)
                .disabled(st.worktreeActionBusy)
            }
        }
        .padding(10)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.strokeBorder(n4.divider, lineWidth: 1))
    }
}
