package agentcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	DefaultHistoryTranscriptMaxMessages = 40
	DefaultHistoryTranscriptMaxBytes    = 40 * 1024

	maxTranscriptTailBytes      = 4 * 1024 * 1024
	maxTranscriptScanLineBytes  = 512 * 1024
	maxTranscriptMsgTextBytes   = 6 * 1024
	maxTranscriptMsgThinkBytes  = 1536
	maxTranscriptToolsPerMsg    = 12
	maxTranscriptToolSumBytes   = 140
	maxTranscriptToolOutBytes   = 1024
	maxTranscriptCodexScanFiles = 120
)

// TranscriptResult holds the restored historical chat turns for one host-local
// Agent CLI conversation, bounded to fit safely inside a single WebRTC frame.
type TranscriptResult struct {
	Messages      []protocol.AgentHistoryMessage
	TotalMessages int
	HasMore       bool
}

// LoadConversationTranscript reads the recent historical turns for a host-local
// Antigravity (CLI/Client), Claude Code, or Codex conversation.
func LoadConversationTranscript(
	policy Policy,
	agentID, cwd, convID string,
	maxMessages, maxBytes int,
) (TranscriptResult, error) {
	home := effectiveUserHomeDir()
	return LoadConversationTranscriptForHome(home, policy, agentID, cwd, convID, maxMessages, maxBytes)
}

// LoadConversationTranscriptForHome is the deterministic home-directory variant
// of LoadConversationTranscript.
func LoadConversationTranscriptForHome(
	home string,
	policy Policy,
	agentID, cwd, convID string,
	maxMessages, maxBytes int,
) (TranscriptResult, error) {
	safeID, err := validateSafeConversationFilename(convID)
	if err != nil {
		return TranscriptResult{}, err
	}
	home = strings.TrimSpace(home)
	if home == "" {
		return TranscriptResult{}, nil
	}
	if strings.TrimSpace(cwd) != "" && len(policy.AllowedRoots) > 0 {
		if _, err := ValidateWorkspaceDir(cwd, policy.AllowedRoots); err != nil {
			return TranscriptResult{}, err
		}
	}
	if maxMessages <= 0 {
		maxMessages = DefaultHistoryTranscriptMaxMessages
	}
	if maxBytes <= 0 {
		maxBytes = DefaultHistoryTranscriptMaxBytes
	}

	kind := strings.ToLower(strings.TrimSpace(agentID))
	var rawMsgs []protocol.AgentHistoryMessage
	var fileTruncated bool

	err = withConsoleUserImpersonation(func() error {
		switch kind {
		case KindAgy:
			rawMsgs, fileTruncated = loadAgyTranscript(home, policy, safeID)
		case KindClaude:
			rawMsgs, fileTruncated = loadClaudeTranscript(home, policy, safeID)
		case KindCodex:
			rawMsgs, fileTruncated = loadCodexTranscript(home, policy, safeID)
		case KindGrok:
			rawMsgs, fileTruncated = loadGrokTranscript(home, policy, safeID)
		case KindDeepSeek:
			rawMsgs, fileTruncated = loadDeepSeekTranscript(home, policy, safeID)
		default:
			// Custom or unrecognized agent: try built-in stores if matching ID exists.
			if msgs, trunc := loadAgyTranscript(home, policy, safeID); len(msgs) > 0 {
				rawMsgs, fileTruncated = msgs, trunc
			} else if msgs, trunc := loadClaudeTranscript(home, policy, safeID); len(msgs) > 0 {
				rawMsgs, fileTruncated = msgs, trunc
			} else if msgs, trunc := loadCodexTranscript(home, policy, safeID); len(msgs) > 0 {
				rawMsgs, fileTruncated = msgs, trunc
			} else if msgs, trunc := loadGrokTranscript(home, policy, safeID); len(msgs) > 0 {
				rawMsgs, fileTruncated = msgs, trunc
			} else if msgs, trunc := loadDeepSeekTranscript(home, policy, safeID); len(msgs) > 0 {
				rawMsgs, fileTruncated = msgs, trunc
			}
		}
		return nil
	})
	if err != nil {
		return TranscriptResult{}, err
	}
	return packTranscriptMessages(rawMsgs, fileTruncated, maxMessages, maxBytes), nil
}

