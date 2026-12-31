package agentcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	maxCodexStateThreadRows    = 1200
	maxCodexSQLiteHistoryItems = 1200
)

// findLatestCodexSQLite returns the highest-versioned "<prefix><N>.sqlite" file
// inside codexDir (for example state_5.sqlite over state_4.sqlite, or
// thread_history_1.sqlite).
func findLatestCodexSQLite(codexDir, prefix string) string {
	entries, err := os.ReadDir(codexDir)
	if err != nil {
		return ""
	}
	bestPath := ""
	bestNum := -1
	bestMtime := int64(-1)
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		name := de.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".sqlite") {
			continue
		}
		numPart := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".sqlite")
		num, err := strconv.Atoi(numPart)
		if err != nil || num < 0 {
			continue
		}
		fi, statErr := de.Info()
		mtime := int64(0)
		if statErr == nil {
			mtime = fi.ModTime().UnixNano()
		}
		if num > bestNum || (num == bestNum && mtime > bestMtime) {
			bestNum = num
			bestMtime = mtime
			bestPath = filepath.Join(codexDir, name)
		}
	}
	return bestPath
}

func isCodexSubagentSource(source string) bool {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, "{") {
		return true
	}
	return strings.EqualFold(trimmed, "subagent")
}

func classifyCodexOrigin(source string) string {
	lower := strings.ToLower(strings.TrimSpace(source))
	switch {
	case lower == "vscode",
		strings.HasPrefix(lower, "vscode"),
		lower == "app",
		lower == "desktop",
		lower == "electron",
		lower == "ide",
		strings.Contains(lower, "desktop"),
		strings.Contains(lower, "app-server"):
		return HistoryOriginClient
	default:
		return HistoryOriginCLI
	}
}

// scanCodexStateSQLite reads threads from Codex CLI/App's SQLite state store
// (~/.codex/state_<N>.sqlite), which is the authoritative index for both active
// Codex App ("vscode") sessions and migrated paginated CLI sessions whose
// legacy ~/.codex/sessions/*.jsonl rollout files were deleted.
func scanCodexStateSQLite(
	codexDir string,
	seenIDs map[string]bool,
	archivedIDs map[string]bool,
	res *nativeDiscoveryResult,
	wantWorkspaces, wantSessions, includeArchived bool,
) {
	dbPath := findLatestCodexSQLite(codexDir, "state_")
	if dbPath == "" {
		return
	}
	db, err := openReadOnlySQLite(dbPath)
	if err != nil {
		return
	}
	defer db.Close()

	if !sqliteTableHasColumn(db, "threads", "id") || !sqliteTableHasColumn(db, "threads", "cwd") {
		return
	}

	nameExpr := `''`
	if sqliteTableHasColumn(db, "threads", "name") {
		nameExpr = `COALESCE(name, '')`
	}
	titleExpr := `''`
	if sqliteTableHasColumn(db, "threads", "title") {
		titleExpr = `COALESCE(title, '')`
	}
	firstMsgExpr := `''`
	if sqliteTableHasColumn(db, "threads", "first_user_message") {
		firstMsgExpr = `COALESCE(first_user_message, '')`
	}
	sourceExpr := `''`
	if sqliteTableHasColumn(db, "threads", "source") {
		sourceExpr = `COALESCE(source, '')`
	}
	updatedExpr := `COALESCE(updated_at, 0)`
	orderExpr := `COALESCE(updated_at, 0)`
	if sqliteTableHasColumn(db, "threads", "updated_at_ms") {
		updatedExpr = `CASE WHEN COALESCE(updated_at_ms, 0) > 0 THEN updated_at_ms ELSE COALESCE(updated_at, 0) END`
		orderExpr = `CASE WHEN COALESCE(updated_at_ms, 0) > 0 THEN updated_at_ms ELSE COALESCE(updated_at, 0) * 1000 END`
	}
	whereParts := []string{`COALESCE(cwd, '') != ''`}
	hasArchivedColumn := sqliteTableHasColumn(db, "threads", "archived")
	archivedSelect := `0`
	if hasArchivedColumn {
		archivedSelect = `COALESCE(archived, 0)`
	}
	if sqliteTableHasColumn(db, "threads", "attached_thread_parent_id") {
		whereParts = append(whereParts, `COALESCE(attached_thread_parent_id, '') = ''`)
	}

	baseWhere := strings.Join(whereParts, " AND ")
	scanRows := func(archivedClause string, limit int) {
		query := `
			SELECT
				id,
				COALESCE(cwd, ''),
				` + nameExpr + `,
				` + titleExpr + `,
				` + firstMsgExpr + `,
				` + sourceExpr + `,
				` + updatedExpr + `,
				` + archivedSelect + `
			FROM threads
			WHERE ` + baseWhere + archivedClause + `
			ORDER BY ` + orderExpr + ` DESC
			LIMIT ?
		`
		rows, err := db.Query(query, limit)
		if err != nil {
			return
		}
		defer rows.Close()

		for rows.Next() {
			var id, cwd, name, title, firstMsg, source string
			var rawTS, rawArchived any
			if err := rows.Scan(&id, &cwd, &name, &title, &firstMsg, &source, &rawTS, &rawArchived); err != nil {
				continue
			}
			id = strings.TrimSpace(id)
			cwd = stripWindowsVerbatimPrefix(strings.TrimSpace(cwd))
			if id == "" || cwd == "" {
				continue
			}
			if isCodexSubagentSource(source) {
				seenIDs[id] = true
				continue
			}
			archived := sqliteBoolValue(rawArchived)
			if archived {
				archivedIDs[id] = true
			}
			seenIDs[id] = true
			if archived && !includeArchived {
				continue
			}
			ts := parseSQLiteTimestamp(rawTS)
			displayTitle := sanitizeHistoryTitle(name)
			if displayTitle == "" {
				displayTitle = sanitizeHistoryTitle(title)
			}
			if displayTitle == "" {
				displayTitle = sanitizeHistoryTitle(firstMsg)
			}
			origin := classifyCodexOrigin(source)
			if wantWorkspaces && !archived {
				res.addWorkspace(cwd, KindCodex, id, ts)
			}
			if wantSessions {
				res.sessions = append(res.sessions, protocol.AgentHistoryItem{
					AgentID:        KindCodex,
					Cwd:            cwd,
					ConversationID: id,
					Title:          displayTitle,
					UpdatedAt:      ts,
					Source:         HistorySourceNative,
					Origin:         origin,
					Archived:       archived,
				})
			}
		}
	}
	if hasArchivedColumn {
		scanRows(` AND COALESCE(archived, 0) = 0`, maxCodexStateThreadRows)
		scanRows(` AND COALESCE(archived, 0) != 0`, maxCodexStateThreadRows)
	} else {
		scanRows(``, maxCodexStateThreadRows)
	}
}

