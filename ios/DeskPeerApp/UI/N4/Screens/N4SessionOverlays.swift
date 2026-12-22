import DeskPeerCore
import SwiftUI

/// Leaf-subscribes to SessionTelemetryStore so 60fps stats never rebuild N4SessionView (L-021).
struct N4SessionTopHud: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var telemetry: SessionTelemetryStore
    let targetName: String
    let isViewOnly: Bool
    let onDisconnect: () -> Void

    var body: some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            Circle().fill(n4.stageAccent).frame(width: 8, height: 8)
            Text(targetName)
                .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                .foregroundStyle(n4.stageText)
                .lineLimit(1)
                .frame(maxWidth: 140, alignment: .leading)
            let rtt = telemetry.rttMs.map { " · \($0)ms" } ?? ""
            let fps = telemetry.fps.map { " · \($0)fps" } ?? ""
            Text("\(telemetry.pathLabel)\(rtt)\(fps)")
                .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                .foregroundStyle(n4.stageAccent)
            if isViewOnly {
                Image(systemName: "eye.fill")
                    .font(.system(size: 12))
                    .foregroundStyle(n4.stageWarning)
            }
            Button(action: onDisconnect) {
                Image(systemName: "power")
                    .font(.system(size: 13, weight: .bold))
                    .foregroundStyle(n4.stageDanger)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 5)
                    .background(n4.stageDanger.opacity(0.2), in: Capsule())
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 7)
        .background(n4.stageSurface.opacity(0.94), in: Capsule())
        .overlay(Capsule().stroke(n4.stageBorder, lineWidth: 1))
    }
}

struct N4SessionShortcutStrip: View {
    @Environment(\.n4Palette) private var n4
    /// Host OS ("windows" / "darwin" / "linux"); drives Cmd vs Ctrl combos.
    let targetPlatform: String
    let onSendShortcut: ([String], String) -> Void

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                ForEach(InputMappings.quickStrip(forPlatform: targetPlatform)) { item in
                    pill(item.label) { onSendShortcut(item.modifiers, item.key) }
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 2)
        }
    }

    private func pill(_ title: String, action: @escaping () -> Void) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Button(action: action) {
            Text(title)
                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                .foregroundStyle(n4.stageText)
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(n4.stageSurface.opacity(0.94), in: shape)
                .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}

struct N4SessionToolRail: View {
    @Environment(\.n4Palette) private var n4
    let chrome: SessionChromeSnapshot
    let pointerMode: PointerControlMode
    let isLandscape: Bool
    let portraitSplitDeck: Bool
    let onTogglePointerMode: () -> Void
    let onToggleSplitDeck: () -> Void
    let onToggleOrientation: () -> Void
    let onToggleRotationLock: () -> Void
    let rotationLocked: Bool
    let onShowAllWindows: () -> Void
    let onShowDesktop: () -> Void
    let onKeyboard: () -> Void
    let onFiles: () -> Void
    let onMonitor: () -> Void
    let onQuality: () -> Void
    let onGestures: () -> Void
    let onDisconnect: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusLg, style: .continuous)
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: N4TokensGen.spaceS1) {
                if chrome.permissions.mouse {
                    railBtn(
                        title: pointerMode.isVirtualMouse ? L10n.t("指针") : L10n.t("触控"),
                        icon: pointerMode.isVirtualMouse ? "cursorarrow" : "hand.point.up.left",
                        active: pointerMode.isVirtualMouse,
                        action: onTogglePointerMode
                    )
                }
                if !isLandscape && chrome.permissions.mouse {
                    railBtn(title: L10n.t("分屏舱"), icon: "rectangle.split.1x2", active: portraitSplitDeck, action: onToggleSplitDeck)
                }
                if chrome.permissions.keyboard {
                    railBtn(title: L10n.t("展开所有窗口"), icon: "rectangle.3.group", active: false, action: onShowAllWindows)
                    railBtn(title: L10n.t("显示桌面"), icon: "menubar.dock.rectangle", active: false, action: onShowDesktop)
                    railBtn(title: L10n.t("键盘"), icon: "keyboard", active: false, action: onKeyboard)
                }
                railBtn(title: L10n.t("旋屏"), icon: "rotate.right", active: false, action: onToggleOrientation)
                railBtn(
                    title: rotationLocked ? L10n.t("解除旋转锁定") : L10n.t("锁定旋转"),
                    icon: rotationLocked ? "lock.rotation" : "lock.open.rotation",
                    active: rotationLocked,
                    action: onToggleRotationLock
                )
                if chrome.permissions.files {
                    railBtn(title: L10n.t("文件"), icon: "folder", active: false, action: onFiles)
                }
                if !chrome.monitors.isEmpty {
                    railBtn(title: L10n.t("屏幕"), icon: "display", active: false, action: onMonitor)
                }
                railBtn(title: L10n.t("画质"), icon: "slider.horizontal.3", active: false, action: onQuality)
                railBtn(title: L10n.t("手势"), icon: "questionmark.circle", active: false, action: onGestures)
                railBtn(title: L10n.t("断开"), icon: "power", active: false, danger: true, action: onDisconnect)
            }
            .padding(.horizontal, N4TokensGen.spaceS2)
            .padding(.vertical, 6)
        }
        .background(n4.stageSurface.opacity(0.94), in: shape)
        .overlay(shape.stroke(n4.stageBorder, lineWidth: 1))
        .padding(.horizontal, N4TokensGen.spaceS3)
    }

    private func railBtn(title: String, icon: String, active: Bool, danger: Bool = false, action: @escaping () -> Void) -> some View {
        let fg: Color = danger ? n4.stageDanger : (active ? n4.stageAccent : n4.stageText)
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return Button(action: action) {
            VStack(spacing: 3) {
                Image(systemName: icon)
                    .font(.system(size: 15, weight: .medium))
                Text(title)
                    .font(.system(size: N4TokensGen.textXs))
                    .lineLimit(1)
            }
            .foregroundStyle(fg)
            .frame(minWidth: 52, minHeight: 44)
            .padding(.horizontal, 6)
            .background(active ? n4.stageAccent.opacity(0.16) : n4.stageRaised, in: shape)
        }
        .buttonStyle(.plain)
    }
}

