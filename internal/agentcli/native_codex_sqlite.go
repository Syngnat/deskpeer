package agentcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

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

	if !sqliteTableHasColumnCached(db, dbPath, "threads", "id") || !sqliteTableHasColumnCached(db, dbPath, "threads", "cwd") {
		return
	}

	nameExpr := `''`
	if sqliteTableHasColumnCached(db, dbPath, "threads", "name") {
		nameExpr = `COALESCE(name, '')`
	}
	titleExpr := `''`
	if sqliteTableHasColumnCached(db, dbPath, "threads", "title") {
		titleExpr = `COALESCE(title, '')`
	}
	firstMsgExpr := `''`
	if sqliteTableHasColumnCached(db, dbPath, "threads", "first_user_message") {
		firstMsgExpr = `COALESCE(first_user_message, '')`
	}
	sourceExpr := `''`
	if sqliteTableHasColumnCached(db, dbPath, "threads", "source") {
		sourceExpr = `COALESCE(source, '')`
	}
	updatedExpr := `COALESCE(updated_at, 0)`
	orderExpr := `COALESCE(updated_at, 0)`
	if sqliteTableHasColumnCached(db, dbPath, "threads", "updated_at_ms") {
		updatedExpr = `CASE WHEN COALESCE(updated_at_ms, 0) > 0 THEN updated_at_ms ELSE COALESCE(updated_at, 0) END`
		orderExpr = `CASE WHEN COALESCE(updated_at_ms, 0) > 0 THEN updated_at_ms ELSE COALESCE(updated_at, 0) * 1000 END`
	}
	whereParts := []string{`COALESCE(cwd, '') != ''`}
	hasArchivedColumn := sqliteTableHasColumnCached(db, dbPath, "threads", "archived")
	archivedSelect := `0`
	if hasArchivedColumn {
		archivedSelect = `COALESCE(archived, 0)`
	}
	if sqliteTableHasColumnCached(db, dbPath, "threads", "attached_thread_parent_id") {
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
			displayTitle := SanitizeConversationTitle(name, id)
			if displayTitle == "" {
				displayTitle = SanitizeConversationTitle(title, id)
			}
			if displayTitle == "" {
				displayTitle = SanitizeConversationTitle(firstMsg, id)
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

	if !sqliteTableHasColumnCached(db, statePath, "threads", "id") || !sqliteTableHasColumnCached(db, statePath, "threads", "cwd") {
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

	if !sqliteTableHasColumnCached(db, histPath, "thread_items", "thread_id") || !sqliteTableHasColumnCached(db, histPath, "thread_items", "item_json") {
		return rawTranscriptLoad{}
	}

	var latestTurnID string
	var latestTurnActive bool
	var latestTurnTerminal bool
	var latestTurnFailed bool
	var latestTurnStartedSec int64
	var latestTurnCompletedSec int64
	if sqliteTableHasColumnCached(db, histPath, "thread_turns", "thread_id") && sqliteTableHasColumnCached(db, histPath, "thread_turns", "status") {
		turnIDColExpr := `''`
		if sqliteTableHasColumnCached(db, histPath, "thread_turns", "turn_id") {
			turnIDColExpr = `COALESCE(turn_id, '')`
		}
		hasCompletedAtCol := sqliteTableHasColumnCached(db, histPath, "thread_turns", "completed_at")
		completedExpr := `NULL`
		if hasCompletedAtCol {
			completedExpr = `completed_at`
		}
		startedExpr := `0`
		if sqliteTableHasColumnCached(db, histPath, "thread_turns", "started_at") {
			startedExpr = `COALESCE(started_at, 0)`
		}
		orderExpr := `rowid DESC`
		if sqliteTableHasColumnCached(db, histPath, "thread_turns", "rollout_ordinal") {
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
			latestTurnStartedSec = advanceLatestTranscriptTS(0, parseSQLiteTimestamp(rawStarted))
			completedNonNull := false
			if hasCompletedAtCol && rawCompleted != nil {
				latestTurnCompletedSec = advanceLatestTranscriptTS(0, parseSQLiteTimestamp(rawCompleted))
				switch v := rawCompleted.(type) {
				case string:
					completedNonNull = strings.TrimSpace(v) != ""
				case []byte:
					completedNonNull = strings.TrimSpace(string(v)) != ""
				case int64:
					completedNonNull = v > 0
				case float64:
					completedNonNull = v > 0
				default:
					completedNonNull = latestTurnCompletedSec > 0
				}
			}
			trimmedStatus := strings.TrimSpace(tStatus)
			if isTerminalToolStatus(trimmedStatus) || completedNonNull {
				latestTurnTerminal = true
				latestTurnActive = false
				latestTurnFailed = isErrorToolStatus(trimmedStatus) || strings.EqualFold(trimmedStatus, "interrupted")
			} else if isRunningToolStatus(trimmedStatus) {
				latestTurnActive = true
			} else if hasCompletedAtCol && !completedNonNull && trimmedStatus != "" {
				latestTurnActive = true
			}
		}
	}

	turnIDExpr := `''`
	if sqliteTableHasColumnCached(db, histPath, "thread_items", "turn_id") {
		turnIDExpr = `COALESCE(turn_id, '')`
	}
	itemIDExpr := `''`
	if sqliteTableHasColumnCached(db, histPath, "thread_items", "item_id") {
		itemIDExpr = `COALESCE(item_id, '')`
	}
	completedMsExpr := `0`
	hasCompletedMsCol := sqliteTableHasColumnCached(db, histPath, "thread_items", "completed_at_ms")
	if hasCompletedMsCol {
		completedMsExpr = `completed_at_ms`
	}

	type rawItem struct {
		turnID        string
		itemID        string
		itemType      string
		itemJSON      string
		createdAtMs   int64
		completedSec  int64
		ordinal       int64
		completedNull bool
	}

	cursorKey := codexSQLiteCursorKey{dbPath: filepath.Clean(histPath), convID: convID}
	cachedCursor, hasCursor := lookupCodexSQLiteCursor(cursorKey)
	useCursor := false
	items := make([]rawItem, 0, 64)

	if hasCursor && cachedCursor.settledBeforeOrdinal > 0 {
		incRows, qErr := db.Query(`
			SELECT `+turnIDExpr+`, `+itemIDExpr+`, COALESCE(item_type, ''), COALESCE(item_json, ''), COALESCE(created_at_ms, 0), COALESCE(rollout_ordinal, 0), `+completedMsExpr+`
			FROM thread_items
			WHERE thread_id = ? AND rollout_ordinal >= ?
			ORDER BY rollout_ordinal ASC
			LIMIT ?
		`, convID, cachedCursor.settledBeforeOrdinal, maxCodexSQLiteHistoryItems+1)
		if qErr == nil {
			for incRows.Next() {
				var it rawItem
				var rawCompleted any
				if err := incRows.Scan(&it.turnID, &it.itemID, &it.itemType, &it.itemJSON, &it.createdAtMs, &it.ordinal, &rawCompleted); err != nil {
					continue
				}
				if hasCompletedMsCol {
					it.completedNull = rawCompleted == nil
					if rawCompleted != nil {
						it.completedSec = advanceLatestTranscriptTS(0, parseSQLiteTimestamp(rawCompleted))
					}
				}
				items = append(items, it)
			}
			_ = incRows.Close()
			if len(items) > 0 && len(items) <= maxCodexSQLiteHistoryItems && items[len(items)-1].ordinal >= cachedCursor.lastMaxOrdinal {
				useCursor = true
			} else {
				items = items[:0]
			}
		}
	}

	truncated := false
	if !useCursor {
		rows, err := db.Query(`
			SELECT `+turnIDExpr+`, `+itemIDExpr+`, COALESCE(item_type, ''), COALESCE(item_json, ''), COALESCE(created_at_ms, 0), COALESCE(rollout_ordinal, 0), `+completedMsExpr+`
			FROM thread_items
			WHERE thread_id = ?
			ORDER BY rollout_ordinal DESC
			LIMIT ?
		`, convID, maxCodexSQLiteHistoryItems+1)
		if err != nil {
			return rawTranscriptLoad{}
		}
		defer rows.Close()

		for rows.Next() {
			var it rawItem
			var rawCompleted any
			if err := rows.Scan(&it.turnID, &it.itemID, &it.itemType, &it.itemJSON, &it.createdAtMs, &it.ordinal, &rawCompleted); err != nil {
				continue
			}
			if hasCompletedMsCol {
				it.completedNull = rawCompleted == nil
				if rawCompleted != nil {
					it.completedSec = advanceLatestTranscriptTS(0, parseSQLiteTimestamp(rawCompleted))
				}
			}
			items = append(items, it)
		}
		if len(items) == 0 {
			return rawTranscriptLoad{}
		}
		if len(items) > maxCodexSQLiteHistoryItems {
			truncated = true
			items = items[:maxCodexSQLiteHistoryItems]
		}
		// Reverse DESC rows back into chronological ASC order.
		sort.Slice(items, func(i, j int) bool {
			return items[i].ordinal < items[j].ordinal
		})
	}

	var ring boundedTranscriptMsgRing
	latestItemSec := int64(0)
	if useCursor {
		ring = cachedCursor.settledMsgs.clone()
		latestItemSec = cachedCursor.latestSettledSec
		truncated = ring.droppedPrefix > 0
	}
	var curAssistant *protocol.AgentHistoryMessage
	var settledRing boundedTranscriptMsgRing
	var settledBeforeOrdinal int64
	var latestSettledSec int64
	if useCursor {
		settledRing = cachedCursor.settledMsgs.clone()
		settledBeforeOrdinal = cachedCursor.settledBeforeOrdinal
		latestSettledSec = cachedCursor.latestSettledSec
	}

	flushAssistant := func() {
		if curAssistant == nil {
			return
		}
		curAssistant.Text = strings.TrimSpace(curAssistant.Text)
		curAssistant.Thinking = strings.TrimSpace(curAssistant.Thinking)
		finalizeAssistantHistoryBlocks(curAssistant)
		if curAssistant.Text != "" || curAssistant.Thinking != "" || len(curAssistant.Tools) > 0 {
			ring.append(*curAssistant)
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

	hasRunningItemInLatestTurn := false
	var maxSeenOrdinal int64

	for _, it := range items {
		if it.ordinal > maxSeenOrdinal {
			maxSeenOrdinal = it.ordinal
		}
		ts := normalizeUnixSeconds(it.createdAtMs)
		latestItemSec = advanceLatestTranscriptTS(latestItemSec, ts)
		latestItemSec = advanceLatestTranscriptTS(latestItemSec, it.completedSec)
		inLatestTurn := latestTurnID == "" || strings.TrimSpace(it.turnID) == latestTurnID

		var payload struct {
			ID                    string          `json:"id"`
			CallID                string          `json:"call_id"`
			Type                  string          `json:"type"`
			Text                  string          `json:"text"`
			Command               json.RawMessage `json:"command"`
			AggregatedOutput      string          `json:"aggregatedOutput"`
			AggregatedOutputSnake string          `json:"aggregated_output"`
			Output                json.RawMessage `json:"output"`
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
			Arguments             json.RawMessage `json:"arguments"`
			Result                json.RawMessage `json:"result"`
			Error                 json.RawMessage `json:"error"`
			Action                map[string]any  `json:"action"`
			Content               json.RawMessage `json:"content"`
			Summary               json.RawMessage `json:"summary"`
			Changes               []struct {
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
		resolveToolStatus := func(rawOut string) string {
			defaultStatus := "success"
			if inLatestTurn && !latestTurnTerminal && latestTurnActive && it.completedNull {
				defaultStatus = "running"
			}
			st := normalizeTranscriptToolStatus(payload.Status, defaultStatus)
			if st == "running" && (!inLatestTurn || latestTurnTerminal) {
				if inLatestTurn && latestTurnFailed {
					st = "error"
				} else {
					st = "success"
				}
			}
			exitCode := payload.ExitCode
			if exitCode == nil {
				exitCode = payload.ExitCodeSnake
			}
			if st == "success" && exitCode != nil && *exitCode != 0 {
				st = "error"
			}
			if st == "success" && rawJSONHasNonNull(payload.Error) {
				st = "error"
			}
			if st == "success" && rawOut != "" && codexOutputIndicatesError(rawOut) {
				st = "error"
			}
			if st == "running" && inLatestTurn && !latestTurnTerminal {
				hasRunningItemInLatestTurn = true
			}
			return st
		}

		nativeToolID := nonEmptyStr(strings.TrimSpace(payload.CallID), nonEmptyStr(strings.TrimSpace(payload.ID), strings.TrimSpace(it.itemID)))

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
			if it.ordinal > 0 && ring.droppedPrefix+len(ring.msgs) > 0 {
				settledRing = ring.clone()
				settledBeforeOrdinal = it.ordinal
				latestSettledSec = latestItemSec
			}
			ring.append(protocol.AgentHistoryMessage{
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
			appendAssistantText(a, txt, "\n\n")
		case "reasoning", "magpiereasoning", "magpie_reasoning":
			txt := extractCodexReasoningSummary(payload.Summary)
			if txt == "" {
				txt = extractCodexReasoningSummary(payload.Content)
			}
			if txt == "" {
				continue
			}
			a := ensureAssistant(ts)
			appendAssistantThinking(a, txt, "\n\n")
		case "commandexecution", "command_execution":
			a := ensureAssistant(ts)
			var cmdVal any
			_ = json.Unmarshal(payload.Command, &cmdVal)
			cmdStr := extractToolArgValueString(cmdVal)
			rawOut := strings.TrimSpace(payload.AggregatedOutput)
			if rawOut == "" {
				rawOut = strings.TrimSpace(payload.AggregatedOutputSnake)
			}
			if rawOut == "" {
				rawOut = extractRawToolOutputString(payload.Output)
			}
			outText := cleanHistoryToolOutput(unwrapCodexOutputDisplayText(rawOut))
			appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
				ID:      nativeToolID,
				Name:    "shell",
				Summary: truncateUTF8Transcript(sanitizeHistoryTitle(cmdStr), maxTranscriptToolSumBytes),
				Output:  truncateUTF8Transcript(outText, maxTranscriptToolOutBytes),
				Status:  resolveToolStatus(rawOut),
			})
		case "filechange", "file_change":
			a := ensureAssistant(ts)
			st := resolveToolStatus("")
			if len(payload.Changes) == 0 {
				appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
					ID:     nativeToolID,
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
						ID:      nativeToolID,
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
			rawOut := extractRawToolOutputString(payload.Result)
			if rawOut == "" && rawJSONHasNonNull(payload.Output) {
				rawOut = extractRawToolOutputString(payload.Output)
			}
			if rawOut == "" && rawJSONHasNonNull(payload.Error) {
				rawOut = extractRawToolOutputString(payload.Error)
			}
			outText := cleanHistoryToolOutput(unwrapCodexOutputDisplayText(rawOut))
			appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
				ID:      nativeToolID,
				Name:    name,
				Summary: summarizeToolArgsRaw(payload.Arguments),
				Output:  truncateUTF8Transcript(outText, maxTranscriptToolOutBytes),
				Status:  resolveToolStatus(rawOut),
			})
		case "websearch", "web_search":
			a := ensureAssistant(ts)
			q := strings.TrimSpace(payload.Query)
			if q == "" && payload.Action != nil {
				q = strings.TrimSpace(getString(payload.Action, "query", "url", "pattern"))
			}
			appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
				ID:      nativeToolID,
				Name:    "web_search",
				Summary: truncateUTF8Transcript(sanitizeHistoryTitle(q), maxTranscriptToolSumBytes),
				Status:  resolveToolStatus(""),
			})
		case "imageview", "image_view":
			a := ensureAssistant(ts)
			appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
				ID:      nativeToolID,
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
				ID:      nativeToolID,
				Name:    name,
				Summary: truncateUTF8Transcript(sanitizeHistoryTitle(payload.Prompt), maxTranscriptToolSumBytes),
				Status:  resolveToolStatus(""),
			})
		case "imagegeneration", "image_generation":
			a := ensureAssistant(ts)
			appendBoundedAssistantTool(a, protocol.AgentHistoryToolItem{
				ID:      nativeToolID,
				Name:    "image_generation",
				Summary: truncateUTF8Transcript(strings.TrimSpace(payload.SavedPath), maxTranscriptToolSumBytes),
				Status:  resolveToolStatus(""),
			})
		}
	}
	flushAssistant()
	msgs := cloneHistoryMessageSlice(ring.msgs)
	if settledBeforeOrdinal > 0 && maxSeenOrdinal >= settledBeforeOrdinal {
		storeCodexSQLiteCursor(codexSQLiteCursorEntry{
			key:                  cursorKey,
			settledMsgs:          settledRing,
			settledBeforeOrdinal: settledBeforeOrdinal,
			lastMaxOrdinal:       maxSeenOrdinal,
			latestSettledSec:     latestSettledSec,
		})
	}

	latestSQLiteSec := max(latestTurnStartedSec, max(latestTurnCompletedSec, latestItemSec))
	// Do NOT fall back to sqliteModTimeWithWAL(histPath) when a thread lacks row
	// timestamps: thread_history_<N>.sqlite is shared across all Codex threads, so
	// unrelated WAL writes would spuriously mark undated threads as active.
	latestActivity := unixSecToTime(latestSQLiteSec)
	active := false
	var activeUntil time.Time
	if !latestTurnTerminal && (latestTurnActive || hasRunningItemInLatestTurn) {
		if ok, dl := activeWindowDeadline(latestActivity, transcriptExplicitActiveMaxAge); ok {
			active = true
			activeUntil = dl
		}
	}
	msgs, active = finalizeTranscriptActiveState(msgs, active)
	if !active {
		activeUntil = time.Time{}
	}
	return rawTranscriptLoad{
		messages:      msgs,
		totalMessages: ring.droppedPrefix + len(msgs),
		fileTruncated: truncated || ring.droppedPrefix > 0,
		inProgress:    active,
		latestTS:      max(latestSQLiteSec, latestTranscriptTimestamp(msgs)),
		activeUntil:   activeUntil,
	}
}
