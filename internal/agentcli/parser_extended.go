package agentcli

import (
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

// parseOpenCode normalizes `opencode run --format json` JSONL events:
// step_start, tool_use, text, reasoning, step_finish, error.
func (p *StreamParser) parseOpenCode(obj map[string]any, rawLine string) []protocol.AgentStreamEvent {
	var out []protocol.AgentStreamEvent
	if cid, changed := p.captureConversationID(
		getString(obj, "sessionID"),
		getString(obj, "session_id"),
		getString(getMap(obj, "part"), "sessionID"),
	); changed && cid != "" {
		out = append(out, protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventSessionInit,
			ConversationID: cid,
		})
	}

	evType := strings.ToLower(strings.TrimSpace(getString(obj, "type")))
	part := getMap(obj, "part")
	switch evType {
	case "text":
		txt := getString(part, "text")
		if txt == "" {
			txt = getString(obj, "text")
		}
		if txt != "" {
			out = append(out, protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: txt})
		}
	case "reasoning", "thinking":
		txt := getString(part, "text")
		if txt == "" {
			txt = getString(obj, "text")
		}
		if txt != "" {
			out = append(out, protocol.AgentStreamEvent{Kind: protocol.AgentEventThinkingDelta, Text: txt})
		}
	case "tool_use":
		toolID := firstNonEmptyStr(getString(part, "callID"), getString(part, "id"), getString(obj, "id"))
		toolName := firstNonEmptyStr(getString(part, "tool"), getString(part, "name"), "tool")
		state := getMap(part, "state")
		status := strings.ToLower(getString(state, "status"))
		summary := summarizeToolArgsMap(getMap(state, "input"))
		if status == "completed" || status == "error" {
			ok := status == "completed"
			output := firstNonEmptyStr(getString(state, "output"), getString(state, "error"))
			out = append(out, protocol.AgentStreamEvent{
				Kind:        protocol.AgentEventToolEnd,
				ToolID:      toolID,
				ToolName:    toolName,
				ToolSummary: summary,
				ToolOutput:  output,
				ToolSuccess: &ok,
			})
		} else {
			out = append(out, protocol.AgentStreamEvent{
				Kind:        protocol.AgentEventToolStart,
				ToolID:      toolID,
				ToolName:    toolName,
				ToolSummary: summary,
			})
		}
	case "step_finish", "result":
		tokens := getMap(part, "tokens")
		if tokens == nil {
			tokens = getMap(obj, "tokens")
		}
		inTok := getInt(tokens, "input")
		outTok := getInt(tokens, "output")
		reason := strings.ToLower(getString(part, "reason"))
		if reason == "" || reason == "stop" || reason == "end_turn" || evType == "result" {
			p.sawTurnDone = true
			out = append(out, protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: p.conversationID,
				InputTokens:    inTok,
				OutputTokens:   outTok,
				ExitCode:       0,
			})
		}
	case "error":
		msg := firstNonEmptyStr(getString(obj, "message"), getString(getMap(obj, "error"), "message"), getString(obj, "error"))
		if msg != "" {
			out = append(out, protocol.AgentStreamEvent{Kind: protocol.AgentEventError, Error: msg})
		}
	default:
		return append(out, p.parseGenericJSON(obj, rawLine)...)
	}
	return out
}

// parseExtendedStreamJSON handles stream-json / jsonl envelopes emitted by
// Cursor Agent, GitHub Copilot CLI, Kimi Code, Qwen Code, Goose, and Kiro.
func (p *StreamParser) parseExtendedStreamJSON(obj map[string]any, rawLine string) []protocol.AgentStreamEvent {
	var out []protocol.AgentStreamEvent
	if cid, changed := p.captureConversationID(
		getString(obj, "session_id"),
		getString(obj, "sessionId"),
		getString(obj, "conversation_id"),
		getString(obj, "thread_id"),
	); changed && cid != "" {
		out = append(out, protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventSessionInit,
			ConversationID: cid,
			Model:          getString(obj, "model"),
		})
	}

	evType := strings.ToLower(strings.TrimSpace(getString(obj, "type")))
	switch evType {
	case "system", "init", "session_init":
		return out
	case "assistant", "message", "stream_event", "content_block_delta", "content_block_start", "content_block_stop":
		// Reuse Claude's battle-tested stream-json message/delta extractor.
		return append(out, p.parseClaude(obj)...)
	case "tool_use", "tool_call", "tool_start":
		toolName := firstNonEmptyStr(getString(obj, "tool_name"), getString(obj, "name"), getString(obj, "tool"), "tool")
		toolID := firstNonEmptyStr(getString(obj, "tool_id"), getString(obj, "call_id"), getString(obj, "id"))
		summary := summarizeToolArgsMap(getMap(obj, "input"))
		if summary == "" {
			summary = summarizeToolArgsMap(getMap(obj, "arguments"))
		}
		out = append(out, protocol.AgentStreamEvent{
			Kind:        protocol.AgentEventToolStart,
			ToolID:      toolID,
			ToolName:    toolName,
			ToolSummary: summary,
		})
		return out
	case "tool_result", "tool_end":
		toolName := firstNonEmptyStr(getString(obj, "tool_name"), getString(obj, "name"), "tool")
		toolID := firstNonEmptyStr(getString(obj, "tool_id"), getString(obj, "call_id"), getString(obj, "id"))
		ok := !getBool(obj, "is_error") && strings.ToLower(getString(obj, "status")) != "error"
		output := firstNonEmptyStr(getString(obj, "output"), getString(obj, "content"), getString(obj, "result"))
		out = append(out, protocol.AgentStreamEvent{
			Kind:        protocol.AgentEventToolEnd,
			ToolID:      toolID,
			ToolName:    toolName,
			ToolOutput:  output,
			ToolSuccess: &ok,
		})
		return out
	case "result", "done", "turn_done":
		if txt := getString(obj, "result"); txt != "" && !p.emittedText {
			out = append(out, protocol.AgentStreamEvent{Kind: protocol.AgentEventTextDelta, Text: txt})
		}
		p.sawTurnDone = true
		usage := getMap(obj, "usage")
		out = append(out, protocol.AgentStreamEvent{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: p.conversationID,
			InputTokens:    getInt(usage, "input_tokens"),
			OutputTokens:   getInt(usage, "output_tokens"),
			ExitCode:       0,
		})
		return out
	case "error":
		msg := firstNonEmptyStr(getString(obj, "message"), getString(obj, "error"), getString(getMap(obj, "error"), "message"))
		if msg != "" {
			out = append(out, protocol.AgentStreamEvent{Kind: protocol.AgentEventError, Error: msg})
		}
		return out
	default:
		return append(out, p.parseGenericJSON(obj, rawLine)...)
	}
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
