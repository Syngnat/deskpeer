package uibridge

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// UnwrapAgentShellCommand strips common Windows/Unix shell wrappers
// (pwsh -Command, powershell -Command, cmd /c, bash/zsh/sh -lc) so tool rows
// show the actual command even when connected to older remote hosts.
func UnwrapAgentShellCommand(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	exe, rest, ok := splitLeadingCmdToken(s)
	if !ok {
		return s
	}
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(exe, `\`, "/")))
	if base == "env" {
		nextExe, nextRest, ok2 := splitLeadingCmdToken(rest)
		if !ok2 {
			return s
		}
		base = strings.ToLower(filepath.Base(strings.ReplaceAll(nextExe, `\`, "/")))
		rest = nextRest
	}
	switch base {
	case "pwsh", "pwsh.exe", "powershell", "powershell.exe":
		if inner, ok := extractPSCmd(rest); ok {
			return inner
		}
	case "cmd", "cmd.exe":
		if inner, ok := extractWinCmd(rest); ok {
			return inner
		}
	case "sh", "bash", "zsh", "fish", "dash", "ksh", "ash":
		if inner, ok := extractUnixShellCmd(rest); ok {
			return inner
		}
	}
	return s
}

func splitLeadingCmdToken(s string) (string, string, bool) {
	s = strings.TrimLeft(s, " \t")
	if s == "" {
		return "", "", false
	}
	if s[0] == '"' || s[0] == '\'' {
		q := s[0]
		for i := 1; i < len(s); i++ {
			if s[i] == '\\' && q == '"' && i+1 < len(s) {
				i++
				continue
			}
			if s[i] == q {
				return s[1:i], strings.TrimLeft(s[i+1:], " \t"), true
			}
		}
		return "", "", false
	}
	idx := strings.IndexAny(s, " \t")
	if idx < 0 {
		return s, "", true
	}
	return s[:idx], strings.TrimLeft(s[idx+1:], " \t"), true
}

func trimOuterShellQuotes(s string) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) < 2 {
		return trimmed
	}
	first, last := trimmed[0], trimmed[len(trimmed)-1]
	if (first == '\'' && last == '\'') || (first == '"' && last == '"') {
		inner := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
		if inner != "" {
			if first == '"' {
				inner = strings.ReplaceAll(inner, `\"`, `"`)
			} else {
				inner = strings.ReplaceAll(inner, `''`, `'`)
			}
			return inner
		}
	}
	return trimmed
}

func extractPSCmd(rest string) (string, bool) {
	cur := rest
	for cur != "" {
		tok, next, ok := splitLeadingCmdToken(cur)
		if !ok {
			return "", false
		}
		switch strings.ToLower(tok) {
		case "-command", "-c":
			inner := trimOuterShellQuotes(next)
			if inner != "" && inner != "-" {
				return inner, true
			}
			return "", false
		case "-nologo", "-noprofile", "-noninteractive", "-sta", "-mta", "-nop", "-nol", "-noni":
			cur = next
		case "-executionpolicy", "-ep", "-windowstyle", "-w", "-inputformat", "-outputformat", "-workingdirectory":
			_, next2, ok2 := splitLeadingCmdToken(next)
			if !ok2 {
				return "", false
			}
			cur = next2
		default:
			return "", false
		}
	}
	return "", false
}

func extractWinCmd(rest string) (string, bool) {
	cur := rest
	for cur != "" {
		tok, next, ok := splitLeadingCmdToken(cur)
		if !ok {
			return "", false
		}
		switch strings.ToLower(tok) {
		case "/c", "/k":
			inner := trimOuterShellQuotes(next)
			if inner != "" {
				return inner, true
			}
			return "", false
		case "/s", "/d", "/q", "/u", "/a", "/v:on", "/v:off", "/e:on", "/e:off":
			cur = next
		default:
			return "", false
		}
	}
	return "", false
}

