import SwiftUI

/// Kept as an immutable `final class` (8-byte reference) so `@Environment(\.deskPeerPalette)`
/// never embeds 35 `Color` values (~320 B) inline inside every SwiftUI `View` struct (L-169).
public final class DeskPeerPalette: Sendable {
    public let id: String
    public let dark: Bool
    public let bg: Color
    public let surface: Color
    public let surfaceAlt: Color
    public let surfaceHover: Color
    public let border: Color
    public let controlBorder: Color
    public let textPrimary: Color
    public let textSecondary: Color
    public let textMuted: Color
    public let accent: Color
    public let accentSoft: Color
    public let accentBorder: Color
    public let accentText: Color
    public let amethyst: Color
    public let amethystSoft: Color
    public let success: Color
    public let successSoft: Color
    public let warning: Color
    public let warningSoft: Color
    public let danger: Color
    public let dangerSoft: Color
    public let stageBlack: Color
    public let stageSurface: Color
    public let stageRaised: Color
    public let stageBorder: Color
    public let stageText: Color
    public let stageMuted: Color
    public let stageAccent: Color
    public let stageAccentText: Color
    public let stageDanger: Color
    public let stageDangerSoft: Color
    public let stageWarning: Color
    public let stageWarningSoft: Color
    public let stageSuccess: Color
    public let videoCanvasBg: Color

    public init(
        id: String,
        dark: Bool,
        bg: Color,
        surface: Color,
        surfaceAlt: Color,
        surfaceHover: Color,
        border: Color,
        controlBorder: Color,
        textPrimary: Color,
        textSecondary: Color,
        textMuted: Color,
        accent: Color,
        accentSoft: Color,
        accentBorder: Color,
        accentText: Color,
        amethyst: Color,
        amethystSoft: Color,
        success: Color,
        successSoft: Color,
        warning: Color,
        warningSoft: Color,
        danger: Color,
        dangerSoft: Color,
        stageBlack: Color,
        stageSurface: Color,
        stageRaised: Color,
        stageBorder: Color,
        stageText: Color,
        stageMuted: Color,
        stageAccent: Color,
        stageAccentText: Color,
        stageDanger: Color,
        stageDangerSoft: Color,
        stageWarning: Color,
        stageWarningSoft: Color,
        stageSuccess: Color,
        videoCanvasBg: Color
    ) {
        self.id = id
        self.dark = dark
        self.bg = bg
        self.surface = surface
        self.surfaceAlt = surfaceAlt
        self.surfaceHover = surfaceHover
        self.border = border
        self.controlBorder = controlBorder
        self.textPrimary = textPrimary
        self.textSecondary = textSecondary
        self.textMuted = textMuted
        self.accent = accent
        self.accentSoft = accentSoft
        self.accentBorder = accentBorder
        self.accentText = accentText
        self.amethyst = amethyst
        self.amethystSoft = amethystSoft
        self.success = success
        self.successSoft = successSoft
        self.warning = warning
        self.warningSoft = warningSoft
        self.danger = danger
        self.dangerSoft = dangerSoft
        self.stageBlack = stageBlack
        self.stageSurface = stageSurface
        self.stageRaised = stageRaised
        self.stageBorder = stageBorder
        self.stageText = stageText
        self.stageMuted = stageMuted
        self.stageAccent = stageAccent
        self.stageAccentText = stageAccentText
        self.stageDanger = stageDanger
        self.stageDangerSoft = stageDangerSoft
        self.stageWarning = stageWarning
        self.stageWarningSoft = stageWarningSoft
        self.stageSuccess = stageSuccess
        self.videoCanvasBg = videoCanvasBg
    }

    public var stageBg: Color { stageBlack }

