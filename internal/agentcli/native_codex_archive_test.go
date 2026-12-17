package agentcli

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	_ "modernc.org/sqlite"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestCodexArchivedZstdSessionDiscoveryAndTranscript(t *testing.T) {
	home := t.TempDir()
	workspace := filepath.Join(home, "work", "zstd-proj")
	codexDir := filepath.Join(home, ".codex")
	archiveDir := filepath.Join(codexDir, "archived_sessions")
	for _, dir := range []string{workspace, codexDir, archiveDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	index := fmt.Sprintf(`{"id":"thr-zstd-1","thread_name":"Zstd Archived Title","updated_at":1795500000}`+"\n")
	if err := os.WriteFile(filepath.Join(codexDir, "session_index.jsonl"), []byte(index), 0o600); err != nil {
		t.Fatal(err)
	}
	raw := strings.Join([]string{
		fmt.Sprintf(`{"timestamp":"2026-12-06T01:00:00Z","type":"session_meta","payload":{"id":"thr-zstd-1","cwd":%q,"source":"cli"}}`, workspace),
		`{"timestamp":"2026-12-06T01:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Zstd prompt"}]}}`,
		`{"timestamp":"2026-12-06T01:02:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Zstd reply"}]}}`,
	}, "\n") + "\n"
	var compressed bytes.Buffer
	writer, err := zstd.NewWriter(&compressed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(archiveDir, "rollout-thr-zstd-1.jsonl.zst"), compressed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	policy := Policy{Enabled: true, AllowedRoots: []string{workspace}}
	items := ListHistoryWithNativeFilteredForHome("", home, policy, KindCodex, "", 50)
	if len(items) != 1 {
		t.Fatalf("archived zstd history = %+v, want 1 item", items)
	}
	if items[0].ConversationID != "thr-zstd-1" || !items[0].Archived || items[0].Title != "Zstd Archived Title" {
		t.Fatalf("archived zstd item = %+v", items[0])
	}
	if active := DiscoverActiveNativeSessions(home, policy, KindCodex, 50); len(active) != 0 {
		t.Fatalf("active discovery leaked archived zstd session: %+v", active)
	}
	if workspaces := DiscoverNativeWorkspacesForHome(home, Policy{AllowedRoots: []string{home}}); len(workspaces) != 0 {
		t.Fatalf("archived-only zstd workspace leaked into discovered workspaces: %+v", workspaces)
	}

	res, err := LoadConversationTranscriptForHome(home, policy, KindCodex, workspace, "thr-zstd-1", 50, DefaultHistoryTranscriptMaxBytes)
	if err != nil {
		t.Fatalf("load archived zstd transcript: %v", err)
	}
	if len(res.Messages) != 2 || res.Messages[0].Text != "Zstd prompt" || res.Messages[1].Text != "Zstd reply" {
		t.Fatalf("archived zstd transcript = %+v", res.Messages)
	}
}

func TestListActiveWithNativeExcludesNativelyArchivedDeskPeerRows(t *testing.T) {
	home := t.TempDir()
	workspace := filepath.Join(home, "work", "deskpeer-archive")
	codexDir := filepath.Join(home, ".codex")
	for _, dir := range []string{workspace, codexDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(codexDir, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE threads (
			id TEXT PRIMARY KEY,
			cwd TEXT NOT NULL,
			title TEXT NOT NULL,
			first_user_message TEXT NOT NULL,
			source TEXT NOT NULL,
			archived INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL,
			updated_at_ms INTEGER
		);
		INSERT INTO threads VALUES
			('thr-active-desk', ?, 'Active desk', 'Active desk', 'cli', 0, 1795500000, 1795500000000),
			('thr-archived-desk', ?, 'Archived desk', 'Archived desk', 'cli', 1, 1795500100, 1795500100000);
	`, workspace, workspace)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	historyPath := filepath.Join(home, "agent-cli-sessions.json")
	for _, id := range []string{"thr-active-desk", "thr-archived-desk"} {
		if _, err := RecordHistory(historyPath, protocol.AgentHistoryItem{
			AgentID:        KindCodex,
			Cwd:            workspace,
			ConversationID: id,
			Title:          "DeskPeer " + id,
			UpdatedAt:      1795500200,
		}); err != nil {
			t.Fatal(err)
		}
	}

	store := NewHistoryStoreForHome(historyPath, home)
	policy := Policy{Enabled: true, AllowedRoots: []string{workspace}}
	active := store.ListActiveWithNative(policy, KindCodex, 50)
	for _, item := range active {
		if item.ConversationID == "thr-archived-desk" {
			t.Fatalf("catalog active list leaked natively archived DeskPeer row: %+v", item)
		}
	}
	if len(active) != 1 || active[0].ConversationID != "thr-active-desk" {
		t.Fatalf("active catalog = %+v, want only thr-active-desk", active)
	}
	all := store.ListWithNative(policy, KindCodex, 50)
	archivedFound := false
	for _, item := range all {
		if item.ConversationID == "thr-archived-desk" {
			archivedFound = true
			if !item.Archived {
				t.Fatalf("natively archived row not marked archived in full history: %+v", item)
			}
		}
	}
	if !archivedFound {
		t.Fatalf("archived DeskPeer row missing from full history: %+v", all)
	}
}

func TestCodexStateSQLiteDoesNotStarveArchivedRows(t *testing.T) {
	home := t.TempDir()
	workspace := filepath.Join(home, "work", "many-active")
	codexDir := filepath.Join(home, ".codex")
	for _, dir := range []string{workspace, codexDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(codexDir, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		CREATE TABLE threads (
			id TEXT PRIMARY KEY,
			cwd TEXT NOT NULL,
			title TEXT NOT NULL,
			source TEXT NOT NULL,
			archived INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL,
			updated_at_ms INTEGER
		)
	`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.Prepare(`INSERT INTO threads VALUES (?, ?, ?, 'cli', ?, ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxCodexStateThreadRows+1; i++ {
		if _, err := stmt.Exec(fmt.Sprintf("active-%04d", i), workspace, fmt.Sprintf("Active %d", i), 0, 1795500000-i, int64(1795500000-i)*1000); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := stmt.Exec("archived-beyond-limit", workspace, "Archived beyond limit", 1, 1795400000, int64(1795400000)*1000); err != nil {
		t.Fatal(err)
	}
	if err := stmt.Close(); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	policy := Policy{Enabled: true, AllowedRoots: []string{workspace}}
	items := ListHistoryWithNativeFilteredForHome("", home, policy, KindCodex, "", 240)
	for _, item := range items {
		if item.ConversationID == "archived-beyond-limit" {
			if !item.Archived {
				t.Fatalf("archived row returned without archived flag: %+v", item)
			}
			return
		}
	}
	t.Fatalf("archived row was starved by active rows (got %d items)", len(items))
}
