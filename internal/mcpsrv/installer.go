package mcpsrv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// ClientID identifies a supported external AI Agent / IDE client for one-click
// DeskPeer MCP Server + Agent Skill installation.
type ClientID string

const (
	ClientClaudeCode    ClientID = "claude"
	ClientCodex         ClientID = "codex"
	ClientAntigravity   ClientID = "antigravity"
	ClientCursor        ClientID = "cursor"
	ClientGeminiCLI     ClientID = "gemini"
	ClientOpenCode      ClientID = "opencode"
	ClientClaudeDesktop ClientID = "claude-desktop"
	ClientWindsurf      ClientID = "windsurf"
	ClientVSCode        ClientID = "vscode"
	ClientCline         ClientID = "cline"
	ClientRooCode       ClientID = "roocode"
	ClientKiro          ClientID = "kiro"
	ClientZed           ClientID = "zed"
)

const (
	FormatJSONMCPServers     = "json_mcpServers"
	FormatTOMLCodex          = "toml_codex"
	FormatJSONOpenCode       = "json_opencode"
	FormatJSONVSCodeServers  = "json_vscode_servers"
	FormatJSONZedContextSrvs = "json_zed_context_servers"
)

// ClientTarget describes a client's MCP config file and official Skill path.
type ClientTarget struct {
	ID             ClientID `json:"id"`
	Name           string   `json:"name"`
	ConfigPath     string   `json:"config_path"`
	SkillPath      string   `json:"skill_path"`
	Format         string   `json:"format"` // "json_mcpServers" | "toml_codex" | "json_opencode" | "json_vscode_servers" | "json_zed_context_servers"
	ClientPresent  bool     `json:"client_present"`
	MCPInstalled   bool     `json:"mcp_installed"`
	SkillInstalled bool     `json:"skill_installed"`
}

// InstallOptions controls how DeskPeer MCP and Skill entries are generated.
type InstallOptions struct {
	HomeDir      string
	AppDataDir   string
	GOOS         string
	Executable   string
	Args         []string
	ReadOnly     bool
	WithSkill    bool
	DetectedCLIs map[ClientID]bool
}

// ExecutableAndArgsForPath returns the normalized executable path and matching
// MCP server arguments ("--mcp" for DeskPeer GUI binary, "mcp" for deskpeer-agent).
func ExecutableAndArgsForPath(exe string, readOnly bool) (string, []string) {
	if strings.TrimSpace(exe) == "" {
		exe = "DeskPeer"
	}
	args := []string{expectedMCPEntrypointArg(exe)}
	if readOnly {
		args = append(args, "--readonly")
	}
	return exe, args
}

func expectedMCPEntrypointArg(exe string) string {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(exe)))
	if strings.Contains(base, "deskpeer-agent") {
		return "mcp"
	}
	return "--mcp"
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
	return ExecutableAndArgsForPath(exe, readOnly)
}

func resolveInstallOptions(opts InstallOptions) InstallOptions {
	explicitHome := strings.TrimSpace(opts.HomeDir) != ""
	if !explicitHome {
		if h, err := os.UserHomeDir(); err == nil {
			opts.HomeDir = h
		}
	}
	goos := strings.ToLower(strings.TrimSpace(opts.GOOS))
	if goos == "" {
		goos = runtime.GOOS
	}
	opts.GOOS = goos

	if strings.TrimSpace(opts.AppDataDir) == "" {
		switch goos {
		case "windows":
			if !explicitHome {
				if envAppData := strings.TrimSpace(os.Getenv("APPDATA")); envAppData != "" {
					opts.AppDataDir = envAppData
				}
			}
			if strings.TrimSpace(opts.AppDataDir) == "" && strings.TrimSpace(opts.HomeDir) != "" {
				opts.AppDataDir = filepath.Join(opts.HomeDir, "AppData", "Roaming")
			}
		case "darwin":
			if strings.TrimSpace(opts.HomeDir) != "" {
				opts.AppDataDir = filepath.Join(opts.HomeDir, "Library", "Application Support")
			}
		default:
			if !explicitHome {
				if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
					opts.AppDataDir = xdg
				}
			}
			if strings.TrimSpace(opts.AppDataDir) == "" && strings.TrimSpace(opts.HomeDir) != "" {
				opts.AppDataDir = filepath.Join(opts.HomeDir, ".config")
			}
		}
	}

	if strings.TrimSpace(opts.Executable) == "" {
		exe, args := DefaultExecutableAndArgs(opts.ReadOnly)
		opts.Executable = exe
		if len(opts.Args) == 0 {
			opts.Args = args
		}
	} else if len(opts.Args) == 0 {
		_, opts.Args = ExecutableAndArgsForPath(opts.Executable, opts.ReadOnly)
	}
	return opts
}

