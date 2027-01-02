package uibridge

import (
	"sort"
	"strings"
)

// AgentHistoryFilterResult summarizes filtered history items and scope/origin counts
// for the currently selected Agent CLI.
type AgentHistoryFilterResult struct {
	Items          []AgentHistoryOption
	WorkspaceCount int
	AllCount       int
	CLICount       int
	ClientCount    int
	ActiveCount    int
	ArchivedCount  int
}

// NormalizeAgentArchiveFilter normalizes the left-tree archive filter to
// "active" (default), "archived", or "all".
func NormalizeAgentArchiveFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "archived":
		return "archived"
	case "all":
		return "all"
	default:
		return "active"
	}
}

// NormalizeHistoryOrigin resolves the effective origin ("cli", "client", or "deskpeer")
// while remaining backward-compatible with older hosts that only send Source.
func NormalizeHistoryOrigin(origin, source string) string {
	switch strings.ToLower(strings.TrimSpace(origin)) {
	case "cli":
		return "cli"
	case "client":
		return "client"
	case "deskpeer":
		return "deskpeer"
	}
	if strings.EqualFold(strings.TrimSpace(source), "native") {
		return "cli"
	}
	return "deskpeer"
}

// HistoryOriginBadgeLabel returns a concise localized badge label for a history session origin.
func HistoryOriginBadgeLabel(origin, source string, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	switch NormalizeHistoryOrigin(origin, source) {
	case "cli":
		return "CLI"
	case "client":
		return tr("Client")
	default:
		return "DeskPeer"
	}
}

