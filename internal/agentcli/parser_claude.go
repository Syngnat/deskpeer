package agentcli

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
)

func claudeStreamBlockKey(msgID string, blockIdx int, blockKind string) string {
	return fmt.Sprintf("%s:%d:%s", msgID, blockIdx, blockKind)
}

func (p *StreamParser) migrateClaudeAnonBlockKeys(targetMsgID string) {
	if targetMsgID == "" || len(p.claudeBlockEmitted) == 0 {
		return
	}
	const anonPrefix = "_stream:"
	for k, n := range p.claudeBlockEmitted {
		if strings.HasPrefix(k, anonPrefix) {
			suffix := strings.TrimPrefix(k, anonPrefix)
			newKey := targetMsgID + ":" + suffix
			if n > p.claudeBlockEmitted[newKey] {
				p.claudeBlockEmitted[newKey] = n
			}
			delete(p.claudeBlockEmitted, k)
		}
	}
}

func (p *StreamParser) clearClaudeAnonBlockKeys() {
	const anonPrefix = "_stream:"
	for k := range p.claudeBlockEmitted {
		if strings.HasPrefix(k, anonPrefix) {
			delete(p.claudeBlockEmitted, k)
		}
	}
	p.claudeAnonStreamActive = false
}

func sliceUTF8FromByteOffset(full string, offset int) string {
	if offset <= 0 {
		return full
	}
	if offset >= len(full) {
		return ""
	}
	for offset < len(full) && !utf8.RuneStart(full[offset]) {
		offset++
	}
	return full[offset:]
}

func (p *StreamParser) parseClaude(obj map[string]any) []protocol.AgentStreamEvent {
	evType := strings.ToLower(getString(obj, "type"))
	sessionID := getString(obj, "session_id", "conversation_id")
	var discoveredNewID bool
	if sessionID != "" {
		_, discoveredNewID = p.captureConversationID(sessionID)
	}

	switch evType {
	case "system":
		subtype := strings.ToLower(getString(obj, "subtype"))
		model := getString(obj, "model")
		// Emit session_init only on explicit subtype=="init" or the very first
		// time a session_id is discovered, avoiding spurious session_init events
		// with empty model on hook_response / compact_boundary system frames.
		if subtype == "init" || (subtype == "" && discoveredNewID) {
			return []protocol.AgentStreamEvent{{
				Kind:           protocol.AgentEventSessionInit,
				ConversationID: p.conversationID,
				Model:          model,
			}}
		}
		return nil

	case "stream_event":
		inner := getMap(obj, "event")
		if inner == nil {
			return nil
		}
		return p.parseClaudeStreamEvent(inner)

	case "assistant":
		msg := getMap(obj, "message")
		if msg == nil {
			return nil
		}
		msgID := strings.TrimSpace(getString(msg, "id"))
		if msgID != "" {
			if p.claudeCurMsgID == "" || p.claudeAnonStreamActive {
				p.migrateClaudeAnonBlockKeys(msgID)
				p.claudeAnonStreamActive = false
			}
			p.claudeCurMsgID = msgID
		}
		useTrackedBlocks := msgID != "" || p.claudeCurMsgID != "" || p.claudeAnonStreamActive
		effectiveMsgID := msgID
		if effectiveMsgID == "" {
			effectiveMsgID = nonEmptyStr(p.claudeCurMsgID, "_stream")
		}

		var out []protocol.AgentStreamEvent
		for blockIdx, rawBlock := range getSlice(msg, "content") {
			block, ok := rawBlock.(map[string]any)
			if !ok {
				continue
			}
			bType := strings.ToLower(getString(block, "type"))
			switch bType {
			case "text":
				text := getString(block, "text")
				if text == "" {
					continue
				}
				if !useTrackedBlocks {
					out = append(out, protocol.AgentStreamEvent{
						Kind: protocol.AgentEventTextDelta,
						Text: text,
					})
					continue
				}
				key := claudeStreamBlockKey(effectiveMsgID, blockIdx, "text")
				already := p.claudeBlockEmitted[key]
				if len(text) > already {
					deltaText := sliceUTF8FromByteOffset(text, already)
					p.claudeBlockEmitted[key] = len(text)
					if deltaText != "" {
						out = append(out, protocol.AgentStreamEvent{
							Kind: protocol.AgentEventTextDelta,
							Text: deltaText,
						})
					}
				}
			case "thinking":
				thinking := getString(block, "thinking", "text")
				if thinking == "" {
					continue
				}
				if !useTrackedBlocks {
					out = append(out, protocol.AgentStreamEvent{
						Kind: protocol.AgentEventThinkingDelta,
						Text: thinking,
					})
					continue
				}
				key := claudeStreamBlockKey(effectiveMsgID, blockIdx, "thinking")
				already := p.claudeBlockEmitted[key]
				if len(thinking) > already {
					deltaThink := sliceUTF8FromByteOffset(thinking, already)
					p.claudeBlockEmitted[key] = len(thinking)
					if deltaThink != "" {
						out = append(out, protocol.AgentStreamEvent{
							Kind: protocol.AgentEventThinkingDelta,
							Text: deltaThink,
						})
					}
				}
			case "tool_use":
				id := getString(block, "id")
				name := getString(block, "name")
				summary := summarizeAny(block["input"])
				if id != "" && p.seenToolStart[id] {
					if summary != "" {
						out = append(out, protocol.AgentStreamEvent{
							Kind:        protocol.AgentEventToolUpdate,
							ToolID:      id,
							ToolName:    name,
							ToolSummary: summary,
						})
					}
				} else {
					if id != "" {
						p.seenToolStart[id] = true
					}
					out = append(out, protocol.AgentStreamEvent{
						Kind:        protocol.AgentEventToolStart,
						ToolID:      id,
						ToolName:    name,
						ToolSummary: summary,
					})
				}
			}
		}
		return out

	case "user":
		p.claudeCurMsgID = ""
		p.clearClaudeAnonBlockKeys()
		msg := getMap(obj, "message")
		if msg == nil {
			return nil
		}
		var out []protocol.AgentStreamEvent
		for _, rawBlock := range getSlice(msg, "content") {
			block, ok := rawBlock.(map[string]any)
			if !ok {
				continue
			}
			if strings.ToLower(getString(block, "type")) != "tool_result" {
				continue
			}
			toolID := getString(block, "tool_use_id", "id")
			success := !getBool(block, "is_error")
			out = append(out, protocol.AgentStreamEvent{
				Kind:        protocol.AgentEventToolEnd,
				ToolID:      toolID,
				ToolOutput:  extractContentText(block["content"]),
				ToolSuccess: boolPtr(success),
			})
		}
		return out

	case "result":
		p.sawTurnDone = true
		p.claudeCurMsgID = ""
		p.clearClaudeAnonBlockKeys()
		usage := getMap(obj, "usage")
		ev := protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: p.conversationID,
			DurationMs:     getInt64(obj, "duration_ms"),
			InputTokens:    getInt(usage, "input_tokens"),
			OutputTokens:   getInt(usage, "output_tokens"),
		}
		isErr := getBool(obj, "is_error") || strings.EqualFold(getString(obj, "subtype"), "error")
		if isErr {
			errText := getString(obj, "error", "result", "message")
			if errText == "" {
				if errs := getSlice(obj, "errors"); len(errs) > 0 {
					errText = strings.TrimSpace(extractContentText(errs))
				}
			}
			if errText == "" {
				errText = "agent turn failed"
			}
			ev.Error = errText
			return []protocol.AgentStreamEvent{
				{Kind: protocol.AgentEventError, Error: errText},
				ev,
			}
		}
		var out []protocol.AgentStreamEvent
		if !p.emittedText {
			if finalText := getString(obj, "result"); finalText != "" {
				out = append(out, protocol.AgentStreamEvent{
					Kind: protocol.AgentEventTextDelta,
					Text: finalText,
				})
			}
		}
		out = append(out, ev)
		return out

	case "error":
		return []protocol.AgentStreamEvent{{
			Kind:  protocol.AgentEventError,
			Error: extractErrorMessage(obj),
		}}
	}
	return nil
}

