package top.syngnat.deskpeer.ui.components

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.os.Build
import android.view.KeyEvent
import android.view.Window
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import android.view.inputmethod.InputConnectionWrapper
import android.view.inputmethod.InputMethodManager
import android.view.inputmethod.TextAttribute
import android.widget.EditText
import androidx.annotation.RequiresApi
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import top.syngnat.deskpeer.core.session.ImeConnectionState
import top.syngnat.deskpeer.core.session.ImePassthroughKeyTracker
import top.syngnat.deskpeer.core.session.LiveInputAction
import top.syngnat.deskpeer.core.session.RemoteImeInputPolicy
import top.syngnat.deskpeer.core.session.RemoteImeKeyEventMapper
import top.syngnat.deskpeer.core.session.RemoteImeReplaceTextPolicy

/**
 * Transparent native Android EditText that connects directly to the user's
 * configured default system IME (Gboard, Doubao, Sogou, WeChat IME, etc.)
 * without rendering any custom DeskPeer keyboard or text box.
 */
class RemoteImeEditText(context: Context) : EditText(context) {
    var hasActiveModifiers: () -> Boolean = { false }
    var onLiveAction: (LiveInputAction) -> Unit = {}
    var onSpecialKey: (String) -> Unit = {}
    var onImeDismissedByBack: () -> Unit = {}

    private val imeState = ImeConnectionState()
    private val passthroughKeys = ImePassthroughKeyTracker()
    private var modifiersLatched = false
    private var directInput = false
    private var pendingShow = false
    private var pendingShowRunnable: Runnable? = null
    private var pendingRetryRunnable: Runnable? = null

    init {
        isFocusable = true
        isFocusableInTouchMode = true
        isSingleLine = true
        background = null
        // Keep alpha faintly non-zero so Android OEM IME frameworks (ColorOS,
        // HyperOS, OriginOS, HarmonyOS) do not discard focus/showSoftInput on a
        // completely invisible 0-alpha EditText.
        alpha = 0.01f
        isCursorVisible = false
        setPadding(0, 0, 0, 0)
        inputType = RemoteImeInputPolicy.inputType(modifiersLatched = false, directInput = false)
        imeOptions = RemoteImeInputPolicy.imeOptions(modifiersLatched = false, directInput = false)
    }

    /**
     * Updates whether the IME runs in candidate-free direct mode (latched
     * modifiers or Direct/password toggle) vs normal Pinyin composition.
     */
    fun setInputModes(modifiersLatched: Boolean, directInput: Boolean) {
        if (this.modifiersLatched == modifiersLatched && this.directInput == directInput) return
        val wasRaw = RemoteImeInputPolicy.isRawKeyMode(this.modifiersLatched, this.directInput)
        this.modifiersLatched = modifiersLatched
        this.directInput = directInput
        val nowRaw = RemoteImeInputPolicy.isRawKeyMode(modifiersLatched, directInput)
        if (wasRaw == nowRaw) return
        imeState.reset()
        passthroughKeys.clear()
        editableText?.clear()
        imeOptions = RemoteImeInputPolicy.imeOptions(modifiersLatched, directInput)
        // TextView.setInputType restarts the active InputConnection itself.
        inputType = RemoteImeInputPolicy.inputType(modifiersLatched, directInput)
    }

    private fun clearEditableAndSyncIme(restartInput: Boolean) {
        editableText?.clear()
        val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as? InputMethodManager ?: return
        imm.updateSelection(this, 0, 0, -1, -1)
        if (restartInput) {
            imm.restartInput(this)
        }
    }

