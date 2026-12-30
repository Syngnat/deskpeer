package top.syngnat.deskpeer.core.session

import android.view.KeyCharacterMap
import android.view.KeyEvent

data class LiveInputAction(
    val nextText: String,
    val textToSend: String? = null,
    val shortcutKey: String? = null,
    val sendEnter: Boolean = false,
    val consumeModifiers: Boolean = false,
)

/**
 * Coordinates live Android IME input -> remote PC input events while ensuring
 * active Pinyin / CJK composition is never flushed prematurely.
 */
object LiveTextInput {
    fun processChange(
        text: String,
        isComposing: Boolean,
        hasActiveModifiers: Boolean,
    ): LiveInputAction {
        // A latched modifier + one printable ASCII char is a shortcut even while the
        // IME is still composing (Gboard / Pinyin deliver "c" via setComposingText).
        if (hasActiveModifiers) {
            shortcutKeyFor(text)?.let { key ->
                return LiveInputAction(nextText = "", shortcutKey = key, consumeModifiers = true)
            }
        }
        if (isComposing) {
            return LiveInputAction(nextText = text)
        }
        if (text.isEmpty()) {
            return LiveInputAction(nextText = "")
        }
        if (text == "\n" || text == "\r\n") {
            return LiveInputAction(nextText = "", sendEnter = true)
        }
        if (text.endsWith("\n")) {
            val trimmed = text.trimEnd('\r', '\n')
            return LiveInputAction(
                nextText = "",
                textToSend = trimmed.takeIf { it.isNotEmpty() },
                sendEnter = true,
            )
        }
        return LiveInputAction(nextText = "", textToSend = text)
    }

    /** Wire key for a single printable ASCII character typed while modifiers are latched. */
    private fun shortcutKeyFor(text: String): String? {
        if (text.length != 1) return null
        val ch = text[0]
        return when {
            ch == ' ' -> "space"
            ch.code in 33..126 -> ch.lowercaseChar().toString()
            else -> null
        }
    }

    fun processSubmit(
        text: String,
        isComposing: Boolean,
    ): LiveInputAction {
        if (isComposing) {
            return LiveInputAction(nextText = text)
        }
        return if (text.isNotEmpty()) {
            LiveInputAction(nextText = "", textToSend = text)
        } else {
            LiveInputAction(nextText = "", sendEnter = true)
        }
    }
}

/**
 * Pure state machine backing Android InputConnectionWrapper so third-party
 * system IMEs (Gboard, Doubao, Sogou, etc.) flush committed text, voice
 * dictation, sticky shortcuts, and Backspace cleanly without leaking Pinyin.
 */
class ImeConnectionState {
    private var composingText: String = ""

    fun isComposing(): Boolean = composingText.isNotEmpty()

    /**
     * Records composing text. Returns a shortcut action (and drops the
     * composition) when modifiers are latched and the IME composes a single
     * printable character, because many IMEs never commit it.
     */
    fun onSetComposingText(text: CharSequence?, hasActiveModifiers: Boolean = false): LiveInputAction? {
        val raw = text?.toString().orEmpty()
        if (hasActiveModifiers && raw.isNotEmpty()) {
            val action = LiveTextInput.processChange(text = raw, isComposing = true, hasActiveModifiers = true)
            if (action.shortcutKey != null) {
                composingText = ""
                return action
            }
        }
        composingText = raw
        return null
    }

    fun onCommitText(text: CharSequence?, hasActiveModifiers: Boolean): LiveInputAction {
        composingText = ""
        val raw = text?.toString().orEmpty()
        return LiveTextInput.processChange(
            text = raw,
            isComposing = false,
            hasActiveModifiers = hasActiveModifiers,
        )
    }

    fun onFinishComposingText(hasActiveModifiers: Boolean): LiveInputAction? {
        val pending = composingText
        if (pending.isEmpty()) {
            return null
        }
        composingText = ""
        return LiveTextInput.processChange(
            text = pending,
            isComposing = false,
            hasActiveModifiers = hasActiveModifiers,
        )
    }

    fun onDeleteSurrounding(beforeLength: Int): Int {
        if (composingText.isNotEmpty()) {
            return 0
        }
        return beforeLength.coerceIn(0, 8)
    }

