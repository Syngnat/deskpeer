import DeskPeerCore
import Foundation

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
