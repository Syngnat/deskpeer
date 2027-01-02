package agentcli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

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
	sqlRes := loadCodexSQLiteTranscript(home, policy, convID)
	if isZstdPath(filePath) && len(sqlRes.messages) > 0 {
		// Avoid decompressing archived .jsonl.zst only when SQLite already holds
		// data at least as recent as the compressed rollout file's mtime.
		zstMod := safeFileModTime(filePath)
		if zstMod.IsZero() || zstMod.Unix() <= sqlRes.latestTS {
			return sqlRes
		}
	}

	rolloutRes := loadCodexRolloutTranscript(filePath)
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
	if isZstdPath(filePath) {
		data, fileTruncated, err := readBoundedTailWithFlag(filePath, maxTranscriptTailBytes)
		if err != nil || len(data) == 0 {
			return rawTranscriptLoad{}
		}
		p := newCodexRolloutParser()
		scanLinesSkippingOversized(data, maxTranscriptScanLineBytes, p.feedLine)
		return p.finalize(fileTruncated, safeFileModTime(filePath), 0)
	}
	return loadJSONLTranscriptIncremental(KindCodex, filepath.Base(filePath), filePath, func() jsonlIncrementalParser {
		return newCodexRolloutParser()
	})
}

type codexRolloutParser struct {
	ring                 boundedTranscriptMsgRing
	fallbackRing         boundedTranscriptMsgRing
	curAssistant         *protocol.AgentHistoryMessage
	codexToolByCallID    map[string][]int
	openCalls            map[string]struct{}
	seenCompletedItemIDs map[string]bool
	turnOpen             bool
	sawNonTerminalEvent  bool
	latestTS             int64
}

func newCodexRolloutParser() *codexRolloutParser {
	return &codexRolloutParser{
		codexToolByCallID:    make(map[string][]int),
		openCalls:            make(map[string]struct{}),
		seenCompletedItemIDs: make(map[string]bool),
	}
}

func (p *codexRolloutParser) clone() jsonlIncrementalParser {
	cp := &codexRolloutParser{
		ring:                 p.ring.clone(),
		fallbackRing:         p.fallbackRing.clone(),
		curAssistant:         cloneHistoryMessagePtr(p.curAssistant),
		codexToolByCallID:    make(map[string][]int, len(p.codexToolByCallID)),
		openCalls:            make(map[string]struct{}, len(p.openCalls)),
		seenCompletedItemIDs: make(map[string]bool, len(p.seenCompletedItemIDs)),
		turnOpen:             p.turnOpen,
		sawNonTerminalEvent:  p.sawNonTerminalEvent,
		latestTS:             p.latestTS,
	}
	for k, list := range p.codexToolByCallID {
		cp.codexToolByCallID[k] = append([]int(nil), list...)
	}
	for k := range p.openCalls {
		cp.openCalls[k] = struct{}{}
	}
	for k, v := range p.seenCompletedItemIDs {
		cp.seenCompletedItemIDs[k] = v
	}
	return cp
}

func (p *codexRolloutParser) recordTool(callID string, item protocol.AgentHistoryToolItem) {
	if p.curAssistant == nil {
		p.curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
	}
	cid := strings.TrimSpace(callID)
	if strings.TrimSpace(item.ID) == "" && cid != "" {
		item.ID = cid
	}
	evicted := len(p.curAssistant.Tools) >= maxTranscriptToolsPerMsg
	idx := appendBoundedAssistantTool(p.curAssistant, item)
	if evicted {
		for k, list := range p.codexToolByCallID {
			next := list[:0]
			for _, oldIdx := range list {
				if oldIdx > 0 {
					next = append(next, oldIdx-1)
				}
			}
			if len(next) == 0 {
				delete(p.codexToolByCallID, k)
				delete(p.openCalls, k)
			} else {
				p.codexToolByCallID[k] = next
			}
		}
	}
	if cid != "" && idx >= 0 {
		p.codexToolByCallID[cid] = append(p.codexToolByCallID[cid], idx)
		if item.Status == "running" {
			p.openCalls[cid] = struct{}{}
		}
	}
}

