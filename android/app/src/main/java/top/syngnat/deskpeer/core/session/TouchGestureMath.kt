package top.syngnat.deskpeer.core.session

import kotlin.math.abs
import kotlin.math.max
import kotlin.math.truncate

enum class TwoFingerIntent { UNDECIDED, SCROLL, ZOOM }

enum class ThreeFingerAction { NONE, SWIPE_DOWN_HUD, SWIPE_UP_KEYBOARD }

data class WheelStepResult(
    val deltaY: Int,
    val deltaX: Int,
    val remainderX: Float,
    val remainderY: Float,
)

data class ViewportTransform(
    val zoomScale: Float,
    val panX: Float,
    val panY: Float,
)

/**
 * Pure geometry and gesture disambiguation helpers for Android remote touch control.
 */
object TouchGestureMath {
    const val MIN_ZOOM = 1f
    const val MAX_ZOOM = 4f
    const val ZOOM_SNAP_THRESHOLD = 1.03f

    fun classifyTwoFingerIntent(
        centroidDistPx: Float,
        spanDeltaPx: Float,
        scrollSlopPx: Float,
        pinchSlopPx: Float,
    ): TwoFingerIntent {
        val absSpan = abs(spanDeltaPx)
        if (absSpan >= pinchSlopPx && absSpan > centroidDistPx * 0.65f) {
            return TwoFingerIntent.ZOOM
        }
        if (centroidDistPx >= scrollSlopPx && absSpan <= centroidDistPx * 0.65f) {
            return TwoFingerIntent.SCROLL
        }
        return TwoFingerIntent.UNDECIDED
    }

    /**
     * Converts touch translation into natural-scrolling mouse wheel deltas so remote
     * content follows the user's fingers while filtering minor off-axis wobble.
     */
    fun naturalWheelSteps(
        accumX: Float,
        accumY: Float,
        stepPx: Float,
        deltaPerStep: Int = 60,
    ): WheelStepResult {
        if (stepPx <= 0f || deltaPerStep <= 0) {
            return WheelStepResult(0, 0, accumX, accumY)
        }
        val absX = abs(accumX)
        val absY = abs(accumY)
        val suppressX = absY >= stepPx && absY > absX * 2.0f
        val suppressY = absX >= stepPx && absX > absY * 2.0f

        var remY = if (suppressY) 0f else accumY
        var remX = if (suppressX) 0f else accumX

        val stepsY = if (abs(remY) >= stepPx) truncate(remY / stepPx).toInt() else 0
        if (stepsY != 0) {
            remY -= stepsY * stepPx
        }
        val stepsX = if (abs(remX) >= stepPx) truncate(remX / stepPx).toInt() else 0
        if (stepsX != 0) {
            remX -= stepsX * stepPx
        }

        // Swiping fingers up (accumY < 0) moves content up -> negative wheel delta (scroll down).
        val deltaY = stepsY * deltaPerStep
        // Swiping fingers left (accumX < 0) moves content left -> positive hwheel delta (scroll right).
        val deltaX = -stepsX * deltaPerStep
        return WheelStepResult(
            deltaY = deltaY,
            deltaX = deltaX,
            remainderX = remX,
            remainderY = remY,
        )
    }

    fun clampViewportPan(
        zoom: Float,
        panX: Float,
        panY: Float,
        viewWidth: Float,
        viewHeight: Float,
    ): Pair<Float, Float> {
        if (zoom <= ZOOM_SNAP_THRESHOLD || viewWidth <= 0f || viewHeight <= 0f) {
            return 0f to 0f
        }
        val maxPanX = ((zoom - 1f) * viewWidth) / 2f
        val maxPanY = ((zoom - 1f) * viewHeight) / 2f
        return panX.coerceIn(-maxPanX, maxPanX) to panY.coerceIn(-maxPanY, maxPanY)
    }

