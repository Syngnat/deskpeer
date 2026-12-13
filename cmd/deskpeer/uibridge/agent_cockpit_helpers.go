package uibridge

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var fileRefRegexp = regexp.MustCompile(`(?:^|[\s(\["'\x60])([A-Za-z0-9_.\-/\\]+?\.[A-Za-z0-9]{1,8})(?::([1-9][0-9]{0,5}))?(?:$|[\s)\]"'\x60,:.;!?])`)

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

var knownFileRefExts = map[string]bool{
	"go": true, "mod": true, "sum": true,
	"kt": true, "kts": true, "java": true, "xml": true, "gradle": true,
	"swift": true, "m": true, "mm": true, "h": true, "c": true, "cc": true, "cpp": true, "hpp": true,
	"ts": true, "tsx": true, "js": true, "jsx": true, "mjs": true, "cjs": true, "vue": true, "svelte": true,
	"py": true, "rb": true, "rs": true, "php": true, "cs": true, "dart": true, "lua": true, "zig": true,
	"sh": true, "bash": true, "zsh": true, "ps1": true, "bat": true, "cmd": true, "nsh": true,
	"json": true, "jsonc": true, "yaml": true, "yml": true, "toml": true, "ini": true, "cfg": true, "conf": true, "plist": true, "strings": true,
	"md": true, "mdx": true, "txt": true, "rst": true, "csv": true, "sql": true, "graphql": true, "proto": true,
	"html": true, "htm": true, "css": true, "scss": true, "less": true, "svg": true,
	"png": true, "jpg": true, "jpeg": true, "webp": true, "gif": true, "pdf": true, "log": true, "lock": true, "env": true,
}

func looksLikeWorkspaceFilePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "http") || strings.Contains(p, "://") {
		return false
	}
	if strings.HasPrefix(p, ".") && !strings.ContainsAny(p, `/\`) {
		return false
	}
	dot := strings.LastIndexByte(p, '.')
	if dot <= 0 || dot >= len(p)-1 {
		return false
	}
	ext := p[dot+1:]
	if strings.ContainsAny(ext, `/\`) {
		return false
	}
	// Reject camelCase/PascalCase struct field identifiers like p.StageBG or ui.Box.
	if ext != strings.ToLower(ext) {
		return false
	}
	if knownFileRefExts[ext] {
		return true
	}
	return strings.ContainsAny(p, `/\`) && len(ext) <= 6
}

// ExtractFileRefs scans text for workspace-like file or file:line references.
func ExtractFileRefs(text string) []AgentFilePathRef {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	matches := fileRefRegexp.FindAllStringSubmatch(text, 16)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]AgentFilePathRef, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		p := strings.TrimSpace(m[1])
		if !looksLikeWorkspaceFilePath(p) {
			continue
		}
		line := 0
		if len(m) >= 3 && m[2] != "" {
			if n, err := strconv.Atoi(m[2]); err == nil && n > 0 {
				line = n
			}
		}
		label := p
		if line > 0 {
			label = fmt.Sprintf("%s:%d", p, line)
		}
		if _, ok := seen[label]; ok {
			continue
		}
		seen[label] = struct{}{}
		out = append(out, AgentFilePathRef{Path: p, Line: line, Label: label})
	}
	return out
}

// SummarizeToolsHeader builds a concise grouped tool summary for collapsible action streams.
func SummarizeToolsHeader(tools []AgentToolCardState, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	if len(tools) == 0 {
		return ""
	}
	running := 0
	failed := 0
	for _, tc := range tools {
		switch tc.Status {
		case "running":
			running++
		case "error":
			failed++
		}
	}
	if running > 0 {
		last := tools[len(tools)-1]
		if strings.TrimSpace(last.Summary) != "" {
			return fmt.Sprintf("%s · %s", fmt.Sprintf(tr("%d actions"), len(tools)), last.Summary)
		}
		return fmt.Sprintf(tr("Running %s (%d actions)"), last.Name, len(tools))
	}
	if failed > 0 {
		return fmt.Sprintf(tr("%d actions (%d failed)"), len(tools), failed)
	}
	return fmt.Sprintf(tr("%d actions completed"), len(tools))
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