func (p *codexRolloutParser) settleAllOpenCalls(status string) {
	if p.curAssistant != nil {
		for cid := range p.openCalls {
			for _, idx := range p.codexToolByCallID[cid] {
				if idx >= 0 && idx < len(p.curAssistant.Tools) && p.curAssistant.Tools[idx].Status == "running" {
					p.curAssistant.Tools[idx].Status = status
				}
			}
		}
		for i := range p.curAssistant.Tools {
			if p.curAssistant.Tools[i].Status == "running" {
				p.curAssistant.Tools[i].Status = status
			}
		}
	}
	clear(p.openCalls)
}

func (p *codexRolloutParser) completeCall(callID, rawOutput string, keepExistingOutput, forceErr bool) {
	cid := strings.TrimSpace(callID)
	if cid != "" {
		delete(p.openCalls, cid)
	}
	if p.curAssistant == nil || len(p.curAssistant.Tools) == 0 {
		return
	}
	trimmedRaw := strings.TrimSpace(rawOutput)
	isErr := forceErr || codexOutputIndicatesError(trimmedRaw)
	out := cleanHistoryToolOutput(unwrapCodexOutputDisplayText(trimmedRaw))
	indices := p.codexToolByCallID[cid]
	if len(indices) == 0 {
		if cid != "" {
			return
		}
		indices = []int{len(p.curAssistant.Tools) - 1}
	}
	for _, idx := range indices {
		if idx < 0 || idx >= len(p.curAssistant.Tools) {
			continue
		}
		if isErr {
			p.curAssistant.Tools[idx].Status = "error"
		} else if p.curAssistant.Tools[idx].Status == "running" || p.curAssistant.Tools[idx].Status == "" {
			p.curAssistant.Tools[idx].Status = "success"
		}
		if out != "" && (!keepExistingOutput || p.curAssistant.Tools[idx].Output == "" || isErr) {
			p.curAssistant.Tools[idx].Output = truncateUTF8Transcript(out, maxTranscriptToolOutBytes)
		}
	}
}

func (p *codexRolloutParser) flushAssistant() {
	clear(p.codexToolByCallID)
	clear(p.openCalls)
	if p.curAssistant == nil {
		return
	}
	p.curAssistant.Text = strings.TrimSpace(p.curAssistant.Text)
	p.curAssistant.Thinking = strings.TrimSpace(p.curAssistant.Thinking)
	finalizeAssistantHistoryBlocks(p.curAssistant)
	if p.curAssistant.Text != "" || p.curAssistant.Thinking != "" || len(p.curAssistant.Tools) > 0 {
		p.ring.append(*p.curAssistant)
	}
	p.curAssistant = nil
}

func (p *codexRolloutParser) ensureAssistant(ts int64) *protocol.AgentHistoryMessage {
	if p.curAssistant == nil {
		p.curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
	}
	if isPlausibleTranscriptUnixSec(ts) && ts > p.curAssistant.Timestamp {
		p.curAssistant.Timestamp = ts
	}
	return p.curAssistant
}