    public static let obsidian12T = DeskPeerPalette(
        id: "12t",
        dark: true,
        bg: Color(hex: 0x141117),
        surface: Color(hex: 0x1D1821),
        surfaceAlt: Color(hex: 0x241E29),
        surfaceHover: Color(hex: 0x2C2533),
        border: Color(hex: 0x322938),
        controlBorder: Color(hex: 0x7E6F8E),
        textPrimary: Color(hex: 0xF6EFFA),
        textSecondary: Color(hex: 0xA498B0),
        textMuted: Color(hex: 0x8C7FA0),
        accent: Color(hex: 0xF0A66D),
        accentSoft: Color(hex: 0x2F211B),
        accentBorder: Color(hex: 0x6B4429),
        accentText: Color(hex: 0x141117),
        amethyst: Color(hex: 0xC06CFF),
        amethystSoft: Color(hex: 0x2B1B3B),
        success: Color(hex: 0x34D399),
        successSoft: Color(hex: 0x142E27),
        warning: Color(hex: 0xFBBF24),
        warningSoft: Color(hex: 0x352814),
        danger: Color(hex: 0xFB7185),
        dangerSoft: Color(hex: 0x381922),
        stageBlack: Color(hex: 0x0D0B10),
        stageSurface: Color(hex: 0x1D1821),
        stageRaised: Color(hex: 0x241E29),
        stageBorder: Color(hex: 0x322938),
        stageText: Color(hex: 0xF6EFFA),
        stageMuted: Color(hex: 0xA498B0),
        stageAccent: Color(hex: 0xF0A66D),
        stageAccentText: Color(hex: 0x141117),
        stageDanger: Color(hex: 0xFB7185),
        stageDangerSoft: Color(hex: 0x381922),
        stageWarning: Color(hex: 0xFBBF24),
        stageWarningSoft: Color(hex: 0x352814),
        stageSuccess: Color(hex: 0x34D399),
        videoCanvasBg: Color(hex: 0x0D0B10)
    )

    public static let paper12T = DeskPeerPalette(
        id: "12t",
        dark: false,
        bg: Color(hex: 0xF6F2F9),
        surface: Color(hex: 0xFFFFFF),
        surfaceAlt: Color(hex: 0xEDE6F3),
        surfaceHover: Color(hex: 0xE5DCF0),
        border: Color(hex: 0xDFD6E8),
        controlBorder: Color(hex: 0x7A6C88),
        textPrimary: Color(hex: 0x141117),
        textSecondary: Color(hex: 0x5A4E66),
        textMuted: Color(hex: 0x6E627C),
        accent: Color(hex: 0x4F46E5),
        accentSoft: Color(hex: 0xE7E8FF),
        accentBorder: Color(hex: 0xC2C5FA),
        accentText: Color(hex: 0xFFFFFF),
        amethyst: Color(hex: 0x7C3AED),
        amethystSoft: Color(hex: 0xF1E9FE),
        success: Color(hex: 0x047857),
        successSoft: Color(hex: 0xE1F5EE),
        warning: Color(hex: 0x8A5600),
        warningSoft: Color(hex: 0xF5E9D3),
        danger: Color(hex: 0xB4233C),
        dangerSoft: Color(hex: 0xFCE8EC),
        stageBlack: Color(hex: 0xF6F2F9),
        stageSurface: Color(hex: 0xFFFFFF),
        stageRaised: Color(hex: 0xEDE6F3),
        stageBorder: Color(hex: 0xD6CBE2),
        stageText: Color(hex: 0x141117),
        stageMuted: Color(hex: 0x5A4E66),
        stageAccent: Color(hex: 0x4F46E5),
        stageAccentText: Color(hex: 0xFFFFFF),
        stageDanger: Color(hex: 0xB4233C),
        stageDangerSoft: Color(hex: 0xFCE8EC),
        stageWarning: Color(hex: 0x8A5600),
        stageWarningSoft: Color(hex: 0xF5E9D3),
        stageSuccess: Color(hex: 0x047857),
        videoCanvasBg: Color(hex: 0x0D0B10)
    )

    public static let n4Light = DeskPeerPalette(
        id: "n4",
        dark: false,
        bg: N4TokensGen.lightCanvasBg,
        surface: N4TokensGen.surfaceHeroCardLightStart,
        surfaceAlt: N4TokensGen.surfaceGrooveRecessedLightStart,
        surfaceHover: N4TokensGen.surfaceKeycapLightLightEnd,
        border: N4TokensGen.lightDivider,
        controlBorder: N4TokensGen.chamferHoverCardLightMid,
        textPrimary: N4TokensGen.lightTextPrimary,
        textSecondary: N4TokensGen.lightTextSecondary,
        textMuted: N4TokensGen.lightTextMuted,
        accent: N4TokensGen.surfacePrimaryObsidianLightStart,
        accentSoft: N4TokensGen.surfaceKeycapLightLightStart,
        accentBorder: N4TokensGen.chamferFocusRingLightStart,
        accentText: N4TokensGen.lightTextOnPrimary,
        amethyst: paper12T.amethyst,
        amethystSoft: paper12T.amethystSoft,
        success: N4TokensGen.lightSuccess,
        successSoft: N4TokensGen.lightSuccessSoft,
        warning: N4TokensGen.lightWarning,
        warningSoft: N4TokensGen.lightWarningSoft,
        danger: N4TokensGen.lightDanger,
        dangerSoft: N4TokensGen.lightDangerSoft,
        stageBlack: N4TokensGen.lightCanvasBg,
        stageSurface: N4TokensGen.surfaceHeroCardLightStart,
        stageRaised: N4TokensGen.surfaceGrooveRecessedLightStart,
        stageBorder: N4TokensGen.lightDivider,
        stageText: N4TokensGen.lightTextPrimary,
        stageMuted: N4TokensGen.lightTextSecondary,
        stageAccent: N4TokensGen.lightFocusRingSolid,
        stageAccentText: N4TokensGen.lightTextOnPrimary,
        stageDanger: N4TokensGen.lightDanger,
        stageDangerSoft: N4TokensGen.lightDangerSoft,
        stageWarning: N4TokensGen.lightWarning,
        stageWarningSoft: N4TokensGen.lightWarningSoft,
        stageSuccess: N4TokensGen.lightSuccess,
        videoCanvasBg: N4TokensGen.darkStageBg
    )