    fun computeZoomPan(
        oldZoom: Float,
        oldPanX: Float,
        oldPanY: Float,
        scaleFactor: Float,
        centroidDeltaX: Float,
        centroidDeltaY: Float,
        focalX: Float,
        focalY: Float,
        viewWidth: Float,
        viewHeight: Float,
        minZoom: Float = MIN_ZOOM,
        maxZoom: Float = MAX_ZOOM,
    ): ViewportTransform {
        val clampedOldZoom = max(minZoom, oldZoom)
        val safeFactor = if (scaleFactor.isFinite() && scaleFactor > 0f) scaleFactor else 1f
        val nextZoom = (clampedOldZoom * safeFactor).coerceIn(minZoom, maxZoom)
        if (nextZoom <= ZOOM_SNAP_THRESHOLD) {
            return ViewportTransform(minZoom, 0f, 0f)
        }
        val cx = viewWidth / 2f
        val cy = viewHeight / 2f
        val ratio = nextZoom / clampedOldZoom
        val rawPanX = centroidDeltaX + (focalX - cx) * (1f - ratio) + oldPanX * ratio
        val rawPanY = centroidDeltaY + (focalY - cy) * (1f - ratio) + oldPanY * ratio
        val (clampedX, clampedY) = clampViewportPan(nextZoom, rawPanX, rawPanY, viewWidth, viewHeight)
        return ViewportTransform(nextZoom, clampedX, clampedY)
    }

    fun classifyThreeFingerSwipe(dx: Float, dy: Float, thresholdPx: Float): ThreeFingerAction {
        if (thresholdPx <= 0f) return ThreeFingerAction.NONE
        if (abs(dy) >= thresholdPx && abs(dy) > abs(dx) * 1.4f) {
            return if (dy > 0f) ThreeFingerAction.SWIPE_DOWN_HUD else ThreeFingerAction.SWIPE_UP_KEYBOARD
        }
        return ThreeFingerAction.NONE
    }

    /**
     * Returns the normalized vertical focus anchor (`0..1`) that docked keyboard
     * viewport lifting must keep visible. On a locked remote screen, users often
     * open the keyboard via "Reveal password box" or the floating dock without
     * tapping the password field directly, leaving `cursorNormY` at default 0.5
     * or upper screen; clamp up to the host OS password prompt region.
     */
    fun effectiveKeyboardFocusNormY(
        cursorNormY: Float,
        remoteScreenLocked: Boolean,
        targetPlatform: String,
    ): Float {
        val clamped = (if (cursorNormY.isFinite()) cursorNormY else 0.5f).coerceIn(0f, 1f)
        if (!remoteScreenLocked) return clamped
        val platform = targetPlatform.trim().lowercase()
        val lockFloor = if (platform == "darwin" || platform == "macos") 0.86f else 0.68f
        return maxOf(clamped, lockFloor)
    }

    /**
     * Computes upward vertical translation (in pixels, >= 0) so the tapped remote
     * input stays comfortably visible above a docked software keyboard without
     * shrinking the remote desktop. Floating IMEs report 0 overlap and get 0 lift.
     */
    fun computeKeyboardViewportLift(
        viewWidth: Float,
        viewHeight: Float,
        remoteWidth: Int,
        remoteHeight: Int,
        zoomScale: Float,
        panY: Float,
        cursorNormY: Float,
        keyboardOverlapPx: Float,
    ): Float {
        if (!keyboardOverlapPx.isFinite() || keyboardOverlapPx <= 1f || viewWidth <= 1f || viewHeight <= 1f) {
            return 0f
        }
        val clampedOverlap = keyboardOverlapPx.coerceAtMost(viewHeight)
        val visibleHeight = viewHeight - clampedOverlap
        if (visibleHeight <= 1f) return 0f

        val fit = RemoteViewport.fitRect(viewWidth, viewHeight, remoteWidth, remoteHeight)
        if (fit.width <= 0f || fit.height <= 0f) return 0f

        val zoomed = zoomScale.isFinite() && zoomScale > ZOOM_SNAP_THRESHOLD
        val scale = if (zoomed) zoomScale.coerceIn(MIN_ZOOM, MAX_ZOOM) else MIN_ZOOM
        val effPanY = if (zoomed && panY.isFinite()) panY else 0f
        val cy = viewHeight / 2f
        val vidTop = cy + effPanY + (fit.top - cy) * scale
        val vidHeight = fit.height * scale
        val vidBottom = vidTop + vidHeight
        if (vidBottom <= visibleHeight) return 0f

        val ny = (if (cursorNormY.isFinite()) cursorNormY else 0.5f).coerceIn(0f, 1f)
        val cursorY = vidTop + ny * vidHeight
        val bottomMargin = minOf(28f, visibleHeight * 0.25f)
        if (cursorY <= visibleHeight - bottomMargin) return 0f

        val targetY = minOf(visibleHeight - bottomMargin, maxOf(minOf(20f, visibleHeight * 0.4f), visibleHeight * 0.62f))
        val maxLift = minOf(clampedOverlap, vidBottom - visibleHeight).coerceAtLeast(0f)
        return (cursorY - targetY).coerceIn(0f, maxLift)
    }
}
