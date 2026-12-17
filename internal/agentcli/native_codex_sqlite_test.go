package agentcli

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestCodexStateSQLiteDiscoversAppClientThreadsAndLoadsPaginatedTranscript(t *testing.T) {
	home := t.TempDir()
	workspace := filepath.Join(home, "work", "mkefu-manage-service")
	otherWS := filepath.Join(home, "work", "disallowed-proj")
	archivedWS := filepath.Join(home, "work", "archived-only")
	codexDir := filepath.Join(home, ".codex")
	archivedSessionsDir := filepath.Join(codexDir, "archived_sessions")
	for _, dir := range []string{workspace, otherWS, archivedWS, codexDir, archivedSessionsDir} {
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
			('thr-arch-dir', ?, '仅归档目录', 'old dir', 'old dir', 'cli', 1, 1795500150, 1795500150000, NULL),
			('thr-other-1', ?, '其他目录', 'other', 'other', 'vscode', 0, 1795500300, 1795500300000, NULL);
	`, workspace, workspace, workspace, workspace, workspace, archivedWS, otherWS)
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

	archivedRollout := strings.Join([]string{
		fmt.Sprintf(`{"timestamp":"2026-12-06T01:00:00Z","type":"session_meta","payload":{"id":"thr-arch-file","cwd":%q,"source":"cli"}}`, workspace),
		`{"timestamp":"2026-12-06T01:01:00Z","type":"event_msg","payload":{"type":"user_message","message":"Archived rollout prompt"}}`,
		`{"timestamp":"2026-12-06T01:02:00Z","type":"event_msg","payload":{"type":"agent_message","message":"Archived rollout reply"}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(archivedSessionsDir, "rollout-thr-arch-file.jsonl"), []byte(archivedRollout), 0o600); err != nil {
		t.Fatal(err)
	}

	historyPolicy := Policy{
		Enabled:      true,
		AllowedRoots: []string{workspace, archivedWS},
	}

	items := ListHistoryWithNativeFilteredForHome("", home, historyPolicy, KindCodex, "", 50)
	byID := make(map[string]string, len(items))
	for _, item := range items {
		byID[item.ConversationID] = item.Title
	}
	if len(items) != 6 {
		t.Fatalf("expected 6 non-subagent codex threads (3 active + 3 archived), got %d: %+v", len(items), items)
	}
	for _, id := range []string{"thr-app-1", "thr-app-2", "thr-cli-1", "thr-arch-1", "thr-arch-dir", "thr-arch-file"} {
		if _, ok := byID[id]; !ok {
			t.Fatalf("missing codex thread %s in %+v", id, items)
		}
	}
	if byID["thr-app-1"] != "读取 agy 会话内容" {
		t.Fatalf("thr-app-1 title = %q", byID["thr-app-1"])
	}
	itemByID := make(map[string]protocol.AgentHistoryItem, len(items))
	for _, item := range items {
		itemByID[item.ConversationID] = item
	}
	if got := itemByID["thr-app-1"]; got.Origin != HistoryOriginClient || got.Archived {
		t.Fatalf("thr-app-1 = %+v, want active client", got)
	}
	if got := itemByID["thr-cli-1"]; got.Origin != HistoryOriginCLI || got.Archived {
		t.Fatalf("thr-cli-1 = %+v, want active cli", got)
	}
	for _, id := range []string{"thr-arch-1", "thr-arch-dir", "thr-arch-file"} {
		if got := itemByID[id]; !got.Archived {
			t.Fatalf("%s = %+v, want Archived=true", id, got)
		}
	}
	if _, leaked := itemByID["thr-sub-1"]; leaked {
		t.Fatalf("subagent thread leaked: %+v", itemByID["thr-sub-1"])
	}
	if _, leaked := itemByID["thr-other-1"]; leaked {
		t.Fatalf("out-of-root thread leaked: %+v", itemByID["thr-other-1"])
	}

	activeItems := DiscoverActiveNativeSessions(home, historyPolicy, KindCodex, 50)
	if len(activeItems) != 3 {
		t.Fatalf("expected 3 active codex threads, got %d: %+v", len(activeItems), activeItems)
	}
	for _, item := range activeItems {
		if item.Archived {
			t.Fatalf("active discovery returned archived thread: %+v", item)
		}
	}
	store := NewHistoryStoreForHome("", home)
	activeStore := store.ListActiveWithNative(historyPolicy, KindCodex, 50)
	if len(activeStore) != 3 {
		t.Fatalf("catalog history should exclude archived threads, got %d: %+v", len(activeStore), activeStore)
	}

	workspaces := DiscoverNativeWorkspacesForHome(home, Policy{AllowedRoots: []string{home}})
	canon := func(p string) string {
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Clean(resolved)
		}
		return filepath.Clean(p)
	}
	foundWorkspace, foundArchivedOnly := false, false
	for _, ws := range workspaces {
		if ws.Path == canon(workspace) {
			foundWorkspace = true
		}
		if ws.Path == canon(archivedWS) {
			foundArchivedOnly = true
		}
	}
	if !foundWorkspace {
		t.Fatalf("active workspace %q missing from %+v", workspace, workspaces)
	}
	if foundArchivedOnly {
		t.Fatalf("archived-only workspace %q polluted active discovered workspaces: %+v", archivedWS, workspaces)
	}

	// Transcript loads cleanly from thread_history_1.sqlite even with zero .jsonl files on disk.
	res, err := LoadConversationTranscriptForHome(home, historyPolicy, KindCodex, workspace, "thr-app-2", 50, DefaultHistoryTranscriptMaxBytes)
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

	// Archived rollout files moved to ~/.codex/archived_sessions remain readable.
	archivedRes, err := LoadConversationTranscriptForHome(home, historyPolicy, KindCodex, workspace, "thr-arch-file", 50, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("LoadConversationTranscriptForHome(archived file): %v", err)
	}
	if len(archivedRes.Messages) != 2 || archivedRes.Messages[0].Text != "Archived rollout prompt" || archivedRes.Messages[1].Text != "Archived rollout reply" {
		t.Fatalf("archived rollout transcript = %+v", archivedRes.Messages)
	}

	// Out-of-root thread must NOT leak through thread_history_1.sqlite.
	blocked, err := LoadConversationTranscriptForHome(home, historyPolicy, KindCodex, workspace, "thr-other-1", 50, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("out-of-root transcript load returned error: %v", err)
	}
	if len(blocked.Messages) != 0 {
		t.Fatalf("expected 0 messages for out-of-root thread, got %+v", blocked.Messages)
	}
}
