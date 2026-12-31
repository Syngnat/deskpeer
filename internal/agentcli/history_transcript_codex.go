package agentcli

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

func loadCodexTranscript(home string, policy Policy, convID string) rawTranscriptLoad {
	sessionsDir := filepath.Join(home, ".codex", "sessions")
	filePath := findCodexSessionFile(sessionsDir, policy, convID)
	if filePath == "" {
		filePath = findCodexSessionFile(filepath.Join(home, ".codex", "archived_sessions"), policy, convID)
	}
	if filePath == "" {
		return loadCodexSQLiteTranscript(home, policy, convID)
	}
	if isZstdPath(filePath) {
		if sqlRes := loadCodexSQLiteTranscript(home, policy, convID); len(sqlRes.messages) > 0 {
			return sqlRes
		}
	}

	rolloutRes := loadCodexRolloutTranscript(filePath)
	sqlRes := loadCodexSQLiteTranscript(home, policy, convID)
	if len(rolloutRes.messages) == 0 {
		return sqlRes
	}
	if len(sqlRes.messages) == 0 {
		return rolloutRes
	}
	// Prefer whichever store has newer progress (Codex Desktop App in paginated
	// mode writes live updates and completions into thread_history_<N>.sqlite
	// even when a legacy rollout file exists, and vice versa for Codex CLI).
	if sqlRes.latestTS > rolloutRes.latestTS {
		return sqlRes
	}
	if sqlRes.latestTS == rolloutRes.latestTS {
		if sqlRes.inProgress && !rolloutRes.inProgress {
			return sqlRes
		}
		if len(sqlRes.messages) > len(rolloutRes.messages) ||
			countTranscriptTools(sqlRes.messages) > countTranscriptTools(rolloutRes.messages) {
			return sqlRes
		}
	}
	return rolloutRes
}

func countTranscriptTools(msgs []protocol.AgentHistoryMessage) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Tools)
	}
	return n
}

