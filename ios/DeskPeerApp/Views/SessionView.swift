import SwiftUI
import UIKit
import DeskPeerCore

struct SessionView: View {
    let engine: WebRTCSessionEngine
    @ObservedObject var chromeStore: SessionChromeStore
    let telemetry: SessionTelemetryStore
    let vm: AppViewModel

    @Environment(\.deskPeerPalette) private var p
    @Environment(\.scenePhase) private var scenePhase

    @State private var pointerMode: PointerControlMode = .default
    @State private var sensitivity: Double
    @State private var hapticEnabled: Bool
    @State private var showMouseButtons = true
    @State private var showEdgeMouseButtons = true
    @State private var leftDragLocked = false
    @State private var leftPadHeld = false
    @State private var leftEdgeHeld = false
    @State private var rightEdgeHeld = false
    @State private var viewportStore = SessionViewportOverlayStore()
    @State private var sessionOrientation: SessionOrientation = .default
    @State private var controlsVisible = false
    @State private var keyboardOpen = false
    @State private var activeModifiers: Set<String> = []
    @State private var showMonitors = false
    @State private var showQuality = false
    @State private var showGestures = false
    @State private var showFileManager = false
    @State private var showGripHint = true

    @State private var dockOnRight = true
    @State private var dockYFraction = 0.42
    @State private var dockIdle = false
    @State private var dockTouchSeq = 0

    init(
        engine: WebRTCSessionEngine,
        chromeStore: SessionChromeStore,
        telemetry: SessionTelemetryStore,
        vm: AppViewModel,
        initialSensitivity: Double,
        initialHaptics: Bool
    ) {
        self.engine = engine
        self.chromeStore = chromeStore
        self.telemetry = telemetry
        self.vm = vm
        self._sensitivity = State(initialValue: initialSensitivity)
        self._hapticEnabled = State(initialValue: initialHaptics)
    }

    var body: some View {
        let state = chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
        let isVideoStage = state.phase == .connected && !state.filesMode && !state.shellMode && !state.headlessMode
        GeometryReader { proxy in
            let effectiveLandscape = sessionOrientation.isEffectivelyLandscape(viewportIsLandscape: proxy.size.width > proxy.size.height)
            ZStack {
                (isVideoStage ? p.videoCanvasBg : p.stageBlack).ignoresSafeArea()

                if state.phase == .connected {
                    if state.filesMode {
                        ClassicFileManagerView(
                            presentation: .standalone,
                            engine: engine,
                            chromeStore: chromeStore,
                            fileStore: vm.sessionFileManagerStore,
                            telemetry: telemetry,
                            onRetryWithTurn: { Task { await vm.retrySessionWithTurn() } },
                            onDisconnect: { vm.disconnectSession() }
                        )
                    } else if state.shellMode || state.headlessMode {
                        TerminalSessionView(
                            engine: engine,
                            state: engine.state,
                            terminalStore: vm.sessionTerminalStore,
                            telemetry: telemetry,
                            onDisconnect: { vm.disconnectSession() }
                        )
                    } else {
                        connectedStage(state: state, isLandscape: effectiveLandscape)
                    }
                } else {
                    connectingStage(state: state)
                }
            }
            .sheet(isPresented: $showGestures) {
                GestureGuideSheet(
                    pointerMode: $pointerMode,
                    showMouseButtons: $showMouseButtons,
                    showEdgeMouseButtons: $showEdgeMouseButtons,
                    autoRotate: Binding(
                        get: { sessionOrientation.isAuto },
                        set: { sessionOrientation = sessionOrientation.withAutoRotate($0, currentlyLandscape: effectiveLandscape) }
                    ),
                    initialSensitivity: sensitivity,
                    hapticsEnabled: $hapticEnabled,
                    onSensitivityChange: {
                        sensitivity = $0
                        vm.setTrackpadSensitivity($0)
                    },
                    onHapticsChange: {
                        hapticEnabled = $0
                        vm.setHapticFeedback($0)
                    }
                )
                .environment(\.deskPeerPalette, p)
            }
        }
        .preferredColorScheme(p.dark ? .dark : .light)
        .statusBarHidden(state.phase == .connected && !state.shellMode && !state.headlessMode && !state.filesMode && !controlsVisible && !showFileManager)
        .onAppear {
            if state.shellMode || state.headlessMode || state.filesMode {
                AppOrientationController.shared.resetToDefault()
            } else {
                AppOrientationController.shared.apply(sessionOrientation: sessionOrientation)
                engine.setHideRemoteCursor(pointerMode.isVirtualMouse)
            }
        }
        .onChange(of: state.shellMode || state.headlessMode || state.filesMode) { isNonVideo in
            if isNonVideo {
                AppOrientationController.shared.resetToDefault()
            }
        }
        .onChange(of: sessionOrientation) { newOrientation in
            AppOrientationController.shared.apply(sessionOrientation: newOrientation)
        }
        .onDisappear {
            releaseVirtualMousePressesIfNeeded()
            AppOrientationController.shared.resetToDefault()
        }
        .onChange(of: pointerMode) { newMode in
            releaseVirtualMousePressesIfNeeded()
            engine.setHideRemoteCursor(newMode.isVirtualMouse)
        }
        .onChange(of: showMouseButtons) { visible in
            if !visible {
                releaseVirtualMousePressesIfNeeded()
            }
        }
        .onChange(of: keyboardOpen) { open in
            if open {
                releaseVirtualMousePressesIfNeeded()
            }
        }
        .onChange(of: state.permissions.mouse) { canMouse in
            if !canMouse {
                releaseVirtualMousePressesIfNeeded()
            }
        }
        .onChange(of: state.phase) { phase in
            if phase != .connected {
                releaseVirtualMousePressesIfNeeded()
            }
        }
        .onChange(of: scenePhase) { newPhase in
            engine.setBackgrounded(newPhase != .active)
        }
        .task(id: state.phase == .connected) {
            guard state.phase == .connected, showGripHint else { return }
            try? await Task.sleep(nanoseconds: 5_500_000_000)
            if !Task.isCancelled {
                withAnimation(.easeOut(duration: 0.35)) {
                    showGripHint = false
                }
            }
        }
        .onChange(of: state.permissions.keyboard) { canType in
            if !canType {
                keyboardOpen = false
                activeModifiers.removeAll()
            }
        }
        .task(id: "\(dockTouchSeq)-\(controlsVisible)-\(keyboardOpen)-\(state.phase == .connected)") {
            guard state.phase == .connected, !controlsVisible, !keyboardOpen else {
                dockIdle = false
                return
            }
            dockIdle = false
            try? await Task.sleep(nanoseconds: 4_000_000_000)
            if !Task.isCancelled {
                withAnimation(.easeInOut(duration: 0.3)) {
                    dockIdle = true
                }
            }
        }
        .sheet(isPresented: $showMonitors) {
            MonitorSheet(
                monitors: state.monitors,
                selectedMonitor: state.selectedMonitor,
                onSelect: { id in
                    engine.switchMonitor(id)
                    viewportStore.resetZoom()
                    showMonitors = false
                }
            )
            .environment(\.deskPeerPalette, p)
        }
        .sheet(isPresented: $showQuality) {
            SessionQualitySheetHost(
                engine: engine,
                chromeStore: chromeStore,
                telemetry: telemetry,
                vm: vm,
                onDismissForReconnect: {
                    showQuality = false
                    keyboardOpen = false
                }
            )
            .environment(\.deskPeerPalette, p)
        }
        .fullScreenCover(isPresented: $showFileManager) {
            ClassicFileManagerView(
                presentation: .overlay(onClose: { showFileManager = false }),
                engine: engine,
                chromeStore: chromeStore,
                fileStore: vm.sessionFileManagerStore,
                telemetry: telemetry,
                onRetryWithTurn: { Task { await vm.retrySessionWithTurn() } },
                onDisconnect: {
                    showFileManager = false
                    vm.disconnectSession()
                }
            )
            .environment(\.deskPeerPalette, p)
        }
    }

