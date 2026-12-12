import SwiftUI

// MARK: - Material and semantic roles

enum DeskPeerMaterialKind: String, Sendable {
    case flat
    case ceramic
}

enum DeskPeerSurfaceRole: String, CaseIterable, Sendable {
    case primary
    case keycap
    case danger
    case dangerSolid
    case card
    case hero
    case listRow
    case groove
    case thumb
    case stage
    case modal
}

enum DeskPeerTone: String, CaseIterable, Sendable {
    case neutral
    case success
    case warning
    case danger
    case accent
}

enum DeskPeerTextRole: String, CaseIterable, Sendable {
    case title
    case body
    case label
    case caption
    case mono
}

// MARK: - Semantic values

struct DeskPeerTextStyle: Sendable {
    let size: CGFloat
    let weight: Int

    var fontWeight: Font.Weight {
        switch weight {
        case ..<200: return .thin
        case ..<350: return .light
        case ..<450: return .regular
        case ..<550: return .medium
        case ..<650: return .semibold
        case ..<750: return .bold
        case ..<850: return .heavy
        default: return .black
        }
    }

    func weighted(_ weight: Int) -> DeskPeerTextStyle {
        DeskPeerTextStyle(size: size, weight: weight)
    }
}

struct DeskPeerTextStyles: Sendable {
    let title: DeskPeerTextStyle
    let body: DeskPeerTextStyle
    let label: DeskPeerTextStyle
    let caption: DeskPeerTextStyle
    let mono: DeskPeerTextStyle

    subscript(role: DeskPeerTextRole) -> DeskPeerTextStyle {
        switch role {
        case .title: return title
        case .body: return body
        case .label: return label
        case .caption: return caption
        case .mono: return mono
        }
    }
}

struct DeskPeerThemeColors: Sendable {
    let canvas: Color
    let surface: Color
    let surfaceAlt: Color
    let surfaceHover: Color
    let border: Color
    let controlBorder: Color
    let textPrimary: Color
    let textSecondary: Color
    let textMuted: Color
    let textOnPrimary: Color
    let accent: Color
    let accentSoft: Color
    let accentBorder: Color
    let accentText: Color
    let danger: Color
    let dangerSoft: Color
    let success: Color
    let successSoft: Color
    let warning: Color
    let warningSoft: Color
    let focusRing: Color
    let divider: Color
    let stageBg: Color
    let stageSurface: Color
    let stageBorder: Color
    let stageText: Color
    let stageMuted: Color
    let stageAccent: Color
    let stageAccentText: Color
    let videoCanvas: Color
    let keycap: Color
    let primaryFill: Color
    let switchKnob: Color
}

struct DeskPeerSpacing: Sendable {
    let xs: CGFloat
    let sm: CGFloat
    let md: CGFloat
    let lg: CGFloat
    let xl: CGFloat
}

struct DeskPeerRadii: Sendable {
    let xs: CGFloat
    let sm: CGFloat
    let md: CGFloat
    let lg: CGFloat
    let xl: CGFloat
    let pill: CGFloat
}

struct DeskPeerShadow: Sendable {
    let color: Color
    let radius: CGFloat
    let x: CGFloat
    let y: CGFloat
}

struct DeskPeerInsetTop: Sendable {
    let color: Color
    let height: CGFloat
}

enum DeskPeerSurfaceHighlight: Sendable {
    case solid(color: Color, margin: CGFloat)
    case fade(color: Color, margin: CGFloat)
}

/// One semantic surface. Flat themes use `fill` + `border`; ceramic themes add a
/// gradient, a chamfered border gradient, specular highlight and drop shadows.
/// The shared surface renderer switches on this data, never on a preset id.
struct DeskPeerSurfaceStyle: Sendable {
    var fill: Color = .clear
    var gradient: [Color] = []
    var border: Color = .clear
    var borderGradient: [Color] = []
    var borderWidth: CGFloat = 0
    /// Ceramic themes can paint focus with a chamfer gradient instead of the
    /// solid `colors.focusRing` stroke.
    var focusBorderGradient: [Color] = []
    var focusBorder: Color? = nil
    var focusBorderWidth: CGFloat = 2
    var content: Color
    var hoverFill: Color?
    var hoverBorder: Color?
    var shadow: DeskPeerShadow?
    var farShadow: DeskPeerShadow?
    var insetTop: DeskPeerInsetTop?
    var highlight: DeskPeerSurfaceHighlight?