// AllClientTargets returns descriptors for every supported external AI client.
func AllClientTargets(opts InstallOptions) []ClientTarget {
	opts = resolveInstallOptions(opts)
	home := opts.HomeDir
	userCfgDir := opts.AppDataDir
	vscodeUserDir := filepath.Join(userCfgDir, "Code", "User")

	var zedConfigPath string
	switch opts.GOOS {
	case "windows":
		zedConfigPath = filepath.Join(userCfgDir, "Zed", "settings.json")
	case "darwin":
		zedConfigPath = filepath.Join(home, ".config", "zed", "settings.json")
	default:
		zedConfigPath = filepath.Join(userCfgDir, "zed", "settings.json")
	}

	targets := []ClientTarget{
		{
			ID:         ClientClaudeCode,
			Name:       "Claude Code",
			ConfigPath: filepath.Join(home, ".claude.json"),
			SkillPath:  filepath.Join(home, ".claude", "skills", "deskpeer", "SKILL.md"),
			Format:     FormatJSONMCPServers,
		},
		{
			ID:         ClientCodex,
			Name:       "OpenAI Codex",
			ConfigPath: filepath.Join(home, ".codex", "config.toml"),
			SkillPath:  filepath.Join(home, ".codex", "skills", "deskpeer", "SKILL.md"),
			Format:     FormatTOMLCodex,
		},
		{
			ID:         ClientAntigravity,
			Name:       "Antigravity",
			ConfigPath: filepath.Join(home, ".gemini", "antigravity", "mcp_config.json"),
			SkillPath:  filepath.Join(home, ".gemini", "config", "skills", "deskpeer", "SKILL.md"),
			Format:     FormatJSONMCPServers,
		},
		{
			ID:         ClientCursor,
			Name:       "Cursor",
			ConfigPath: filepath.Join(home, ".cursor", "mcp.json"),
			SkillPath:  filepath.Join(home, ".cursor", "skills", "deskpeer", "SKILL.md"),
			Format:     FormatJSONMCPServers,
		},
		{
			ID:         ClientGeminiCLI,
			Name:       "Gemini CLI",
			ConfigPath: filepath.Join(home, ".gemini", "settings.json"),
			SkillPath:  filepath.Join(home, ".gemini", "skills", "deskpeer", "SKILL.md"),
			Format:     FormatJSONMCPServers,
		},
		{
			ID:         ClientOpenCode,
			Name:       "OpenCode",
			ConfigPath: filepath.Join(home, ".config", "opencode", "opencode.json"),
			SkillPath:  filepath.Join(home, ".config", "opencode", "skills", "deskpeer", "SKILL.md"),
			Format:     FormatJSONOpenCode,
		},
		{
			ID:         ClientClaudeDesktop,
			Name:       "Claude Desktop",
			ConfigPath: filepath.Join(userCfgDir, "Claude", "claude_desktop_config.json"),
			Format:     FormatJSONMCPServers,
		},
		{
			ID:         ClientWindsurf,
			Name:       "Windsurf",
			ConfigPath: filepath.Join(home, ".codeium", "windsurf", "mcp_config.json"),
			SkillPath:  filepath.Join(home, ".codeium", "windsurf", "skills", "deskpeer", "SKILL.md"),
			Format:     FormatJSONMCPServers,
		},
		{
			ID:         ClientVSCode,
			Name:       "VS Code (Copilot MCP)",
			ConfigPath: filepath.Join(vscodeUserDir, "mcp.json"),
			Format:     FormatJSONVSCodeServers,
		},
		{
			ID:         ClientCline,
			Name:       "Cline",
			ConfigPath: filepath.Join(vscodeUserDir, "globalStorage", "saoudrizwan.claude-dev", "settings", "cline_mcp_settings.json"),
			Format:     FormatJSONMCPServers,
		},
		{
			ID:         ClientRooCode,
			Name:       "Roo Code",
			ConfigPath: filepath.Join(vscodeUserDir, "globalStorage", "rooveterinaryinc.roo-cline", "settings", "mcp_settings.json"),
			Format:     FormatJSONMCPServers,
		},
		{
			ID:         ClientKiro,
			Name:       "Kiro",
			ConfigPath: filepath.Join(home, ".kiro", "settings", "mcp.json"),
			SkillPath:  filepath.Join(home, ".kiro", "skills", "deskpeer", "SKILL.md"),
			Format:     FormatJSONMCPServers,
		},
		{
			ID:         ClientZed,
			Name:       "Zed",
			ConfigPath: zedConfigPath,
			Format:     FormatJSONZedContextSrvs,
		},
	}
	for i := range targets {
		t := &targets[i]
		t.ClientPresent = detectClientPresent(home, userCfgDir, *t, opts.DetectedCLIs)
		t.MCPInstalled = isMCPInstalled(*t)
		t.SkillInstalled = t.SkillPath != "" && fileExists(t.SkillPath)
	}
	return targets
}

