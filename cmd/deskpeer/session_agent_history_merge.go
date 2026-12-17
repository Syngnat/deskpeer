package main

import (
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

// mergeCatalogRecentSessions keeps cached archived rows when a catalog refresh
// arrives (catalog carries active sessions only), so archived filters don't
// flicker empty while the authoritative history_list response is in flight.
func mergeCatalogRecentSessions(catalogItems, existing []protocol.AgentHistoryItem) []protocol.AgentHistoryItem {
	out := make([]protocol.AgentHistoryItem, 0, len(catalogItems)+len(existing))
	seen := make(map[string]struct{}, len(catalogItems)+len(existing))
	for _, item := range catalogItems {
		out = append(out, item)
		seen[historyMergeKey(item)] = struct{}{}
	}
	for _, item := range existing {
		if !item.Archived {
			continue
		}
		key := historyMergeKey(item)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, item)
	}
	return out
}

func historyMergeKey(item protocol.AgentHistoryItem) string {
	return strings.ToLower(strings.TrimSpace(item.AgentID)) + "\x00" + strings.TrimSpace(item.ConversationID)
}