    @ViewBuilder
    private func connectedStage(state: SessionChromeSnapshot, isLandscape: Bool) -> some View {
        ZStack {
            MetalVideoView(
                engine: engine,
                viewportStore: viewportStore,
                trackpadMode: pointerMode.isVirtualMouse,
                leftPressed: leftPadHeld || leftEdgeHeld,
                leftDragLocked: leftDragLocked,
                externalMouseButtonHeld: leftEdgeHeld || rightEdgeHeld,
                remoteWidth: state.frameWidth,
                remoteHeight: state.frameHeight,
                canMouse: state.permissions.screen && state.permissions.mouse,
                sensitivity: sensitivity,
                hapticEnabled: hapticEnabled,
                onReleaseDragLock: {
                    if leftDragLocked {
                        leftDragLocked = false
                        engine.mouseUpLast(button: "left")
                    }
                },
                onThreeFingerDown: {
                    triggerHaptic(.light)
                    bumpDockActivity()
                    withAnimation(.easeOut(duration: 0.2)) {
                        controlsVisible.toggle()
                    }
                },
                onThreeFingerUp: {
                    triggerHaptic(.light)
                    bumpDockActivity()
                    if state.permissions.keyboard {
                        keyboardOpen.toggle()
                    } else {
                        withAnimation(.easeOut(duration: 0.2)) {
                            controlsVisible.toggle()
                        }
                    }
                }
            )
            .ignoresSafeArea()
            // Landscape rails are opaque chrome over a full-width 16:9 desktop:
            // reserve their band so remote content (e.g. the macOS Dock) stays
            // visible and tappable instead of hiding under the tool rail.
            .padding(.top, isLandscape && controlsVisible ? 56 : 0)
            .padding(.bottom, isLandscape && controlsVisible ? 120 : 0)

            if state.permissions.keyboard {
                SystemImeBridgeField(
                    isFocused: $keyboardOpen,
                    onCommitText: { text in
                        commitTypedText(text)
                    },
                    onSpecialKey: { key in
                        sendRemoteKeyWithModifiers(key)
                    }
                )
                .frame(width: 1, height: 1)
            }

            if !state.videoFrameSeen {
                waitingForFramePill(state: state)
            }

            let showLockPill = RemoteSessionPolicy.shouldShowRemoteScreenLockPrompt(
                remoteScreenLocked: state.remoteScreenLocked,
                keyboardAllowed: state.permissions.keyboard,
                keyboardOpen: keyboardOpen,
                secureDesktopBlocked: state.remoteSecureDesktopBlocked
            )
            VStack(spacing: 10) {
                if controlsVisible {
                    SessionTopHud(
                        state: state,
                        telemetry: telemetry,
                        onCollapse: {
                            withAnimation(.easeOut(duration: 0.2)) {
                                controlsVisible = false
                            }
                        },
                        onDisconnect: {
                            keyboardOpen = false
                            vm.disconnectSession()
                        }
                    )
                    .transition(.move(edge: .top).combined(with: .opacity))
                    if let warning = state.warning, !warning.isEmpty {
                        collapsedWarningPill(message: warning)
                    }
                } else {
                    if let warning = state.warning, !warning.isEmpty {
                        collapsedWarningPill(message: warning)
                    } else if showGripHint && !showLockPill {
                        gripHintPill
                            .transition(.opacity)
                    }
                }
                if showLockPill {
                    revealPasswordPromptPill
                        .transition(.opacity)
                }

                Spacer()

                if keyboardOpen && state.permissions.keyboard {
                    InlineKeyboardAccessoryBar(
                        targetPlatform: state.targetPlatform,
                        activeModifiers: $activeModifiers,
                        onKey: { key in
                            triggerHaptic(.light)
                            sendRemoteKeyWithModifiers(key)
                        },
                        onDismiss: {
                            keyboardOpen = false
                            activeModifiers.removeAll()
                        }
                    )
                    .transition(.move(edge: .bottom).combined(with: .opacity))
                } else if controlsVisible {
                    SessionToolRail(
                        state: state,
                        pointerMode: pointerMode,
                        isLandscape: isLandscape,
                        keyboardOpen: keyboardOpen,
                        hapticEnabled: hapticEnabled,
                        onTogglePointerMode: {
                            triggerHaptic(.medium)
                            pointerMode = pointerMode.toggled()
                        },
                        onToggleOrientation: {
                            triggerHaptic(.medium)
                            bumpDockActivity()
                            sessionOrientation = sessionOrientation.toggled(currentlyLandscape: isLandscape)
                        },
                        onToggleRotationLock: {
                            triggerHaptic(.medium)
                            bumpDockActivity()
                            sessionOrientation = sessionOrientation.withRotationLock(!sessionOrientation.isLocked)
                        },
                        rotationLocked: sessionOrientation.isLocked,
                        onShowAllWindows: {
                            guard state.permissions.keyboard else { return }
                            triggerHaptic(.light)
                            engine.triggerSystemAction(InputMappings.systemActionShowAllWindows)
                        },
                        onShowDesktop: {
                            guard state.permissions.keyboard else { return }
                            triggerHaptic(.light)
                            engine.triggerSystemAction(InputMappings.systemActionShowDesktop)
                        },
                        onToggleKeyboard: {
                            guard state.permissions.keyboard else { return }
                            triggerHaptic(.light)
                            keyboardOpen.toggle()
                        },
                        onLeftClick: {
                            guard state.permissions.mouse else { return }
                            triggerHaptic(.light)
                            engine.clickLast(button: "left")
                        },
                        onRightClick: {
                            guard state.permissions.mouse else { return }
                            triggerHaptic(.medium)
                            engine.clickLast(button: "right")
                        },
                        onScrollUp: { delta in
                            guard state.permissions.mouse else { return }
                            engine.wheelLast(delta: delta)
                        },
                        onScrollDown: { delta in
                            guard state.permissions.mouse else { return }
                            engine.wheelLast(delta: delta)
                        },
                        onShortcut: { shortcut in
                            guard state.permissions.keyboard else { return }
                            triggerHaptic(.light)
                            sendShortcut(shortcut)
                        },
                        onOpenFiles: {
                            controlsVisible = false
                            keyboardOpen = false
                            showFileManager = true
                        },
                        onOpenMonitors: { showMonitors = true },
                        onOpenQuality: { showQuality = true },
                        onOpenGestures: { showGestures = true },
                        onDisconnect: {
                            keyboardOpen = false
                            vm.disconnectSession()
                        }
                    )
                    .transition(.move(edge: .bottom).combined(with: .opacity))
                }
            }
            .padding(.horizontal, 12)
            .padding(.top, 8)
            .padding(.bottom, 10)

            if pointerMode.isVirtualMouse && showMouseButtons && state.permissions.mouse && !keyboardOpen {
                VirtualMouseButtonPadLayer(
                    controlsVisible: controlsVisible,
                    leftDragLocked: leftDragLocked,
                    hapticEnabled: hapticEnabled,
                    sensitivity: sensitivity,
                    onLeftPressChanged: { pressed in
                        leftPadHeld = pressed
                        if pressed {
                            engine.mouseDownLast(button: "left")
                        } else {
                            engine.mouseUpLast(button: "left")
                        }
                    },
                    onToggleLeftDragLock: {
                        let next = !leftDragLocked
                        leftDragLocked = next
                        if next {
                            engine.mouseDownLast(button: "left")
                        } else {
                            engine.mouseUpLast(button: "left")
                        }
                    },
                    onRightDown: { engine.mouseDownLast(button: "right") },
                    onRightUp: { engine.mouseUpLast(button: "right") },
                    onScroll: { delta in engine.wheelLast(delta: delta) },
                    onMovePointer: { dxNorm, dyNorm in
                        viewportStore.moveCursorRelative(dxNorm: dxNorm, dyNorm: dyNorm, engine: engine)
                    },
                    onTapLeftClick: {
                        engine.clickLast(button: "left")
                    }
                )
            }

            GeometryReader { geo in
                if FloatingDockMath.shouldShowEdgeMouseHoldBar(
                    isLandscape: isLandscape,
                    canControlMouse: state.permissions.mouse,
                    keyboardOpen: keyboardOpen,
                    showEdgeMouseButtons: showEdgeMouseButtons,
                    portraitSplitDeckVisible: false,
                    stageWidth: Double(geo.size.width),
                    stageHeight: Double(geo.size.height),
                    isVirtualMouse: pointerMode.isVirtualMouse
                ) {
                    SessionEdgeMouseHoldBar(
                        onLeftEdge: FloatingDockMath.edgeMouseHoldOnLeftEdge(dockOnRight: dockOnRight),
                        leftHeld: leftEdgeHeld,
                        rightHeld: rightEdgeHeld,
                        hapticEnabled: hapticEnabled,
                        onLeftPressChanged: { pressed in
                            if pressed && !leftEdgeHeld {
                                leftEdgeHeld = true
                                if !leftDragLocked { engine.mouseDownLast(button: "left") }
                            } else if !pressed && leftEdgeHeld {
                                leftEdgeHeld = false
                                if !leftDragLocked { engine.mouseUpLast(button: "left") }
                            }
                        },
                        onRightPressChanged: { pressed in
                            if pressed && !rightEdgeHeld {
                                rightEdgeHeld = true
                                engine.mouseDownLast(button: "right")
                            } else if !pressed && rightEdgeHeld {
                                rightEdgeHeld = false
                                engine.mouseUpLast(button: "right")
                            }
                        }
                    )
                }
            }

            SessionFloatingDockLayer(
                dockOnRight: $dockOnRight,
                dockYFraction: $dockYFraction,
                controlsVisible: controlsVisible,
                keyboardOpen: keyboardOpen,
                canKeyboard: state.permissions.keyboard,
                idle: dockIdle,
                onToggleControls: {
                    triggerHaptic(.light)
                    bumpDockActivity()
                    withAnimation(.spring(response: 0.28, dampingFraction: 0.85)) {
                        controlsVisible.toggle()
                    }
                },
                onToggleKeyboard: {
                    guard state.permissions.keyboard else { return }
                    triggerHaptic(.light)
                    bumpDockActivity()
                    withAnimation(.easeOut(duration: 0.2)) {
                        keyboardOpen.toggle()
                    }
                },
                onInteract: {
                    bumpDockActivity()
                }
            )
        }
    }

