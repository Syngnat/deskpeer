package agentcli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestHistoryRecordDedupeCapAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-cli-sessions.json")
	t.Setenv("DESKPEER_AGENT_CLI_HISTORY_PATH", path)
	if got := HistoryPath(); got != path {
		t.Fatalf("HistoryPath() = %q, want %q", got, path)
	}

	for i := 0; i < 60; i++ {
		if _, err := RecordHistory(path, protocol.AgentHistoryItem{
			AgentID:        KindAgy,
			Cwd:            "/work",
			ConversationID: fmt.Sprintf("conv-%02d", i),
			Title:          fmt.Sprintf("Prompt #%d", i),
			UpdatedAt:      int64(1000 + i),
		}); err != nil {
			t.Fatalf("RecordHistory %d: %v", i, err)
		}
	}

	items, err := LoadHistory(path)
	if err != nil {
		t.Fatalf("LoadHistory: %v", err)
	}
	if len(items) != MaxHistoryItems {
		t.Fatalf("history len = %d, want cap %d", len(items), MaxHistoryItems)
	}
	if items[0].ConversationID != "conv-59" {
		t.Fatalf("newest item = %q, want conv-59", items[0].ConversationID)
	}

	// Re-recording an existing conversation moves it to top and preserves title when empty.
	updated, err := RecordHistory(path, protocol.AgentHistoryItem{
		AgentID:        KindAgy,
		Cwd:            "/work/sub",
		ConversationID: "conv-20",
		Title:          "",
		UpdatedAt:      2000,
	})
	if err != nil {
		t.Fatalf("re-record history: %v", err)
	}
	if updated[0].ConversationID != "conv-20" || updated[0].Title != "Prompt #20" || updated[0].Cwd != "/work/sub" {
		t.Fatalf("deduped item mismatch: %+v", updated[0])
	}
	if len(updated) != MaxHistoryItems {
		t.Fatalf("len after dedupe = %d, want %d", len(updated), MaxHistoryItems)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("history perm = %o, want 0600", mode)
		}
	}
}

func TestCapHistoryPreservingArchiveKeepsBothKinds(t *testing.T) {
	var items []protocol.AgentHistoryItem
	for i := 0; i < 100; i++ {
		items = append(items, protocol.AgentHistoryItem{
			AgentID:        KindCodex,
			ConversationID: fmt.Sprintf("active-%03d", i),
			UpdatedAt:      int64(1000 - i),
		})
	}
	for i := 0; i < 100; i++ {
		items = append(items, protocol.AgentHistoryItem{
			AgentID:        KindCodex,
			ConversationID: fmt.Sprintf("archived-%03d", i),
			UpdatedAt:      int64(900 - i),
			Archived:       true,
		})
	}
	sortHistoryItems(items)
	capped := CapHistoryPreservingArchive(items, 10)
	if len(capped) != 10 {
		t.Fatalf("capped len = %d, want 10", len(capped))
	}
	active, archived := 0, 0
	for _, item := range capped {
		if item.Archived {
			archived++
		} else {
			active++
		}
	}
	if active != 5 || archived != 5 {
		t.Fatalf("capped mix = %d active / %d archived, want 5/5", active, archived)
	}
	if got := CapHistoryPreservingArchive(items, 0); len(got) != 0 {
		t.Fatalf("zero limit returned %d items, want empty", len(got))
	}

	var skewed []protocol.AgentHistoryItem
	for i := 0; i < 2; i++ {
		skewed = append(skewed, protocol.AgentHistoryItem{
			AgentID:        KindCodex,
			ConversationID: fmt.Sprintf("only-active-%d", i),
			UpdatedAt:      int64(2000 - i),
		})
	}
	for i := 0; i < 100; i++ {
		skewed = append(skewed, protocol.AgentHistoryItem{
			AgentID:        KindCodex,
			ConversationID: fmt.Sprintf("only-archived-%03d", i),
			UpdatedAt:      int64(1000 - i),
			Archived:       true,
		})
	}
	sortHistoryItems(skewed)
	skewedCapped := CapHistoryPreservingArchive(skewed, 10)
	active, archived = 0, 0
	for _, item := range skewedCapped {
		if item.Archived {
			archived++
		} else {
			active++
		}
	}
	if len(skewedCapped) != 10 || active != 2 || archived != 8 {
		t.Fatalf("skewed capped = %d active / %d archived (len %d), want 2/8 (10)", active, archived, len(skewedCapped))
	}
}
