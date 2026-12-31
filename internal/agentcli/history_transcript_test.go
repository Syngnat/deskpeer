package agentcli

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestLoadConversationTranscriptAgyMergesStepsAndPrefersNewerCLIStore(t *testing.T) {
	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	proj := filepath.Join(allowedRoot, "deskpeer")
	secretProj := filepath.Join(home, "secret-proj")
	for _, d := range []string{proj, secretProj} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	convID := "conv-agy-history-1"
	secretConvID := "conv-agy-secret-1"

	// Seed Antigravity summary DB to verify AllowedRoots policy check.
	dbPath := createSyntheticAgySummariesDB(t, home)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open summary db: %v", err)
	}
	defer db.Close()
	ins := `INSERT INTO conversation_summaries (conversation_id, title, preview, last_modified_time, workspace_uris, nesting_depth, killed, source) VALUES (?, ?, ?, ?, ?, 0, 0, '')`
	if _, err := db.Exec(ins, convID, "Pull Code", "", "2026-12-14 10:00:00+00:00", `["`+makeFileURIForTest(proj)+`"]`); err != nil {
		t.Fatalf("insert allowed summary: %v", err)
	}
	if _, err := db.Exec(ins, secretConvID, "Secret", "", "2026-12-14 10:00:00+00:00", `["`+makeFileURIForTest(secretProj)+`"]`); err != nil {
		t.Fatalf("insert secret summary: %v", err)
	}

	// Write older transcript in Client brain dir.
	clientLog := filepath.Join(home, ".gemini", "antigravity", "brain", convID, ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(clientLog), 0o755); err != nil {
		t.Fatalf("mkdir client log: %v", err)
	}
	clientBody := strings.Join([]string{
		`{"type":"SYSTEM_MESSAGE","source":"SYSTEM","content":"ignored system"}`,
		`{"type":"USER_INPUT","source":"USER_EXPLICIT","created_at":"2026-12-14T09:00:00Z","content":"<USER_REQUEST>\nPull code and build\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nlocal time\n</ADDITIONAL_METADATA>"}`,
		`{"type":"PLANNER_RESPONSE","source":"MODEL","created_at":"2026-12-14T09:00:05Z","model":"gemini-4","thinking":"Checking git status.","tool_calls":[{"name":"run_command","args":{"CommandLine":"git pull"}}]}`,
		`{"type":"GENERIC","source":"MODEL","content":"tool output"}`,
		`{"type":"PLANNER_RESPONSE","source":"MODEL","created_at":"2026-12-14T09:00:10Z","model":"gemini-4","content":"Done! Pulled latest code."}`,
	}, "\n") + "\n"
	if err := os.WriteFile(clientLog, []byte(clientBody), 0o600); err != nil {
		t.Fatalf("write client transcript: %v", err)
	}
	oldTime := time.Now().Add(-2 * time.Minute)
	_ = os.Chtimes(clientLog, oldTime, oldTime)

	// Write secret conversation transcript outside allowed roots.
	secretLog := filepath.Join(home, ".gemini", "antigravity", "brain", secretConvID, ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(secretLog), 0o755); err != nil {
		t.Fatalf("mkdir secret log: %v", err)
	}
	if err := os.WriteFile(secretLog, []byte(`{"type":"USER_INPUT","content":"<USER_REQUEST>\ntop secret\n</USER_REQUEST>"}`+"\n"), 0o600); err != nil {
		t.Fatalf("write secret log: %v", err)
	}

	policy := Policy{AllowedRoots: []string{allowedRoot}}

	// Secret conversation must not be leaked even if caller passes an allowed cwd.
	secRes, err := LoadConversationTranscriptForHome(home, policy, KindAgy, proj, secretConvID, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("unexpected error for secret conv: %v", err)
	}
	if len(secRes.Messages) != 0 {
		t.Fatalf("expected 0 messages for unauthorized agy workspace, got %+v", secRes.Messages)
	}

	// Client transcript loads cleanly with merged assistant turn.
	res, err := LoadConversationTranscriptForHome(home, policy, KindAgy, proj, convID, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("LoadConversationTranscriptForHome(client) failed: %v", err)
	}
	if len(res.Messages) != 2 {
		t.Fatalf("expected 2 merged messages (user + assistant), got %d: %+v", len(res.Messages), res.Messages)
	}
	if res.Messages[0].Role != "user" || res.Messages[0].Text != "Pull code and build" {
		t.Fatalf("unexpected user message: %+v", res.Messages[0])
	}
	asst := res.Messages[1]
	if asst.Role != "assistant" || asst.Text != "Done! Pulled latest code." || asst.Thinking != "Checking git status." || asst.Model != "gemini-4" {
		t.Fatalf("unexpected assistant message: %+v", asst)
	}
	if len(asst.Tools) != 1 || asst.Tools[0].Name != "run_command" || asst.Tools[0].Summary != "git pull" {
		t.Fatalf("unexpected assistant tools: %+v", asst.Tools)
	}

	// Now write a newer CLI transcript in antigravity-cli brain dir: loader must pick it!
	cliLog := filepath.Join(home, ".gemini", "antigravity-cli", "brain", convID, ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(cliLog), 0o755); err != nil {
		t.Fatalf("mkdir cli log: %v", err)
	}
	cliBody := clientBody + `{"type":"USER_INPUT","source":"USER_EXPLICIT","created_at":"2026-12-14T09:05:00Z","content":"<USER_REQUEST>\nNow run tests\n</USER_REQUEST>"}` + "\n" +
		`{"type":"PLANNER_RESPONSE","source":"MODEL","created_at":"2026-12-14T09:05:10Z","content":"All tests pass."}` + "\n"
	if err := os.WriteFile(cliLog, []byte(cliBody), 0o600); err != nil {
		t.Fatalf("write cli transcript: %v", err)
	}
	newTime := time.Now()
	_ = os.Chtimes(cliLog, newTime, newTime)

	res2, err := LoadConversationTranscriptForHome(home, policy, KindAgy, proj, convID, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("LoadConversationTranscriptForHome(cli) failed: %v", err)
	}
	if len(res2.Messages) != 4 || res2.Messages[2].Text != "Now run tests" || res2.Messages[3].Text != "All tests pass." {
		t.Fatalf("expected newer CLI transcript with 4 messages, got %+v", res2.Messages)
	}
}

