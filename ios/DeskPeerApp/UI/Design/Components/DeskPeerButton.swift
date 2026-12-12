import SwiftUI
import UIKit

enum DeskPeerButtonVariant: String, CaseIterable, Sendable {
    case primary
    case secondary
    case icon
    case danger
    case dangerSolid
}

enum DeskPeerButtonLoadingMode: Sendable {
    /// Spinner centered over a width-preserving, hidden label.
    case overlay
    /// Spinner replaces the leading icon while the label stays visible.
    case inline
}

/// Semantic button shared by all three themes. Geometry and colors come from
/// the resolved theme style; the component only owns layout and state.
struct DeskPeerButton: View {
    @Environment(\.deskPeerThemeStyle) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var hovered = false

    let label: String
    var variant: DeskPeerButtonVariant = .primary
    var icon: String?
    var trailingIcon: String?
    var loading: Bool = false
    var disabled: Bool = false
    var fullWidth: Bool = true
    var height: CGFloat?
    var padding: CGFloat?
    var radius: CGFloat?
    var iconSize: CGFloat?
    var textStyleOverride: DeskPeerTextStyle?
    var textMinimumScale: CGFloat?
    var iconForeground: Color?
    var foregroundOverride: Color?
    var disabledForeground: Color?
    var surfaceStyleOverride: DeskPeerSurfaceStyle?
    var disabledSurfaceStyle: DeskPeerSurfaceStyle?
    var disabledOpacity: Double?
    var disabledFillOpacity: Double?
    var disabledHidesShadow: Bool?
    var loadingMode: DeskPeerButtonLoadingMode?
    var loadingScale: CGFloat?
    var loadingBox: CGFloat?
    var pressScale: CGFloat?
    var pressOffsetY: CGFloat?
    var pressOpacity: Double?
    var pressRespectsReduceMotion: Bool?
    var pressAnimation: Animation?
    var isSelected: Bool = false
    let action: () -> Void

    private var recipe: DeskPeerButtonRecipe {
        switch variant {
        case .primary: return theme.recipes.primaryButton
        case .secondary: return theme.recipes.secondaryButton
        case .icon: return theme.recipes.iconButton ?? theme.recipes.secondaryButton
        case .danger: return theme.recipes.dangerButton
        case .dangerSolid: return theme.recipes.dangerSolidButton
        }
    }

    private var textStyle: DeskPeerTextStyle {
        if let textStyleOverride { return textStyleOverride }
        if let size = recipe.textSize {
            return DeskPeerTextStyle(size: size, weight: recipe.fontWeight)
        }
        return theme.text[recipe.textRole].weighted(recipe.fontWeight)
    }

    private var foreground: Color {
        if disabled {
            if let disabledForeground { return disabledForeground }
            if let role = recipe.disabledForeground { return theme.foreground(role) }
        }
        return foregroundOverride ?? theme.foreground(recipe.foreground)
    }

    private var resolvedIconSize: CGFloat {
        iconSize ?? recipe.iconSize
    }

    private var resolvedTextMinimumScale: CGFloat {
        textMinimumScale ?? recipe.textMinimumScale
    }

    private var resolvedLoadingScale: CGFloat {
        loadingScale ?? recipe.loadingScale
    }

    private var resolvedLoadingMode: DeskPeerButtonLoadingMode {
        loadingMode ?? recipe.loadingMode
    }

    private var resolvedLoadingBox: CGFloat? {
        loadingBox ?? recipe.loadingBox
    }

    private var resolvedDisabledFillOpacity: Double {
        disabledFillOpacity ?? recipe.disabledFillOpacity
    }

    private var resolvedPressScale: CGFloat {
        pressScale ?? recipe.pressScale
    }

    private var resolvedPressOffsetY: CGFloat {
        pressOffsetY ?? recipe.pressOffsetY
    }

    private var resolvedPressOpacity: Double {
        pressOpacity ?? recipe.pressOpacity
    }

    private var resolvedIconForeground: Color {
        if let iconForeground { return iconForeground }
        if let role = recipe.iconForeground { return theme.foreground(role) }
        return foreground
    }

    private var resolvedSurfaceStyle: DeskPeerSurfaceStyle? {
        if disabled {
            if let disabledSurfaceStyle { return disabledSurfaceStyle }
            if let recipeSurface = recipe.disabledSurfaceOverride { return recipeSurface }
        }
        return surfaceStyleOverride ?? recipe.surfaceOverride
    }

