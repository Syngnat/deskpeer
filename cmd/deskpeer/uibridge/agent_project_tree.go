package uibridge

import (
	"math"
	"sort"
	"strings"
)

const (
	// DefaultAgentSidebarWidth is the default desktop width for the AGY-style
	// Projects -> Conversations left sidebar.
	DefaultAgentSidebarWidth float32 = 320
	// MinAgentSidebarWidth is the minimum draggable width for the left sidebar.
	MinAgentSidebarWidth float32 = 220
	// MaxAgentSidebarWidth is the maximum draggable width for the left sidebar.
	MaxAgentSidebarWidth float32 = 560
)

// ClampAgentSidebarWidth normalizes a raw sidebar width (<=0 -> default,
// otherwise clamped to [MinAgentSidebarWidth, MaxAgentSidebarWidth] and rounded
// to whole DIPs).
func ClampAgentSidebarWidth(w float32) float32 {
	if w <= 0 || math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) {
		return DefaultAgentSidebarWidth
	}
	if w < MinAgentSidebarWidth {
		return MinAgentSidebarWidth
	}
	if w > MaxAgentSidebarWidth {
		return MaxAgentSidebarWidth
	}
	return float32(math.Round(float64(w)))
}

// AgentProjectGroup represents one workspace folder and its sessions in the
// AGY-style Projects -> Conversations tree.
type AgentProjectGroup struct {
	Path          string
	Name          string
	Allowed       bool
	IsCurrent     bool
	HasActiveTask bool
	LastUsedAt    int64
	SessionCount  int
	Sessions      []AgentHistoryOption
}

type projectGroupAccum struct {
	group     AgentProjectGroup
	seenConvs map[string]struct{}
}

// AgentProjectTreeOptions controls archive and empty-workspace visibility in
// the agent project tree. The zero value defaults to active sessions only and
// showing empty workspaces.
type AgentProjectTreeOptions struct {
	ArchiveFilter string // "active" (default), "archived", or "all"
	HideEmpty     bool
	ActiveCwds    []string
}

// BuildAgentProjectTree groups workspaces for selectedAgentID (matching
// discovered workspaces, the current workspace, and workspaces referenced by
// that agent's recent sessions), optionally filtered by origin ("", "cli",
// "client"), archive mode, empty-workspace visibility, and search query.
// Allowed roots are only used as a fallback when the host reported no
// discovered workspaces at all, so global permission roots never leak as empty
// project folders into an agent's sidebar.
func BuildAgentProjectTree(
	selectedAgentID string,
	currentCwd string,
	discovered []AgentDiscoveredWorkspaceOption,
	allowedRoots []string,
	recentSessions []AgentHistoryOption,
	originFilter string,
	query string,
	options ...AgentProjectTreeOptions,
) []AgentProjectGroup {
	opts := AgentProjectTreeOptions{ArchiveFilter: "active"}
	if len(options) > 0 {
		opts = options[0]
	}
	opts.ArchiveFilter = NormalizeAgentArchiveFilter(opts.ArchiveFilter)
	order := collectAgentProjectGroups(selectedAgentID, currentCwd, discovered, allowedRoots, recentSessions, originFilter, opts.ArchiveFilter)
	return filterAndSortProjectGroups(order, query, opts.HideEmpty, opts.ActiveCwds)
}

func collectAgentProjectGroups(
	selectedAgentID string,
	currentCwd string,
	discovered []AgentDiscoveredWorkspaceOption,
	allowedRoots []string,
	recentSessions []AgentHistoryOption,
	originFilter string,
	archiveFilter string,
) []*projectGroupAccum {
	agentID := strings.ToLower(strings.TrimSpace(selectedAgentID))
	origin := strings.ToLower(strings.TrimSpace(originFilter))
	archive := NormalizeAgentArchiveFilter(archiveFilter)
	byKey := make(map[string]*projectGroupAccum)
	var order []*projectGroupAccum
	hasAgentProjects := false

	ensureGroup := func(rawPath string, allowed bool, lastUsed int64, sessCount int) *projectGroupAccum {
		trimmed := strings.TrimSpace(rawPath)
		key := pathGroupKey(trimmed)
		if key == "" {
			return nil
		}
		if cur, ok := byKey[key]; ok {
			if allowed {
				cur.group.Allowed = true
			}
			if lastUsed > cur.group.LastUsedAt {
				cur.group.LastUsedAt = lastUsed
			}
			if sessCount > cur.group.SessionCount {
				cur.group.SessionCount = sessCount
			}
			return cur
		}
		name := ShortPathLabel(trimmed)
		if name == "" {
			name = trimmed
		}
		entry := &projectGroupAccum{
			group: AgentProjectGroup{
				Path:         trimmed,
				Name:         name,
				Allowed:      allowed,
				IsCurrent:    pathsEqualRemote(trimmed, currentCwd),
				LastUsedAt:   lastUsed,
				SessionCount: sessCount,
			},
			seenConvs: make(map[string]struct{}),
		}
		byKey[key] = entry
		order = append(order, entry)
		return entry
	}

	if archive != "archived" {
		for _, ws := range discovered {
			if isBareFilesystemRoot(ws.Path) && ws.SessionCount == 0 && !pathsEqualRemote(ws.Path, currentCwd) {
				continue
			}
			matchesAgent := agentID == "" || len(ws.AgentIDs) == 0
			for _, aid := range ws.AgentIDs {
				if strings.EqualFold(strings.TrimSpace(aid), agentID) {
					matchesAgent = true
					break
				}
			}
			if agentID != "" && !matchesAgent {
				continue
			}
			if ensureGroup(ws.Path, ws.Allowed, ws.LastUsedAt, ws.SessionCount) != nil {
				hasAgentProjects = true
			}
		}
		if strings.TrimSpace(currentCwd) != "" {
			ensureGroup(currentCwd, true, 0, 0)
		}
	}

	for _, h := range recentSessions {
		if appendProjectRecentSession(h, agentID, origin, archive, currentCwd, allowedRoots, ensureGroup) {
			hasAgentProjects = true
		}
	}
	if archive != "archived" && !hasAgentProjects && len(discovered) == 0 {
		for _, r := range allowedRoots {
			if isBareFilesystemRoot(r) {
				continue
			}
			ensureGroup(r, true, 0, 0)
		}
	}
	return order
}

