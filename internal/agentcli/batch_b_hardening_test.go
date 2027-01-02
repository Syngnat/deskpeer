package agentcli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	_ "modernc.org/sqlite"

	"syngnat.top/deskpeer/internal/protocol"
)

func withVirtualTranscriptClock(t *testing.T, initial time.Time) *time.Time {
	t.Helper()
	cur := initial
	orig := transcriptNowFunc
	transcriptNowFunc = func() time.Time {
		return cur
	}
	t.Cleanup(func() {
		transcriptNowFunc = orig
	})
	return &cur
}

func buildBatchBMockCLI(t *testing.T) string {
	t.Helper()
	srcDir := t.TempDir()
	srcPath := filepath.Join(srcDir, "main.go")
	exeName := "mock-agent-cli"
	if filepath.Separator == '\\' {
		exeName += ".exe"
	}
	exePath := filepath.Join(srcDir, exeName)
	const src = `package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"time"
)

func main() {
	mode := os.Getenv("AGENTCLI_TEST_MOCK_MODE")
	switch mode {
	case "acp_session_load_ok", "acp_session_both_fail":
		dec := json.NewDecoder(os.Stdin)
		for {
			var msg map[string]any
			if err := dec.Decode(&msg); err != nil {
				os.Exit(0)
			}
			method, _ := msg["method"].(string)
			id, hasID := msg["id"]
			if !hasID {
				continue
			}
			reply := func(res any, rpcErr map[string]any) {
				env := map[string]any{"jsonrpc": "2.0", "id": id}
				if rpcErr != nil {
					env["error"] = rpcErr
				} else {
					env["result"] = res
				}
				raw, _ := json.Marshal(env)
				_, _ = os.Stdout.Write(append(raw, '\n'))
			}
			switch method {
			case "initialize":
				reply(map[string]any{"protocolVersion": 1}, nil)
			case "session/resume":
				reply(nil, map[string]any{"code": -32601, "message": "Method not found: session/resume"})
			case "session/load":
				if mode == "acp_session_both_fail" {
					reply(nil, map[string]any{"code": -32602, "message": "Session not found"})
				} else {
					params, _ := msg["params"].(map[string]any)
					sid, _ := params["sessionId"].(string)
					reply(map[string]any{"sessionId": sid}, nil)
				}
			case "session/new":
				_, _ = os.Stderr.WriteString("FORBIDDEN_SESSION_NEW_CALLED\n")
				reply(nil, map[string]any{"code": -32000, "message": "FORBIDDEN_SESSION_NEW_CALLED"})
			case "session/prompt":
				notif := map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"update": map[string]any{
							"sessionUpdate": "agent_message_chunk",
							"content":       map[string]any{"type": "text", "text": "resumed via session/load"},
						},
					},
				}
				rawN, _ := json.Marshal(notif)
				_, _ = os.Stdout.Write(append(rawN, '\n'))
				reply(map[string]any{"stopReason": "end_turn"}, nil)
				os.Exit(0)
			default:
				reply(map[string]any{}, nil)
			}
		}

	case "claude_detached_grandchild":
		exe, _ := os.Executable()
		child := exec.Command(exe)
		child.Env = append(os.Environ(), "AGENTCLI_TEST_MOCK_MODE=sleep_hold_stdout")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		_ = child.Start()

		dec := json.NewDecoder(os.Stdin)
		var initMsg, userMsg map[string]any
		_ = dec.Decode(&initMsg)
		_ = dec.Decode(&userMsg)
		_, _ = os.Stdout.WriteString("{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"claude-conv-1\",\"model\":\"claude-sonnet-4-6\"}\n")
		_, _ = os.Stdout.WriteString("{\"type\":\"assistant\",\"message\":{\"id\":\"msg_1\",\"content\":[{\"type\":\"text\",\"text\":\"hello from claude\"}]}}\n")
		_, _ = os.Stdout.WriteString("{\"type\":\"result\",\"subtype\":\"success\",\"session_id\":\"claude-conv-1\",\"duration_ms\":12}\n")
		os.Exit(0)

	case "sleep_hold_stdout":
		time.Sleep(15 * time.Second)
		os.Exit(0)
	}
}
`
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", exePath, srcPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build mock agent cli failed: %v\n%s", err, string(out))
	}
	return exePath
}

