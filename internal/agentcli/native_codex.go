package agentcli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

type codexIndexMeta struct {
	title     string
	updatedAt int64
	cwd       string
}

func isCodexSessionFile(path string) bool {
	lower := strings.ToLower(strings.TrimSpace(path))
	return strings.HasSuffix(lower, ".jsonl") || strings.HasSuffix(lower, ".jsonl.zst")
}

func scanCodexMetadata(home string, res *nativeDiscoveryResult, wantWorkspaces, wantSessions, includeArchived bool) {
	codexDir := filepath.Join(home, ".codex")
	if wantWorkspaces {
		scanCodexGlobalState(filepath.Join(codexDir, ".codex-global-state.json"), res)
	}

	includeArchived = includeArchived && wantSessions
	indexByID := make(map[string]codexIndexMeta)
	if data, err := readBoundedTail(filepath.Join(codexDir, "session_index.jsonl"), maxNativeJSONLFileBytes); err == nil {
		scanLinesSkippingOversized(data, 512*1024, func(line []byte) {
			if len(line) == 0 || line[0] != '{' {
				return
			}
			var row struct {
				ID         string          `json:"id"`
				ThreadID   string          `json:"thread_id"`
				ThreadName string          `json:"thread_name"`
				Title      string          `json:"title"`
				Cwd        string          `json:"cwd"`
				UpdatedAt  json.RawMessage `json:"updated_at"`
			}
			if err := json.Unmarshal(line, &row); err != nil {
				return
			}
			id := strings.TrimSpace(row.ID)
			if id == "" {
				id = strings.TrimSpace(row.ThreadID)
			}
			if id == "" {
				return
			}
			title := SanitizeConversationTitle(row.ThreadName, id)
			if title == "" {
				title = SanitizeConversationTitle(row.Title, id)
			}
			ts := parseFlexibleTimestamp(row.UpdatedAt)
			cwd := strings.TrimSpace(row.Cwd)
			prev := indexByID[id]
			if ts >= prev.updatedAt {
				prev.updatedAt = ts
			}
			if title != "" {
				prev.title = title
			}
			if cwd != "" {
				prev.cwd = cwd
			}
			indexByID[id] = prev
		})
	}

	seenFromFiles := make(map[string]bool)
	archivedIDs := make(map[string]bool)
	scanCodexStateSQLite(codexDir, seenFromFiles, archivedIDs, res, wantWorkspaces, wantSessions, includeArchived)
	scanCodexSessionHeaders(filepath.Join(codexDir, "sessions"), indexByID, seenFromFiles, archivedIDs, res, wantWorkspaces, wantSessions, false)
	if includeArchived {
		scanCodexSessionHeaders(filepath.Join(codexDir, "archived_sessions"), indexByID, seenFromFiles, archivedIDs, res, wantWorkspaces, wantSessions, true)
	} else if wantSessions || wantWorkspaces {
		scanCodexSessionHeaders(filepath.Join(codexDir, "archived_sessions"), indexByID, seenFromFiles, archivedIDs, res, false, false, true)
	}

	for id, meta := range indexByID {
		if seenFromFiles[id] || archivedIDs[id] || meta.cwd == "" {
			continue
		}
		if wantWorkspaces {
			res.addWorkspace(meta.cwd, KindCodex, id, meta.updatedAt)
		}
		if wantSessions {
			res.sessions = append(res.sessions, protocol.AgentHistoryItem{
				AgentID:        KindCodex,
				Cwd:            meta.cwd,
				ConversationID: id,
				Title:          meta.title,
				UpdatedAt:      meta.updatedAt,
				Source:         HistorySourceNative,
				Origin:         HistoryOriginCLI,
			})
		}
	}
}

func scanCodexGlobalState(path string, res *nativeDiscoveryResult) {
	data, err := readBoundedHead(path, maxNativeJSONFileBytes)
	if err != nil || len(data) == 0 {
		return
	}
	var state map[string]json.RawMessage
	if err := json.Unmarshal(data, &state); err != nil {
		return
	}
	type localProject struct {
		RootPaths []string        `json:"rootPaths"`
		RootPath  string          `json:"rootPath"`
		Path      string          `json:"path"`
		UpdatedAt json.RawMessage `json:"updatedAt"`
	}
	addProject := func(lp localProject) {
		ts := parseFlexibleTimestamp(lp.UpdatedAt)
		for _, p := range lp.RootPaths {
			res.addWorkspace(p, KindCodex, "", ts)
		}
		if lp.RootPath != "" {
			res.addWorkspace(lp.RootPath, KindCodex, "", ts)
		}
		if lp.Path != "" {
			res.addWorkspace(lp.Path, KindCodex, "", ts)
		}
	}
	addRoots := func(raw json.RawMessage) {
		for _, root := range decodeCodexRootList(raw) {
			res.addWorkspace(root, KindCodex, "", 0)
		}
	}
	addLocalProjects := func(raw json.RawMessage) {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return
		}
		switch trimmed[0] {
		case '{':
			var byID map[string]localProject
			if err := json.Unmarshal(trimmed, &byID); err == nil {
				for _, lp := range byID {
					addProject(lp)
				}
			}
		case '[':
			var list []localProject
			if err := json.Unmarshal(trimmed, &list); err == nil {
				for _, lp := range list {
					addProject(lp)
				}
			}
		}
	}

	for key, raw := range state {
		switch key {
		case "local-projects":
			addLocalProjects(raw)
		case "electron-saved-workspace-roots", "active-workspace-roots":
			addRoots(raw)
			continue
		}
		const ownerPrefix = "electron-owner-value:"
		if !strings.HasPrefix(key, ownerPrefix) {
			continue
		}
		scopedKey := strings.TrimPrefix(key, ownerPrefix)
		switch {
		case strings.HasPrefix(scopedKey, "electron-saved-workspace-roots:"),
			strings.HasPrefix(scopedKey, "active-workspace-roots:"):
			addRoots(raw)
		case strings.HasPrefix(scopedKey, "local-projects:"):
			addLocalProjects(raw)
		}
	}
}

