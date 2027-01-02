package agentcli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	PolicyVersion  = 2
	MaxListSubdirs = 200
)

const (
	KindAgy      = "agy"
	KindCodex    = "codex"
	KindClaude   = "claude"
	KindDeepSeek = "deepseek"
	KindGrok     = "grok"
	KindGemini   = "gemini"
	KindOpenCode = "opencode"
	KindCursor   = "cursor"
	KindCopilot  = "copilot"
	KindKimi     = "kimi"
	KindQwen     = "qwen"
	KindGoose    = "goose"
	KindKiro     = "kiro"
	KindAider    = "aider"
	KindCustom   = "custom"
)

const (
	CustomModePTYOnly    = "pty_only"
	CustomModePromptFlag = "prompt_flag"
	CustomModeACP        = "acp"
)

var (
	ErrNoAllowedRoots      = errors.New("no allowed workspace directories are configured")
	ErrWorkspaceNotAllowed = errors.New("workspace directory is outside allowed roots")
	ErrWorkspaceInvalid    = errors.New("workspace directory is invalid")
	ErrAgentNotAllowed     = errors.New("agent is not enabled or available")
	ErrStreamNotSupported  = errors.New("agent does not support stream mode")
	ErrPTYNotSupported     = errors.New("agent does not support PTY mode")
)

// AgentConfig overrides a built-in agent's enablement/binary/defaults or
// defines a user-configured custom CLI entry.
type AgentConfig struct {
	ID           string   `json:"id"`
	Name         string   `json:"name,omitempty"`
	Kind         string   `json:"kind"`
	Enabled      bool     `json:"enabled"`
	BinaryPath   string   `json:"binary_path,omitempty"`
	CustomMode   string   `json:"custom_mode,omitempty"`
	PromptArgs   []string `json:"prompt_args,omitempty"`
	PTYArgs      []string `json:"pty_args,omitempty"`
	ACPArgs      []string `json:"acp_args,omitempty"`
	DefaultMode  string   `json:"default_mode,omitempty"`
	DefaultModel string   `json:"default_model,omitempty"`
	ExtraArgs    []string `json:"extra_args,omitempty"`
}

// Policy stores host-local Agent CLI access controls. It is never uploaded to
// the signaling server.
type Policy struct {
	Version            int           `json:"version"`
	Enabled            bool          `json:"enabled"`
	AllowExternalGuest bool          `json:"allow_external_guest"`
	AllowedRoots       []string      `json:"allowed_roots"`
	Agents             []AgentConfig `json:"agents"`
	UpdatedAt          int64         `json:"updated_at,omitempty"`
}

// DefaultPolicy returns the default host policy: enabled out-of-the-box for
// trusted same-account owners (all installed built-in CLIs auto-enabled; owner
// sessions automatically cover $HOME and discovered workspaces while extra
// directories can be added directly inside the Remote Agent UI), and
// fail-closed for external guests.
func DefaultPolicy() Policy {
	return Policy{
		Version:            PolicyVersion,
		Enabled:            true,
		AllowExternalGuest: false,
		AllowedRoots:       nil,
		Agents:             nil,
	}
}

// PolicyPath returns the local path to agent-cli-policy.json.
func PolicyPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_AGENT_CLI_POLICY_PATH")); path != "" {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "agent-cli-policy.json")
}

// EffectivePolicyPath resolves the host policy path, redirecting Windows
// LocalSystem service processes away from systemprofile to the active console
// user's Roaming AppData directory when no explicit env override is set.
func EffectivePolicyPath() string {
	configured := PolicyPath()
	if strings.TrimSpace(os.Getenv("DESKPEER_AGENT_CLI_POLICY_PATH")) != "" {
		return configured
	}
	if !winlock.IsRunningAsSystem() {
		return configured
	}
	home, _ := winlock.ActiveConsoleUserHomeDir()
	return ResolvePolicyPathForAgent(configured, home, true)
}

// ResolvePolicyPathForAgent ensures a Windows LocalSystem service agent reads
// the active console user's agent-cli-policy.json when configuredPath is empty
// or points into LocalSystem's systemprofile directory.
func ResolvePolicyPathForAgent(configuredPath, activeConsoleHome string, isSystem bool) string {
	return resolveUserConfigFileForAgent(configuredPath, activeConsoleHome, isSystem, "agent-cli-policy.json")
}

