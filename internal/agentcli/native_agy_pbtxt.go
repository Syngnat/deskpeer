package agentcli

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// parseAntigravityAnnotationPBTXT extracts top-level archived, title,
// archival_status_timestamp, and last_user_view_time from an Antigravity
// protobuf text-format annotation file while safely skipping comments, quoted
// strings, and nested messages.
func parseAntigravityAnnotationPBTXT(data []byte) agyAnnotationMeta {
	p := pbtxtScanner{src: string(data)}
	var meta agyAnnotationMeta
	for {
		p.skipSeparators()
		if p.eof() {
			break
		}
		key := p.readFieldName()
		if key == "" {
			p.pos++
			continue
		}
		p.skipWSAndComments()
		hasColon := p.consumeByte(':')
		p.skipWSAndComments()
		switch key {
		case "archived":
			if hasColon && !p.eof() && !isPBTXTCompoundStart(p.peek()) && p.peek() != '"' && p.peek() != '\'' {
				if val, ok := p.readBoolToken(); ok {
					meta.hasArchived = true
					meta.archived = val
				}
				continue
			}
			p.skipValue()
		case "title":
			if hasColon && !p.eof() && (p.peek() == '"' || p.peek() == '\'') {
				if val, ok := p.readQuotedStrings(); ok {
					if cleaned := sanitizeAnnotationTitle(val); cleaned != "" {
						meta.title = cleaned
					}
				}
				continue
			}
			p.skipValue()
		case "archival_status_timestamp":
			if !p.eof() && (p.peek() == '{' || p.peek() == '<') {
				if ts := p.readTimestampBlock(); ts.set {
					meta.archivalTS = ts
				}
				continue
			}
			p.skipValue()
		case "last_user_view_time":
			if !p.eof() && (p.peek() == '{' || p.peek() == '<') {
				if ts := p.readTimestampBlock(); ts.set {
					meta.lastViewTS = ts
				}
				continue
			}
			p.skipValue()
		default:
			p.skipValue()
		}
	}
	return meta
}

