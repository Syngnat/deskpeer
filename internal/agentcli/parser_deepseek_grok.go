package agentcli

import (
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

func (p *StreamParser) parseDeepSeek(obj map[string]any, rawLine string) []protocol.AgentStreamEvent {
	sessionID := getString(obj, "session_id", "sessionId", "conversation_id", "conversationId")
	var discoveredNewID bool
	if sessionID != "" {
		_, discoveredNewID = p.captureConversationID(sessionID)
	}
	evType := strings.ToLower(getString(obj, "type", "event", "kind"))
	var out []protocol.AgentStreamEvent
	if discoveredNewID {
		out = append(out, protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventSessionInit,
			ConversationID: p.conversationID,
			Model:          getString(obj, "model"),
		})
	}

	switch evType {
	case "init", "session", "session.started", "session_init":
		if !discoveredNewID && p.conversationID != "" {
			out = append(out, protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventSessionInit,
				ConversationID: p.conversationID,
				Model:          getString(obj, "model"),
			})
		}
		return out

	case "thinking", "reasoning", "reasoning_delta", "thinking_delta", "thought":
		text := getString(obj, "delta", "reasoning_content", "reasoning", "thinking", "text", "content")
		if text == "" {
			text = extractContentText(obj["content"])
		}
		if text != "" {
			out = append(out, protocol.AgentStreamEvent{
				Kind: protocol.AgentEventThinkingDelta,
				Text: text,
			})
		}
		return out

	case "text", "text_delta", "message", "assistant", "delta", "content":
		if reasoning := getString(obj, "reasoning_content", "reasoning", "thinking"); reasoning != "" {
			out = append(out, protocol.AgentStreamEvent{
				Kind: protocol.AgentEventThinkingDelta,
				Text: reasoning,
			})
		}
		text := getString(obj, "delta", "text", "content")
		if text == "" {
			text = extractContentText(firstNonNil(obj["content"], obj["message"]))
		}
		if text != "" {
			out = append(out, protocol.AgentStreamEvent{
				Kind: protocol.AgentEventTextDelta,
				Text: text,
			})
		}
		return out

	case "tool_call", "tool_use", "tool_start", "tool.start":
		id := getString(obj, "tool_call_id", "tool_id", "call_id", "id")
		name := getString(obj, "tool_name", "name", "tool")
		if name == "" {
			name = "tool"
		}
		summary := getString(obj, "summary", "title")
		if summary == "" {
			summary = summarizeAny(firstNonNil(obj["arguments"], obj["args"], obj["input"]))
		}
		if id != "" {
			p.seenToolStart[id] = true
		}
		out = append(out, protocol.AgentStreamEvent{
			Kind:        protocol.AgentEventToolStart,
			ToolID:      id,
			ToolName:    name,
			ToolSummary: summary,
		})
		return out

	case "tool_result", "tool_output", "tool_end", "tool.end":
		id := getString(obj, "tool_call_id", "tool_id", "call_id", "id")
		name := getString(obj, "tool_name", "name", "tool")
		output := getString(obj, "output", "result", "content")
		if output == "" {
			output = extractContentText(firstNonNil(obj["output"], obj["result"], obj["content"]))
		}
		status := strings.ToLower(getString(obj, "status"))
		success := !getBool(obj, "is_error") && status != "error" && status != "failed" && !hasErrorField(obj)
		out = append(out, protocol.AgentStreamEvent{
			Kind:        protocol.AgentEventToolEnd,
			ToolID:      id,
			ToolName:    name,
			ToolOutput:  output,
			ToolSuccess: boolPtr(success),
		})
		return out

	case "done", "result", "completed", "turn_done", "turn.completed":
		p.sawTurnDone = true
		if !p.emittedText {
			if finalText := getString(obj, "result", "text", "content", "output"); finalText != "" {
				out = append(out, protocol.AgentStreamEvent{
					Kind: protocol.AgentEventTextDelta,
					Text: finalText,
				})
			}
		}
		usage := getMap(obj, "usage")
		inTok := getInt(usage, "input_tokens")
		if inTok == 0 {
			inTok = getInt(usage, "prompt_tokens")
		}
		outTok := getInt(usage, "output_tokens")
		if outTok == 0 {
			outTok = getInt(usage, "completion_tokens")
		}
		out = append(out, protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: p.conversationID,
			Model:          getString(obj, "model"),
			DurationMs:     getInt64(obj, "duration_ms"),
			InputTokens:    inTok,
			OutputTokens:   outTok,
		})
		return out

	case "error", "failed", "turn.failed":
		msg := extractErrorMessage(obj)
		out = append(out, protocol.AgentStreamEvent{
			Kind:  protocol.AgentEventError,
			Error: msg,
		})
		if evType == "failed" || evType == "turn.failed" {
			p.sawTurnDone = true
			out = append(out, protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: p.conversationID,
				Error:          msg,
			})
		}
		return out
	}

	return append(out, p.parseGenericJSON(obj, rawLine)...)
}

