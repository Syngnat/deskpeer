package uibridge

import (
	"fmt"
	"strings"
)

// SummarizeToolsHeader builds a concise grouped tool summary for collapsible action streams.
func SummarizeToolsHeader(tools []AgentToolCardState, tr func(string) string) string {
	return SummarizeToolsActivity(tools, false, tr)
}

// SummarizeToolsActivity builds a structured grouped tool summary showing
// active vs completed status plus edited file and command counts so users can
// immediately see file edits and shell commands without expanding every card.
func SummarizeToolsActivity(tools []AgentToolCardState, streaming bool, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	visible := FilterVisibleAgentTools(tools)
	if len(visible) == 0 {
		return ""
	}
	running := 0
	failed := 0
	commandsRun := 0
	editActions := 0
	editedFilesSet := make(map[string]struct{})
	unlabelledEdits := 0
	var activeTool *AgentToolCardState
	activeOrdinal := 0

	for i := range visible {
		tc := visible[i]
		switch tc.Status {
		case "running":
			running++
			activeTool = &visible[i]
			activeOrdinal = i + 1
		case "error":
			failed++
		}
		switch ClassifyAgentToolKind(tc.Name) {
		case "edit":
			editActions++
			if clean := CleanAgentToolSummary(tc.Summary); clean != "" {
				added := 0
				for _, part := range strings.Split(clean, ", ") {
					p := strings.TrimSpace(part)
					if p == "" {
						continue
					}
					key := strings.ToLower(normalizeSlashPath(p))
					editedFilesSet[key] = struct{}{}
					added++
				}
				if added == 0 {
					unlabelledEdits++
				}
			} else {
				unlabelledEdits++
			}
		case "run":
			commandsRun++
		}
	}
	editedFiles := len(editedFilesSet) + unlabelledEdits

	var detailParts []string
	if editedFiles == 1 {
		detailParts = append(detailParts, tr("Edited 1 file"))
	} else if editedFiles > 1 {
		detailParts = append(detailParts, fmt.Sprintf(tr("Edited %d files"), editedFiles))
	}
	if commandsRun == 1 {
		detailParts = append(detailParts, tr("Ran 1 command"))
	} else if commandsRun > 1 {
		detailParts = append(detailParts, fmt.Sprintf(tr("Ran %d commands"), commandsRun))
	}
	breakdown := strings.Join(detailParts, " · ")

	if running > 0 || streaming {
		var parts []string
		runHeader := tr("Running")
		if running > 0 && len(visible) >= 2 && activeOrdinal > 0 {
			runHeader = fmt.Sprintf("%s (%d/%d)", tr("Running"), activeOrdinal, len(visible))
		}
		parts = append(parts, runHeader)
		if breakdown != "" {
			parts = append(parts, breakdown)
		} else {
			parts = append(parts, fmt.Sprintf(tr("%d actions"), len(visible)))
		}
		if activeTool != nil {
			clean := CleanAgentToolSummary(activeTool.Summary)
			if ClassifyAgentToolKind(activeTool.Name) == "run" {
				clean = UnwrapAgentShellCommand(clean)
			}
			if clean != "" {
				parts = append(parts, clean)
			} else if strings.TrimSpace(activeTool.Name) != "" && breakdown == "" {
				return fmt.Sprintf(tr("Running %s (%d actions)"), activeTool.Name, len(visible))
			}
		}
		return strings.Join(parts, " · ")
	}
	if failed > 0 {
		base := fmt.Sprintf(tr("%d actions (%d failed)"), len(visible), failed)
		if breakdown != "" {
			return base + " · " + breakdown
		}
		return base
	}
	if breakdown != "" {
		otherActions := len(visible) - editActions - commandsRun
		if otherActions > 0 {
			return fmt.Sprintf(tr("%d actions completed"), len(visible)) + " · " + breakdown
		}
		return breakdown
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
	summary := CleanAgentToolSummary(tc.Summary)
	lower := strings.ToLower(name)
	if lower == "contextcompaction" || lower == "context_compaction" {
		return tr("Compacted"), summary
	}
	switch ClassifyAgentToolKind(name) {
	case "read":
		if summary != "" {
			if short := ShortPathLabel(summary); short != "" {
				return tr("Analyzed"), short
			}
			return tr("Analyzed"), summary
		}
	case "edit":
		if summary != "" {
			if !strings.Contains(summary, ",") {
				if short := ShortPathLabel(summary); short != "" {
					return tr("Edited"), short
				}
			}
			return tr("Edited"), summary
		}
	case "run":
		if unwrapped := UnwrapAgentShellCommand(summary); unwrapped != "" {
			return tr("Ran"), unwrapped
		}
	case "search":
		if summary != "" {
			return tr("Searched"), summary
		}
	}
	return name, summary
}

// FormatAgentActivitySummary builds a concise AGY-style summary line combining
// optional turn duration and step count ("Worked for 25s · 12 actions completed").
func FormatAgentActivitySummary(msg AgentChatMessageState, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	toolsSummary := SummarizeToolsActivity(msg.Tools, msg.Streaming, tr)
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