    fun reset() {
        composingText = ""
    }
}

object RemoteImeInputPolicy {
    /**
     * Returns true when predictive/Pinyin candidate composition should be
     * disabled so every key goes straight through (e.g. modifiers latched or
     * direct/password input mode).
     */
    fun isRawKeyMode(modifiersLatched: Boolean, directInput: Boolean = false): Boolean =
        modifiersLatched || directInput

    /**
     * Returns whether finishing composition flushed uncommitted composing text
     * asynchronously, requiring an IME restart so leftover candidate words do not
     * stay visible above the keyboard and double-commit on tap.
     */
    fun shouldRestartImeAfterFinish(flushedAction: LiveInputAction?): Boolean =
        flushedAction != null &&
            (flushedAction.textToSend != null || flushedAction.shortcutKey != null || flushedAction.sendEnter)

    /**
     * Selects a candidate-free ASCII password/no-suggestions layout when raw key
     * mode is active (modifiers latched or Direct mode); restores the user's
     * normal Pinyin/system IME otherwise.
     */
    fun inputType(modifiersLatched: Boolean, directInput: Boolean = false): Int =
        if (isRawKeyMode(modifiersLatched, directInput)) {
            android.text.InputType.TYPE_CLASS_TEXT or
                android.text.InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD or
                android.text.InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        } else {
            android.text.InputType.TYPE_CLASS_TEXT
        }

    fun imeOptions(modifiersLatched: Boolean, directInput: Boolean = false): Int {
        var opts =
            android.view.inputmethod.EditorInfo.IME_FLAG_NO_EXTRACT_UI or
                android.view.inputmethod.EditorInfo.IME_FLAG_NO_FULLSCREEN or
                android.view.inputmethod.EditorInfo.IME_ACTION_NONE
        if (isRawKeyMode(modifiersLatched, directInput)) {
            opts = opts or
                android.view.inputmethod.EditorInfo.IME_FLAG_FORCE_ASCII or
                android.view.inputmethod.EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING
        }
        return opts
    }
}

data class RemoteImeKeyResult(
    val handled: Boolean = false,
    val specialKey: String? = null,
    val liveAction: LiveInputAction? = null,
    val repeatCount: Int = 1,
)

/**
 * Pure KeyEvent -> remote key/text mapper used by RemoteImeEditText so
 * printable characters delivered via InputConnection.sendKeyEvent (e.g. digits
 * 0-9 or password keys via InputMethodService.sendKeyChar / hardware keyboards)
 * and ACTION_MULTIPLE payloads are forwarded to the remote host instead of
 * being silently swallowed into the hidden EditText buffer.
 */
object RemoteImeKeyEventMapper {
    fun mapSpecialKeyCode(keyCode: Int): String? = when (keyCode) {
        KeyEvent.KEYCODE_DEL -> "backspace"
        KeyEvent.KEYCODE_FORWARD_DEL -> "delete"
        KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_NUMPAD_ENTER -> "enter"
        KeyEvent.KEYCODE_TAB -> "tab"
        KeyEvent.KEYCODE_ESCAPE -> "escape"
        KeyEvent.KEYCODE_DPAD_LEFT -> "left"
        KeyEvent.KEYCODE_DPAD_RIGHT -> "right"
        KeyEvent.KEYCODE_DPAD_UP -> "up"
        KeyEvent.KEYCODE_DPAD_DOWN -> "down"
        else -> null
    }

    fun extractPrintableText(
        keyCode: Int,
        unicodeChar: Int,
        isShiftPressed: Boolean,
        isCapsLockOn: Boolean,
        allowKeyCodeFallback: Boolean = true,
    ): String? {
        if ((unicodeChar and KeyCharacterMap.COMBINING_ACCENT) != 0) {
            return null
        }
        if (unicodeChar > 0) {
            if (unicodeChar == '\n'.code || unicodeChar == '\r'.code) {
                return "\n"
            }
            if (unicodeChar >= 0x20 && unicodeChar != 0x7F) {
                return String(Character.toChars(unicodeChar))
            }
        }
        if (!allowKeyCodeFallback) {
            return null
        }
        return fallbackTextForKeyCode(keyCode, isShiftPressed, isCapsLockOn)
    }

