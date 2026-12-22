import DeskPeerCore
import SwiftUI
import UIKit

/// N4 Obsidian Remote Session View (M03–M06, M07-4).
/// Subscribes ONLY to SessionChromeStore (zero rebuilds on 60fps stats/FPS ticks per L-021).
struct N4SessionView: View {
    let engine: WebRTCSessionEngine
    @ObservedObject var chromeStore: SessionChromeStore
    let agentStore: SessionAgentStore
    let terminalStore: SessionTerminalStore
    let fileStore: SessionFileManagerStore
    let telemetry: SessionTelemetryStore
    let onSensitivityChange: (Double) -> Void
    let onHapticsChange: (Bool) -> Void
    let onCodecChange: (VideoCodec) -> Void
    let onBitrateChange: (Int) -> Void
    let onEscalate: (SessionKind, String?) -> Void
    let onRetryWithTurn: () -> Void
    let onDisconnect: () -> Void

    @Environment(\.n4Palette) private var n4
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reducedMotion

    @State private var pointerMode: PointerControlMode
    @State private var sensitivity: Double
    @State private var hapticEnabled: Bool
    @State private var showMouseButtons = true
    @State private var showEdgeMouseButtons = true
    @State private var portraitSplitDeck = true
    @State private var leftDragLocked = false
    @State private var leftPadHeld = false
    @State private var leftEdgeHeld = false
    @State private var rightEdgeHeld = false
    @State private var viewportStore = SessionViewportOverlayStore()
    @State private var sessionOrientation: SessionOrientation = .default
    @State private var controlsVisible = false
    @State private var keyboardOpen = false
    @State private var imeFocusTrigger = 0
    @State private var imeTap = RemoteImeTapCoordinator()
    @State private var activeDrawer: N4SessionDrawer = .none
    @State private var showFileManager = false
    @State private var showHint = true
    @State private var dockOnRight = true
    @State private var dockYFraction = 0.42
    @State private var dockIdle = false
    @State private var dockTouchSeq = 0

    init(
        engine: WebRTCSessionEngine, chromeStore: SessionChromeStore, agentStore: SessionAgentStore, terminalStore: SessionTerminalStore, fileStore: SessionFileManagerStore, telemetry: SessionTelemetryStore,
        initialPointerMode: String, initialSensitivity: Double, initialHaptics: Bool,
        onSensitivityChange: @escaping (Double) -> Void, onHapticsChange: @escaping (Bool) -> Void,
        onCodecChange: @escaping (VideoCodec) -> Void = { _ in },
        onBitrateChange: @escaping (Int) -> Void = { _ in }, onEscalate: @escaping (SessionKind, String?) -> Void = { _, _ in }, onRetryWithTurn: @escaping () -> Void, onDisconnect: @escaping () -> Void
    ) {
        self.engine = engine; self.chromeStore = chromeStore; self.agentStore = agentStore
        self.terminalStore = terminalStore; self.fileStore = fileStore; self.telemetry = telemetry
        self.onSensitivityChange = onSensitivityChange; self.onHapticsChange = onHapticsChange
        self.onCodecChange = onCodecChange
        self.onBitrateChange = onBitrateChange; self.onEscalate = onEscalate; self.onRetryWithTurn = onRetryWithTurn; self.onDisconnect = onDisconnect
        self._pointerMode = State(initialValue: initialPointerMode == "virtual_mouse" ? .virtualMouse : .directTouch)
        self._sensitivity = State(initialValue: initialSensitivity)
        self._hapticEnabled = State(initialValue: initialHaptics)
    }

    @ViewBuilder
    var body: some View {
        let chrome = chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
        if chrome.agentMode {
            N4AgentSessionView(engine: engine, chromeStore: chromeStore, agentStore: agentStore, telemetry: telemetry, onEscalate: onEscalate, onRetryWithTurn: onRetryWithTurn, onDisconnect: onDisconnect)
        } else if chrome.filesMode {
            N4FileManagerView(presentation: .standalone, engine: engine, chromeStore: chromeStore, fileStore: fileStore, telemetry: telemetry, onRetryWithTurn: onRetryWithTurn, onDisconnect: onDisconnect)
        } else if chrome.shellMode || chrome.headlessMode {
            N4TerminalSessionView(engine: engine, chromeStore: chromeStore, terminalStore: terminalStore, telemetry: telemetry, onRetryWithTurn: onRetryWithTurn, onDisconnect: onDisconnect)
        } else {
            desktopSessionBody(chrome: chrome)
        }
    }