func decodeCodexRootList(raw json.RawMessage) []string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	switch trimmed[0] {
	case '"':
		var single string
		if err := json.Unmarshal(trimmed, &single); err == nil {
			return []string{single}
		}
	case '[':
		var list []string
		if err := json.Unmarshal(trimmed, &list); err == nil {
			return list
		}
	}
	return nil
}

func scanCodexSessionHeaders(
	sessionsDir string,
	indexByID map[string]codexIndexMeta,
	seenFromFiles map[string]bool,
	archivedIDs map[string]bool,
	res *nativeDiscoveryResult,
	wantWorkspaces, wantSessions, archived bool,
) {
	info, err := os.Stat(sessionsDir)
	if err != nil || !info.IsDir() {
		return
	}
	type fileCandidate struct {
		path  string
		mtime int64
	}
	var files []fileCandidate
	_ = filepath.WalkDir(sessionsDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() || !isCodexSessionFile(d.Name()) {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		files = append(files, fileCandidate{path: path, mtime: fi.ModTime().Unix()})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].mtime > files[j].mtime })
	if len(files) > maxNativeSessionScanFiles {
		files = files[:maxNativeSessionScanFiles]
	}

	for _, f := range files {
		var id, cwd, sourceRaw string
		var ts int64
		scanBoundedHeadLines(f.path, maxNativeSessionFileBytes, 12, func(line []byte) bool {
			if len(line) == 0 || line[0] != '{' {
				return true
			}
			var env struct {
				Timestamp json.RawMessage `json:"timestamp"`
				Type      string          `json:"type"`
				Payload   struct {
					ID                    string          `json:"id"`
					SessionID             string          `json:"session_id"`
					Cwd                   string          `json:"cwd"`
					Source                json.RawMessage `json:"source"`
					Timestamp             json.RawMessage `json:"timestamp"`
					RuntimeWorkspaceRoots []string        `json:"runtime_workspace_roots"`
				} `json:"payload"`
			}
			if err := json.Unmarshal(line, &env); err != nil {
				return true
			}
			evType := strings.ToLower(strings.TrimSpace(env.Type))
			isSessionMeta := evType == "session_meta"
			if isSessionMeta {
				if v := strings.TrimSpace(env.Payload.ID); v != "" {
					id = v
				} else if v := strings.TrimSpace(env.Payload.SessionID); v != "" {
					id = v
				}
				if rawSrc := bytes.TrimSpace(env.Payload.Source); len(rawSrc) > 0 {
					var strSrc string
					if err := json.Unmarshal(rawSrc, &strSrc); err == nil {
						sourceRaw = strings.TrimSpace(strSrc)
					} else {
						sourceRaw = string(rawSrc)
					}
				}
			} else if id == "" {
				if v := strings.TrimSpace(env.Payload.SessionID); v != "" {
					id = v
				} else if evType == "" {
					if v := strings.TrimSpace(env.Payload.ID); v != "" {
						id = v
					}
				}
			}
			if v := strings.TrimSpace(env.Payload.Cwd); v != "" && (cwd == "" || isSessionMeta) {
				cwd = v
			}
			if len(env.Payload.RuntimeWorkspaceRoots) > 0 {
				if cwd == "" {
					cwd = strings.TrimSpace(env.Payload.RuntimeWorkspaceRoots[0])
				}
			}
			if parsed := parseFlexibleTimestamp(env.Payload.Timestamp); parsed > ts {
				ts = parsed
			}
			if parsed := parseFlexibleTimestamp(env.Timestamp); parsed > ts {
				ts = parsed
			}
			return id == "" || cwd == ""
		})
		if id == "" && cwd == "" {
			continue
		}
		if isCodexSubagentSource(sourceRaw) {
			if id != "" {
				seenFromFiles[id] = true
			}
			continue
		}
		if id != "" && seenFromFiles[id] {
			continue
		}
		if f.mtime > ts {
			ts = f.mtime
		}
		var title string
		if meta, ok := indexByID[id]; ok {
			if meta.title != "" {
				title = meta.title
			}
			if meta.updatedAt > ts {
				ts = meta.updatedAt
			}
			if cwd == "" {
				cwd = meta.cwd
			}
		}
		if archived {
			if id != "" {
				archivedIDs[id] = true
				seenFromFiles[id] = true
			}
			if wantSessions && id != "" && cwd != "" {
				res.sessions = append(res.sessions, protocol.AgentHistoryItem{
					AgentID:        KindCodex,
					Cwd:            cwd,
					ConversationID: id,
					Title:          title,
					UpdatedAt:      ts,
					Source:         HistorySourceNative,
					Origin:         classifyCodexOrigin(sourceRaw),
					Archived:       true,
				})
			}
			continue
		}
		if id != "" {
			seenFromFiles[id] = true
		}
		if wantWorkspaces {
			if cwd != "" {
				res.addWorkspace(cwd, KindCodex, id, ts)
			}
		}
		if wantSessions && id != "" && cwd != "" {
			res.sessions = append(res.sessions, protocol.AgentHistoryItem{
				AgentID:        KindCodex,
				Cwd:            cwd,
				ConversationID: id,
				Title:          title,
				UpdatedAt:      ts,
				Source:         HistorySourceNative,
				Origin:         classifyCodexOrigin(sourceRaw),
			})
		}
	}
}
