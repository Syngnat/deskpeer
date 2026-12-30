package agentcli

import (
	"strings"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
)

func (p *StreamParser) parseCodex(obj map[string]any) []protocol.AgentStreamEvent {
	evType := strings.ToLower(getString(obj, "type"))
	switch evType {
	case "thread.started":
		threadID := getString(obj, "thread_id", "session_id", "conversation_id")
		p.captureConversationID(threadID)
		return []protocol.AgentStreamEvent{{
			Kind:           protocol.AgentEventSessionInit,
			ConversationID: p.conversationID,
			Model:          getString(obj, "model"),
		}}

	case "turn.started":
		return []protocol.AgentStreamEvent{{
			Kind:   protocol.AgentEventStatus,
			Status: "running",
		}}

	case "item.started":
		item := getMap(obj, "item")
		if item == nil {
			return nil
		}
		return p.parseCodexItem(item, "started")

	case "item.updated", "item.delta":
		item := getMap(obj, "item")
		if item != nil {
			return p.parseCodexItem(item, "updated")
		}
		if delta := getString(obj, "delta", "text"); delta != "" {
			return []protocol.AgentStreamEvent{{
				Kind: protocol.AgentEventTextDelta,
				Text: delta,
			}}
		}
		return nil

	case "item.completed":
		item := getMap(obj, "item")
		if item == nil {
			return nil
		}
		return p.parseCodexItem(item, "completed")

	case "turn.completed":
		p.sawTurnDone = true
		usage := getMap(obj, "usage")
		return []protocol.AgentStreamEvent{{
			Kind:           protocol.AgentEventTurnDone,
			ConversationID: p.conversationID,
			DurationMs:     getInt64(obj, "duration_ms"),
			InputTokens:    getInt(usage, "input_tokens"),
			OutputTokens:   getInt(usage, "output_tokens"),
		}}

	case "turn.failed", "error":
		msg := extractErrorMessage(obj)
		events := []protocol.AgentStreamEvent{{
			Kind:  protocol.AgentEventError,
			Error: msg,
		}}
		if evType == "turn.failed" {
			p.sawTurnDone = true
			events = append(events, protocol.AgentStreamEvent{
				Kind:           protocol.AgentEventTurnDone,
				ConversationID: p.conversationID,
				Error:          msg,
			})
		}
		return events
	}
	return nil
}

