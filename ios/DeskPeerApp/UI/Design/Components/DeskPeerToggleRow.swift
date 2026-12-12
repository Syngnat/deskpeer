import SwiftUI
import UIKit

enum DeskPeerToggleSwitchVariant: Sendable {
    case standard
    case stage
}

enum DeskPeerToggleRowVariant: Sendable {
    case surface
    case plain
    case native
}

/// Visual-only switch shared by toggle rows and theme wrappers. Geometry,
/// surfaces, knob colors and animation are overridable so the ceramic N4 kit
/// keeps its spring, groove and shadow recipe.
struct DeskPeerToggleSwitch: View {
    @Environment(\.deskPeerThemeStyle) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Binding var isOn: Bool

    var disabled: Bool = false
    var hovered: Bool = false
    var variant: DeskPeerToggleSwitchVariant = .standard
    /// When false the track is decorative and the enclosing row owns the tap.
    var interactive: Bool = true
    var onChange: ((Bool) -> Void)?
    var animation: Animation?
    var width: CGFloat?
    var height: CGFloat?
    var knobSize: CGFloat?
    var onSurfaceOverride: DeskPeerSurfaceStyle?
    var offSurfaceOverride: DeskPeerSurfaceStyle?
    var knobOnColor: Color?
    var knobOffColor: Color?
    var knobBorderOnColor: Color?
    var knobBorderOffColor: Color?
    var knobShadow: DeskPeerShadow?
    /// Localized On/Off announcement supplied by the page; falls back to 1/0.
    var accessibilityValueText: String?

    private var variantRecipe: DeskPeerToggleRecipe? {
        switch variant {
        case .standard: return theme.recipes.toggle
        case .stage: return theme.recipes.stageToggle
        }
    }

    private var trackWidth: CGFloat { width ?? variantRecipe?.width ?? theme.recipes.toggleWidth }
    private var trackHeight: CGFloat { height ?? variantRecipe?.height ?? theme.recipes.toggleHeight }
    private var knobDiameter: CGFloat { knobSize ?? variantRecipe?.knobSize ?? theme.recipes.toggleKnob }

    private var trackState: DeskPeerSurfaceState {
        (hovered && !disabled && !isOn) ? .hovered : []
    }

    private var resolvedKnobFill: Color {
        if isOn {
            return knobOnColor ?? variantRecipe?.knobOnColor ?? theme.colors.textOnPrimary
        }
        return knobOffColor ?? variantRecipe?.knobOffColor ?? theme.colors.switchKnob
    }

    private var resolvedKnobBorder: Color {
        if isOn {
            return knobBorderOnColor ?? variantRecipe?.knobBorderOnColor ?? .clear
        }
        return knobBorderOffColor ?? variantRecipe?.knobBorderOffColor ?? theme.colors.divider
    }

    private var resolvedKnobShadow: DeskPeerShadow? {
        knobShadow ?? variantRecipe?.knobShadow ?? theme.surface(.thumb).shadow
    }

    private var resolvedAnimation: Animation? {
        if let animation { return animation }
        guard let spring = theme.recipes.controlSpring else {
            return DeskPeerMotion.selection(reduced: reduceMotion)
        }
        if reduceMotion {
            return .easeOut(duration: theme.recipes.controlReducedTime ?? DeskPeerMotion.reducedTime)
        }
        return DeskPeerMotion.spring(spring)
    }

    var body: some View {
        Group {
            if interactive {
                Button(action: toggle) {
                    track
                }
                .buttonStyle(.plain)
                .disabled(disabled)
            } else {
                track
            }
        }
        .opacity(disabled ? theme.recipes.disabledOpacity : 1)
        .accessibilityValue(accessibilityValueText ?? (isOn ? "1" : "0"))
    }

    private var track: some View {
        DeskPeerSurface(
            role: isOn ? .primary : .groove,
            radius: theme.radii.pill,
            state: trackState,
            styleOverride: isOn
                ? (onSurfaceOverride ?? variantRecipe?.onSurface)
                : (offSurfaceOverride ?? variantRecipe?.offSurface)
        ) {
            ZStack(alignment: isOn ? .trailing : .leading) {
                Color.clear
                Circle()
                    .fill(resolvedKnobFill)
                    .overlay(Circle().stroke(resolvedKnobBorder, lineWidth: 1))
                    .frame(width: knobDiameter, height: knobDiameter)
                    .padding(3)
                    .shadow(
                        color: resolvedKnobShadow?.color ?? .clear,
                        radius: resolvedKnobShadow?.radius ?? 0,
                        x: resolvedKnobShadow?.x ?? 0,
                        y: resolvedKnobShadow?.y ?? 0
                    )
            }
            .frame(width: trackWidth, height: trackHeight)
        }
    }

