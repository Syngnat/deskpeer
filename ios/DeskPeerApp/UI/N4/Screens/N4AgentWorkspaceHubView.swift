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
    @State private var hideEmptyWorkspaces: Bool = true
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
        return "AI Agent"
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
            N4AgentWorkspaceHubTopBar(
                selectableAgents: selectableAgents,
                selectedAgentId: st.selectedAgentId,
                hasSelectableAgent: st.hasSelectableAgent,
                agentLabel: agentLabel,
                searchOpen: searchOpen,
                onSelectAgent: { id in
                    agentStore.selectAgent(id)
                    agentStore.requestHistory()
                },
                onToggleSearch: {
                    searchOpen.toggle()
                    if !searchOpen { searchQuery = "" }
                },
                onRefresh: {
                    agentStore.requestCatalog(refresh: true)
                    agentStore.requestHistory()
                },
                onDisconnect: onDisconnect
            )
            if searchOpen {
                N4AgentWorkspaceHubSearchBar(searchQuery: $searchQuery)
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
                        N4AgentWorkspaceOriginFilterRow(originFilter: $originFilter)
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
                N4AgentWorkspaceReturnBar(onBackToChat: onBackToChat)
            }
        }
        .background(n4.stageBg)
        .onChange(of: st.selectedAgentId) { _ in
            originFilter = ""
        }
    }

    private var projectsHeaderRow: some View {
        HStack(spacing: 6) {
            Text(L10n.t("工作区"))
                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                .foregroundStyle(n4.stageMuted)
            Spacer(minLength: 4)
            if st.canManageRoots {
                N4AgentWorkspaceHubIconButton(
                    systemName: "folder.badge.plus",
                    tint: addRootOpen ? n4.stageAccent : n4.stageMuted,
                    label: L10n.t("添加工作区目录")
                ) {
                    addRootOpen.toggle()
                }
            }
            N4AgentWorkspaceHubIconButton(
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
            .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
    }

    private func projectSection(_ group: AgentProjectGroup, nowSec: Int64) -> some View {
        let expanded = expandedGroups.contains(group.path)
        let visible = (expanded || group.sessions.count <= defaultSessionsPerProject)
            ? group.sessions
            : Array(group.sessions.prefix(defaultSessionsPerProject))
        let groupHasActiveTask = AgentBackgroundStatusHelper.hasActiveTask(
            inWorkspace: group.path,
            agentId: st.selectedAgentId,
            in: st
        )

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
                        if groupHasActiveTask {
                            Circle()
                                .fill(n4.stageAccent)
                                .frame(width: 7, height: 7)
                        }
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
                let title = AgentTitleSanitizer.displayTitle(item.title, conversationId: item.conversationId)
                let liveBadge = AgentBackgroundStatusHelper.badge(
                    forConversationId: item.conversationId,
                    agentId: item.agentId,
                    in: st
                )
                let age = AgentProjectTreeBuilder.formatRelativeAge(unixSec: item.updatedAt, nowSec: nowSec)
                let rowShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                Button {
                    onOpenConversation(item)
                } label: {
                    HStack(spacing: 8) {
                        Text(title)
                            .font(.system(size: N4TokensGen.textBase, weight: active ? .semibold : .regular))
                            .foregroundStyle(n4.stageText)
                            .lineLimit(1)
                        Spacer(minLength: 4)
                        if let liveBadge {
                            N4AgentConversationLiveBadgePill(badge: liveBadge)
                        }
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
}