    private func desktopSessionBody(chrome: SessionChromeSnapshot) -> some View {
        GeometryReader { proxy in
            let viewportLandscape = proxy.size.width > (proxy.size.height + proxy.safeAreaInsets.bottom)
            let isLandscape = sessionOrientation.isEffectivelyLandscape(viewportIsLandscape: viewportLandscape)
            let showDeck = chrome.phase == .connected && !isLandscape && portraitSplitDeck && chrome.permissions.mouse && !keyboardOpen
            let showVirtualCursor = pointerMode.isVirtualMouse || showDeck
            let autoRotateBinding = Binding<Bool>(
                get: { sessionOrientation.isAuto },
                set: { sessionOrientation = sessionOrientation.withAutoRotate($0, currentlyLandscape: isLandscape) }
            )
            ZStack {
                n4.videoCanvasBg.ignoresSafeArea()

                VStack(spacing: 0) {
                    ZStack {
                        if chrome.phase == .connected {
                            connectedStage(chrome: chrome, isLandscape: isLandscape, showDeck: showDeck)
                        } else {
                            N4SessionLifecycleOverlay(
                                chrome: chrome,
                                onRetryWithTurn: onRetryWithTurn,
                                onExit: onDisconnect
                            )
                        }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)

                    if showDeck {
                        N4PortraitSplitDeck(
                            sensitivity: sensitivity,
                            hapticEnabled: hapticEnabled,
                            dragLocked: leftDragLocked,
                            canControlMouse: chrome.permissions.mouse,
                            onMoveDelta: { dxNorm, dyNorm in
                                viewportStore.moveCursorRelative(dxNorm: dxNorm, dyNorm: dyNorm, engine: engine)
                            },
                            onScroll: { dy in engine.wheelLast(delta: dy) },
                            onLeftClick: { engine.clickLast(button: "left"); imeTap.handleSessionPrimaryTap(chromeStore: chromeStore, engine: engine, telemetry: telemetry, isTrackpad: true, onOpenIme: openSystemIme) },
                            onRightClick: { engine.clickLast(button: "right") },
                            onToggleDragLock: {
                                leftDragLocked.toggle()
                                if leftDragLocked { engine.mouseDownLast(button: "left") } else { engine.mouseUpLast(button: "left") }
                            }
                        )
                    }
                }

                N4SessionDrawerHost(
                    activeDrawer: $activeDrawer, landscape: isLandscape, chrome: chrome, telemetry: telemetry,
                    pointerMode: $pointerMode, showMouseButtons: $showMouseButtons, showEdgeMouseButtons: $showEdgeMouseButtons,
                    portraitSplitDeck: $portraitSplitDeck, autoRotate: autoRotateBinding, sensitivity: $sensitivity, hapticEnabled: $hapticEnabled,
                    onSelectMonitor: { id in engine.switchMonitor(id); viewportStore.resetZoom(); activeDrawer = .none },
                    onFps: { engine.selectFps($0) }, onResolution: { engine.selectResolution($0) },
                    onCodec: { codec in engine.selectCodec(codec); onCodecChange(codec) },
                    onBitrateMbps: { mbps in engine.selectBitrateCapMbps(mbps); onBitrateChange(mbps) },
                    onRetryWithTurn: { activeDrawer = .none; onRetryWithTurn() },
                    onSensitivityChange: onSensitivityChange, onHapticsChange: onHapticsChange
                )
            }
            .onAppear {
                AppOrientationController.shared.apply(sessionOrientation: sessionOrientation)
                engine.setHideRemoteCursor(showVirtualCursor)
            }
            .onChange(of: showVirtualCursor) { hide in
                engine.setHideRemoteCursor(hide)
            }
        }
        .ignoresSafeArea(.keyboard)
        .preferredColorScheme(n4.dark ? .dark : .light)
        .statusBarHidden(chrome.phase == .connected && !controlsVisible && !showFileManager)
        .fullScreenCover(isPresented: $showFileManager) {
            N4FileManagerView(
                presentation: .overlay(onClose: { showFileManager = false }),
                engine: engine, chromeStore: chromeStore, fileStore: fileStore,
                telemetry: telemetry, onRetryWithTurn: onRetryWithTurn, onDisconnect: onDisconnect
            )
            .environment(\.n4Palette, n4)
        }
        .onChange(of: sessionOrientation) { next in
            AppOrientationController.shared.apply(sessionOrientation: next)
        }
        .onChange(of: pointerMode) { _ in
            releaseDragLockIfNeeded()
        }
        .onDisappear {
            imeTap.clearPending()
            releaseDragLockIfNeeded()
            AppOrientationController.shared.resetToDefault()
        }
        .onChange(of: chrome.remoteCursorShape) { shape in
            imeTap.handleCursorShapeChanged(enabled: chrome.phase == .connected && chrome.permissions.keyboard, shape: shape, onOpenIme: openSystemIme)
        }
        .onChange(of: chrome.remoteTextInputFocusSeq) { seq in
            if seq > 0 { imeTap.handleTextInputFocus(enabled: chrome.phase == .connected && chrome.permissions.keyboard, onOpenIme: openSystemIme) }
        }
        .onChange(of: scenePhase) { phase in
            engine.setBackgrounded(phase != .active)
        }
        .task(id: chrome.phase == .connected) {
            guard chrome.phase == .connected, showHint else { return }
            try? await Task.sleep(nanoseconds: UInt64(N4MotionTokensGen.autoHideHintDelaySeconds * 1_000_000_000))
            if !Task.isCancelled {
                withAnimation(N4Motion.feedback(reduced: reducedMotion)) { showHint = false }
            }
        }
        .task(id: "\(dockTouchSeq)-\(controlsVisible)-\(keyboardOpen)-\(chrome.phase == .connected)") {
            guard chrome.phase == .connected, !controlsVisible, !keyboardOpen else {
                dockIdle = false
                return
            }
            dockIdle = false
            try? await Task.sleep(nanoseconds: UInt64(N4MotionTokensGen.dockIdleDelaySeconds * 1_000_000_000))
            if !Task.isCancelled {
                withAnimation(N4Motion.feedback(reduced: reducedMotion)) { dockIdle = true }
            }
        }
    }