    public static let n4Dark = DeskPeerPalette(
        id: "n4",
        dark: true,
        bg: N4TokensGen.darkCanvasBg,
        surface: N4TokensGen.surfaceHeroCardDarkStart,
        surfaceAlt: N4TokensGen.surfaceGrooveRecessedDarkStart,
        surfaceHover: N4TokensGen.surfaceKeycapLightDarkStart,
        border: N4TokensGen.darkDivider,
        controlBorder: N4TokensGen.chamferHoverCardDarkMid,
        textPrimary: N4TokensGen.darkTextPrimary,
        textSecondary: N4TokensGen.darkTextSecondary,
        textMuted: N4TokensGen.darkTextMuted,
        accent: N4TokensGen.surfacePrimaryObsidianDarkStart,
        accentSoft: N4TokensGen.surfaceKeycapLightDarkStart,
        accentBorder: N4TokensGen.chamferFocusRingDarkStart,
        accentText: N4TokensGen.darkTextOnPrimary,
        amethyst: obsidian12T.amethyst,
        amethystSoft: obsidian12T.amethystSoft,
        success: N4TokensGen.darkSuccess,
        successSoft: N4TokensGen.darkSuccessSoft,
        warning: N4TokensGen.darkWarning,
        warningSoft: N4TokensGen.darkWarningSoft,
        danger: N4TokensGen.darkDanger,
        dangerSoft: N4TokensGen.darkDangerSoft,
        stageBlack: N4TokensGen.darkStageBg,
        stageSurface: N4TokensGen.darkStageSurface,
        stageRaised: N4TokensGen.darkStageRaised,
        stageBorder: N4TokensGen.darkStageBorder,
        stageText: N4TokensGen.darkStageText,
        stageMuted: N4TokensGen.darkStageMuted,
        stageAccent: N4TokensGen.darkStageAccent,
        stageAccentText: N4TokensGen.darkStageBg,
        stageDanger: N4TokensGen.darkDanger,
        stageDangerSoft: N4TokensGen.darkDangerSoft,
        stageWarning: N4TokensGen.darkWarning,
        stageWarningSoft: N4TokensGen.darkWarningSoft,
        stageSuccess: N4TokensGen.darkSuccess,
        videoCanvasBg: N4TokensGen.darkStageBg
    )

    public static let minimalLight = DeskPeerPalette(
        id: "minimal",
        dark: false,
        bg: Color(hex: 0xF4F7FB),
        surface: Color(hex: 0xFFFFFF),
        surfaceAlt: Color(hex: 0xF1F5FA),
        surfaceHover: Color(hex: 0xEEF3F9),
        border: Color(hex: 0xE6EBF2),
        controlBorder: Color(hex: 0x68737F),
        textPrimary: Color(hex: 0x18212B),
        textSecondary: Color(hex: 0x5F6A76),
        textMuted: Color(hex: 0x6B7684),
        accent: Color(hex: 0x2961EC),
        accentSoft: Color(hex: 0xEAF0FF),
        accentBorder: Color(hex: 0xC9D8FF),
        accentText: Color(hex: 0xFFFFFF),
        amethyst: Color(hex: 0x4F46E5),
        amethystSoft: Color(hex: 0xEEF0FF),
        success: Color(hex: 0x0B7A4B),
        successSoft: Color(hex: 0xE6F8EF),
        warning: Color(hex: 0xA15C00),
        warningSoft: Color(hex: 0xFFF7E6),
        danger: Color(hex: 0xD01B1B),
        dangerSoft: Color(hex: 0xFEF3F2),
        stageBlack: Color(hex: 0xF4F7FB),
        stageSurface: Color(hex: 0xFFFFFF),
        stageRaised: Color(hex: 0xF1F5FA),
        stageBorder: Color(hex: 0xE6EBF2),
        stageText: Color(hex: 0x18212B),
        stageMuted: Color(hex: 0x6B7684),
        stageAccent: Color(hex: 0x2961EC),
        stageAccentText: Color(hex: 0xFFFFFF),
        stageDanger: Color(hex: 0xD01B1B),
        stageDangerSoft: Color(hex: 0xFEF3F2),
        stageWarning: Color(hex: 0xA15C00),
        stageWarningSoft: Color(hex: 0xFFF7E6),
        stageSuccess: Color(hex: 0x0B7A4B),
        videoCanvasBg: Color(hex: 0x0B1220)
    )