// PathsMatchOrSubdir reports whether itemPath equals basePath or resides strictly
// inside basePath, handling both POSIX and Windows remote paths.
func PathsMatchOrSubdir(itemPath, basePath string) bool {
	item := strings.TrimSpace(itemPath)
	base := strings.TrimSpace(basePath)
	if item == "" || base == "" {
		return false
	}
	winStyle := isWindowsPath(item) || isWindowsPath(base)
	sep := "/"
	if winStyle {
		sep = `\`
	}
	ni := normalizeRemotePath(item, winStyle)
	nb := normalizeRemotePath(base, winStyle)
	if ni == "" || nb == "" {
		return false
	}
	return isPathEqualOrUnder(ni, nb, sep, winStyle)
}

// FilterAgentHistory filters recent sessions strictly by selectedAgentID,
// computes workspace vs all-workspace counts and CLI vs Client counts,
// and applies scope, archive, origin, and search-query filters.
func FilterAgentHistory(
	sessions []AgentHistoryOption,
	selectedAgentID, currentCwd string,
	allWorkspaces bool,
	originFilter, query string,
	archiveFilters ...string,
) AgentHistoryFilterResult {
	agent := strings.ToLower(strings.TrimSpace(selectedAgentID))
	cwd := strings.TrimSpace(currentCwd)
	origin := strings.ToLower(strings.TrimSpace(originFilter))
	needle := strings.ToLower(strings.TrimSpace(query))
	archiveFilter := "active"
	if len(archiveFilters) > 0 {
		archiveFilter = NormalizeAgentArchiveFilter(archiveFilters[0])
	}

	var res AgentHistoryFilterResult
	agentScoped := make([]AgentHistoryOption, 0, len(sessions))
	for _, h := range sessions {
		if agent != "" && !strings.EqualFold(strings.TrimSpace(h.AgentID), agent) {
			continue
		}
		agentScoped = append(agentScoped, h)
	}

	archiveAll := make([]AgentHistoryOption, 0, len(agentScoped))
	for _, h := range agentScoped {
		switch archiveFilter {
		case "archived":
			if !h.Archived {
				continue
			}
		case "all":
		default:
			if h.Archived {
				continue
			}
		}
		archiveAll = append(archiveAll, h)
		inWorkspace := cwd != "" && PathsMatchOrSubdir(h.Cwd, cwd)
		if inWorkspace {
			res.WorkspaceCount++
		}
	}
	res.AllCount = len(archiveAll)

	scoped := make([]AgentHistoryOption, 0, len(archiveAll))
	for _, h := range archiveAll {
		inWorkspace := cwd != "" && PathsMatchOrSubdir(h.Cwd, cwd)
		if !allWorkspaces && cwd != "" && !inWorkspace {
			continue
		}
		scoped = append(scoped, h)
	}

	for _, h := range agentScoped {
		inWorkspace := cwd != "" && PathsMatchOrSubdir(h.Cwd, cwd)
		if !allWorkspaces && cwd != "" && !inWorkspace {
			continue
		}
		if h.Archived {
			res.ArchivedCount++
		} else {
			res.ActiveCount++
		}
	}
	for _, h := range scoped {
		normOrigin := NormalizeHistoryOrigin(h.Origin, h.Source)
		switch normOrigin {
		case "cli":
			res.CLICount++
		case "client":
			res.ClientCount++
		}
	}

	res.Items = make([]AgentHistoryOption, 0, len(scoped))
	for _, h := range scoped {
		normOrigin := NormalizeHistoryOrigin(h.Origin, h.Source)
		if origin != "" && normOrigin != origin {
			continue
		}
		if needle != "" {
			title := strings.ToLower(h.Title)
			path := strings.ToLower(h.Cwd)
			conv := strings.ToLower(h.ConversationID)
			if !strings.Contains(title, needle) && !strings.Contains(path, needle) && !strings.Contains(conv, needle) {
				continue
			}
		}
		res.Items = append(res.Items, h)
	}
	sort.SliceStable(res.Items, func(i, j int) bool {
		if res.Items[i].Pinned != res.Items[j].Pinned {
			return res.Items[i].Pinned
		}
		return res.Items[i].UpdatedAt > res.Items[j].UpdatedAt
	})
	return res
}

// SortAndFilterWorkspaces partitions discovered workspaces into those previously
// used by selectedAgentID and those used only by other agents, filtering by query.
func SortAndFilterWorkspaces(
	discovered []AgentDiscoveredWorkspaceOption,
	selectedAgentID, query string,
) (matching []AgentDiscoveredWorkspaceOption, others []AgentDiscoveredWorkspaceOption) {
	agent := strings.ToLower(strings.TrimSpace(selectedAgentID))
	needle := strings.ToLower(strings.TrimSpace(query))

	matchesQuery := func(ws AgentDiscoveredWorkspaceOption) bool {
		if needle == "" {
			return true
		}
		if strings.Contains(strings.ToLower(ws.Path), needle) {
			return true
		}
		if strings.Contains(strings.ToLower(ShortPathLabel(ws.Path)), needle) {
			return true
		}
		for _, id := range ws.AgentIDs {
			if strings.Contains(strings.ToLower(id), needle) {
				return true
			}
		}
		return false
	}

	hasAgent := func(ws AgentDiscoveredWorkspaceOption) bool {
		if agent == "" {
			return true
		}
		for _, id := range ws.AgentIDs {
			if strings.EqualFold(strings.TrimSpace(id), agent) {
				return true
			}
		}
		return false
	}

	for _, ws := range discovered {
		if !matchesQuery(ws) {
			continue
		}
		if hasAgent(ws) {
			matching = append(matching, ws)
		} else {
			others = append(others, ws)
		}
	}

	sortWS := func(list []AgentDiscoveredWorkspaceOption) {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Allowed != list[j].Allowed {
				return list[i].Allowed
			}
			if list[i].LastUsedAt != list[j].LastUsedAt {
				return list[i].LastUsedAt > list[j].LastUsedAt
			}
			if list[i].SessionCount != list[j].SessionCount {
				return list[i].SessionCount > list[j].SessionCount
			}
			return list[i].Path < list[j].Path
		})
	}
	sortWS(matching)
	sortWS(others)
	return matching, others
}