func (p *StreamParser) parseClaudeStreamEvent(ev map[string]any) []protocol.AgentStreamEvent {
	innerType := strings.ToLower(getString(ev, "type"))
	index := getInt(ev, "index")
	switch innerType {
	case "message_start":
		msg := getMap(ev, "message")
		if mid := strings.TrimSpace(getString(msg, "id")); mid != "" {
			p.claudeCurMsgID = mid
			p.claudeAnonStreamActive = false
		} else {
			p.claudeCurMsgID = ""
			p.clearClaudeAnonBlockKeys()
		}
		return nil
	case "content_block_start":
		cb := getMap(ev, "content_block")
		if cb == nil {
			return nil
		}
		cbType := strings.ToLower(getString(cb, "type"))
		switch cbType {
		case "tool_use":
			id := getString(cb, "id")
			name := getString(cb, "name")
			if id != "" {
				p.claudeToolByIndex[index] = id
				p.seenToolStart[id] = true
			}
			return []protocol.AgentStreamEvent{{
				Kind:        protocol.AgentEventToolStart,
				ToolID:      id,
				ToolName:    name,
				ToolSummary: summarizeAny(cb["input"]),
			}}
		case "text":
			if initText := getString(cb, "text"); initText != "" {
				mid := p.claudeCurMsgID
				if mid == "" {
					mid = "_stream"
					p.claudeAnonStreamActive = true
				}
				p.claudeBlockEmitted[claudeStreamBlockKey(mid, index, "text")] += len(initText)
				return []protocol.AgentStreamEvent{{
					Kind: protocol.AgentEventTextDelta,
					Text: initText,
				}}
			}
		case "thinking":
			if initThink := getString(cb, "thinking", "text"); initThink != "" {
				mid := p.claudeCurMsgID
				if mid == "" {
					mid = "_stream"
					p.claudeAnonStreamActive = true
				}
				p.claudeBlockEmitted[claudeStreamBlockKey(mid, index, "thinking")] += len(initThink)
				return []protocol.AgentStreamEvent{{
					Kind: protocol.AgentEventThinkingDelta,
					Text: initThink,
				}}
			}
		}
	case "content_block_delta":
		delta := getMap(ev, "delta")
		if delta == nil {
			return nil
		}
		mid := p.claudeCurMsgID
		if mid == "" {
			mid = "_stream"
			p.claudeAnonStreamActive = true
		}
		switch strings.ToLower(getString(delta, "type")) {
		case "text_delta":
			if text := getString(delta, "text"); text != "" {
				p.claudeBlockEmitted[claudeStreamBlockKey(mid, index, "text")] += len(text)
				return []protocol.AgentStreamEvent{{
					Kind: protocol.AgentEventTextDelta,
					Text: text,
				}}
			}
		case "thinking_delta":
			if thinking := getString(delta, "thinking", "text"); thinking != "" {
				p.claudeBlockEmitted[claudeStreamBlockKey(mid, index, "thinking")] += len(thinking)
				return []protocol.AgentStreamEvent{{
					Kind: protocol.AgentEventThinkingDelta,
					Text: thinking,
				}}
			}
		case "input_json_delta":
			// Intentionally do not write raw streaming JSON argument fragments
			// into ToolOutput; the full parsed ToolSummary arrives on the
			// subsequent assistant tool_use block.
			return nil
		}
	}
	return nil
}
