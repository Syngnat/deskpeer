package agentcli

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"syngnat.top/deskpeer/internal/protocol"
)

func withFixedTranscriptClock(t *testing.T, now time.Time) {
	t.Helper()
	prev := transcriptNowFunc
	transcriptNowFunc = func() time.Time { return now }
	t.Cleanup(func() { transcriptNowFunc = prev })
}

func TestCodexSQLiteActiveTurnWALVisibilityAndAllToolTypes(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "repo")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	baseNow := time.Date(2026, 12, 31, 9, 30, 0, 0, time.UTC)
	withFixedTranscriptClock(t, baseNow)

	stateDB, err := sql.Open("sqlite", filepath.Join(codexDir, "state_5.sqlite"))
	if err != nil {
		t.Fatalf("open state_5.sqlite: %v", err)
	}
	defer stateDB.Close()
	if _, err := stateDB.Exec(`
		PRAGMA journal_mode=WAL;
		CREATE TABLE threads (
			id TEXT PRIMARY KEY,
			cwd TEXT NOT NULL,
			title TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT 'vscode',
			updated_at INTEGER NOT NULL DEFAULT 0,
			archived INTEGER NOT NULL DEFAULT 0
		);
		INSERT INTO threads (id, cwd, title, source, updated_at) VALUES
			('thr-live-1', ?, 'Long running task', 'vscode', ?),
			('thr-orphan-1', ?, 'Completed after stale orphan', 'vscode', ?);
	`, proj, baseNow.Unix(), proj, baseNow.Unix()); err != nil {
		t.Fatalf("seed state_5.sqlite: %v", err)
	}

	histPath := filepath.Join(codexDir, "thread_history_1.sqlite")
	histDB, err := sql.Open("sqlite", histPath)
	if err != nil {
		t.Fatalf("open thread_history_1.sqlite: %v", err)
	}
	defer histDB.Close()
	if _, err := histDB.Exec(`
		PRAGMA journal_mode=WAL;
		PRAGMA wal_autocheckpoint=0;
		CREATE TABLE thread_turns (
			thread_id TEXT NOT NULL,
			turn_id TEXT NOT NULL,
			rollout_ordinal INTEGER NOT NULL,
			status TEXT NOT NULL,
			started_at INTEGER,
			completed_at INTEGER,
			PRIMARY KEY (thread_id, turn_id)
		);
		CREATE TABLE thread_items (
			thread_id TEXT NOT NULL,
			turn_id TEXT NOT NULL,
			item_id TEXT NOT NULL,
			rollout_ordinal INTEGER NOT NULL,
			created_at_ms INTEGER NOT NULL,
			item_json TEXT NOT NULL,
			item_type TEXT NOT NULL DEFAULT '',
			completed_at_ms INTEGER,
			PRIMARY KEY (thread_id, turn_id, item_id)
		);
	`); err != nil {
		t.Fatalf("seed schema: %v", err)
	}

	tsMs := baseNow.Add(-15 * time.Second).UnixMilli()
	// Active thread with 5 edited files + 14 commands (last one still inProgress) + MCP + webSearch + imageView.
	if _, err := histDB.Exec(`
		INSERT INTO thread_turns (thread_id, turn_id, rollout_ordinal, status, started_at, completed_at) VALUES
			('thr-live-1', 'turn-1', 1, 'inProgress', ?, NULL);
	`, baseNow.Add(-30*time.Second).Unix()); err != nil {
		t.Fatalf("insert live turn: %v", err)
	}
	ord := 1
	insertItem := func(turnID, itemID, itemType, rawJSON string, completedMs any) {
		t.Helper()
		ord++
		if _, err := histDB.Exec(
			`INSERT INTO thread_items (thread_id, turn_id, item_id, rollout_ordinal, created_at_ms, item_json, item_type, completed_at_ms) VALUES ('thr-live-1', ?, ?, ?, ?, ?, ?, ?)`,
			turnID, itemID, ord, tsMs+int64(ord*100), rawJSON, itemType, completedMs,
		); err != nil {
			t.Fatalf("insert item %s: %v", itemID, err)
		}
	}
	insertItem("turn-1", "u1", "userMessage", `{"type":"userMessage","content":[{"type":"text","text":"Merge PR #1735 and verify"}]}` , tsMs)
	insertItem("turn-1", "fc1", "fileChange", `{"type":"fileChange","status":"completed","changes":[{"path":"cmd/a.go","diff":"+a"},{"path":"cmd/b.go","diff":"+b"},{"path":"cmd/c.go","diff":"+c"}]}`, tsMs)
	insertItem("turn-1", "fc2", "fileChange", `{"type":"fileChange","status":"completed","changes":[{"path":"internal/d.go","diff":"+d"},{"path":"internal/e.go","diff":"+e"}]}`, tsMs)
	for i := 1; i <= 13; i++ {
		insertItem("turn-1", fmt.Sprintf("cmd-%d", i), "commandExecution",
			fmt.Sprintf(`{"type":"commandExecution","command":"go test ./pkg%d","status":"completed","exitCode":0,"aggregatedOutput":"ok"}`, i), tsMs)
	}
	insertItem("turn-1", "cmd-14", "commandExecution", `{"type":"commandExecution","command":"go test -race ./...","status":"inProgress","aggregatedOutput":"running..."}`, nil)
	insertItem("turn-1", "mcp-1", "mcpToolCall", `{"type":"mcpToolCall","server":"gonavi","tool":"execute_sql","status":"completed","arguments":{"sql":"SELECT 1"},"result":{"content":[{"text":"1"}]}}`, tsMs)
	insertItem("turn-1", "ws-1", "webSearch", `{"type":"webSearch","query":"codex sqlite schema"}`, tsMs)
	insertItem("turn-1", "img-1", "imageView", `{"type":"imageView","path":"screenshot.png"}`, tsMs)
	insertItem("turn-1", "a1", "agentMessage", `{"type":"agentMessage","text":"Merged #1735, now running full race suite..."}`, tsMs)

	// Orphaned earlier inProgress turn followed by a completed latest turn must NOT report in-progress.
	if _, err := histDB.Exec(`
		INSERT INTO thread_turns (thread_id, turn_id, rollout_ordinal, status, started_at, completed_at) VALUES
			('thr-orphan-1', 'turn-old', 1, 'inProgress', ?, NULL),
			('thr-orphan-1', 'turn-new', 2, 'completed', ?, ?);
		INSERT INTO thread_items (thread_id, turn_id, item_id, rollout_ordinal, created_at_ms, item_json, item_type, completed_at_ms) VALUES
			('thr-orphan-1', 'turn-new', 'u1', 1, ?, '{"type":"userMessage","text":"hello"}', 'userMessage', ?),
			('thr-orphan-1', 'turn-new', 'a1', 2, ?, '{"type":"agentMessage","text":"done"}', 'agentMessage', ?);
	`, baseNow.Add(-10*time.Minute).Unix(), baseNow.Add(-5*time.Minute).Unix(), baseNow.Add(-4*time.Minute).Unix(), tsMs, tsMs, tsMs, tsMs); err != nil {
		t.Fatalf("insert orphan thread: %v", err)
	}

	policy := Policy{AllowedRoots: []string{proj}}

	// 1. Live WAL-backed inProgress thread must be detected with all 22 tools & running last command.
	res, err := LoadConversationTranscriptForHome(home, policy, KindCodex, proj, "thr-live-1", 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("load live codex sqlite transcript: %v", err)
	}
	if !res.InProgress {
		t.Fatalf("expected res.InProgress=true for active Codex SQLite turn")
	}
	if len(res.Messages) != 2 || !res.Messages[1].InProgress {
		t.Fatalf("expected 2 messages with active assistant turn, got %+v", res.Messages)
	}
	tools := res.Messages[1].Tools
	var editCount, cmdCount int
	var sawRunningCmd, sawMCP, sawWebSearch, sawImageView bool
	for _, tc := range tools {
		switch tc.Name {
		case "file_change":
			editCount++
		case "shell":
			cmdCount++
			if tc.Summary == "go test -race ./..." && tc.Status == "running" {
				sawRunningCmd = true
			}
		case "execute_sql":
			sawMCP = true
		case "web_search":
			sawWebSearch = true
		case "view_image":
			sawImageView = true
		}
	}
	if editCount != 5 || cmdCount != 14 {
		t.Fatalf("expected 5 file edits and 14 commands preserved (not clipped at 12), got edits=%d cmds=%d total=%d", editCount, cmdCount, len(tools))
	}
	if !sawRunningCmd || !sawMCP || !sawWebSearch || !sawImageView {
		t.Fatalf("missing expected Codex SQLite tool states: runningCmd=%v mcp=%v webSearch=%v imageView=%v", sawRunningCmd, sawMCP, sawWebSearch, sawImageView)
	}

	// 2. Orphaned earlier inProgress turn must NOT mark completed thread as active.
	orphanRes, err := LoadConversationTranscriptForHome(home, policy, KindCodex, proj, "thr-orphan-1", 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("load orphan thread: %v", err)
	}
	if orphanRes.InProgress || (len(orphanRes.Messages) > 1 && orphanRes.Messages[1].InProgress) {
		t.Fatalf("orphaned non-latest inProgress turn falsely flagged thread as active: %+v", orphanRes)
	}

	// 3. Stale inProgress turn beyond explicit recency window (virtual clock +3h) settles cleanly.
	withFixedTranscriptClock(t, baseNow.Add(3*time.Hour))
	staleRes, err := LoadConversationTranscriptForHome(home, policy, KindCodex, proj, "thr-live-1", 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("load stale live thread: %v", err)
	}
	if staleRes.InProgress {
		t.Fatalf("expected stale inProgress turn (>2h old) to settle to InProgress=false")
	}
	for _, tc := range staleRes.Messages[1].Tools {
		if tc.Status == "running" {
			t.Fatalf("expected stale turn tools settled off running, got %+v", tc)
		}
	}

	// 4. Completing the turn in WAL immediately flips InProgress back to false.
	withFixedTranscriptClock(t, baseNow.Add(5*time.Second))
	if _, err := histDB.Exec(`
		UPDATE thread_turns SET status='completed', completed_at=? WHERE thread_id='thr-live-1' AND turn_id='turn-1';
		UPDATE thread_items SET item_json='{"type":"commandExecution","command":"go test -race ./...","status":"completed","exitCode":0,"aggregatedOutput":"PASS"}', completed_at_ms=? WHERE thread_id='thr-live-1' AND item_id='cmd-14';
	`, baseNow.Add(5*time.Second).Unix(), baseNow.Add(5*time.Second).UnixMilli()); err != nil {
		t.Fatalf("update completed turn: %v", err)
	}
	doneRes, err := LoadConversationTranscriptForHome(home, policy, KindCodex, proj, "thr-live-1", 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("load completed live thread: %v", err)
	}
	if doneRes.InProgress || doneRes.Messages[1].InProgress {
		t.Fatalf("expected completed turn InProgress=false, got %+v", doneRes)
	}
}