/// M03 Zoom Stepper Pill (- 1.5x +); observes only discrete `zoomBucket`/`isZoomed`.
struct N4ZoomStepperPill: View {
    @Environment(\.n4Palette) private var n4
    @ObservedObject var viewportStore: SessionViewportOverlayStore
    let controlsVisible: Bool

    var body: some View {
        if viewportStore.isZoomed || controlsVisible {
            let zoom = viewportStore.zoomDisplayValue
            VStack {
                Spacer()
                HStack {
                    Spacer()
                    HStack(spacing: 2) {
                        Button { viewportStore.stepZoom(viewportStore.zoomScale - 0.5) } label: {
                            Image(systemName: "minus").font(.system(size: 13, weight: .semibold)).foregroundStyle(n4.stageText).frame(width: 30, height: 30)
                        }.buttonStyle(.plain)
                        Button { viewportStore.stepZoom(viewportStore.isZoomed ? 1.0 : 2.0) } label: {
                            Text(String(format: "%.1fx", zoom))
                                .font(.system(size: N4TokensGen.textXs, weight: .semibold, design: .monospaced))
                                .foregroundStyle(viewportStore.isZoomed ? n4.stageAccent : n4.stageText)
                                .padding(.horizontal, 6)
                        }.buttonStyle(.plain)
                        Button { viewportStore.stepZoom(viewportStore.zoomScale + 0.5) } label: {
                            Image(systemName: "plus").font(.system(size: 13, weight: .semibold)).foregroundStyle(n4.stageText).frame(width: 30, height: 30)
                        }.buttonStyle(.plain)
                    }
                    .padding(.horizontal, 4).padding(.vertical, 3)
                    .background(n4.stageSurface.opacity(0.94), in: Capsule())
                    .overlay(Capsule().stroke(n4.stageBorder, lineWidth: 1))
                    .padding(.trailing, 14).padding(.bottom, controlsVisible ? 124 : 14)
                }
            }
        }
    }
}

struct N4FloatingDockOverlay: View {
    @Environment(\.n4Palette) private var n4
    @Environment(\.accessibilityReduceMotion) private var reducedMotion
    @Binding var onRightEdge: Bool
    @Binding var yFraction: Double
    let controlsVisible: Bool
    let keyboardOpen: Bool
    let keyboardAllowed: Bool
    let dimmed: Bool
    let onToggleControls: () -> Void
    let onToggleKeyboard: () -> Void