func extractUnixShellCmd(rest string) (string, bool) {
	cur := rest
	for cur != "" {
		tok, next, ok := splitLeadingCmdToken(cur)
		if !ok {
			return "", false
		}
		switch tok {
		case "-c", "-lc", "-cl", "-ic", "-ci", "-ec", "-ce", "-lce", "-elc":
			inner := trimOuterShellQuotes(next)
			if inner != "" {
				return inner, true
			}
			return "", false
		case "-l", "-i", "-e", "-u", "-x", "--login", "--noprofile", "--norc":
			cur = next
		default:
			return "", false
		}
	}
	return "", false
}

// LiveThinkingPreview returns the trailing lines/excerpt of thinking text so
// users can watch model reasoning progress live without flooding the viewport.
func LiveThinkingPreview(raw string, maxLines, maxRunes int) string {
	return tailTextPreview(raw, maxLines, maxRunes)
}

// LiveToolOutputPreview returns the trailing lines of a running command's output
// so stdout/stderr progress is visible immediately without expanding the card.
func LiveToolOutputPreview(raw string, maxLines, maxRunes int) string {
	return tailTextPreview(raw, maxLines, maxRunes)
}

func tailTextPreview(raw string, maxLines, maxRunes int) string {
	end := len(raw)
	for end > 0 {
		r, sz := utf8.DecodeLastRuneInString(raw[:end])
		if r != ' ' && r != '\t' && r != '\r' && r != '\n' {
			break
		}
		end -= sz
	}
	if end == 0 {
		return ""
	}
	if maxLines <= 0 {
		maxLines = 6
	}
	if maxRunes <= 0 {
		maxRunes = 400
	}

	lineStart := 0
	linesSeen := 1
	truncated := false
	for i := end - 1; i >= 0; i-- {
		if raw[i] == '\n' {
			if linesSeen >= maxLines {
				lineStart = i + 1
				if strings.TrimSpace(raw[:i]) != "" {
					truncated = true
				}
				break
			}
			linesSeen++
		}
	}

	runeStart := end
	runesSeen := 0
	for runeStart > lineStart && runesSeen < maxRunes {
		r, sz := utf8.DecodeLastRuneInString(raw[:runeStart])
		runeStart -= sz
		if r != '\r' {
			runesSeen++
		}
	}
	if runeStart > lineStart {
		if strings.TrimSpace(raw[:runeStart]) != "" {
			truncated = true
		}
		lineStart = runeStart
	}

	tail := strings.TrimSpace(strings.ReplaceAll(raw[lineStart:end], "\r\n", "\n"))
	tail = strings.ReplaceAll(tail, "\r", "\n")
	if tail == "" {
		return ""
	}
	if truncated && !strings.HasPrefix(tail, "…") {
		return "… " + tail
	}
	return tail
}

// FormatAgentElapsed formats a positive millisecond duration as a compact timer
// ("8s", "1m 24s", "1h 02m").
func FormatAgentElapsed(ms int64) string {
	if ms < 1000 {
		return ""
	}
	secs := int(ms / 1000)
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	mins := secs / 60
	remSecs := secs % 60
	if mins < 60 {
		return fmt.Sprintf("%dm %02ds", mins, remSecs)
	}
	hours := mins / 60
	remMins := mins % 60
	return fmt.Sprintf("%dh %02dm", hours, remMins)
}

// LocalizeAgentStatus translates both fixed and structured Codex/Agent status
// banners (e.g. "Starting MCP server: foo", "Starting Codex…", "Retrying: ...",
// "Step 2/5: ...", "Plan progress: 2/5", "Preparing workspace checkpoint…",
// "Waiting for model response…") so localized UIs never leak raw English.
func LocalizeAgentStatus(raw string, tr func(string) string) string {
	s := strings.TrimSpace(raw)
	if s == "" || tr == nil {
		return s
	}
	if strings.HasSuffix(s, "...") {
		sEllipsis := strings.TrimSuffix(s, "...") + "…"
		if translated := tr(sEllipsis); translated != sEllipsis {
			return translated
		}
	}
	if translated := tr(s); translated != s {
		return translated
	}
	if rest, ok := strings.CutPrefix(s, "Starting MCP server: "); ok {
		return fmt.Sprintf(tr("Starting MCP server: %s"), strings.TrimSpace(rest))
	}
	if rest, ok := strings.CutPrefix(s, "Starting "); ok {
		name := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(rest, "…"), "..."))
		if name != "" {
			return fmt.Sprintf(tr("Starting %s…"), name)
		}
		return tr("Starting…")
	}
	if rest, ok := strings.CutPrefix(s, "Retrying: "); ok {
		return fmt.Sprintf(tr("Retrying: %s"), strings.TrimSpace(rest))
	}
	if rest, ok := strings.CutPrefix(s, "Plan progress: "); ok {
		return fmt.Sprintf(tr("Plan progress: %s"), strings.TrimSpace(rest))
	}
	if rest, ok := strings.CutPrefix(s, "Step "); ok {
		if frac, step, found := strings.Cut(rest, ": "); found && strings.Contains(frac, "/") {
			return fmt.Sprintf(tr("Step %s: %s"), strings.TrimSpace(frac), strings.TrimSpace(step))
		}
	}
	return tr(s)
}

