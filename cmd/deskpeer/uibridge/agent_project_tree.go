package uibridge

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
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
	Path         string
	Name         string
	Allowed      bool
	IsCurrent    bool
	LastUsedAt   int64
	SessionCount int
	Sessions     []AgentHistoryOption
}

type projectGroupAccum struct {
	group     AgentProjectGroup
	seenConvs map[string]struct{}
	matchSelf bool
}

// BuildAgentProjectTree groups workspaces (discovered + explicit roots +
// workspaces referenced by recent sessions) with their sessions for
// selectedAgentID, optionally filtered by origin ("", "cli", "client") and
// search query.
func BuildAgentProjectTree(
	selectedAgentID string,
	currentCwd string,
	discovered []AgentDiscoveredWorkspaceOption,
	allowedRoots []string,
	recentSessions []AgentHistoryOption,
	originFilter string,
	query string,
) []AgentProjectGroup {
	order := collectAgentProjectGroups(selectedAgentID, currentCwd, discovered, allowedRoots, recentSessions, originFilter)
	return filterAndSortProjectGroups(order, query)
}

func collectAgentProjectGroups(
	selectedAgentID string,
	currentCwd string,
	discovered []AgentDiscoveredWorkspaceOption,
	allowedRoots []string,
	recentSessions []AgentHistoryOption,
	originFilter string,
) []*projectGroupAccum {
	agentID := strings.ToLower(strings.TrimSpace(selectedAgentID))
	origin := strings.ToLower(strings.TrimSpace(originFilter))
	byKey := make(map[string]*projectGroupAccum)
	var order []*projectGroupAccum

	ensureGroup := func(rawPath string, allowed bool, lastUsed int64, sessCount int, matchesAgent bool) *projectGroupAccum {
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
			if matchesAgent {
				cur.matchSelf = true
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
			matchSelf: matchesAgent,
		}
		byKey[key] = entry
		order = append(order, entry)
		return entry
	}

	for _, ws := range discovered {
		matchesAgent := agentID == ""
		for _, aid := range ws.AgentIDs {
			if strings.EqualFold(strings.TrimSpace(aid), agentID) {
				matchesAgent = true
				break
			}
		}
		ensureGroup(ws.Path, ws.Allowed, ws.LastUsedAt, ws.SessionCount, matchesAgent)
	}
	if strings.TrimSpace(currentCwd) != "" {
		ensureGroup(currentCwd, true, 0, 0, false)
	}
	for _, r := range allowedRoots {
		ensureGroup(r, true, 0, 0, false)
	}

	for _, h := range recentSessions {
		hAgent := strings.ToLower(strings.TrimSpace(h.AgentID))
		if agentID != "" && hAgent != "" && hAgent != agentID {
			continue
		}
		if origin != "" && NormalizeHistoryOrigin(h.Origin, h.Source) != origin {
			continue
		}
		cwd := strings.TrimSpace(h.Cwd)
		if cwd == "" {
			cwd = strings.TrimSpace(currentCwd)
		}
		acc := ensureGroup(cwd, true, h.UpdatedAt, 0, true)
		if acc == nil {
			continue
		}
		cid := strings.TrimSpace(h.ConversationID)
		if cid == "" {
			continue
		}
		if _, dup := acc.seenConvs[cid]; dup {
			continue
		}
		acc.seenConvs[cid] = struct{}{}
		acc.group.Sessions = append(acc.group.Sessions, h)
		if h.UpdatedAt > acc.group.LastUsedAt {
			acc.group.LastUsedAt = h.UpdatedAt
		}
	}
	return order
}

func filterAndSortProjectGroups(order []*projectGroupAccum, query string) []AgentProjectGroup {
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
			return acc.group.Sessions[i].UpdatedAt > acc.group.Sessions[j].UpdatedAt
		})
		if len(acc.group.Sessions) > acc.group.SessionCount {
			acc.group.SessionCount = len(acc.group.Sessions)
		}
		if hasChildWorkspace && len(acc.group.Sessions) == 0 && acc.group.SessionCount == 0 && !acc.matchSelf && needle == "" {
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
					if strings.Contains(strings.ToLower(s.Title), needle) ||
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
		out = append(out, acc.group)
	}

	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		aHasSess := len(a.Sessions) > 0
		bHasSess := len(b.Sessions) > 0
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

func hasAnyChildPath(parentPath string, allPaths []string) bool {
	parentKey := pathGroupKey(parentPath)
	if parentKey == "" {
		return false
	}
	win := isWindowsPath(parentPath)
	sep := "/"
	if win {
		sep = `\`
	}
	prefix := parentKey
	if !strings.HasSuffix(prefix, sep) {
		prefix += sep
	}
	for _, p := range allPaths {
		k := pathGroupKey(p)
		if k != "" && k != parentKey && strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

// CurrentConversationTitle returns the active conversation's title for header breadcrumbs.
func CurrentConversationTitle(ag AgentSessionState, fallback string) string {
	if cid := strings.TrimSpace(ag.ConversationID); cid != "" {
		for _, h := range ag.RecentSessions {
			if h.ConversationID == cid && strings.TrimSpace(h.Title) != "" {
				return strings.TrimSpace(h.Title)
			}
		}
	}
	for _, m := range ag.Messages {
		if m.Role == "user" && strings.TrimSpace(m.Text) != "" {
			t := strings.TrimSpace(strings.ReplaceAll(m.Text, "\n", " "))
			runes := []rune(t)
			if len(runes) > 48 {
				return string(runes[:48]) + "…"
			}
			return t
		}
	}
	return fallback
}

// FormatRelativeAge formats a Unix timestamp into AGY-style compact age ("1m", "2h", "3d").
func FormatRelativeAge(unixSec int64, nowSec int64) string {
	if unixSec <= 0 {
		return ""
	}
	if nowSec <= 0 {
		nowSec = time.Now().Unix()
	}
	diff := nowSec - unixSec
	if diff < 60 {
		return "now"
	}
	if diff < 3600 {
		return fmt.Sprintf("%dm", diff/60)
	}
	if diff < 86400 {
		return fmt.Sprintf("%dh", diff/3600)
	}
	days := diff / 86400
	if days < 30 {
		return fmt.Sprintf("%dd", days)
	}
	return fmt.Sprintf("%dw", days/7)
}

func pathGroupKey(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	win := isWindowsPath(trimmed)
	norm := normalizeRemotePath(trimmed, win)
	if win {
		return strings.ToLower(norm)
	}
	return norm
}

func pathsEqualRemote(a, b string) bool {
	ka := pathGroupKey(a)
	kb := pathGroupKey(b)
	return ka != "" && ka == kb
}