func resolveUserConfigFileForAgent(configuredPath, activeConsoleHome string, isSystem bool, fileName string) string {
	trimmed := strings.TrimSpace(configuredPath)
	home := strings.TrimSpace(activeConsoleHome)
	if !isSystem || home == "" {
		return trimmed
	}
	inSystemProfile := trimmed == "" || winlock.IsSystemProfileDir(trimmed)
	if !inSystemProfile {
		return trimmed
	}
	sep := string(filepath.Separator)
	if strings.Contains(home, "\\") {
		sep = "\\"
	}
	home = strings.TrimRight(home, "\\/")
	return home + sep + "AppData" + sep + "Roaming" + sep + "DeskPeer" + sep + fileName
}

// LoadPolicy loads agent-cli-policy.json from path, returning DefaultPolicy
// when the file does not yet exist.
func LoadPolicy(path string) (Policy, error) {
	if strings.TrimSpace(path) == "" {
		return Policy{}, errors.New("agent cli policy path is required")
	}
	data, err := readSafeRegularFileBounded(path, 2<<20)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultPolicy(), nil
	}
	if err != nil {
		return Policy{}, fmt.Errorf("read agent cli policy: %w", err)
	}
	var policy Policy
	if err := json.Unmarshal(data, &policy); err != nil {
		return Policy{}, fmt.Errorf("decode agent cli policy: %w", err)
	}
	// Legacy v1 policy files defaulted to Enabled: false before the host
	// Settings toggle was removed. Auto-enable legacy v1 policies so upgraded
	// hosts work immediately without a settings switch, while preserving
	// explicit v2+ CLI disables (`deskpeer-agent agents disable`).
	if policy.Version < PolicyVersion && !policy.Enabled {
		policy.Enabled = true
	}
	return normalizePolicy(policy), nil
}

// SavePolicy atomically persists policy to path with 0600 permissions.
func SavePolicy(path string, policy Policy) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("agent cli policy path is required")
	}
	normalized := normalizePolicy(policy)
	normalized.Version = PolicyVersion
	normalized.UpdatedAt = time.Now().UTC().Unix()
	return withConsoleUserImpersonation(func() error {
		return writeJSONAtomic(path, ".agent-cli-policy-*.tmp", normalized)
	})
}

func normalizePolicy(p Policy) Policy {
	if p.Version <= 0 {
		p.Version = PolicyVersion
	}
	if len(p.AllowedRoots) > 0 {
		seen := make(map[string]struct{}, len(p.AllowedRoots))
		roots := make([]string, 0, len(p.AllowedRoots))
		for _, r := range p.AllowedRoots {
			trimmed := stripWindowsVerbatimPrefix(strings.TrimSpace(r))
			if trimmed == "" || strings.ContainsRune(trimmed, 0) {
				continue
			}
			cleaned := filepath.Clean(trimmed)
			key := pathDedupKey(cleaned)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			roots = append(roots, cleaned)
		}
		p.AllowedRoots = roots
	} else {
		p.AllowedRoots = nil
	}
	if len(p.Agents) > 0 {
		seen := make(map[string]int, len(p.Agents))
		agents := make([]AgentConfig, 0, len(p.Agents))
		for _, a := range p.Agents {
			a.ID = strings.ToLower(strings.TrimSpace(a.ID))
			if a.ID == "" {
				continue
			}
			a.Name = strings.TrimSpace(a.Name)
			a.Kind = strings.ToLower(strings.TrimSpace(a.Kind))
			if a.Kind == "" {
				if isBuiltInKind(a.ID) {
					a.Kind = a.ID
				} else {
					a.Kind = KindCustom
				}
			}
			a.BinaryPath = strings.TrimSpace(a.BinaryPath)
			a.CustomMode = strings.ToLower(strings.TrimSpace(a.CustomMode))
			if a.Kind == KindCustom && a.CustomMode == "" {
				a.CustomMode = CustomModePTYOnly
			}
			a.DefaultMode = strings.TrimSpace(a.DefaultMode)
			a.DefaultModel = strings.TrimSpace(a.DefaultModel)
			if len(a.ExtraArgs) > 0 {
				cleanExtra := make([]string, 0, len(a.ExtraArgs))
				for _, arg := range a.ExtraArgs {
					if strings.ContainsRune(arg, 0) {
						continue
					}
					cleanExtra = append(cleanExtra, arg)
				}
				a.ExtraArgs = cleanExtra
			}
			if idx, ok := seen[a.ID]; ok {
				agents[idx] = a
			} else {
				seen[a.ID] = len(agents)
				agents = append(agents, a)
			}
		}
		p.Agents = agents
	} else {
		p.Agents = nil
	}
	return p
}

// IsBuiltInKind reports whether kind matches any of the 14 built-in AI Agent
// adapters supported by DeskPeer.
func IsBuiltInKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case KindAgy, KindCodex, KindClaude, KindDeepSeek, KindGrok, KindGemini,
		KindOpenCode, KindCursor, KindCopilot, KindKimi, KindQwen, KindGoose, KindKiro, KindAider:
		return true
	default:
		return false
	}
}

