package mcpsrv

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ClientID identifies a supported external AI Agent / IDE client for one-click
// DeskPeer MCP Server + Agent Skill installation.
type ClientID string

const (
	ClientClaudeCode  ClientID = "claude"
	ClientCodex       ClientID = "codex"
	ClientAntigravity ClientID = "antigravity"
	ClientCursor      ClientID = "cursor"
	ClientGeminiCLI   ClientID = "gemini"
	ClientOpenCode    ClientID = "opencode"
)

// ClientTarget describes a client's MCP config file and official Skill path.
type ClientTarget struct {
	ID            ClientID `json:"id"`
	Name          string   `json:"name"`
	ConfigPath    string   `json:"config_path"`
	SkillPath     string   `json:"skill_path"`
	Format        string   `json:"format"` // "json_mcpServers" | "toml_codex" | "json_opencode"
	ClientPresent bool     `json:"client_present"`
	MCPInstalled  bool     `json:"mcp_installed"`
	SkillInstalled bool    `json:"skill_installed"`
}

// InstallOptions controls how DeskPeer MCP and Skill entries are generated.
type InstallOptions struct {
	HomeDir    string
	Executable string
	Args       []string
	ReadOnly   bool
	WithSkill  bool
}

// DefaultExecutableAndArgs resolves the running DeskPeer binary and the exact
// MCP server arguments ("--mcp" for DeskPeer GUI binary, "mcp" for deskpeer-agent).
func DefaultExecutableAndArgs(readOnly bool) (string, []string) {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		exe = "DeskPeer"
	} else if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
		exe = resolved
	}
	base := strings.ToLower(filepath.Base(exe))
	var args []string
	if strings.Contains(base, "deskpeer-agent") {
		args = []string{"mcp"}
	} else {
		args = []string{"--mcp"}
	}
	if readOnly {
		args = append(args, "--readonly")
	}
	return exe, args
}

func resolveInstallOptions(opts InstallOptions) InstallOptions {
	if strings.TrimSpace(opts.HomeDir) == "" {
		if h, err := os.UserHomeDir(); err == nil {
			opts.HomeDir = h
		}
	}
	if strings.TrimSpace(opts.Executable) == "" || len(opts.Args) == 0 {
		exe, args := DefaultExecutableAndArgs(opts.ReadOnly)
		if strings.TrimSpace(opts.Executable) == "" {
			opts.Executable = exe
		}
		if len(opts.Args) == 0 {
			opts.Args = args
		}
	}
	return opts
}

// AllClientTargets returns descriptors for every supported external AI client.
func AllClientTargets(opts InstallOptions) []ClientTarget {
	opts = resolveInstallOptions(opts)
	home := opts.HomeDir
	targets := []ClientTarget{
		{
			ID:         ClientClaudeCode,
			Name:       "Claude Code",
			ConfigPath: filepath.Join(home, ".claude.json"),
			SkillPath:  filepath.Join(home, ".claude", "skills", "deskpeer", "SKILL.md"),
			Format:     "json_mcpServers",
		},
		{
			ID:         ClientCodex,
			Name:       "OpenAI Codex",
			ConfigPath: filepath.Join(home, ".codex", "config.toml"),
			SkillPath:  filepath.Join(home, ".codex", "skills", "deskpeer", "SKILL.md"),
			Format:     "toml_codex",
		},
		{
			ID:         ClientAntigravity,
			Name:       "Antigravity",
			ConfigPath: filepath.Join(home, ".gemini", "antigravity", "mcp_config.json"),
			SkillPath:  filepath.Join(home, ".gemini", "config", "skills", "deskpeer", "SKILL.md"),
			Format:     "json_mcpServers",
		},
		{
			ID:         ClientCursor,
			Name:       "Cursor",
			ConfigPath: filepath.Join(home, ".cursor", "mcp.json"),
			SkillPath:  filepath.Join(home, ".cursor", "skills", "deskpeer", "SKILL.md"),
			Format:     "json_mcpServers",
		},
		{
			ID:         ClientGeminiCLI,
			Name:       "Gemini CLI",
			ConfigPath: filepath.Join(home, ".gemini", "settings.json"),
			SkillPath:  filepath.Join(home, ".gemini", "skills", "deskpeer", "SKILL.md"),
			Format:     "json_mcpServers",
		},
		{
			ID:         ClientOpenCode,
			Name:       "OpenCode",
			ConfigPath: filepath.Join(home, ".config", "opencode", "opencode.json"),
			SkillPath:  filepath.Join(home, ".config", "opencode", "skills", "deskpeer", "SKILL.md"),
			Format:     "json_opencode",
		},
	}
	for i := range targets {
		t := &targets[i]
		t.ClientPresent = detectClientPresent(home, *t)
		t.MCPInstalled = isMCPInstalled(*t)
		t.SkillInstalled = fileExists(t.SkillPath)
	}
	return targets
}

