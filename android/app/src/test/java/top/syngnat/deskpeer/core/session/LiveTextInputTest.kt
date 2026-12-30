package top.syngnat.deskpeer.core.session

import android.view.KeyCharacterMap
import android.view.KeyEvent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LiveTextInputTest {
    @Test fun defersSendingWhileImeCompositionIsActive() {
        val action = LiveTextInput.processChange(
            text = "nihao",
            isComposing = true,
            hasActiveModifiers = false,
        )
        assertEquals("nihao", action.nextText)
        assertNull(action.textToSend)
        assertNull(action.shortcutKey)
        assertFalse(action.sendEnter)
    }

    @Test fun flushesCommittedChineseTextImmediately() {
        val action = LiveTextInput.processChange(
            text = "你好世界",
            isComposing = false,
            hasActiveModifiers = false,
        )
        assertEquals("", action.nextText)
        assertEquals("你好世界", action.textToSend)
        assertNull(action.shortcutKey)
        assertFalse(action.sendEnter)
    }

    @Test fun sendsEnglishCharacterImmediatelyWhenCommitted() {
        val action = LiveTextInput.processChange(
            text = "a",
            isComposing = false,
            hasActiveModifiers = false,
        )
        assertEquals("", action.nextText)
        assertEquals("a", action.textToSend)
    }

    @Test fun convertsSingleAsciiCharacterIntoShortcutWhenModifierIsActive() {
        val action = LiveTextInput.processChange(
            text = "C",
            isComposing = false,
            hasActiveModifiers = true,
        )
        assertEquals("", action.nextText)
        assertNull(action.textToSend)
        assertEquals("c", action.shortcutKey)
        assertTrue(action.consumeModifiers)
    }

    @Test fun handlesNewlineAsEnterAndPreservesTrailingText() {
        val pureNewline = LiveTextInput.processChange("\n", isComposing = false, hasActiveModifiers = false)
        assertTrue(pureNewline.sendEnter)
        assertNull(pureNewline.textToSend)

        val textAndNewline = LiveTextInput.processChange("hello\n", isComposing = false, hasActiveModifiers = false)
        assertTrue(textAndNewline.sendEnter)
        assertEquals("hello", textAndNewline.textToSend)
        assertEquals("", textAndNewline.nextText)
    }

    @Test fun processSubmitIsSafeDuringCompositionAndSendsEnterWhenEmpty() {
        val composingSubmit = LiveTextInput.processSubmit(text = "zhongwen", isComposing = true)
        assertEquals("zhongwen", composingSubmit.nextText)
        assertNull(composingSubmit.textToSend)
        assertFalse(composingSubmit.sendEnter)

        val flushPending = LiveTextInput.processSubmit(text = "测试", isComposing = false)
        assertEquals("", flushPending.nextText)
        assertEquals("测试", flushPending.textToSend)
        assertFalse(flushPending.sendEnter)

        val emptyEnter = LiveTextInput.processSubmit(text = "", isComposing = false)
        assertEquals("", emptyEnter.nextText)
        assertNull(emptyEnter.textToSend)
        assertTrue(emptyEnter.sendEnter)
    }

    @Test fun imeConnectionDoesNotDoubleSendAfterCommit() {
        val state = ImeConnectionState()
        state.onSetComposingText("nihao")
        assertTrue(state.isComposing())
        assertEquals(0, state.onDeleteSurrounding(1))

        val committed = state.onCommitText("你好", hasActiveModifiers = false)
        assertEquals("你好", committed.textToSend)
        assertFalse(state.isComposing())

        assertNull(state.onFinishComposingText(hasActiveModifiers = false))
        assertEquals(1, state.onDeleteSurrounding(1))
    }

    @Test fun imeConnectionFlushesOnFinishWhenCommitSkippedAndHandlesShortcuts() {
        val state = ImeConnectionState()
        state.onSetComposingText("豆包语音")
        val flushed = state.onFinishComposingText(hasActiveModifiers = false)
        assertEquals("豆包语音", flushed?.textToSend)
        assertFalse(state.isComposing())

        val shortcut = state.onCommitText("c", hasActiveModifiers = true)
        assertNull(shortcut.textToSend)
        assertEquals("c", shortcut.shortcutKey)
        assertTrue(shortcut.consumeModifiers)
    }

    @Test fun composingSingleLetterWithLatchedModifierFiresShortcutImmediately() {
        // Gboard / Pinyin IMEs deliver "c" via setComposingText, never commitText.
        val action = LiveTextInput.processChange(text = "C", isComposing = true, hasActiveModifiers = true)
        assertEquals("", action.nextText)
        assertNull(action.textToSend)
        assertEquals("c", action.shortcutKey)
        assertTrue(action.consumeModifiers)
    }

    @Test fun composingMultiCharacterTextStillDefersWithLatchedModifier() {
        val action = LiveTextInput.processChange(text = "ni", isComposing = true, hasActiveModifiers = true)
        assertEquals("ni", action.nextText)
        assertNull(action.shortcutKey)
        assertFalse(action.consumeModifiers)
    }

    @Test fun punctuationAndSpaceWithLatchedModifierBecomeShortcuts() {
        val slash = LiveTextInput.processChange(text = "/", isComposing = false, hasActiveModifiers = true)
        assertEquals("/", slash.shortcutKey)
        assertNull(slash.textToSend)
        assertTrue(slash.consumeModifiers)

        val space = LiveTextInput.processChange(text = " ", isComposing = false, hasActiveModifiers = true)
        assertEquals("space", space.shortcutKey)
        assertNull(space.textToSend)

        val plain = LiveTextInput.processChange(text = "/", isComposing = false, hasActiveModifiers = false)
        assertEquals("/", plain.textToSend)
        assertNull(plain.shortcutKey)
    }

    @Test fun imeConnectionFiresShortcutFromComposingTextWhenModifiersLatched() {
        val state = ImeConnectionState()
        val action = state.onSetComposingText("c", hasActiveModifiers = true)
        assertEquals("c", action?.shortcutKey)
        assertTrue(action?.consumeModifiers == true)
        assertFalse(state.isComposing())
        assertNull(state.onFinishComposingText(hasActiveModifiers = false))

        val plain = ImeConnectionState()
        assertNull(plain.onSetComposingText("c", hasActiveModifiers = false))
        assertTrue(plain.isComposing())
    }

    @Test fun imeInputTypeDisablesCompositionWhileModifiersLatched() {
        val latched = RemoteImeInputPolicy.inputType(modifiersLatched = true)
        val direct = RemoteImeInputPolicy.inputType(modifiersLatched = false, directInput = true)
        val normal = RemoteImeInputPolicy.inputType(modifiersLatched = false)
        assertEquals(android.text.InputType.TYPE_CLASS_TEXT, normal)
        assertEquals(android.text.InputType.TYPE_CLASS_TEXT, latched and android.text.InputType.TYPE_MASK_CLASS)
        assertTrue(latched and android.text.InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD != 0)
        assertTrue(latched and android.text.InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS != 0)
        assertEquals(latched, direct)

        val directOpts = RemoteImeInputPolicy.imeOptions(modifiersLatched = false, directInput = true)
        assertTrue(directOpts and android.view.inputmethod.EditorInfo.IME_FLAG_FORCE_ASCII != 0)
        assertTrue(directOpts and android.view.inputmethod.EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING != 0)

        assertTrue(
            RemoteImeInputPolicy.shouldRestartImeAfterFinish(
                LiveInputAction(nextText = "", textToSend = "mima"),
            ),
        )
        assertFalse(RemoteImeInputPolicy.shouldRestartImeAfterFinish(null))
        assertFalse(RemoteImeInputPolicy.shouldRestartImeAfterFinish(LiveInputAction(nextText = "")))
    }

    @Test fun keyEventMapperForwardsDigitsLettersAndMultipleForPasswordAndNumpadImes() {
        val state = ImeConnectionState()

        val digitDown = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_DOWN,
            keyCode = KeyEvent.KEYCODE_7,
            unicodeChar = 0,
            characters = null,
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
        )
        assertTrue(digitDown.handled)
        assertEquals("7", digitDown.liveAction?.textToSend)

        val digitUp = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_UP,
            keyCode = KeyEvent.KEYCODE_7,
            unicodeChar = '7'.code,
            characters = null,
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
        )
        assertTrue(digitUp.handled)
        assertNull(digitUp.liveAction)
        assertNull(digitUp.specialKey)

        val numpadDown = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_DOWN,
            keyCode = KeyEvent.KEYCODE_NUMPAD_3,
            unicodeChar = 0,
            characters = null,
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
        )
        assertTrue(numpadDown.handled)
        assertEquals("3", numpadDown.liveAction?.textToSend)

        val shiftedLetter = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_DOWN,
            keyCode = KeyEvent.KEYCODE_A,
            unicodeChar = 0,
            characters = null,
            repeatCount = 0,
            isShiftPressed = true,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
        )
        assertTrue(shiftedLetter.handled)
        assertEquals("A", shiftedLetter.liveAction?.textToSend)

        val latchedShortcut = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_DOWN,
            keyCode = KeyEvent.KEYCODE_C,
            unicodeChar = 'c'.code,
            characters = null,
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = true,
            imeState = state,
        )
        assertTrue(latchedShortcut.handled)
        assertEquals("c", latchedShortcut.liveAction?.shortcutKey)
        assertTrue(latchedShortcut.liveAction?.consumeModifiers == true)

        @Suppress("DEPRECATION")
        val multipleChars = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_MULTIPLE,
            keyCode = KeyEvent.KEYCODE_UNKNOWN,
            unicodeChar = 0,
            characters = "1234",
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
        )
        assertTrue(multipleChars.handled)
        assertEquals("1234", multipleChars.liveAction?.textToSend)

        // Real dead keys carry a mapped keyCode (e.g. KEYCODE_GRAVE) plus COMBINING_ACCENT;
        // they must return unhandled rather than falling back to literal "`".
        val deadKey = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_DOWN,
            keyCode = KeyEvent.KEYCODE_GRAVE,
            unicodeChar = KeyCharacterMap.COMBINING_ACCENT or '`'.code,
            characters = null,
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
        )
        assertFalse(deadKey.handled)

        // Hardware Ctrl/Meta/Alt shortcuts must NOT be flattened into plain text or bare special keys.
        val ctrlC = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_DOWN,
            keyCode = KeyEvent.KEYCODE_C,
            unicodeChar = 0,
            characters = null,
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
            isCtrlPressed = true,
        )
        assertFalse(ctrlC.handled)

        val metaL = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_DOWN,
            keyCode = KeyEvent.KEYCODE_L,
            unicodeChar = 0,
            characters = null,
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
            isMetaPressed = true,
        )
        assertFalse(metaL.handled)

        val altTab = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_DOWN,
            keyCode = KeyEvent.KEYCODE_TAB,
            unicodeChar = 0,
            characters = null,
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
            isAltPressed = true,
        )
        assertFalse(altTab.handled)

        val altF = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_DOWN,
            keyCode = KeyEvent.KEYCODE_F,
            unicodeChar = 0,
            characters = null,
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
            isAltPressed = true,
        )
        assertFalse(altF.handled)

        // AltGr on European hardware keyboards resolves a real unicodeChar and should still emit it.
        val altGrAt = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_DOWN,
            keyCode = KeyEvent.KEYCODE_Q,
            unicodeChar = '@'.code,
            characters = null,
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
            isAltPressed = true,
        )
        assertTrue(altGrAt.handled)
        assertEquals("@", altGrAt.liveAction?.textToSend)

        val enterKey = RemoteImeKeyEventMapper.mapKeyEvent(
            action = KeyEvent.ACTION_DOWN,
            keyCode = KeyEvent.KEYCODE_ENTER,
            unicodeChar = '\n'.code,
            characters = null,
            repeatCount = 0,
            isShiftPressed = false,
            isCapsLockOn = false,
            hasActiveModifiers = false,
            imeState = state,
        )
        assertTrue(enterKey.handled)
        assertEquals("enter", enterKey.specialKey)
    }

    @Test
    fun passthroughKeyTrackerPreventsAsyncDoubleDispatchFromSendKeyEvent() {
        val tracker = ImePassthroughKeyTracker()
        tracker.record(eventTime = 1000L, action = KeyEvent.ACTION_DOWN, keyCode = KeyEvent.KEYCODE_DEL)
        assertTrue(tracker.consume(eventTime = 1000L, action = KeyEvent.ACTION_DOWN, keyCode = KeyEvent.KEYCODE_DEL))
        // Consumed once; a later real key with the same keyCode must not be swallowed.
        assertFalse(tracker.consume(eventTime = 1000L, action = KeyEvent.ACTION_DOWN, keyCode = KeyEvent.KEYCODE_DEL))
        assertFalse(tracker.consume(eventTime = 1010L, action = KeyEvent.ACTION_DOWN, keyCode = KeyEvent.KEYCODE_DEL))
    }

    @Test
    fun replaceTextPolicyEmitsBackspacesForEmptyRangeDeletionOffComposition() {
        val state = ImeConnectionState()
        assertEquals(
            2,
            RemoteImeReplaceTextPolicy.backspaceCountForEmptyReplace(
                start = 3,
                end = 5,
                text = "",
                isComposing = false,
                editableHasText = false,
                imeState = state,
            ),
        )
        assertEquals(
            0,
            RemoteImeReplaceTextPolicy.backspaceCountForEmptyReplace(
                start = 0,
                end = 2,
                text = "ab",
                isComposing = false,
                editableHasText = false,
                imeState = state,
            ),
        )
        assertEquals(
            0,
            RemoteImeReplaceTextPolicy.backspaceCountForEmptyReplace(
                start = 0,
                end = 2,
                text = "",
                isComposing = true,
                editableHasText = false,
                imeState = state,
            ),
        )
    }
}
