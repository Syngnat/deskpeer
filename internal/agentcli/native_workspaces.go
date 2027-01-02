package agentcli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	maxDiscoveredWorkspaces   = 48
	maxNativeJSONFileBytes    = 4 * 1024 * 1024
	maxNativeJSONLFileBytes   = 8 * 1024 * 1024
	maxNativeSessionFileBytes = 256 * 1024
	maxNativeSessionScanFiles = 80
	maxClaudeProjectDirsScan  = 48
)

type workspaceAccum struct {
	path       string
	agents     map[string]struct{}
	sessions   map[string]struct{}
	lastUsedAt int64
}

type nativeDiscoveryResult struct {
	workspaces     map[string]*workspaceAccum
	sessions       []protocol.AgentHistoryItem
	explicitTitles map[string]string
	home           string
}

func newNativeDiscoveryResult() *nativeDiscoveryResult {
	return &nativeDiscoveryResult{
		workspaces:     make(map[string]*workspaceAccum),
		explicitTitles: make(map[string]string),
	}
}

func (r *nativeDiscoveryResult) setExplicitTitle(agentID, convID, title string) {
	aid := strings.ToLower(strings.TrimSpace(agentID))
	cid := strings.TrimSpace(convID)
	t := SanitizeConversationTitle(title, cid)
	if aid == "" || cid == "" || t == "" {
		return
	}
	if r.explicitTitles == nil {
		r.explicitTitles = make(map[string]string)
	}
	k := aid + "\x00" + cid
	if _, exists := r.explicitTitles[k]; !exists {
		r.explicitTitles[k] = t
	}
}

func (r *nativeDiscoveryResult) addWorkspace(rawPath, agentID, sessionID string, ts int64) {
	canon, ok := canonicalExistingDir(rawPath)
	if !ok {
		return
	}
	if isIgnoredNativeWorkspace(r.home, canon) {
		return
	}
	key := pathDedupKey(canon)
	acc, exists := r.workspaces[key]
	if !exists {
		acc = &workspaceAccum{
			path:     canon,
			agents:   make(map[string]struct{}),
			sessions: make(map[string]struct{}),
		}
		r.workspaces[key] = acc
	}
	if agentID != "" {
		acc.agents[agentID] = struct{}{}
	}
	if sessionID != "" {
		acc.sessions[agentID+":"+sessionID] = struct{}{}
	}
	tsSec := normalizeUnixSeconds(ts)
	if tsSec > acc.lastUsedAt {
		acc.lastUsedAt = tsSec
	}
}

// DiscoverNativeWorkspaces scans host-local metadata from installed native
// Agent CLIs (Claude Code, OpenAI Codex, Antigravity/Gemini) and returns
// canonicalized existing workspace directories sorted by Allowed desc,
// LastUsedAt desc, SessionCount desc (capped at 48).
func DiscoverNativeWorkspaces(policy Policy) []protocol.AgentDiscoveredWorkspace {
	return DiscoverNativeWorkspacesForHome(effectiveUserHomeDir(), policy)
}