func loadAgyTranscript(home string, policy Policy, convID string) ([]protocol.AgentHistoryMessage, bool) {
	if !agySessionAllowedByPolicy(home, convID, policy) {
		return nil, false
	}
	candidates := []string{
		filepath.Join(home, ".gemini", "antigravity-cli", "brain", convID, ".system_generated", "logs", "transcript.jsonl"),
		filepath.Join(home, ".gemini", "antigravity", "brain", convID, ".system_generated", "logs", "transcript.jsonl"),
	}
	bestPath := ""
	var bestMtime int64
	var bestSize int64
	for _, p := range candidates {
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		mt := info.ModTime().UnixNano()
		sz := info.Size()
		if bestPath == "" || mt > bestMtime || (mt == bestMtime && sz > bestSize) {
			bestPath = p
			bestMtime = mt
			bestSize = sz
		}
	}
	if bestPath == "" {
		return nil, false
	}

	data, fileTruncated, err := readBoundedTailWithFlag(bestPath, maxTranscriptTailBytes)
	if err != nil || len(data) == 0 {
		return nil, false
	}

	var msgs []protocol.AgentHistoryMessage
	var curAssistant *protocol.AgentHistoryMessage
	var pendingToolIdx []int
	var fullContentByStep map[int]string
	fullLoaded := false
	lookupFullContent := func(stepIdx int) string {
		if !fullLoaded {
			fullLoaded = true
			fullPath := filepath.Join(filepath.Dir(bestPath), "transcript_full.jsonl")
			fullContentByStep = loadAgyFullContentByStep(fullPath)
		}
		return fullContentByStep[stepIdx]
	}
	flushAssistant := func() {
		pendingToolIdx = nil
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
		var row struct {
			StepIndex       int             `json:"step_index"`
			Type            string          `json:"type"`
			Source          string          `json:"source"`
			Status          string          `json:"status"`
			CreatedAt       json.RawMessage `json:"created_at"`
			Model           string          `json:"model"`
			Content         string          `json:"content"`
			Thinking        string          `json:"thinking"`
			TruncatedFields []string        `json:"truncated_fields"`
			ToolCalls       []struct {
				Name string         `json:"name"`
				Args map[string]any `json:"args"`
			} `json:"tool_calls"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			return
		}
		ts := parseFlexibleTimestamp(row.CreatedAt)
		switch strings.ToUpper(strings.TrimSpace(row.Type)) {
		case "USER_INPUT":
			text := extractAgyUserRequestText(row.Content)
			if text == "" {
				return
			}
			flushAssistant()
			msgs = append(msgs, protocol.AgentHistoryMessage{
				Role:      "user",
				Text:      text,
				Timestamp: ts,
			})
		case "PLANNER_RESPONSE":
			content := strings.TrimSpace(row.Content)
			if content != "" && (hasTruncatedField(row.TruncatedFields, "content") || strings.Contains(content, "<truncated ")) {
				if full := strings.TrimSpace(lookupFullContent(row.StepIndex)); full != "" {
					content = full
				}
			}
			thinking := strings.TrimSpace(row.Thinking)
			if content == "" && thinking == "" && len(row.ToolCalls) == 0 {
				return
			}
			if curAssistant == nil {
				curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
			}
			if strings.TrimSpace(row.Model) != "" {
				curAssistant.Model = strings.TrimSpace(row.Model)
			}
			if ts > curAssistant.Timestamp {
				curAssistant.Timestamp = ts
			}
			if thinking != "" {
				curAssistant.Thinking = appendTranscriptSection(curAssistant.Thinking, thinking, "\n\n", maxTranscriptMsgThinkBytes)
			}
			pendingToolIdx = pendingToolIdx[:0]
			for _, tc := range row.ToolCalls {
				name := strings.TrimSpace(tc.Name)
				if name == "" || isInternalAgyMetaTool(name) {
					pendingToolIdx = append(pendingToolIdx, -1)
					continue
				}
				if len(curAssistant.Tools) >= maxTranscriptToolsPerMsg {
					pendingToolIdx = append(pendingToolIdx, -1)
					continue
				}
				curAssistant.Tools = append(curAssistant.Tools, protocol.AgentHistoryToolItem{
					Name:    name,
					Summary: summarizeToolArgsMap(tc.Args),
					Status:  "success",
				})
				pendingToolIdx = append(pendingToolIdx, len(curAssistant.Tools)-1)
			}
			if content != "" {
				curAssistant.Text = appendTranscriptSection(curAssistant.Text, content, "\n\n", maxTranscriptMsgTextBytes*2)
			}
		case "GENERIC":
			if curAssistant == nil || len(pendingToolIdx) == 0 {
				return
			}
			idx := pendingToolIdx[0]
			pendingToolIdx = pendingToolIdx[1:]
			if idx < 0 || idx >= len(curAssistant.Tools) {
				return
			}
			if out := cleanHistoryToolOutput(row.Content); out != "" {
				curAssistant.Tools[idx].Output = truncateUTF8Transcript(out, maxTranscriptToolOutBytes)
			}
			if strings.EqualFold(strings.TrimSpace(row.Status), "ERROR") {
				curAssistant.Tools[idx].Status = "error"
			}
		}
	})
	flushAssistant()
	return msgs, fileTruncated
}

func isInternalAgyMetaTool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "update_focus", "update_steps":
		return true
	default:
		return false
	}
}

func hasTruncatedField(fields []string, target string) bool {
	for _, f := range fields {
		if strings.EqualFold(strings.TrimSpace(f), target) {
			return true
		}
	}
	return false
}

func loadAgyFullContentByStep(fullPath string) map[int]string {
	info, err := os.Lstat(fullPath)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	data, _, err := readBoundedTailWithFlag(fullPath, maxTranscriptTailBytes)
	if err != nil || len(data) == 0 {
		return nil
	}
	out := make(map[int]string)
	scanLinesSkippingOversized(data, maxTranscriptScanLineBytes, func(line []byte) {
		if len(line) == 0 || line[0] != '{' {
			return
		}
		var row struct {
			StepIndex int    `json:"step_index"`
			Type      string `json:"type"`
			Content   string `json:"content"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			return
		}
		if strings.EqualFold(strings.TrimSpace(row.Type), "PLANNER_RESPONSE") && strings.TrimSpace(row.Content) != "" {
			out[row.StepIndex] = row.Content
		}
	})
	return out
}