    override fun onCreateInputConnection(outAttrs: EditorInfo): InputConnection? {
        val base = super.onCreateInputConnection(outAttrs) ?: return null
        passthroughKeys.clear()
        outAttrs.inputType = RemoteImeInputPolicy.inputType(modifiersLatched, directInput)
        outAttrs.imeOptions = RemoteImeInputPolicy.imeOptions(modifiersLatched, directInput)
        return object : InputConnectionWrapper(base, true) {
            override fun setComposingRegion(start: Int, end: Int): Boolean {
                // Keep flushed text cleared so IMEs cannot re-open candidates over
                // already-transmitted password characters.
                return true
            }

            @RequiresApi(Build.VERSION_CODES.TIRAMISU)
            override fun setComposingRegion(
                start: Int,
                end: Int,
                textAttribute: TextAttribute?,
            ): Boolean {
                return true
            }

            override fun setComposingText(text: CharSequence?, newCursorPosition: Int): Boolean {
                val shortcut = imeState.onSetComposingText(text, hasActiveModifiers())
                if (shortcut != null) {
                    // Latched modifier + composed letter: fire now and drop the composition,
                    // because many IMEs never commit a lone composing character.
                    onLiveAction(shortcut)
                    super.setComposingText("", 1)
                    val ok = super.finishComposingText()
                    clearEditableAndSyncIme(restartInput = true)
                    return ok
                }
                return super.setComposingText(text, newCursorPosition)
            }

            @RequiresApi(Build.VERSION_CODES.TIRAMISU)
            override fun setComposingText(
                text: CharSequence,
                newCursorPosition: Int,
                textAttribute: TextAttribute?,
            ): Boolean {
                // InputConnectionWrapper's API 33 overload delegates directly to mTarget,
                // bypassing our 2-arg override unless explicitly intercepted here.
                val shortcut = imeState.onSetComposingText(text, hasActiveModifiers())
                if (shortcut != null) {
                    onLiveAction(shortcut)
                    super.setComposingText("", 1)
                    val ok = super.finishComposingText()
                    clearEditableAndSyncIme(restartInput = true)
                    return ok
                }
                return super.setComposingText(text, newCursorPosition, textAttribute)
            }

            override fun commitText(text: CharSequence?, newCursorPosition: Int): Boolean {
                val action = imeState.onCommitText(text, hasActiveModifiers())
                if (action.textToSend != null || action.shortcutKey != null || action.sendEnter) {
                    onLiveAction(action)
                }
                // Replace active composing span cleanly and keep editable empty so
                // predictive bars cannot linger over already-sent characters.
                val ok = super.commitText("", 1)
                clearEditableAndSyncIme(restartInput = false)
                return ok
            }

            @RequiresApi(Build.VERSION_CODES.TIRAMISU)
            override fun commitText(
                text: CharSequence,
                newCursorPosition: Int,
                textAttribute: TextAttribute?,
            ): Boolean {
                return commitText(text, newCursorPosition)
            }

            @RequiresApi(Build.VERSION_CODES.UPSIDE_DOWN_CAKE)
            override fun replaceText(
                start: Int,
                end: Int,
                text: CharSequence,
                newCursorPosition: Int,
                textAttribute: TextAttribute?,
            ): Boolean {
                // Android 14+ IMEs may commit, autocorrect, or delete text via replaceText.
                val backspaces = RemoteImeReplaceTextPolicy.backspaceCountForEmptyReplace(
                    start = start,
                    end = end,
                    text = text,
                    isComposing = imeState.isComposing(),
                    editableHasText = editableText?.isNotEmpty() == true,
                    imeState = imeState,
                )
                if (backspaces > 0) {
                    repeat(backspaces) { onSpecialKey("backspace") }
                    return true
                }
                return commitText(text, newCursorPosition)
            }

            override fun finishComposingText(): Boolean {
                val action = imeState.onFinishComposingText(hasActiveModifiers())
                val restartIme = RemoteImeInputPolicy.shouldRestartImeAfterFinish(action)
                if (action != null && (action.textToSend != null || action.shortcutKey != null || action.sendEnter)) {
                    onLiveAction(action)
                    super.setComposingText("", 1)
                }
                val ok = super.finishComposingText()
                if (restartIme) {
                    clearEditableAndSyncIme(restartInput = true)
                }
                return ok
            }

            override fun deleteSurroundingText(beforeLength: Int, afterLength: Int): Boolean {
                if (imeState.isComposing() || (editableText?.isNotEmpty() == true)) {
                    return super.deleteSurroundingText(beforeLength, afterLength)
                }
                val count = imeState.onDeleteSurrounding(beforeLength)
                repeat(count) { onSpecialKey("backspace") }
                return true
            }

            override fun deleteSurroundingTextInCodePoints(beforeLength: Int, afterLength: Int): Boolean {
                if (imeState.isComposing() || (editableText?.isNotEmpty() == true)) {
                    return super.deleteSurroundingTextInCodePoints(beforeLength, afterLength)
                }
                val count = imeState.onDeleteSurrounding(beforeLength)
                repeat(count) { onSpecialKey("backspace") }
                return true
            }

            override fun sendKeyEvent(event: KeyEvent): Boolean {
                if (imeState.isComposing()) {
                    passthroughKeys.record(event.eventTime, event.action, event.keyCode)
                    return super.sendKeyEvent(event)
                }
                if (handleRemoteKeyEvent(event)) {
                    return true
                }
                passthroughKeys.record(event.eventTime, event.action, event.keyCode)
                return super.sendKeyEvent(event)
            }

            override fun performEditorAction(editorAction: Int): Boolean {
                if (!imeState.isComposing()) {
                    onSpecialKey("enter")
                    return true
                }
                finishComposingText()
                return true
            }
        }
    }

