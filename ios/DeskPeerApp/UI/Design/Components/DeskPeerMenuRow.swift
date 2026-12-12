import SwiftUI

/// Navigation row with optional icon, shortcut and badge. Active rows reuse
/// the thumb surface; hover only changes the background color.
struct DeskPeerMenuRow: View {
    @Environment(\.deskPeerThemeStyle) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var hovered = false

    let label: String
    var icon: String?
    var shortcut: String?
    var badge: String?
    var badgeTone: DeskPeerTone = .neutral
    var danger: Bool = false
    var active: Bool = false
    var disabled: Bool = false
    var showThumb: Bool = true
    let action: () -> Void

    private var foreground: Color {
        if disabled { return theme.colors.textMuted }
        if danger { return theme.colors.danger }
        return (active || hovered) ? theme.colors.textPrimary : theme.colors.textSecondary
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: theme.spacing.sm) {
                if let icon {
                    Image(systemName: icon)
                        .font(.system(size: 15, weight: .medium))
                        .foregroundStyle(foreground)
                        .frame(width: 20)
                }
                Text(label)
                    .deskPeerFont(theme.text[.label].weighted(500))
                    .foregroundStyle(foreground)
                    .lineLimit(1)
                Spacer(minLength: theme.spacing.xs)
                if let badge, !badge.isEmpty {
                    DeskPeerStatusPill(label: badge, tone: badgeTone, showDot: false)
                }
                if let shortcut, !shortcut.isEmpty {
                    Text(shortcut)
                        .deskPeerFont(theme.text[.mono])
                        .foregroundStyle(theme.colors.textMuted)
                        .lineLimit(1)
                }
            }
            .padding(.horizontal, theme.spacing.sm)
            .frame(minHeight: 36)
            .background {
                if active && showThumb {
                    DeskPeerSurface(role: .thumb, radius: theme.radii.sm) {
                        Color.clear
                    }
                } else if hovered && !disabled {
                    RoundedRectangle(cornerRadius: theme.radii.sm, style: .continuous)
                        .fill(theme.colors.surfaceHover)
                }
            }
            .contentShape(RoundedRectangle(cornerRadius: theme.radii.sm, style: .continuous))
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .opacity(disabled ? theme.recipes.disabledOpacity : 1)
        .onHover { inside in
            hovered = inside
        }
        .animation(DeskPeerMotion.feedback(reduced: reduceMotion), value: hovered)
        .accessibilityAddTraits(active ? .isSelected : [])
    }
}
