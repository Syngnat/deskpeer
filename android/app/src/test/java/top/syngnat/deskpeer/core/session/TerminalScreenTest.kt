package top.syngnat.deskpeer.core.session

import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import top.syngnat.deskpeer.core.model.ControlMessage
import top.syngnat.deskpeer.core.model.Permissions
import top.syngnat.deskpeer.core.model.SessionAcceptPayload
import top.syngnat.deskpeer.core.model.TerminalMessage
import top.syngnat.deskpeer.core.model.Wire

class TerminalScreenTest {
    @Test fun stripsAnsiSgrAndCharsetSequences() {
        val screen = TerminalScreen(initialCols = 80, initialRows = 24)
        screen.write("\u001b[32mhello\u001b[0m \u001b[1;31mworld\u001b(B\u001b[0m\r\nnext".toByteArray(Charsets.UTF_8))
        val snap = screen.snapshot()
        assertEquals(listOf("hello world", "next"), snap.lines)
        assertEquals(1, snap.cursorRow)
        assertEquals(4, snap.cursorCol)
    }

    @Test fun handlesCarriageReturnOverwriteBackspaceAndTabs() {
        val screen = TerminalScreen(initialCols = 80, initialRows = 10)
        screen.write("downloading 10%\rdownloading 100%\r\nabx\bc\r\na\tb".toByteArray(Charsets.UTF_8))
        val snap = screen.snapshot()
        assertEquals(listOf("downloading 100%", "abc", "a       b"), snap.lines)
    }

    @Test fun handlesCsiClearCursorMovesAndEraseLine() {
        val screen = TerminalScreen(initialCols = 40, initialRows = 6)
        screen.write("old line 1\r\nold line 2".toByteArray(Charsets.UTF_8))
        // Clear screen and move home: CSI 2J + CSI H
        screen.write("\u001b[2J\u001b[Hfresh\r\nabcdef\u001b[3D\u001b[K!".toByteArray(Charsets.UTF_8))
        val snap = screen.snapshot()
        assertEquals(listOf("fresh", "abc!"), snap.lines)

        // Move cursor explicitly with H and G, and scroll up with S
        screen.write("\u001b[1;1HTOP\u001b[1S".toByteArray(Charsets.UTF_8))
        val afterScroll = screen.snapshot()
        assertTrue(afterScroll.lines.first().startsWith("TOP"))
    }

    @Test fun parsesOscTitlesWithBelAndStTerminators() {
        val screen = TerminalScreen(initialCols = 80, initialRows = 24)
        screen.write("\u001b]0;root@ubuntu: /var/log\u0007prompt$ ".toByteArray(Charsets.UTF_8))
        assertEquals("root@ubuntu: /var/log", screen.snapshot().title)
        assertEquals(listOf("prompt$"), screen.snapshot().lines)

        screen.write("\u001b]2;htop - server\u001b\\".toByteArray(Charsets.UTF_8))
        assertEquals("htop - server", screen.snapshot().title)
    }

    @Test fun decodesSplitUtf8MultiByteChunksCleanly() {
        val screen = TerminalScreen(initialCols = 80, initialRows = 10)
        val raw = "你好世界 🚀 ok".toByteArray(Charsets.UTF_8)
        // Feed 1 byte at a time to stress chunk boundaries across 3-byte CJK and 4-byte emoji.
        for (b in raw) {
            screen.write(byteArrayOf(b))
        }
        val snap = screen.snapshot()
        assertEquals(listOf("你好世界 🚀 ok"), snap.lines)
    }

