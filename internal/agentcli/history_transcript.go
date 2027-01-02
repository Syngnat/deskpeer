package agentcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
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
	maxTranscriptToolsPerMsg    = 80
	maxTranscriptToolSumBytes   = 160
	maxTranscriptToolOutBytes   = 1024
	maxTranscriptCodexScanFiles = 120
)

// TranscriptResult holds the restored historical chat turns for one host-local
// Agent CLI conversation, bounded to fit safely inside a single WebRTC frame.
type TranscriptResult struct {
	Messages      []protocol.AgentHistoryMessage
	TotalMessages int
	HasMore       bool
	InProgress    bool
	ActiveUntil   time.Time
}

// TranscriptFingerprint returns a fast stat-only fingerprint for the backing
// files of convID under the effective user home directory.
func TranscriptFingerprint(policy Policy, agentID, cwd, convID string) string {
	return TranscriptFingerprintForHome(effectiveUserHomeDir(), policy, agentID, cwd, convID)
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
	var loaded rawTranscriptLoad

	err = withConsoleUserImpersonation(func() error {
		switch kind {
		case KindAgy:
			loaded = loadAgyTranscript(home, policy, safeID)
		case KindClaude:
			loaded = loadClaudeTranscript(home, policy, safeID)
		case KindCodex:
			loaded = loadCodexTranscript(home, policy, safeID)
		case KindGrok:
			loaded = loadGrokTranscript(home, policy, safeID)
		case KindDeepSeek:
			loaded = loadDeepSeekTranscript(home, policy, safeID)
		default:
			// Custom or unrecognized agent: try built-in stores if matching ID exists.
			if res := loadAgyTranscript(home, policy, safeID); len(res.messages) > 0 {
				loaded = res
			} else if res := loadClaudeTranscript(home, policy, safeID); len(res.messages) > 0 {
				loaded = res
			} else if res := loadCodexTranscript(home, policy, safeID); len(res.messages) > 0 {
				loaded = res
			} else if res := loadGrokTranscript(home, policy, safeID); len(res.messages) > 0 {
				loaded = res
			} else if res := loadDeepSeekTranscript(home, policy, safeID); len(res.messages) > 0 {
				loaded = res
			}
		}
		return nil
	})
	if err != nil {
		return TranscriptResult{}, err
	}
	return packTranscriptMessagesWithTotalFloor(
		loaded.messages,
		loaded.totalMessages,
		loaded.fileTruncated,
		loaded.inProgress,
		loaded.activeUntil,
		maxMessages,
		maxBytes,
	), nil
}

type agyPendingTool struct {
	idx       int
	callID    string
	stepIndex int
	hasStep   bool
	name      string
}

func shiftAgyPendingTools(pending []agyPendingTool) {
	for i := range pending {
		if pending[i].idx <= 0 {
			pending[i].idx = -1
		} else {
			pending[i].idx--
		}
	}
}

func matchAgyPendingTool(pending []agyPendingTool, callID string, stepIdx *int, toolName string) int {
	if len(pending) == 0 {
		return -1
	}
	if cid := strings.TrimSpace(callID); cid != "" {
		for i := range pending {
			if pending[i].callID != "" && pending[i].callID == cid {
				return i
			}
		}
	}
	if stepIdx != nil {
		for i := range pending {
			if pending[i].hasStep && pending[i].stepIndex == *stepIdx {
				return i
			}
		}
	}
	if tn := strings.TrimSpace(toolName); tn != "" {
		for i := range pending {
			if pending[i].name != "" && strings.EqualFold(pending[i].name, tn) {
				return i
			}
		}
	}
	return 0
}

func loadAgyTranscript(home string, policy Policy, convID string) rawTranscriptLoad {
	if !agySessionAllowedByPolicy(home, convID, policy) {
		return rawTranscriptLoad{}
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
		return rawTranscriptLoad{}
	}
	return loadJSONLTranscriptIncremental(KindAgy, convID, bestPath, func() jsonlIncrementalParser {
		return newAgyTranscriptParser(bestPath)
	})
}

type agyTranscriptParser struct {
	bestPath                string
	ring                    boundedTranscriptMsgRing
	curAssistant            *protocol.AgentHistoryMessage
	pendingTools            []agyPendingTool
	fullContentByStep       map[int]string
	fullLoaded              bool
	latestTS                int64
	lastSigType             string
	sawRunningGenericInTurn bool
	untrackedGenericRunning bool
}