// DiscoverNativeWorkspacesForHome is the deterministic home-directory variant
// of DiscoverNativeWorkspaces used for testing and explicit home resolution.
func DiscoverNativeWorkspacesForHome(home string, policy Policy) []protocol.AgentDiscoveredWorkspace {
	home = strings.TrimSpace(home)
	if home == "" {
		return nil
	}
	res := scanNativeHome(home, true, false)
	if len(res.workspaces) == 0 {
		return nil
	}

	out := make([]protocol.AgentDiscoveredWorkspace, 0, len(res.workspaces))
	for _, acc := range res.workspaces {
		allowed := false
		if len(policy.AllowedRoots) > 0 {
			if _, err := ValidateWorkspaceDir(acc.path, policy.AllowedRoots); err == nil {
				allowed = true
			}
		}
		agentIDs := make([]string, 0, len(acc.agents))
		for id := range acc.agents {
			agentIDs = append(agentIDs, id)
		}
		sort.Strings(agentIDs)
		out = append(out, protocol.AgentDiscoveredWorkspace{
			Path:         acc.path,
			AgentIDs:     agentIDs,
			Allowed:      allowed,
			SessionCount: len(acc.sessions),
			LastUsedAt:   acc.lastUsedAt,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Allowed != out[j].Allowed {
			return out[i].Allowed
		}
		if out[i].LastUsedAt != out[j].LastUsedAt {
			return out[i].LastUsedAt > out[j].LastUsedAt
		}
		if out[i].SessionCount != out[j].SessionCount {
			return out[i].SessionCount > out[j].SessionCount
		}
		return out[i].Path < out[j].Path
	})

	if len(out) > maxDiscoveredWorkspaces {
		out = out[:maxDiscoveredWorkspaces]
	}
	return out
}

// DiscoverNativeSessions scans host-local Claude Code and OpenAI Codex
// conversations under home, strictly filtering every session to
// policy.AllowedRoots. Sessions outside AllowedRoots are never returned.
func DiscoverNativeSessions(home string, policy Policy, agentID string, limit int) []protocol.AgentHistoryItem {
	return discoverNativeSessions(home, policy, agentID, limit, true)
}

// DiscoverActiveNativeSessions is the catalog variant of DiscoverNativeSessions
// that omits archived conversations so the default tree stays focused on active
// work. Archived rows are fetched on demand through history_list.
func DiscoverActiveNativeSessions(home string, policy Policy, agentID string, limit int) []protocol.AgentHistoryItem {
	return discoverNativeSessions(home, policy, agentID, limit, false)
}

func discoverNativeSessions(home string, policy Policy, agentID string, limit int, includeArchived bool) []protocol.AgentHistoryItem {
	home = strings.TrimSpace(home)
	if home == "" || len(policy.AllowedRoots) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = MaxHistoryItems
	}
	filterAgent := strings.ToLower(strings.TrimSpace(agentID))
	res := scanNativeHomeForAgent(home, filterAgent, false, true, includeArchived)
	if len(res.sessions) == 0 {
		return nil
	}

	dedup := make(map[string]protocol.AgentHistoryItem, len(res.sessions))
	for _, item := range res.sessions {
		item.AgentID = strings.ToLower(strings.TrimSpace(item.AgentID))
		item.ConversationID = strings.TrimSpace(item.ConversationID)
		if item.AgentID == "" || item.ConversationID == "" {
			continue
		}
		if filterAgent != "" && item.AgentID != filterAgent {
			continue
		}
		realCwd, err := ValidateWorkspaceDir(item.Cwd, policy.AllowedRoots)
		if err != nil {
			continue
		}
		if isIgnoredNativeWorkspace(res.home, realCwd) {
			continue
		}
		item.Cwd = realCwd
		item.Title = SanitizeConversationTitle(item.Title, item.ConversationID)
		item.Source = HistorySourceNative
		item.Origin = normalizeHistoryOrigin(item.Origin, HistoryOriginCLI)
		k := item.AgentID + "\x00" + item.ConversationID
		if exp := res.explicitTitles[k]; exp != "" {
			item.Title = exp
		}
		if prev, ok := dedup[k]; ok {
			archived := prev.Archived || item.Archived
			if item.UpdatedAt > prev.UpdatedAt {
				if item.Title == "" {
					item.Title = prev.Title
				}
				if item.Origin == "" {
					item.Origin = prev.Origin
				}
				item.Archived = archived
				dedup[k] = item
			} else {
				if prev.Title == "" && item.Title != "" {
					prev.Title = item.Title
				}
				if prev.Origin == "" && item.Origin != "" {
					prev.Origin = item.Origin
				}
				prev.Archived = archived
				dedup[k] = prev
			}
			if exp := res.explicitTitles[k]; exp != "" {
				cur := dedup[k]
				cur.Title = exp
				dedup[k] = cur
			}
		} else {
			dedup[k] = item
		}
	}

	out := make([]protocol.AgentHistoryItem, 0, len(dedup))
	for _, item := range dedup {
		out = append(out, item)
	}
	sortHistoryItems(out)
	if filterAgent == "" {
		out = capHistoryBalanced(out, limit)
	} else if len(out) > limit {
		out = CapHistoryPreservingArchive(out, limit)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func scanNativeHome(home string, wantWorkspaces, wantSessions bool) *nativeDiscoveryResult {
	return scanNativeHomeForAgent(home, "", wantWorkspaces, wantSessions, wantSessions)
}

func scanNativeHomeForAgent(home, filterAgent string, wantWorkspaces, wantSessions, includeArchived bool) *nativeDiscoveryResult {
	res := newNativeDiscoveryResult()
	res.home = strings.TrimSpace(home)
	agent := strings.ToLower(strings.TrimSpace(filterAgent))
	scanAll := wantWorkspaces || agent == ""
	if err := withConsoleUserImpersonation(func() error {
		if canonHome, ok := canonicalExistingDir(home); ok {
			res.home = canonHome
		}
		if scanAll || agent == KindClaude {
			scanClaudeMetadata(home, res, wantWorkspaces, wantSessions)
		}
		if scanAll || agent == KindCodex {
			scanCodexMetadata(home, res, wantWorkspaces, wantSessions, includeArchived)
		}
		if scanAll || agent == KindAgy {
			scanAntigravityMetadata(home, res, wantWorkspaces, wantSessions, includeArchived)
		}
		if scanAll || agent == KindGrok {
			scanGrokMetadata(home, res, wantWorkspaces, wantSessions)
		}
		if scanAll || agent == KindDeepSeek {
			scanDeepSeekMetadata(home, res, wantWorkspaces, wantSessions)
		}
		return nil
	}); err != nil {
		return newNativeDiscoveryResult()
	}
	return res
}

var nativeAgentStateDirNames = []string{
	".codex",
	".claude",
	".gemini",
	".grok",
	".dsh",
	".deepseek",
	".antigravity",
}

// isIgnoredNativeWorkspace filters non-project locations that Agent CLIs write
// into metadata: the user's own home directory, hidden CLI state directories,
// and Claude Desktop scratch workspaces. These are never project workspaces
// even though they can appear in config, session, or history records. Both
// inputs are expected to be cleaned absolute paths; callers canonicalize them
// while already running under console-user impersonation.
func isIgnoredNativeWorkspace(home, rawPath string) bool {
	home = strings.TrimSpace(stripWindowsVerbatimPrefix(home))
	target := strings.TrimSpace(stripWindowsVerbatimPrefix(rawPath))
	if home == "" || target == "" {
		return false
	}
	if pathDedupKey(home) == pathDedupKey(target) {
		return true
	}
	for _, name := range nativeAgentStateDirNames {
		if isPathWithinRootForOS(runtime.GOOS, filepath.Join(home, name), target) {
			return true
		}
	}
	normalized := strings.ReplaceAll(target, `\`, "/")
	for _, part := range strings.Split(normalized, "/") {
		if strings.EqualFold(part, "scratch-workspaces") {
			return true
		}
	}
	return false
}

func canonicalNativeHome(home string) string {
	home = strings.TrimSpace(home)
	if home == "" {
		return ""
	}
	resolved := stripWindowsVerbatimPrefix(home)
	_ = withConsoleUserImpersonation(func() error {
		if canon, ok := canonicalExistingDir(home); ok {
			resolved = canon
		}
		return nil
	})
	return resolved
}

type claudeNativeSession struct {
	cwd       string
	title     string
	updatedAt int64
}

func scanClaudeMetadata(home string, res *nativeDiscoveryResult, wantWorkspaces, wantSessions bool) {
	if wantWorkspaces {
		for _, claudeJSON := range []string{
			filepath.Join(home, ".claude.json"),
			filepath.Join(home, ".claude", ".claude.json"),
		} {
			scanClaudeProjectsJSON(claudeJSON, res)
		}
	}

	sessions := make(map[string]*claudeNativeSession)

	historyPath := filepath.Join(home, ".claude", "history.jsonl")
	if data, err := readBoundedTail(historyPath, maxNativeJSONLFileBytes); err == nil {
		scanLinesSkippingOversized(data, 512*1024, func(line []byte) {
			if len(line) == 0 || line[0] != '{' {
				return
			}
			var row struct {
				Project   string          `json:"project"`
				SessionID string          `json:"sessionId"`
				Display   string          `json:"display"`
				Timestamp json.RawMessage `json:"timestamp"`
			}
			if err := json.Unmarshal(line, &row); err != nil {
				return
			}
			proj := strings.TrimSpace(row.Project)
			sid := strings.TrimSpace(row.SessionID)
			ts := parseFlexibleTimestamp(row.Timestamp)
			if wantWorkspaces && proj != "" {
				res.addWorkspace(proj, KindClaude, sid, ts)
			}
			if wantSessions && sid != "" && proj != "" {
				cur, ok := sessions[sid]
				if !ok {
					cur = &claudeNativeSession{}
					sessions[sid] = cur
				}
				if ts >= cur.updatedAt {
					cur.updatedAt = ts
					cur.cwd = proj
				}
				if cur.title == "" {
					cur.title = SanitizeConversationTitle(row.Display, sid)
				}
			}
		})
	}

	// Bounded fallback scan of ~/.claude/projects/<encoded>/*.jsonl headers for
	// workspaces/sessions not yet captured in history.jsonl.
	scanClaudeProjectSessionHeaders(filepath.Join(home, ".claude", "projects"), res, sessions, wantWorkspaces, wantSessions)

	if wantSessions {
		for sid, s := range sessions {
			if s.cwd == "" {
				continue
			}
			res.sessions = append(res.sessions, protocol.AgentHistoryItem{
				AgentID:        KindClaude,
				Cwd:            s.cwd,
				ConversationID: sid,
				Title:          s.title,
				UpdatedAt:      s.updatedAt,
				Source:         HistorySourceNative,
				Origin:         HistoryOriginCLI,
			})
		}
	}
}

func scanClaudeProjectsJSON(path string, res *nativeDiscoveryResult) {
	data, err := readBoundedHead(path, maxNativeJSONFileBytes)
	if err != nil || len(data) == 0 {
		return
	}
	var doc struct {
		Projects map[string]json.RawMessage `json:"projects"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return
	}
	for projPath := range doc.Projects {
		res.addWorkspace(projPath, KindClaude, "", 0)
	}
}

func scanClaudeProjectSessionHeaders(
	projectsDir string,
	res *nativeDiscoveryResult,
	known map[string]*claudeNativeSession,
	wantWorkspaces, wantSessions bool,
) {
	dirEntries, err := os.ReadDir(projectsDir)
	if err != nil {
		return
	}
	type dirCandidate struct {
		path  string
		name  string
		mtime int64
	}
	var dirs []dirCandidate
	for _, de := range dirEntries {
		if !de.IsDir() {
			continue
		}
		var mtime int64
		if info, iErr := de.Info(); iErr == nil {
			mtime = info.ModTime().Unix()
		}
		dirs = append(dirs, dirCandidate{
			path:  filepath.Join(projectsDir, de.Name()),
			name:  de.Name(),
			mtime: mtime,
		})
	}
	sort.Slice(dirs, func(i, j int) bool {
		if dirs[i].mtime != dirs[j].mtime {
			return dirs[i].mtime > dirs[j].mtime
		}
		return dirs[i].name < dirs[j].name
	})
	if len(dirs) > maxClaudeProjectDirsScan {
		dirs = dirs[:maxClaudeProjectDirsScan]
	}

	type fileCandidate struct {
		path  string
		mtime int64
	}
	var files []fileCandidate
	for _, d := range dirs {
		entries, err := os.ReadDir(d.path)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".jsonl") {
				continue
			}
			if strings.HasPrefix(strings.ToLower(name), "agent-") {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			files = append(files, fileCandidate{
				path:  filepath.Join(d.path, name),
				mtime: info.ModTime().Unix(),
			})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mtime > files[j].mtime })
	if len(files) > maxNativeSessionScanFiles {
		files = files[:maxNativeSessionScanFiles]
	}

	for _, f := range files {
		var cwd, sid, summaryTitle, userTitle, slugTitle string
		var ts int64
		var isSidechain bool
		scanBoundedHeadLines(f.path, maxNativeSessionFileBytes, 12, func(line []byte) bool {
			if len(line) == 0 || line[0] != '{' {
				return true
			}
			var hdr struct {
				Type        string          `json:"type"`
				IsSidechain bool            `json:"isSidechain"`
				IsMeta      bool            `json:"isMeta"`
				Cwd         string          `json:"cwd"`
				SessionID   string          `json:"sessionId"`
				Summary     string          `json:"summary"`
				Slug        string          `json:"slug"`
				Timestamp   json.RawMessage `json:"timestamp"`
				Message     *struct {
					Role    string `json:"role"`
					Content any    `json:"content"`
				} `json:"message"`
			}
			if err := json.Unmarshal(line, &hdr); err != nil {
				return true
			}
			if hdr.IsSidechain {
				isSidechain = true
				return false
			}
			if cwd == "" && strings.TrimSpace(hdr.Cwd) != "" {
				cwd = strings.TrimSpace(hdr.Cwd)
			}
			if sid == "" && strings.TrimSpace(hdr.SessionID) != "" {
				sid = strings.TrimSpace(hdr.SessionID)
			}
			if summaryTitle == "" {
				summaryTitle = SanitizeConversationTitle(hdr.Summary, sid)
			}
			if slugTitle == "" {
				slugTitle = SanitizeConversationTitle(hdr.Slug, sid)
			}
			if userTitle == "" && !hdr.IsMeta && hdr.Message != nil &&
				(strings.EqualFold(hdr.Type, "user") || strings.EqualFold(hdr.Message.Role, "user")) {
				if candidate := extractClaudePromptFallbackTitle(hdr.Message.Content, sid); candidate != "" {
					userTitle = candidate
				}
			}
			if parsed := parseFlexibleTimestamp(hdr.Timestamp); parsed > ts {
				ts = parsed
			}
			return cwd == "" || sid == "" || (summaryTitle == "" && userTitle == "")
		})
		if isSidechain {
			continue
		}
		title := summaryTitle
		if title == "" {
			title = userTitle
		}
		if title == "" {
			title = slugTitle
		}
		if f.mtime > ts {
			ts = f.mtime
		}
		if sid == "" {
			sid = strings.TrimSuffix(filepath.Base(f.path), ".jsonl")
		}
		if cwd == "" {
			continue
		}
		if wantWorkspaces {
			res.addWorkspace(cwd, KindClaude, sid, ts)
		}
		if wantSessions && sid != "" {
			if prev, exists := known[sid]; !exists {
				known[sid] = &claudeNativeSession{cwd: cwd, title: title, updatedAt: ts}
			} else {
				if prev.cwd == "" {
					prev.cwd = cwd
				}
				if prev.title == "" && title != "" {
					prev.title = title
				}
				if ts > prev.updatedAt {
					prev.updatedAt = ts
				}
			}
		}
	}
}

func extractClaudePromptFallbackTitle(content any, convID string) string {
	text := strings.TrimSpace(extractContentText(content))
	if text == "" {
		return ""
	}
	lower := strings.ToLower(text)
	if strings.HasPrefix(lower, "<local-command-") ||
		strings.HasPrefix(lower, "<command-name>") ||
		strings.HasPrefix(lower, "<system-reminder>") {
		return ""
	}
	return SanitizeConversationTitle(text, convID)
}

func scanAntigravityGeminiWorkspaces(home string, res *nativeDiscoveryResult) {
	// Gemini CLI projects.json ({"projects": {"<abs_path>": "..."}})
	if data, err := readBoundedHead(filepath.Join(home, ".gemini", "projects.json"), maxNativeJSONFileBytes); err == nil && len(data) > 0 {
		var doc struct {
			Projects map[string]json.RawMessage `json:"projects"`
		}
		if err := json.Unmarshal(data, &doc); err == nil {
			for p := range doc.Projects {
				res.addWorkspace(p, KindGemini, "", 0)
			}
		}
	}

	// Antigravity safe workspace configs if present (fail-quiet, zero secrets).
	for _, cfgPath := range []string{
		filepath.Join(home, ".gemini", "antigravity", "workspaces.json"),
		filepath.Join(home, ".gemini", "antigravity", "projects.json"),
		filepath.Join(home, ".antigravity", "workspaces.json"),
	} {
		data, err := readBoundedHead(cfgPath, maxNativeJSONFileBytes)
		if err != nil || len(data) == 0 {
			continue
		}
		var doc struct {
			Workspaces []string                   `json:"workspaces"`
			Roots      []string                   `json:"roots"`
			RootPaths  []string                   `json:"rootPaths"`
			Projects   map[string]json.RawMessage `json:"projects"`
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			continue
		}
		for _, p := range doc.Workspaces {
			res.addWorkspace(p, KindAgy, "", 0)
		}
		for _, p := range doc.Roots {
			res.addWorkspace(p, KindAgy, "", 0)
		}
		for _, p := range doc.RootPaths {
			res.addWorkspace(p, KindAgy, "", 0)
		}
		for p := range doc.Projects {
			res.addWorkspace(p, KindAgy, "", 0)
		}
	}
}

func effectiveUserHomeDir() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" && (winlock.IsRunningAsSystem() || winlock.IsSystemProfileDir(home)) {
		if activeHome, err := winlock.ActiveConsoleUserHomeDir(); err == nil && strings.TrimSpace(activeHome) != "" {
			return strings.TrimSpace(activeHome)
		}
		return ""
	}
	return strings.TrimSpace(home)
}

