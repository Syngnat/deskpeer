package agentcli

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	maxGrokProjectsScan = 48
	maxGrokSessionsScan = 80
	maxDSHSessionsScan  = 80
)

// scanGrokMetadata scans Grok Build's local session store under
// ~/.grok/sessions/<url-encoded-cwd>/<session-id>/ (summary.json + updates.jsonl).
func scanGrokMetadata(home string, res *nativeDiscoveryResult, wantWorkspaces, wantSessions bool) {
	sessionsRoot := filepath.Join(home, ".grok", "sessions")
	projEntries, err := os.ReadDir(sessionsRoot)
	if err != nil {
		return
	}
	type projCand struct {
		dir   string
		cwd   string
		mtime int64
	}
	var projs []projCand
	for _, pe := range projEntries {
		if !pe.IsDir() || pe.Type()&os.ModeSymlink != 0 {
			continue
		}
		cwd, ok := decodeGrokEncodedCwd(pe.Name())
		if !ok {
			continue
		}
		var mt int64
		if info, iErr := pe.Info(); iErr == nil {
			mt = info.ModTime().Unix()
		}
		projs = append(projs, projCand{
			dir:   filepath.Join(sessionsRoot, pe.Name()),
			cwd:   cwd,
			mtime: mt,
		})
	}
	sort.Slice(projs, func(i, j int) bool { return projs[i].mtime > projs[j].mtime })
	if len(projs) > maxGrokProjectsScan {
		projs = projs[:maxGrokProjectsScan]
	}

	scanned := 0
	for _, proj := range projs {
		if wantWorkspaces {
			res.addWorkspace(proj.cwd, KindGrok, "", proj.mtime)
		}
		sessEntries, err := os.ReadDir(proj.dir)
		if err != nil {
			continue
		}
		for _, se := range sessEntries {
			if scanned >= maxGrokSessionsScan {
				return
			}
			if !se.IsDir() || se.Type()&os.ModeSymlink != 0 {
				continue
			}
			sid := strings.TrimSpace(se.Name())
			if sid == "" || strings.HasPrefix(sid, ".") {
				continue
			}
			sessDir := filepath.Join(proj.dir, sid)
			ts := int64(0)
			if info, iErr := se.Info(); iErr == nil {
				ts = info.ModTime().Unix()
			}
			if updInfo, uErr := os.Stat(filepath.Join(sessDir, "updates.jsonl")); uErr == nil && updInfo.ModTime().Unix() > ts {
				ts = updInfo.ModTime().Unix()
			}
			title, sumTS := readGrokSummaryJSON(filepath.Join(sessDir, "summary.json"), sid)
			if sumTS > ts {
				ts = sumTS
			}
			if title != "" && wantSessions {
				res.setExplicitTitle(KindGrok, sid, title)
			}
			if wantWorkspaces {
				res.addWorkspace(proj.cwd, KindGrok, sid, ts)
			}
			if wantSessions {
				res.sessions = append(res.sessions, protocol.AgentHistoryItem{
					AgentID:        KindGrok,
					Cwd:            proj.cwd,
					ConversationID: sid,
					Title:          title,
					UpdatedAt:      ts,
					Source:         HistorySourceNative,
					Origin:         HistoryOriginCLI,
				})
			}
			scanned++
		}
	}
}

func decodeGrokEncodedCwd(encoded string) (string, bool) {
	raw := strings.TrimSpace(encoded)
	if raw == "" || strings.HasPrefix(raw, ".") {
		return "", false
	}
	unescaped, err := url.PathUnescape(raw)
	if err != nil {
		unescaped = raw
	}
	if strings.HasPrefix(strings.ToLower(unescaped), "file://") {
		return decodeWorkspaceURI(unescaped)
	}
	if len(unescaped) >= 3 && unescaped[0] == '/' && isASCIIAlpha(unescaped[1]) && unescaped[2] == ':' {
		unescaped = unescaped[1:]
	}
	if runtime.GOOS == "windows" && isWindowsDrivePath(unescaped) {
		unescaped = filepath.FromSlash(unescaped)
	}
	if !isAbsPathAnyOS(unescaped) {
		return "", false
	}
	return filepath.Clean(unescaped), true
}

