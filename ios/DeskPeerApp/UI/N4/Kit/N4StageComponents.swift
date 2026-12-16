import DeskPeerCore
import SwiftUI
import UIKit

/// Obsidian adaptive drawer for remote sessions:
/// - Landscape: right slide-over drawer (M04/M05)
/// - Portrait: bottom sheet overlay
struct N4StageAdaptiveDrawer<Content: View>: View {
    @Environment(\.n4Palette) private var n4
    @Environment(\.accessibilityReduceMotion) private var reducedMotion
    let visible: Bool
    let landscape: Bool
    let title: String
    let onDismiss: () -> Void
    @ViewBuilder var content: () -> Content

    var body: some View {
        ZStack(alignment: landscape ? .trailing : .bottom) {
            if visible {
                n4.videoCanvasBg.opacity(0.56)
                    .ignoresSafeArea()
                    .onTapGesture(perform: onDismiss)
                    .transition(.opacity)

                let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusXl, style: .continuous)
                VStack(alignment: .leading, spacing: N4TokensGen.spaceS3) {
                    HStack {
                        Text(title)
                            .font(.system(size: N4TokensGen.textMd, weight: .semibold))
                            .foregroundStyle(n4.stageText)
                        Spacer()
                        Button(action: onDismiss) {
                            Image(systemName: "xmark")
                                .font(.system(size: 14, weight: .semibold))
                                .foregroundStyle(n4.stageMuted)
                                .frame(width: 32, height: 32)
                                .background(n4.stageRaised, in: Circle())
                        }
                        .buttonStyle(.plain)
                    }
                    Rectangle().fill(n4.stageBorder).frame(height: 1)
                    ScrollView {
                        content()
                    }
                }
                .padding(N4TokensGen.spaceS4)
                .frame(maxWidth: landscape ? 390 : .infinity, maxHeight: landscape ? .infinity : 460)
                .background(n4.stageSurface, in: shape)
                .overlay(shape.stroke(n4.chamferGradient(n4.chamferStage), lineWidth: n4.rimWidth))
                .padding(landscape ? EdgeInsets(top: 8, leading: 0, bottom: 8, trailing: 8) : EdgeInsets(top: 0, leading: 8, bottom: 8, trailing: 8))
                .transition(landscape ? .move(edge: .trailing) : .move(edge: .bottom))
            }
        }
        .animation(N4Motion.sideSheet(reduced: reducedMotion), value: visible)
    }
}

struct N4StageChip: View {
    @Environment(\.n4Palette) private var n4
    let label: String
    let selected: Bool
    var disabled: Bool = false
    let action: () -> Void

