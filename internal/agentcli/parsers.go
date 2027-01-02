package agentcli

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	// safeEventChunkBytes caps unescaped UTF-8 text per AgentStreamEvent so even
	// heavily escaped JSON payloads remain well below the 56 KiB / 58 KiB
	// DataChannel frame limit.
	safeEventChunkBytes = 24 * 1024
	maxToolSummaryRunes = 200
	maxEventErrorBytes  = 4096
	maxEventStatusBytes = 2048
)

// StreamParser converts line-delimited stdout from a built-in or custom Agent
// CLI into normalized protocol.AgentStreamEvent values. Non-JSON lines degrade
// gracefully into text_delta events without aborting the stream.
type StreamParser struct {
	kind                    string
	sawJSON                 bool
	sawPlainText            bool
	sawTurnDone             bool
	emittedText             bool
	lastError               string
	lastNotice              string
	conversationID          string
	confirmedConversationID bool
	claudeCurMsgID          string
	claudeAnonStreamActive  bool
	claudeBlockEmitted      map[string]int
	claudeToolByIndex       map[int]string
	seenToolStart           map[string]bool
	codexStreamedLen        map[string]int
	codexHasThinking        bool
	codexLastReasoningID    string
}

// NewStreamParser creates a per-run parser for the specified agent kind.
func NewStreamParser(kind string) *StreamParser {
	return &StreamParser{
		kind:               strings.ToLower(strings.TrimSpace(kind)),
		claudeBlockEmitted: make(map[string]int),
		claudeToolByIndex:  make(map[int]string),
		seenToolStart:      make(map[string]bool),
		codexStreamedLen:   make(map[string]int),
	}
}

// ConversationID returns the latest conversation/session/thread ID observed in
// the stream, if any.
func (p *StreamParser) ConversationID() string {
	return p.conversationID
}

// ConfirmedConversationID reports whether the CLI itself explicitly emitted a
// conversation/session/thread ID during this run (as opposed to a pre-seeded
// requested ID).
func (p *StreamParser) ConfirmedConversationID() bool {
	return p.confirmedConversationID
}

func (p *StreamParser) seedConversationID(id string) {
	if trimmed := strings.TrimSpace(id); trimmed != "" {
		p.conversationID = trimmed
	}
}

// SawTurnDone reports whether the CLI explicitly emitted a turn_done/result
// completion event.
func (p *StreamParser) SawTurnDone() bool {
	return p.sawTurnDone
}

// LastError returns the latest error text observed in parsed stream events.
func (p *StreamParser) LastError() string {
	return p.lastError
}

// LastNotice returns the latest non-fatal warning/error notice observed in the
// stream (used only as a fallback if the CLI exits non-zero without stderr or a
// fatal error event).
func (p *StreamParser) LastNotice() string {
	return p.lastNotice
}

func (p *StreamParser) trackParsedEvents(events []protocol.AgentStreamEvent) []protocol.AgentStreamEvent {
	for _, ev := range events {
		if ev.Kind == protocol.AgentEventTextDelta && ev.Text != "" {
			p.emittedText = true
		}
		if ev.Kind == protocol.AgentEventError && strings.TrimSpace(ev.Error) != "" {
			p.lastError = strings.TrimSpace(ev.Error)
		}
	}
	return events
}

// ParseLine parses a single untruncated line (without trailing newline) from CLI stdout.
func (p *StreamParser) ParseLine(rawLine string) []protocol.AgentStreamEvent {
	return p.ParseLineWithMeta(rawLine, false)
}

// ParseLineWithMeta parses a single line from CLI stdout, handling lines
// truncated at maxStreamLineBytes cleanly without dumping multi-MiB broken JSON
// into the chat stream.
func (p *StreamParser) ParseLineWithMeta(rawLine string, truncated bool) []protocol.AgentStreamEvent {
	line := strings.TrimRight(rawLine, "\r\n")
	line = strings.TrimPrefix(line, "\ufeff")
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		if !p.sawJSON && p.sawPlainText {
			return []protocol.AgentStreamEvent{{
				Kind: protocol.AgentEventTextDelta,
				Text: "\n",
			}}
		}
		return nil
	}

	if truncated && (p.sawJSON || strings.HasPrefix(trimmed, "{")) {
		p.sawJSON = true
		return []protocol.AgentStreamEvent{{
			Kind:   protocol.AgentEventStatus,
			Status: "Agent output line exceeded 4 MiB limit and was truncated.",
		}}
	}

	if !strings.HasPrefix(trimmed, "{") {
		if p.kind == KindAgy && strings.HasPrefix(trimmed, "AGY_ERROR:") {
			if msg := parseAgyErrorLine(trimmed); msg != "" {
				p.lastError = msg
				return []protocol.AgentStreamEvent{{
					Kind:  protocol.AgentEventError,
					Error: msg,
				}}
			}
		}
		p.sawPlainText = true
		p.emittedText = true
		return []protocol.AgentStreamEvent{{
			Kind: protocol.AgentEventTextDelta,
			Text: line + "\n",
		}}
	}

	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil || obj == nil {
		p.sawPlainText = true
		p.emittedText = true
		return []protocol.AgentStreamEvent{{
			Kind: protocol.AgentEventTextDelta,
			Text: line + "\n",
		}}
	}
	p.sawJSON = true

	switch p.kind {
	case KindClaude:
		return p.trackParsedEvents(p.parseClaude(obj))
	case KindCodex:
		return p.trackParsedEvents(p.parseCodex(obj))
	case KindGemini:
		return p.trackParsedEvents(p.parseGemini(obj))
	case KindAgy:
		return p.trackParsedEvents(p.parseAgy(obj))
	case KindDeepSeek:
		return p.trackParsedEvents(p.parseDeepSeek(obj, line))
	case KindGrok:
		return p.trackParsedEvents(p.parseGrok(obj, line))
	case KindOpenCode:
		return p.trackParsedEvents(p.parseOpenCode(obj, line))
	case KindCursor, KindCopilot, KindKimi, KindQwen, KindGoose, KindKiro:
		return p.trackParsedEvents(p.parseExtendedStreamJSON(obj, line))
	default:
		return p.trackParsedEvents(p.parseGenericJSON(obj, line))
	}
}