    @ViewBuilder
    private func connectingStage(state: SessionChromeSnapshot) -> some View {
        let isTerminal = (state.phase == .error || state.phase == .ended)
        VStack(spacing: 20) {
            Spacer()

            VStack(spacing: 16) {
                HStack(spacing: 12) {
                    Circle()
                        .fill(statusColor(for: state.phase))
                        .frame(width: 10, height: 10)

                    VStack(alignment: .leading, spacing: 3) {
                        Text(state.targetName.isEmpty ? (state.filesMode ? L10n.t("文件管理") : (state.shellMode ? L10n.t("远程 Shell") : L10n.t("远程桌面"))) : state.targetName)
                            .font(.headline.weight(.semibold))
                            .foregroundColor(p.stageText)
                            .lineLimit(1)
                        Text(state.statusDetail.isEmpty ? phaseSubtitle(state: state) : state.statusDetail)
                            .font(.subheadline)
                            .foregroundColor(p.stageMuted)
                            .fixedSize(horizontal: false, vertical: true)
                    }

                    Spacer()

                    SessionPathStatusPill(telemetry: telemetry)
                }

                if !isTerminal {
                    ProgressView()
                        .tint(p.stageAccent)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }

                if let err = state.error, !err.isEmpty {
                    Text(err)
                        .font(.footnote)
                        .foregroundColor(p.stageDanger)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(12)
                        .background(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .fill(p.stageDanger.opacity(0.12))
                        )
                }

                HStack(spacing: 10) {
                    if isTerminal && state.canRetryWithTurn {
                        Button {
                            keyboardOpen = false
                            Task { await vm.retrySessionWithTurn() }
                        } label: {
                            HStack(spacing: 6) {
                                Image(systemName: "arrow.triangle.2.circlepath")
                                Text("使用 TURN 中继重试")
                            }
                            .font(.subheadline.weight(.semibold))
                            .foregroundColor(p.stageAccentText)
                            .frame(maxWidth: .infinity, minHeight: 46)
                            .background(
                                RoundedRectangle(cornerRadius: 12, style: .continuous)
                                    .fill(p.stageAccent)
                            )
                        }
                        .buttonStyle(.plain)
                    }

                    Button {
                        keyboardOpen = false
                        vm.disconnectSession()
                    } label: {
                        Text(isTerminal ? "返回设备列表" : "取消连接")
                            .font(.subheadline.weight(.medium))
                            .foregroundColor(p.stageText)
                            .frame(maxWidth: .infinity, minHeight: 46)
                            .background(
                                RoundedRectangle(cornerRadius: 12, style: .continuous)
                                    .fill(p.stageRaised)
                                    .overlay(
                                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                                            .stroke(p.stageBorder, lineWidth: 1)
                                    )
                            )
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(20)
            .background(
                RoundedRectangle(cornerRadius: 20, style: .continuous)
                    .fill(p.stageSurface)
                    .overlay(
                        RoundedRectangle(cornerRadius: 20, style: .continuous)
                            .stroke(p.stageBorder, lineWidth: 1)
                    )
            )
            .padding(.horizontal, 20)
            .frame(maxWidth: 460)

            Spacer()
        }
    }

    private func waitingForFramePill(state: SessionChromeSnapshot) -> some View {
        HStack(spacing: 10) {
            ProgressView()
                .controlSize(.small)
                .tint(p.stageAccent)
            Text("已建立安全通道，正在等待 \(state.targetName) 首帧画面...")
                .font(.caption.weight(.medium))
                .foregroundColor(p.stageText)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
        .background(
            Capsule()
                .fill(p.stageSurface.opacity(0.92))
                .overlay(Capsule().stroke(p.stageBorder, lineWidth: 1))
        )
        .allowsHitTesting(false)
    }

    private var revealPasswordPromptPill: some View {
        Button {
            triggerHaptic(.light)
            engine.triggerSystemAction(InputMappings.systemActionRevealPasswordPrompt)
            controlsVisible = false
            keyboardOpen = true
            showGripHint = false
            bumpDockActivity()
        } label: {
            HStack(spacing: 6) {
                Image(systemName: "lock.open")
                    .font(.caption.weight(.semibold))
                    .foregroundColor(p.stageAccent)
                Text(L10n.t("呼出密码框"))
                    .font(.caption.weight(.semibold))
                    .foregroundColor(p.stageText)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .background(
                Capsule()
                    .fill(p.stageSurface.opacity(0.96))
                    .overlay(Capsule().stroke(p.stageAccent, lineWidth: 1))
            )
        }
        .buttonStyle(.plain)
    }

    private var gripHintPill: some View {
        HStack(spacing: 6) {
            Image(systemName: "hand.tap")
                .font(.caption.weight(.semibold))
                .foregroundColor(p.stageAccent)
            Text("点右侧悬浮球展开控制栏，点键盘图标直接打字 · 三指手势同样可用")
                .font(.caption2.weight(.medium))
                .foregroundColor(p.stageText)
                .lineLimit(2)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 7)
        .background(
            Capsule()
                .fill(p.stageSurface.opacity(0.9))
                .overlay(Capsule().stroke(p.stageBorder, lineWidth: 1))
        )
        .allowsHitTesting(false)
    }

    private func collapsedWarningPill(message: String) -> some View {
        HStack(spacing: 6) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.caption)
                .foregroundColor(p.stageDanger)
            Text(message)
                .font(.caption2.weight(.medium))
                .foregroundColor(p.stageText)
                .lineLimit(1)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(
            Capsule()
                .fill(p.stageSurface.opacity(0.92))
                .overlay(Capsule().stroke(p.stageDanger.opacity(0.45), lineWidth: 1))
        )
        .allowsHitTesting(false)
    }

    private func releaseVirtualMousePressesIfNeeded() {
        if leftDragLocked || leftPadHeld || leftEdgeHeld {
            engine.mouseUpLast(button: "left")
        }
        if rightEdgeHeld {
            engine.mouseUpLast(button: "right")
        }
        leftDragLocked = false
        leftPadHeld = false
        leftEdgeHeld = false
        rightEdgeHeld = false
    }

    private func bumpDockActivity() {
        dockIdle = false
        dockTouchSeq += 1
    }

    private func triggerHaptic(_ style: UIImpactFeedbackGenerator.FeedbackStyle) {
        guard hapticEnabled else { return }
        UIImpactFeedbackGenerator(style: style).impactOccurred()
    }

    private func commitTypedText(_ text: String) {
        let state = chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
        guard state.permissions.keyboard else { return }
        if activeModifiers.isEmpty {
            for action in TextInputHelper.splitCommitEvents(text) {
                switch action {
                case .text(let chunk):
                    engine.sendInput(InputEvent(type: "text", text: chunk))
                case .enter:
                    engine.sendInput(InputEvent(type: "key", action: "down", key: "enter"))
                    engine.sendInput(InputEvent(type: "key", action: "up", key: "enter"))
                }
            }
            return
        }
        let mods = activeModifiers.sorted()
        for mod in mods {
            engine.sendInput(InputEvent(type: "key", action: "down", key: mod))
        }
        if text.count == 1, let scalar = text.unicodeScalars.first, scalar.isASCII {
            let keyName: String
            switch scalar {
            case " ":
                keyName = "space"
            case "\n", "\r":
                keyName = "enter"
            case "\t":
                keyName = "tab"
            default:
                keyName = String(scalar).lowercased()
            }
            engine.sendInput(InputEvent(type: "key", action: "down", key: keyName))
            engine.sendInput(InputEvent(type: "key", action: "up", key: keyName))
        } else {
            for action in TextInputHelper.splitCommitEvents(text) {
                switch action {
                case .text(let chunk):
                    engine.sendInput(InputEvent(type: "text", text: chunk))
                case .enter:
                    engine.sendInput(InputEvent(type: "key", action: "down", key: "enter"))
                    engine.sendInput(InputEvent(type: "key", action: "up", key: "enter"))
                }
            }
        }
        for mod in mods.reversed() {
            engine.sendInput(InputEvent(type: "key", action: "up", key: mod))
        }
        activeModifiers.removeAll()
    }

    private func sendRemoteKeyWithModifiers(_ key: String) {
        let state = chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
        guard state.permissions.keyboard else { return }
        let mods = activeModifiers.sorted()
        for mod in mods {
            engine.sendInput(InputEvent(type: "key", action: "down", key: mod))
        }
        engine.sendInput(InputEvent(type: "key", action: "down", key: key))
        engine.sendInput(InputEvent(type: "key", action: "up", key: key))
        for mod in mods.reversed() {
            engine.sendInput(InputEvent(type: "key", action: "up", key: mod))
        }
        if !mods.isEmpty {
            activeModifiers.removeAll()
        }
    }

    private func sendShortcut(_ shortcut: InputMappings.Shortcut) {
        for mod in shortcut.modifiers {
            engine.sendInput(InputEvent(type: "key", action: "down", key: mod))
        }
        engine.sendInput(InputEvent(type: "key", action: "down", key: shortcut.key))
        engine.sendInput(InputEvent(type: "key", action: "up", key: shortcut.key))
        for mod in shortcut.modifiers.reversed() {
            engine.sendInput(InputEvent(type: "key", action: "up", key: mod))
        }
    }

    private func statusColor(for phase: SessionPhase) -> Color {
        switch phase {
        case .connected:
            return p.stageAccent
        case .connecting, .waitingApproval, .negotiating:
            return .orange
        case .error, .ended:
            return p.stageDanger
        }
    }

    private func phaseSubtitle(state: SessionChromeSnapshot) -> String {
        switch state.phase {
        case .connecting:
            if state.filesMode { return L10n.t("正在连接文件传输…") }
            return state.shellMode ? L10n.t("正在连接远程 Shell…") : L10n.t("正在恢复安全会话…")
        case .waitingApproval:
            if state.filesMode { return L10n.t("等待对方允许文件传输接入") }
            return state.shellMode ? L10n.t("等待对方允许远程 Shell 接入") : L10n.t("等待对方电脑确认")
        case .negotiating:
            if state.filesMode { return L10n.t("正在建立文件传输安全通道") }
            return state.shellMode ? L10n.t("正在建立远程 Shell 安全通道") : L10n.t("正在建立安全媒体通道")
        case .connected:
            if state.filesMode { return L10n.t("文件管理") }
            return state.shellMode ? L10n.t("远程命令行已就绪") : L10n.t("WebRTC P2P 已直连")
        case .ended:
            if state.filesMode { return L10n.t("文件传输会话已结束") }
            return state.shellMode ? L10n.t("远程 Shell 会话已结束") : L10n.t("远程会话已结束")
        case .error:
            if state.filesMode { return L10n.t("文件传输连接中断或未建立") }
            return state.shellMode ? L10n.t("远程 Shell 连接中断或未建立") : L10n.t("连接中断或未建立")
        }
    }
}

// MARK: - Minimal-style Floating Dock Layer

private struct SessionFloatingDockLayer: View {
    @Binding var dockOnRight: Bool
    @Binding var dockYFraction: Double
    let controlsVisible: Bool
    let keyboardOpen: Bool
    let canKeyboard: Bool
    let idle: Bool
    let onToggleControls: () -> Void
    let onToggleKeyboard: () -> Void
    let onInteract: () -> Void

    @Environment(\.deskPeerPalette) private var p

    @State private var dragStartOffset: FloatingDockMath.DockOffset?
    @State private var activeDragOffset: FloatingDockMath.DockOffset?

    private let margin: Double = 10

    var body: some View {
        let dockWidth: Double = 46
        let dockHeight: Double = canKeyboard ? 94 : 50

        GeometryReader { proxy in
            let cw = Double(proxy.size.width)
            let ch = Double(proxy.size.height)

            let anchor = FloatingDockMath.DockAnchor(onRightEdge: dockOnRight, yFraction: dockYFraction)
            let snapped = FloatingDockMath.anchorToOffset(
                anchor: anchor,
                containerWidth: cw,
                containerHeight: ch,
                dockWidth: dockWidth,
                dockHeight: dockHeight,
                insetLeft: 0,
                insetTop: 0,
                insetRight: 0,
                insetBottom: 0,
                margin: margin
            )
            let current = activeDragOffset ?? snapped

            VStack(spacing: 0) {
                Image(systemName: "ellipsis")
                    .font(.system(size: 10, weight: .bold))
                    .foregroundColor(p.stageMuted)
                    .frame(height: 12)

                Button(action: onToggleControls) {
                    Image(systemName: controlsVisible ? "xmark" : "slider.horizontal.3")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundColor(controlsVisible ? p.stageAccent : p.stageText)
                        .frame(width: 44, height: 34)
                }
                .buttonStyle(.plain)

                if canKeyboard {
                    Rectangle()
                        .fill(p.stageBorder)
                        .frame(width: 24, height: 1)

                    Button(action: onToggleKeyboard) {
                        Image(systemName: keyboardOpen ? "keyboard.chevron.compact.down" : "keyboard")
                            .font(.system(size: 15, weight: .semibold))
                            .foregroundColor(keyboardOpen ? p.stageAccent : p.stageText)
                            .frame(width: 44, height: 38)
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.vertical, 4)
            .frame(width: CGFloat(dockWidth))
            .background(
                Capsule()
                    .fill(p.stageSurface.opacity(0.92))
                    .overlay(Capsule().stroke(p.stageBorder, lineWidth: 1))
                    .shadow(color: Color.black.opacity(0.45), radius: 8, y: 4)
            )
            .opacity(idle && activeDragOffset == nil ? 0.72 : 1.0)
            .offset(x: CGFloat(current.x), y: CGFloat(current.y))
            .gesture(
                DragGesture(minimumDistance: 5, coordinateSpace: .named("floatingDockStage"))
                    .onChanged { value in
                        onInteract()
                        let base = dragStartOffset ?? snapped
                        if dragStartOffset == nil {
                            dragStartOffset = snapped
                        }
                        activeDragOffset = FloatingDockMath.clampOffset(
                            x: base.x + Double(value.translation.width),
                            y: base.y + Double(value.translation.height),
                            containerWidth: cw,
                            containerHeight: ch,
                            dockWidth: dockWidth,
                            dockHeight: dockHeight,
                            insetLeft: 0,
                            insetTop: 0,
                            insetRight: 0,
                            insetBottom: 0,
                            margin: margin
                        )
                    }
                    .onEnded { value in
                        let base = dragStartOffset ?? snapped
                        let newAnchor = FloatingDockMath.snapToEdge(
                            x: base.x + Double(value.translation.width),
                            y: base.y + Double(value.translation.height),
                            containerWidth: cw,
                            containerHeight: ch,
                            dockWidth: dockWidth,
                            dockHeight: dockHeight,
                            insetLeft: 0,
                            insetTop: 0,
                            insetRight: 0,
                            insetBottom: 0,
                            margin: margin
                        )
                        withAnimation(.spring(response: 0.26, dampingFraction: 0.82)) {
                            dockOnRight = newAnchor.onRightEdge
                            dockYFraction = newAnchor.yFraction
                            dragStartOffset = nil
                            activeDragOffset = nil
                        }
                    }
            )
        }
        .coordinateSpace(name: "floatingDockStage")
    }
}

// MARK: - Leaf Telemetry Hosts

private struct SessionPathStatusPill: View {
    @ObservedObject var telemetry: SessionTelemetryStore
    @Environment(\.deskPeerPalette) private var p

    var body: some View {
        DeskPeerStatusPill(
            label: telemetry.pathLabel.isEmpty ? "P2P" : telemetry.pathLabel,
            tint: telemetry.pathLabel.uppercased().contains("TURN") ? p.stageAccent : p.stageText
        )
    }
}

private struct SessionQualitySheetHost: View {
    let engine: WebRTCSessionEngine
    @ObservedObject var chromeStore: SessionChromeStore
    @ObservedObject var telemetry: SessionTelemetryStore
    @ObservedObject var vm: AppViewModel
    let onDismissForReconnect: () -> Void

    var body: some View {
        let state = chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
        SessionQualitySheet(
            selectedCodec: state.selectedCodecPreference,
            activeCodec: state.videoCodec,
            negotiatedCodecs: state.negotiatedVideoCodecs,
            requestedFps: state.requestedFps,
            resolutionPreset: state.resolutionPreset,
            bitrateCapMbps: state.bitrateCapMbps,
            relayBitrateCapMbps: state.relayBitrateCapMbps,
            activeTurnMaxKbps: vm.resolvedActiveTurnMaxKbps(fallback: state.activeTurnMaxKbps),
            pathLabel: telemetry.pathLabel,
            rttMs: telemetry.rttMs,
            width: state.frameWidth,
            height: state.frameHeight,
            fps: telemetry.fps,
            decoderImplementation: telemetry.decoderImplementation,
            framesReceived: telemetry.framesReceived,
            framesDecoded: telemetry.framesDecoded,
            framesDropped: telemetry.framesDropped,
            canRetryWithTurn: state.canRetryWithTurn,
            preferredTurnNode: vm.preferredTurnNode,
            turnNodes: vm.displayTurnNodes,
            turnProbes: vm.turnProbes,
            turnProbeBusy: vm.turnProbeBusy,
            activeTurnHost: vm.activeTurnHost,
            onSelectFps: { fps in
                engine.selectFps(fps)
            },
            onSelectResolution: { preset in
                engine.selectResolution(preset)
            },
            onSelectCodec: { codec in
                engine.selectCodec(codec)
                Task { await vm.setPreferredCodec(codec.wireValue) }
            },
            onSelectBitrateMbps: { mbps in
                engine.selectBitrateCapMbps(mbps)
                Task { await vm.applySessionBitrateCapMbps(mbps) }
            },
            onRetryWithTurn: {
                onDismissForReconnect()
                Task { await vm.retrySessionWithTurn() }
            },
            onSelectTurnNode: { host in
                onDismissForReconnect()
                vm.selectTurnNode(host, reconnectSession: true)
            },
            onRefreshTurnNodes: {
                Task { await vm.refreshTurnNodes(force: true) }
            },
            onAppearRefreshTurnNodes: {
                Task { await vm.refreshTurnNodes(force: false) }
            }
        )
    }
}

// MARK: - Top HUD

private struct SessionTopHud: View {
    let state: SessionChromeSnapshot
    @ObservedObject var telemetry: SessionTelemetryStore
    let onCollapse: () -> Void
    let onDisconnect: () -> Void

    @Environment(\.deskPeerPalette) private var p

    var body: some View {
        HStack(spacing: 10) {
            Circle()
                .fill(p.stageAccent)
                .frame(width: 8, height: 8)

            VStack(alignment: .leading, spacing: 2) {
                Text(state.targetName.isEmpty ? "远程桌面" : state.targetName)
                    .font(.subheadline.weight(.semibold))
                    .foregroundColor(p.stageText)
                    .lineLimit(1)

                Text(metricsSummary)
                    .font(.caption2.monospacedDigit())
                    .foregroundColor(p.stageMuted)
                    .lineLimit(1)
            }

            Spacer(minLength: 4)

            if !state.permissions.mouse && !state.permissions.keyboard {
                Text("仅查看")
                    .font(.caption2.weight(.semibold))
                    .foregroundColor(p.stageAccent)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 4)
                    .background(
                        Capsule().fill(p.stageAccent.opacity(0.15))
                    )
            }

            Text(transportLabel)
                .font(.caption2.weight(.semibold))
                .foregroundColor(telemetry.pathLabel.uppercased().contains("TURN") ? p.stageAccent : p.stageText)
                .padding(.horizontal, 8)
                .padding(.vertical, 4)
                .background(
                    Capsule()
                        .fill(p.stageRaised)
                        .overlay(Capsule().stroke(p.stageBorder, lineWidth: 1))
                )

            Button(action: onCollapse) {
                Image(systemName: "chevron.up")
                    .font(.caption.weight(.bold))
                    .foregroundColor(p.stageMuted)
                    .frame(width: 30, height: 30)
                    .background(Circle().fill(p.stageRaised))
            }
            .buttonStyle(.plain)

            Button(action: onDisconnect) {
                Image(systemName: "power")
                    .font(.caption.weight(.bold))
                    .foregroundColor(.white)
                    .frame(width: 32, height: 32)
                    .background(Circle().fill(p.stageDanger))
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .background(
            RoundedRectangle(cornerRadius: 18, style: .continuous)
                .fill(p.stageSurface.opacity(0.95))
                .overlay(
                    RoundedRectangle(cornerRadius: 18, style: .continuous)
                        .stroke(p.stageBorder, lineWidth: 1)
                )
                .shadow(color: Color.black.opacity(0.35), radius: 10, y: 4)
        )
    }

    private var transportLabel: String {
        telemetry.pathLabel.isEmpty ? "P2P" : telemetry.pathLabel.uppercased()
    }

    private var metricsSummary: String {
        if !state.videoFrameSeen {
            return "正在准备安全会话"
        }
        let codec = state.videoCodec.hudLabel
        let fpsText = telemetry.fps.map { "\($0) FPS" } ?? "-- FPS"
        let resText: String
        if let w = state.frameWidth, let h = state.frameHeight, w > 0, h > 0 {
            resText = "\(w)×\(h)"
        } else {
            resText = "--"
        }
        let rttText = telemetry.rttMs.map { " · \($0)ms" } ?? ""
        return "\(codec) · \(fpsText) · \(resText)\(rttText)"
    }
}

// MARK: - Bottom Tool Rail

private struct SessionToolRail: View {
    let state: SessionChromeSnapshot
    let pointerMode: PointerControlMode
    let isLandscape: Bool
    let keyboardOpen: Bool
    let hapticEnabled: Bool
    let onTogglePointerMode: () -> Void
    let onToggleOrientation: () -> Void
    let onToggleRotationLock: () -> Void
    let rotationLocked: Bool
    let onShowAllWindows: () -> Void
    let onShowDesktop: () -> Void
    let onToggleKeyboard: () -> Void
    let onLeftClick: () -> Void
    let onRightClick: () -> Void
    let onScrollUp: (Int) -> Void
    let onScrollDown: (Int) -> Void
    let onShortcut: (InputMappings.Shortcut) -> Void
    let onOpenFiles: () -> Void
    let onOpenMonitors: () -> Void
    let onOpenQuality: () -> Void
    let onOpenGestures: () -> Void
    let onDisconnect: () -> Void

    @Environment(\.deskPeerPalette) private var p

    var body: some View {
        VStack(spacing: 8) {
            if state.permissions.keyboard {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(InputMappings.shortcuts(forPlatform: state.targetPlatform)) { item in
                            Button {
                                onShortcut(item)
                            } label: {
                                Text(item.label)
                                    .font(.caption.weight(.medium))
                                    .foregroundColor(p.stageText)
                                    .padding(.horizontal, 11)
                                    .padding(.vertical, 6)
                                    .background(
                                        Capsule()
                                            .fill(p.stageRaised)
                                            .overlay(Capsule().stroke(p.stageBorder, lineWidth: 1))
                                    )
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(.horizontal, 2)
                }
            }

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    // Split into <= 8-child Groups to stay safe under iOS 16 TupleView limits (L-166).
                    Group {
                        toolTile(
                            title: pointerMode.isVirtualMouse ? "鼠标指针" : "屏幕触控",
                            icon: pointerMode.isVirtualMouse ? "cursorarrow" : "hand.point.up.left",
                            active: pointerMode.isVirtualMouse,
                            disabled: !state.permissions.mouse,
                            action: onTogglePointerMode
                        )
                        toolTile(
                            title: "旋转",
                            icon: "rotate.right",
                            active: isLandscape,
                            disabled: false,
                            accessibilityLabel: "旋转屏幕",
                            accessibilityValue: isLandscape ? "横屏" : "竖屏",
                            action: onToggleOrientation
                        )
                        toolTile(
                            title: rotationLocked ? "解除旋转锁定" : "锁定旋转",
                            icon: rotationLocked ? "lock.rotation" : "lock.open.rotation",
                            active: rotationLocked,
                            disabled: false,
                            accessibilityLabel: rotationLocked ? "解除旋转锁定" : "锁定旋转",
                            accessibilityValue: rotationLocked ? "已锁定" : "自动旋转",
                            action: onToggleRotationLock
                        )
                        toolTile(
                            title: "展开所有窗口",
                            icon: "rectangle.3.group",
                            active: false,
                            disabled: !state.permissions.keyboard,
                            action: onShowAllWindows
                        )
                        toolTile(
                            title: "显示桌面",
                            icon: "menubar.dock.rectangle",
                            active: false,
                            disabled: !state.permissions.keyboard,
                            action: onShowDesktop
                        )
                        toolTile(
                            title: "键盘",
                            icon: "keyboard",
                            active: keyboardOpen,
                            disabled: !state.permissions.keyboard,
                            action: onToggleKeyboard
                        )
                        toolTile(
                            title: "左键",
                            icon: "computermouse",
                            active: false,
                            disabled: !state.permissions.mouse,
                            action: onLeftClick
                        )
                        toolTile(
                            title: "右键",
                            icon: "contextualmenu.and.cursorarrow",
                            active: false,
                            disabled: !state.permissions.mouse,
                            action: onRightClick
                        )
                    }
                    Group {
                        HoldRepeatScrollTile(
                            title: "上滑",
                            icon: "arrow.up.circle",
                            direction: 1,
                            disabled: !state.permissions.mouse,
                            hapticEnabled: hapticEnabled,
                            onScrollDelta: onScrollUp
                        )
                        HoldRepeatScrollTile(
                            title: "下滑",
                            icon: "arrow.down.circle",
                            direction: -1,
                            disabled: !state.permissions.mouse,
                            hapticEnabled: hapticEnabled,
                            onScrollDelta: onScrollDown
                        )
                        toolTile(
                            title: L10n.t("文件"),
                            icon: "folder",
                            active: false,
                            disabled: !state.permissions.files,
                            action: onOpenFiles
                        )
                        toolTile(
                            title: "多屏",
                            icon: "display.2",
                            active: false,
                            disabled: false,
                            action: onOpenMonitors
                        )
                        toolTile(
                            title: "画质",
                            icon: "sparkles.tv",
                            active: false,
                            disabled: false,
                            action: onOpenQuality
                        )
                        toolTile(
                            title: "手势",
                            icon: "hand.draw",
                            active: false,
                            disabled: false,
                            action: onOpenGestures
                        )
                        toolTile(
                            title: "断开",
                            icon: "xmark.circle",
                            active: false,
                            disabled: false,
                            danger: true,
                            action: onDisconnect
                        )
                    }
                }
            }
        }
        .padding(10)
        .background(
            RoundedRectangle(cornerRadius: 18, style: .continuous)
                .fill(p.stageSurface.opacity(0.95))
                .overlay(
                    RoundedRectangle(cornerRadius: 18, style: .continuous)
                        .stroke(p.stageBorder, lineWidth: 1)
                )
                .shadow(color: Color.black.opacity(0.35), radius: 10, y: 4)
        )
    }

    private func toolTile(
        title: String,
        icon: String,
        active: Bool,
        disabled: Bool,
        danger: Bool = false,
        accessibilityLabel: String? = nil,
        accessibilityValue: String? = nil,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            VStack(spacing: 4) {
                Image(systemName: icon)
                    .font(.system(size: 16, weight: .semibold))
                Text(title)
                    .font(.system(size: 11, weight: .medium))
                    .lineLimit(1)
            }
            .foregroundColor(
                danger ? p.stageDanger :
                    (active ? p.stageAccentText : p.stageText)
            )
            .padding(.horizontal, 8)
            .frame(minWidth: 60, minHeight: 52)
            .background(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .fill(
                        danger ? p.stageDanger.opacity(0.14) :
                            (active ? p.stageAccent : p.stageRaised)
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .stroke(active ? p.stageAccent : p.stageBorder, lineWidth: 1)
                    )
            )
        }
        .buttonStyle(.plain)
        .disabled(disabled)
        .opacity(disabled ? 0.42 : 1)
        .accessibilityLabel(accessibilityLabel ?? title)
        .accessibilityValue(accessibilityValue ?? "")
        .accessibilityAddTraits(active ? [.isSelected] : [])
    }
}

private struct HoldRepeatButtonStyle: ButtonStyle {
    let onPressedChanged: (Bool) -> Void

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .onChange(of: configuration.isPressed) { pressed in
                onPressedChanged(pressed)
            }
    }
}

private struct HoldRepeatScrollTile: View {
    let title: String
    let icon: String
    let direction: Int
    let disabled: Bool
    let hapticEnabled: Bool
    let onScrollDelta: (Int) -> Void

    @Environment(\.deskPeerPalette) private var p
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
            VStack(spacing: 4) {
                Image(systemName: icon)
                    .font(.system(size: 16, weight: .semibold))
                Text(title)
                    .font(.system(size: 11, weight: .medium))
                    .lineLimit(1)
            }
            .foregroundColor(holding ? p.stageAccentText : p.stageText)
            .padding(.horizontal, 8)
            .frame(minWidth: 60, minHeight: 52)
            .background(
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .fill(holding ? p.stageAccent : p.stageRaised)
                    .overlay(
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .stroke(holding ? p.stageAccent : p.stageBorder, lineWidth: 1)
                    )
            )
        }
        .buttonStyle(HoldRepeatButtonStyle { pressed in
            if pressed && !disabled {
                startHold()
            } else {
                stopHold()
            }
        })
        .disabled(disabled)
        .opacity(disabled ? 0.42 : 1)
        .onChange(of: disabled) { isDisabled in
            if isDisabled {
                stopHold()
                holdFired = false
            }
        }
        .onDisappear {
            stopHold()
            holdFired = false
        }
        .accessibilityLabel(title)
    }

    private func startHold() {
        holdTask?.cancel()
        holdFired = false
        holdTask = Task { @MainActor in
            try? await Task.sleep(nanoseconds: ScrollHoldPolicy.scrollViewInitialDelayMs * 1_000_000)
            guard !Task.isCancelled, !disabled else { return }
            holdFired = true
            holding = true
            if hapticEnabled {
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
            }
            var tick = 0
            while !Task.isCancelled && !disabled {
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

// MARK: - Inline OS IME Accessory Strip

private struct InlineKeyboardAccessoryBar: View {
    let targetPlatform: String
    @Binding var activeModifiers: Set<String>
    let onKey: (String) -> Void
    let onDismiss: () -> Void

    @Environment(\.deskPeerPalette) private var p

    var body: some View {
        HStack(spacing: 6) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(InputMappings.modifiers(forPlatform: targetPlatform), id: \.wire) { mod in
                        let selected = activeModifiers.contains(mod.wire)
                        Button {
                            if selected {
                                activeModifiers.remove(mod.wire)
                            } else {
                                activeModifiers.insert(mod.wire)
                            }
                        } label: {
                            Text(mod.label)
                                .font(.caption.weight(.semibold))
                                .foregroundColor(selected ? p.stageAccentText : p.stageText)
                                .padding(.horizontal, 10)
                                .padding(.vertical, 6)
                                .background(
                                    RoundedRectangle(cornerRadius: 9, style: .continuous)
                                        .fill(selected ? p.stageAccent : p.stageRaised)
                                        .overlay(
                                            RoundedRectangle(cornerRadius: 9, style: .continuous)
                                                .stroke(selected ? p.stageAccent : p.stageBorder, lineWidth: 1)
                                        )
                                )
                        }
                        .buttonStyle(.plain)
                    }

                    ForEach(InputMappings.specialKeys, id: \.wire) { item in
                        Button {
                            onKey(item.wire)
                        } label: {
                            Text(item.label)
                                .font(.caption.weight(.medium))
                                .foregroundColor(p.stageText)
                                .padding(.horizontal, 10)
                                .padding(.vertical, 6)
                                .background(
                                    RoundedRectangle(cornerRadius: 9, style: .continuous)
                                        .fill(p.stageRaised)
                                        .overlay(
                                            RoundedRectangle(cornerRadius: 9, style: .continuous)
                                                .stroke(p.stageBorder, lineWidth: 1)
                                        )
                                )
                        }
                        .buttonStyle(.plain)
                    }
                }
            }

            Button(action: onDismiss) {
                Text("收起")
                    .font(.caption.weight(.semibold))
                    .foregroundColor(p.stageAccent)
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .background(
                        RoundedRectangle(cornerRadius: 9, style: .continuous)
                            .fill(p.stageRaised)
                            .overlay(
                                RoundedRectangle(cornerRadius: 9, style: .continuous)
                                    .stroke(p.stageBorder, lineWidth: 1)
                            )
                    )
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 7)
        .background(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .fill(p.stageSurface.opacity(0.96))
                .overlay(
                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                        .stroke(p.stageBorder, lineWidth: 1)
                )
        )
    }
}

// MARK: - Modal Sheets (Monitor / Quality / Gesture)

private struct MonitorSheet: View {
    let monitors: [MonitorInfo]
    let selectedMonitor: Int?
    let onSelect: (Int) -> Void

    @Environment(\.deskPeerPalette) private var p
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            ZStack {
                p.stageBlack.ignoresSafeArea()
                ScrollView {
                    VStack(spacing: 10) {
                        if monitors.isEmpty {
                            Text("被控端仅上报单显示器或尚未上报扩展屏列表。")
                                .font(.subheadline)
                                .foregroundColor(p.stageMuted)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(16)
                                .background(
                                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                                        .fill(p.stageSurface)
                                        .overlay(
                                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                                .stroke(p.stageBorder, lineWidth: 1)
                                        )
                                )
                        } else {
                            ForEach(monitors) { monitor in
                                let selected = (selectedMonitor ?? monitors.first(where: { $0.primary == true })?.id ?? monitors.first?.id) == monitor.id
                                Button {
                                    onSelect(monitor.id)
                                } label: {
                                    HStack(spacing: 12) {
                                        Image(systemName: "display")
                                            .foregroundColor(selected ? p.stageAccent : p.stageMuted)
                                        VStack(alignment: .leading, spacing: 3) {
                                            Text(monitor.name.isEmpty ? "显示器 \(monitor.id)" : monitor.name)
                                                .font(.subheadline.weight(.semibold))
                                                .foregroundColor(p.stageText)
                                            Text("\(monitor.width)×\(monitor.height)" + (monitor.primary == true ? " · 主显示器" : ""))
                                                .font(.caption.monospacedDigit())
                                                .foregroundColor(p.stageMuted)
                                        }
                                        Spacer()
                                        if selected {
                                            Image(systemName: "checkmark.circle.fill")
                                                .foregroundColor(p.stageAccent)
                                        }
                                    }
                                    .padding(14)
                                    .background(
                                        RoundedRectangle(cornerRadius: 14, style: .continuous)
                                            .fill(p.stageSurface)
                                            .overlay(
                                                RoundedRectangle(cornerRadius: 14, style: .continuous)
                                                    .stroke(selected ? p.stageAccent : p.stageBorder, lineWidth: 1)
                                            )
                                    )
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                    .padding(16)
                }
            }
            .navigationTitle("切换显示器")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("关闭") { dismiss() }
                        .foregroundColor(p.stageAccent)
                }
            }
        }
        .preferredColorScheme(p.dark ? .dark : .light)
        .presentationDetents([.medium])
    }
}

private struct GestureGuideSheet: View {
    @Binding var pointerMode: PointerControlMode
    @Binding var showMouseButtons: Bool
    @Binding var showEdgeMouseButtons: Bool
    @Binding var autoRotate: Bool
    let initialSensitivity: Double
    @Binding var hapticsEnabled: Bool
    let onSensitivityChange: (Double) -> Void
    let onHapticsChange: (Bool) -> Void

    @Environment(\.deskPeerPalette) private var p
    @Environment(\.dismiss) private var dismiss
    @State private var sensitivityDraft: Double = 1.0

    var body: some View {
        NavigationStack {
            ZStack {
                p.stageBlack.ignoresSafeArea()
                ScrollView {
                    VStack(alignment: .leading, spacing: 14) {
                        VStack(alignment: .leading, spacing: 12) {
                            Text("操作模式")
                                .font(.caption.weight(.semibold))
                                .foregroundColor(p.stageMuted)

                            HStack(spacing: 4) {
                                modeSegment(title: "屏幕触控", mode: .directTouch)
                                modeSegment(title: "鼠标指针", mode: .virtualMouse)
                            }
                            .padding(4)
                            .background(
                                RoundedRectangle(cornerRadius: 12, style: .continuous)
                                    .fill(p.stageRaised)
                                    .overlay(
                                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                                            .stroke(p.stageBorder, lineWidth: 1)
                                    )
                            )

                            Divider()
                                .overlay(p.stageBorder)

                            Toggle(isOn: $showMouseButtons) {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("显示鼠标按键")
                                        .font(.subheadline.weight(.medium))
                                        .foregroundColor(p.stageText)
                                    Text("在鼠标指针模式下显示可拖动的左键、滚轮、右键与拖拽锁面板")
                                        .font(.caption)
                                        .foregroundColor(p.stageMuted)
                                }
                            }
                            .tint(p.stageAccent)

                            Divider()
                                .overlay(p.stageBorder)

                            Toggle(isOn: $showEdgeMouseButtons) {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(L10n.t("侧边黑边左右键"))
                                        .font(.subheadline.weight(.medium))
                                        .foregroundColor(p.stageText)
                                    Text(L10n.t("触控模式横屏时在左侧黑边显示按住左键与按住右键，开启指针模式时自动隐藏"))
                                        .font(.caption)
                                        .foregroundColor(p.stageMuted)
                                }
                            }
                            .tint(p.stageAccent)

                            Divider()
                                .overlay(p.stageBorder)

                            Toggle(isOn: $autoRotate) {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(L10n.t("自动旋转屏幕"))
                                        .font(.subheadline.weight(.medium))
                                        .foregroundColor(p.stageText)
                                    Text(L10n.t("跟随手机握持方向自动切换横屏与竖屏"))
                                        .font(.caption)
                                        .foregroundColor(p.stageMuted)
                                }
                            }
                            .tint(p.stageAccent)
                        }
                        .padding(14)
                        .background(
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .fill(p.stageSurface)
                                .overlay(
                                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                                        .stroke(p.stageBorder, lineWidth: 1)
                                )
                        )

                        VStack(alignment: .leading, spacing: 10) {
                            VStack(alignment: .leading, spacing: 6) {
                                HStack {
                                    Text("鼠标指针灵敏度")
                                        .font(.subheadline)
                                        .foregroundColor(p.stageText)
                                    Spacer()
                                    Text(String(format: "%.1fx", sensitivityDraft))
                                        .font(.subheadline.monospacedDigit())
                                        .foregroundColor(p.stageAccent)
                                }
                                Slider(
                                    value: $sensitivityDraft,
                                    in: 0.5...2.5,
                                    step: 0.1,
                                    onEditingChanged: { editing in
                                        if !editing {
                                            onSensitivityChange(sensitivityDraft)
                                        }
                                    }
                                )
                                .tint(p.stageAccent)
                            }

                            Toggle("操作触感反馈", isOn: $hapticsEnabled)
                                .tint(p.stageAccent)
                                .foregroundColor(p.stageText)
                                .onChange(of: hapticsEnabled) { val in
                                    onHapticsChange(val)
                                }
                        }
                        .padding(14)
                        .background(
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .fill(p.stageSurface)
                                .overlay(
                                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                                        .stroke(p.stageBorder, lineWidth: 1)
                                )
                        )

                        VStack(alignment: .leading, spacing: 8) {
                            Text("手势说明")
                                .font(.caption.weight(.semibold))
                                .foregroundColor(p.stageMuted)

                            gestureRow("鼠标指针模式", "单指滑动精准移动虚拟箭头指针；可配合悬浮左键/滚轮/右键与“拖拽锁”按住拖动")
                            gestureRow("单指轻点", "鼠标左键点击（拖拽锁开启时轻点可释放左键）")
                            gestureRow("单指拖拽", "左键按住拖拽或窗口移动（屏幕触控）/ 相对移动指针（鼠标指针）")
                            gestureRow("双指轻点", "鼠标右键菜单")
                            gestureRow("双指捏合 / 拖动", "缩放远程画面 / 平移或滚轮滚动")
                            gestureRow("三指下滑", "展开或收起顶部与底部控制栏")
                            gestureRow("三指上滑", "快速唤起系统与第三方输入法")
                        }
                        .padding(14)
                        .background(
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .fill(p.stageSurface)
                                .overlay(
                                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                                        .stroke(p.stageBorder, lineWidth: 1)
                                )
                        )
                    }
                    .padding(16)
                }
            }
            .navigationTitle("操作模式与手势")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("完成") { dismiss() }
                        .foregroundColor(p.stageAccent)
                }
            }
        }
        .preferredColorScheme(p.dark ? .dark : .light)
        .presentationDetents([.medium, .large])
        .onAppear {
            sensitivityDraft = initialSensitivity
        }
    }

    private func modeSegment(title: String, mode: PointerControlMode) -> some View {
        let selected = pointerMode == mode
        return Button {
            pointerMode = mode
        } label: {
            Text(title)
                .font(.subheadline.weight(selected ? .semibold : .medium))
                .foregroundColor(selected ? p.stageAccentText : p.stageText)
                .frame(maxWidth: .infinity, minHeight: 44)
                .background(
                    RoundedRectangle(cornerRadius: 9, style: .continuous)
                        .fill(selected ? p.stageAccent : Color.clear)
                )
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? [.isSelected] : [])
    }

    private func gestureRow(_ gesture: String, _ desc: String) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Text(gesture)
                .font(.caption.weight(.semibold))
                .foregroundColor(p.stageAccent)
                .frame(width: 112, alignment: .leading)
            Text(desc)
                .font(.caption)
                .foregroundColor(p.stageMuted)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

