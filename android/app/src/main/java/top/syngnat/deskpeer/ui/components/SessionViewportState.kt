package top.syngnat.deskpeer.ui.components

import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import top.syngnat.deskpeer.core.session.RemoteViewport
import top.syngnat.deskpeer.core.session.TouchGestureMath
import kotlin.math.roundToInt

/**
 * Stable state holder for high-frequency (60-120Hz) remote stage viewport transform
 * and virtual cursor position.
 *
 * Root session composables hold this object without reading its mutable properties,
 * deferring reads to layout/draw lambdas (`Modifier.offset`, `derivedStateOf` leaves)
 * and pushing zoom/pan directly into [TextureViewRenderer] so touch gestures never
 * trigger full-screen Compose recomposition.
 */
@Stable
class SessionViewportState(
    initialCursor: Offset = Offset(0.5f, 0.5f),
) {
    var zoomScale by mutableFloatStateOf(TouchGestureMath.MIN_ZOOM)
        private set

    var panOffset by mutableStateOf(Offset.Zero)
        private set

    var virtualCursor by mutableStateOf(initialCursor)
        private set

    var keyboardLiftPx by mutableFloatStateOf(0f)
        private set

    val isZoomed: Boolean
        get() = zoomScale > TouchGestureMath.ZOOM_SNAP_THRESHOLD

    val zoomTenths: Int
        get() = (zoomScale * 10f).roundToInt()

    private var rendererTarget: TextureViewRenderer? = null

    fun attachRenderer(renderer: TextureViewRenderer?) {
        rendererTarget = renderer
        renderer?.setViewportTransform(zoomScale, panOffset.x, panOffset.y)
        renderer?.translationY = -keyboardLiftPx
    }

    fun updateKeyboardLift(liftPx: Float) {
        val clamped = if (liftPx.isFinite() && liftPx > 0.5f) liftPx else 0f
        if (keyboardLiftPx == clamped) return
        keyboardLiftPx = clamped
        rendererTarget?.translationY = -clamped
    }

    fun updateTransform(scale: Float, pan: Offset) {
        if (zoomScale == scale && panOffset == pan) return
        zoomScale = scale
        panOffset = pan
        rendererTarget?.setViewportTransform(scale, pan.x, pan.y)
    }

    fun updateCursor(nx: Float, ny: Float) {
        val next = Offset(nx.coerceIn(0f, 1f), ny.coerceIn(0f, 1f))
        if (virtualCursor == next) return
        virtualCursor = next
    }

    fun resetZoom() {
        updateTransform(TouchGestureMath.MIN_ZOOM, Offset.Zero)
    }

    fun clampPanForStage(stageWidth: Float, stageHeight: Float) {
        if (stageWidth <= 0f || stageHeight <= 0f) return
        if (zoomScale <= TouchGestureMath.ZOOM_SNAP_THRESHOLD) {
            if (zoomScale != TouchGestureMath.MIN_ZOOM || panOffset != Offset.Zero) {
                resetZoom()
            }
            return
        }
        val (cx, cy) = TouchGestureMath.clampViewportPan(
            zoom = zoomScale,
            panX = panOffset.x,
            panY = panOffset.y,
            viewWidth = stageWidth,
            viewHeight = stageHeight,
        )
        updateTransform(zoomScale, Offset(cx, cy))
    }

    fun stepZoom(targetZoom: Float, stageWidth: Float, stageHeight: Float) {
        val clampedZoom = targetZoom.coerceIn(TouchGestureMath.MIN_ZOOM, TouchGestureMath.MAX_ZOOM)
        if (clampedZoom <= TouchGestureMath.ZOOM_SNAP_THRESHOLD) {
            resetZoom()
        } else {
            val ratio = clampedZoom / zoomScale.coerceAtLeast(1f)
            val (cx, cy) = TouchGestureMath.clampViewportPan(
                zoom = clampedZoom,
                panX = panOffset.x * ratio,
                panY = panOffset.y * ratio,
                viewWidth = stageWidth,
                viewHeight = stageHeight,
            )
            updateTransform(clampedZoom, Offset(cx, cy))
        }
    }

    /**
     * Smoothly pans the zoomed viewport when the virtual cursor approaches the visible stage edge.
     */
    fun autoPanCursorIntoView(
        nx: Float,
        ny: Float,
        stageWidth: Float,
        stageHeight: Float,
        remoteWidth: Int,
        remoteHeight: Int,
        edgeMarginPx: Float,
    ): Offset {
        if (zoomScale <= TouchGestureMath.ZOOM_SNAP_THRESHOLD || stageWidth <= 0f || stageHeight <= 0f) {
            return panOffset
        }
        val rect = RemoteViewport.fitRect(stageWidth, stageHeight, remoteWidth, remoteHeight)
        if (rect.width <= 0f || rect.height <= 0f) return panOffset
        val cx = stageWidth / 2f
        val cy = stageHeight / 2f
        val unzoomedX = rect.left + nx.coerceIn(0f, 1f) * rect.width
        val unzoomedY = rect.top + ny.coerceIn(0f, 1f) * rect.height
        val screenX = cx + panOffset.x + (unzoomedX - cx) * zoomScale
        val screenY = cy + panOffset.y + (unzoomedY - cy) * zoomScale
        var adjustX = 0f
        var adjustY = 0f
        if (screenX < edgeMarginPx) {
            adjustX = edgeMarginPx - screenX
        } else if (screenX > stageWidth - edgeMarginPx) {
            adjustX = (stageWidth - edgeMarginPx) - screenX
        }
        if (screenY < edgeMarginPx) {
            adjustY = edgeMarginPx - screenY
        } else if (screenY > stageHeight - edgeMarginPx) {
            adjustY = (stageHeight - edgeMarginPx) - screenY
        }
        if (adjustX == 0f && adjustY == 0f) return panOffset
        val (clampedX, clampedY) = TouchGestureMath.clampViewportPan(
            zoom = zoomScale,
            panX = panOffset.x + adjustX,
            panY = panOffset.y + adjustY,
            viewWidth = stageWidth,
            viewHeight = stageHeight,
        )
        val nextPan = Offset(clampedX, clampedY)
        updateTransform(zoomScale, nextPan)
        return nextPan
    }
}
