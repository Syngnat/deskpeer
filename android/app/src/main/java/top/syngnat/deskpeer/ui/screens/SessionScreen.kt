package top.syngnat.deskpeer.ui.screens

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.view.WindowManager
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.spring
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.FolderCopy
import androidx.compose.material.icons.outlined.GridView
import androidx.compose.material.icons.automirrored.outlined.HelpOutline
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.KeyboardArrowUp
import androidx.compose.material.icons.outlined.Monitor
import androidx.compose.material.icons.outlined.Mouse
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Remove
import androidx.compose.material.icons.outlined.ScreenRotation
import androidx.compose.material.icons.outlined.TouchApp
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.delay
import org.webrtc.RendererCommon
import top.syngnat.deskpeer.AppViewModel
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.DockAnchor
import top.syngnat.deskpeer.core.session.DockOffset
import top.syngnat.deskpeer.core.session.FloatingDockMath
import top.syngnat.deskpeer.core.session.InputMappings
import top.syngnat.deskpeer.core.session.PointerControlMode
import top.syngnat.deskpeer.core.session.RemoteViewport
import top.syngnat.deskpeer.core.session.SessionChromeState
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.core.session.SessionOrientation
import top.syngnat.deskpeer.core.session.SessionPhase
import top.syngnat.deskpeer.core.session.TouchGestureMath
import top.syngnat.deskpeer.core.session.VideoCodec
import top.syngnat.deskpeer.core.session.VirtualMouseMath
import kotlin.math.roundToInt
import top.syngnat.deskpeer.ui.components.PrimaryActionButton
import top.syngnat.deskpeer.ui.components.RemoteGestureLayer
import top.syngnat.deskpeer.ui.components.SecondaryActionButton
import top.syngnat.deskpeer.ui.components.TextureViewRenderer
import top.syngnat.deskpeer.ui.components.VirtualMouseButtonPad
import top.syngnat.deskpeer.ui.components.VirtualMouseCursor
import top.syngnat.deskpeer.ui.n4.screens.N4AgentSessionScreen
import top.syngnat.deskpeer.ui.theme.StageBlack
import top.syngnat.deskpeer.ui.theme.StageAccent
import top.syngnat.deskpeer.ui.theme.StageBorder
import top.syngnat.deskpeer.ui.theme.StageDanger
import top.syngnat.deskpeer.ui.theme.StageMuted
import top.syngnat.deskpeer.ui.theme.StageRaised
import top.syngnat.deskpeer.ui.theme.StageSurface
import top.syngnat.deskpeer.ui.theme.StageText

