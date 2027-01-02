package uibridge

import (
	"fmt"
	"strings"
)

// BuiltinAgentSlashCommands returns the supported DeskPeer cockpit slash shortcuts.
func BuiltinAgentSlashCommands(tr func(string) string) []AgentSlashCommand {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	return []AgentSlashCommand{
		{Command: "/diff", Description: tr("Inspect workspace Git diff"), Scope: "deskpeer"},
		{Command: "/test", Description: tr("Run project tests in workspace"), Scope: "deskpeer"},
		{Command: "/undo", Description: tr("Rollback the latest turn checkpoint"), Scope: "deskpeer"},
		{Command: "/status", Description: tr("Refresh workspace & task status"), Scope: "deskpeer"},
		{Command: "/screenshot", Description: tr("Capture host screen snapshot"), Scope: "deskpeer"},
		{Command: "/review", Description: tr("Cross-review current diff with another Agent"), Scope: "deskpeer"},
		{Command: "/handoff", Description: tr("Hand off task context to another Agent"), Scope: "deskpeer"},
		{Command: "/crew", Description: tr("Launch multi-agent AI Crew on an objective"), Scope: "deskpeer"},
	}
}

// IsDeskPeerSlashShortcut reports whether cmd is one of DeskPeer's built-in
// local cockpit actions (as opposed to a CLI slash command forwarded to the Agent).
func IsDeskPeerSlashShortcut(cmd string) bool {
	switch strings.ToLower(strings.TrimSpace(cmd)) {
	case "/diff", "/test", "/undo", "/status", "/screenshot", "/review", "/handoff":
		return true
	default:
		return false
	}
}

// ParseCrewSlashCommand parses "/crew <objective>" (or bare "/crew") from a composer draft.
func ParseCrewSlashCommand(raw string) (objective string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < len("/crew") || !strings.EqualFold(trimmed[:len("/crew")], "/crew") {
		return "", false
	}
	rest := trimmed[len("/crew"):]
	if rest != "" {
		r := rest[0]
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			return "", false
		}
	}
	return strings.TrimSpace(rest), true
}

// FilterSlashCommands returns matching DeskPeer slash commands when draft starts with '/' on a single token.
func FilterSlashCommands(draft string, tr func(string) string) []AgentSlashCommand {
	return FilterSlashCommandsFor(draft, nil, tr)
}

// FilterSlashCommandsFor returns matching host CLI slash commands merged with
// DeskPeer shortcuts when draft starts with '/' on a single token.
func FilterSlashCommandsFor(draft string, cliCommands []AgentSlashCommand, tr func(string) string) []AgentSlashCommand {
	trimmed := strings.TrimLeft(draft, " \t")
	if !strings.HasPrefix(trimmed, "/") || strings.ContainsAny(trimmed, " \t\n\r") {
		return nil
	}
	prefix := strings.ToLower(trimmed)
	desk := BuiltinAgentSlashCommands(tr)
	out := make([]AgentSlashCommand, 0, len(cliCommands)+len(desk))
	seen := make(map[string]struct{}, len(cliCommands)+len(desk))
	addIfMatch := func(cmd AgentSlashCommand) {
		norm := strings.TrimSpace(cmd.Command)
		if norm == "" {
			return
		}
		if !strings.HasPrefix(norm, "/") {
			norm = "/" + norm
		}
		key := strings.ToLower(norm)
		if !strings.HasPrefix(key, prefix) {
			return
		}
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		cmd.Command = norm
		out = append(out, cmd)
	}
	for _, cmd := range cliCommands {
		if cmd.Scope == "" {
			cmd.Scope = "cli"
		}
		addIfMatch(cmd)
	}
	for _, cmd := range desk {
		addIfMatch(cmd)
	}
	return out
}

// ExtractAtQuery returns the active @mention search query if the draft ends with an @token.
func ExtractAtQuery(draft string) (string, bool) {
	if draft == "" {
		return "", false
	}
	idx := strings.LastIndexAny(draft, " \t\n\r")
	token := draft
	if idx >= 0 {
		token = draft[idx+1:]
	}
	if !strings.HasPrefix(token, "@") {
		return "", false
	}
	q := strings.TrimPrefix(token, "@")
	if strings.ContainsAny(q, " \t\n\r") {
		return "", false
	}
	return q, true
}

// ApplyAtCompletion replaces the trailing @query token with @filePath + trailing space.
func ApplyAtCompletion(draft, filePath string) string {
	clean := strings.TrimSpace(filePath)
	if clean == "" {
		return draft
	}
	idx := strings.LastIndexAny(draft, " \t\n\r")
	if idx < 0 {
		if strings.HasPrefix(draft, "@") {
			return "@" + clean + " "
		}
		return draft + " @" + clean + " "
	}
	return draft[:idx+1] + "@" + clean + " "
}

// FormatApprovalPolicyLabel returns a localized label for an approval policy key.
func FormatApprovalPolicyLabel(policy string, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "safe_auto":
		return tr("Safe Auto")
	case "strict":
		return tr("Strict")
	default:
		return tr("Balanced")
	}
}

// FormatTaskStatusLabel returns a localized label and tone for a background task status.
func FormatTaskStatusLabel(status string, changedFiles int, tr func(string) string) (string, ToastTone) {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running":
		return tr("Running"), ToastSuccess
	case "awaiting_approval":
		return tr("Needs Approval"), ToastWarning
	case "awaiting_input":
		return tr("Needs Input"), ToastWarning
	case "done":
		if changedFiles > 0 {
			return fmt.Sprintf(tr("Done +%d files"), changedFiles), ToastSuccess
		}
		return tr("Done"), ToastSuccess
	case "error":
		return tr("Error"), ToastDanger
	case "cancelled":
		return tr("Cancelled"), ToastNeutral
	default:
		return status, ToastNeutral
	}
}

// FormatReviewFindingsPrompt builds a prompt from selected cross-review findings.
func FormatReviewFindingsPrompt(findings []AgentReviewFindingState, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	var b strings.Builder
	count := 0
	for _, f := range findings {
		if !f.Selected {
			continue
		}
		if count == 0 {
			b.WriteString(tr("Please fix the following cross-review findings:"))
			b.WriteString("\n")
		}
		count++
		loc := f.File
		if loc != "" && f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", loc, f.Line)
		}
		if loc != "" {
			fmt.Fprintf(&b, "- [%s] %s (%s): %s\n", strings.ToUpper(f.Severity), f.Title, loc, f.Detail)
		} else {
			fmt.Fprintf(&b, "- [%s] %s: %s\n", strings.ToUpper(f.Severity), f.Title, f.Detail)
		}
		if strings.TrimSpace(f.Suggestion) != "" {
			fmt.Fprintf(&b, "  "+tr("Suggestion: %s")+"\n", strings.TrimSpace(f.Suggestion))
		}
	}
	return strings.TrimSpace(b.String())
}
