package top.syngnat.deskpeer.core.session

import top.syngnat.deskpeer.core.model.TerminalMessage
import top.syngnat.deskpeer.core.model.Wire

data class TerminalSnapshot(
    val lines: List<String>,
    val cursorRow: Int,
    val cursorCol: Int,
    val cols: Int,
    val rows: Int,
    val title: String,
    val altScreen: Boolean = false,
    val appCursorKeys: Boolean = false,
)

object TerminalKeys {
    val ESC: ByteArray = byteArrayOf(0x1B)
    val TAB: ByteArray = byteArrayOf('\t'.code.toByte())
    val SHIFT_TAB: ByteArray = "\u001b[Z".toByteArray(Charsets.US_ASCII)
    val BACKSPACE: ByteArray = byteArrayOf(0x7F)
    val CTRL_C: ByteArray = byteArrayOf(0x03)
    val CTRL_D: ByteArray = byteArrayOf(0x04)
    val ENTER: ByteArray = byteArrayOf('\r'.code.toByte())
    val ARROW_UP: ByteArray = "\u001b[A".toByteArray(Charsets.US_ASCII)
    val ARROW_DOWN: ByteArray = "\u001b[B".toByteArray(Charsets.US_ASCII)
    val ARROW_LEFT: ByteArray = "\u001b[D".toByteArray(Charsets.US_ASCII)
    val ARROW_RIGHT: ByteArray = "\u001b[C".toByteArray(Charsets.US_ASCII)
    val APP_ARROW_UP: ByteArray = "\u001bOA".toByteArray(Charsets.US_ASCII)
    val APP_ARROW_DOWN: ByteArray = "\u001bOB".toByteArray(Charsets.US_ASCII)
    val APP_ARROW_LEFT: ByteArray = "\u001bOD".toByteArray(Charsets.US_ASCII)
    val APP_ARROW_RIGHT: ByteArray = "\u001bOC".toByteArray(Charsets.US_ASCII)

    fun quickKeys(appCursorKeys: Boolean = false): List<Pair<String, ByteArray>> = listOf(
        "Esc" to ESC,
        "Tab" to TAB,
        "Shift+Tab" to SHIFT_TAB,
        "⌫" to BACKSPACE,
        "Ctrl+C" to CTRL_C,
        "Ctrl+D" to CTRL_D,
        "↑" to if (appCursorKeys) APP_ARROW_UP else ARROW_UP,
        "↓" to if (appCursorKeys) APP_ARROW_DOWN else ARROW_DOWN,
        "←" to if (appCursorKeys) APP_ARROW_LEFT else ARROW_LEFT,
        "→" to if (appCursorKeys) APP_ARROW_RIGHT else ARROW_RIGHT,
    )

    val quickKeys: List<Pair<String, ByteArray>> = quickKeys(appCursorKeys = false)

    fun ctrlByteForChar(ch: Char): ByteArray? {
        val code = when (ch) {
            in 'a'..'z' -> ch.code - 'a'.code + 1
            in 'A'..'Z' -> ch.code - 'A'.code + 1
            '@', ' ' -> 0x00
            '[' -> 0x1B
            '\\' -> 0x1C
            ']' -> 0x1D
            '^' -> 0x1E
            '_' -> 0x1F
            '?' -> 0x7F
            else -> return null
        }
        return byteArrayOf(code.toByte())
    }
}

object TerminalLayoutMath {
    const val DEFAULT_FONT_SIZE_SP = 13f
    const val DEFAULT_LINE_HEIGHT_SP = 18f
    const val MAX_MOBILE_COLS = 160
    const val MAX_MOBILE_ROWS = 60