// MARK: - Virtual Mouse Cursor & Floating Button Pad

private struct VirtualMouseArrowShape: Shape {
    func path(in rect: CGRect) -> Path {
        let w = rect.width
        let h = rect.height
        var path = Path()
        path.move(to: CGPoint(x: 0, y: 0))
        path.addLine(to: CGPoint(x: 0, y: h * 0.80))
        path.addLine(to: CGPoint(x: w * 0.23, y: h * 0.62))
        path.addLine(to: CGPoint(x: w * 0.39, y: h * 0.94))
        path.addLine(to: CGPoint(x: w * 0.53, y: h * 0.87))
        path.addLine(to: CGPoint(x: w * 0.37, y: h * 0.56))
        path.addLine(to: CGPoint(x: w * 0.64, y: h * 0.55))
        path.closeSubpath()
        return path
    }
}

struct VirtualMouseCursorView: View {
    let leftPressed: Bool
    @Environment(\.deskPeerPalette) private var p

    var body: some View {
        ZStack(alignment: .topLeading) {
            if leftPressed {
                Circle()
                    .fill(p.stageAccent.opacity(0.28))
                    .overlay(Circle().stroke(p.stageAccent, lineWidth: 2))
                    .frame(width: 18, height: 18)
                    .offset(x: -7, y: -7)
            }
            VirtualMouseArrowShape()
                .stroke(Color.white, style: StrokeStyle(lineWidth: 3.2, lineCap: .round, lineJoin: .round))
                .shadow(color: Color.black.opacity(0.45), radius: 2, x: 1, y: 1.5)
            VirtualMouseArrowShape()
                .fill(Color(red: 0.05, green: 0.06, blue: 0.08))
        }
        .frame(width: 28, height: 28)
        .allowsHitTesting(false)
    }
}