    private func toggle() {
        guard !disabled else { return }
        let next = !isOn
        withAnimation(resolvedAnimation) {
            isOn = next
        }
        if theme.recipes.hapticOnToggle {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
        }
        onChange?(next)
    }
}

/// Switch row. The whole row is the hit target; the track uses the primary
/// surface when on and the groove surface when off so the state is unmistakable
/// (L-029), with the knob and colors coming from the theme.
struct DeskPeerToggleRow: View {
    @Environment(\.deskPeerThemeStyle) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var hovered = false

    @Binding var isOn: Bool
    var title: String
    var subtitle: String?
    var disabled: Bool = false
    var variant: DeskPeerToggleRowVariant = .surface
    var onChange: ((Bool) -> Void)?
    var accessibilityValueText: String?

    private var state: DeskPeerSurfaceState {
        var state: DeskPeerSurfaceState = []
        if hovered && !disabled { state.insert(.hovered) }
        if isOn && !disabled { state.insert(.selected) }
        return state
    }

    var body: some View {
        switch variant {
        case .plain: plainRow
        case .native: nativeRow
        case .surface: surfaceRow
        }
    }

    /// Borderless row keeping the platform switch, for the minimal theme.
    private var nativeRow: some View {
        HStack(spacing: theme.spacing.md) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .deskPeerFont(theme.text[.label].weighted(600))
                    .foregroundStyle(theme.colors.textPrimary)
                    .lineLimit(1)
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle)
                        .deskPeerFont(theme.text[.caption])
                        .foregroundStyle(theme.colors.textMuted)
                        .lineLimit(2)
                }
            }
            Spacer(minLength: 0)
            Toggle("", isOn: $isOn)
                .labelsHidden()
                .tint(theme.colors.accent)
                .disabled(disabled)
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(title)
    }

    /// Borderless row for cards that already provide the surface. N4 settings
    /// rows use this form and rely on the switch as the only hit target.
    private var plainRow: some View {
        HStack(spacing: theme.spacing.md) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .deskPeerFont(theme.text[.body].weighted(500))
                    .foregroundStyle(theme.colors.textPrimary)
                    .lineLimit(1)
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle)
                        .deskPeerFont(theme.text[.caption])
                        .foregroundStyle(theme.colors.textMuted)
                        .lineLimit(2)
                }
            }
            Spacer(minLength: theme.spacing.sm)
            DeskPeerToggleSwitch(
                isOn: $isOn,
                disabled: disabled,
                hovered: hovered,
                accessibilityValueText: accessibilityValueText
            )
        }
        .padding(.vertical, theme.spacing.xs)
        .opacity(disabled ? theme.recipes.disabledOpacity : 1)
        .onHover { inside in
            hovered = inside
        }
        .animation(DeskPeerMotion.feedback(reduced: reduceMotion), value: hovered)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(title)
        .accessibilityValue(accessibilityValueText ?? (isOn ? "1" : "0"))
    }

    private var surfaceRow: some View {
        Button {
            guard !disabled else { return }
            let next = !isOn
            withAnimation(DeskPeerMotion.selection(reduced: reduceMotion)) {
                isOn = next
            }
            onChange?(next)
        } label: {
            DeskPeerSurface(
                role: .listRow,
                radius: theme.recipes.row.radius,
                state: state
            ) {
                HStack(spacing: theme.spacing.md) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(title)
                            .deskPeerFont(theme.text[.label].weighted(500))
                            .foregroundStyle(theme.colors.textPrimary)
                            .lineLimit(1)
                        if let subtitle, !subtitle.isEmpty {
                            Text(subtitle)
                                .deskPeerFont(theme.text[.caption])
                                .foregroundStyle(theme.colors.textMuted)
                                .lineLimit(2)
                        }
                    }
                    Spacer(minLength: theme.spacing.sm)
                    DeskPeerToggleSwitch(
                        isOn: $isOn,
                        disabled: disabled,
                        hovered: hovered,
                        interactive: false
                    )
                }
                .padding(.vertical, theme.spacing.sm)
                .padding(.horizontal, theme.spacing.md)
            }
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .opacity(disabled ? theme.recipes.disabledOpacity : 1)
        .onHover { inside in
            hovered = inside
        }
        .animation(DeskPeerMotion.feedback(reduced: reduceMotion), value: hovered)
        .accessibilityLabel(title)
        .accessibilityValue(accessibilityValueText ?? (isOn ? "1" : "0"))
    }

}