    /**
     * Computes terminal grid (cols, rows) from measured viewport pixels, accounting for
     * both display density and user accessibility [fontScale], and clamping rows down to
     * [TerminalMessage.MIN_ROWS] (5) so portrait soft keyboards never clip bottom TUI rows.
     */
    fun calculateGridSize(
        widthPx: Int,
        heightPx: Int,
        density: Float,
        fontScale: Float,
        horizontalPaddingDp: Float = 24f,
        verticalPaddingDp: Float = 20f,
        fontSizeSp: Float = DEFAULT_FONT_SIZE_SP,
        lineHeightSp: Float = DEFAULT_LINE_HEIGHT_SP,
    ): Pair<Int, Int> {
        val safeDensity = density.coerceAtLeast(0.5f)
        val safeFontScale = fontScale.coerceAtLeast(0.5f)
        val widthDp = (widthPx / safeDensity) - horizontalPaddingDp
        val heightDp = (heightPx / safeDensity) - verticalPaddingDp
        val cellWidthDp = (fontSizeSp * 0.6f * safeFontScale).coerceAtLeast(4f)
        val cellHeightDp = (lineHeightSp * safeFontScale).coerceAtLeast(8f)
        val cols = (widthDp / cellWidthDp).toInt().coerceIn(TerminalMessage.MIN_COLS, MAX_MOBILE_COLS)
        val rows = (heightDp / cellHeightDp).toInt().coerceIn(TerminalMessage.MIN_ROWS, MAX_MOBILE_ROWS)
        return cols to rows
    }
}

/**
 * Thread-safe lightweight VT100/ANSI terminal grid with scrollback, matching
 * Go `internal/terminal/vt.go`. Strips ANSI styling/escape sequences cleanly
 * while preserving cursor moves, carriage returns, backspaces, screen clears,
 * UTF-8 chunks split across packets, and OSC window titles.
 */
