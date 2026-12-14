package uibridge

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// MarkdownBlockKind identifies the structural type of a parsed Markdown block.
type MarkdownBlockKind uint8

const (
	MarkdownParagraph MarkdownBlockKind = iota
	MarkdownHeading
	MarkdownCodeBlock
	MarkdownBulletItem
	MarkdownOrderedItem
	MarkdownTaskItem
	MarkdownBlockquote
	MarkdownHorizontalRule
	MarkdownTable
)

// MarkdownBlock represents one parsed block-level element in an Agent reply.
type MarkdownBlock struct {
	Kind    MarkdownBlockKind
	Level   int        // Heading level (1..6) or list indentation depth (0..4)
	Marker  string     // Ordered list marker (e.g. "1.")
	Checked bool       // Task list checkbox state
	Lang    string     // Fenced code language
	Text    string     // Raw block text (inline Markdown for prose/heading/list/quote, verbatim for code)
	Headers []string   // Table header cells
	Aligns  []string   // Table column alignment: "left", "center", "right"
	Rows    [][]string // Table body rows
}

// MarkdownInlineStyle defines visual tokens for converting inline Markdown into ui.Span slices.
type MarkdownInlineStyle struct {
	TextColor    ui.Color
	MutedColor   ui.Color
	AccentColor  ui.Color
	CodeFG       ui.Color
	CodeBG       ui.Color
	MonoFont     string
	BaseFontSize float32
	BaseWeight   int
}

// ParseAgentMarkdownBlocks parses streaming-safe GFM Markdown into native block structures.
func ParseAgentMarkdownBlocks(raw string) []MarkdownBlock {
	normalized := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	if strings.TrimSpace(normalized) == "" {
		return nil
	}
	lines := strings.Split(normalized, "\n")
	var out []MarkdownBlock
	var paraLines []string
	flushPara := func() {
		if len(paraLines) == 0 {
			return
		}
		joined := strings.TrimSpace(strings.Join(paraLines, "\n"))
		if joined != "" {
			out = append(out, MarkdownBlock{Kind: MarkdownParagraph, Text: joined})
		}
		paraLines = paraLines[:0]
	}

	i := 0
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			flushPara()
			i++
			continue
		}
		if fenceChar, fenceLen, lang, ok := parseFenceOpen(trimmed); ok {
			flushPara()
			i++
			var codeLines []string
			for i < len(lines) {
				if isFenceClose(strings.TrimSpace(lines[i]), fenceChar, fenceLen) {
					i++
					break
				}
				codeLines = append(codeLines, lines[i])
				i++
			}
			out = append(out, MarkdownBlock{
				Kind: MarkdownCodeBlock,
				Lang: lang,
				Text: strings.TrimRight(strings.Join(codeLines, "\n"), "\n"),
			})
			continue
		}
		if isHorizontalRuleLine(trimmed) {
			flushPara()
			out = append(out, MarkdownBlock{Kind: MarkdownHorizontalRule})
			i++
			continue
		}
		if level, headingText, ok := parseHeadingLine(trimmed); ok {
			flushPara()
			out = append(out, MarkdownBlock{Kind: MarkdownHeading, Level: level, Text: headingText})
			i++
			continue
		}
		if i+1 < len(lines) && isTableHeaderPair(line, lines[i+1]) {
			flushPara()
			headers := splitTableRow(line)
			aligns := parseTableAlignments(lines[i+1], len(headers))
			i += 2
			var rows [][]string
			for i < len(lines) && strings.Contains(lines[i], "|") && strings.TrimSpace(lines[i]) != "" {
				if _, _, _, isFence := parseFenceOpen(strings.TrimSpace(lines[i])); isFence {
					break
				}
				row := splitTableRow(lines[i])
				for len(row) < len(headers) {
					row = append(row, "")
				}
				if len(row) > len(headers) {
					row = row[:len(headers)]
				}
				rows = append(rows, row)
				i++
			}
			out = append(out, MarkdownBlock{Kind: MarkdownTable, Headers: headers, Aligns: aligns, Rows: rows})
			continue
		}
		if strings.HasPrefix(trimmed, ">") {
			flushPara()
			var quoteLines []string
			for i < len(lines) {
				qt := strings.TrimSpace(lines[i])
				if !strings.HasPrefix(qt, ">") {
					break
				}
				body := strings.TrimPrefix(qt, ">")
				body = strings.TrimPrefix(body, " ")
				quoteLines = append(quoteLines, body)
				i++
			}
			out = append(out, MarkdownBlock{Kind: MarkdownBlockquote, Text: strings.TrimSpace(strings.Join(quoteLines, "\n"))})
			continue
		}
		if item, ok := parseListItemLine(line); ok {
			flushPara()
			out = append(out, item)
			i++
			continue
		}
		paraLines = append(paraLines, line)
		i++
	}
	flushPara()
	return out
}