func filterAndSortProjectGroups(order []*projectGroupAccum, query string, hideEmpty bool, activeCwds []string) []AgentProjectGroup {
	needle := strings.ToLower(strings.TrimSpace(query))
	hasChildWorkspace := false
	allPaths := make([]string, 0, len(order))
	for _, acc := range order {
		allPaths = append(allPaths, acc.group.Path)
		if len(acc.group.Sessions) > 0 || acc.group.SessionCount > 0 {
			hasChildWorkspace = true
		}
	}

	out := make([]AgentProjectGroup, 0, len(order))
	for _, acc := range order {
		sort.SliceStable(acc.group.Sessions, func(i, j int) bool {
			if acc.group.Sessions[i].Pinned != acc.group.Sessions[j].Pinned {
				return acc.group.Sessions[i].Pinned
			}
			return acc.group.Sessions[i].UpdatedAt > acc.group.Sessions[j].UpdatedAt
		})
		if len(acc.group.Sessions) > acc.group.SessionCount {
			acc.group.SessionCount = len(acc.group.Sessions)
		}
		if isBareFilesystemRoot(acc.group.Path) && acc.group.SessionCount == 0 && len(acc.group.Sessions) == 0 && !acc.group.IsCurrent {
			continue
		}
		for _, s := range acc.group.Sessions {
			if s.LiveStatus == "running" || s.LiveStatus == "awaiting_approval" || s.LiveStatus == "awaiting_input" {
				acc.group.HasActiveTask = true
			}
			if s.UpdatedAt > acc.group.LastUsedAt {
				acc.group.LastUsedAt = s.UpdatedAt
			}
		}
		if !acc.group.HasActiveTask {
			for _, ac := range activeCwds {
				if pathsEqualRemote(ac, acc.group.Path) || PathsMatchOrSubdir(ac, acc.group.Path) {
					acc.group.HasActiveTask = true
					break
				}
			}
		}
		if hasChildWorkspace && len(acc.group.Sessions) == 0 && acc.group.SessionCount == 0 && needle == "" && !acc.group.IsCurrent {
			if hasAnyChildPath(acc.group.Path, allPaths) {
				continue
			}
		}
		if needle != "" {
			nameMatch := strings.Contains(strings.ToLower(acc.group.Name), needle) ||
				strings.Contains(strings.ToLower(acc.group.Path), needle)
			if !nameMatch {
				var matched []AgentHistoryOption
				for _, s := range acc.group.Sessions {
					cleanTitle := SanitizeAgentSessionTitle(s.Title, s.ConversationID)
					if strings.Contains(strings.ToLower(s.Title), needle) ||
						strings.Contains(strings.ToLower(cleanTitle), needle) ||
						strings.Contains(strings.ToLower(s.ConversationID), needle) {
						matched = append(matched, s)
					}
				}
				if len(matched) == 0 {
					continue
				}
				acc.group.Sessions = matched
			}
		}
		if hideEmpty && acc.group.SessionCount == 0 && !acc.group.IsCurrent && !acc.group.HasActiveTask {
			continue
		}
		out = append(out, acc.group)
	}

	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.HasActiveTask != b.HasActiveTask {
			return a.HasActiveTask
		}
		if a.IsCurrent != b.IsCurrent {
			return a.IsCurrent
		}
		aHasSess := len(a.Sessions) > 0 || a.SessionCount > 0
		bHasSess := len(b.Sessions) > 0 || b.SessionCount > 0
		if aHasSess != bHasSess {
			return aHasSess
		}
		if a.LastUsedAt != b.LastUsedAt {
			return a.LastUsedAt > b.LastUsedAt
		}
		if a.SessionCount != b.SessionCount {
			return a.SessionCount > b.SessionCount
		}
		la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if la != lb {
			return la < lb
		}
		return pathGroupKey(a.Path) < pathGroupKey(b.Path)
	})
	return out
}
