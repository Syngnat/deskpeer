import DeskPeerCore
import SwiftUI
import UIKit

/// Native UIKit multi-touch hold pad (`isExclusiveTouch = false`, `isMultipleTouchEnabled = true`)
/// so holding Left/Right in the landscape side black bar works simultaneously with dragging on
/// `MetalVideoView` and ALWAYS releases on `touchesCancelled` / view teardown.
struct EdgeMouseHoldTouchSurface: UIViewRepresentable {
    let onPressChanged: (Bool) -> Void

    func makeUIView(context: Context) -> HoldTouchUIView {
        let view = HoldTouchUIView()
        view.backgroundColor = .clear
        view.isMultipleTouchEnabled = true
        view.isExclusiveTouch = false
        view.onPressChanged = onPressChanged
        return view
    }

    func updateUIView(_ uiView: HoldTouchUIView, context: Context) {
        uiView.onPressChanged = onPressChanged
    }

    static func dismantleUIView(_ uiView: HoldTouchUIView, coordinator: ()) {
        uiView.releaseIfNeeded()
    }

    final class HoldTouchUIView: UIView {
        var onPressChanged: ((Bool) -> Void)?
        private var activeTouches = Set<UITouch>()

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
            let wasEmpty = activeTouches.isEmpty
            activeTouches.formUnion(touches)
            if wasEmpty && !activeTouches.isEmpty {
                onPressChanged?(true)
            }
        }

        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
            activeTouches.subtract(touches)
            if activeTouches.isEmpty {
                onPressChanged?(false)
            }
        }

        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
            activeTouches.subtract(touches)
            if activeTouches.isEmpty {
                onPressChanged?(false)
            }
        }

        func releaseIfNeeded() {
            guard !activeTouches.isEmpty else { return }
            activeTouches.removeAll()
            onPressChanged?(false)
        }
    }
}

/// 12T Minimal-style landscape side-edge capsule (inside the left black bar by default)
/// providing press-and-hold Left and Right mouse buttons for two-handed dragging.
struct SessionEdgeMouseHoldBar: View {
    let onLeftEdge: Bool
    let leftHeld: Bool
    let rightHeld: Bool
    let hapticEnabled: Bool
    let onLeftPressChanged: (Bool) -> Void
    let onRightPressChanged: (Bool) -> Void

    @Environment(\.deskPeerPalette) private var p

    var body: some View {
        let anyHeld = leftHeld || rightHeld
        VStack(spacing: 5) {
            holdKey(
                title: L10n.t("左键"),
                held: leftHeld,
                accessibilityLabel: L10n.t("按住鼠标左键"),
                hapticStyle: .light,
                onPressChanged: onLeftPressChanged
            )
            Rectangle()
                .fill(p.stageBorder)
                .frame(width: 24, height: 1)
            holdKey(
                title: L10n.t("右键"),
                held: rightHeld,
                accessibilityLabel: L10n.t("按住鼠标右键"),
                hapticStyle: .medium,
                onPressChanged: onRightPressChanged
            )
        }
        .padding(.horizontal, 4)
        .padding(.vertical, 6)
        .background(
            Capsule()
                .fill(p.stageSurface.opacity(0.94))
                .overlay(Capsule().stroke(anyHeld ? p.stageAccent : p.stageBorder, lineWidth: 1.5))
                .shadow(color: Color.black.opacity(p.dark ? 0.45 : 0.16), radius: 8, y: 4)
        )
        .padding(onLeftEdge ? .leading : .trailing, 10)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: onLeftEdge ? .leading : .trailing)
        .onDisappear {
            if leftHeld { onLeftPressChanged(false) }
            if rightHeld { onRightPressChanged(false) }
        }
    }

    private func holdKey(
        title: String,
        held: Bool,
        accessibilityLabel: String,
        hapticStyle: UIImpactFeedbackGenerator.FeedbackStyle,
        onPressChanged: @escaping (Bool) -> Void
    ) -> some View {
        let shape = RoundedRectangle(cornerRadius: 18, style: .continuous)
        return ZStack {
            VStack(spacing: 2) {
                Circle()
                    .fill(held ? p.stageAccentText : p.stageAccent.opacity(0.72))
                    .frame(width: 5, height: 5)
                Text(L10n.t("按住"))
                    .font(.system(size: 12, weight: .medium))
                    .foregroundColor(held ? p.stageAccentText.opacity(0.88) : p.stageMuted)
                    .lineLimit(1)
                Text(title)
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundColor(held ? p.stageAccentText : p.stageText)
                    .lineLimit(1)
            }
            .frame(width: 42, height: 54)
            .background(
                shape
                    .fill(held ? p.stageAccent : p.stageRaised)
                    .overlay(shape.stroke(held ? p.stageAccent : p.stageBorder, lineWidth: 1))
            )

            EdgeMouseHoldTouchSurface { pressed in
                if pressed && hapticEnabled {
                    UIImpactFeedbackGenerator(style: hapticStyle).impactOccurred()
                }
                onPressChanged(pressed)
            }
            .frame(width: 42, height: 54)
        }
        .accessibilityLabel(accessibilityLabel)
        .accessibilityValue(held ? L10n.t("已按下") : L10n.t("未按下"))
    }
}