func (p *codexRolloutParser) feedLine(line []byte) {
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
			Arguments json.RawMessage `json:"arguments"`
			Input     json.RawMessage `json:"input"`
			Output    json.RawMessage `json:"output"`
			Result    json.RawMessage `json:"result"`
			Error     json.RawMessage `json:"error"`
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
	p.latestTS = advanceLatestTranscriptTS(p.latestTS, ts)
	evType := strings.ToLower(strings.TrimSpace(env.Type))
	plType := strings.ToLower(strings.TrimSpace(env.Payload.Type))

	if evType == "event_msg" {
		switch plType {
		case "task_started", "turn_started":
			p.turnOpen = true
			p.sawNonTerminalEvent = true
		case "task_complete", "turn_complete":
			p.turnOpen = false
			p.sawNonTerminalEvent = false
			p.settleAllOpenCalls("success")
		case "turn_aborted", "turn_failed", "task_aborted", "task_failed", "error", "cancelled", "canceled":
			p.turnOpen = false
			p.sawNonTerminalEvent = false
			p.settleAllOpenCalls("error")
		case "user_message":
			p.sawNonTerminalEvent = true
			if txt := filterCodexUserText(env.Payload.Message); txt != "" {
				p.fallbackRing.append(protocol.AgentHistoryMessage{Role: "user", Text: txt, Timestamp: ts})
			}
		case "agent_message":
			p.sawNonTerminalEvent = true
			if txt := strings.TrimSpace(env.Payload.Message); txt != "" {
				p.fallbackRing.append(protocol.AgentHistoryMessage{
					Role:      "assistant",
					Text:      txt,
					Timestamp: ts,
					Blocks:    []protocol.AgentHistoryBlock{{Kind: "text", Text: txt}},
				})
			}
		case "item_completed":
			p.sawNonTerminalEvent = true
			if env.Payload.Item != nil {
				applyCodexRolloutCompletedItem(env.Payload.Item, ts, p.seenCompletedItemIDs, p.codexToolByCallID, p.openCalls, p.ensureAssistant, p.recordTool)
			}
		}
		return
	}
	if evType != "response_item" {
		return
	}
	p.sawNonTerminalEvent = true

	switch plType {
	case "message":
		role := strings.ToLower(strings.TrimSpace(env.Payload.Role))
		switch role {
		case "user":
			txt := extractCodexMessageContent(env.Payload.Content, true)
			if txt == "" {
				return
			}
			p.flushAssistant()
			p.ring.append(protocol.AgentHistoryMessage{
				Role:      "user",
				Text:      txt,
				Timestamp: ts,
			})
		case "assistant":
			txt := extractCodexMessageContent(env.Payload.Content, false)
			if txt == "" {
				return
			}
			a := p.ensureAssistant(ts)
			appendAssistantText(a, txt, "\n\n")
		}
	case "function_call":
		name := strings.TrimSpace(env.Payload.Name)
		if name == "" {
			return
		}
		p.ensureAssistant(ts)
		cid := strings.TrimSpace(env.Payload.CallID)
		if cid == "" {
			cid = strings.TrimSpace(env.Payload.ID)
		}
		st := normalizeTranscriptToolStatus(env.Payload.Status, "running")
		if cid != "" && st != "running" {
			p.seenCompletedItemIDs[cid] = true
		}
		p.recordTool(cid, protocol.AgentHistoryToolItem{
			Name:    name,
			Summary: summarizeToolArgsRaw(env.Payload.Arguments),
			Status:  st,
		})
	case "function_call_output":
		outStr := extractRawToolOutputString(env.Payload.Output)
		hasErr := rawJSONHasNonNull(env.Payload.Error)
		if outStr == "" && hasErr {
			outStr = extractRawToolOutputString(env.Payload.Error)
		}
		p.completeCall(nonEmptyStr(env.Payload.CallID, env.Payload.ID), outStr, false, hasErr)
	case "custom_tool_call":
		name := strings.TrimSpace(env.Payload.Name)
		if name == "" {
			return
		}
		p.ensureAssistant(ts)
		cid := strings.TrimSpace(env.Payload.CallID)
		if cid == "" {
			cid = strings.TrimSpace(env.Payload.ID)
		}
		st := normalizeTranscriptToolStatus(env.Payload.Status, "running")
		if cid != "" && st != "running" {
			p.seenCompletedItemIDs[cid] = true
		}
		inputStr := extractRawToolOutputString(env.Payload.Input)
		if strings.EqualFold(name, "apply_patch") || strings.Contains(inputStr, "*** Begin Patch") {
			entries := extractApplyPatchEntries(inputStr)
			if len(entries) > 0 {
				for _, e := range entries {
					p.recordTool(cid, protocol.AgentHistoryToolItem{
						Name:    "file_change",
						Summary: truncateUTF8Transcript(e.path, maxTranscriptToolSumBytes),
						Output:  truncateUTF8Transcript(e.diff, maxTranscriptToolOutBytes),
						Status:  st,
					})
				}
				return
			}
		}
		sum := summarizeToolArgsRaw(env.Payload.Input)
		if sum == "" {
			sum = truncateUTF8Transcript(sanitizeHistoryTitle(inputStr), maxTranscriptToolSumBytes)
		}
		p.recordTool(cid, protocol.AgentHistoryToolItem{
			Name:    name,
			Summary: sum,
			Status:  st,
		})
	case "custom_tool_call_output":
		outStr := extractRawToolOutputString(env.Payload.Output)
		hasErr := rawJSONHasNonNull(env.Payload.Error)
		if outStr == "" && hasErr {
			outStr = extractRawToolOutputString(env.Payload.Error)
		}
		p.completeCall(nonEmptyStr(env.Payload.CallID, env.Payload.ID), outStr, true, hasErr)
	case "local_shell_call":
		p.ensureAssistant(ts)
		cid := strings.TrimSpace(env.Payload.CallID)
		if cid == "" {
			cid = strings.TrimSpace(env.Payload.ID)
		}
		var cmdStr string
		if env.Payload.Action != nil {
			cmdStr = extractToolArgValueString(env.Payload.Action["command"])
			if cmdStr == "" {
				cmdStr = summarizeToolArgsMap(env.Payload.Action)
			}
		}
		st := normalizeTranscriptToolStatus(env.Payload.Status, "running")
		if cid != "" && st != "running" {
			p.seenCompletedItemIDs[cid] = true
		}
		p.recordTool(cid, protocol.AgentHistoryToolItem{
			Name:    "shell",
			Summary: truncateUTF8Transcript(cmdStr, maxTranscriptToolSumBytes),
			Status:  st,
		})
	case "local_shell_call_output":
		outStr := extractRawToolOutputString(env.Payload.Output)
		hasErr := rawJSONHasNonNull(env.Payload.Error)
		if outStr == "" && hasErr {
			outStr = extractRawToolOutputString(env.Payload.Error)
		}
		p.completeCall(nonEmptyStr(env.Payload.CallID, env.Payload.ID), outStr, false, hasErr)
	case "web_search_call":
		p.ensureAssistant(ts)
		q := strings.TrimSpace(env.Payload.Query)
		if q == "" && env.Payload.Action != nil {
			q = strings.TrimSpace(getString(env.Payload.Action, "query", "url", "pattern"))
		}
		p.recordTool(env.Payload.CallID, protocol.AgentHistoryToolItem{
			Name:    "web_search",
			Summary: truncateUTF8Transcript(sanitizeHistoryTitle(q), maxTranscriptToolSumBytes),
			Status:  normalizeTranscriptToolStatus(env.Payload.Status, "success"),
		})
	case "mcp_tool_call", "dynamic_tool_call":
		p.ensureAssistant(ts)
		name := nonEmptyStr(strings.TrimSpace(env.Payload.Tool), strings.TrimSpace(env.Payload.Name))
		if name == "" {
			name = "mcp_tool"
		}
		cid := strings.TrimSpace(env.Payload.CallID)
		if cid == "" {
			cid = strings.TrimSpace(env.Payload.ID)
		}
		hasErr := rawJSONHasNonNull(env.Payload.Error)
		hasResult := rawJSONHasNonNull(env.Payload.Result) || rawJSONHasNonNull(env.Payload.Output)
		defaultSt := "running"
		if hasErr {
			defaultSt = "error"
		} else if hasResult {
			defaultSt = "success"
		}
		st := normalizeTranscriptToolStatus(env.Payload.Status, defaultSt)
		if hasErr && st != "running" {
			st = "error"
		}
		var outText string
		if hasErr {
			outText = cleanHistoryToolOutput(unwrapCodexOutputDisplayText(extractRawToolOutputString(env.Payload.Error)))
		}
		if outText == "" && rawJSONHasNonNull(env.Payload.Result) {
			outText = cleanHistoryToolOutput(unwrapCodexOutputDisplayText(extractRawToolOutputString(env.Payload.Result)))
		}
		if outText == "" && rawJSONHasNonNull(env.Payload.Output) {
			outText = cleanHistoryToolOutput(unwrapCodexOutputDisplayText(extractRawToolOutputString(env.Payload.Output)))
		}
		if cid != "" && st != "running" {
			p.seenCompletedItemIDs[cid] = true
		}
		p.recordTool(cid, protocol.AgentHistoryToolItem{
			Name:    name,
			Summary: summarizeToolArgsRaw(env.Payload.Arguments),
			Output:  truncateUTF8Transcript(outText, maxTranscriptToolOutBytes),
			Status:  st,
		})
	case "mcp_tool_call_output", "dynamic_tool_call_output":
		hasErr := rawJSONHasNonNull(env.Payload.Error)
		outStr := extractRawToolOutputString(env.Payload.Output)
		if outStr == "" && rawJSONHasNonNull(env.Payload.Result) {
			outStr = extractRawToolOutputString(env.Payload.Result)
		}
		if outStr == "" && hasErr {
			outStr = extractRawToolOutputString(env.Payload.Error)
		}
		p.completeCall(nonEmptyStr(env.Payload.CallID, env.Payload.ID), outStr, false, hasErr)
	case "reasoning", "magpie_reasoning":
		txt := extractCodexReasoningSummary(env.Payload.Summary)
		if txt == "" {
			txt = extractCodexReasoningSummary(env.Payload.Content)
		}
		if txt == "" {
			return
		}
		a := p.ensureAssistant(ts)
		appendAssistantThinking(a, txt, "\n\n")
	}
}

