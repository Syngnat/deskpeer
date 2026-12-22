package top.syngnat.deskpeer.ui.components

import android.os.SystemClock
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.ime
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import top.syngnat.deskpeer.core.session.AutoImeDecision
import top.syngnat.deskpeer.core.session.RemoteImeAutoTrigger
import top.syngnat.deskpeer.core.session.SessionEngine
import top.syngnat.deskpeer.core.session.TouchGestureMath

/**
 * Headless system IME bridge mounted while typing into a remote desktop.
 *
 * Intentionally renders no bottom PC-key accessory strip so neither the remote
 * input field nor floating Android IMEs are occluded. Docked IME dismissal is
 * synced via the `WindowInsets.ime` visible -> hidden edge; floating IMEs (which
 * report zero IME inset) stay open until dismissed via Back or the floating dock
 * and can always be re-summoned by incrementing [requestSeq].
 */
private const val IME_DISMISS_DEBOUNCE_MS = 250L

@Composable
fun RemoteSystemImeHost(
    engine: SessionEngine,
    requestSeq: Int,
    remoteScreenLocked: Boolean,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val density = LocalDensity.current
    val imeVisible = WindowInsets.ime.getBottom(density) > 0
    var wasImeVisible by remember { mutableStateOf(false) }
    val latestOnDismiss by rememberUpdatedState(onDismiss)

    LaunchedEffect(requestSeq) {
        wasImeVisible = false
    }
    LaunchedEffect(imeVisible, requestSeq) {
        if (imeVisible) {
            wasImeVisible = true
        } else if (wasImeVisible) {
            // Brief grace window prevents transient 0-inset frames during IME
            // switching (e.g. Doubao <-> WeChat/Sogou/System) or restartInput
            // from tearing down the IME bridge mid-switch.
            delay(IME_DISMISS_DEBOUNCE_MS)
            wasImeVisible = false
            latestOnDismiss()
        }
    }

    SystemImeHost(
        hasActiveModifiers = { false },
        modifiersLatched = false,
        directInput = remoteScreenLocked,
        requestSeq = requestSeq,
        onLiveAction = { action ->
            action.textToSend?.let { engine.sendText(it) }
            if (action.sendEnter) {
                engine.sendSpecialKey("enter")
            }
        },
        onSpecialKey = { key -> engine.sendSpecialKey(key) },
        onDismissByBack = { latestOnDismiss() },
        modifier = modifier,
    )
}

class RemoteImeTapController internal constructor(
    private val trigger: RemoteImeAutoTrigger,
    private val scope: CoroutineScope,
    private val getEnabled: () -> Boolean,
    private val getCursorShape: () -> String,
    private val getRttMs: () -> Int?,
    private val onOpenIme: () -> Unit,
) {
    private var confirmJob: Job? = null

    fun onPrimaryTap(
        tapX: Double? = null,
        tapY: Double? = null,
        prevCursorX: Double? = null,
        prevCursorY: Double? = null,
        isTrackpad: Boolean = false,
    ) {
        if (!getEnabled()) return
        confirmJob?.cancel()
        when (
            val decision = trigger.onPrimaryTap(
                nowMs = SystemClock.uptimeMillis(),
                isTrackpad = isTrackpad,
                currentCursorShape = getCursorShape(),
                tapX = tapX,
                tapY = tapY,
                prevCursorX = prevCursorX,
                prevCursorY = prevCursorY,
                rttMs = getRttMs(),
            )
        ) {
            AutoImeDecision.None -> Unit
            AutoImeDecision.OpenNow -> onOpenIme()
            is AutoImeDecision.WaitConfirm -> {
                confirmJob = scope.launch {
                    delay(decision.delayMs)
                    if (
                        getEnabled() &&
                        trigger.onConfirmTimeout(decision.token, getCursorShape()) == AutoImeDecision.OpenNow
                    ) {
                        onOpenIme()
                    }
                }
            }
        }
    }

    fun onCursorShapeChanged(shape: String) {
        if (!getEnabled()) return
        if (trigger.onCursorShapeChanged(shape, SystemClock.uptimeMillis()) == AutoImeDecision.OpenNow) {
            confirmJob?.cancel()
            onOpenIme()
        }
    }

    fun onTextInputFocusConfirmed() {
        if (!getEnabled()) return
        if (trigger.onTextInputFocus(focused = true, nowMs = SystemClock.uptimeMillis()) == AutoImeDecision.OpenNow) {
            confirmJob?.cancel()
            onOpenIme()
        }
    }

    fun clearPending() {
        confirmJob?.cancel()
        trigger.clearPending()
    }
}