func (p *StreamParser) captureConversationID(candidates ...string) (string, bool) {
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c != "" {
			changed := p.conversationID != c
			p.conversationID = c
			p.confirmedConversationID = true
			return c, changed
		}
	}
	return p.conversationID, false
}

// SplitStreamEvent clamps metadata fields (Error, Status, ToolSummary) and
// splits any overly large Text and/or ToolOutput payloads into UTF-8-safe
// chunks so every serialized DataChannelAgent frame remains strictly below
// protocol.AgentMaxMessageBytes (58 KiB) and turn_done is never dropped.
func SplitStreamEvent(ev protocol.AgentStreamEvent, maxChunkBytes int) []protocol.AgentStreamEvent {
	if maxChunkBytes <= 0 || maxChunkBytes > safeEventChunkBytes {
		maxChunkBytes = safeEventChunkBytes
	}
	ev.Error = clampUTF8Bytes(ev.Error, min(maxEventErrorBytes, maxChunkBytes))
	ev.Status = clampUTF8Bytes(ev.Status, min(maxEventStatusBytes, maxChunkBytes))
	ev.ToolSummary = clampUTF8Bytes(ev.ToolSummary, min(1024, maxChunkBytes))
	ev.Model = clampUTF8Bytes(ev.Model, min(512, maxChunkBytes))
	ev.ToolName = clampUTF8Bytes(ev.ToolName, min(512, maxChunkBytes))
	ev.ToolID = clampUTF8Bytes(ev.ToolID, min(512, maxChunkBytes))
	ev.ConversationID = clampUTF8Bytes(ev.ConversationID, min(512, maxChunkBytes))

	if len(ev.Text) <= maxChunkBytes && len(ev.ToolOutput) <= maxChunkBytes {
		return []protocol.AgentStreamEvent{ev}
	}

	var out []protocol.AgentStreamEvent
	if len(ev.Text) > maxChunkBytes {
		textParts := splitUTF8Chunks(ev.Text, maxChunkBytes)
		savedOutput := ev.ToolOutput
		for i, part := range textParts {
			item := ev
			item.Text = part
			item.ToolOutput = ""
			if i == len(textParts)-1 && len(savedOutput) <= maxChunkBytes {
				item.ToolOutput = savedOutput
			}
			out = append(out, item)
		}
		if len(savedOutput) > maxChunkBytes {
			outParts := splitToolOutputEvent(ev, savedOutput, maxChunkBytes)
			for i := range outParts {
				outParts[i].Text = ""
			}
			out = append(out, outParts...)
		}
		return out
	}
	return splitToolOutputEvent(ev, ev.ToolOutput, maxChunkBytes)
}

func splitToolOutputEvent(ev protocol.AgentStreamEvent, output string, maxChunkBytes int) []protocol.AgentStreamEvent {
	parts := splitUTF8Chunks(output, maxChunkBytes)
	out := make([]protocol.AgentStreamEvent, 0, len(parts))
	for i, part := range parts {
		item := ev
		if i > 0 {
			item.Text = ""
		}
		item.ToolOutput = part
		if ev.Kind == protocol.AgentEventToolEnd && i < len(parts)-1 {
			item.Kind = protocol.AgentEventToolUpdate
			item.ToolSuccess = nil
		}
		out = append(out, item)
	}
	return out
}

func clampUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	const ellipsis = "… (truncated)"
	limit := maxBytes - len(ellipsis)
	if limit <= 0 {
		return splitUTF8Chunks(s, maxBytes)[0]
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + ellipsis
}