    @Test fun resizeClearAndScrollbackCapWork() {
        val screen = TerminalScreen(initialCols = 20, initialRows = 5, maxScrollback = 3)
        for (i in 1..10) {
            screen.write("line-$i\r\n".toByteArray(Charsets.UTF_8))
        }
        val snap = screen.snapshot()
        // 3 scrollback lines + 5 visible rows (last cursor row is blank after final \n)
        assertTrue("expected scrollback bounded, got ${snap.lines.size}", snap.lines.size <= 8)
        assertTrue(snap.lines.any { it == "line-10" })

        screen.resize(120, 40)
        val resized = screen.snapshot()
        assertEquals(120, resized.cols)
        assertEquals(40, resized.rows)

        screen.clear()
        val cleared = screen.snapshot()
        assertEquals(listOf(""), cleared.lines)
        assertEquals(0, cleared.cursorRow)
        assertEquals(0, cleared.cursorCol)
    }

    @Test fun terminalMessageBase64ClampAndJsonRoundTrip() {
        assertEquals(100 to 30, TerminalMessage.clampSize(0, 0))
        assertEquals(20 to 5, TerminalMessage.clampSize(5, 1))
        assertEquals(300 to 120, TerminalMessage.clampSize(999, 500))
        assertEquals(80 to 28, TerminalMessage.clampSize(80, 28))

        val payload = "\u001b[36m中文测试\u001b[0m\r\n".toByteArray(Charsets.UTF_8)
        val encoded = TerminalMessage.encodeData(payload)
        assertArrayEquals(payload, TerminalMessage.decodeData(encoded))
        assertArrayEquals(ByteArray(0), TerminalMessage.decodeData(""))
        assertArrayEquals(ByteArray(0), TerminalMessage.decodeData(null))

        val oversized = ByteArray(Wire.TERMINAL_MAX_CHUNK + 1) { 0x41 }
        val oversizedEncoded = TerminalMessage.encodeData(oversized)
        assertThrows(IllegalArgumentException::class.java) {
            TerminalMessage.decodeData(oversizedEncoded)
        }

        val openMsg = TerminalMessage(type = Wire.TERMINAL_MSG_OPEN, cols = 80, rows = 28)
        val openJson = Wire.json.encodeToString(TerminalMessage.serializer(), openMsg)
        assertTrue(openJson.contains("\"type\":\"open\""))
        assertTrue(openJson.contains("\"cols\":80"))
        assertTrue(openJson.contains("\"rows\":28"))
        assertFalse(openJson.contains("null"))
        val decodedOpen = Wire.json.decodeFromString<TerminalMessage>(openJson)
        assertEquals(openMsg, decodedOpen)

        val readyJson = """{"type":"ready","shell":"/bin/bash","cols":80,"rows":28}"""
        val decodedReady = Wire.json.decodeFromString<TerminalMessage>(readyJson)
        assertEquals(Wire.TERMINAL_MSG_READY, decodedReady.type)
        assertEquals("/bin/bash", decodedReady.shell)
    }

    @Test fun sessionAcceptHeadlessAndPermissionsTerminalDecodeOmittedAndPresent() {
        val graphicalAccept = Wire.json.decodeFromString<SessionAcceptPayload>(
            """{"accepted":true,"video_codecs":["vp9","vp8"]}""",
        )
        assertTrue(graphicalAccept.accepted)
        assertFalse(graphicalAccept.headless)

        val headlessAccept = Wire.json.decodeFromString<SessionAcceptPayload>(
            """{"accepted":true,"headless":true}""",
        )
        assertTrue(headlessAccept.accepted)
        assertTrue(headlessAccept.headless)

        val legacyPerms = Wire.json.decodeFromString<Permissions>(
            """{"screen":true,"mouse":true,"keyboard":true}""",
        )
        assertFalse(legacyPerms.terminal)

        val headlessPerms = Wire.json.decodeFromString<Permissions>(
            """{"screen":false,"files":true,"terminal":true}""",
        )
        assertFalse(headlessPerms.screen)
        assertTrue(headlessPerms.files)
        assertTrue(headlessPerms.terminal)

        val modeMsg = Wire.json.decodeFromString<ControlMessage>(
            """{"type":"terminal.mode","enabled":true,"message":"/bin/bash"}""",
        )
        assertEquals(Wire.CONTROL_TERMINAL_MODE, modeMsg.type)
        assertEquals(true, modeMsg.enabled)
        assertEquals("/bin/bash", modeMsg.message)
    }