// FormatAgentLiveActivity returns a concise, specific real-time description of
// what the streaming assistant turn is currently doing.
func FormatAgentLiveActivity(msg AgentChatMessageState, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	for _, ap := range EffectiveMessageApprovals(msg) {
		if strings.TrimSpace(ap.Decision) == "" {
			if title := strings.TrimSpace(ap.Title); title != "" {
				return tr("Waiting for approval") + " · " + title
			}
			return tr("Waiting for approval")
		}
	}
	for _, q := range msg.Questions {
		st := strings.ToLower(strings.TrimSpace(q.Status))
		if st == "" || st == "pending" {
			return tr("Waiting for your answer")
		}
	}
	visible := FilterVisibleAgentTools(msg.Tools)
	for i := len(visible) - 1; i >= 0; i-- {
		if visible[i].Status == "running" {
			verb, detail := FormatAgentToolActivityHeader(visible[i], tr)
			if detail != "" {
				return fmt.Sprintf("%s: %s", tr("Running"), detail)
			}
			if verb != "" {
				return fmt.Sprintf("%s: %s", tr("Running"), verb)
			}
			return tr("Running…")
		}
	}
	if msg.ActivePhase == "thinking" {
		return tr("Thinking…")
	}
	if msg.ActivePhase == "text" && strings.TrimSpace(msg.Text) != "" {
		return tr("Writing response…")
	}
	if st := strings.TrimSpace(msg.StatusText); st != "" {
		return LocalizeAgentStatus(st, tr)
	}
	if strings.TrimSpace(msg.Thinking) != "" && strings.TrimSpace(msg.Text) == "" {
		return tr("Thinking…")
	}
	if strings.TrimSpace(msg.Text) != "" {
		return tr("Writing response…")
	}
	return tr("Waiting for agent output…")
}

// FormatAgentTerminalStatus returns the clear settled badge label and tone
// ("success", "neutral", "danger") for a non-streaming assistant message.
func FormatAgentTerminalStatus(msg AgentChatMessageState, tr func(string) string) (string, string) {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	if msg.Streaming {
		return "", ""
	}
	if msg.Cancelled || strings.EqualFold(strings.TrimSpace(msg.StatusText), "cancelled") || strings.EqualFold(strings.TrimSpace(msg.StatusText), tr("Cancelled")) {
		return tr("Stopped"), "neutral"
	}
	if strings.TrimSpace(msg.ErrorText) != "" {
		return tr("Failed"), "danger"
	}
	return tr("Completed"), "success"
}

// ShouldShowChatStatusBanner reports whether StatusBanner should render above
// the Chat Stream viewport. Transient history-resume banners are suppressed in
// Chat Stream to avoid vertical layout jumps on session switches (L-028).
func ShouldShowChatStatusBanner(ag AgentSessionState) bool {
	s := strings.TrimSpace(ag.StatusBanner)
	if s == "" || ag.ErrorText != "" || ag.DirPickerOpen || ag.HistoryOpen {
		return false
	}
	if !ag.Running && (strings.HasPrefix(s, "Resuming session:") || strings.HasPrefix(s, "正在恢复会话：")) {
		return false
	}
	return true
}
