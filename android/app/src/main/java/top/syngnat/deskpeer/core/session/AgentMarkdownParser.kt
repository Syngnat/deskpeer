package top.syngnat.deskpeer.core.session

sealed class AgentMarkdownBlock {
    data class Paragraph(val text: String) : AgentMarkdownBlock()
    data class Heading(val level: Int, val text: String) : AgentMarkdownBlock()
    data class CodeBlock(val language: String, val code: String) : AgentMarkdownBlock()
    data class BulletItem(val indent: Int, val text: String) : AgentMarkdownBlock()
    data class OrderedItem(val indent: Int, val marker: String, val text: String) : AgentMarkdownBlock()
    data class TaskItem(val indent: Int, val checked: Boolean, val text: String) : AgentMarkdownBlock()
    data class Blockquote(val text: String) : AgentMarkdownBlock()
    data object HorizontalRule : AgentMarkdownBlock()
    data class Table(
        val headers: List<String>,
        val aligns: List<String>,
        val rows: List<List<String>>,
    ) : AgentMarkdownBlock()
}

data class AgentInlineSpan(
    val text: String,
    val bold: Boolean = false,
    val italic: Boolean = false,
    val strike: Boolean = false,
    val code: Boolean = false,
    val linkUrl: String? = null,
)

fun parseAgentRichMarkdownBlocks(raw: String): List<AgentMarkdownBlock> {
    val normalized = raw.replace("\r\n", "\n").replace("\r", "\n")
    if (normalized.isBlank()) return emptyList()
    val lines = normalized.split("\n")
    val out = mutableListOf<AgentMarkdownBlock>()
    val paraLines = mutableListOf<String>()

    fun flushPara() {
        if (paraLines.isEmpty()) return
        val joined = paraLines.joinToString("\n").trim()
        if (joined.isNotEmpty()) {
            out += AgentMarkdownBlock.Paragraph(joined)
        }
        paraLines.clear()
    }

    var i = 0
    while (i < lines.size) {
        val line = lines[i]
        val trimmed = line.trim()
        if (trimmed.isEmpty()) {
            flushPara()
            i++
            continue
        }
        val fence = parseFenceOpen(trimmed)
        if (fence != null) {
            flushPara()
            i++
            val codeLines = mutableListOf<String>()
            while (i < lines.size) {
                if (isFenceClose(lines[i].trim(), fence.ch, fence.len)) {
                    i++
                    break
                }
                codeLines += lines[i]
                i++
            }
            out += AgentMarkdownBlock.CodeBlock(
                language = fence.lang,
                code = codeLines.joinToString("\n").trimEnd('\n'),
            )
            continue
        }
        if (isHorizontalRuleLine(trimmed)) {
            flushPara()
            out += AgentMarkdownBlock.HorizontalRule
            i++
            continue
        }
        val heading = parseHeadingLine(trimmed)
        if (heading != null) {
            flushPara()
            out += heading
            i++
            continue
        }
        if (i + 1 < lines.size && isTableHeaderPair(line, lines[i + 1])) {
            flushPara()
            val headers = splitTableRow(line)
            val aligns = parseTableAlignments(lines[i + 1], headers.size)
            i += 2
            val rows = mutableListOf<List<String>>()
            while (i < lines.size && lines[i].contains('|') && lines[i].isNotBlank()) {
                if (parseFenceOpen(lines[i].trim()) != null) break
                val rawRow = splitTableRow(lines[i])
                val normalizedRow = List(headers.size) { col -> rawRow.getOrElse(col) { "" } }
                rows += normalizedRow
                i++
            }
            out += AgentMarkdownBlock.Table(headers = headers, aligns = aligns, rows = rows)
            continue
        }
        if (trimmed.startsWith(">")) {
            flushPara()
            val quoteLines = mutableListOf<String>()
            while (i < lines.size) {
                val qt = lines[i].trim()
                if (!qt.startsWith(">")) break
                quoteLines += qt.removePrefix(">").removePrefix(" ")
                i++
            }
            out += AgentMarkdownBlock.Blockquote(quoteLines.joinToString("\n").trim())
            continue
        }
        val listItem = parseListItemLine(line)
        if (listItem != null) {
            flushPara()
            out += listItem
            i++
            continue
        }
        paraLines += line
        i++
    }
    flushPara()
    return out
}

fun parseAgentInlineMarkdown(raw: String): List<AgentInlineSpan> {
    if (raw.isEmpty()) return emptyList()
    val out = mutableListOf<AgentInlineSpan>()
    appendInlineSpans(raw, bold = false, italic = false, strike = false, out = out)
    return out
}

private data class FenceSpec(val ch: Char, val len: Int, val lang: String)

