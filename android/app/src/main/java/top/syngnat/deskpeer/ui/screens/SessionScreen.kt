package top.syngnat.deskpeer.ui.screens

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.res.Configuration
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
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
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
import androidx.compose.material.icons.outlined.KeyboardHide
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.KeyboardArrowUp
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.outlined.LockOpen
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
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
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
import kotlinx.coroutines.launch
import org.webrtc.RendererCommon
import top.syngnat.deskpeer.AppViewModel
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.DisplayRefreshRatePolicy
import top.syngnat.deskpeer.core.session.DockAnchor
import top.syngnat.deskpeer.core.session.DockOffset
import top.syngnat.deskpeer.core.session.FloatingDockMath
import top.syngnat.deskpeer.core.session.InputMappings
import top.syngnat.deskpeer.core.session.PointerControlMode
import top.syngnat.deskpeer.core.session.ScrollHoldPolicy
import top.syngnat.deskpeer.core.session.SessionChromeState
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.core.session.SessionOrientation
import top.syngnat.deskpeer.core.session.shouldShowRemoteScreenLockPrompt
import top.syngnat.deskpeer.core.session.SessionPhase
import top.syngnat.deskpeer.core.session.TouchGestureMath
import top.syngnat.deskpeer.core.session.VideoCodec
import kotlin.math.hypot
import kotlin.math.roundToInt
import top.syngnat.deskpeer.ui.components.EdgeMouseHoldBar
import top.syngnat.deskpeer.ui.components.RemoteGestureLayer
import top.syngnat.deskpeer.ui.components.RemoteSystemImeHost
import top.syngnat.deskpeer.ui.components.SessionViewportState
import top.syngnat.deskpeer.ui.components.SyncKeyboardViewportLift
import top.syngnat.deskpeer.ui.components.rememberRemoteImeTapHandler
import top.syngnat.deskpeer.ui.n4.motion.N4Motion
import top.syngnat.deskpeer.ui.n4.motion.rememberN4ReducedMotion
import top.syngnat.deskpeer.ui.components.TextureViewRenderer
import top.syngnat.deskpeer.ui.components.VirtualMouseButtonPad
import top.syngnat.deskpeer.ui.components.VirtualMouseCursor
import top.syngnat.deskpeer.ui.n4.screens.N4AgentSessionScreen
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant

