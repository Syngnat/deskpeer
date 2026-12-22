package top.syngnat.deskpeer.ui.n4.screens

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.view.WindowManager
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardHide
import androidx.compose.material.icons.outlined.Remove
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import org.webrtc.RendererCommon
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.DisplayRefreshRatePolicy
import top.syngnat.deskpeer.core.session.DockAnchor
import top.syngnat.deskpeer.core.session.FloatingDockMath
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.core.session.SessionOrientation
import top.syngnat.deskpeer.ui.components.SessionViewportState
import top.syngnat.deskpeer.ui.components.TextureViewRenderer
import top.syngnat.deskpeer.ui.n4.motion.N4Motion
import top.syngnat.deskpeer.ui.n4.motion.N4MotionTokensGen
import top.syngnat.deskpeer.ui.n4.motion.rememberN4ReducedMotion
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import kotlin.math.roundToInt

@Composable
fun N4FloatingDock(
    stageSize: IntSize,
    anchor: DockAnchor,
    controlsVisible: Boolean,
    keyboardOpen: Boolean,
    keyboardAllowed: Boolean,
    dimmed: Boolean,
    onToggleControls: () -> Unit,
    onToggleKeyboard: () -> Unit,
    onAnchorChange: (Boolean, Float) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val reduced = rememberN4ReducedMotion()
    val density = LocalDensity.current
    val layoutDir = LocalLayoutDirection.current
    val insets = WindowInsets.safeDrawing
    val insetL = insets.getLeft(density, layoutDir).toFloat()
    val insetT = insets.getTop(density).toFloat()
    val insetR = insets.getRight(density, layoutDir).toFloat()
    val insetB = insets.getBottom(density).toFloat()
    val dockW = with(density) { 46.dp.toPx() }
    val dockH = with(density) { (if (keyboardAllowed) 94.dp else 48.dp).toPx() }
    val marginPx = with(density) { N4MotionTokensGen.DOCK_EDGE_MARGIN_DP.dp.toPx() }

    val targetOffset = FloatingDockMath.anchorToOffset(
        anchor = anchor,
        containerWidthPx = stageSize.width.toFloat(),
        containerHeightPx = stageSize.height.toFloat(),
        dockWidthPx = dockW,
        dockHeightPx = dockH,
        insetLeftPx = insetL,
        insetTopPx = insetT,
        insetRightPx = insetR,
        insetBottomPx = insetB,
        marginPx = marginPx,
    )
    var dragging by remember { mutableStateOf(false) }
    var dragX by remember(targetOffset.xPx) { mutableFloatStateOf(targetOffset.xPx) }
    var dragY by remember(targetOffset.yPx) { mutableFloatStateOf(targetOffset.yPx) }
    val animX by animateFloatAsState(if (dragging) dragX else targetOffset.xPx, N4Motion.dockSnapSpring(reduced), label = "n4_dock_x")
    val animY by animateFloatAsState(if (dragging) dragY else targetOffset.yPx, N4Motion.dockSnapSpring(reduced), label = "n4_dock_y")
    val alpha by animateFloatAsState(
        if (dimmed && !dragging) N4MotionTokensGen.DOCK_IDLE_ALPHA else N4MotionTokensGen.DOCK_ACTIVE_ALPHA,
        N4Motion.feedbackTween(reduced),
        label = "n4_dock_alpha",
    )

    val shape = RoundedCornerShape(N4TokensGen.RadiusPill)
    Column(
        modifier = Modifier
            .offset { IntOffset(animX.roundToInt(), animY.roundToInt()) }
            .alpha(alpha)
            .clip(shape)
            .background(n4.stageSurface.copy(alpha = 0.94f), shape)
            .border(1.dp, n4.stageBorder, shape)
            .pointerInput(stageSize, dockW, dockH, insetL, insetT, insetR, insetB) {
                detectDragGestures(
                    onDragStart = { dragging = true },
                    onDragEnd = {
                        dragging = false
                        val snapped = FloatingDockMath.snapToEdge(
                            xPx = dragX,
                            yPx = dragY,
                            containerWidthPx = stageSize.width.toFloat(),
                            containerHeightPx = stageSize.height.toFloat(),
                            dockWidthPx = dockW,
                            dockHeightPx = dockH,
                            insetLeftPx = insetL,
                            insetTopPx = insetT,
                            insetRightPx = insetR,
                            insetBottomPx = insetB,
                            marginPx = marginPx,
                        )
                        onAnchorChange(snapped.onRightEdge, snapped.yFraction)
                    },
                    onDragCancel = { dragging = false },
                    onDrag = { change, amount ->
                        change.consume()
                        val clamped = FloatingDockMath.clampOffset(
                            xPx = dragX + amount.x,
                            yPx = dragY + amount.y,
                            containerWidthPx = stageSize.width.toFloat(),
                            containerHeightPx = stageSize.height.toFloat(),
                            dockWidthPx = dockW,
                            dockHeightPx = dockH,
                            insetLeftPx = insetL,
                            insetTopPx = insetT,
                            insetRightPx = insetR,
                            insetBottomPx = insetB,
                            marginPx = marginPx,
                        )
                        dragX = clamped.xPx
                        dragY = clamped.yPx
                    },
                )
            }
            .padding(vertical = 6.dp, horizontal = 5.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Box(
            modifier = Modifier
                .size(36.dp)
                .clip(CircleShape)
                .background(if (controlsVisible) n4.stageAccent.copy(alpha = 0.2f) else n4.stageRaised, CircleShape)
                .clickable(onClick = onToggleControls),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                if (controlsVisible) Icons.Outlined.Close else Icons.Outlined.Tune,
                contentDescription = stringResource(R.string.session_dock_menu),
                tint = if (controlsVisible) n4.stageAccent else n4.stageText,
                modifier = Modifier.size(18.dp),
            )
        }
        if (keyboardAllowed) {
            Box(
                modifier = Modifier
                    .size(36.dp)
                    .clip(CircleShape)
                    .background(if (keyboardOpen) n4.stageAccent.copy(alpha = 0.2f) else n4.stageRaised, CircleShape)
                    .clickable(onClick = onToggleKeyboard),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    if (keyboardOpen) Icons.Outlined.KeyboardHide else Icons.Outlined.Keyboard,
                    contentDescription = stringResource(if (keyboardOpen) R.string.keyboard_inline_hide else R.string.session_dock_keyboard),
                    tint = if (keyboardOpen) n4.stageAccent else n4.stageText,
                    modifier = Modifier.size(18.dp),
                )
            }
        }
    }
}

