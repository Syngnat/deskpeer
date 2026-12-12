import SwiftUI

/// Geometry and paint recipe for `DeskPeerSlider`. Themes supply the defaults;
/// theme kits override colors and shadows to preserve pre-migration palettes.
struct DeskPeerSliderStyle: Sendable {
    var height: CGFloat = 34
    var trackHeight: CGFloat = 6
    var horizontalPadding: CGFloat = 12
    var trackFill: Color = .clear
    var trackGradient: [Color] = []
    var trackBorder: Color = .clear
    var trackBorderWidth: CGFloat = 1
    var activeFill: Color = .clear
    var activeGradient: [Color] = []
    var notchColor: Color = .clear
    var notchWidth: CGFloat = 2
    var notchHeight: CGFloat = 12
    var thumbFill: Color = .clear
    var thumbGradient: [Color] = []
    var thumbBorder: Color = .clear
    var thumbBorderWidth: CGFloat = 2
    var thumbShadow: DeskPeerShadow?
    var thumbRestDiameter: CGFloat = 18
    var thumbActiveDiameter: CGFloat = 22

    static func themeDefault(_ theme: DeskPeerThemeStyle) -> DeskPeerSliderStyle {
        let groove = theme.surface(.groove)
        let primary = theme.surface(.primary)
        let thumb = theme.surface(.thumb)
        return DeskPeerSliderStyle(
            trackFill: groove.fill,
            trackGradient: groove.gradient,
            trackBorder: theme.colors.divider,
            activeFill: primary.fill,
            activeGradient: primary.gradient,
            notchColor: theme.colors.textMuted,
            thumbFill: thumb.fill,
            thumbGradient: thumb.gradient,
            thumbBorder: theme.colors.focusRing,
            thumbShadow: thumb.shadow
        )
    }
}

enum DeskPeerSliderVariant: Sendable {
    case standard
    case stage
}

/// Themed slider with a carved track, optional midpoint notch and a porcelain
/// thumb. Gesture handling and accessibility live here; theme kits only pass a
/// `DeskPeerSliderStyle`.
struct DeskPeerSlider: View {
    @Environment(\.deskPeerThemeStyle) private var theme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var dragging = false

    @Binding var value: Double
    var range: ClosedRange<Double>
    var midValue: Double?
    var step: Double = 0.1
    var variant: DeskPeerSliderVariant = .standard
    var style: DeskPeerSliderStyle?
    var animation: Animation?
    var accessibilityLabel: String?
    var onEditingFinished: (() -> Void)?

    private var resolvedStyle: DeskPeerSliderStyle {
        if let style { return style }
        if variant == .stage, let stageSlider = theme.recipes.stageSlider { return stageSlider }
        if let slider = theme.recipes.slider { return slider }
        return .themeDefault(theme)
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
        let resolved = resolvedStyle
        let span = max(range.upperBound - range.lowerBound, 0.001)
        let ratio = min(max((value - range.lowerBound) / span, 0.0), 1.0)
        let midRatio = midValue.map { min(max(($0 - range.lowerBound) / span, 0.0), 1.0) }
        let thumbDiameter = dragging ? resolved.thumbActiveDiameter : resolved.thumbRestDiameter

        GeometryReader { geo in
            let pad = resolved.horizontalPadding
            let trackWidth = max(geo.size.width - pad * 2, 1)
            let thumbX = pad + trackWidth * CGFloat(ratio)

            ZStack(alignment: .leading) {
                Capsule()
                    .fill(brush(resolved.trackFill, resolved.trackGradient))
                    .overlay(
                        Capsule().stroke(resolved.trackBorder, lineWidth: resolved.trackBorderWidth)
                    )
                    .frame(width: trackWidth, height: resolved.trackHeight)
                    .offset(x: pad)

                Capsule()
                    .fill(brush(resolved.activeFill, resolved.activeGradient))
                    .frame(width: max(trackWidth * CGFloat(ratio), 0), height: resolved.trackHeight)
                    .offset(x: pad)

                if let midRatio {
                    RoundedRectangle(cornerRadius: resolved.notchWidth / 2)
                        .fill(resolved.notchColor)
                        .frame(width: resolved.notchWidth, height: resolved.notchHeight)
                        .offset(x: pad + trackWidth * CGFloat(midRatio) - resolved.notchWidth / 2)
                }

                Circle()
                    .fill(brush(resolved.thumbFill, resolved.thumbGradient))
                    .overlay(
                        Circle().stroke(resolved.thumbBorder, lineWidth: resolved.thumbBorderWidth)
                    )
                    .shadow(
                        color: resolved.thumbShadow?.color ?? .clear,
                        radius: resolved.thumbShadow?.radius ?? 0,
                        x: resolved.thumbShadow?.x ?? 0,
                        y: resolved.thumbShadow?.y ?? 0
                    )
                    .frame(width: thumbDiameter, height: thumbDiameter)
                    .offset(x: thumbX - thumbDiameter / 2)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .contentShape(Rectangle())
            .gesture(
                DragGesture(minimumDistance: 0)
                    .onChanged { gesture in
                        dragging = true
                        update(
                            x: gesture.location.x,
                            pad: pad,
                            trackWidth: trackWidth,
                            span: span
                        )
                    }
                    .onEnded { _ in
                        dragging = false
                        onEditingFinished?()
                    }
            )
        }
        .frame(height: resolved.height)
        .animation(resolvedAnimation, value: dragging)
        .accessibilityElement()
        .accessibilityLabel(Text(accessibilityLabel ?? ""))
        .accessibilityValue(Text(String(format: "%.2f", value)))
        .accessibilityAdjustableAction { direction in
            let safeStep = max(step, 0.01)
            switch direction {
            case .increment:
                value = min(value + safeStep, range.upperBound)
            case .decrement:
                value = max(value - safeStep, range.lowerBound)
            @unknown default:
                break
            }
        }
    }

    private func update(x: CGFloat, pad: CGFloat, trackWidth: CGFloat, span: Double) {
        let fraction = min(max((Double(x - pad)) / Double(trackWidth), 0.0), 1.0)
        let raw = range.lowerBound + fraction * span
        let safeStep = max(step, 0.01)
        let snapped = (raw / safeStep).rounded() * safeStep
        value = min(max(snapped, range.lowerBound), range.upperBound)
    }

    private func brush(_ solid: Color, _ gradient: [Color]) -> AnyShapeStyle {
        if gradient.count >= 2 {
            return AnyShapeStyle(
                LinearGradient(colors: gradient, startPoint: .topLeading, endPoint: .bottomTrailing)
            )
        }
        return AnyShapeStyle(solid)
    }
}