private fun parseFenceOpen(trimmed: String): FenceSpec? {
    if (trimmed.length < 3) return null
    val ch = trimmed[0]
    if (ch != '`' && ch != '~') return null
    var n = 0
    while (n < trimmed.length && trimmed[n] == ch) n++
    if (n < 3) return null
    val rest = trimmed.substring(n).trim()
    if (ch == '`' && rest.contains('`')) return null
    val lang = rest.substringBefore(' ').substringBefore('\t')
    return FenceSpec(ch, n, lang)
}

private fun isFenceClose(trimmed: String, ch: Char, minLen: Int): Boolean {
    if (trimmed.length < minLen) return false
    return trimmed.all { it == ch }
}

private fun isHorizontalRuleLine(trimmed: String): Boolean {
    if (trimmed.length < 3) return false
    var marker: Char? = null
    var count = 0
    for (c in trimmed) {
        if (c == ' ' || c == '\t') continue
        if (c != '-' && c != '*' && c != '_') return false
        if (marker == null) marker = c else if (c != marker) return false
        count++
    }
    return count >= 3
}

private fun parseHeadingLine(trimmed: String): AgentMarkdownBlock.Heading? {
    var n = 0
    while (n < trimmed.length && n < 6 && trimmed[n] == '#') n++
    if (n == 0 || n >= trimmed.length || trimmed[n] != ' ') return null
    val text = trimmed.substring(n + 1).trim().trimEnd(' ', '\t', '#')
    if (text.isEmpty()) return null
    return AgentMarkdownBlock.Heading(level = n, text = text)
}

private fun parseListItemLine(line: String): AgentMarkdownBlock? {
    var spaces = 0
    var i = 0
    while (i < line.length) {
        when (line[i]) {
            ' ' -> { spaces++; i++ }
            '\t' -> { spaces += 2; i++ }
            else -> break
        }
    }
    val indent = (spaces / 2).coerceAtMost(4)
    val rest = line.substring(i)
    if (rest.length >= 2 && (rest[0] == '-' || rest[0] == '*' || rest[0] == '+') && (rest[1] == ' ' || rest[1] == '\t')) {
        val body = rest.substring(2).trim()
        if (body.startsWith("[ ] ") || body == "[ ]") {
            return AgentMarkdownBlock.TaskItem(indent, checked = false, text = body.removePrefix("[ ]").trim())
        }
        if (body.startsWith("[x] ") || body.startsWith("[X] ") || body == "[x]" || body == "[X]") {
            return AgentMarkdownBlock.TaskItem(indent, checked = true, text = body.substring(3).trim())
        }
        return AgentMarkdownBlock.BulletItem(indent, body)
    }
    var j = 0
    while (j < rest.length && j < 4 && rest[j] in '0'..'9') j++
    if (j > 0 && j + 1 < rest.length && (rest[j] == '.' || rest[j] == ')') && (rest[j + 1] == ' ' || rest[j + 1] == '\t')) {
        return AgentMarkdownBlock.OrderedItem(
            indent = indent,
            marker = rest.substring(0, j + 1),
            text = rest.substring(j + 2).trim(),
        )
    }
    return null
}

private fun isTableHeaderPair(headerLine: String, sepLine: String): Boolean {
    if (!headerLine.contains('|') || !sepLine.contains('|')) return false
    val headers = splitTableRow(headerLine)
    val seps = splitTableRow(sepLine)
    if (headers.isEmpty() || seps.size != headers.size) return false
    return seps.all { cell ->
        val c = cell.trim().removePrefix(":").removeSuffix(":")
        c.length >= 3 && c.all { it == '-' }
    }
}

private fun splitTableRow(line: String): List<String> =
    line.trim().removePrefix("|").removeSuffix("|").split("|").map { it.trim() }

private fun parseTableAlignments(sepLine: String, count: Int): List<String> {
    val seps = splitTableRow(sepLine)
    return List(count) { idx ->
        val c = seps.getOrElse(idx) { "" }.trim()
        val left = c.startsWith(":")
        val right = c.endsWith(":")
        when {
            left && right -> "center"
            right -> "right"
            else -> "left"
        }
    }
}

