package agentcli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	versionProbeTimeout         = 3 * time.Second
	discoveryCapsProbeSubBudget = 2 * time.Second
	discoveryCacheTTL           = 30 * time.Second
	maxVersionLineBytes         = 80
	maxVersionProbeBytes        = 4096
)

type builtInSpec struct {
	ID              string
	Name            string
	BinaryName      string
	AltBinaryNames  []string
	SupportsStream  bool
	SupportsPTY     bool
	SupportsACP     bool
	SupportsImages  bool
	InstallHint     string
	Modes           []string
	DefaultMode     string
}

var builtInSpecs = []builtInSpec{
	{
		ID:             KindAgy,
		Name:           "Antigravity",
		BinaryName:     "agy",
		SupportsStream: true,
		SupportsPTY:    true,
		SupportsACP:    true,
		SupportsImages: true,
		InstallHint:    "Install Antigravity CLI (agy) via Google Antigravity",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindCodex,
		Name:           "OpenAI Codex",
		BinaryName:     "codex",
		SupportsStream: true,
		SupportsPTY:    true,
		SupportsImages: true,
		InstallHint:    "npm i -g @openai/codex",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindClaude,
		Name:           "Claude Code",
		BinaryName:     "claude",
		SupportsStream: true,
		SupportsPTY:    true,
		SupportsImages: true,
		InstallHint:    "npm i -g @anthropic-ai/claude-code",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindGemini,
		Name:           "Gemini CLI",
		BinaryName:     "gemini",
		SupportsStream: true,
		SupportsPTY:    true,
		SupportsACP:    true,
		SupportsImages: true,
		InstallHint:    "npm i -g @google/gemini-cli",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindOpenCode,
		Name:           "OpenCode",
		BinaryName:     "opencode",
		SupportsStream: true,
		SupportsPTY:    true,
		SupportsACP:    true,
		SupportsImages: true,
		InstallHint:    "curl -fsSL https://opencode.ai/install | bash",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindCursor,
		Name:           "Cursor Agent",
		BinaryName:     "cursor-agent",
		AltBinaryNames: []string{"agent"},
		SupportsStream: true,
		SupportsPTY:    true,
		SupportsACP:    true,
		InstallHint:    "curl https://cursor.com/install -fsS | bash",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindCopilot,
		Name:           "GitHub Copilot",
		BinaryName:     "copilot",
		SupportsStream: true,
		SupportsPTY:    true,
		SupportsACP:    true,
		InstallHint:    "npm i -g @github/copilot",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindKimi,
		Name:           "Kimi Code",
		BinaryName:     "kimi",
		SupportsStream: true,
		SupportsPTY:    true,
		SupportsACP:    true,
		InstallHint:    "uv tool install kimi-cli",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindQwen,
		Name:           "Qwen Code",
		BinaryName:     "qwen",
		SupportsStream: true,
		SupportsPTY:    true,
		SupportsACP:    true,
		InstallHint:    "npm i -g @qwen-code/qwen-code",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindDeepSeek,
		Name:           "DeepSeek Harness",
		BinaryName:     "dsh",
		SupportsStream: true,
		SupportsPTY:    true,
		InstallHint:    "Install DeepSeek Harness (dsh)",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindGrok,
		Name:           "Grok Build",
		BinaryName:     "grok",
		SupportsStream: true,
		SupportsPTY:    true,
		InstallHint:    "Install Grok Build CLI (grok)",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindGoose,
		Name:           "Goose",
		BinaryName:     "goose",
		SupportsStream: true,
		SupportsPTY:    true,
		SupportsACP:    true,
		InstallHint:    "curl -fsSL https://github.com/block/goose/releases/download/stable/download_cli.sh | bash",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindKiro,
		Name:           "Kiro",
		BinaryName:     "kiro-cli",
		AltBinaryNames: []string{"kiro"},
		SupportsStream: true,
		SupportsPTY:    true,
		SupportsACP:    true,
		InstallHint:    "curl -fsSL https://cli.kiro.dev/install | bash",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindAider,
		Name:           "Aider",
		BinaryName:     "aider",
		SupportsStream: true,
		SupportsPTY:    true,
		InstallHint:    "uv tool install aider-chat",
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
}

// DetectedAgent describes a built-in or custom Agent CLI resolved against the
// local host environment and Policy.
type DetectedAgent struct {
	ID                  string                      `json:"id"`
	Name                string                      `json:"name"`
	Kind                string                      `json:"kind"`
	BinaryPath          string                      `json:"binary_path,omitempty"`
	Version             string                      `json:"version,omitempty"`
	Available           bool                        `json:"available"`
	Enabled             bool                        `json:"enabled"`
	StatusReason        string                      `json:"status_reason,omitempty"`
	DisabledByPolicy    bool                        `json:"-"`
	SupportsStream      bool                        `json:"supports_stream"`
	SupportsPTY         bool                        `json:"supports_pty"`
	SupportsACP         bool                        `json:"supports_acp,omitempty"`
	SupportsImages      bool                        `json:"supports_images,omitempty"`
	InstallHint         string                      `json:"install_hint,omitempty"`
	Modes               []string                    `json:"modes,omitempty"`
	DefaultMode         string                      `json:"default_mode,omitempty"`
	Models              []protocol.AgentModelOption `json:"models,omitempty"`
	DefaultModel        string                      `json:"default_model,omitempty"`
	ReasoningEfforts    []string                    `json:"reasoning_efforts,omitempty"`
	DefaultEffort       string                      `json:"default_effort,omitempty"`
	ModelEffortVariants map[string]string           `json:"-"`
	Custom              bool                        `json:"custom,omitempty"`
	CustomMode          string                      `json:"custom_mode,omitempty"`
	PromptArgs          []string                    `json:"prompt_args,omitempty"`
	PTYArgs             []string                    `json:"pty_args,omitempty"`
	ACPArgs             []string                    `json:"acp_args,omitempty"`
	ExtraArgs           []string                    `json:"extra_args,omitempty"`
	Capabilities        CLICapabilities             `json:"-"`
}

// ToDescriptor converts a DetectedAgent into the wire protocol descriptor sent
// in AgentCatalog.
func (d DetectedAgent) ToDescriptor() protocol.AgentDescriptor {
	disabled := !d.Enabled && (d.Available || d.DisabledByPolicy)
	reason := strings.TrimSpace(d.StatusReason)
	if reason == "" {
		if disabled {
			reason = "Disabled in host settings"
		} else if !d.Available {
			reason = "Not found in PATH"
		}
	}
	var modelsCopy []protocol.AgentModelOption
	if len(d.Models) > 0 {
		modelsCopy = make([]protocol.AgentModelOption, len(d.Models))
		for i, m := range d.Models {
			m.SupportedEfforts = append([]string(nil), m.SupportedEfforts...)
			modelsCopy[i] = m
		}
	}
	return protocol.AgentDescriptor{
		ID:               d.ID,
		Name:             d.Name,
		Kind:             d.Kind,
		Version:          d.Version,
		Available:        d.Available,
		Disabled:         disabled,
		StatusReason:     reason,
		SupportsStream:   d.SupportsStream,
		SupportsPty:      d.SupportsPTY,
		SupportsACP:      d.SupportsACP,
		SupportsImages:   d.SupportsImages,
		InstallHint:      d.InstallHint,
		Custom:           d.Custom,
		CustomMode:       d.CustomMode,
		BinaryPath:       d.BinaryPath,
		PromptArgs:       append([]string(nil), d.PromptArgs...),
		PTYArgs:          append([]string(nil), d.PTYArgs...),
		ACPArgs:          append([]string(nil), d.ACPArgs...),
		ExtraArgs:        append([]string(nil), d.ExtraArgs...),
		Modes:            append([]string(nil), d.Modes...),
		DefaultMode:      d.DefaultMode,
		Models:           modelsCopy,
		DefaultModel:     d.DefaultModel,
		ReasoningEfforts: append([]string(nil), d.ReasoningEfforts...),
		DefaultEffort:    d.DefaultEffort,
	}
}

// DetectWithPolicy discovers all built-in Agent CLIs and custom entries from
// policy, searching both PATH and standard per-platform user bin directories.
func DetectWithPolicy(ctx context.Context, policy Policy) []DetectedAgent {
	searchDirs := candidateSearchDirs()
	return detectWithSearchDirsFor(ctx, policy, searchDirs, runtime.GOOS, nil)
}

type versionProber func(ctx context.Context, binPath string) (string, bool)

func detectWithSearchDirs(ctx context.Context, policy Policy, searchDirs []string, prober versionProber) []DetectedAgent {
	return detectWithSearchDirsFor(ctx, policy, searchDirs, runtime.GOOS, prober)
}

func detectWithSearchDirsFor(ctx context.Context, policy Policy, searchDirs []string, goos string, prober versionProber) []DetectedAgent {
	if ctx == nil {
		ctx = context.Background()
	}
	probeCapabilities := false
	if prober == nil {
		probeCapabilities = true
		prober = func(c context.Context, binPath string) (string, bool) {
			return probeRawBinaryVersionInDirs(c, binPath, searchDirs)
		}
	}
	policy = normalizePolicy(policy)

	// Collect built-ins plus custom agents from policy.
	type task struct {
		idx     int
		builtIn *builtInSpec
		cfg     *AgentConfig
	}
	tasks := make([]task, 0, len(builtInSpecs)+len(policy.Agents))
	for i := range builtInSpecs {
		spec := builtInSpecs[i]
		var override *AgentConfig
		if cfg, ok := policy.FindAgentConfig(spec.ID); ok {
			copied := cfg
			override = &copied
		}
		tasks = append(tasks, task{idx: len(tasks), builtIn: &spec, cfg: override})
	}
	for i := range policy.Agents {
		cfg := policy.Agents[i]
		if cfg.Kind != KindCustom && isBuiltInKind(cfg.ID) {
			continue
		}
		copied := cfg
		tasks = append(tasks, task{idx: len(tasks), cfg: &copied})
	}

	results := make([]DetectedAgent, len(tasks))
	var wg sync.WaitGroup
	for _, tk := range tasks {
		wg.Add(1)
		go func(tk task) {
			defer wg.Done()
			if tk.builtIn != nil {
				results[tk.idx] = detectBuiltIn(ctx, *tk.builtIn, tk.cfg, searchDirs, goos, prober, probeCapabilities)
			} else if tk.cfg != nil {
				results[tk.idx] = detectCustom(ctx, *tk.cfg, searchDirs, goos, prober)
			}
		}(tk)
	}
	wg.Wait()
	return results
}

func detectBuiltIn(ctx context.Context, spec builtInSpec, cfg *AgentConfig, searchDirs []string, goos string, prober versionProber, probeCapabilities bool) DetectedAgent {
	agent := DetectedAgent{
		ID:             spec.ID,
		Name:           spec.Name,
		Kind:           spec.ID,
		SupportsStream: spec.SupportsStream,
		SupportsPTY:    spec.SupportsPTY,
		SupportsACP:    spec.SupportsACP,
		SupportsImages: spec.SupportsImages,
		InstallHint:    spec.InstallHint,
		Modes:          append([]string(nil), spec.Modes...),
		DefaultMode:    spec.DefaultMode,
	}
	explicitPath := ""
	if cfg != nil {
		if cfg.Name != "" {
			agent.Name = cfg.Name
		}
		if cfg.DefaultMode != "" {
			agent.DefaultMode = cfg.DefaultMode
		}
		agent.DefaultModel = cfg.DefaultModel
		agent.ExtraArgs = append([]string(nil), cfg.ExtraArgs...)
		explicitPath = strings.TrimSpace(cfg.BinaryPath)
	}

	var candidates []string
	if explicitPath != "" {
		if isExecutableFile(explicitPath, goos) {
			candidates = []string{explicitPath}
		} else if spec.ID == KindCodex && isStaleWindowsCodexAppxPath(explicitPath) {
			candidates = mergeUniqueCandidates(
				codexExplicitEnvCandidates(codexCLIPathEnv(), goos),
				findBinaryCandidates(spec.BinaryName, searchDirs, goos),
				goos,
			)
		} else {
			candidates = []string{explicitPath}
		}
	} else {
		found := findBinaryCandidates(spec.BinaryName, searchDirs, goos)
		for _, alt := range spec.AltBinaryNames {
			found = mergeUniqueCandidates(found, findBinaryCandidates(alt, searchDirs, goos), goos)
		}
		if spec.ID == KindCodex {
			candidates = mergeUniqueCandidates(
				codexExplicitEnvCandidates(codexCLIPathEnv(), goos),
				found,
				goos,
			)
		} else {
			candidates = found
		}
	}

	var firstFailedPath string
	var firstFailureReason string
	for _, cand := range candidates {
		if !isExecutableFile(cand, goos) {
			continue
		}
		if explicitPath == "" && isCandidatePathExcludedForBuiltIn(spec, cand, goos) {
			continue
		}
		if goos == "windows" {
			if err := validateWindowsCandidateExecutable(cand, searchDirs); err != nil {
				if !errors.Is(err, ErrWindowsGUIBinary) || explicitPath != "" {
					if firstFailedPath == "" {
						firstFailedPath = cand
					}
					if firstFailureReason == "" {
						firstFailureReason = err.Error()
					}
				}
				continue
			}
		}
		verOrReason, ok := prober(ctx, cand)
		if ok {
			if explicitPath == "" && !isVersionCompatibleWithBuiltIn(spec, cand, verOrReason, goos) {
				continue
			}
			baseName := candidateBaseNameNoExt(cand, goos)
			var preprobedHelp string
			if probeCapabilities && explicitPath == "" && needsCollisionHelpValidation(spec, baseName) {
				helpCtx, helpCancel := context.WithTimeout(ctx, discoveryCapsProbeSubBudget)
				helpText, helpOK := probeCollisionHelpText(helpCtx, goos, cand, searchDirs)
				helpCancel()
				if !helpOK || !isHelpCompatibleWithBuiltIn(spec.ID, baseName, helpText) {
					continue
				}
				preprobedHelp = helpText
			}
			agent.BinaryPath = cand
			agent.Version = cleanVersionLine(verOrReason)
			agent.Available = true
			agent.StatusReason = ""
			if probeCapabilities && spec.ID == KindCodex {
				// Bound discovery-time capability probing so a slow cold binary
				// never starves validateAgentSessionRequest (5s) / sendAgentCatalog (6s);
				// Runner lazily re-probes via ensureAgentCapabilitiesForRequest on run.
				capCtx, capCancel := context.WithTimeout(ctx, discoveryCapsProbeSubBudget)
				caps := probeAgentCapabilitiesInDirs(capCtx, spec.ID, cand, searchDirs, goos)
				capCancel()
				if caps.Probed {
					ApplyCLICapabilities(&agent, caps)
				}
			} else if preprobedHelp != "" && spec.ID != KindDeepSeek {
				caps := ParseCLICapabilitiesFromHelp(spec.ID, preprobedHelp)
				ApplyCLICapabilities(&agent, caps)
			}
			break
		}
		if firstFailedPath == "" {
			firstFailedPath = cand
		}
		if firstFailureReason == "" && strings.TrimSpace(verOrReason) != "" {
			firstFailureReason = verOrReason
		}
	}
	if !agent.Available {
		if firstFailedPath != "" {
			agent.BinaryPath = firstFailedPath
			agent.StatusReason = formatProbeStatusReason(firstFailureReason)
		} else if explicitPath != "" {
			agent.BinaryPath = explicitPath
			agent.StatusReason = "Configured binary not found or not executable"
		} else {
			agent.StatusReason = "Not found in PATH"
		}
	}

	if cfg != nil {
		agent.Enabled = cfg.Enabled
		agent.DisabledByPolicy = !cfg.Enabled
	} else {
		// Built-in agents default to enabled when present on the host until
		// explicitly toggled off in policy.Agents.
		agent.Enabled = agent.Available
	}
	if agent.DisabledByPolicy && agent.Available {
		agent.StatusReason = "Disabled in host settings"
	}
	return agent
}

func detectCustom(ctx context.Context, cfg AgentConfig, searchDirs []string, goos string, prober versionProber) DetectedAgent {
	mode := cfg.CustomMode
	if mode == "" {
		mode = CustomModePTYOnly
	}
	name := cfg.Name
	if name == "" {
		name = cfg.ID
	}
	customDefaultMode := strings.TrimSpace(cfg.DefaultMode)
	if customDefaultMode == "" {
		customDefaultMode = ModeAsk
	}
	agent := DetectedAgent{
		ID:               cfg.ID,
		Name:             name,
		Kind:             KindCustom,
		BinaryPath:       cfg.BinaryPath,
		Enabled:          cfg.Enabled,
		DisabledByPolicy: !cfg.Enabled,
		SupportsStream:   mode == CustomModePromptFlag || mode == CustomModeACP,
		SupportsPTY:      true,
		SupportsACP:      mode == CustomModeACP,
		Modes:            UnifiedAgentModes(),
		DefaultMode:      customDefaultMode,
		DefaultModel:     cfg.DefaultModel,
		Custom:           true,
		CustomMode:       mode,
		PromptArgs:       append([]string(nil), cfg.PromptArgs...),
		PTYArgs:          append([]string(nil), cfg.PTYArgs...),
		ACPArgs:          append([]string(nil), cfg.ACPArgs...),
		ExtraArgs:        append([]string(nil), cfg.ExtraArgs...),
	}
	if cfg.BinaryPath != "" && filepath.IsAbs(cfg.BinaryPath) && isExecutableFile(cfg.BinaryPath, goos) {
		if goos == "windows" {
			if err := validateWindowsCandidateExecutable(cfg.BinaryPath, searchDirs); err != nil {
				agent.StatusReason = formatProbeStatusReason(err.Error())
				return agent
			}
		}
		agent.Available = true
		if ver, ok := prober(ctx, cfg.BinaryPath); ok {
			agent.Version = cleanVersionLine(ver)
		}
		if agent.DisabledByPolicy {
			agent.StatusReason = "Disabled in host settings"
		}
	} else {
		agent.StatusReason = "Configured binary not found or not executable"
	}
	return agent
}

func findBinaryCandidates(name string, searchDirs []string, goos string) []string {
	exts := []string{""}
	if goos == "windows" {
		exts = []string{".exe", ".com", ".cmd", ".bat"}
	}
	seen := make(map[string]struct{})
	var out []string
	for _, dir := range searchDirs {
		for _, ext := range exts {
			cand := filepath.Join(dir, name+ext)
			key := cand
			if goos == "windows" {
				key = strings.ToLower(cand)
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			if isExecutableFile(cand, goos) {
				out = append(out, cand)
			}
		}
	}
	return out
}

func isExecutableFile(path, goos string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if goos == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

func candidateBaseNameNoExt(candPath, goos string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(candPath), `\`, `/`)
	base := norm
	if idx := strings.LastIndexByte(norm, '/'); idx >= 0 {
		base = norm[idx+1:]
	}
	base = strings.ToLower(base)
	if goos == "windows" {
		for _, ext := range []string{".exe", ".com", ".cmd", ".bat"} {
			if strings.HasSuffix(base, ext) {
				base = strings.TrimSuffix(base, ext)
				break
			}
		}
	}
	return base
}

var cursorGenericAgentExcludedDirs = map[string]struct{}{
	".grok":     {},
	"grok":      {},
	".dsh":      {},
	"dsh":       {},
	"datadog":   {},
	"grafana":   {},
	"zabbix":    {},
	"puppet":    {},
	"buildkite": {},
	"teamcity":  {},
	"consul":    {},
	"vault":     {},
	"newrelic":  {},
	"elastic":   {},
	"gnupg":     {},
	"openssh":   {},
}

var cursorGenericAgentExcludedVersionBrands = map[string]struct{}{
	"grok":        {},
	"datadog":     {},
	"grafana":     {},
	"zabbix":      {},
	"puppet":      {},
	"buildkite":   {},
	"teamcity":    {},
	"consul":      {},
	"vault":       {},
	"newrelic":    {},
	"elastic":     {},
	"ssh":         {},
	"gpg":         {},
	"ssh-agent":   {},
	"gpg-agent":   {},
	"codex":       {},
	"codex-cli":   {},
	"claude":      {},
	"gemini":      {},
	"opencode":    {},
	"copilot":     {},
	"kimi":        {},
	"qwen":        {},
	"aider":       {},
	"kiro":        {},
	"goose":       {},
	"antigravity": {},
	"agy":         {},
}

// isCandidatePathExcludedForBuiltIn prevents generic fallback aliases (such as
// Cursor Agent's fallback binary name "agent") from hijacking unrelated CLIs
// installed in other tools' directories (e.g. ~/.grok/bin/agent.exe).
func isCandidatePathExcludedForBuiltIn(spec builtInSpec, candPath, goos string) bool {
	if spec.ID != KindCursor || candidateBaseNameNoExt(candPath, goos) != "agent" {
		return false
	}
	paths := []string{candPath}
	if resolved, err := filepath.EvalSymlinks(candPath); err == nil && resolved != "" && resolved != candPath {
		paths = append(paths, resolved)
	}
	for _, p := range paths {
		norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p), `\`, `/`))
		segs := strings.Split(norm, "/")
		if len(segs) <= 1 {
			continue
		}
		// Inspect only the binary's immediate parent (and the parent of a trailing
		// bin/shims/scripts folder) so an unrelated ancestor such as C:\Users\grok\...
		// never excludes a genuine Cursor Agent binary under .local/bin/agent.
		parent := segs[len(segs)-2]
		if _, blocked := cursorGenericAgentExcludedDirs[parent]; blocked {
			return true
		}
		if len(segs) >= 3 && (parent == "bin" || parent == "shims" || parent == "scripts") {
			if _, blocked := cursorGenericAgentExcludedDirs[segs[len(segs)-3]]; blocked {
				return true
			}
		}
	}
	return false
}

func isHexCommitString(s string) bool {
	if len(s) < 7 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// isElectronIDE3LineVersionOutput detects VS Code / Kiro / Electron IDE
// `--version` output consisting of `<semver>\n<commit-hash>\n<arch>`.
func isElectronIDE3LineVersionOutput(raw string) bool {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if trimmed := strings.TrimSpace(l); trimmed != "" {
			lines = append(lines, trimmed)
			if len(lines) > 4 {
				return false
			}
		}
	}
	if len(lines) != 3 {
		return false
	}
	v0 := strings.TrimPrefix(strings.ToLower(lines[0]), "v")
	if len(v0) == 0 || v0[0] < '0' || v0[0] > '9' || !strings.Contains(v0, ".") {
		return false
	}
	if !isHexCommitString(lines[1]) {
		return false
	}
	switch strings.ToLower(lines[2]) {
	case "x64", "arm64", "ia32", "x86_64", "aarch64", "arm", "universal":
		return true
	default:
		return false
	}
}

// isCursorDateCommitVersion recognizes Cursor Agent CLI's date-stamped build
// version format `YYYY.MM.DD-<hex>` (e.g. `2026.02.15-9f8a7c1`).
func isCursorDateCommitVersion(lower string) bool {
	firstLine := strings.TrimSpace(cleanVersionLine(lower))
	datePart, hashPart, ok := strings.Cut(firstLine, "-")
	if !ok || len(datePart) != 10 || datePart[4] != '.' || datePart[7] != '.' {
		return false
	}
	for i, ch := range datePart {
		if i == 4 || i == 7 {
			continue
		}
		if ch < '0' || ch > '9' {
			return false
		}
	}
	if idx := strings.IndexAny(hashPart, " \t("); idx > 0 {
		hashPart = hashPart[:idx]
	}
	return isHexCommitString(hashPart)
}

func needsCollisionHelpValidation(spec builtInSpec, baseName string) bool {
	switch spec.ID {
	case KindGoose:
		return baseName == "goose"
	case KindDeepSeek:
		return baseName == "dsh"
	case KindKiro:
		return baseName == "kiro"
	case KindCursor:
		return baseName == "agent"
	default:
		return false
	}
}

func probeCollisionHelpText(ctx context.Context, goos, binPath string, searchDirs []string) (string, bool) {
	return probeBinaryHelpWithPolicy(
		ctx,
		goos,
		binPath,
		[]string{"--help"},
		searchDirs,
		winlock.IsRunningAsSystem(),
		func(c context.Context, execBin string, execArgs []string) (string, bool) {
			return probeCommandOutputDirectWithDirs(c, execBin, execArgs, searchDirs, maxHelpProbeBytes)
		},
		func(c context.Context, execBin string, execArgs []string) (string, bool) {
			return probeCommandOutputAsConsoleUser(c, execBin, execArgs, maxHelpProbeBytes)
		},
	)
}

func containsAnySubstring(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}

// isHelpCompatibleWithBuiltIn enforces positive/negative `--help` signature
// checks for collision-prone binary names (goose, dsh, kiro, agent).
func isHelpCompatibleWithBuiltIn(kind, baseName, helpText string) bool {
	lower := strings.ToLower(strings.TrimSpace(helpText))
	if lower == "" {
		return false
	}
	switch kind {
	case KindGoose:
		if containsAnySubstring(lower, "pressly", "dbstring", "database migration", "up-by-one", "[sql|go]", "driver dbstring") {
			return false
		}
		return containsAnySubstring(lower, "session", "acp", "mcp", "configure", "agent", "recipe", "schedule")
	case KindDeepSeek:
		if containsAnySubstring(lower, "dancer's shell", "dancer", "distributed shell", "remoteshell", "--machine-file", "machine-list") {
			return false
		}
		return containsAnySubstring(lower, "deepseek", "harness", "--prompt", "--model", "--resume", "--json", "headless")
	case KindKiro:
		if baseName == "kiro" {
			if containsAnySubstring(lower, "--install-extension", "--list-extensions", "--disable-extensions", "--reuse-window", "--new-window") {
				return false
			}
			return containsAnySubstring(lower, "kiro-cli", "acp", "chat", "agent", "--prompt", "mcp")
		}
	case KindCursor:
		if baseName == "agent" {
			return strings.Contains(lower, "cursor")
		}
	}
	return true
}

// isVersionCompatibleWithBuiltIn rejects collision-prone or generic-alias
// binaries whose --version output belongs to an unrelated product (e.g.
// pressly/goose SQL migrations, Dancer's shell dsh, Kiro Electron IDE 3-line
// output, or non-Cursor `agent` binaries).
func isVersionCompatibleWithBuiltIn(spec builtInSpec, candPath, versionOutput, goos string) bool {
	rawTrimmed := strings.TrimSpace(versionOutput)
	lower := strings.ToLower(rawTrimmed)
	base := candidateBaseNameNoExt(candPath, goos)

	switch spec.ID {
	case KindGoose:
		if lower == "" {
			return false
		}
		if containsAnySubstring(lower, "pressly", "goose version:", "database migration", "sql migration", "dbstring") {
			return false
		}
		return true
	case KindDeepSeek:
		if lower == "" {
			return false
		}
		if containsAnySubstring(lower, "dancer's shell", "dancer", "distributed shell", "uekawa", "remoteshell") {
			return false
		}
		return true
	case KindKiro:
		if base == "kiro" {
			if lower == "" || isElectronIDE3LineVersionOutput(rawTrimmed) {
				return false
			}
			if containsAnySubstring(lower, "electron", "visual studio", "--install-extension", "--list-extensions") {
				return false
			}
		}
		return true
	case KindCursor:
		if base != "agent" {
			return true
		}
		if lower == "" || isElectronIDE3LineVersionOutput(rawTrimmed) {
			return false
		}
		if strings.Contains(lower, "cursor") {
			return true
		}
		tokens := strings.FieldsFunc(lower, func(r rune) bool {
			return unicode.IsSpace(r) || r == '(' || r == ')' || r == '[' || r == ']' || r == '/' || r == ':' || r == ',' || r == '-' || r == '_'
		})
		for _, tok := range tokens {
			if _, blocked := cursorGenericAgentExcludedVersionBrands[tok]; blocked {
				return false
			}
		}
		// Require positive Cursor identity ("cursor" handled above, or Cursor's
		// date-commit stamp YYYY.MM.DD-<hex>).
		return isCursorDateCommitVersion(lower)
	default:
		return true
	}
}

type versionExecFunc func(ctx context.Context, execBin string, execArgs []string) (string, bool)

func probeRawBinaryVersionInDirs(ctx context.Context, binPath string, searchDirs []string) (string, bool) {
	return probeBinaryVersionWithPolicy(
		ctx,
		runtime.GOOS,
		binPath,
		searchDirs,
		winlock.IsRunningAsSystem(),
		func(c context.Context, execBin string, execArgs []string) (string, bool) {
			return probeCommandOutputDirectWithDirs(c, execBin, execArgs, searchDirs, maxVersionProbeBytes)
		},
		func(c context.Context, execBin string, execArgs []string) (string, bool) {
			return probeCommandOutputAsConsoleUser(c, execBin, execArgs, maxVersionProbeBytes)
		},
	)
}

func probeBinaryVersionInDirs(ctx context.Context, binPath string, searchDirs []string) (string, bool) {
	return probeBinaryVersionWithPolicy(
		ctx,
		runtime.GOOS,
		binPath,
		searchDirs,
		winlock.IsRunningAsSystem(),
		func(c context.Context, execBin string, execArgs []string) (string, bool) {
			return probeVersionDirectWithDirs(c, execBin, execArgs, searchDirs)
		},
		probeVersionAsConsoleUser,
	)
}

// probeBinaryVersionWithPolicy enforces the LocalSystem security invariant:
// when running as NT AUTHORITY\SYSTEM on Windows, --version probes MUST execute
// under the active console user's token (or be skipped if none exists) and MUST
// NEVER execute user-writable binaries under the SYSTEM token.
func probeBinaryVersionWithPolicy(
	ctx context.Context,
	goos string,
	binPath string,
	searchDirs []string,
	isSystem bool,
	directExec versionExecFunc,
	consoleUserExec versionExecFunc,
) (string, bool) {
	execBin, execArgs, err := resolveLaunchTarget(goos, binPath, []string{"--version"}, searchDirs)
	if err != nil {
		return sanitizeProbeFailure("", "", nil, err), false
	}
	probeCtx, cancel := context.WithTimeout(ctx, versionProbeTimeout)
	defer cancel()
	if isSystem {
		if consoleUserExec == nil {
			return "", false
		}
		return consoleUserExec(probeCtx, execBin, execArgs)
	}
	if directExec == nil {
		return "", false
	}
	return directExec(probeCtx, execBin, execArgs)
}

func cleanVersionLine(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" {
			continue
		}
		var b strings.Builder
		for _, r := range line {
			if unicode.IsPrint(r) && !unicode.IsControl(r) {
				b.WriteRune(r)
			}
			if b.Len() >= maxVersionLineBytes {
				break
			}
		}
		if s := strings.TrimSpace(b.String()); s != "" {
			return s
		}
	}
	return ""
}

type limitedBuffer struct {
	buf *bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	remaining := l.max - l.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			l.buf.Write(p[:remaining])
		} else {
			l.buf.Write(p)
		}
	}
	return len(p), nil
}