// agySessionAllowedByPolicy checks whether convID is listed in Antigravity's
// local summary DB with workspace URIs exclusively outside policy.AllowedRoots.
// If the conversation is absent from the summary DB (e.g. freshly created) or
// has at least one workspace within policy.AllowedRoots, it returns true.
func agySessionAllowedByPolicy(home, convID string, policy Policy) bool {
	if len(policy.AllowedRoots) == 0 {
		return true
	}
	foundWorkspace := false
	for _, sub := range []string{"antigravity-cli", "antigravity"} {
		dbPath := filepath.Join(home, ".gemini", sub, "conversation_summaries.db")
		info, err := os.Stat(dbPath)
		if err != nil || info.IsDir() {
			continue
		}
		db, err := openReadOnlySQLite(dbPath)
		if err != nil {
			continue
		}
		var wsURIs string
		qErr := db.QueryRow(`SELECT COALESCE(workspace_uris, '') FROM conversation_summaries WHERE conversation_id = ? LIMIT 1`, convID).Scan(&wsURIs)
		_ = db.Close()
		if qErr != nil {
			continue
		}
		dirs := decodeAntigravityWorkspaceURIs(wsURIs)
		if len(dirs) == 0 {
			continue
		}
		foundWorkspace = true
		for _, dir := range dirs {
			if _, err := ValidateWorkspaceDir(dir, policy.AllowedRoots); err == nil {
				return true
			}
		}
	}
	return !foundWorkspace
}

func extractAgyUserRequestText(raw string) string {
	const openTag = "<USER_REQUEST>"
	const closeTag = "</USER_REQUEST>"
	if start := strings.Index(raw, openTag); start >= 0 {
		rest := raw[start+len(openTag):]
		if end := strings.Index(rest, closeTag); end >= 0 {
			return strings.TrimSpace(rest[:end])
		}
		return strings.TrimSpace(rest)
	}
	cleaned := raw
	for _, tag := range []string{"ADDITIONAL_METADATA", "USER_SETTINGS_CHANGE", "CONTEXT_SUMMARY", "CONVERSATION_SUMMARY", "SYSTEM_MESSAGE"} {
		cleaned = stripXMLTagBlock(cleaned, tag)
	}
	return strings.TrimSpace(cleaned)
}

func stripXMLTagBlock(s, tag string) string {
	openTag := "<" + tag + ">"
	closeTag := "</" + tag + ">"
	for {
		start := strings.Index(s, openTag)
		if start < 0 {
			return s
		}
		end := strings.Index(s[start+len(openTag):], closeTag)
		if end < 0 {
			return s[:start]
		}
		s = s[:start] + s[start+len(openTag)+end+len(closeTag):]
	}
}