func isBuiltInKind(kind string) bool {
	return IsBuiltInKind(kind)
}

func pathDedupKey(p string) string {
	cleaned := filepath.Clean(stripWindowsVerbatimPrefix(p))
	if runtime.GOOS == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

// FindAgentConfig returns the configured override/custom entry for id, if any.
func (p Policy) FindAgentConfig(id string) (AgentConfig, bool) {
	needle := strings.ToLower(strings.TrimSpace(id))
	for _, cfg := range p.Agents {
		if strings.ToLower(strings.TrimSpace(cfg.ID)) == needle {
			return cfg, true
		}
	}
	return AgentConfig{}, false
}

// SetAgentEnabled updates or creates the enablement override for agent id.
func (p *Policy) SetAgentEnabled(id string, enabled bool) error {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return errors.New("agent id is required")
	}
	for i := range p.Agents {
		if strings.ToLower(strings.TrimSpace(p.Agents[i].ID)) == id {
			p.Agents[i].Enabled = enabled
			return nil
		}
	}
	if !isBuiltInKind(id) {
		return fmt.Errorf("unknown agent %q", id)
	}
	p.Agents = append(p.Agents, AgentConfig{
		ID:      id,
		Kind:    id,
		Enabled: enabled,
	})
	return nil
}

// UpsertAgentOverride validates and updates (or creates) host-local overrides
// (Enabled, BinaryPath, DefaultMode, DefaultModel, ExtraArgs, Name) for a
// built-in Agent CLI without affecting custom CLI entries.
func (p *Policy) UpsertAgentOverride(cfg AgentConfig) error {
	id := strings.ToLower(strings.TrimSpace(cfg.ID))
	if !isBuiltInKind(id) {
		return fmt.Errorf("unknown built-in agent %q", cfg.ID)
	}
	binPath := strings.TrimSpace(cfg.BinaryPath)
	if binPath != "" {
		if strings.ContainsRune(binPath, 0) {
			return errors.New("agent binary_path contains invalid NUL byte")
		}
		binPath = expandUserHomePath(binPath)
		if !filepath.IsAbs(binPath) {
			return errors.New("agent binary_path must be an absolute path")
		}
		binPath = filepath.Clean(binPath)
	}
	mode := strings.TrimSpace(cfg.DefaultMode)
	if mode != "" {
		var err error
		switch id {
		case KindAgy:
			mode, err = validateAgyMode(mode)
		case KindClaude:
			mode, err = validateClaudeMode(mode)
		case KindCodex:
			mode, err = validateCodexMode(mode)
		case KindGemini:
			mode, err = validateGeminiMode(mode)
		case KindDeepSeek:
			mode, err = validateDeepSeekMode(mode)
		case KindGrok:
			mode, err = validateGrokMode(mode)
		default:
			mode, err = validateSafeToken("default_mode", mode, 128)
		}
		if err != nil {
			return err
		}
	}
	model, err := validateSafeToken("default_model", cfg.DefaultModel, 128)
	if err != nil {
		return err
	}
	extra, err := validateExtraArgs(cfg.ExtraArgs)
	if err != nil {
		return err
	}
	next := AgentConfig{
		ID:           id,
		Name:         strings.TrimSpace(cfg.Name),
		Kind:         id,
		Enabled:      cfg.Enabled,
		BinaryPath:   binPath,
		DefaultMode:  mode,
		DefaultModel: model,
		ExtraArgs:    extra,
	}
	for i := range p.Agents {
		if strings.ToLower(strings.TrimSpace(p.Agents[i].ID)) == id {
			p.Agents[i] = next
			return nil
		}
	}
	p.Agents = append(p.Agents, next)
	return nil
}