    @State private var dragOffset: CGSize = .zero
    @State private var isDragging = false

    var body: some View {
        GeometryReader { geo in
            let dockW: Double = 46
            let dockH: Double = keyboardAllowed ? 94 : 48
            let margin = Double(N4MotionTokensGen.dockEdgeMargin)
            let anchor = FloatingDockMath.DockAnchor(onRightEdge: onRightEdge, yFraction: yFraction)
            let base = FloatingDockMath.anchorToOffset(
                anchor: anchor, containerWidth: Double(geo.size.width), containerHeight: Double(geo.size.height),
                dockWidth: dockW, dockHeight: dockH, insetLeft: Double(geo.safeAreaInsets.leading),
                insetTop: Double(geo.safeAreaInsets.top), insetRight: Double(geo.safeAreaInsets.trailing),
                insetBottom: Double(geo.safeAreaInsets.bottom), margin: margin
            )
            let curX = base.x + Double(dragOffset.width)
            let curY = base.y + Double(dragOffset.height)

            VStack(spacing: 6) {
                Button(action: onToggleControls) {
                    Image(systemName: controlsVisible ? "xmark" : "slider.horizontal.3")
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(controlsVisible ? n4.stageAccent : n4.stageText)
                        .frame(width: 36, height: 36)
                        .background(controlsVisible ? n4.stageAccent.opacity(0.2) : n4.stageRaised, in: Circle())
                }
                .buttonStyle(.plain)

                if keyboardAllowed {
                    Button(action: onToggleKeyboard) {
                        Image(systemName: keyboardOpen ? "keyboard.chevron.compact.down" : "keyboard")
                            .font(.system(size: 15, weight: .medium))
                            .foregroundStyle(keyboardOpen ? n4.stageAccent : n4.stageText)
                            .frame(width: 36, height: 36)
                            .background(keyboardOpen ? n4.stageAccent.opacity(0.2) : n4.stageRaised, in: Circle())
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 5)
            .padding(.vertical, 6)
            .background(n4.stageSurface.opacity(0.94), in: Capsule())
            .overlay(Capsule().stroke(n4.stageBorder, lineWidth: 1))
            .opacity((dimmed && !isDragging) ? N4MotionTokensGen.dockIdleAlpha : N4MotionTokensGen.dockActiveAlpha)
            .position(x: curX + dockW / 2.0, y: curY + dockH / 2.0)
            .gesture(
                DragGesture()
                    .onChanged { value in
                        isDragging = true
                        dragOffset = value.translation
                    }
                    .onEnded { value in
                        let snapped = FloatingDockMath.snapToEdge(
                            x: base.x + Double(value.translation.width), y: base.y + Double(value.translation.height),
                            containerWidth: Double(geo.size.width), containerHeight: Double(geo.size.height),
                            dockWidth: dockW, dockHeight: dockH, insetLeft: Double(geo.safeAreaInsets.leading),
                            insetTop: Double(geo.safeAreaInsets.top), insetRight: Double(geo.safeAreaInsets.trailing),
                            insetBottom: Double(geo.safeAreaInsets.bottom), margin: margin
                        )
                        withAnimation(N4Motion.dockSnap(reduced: reducedMotion)) {
                            onRightEdge = snapped.onRightEdge
                            yFraction = snapped.yFraction
                            dragOffset = .zero
                            isDragging = false
                        }
                    }
            )
            .animation(N4Motion.dockSnap(reduced: reducedMotion), value: onRightEdge)
        }
    }
}

struct N4SessionLifecycleOverlay: View {
    @Environment(\.n4Palette) private var n4
    let chrome: SessionChromeSnapshot
    let onRetryWithTurn: () -> Void
    let onExit: () -> Void

    var body: some View {
        let isTerminal = chrome.phase == .error || chrome.phase == .ended
        let cardShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusXl, style: .continuous)

        ZStack {
            n4.stageBg.opacity(0.92).ignoresSafeArea()
            VStack(spacing: N4TokensGen.spaceS3) {
                if !isTerminal {
                    ProgressView()
                        .tint(n4.stageAccent)
                        .scaleEffect(1.2)
                    Text(phaseTitle)
                        .font(.system(size: N4TokensGen.textLg, weight: .bold))
                        .foregroundStyle(n4.stageText)
                        .multilineTextAlignment(.center)
                    Text((chrome.warning?.isEmpty == false ? chrome.warning : nil) ?? chrome.statusDetail)
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(chrome.warning?.isEmpty == false ? n4.stageWarning : n4.stageMuted)
                        .multilineTextAlignment(.center)
                    let cancelShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
                    Button(action: onExit) {
                        Text(L10n.t("取消连接"))
                            .font(.system(size: N4TokensGen.textBase, weight: .semibold))
                            .foregroundStyle(n4.stageText)
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .background(n4.stageRaised, in: cancelShape)
                            .overlay(cancelShape.stroke(n4.stageBorder, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                } else {
                    let isErr = chrome.phase == .error
                    Image(systemName: isErr ? "exclamationmark.triangle.fill" : "checkmark.circle.fill")
                        .font(.system(size: 32))
                        .foregroundStyle(isErr ? n4.stageDanger : n4.stageAccent)
                    Text(terminalTitle(isError: isErr))
                        .font(.system(size: N4TokensGen.textLg, weight: .bold))
                        .foregroundStyle(n4.stageText)
                    Text(chrome.error ?? chrome.statusDetail)
                        .font(.system(size: N4TokensGen.textSm))
                        .foregroundStyle(n4.stageMuted)
                        .multilineTextAlignment(.center)

                    if isErr && chrome.canRetryWithTurn {
                        let btnShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
                        Button(action: onRetryWithTurn) {
                            HStack(spacing: 8) {
                                Image(systemName: "arrow.triangle.2.circlepath")
                                Text(L10n.t("切换 TURN 中继重试"))
                                    .font(.system(size: N4TokensGen.textBase, weight: .bold))
                            }
                            .foregroundStyle(n4.stageAccentText)
                            .frame(maxWidth: .infinity, minHeight: 46)
                            .background(n4.stageAccent, in: btnShape)
                        }
                        .buttonStyle(.plain)
                    }

                    let backShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
                    Button(action: onExit) {
                        Text(L10n.t("返回设备列表"))
                            .font(.system(size: N4TokensGen.textBase, weight: .semibold))
                            .foregroundStyle(n4.stageText)
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .background(n4.stageRaised, in: backShape)
                            .overlay(backShape.stroke(n4.stageBorder, lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(N4TokensGen.spaceS5)
            .frame(maxWidth: 420)
            .background(n4.stageSurface, in: cardShape)
            .overlay(cardShape.stroke(n4.stageBorder, lineWidth: 1))
            .padding(N4TokensGen.spaceS4)
        }
    }

    private func terminalTitle(isError: Bool) -> String {
        if chrome.agentMode { return isError ? L10n.t("Agent CLI 连接中断或未建立") : L10n.t("Agent CLI 会话已结束") }
        if chrome.filesMode { return isError ? L10n.t("文件传输连接中断或未建立") : L10n.t("文件传输会话已结束") }
        if chrome.shellMode { return isError ? L10n.t("远程 Shell 连接中断或未建立") : L10n.t("远程 Shell 会话已结束") }
        return isError ? L10n.t("连接中断或未建立") : L10n.t("远程会话已结束")
    }

    private var phaseTitle: String {
        switch chrome.phase {
        case .waitingApproval:
            if chrome.agentMode { return L10n.t("等待对方允许 Agent CLI 接入") }
            if chrome.filesMode { return L10n.t("等待对方允许文件传输接入") }
            if chrome.shellMode { return L10n.t("等待对方允许远程 Shell 接入") }
            return L10n.t("等待对方电脑确认")
        case .negotiating:
            if chrome.agentMode { return L10n.t("正在建立 Agent CLI 安全通道") }
            if chrome.filesMode { return L10n.t("正在建立文件传输安全通道") }
            if chrome.shellMode { return L10n.t("正在建立远程 Shell 安全通道") }
            return L10n.t("正在建立安全媒体通道")
        default:
            if chrome.agentMode { return L10n.t("正在连接远程 Agent CLI…") }
            if chrome.filesMode { return L10n.t("正在连接文件传输…") }
            if chrome.shellMode { return L10n.t("正在连接远程 Shell…") }
            return L10n.t("正在恢复安全会话…")
        }
    }
}