    @ViewBuilder
    private func connectedStage(chrome: SessionChromeSnapshot, isLandscape: Bool, showDeck: Bool) -> some View {
        ZStack {
            MetalVideoView(
                engine: engine, viewportStore: viewportStore, trackpadMode: pointerMode.isVirtualMouse || showDeck,
                leftPressed: leftPadHeld || leftEdgeHeld, leftDragLocked: leftDragLocked, externalMouseButtonHeld: leftEdgeHeld || rightEdgeHeld,
                remoteWidth: chrome.frameWidth, remoteHeight: chrome.frameHeight, remoteScreenLocked: chrome.remoteScreenLocked, targetPlatform: chrome.targetPlatform,
                canMouse: chrome.permissions.screen && chrome.permissions.mouse,
                sensitivity: sensitivity, hapticEnabled: hapticEnabled,
                onReleaseDragLock: { releaseDragLockIfNeeded() },
                onThreeFingerDown: {
                    withAnimation(N4Motion.hudSlide(reduced: reducedMotion)) {
                        controlsVisible.toggle()
                        if controlsVisible { imeTap.clearPending(); keyboardOpen = false }
                    }
                    showHint = false; dockTouchSeq += 1
                },
                onThreeFingerUp: {
                    if chrome.permissions.keyboard {
                        if keyboardOpen { imeTap.clearPending(); keyboardOpen = false } else { openSystemIme() }
                    }
                    showHint = false; dockTouchSeq += 1
                },
                onPrimaryTap: { tx, ty, px, py, trackpad in
                    imeTap.handleSessionPrimaryTap(chromeStore: chromeStore, engine: engine, telemetry: telemetry, tapX: tx, tapY: ty, prevX: px, prevY: py, isTrackpad: trackpad, onOpenIme: openSystemIme)
                }
            )
            .ignoresSafeArea()
            // Landscape rails cover a full-width 16:9 desktop; reserve the band.
            .padding(.top, isLandscape && controlsVisible ? 56 : 0)
            .padding(.bottom, isLandscape && controlsVisible ? 120 : 0)
            if chrome.permissions.keyboard {
                SystemImeBridgeField(
                    isFocused: $keyboardOpen,
                    focusTrigger: imeFocusTrigger,
                    directInput: chrome.remoteScreenLocked,
                    onCommitText: { text in
                        for act in TextInputHelper.splitCommitEvents(text) {
                            switch act {
                            case .text(let chunk):
                                engine.sendInput(InputEvent(type: "text", text: chunk))
                            case .enter:
                                sendKey("enter")
                            }
                        }
                    },
                    onSpecialKey: { sendKey($0) }
                )
                .frame(width: 1, height: 1)
                .opacity(0.01)
            }

            if pointerMode.isVirtualMouse && !showDeck && showMouseButtons && chrome.permissions.mouse && !keyboardOpen {
                VirtualMouseButtonPadLayer(
                    controlsVisible: controlsVisible,
                    leftDragLocked: leftDragLocked,
                    hapticEnabled: hapticEnabled,
                    sensitivity: sensitivity,
                    onLeftPressChanged: { pressed in
                        leftPadHeld = pressed
                        if pressed { engine.mouseDownLast(button: "left") } else { engine.mouseUpLast(button: "left") }
                    },
                    onToggleLeftDragLock: {
                        leftDragLocked.toggle()
                        if leftDragLocked { engine.mouseDownLast(button: "left") } else { engine.mouseUpLast(button: "left") }
                    },
                    onRightDown: { engine.mouseDownLast(button: "right") },
                    onRightUp: { engine.mouseUpLast(button: "right") },
                    onScroll: { engine.wheelLast(delta: $0) },
                    onMovePointer: { dxNorm, dyNorm in viewportStore.moveCursorRelative(dxNorm: dxNorm, dyNorm: dyNorm, engine: engine) },
                    onTapLeftClick: { engine.clickLast(button: "left"); imeTap.handleSessionPrimaryTap(chromeStore: chromeStore, engine: engine, telemetry: telemetry, isTrackpad: true, onOpenIme: openSystemIme) }
                )
            }

            N4EdgeMouseHoldOverlay(
                isLandscape: isLandscape, canControlMouse: chrome.permissions.mouse, keyboardOpen: keyboardOpen,
                showEdgeMouseButtons: showEdgeMouseButtons, portraitSplitDeckVisible: showDeck, isVirtualMouse: pointerMode.isVirtualMouse, dockOnRight: dockOnRight,
                leftHeld: leftEdgeHeld, rightHeld: rightEdgeHeld, hapticEnabled: hapticEnabled,
                onLeftPressChanged: { pressed in
                    guard pressed != leftEdgeHeld else { return }
                    leftEdgeHeld = pressed
                    if !leftDragLocked { if pressed { engine.mouseDownLast(button: "left") } else { engine.mouseUpLast(button: "left") } }
                },
                onRightPressChanged: { pressed in
                    guard pressed != rightEdgeHeld else { return }
                    rightEdgeHeld = pressed
                    if pressed { engine.mouseDownLast(button: "right") } else { engine.mouseUpLast(button: "right") }
                }
            )

            N4FloatingDockOverlay(
                onRightEdge: $dockOnRight,
                yFraction: $dockYFraction,
                controlsVisible: controlsVisible,
                keyboardOpen: keyboardOpen,
                keyboardAllowed: chrome.permissions.keyboard,
                dimmed: dockIdle && !controlsVisible,
                onToggleControls: {
                    withAnimation(N4Motion.hudSlide(reduced: reducedMotion)) {
                        controlsVisible.toggle()
                        if controlsVisible { imeTap.clearPending(); keyboardOpen = false }
                    }
                    showHint = false; dockTouchSeq += 1
                },
                onToggleKeyboard: {
                    if keyboardOpen { imeTap.clearPending(); keyboardOpen = false; dockTouchSeq += 1 } else { openSystemIme() }
                }
            )

            N4SessionWarningBanner(
                warning: chrome.warning,
                controlsVisible: controlsVisible,
                showHint: showHint,
                keyboardOpen: keyboardOpen,
                remoteScreenLocked: chrome.remoteScreenLocked,
                remoteSecureDesktopBlocked: chrome.remoteSecureDesktopBlocked,
                keyboardAllowed: chrome.permissions.keyboard,
                onDismiss: { engine.clearWarning() },
                onRevealPasswordBox: {
                    engine.triggerSystemAction(InputMappings.systemActionRevealPasswordPrompt)
                    openSystemIme()
                }
            )

            N4ZoomStepperPill(viewportStore: viewportStore, controlsVisible: controlsVisible)

            if controlsVisible {
                VStack {
                    N4SessionTopHud(
                        telemetry: telemetry,
                        targetName: chrome.targetName,
                        isViewOnly: !chrome.permissions.mouse && !chrome.permissions.keyboard,
                        onDisconnect: onDisconnect
                    )
                    .padding(.top, 10)
                    Spacer()
                    VStack(spacing: 6) {
                        if chrome.permissions.keyboard {
                            N4SessionShortcutStrip(targetPlatform: chrome.targetPlatform, onSendShortcut: sendShortcut)
                        }
                        N4SessionToolRail(
                            chrome: chrome,
                            pointerMode: pointerMode,
                            isLandscape: isLandscape,
                            portraitSplitDeck: portraitSplitDeck,
                            onTogglePointerMode: { pointerMode = pointerMode.toggled() },
                            onToggleSplitDeck: { portraitSplitDeck.toggle() },
                            onToggleOrientation: { sessionOrientation = sessionOrientation.toggled(currentlyLandscape: isLandscape); dockTouchSeq += 1 },
                            onToggleRotationLock: {
                                sessionOrientation = sessionOrientation.withRotationLock(!sessionOrientation.isLocked)
                                dockTouchSeq += 1
                            },
                            rotationLocked: sessionOrientation.isLocked,
                            onShowAllWindows: { engine.triggerSystemAction(InputMappings.systemActionShowAllWindows) },
                            onShowDesktop: { engine.triggerSystemAction(InputMappings.systemActionShowDesktop) },
                            onKeyboard: openSystemIme,
                            onFiles: { controlsVisible = false; imeTap.clearPending(); keyboardOpen = false; showFileManager = true },
                            onMonitor: { activeDrawer = .monitors },
                            onQuality: { activeDrawer = .quality },
                            onGestures: { activeDrawer = .gestures },
                            onDisconnect: onDisconnect
                        )
                    }
                    .padding(.bottom, 10)
                }
                .transition(.opacity)
            }
        }
    }

    private func sendKey(_ key: String) {
        engine.sendInput(InputEvent(type: "key", action: "down", key: key))
        engine.sendInput(InputEvent(type: "key", action: "up", key: key))
    }

    private func sendShortcut(_ mods: [String], _ key: String) {
        for m in mods { engine.sendInput(InputEvent(type: "key", action: "down", key: m)) }
        engine.sendInput(InputEvent(type: "key", action: "down", key: key))
        engine.sendInput(InputEvent(type: "key", action: "up", key: key))
        for m in mods.reversed() { engine.sendInput(InputEvent(type: "key", action: "up", key: m)) }
    }

    private func openSystemIme() {
        let chrome = chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
        guard chrome.permissions.keyboard else { return }
        controlsVisible = false; keyboardOpen = true; showHint = false; imeFocusTrigger += 1; dockTouchSeq += 1
    }

    private func releaseDragLockIfNeeded() {
        if leftDragLocked || leftPadHeld || leftEdgeHeld { engine.mouseUpLast(button: "left") }
        if rightEdgeHeld { engine.mouseUpLast(button: "right") }
        leftDragLocked = false; leftPadHeld = false; leftEdgeHeld = false; rightEdgeHeld = false
    }
}