    private fun fallbackTextForKeyCode(
        keyCode: Int,
        isShiftPressed: Boolean,
        isCapsLockOn: Boolean,
    ): String? = when (keyCode) {
        in KeyEvent.KEYCODE_0..KeyEvent.KEYCODE_9 -> {
            val digit = keyCode - KeyEvent.KEYCODE_0
            if (isShiftPressed) ")!@#$%^&*("[digit].toString() else ('0' + digit).toString()
        }
        in KeyEvent.KEYCODE_NUMPAD_0..KeyEvent.KEYCODE_NUMPAD_9 ->
            ('0' + (keyCode - KeyEvent.KEYCODE_NUMPAD_0)).toString()
        in KeyEvent.KEYCODE_A..KeyEvent.KEYCODE_Z -> {
            val base = if (isShiftPressed xor isCapsLockOn) 'A' else 'a'
            (base + (keyCode - KeyEvent.KEYCODE_A)).toString()
        }
        KeyEvent.KEYCODE_SPACE -> " "
        KeyEvent.KEYCODE_MINUS -> if (isShiftPressed) "_" else "-"
        KeyEvent.KEYCODE_EQUALS -> if (isShiftPressed) "+" else "="
        KeyEvent.KEYCODE_LEFT_BRACKET -> if (isShiftPressed) "{" else "["
        KeyEvent.KEYCODE_RIGHT_BRACKET -> if (isShiftPressed) "}" else "]"
        KeyEvent.KEYCODE_BACKSLASH -> if (isShiftPressed) "|" else "\\"
        KeyEvent.KEYCODE_SEMICOLON -> if (isShiftPressed) ":" else ";"
        KeyEvent.KEYCODE_APOSTROPHE -> if (isShiftPressed) "\"" else "'"
        KeyEvent.KEYCODE_GRAVE -> if (isShiftPressed) "~" else "`"
        KeyEvent.KEYCODE_COMMA -> if (isShiftPressed) "<" else ","
        KeyEvent.KEYCODE_PERIOD -> if (isShiftPressed) ">" else "."
        KeyEvent.KEYCODE_SLASH -> if (isShiftPressed) "?" else "/"
        KeyEvent.KEYCODE_AT -> "@"
        KeyEvent.KEYCODE_POUND -> "#"
        KeyEvent.KEYCODE_STAR -> "*"
        KeyEvent.KEYCODE_PLUS, KeyEvent.KEYCODE_NUMPAD_ADD -> "+"
        KeyEvent.KEYCODE_NUMPAD_SUBTRACT -> "-"
        KeyEvent.KEYCODE_NUMPAD_MULTIPLY -> "*"
        KeyEvent.KEYCODE_NUMPAD_DIVIDE -> "/"
        KeyEvent.KEYCODE_NUMPAD_DOT -> "."
        KeyEvent.KEYCODE_NUMPAD_COMMA -> ","
        KeyEvent.KEYCODE_NUMPAD_EQUALS -> "="
        else -> null
    }