func loadClaudeTranscript(home string, policy Policy, convID string) ([]protocol.AgentHistoryMessage, bool) {
	projectsDir := filepath.Join(home, ".claude", "projects")
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		return nil, false
	}
	targetFile := convID + ".jsonl"
	var bestPath string
	var bestMtime int64
	for _, de := range entries {
		if !de.IsDir() {
			continue
		}
		candidate := filepath.Join(projectsDir, de.Name(), targetFile)
		info, err := os.Lstat(candidate)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if !claudeSessionFileAllowed(candidate, policy) {
			continue
		}
		mt := info.ModTime().UnixNano()
		if bestPath == "" || mt > bestMtime {
			bestPath = candidate
			bestMtime = mt
		}
	}
	if bestPath == "" {
		return nil, false
	}

	data, fileTruncated, err := readBoundedTailWithFlag(bestPath, maxTranscriptTailBytes)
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
		var row struct {
			Type        string          `json:"type"`
			IsSidechain bool            `json:"isSidechain"`
			IsMeta      bool            `json:"isMeta"`
			Timestamp   json.RawMessage `json:"timestamp"`
			Message     *struct {
				Role    string          `json:"role"`
				Model   string          `json:"model"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal(line, &row); err != nil || row.IsSidechain || row.IsMeta || row.Message == nil {
			return
		}
		role := strings.ToLower(strings.TrimSpace(row.Message.Role))
		if role == "" {
			role = strings.ToLower(strings.TrimSpace(row.Type))
		}
		ts := parseFlexibleTimestamp(row.Timestamp)

		switch role {
		case "user":
			if curAssistant != nil && len(toolIdxByID) > 0 {
				applyClaudeToolResults(row.Message.Content, curAssistant, toolIdxByID)
			}
			text := extractClaudeUserMessageText(row.Message.Content)
			if text == "" {
				return
			}
			flushAssistant()
			msgs = append(msgs, protocol.AgentHistoryMessage{
				Role:      "user",
				Text:      text,
				Timestamp: ts,
			})
		case "assistant":
			text, thinking, tools, toolIDs := extractClaudeAssistantContent(row.Message.Content)
			if text == "" && thinking == "" && len(tools) == 0 {
				return
			}
			if curAssistant == nil {
				curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
			}
			if strings.TrimSpace(row.Message.Model) != "" {
				curAssistant.Model = strings.TrimSpace(row.Message.Model)
			}
			if ts > curAssistant.Timestamp {
				curAssistant.Timestamp = ts
			}
			if thinking != "" {
				curAssistant.Thinking = appendTranscriptSection(curAssistant.Thinking, thinking, "\n\n", maxTranscriptMsgThinkBytes)
			}
			for i, tc := range tools {
				if len(curAssistant.Tools) >= maxTranscriptToolsPerMsg {
					break
				}
				curAssistant.Tools = append(curAssistant.Tools, tc)
				if i < len(toolIDs) && toolIDs[i] != "" {
					toolIdxByID[toolIDs[i]] = len(curAssistant.Tools) - 1
				}
			}
			if text != "" {
				curAssistant.Text = appendTranscriptSection(curAssistant.Text, text, "\n\n", maxTranscriptMsgTextBytes*2)
			}
		}
	})
	flushAssistant()
	return msgs, fileTruncated
}

func claudeSessionFileAllowed(filePath string, policy Policy) bool {
	if len(policy.AllowedRoots) == 0 {
		return true
	}
	var cwd string
	scanBoundedHeadLines(filePath, maxNativeSessionFileBytes, 16, func(line []byte) bool {
		if len(line) == 0 || line[0] != '{' {
			return true
		}
		var hdr struct {
			Cwd string `json:"cwd"`
		}
		if err := json.Unmarshal(line, &hdr); err == nil && strings.TrimSpace(hdr.Cwd) != "" {
			cwd = strings.TrimSpace(hdr.Cwd)
			return false
		}
		return true
	})
	if cwd == "" {
		return true
	}
	_, err := ValidateWorkspaceDir(cwd, policy.AllowedRoots)
	return err == nil
}

func extractClaudeUserMessageText(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return ""
		}
		return filterSyntheticUserText(s)
	}
	if trimmed[0] != '[' {
		return ""
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if strings.EqualFold(b.Type, "text") {
			if cleaned := filterSyntheticUserText(b.Text); cleaned != "" {
				parts = append(parts, cleaned)
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func extractClaudeAssistantContent(raw json.RawMessage) (string, string, []protocol.AgentHistoryToolItem, []string) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "", "", nil, nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return strings.TrimSpace(s), "", nil, nil
		}
		return "", "", nil, nil
	}
	if trimmed[0] != '[' {
		return "", "", nil, nil
	}
	var blocks []struct {
		Type     string         `json:"type"`
		ID       string         `json:"id"`
		Text     string         `json:"text"`
		Thinking string         `json:"thinking"`
		Name     string         `json:"name"`
		Input    map[string]any `json:"input"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", "", nil, nil
	}
	var textParts []string
	var thinkParts []string
	var tools []protocol.AgentHistoryToolItem
	var toolIDs []string
	for _, b := range blocks {
		switch strings.ToLower(strings.TrimSpace(b.Type)) {
		case "text":
			if t := strings.TrimSpace(b.Text); t != "" {
				textParts = append(textParts, t)
			}
		case "thinking":
			if t := strings.TrimSpace(b.Thinking); t != "" {
				thinkParts = append(thinkParts, t)
			}
		case "tool_use":
			if name := strings.TrimSpace(b.Name); name != "" {
				tools = append(tools, protocol.AgentHistoryToolItem{
					Name:    name,
					Summary: summarizeToolArgsMap(b.Input),
					Status:  "success",
				})
				toolIDs = append(toolIDs, strings.TrimSpace(b.ID))
			}
		}
	}
	return strings.TrimSpace(strings.Join(textParts, "\n\n")),
		strings.TrimSpace(strings.Join(thinkParts, "\n\n")),
		tools,
		toolIDs
}

