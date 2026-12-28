package mcpsrv

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const (
	// ConfigIssueMissingCommand indicates an installed MCP entry has an empty command.
	ConfigIssueMissingCommand = "missing_command"
	// ConfigIssueForeignOSPath indicates the configured executable path belongs
	// to a different OS (for example, a Windows drive-letter path synced to macOS
	// via Magpie WebDAV, or a macOS .app path synced to Windows).
	ConfigIssueForeignOSPath = "foreign_os_path"
	// ConfigIssueMissingExecutable indicates a local absolute path no longer exists.
	ConfigIssueMissingExecutable = "missing_executable"
	// ConfigIssueCommandNotInPath indicates a bare command (such as `deskpeer`)
	// cannot currently be resolved via PATH.
	ConfigIssueCommandNotInPath = "command_not_in_path"
)

type magpieLibrarySnapshot struct {
	Present          bool
	DeskPeerFound    bool
	DeskPeerActive   bool
	IsStdio          bool
	Transport        string
	Command          string
	Args             []string
	SharedCommand    string
	SharedArgs       []string
	HasShared        bool
	HasSharedCommand bool
	ManagedClientIDs []ClientID
	RawAgents        []string
}

var magpieAgentToClientID = map[string]ClientID{
	"claude":         ClientClaudeCode,
	"claude-code":    ClientClaudeCode,
	"codex":          ClientCodex,
	"agy":            ClientAntigravity,
	"antigravity":    ClientAntigravity,
	"cursor":         ClientCursor,
	"gemini":         ClientGeminiCLI,
	"gemini-cli":     ClientGeminiCLI,
	"opencode":       ClientOpenCode,
	"claude-desktop": ClientClaudeDesktop,
	"windsurf":       ClientWindsurf,
	"copilot":        ClientVSCode,
	"vscode":         ClientVSCode,
	"cline":          ClientCline,
	"roocode":        ClientRooCode,
	"roo":            ClientRooCode,
	"roo-code":       ClientRooCode,
	"kiro":           ClientKiro,
	"zed":            ClientZed,
}

var clientIDToMagpieAgent = map[ClientID]string{
	ClientClaudeCode:    "claude",
	ClientCodex:         "codex",
	ClientAntigravity:   "antigravity",
	ClientCursor:        "cursor",
	ClientGeminiCLI:     "gemini",
	ClientOpenCode:      "opencode",
	ClientClaudeDesktop: "claude-desktop",
	ClientWindsurf:      "windsurf",
	ClientVSCode:        "copilot",
	ClientCline:         "cline",
	ClientRooCode:       "roocode",
	ClientKiro:          "kiro",
	ClientZed:           "zed",
}

func magpieConfigPath(home, appDataDir, goos string) string {
	defaultPath := filepath.Join(home, ".config", "magpie", "library.json")
	if goos == "linux" && strings.TrimSpace(appDataDir) != "" &&
		filepath.Clean(appDataDir) != filepath.Clean(filepath.Join(home, ".config")) {
		altDir := filepath.Join(appDataDir, "magpie")
		altPath := filepath.Join(altDir, "library.json")
		if fileExists(altPath) || dirExists(altDir) {
			return altPath
		}
	}
	return defaultPath
}

func inspectMagpieLibrary(path string) (magpieLibrarySnapshot, error) {
	var snap magpieLibrarySnapshot
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return snap, nil
		}
		return snap, err
	}
	snap.Present = true
	root, err := parseJSONObject(data, true)
	if err != nil {
		return snap, err
	}

	rawList, _ := root["mcp"].([]any)
	for _, item := range rawList {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := entry["name"].(string)
		if !strings.EqualFold(strings.TrimSpace(name), "deskpeer") {
			continue
		}
		snap.DeskPeerFound = true
		transport, _ := entry["transport"].(string)
		snap.Transport = strings.TrimSpace(transport)
		snap.IsStdio = snap.Transport == "" || strings.EqualFold(snap.Transport, "stdio")
		snap.Command, _ = entry["command"].(string)
		snap.Args, _ = toStringSlice(entry["args"])

		disabled, _ := entry["disabled"].(bool)
		off, _ := entry["off"].(bool)
		enabledVal, hasEnabled := entry["enabled"].(bool)
		snap.DeskPeerActive = !disabled && !off && (!hasEnabled || enabledVal)

		if sharedMap, ok := entry["shared"].(map[string]any); ok && sharedMap != nil {
			snap.HasShared = true
			if rawCmd, ok := sharedMap["command"].(string); ok {
				snap.HasSharedCommand = true
				snap.SharedCommand = rawCmd
			}
			snap.SharedArgs, _ = toStringSlice(sharedMap["args"])
		}

		if rawAgents, ok := toStringSlice(entry["agents"]); ok {
			snap.RawAgents = rawAgents
			seen := make(map[ClientID]bool, len(rawAgents))
			for _, ag := range rawAgents {
				if cid, matched := magpieAgentToClientID[strings.ToLower(strings.TrimSpace(ag))]; matched && !seen[cid] {
					seen[cid] = true
					snap.ManagedClientIDs = append(snap.ManagedClientIDs, cid)
				}
			}
		}
		break
	}
	return snap, nil
}

