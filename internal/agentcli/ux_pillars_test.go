package agentcli

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
)

func assertValidHistoryBlocksInvariant(t *testing.T, label string, m protocol.AgentHistoryMessage) {
	t.Helper()
	seenToolIDs := make(map[string]bool, len(m.Tools))
	for i, tc := range m.Tools {
		if strings.TrimSpace(tc.ID) == "" {
			t.Fatalf("%s: Tools[%d] (%s) has empty ID", label, i, tc.Name)
		}
		if seenToolIDs[tc.ID] {
			t.Fatalf("%s: duplicate tool ID %q in Tools: %+v", label, tc.ID, m.Tools)
		}
		seenToolIDs[tc.ID] = true
	}
	var blockToolOrder []string
	for i, blk := range m.Blocks {
		switch blk.Kind {
		case "thinking", "text":
			if strings.TrimSpace(blk.Text) == "" {
				t.Fatalf("%s: Blocks[%d] (%s) has empty Text", label, i, blk.Kind)
			}
			if i > 0 && m.Blocks[i-1].Kind == blk.Kind {
				t.Fatalf("%s: adjacent %q blocks at %d and %d were not coalesced: %+v", label, blk.Kind, i-1, i, m.Blocks)
			}
		case "tool":
			if !seenToolIDs[blk.ToolID] {
				t.Fatalf("%s: Blocks[%d] references unknown ToolID %q (tools=%+v)", label, i, blk.ToolID, m.Tools)
			}
			blockToolOrder = append(blockToolOrder, blk.ToolID)
		default:
			t.Fatalf("%s: unexpected block kind %q at index %d", label, blk.Kind, i)
		}
	}
	wantToolOrder := make([]string, len(m.Tools))
	for i, tc := range m.Tools {
		wantToolOrder[i] = tc.ID
	}
	if len(wantToolOrder) == 0 {
		wantToolOrder = nil
	}
	if !reflect.DeepEqual(blockToolOrder, wantToolOrder) {
		t.Fatalf("%s: block tool IDs %v != Tools order %v (blocks=%+v)", label, blockToolOrder, wantToolOrder, m.Blocks)
	}
}

func blockSignature(blocks []protocol.AgentHistoryBlock) []string {
	out := make([]string, len(blocks))
	for i, b := range blocks {
		if b.Kind == "tool" {
			out[i] = "tool:" + b.ToolID
		} else {
			out[i] = b.Kind + ":" + b.Text
		}
	}
	return out
}