func applyClaudeToolResults(raw json.RawMessage, cur *protocol.AgentHistoryMessage, toolIdxByID map[string]int) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed[0] != '[' {
		return
	}
	var blocks []struct {
		Type      string          `json:"type"`
		ToolUseID string          `json:"tool_use_id"`
		IsError   bool            `json:"is_error"`
		Content   json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return
	}
	for _, b := range blocks {
		if !strings.EqualFold(strings.TrimSpace(b.Type), "tool_result") {
			continue
		}
		idx, ok := toolIdxByID[strings.TrimSpace(b.ToolUseID)]
		if !ok || idx < 0 || idx >= len(cur.Tools) {
			continue
		}
		if b.IsError {
			cur.Tools[idx].Status = "error"
		}
		var out string
		cStr := strings.TrimSpace(string(b.Content))
		if len(cStr) > 0 && cStr[0] == '"' {
			_ = json.Unmarshal(b.Content, &out)
		} else if len(cStr) > 0 && cStr[0] == '[' {
			var parts []struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(b.Content, &parts) == nil {
				var buf []string
				for _, p := range parts {
					if t := strings.TrimSpace(p.Text); t != "" {
						buf = append(buf, t)
					}
				}
				out = strings.Join(buf, "\n")
			}
		}
		if cleaned := cleanHistoryToolOutput(out); cleaned != "" {
			cur.Tools[idx].Output = truncateUTF8Transcript(cleaned, maxTranscriptToolOutBytes)
		}
	}
}

func cleanHistoryToolOutput(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if s == "" || strings.EqualFold(s, "ok") {
		return ""
	}
	return s
}