func readMagpieDeskPeerCommand(path string) (exe string, args []string, found bool, err error) {
	snap, err := inspectMagpieLibrary(path)
	if err != nil {
		return "", nil, false, err
	}
	if !snap.DeskPeerFound || !snap.IsStdio {
		return "", nil, false, nil
	}
	return snap.Command, snap.Args, true, nil
}

func magpieNeedsRedundantSharedCleanup(path, newExe string, newArgs []string) bool {
	if !IsPortableCommand(newExe) {
		return false
	}
	snap, err := inspectMagpieLibrary(path)
	if err != nil || !snap.DeskPeerFound || !snap.IsStdio || !snap.HasShared || !snap.HasSharedCommand {
		return false
	}
	return IsPortableCommand(snap.SharedCommand) && slices.Equal(snap.SharedArgs, newArgs)
}

func defaultMagpieAgentsForDetected(targets []ClientTarget) []string {
	var out []string
	seen := make(map[string]bool)
	for _, t := range targets {
		if t.ID == ClientMagpie || !t.ClientPresent {
			continue
		}
		if ag, ok := clientIDToMagpieAgent[t.ID]; ok && !seen[ag] {
			seen[ag] = true
			out = append(out, ag)
		}
	}
	return out
}

func upsertMagpieLibrary(path, goos, newExe string, newArgs, defaultAgents []string, isSelfHeal bool) error {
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

	var mcpList []any
	if rawList, exists := root["mcp"]; exists && rawList != nil {
		list, ok := rawList.([]any)
		if !ok {
			return fmt.Errorf("existing %q in %s is not a JSON array", "mcp", path)
		}
		mcpList = append(mcpList, list...)
	}

	foundIdx := -1
	for i, item := range mcpList {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := entry["name"].(string)
		if strings.EqualFold(strings.TrimSpace(name), "deskpeer") {
			foundIdx = i
			break
		}
	}

	if foundIdx >= 0 {
		existingEntry := mcpList[foundIdx].(map[string]any)
		existingTransport, _ := existingEntry["transport"].(string)
		existingIsStdio := strings.TrimSpace(existingTransport) == "" || strings.EqualFold(strings.TrimSpace(existingTransport), "stdio")
		if isSelfHeal && !existingIsStdio {
			// Never overwrite a non-stdio (http/sse) Magpie entry during self-heal.
			return nil
		}
		entry := cloneShallowMap(existingEntry)
		entry["name"] = "deskpeer"
		entry["transport"] = "stdio"
		if !isSelfHeal {
			delete(entry, "disabled")
			delete(entry, "off")
			if _, hasEnabled := entry["enabled"]; hasEnabled {
				entry["enabled"] = true
			}
		}

		oldCmd, _ := existingEntry["command"].(string)
		oldArgs, _ := toStringSlice(existingEntry["args"])
		sharedMap, hasShared := existingEntry["shared"].(map[string]any)

		if !hasShared && strings.TrimSpace(oldCmd) != "" && isForeignOSCommandPath(goos, oldCmd) {
			// Preserve the synced foreign-OS command in Magpie's `shared` field
			// so WebDAV sync never breaks a peer computer that hasn't upgraded
			// to portable `deskpeer` PATH yet, and future pulls keep this
			// machine's healed local command intact.
			sharedCopy := map[string]any{
				"command": oldCmd,
			}
			if len(oldArgs) > 0 {
				sharedCopy["args"] = oldArgs
			}
			entry["shared"] = sharedCopy
		} else if hasShared {
			sharedCmd, hasSharedCmd := sharedMap["command"].(string)
			sharedArgs, _ := toStringSlice(sharedMap["args"])
			if hasSharedCmd && IsPortableCommand(sharedCmd) && IsPortableCommand(newExe) && slices.Equal(sharedArgs, newArgs) {
				// Both sides have converged to identical portable `deskpeer` command;
				// remove redundant command/args from `shared` while preserving any
				// unrelated keys (e.g., env/timeout) inside `shared`.
				remaining := cloneShallowMap(sharedMap)
				delete(remaining, "command")
				delete(remaining, "args")
				if len(remaining) == 0 {
					delete(entry, "shared")
				} else {
					entry["shared"] = remaining
				}
			}
		}

		entry["command"] = newExe
		entry["args"] = newArgs
		mcpList[foundIdx] = entry
	} else {
		if isSelfHeal {
			return nil
		}
		entry := map[string]any{
			"name":      "deskpeer",
			"transport": "stdio",
			"command":   newExe,
			"args":      newArgs,
		}
		if len(defaultAgents) > 0 {
			entry["agents"] = defaultAgents
		}
		mcpList = append(mcpList, entry)
	}

	root["mcp"] = mcpList
	return writeFormattedJSONObject(path, root)
}