@Composable
fun SessionScreen(
    viewModel: AppViewModel,
    onExit: () -> Unit,
) {
    val chromeState by viewModel.sessionChromeState.collectAsStateWithLifecycle()
    val appUiState by viewModel.uiState.collectAsStateWithLifecycle()
    val state = chromeState ?: return

    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val engine = viewModel.sessionController()
    if (state.agentMode && engine != null && state.phase == SessionPhase.CONNECTED) {
        N4AgentSessionScreen(viewModel = viewModel, engine = engine, onExit = onExit)
        return
    }
    if ((state.headlessMode || state.shellMode) && engine != null && state.phase == SessionPhase.CONNECTED) {
        TerminalSessionView(viewModel = viewModel, engine = engine, onExit = onExit)
        return
    }
    if (state.filesMode && engine != null && state.phase == SessionPhase.CONNECTED) {
        FileManagerScreen(engine = engine, isOverlay = false, onCloseOrExit = onExit)
        return
    }
    val activity = remember(context) { context.findActivity() }
    var controlsVisible by rememberSaveable { mutableStateOf(false) }
    var pointerMode by rememberSaveable { mutableStateOf(PointerControlMode.DEFAULT) }
    var showMouseButtons by rememberSaveable { mutableStateOf(true) }
    var leftDragLocked by remember { mutableStateOf(false) }
    var leftPadHeld by remember { mutableStateOf(false) }
    var sessionOrientation by rememberSaveable { mutableStateOf(SessionOrientation.DEFAULT) }
    var showInlineKeyboard by rememberSaveable { mutableStateOf(false) }
    var showFileManager by rememberSaveable { mutableStateOf(false) }
    var showMonitors by rememberSaveable { mutableStateOf(false) }
    var showQuality by rememberSaveable { mutableStateOf(false) }
    var showGestures by rememberSaveable { mutableStateOf(false) }
    var showGripHint by rememberSaveable { mutableStateOf(true) }
    var dockOnRight by rememberSaveable { mutableStateOf(true) }
    var dockYFraction by rememberSaveable { mutableFloatStateOf(0.42f) }
    var dockIdle by remember { mutableStateOf(false) }
    var dockTouchSeq by remember { mutableIntStateOf(0) }
    var zoomScale by remember { mutableFloatStateOf(1f) }
    var panOffset by remember { mutableStateOf(Offset.Zero) }
    var virtualCursor by remember { mutableStateOf(Offset(0.5f, 0.5f)) }
    var stageSize by remember { mutableStateOf(IntSize.Zero) }

    BackHandler {
        when {
            showFileManager -> showFileManager = false
            showInlineKeyboard -> showInlineKeyboard = false
            showMonitors -> showMonitors = false
            showQuality -> showQuality = false
            showGestures -> showGestures = false
            controlsVisible -> controlsVisible = false
            else -> onExit()
        }
    }

    DisposableEffect(lifecycleOwner, engine) {
        if (engine == null) return@DisposableEffect onDispose { }
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_PAUSE -> engine.onHostPause()
                Lifecycle.Event.ON_RESUME -> engine.onHostResume()
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    val nonVideoMode = state.agentMode || state.shellMode || state.filesMode
    DisposableEffect(activity, nonVideoMode) {
        if (activity == null) return@DisposableEffect onDispose { }
        val originalOrientation = activity.requestedOrientation
        activity.window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        val controller = if (nonVideoMode) null else WindowCompat.getInsetsController(activity.window, activity.window.decorView)
        controller?.hide(WindowInsetsCompat.Type.systemBars())
        controller?.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        onDispose {
            activity.requestedOrientation = originalOrientation
            activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            controller?.show(WindowInsetsCompat.Type.systemBars())
        }
    }

    LaunchedEffect(activity, sessionOrientation, nonVideoMode) {
        if (!nonVideoMode) {
            activity?.requestedOrientation = sessionOrientation.toAndroidRequestedOrientation()
        }
    }

    LaunchedEffect(pointerMode, showMouseButtons, showInlineKeyboard, state.permissions.mouse, state.phase) {
        val padAvailable = state.phase == SessionPhase.CONNECTED &&
            pointerMode.isVirtualMouse &&
            showMouseButtons &&
            state.permissions.mouse &&
            !showInlineKeyboard
        if (!padAvailable) {
            if (leftDragLocked || leftPadHeld) {
                engine?.mouseUp("left")
            }
            leftDragLocked = false
            leftPadHeld = false
        }
    }

    DisposableEffect(engine) {
        onDispose {
            if (leftDragLocked || leftPadHeld) {
                engine?.mouseUp("left")
            }
        }
    }

    LaunchedEffect(stageSize) {
        if (stageSize.width > 0 && stageSize.height > 0 && zoomScale > TouchGestureMath.ZOOM_SNAP_THRESHOLD) {
            val (clampedX, clampedY) = TouchGestureMath.clampViewportPan(
                zoom = zoomScale,
                panX = panOffset.x,
                panY = panOffset.y,
                viewWidth = stageSize.width.toFloat(),
                viewHeight = stageSize.height.toFloat(),
            )
            panOffset = Offset(clampedX, clampedY)
        }
    }

    LaunchedEffect(controlsVisible, showInlineKeyboard, dockTouchSeq) {
        if (controlsVisible || showInlineKeyboard) {
            showGripHint = false
            dockIdle = false
        } else {
            dockIdle = false
            delay(4_000)
            dockIdle = true
        }
    }
    LaunchedEffect(Unit) {
        delay(5_500)
        showGripHint = false
    }

    val monitor = state.monitors.firstOrNull { it.id == state.selectedMonitor }
    val remoteWidth = state.frameWidth ?: monitor?.width ?: 1920
    val remoteHeight = state.frameHeight ?: monitor?.height ?: 1080
    val waitingForVideo = !state.videoFrameSeen
    val waitingText = stringResource(R.string.session_no_video_hint)

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(StageBlack)
            .onSizeChanged { stageSize = it },
    ) {
        if (engine != null && state.phase == SessionPhase.CONNECTED) {
            VideoStage(
                engine = engine,
                remoteWidth = remoteWidth,
                remoteHeight = remoteHeight,
                zoomScale = zoomScale,
                panOffset = panOffset,
            )
            RemoteGestureLayer(
                engine = engine,
                trackpad = pointerMode.isVirtualMouse,
                remoteWidth = remoteWidth,
                remoteHeight = remoteHeight,
                sensitivity = appUiState.trackpadSensitivity,
                hapticEnabled = appUiState.hapticFeedback,
                zoomScale = zoomScale,
                panOffset = panOffset,
                onTransformChange = { nextScale, nextPan ->
                    zoomScale = nextScale
                    panOffset = nextPan
                },
                onCursorChange = { nx, ny ->
                    virtualCursor = Offset(nx, ny)
                },
                leftDragLocked = leftDragLocked,
                onReleaseDragLock = {
                    if (leftDragLocked) {
                        leftDragLocked = false
                        engine.mouseUp("left")
                    }
                },
                onToggleControls = {
                    controlsVisible = !controlsVisible
                    if (controlsVisible) showInlineKeyboard = false
                    showGripHint = false
                    dockTouchSeq++
                },
                onOpenKeyboard = {
                    if (state.permissions.keyboard) {
                        controlsVisible = false
                        showInlineKeyboard = true
                        showGripHint = false
                        dockTouchSeq++
                    }
                },
                modifier = Modifier.fillMaxSize(),
            )
            if (pointerMode.isVirtualMouse && stageSize.width > 0 && stageSize.height > 0) {
                val cursorPoint = VirtualMouseMath.cursorScreenPosition(
                    normalizedX = virtualCursor.x,
                    normalizedY = virtualCursor.y,
                    viewWidthPx = stageSize.width.toFloat(),
                    viewHeightPx = stageSize.height.toFloat(),
                    remoteWidth = remoteWidth,
                    remoteHeight = remoteHeight,
                    zoomScale = zoomScale,
                    panXPx = panOffset.x,
                    panYPx = panOffset.y,
                )
                if (cursorPoint != null) {
                    VirtualMouseCursor(
                        screenX = cursorPoint.xPx,
                        screenY = cursorPoint.yPx,
                        leftPressed = leftPadHeld || leftDragLocked,
                    )
                }
            }
            if (
                pointerMode.isVirtualMouse &&
                showMouseButtons &&
                state.permissions.mouse &&
                !showInlineKeyboard &&
                stageSize.width > 0 &&
                stageSize.height > 0
            ) {
                VirtualMouseButtonPad(
                    stageSize = stageSize,
                    controlsVisible = controlsVisible,
                    leftDragLocked = leftDragLocked,
                    hapticEnabled = appUiState.hapticFeedback,
                    onLeftPressChanged = { pressed ->
                        leftPadHeld = pressed
                        if (pressed) {
                            engine.mouseDown("left")
                        } else {
                            engine.mouseUp("left")
                        }
                    },
                    onToggleLeftDragLock = {
                        val nextLocked = !leftDragLocked
                        leftDragLocked = nextLocked
                        if (nextLocked) {
                            engine.mouseDown("left")
                        } else {
                            engine.mouseUp("left")
                        }
                    },
                    onRightDown = { engine.mouseDown("right") },
                    onRightUp = { engine.mouseUp("right") },
                    onScroll = { delta -> engine.wheel(delta) },
                )
            }
            if (zoomScale > TouchGestureMath.ZOOM_SNAP_THRESHOLD || controlsVisible) {
                val zoomInDescription = stringResource(R.string.accessibility_zoom_in)
                val zoomOutDescription = stringResource(R.string.accessibility_zoom_out)
                val resetZoomDescription = stringResource(R.string.accessibility_reset_zoom)
                val zoomText = "${(zoomScale * 10f).roundToInt() / 10f}x"
                fun applyStepZoom(targetZoom: Float) {
                    val clampedZoom = targetZoom.coerceIn(TouchGestureMath.MIN_ZOOM, TouchGestureMath.MAX_ZOOM)
                    if (clampedZoom <= TouchGestureMath.ZOOM_SNAP_THRESHOLD) {
                        zoomScale = TouchGestureMath.MIN_ZOOM
                        panOffset = Offset.Zero
                    } else {
                        val (cx, cy) = TouchGestureMath.clampViewportPan(
                            zoom = clampedZoom,
                            panX = panOffset.x * (clampedZoom / zoomScale.coerceAtLeast(1f)),
                            panY = panOffset.y * (clampedZoom / zoomScale.coerceAtLeast(1f)),
                            viewWidth = stageSize.width.toFloat(),
                            viewHeight = stageSize.height.toFloat(),
                        )
                        zoomScale = clampedZoom
                        panOffset = Offset(cx, cy)
                    }
                }
                Row(
                    modifier = Modifier
                        .align(Alignment.BottomEnd)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
                        .padding(end = 14.dp, bottom = if (controlsVisible) 132.dp else 18.dp)
                        .clip(CircleShape)
                        .background(StageSurface.copy(alpha = 0.92f))
                        .border(1.dp, StageBorder, CircleShape)
                        .padding(horizontal = 4.dp, vertical = 3.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(
                        modifier = Modifier
                            .size(34.dp)
                            .clip(CircleShape)
                            .clickable(enabled = zoomScale > TouchGestureMath.ZOOM_SNAP_THRESHOLD) {
                                applyStepZoom(zoomScale - 0.5f)
                            }
                            .semantics { contentDescription = zoomOutDescription },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            Icons.Outlined.Remove,
                            contentDescription = null,
                            tint = if (zoomScale > TouchGestureMath.ZOOM_SNAP_THRESHOLD) StageText else StageMuted.copy(alpha = 0.45f),
                            modifier = Modifier.size(16.dp),
                        )
                    }
                    Box(
                        modifier = Modifier
                            .clip(CircleShape)
                            .clickable {
                                if (zoomScale > TouchGestureMath.ZOOM_SNAP_THRESHOLD) {
                                    applyStepZoom(1f)
                                } else {
                                    applyStepZoom(2f)
                                }
                            }
                            .semantics { contentDescription = resetZoomDescription }
                            .padding(horizontal = 8.dp, vertical = 6.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = zoomText,
                            color = if (zoomScale > TouchGestureMath.ZOOM_SNAP_THRESHOLD) StageAccent else StageText,
                            style = MaterialTheme.typography.labelMedium,
                        )
                    }
                    Box(
                        modifier = Modifier
                            .size(34.dp)
                            .clip(CircleShape)
                            .clickable(enabled = zoomScale < TouchGestureMath.MAX_ZOOM - 0.05f) {
                                applyStepZoom(zoomScale + 0.5f)
                            }
                            .semantics { contentDescription = zoomInDescription },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            Icons.Outlined.Add,
                            contentDescription = null,
                            tint = if (zoomScale < TouchGestureMath.MAX_ZOOM - 0.05f) StageText else StageMuted.copy(alpha = 0.45f),
                            modifier = Modifier.size(16.dp),
                        )
                    }
                }
            }
        }

        if (state.phase == SessionPhase.CONNECTED) {
            if (!showInlineKeyboard && stageSize.width > 0 && stageSize.height > 0) {
                SessionFloatingDock(
                    stageSize = stageSize,
                    anchor = DockAnchor(onRightEdge = dockOnRight, yFraction = dockYFraction),
                    controlsVisible = controlsVisible,
                    keyboardAllowed = state.permissions.keyboard,
                    dimmed = dockIdle && !controlsVisible,
                    onToggleControls = {
                        controlsVisible = !controlsVisible
                        showGripHint = false
                        dockTouchSeq++
                    },
                    onOpenKeyboard = {
                        controlsVisible = false
                        showInlineKeyboard = true
                        showGripHint = false
                        dockTouchSeq++
                    },
                    onAnchorChange = { onRight, yFrac ->
                        dockOnRight = onRight
                        dockYFraction = yFrac
                        dockTouchSeq++
                    },
                    onInteraction = { dockTouchSeq++ },
                )
            }
            if (showGripHint && !controlsVisible && !showInlineKeyboard) {
                Text(
                    stringResource(R.string.session_controls_hint),
                    color = StageText.copy(alpha = 0.9f),
                    style = MaterialTheme.typography.labelMedium,
                    modifier = Modifier
                        .align(Alignment.TopCenter)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                        .padding(top = 18.dp, start = 16.dp, end = 16.dp)
                        .clip(CircleShape)
                        .background(StageBlack.copy(alpha = 0.72f))
                        .border(1.dp, StageBorder, CircleShape)
                        .padding(horizontal = 14.dp, vertical = 7.dp),
                )
            }

            if (!controlsVisible && !state.warning.isNullOrBlank()) {
                val warningShape = RoundedCornerShape(16.dp)
                Row(
                    modifier = Modifier
                        .align(Alignment.TopCenter)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                        .padding(top = 42.dp, start = 16.dp, end = 16.dp)
                        .widthIn(max = 520.dp)
                        .clip(warningShape)
                        .background(StageSurface.copy(alpha = 0.94f))
                        .border(1.dp, StageAccent.copy(alpha = 0.55f), warningShape)
                        .clickable { viewModel.consumeSessionWarning() }
                        .padding(horizontal = 14.dp, vertical = 9.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(
                        Icons.Outlined.ErrorOutline,
                        contentDescription = null,
                        tint = StageAccent,
                        modifier = Modifier.size(16.dp),
                    )
                    Spacer(Modifier.width(8.dp))
                    Text(
                        text = state.warning,
                        color = StageText,
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            AnimatedVisibility(
                visible = controlsVisible,
                enter = fadeIn() + slideInVertically { -it / 2 },
                exit = fadeOut() + slideOutVertically { -it / 2 },
                modifier = Modifier.align(Alignment.TopCenter),
            ) {
                SessionTopHud(viewModel = viewModel, onDisconnect = onExit)
            }

            AnimatedVisibility(
                visible = controlsVisible,
                enter = fadeIn() + slideInVertically { it / 2 },
                exit = fadeOut() + slideOutVertically { it / 2 },
                modifier = Modifier.align(Alignment.BottomCenter),
            ) {
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    if (engine != null && state.permissions.keyboard) {
                        Row(
                            modifier = Modifier
                                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal))
                                .padding(horizontal = 14.dp, vertical = 2.dp)
                                .horizontalScroll(rememberScrollState()),
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            InputMappings.quickStrip(engine.targetPlatform).forEach { shortcut ->
                                ShortcutKeyPill(shortcut.label) { engine.sendShortcut(shortcut.modifiers, shortcut.key) }
                            }
                        }
                    }
                    SessionToolRail(
                        state = state,
                        pointerMode = pointerMode,
                        orientation = sessionOrientation,
                        onTogglePointerMode = { pointerMode = pointerMode.toggled() },
                        onToggleOrientation = {
                            sessionOrientation = sessionOrientation.toggled()
                            dockTouchSeq++
                        },
                        onShowAllWindows = { engine?.triggerSystemAction(InputMappings.SYSTEM_ACTION_SHOW_ALL_WINDOWS) },
                        onShowDesktop = { engine?.triggerSystemAction(InputMappings.SYSTEM_ACTION_SHOW_DESKTOP) },
                        onLeftClick = { engine?.clickLast("left") },
                        onRightClick = { engine?.clickLast("right") },
                        onScrollUp = { engine?.wheel(120) },
                        onScrollDown = { engine?.wheel(-120) },
                        onKeyboard = {
                            controlsVisible = false
                            showInlineKeyboard = true
                        },
                        onFiles = {
                            controlsVisible = false
                            showInlineKeyboard = false
                            showFileManager = true
                        },
                        onMonitor = { showMonitors = true },
                        onQuality = { showQuality = true },
                        onGestures = { showGestures = true },
                        onDisconnect = onExit,
                    )
                }
            }

            if (showInlineKeyboard && engine != null) {
                InlineKeyboardBar(
                    engine = engine,
                    onDismiss = { showInlineKeyboard = false },
                    modifier = Modifier.align(Alignment.BottomCenter),
                )
            }

            if (waitingForVideo) {
                Row(
                    modifier = Modifier
                        .align(Alignment.Center)
                        .clip(CircleShape)
                        .background(StageBlack.copy(alpha = 0.68f))
                        .padding(horizontal = 14.dp, vertical = 9.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    CircularProgressIndicator(Modifier.size(16.dp), color = StageAccent, strokeWidth = 2.dp)
                    Spacer(Modifier.width(9.dp))
                    Text(waitingText, color = StageMuted, style = MaterialTheme.typography.bodyMedium)
                }
            }
        } else {
            SessionConnectionStage(state = state)
            if (state.phase == SessionPhase.ERROR || state.phase == SessionPhase.ENDED) {
                SessionTerminalOverlay(
                    state = state,
                    onRetryWithTurn = { viewModel.retrySessionWithTurn() },
                    onExit = onExit,
                )
            }
        }
        if (showFileManager && engine != null && state.phase == SessionPhase.CONNECTED) {
            FileManagerScreen(
                engine = engine,
                isOverlay = true,
                onCloseOrExit = { showFileManager = false },
            )
        }
    }

    if (showMonitors) {
        MonitorSheet(
            monitors = state.monitors,
            selectedMonitor = state.selectedMonitor,
            onSelected = { engine?.selectMonitor(it); showMonitors = false },
            onDismiss = { showMonitors = false },
        )
    }
    if (showQuality && engine != null) {
        val liveState by engine.state.collectAsStateWithLifecycle()
        LaunchedEffect(Unit) { viewModel.refreshTurnNodes(force = false) }
        QualitySheet(
            quality = liveState.quality,
            availableCodecs = liveState.negotiatedVideoCodecs,
            activeCodec = liveState.videoCodec,
            activeEncoderSpeed = liveState.activeEncoderSpeed,
            fps = liveState.fps,
            frameWidth = liveState.frameWidth,
            frameHeight = liveState.frameHeight,
            decoderImplementation = liveState.decoderImplementation,
            framesReceived = liveState.framesReceived,
            framesDecoded = liveState.framesDecoded,
            framesDropped = liveState.framesDropped,
            pathLabel = liveState.pathLabel,
            rttMs = liveState.rttMs,
            preferredTurnNode = appUiState.preferredTurnNode,
            turnNodes = appUiState.turnNodes,
            turnProbes = appUiState.turnProbes,
            turnProbeBusy = appUiState.turnProbeBusy,
            activeTurnHost = liveState.activeTurnHost.ifEmpty { appUiState.activeTurnHost },
            activeTurnMaxKbps = liveState.activeTurnMaxKbps,
            relayBitrateCapMbps = liveState.relayBitrateCapMbps,
            isForceTurn = engine.isForceTurn,
            onFps = { engine.setQuality(fps = it) },
            onResolution = { engine.setQuality(resolution = it) },
            onCodec = { codec ->
                engine.setQuality(codec = codec)
                viewModel.updateAccountPreferences(
                    viewModel.uiState.value.accountPreferences.copy(defaultCodec = codec.wireValue),
                )
            },
            onEncoderSpeed = { speed -> viewModel.setEncoderSpeed(speed) },
            onBitrateMbps = { mbps -> viewModel.setSessionBitrateCapMbps(mbps) },
            onSelectTurnNode = { host ->
                showQuality = false
                viewModel.selectTurnNode(host, reconnectActiveSession = true)
            },
            onRefreshTurnNodes = { viewModel.refreshTurnNodes(force = true) },
            onDismiss = { showQuality = false },
        )
    }
    if (showGestures) {
        GestureGuideSheet(
            pointerMode = pointerMode,
            showMouseButtons = showMouseButtons,
            onPointerModeChange = { pointerMode = it },
            onShowMouseButtonsChange = { showMouseButtons = it },
            onDismiss = { showGestures = false },
        )
    }
}

@Composable
private fun VideoStage(
    engine: SessionEngine,
    remoteWidth: Int,
    remoteHeight: Int,
    zoomScale: Float,
    panOffset: Offset,
) {
    val context = LocalContext.current
    val eglBaseContext = engine.eglBaseContext ?: return
    val renderer = remember(engine) {
        TextureViewRenderer(context).apply {
            init(
                eglBaseContext,
                object : RendererCommon.RendererEvents {
                    override fun onFirstFrameRendered() = engine.onRendererFirstFrame()
                    override fun onFrameResolutionChanged(width: Int, height: Int, rotation: Int) =
                        engine.onRendererResolutionChanged(width, height, rotation)
                },
            )
        }
    }
    DisposableEffect(engine, renderer) {
        engine.attachRenderer(renderer)
        onDispose {
            engine.releaseRenderer(renderer)
        }
    }
    Box(
        modifier = Modifier.fillMaxSize().clipToBounds(),
    ) {
        BoxWithConstraints(
            modifier = Modifier
                .fillMaxSize()
                .graphicsLayer {
                    scaleX = zoomScale
                    scaleY = zoomScale
                    translationX = panOffset.x
                    translationY = panOffset.y
                },
            contentAlignment = Alignment.Center,
        ) {
            val aspect = if (remoteWidth > 0 && remoteHeight > 0) {
                remoteWidth.toFloat() / remoteHeight.toFloat()
            } else {
                16f / 9f
            }
            val containerAspect = if (maxHeight.value > 0f) maxWidth.value / maxHeight.value else aspect
            val viewModifier = if (containerAspect > aspect) {
                Modifier.fillMaxHeight().aspectRatio(aspect)
            } else {
                Modifier.fillMaxWidth().aspectRatio(aspect)
            }
            AndroidView(factory = { renderer }, modifier = viewModifier)
        }
    }
}
@Composable
private fun SessionFloatingDock(
    stageSize: IntSize,
    anchor: DockAnchor,
    controlsVisible: Boolean,
    keyboardAllowed: Boolean,
    dimmed: Boolean,
    onToggleControls: () -> Unit,
    onOpenKeyboard: () -> Unit,
    onAnchorChange: (Boolean, Float) -> Unit,
    onInteraction: () -> Unit,
) {
    val density = LocalDensity.current
    val layoutDirection = LocalLayoutDirection.current
    val safeDrawing = WindowInsets.safeDrawing
    val insetLeftPx = safeDrawing.getLeft(density, layoutDirection).toFloat()
    val insetRightPx = safeDrawing.getRight(density, layoutDirection).toFloat()
    val insetTopPx = safeDrawing.getTop(density).toFloat()
    val insetBottomPx = safeDrawing.getBottom(density).toFloat()
    val marginPx = with(density) { 12.dp.toPx() }
    val defaultDockWidthPx = with(density) { 50.dp.toPx() }
    val defaultDockHeightPx = with(density) { (if (keyboardAllowed) 108.dp else 62.dp).toPx() }

    var dockSize by remember { mutableStateOf(IntSize.Zero) }
    var dragOffset by remember { mutableStateOf<DockOffset?>(null) }
    val dockWidthPx = if (dockSize.width > 0) dockSize.width.toFloat() else defaultDockWidthPx
    val dockHeightPx = if (dockSize.height > 0) dockSize.height.toFloat() else defaultDockHeightPx
    val containerW = stageSize.width.toFloat()
    val containerH = stageSize.height.toFloat()

    val snappedTarget = FloatingDockMath.anchorToOffset(
        anchor = anchor,
        containerWidthPx = containerW,
        containerHeightPx = containerH,
        dockWidthPx = dockWidthPx,
        dockHeightPx = dockHeightPx,
        insetLeftPx = insetLeftPx,
        insetTopPx = insetTopPx,
        insetRightPx = insetRightPx,
        insetBottomPx = insetBottomPx,
        marginPx = marginPx,
    )
    val isDragging = dragOffset != null
    val animX by animateFloatAsState(
        targetValue = (dragOffset ?: snappedTarget).xPx,
        animationSpec = if (isDragging) snap() else spring(),
        label = "floatingDockX",
    )
    val animY by animateFloatAsState(
        targetValue = (dragOffset ?: snappedTarget).yPx,
        animationSpec = if (isDragging) snap() else spring(),
        label = "floatingDockY",
    )
    val dockAlpha by animateFloatAsState(
        targetValue = if (dimmed && !isDragging) 0.78f else 1f,
        label = "floatingDockAlpha",
    )

    val latestContainerW by rememberUpdatedState(containerW)
    val latestContainerH by rememberUpdatedState(containerH)
    val latestDockW by rememberUpdatedState(dockWidthPx)
    val latestDockH by rememberUpdatedState(dockHeightPx)
    val latestInsetL by rememberUpdatedState(insetLeftPx)
    val latestInsetT by rememberUpdatedState(insetTopPx)
    val latestInsetR by rememberUpdatedState(insetRightPx)
    val latestInsetB by rememberUpdatedState(insetBottomPx)
    val latestSnappedTarget by rememberUpdatedState(snappedTarget)
    val latestOnAnchorChange by rememberUpdatedState(onAnchorChange)
    val latestOnInteraction by rememberUpdatedState(onInteraction)

    val menuDesc = stringResource(if (controlsVisible) R.string.session_dock_collapse else R.string.session_dock_menu)
    val keyboardDesc = stringResource(R.string.session_dock_keyboard)

    Surface(
        modifier = Modifier
            .offset { IntOffset(animX.roundToInt(), animY.roundToInt()) }
            .onSizeChanged { dockSize = it }
            .graphicsLayer { alpha = dockAlpha }
            .pointerInput(Unit) {
                detectDragGestures(
                    onDragStart = {
                        latestOnInteraction()
                        dragOffset = latestSnappedTarget
                    },
                    onDrag = { change, dragAmount ->
                        change.consume()
                        val current = dragOffset ?: latestSnappedTarget
                        dragOffset = FloatingDockMath.clampOffset(
                            xPx = current.xPx + dragAmount.x,
                            yPx = current.yPx + dragAmount.y,
                            containerWidthPx = latestContainerW,
                            containerHeightPx = latestContainerH,
                            dockWidthPx = latestDockW,
                            dockHeightPx = latestDockH,
                            insetLeftPx = latestInsetL,
                            insetTopPx = latestInsetT,
                            insetRightPx = latestInsetR,
                            insetBottomPx = latestInsetB,
                            marginPx = marginPx,
                        )
                    },
                    onDragEnd = {
                        val finalOffset = dragOffset ?: latestSnappedTarget
                        val snapped = FloatingDockMath.snapToEdge(
                            xPx = finalOffset.xPx,
                            yPx = finalOffset.yPx,
                            containerWidthPx = latestContainerW,
                            containerHeightPx = latestContainerH,
                            dockWidthPx = latestDockW,
                            dockHeightPx = latestDockH,
                            insetLeftPx = latestInsetL,
                            insetTopPx = latestInsetT,
                            insetRightPx = latestInsetR,
                            insetBottomPx = latestInsetB,
                            marginPx = marginPx,
                        )
                        dragOffset = null
                        latestOnAnchorChange(snapped.onRightEdge, snapped.yFraction)
                    },
                    onDragCancel = {
                        dragOffset = null
                        latestOnInteraction()
                    },
                )
            },
        shape = RoundedCornerShape(26.dp),
        color = StageSurface.copy(alpha = 0.92f),
        shadowElevation = 8.dp,
    ) {
        Column(
            modifier = Modifier
                .border(1.5.dp, if (controlsVisible) StageAccent else StageAccent.copy(alpha = 0.72f), RoundedCornerShape(26.dp))
                .padding(horizontal = 3.dp, vertical = 5.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Box(
                Modifier
                    .padding(bottom = 3.dp)
                    .size(width = 16.dp, height = 3.dp)
                    .clip(CircleShape)
                    .background(StageMuted.copy(alpha = 0.65f)),
            )
            Box(
                modifier = Modifier
                    .size(44.dp)
                    .clip(CircleShape)
                    .background(if (controlsVisible) StageAccent.copy(alpha = 0.16f) else Color.Transparent)
                    .clickable(role = Role.Button, onClick = onToggleControls)
                    .semantics { contentDescription = menuDesc },
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = if (controlsVisible) Icons.Outlined.Close else Icons.Outlined.Tune,
                    contentDescription = null,
                    tint = StageAccent,
                    modifier = Modifier.size(21.dp),
                )
            }
            if (keyboardAllowed) {
                HorizontalDivider(
                    modifier = Modifier.width(26.dp).padding(vertical = 3.dp),
                    thickness = 1.dp,
                    color = StageBorder,
                )
                Box(
                    modifier = Modifier
                        .size(44.dp)
                        .clip(CircleShape)
                        .clickable(role = Role.Button, onClick = onOpenKeyboard)
                        .semantics { contentDescription = keyboardDesc },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Keyboard,
                        contentDescription = null,
                        tint = StageAccent,
                        modifier = Modifier.size(21.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun SessionTopHud(viewModel: AppViewModel, onDisconnect: () -> Unit) {
    val state by viewModel.sessionState.collectAsStateWithLifecycle()
    val current = state ?: return
    val path = current.pathLabel.ifBlank { "—" }
    val codec = current.videoCodec.hudLabel
    val stats = if (current.fps != null && current.frameWidth != null && current.frameHeight != null) {
        stringResource(R.string.session_stat_format, current.fps, current.frameWidth, current.frameHeight)
    } else if (current.fps != null) {
        stringResource(R.string.session_fps_value, current.fps)
    } else {
        stringResource(R.string.session_preparing)
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
            .padding(horizontal = 12.dp, vertical = 8.dp)
            .clip(RoundedCornerShape(18.dp))
            .background(StageSurface.copy(alpha = 0.96f))
            .border(1.dp, StageBorder, RoundedCornerShape(14.dp))
            .padding(horizontal = 13.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(
                current.targetName,
                color = StageText,
                style = MaterialTheme.typography.titleMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                "$codec · $stats",
                color = StageMuted,
                style = MaterialTheme.typography.labelMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            current.warning?.takeIf { it.isNotBlank() }?.let { warning ->
                Text(
                    warning,
                    color = StageAccent,
                    style = MaterialTheme.typography.labelMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Spacer(Modifier.width(8.dp))
        Row(
            modifier = Modifier.clip(CircleShape).background(StageRaised).padding(horizontal = 9.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                Modifier.size(5.dp).clip(CircleShape).background(
                    if (path == stringResource(R.string.session_turn)) StageDanger else StageAccent,
                ),
            )
            Spacer(Modifier.width(5.dp))
            Text(
                text = if (current.rttMs != null) {
                    stringResource(R.string.session_path_format, path, current.rttMs)
                } else {
                    path
                },
                color = StageText,
                style = MaterialTheme.typography.labelMedium,
                maxLines = 1,
                softWrap = false,
            )
        }
        if (!current.permissions.mouse || !current.permissions.keyboard) {
            Spacer(Modifier.width(8.dp))
            Row(
                Modifier.clip(CircleShape).background(StageRaised).padding(horizontal = 9.dp, vertical = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(Icons.Outlined.Visibility, contentDescription = null, tint = StageMuted, modifier = Modifier.size(14.dp))
                Spacer(Modifier.width(5.dp))
                Text(
                    stringResource(R.string.session_view_only),
                    color = StageMuted,
                    style = MaterialTheme.typography.labelMedium,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
        Spacer(Modifier.width(10.dp))
        Box(
            modifier = Modifier
                .size(38.dp)
                .clip(CircleShape)
                .background(StageDanger.copy(alpha = 0.13f))
                .clickable(onClick = onDisconnect),
            contentAlignment = Alignment.Center,
        ) {
            Icon(Icons.Outlined.PowerSettingsNew, contentDescription = stringResource(R.string.session_disconnect), tint = StageDanger, modifier = Modifier.size(19.dp))
        }
    }
}

@Composable
private fun SessionToolRail(
    state: SessionChromeState,
    pointerMode: PointerControlMode,
    orientation: SessionOrientation,
    onTogglePointerMode: () -> Unit,
    onToggleOrientation: () -> Unit,
    onShowAllWindows: () -> Unit,
    onShowDesktop: () -> Unit,
    onLeftClick: () -> Unit,
    onRightClick: () -> Unit,
    onScrollUp: () -> Unit,
    onScrollDown: () -> Unit,
    onKeyboard: () -> Unit,
    onFiles: () -> Unit,
    onMonitor: () -> Unit,
    onQuality: () -> Unit,
    onGestures: () -> Unit,
    onDisconnect: () -> Unit,
) {
    val orientationStateDesc = stringResource(
        if (orientation.isLandscape) R.string.session_orientation_landscape else R.string.session_orientation_portrait,
    )
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
            .padding(horizontal = 12.dp, vertical = 8.dp)
            .horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        HudTool(
            icon = if (pointerMode.isVirtualMouse) Icons.Outlined.Mouse else Icons.Outlined.TouchApp,
            label = stringResource(if (pointerMode.isVirtualMouse) R.string.session_tool_trackpad else R.string.session_tool_direct),
            selected = pointerMode.isVirtualMouse,
            onClick = onTogglePointerMode,
        )
        HudTool(
            icon = Icons.Outlined.ScreenRotation,
            label = stringResource(R.string.session_tool_rotate),
            selected = orientation.isLandscape,
            accessibilityLabel = stringResource(R.string.accessibility_rotate_screen),
            stateText = orientationStateDesc,
            onClick = onToggleOrientation,
        )
        HudTool(
            icon = Icons.Outlined.GridView,
            label = stringResource(R.string.session_tool_all_windows),
            enabled = state.permissions.keyboard,
            onClick = onShowAllWindows,
        )
        HudTool(
            icon = Icons.Outlined.DesktopWindows,
            label = stringResource(R.string.session_tool_show_desktop),
            enabled = state.permissions.keyboard,
            onClick = onShowDesktop,
        )
        HudTool(Icons.Outlined.Keyboard, stringResource(R.string.session_tool_keyboard), enabled = state.permissions.keyboard, onClick = onKeyboard)
        HudTool(Icons.Outlined.FolderCopy, stringResource(R.string.session_tool_files), enabled = state.permissions.files, onClick = onFiles)
        HudTool(Icons.Outlined.TouchApp, stringResource(R.string.session_tool_left_click), enabled = state.permissions.mouse, onClick = onLeftClick)
        HudTool(Icons.Outlined.Mouse, stringResource(R.string.session_tool_right_click), enabled = state.permissions.mouse, onClick = onRightClick)
        HudTool(Icons.Outlined.KeyboardArrowUp, null, enabled = state.permissions.mouse, onClick = onScrollUp)
        HudTool(Icons.Outlined.KeyboardArrowDown, null, enabled = state.permissions.mouse, onClick = onScrollDown)
        HudTool(Icons.Outlined.Monitor, stringResource(R.string.session_tool_monitor), enabled = state.monitors.size > 1, onClick = onMonitor)
        HudTool(Icons.Outlined.Tune, stringResource(R.string.session_tool_quality), onClick = onQuality)
        HudTool(Icons.AutoMirrored.Outlined.HelpOutline, stringResource(R.string.session_tool_gestures), onClick = onGestures)
        HudTool(Icons.Outlined.Close, stringResource(R.string.session_tool_disconnect), danger = true, onClick = onDisconnect)
    }
}

@Composable
private fun ShortcutKeyPill(label: String, onClick: () -> Unit) {
    Box(
        modifier = Modifier
            .clip(CircleShape)
            .background(StageSurface.copy(alpha = 0.94f))
            .border(1.dp, StageBorder, CircleShape)
            .clickable(onClick = onClick)
            .padding(horizontal = 11.dp, vertical = 6.dp),
    ) {
        Text(label, color = StageText, style = MaterialTheme.typography.labelMedium)
    }
}

@Composable
private fun HudTool(
    icon: ImageVector,
    label: String?,
    selected: Boolean = false,
    enabled: Boolean = true,
    danger: Boolean = false,
    accessibilityLabel: String? = null,
    stateText: String? = null,
    onClick: () -> Unit,
) {
    val color = when {
        !enabled -> StageMuted.copy(alpha = 0.44f)
        danger -> StageDanger
        selected -> StageAccent
        else -> StageMuted
    }
    Column(
        modifier = Modifier
            .defaultMinSize(minWidth = 48.dp, minHeight = 56.dp)
            .clip(RoundedCornerShape(15.dp))
            .background(if (selected) StageAccent.copy(alpha = 0.13f) else StageSurface.copy(alpha = 0.94f))
            .border(1.dp, if (selected) StageAccent.copy(alpha = 0.36f) else StageBorder, RoundedCornerShape(14.dp))
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics {
                if (accessibilityLabel != null) {
                    contentDescription = accessibilityLabel
                }
                if (stateText != null) {
                    stateDescription = stateText
                }
            }
            .padding(horizontal = if (label == null) 12.dp else 14.dp, vertical = 8.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Icon(icon, contentDescription = if (label == null && accessibilityLabel == null) stringResource(R.string.session_tool_scroll) else null, tint = color, modifier = Modifier.size(19.dp))
        if (label != null) {
            Spacer(Modifier.height(3.dp))
            Text(label, color = color, style = MaterialTheme.typography.labelMedium, maxLines = 1, softWrap = false)
        }
    }
}

@Composable
private fun SessionConnectionStage(state: SessionChromeState) {
    Box(Modifier.fillMaxSize().background(StageBlack)) {
        Column(
            modifier = Modifier.fillMaxSize().padding(32.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            CircularProgressIndicator(color = StageAccent, strokeWidth = 2.dp, modifier = Modifier.size(26.dp))
            Spacer(Modifier.height(22.dp))
            Text(
                text = when (state.phase) {
                    SessionPhase.WAITING_APPROVAL -> stringResource(
                        when {
                            state.filesMode -> R.string.files_session_waiting_title
                            state.agentMode -> R.string.agent_session_waiting_title
                            state.shellMode -> R.string.shell_session_waiting_title
                            else -> R.string.session_waiting_title
                        },
                    )
                    SessionPhase.NEGOTIATING -> stringResource(R.string.session_negotiating_title)
                    else -> stringResource(R.string.session_preparing)
                },
                color = StageText,
                style = MaterialTheme.typography.headlineLarge,
                textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(10.dp))
            Text(
                text = when (state.phase) {
                    SessionPhase.WAITING_APPROVAL -> stringResource(
                        when {
                            state.filesMode -> R.string.files_session_waiting_body
                            state.agentMode -> R.string.agent_session_waiting_body
                            state.shellMode -> R.string.shell_session_waiting_body
                            else -> R.string.session_waiting_body
                        },
                    )
                    SessionPhase.NEGOTIATING -> stringResource(
                        when {
                            state.filesMode -> R.string.files_session_negotiating_body
                            state.agentMode -> R.string.agent_session_negotiating_body
                            state.shellMode -> R.string.shell_session_negotiating_body
                            else -> R.string.session_negotiating_body
                        },
                    )
                    else -> state.statusDetail
                },
                color = StageMuted,
                style = MaterialTheme.typography.bodyLarge,
                textAlign = TextAlign.Center,
                modifier = Modifier.widthIn(max = 520.dp),
            )
            if (state.phase == SessionPhase.NEGOTIATING && state.statusDetail.isNotBlank()) {
                Spacer(Modifier.height(10.dp))
                Text(
                    text = state.statusDetail,
                    color = StageMuted.copy(alpha = 0.85f),
                    style = MaterialTheme.typography.labelMedium,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.widthIn(max = 520.dp),
                )
            }
            Spacer(Modifier.height(26.dp))
        }
    }
}

@Composable
private fun SessionTerminalOverlay(
    state: SessionChromeState,
    onRetryWithTurn: () -> Unit,
    onExit: () -> Unit,
) {
    Box(
        Modifier.fillMaxSize().background(StageBlack.copy(alpha = 0.78f)),
        contentAlignment = Alignment.Center,
    ) {
        val shape = RoundedCornerShape(18.dp)
        Surface(
            modifier = Modifier.widthIn(max = 520.dp).padding(24.dp).clip(shape).border(1.dp, StageBorder, shape),
            color = StageSurface,
            contentColor = StageText,
            shape = shape,
        ) {
            Column(Modifier.padding(24.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(
                    Modifier.size(50.dp).clip(RoundedCornerShape(16.dp)).background(
                        if (state.phase == SessionPhase.ERROR) StageDanger.copy(alpha = 0.14f) else StageAccent.copy(alpha = 0.12f),
                    ),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        if (state.phase == SessionPhase.ERROR) Icons.Outlined.ErrorOutline else Icons.Outlined.CheckCircle,
                        contentDescription = null,
                        tint = if (state.phase == SessionPhase.ERROR) StageDanger else StageAccent,
                        modifier = Modifier.size(26.dp),
                    )
                }
                Spacer(Modifier.width(14.dp))
                Column {
                    Text(
                        if (state.phase == SessionPhase.ERROR) stringResource(R.string.session_error_title) else stringResource(R.string.session_ended_title),
                        color = StageText,
                        style = MaterialTheme.typography.headlineMedium,
                    )
                    Spacer(Modifier.height(4.dp))
                    Text("DeskPeer", color = StageMuted, style = MaterialTheme.typography.labelMedium)
                }
            }
            Spacer(Modifier.height(18.dp))
            Text(
                state.error ?: state.statusDetail,
                color = StageMuted,
                style = MaterialTheme.typography.bodyLarge,
                modifier = if (state.phase == SessionPhase.ERROR) {
                    Modifier.semantics { liveRegion = LiveRegionMode.Assertive }
                } else {
                    Modifier
                },
            )
            Spacer(Modifier.height(22.dp))
            if (state.phase == SessionPhase.ERROR && state.canRetryWithTurn) {
                PrimaryActionButton(
                    text = stringResource(R.string.session_retry_turn),
                    onClick = onRetryWithTurn,
                    icon = Icons.Outlined.Refresh,
                )
                Spacer(Modifier.height(10.dp))
                SecondaryActionButton(
                    text = stringResource(R.string.session_return),
                    onClick = onExit,
                    icon = Icons.AutoMirrored.Outlined.ArrowBack,
                )
            } else {
                PrimaryActionButton(
                    text = stringResource(R.string.session_return),
                    onClick = onExit,
                    icon = Icons.AutoMirrored.Outlined.ArrowBack,
                )
            }
            }
        }
    }
}

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}