    @Suppress("DEPRECATION")
    private fun handleRemoteKeyEvent(event: KeyEvent): Boolean {
        val result = RemoteImeKeyEventMapper.mapKeyEvent(
            action = event.action,
            keyCode = event.keyCode,
            unicodeChar = event.unicodeChar,
            characters = event.characters,
            repeatCount = event.repeatCount,
            isShiftPressed = event.isShiftPressed,
            isCapsLockOn = event.isCapsLockOn,
            hasActiveModifiers = hasActiveModifiers(),
            imeState = imeState,
            isCtrlPressed = event.isCtrlPressed,
            isAltPressed = event.isAltPressed,
            isMetaPressed = event.isMetaPressed,
        )
        if (!result.handled) {
            return false
        }
        result.specialKey?.let { key ->
            repeat(result.repeatCount) { onSpecialKey(key) }
        }
        result.liveAction?.let { action ->
            if (action.textToSend != null || action.shortcutKey != null || action.sendEnter) {
                repeat(result.repeatCount) { onLiveAction(action) }
            }
        }
        if (editableText?.isNotEmpty() == true) {
            clearEditableAndSyncIme(restartInput = false)
        }
        return true
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent?): Boolean {
        if (event != null && passthroughKeys.consume(event.eventTime, event.action, keyCode)) {
            return super.onKeyDown(keyCode, event)
        }
        if (event != null && keyCode != KeyEvent.KEYCODE_BACK && !imeState.isComposing() && handleRemoteKeyEvent(event)) {
            return true
        }
        return super.onKeyDown(keyCode, event)
    }

    override fun onKeyUp(keyCode: Int, event: KeyEvent?): Boolean {
        if (event != null && passthroughKeys.consume(event.eventTime, event.action, keyCode)) {
            return super.onKeyUp(keyCode, event)
        }
        if (event != null && keyCode != KeyEvent.KEYCODE_BACK && !imeState.isComposing() && handleRemoteKeyEvent(event)) {
            return true
        }
        return super.onKeyUp(keyCode, event)
    }

    @Suppress("DEPRECATION")
    override fun onKeyMultiple(keyCode: Int, repeatCount: Int, event: KeyEvent?): Boolean {
        if (event != null && passthroughKeys.consume(event.eventTime, event.action, keyCode)) {
            return super.onKeyMultiple(keyCode, repeatCount, event)
        }
        if (event != null && keyCode != KeyEvent.KEYCODE_BACK && !imeState.isComposing() && handleRemoteKeyEvent(event)) {
            return true
        }
        return super.onKeyMultiple(keyCode, repeatCount, event)
    }