func removeMagpieLibrary(path string) error {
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
	rawList, exists := root["mcp"]
	if !exists || rawList == nil {
		return nil
	}
	list, ok := rawList.([]any)
	if !ok {
		return fmt.Errorf("existing %q in %s is not a JSON array", "mcp", path)
	}
	filtered := make([]any, 0, len(list))
	removed := false
	for _, item := range list {
		if entry, ok := item.(map[string]any); ok {
			if name, _ := entry["name"].(string); strings.EqualFold(strings.TrimSpace(name), "deskpeer") {
				removed = true
				continue
			}
		}
		filtered = append(filtered, item)
	}
	if !removed {
		return nil
	}
	root["mcp"] = filtered
	return writeFormattedJSONObject(path, root)
}

// IsForeignOSCommandPath reports whether cmd is an OS-specific executable path
// belonging to another operating system (for example `D:\...\DeskPeer.exe` on
// macOS/Linux, or `/Applications/DeskPeer.app/...` on Windows).
func IsForeignOSCommandPath(goos, cmd string) bool {
	return isForeignOSCommandPath(goos, cmd)
}

func isForeignOSCommandPath(goos, cmd string) bool {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" || IsPortableCommand(trimmed) {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(goos)) {
	case "windows":
		if strings.HasPrefix(trimmed, "/") {
			return true
		}
		if strings.Contains(strings.ToLower(trimmed), ".app/contents/") {
			return true
		}
		return false
	default:
		// macOS / Linux / other Unix
		if len(trimmed) >= 3 && isASCIIAlpha(trimmed[0]) && trimmed[1] == ':' && (trimmed[2] == '\\' || trimmed[2] == '/') {
			return true
		}
		if strings.HasPrefix(trimmed, `\\`) {
			return true
		}
		if strings.HasSuffix(strings.ToLower(trimmed), ".exe") {
			return true
		}
		if strings.ToLower(strings.TrimSpace(goos)) != "darwin" && strings.Contains(strings.ToLower(trimmed), ".app/contents/") {
			return true
		}
		return false
	}
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func diagnoseConfiguredCommand(goos, configuredExe string, opts InstallOptions) string {
	cmd := strings.TrimSpace(configuredExe)
	if cmd == "" {
		return ConfigIssueMissingCommand
	}
	if isForeignOSCommandPath(goos, cmd) {
		return ConfigIssueForeignOSPath
	}
	// Only probe the local filesystem / host PATH when evaluating for the
	// current host OS so cross-OS tests (e.g. GOOS=windows on macOS) stay exact.
	if strings.ToLower(strings.TrimSpace(goos)) != runtime.GOOS {
		return ""
	}
	if IsPortableCommand(cmd) {
		st := InspectCLIOnPath(PathCLIOptions{
			HomeDir:          opts.HomeDir,
			GOOS:             goos,
			CandidateDirs:    opts.PathCandidateDirs,
			MatchAnyDeskPeer: true,
		})
		if !st.Available {
			return ConfigIssueCommandNotInPath
		}
		return ""
	}
	if filepath.IsAbs(cmd) {
		if !fileExists(cmd) {
			return ConfigIssueMissingExecutable
		}
	}
	return ""
}