func canonicalExistingDir(raw string) (string, bool) {
	trimmed := stripWindowsVerbatimPrefix(strings.TrimSpace(raw))
	if trimmed == "" || strings.ContainsRune(trimmed, 0) || isWindowsUNCPath(trimmed) || !filepath.IsAbs(trimmed) {
		return "", false
	}
	cleaned := filepath.Clean(trimmed)
	if isWindowsUNCPath(cleaned) || winlock.RejectReparsePointPath(cleaned) != nil {
		return "", false
	}
	info, err := os.Stat(cleaned)
	if err != nil || !info.IsDir() {
		return "", false
	}
	if realPath, err := filepath.EvalSymlinks(cleaned); err == nil {
		cleaned = filepath.Clean(stripWindowsVerbatimPrefix(realPath))
		if isWindowsUNCPath(cleaned) || winlock.RejectReparsePointPath(cleaned) != nil {
			return "", false
		}
	}
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = filepath.Clean(stripWindowsVerbatimPrefix(abs))
	}
	if isWindowsUNCPath(cleaned) || winlock.RejectReparsePointPath(cleaned) != nil {
		return "", false
	}
	return stripWindowsVerbatimPrefix(cleaned), true
}

func readBoundedHead(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxBytes))
}

func scanBoundedHeadLines(path string, maxBytes int64, maxLines int, fn func(line []byte) bool) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	var reader io.Reader = io.LimitReader(f, maxBytes)
	if isZstdPath(path) {
		compressedLimit := max(maxBytes, int64(zstdHeaderCompressedBytes))
		reader = io.LimitReader(f, compressedLimit)
		dec, err := newZstdReader(reader)
		if err != nil {
			return
		}
		defer dec.Close()
		reader = io.LimitReader(dec, maxBytes)
	}
	scanBoundedHeadLinesReader(reader, maxLines, fn)
}

func scanBoundedHeadLinesReader(r io.Reader, maxLines int, fn func(line []byte) bool) {
	br := bufio.NewReaderSize(r, 32*1024)
	for i := 0; i < maxLines; i++ {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			if !fn(trimmed) {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func readBoundedTail(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if size <= maxBytes {
		return io.ReadAll(io.LimitReader(f, maxBytes))
	}
	if _, err := f.Seek(size-maxBytes, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return nil, err
	}
	// Drop leading partial line when seeking into the middle of a JSONL file.
	if nl := bytes.IndexByte(data, '\n'); nl >= 0 && nl+1 < len(data) {
		return data[nl+1:], nil
	}
	return data, nil
}

func parseFlexibleTimestamp(raw json.RawMessage) int64 {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return 0
		}
		return parseTimestampString(s)
	}
	var f float64
	if err := json.Unmarshal(trimmed, &f); err == nil && f > 0 {
		return normalizeUnixSeconds(int64(f))
	}
	return 0
}

func normalizeUnixSeconds(ts int64) int64 {
	if ts <= 0 {
		return 0
	}
	// Convert millisecond or microsecond/nanosecond timestamps down to Unix seconds.
	for ts >= 1_000_000_000_000 {
		ts /= 1000
	}
	return ts
}
