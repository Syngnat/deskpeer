package top.syngnat.deskpeer.ui.components

import android.os.SystemClock
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.core.session.NormalizedPoint
import top.syngnat.deskpeer.core.session.RemoteViewport
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.core.session.ThreeFingerAction
import top.syngnat.deskpeer.core.session.TouchGestureMath
import top.syngnat.deskpeer.core.session.TwoFingerIntent
import kotlin.math.max

@Composable
fun RemoteGestureLayer(
    engine: SessionEngine,
    trackpad: Boolean,
    remoteWidth: Int,
    remoteHeight: Int,
    viewport: SessionViewportState,
    sensitivity: Float = 1.0f,
    hapticEnabled: Boolean = true,
    leftDragLocked: Boolean = false,
    externalMouseButtonHeld: Boolean = false,
    onReleaseDragLock: () -> Unit = {},
    onToggleControls: () -> Unit = {},
    onOpenKeyboard: () -> Unit = {},
    onPrimaryTap: (tapX: Double, tapY: Double, prevX: Double, prevY: Double, isTrackpad: Boolean) -> Unit = { _, _, _, _, _ -> },
    modifier: Modifier = Modifier,
) {
    val haptic = LocalHapticFeedback.current
    val currentTrackpad by rememberUpdatedState(trackpad)
    val currentSensitivity by rememberUpdatedState(sensitivity.coerceIn(0.5f, 2.5f))
    val currentHaptic by rememberUpdatedState(hapticEnabled)
    val currentRemoteWidth by rememberUpdatedState(remoteWidth)
    val currentRemoteHeight by rememberUpdatedState(remoteHeight)
    val currentLeftDragLocked by rememberUpdatedState(leftDragLocked)
    val currentExternalMouseHeld by rememberUpdatedState(externalMouseButtonHeld)
    val currentOnReleaseDragLock by rememberUpdatedState(onReleaseDragLock)
    val currentOnToggleControls by rememberUpdatedState(onToggleControls)
    val currentOnOpenKeyboard by rememberUpdatedState(onOpenKeyboard)
    val currentOnPrimaryTap by rememberUpdatedState(onPrimaryTap)

    Box(
        modifier = modifier.pointerInput(engine, viewport) {
            var lastTapUptimeMs = 0L
            var lastTapPos = Offset.Zero
            awaitEachGesture {
                val down = awaitFirstDown(requireUnconsumed = false)
                val start = down.position
                val wheelStepPx = 8.dp.toPx()
                val scrollSlopPx = 12.dp.toPx()
                val pinchSlopPx = 18.dp.toPx()
                val threeFingerThresholdPx = 40.dp.toPx()
                val doubleTapRadiusPx = 48.dp.toPx()
                val edgeMarginPx = 36.dp.toPx()
                val doubleTapCandidate =
                    (down.uptimeMillis - lastTapUptimeMs) in 0L..320L &&
                        (start - lastTapPos).getDistance() <= doubleTapRadiusPx

                var last = start
                var total = Offset.Zero
                var maxPointers = 1
                var moved = false
                var longPressTriggered = false
                var directButtonDown = false
                var dragPending = doubleTapCandidate
                var trackpadDragging = false

                // Read live transform from stable holder inside pointerInput (zero composition reads).
                var liveZoom = viewport.zoomScale
                var livePan = viewport.panOffset

                var twoFingerOriginCentroid: Offset? = null
                var twoFingerOriginSpan: Float? = null
                var previousCentroid: Offset? = null
                var previousSpan: Float? = null
                var twoFingerIntent = TwoFingerIntent.UNDECIDED
                var wheelAccumX = 0f
                var wheelAccumY = 0f

                var threeFingerOriginCentroid: Offset? = null
                var threeFingerActionFired = false

                var lastUptime = down.uptimeMillis

                fun normalize(position: Offset): NormalizedPoint? {
                    val scale = max(1f, liveZoom)
                    val center = Offset(size.width / 2f, size.height / 2f)
                    val unlifted = Offset(position.x, position.y + viewport.keyboardLiftPx)
                    val unzoomed = (unlifted - center - livePan) / scale + center
                    return RemoteViewport.mapLocalToRemote(
                        localX = unzoomed.x,
                        localY = unzoomed.y,
                        viewWidth = size.width.toFloat(),
                        viewHeight = size.height.toFloat(),
                        remoteWidth = currentRemoteWidth,
                        remoteHeight = currentRemoteHeight,
                    )
                }

                if (currentExternalMouseHeld && !currentTrackpad) {
                    normalize(start)?.let { pt ->
                        engine.movePointerAbsolute(pt.x, pt.y)
                    }
                }

                fun releaseHeldButtons() {
                    if (directButtonDown) {
                        engine.mouseUp()
                        directButtonDown = false
                    }
                    if (trackpadDragging) {
                        engine.mouseUp()
                        trackpadDragging = false
                    }
                }

                try {
                    while (true) {
                        val awaitLongPress = !currentTrackpad &&
                            !currentExternalMouseHeld &&
                            !moved &&
                            maxPointers == 1 &&
                            !longPressTriggered &&
                            !doubleTapCandidate
                        val event = if (awaitLongPress) {
                            val remaining = 420L - (SystemClock.uptimeMillis() - down.uptimeMillis)
                            if (remaining <= 0L) {
                                longPressTriggered = true
                                if (currentHaptic) haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                normalize(start)?.let {
                                    engine.clickAt(it.x, it.y, "right")
                                }
                                continue
                            }
                            withTimeoutOrNull(remaining) { awaitPointerEvent() }
                        } else {
                            awaitPointerEvent()
                        }
                        if (event == null) {
                            longPressTriggered = true
                            if (currentHaptic) haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                            normalize(start)?.let {
                                engine.clickAt(it.x, it.y, "right")
                            }
                            continue
                        }

                        val active = event.changes.filter { it.pressed }
                        if (active.isEmpty()) break
                        maxPointers = max(maxPointers, active.size)
                        lastUptime = event.changes.maxOfOrNull { it.uptimeMillis } ?: lastUptime

                        if (maxPointers >= 3) {
                            dragPending = false
                            releaseHeldButtons()
                            previousCentroid = null
                            previousSpan = null
                            twoFingerOriginCentroid = null
                            twoFingerOriginSpan = null
                            if (active.size >= 3) {
                                var sumX = 0f
                                var sumY = 0f
                                active.forEach {
                                    sumX += it.position.x
                                    sumY += it.position.y
                                }
                                val centroid = Offset(sumX / active.size, sumY / active.size)
                                val origin = threeFingerOriginCentroid
                                if (origin == null) {
                                    threeFingerOriginCentroid = centroid
                                } else if (!threeFingerActionFired) {
                                    val delta = centroid - origin
                                    if (delta.getDistance() > viewConfiguration.touchSlop) {
                                        moved = true
                                    }
                                    when (TouchGestureMath.classifyThreeFingerSwipe(delta.x, delta.y, threeFingerThresholdPx)) {
                                        ThreeFingerAction.SWIPE_DOWN_HUD -> {
                                            threeFingerActionFired = true
                                            moved = true
                                            if (currentHaptic) haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                            currentOnToggleControls()
                                        }
                                        ThreeFingerAction.SWIPE_UP_KEYBOARD -> {
                                            threeFingerActionFired = true
                                            moved = true
                                            if (currentHaptic) haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                            currentOnOpenKeyboard()
                                        }
                                        ThreeFingerAction.NONE -> Unit
                                    }
                                }
                            }
                            event.changes.forEach { it.consume() }
                            continue
                        }

                        if (maxPointers == 2) {
                            dragPending = false
                            releaseHeldButtons()
                            if (active.size >= 2) {
                                var sumX = 0f
                                var sumY = 0f
                                active.forEach {
                                    sumX += it.position.x
                                    sumY += it.position.y
                                }
                                val centroid = Offset(sumX / active.size, sumY / active.size)
                                var spanSum = 0f
                                active.forEach {
                                    spanSum += (it.position - centroid).getDistance()
                                }
                                val span = spanSum / active.size
                                val originC = twoFingerOriginCentroid
                                val originS = twoFingerOriginSpan
                                val prevC = previousCentroid
                                val prevS = previousSpan
                                if (originC == null || originS == null || prevC == null || prevS == null) {
                                    twoFingerOriginCentroid = centroid
                                    twoFingerOriginSpan = span
                                    previousCentroid = centroid
                                    previousSpan = span
                                } else {
                                    val totalCentroidDist = (centroid - originC).getDistance()
                                    val totalSpanDelta = span - originS
                                    if (totalCentroidDist > viewConfiguration.touchSlop) {
                                        moved = true
                                    }
                                    if (twoFingerIntent == TwoFingerIntent.UNDECIDED) {
                                        twoFingerIntent = TouchGestureMath.classifyTwoFingerIntent(
                                            centroidDistPx = totalCentroidDist,
                                            spanDeltaPx = totalSpanDelta,
                                            scrollSlopPx = scrollSlopPx,
                                            pinchSlopPx = pinchSlopPx,
                                        )
                                    }
                                    val deltaPan = centroid - prevC
                                    when (twoFingerIntent) {
                                        TwoFingerIntent.ZOOM -> {
                                            val factor = if (prevS > 16f && span > 16f) span / prevS else 1f
                                            val next = TouchGestureMath.computeZoomPan(
                                                oldZoom = liveZoom,
                                                oldPanX = livePan.x,
                                                oldPanY = livePan.y,
                                                scaleFactor = factor,
                                                centroidDeltaX = deltaPan.x,
                                                centroidDeltaY = deltaPan.y,
                                                focalX = prevC.x,
                                                focalY = prevC.y + viewport.keyboardLiftPx,
                                                viewWidth = size.width.toFloat(),
                                                viewHeight = size.height.toFloat(),
                                            )
                                            liveZoom = next.zoomScale
                                            livePan = Offset(next.panX, next.panY)
                                            viewport.updateTransform(liveZoom, livePan)
                                            moved = true
                                        }
                                        TwoFingerIntent.SCROLL -> {
                                            wheelAccumX += deltaPan.x
                                            wheelAccumY += deltaPan.y
                                            val step = TouchGestureMath.naturalWheelSteps(
                                                accumX = wheelAccumX,
                                                accumY = wheelAccumY,
                                                stepPx = wheelStepPx,
                                                deltaPerStep = 60,
                                            )
                                            wheelAccumX = step.remainderX
                                            wheelAccumY = step.remainderY
                                            if (step.deltaY != 0 || step.deltaX != 0) {
                                                moved = true
                                                if (currentTrackpad) {
                                                    engine.wheel(step.deltaY, step.deltaX)
                                                } else {
                                                    normalize(centroid)?.let { pt ->
                                                        engine.wheelAt(pt.x, pt.y, step.deltaY, step.deltaX)
                                                    } ?: engine.wheel(step.deltaY, step.deltaX)
                                                }
                                            }
                                        }
                                        TwoFingerIntent.UNDECIDED -> Unit
                                    }
                                    previousCentroid = centroid
                                    previousSpan = span
                                }
                            } else {
                                previousCentroid = null
                                previousSpan = null
                            }
                            event.changes.forEach { it.consume() }
                            continue
                        }

                        previousCentroid = null
                        previousSpan = null
                        if (longPressTriggered) {
                            event.changes.forEach { it.consume() }
                            continue
                        }
                        val change = event.changes.firstOrNull { it.id == down.id } ?: active.first()
                        val delta = change.position - last
                        last = change.position
                        total += delta
                        if (total.getDistance() > viewConfiguration.touchSlop) moved = true

                        if (currentTrackpad) {
                            if (moved) {
                                if (dragPending && !trackpadDragging && !currentLeftDragLocked && !currentExternalMouseHeld) {
                                    engine.mouseDown("left")
                                    trackpadDragging = true
                                }
                                engine.movePointerRelative(
                                    dx = delta.x * currentSensitivity,
                                    dy = delta.y * currentSensitivity,
                                    viewWidth = size.width.toFloat(),
                                    viewHeight = size.height.toFloat(),
                                )
                                val (nx, ny) = engine.currentPointer()
                                viewport.updateCursor(nx.toFloat(), ny.toFloat())
                                if (liveZoom > TouchGestureMath.ZOOM_SNAP_THRESHOLD && size.width > 0 && size.height > 0) {
                                    livePan = viewport.autoPanCursorIntoView(
                                        nx = nx.toFloat(),
                                        ny = ny.toFloat(),
                                        stageWidth = size.width.toFloat(),
                                        stageHeight = size.height.toFloat(),
                                        remoteWidth = currentRemoteWidth,
                                        remoteHeight = currentRemoteHeight,
                                        edgeMarginPx = edgeMarginPx,
                                    )
                                }
                            }
                        } else if (moved) {
                            if (currentExternalMouseHeld) {
                                normalize(change.position)?.let {
                                    engine.movePointerAbsolute(it.x, it.y)
                                }
                            } else {
                                val zoomPanActive = liveZoom > TouchGestureMath.ZOOM_SNAP_THRESHOLD && !doubleTapCandidate
                                if (zoomPanActive) {
                                    val (clampedX, clampedY) = TouchGestureMath.clampViewportPan(
                                        zoom = liveZoom,
                                        panX = livePan.x + delta.x,
                                        panY = livePan.y + delta.y,
                                        viewWidth = size.width.toFloat(),
                                        viewHeight = size.height.toFloat(),
                                    )
                                    livePan = Offset(clampedX, clampedY)
                                    viewport.updateTransform(liveZoom, livePan)
                                } else {
                                    if (!directButtonDown) {
                                        val mappedStart = normalize(start)
                                        if (mappedStart != null) {
                                            engine.movePointerAbsolute(mappedStart.x, mappedStart.y)
                                            engine.mouseDown()
                                            directButtonDown = true
                                        }
                                    }
                                    if (directButtonDown) {
                                        normalize(change.position)?.let {
                                            engine.movePointerAbsolute(it.x, it.y)
                                        }
                                    }
                                }
                            }
                        }
                        change.consume()
                    }
                } finally {
                    releaseHeldButtons()
                }

                val duration = lastUptime - down.uptimeMillis
                if (!longPressTriggered && !threeFingerActionFired && !currentExternalMouseHeld) {
                    if (maxPointers == 1 && !moved) {
                        if (currentTrackpad) {
                            if (currentLeftDragLocked) {
                                currentOnReleaseDragLock()
                            } else {
                                val (curX, curY) = engine.currentPointer()
                                engine.clickLast()
                                currentOnPrimaryTap(curX, curY, curX, curY, true)
                            }
                        } else {
                            normalize(start)?.let {
                                val (prevX, prevY) = engine.currentPointer()
                                engine.clickAt(it.x, it.y)
                                viewport.updateCursor(it.x.toFloat(), it.y.toFloat())
                                currentOnPrimaryTap(it.x, it.y, prevX, prevY, false)
                            }
                        }
                        lastTapUptimeMs = lastUptime
                        lastTapPos = start
                    } else if (maxPointers == 2 && twoFingerIntent == TwoFingerIntent.UNDECIDED && !moved && duration < 350) {
                        if (currentHaptic) haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                        if (currentTrackpad) {
                            engine.clickLast("right")
                        } else {
                            normalize(twoFingerOriginCentroid ?: start)?.let {
                                engine.clickAt(it.x, it.y, "right")
                            }
                        }
                    } else if (maxPointers >= 3 && !moved && duration < 350) {
                        if (currentHaptic) haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                        currentOnToggleControls()
                    }
                }
            }
        },
    )
}
