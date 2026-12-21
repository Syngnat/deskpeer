package agentcli

import (
	"bytes"
	"context"
	"fmt"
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
	versionProbeTimeout  = 2 * time.Second
	discoveryCacheTTL    = 30 * time.Second
	maxVersionLineBytes  = 80
	maxVersionProbeBytes = 4096
)

type builtInSpec struct {
	ID             string
	Name           string
	BinaryName     string
	SupportsStream bool
	SupportsPTY    bool
	Modes          []string
	DefaultMode    string
}

var builtInSpecs = []builtInSpec{
	{
		ID:             KindAgy,
		Name:           "Antigravity CLI",
		BinaryName:     "agy",
		SupportsStream: true,
		SupportsPTY:    true,
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindCodex,
		Name:           "OpenAI Codex CLI",
		BinaryName:     "codex",
		SupportsStream: true,
		SupportsPTY:    true,
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindClaude,
		Name:           "Claude Code CLI",
		BinaryName:     "claude",
		SupportsStream: true,
		SupportsPTY:    true,
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindDeepSeek,
		Name:           "DeepSeek Harness",
		BinaryName:     "dsh",
		SupportsStream: true,
		SupportsPTY:    true,
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindGrok,
		Name:           "Grok Build",
		BinaryName:     "grok",
		SupportsStream: true,
		SupportsPTY:    true,
		Modes:          UnifiedAgentModes(),
		DefaultMode:    ModeAsk,
	},
	{
		ID:             KindGemini,
		Name:           "Gemini CLI",
		BinaryName:     "gemini",
		SupportsStream: true,
		SupportsPTY:    true,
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
		Modes:            append([]string(nil), d.Modes...),
		DefaultMode:      d.DefaultMode,
		Models:           modelsCopy,
		DefaultModel:     d.DefaultModel,
		ReasoningEfforts: append([]string(nil), d.ReasoningEfforts...),
		DefaultEffort:    d.DefaultEffort,
	}
}

type discoveryCacheEntry struct {
	key       string
	fetchedAt time.Time
	agents    []DetectedAgent
}

type detectFlight struct {
	key  string
	gen  uint64
	done chan struct{}
	res  []DetectedAgent
}

var (
	discoveryCacheMu   sync.Mutex
	discoveryCache     discoveryCacheEntry
	discoveryCacheGen  uint64
	discoveryInFlight  map[string]*detectFlight
	detectWithPolicyFn = DetectWithPolicy
)

// ClearDetectionCache invalidates the cached agent detection result.
func ClearDetectionCache() {
	discoveryCacheMu.Lock()
	discoveryCacheGen++
	discoveryCache = discoveryCacheEntry{}
	discoveryInFlight = nil
	discoveryCacheMu.Unlock()
	ClearCapabilitiesCache()
	ClearModelsCache()
}

// InvalidateDetectCache invalidates the cached agent detection result so the
// next DetectCached call performs a fresh scan.
func InvalidateDetectCache() {
	ClearDetectionCache()
}

// Detect discovers built-in Agent CLIs using DefaultPolicy.
func Detect(ctx context.Context) []DetectedAgent {
	return DetectWithPolicy(ctx, DefaultPolicy())
}