func (p *codexRolloutParser) finalize(fileTruncated bool, fileMtime time.Time, priorTotalFloor int) rawTranscriptLoad {
	hasOpenCalls := len(p.openCalls) > 0
	msgs := cloneHistoryMessageSlice(p.ring.msgs)
	dropped := p.ring.droppedPrefix
	if p.curAssistant != nil {
		cur := cloneSingleHistoryMessage(*p.curAssistant)
		cur.Text = strings.TrimSpace(cur.Text)
		cur.Thinking = strings.TrimSpace(cur.Thinking)
		finalizeAssistantHistoryBlocks(&cur)
		if cur.Text != "" || cur.Thinking != "" || len(cur.Tools) > 0 {
			msgs = append(msgs, cur)
		}
	}
	if len(msgs) == 0 && len(p.fallbackRing.msgs) > 0 {
		msgs = cloneHistoryMessageSlice(p.fallbackRing.msgs)
		dropped = p.fallbackRing.droppedPrefix
	}

	lastActivity := maxUnixTime(unixSecToTime(p.latestTS), fileMtime)
	active := false
	var activeUntil time.Time
	if p.turnOpen {
		if ok, dl := activeWindowDeadline(lastActivity, transcriptExplicitActiveMaxAge); ok {
			active = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	if hasOpenCalls {
		if ok, dl := activeWindowDeadline(lastActivity, transcriptOpenToolMaxAge); ok {
			active = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	if fileTruncated && p.sawNonTerminalEvent {
		if ok, dl := activeWindowDeadline(lastActivity, transcriptImplicitTurnMaxAge); ok {
			active = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	realCount := len(msgs)
	realTotal := max(priorTotalFloor, dropped+realCount)
	msgs, active = finalizeTranscriptActiveState(msgs, active)
	if !active {
		activeUntil = time.Time{}
	}
	totalMsgs := realTotal + max(0, len(msgs)-realCount)
	return rawTranscriptLoad{
		messages:          msgs,
		totalMessages:     totalMsgs,
		realTotalMessages: realTotal,
		fileTruncated:     fileTruncated || dropped > 0,
		inProgress:        active,
		latestTS:          max(p.latestTS, latestTranscriptTimestamp(msgs)),
		activeUntil:       activeUntil,
	}
}

func applyCodexRolloutCompletedItem(
	item map[string]any,
	ts int64,
	seenIDs map[string]bool,
	byCallID map[string][]int,
	openCalls map[string]struct{},
	ensureAssistant func(int64) *protocol.AgentHistoryMessage,
	recordTool func(string, protocol.AgentHistoryToolItem),
) {
	itemID := strings.TrimSpace(getString(item, "id", "call_id"))
	if itemID != "" {
		delete(openCalls, itemID)
		if seenIDs[itemID] {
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
	if st == "success" && item["error"] != nil && hasErrorField(map[string]any{"error": item["error"]}) {
		st = "error"
	}

	updateExisting := func(summary, output string) bool {
		if itemID == "" {
			return false
		}
		indices := byCallID[itemID]
		if len(indices) == 0 {
			return false
		}
		a := ensureAssistant(ts)
		for _, idx := range indices {
			if idx < 0 || idx >= len(a.Tools) {
				continue
			}
			a.Tools[idx].Status = st
			if summary != "" && a.Tools[idx].Summary == "" {
				a.Tools[idx].Summary = truncateUTF8Transcript(summary, maxTranscriptToolSumBytes)
			}
			if output != "" && (a.Tools[idx].Output == "" || st == "error") {
				a.Tools[idx].Output = truncateUTF8Transcript(output, maxTranscriptToolOutBytes)
			}
		}
		return true
	}

	switch kind {
	case "commandexecution", "command_execution":
		cmd := strings.TrimSpace(extractToolArgValueString(item["command"]))
		out := cleanHistoryToolOutput(unwrapCodexOutputDisplayText(getString(item, "aggregated_output", "aggregatedOutput", "output")))
		if st == "success" && codexOutputIndicatesError(out) {
			st = "error"
		}
		if updateExisting(sanitizeHistoryTitle(cmd), out) {
			return
		}
		if cmd == "" {
			return
		}
		ensureAssistant(ts)
		recordTool(itemID, protocol.AgentHistoryToolItem{
			Name:    "shell",
			Summary: truncateUTF8Transcript(sanitizeHistoryTitle(cmd), maxTranscriptToolSumBytes),
			Output:  truncateUTF8Transcript(out, maxTranscriptToolOutBytes),
			Status:  st,
		})
	case "filechange", "file_change":
		rawChanges := getSlice(item, "changes")
		if updateExisting("", "") {
			return
		}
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
	case "mcptoolcall", "mcp_tool_call", "dynamictoolcall", "dynamic_tool_call":
		name := nonEmptyStr(strings.TrimSpace(getString(item, "tool", "name")), "mcp_tool")
		out := cleanHistoryToolOutput(extractContentText(firstNonNil(item["result"], item["error"], item["output"])))
		var sum string
		if rawArgs, err := json.Marshal(item["arguments"]); err == nil {
			sum = summarizeToolArgsRaw(rawArgs)
		}
		if updateExisting(sum, out) {
			return
		}
		ensureAssistant(ts)
		recordTool(itemID, protocol.AgentHistoryToolItem{
			Name:    name,
			Summary: sum,
			Output:  truncateUTF8Transcript(out, maxTranscriptToolOutBytes),
			Status:  st,
		})
	case "websearch", "web_search":
		q := strings.TrimSpace(getString(item, "query"))
		if updateExisting(sanitizeHistoryTitle(q), "") {
			return
		}
		ensureAssistant(ts)
		recordTool(itemID, protocol.AgentHistoryToolItem{
			Name:    "web_search",
			Summary: truncateUTF8Transcript(sanitizeHistoryTitle(q), maxTranscriptToolSumBytes),
			Status:  st,
		})
	default:
		_ = updateExisting("", cleanHistoryToolOutput(extractContentText(firstNonNil(item["output"], item["result"], item["error"]))))
	}
}