class TerminalScreen(
    initialCols: Int = Wire.TERMINAL_DEFAULT_COLS,
    initialRows: Int = Wire.TERMINAL_DEFAULT_ROWS,
    private val maxScrollback: Int = DEFAULT_MAX_SCROLLBACK,
) {
    private enum class VtState {
        NORMAL,
        ESC,
        ESC_CHARSET,
        CSI,
        OSC,
        OSC_ESC,
        STR,
        STR_ESC,
    }

    private val lock = Any()
    private var cols: Int
    private var rows: Int
    private var grid: Array<IntArray>
    private val scrollback = ArrayDeque<String>()
    private var curRow = 0
    private var curCol = 0
    private var savedRow = 0
    private var savedCol = 0
    private var scrollTop = 0
    private var scrollBottom: Int
    private var altScreenActive = false
    private var appCursorKeys = false
    private var mainGrid: Array<IntArray>? = null
    private var mainCurRow = 0
    private var mainCurCol = 0
    private var mainSavedRow = 0
    private var mainSavedCol = 0
    private var mainScrollTop = 0
    private var mainScrollBottom = 0
    private var title = ""
    private var state = VtState.NORMAL
    private val csiBuf = StringBuilder()
    private val oscBuf = StringBuilder()
    private var utf8Pending = ByteArray(0)

    init {
        val (clampedCols, clampedRows) = TerminalMessage.clampSize(initialCols, initialRows)
        cols = clampedCols
        rows = clampedRows
        scrollBottom = rows - 1
        grid = Array(rows) { makeBlankRow(cols) }
    }

    fun resize(newCols: Int, newRows: Int) {
        val (clampedCols, clampedRows) = TerminalMessage.clampSize(newCols, newRows)
        synchronized(lock) {
            if (clampedCols == cols && clampedRows == rows) return
            grid = resizeGrid(grid, clampedCols, clampedRows)
            mainGrid?.let { saved ->
                mainGrid = resizeGrid(saved, clampedCols, clampedRows)
                mainCurRow = clampPos(mainCurRow, clampedRows)
                mainCurCol = clampPos(mainCurCol, clampedCols)
                mainSavedRow = clampPos(mainSavedRow, clampedRows)
                mainSavedCol = clampPos(mainSavedCol, clampedCols)
                mainScrollTop = 0
                mainScrollBottom = clampedRows - 1
            }
            cols = clampedCols
            rows = clampedRows
            scrollTop = 0
            scrollBottom = rows - 1
            curRow = clampPos(curRow, rows)
            curCol = clampPos(curCol, cols)
            savedRow = clampPos(savedRow, rows)
            savedCol = clampPos(savedCol, cols)
        }
    }

    fun write(bytes: ByteArray) {
        if (bytes.isEmpty()) return
        synchronized(lock) {
            val buf = if (utf8Pending.isNotEmpty()) {
                val merged = ByteArray(utf8Pending.size + bytes.size)
                System.arraycopy(utf8Pending, 0, merged, 0, utf8Pending.size)
                System.arraycopy(bytes, 0, merged, utf8Pending.size, bytes.size)
                utf8Pending = ByteArray(0)
                merged
            } else {
                bytes
            }
            var i = 0
            while (i < buf.size) {
                val b0 = buf[i].toInt() and 0xFF
                if (b0 < 0x80) {
                    feedCodePoint(b0)
                    i += 1
                    continue
                }
                val expectedLen = when {
                    b0 in 0xC2..0xDF -> 2
                    b0 in 0xE0..0xEF -> 3
                    b0 in 0xF0..0xF4 -> 4
                    else -> 0
                }
                if (expectedLen == 0) {
                    feedCodePoint(REPLACEMENT_CHAR)
                    i += 1
                    continue
                }
                val remaining = buf.size - i
                if (remaining < expectedLen) {
                    var prefixValid = true
                    for (j in 1 until remaining) {
                        if ((buf[i + j].toInt() and 0xC0) != 0x80) {
                            prefixValid = false
                            break
                        }
                    }
                    if (prefixValid) {
                        utf8Pending = buf.copyOfRange(i, buf.size)
                        break
                    } else {
                        feedCodePoint(REPLACEMENT_CHAR)
                        i += 1
                        continue
                    }
                }
                val decoded = decodeUtf8Sequence(buf, i, expectedLen)
                if (decoded >= 0) {
                    feedCodePoint(decoded)
                    i += expectedLen
                } else {
                    feedCodePoint(REPLACEMENT_CHAR)
                    i += 1
                }
            }
        }
    }

    fun clear() {
        synchronized(lock) {
            if (!altScreenActive) {
                scrollback.clear()
            }
            resetGrid()
        }
    }

    /**
     * Full terminal reset used when restarting a PTY or switching agents:
     * leaves alt-screen, clears scrollback/title, and resets VT parser state.
     */
    fun reset() {
        synchronized(lock) {
            fullReset()
        }
    }

    fun snapshot(): TerminalSnapshot {
        synchronized(lock) {
            var lastNonEmpty = curRow
            for (r in rows - 1 downTo lastNonEmpty + 1) {
                if (trimRow(grid[r]).isNotEmpty()) {
                    lastNonEmpty = r
                    break
                }
            }
            val includeScrollback = !altScreenActive
            val scrollOffset = if (includeScrollback) scrollback.size else 0
            val out = ArrayList<String>(scrollOffset + lastNonEmpty + 1)
            if (includeScrollback) {
                out.addAll(scrollback)
            }
            for (r in 0..lastNonEmpty) {
                out.add(trimRow(grid[r]))
            }
            return TerminalSnapshot(
                lines = out,
                cursorRow = scrollOffset + curRow,
                cursorCol = curCol,
                cols = cols,
                rows = rows,
                title = title,
                altScreen = altScreenActive,
                appCursorKeys = appCursorKeys,
            )
        }
    }

    private fun resetGrid() {
        grid = Array(rows) { makeBlankRow(cols) }
        curRow = 0
        curCol = 0
        scrollTop = 0
        scrollBottom = rows - 1
    }

    private fun fullReset() {
        altScreenActive = false
        appCursorKeys = false
        mainGrid = null
        mainCurRow = 0
        mainCurCol = 0
        mainSavedRow = 0
        mainSavedCol = 0
        mainScrollTop = 0
        mainScrollBottom = rows - 1
        savedRow = 0
        savedCol = 0
        title = ""
        state = VtState.NORMAL
        csiBuf.setLength(0)
        oscBuf.setLength(0)
        utf8Pending = ByteArray(0)
        scrollback.clear()
        resetGrid()
    }

    private fun feedCodePoint(cp: Int) {
        when (state) {
            VtState.NORMAL -> handleNormal(cp)
            VtState.ESC -> handleEsc(cp)
            VtState.ESC_CHARSET -> state = VtState.NORMAL
            VtState.CSI -> handleCsi(cp)
            VtState.OSC -> when (cp) {
                0x07 -> {
                    commitOsc()
                    state = VtState.NORMAL
                }
                0x1B -> state = VtState.OSC_ESC
                else -> if (oscBuf.length < MAX_OSC_LEN) {
                    oscBuf.appendCodePoint(cp)
                }
            }
            VtState.OSC_ESC -> {
                if (cp == '\\'.code) {
                    commitOsc()
                }
                state = VtState.NORMAL
            }
            VtState.STR -> when (cp) {
                0x1B -> state = VtState.STR_ESC
                0x07 -> state = VtState.NORMAL
                else -> Unit
            }
            VtState.STR_ESC -> {
                if (cp == '\\'.code) {
                    state = VtState.NORMAL
                } else if (cp != 0x1B) {
                    state = VtState.STR
                }
            }
        }
    }

    private fun handleNormal(cp: Int) {
        when (cp) {
            0x1B -> state = VtState.ESC
            '\r'.code -> curCol = 0
            '\n'.code, 0x0B, 0x0C -> lineFeed()
            '\b'.code -> {
                if (curCol >= cols) curCol = cols - 1
                if (curCol > 0) curCol--
            }
            '\t'.code -> {
                val next = ((curCol / 8) + 1) * 8
                curCol = if (next >= cols) cols - 1 else next
            }
            0x00, 0x07, 0x0E, 0x0F -> Unit
            else -> {
                if (cp < 0x20 || cp == 0x7F) return
                val width = codePointDisplayWidth(cp)
                if (width == 0) return
                if (width == 2 && cols >= 2) {
                    if (curCol >= cols - 1) {
                        if (curCol == cols - 1) {
                            clearWideBoundary(grid[curRow], curCol)
                            grid[curRow][curCol] = SPACE_CP
                        }
                        curCol = 0
                        lineFeed()
                    }
                    val row = grid[curRow]
                    clearWideBoundary(row, curCol)
                    clearWideBoundary(row, curCol + 1)
                    row[curCol] = cp
                    row[curCol + 1] = WIDE_CONTINUATION
                    curCol += 2
                    return
                }
                if (curCol >= cols) {
                    curCol = 0
                    lineFeed()
                }
                val row = grid[curRow]
                clearWideBoundary(row, curCol)
                row[curCol] = cp
                curCol++
            }
        }
    }

    private fun handleEsc(cp: Int) {
        when (cp) {
            '['.code -> {
                csiBuf.setLength(0)
                state = VtState.CSI
            }
            ']'.code -> {
                oscBuf.setLength(0)
                state = VtState.OSC
            }
            '7'.code -> {
                savedRow = curRow
                savedCol = curCol
                state = VtState.NORMAL
            }
            '8'.code -> {
                curRow = clampPos(savedRow, rows)
                curCol = clampPos(savedCol, cols)
                state = VtState.NORMAL
            }
            'c'.code -> {
                fullReset()
                state = VtState.NORMAL
            }
            'D'.code -> {
                lineFeed()
                state = VtState.NORMAL
            }
            'E'.code -> {
                curCol = 0
                lineFeed()
                state = VtState.NORMAL
            }
            'M'.code -> {
                reverseIndex()
                state = VtState.NORMAL
            }
            'P'.code, '_'.code, '^'.code, 'X'.code -> state = VtState.STR
            '('.code, ')'.code, '*'.code, '+'.code -> state = VtState.ESC_CHARSET
            else -> state = VtState.NORMAL
        }
    }

    private fun handleCsi(cp: Int) {
        if (cp in 0x40..0x7E) {
            dispatchCsi(csiBuf.toString(), cp.toChar())
            csiBuf.setLength(0)
            state = VtState.NORMAL
            return
        }
        if (csiBuf.length < MAX_CSI_LEN) {
            csiBuf.appendCodePoint(cp)
        }
    }

    private fun dispatchCsi(rawParams: String, cmd: Char) {
        if (rawParams.startsWith("?")) {
            if (cmd == 'h' || cmd == 'l') {
                dispatchDecPrivateMode(rawParams.substring(1), enable = cmd == 'h')
            }
            return
        }
        if (rawParams.startsWith(">") || rawParams.startsWith("=") || rawParams.startsWith("<")) return
        if (rawParams.any { it in CSI_INTERMEDIATE_CHARS }) return
        val params = parseCsiParams(rawParams)
        fun arg(idx: Int, defaultVal: Int): Int {
            val v = params.getOrNull(idx) ?: 0
            return if (v > 0) v else defaultVal
        }
        when (cmd) {
            'A' -> curRow = clampPos(curRow - arg(0, 1), rows)
            'B' -> curRow = clampPos(curRow + arg(0, 1), rows)
            'C' -> curCol = clampPos(curCol + arg(0, 1), cols)
            'D' -> curCol = clampPos(curCol - arg(0, 1), cols)
            'E' -> {
                curRow = clampPos(curRow + arg(0, 1), rows)
                curCol = 0
            }
            'F' -> {
                curRow = clampPos(curRow - arg(0, 1), rows)
                curCol = 0
            }
            'G' -> curCol = clampPos(arg(0, 1) - 1, cols)
            'd' -> curRow = clampPos(arg(0, 1) - 1, rows)
            'e' -> curRow = clampPos(curRow + arg(0, 1), rows)
            'H', 'f' -> {
                curRow = clampPos(arg(0, 1) - 1, rows)
                curCol = clampPos(arg(1, 1) - 1, cols)
            }
            'J' -> eraseDisplay(params.getOrNull(0) ?: 0)
            'K' -> eraseLine(params.getOrNull(0) ?: 0)
            'L' -> {
                if (curRow in scrollTop..scrollBottom) {
                    scrollRegionDown(curRow, scrollBottom, arg(0, 1))
                    curCol = 0
                }
            }
            'M' -> {
                if (curRow in scrollTop..scrollBottom) {
                    scrollRegionUp(curRow, scrollBottom, arg(0, 1), pushScrollback = false)
                    curCol = 0
                }
            }
            '@' -> insertChars(arg(0, 1))
            'P' -> deleteChars(arg(0, 1))
            'X' -> eraseChars(arg(0, 1))
            'S' -> scrollRegionUp(
                scrollTop,
                scrollBottom,
                arg(0, 1),
                pushScrollback = !altScreenActive && scrollTop == 0 && scrollBottom == rows - 1,
            )
            'T' -> scrollRegionDown(scrollTop, scrollBottom, arg(0, 1))
            'r' -> setScrollRegion(params)
            's' -> {
                savedRow = curRow
                savedCol = curCol
            }
            'u' -> {
                curRow = clampPos(savedRow, rows)
                curCol = clampPos(savedCol, cols)
            }
            'm' -> Unit
        }
    }

    private fun dispatchDecPrivateMode(rawParams: String, enable: Boolean) {
        val modes = parseCsiParams(rawParams)
        for (mode in modes) {
            when (mode) {
                1 -> appCursorKeys = enable
                1049 -> if (enable) {
                    enterAltScreen(saveCursor = true, clearAlt = true)
                } else {
                    leaveAltScreen(restoreCursor = true)
                }
                1047 -> if (enable) {
                    enterAltScreen(saveCursor = false, clearAlt = true)
                } else {
                    leaveAltScreen(restoreCursor = false)
                }
                47 -> if (enable) {
                    enterAltScreen(saveCursor = false, clearAlt = false)
                } else {
                    leaveAltScreen(restoreCursor = false)
                }
                1048 -> if (enable) {
                    savedRow = curRow
                    savedCol = curCol
                } else {
                    curRow = clampPos(savedRow, rows)
                    curCol = clampPos(savedCol, cols)
                }
            }
        }
    }

    private fun enterAltScreen(saveCursor: Boolean, clearAlt: Boolean) {
        if (saveCursor) {
            savedRow = curRow
            savedCol = curCol
        }
        if (!altScreenActive) {
            mainGrid = grid
            mainCurRow = curRow
            mainCurCol = curCol
            mainSavedRow = savedRow
            mainSavedCol = savedCol
            mainScrollTop = scrollTop
            mainScrollBottom = scrollBottom
            altScreenActive = true
            grid = Array(rows) { makeBlankRow(cols) }
            scrollTop = 0
            scrollBottom = rows - 1
            if (clearAlt) {
                curRow = 0
                curCol = 0
            }
        } else if (clearAlt) {
            grid = Array(rows) { makeBlankRow(cols) }
            curRow = 0
            curCol = 0
            scrollTop = 0
            scrollBottom = rows - 1
        }
    }

    private fun leaveAltScreen(restoreCursor: Boolean) {
        if (altScreenActive) {
            grid = mainGrid ?: Array(rows) { makeBlankRow(cols) }
            mainGrid = null
            altScreenActive = false
            scrollTop = mainScrollTop.coerceIn(0, rows - 1)
            scrollBottom = mainScrollBottom.coerceIn(scrollTop, rows - 1)
            savedRow = clampPos(mainSavedRow, rows)
            savedCol = clampPos(mainSavedCol, cols)
            if (restoreCursor) {
                curRow = savedRow
                curCol = savedCol
            } else {
                curRow = clampPos(mainCurRow, rows)
                curCol = clampPos(mainCurCol, cols)
            }
        } else if (restoreCursor) {
            curRow = clampPos(savedRow, rows)
            curCol = clampPos(savedCol, cols)
        }
    }

    private fun setScrollRegion(params: IntArray) {
        val topParam = params.getOrNull(0) ?: 0
        val bottomParam = params.getOrNull(1) ?: 0
        val top = (if (topParam > 0) topParam - 1 else 0).coerceIn(0, rows - 1)
        val bottom = (if (bottomParam > 0) bottomParam - 1 else rows - 1).coerceIn(0, rows - 1)
        if (top < bottom) {
            scrollTop = top
            scrollBottom = bottom
        } else {
            scrollTop = 0
            scrollBottom = rows - 1
        }
        curRow = 0
        curCol = 0
    }

    private fun insertChars(count: Int) {
        if (count <= 0) return
        val col = clampPos(curCol, cols)
        val n = count.coerceAtMost(cols - col)
        if (n <= 0) return
        val row = grid[curRow]
        clearWideBoundary(row, col)
        if (cols - n < cols) {
            clearWideBoundary(row, cols - n)
        }
        for (c in cols - 1 downTo col + n) {
            row[c] = row[c - n]
        }
        for (c in col until minOf(cols, col + n)) {
            row[c] = SPACE_CP
        }
        if (cols > 0 && codePointDisplayWidth(row[cols - 1]) == 2) {
            row[cols - 1] = SPACE_CP
        }
    }

    private fun deleteChars(count: Int) {
        if (count <= 0) return
        val col = clampPos(curCol, cols)
        val n = count.coerceAtMost(cols - col)
        if (n <= 0) return
        val row = grid[curRow]
        clearWideBoundary(row, col)
        if (col + n < cols) {
            clearWideBoundary(row, col + n)
        }
        for (c in col until cols - n) {
            row[c] = row[c + n]
        }
        for (c in cols - n until cols) {
            row[c] = SPACE_CP
        }
    }

    private fun eraseChars(count: Int) {
        if (count <= 0) return
        val col = clampPos(curCol, cols)
        val n = count.coerceAtMost(cols - col)
        if (n <= 0) return
        val row = grid[curRow]
        clearWideBoundary(row, col)
        if (col + n - 1 < cols) {
            clearWideBoundary(row, col + n - 1)
        }
        for (c in col until col + n) {
            row[c] = SPACE_CP
        }
    }

    private fun eraseDisplay(mode: Int) {
        when (mode) {
            0 -> {
                eraseLine(0)
                for (r in curRow + 1 until rows) {
                    grid[r] = makeBlankRow(cols)
                }
            }
            1 -> {
                for (r in 0 until curRow) {
                    grid[r] = makeBlankRow(cols)
                }
                eraseLine(1)
            }
            2, 3 -> {
                for (r in 0 until rows) {
                    grid[r] = makeBlankRow(cols)
                }
                if (mode == 3 && !altScreenActive) {
                    scrollback.clear()
                }
            }
        }
    }

    private fun eraseLine(mode: Int) {
        val row = grid[curRow]
        when (mode) {
            0 -> {
                if (curCol < cols) {
                    clearWideBoundary(row, curCol)
                }
                for (c in curCol until cols) row[c] = SPACE_CP
            }
            1 -> {
                if (curCol < cols) {
                    clearWideBoundary(row, curCol)
                }
                val end = minOf(curCol, cols - 1)
                for (c in 0..end) row[c] = SPACE_CP
            }
            2 -> grid[curRow] = makeBlankRow(cols)
        }
    }

    private fun lineFeed() {
        if (curRow == scrollBottom) {
            scrollRegionUp(
                scrollTop,
                scrollBottom,
                count = 1,
                pushScrollback = !altScreenActive && scrollTop == 0 && scrollBottom == rows - 1,
            )
            return
        }
        if (curRow + 1 < rows) {
            curRow++
        }
    }

    private fun reverseIndex() {
        if (curRow == scrollTop) {
            scrollRegionDown(scrollTop, scrollBottom, count = 1)
            return
        }
        if (curRow > 0) {
            curRow--
        }
    }

    private fun scrollRegionUp(top: Int, bottom: Int, count: Int, pushScrollback: Boolean) {
        if (top < 0 || bottom >= rows || top > bottom || count <= 0) return
        val height = bottom - top + 1
        val n = count.coerceAtMost(height)
        if (pushScrollback) {
            for (i in 0 until n) {
                scrollback.addLast(trimRow(grid[top + i]))
            }
            while (scrollback.size > maxScrollback) {
                scrollback.removeFirst()
            }
        }
        for (r in top..(bottom - n)) {
            grid[r] = grid[r + n]
        }
        for (r in (bottom - n + 1)..bottom) {
            grid[r] = makeBlankRow(cols)
        }
    }

    private fun scrollRegionDown(top: Int, bottom: Int, count: Int) {
        if (top < 0 || bottom >= rows || top > bottom || count <= 0) return
        val height = bottom - top + 1
        val n = count.coerceAtMost(height)
        for (r in bottom downTo (top + n)) {
            grid[r] = grid[r - n]
        }
        for (r in top until (top + n)) {
            grid[r] = makeBlankRow(cols)
        }
    }

    private fun commitOsc() {
        val raw = oscBuf.toString()
        oscBuf.setLength(0)
        val sep = raw.indexOf(';')
        if (sep < 0) return
        val code = raw.substring(0, sep)
        if (code == "0" || code == "2") {
            title = raw.substring(sep + 1).trim()
        }
    }

    companion object {
        private const val DEFAULT_MAX_SCROLLBACK = 2000
        private const val MAX_CSI_LEN = 64
        private const val MAX_OSC_LEN = 512
        private const val SPACE_CP = ' '.code
        private const val WIDE_CONTINUATION = 0
        private const val REPLACEMENT_CHAR = 0xFFFD
        private const val CSI_INTERMEDIATE_CHARS = " !\"#$%&'()*+,-./"

        private fun makeBlankRow(cols: Int): IntArray = IntArray(cols) { SPACE_CP }

        private fun resizeGrid(source: Array<IntArray>, newCols: Int, newRows: Int): Array<IntArray> =
            Array(newRows) { r ->
                val row = makeBlankRow(newCols)
                if (r < source.size) {
                    val copyLen = minOf(newCols, source[r].size)
                    System.arraycopy(source[r], 0, row, 0, copyLen)
                    if (newCols > 0 && source[r].size > newCols && source[r][newCols] == WIDE_CONTINUATION) {
                        row[newCols - 1] = SPACE_CP
                    }
                }
                row
            }

        private fun clampPos(v: Int, limit: Int): Int = when {
            v < 0 -> 0
            v >= limit -> limit - 1
            else -> v
        }

        private fun clearWideBoundary(row: IntArray, col: Int) {
            if (col < 0 || col >= row.size) return
            if (row[col] == WIDE_CONTINUATION) {
                row[col] = SPACE_CP
                if (col > 0) {
                    row[col - 1] = SPACE_CP
                }
                return
            }
            if (col + 1 < row.size && row[col + 1] == WIDE_CONTINUATION) {
                row[col] = SPACE_CP
                row[col + 1] = SPACE_CP
            }
        }

        /**
         * Returns the monospace terminal cell width (0, 1, or 2) for [cp], matching Go
         * `internal/terminal/vt.go` (`runeDisplayWidth`): East Asian Wide/Fullwidth (UAX #11)
         * and wide emoji return 2; combining marks and zero-width joiners return 0; box-drawing
         * and narrow TUI glyphs remain 1.
         */
        internal fun codePointDisplayWidth(cp: Int): Int {
            if (cp < 0x20 || cp == 0x7F) return 0
            if (cp < 0x0300) return 1
            val type = Character.getType(cp)
            if (type == Character.NON_SPACING_MARK.toInt() || type == Character.ENCLOSING_MARK.toInt()) {
                return 0
            }
            return when {
                cp == 0x200B || cp == 0x200C || cp == 0x200D || cp == 0xFEFF || cp in 0xFE00..0xFE0F -> 0
                cp in 0x1100..0x115F ||
                    cp == 0x2329 || cp == 0x232A ||
                    cp in 0x2E80..0x303E ||
                    cp in 0x3040..0x33FF ||
                    cp in 0x3400..0x4DBF ||
                    cp in 0x4E00..0x9FFF ||
                    cp in 0xA000..0xA4CF ||
                    cp in 0xA960..0xA97C ||
                    cp in 0xAC00..0xD7A3 ||
                    cp in 0xF900..0xFAFF ||
                    cp in 0xFE10..0xFE19 ||
                    cp in 0xFE30..0xFE6F ||
                    cp in 0xFF01..0xFF60 ||
                    cp in 0xFFE0..0xFFE6 ||
                    cp in 0x1B000..0x1B12F ||
                    cp in 0x1B150..0x1B167 ||
                    cp in 0x20000..0x2FFFD ||
                    cp in 0x30000..0x3FFFD -> 2
                cp in 0x231A..0x231B ||
                    cp in 0x23E9..0x23EC ||
                    cp == 0x23F0 || cp == 0x23F3 ||
                    cp in 0x25FD..0x25FE ||
                    cp in 0x2614..0x2615 ||
                    cp in 0x2648..0x2653 ||
                    cp == 0x267F || cp == 0x2693 || cp == 0x26A1 ||
                    cp in 0x26AA..0x26AB ||
                    cp in 0x26BD..0x26BE ||
                    cp in 0x26C4..0x26C5 ||
                    cp == 0x26CE || cp == 0x26D4 || cp == 0x26EA ||
                    cp in 0x26F2..0x26F3 ||
                    cp == 0x26F5 || cp == 0x26FA || cp == 0x26FD ||
                    cp == 0x2705 || cp in 0x270A..0x270B ||
                    cp == 0x2728 || cp == 0x274C || cp == 0x274E ||
                    cp in 0x2753..0x2755 || cp == 0x2757 ||
                    cp in 0x2795..0x2797 || cp == 0x27B0 || cp == 0x27BF ||
                    cp in 0x2B1B..0x2B1C || cp == 0x2B50 || cp == 0x2B55 ||
                    cp in 0x1F300..0x1F64F ||
                    cp in 0x1F680..0x1F6FF ||
                    cp in 0x1F900..0x1F9FF ||
                    cp in 0x1FA70..0x1FAFF -> 2
                else -> 1
            }
        }

        private fun trimRow(row: IntArray): String {
            var end = row.size
            while (end > 0 && row[end - 1] == SPACE_CP) {
                end--
            }
            if (end == 0) return ""
            val sb = StringBuilder(end)
            for (i in 0 until end) {
                if (row[i] == WIDE_CONTINUATION) continue
                sb.appendCodePoint(row[i])
            }
            return sb.toString()
        }

        private fun parseCsiParams(raw: String): IntArray {
            if (raw.isEmpty()) return IntArray(0)
            val parts = raw.split(';')
            return IntArray(parts.size) { idx ->
                val n = parts[idx].toIntOrNull()
                if (n != null && n >= 0) n else 0
            }
        }

        private fun decodeUtf8Sequence(buf: ByteArray, offset: Int, len: Int): Int {
            val b0 = buf[offset].toInt() and 0xFF
            for (j in 1 until len) {
                if ((buf[offset + j].toInt() and 0xC0) != 0x80) return -1
            }
            return when (len) {
                2 -> {
                    val b1 = buf[offset + 1].toInt() and 0x3F
                    val cp = ((b0 and 0x1F) shl 6) or b1
                    if (cp < 0x80) -1 else cp
                }
                3 -> {
                    val b1 = buf[offset + 1].toInt() and 0x3F
                    val b2 = buf[offset + 2].toInt() and 0x3F
                    val cp = ((b0 and 0x0F) shl 12) or (b1 shl 6) or b2
                    if (cp < 0x800 || cp in 0xD800..0xDFFF) -1 else cp
                }
                4 -> {
                    val b1 = buf[offset + 1].toInt() and 0x3F
                    val b2 = buf[offset + 2].toInt() and 0x3F
                    val b3 = buf[offset + 3].toInt() and 0x3F
                    val cp = ((b0 and 0x07) shl 18) or (b1 shl 12) or (b2 shl 6) or b3
                    if (cp < 0x10000 || cp > 0x10FFFF) -1 else cp
                }
                else -> -1
            }
        }
    }
}
