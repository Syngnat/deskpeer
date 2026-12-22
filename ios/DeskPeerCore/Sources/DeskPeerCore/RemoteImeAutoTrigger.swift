import Foundation

public enum AutoImeDecision: Equatable, Sendable {
    case none
    case openNow
    case waitConfirm(delayMs: Int, token: Int)
}

/// Tap-gated state machine deciding when a remote tap should raise the mobile
/// system IME without showing any bottom PC-key accessory strip.
///
/// Mirrors Android's `RemoteImeAutoTrigger`:
/// - Passive pointer hover never opens the IME.
/// - Direct touch handles both first taps (waiting for `cursor.shape == "text"`
///   after the remote host processes the click) and re-taps on the same field
///   (opening immediately even when `cursor.shape` stays `"text"`).
/// - Jumping far from a previous `"text"` location waits one RTT-scaled
///   confirmation window so tapping a non-text button cancels instead of falsely
///   raising the IME, while tapping a second text field still opens it.
public struct RemoteImeAutoTrigger: Sendable {
    public static let textCursorShape = "text"
    public static let awaitTextWindowMs = 1200
    public static let sameSpotRadius = 0.05

    private enum PendingMode: Sendable {
        case awaitTextTransition
        case confirmStillText
    }

    private struct PendingTap: Sendable {
        let mode: PendingMode
        let token: Int
        let expiresAtMs: Int64
    }

    private var pending: PendingTap?
    private var nextToken: Int = 0
    private var lastTapX: Double?
    private var lastTapY: Double?

    public init() {}

    public static func confirmDelayMs(rttMs: Int?) -> Int {
        min(max((rttMs ?? 60) + 160, 200), 450)
    }

    public mutating func onPrimaryTap(
        nowMs: Int64,
        isTrackpad: Bool,
        currentCursorShape: String,
        tapX: Double? = nil,
        tapY: Double? = nil,
        prevCursorX: Double? = nil,
        prevCursorY: Double? = nil,
        rttMs: Int? = nil
    ) -> AutoImeDecision {
        let isSameSpot: Bool
        if !isTrackpad,
           let tapX, let tapY,
           let prevCursorX, let prevCursorY,
           let lastTapX, let lastTapY {
            isSameSpot = hypot(tapX - prevCursorX, tapY - prevCursorY) <= Self.sameSpotRadius &&
                hypot(tapX - lastTapX, tapY - lastTapY) <= Self.sameSpotRadius
        } else {
            isSameSpot = false
        }

        if let tapX, let tapY {
            lastTapX = tapX
            lastTapY = tapY
        }

        let isText = currentCursorShape == Self.textCursorShape
        if isTrackpad {
            if isText {
                pending = nil
                return .openNow
            }
            nextToken += 1
            pending = PendingTap(
                mode: .awaitTextTransition,
                token: nextToken,
                expiresAtMs: nowMs + Int64(Self.awaitTextWindowMs)
            )
            return .none
        }

        if isText {
            if isSameSpot {
                pending = nil
                return .openNow
            }
            let delay = Self.confirmDelayMs(rttMs: rttMs)
            nextToken += 1
            let token = nextToken
            pending = PendingTap(
                mode: .confirmStillText,
                token: token,
                expiresAtMs: nowMs + Int64(Self.awaitTextWindowMs)
            )
            return .waitConfirm(delayMs: delay, token: token)
        }

        nextToken += 1
        pending = PendingTap(
            mode: .awaitTextTransition,
            token: nextToken,
            expiresAtMs: nowMs + Int64(Self.awaitTextWindowMs)
        )
        return .none
    }

    public mutating func onCursorShapeChanged(shape: String, nowMs: Int64) -> AutoImeDecision {
        guard let current = pending else { return .none }
        if nowMs > current.expiresAtMs {
            pending = nil
            return .none
        }
        switch current.mode {
        case .awaitTextTransition:
            if shape == Self.textCursorShape {
                pending = nil
                return .openNow
            }
            return .none
        case .confirmStillText:
            if shape != Self.textCursorShape {
                nextToken += 1
                pending = PendingTap(
                    mode: .awaitTextTransition,
                    token: nextToken,
                    expiresAtMs: current.expiresAtMs
                )
            }
            return .none
        }
    }

    public mutating func onTextInputFocus(focused: Bool, nowMs: Int64) -> AutoImeDecision {
        guard focused, let current = pending else { return .none }
        if nowMs > current.expiresAtMs {
            pending = nil
            return .none
        }
        pending = nil
        return .openNow
    }

    public mutating func onConfirmTimeout(token: Int, currentCursorShape: String) -> AutoImeDecision {
        guard let current = pending,
              current.token == token,
              current.mode == .confirmStillText else {
            return .none
        }
        pending = nil
        return currentCursorShape == Self.textCursorShape ? .openNow : .none
    }

    public mutating func clearPending() {
        pending = nil
    }

    public mutating func reset() {
        pending = nil
        lastTapX = nil
        lastTapY = nil
    }
}