struct VirtualMouseTrackpadTouchSurface: UIViewRepresentable {
    let sensitivity: Double
    let onMove: (Double, Double) -> Void
    let onTap: () -> Void
    let onActiveChanged: (Bool) -> Void

    func makeUIView(context: Context) -> TrackpadUIView {
        let view = TrackpadUIView()
        view.backgroundColor = .clear
        view.isMultipleTouchEnabled = true
        view.isExclusiveTouch = false
        view.sensitivity = sensitivity
        view.onMove = onMove
        view.onTap = onTap
        view.onActiveChanged = onActiveChanged
        return view
    }

    func updateUIView(_ uiView: TrackpadUIView, context: Context) {
        uiView.sensitivity = sensitivity
        uiView.onMove = onMove
        uiView.onTap = onTap
        uiView.onActiveChanged = onActiveChanged
    }

    static func dismantleUIView(_ uiView: TrackpadUIView, coordinator: ()) {
        uiView.resetActiveIfNeeded()
    }

    final class TrackpadUIView: UIView {
        var sensitivity: Double = 1.0
        var onMove: ((Double, Double) -> Void)?
        var onTap: (() -> Void)?
        var onActiveChanged: ((Bool) -> Void)?

        private var activeTouch: UITouch?
        private var startPoint: CGPoint = .zero
        private var lastPoint: CGPoint = .zero
        private var dragged = false

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
            guard activeTouch == nil, let touch = touches.first else { return }
            activeTouch = touch
            let pt = touch.location(in: self)
            startPoint = pt
            lastPoint = pt
            dragged = false
            onActiveChanged?(true)
        }

