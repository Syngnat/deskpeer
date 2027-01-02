package agentcli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	// Recency caps prevent ancient crashed/interrupted transcripts from staying
	// permanently marked "running" while allowing long-running builds/tasks
	// (30–120 min) to remain accurately flagged as in-progress.
	transcriptExplicitActiveMaxAge = 2 * time.Hour
	transcriptOpenToolMaxAge       = 30 * time.Minute
	transcriptImplicitTurnMaxAge   = 5 * time.Minute

	maxPatchToolEntriesPerCall = 16
)

// transcriptNowFunc allows deterministic virtual-clock testing (LESSONS.md L-108).
var transcriptNowFunc = time.Now

type rawTranscriptLoad struct {
	messages          []protocol.AgentHistoryMessage
	totalMessages     int
	realTotalMessages int
	fileTruncated     bool
	inProgress        bool
	latestTS          int64
	activeUntil       time.Time
}

type patchFileEntry struct {
	path string
	diff string
}

func activeWindowDeadline(ts time.Time, maxAge time.Duration) (bool, time.Time) {
	if ts.IsZero() || maxAge <= 0 {
		return false, time.Time{}
	}
	now := transcriptNowFunc()
	if ts.After(now.Add(5 * time.Minute)) {
		return false, time.Time{}
	}
	deadline := ts.Add(maxAge)
	if now.After(deadline) {
		return false, time.Time{}
	}
	return true, deadline
}

func isRecentForWindow(ts time.Time, maxAge time.Duration) bool {
	ok, _ := activeWindowDeadline(ts, maxAge)
	return ok
}

func isPlausibleTranscriptUnixSec(sec int64) bool {
	if sec <= 0 {
		return false
	}
	norm := normalizeUnixSeconds(sec)
	return norm <= transcriptNowFunc().Add(5*time.Minute).Unix()
}

func advanceLatestTranscriptTS(curLatest, candidate int64) int64 {
	if candidate <= 0 {
		return curLatest
	}
	norm := normalizeUnixSeconds(candidate)
	if !isPlausibleTranscriptUnixSec(norm) {
		return curLatest
	}
	if norm > curLatest {
		return norm
	}
	return curLatest
}

func safeFileModTime(path string) time.Time {
	mt := fileModTime(path)
	if mt.IsZero() {
		return time.Time{}
	}
	if mt.After(transcriptNowFunc().Add(5 * time.Minute)) {
		return time.Time{}
	}
	return mt
}

func maxUnixTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func unixSecToTime(sec int64) time.Time {
	if sec <= 0 {
		return time.Time{}
	}
	return time.Unix(normalizeUnixSeconds(sec), 0)
}

func fileModTime(path string) time.Time {
	if strings.TrimSpace(path) == "" {
		return time.Time{}
	}
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

func sqliteModTimeWithWAL(dbPath string) time.Time {
	best := fileModTime(dbPath)
	for _, side := range []string{dbPath + "-wal", dbPath + "-shm"} {
		best = maxUnixTime(best, fileModTime(side))
	}
	return best
}

func isRunningToolStatus(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "inprogress", "in_progress", "running", "pending", "queued", "started", "executing":
		return true
	default:
		return false
	}
}

func isErrorToolStatus(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "failed", "error", "declined", "denied", "cancelled", "canceled", "aborted", "rejected", "timeout", "timed_out":
		return true
	default:
		return false
	}
}

func isTerminalToolStatus(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "completed", "complete", "done", "success", "succeeded", "ok",
		"failed", "error", "declined", "denied", "cancelled", "canceled", "aborted", "rejected",
		"interrupted", "stopped", "timeout", "timed_out":
		return true
	default:
		return false
	}
}

func normalizeTranscriptToolStatus(raw string, defaultStatus string) string {
	switch {
	case isErrorToolStatus(raw):
		return "error"
	case isRunningToolStatus(raw):
		return "running"
	case strings.TrimSpace(raw) != "" && isTerminalToolStatus(raw):
		return "success"
	default:
		return defaultStatus
	}
}