// UpsertCustomAgent validates and adds or updates a custom CLI entry.
func (p *Policy) UpsertCustomAgent(cfg AgentConfig) error {
	cfg.ID = strings.ToLower(strings.TrimSpace(cfg.ID))
	cfg.Name = strings.TrimSpace(cfg.Name)
	cfg.BinaryPath = strings.TrimSpace(cfg.BinaryPath)
	cfg.CustomMode = strings.ToLower(strings.TrimSpace(cfg.CustomMode))
	if cfg.CustomMode == "" {
		cfg.CustomMode = CustomModePTYOnly
	}
	if cfg.ID == "" {
		cfg.ID = slugifyAgentID(cfg.Name)
	}
	if !isValidAgentID(cfg.ID) {
		return fmt.Errorf("invalid custom agent id %q: use lowercase letters, digits, '-' or '_'", cfg.ID)
	}
	if isBuiltInKind(cfg.ID) {
		return fmt.Errorf("agent id %q is reserved for a built-in adapter", cfg.ID)
	}
	if cfg.Name == "" {
		cfg.Name = cfg.ID
	}
	if cfg.BinaryPath == "" || strings.ContainsRune(cfg.BinaryPath, 0) {
		return errors.New("custom agent binary_path is required")
	}
	cfg.BinaryPath = expandUserHomePath(cfg.BinaryPath)
	if !filepath.IsAbs(cfg.BinaryPath) {
		return errors.New("custom agent binary_path must be an absolute path")
	}
	cfg.BinaryPath = filepath.Clean(cfg.BinaryPath)
	switch cfg.CustomMode {
	case CustomModePTYOnly:
	case CustomModeACP:
		for _, arg := range cfg.ACPArgs {
			if strings.ContainsRune(arg, 0) {
				return errors.New("acp_args contains invalid NUL byte")
			}
		}
	case CustomModePromptFlag:
		hasPlaceholder := false
		for _, arg := range cfg.PromptArgs {
			if strings.ContainsRune(arg, 0) {
				return errors.New("prompt_args contains invalid NUL byte")
			}
			if arg == "{{prompt}}" || isOptionBoundPromptArg(arg) {
				hasPlaceholder = true
			}
		}
		if !hasPlaceholder {
			return errors.New(`prompt_flag mode requires an exact "{{prompt}}" or "--flag={{prompt}}" element in prompt_args`)
		}
	default:
		return fmt.Errorf("unsupported custom_mode %q (want %q, %q, or %q)", cfg.CustomMode, CustomModePTYOnly, CustomModePromptFlag, CustomModeACP)
	}
	for _, arg := range cfg.PTYArgs {
		if strings.ContainsRune(arg, 0) {
			return errors.New("pty_args contains invalid NUL byte")
		}
	}
	extra, err := validateExtraArgs(cfg.ExtraArgs)
	if err != nil {
		return err
	}
	model, err := validateSafeToken("default_model", cfg.DefaultModel, 128)
	if err != nil {
		return err
	}
	cfg.DefaultModel = model
	cfg.DefaultMode = strings.TrimSpace(cfg.DefaultMode)
	cfg.ExtraArgs = extra
	cfg.Kind = KindCustom
	for i := range p.Agents {
		if strings.ToLower(strings.TrimSpace(p.Agents[i].ID)) == cfg.ID {
			p.Agents[i] = cfg
			return nil
		}
	}
	p.Agents = append(p.Agents, cfg)
	return nil
}

// RemoveCustomAgent removes a custom agent entry by ID. Built-in entries cannot
// be deleted (use SetAgentEnabled(id, false) instead).
func (p *Policy) RemoveCustomAgent(id string) bool {
	needle := strings.ToLower(strings.TrimSpace(id))
	if needle == "" || isBuiltInKind(needle) {
		return false
	}
	out := p.Agents[:0]
	removed := false
	for _, a := range p.Agents {
		if strings.ToLower(strings.TrimSpace(a.ID)) == needle && a.Kind == KindCustom {
			removed = true
			continue
		}
		out = append(out, a)
	}
	p.Agents = out
	return removed
}