    @Test fun alternateScreenPreservesMainBufferCursorAndScrollback() {
        val screen = TerminalScreen(initialCols = 40, initialRows = 5)
        screen.write("main-1\r\nmain-2\r\nmain-3\r\nmain-4\r\nmain-5\r\nmain-6".toByteArray(Charsets.UTF_8))
        val beforeAlt = screen.snapshot()
        assertFalse(beforeAlt.altScreen)
        assertEquals(listOf("main-1", "main-2", "main-3", "main-4", "main-5", "main-6"), beforeAlt.lines)

        // Enter alt screen (?1049h): fresh screen without main scrollback pollution.
        screen.write("\u001b[?1049h\u001b[1;1HTUI HEADER\r\nTUI BODY\r\n\r\n\r\n\r\nSCROLL ALT".toByteArray(Charsets.UTF_8))
        val inAlt = screen.snapshot()
        assertTrue(inAlt.altScreen)
        assertFalse("alt screen must not prepend main scrollback", inAlt.lines.any { it.startsWith("main-") })
        assertTrue(inAlt.lines.any { it == "SCROLL ALT" })

        // Resize while inside alt screen and then exit (?1049l).
        screen.resize(50, 5)
        screen.write("\u001b[?1049l".toByteArray(Charsets.UTF_8))
        val afterAlt = screen.snapshot()
        assertFalse(afterAlt.altScreen)
        assertEquals(listOf("main-1", "main-2", "main-3", "main-4", "main-5", "main-6"), afterAlt.lines)
        assertEquals(beforeAlt.cursorRow, afterAlt.cursorRow)
        assertEquals(beforeAlt.cursorCol, afterAlt.cursorCol)
    }

    @Test fun altScreen47AndScrollRegionWithInsertDeleteLinesWork() {
        val screen = TerminalScreen(initialCols = 30, initialRows = 5)
        screen.write("HEADER\r\nL1\r\nL2\r\nL3\r\nFOOTER".toByteArray(Charsets.UTF_8))
        // Set DECSTBM scroll region to rows 2..4 (1-based), move to row 4, newline scrolls only 2..4.
        screen.write("\u001b[2;4r\u001b[4;1H\nL4".toByteArray(Charsets.UTF_8))
        val afterRegionScroll = screen.snapshot()
        assertEquals(listOf("HEADER", "L2", "L3", "L4", "FOOTER"), afterRegionScroll.lines)

        // Insert line at row 2 (CSI 1L) shifts L2, L3 down inside region, FOOTER stays fixed!
        screen.write("\u001b[2;1H\u001b[1LINS".toByteArray(Charsets.UTF_8))
        assertEquals(listOf("HEADER", "INS", "L2", "L3", "FOOTER"), screen.snapshot().lines)

        // Delete line at row 2 (CSI 1M) removes INS, shifts L2, L3 up, keeps FOOTER fixed!
        screen.write("\u001b[2;1H\u001b[1M".toByteArray(Charsets.UTF_8))
        assertEquals(listOf("HEADER", "L2", "L3", "", "FOOTER"), screen.snapshot().lines)

        // Reverse index at top of region (ESC M) scrolls region down.
        screen.write("\u001b[2;1H\u001bMTOP".toByteArray(Charsets.UTF_8))
        assertEquals(listOf("HEADER", "TOP", "L2", "L3", "FOOTER"), screen.snapshot().lines)

        // Character editing CSI @ (ICH), CSI P (DCH), CSI X (ECH), CSI d (VPA).
        screen.write("\u001b[2d\u001b[1Gabcde\u001b[2G\u001b[1@Z".toByteArray(Charsets.UTF_8))
        assertEquals("aZbcde", screen.snapshot().lines[1])
        screen.write("\u001b[2G\u001b[2P".toByteArray(Charsets.UTF_8))
        assertEquals("acde", screen.snapshot().lines[1])
        screen.write("\u001b[2G\u001b[2X".toByteArray(Charsets.UTF_8))
        assertEquals("a  e", screen.snapshot().lines[1])

        // Legacy ?47h / ?47l alt screen toggle preserves main buffer.
        screen.write("\u001b[?47h\u001b[2J\u001b[HALT47".toByteArray(Charsets.UTF_8))
        assertTrue(screen.snapshot().altScreen)
        assertEquals(listOf("ALT47"), screen.snapshot().lines)
        screen.write("\u001b[?47l".toByteArray(Charsets.UTF_8))
        assertFalse(screen.snapshot().altScreen)
        assertEquals("HEADER", screen.snapshot().lines[0])
        assertEquals("FOOTER", screen.snapshot().lines[4])

        // DCS / APC control strings are absorbed cleanly without leaking text.
        val clean = TerminalScreen(initialCols = 30, initialRows = 5)
        clean.write("hi\u001bP+q544e\u001b\\\u001b_Gi=1;ok\u001b\\!".toByteArray(Charsets.UTF_8))
        assertEquals(listOf("hi!"), clean.snapshot().lines)
    }

