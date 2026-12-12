import SwiftUI

extension DeskPeerThemeStyle {
    /// Single entry point used by the root view and the theme gallery.
    static func resolve(preset: String, dark: Bool, highContrast: Bool = false) -> DeskPeerThemeStyle {
        switch preset.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "n4":
            return .n4(dark: dark, highContrast: highContrast)
        case "minimal":
            return .minimal(dark: dark, highContrast: highContrast)
        default:
            return .twelveT(dark: dark, highContrast: highContrast)
        }
    }
}

enum DeskPeerThemeTokens {
    static func textStyles(
        title: CGFloat,
        titleWeight: Int,
        body: CGFloat,
        bodyWeight: Int,
        label: CGFloat,
        labelWeight: Int,
        caption: CGFloat,
        captionWeight: Int,
        mono: CGFloat,
        monoWeight: Int
    ) -> DeskPeerTextStyles {
        DeskPeerTextStyles(
            title: DeskPeerTextStyle(size: title, weight: titleWeight),
            body: DeskPeerTextStyle(size: body, weight: bodyWeight),
            label: DeskPeerTextStyle(size: label, weight: labelWeight),
            caption: DeskPeerTextStyle(size: caption, weight: captionWeight),
            mono: DeskPeerTextStyle(size: mono, weight: monoWeight)
        )
    }

    static func tones(colors: DeskPeerThemeColors) -> [DeskPeerTone: DeskPeerTonePalette] {
        [
            .neutral: DeskPeerTonePalette(
                foreground: colors.textSecondary,
                background: colors.surfaceAlt,
                border: colors.border,
                dot: colors.textMuted
            ),
            .success: DeskPeerTonePalette(
                foreground: colors.success,
                background: colors.successSoft,
                border: colors.success.opacity(0.28),
                dot: colors.success
            ),
            .warning: DeskPeerTonePalette(
                foreground: colors.warning,
                background: colors.warningSoft,
                border: colors.warning.opacity(0.30),
                dot: colors.warning
            ),
            .danger: DeskPeerTonePalette(
                foreground: colors.danger,
                background: colors.dangerSoft,
                border: colors.danger.opacity(0.32),
                dot: colors.danger
            ),
            .accent: DeskPeerTonePalette(
                foreground: colors.textPrimary,
                background: colors.accentSoft,
                border: colors.accentBorder,
                dot: colors.focusRing
            ),
        ]
    }

    static func flatSurface(
        fill: Color,
        border: Color,
        borderWidth: CGFloat,
        content: Color,
        hoverFill: Color
    ) -> DeskPeerSurfaceStyle {
        DeskPeerSurfaceStyle(
            fill: fill,
            border: border,
            borderWidth: borderWidth,
            content: content,
            hoverFill: hoverFill
        )
    }

    static func flatRole(
        dark: Bool,
        lightFill: Color,
        darkFill: Color,
        lightBorder: Color,
        darkBorder: Color,
        borderWidth: CGFloat,
        lightContent: Color,
        darkContent: Color,
        lightHoverFill: Color,
        darkHoverFill: Color
    ) -> DeskPeerSurfaceStyle {
        flatSurface(
            fill: dark ? darkFill : lightFill,
            border: dark ? darkBorder : lightBorder,
            borderWidth: borderWidth,
            content: dark ? darkContent : lightContent,
            hoverFill: dark ? darkHoverFill : lightHoverFill
        )
    }

    static func shadow(_ color: Color, radius: CGFloat, x: CGFloat = 0, y: CGFloat) -> DeskPeerShadow {
        DeskPeerShadow(color: color, radius: radius, x: x, y: y)
    }
}
