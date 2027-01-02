package uibridge

import (
	"fmt"
	"strings"
	"time"
)

func isBareFilesystemRoot(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || s == "/" || s == `\` {
		return true
	}
	if len(s) == 2 && isWindowsPath(s) {
		return true
	}
	if len(s) == 3 && isWindowsPath(s) && (s[2] == '\\' || s[2] == '/') {
		return true
	}
	return false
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
			if h.ConversationID == cid {
				if clean := SanitizeAgentSessionTitle(h.Title, cid); clean != "" {
					return clean
				}
			}
		}
	}
	for _, m := range ag.Messages {
		if m.Role == "user" && strings.TrimSpace(m.Text) != "" {
			t := SanitizeAgentSessionTitle(m.Text, ag.ConversationID)
			if t == "" {
				continue
			}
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

func appendProjectRecentSession(
	h AgentHistoryOption,
	agentID, origin, archive, currentCwd string,
	allowedRoots []string,
	ensureGroup func(rawPath string, allowed bool, lastUsed int64, sessCount int) *projectGroupAccum,
) bool {
	hAgent := strings.ToLower(strings.TrimSpace(h.AgentID))
	if agentID != "" && hAgent != "" && hAgent != agentID {
		return false
	}
	if origin != "" && NormalizeHistoryOrigin(h.Origin, h.Source) != origin {
		return false
	}
	switch archive {
	case "archived":
		if !h.Archived {
			return false
		}
	case "all":
	default:
		if h.Archived {
			return false
		}
	}
	cwd := strings.TrimSpace(h.Cwd)
	if cwd == "" {
		cwd = strings.TrimSpace(currentCwd)
	}
	allowed := len(allowedRoots) == 0 || IsPathWithinAnyRoot(cwd, allowedRoots)
	acc := ensureGroup(cwd, allowed, h.UpdatedAt, 0)
	if acc == nil {
		return false
	}
	cid := strings.TrimSpace(h.ConversationID)
	if cid != "" {
		if _, dup := acc.seenConvs[cid]; !dup {
			acc.seenConvs[cid] = struct{}{}
			acc.group.Sessions = append(acc.group.Sessions, h)
			if h.UpdatedAt > acc.group.LastUsedAt {
				acc.group.LastUsedAt = h.UpdatedAt
			}
		}
	}
	return true
}