func detectClientPresent(home string, t ClientTarget) bool {
	if fileExists(t.ConfigPath) {
		return true
	}
	parent := filepath.Dir(t.ConfigPath)
	if parent != home && dirExists(parent) {
		return true
	}
	switch t.ID {
	case ClientClaudeCode:
		return dirExists(filepath.Join(home, ".claude"))
	case ClientAntigravity:
		return dirExists(filepath.Join(home, ".gemini", "antigravity"))
	}
	return false
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func isMCPInstalled(t ClientTarget) bool {
	data, err := os.ReadFile(t.ConfigPath)
	if err != nil {
		return false
	}
	switch t.Format {
	case "toml_codex":
		return codexSectionHeaderRe.Match(data)
	case "json_opencode":
		var root map[string]any
		if json.Unmarshal(data, &root) != nil {
			return false
		}
		mcpMap, _ := root["mcp"].(map[string]any)
		_, ok := mcpMap["deskpeer"]
		return ok
	default:
		var root map[string]any
		if json.Unmarshal(data, &root) != nil {
			return false
		}
		servers, _ := root["mcpServers"].(map[string]any)
		_, ok := servers["deskpeer"]
		return ok
	}
}

// InstallClient registers the DeskPeer MCP Server (and optionally official Skill)
// for a single external AI client without disturbing any other settings.
func InstallClient(id ClientID, opts InstallOptions) (ClientTarget, error) {
	opts = resolveInstallOptions(opts)
	target, ok := findClientTarget(id, opts)
	if !ok {
		return ClientTarget{}, fmt.Errorf("unknown MCP client %q", id)
	}
	if err := installMCPConfig(target, opts); err != nil {
		return target, err
	}
	if opts.WithSkill {
		if err := installSkillFile(target.SkillPath); err != nil {
			return target, err
		}
	}
	target.ClientPresent = true
	target.MCPInstalled = true
	target.SkillInstalled = fileExists(target.SkillPath)
	return target, nil
}

// UninstallClient removes only DeskPeer's MCP entry and Skill file for the client.
func UninstallClient(id ClientID, opts InstallOptions) (ClientTarget, error) {
	opts = resolveInstallOptions(opts)
	target, ok := findClientTarget(id, opts)
	if !ok {
		return ClientTarget{}, fmt.Errorf("unknown MCP client %q", id)
	}
	if err := uninstallMCPConfig(target); err != nil {
		return target, err
	}
	if opts.WithSkill {
		_ = os.Remove(target.SkillPath)
		_ = os.Remove(filepath.Dir(target.SkillPath))
	}
	target.MCPInstalled = isMCPInstalled(target)
	target.SkillInstalled = fileExists(target.SkillPath)
	return target, nil
}

// InstallSkillOnly writes DeskPeer's official SKILL.md for a specific client.
func InstallSkillOnly(id ClientID, opts InstallOptions) (string, error) {
	opts = resolveInstallOptions(opts)
	target, ok := findClientTarget(id, opts)
	if !ok {
		return "", fmt.Errorf("unknown MCP client %q", id)
	}
	if err := installSkillFile(target.SkillPath); err != nil {
		return "", err
	}
	return target.SkillPath, nil
}

// GenericMCPSnippet returns a copy-pasteable JSON snippet for any MCP-compatible client.
func GenericMCPSnippet(opts InstallOptions) string {
	opts = resolveInstallOptions(opts)
	snippet := map[string]any{
		"mcpServers": map[string]any{
			"deskpeer": map[string]any{
				"command": opts.Executable,
				"args":    opts.Args,
			},
		},
	}
	raw, _ := json.MarshalIndent(snippet, "", "  ")
	return string(raw)
}

func findClientTarget(id ClientID, opts InstallOptions) (ClientTarget, bool) {
	for _, t := range AllClientTargets(opts) {
		if t.ID == id {
			return t, true
		}
	}
	return ClientTarget{}, false
}

func installSkillFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create skill dir: %w", err)
	}
	return atomicWriteFile(path, []byte(OfficialSkillMarkdown()), 0o644)
}

