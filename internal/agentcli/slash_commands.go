package agentcli

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	maxDiscoveredSlashCommands = 32
	maxSlashCommandDescRunes   = 96
	maxSlashCommandFileBytes   = 8 * 1024
)

// DiscoverSlashCommands returns built-in and host-discovered CLI slash commands
// for the given agent kind (agy, claude, codex, gemini).
func DiscoverSlashCommands(kind string) []protocol.AgentSlashCommandInfo {
	return DiscoverSlashCommandsForHome(effectiveUserHomeDir(), kind)
}

// DiscoverSlashCommandsForHome is the deterministic home-directory variant of
// DiscoverSlashCommands used for testing and explicit home resolution.
func DiscoverSlashCommandsForHome(home, kind string) []protocol.AgentSlashCommandInfo {
	k := strings.ToLower(strings.TrimSpace(kind))
	base := builtinSlashCommands(k)
	seen := make(map[string]struct{}, maxDiscoveredSlashCommands)
	out := make([]protocol.AgentSlashCommandInfo, 0, maxDiscoveredSlashCommands)

	appendCmd := func(cmd, desc string) {
		if len(out) >= maxDiscoveredSlashCommands {
			return
		}
		norm := normalizeSlashCommandName(cmd)
		if norm == "" {
			return
		}
		key := strings.ToLower(norm)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, protocol.AgentSlashCommandInfo{
			Command:     norm,
			Description: truncateRunes(strings.TrimSpace(desc), maxSlashCommandDescRunes),
		})
	}

	for _, item := range base {
		appendCmd(item.Command, item.Description)
	}

	home = strings.TrimSpace(home)
	if home == "" || len(out) >= maxDiscoveredSlashCommands {
		return out
	}

	var discovered []protocol.AgentSlashCommandInfo
	_ = withConsoleUserImpersonation(func() error {
		switch k {
		case KindAgy:
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".gemini", "antigravity", "global_workflows"), "/")...)
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".gemini", "antigravity", "commands"), "/")...)
		case KindClaude:
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".claude", "commands"), "/")...)
		case KindCodex:
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".codex", "prompts"), "/prompts:")...)
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".codex", "commands"), "/")...)
		case KindGemini:
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".gemini", "commands"), "/")...)
		case KindDeepSeek:
			if dshHome := deepSeekHomeDir(home); dshHome != "" {
				discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(dshHome, "commands"), "/")...)
			}
		case KindGrok:
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".grok", "commands"), "/")...)
		case KindOpenCode:
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".config", "opencode", "commands"), "/")...)
		case KindCursor:
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".cursor", "commands"), "/")...)
		case KindQwen:
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".qwen", "commands"), "/")...)
		case KindKimi:
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".kimi", "commands"), "/")...)
		case KindKiro:
			discovered = append(discovered, scanMarkdownSlashDir(filepath.Join(home, ".kiro", "prompts"), "/")...)
		}
		return nil
	})

	sort.Slice(discovered, func(i, j int) bool {
		return strings.ToLower(discovered[i].Command) < strings.ToLower(discovered[j].Command)
	})
	for _, item := range discovered {
		appendCmd(item.Command, item.Description)
	}
	return out
}