func loadCodexTranscript(home string, policy Policy, convID string) ([]protocol.AgentHistoryMessage, bool) {
	sessionsDir := filepath.Join(home, ".codex", "sessions")
	filePath := findCodexSessionFile(sessionsDir, policy, convID)
	if filePath == "" {
		filePath = findCodexSessionFile(filepath.Join(home, ".codex", "archived_sessions"), policy, convID)
	}
	if filePath == "" {
		return loadCodexSQLiteTranscript(home, policy, convID)
	}
	if isZstdPath(filePath) {
		if msgs, truncated := loadCodexSQLiteTranscript(home, policy, convID); len(msgs) > 0 {
			return msgs, truncated
		}
	}

	data, fileTruncated, err := readBoundedTailWithFlag(filePath, maxTranscriptTailBytes)
	if err != nil || len(data) == 0 {
		return loadCodexSQLiteTranscript(home, policy, convID)
	}

	var msgs []protocol.AgentHistoryMessage
	var fallbackMsgs []protocol.AgentHistoryMessage
	var curAssistant *protocol.AgentHistoryMessage
	codexToolByCallID := make(map[string]int)
	flushAssistant := func() {
		clear(codexToolByCallID)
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
		var env struct {
			Type      string          `json:"type"`
			Timestamp json.RawMessage `json:"timestamp"`
			Payload   struct {
				Type      string          `json:"type"`
				Role      string          `json:"role"`
				CallID    string          `json:"call_id"`
				Name      string          `json:"name"`
				Arguments string          `json:"arguments"`
				Output    string          `json:"output"`
				Message   string          `json:"message"`
				Content   json.RawMessage `json:"content"`
				Summary   json.RawMessage `json:"summary"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(line, &env); err != nil {
			return
		}
		ts := parseFlexibleTimestamp(env.Timestamp)
		evType := strings.ToLower(strings.TrimSpace(env.Type))
		plType := strings.ToLower(strings.TrimSpace(env.Payload.Type))

		if evType == "event_msg" {
			switch plType {
			case "user_message":
				if txt := filterCodexUserText(env.Payload.Message); txt != "" {
					fallbackMsgs = append(fallbackMsgs, protocol.AgentHistoryMessage{Role: "user", Text: txt, Timestamp: ts})
				}
			case "agent_message":
				if txt := strings.TrimSpace(env.Payload.Message); txt != "" {
					fallbackMsgs = append(fallbackMsgs, protocol.AgentHistoryMessage{Role: "assistant", Text: txt, Timestamp: ts})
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
				if curAssistant == nil {
					curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
				}
				if ts > curAssistant.Timestamp {
					curAssistant.Timestamp = ts
				}
				curAssistant.Text = appendTranscriptSection(curAssistant.Text, txt, "\n\n", maxTranscriptMsgTextBytes*2)
			}
		case "function_call":
			name := strings.TrimSpace(env.Payload.Name)
			if name == "" {
				return
			}
			if curAssistant == nil {
				curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
			}
			if ts > curAssistant.Timestamp {
				curAssistant.Timestamp = ts
			}
			if len(curAssistant.Tools) < maxTranscriptToolsPerMsg {
				curAssistant.Tools = append(curAssistant.Tools, protocol.AgentHistoryToolItem{
					Name:    name,
					Summary: summarizeToolArgsJSON(env.Payload.Arguments),
					Status:  "success",
				})
				if cid := strings.TrimSpace(env.Payload.CallID); cid != "" {
					codexToolByCallID[cid] = len(curAssistant.Tools) - 1
				}
			}
		case "function_call_output":
			if curAssistant == nil || len(curAssistant.Tools) == 0 {
				return
			}
			idx := len(curAssistant.Tools) - 1
			if cid := strings.TrimSpace(env.Payload.CallID); cid != "" {
				if mapped, ok := codexToolByCallID[cid]; ok {
					idx = mapped
				}
			}
			if idx >= 0 && idx < len(curAssistant.Tools) {
				if out := cleanHistoryToolOutput(env.Payload.Output); out != "" {
					curAssistant.Tools[idx].Output = truncateUTF8Transcript(out, maxTranscriptToolOutBytes)
				}
			}
		case "reasoning":
			txt := extractCodexReasoningSummary(env.Payload.Summary)
			if txt == "" {
				return
			}
			if curAssistant == nil {
				curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
			}
			if ts > curAssistant.Timestamp {
				curAssistant.Timestamp = ts
			}
			curAssistant.Thinking = appendTranscriptSection(curAssistant.Thinking, txt, "\n\n", maxTranscriptMsgThinkBytes)
		}
	})
	flushAssistant()
	if len(msgs) == 0 && len(fallbackMsgs) > 0 {
		return fallbackMsgs, fileTruncated
	}
	if len(msgs) == 0 {
		return loadCodexSQLiteTranscript(home, policy, convID)
	}
	return msgs, fileTruncated
}

func findCodexSessionFile(sessionsDir string, policy Policy, convID string) string {
	info, err := os.Stat(sessionsDir)
	if err != nil || !info.IsDir() {
		return ""
	}
	type candidate struct {
		path      string
		mtime     int64
		nameMatch bool
	}
	var files []candidate
	_ = filepath.WalkDir(sessionsDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !isCodexSessionFile(d.Name()) {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		files = append(files, candidate{
			path:      p,
			mtime:     fi.ModTime().UnixNano(),
			nameMatch: strings.Contains(d.Name(), convID),
		})
		return nil
	})
	sort.Slice(files, func(i, j int) bool {
		if files[i].nameMatch != files[j].nameMatch {
			return files[i].nameMatch
		}
		return files[i].mtime > files[j].mtime
	})
	if len(files) > maxTranscriptCodexScanFiles {
		files = files[:maxTranscriptCodexScanFiles]
	}

	for _, f := range files {
		id, cwd := readCodexHeaderIDAndCwd(f.path)
		matched := (id != "" && id == convID) || (id == "" && f.nameMatch)
		if !matched {
			continue
		}
		if cwd != "" && len(policy.AllowedRoots) > 0 {
			if _, err := ValidateWorkspaceDir(cwd, policy.AllowedRoots); err != nil {
				continue
			}
		}
		return f.path
	}
	return ""
}

func readCodexHeaderIDAndCwd(path string) (string, string) {
	var id, cwd string
	scanBoundedHeadLines(path, maxNativeSessionFileBytes, 12, func(line []byte) bool {
		if len(line) == 0 || line[0] != '{' {
			return true
		}
		var env struct {
			Type    string `json:"type"`
			Payload struct {
				ID        string `json:"id"`
				SessionID string `json:"session_id"`
				Cwd       string `json:"cwd"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(line, &env); err != nil {
			return true
		}
		evType := strings.ToLower(strings.TrimSpace(env.Type))
		if evType == "session_meta" {
			if v := strings.TrimSpace(env.Payload.ID); v != "" {
				id = v
			} else if v := strings.TrimSpace(env.Payload.SessionID); v != "" {
				id = v
			}
		} else if id == "" && strings.TrimSpace(env.Payload.SessionID) != "" {
			id = strings.TrimSpace(env.Payload.SessionID)
		}
		if v := strings.TrimSpace(env.Payload.Cwd); v != "" && (cwd == "" || evType == "session_meta") {
			cwd = v
		}
		return id == "" || cwd == ""
	})
	return id, cwd
}

func extractCodexMessageContent(raw json.RawMessage, isUser bool) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return ""
		}
		if isUser {
			return filterCodexUserText(s)
		}
		return strings.TrimSpace(s)
	}
	if trimmed[0] != '[' {
		return ""
	}
	var items []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return ""
	}
	var parts []string
	for _, it := range items {
		txt := strings.TrimSpace(it.Text)
		if txt == "" {
			continue
		}
		if isUser {
			txt = filterCodexUserText(txt)
			if txt == "" {
				continue
			}
		}
		parts = append(parts, txt)
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func extractCodexReasoningSummary(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return strings.TrimSpace(s)
		}
		return ""
	}
	if trimmed[0] != '[' {
		return ""
	}
	var strItems []string
	if err := json.Unmarshal(raw, &strItems); err == nil {
		var parts []string
		for _, s := range strItems {
			if t := strings.TrimSpace(s); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	}
	var items []struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return ""
	}
	var parts []string
	for _, it := range items {
		if t := strings.TrimSpace(it.Text); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func filterSyntheticUserText(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	lower := strings.ToLower(text)
	if strings.HasPrefix(lower, "<local-command-") ||
		strings.HasPrefix(lower, "<command-name>") ||
		strings.HasPrefix(lower, "<system-reminder>") {
		return ""
	}
	return text
}

func filterCodexUserText(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	lower := strings.ToLower(text)
	for _, prefix := range []string{
		"# agents.md",
		"<instructions>",
		"<environment_context>",
		"<permissions instructions>",
		"<collaboration_mode>",
		"<skills_instructions>",
		"<user_instructions>",
	} {
		if strings.HasPrefix(lower, prefix) {
			return ""
		}
	}
	return text
}

func summarizeToolArgsJSON(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed[0] != '{' {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(trimmed), &m); err != nil {
		return ""
	}
	return summarizeToolArgsMap(m)
}

func summarizeToolArgsMap(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	for _, key := range []string{
		"CommandLine", "command", "cmd",
		"Path", "TargetFile", "AbsolutePath", "file_path", "path", "file", "filename", "target",
		"Query", "query", "pattern", "Description", "Role", "url", "workdir",
	} {
		val, ok := args[key]
		if !ok || val == nil {
			continue
		}
		if s := extractToolArgValueString(val); s != "" {
			return truncateUTF8Transcript(s, maxTranscriptToolSumBytes)
		}
	}
	return ""
}

func extractToolArgValueString(val any) string {
	switch v := val.(type) {
	case string:
		s := unquoteTranscriptToolArg(v)
		return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " "))
	case []any:
		parts := make([]string, 0, len(v))
		for _, elem := range v {
			if es, ok := elem.(string); ok {
				if t := strings.TrimSpace(unquoteTranscriptToolArg(es)); t != "" {
					parts = append(parts, t)
				}
			}
		}
		// Unwrap Codex shell wrapper ["bash", "-lc", "<cmd>"] into "<cmd>".
		if len(parts) >= 3 && (parts[0] == "bash" || parts[0] == "sh" || parts[0] == "zsh" || strings.HasSuffix(parts[0], "/bash") || strings.HasSuffix(parts[0], "/sh")) &&
			(parts[1] == "-lc" || parts[1] == "-c") {
			return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(parts[2], "\r", " "), "\n", " "))
		}
		if len(parts) > 0 {
			return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(strings.Join(parts, " "), "\r", " "), "\n", " "))
		}
	}
	return ""
}

