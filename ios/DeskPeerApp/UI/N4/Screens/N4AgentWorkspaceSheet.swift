import DeskPeerCore
import SwiftUI

struct N4AgentWorkspaceSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore

    private var st: AgentSessionState { agentStore.state }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS4) {
                    if let err = st.errorBanner, !err.isEmpty {
                        sheetErrorBanner(text: err)
                    }
                    if !st.catalogLoaded {
                        catalogLoadingState
                    } else {
                        N4AgentListSection(agentStore: agentStore)
                        N4AgentManualRootSection(agentStore: agentStore)
                        N4AgentDiscoveredWorkspacesSection(agentStore: agentStore) {
                            dismiss()
                        }
                        N4AgentAllowedWorkspaceSection(agentStore: agentStore) {
                            dismiss()
                        }
                        N4AgentHistorySection(agentStore: agentStore) {
                            dismiss()
                        }
                    }
                }
                .padding(N4TokensGen.spaceS4)
            }
            .background(n4.canvasBg.ignoresSafeArea())
            .navigationTitle(L10n.t("选择 Agent 与目录"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(n4.canvasBg, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        agentStore.requestCatalog(refresh: true)
                        agentStore.requestHistory()
                    } label: {
                        if st.isRefreshingCatalog {
                            ProgressView()
                                .controlSize(.small)
                                .tint(n4.focusRing)
                        } else {
                            HStack(spacing: 4) {
                                Image(systemName: "arrow.clockwise")
                                    .font(.system(size: 12, weight: .semibold))
                                Text(L10n.t("刷新"))
                                    .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                            }
                            .foregroundStyle(n4.focusRing)
                        }
                    }
                    .disabled(st.isRefreshingCatalog)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button {
                        dismiss()
                    } label: {
                        Text(L10n.t("关闭"))
                            .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                            .foregroundStyle(n4.textPrimary)
                    }
                }
            }
        }
        .preferredColorScheme(n4.dark ? .dark : .light)
        .tint(n4.focusRing)
    }

    private func sheetErrorBanner(text: String) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return HStack(spacing: N4TokensGen.spaceS2) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(n4.danger)
            Text(text)
                .font(.system(size: N4TokensGen.textXs, weight: .medium))
                .foregroundStyle(n4.textPrimary)
                .lineLimit(3)
            Spacer(minLength: 4)
            Button {
                agentStore.clearError()
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 11, weight: .bold))
                    .foregroundStyle(n4.textMuted)
                    .frame(width: 28, height: 28)
            }
            .buttonStyle(.plain)
        }
        .padding(N4TokensGen.spaceS3)
        .background(n4.dangerSoft, in: shape)
        .overlay(shape.strokeBorder(n4.danger.opacity(0.35), lineWidth: 1))
    }

    private var catalogLoadingState: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
            if st.errorBanner != nil {
                Text(L10n.t("未能加载远程 Agent 目录，请检查连接后重试。"))
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.textSecondary)
                Button {
                    agentStore.requestCatalog(refresh: true)
                } label: {
                    Text(L10n.t("重试"))
                        .font(.system(size: N4TokensGen.textSm, weight: .bold))
                        .foregroundStyle(n4.textOnPrimary)
                        .padding(.horizontal, N4TokensGen.spaceS4)
                        .frame(minHeight: 38)
                        .background(n4.primaryStart, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
                }
                .buttonStyle(.plain)
            } else {
                HStack(spacing: N4TokensGen.spaceS2) {
                    ProgressView().tint(n4.focusRing)
                    Text(L10n.t("正在获取远程 Agent 列表…"))
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.textSecondary)
                }
            }
        }
        .padding(N4TokensGen.spaceS4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.strokeBorder(n4.divider, lineWidth: 1))
    }
}

struct N4AgentListSection: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore

    private var st: AgentSessionState { agentStore.state }

    var body: some View {
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            DeskPeerSectionLabel(text: L10n.t("可用 Agent"))
            if st.agents.isEmpty {
                Text(L10n.t("未检测到可用的 AI Agent，请点击左上角刷新重试。"))
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.textMuted)
            } else {
                ForEach(st.agents) { agent in
                    agentRow(agent)
                }
            }
        }
    }

    private func agentRow(_ agent: AgentDescriptor) -> some View {
        let selected = (agent.id == st.selectedAgentId)
        let selectable = agent.isSelectable
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let statusLine: String = {
            if selectable {
                if agent.supportsStream && agent.supportsPty { return L10n.t("对话 + 终端") }
                if agent.supportsPty { return L10n.t("仅终端") }
                return L10n.t("仅对话")
            }
            let reason = agent.statusReason.trimmingCharacters(in: .whitespacesAndNewlines)
            if !reason.isEmpty { return reason }
            return agent.disabled ? L10n.t("已在电脑端禁用") : L10n.t("不可用")
        }()

        return Button {
            agentStore.selectAgent(agent.id)
            agentStore.requestHistory()
        } label: {
            HStack(spacing: N4TokensGen.spaceS2) {
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 6) {
                        Text(agent.name.isEmpty ? agent.id : agent.name)
                            .font(.system(size: N4TokensGen.textBase, weight: .semibold))
                            .foregroundStyle(n4.textPrimary)
                        if !agent.version.isEmpty {
                            Text(agent.version)
                                .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                                .foregroundStyle(n4.textMuted)
                                .lineLimit(1)
                        }
                        if !selectable {
                            Text(agent.disabled ? L10n.t("已禁用") : L10n.t("不可用"))
                                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                                .foregroundStyle(agent.disabled ? n4.warning : n4.danger)
                                .padding(.horizontal, 6)
                                .padding(.vertical, 2)
                                .background((agent.disabled ? n4.warningSoft : n4.dangerSoft), in: Capsule())
                        }
                    }
                    Text(statusLine)
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(selectable ? n4.textSecondary : (agent.disabled ? n4.warning : n4.danger))
                        .lineLimit(2)
                }
                Spacer(minLength: 4)
                if selected && selectable {
                    Image(systemName: "checkmark.circle.fill")
                        .foregroundStyle(n4.success)
                }
            }
            .padding(N4TokensGen.spaceS3)
            .background(n4.raisedGradient, in: shape)
            .overlay(shape.strokeBorder((selected && selectable) ? n4.focusRing : n4.divider, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .disabled(!selectable)
        .opacity(selectable ? 1.0 : 0.6)
    }
}
