import Foundation

public enum AgentMarkdownBlock: Equatable, Sendable {
    case paragraph(String)
    case heading(level: Int, text: String)
    case codeBlock(language: String, code: String)
    case bulletItem(indent: Int, text: String)
    case orderedItem(indent: Int, marker: String, text: String)
    case taskItem(indent: Int, checked: Bool, text: String)
    case blockquote(String)
    case horizontalRule
    case table(headers: [String], aligns: [String], rows: [[String]])
}

public struct AgentInlineSpan: Equatable, Sendable {
    public let text: String
    public let bold: Bool
    public let italic: Bool
    public let strike: Bool
    public let code: Bool
    public let linkURL: String?

    public init(
        text: String,
        bold: Bool = false,
        italic: Bool = false,
        strike: Bool = false,
        code: Bool = false,
        linkURL: String? = nil
    ) {
        self.text = text
        self.bold = bold
        self.italic = italic
        self.strike = strike
        self.code = code
        self.linkURL = linkURL
    }
}

public enum AgentMarkdownParser {
    internal struct CheckpointedParseResult {
        let blocks: [AgentMarkdownBlock]
        let safePrefix: String
        let safePrefixBlocks: [AgentMarkdownBlock]
    }

    internal static func normalizeNewlines(_ raw: String) -> String {
        guard raw.contains("\r") else { return raw }
        return raw
            .replacingOccurrences(of: "\r\n", with: "\n")
            .replacingOccurrences(of: "\r", with: "\n")
    }

    public static func parseBlocks(_ raw: String) -> [AgentMarkdownBlock] {
        parseNormalizedWithCheckpoint(normalizeNewlines(raw)).blocks
    }

    internal static func parseNormalizedWithCheckpoint(_ normalized: String) -> CheckpointedParseResult {
        if normalized.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return CheckpointedParseResult(blocks: [], safePrefix: "", safePrefixBlocks: [])
        }
        let lines = normalized.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
        var lineStartCharOffsets: [Int] = []
        lineStartCharOffsets.reserveCapacity(lines.count + 1)
        var runningChars = 0
        for (idx, ln) in lines.enumerated() {
            lineStartCharOffsets.append(runningChars)
            runningChars += ln.count
            if idx < lines.count - 1 {
                runningChars += 1
            }
        }
        lineStartCharOffsets.append(runningChars)

        var out: [AgentMarkdownBlock] = []
        var paraLines: [String] = []
        var safeCharOffset = 0
        var safeBlockCount = 0

        func recordSafeCheckpoint(nextLineIndex: Int) {
            // Only checkpoint after a line that was already terminated by '\n' (nextLineIndex < lines.count).
            if paraLines.isEmpty && nextLineIndex > 0 && nextLineIndex < lines.count {
                safeCharOffset = lineStartCharOffsets[nextLineIndex]
                safeBlockCount = out.count
            }
        }

        func flushPara() {
            if paraLines.isEmpty { return }
            let joined = paraLines.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
            if !joined.isEmpty {
                out.append(.paragraph(joined))
            }
            paraLines.removeAll(keepingCapacity: true)
        }