func unquoteTranscriptToolArg(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if uq, err := strconv.Unquote(s); err == nil {
			return uq
		}
		inner := s[1 : len(s)-1]
		inner = strings.ReplaceAll(inner, `\\`, `\`)
		inner = strings.ReplaceAll(inner, `\"`, `"`)
		return inner
	}
	return s
}

func appendTranscriptSection(base, addition, sep string, maxBytes int) string {
	if addition == "" {
		return base
	}
	if base == "" {
		return truncateUTF8Transcript(addition, maxBytes)
	}
	if len(base) >= maxBytes {
		return base
	}
	return truncateUTF8Transcript(base+sep+addition, maxBytes)
}

func truncateUTF8Transcript(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	const ellipsis = "…"
	limit := maxBytes - len(ellipsis)
	if limit <= 0 {
		limit = maxBytes
		for limit > 0 && !utf8.RuneStart(s[limit]) {
			limit--
		}
		return s[:limit]
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return strings.TrimRight(s[:limit], " \t\n\r") + ellipsis
}

func readBoundedTailWithFlag(path string, maxBytes int64) ([]byte, bool, error) {
	if isZstdPath(path) {
		return readBoundedZstdTailWithFlag(path, maxBytes)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, false, err
	}
	truncated := info.Size() > maxBytes
	data, err := readBoundedTail(path, maxBytes)
	return data, truncated, err
}

func packTranscriptMessages(
	all []protocol.AgentHistoryMessage,
	fileTruncated bool,
	maxMessages, maxBytes int,
) TranscriptResult {
	total := len(all)
	if total == 0 {
		return TranscriptResult{HasMore: fileTruncated}
	}

	selected := make([]protocol.AgentHistoryMessage, 0, min(total, maxMessages))
	usedBytes := 0
	for i := total - 1; i >= 0 && len(selected) < maxMessages; i-- {
		m := all[i]
		m.Text = truncateUTF8Transcript(strings.TrimSpace(m.Text), maxTranscriptMsgTextBytes)
		m.Thinking = truncateUTF8Transcript(strings.TrimSpace(m.Thinking), maxTranscriptMsgThinkBytes)
		if len(m.Tools) > maxTranscriptToolsPerMsg {
			m.Tools = append([]protocol.AgentHistoryToolItem(nil), m.Tools[:maxTranscriptToolsPerMsg]...)
		} else if len(m.Tools) > 0 {
			m.Tools = append([]protocol.AgentHistoryToolItem(nil), m.Tools...)
		}
		for j := range m.Tools {
			m.Tools[j].Summary = truncateUTF8Transcript(strings.TrimSpace(m.Tools[j].Summary), maxTranscriptToolSumBytes)
			m.Tools[j].Output = truncateUTF8Transcript(strings.TrimSpace(m.Tools[j].Output), maxTranscriptToolOutBytes)
		}
		wire, err := json.Marshal(m)
		if err != nil {
			continue
		}
		cost := len(wire) + 2
		if len(selected) > 0 && usedBytes+cost > maxBytes {
			break
		}
		if len(selected) == 0 && cost > maxBytes {
			// Ensure at least the most recent turn fits safely inside maxBytes.
			budget := max(512, maxBytes-512)
			m.Thinking = ""
			m.Tools = nil
			m.Text = truncateUTF8Transcript(m.Text, budget)
			if w2, err2 := json.Marshal(m); err2 == nil {
				cost = len(w2) + 2
			}
		}
		selected = append(selected, m)
		usedBytes += cost
	}

	// Reverse back into chronological order (oldest -> newest).
	for l, r := 0, len(selected)-1; l < r; l, r = l+1, r-1 {
		selected[l], selected[r] = selected[r], selected[l]
	}

	return TranscriptResult{
		Messages:      selected,
		TotalMessages: total,
		HasMore:       fileTruncated || len(selected) < total,
	}
}