func readGrokSummaryJSON(path, convID string) (string, int64) {
	raw, err := readBoundedHead(path, 32*1024)
	if err != nil || len(raw) == 0 {
		return "", 0
	}
	var doc struct {
		Title     string          `json:"title"`
		Summary   string          `json:"summary"`
		UpdatedAt json.RawMessage `json:"updated_at"`
		Updated   json.RawMessage `json:"updatedAt"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", 0
	}
	title := SanitizeConversationTitle(doc.Title, convID)
	if title == "" {
		title = SanitizeConversationTitle(doc.Summary, convID)
	}
	ts := parseFlexibleTimestamp(doc.UpdatedAt)
	if ts == 0 {
		ts = parseFlexibleTimestamp(doc.Updated)
	}
	return title, ts
}

func findGrokTranscriptPath(home string, policy Policy, convID string) string {
	sessionsRoot := filepath.Join(home, ".grok", "sessions")
	projEntries, err := os.ReadDir(sessionsRoot)
	if err != nil {
		return ""
	}
	for _, pe := range projEntries {
		if !pe.IsDir() || pe.Type()&os.ModeSymlink != 0 {
			continue
		}
		cwd, ok := decodeGrokEncodedCwd(pe.Name())
		if !ok {
			continue
		}
		cand := filepath.Join(sessionsRoot, pe.Name(), convID, "updates.jsonl")
		info, sErr := os.Lstat(cand)
		if sErr != nil || !info.Mode().IsRegular() {
			continue
		}
		if len(policy.AllowedRoots) > 0 {
			if _, vErr := ValidateWorkspaceDir(cwd, policy.AllowedRoots); vErr != nil {
				continue
			}
		}
		return cand
	}
	return ""
}

// loadGrokTranscript restores a Grok Build conversation from
// ~/.grok/sessions/<encoded-cwd>/<convID>/updates.jsonl.
func loadGrokTranscript(home string, policy Policy, convID string) rawTranscriptLoad {
	updatesPath := findGrokTranscriptPath(home, policy, convID)
	if updatesPath == "" {
		return rawTranscriptLoad{}
	}

	data, fileTruncated, err := readBoundedTailWithFlag(updatesPath, maxTranscriptTailBytes)
	if err != nil || len(data) == 0 {
		return rawTranscriptLoad{}
	}

	var msgs []protocol.AgentHistoryMessage
	var curAssistant *protocol.AgentHistoryMessage
	toolIdxByID := make(map[string]int)
	openToolIDs := make(map[string]struct{})
	var lastEventKind string
	flushAssistant := func() {
		clear(toolIdxByID)
		clear(openToolIDs)
		if curAssistant == nil {
			return
		}
		curAssistant.Text = strings.TrimSpace(curAssistant.Text)
		curAssistant.Thinking = strings.TrimSpace(curAssistant.Thinking)
		finalizeAssistantHistoryBlocks(curAssistant)
		if curAssistant.Text != "" || curAssistant.Thinking != "" || len(curAssistant.Tools) > 0 {
			msgs = append(msgs, *curAssistant)
		}
		curAssistant = nil
	}

	scanLinesSkippingOversized(data, maxTranscriptScanLineBytes, func(line []byte) {
		if len(line) == 0 || line[0] != '{' {
			return
		}
		var obj map[string]any
		if err := json.Unmarshal(line, &obj); err != nil || obj == nil {
			return
		}
		update := getMap(obj, "update")
		if update == nil {
			update = obj
		}
		kind := strings.ToLower(getString(update, "sessionUpdate", "session_update", "type", "event"))
		switch kind {
		case "user_message_chunk", "user_message", "user":
			txt := strings.TrimSpace(extractGrokChunkText(update))
			if txt == "" {
				return
			}
			flushAssistant()
			lastEventKind = "user"
			msgs = append(msgs, protocol.AgentHistoryMessage{Role: "user", Text: txt})
		case "agent_thought_chunk", "thought", "thinking":
			txt := extractGrokChunkText(update)
			if txt == "" {
				return
			}
			if curAssistant == nil {
				curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
			}
			lastEventKind = "thinking"
			appendAssistantThinking(curAssistant, txt, "")
		case "agent_message_chunk", "message_chunk", "assistant":
			txt := extractGrokChunkText(update)
			if txt == "" {
				return
			}
			if curAssistant == nil {
				curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
			}
			lastEventKind = "message"
			appendAssistantText(curAssistant, txt, "")
		case "tool_call":
			if curAssistant == nil {
				curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
			}
			id := strings.TrimSpace(getString(update, "toolCallId", "tool_call_id", "id"))
			name := nonEmptyStr(getString(update, "kind", "tool", "name"), nonEmptyStr(getString(update, "title"), "tool"))
			summary := summarizeAny(firstNonNil(update["rawInput"], update["raw_input"], update["input"], update["arguments"]))
			if summary == "" {
				summary = getString(update, "title")
			}
			st := normalizeTranscriptToolStatus(getString(update, "status"), "running")
			appendToolTrackedByIDAndOpen(curAssistant, toolIdxByID, openToolIDs, id, protocol.AgentHistoryToolItem{
				Name:    name,
				Summary: truncateUTF8Transcript(summary, maxTranscriptToolSumBytes),
				Status:  st,
			})
			lastEventKind = "tool_call"
		case "tool_call_update":
			if curAssistant == nil {
				return
			}
			id := strings.TrimSpace(getString(update, "toolCallId", "tool_call_id", "id"))
			status := strings.ToLower(getString(update, "status"))
			if isErrorToolStatus(status) || isTerminalToolStatus(status) {
				if id != "" {
					delete(openToolIDs, id)
				}
				lastEventKind = "tool_update"
			} else if isRunningToolStatus(status) {
				lastEventKind = "tool_running"
			}
			idx, ok := toolIdxByID[id]
			if !ok || idx < 0 || idx >= len(curAssistant.Tools) {
				return
			}
			if out := cleanHistoryToolOutput(extractGrokToolOutput(update)); out != "" {
				curAssistant.Tools[idx].Output = truncateUTF8Transcript(out, maxTranscriptToolOutBytes)
			}
			if isErrorToolStatus(status) {
				curAssistant.Tools[idx].Status = "error"
			} else if isTerminalToolStatus(status) {
				curAssistant.Tools[idx].Status = "success"
			} else if isRunningToolStatus(status) {
				curAssistant.Tools[idx].Status = "running"
			}
		case "error", "cancelled", "canceled", "turn_aborted", "turn_failed", "aborted", "failed":
			failOpenTranscriptTools(curAssistant, toolIdxByID, openToolIDs)
			lastEventKind = "done"
		case "turn_done", "done", "result", "stop", "turn_complete":
			if getBool(update, "is_error") || isErrorToolStatus(getString(update, "status")) {
				failOpenTranscriptTools(curAssistant, toolIdxByID, openToolIDs)
			} else {
				clear(openToolIDs)
			}
			lastEventKind = "done"
		}
	})

	hasOpenTools := len(openToolIDs) > 0
	if curAssistant != nil {
		curAssistant.Text = strings.TrimSpace(curAssistant.Text)
		curAssistant.Thinking = strings.TrimSpace(curAssistant.Thinking)
		finalizeAssistantHistoryBlocks(curAssistant)
		if curAssistant.Text != "" || curAssistant.Thinking != "" || len(curAssistant.Tools) > 0 {
			msgs = append(msgs, *curAssistant)
		}
		curAssistant = nil
	}

	mtime := safeFileModTime(updatesPath)
	inProgress := false
	var activeUntil time.Time
	if hasOpenTools {
		if ok, dl := activeWindowDeadline(mtime, transcriptOpenToolMaxAge); ok {
			inProgress = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	isImplicitGrokActive := lastEventKind == "user" || lastEventKind == "thinking" ||
		lastEventKind == "tool_call" || lastEventKind == "tool_running" || lastEventKind == "tool_update" ||
		(fileTruncated && lastEventKind != "" && lastEventKind != "done")
	if isImplicitGrokActive {
		if ok, dl := activeWindowDeadline(mtime, transcriptImplicitTurnMaxAge); ok {
			inProgress = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	msgs, inProgress = finalizeTranscriptActiveState(msgs, inProgress)
	if !inProgress {
		activeUntil = time.Time{}
	}
	var mtimeSec int64
	if !mtime.IsZero() {
		mtimeSec = mtime.Unix()
	}
	return rawTranscriptLoad{
		messages:      msgs,
		fileTruncated: fileTruncated,
		inProgress:    inProgress,
		latestTS:      max(mtimeSec, latestTranscriptTimestamp(msgs)),
		activeUntil:   activeUntil,
	}
}

// scanDeepSeekMetadata scans DeepSeek Harness's durable session store under
// $DSH_HOME/sessions/ (defaulting to ~/.dsh/sessions/).
func scanDeepSeekMetadata(home string, res *nativeDiscoveryResult, wantWorkspaces, wantSessions bool) {
	dshHome := deepSeekHomeDir(home)
	if dshHome == "" {
		return
	}
	sessDir := filepath.Join(dshHome, "sessions")
	entries, err := os.ReadDir(sessDir)
	if err != nil {
		return
	}
	type sessFile struct {
		path  string
		id    string
		mtime int64
	}
	var files []sessFile
	for _, de := range entries {
		if de.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		var target, sid string
		if de.IsDir() {
			sid = name
			for _, cand := range []string{"events.jsonl", "session.jsonl", "session.json", "meta.json"} {
				p := filepath.Join(sessDir, name, cand)
				if info, sErr := os.Lstat(p); sErr == nil && info.Mode().IsRegular() {
					target = p
					break
				}
			}
		} else if strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, ".json") {
			target = filepath.Join(sessDir, name)
			sid = strings.TrimSuffix(strings.TrimSuffix(name, ".jsonl"), ".json")
		}
		if target == "" || sid == "" {
			continue
		}
		info, sErr := os.Stat(target)
		if sErr != nil {
			continue
		}
		files = append(files, sessFile{path: target, id: sid, mtime: info.ModTime().Unix()})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mtime > files[j].mtime })
	if len(files) > maxDSHSessionsScan {
		files = files[:maxDSHSessionsScan]
	}

	for _, f := range files {
		cwd, title, ts := readDeepSeekSessionHeader(f.path, f.id)
		if ts <= 0 {
			ts = f.mtime
		}
		if cwd == "" {
			continue
		}
		if title != "" && wantSessions {
			res.setExplicitTitle(KindDeepSeek, f.id, title)
		}
		if wantWorkspaces {
			res.addWorkspace(cwd, KindDeepSeek, f.id, ts)
		}
		if wantSessions {
			res.sessions = append(res.sessions, protocol.AgentHistoryItem{
				AgentID:        KindDeepSeek,
				Cwd:            cwd,
				ConversationID: f.id,
				Title:          title,
				UpdatedAt:      ts,
				Source:         HistorySourceNative,
				Origin:         HistoryOriginCLI,
			})
		}
	}
}

func readDeepSeekSessionHeader(path, convID string) (cwd, title string, ts int64) {
	scanBoundedHeadLines(path, maxNativeSessionFileBytes, 16, func(line []byte) bool {
		if len(line) == 0 || line[0] != '{' {
			return true
		}
		var row struct {
			Cwd       string          `json:"cwd"`
			Workspace string          `json:"workspace"`
			Title     string          `json:"title"`
			Summary   string          `json:"summary"`
			Role      string          `json:"role"`
			Type      string          `json:"type"`
			Text      string          `json:"text"`
			Content   string          `json:"content"`
			UpdatedAt json.RawMessage `json:"updated_at"`
			Timestamp json.RawMessage `json:"timestamp"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			return true
		}
		if cwd == "" {
			cwd = strings.TrimSpace(nonEmptyStr(row.Cwd, row.Workspace))
			if cwd != "" {
				if runtime.GOOS == "windows" && isWindowsDrivePath(cwd) {
					cwd = filepath.FromSlash(cwd)
				}
				cwd = filepath.Clean(cwd)
			}
		}
		if title == "" {
			title = SanitizeConversationTitle(nonEmptyStr(row.Title, row.Summary), convID)
		}
		if title == "" && (strings.EqualFold(strings.TrimSpace(row.Role), "user") || strings.EqualFold(strings.TrimSpace(row.Type), "user_message")) {
			title = SanitizeConversationTitle(nonEmptyStr(row.Text, row.Content), convID)
		}
		if parsed := parseFlexibleTimestamp(row.UpdatedAt); parsed > ts {
			ts = parsed
		}
		if parsed := parseFlexibleTimestamp(row.Timestamp); parsed > ts {
			ts = parsed
		}
		return cwd == "" || title == ""
	})
	return cwd, title, ts
}