func builtinSlashCommands(kind string) []protocol.AgentSlashCommandInfo {
	switch kind {
	case KindAgy:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/plan", Description: "Plan changes step by step before editing"},
			{Command: "/compact", Description: "Compact conversation context"},
			{Command: "/boost", Description: "Deep thinking and rigorous verification"},
			{Command: "/goal", Description: "Run a thorough long-running goal"},
			{Command: "/grill-me", Description: "Resolve design decisions interactively"},
			{Command: "/teamwork", Description: "Coordinate multiple autonomous agents"},
			{Command: "/learn", Description: "Persist a lesson for future tasks"},
			{Command: "/schedule", Description: "Create a recurring or one-shot schedule"},
			{Command: "/browser", Description: "Use the browser workflow"},
		}
	case KindClaude:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/compact", Description: "Compact conversation history"},
			{Command: "/clear", Description: "Clear current conversation"},
			{Command: "/plan", Description: "Switch into planning mode"},
			{Command: "/init", Description: "Initialize project instructions"},
			{Command: "/model", Description: "Inspect or switch model"},
			{Command: "/cost", Description: "Show session token and cost usage"},
			{Command: "/review", Description: "Review pending code changes"},
			{Command: "/help", Description: "Show Claude CLI commands"},
		}
	case KindCodex:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/compact", Description: "Summarize conversation to save context"},
			{Command: "/new", Description: "Start a new Codex conversation"},
			{Command: "/model", Description: "Choose model and reasoning effort"},
			{Command: "/init", Description: "Create AGENTS.md instructions"},
			{Command: "/approvals", Description: "Configure approval policy"},
			{Command: "/review", Description: "Review changes in the workspace"},
			{Command: "/status", Description: "Show current session status"},
		}
	case KindDeepSeek:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/help", Description: "Show DeepSeek Harness commands"},
			{Command: "/model", Description: "Inspect or switch DeepSeek model"},
			{Command: "/resume", Description: "Resume a previous harness session"},
			{Command: "/compact", Description: "Compact conversation context"},
			{Command: "/clear", Description: "Clear current conversation"},
		}
	case KindGrok:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/help", Description: "Show Grok Build commands"},
			{Command: "/model", Description: "Switch active Grok model"},
			{Command: "/plan", Description: "Toggle Plan mode before editing"},
			{Command: "/dashboard", Description: "Open Agent Dashboard for subagents"},
			{Command: "/sessions", Description: "Browse or resume local Grok sessions"},
			{Command: "/always-approve", Description: "Toggle automatic tool approval"},
			{Command: "/import-claude", Description: "Import Claude Code settings and MCPs"},
			{Command: "/minimal", Description: "Switch to minimal TUI presentation"},
			{Command: "/fullscreen", Description: "Switch to fullscreen TUI presentation"},
		}
	case KindGemini:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/compress", Description: "Compress conversation context"},
			{Command: "/clear", Description: "Clear current conversation"},
			{Command: "/memory", Description: "Manage workspace memory context"},
			{Command: "/tools", Description: "List available CLI tools"},
			{Command: "/stats", Description: "Show session statistics"},
			{Command: "/help", Description: "Show Gemini CLI commands"},
		}
	case KindOpenCode:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/compact", Description: "Compact session history"},
			{Command: "/new", Description: "Start a new OpenCode session"},
			{Command: "/models", Description: "Switch active OpenCode model"},
			{Command: "/init", Description: "Generate project AGENTS.md"},
			{Command: "/undo", Description: "Revert last agent edit"},
			{Command: "/help", Description: "Show OpenCode commands"},
		}
	case KindCursor:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/model", Description: "Switch Cursor Agent model"},
			{Command: "/compress", Description: "Compress session context"},
			{Command: "/clear", Description: "Clear current session"},
			{Command: "/help", Description: "Show Cursor Agent commands"},
		}
	case KindCopilot:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/model", Description: "Select Copilot model"},
			{Command: "/clear", Description: "Reset current session"},
			{Command: "/compact", Description: "Compact conversation history"},
			{Command: "/help", Description: "Show GitHub Copilot CLI commands"},
		}
	case KindKimi:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/clear", Description: "Reset Kimi conversation"},
			{Command: "/compact", Description: "Compact conversation context"},
			{Command: "/model", Description: "Switch Kimi model"},
			{Command: "/help", Description: "Show Kimi Code commands"},
		}
	case KindQwen:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/compress", Description: "Compress conversation context"},
			{Command: "/clear", Description: "Clear current conversation"},
			{Command: "/model", Description: "Switch Qwen model"},
			{Command: "/tools", Description: "List available CLI tools"},
			{Command: "/help", Description: "Show Qwen Code commands"},
		}
	case KindGoose:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/help", Description: "Show Goose session commands"},
			{Command: "/exit", Description: "End current Goose session"},
		}
	case KindKiro:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/clear", Description: "Clear Kiro chat history"},
			{Command: "/model", Description: "Select Kiro model"},
			{Command: "/tools", Description: "Inspect active MCP and CLI tools"},
			{Command: "/help", Description: "Show Kiro CLI commands"},
		}
	case KindAider:
		return []protocol.AgentSlashCommandInfo{
			{Command: "/diff", Description: "Show changes since last message"},
			{Command: "/undo", Description: "Undo last Aider commit"},
			{Command: "/commit", Description: "Commit edits with message"},
			{Command: "/clear", Description: "Clear chat history"},
			{Command: "/help", Description: "Show Aider commands"},
		}
	default:
		return nil
	}
}

