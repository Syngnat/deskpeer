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
    let onEncoderSpeedChange: (EncoderSpeed) -> Void
    let onBitrateChange: (Int) -> Void
    let onRetryWithTurn: () -> Void
    let onDisconnect: () -> Void

    @Environment(\.n4Palette) private var n4
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.accessibilityReduceMotion) private var reducedMotion

    @State private var pointerMode: PointerControlMode
    @State private var sensitivity: Double
    @State private var hapticEnabled: Bool
    @State private var showMouseButtons = true
    @State private var portraitSplitDeck = true
    @State private var leftDragLocked = false
    @State private var leftPadHeld = false
    @State private var virtualCursor = CGPoint(x: 0.5, y: 0.5)
    @State private var videoZoom: Double = 1.0
    @State private var videoPanX: Double = 0.0
    @State private var videoPanY: Double = 0.0
    @State private var zoomCommandSeq = 0
    @State private var requestedZoom: Double? = nil
    @State private var sessionOrientation: SessionOrientation = .default
    @State private var controlsVisible = false
    @State private var keyboardOpen = false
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
        onCodecChange: @escaping (VideoCodec) -> Void = { _ in }, onEncoderSpeedChange: @escaping (EncoderSpeed) -> Void = { _ in },
        onBitrateChange: @escaping (Int) -> Void = { _ in }, onRetryWithTurn: @escaping () -> Void, onDisconnect: @escaping () -> Void
    ) {
        self.engine = engine; self.chromeStore = chromeStore; self.agentStore = agentStore
        self.terminalStore = terminalStore; self.fileStore = fileStore; self.telemetry = telemetry
        self.onSensitivityChange = onSensitivityChange; self.onHapticsChange = onHapticsChange
        self.onCodecChange = onCodecChange; self.onEncoderSpeedChange = onEncoderSpeedChange
        self.onBitrateChange = onBitrateChange; self.onRetryWithTurn = onRetryWithTurn; self.onDisconnect = onDisconnect
        self._pointerMode = State(initialValue: initialPointerMode == "virtual_mouse" ? .virtualMouse : .directTouch)
        self._sensitivity = State(initialValue: initialSensitivity)
        self._hapticEnabled = State(initialValue: initialHaptics)
    }

    @ViewBuilder
    var body: some View {
        let chrome = chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
        if chrome.agentMode {
            N4AgentSessionView(engine: engine, chromeStore: chromeStore, agentStore: agentStore, telemetry: telemetry, onRetryWithTurn: onRetryWithTurn, onDisconnect: onDisconnect)
        } else if chrome.filesMode {
            N4FileManagerView(presentation: .standalone, engine: engine, chromeStore: chromeStore, fileStore: fileStore, telemetry: telemetry, onRetryWithTurn: onRetryWithTurn, onDisconnect: onDisconnect)
        } else if chrome.shellMode || chrome.headlessMode {
            N4TerminalSessionView(engine: engine, chromeStore: chromeStore, terminalStore: terminalStore, telemetry: telemetry, onRetryWithTurn: onRetryWithTurn, onDisconnect: onDisconnect)
        } else {
            desktopSessionBody(chrome: chrome)
        }
    }

    private func desktopSessionBody(chrome: SessionChromeSnapshot) -> some View {
        let isLandscape = (sessionOrientation == .landscape)
        let showDeck = chrome.phase == .connected && !isLandscape && portraitSplitDeck && chrome.permissions.mouse && !keyboardOpen
        return ZStack {
            n4.stageBg.ignoresSafeArea()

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
                            let nx = min(max(Double(virtualCursor.x) + dxNorm, 0.0), 1.0)
                            let ny = min(max(Double(virtualCursor.y) + dyNorm, 0.0), 1.0)
                            virtualCursor = CGPoint(x: nx, y: ny)
                            engine.sendPointer(InputEvent(type: "mouse", action: "move", x: nx, y: ny))
                        },
                        onScroll: { dy in engine.wheelLast(delta: dy) },
                        onLeftClick: { engine.clickLast(button: "left") },
                        onRightClick: { engine.clickLast(button: "right") },
                        onToggleDragLock: {
                            leftDragLocked.toggle()
                            if leftDragLocked { engine.mouseDownLast(button: "left") } else { engine.mouseUpLast(button: "left") }
                        }
                    )
                }
            }

            N4SessionDrawerHost(
                activeDrawer: $activeDrawer,
                landscape: isLandscape,
                chrome: chrome,
                telemetry: telemetry,
                pointerMode: $pointerMode,
                showMouseButtons: $showMouseButtons,
                portraitSplitDeck: $portraitSplitDeck,
                sensitivity: $sensitivity,
                hapticEnabled: $hapticEnabled,
                onSelectMonitor: { id in
                    engine.switchMonitor(id)
                    stepZoom(1.0)
                    activeDrawer = .none
                },
                onFps: { engine.selectFps($0) },
                onResolution: { engine.selectResolution($0) },
                onCodec: { codec in engine.selectCodec(codec); onCodecChange(codec) },
                onEncoderSpeed: { speed in engine.selectEncoderSpeed(speed); onEncoderSpeedChange(speed) },
                onBitrateMbps: { mbps in engine.selectBitrateCapMbps(mbps); onBitrateChange(mbps) },
                onRetryWithTurn: {
                    activeDrawer = .none
                    onRetryWithTurn()
                },
                onSensitivityChange: onSensitivityChange,
                onHapticsChange: onHapticsChange
            )
        }
        .preferredColorScheme(.dark)
        .statusBarHidden(chrome.phase == .connected && !controlsVisible && !showFileManager)
        .fullScreenCover(isPresented: $showFileManager) {
            N4FileManagerView(
                presentation: .overlay(onClose: { showFileManager = false }),
                engine: engine, chromeStore: chromeStore, fileStore: fileStore,
                telemetry: telemetry, onRetryWithTurn: onRetryWithTurn, onDisconnect: onDisconnect
            )
            .environment(\.n4Palette, n4)
        }
        .onAppear {
            AppOrientationController.shared.apply(sessionOrientation: sessionOrientation)
        }
        .onChange(of: sessionOrientation) { next in
            AppOrientationController.shared.apply(sessionOrientation: next)
        }
        .onDisappear {
            releaseDragLockIfNeeded()
            AppOrientationController.shared.resetToDefault()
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
                engine: engine,
                trackpadMode: pointerMode.isVirtualMouse || showDeck,
                leftDragLocked: leftDragLocked,
                remoteWidth: chrome.frameWidth,
                remoteHeight: chrome.frameHeight,
                canMouse: chrome.permissions.screen && chrome.permissions.mouse,
                sensitivity: sensitivity,
                hapticEnabled: hapticEnabled,
                onCursorTransformChange: { cursor, zoom, panX, panY in
                    virtualCursor = cursor
                    videoZoom = zoom
                    videoPanX = panX
                    videoPanY = panY
                },
                onReleaseDragLock: { releaseDragLockIfNeeded() },
                onThreeFingerDown: {
                    withAnimation(N4Motion.hudSlide(reduced: reducedMotion)) { controlsVisible.toggle() }
                    showHint = false
                    dockTouchSeq += 1
                },
                onThreeFingerUp: {
                    if chrome.permissions.keyboard { keyboardOpen.toggle() }
                    showHint = false
                    dockTouchSeq += 1
                },
                zoomCommandSeq: zoomCommandSeq,
                requestedZoom: requestedZoom
            )
            .ignoresSafeArea()

            if pointerMode.isVirtualMouse || showDeck {
                GeometryReader { geo in
                    let mon = chrome.monitors.first(where: { $0.id == chrome.selectedMonitor })
                    let rw = chrome.frameWidth ?? mon?.width ?? 1920
                    let rh = chrome.frameHeight ?? mon?.height ?? 1080
                    if let pt = VirtualMouseMath.cursorScreenPosition(
                        normalizedX: Double(virtualCursor.x),
                        normalizedY: Double(virtualCursor.y),
                        viewWidth: Double(geo.size.width),
                        viewHeight: Double(geo.size.height),
                        remoteWidth: rw,
                        remoteHeight: rh,
                        zoomScale: videoZoom,
                        panX: videoPanX,
                        panY: videoPanY
                    ) {
                        VirtualMouseCursorView(leftPressed: leftPadHeld || leftDragLocked)
                            .position(x: pt.x + 14, y: pt.y + 14)
                    }
                }
                .ignoresSafeArea()
                .allowsHitTesting(false)
            }

            if chrome.permissions.keyboard {
                SystemImeBridgeField(
                    isFocused: $keyboardOpen,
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
                    onScroll: { engine.wheelLast(delta: $0) }
                )
            }

            if !keyboardOpen {
                N4FloatingDockOverlay(
                    onRightEdge: $dockOnRight,
                    yFraction: $dockYFraction,
                    controlsVisible: controlsVisible,
                    keyboardAllowed: chrome.permissions.keyboard,
                    dimmed: dockIdle && !controlsVisible,
                    onToggleControls: {
                        withAnimation(N4Motion.hudSlide(reduced: reducedMotion)) { controlsVisible.toggle() }
                        showHint = false
                        dockTouchSeq += 1
                    },
                    onOpenKeyboard: {
                        controlsVisible = false
                        keyboardOpen = true
                        showHint = false
                        dockTouchSeq += 1
                    }
                )
            }

            N4SessionWarningBanner(
                warning: chrome.warning,
                controlsVisible: controlsVisible,
                showHint: showHint,
                keyboardOpen: keyboardOpen,
                onDismiss: { engine.clearWarning() }
            )

            if videoZoom > TouchGestureMath.zoomSnapThreshold || controlsVisible {
                VStack {
                    Spacer()
                    HStack {
                        Spacer()
                        N4ZoomStepperPill(zoom: videoZoom) { stepZoom($0) }
                            .padding(.trailing, 14)
                            .padding(.bottom, controlsVisible ? 124 : 14)
                    }
                }
            }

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
                            onToggleOrientation: { sessionOrientation = sessionOrientation.toggled(); dockTouchSeq += 1 },
                            onShowAllWindows: { engine.triggerSystemAction(InputMappings.systemActionShowAllWindows) },
                            onShowDesktop: { engine.triggerSystemAction(InputMappings.systemActionShowDesktop) },
                            onKeyboard: { controlsVisible = false; keyboardOpen = true },
                            onFiles: { controlsVisible = false; keyboardOpen = false; showFileManager = true },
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

    private func stepZoom(_ target: Double) {
        requestedZoom = target
        zoomCommandSeq += 1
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

    private func releaseDragLockIfNeeded() {
        if leftDragLocked || leftPadHeld {
            engine.mouseUpLast(button: "left")
        }
        leftDragLocked = false
        leftPadHeld = false
    }
}
