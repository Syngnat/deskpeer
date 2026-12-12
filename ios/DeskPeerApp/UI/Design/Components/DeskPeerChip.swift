import SwiftUI

enum DeskPeerChipStyle: Sendable {
    /// Soft accent fill for the selected state.
    case soft
    /// Solid accent fill for the selected state.
    case filled
}

/// Standalone selectable chip sharing the button's interaction physics. The
/// theme's chip recipe owns geometry and selected/unselected semantic colors.
struct DeskPeerChip: View {
    @Environment(\.deskPeerThemeStyle) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    let label: String
    var selected: Bool = false
    var style: DeskPeerChipStyle = .soft
    var fullWidth: Bool = true
    var disabled: Bool = false
    let action: () -> Void

    private var recipe: DeskPeerChipRecipe? {
        theme.recipes.chip
    }

    private var selectedForegroundRole: DeskPeerForegroundRole {
        guard let recipe else { return .textPrimary }
        return style == .filled ? recipe.filledSelectedForeground : recipe.selectedForeground
    }

    private var selectedFillRole: DeskPeerForegroundRole {
        guard let recipe else { return .accentSoft }
        return style == .filled ? recipe.filledSelectedFill : recipe.selectedFill
    }

    private var selectedBorderRole: DeskPeerForegroundRole {
        guard let recipe else { return .accentBorder }
        return style == .filled ? recipe.filledSelectedBorder : recipe.selectedBorder
    }

    private var foreground: Color {
        guard let recipe else { return theme.colors.textPrimary }
        return theme.foreground(selected ? selectedForegroundRole : recipe.unselectedForeground)
    }

    private var surfaceStyle: DeskPeerSurfaceStyle? {
        guard let recipe else { return nil }
        return DeskPeerSurfaceStyle(
            fill: theme.foreground(selected ? selectedFillRole : recipe.unselectedFill),
            border: theme.foreground(selected ? selectedBorderRole : recipe.unselectedBorder),
            borderWidth: 1,
            content: theme.colors.textPrimary
        )
    }

    private var selectionFeedback: Animation? {
        guard let recipe, recipe.selectionSpring != nil || recipe.selectionReducedTime != nil else {
            return nil
        }
        return DeskPeerMotion.feedback(reduced: reduceMotion)
    }

    private func performAction() {
        guard let recipe else {
            action()
            return
        }
        if reduceMotion, let reducedTime = recipe.selectionReducedTime {
            withAnimation(.easeOut(duration: reducedTime)) { action() }
        } else if let spring = recipe.selectionSpring {
            withAnimation(DeskPeerMotion.spring(spring)) { action() }
        } else {
            action()
        }
    }

    var body: some View {
        Group {
            if let recipe {
                DeskPeerButton(
                    label: label,
                    variant: .secondary,
                    disabled: disabled,
                    fullWidth: fullWidth,
                    height: recipe.height,
                    padding: recipe.paddingX,
                    radius: recipe.radius,
                    textStyleOverride: theme.text[recipe.textRole].weighted(recipe.fontWeight),
                    textMinimumScale: recipe.textMinimumScale,
                    foregroundOverride: foreground,
                    disabledForeground: foreground,
                    surfaceStyleOverride: surfaceStyle,
                    disabledOpacity: recipe.disabledOpacity,
                    isSelected: selected,
                    action: performAction
                )
            } else {
                DeskPeerButton(
                    label: label,
                    variant: .secondary,
                    disabled: disabled,
                    fullWidth: fullWidth,
                    isSelected: selected,
                    action: performAction
                )
            }
        }
        .animation(selectionFeedback, value: selected)
    }
}
