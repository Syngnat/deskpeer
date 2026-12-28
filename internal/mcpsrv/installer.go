package mcpsrv

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ClientID identifies a supported external AI Agent / IDE client for one-click
// DeskPeer MCP Server + Agent Skill installation.
type ClientID string

const (
	ClientMagpie        ClientID = "magpie"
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
	FormatJSONMagpieLibrary  = "json_magpie_library"
)

// ClientTarget describes a client's MCP config file and official Skill path.
type ClientTarget struct {
	ID                ClientID   `json:"id"`
	Name              string     `json:"name"`
	ConfigPath        string     `json:"config_path"`
	SkillPath         string     `json:"skill_path"`
	Format            string     `json:"format"` // "json_mcpServers" | "toml_codex" | "json_opencode" | "json_vscode_servers" | "json_zed_context_servers" | "json_magpie_library"
	ClientPresent     bool       `json:"client_present"`
	MCPInstalled      bool       `json:"mcp_installed"`
	SkillInstalled    bool       `json:"skill_installed"`
	ManagedBy         string     `json:"managed_by,omitempty"`
	ManagedClients    []ClientID `json:"managed_clients,omitempty"`
	ConfigIssue       string     `json:"config_issue,omitempty"`
	ConfiguredCommand string     `json:"configured_command,omitempty"`
}

// InstallOptions controls how DeskPeer MCP and Skill entries are generated.
type InstallOptions struct {
	HomeDir           string
	AppDataDir        string
	GOOS              string
	Executable        string
	Args              []string
	ReadOnly          bool
	WithSkill         bool
	DetectedCLIs      map[ClientID]bool
	PathCandidateDirs []string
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

// DefaultExecutableAndArgs resolves the preferred DeskPeer MCP command and
// exact entrypoint arguments ("--mcp" for DeskPeer GUI / portable `deskpeer`,
// "mcp" for standalone deskpeer-agent). When the cross-platform `deskpeer`
// command is registered on PATH, it returns ("deskpeer", ["--mcp"...]).
func DefaultExecutableAndArgs(readOnly bool) (string, []string) {
	exe, args, _ := PreferredExecutableAndArgs(readOnly)
	return exe, args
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

	magpieCfgPath := magpieConfigPath(home, userCfgDir, opts.GOOS)
	magpieSkillPath := filepath.Join(filepath.Dir(magpieCfgPath), "library", "skills", "deskpeer", "SKILL.md")

	agyConfigPath := filepath.Join(home, ".gemini", "antigravity", "mcp_config.json")
	if migrated := filepath.Join(home, ".gemini", "config", "mcp_config.json"); fileExists(migrated) && !fileExists(agyConfigPath) {
		agyConfigPath = migrated
	}

	targets := []ClientTarget{
		{
			ID:         ClientMagpie,
			Name:       "Magpie",
			ConfigPath: magpieCfgPath,
			SkillPath:  magpieSkillPath,
			Format:     FormatJSONMagpieLibrary,
		},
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
			ConfigPath: agyConfigPath,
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
	magpieSnap, _ := inspectMagpieLibrary(magpieCfgPath)
	magpieManaged := make(map[ClientID]bool, len(magpieSnap.ManagedClientIDs))
	if magpieSnap.DeskPeerFound && magpieSnap.DeskPeerActive {
		for _, cid := range magpieSnap.ManagedClientIDs {
			magpieManaged[cid] = true
		}
	}

	var (
		magpieIdx      = -1
		magpieIssue    string
		locallyManaged []ClientID
	)
	for i := range targets {
		t := &targets[i]
		t.ClientPresent = detectClientPresent(home, userCfgDir, *t, opts.DetectedCLIs)
		t.MCPInstalled = isMCPInstalled(*t)
		t.SkillInstalled = t.SkillPath != "" && fileExists(t.SkillPath)
		if t.MCPInstalled {
			if cfgExe, _, found, rErr := readInstalledMCPCommand(*t); rErr == nil && found {
				t.ConfiguredCommand = cfgExe
				t.ConfigIssue = diagnoseConfiguredCommand(opts.GOOS, cfgExe, opts)
			}
		}
		if t.ID == ClientMagpie {
			magpieIdx = i
			if magpieSnap.DeskPeerFound && magpieSnap.DeskPeerActive {
				magpieIssue = t.ConfigIssue
			}
		}
	}
	if len(magpieManaged) > 0 {
		for i := range targets {
			t := &targets[i]
			if t.ID == ClientMagpie {
				continue
			}
			if magpieManaged[t.ID] && (t.ClientPresent || t.MCPInstalled) {
				t.ManagedBy = string(ClientMagpie)
				locallyManaged = append(locallyManaged, t.ID)
				if !t.MCPInstalled && magpieIssue != "" {
					t.ConfigIssue = magpieIssue
					t.ConfiguredCommand = magpieSnap.Command
				}
			}
		}
	}
	if magpieIdx >= 0 && magpieSnap.DeskPeerFound && magpieSnap.DeskPeerActive {
		if len(locallyManaged) > 0 {
			targets[magpieIdx].ManagedClients = locallyManaged
		} else if len(magpieSnap.ManagedClientIDs) > 0 {
			targets[magpieIdx].ManagedClients = append([]ClientID(nil), magpieSnap.ManagedClientIDs...)
		}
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
	if t.Format == FormatJSONMagpieLibrary {
		snap, err := inspectMagpieLibrary(t.ConfigPath)
		return err == nil && snap.DeskPeerFound
	}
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
	configWriteMu.Lock()
	defer configWriteMu.Unlock()

	if strings.TrimSpace(opts.Executable) == "" {
		_, _ = EnsureCLIOnPath(PathCLIOptions{HomeDir: opts.HomeDir, GOOS: opts.GOOS})
	}
	opts = resolveInstallOptions(opts)
	allTargets := AllClientTargets(opts)
	var (
		target ClientTarget
		ok     bool
	)
	for _, t := range allTargets {
		if t.ID == id {
			target = t
			ok = true
			break
		}
	}
	if !ok {
		return ClientTarget{}, fmt.Errorf("unknown MCP client %q", id)
	}
	if err := installMCPConfig(target, opts, allTargets); err != nil {
		return target, err
	}
	if opts.WithSkill && strings.TrimSpace(target.SkillPath) != "" {
		if err := installSkillFile(target.SkillPath); err != nil {
			return target, err
		}
	}
	if updated, found := findClientTarget(id, opts); found {
		return updated, nil
	}
	target.ClientPresent = true
	target.MCPInstalled = true
	target.SkillInstalled = target.SkillPath != "" && fileExists(target.SkillPath)
	return target, nil
}

// UninstallClient removes only DeskPeer's MCP entry and Skill file for the client.
func UninstallClient(id ClientID, opts InstallOptions) (ClientTarget, error) {
	configWriteMu.Lock()
	defer configWriteMu.Unlock()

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

func installMCPConfig(target ClientTarget, opts InstallOptions, allTargets []ClientTarget) error {
	switch target.Format {
	case FormatJSONMagpieLibrary:
		return upsertMagpieLibrary(target.ConfigPath, opts.GOOS, opts.Executable, opts.Args, defaultMagpieAgentsForDetected(allTargets), false)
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
	if target.Format == FormatJSONMagpieLibrary {
		return removeMagpieLibrary(target.ConfigPath)
	}
	if target.Format == FormatTOMLCodex {
		return removeCodexTOML(target.ConfigPath)
	}
	return removeJSONSection(target.ConfigPath, jsonContainerKeyForFormat(target.Format), "deskpeer")
}