func TestTranscriptParsersChronologicalInterleavedBlocksAcrossAllAgents(t *testing.T) {
	ClearTranscriptCursorCache()
	t.Cleanup(ClearTranscriptCursorCache)

	home := t.TempDir()
	proj := filepath.Join(home, "repo")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	policy := Policy{AllowedRoots: []string{proj}}
	baseNow := time.Date(2026, 12, 31, 14, 0, 0, 0, time.UTC)
	withFixedTranscriptClock(t, baseNow)
	tsStr := baseNow.Add(-20 * time.Second).Format(time.RFC3339)
	cwdJSON, _ := json.Marshal(proj)

	t.Run("agy_interleaved_steps", func(t *testing.T) {
		conv := "agy-blocks-1"
		f := filepath.Join(home, ".gemini", "antigravity", "brain", conv, ".system_generated", "logs", "transcript.jsonl")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		lines := []string{
			`{"step_index":0,"type":"USER_INPUT","created_at":"` + tsStr + `","content":"<USER_REQUEST>\nInspect and patch\n</USER_REQUEST>"}`,
			`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"` + tsStr + `","thinking":"Plan step 1","content":"Let me read main.go first.","tool_calls":[{"name":"update_focus","args":{"focus":"reading"}},{"call_id":"agy-call-1","name":"read_file","args":{"Path":"main.go"}},{"name":"run_command","args":{"CommandLine":"go vet ./..."}}]}`,
			`{"step_index":2,"type":"GENERIC","status":"DONE","content":"OK"}`,
			`{"step_index":3,"type":"GENERIC","status":"DONE","call_id":"agy-call-1","content":"package main"}`,
			`{"step_index":4,"type":"GENERIC","status":"DONE","content":"vet clean"}`,
			`{"step_index":5,"type":"PLANNER_RESPONSE","created_at":"` + tsStr + `","thinking":"Plan step 2","content":"All checks passed!"}`,
		}
		if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := LoadConversationTranscriptForHome(home, policy, KindAgy, proj, conv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatalf("load agy: %v", err)
		}
		if len(res.Messages) != 2 {
			t.Fatalf("messages = %d, want 2", len(res.Messages))
		}
		asst := res.Messages[1]
		assertValidHistoryBlocksInvariant(t, "agy", asst)
		want := []string{
			"thinking:Plan step 1",
			"text:Let me read main.go first.",
			"tool:agy-call-1",
			"tool:ht-2",
			"thinking:Plan step 2",
			"text:All checks passed!",
		}
		if got := blockSignature(asst.Blocks); !reflect.DeepEqual(got, want) {
			t.Fatalf("agy blocks = %#v, want %#v", got, want)
		}
		// Backwards-compatibility fields remain populated.
		if asst.Thinking != "Plan step 1\n\nPlan step 2" || asst.Text != "Let me read main.go first.\n\nAll checks passed!" {
			t.Fatalf("agy legacy fields broken: thinking=%q text=%q", asst.Thinking, asst.Text)
		}
	})

	t.Run("claude_intra_and_inter_event_interleaving", func(t *testing.T) {
		conv := "claude-blocks-1"
		f := filepath.Join(home, ".claude", "projects", "-repo", conv+".jsonl")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		lines := []string{
			`{"type":"user","cwd":` + string(cwdJSON) + `,"timestamp":"` + tsStr + `","message":{"role":"user","content":"Audit handlers"}}`,
			`{"type":"assistant","cwd":` + string(cwdJSON) + `,"timestamp":"` + tsStr + `","message":{"role":"assistant","stop_reason":"tool_use","content":[{"type":"thinking","thinking":"Think A1"},{"type":"thinking","thinking":"Think A2"},{"type":"text","text":"Checking handlers.go"},{"type":"tool_use","id":"tu-read","name":"Read","input":{"file_path":"handlers.go"}},{"type":"tool_use","id":"","name":"Grep","input":{"pattern":"ServeHTTP"}}]}}`,
			`{"type":"user","cwd":` + string(cwdJSON) + `,"timestamp":"` + tsStr + `","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu-read","content":"func ServeHTTP()"}]}}`,
			`{"type":"assistant","cwd":` + string(cwdJSON) + `,"timestamp":"` + tsStr + `","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"thinking","thinking":"Think B"},{"type":"text","text":"Handlers look solid."},{"type":"text","text":"Zero issues."}]}}`,
		}
		if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := LoadConversationTranscriptForHome(home, policy, KindClaude, proj, conv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatalf("load claude: %v", err)
		}
		asst := res.Messages[1]
		assertValidHistoryBlocksInvariant(t, "claude", asst)
		want := []string{
			"thinking:Think A1\n\nThink A2",
			"text:Checking handlers.go",
			"tool:tu-read",
			"tool:ht-2",
			"thinking:Think B",
			"text:Handlers look solid.\n\nZero issues.",
		}
		if got := blockSignature(asst.Blocks); !reflect.DeepEqual(got, want) {
			t.Fatalf("claude blocks = %#v, want %#v", got, want)
		}
	})

	t.Run("codex_jsonl_and_duplicate_patch_call_ids", func(t *testing.T) {
		conv := "019d9c00-5555-7000-8000-codexblocks01"
		f := filepath.Join(home, ".codex", "sessions", "2026", "12", "31", "rollout-"+conv+".jsonl")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		patchJSON, _ := json.Marshal("*** Begin Patch\n*** Update File: a.go\n+1\n*** Update File: b.go\n+2\n*** End Patch")
		lines := []string{
			`{"type":"session_meta","timestamp":"` + tsStr + `","payload":{"id":"` + conv + `","cwd":` + string(cwdJSON) + `}}`,
			`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Patch two files"}]}}`,
			`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"reasoning","summary":[{"text":"Reasoning 1"}]}}`,
			`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Applying patch to a.go and b.go."}]}}`,
			`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"custom_tool_call","call_id":"patch-shared","name":"apply_patch","status":"completed","input":` + string(patchJSON) + `}}`,
			`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"reasoning","summary":[{"text":"Reasoning 2"}]}}`,
			`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"function_call","name":"shell","status":"completed","arguments":"{\"command\":\"go test\"}"}}`,
			`{"type":"response_item","timestamp":"` + tsStr + `","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Tests green."}]}}`,
			`{"type":"event_msg","timestamp":"` + tsStr + `","payload":{"type":"task_complete","turn_id":"t1"}}`,
		}
		if err := os.WriteFile(f, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := LoadConversationTranscriptForHome(home, policy, KindCodex, proj, conv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatalf("load codex rollout: %v", err)
		}
		asst := res.Messages[1]
		assertValidHistoryBlocksInvariant(t, "codex-rollout", asst)
		want := []string{
			"thinking:Reasoning 1",
			"text:Applying patch to a.go and b.go.",
			"tool:patch-shared",
			"tool:ht-2",
			"thinking:Reasoning 2",
			"tool:ht-3",
			"text:Tests green.",
		}
		if got := blockSignature(asst.Blocks); !reflect.DeepEqual(got, want) {
			t.Fatalf("codex rollout blocks = %#v, want %#v", got, want)
		}
	})

	t.Run("codex_sqlite_interleaved", func(t *testing.T) {
		codexDir := filepath.Join(home, ".codex")
		stateDB, err := sql.Open("sqlite", filepath.Join(codexDir, "state_5.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer stateDB.Close()
		if _, err := stateDB.Exec(`
			CREATE TABLE IF NOT EXISTS threads (id TEXT PRIMARY KEY, cwd TEXT NOT NULL, title TEXT DEFAULT '', updated_at INTEGER DEFAULT 0);
			INSERT INTO threads (id, cwd, title, updated_at) VALUES ('thr-sql-blocks', ?, 'SQLite Blocks', ?);
		`, proj, baseNow.Unix()); err != nil {
			t.Fatal(err)
		}
		histDB, err := sql.Open("sqlite", filepath.Join(codexDir, "thread_history_1.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer histDB.Close()
		if _, err := histDB.Exec(`
			CREATE TABLE IF NOT EXISTS thread_turns (thread_id TEXT, turn_id TEXT, rollout_ordinal INTEGER, status TEXT, started_at INTEGER, completed_at INTEGER);
			CREATE TABLE IF NOT EXISTS thread_items (thread_id TEXT, turn_id TEXT, item_id TEXT, rollout_ordinal INTEGER, created_at_ms INTEGER, item_json TEXT, item_type TEXT, completed_at_ms INTEGER);
			INSERT INTO thread_turns VALUES ('thr-sql-blocks', 't1', 1, 'completed', ?, ?);
			INSERT INTO thread_items VALUES
				('thr-sql-blocks', 't1', 'u1', 1, 1000, '{"type":"userMessage","text":"Check sqlite order"}', 'userMessage', 1000),
				('thr-sql-blocks', 't1', 'r1', 2, 1001, '{"type":"reasoning","summary":["SQLite thought 1"]}', 'reasoning', 1001),
				('thr-sql-blocks', 't1', 'm1', 3, 1002, '{"type":"agentMessage","text":"Running command now."}', 'agentMessage', 1002),
				('thr-sql-blocks', 't1', 'c1', 4, 1003, '{"type":"commandExecution","command":"git status","status":"completed","exitCode":0}', 'commandExecution', 1003),
				('thr-sql-blocks', 't1', 'm2', 5, 1004, '{"type":"agentMessage","text":"Clean tree."}', 'agentMessage', 1004);
		`, baseNow.Unix(), baseNow.Unix()); err != nil {
			t.Fatal(err)
		}
		res, err := LoadConversationTranscriptForHome(home, policy, KindCodex, proj, "thr-sql-blocks", 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatalf("load codex sqlite: %v", err)
		}
		asst := res.Messages[1]
		assertValidHistoryBlocksInvariant(t, "codex-sqlite", asst)
		want := []string{
			"thinking:SQLite thought 1",
			"text:Running command now.",
			"tool:c1",
			"text:Clean tree.",
		}
		if got := blockSignature(asst.Blocks); !reflect.DeepEqual(got, want) {
			t.Fatalf("codex sqlite blocks = %#v, want %#v", got, want)
		}
	})

	t.Run("grok_and_deepseek_interleaved", func(t *testing.T) {
		grokConv := "grok-blocks-1"
		encodedProj := strings.ReplaceAll(url.PathEscape(filepath.ToSlash(proj)), ":", "%3A")
		grokFile := filepath.Join(home, ".grok", "sessions", encodedProj, grokConv, "updates.jsonl")
		if err := os.MkdirAll(filepath.Dir(grokFile), 0o755); err != nil {
			t.Fatal(err)
		}
		grokLines := []string{
			`{"sessionUpdate":"user_message_chunk","content":{"text":"Hello Grok"}}`,
			`{"sessionUpdate":"agent_thought_chunk","content":{"text":"Think "}}`,
			`{"sessionUpdate":"agent_thought_chunk","content":{"text":"deeply"}}`,
			`{"sessionUpdate":"agent_message_chunk","content":{"text":"Step "}}`,
			`{"sessionUpdate":"agent_message_chunk","content":{"text":"one."}}`,
			`{"sessionUpdate":"tool_call","toolCallId":"grok-tc-1","name":"bash","status":"completed","rawInput":{"command":"pwd"}}`,
			`{"sessionUpdate":"agent_message_chunk","content":{"text":"Step two."}}`,
			`{"sessionUpdate":"turn_done"}`,
		}
		if err := os.WriteFile(grokFile, []byte(strings.Join(grokLines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gRes, err := LoadConversationTranscriptForHome(home, policy, KindGrok, proj, grokConv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatalf("load grok: %v", err)
		}
		assertValidHistoryBlocksInvariant(t, "grok", gRes.Messages[1])
		wantGrok := []string{"thinking:Think deeply", "text:Step one.", "tool:grok-tc-1", "text:Step two."}
		if got := blockSignature(gRes.Messages[1].Blocks); !reflect.DeepEqual(got, wantGrok) {
			t.Fatalf("grok blocks = %#v, want %#v", got, wantGrok)
		}

		dshConv := "dsh-blocks-1"
		dshFile := filepath.Join(home, ".dsh", "sessions", dshConv+".jsonl")
		if err := os.MkdirAll(filepath.Dir(dshFile), 0o755); err != nil {
			t.Fatal(err)
		}
		dshLines := []string{
			`{"cwd":` + string(cwdJSON) + `,"role":"user","text":"Hello DSH"}`,
			`{"role":"assistant","reasoning_content":"DSH thought","content":"Running check.","tool_calls":[{"id":"dsh-1","function":{"name":"shell","arguments":"{\"cmd\":\"ls\"}"}}]}`,
			`{"role":"tool","tool_call_id":"dsh-1","output":"file.go"}`,
			`{"role":"assistant","content":"Done checking."}`,
			`{"type":"turn_done"}`,
		}
		if err := os.WriteFile(dshFile, []byte(strings.Join(dshLines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		dRes, err := LoadConversationTranscriptForHome(home, policy, KindDeepSeek, proj, dshConv, 40, DefaultHistoryTranscriptMaxBytes)
		if err != nil {
			t.Fatalf("load dsh: %v", err)
		}
		assertValidHistoryBlocksInvariant(t, "deepseek", dRes.Messages[1])
		wantDSH := []string{"thinking:DSH thought", "text:Running check.", "tool:dsh-1", "text:Done checking."}
		if got := blockSignature(dRes.Messages[1].Blocks); !reflect.DeepEqual(got, wantDSH) {
			t.Fatalf("deepseek blocks = %#v, want %#v", got, wantDSH)
		}
	})
}

func TestToolEvictionPrunesMatchingBlockAndPackRespectsBudget(t *testing.T) {
	cur := &protocol.AgentHistoryMessage{Role: "assistant"}
	appendAssistantText(cur, "Before evicted tool", "\n\n")
	appendBoundedAssistantTool(cur, protocol.AgentHistoryToolItem{ID: "evict-me-1", Name: "shell", Summary: "cmd 1", Status: "success"})
	appendAssistantText(cur, "After evicted tool", "\n\n")
	for i := 2; i <= maxTranscriptToolsPerMsg+3; i++ {
		appendBoundedAssistantTool(cur, protocol.AgentHistoryToolItem{
			Name:    "shell",
			Summary: fmt.Sprintf("cmd %d", i),
			Output:  strings.Repeat("x", 900),
			Status:  "success",
		})
	}
	appendAssistantText(cur, "Final summary", "\n\n")
	finalizeAssistantHistoryBlocks(cur)

	if len(cur.Tools) != maxTranscriptToolsPerMsg || cur.TotalTools != maxTranscriptToolsPerMsg+3 {
		t.Fatalf("tools len=%d total=%d, want %d/%d", len(cur.Tools), cur.TotalTools, maxTranscriptToolsPerMsg, maxTranscriptToolsPerMsg+3)
	}
	assertValidHistoryBlocksInvariant(t, "evicted-assistant", *cur)
	// Because evict-me-1 was pruned, "Before evicted tool" and "After evicted tool" coalesced cleanly at Blocks[0]!
	if cur.Blocks[0].Kind != "text" || cur.Blocks[0].Text != "Before evicted tool\n\nAfter evicted tool" {
		t.Fatalf("expected adjacent text blocks to coalesce after tool eviction, got Blocks[0]=%+v", cur.Blocks[0])
	}
	for _, blk := range cur.Blocks {
		if blk.ToolID == "evict-me-1" || blk.ToolID == "ht-2" || blk.ToolID == "ht-3" {
			t.Fatalf("evicted tool block %q survived in Blocks", blk.ToolID)
		}
	}

	// Tight byte budget in packTranscriptMessages must trim Blocks cleanly in lockstep with Tools/Text/Thinking.
	packed := packTranscriptMessages([]protocol.AgentHistoryMessage{*cur}, false, false, 10, 3200)
	if len(packed.Messages) != 1 {
		t.Fatalf("expected 1 packed message under tight budget, got %d", len(packed.Messages))
	}
	assertValidHistoryBlocksInvariant(t, "tight-packed", packed.Messages[0])
	wire, err := json.Marshal(packed.Messages[0])
	if err != nil || len(wire) > 3500 {
		t.Fatalf("packed message exceeded tight budget: len=%d err=%v", len(wire), err)
	}
}

func TestSanitizeConversationTitleAndRecordHistoryBackfill(t *testing.T) {
	convUUID := "8517c957-b36b-401c-bdfd-e98be7f9caf9"
	cases := []struct {
		name   string
		raw    string
		convID string
		want   string
	}{
		{
			name:   "extracts_user_request_and_strips_metadata",
			raw:    "<SYSTEM_MESSAGE>system boot</SYSTEM_MESSAGE>\n<USER_REQUEST>\n  Fix   WebRTC\n\tPTY   reconnect  \n</USER_REQUEST>\n<ADDITIONAL_METADATA>2027-01-02</ADDITIONAL_METADATA>",
			convID: convUUID,
			want:   "Fix WebRTC PTY reconnect",
		},
		{
			name:   "strips_environment_context_before_prompt",
			raw:    "<environment_context>\n<cwd>/work/deskpeer</cwd>\n</environment_context>\nImplement chronological blocks",
			convID: convUUID,
			want:   "Implement chronological blocks",
		},
		{
			name:   "pure_noise_becomes_empty",
			raw:    "<environment_context>only context</environment_context><ADDITIONAL_METADATA>meta</ADDITIONAL_METADATA>",
			convID: convUUID,
			want:   "",
		},
		{
			name:   "agent_task_placeholder_is_untitled",
			raw:    "  Agent task ",
			convID: "custom-1",
			want:   "",
		},
		{
			name:   "matches_conv_id_is_untitled",
			raw:    "my-session-id-42",
			convID: "my-session-id-42",
			want:   "",
		},
		{
			name:   "raw_uuid_is_untitled_even_without_conv_match",
			raw:    "019d9c00-1111-7000-8000-abcdef123456",
			convID: "other-id",
			want:   "",
		},
		{
			name:   "prefixed_uuid_is_untitled",
			raw:    "conv-8517c957-b36b-401c-bdfd-e98be7f9caf9",
			convID: "",
			want:   "",
		},
	}
	for _, tc := range cases {
		if got := SanitizeConversationTitle(tc.raw, tc.convID); got != tc.want {
			t.Fatalf("%s: SanitizeConversationTitle(%q, %q) = %q, want %q", tc.name, tc.raw, tc.convID, got, tc.want)
		}
	}

	// Long Unicode title truncates cleanly at <= 80 runes.
	longCJK := strings.Repeat("修复远程智能体会话标题", 10) // 110 runes
	gotLong := SanitizeConversationTitle(longCJK, convUUID)
	if !utf8.ValidString(gotLong) || utf8.RuneCountInString(gotLong) != MaxConversationTitleRunes || !strings.HasSuffix(gotLong, "…") {
		t.Fatalf("long CJK title = %q (runes=%d), want %d runes ending with ellipsis", gotLong, utf8.RuneCountInString(gotLong), MaxConversationTitleRunes)
	}

	// RecordHistory backfills untitled / "Agent task" / convID entries on follow-up turns,
	// while preserving an already-valid human title.
	histPath := filepath.Join(t.TempDir(), "agent-cli-sessions.json")
	for _, placeholder := range []string{"", "Agent task", convUUID} {
		_ = os.Remove(histPath)
		if _, err := RecordHistory(histPath, protocol.AgentHistoryItem{
			AgentID:        KindClaude,
			Cwd:            "/work/app",
			ConversationID: convUUID,
			Title:          placeholder,
			UpdatedAt:      100,
		}); err != nil {
			t.Fatal(err)
		}
		items, err := RecordHistory(histPath, protocol.AgentHistoryItem{
			AgentID:        KindClaude,
			Cwd:            "/work/app",
			ConversationID: convUUID,
			Title:          "<USER_REQUEST>Backfilled human title</USER_REQUEST>",
			UpdatedAt:      200,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || items[0].Title != "Backfilled human title" {
			t.Fatalf("placeholder %q was not backfilled on follow-up: %+v", placeholder, items)
		}
	}

	// Follow-up turn must NOT overwrite an existing valid human title.
	items, err := RecordHistory(histPath, protocol.AgentHistoryItem{
		AgentID:        KindClaude,
		Cwd:            "/work/app",
		ConversationID: convUUID,
		Title:          "Later follow-up question",
		UpdatedAt:      300,
	})
	if err != nil {
		t.Fatal(err)
	}
	if items[0].Title != "Backfilled human title" {
		t.Fatalf("existing valid title was clobbered by follow-up: %+v", items[0])
	}
}

func TestRunnersEmitWaitingForModelResponseBeforeFirstDelta(t *testing.T) {
	srcDir := t.TempDir()
	binName := "fake-waiting-cli"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(srcDir, binName)
	helperSrc := filepath.Join(srcDir, "main.go")
	code := `package main
import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)
func main() {
	args := strings.Join(os.Args[1:], " ")
	if strings.Contains(args, "app-server") {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			var msg map[string]any
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			id := msg["id"]
			method, _ := msg["method"].(string)
			switch method {
			case "initialize":
				b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}})
				fmt.Println(string(b))
			case "thread/start":
				b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"thread": map[string]any{"id": "thr-wait-1"}}})
				fmt.Println(string(b))
			case "turn/start":
				b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"turn": map[string]any{"id": "turn-1"}}})
				fmt.Println(string(b))
				fmt.Println(` + "`" + `{"jsonrpc":"2.0","method":"item/agentMessage/delta","params":{"itemId":"m1","delta":"Hello from warm Codex"}}` + "`" + `)
				fmt.Println(` + "`" + `{"jsonrpc":"2.0","method":"turn/completed","params":{"turn":{"id":"turn-1","status":"completed"}}}` + "`" + `)
			case "thread/unsubscribe":
				b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}})
				fmt.Println(string(b))
			}
		}
		return
	}
	fmt.Println(` + "`" + `{"type":"init","session_id":"gem-wait-1","model":"gemini-2.5-pro"}` + "`" + `)
	fmt.Println(` + "`" + `{"type":"message","role":"assistant","content":"First token arrived"}` + "`" + `)
	fmt.Println(` + "`" + `{"type":"result","session_id":"gem-wait-1"}` + "`" + `)
}
`
	if err := os.WriteFile(helperSrc, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	buildCmd := exec.Command("go", "build", "-o", binPath, helperSrc)
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake cli: %v\n%s", err, out)
	}

	cwd := t.TempDir()
	t.Run("oneshot_stream", func(t *testing.T) {
		r := NewRunner()
		defer r.Close()
		var events []protocol.AgentStreamEvent
		_, err := r.RunStream(context.Background(), StreamRunRequest{
			Agent: DetectedAgent{
				ID: KindGemini, Kind: KindGemini, Name: "Gemini CLI",
				BinaryPath: binPath, Available: true, Enabled: true, SupportsStream: true,
			},
			Cwd:          cwd,
			AllowedRoots: []string{cwd},
			Prompt:       "ping",
			OnEvent: func(ev protocol.AgentStreamEvent) {
				events = append(events, ev)
			},
		})
		if err != nil {
			t.Fatalf("oneshot RunStream: %v", err)
		}
		waitIdx, deltaIdx := -1, -1
		for i, ev := range events {
			if ev.Kind == protocol.AgentEventStatus && ev.Status == WaitingForModelResponseStatus && waitIdx < 0 {
				waitIdx = i
			}
			if ev.Kind == protocol.AgentEventTextDelta && deltaIdx < 0 {
				deltaIdx = i
			}
		}
		if waitIdx < 0 || deltaIdx < 0 || waitIdx >= deltaIdx {
			t.Fatalf("expected %q before first text_delta, got waitIdx=%d deltaIdx=%d events=%+v",
				WaitingForModelResponseStatus, waitIdx, deltaIdx, events)
		}
	})

	t.Run("warm_codex_app_server_second_turn", func(t *testing.T) {
		r := NewRunner()
		defer r.Close()
		for turn := 1; turn <= 2; turn++ {
			var events []protocol.AgentStreamEvent
			_, err := r.RunStream(context.Background(), StreamRunRequest{
				Agent: DetectedAgent{
					ID: KindCodex, Kind: KindCodex, Name: "Codex",
					BinaryPath: binPath, Available: true, Enabled: true, SupportsStream: true,
					Capabilities: CLICapabilities{Probed: true, CodexAppServer: true},
				},
				Cwd:          cwd,
				AllowedRoots: []string{cwd},
				Prompt:       fmt.Sprintf("turn %d", turn),
				OnApproval: func(_ context.Context, _ protocol.AgentApprovalRequest) (string, string, error) {
					return protocol.AgentApprovalAllowOnce, "", nil
				},
				OnEvent: func(ev protocol.AgentStreamEvent) {
					events = append(events, ev)
				},
			})
			if err != nil {
				t.Fatalf("codex turn %d: %v", turn, err)
			}
			waitIdx, deltaIdx := -1, -1
			for i, ev := range events {
				if ev.Kind == protocol.AgentEventStatus && ev.Status == WaitingForModelResponseStatus && waitIdx < 0 {
					waitIdx = i
				}
				if ev.Kind == protocol.AgentEventTextDelta && deltaIdx < 0 {
					deltaIdx = i
				}
			}
			if waitIdx < 0 || deltaIdx < 0 || waitIdx >= deltaIdx {
				t.Fatalf("turn %d: expected %q before first text_delta, got waitIdx=%d deltaIdx=%d events=%+v",
					turn, WaitingForModelResponseStatus, waitIdx, deltaIdx, events)
			}
		}
	})
}