func appendBoundedAssistantTool(cur *protocol.AgentHistoryMessage, item protocol.AgentHistoryToolItem) int {
	if cur == nil {
		return -1
	}
	if cur.TotalTools < len(cur.Tools) {
		cur.TotalTools = len(cur.Tools)
	}
	cur.TotalTools++
	nextSeq := cur.TotalTools
	if len(cur.Tools) >= maxTranscriptToolsPerMsg {
		// Drop the oldest tool so long-running turns always retain the most recent
		// commands, file edits, and currently running actions, and prune its
		// corresponding chronological block.
		evictedID := cur.Tools[0].ID
		copy(cur.Tools, cur.Tools[1:])
		activePrefix := cur.Tools[:len(cur.Tools)-1]
		item.ID = assignDeterministicToolID(activePrefix, item.ID, nextSeq)
		cur.Tools[len(cur.Tools)-1] = item
		cur.Blocks = pruneHistoryBlocksByToolID(cur.Blocks, evictedID)
		cur.Blocks = append(cur.Blocks, protocol.AgentHistoryBlock{
			Kind:   "tool",
			ToolID: item.ID,
		})
		return len(cur.Tools) - 1
	}
	item.ID = assignDeterministicToolID(cur.Tools, item.ID, nextSeq)
	cur.Tools = append(cur.Tools, item)
	cur.Blocks = append(cur.Blocks, protocol.AgentHistoryBlock{
		Kind:   "tool",
		ToolID: item.ID,
	})
	return len(cur.Tools) - 1
}

// shiftToolIndexMap adjusts index values after appendBoundedAssistantTool evicts
// index 0 from a full tool slice.
func shiftToolIndexMap(m map[string]int) {
	shiftToolIndexMapAndOpen(m, nil)
}

func shiftToolIndexMapAndOpen(m map[string]int, openIDs map[string]struct{}) {
	for k, idx := range m {
		if idx <= 0 {
			delete(m, k)
			if openIDs != nil {
				delete(openIDs, k)
			}
		} else {
			m[k] = idx - 1
		}
	}
}

// shiftPendingToolIndices adjusts a queue of indices after evicting index 0.
func shiftPendingToolIndices(pending []int) {
	for i, idx := range pending {
		if idx <= 0 {
			pending[i] = -1
		} else {
			pending[i] = idx - 1
		}
	}
}

func appendToolTrackedByID(cur *protocol.AgentHistoryMessage, byID map[string]int, id string, item protocol.AgentHistoryToolItem) {
	appendToolTrackedByIDAndOpen(cur, byID, nil, id, item)
}

func appendToolTrackedByIDAndOpen(
	cur *protocol.AgentHistoryMessage,
	byID map[string]int,
	openIDs map[string]struct{},
	id string,
	item protocol.AgentHistoryToolItem,
) {
	if cur == nil {
		return
	}
	trimmedID := strings.TrimSpace(id)
	if strings.TrimSpace(item.ID) == "" && trimmedID != "" {
		item.ID = trimmedID
	}
	evicted := len(cur.Tools) >= maxTranscriptToolsPerMsg
	idx := appendBoundedAssistantTool(cur, item)
	if evicted && byID != nil {
		shiftToolIndexMapAndOpen(byID, openIDs)
	}
	if trimmedID != "" && byID != nil && idx >= 0 {
		byID[trimmedID] = idx
	}
	if trimmedID != "" && openIDs != nil && item.Status == "running" {
		openIDs[trimmedID] = struct{}{}
	}
}

func failOpenTranscriptTools(cur *protocol.AgentHistoryMessage, byID map[string]int, openIDs map[string]struct{}) {
	if cur != nil {
		if byID != nil && openIDs != nil {
			for id := range openIDs {
				if idx, ok := byID[id]; ok && idx >= 0 && idx < len(cur.Tools) {
					cur.Tools[idx].Status = "error"
				}
			}
		}
		for i := range cur.Tools {
			if cur.Tools[i].Status == "running" {
				cur.Tools[i].Status = "error"
			}
		}
	}
	if openIDs != nil {
		clear(openIDs)
	}
}

func isTerminalErrorTurnEvent(ev string) bool {
	switch strings.ToLower(strings.TrimSpace(ev)) {
	case "turn_aborted", "turn_failed", "task_aborted", "task_failed", "error", "cancelled", "canceled", "aborted", "failed", "interrupted":
		return true
	default:
		return false
	}
}

func rawJSONHasNonNull(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed != "" && trimmed != "null" && trimmed != `""` && trimmed != "{}" && trimmed != "[]"
}

func summarizeToolArgsRaw(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	switch trimmed[0] {
	case '{':
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err == nil {
			return summarizeToolArgsMap(m)
		}
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			if sum := summarizeToolArgsJSON(s); sum != "" {
				return sum
			}
			return truncateUTF8Transcript(sanitizeHistoryTitle(s), maxTranscriptToolSumBytes)
		}
	default:
		var v any
		if err := json.Unmarshal(raw, &v); err == nil {
			return truncateUTF8Transcript(summarizeAny(v), maxTranscriptToolSumBytes)
		}
	}
	return ""
}

