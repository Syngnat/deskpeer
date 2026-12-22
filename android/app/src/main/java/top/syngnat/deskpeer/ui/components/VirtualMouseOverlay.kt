package top.syngnat.deskpeer.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.DragHandle
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.KeyboardArrowUp
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.outlined.LockOpen
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.ScrollHoldPolicy
import top.syngnat.deskpeer.core.session.TouchGestureMath
import top.syngnat.deskpeer.core.session.VirtualMouseMath
import top.syngnat.deskpeer.core.session.VirtualMousePadOffset
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import kotlin.math.abs
import kotlin.math.hypot
import kotlin.math.roundToInt

/**
 * Classic desktop arrow pointer rendered with hotspot at (0, 0) tip so users in
 * Virtual Mouse mode can aim accurately over both light and dark remote windows.
 *
 * Reads [viewport] state strictly inside [Modifier.offset] so 60-120Hz cursor movement
 * updates only the placement phase with zero Compose recomposition and zero per-frame
 * [Path] allocation.
 */
@Composable
fun VirtualMouseCursor(
    viewport: SessionViewportState,
    stageSize: IntSize,
    remoteWidth: Int,
    remoteHeight: Int,
    leftPressed: Boolean,
    modifier: Modifier = Modifier,
) {
    val p = LocalDeskPeerPalette.current
    val density = LocalDensity.current
    val cursorSizeDp = 28.dp
    val paths = remember(density) {
        val px = with(density) { cursorSizeDp.toPx() }
        val shadowDx = with(density) { 1.5.dp.toPx() }
        val shadowDy = with(density) { 2.dp.toPx() }
        val arrow = Path().apply {
            moveTo(0f, 0f)
            lineTo(0f, px * 0.80f)
            lineTo(px * 0.23f, px * 0.62f)
            lineTo(px * 0.39f, px * 0.94f)
            lineTo(px * 0.53f, px * 0.87f)
            lineTo(px * 0.37f, px * 0.56f)
            lineTo(px * 0.64f, px * 0.55f)
            close()
        }
        val shadow = Path().apply {
            addPath(arrow, Offset(shadowDx, shadowDy))
        }
        arrow to shadow
    }
    val strokeStyle = remember(density) {
        Stroke(
            width = with(density) { 3.2.dp.toPx() },
            join = StrokeJoin.Round,
            cap = StrokeCap.Round,
        )
    }
    val pressRingStroke = remember(density) {
        Stroke(width = with(density) { 2.dp.toPx() })
    }
    Canvas(
        modifier = modifier
            .offset {
                val cursor = viewport.virtualCursor
                val zoom = viewport.zoomScale
                val pan = viewport.panOffset
                val pt = VirtualMouseMath.cursorScreenPosition(
                    normalizedX = cursor.x,
                    normalizedY = cursor.y,
                    viewWidthPx = stageSize.width.toFloat(),
                    viewHeightPx = stageSize.height.toFloat(),
                    remoteWidth = remoteWidth,
                    remoteHeight = remoteHeight,
                    zoomScale = zoom,
                    panXPx = pan.x,
                    panYPx = pan.y,
                )
                if (pt != null) {
                    IntOffset(pt.xPx.roundToInt(), (pt.yPx - viewport.keyboardLiftPx).roundToInt())
                } else {
                    IntOffset(-10_000, -10_000)
                }
            }
            .size(cursorSizeDp),
    ) {
        val w = size.width

        if (leftPressed) {
            drawCircle(
                color = p.stageAccent.copy(alpha = 0.28f),
                radius = w * 0.36f,
                center = Offset(2f, 2f),
            )
            drawCircle(
                color = p.stageAccent,
                radius = w * 0.36f,
                center = Offset(2f, 2f),
                style = pressRingStroke,
            )
        }

        val (arrow, shadow) = paths
        drawPath(shadow, color = Color.Black.copy(alpha = 0.38f))
        drawPath(path = arrow, color = Color.White, style = strokeStyle)
        drawPath(path = arrow, color = Color(0xFF0E1014))
    }
}

/**
 * Floating virtual mouse pad with a dedicated drag handle, one-handed left
 * drag-lock toggle, holdable Left/Right mouse buttons, a draggable/tappable
 * scroll wheel, and an integrated bottom thumb trackpad for pointer movement.
 */
