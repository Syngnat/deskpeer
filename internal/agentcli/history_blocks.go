package agentcli

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
)

// MaxConversationTitleRunes caps sanitized human conversation titles at 80 runes.
const MaxConversationTitleRunes = 80

var conversationNoiseXMLTags = []string{
	"environment_context",
	"ADDITIONAL_METADATA",
	"SYSTEM_MESSAGE",
	"USER_SETTINGS_CHANGE",
	"CONTEXT_SUMMARY",
	"CONVERSATION_SUMMARY",
	"system-reminder",
	"local-command-stdout",
	"local-command-caveat",
	"command-name",
	"command-message",
	"command-args",
	"INSTRUCTIONS",
	"permissions instructions",
	"collaboration_mode",
	"skills_instructions",
	"user_instructions",
}

func stripConversationNoiseBlocks(s string) string {
	for {
		prev := s
		for _, tag := range conversationNoiseXMLTags {
			s = stripCaseInsensitiveXMLBlock(s, tag)
		}
		if s == prev {
			return s
		}
	}
}

// SanitizeConversationTitle extracts a clean, human-readable conversation title
// from raw prompt or native CLI metadata:
//   - Unwraps <USER_REQUEST>...</USER_REQUEST> (extracting the inner request)
//   - Strips <environment_context>, <ADDITIONAL_METADATA>, <SYSTEM_MESSAGE>,
//     and other synthetic prompt wrapper blocks
//   - Strips ANSI escape sequences and control characters, collapses whitespace,
//     and truncates cleanly at 80 runes
//   - Treats empty strings, "Agent task", "(untitled)", strings equal to convID,
//     or raw UUID-like identifiers as untitled ("")
func SanitizeConversationTitle(raw, convID string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = stripConversationNoiseBlocks(s)
	if inner, ok := extractCaseInsensitiveXMLInner(s, "USER_REQUEST"); ok {
		s = stripConversationNoiseBlocks(inner)
	}
	s = stripCaseInsensitiveLiteralTag(s, "USER_REQUEST")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if asciiEqualFoldPrefix(s, "# agents.md") {
		return ""
	}

	cleaned := stripANSIAndControlsToSpaces(s)
	fields := strings.Fields(cleaned)
	if len(fields) == 0 {
		return ""
	}
	joined := strings.Join(fields, " ")
	if isUntitledConversationLabel(joined, convID) {
		return ""
	}
	if utf8.RuneCountInString(joined) <= MaxConversationTitleRunes {
		return joined
	}
	runes := []rune(joined)
	truncated := strings.TrimRight(string(runes[:MaxConversationTitleRunes-1]), " ")
	if truncated == "" || isUntitledConversationLabel(truncated, convID) {
		return ""
	}
	return truncated + "…"
}

// ExtractTranscriptTitle returns a sanitized human title from the first user
// turn in msgs, or "" when no user turn produces a non-empty title.
func ExtractTranscriptTitle(msgs []protocol.AgentHistoryMessage, convID string) string {
	for _, m := range msgs {
		if !strings.EqualFold(strings.TrimSpace(m.Role), "user") {
			continue
		}
		if t := SanitizeConversationTitle(m.Text, convID); t != "" {
			return t
		}
	}
	return ""
}

func isUntitledConversationLabel(s, convID string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return true
	}
	if strings.EqualFold(trimmed, "Agent task") ||
		strings.EqualFold(trimmed, "(untitled)") ||
		strings.EqualFold(trimmed, "untitled") {
		return true
	}
	if cid := strings.TrimSpace(convID); cid != "" && strings.EqualFold(trimmed, cid) {
		return true
	}
	return isRawUUIDLikeIdentifier(trimmed)
}