func extractRawToolOutputString(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return s
		}
		return ""
	}
	// Preserve JSON objects with exit_code metadata intact for codexOutputIndicatesError,
	// or extract readable text when it is a content block object/array.
	if trimmed[0] == '{' {
		var env struct {
			Output        *string `json:"output"`
			ExitCode      *int    `json:"exit_code"`
			ExitCodeCamel *int    `json:"exitCode"`
			Metadata      *struct {
				ExitCode      *int `json:"exit_code"`
				ExitCodeCamel *int `json:"exitCode"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal(raw, &env); err == nil && (env.Output != nil || env.ExitCode != nil || env.ExitCodeCamel != nil || env.Metadata != nil) {
			return trimmed
		}
	}
	var v any
	if err := json.Unmarshal(raw, &v); err == nil {
		return extractContentText(v)
	}
	return trimmed
}

func unwrapCodexOutputDisplayText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 1 && trimmed[0] == '{' {
		var env struct {
			Output *string `json:"output"`
			Error  any     `json:"error"`
		}
		if err := json.Unmarshal([]byte(trimmed), &env); err == nil {
			if env.Output != nil && strings.TrimSpace(*env.Output) != "" {
				return *env.Output
			}
			if env.Error != nil {
				if errTxt := strings.TrimSpace(extractContentText(env.Error)); errTxt != "" {
					return errTxt
				}
			}
		}
	}
	return raw
}

// finalizeTranscriptActiveState aligns message-level InProgress flags and tool
// statuses so finished/stale turns never linger in "running", while actively
// running external turns clearly expose streaming state (even before the first
// assistant text token arrives).
func finalizeTranscriptActiveState(msgs []protocol.AgentHistoryMessage, inProgress bool) ([]protocol.AgentHistoryMessage, bool) {
	if len(msgs) == 0 {
		return msgs, false
	}
	if !inProgress {
		for i := range msgs {
			msgs[i].InProgress = false
			for j := range msgs[i].Tools {
				if msgs[i].Tools[j].Status == "running" {
					msgs[i].Tools[j].Status = "success"
				}
			}
		}
		return msgs, false
	}

	// Settle any earlier turns; only the trailing active turn can still be running.
	lastIdx := len(msgs) - 1
	for i := 0; i < lastIdx; i++ {
		msgs[i].InProgress = false
		for j := range msgs[i].Tools {
			if msgs[i].Tools[j].Status == "running" {
				msgs[i].Tools[j].Status = "success"
			}
		}
	}
	if strings.EqualFold(strings.TrimSpace(msgs[lastIdx].Role), "user") {
		msgs = append(msgs, protocol.AgentHistoryMessage{
			Role:       "assistant",
			Timestamp:  msgs[lastIdx].Timestamp,
			InProgress: true,
		})
	} else {
		msgs[lastIdx].InProgress = true
	}
	return msgs, true
}

// extractApplyPatchEntries parses Codex apply_patch input blocks ("*** Update File:",
// "*** Add File:", "*** Delete File:", "*** Move to:") into per-file entries with
// bounded patch snippets.
func extractApplyPatchEntries(patch string) []patchFileEntry {
	norm := strings.ReplaceAll(patch, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	var entries []patchFileEntry
	var cur *patchFileEntry
	var curLines []string

	flush := func() {
		if cur == nil || strings.TrimSpace(cur.path) == "" {
			cur = nil
			curLines = nil
			return
		}
		cur.diff = strings.TrimSpace(strings.Join(curLines, "\n"))
		entries = append(entries, *cur)
		cur = nil
		curLines = nil
	}

	for _, rawLine := range lines {
		// Match apply_patch directives at column 0 only (do NOT trim leading
		// spaces) so unified-diff context lines starting with " *** ..." are
		// never misparsed as patch header/footer directives.
		line := strings.TrimRight(rawLine, " \t")
		var matchedPath string
		switch {
		case strings.HasPrefix(line, "*** Update File:"):
			matchedPath = strings.TrimSpace(strings.TrimPrefix(line, "*** Update File:"))
		case strings.HasPrefix(line, "*** Add File:"):
			matchedPath = strings.TrimSpace(strings.TrimPrefix(line, "*** Add File:"))
		case strings.HasPrefix(line, "*** Delete File:"):
			matchedPath = strings.TrimSpace(strings.TrimPrefix(line, "*** Delete File:"))
		case strings.HasPrefix(line, "*** Move to:"):
			if cur != nil {
				if moved := strings.TrimSpace(strings.TrimPrefix(line, "*** Move to:")); moved != "" {
					cur.path = moved
				}
			}
			continue
		case line == "*** End Patch" || strings.HasPrefix(line, "*** End Patch "):
			flush()
			continue
		}
		if matchedPath != "" {
			flush()
			if len(entries) >= maxPatchToolEntriesPerCall {
				break
			}
			cur = &patchFileEntry{path: matchedPath}
			continue
		}
		if cur != nil && len(curLines) < 32 {
			curLines = append(curLines, rawLine)
		}
	}
	flush()
	return entries
}

// summarizeFileChangePaths extracts clean, concise file paths from Codex
// fileChange "changes" arrays (live app-server or exec --json). When multiple
// files share the same basename (e.g. a/main.go and b/main.go), it retains the
// parent directory segment so distinct edited files are never collapsed.
func summarizeFileChangePaths(val any) string {
	arr, ok := val.([]any)
	if !ok || len(arr) == 0 {
		return ""
	}
	rawPaths := make([]string, 0, len(arr))
	seenRaw := make(map[string]struct{}, len(arr))
	for _, elem := range arr {
		m, ok := elem.(map[string]any)
		if !ok {
			continue
		}
		p := strings.TrimSpace(getString(m, "path", "file_path", "target", "new_path"))
		if p == "" {
			continue
		}
		norm := strings.ReplaceAll(p, `\`, "/")
		if _, dup := seenRaw[norm]; dup {
			continue
		}
		seenRaw[norm] = struct{}{}
		rawPaths = append(rawPaths, p)
	}
	if len(rawPaths) == 0 {
		return ""
	}
	if len(rawPaths) == 1 {
		return rawPaths[0]
	}

	baseCounts := make(map[string]int, len(rawPaths))
	parentBaseCounts := make(map[string]int, len(rawPaths))
	for _, p := range rawPaths {
		norm := strings.ReplaceAll(p, `\`, "/")
		base := filepath.Base(norm)
		baseCounts[base]++
		dir := filepath.Base(filepath.Dir(norm))
		if dir != "" && dir != "." && dir != "/" {
			parentBaseCounts[dir+"/"+base]++
		}
	}

	paths := make([]string, 0, len(rawPaths))
	seen := make(map[string]struct{}, len(rawPaths))
	for _, p := range rawPaths {
		norm := strings.ReplaceAll(p, `\`, "/")
		base := filepath.Base(norm)
		label := base
		if baseCounts[base] > 1 {
			dir := filepath.Base(filepath.Dir(norm))
			if dir != "" && dir != "." && dir != "/" {
				pb := dir + "/" + base
				if parentBaseCounts[pb] > 1 {
					label = norm
				} else {
					label = pb
				}
			} else {
				label = norm
			}
		}
		if _, dup := seen[label]; dup {
			label = norm
		}
		if _, dup := seen[label]; dup {
			continue
		}
		seen[label] = struct{}{}
		paths = append(paths, label)
	}
	return strings.Join(paths, ", ")
}

func latestTranscriptTimestamp(msgs []protocol.AgentHistoryMessage) int64 {
	var best int64
	for _, m := range msgs {
		if m.Timestamp > best {
			best = m.Timestamp
		}
	}
	return best
}

func codexOutputIndicatesError(output string) bool {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return false
	}
	if trimmed[0] == '{' {
		var env struct {
			Output        *string `json:"output"`
			Error         any     `json:"error"`
			ExitCode      *int    `json:"exit_code"`
			ExitCodeCamel *int    `json:"exitCode"`
			Metadata      *struct {
				ExitCode      *int `json:"exit_code"`
				ExitCodeCamel *int `json:"exitCode"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal([]byte(trimmed), &env); err == nil {
			if env.Metadata != nil {
				if env.Metadata.ExitCode != nil {
					return *env.Metadata.ExitCode != 0
				}
				if env.Metadata.ExitCodeCamel != nil {
					return *env.Metadata.ExitCodeCamel != 0
				}
			}
			if env.ExitCode != nil {
				return *env.ExitCode != 0
			}
			if env.ExitCodeCamel != nil {
				return *env.ExitCodeCamel != 0
			}
			if env.Error != nil && hasErrorField(map[string]any{"error": env.Error}) {
				return true
			}
			if env.Output != nil {
				return codexOutputIndicatesError(*env.Output)
			}
		}
	}
	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	hasHeaderExitCode := false
	limit := min(len(lines), 8)
	for i := 0; i < limit; i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			break
		}
		lower := strings.ToLower(line)
		if lower == "output:" || strings.HasPrefix(lower, "output:") {
			break
		}
		if rest, ok := strings.CutPrefix(lower, "process exited with code "); ok {
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				if code, err := strconv.Atoi(strings.TrimRight(fields[0], ".,;:)]")); err == nil {
					return code != 0
				}
			}
			hasHeaderExitCode = true
		}
		if rest, ok := strings.CutPrefix(lower, "exit code:"); ok {
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				if code, err := strconv.Atoi(strings.TrimRight(fields[0], ".,;:)]")); err == nil {
					return code != 0
				}
			}
			hasHeaderExitCode = true
		}
	}
	if hasHeaderExitCode {
		return false
	}
	firstLower := strings.ToLower(strings.TrimSpace(lines[0]))
	return strings.HasPrefix(firstLower, "error:") ||
		strings.HasPrefix(firstLower, "failed to ") ||
		strings.HasPrefix(firstLower, "apply_patch verification failed") ||
		strings.Contains(firstLower, "apply_patch verification failed")
}