func splitUTF8Chunks(s string, maxBytes int) []string {
	if len(s) <= maxBytes {
		return []string{s}
	}
	var out []string
	for len(s) > 0 {
		if len(s) <= maxBytes {
			out = append(out, s)
			break
		}
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		if cut == 0 {
			_, size := utf8.DecodeRuneInString(s)
			cut = max(1, size)
		}
		out = append(out, s[:cut])
		s = s[cut:]
	}
	return out
}

func boolPtr(v bool) *bool { return &v }

func getString(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func getMap(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return nil
}

func getSlice(m map[string]any, key string) []any {
	if m == nil {
		return nil
	}
	if v, ok := m[key].([]any); ok {
		return v
	}
	return nil
}

func getBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	v, _ := m[key].(bool)
	return v
}

func getOptionalBool(m map[string]any, keys ...string) (bool, bool) {
	if m == nil {
		return false, false
	}
	for _, k := range keys {
		if v, ok := m[k].(bool); ok {
			return v, true
		}
	}
	return false, false
}

func getInt(m map[string]any, key string) int {
	v, _ := getOptionalInt(m, key)
	return v
}

func getOptionalInt(m map[string]any, key string) (int, bool) {
	if m == nil {
		return 0, false
	}
	raw, ok := m[key]
	if !ok || raw == nil {
		return 0, false
	}
	switch n := raw.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	default:
		return 0, false
	}
}

func getInt64(m map[string]any, key string) int64 {
	if m == nil {
		return 0
	}
	switch n := m[key].(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	default:
		return 0
	}
}

func firstNonNil(vals ...any) any {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}

func firstNonNilMap(maps ...map[string]any) map[string]any {
	for _, m := range maps {
		if m != nil {
			return m
		}
	}
	return nil
}

func firstNonZero(vals ...int) int {
	for _, v := range vals {
		if v != 0 {
			return v
		}
	}
	return 0
}

func extractErrorMessage(obj map[string]any) string {
	if msg := getString(obj, "message"); msg != "" {
		return msg
	}
	if errVal, ok := obj["error"]; ok && errVal != nil {
		switch e := errVal.(type) {
		case string:
			if e != "" {
				return e
			}
		case map[string]any:
			if msg := getString(e, "message", "error", "detail"); msg != "" {
				return msg
			}
		}
	}
	if msg := getString(obj, "detail", "reason"); msg != "" {
		return msg
	}
	return "agent error"
}

func hasErrorField(obj map[string]any) bool {
	if obj == nil {
		return false
	}
	raw, ok := obj["error"]
	if !ok || raw == nil {
		return false
	}
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v) != ""
	case bool:
		return v
	case map[string]any:
		return len(v) > 0
	case []any:
		return len(v) > 0
	default:
		return true
	}
}

func extractContentText(val any) string {
	switch c := val.(type) {
	case nil:
		return ""
	case string:
		return c
	case []any:
		var parts []string
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if t := getString(m, "text", "content", "output", "summary"); t != "" {
					parts = append(parts, t)
				} else if nested, ok := m["content"]; ok && nested != nil {
					if t := extractContentText(nested); t != "" {
						parts = append(parts, t)
					}
				}
			} else if s, ok := item.(string); ok && s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		if t := getString(c, "text", "content", "output", "summary", "message"); t != "" {
			return t
		}
		for _, k := range []string{"content", "output", "result"} {
			if nested, ok := c[k]; ok && nested != nil {
				switch nested.(type) {
				case []any, map[string]any:
					if t := extractContentText(nested); t != "" {
						return t
					}
				}
			}
		}
		b, err := json.Marshal(c)
		if err == nil {
			return string(b)
		}
	default:
		return fmt.Sprint(val)
	}
	return ""
}

func summarizeAny(val any) string {
	if val == nil {
		return ""
	}
	var text string
	switch v := val.(type) {
	case string:
		text = strings.TrimSpace(v)
	case map[string]any:
		if len(v) == 0 {
			return ""
		}
		for _, k := range []string{
			"command", "CommandLine", "cmd",
			"file_path", "TargetFile", "AbsolutePath", "DirectoryPath", "Path", "path",
			"pattern", "Query", "query", "Url", "url",
		} {
			if s := getString(v, k); s != "" {
				text = s
				break
			}
		}
		if text == "" {
			if paths := summarizeFileChangePaths(v["changes"]); paths != "" {
				text = paths
			} else if b, err := json.Marshal(v); err == nil {
				text = string(b)
			}
		}
	case []any:
		if paths := summarizeFileChangePaths(v); paths != "" {
			text = paths
		} else if b, err := json.Marshal(v); err == nil {
			text = string(b)
		}
	default:
		if b, err := json.Marshal(v); err == nil {
			text = string(b)
		}
	}
	text = strings.TrimSpace(text)
	if text == "" || text == "{}" || text == "[]" {
		return ""
	}
	if utf8.RuneCountInString(text) > maxToolSummaryRunes {
		runes := []rune(text)
		return string(runes[:maxToolSummaryRunes-1]) + "…"
	}
	return text
}