    @Test fun resetExitsAltScreenAndClearsParserStateAndErase3RespectsAltScreen() {
        val screen = TerminalScreen(initialCols = 30, initialRows = 4)
        screen.write("s1\r\ns2\r\ns3\r\ns4\r\ns5".toByteArray(Charsets.UTF_8))
        assertEquals(listOf("s1", "s2", "s3", "s4", "s5"), screen.snapshot().lines)

        // CSI 3J inside alt-screen must NOT wipe main screen scrollback.
        screen.write("\u001b[?1049h\u001b]0;TUI Title\u0007ALT\u001b[3J".toByteArray(Charsets.UTF_8))
        assertTrue(screen.snapshot().altScreen)
        screen.write("\u001b[?1049l".toByteArray(Charsets.UTF_8))
        assertFalse(screen.snapshot().altScreen)
        assertEquals(listOf("s1", "s2", "s3", "s4", "s5"), screen.snapshot().lines)

        // Enter alt-screen, leave incomplete CSI + incomplete UTF-8 lead byte, then reset().
        screen.write("\u001b[?1049h\u001b]0;Old Title\u0007\u001b[38;5".toByteArray(Charsets.UTF_8))
        screen.write(byteArrayOf(0xE4.toByte()))
        assertTrue(screen.snapshot().altScreen)

        screen.reset()
        val afterReset = screen.snapshot()
        assertFalse(afterReset.altScreen)
        assertEquals("", afterReset.title)
        assertEquals(listOf(""), afterReset.lines)

        // Writing normal output + scrollback works cleanly after reset().
        screen.write("a1\r\na2\r\na3\r\na4\r\na5".toByteArray(Charsets.UTF_8))
        assertEquals(listOf("a1", "a2", "a3", "a4", "a5"), screen.snapshot().lines)
    }