// TranscriptFingerprintForHome returns a lightweight stat-only fingerprint of
// the host-local backing files/databases for a conversation so the host watcher
// can detect external writes in microseconds without re-parsing unchanged logs.
func TranscriptFingerprintForHome(home string, policy Policy, agentID, cwd, convID string) string {
	safeID, err := validateSafeConversationFilename(convID)
	if err != nil {
		return ""
	}
	home = strings.TrimSpace(home)
	if home == "" {
		return ""
	}
	if strings.TrimSpace(cwd) != "" && len(policy.AllowedRoots) > 0 {
		if _, err := ValidateWorkspaceDir(cwd, policy.AllowedRoots); err != nil {
			return ""
		}
	}
	kind := strings.ToLower(strings.TrimSpace(agentID))
	var parts []string
	addStat := func(p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		info, sErr := os.Lstat(p)
		if sErr != nil || !info.Mode().IsRegular() {
			return
		}
		parts = append(parts, fmt.Sprintf("%s:%d:%d", p, info.Size(), info.ModTime().UnixNano()))
	}
	addSQLiteStats := func(p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		addStat(p)
		addStat(p + "-wal")
		addStat(p + "-shm")
	}

	_ = withConsoleUserImpersonation(func() error {
		checkAgy := func() {
			if !agySessionAllowedByPolicy(home, safeID, policy) {
				return
			}
			for _, sub := range []string{"antigravity-cli", "antigravity"} {
				base := filepath.Join(home, ".gemini", sub, "brain", safeID, ".system_generated", "logs")
				addStat(filepath.Join(base, "transcript.jsonl"))
				addStat(filepath.Join(base, "transcript_full.jsonl"))
			}
		}
		checkClaude := func() {
			if p := findClaudeTranscriptPath(home, policy, safeID); p != "" {
				addStat(p)
			}
		}
		checkCodex := func() {
			codexDir := filepath.Join(home, ".codex")
			hasAuthorizedRollout := false
			if p := findCodexSessionFile(filepath.Join(codexDir, "sessions"), policy, safeID); p != "" {
				addStat(p)
				hasAuthorizedRollout = true
			}
			if p := findCodexSessionFile(filepath.Join(codexDir, "archived_sessions"), policy, safeID); p != "" {
				addStat(p)
				hasAuthorizedRollout = true
			}
			allowSQLite := len(policy.AllowedRoots) == 0 || hasAuthorizedRollout
			if !allowSQLite {
				allowed, found := codexSQLiteThreadAllowed(codexDir, policy, safeID)
				allowSQLite = found && allowed
			}
			if allowSQLite {
				if hp := findLatestCodexSQLite(codexDir, "thread_history_"); hp != "" {
					addSQLiteStats(hp)
				}
				if sp := findLatestCodexSQLite(codexDir, "state_"); sp != "" {
					addSQLiteStats(sp)
				}
			}
		}
		checkGrok := func() {
			if p := findGrokTranscriptPath(home, policy, safeID); p != "" {
				addStat(p)
			}
		}
		checkDeepSeek := func() {
			if p := findDeepSeekTranscriptPath(home, policy, safeID); p != "" {
				addStat(p)
			}
		}

		switch kind {
		case KindAgy:
			checkAgy()
		case KindClaude:
			checkClaude()
		case KindCodex:
			checkCodex()
		case KindGrok:
			checkGrok()
		case KindDeepSeek:
			checkDeepSeek()
		default:
			checkAgy()
			checkClaude()
			checkCodex()
			checkGrok()
			checkDeepSeek()
		}
		return nil
	})
	return strings.Join(parts, "|")
}