func parseFenceOpen(trimmed string) (byte, int, string, bool) {
	if len(trimmed) < 3 {
		return 0, 0, "", false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, "", false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	rest := strings.TrimSpace(trimmed[n:])
	if ch == '`' && strings.ContainsRune(rest, '`') {
		return 0, 0, "", false
	}
	lang := rest
	if sp := strings.IndexAny(lang, " \t"); sp >= 0 {
		lang = lang[:sp]
	}
	return ch, n, lang, true
}

func isFenceClose(trimmed string, ch byte, minLen int) bool {
	if len(trimmed) < minLen {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

func isHorizontalRuleLine(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	var marker rune
	count := 0
	for _, r := range trimmed {
		if r == ' ' || r == '\t' {
			continue
		}
		if r != '-' && r != '*' && r != '_' {
			return false
		}
		if marker == 0 {
			marker = r
		} else if r != marker {
			return false
		}
		count++
	}
	return count >= 3
}

func parseHeadingLine(trimmed string) (int, string, bool) {
	n := 0
	for n < len(trimmed) && n < 6 && trimmed[n] == '#' {
		n++
	}
	if n == 0 || n >= len(trimmed) || trimmed[n] != ' ' {
		return 0, "", false
	}
	text := strings.TrimSpace(trimmed[n+1:])
	text = strings.TrimRight(text, " \t#")
	if text == "" {
		return 0, "", false
	}
	return n, text, true
}

func parseListItemLine(line string) (MarkdownBlock, bool) {
	spaces := 0
	i := 0
	for i < len(line) {
		if line[i] == ' ' {
			spaces++
			i++
		} else if line[i] == '\t' {
			spaces += 2
			i++
		} else {
			break
		}
	}
	indent := spaces / 2
	if indent > 4 {
		indent = 4
	}
	rest := line[i:]
	if len(rest) >= 2 && (rest[0] == '-' || rest[0] == '*' || rest[0] == '+') && (rest[1] == ' ' || rest[1] == '\t') {
		body := strings.TrimSpace(rest[2:])
		if strings.HasPrefix(body, "[ ] ") || body == "[ ]" {
			return MarkdownBlock{Kind: MarkdownTaskItem, Level: indent, Checked: false, Text: strings.TrimSpace(strings.TrimPrefix(body, "[ ]"))}, true
		}
		if strings.HasPrefix(body, "[x] ") || strings.HasPrefix(body, "[X] ") || body == "[x]" || body == "[X]" {
			return MarkdownBlock{Kind: MarkdownTaskItem, Level: indent, Checked: true, Text: strings.TrimSpace(body[3:])}, true
		}
		return MarkdownBlock{Kind: MarkdownBulletItem, Level: indent, Text: body}, true
	}
	j := 0
	for j < len(rest) && j < 4 && rest[j] >= '0' && rest[j] <= '9' {
		j++
	}
	if j > 0 && j+1 < len(rest) && (rest[j] == '.' || rest[j] == ')') && (rest[j+1] == ' ' || rest[j+1] == '\t') {
		return MarkdownBlock{
			Kind:   MarkdownOrderedItem,
			Level:  indent,
			Marker: rest[:j+1],
			Text:   strings.TrimSpace(rest[j+2:]),
		}, true
	}
	return MarkdownBlock{}, false
}

func isTableHeaderPair(headerLine, sepLine string) bool {
	if !strings.Contains(headerLine, "|") || !strings.Contains(sepLine, "|") {
		return false
	}
	headers := splitTableRow(headerLine)
	seps := splitTableRow(sepLine)
	if len(headers) == 0 || len(seps) != len(headers) {
		return false
	}
	for _, cell := range seps {
		c := strings.TrimSpace(cell)
		c = strings.TrimPrefix(c, ":")
		c = strings.TrimSuffix(c, ":")
		if len(c) < 3 {
			return false
		}
		for i := 0; i < len(c); i++ {
			if c[i] != '-' {
				return false
			}
		}
	}
	return true
}

func splitTableRow(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	s = strings.TrimSuffix(s, "|")
	parts := strings.Split(s, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func parseTableAlignments(sepLine string, count int) []string {
	seps := splitTableRow(sepLine)
	out := make([]string, count)
	for i := 0; i < count; i++ {
		out[i] = "left"
		if i >= len(seps) {
			continue
		}
		c := strings.TrimSpace(seps[i])
		left := strings.HasPrefix(c, ":")
		right := strings.HasSuffix(c, ":")
		if left && right {
			out[i] = "center"
		} else if right {
			out[i] = "right"
		}
	}
	return out
}