func isRawUUIDLikeIdentifier(s string) bool {
	if strings.IndexFunc(s, unicode.IsSpace) >= 0 {
		return false
	}
	candidate := strings.TrimSpace(s)
	if len(candidate) >= 2 && candidate[0] == '{' && candidate[len(candidate)-1] == '}' {
		candidate = candidate[1 : len(candidate)-1]
	}
	for _, pfx := range []string{
		"urn:uuid:",
		"conv-", "conv_",
		"sess-", "sess_",
		"session-", "session_",
		"thread-", "thread_",
		"thr-", "thr_",
		"chat-", "chat_",
		"ses-", "ses_",
		"msg-", "msg_",
	} {
		if asciiEqualFoldPrefix(candidate, pfx) {
			rest := candidate[len(pfx):]
			if isCanonicalUUID(rest) || isContiguousHexID(rest, 24, 64) || isOpaquePrefixedToken(rest, 20) {
				return true
			}
		}
	}
	return isCanonicalUUID(candidate) || isContiguousHexID(candidate, 32, 64)
}

func isCanonicalUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		switch i {
		case 8, 13, 18, 23:
			if s[i] != '-' {
				return false
			}
		default:
			if !isHexDigit(s[i]) {
				return false
			}
		}
	}
	return true
}

func isContiguousHexID(s string, minLen, maxLen int) bool {
	if len(s) < minLen || len(s) > maxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isHexDigit(s[i]) {
			return false
		}
	}
	return true
}

func isOpaquePrefixedToken(s string, minLen int) bool {
	if len(s) < minLen || len(s) > 128 {
		return false
	}
	hasDigit := false
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b >= '0' && b <= '9' {
			hasDigit = true
			continue
		}
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '-' || b == '_' {
			continue
		}
		return false
	}
	return hasDigit
}

