import DeskPeerCore
import SwiftUI

struct N4AgentWorkspaceHubView: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var agentStore: SessionAgentStore
    let onOpenConversation: (AgentHistoryItem) -> Void
    let onNewChatInProject: (AgentProjectGroup) -> Void
    let onOpenDirBrowser: () -> Void
    let onBackToChat: () -> Void
    let onDisconnect: () -> Void

    @State private var searchOpen: Bool = false
    @State private var searchQuery: String = ""
    @State private var addRootOpen: Bool = false
    @State private var originFilter: String = ""
    @State private var archiveFilter: String = "active"
    @State private var hideEmptyWorkspaces: Bool = false
    @State private var expandedGroups: Set<String> = []

    private let defaultSessionsPerProject = 5

    private var st: AgentSessionState { agentStore.state }

    private var selectableAgents: [AgentDescriptor] {
        st.agents.filter(\.isSelectable)
    }

    private var agentLabel: String {
        if let agent = st.selectedAgent, !agent.name.isEmpty {
            return agent.name
        }
        if !st.selectedAgentId.isEmpty {
            return st.selectedAgentId
        }
        return "Agent CLI"
    }

    private var hasClientHistory: Bool {
        let aid = st.selectedAgentId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if aid == "agy" { return true }
        return st.recentSessions.contains { item in
            let itemAid = item.agentId.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            return (aid.isEmpty || itemAid == aid) && item.effectiveOrigin == "client"
        }
    }

    private var groups: [AgentProjectGroup] {
        AgentProjectTreeBuilder.build(
            state: st,
            originFilter: originFilter,
            query: searchQuery,
            archiveFilter: archiveFilter,
            hideEmptyWorkspaces: hideEmptyWorkspaces
        )
    }

    var body: some View {
        let nowSec = Int64(Date().timeIntervalSince1970)
        let hasActiveFilters = archiveFilter != "active" || hideEmptyWorkspaces || !originFilter.isEmpty || !searchQuery.isEmpty
        VStack(spacing: 0) {
            hubTopBar
            if searchOpen {
                hubSearchBar
            }
            ScrollView {
                LazyVStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    projectsHeaderRow
                    if st.canManageRoots && addRootOpen {
                        inlineAddRootCard
                    }
                    N4AgentStageArchiveFilterRow(
                        archiveFilter: archiveFilter,
                        hideEmptyWorkspaces: hideEmptyWorkspaces,
                        onSelect: { next in
                            archiveFilter = next
                            if next != "active" {
                                agentStore.requestHistory()
                            }
                        },
                        onToggleHideEmpty: { hideEmptyWorkspaces.toggle() }
                    )
                    if hasClientHistory {
                        originFilterRow
                    }
                    if groups.isEmpty {
                        N4AgentWorkspaceEmptyState(hasActiveFilters: hasActiveFilters) {
                            archiveFilter = "active"
                            hideEmptyWorkspaces = false
                            originFilter = ""
                            searchQuery = ""
                        }
                    } else {
                        ForEach(groups) { group in
                            projectSection(group, nowSec: nowSec)
                        }
                    }
                }
                .padding(.horizontal, N4TokensGen.spaceS3)
                .padding(.vertical, N4TokensGen.spaceS3)
            }
            .scrollDismissesKeyboard(.interactively)

            if !st.selectedCwd.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                returnToChatBar
            }
        }
        .background(n4.stageBg)
        .onChange(of: st.selectedAgentId) { _ in
            originFilter = ""
        }
    }

    private var hubTopBar: some View {
        HStack(spacing: 6) {
            Menu {
                ForEach(selectableAgents) { opt in
                    let selected = opt.id.caseInsensitiveCompare(st.selectedAgentId) == .orderedSame
                    Button {
                        agentStore.selectAgent(opt.id)
                        agentStore.requestHistory()
                    } label: {
                        let name = opt.name.isEmpty ? opt.id : opt.name
                        if selected {
                            Label(name, systemImage: "checkmark")
                        } else {
                            Text(name)
                        }
                    }
                }
            } label: {
                HStack(spacing: 6) {
                    Circle()
                        .fill(st.hasSelectableAgent ? n4.stageSuccess : n4.stageWarning)
                        .frame(width: 7, height: 7)
                    Text(agentLabel)
                        .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                        .foregroundStyle(n4.stageText)
                        .lineLimit(1)
                    Image(systemName: "chevron.down")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(n4.stageMuted)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 7)
                .background(n4.stageRaised, in: Capsule())
                .overlay(Capsule().stroke(n4.stageBorder, lineWidth: 1))
            }

            Spacer(minLength: 4)

            hubIconButton(
                systemName: searchOpen ? "xmark" : "magnifyingglass",
                tint: searchOpen ? n4.stageAccent : n4.stageMuted,
                label: L10n.t("搜索工作区或会话…")
            ) {
                searchOpen.toggle()
                if !searchOpen { searchQuery = "" }
            }

            hubIconButton(
                systemName: "arrow.clockwise",
                tint: n4.stageMuted,
                label: L10n.t("刷新")
            ) {
                agentStore.requestCatalog(refresh: true)
                agentStore.requestHistory()
            }

            hubIconButton(
                systemName: "power",
                tint: n4.stageDanger,
                label: L10n.t("断开"),
                action: onDisconnect
            )
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 10)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }

    private var hubSearchBar: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return HStack(spacing: 8) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 13))
                .foregroundStyle(n4.stageMuted)
            TextField(L10n.t("搜索工作区或会话…"), text: $searchQuery)
                .font(.system(size: N4TokensGen.textSm))
                .foregroundStyle(n4.stageText)
                .autocorrectionDisabled(true)
                .textInputAutocapitalization(.never)
            if !searchQuery.isEmpty {
                Button { searchQuery = "" } label: {
                    Image(systemName: "xmark.circle.fill")
                        .font(.system(size: 13))
                        .foregroundStyle(n4.stageMuted)
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 8)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }

    private var projectsHeaderRow: some View {
        HStack(spacing: 6) {
            Text(L10n.t("工作区"))
                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                .foregroundStyle(n4.stageMuted)
            Spacer(minLength: 4)
            if st.canManageRoots {
                hubIconButton(
                    systemName: "folder.badge.plus",
                    tint: addRootOpen ? n4.stageAccent : n4.stageMuted,
                    label: L10n.t("添加工作区目录")
                ) {
                    addRootOpen.toggle()
                }
            }
            hubIconButton(
                systemName: "folder",
                tint: n4.stageMuted,
                label: L10n.t("选择工作目录"),
                action: onOpenDirBrowser
            )
        }
    }

    private var inlineAddRootCard: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        return N4AgentManualRootSection(agentStore: agentStore)
            .padding(N4TokensGen.spaceS3)
            .background(n4.canvasBg, in: shape)
            .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
    }

    private var originFilterRow: some View {
        HStack(spacing: 6) {
            originPill(value: "", label: L10n.t("全部"))
            originPill(value: "cli", label: "CLI")
            originPill(value: "client", label: L10n.t("客户端"))
        }
    }

    private func originPill(value: String, label: String) -> some View {
        let active = originFilter.caseInsensitiveCompare(value) == .orderedSame
        return Button { originFilter = value } label: {
            Text(label)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(active ? n4.stageAccentText : n4.stageMuted)
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(active ? n4.stageAccent : n4.stageRaised, in: Capsule())
        }
        .buttonStyle(.plain)
    }

    private func projectSection(_ group: AgentProjectGroup, nowSec: Int64) -> some View {
        let expanded = expandedGroups.contains(group.path)
        let visible = (expanded || group.sessions.count <= defaultSessionsPerProject)
            ? group.sessions
            : Array(group.sessions.prefix(defaultSessionsPerProject))

        return VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 8) {
                Button {
                    onNewChatInProject(group)
                } label: {
                    HStack(spacing: 8) {
                        Image(systemName: group.allowed ? "folder" : "folder.badge.plus")
                            .font(.system(size: 14, weight: .medium))
                            .foregroundStyle(group.isCurrent ? n4.stageAccent : n4.stageMuted)
                        Text(group.name)
                            .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                            .foregroundStyle(group.isCurrent ? n4.stageText : n4.stageMuted)
                            .lineLimit(1)
                        Spacer(minLength: 4)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Button {
                    onNewChatInProject(group)
                } label: {
                    Image(systemName: "plus")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(n4.stageMuted)
                        .frame(width: 30, height: 30)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(L10n.t("在此工作区新建对话"))
            }
            .padding(.horizontal, 4)
            .padding(.vertical, 4)

            ForEach(visible) { item in
                let active = !st.conversationId.isEmpty && st.conversationId == item.conversationId
                let title = item.title.isEmpty ? item.conversationId : item.title
                let age = AgentProjectTreeBuilder.formatRelativeAge(unixSec: item.updatedAt, nowSec: nowSec)
                let rowShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                Button {
                    onOpenConversation(item)
                } label: {
                    HStack(spacing: 10) {
                        Text(title)
                            .font(.system(size: N4TokensGen.textBase, weight: active ? .semibold : .regular))
                            .foregroundStyle(n4.stageText)
                            .lineLimit(1)
                        Spacer(minLength: 4)
                        if item.archived {
                            Text(L10n.t("已归档"))
                                .font(.system(size: N4TokensGen.textXs, weight: .medium))
                                .foregroundStyle(n4.stageAccent)
                                .fixedSize()
                        }
                        if !age.isEmpty {
                            Text(age)
                                .font(.system(size: N4TokensGen.textXs))
                                .foregroundStyle(n4.stageMuted)
                                .fixedSize()
                        }
                    }
                    .padding(.leading, 26)
                    .padding(.trailing, 8)
                    .padding(.vertical, 9)
                    .background(active ? n4.stageRaised : Color.clear, in: rowShape)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }

            if group.sessions.count > defaultSessionsPerProject {
                Button {
                    if expanded {
                        expandedGroups.remove(group.path)
                    } else {
                        expandedGroups.insert(group.path)
                    }
                } label: {
                    Text(expanded ? L10n.t("收起") : L10n.t("展开更多"))
                        .font(.system(size: N4TokensGen.textXs, weight: .medium))
                        .foregroundStyle(n4.stageMuted)
                        .padding(.leading, 26)
                        .padding(.vertical, 4)
                }
                .buttonStyle(.plain)
            }
        }
    }

    private var returnToChatBar: some View {
        Button(action: onBackToChat) {
            HStack {
                Text(L10n.t("返回当前对话"))
                    .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                    .foregroundStyle(n4.stageAccent)
                Spacer()
                Image(systemName: "chevron.right")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(n4.stageAccent)
            }
            .padding(.horizontal, N4TokensGen.spaceS3)
            .padding(.vertical, 12)
            .background(n4.stageSurface)
            .overlay(alignment: .top) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
        }
        .buttonStyle(.plain)
    }

    private func hubIconButton(
        systemName: String,
        tint: Color,
        label: String,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            Image(systemName: systemName)
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(tint)
                .frame(width: 34, height: 34)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}