@Composable
fun N4VideoSurface(
    engine: SessionEngine,
    viewport: SessionViewportState,
    targetFps: Int = 60,
) {
    val context = LocalContext.current
    val egl = engine.eglBaseContext ?: return
    val renderer = remember(engine) {
        TextureViewRenderer(context, useNativeZoomViewport = true).apply {
            init(
                egl,
                object : RendererCommon.RendererEvents {
                    override fun onFirstFrameRendered() = engine.onRendererFirstFrame()
                    override fun onFrameResolutionChanged(width: Int, height: Int, rotation: Int) =
                        engine.onRendererResolutionChanged(width, height, rotation)
                },
            )
        }
    }
    LaunchedEffect(renderer, targetFps) {
        renderer.setTargetFrameRate(targetFps)
    }
    DisposableEffect(engine, renderer, viewport) {
        viewport.attachRenderer(renderer)
        engine.attachRenderer(renderer)
        onDispose {
            viewport.attachRenderer(null)
            engine.releaseRenderer(renderer)
        }
    }
    Box(Modifier.fillMaxSize().clipToBounds()) {
        AndroidView(factory = { renderer }, modifier = Modifier.fillMaxSize())
    }
}

@Composable
fun N4ZoomPill(
    viewport: SessionViewportState,
    stageSize: IntSize,
    controlsVisible: Boolean,
    bottomPadding: Int,
    modifier: Modifier = Modifier,
) {
    val isZoomed by remember(viewport) { derivedStateOf { viewport.isZoomed } }
    if (!isZoomed && !controlsVisible) return
    val zoomTenths by remember(viewport) { derivedStateOf { viewport.zoomTenths } }
    val n4 = LocalN4Palette.current
    val label = "${zoomTenths / 10f}x"
    Row(
        modifier = modifier
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
            .padding(end = 14.dp, bottom = bottomPadding.dp)
            .clip(CircleShape)
            .background(n4.stageSurface.copy(alpha = 0.94f), CircleShape)
            .border(1.dp, n4.stageBorder, CircleShape)
            .padding(horizontal = 4.dp, vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier.size(32.dp).clip(CircleShape).clickable {
                viewport.stepZoom(viewport.zoomScale - 0.5f, stageSize.width.toFloat(), stageSize.height.toFloat())
            },
            contentAlignment = Alignment.Center,
        ) {
            Icon(Icons.Outlined.Remove, contentDescription = stringResource(R.string.accessibility_zoom_out), tint = n4.stageText, modifier = Modifier.size(16.dp))
        }
        Text(
            text = label,
            color = if (isZoomed) n4.stageAccent else n4.stageText,
            fontSize = N4TokensGen.TextXs,
            fontWeight = FontWeight.SemiBold,
            modifier = Modifier
                .clip(CircleShape)
                .clickable {
                    viewport.stepZoom(if (viewport.isZoomed) 1f else 2f, stageSize.width.toFloat(), stageSize.height.toFloat())
                }
                .padding(horizontal = 8.dp, vertical = 5.dp),
        )
        Box(
            modifier = Modifier.size(32.dp).clip(CircleShape).clickable {
                viewport.stepZoom(viewport.zoomScale + 0.5f, stageSize.width.toFloat(), stageSize.height.toFloat())
            },
            contentAlignment = Alignment.Center,
        ) {
            Icon(Icons.Outlined.Add, contentDescription = stringResource(R.string.accessibility_zoom_in), tint = n4.stageText, modifier = Modifier.size(16.dp))
        }
    }
}

