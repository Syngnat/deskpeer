package top.syngnat.deskpeer.ui.n4.screens

import android.content.res.Configuration
import androidx.activity.compose.BackHandler
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.delay
import top.syngnat.deskpeer.AppViewModel
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.DockAnchor
import top.syngnat.deskpeer.core.session.FloatingDockMath
import top.syngnat.deskpeer.core.session.InputMappings
import top.syngnat.deskpeer.core.session.PointerControlMode
import top.syngnat.deskpeer.core.session.SessionOrientation
import top.syngnat.deskpeer.core.session.SessionPhase
import top.syngnat.deskpeer.ui.components.RemoteGestureLayer
import top.syngnat.deskpeer.ui.components.SessionViewportState
import top.syngnat.deskpeer.ui.components.VirtualMouseButtonPad
import top.syngnat.deskpeer.ui.components.VirtualMouseCursor
import top.syngnat.deskpeer.ui.n4.kit.N4PortraitSplitDeck
import top.syngnat.deskpeer.ui.n4.motion.N4MotionTokensGen
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.screens.InlineKeyboardBar

@Composable
fun N4SessionScreen(
    viewModel: AppViewModel,
    onExit: () -> Unit,
) {
    val n4 = LocalN4Palette.current
    val chromeState by viewModel.sessionChromeState.collectAsStateWithLifecycle()
    val appUiState by viewModel.uiState.collectAsStateWithLifecycle()
    val state = chromeState ?: return
    val engine = viewModel.sessionController()
    if (state.agentMode && engine != null && state.phase == SessionPhase.CONNECTED) {
        N4AgentSessionScreen(viewModel, engine, onExit); return
    }
    if ((state.headlessMode || state.shellMode) && engine != null && state.phase == SessionPhase.CONNECTED) {
        N4TerminalSessionView(viewModel, engine, onExit); return
    }
    if (state.filesMode && engine != null && state.phase == SessionPhase.CONNECTED) {
        N4FileManagerScreen(engine = engine, isOverlay = false, onCloseOrExit = onExit); return
    }
    val context = LocalContext.current
    val density = LocalDensity.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val activity = remember(context) { context.findN4Activity() }

    val initialPointer = remember(appUiState.defaultPointerMode) {
        if (appUiState.defaultPointerMode == "virtual_mouse") PointerControlMode.VIRTUAL_MOUSE else PointerControlMode.DIRECT_TOUCH
    }
    var controlsVisible by rememberSaveable { mutableStateOf(false) }
    var pointerMode by rememberSaveable { mutableStateOf(initialPointer) }
    var showMouseButtons by rememberSaveable { mutableStateOf(true) }
    var showEdgeMouseButtons by rememberSaveable { mutableStateOf(true) }
    var portraitSplitDeck by rememberSaveable { mutableStateOf(true) }
    var leftDragLocked by remember { mutableStateOf(false) }
    var leftPadHeld by remember { mutableStateOf(false) }
    var leftEdgeHeld by remember { mutableStateOf(false) }
    var rightEdgeHeld by remember { mutableStateOf(false) }
    var orientation by rememberSaveable { mutableStateOf(SessionOrientation.DEFAULT) }
    var showKeyboard by rememberSaveable { mutableStateOf(false) }
    var showFileManager by rememberSaveable { mutableStateOf(false) }
    var activeDrawer by remember { mutableStateOf(N4SessionDrawer.NONE) }
    var showHint by rememberSaveable { mutableStateOf(true) }
    var dockOnRight by rememberSaveable { mutableStateOf(true) }
    var dockYFraction by rememberSaveable { mutableFloatStateOf(0.42f) }
    var dockIdle by remember { mutableStateOf(false) }
    var dockTouchSeq by remember { mutableIntStateOf(0) }
    val viewport = remember(engine) { SessionViewportState() }
    var stageSize by remember { mutableStateOf(IntSize.Zero) }

    BackHandler {
        when {
            showFileManager -> showFileManager = false
            activeDrawer != N4SessionDrawer.NONE -> activeDrawer = N4SessionDrawer.NONE
            showKeyboard -> showKeyboard = false
            controlsVisible -> controlsVisible = false
            else -> onExit()
        }
    }

    DisposableEffect(lifecycleOwner, engine) {
        if (engine == null) return@DisposableEffect onDispose { }
        val obs = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE) engine.onHostPause()
            if (event == Lifecycle.Event.ON_RESUME) engine.onHostResume()
        }
        lifecycleOwner.lifecycle.addObserver(obs)
        onDispose { lifecycleOwner.lifecycle.removeObserver(obs) }
    }

    val nonVideoMode = state.agentMode || state.shellMode || state.filesMode
    N4SessionSystemChromeEffect(
        activity = activity,
        orientation = orientation,
        nonVideoMode = nonVideoMode,
        connectedVideo = state.phase == SessionPhase.CONNECTED && !nonVideoMode,
        targetFps = state.quality.fps,
    )
    LaunchedEffect(stageSize) {
        viewport.clampPanForStage(stageSize.width.toFloat(), stageSize.height.toFloat())
    }
    LaunchedEffect(controlsVisible, showKeyboard, dockTouchSeq) {
        if (controlsVisible || showKeyboard) {
            showHint = false
            dockIdle = false
        } else {
            dockIdle = false
            delay(N4MotionTokensGen.DOCK_IDLE_DELAY_MS)
            dockIdle = true
        }
    }
    LaunchedEffect(Unit) {
        delay(N4MotionTokensGen.AUTO_HIDE_HINT_DELAY_MS)
        showHint = false
    }

    val monitor = state.monitors.firstOrNull { it.id == state.selectedMonitor }
    val remoteW = state.frameWidth ?: monitor?.width ?: 1920
    val remoteH = state.frameHeight ?: monitor?.height ?: 1080
    val effectiveLandscape = orientation.isEffectivelyLandscape(LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE)
    val showPortraitDeckNow = state.phase == SessionPhase.CONNECTED && !effectiveLandscape && portraitSplitDeck && state.permissions.mouse && !showKeyboard
    val showVirtualCursor = pointerMode.isVirtualMouse || showPortraitDeckNow
    val railInsetTop = if (effectiveLandscape && controlsVisible && !showKeyboard) 46.dp else 0.dp // rails are chrome, not letterbox
    val railInsetBottom = if (effectiveLandscape && controlsVisible && !showKeyboard) 124.dp else 0.dp
    LaunchedEffect(showVirtualCursor, engine) {
        engine?.setHideRemoteCursor(showVirtualCursor)
        if (showVirtualCursor && engine != null) {
            val (nx, ny) = engine.currentPointer()
            viewport.updateCursor(nx.toFloat(), ny.toFloat())
        }
    }

    Column(modifier = Modifier.fillMaxSize().background(n4.videoCanvasBg)) {
        Box(modifier = Modifier.fillMaxWidth().weight(1f).padding(top = railInsetTop, bottom = railInsetBottom).onSizeChanged { stageSize = it }) {
            if (engine != null && state.phase == SessionPhase.CONNECTED) {
                N4VideoSurface(engine = engine, viewport = viewport, targetFps = state.quality.fps)
                RemoteGestureLayer(
                    engine = engine,
                    trackpad = showVirtualCursor,
                    remoteWidth = remoteW,
                    remoteHeight = remoteH,
                    viewport = viewport,
                    sensitivity = appUiState.trackpadSensitivity,
                    hapticEnabled = appUiState.hapticFeedback,
                    leftDragLocked = leftDragLocked,
                    externalMouseButtonHeld = leftEdgeHeld || rightEdgeHeld,
                    onReleaseDragLock = {
                        if (leftDragLocked) {
                            leftDragLocked = false
                            engine.mouseUp("left")
                        }
                    },
                    onToggleControls = {
                        controlsVisible = !controlsVisible
                        if (controlsVisible) showKeyboard = false
                        showHint = false
                        dockTouchSeq++
                    },
                    onOpenKeyboard = {
                        if (state.permissions.keyboard) {
                            controlsVisible = false
                            showKeyboard = true
                            showHint = false
                            dockTouchSeq++
                        }
                    },
                    modifier = Modifier.fillMaxSize(),
                )

                if (showVirtualCursor && stageSize.width > 0 && stageSize.height > 0) {
                    VirtualMouseCursor(
                        viewport = viewport,
                        stageSize = stageSize,
                        remoteWidth = remoteW,
                        remoteHeight = remoteH,
                        leftPressed = leftPadHeld || leftDragLocked || leftEdgeHeld,
                    )
                }

                if (pointerMode.isVirtualMouse && !showPortraitDeckNow && showMouseButtons && state.permissions.mouse && !showKeyboard && stageSize.width > 0 && stageSize.height > 0) {
                    VirtualMouseButtonPad(
                        stageSize = stageSize,
                        controlsVisible = controlsVisible,
                        leftDragLocked = leftDragLocked,
                        hapticEnabled = appUiState.hapticFeedback,
                        sensitivity = appUiState.trackpadSensitivity,
                        onLeftPressChanged = { pressed ->
                            leftPadHeld = pressed
                            if (pressed) engine.mouseDown("left") else engine.mouseUp("left")
                        },
                        onToggleLeftDragLock = {
                            leftDragLocked = !leftDragLocked
                            if (leftDragLocked) engine.mouseDown("left") else engine.mouseUp("left")
                        },
                        onRightDown = { engine.mouseDown("right") },
                        onRightUp = { engine.mouseUp("right") },
                        onScroll = { engine.wheel(it) },
                        onMovePointer = { dxNorm, dyNorm ->
                            engine.movePointerNormalizedDelta(dxNorm, dyNorm)
                            val (nx, ny) = engine.currentPointer()
                            viewport.updateCursor(nx.toFloat(), ny.toFloat())
                            viewport.autoPanCursorIntoView(nx.toFloat(), ny.toFloat(), stageSize.width.toFloat(), stageSize.height.toFloat(), remoteW, remoteH, with(density) { 36.dp.toPx() })
                        },
                        onTapLeftClick = { engine.clickLast("left") },
                    )
                }

                N4ZoomPill(
                    viewport = viewport,
                    stageSize = stageSize,
                    controlsVisible = controlsVisible,
                    bottomPadding = if (controlsVisible) 128 else 14,
                    modifier = Modifier.align(Alignment.BottomEnd),
                )

                if (FloatingDockMath.shouldShowEdgeMouseHoldBar(effectiveLandscape, state.permissions.mouse, showKeyboard, showEdgeMouseButtons, showPortraitDeckNow, stageSize.width, stageSize.height, pointerMode.isVirtualMouse)) {
                    val holdOnLeft = FloatingDockMath.edgeMouseHoldOnLeftEdge(dockOnRight)
                    N4EdgeMouseHoldBar(
                        onLeftEdge = holdOnLeft, leftHeld = leftEdgeHeld, rightHeld = rightEdgeHeld, hapticEnabled = appUiState.hapticFeedback,
                        onLeftPressChanged = { pressed -> if (pressed != leftEdgeHeld) { leftEdgeHeld = pressed; if (!leftDragLocked) { if (pressed) engine.mouseDown("left") else engine.mouseUp("left") } } },
                        onRightPressChanged = { pressed -> if (pressed != rightEdgeHeld) { rightEdgeHeld = pressed; if (pressed) engine.mouseDown("right") else engine.mouseUp("right") } },
                        modifier = Modifier.align(if (holdOnLeft) Alignment.CenterStart else Alignment.CenterEnd),
                    )
                }

                if (!showKeyboard && stageSize.width > 0 && stageSize.height > 0) {
                    N4FloatingDock(
                        stageSize = stageSize,
                        anchor = DockAnchor(onRightEdge = dockOnRight, yFraction = dockYFraction),
                        controlsVisible = controlsVisible,
                        keyboardAllowed = state.permissions.keyboard,
                        dimmed = dockIdle && !controlsVisible,
                        onToggleControls = { controlsVisible = !controlsVisible; showHint = false; dockTouchSeq++ },
                        onOpenKeyboard = { controlsVisible = false; showKeyboard = true; showHint = false; dockTouchSeq++ },
                        onAnchorChange = { right, yFrac -> dockOnRight = right; dockYFraction = yFrac; dockTouchSeq++ },
                    )
                }

                if (showHint && !state.remoteScreenLocked && !controlsVisible && !showKeyboard && state.warning.isNullOrBlank()) {
                    Text(
                        text = stringResource(R.string.session_controls_hint),
                        color = n4.stageText,
                        fontSize = N4TokensGen.TextXs,
                        modifier = Modifier
                            .align(Alignment.TopCenter)
                            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                            .padding(top = 14.dp, start = 16.dp, end = 16.dp)
                            .clip(CircleShape)
                            .background(n4.stageSurface.copy(alpha = 0.88f))
                            .border(1.dp, n4.stageBorder, CircleShape)
                            .padding(horizontal = 14.dp, vertical = 7.dp),
                    )
                }

                N4SessionTopAlerts(
                    warning = state.warning, controlsVisible = controlsVisible, showLockPill = top.syngnat.deskpeer.core.session.shouldShowRemoteScreenLockPrompt(state.remoteScreenLocked, state.permissions.keyboard, showKeyboard, state.remoteSecureDesktopBlocked),
                    onDismissWarning = engine::clearWarning,
                    onRevealPasswordBox = { engine.triggerSystemAction(InputMappings.SYSTEM_ACTION_REVEAL_PASSWORD_PROMPT); controlsVisible = false; showKeyboard = true; showHint = false; dockTouchSeq++ },
                    modifier = Modifier.align(Alignment.TopCenter),
                )

                androidx.compose.animation.AnimatedVisibility(
                    visible = controlsVisible,
                    enter = fadeIn() + slideInVertically { -it / 2 },
                    exit = fadeOut() + slideOutVertically { -it / 2 },
                    modifier = Modifier.align(Alignment.TopCenter),
                ) {
                    N4SessionTopHud(viewModel = viewModel, onDisconnect = onExit)
                }

                androidx.compose.animation.AnimatedVisibility(
                    visible = controlsVisible,
                    enter = fadeIn() + slideInVertically { it / 2 },
                    exit = fadeOut() + slideOutVertically { it / 2 },
                    modifier = Modifier.align(Alignment.BottomCenter),
                ) {
                    Column(horizontalAlignment = Alignment.CenterHorizontally) {
                        if (state.permissions.keyboard) {
                            N4ShortcutStrip(engine = engine)
                        }
                        N4SessionToolRail(
                            state = state,
                            pointerMode = pointerMode,
                            isLandscape = effectiveLandscape,
                            portraitSplitDeck = portraitSplitDeck,
                            onTogglePointerMode = { pointerMode = pointerMode.toggled() },
                            onToggleSplitDeck = { portraitSplitDeck = !portraitSplitDeck },
                            onToggleOrientation = { orientation = orientation.toggled(effectiveLandscape); dockTouchSeq++ },
                            onToggleRotationLock = {
                                orientation = orientation.withRotationLock(orientation != SessionOrientation.LOCKED)
                                dockTouchSeq++
                            },
                            rotationLocked = orientation == SessionOrientation.LOCKED,
                            onShowAllWindows = { engine.triggerSystemAction(InputMappings.SYSTEM_ACTION_SHOW_ALL_WINDOWS) },
                            onShowDesktop = { engine.triggerSystemAction(InputMappings.SYSTEM_ACTION_SHOW_DESKTOP) },
                            onKeyboard = { controlsVisible = false; showKeyboard = true },
                            onFiles = { controlsVisible = false; showKeyboard = false; showFileManager = true },
                            onMonitor = { activeDrawer = N4SessionDrawer.MONITORS },
                            onQuality = { activeDrawer = N4SessionDrawer.QUALITY },
                            onGestures = { activeDrawer = N4SessionDrawer.GESTURES },
                            onDisconnect = onExit,
                        )
                    }
                }

                if (showKeyboard) {
                    InlineKeyboardBar(
                        engine = engine,
                        onDismiss = { showKeyboard = false },
                        modifier = Modifier.align(Alignment.BottomCenter),
                    )
                }
            } else {
                N4SessionLifecycleOverlay(state = state, onRetryWithTurn = viewModel::retrySessionWithTurn, onExit = onExit)
            }
        }

        if (showPortraitDeckNow && engine != null) {
            N4PortraitSplitDeck(
                sensitivity = appUiState.trackpadSensitivity,
                hapticEnabled = appUiState.hapticFeedback,
                dragLocked = leftDragLocked,
                canControlMouse = state.permissions.mouse,
                onMoveDelta = { dx, dy ->
                    val w = stageSize.width.coerceAtLeast(320).toFloat()
                    val h = stageSize.height.coerceAtLeast(240).toFloat()
                    engine.movePointerRelative(dx, dy, w, h, 1f)
                    val (nx, ny) = engine.currentPointer()
                    viewport.updateCursor(nx.toFloat(), ny.toFloat())
                    viewport.autoPanCursorIntoView(nx.toFloat(), ny.toFloat(), w, h, remoteW, remoteH, with(density) { 36.dp.toPx() })
                },
                onScrollDelta = { dx, dy -> engine.wheel(delta = dy, deltaX = dx) },
                onLeftClick = { engine.clickLast("left") },
                onRightClick = { engine.clickLast("right") },
                onToggleDragLock = {
                    leftDragLocked = !leftDragLocked
                    if (leftDragLocked) engine.mouseDown("left") else engine.mouseUp("left")
                },
            )
        }
    }

    N4SessionDrawerHost(
        activeDrawer = activeDrawer, landscape = effectiveLandscape, state = state, engine = engine, viewModel = viewModel,
        pointerMode = pointerMode, showMouseButtons = showMouseButtons, showEdgeMouseButtons = showEdgeMouseButtons,
        portraitSplitDeck = portraitSplitDeck, autoRotate = orientation.isAuto, onPointerModeChange = { pointerMode = it },
        onShowMouseButtonsChange = { showMouseButtons = it }, onShowEdgeMouseButtonsChange = { showEdgeMouseButtons = it },
        onPortraitSplitDeckChange = { portraitSplitDeck = it }, onAutoRotateChange = { orientation = orientation.withAutoRotate(it, effectiveLandscape) },
        onMonitorSelected = { id -> engine?.selectMonitor(id); viewport.resetZoom(); activeDrawer = N4SessionDrawer.NONE },
        onDismiss = { activeDrawer = N4SessionDrawer.NONE },
    )
    if (showFileManager && engine != null && state.phase == SessionPhase.CONNECTED) {
        N4FileManagerScreen(engine = engine, isOverlay = true, onCloseOrExit = { showFileManager = false })
    }
}
