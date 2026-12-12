import SwiftUI

/// Interaction state handed to the material renderer. Components describe the
/// state; the theme decides how flat or ceramic material paints it.
struct DeskPeerSurfaceState: OptionSet, Sendable {
    let rawValue: Int

    static let hovered = DeskPeerSurfaceState(rawValue: 1 << 0)
    static let pressed = DeskPeerSurfaceState(rawValue: 1 << 1)
    static let selected = DeskPeerSurfaceState(rawValue: 1 << 2)
    static let focused = DeskPeerSurfaceState(rawValue: 1 << 3)
    static let error = DeskPeerSurfaceState(rawValue: 1 << 4)
}

/// The single material renderer for every shared component.
struct DeskPeerSurface<Content: View>: View {
    @Environment(\.deskPeerThemeStyle) private var theme

    let role: DeskPeerSurfaceRole
    let radius: CGFloat
    var state: DeskPeerSurfaceState = []
    var styleOverride: DeskPeerSurfaceStyle?
    var decorOpacity: Double = 1
    var shadowsEnabled: Bool = true
    private let content: () -> Content

    init(
        role: DeskPeerSurfaceRole,
        radius: CGFloat,
        state: DeskPeerSurfaceState = [],
        styleOverride: DeskPeerSurfaceStyle? = nil,
        decorOpacity: Double = 1,
        shadowsEnabled: Bool = true,
        @ViewBuilder content: @escaping () -> Content
    ) {
        self.role = role
        self.radius = radius
        self.state = state
        self.styleOverride = styleOverride
        self.decorOpacity = decorOpacity
        self.shadowsEnabled = shadowsEnabled
        self.content = content
    }

    private var style: DeskPeerSurfaceStyle {
        if let styleOverride {
            return styleOverride
        }
        if state.contains(.selected), role == .listRow {
            return theme.selectedRowSurface
        }
        return theme.surface(role)
    }

    private var shape: RoundedRectangle {
        RoundedRectangle(cornerRadius: radius, style: .continuous)
    }

    var body: some View {
        content()
            .background { background.opacity(decorOpacity) }
            .overlay(alignment: .top) { topDecoration.opacity(decorOpacity) }
            .overlay { border.opacity(decorOpacity) }
            .modifier(DeskPeerShadowModifier(style: style, enabled: shadowsEnabled))
    }

    @ViewBuilder
    private var background: some View {
        let style = style
        Group {
            if style.gradient.count > 1, !state.contains(.hovered) {
                LinearGradient(
                    colors: style.gradient,
                    startPoint: .topLeading,
                    endPoint: .bottomTrailing
                )
            } else if state.contains(.hovered), let hoverFill = style.hoverFill {
                hoverFill
            } else {
                style.fill
            }
        }
        .clipShape(shape)
    }

    @ViewBuilder
    private var border: some View {
        let style = style
        if state.contains(.focused) {
            if style.focusBorderGradient.count > 1 {
                shape.stroke(
                    LinearGradient(
                        colors: style.focusBorderGradient,
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    ),
                    lineWidth: style.focusBorderWidth
                )
            } else {
                shape.stroke(
                    style.focusBorder ?? theme.colors.focusRing,
                    lineWidth: style.focusBorderWidth
                )
            }
        } else if state.contains(.error) {
            shape.stroke(theme.colors.danger, lineWidth: 2)
        } else if style.borderGradient.count > 1, style.borderWidth > 0 {
            shape.stroke(
                LinearGradient(
                    colors: style.borderGradient,
                    startPoint: .topLeading,
                    endPoint: .bottomTrailing
                ),
                lineWidth: style.borderWidth
            )
        } else if style.borderWidth > 0 {
            let effectiveBorder = state.contains(.hovered) ? (style.hoverBorder ?? style.border) : style.border
            shape.stroke(effectiveBorder, lineWidth: style.borderWidth)
        }
    }

    @ViewBuilder
    private var topDecoration: some View {
        let style = style
        if let inset = style.insetTop {
            LinearGradient(
                colors: [inset.color, .clear],
                startPoint: .top,
                endPoint: .bottom
            )
            .frame(height: inset.height)
            .clipShape(shape)
            .allowsHitTesting(false)
        } else if let highlight = style.highlight {
            switch highlight {
            case let .solid(color, margin):
                Capsule()
                    .fill(color)
                    .frame(height: 1)
                    .padding(.horizontal, margin)
                    .padding(.top, 1)
                    .allowsHitTesting(false)
            case let .fade(color, margin):
                Capsule()
                    .fill(
                        LinearGradient(
                            colors: [.clear, color, color, .clear],
                            startPoint: .leading,
                            endPoint: .trailing
                        )
                    )
                    .frame(height: 1)
                    .padding(.horizontal, margin)
                    .padding(.top, 1)
                    .allowsHitTesting(false)
            }
        }
    }
}

private struct DeskPeerShadowModifier: ViewModifier {
    let style: DeskPeerSurfaceStyle
    let enabled: Bool

    @ViewBuilder
    func body(content: Content) -> some View {
        if !enabled {
            content
        } else if let near = style.shadow {
            if let far = style.farShadow {
                content
                    .shadow(color: near.color, radius: near.radius, x: near.x, y: near.y)
                    .shadow(color: far.color, radius: far.radius, x: far.x, y: far.y)
            } else {
                content.shadow(color: near.color, radius: near.radius, x: near.x, y: near.y)
            }
        } else if let far = style.farShadow {
            content.shadow(color: far.color, radius: far.radius, x: far.x, y: far.y)
        } else {
            content
        }
    }
}

extension View {
    func deskPeerFont(_ text: DeskPeerTextStyle) -> some View {
        font(.system(size: text.size, weight: text.fontWeight))
    }
}