func loadCodexRolloutTranscript(filePath string) rawTranscriptLoad {
	data, fileTruncated, err := readBoundedTailWithFlag(filePath, maxTranscriptTailBytes)
	if err != nil || len(data) == 0 {
		return rawTranscriptLoad{}
	}

	var msgs []protocol.AgentHistoryMessage
	var fallbackMsgs []protocol.AgentHistoryMessage
	var curAssistant *protocol.AgentHistoryMessage
	codexToolByCallID := make(map[string][]int)
	openCalls := make(map[string]struct{})
	seenCompletedItemIDs := make(map[string]bool)

	var turnOpen bool
	var latestTS int64

	recordTool := func(callID string, item protocol.AgentHistoryToolItem) {
		if curAssistant == nil {
			curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
		}
		evicted := len(curAssistant.Tools) >= maxTranscriptToolsPerMsg
		idx := appendBoundedAssistantTool(curAssistant, item)
		if evicted {
			for k, list := range codexToolByCallID {
				next := list[:0]
				for _, oldIdx := range list {
					if oldIdx > 0 {
						next = append(next, oldIdx-1)
					}
				}
				if len(next) == 0 {
					delete(codexToolByCallID, k)
				} else {
					codexToolByCallID[k] = next
				}
			}
		}
		cid := strings.TrimSpace(callID)
		if cid != "" && idx >= 0 {
			codexToolByCallID[cid] = append(codexToolByCallID[cid], idx)
			if item.Status == "running" {
				openCalls[cid] = struct{}{}
			}
		}
	}

	completeCall := func(callID, rawOutput string, keepExistingOutput bool) {
		cid := strings.TrimSpace(callID)
		if cid != "" {
			delete(openCalls, cid)
		}
		if curAssistant == nil || len(curAssistant.Tools) == 0 {
			return
		}
		out := cleanHistoryToolOutput(rawOutput)
		isErr := codexOutputIndicatesError(out)
		indices := codexToolByCallID[cid]
		if len(indices) == 0 {
			if cid != "" {
				return
			}
			indices = []int{len(curAssistant.Tools) - 1}
		}
		for _, idx := range indices {
			if idx < 0 || idx >= len(curAssistant.Tools) {
				continue
			}
			if isErr {
				curAssistant.Tools[idx].Status = "error"
			} else if curAssistant.Tools[idx].Status == "running" || curAssistant.Tools[idx].Status == "" {
				curAssistant.Tools[idx].Status = "success"
			}
			if out != "" && (!keepExistingOutput || curAssistant.Tools[idx].Output == "" || isErr) {
				curAssistant.Tools[idx].Output = truncateUTF8Transcript(out, maxTranscriptToolOutBytes)
			}
		}
	}

	flushAssistant := func() {
		clear(codexToolByCallID)
		clear(openCalls)
		if curAssistant == nil {
			return
		}
		curAssistant.Text = strings.TrimSpace(curAssistant.Text)
		curAssistant.Thinking = strings.TrimSpace(curAssistant.Thinking)
		if curAssistant.Text != "" || curAssistant.Thinking != "" || len(curAssistant.Tools) > 0 {
			msgs = append(msgs, *curAssistant)
		}
		curAssistant = nil
	}

	ensureAssistant := func(ts int64) *protocol.AgentHistoryMessage {
		if curAssistant == nil {
			curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
		}
		if ts > curAssistant.Timestamp {
			curAssistant.Timestamp = ts
		}
		return curAssistant
	}

	scanLinesSkippingOversized(data, maxTranscriptScanLineBytes, func(line []byte) {
		if len(line) == 0 || line[0] != '{' {
			return
		}
		var env struct {
			Type      string          `json:"type"`
			Timestamp json.RawMessage `json:"timestamp"`
			Payload   struct {
				Type      string          `json:"type"`
				Role      string          `json:"role"`
				ID        string          `json:"id"`
				CallID    string          `json:"call_id"`
				Name      string          `json:"name"`
				Tool      string          `json:"tool"`
				Status    string          `json:"status"`
				Arguments string          `json:"arguments"`
				Input     string          `json:"input"`
				Output    string          `json:"output"`
				Query     string          `json:"query"`
				Message   string          `json:"message"`
				Content   json.RawMessage `json:"content"`
				Summary   json.RawMessage `json:"summary"`
				Action    map[string]any  `json:"action"`
				Item      map[string]any  `json:"item"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(line, &env); err != nil {
			return
		}
		ts := parseFlexibleTimestamp(env.Timestamp)
		if ts > latestTS {
			latestTS = ts
		}
		evType := strings.ToLower(strings.TrimSpace(env.Type))
		plType := strings.ToLower(strings.TrimSpace(env.Payload.Type))

		if evType == "event_msg" {
			switch plType {
			case "task_started", "turn_started":
				turnOpen = true
			case "task_complete", "turn_complete", "turn_aborted", "turn_failed":
				turnOpen = false
				clear(openCalls)
			case "user_message":
				if txt := filterCodexUserText(env.Payload.Message); txt != "" {
					fallbackMsgs = append(fallbackMsgs, protocol.AgentHistoryMessage{Role: "user", Text: txt, Timestamp: ts})
				}
			case "agent_message":
				if txt := strings.TrimSpace(env.Payload.Message); txt != "" {
					fallbackMsgs = append(fallbackMsgs, protocol.AgentHistoryMessage{Role: "assistant", Text: txt, Timestamp: ts})
				}
			case "item_completed":
				if env.Payload.Item != nil {
					applyCodexRolloutCompletedItem(env.Payload.Item, ts, seenCompletedItemIDs, codexToolByCallID, ensureAssistant, recordTool)
				}
			}
			return
		}
		if evType != "response_item" {
			return
		}

		switch plType {
		case "message":
			role := strings.ToLower(strings.TrimSpace(env.Payload.Role))
			switch role {
			case "user":
				txt := extractCodexMessageContent(env.Payload.Content, true)
				if txt == "" {
					return
				}
				flushAssistant()
				msgs = append(msgs, protocol.AgentHistoryMessage{
					Role:      "user",
					Text:      txt,
					Timestamp: ts,
				})
			case "assistant":
				txt := extractCodexMessageContent(env.Payload.Content, false)
				if txt == "" {
					return
				}
				a := ensureAssistant(ts)
				a.Text = appendTranscriptSection(a.Text, txt, "\n\n", maxTranscriptMsgTextBytes*2)
			}
		case "function_call":
			name := strings.TrimSpace(env.Payload.Name)
			if name == "" {
				return
			}
			ensureAssistant(ts)
			cid := strings.TrimSpace(env.Payload.CallID)
			if cid == "" {
				cid = strings.TrimSpace(env.Payload.ID)
			}
			if cid != "" {
				seenCompletedItemIDs[cid] = true
			}
			st := normalizeTranscriptToolStatus(env.Payload.Status, "running")
			recordTool(cid, protocol.AgentHistoryToolItem{
				Name:    name,
				Summary: summarizeToolArgsJSON(env.Payload.Arguments),
				Status:  st,
			})
		case "function_call_output":
			completeCall(env.Payload.CallID, env.Payload.Output, false)
		case "custom_tool_call":
			name := strings.TrimSpace(env.Payload.Name)
			if name == "" {
				return
			}
			ensureAssistant(ts)
			cid := strings.TrimSpace(env.Payload.CallID)
			if cid == "" {
				cid = strings.TrimSpace(env.Payload.ID)
			}
			if cid != "" {
				seenCompletedItemIDs[cid] = true
			}
			st := normalizeTranscriptToolStatus(env.Payload.Status, "running")
			if strings.EqualFold(name, "apply_patch") || strings.Contains(env.Payload.Input, "*** Begin Patch") {
				entries := extractApplyPatchEntries(env.Payload.Input)
				if len(entries) > 0 {
					for _, e := range entries {
						recordTool(cid, protocol.AgentHistoryToolItem{
							Name:    "file_change",
							Summary: truncateUTF8Transcript(e.path, maxTranscriptToolSumBytes),
							Output:  truncateUTF8Transcript(e.diff, maxTranscriptToolOutBytes),
							Status:  st,
						})
					}
					return
				}
			}
			sum := summarizeToolArgsJSON(env.Payload.Input)
			if sum == "" {
				sum = truncateUTF8Transcript(sanitizeHistoryTitle(env.Payload.Input), maxTranscriptToolSumBytes)
			}
			recordTool(cid, protocol.AgentHistoryToolItem{
				Name:    name,
				Summary: sum,
				Status:  st,
			})
		case "custom_tool_call_output":
			completeCall(env.Payload.CallID, env.Payload.Output, true)
		case "local_shell_call":
			ensureAssistant(ts)
			cid := strings.TrimSpace(env.Payload.CallID)
			if cid == "" {
				cid = strings.TrimSpace(env.Payload.ID)
			}
			if cid != "" {
				seenCompletedItemIDs[cid] = true
			}
			var cmdStr string
			if env.Payload.Action != nil {
				cmdStr = extractToolArgValueString(env.Payload.Action["command"])
				if cmdStr == "" {
					cmdStr = summarizeToolArgsMap(env.Payload.Action)
				}
			}
			st := normalizeTranscriptToolStatus(env.Payload.Status, "running")
			recordTool(cid, protocol.AgentHistoryToolItem{
				Name:    "shell",
				Summary: truncateUTF8Transcript(cmdStr, maxTranscriptToolSumBytes),
				Status:  st,
			})
		case "local_shell_call_output":
			completeCall(env.Payload.CallID, env.Payload.Output, false)
		case "web_search_call":
			ensureAssistant(ts)
			q := strings.TrimSpace(env.Payload.Query)
			if q == "" && env.Payload.Action != nil {
				q = strings.TrimSpace(getString(env.Payload.Action, "query", "url", "pattern"))
			}
			recordTool(env.Payload.CallID, protocol.AgentHistoryToolItem{
				Name:    "web_search",
				Summary: truncateUTF8Transcript(sanitizeHistoryTitle(q), maxTranscriptToolSumBytes),
				Status:  normalizeTranscriptToolStatus(env.Payload.Status, "success"),
			})
		case "mcp_tool_call":
			ensureAssistant(ts)
			name := nonEmptyStr(strings.TrimSpace(env.Payload.Tool), strings.TrimSpace(env.Payload.Name))
			if name == "" {
				name = "mcp_tool"
			}
			cid := strings.TrimSpace(env.Payload.CallID)
			if cid == "" {
				cid = strings.TrimSpace(env.Payload.ID)
			}
			if cid != "" {
				seenCompletedItemIDs[cid] = true
			}
			recordTool(cid, protocol.AgentHistoryToolItem{
				Name:    name,
				Summary: summarizeToolArgsJSON(env.Payload.Arguments),
				Status:  normalizeTranscriptToolStatus(env.Payload.Status, "running"),
			})
		case "reasoning", "magpie_reasoning":
			txt := extractCodexReasoningSummary(env.Payload.Summary)
			if txt == "" {
				txt = extractCodexReasoningSummary(env.Payload.Content)
			}
			if txt == "" {
				return
			}
			a := ensureAssistant(ts)
			a.Thinking = appendTranscriptSection(a.Thinking, txt, "\n\n", maxTranscriptMsgThinkBytes)
		}
	})

	hasOpenCalls := len(openCalls) > 0
	flushAssistant()

	if len(msgs) == 0 && len(fallbackMsgs) > 0 {
		msgs = fallbackMsgs
	}

	lastActivity := maxUnixTime(unixSecToTime(latestTS), fileModTime(filePath))
	active := (turnOpen && isRecentForWindow(lastActivity, transcriptExplicitActiveMaxAge)) ||
		(hasOpenCalls && isRecentForWindow(lastActivity, transcriptOpenToolMaxAge))
	msgs, active = finalizeTranscriptActiveState(msgs, active)
	return rawTranscriptLoad{
		messages:      msgs,
		fileTruncated: fileTruncated,
		inProgress:    active,
		latestTS:      max(latestTS, latestTranscriptTimestamp(msgs)),
	}
}

func applyCodexRolloutCompletedItem(
	item map[string]any,
	ts int64,
	seenIDs map[string]bool,
	byCallID map[string][]int,
	ensureAssistant func(int64) *protocol.AgentHistoryMessage,
	recordTool func(string, protocol.AgentHistoryToolItem),
) {
	itemID := strings.TrimSpace(getString(item, "id", "call_id"))
	if itemID != "" {
		if seenIDs[itemID] {
			return
		}
		if _, exists := byCallID[itemID]; exists {
			return
		}
		seenIDs[itemID] = true
	}
	kind := strings.ToLower(strings.TrimSpace(getString(item, "type")))
	st := normalizeTranscriptToolStatus(getString(item, "status"), "success")
	code, hasCode := getOptionalInt(item, "exit_code")
	if !hasCode {
		code, hasCode = getOptionalInt(item, "exitCode")
	}
	if hasCode && code != 0 && st == "success" {
		st = "error"
	}
	switch kind {
	case "commandexecution", "command_execution":
		cmd := strings.TrimSpace(getString(item, "command"))
		if cmd == "" {
			return
		}
		ensureAssistant(ts)
		out := cleanHistoryToolOutput(getString(item, "aggregated_output", "aggregatedOutput", "output"))
		recordTool(itemID, protocol.AgentHistoryToolItem{
			Name:    "shell",
			Summary: truncateUTF8Transcript(sanitizeHistoryTitle(cmd), maxTranscriptToolSumBytes),
			Output:  truncateUTF8Transcript(out, maxTranscriptToolOutBytes),
			Status:  st,
		})
	case "filechange", "file_change":
		rawChanges := getSlice(item, "changes")
		if len(rawChanges) == 0 {
			return
		}
		ensureAssistant(ts)
		limit := min(len(rawChanges), maxPatchToolEntriesPerCall)
		for i := 0; i < limit; i++ {
			cm, ok := rawChanges[i].(map[string]any)
			if !ok {
				continue
			}
			p := strings.TrimSpace(getString(cm, "path", "file_path", "filePath"))
			if p == "" {
				continue
			}
			recordTool(itemID, protocol.AgentHistoryToolItem{
				Name:    "file_change",
				Summary: truncateUTF8Transcript(p, maxTranscriptToolSumBytes),
				Output:  truncateUTF8Transcript(cleanHistoryToolOutput(getString(cm, "diff")), maxTranscriptToolOutBytes),
				Status:  st,
			})
		}
	case "mcptoolcall", "mcp_tool_call":
		name := nonEmptyStr(strings.TrimSpace(getString(item, "tool", "name")), "mcp_tool")
		ensureAssistant(ts)
		out := cleanHistoryToolOutput(extractContentText(firstNonNil(item["result"], item["error"])))
		recordTool(itemID, protocol.AgentHistoryToolItem{
			Name:    name,
			Summary: summarizeToolArgsMap(getMap(item, "arguments")),
			Output:  truncateUTF8Transcript(out, maxTranscriptToolOutBytes),
			Status:  st,
		})
	case "websearch", "web_search":
		ensureAssistant(ts)
		q := strings.TrimSpace(getString(item, "query"))
		recordTool(itemID, protocol.AgentHistoryToolItem{
			Name:    "web_search",
			Summary: truncateUTF8Transcript(sanitizeHistoryTitle(q), maxTranscriptToolSumBytes),
			Status:  st,
		})
	}
}
