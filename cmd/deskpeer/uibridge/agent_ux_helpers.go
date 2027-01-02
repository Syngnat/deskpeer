package uibridge

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

const (
	// MaxInlineToolOutputLines caps inline tool output lines rendered per frame
	// before requiring the "Show full output" toggle.
	MaxInlineToolOutputLines = 80
	// MaxInlineToolOutputBytes caps inline tool output bytes rendered per frame
	// (6 KiB) to prevent UI layout/paint lag on 64 KiB command logs.
	MaxInlineToolOutputBytes = 6 * 1024

	stickyScrollDetachThresholdPx   = 48
	stickyScrollReengageThresholdPx = 24
)

var (
	userRequestBlockRe  = regexp.MustCompile(`(?is)<\s*(?:USER_REQUEST|user_query)\b[^>]*>(.*?)</\s*(?:USER_REQUEST|user_query)\s*>`)
	userRequestOpenRe   = regexp.MustCompile(`(?is)^.*?<\s*(?:USER_REQUEST|user_query)\b[^>]*>`)
	systemNoiseBlockRe  = regexp.MustCompile(`(?is)<\s*(?:SYSTEM_MESSAGE|system-reminder|ide_opened_file|ide_selection|context|environment_context)\b[^>]*>.*?</\s*(?:SYSTEM_MESSAGE|system-reminder|ide_opened_file|ide_selection|context|environment_context)\s*>`)
	genericXMLTagRe     = regexp.MustCompile(`</?[A-Za-z][A-Za-z0-9_:-]*(?:\s[^<>]{0,120})?>`)
	rawUUIDTitleRe      = regexp.MustCompile(`(?i)^(?:urn:uuid:|conv[-_]|sess[-_]|session[-_]|thread[-_]|chat[-_])?[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	rawHexDigestTitleRe = regexp.MustCompile(`(?i)^(?:conv[-_]|sess[-_]|session[-_]|thread[-_]|chat[-_])?[0-9a-f]{24,64}$`)
)

// FormatAgentLiveTimer formats a live streaming turn duration as "00:00",
// "00:04", "01:24", or "1:02:05" starting immediately at 0ms on Send.
func FormatAgentLiveTimer(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	secs := int(ms / 1000)
	if secs < 3600 {
		return fmt.Sprintf("%02d:%02d", secs/60, secs%60)
	}
	return fmt.Sprintf("%d:%02d:%02d", secs/3600, (secs%3600)/60, secs%60)
}

// CapToolOutputForDisplay caps inline tool output to the trailing 80 lines /
// 6 KiB when showFull is false, returning the safe UTF-8 display text, whether
// truncation occurred (or can be toggled), and whether raw exceeds the cap.
func CapToolOutputForDisplay(raw string, showFull bool) (text string, truncated bool, canToggle bool) {
	trimmed := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if trimmed == "" {
		return "", false, false
	}
	exceedsBytes := len(trimmed) > MaxInlineToolOutputBytes
	lineStart := 0
	linesSeen := 1
	exceedsLines := false
	for i := len(trimmed) - 1; i >= 0; i-- {
		if trimmed[i] == '\n' {
			if linesSeen >= MaxInlineToolOutputLines {
				lineStart = i + 1
				if strings.TrimSpace(trimmed[:i]) != "" {
					exceedsLines = true
				}
				break
			}
			linesSeen++
		}
	}
	canToggle = exceedsBytes || exceedsLines
	if !canToggle || showFull {
		return trimmed, false, canToggle
	}
	if exceedsBytes && len(trimmed)-lineStart > MaxInlineToolOutputBytes {
		byteStart := len(trimmed) - MaxInlineToolOutputBytes
		for byteStart < len(trimmed) && !utf8.RuneStart(trimmed[byteStart]) {
			byteStart++
		}
		if byteStart > lineStart {
			lineStart = byteStart
		}
	}
	tail := strings.TrimLeft(trimmed[lineStart:], "\r\n")
	if !strings.HasPrefix(tail, "…") {
		tail = "…\n" + tail
	}
	return tail, true, true
}

// SanitizeAgentSessionTitle strips <USER_REQUEST> and XML prompt wrappers,
// collapses whitespace, and returns "" for raw UUIDs, opaque conversation IDs,
// or generic placeholder titles like "Agent task".
func SanitizeAgentSessionTitle(raw, convID string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if m := userRequestBlockRe.FindStringSubmatch(s); len(m) == 2 && strings.TrimSpace(m[1]) != "" {
		s = m[1]
	} else if userRequestOpenRe.MatchString(s) {
		s = userRequestOpenRe.ReplaceAllString(s, "")
	}
	s = systemNoiseBlockRe.ReplaceAllString(s, " ")
	s = genericXMLTagRe.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if s == "" || strings.EqualFold(s, "Agent task") {
		return ""
	}
	trimmedPure := strings.Trim(s, "{}[]()\"'`")
	if rawUUIDTitleRe.MatchString(trimmedPure) || rawHexDigestTitleRe.MatchString(trimmedPure) {
		return ""
	}
	cid := strings.TrimSpace(convID)
	if cid != "" && strings.EqualFold(trimmedPure, cid) && isOpaqueIdentifier(cid) {
		return ""
	}
	runes := []rune(s)
	if len(runes) > 80 {
		return string(runes[:80]) + "…"
	}
	return s
}

func isOpaqueIdentifier(s string) bool {
	if strings.ContainsAny(s, " \t") {
		return false
	}
	if rawUUIDTitleRe.MatchString(s) || rawHexDigestTitleRe.MatchString(s) {
		return true
	}
	hasDigit := false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			hasDigit = true
		} else if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '-' || r == '_' || r == ':') {
			return false
		}
	}
	return hasDigit && len(s) >= 8
}