        override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
            guard let touch = activeTouch, touches.contains(touch) else { return }
            let pt = touch.location(in: self)
            let dx = Double(pt.x - lastPoint.x)
            let dy = Double(pt.y - lastPoint.y)
            lastPoint = pt
            if !dragged {
                let dist = hypot(Double(pt.x - startPoint.x), Double(pt.y - startPoint.y))
                if dist > 6.0 {
                    dragged = true
                }
            }
            if dx != 0 || dy != 0 {
                let delta = VirtualMouseMath.padTrackpadNormalizedDelta(
                    dx: dx,
                    dy: dy,
                    padWidth: Double(bounds.width),
                    padHeight: Double(bounds.height),
                    sensitivity: sensitivity
                )
                onMove?(delta.dx, delta.dy)
            }
        }

        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
            guard let touch = activeTouch, touches.contains(touch) else { return }
            let wasDragged = dragged
            activeTouch = nil
            dragged = false
            onActiveChanged?(false)
            if !wasDragged {
                onTap?()
            }
        }

        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
            guard let touch = activeTouch, touches.contains(touch) else { return }
            activeTouch = nil
            dragged = false
            onActiveChanged?(false)
        }

        func resetActiveIfNeeded() {
            guard activeTouch != nil else { return }
            activeTouch = nil
            dragged = false
            onActiveChanged?(false)
        }
    }
}