private fun appendInlineSpans(
    raw: String,
    bold: Boolean,
    italic: Boolean,
    strike: Boolean,
    out: MutableList<AgentInlineSpan>,
) {
    val n = raw.length
    var i = 0
    val plain = StringBuilder()

    fun flushPlain() {
        if (plain.isEmpty()) return
        out += AgentInlineSpan(text = plain.toString(), bold = bold, italic = italic, strike = strike)
        plain.setLength(0)
    }

    while (i < n) {
        // 1. Inline code (`...` or ``...``)
        if (raw[i] == '`') {
            var ticks = 0
            while (i + ticks < n && raw[i + ticks] == '`') ticks++
            val delim = raw.substring(i, i + ticks)
            val closeIdx = raw.indexOf(delim, i + ticks)
            if (closeIdx > i + ticks) {
                flushPlain()
                var code = raw.substring(i + ticks, closeIdx)
                if (ticks > 1 && code.length >= 2 && code.first() == ' ' && code.last() == ' ') {
                    code = code.substring(1, code.length - 1)
                }
                out += AgentInlineSpan(text = code, bold = bold, italic = italic, strike = strike, code = true)
                i = closeIdx + ticks
                continue
            }
        }
        // 2. Link [label](url)
        if (raw[i] == '[') {
            val link = parseMarkdownLink(raw, i)
            if (link != null) {
                flushPlain()
                out += AgentInlineSpan(
                    text = link.label,
                    bold = bold,
                    italic = italic,
                    strike = strike,
                    linkUrl = link.url,
                )
                i = link.nextIndex
                continue
            }
        }
        // 3. Bold + Italic (***...***)
        if (raw.startsWith("***", i) && !bold && !italic) {
            val end = findClosingDelim(raw, i + 3, "***")
            if (end > i + 3) {
                flushPlain()
                appendInlineSpans(raw.substring(i + 3, end).trimEnd(' ', '\t'), true, true, strike, out)
                i = end + 3
                continue
            }
        }
        // 4. Bold (**...**)
        if (raw.startsWith("**", i) && !bold) {
            val end = findClosingDelim(raw, i + 2, "**")
            if (end > i + 2) {
                flushPlain()
                appendInlineSpans(raw.substring(i + 2, end).trimEnd(' ', '\t'), true, italic, strike, out)
                i = end + 2
                continue
            }
        }
        // 5. Strikethrough (~~...~~)
        if (raw.startsWith("~~", i) && !strike) {
            val end = findClosingDelim(raw, i + 2, "~~")
            if (end > i + 2) {
                flushPlain()
                appendInlineSpans(raw.substring(i + 2, end).trimEnd(' ', '\t'), bold, italic, true, out)
                i = end + 2
                continue
            }
        }
        // 6. Italic (*...* or word-bounded _..._)
        if ((raw[i] == '*' || raw[i] == '_') && !italic) {
            val ch = raw[i]
            if (ch == '_' && i > 0 && raw[i - 1].isLetterOrDigit()) {
                plain.append(ch)
                i++
                continue
            }
            if (i + 1 < n && raw[i + 1] != ch && raw[i + 1] != ' ') {
                val end = findSingleItalicClose(raw, i + 1, ch)
                if (end > i + 1) {
                    flushPlain()
                    appendInlineSpans(raw.substring(i + 1, end), bold, true, strike, out)
                    i = end + 1
                    continue
                }
            }
        }
        plain.append(raw[i])
        i++
    }
    flushPlain()
}

private data class ParsedLink(val label: String, val url: String, val nextIndex: Int)

private fun parseMarkdownLink(s: String, start: Int): ParsedLink? {
    val closeBracket = s.indexOf(']', start + 1)
    if (closeBracket <= start + 1) return null
    if (closeBracket + 1 >= s.length || s[closeBracket + 1] != '(') return null
    val closeParen = s.indexOf(')', closeBracket + 2)
    if (closeParen <= closeBracket + 2) return null
    val label = s.substring(start + 1, closeBracket).trim()
    val url = s.substring(closeBracket + 2, closeParen).trim()
    if (label.isEmpty() || url.isEmpty() || url.any { it == ' ' || it == '\t' || it == '\n' }) return null
    return ParsedLink(label, url, closeParen + 1)
}

private fun findClosingDelim(s: String, start: Int, delim: String): Int {
    if (start >= s.length || s[start] == ' ' || s[start] == '\t' || s[start] == '\n') return -1
    var i = start
    while (i < s.length) {
        if (s[i] == '`') {
            var ticks = 0
            while (i + ticks < s.length && s[i + ticks] == '`') ticks++
            val d = s.substring(i, i + ticks)
            val close = s.indexOf(d, i + ticks)
            if (close > i + ticks) {
                i = close + ticks
                continue
            }
        }
        if (s.startsWith(delim, i) && i > start) {
            if (s[i - 1] != ' ' && s[i - 1] != '\t') return i
            val after = i + delim.length
            if (after >= s.length || !s[after].isLetterOrDigit()) return i
        }
        i++
    }
    return -1
}

private fun findSingleItalicClose(s: String, start: Int, ch: Char): Int {
    var i = start
    while (i < s.length) {
        if (s[i] == '`') {
            val close = s.indexOf('`', i + 1)
            if (close > i + 1) {
                i = close + 1
                continue
            }
        }
        if (s[i] == ch && s[i - 1] != ' ' && s[i - 1] != '\t') {
            if (i + 1 < s.length && s[i + 1] == ch) {
                i += 2
                continue
            }
            if (ch == '_' && i + 1 < s.length && s[i + 1].isLetterOrDigit()) {
                i++
                continue
            }
            return i
        }
        i++
    }
    return -1
}