func detectClientPresent(home, userCfgDir string, t ClientTarget, detectedCLIs map[ClientID]bool) bool {
	if detectedCLIs != nil && detectedCLIs[t.ID] {
		return true
	}
	if fileExists(t.ConfigPath) {
		return true
	}
	// Gemini CLI shares ~/.gemini with Antigravity (~/.gemini/antigravity,
	// ~/.gemini/config, etc.), so the parent ~/.gemini directory alone must not
	// mark Gemini CLI as installed.
	if t.ID == ClientGeminiCLI {
		geminiDir := filepath.Join(home, ".gemini")
		for _, marker := range []string{"oauth_creds.json", "google_accounts.json", "GEMINI.md", "installation_id"} {
			if fileExists(filepath.Join(geminiDir, marker)) {
				return true
			}
		}
		return false
	}
	parent := filepath.Dir(t.ConfigPath)
	if parent != home && parent != userCfgDir && dirExists(parent) {
		return true
	}
	switch t.ID {
	case ClientClaudeCode:
		return dirExists(filepath.Join(home, ".claude"))
	case ClientAntigravity:
		return dirExists(filepath.Join(home, ".gemini", "antigravity"))
	case ClientKiro:
		return dirExists(filepath.Join(home, ".kiro"))
	case ClientCline, ClientRooCode:
		extDir := filepath.Dir(parent)
		return extDir != home && extDir != userCfgDir && dirExists(extDir)
	}
	return false
}

func fileExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func dirExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func jsonContainerKeyForFormat(format string) string {
	switch format {
	case FormatJSONOpenCode:
		return "mcp"
	case FormatJSONVSCodeServers:
		return "servers"
	case FormatJSONZedContextSrvs:
		return "context_servers"
	default:
		return "mcpServers"
	}
}

func isMCPInstalled(t ClientTarget) bool {
	data, err := os.ReadFile(t.ConfigPath)
	if err != nil {
		return false
	}
	if t.Format == FormatTOMLCodex {
		return codexSectionHeaderRe.Match(data)
	}
	root, err := parseJSONObject(data, true)
	if err != nil {
		return false
	}
	section, _ := root[jsonContainerKeyForFormat(t.Format)].(map[string]any)
	_, ok := section["deskpeer"]
	return ok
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
	if opts.WithSkill && strings.TrimSpace(target.SkillPath) != "" {
		if err := installSkillFile(target.SkillPath); err != nil {
			return target, err
		}
	}
	target.ClientPresent = true
	target.MCPInstalled = true
	target.SkillInstalled = target.SkillPath != "" && fileExists(target.SkillPath)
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
	if opts.WithSkill && strings.TrimSpace(target.SkillPath) != "" {
		_ = os.Remove(target.SkillPath)
		_ = os.Remove(filepath.Dir(target.SkillPath))
	}
	target.MCPInstalled = isMCPInstalled(target)
	target.SkillInstalled = target.SkillPath != "" && fileExists(target.SkillPath)
	return target, nil
}

// InstallSkillOnly writes DeskPeer's official SKILL.md for a specific client.
func InstallSkillOnly(id ClientID, opts InstallOptions) (string, error) {
	opts = resolveInstallOptions(opts)
	target, ok := findClientTarget(id, opts)
	if !ok {
		return "", fmt.Errorf("unknown MCP client %q", id)
	}
	if strings.TrimSpace(target.SkillPath) == "" {
		return "", fmt.Errorf("MCP client %q does not support SKILL.md installation", id)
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
	if strings.TrimSpace(path) == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create skill dir: %w", err)
	}
	return atomicWriteFile(path, []byte(OfficialSkillMarkdown()), 0o644)
}

