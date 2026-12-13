import DeskPeerCore
import SwiftUI

struct N4AgentHistorySection: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore
    let onSelected: () -> Void

    @State private var scopeAllWorkspaces = false
    @State private var originFilter = ""

    private var st: AgentSessionState { agentStore.state }

    private var agentSessions: [AgentHistoryItem] {
        let aid = st.selectedAgentId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !aid.isEmpty else { return st.recentSessions }
        return st.recentSessions.filter { $0.agentId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == aid }
    }

    private var workspaceSessions: [AgentHistoryItem] {
        let cwd = st.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cwd.isEmpty else { return agentSessions }
        return agentSessions.filter { AgentPathHelper.isPath($0.cwd, withinRoot: cwd) }
    }

    private var scopedSessions: [AgentHistoryItem] {
        if !scopeAllWorkspaces && !st.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return workspaceSessions
        }
        return agentSessions
    }

    private var visibleSessions: [AgentHistoryItem] {
        guard !originFilter.isEmpty else { return scopedSessions }
        return scopedSessions.filter { $0.effectiveOrigin == originFilter }
    }

    var body: some View {
        let cliCount = scopedSessions.filter { $0.effectiveOrigin == "cli" }.count
        let clientCount = scopedSessions.filter { $0.effectiveOrigin == "client" }.count
        let showOriginFilter = st.selectedAgentId.lowercased() == "agy" || clientCount > 0

        VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            HStack {
                DeskPeerSectionLabel(text: L10n.t("最近会话"))
                Spacer()
                Button {
                    agentStore.newConversation()
                    onSelected()
                } label: {
                    Text(L10n.t("新对话"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.focusRing)
                }
                .buttonStyle(.plain)
                Button {
                    agentStore.requestHistory()
                } label: {
                    Text(L10n.t("刷新历史"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.focusRing)
                }
                .buttonStyle(.plain)
            }

            if !st.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                HStack(spacing: 6) {
                    scopePill(
                        label: L10n.f("当前工作区 (%ld)", workspaceSessions.count),
                        active: !scopeAllWorkspaces
                    ) { scopeAllWorkspaces = false }
                    scopePill(
                        label: L10n.f("全部工作区 (%ld)", agentSessions.count),
                        active: scopeAllWorkspaces
                    ) { scopeAllWorkspaces = true }
                }
            }

            if showOriginFilter {
                HStack(spacing: 6) {
                    scopePill(label: L10n.t("全部"), active: originFilter.isEmpty) { originFilter = "" }
                    scopePill(label: "CLI (\(cliCount))", active: originFilter == "cli") { originFilter = "cli" }
                    scopePill(label: L10n.f("客户端 (%ld)", clientCount), active: originFilter == "client") { originFilter = "client" }
                }
            }

            if visibleSessions.isEmpty {
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
                    Text(L10n.t("暂无历史会话"))
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.textMuted)
                    if !scopeAllWorkspaces && !st.selectedCwd.isEmpty && !agentSessions.isEmpty {
                        Button {
                            scopeAllWorkspaces = true
                        } label: {
                            Text(L10n.f("查看全部工作区 (%ld)", agentSessions.count))
                                .font(.system(size: N4TokensGen.textXs, weight: .bold))
                                .foregroundStyle(n4.textOnPrimary)
                                .padding(.horizontal, 12)
                                .padding(.vertical, 6)
                                .background(n4.primaryStart, in: Capsule())
                        }
                        .buttonStyle(.plain)
                    }
                }
            } else {
                ForEach(visibleSessions) { item in
                    historyRow(item)
                }
            }
        }
        .onChange(of: st.selectedAgentId) { _ in
            originFilter = ""
        }
    }

    private func scopePill(label: String, active: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label)
                .font(.system(size: N4TokensGen.textXs, weight: active ? .semibold : .medium))
                .foregroundStyle(active ? n4.textOnPrimary : n4.textSecondary)
                .lineLimit(1)
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(active ? n4.primaryStart : n4.grooveStart, in: Capsule())
        }
        .buttonStyle(.plain)
    }

    private func historyRow(_ item: AgentHistoryItem) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let isActive = (!st.conversationId.isEmpty && st.conversationId == item.conversationId)
        let unavailable: Bool = {
            let aid = item.agentId.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !aid.isEmpty, !st.agents.isEmpty else { return false }
            guard let agent = st.agents.first(where: { $0.id == aid }) else { return true }
            return !agent.isSelectable
        }()
        let origin = item.effectiveOrigin
        let badgeLabel: String = {
            switch origin {
            case "cli": return "CLI"
            case "client": return L10n.t("客户端")
            default: return "DeskPeer"
            }
        }()
        let badgeFG = origin == "client" ? n4.success : (origin == "cli" ? n4.focusRing : n4.textSecondary)
        let badgeBG = origin == "client" ? n4.successSoft : n4.grooveStart

        return Button {
            agentStore.openHistory(item)
            if !unavailable {
                onSelected()
            }
        } label: {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(item.title.isEmpty ? item.conversationId : item.title)
                        .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                        .foregroundStyle(n4.textPrimary)
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    if isActive {
                        Text(L10n.t("当前"))
                            .font(.system(size: N4TokensGen.textXs, weight: .bold))
                            .foregroundStyle(n4.success)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(n4.successSoft, in: Capsule())
                    }
                    Text(badgeLabel)
                        .font(.system(size: N4TokensGen.textXs, weight: .medium))
                        .foregroundStyle(badgeFG)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(badgeBG, in: Capsule())
                }
                Text("\(item.agentId) · \(item.cwd)")
                    .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                    .foregroundStyle(n4.textMuted)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            .padding(N4TokensGen.spaceS3)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(n4.raisedGradient, in: shape)
            .overlay(shape.stroke(isActive ? n4.focusRing : n4.divider, lineWidth: isActive ? 1.5 : 1))
            .opacity(unavailable ? 0.6 : 1.0)
        }
        .buttonStyle(.plain)
    }
}
