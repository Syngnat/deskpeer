import DeskPeerCore
import MetalKit
import QuartzCore
import SwiftUI
import UIKit
import WebRTC

/// Isolated viewport overlay state shared between `MetalVideoView`, `N4PortraitSplitDeck`,
/// and discrete zoom stepper UI.
///
/// Cursor position and pan offsets are intentionally NOT `@Published` so 60-120Hz touch
/// movement updates the synchronous `CALayer` cursor and `RTCMTLVideoView` frame directly
/// with zero SwiftUI body rebuilds and zero 1-frame `DispatchQueue.main.async` lag.
/// Only discrete `zoomBucket` (0.1x increments) and `isZoomed` are `@Published` for leaf
/// zoom controls.
final class SessionViewportOverlayStore: ObservableObject {
    @Published private(set) var zoomBucket: Int = 10
    @Published private(set) var isZoomed: Bool = false

    private(set) var cursor: CGPoint = CGPoint(x: 0.5, y: 0.5)
    private(set) var zoomScale: Double = TouchGestureMath.minZoom
    private(set) var panX: Double = 0.0
    private(set) var panY: Double = 0.0

    weak var coordinator: MetalVideoView.Coordinator?

    var zoomDisplayValue: Double {
        Double(zoomBucket) / 10.0
    }

    func updateZoomState(zoom: Double, panX: Double, panY: Double) {
        self.zoomScale = zoom
        self.panX = panX
        self.panY = panY
        let nextZoomed = zoom > TouchGestureMath.zoomSnapThreshold
        let nextBucket = Int((zoom * 10.0).rounded())
        if isZoomed != nextZoomed {
            isZoomed = nextZoomed
        }
        if zoomBucket != nextBucket {
            zoomBucket = nextBucket
        }
    }

    func setCursor(_ point: CGPoint) {
        cursor = CGPoint(
            x: min(max(point.x, 0.0), 1.0),
            y: min(max(point.y, 0.0), 1.0)
        )
    }

    func moveCursorRelative(dxNorm: Double, dyNorm: Double, engine: WebRTCSessionEngine) {
        let nx = min(max(Double(cursor.x) + dxNorm, 0.0), 1.0)
        let ny = min(max(Double(cursor.y) + dyNorm, 0.0), 1.0)
        let next = CGPoint(x: nx, y: ny)
        cursor = next
        coordinator?.syncCursorFromExternal(next, autoPan: true)
        engine.sendPointer(InputEvent(type: "mouse", action: "move", x: nx, y: ny))
    }

    func stepZoom(_ targetZoom: Double) {
        coordinator?.applyExternalZoom(targetZoom)
    }

    func resetZoom() {
        stepZoom(TouchGestureMath.minZoom)
    }
}

struct MetalVideoView: UIViewRepresentable {
    let engine: WebRTCSessionEngine
    let viewportStore: SessionViewportOverlayStore
    let trackpadMode: Bool
    let leftPressed: Bool
    let leftDragLocked: Bool
    var externalMouseButtonHeld: Bool = false
    let remoteWidth: Int?
    let remoteHeight: Int?
    var remoteScreenLocked: Bool = false
    var targetPlatform: String = "unknown"
    let canMouse: Bool
    let sensitivity: Double
    let hapticEnabled: Bool
    let onReleaseDragLock: () -> Void
    let onThreeFingerDown: () -> Void
    let onThreeFingerUp: () -> Void
    var onPrimaryTap: (Double, Double, Double, Double, Bool) -> Void = { _, _, _, _, _ in }

    func makeCoordinator() -> Coordinator {
        Coordinator(
            engine: engine,
            viewportStore: viewportStore,
            trackpadMode: trackpadMode,
            leftPressed: leftPressed,
            leftDragLocked: leftDragLocked,
            externalMouseButtonHeld: externalMouseButtonHeld,
            remoteWidth: remoteWidth,
            remoteHeight: remoteHeight,
            remoteScreenLocked: remoteScreenLocked,
            targetPlatform: targetPlatform,
            canMouse: canMouse,
            sensitivity: sensitivity,
            hapticEnabled: hapticEnabled,
            onReleaseDragLock: onReleaseDragLock,
            onThreeFingerDown: onThreeFingerDown,
            onThreeFingerUp: onThreeFingerUp,
            onPrimaryTap: onPrimaryTap
        )
    }