func (p *StreamParser) parseCodexItem(item map[string]any, phase string) []protocol.AgentStreamEvent {
	itemType := strings.ToLower(getString(item, "type"))
	id := getString(item, "id")
	switch itemType {
	case "agent_message", "assistant_message", "message":
		text := getString(item, "text", "content")
		if text == "" {
			text = extractContentText(item["content"])
		}
		delta := p.codexDelta(id, text)
		if delta == "" {
			return nil
		}
		return []protocol.AgentStreamEvent{{
			Kind: protocol.AgentEventTextDelta,
			Text: delta,
		}}

	case "reasoning", "thinking":
		text := getString(item, "text", "summary")
		if text == "" {
			text = joinReasoningParts(item["summary"])
		}
		if text == "" {
			text = joinReasoningParts(item["content"])
		}
		delta := p.codexDelta(id, text)
		if delta == "" {
			if phase == "started" {
				return []protocol.AgentStreamEvent{{
					Kind:   protocol.AgentEventStatus,
					Status: "Thinking…",
				}}
			}
			return nil
		}
		prefix := ""
		if p.codexHasThinking && (id == "" || (p.codexLastReasoningID != "" && id != p.codexLastReasoningID)) {
			prefix = "\n\n"
		}
		p.codexHasThinking = true
		if id != "" {
			p.codexLastReasoningID = id
		}
		return []protocol.AgentStreamEvent{{
			Kind: protocol.AgentEventThinkingDelta,
			Text: prefix + delta,
		}}

	case "plan":
		text := strings.TrimSpace(getString(item, "text"))
		delta := p.codexDelta(id+":plan", text)
		if delta == "" {
			if phase == "started" {
				return []protocol.AgentStreamEvent{{
					Kind:   protocol.AgentEventStatus,
					Status: "Planning…",
				}}
			}
			return nil
		}
		prefix := ""
		if p.codexHasThinking && (id == "" || (p.codexLastReasoningID != "" && id != p.codexLastReasoningID)) {
			prefix = "\n\n"
		}
		p.codexHasThinking = true
		if id != "" {
			p.codexLastReasoningID = id
		}
		return []protocol.AgentStreamEvent{{
			Kind: protocol.AgentEventThinkingDelta,
			Text: prefix + delta,
		}}

	case "command_execution", "commandexecution", "mcp_tool_call", "mcptoolcall",
		"file_change", "filechange", "web_search", "websearch",
		"collab_agent_tool_call", "collabagenttoolcall",
		"image_view", "imageview",
		"context_compaction", "contextcompaction",
		"function_call", "custom_tool_call", "tool_call":
		toolName, summary := formatCodexToolNameAndSummary(item, itemType)
		output := getString(item, "aggregated_output", "aggregatedOutput", "output")
		if output == "" {
			output = extractContentText(firstNonNil(item["result"], item["output"]))
		}
		switch phase {
		case "started":
			if id != "" {
				p.seenToolStart[id] = true
			}
			return []protocol.AgentStreamEvent{{
				Kind:        protocol.AgentEventToolStart,
				ToolID:      id,
				ToolName:    toolName,
				ToolSummary: summary,
			}}
		case "updated":
			deltaOut := output
			if id != "" && output != "" {
				deltaOut = p.codexDelta(id+":tool_out", output)
				if deltaOut == "" {
					return nil
				}
			}
			if deltaOut == "" && summary == "" {
				return nil
			}
			return []protocol.AgentStreamEvent{{
				Kind:        protocol.AgentEventToolUpdate,
				ToolID:      id,
				ToolName:    toolName,
				ToolSummary: summary,
				ToolOutput:  deltaOut,
			}}
		case "completed":
			deltaOut := output
			if id != "" && output != "" {
				deltaOut = p.codexDelta(id+":tool_out", output)
			}
			status := strings.ToLower(getString(item, "status"))
			hasErr := hasErrorField(item)
			success := status != "failed" && status != "error" && status != "declined" && status != "cancelled" && status != "canceled" && !hasErr
			if code, ok := getOptionalInt(item, "exit_code"); ok {
				success = success && code == 0
			}
			if deltaOut == "" && hasErr {
				deltaOut = extractContentText(item["error"])
			}
			var out []protocol.AgentStreamEvent
			if id == "" || !p.seenToolStart[id] {
				if id != "" {
					p.seenToolStart[id] = true
				}
				out = append(out, protocol.AgentStreamEvent{
					Kind:        protocol.AgentEventToolStart,
					ToolID:      id,
					ToolName:    toolName,
					ToolSummary: summary,
				})
			}
			out = append(out, protocol.AgentStreamEvent{
				Kind:        protocol.AgentEventToolEnd,
				ToolID:      id,
				ToolName:    toolName,
				ToolSummary: summary,
				ToolOutput:  deltaOut,
				ToolSuccess: boolPtr(success),
			})
			return out
		}

	case "error":
		msg := strings.TrimSpace(extractErrorMessage(item))
		if msg == "" || isBenignCodexWarningItem(msg) {
			return nil
		}
		// Codex emits non-fatal notices (e.g. missing optional attachment or
		// feature warnings) as item.completed {type:"error"} while continuing
		// the turn. Surface them as transient status rather than fatal
		// AgentEventError so clients do not abort/discard the live stream.
		p.lastNotice = msg
		return []protocol.AgentStreamEvent{{
			Kind:   protocol.AgentEventStatus,
			Status: msg,
		}}
	}
	return nil
}

func isBenignCodexWarningItem(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "under-development features enabled") ||
		strings.Contains(lower, "suppress_unstable_features_warning") ||
		strings.Contains(lower, "unrecognized configuration settings")
}

func (p *StreamParser) codexDelta(id, full string) string {
	if full == "" {
		return ""
	}
	if id == "" {
		return full
	}
	prev := p.codexStreamedLen[id]
	if len(full) <= prev {
		return ""
	}
	for prev < len(full) && !utf8.RuneStart(full[prev]) {
		prev++
	}
	p.codexStreamedLen[id] = len(full)
	if prev >= len(full) {
		return ""
	}
	return full[prev:]
}