struct VirtualMouseButtonPadLayer: View {
    let controlsVisible: Bool
    let leftDragLocked: Bool
    let hapticEnabled: Bool
    var sensitivity: Double = 1.0
    let onLeftPressChanged: (Bool) -> Void
    let onToggleLeftDragLock: () -> Void
    let onRightDown: () -> Void
    let onRightUp: () -> Void
    let onScroll: (Int) -> Void
    var onMovePointer: (Double, Double) -> Void = { _, _ in }
    var onTapLeftClick: () -> Void = {}

    @Environment(\.deskPeerPalette) private var p

    private let padWidth: CGFloat = 216
    private let padHeight: CGFloat = 204
    private let margin: CGFloat = 12

    @State private var userPositioned = false
    @State private var padOrigin: CGPoint = .zero
    @State private var dragStartOrigin: CGPoint?
    @State private var leftHeld = false
    @State private var leftUnlockTapConsumed = false
    @State private var rightHeld = false
    @State private var trackpadActive = false
    @State private var scrollStartY: CGFloat?
    @State private var scrollLastY: CGFloat?
    @State private var scrollAccumY: Double = 0
    @State private var scrollDragged = false
    @State private var scrollHoldDirection = 0
    @State private var scrollHoldFired = false
    @State private var scrollHoldTask: Task<Void, Never>?

