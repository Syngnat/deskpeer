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

// SummarizeToolsHeader builds a concise grouped tool summary for collapsible action streams.
func SummarizeToolsHeader(tools []AgentToolCardState, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	visible := FilterVisibleAgentTools(tools)
	if len(visible) == 0 {
		return ""
	}
	running := 0
	failed := 0
	for _, tc := range visible {
		switch tc.Status {
		case "running":
			running++
		case "error":
			failed++
		}
	}
	if running > 0 {
		last := visible[len(visible)-1]
		for i := len(visible) - 1; i >= 0; i-- {
			if visible[i].Status == "running" {
				last = visible[i]
				break
			}
		}
		if clean := UnwrapAgentShellCommand(CleanAgentToolSummary(last.Summary)); clean != "" {
			return fmt.Sprintf("%s · %s", fmt.Sprintf(tr("%d actions"), len(visible)), clean)
		}
		return fmt.Sprintf(tr("Running %s (%d actions)"), last.Name, len(visible))
	}
	if failed > 0 {
		return fmt.Sprintf(tr("%d actions (%d failed)"), len(visible), failed)
	}
	return fmt.Sprintf(tr("%d actions completed"), len(visible))
}

// SplitThinkingParagraphs splits raw model thinking text into trimmed paragraphs
// for airy AGY-style indented prose rendering.
func SplitThinkingParagraphs(raw string) []string {
	norm := strings.ReplaceAll(strings.TrimSpace(raw), "\r\n", "\n")
	if norm == "" {
		return nil
	}
	parts := strings.Split(norm, "\n\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return []string{norm}
	}
	return out
}

// FormatAgentToolActivityHeader formats a quiet AGY-style step line ("Analyzed models.go",
// "Ran git status", etc.) while keeping the original tool name readable when unknown.
func FormatAgentToolActivityHeader(tc AgentToolCardState, tr func(string) string) (string, string) {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	name := strings.TrimSpace(tc.Name)
	lower := strings.ToLower(name)
	summary := CleanAgentToolSummary(tc.Summary)
	switch lower {
	case "read", "read_file", "view_file", "view_file_outline", "view_code_item", "open_file", "imageview":
		if summary != "" {
			if short := ShortPathLabel(summary); short != "" {
				return tr("Analyzed"), short
			}
			return tr("Analyzed"), summary
		}
	case "edit", "edit_file", "write", "write_file", "replace_file_content", "multi_replace_file_content",
		"multiedit", "notebookedit", "file_change", "filechange", "apply_patch", "str_replace_editor":
		if summary != "" {
			if !strings.Contains(summary, ",") {
				if short := ShortPathLabel(summary); short != "" {
					return tr("Edited"), short
				}
			}
			return tr("Edited"), summary
		}
	case "bash", "shell", "run_command", "exec", "execute",
		"command_execution", "commandexecution", "exec_command", "shell_command", "local_shell":
		if unwrapped := UnwrapAgentShellCommand(summary); unwrapped != "" {
			return tr("Ran"), unwrapped
		}
	case "grep", "grep_search", "search", "find_by_name", "glob", "list_dir",
		"ls", "list_files", "listfiles", "web_search", "websearch", "webfetch", "fetch":
		if summary != "" {
			return tr("Searched"), summary
		}
	case "contextcompaction", "context_compaction":
		return tr("Compacted"), summary
	}
	return name, summary
}

// FormatAgentActivitySummary builds a concise AGY-style summary line combining
// optional turn duration and step count ("Worked for 25s · 12 actions completed").
func FormatAgentActivitySummary(msg AgentChatMessageState, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	toolsSummary := SummarizeToolsHeader(msg.Tools, tr)
	if !msg.Streaming && msg.DurationMs >= 1000 {
		secs := int((msg.DurationMs + 500) / 1000)
		dur := fmt.Sprintf(tr("Worked for %ds"), secs)
		if toolsSummary != "" {
			return dur + " · " + toolsSummary
		}
		return dur
	}
	return toolsSummary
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
			fmt.Fprintf(&b, "  Suggestion: %s\n", strings.TrimSpace(f.Suggestion))
		}
	}
	return strings.TrimSpace(b.String())
}