    @Test fun eastAsianWideAndCombiningMarksAlignTuiBordersAndHandleBoundaries() {
        // Box with 10 visible columns inside a 20-col screen:
        // "┌────────┐" (10 cells) and "│中文测试│" (1 + 2*4 + 1 = 10 cells)
        val screen = TerminalScreen(initialCols = 20, initialRows = 5)
        screen.write("┌────────┐\r\n│中文测试│\r\n└────────┘".toByteArray(Charsets.UTF_8))
        val snap = screen.snapshot()
        assertEquals(listOf("┌────────┐", "│中文测试│", "└────────┘"), snap.lines)
        assertEquals(2, snap.cursorRow)
        assertEquals(10, snap.cursorCol)

        // Wide glyph at exact last column (col 19 of 20-col screen) auto-wraps to col 0 of next row
        val wrapScreen = TerminalScreen(initialCols = 20, initialRows = 5)
        val prefix19 = "a".repeat(19)
        wrapScreen.write((prefix19 + "中x").toByteArray(Charsets.UTF_8))
        val wrapSnap = wrapScreen.snapshot()
        assertEquals(listOf(prefix19, "中x"), wrapSnap.lines)
        assertEquals(1, wrapSnap.cursorRow)
        assertEquals(3, wrapSnap.cursorCol)

        // Overwriting right half of a wide glyph clears its leading cell cleanly (clearWideBoundary)
        val ow = TerminalScreen(initialCols = 20, initialRows = 5)
        ow.write("中文ab\u001b[1;2H!".toByteArray(Charsets.UTF_8))
        assertEquals(listOf(" !文ab"), ow.snapshot().lines)

        // Overwriting left half of a wide glyph clears its trailing continuation cleanly
        val owLeft = TerminalScreen(initialCols = 20, initialRows = 5)
        owLeft.write("中文ab\u001b[1;1H!".toByteArray(Charsets.UTF_8))
        assertEquals(listOf("! 文ab"), owLeft.snapshot().lines)

        // Combining marks (Mn) & zero-width joiners/selectors take width 0 and do not advance cursor
        val comb = TerminalScreen(initialCols = 20, initialRows = 5)
        comb.write("e\u0301\u200B!".toByteArray(Charsets.UTF_8))
        assertEquals(2, comb.snapshot().cursorCol)
        assertEquals(listOf("e!"), comb.snapshot().lines)

        // Resize clipping right half of wide char at new right edge (col 19..20 -> cols 20) clears orphaned leading cell
        val clip = TerminalScreen(initialCols = 24, initialRows = 5)
        clip.write((prefix19 + "中文").toByteArray(Charsets.UTF_8)) // cols 0..18='a', 19..20='中', 21..22='文'
        clip.resize(20, 5) // col 19='中' loses col 20 -> col 19 cleared to space
        assertEquals(listOf(prefix19), clip.snapshot().lines)

        // Erase / ICH / DCH / ECH respect wide boundaries
        val edit = TerminalScreen(initialCols = 20, initialRows = 5)
        edit.write("中文ab\u001b[1;2H\u001b[K".toByteArray(Charsets.UTF_8))
        assertEquals(listOf(""), edit.snapshot().lines)
    }