// DetectCached returns a cached detection result when fresh and matching
// policy, coalesces concurrent in-flight scans for the same policy via
// singleflight, or runs a fresh scan when forceRefresh is true or expired.
func DetectCached(ctx context.Context, policy Policy, forceRefresh bool) []DetectedAgent {
	if ctx == nil {
		ctx = context.Background()
	}
	key := detectionCacheKey(policy)

	discoveryCacheMu.Lock()
	if forceRefresh {
		discoveryCacheGen++
		discoveryCache = discoveryCacheEntry{}
		if discoveryInFlight != nil {
			delete(discoveryInFlight, key)
		}
	} else if discoveryCache.key == key && time.Since(discoveryCache.fetchedAt) < discoveryCacheTTL && discoveryCache.agents != nil {
		out := cloneDetectedAgents(discoveryCache.agents)
		discoveryCacheMu.Unlock()
		return out
	}

	if existing := discoveryInFlight[key]; existing != nil {
		discoveryCacheMu.Unlock()
		select {
		case <-existing.done:
			return cloneDetectedAgents(existing.res)
		case <-ctx.Done():
			return nil
		}
	}
	if ctx.Err() != nil {
		discoveryCacheMu.Unlock()
		return nil
	}

	flight := &detectFlight{
		key:  key,
		gen:  discoveryCacheGen,
		done: make(chan struct{}),
	}
	if discoveryInFlight == nil {
		discoveryInFlight = make(map[string]*detectFlight)
	}
	discoveryInFlight[key] = flight
	scanFn := detectWithPolicyFn
	discoveryCacheMu.Unlock()

	// Run the shared scan with a detached bounded context so cancelling one
	// caller does not abort sibling waiters coalesced onto the same flight.
	scanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	go func() {
		defer cancel()
		agents := scanFn(scanCtx, policy)
		discoveryCacheMu.Lock()
		if discoveryInFlight != nil && discoveryInFlight[key] == flight {
			delete(discoveryInFlight, key)
		}
		flight.res = cloneDetectedAgents(agents)
		skipCache := false
		if winlock.IsRunningAsSystem() {
			if _, homeErr := winlock.ActiveConsoleUserHomeDir(); homeErr != nil {
				skipCache = true
			}
		}
		if !skipCache && discoveryCacheGen == flight.gen {
			discoveryCache = discoveryCacheEntry{
				key:       key,
				fetchedAt: time.Now(),
				agents:    cloneDetectedAgents(agents),
			}
		}
		close(flight.done)
		discoveryCacheMu.Unlock()
	}()

	select {
	case <-flight.done:
		return cloneDetectedAgents(flight.res)
	case <-ctx.Done():
		return nil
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
			return probeBinaryVersionInDirs(c, binPath, searchDirs)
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
		candidates = []string{explicitPath}
	} else {
		candidates = findBinaryCandidates(spec.BinaryName, searchDirs, goos)
	}

	var firstFailedPath string
	var firstFailureReason string
	for _, cand := range candidates {
		if !isExecutableFile(cand, goos) {
			continue
		}
		if goos == "windows" && isWindowsBatchExt(cand) {
			if _, _, err := ResolveWindowsNpmShim(cand, searchDirs); err != nil {
				if firstFailedPath == "" {
					firstFailedPath = cand
				}
				if firstFailureReason == "" {
					firstFailureReason = err.Error()
				}
				continue
			}
		}
		verOrReason, ok := prober(ctx, cand)
		if ok {
			agent.BinaryPath = cand
			agent.Version = verOrReason
			agent.Available = true
			agent.StatusReason = ""
			if probeCapabilities && spec.ID == KindCodex {
				if caps := probeAgentCapabilitiesInDirs(ctx, spec.ID, cand, searchDirs, goos); caps.Probed {
					ApplyCLICapabilities(&agent, caps)
				}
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
		SupportsStream:   mode == CustomModePromptFlag,
		SupportsPTY:      true,
		Modes:            UnifiedAgentModes(),
		DefaultMode:      customDefaultMode,
		DefaultModel:     cfg.DefaultModel,
		Custom:           true,
		CustomMode:       mode,
		PromptArgs:       append([]string(nil), cfg.PromptArgs...),
		PTYArgs:          append([]string(nil), cfg.PTYArgs...),
		ExtraArgs:        append([]string(nil), cfg.ExtraArgs...),
	}
	if cfg.BinaryPath != "" && filepath.IsAbs(cfg.BinaryPath) && isExecutableFile(cfg.BinaryPath, goos) {
		if goos == "windows" && isWindowsBatchExt(cfg.BinaryPath) {
			if _, _, err := ResolveWindowsNpmShim(cfg.BinaryPath, searchDirs); err != nil {
				agent.StatusReason = formatProbeStatusReason(err.Error())
				return agent
			}
		}
		agent.Available = true
		if ver, ok := prober(ctx, cfg.BinaryPath); ok {
			agent.Version = ver
		}
		if agent.DisabledByPolicy {
			agent.StatusReason = "Disabled in host settings"
		}
	} else {
		agent.StatusReason = "Configured binary not found or not executable"
	}
	return agent
}

// EnabledAvailableAgents filters detected agents down to those that are both
// enabled by policy and available on disk.
func EnabledAvailableAgents(detected []DetectedAgent) []DetectedAgent {
	out := make([]DetectedAgent, 0, len(detected))
	for _, a := range detected {
		if a.Enabled && a.Available && strings.TrimSpace(a.BinaryPath) != "" {
			out = append(out, a)
		}
	}
	return out
}

// ResolveEnabledAgent looks up agentID among enabled and available agents.
func ResolveEnabledAgent(detected []DetectedAgent, agentID string) (DetectedAgent, error) {
	needle := strings.ToLower(strings.TrimSpace(agentID))
	if needle == "" {
		return DetectedAgent{}, fmt.Errorf("%w: agent_id is required", ErrAgentNotAllowed)
	}
	for _, a := range detected {
		if strings.ToLower(strings.TrimSpace(a.ID)) == needle {
			if !a.Enabled {
				return DetectedAgent{}, fmt.Errorf("%w: %s is disabled", ErrAgentNotAllowed, a.ID)
			}
			if !a.Available || strings.TrimSpace(a.BinaryPath) == "" {
				return DetectedAgent{}, fmt.Errorf("%w: %s is not installed on this host", ErrAgentNotAllowed, a.ID)
			}
			return a, nil
		}
	}
	return DetectedAgent{}, fmt.Errorf("%w: unknown agent %q", ErrAgentNotAllowed, agentID)
}

// BuildCatalog builds the wire AgentCatalog payload containing all detected
// agents (enabled+available first, then disabled-installed, then unavailable
// with StatusReason populated), valid allowed roots, defaults (pointing ONLY to
// an enabled+available agent), and filtered recent local sessions.
func BuildCatalog(policy Policy, detected []DetectedAgent, history []protocol.AgentHistoryItem) protocol.AgentCatalog {
	var selectable []protocol.AgentDescriptor
	var disabledInstalled []protocol.AgentDescriptor
	var unavailable []protocol.AgentDescriptor
	for _, a := range detected {
		desc := a.ToDescriptor()
		switch {
		case a.Enabled && a.Available && strings.TrimSpace(a.BinaryPath) != "":
			selectable = append(selectable, desc)
		case a.Available && !a.Enabled:
			disabledInstalled = append(disabledInstalled, desc)
		default:
			unavailable = append(unavailable, desc)
		}
	}
	descriptors := make([]protocol.AgentDescriptor, 0, len(detected))
	descriptors = append(descriptors, selectable...)
	descriptors = append(descriptors, disabledInstalled...)
	descriptors = append(descriptors, unavailable...)

	validRoots := make([]string, 0, len(policy.AllowedRoots))
	seenRoot := make(map[string]struct{}, len(policy.AllowedRoots))
	for _, root := range policy.AllowedRoots {
		realRoot, err := ValidateWorkspaceDir(root, policy.AllowedRoots)
		if err != nil {
			continue
		}
		key := pathDedupKey(realRoot)
		if _, dup := seenRoot[key]; dup {
			continue
		}
		seenRoot[key] = struct{}{}
		validRoots = append(validRoots, realRoot)
	}
	defaultAgent := ""
	if len(selectable) > 0 {
		defaultAgent = selectable[0].ID
	}
	defaultCwd := ""
	if len(validRoots) > 0 {
		defaultCwd = validRoots[0]
	}
	return protocol.AgentCatalog{
		Agents:         descriptors,
		AllowedRoots:   validRoots,
		DefaultAgentID: defaultAgent,
		DefaultCwd:     defaultCwd,
		RecentSessions: FilterHistoryForRoots(history, validRoots),
	}
}

// FilterDiscoveredWorkspaces filters discovered workspaces for catalog export.
// When includeUnallowed is false (external guests or untrusted sessions),
// unallowed host directories are strictly stripped so host paths never leak.
func FilterDiscoveredWorkspaces(workspaces []protocol.AgentDiscoveredWorkspace, includeUnallowed bool) []protocol.AgentDiscoveredWorkspace {
	if len(workspaces) == 0 {
		return nil
	}
	out := make([]protocol.AgentDiscoveredWorkspace, 0, len(workspaces))
	for _, ws := range workspaces {
		if !includeUnallowed && !ws.Allowed {
			continue
		}
		cp := ws
		cp.AgentIDs = append([]string(nil), ws.AgentIDs...)
		out = append(out, cp)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// BuildCatalogWithWorkspaces builds an AgentCatalog and populates
// DiscoveredWorkspaces (strictly hiding unallowed paths when includeUnallowed
// is false) and CanManageRoots.
func BuildCatalogWithWorkspaces(
	policy Policy,
	detected []DetectedAgent,
	history []protocol.AgentHistoryItem,
	discovered []protocol.AgentDiscoveredWorkspace,
	includeUnallowed bool,
	canManageRoots bool,
) protocol.AgentCatalog {
	cat := BuildCatalog(policy, detected, history)
	cat.DiscoveredWorkspaces = FilterDiscoveredWorkspaces(discovered, includeUnallowed)
	cat.CanManageRoots = canManageRoots && includeUnallowed
	return cat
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

type versionExecFunc func(ctx context.Context, execBin string, execArgs []string) (string, bool)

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

func detectionCacheKey(p Policy) string {
	var b strings.Builder
	fmt.Fprintf(&b, "v=%d|u=%d|", p.Version, p.UpdatedAt)
	for _, a := range p.Agents {
		fmt.Fprintf(&b, "%s:%s:%s:%t:%s:%s:%s:%s:%q:%q:%q;",
			a.ID, a.Name, a.Kind, a.Enabled, a.BinaryPath, a.CustomMode,
			a.DefaultMode, a.DefaultModel, a.PromptArgs, a.PTYArgs, a.ExtraArgs,
		)
	}
	return b.String()
}

func cloneDetectedAgents(in []DetectedAgent) []DetectedAgent {
	out := make([]DetectedAgent, len(in))
	for i, a := range in {
		a.Modes = append([]string(nil), a.Modes...)
		if len(a.Models) > 0 {
			modelsCopy := make([]protocol.AgentModelOption, len(a.Models))
			for j, m := range a.Models {
				m.SupportedEfforts = append([]string(nil), m.SupportedEfforts...)
				modelsCopy[j] = m
			}
			a.Models = modelsCopy
		}
		a.ReasoningEfforts = append([]string(nil), a.ReasoningEfforts...)
		if len(a.ModelEffortVariants) > 0 {
			variantsCopy := make(map[string]string, len(a.ModelEffortVariants))
			for k, v := range a.ModelEffortVariants {
				variantsCopy[k] = v
			}
			a.ModelEffortVariants = variantsCopy
		}
		a.PromptArgs = append([]string(nil), a.PromptArgs...)
		a.PTYArgs = append([]string(nil), a.PTYArgs...)
		a.ExtraArgs = append([]string(nil), a.ExtraArgs...)
		out[i] = a
	}
	return out
}