func findDeepSeekTranscriptPath(home string, policy Policy, convID string) string {
	dshHome := deepSeekHomeDir(home)
	if dshHome == "" {
		return ""
	}
	sessDir := filepath.Join(dshHome, "sessions")
	candidates := []string{
		filepath.Join(sessDir, convID, "events.jsonl"),
		filepath.Join(sessDir, convID, "session.jsonl"),
		filepath.Join(sessDir, convID+".jsonl"),
	}
	var target string
	for _, cand := range candidates {
		info, err := os.Lstat(cand)
		if err == nil && info.Mode().IsRegular() {
			target = cand
			break
		}
	}
	if target == "" {
		return ""
	}
	cwd, _, _ := readDeepSeekSessionHeader(target, convID)
	if len(policy.AllowedRoots) > 0 {
		if cwd == "" {
			return ""
		}
		if _, err := ValidateWorkspaceDir(cwd, policy.AllowedRoots); err != nil {
			return ""
		}
	}
	return target
}

func loadDeepSeekTranscript(home string, policy Policy, convID string) rawTranscriptLoad {
	target := findDeepSeekTranscriptPath(home, policy, convID)
	if target == "" {
		return rawTranscriptLoad{}
	}
	data, fileTruncated, err := readBoundedTailWithFlag(target, maxTranscriptTailBytes)
	if err != nil || len(data) == 0 {
		return rawTranscriptLoad{}
	}

	var msgs []protocol.AgentHistoryMessage
	var curAssistant *protocol.AgentHistoryMessage
	toolIdxByID := make(map[string]int)
	openToolIDs := make(map[string]struct{})
	var latestTS int64
	var lastEventKind string

	flushAssistant := func() {
		clear(toolIdxByID)
		clear(openToolIDs)
		if curAssistant == nil {
			return
		}
		curAssistant.Text = strings.TrimSpace(curAssistant.Text)
		curAssistant.Thinking = strings.TrimSpace(curAssistant.Thinking)
		finalizeAssistantHistoryBlocks(curAssistant)
		if curAssistant.Text != "" || curAssistant.Thinking != "" || len(curAssistant.Tools) > 0 {
			msgs = append(msgs, *curAssistant)
		}
		curAssistant = nil
	}
	ensureAssistant := func(ts int64) *protocol.AgentHistoryMessage {
		if curAssistant == nil {
			curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
		}
		if isPlausibleTranscriptUnixSec(ts) && ts > curAssistant.Timestamp {
			curAssistant.Timestamp = ts
		}
		return curAssistant
	}

	scanLinesSkippingOversized(data, maxTranscriptScanLineBytes, func(line []byte) {
		if len(line) == 0 || line[0] != '{' {
			return
		}
		var obj map[string]any
		if err := json.Unmarshal(line, &obj); err != nil || obj == nil {
			return
		}
		var ts int64
		if rawTS, err := json.Marshal(obj["timestamp"]); err == nil {
			ts = parseFlexibleTimestamp(rawTS)
			latestTS = advanceLatestTranscriptTS(latestTS, ts)
		}
		role := strings.ToLower(strings.TrimSpace(getString(obj, "role")))
		evType := strings.ToLower(strings.TrimSpace(getString(obj, "type", "event")))
		if role == "" {
			switch evType {
			case "user", "user_message":
				role = "user"
			case "assistant", "assistant_message":
				role = "assistant"
			case "tool", "tool_result", "tool_end":
				role = "tool"
			}
		}

		switch {
		case role == "user":
			txt := strings.TrimSpace(nonEmptyStr(getString(obj, "text"), getString(obj, "content")))
			if txt == "" {
				return
			}
			flushAssistant()
			lastEventKind = "user"
			msgs = append(msgs, protocol.AgentHistoryMessage{
				Role:      "user",
				Text:      txt,
				Timestamp: ts,
			})
		case evType == "tool_call" || evType == "tool_use" || evType == "tool_start" || evType == "command" || evType == "file_edit":
			a := ensureAssistant(ts)
			id := strings.TrimSpace(getString(obj, "tool_call_id", "call_id", "tool_id", "id"))
			name := nonEmptyStr(getString(obj, "tool_name", "name", "tool"), evType)
			summary := summarizeAny(firstNonNil(obj["arguments"], obj["input"], obj["command"], obj["path"]))
			st := normalizeTranscriptToolStatus(getString(obj, "status"), "running")
			appendToolTrackedByIDAndOpen(a, toolIdxByID, openToolIDs, id, protocol.AgentHistoryToolItem{
				Name:    name,
				Summary: truncateUTF8Transcript(summary, maxTranscriptToolSumBytes),
				Status:  st,
			})
			lastEventKind = "tool_call"
		case role == "tool" || evType == "tool_result" || evType == "tool_end":
			if curAssistant == nil {
				return
			}
			id := strings.TrimSpace(getString(obj, "tool_call_id", "call_id", "tool_id", "id"))
			if id != "" {
				delete(openToolIDs, id)
			}
			idx := -1
			if id != "" {
				if mapped, ok := toolIdxByID[id]; ok {
					idx = mapped
				}
			} else {
				idx = len(curAssistant.Tools) - 1
			}
			if idx >= 0 && idx < len(curAssistant.Tools) {
				out := cleanHistoryToolOutput(nonEmptyStr(getString(obj, "output", "content", "result"), extractContentText(obj["output"])))
				if out != "" {
					curAssistant.Tools[idx].Output = truncateUTF8Transcript(out, maxTranscriptToolOutBytes)
				}
				if getBool(obj, "is_error") || isErrorToolStatus(getString(obj, "status")) {
					curAssistant.Tools[idx].Status = "error"
				} else {
					curAssistant.Tools[idx].Status = "success"
				}
			}
			lastEventKind = "tool_result"
		case isTerminalErrorTurnEvent(evType):
			failOpenTranscriptTools(curAssistant, toolIdxByID, openToolIDs)
			lastEventKind = "done"
		case evType == "turn_done" || evType == "done" || evType == "result":
			if getBool(obj, "is_error") || isErrorToolStatus(getString(obj, "status")) {
				failOpenTranscriptTools(curAssistant, toolIdxByID, openToolIDs)
			} else {
				clear(openToolIDs)
			}
			lastEventKind = "done"
		case role == "assistant":
			txt := strings.TrimSpace(nonEmptyStr(getString(obj, "text"), getString(obj, "content")))
			think := strings.TrimSpace(nonEmptyStr(getString(obj, "thinking"), getString(obj, "reasoning_content")))
			rawToolCalls := getSlice(obj, "tool_calls")
			if txt == "" && think == "" && len(rawToolCalls) == 0 {
				return
			}
			a := ensureAssistant(ts)
			if think != "" {
				appendAssistantThinking(a, think, "\n\n")
			}
			if txt != "" {
				appendAssistantText(a, txt, "\n\n")
			}
			for _, rawTC := range rawToolCalls {
				tcm, ok := rawTC.(map[string]any)
				if !ok {
					continue
				}
				fn := getMap(tcm, "function")
				name := nonEmptyStr(getString(fn, "name"), getString(tcm, "name", "tool"))
				if name == "" {
					continue
				}
				id := strings.TrimSpace(getString(tcm, "id", "call_id"))
				var sum string
				if fn != nil {
					if rawArgs := getString(fn, "arguments"); rawArgs != "" {
						sum = summarizeToolArgsJSON(rawArgs)
					} else {
						sum = summarizeAny(fn["arguments"])
					}
				}
				if sum == "" {
					sum = summarizeAny(firstNonNil(tcm["arguments"], tcm["input"]))
				}
				appendToolTrackedByIDAndOpen(a, toolIdxByID, openToolIDs, id, protocol.AgentHistoryToolItem{
					ID:      id,
					Name:    name,
					Summary: truncateUTF8Transcript(sum, maxTranscriptToolSumBytes),
					Status:  "running",
				})
			}
			if len(rawToolCalls) > 0 {
				lastEventKind = "tool_call"
			} else if txt != "" {
				lastEventKind = "assistant_text"
			} else {
				lastEventKind = "thinking"
			}
		}
	})

	hasOpenTools := len(openToolIDs) > 0
	if curAssistant != nil {
		curAssistant.Text = strings.TrimSpace(curAssistant.Text)
		curAssistant.Thinking = strings.TrimSpace(curAssistant.Thinking)
		finalizeAssistantHistoryBlocks(curAssistant)
		if curAssistant.Text != "" || curAssistant.Thinking != "" || len(curAssistant.Tools) > 0 {
			msgs = append(msgs, *curAssistant)
		}
		curAssistant = nil
	}

	lastActivity := maxUnixTime(unixSecToTime(latestTS), safeFileModTime(target))
	inProgress := false
	var activeUntil time.Time
	if hasOpenTools {
		if ok, dl := activeWindowDeadline(lastActivity, transcriptOpenToolMaxAge); ok {
			inProgress = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	isImplicitDSHActive := lastEventKind == "user" || lastEventKind == "tool_call" ||
		lastEventKind == "tool_result" || lastEventKind == "thinking" ||
		(fileTruncated && lastEventKind != "" && lastEventKind != "done" && lastEventKind != "assistant_text")
	if isImplicitDSHActive {
		if ok, dl := activeWindowDeadline(lastActivity, transcriptImplicitTurnMaxAge); ok {
			inProgress = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	msgs, inProgress = finalizeTranscriptActiveState(msgs, inProgress)
	if !inProgress {
		activeUntil = time.Time{}
	}
	return rawTranscriptLoad{
		messages:      msgs,
		fileTruncated: fileTruncated,
		inProgress:    inProgress,
		latestTS:      max(latestTS, latestTranscriptTimestamp(msgs)),
		activeUntil:   activeUntil,
	}
}
