package main

import (
	"testing"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestMergeCatalogRecentSessionsPreservesArchivedRows(t *testing.T) {
	catalog := []protocol.AgentHistoryItem{
		{AgentID: "codex", Cwd: "/work/a", ConversationID: "active-1", Title: "Active"},
		{AgentID: "codex", Cwd: "/work/b", ConversationID: "now-active", Title: "Active Now"},
	}
	existing := []protocol.AgentHistoryItem{
		{AgentID: "codex", Cwd: "/work/b", ConversationID: "now-active", Title: "Stale Active"},
		{AgentID: "codex", Cwd: "/work/old", ConversationID: "archived-1", Title: "Archived", Archived: true},
		{AgentID: "claude", Cwd: "/work/old", ConversationID: "archived-2", Title: "Claude Archived", Archived: true},
	}
	merged := mergeCatalogRecentSessions(catalog, existing)
	if len(merged) != 4 {
		t.Fatalf("merged len = %d, want 4: %+v", len(merged), merged)
	}
	byKey := make(map[string]protocol.AgentHistoryItem, len(merged))
	for _, item := range merged {
		byKey[historyMergeKey(item)] = item
	}
	if got := byKey[historyMergeKey(protocol.AgentHistoryItem{AgentID: "codex", ConversationID: "now-active"})]; got.Archived || got.Title != "Active Now" {
		t.Fatalf("catalog active row should replace stale existing row: %+v", got)
	}
	if got := byKey[historyMergeKey(protocol.AgentHistoryItem{AgentID: "codex", ConversationID: "archived-1"})]; !got.Archived {
		t.Fatalf("archived codex row lost: %+v", got)
	}
	if got := byKey[historyMergeKey(protocol.AgentHistoryItem{AgentID: "claude", ConversationID: "archived-2"})]; !got.Archived {
		t.Fatalf("archived claude row lost: %+v", got)
	}
}