// AddAllowedRoot validates that dir exists and is a directory, resolves it to
// its canonical real path (following symlinks on POSIX while rejecting Windows
// UNC/reparse points), and appends it to AllowedRoots if not already present.
func (p *Policy) AddAllowedRoot(dir string) (string, error) {
	trimmed := stripWindowsVerbatimPrefix(strings.TrimSpace(dir))
	if trimmed == "" || strings.ContainsRune(trimmed, 0) {
		return "", errors.New("directory path is required")
	}
	if isWindowsUNCPath(trimmed) {
		return "", fmt.Errorf("%w: UNC/network paths are not allowed", ErrWorkspaceNotAllowed)
	}
	trimmed = stripWindowsVerbatimPrefix(expandUserHomePath(trimmed))
	if isWindowsUNCPath(trimmed) {
		return "", fmt.Errorf("%w: UNC/network paths are not allowed", ErrWorkspaceNotAllowed)
	}
	abs, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return "", fmt.Errorf("resolve directory: %w", err)
	}
	abs = stripWindowsVerbatimPrefix(abs)
	if isWindowsUNCPath(abs) {
		return "", fmt.Errorf("%w: UNC/network paths are not allowed", ErrWorkspaceNotAllowed)
	}
	var realPath string
	if err := withConsoleUserImpersonation(func() error {
		if rErr := winlock.RejectReparsePointPath(abs); rErr != nil {
			return fmt.Errorf("%w: %v", ErrWorkspaceNotAllowed, rErr)
		}
		info, sErr := os.Stat(abs)
		if sErr != nil {
			return fmt.Errorf("stat directory: %w", sErr)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s is not a directory", abs)
		}
		resolved, eErr := filepath.EvalSymlinks(abs)
		if eErr != nil {
			return fmt.Errorf("resolve directory symlinks: %w", eErr)
		}
		resolved = stripWindowsVerbatimPrefix(resolved)
		if isWindowsUNCPath(resolved) {
			return fmt.Errorf("%w: UNC/network paths are not allowed", ErrWorkspaceNotAllowed)
		}
		canonical, aErr := filepath.Abs(filepath.Clean(resolved))
		if aErr != nil {
			return fmt.Errorf("resolve directory: %w", aErr)
		}
		canonical = stripWindowsVerbatimPrefix(filepath.Clean(canonical))
		if isWindowsUNCPath(canonical) {
			return fmt.Errorf("%w: UNC/network paths are not allowed", ErrWorkspaceNotAllowed)
		}
		if rErr := winlock.RejectReparsePointPath(canonical); rErr != nil {
			return fmt.Errorf("%w: %v", ErrWorkspaceNotAllowed, rErr)
		}
		realPath = canonical
		return nil
	}); err != nil {
		return "", err
	}
	key := pathDedupKey(realPath)
	for _, existing := range p.AllowedRoots {
		exReal := stripWindowsVerbatimPrefix(existing)
		if !isWindowsUNCPath(exReal) {
			_ = withConsoleUserImpersonation(func() error {
				if winlock.RejectReparsePointPath(exReal) != nil {
					return nil
				}
				if r, rErr := filepath.EvalSymlinks(filepath.Clean(exReal)); rErr == nil {
					exReal = stripWindowsVerbatimPrefix(filepath.Clean(r))
				}
				return nil
			})
		}
		if pathDedupKey(existing) == key || pathDedupKey(exReal) == key {
			return existing, nil
		}
	}
	p.AllowedRoots = append(p.AllowedRoots, realPath)
	return realPath, nil
}

// RemoveAllowedRoot removes a root matching dir (either directly or after
// resolving symlinks) from AllowedRoots.
func (p *Policy) RemoveAllowedRoot(dir string) bool {
	trimmed := stripWindowsVerbatimPrefix(strings.TrimSpace(dir))
	if trimmed == "" {
		return false
	}
	trimmed = stripWindowsVerbatimPrefix(expandUserHomePath(trimmed))
	abs, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		abs = filepath.Clean(trimmed)
	}
	abs = stripWindowsVerbatimPrefix(abs)
	targetKey := pathDedupKey(abs)
	targetRealKey := targetKey
	_ = withConsoleUserImpersonation(func() error {
		if r, rErr := filepath.EvalSymlinks(abs); rErr == nil {
			targetRealKey = pathDedupKey(stripWindowsVerbatimPrefix(r))
		}
		return nil
	})
	out := make([]string, 0, len(p.AllowedRoots))
	removed := false
	for _, root := range p.AllowedRoots {
		rootKey := pathDedupKey(root)
		rootRealKey := rootKey
		_ = withConsoleUserImpersonation(func() error {
			if r, rErr := filepath.EvalSymlinks(filepath.Clean(stripWindowsVerbatimPrefix(root))); rErr == nil {
				rootRealKey = pathDedupKey(stripWindowsVerbatimPrefix(r))
			}
			return nil
		})
		if rootKey == targetKey || rootRealKey == targetRealKey {
			removed = true
			continue
		}
		out = append(out, root)
	}
	if len(out) == 0 {
		p.AllowedRoots = nil
	} else {
		p.AllowedRoots = out
	}
	return removed
}

// EffectiveUserHomeDir returns the active user's home directory, resolving the
// active console user on Windows LocalSystem services.
func EffectiveUserHomeDir() string {
	return effectiveUserHomeDir()
}

// ExpandOwnerPolicyForHostDrives enriches policy.AllowedRoots in-memory with
// the active user's home directory (placed ahead of bare drive roots so
// DefaultCwd stays on $HOME) and all locally mounted OS drive/volume roots so
// authorized Remote AI Agent sessions can browse and select any host directory
// directly without manual whitelist configuration or auto-persisting roots.
func ExpandOwnerPolicyForHostDrives(policy Policy, home string, driveRoots []string) Policy {
	out := policy
	capHint := len(policy.AllowedRoots) + len(driveRoots) + 1
	roots := make([]string, 0, capHint)
	seen := make(map[string]struct{}, capHint)
	appendRoot := func(raw string) {
		canon, ok := canonicalExistingDir(raw)
		if !ok {
			return
		}
		key := pathDedupKey(canon)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		roots = append(roots, canon)
	}
	for _, r := range policy.AllowedRoots {
		appendRoot(r)
	}
	_ = withConsoleUserImpersonation(func() error {
		if strings.TrimSpace(home) != "" {
			appendRoot(home)
		}
		for _, dr := range driveRoots {
			if strings.TrimSpace(dr) != "" {
				appendRoot(dr)
			}
		}
		return nil
	})
	if len(roots) > 0 {
		out.AllowedRoots = roots
	}
	return out
}

