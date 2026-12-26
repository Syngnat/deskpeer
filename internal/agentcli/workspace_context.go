package agentcli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

var workspaceRuleCandidates = []string{
	"AGENTS.md",
	"CLAUDE.md",
	"GEMINI.md",
	"CONVENTIONS.md",
	"LESSONS.md",
	".cursorrules",
	".windsurfrules",
	".github/copilot-instructions.md",
	".claude/CLAUDE.md",
	".agents/AGENTS.md",
}

var tomlMCPServerRe = regexp.MustCompile(`(?m)^\s*\[mcp_servers\.([A-Za-z0-9._-]+)\]\s*$`)

// InspectWorkspaceContext returns a sanitized snapshot of workspace Git state,
// rule files, Skills, slash commands, and MCP server NAMES ONLY.
// SECURITY INVARIANT: NEVER returns MCP env vars, headers, args, tokens, or
// secret values — only top-level server identifier names.
func InspectWorkspaceContext(ctx context.Context, homeOverride, realCwd, agentKind string) protocol.AgentWorkspaceContext {
	return InspectWorkspaceContextScoped(ctx, homeOverride, realCwd, agentKind, true)
}

// InspectWorkspaceContextScoped inspects workspace context and optionally skips
// scanning the host owner's personal home directory when allowUserHome is false
// (e.g. external guests or untrusted attended sessions).
func InspectWorkspaceContextScoped(ctx context.Context, homeOverride, realCwd, agentKind string, allowUserHome bool) protocol.AgentWorkspaceContext {
	out := protocol.AgentWorkspaceContext{
		Cwd: realCwd,
	}
	if st, err := GitStatusInfo(ctx, realCwd); err == nil && st.IsGitRepo {
		out.IsGitRepo = true
		out.Branch = st.Branch
		out.HeadSHA = st.HeadSHA
		out.Dirty = st.Dirty
	}

	home := ""
	if allowUserHome {
		home = strings.TrimSpace(homeOverride)
		if home == "" {
			home = effectiveUserHomeDir()
		}
	}

	mcpSet := make(map[string]struct{})
	skillSet := make(map[string]struct{})

	_ = WithActiveConsoleUserFS(func() error {
		// 1. Workspace rule files.
		for _, rel := range workspaceRuleCandidates {
			p := filepath.Join(realCwd, filepath.FromSlash(rel))
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				out.RuleFiles = append(out.RuleFiles, protocol.AgentWorkspaceRuleFile{
					Name:    filepath.Base(rel),
					RelPath: rel,
					Size:    info.Size(),
				})
			}
		}
		// Scan .cursor/rules/*.mdc and .kiro/steering/*.md
		for _, subDir := range []string{".cursor/rules", ".kiro/steering"} {
			dir := filepath.Join(realCwd, filepath.FromSlash(subDir))
			if entries, err := os.ReadDir(dir); err == nil {
				for _, e := range entries {
					if e.IsDir() {
						continue
					}
					if info, iErr := e.Info(); iErr == nil {
						out.RuleFiles = append(out.RuleFiles, protocol.AgentWorkspaceRuleFile{
							Name:    e.Name(),
							RelPath: subDir + "/" + e.Name(),
							Size:    info.Size(),
						})
					}
				}
			}
		}

		// 2. Sanitized MCP server names ONLY (workspace + user configs).
		jsonMCPFiles := []struct {
			path string
			key  string
		}{
			{filepath.Join(realCwd, ".mcp.json"), "mcpServers"},
			{filepath.Join(realCwd, ".cursor", "mcp.json"), "mcpServers"},
			{filepath.Join(realCwd, "opencode.json"), "mcp"},
		}
		if home != "" {
			jsonMCPFiles = append(jsonMCPFiles,
				struct{ path, key string }{filepath.Join(home, ".claude.json"), "mcpServers"},
				struct{ path, key string }{filepath.Join(home, ".gemini", "antigravity", "mcp_config.json"), "mcpServers"},
				struct{ path, key string }{filepath.Join(home, ".gemini", "settings.json"), "mcpServers"},
				struct{ path, key string }{filepath.Join(home, ".cursor", "mcp.json"), "mcpServers"},
				struct{ path, key string }{filepath.Join(home, ".config", "opencode", "opencode.json"), "mcp"},
			)
		}
		for _, src := range jsonMCPFiles {
			for _, name := range extractJSONMapKeysOnly(src.path, src.key) {
				mcpSet[name] = struct{}{}
			}
		}
		if home != "" {
			if data, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml")); err == nil {
				for _, m := range tomlMCPServerRe.FindAllStringSubmatch(string(data), -1) {
					if len(m) == 2 && strings.TrimSpace(m[1]) != "" {
						mcpSet[strings.TrimSpace(m[1])] = struct{}{}
					}
				}
			}
		}

		// 3. Skills discovered in workspace & user skill roots.
		skillDirs := []string{
			filepath.Join(realCwd, ".agents", "skills"),
			filepath.Join(realCwd, ".claude", "skills"),
			filepath.Join(realCwd, "skills"),
		}
		if home != "" {
			skillDirs = append(skillDirs,
				filepath.Join(home, ".claude", "skills"),
				filepath.Join(home, ".codex", "skills"),
				filepath.Join(home, ".gemini", "config", "skills"),
				filepath.Join(home, ".cursor", "skills"),
			)
		}
		for _, d := range skillDirs {
			entries, err := os.ReadDir(d)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				if _, sErr := os.Stat(filepath.Join(d, e.Name(), "SKILL.md")); sErr == nil {
					skillSet[e.Name()] = struct{}{}
				}
			}
		}
		return nil
	})

	for name := range mcpSet {
		out.MCPServerNames = append(out.MCPServerNames, name)
	}
	sort.Strings(out.MCPServerNames)
	for sk := range skillSet {
		out.Skills = append(out.Skills, sk)
	}
	sort.Strings(out.Skills)

	if allowUserHome && strings.TrimSpace(agentKind) != "" {
		out.SlashCommands = DiscoverSlashCommandsForHome(home, agentKind)
	}
	return out
}

// extractJSONMapKeysOnly parses ONLY the top-level key names of root[containerKey]
// and intentionally discards every value (env, args, headers, tokens).
func extractJSONMapKeysOnly(path, containerKey string) []string {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 || len(data) > 2<<20 {
		return nil
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil
	}
	rawSec, ok := root[containerKey]
	if !ok {
		return nil
	}
	var sec map[string]json.RawMessage
	if err := json.Unmarshal(rawSec, &sec); err != nil {
		return nil
	}
	keys := make([]string, 0, len(sec))
	for k := range sec {
		if trimmed := strings.TrimSpace(k); trimmed != "" {
			keys = append(keys, trimmed)
		}
	}
	return keys
}