func sqliteBoolValue(raw any) bool {
	switch v := raw.(type) {
	case nil:
		return false
	case bool:
		return v
	case int64:
		return v != 0
	case int:
		return v != 0
	case float64:
		return v != 0
	case []byte:
		return parseSQLiteBoolString(string(v))
	case string:
		return parseSQLiteBoolString(v)
	default:
		return false
	}
}

func parseSQLiteBoolString(raw string) bool {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || s == "0" || s == "false" || s == "no" {
		return false
	}
	if s == "true" || s == "yes" {
		return true
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n != 0
	}
	return false
}

func codexSQLiteThreadAllowed(codexDir string, policy Policy, convID string) (allowed bool, found bool) {
	statePath := findLatestCodexSQLite(codexDir, "state_")
	if statePath == "" {
		return len(policy.AllowedRoots) == 0, false
	}
	db, err := openReadOnlySQLite(statePath)
	if err != nil {
		return false, false
	}
	defer db.Close()

	if !sqliteTableHasColumn(db, "threads", "id") || !sqliteTableHasColumn(db, "threads", "cwd") {
		return false, false
	}
	var cwd string
	if err := db.QueryRow(`SELECT COALESCE(cwd, '') FROM threads WHERE id = ? LIMIT 1`, convID).Scan(&cwd); err != nil {
		return false, false
	}
	cwd = stripWindowsVerbatimPrefix(strings.TrimSpace(cwd))
	if cwd == "" {
		return len(policy.AllowedRoots) == 0, true
	}
	if len(policy.AllowedRoots) == 0 {
		return true, true
	}
	_, err = ValidateWorkspaceDir(cwd, policy.AllowedRoots)
	return err == nil, true
}

