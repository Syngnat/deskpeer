import SwiftUI

/// Compact semantic status badge. Tone drives foreground, fill, border and dot;
/// legacy wrappers may override individual colors while keeping the layout.
struct DeskPeerStatusPill: View {
    @Environment(\.deskPeerThemeStyle) private var theme

    let label: String
    var tone: DeskPeerTone = .neutral
    var showDot: Bool = true
    /// One-color status pill: fill, border and dot derive from this tint using
    /// the theme's pill opacities.
    var tint: Color?
    var foreground: Color?
    var background: Color?
    var borderColor: Color?
    var dotColor: Color?
    var spacing: CGFloat?
    var fontWeight: Int?
    var fixedSize: Bool?

    private var palette: DeskPeerTonePalette {
        theme.tone(tone)
    }

    private var recipe: DeskPeerPillRecipe {
        theme.recipes.pill
    }

    private var textStyle: DeskPeerTextStyle {
        guard let fontWeight else {
            return theme.text[recipe.textRole].weighted(recipe.fontWeight)
        }
        return theme.text[recipe.textRole].weighted(fontWeight)
    }

    private var resolvedForeground: Color {
        foreground ?? tint ?? palette.foreground
    }

    private var resolvedBackground: Color {
        if let background { return background }
        if let tint, let opacity = recipe.tintedBackgroundOpacity {
            return tint.opacity(opacity)
        }
        return palette.background
    }

    private var resolvedBorder: Color {
        if let borderColor { return borderColor }
        if let tint, let opacity = recipe.tintedBorderOpacity {
            return tint.opacity(opacity)
        }
        if let opacity = recipe.borderForegroundOpacity {
            return resolvedForeground.opacity(opacity)
        }
        return palette.border
    }

    private var resolvedDot: Color {
        dotColor ?? tint ?? palette.dot
    }

    private var resolvedSpacing: CGFloat {
        spacing ?? recipe.spacing ?? (theme.spacing.xs + 1)
    }

    private var resolvedFixedSize: Bool {
        fixedSize ?? recipe.fixedSize
    }

    var body: some View {
        HStack(spacing: showDot ? resolvedSpacing : 0) {
            if showDot {
                Circle()
                    .fill(resolvedDot)
                    .frame(width: recipe.dotSize, height: recipe.dotSize)
            }
            Text(label)
                .deskPeerFont(textStyle)
                .foregroundStyle(resolvedForeground)
                .lineLimit(1)
        }
        .padding(.horizontal, recipe.paddingX)
        .padding(.vertical, recipe.paddingY)
        .background(resolvedBackground, in: Capsule())
        .overlay(Capsule().stroke(resolvedBorder, lineWidth: 1))
        .fixedSize(horizontal: resolvedFixedSize, vertical: false)
    }
}
