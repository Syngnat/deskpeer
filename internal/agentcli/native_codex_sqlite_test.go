package agentcli

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestCodexStateSQLiteDiscoversAppClientThreadsAndLoadsPaginatedTranscript(t *testing.T) {
	home := t.TempDir()
	workspace := filepath.Join(home, "work", "mkefu-manage-service")
	otherWS := filepath.Join(home, "work", "disallowed-proj")
	codexDir := filepath.Join(home, ".codex")
	for _, dir := range []string{workspace, otherWS, codexDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Create state_5.sqlite mimicking Codex Desktop App ("vscode") + CLI + subagent + archived rows.
	stateDB, err := sql.Open("sqlite", filepath.Join(codexDir, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer stateDB.Close()
	_, err = stateDB.Exec(`
		CREATE TABLE threads (
			id TEXT PRIMARY KEY,
			cwd TEXT NOT NULL,
			name TEXT,
			title TEXT NOT NULL,
			first_user_message TEXT NOT NULL,
			source TEXT NOT NULL,
			archived INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL,
			updated_at_ms INTEGER,
			attached_thread_parent_id TEXT
		);
		INSERT INTO threads VALUES
			('thr-app-1', ?, '读取 agy 会话内容', 'raw prompt 1', 'raw prompt 1', 'vscode', 0, 1795500000, 1795500000000, NULL),
			('thr-app-2', ?, 'WXBizMsgCrypt 修复', 'raw prompt 2', 'raw prompt 2', 'vscode', 0, 1795499000, 1795499000000, NULL),
			('thr-cli-1', ?, NULL, 'CLI 排查脚本', 'CLI 排查脚本', 'cli', 0, 1795498000, 1795498000000, NULL),
			('thr-sub-1', ?, '', '', '', '{"subagent":{"thread_spawn":{"parent_thread_id":"thr-app-1"}}}', 0, 1795500100, 1795500100000, NULL),
			('thr-arch-1', ?, '已归档会话', 'old', 'old', 'vscode', 1, 1795500200, 1795500200000, NULL),
			('thr-other-1', ?, '其他目录', 'other', 'other', 'vscode', 0, 1795500300, 1795500300000, NULL);
	`, workspace, workspace, workspace, workspace, workspace, otherWS)
	if err != nil {
		t.Fatal(err)
	}

	// Create thread_history_1.sqlite containing migrated paginated items (no .jsonl rollout on disk!).
	histDB, err := sql.Open("sqlite", filepath.Join(codexDir, "thread_history_1.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer histDB.Close()
	_, err = histDB.Exec(`
		CREATE TABLE thread_items (
			thread_id TEXT NOT NULL,
			turn_id TEXT NOT NULL,
			item_id TEXT NOT NULL,
			rollout_ordinal INTEGER NOT NULL,
			created_at_ms INTEGER NOT NULL,
			item_json TEXT NOT NULL,
			item_type TEXT NOT NULL
		);
		INSERT INTO thread_items VALUES
			('thr-app-2', 'turn-1', 'i1', 1, 1795499807000, '{"type":"userMessage","content":[{"type":"text","text":"请排查 WXBizMsgCrypt XML 漏洞"}]}', 'userMessage'),
			('thr-app-2', 'turn-1', 'i2', 2, 1795499810000, '{"type":"reasoning","summary":["Inspect WXBizMsgCrypt implementation first."]}', 'reasoning'),
			('thr-app-2', 'turn-1', 'i3', 3, 1795499811000, '{"type":"commandExecution","command":"rg WXBizMsgCrypt","status":"completed"}', 'commandExecution'),
			('thr-app-2', 'turn-1', 'i4', 4, 1795499812000, '{"type":"agentMessage","text":"已完成排查并修复 XXE 风险。"}', 'agentMessage'),
			('thr-other-1', 'turn-1', 'i5', 1, 1795500301000, '{"type":"userMessage","content":[{"type":"text","text":"secret"}]}', 'userMessage');
	`)
	if err != nil {
		t.Fatal(err)
	}

	policy := Policy{
		Enabled:      true,
		AllowedRoots: []string{workspace},
	}

	items := ListHistoryWithNativeFilteredForHome("", home, policy, KindCodex, workspace, 50)
	if len(items) != 3 {
		t.Fatalf("expected 3 non-archived non-subagent codex threads, got %d: %+v", len(items), items)
	}
	if items[0].ConversationID != "thr-app-1" || items[0].Title != "读取 agy 会话内容" || items[0].Origin != HistoryOriginClient {
		t.Fatalf("item[0] = %+v, want thr-app-1 client with renamed title", items[0])
	}
	if items[1].ConversationID != "thr-app-2" || items[1].Origin != HistoryOriginClient {
		t.Fatalf("item[1] = %+v, want thr-app-2 client", items[1])
	}
	if items[2].ConversationID != "thr-cli-1" || items[2].Origin != HistoryOriginCLI {
		t.Fatalf("item[2] = %+v, want thr-cli-1 cli", items[2])
	}

	// Transcript loads cleanly from thread_history_1.sqlite even with zero .jsonl files on disk.
	res, err := LoadConversationTranscriptForHome(home, policy, KindCodex, workspace, "thr-app-2", 50, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("LoadConversationTranscriptForHome: %v", err)
	}
	if len(res.Messages) != 2 {
		t.Fatalf("expected 2 restored turns, got %d: %+v", len(res.Messages), res.Messages)
	}
	if res.Messages[0].Role != "user" || res.Messages[0].Text != "请排查 WXBizMsgCrypt XML 漏洞" {
		t.Fatalf("user msg = %+v", res.Messages[0])
	}
	if res.Messages[1].Role != "assistant" || res.Messages[1].Text != "已完成排查并修复 XXE 风险。" || res.Messages[1].Thinking == "" || len(res.Messages[1].Tools) != 1 {
		t.Fatalf("assistant msg = %+v", res.Messages[1])
	}

	// Out-of-root thread must NOT leak through thread_history_1.sqlite.
	blocked, err := LoadConversationTranscriptForHome(home, policy, KindCodex, workspace, "thr-other-1", 50, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("out-of-root transcript load returned error: %v", err)
	}
	if len(blocked.Messages) != 0 {
		t.Fatalf("expected 0 messages for out-of-root thread, got %+v", blocked.Messages)
	}
}