// ExpandOwnerPolicyForHome enriches policy.AllowedRoots for trusted
// same-account owner sessions so remote Agent CLI works out-of-the-box without
// manual pre-authorization in Settings. Explicit roots come first, followed by
// the active user's home directory and any discovered native workspaces not
// already covered by an existing root (e.g. repos on D:\ on Windows).
// External guests and untrusted sessions MUST NOT call this helper.
func ExpandOwnerPolicyForHome(policy Policy, home string, discovered []protocol.AgentDiscoveredWorkspace) Policy {
	out := policy
	roots := make([]string, 0, len(policy.AllowedRoots)+len(discovered)+1)
	seen := make(map[string]struct{}, len(policy.AllowedRoots)+len(discovered)+1)
	appendRoot := func(raw string) {
		canon, ok := canonicalExistingDir(raw)
		if !ok {
			return
		}
		key := pathDedupKey(canon)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		roots = append(roots, canon)
	}
	for _, r := range policy.AllowedRoots {
		appendRoot(r)
	}
	appendIfUncovered := func(raw string) {
		canon, ok := canonicalExistingDir(raw)
		if !ok {
			return
		}
		if len(roots) > 0 {
			if _, err := ValidateWorkspaceDir(canon, roots); err == nil {
				return
			}
		}
		appendRoot(canon)
	}
	_ = withConsoleUserImpersonation(func() error {
		if strings.TrimSpace(home) != "" {
			appendIfUncovered(home)
		}
		for _, ws := range discovered {
			appendIfUncovered(ws.Path)
		}
		return nil
	})
	if len(roots) > 0 {
		out.AllowedRoots = roots
	}
	return out
}

// ValidateWorkspaceDir verifies that cwd is an existing directory contained
// within at least one directory in allowedRoots after rejecting UNC paths and
// Windows reparse points and calling filepath.Clean + filepath.EvalSymlinks on
// BOTH root and target. It blocks "..", prefix spoofing (/work vs /work2), and
// symlink escapes out of allowedRoots.
func ValidateWorkspaceDir(cwd string, allowedRoots []string) (string, error) {
	if len(allowedRoots) == 0 {
		return "", ErrNoAllowedRoots
	}
	trimmed := stripWindowsVerbatimPrefix(strings.TrimSpace(cwd))
	if trimmed == "" || strings.ContainsRune(trimmed, 0) {
		return "", fmt.Errorf("%w: empty or invalid path", ErrWorkspaceInvalid)
	}
	if isWindowsUNCPath(trimmed) {
		return "", fmt.Errorf("%w: UNC/network workspace paths are not allowed", ErrWorkspaceNotAllowed)
	}
	if !filepath.IsAbs(trimmed) {
		return "", fmt.Errorf("%w: workspace path must be absolute", ErrWorkspaceNotAllowed)
	}
	var matched string
	err := withConsoleUserImpersonation(func() error {
		cleanTarget := filepath.Clean(trimmed)
		if isWindowsUNCPath(cleanTarget) {
			return fmt.Errorf("%w: UNC/network workspace paths are not allowed", ErrWorkspaceNotAllowed)
		}
		if rErr := winlock.RejectReparsePointPath(cleanTarget); rErr != nil {
			return fmt.Errorf("%w: %v", ErrWorkspaceNotAllowed, rErr)
		}
		realTarget, err := filepath.EvalSymlinks(cleanTarget)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrWorkspaceNotAllowed, err)
		}
		realTarget = stripWindowsVerbatimPrefix(realTarget)
		if isWindowsUNCPath(realTarget) {
			return fmt.Errorf("%w: UNC/network workspace paths are not allowed", ErrWorkspaceNotAllowed)
		}
		realTarget, err = filepath.Abs(filepath.Clean(realTarget))
		if err != nil {
			return fmt.Errorf("%w: %v", ErrWorkspaceNotAllowed, err)
		}
		realTarget = stripWindowsVerbatimPrefix(realTarget)
		if isWindowsUNCPath(realTarget) {
			return fmt.Errorf("%w: UNC/network workspace paths are not allowed", ErrWorkspaceNotAllowed)
		}
		if rErr := winlock.RejectReparsePointPath(realTarget); rErr != nil {
			return fmt.Errorf("%w: %v", ErrWorkspaceNotAllowed, rErr)
		}
		info, err := os.Stat(realTarget)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrWorkspaceNotAllowed, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%w: target is not a directory", ErrWorkspaceInvalid)
		}

		for _, root := range allowedRoots {
			rootTrimmed := stripWindowsVerbatimPrefix(strings.TrimSpace(root))
			if rootTrimmed == "" || strings.ContainsRune(rootTrimmed, 0) || isWindowsUNCPath(rootTrimmed) || !filepath.IsAbs(rootTrimmed) {
				continue
			}
			cleanRoot := filepath.Clean(rootTrimmed)
			if isWindowsUNCPath(cleanRoot) || winlock.RejectReparsePointPath(cleanRoot) != nil {
				continue
			}
			realRoot, err := filepath.EvalSymlinks(cleanRoot)
			if err != nil {
				continue
			}
			realRoot = stripWindowsVerbatimPrefix(realRoot)
			if isWindowsUNCPath(realRoot) {
				continue
			}
			realRoot, err = filepath.Abs(filepath.Clean(realRoot))
			if err != nil {
				continue
			}
			realRoot = stripWindowsVerbatimPrefix(realRoot)
			if isWindowsUNCPath(realRoot) || winlock.RejectReparsePointPath(realRoot) != nil {
				continue
			}
			rootInfo, err := os.Stat(realRoot)
			if err != nil || !rootInfo.IsDir() {
				continue
			}
			if isPathWithinRoot(realRoot, realTarget) {
				matched = realTarget
				return nil
			}
		}
		return fmt.Errorf("%w: %s", ErrWorkspaceNotAllowed, trimmed)
	})
	if err != nil {
		return "", err
	}
	return matched, nil
}

