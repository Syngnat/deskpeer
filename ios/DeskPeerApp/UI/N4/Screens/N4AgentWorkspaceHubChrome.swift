import DeskPeerCore
import SwiftUI

struct N4AgentWorkspaceHubTopBar: View {
    @Environment(\.n4Palette) private var n4
    let selectableAgents: [AgentDescriptor]
    let selectedAgentId: String
    let hasSelectableAgent: Bool
    let agentLabel: String
    let searchOpen: Bool
    let onSelectAgent: (String) -> Void
    let onToggleSearch: () -> Void
    let onRefresh: () -> Void
    let onDisconnect: () -> Void

    var body: some View {
        HStack(spacing: 6) {
            Menu {
                ForEach(selectableAgents) { opt in
                    let selected = opt.id.caseInsensitiveCompare(selectedAgentId) == .orderedSame
                    Button {
                        onSelectAgent(opt.id)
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
                        .fill(hasSelectableAgent ? n4.stageSuccess : n4.stageWarning)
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
                .overlay(Capsule().strokeBorder(n4.stageBorder, lineWidth: 1))
            }

            Spacer(minLength: 4)

            N4AgentWorkspaceHubIconButton(
                systemName: searchOpen ? "xmark" : "magnifyingglass",
                tint: searchOpen ? n4.stageAccent : n4.stageMuted,
                label: L10n.t("搜索工作区或会话…"),
                action: onToggleSearch
            )

            N4AgentWorkspaceHubIconButton(
                systemName: "arrow.clockwise",
                tint: n4.stageMuted,
                label: L10n.t("刷新"),
                action: onRefresh
            )

            N4AgentWorkspaceHubIconButton(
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
}

struct N4AgentWorkspaceHubSearchBar: View {
    @Environment(\.n4Palette) private var n4
    @Binding var searchQuery: String

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        HStack(spacing: 8) {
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
        .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 8)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }
}

struct N4AgentWorkspaceOriginFilterRow: View {
    @Environment(\.n4Palette) private var n4
    @Binding var originFilter: String

    var body: some View {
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
}

struct N4AgentWorkspaceReturnBar: View {
    @Environment(\.n4Palette) private var n4
    let onBackToChat: () -> Void

    var body: some View {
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
}

struct N4AgentWorkspaceHubIconButton: View {
    let systemName: String
    let tint: Color
    let label: String
    let action: () -> Void

    var body: some View {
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