internal tailrec fun Context.findN4Activity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findN4Activity()
    else -> null
}

@Composable
internal fun N4SessionSystemChromeEffect(
    activity: Activity?,
    orientation: SessionOrientation,
    nonVideoMode: Boolean,
    connectedVideo: Boolean,
    targetFps: Int,
) {
    DisposableEffect(activity, nonVideoMode) {
        if (activity == null) return@DisposableEffect onDispose { }
        val orig = activity.requestedOrientation
        val savedRefresh = DisplayRefreshRatePolicy.captureWindowState(activity)
        activity.window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        val ctrl = if (nonVideoMode) null else WindowCompat.getInsetsController(activity.window, activity.window.decorView)
        ctrl?.hide(WindowInsetsCompat.Type.systemBars())
        ctrl?.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        onDispose {
            activity.requestedOrientation = orig
            activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            DisplayRefreshRatePolicy.restoreWindowState(activity, savedRefresh)
            ctrl?.show(WindowInsetsCompat.Type.systemBars())
        }
    }
    LaunchedEffect(activity, connectedVideo, targetFps) {
        if (activity != null && connectedVideo) {
            DisplayRefreshRatePolicy.applyForVideoSession(activity, targetFps)
        }
    }
    LaunchedEffect(activity, orientation, nonVideoMode) {
        if (!nonVideoMode) activity?.requestedOrientation = orientation.toAndroidRequestedOrientation()
    }
}

@Composable
internal fun N4SessionHintPill(modifier: Modifier = Modifier) {
    val n4 = LocalN4Palette.current
    Text(
        text = stringResource(R.string.session_controls_hint),
        color = n4.stageText,
        fontSize = N4TokensGen.TextXs,
        modifier = modifier
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
            .padding(top = 14.dp, start = 16.dp, end = 16.dp)
            .clip(CircleShape)
            .background(n4.stageSurface.copy(alpha = 0.88f))
            .border(1.dp, n4.stageBorder, CircleShape)
            .padding(horizontal = 14.dp, vertical = 7.dp),
    )
}