@Composable
fun rememberRemoteImeTapHandler(
    enabled: Boolean,
    remoteCursorShape: String,
    remoteTextInputFocusSeq: Long = 0L,
    getRttMs: () -> Int?,
    onOpenIme: () -> Unit,
): RemoteImeTapController {
    val scope = rememberCoroutineScope()
    val latestEnabled by rememberUpdatedState(enabled)
    val latestShape by rememberUpdatedState(remoteCursorShape)
    val latestGetRtt by rememberUpdatedState(getRttMs)
    val latestOnOpen by rememberUpdatedState(onOpenIme)
    val controller = remember(scope) {
        RemoteImeTapController(
            trigger = RemoteImeAutoTrigger(),
            scope = scope,
            getEnabled = { latestEnabled },
            getCursorShape = { latestShape },
            getRttMs = { latestGetRtt() },
            onOpenIme = { latestOnOpen() },
        )
    }
    LaunchedEffect(remoteCursorShape, enabled) {
        if (enabled) {
            controller.onCursorShapeChanged(remoteCursorShape)
        } else {
            controller.clearPending()
        }
    }
    LaunchedEffect(remoteTextInputFocusSeq) {
        if (remoteTextInputFocusSeq > 0L && latestEnabled) {
            controller.onTextInputFocusConfirmed()
        }
    }
    DisposableEffect(controller) {
        onDispose { controller.clearPending() }
    }
    return controller
}

/**
 * Keeps the tapped remote input box visible above docked Android IMEs by lifting
 * [viewport] vertically while `WindowInsets.ime` overlaps the video stage.
 * Floating IMEs report 0 IME inset and automatically keep lift at 0.
 */
@Composable
fun SyncKeyboardViewportLift(
    viewport: SessionViewportState,
    stageSize: IntSize,
    remoteWidth: Int,
    remoteHeight: Int,
    remoteScreenLocked: Boolean = false,
    targetPlatform: String = "unknown",
) {
    val density = LocalDensity.current
    val imeBottomPx = WindowInsets.ime.getBottom(density).toFloat()

    DisposableEffect(viewport) {
        onDispose { viewport.updateKeyboardLift(0f) }
    }

    if (imeBottomPx <= 1f) {
        LaunchedEffect(viewport) { viewport.updateKeyboardLift(0f) }
        return
    }

    val cursorY = TouchGestureMath.effectiveKeyboardFocusNormY(
        cursorNormY = viewport.virtualCursor.y,
        remoteScreenLocked = remoteScreenLocked,
        targetPlatform = targetPlatform,
    )
    val zoom = viewport.zoomScale
    val panY = viewport.panOffset.y

    LaunchedEffect(imeBottomPx, stageSize, remoteWidth, remoteHeight, cursorY, zoom, panY) {
        val lift = TouchGestureMath.computeKeyboardViewportLift(
            viewWidth = stageSize.width.toFloat(),
            viewHeight = stageSize.height.toFloat(),
            remoteWidth = remoteWidth,
            remoteHeight = remoteHeight,
            zoomScale = zoom,
            panY = panY,
            cursorNormY = cursorY,
            keyboardOverlapPx = imeBottomPx,
        )
        viewport.updateKeyboardLift(lift)
    }
}