        var i = 0
        while i < lines.count {
            let line = lines[i]
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.isEmpty {
                flushPara()
                i += 1
                recordSafeCheckpoint(nextLineIndex: i)
                continue
            }
            if let fence = parseFenceOpen(trimmed) {
                flushPara()
                i += 1
                var codeLines: [String] = []
                var closedFenceLine: Int?
                while i < lines.count {
                    if isFenceClose(lines[i].trimmingCharacters(in: .whitespaces), ch: fence.ch, minLen: fence.len) {
                        closedFenceLine = i
                        i += 1
                        break
                    }
                    codeLines.append(lines[i])
                    i += 1
                }
                var body = codeLines.joined(separator: "\n")
                while body.hasSuffix("\n") { body.removeLast() }
                out.append(.codeBlock(language: fence.lang, code: body))
                if let closedLine = closedFenceLine, closedLine < lines.count - 1 {
                    recordSafeCheckpoint(nextLineIndex: i)
                }
                continue
            }
            if isHorizontalRuleLine(trimmed) {
                flushPara()
                out.append(.horizontalRule)
                i += 1
                recordSafeCheckpoint(nextLineIndex: i)
                continue
            }
            if let heading = parseHeadingLine(trimmed) {
                flushPara()
                out.append(heading)
                i += 1
                recordSafeCheckpoint(nextLineIndex: i)
                continue
            }
            if i + 1 < lines.count && isTableHeaderPair(line, lines[i + 1]) {
                flushPara()
                let headers = splitTableRow(line)
                let aligns = parseTableAlignments(lines[i + 1], count: headers.count)
                i += 2
                var rows: [[String]] = []
                while i < lines.count && lines[i].contains("|") && !lines[i].trimmingCharacters(in: .whitespaces).isEmpty {
                    if parseFenceOpen(lines[i].trimmingCharacters(in: .whitespaces)) != nil { break }
                    let rawRow = splitTableRow(lines[i])
                    let normalizedRow = (0..<headers.count).map { col in
                        col < rawRow.count ? rawRow[col] : ""
                    }
                    rows.append(normalizedRow)
                    i += 1
                }
                out.append(.table(headers: headers, aligns: aligns, rows: rows))
                continue
            }
            if trimmed.hasPrefix(">") {
                flushPara()
                var quoteLines: [String] = []
                while i < lines.count {
                    let qt = lines[i].trimmingCharacters(in: .whitespaces)
                    if !qt.hasPrefix(">") { break }
                    var body = String(qt.dropFirst())
                    if body.hasPrefix(" ") { body.removeFirst() }
                    quoteLines.append(body)
                    i += 1
                }
                out.append(.blockquote(quoteLines.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)))
                continue
            }
            if let item = parseListItemLine(line) {
                flushPara()
                out.append(item)
                i += 1
                recordSafeCheckpoint(nextLineIndex: i)
                continue
            }
            paraLines.append(line)
            i += 1
        }
        flushPara()
        let safePrefix = safeCharOffset > 0 ? String(normalized.prefix(safeCharOffset)) : ""
        let safeBlocks = safeBlockCount > 0 ? Array(out.prefix(safeBlockCount)) : []
        return CheckpointedParseResult(blocks: out, safePrefix: safePrefix, safePrefixBlocks: safeBlocks)
    }

    public static func parseInline(_ raw: String) -> [AgentInlineSpan] {
        if raw.isEmpty { return [] }
        var out: [AgentInlineSpan] = []
        appendInlineSpans(Array(raw), bold: false, italic: false, strike: false, out: &out)
        return out
    }

    private struct FenceSpec {
        let ch: Character
        let len: Int
        let lang: String
    }

    private static func parseFenceOpen(_ trimmed: String) -> FenceSpec? {
        let chars = Array(trimmed)
        guard chars.count >= 3 else { return nil }
        let ch = chars[0]
        guard ch == "`" || ch == "~" else { return nil }
        var n = 0
        while n < chars.count && chars[n] == ch { n += 1 }
        guard n >= 3 else { return nil }
        let rest = String(chars[n...]).trimmingCharacters(in: .whitespaces)
        if ch == "`" && rest.contains("`") { return nil }
        let lang = rest.split(whereSeparator: { $0 == " " || $0 == "\t" }).first.map(String.init) ?? ""
        return FenceSpec(ch: ch, len: n, lang: lang)
    }

    private static func isFenceClose(_ trimmed: String, ch: Character, minLen: Int) -> Bool {
        trimmed.count >= minLen && trimmed.allSatisfy { $0 == ch }
    }

    private static func isHorizontalRuleLine(_ trimmed: String) -> Bool {
        guard trimmed.count >= 3 else { return false }
        var marker: Character?
        var count = 0
        for c in trimmed {
            if c == " " || c == "\t" { continue }
            guard c == "-" || c == "*" || c == "_" else { return false }
            if let m = marker {
                if c != m { return false }
            } else {
                marker = c
            }
            count += 1
        }
        return count >= 3
    }

    private static func parseHeadingLine(_ trimmed: String) -> AgentMarkdownBlock? {
        let chars = Array(trimmed)
        var n = 0
        while n < chars.count && n < 6 && chars[n] == "#" { n += 1 }
        guard n > 0 && n < chars.count && chars[n] == " " else { return nil }
        var text = String(chars[(n + 1)...]).trimmingCharacters(in: .whitespaces)
        while let last = text.last, last == "#" || last == " " || last == "\t" {
            text.removeLast()
        }
        guard !text.isEmpty else { return nil }
        return .heading(level: n, text: text)
    }

    private static func parseListItemLine(_ line: String) -> AgentMarkdownBlock? {
        let chars = Array(line)
        var spaces = 0
        var i = 0
        while i < chars.count {
            if chars[i] == " " {
                spaces += 1
                i += 1
            } else if chars[i] == "\t" {
                spaces += 2
                i += 1
            } else {
                break
            }
        }
        let indent = min(spaces / 2, 4)
        let rest = Array(chars[i...])
        if rest.count >= 2 && (rest[0] == "-" || rest[0] == "*" || rest[0] == "+") && (rest[1] == " " || rest[1] == "\t") {
            let body = String(rest[2...]).trimmingCharacters(in: .whitespaces)
            if body == "[ ]" || body.hasPrefix("[ ] ") {
                let taskText = String(body.dropFirst(3)).trimmingCharacters(in: .whitespaces)
                return .taskItem(indent: indent, checked: false, text: taskText)
            }
            if body == "[x]" || body == "[X]" || body.hasPrefix("[x] ") || body.hasPrefix("[X] ") {
                let taskText = String(body.dropFirst(3)).trimmingCharacters(in: .whitespaces)
                return .taskItem(indent: indent, checked: true, text: taskText)
            }
            return .bulletItem(indent: indent, text: body)
        }
        var j = 0
        while j < rest.count && j < 4 && rest[j].isASCII && rest[j].isNumber { j += 1 }
        if j > 0 && j + 1 < rest.count && (rest[j] == "." || rest[j] == ")") && (rest[j + 1] == " " || rest[j + 1] == "\t") {
            let marker = String(rest[0...j])
            let body = String(rest[(j + 2)...]).trimmingCharacters(in: .whitespaces)
            return .orderedItem(indent: indent, marker: marker, text: body)
        }
        return nil
    }

    private static func isTableHeaderPair(_ headerLine: String, _ sepLine: String) -> Bool {
        guard headerLine.contains("|") && sepLine.contains("|") else { return false }
        let headers = splitTableRow(headerLine)
        let seps = splitTableRow(sepLine)
        guard !headers.isEmpty && seps.count == headers.count else { return false }
        return seps.allSatisfy { cell in
            var c = cell.trimmingCharacters(in: .whitespaces)
            if c.hasPrefix(":") { c.removeFirst() }
            if c.hasSuffix(":") { c.removeLast() }
            return c.count >= 3 && c.allSatisfy { $0 == "-" }
        }
    }

    private static func splitTableRow(_ line: String) -> [String] {
        var s = line.trimmingCharacters(in: .whitespaces)
        if s.hasPrefix("|") { s.removeFirst() }
        if s.hasSuffix("|") { s.removeLast() }
        return s.split(separator: "|", omittingEmptySubsequences: false)
            .map { $0.trimmingCharacters(in: .whitespaces) }
    }

    private static func parseTableAlignments(_ sepLine: String, count: Int) -> [String] {
        let seps = splitTableRow(sepLine)
        return (0..<count).map { idx in
            let c = idx < seps.count ? seps[idx].trimmingCharacters(in: .whitespaces) : ""
            let left = c.hasPrefix(":")
            let right = c.hasSuffix(":")
            if left && right { return "center" }
            if right { return "right" }
            return "left"
        }
    }

    private static func appendInlineSpans(
        _ chars: [Character],
        bold: Bool,
        italic: Bool,
        strike: Bool,
        out: inout [AgentInlineSpan]
    ) {
        let n = chars.count
        var i = 0
        var plain: [Character] = []

        func flushPlain() {
            if plain.isEmpty { return }
            out.append(AgentInlineSpan(text: String(plain), bold: bold, italic: italic, strike: strike))
            plain.removeAll(keepingCapacity: true)
        }

        while i < n {
            // 1. Inline code (`...` or ``...``)
            if chars[i] == "`" {
                var ticks = 0
                while i + ticks < n && chars[i + ticks] == "`" { ticks += 1 }
                if let closeIdx = findRepeatedChar(chars, from: i + ticks, ch: "`", count: ticks), closeIdx > i + ticks {
                    flushPlain()
                    var codeChars = Array(chars[(i + ticks)..<closeIdx])
                    if ticks > 1 && codeChars.count >= 2 && codeChars.first == " " && codeChars.last == " " {
                        codeChars.removeFirst()
                        codeChars.removeLast()
                    }
                    out.append(AgentInlineSpan(text: String(codeChars), bold: bold, italic: italic, strike: strike, code: true))
                    i = closeIdx + ticks
                    continue
                }
            }
            // 2. Link [label](url)
            if chars[i] == "[", let link = parseLink(chars, start: i) {
                flushPlain()
                out.append(AgentInlineSpan(text: link.label, bold: bold, italic: italic, strike: strike, linkURL: link.url))
                i = link.nextIndex
                continue
            }
            // 3. Bold + Italic (***...***)
            if matchesSeq(chars, at: i, seq: ["*", "*", "*"]) && !bold && !italic {
                if let end = findClosingDelim(chars, start: i + 3, seq: ["*", "*", "*"]), end > i + 3 {
                    flushPlain()
                    let inner = trimTrailingSpaces(Array(chars[(i + 3)..<end]))
                    appendInlineSpans(inner, bold: true, italic: true, strike: strike, out: &out)
                    i = end + 3
                    continue
                }
            }
            // 4. Bold (**...**)
            if matchesSeq(chars, at: i, seq: ["*", "*"]) && !bold {
                if let end = findClosingDelim(chars, start: i + 2, seq: ["*", "*"]), end > i + 2 {
                    flushPlain()
                    let inner = trimTrailingSpaces(Array(chars[(i + 2)..<end]))
                    appendInlineSpans(inner, bold: true, italic: italic, strike: strike, out: &out)
                    i = end + 2
                    continue
                }
            }
            // 5. Strikethrough (~~...~~)
            if matchesSeq(chars, at: i, seq: ["~", "~"]) && !strike {
                if let end = findClosingDelim(chars, start: i + 2, seq: ["~", "~"]), end > i + 2 {
                    flushPlain()
                    let inner = trimTrailingSpaces(Array(chars[(i + 2)..<end]))
                    appendInlineSpans(inner, bold: bold, italic: italic, strike: true, out: &out)
                    i = end + 2
                    continue
                }
            }
            // 6. Italic (*...* or word-bounded _..._)
            if (chars[i] == "*" || chars[i] == "_") && !italic {
                let ch = chars[i]
                if ch == "_" && i > 0 && isWordChar(chars[i - 1]) {
                    plain.append(ch)
                    i += 1
                    continue
                }
                if i + 1 < n && chars[i + 1] != ch && chars[i + 1] != " " {
                    if let end = findSingleItalicClose(chars, start: i + 1, ch: ch), end > i + 1 {
                        flushPlain()
                        appendInlineSpans(Array(chars[(i + 1)..<end]), bold: bold, italic: true, strike: strike, out: &out)
                        i = end + 1
                        continue
                    }
                }
            }
            plain.append(chars[i])
            i += 1
        }
        flushPlain()
    }

    private struct ParsedLink {
        let label: String
        let url: String
        let nextIndex: Int
    }

    private static func parseLink(_ chars: [Character], start: Int) -> ParsedLink? {
        var bEnd = start + 1
        while bEnd < chars.count && chars[bEnd] != "]" { bEnd += 1 }
        guard bEnd > start + 1 && bEnd + 1 < chars.count && chars[bEnd + 1] == "(" else { return nil }
        var pEnd = bEnd + 2
        while pEnd < chars.count && chars[pEnd] != ")" { pEnd += 1 }
        guard pEnd > bEnd + 2 && pEnd < chars.count else { return nil }
        let label = String(chars[(start + 1)..<bEnd]).trimmingCharacters(in: .whitespaces)
        let url = String(chars[(bEnd + 2)..<pEnd]).trimmingCharacters(in: .whitespaces)
        guard !label.isEmpty && !url.isEmpty && !url.contains(where: { $0 == " " || $0 == "\t" || $0 == "\n" }) else {
            return nil
        }
        return ParsedLink(label: label, url: url, nextIndex: pEnd + 1)
    }

    private static func findRepeatedChar(_ chars: [Character], from start: Int, ch: Character, count: Int) -> Int? {
        var i = start
        while i + count <= chars.count {
            var ok = true
            for k in 0..<count where chars[i + k] != ch {
                ok = false
                break
            }
            if ok { return i }
            i += 1
        }
        return nil
    }

    private static func matchesSeq(_ chars: [Character], at idx: Int, seq: [Character]) -> Bool {
        guard idx + seq.count <= chars.count else { return false }
        for k in 0..<seq.count where chars[idx + k] != seq[k] { return false }
        return true
    }

    private static func findClosingDelim(_ chars: [Character], start: Int, seq: [Character]) -> Int? {
        guard start < chars.count && chars[start] != " " && chars[start] != "\t" && chars[start] != "\n" else {
            return nil
        }
        var i = start
        while i < chars.count {
            if chars[i] == "`" {
                var ticks = 0
                while i + ticks < chars.count && chars[i + ticks] == "`" { ticks += 1 }
                if let close = findRepeatedChar(chars, from: i + ticks, ch: "`", count: ticks), close > i + ticks {
                    i = close + ticks
                    continue
                }
            }
            if matchesSeq(chars, at: i, seq: seq) && i > start {
                if chars[i - 1] != " " && chars[i - 1] != "\t" { return i }
                let after = i + seq.count
                if after >= chars.count || !isWordChar(chars[after]) { return i }
            }
            i += 1
        }
        return nil
    }

    private static func findSingleItalicClose(_ chars: [Character], start: Int, ch: Character) -> Int? {
        var i = start
        while i < chars.count {
            if chars[i] == "`", let close = findRepeatedChar(chars, from: i + 1, ch: "`", count: 1), close > i + 1 {
                i = close + 1
                continue
            }
            if chars[i] == ch && chars[i - 1] != " " && chars[i - 1] != "\t" {
                if i + 1 < chars.count && chars[i + 1] == ch {
                    i += 2
                    continue
                }
                if ch == "_" && i + 1 < chars.count && isWordChar(chars[i + 1]) {
                    i += 1
                    continue
                }
                return i
            }
            i += 1
        }
        return nil
    }

    private static func trimTrailingSpaces(_ chars: [Character]) -> [Character] {
        var end = chars.count
        while end > 0 && (chars[end - 1] == " " || chars[end - 1] == "\t") {
            end -= 1
        }
        return Array(chars[0..<end])
    }

    private static func isWordChar(_ ch: Character) -> Bool {
        ch.isLetter || ch.isNumber
    }
}
