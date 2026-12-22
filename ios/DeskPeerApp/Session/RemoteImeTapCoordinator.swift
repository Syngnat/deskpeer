import DeskPeerCore
import Foundation
import UIKit

/// Tracks live iOS keyboard presentation and manages resilient first-responder
/// transitions for `SystemImeBridgeField` so third-party & system keyboards
/// recover cleanly if focus is requested during a layout transition or after a
/// keyboard extension hides itself without resigning first responder.
final class SystemImeResponderHelper {
    private(set) var isKeyboardVisible = false
    private(set) var suppressEndEditing = false
    private var focusGeneration = 0
    private var retryScheduled = false
    private var observers: [NSObjectProtocol] = []

    init() {
        let center = NotificationCenter.default
        let willShow = center.addObserver(forName: UIResponder.keyboardWillShowNotification, object: nil, queue: .main) { [weak self] _ in
            self?.isKeyboardVisible = true
        }
        let didShow = center.addObserver(forName: UIResponder.keyboardDidShowNotification, object: nil, queue: .main) { [weak self] _ in
            self?.isKeyboardVisible = true
        }
        let didHide = center.addObserver(forName: UIResponder.keyboardDidHideNotification, object: nil, queue: .main) { [weak self] _ in
            self?.isKeyboardVisible = false
        }
        observers = [willShow, didShow, didHide]
    }

    deinit {
        for observer in observers {
            NotificationCenter.default.removeObserver(observer)
        }
    }

    func applyFocus(
        textField: UITextField,
        wantFocused: Bool,
        triggerBumped: Bool,
        onFocusFailed: @escaping () -> Void
    ) {
        if !wantFocused {
            focusGeneration &+= 1
            retryScheduled = false
            if textField.isFirstResponder {
                suppressEndEditing = true
                textField.resignFirstResponder()
                suppressEndEditing = false
            }
            return
        }
        if textField.isFirstResponder {
            retryScheduled = false
            guard triggerBumped && !isKeyboardVisible else { return }
            focusGeneration &+= 1
            let gen = focusGeneration
            // Keyboard extension dismissed without resigning first responder:
            // cycle responder state without clearing SwiftUI's `isFocused` binding.
            suppressEndEditing = true
            textField.resignFirstResponder()
            suppressEndEditing = false
            if textField.window != nil && textField.becomeFirstResponder() {
                return
            }
            scheduleRetry(textField: textField, gen: gen, onFocusFailed: onFocusFailed)
            return
        }
        if textField.window != nil && textField.becomeFirstResponder() {
            focusGeneration &+= 1
            retryScheduled = false
            return
        }
        if retryScheduled && !triggerBumped {
            return
        }
        focusGeneration &+= 1
        scheduleRetry(textField: textField, gen: focusGeneration, onFocusFailed: onFocusFailed)
    }

    private func scheduleRetry(textField: UITextField, gen: Int, onFocusFailed: @escaping () -> Void) {
        retryScheduled = true
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.08) { [weak self, weak textField] in
            guard let self, let textField, self.focusGeneration == gen else { return }
            self.retryScheduled = false
            if textField.isFirstResponder {
                return
            }
            if textField.window == nil || !textField.becomeFirstResponder() {
                onFocusFailed()
            }
        }
    }
}

/// Main-actor coordinator bridging SwiftUI tap/cursor events to the pure
/// `RemoteImeAutoTrigger` state machine in `DeskPeerCore`.
@MainActor
final class RemoteImeTapCoordinator {
    private var trigger = RemoteImeAutoTrigger()
    private var confirmTask: Task<Void, Never>?

    private func nowMs() -> Int64 {
        Int64(ProcessInfo.processInfo.systemUptime * 1000.0)
    }

    func handlePrimaryTap(
        enabled: Bool,
        isTrackpad: Bool,
        currentCursorShape: String,
        tapX: Double? = nil,
        tapY: Double? = nil,
        prevCursorX: Double? = nil,
        prevCursorY: Double? = nil,
        rttMs: Int? = nil,
        getEnabled: @escaping () -> Bool,
        getCursorShape: @escaping () -> String,
        onOpenIme: @escaping () -> Void
    ) {
        guard enabled else { return }
        confirmTask?.cancel()
        confirmTask = nil

        let decision = trigger.onPrimaryTap(
            nowMs: nowMs(),
            isTrackpad: isTrackpad,
            currentCursorShape: currentCursorShape,
            tapX: tapX,
            tapY: tapY,
            prevCursorX: prevCursorX,
            prevCursorY: prevCursorY,
            rttMs: rttMs
        )
        switch decision {
        case .none:
            break
        case .openNow:
            onOpenIme()
        case .waitConfirm(let delayMs, let token):
            confirmTask = Task { @MainActor [weak self] in
                try? await Task.sleep(nanoseconds: UInt64(max(0, delayMs)) * 1_000_000)
                guard let self, !Task.isCancelled, getEnabled() else { return }
                if self.trigger.onConfirmTimeout(token: token, currentCursorShape: getCursorShape()) == .openNow {
                    onOpenIme()
                }
            }
        }
    }

    func handleCursorShapeChanged(
        enabled: Bool,
        shape: String,
        onOpenIme: () -> Void
    ) {
        guard enabled else {
            clearPending()
            return
        }
        if trigger.onCursorShapeChanged(shape: shape, nowMs: nowMs()) == .openNow {
            confirmTask?.cancel()
            confirmTask = nil
            onOpenIme()
        }
    }

    func handleTextInputFocus(
        enabled: Bool,
        onOpenIme: () -> Void
    ) {
        guard enabled else {
            clearPending()
            return
        }
        if trigger.onTextInputFocus(focused: true, nowMs: nowMs()) == .openNow {
            confirmTask?.cancel()
            confirmTask = nil
            onOpenIme()
        }
    }

    func handleSessionPrimaryTap(
        chromeStore: SessionChromeStore,
        engine: WebRTCSessionEngine,
        telemetry: SessionTelemetryStore,
        tapX: Double? = nil,
        tapY: Double? = nil,
        prevX: Double? = nil,
        prevY: Double? = nil,
        isTrackpad: Bool = false,
        onOpenIme: @escaping () -> Void
    ) {
        let chrome = chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
        handlePrimaryTap(
            enabled: chrome.phase == .connected && chrome.permissions.keyboard,
            isTrackpad: isTrackpad,
            currentCursorShape: chrome.remoteCursorShape,
            tapX: tapX,
            tapY: tapY,
            prevCursorX: prevX,
            prevCursorY: prevY,
            rttMs: telemetry.rttMs,
            getEnabled: {
                let s = chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)
                return s.phase == .connected && s.permissions.keyboard
            },
            getCursorShape: {
                (chromeStore.chrome ?? SessionChromeSnapshot(from: engine.state)).remoteCursorShape
            },
            onOpenIme: onOpenIme
        )
    }

    func clearPending() {
        confirmTask?.cancel()
        confirmTask = nil
        trigger.clearPending()
    }
}