func sanitizeAnnotationTitle(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); {
		// Strip CSI ANSI escape sequences (\x1b[...<final byte>).
		if raw[i] == 0x1b && i+1 < len(raw) && raw[i+1] == '[' {
			i += 2
			for i < len(raw) && (raw[i] < 0x40 || raw[i] > 0x7e) {
				i++
			}
			if i < len(raw) {
				i++
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(raw[i:])
		i += size
		if r == utf8.RuneError && size == 1 {
			continue
		}
		if unicode.IsSpace(r) {
			b.WriteRune(' ')
			continue
		}
		if unicode.IsControl(r) || isBidiControlRune(r) {
			continue
		}
		b.WriteRune(r)
	}
	return sanitizeHistoryTitle(b.String())
}

func isBidiControlRune(r rune) bool {
	return r == 0x200e || r == 0x200f ||
		(r >= 0x202a && r <= 0x202e) ||
		(r >= 0x2066 && r <= 0x2069)
}

type pbtxtScanner struct {
	src string
	pos int
}

func (p *pbtxtScanner) eof() bool {
	return p.pos >= len(p.src)
}

func (p *pbtxtScanner) peek() byte {
	return p.src[p.pos]
}

func (p *pbtxtScanner) consumeByte(b byte) bool {
	if !p.eof() && p.src[p.pos] == b {
		p.pos++
		return true
	}
	return false
}

func isPBTXTWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

func isPBTXTCompoundStart(b byte) bool {
	return b == '{' || b == '<' || b == '['
}

func isPBTXTClosingDelim(b byte) bool {
	return b == '}' || b == '>' || b == ']'
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func (p *pbtxtScanner) skipWSAndComments() {
	for !p.eof() {
		b := p.src[p.pos]
		if isPBTXTWhitespace(b) {
			p.pos++
			continue
		}
		if b == '#' {
			for !p.eof() && p.src[p.pos] != '\n' {
				p.pos++
			}
			continue
		}
		break
	}
}

func (p *pbtxtScanner) skipSeparators() {
	for !p.eof() {
		p.skipWSAndComments()
		if p.eof() {
			return
		}
		if p.src[p.pos] == ',' || p.src[p.pos] == ';' {
			p.pos++
			continue
		}
		return
	}
}

func (p *pbtxtScanner) readFieldName() string {
	if p.eof() {
		return ""
	}
	start := p.pos
	if p.src[p.pos] == '[' {
		p.pos++
		for !p.eof() && p.src[p.pos] != ']' {
			p.pos++
		}
		if !p.eof() {
			p.pos++
		}
		return p.src[start:p.pos]
	}
	for !p.eof() {
		b := p.src[p.pos]
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' {
			p.pos++
			continue
		}
		break
	}
	return p.src[start:p.pos]
}

func (p *pbtxtScanner) readScalarToken() string {
	start := p.pos
	for !p.eof() {
		b := p.src[p.pos]
		if isPBTXTWhitespace(b) || b == ',' || b == ';' || b == '#' || isPBTXTClosingDelim(b) || b == ':' {
			break
		}
		p.pos++
	}
	return p.src[start:p.pos]
}

func (p *pbtxtScanner) readBoolToken() (bool, bool) {
	tok := strings.ToLower(strings.TrimSpace(p.readScalarToken()))
	switch tok {
	case "true", "t", "1":
		return true, true
	case "false", "f", "0":
		return false, true
	default:
		return false, false
	}
}

func (p *pbtxtScanner) readQuotedStrings() (string, bool) {
	var buf []byte
	parsedAny := false
	for {
		p.skipWSAndComments()
		if p.eof() || (p.src[p.pos] != '"' && p.src[p.pos] != '\'') {
			break
		}
		quote := p.src[p.pos]
		p.pos++
		parsedAny = true
		for !p.eof() {
			b := p.src[p.pos]
			p.pos++
			if b == quote {
				break
			}
			if b != '\\' {
				buf = append(buf, b)
				continue
			}
			if p.eof() {
				break
			}
			esc := p.src[p.pos]
			p.pos++
			switch esc {
			case 'a':
				buf = append(buf, '\a')
			case 'b':
				buf = append(buf, '\b')
			case 'f':
				buf = append(buf, '\f')
			case 'n':
				buf = append(buf, '\n')
			case 'r':
				buf = append(buf, '\r')
			case 't':
				buf = append(buf, '\t')
			case 'v':
				buf = append(buf, '\v')
			case '\\', '"', '\'', '?':
				buf = append(buf, esc)
			case 'x', 'X':
				// Protobuf text format accepts 1 or 2 hex digits for \x.
				start := p.pos
				for p.pos < start+2 && !p.eof() && isHexDigit(p.src[p.pos]) {
					p.pos++
				}
				if p.pos > start {
					if v, err := strconv.ParseUint(p.src[start:p.pos], 16, 8); err == nil {
						buf = append(buf, byte(v))
						continue
					}
				}
				buf = append(buf, esc)
			case 'u':
				if p.pos+4 <= len(p.src) {
					if v, err := strconv.ParseUint(p.src[p.pos:p.pos+4], 16, 32); err == nil {
						r1 := rune(v)
						p.pos += 4
						if utf16.IsSurrogate(r1) {
							if r1 >= 0xd800 && r1 <= 0xdbff && p.pos+6 <= len(p.src) && p.src[p.pos] == '\\' && p.src[p.pos+1] == 'u' {
								if v2, err2 := strconv.ParseUint(p.src[p.pos+2:p.pos+6], 16, 32); err2 == nil {
									r2 := rune(v2)
									if r2 >= 0xdc00 && r2 <= 0xdfff {
										p.pos += 6
										buf = utf8.AppendRune(buf, utf16.DecodeRune(r1, r2))
										continue
									}
								}
							}
							continue
						}
						if utf8.ValidRune(r1) {
							buf = utf8.AppendRune(buf, r1)
						}
						continue
					}
				}
				buf = append(buf, esc)
			case 'U':
				if p.pos+8 <= len(p.src) {
					if v, err := strconv.ParseUint(p.src[p.pos:p.pos+8], 16, 32); err == nil && utf8.ValidRune(rune(v)) {
						buf = utf8.AppendRune(buf, rune(v))
						p.pos += 8
						continue
					}
				}
				buf = append(buf, esc)
			default:
				if esc >= '0' && esc <= '7' {
					val := uint64(esc - '0')
					for k := 0; k < 2 && !p.eof() && p.src[p.pos] >= '0' && p.src[p.pos] <= '7'; k++ {
						next := val*8 + uint64(p.src[p.pos]-'0')
						if next > 255 {
							break
						}
						val = next
						p.pos++
					}
					buf = append(buf, byte(val))
					continue
				}
				buf = append(buf, esc)
			}
		}
	}
	return string(buf), parsedAny
}

func (p *pbtxtScanner) readTimestampBlock() pbtxtTimestamp {
	if p.eof() {
		return pbtxtTimestamp{}
	}
	open := p.src[p.pos]
	var closeCh byte = '}'
	if open == '<' {
		closeCh = '>'
	}
	p.pos++
	var ts pbtxtTimestamp
	for !p.eof() {
		p.skipSeparators()
		if p.eof() {
			break
		}
		if p.src[p.pos] == closeCh {
			p.pos++
			break
		}
		key := p.readFieldName()
		if key == "" {
			if isPBTXTClosingDelim(p.src[p.pos]) {
				break
			}
			p.pos++
			continue
		}
		p.skipWSAndComments()
		hasColon := p.consumeByte(':')
		p.skipWSAndComments()
		switch key {
		case "seconds":
			if hasColon && !p.eof() && !isPBTXTCompoundStart(p.peek()) && !isPBTXTClosingDelim(p.peek()) && p.peek() != '"' && p.peek() != '\'' {
				tok := p.readScalarToken()
				if n, err := strconv.ParseInt(tok, 10, 64); err == nil {
					ts.seconds = n
					ts.set = true
				}
				continue
			}
			p.skipValue()
		case "nanos":
			if hasColon && !p.eof() && !isPBTXTCompoundStart(p.peek()) && !isPBTXTClosingDelim(p.peek()) && p.peek() != '"' && p.peek() != '\'' {
				tok := p.readScalarToken()
				if n, err := strconv.ParseInt(tok, 10, 32); err == nil {
					ts.nanos = int32(n)
					ts.set = true
				}
				continue
			}
			p.skipValue()
		default:
			p.skipValue()
		}
	}
	return ts
}

func (p *pbtxtScanner) skipValue() {
	p.skipWSAndComments()
	if p.eof() {
		return
	}
	switch p.src[p.pos] {
	case '}', '>', ']':
		return
	case '{':
		p.skipBlock('{', '}')
	case '<':
		p.skipBlock('<', '>')
	case '[':
		p.skipBlock('[', ']')
	case '"', '\'':
		_, _ = p.readQuotedStrings()
	default:
		if p.readScalarToken() == "" && !p.eof() && !isPBTXTClosingDelim(p.src[p.pos]) {
			p.pos++
		}
	}
}

func (p *pbtxtScanner) skipBlock(openCh, closeCh byte) {
	depth := 0
	for !p.eof() {
		b := p.src[p.pos]
		switch b {
		case '#':
			p.skipWSAndComments()
		case '"', '\'':
			_, _ = p.readQuotedStrings()
		case openCh:
			depth++
			p.pos++
		case closeCh:
			depth--
			p.pos++
			if depth <= 0 {
				return
			}
		default:
			p.pos++
		}
	}
}