func TestCodexRolloutCustomToolApplyPatchLocalShellAndActiveTurn(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "repo")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	baseNow := time.Date(2026, 12, 31, 9, 45, 0, 0, time.UTC)
	withFixedTranscriptClock(t, baseNow)

	convID := "019d9c00-2222-7000-8000-livecodex0001"
	rollout := filepath.Join(home, ".codex", "sessions", "2026", "12", "31", "rollout-"+convID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o755); err != nil {
		t.Fatal(err)
	}
	cwdJSON, _ := json.Marshal(proj)
	patchBody := "*** Begin Patch\n*** Update File: cmd/a.go\n@@ -1 +1 @@\n-old\n+new\n*** Add File: cmd/b.go\n+package main\n*** Update File: internal/c.go\n+ok\n*** End Patch"
	patchJSON, _ := json.Marshal(patchBody)
	tsStr := baseNow.Add(-10 * time.Second).Format(time.RFC3339)

	lines := []string{
		`{"type":"session_meta","timestamp":"` + tsStr + `","payload":{"id":"` + convID + `","cwd":` + string(cwdJSON) + `}}`,
		`{"type":"event_msg","timestamp":"` + tsStr + `","payload":{"type":"task_started","turn_id":"t1"}}`,
		`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Fix bugs and test"}]}}`,
		`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"custom_tool_call","call_id":"patch-1","name":"apply_patch","status":"completed","input":` + string(patchJSON) + `}}`,
		`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"custom_tool_call_output","call_id":"patch-1","output":"Success. Updated the following files:\nM cmd/a.go\nA cmd/b.go\nM internal/c.go"}}`,
		`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"local_shell_call","call_id":"lsh-1","status":"completed","action":{"command":["bash","-lc","git status -s"]}}}`,
		`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"local_shell_call_output","call_id":"lsh-1","output":"M cmd/a.go"}}`,
		`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"function_call","call_id":"exec-running","name":"exec_command","arguments":"{\"cmd\":\"go test ./...\"}"}}`,
		`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Patched 3 files, running tests..."}]}}`,
	}
	if err := os.WriteFile(rollout, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(rollout, baseNow, baseNow)

	policy := Policy{AllowedRoots: []string{proj}}
	res, err := LoadConversationTranscriptForHome(home, policy, KindCodex, proj, convID, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("load active rollout: %v", err)
	}
	if !res.InProgress || len(res.Messages) != 2 || !res.Messages[1].InProgress {
		t.Fatalf("expected active rollout InProgress=true, got %+v", res)
	}
	var edited []string
	var sawLocalShell, sawRunningExec bool
	for _, tc := range res.Messages[1].Tools {
		if tc.Name == "file_change" {
			edited = append(edited, tc.Summary)
			if tc.Status != "success" {
				t.Fatalf("expected completed apply_patch status=success, got %+v", tc)
			}
		}
		if tc.Name == "shell" && tc.Summary == "git status -s" && tc.Status == "success" {
			sawLocalShell = true
		}
		if tc.Name == "exec_command" && tc.Summary == "go test ./..." && tc.Status == "running" {
			sawRunningExec = true
		}
	}
	if len(edited) != 3 || edited[0] != "cmd/a.go" || edited[1] != "cmd/b.go" || edited[2] != "internal/c.go" {
		t.Fatalf("expected 3 apply_patch file_change entries, got %+v (tools=%+v)", edited, res.Messages[1].Tools)
	}
	if !sawLocalShell || !sawRunningExec {
		t.Fatalf("expected local_shell_call and running exec_command, got localShell=%v runningExec=%v tools=%+v", sawLocalShell, sawRunningExec, res.Messages[1].Tools)
	}

	// Completing output + task_complete transitions cleanly to InProgress=false.
	lines = append(lines,
		`{"type":"response_item","timestamp":"`+tsStr+`","payload":{"type":"function_call_output","call_id":"exec-running","output":"ok all"}}`,
		`{"type":"event_msg","timestamp":"`+tsStr+`","payload":{"type":"task_complete","turn_id":"t1"}}`,
	)
	if err := os.WriteFile(rollout, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	doneRes, err := LoadConversationTranscriptForHome(home, policy, KindCodex, proj, convID, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("load finished rollout: %v", err)
	}
	if doneRes.InProgress || doneRes.Messages[1].InProgress {
		t.Fatalf("expected finished rollout InProgress=false, got %+v", doneRes)
	}
	for _, tc := range doneRes.Messages[1].Tools {
		if tc.Name == "exec_command" && tc.Status != "success" {
			t.Fatalf("expected completed exec_command status=success, got %+v", tc)
		}
	}
}

func TestAllOtherAgentsActiveDetectionAndToolParsing(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "repo")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	policy := Policy{AllowedRoots: []string{proj}}
	baseNow := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	withFixedTranscriptClock(t, baseNow)
	tsStr := baseNow.Add(-5 * time.Second).Format(time.RFC3339)
	cwdJSON, _ := json.Marshal(proj)

	// 1. Claude Code: open tool_use -> InProgress=true + running tool; end_turn -> false.
	t.Run("claude", func(t *testing.T) {
		conv := "claude-live-1"
		f := filepath.Join(home, ".claude", "projects", "-repo", conv+".jsonl")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		lines := []string{
			`{"type":"user","cwd":` + string(cwdJSON) + `,"timestamp":"` + tsStr + `","message":{"role":"user","content":"Run tests"}}`,
			`{"type":"assistant","cwd":` + string(cwdJSON) + `,"timestamp":"` + tsStr + `","message":{"role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tu-1","name":"Bash","input":{"command":"go test ./..."}}]}}`,
		}
		if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(f, baseNow, baseNow)
		res, err := LoadConversationTranscriptForHome(home, policy, KindClaude, proj, conv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if !res.InProgress || len(res.Messages) != 2 || !res.Messages[1].InProgress || res.Messages[1].Tools[0].Status != "running" {
			t.Fatalf("expected active claude running Bash tool, got %+v", res)
		}
		lines = append(lines,
			`{"type":"user","cwd":`+string(cwdJSON)+`,"timestamp":"`+tsStr+`","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu-1","content":"PASS"}]}}`,
			`{"type":"assistant","cwd":`+string(cwdJSON)+`,"timestamp":"`+tsStr+`","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"All passed."}]}}`,
		)
		if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		doneRes, err := LoadConversationTranscriptForHome(home, policy, KindClaude, proj, conv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if doneRes.InProgress || doneRes.Messages[1].Tools[0].Status != "success" {
			t.Fatalf("expected finished claude turn settled, got %+v", doneRes)
		}
	})

	// 2. Antigravity (Agy): GENERIC RUNNING -> InProgress=true + running tool; final PLANNER_RESPONSE -> false.
	t.Run("agy", func(t *testing.T) {
		conv := "agy-live-1"
		f := filepath.Join(home, ".gemini", "antigravity", "brain", conv, ".system_generated", "logs", "transcript.jsonl")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		lines := []string{
			`{"step_index":0,"type":"USER_INPUT","created_at":"` + tsStr + `","content":"<USER_REQUEST>\nBuild app\n</USER_REQUEST>"}`,
			`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"` + tsStr + `","tool_calls":[{"name":"run_command","args":{"CommandLine":"go build ./..."}}]}`,
			`{"step_index":2,"type":"GENERIC","status":"RUNNING","created_at":"` + tsStr + `","content":"compiling..."}`,
		}
		if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(f, baseNow, baseNow)
		res, err := LoadConversationTranscriptForHome(home, policy, KindAgy, proj, conv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if !res.InProgress || len(res.Messages) != 2 || !res.Messages[1].InProgress || res.Messages[1].Tools[0].Status != "running" {
			t.Fatalf("expected active agy running command, got %+v", res)
		}
		lines = append(lines, `{"step_index":3,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+tsStr+`","content":"Build succeeded."}`)
		if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		doneRes, err := LoadConversationTranscriptForHome(home, policy, KindAgy, proj, conv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if doneRes.InProgress || doneRes.Messages[1].InProgress {
			t.Fatalf("expected finished agy turn settled, got %+v", doneRes)
		}
	})

	// 3. Grok Build: uncompleted tool_call -> InProgress=true + running; tool_call_update + turn_done -> false.
	t.Run("grok", func(t *testing.T) {
		conv := "grok-live-1"
		encodedProj := strings.ReplaceAll(url.PathEscape(filepath.ToSlash(proj)), ":", "%3A")
		f := filepath.Join(home, ".grok", "sessions", encodedProj, conv, "updates.jsonl")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		lines := []string{
			`{"update":{"sessionUpdate":"user_message","content":"Check files"}}`,
			`{"update":{"sessionUpdate":"tool_call","toolCallId":"g1","kind":"shell","rawInput":{"command":"ls -la"}}}`,
		}
		if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(f, baseNow, baseNow)
		res, err := LoadConversationTranscriptForHome(home, policy, KindGrok, proj, conv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if !res.InProgress || len(res.Messages) != 2 || res.Messages[1].Tools[0].Status != "running" {
			t.Fatalf("expected active grok running tool, got %+v", res)
		}
		lines = append(lines,
			`{"update":{"sessionUpdate":"tool_call_update","toolCallId":"g1","status":"completed","output":"main.go"}}`,
			`{"update":{"sessionUpdate":"agent_message_chunk","content":"Listed workspace."}}`,
			`{"update":{"sessionUpdate":"turn_done"}}`,
		)
		if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		doneRes, err := LoadConversationTranscriptForHome(home, policy, KindGrok, proj, conv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if doneRes.InProgress || doneRes.Messages[1].Tools[0].Status != "success" {
			t.Fatalf("expected finished grok turn settled, got %+v", doneRes)
		}
	})

	// 4. DeepSeek Harness: restores tool_calls + active running command (previously dropped all tools!).
	t.Run("deepseek", func(t *testing.T) {
		conv := "dsh-live-1"
		f := filepath.Join(home, ".dsh", "sessions", conv, "events.jsonl")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		lines := []string{
			`{"cwd":` + string(cwdJSON) + `,"timestamp":"` + tsStr + `","role":"user","content":"Edit main.go and test"}`,
			`{"timestamp":"` + tsStr + `","role":"assistant","tool_calls":[{"id":"ds1","function":{"name":"edit_file","arguments":"{\"path\":\"main.go\"}"}}]}`,
			`{"timestamp":"` + tsStr + `","role":"tool","tool_call_id":"ds1","output":"updated"}`,
			`{"timestamp":"` + tsStr + `","type":"tool_call","tool_id":"ds2","name":"bash","arguments":{"command":"go test ./..."}}`,
		}
		if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(f, baseNow, baseNow)
		res, err := LoadConversationTranscriptForHome(home, policy, KindDeepSeek, proj, conv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if !res.InProgress || len(res.Messages) != 2 || len(res.Messages[1].Tools) != 2 {
			t.Fatalf("expected active deepseek turn with 2 tools, got %+v", res)
		}
		if res.Messages[1].Tools[0].Name != "edit_file" || res.Messages[1].Tools[0].Status != "success" ||
			res.Messages[1].Tools[1].Name != "bash" || res.Messages[1].Tools[1].Status != "running" {
			t.Fatalf("unexpected deepseek tools: %+v", res.Messages[1].Tools)
		}
	})
}

func TestLiveCodexParsersSummarizeFileChangesCleanly(t *testing.T) {
	item := map[string]any{
		"id":   "fc-1",
		"type": "fileChange",
		"changes": []any{
			map[string]any{"path": "/repo/cmd/deskpeer/a.go", "diff": "@@ -1 +1 @@\n-old\n+new"},
			map[string]any{"path": "/repo/internal/b.go", "diff": "@@ -1 +1 @@\n-x\n+y"},
		},
		"status": "completed",
	}
	evs := parseCodexV2Item(item, true, map[string]bool{}, map[string]bool{})
	if len(evs) == 0 {
		t.Fatalf("expected events from parseCodexV2Item")
	}
	if evs[0].ToolSummary != "/repo/cmd/deskpeer/a.go, /repo/internal/b.go" {
		t.Fatalf("expected clean file paths summary (not raw JSON), got %q", evs[0].ToolSummary)
	}

	p := NewStreamParser(KindCodex)
	execEvs := p.ParseLine(`{"type":"item.completed","item":{"id":"fc-2","type":"file_change","status":"completed","changes":[{"path":"/repo/pkg/foo.go","diff":"+1"}]}}`)
	if len(execEvs) == 0 || execEvs[0].ToolSummary != "/repo/pkg/foo.go" {
		t.Fatalf("expected clean single-file path from parseCodexItem, got %+v", execEvs)
	}
}

func TestPackTranscriptPreservesToolsBySheddingOldOutputsFirst(t *testing.T) {
	tools := make([]protocol.AgentHistoryToolItem, 0, 20)
	for i := 0; i < 20; i++ {
		tools = append(tools, protocol.AgentHistoryToolItem{
			Name:    "shell",
			Summary: fmt.Sprintf("go test ./pkg%d", i+1),
			Output:  strings.Repeat("output line\n", 80),
			Status:  "success",
		})
	}
	packed := packTranscriptMessages([]protocol.AgentHistoryMessage{
		{Role: "user", Text: "run all packages"},
		{Role: "assistant", Text: "All packages verified.", Tools: tools, InProgress: true},
	}, false, true, 40, 4*1024)
	if !packed.InProgress || len(packed.Messages) == 0 {
		t.Fatalf("expected packed in-progress transcript, got %+v", packed)
	}
	last := packed.Messages[len(packed.Messages)-1]
	if len(last.Tools) != 20 {
		t.Fatalf("expected all 20 tool summaries preserved after shedding old outputs, got %d", len(last.Tools))
	}
}

func TestTranscriptEdgeCasesCRRegressions(t *testing.T) {
	baseNow := time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC)
	withFixedTranscriptClock(t, baseNow)

	// 1. codexOutputIndicatesError inspects only leading header lines, never stdout body.
	if codexOutputIndicatesError("Chunk ID: 1\nProcess exited with code 0\nOutput:\nProcess exited with code 1\nError: expected") {
		t.Fatalf("exit code 0 with error text inside Output body must not be treated as error")
	}
	if codexOutputIndicatesError("Exit code: 0\nWall time: 0.2s\nOutput:\nError: negative test") {
		t.Fatalf("Exit code: 0 must not be treated as error")
	}
	if !codexOutputIndicatesError("Exit code: 1\nWall time: 0.2s\nOutput:\nFAIL") {
		t.Fatalf("Exit code: 1 must be treated as error")
	}
	if !codexOutputIndicatesError("Process exited with code 127\n") {
		t.Fatalf("Process exited with code 127 must be treated as error")
	}
	if !codexOutputIndicatesError("Error: permission denied") {
		t.Fatalf("leading Error: without exit code header must be treated as error")
	}

	// 2. extractApplyPatchEntries ignores indented diff context lines matching patch markers.
	trickyPatch := strings.Join([]string{
		"*** Begin Patch",
		"*** Update File: cmd/real.go",
		"@@ -1,3 +1,3 @@",
		" *** End Patch",
		" *** Update File: cmd/fake.go",
		"-old",
		"+new",
		"*** End Patch",
	}, "\n")
	entries := extractApplyPatchEntries(trickyPatch)
	if len(entries) != 1 || entries[0].path != "cmd/real.go" {
		t.Fatalf("expected only cmd/real.go from patch with indented context markers, got %+v", entries)
	}

	// 3. summarizeFileChangePaths preserves parent dir when basenames collide.
	colliding := summarizeFileChangePaths([]any{
		map[string]any{"path": "/repo/pkg/a/main.go"},
		map[string]any{"path": "/repo/pkg/b/main.go"},
	})
	if colliding != "a/main.go, b/main.go" {
		t.Fatalf("expected parent-qualified names on basename collision, got %q", colliding)
	}

	// 4. isRecentForWindow rejects far-future timestamps (>5m ahead) while tolerating small skew.
	if isRecentForWindow(baseNow.Add(24*time.Hour), transcriptExplicitActiveMaxAge) {
		t.Fatalf("far-future timestamp must not be treated as recent")
	}
	if !isRecentForWindow(baseNow.Add(2*time.Minute), transcriptExplicitActiveMaxAge) {
		t.Fatalf("small 2m clock skew should still be treated as recent")
	}

	// 5. SQLite missing turn_id/completed_at + interrupted turn status + stuck rollout vs newer SQLite.
	t.Run("codex_sqlite_schema_and_precedence", func(t *testing.T) {
		home := t.TempDir()
		proj := filepath.Join(home, "repo")
		codexDir := filepath.Join(home, ".codex")
		if err := os.MkdirAll(proj, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(codexDir, 0o755); err != nil {
			t.Fatal(err)
		}
		stateDB, err := sql.Open("sqlite", filepath.Join(codexDir, "state_5.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer stateDB.Close()
		convID := "019d9c00-5555-7000-8000-precedence001"
		otherConv := "019d9c00-5555-7000-8000-unauth0000001"
		_, err = stateDB.Exec(`
			CREATE TABLE threads (id TEXT PRIMARY KEY, cwd TEXT NOT NULL);
			INSERT INTO threads (id, cwd) VALUES (?, ?), (?, ?);
		`, convID, proj, otherConv, filepath.Join(home, "forbidden"))
		if err != nil {
			t.Fatal(err)
		}
		histDB, err := sql.Open("sqlite", filepath.Join(codexDir, "thread_history_1.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer histDB.Close()
		// Minimal schema WITHOUT turn_id or completed_at columns, with interrupted status.
		_, err = histDB.Exec(`
			CREATE TABLE thread_turns (
				thread_id TEXT NOT NULL,
				rollout_ordinal INTEGER NOT NULL,
				status TEXT NOT NULL,
				started_at INTEGER
			);
			CREATE TABLE thread_items (
				thread_id TEXT NOT NULL,
				rollout_ordinal INTEGER NOT NULL,
				created_at_ms INTEGER NOT NULL,
				item_json TEXT NOT NULL,
				item_type TEXT NOT NULL DEFAULT ''
			);
			INSERT INTO thread_turns (thread_id, rollout_ordinal, status, started_at) VALUES (?, 1, 'interrupted', ?);
			INSERT INTO thread_items (thread_id, rollout_ordinal, created_at_ms, item_json, item_type) VALUES
				(?, 1, ?, '{"type":"userMessage","text":"stop"}', 'userMessage'),
				(?, 2, ?, '{"type":"agentMessage","text":"interrupted cleanly"}', 'agentMessage');
		`, convID, baseNow.Add(-5*time.Second).Unix(), convID, baseNow.Add(-5*time.Second).UnixMilli(), convID, baseNow.Add(-4*time.Second).UnixMilli())
		if err != nil {
			t.Fatal(err)
		}

		// Older rollout file stuck in task_started (T-30s) must lose to newer completed/interrupted SQLite (T-4s).
		rollout := filepath.Join(codexDir, "sessions", "2026", "12", "31", "rollout-"+convID+".jsonl")
		if err := os.MkdirAll(filepath.Dir(rollout), 0o755); err != nil {
			t.Fatal(err)
		}
		cwdJSON, _ := json.Marshal(proj)
		oldTS := baseNow.Add(-30 * time.Second).Format(time.RFC3339)
		rolloutData := strings.Join([]string{
			`{"type":"session_meta","timestamp":"` + oldTS + `","payload":{"id":"` + convID + `","cwd":` + string(cwdJSON) + `}}`,
			`{"type":"event_msg","timestamp":"` + oldTS + `","payload":{"type":"task_started","turn_id":"t1"}}`,
			`{"type":"response_item","timestamp":"` + oldTS + `","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"stop"}]}}`,
			`{"type":"response_item","timestamp":"` + oldTS + `","payload":{"type":"function_call","call_id":"c1","name":"exec_command","arguments":"{\"cmd\":\"sleep 1\"}"}}`,
		}, "\n") + "\n"
		if err := os.WriteFile(rollout, []byte(rolloutData), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(rollout, baseNow.Add(-30*time.Second), baseNow.Add(-30*time.Second))

		policy := Policy{AllowedRoots: []string{proj}}
		res, err := LoadConversationTranscriptForHome(home, policy, KindCodex, proj, convID, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if res.InProgress || len(res.Messages) != 2 || res.Messages[1].Text != "interrupted cleanly" {
			t.Fatalf("expected newer interrupted SQLite to beat older stuck rollout, got %+v", res)
		}

		// Unauthorized thread must produce empty fingerprint (no global SQLite WAL stat leakage).
		if fp := TranscriptFingerprintForHome(home, policy, KindCodex, "", otherConv); fp != "" {
			t.Fatalf("expected empty fingerprint for unauthorized Codex thread, got %q", fp)
		}
	})

	// 6. Unknown non-empty call_id does not corrupt unrelated running tool & >80 tool eviction preserves index.
	t.Run("codex_unknown_call_id_and_eviction", func(t *testing.T) {
		home := t.TempDir()
		proj := filepath.Join(home, "repo")
		if err := os.MkdirAll(proj, 0o755); err != nil {
			t.Fatal(err)
		}
		convID := "019d9c00-6666-7000-8000-evict00000001"
		rollout := filepath.Join(home, ".codex", "sessions", "2026", "12", "31", "rollout-"+convID+".jsonl")
		if err := os.MkdirAll(filepath.Dir(rollout), 0o755); err != nil {
			t.Fatal(err)
		}
		cwdJSON, _ := json.Marshal(proj)
		tsStr := baseNow.Add(-5 * time.Second).Format(time.RFC3339)
		lines := []string{
			`{"type":"session_meta","timestamp":"` + tsStr + `","payload":{"id":"` + convID + `","cwd":` + string(cwdJSON) + `}}`,
			`{"type":"event_msg","timestamp":"` + tsStr + `","payload":{"type":"task_started","turn_id":"t1"}}`,
			`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"many tools"}]}}`,
		}
		for i := 1; i <= 85; i++ {
			lines = append(lines,
				fmt.Sprintf(`{"type":"response_item","timestamp":"%s","payload":{"type":"function_call","call_id":"call-%d","name":"exec_command","arguments":"{\"cmd\":\"echo %d\"}"}}`, tsStr, i, i),
			)
			if i < 85 {
				lines = append(lines,
					fmt.Sprintf(`{"type":"response_item","timestamp":"%s","payload":{"type":"function_call_output","call_id":"call-%d","output":"Exit code: 0\nOutput:\n%d"}}`, tsStr, i, i),
				)
			}
		}
		// Unknown non-empty call_id output must NOT mutate still-running call-85!
		lines = append(lines,
			`{"type":"response_item","timestamp":"`+tsStr+`","payload":{"type":"function_call_output","call_id":"unknown-call-999","output":"Exit code: 1\nOutput:\nboom"}}`,
		)
		if err := os.WriteFile(rollout, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(rollout, baseNow, baseNow)

		res, err := LoadConversationTranscriptForHome(home, Policy{AllowedRoots: []string{proj}}, KindCodex, proj, convID, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		tools := res.Messages[1].Tools
		if len(tools) != maxTranscriptToolsPerMsg {
			t.Fatalf("expected %d retained tail tools, got %d", maxTranscriptToolsPerMsg, len(tools))
		}
		last := tools[len(tools)-1]
		if last.Summary != "echo 85" || last.Status != "running" {
			t.Fatalf("unknown call_id corrupted call-85 or eviction shifted wrongly: got %+v", last)
		}
	})

	// 7. Agy GENERIC RUNNING -> DONE maps to same tool without sticky running, Claude end_turn clears openToolIDs, DeepSeek fail-closed + unknown id + turn_done.
	t.Run("agy_claude_deepseek_edge_cases", func(t *testing.T) {
		home := t.TempDir()
		proj := filepath.Join(home, "repo")
		if err := os.MkdirAll(proj, 0o755); err != nil {
			t.Fatal(err)
		}
		policy := Policy{AllowedRoots: []string{proj}}
		cwdJSON, _ := json.Marshal(proj)
		// 10m ago (> implicit 5m window, < open tool 30m / explicit 2h window) to prove sticky flags are cleared!
		tsTenMinAgo := baseNow.Add(-10 * time.Minute)
		tsStr := tsTenMinAgo.Format(time.RFC3339)

		// Agy: RUNNING then DONE on tool 1, then DONE on tool 2 -> both success and InProgress=false (no sticky hasRunningGeneric!).
		agyFile := filepath.Join(home, ".gemini", "antigravity", "brain", "agy-edge-1", ".system_generated", "logs", "transcript.jsonl")
		if err := os.MkdirAll(filepath.Dir(agyFile), 0o755); err != nil {
			t.Fatal(err)
		}
		agyLines := []string{
			`{"step_index":0,"type":"USER_INPUT","created_at":"` + tsStr + `","content":"<USER_REQUEST>\nrun two\n</USER_REQUEST>"}`,
			`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"` + tsStr + `","tool_calls":[{"name":"run_command","args":{"CommandLine":"cmd1"}},{"name":"run_command","args":{"CommandLine":"cmd2"}}]}`,
			`{"step_index":2,"type":"GENERIC","status":"RUNNING","created_at":"` + tsStr + `","content":"part1"}`,
			`{"step_index":3,"type":"GENERIC","status":"DONE","created_at":"` + tsStr + `","content":"done1"}`,
			`{"step_index":4,"type":"GENERIC","status":"DONE","created_at":"` + tsStr + `","content":"done2"}`,
		}
		if err := os.WriteFile(agyFile, []byte(strings.Join(agyLines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(agyFile, tsTenMinAgo, tsTenMinAgo)
		agyRes, err := LoadConversationTranscriptForHome(home, policy, KindAgy, proj, "agy-edge-1", 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if agyRes.InProgress || len(agyRes.Messages[1].Tools) != 2 ||
			agyRes.Messages[1].Tools[0].Output != "done1" || agyRes.Messages[1].Tools[1].Output != "done2" {
			t.Fatalf("agy RUNNING->DONE mismatch or sticky inProgress: %+v", agyRes)
		}

		// Claude: unclosed tool_use followed by assistant end_turn clears openToolIDs -> InProgress=false.
		claudeFile := filepath.Join(home, ".claude", "projects", "-repo", "claude-edge-1.jsonl")
		if err := os.MkdirAll(filepath.Dir(claudeFile), 0o755); err != nil {
			t.Fatal(err)
		}
		claudeLines := []string{
			`{"type":"user","cwd":` + string(cwdJSON) + `,"timestamp":"` + tsStr + `","message":{"role":"user","content":"go"}}`,
			`{"type":"assistant","cwd":` + string(cwdJSON) + `,"timestamp":"` + tsStr + `","message":{"role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","id":"orphan-tu","name":"Bash","input":{"command":"ls"}}]}}`,
			`{"type":"assistant","cwd":` + string(cwdJSON) + `,"timestamp":"` + tsStr + `","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Stopped."}]}}`,
		}
		if err := os.WriteFile(claudeFile, []byte(strings.Join(claudeLines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(claudeFile, tsTenMinAgo, tsTenMinAgo)
		claudeRes, err := LoadConversationTranscriptForHome(home, policy, KindClaude, proj, "claude-edge-1", 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if claudeRes.InProgress {
			t.Fatalf("claude end_turn must clear unclosed openToolIDs, got InProgress=true")
		}

		// DeepSeek: unknown tool_call_id does not clobber running tool; turn_done settles; missing cwd under AllowedRoots denied.
		dshFile := filepath.Join(home, ".dsh", "sessions", "dsh-edge-1", "events.jsonl")
		if err := os.MkdirAll(filepath.Dir(dshFile), 0o755); err != nil {
			t.Fatal(err)
		}
		dshLines := []string{
			`{"cwd":` + string(cwdJSON) + `,"timestamp":"` + baseNow.Format(time.RFC3339) + `","role":"user","content":"test"}`,
			`{"timestamp":"` + baseNow.Format(time.RFC3339) + `","type":"tool_call","tool_id":"ds-real","name":"bash","arguments":{"command":"go test"}}`,
			`{"timestamp":"` + baseNow.Format(time.RFC3339) + `","type":"tool_result","tool_id":"ds-unknown","output":"bad","is_error":true}`,
		}
		if err := os.WriteFile(dshFile, []byte(strings.Join(dshLines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(dshFile, baseNow, baseNow)
		dshRes, err := LoadConversationTranscriptForHome(home, policy, KindDeepSeek, proj, "dsh-edge-1", 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if !dshRes.InProgress || dshRes.Messages[1].Tools[0].Status != "running" {
			t.Fatalf("deepseek unknown tool_id corrupted real running tool: %+v", dshRes)
		}
		dshLines = append(dshLines, `{"timestamp":"`+baseNow.Format(time.RFC3339)+`","type":"turn_done"}`)
		if err := os.WriteFile(dshFile, []byte(strings.Join(dshLines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		dshDone, err := LoadConversationTranscriptForHome(home, policy, KindDeepSeek, proj, "dsh-edge-1", 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if dshDone.InProgress || dshDone.Messages[1].Tools[0].Status != "success" {
			t.Fatalf("deepseek turn_done must settle InProgress=false, got %+v", dshDone)
		}

		// DeepSeek file without cwd must fail closed when policy.AllowedRoots is non-empty.
		dshNoCwd := filepath.Join(home, ".dsh", "sessions", "dsh-nocwd", "events.jsonl")
		if err := os.MkdirAll(filepath.Dir(dshNoCwd), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dshNoCwd, []byte(`{"role":"user","content":"secret"}`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		noCwdRes, err := LoadConversationTranscriptForHome(home, policy, KindDeepSeek, proj, "dsh-nocwd", 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if len(noCwdRes.Messages) != 0 {
			t.Fatalf("expected DeepSeek session without cwd to fail closed under AllowedRoots, got %+v", noCwdRes)
		}
	})
}