func TestLoadConversationTranscriptClaudeAndCodexFilterNoiseAndRespectBudget(t *testing.T) {
	home := t.TempDir()
	allowedRoot := filepath.Join(home, "workspaces")
	proj := filepath.Join(allowedRoot, "app")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatalf("mkdir proj: %v", err)
	}
	policy := Policy{AllowedRoots: []string{allowedRoot}}

	// 1. Claude transcript
	claudeConv := "claude-conv-1"
	claudeFile := filepath.Join(home, ".claude", "projects", "-workspaces-app", claudeConv+".jsonl")
	if err := os.MkdirAll(filepath.Dir(claudeFile), 0o755); err != nil {
		t.Fatalf("mkdir claude: %v", err)
	}
	cwdJSON, _ := json.Marshal(proj)
	claudeLines := []string{
		`{"type":"user","isMeta":true,"cwd":` + string(cwdJSON) + `,"message":{"role":"user","content":"<system-reminder>skip me</system-reminder>"}}`,
		`{"type":"user","cwd":` + string(cwdJSON) + `,"timestamp":"2026-12-14T10:00:00Z","message":{"role":"user","content":"Fix login bug"}}`,
		`{"type":"assistant","cwd":` + string(cwdJSON) + `,"timestamp":"2026-12-14T10:00:01Z","message":{"role":"assistant","model":"claude-sonnet","content":[{"type":"thinking","thinking":"Inspect auth.go"}]}}`,
		`{"type":"assistant","cwd":` + string(cwdJSON) + `,"timestamp":"2026-12-14T10:00:02Z","message":{"role":"assistant","model":"claude-sonnet","content":[{"type":"tool_use","name":"Read","input":{"file_path":"auth.go"}}]}}`,
		`{"type":"user","cwd":` + string(cwdJSON) + `,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"file contents"}]}}`,
		`{"type":"assistant","cwd":` + string(cwdJSON) + `,"timestamp":"2026-12-14T10:00:05Z","message":{"role":"assistant","model":"claude-sonnet","content":[{"type":"text","text":"Fixed login timeout."}]}}`,
		`{"type":"assistant","isSidechain":true,"cwd":` + string(cwdJSON) + `,"message":{"role":"assistant","content":[{"type":"text","text":"sidechain ignored"}]}}`,
	}
	if err := os.WriteFile(claudeFile, []byte(strings.Join(claudeLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("write claude jsonl: %v", err)
	}

	cRes, err := LoadConversationTranscriptForHome(home, policy, KindClaude, proj, claudeConv, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("load claude transcript failed: %v", err)
	}
	if len(cRes.Messages) != 2 {
		t.Fatalf("expected 2 claude messages, got %d: %+v", len(cRes.Messages), cRes.Messages)
	}
	if cRes.Messages[0].Text != "Fix login bug" {
		t.Fatalf("unexpected claude user msg: %+v", cRes.Messages[0])
	}
	if cRes.Messages[1].Text != "Fixed login timeout." || cRes.Messages[1].Thinking != "Inspect auth.go" || len(cRes.Messages[1].Tools) != 1 || cRes.Messages[1].Tools[0].Name != "Read" {
		t.Fatalf("unexpected claude assistant msg: %+v", cRes.Messages[1])
	}

	// 2. Codex transcript
	codexConv := "019d9c00-1111-7000-8000-abcdef123456"
	codexFile := filepath.Join(home, ".codex", "sessions", "2026", "12", "14", "rollout-2026-12-14-"+codexConv+".jsonl")
	if err := os.MkdirAll(filepath.Dir(codexFile), 0o755); err != nil {
		t.Fatalf("mkdir codex: %v", err)
	}
	codexLines := []string{
		`{"type":"session_meta","timestamp":"2026-12-14T11:00:00Z","payload":{"id":"` + codexConv + `","cwd":` + string(cwdJSON) + `}}`,
		`{"type":"response_item","timestamp":"2026-12-14T11:00:01Z","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"dev prompt"}]}}`,
		`{"type":"response_item","timestamp":"2026-12-14T11:00:02Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"# AGENTS.md instructions\n<INSTRUCTIONS>rules</INSTRUCTIONS>"},{"type":"input_text","text":"<environment_context>\n<cwd>/tmp</cwd>\n</environment_context>"}]}}`,
		`{"type":"response_item","timestamp":"2026-12-14T11:00:03Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Explain NAT traversal"}]}}`,
		`{"type":"response_item","timestamp":"2026-12-14T11:00:04Z","payload":{"type":"reasoning","summary":[{"text":"Reviewing ICE setup"}]}}`,
		`{"type":"response_item","timestamp":"2026-12-14T11:00:05Z","payload":{"type":"function_call","name":"shell","arguments":"{\"command\":\"git status\"}"}}`,
		`{"type":"response_item","timestamp":"2026-12-14T11:00:06Z","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"DeskPeer uses ICE with STUN/TURN fallback."}]}}`,
	}
	if err := os.WriteFile(codexFile, []byte(strings.Join(codexLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("write codex jsonl: %v", err)
	}

	xRes, err := LoadConversationTranscriptForHome(home, policy, KindCodex, proj, codexConv, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("load codex transcript failed: %v", err)
	}
	if len(xRes.Messages) != 2 {
		t.Fatalf("expected 2 codex messages (boilerplate filtered), got %d: %+v", len(xRes.Messages), xRes.Messages)
	}
	if xRes.Messages[0].Text != "Explain NAT traversal" {
		t.Fatalf("unexpected codex user msg: %+v", xRes.Messages[0])
	}
	if xRes.Messages[1].Text != "DeskPeer uses ICE with STUN/TURN fallback." ||
		xRes.Messages[1].Thinking != "Reviewing ICE setup" ||
		len(xRes.Messages[1].Tools) != 1 || xRes.Messages[1].Tools[0].Summary != "git status" {
		t.Fatalf("unexpected codex assistant msg: %+v", xRes.Messages[1])
	}

	// 3. Budget packing keeps newest messages and stays strictly under SCTP frame limit.
	many := make([]protocol.AgentHistoryMessage, 0, 30)
	for i := 0; i < 30; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		many = append(many, protocol.AgentHistoryMessage{
			Role: role,
			Text: strings.Repeat("a", 2500),
		})
	}
	packed := packTranscriptMessages(many, false, false, 40, 12*1024)
	if !packed.HasMore || packed.TotalMessages != 30 || len(packed.Messages) == 0 || len(packed.Messages) >= 30 {
		t.Fatalf("unexpected packed result: total=%d kept=%d hasMore=%v", packed.TotalMessages, len(packed.Messages), packed.HasMore)
	}
	wire, err := protocol.MarshalAgentMessage(protocol.AgentMessage{
		Type:           protocol.AgentMsgHistoryMessages,
		RequestID:      "req-budget",
		AgentID:        KindAgy,
		ConversationID: "conv-budget",
		Messages:       packed.Messages,
		HasMore:        packed.HasMore,
		TotalMessages:  packed.TotalMessages,
	})
	if err != nil || len(wire) > protocol.AgentMaxMessageBytes {
		t.Fatalf("packed history_messages failed wire bound: err=%v len=%d", err, len(wire))
	}
}

func TestLoadConversationTranscriptRestoresToolOutputs(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "repo")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	policy := Policy{AllowedRoots: []string{proj}}

	// 1. Antigravity transcript: GENERIC rows populate preceding PLANNER_RESPONSE tool_calls outputs.
	agyConv := "conv-agy-tool-out"
	agyLog := filepath.Join(home, ".gemini", "antigravity", "brain", agyConv, ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(agyLog), 0o755); err != nil {
		t.Fatal(err)
	}
	agyLines := []string{
		`{"step_index":0,"type":"USER_INPUT","content":"<USER_REQUEST>\ncheck git\n</USER_REQUEST>","created_at":"2026-12-14T12:00:00Z"}`,
		`{"step_index":1,"type":"PLANNER_RESPONSE","model":"gemini-4-neon-high","thinking":"Inspecting repo status.","tool_calls":[{"name":"update_focus","args":{"focus":"\"checking\""}},{"name":"run_command","args":{"CommandLine":"\"git status -s\""}},{"name":"read_file","args":{"Path":"\"d:\\\\Work\\\\CodeRepos\\\\GoNavi\\\\row_diff.go\""}}],"created_at":"2026-12-14T12:00:01Z"}`,
		`{"step_index":2,"type":"GENERIC","status":"DONE","content":"OK","created_at":"2026-12-14T12:00:02Z"}`,
		`{"step_index":3,"type":"GENERIC","status":"DONE","content":"M main.go\n?? new.go","created_at":"2026-12-14T12:00:03Z"}`,
		`{"step_index":4,"type":"GENERIC","status":"DONE","content":"package sync","created_at":"2026-12-14T12:00:04Z"}`,
		`{"step_index":5,"type":"PLANNER_RESPONSE","content":"Done [Foo.tsx\n<truncated 100 bytes>\nor.tsx)","truncated_fields":["content"],"created_at":"2026-12-14T12:00:05Z"}`,
	}
	if err := os.WriteFile(agyLog, []byte(strings.Join(agyLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	agyFullLog := filepath.Join(filepath.Dir(agyLog), "transcript_full.jsonl")
	agyFullLines := []string{
		`{"step_index":5,"type":"PLANNER_RESPONSE","content":"Done checking [Foo.tsx](file:///d:/Work/CodeRepos/GoNavi/src/Foo.tsx).","created_at":"2026-12-14T12:00:05Z"}`,
	}
	if err := os.WriteFile(agyFullLog, []byte(strings.Join(agyFullLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := LoadConversationTranscriptForHome(home, policy, KindAgy, proj, agyConv, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("load agy transcript: %v", err)
	}
	if len(res.Messages) != 2 || len(res.Messages[1].Tools) != 2 {
		t.Fatalf("expected update_focus skipped and 2 visible tools kept, got %+v", res.Messages)
	}
	if res.Messages[1].Tools[0].Name != "run_command" || res.Messages[1].Tools[0].Summary != "git status -s" || !strings.Contains(res.Messages[1].Tools[0].Output, "M main.go") {
		t.Fatalf("expected unquoted run_command with aligned GENERIC output, got %+v", res.Messages[1].Tools[0])
	}
	if res.Messages[1].Tools[1].Name != "read_file" || res.Messages[1].Tools[1].Summary != `d:\Work\CodeRepos\GoNavi\row_diff.go` || !strings.Contains(res.Messages[1].Tools[1].Output, "package sync") {
		t.Fatalf("expected unquoted read_file path and output, got %+v", res.Messages[1].Tools[1])
	}
	if !strings.Contains(res.Messages[1].Text, "file:///d:/Work/CodeRepos/GoNavi/src/Foo.tsx") || strings.Contains(res.Messages[1].Text, "<truncated") {
		t.Fatalf("expected full untruncated assistant text recovered from transcript_full.jsonl, got %q", res.Messages[1].Text)
	}

	// 2. Codex transcript: function_call_output attaches to matching call_id.
	codexConv := "conv-codex-tool-out"
	cwdJSON, _ := json.Marshal(proj)
	codexFile := filepath.Join(home, ".codex", "sessions", "2026", "12", "14", "rollout-"+codexConv+".jsonl")
	if err := os.MkdirAll(filepath.Dir(codexFile), 0o755); err != nil {
		t.Fatal(err)
	}
	codexLines := []string{
		`{"type":"session_meta","timestamp":"2026-12-14T12:00:00Z","payload":{"id":"` + codexConv + `","cwd":` + string(cwdJSON) + `}}`,
		`{"type":"response_item","timestamp":"2026-12-14T12:00:01Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"run tests"}]}}`,
		`{"type":"response_item","timestamp":"2026-12-14T12:00:02Z","payload":{"type":"function_call","call_id":"call_1","name":"shell","arguments":"{\"command\":\"go test ./...\"}"}}`,
		`{"type":"response_item","timestamp":"2026-12-14T12:00:03Z","payload":{"type":"function_call_output","call_id":"call_1","output":"PASS\nok all packages"}}`,
		`{"type":"response_item","timestamp":"2026-12-14T12:00:04Z","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"All green."}]}}`,
	}
	if err := os.WriteFile(codexFile, []byte(strings.Join(codexLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	xRes, err := LoadConversationTranscriptForHome(home, policy, KindCodex, proj, codexConv, 40, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("load codex transcript: %v", err)
	}
	if len(xRes.Messages) != 2 || len(xRes.Messages[1].Tools) != 1 || !strings.Contains(xRes.Messages[1].Tools[0].Output, "PASS") {
		t.Fatalf("expected codex function_call_output restored, got %+v", xRes.Messages)
	}
}
