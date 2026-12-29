import DeskPeerCore
import SwiftUI

struct N4AgentArchiveFilterChip: View {
    @Environment(\.n4Palette) private var n4
    let label: String
    let active: Bool
    let stageStyle: Bool
    let action: () -> Void

    var body: some View {
        let foreground = active
            ? (stageStyle ? n4.stageAccentText : n4.textOnPrimary)
            : (stageStyle ? n4.stageMuted : n4.textSecondary)
        let background = active
            ? (stageStyle ? n4.stageAccent : n4.primaryStart)
            : (stageStyle ? n4.stageRaised : n4.grooveStart)
        let border = active
            ? (stageStyle ? n4.stageAccent : n4.primaryStart)
            : (stageStyle ? n4.stageBorder : n4.divider)
        Button(action: action) {
            Text(label)
                .font(.system(size: N4TokensGen.textXs, weight: active ? .semibold : .medium))
                .foregroundStyle(foreground)
                .lineLimit(1)
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(background, in: Capsule())
                .overlay(Capsule().strokeBorder(border, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(active ? .isSelected : [])
    }
}

struct N4AgentStageArchiveFilterRow: View {
    let archiveFilter: String
    let hideEmptyWorkspaces: Bool
    let onSelect: (String) -> Void
    let onToggleHideEmpty: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                chip(L10n.t("活跃"), value: "active")
                chip(L10n.t("已归档"), value: "archived")
                chip(L10n.t("全部"), value: "all")
            }
            N4AgentArchiveFilterChip(
                label: hideEmptyWorkspaces ? L10n.t("显示空工作区") : L10n.t("隐藏空工作区"),
                active: hideEmptyWorkspaces,
                stageStyle: true,
                action: onToggleHideEmpty
            )
        }
    }

    private func chip(_ label: String, value: String) -> some View {
        N4AgentArchiveFilterChip(
            label: label,
            active: archiveFilter.caseInsensitiveCompare(value) == .orderedSame,
            stageStyle: true,
            action: { onSelect(value) }
        )
    }
}

struct N4AgentHistoryArchiveFilterRow: View {
    let archiveFilter: String
    let activeCount: Int
    let archivedCount: Int
    let onSelect: (String) -> Void

    var body: some View {
        HStack(spacing: 6) {
            chip("\(L10n.t("活跃")) (\(activeCount))", value: "active")
            chip("\(L10n.t("已归档")) (\(archivedCount))", value: "archived")
            chip("\(L10n.t("全部")) (\(activeCount + archivedCount))", value: "all")
        }
    }

    private func chip(_ label: String, value: String) -> some View {
        N4AgentArchiveFilterChip(
            label: label,
            active: archiveFilter.caseInsensitiveCompare(value) == .orderedSame,
            stageStyle: false,
            action: { onSelect(value) }
        )
    }
}

struct N4AgentWorkspaceEmptyState: View {
    @Environment(\.n4Palette) private var n4
    let hasActiveFilters: Bool
    let onResetFilters: () -> Void

    private var message: String {
        if hasActiveFilters {
            return L10n.t("没有匹配的工作区")
        }
        return L10n.t("暂无可用工作区，点击右上角添加目录或刷新。")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(message)
                .font(.system(size: N4TokensGen.textSm))
                .foregroundStyle(n4.stageMuted)
            if hasActiveFilters {
                Button(action: onResetFilters) {
                    Text(L10n.t("重置筛选"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        .foregroundStyle(n4.stageAccent)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 7)
                        .background(n4.stageRaised, in: Capsule())
                        .overlay(Capsule().strokeBorder(n4.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.vertical, 24)
    }
}