func installMCPConfig(target ClientTarget, opts InstallOptions) error {
	switch target.Format {
	case "toml_codex":
		return upsertCodexTOML(target.ConfigPath, opts.Executable, opts.Args)
	case "json_opencode":
		cmd := append([]string{opts.Executable}, opts.Args...)
		entry := map[string]any{
			"type":    "local",
			"command": cmd,
			"enabled": true,
		}
		return upsertJSONSection(target.ConfigPath, "mcp", "deskpeer", entry)
	default:
		entry := map[string]any{
			"command": opts.Executable,
			"args":    opts.Args,
		}
		return upsertJSONSection(target.ConfigPath, "mcpServers", "deskpeer", entry)
	}
}

func uninstallMCPConfig(target ClientTarget) error {
	if !fileExists(target.ConfigPath) {
		return nil
	}
	switch target.Format {
	case "toml_codex":
		return removeCodexTOML(target.ConfigPath)
	case "json_opencode":
		return removeJSONSection(target.ConfigPath, "mcp", "deskpeer")
	default:
		return removeJSONSection(target.ConfigPath, "mcpServers", "deskpeer")
	}
}

func upsertJSONSection(path, containerKey, itemKey string, entry map[string]any) error {
	root := make(map[string]any)
	if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) > 0 {
		if err := json.Unmarshal(data, &root); err != nil {
			return fmt.Errorf("parse existing %s: %w", path, err)
		}
	}
	section, _ := root[containerKey].(map[string]any)
	if section == nil {
		section = make(map[string]any)
	}
	section[itemKey] = entry
	root[containerKey] = section
	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicWriteFile(path, encoded, 0o600)
}

func removeJSONSection(path, containerKey, itemKey string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	root := make(map[string]any)
	if err := json.Unmarshal(data, &root); err != nil {
		return fmt.Errorf("parse existing %s: %w", path, err)
	}
	section, _ := root[containerKey].(map[string]any)
	if section == nil {
		return nil
	}
	if _, exists := section[itemKey]; !exists {
		return nil
	}
	delete(section, itemKey)
	root[containerKey] = section
	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	return atomicWriteFile(path, encoded, 0o600)
}

var codexSectionHeaderRe = regexp.MustCompile(`(?m)^\s*\[mcp_servers\.deskpeer\]\s*$`)

func renderCodexSection(exe string, args []string) string {
	quotedArgs := make([]string, 0, len(args))
	for _, a := range args {
		quotedArgs = append(quotedArgs, strconvQuoteTOML(a))
	}
	return fmt.Sprintf("[mcp_servers.deskpeer]\ncommand = %s\nargs = [%s]\n",
		strconvQuoteTOML(exe),
		strings.Join(quotedArgs, ", "),
	)
}

func strconvQuoteTOML(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func upsertCodexTOML(path, exe string, args []string) error {
	existing := ""
	if data, err := os.ReadFile(path); err == nil {
		existing = string(data)
	}
	cleaned := stripCodexDeskPeerSection(existing)
	section := renderCodexSection(exe, args)
	var out string
	if strings.TrimSpace(cleaned) == "" {
		out = section
	} else {
		out = strings.TrimRight(cleaned, "\r\n") + "\n\n" + section
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicWriteFile(path, []byte(out), 0o600)
}

func removeCodexTOML(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	cleaned := stripCodexDeskPeerSection(string(data))
	if cleaned == string(data) {
		return nil
	}
	return atomicWriteFile(path, []byte(cleaned), 0o600)
}

func stripCodexDeskPeerSection(src string) string {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var out []string
	skipping := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if trimmed == "[mcp_servers.deskpeer]" || strings.HasPrefix(trimmed, "[mcp_servers.deskpeer.") {
				skipping = true
				continue
			}
			skipping = false
		}
		if !skipping {
			out = append(out, line)
		}
	}
	res := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if res != "" {
		res += "\n"
	}
	return res
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return os.WriteFile(path, data, perm)
	}
	return nil
}