    @Suppress("DEPRECATION")
    fun mapKeyEvent(
        action: Int,
        keyCode: Int,
        unicodeChar: Int,
        characters: String?,
        repeatCount: Int,
        isShiftPressed: Boolean,
        isCapsLockOn: Boolean,
        hasActiveModifiers: Boolean,
        imeState: ImeConnectionState,
        isCtrlPressed: Boolean = false,
        isAltPressed: Boolean = false,
        isMetaPressed: Boolean = false,
    ): RemoteImeKeyResult {
        // Never flatten hardware Ctrl/Meta shortcuts (e.g. Ctrl+C, Meta+L) into
        // plain characters or bare special keys.
        if (isCtrlPressed || isMetaPressed) {
            return RemoteImeKeyResult(handled = false)
        }
        val special = mapSpecialKeyCode(keyCode)
        if (special != null) {
            if (isAltPressed) {
                return RemoteImeKeyResult(handled = false)
            }
            return when (action) {
                KeyEvent.ACTION_DOWN -> RemoteImeKeyResult(handled = true, specialKey = special)
                KeyEvent.ACTION_UP -> RemoteImeKeyResult(handled = true)
                KeyEvent.ACTION_MULTIPLE -> RemoteImeKeyResult(
                    handled = true,
                    specialKey = special,
                    repeatCount = repeatCount.coerceIn(1, 16),
                )
                else -> RemoteImeKeyResult(handled = false)
            }
        }
        // When Alt is held (e.g. AltGr on European layouts), allow only a genuine
        // framework-resolved Unicode character; never fall back to raw keyCode text
        // (which would turn Alt+F into plain "f").
        val allowFallback = !isAltPressed
        if (action == KeyEvent.ACTION_MULTIPLE) {
            if (keyCode == KeyEvent.KEYCODE_UNKNOWN && !characters.isNullOrEmpty()) {
                return RemoteImeKeyResult(
                    handled = true,
                    liveAction = imeState.onCommitText(characters, hasActiveModifiers),
                )
            }
            val text = extractPrintableText(
                keyCode = keyCode,
                unicodeChar = unicodeChar,
                isShiftPressed = isShiftPressed,
                isCapsLockOn = isCapsLockOn,
                allowKeyCodeFallback = allowFallback,
            ) ?: return RemoteImeKeyResult(handled = false)
            return RemoteImeKeyResult(
                handled = true,
                liveAction = imeState.onCommitText(text, hasActiveModifiers),
                repeatCount = repeatCount.coerceIn(1, 16),
            )
        }
        val text = extractPrintableText(
            keyCode = keyCode,
            unicodeChar = unicodeChar,
            isShiftPressed = isShiftPressed,
            isCapsLockOn = isCapsLockOn,
            allowKeyCodeFallback = allowFallback,
        ) ?: return RemoteImeKeyResult(handled = false)
        return when (action) {
            KeyEvent.ACTION_DOWN -> {
                if (text == "\n") {
                    RemoteImeKeyResult(handled = true, specialKey = "enter")
                } else {
                    RemoteImeKeyResult(
                        handled = true,
                        liveAction = imeState.onCommitText(text, hasActiveModifiers),
                    )
                }
            }
            KeyEvent.ACTION_UP -> RemoteImeKeyResult(handled = true)
            else -> RemoteImeKeyResult(handled = false)
        }
    }
}

/**
 * Tracks KeyEvents forwarded from InputConnectionWrapper.sendKeyEvent to
 * super.sendKeyEvent (which posts MSG_DISPATCH_KEY_FROM_IME asynchronously to
 * ViewRootImpl). If composition finishes before the posted KeyEvent arrives at
 * View.onKeyDown/onKeyUp/onKeyMultiple, the View callback consumes this marker
 * instead of double-dispatching the key to the remote host.
 */
class ImePassthroughKeyTracker(private val maxEntries: Int = 16) {
    private data class Entry(val eventTime: Long, val action: Int, val keyCode: Int)

    private val entries = ArrayDeque<Entry>()

    fun record(eventTime: Long, action: Int, keyCode: Int) {
        pruneStale(eventTime)
        while (entries.size >= maxEntries) {
            entries.removeFirst()
        }
        entries.addLast(Entry(eventTime, action, keyCode))
    }

    fun consume(eventTime: Long, action: Int, keyCode: Int): Boolean {
        pruneStale(eventTime)
        val idx = entries.indexOfFirst {
            it.eventTime == eventTime && it.action == action && it.keyCode == keyCode
        }
        if (idx < 0) return false
        entries.removeAt(idx)
        return true
    }

    fun clear() {
        entries.clear()
    }

    private fun pruneStale(nowEventTime: Long) {
        while (entries.isNotEmpty() && nowEventTime - entries.first().eventTime > 1000L) {
            entries.removeFirst()
        }
    }
}

/**
 * Pure decision helper for Android 14+ InputConnection.replaceText.
 */
object RemoteImeReplaceTextPolicy {
    fun backspaceCountForEmptyReplace(
        start: Int,
        end: Int,
        text: CharSequence,
        isComposing: Boolean,
        editableHasText: Boolean,
        imeState: ImeConnectionState,
    ): Int {
        if (text.isNotEmpty() || isComposing || editableHasText) {
            return 0
        }
        val span = end - start
        if (span <= 0) {
            return 0
        }
        return imeState.onDeleteSurrounding(span)
    }
}