@Composable
fun SessionScreen(
    viewModel: AppViewModel,
    onExit: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val chromeState by viewModel.sessionChromeState.collectAsStateWithLifecycle()
    val appUiState by viewModel.uiState.collectAsStateWithLifecycle()
    val state = chromeState ?: return

    val context = LocalContext.current
    val density = LocalDensity.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val engine = viewModel.sessionController()
    if (state.agentMode && engine != null && (state.phase == SessionPhase.CONNECTED || state.reconnectingAgent)) {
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
    var showEdgeMouseButtons by rememberSaveable { mutableStateOf(true) }
    var leftDragLocked by remember { mutableStateOf(false) }
    var leftPadHeld by remember { mutableStateOf(false) }
    var leftEdgeHeld by remember { mutableStateOf(false) }
    var rightEdgeHeld by remember { mutableStateOf(false) }
    var sessionOrientation by rememberSaveable { mutableStateOf(SessionOrientation.DEFAULT) }
    var showInlineKeyboard by rememberSaveable { mutableStateOf(false) }
    var imeRequestSeq by remember { mutableIntStateOf(0) }
    var showFileManager by rememberSaveable { mutableStateOf(false) }
    var showMonitors by rememberSaveable { mutableStateOf(false) }
    var showQuality by rememberSaveable { mutableStateOf(false) }
    var showGestures by rememberSaveable { mutableStateOf(false) }
    var showGripHint by rememberSaveable { mutableStateOf(true) }
    var dockOnRight by rememberSaveable { mutableStateOf(true) }
    var dockYFraction by rememberSaveable { mutableFloatStateOf(0.42f) }
    var dockIdle by remember { mutableStateOf(false) }
    var dockTouchSeq by remember { mutableIntStateOf(0) }
    val viewport = remember(engine) { SessionViewportState() }
    var stageSize by remember { mutableStateOf(IntSize.Zero) }
    // Measured heights of the landscape HUD rails. In landscape a 16:9 remote
    // desktop normalised into a short viewport has no top/bottom letterbox to
    // spare, so an overlay rail covers real remote content — the macOS Dock sat
    // behind the tool rail and could not be tapped at all. While the rails are
    // open in landscape the video is inset between them instead of underneath
    // them; the heights are measured so the inset matches the real chrome.
    var topHudHeightPx by remember { mutableIntStateOf(0) }
    var bottomRailHeightPx by remember { mutableIntStateOf(0) }

    val openSystemIme: () -> Unit = {
        if (state.permissions.keyboard) {
            controlsVisible = false
            showInlineKeyboard = true
            showGripHint = false
            dockTouchSeq++
            imeRequestSeq++
        }
    }
    val imeTap = rememberRemoteImeTapHandler(
        enabled = state.phase == SessionPhase.CONNECTED && state.permissions.keyboard,
        remoteCursorShape = state.remoteCursorShape,
        remoteTextInputFocusSeq = state.remoteTextInputFocusSeq,
        getRttMs = { engine?.state?.value?.rttMs },
        onOpenIme = openSystemIme,
    )

    BackHandler {
        when {
            showFileManager -> showFileManager = false
            showInlineKeyboard -> {
                imeTap.clearPending()
                showInlineKeyboard = false
            }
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

    val effectiveLandscape = sessionOrientation.isEffectivelyLandscape(
        LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE,
    )
    val nonVideoMode = state.agentMode || state.shellMode || state.filesMode
    val connectedVideo = state.phase == SessionPhase.CONNECTED && !nonVideoMode
    DisposableEffect(activity, nonVideoMode) {
        if (activity == null) return@DisposableEffect onDispose { }
        val originalOrientation = activity.requestedOrientation
        val savedRefresh = DisplayRefreshRatePolicy.captureWindowState(activity)
        activity.window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        val controller = if (nonVideoMode) null else WindowCompat.getInsetsController(activity.window, activity.window.decorView)
        controller?.hide(WindowInsetsCompat.Type.systemBars())
        controller?.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        onDispose {
            activity.requestedOrientation = originalOrientation
            activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            DisplayRefreshRatePolicy.restoreWindowState(activity, savedRefresh)
            controller?.show(WindowInsetsCompat.Type.systemBars())
        }
    }

    LaunchedEffect(activity, connectedVideo, state.quality.fps) {
        if (activity != null && connectedVideo) {
            DisplayRefreshRatePolicy.applyForVideoSession(activity, state.quality.fps)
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
            if (leftDragLocked || leftPadHeld || leftEdgeHeld) {
                engine?.mouseUp("left")
            }
            if (rightEdgeHeld) {
                engine?.mouseUp("right")
            }
        }
    }

    LaunchedEffect(stageSize) {
        viewport.clampPanForStage(stageSize.width.toFloat(), stageSize.height.toFloat())
    }

    LaunchedEffect(pointerMode.isVirtualMouse, engine) {
        engine?.setHideRemoteCursor(pointerMode.isVirtualMouse)
        if (pointerMode.isVirtualMouse && engine != null) {
            val (nx, ny) = engine.currentPointer()
            viewport.updateCursor(nx.toFloat(), ny.toFloat())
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
            .background(p.videoCanvasBg),
    ) {
        // In landscape the rails are real chrome, not letterbox decoration: a
        // 16:9 desktop fitted into a short viewport fills the full width, so an
        // overlay rail hides remote content (the macOS Dock was unreachable).
        // Inset the interactive stage between the measured rails instead, so
        // everything the rails would have covered stays visible and tappable.
        val landscapeRailInset = effectiveLandscape && controlsVisible && !showInlineKeyboard
        val railInsetTop = if (landscapeRailInset && topHudHeightPx > 0) with(density) { topHudHeightPx.toDp() } else 0.dp
        val railInsetBottom = if (landscapeRailInset && bottomRailHeightPx > 0) with(density) { bottomRailHeightPx.toDp() } else 0.dp
        if (engine != null && state.phase == SessionPhase.CONNECTED) {
          Box(
              modifier = Modifier
                  .fillMaxSize()
                  .padding(top = railInsetTop, bottom = railInsetBottom)
                  .onSizeChanged { stageSize = it },
          ) {
            VideoStage(
                engine = engine,
                viewport = viewport,
                targetFps = state.quality.fps,
            )
            SyncKeyboardViewportLift(viewport, stageSize, remoteWidth, remoteHeight, state.remoteScreenLocked, engine.targetPlatform)
            RemoteGestureLayer(
                engine = engine,
                trackpad = pointerMode.isVirtualMouse,
                remoteWidth = remoteWidth,
                remoteHeight = remoteHeight,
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
                    if (controlsVisible) {
                        imeTap.clearPending()
                        showInlineKeyboard = false
                    }
                    showGripHint = false
                    dockTouchSeq++
                },
                onOpenKeyboard = openSystemIme,
                onPrimaryTap = { tx, ty, px, py, trackpad ->
                    imeTap.onPrimaryTap(tx, ty, px, py, trackpad)
                },
                modifier = Modifier.fillMaxSize(),
            )
            if (pointerMode.isVirtualMouse && stageSize.width > 0 && stageSize.height > 0) {
                VirtualMouseCursor(
                    viewport = viewport,
                    stageSize = stageSize,
                    remoteWidth = remoteWidth,
                    remoteHeight = remoteHeight,
                    leftPressed = leftPadHeld || leftDragLocked || leftEdgeHeld,
                )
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
                    sensitivity = appUiState.trackpadSensitivity,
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
                    onMovePointer = { dxNorm, dyNorm ->
                        engine.movePointerNormalizedDelta(dxNorm, dyNorm)
                        val (nx, ny) = engine.currentPointer()
                        viewport.updateCursor(nx.toFloat(), ny.toFloat())
                        viewport.autoPanCursorIntoView(
                            nx = nx.toFloat(),
                            ny = ny.toFloat(),
                            stageWidth = stageSize.width.toFloat(),
                            stageHeight = stageSize.height.toFloat(),
                            remoteWidth = remoteWidth,
                            remoteHeight = remoteHeight,
                            edgeMarginPx = with(density) { 36.dp.toPx() },
                        )
                    },
                    onTapLeftClick = {
                        engine.clickLast("left")
                        imeTap.onPrimaryTap(isTrackpad = true)
                    },
                )
            }
            SessionZoomPill(
                viewport = viewport,
                stageSize = stageSize,
                controlsVisible = controlsVisible,
                modifier = Modifier.align(Alignment.BottomEnd),
            )
          }
        }

        if (state.phase == SessionPhase.CONNECTED) {
            if (
                FloatingDockMath.shouldShowEdgeMouseHoldBar(
                    isLandscape = effectiveLandscape,
                    canControlMouse = state.permissions.mouse,
                    keyboardOpen = showInlineKeyboard,
                    showEdgeMouseButtons = showEdgeMouseButtons,
                    portraitSplitDeckVisible = false,
                    stageWidthPx = stageSize.width,
                    stageHeightPx = stageSize.height,
                    isVirtualMouse = pointerMode.isVirtualMouse,
                )
            ) {
                val holdOnLeft = FloatingDockMath.edgeMouseHoldOnLeftEdge(dockOnRight)
                EdgeMouseHoldBar(
                    onLeftEdge = holdOnLeft,
                    leftHeld = leftEdgeHeld,
                    rightHeld = rightEdgeHeld,
                    hapticEnabled = appUiState.hapticFeedback,
                    onLeftPressChanged = { pressed ->
                        if (pressed && !leftEdgeHeld) {
                            leftEdgeHeld = true
                            if (!leftDragLocked) engine?.mouseDown("left")
                        } else if (!pressed && leftEdgeHeld) {
                            leftEdgeHeld = false
                            if (!leftDragLocked) engine?.mouseUp("left")
                        }
                    },
                    onRightPressChanged = { pressed ->
                        if (pressed && !rightEdgeHeld) {
                            rightEdgeHeld = true
                            engine?.mouseDown("right")
                        } else if (!pressed && rightEdgeHeld) {
                            rightEdgeHeld = false
                            engine?.mouseUp("right")
                        }
                    },
                    modifier = Modifier.align(if (holdOnLeft) Alignment.CenterStart else Alignment.CenterEnd),
                )
            }
            if (stageSize.width > 0 && stageSize.height > 0) {
                SessionFloatingDock(
                    stageSize = stageSize,
                    anchor = DockAnchor(onRightEdge = dockOnRight, yFraction = dockYFraction),
                    controlsVisible = controlsVisible,
                    keyboardOpen = showInlineKeyboard,
                    keyboardAllowed = state.permissions.keyboard,
                    dimmed = dockIdle && !controlsVisible,
                    onToggleControls = {
                        controlsVisible = !controlsVisible
                        if (controlsVisible) {
                            imeTap.clearPending()
                            showInlineKeyboard = false
                        }
                        showGripHint = false
                        dockTouchSeq++
                    },
                    onToggleKeyboard = {
                        if (showInlineKeyboard) {
                            imeTap.clearPending()
                            showInlineKeyboard = false
                            dockTouchSeq++
                        } else {
                            openSystemIme()
                        }
                    },
                    onAnchorChange = { onRight, yFrac ->
                        dockOnRight = onRight
                        dockYFraction = yFrac
                        dockTouchSeq++
                    },
                    onInteraction = { dockTouchSeq++ },
                )
            }
            if (showGripHint && !state.remoteScreenLocked && !controlsVisible && !showInlineKeyboard) {
                Text(
                    stringResource(R.string.session_controls_hint),
                    color = p.stageText,
                    style = MaterialTheme.typography.labelMedium,
                    modifier = Modifier
                        .align(Alignment.TopCenter)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                        .padding(top = 18.dp, start = 16.dp, end = 16.dp)
                        .clip(CircleShape)
                        .background(p.stageSurface.copy(alpha = 0.94f))
                        .border(1.dp, p.stageBorder, CircleShape)
                        .padding(horizontal = 14.dp, vertical = 7.dp),
                )
            }

            val showTopWarning = !controlsVisible && !state.warning.isNullOrBlank()
            val showLockPill = shouldShowRemoteScreenLockPrompt(state.remoteScreenLocked, state.permissions.keyboard, showInlineKeyboard, state.remoteSecureDesktopBlocked)
            if (showTopWarning || showLockPill) {
                Column(
                    modifier = Modifier
                        .align(Alignment.TopCenter)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                        .padding(
                            top = when {
                                controlsVisible -> 58.dp
                                showTopWarning -> 42.dp
                                else -> 18.dp
                            },
                            start = 16.dp,
                            end = 16.dp,
                        ),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (showTopWarning) {
                        val warningShape = RoundedCornerShape(16.dp)
                        Row(
                            modifier = Modifier
                                .widthIn(max = 520.dp)
                                .clip(warningShape)
                                .background(p.stageSurface.copy(alpha = 0.96f))
                                .border(1.dp, p.stageAccent.copy(alpha = 0.55f), warningShape)
                                .clickable { viewModel.consumeSessionWarning() }
                                .padding(horizontal = 14.dp, vertical = 9.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Icon(
                                Icons.Outlined.ErrorOutline,
                                contentDescription = null,
                                tint = p.stageAccent,
                                modifier = Modifier.size(16.dp),
                            )
                            Spacer(Modifier.width(8.dp))
                            Text(
                                text = state.warning.orEmpty(),
                                color = p.stageText,
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    if (showLockPill) {
                        Row(
                            modifier = Modifier
                                .clip(CircleShape)
                                .background(p.stageSurface.copy(alpha = 0.96f))
                                .border(1.dp, p.stageAccent, CircleShape)
                                .clickable {
                                    engine?.triggerSystemAction(InputMappings.SYSTEM_ACTION_REVEAL_PASSWORD_PROMPT)
                                    openSystemIme()
                                }
                                .padding(horizontal = 14.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Icon(Icons.Outlined.LockOpen, contentDescription = null, tint = p.stageAccent, modifier = Modifier.size(16.dp))
                            Text(
                                stringResource(R.string.session_reveal_password_box),
                                color = p.stageText,
                                style = MaterialTheme.typography.labelLarge,
                            )
                        }
                    }
                }
            }

            val reducedMotion = rememberN4ReducedMotion()
            AnimatedVisibility(
                visible = controlsVisible,
                enter = fadeIn(N4Motion.hudSlideTween(reducedMotion)) + slideInVertically(N4Motion.hudSlideTween(reducedMotion)) { -it / 2 },
                exit = fadeOut(N4Motion.hudSlideTween(reducedMotion)) + slideOutVertically(N4Motion.hudSlideTween(reducedMotion)) { -it / 2 },
                modifier = Modifier.align(Alignment.TopCenter),
            ) {
                Box(Modifier.onSizeChanged { topHudHeightPx = it.height }) {
                    SessionTopHud(viewModel = viewModel, onDisconnect = onExit)
                }
            }

            AnimatedVisibility(
                visible = controlsVisible,
                enter = fadeIn(N4Motion.hudSlideTween(reducedMotion)) + slideInVertically(N4Motion.hudSlideTween(reducedMotion)) { it / 2 },
                exit = fadeOut(N4Motion.hudSlideTween(reducedMotion)) + slideOutVertically(N4Motion.hudSlideTween(reducedMotion)) { it / 2 },
                modifier = Modifier.align(Alignment.BottomCenter),
            ) {
                // Measured so the landscape stage inset matches the real rail
                // height; the quick-key strip is part of that band.
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    modifier = Modifier.onSizeChanged { bottomRailHeightPx = it.height },
                ) {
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
                        isLandscape = effectiveLandscape,
                        rotationLocked = sessionOrientation == SessionOrientation.LOCKED,
                        hapticEnabled = appUiState.hapticFeedback,
                        onTogglePointerMode = { pointerMode = pointerMode.toggled() },
                        onToggleOrientation = {
                            sessionOrientation = sessionOrientation.toggled(effectiveLandscape)
                            dockTouchSeq++
                        },
                        onToggleRotationLock = {
                            sessionOrientation = sessionOrientation.withRotationLock(sessionOrientation != SessionOrientation.LOCKED)
                            dockTouchSeq++
                        },
                        onShowAllWindows = { engine?.triggerSystemAction(InputMappings.SYSTEM_ACTION_SHOW_ALL_WINDOWS) },
                        onShowDesktop = { engine?.triggerSystemAction(InputMappings.SYSTEM_ACTION_SHOW_DESKTOP) },
                        onLeftClick = { engine?.clickLast("left"); imeTap.onPrimaryTap(isTrackpad = true) },
                        onRightClick = { engine?.clickLast("right") },
                        onScrollUp = { delta -> engine?.wheel(delta) },
                        onScrollDown = { delta -> engine?.wheel(delta) },
                        onKeyboard = openSystemIme,
                        onFiles = {
                            controlsVisible = false
                            imeTap.clearPending()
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
                RemoteSystemImeHost(
                    engine = engine,
                    requestSeq = imeRequestSeq,
                    remoteScreenLocked = state.remoteScreenLocked,
                    onDismiss = {
                        imeTap.clearPending()
                        showInlineKeyboard = false
                    },
                )
            }

            if (waitingForVideo) {
                Row(
                    modifier = Modifier
                        .align(Alignment.Center)
                        .clip(CircleShape)
                        .background(p.stageSurface.copy(alpha = 0.94f))
                        .border(1.dp, p.stageBorder, CircleShape)
                        .padding(horizontal = 14.dp, vertical = 9.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    CircularProgressIndicator(Modifier.size(16.dp), color = p.stageAccent, strokeWidth = 2.dp)
                    Spacer(Modifier.width(9.dp))
                    Text(waitingText, color = p.stageText, style = MaterialTheme.typography.bodyMedium)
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
            onSelected = {
                engine?.selectMonitor(it)
                viewport.resetZoom()
                showMonitors = false
            },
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
            remoteHardwareEncoders = liveState.remoteHardwareEncoders,
            localHardwareDecodeCodecs = appUiState.hardwareDecodeCodecs,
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
            showEdgeMouseButtons = showEdgeMouseButtons,
            autoRotate = sessionOrientation.isAuto,
            onPointerModeChange = { pointerMode = it },
            onShowMouseButtonsChange = { showMouseButtons = it },
            onShowEdgeMouseButtonsChange = { showEdgeMouseButtons = it },
            onAutoRotateChange = { sessionOrientation = sessionOrientation.withAutoRotate(it, effectiveLandscape) },
            onDismiss = { showGestures = false },
        )
    }
}

@Composable
private fun VideoStage(
    engine: SessionEngine,
    viewport: SessionViewportState,
    targetFps: Int,
) {
    val context = LocalContext.current
    val eglBaseContext = engine.eglBaseContext ?: return
    val renderer = remember(engine) {
        TextureViewRenderer(context, useNativeZoomViewport = true).apply {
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
    Box(
        modifier = Modifier.fillMaxSize().clipToBounds(),
    ) {
        AndroidView(factory = { renderer }, modifier = Modifier.fillMaxSize())
    }
}

@Composable
private fun SessionZoomPill(
    viewport: SessionViewportState,
    stageSize: IntSize,
    controlsVisible: Boolean,
    modifier: Modifier = Modifier,
) {
    val p = LocalDeskPeerPalette.current
    val isZoomed by remember(viewport) { derivedStateOf { viewport.isZoomed } }
    if (!isZoomed && !controlsVisible) return
    val zoomTenths by remember(viewport) { derivedStateOf { viewport.zoomTenths } }
    val canZoomIn = zoomTenths < ((TouchGestureMath.MAX_ZOOM - 0.05f) * 10f).roundToInt()
    val zoomInDescription = stringResource(R.string.accessibility_zoom_in)
    val zoomOutDescription = stringResource(R.string.accessibility_zoom_out)
    val resetZoomDescription = stringResource(R.string.accessibility_reset_zoom)
    val zoomText = "${zoomTenths / 10f}x"
    Row(
        modifier = modifier
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
            .padding(end = 14.dp, bottom = if (controlsVisible) 132.dp else 18.dp)
            .clip(CircleShape)
            .background(p.stageSurface.copy(alpha = 0.94f))
            .border(1.dp, p.stageBorder, CircleShape)
            .padding(horizontal = 4.dp, vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(34.dp)
                .clip(CircleShape)
                .clickable(enabled = isZoomed) {
                    viewport.stepZoom(viewport.zoomScale - 0.5f, stageSize.width.toFloat(), stageSize.height.toFloat())
                }
                .semantics { contentDescription = zoomOutDescription },
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                Icons.Outlined.Remove,
                contentDescription = null,
                tint = if (isZoomed) p.stageText else p.stageMuted.copy(alpha = 0.45f),
                modifier = Modifier.size(16.dp),
            )
        }
        Box(
            modifier = Modifier
                .clip(CircleShape)
                .clickable {
                    viewport.stepZoom(if (viewport.isZoomed) 1f else 2f, stageSize.width.toFloat(), stageSize.height.toFloat())
                }
                .semantics { contentDescription = resetZoomDescription }
                .padding(horizontal = 8.dp, vertical = 6.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = zoomText,
                color = if (isZoomed) p.stageAccent else p.stageText,
                style = MaterialTheme.typography.labelMedium,
            )
        }
        Box(
            modifier = Modifier
                .size(34.dp)
                .clip(CircleShape)
                .clickable(enabled = canZoomIn) {
                    viewport.stepZoom(viewport.zoomScale + 0.5f, stageSize.width.toFloat(), stageSize.height.toFloat())
                }
                .semantics { contentDescription = zoomInDescription },
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                Icons.Outlined.Add,
                contentDescription = null,
                tint = if (canZoomIn) p.stageText else p.stageMuted.copy(alpha = 0.45f),
                modifier = Modifier.size(16.dp),
            )
        }
    }
}
@Composable
private fun SessionFloatingDock(
    stageSize: IntSize,
    anchor: DockAnchor,
    controlsVisible: Boolean,
    keyboardOpen: Boolean,
    keyboardAllowed: Boolean,
    dimmed: Boolean,
    onToggleControls: () -> Unit,
    onToggleKeyboard: () -> Unit,
    onAnchorChange: (Boolean, Float) -> Unit,
    onInteraction: () -> Unit,
) {
    val p = LocalDeskPeerPalette.current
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
    val reduced = rememberN4ReducedMotion()
    val isDragging = dragOffset != null
    val animX by animateFloatAsState(
        targetValue = (dragOffset ?: snappedTarget).xPx,
        animationSpec = if (isDragging) snap() else N4Motion.dockSnapSpring(reduced),
        label = "floatingDockX",
    )
    val animY by animateFloatAsState(
        targetValue = (dragOffset ?: snappedTarget).yPx,
        animationSpec = if (isDragging) snap() else N4Motion.dockSnapSpring(reduced),
        label = "floatingDockY",
    )
    val dockAlpha by animateFloatAsState(
        targetValue = if (dimmed && !isDragging) 0.78f else 1f,
        animationSpec = N4Motion.feedbackTween(reduced),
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
    val keyboardDesc = stringResource(if (keyboardOpen) R.string.keyboard_inline_hide else R.string.session_dock_keyboard)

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
        color = p.stageSurface.copy(alpha = 0.94f),
        shadowElevation = 8.dp,
    ) {
        Column(
            modifier = Modifier
                .border(1.5.dp, if (controlsVisible) p.stageAccent else p.stageBorder, RoundedCornerShape(26.dp))
                .padding(horizontal = 3.dp, vertical = 5.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Box(
                Modifier
                    .padding(bottom = 3.dp)
                    .size(width = 16.dp, height = 3.dp)
                    .clip(CircleShape)
                    .background(p.stageMuted.copy(alpha = 0.65f)),
            )
            Box(
                modifier = Modifier
                    .size(44.dp)
                    .clip(CircleShape)
                    .background(if (controlsVisible) p.stageAccent.copy(alpha = 0.16f) else Color.Transparent)
                    .clickable(role = Role.Button, onClick = onToggleControls)
                    .semantics { contentDescription = menuDesc },
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = if (controlsVisible) Icons.Outlined.Close else Icons.Outlined.Tune,
                    contentDescription = null,
                    tint = p.stageAccent,
                    modifier = Modifier.size(21.dp),
                )
            }
            if (keyboardAllowed) {
                HorizontalDivider(
                    modifier = Modifier.width(26.dp).padding(vertical = 3.dp),
                    thickness = 1.dp,
                    color = p.stageBorder,
                )
                Box(
                    modifier = Modifier
                        .size(44.dp)
                        .clip(CircleShape)
                        .background(if (keyboardOpen) p.stageAccent.copy(alpha = 0.16f) else Color.Transparent)
                        .clickable(role = Role.Button, onClick = onToggleKeyboard)
                        .semantics { contentDescription = keyboardDesc },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = if (keyboardOpen) Icons.Outlined.KeyboardHide else Icons.Outlined.Keyboard,
                        contentDescription = null,
                        tint = p.stageAccent,
                        modifier = Modifier.size(21.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun SessionTopHud(viewModel: AppViewModel, onDisconnect: () -> Unit) {
    val p = LocalDeskPeerPalette.current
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
            .background(p.stageSurface.copy(alpha = 0.96f))
            .border(1.dp, p.stageBorder, RoundedCornerShape(18.dp))
            .padding(horizontal = 13.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(
                current.targetName,
                color = p.stageText,
                style = MaterialTheme.typography.titleMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                "$codec · $stats",
                color = p.stageMuted,
                style = MaterialTheme.typography.labelMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            current.warning?.takeIf { it.isNotBlank() }?.let { warning ->
                Text(
                    warning,
                    color = p.stageAccent,
                    style = MaterialTheme.typography.labelMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Spacer(Modifier.width(8.dp))
        Row(
            modifier = Modifier.clip(CircleShape).background(p.stageRaised).padding(horizontal = 9.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                Modifier.size(5.dp).clip(CircleShape).background(
                    if (path == stringResource(R.string.session_turn)) p.stageDanger else p.stageAccent,
                ),
            )
            Spacer(Modifier.width(5.dp))
            Text(
                text = if (current.rttMs != null) {
                    stringResource(R.string.session_path_format, path, current.rttMs)
                } else {
                    path
                },
                color = p.stageText,
                style = MaterialTheme.typography.labelMedium,
                maxLines = 1,
                softWrap = false,
            )
        }
        if (!current.permissions.mouse || !current.permissions.keyboard) {
            Spacer(Modifier.width(8.dp))
            Row(
                Modifier.clip(CircleShape).background(p.stageRaised).padding(horizontal = 9.dp, vertical = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(Icons.Outlined.Visibility, contentDescription = null, tint = p.stageMuted, modifier = Modifier.size(14.dp))
                Spacer(Modifier.width(5.dp))
                Text(
                    stringResource(R.string.session_view_only),
                    color = p.stageMuted,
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
                .background(p.stageDanger.copy(alpha = 0.13f))
                .clickable(onClick = onDisconnect),
            contentAlignment = Alignment.Center,
        ) {
            Icon(Icons.Outlined.PowerSettingsNew, contentDescription = stringResource(R.string.session_disconnect), tint = p.stageDanger, modifier = Modifier.size(19.dp))
        }
    }
}

@Composable
private fun SessionToolRail(
    state: SessionChromeState,
    pointerMode: PointerControlMode,
    isLandscape: Boolean,
    rotationLocked: Boolean,
    hapticEnabled: Boolean,
    onTogglePointerMode: () -> Unit,
    onToggleOrientation: () -> Unit,
    onToggleRotationLock: () -> Unit,
    onShowAllWindows: () -> Unit,
    onShowDesktop: () -> Unit,
    onLeftClick: () -> Unit,
    onRightClick: () -> Unit,
    onScrollUp: (Int) -> Unit,
    onScrollDown: (Int) -> Unit,
    onKeyboard: () -> Unit,
    onFiles: () -> Unit,
    onMonitor: () -> Unit,
    onQuality: () -> Unit,
    onGestures: () -> Unit,
    onDisconnect: () -> Unit,
) {
    val orientationStateDesc = stringResource(
        if (isLandscape) R.string.session_orientation_landscape else R.string.session_orientation_portrait,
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
            selected = isLandscape,
            accessibilityLabel = stringResource(R.string.accessibility_rotate_screen),
            stateText = orientationStateDesc,
            onClick = onToggleOrientation,
        )
        HudTool(
            icon = if (rotationLocked) Icons.Outlined.Lock else Icons.Outlined.LockOpen,
            label = stringResource(
                if (rotationLocked) R.string.session_tool_unlock_rotation else R.string.session_tool_lock_rotation,
            ),
            selected = rotationLocked,
            accessibilityLabel = stringResource(
                if (rotationLocked) R.string.session_tool_unlock_rotation else R.string.session_tool_lock_rotation,
            ),
            stateText = if (rotationLocked) stringResource(R.string.session_orientation_locked) else null,
            onClick = onToggleRotationLock,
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
        HudHoldScrollTool(
            icon = Icons.Outlined.KeyboardArrowUp,
            direction = 1,
            enabled = state.permissions.mouse,
            hapticEnabled = hapticEnabled,
            accessibilityLabel = stringResource(R.string.session_tool_scroll_up),
            onScrollDelta = onScrollUp,
        )
        HudHoldScrollTool(
            icon = Icons.Outlined.KeyboardArrowDown,
            direction = -1,
            enabled = state.permissions.mouse,
            hapticEnabled = hapticEnabled,
            accessibilityLabel = stringResource(R.string.session_tool_scroll_down),
            onScrollDelta = onScrollDown,
        )
        HudTool(Icons.Outlined.Monitor, stringResource(R.string.session_tool_monitor), enabled = state.monitors.size > 1, onClick = onMonitor)
        HudTool(Icons.Outlined.Tune, stringResource(R.string.session_tool_quality), onClick = onQuality)
        HudTool(Icons.AutoMirrored.Outlined.HelpOutline, stringResource(R.string.session_tool_gestures), onClick = onGestures)
        HudTool(Icons.Outlined.Close, stringResource(R.string.session_tool_disconnect), danger = true, onClick = onDisconnect)
    }
}

@Composable
private fun ShortcutKeyPill(label: String, onClick: () -> Unit) {
    val p = LocalDeskPeerPalette.current
    Box(
        modifier = Modifier
            .clip(CircleShape)
            .background(p.stageSurface.copy(alpha = 0.94f))
            .border(1.dp, p.stageBorder, CircleShape)
            .clickable(onClick = onClick)
            .padding(horizontal = 11.dp, vertical = 6.dp),
    ) {
        Text(label, color = p.stageText, style = MaterialTheme.typography.labelMedium)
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
    val p = LocalDeskPeerPalette.current
    val color = when {
        !enabled -> p.stageMuted.copy(alpha = 0.44f)
        danger -> p.stageDanger
        selected -> p.stageAccentText
        else -> p.stageText
    }
    Column(
        modifier = Modifier
            .defaultMinSize(minWidth = 48.dp, minHeight = 56.dp)
            .clip(RoundedCornerShape(15.dp))
            .background(if (selected) p.stageAccent else p.stageSurface.copy(alpha = 0.95f))
            .border(1.dp, if (selected) p.stageAccent else p.stageBorder, RoundedCornerShape(15.dp))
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
private fun HudHoldScrollTool(
    icon: ImageVector,
    direction: Int,
    enabled: Boolean,
    hapticEnabled: Boolean,
    accessibilityLabel: String,
    onScrollDelta: (Int) -> Unit,
) {
    val p = LocalDeskPeerPalette.current
    val haptic = LocalHapticFeedback.current
    val scope = rememberCoroutineScope()
    val latestOnScrollDelta by rememberUpdatedState(onScrollDelta)
    val latestHaptic by rememberUpdatedState(hapticEnabled)
    var holding by remember { mutableStateOf(false) }

    val color = when {
        !enabled -> p.stageMuted.copy(alpha = 0.44f)
        holding -> p.stageAccentText
        else -> p.stageText
    }
    val shape = RoundedCornerShape(15.dp)

    Column(
        modifier = Modifier
            .defaultMinSize(minWidth = 48.dp, minHeight = 56.dp)
            .clip(shape)
            .background(if (holding && enabled) p.stageAccent else p.stageSurface.copy(alpha = 0.95f))
            .border(1.dp, if (holding && enabled) p.stageAccent else p.stageBorder, shape)
            .pointerInput(enabled, direction) {
                if (!enabled) return@pointerInput
                val exitSlopPx = 24.dp.toPx()
                awaitEachGesture {
                    val down = awaitFirstDown(requireUnconsumed = false)
                    val startPos = down.position
                    var movedBeforeHold = false
                    var holdFired = false
                    val holdJob = scope.launch {
                        delay(ScrollHoldPolicy.INITIAL_DELAY_MS)
                        holdFired = true
                        holding = true
                        if (latestHaptic) haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                        var tick = 0
                        while (true) {
                            latestOnScrollDelta(ScrollHoldPolicy.repeatDelta(direction, tick))
                            tick++
                            delay(ScrollHoldPolicy.REPEAT_INTERVAL_MS)
                        }
                    }
                    try {
                        while (true) {
                            val event = awaitPointerEvent()
                            val change = event.changes.firstOrNull { it.id == down.id } ?: break
                            if (!change.pressed) break
                            if (!holdFired) {
                                // Yield immediately to parent horizontalScroll if finger moves or parent consumes.
                                val dist = hypot(change.position.x - startPos.x, change.position.y - startPos.y)
                                if (change.isConsumed || dist > viewConfiguration.touchSlop) {
                                    movedBeforeHold = true
                                    holdJob.cancel()
                                    break
                                }
                            } else {
                                change.consume()
                                val outOfBounds =
                                    change.position.x < -exitSlopPx ||
                                        change.position.x > size.width + exitSlopPx ||
                                        change.position.y < -exitSlopPx ||
                                        change.position.y > size.height + exitSlopPx
                                if (outOfBounds) {
                                    holdJob.cancel()
                                    break
                                }
                            }
                        }
                    } finally {
                        holdJob.cancel()
                        holding = false
                    }
                    if (!holdFired && !movedBeforeHold) {
                        latestOnScrollDelta(direction * ScrollHoldPolicy.TAP_DELTA)
                    }
                }
            }
            .semantics {
                role = Role.Button
                contentDescription = accessibilityLabel
                if (enabled) {
                    onClick(label = accessibilityLabel) {
                        latestOnScrollDelta(direction * ScrollHoldPolicy.TAP_DELTA)
                        true
                    }
                }
            }
            .padding(horizontal = 12.dp, vertical = 8.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Icon(icon, contentDescription = null, tint = color, modifier = Modifier.size(19.dp))
    }
}

@Composable
private fun SessionConnectionStage(state: SessionChromeState) {
    val p = LocalDeskPeerPalette.current
    Box(Modifier.fillMaxSize().background(p.stageBlack)) {
        Column(
            modifier = Modifier.fillMaxSize().padding(32.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            CircularProgressIndicator(color = p.stageAccent, strokeWidth = 2.dp, modifier = Modifier.size(26.dp))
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
                    SessionPhase.NEGOTIATING -> stringResource(
                        when {
                            state.filesMode -> R.string.files_session_negotiating_title
                            state.agentMode -> R.string.agent_session_negotiating_title
                            state.shellMode -> R.string.shell_session_negotiating_title
                            else -> R.string.session_negotiating_title
                        },
                    )
                    else -> stringResource(R.string.session_preparing)
                },
                color = p.stageText,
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
                color = p.stageMuted,
                style = MaterialTheme.typography.bodyLarge,
                textAlign = TextAlign.Center,
                modifier = Modifier.widthIn(max = 520.dp),
            )
            if (state.phase == SessionPhase.NEGOTIATING && state.statusDetail.isNotBlank()) {
                Spacer(Modifier.height(10.dp))
                Text(
                    text = state.statusDetail,
                    color = p.stageMuted.copy(alpha = 0.85f),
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
    val p = LocalDeskPeerPalette.current
    Box(
        Modifier.fillMaxSize().background(p.videoCanvasBg.copy(alpha = 0.62f)),
        contentAlignment = Alignment.Center,
    ) {
        val shape = RoundedCornerShape(18.dp)
        Surface(
            modifier = Modifier.widthIn(max = 520.dp).padding(24.dp).clip(shape).border(1.dp, p.stageBorder, shape),
            color = p.stageSurface,
            contentColor = p.stageText,
            shape = shape,
        ) {
            Column(Modifier.padding(24.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(
                    Modifier.size(50.dp).clip(RoundedCornerShape(16.dp)).background(
                        if (state.phase == SessionPhase.ERROR) p.stageDanger.copy(alpha = 0.14f) else p.stageAccent.copy(alpha = 0.12f),
                    ),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        if (state.phase == SessionPhase.ERROR) Icons.Outlined.ErrorOutline else Icons.Outlined.CheckCircle,
                        contentDescription = null,
                        tint = if (state.phase == SessionPhase.ERROR) p.stageDanger else p.stageAccent,
                        modifier = Modifier.size(26.dp),
                    )
                }
                Spacer(Modifier.width(14.dp))
                Column {
                    Text(
                        if (state.phase == SessionPhase.ERROR) stringResource(R.string.session_error_title) else stringResource(R.string.session_ended_title),
                        color = p.stageText,
                        style = MaterialTheme.typography.headlineMedium,
                    )
                    Spacer(Modifier.height(4.dp))
                    Text("DeskPeer", color = p.stageMuted, style = MaterialTheme.typography.labelMedium)
                }
            }
            Spacer(Modifier.height(18.dp))
            Text(
                state.error ?: state.statusDetail,
                color = p.stageMuted,
                style = MaterialTheme.typography.bodyLarge,
                modifier = if (state.phase == SessionPhase.ERROR) {
                    Modifier.semantics { liveRegion = LiveRegionMode.Assertive }
                } else {
                    Modifier
                },
            )
            Spacer(Modifier.height(22.dp))
            if (state.phase == SessionPhase.ERROR && state.canRetryWithTurn) {
                DesignButton(
                    label = stringResource(R.string.session_retry_turn),
                    onClick = onRetryWithTurn,
                    icon = Icons.Outlined.Refresh,
                )
                Spacer(Modifier.height(10.dp))
                DesignButton(variant = DesignButtonVariant.Secondary,
                    label = stringResource(R.string.session_return),
                    onClick = onExit,
                    icon = Icons.AutoMirrored.Outlined.ArrowBack,
                )
            } else {
                DesignButton(
                    label = stringResource(R.string.session_return),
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
