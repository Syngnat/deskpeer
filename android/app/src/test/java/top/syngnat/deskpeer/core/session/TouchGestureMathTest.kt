package top.syngnat.deskpeer.core.session

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class TouchGestureMathTest {
    @Test fun classifiesParallelTwoFingerDragAsScrollEvenWithSmallSpanJitter() {
        val intent = TouchGestureMath.classifyTwoFingerIntent(
            centroidDistPx = 42f,
            spanDeltaPx = 14f,
            scrollSlopPx = 24f,
            pinchSlopPx = 36f,
        )
        assertEquals(TwoFingerIntent.SCROLL, intent)
    }

    @Test fun classifiesSpreadingPinchAsZoom() {
        val intent = TouchGestureMath.classifyTwoFingerIntent(
            centroidDistPx = 10f,
            spanDeltaPx = 48f,
            scrollSlopPx = 24f,
            pinchSlopPx = 36f,
        )
        assertEquals(TwoFingerIntent.ZOOM, intent)
    }

    @Test fun leavesTinySubSlopMovementUndecided() {
        val intent = TouchGestureMath.classifyTwoFingerIntent(
            centroidDistPx = 12f,
            spanDeltaPx = 8f,
            scrollSlopPx = 24f,
            pinchSlopPx = 36f,
        )
        assertEquals(TwoFingerIntent.UNDECIDED, intent)
    }

    @Test fun naturalWheelStepsFollowTouchDirectionAndSuppressMinorAxisWobble() {
        // Dragging fingers UP (negative Y) moves content up -> scroll down (negative wheel delta).
        val scrollDown = TouchGestureMath.naturalWheelSteps(
            accumX = 6f,
            accumY = -50f,
            stepPx = 20f,
            deltaPerStep = 60,
        )
        assertEquals(-120, scrollDown.deltaY)
        assertEquals(0, scrollDown.deltaX)
        assertEquals(0f, scrollDown.remainderX, 0.001f)
        assertEquals(-10f, scrollDown.remainderY, 0.001f)

        // Dragging fingers DOWN (positive Y) -> scroll up (positive wheel delta).
        val scrollUp = TouchGestureMath.naturalWheelSteps(
            accumX = 0f,
            accumY = 45f,
            stepPx = 20f,
            deltaPerStep = 60,
        )
        assertEquals(120, scrollUp.deltaY)
        assertEquals(5f, scrollUp.remainderY, 0.001f)

        // Dragging fingers LEFT (negative X) -> scroll right (positive hwheel delta).
        val scrollRight = TouchGestureMath.naturalWheelSteps(
            accumX = -25f,
            accumY = 4f,
            stepPx = 20f,
            deltaPerStep = 60,
        )
        assertEquals(60, scrollRight.deltaX)
        assertEquals(0, scrollRight.deltaY)
        assertEquals(-5f, scrollRight.remainderX, 0.001f)
    }

    @Test fun computeZoomPanKeepsFocalAnchorAndSnapsNear1x() {
        val zoomed = TouchGestureMath.computeZoomPan(
            oldZoom = 1f,
            oldPanX = 0f,
            oldPanY = 0f,
            scaleFactor = 2f,
            centroidDeltaX = 0f,
            centroidDeltaY = 0f,
            focalX = 1200f,
            focalY = 600f,
            viewWidth = 2000f,
            viewHeight = 1000f,
        )
        assertEquals(2f, zoomed.zoomScale, 0.001f)
        assertEquals(-200f, zoomed.panX, 0.001f)
        assertEquals(-100f, zoomed.panY, 0.001f)

        val snapped = TouchGestureMath.computeZoomPan(
            oldZoom = 1.1f,
            oldPanX = 40f,
            oldPanY = -20f,
            scaleFactor = 0.9f,
            centroidDeltaX = 5f,
            centroidDeltaY = 5f,
            focalX = 1000f,
            focalY = 500f,
            viewWidth = 2000f,
            viewHeight = 1000f,
        )
        assertEquals(1f, snapped.zoomScale, 0.001f)
        assertEquals(0f, snapped.panX, 0.001f)
        assertEquals(0f, snapped.panY, 0.001f)
    }

    @Test fun clampViewportPanBoundsWithinZoomedMargins() {
        val (px, py) = TouchGestureMath.clampViewportPan(
            zoom = 2f,
            panX = 2000f,
            panY = -2000f,
            viewWidth = 1000f,
            viewHeight = 600f,
        )
        assertEquals(500f, px, 0.001f)
        assertEquals(-300f, py, 0.001f)
    }

    @Test fun classifiesThreeFingerVerticalSwipes() {
        assertEquals(
            ThreeFingerAction.SWIPE_DOWN_HUD,
            TouchGestureMath.classifyThreeFingerSwipe(dx = 15f, dy = 120f, thresholdPx = 80f),
        )
        assertEquals(
            ThreeFingerAction.SWIPE_UP_KEYBOARD,
            TouchGestureMath.classifyThreeFingerSwipe(dx = -10f, dy = -110f, thresholdPx = 80f),
        )
        assertEquals(
            ThreeFingerAction.NONE,
            TouchGestureMath.classifyThreeFingerSwipe(dx = 140f, dy = 90f, thresholdPx = 80f),
        )
        assertTrue(TouchGestureMath.classifyThreeFingerSwipe(dx = 0f, dy = 40f, thresholdPx = 80f) == ThreeFingerAction.NONE)
    }

    @Test fun computeKeyboardViewportLiftKeepsBottomInputVisibleAboveDockedIme() {
        // Floating IME reports zero overlap -> zero lift.
        assertEquals(
            0f,
            TouchGestureMath.computeKeyboardViewportLift(
                viewWidth = 2400f, viewHeight = 1080f, remoteWidth = 1920, remoteHeight = 1080,
                zoomScale = 1f, panY = 0f, cursorNormY = 0.85f, keyboardOverlapPx = 0f,
            ),
            0.001f,
        )

        // Docked landscape keyboard (~720px of 1080px height) lifts bottom input (ny=0.85) into visible 360px band.
        val lift = TouchGestureMath.computeKeyboardViewportLift(
            viewWidth = 2400f, viewHeight = 1080f, remoteWidth = 1920, remoteHeight = 1080,
            zoomScale = 1f, panY = 0f, cursorNormY = 0.85f, keyboardOverlapPx = 720f,
        )
        assertTrue(lift > 650f && lift <= 720f)
        val apparentY = 0.85f * 1080f - lift
        assertTrue(apparentY > 20f && apparentY < 340f)

        // Top input already above keyboard needs no lift.
        assertEquals(
            0f,
            TouchGestureMath.computeKeyboardViewportLift(
                viewWidth = 2400f, viewHeight = 1080f, remoteWidth = 1920, remoteHeight = 1080,
                zoomScale = 1f, panY = 0f, cursorNormY = 0.10f, keyboardOverlapPx = 720f,
            ),
            0.001f,
        )

        // Lock-screen focus anchor keeps Windows/macOS password field above docked IME even when cursor is still at 0.5/0.2.
        val winFocus = TouchGestureMath.effectiveKeyboardFocusNormY(0.50f, remoteScreenLocked = true, targetPlatform = "windows")
        val macFocus = TouchGestureMath.effectiveKeyboardFocusNormY(0.20f, remoteScreenLocked = true, targetPlatform = "darwin")
        assertEquals(0.68f, winFocus, 0.001f)
        assertEquals(0.86f, macFocus, 0.001f)
        assertEquals(0.20f, TouchGestureMath.effectiveKeyboardFocusNormY(0.20f, remoteScreenLocked = false, targetPlatform = "darwin"), 0.001f)
        val winLockLift = TouchGestureMath.computeKeyboardViewportLift(
            viewWidth = 2400f, viewHeight = 1080f, remoteWidth = 1920, remoteHeight = 1080,
            zoomScale = 1f, panY = 0f, cursorNormY = winFocus, keyboardOverlapPx = 720f,
        )
        val winApparentY = 0.68f * 1080f - winLockLift
        assertTrue(winApparentY > 20f && winApparentY < 340f)
    }
}