@Composable
fun VirtualMouseButtonPad(
    stageSize: IntSize,
    controlsVisible: Boolean,
    leftDragLocked: Boolean,
    hapticEnabled: Boolean,
    sensitivity: Float = 1f,
    onLeftPressChanged: (Boolean) -> Unit,
    onToggleLeftDragLock: () -> Unit,
    onRightDown: () -> Unit,
    onRightUp: () -> Unit,
    onScroll: (Int) -> Unit,
    onMovePointer: (dxNorm: Double, dyNorm: Double) -> Unit = { _, _ -> },
    onTapLeftClick: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val p = LocalDeskPeerPalette.current
    val density = LocalDensity.current
    val layoutDirection = LocalLayoutDirection.current
    val haptic = LocalHapticFeedback.current
    val safeDrawing = WindowInsets.safeDrawing
    val insetLeftPx = safeDrawing.getLeft(density, layoutDirection).toFloat()
    val insetRightPx = safeDrawing.getRight(density, layoutDirection).toFloat()
    val insetTopPx = safeDrawing.getTop(density).toFloat()
    val insetBottomPx = safeDrawing.getBottom(density).toFloat()
    val marginPx = with(density) { 12.dp.toPx() }
    val bottomClearancePx = with(density) { (if (controlsVisible) 136.dp else 20.dp).toPx() }
    val defaultPadWidthPx = with(density) { 216.dp.toPx() }
    val defaultPadHeightPx = with(density) { 206.dp.toPx() }

    var padSize by remember { mutableStateOf(IntSize.Zero) }
    val padWidthPx = if (padSize.width > 0) padSize.width.toFloat() else defaultPadWidthPx
    val padHeightPx = if (padSize.height > 0) padSize.height.toFloat() else defaultPadHeightPx
    val containerW = stageSize.width.toFloat()
    val containerH = stageSize.height.toFloat()

    var userPositioned by remember { mutableStateOf(false) }
    var padOffset by remember {
        mutableStateOf(
            VirtualMouseMath.defaultPadOffset(
                containerWidthPx = containerW,
                containerHeightPx = containerH,
                padWidthPx = padWidthPx,
                padHeightPx = padHeightPx,
                insetLeftPx = insetLeftPx,
                insetTopPx = insetTopPx,
                insetRightPx = insetRightPx,
                insetBottomPx = insetBottomPx,
                marginPx = marginPx,
                bottomClearancePx = bottomClearancePx,
            ),
        )
    }

    LaunchedEffect(containerW, containerH, padWidthPx, padHeightPx, bottomClearancePx, userPositioned) {
        if (containerW <= 0f || containerH <= 0f) return@LaunchedEffect
        padOffset = if (!userPositioned) {
            VirtualMouseMath.defaultPadOffset(
                containerWidthPx = containerW,
                containerHeightPx = containerH,
                padWidthPx = padWidthPx,
                padHeightPx = padHeightPx,
                insetLeftPx = insetLeftPx,
                insetTopPx = insetTopPx,
                insetRightPx = insetRightPx,
                insetBottomPx = insetBottomPx,
                marginPx = marginPx,
                bottomClearancePx = bottomClearancePx,
            )
        } else {
            VirtualMouseMath.clampPadOffset(
                xPx = padOffset.xPx,
                yPx = padOffset.yPx,
                containerWidthPx = containerW,
                containerHeightPx = containerH,
                padWidthPx = padWidthPx,
                padHeightPx = padHeightPx,
                insetLeftPx = insetLeftPx,
                insetTopPx = insetTopPx,
                insetRightPx = insetRightPx,
                insetBottomPx = insetBottomPx,
                marginPx = marginPx,
            )
        }
    }

    val scrollScope = rememberCoroutineScope()
    var leftButtonHeld by remember { mutableStateOf(false) }
    var rightButtonHeld by remember { mutableStateOf(false) }
    var scrollHoldDirection by remember { mutableIntStateOf(0) }
    var trackpadActive by remember { mutableStateOf(false) }

    val latestContainerW by rememberUpdatedState(containerW)
    val latestContainerH by rememberUpdatedState(containerH)
    val latestPadW by rememberUpdatedState(padWidthPx)
    val latestPadH by rememberUpdatedState(padHeightPx)
    val latestInsetL by rememberUpdatedState(insetLeftPx)
    val latestInsetT by rememberUpdatedState(insetTopPx)
    val latestInsetR by rememberUpdatedState(insetRightPx)
    val latestInsetB by rememberUpdatedState(insetBottomPx)
    val latestHaptic by rememberUpdatedState(hapticEnabled)
    val latestSensitivity by rememberUpdatedState(sensitivity)
    val latestLeftDragLocked by rememberUpdatedState(leftDragLocked)
    val latestOnLeftPressChanged by rememberUpdatedState(onLeftPressChanged)
    val latestOnToggleLeftDragLock by rememberUpdatedState(onToggleLeftDragLock)
    val latestOnRightDown by rememberUpdatedState(onRightDown)
    val latestOnRightUp by rememberUpdatedState(onRightUp)
    val latestOnScroll by rememberUpdatedState(onScroll)
    val latestOnMovePointer by rememberUpdatedState(onMovePointer)
    val latestOnTapLeftClick by rememberUpdatedState(onTapLeftClick)

    val dragHandleDesc = stringResource(R.string.virtual_mouse_drag_handle)
    val lockDesc = stringResource(R.string.virtual_mouse_drag_lock)
    val lockStateDesc = stringResource(
        if (leftDragLocked) R.string.virtual_mouse_drag_locked else R.string.virtual_mouse_drag_unlocked,
    )
    val leftDesc = stringResource(R.string.virtual_mouse_left_button)
    val rightDesc = stringResource(R.string.virtual_mouse_right_button)
    val scrollDesc = stringResource(R.string.virtual_mouse_scroll_wheel)
    val trackpadDesc = stringResource(R.string.virtual_mouse_trackpad_desc)

    Surface(
        modifier = modifier
            .offset { IntOffset(padOffset.xPx.roundToInt(), padOffset.yPx.roundToInt()) }
            .width(216.dp)
            .onSizeChanged { padSize = it },
        shape = RoundedCornerShape(18.dp),
        color = p.stageSurface.copy(alpha = 0.92f),
        shadowElevation = 10.dp,
    ) {
        Column(
            modifier = Modifier
                .border(1.dp, p.stageBorder, RoundedCornerShape(18.dp))
                .padding(8.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 32.dp)
                        .clip(RoundedCornerShape(10.dp))
                        .pointerInput(Unit) {
                            detectDragGestures(
                                onDrag = { change, dragAmount ->
                                    change.consume()
                                    userPositioned = true
                                    padOffset = VirtualMouseMath.clampPadOffset(
                                        xPx = padOffset.xPx + dragAmount.x,
                                        yPx = padOffset.yPx + dragAmount.y,
                                        containerWidthPx = latestContainerW,
                                        containerHeightPx = latestContainerH,
                                        padWidthPx = latestPadW,
                                        padHeightPx = latestPadH,
                                        insetLeftPx = latestInsetL,
                                        insetTopPx = latestInsetT,
                                        insetRightPx = latestInsetR,
                                        insetBottomPx = latestInsetB,
                                        marginPx = marginPx,
                                    )
                                },
                            )
                        }
                        .semantics { contentDescription = dragHandleDesc }
                        .padding(horizontal = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.DragHandle,
                        contentDescription = null,
                        tint = p.stageMuted,
                        modifier = Modifier.size(16.dp),
                    )
                    Text(
                        text = stringResource(R.string.virtual_mouse_pad_title),
                        color = p.stageMuted,
                        style = MaterialTheme.typography.labelSmall,
                        maxLines = 1,
                    )
                }

                Row(
                    modifier = Modifier
                        .defaultMinSize(minHeight = 32.dp)
                        .clip(CircleShape)
                        .background(if (leftDragLocked) p.stageAccent.copy(alpha = 0.20f) else p.stageRaised)
                        .border(
                            1.dp,
                            if (leftDragLocked) p.stageAccent else p.stageBorder,
                            CircleShape,
                        )
                        .clickable(role = Role.Button) {
                            if (latestHaptic) haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            latestOnToggleLeftDragLock()
                        }
                        .semantics {
                            contentDescription = lockDesc
                            stateDescription = lockStateDesc
                        }
                        .padding(horizontal = 9.dp, vertical = 5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(
                        imageVector = if (leftDragLocked) Icons.Outlined.Lock else Icons.Outlined.LockOpen,
                        contentDescription = null,
                        tint = if (leftDragLocked) p.stageAccent else p.stageMuted,
                        modifier = Modifier.size(13.dp),
                    )
                    Text(
                        text = stringResource(R.string.virtual_mouse_drag_lock_short),
                        color = if (leftDragLocked) p.stageAccent else p.stageText,
                        style = MaterialTheme.typography.labelSmall,
                        maxLines = 1,
                    )
                }
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(64.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                val leftActive = leftButtonHeld || leftDragLocked
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .clip(RoundedCornerShape(13.dp))
                        .background(if (leftActive) p.stageAccent.copy(alpha = 0.22f) else p.stageRaised)
                        .border(1.dp, if (leftActive) p.stageAccent else p.stageBorder, RoundedCornerShape(13.dp))
                        .pointerInput(Unit) {
                            awaitEachGesture {
                                val down = awaitFirstDown(requireUnconsumed = false)
                                down.consume()
                                if (latestHaptic) haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                if (latestLeftDragLocked) {
                                    latestOnToggleLeftDragLock()
                                    waitForUpOrCancellation()
                                    return@awaitEachGesture
                                }
                                leftButtonHeld = true
                                latestOnLeftPressChanged(true)
                                try {
                                    waitForUpOrCancellation()
                                } finally {
                                    leftButtonHeld = false
                                    latestOnLeftPressChanged(false)
                                }
                            }
                        }
                        .semantics { contentDescription = leftDesc },
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = stringResource(R.string.session_tool_left_click),
                        color = if (leftActive) p.stageAccent else p.stageText,
                        style = MaterialTheme.typography.labelLarge.copy(fontWeight = FontWeight.SemiBold),
                        maxLines = 1,
                    )
                }

                Column(
                    modifier = Modifier
                        .width(48.dp)
                        .fillMaxHeight()
                        .clip(RoundedCornerShape(13.dp))
                        .background(if (scrollHoldDirection != 0) p.stageAccent.copy(alpha = 0.16f) else p.stageRaised)
                        .border(1.dp, if (scrollHoldDirection != 0) p.stageAccent else p.stageBorder, RoundedCornerShape(13.dp))
                        .pointerInput(Unit) {
                            awaitEachGesture {
                                val down = awaitFirstDown(requireUnconsumed = false)
                                val startY = down.position.y
                                val holdDir = if (startY < size.height / 2f) 1 else -1
                                var lastY = startY
                                var accumY = 0f
                                var dragged = false
                                var holdFired = false
                                val stepPx = 10.dp.toPx()
                                val holdJob = scrollScope.launch {
                                    delay(ScrollHoldPolicy.INITIAL_DELAY_MS)
                                    if (dragged) return@launch
                                    holdFired = true
                                    scrollHoldDirection = holdDir
                                    if (latestHaptic) haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    var tick = 0
                                    while (true) {
                                        latestOnScroll(ScrollHoldPolicy.repeatDelta(holdDir, tick))
                                        tick++
                                        delay(ScrollHoldPolicy.REPEAT_INTERVAL_MS)
                                    }
                                }
                                try {
                                    while (true) {
                                        val event = awaitPointerEvent()
                                        val change = event.changes.firstOrNull { it.id == down.id } ?: break
                                        if (!change.pressed) break
                                        val dy = change.position.y - lastY
                                        lastY = change.position.y
                                        if (abs(change.position.y - startY) > viewConfiguration.touchSlop) {
                                            dragged = true
                                            holdJob.cancel()
                                            scrollHoldDirection = 0
                                        }
                                        accumY += dy
                                        val step = TouchGestureMath.naturalWheelSteps(
                                            accumX = 0f,
                                            accumY = accumY,
                                            stepPx = stepPx,
                                            deltaPerStep = 60,
                                        )
                                        accumY = step.remainderY
                                        if (step.deltaY != 0) {
                                            dragged = true
                                            holdJob.cancel()
                                            scrollHoldDirection = 0
                                            latestOnScroll(step.deltaY)
                                        }
                                        change.consume()
                                    }
                                } finally {
                                    holdJob.cancel()
                                    scrollHoldDirection = 0
                                }
                                if (!dragged && !holdFired) {
                                    if (latestHaptic) haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    latestOnScroll(holdDir * ScrollHoldPolicy.TAP_DELTA)
                                }
                            }
                        }
                        .semantics { contentDescription = scrollDesc },
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.SpaceEvenly,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.KeyboardArrowUp,
                        contentDescription = null,
                        tint = if (scrollHoldDirection > 0) p.stageAccent else p.stageMuted,
                        modifier = Modifier.size(16.dp),
                    )
                    Spacer(
                        modifier = Modifier
                            .size(width = 16.dp, height = 2.dp)
                            .clip(CircleShape)
                            .background(p.stageBorder),
                    )
                    Icon(
                        imageVector = Icons.Outlined.KeyboardArrowDown,
                        contentDescription = null,
                        tint = if (scrollHoldDirection < 0) p.stageAccent else p.stageMuted,
                        modifier = Modifier.size(16.dp),
                    )
                }

                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .clip(RoundedCornerShape(13.dp))
                        .background(if (rightButtonHeld) p.stageAccent.copy(alpha = 0.22f) else p.stageRaised)
                        .border(1.dp, if (rightButtonHeld) p.stageAccent else p.stageBorder, RoundedCornerShape(13.dp))
                        .pointerInput(Unit) {
                            awaitEachGesture {
                                val down = awaitFirstDown(requireUnconsumed = false)
                                down.consume()
                                if (latestHaptic) haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                rightButtonHeld = true
                                latestOnRightDown()
                                try {
                                    waitForUpOrCancellation()
                                } finally {
                                    rightButtonHeld = false
                                    latestOnRightUp()
                                }
                            }
                        }
                        .semantics { contentDescription = rightDesc },
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = stringResource(R.string.session_tool_right_click),
                        color = if (rightButtonHeld) p.stageAccent else p.stageText,
                        style = MaterialTheme.typography.labelLarge.copy(fontWeight = FontWeight.SemiBold),
                        maxLines = 1,
                    )
                }
            }

            val trackpadShape = RoundedCornerShape(
                topStart = 12.dp,
                topEnd = 12.dp,
                bottomStart = 14.dp,
                bottomEnd = 14.dp,
            )
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(82.dp)
                    .clip(trackpadShape)
                    .background(if (trackpadActive) p.stageAccent.copy(alpha = 0.14f) else p.stageRaised)
                    .border(1.dp, if (trackpadActive) p.stageAccent else p.stageBorder, trackpadShape)
                    .pointerInput(Unit) {
                        awaitEachGesture {
                            val down = awaitFirstDown(requireUnconsumed = false)
                            down.consume()
                            trackpadActive = true
                            val startPos = down.position
                            var lastPos = startPos
                            var dragged = false
                            try {
                                while (true) {
                                    val event = awaitPointerEvent()
                                    val change = event.changes.firstOrNull { it.id == down.id } ?: break
                                    if (!change.pressed) break
                                    val dx = change.position.x - lastPos.x
                                    val dy = change.position.y - lastPos.y
                                    lastPos = change.position
                                    if (!dragged && hypot(change.position.x - startPos.x, change.position.y - startPos.y) > viewConfiguration.touchSlop) {
                                        dragged = true
                                    }
                                    if (dx != 0f || dy != 0f) {
                                        val delta = VirtualMouseMath.padTrackpadNormalizedDelta(
                                            dxPx = dx,
                                            dyPx = dy,
                                            padWidthPx = size.width.toFloat(),
                                            padHeightPx = size.height.toFloat(),
                                            sensitivity = latestSensitivity,
                                        )
                                        latestOnMovePointer(delta.dx, delta.dy)
                                    }
                                    change.consume()
                                }
                                if (!dragged) {
                                    if (latestHaptic) haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    if (latestLeftDragLocked) {
                                        latestOnToggleLeftDragLock()
                                    } else {
                                        latestOnTapLeftClick()
                                    }
                                }
                            } finally {
                                trackpadActive = false
                            }
                        }
                    }
                    .semantics { contentDescription = trackpadDesc },
                contentAlignment = Alignment.Center,
            ) {
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Spacer(
                        modifier = Modifier
                            .size(width = 30.dp, height = 3.dp)
                            .clip(CircleShape)
                            .background(if (trackpadActive) p.stageAccent else p.stageBorder),
                    )
                    Text(
                        text = stringResource(R.string.virtual_mouse_trackpad_hint),
                        color = if (trackpadActive) p.stageAccent else p.stageMuted,
                        style = MaterialTheme.typography.labelSmall,
                        maxLines = 1,
                    )
                }
            }
        }
    }
}
