package uibridge

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// BuildMarkdownRichSpans parses inline Markdown (**bold**, *italic*, ~~strike~~,
// `code`, [label](url), nested styles) into MyGo ui.Span runs.
func BuildMarkdownRichSpans(text string, st MarkdownInlineStyle) []ui.Span {
	if text == "" {
		return nil
	}
	var out []ui.Span
	appendInlineMarkdownSpans(text, st, false, false, false, &out)
	return out
}

func appendInlineMarkdownSpans(raw string, st MarkdownInlineStyle, bold, italic, strike bool, out *[]ui.Span) {
	n := len(raw)
	i := 0
	var plain strings.Builder
	flushPlain := func() {
		if plain.Len() == 0 {
			return
		}
		*out = append(*out, makeStyledSpan(plain.String(), st, bold, italic, strike, false, false))
		plain.Reset()
	}

	for i < n {
		// 1. Inline code (`...` or ``...``)
		if raw[i] == '`' {
			ticks := 0
			for i+ticks < n && raw[i+ticks] == '`' {
				ticks++
			}
			delim := raw[i : i+ticks]
			if closeRel := strings.Index(raw[i+ticks:], delim); closeRel > 0 {
				flushPlain()
				code := raw[i+ticks : i+ticks+closeRel]
				if ticks > 1 && len(code) >= 2 && code[0] == ' ' && code[len(code)-1] == ' ' {
					code = code[1 : len(code)-1]
				}
				*out = append(*out, makeStyledSpan(code, st, bold, italic, strike, true, false))
				i += ticks + closeRel + ticks
				continue
			}
		}
		// 2. Markdown link [label](url)
		if raw[i] == '[' {
			if label, _, nextIdx, ok := parseMarkdownLink(raw, i); ok {
				flushPlain()
				*out = append(*out, makeStyledSpan(label, st, bold, italic, strike, false, true))
				i = nextIdx
				continue
			}
		}
		// 3. Bold + italic (***...***)
		if strings.HasPrefix(raw[i:], "***") && !bold && !italic {
			if end := findClosingDelim(raw, i+3, "***"); end > i+3 {
				flushPlain()
				inner := trimSpaceBeforeDelim(raw[i+3 : end])
				appendInlineMarkdownSpans(inner, st, true, true, strike, out)
				i = end + 3
				continue
			}
		}
		// 4. Bold (**...**)
		if strings.HasPrefix(raw[i:], "**") && !bold {
			if end := findClosingDelim(raw, i+2, "**"); end > i+2 {
				flushPlain()
				inner := trimSpaceBeforeDelim(raw[i+2 : end])
				appendInlineMarkdownSpans(inner, st, true, italic, strike, out)
				i = end + 2
				continue
			}
		}
		// 5. Strikethrough (~~...~~)
		if strings.HasPrefix(raw[i:], "~~") && !strike {
			if end := findClosingDelim(raw, i+2, "~~"); end > i+2 {
				flushPlain()
				inner := trimSpaceBeforeDelim(raw[i+2 : end])
				appendInlineMarkdownSpans(inner, st, bold, italic, true, out)
				i = end + 2
				continue
			}
		}
		// 6. Italic (*...* or word-bounded _..._)
		if (raw[i] == '*' || raw[i] == '_') && !italic {
			ch := raw[i]
			if ch == '_' && i > 0 && isASCIIWordByte(raw[i-1]) {
				plain.WriteByte(raw[i])
				i++
				continue
			}
			if i+1 < n && raw[i+1] != ch && raw[i+1] != ' ' {
				if end := findSingleItalicClose(raw, i+1, ch); end > i+1 {
					flushPlain()
					appendInlineMarkdownSpans(raw[i+1:end], st, bold, true, strike, out)
					i = end + 1
					continue
				}
			}
		}
		plain.WriteByte(raw[i])
		i++
	}
	flushPlain()
}

func makeStyledSpan(text string, st MarkdownInlineStyle, bold, italic, strike, isCode, isLink bool) ui.Span {
	sp := ui.Span{
		Text:          text,
		Italic:        italic,
		Strikethrough: strike,
	}
	if bold {
		sp.Weight = 700
	} else if st.BaseWeight > 0 {
		sp.Weight = st.BaseWeight
	}
	if isCode {
		sp.Font = st.MonoFont
		if st.BaseFontSize > 1 {
			sp.Size = st.BaseFontSize - 1
		}
		sp.Color = st.CodeFG
		sp.Background = st.CodeBG
		sp.Radius = 4
		sp.PaddingX = 4
		sp.PaddingY = 1
		return sp
	}
	if isLink {
		sp.Color = st.AccentColor
		sp.Underline = true
		return sp
	}
	if strike {
		sp.Color = st.MutedColor
	} else {
		sp.Color = st.TextColor
	}
	return sp
}

func findClosingDelim(s string, start int, delim string) int {
	if start >= len(s) || s[start] == ' ' || s[start] == '\t' || s[start] == '\n' {
		return -1
	}
	i := start
	for i < len(s) {
		if s[i] == '`' {
			ticks := 0
			for i+ticks < len(s) && s[i+ticks] == '`' {
				ticks++
			}
			d := s[i : i+ticks]
			if rel := strings.Index(s[i+ticks:], d); rel > 0 {
				i += ticks + rel + ticks
				continue
			}
		}
		if strings.HasPrefix(s[i:], delim) && i > start {
			if s[i-1] != ' ' && s[i-1] != '\t' {
				return i
			}
			if isSpacePrecededCloseBoundary(s, i+len(delim)) {
				return i
			}
		}
		i++
	}
	return -1
}

func findSingleItalicClose(s string, start int, ch byte) int {
	i := start
	for i < len(s) {
		if s[i] == '`' {
			if rel := strings.IndexByte(s[i+1:], '`'); rel > 0 {
				i += rel + 2
				continue
			}
		}
		if s[i] == ch && s[i-1] != ' ' && s[i-1] != '\t' {
			if i+1 < len(s) && s[i+1] == ch {
				i += 2
				continue
			}
			if ch == '_' && i+1 < len(s) && isASCIIWordByte(s[i+1]) {
				i++
				continue
			}
			return i
		}
		i++
	}
	return -1
}

func parseMarkdownLink(s string, start int) (label, url string, next int, ok bool) {
	closeBracket := strings.IndexByte(s[start+1:], ']')
	if closeBracket <= 0 {
		return "", "", 0, false
	}
	bEnd := start + 1 + closeBracket
	if bEnd+1 >= len(s) || s[bEnd+1] != '(' {
		return "", "", 0, false
	}
	closeParen := strings.IndexByte(s[bEnd+2:], ')')
	if closeParen <= 0 {
		return "", "", 0, false
	}
	label = strings.TrimSpace(s[start+1 : bEnd])
	url = strings.TrimSpace(s[bEnd+2 : bEnd+2+closeParen])
	if label == "" || url == "" || strings.ContainsAny(url, " \t\n") {
		return "", "", 0, false
	}
	return label, url, bEnd + 2 + closeParen + 1, true
}

func trimSpaceBeforeDelim(s string) string {
	return strings.TrimRight(s, " \t")
}

func isSpacePrecededCloseBoundary(s string, after int) bool {
	if after >= len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[after:])
	return !(unicode.IsLetter(r) || unicode.IsDigit(r))
}

func isASCIIWordByte(b byte) bool {
	return unicode.IsLetter(rune(b)) || unicode.IsDigit(rune(b))
}