    private var resolvedPressRespectsReduceMotion: Bool {
        pressRespectsReduceMotion ?? recipe.pressRespectsReduceMotion
    }

    private var resolvedPressAnimation: Animation? {
        if let pressAnimation { return pressAnimation }
        if reduceMotion, let reducedTime = recipe.pressReducedTime {
            return .easeOut(duration: reducedTime)
        }
        return recipe.pressSpring.map(DeskPeerMotion.spring)
    }

    private var resolvedDisabledHidesShadow: Bool {
        disabledHidesShadow ?? recipe.disabledHidesShadow
    }

    private var surfaceState: DeskPeerSurfaceState {
        var state: DeskPeerSurfaceState = []
        if hovered && !disabled && !loading { state.insert(.hovered) }
        return state
    }

    private var overallOpacity: Double {
        guard disabled, !loading else { return 1 }
        return disabledOpacity ?? recipe.disabledOpacity ?? theme.recipes.disabledOpacity
    }

    var body: some View {
        Button(action: {
            if recipe.hapticOnTap {
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
            }
            action()
        }) {
            DeskPeerSurface(
                role: recipe.surfaceRole,
                radius: radius ?? recipe.radius,
                state: surfaceState,
                styleOverride: resolvedSurfaceStyle,
                decorOpacity: disabled ? resolvedDisabledFillOpacity : 1,
                shadowsEnabled: !(disabled && resolvedDisabledHidesShadow)
            ) {
                labelContent
            }
        }
        .buttonStyle(
            DeskPeerPressButtonStyle(
                scale: resolvedPressScale,
                offsetY: resolvedPressOffsetY,
                pressedOpacity: resolvedPressOpacity,
                reducedMotion: reduceMotion,
                respectsReduceMotion: resolvedPressRespectsReduceMotion,
                animation: resolvedPressAnimation
            )
        )
        .disabled(disabled || loading)
        .opacity(overallOpacity)
        .onHover { inside in
            hovered = inside
        }
        .animation(DeskPeerMotion.feedback(reduced: reduceMotion), value: hovered)
        .accessibilityLabel(label)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }

    private var labelContent: some View {
        HStack(spacing: recipe.gap) {
            if loading && resolvedLoadingMode == .inline {
                loadingIndicator
            } else if let icon {
                Image(systemName: icon)
                    .font(.system(size: resolvedIconSize, weight: textStyle.fontWeight))
                    .foregroundStyle(resolvedIconForeground)
                    .opacity(loading ? 0 : 1)
            }
            Text(label)
                .deskPeerFont(textStyle)
                .lineLimit(1)
                .minimumScaleFactor(resolvedTextMinimumScale)
                .opacity(loading && resolvedLoadingMode == .overlay ? 0 : 1)
            if let trailingIcon, !(loading && resolvedLoadingMode == .inline) {
                Image(systemName: trailingIcon)
                    .font(.system(size: max(resolvedIconSize - 2, 8), weight: textStyle.fontWeight))
                    .opacity(loading && loadingMode == .overlay ? 0 : 1)
            }
        }
        .foregroundStyle(foreground)
        .frame(maxWidth: fullWidth ? .infinity : nil)
        .frame(minHeight: height ?? recipe.height)
        .padding(.horizontal, padding ?? recipe.paddingX)
        .overlay {
            if loading && resolvedLoadingMode == .overlay {
                loadingIndicator
            }
        }
    }

    private var loadingIndicator: some View {
        ProgressView()
            .progressViewStyle(.circular)
            .tint(foreground)
            .scaleEffect(resolvedLoadingScale)
            .frame(width: resolvedLoadingBox, height: resolvedLoadingBox)
    }
}

/// Button press feedback shared by the button and bottom bar. Defaults are
/// inert so flat themes keep their previous press behavior.
struct DeskPeerPressButtonStyle: ButtonStyle {
    var scale: CGFloat = 1
    var offsetY: CGFloat = 0
    var pressedOpacity: Double = 1
    var reducedMotion: Bool
    var respectsReduceMotion: Bool = true
    var animation: Animation?

    func makeBody(configuration: Configuration) -> some View {
        let animatePress = configuration.isPressed && !(respectsReduceMotion && reducedMotion)
        return configuration.label
            .scaleEffect(animatePress ? scale : 1)
            .offset(y: animatePress ? offsetY : 0)
            .opacity(configuration.isPressed ? pressedOpacity : 1)
            .animation(
                animation ?? DeskPeerMotion.feedback(reduced: reducedMotion),
                value: configuration.isPressed
            )
    }
}