    init(
        fill: Color = .clear,
        gradient: [Color] = [],
        border: Color = .clear,
        borderGradient: [Color] = [],
        borderWidth: CGFloat = 0,
        focusBorderGradient: [Color] = [],
        focusBorder: Color? = nil,
        focusBorderWidth: CGFloat = 2,
        content: Color,
        hoverFill: Color? = nil,
        hoverBorder: Color? = nil,
        shadow: DeskPeerShadow? = nil,
        farShadow: DeskPeerShadow? = nil,
        insetTop: DeskPeerInsetTop? = nil,
        highlight: DeskPeerSurfaceHighlight? = nil
    ) {
        self.fill = fill
        self.gradient = gradient
        self.border = border
        self.borderGradient = borderGradient
        self.borderWidth = borderWidth
        self.focusBorderGradient = focusBorderGradient
        self.focusBorder = focusBorder
        self.focusBorderWidth = focusBorderWidth
        self.content = content
        self.hoverFill = hoverFill
        self.hoverBorder = hoverBorder
        self.shadow = shadow
        self.farShadow = farShadow
        self.insetTop = insetTop
        self.highlight = highlight
    }
}

struct DeskPeerTonePalette: Sendable {
    let foreground: Color
    let background: Color
    let border: Color
    let dot: Color
}

// MARK: - Theme style

/// Boundary between shared SwiftUI components and a visual theme. Components
/// read semantic roles only; themes are resolved once by the root view.
struct DeskPeerThemeStyle: Sendable {
    let id: String
    let dark: Bool
    let material: DeskPeerMaterialKind
    let colors: DeskPeerThemeColors
    let text: DeskPeerTextStyles
    let spacing: DeskPeerSpacing
    let radii: DeskPeerRadii
    let surfaces: [DeskPeerSurfaceRole: DeskPeerSurfaceStyle]
    let selectedRowSurface: DeskPeerSurfaceStyle
    let tones: [DeskPeerTone: DeskPeerTonePalette]
    let recipes: DeskPeerComponentRecipes

    func surface(_ role: DeskPeerSurfaceRole) -> DeskPeerSurfaceStyle {
        surfaces[role] ?? surfaces[.card] ?? selectedRowSurface
    }

    func tone(_ tone: DeskPeerTone) -> DeskPeerTonePalette {
        tones[tone] ?? DeskPeerTonePalette(
            foreground: colors.textSecondary,
            background: colors.surfaceAlt,
            border: colors.border,
            dot: colors.textMuted
        )
    }

    func foreground(_ role: DeskPeerForegroundRole) -> Color {
        switch role {
        case .onPrimary: return colors.textOnPrimary
        case .textPrimary: return colors.textPrimary
        case .textSecondary: return colors.textSecondary
        case .textMuted: return colors.textMuted
        case .danger: return colors.danger
        case .accent: return colors.accent
        case .accentSoft: return colors.accentSoft
        case .accentBorder: return colors.accentBorder
        case .surface: return colors.surface
        case .surfaceAlt: return colors.surfaceAlt
        case .border: return colors.border
        }
    }

    var backdrop: Color {
        colors.stageBg.opacity(dark ? 0.68 : 0.42)
    }
}

private struct DeskPeerThemeStyleKey: EnvironmentKey {
    static let defaultValue: DeskPeerThemeStyle = .twelveT(dark: false, highContrast: false)
}

extension EnvironmentValues {
    var deskPeerThemeStyle: DeskPeerThemeStyle {
        get { self[DeskPeerThemeStyleKey.self] }
        set { self[DeskPeerThemeStyleKey.self] = newValue }
    }
}