    var body: some View {
        GeometryReader { geo in
            let bottomClearance: Double = controlsVisible ? 156 : 16
            let resolved = resolveOrigin(size: geo.size, bottomClearance: bottomClearance)

            VStack(spacing: 6) {
                HStack(spacing: 6) {
                    HStack(spacing: 5) {
                        Image(systemName: "line.3.horizontal")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundColor(p.stageMuted)
                        Text("虚拟鼠标")
                            .font(.caption2.weight(.medium))
                            .foregroundColor(p.stageMuted)
                            .lineLimit(1)
                        Spacer(minLength: 0)
                    }
                    .frame(minHeight: 30)
                    .padding(.horizontal, 6)
                    .contentShape(Rectangle())
                    .gesture(
                        DragGesture()
                            .onChanged { value in
                                let base = dragStartOrigin ?? resolved
                                if dragStartOrigin == nil {
                                    dragStartOrigin = base
                                }
                                userPositioned = true
                                let clamped = VirtualMouseMath.clampPadOffset(
                                    x: Double(base.x + value.translation.width),
                                    y: Double(base.y + value.translation.height),
                                    containerWidth: Double(geo.size.width),
                                    containerHeight: Double(geo.size.height),
                                    padWidth: Double(padWidth),
                                    padHeight: Double(padHeight),
                                    margin: Double(margin)
                                )
                                padOrigin = CGPoint(x: clamped.x, y: clamped.y)
                            }
                            .onEnded { _ in
                                dragStartOrigin = nil
                            }
                    )
                    .accessibilityLabel("拖动虚拟鼠标面板")

                    Button {
                        if hapticEnabled {
                            UIImpactFeedbackGenerator(style: .light).impactOccurred()
                        }
                        onToggleLeftDragLock()
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: leftDragLocked ? "lock.fill" : "lock.open")
                                .font(.system(size: 10, weight: .semibold))
                            Text("拖拽锁")
                                .font(.caption2.weight(.medium))
                                .lineLimit(1)
                        }
                        .foregroundColor(leftDragLocked ? p.stageAccent : p.stageText)
                        .padding(.horizontal, 9)
                        .frame(minHeight: 30)
                        .background(
                            Capsule()
                                .fill(leftDragLocked ? p.stageAccent.opacity(0.20) : p.stageRaised)
                                .overlay(
                                    Capsule()
                                        .stroke(leftDragLocked ? p.stageAccent : p.stageBorder, lineWidth: 1)
                                )
                        )
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("切换左键拖拽锁")
                    .accessibilityValue(leftDragLocked ? "已锁定" : "未锁定")
                }

                HStack(spacing: 6) {
                    let leftActive = leftHeld || leftDragLocked
                    Text("左键")
                        .font(.subheadline.weight(.semibold))
                        .foregroundColor(leftActive ? p.stageAccent : p.stageText)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .background(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .fill(leftActive ? p.stageAccent.opacity(0.22) : p.stageRaised)
                                .overlay(
                                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                                        .stroke(leftActive ? p.stageAccent : p.stageBorder, lineWidth: 1)
                                )
                        )
                        .contentShape(Rectangle())
                        .gesture(
                            DragGesture(minimumDistance: 0)
                                .onChanged { _ in
                                    if leftUnlockTapConsumed {
                                        return
                                    }
                                    if leftDragLocked {
                                        leftUnlockTapConsumed = true
                                        if hapticEnabled {
                                            UIImpactFeedbackGenerator(style: .light).impactOccurred()
                                        }
                                        onToggleLeftDragLock()
                                        return
                                    }
                                    if !leftHeld {
                                        leftHeld = true
                                        if hapticEnabled {
                                            UIImpactFeedbackGenerator(style: .light).impactOccurred()
                                        }
                                        onLeftPressChanged(true)
                                    }
                                }
                                .onEnded { _ in
                                    if leftUnlockTapConsumed {
                                        leftUnlockTapConsumed = false
                                        return
                                    }
                                    if leftHeld {
                                        leftHeld = false
                                        onLeftPressChanged(false)
                                    }
                                }
                        )
                        .accessibilityLabel("虚拟鼠标左键")

                    VStack(spacing: 0) {
                        Spacer(minLength: 0)
                        Image(systemName: "chevron.up")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundColor(scrollHoldDirection > 0 ? p.stageAccent : p.stageMuted)
                        Spacer(minLength: 0)
                        Capsule()
                            .fill(p.stageBorder)
                            .frame(width: 16, height: 2)
                        Spacer(minLength: 0)
                        Image(systemName: "chevron.down")
                            .font(.system(size: 11, weight: .semibold))
                            .foregroundColor(scrollHoldDirection < 0 ? p.stageAccent : p.stageMuted)
                        Spacer(minLength: 0)
                    }
                    .frame(width: 46)
                    .frame(maxHeight: .infinity)
                    .background(
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .fill(scrollHoldDirection != 0 ? p.stageAccent.opacity(0.16) : p.stageRaised)
                            .overlay(
                                RoundedRectangle(cornerRadius: 12, style: .continuous)
                                    .stroke(scrollHoldDirection != 0 ? p.stageAccent : p.stageBorder, lineWidth: 1)
                            )
                    )
                    .contentShape(Rectangle())
                    .gesture(
                        DragGesture(minimumDistance: 0)
                            .onChanged { value in
                                if scrollStartY == nil {
                                    scrollStartY = value.startLocation.y
                                    scrollLastY = value.location.y
                                    scrollAccumY = 0
                                    scrollDragged = false
                                    scrollHoldFired = false
                                    let holdDir = value.startLocation.y < 32 ? 1 : -1
                                    scrollHoldTask?.cancel()
                                    scrollHoldTask = Task { @MainActor in
                                        try? await Task.sleep(nanoseconds: ScrollHoldPolicy.initialDelayMs * 1_000_000)
                                        guard !Task.isCancelled, !scrollDragged else { return }
                                        scrollHoldFired = true
                                        scrollHoldDirection = holdDir
                                        if hapticEnabled {
                                            UIImpactFeedbackGenerator(style: .light).impactOccurred()
                                        }
                                        var tick = 0
                                        while !Task.isCancelled && !scrollDragged {
                                            onScroll(ScrollHoldPolicy.repeatDelta(direction: holdDir, tickIndex: tick))
                                            tick += 1
                                            try? await Task.sleep(nanoseconds: ScrollHoldPolicy.repeatIntervalMs * 1_000_000)
                                        }
                                        scrollHoldDirection = 0
                                    }
                                    return
                                }
                                let dy = Double(value.location.y - (scrollLastY ?? value.location.y))
                                scrollLastY = value.location.y
                                if abs(value.location.y - (scrollStartY ?? value.location.y)) > 6 {
                                    scrollDragged = true
                                    scrollHoldTask?.cancel()
                                    scrollHoldTask = nil
                                    scrollHoldDirection = 0
                                }
                                scrollAccumY += dy
                                let step = TouchGestureMath.naturalWheelSteps(
                                    accumX: 0,
                                    accumY: scrollAccumY,
                                    stepPx: 14,
                                    deltaPerStep: 60
                                )
                                scrollAccumY = step.remainderY
                                if step.deltaY != 0 {
                                    scrollDragged = true
                                    scrollHoldTask?.cancel()
                                    scrollHoldTask = nil
                                    scrollHoldDirection = 0
                                    onScroll(step.deltaY)
                                }
                            }
                            .onEnded { value in
                                let startY = scrollStartY ?? value.startLocation.y
                                let wasDragged = scrollDragged
                                let wasHeld = scrollHoldFired
                                scrollHoldTask?.cancel()
                                scrollHoldTask = nil
                                scrollHoldDirection = 0
                                scrollHoldFired = false
                                scrollStartY = nil
                                scrollLastY = nil
                                scrollAccumY = 0
                                scrollDragged = false
                                if !wasDragged && !wasHeld {
                                    if hapticEnabled {
                                        UIImpactFeedbackGenerator(style: .light).impactOccurred()
                                    }
                                    onScroll(startY < 32 ? ScrollHoldPolicy.tapDelta : -ScrollHoldPolicy.tapDelta)
                                }
                            }
                    )
                    .onDisappear {
                        scrollHoldTask?.cancel()
                        scrollHoldTask = nil
                        scrollHoldDirection = 0
                        scrollHoldFired = false
                    }
                    .accessibilityLabel("虚拟鼠标滚轮")

                    Text("右键")
                        .font(.subheadline.weight(.semibold))
                        .foregroundColor(rightHeld ? p.stageAccent : p.stageText)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .background(
                            RoundedRectangle(cornerRadius: 12, style: .continuous)
                                .fill(rightHeld ? p.stageAccent.opacity(0.22) : p.stageRaised)
                                .overlay(
                                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                                        .stroke(rightHeld ? p.stageAccent : p.stageBorder, lineWidth: 1)
                                )
                        )
                        .contentShape(Rectangle())
                        .gesture(
                            DragGesture(minimumDistance: 0)
                                .onChanged { _ in
                                    if !rightHeld {
                                        rightHeld = true
                                        if hapticEnabled {
                                            UIImpactFeedbackGenerator(style: .medium).impactOccurred()
                                        }
                                        onRightDown()
                                    }
                                }
                                .onEnded { _ in
                                    if rightHeld {
                                        rightHeld = false
                                        onRightUp()
                                    }
                                }
                        )
                        .accessibilityLabel("虚拟鼠标右键")
                }
                .frame(height: 64)

                ZStack {
                    RoundedRectangle(cornerRadius: 13, style: .continuous)
                        .fill(trackpadActive ? p.stageAccent.opacity(0.14) : p.stageRaised)
                        .overlay(
                            RoundedRectangle(cornerRadius: 13, style: .continuous)
                                .stroke(trackpadActive ? p.stageAccent : p.stageBorder, lineWidth: 1)
                        )
                    VStack(spacing: 6) {
                        Capsule()
                            .fill(trackpadActive ? p.stageAccent : p.stageBorder)
                            .frame(width: 30, height: 3)
                        Text("滑动移动指针 · 轻点左键")
                            .font(.caption2.weight(.medium))
                            .foregroundColor(trackpadActive ? p.stageAccent : p.stageMuted)
                            .lineLimit(1)
                    }
                    .allowsHitTesting(false)
                    VirtualMouseTrackpadTouchSurface(
                        sensitivity: sensitivity,
                        onMove: onMovePointer,
                        onTap: {
                            if hapticEnabled {
                                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                            }
                            if leftDragLocked {
                                onToggleLeftDragLock()
                            } else {
                                onTapLeftClick()
                            }
                        },
                        onActiveChanged: { active in
                            trackpadActive = active
                        }
                    )
                }
                .frame(maxWidth: .infinity)
                .frame(height: 82)
                .accessibilityLabel("虚拟鼠标滑动控制区")
            }
            .padding(8)
            .frame(width: padWidth, height: padHeight)
            .background(
                RoundedRectangle(cornerRadius: 18, style: .continuous)
                    .fill(p.stageSurface.opacity(0.90))
                    .overlay(
                        RoundedRectangle(cornerRadius: 18, style: .continuous)
                            .stroke(p.stageBorder, lineWidth: 1)
                    )
                    .shadow(color: Color.black.opacity(0.40), radius: 10, y: 4)
            )
            .position(x: resolved.x + padWidth / 2, y: resolved.y + padHeight / 2)
            .onChange(of: geo.size) { newSize in
                if userPositioned {
                    let clamped = VirtualMouseMath.clampPadOffset(
                        x: Double(padOrigin.x),
                        y: Double(padOrigin.y),
                        containerWidth: Double(newSize.width),
                        containerHeight: Double(newSize.height),
                        padWidth: Double(padWidth),
                        padHeight: Double(padHeight),
                        margin: Double(margin)
                    )
                    padOrigin = CGPoint(x: clamped.x, y: clamped.y)
                }
            }
        }
        .onDisappear {
            if leftHeld {
                leftHeld = false
                onLeftPressChanged(false)
            }
            if rightHeld {
                rightHeld = false
                onRightUp()
            }
        }
    }

    private func resolveOrigin(size: CGSize, bottomClearance: Double) -> CGPoint {
        if !userPositioned {
            let def = VirtualMouseMath.defaultPadOffset(
                containerWidth: Double(size.width),
                containerHeight: Double(size.height),
                padWidth: Double(padWidth),
                padHeight: Double(padHeight),
                margin: Double(margin),
                bottomClearance: bottomClearance
            )
            return CGPoint(x: def.x, y: def.y)
        }
        let clamped = VirtualMouseMath.clampPadOffset(
            x: Double(padOrigin.x),
            y: Double(padOrigin.y),
            containerWidth: Double(size.width),
            containerHeight: Double(size.height),
            padWidth: Double(padWidth),
            padHeight: Double(padHeight),
            margin: Double(margin)
        )
        return CGPoint(x: clamped.x, y: clamped.y)
    }
}

// MARK: - Preserved System & 3rd-party IME Bridge

final class RemoteImeTextField: UITextField {
    var onBackspace: (() -> Void)?

    // Always report text present so third-party iOS IMEs (Gboard, Doubao, Sogou, etc.) still emit deleteBackward().
    override var hasText: Bool {
        true
    }

    override func deleteBackward() {
        if markedTextRange == nil && (text ?? "").isEmpty {
            onBackspace?()
        }
        super.deleteBackward()
    }
}

struct SystemImeBridgeField: UIViewRepresentable {
    @Binding var isFocused: Bool
    let onCommitText: (String) -> Void
    let onSpecialKey: (String) -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    func makeUIView(context: Context) -> RemoteImeTextField {
        let field = RemoteImeTextField(frame: CGRect(x: 0, y: 0, width: 1, height: 1))
        field.delegate = context.coordinator
        field.autocorrectionType = .default
        field.autocapitalizationType = .none
        field.spellCheckingType = .default
        field.returnKeyType = .default
        field.enablesReturnKeyAutomatically = false
        field.tintColor = .clear
        field.textColor = .clear
        field.backgroundColor = .clear
        field.alpha = 0.015
        field.onBackspace = {
            context.coordinator.parent.onSpecialKey("backspace")
        }
        field.addTarget(context.coordinator, action: #selector(Coordinator.editingChanged(_:)), for: .editingChanged)
        return field
    }

    func updateUIView(_ uiView: RemoteImeTextField, context: Context) {
        context.coordinator.parent = self
        uiView.onBackspace = {
            context.coordinator.parent.onSpecialKey("backspace")
        }
        DispatchQueue.main.async {
            if isFocused && !uiView.isFirstResponder {
                uiView.becomeFirstResponder()
            } else if !isFocused && uiView.isFirstResponder {
                uiView.resignFirstResponder()
            }
        }
    }

    final class Coordinator: NSObject, UITextFieldDelegate {
        var parent: SystemImeBridgeField
        private var isClearingText = false
        private var didBecomeActive = false
        private var wasComposing = false
        private var lastCompositionCommitAt: TimeInterval = 0

        init(_ parent: SystemImeBridgeField) {
            self.parent = parent
        }

        func textFieldDidBeginEditing(_ textField: UITextField) {
            didBecomeActive = true
        }

        func textFieldDidEndEditing(_ textField: UITextField) {
            guard didBecomeActive else { return }
            didBecomeActive = false
            wasComposing = false
            if parent.isFocused {
                DispatchQueue.main.async {
                    self.parent.isFocused = false
                }
            }
        }

        @objc func editingChanged(_ sender: UITextField) {
            guard !isClearingText else { return }
            if sender.markedTextRange != nil {
                wasComposing = true
                return
            }
            let committed = sender.text ?? ""
            guard !committed.isEmpty else {
                wasComposing = false
                return
            }
            if wasComposing {
                lastCompositionCommitAt = ProcessInfo.processInfo.systemUptime
                wasComposing = false
            }
            isClearingText = true
            sender.text = ""
            isClearingText = false
            parent.onCommitText(committed)
        }

        func textFieldShouldReturn(_ textField: UITextField) -> Bool {
            if textField.markedTextRange != nil {
                return true
            }
            let now = ProcessInfo.processInfo.systemUptime
            if now - lastCompositionCommitAt < 0.06 {
                return false
            }
            parent.onSpecialKey("enter")
            return false
        }
    }
}