// loadCodexSQLiteTranscript loads chat transcript items for migrated Codex
// CLI/App threads stored in ~/.codex/thread_history_<N>.sqlite, including live
// in-progress turn and tool states from thread_turns / thread_items.
func loadCodexSQLiteTranscript(home string, policy Policy, convID string) rawTranscriptLoad {
	codexDir := filepath.Join(home, ".codex")
	histPath := findLatestCodexSQLite(codexDir, "thread_history_")
	if histPath == "" {
		return rawTranscriptLoad{}
	}
	if len(policy.AllowedRoots) > 0 {
		allowed, found := codexSQLiteThreadAllowed(codexDir, policy, convID)
		if !found || !allowed {
			return rawTranscriptLoad{}
		}
	}
	db, err := openReadOnlySQLite(histPath)
	if err != nil {
		return rawTranscriptLoad{}
	}
	defer db.Close()

	if !sqliteTableHasColumn(db, "thread_items", "thread_id") || !sqliteTableHasColumn(db, "thread_items", "item_json") {
		return rawTranscriptLoad{}
	}

	var latestTurnID string
	var latestTurnActive bool
	var latestTurnStartedSec int64
	if sqliteTableHasColumn(db, "thread_turns", "thread_id") && sqliteTableHasColumn(db, "thread_turns", "status") {
		turnIDColExpr := `''`
		if sqliteTableHasColumn(db, "thread_turns", "turn_id") {
			turnIDColExpr = `COALESCE(turn_id, '')`
		}
		hasCompletedAtCol := sqliteTableHasColumn(db, "thread_turns", "completed_at")
		completedExpr := `NULL`
		if hasCompletedAtCol {
			completedExpr = `completed_at`
		}
		startedExpr := `0`
		if sqliteTableHasColumn(db, "thread_turns", "started_at") {
			startedExpr = `COALESCE(started_at, 0)`
		}
		orderExpr := `rowid DESC`
		if sqliteTableHasColumn(db, "thread_turns", "rollout_ordinal") {
			orderExpr = `rollout_ordinal DESC`
		}
		var tID, tStatus string
		var rawStarted, rawCompleted any
		qErr := db.QueryRow(`
			SELECT `+turnIDColExpr+`, COALESCE(status, ''), `+startedExpr+`, `+completedExpr+`
			FROM thread_turns
			WHERE thread_id = ?
			ORDER BY `+orderExpr+`
			LIMIT 1
		`, convID).Scan(&tID, &tStatus, &rawStarted, &rawCompleted)
		if qErr == nil {
			latestTurnID = strings.TrimSpace(tID)
			latestTurnStartedSec = parseSQLiteTimestamp(rawStarted)
			if isRunningToolStatus(tStatus) {
				latestTurnActive = true
			} else if hasCompletedAtCol && rawCompleted == nil && strings.TrimSpace(tStatus) != "" && !isTerminalToolStatus(tStatus) {
				latestTurnActive = true
			}
		}
	}

	turnIDExpr := `''`
	if sqliteTableHasColumn(db, "thread_items", "turn_id") {
		turnIDExpr = `COALESCE(turn_id, '')`
	}
	completedMsExpr := `0`
	hasCompletedMsCol := sqliteTableHasColumn(db, "thread_items", "completed_at_ms")
	if hasCompletedMsCol {
		completedMsExpr = `completed_at_ms`
	}

	type rawItem struct {
		turnID        string
		itemType      string
		itemJSON      string
		createdAtMs   int64
		ordinal       int64
		completedNull bool
	}
	rows, err := db.Query(`
		SELECT `+turnIDExpr+`, COALESCE(item_type, ''), COALESCE(item_json, ''), COALESCE(created_at_ms, 0), COALESCE(rollout_ordinal, 0), `+completedMsExpr+`
		FROM thread_items
		WHERE thread_id = ?
		ORDER BY rollout_ordinal DESC
		LIMIT ?
	`, convID, maxCodexSQLiteHistoryItems+1)
	if err != nil {
		return rawTranscriptLoad{}
	}
	defer rows.Close()

	items := make([]rawItem, 0, 64)
	for rows.Next() {
		var it rawItem
		var rawCompleted any
		if err := rows.Scan(&it.turnID, &it.itemType, &it.itemJSON, &it.createdAtMs, &it.ordinal, &rawCompleted); err != nil {
			continue
		}
		if hasCompletedMsCol {
			it.completedNull = rawCompleted == nil
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return rawTranscriptLoad{}
	}
	truncated := false
	if len(items) > maxCodexSQLiteHistoryItems {
		truncated = true
		items = items[:maxCodexSQLiteHistoryItems]
	}
	// Reverse DESC rows back into chronological ASC order.
	sort.Slice(items, func(i, j int) bool {
		return items[i].ordinal < items[j].ordinal
	})

	var msgs []protocol.AgentHistoryMessage
	var curAssistant *protocol.AgentHistoryMessage
	flushAssistant := func() {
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

	var latestItemSec int64
	hasRunningItemInLatestTurn := false

	for _, it := range items {
		ts := normalizeUnixSeconds(it.createdAtMs)
		if ts > latestItemSec {
			latestItemSec = ts
		}
		inLatestTurn := latestTurnID == "" || strings.TrimSpace(it.turnID) == latestTurnID

		var payload struct {
			Type                  string          `json:"type"`
			Text                  string          `json:"text"`
			Command               string          `json:"command"`
			AggregatedOutput      string          `json:"aggregatedOutput"`
			AggregatedOutputSnake string          `json:"aggregated_output"`
			Output                string          `json:"output"`
			Tool                  string          `json:"tool"`
			Server                string          `json:"server"`
			ToolName              string          `json:"tool_name"`
			Name                  string          `json:"name"`
			Status                string          `json:"status"`
			ExitCode              *int            `json:"exitCode"`
			ExitCodeSnake         *int            `json:"exit_code"`
			Query                 string          `json:"query"`
			Path                  string          `json:"path"`
			Prompt                string          `json:"prompt"`
			SavedPath             string          `json:"savedPath"`
			Arguments        map[string]any  `json:"arguments"`
			Result           any             `json:"result"`
			Error            any             `json:"error"`
			Action           map[string]any  `json:"action"`
			Content          json.RawMessage `json:"content"`
			Summary          json.RawMessage `json:"summary"`
			Changes          []struct {
				Path string `json:"path"`
				Diff string `json:"diff"`
			} `json:"changes"`
		}
		if err := json.Unmarshal([]byte(it.itemJSON), &payload); err != nil {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(it.itemType))
		if kind == "" {
			kind = strings.ToLower(strings.TrimSpace(payload.Type))
		}
		resolveToolStatus := func() string {
			defaultStatus := "success"
			if inLatestTurn && latestTurnActive && it.completedNull {
				defaultStatus = "running"
			}
			st := normalizeTranscriptToolStatus(payload.Status, defaultStatus)
			exitCode := payload.ExitCode
			if exitCode == nil {
				exitCode = payload.ExitCodeSnake
			}
			if st == "success" && exitCode != nil && *exitCode != 0 {
				st = "error"
			}
			if st == "success" && payload.Error != nil && hasErrorField(map[string]any{"error": payload.Error}) {
				st = "error"
			}
			if st == "running" && inLatestTurn {
				hasRunningItemInLatestTurn = true
			}
			return st
		}

		switch kind {
		case "usermessage", "user_message":
			txt := extractCodexMessageContent(payload.Content, true)
			if txt == "" {
				txt = filterCodexUserText(payload.Text)
			}
			if txt == "" {
				continue
			}
			flushAssistant()
			msgs = append(msgs, protocol.AgentHistoryMessage{
				Role:      "user",
				Text:      txt,
				Timestamp: ts,
			})
		case "agentmessage", "agent_message":
			txt := strings.TrimSpace(payload.Text)
			if txt == "" {
				txt = extractCodexMessageContent(payload.Content, false)
			}
			if txt == "" {
				continue
			}
			a := ensureAssistant(ts)
			a.Text = appendTranscriptSection(a.Text, txt, "\n\n", maxTranscriptMsgTextBytes*2)
		case "reasoning", "magpiereasoning", "magpie_reasoning":
			txt := extractCodexReasoningSummary(payload.Summary)
			if txt == "" {
				txt = extractCodexReasoningSummary(payload.Content)
			}
			if txt == "" {
				continue
			}
			a := ensureAssistant(ts)
			a.Thinking = appendTranscriptSection(a.Thinking, txt, "\n\n", maxTranscriptMsgThinkBytes)
		case "commandexecution", "command_execution":
			a := ensureAssistant(ts)
			outText := cleanHistoryToolOutput(payload.AggregatedOutput)
			if outText == "" {
				outText = cleanHistoryToolOutput(payload.AggregatedOutputSnake)
			}
			if outText == "" {
				outText = cleanHistoryToolOutput(payload.Output)
			}
			appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
				Name:    "shell",
				Summary: truncateUTF8Transcript(sanitizeHistoryTitle(payload.Command), maxTranscriptToolSumBytes),
				Output:  truncateUTF8Transcript(outText, maxTranscriptToolOutBytes),
				Status:  resolveToolStatus(),
			})
		case "filechange", "file_change":
			a := ensureAssistant(ts)
			st := resolveToolStatus()
			if len(payload.Changes) == 0 {
				appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
					Name:   "file_change",
					Status: st,
				})
			} else {
				limit := min(len(payload.Changes), maxPatchToolEntriesPerCall)
				for idx := 0; idx < limit; idx++ {
					ch := payload.Changes[idx]
					p := strings.TrimSpace(ch.Path)
					if p == "" {
						continue
					}
					appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
						Name:    "file_change",
						Summary: truncateUTF8Transcript(p, maxTranscriptToolSumBytes),
						Output:  truncateUTF8Transcript(cleanHistoryToolOutput(ch.Diff), maxTranscriptToolOutBytes),
						Status:  st,
					})
				}
			}
		case "mcptoolcall", "mcp_tool_call", "functioncall", "function_call", "dynamictoolcall", "dynamic_tool_call":
			name := strings.TrimSpace(payload.Tool)
			if name == "" {
				name = strings.TrimSpace(payload.ToolName)
			}
			if name == "" {
				name = strings.TrimSpace(payload.Name)
			}
			if name == "" {
				name = "tool"
			}
			a := ensureAssistant(ts)
			outText := cleanHistoryToolOutput(extractContentText(payload.Result))
			if outText == "" && payload.Error != nil {
				outText = cleanHistoryToolOutput(extractContentText(payload.Error))
			}
			appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
				Name:    name,
				Summary: summarizeToolArgsMap(payload.Arguments),
				Output:  truncateUTF8Transcript(outText, maxTranscriptToolOutBytes),
				Status:  resolveToolStatus(),
			})
		case "websearch", "web_search":
			a := ensureAssistant(ts)
			q := strings.TrimSpace(payload.Query)
			if q == "" && payload.Action != nil {
				q = strings.TrimSpace(getString(payload.Action, "query", "url", "pattern"))
			}
			appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
				Name:    "web_search",
				Summary: truncateUTF8Transcript(sanitizeHistoryTitle(q), maxTranscriptToolSumBytes),
				Status:  resolveToolStatus(),
			})
		case "imageview", "image_view":
			a := ensureAssistant(ts)
			appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
				Name:    "view_image",
				Summary: truncateUTF8Transcript(strings.TrimSpace(payload.Path), maxTranscriptToolSumBytes),
				Status:  "success",
			})
		case "collabagenttoolcall", "collab_agent_tool_call":
			a := ensureAssistant(ts)
			name := strings.TrimSpace(payload.Tool)
			if name == "" {
				name = "subagent"
			}
			appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
				Name:    name,
				Summary: truncateUTF8Transcript(sanitizeHistoryTitle(payload.Prompt), maxTranscriptToolSumBytes),
				Status:  resolveToolStatus(),
			})
		case "imagegeneration", "image_generation":
			a := ensureAssistant(ts)
			appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
				Name:    "image_generation",
				Summary: truncateUTF8Transcript(strings.TrimSpace(payload.SavedPath), maxTranscriptToolSumBytes),
				Status:  resolveToolStatus(),
			})
		}
	}
	flushAssistant()

	latestActivity := maxUnixTime(unixSecToTime(latestTurnStartedSec), unixSecToTime(latestItemSec))
	if latestActivity.IsZero() {
		latestActivity = sqliteModTimeWithWAL(histPath)
	}
	active := (latestTurnActive || hasRunningItemInLatestTurn) && isRecentForWindow(latestActivity, transcriptExplicitActiveMaxAge)
	msgs, active = finalizeTranscriptActiveState(msgs, active)
	return rawTranscriptLoad{
		messages:      msgs,
		fileTruncated: truncated,
		inProgress:    active,
		latestTS:      max(latestTurnStartedSec, max(latestItemSec, latestTranscriptTimestamp(msgs))),
	}
}
