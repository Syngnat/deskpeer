package top.syngnat.deskpeer.core.session

import kotlin.math.hypot

sealed interface AutoImeDecision {
    data object None : AutoImeDecision
    data object OpenNow : AutoImeDecision
    data class WaitConfirm(val delayMs: Long, val token: Long) : AutoImeDecision
}

/**
 * Tap-gated state machine deciding when a remote tap should raise the mobile
 * system IME.
 *
 * - Passive cursor hover never opens the IME (only explicit primary taps arm it).
 * - Direct touch handles both fresh taps (where `cursor.shape == "text"` arrives
 *   after the remote host processes the click) and re-taps on the same field
 *   (where `cursor.shape` is already `"text"` and won't emit a new edge).
 * - Jumping far away from a previous `"text"` location waits one RTT-scaled
 *   confirmation window so tapping a non-text button cancels instead of falsely
 *   raising the IME, while tapping a second text field still opens it.
 */
class RemoteImeAutoTrigger {
    private enum class PendingMode {
        AWAIT_TEXT_TRANSITION,
        CONFIRM_STILL_TEXT,
    }

    private data class PendingTap(
        val mode: PendingMode,
        val token: Long,
        val expiresAtMs: Long,
    )

    private var pending: PendingTap? = null
    private var nextToken: Long = 0L
    private var lastTapX: Double? = null
    private var lastTapY: Double? = null

    fun onPrimaryTap(
        nowMs: Long,
        isTrackpad: Boolean,
        currentCursorShape: String,
        tapX: Double? = null,
        tapY: Double? = null,
        prevCursorX: Double? = null,
        prevCursorY: Double? = null,
        rttMs: Int? = null,
    ): AutoImeDecision {
        val isSameSpot = !isTrackpad &&
            tapX != null && tapY != null &&
            prevCursorX != null && prevCursorY != null &&
            lastTapX != null && lastTapY != null &&
            hypot(tapX - prevCursorX, tapY - prevCursorY) <= SAME_SPOT_RADIUS &&
            hypot(tapX - lastTapX!!, tapY - lastTapY!!) <= SAME_SPOT_RADIUS

        if (tapX != null && tapY != null) {
            lastTapX = tapX
            lastTapY = tapY
        }

        val isText = currentCursorShape == TEXT_CURSOR_SHAPE
        if (isTrackpad) {
            if (isText) {
                pending = null
                return AutoImeDecision.OpenNow
            }
            val token = ++nextToken
            pending = PendingTap(
                mode = PendingMode.AWAIT_TEXT_TRANSITION,
                token = token,
                expiresAtMs = nowMs + AWAIT_TEXT_WINDOW_MS,
            )
            return AutoImeDecision.None
        }

        if (isText) {
            if (isSameSpot) {
                pending = null
                return AutoImeDecision.OpenNow
            }
            val delay = confirmDelayMs(rttMs)
            val token = ++nextToken
            pending = PendingTap(
                mode = PendingMode.CONFIRM_STILL_TEXT,
                token = token,
                expiresAtMs = nowMs + AWAIT_TEXT_WINDOW_MS,
            )
            return AutoImeDecision.WaitConfirm(delayMs = delay, token = token)
        }

        val token = ++nextToken
        pending = PendingTap(
            mode = PendingMode.AWAIT_TEXT_TRANSITION,
            token = token,
            expiresAtMs = nowMs + AWAIT_TEXT_WINDOW_MS,
        )
        return AutoImeDecision.None
    }

    fun onCursorShapeChanged(shape: String, nowMs: Long): AutoImeDecision {
        val current = pending ?: return AutoImeDecision.None
        if (nowMs > current.expiresAtMs) {
            pending = null
            return AutoImeDecision.None
        }
        return when (current.mode) {
            PendingMode.AWAIT_TEXT_TRANSITION -> {
                if (shape == TEXT_CURSOR_SHAPE) {
                    pending = null
                    AutoImeDecision.OpenNow
                } else {
                    AutoImeDecision.None
                }
            }
            PendingMode.CONFIRM_STILL_TEXT -> {
                if (shape != TEXT_CURSOR_SHAPE) {
                    // Pointer left the previous text box onto a non-text target;
                    // cancel stale confirmation, but keep awaiting a fresh "text"
                    // transition in case clicking this control opens an input.
                    pending = PendingTap(
                        mode = PendingMode.AWAIT_TEXT_TRANSITION,
                        token = ++nextToken,
                        expiresAtMs = current.expiresAtMs,
                    )
                }
                AutoImeDecision.None
            }
        }
    }

    fun onTextInputFocus(focused: Boolean, nowMs: Long): AutoImeDecision {
        if (!focused) return AutoImeDecision.None
        val current = pending ?: return AutoImeDecision.None
        if (nowMs > current.expiresAtMs) {
            pending = null
            return AutoImeDecision.None
        }
        pending = null
        return AutoImeDecision.OpenNow
    }

    fun onConfirmTimeout(token: Long, currentCursorShape: String): AutoImeDecision {
        val current = pending ?: return AutoImeDecision.None
        if (current.token != token || current.mode != PendingMode.CONFIRM_STILL_TEXT) {
            return AutoImeDecision.None
        }
        pending = null
        return if (currentCursorShape == TEXT_CURSOR_SHAPE) {
            AutoImeDecision.OpenNow
        } else {
            AutoImeDecision.None
        }
    }

    fun clearPending() {
        pending = null
    }

    fun reset() {
        pending = null
        lastTapX = null
        lastTapY = null
    }

    companion object {
        const val TEXT_CURSOR_SHAPE = "text"
        const val AWAIT_TEXT_WINDOW_MS = 1200L
        const val SAME_SPOT_RADIUS = 0.05

        fun confirmDelayMs(rttMs: Int?): Long =
            ((rttMs ?: 60) + 160).coerceIn(200, 450).toLong()
    }
}
