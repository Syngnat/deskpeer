package agentcli

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// UnwrapShellCommand strips outer Windows/Unix shell wrapper invocations
// (such as `"C:\Program Files\PowerShell\7\pwsh.exe" -Command 'git status'` or
// `/bin/zsh -lc 'go test ./...'`) so users see the actual command being run.
func UnwrapShellCommand(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	exe, rest, ok := splitLeadingShellToken(s)
	if !ok {
		return s
	}
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(exe, `\`, "/")))
	if base == "env" {
		nextExe, nextRest, ok2 := splitLeadingShellToken(rest)
		if !ok2 {
			return s
		}
		base = strings.ToLower(filepath.Base(strings.ReplaceAll(nextExe, `\`, "/")))
		rest = nextRest
	}

	switch base {
	case "pwsh", "pwsh.exe", "powershell", "powershell.exe":
		if inner, matched := extractPowerShellCommandArg(rest); matched {
			return inner
		}
	case "cmd", "cmd.exe":
		if inner, matched := extractCmdCommandArg(rest); matched {
			return inner
		}
	case "sh", "bash", "zsh", "fish", "dash", "ksh", "ash":
		if inner, matched := extractPosixShellCommandArg(rest); matched {
			return inner
		}
	}
	return s
}

func splitLeadingShellToken(s string) (token, rest string, ok bool) {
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

func trimMatchingOuterQuotes(s string) string {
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

func extractPowerShellCommandArg(rest string) (string, bool) {
	cur := rest
	for cur != "" {
		tok, next, ok := splitLeadingShellToken(cur)
		if !ok {
			return "", false
		}
		lower := strings.ToLower(tok)
		switch lower {
		case "-command", "-c":
			inner := trimMatchingOuterQuotes(next)
			if inner != "" && inner != "-" {
				return inner, true
			}
			return "", false
		case "-nologo", "-noprofile", "-noninteractive", "-sta", "-mta", "-nop", "-nol", "-noni":
			cur = next
		case "-executionpolicy", "-ep", "-windowstyle", "-w", "-inputformat", "-outputformat", "-workingdirectory":
			_, next2, ok2 := splitLeadingShellToken(next)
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

func extractCmdCommandArg(rest string) (string, bool) {
	cur := rest
	for cur != "" {
		tok, next, ok := splitLeadingShellToken(cur)
		if !ok {
			return "", false
		}
		lower := strings.ToLower(tok)
		switch lower {
		case "/c", "/k":
			inner := trimMatchingOuterQuotes(next)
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

func extractPosixShellCommandArg(rest string) (string, bool) {
	cur := rest
	for cur != "" {
		tok, next, ok := splitLeadingShellToken(cur)
		if !ok {
			return "", false
		}
		switch tok {
		case "-c", "-lc", "-cl", "-ic", "-ci", "-ec", "-ce", "-lce", "-elc":
			inner := trimMatchingOuterQuotes(next)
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

func formatCodexCommandSummary(item map[string]any) string {
	if actions := getSlice(item, "commandActions"); len(actions) > 0 {
		parts := make([]string, 0, len(actions))
		seen := make(map[string]struct{}, len(actions))
		for _, raw := range actions {
			am, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			var piece string
			switch strings.ToLower(strings.TrimSpace(getString(am, "type"))) {
			case "read":
				piece = firstNonEmptyStr(getString(am, "path"), getString(am, "name"), UnwrapShellCommand(getString(am, "command")))
			case "listfiles", "list_files":
				piece = firstNonEmptyStr(getString(am, "path"), UnwrapShellCommand(getString(am, "command")))
			case "search":
				q := strings.TrimSpace(getString(am, "query"))
				p := strings.TrimSpace(getString(am, "path"))
				switch {
				case q != "" && p != "":
					piece = q + " (" + p + ")"
				case q != "":
					piece = q
				case p != "":
					piece = p
				default:
					piece = UnwrapShellCommand(getString(am, "command"))
				}
			default:
				piece = UnwrapShellCommand(getString(am, "command"))
			}
			piece = strings.TrimSpace(piece)
			if piece == "" {
				continue
			}
			if _, dup := seen[piece]; dup {
				continue
			}
			seen[piece] = struct{}{}
			parts = append(parts, piece)
		}
		if len(parts) > 0 {
			return clampToolSummary(strings.Join(parts, " && "))
		}
	}
	rawCmd := getString(item, "command")
	if rawCmd == "" {
		return ""
	}
	return clampToolSummary(UnwrapShellCommand(rawCmd))
}

func formatCodexFileChangeSummary(changes any) string {
	switch v := changes.(type) {
	case []any:
		paths := make([]string, 0, len(v))
		seen := make(map[string]struct{}, len(v))
		for _, elem := range v {
			m, ok := elem.(map[string]any)
			if !ok {
				continue
			}
			p := strings.TrimSpace(getString(m, "path", "file_path", "file"))
			if p == "" {
				continue
			}
			if _, dup := seen[p]; dup {
				continue
			}
			seen[p] = struct{}{}
			paths = append(paths, p)
		}
		return formatShortPathList(paths)
	case map[string]any:
		paths := make([]string, 0, len(v))
		for k := range v {
			if trimmed := strings.TrimSpace(k); trimmed != "" {
				paths = append(paths, trimmed)
			}
		}
		sort.Strings(paths)
		return formatShortPathList(paths)
	}
	return summarizeAny(changes)
}

func formatShortPathList(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	const maxShown = 3
	if len(paths) <= maxShown {
		return clampToolSummary(strings.Join(paths, ", "))
	}
	return clampToolSummary(fmt.Sprintf("%s (+%d)", strings.Join(paths[:maxShown], ", "), len(paths)-maxShown))
}

func formatCodexToolNameAndSummary(item map[string]any, itemType string) (toolName, summary string) {
	normType := strings.ToLower(strings.TrimSpace(itemType))
	switch normType {
	case "commandexecution", "command_execution":
		toolName = itemType
		if actions := getSlice(item, "commandActions"); len(actions) == 1 {
			if am, ok := actions[0].(map[string]any); ok {
				switch strings.ToLower(strings.TrimSpace(getString(am, "type"))) {
				case "read":
					toolName = "read_file"
				case "listfiles", "list_files":
					toolName = "list_dir"
				case "search":
					toolName = "search"
				}
			}
		}
		summary = formatCodexCommandSummary(item)
		return toolName, summary

	case "filechange", "file_change":
		toolName = itemType
		summary = formatCodexFileChangeSummary(item["changes"])
		if summary == "" {
			summary = strings.TrimSpace(getString(item, "path", "summary"))
		}
		return toolName, clampToolSummary(summary)

	case "mcptoolcall", "mcp_tool_call":
		server := strings.TrimSpace(getString(item, "server"))
		tool := strings.TrimSpace(getString(item, "tool", "name"))
		switch {
		case server != "" && tool != "":
			toolName = server + "/" + tool
		case tool != "":
			toolName = tool
		default:
			toolName = itemType
		}
		summary = summarizeAny(item["arguments"])
		return toolName, summary

	case "websearch", "web_search":
		toolName = itemType
		summary = strings.TrimSpace(getString(item, "query"))
		if summary == "" {
			if act := getMap(item, "action"); act != nil {
				summary = firstNonEmptyStr(getString(act, "query"), getString(act, "url"), getString(act, "pattern"))
			}
		}
		return toolName, clampToolSummary(summary)

	case "collabagenttoolcall":
		toolName = firstNonEmptyStr(getString(item, "tool"), itemType)
		summary = firstNonEmptyStr(getString(item, "prompt"), strings.Join(getStringSlice(item, "receiverThreadIds"), ", "))
		return toolName, clampToolSummary(summary)

	case "imageview":
		return "view_file", clampToolSummary(strings.TrimSpace(getString(item, "path")))

	case "contextcompaction":
		return itemType, "Compact conversation context"
	}

	toolName = getString(item, "tool", "name")
	if toolName == "" {
		toolName = itemType
	}
	summary = getString(item, "command", "query", "summary")
	if summary != "" {
		summary = UnwrapShellCommand(summary)
	}
	if summary == "" {
		summary = summarizeAny(firstNonNil(item["arguments"], item["changes"]))
	}
	return toolName, clampToolSummary(summary)
}

func formatCodexPlanStatus(params map[string]any) string {
	plan := getSlice(params, "plan")
	total := len(plan)
	inProgressIdx := -1
	inProgressStep := ""
	completed := 0
	for i, raw := range plan {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		st := strings.ToLower(strings.TrimSpace(getString(m, "status")))
		switch st {
		case "completed":
			completed++
		case "inprogress", "in_progress":
			if inProgressIdx < 0 {
				inProgressIdx = i
				inProgressStep = strings.TrimSpace(getString(m, "step"))
			}
		}
	}
	if inProgressStep != "" {
		return clampToolSummary(fmt.Sprintf("Step %d/%d: %s", inProgressIdx+1, total, inProgressStep))
	}
	if expl := strings.TrimSpace(getString(params, "explanation")); expl != "" {
		return clampToolSummary(expl)
	}
	if total > 0 {
		return fmt.Sprintf("Plan progress: %d/%d", completed, total)
	}
	return ""
}

func clampToolSummary(s string) string {
	trimmed := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " "))
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	if len(runes) > maxToolSummaryRunes {
		return string(runes[:maxToolSummaryRunes-1]) + "…"
	}
	return trimmed
}