// FormatAgentSessionTitle returns a clean user-facing conversation title,
// falling back to localized "New conversation" when raw is empty, XML noise,
// "Agent task", or a raw UUID.
func FormatAgentSessionTitle(raw, convID string, tr func(string) string) string {
	if clean := SanitizeAgentSessionTitle(raw, convID); clean != "" {
		return clean
	}
	if tr == nil {
		return "New conversation"
	}
	return tr("New conversation")
}

// AgentBackgroundNeedsYou describes a background conversation waiting for user
// approval or question input while another conversation is open.
type AgentBackgroundNeedsYou struct {
	AgentID        string
	ConversationID string
	Title          string
	Status         string // "awaiting_approval" or "awaiting_input"
	BannerText     string
}

// FirstBackgroundNeedsYou returns the highest-priority background conversation
// (cid != ag.ConversationID) waiting on user confirmation or question input.
func FirstBackgroundNeedsYou(ag AgentSessionState, tr func(string) string) (AgentBackgroundNeedsYou, bool) {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	curCID := strings.TrimSpace(ag.ConversationID)
	titleByConv := make(map[string]AgentHistoryOption, len(ag.RecentSessions))
	for _, h := range ag.RecentSessions {
		if cid := strings.TrimSpace(h.ConversationID); cid != "" {
			titleByConv[cid] = h
		}
	}
	for _, t := range ag.Cockpit.Tasks {
		cid := strings.TrimSpace(t.ConversationID)
		if cid == "" || cid == curCID {
			continue
		}
		status := strings.ToLower(strings.TrimSpace(t.Status))
		if status != "awaiting_approval" && status != "awaiting_input" {
			if t.PendingApproval != nil && strings.TrimSpace(t.PendingApproval.Decision) == "" {
				status = "awaiting_approval"
			} else if t.PendingQuestion != nil && strings.TrimSpace(t.PendingQuestion.Status) == "" {
				status = "awaiting_input"
			} else {
				continue
			}
		}
		rawTitle := t.Title
		agentID := strings.TrimSpace(t.AgentID)
		if h, ok := titleByConv[cid]; ok {
			if clean := SanitizeAgentSessionTitle(h.Title, cid); clean != "" {
				rawTitle = clean
			}
			if agentID == "" {
				agentID = strings.TrimSpace(h.AgentID)
			}
		}
		if agentID == "" {
			agentID = ag.SelectedAgentID
		}
		title := FormatAgentSessionTitle(rawTitle, cid, tr)
		banner := fmt.Sprintf(tr("Background chat '%s' is waiting for your confirmation"), title)
		if status == "awaiting_input" {
			banner = fmt.Sprintf(tr("Background chat '%s' is waiting for your input"), title)
		}
		return AgentBackgroundNeedsYou{
			AgentID:        agentID,
			ConversationID: cid,
			Title:          title,
			Status:         status,
			BannerText:     banner,
		}, true
	}
	return AgentBackgroundNeedsYou{}, false
}