func isPathWithinRoot(realRoot, realTarget string) bool {
	return isPathWithinRootForOS(runtime.GOOS, realRoot, realTarget)
}

func isSafeRelSubpath(rel string) bool {
	cleaned := filepath.Clean(rel)
	if cleaned == "." {
		return true
	}
	if cleaned == ".." || filepath.IsAbs(cleaned) {
		return false
	}
	sep := string(filepath.Separator)
	if strings.HasPrefix(cleaned, ".."+sep) || strings.HasPrefix(cleaned, "../") {
		return false
	}
	return true
}

var skippedSubdirs = map[string]struct{}{
	".git":         {},
	"node_modules": {},
	".DS_Store":    {},
	".hg":          {},
	".svn":         {},
}

var allowedHiddenSubdirs = map[string]struct{}{
	".github": {},
}

func shouldSkipSubdir(name string) bool {
	if name == "" || name == "." || name == ".." {
		return true
	}
	if _, skip := skippedSubdirs[name]; skip {
		return true
	}
	if strings.HasPrefix(name, ".") {
		if _, allow := allowedHiddenSubdirs[name]; !allow {
			return true
		}
	}
	return false
}

// ListSubdirs lists up to MaxListSubdirs (200) immediate subdirectories of dir
// contained within allowedRoots. When dir is empty, it returns the valid
// top-level allowedRoots themselves. Symlinks escaping allowedRoots are skipped.
func ListSubdirs(dir string, allowedRoots []string) ([]protocol.AgentDirEntry, error) {
	if len(allowedRoots) == 0 {
		return nil, ErrNoAllowedRoots
	}
	var result []protocol.AgentDirEntry
	err := withConsoleUserImpersonation(func() error {
		if strings.TrimSpace(dir) == "" {
			result = listAllowedRootEntries(allowedRoots)
			return nil
		}
		realDir, err := ValidateWorkspaceDir(dir, allowedRoots)
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(realDir)
		if err != nil {
			return fmt.Errorf("read directory: %w", err)
		}
		out := make([]protocol.AgentDirEntry, 0, min(len(entries), MaxListSubdirs))
		for _, entry := range entries {
			name := entry.Name()
			if shouldSkipSubdir(name) {
				continue
			}
			childPath := filepath.Join(realDir, name)
			isSymlink := entry.Type()&os.ModeSymlink != 0
			if isSymlink {
				// Symlinks must resolve inside allowedRoots and point to a directory.
				if _, vErr := ValidateWorkspaceDir(childPath, allowedRoots); vErr != nil {
					continue
				}
			} else if !entry.IsDir() {
				continue
			}
			out = append(out, protocol.AgentDirEntry{
				Name: name,
				Path: childPath,
			})
		}
		sort.Slice(out, func(i, j int) bool {
			li, lj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
			if li != lj {
				return li < lj
			}
			return out[i].Name < out[j].Name
		})
		if len(out) > MaxListSubdirs {
			out = out[:MaxListSubdirs]
		}
		// Populate HasChildren only AFTER capping to MaxListSubdirs (200) to avoid
		// O(N) ReadDir amplification on directories with thousands of children.
		for i := range out {
			out[i].HasChildren = hasVisibleSubdir(out[i].Path, allowedRoots)
		}
		result = out
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func listAllowedRootEntries(allowedRoots []string) []protocol.AgentDirEntry {
	seen := make(map[string]struct{}, len(allowedRoots))
	out := make([]protocol.AgentDirEntry, 0, len(allowedRoots))
	for _, root := range allowedRoots {
		realRoot, err := ValidateWorkspaceDir(root, allowedRoots)
		if err != nil {
			continue
		}
		key := pathDedupKey(realRoot)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		name := filepath.Base(realRoot)
		if name == "" || name == "." || name == string(filepath.Separator) {
			name = realRoot
		}
		out = append(out, protocol.AgentDirEntry{
			Name:        name,
			Path:        realRoot,
			HasChildren: hasVisibleSubdir(realRoot, allowedRoots),
		})
		if len(out) >= MaxListSubdirs {
			break
		}
	}
	return out
}

func hasVisibleSubdir(dir string, allowedRoots []string) bool {
	if isWindowsUNCPath(dir) || winlock.RejectReparsePointPath(dir) != nil {
		return false
	}
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()

	for {
		batch, rErr := f.ReadDir(64)
		for _, entry := range batch {
			name := entry.Name()
			if shouldSkipSubdir(name) {
				continue
			}
			if entry.Type()&os.ModeSymlink != 0 {
				if _, vErr := ValidateWorkspaceDir(filepath.Join(dir, name), allowedRoots); vErr == nil {
					return true
				}
				continue
			}
			if entry.IsDir() {
				return true
			}
		}
		if rErr != nil {
			break
		}
	}
	return false
}

func isOptionBoundPromptArg(arg string) bool {
	if !strings.HasPrefix(arg, "--") || !strings.HasSuffix(arg, "={{prompt}}") {
		return false
	}
	flagName := strings.TrimSuffix(arg, "={{prompt}}")
	return len(flagName) > 2 && !strings.Contains(flagName, "=")
}

func isValidAgentID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i, r := range id {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if i == 0 && !isAlphaNum {
			return false
		}
		if !isAlphaNum && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func slugifyAgentID(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if (r == '-' || r == '_' || r == ' ') && b.Len() > 0 && !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	return strings.Trim(b.String(), "-_")
}

func writeJSONAtomic(path, tempPattern string, value any) error {
	return withConsoleUserImpersonation(func() error {
		if err := winlock.RejectReparsePointPath(path); err != nil {
			return fmt.Errorf("unsafe target path: %w", err)
		}
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create directory %s: %w", dir, err)
		}
		if err := winlock.RejectReparsePointPath(path); err != nil {
			return fmt.Errorf("unsafe target path: %w", err)
		}
		data, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal json: %w", err)
		}
		data = append(data, '\n')
		tmp, err := os.CreateTemp(dir, tempPattern)
		if err != nil {
			return fmt.Errorf("create temp file: %w", err)
		}
		tmpName := tmp.Name()
		cleanup := true
		defer func() {
			if cleanup {
				_ = os.Remove(tmpName)
			}
		}()
		if runtime.GOOS != "windows" {
			if err := tmp.Chmod(0o600); err != nil {
				_ = tmp.Close()
				return fmt.Errorf("chmod temp file: %w", err)
			}
		}
		if _, err := tmp.Write(data); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("write temp file: %w", err)
		}
		if err := tmp.Sync(); err != nil {
			_ = tmp.Close()
			return fmt.Errorf("sync temp file: %w", err)
		}
		if err := tmp.Close(); err != nil {
			return fmt.Errorf("close temp file: %w", err)
		}
		if err := winlock.RejectReparsePointPath(path); err != nil {
			return fmt.Errorf("unsafe target path: %w", err)
		}
		if err := renameWithRetry(tmpName, path); err != nil {
			return fmt.Errorf("rename temp file: %w", err)
		}
		cleanup = false
		if runtime.GOOS != "windows" {
			_ = os.Chmod(path, 0o600)
		}
		return nil
	})
}

func renameWithRetry(src, dst string) error {
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		err = os.Rename(src, dst)
		if err == nil {
			return nil
		}
		if attempt < 4 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	return err
}