    public static let minimalDark = DeskPeerPalette(
        id: "minimal",
        dark: true,
        bg: Color(hex: 0x101216),
        surface: Color(hex: 0x1A1D23),
        surfaceAlt: Color(hex: 0x15181D),
        surfaceHover: Color(hex: 0x23272F),
        border: Color(hex: 0x343943),
        controlBorder: Color(hex: 0x8A94A0),
        textPrimary: Color(hex: 0xF2F5FA),
        textSecondary: Color(hex: 0xA6AEBB),
        textMuted: Color(hex: 0x8A94A0),
        accent: Color(hex: 0x6E9BFF),
        accentSoft: Color(hex: 0x1D2E52),
        accentBorder: Color(hex: 0x35508C),
        accentText: Color(hex: 0x0B1220),
        amethyst: Color(hex: 0xA5B4FC),
        amethystSoft: Color(hex: 0x23284A),
        success: Color(hex: 0x34D399),
        successSoft: Color(hex: 0x12281F),
        warning: Color(hex: 0xF6B94A),
        warningSoft: Color(hex: 0x2E2413),
        danger: Color(hex: 0xFF6B6B),
        dangerSoft: Color(hex: 0x3A1A1E),
        stageBlack: Color(hex: 0x0A0D12),
        stageSurface: Color(hex: 0x1A1D23),
        stageRaised: Color(hex: 0x2C2C2E),
        stageBorder: Color(hex: 0x343943),
        stageText: Color(hex: 0xF2F5FA),
        stageMuted: Color(hex: 0x9A9AA2),
        stageAccent: Color(hex: 0x6E9BFF),
        stageAccentText: Color(hex: 0x0B1220),
        stageDanger: Color(hex: 0xFF5A5F),
        stageDangerSoft: Color(hex: 0x3A1A1E),
        stageWarning: Color(hex: 0xF6B94A),
        stageWarningSoft: Color(hex: 0x2E2413),
        stageSuccess: Color(hex: 0x34D399),
        videoCanvasBg: Color(hex: 0x0B1220)
    )

    public static let obsidianDark = obsidian12T
    public static let paperLight = paper12T

    public static func resolve(preset: String, dark: Bool) -> DeskPeerPalette {
        switch preset.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "n4":
            return dark ? n4Dark : n4Light
        case "minimal":
            return dark ? minimalDark : minimalLight
        default:
            return dark ? obsidian12T : paper12T
        }
    }
}

private struct DeskPeerPaletteKey: EnvironmentKey {
    static let defaultValue: DeskPeerPalette = .obsidian12T
}

public extension EnvironmentValues {
    var deskPeerPalette: DeskPeerPalette {
        get { self[DeskPeerPaletteKey.self] }
        set { self[DeskPeerPaletteKey.self] = newValue }
    }
}

public extension Color {
    init(hex: UInt32, opacity: Double = 1.0) {
        let r = Double((hex >> 16) & 0xFF) / 255.0
        let g = Double((hex >> 8) & 0xFF) / 255.0
        let b = Double(hex & 0xFF) / 255.0
        self.init(.sRGB, red: r, green: g, blue: b, opacity: opacity)
    }
}

/// Native FE01 Golden Ginkgo vector mark matching the Desktop and Android brand assets.
public struct DeskPeerMark: View {
    @Environment(\.deskPeerPalette) private var p
    public var size: CGFloat

    public init(size: CGFloat = 44) {
        self.size = size
    }

