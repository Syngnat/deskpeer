import DeskPeerCore
import SwiftUI

struct N4AgentDiscoveredWorkspacesSection: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore
    let onSelected: () -> Void

    private var st: AgentSessionState { agentStore.state }

    private var visibleWorkspaces: [AgentDiscoveredWorkspace] {
        st.discoveredWorkspaces.filter { $0.allowed || st.canManageRoots }
    }

    var body: some View {
        if !visibleWorkspaces.isEmpty {
            VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
                DeskPeerSectionLabel(text: L10n.t("发现的本机工作区"))
                ForEach(visibleWorkspaces) { ws in
                    workspaceRow(ws)
                }
            }
        }
    }

    private func workspaceRow(_ ws: AgentDiscoveredWorkspace) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        let title = AgentPathHelper.lastComponent(of: ws.path)
        let isSelected = AgentPathHelper.pathsEqual(st.selectedCwd, ws.path)
        let isAdding = st.addingRootPath.map { AgentPathHelper.pathsEqual($0, ws.path) } ?? false

        return HStack(spacing: N4TokensGen.spaceS2) {
            Button {
                if ws.allowed {
                    agentStore.selectWorkspace(ws.path)
                    onSelected()
                }
            } label: {
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Image(systemName: ws.allowed ? "folder.fill" : "folder.badge.plus")
                            .font(.system(size: 13))
                            .foregroundStyle(ws.allowed ? n4.success : n4.warning)
                        Text(title.isEmpty ? ws.path : title)
                            .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                            .foregroundStyle(n4.textPrimary)
                            .lineLimit(1)
                        if ws.sessionCount > 0 {
                            Text(L10n.f("%ld 次会话", ws.sessionCount))
                                .font(.system(size: N4TokensGen.textXs))
                                .foregroundStyle(n4.textMuted)
                                .lineLimit(1)
                        }
                    }
                    Text(ws.path)
                        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                        .foregroundStyle(n4.textSecondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    if !ws.agentIds.isEmpty {
                        Text(ws.agentIds.joined(separator: " · "))
                            .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                            .foregroundStyle(n4.textMuted)
                            .lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(!ws.allowed)

            if ws.allowed {
                if isSelected {
                    Image(systemName: "checkmark.circle.fill")
                        .foregroundStyle(n4.success)
                } else {
                    Button {
                        agentStore.selectWorkspace(ws.path)
                        onSelected()
                    } label: {
                        Text(L10n.t("使用"))
                            .font(.system(size: N4TokensGen.textXs, weight: .bold))
                            .foregroundStyle(n4.focusRing)
                            .lineLimit(1)
                            .fixedSize()
                    }
                    .buttonStyle(.plain)
                }
            } else if st.canManageRoots {
                Button {
                    agentStore.addRoot(ws.path)
                } label: {
                    if isAdding {
                        ProgressView()
                            .controlSize(.small)
                            .tint(n4.textOnPrimary)
                            .padding(.horizontal, 10)
                            .frame(minHeight: 30)
                    } else {
                        Text(L10n.t("授权并使用"))
                            .font(.system(size: N4TokensGen.textXs, weight: .bold))
                            .foregroundStyle(n4.textOnPrimary)
                            .lineLimit(1)
                            .fixedSize()
                            .padding(.horizontal, 10)
                            .frame(minHeight: 30)
                    }
                }
                .background(n4.primaryStart, in: Capsule())
                .buttonStyle(.plain)
                .disabled(st.addingRootPath != nil)
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.stroke(isSelected ? n4.focusRing : n4.divider, lineWidth: 1))
    }
}

struct N4AgentAllowedWorkspaceSection: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore
    let onSelected: () -> Void

    private var st: AgentSessionState { agentStore.state }

    var body: some View {
        VStack(alignment: .leading, spacing: N4TokensGen.spaceS2) {
            DeskPeerSectionLabel(text: L10n.t("允许的工作目录"))
            if st.allowedRoots.isEmpty {
                Text(L10n.t("被控端尚未配置允许的工作目录。"))
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.textMuted)
            } else {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(st.allowedRoots, id: \.self) { root in
                            let active = AgentPathHelper.isPath(st.browsingDir, withinRoot: root)
                            Button {
                                agentStore.listDirs(cwd: root)
                            } label: {
                                let label = AgentPathHelper.lastComponent(of: root)
                                Text(label.isEmpty ? root : label)
                                    .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                                    .foregroundStyle(active ? n4.textOnPrimary : n4.textPrimary)
                                    .lineLimit(1)
                                    .fixedSize()
                                    .padding(.horizontal, 10)
                                    .padding(.vertical, 6)
                                    .background(active ? n4.primaryStart : n4.keycapStart, in: Capsule())
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }

                let activeBrowse = st.browsingDir.isEmpty
                    ? (st.selectedCwd.isEmpty ? (st.allowedRoots.first ?? "") : st.selectedCwd)
                    : st.browsingDir
                if !activeBrowse.isEmpty {
                    HStack(spacing: N4TokensGen.spaceS2) {
                        Text(activeBrowse)
                            .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                            .foregroundStyle(n4.textSecondary)
                            .lineLimit(2)
                            .truncationMode(.middle)
                        Spacer(minLength: 4)
                        if let parent = AgentPathHelper.parentPath(of: activeBrowse, withinRoots: st.allowedRoots) {
                            Button {
                                agentStore.listDirs(cwd: parent)
                            } label: {
                                Text(L10n.t("上一级"))
                                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                                    .foregroundStyle(n4.focusRing)
                                    .lineLimit(1)
                                    .fixedSize()
                            }
                            .buttonStyle(.plain)
                        }
                        Button {
                            agentStore.selectWorkspace(activeBrowse)
                            onSelected()
                        } label: {
                            Text(L10n.t("选择此目录"))
                                .font(.system(size: N4TokensGen.textXs, weight: .bold))
                                .foregroundStyle(n4.success)
                                .lineLimit(1)
                                .fixedSize()
                        }
                        .buttonStyle(.plain)
                    }
                    .padding(N4TokensGen.spaceS2)
                    .background(n4.grooveGradient, in: RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous))
                }

                if st.isLoadingDirs {
                    HStack(spacing: N4TokensGen.spaceS2) {
                        ProgressView().controlSize(.small).tint(n4.focusRing)
                        Text(L10n.t("正在读取目录…"))
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.textMuted)
                    }
                    .padding(.vertical, 4)
                } else if st.currentDirEntries.isEmpty {
                    Text(L10n.t("当前目录无子文件夹"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.textMuted)
                        .padding(.vertical, 4)
                } else {
                    ForEach(st.currentDirEntries) { entry in
                        dirEntryRow(entry)
                    }
                }
            }
        }
    }

    private func dirEntryRow(_ entry: AgentDirEntry) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return HStack(spacing: N4TokensGen.spaceS2) {
            Button {
                if entry.hasChildren {
                    agentStore.listDirs(cwd: entry.path)
                } else {
                    agentStore.selectWorkspace(entry.path)
                    onSelected()
                }
            } label: {
                HStack(spacing: N4TokensGen.spaceS2) {
                    Image(systemName: "folder.fill")
                        .font(.system(size: 13))
                        .foregroundStyle(n4.warning)
                    Text(entry.name)
                        .font(.system(size: N4TokensGen.textSm, design: .monospaced))
                        .foregroundStyle(n4.textPrimary)
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    if entry.hasChildren {
                        Image(systemName: "chevron.right")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(n4.textMuted)
                            .frame(minWidth: 44, minHeight: 44)
                    }
                }
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            Button {
                agentStore.selectWorkspace(entry.path)
                onSelected()
            } label: {
                Text(L10n.t("选择此目录"))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(n4.focusRing)
                    .lineLimit(1)
                    .fixedSize()
                    .frame(minHeight: 44)
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .background(n4.raisedGradient, in: shape)
        .overlay(shape.stroke(AgentPathHelper.pathsEqual(st.selectedCwd, entry.path) ? n4.focusRing : n4.divider, lineWidth: 1))
    }
}

struct N4AgentHistorySection: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore
    let onSelected: () -> Void

    private var st: AgentSessionState { agentStore.state }

    var body: some View {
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
            if st.recentSessions.isEmpty {
                Text(L10n.t("暂无历史会话"))
                    .font(.system(size: N4TokensGen.textSm))
                    .foregroundStyle(n4.textMuted)
            } else {
                ForEach(st.recentSessions) { item in
                    historyRow(item)
                }
            }
        }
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
        let sourceBadge: String? = {
            switch item.source.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
            case "native": return L10n.t("本机")
            case "deskpeer": return "DeskPeer"
            default: return nil
            }
        }()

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
                    if let badge = sourceBadge {
                        Text(badge)
                            .font(.system(size: N4TokensGen.textXs, weight: .medium))
                            .foregroundStyle(n4.textSecondary)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(n4.grooveStart, in: Capsule())
                    }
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
