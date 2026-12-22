package top.syngnat.deskpeer.core.session

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteImeAutoTriggerTest {
    @Test fun passiveHoverOverTextNeverOpensIme() {
        val trigger = RemoteImeAutoTrigger()
        assertEquals(AutoImeDecision.None, trigger.onCursorShapeChanged("text", nowMs = 1_000L))
        assertEquals(AutoImeDecision.None, trigger.onCursorShapeChanged("default", nowMs = 1_050L))
        assertEquals(AutoImeDecision.None, trigger.onCursorShapeChanged("text", nowMs = 1_100L))
    }

    @Test fun directTapOpensImeWhenHostReportsTextCursorAfterClick() {
        val trigger = RemoteImeAutoTrigger()
        assertEquals(
            AutoImeDecision.None,
            trigger.onPrimaryTap(
                nowMs = 1_000L,
                isTrackpad = false,
                currentCursorShape = "default",
                tapX = 0.5,
                tapY = 0.8,
                prevCursorX = 0.2,
                prevCursorY = 0.2,
            ),
        )
        assertEquals(AutoImeDecision.OpenNow, trigger.onCursorShapeChanged("text", nowMs = 1_090L))
        // Subsequent hover after pending tap was consumed must not re-fire.
        assertEquals(AutoImeDecision.None, trigger.onCursorShapeChanged("text", nowMs = 1_150L))
    }

    @Test fun directReTapOnSameInputFieldOpensImmediatelyEvenWhenShapeUnchanged() {
        val trigger = RemoteImeAutoTrigger()
        trigger.onPrimaryTap(
            nowMs = 1_000L,
            isTrackpad = false,
            currentCursorShape = "default",
            tapX = 0.50,
            tapY = 0.80,
            prevCursorX = 0.20,
            prevCursorY = 0.20,
        )
        assertEquals(AutoImeDecision.OpenNow, trigger.onCursorShapeChanged("text", nowMs = 1_060L))

        // User dismissed IME, then taps the same input box again while cursor is still "text".
        assertEquals(
            AutoImeDecision.OpenNow,
            trigger.onPrimaryTap(
                nowMs = 5_000L,
                isTrackpad = false,
                currentCursorShape = "text",
                tapX = 0.52,
                tapY = 0.80,
                prevCursorX = 0.50,
                prevCursorY = 0.80,
            ),
        )
    }

    @Test fun directFarTapToButtonCancelsStaleTextConfirmation() {
        val trigger = RemoteImeAutoTrigger()
        trigger.onPrimaryTap(
            nowMs = 1_000L,
            isTrackpad = false,
            currentCursorShape = "default",
            tapX = 0.50,
            tapY = 0.80,
            prevCursorX = 0.50,
            prevCursorY = 0.50,
        )
        assertEquals(AutoImeDecision.OpenNow, trigger.onCursorShapeChanged("text", nowMs = 1_050L))

        // User taps a distant sidebar button while remoteCursorShape is still stale "text".
        val decision = trigger.onPrimaryTap(
            nowMs = 3_000L,
            isTrackpad = false,
            currentCursorShape = "text",
            tapX = 0.08,
            tapY = 0.12,
            prevCursorX = 0.50,
            prevCursorY = 0.80,
            rttMs = 40,
        )
        assertTrue(decision is AutoImeDecision.WaitConfirm)
        val wait = decision as AutoImeDecision.WaitConfirm
        assertEquals(200L, wait.delayMs)

        // Host responds with pointer cursor -> cancels confirmation.
        assertEquals(AutoImeDecision.None, trigger.onCursorShapeChanged("pointer", nowMs = 3_060L))
        assertEquals(AutoImeDecision.None, trigger.onConfirmTimeout(wait.token, currentCursorShape = "pointer"))
    }

    @Test fun directFarTapToAnotherInputOpensAfterConfirmationWindow() {
        val trigger = RemoteImeAutoTrigger()
        trigger.onPrimaryTap(
            nowMs = 1_000L,
            isTrackpad = false,
            currentCursorShape = "default",
            tapX = 0.50,
            tapY = 0.80,
            prevCursorX = 0.50,
            prevCursorY = 0.50,
        )
        assertEquals(AutoImeDecision.OpenNow, trigger.onCursorShapeChanged("text", nowMs = 1_050L))

        val decision = trigger.onPrimaryTap(
            nowMs = 3_000L,
            isTrackpad = false,
            currentCursorShape = "text",
            tapX = 0.85,
            tapY = 0.10,
            prevCursorX = 0.50,
            prevCursorY = 0.80,
            rttMs = 120,
        )
        val wait = decision as AutoImeDecision.WaitConfirm
        assertEquals(280L, wait.delayMs)
        assertEquals(AutoImeDecision.OpenNow, trigger.onConfirmTimeout(wait.token, currentCursorShape = "text"))
    }

    @Test fun trackpadClickOpensImmediatelyOnTextAndWaitsOtherwise() {
        val trigger = RemoteImeAutoTrigger()
        assertEquals(
            AutoImeDecision.OpenNow,
            trigger.onPrimaryTap(nowMs = 1_000L, isTrackpad = true, currentCursorShape = "text"),
        )
        assertEquals(
            AutoImeDecision.None,
            trigger.onPrimaryTap(nowMs = 2_000L, isTrackpad = true, currentCursorShape = "pointer"),
        )
        assertEquals(AutoImeDecision.OpenNow, trigger.onCursorShapeChanged("text", nowMs = 2_200L))
    }

    @Test fun expiredTapAndClearedPendingNeverOpenIme() {
        val trigger = RemoteImeAutoTrigger()
        trigger.onPrimaryTap(nowMs = 1_000L, isTrackpad = false, currentCursorShape = "default", tapX = 0.5, tapY = 0.5, prevCursorX = 0.1, prevCursorY = 0.1)
        assertEquals(
            AutoImeDecision.None,
            trigger.onCursorShapeChanged("text", nowMs = 1_000L + RemoteImeAutoTrigger.AWAIT_TEXT_WINDOW_MS + 1L),
        )

        trigger.onPrimaryTap(nowMs = 3_000L, isTrackpad = false, currentCursorShape = "default", tapX = 0.5, tapY = 0.5, prevCursorX = 0.1, prevCursorY = 0.1)
        trigger.clearPending()
        assertEquals(AutoImeDecision.None, trigger.onCursorShapeChanged("text", nowMs = 3_050L))
    }

    @Test fun directTapOpensImeOnHostTextInputFocusWhenCursorStaysDefaultOrNone() {
        val trigger = RemoteImeAutoTrigger()
        // Windows Chrome/WeChat/Antigravity/Notepad tap where cursor stays "default" or "none" (mouse vanish).
        assertEquals(
            AutoImeDecision.None,
            trigger.onPrimaryTap(
                nowMs = 1_000L,
                isTrackpad = false,
                currentCursorShape = "none",
                tapX = 0.5,
                tapY = 0.85,
                prevCursorX = 0.5,
                prevCursorY = 0.85,
            ),
        )
        assertEquals(AutoImeDecision.OpenNow, trigger.onTextInputFocus(focused = true, nowMs = 1_140L))
        // Pending tap consumed: duplicate focus notifications must not re-fire.
        assertEquals(AutoImeDecision.None, trigger.onTextInputFocus(focused = true, nowMs = 1_200L))
    }

    @Test fun passiveHostTextInputFocusWithoutTapNeverOpensIme() {
        val trigger = RemoteImeAutoTrigger()
        assertEquals(AutoImeDecision.None, trigger.onTextInputFocus(focused = true, nowMs = 1_000L))
        assertEquals(AutoImeDecision.None, trigger.onTextInputFocus(focused = false, nowMs = 1_050L))

        // Expired tap must also ignore late focus pulses.
        trigger.onPrimaryTap(nowMs = 2_000L, isTrackpad = false, currentCursorShape = "default", tapX = 0.4, tapY = 0.5, prevCursorX = 0.1, prevCursorY = 0.1)
        assertEquals(
            AutoImeDecision.None,
            trigger.onTextInputFocus(focused = true, nowMs = 2_000L + RemoteImeAutoTrigger.AWAIT_TEXT_WINDOW_MS + 1L),
        )
    }

    @Test fun hostTextInputFocusShortCircuitsFarTapConfirmWindow() {
        val trigger = RemoteImeAutoTrigger()
        trigger.onPrimaryTap(nowMs = 1_000L, isTrackpad = false, currentCursorShape = "default", tapX = 0.5, tapY = 0.8, prevCursorX = 0.2, prevCursorY = 0.2)
        assertEquals(AutoImeDecision.OpenNow, trigger.onCursorShapeChanged("text", nowMs = 1_050L))

        val decision = trigger.onPrimaryTap(
            nowMs = 3_000L,
            isTrackpad = false,
            currentCursorShape = "text",
            tapX = 0.8,
            tapY = 0.2,
            prevCursorX = 0.5,
            prevCursorY = 0.8,
            rttMs = 100,
        )
        assertTrue(decision is AutoImeDecision.WaitConfirm)
        assertEquals(AutoImeDecision.OpenNow, trigger.onTextInputFocus(focused = true, nowMs = 3_045L))
    }
}
