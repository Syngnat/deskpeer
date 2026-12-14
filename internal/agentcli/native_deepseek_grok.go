package agentcli

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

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
			title, sumTS := readGrokSummaryJSON(filepath.Join(sessDir, "summary.json"))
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

func readGrokSummaryJSON(path string) (string, int64) {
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
	title := sanitizeHistoryTitle(doc.Title)
	if title == "" {
		title = sanitizeHistoryTitle(doc.Summary)
	}
	ts := parseFlexibleTimestamp(doc.UpdatedAt)
	if ts == 0 {
		ts = parseFlexibleTimestamp(doc.Updated)
	}
	return title, ts
}

// loadGrokTranscript restores a Grok Build conversation from
// ~/.grok/sessions/<encoded-cwd>/<convID>/updates.jsonl.
func loadGrokTranscript(home string, policy Policy, convID string) ([]protocol.AgentHistoryMessage, bool) {
	sessionsRoot := filepath.Join(home, ".grok", "sessions")
	projEntries, err := os.ReadDir(sessionsRoot)
	if err != nil {
		return nil, false
	}
	var updatesPath string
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
		updatesPath = cand
		break
	}
	if updatesPath == "" {
		return nil, false
	}

	data, fileTruncated, err := readBoundedTailWithFlag(updatesPath, maxTranscriptTailBytes)
	if err != nil || len(data) == 0 {
		return nil, false
	}

	var msgs []protocol.AgentHistoryMessage
	var curAssistant *protocol.AgentHistoryMessage
	toolIdxByID := make(map[string]int)
	flushAssistant := func() {
		clear(toolIdxByID)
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
			msgs = append(msgs, protocol.AgentHistoryMessage{Role: "user", Text: txt})
		case "agent_thought_chunk", "thought", "thinking":
			txt := extractGrokChunkText(update)
			if txt == "" {
				return
			}
			if curAssistant == nil {
				curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
			}
			curAssistant.Thinking = appendTranscriptSection(curAssistant.Thinking, txt, "", maxTranscriptMsgThinkBytes)
		case "agent_message_chunk", "message_chunk", "assistant":
			txt := extractGrokChunkText(update)
			if txt == "" {
				return
			}
			if curAssistant == nil {
				curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
			}
			curAssistant.Text = appendTranscriptSection(curAssistant.Text, txt, "", maxTranscriptMsgTextBytes*2)
		case "tool_call":
			if curAssistant == nil {
				curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
			}
			if len(curAssistant.Tools) >= maxTranscriptToolsPerMsg {
				return
			}
			id := getString(update, "toolCallId", "tool_call_id", "id")
			name := nonEmptyStr(getString(update, "kind", "tool", "name"), nonEmptyStr(getString(update, "title"), "tool"))
			summary := summarizeAny(firstNonNil(update["rawInput"], update["raw_input"], update["input"], update["arguments"]))
			if summary == "" {
				summary = getString(update, "title")
			}
			curAssistant.Tools = append(curAssistant.Tools, protocol.AgentHistoryToolItem{
				Name:    name,
				Summary: truncateUTF8Transcript(summary, maxTranscriptToolSumBytes),
				Status:  "success",
			})
			if id != "" {
				toolIdxByID[id] = len(curAssistant.Tools) - 1
			}
		case "tool_call_update":
			if curAssistant == nil {
				return
			}
			id := getString(update, "toolCallId", "tool_call_id", "id")
			idx, ok := toolIdxByID[id]
			if !ok || idx < 0 || idx >= len(curAssistant.Tools) {
				return
			}
			if out := cleanHistoryToolOutput(extractGrokToolOutput(update)); out != "" {
				curAssistant.Tools[idx].Output = truncateUTF8Transcript(out, maxTranscriptToolOutBytes)
			}
			status := strings.ToLower(getString(update, "status"))
			if status == "failed" || status == "error" || status == "cancelled" {
				curAssistant.Tools[idx].Status = "error"
			}
		}
	})
	flushAssistant()
	return msgs, fileTruncated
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
		cwd, title, ts := readDeepSeekSessionHeader(f.path)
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

func readDeepSeekSessionHeader(path string) (cwd, title string, ts int64) {
	scanBoundedHeadLines(path, maxNativeSessionFileBytes, 16, func(line []byte) bool {
		if len(line) == 0 || line[0] != '{' {
			return true
		}
		var row struct {
			Cwd       string          `json:"cwd"`
			Workspace string          `json:"workspace"`
			Title     string          `json:"title"`
			Summary   string          `json:"summary"`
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
			title = sanitizeHistoryTitle(nonEmptyStr(row.Title, row.Summary))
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

func loadDeepSeekTranscript(home string, policy Policy, convID string) ([]protocol.AgentHistoryMessage, bool) {
	dshHome := deepSeekHomeDir(home)
	if dshHome == "" {
		return nil, false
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
		return nil, false
	}
	cwd, _, _ := readDeepSeekSessionHeader(target)
	if cwd != "" && len(policy.AllowedRoots) > 0 {
		if _, err := ValidateWorkspaceDir(cwd, policy.AllowedRoots); err != nil {
			return nil, false
		}
	}
	data, fileTruncated, err := readBoundedTailWithFlag(target, maxTranscriptTailBytes)
	if err != nil || len(data) == 0 {
		return nil, false
	}

	var msgs []protocol.AgentHistoryMessage
	scanLinesSkippingOversized(data, maxTranscriptScanLineBytes, func(line []byte) {
		if len(line) == 0 || line[0] != '{' {
			return
		}
		var row struct {
			Role      string          `json:"role"`
			Type      string          `json:"type"`
			Text      string          `json:"text"`
			Content   string          `json:"content"`
			Thinking  string          `json:"thinking"`
			Reasoning string          `json:"reasoning_content"`
			Timestamp json.RawMessage `json:"timestamp"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			return
		}
		role := strings.ToLower(strings.TrimSpace(row.Role))
		if role == "" {
			switch strings.ToLower(strings.TrimSpace(row.Type)) {
			case "user", "user_message":
				role = "user"
			case "assistant", "assistant_message":
				role = "assistant"
			}
		}
		if role != "user" && role != "assistant" {
			return
		}
		txt := strings.TrimSpace(nonEmptyStr(row.Text, row.Content))
		think := strings.TrimSpace(nonEmptyStr(row.Thinking, row.Reasoning))
		if txt == "" && think == "" {
			return
		}
		msgs = append(msgs, protocol.AgentHistoryMessage{
			Role:      role,
			Text:      txt,
			Thinking:  think,
			Timestamp: parseFlexibleTimestamp(row.Timestamp),
		})
	})
	return msgs, fileTruncated
}