// ActiveWorkspaceCwdsFromState collects workspace directories that currently
// have an active running/awaiting task so BuildAgentProjectTree sorts them first.
func ActiveWorkspaceCwdsFromState(ag AgentSessionState) []string {
	var out []string
	for _, t := range ag.Cockpit.Tasks {
		st := strings.ToLower(strings.TrimSpace(t.Status))
		if st == "running" || st == "awaiting_approval" || st == "awaiting_input" {
			if cwd := strings.TrimSpace(t.Cwd); cwd != "" {
				out = append(out, cwd)
			}
		}
	}
	if (ag.Running || ag.ExternalInProgress) && strings.TrimSpace(ag.CurrentCwd) != "" {
		out = append(out, strings.TrimSpace(ag.CurrentCwd))
	}
	return out
}

// AgentStickyScrollTracker maintains sticky bottom-follow state across frames
// so collapsing tool cards (shrinking MaxY) can never yank a scrolled-up user
// back to the bottom.
type AgentStickyScrollTracker struct {
	AutoFollow     bool
	HasNewOutput   bool
	initialized    bool
	prevY          float32
	prevMaxY       float32
}

// Sync updates the sticky scroll latch from the current ScrollState and applies
// scroll.Y = math.MaxFloat32 only when auto-follow is active or force is true.
func (t *AgentStickyScrollTracker) Sync(scroll *ui.ScrollState, hasNewDelta, force bool) (autoFollow bool, hasNewOutput bool) {
	firstSync := !t.initialized
	if firstSync {
		t.initialized = true
		t.AutoFollow = true
	}
	if force {
		t.AutoFollow = true
		t.HasNewOutput = false
		if scroll != nil {
			scroll.Y = math.MaxFloat32
			t.prevY = scroll.MaxY
			t.prevMaxY = scroll.MaxY
		}
		return true, false
	}
	if scroll == nil {
		return t.AutoFollow, t.HasNewOutput
	}
	curY := scroll.Y
	curMaxY := scroll.MaxY
	if curY > curMaxY && curMaxY > 0 {
		curY = curMaxY
	}
	if t.AutoFollow {
		// Latch false ONLY when the user scrolled above (MaxY - 48) AND was not
		// simply sitting at the previous frame's bottom before MaxY grew.
		var userScrolledUp bool
		if firstSync {
			userScrolledUp = !hasNewDelta && curMaxY > stickyScrollDetachThresholdPx && curY > 0 && curY < curMaxY-stickyScrollDetachThresholdPx
		} else {
			userScrolledUp = curMaxY > stickyScrollDetachThresholdPx &&
				curY < curMaxY-stickyScrollDetachThresholdPx &&
				(curY < t.prevMaxY-stickyScrollDetachThresholdPx || curY < t.prevY-2)
		}
		if userScrolledUp {
			t.AutoFollow = false
			if hasNewDelta {
				t.HasNewOutput = true
			}
		} else if hasNewDelta || curMaxY > t.prevMaxY {
			scroll.Y = math.MaxFloat32
			curY = curMaxY
			t.HasNewOutput = false
		}
	} else {
		// Re-engage ONLY when the user actively scrolled downward to within 24px
		// of MaxY (never when a collapsing tool card shrinks MaxY onto curY!).
		userScrolledDownToBottom := curMaxY > 0 &&
			curY >= curMaxY-stickyScrollReengageThresholdPx &&
			curY > t.prevY+0.5
		if userScrolledDownToBottom {
			t.AutoFollow = true
			t.HasNewOutput = false
			scroll.Y = math.MaxFloat32
			curY = curMaxY
		} else if hasNewDelta {
			t.HasNewOutput = true
		}
	}
	t.prevY = curY
	t.prevMaxY = curMaxY
	return t.AutoFollow, t.HasNewOutput
}