    var body: some View {
        let activeSelected = selected && !disabled
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        Button(action: action) {
            Text(label)
                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                .foregroundStyle(activeSelected ? n4.stageAccent : (disabled ? n4.stageMuted : n4.stageText))
                .lineLimit(1)
                .minimumScaleFactor(0.8)
                .frame(maxWidth: .infinity, minHeight: 38)
                .padding(.horizontal, N4TokensGen.spaceS2)
                .background(activeSelected ? n4.stageAccent.opacity(0.18) : n4.stageRaised, in: shape)
                .overlay(shape.stroke(activeSelected ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .opacity(disabled ? 0.45 : 1)
    }
}

private final class SplitDeckDragState {
    var last: CGSize = .zero
}

/// M06-3 Portrait One-Handed Split Thumb Trackpad Deck for iOS.
struct N4PortraitSplitDeck: View {
    @Environment(\.n4Palette) private var n4
    let sensitivity: Double
    let hapticEnabled: Bool
    let dragLocked: Bool
    let canControlMouse: Bool
    let onMoveDelta: (_ dxNorm: Double, _ dyNorm: Double) -> Void
    let onScroll: (_ dy: Int) -> Void
    let onLeftClick: () -> Void
    let onRightClick: () -> Void
    let onToggleDragLock: () -> Void

    @State private var dragState = SplitDeckDragState()

    var body: some View {
        let padShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusLg, style: .continuous)
        let btnShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)

        VStack(spacing: N4TokensGen.spaceS2) {
            GeometryReader { geo in
                ZStack {
                    padShape.fill(n4.stageRaised)
                    padShape.stroke(n4.stageBorder, lineWidth: 1)
                    VStack(spacing: 4) {
                        Text(L10n.t("单手触控舱"))
                            .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                            .foregroundStyle(n4.stageText)
                        Text(L10n.t("单指移动 · 轻点左键 · 右侧按钮滚轮与拖拽锁"))
                            .font(.system(size: N4TokensGen.textXs))
                            .foregroundStyle(n4.stageMuted)
                    }
                    .allowsHitTesting(false)
                }
                .contentShape(Rectangle())
                .gesture(
                    DragGesture(minimumDistance: 0)
                        .onChanged { value in
                            guard canControlMouse else { return }
                            let dx = value.translation.width - dragState.last.width
                            let dy = value.translation.height - dragState.last.height
                            dragState.last = value.translation
                            let (dxNorm, dyNorm) = TouchGestureMath.splitDeckNormalizedDelta(
                                dxPt: Double(dx),
                                dyPt: Double(dy),
                                padWidthPt: Double(geo.size.width),
                                padHeightPt: Double(geo.size.height),
                                sensitivity: sensitivity
                            )
                            onMoveDelta(dxNorm, dyNorm)
                        }
                        .onEnded { value in
                            let moved = hypot(value.translation.width, value.translation.height)
                            dragState.last = .zero
                            if canControlMouse && moved < 10 {
                                if hapticEnabled { UIImpactFeedbackGenerator(style: .light).impactOccurred() }
                                onLeftClick()
                            }
                        }
                )
            }
            .frame(height: 146)

            HStack(spacing: N4TokensGen.spaceS2) {
                deckButton(title: L10n.t("左键"), active: false, shape: btnShape) {
                    if hapticEnabled { UIImpactFeedbackGenerator(style: .light).impactOccurred() }
                    onLeftClick()
                }
                deckButton(title: dragLocked ? L10n.t("已锁拖拽") : L10n.t("拖拽锁"), active: dragLocked, shape: btnShape) {
                    if hapticEnabled { UIImpactFeedbackGenerator(style: .medium).impactOccurred() }
                    onToggleDragLock()
                }
                N4HoldScrollDeckButton(
                    title: L10n.t("滚↑"),
                    direction: 1,
                    enabled: canControlMouse,
                    hapticEnabled: hapticEnabled,
                    shape: btnShape,
                    onScrollDelta: onScroll
                )
                N4HoldScrollDeckButton(
                    title: L10n.t("滚↓"),
                    direction: -1,
                    enabled: canControlMouse,
                    hapticEnabled: hapticEnabled,
                    shape: btnShape,
                    onScrollDelta: onScroll
                )
                deckButton(title: L10n.t("右键"), active: false, shape: btnShape) {
                    if hapticEnabled { UIImpactFeedbackGenerator(style: .medium).impactOccurred() }
                    onRightClick()
                }
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageSurface)
        .overlay(Rectangle().fill(n4.stageBorder).frame(height: 1), alignment: .top)
    }

    private func deckButton(title: String, active: Bool, shape: RoundedRectangle, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(active ? n4.stageAccent : n4.stageText)
                .lineLimit(1)
                .frame(maxWidth: .infinity, minHeight: 42)
                .background(active ? n4.stageAccent.opacity(0.18) : n4.stageRaised, in: shape)
                .overlay(shape.stroke(active ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .disabled(!canControlMouse)
    }
}

private struct N4HoldRepeatButtonStyle: ButtonStyle {
    let onPressedChanged: (Bool) -> Void

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .onChange(of: configuration.isPressed) { pressed in
                onPressedChanged(pressed)
            }
    }
}

private struct N4HoldScrollDeckButton: View {
    @Environment(\.n4Palette) private var n4
    let title: String
    let direction: Int
    let enabled: Bool
    let hapticEnabled: Bool
    let shape: RoundedRectangle
    let onScrollDelta: (Int) -> Void

    @State private var holding = false
    @State private var holdFired = false
    @State private var lastHoldEndedAt: TimeInterval = 0
    @State private var holdTask: Task<Void, Never>?

    var body: some View {
        Button {
            if holdFired || ProcessInfo.processInfo.systemUptime - lastHoldEndedAt < 0.15 {
                holdFired = false
                return
            }
            onScrollDelta(direction * ScrollHoldPolicy.tapDelta)
        } label: {
            Text(title)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(holding ? n4.stageAccent : n4.stageText)
                .lineLimit(1)
                .frame(maxWidth: .infinity, minHeight: 42)
                .background(holding ? n4.stageAccent.opacity(0.18) : n4.stageRaised, in: shape)
                .overlay(shape.stroke(holding ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(N4HoldRepeatButtonStyle { pressed in
            if pressed && enabled {
                startHold()
            } else {
                stopHold()
            }
        })
        .disabled(!enabled)
        .onChange(of: enabled) { isEnabled in
            if !isEnabled {
                stopHold()
                holdFired = false
            }
        }
        .onDisappear {
            stopHold()
            holdFired = false
        }
    }

    private func startHold() {
        holdTask?.cancel()
        holdFired = false
        holdTask = Task { @MainActor in
            try? await Task.sleep(nanoseconds: ScrollHoldPolicy.initialDelayMs * 1_000_000)
            guard !Task.isCancelled, enabled else { return }
            holdFired = true
            holding = true
            if hapticEnabled { UIImpactFeedbackGenerator(style: .light).impactOccurred() }
            var tick = 0
            while !Task.isCancelled && enabled {
                onScrollDelta(ScrollHoldPolicy.repeatDelta(direction: direction, tickIndex: tick))
                tick += 1
                try? await Task.sleep(nanoseconds: ScrollHoldPolicy.repeatIntervalMs * 1_000_000)
            }
            holding = false
        }
    }

    private func stopHold() {
        let wasHeld = holding || holdFired
        holdTask?.cancel()
        holdTask = nil
        holding = false
        holdFired = false
        if wasHeld {
            lastHoldEndedAt = ProcessInfo.processInfo.systemUptime
        }
    }
}