func TestBatchBTranscriptTotalToolsAndActiveUntilDeadlines(t *testing.T) {
	baseNow := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	clock := withVirtualTranscriptClock(t, baseNow)

	// 1. Direct packTranscriptMessages preserves full TotalTools before 80-tool tail cap.
	fullTools := make([]protocol.AgentHistoryToolItem, 105)
	for i := range fullTools {
		fullTools[i] = protocol.AgentHistoryToolItem{
			Name:    "shell",
			Summary: fmt.Sprintf("cmd-%03d", i+1),
			Status:  "success",
		}
	}
	packed := packTranscriptMessages([]protocol.AgentHistoryMessage{
		{Role: "user", Text: "run 105 tools"},
		{Role: "assistant", Text: "done", Tools: fullTools},
	}, false, false, 40, DefaultHistoryTranscriptMaxBytes)
	if len(packed.Messages) != 2 {
		t.Fatalf("packed.Messages len = %d, want 2", len(packed.Messages))
	}
	if packed.Messages[1].TotalTools != 105 || len(packed.Messages[1].Tools) != maxTranscriptToolsPerMsg {
		t.Fatalf("TotalTools=%d len(Tools)=%d, want TotalTools=105 len(Tools)=%d",
			packed.Messages[1].TotalTools, len(packed.Messages[1].Tools), maxTranscriptToolsPerMsg)
	}
	if packed.Messages[1].Tools[0].Summary != "cmd-026" || packed.Messages[1].Tools[79].Summary != "cmd-105" {
		t.Fatalf("expected tail tools cmd-026..cmd-105, got %q..%q",
			packed.Messages[1].Tools[0].Summary, packed.Messages[1].Tools[79].Summary)
	}

	// 2. End-to-end Codex rollout with 105 tools + explicit active turn (2h ActiveUntil),
	// plus 80-cap eviction removing evicted call_001 from openCalls!
	home := t.TempDir()
	sessDir := filepath.Join(home, ".codex", "sessions", "2027", "01", "02")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	convID := "conv-105-tools"
	rolloutPath := filepath.Join(sessDir, "rollout-"+convID+".jsonl")
	evTime := baseNow.Add(-10 * time.Second)
	tsStr := evTime.Format(time.RFC3339)

	var sb strings.Builder
	fmt.Fprintf(&sb, `{"type":"session_meta","timestamp":%q,"payload":{"id":%q,"cwd":%q}}`+"\n", tsStr, convID, home)
	fmt.Fprintf(&sb, `{"type":"event_msg","timestamp":%q,"payload":{"type":"turn_started"}}`+"\n", tsStr)
	fmt.Fprintf(&sb, `{"type":"response_item","timestamp":%q,"payload":{"type":"message","role":"user","content":"run batch"}}`+"\n", tsStr)
	// Tool 1 is left without output, then tools 2..105 complete -> tool 1 is evicted past 80-cap.
	fmt.Fprintf(&sb, `{"type":"response_item","timestamp":%q,"payload":{"type":"function_call","call_id":"call_1","name":"shell","arguments":"{\"cmd\":\"step-1\"}"}}`+"\n", tsStr)
	for i := 2; i <= 105; i++ {
		cid := fmt.Sprintf("call_%d", i)
		fmt.Fprintf(&sb, `{"type":"response_item","timestamp":%q,"payload":{"type":"function_call","call_id":%q,"name":"shell","arguments":%q}}`+"\n",
			tsStr, cid, fmt.Sprintf(`{"cmd":"step-%d"}`, i))
		fmt.Fprintf(&sb, `{"type":"response_item","timestamp":%q,"payload":{"type":"function_call_output","call_id":%q,"output":"done"}}`+"\n",
			tsStr, cid)
	}
	if err := os.WriteFile(rolloutPath, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(rolloutPath, evTime, evTime)

	res, err := LoadConversationTranscriptForHome(home, Policy{}, KindCodex, "", convID, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("LoadConversationTranscriptForHome: %v", err)
	}
	if !res.InProgress {
		t.Fatal("expected explicit turn_started within 2h to report InProgress=true")
	}
	wantDeadline := evTime.Add(transcriptExplicitActiveMaxAge)
	if !res.ActiveUntil.Equal(wantDeadline) {
		t.Fatalf("ActiveUntil = %v, want %v", res.ActiveUntil, wantDeadline)
	}
	lastMsg := res.Messages[len(res.Messages)-1]
	if lastMsg.TotalTools != 105 || len(lastMsg.Tools) != 80 {
		t.Fatalf("loaded TotalTools=%d len(Tools)=%d, want 105 and 80", lastMsg.TotalTools, len(lastMsg.Tools))
	}

	// Advance virtual clock past 2h ActiveUntil -> InProgress becomes false and ActiveUntil is zero.
	*clock = wantDeadline.Add(time.Second)
	resExpired, err := LoadConversationTranscriptForHome(home, Policy{}, KindCodex, "", convID, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if resExpired.InProgress || !resExpired.ActiveUntil.IsZero() {
		t.Fatalf("expected expired turn to settle: InProgress=%v ActiveUntil=%v", resExpired.InProgress, resExpired.ActiveUntil)
	}

	// Verify 80-cap eviction deleted call_1 from openCalls: if turn_started was NOT open
	// (e.g. truncated head), evicted call_1 after 104 completed tools must NOT trigger 30m open-tool window!
	*clock = evTime.Add(10 * time.Minute) // > 5m implicit window, < 30m open-tool window
	noTurnStartConv := "conv-evicted-opencall"
	noTurnStartPath := filepath.Join(sessDir, "rollout-"+noTurnStartConv+".jsonl")
	linesNoTurn := strings.Replace(sb.String(), fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"turn_started"}}`+"\n", tsStr), "", 1)
	linesNoTurn = strings.Replace(linesNoTurn, convID, noTurnStartConv, 1)
	if err := os.WriteFile(noTurnStartPath, []byte(linesNoTurn), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(noTurnStartPath, evTime, evTime)
	resEvicted, err := LoadConversationTranscriptForHome(home, Policy{}, KindCodex, "", noTurnStartConv, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if resEvicted.InProgress {
		t.Fatal("evicted open tool call_1 leaked in openCalls and kept turn InProgress at +10m")
	}
}

func TestBatchBCodexRolloutAndSQLiteTranscriptAccuracy(t *testing.T) {
	baseNow := time.Date(2027, 1, 2, 15, 30, 0, 0, time.Local)
	clock := withVirtualTranscriptClock(t, baseNow)

	// 1. codexOutputIndicatesError JSON metadata exit_code & apply_patch verification failed.
	if !codexOutputIndicatesError(`{"output":"test suite failed","metadata":{"exit_code":1,"duration_seconds":0.4}}`) {
		t.Fatal("expected JSON metadata.exit_code=1 to indicate error")
	}
	if codexOutputIndicatesError(`{"output":"error: printed benign string in test","metadata":{"exit_code":0}}`) {
		t.Fatal("expected JSON metadata.exit_code=0 NOT to indicate error")
	}
	if !codexOutputIndicatesError("apply_patch verification failed: expected context line not found") {
		t.Fatal("expected 'apply_patch verification failed' to indicate error")
	}

	// 2. Timezone-less timestamp string closer to time.Local than UTC.
	localStr := baseNow.Add(-20 * time.Second).Format("2006-01-02 15:04:05")
	parsedLocal := parseTimestampString(localStr)
	if diff := baseNow.Add(-20*time.Second).Unix() - parsedLocal; diff < -1 || diff > 1 {
		t.Fatalf("parseTimestampString(%q) = %d, want ~%d", localStr, parsedLocal, baseNow.Add(-20*time.Second).Unix())
	}

	// 3. Codex JSONL rollout: object-typed mcp_tool_call args/output, item_completed updating
	// running call, future timestamp skew (> now + 5m) ignored, and turn_aborted marking open tool "error".
	home := t.TempDir()
	sessDir := filepath.Join(home, ".codex", "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	convAborted := "conv-codex-mcp-abort"
	abortedPath := filepath.Join(sessDir, "rollout-"+convAborted+".jsonl")
	recentTS := baseNow.Add(-15 * time.Second).UTC().Format(time.RFC3339)
	futureSkewTS := baseNow.Add(4 * time.Hour).UTC().Format(time.RFC3339)

	rolloutLines := []string{
		fmt.Sprintf(`{"type":"session_meta","timestamp":%q,"payload":{"id":%q,"cwd":%q}}`, recentTS, convAborted, home),
		fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"turn_started"}}`, recentTS),
		fmt.Sprintf(`{"type":"response_item","timestamp":%q,"payload":{"type":"message","role":"user","content":"check mcp"}}`, futureSkewTS),
		// Object-typed arguments + mcp_tool_call_output object result
		fmt.Sprintf(`{"type":"response_item","timestamp":%q,"payload":{"type":"mcp_tool_call","call_id":"mcp_1","tool":"search_docs","arguments":{"query":"webrtc turn"},"status":"in_progress"}}`, recentTS),
		fmt.Sprintf(`{"type":"response_item","timestamp":%q,"payload":{"type":"mcp_tool_call_output","call_id":"mcp_1","output":{"content":[{"type":"text","text":"TURN grey cloud"}]}}}`, recentTS),
		// Running shell call updated in-place by item_completed with non-zero exit_code
		fmt.Sprintf(`{"type":"response_item","timestamp":%q,"payload":{"type":"local_shell_call","call_id":"sh_1","status":"in_progress","action":{"command":["bash","-lc","go test ./broken"]}}}`, recentTS),
		fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"item_completed","item":{"id":"sh_1","type":"commandExecution","command":"go test ./broken","status":"completed","exit_code":1,"aggregated_output":"FAIL ./broken"}}}`, recentTS),
		// Still-open tool when turn_aborted fires -> must become "error", NOT "success"!
		fmt.Sprintf(`{"type":"response_item","timestamp":%q,"payload":{"type":"function_call","call_id":"open_on_abort","name":"shell","arguments":"{\"cmd\":\"sleep 99\"}"}}`, recentTS),
		fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"turn_aborted"}}`, recentTS),
	}
	if err := os.WriteFile(abortedPath, []byte(strings.Join(rolloutLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	resAbort, err := LoadConversationTranscriptForHome(home, Policy{}, KindCodex, "", convAborted, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("LoadConversationTranscriptForHome(aborted): %v", err)
	}
	if resAbort.InProgress {
		t.Fatal("turn_aborted transcript should have InProgress=false")
	}
	aMsg := resAbort.Messages[len(resAbort.Messages)-1]
	if len(aMsg.Tools) != 3 {
		t.Fatalf("expected 3 tools (no duplicate from item_completed), got %d: %+v", len(aMsg.Tools), aMsg.Tools)
	}
	if aMsg.Tools[0].Name != "search_docs" || aMsg.Tools[0].Summary != "webrtc turn" || aMsg.Tools[0].Status != "success" || !strings.Contains(aMsg.Tools[0].Output, "TURN grey cloud") {
		t.Fatalf("unexpected mcp_1 tool: %+v", aMsg.Tools[0])
	}
	if aMsg.Tools[1].Status != "error" || !strings.Contains(aMsg.Tools[1].Output, "FAIL ./broken") {
		t.Fatalf("item_completed failed to update sh_1 in-place: %+v", aMsg.Tools[1])
	}
	if aMsg.Tools[2].Status != "error" {
		t.Fatalf("open tool on turn_aborted got status=%q, want 'error'", aMsg.Tools[2].Status)
	}

	// 4. Future timestamp skew on an active turn must NOT suppress InProgress, and
	// fileTruncated (> 4 MiB) rollout with trailing non-terminal activity within 5m must be InProgress=true!
	convTrunc := "conv-truncated-active"
	truncPath := filepath.Join(sessDir, "rollout-"+convTrunc+".jsonl")
	tf, err := os.Create(truncPath)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fmt.Fprintf(tf, `{"type":"session_meta","timestamp":%q,"payload":{"id":%q,"cwd":%q}}`+"\n", recentTS, convTrunc, home)
	// Write > 4 MiB padding comment/messages so readBoundedTailWithFlag sets fileTruncated=true
	// and pushes turn_started out of the 4 MiB tail window.
	padChunk := fmt.Sprintf(`{"type":"response_item","timestamp":%q,"payload":{"type":"reasoning","summary":%q}}`+"\n",
		recentTS, strings.Repeat("x", 4096))
	for written := 0; written < maxTranscriptTailBytes+65536; written += len(padChunk) {
		_, _ = tf.WriteString(padChunk)
	}
	// Trailing non-terminal events + one skewed future timestamp line
	_, _ = fmt.Fprintf(tf, `{"type":"response_item","timestamp":%q,"payload":{"type":"message","role":"user","content":"continue"}}`+"\n", recentTS)
	_, _ = fmt.Fprintf(tf, `{"type":"response_item","timestamp":%q,"payload":{"type":"reasoning","summary":"thinking..."}}`+"\n", futureSkewTS)
	_ = tf.Close()
	_ = os.Chtimes(truncPath, baseNow.Add(-10*time.Second), baseNow.Add(-10*time.Second))

	resTrunc, err := LoadConversationTranscriptForHome(home, Policy{}, KindCodex, "", convTrunc, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !resTrunc.HasMore || !resTrunc.InProgress {
		t.Fatalf("expected truncated active rollout HasMore=true InProgress=true, got HasMore=%v InProgress=%v", resTrunc.HasMore, resTrunc.InProgress)
	}

	// 5. Codex SQLite: latestTurnTerminal overrides stale thread_items "inProgress",
	// string/object Arguments both decode, undated thread ignores shared sqliteModTimeWithWAL,
	// and newer .jsonl.zst wins over older SQLite!
	codexDir := filepath.Join(home, ".codex")
	histDBPath := filepath.Join(codexDir, "thread_history_1.sqlite")
	db, err := sql.Open("sqlite", histDBPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE thread_turns (thread_id TEXT, turn_id TEXT, status TEXT, started_at INTEGER, completed_at INTEGER, rollout_ordinal INTEGER)`,
		`CREATE TABLE thread_items (thread_id TEXT, turn_id TEXT, item_type TEXT, item_json TEXT, created_at_ms INTEGER, completed_at_ms INTEGER, rollout_ordinal INTEGER)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	startSec := baseNow.Add(-40 * time.Second).Unix()
	compSec := baseNow.Add(-20 * time.Second).Unix()
	// Thread A: interrupted turn in thread_turns, but stale "inProgress" item in thread_items!
	_, err = db.Exec(`INSERT INTO thread_turns VALUES (?, 't1', 'interrupted', ?, ?, 1)`, "sql-interrupted", startSec, compSec)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO thread_items VALUES
		('sql-interrupted', 't1', 'userMessage', '{"text":"deploy"}', ?, ?, 1),
		('sql-interrupted', 't1', 'functionCall', '{"name":"shell","status":"inProgress","arguments":"{\"cmd\":\"deploy.sh\"}"}', ?, NULL, 2),
		('sql-interrupted', 't1', 'mcpToolCall', '{"tool":"cf_kv","status":"completed","arguments":{"path":"/kv"},"result":"ok-val"}', ?, ?, 3)`,
		startSec*1000, startSec*1000, startSec*1000, startSec*1000, compSec*1000)
	if err != nil {
		t.Fatal(err)
	}

	// Thread B: undated thread (timestamps 0) inside freshly-modified shared SQLite DB.
	_, err = db.Exec(`INSERT INTO thread_turns VALUES ('sql-undated', 't0', 'inProgress', 0, NULL, 1)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO thread_items VALUES ('sql-undated', 't0', 'userMessage', '{"text":"ancient"}', 0, NULL, 1)`)
	if err != nil {
		t.Fatal(err)
	}

	// Thread C: has older SQLite turn at compSec (-20s), AND newer .jsonl.zst rollout at -5s!
	_, err = db.Exec(`INSERT INTO thread_turns VALUES ('sql-vs-zst', 't1', 'completed', ?, ?, 1)`, startSec, compSec)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO thread_items VALUES
		('sql-vs-zst', 't1', 'userMessage', '{"text":"old prompt"}', ?, ?, 1),
		('sql-vs-zst', 't1', 'agentMessage', '{"text":"old sqlite answer"}', ?, ?, 2)`,
		startSec*1000, startSec*1000, compSec*1000, compSec*1000)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	resSQLInterrupted, err := LoadConversationTranscriptForHome(home, Policy{}, KindCodex, "", "sql-interrupted", 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if resSQLInterrupted.InProgress {
		t.Fatal("interrupted thread_turns row MUST NOT let stale thread_items 'inProgress' force InProgress=true")
	}
	sqlTools := resSQLInterrupted.Messages[len(resSQLInterrupted.Messages)-1].Tools
	if len(sqlTools) != 2 || sqlTools[0].Summary != "deploy.sh" || sqlTools[0].Status != "error" || sqlTools[1].Summary != "/kv" {
		t.Fatalf("unexpected SQLite tools (string + object args): %+v", sqlTools)
	}

	resUndated, err := LoadConversationTranscriptForHome(home, Policy{}, KindCodex, "", "sql-undated", 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if resUndated.InProgress {
		t.Fatal("shared SQLite mtime/WAL must NOT mark undated thread InProgress=true")
	}

	zstTime := baseNow.Add(-5 * time.Second)
	zstTS := zstTime.UTC().Format(time.RFC3339)
	zstPath := filepath.Join(sessDir, "rollout-sql-vs-zst.jsonl.zst")
	zf, err := os.Create(zstPath)
	if err != nil {
		t.Fatal(err)
	}
	zw, err := zstd.NewWriter(zf)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fmt.Fprintf(zw, `{"type":"session_meta","timestamp":%q,"payload":{"id":"sql-vs-zst","cwd":%q}}`+"\n", zstTS, home)
	_, _ = fmt.Fprintf(zw, `{"type":"response_item","timestamp":%q,"payload":{"type":"message","role":"user","content":"new zst prompt"}}`+"\n", zstTS)
	_, _ = fmt.Fprintf(zw, `{"type":"response_item","timestamp":%q,"payload":{"type":"message","role":"assistant","content":"fresh zst answer"}}`+"\n", zstTS)
	_ = zw.Close()
	_ = zf.Close()
	_ = os.Chtimes(zstPath, zstTime, zstTime)

	resZst, err := LoadConversationTranscriptForHome(home, Policy{}, KindCodex, "", "sql-vs-zst", 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(resZst.Messages) != 2 || resZst.Messages[1].Text != "fresh zst answer" {
		t.Fatalf("expected newer .jsonl.zst to beat older SQLite, got %+v", resZst.Messages)
	}
	_ = clock
}

func TestBatchBAgyParallelGenericGrokDeepSeekErrorAndSQLiteImportGuards(t *testing.T) {
	baseNow := time.Date(2027, 1, 2, 16, 0, 0, 0, time.UTC)
	withVirtualTranscriptClock(t, baseNow)

	// 1. Parallel Antigravity GENERIC updates matched out-of-order by tool_call_id!
	home := t.TempDir()
	agyConv := "agy-parallel-1"
	agyLogDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", agyConv, ".system_generated", "logs")
	if err := os.MkdirAll(agyLogDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ts := baseNow.Add(-5 * time.Second).Format(time.RFC3339)
	agyLines := []string{
		fmt.Sprintf(`{"step_index":1,"type":"USER_INPUT","created_at":%q,"content":"<USER_REQUEST>parallel check</USER_REQUEST>"}`, ts),
		fmt.Sprintf(`{"step_index":2,"type":"PLANNER_RESPONSE","created_at":%q,"tool_calls":[{"call_id":"tc_read","name":"read_file","args":{"Path":"/a.go"}},{"call_id":"tc_cmd","name":"run_command","args":{"CommandLine":"go vet"}}]}`, ts),
		// Second tool finishes FIRST with ERROR, first tool finishes SECOND with DONE!
		fmt.Sprintf(`{"step_index":3,"type":"GENERIC","tool_call_id":"tc_cmd","status":"ERROR","created_at":%q,"content":"vet failed"}`, ts),
		fmt.Sprintf(`{"step_index":4,"type":"GENERIC","tool_call_id":"tc_read","status":"DONE","created_at":%q,"content":"package a"}`, ts),
		fmt.Sprintf(`{"step_index":5,"type":"PLANNER_RESPONSE","created_at":%q,"content":"finished check"}`, ts),
	}
	if err := os.WriteFile(filepath.Join(agyLogDir, "transcript.jsonl"), []byte(strings.Join(agyLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	agyRes, err := LoadConversationTranscriptForHome(home, Policy{}, KindAgy, "", agyConv, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(agyRes.Messages) != 2 || len(agyRes.Messages[1].Tools) != 2 {
		t.Fatalf("unexpected agy parallel messages: %+v", agyRes.Messages)
	}
	t0, t1 := agyRes.Messages[1].Tools[0], agyRes.Messages[1].Tools[1]
	if t0.Name != "read_file" || t0.Status != "success" || t0.Output != "package a" {
		t.Fatalf("parallel tool[0] (read_file) mismatched: %+v", t0)
	}
	if t1.Name != "run_command" || t1.Status != "error" || t1.Output != "vet failed" {
		t.Fatalf("parallel tool[1] (run_command) mismatched: %+v", t1)
	}

	// 2. Grok & DeepSeek mark still-open tools "error" on explicit cancelled/error events.
	grokConv := "grok-cancel-1"
	grokDir := filepath.Join(home, ".grok", "sessions", "%2Ftmp", grokConv)
	if err := os.MkdirAll(grokDir, 0o755); err != nil {
		t.Fatal(err)
	}
	grokLines := strings.Join([]string{
		`{"sessionUpdate":"user_message","content":{"text":"build"}}`,
		`{"sessionUpdate":"tool_call","toolCallId":"g1","name":"shell","status":"running","rawInput":{"command":"make"}}`,
		`{"sessionUpdate":"cancelled"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(grokDir, "updates.jsonl"), []byte(grokLines), 0o600); err != nil {
		t.Fatal(err)
	}
	grokRes, err := LoadConversationTranscriptForHome(home, Policy{}, KindGrok, "", grokConv, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if grokRes.InProgress || len(grokRes.Messages) != 2 || grokRes.Messages[1].Tools[0].Status != "error" {
		t.Fatalf("Grok cancelled open tool should settle as error: %+v", grokRes)
	}

	dshConv := "dsh-err-1"
	t.Setenv("DSH_HOME", filepath.Join(home, ".dsh"))
	dshDir := filepath.Join(home, ".dsh", "sessions", dshConv)
	if err := os.MkdirAll(dshDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dshLines := strings.Join([]string{
		fmt.Sprintf(`{"type":"user","cwd":%q,"text":"run","timestamp":%q}`, home, ts),
		fmt.Sprintf(`{"type":"tool_call","id":"d1","name":"bash","status":"running","command":"cargo test","timestamp":%q}`, ts),
		fmt.Sprintf(`{"type":"error","timestamp":%q}`, ts),
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dshDir, "events.jsonl"), []byte(dshLines), 0o600); err != nil {
		t.Fatal(err)
	}
	dshRes, err := LoadConversationTranscriptForHome(home, Policy{}, KindDeepSeek, "", dshConv, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if dshRes.InProgress || len(dshRes.Messages) != 2 || dshRes.Messages[1].Tools[0].Status != "error" {
		t.Fatalf("DeepSeek errored open tool should settle as error: %+v", dshRes)
	}

	// 3. SQLite busy guard + URL-encoded sqliteVacuumInto + safe dir chain in EnsureAgyConversationImported.
	if !isSQLiteBusyOrLockedErr(errors.New("database is locked (5) (SQLITE_BUSY)")) {
		t.Fatal("expected SQLITE_BUSY to be recognized by isSQLiteBusyOrLockedErr")
	}
	specialHome := filepath.Join(t.TempDir(), "user#hash%20space")
	clientConvDir := filepath.Join(specialHome, ".gemini", "antigravity", "conversations")
	if err := os.MkdirAll(clientConvDir, 0o700); err != nil {
		t.Fatal(err)
	}
	srcDB := filepath.Join(clientConvDir, "import-special.db")
	sdb, err := sql.Open("sqlite", srcDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sdb.Exec(`CREATE TABLE meta (k TEXT, v TEXT); INSERT INTO meta VALUES ('ok', '1');`); err != nil {
		t.Fatal(err)
	}
	_ = sdb.Close()

	if err := EnsureAgyConversationImported(specialHome, "import-special"); err != nil {
		t.Fatalf("EnsureAgyConversationImported with '#' and '%%20' in path failed: %v", err)
	}
	dstDB := filepath.Join(specialHome, ".gemini", "antigravity-cli", "conversations", "import-special.db")
	if _, err := os.Stat(dstDB); err != nil {
		t.Fatalf("imported DB missing at %s: %v", dstDB, err)
	}

	// Symlinked/junction .gemini/antigravity-cli must be rejected by EnsureAgyConversationImported!
	unsafeHome := filepath.Join(t.TempDir(), "unsafe-home")
	if err := os.MkdirAll(filepath.Join(unsafeHome, ".gemini", "antigravity", "conversations"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unsafeHome, ".gemini", "antigravity", "conversations", "c1.pb"), []byte("pb"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideTarget := t.TempDir()
	if createTestDirLinkOrJunction(t, outsideTarget, filepath.Join(unsafeHome, ".gemini", "antigravity-cli")) {
		if err := EnsureAgyConversationImported(unsafeHome, "c1"); err == nil {
			t.Fatal("EnsureAgyConversationImported should reject symlink/junction antigravity-cli dir")
		}
	}
}

func TestBatchBClaudePartialStreamDedupACPSessionLoadAndDetachedStdoutDrain(t *testing.T) {
	// 1. Claude --include-partial-messages progressive multi-block dedup.
	p := NewStreamParser(KindClaude)
	frames := []string{
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_01"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Step 1"}}}`,
		// Partial assistant snapshot 1: block 0 grew from "Step 1" -> "Step 1 done"
		`{"type":"assistant","message":{"id":"msg_01","content":[{"type":"thinking","thinking":"Step 1 done"}]}}`,
		// Partial assistant snapshot 2: block 0 unchanged, block 1 text "Hello" appears
		`{"type":"assistant","message":{"id":"msg_01","content":[{"type":"thinking","thinking":"Step 1 done"},{"type":"text","text":"Hello"}]}}`,
		// Partial assistant snapshot 3: block 0 unchanged, block 1 grew to "Hello world", block 2 tool_use
		`{"type":"assistant","message":{"id":"msg_01","content":[{"type":"thinking","thinking":"Step 1 done"},{"type":"text","text":"Hello world"},{"type":"tool_use","id":"tu_1","name":"Bash","input":{"command":"ls"}}]}}`,
		// Duplicate final assistant snapshot for msg_01
		`{"type":"assistant","message":{"id":"msg_01","content":[{"type":"thinking","thinking":"Step 1 done"},{"type":"text","text":"Hello world"},{"type":"tool_use","id":"tu_1","name":"Bash","input":{"command":"ls"}}]}}`,
		// Tool result followed by second assistant message msg_02
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu_1","content":"file.go"}]}}`,
		`{"type":"assistant","message":{"id":"msg_02","content":[{"type":"text","text":" Done!"}]}}`,
	}
	var gotThinking, gotText strings.Builder
	toolStarts := 0
	for _, line := range frames {
		for _, ev := range p.ParseLine(line) {
			switch ev.Kind {
			case protocol.AgentEventThinkingDelta:
				gotThinking.WriteString(ev.Text)
			case protocol.AgentEventTextDelta:
				gotText.WriteString(ev.Text)
			case protocol.AgentEventToolStart:
				toolStarts++
			}
		}
	}
	if gotThinking.String() != "Step 1 done" {
		t.Fatalf("Claude ThinkingDelta = %q, want %q (no duplicate prefix!)", gotThinking.String(), "Step 1 done")
	}
	if gotText.String() != "Hello world Done!" {
		t.Fatalf("Claude TextDelta = %q, want %q (no duplicate prefix!)", gotText.String(), "Hello world Done!")
	}
	if toolStarts != 1 {
		t.Fatalf("toolStarts = %d, want 1", toolStarts)
	}

	// 2. Standard ACP session/load fallback when session/resume returns -32601,
	// and errInteractiveFallback (NEVER session/new!) when both fail for convID != "".
	mockExe := buildBatchBMockCLI(t)
	ws := t.TempDir()
	runner := NewRunner()
	defer runner.Close()

	t.Run("acp_session_load_succeeds_after_resume_32601", func(t *testing.T) {
		t.Setenv("AGENTCLI_TEST_MOCK_MODE", "acp_session_load_ok")
		var texts strings.Builder
		res, runErr := runner.runGenericACPStream(context.Background(), StreamRunRequest{
			Agent: DetectedAgent{
				ID:           "mock-acp",
				Name:         "Mock ACP",
				Kind:         KindCustom,
				Custom:       true,
				CustomMode:   CustomModeACP,
				BinaryPath:   mockExe,
				ACPArgs:      []string{"--acp"},
				Available:    true,
				Enabled:      true,
				SupportsACP:  true,
				Capabilities: CLICapabilities{Probed: true, GenericACP: true},
			},
			Cwd:            ws,
			Prompt:         "continue please",
			ConversationID: "existing-conv-42",
			OnEvent: func(ev protocol.AgentStreamEvent) {
				if ev.Kind == protocol.AgentEventTextDelta {
					texts.WriteString(ev.Text)
				}
			},
		}, ws)
		if runErr != nil {
			t.Fatalf("runGenericACPStream(session/load): %v", runErr)
		}
		if res.ConversationID != "existing-conv-42" || !strings.Contains(texts.String(), "resumed via session/load") {
			t.Fatalf("unexpected session/load result: res=%+v text=%q", res, texts.String())
		}
	})

	t.Run("acp_both_resume_and_load_fail_returns_fallback_without_session_new", func(t *testing.T) {
		t.Setenv("AGENTCLI_TEST_MOCK_MODE", "acp_session_both_fail")
		_, runErr := runner.runGenericACPStream(context.Background(), StreamRunRequest{
			Agent: DetectedAgent{
				ID:           KindOpenCode,
				Name:         "OpenCode",
				Kind:         KindOpenCode,
				BinaryPath:   mockExe,
				Available:    true,
				Enabled:      true,
				SupportsACP:  true,
				Capabilities: CLICapabilities{Probed: true, GenericACP: true, GenericACPFlag: true},
			},
			Cwd:            ws,
			Prompt:         "continue please",
			ConversationID: "existing-conv-42",
		}, ws)
		if !errors.Is(runErr, errInteractiveFallback) {
			t.Fatalf("expected errInteractiveFallback when resume+load both fail, got %v", runErr)
		}
	})

	// 3. interactive_claude.go + managedInteractiveProc.finishProcess unblocks promptly
	// even when a detached grandchild inherits stdout!
	t.Run("claude_detached_grandchild_inheriting_stdout_drains_promptly", func(t *testing.T) {
		t.Setenv("AGENTCLI_TEST_MOCK_MODE", "claude_detached_grandchild")
		doneCh := make(chan struct{})
		var res StreamRunResult
		var runErr error
		var gotText strings.Builder
		go func() {
			defer close(doneCh)
			res, runErr = runner.runClaudeInteractiveStream(context.Background(), StreamRunRequest{
				Agent: DetectedAgent{
					ID:           KindClaude,
					Name:         "Claude Code",
					Kind:         KindClaude,
					BinaryPath:   mockExe,
					Available:    true,
					Enabled:      true,
					Capabilities: CLICapabilities{Probed: true, ClaudeInteractiveStream: true},
				},
				Cwd:    ws,
				Prompt: "hi",
				OnEvent: func(ev protocol.AgentStreamEvent) {
					if ev.Kind == protocol.AgentEventTextDelta {
						gotText.WriteString(ev.Text)
					}
				},
			}, ws)
		}()
		select {
		case <-doneCh:
		case <-time.After(5 * time.Second):
			t.Fatal("runClaudeInteractiveStream wedged on grandchild holding inherited stdout!")
		}
		if runErr != nil || res.ConversationID != "claude-conv-1" || !strings.Contains(gotText.String(), "hello from claude") {
			t.Fatalf("unexpected claude result: res=%+v err=%v text=%q", res, runErr, gotText.String())
		}
		runner.mu.Lock()
		stillActive := runner.activeRun != nil
		runner.mu.Unlock()
		if stillActive {
			t.Fatal("Runner.activeRun was not released after finishProcess")
		}
	})
}

func TestBatchBBinaryCollisionSignaturesAndGitCapsUntrackedDiffWorktree(t *testing.T) {
	// 1. Collision-prone binary --version & --help signature validation (goose, dsh, kiro, agent).
	gooseSpec := builtInSpec{ID: KindGoose, BinaryName: "goose"}
	if isVersionCompatibleWithBuiltIn(gooseSpec, "/usr/local/bin/goose", "goose version: v3.24.1", "linux") {
		t.Fatal("pressly goose version banner must be rejected")
	}
	if isHelpCompatibleWithBuiltIn(KindGoose, "goose", "Usage: goose [OPTIONS] DRIVER DBSTRING COMMAND\n  up-by-one  Migrate the DB up by 1") {
		t.Fatal("pressly goose SQL migration --help must be rejected")
	}
	if !isVersionCompatibleWithBuiltIn(gooseSpec, "/usr/local/bin/goose", "1.0.23", "linux") ||
		!isHelpCompatibleWithBuiltIn(KindGoose, "goose", "Block Goose AI Agent\nCommands:\n  session   Start or resume a session\n  acp       Run ACP server") {
		t.Fatal("valid Block Goose CLI should be accepted")
	}

	dshSpec := builtInSpec{ID: KindDeepSeek, BinaryName: "dsh"}
	if isVersionCompatibleWithBuiltIn(dshSpec, "/usr/bin/dsh", "Dancer's shell, version 0.25.10", "linux") {
		t.Fatal("Dancer's shell dsh --version must be rejected")
	}
	if isHelpCompatibleWithBuiltIn(KindDeepSeek, "dsh", "Dancer's shell (distributed shell)\n --machine-file  list of machines") {
		t.Fatal("Dancer's shell dsh --help must be rejected")
	}
	if !isVersionCompatibleWithBuiltIn(dshSpec, "/usr/local/bin/dsh", "dsh 0.4.2", "linux") ||
		!isHelpCompatibleWithBuiltIn(KindDeepSeek, "dsh", "DeepSeek Harness CLI\nFlags:\n  --prompt   Prompt text\n  --json     Stream JSON") {
		t.Fatal("valid DeepSeek Harness dsh should be accepted")
	}

	kiroSpec := builtInSpec{ID: KindKiro, BinaryName: "kiro-cli", AltBinaryNames: []string{"kiro"}}
	if isVersionCompatibleWithBuiltIn(kiroSpec, "/usr/local/bin/kiro", "1.96.0\n8f3e2a1b4c5d6e7f890123456789abcdef012345\nx64", "darwin") {
		t.Fatal("3-line Electron IDE kiro --version must be rejected")
	}
	if isHelpCompatibleWithBuiltIn(KindKiro, "kiro", "Usage: kiro [options][paths...]\n  --install-extension <ext-id>\n  --list-extensions") {
		t.Fatal("Electron IDE kiro --help must be rejected")
	}
	if !isVersionCompatibleWithBuiltIn(kiroSpec, "/usr/local/bin/kiro", "kiro-cli 0.2.0", "darwin") ||
		!isHelpCompatibleWithBuiltIn(KindKiro, "kiro", "Kiro CLI\nCommands:\n  chat  Interactive chat\n  acp   Start ACP server") {
		t.Fatal("valid Kiro CLI should be accepted")
	}

	cursorSpec := builtInSpec{ID: KindCursor, BinaryName: "cursor-agent", AltBinaryNames: []string{"agent"}}
	if isVersionCompatibleWithBuiltIn(cursorSpec, "/usr/local/bin/agent", "1.2.3", "linux") {
		t.Fatal("generic 'agent' returning bare '1.2.3' without cursor signature must be rejected")
	}
	if isHelpCompatibleWithBuiltIn(KindCursor, "agent", "Acme Monitoring Agent\nUsage: agent start") {
		t.Fatal("generic 'agent' --help without 'cursor' must be rejected")
	}
	if !isVersionCompatibleWithBuiltIn(cursorSpec, "/usr/local/bin/agent", "cursor-agent 0.9.1", "linux") ||
		!isHelpCompatibleWithBuiltIn(KindCursor, "agent", "Cursor Agent CLI\nUsage: agent [options]") {
		t.Fatal("valid Cursor Agent CLI should be accepted")
	}

	// 2. GitStatusInfo 300-entry cap + Dirty:true, GitDiff untracked '+' hunks,
	// worktree LastIndexByte('-'), and ApplyTaskWorktreeInRoots git reset of intent-to-add.
	ctx := context.Background()
	repoRoot := t.TempDir()
	initTestGitRepo(t, repoRoot)
	if err := os.WriteFile(filepath.Join(repoRoot, "base.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repoRoot, "add", "base.txt")
	runTestGit(t, repoRoot, "commit", "-m", "base")

	// Create 1 untracked file first and verify GitDiff synthesizes bounded '+' hunk while ignoring .deskpeer-worktrees.
	if err := os.WriteFile(filepath.Join(repoRoot, "untracked.go"), []byte("package main\nfunc hi() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoRoot, WorktreesDirName, "dummy"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, WorktreesDirName, "dummy", "ignore.txt"), []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	diff, err := GitDiff(ctx, repoRoot, "")
	if err != nil {
		t.Fatalf("GitDiff: %v", err)
	}
	if len(diff.Files) != 1 || diff.Files[0].Path != "untracked.go" {
		t.Fatalf("expected [untracked.go] in GitDiff, got %+v", diff.Files)
	}
	uf := diff.Files[0]
	if uf.Additions != 2 || len(uf.Hunks) != 1 || len(uf.Hunks[0].Lines) != 2 || uf.Hunks[0].Lines[0] != "+package main" {
		t.Fatalf("expected synthesized '+' hunk for untracked.go, got %+v", uf)
	}

	// Create Managed Worktree with hyphenated agentID ("my-claude-bot") -> ListTaskWorktrees preserves "my-claude-bot",
	// and ApplyTaskWorktreeInRoots applies untracked file AND resets intent-to-add in cleanWT!
	_ = os.RemoveAll(filepath.Join(repoRoot, WorktreesDirName))
	wtInfo, wtCwd, err := CreateTaskWorktreeInRoots(ctx, repoRoot, "my-claude-bot", []string{repoRoot})
	if err != nil {
		t.Fatalf("CreateTaskWorktreeInRoots: %v", err)
	}
	t.Cleanup(func() {
		_ = RemoveTaskWorktreeInRoots(ctx, repoRoot, wtInfo.Path, []string{repoRoot})
	})

	listed, err := ListTaskWorktreesInRoots(ctx, repoRoot, []string{repoRoot})
	if err != nil || len(listed) != 1 {
		t.Fatalf("ListTaskWorktreesInRoots: list=%+v err=%v", listed, err)
	}
	if listed[0].AgentID != "my-claude-bot" {
		t.Fatalf("ListTaskWorktreesInRoots AgentID = %q, want 'my-claude-bot' (LastIndexByte '-')", listed[0].AgentID)
	}

	wtNewFile := filepath.Join(wtCwd, "from_wt.txt")
	if err := os.WriteFile(wtNewFile, []byte("from worktree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyTaskWorktreeInRoots(ctx, repoRoot, wtInfo.Path, []string{repoRoot}); err != nil {
		t.Fatalf("ApplyTaskWorktreeInRoots: %v", err)
	}
	appliedBytes, err := os.ReadFile(filepath.Join(repoRoot, "from_wt.txt"))
	if err != nil || string(appliedBytes) != "from worktree\n" {
		t.Fatalf("from_wt.txt not applied to repoRoot: data=%q err=%v", string(appliedBytes), err)
	}
	// Verify intent-to-add (" A") was reset back to untracked ("??") inside wtCwd!
	wtPorcelain := runTestGit(t, wtCwd, "status", "--porcelain=v1", "--", "from_wt.txt")
	if !strings.HasPrefix(wtPorcelain, "?? ") {
		t.Fatalf("expected intent-to-add entry reset back to '?? ' in worktree, got %q", wtPorcelain)
	}

	// Now create 340 untracked files in repoRoot and verify GitStatusInfo caps at 300 with Dirty:true.
	bulkDir := filepath.Join(repoRoot, "bulk")
	if err := os.MkdirAll(bulkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 340; i++ {
		if err := os.WriteFile(filepath.Join(bulkDir, fmt.Sprintf("f_%03d.txt", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	st, err := GitStatusInfo(ctx, repoRoot)
	if err != nil {
		t.Fatalf("GitStatusInfo: %v", err)
	}
	if !st.Dirty || len(st.UntrackedFiles) != maxGitStatusFilesPerList {
		t.Fatalf("GitStatusInfo Dirty=%v len(UntrackedFiles)=%d, want Dirty=true len=%d",
			st.Dirty, len(st.UntrackedFiles), maxGitStatusFilesPerList)
	}
}
