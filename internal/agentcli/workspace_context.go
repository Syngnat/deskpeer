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

var tomlMCPServerHeaderRe = regexp.MustCompile(`(?m)^\s*\[mcp_servers\.([^\]]+)\]\s*$`)

func parseTOMLMCPServerHeaderName(rest string) string {
	s := strings.TrimSpace(rest)
	if s == "" {
		return ""
	}
	if s[0] == '"' || s[0] == '\'' {
		q := s[0]
		end := 1
		for end < len(s) {
			if s[end] == '\\' && q == '"' && end+1 < len(s) {
				end += 2
				continue
			}
			if s[end] == q {
				return strings.TrimSpace(s[1:end])
			}
			end++
		}
		return ""
	}
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		s = s[:dot]
	}
	s = strings.TrimSpace(s)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return ""
		}
	}
	return s
}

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
		// 1. Workspace rule files (strictly non-symlink / non-reparse inside realCwd).
		for _, rel := range workspaceRuleCandidates {
			if _, info, ok := verifySafeWorkspaceRegularFile(realCwd, rel); ok {
				out.RuleFiles = append(out.RuleFiles, protocol.AgentWorkspaceRuleFile{
					Name:    filepath.Base(rel),
					RelPath: rel,
					Size:    info.Size(),
				})
			}
		}
		// Scan .cursor/rules/*.mdc and .kiro/steering/*.md without following symlinks.
		for _, subParts := range [][]string{{".cursor", "rules"}, {".kiro", "steering"}} {
			dir, ok := verifySafeWorkspaceDirChain(realCwd, subParts...)
			if !ok {
				continue
			}
			subDir := strings.Join(subParts, "/")
			if entries, err := os.ReadDir(dir); err == nil {
				for _, e := range entries {
					if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
						continue
					}
					if info, ok := lstatRegularNoReparse(filepath.Join(dir, e.Name())); ok {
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
		wsMCPFiles := []struct {
			rel string
			key string
		}{
			{".mcp.json", "mcpServers"},
			{".cursor/mcp.json", "mcpServers"},
			{"opencode.json", "mcp"},
		}
		for _, src := range wsMCPFiles {
			if safePath, _, ok := verifySafeWorkspaceRegularFile(realCwd, src.rel); ok {
				for _, name := range extractJSONMapKeysOnly(safePath, src.key) {
					mcpSet[name] = struct{}{}
				}
			}
		}
		if home != "" {
			homeMCPFiles := []struct {
				path string
				key  string
			}{
				{filepath.Join(home, ".claude.json"), "mcpServers"},
				{filepath.Join(home, ".gemini", "antigravity", "mcp_config.json"), "mcpServers"},
				{filepath.Join(home, ".gemini", "settings.json"), "mcpServers"},
				{filepath.Join(home, ".cursor", "mcp.json"), "mcpServers"},
				{filepath.Join(home, ".config", "opencode", "opencode.json"), "mcp"},
			}
			for _, src := range homeMCPFiles {
				for _, name := range extractJSONMapKeysOnly(src.path, src.key) {
					mcpSet[name] = struct{}{}
				}
			}
			if data, err := readSafeRegularFileBounded(filepath.Join(home, ".codex", "config.toml"), 2<<20); err == nil {
				for _, m := range tomlMCPServerHeaderRe.FindAllStringSubmatch(string(data), -1) {
					if len(m) == 2 {
						if name := parseTOMLMCPServerHeaderName(m[1]); name != "" {
							mcpSet[name] = struct{}{}
						}
					}
				}
			}
		}

		// 3. Skills discovered in workspace & user skill roots (no symlink escape).
		var skillDirs []string
		for _, wsSkillSegs := range [][]string{{".agents", "skills"}, {".claude", "skills"}, {"skills"}} {
			if d, ok := verifySafeWorkspaceDirChain(realCwd, wsSkillSegs...); ok {
				skillDirs = append(skillDirs, d)
			}
		}
		if home != "" {
			for _, homeSkillSegs := range [][]string{
				{".claude", "skills"},
				{".codex", "skills"},
				{".gemini", "config", "skills"},
				{".cursor", "skills"},
			} {
				if d, ok := verifySafeDirChainUnderHome(home, homeSkillSegs...); ok {
					skillDirs = append(skillDirs, d)
				}
			}
		}
		for _, d := range skillDirs {
			entries, err := os.ReadDir(d)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() || e.Type()&os.ModeSymlink != 0 || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				subDir, ok := verifySafeWorkspaceDirChain(d, e.Name())
				if !ok {
					continue
				}
				if _, ok := lstatRegularNoReparse(filepath.Join(subDir, "SKILL.md")); ok {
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
	data, err := readSafeRegularFileBounded(path, 2<<20)
	if err != nil || len(data) == 0 {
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