func newAgyTranscriptParser(bestPath string) *agyTranscriptParser {
	return &agyTranscriptParser{bestPath: bestPath}
}

func (p *agyTranscriptParser) clone() jsonlIncrementalParser {
	cp := &agyTranscriptParser{
		bestPath:                p.bestPath,
		ring:                    p.ring.clone(),
		curAssistant:            cloneHistoryMessagePtr(p.curAssistant),
		pendingTools:            append([]agyPendingTool(nil), p.pendingTools...),
		fullLoaded:              p.fullLoaded,
		latestTS:                p.latestTS,
		lastSigType:             p.lastSigType,
		sawRunningGenericInTurn: p.sawRunningGenericInTurn,
		untrackedGenericRunning: p.untrackedGenericRunning,
	}
	if p.fullContentByStep != nil {
		cp.fullContentByStep = make(map[int]string, len(p.fullContentByStep))
		for k, v := range p.fullContentByStep {
			cp.fullContentByStep[k] = v
		}
	}
	return cp
}

func (p *agyTranscriptParser) lookupFullContent(stepIdx int) string {
	if !p.fullLoaded {
		p.fullLoaded = true
		fullPath := filepath.Join(filepath.Dir(p.bestPath), "transcript_full.jsonl")
		p.fullContentByStep = loadAgyFullContentByStep(fullPath)
	}
	return p.fullContentByStep[stepIdx]
}

func (p *agyTranscriptParser) settlePending(status string) {
	if p.curAssistant != nil {
		for _, pt := range p.pendingTools {
			if pt.idx >= 0 && pt.idx < len(p.curAssistant.Tools) && p.curAssistant.Tools[pt.idx].Status == "running" {
				p.curAssistant.Tools[pt.idx].Status = status
			}
		}
	}
	p.pendingTools = p.pendingTools[:0]
}