func asciiEqualFoldPrefix(s, target string) bool {
	if len(s) < len(target) {
		return false
	}
	for i := 0; i < len(target); i++ {
		a := s[i]
		b := target[i]
		if a == b {
			continue
		}
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func extractCaseInsensitiveXMLInner(s, tag string) (string, bool) {
	openIdx, openEnd, selfClosing := findCaseInsensitiveTagOpen(s, tag)
	if openIdx < 0 || selfClosing {
		return "", false
	}
	rest := s[openEnd:]
	closeIdx, _ := findCaseInsensitiveTagClose(rest, tag)
	if closeIdx >= 0 {
		return rest[:closeIdx], true
	}
	return rest, true
}

func stripCaseInsensitiveXMLBlock(s, tag string) string {
	searchFrom := 0
	for searchFrom < len(s) {
		relOpenIdx, relOpenEnd, selfClosing := findCaseInsensitiveTagOpen(s[searchFrom:], tag)
		if relOpenIdx < 0 {
			return s
		}
		openIdx := searchFrom + relOpenIdx
		openEnd := searchFrom + relOpenEnd
		if selfClosing {
			s = s[:openIdx] + " " + s[openEnd:]
			searchFrom = openIdx + 1
			continue
		}
		rest := s[openEnd:]
		closeIdx, closeEnd := findCaseInsensitiveTagClose(rest, tag)
		if closeIdx < 0 {
			// Only truncate from an unclosed noise tag onward when the tag sits
			// at the start of the (trimmed) string; never chop mid-sentence
			// prompts like "Fix <environment_context> parser".
			if strings.TrimSpace(s[:openIdx]) == "" {
				return s[:openIdx]
			}
			searchFrom = openEnd
			continue
		}
		s = s[:openIdx] + " " + rest[closeEnd:]
		searchFrom = openIdx + 1
	}
	return s
}

func stripCaseInsensitiveLiteralTag(s, tag string) string {
	for {
		openIdx, openEnd, _ := findCaseInsensitiveTagOpen(s, tag)
		if openIdx < 0 {
			break
		}
		s = s[:openIdx] + " " + s[openEnd:]
	}
	for {
		closeIdx, closeEnd := findCaseInsensitiveTagClose(s, tag)
		if closeIdx < 0 {
			break
		}
		s = s[:closeIdx] + " " + s[closeEnd:]
	}
	return s
}

// findCaseInsensitiveTagOpen performs ASCII case-insensitive matching directly
// on byte indices of s without calling strings.ToLower(s), guaranteeing that
// returned byte offsets remain valid even when s contains Unicode characters
// whose UTF-8 byte length changes under case folding (e.g. 'İ' U+0130 or 'K' U+212A).
func findCaseInsensitiveTagOpen(s, tag string) (start, end int, selfClosing bool) {
	if tag == "" {
		return -1, -1, false
	}
	offset := 0
	for offset < len(s) {
		rel := strings.IndexByte(s[offset:], '<')
		if rel < 0 {
			return -1, -1, false
		}
		pos := offset + rel
		afterName := pos + 1 + len(tag)
		if afterName < len(s) && asciiEqualFoldPrefix(s[pos+1:], tag) {
			ch := s[afterName]
			if ch == '>' {
				return pos, afterName + 1, false
			}
			if isASCIIWhitespace(ch) || ch == '/' {
				if gt := strings.IndexByte(s[afterName:], '>'); gt >= 0 {
					endIdx := afterName + gt + 1
					trimEnd := afterName + gt
					for trimEnd > afterName && isASCIIWhitespace(s[trimEnd-1]) {
						trimEnd--
					}
					sc := trimEnd > afterName && s[trimEnd-1] == '/'
					return pos, endIdx, sc
				}
				return pos, len(s), false
			}
		}
		offset = pos + 1
	}
	return -1, -1, false
}

// findCaseInsensitiveTagClose matches </tag> directly on byte indices of s
// without calling strings.ToLower(s).
func findCaseInsensitiveTagClose(s, tag string) (start, end int) {
	if tag == "" {
		return -1, -1
	}
	offset := 0
	for offset < len(s) {
		rel := strings.IndexByte(s[offset:], '<')
		if rel < 0 {
			return -1, -1
		}
		pos := offset + rel
		afterName := pos + 2 + len(tag)
		if afterName < len(s) && s[pos+1] == '/' && asciiEqualFoldPrefix(s[pos+2:], tag) {
			j := afterName
			for j < len(s) && isASCIIWhitespace(s[j]) {
				j++
			}
			if j < len(s) && s[j] == '>' {
				return pos, j + 1
			}
		}
		offset = pos + 1
	}
	return -1, -1
}

func stripANSIAndControlsToSpaces(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); {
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
			b.WriteByte(' ')
			continue
		}
		if unicode.IsControl(r) || isBidiControlRune(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// --- Chronological Interleaved Assistant History Blocks ---

func toolSliceHasID(tools []protocol.AgentHistoryToolItem, id string) bool {
	if id == "" {
		return false
	}
	for i := range tools {
		if tools[i].ID == id {
			return true
		}
	}
	return false
}

func assignDeterministicToolID(existing []protocol.AgentHistoryToolItem, rawID string, nextSeq int) string {
	cand := strings.TrimSpace(rawID)
	if cand != "" && !toolSliceHasID(existing, cand) {
		return cand
	}
	seq := max(1, nextSeq)
	for {
		cand = fmt.Sprintf("ht-%d", seq)
		if !toolSliceHasID(existing, cand) {
			return cand
		}
		seq++
	}
}

// maxTranscriptBlocksPerMsg bounds cur.Blocks during huge multi-step turns
// (at most maxTranscriptToolsPerMsg tools + 2 coalesced text/thinking blocks per
// gap = 242 <= 256) so memory and eviction CPU remain O(1) per step.
const maxTranscriptBlocksPerMsg = maxTranscriptToolsPerMsg*3 + 16

func appendAssistantThinking(cur *protocol.AgentHistoryMessage, chunk, sep string) {
	if cur == nil || chunk == "" {
		return
	}
	cur.Thinking = appendTranscriptSection(cur.Thinking, chunk, sep, maxTranscriptMsgThinkBytes)
	if n := len(cur.Blocks); n > 0 && cur.Blocks[n-1].Kind == "thinking" {
		cur.Blocks[n-1].Text = appendTranscriptSection(cur.Blocks[n-1].Text, chunk, sep, maxTranscriptMsgThinkBytes)
		return
	}
	cur.Blocks = append(cur.Blocks, protocol.AgentHistoryBlock{
		Kind: "thinking",
		Text: truncateUTF8Transcript(chunk, maxTranscriptMsgThinkBytes),
	})
	if len(cur.Blocks) > maxTranscriptBlocksPerMsg {
		cur.Blocks = compactHistoryBlocks(cur.Blocks, maxTranscriptBlocksPerMsg)
	}
}

func appendAssistantText(cur *protocol.AgentHistoryMessage, chunk, sep string) {
	if cur == nil || chunk == "" {
		return
	}
	cur.Text = appendTranscriptSection(cur.Text, chunk, sep, maxTranscriptMsgTextBytes*2)
	if n := len(cur.Blocks); n > 0 && cur.Blocks[n-1].Kind == "text" {
		cur.Blocks[n-1].Text = appendTranscriptSection(cur.Blocks[n-1].Text, chunk, sep, maxTranscriptMsgTextBytes*2)
		return
	}
	cur.Blocks = append(cur.Blocks, protocol.AgentHistoryBlock{
		Kind: "text",
		Text: truncateUTF8Transcript(chunk, maxTranscriptMsgTextBytes*2),
	})
	if len(cur.Blocks) > maxTranscriptBlocksPerMsg {
		cur.Blocks = compactHistoryBlocks(cur.Blocks, maxTranscriptBlocksPerMsg)
	}
}

func appendCoalescedHistoryBlock(dst []protocol.AgentHistoryBlock, blk protocol.AgentHistoryBlock) []protocol.AgentHistoryBlock {
	switch blk.Kind {
	case "thinking":
		if blk.Text == "" {
			return dst
		}
		if n := len(dst); n > 0 && dst[n-1].Kind == "thinking" {
			dst[n-1].Text = appendTranscriptSection(dst[n-1].Text, blk.Text, "\n\n", maxTranscriptMsgThinkBytes)
			return dst
		}
		blk.Text = truncateUTF8Transcript(blk.Text, maxTranscriptMsgThinkBytes)
		return append(dst, blk)
	case "text":
		if blk.Text == "" {
			return dst
		}
		if n := len(dst); n > 0 && dst[n-1].Kind == "text" {
			dst[n-1].Text = appendTranscriptSection(dst[n-1].Text, blk.Text, "\n\n", maxTranscriptMsgTextBytes*2)
			return dst
		}
		blk.Text = truncateUTF8Transcript(blk.Text, maxTranscriptMsgTextBytes*2)
		return append(dst, blk)
	case "tool":
		if strings.TrimSpace(blk.ToolID) == "" {
			return dst
		}
		return append(dst, protocol.AgentHistoryBlock{Kind: "tool", ToolID: strings.TrimSpace(blk.ToolID)})
	default:
		return dst
	}
}

func compactNonToolSpan(span []protocol.AgentHistoryBlock) []protocol.AgentHistoryBlock {
	var thinkText, proseText string
	firstKind := ""
	for _, blk := range span {
		switch blk.Kind {
		case "thinking":
			if blk.Text == "" {
				continue
			}
			if firstKind == "" {
				firstKind = "thinking"
			}
			thinkText = appendTranscriptSection(thinkText, blk.Text, "\n\n", maxTranscriptMsgThinkBytes)
		case "text":
			if blk.Text == "" {
				continue
			}
			if firstKind == "" {
				firstKind = "text"
			}
			proseText = appendTranscriptSection(proseText, blk.Text, "\n\n", maxTranscriptMsgTextBytes*2)
		}
	}
	out := make([]protocol.AgentHistoryBlock, 0, 2)
	if firstKind == "text" {
		if proseText != "" {
			out = append(out, protocol.AgentHistoryBlock{Kind: "text", Text: proseText})
		}
		if thinkText != "" {
			out = append(out, protocol.AgentHistoryBlock{Kind: "thinking", Text: thinkText})
		}
	} else {
		if thinkText != "" {
			out = append(out, protocol.AgentHistoryBlock{Kind: "thinking", Text: thinkText})
		}
		if proseText != "" {
			out = append(out, protocol.AgentHistoryBlock{Kind: "text", Text: proseText})
		}
	}
	return out
}

func compactHistoryBlocks(blocks []protocol.AgentHistoryBlock, maxBlocks int) []protocol.AgentHistoryBlock {
	if maxBlocks <= 0 || len(blocks) <= maxBlocks {
		return blocks
	}
	out := make([]protocol.AgentHistoryBlock, 0, maxBlocks)
	excess := len(blocks) - maxBlocks
	for i := 0; i < len(blocks); {
		if blocks[i].Kind == "tool" {
			out = appendCoalescedHistoryBlock(out, blocks[i])
			i++
			continue
		}
		j := i
		for j < len(blocks) && blocks[j].Kind != "tool" {
			j++
		}
		span := blocks[i:j]
		if excess > 0 && len(span) > 2 {
			compacted := compactNonToolSpan(span)
			if saved := len(span) - len(compacted); saved > 0 {
				excess -= saved
			}
			for _, blk := range compacted {
				out = appendCoalescedHistoryBlock(out, blk)
			}
		} else {
			for _, blk := range span {
				out = appendCoalescedHistoryBlock(out, blk)
			}
		}
		i = j
	}
	return out
}

func pruneHistoryBlocksByToolID(blocks []protocol.AgentHistoryBlock, evictedToolID string) []protocol.AgentHistoryBlock {
	if len(blocks) == 0 || strings.TrimSpace(evictedToolID) == "" {
		return blocks
	}
	out := make([]protocol.AgentHistoryBlock, 0, min(len(blocks), maxTranscriptBlocksPerMsg))
	for _, blk := range blocks {
		if blk.Kind == "tool" && blk.ToolID == evictedToolID {
			continue
		}
		out = appendCoalescedHistoryBlock(out, blk)
	}
	if len(out) > maxTranscriptBlocksPerMsg {
		out = compactHistoryBlocks(out, maxTranscriptBlocksPerMsg)
	}
	return out
}

func finalizeAssistantHistoryBlocks(cur *protocol.AgentHistoryMessage) {
	if cur == nil || len(cur.Blocks) == 0 {
		return
	}
	validTools := make(map[string]struct{}, len(cur.Tools))
	for i := range cur.Tools {
		if id := strings.TrimSpace(cur.Tools[i].ID); id != "" {
			validTools[id] = struct{}{}
		}
	}
	out := make([]protocol.AgentHistoryBlock, 0, len(cur.Blocks))
	for _, blk := range cur.Blocks {
		switch blk.Kind {
		case "thinking", "text":
			blk.Text = strings.TrimSpace(blk.Text)
			if blk.Text == "" {
				continue
			}
		case "tool":
			if _, ok := validTools[strings.TrimSpace(blk.ToolID)]; !ok {
				continue
			}
		default:
			continue
		}
		out = appendCoalescedHistoryBlock(out, blk)
	}
	if len(out) == 0 {
		cur.Blocks = nil
	} else {
		cur.Blocks = out
	}
}

// NormalizeHistoryMessageBlocks ensures deterministic non-empty tool IDs,
// prunes any orphaned tool blocks, synthesizes fallback blocks for legacy
// synthetic assistant messages when Blocks is empty, and bounds total thinking
// and prose text bytes across Blocks while preserving exact chronological order.
func NormalizeHistoryMessageBlocks(m *protocol.AgentHistoryMessage, maxThinkBytes, maxTextBytes int) {
	if m == nil {
		return
	}
	for i := range m.Tools {
		m.Tools[i].ID = assignDeterministicToolID(m.Tools[:i], m.Tools[i].ID, i+1)
	}
	if !strings.EqualFold(strings.TrimSpace(m.Role), "assistant") {
		m.Blocks = nil
		return
	}
	if len(m.Blocks) == 0 {
		var synth []protocol.AgentHistoryBlock
		if m.Thinking != "" {
			synth = append(synth, protocol.AgentHistoryBlock{Kind: "thinking", Text: m.Thinking})
		}
		for _, tc := range m.Tools {
			synth = append(synth, protocol.AgentHistoryBlock{Kind: "tool", ToolID: tc.ID})
		}
		if m.Text != "" {
			synth = append(synth, protocol.AgentHistoryBlock{Kind: "text", Text: m.Text})
		}
		m.Blocks = synth
	} else {
		m.Blocks = append([]protocol.AgentHistoryBlock(nil), m.Blocks...)
	}
	SyncHistoryMessageToolBlocks(m)
	if maxThinkBytes >= 0 {
		capHistoryBlockKindBytes(m, "thinking", maxThinkBytes)
	}
	if maxTextBytes >= 0 {
		capHistoryBlockKindBytes(m, "text", maxTextBytes)
	}
}

// StripHistoryMessageThinkingBlocks removes all "thinking" blocks from m.Blocks
// while preserving chronological ordering and coalescing newly-adjacent text blocks.
func StripHistoryMessageThinkingBlocks(m *protocol.AgentHistoryMessage) {
	capHistoryBlockKindBytes(m, "thinking", 0)
}

// SyncHistoryMessageToolBlocks prunes any "tool" block from m.Blocks whose
// ToolID is no longer present in m.Tools, preserving block order.
func SyncHistoryMessageToolBlocks(m *protocol.AgentHistoryMessage) {
	if m == nil || len(m.Blocks) == 0 {
		return
	}
	validTools := make(map[string]struct{}, len(m.Tools))
	for i := range m.Tools {
		if id := strings.TrimSpace(m.Tools[i].ID); id != "" {
			validTools[id] = struct{}{}
		}
	}
	out := make([]protocol.AgentHistoryBlock, 0, len(m.Blocks))
	for _, blk := range m.Blocks {
		if blk.Kind == "tool" {
			if _, ok := validTools[strings.TrimSpace(blk.ToolID)]; !ok {
				continue
			}
		}
		out = appendCoalescedHistoryBlock(out, blk)
	}
	if len(out) == 0 {
		m.Blocks = nil
	} else {
		m.Blocks = out
	}
}

// CapHistoryMessageBlockText caps total prose "text" bytes across m.Blocks to
// maxTextBytes while keeping remaining blocks in exact chronological order.
func CapHistoryMessageBlockText(m *protocol.AgentHistoryMessage, maxTextBytes int) {
	capHistoryBlockKindBytes(m, "text", maxTextBytes)
}

func capHistoryBlockKindBytes(m *protocol.AgentHistoryMessage, targetKind string, budget int) {
	if m == nil || len(m.Blocks) == 0 {
		return
	}
	rem := max(0, budget)
	out := make([]protocol.AgentHistoryBlock, 0, len(m.Blocks))
	for _, blk := range m.Blocks {
		if blk.Kind == targetKind {
			if rem <= 0 {
				continue
			}
			txt := strings.TrimSpace(blk.Text)
			if txt == "" {
				continue
			}
			if len(txt) <= rem {
				rem -= len(txt)
				blk.Text = txt
			} else {
				blk.Text = truncateUTF8Transcript(txt, rem)
				rem = 0
				if strings.TrimSpace(blk.Text) == "" {
					continue
				}
			}
		}
		out = appendCoalescedHistoryBlock(out, blk)
	}
	if len(out) == 0 {
		m.Blocks = nil
	} else {
		m.Blocks = out
	}
}