    func makeUIView(context: Context) -> TouchContainerView {
        let container = TouchContainerView()
        container.backgroundColor = UIColor(red: 0.05, green: 0.04, blue: 0.06, alpha: 1.0)
        container.clipsToBounds = true
        container.isMultipleTouchEnabled = true

        let renderer: UIView & RTCVideoRenderer
        if let customMetal = ZoomableMetalVideoView(metalFrame: container.bounds) {
            customMetal.renderDelegate = context.coordinator
            renderer = customMetal
        } else {
            let fallback = RTCMTLVideoView(frame: container.bounds)
            fallback.videoContentMode = .scaleAspectFit
            fallback.delegate = context.coordinator
            fallback.isUserInteractionEnabled = false
            renderer = fallback
        }
        container.addSubview(renderer)
        container.rendererView = renderer

        let cursorView = VirtualMouseCursorOverlayView(frame: container.bounds)
        cursorView.isUserInteractionEnabled = false
        container.addSubview(cursorView)
        container.cursorOverlayView = cursorView

        context.coordinator.containerView = container
        context.coordinator.rendererView = renderer
        context.coordinator.cursorOverlayView = cursorView
        container.coordinator = context.coordinator
        viewportStore.coordinator = context.coordinator
        engine.attachRenderer(renderer)
        Self.configureHighRefreshRate(in: renderer)

        let tap = UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.handleTap(_:)))
        let twoFingerTap = UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.handleRightClick(_:)))
        twoFingerTap.numberOfTouchesRequired = 2
        let longPress = UILongPressGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.handleLongPress(_:)))
        longPress.minimumPressDuration = 0.42
        let pinch = UIPinchGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.handlePinch(_:)))
        let pan = UIPanGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.handlePan(_:)))
        pan.minimumNumberOfTouches = 1
        pan.maximumNumberOfTouches = 2
        let swipeDown = UISwipeGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.handleThreeFingerSwipe(_:)))
        swipeDown.numberOfTouchesRequired = 3
        swipeDown.direction = .down
        let swipeUp = UISwipeGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.handleThreeFingerSwipe(_:)))
        swipeUp.numberOfTouchesRequired = 3
        swipeUp.direction = .up

        tap.require(toFail: longPress)
        pinch.delegate = context.coordinator
        pan.delegate = context.coordinator

        container.addGestureRecognizer(tap)
        container.addGestureRecognizer(twoFingerTap)
        container.addGestureRecognizer(longPress)
        container.addGestureRecognizer(pinch)
        container.addGestureRecognizer(pan)
        container.addGestureRecognizer(swipeDown)
        container.addGestureRecognizer(swipeUp)
        context.coordinator.refreshCursorOverlay(in: container)
        return container
    }

    func updateUIView(_ uiView: TouchContainerView, context: Context) {
        let wasTrackpad = context.coordinator.trackpadMode
        context.coordinator.trackpadMode = trackpadMode
        context.coordinator.leftPressed = leftPressed
        context.coordinator.leftDragLocked = leftDragLocked
        context.coordinator.externalMouseButtonHeld = externalMouseButtonHeld
        context.coordinator.canMouse = canMouse
        context.coordinator.sensitivity = min(max(sensitivity, 0.5), 2.5)
        context.coordinator.hapticEnabled = hapticEnabled
        let wasLocked = context.coordinator.remoteScreenLocked
        context.coordinator.remoteScreenLocked = remoteScreenLocked
        context.coordinator.targetPlatform = targetPlatform
        if let rw = remoteWidth, let rh = remoteHeight, rw > 0, rh > 0 {
            context.coordinator.remoteVideoSize = CGSize(width: rw, height: rh)
        }
        context.coordinator.onReleaseDragLock = onReleaseDragLock
        context.coordinator.onThreeFingerDown = onThreeFingerDown
        context.coordinator.onThreeFingerUp = onThreeFingerUp
        context.coordinator.onPrimaryTap = onPrimaryTap
        viewportStore.coordinator = context.coordinator
        if trackpadMode && !wasTrackpad {
            let (px, py) = engine.currentPointerPosition()
            context.coordinator.syncCursorFromExternal(CGPoint(x: px, y: py))
        } else {
            if wasLocked != remoteScreenLocked {
                context.coordinator.refreshKeyboardLiftIfNeeded(in: uiView)
            }
            context.coordinator.refreshCursorOverlay(in: uiView)
        }
    }

    static func configureHighRefreshRate(in rootView: UIView?) {
        guard let rootView else { return }
        let maxFps = max(60, rootView.window?.screen.maximumFramesPerSecond ?? UIScreen.main.maximumFramesPerSecond)
        if let zoomable = rootView as? DeskPeerZoomableVideoRenderer {
            zoomable.updatePreferredFramesPerSecond(maxFps)
            return
        }
        applyPreferredFramesPerSecond(maxFps, in: rootView)
    }

    private static func applyPreferredFramesPerSecond(_ fps: Int, in view: UIView) {
        if let mtkView = view as? MTKView, mtkView.preferredFramesPerSecond != fps {
            mtkView.preferredFramesPerSecond = fps
        }
        for subview in view.subviews {
            applyPreferredFramesPerSecond(fps, in: subview)
        }
    }

    fileprivate static func applyContentScaleFactor(_ scale: CGFloat, in view: UIView) {
        if abs(view.contentScaleFactor - scale) > 0.01 {
            view.contentScaleFactor = scale
        }
        if let mtkView = view as? MTKView, abs(mtkView.contentScaleFactor - scale) > 0.01 {
            mtkView.contentScaleFactor = scale
        }
        for subview in view.subviews {
            applyContentScaleFactor(scale, in: subview)
        }
    }

    final class TouchContainerView: UIView {
        weak var coordinator: Coordinator?
        weak var rendererView: UIView?
        weak var cursorOverlayView: VirtualMouseCursorOverlayView?

        override func didMoveToWindow() {
            super.didMoveToWindow()
            MetalVideoView.configureHighRefreshRate(in: rendererView ?? self)
        }

        override func layoutSubviews() {
            super.layoutSubviews()
            if let coordinator {
                coordinator.reapplyZoomTransform(in: self)
            } else {
                cursorOverlayView?.frame = bounds
            }
        }
    }

    /// Synchronous CoreAnimation virtual mouse cursor rendered directly inside
    /// `TouchContainerView` with zero SwiftUI rebuilds and zero 1-frame dispatch lag.
    final class VirtualMouseCursorOverlayView: UIView {
        private let cursorContainerLayer = CALayer()
        private let pressRingLayer = CAShapeLayer()
        private let arrowOutlineLayer = CAShapeLayer()
        private let arrowFillLayer = CAShapeLayer()

        override init(frame: CGRect) {
            super.init(frame: frame)
            backgroundColor = .clear
            isUserInteractionEnabled = false
            setupLayers()
        }

        required init?(coder: NSCoder) {
            super.init(coder: coder)
            backgroundColor = .clear
            isUserInteractionEnabled = false
            setupLayers()
        }

        private func setupLayers() {
            let size: CGFloat = 28.0
            cursorContainerLayer.anchorPoint = .zero
            cursorContainerLayer.bounds = CGRect(x: 0, y: 0, width: size, height: size)
            cursorContainerLayer.isHidden = true

            let ringPath = UIBezierPath(ovalIn: CGRect(x: -7, y: -7, width: 18, height: 18))
            pressRingLayer.path = ringPath.cgPath
            pressRingLayer.fillColor = UIColor(red: 0.25, green: 0.68, blue: 1.0, alpha: 0.28).cgColor
            pressRingLayer.strokeColor = UIColor(red: 0.25, green: 0.68, blue: 1.0, alpha: 1.0).cgColor
            pressRingLayer.lineWidth = 2.0
            pressRingLayer.isHidden = true

            let arrow = UIBezierPath()
            arrow.move(to: .zero)
            arrow.addLine(to: CGPoint(x: 0, y: size * 0.80))
            arrow.addLine(to: CGPoint(x: size * 0.23, y: size * 0.62))
            arrow.addLine(to: CGPoint(x: size * 0.39, y: size * 0.94))
            arrow.addLine(to: CGPoint(x: size * 0.53, y: size * 0.87))
            arrow.addLine(to: CGPoint(x: size * 0.37, y: size * 0.56))
            arrow.addLine(to: CGPoint(x: size * 0.64, y: size * 0.55))
            arrow.close()

            arrowOutlineLayer.path = arrow.cgPath
            arrowOutlineLayer.fillColor = UIColor.clear.cgColor
            arrowOutlineLayer.strokeColor = UIColor.white.cgColor
            arrowOutlineLayer.lineWidth = 3.2
            arrowOutlineLayer.lineCap = .round
            arrowOutlineLayer.lineJoin = .round
            arrowOutlineLayer.shadowColor = UIColor.black.cgColor
            arrowOutlineLayer.shadowOpacity = 0.45
            arrowOutlineLayer.shadowRadius = 2.0
            arrowOutlineLayer.shadowOffset = CGSize(width: 1.0, height: 1.5)

            arrowFillLayer.path = arrow.cgPath
            arrowFillLayer.fillColor = UIColor(red: 0.05, green: 0.06, blue: 0.08, alpha: 1.0).cgColor

            cursorContainerLayer.addSublayer(pressRingLayer)
            cursorContainerLayer.addSublayer(arrowOutlineLayer)
            cursorContainerLayer.addSublayer(arrowFillLayer)
            layer.addSublayer(cursorContainerLayer)
        }

        func update(visible: Bool, screenPoint: CGPoint?, leftPressed: Bool) {
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            defer { CATransaction.commit() }
            guard visible, let screenPoint else {
                cursorContainerLayer.isHidden = true
                return
            }
            cursorContainerLayer.isHidden = false
            cursorContainerLayer.position = screenPoint
            pressRingLayer.isHidden = !leftPressed
        }
    }

    final class Coordinator: NSObject, RTCVideoViewDelegate, UIGestureRecognizerDelegate {
        private let engine: WebRTCSessionEngine
        private let viewportStore: SessionViewportOverlayStore
        weak var containerView: TouchContainerView?
        weak var rendererView: (UIView & RTCVideoRenderer)?
        weak var cursorOverlayView: VirtualMouseCursorOverlayView?
        var trackpadMode: Bool
        var leftPressed: Bool
        var leftDragLocked: Bool
        var externalMouseButtonHeld: Bool
        var canMouse: Bool
        var sensitivity: Double
        var hapticEnabled: Bool
        var remoteVideoSize: CGSize
        var remoteScreenLocked: Bool
        var targetPlatform: String
        var onReleaseDragLock: () -> Void
        var onThreeFingerDown: () -> Void
        var onThreeFingerUp: () -> Void
        var onPrimaryTap: (Double, Double, Double, Double, Bool) -> Void

        private var lastCursor: CGPoint = CGPoint(x: 0.5, y: 0.5)
        private var lastPanPoint: CGPoint?
        private var activePanTouchCount: Int = 0
        private var hadMultiTouchInCurrentPan = false
        private var directDragging = false
        private var directPanningZoomed = false
        private var scrollAccumX: Double = 0
        private var scrollAccumY: Double = 0
        private var zoomScale: Double = TouchGestureMath.minZoom
        private var panX: Double = 0
        private var panY: Double = 0
        private var lastPinchCenter: CGPoint?
        private var lastPinchScale: CGFloat = 1.0
        private var twoFingerOriginCentroid: CGPoint?
        private var twoFingerOriginSpan: CGFloat?
        private var twoFingerIntent: TouchGestureMath.TwoFingerIntent = .undecided
        private var keyboardOverlapHeight: Double = 0
        private var keyboardLiftY: Double = 0
        private var lastKeyboardFrameInScreen: CGRect?
        private var keyboardObservers: [NSObjectProtocol] = []

        init(
            engine: WebRTCSessionEngine,
            viewportStore: SessionViewportOverlayStore,
            trackpadMode: Bool,
            leftPressed: Bool,
            leftDragLocked: Bool,
            externalMouseButtonHeld: Bool,
            remoteWidth: Int?,
            remoteHeight: Int?,
            remoteScreenLocked: Bool,
            targetPlatform: String,
            canMouse: Bool,
            sensitivity: Double,
            hapticEnabled: Bool,
            onReleaseDragLock: @escaping () -> Void,
            onThreeFingerDown: @escaping () -> Void,
            onThreeFingerUp: @escaping () -> Void,
            onPrimaryTap: @escaping (Double, Double, Double, Double, Bool) -> Void
        ) {
            self.engine = engine
            self.viewportStore = viewportStore
            self.trackpadMode = trackpadMode
            self.leftPressed = leftPressed
            self.leftDragLocked = leftDragLocked
            self.externalMouseButtonHeld = externalMouseButtonHeld
            if let rw = remoteWidth, let rh = remoteHeight, rw > 0, rh > 0 {
                self.remoteVideoSize = CGSize(width: rw, height: rh)
            } else {
                self.remoteVideoSize = CGSize(width: 1920, height: 1080)
            }
            self.remoteScreenLocked = remoteScreenLocked
            self.targetPlatform = targetPlatform
            self.canMouse = canMouse
            self.sensitivity = min(max(sensitivity, 0.5), 2.5)
            self.hapticEnabled = hapticEnabled
            self.onReleaseDragLock = onReleaseDragLock
            self.onThreeFingerDown = onThreeFingerDown
            self.onThreeFingerUp = onThreeFingerUp
            self.onPrimaryTap = onPrimaryTap
            super.init()
            let (px, py) = engine.currentPointerPosition()
            let initial = CGPoint(x: px, y: py)
            self.lastCursor = initial
            viewportStore.setCursor(initial)
            registerKeyboardObservers()
        }

        deinit {
            for observer in keyboardObservers {
                NotificationCenter.default.removeObserver(observer)
            }
        }

        private func registerKeyboardObservers() {
            let center = NotificationCenter.default
            let willShowObs = center.addObserver(
                forName: UIResponder.keyboardWillShowNotification,
                object: nil,
                queue: .main
            ) { [weak self] note in
                self?.handleKeyboardNotification(note, hiding: false)
            }
            let didShowObs = center.addObserver(
                forName: UIResponder.keyboardDidShowNotification,
                object: nil,
                queue: .main
            ) { [weak self] note in
                self?.handleKeyboardNotification(note, hiding: false)
            }
            let willChangeObs = center.addObserver(
                forName: UIResponder.keyboardWillChangeFrameNotification,
                object: nil,
                queue: .main
            ) { [weak self] note in
                self?.handleKeyboardNotification(note, hiding: false)
            }
            let didChangeObs = center.addObserver(
                forName: UIResponder.keyboardDidChangeFrameNotification,
                object: nil,
                queue: .main
            ) { [weak self] note in
                self?.handleKeyboardNotification(note, hiding: false)
            }
            let willHideObs = center.addObserver(
                forName: UIResponder.keyboardWillHideNotification,
                object: nil,
                queue: .main
            ) { [weak self] note in
                self?.handleKeyboardNotification(note, hiding: true)
            }
            let didHideObs = center.addObserver(
                forName: UIResponder.keyboardDidHideNotification,
                object: nil,
                queue: .main
            ) { [weak self] note in
                self?.handleKeyboardNotification(note, hiding: true)
            }
            keyboardObservers = [willShowObs, didShowObs, willChangeObs, didChangeObs, willHideObs, didHideObs]
        }

        private func computeCurrentKeyboardOverlap(in view: UIView) -> Double {
            guard let kbScreenFrame = lastKeyboardFrameInScreen, let window = view.window else {
                return 0.0
            }
            // UIResponder.keyboardFrameEndUserInfoKey is in screen coordinates;
            // convert to the view's window so rotation/split-view frames align.
            let kbInWin = window.convert(kbScreenFrame, from: nil)
            let containerInWin = view.convert(view.bounds, to: window)
            return TouchGestureMath.keyboardOverlapInView(
                containerMaxYInWindow: Double(containerInWin.maxY),
                containerHeight: Double(view.bounds.height),
                keyboardMinYInWindow: Double(kbInWin.minY),
                keyboardWidth: Double(kbInWin.width),
                windowWidth: Double(window.bounds.width),
                isPhone: UIDevice.current.userInterfaceIdiom == .phone
            )
        }

        private func handleKeyboardNotification(_ note: Notification, hiding: Bool) {
            if hiding {
                lastKeyboardFrameInScreen = nil
            } else if let endFrame = note.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? CGRect {
                lastKeyboardFrameInScreen = endFrame
            } else {
                lastKeyboardFrameInScreen = nil
            }
            guard let view = containerView, view.window != nil else {
                keyboardOverlapHeight = 0
                return
            }
            let nextOverlap = computeCurrentKeyboardOverlap(in: view)
            guard abs(nextOverlap - keyboardOverlapHeight) > 0.5
                || (nextOverlap > 1.0 && keyboardLiftY < 0.5)
                || (nextOverlap <= 1.0 && keyboardLiftY > 0.5) else { return }
            keyboardOverlapHeight = nextOverlap
            let duration = (note.userInfo?[UIResponder.keyboardAnimationDurationUserInfoKey] as? Double) ?? 0.25
            let rawCurve = (note.userInfo?[UIResponder.keyboardAnimationCurveUserInfoKey] as? UInt) ?? 7
            let options = UIView.AnimationOptions(rawValue: (rawCurve << 16) | UIView.AnimationOptions.beginFromCurrentState.rawValue)
            if duration > 0.01 {
                UIView.animate(withDuration: duration, delay: 0, options: options) {
                    self.reapplyZoomTransform(in: view)
                }
            } else {
                reapplyZoomTransform(in: view)
            }
        }

        func refreshKeyboardLiftIfNeeded(in view: UIView?) {
            guard let view, lastKeyboardFrameInScreen != nil || keyboardOverlapHeight > 1.0 || keyboardLiftY > 0.5 else { return }
            UIView.animate(withDuration: 0.18, delay: 0, options: [.curveEaseOut, .beginFromCurrentState]) {
                self.reapplyZoomTransform(in: view)
            }
        }

        private func publishZoomIfNeeded() {
            let zoom = zoomScale
            let px = panX
            let py = panY
            if Thread.isMainThread {
                viewportStore.updateZoomState(zoom: zoom, panX: px, panY: py)
            } else {
                DispatchQueue.main.async { [weak self] in
                    self?.viewportStore.updateZoomState(zoom: zoom, panX: px, panY: py)
                }
            }
        }

        private func updateSharedCursor(_ point: CGPoint, in view: UIView?) {
            let clamped = CGPoint(
                x: min(max(point.x, 0.0), 1.0),
                y: min(max(point.y, 0.0), 1.0)
            )
            lastCursor = clamped
            viewportStore.setCursor(clamped)
            if trackpadMode {
                refreshCursorOverlay(in: view ?? containerView)
            }
        }

        func syncCursorFromExternal(_ point: CGPoint, autoPan: Bool = false) {
            lastCursor = CGPoint(
                x: min(max(point.x, 0.0), 1.0),
                y: min(max(point.y, 0.0), 1.0)
            )
            if autoPan, let view = containerView {
                autoPanForZoomedCursorIfNeeded(in: view)
            }
            refreshKeyboardLiftIfNeeded(in: containerView)
            refreshCursorOverlay(in: containerView)
        }

        private func autoPanForZoomedCursorIfNeeded(in view: UIView) {
            guard zoomScale > TouchGestureMath.zoomSnapThreshold,
                  view.bounds.width > 0, view.bounds.height > 0 else {
                return
            }
            let rw = Int(max(remoteVideoSize.width, 1))
            let rh = Int(max(remoteVideoSize.height, 1))
            guard let (nextPanX, nextPanY) = TouchGestureMath.autoPanForZoomedCursor(
                normalizedX: Double(lastCursor.x),
                normalizedY: Double(lastCursor.y),
                viewWidth: Double(view.bounds.width),
                viewHeight: Double(view.bounds.height),
                remoteWidth: rw,
                remoteHeight: rh,
                zoomScale: zoomScale,
                panX: panX,
                panY: panY
            ) else {
                return
            }
            panX = nextPanX
            panY = nextPanY
            reapplyZoomTransform(in: view)
        }

        func refreshCursorOverlay(in view: UIView?) {
            guard let cursorView = cursorOverlayView else { return }
            guard trackpadMode, let view, view.bounds.width > 0, view.bounds.height > 0 else {
                cursorView.update(visible: false, screenPoint: nil, leftPressed: false)
                return
            }
            let rw = Int(max(remoteVideoSize.width, 1))
            let rh = Int(max(remoteVideoSize.height, 1))
            let pt = VirtualMouseMath.cursorScreenPosition(
                normalizedX: Double(lastCursor.x),
                normalizedY: Double(lastCursor.y),
                viewWidth: Double(view.bounds.width),
                viewHeight: Double(view.bounds.height),
                remoteWidth: rw,
                remoteHeight: rh,
                zoomScale: zoomScale,
                panX: panX,
                panY: panY
            )
            let screenPt = pt.map { CGPoint(x: $0.x, y: $0.y) }
            cursorView.update(visible: true, screenPoint: screenPt, leftPressed: leftPressed || leftDragLocked)
        }

        func videoView(_ videoView: RTCVideoRenderer, didChangeVideoSize size: CGSize) {
            DispatchQueue.main.async {
                if size.width > 0 && size.height > 0 {
                    self.remoteVideoSize = size
                }
                MetalVideoView.configureHighRefreshRate(in: self.rendererView)
                self.refreshCursorOverlay(in: self.containerView)
            }
            engine.notifyVideoFrameRendered(size: size)
        }

        func gestureRecognizer(
            _ gestureRecognizer: UIGestureRecognizer,
            shouldRecognizeSimultaneouslyWith otherGestureRecognizer: UIGestureRecognizer
        ) -> Bool {
            if (gestureRecognizer is UIPinchGestureRecognizer && otherGestureRecognizer is UIPanGestureRecognizer) ||
                (gestureRecognizer is UIPanGestureRecognizer && otherGestureRecognizer is UIPinchGestureRecognizer) {
                return true
            }
            return false
        }

        func applyExternalZoom(_ targetZoom: Double) {
            guard let view = containerView else { return }
            let clamped = min(max(targetZoom, TouchGestureMath.minZoom), TouchGestureMath.maxZoom)
            if clamped <= TouchGestureMath.zoomSnapThreshold {
                zoomScale = TouchGestureMath.minZoom
                panX = 0
                panY = 0
            } else {
                let ratio = clamped / max(zoomScale, 1.0)
                panX *= ratio
                panY *= ratio
                zoomScale = clamped
            }
            reapplyZoomTransform(in: view)
        }

        func reapplyZoomTransform(in view: UIView) {
            guard let renderer = rendererView else { return }
            let vw = Double(view.bounds.width)
            let vh = Double(view.bounds.height)
            guard vw > 0, vh > 0 else { return }

            let clamped = TouchGestureMath.clampViewportPan(
                zoom: zoomScale,
                panX: panX,
                panY: panY,
                viewWidth: vw,
                viewHeight: vh
            )
            panX = clamped.0
            panY = clamped.1
            if zoomScale <= TouchGestureMath.zoomSnapThreshold {
                zoomScale = TouchGestureMath.minZoom
                panX = 0
                panY = 0
            }

            keyboardOverlapHeight = computeCurrentKeyboardOverlap(in: view)
            if !directDragging {
                let focusY = TouchGestureMath.effectiveKeyboardFocusNormY(
                    cursorNormY: Double(lastCursor.y),
                    remoteScreenLocked: remoteScreenLocked,
                    targetPlatform: targetPlatform
                )
                keyboardLiftY = TouchGestureMath.computeKeyboardViewportLift(
                    viewWidth: vw,
                    viewHeight: vh,
                    remoteWidth: Int(max(remoteVideoSize.width, 1)),
                    remoteHeight: Int(max(remoteVideoSize.height, 1)),
                    zoomScale: zoomScale,
                    panY: panY,
                    cursorNormY: focusY,
                    keyboardOverlapHeight: keyboardOverlapHeight
                )
            }
            let liftOffset = CGFloat(keyboardLiftY)

            let screenScale = Double(view.window?.screen.scale ?? UIScreen.main.scale)
            if let zoomable = renderer as? DeskPeerZoomableVideoRenderer {
                if renderer.transform != .identity {
                    renderer.transform = .identity
                }
                let targetFrame = CGRect(x: 0, y: -liftOffset, width: view.bounds.width, height: view.bounds.height)
                if renderer.frame != targetFrame {
                    renderer.frame = targetFrame
                }
                MetalVideoView.applyContentScaleFactor(CGFloat(screenScale), in: renderer)
                zoomable.setViewportTransform(zoomScale: zoomScale, panX: panX, panY: panY)
            } else {
                let layout = TouchGestureMath.zoomedMetalRendererLayout(
                    viewWidth: vw,
                    viewHeight: vh,
                    zoomScale: zoomScale,
                    panX: panX,
                    panY: panY,
                    screenScale: screenScale
                )
                let targetFrame = CGRect(
                    x: layout.originX,
                    y: layout.originY - liftOffset,
                    width: layout.width,
                    height: layout.height
                )
                if renderer.transform != .identity {
                    renderer.transform = .identity
                }
                if renderer.frame != targetFrame {
                    renderer.frame = targetFrame
                }
                MetalVideoView.applyContentScaleFactor(CGFloat(layout.contentScaleFactor), in: renderer)
            }
            if let cursorView = cursorOverlayView {
                let cursorFrame = CGRect(x: 0, y: -liftOffset, width: view.bounds.width, height: view.bounds.height)
                if cursorView.frame != cursorFrame {
                    cursorView.frame = cursorFrame
                }
            }
            publishZoomIfNeeded()
            refreshCursorOverlay(in: view)
        }

        private func twoFingerSpan(for gr: UIGestureRecognizer, in view: UIView) -> CGFloat? {
            guard gr.numberOfTouches >= 2 else { return nil }
            let p0 = gr.location(ofTouch: 0, in: view)
            let p1 = gr.location(ofTouch: 1, in: view)
            return hypot(p1.x - p0.x, p1.y - p0.y) * 0.5
        }

        private func updateTwoFingerIntentIfNeeded(centroid: CGPoint, span: CGFloat?) {
            if twoFingerOriginCentroid == nil {
                twoFingerOriginCentroid = centroid
                twoFingerOriginSpan = span
                return
            }
            guard twoFingerIntent == .undecided, let originC = twoFingerOriginCentroid else { return }
            let centroidDist = hypot(centroid.x - originC.x, centroid.y - originC.y)
            let spanDelta: CGFloat
            if let span, let originS = twoFingerOriginSpan {
                spanDelta = span - originS
            } else {
                spanDelta = 0
            }
            twoFingerIntent = TouchGestureMath.classifyTwoFingerIntent(
                centroidDistPt: Double(centroidDist),
                spanDeltaPt: Double(spanDelta)
            )
        }

        private func resetTwoFingerTracking() {
            twoFingerOriginCentroid = nil
            twoFingerOriginSpan = nil
            twoFingerIntent = .undecided
            scrollAccumX = 0
            scrollAccumY = 0
        }

        private func mapPoint(_ pt: CGPoint, in view: UIView, fallback: CGPoint? = nil) -> CGPoint? {
            let vw = Double(max(view.bounds.width, 1))
            let vh = Double(max(view.bounds.height, 1))
            let rw = Int(max(remoteVideoSize.width, 1))
            let rh = Int(max(remoteVideoSize.height, 1))
            if let mapped = RemoteViewport.mapZoomedLocalToRemote(
                localX: Double(pt.x),
                localY: Double(pt.y) + keyboardLiftY,
                viewWidth: vw,
                viewHeight: vh,
                remoteWidth: rw,
                remoteHeight: rh,
                zoomScale: zoomScale,
                panX: panX,
                panY: panY
            ) {
                return CGPoint(x: mapped.x, y: mapped.y)
            }
            return fallback
        }

        private func releaseDirectDragIfNeeded() {
            guard directDragging else { return }
            directDragging = false
            engine.sendInput(InputEvent(type: "mouse", action: "up", x: lastCursor.x, y: lastCursor.y, button: "left"))
        }

        @objc func handleTap(_ gr: UITapGestureRecognizer) {
            guard canMouse, let v = gr.view else { return }
            if externalMouseButtonHeld {
                if !trackpadMode, let mapped = mapPoint(gr.location(in: v), in: v) {
                    updateSharedCursor(mapped, in: v)
                    engine.sendPointer(InputEvent(type: "mouse", action: "move", x: mapped.x, y: mapped.y))
                }
                return
            }
            if trackpadMode && leftDragLocked {
                onReleaseDragLock()
                return
            }
            let prevCursor = lastCursor
            let target: CGPoint
            if trackpadMode {
                target = lastCursor
            } else {
                guard let mapped = mapPoint(gr.location(in: v), in: v) else { return }
                target = mapped
            }
            updateSharedCursor(target, in: v)
            refreshKeyboardLiftIfNeeded(in: v)
            engine.sendInput(InputEvent(type: "mouse", action: "move", x: target.x, y: target.y))
            engine.sendInput(InputEvent(type: "mouse", action: "down", x: target.x, y: target.y, button: "left"))
            engine.sendInput(InputEvent(type: "mouse", action: "up", x: target.x, y: target.y, button: "left"))
            onPrimaryTap(Double(target.x), Double(target.y), Double(prevCursor.x), Double(prevCursor.y), trackpadMode)
        }

        @objc func handleDoubleTap(_ gr: UITapGestureRecognizer) {
            guard canMouse, let v = gr.view else { return }
            let prevCursor = lastCursor
            let target: CGPoint
            if trackpadMode {
                target = lastCursor
            } else {
                guard let mapped = mapPoint(gr.location(in: v), in: v) else { return }
                target = mapped
            }
            updateSharedCursor(target, in: v)
            refreshKeyboardLiftIfNeeded(in: v)
            engine.sendInput(InputEvent(type: "mouse", action: "move", x: target.x, y: target.y))
            for _ in 0..<2 {
                engine.sendInput(InputEvent(type: "mouse", action: "down", x: target.x, y: target.y, button: "left"))
                engine.sendInput(InputEvent(type: "mouse", action: "up", x: target.x, y: target.y, button: "left"))
            }
            onPrimaryTap(Double(target.x), Double(target.y), Double(prevCursor.x), Double(prevCursor.y), trackpadMode)
        }

        @objc func handleRightClick(_ gr: UITapGestureRecognizer) {
            guard canMouse, let v = gr.view else { return }
            let target: CGPoint
            if trackpadMode {
                target = lastCursor
            } else {
                guard let mapped = mapPoint(gr.location(in: v), in: v) else { return }
                target = mapped
            }
            updateSharedCursor(target, in: v)
            engine.sendInput(InputEvent(type: "mouse", action: "move", x: target.x, y: target.y))
            engine.sendInput(InputEvent(type: "mouse", action: "down", x: target.x, y: target.y, button: "right"))
            engine.sendInput(InputEvent(type: "mouse", action: "up", x: target.x, y: target.y, button: "right"))
        }

        @objc func handleLongPress(_ gr: UILongPressGestureRecognizer) {
            guard canMouse, !trackpadMode, !externalMouseButtonHeld, gr.state == .began, let v = gr.view else { return }
            guard let target = mapPoint(gr.location(in: v), in: v) else { return }
            updateSharedCursor(target, in: v)
            if hapticEnabled {
                UIImpactFeedbackGenerator(style: .medium).impactOccurred()
            }
            engine.sendInput(InputEvent(type: "mouse", action: "move", x: target.x, y: target.y))
            engine.sendInput(InputEvent(type: "mouse", action: "down", x: target.x, y: target.y, button: "right"))
            engine.sendInput(InputEvent(type: "mouse", action: "up", x: target.x, y: target.y, button: "right"))
        }

        @objc func handlePinch(_ gr: UIPinchGestureRecognizer) {
            guard let v = gr.view else { return }
            let center = gr.location(in: v)
            switch gr.state {
            case .began:
                releaseDirectDragIfNeeded()
                lastPinchCenter = center
                lastPinchScale = 1.0
                if twoFingerOriginCentroid == nil {
                    twoFingerOriginCentroid = center
                    twoFingerOriginSpan = twoFingerSpan(for: gr, in: v)
                    twoFingerIntent = .undecided
                }
            case .changed:
                guard gr.numberOfTouches >= 2 else { return }
                let span = twoFingerSpan(for: gr, in: v)
                updateTwoFingerIntentIfNeeded(centroid: center, span: span)
                if twoFingerIntent == .undecided && abs(gr.scale - 1.0) > 0.08 {
                    twoFingerIntent = .zoom
                    scrollAccumX = 0
                    scrollAccumY = 0
                    lastPinchScale = gr.scale
                    lastPinchCenter = center
                    return
                }
                guard twoFingerIntent == .zoom else {
                    lastPinchScale = gr.scale
                    lastPinchCenter = center
                    return
                }
                let prevCenter = lastPinchCenter ?? center
                let factor = Double(gr.scale / max(lastPinchScale, 0.01))
                lastPinchScale = gr.scale
                lastPinchCenter = center
                let next = TouchGestureMath.computeZoomPan(
                    oldZoom: zoomScale,
                    oldPanX: panX,
                    oldPanY: panY,
                    scaleFactor: factor,
                    centroidDeltaX: Double(center.x - prevCenter.x),
                    centroidDeltaY: Double(center.y - prevCenter.y),
                    focalX: Double(prevCenter.x),
                    focalY: Double(prevCenter.y) + keyboardLiftY,
                    viewWidth: Double(v.bounds.width),
                    viewHeight: Double(v.bounds.height)
                )
                zoomScale = next.zoomScale
                panX = next.panX
                panY = next.panY
                reapplyZoomTransform(in: v)
            default:
                lastPinchCenter = nil
                lastPinchScale = 1.0
                if activePanTouchCount < 2 {
                    resetTwoFingerTracking()
                }
            }
        }

        @objc func handlePan(_ gr: UIPanGestureRecognizer) {
            guard let v = gr.view else { return }
            let touches = gr.numberOfTouches
            let pt = gr.location(in: v)

            if touches >= 2 {
                hadMultiTouchInCurrentPan = true
                releaseDirectDragIfNeeded()
                directPanningZoomed = false
                if activePanTouchCount != touches || gr.state == .began {
                    activePanTouchCount = touches
                    lastPanPoint = pt
                    if twoFingerOriginCentroid == nil {
                        twoFingerOriginCentroid = pt
                        twoFingerOriginSpan = twoFingerSpan(for: gr, in: v)
                        twoFingerIntent = .undecided
                    }
                    scrollAccumX = 0
                    scrollAccumY = 0
                    return
                }
                if gr.state == .changed, let prev = lastPanPoint {
                    let span = twoFingerSpan(for: gr, in: v)
                    updateTwoFingerIntentIfNeeded(centroid: pt, span: span)
                    if twoFingerIntent != .scroll {
                        lastPanPoint = pt
                        scrollAccumX = 0
                        scrollAccumY = 0
                        return
                    }
                    guard canMouse else { return }
                    scrollAccumX += Double(pt.x - prev.x)
                    scrollAccumY += Double(pt.y - prev.y)
                    lastPanPoint = pt
                    let step = TouchGestureMath.naturalWheelSteps(
                        accumX: scrollAccumX,
                        accumY: scrollAccumY,
                        stepPx: TouchGestureMath.twoFingerScrollStepPt,
                        deltaPerStep: 60
                    )
                    scrollAccumX = step.remainderX
                    scrollAccumY = step.remainderY
                    if step.deltaY != 0 || step.deltaX != 0 {
                        let anchor: CGPoint
                        if trackpadMode {
                            anchor = lastCursor
                        } else if let mapped = mapPoint(pt, in: v, fallback: lastCursor) {
                            anchor = mapped
                            updateSharedCursor(mapped, in: v)
                        } else {
                            anchor = lastCursor
                        }
                        engine.sendInput(InputEvent(type: "mouse", action: "wheel", x: anchor.x, y: anchor.y, delta: step.deltaY, deltaX: step.deltaX))
                    }
                } else if gr.state == .ended || gr.state == .cancelled || gr.state == .failed {
                    lastPanPoint = nil
                    activePanTouchCount = 0
                    hadMultiTouchInCurrentPan = false
                    resetTwoFingerTracking()
                }
                return
            }

            if hadMultiTouchInCurrentPan {
                if gr.state == .ended || gr.state == .cancelled || gr.state == .failed {
                    releaseDirectDragIfNeeded()
                    directPanningZoomed = false
                    lastPanPoint = nil
                    activePanTouchCount = 0
                    hadMultiTouchInCurrentPan = false
                    resetTwoFingerTracking()
                }
                return
            }

            activePanTouchCount = touches

            if gr.state == .began {
                hadMultiTouchInCurrentPan = false
                lastPanPoint = pt
                directPanningZoomed = !trackpadMode && !externalMouseButtonHeld && zoomScale > TouchGestureMath.zoomSnapThreshold
                if !trackpadMode && !directPanningZoomed && canMouse {
                    if let target = mapPoint(pt, in: v) {
                        updateSharedCursor(target, in: v)
                        engine.sendInput(InputEvent(type: "mouse", action: "move", x: target.x, y: target.y))
                        if !externalMouseButtonHeld {
                            engine.sendInput(InputEvent(type: "mouse", action: "down", x: target.x, y: target.y, button: "left"))
                            directDragging = true
                        }
                    }
                }
            } else if gr.state == .changed {
                if trackpadMode {
                    guard canMouse else { return }
                    if let prev = lastPanPoint {
                        let base = max(min(v.bounds.width, v.bounds.height), 1)
                        let dx = (pt.x - prev.x) / base * sensitivity
                        let dy = (pt.y - prev.y) / base * sensitivity
                        let nextCursor = CGPoint(
                            x: min(max(lastCursor.x + dx, 0.0), 1.0),
                            y: min(max(lastCursor.y + dy, 0.0), 1.0)
                        )
                        lastPanPoint = pt
                        updateSharedCursor(nextCursor, in: v)
                        autoPanForZoomedCursorIfNeeded(in: v)
                        engine.sendPointer(InputEvent(type: "mouse", action: "move", x: nextCursor.x, y: nextCursor.y))
                    } else {
                        lastPanPoint = pt
                    }
                } else if directPanningZoomed {
                    if let prev = lastPanPoint {
                        panX += Double(pt.x - prev.x)
                        panY += Double(pt.y - prev.y)
                        lastPanPoint = pt
                        reapplyZoomTransform(in: v)
                    } else {
                        lastPanPoint = pt
                    }
                } else if canMouse, let target = mapPoint(pt, in: v) {
                    updateSharedCursor(target, in: v)
                    if externalMouseButtonHeld {
                        engine.sendPointer(InputEvent(type: "mouse", action: "move", x: target.x, y: target.y))
                    } else if !directDragging {
                        engine.sendInput(InputEvent(type: "mouse", action: "move", x: target.x, y: target.y))
                        engine.sendInput(InputEvent(type: "mouse", action: "down", x: target.x, y: target.y, button: "left"))
                        directDragging = true
                    } else {
                        engine.sendPointer(InputEvent(type: "mouse", action: "move", x: target.x, y: target.y))
                    }
                }
            } else if gr.state == .ended || gr.state == .cancelled || gr.state == .failed {
                releaseDirectDragIfNeeded()
                directPanningZoomed = false
                lastPanPoint = nil
                activePanTouchCount = 0
                hadMultiTouchInCurrentPan = false
            }
        }

        @objc func handleThreeFingerSwipe(_ gr: UISwipeGestureRecognizer) {
            if gr.direction == .down {
                onThreeFingerDown()
            } else if gr.direction == .up {
                onThreeFingerUp()
            }
        }
    }
}
