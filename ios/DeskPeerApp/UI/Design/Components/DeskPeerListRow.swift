import SwiftUI

/// Interactive list row for devices, files or settings groups. Selection uses
/// the theme's thumb surface; the row keeps its position when disabled.
struct DeskPeerListRow: View {
    @Environment(\.deskPeerThemeStyle) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var hovered = false

    var icon: String?
    var title: String
    var subtitle: String?
    var status: String?
    var statusTone: DeskPeerTone = .neutral
    var trailingIcon: String?
    var selected: Bool = false
    var disabled: Bool = false
    var action: (() -> Void)?

    private var recipe: DeskPeerRowRecipe {
        theme.recipes.row
    }

    private var state: DeskPeerSurfaceState {
        var state: DeskPeerSurfaceState = []
        if hovered && !disabled && action != nil { state.insert(.hovered) }
        if selected { state.insert(.selected) }
        return state
    }

    var body: some View {
        Group {
            if let action {
                Button(action: action) {
                    rowContent
                }
                .buttonStyle(.plain)
            } else {
                rowContent
            }
        }
        .disabled(disabled)
        .opacity(disabled ? theme.recipes.disabledOpacity : 1)
        .onHover { inside in
            hovered = inside
        }
        .animation(DeskPeerMotion.feedback(reduced: reduceMotion), value: hovered)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private var rowContent: some View {
        DeskPeerSurface(role: .listRow, radius: recipe.radius, state: state) {
            HStack(spacing: recipe.gap) {
                if let icon {
                    Image(systemName: icon)
                        .font(.system(size: recipe.iconSize, weight: .medium))
                        .foregroundStyle(selected ? theme.surface(.thumb).content : theme.colors.textSecondary)
                        .frame(width: recipe.iconBox, height: recipe.iconBox)
                        .background {
                            DeskPeerSurface(role: .keycap, radius: theme.radii.sm) {
                                Color.clear
                            }
                        }
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                        .deskPeerFont(theme.text[.body].weighted(600))
                        .foregroundStyle(theme.colors.textPrimary)
                        .lineLimit(1)
                    if let subtitle, !subtitle.isEmpty {
                        Text(subtitle)
                            .deskPeerFont(theme.text[.caption])
                            .foregroundStyle(theme.colors.textMuted)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: theme.spacing.xs)
                if let status, !status.isEmpty {
                    DeskPeerStatusPill(label: status, tone: statusTone)
                }
                if let trailingIcon {
                    Image(systemName: trailingIcon)
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(theme.colors.textMuted)
                }
            }
            .padding(.vertical, recipe.paddingV)
            .padding(.horizontal, recipe.paddingH)
            .contentShape(RoundedRectangle(cornerRadius: recipe.radius, style: .continuous))
        }
    }
}