func (p *StreamParser) parseGrok(obj map[string]any, rawLine string) []protocol.AgentStreamEvent {
	// Support `--output-format streaming-messages-json` (Anthropic/Claude stream-json wire format).
	evType := strings.ToLower(getString(obj, "type"))
	switch evType {
	case "system", "stream_event", "assistant", "user":
		return p.parseClaude(obj)
	case "result":
		if _, hasSubtype := obj["subtype"]; hasSubtype || obj["is_error"] != nil {
			return p.parseClaude(obj)
		}
	}

	sessionID := getString(obj, "session_id", "sessionId", "conversation_id")
	var discoveredNewID bool
	if sessionID != "" {
		_, discoveredNewID = p.captureConversationID(sessionID)
	}
	var out []protocol.AgentStreamEvent
	if discoveredNewID {
		out = append(out, protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventSessionInit,
			ConversationID: p.conversationID,
			Model:          getString(obj, "model"),
		})
	}

	// Unwrap nested ACP sessionUpdate envelope if present.
	update := getMap(obj, "update")
	if update == nil {
		update = obj
	}
	updKind := strings.ToLower(getString(update, "sessionUpdate", "session_update", "type", "event"))

	switch updKind {
	case "session_init", "session_created", "init":
		if !discoveredNewID && p.conversationID != "" {
			out = append(out, protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventSessionInit,
				ConversationID: p.conversationID,
				Model:          getString(update, "model"),
			})
		}
		return out

	case "agent_thought_chunk", "thought", "thinking", "thinking_delta", "reasoning":
		text := extractGrokChunkText(update)
		if text != "" {
			out = append(out, protocol.AgentStreamEvent{
				Kind: protocol.AgentEventThinkingDelta,
				Text: text,
			})
		}
		return out

	case "agent_message_chunk", "message_chunk", "text_delta", "text", "message":
		text := extractGrokChunkText(update)
		if text != "" {
			out = append(out, protocol.AgentStreamEvent{
				Kind: protocol.AgentEventTextDelta,
				Text: text,
			})
		}
		return out

	case "tool_call":
		id := getString(update, "toolCallId", "tool_call_id", "id")
		name := getString(update, "kind", "tool", "name")
		title := getString(update, "title")
		if name == "" {
			name = title
		}
		if name == "" {
			name = "tool"
		}
		summary := summarizeAny(firstNonNil(update["rawInput"], update["raw_input"], update["input"], update["arguments"]))
		if summary == "" && title != "" && title != name {
			summary = title
		}
		if id != "" {
			p.seenToolStart[id] = true
		}
		out = append(out, protocol.AgentStreamEvent{
			Kind:        protocol.AgentEventToolStart,
			ToolID:      id,
			ToolName:    name,
			ToolSummary: summary,
		})
		return out

	case "tool_call_update":
		id := getString(update, "toolCallId", "tool_call_id", "id")
		name := getString(update, "kind", "tool", "name")
		title := getString(update, "title")
		status := strings.ToLower(getString(update, "status"))
		summary := summarizeAny(firstNonNil(update["rawInput"], update["raw_input"], update["input"]))
		if summary == "" && title != "" && title != name {
			summary = title
		}
		output := extractGrokToolOutput(update)
		if status == "completed" || status == "done" || status == "success" || status == "failed" || status == "error" || status == "cancelled" {
			success := status == "completed" || status == "done" || status == "success"
			if id != "" && !p.seenToolStart[id] {
				p.seenToolStart[id] = true
				out = append(out, protocol.AgentStreamEvent{
					Kind:        protocol.AgentEventToolStart,
					ToolID:      id,
					ToolName:    nonEmptyStr(name, "tool"),
					ToolSummary: summary,
				})
			}
			out = append(out, protocol.AgentStreamEvent{
				Kind:        protocol.AgentEventToolEnd,
				ToolID:      id,
				ToolName:    name,
				ToolSummary: summary,
				ToolOutput:  output,
				ToolSuccess: boolPtr(success),
			})
			return out
		}
		if output != "" || summary != "" {
			out = append(out, protocol.AgentStreamEvent{
				Kind:        protocol.AgentEventToolUpdate,
				ToolID:      id,
				ToolName:    name,
				ToolSummary: summary,
				ToolOutput:  output,
			})
		}
		return out

	case "turn_complete", "done", "completed", "result":
		p.sawTurnDone = true
		if !p.emittedText {
			if finalText := extractGrokChunkText(update); finalText != "" {
				out = append(out, protocol.AgentStreamEvent{
					Kind: protocol.AgentEventTextDelta,
					Text: finalText,
				})
			}
		}
		usage := getMap(update, "usage")
		inTok := getInt(usage, "input_tokens")
		if inTok == 0 {
			inTok = getInt(usage, "prompt_tokens")
		}
		outTok := getInt(usage, "output_tokens")
		if outTok == 0 {
			outTok = getInt(usage, "completion_tokens")
		}
		out = append(out, protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: p.conversationID,
			Model:          getString(update, "model"),
			DurationMs:     getInt64(update, "duration_ms"),
			InputTokens:    inTok,
			OutputTokens:   outTok,
		})
		return out

	case "error", "failed":
		msg := extractErrorMessage(update)
		out = append(out, protocol.AgentStreamEvent{
			Kind:  protocol.AgentEventError,
			Error: msg,
		})
		return out
	}

	return append(out, p.parseGenericJSON(obj, rawLine)...)
}

func extractGrokChunkText(obj map[string]any) string {
	if s := getString(obj, "text", "delta", "thought", "thinking"); s != "" {
		return s
	}
	if content := obj["content"]; content != nil {
		if m, ok := content.(map[string]any); ok {
			if s := getString(m, "text", "delta"); s != "" {
				return s
			}
		}
		if s := extractContentText(content); s != "" {
			return s
		}
	}
	return getString(obj, "result")
}

func extractGrokToolOutput(obj map[string]any) string {
	for _, key := range []string{"rawOutput", "raw_output", "output", "content", "result"} {
		v, ok := obj[key]
		if !ok || v == nil {
			continue
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
		if s := extractContentText(v); strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func nonEmptyStr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