    override fun onKeyPreIme(keyCode: Int, event: KeyEvent?): Boolean {
        if (keyCode == KeyEvent.KEYCODE_BACK && event?.action == KeyEvent.ACTION_UP) {
            onImeDismissedByBack()
        }
        return super.onKeyPreIme(keyCode, event)
    }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        if (pendingShow) {
            scheduleShowPass()
        }
    }

    override fun onWindowFocusChanged(hasWindowFocus: Boolean) {
        super.onWindowFocusChanged(hasWindowFocus)
        if (hasWindowFocus && pendingShow) {
            scheduleShowPass()
        }
    }

    override fun onDetachedFromWindow() {
        pendingShow = false
        cancelPendingShow()
        super.onDetachedFromWindow()
    }

    private fun cancelPendingShow() {
        pendingShowRunnable?.let { removeCallbacks(it) }
        pendingShowRunnable = null
        pendingRetryRunnable?.let { removeCallbacks(it) }
        pendingRetryRunnable = null
    }

    private fun findActivityWindow(): Window? {
        var ctx: Context? = context
        while (ctx is ContextWrapper) {
            if (ctx is Activity) return ctx.window
            ctx = ctx.baseContext
        }
        return (ctx as? Activity)?.window
    }

    private fun performShowSoftInput(): Boolean {
        if (!isAttachedToWindow) return false
        requestFocus()
        val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as? InputMethodManager
        if (imm != null && !imm.isActive(this)) {
            imm.restartInput(this)
        }
        val immShown = imm != null && (
            imm.showSoftInput(this, 0) ||
                imm.showSoftInput(this, InputMethodManager.SHOW_IMPLICIT)
            )
        // Also invoke WindowInsetsControllerCompat (Android 11+ official IME show
        // path) so system & third-party IMEs open reliably even when legacy
        // showSoftInput returns false during focus handoff.
        findActivityWindow()?.let { window ->
            WindowCompat.getInsetsController(window, this).show(WindowInsetsCompat.Type.ime())
        }
        if (immShown && imm.isActive(this) && hasWindowFocus()) {
            pendingShow = false
            return true
        }
        return false
    }

    private fun scheduleShowPass() {
        cancelPendingShow()
        val showNow = Runnable {
            val settled = performShowSoftInput()
            if (!settled && isAttachedToWindow && pendingShow) {
                val retry = Runnable {
                    if (isAttachedToWindow && pendingShow) {
                        performShowSoftInput()
                    }
                    pendingShow = false
                }
                pendingRetryRunnable = retry
                postDelayed(retry, 140L)
            }
        }
        pendingShowRunnable = showNow
        post(showNow)
    }

    fun showSystemIme() {
        cancelPendingShow()
        if (!imeState.isComposing()) {
            editableText?.clear()
        }
        imeState.reset()
        pendingShow = true
        requestFocus()
        scheduleShowPass()
    }

    fun hideSystemIme() {
        pendingShow = false
        cancelPendingShow()
        imeState.reset()
        val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as? InputMethodManager
        imm?.hideSoftInputFromWindow(windowToken, 0)
        findActivityWindow()?.let { window ->
            WindowCompat.getInsetsController(window, this).hide(WindowInsetsCompat.Type.ime())
        }
        clearFocus()
    }
}

@Composable
fun SystemImeHost(
    hasActiveModifiers: () -> Boolean,
    onLiveAction: (LiveInputAction) -> Unit,
    onSpecialKey: (String) -> Unit,
    modifier: Modifier = Modifier,
    modifiersLatched: Boolean = false,
    directInput: Boolean = false,
    requestSeq: Int = 0,
    onDismissByBack: () -> Unit = {},
) {
    val latestHasMods by rememberUpdatedState(hasActiveModifiers)
    val latestOnLiveAction by rememberUpdatedState(onLiveAction)
    val latestOnSpecialKey by rememberUpdatedState(onSpecialKey)
    val latestOnDismissByBack by rememberUpdatedState(onDismissByBack)
    val editTextRef = remember { arrayOfNulls<RemoteImeEditText>(1) }
    val lastShownSeq = remember { intArrayOf(-1) }

    DisposableEffect(Unit) {
        onDispose {
            editTextRef[0]?.hideSystemIme()
        }
    }

    AndroidView(
        modifier = modifier.size(1.dp),
        factory = { ctx ->
            RemoteImeEditText(ctx).apply {
                editTextRef[0] = this
                this.hasActiveModifiers = { latestHasMods() }
                this.onLiveAction = { latestOnLiveAction(it) }
                this.onSpecialKey = { latestOnSpecialKey(it) }
                this.onImeDismissedByBack = { latestOnDismissByBack() }
                setInputModes(modifiersLatched, directInput)
                lastShownSeq[0] = requestSeq
                showSystemIme()
            }
        },
        update = { view ->
            editTextRef[0] = view
            view.hasActiveModifiers = { latestHasMods() }
            view.onLiveAction = { latestOnLiveAction(it) }
            view.onSpecialKey = { latestOnSpecialKey(it) }
            view.onImeDismissedByBack = { latestOnDismissByBack() }
            view.setInputModes(modifiersLatched, directInput)
            if (lastShownSeq[0] != requestSeq) {
                lastShownSeq[0] = requestSeq
                view.showSystemIme()
            }
        },
    )
}