    public var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: size * 0.25, style: .continuous)
                .fill(Color(hex: 0xFDF9EE))
                .overlay(
                    RoundedRectangle(cornerRadius: size * 0.25, style: .continuous)
                        .stroke(p.dark ? Color(hex: 0xE8DFCE) : Color(hex: 0xD5CCB9), lineWidth: max(1, size * 0.028))
                )
            GinkgoRightLobeShape()
                .fill(Color(hex: 0xDD5628))
                .frame(width: size * 0.78, height: size * 0.78)
            GinkgoLeftLobeShape()
                .fill(Color(hex: 0x303030))
                .frame(width: size * 0.78, height: size * 0.78)
        }
        .frame(width: size, height: size)
    }
}

private struct GinkgoRightLobeShape: Shape {
    func path(in rect: CGRect) -> Path {
        let sx = rect.width / 24.0
        let sy = rect.height / 24.0
        func pt(_ x: CGFloat, _ y: CGFloat) -> CGPoint { CGPoint(x: rect.minX + x * sx, y: rect.minY + y * sy) }
        var p = Path()
        p.move(to: pt(16.43, 3.66))
        p.addCurve(to: pt(16.91, 4.42), control1: pt(16.55, 3.93), control2: pt(16.68, 4.21))
        p.addCurve(to: pt(21.45, 9.43), control1: pt(18.78, 5.68), control2: pt(20.60, 7.26))
        p.addCurve(to: pt(21.58, 10.04), control1: pt(21.51, 9.62), control2: pt(21.57, 9.83))
        p.addCurve(to: pt(21.17, 10.89), control1: pt(21.59, 10.36), control2: pt(21.46, 10.71))
        p.addCurve(to: pt(12.46, 17.00), control1: pt(17.79, 12.04), control2: pt(14.35, 13.82))
        p.addCurve(to: pt(12.20, 17.85), control1: pt(12.32, 17.26), control2: pt(12.24, 17.55))
        p.addLine(to: pt(12.01, 17.85))
        p.addCurve(to: pt(15.97, 4.54), control1: pt(11.81, 13.16), control2: pt(12.65, 8.10))
        p.addCurve(to: pt(16.39, 3.81), control1: pt(16.15, 4.32), control2: pt(16.30, 4.08))
        p.closeSubpath()
        return p
    }
}

private struct GinkgoLeftLobeShape: Shape {
    func path(in rect: CGRect) -> Path {
        let sx = rect.width / 24.0
        let sy = rect.height / 24.0
        func pt(_ x: CGFloat, _ y: CGFloat) -> CGPoint { CGPoint(x: rect.minX + x * sx, y: rect.minY + y * sy) }
        var p = Path()
        p.move(to: pt(12.23, 1.79))
        p.addCurve(to: pt(16.01, 2.74), control1: pt(13.52, 1.85), control2: pt(14.93, 1.96))
        p.addCurve(to: pt(16.44, 3.32), control1: pt(16.19, 2.90), control2: pt(16.34, 3.10))
        p.addCurve(to: pt(16.50, 3.81), control1: pt(16.48, 3.48), control2: pt(16.54, 3.64))
        p.addCurve(to: pt(16.08, 4.54), control1: pt(16.41, 4.08), control2: pt(16.26, 4.32))
        p.addCurve(to: pt(12.11, 17.85), control1: pt(12.76, 8.10), control2: pt(11.92, 13.16))
        p.addCurve(to: pt(12.29, 19.60), control1: pt(12.11, 18.40), control2: pt(12.29, 18.90))
        p.addLine(to: pt(12.29, 21.82))
        p.addLine(to: pt(11.81, 22.18))
        p.addLine(to: pt(11.81, 19.60))
        p.addCurve(to: pt(11.91, 17.97), control1: pt(11.81, 18.90), control2: pt(11.91, 18.52))
        p.addCurve(to: pt(11.64, 17.00), control1: pt(11.86, 17.64), control2: pt(11.79, 17.30))
        p.addCurve(to: pt(2.86, 10.89), control1: pt(9.78, 13.76), control2: pt(6.24, 12.06))
        p.addCurve(to: pt(2.42, 10.04), control1: pt(2.59, 10.70), control2: pt(2.44, 10.36))
        p.addCurve(to: pt(8.76, 2.47), control1: pt(2.96, 6.53), control2: pt(5.64, 3.71))
        p.addCurve(to: pt(8.93, 2.39), control1: pt(8.82, 2.44), control2: pt(8.87, 2.41))
        p.addCurve(to: pt(12.23, 1.79), control1: pt(9.99, 2.02), control2: pt(11.11, 1.81))
        p.closeSubpath()
        return p
    }
}