    @Test fun terminalKeysAndLayoutMathRespectFontScaleAndMinRowsClamp() {
        assertArrayEquals(byteArrayOf(0x7F), TerminalKeys.BACKSPACE)
        assertArrayEquals("\u001b[Z".toByteArray(Charsets.US_ASCII), TerminalKeys.SHIFT_TAB)
        assertTrue(TerminalKeys.quickKeys.any { it.first == "⌫" && it.second.contentEquals(TerminalKeys.BACKSPACE) })
        assertTrue(TerminalKeys.quickKeys.any { it.first == "Shift+Tab" && it.second.contentEquals(TerminalKeys.SHIFT_TAB) })

        assertArrayEquals(byteArrayOf(0x03), TerminalKeys.ctrlByteForChar('c'))
        assertArrayEquals(byteArrayOf(0x03), TerminalKeys.ctrlByteForChar('C'))
        assertArrayEquals(byteArrayOf(0x01), TerminalKeys.ctrlByteForChar('a'))
        assertArrayEquals(byteArrayOf(0x1A), TerminalKeys.ctrlByteForChar('z'))
        assertArrayEquals(byteArrayOf(0x1B), TerminalKeys.ctrlByteForChar('['))
        assertArrayEquals(byteArrayOf(0x7F), TerminalKeys.ctrlByteForChar('?'))
        assertEquals(null, TerminalKeys.ctrlByteForChar('1'))
        assertEquals(null, TerminalKeys.ctrlByteForChar('中'))

        // Normal font scale (1.0) vs enlarged accessibility fontScale (1.5)
        val (cols1, rows1) = TerminalLayoutMath.calculateGridSize(
            widthPx = 1080,
            heightPx = 600,
            density = 3.0f,
            fontScale = 1.0f,
        )
        val (colsScaled, rowsScaled) = TerminalLayoutMath.calculateGridSize(
            widthPx = 1080,
            heightPx = 600,
            density = 3.0f,
            fontScale = 1.5f,
        )
        assertTrue("larger fontScale must compute fewer cols ($colsScaled < $cols1)", colsScaled < cols1)
        assertTrue("larger fontScale must compute fewer rows ($rowsScaled < $rows1)", rowsScaled < rows1)

        // Portrait soft keyboard reduced height (e.g., 160dp) must clamp down to MIN_ROWS (5), NOT 12!
        val (_, portraitKeyboardRows) = TerminalLayoutMath.calculateGridSize(
            widthPx = 1080,
            heightPx = 360, // 120dp at 3x density -> ~7 lines at 1.0 scale, ~5 at 1.5 scale
            density = 3.0f,
            fontScale = 1.0f,
        )
        assertTrue("portrait keyboard rows should allow < 12 rows (got $portraitKeyboardRows)", portraitKeyboardRows in TerminalMessage.MIN_ROWS..10)

        val (_, tinyRows) = TerminalLayoutMath.calculateGridSize(
            widthPx = 1080,
            heightPx = 90,
            density = 3.0f,
            fontScale = 1.5f,
        )
        assertEquals(TerminalMessage.MIN_ROWS, tinyRows)
    }

    @Test fun decckmTogglesAppCursorKeysResetsProperlyAndQuickKeysEmitSs3OrCsi() {
        val screen = TerminalScreen(initialCols = 40, initialRows = 10)
        assertFalse(screen.snapshot().appCursorKeys)

        screen.write("\u001b[?1h".toByteArray(Charsets.UTF_8))
        assertTrue(screen.snapshot().appCursorKeys)

        screen.write("\u001b[?1l".toByteArray(Charsets.UTF_8))
        assertFalse(screen.snapshot().appCursorKeys)

        // ESC c (RIS full reset) resets appCursorKeys back to false
        screen.write("\u001b[?1h".toByteArray(Charsets.UTF_8))
        assertTrue(screen.snapshot().appCursorKeys)
        screen.write("\u001bc".toByteArray(Charsets.UTF_8))
        assertFalse(screen.snapshot().appCursorKeys)

        // reset() also resets appCursorKeys back to false
        screen.write("\u001b[?1h".toByteArray(Charsets.UTF_8))
        assertTrue(screen.snapshot().appCursorKeys)
        screen.reset()
        assertFalse(screen.snapshot().appCursorKeys)

        // Quick keys emit CSI by default and SS3 when appCursorKeys == true
        val normalKeys = TerminalKeys.quickKeys(appCursorKeys = false).toMap()
        assertArrayEquals("\u001b[A".toByteArray(Charsets.US_ASCII), normalKeys["↑"])
        assertArrayEquals("\u001b[B".toByteArray(Charsets.US_ASCII), normalKeys["↓"])
        assertArrayEquals("\u001b[D".toByteArray(Charsets.US_ASCII), normalKeys["←"])
        assertArrayEquals("\u001b[C".toByteArray(Charsets.US_ASCII), normalKeys["→"])

        val appKeys = TerminalKeys.quickKeys(appCursorKeys = true).toMap()
        assertArrayEquals("\u001bOA".toByteArray(Charsets.US_ASCII), appKeys["↑"])
        assertArrayEquals("\u001bOB".toByteArray(Charsets.US_ASCII), appKeys["↓"])
        assertArrayEquals("\u001bOD".toByteArray(Charsets.US_ASCII), appKeys["←"])
        assertArrayEquals("\u001bOC".toByteArray(Charsets.US_ASCII), appKeys["→"])
    }
}