func (p *agyTranscriptParser) flushAssistant() {
	p.settlePending("success")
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

func (p *agyTranscriptParser) feedLine(line []byte) {
	if len(line) == 0 || line[0] != '{' {
		return
	}
	var row struct {
		StepIndex       int             `json:"step_index"`
		TargetStepIndex *int            `json:"target_step_index"`
		ParentStepIndex *int            `json:"parent_step_index"`
		ID              string          `json:"id"`
		CallID          string          `json:"call_id"`
		ToolCallID      string          `json:"tool_call_id"`
		ToolID          string          `json:"tool_id"`
		ToolName        string          `json:"tool_name"`
		Name            string          `json:"name"`
		Type            string          `json:"type"`
		Source          string          `json:"source"`
		Status          string          `json:"status"`
		CreatedAt       json.RawMessage `json:"created_at"`
		Model           string          `json:"model"`
		Content         string          `json:"content"`
		Thinking        string          `json:"thinking"`
		TruncatedFields []string        `json:"truncated_fields"`
		ToolCalls       []struct {
			ID         string         `json:"id"`
			CallID     string         `json:"call_id"`
			ToolCallID string         `json:"tool_call_id"`
			StepIndex  *int           `json:"step_index"`
			Name       string         `json:"name"`
			Args       map[string]any `json:"args"`
		} `json:"tool_calls"`
	}
	if err := json.Unmarshal(line, &row); err != nil {
		return
	}
	ts := parseFlexibleTimestamp(row.CreatedAt)
	p.latestTS = advanceLatestTranscriptTS(p.latestTS, ts)
	rowType := strings.ToUpper(strings.TrimSpace(row.Type))
	switch rowType {
	case "USER_INPUT":
		text := extractAgyUserRequestText(row.Content)
		if text == "" {
			return
		}
		p.flushAssistant()
		p.sawRunningGenericInTurn = false
		p.untrackedGenericRunning = false
		p.lastSigType = "USER_INPUT"
		p.ring.append(protocol.AgentHistoryMessage{
			Role:      "user",
			Text:      text,
			Timestamp: ts,
		})
	case "PLANNER_RESPONSE":
		content := strings.TrimSpace(row.Content)
		if content != "" && (hasTruncatedField(row.TruncatedFields, "content") || strings.Contains(content, "<truncated ")) {
			if full := strings.TrimSpace(p.lookupFullContent(row.StepIndex)); full != "" {
				content = full
			}
		}
		thinking := strings.TrimSpace(row.Thinking)
		if content == "" && thinking == "" && len(row.ToolCalls) == 0 {
			return
		}
		if p.curAssistant == nil {
			p.curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
		}
		p.settlePending("success")
		p.sawRunningGenericInTurn = false
		p.untrackedGenericRunning = false
		if strings.TrimSpace(row.Model) != "" {
			p.curAssistant.Model = strings.TrimSpace(row.Model)
		}
		if isPlausibleTranscriptUnixSec(ts) && ts > p.curAssistant.Timestamp {
			p.curAssistant.Timestamp = ts
		}
		if thinking != "" {
			appendAssistantThinking(p.curAssistant, thinking, "\n\n")
		}
		if content != "" {
			appendAssistantText(p.curAssistant, content, "\n\n")
		}
		for _, tc := range row.ToolCalls {
			name := strings.TrimSpace(tc.Name)
			cid := nonEmptyStr(strings.TrimSpace(tc.ToolCallID), nonEmptyStr(strings.TrimSpace(tc.CallID), strings.TrimSpace(tc.ID)))
			hasStep := tc.StepIndex != nil
			stepVal := 0
			if hasStep {
				stepVal = *tc.StepIndex
			}
			if name == "" || isInternalAgyMetaTool(name) {
				p.pendingTools = append(p.pendingTools, agyPendingTool{
					idx:       -1,
					callID:    cid,
					stepIndex: stepVal,
					hasStep:   hasStep,
					name:      name,
				})
				continue
			}
			evicted := len(p.curAssistant.Tools) >= maxTranscriptToolsPerMsg
			idx := appendBoundedAssistantTool(p.curAssistant, protocol.AgentHistoryToolItem{
				ID:      cid,
				Name:    name,
				Summary: summarizeToolArgsMap(tc.Args),
				Status:  "running",
			})
			if evicted {
				shiftAgyPendingTools(p.pendingTools)
			}
			p.pendingTools = append(p.pendingTools, agyPendingTool{
				idx:       idx,
				callID:    cid,
				stepIndex: stepVal,
				hasStep:   hasStep,
				name:      name,
			})
		}
		if len(row.ToolCalls) == 0 {
			p.lastSigType = "PLANNER_FINAL"
		} else {
			p.lastSigType = "PLANNER_TOOLS"
		}
	case "GENERIC":
		rowStatus := strings.ToUpper(strings.TrimSpace(row.Status))
		p.lastSigType = "GENERIC"
		cid := nonEmptyStr(strings.TrimSpace(row.ToolCallID), nonEmptyStr(strings.TrimSpace(row.CallID), nonEmptyStr(strings.TrimSpace(row.ToolID), strings.TrimSpace(row.ID))))
		matchStep := row.TargetStepIndex
		if matchStep == nil {
			matchStep = row.ParentStepIndex
		}
		if matchStep == nil && row.StepIndex > 0 {
			stepCopy := row.StepIndex
			for i := range p.pendingTools {
				if p.pendingTools[i].hasStep && p.pendingTools[i].stepIndex == stepCopy {
					matchStep = &stepCopy
					break
				}
			}
		}
		tName := nonEmptyStr(strings.TrimSpace(row.ToolName), strings.TrimSpace(row.Name))

		if rowStatus == "RUNNING" {
			p.sawRunningGenericInTurn = true
			if p.curAssistant == nil || len(p.pendingTools) == 0 {
				p.untrackedGenericRunning = true
				return
			}
			pIdx := matchAgyPendingTool(p.pendingTools, cid, matchStep, tName)
			if pIdx < 0 || pIdx >= len(p.pendingTools) {
				return
			}
			idx := p.pendingTools[pIdx].idx
			if idx < 0 || idx >= len(p.curAssistant.Tools) {
				return
			}
			if out := cleanHistoryToolOutput(row.Content); out != "" {
				p.curAssistant.Tools[idx].Output = truncateUTF8Transcript(out, maxTranscriptToolOutBytes)
			}
			p.curAssistant.Tools[idx].Status = "running"
			return
		}
		p.untrackedGenericRunning = false
		if p.curAssistant == nil || len(p.pendingTools) == 0 {
			return
		}
		pIdx := matchAgyPendingTool(p.pendingTools, cid, matchStep, tName)
		if pIdx < 0 || pIdx >= len(p.pendingTools) {
			return
		}
		idx := p.pendingTools[pIdx].idx
		p.pendingTools = append(p.pendingTools[:pIdx], p.pendingTools[pIdx+1:]...)
		if idx < 0 || idx >= len(p.curAssistant.Tools) {
			return
		}
		if out := cleanHistoryToolOutput(row.Content); out != "" {
			p.curAssistant.Tools[idx].Output = truncateUTF8Transcript(out, maxTranscriptToolOutBytes)
		}
		switch rowStatus {
		case "ERROR", "CANCELED", "CANCELLED", "FAILED", "ABORTED":
			p.curAssistant.Tools[idx].Status = "error"
		default:
			p.curAssistant.Tools[idx].Status = "success"
		}
	default:
		if isTerminalErrorTurnEvent(rowType) {
			p.settlePending("error")
			p.sawRunningGenericInTurn = false
			p.untrackedGenericRunning = false
			p.lastSigType = "TERMINAL_ERROR"
		}
	}
}

func (p *agyTranscriptParser) finalize(fileTruncated bool, fileMtime time.Time, priorTotalFloor int) rawTranscriptLoad {
	hasPendingVisibleTools := false
	for _, pt := range p.pendingTools {
		if pt.idx >= 0 {
			hasPendingVisibleTools = true
			break
		}
	}
	msgs := cloneHistoryMessageSlice(p.ring.msgs)
	hasRunningVisibleTool := false
	if p.curAssistant != nil {
		cur := cloneSingleHistoryMessage(*p.curAssistant)
		for _, tc := range cur.Tools {
			if tc.Status == "running" {
				hasRunningVisibleTool = true
				break
			}
		}
		cur.Text = strings.TrimSpace(cur.Text)
		cur.Thinking = strings.TrimSpace(cur.Thinking)
		finalizeAssistantHistoryBlocks(&cur)
		if cur.Text != "" || cur.Thinking != "" || len(cur.Tools) > 0 {
			msgs = append(msgs, cur)
		}
	}

	hasExplicitRunning := p.untrackedGenericRunning || (p.sawRunningGenericInTurn && hasRunningVisibleTool)
	lastActivity := maxUnixTime(unixSecToTime(p.latestTS), fileMtime)
	inProgress := false
	var activeUntil time.Time
	if hasExplicitRunning {
		if ok, dl := activeWindowDeadline(lastActivity, transcriptExplicitActiveMaxAge); ok {
			inProgress = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	if hasPendingVisibleTools {
		if ok, dl := activeWindowDeadline(lastActivity, transcriptOpenToolMaxAge); ok {
			inProgress = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	isImplicitNonTerminal := p.lastSigType == "USER_INPUT" || p.lastSigType == "GENERIC" || p.lastSigType == "PLANNER_TOOLS" ||
		(fileTruncated && p.lastSigType != "" && p.lastSigType != "PLANNER_FINAL" && p.lastSigType != "TERMINAL_ERROR")
	if isImplicitNonTerminal {
		if ok, dl := activeWindowDeadline(lastActivity, transcriptImplicitTurnMaxAge); ok {
			inProgress = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	realCount := len(msgs)
	realTotal := max(priorTotalFloor, p.ring.droppedPrefix+realCount)
	msgs, inProgress = finalizeTranscriptActiveState(msgs, inProgress)
	if !inProgress {
		activeUntil = time.Time{}
	}
	totalMsgs := realTotal + max(0, len(msgs)-realCount)
	return rawTranscriptLoad{
		messages:          msgs,
		totalMessages:     totalMsgs,
		realTotalMessages: realTotal,
		fileTruncated:     fileTruncated || p.ring.droppedPrefix > 0,
		inProgress:        inProgress,
		latestTS:          max(p.latestTS, latestTranscriptTimestamp(msgs)),
		activeUntil:       activeUntil,
	}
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

func findClaudeTranscriptPath(home string, policy Policy, convID string) string {
	projectsDir := filepath.Join(home, ".claude", "projects")
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		return ""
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
	return bestPath
}

func loadClaudeTranscript(home string, policy Policy, convID string) rawTranscriptLoad {
	bestPath := findClaudeTranscriptPath(home, policy, convID)
	if bestPath == "" {
		return rawTranscriptLoad{}
	}
	return loadJSONLTranscriptIncremental(KindClaude, convID, bestPath, func() jsonlIncrementalParser {
		return newClaudeTranscriptParser()
	})
}

type claudeTranscriptParser struct {
	ring          boundedTranscriptMsgRing
	curAssistant  *protocol.AgentHistoryMessage
	toolIdxByID   map[string]int
	openToolIDs   map[string]struct{}
	latestTS      int64
	lastEventKind string
}

func newClaudeTranscriptParser() *claudeTranscriptParser {
	return &claudeTranscriptParser{
		toolIdxByID: make(map[string]int),
		openToolIDs: make(map[string]struct{}),
	}
}

func (p *claudeTranscriptParser) clone() jsonlIncrementalParser {
	cp := &claudeTranscriptParser{
		ring:          p.ring.clone(),
		curAssistant:  cloneHistoryMessagePtr(p.curAssistant),
		toolIdxByID:   make(map[string]int, len(p.toolIdxByID)),
		openToolIDs:   make(map[string]struct{}, len(p.openToolIDs)),
		latestTS:      p.latestTS,
		lastEventKind: p.lastEventKind,
	}
	for k, v := range p.toolIdxByID {
		cp.toolIdxByID[k] = v
	}
	for k := range p.openToolIDs {
		cp.openToolIDs[k] = struct{}{}
	}
	return cp
}

func (p *claudeTranscriptParser) flushAssistant() {
	clear(p.toolIdxByID)
	clear(p.openToolIDs)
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

func (p *claudeTranscriptParser) feedLine(line []byte) {
	if len(line) == 0 || line[0] != '{' {
		return
	}
	var row struct {
		Type        string          `json:"type"`
		Subtype     string          `json:"subtype"`
		IsError     bool            `json:"is_error"`
		IsSidechain bool            `json:"isSidechain"`
		IsMeta      bool            `json:"isMeta"`
		Timestamp   json.RawMessage `json:"timestamp"`
		Message     *struct {
			Role       string          `json:"role"`
			Model      string          `json:"model"`
			StopReason string          `json:"stop_reason"`
			Content    json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(line, &row); err != nil || row.IsSidechain || row.IsMeta {
		return
	}
	ts := parseFlexibleTimestamp(row.Timestamp)
	p.latestTS = advanceLatestTranscriptTS(p.latestTS, ts)
	rowType := strings.ToLower(strings.TrimSpace(row.Type))
	if rowType == "system" {
		sub := strings.ToLower(strings.TrimSpace(row.Subtype))
		if isTerminalErrorTurnEvent(sub) || row.IsError {
			failOpenTranscriptTools(p.curAssistant, p.toolIdxByID, p.openToolIDs)
			p.lastEventKind = "system_turn_end"
		} else if sub == "turn_duration" || sub == "stop_hook_summary" {
			p.lastEventKind = "system_turn_end"
			clear(p.openToolIDs)
		}
		return
	}
	if rowType == "result" || isTerminalErrorTurnEvent(rowType) {
		sub := strings.ToLower(strings.TrimSpace(row.Subtype))
		if row.IsError || isTerminalErrorTurnEvent(rowType) || isTerminalErrorTurnEvent(sub) {
			failOpenTranscriptTools(p.curAssistant, p.toolIdxByID, p.openToolIDs)
		} else {
			clear(p.openToolIDs)
		}
		p.lastEventKind = "system_turn_end"
		return
	}
	if row.Message == nil {
		return
	}
	role := strings.ToLower(strings.TrimSpace(row.Message.Role))
	if role == "" {
		role = rowType
	}

	switch role {
	case "user":
		appliedResults := false
		if p.curAssistant != nil && (len(p.toolIdxByID) > 0 || len(p.openToolIDs) > 0) {
			appliedResults = applyClaudeToolResults(row.Message.Content, p.curAssistant, p.toolIdxByID, p.openToolIDs)
		}
		text := extractClaudeUserMessageText(row.Message.Content)
		if text == "" {
			if appliedResults {
				p.lastEventKind = "tool_result"
			}
			return
		}
		p.flushAssistant()
		p.lastEventKind = "user_prompt"
		p.ring.append(protocol.AgentHistoryMessage{
			Role:      "user",
			Text:      text,
			Timestamp: ts,
		})
	case "assistant":
		segments := extractClaudeAssistantSegments(row.Message.Content)
		if len(segments) == 0 {
			return
		}
		if p.curAssistant == nil {
			p.curAssistant = &protocol.AgentHistoryMessage{Role: "assistant"}
		}
		if strings.TrimSpace(row.Message.Model) != "" {
			p.curAssistant.Model = strings.TrimSpace(row.Message.Model)
		}
		if isPlausibleTranscriptUnixSec(ts) && ts > p.curAssistant.Timestamp {
			p.curAssistant.Timestamp = ts
		}
		hasTools := false
		hasText := false
		for _, seg := range segments {
			switch seg.kind {
			case "thinking":
				appendAssistantThinking(p.curAssistant, seg.text, "\n\n")
			case "text":
				hasText = true
				appendAssistantText(p.curAssistant, seg.text, "\n\n")
			case "tool":
				hasTools = true
				appendToolTrackedByIDAndOpen(p.curAssistant, p.toolIdxByID, p.openToolIDs, seg.toolID, seg.tool)
			}
		}
		stopReason := strings.ToLower(strings.TrimSpace(row.Message.StopReason))
		switch {
		case stopReason == "end_turn" || stopReason == "stop_sequence" || stopReason == "max_tokens":
			p.lastEventKind = "assistant_end_turn"
			clear(p.openToolIDs)
		case hasTools || stopReason == "tool_use":
			p.lastEventKind = "assistant_tool_use"
		case hasText && stopReason == "":
			p.lastEventKind = "assistant_text_unknown"
		default:
			p.lastEventKind = "assistant_partial"
		}
	}
}

func (p *claudeTranscriptParser) finalize(fileTruncated bool, fileMtime time.Time, priorTotalFloor int) rawTranscriptLoad {
	hasOpenTools := len(p.openToolIDs) > 0
	msgs := cloneHistoryMessageSlice(p.ring.msgs)
	if p.curAssistant != nil {
		cur := cloneSingleHistoryMessage(*p.curAssistant)
		cur.Text = strings.TrimSpace(cur.Text)
		cur.Thinking = strings.TrimSpace(cur.Thinking)
		finalizeAssistantHistoryBlocks(&cur)
		if cur.Text != "" || cur.Thinking != "" || len(cur.Tools) > 0 {
			msgs = append(msgs, cur)
		}
	}

	lastActivity := maxUnixTime(unixSecToTime(p.latestTS), fileMtime)
	inProgress := false
	var activeUntil time.Time
	if hasOpenTools {
		if ok, dl := activeWindowDeadline(lastActivity, transcriptOpenToolMaxAge); ok {
			inProgress = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	isImplicitClaudeActive := p.lastEventKind == "user_prompt" || p.lastEventKind == "tool_result" ||
		p.lastEventKind == "assistant_tool_use" || p.lastEventKind == "assistant_partial" ||
		(fileTruncated && p.lastEventKind != "" && p.lastEventKind != "system_turn_end" && p.lastEventKind != "assistant_end_turn")
	if isImplicitClaudeActive {
		if ok, dl := activeWindowDeadline(lastActivity, transcriptImplicitTurnMaxAge); ok {
			inProgress = true
			activeUntil = maxUnixTime(activeUntil, dl)
		}
	}
	realCount := len(msgs)
	realTotal := max(priorTotalFloor, p.ring.droppedPrefix+realCount)
	msgs, inProgress = finalizeTranscriptActiveState(msgs, inProgress)
	if !inProgress {
		activeUntil = time.Time{}
	}
	totalMsgs := realTotal + max(0, len(msgs)-realCount)
	return rawTranscriptLoad{
		messages:          msgs,
		totalMessages:     totalMsgs,
		realTotalMessages: realTotal,
		fileTruncated:     fileTruncated || p.ring.droppedPrefix > 0,
		inProgress:        inProgress,
		latestTS:          max(p.latestTS, latestTranscriptTimestamp(msgs)),
		activeUntil:       activeUntil,
	}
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

type claudeAssistantSegment struct {
	kind   string // "thinking", "text", or "tool"
	text   string
	toolID string
	tool   protocol.AgentHistoryToolItem
}

func extractClaudeAssistantSegments(raw json.RawMessage) []claudeAssistantSegment {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			if t := strings.TrimSpace(s); t != "" {
				return []claudeAssistantSegment{{kind: "text", text: t}}
			}
		}
		return nil
	}
	if trimmed[0] != '[' {
		return nil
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
		return nil
	}
	out := make([]claudeAssistantSegment, 0, len(blocks))
	for _, b := range blocks {
		switch strings.ToLower(strings.TrimSpace(b.Type)) {
		case "text":
			if t := strings.TrimSpace(b.Text); t != "" {
				out = append(out, claudeAssistantSegment{kind: "text", text: t})
			}
		case "thinking":
			if t := strings.TrimSpace(b.Thinking); t != "" {
				out = append(out, claudeAssistantSegment{kind: "thinking", text: t})
			}
		case "tool_use":
			if name := strings.TrimSpace(b.Name); name != "" {
				tid := strings.TrimSpace(b.ID)
				out = append(out, claudeAssistantSegment{
					kind:   "tool",
					toolID: tid,
					tool: protocol.AgentHistoryToolItem{
						ID:      tid,
						Name:    name,
						Summary: summarizeToolArgsMap(b.Input),
						Status:  "running",
					},
				})
			}
		}
	}
	return out
}

func applyClaudeToolResults(raw json.RawMessage, cur *protocol.AgentHistoryMessage, toolIdxByID map[string]int, openToolIDs map[string]struct{}) bool {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed[0] != '[' {
		return false
	}
	var blocks []struct {
		Type      string          `json:"type"`
		ToolUseID string          `json:"tool_use_id"`
		IsError   bool            `json:"is_error"`
		Content   json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return false
	}
	applied := false
	for _, b := range blocks {
		if !strings.EqualFold(strings.TrimSpace(b.Type), "tool_result") {
			continue
		}
		applied = true
		tid := strings.TrimSpace(b.ToolUseID)
		if tid != "" && openToolIDs != nil {
			delete(openToolIDs, tid)
		}
		idx, ok := toolIdxByID[tid]
		if !ok || idx < 0 || idx >= len(cur.Tools) {
			continue
		}
		if b.IsError {
			cur.Tools[idx].Status = "error"
		} else {
			cur.Tools[idx].Status = "success"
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
	return applied
}

func cleanHistoryToolOutput(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if s == "" || strings.EqualFold(s, "ok") {
		return ""
	}
	return s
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
		"Path", "TargetFile", "AbsolutePath", "file_path", "notebook_path", "path", "file", "filename", "target",
		"Query", "query", "Pattern", "pattern", "SearchPath", "DirectoryPath",
		"Description", "Role", "url", "workdir", "chars",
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
	inProgress bool,
	maxMessages, maxBytes int,
) TranscriptResult {
	return packTranscriptMessagesWithDeadline(all, fileTruncated, inProgress, time.Time{}, maxMessages, maxBytes)
}

func packTranscriptMessagesWithDeadline(
	all []protocol.AgentHistoryMessage,
	fileTruncated bool,
	inProgress bool,
	activeUntil time.Time,
	maxMessages, maxBytes int,
) TranscriptResult {
	return packTranscriptMessagesWithTotalFloor(all, len(all), fileTruncated, inProgress, activeUntil, maxMessages, maxBytes)
}

func packTranscriptMessagesWithTotalFloor(
	all []protocol.AgentHistoryMessage,
	totalFloor int,
	fileTruncated bool,
	inProgress bool,
	activeUntil time.Time,
	maxMessages, maxBytes int,
) TranscriptResult {
	var effectiveActiveUntil time.Time
	if inProgress {
		effectiveActiveUntil = activeUntil
	}
	total := len(all)
	effectiveTotal := max(total, totalFloor)
	if total == 0 {
		return TranscriptResult{
			TotalMessages: effectiveTotal,
			HasMore:       fileTruncated || effectiveTotal > 0,
			InProgress:    inProgress,
			ActiveUntil:   effectiveActiveUntil,
		}
	}

	selected := make([]protocol.AgentHistoryMessage, 0, min(total, maxMessages))
	usedBytes := 0
	for i := total - 1; i >= 0 && len(selected) < maxMessages; i-- {
		m := all[i]
		m.Text = truncateUTF8Transcript(strings.TrimSpace(m.Text), maxTranscriptMsgTextBytes)
		m.Thinking = truncateUTF8Transcript(strings.TrimSpace(m.Thinking), maxTranscriptMsgThinkBytes)
		fullToolsLen := max(m.TotalTools, len(m.Tools))
		if fullToolsLen > 0 {
			m.TotalTools = fullToolsLen
		}
		if len(m.Tools) > maxTranscriptToolsPerMsg {
			// Retain the most recent tools (including active/latest edits & commands).
			start := len(m.Tools) - maxTranscriptToolsPerMsg
			m.Tools = append([]protocol.AgentHistoryToolItem(nil), m.Tools[start:]...)
		} else if len(m.Tools) > 0 {
			m.Tools = append([]protocol.AgentHistoryToolItem(nil), m.Tools...)
		}
		for j := range m.Tools {
			m.Tools[j].Summary = truncateUTF8Transcript(strings.TrimSpace(m.Tools[j].Summary), maxTranscriptToolSumBytes)
			m.Tools[j].Output = truncateUTF8Transcript(strings.TrimSpace(m.Tools[j].Output), maxTranscriptToolOutBytes)
		}
		NormalizeHistoryMessageBlocks(&m, maxTranscriptMsgThinkBytes, maxTranscriptMsgTextBytes)
		wire, err := json.Marshal(m)
		if err != nil {
			continue
		}
		cost := len(wire) + 2
		// If a turn with verbose tool outputs exceeds remaining budget, shed older
		// tool outputs first so command & file-edit headers stay intact.
		if usedBytes+cost > maxBytes && len(m.Tools) > 0 {
			keepTailOutputs := 4
			for j := 0; j < len(m.Tools)-keepTailOutputs; j++ {
				m.Tools[j].Output = ""
			}
			if w, wErr := json.Marshal(m); wErr == nil {
				cost = len(w) + 2
			}
			if usedBytes+cost > maxBytes {
				for j := range m.Tools {
					m.Tools[j].Output = ""
				}
				if w, wErr := json.Marshal(m); wErr == nil {
					cost = len(w) + 2
				}
			}
		}
		if len(selected) > 0 && usedBytes+cost > maxBytes {
			break
		}
		if len(selected) == 0 && cost > maxBytes {
			// Ensure at least the most recent turn fits safely inside maxBytes while
			// preserving its tool summary list and chronological block order before
			// dropping tools as a last resort.
			m.Thinking = ""
			StripHistoryMessageThinkingBlocks(&m)
			if w, wErr := json.Marshal(m); wErr == nil {
				cost = len(w) + 2
			}
			if cost > maxBytes {
				budget := max(256, maxBytes/4)
				m.Text = truncateUTF8Transcript(m.Text, budget)
				CapHistoryMessageBlockText(&m, budget)
				if w, wErr := json.Marshal(m); wErr == nil {
					cost = len(w) + 2
				}
			}
			for cost > maxBytes && len(m.Tools) > 1 {
				m.Tools = m.Tools[len(m.Tools)/2:]
				SyncHistoryMessageToolBlocks(&m)
				if w, wErr := json.Marshal(m); wErr == nil {
					cost = len(w) + 2
				} else {
					break
				}
			}
			if cost > maxBytes {
				m.Tools = nil
				SyncHistoryMessageToolBlocks(&m)
				halfBudget := max(256, (maxBytes-512)/2)
				m.Text = truncateUTF8Transcript(m.Text, halfBudget)
				CapHistoryMessageBlockText(&m, halfBudget)
				if w2, err2 := json.Marshal(m); err2 == nil {
					cost = len(w2) + 2
				}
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
		TotalMessages: effectiveTotal,
		HasMore:       fileTruncated || len(selected) < effectiveTotal,
		InProgress:    inProgress,
		ActiveUntil:   effectiveActiveUntil,
	}
}