func scanMarkdownSlashDir(dir, prefix string) []protocol.AgentSlashCommandInfo {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []protocol.AgentSlashCommandInfo
	for _, entry := range entries {
		if len(out) >= maxDiscoveredSlashCommands {
			break
		}
		name := strings.TrimSpace(entry.Name())
		if name == "" || strings.HasPrefix(name, ".") {
			continue
		}
		fullPath := filepath.Join(dir, name)
		if entry.IsDir() {
			subEntries, subErr := os.ReadDir(fullPath)
			if subErr != nil {
				continue
			}
			for _, sub := range subEntries {
				if len(out) >= maxDiscoveredSlashCommands {
					break
				}
				if sub.IsDir() {
					continue
				}
				subName := strings.TrimSpace(sub.Name())
				base, ok := stripSlashDocExt(subName)
				if !ok {
					continue
				}
				cmd := prefix + name + ":" + base
				desc := readSlashCommandDescription(filepath.Join(fullPath, subName))
				out = append(out, protocol.AgentSlashCommandInfo{Command: cmd, Description: desc})
			}
			continue
		}
		base, ok := stripSlashDocExt(name)
		if !ok {
			continue
		}
		cmd := prefix + base
		desc := readSlashCommandDescription(fullPath)
		out = append(out, protocol.AgentSlashCommandInfo{Command: cmd, Description: desc})
	}
	return out
}

func stripSlashDocExt(name string) (string, bool) {
	lower := strings.ToLower(name)
	for _, ext := range []string{".md", ".markdown", ".toml"} {
		if strings.HasSuffix(lower, ext) {
			base := strings.TrimSpace(name[:len(name)-len(ext)])
			if base != "" {
				return base, true
			}
		}
	}
	return "", false
}

func readSlashCommandDescription(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1024), maxSlashCommandFileBytes)
	inFrontmatter := false
	lineNo := 0
	for sc.Scan() && lineNo < 24 {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if lineNo == 1 && line == "---" {
			inFrontmatter = true
			continue
		}
		if inFrontmatter {
			if line == "---" {
				inFrontmatter = false
				continue
			}
			lower := strings.ToLower(line)
			if strings.HasPrefix(lower, "description:") {
				val := strings.TrimSpace(line[len("description:"):])
				val = strings.Trim(val, `"'`)
				if val != "" {
					return val
				}
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "```") {
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "description =") {
			if idx := strings.IndexByte(line, '='); idx >= 0 {
				val := strings.Trim(strings.TrimSpace(line[idx+1:]), `"'`)
				if val != "" {
					return val
				}
			}
		}
		line = strings.TrimLeft(line, "#>-* ")
		if line != "" {
			return line
		}
	}
	return ""
}

func normalizeSlashCommandName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	if len(s) < 2 || len(s) > 48 {
		return ""
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == ':' {
			continue
		}
		return ""
	}
	return s
}