func installMCPConfig(target ClientTarget, opts InstallOptions) error {
	switch target.Format {
	case FormatTOMLCodex:
		return upsertCodexTOML(target.ConfigPath, opts.Executable, opts.Args)
	case FormatJSONOpenCode:
		cmd := append([]string{opts.Executable}, opts.Args...)
		entry := map[string]any{
			"type":    "local",
			"command": cmd,
			"enabled": true,
		}
		return upsertJSONSection(target.ConfigPath, "mcp", "deskpeer", entry)
	case FormatJSONVSCodeServers:
		entry := map[string]any{
			"type":    "stdio",
			"command": opts.Executable,
			"args":    opts.Args,
		}
		return upsertJSONSection(target.ConfigPath, "servers", "deskpeer", entry)
	case FormatJSONZedContextSrvs:
		entry := map[string]any{
			"command": map[string]any{
				"path": opts.Executable,
				"args": opts.Args,
			},
		}
		return upsertJSONSection(target.ConfigPath, "context_servers", "deskpeer", entry)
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
	if target.Format == FormatTOMLCodex {
		return removeCodexTOML(target.ConfigPath)
	}
	return removeJSONSection(target.ConfigPath, jsonContainerKeyForFormat(target.Format), "deskpeer")
}

func upsertJSONSection(path, containerKey, itemKey string, entry map[string]any) error {
	root := make(map[string]any)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		parsed, pErr := parseJSONObject(data, true)
		if pErr != nil {
			return fmt.Errorf("parse existing %s: %w", path, pErr)
		}
		root = parsed
	}
	var section map[string]any
	if rawSection, exists := root[containerKey]; exists && rawSection != nil {
		var ok bool
		section, ok = rawSection.(map[string]any)
		if !ok {
			return fmt.Errorf("existing %q in %s is not a JSON object", containerKey, path)
		}
	}
	if section == nil {
		section = make(map[string]any)
	}
	section[itemKey] = entry
	root[containerKey] = section
	return writeFormattedJSONObject(path, root)
}

func removeJSONSection(path, containerKey, itemKey string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	root, pErr := parseJSONObject(data, true)
	if pErr != nil {
		return fmt.Errorf("parse existing %s: %w", path, pErr)
	}
	rawSection, exists := root[containerKey]
	if !exists || rawSection == nil {
		return nil
	}
	section, ok := rawSection.(map[string]any)
	if !ok {
		return fmt.Errorf("existing %q in %s is not a JSON object", containerKey, path)
	}
	if _, hasItem := section[itemKey]; !hasItem {
		return nil
	}
	delete(section, itemKey)
	root[containerKey] = section
	return writeFormattedJSONObject(path, root)
}

func writeFormattedJSONObject(path string, root map[string]any) error {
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

// parseJSONObject parses a JSON (or JSONC with // line comments, closed /* */
// block comments, and trailing commas) object while failing closed on any
// non-standard comment syntax (such as # comments or unterminated /*) or
// malformed JSON so user configuration is never corrupted.
func parseJSONObject(data []byte, allowJSONC bool) (map[string]any, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	cleaned := data
	if allowJSONC {
		var err error
		cleaned, err = sanitizeJSONC(data)
		if err != nil {
			return nil, err
		}
	}
	if len(bytes.TrimSpace(cleaned)) == 0 {
		return make(map[string]any), nil
	}
	var root map[string]any
	if err := json.Unmarshal(cleaned, &root); err != nil {
		return nil, err
	}
	if root == nil {
		root = make(map[string]any)
	}
	return root, nil
}

func sanitizeJSONC(src []byte) ([]byte, error) {
	noComments := make([]byte, 0, len(src))
	inString := false
	escaped := false
	for i := 0; i < len(src); i++ {
		ch := src[i]
		if inString {
			noComments = append(noComments, ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			noComments = append(noComments, ch)
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '/' {
			i += 2
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) && src[i] == '\n' {
				noComments = append(noComments, '\n')
			}
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '*' {
			i += 2
			closed := false
			for i+1 < len(src) {
				if src[i] == '\n' {
					noComments = append(noComments, '\n')
				}
				if src[i] == '*' && src[i+1] == '/' {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, errors.New("unterminated block comment in JSONC")
			}
			continue
		}
		noComments = append(noComments, ch)
	}
	if inString {
		return nil, errors.New("unterminated string literal in JSONC")
	}

	// Strip valid JSONC trailing commas before '}' or ']' outside string literals.
	out := make([]byte, 0, len(noComments))
	var prevNonWS byte
	for i := 0; i < len(noComments); i++ {
		ch := noComments[i]
		if inString {
			out = append(out, ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
				prevNonWS = '"'
			}
			continue
		}
		if ch == '"' {
			inString = true
			out = append(out, ch)
			continue
		}
		if ch == ',' && prevNonWS != 0 && prevNonWS != '{' && prevNonWS != '[' && prevNonWS != ',' {
			j := i + 1
			for j < len(noComments) && isJSONWhitespace(noComments[j]) {
				j++
			}
			if j < len(noComments) && (noComments[j] == '}' || noComments[j] == ']') {
				continue
			}
		}
		out = append(out, ch)
		if !isJSONWhitespace(ch) {
			prevNonWS = ch
		}
	}
	return out, nil
}

func isJSONWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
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
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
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
