package agentcli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func createFakeExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		name += ".exe"
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho v1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiscoveryFindsBinariesAndHonorsPolicyOverrides(t *testing.T) {
	t.Setenv("CODEX_CLI_PATH", "")
	binDir := t.TempDir()
	agyBin := createFakeExecutable(t, binDir, "agy")
	claudeBin := createFakeExecutable(t, binDir, "claude")
	customBin := createFakeExecutable(t, binDir, "my-agent")

	p := DefaultPolicy()
	p.Enabled = true
	if err := p.SetAgentEnabled(KindClaude, false); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertCustomAgent(AgentConfig{
		ID:         "my-agent",
		Name:       "My Agent",
		Enabled:    true,
		BinaryPath: customBin,
		CustomMode: CustomModePromptFlag,
		PromptArgs: []string{"-q", "{{prompt}}"},
	}); err != nil {
		t.Fatal(err)
	}

	prober := func(_ context.Context, binPath string) (string, bool) {
		switch binPath {
		case agyBin:
			return "agy 2.1.0", true
		case claudeBin:
			return "1.0.50 (Claude Code)", true
		case customBin:
			return "my-agent 0.9", true
		default:
			return "", false
		}
	}

	detected := detectWithSearchDirs(context.Background(), p, []string{binDir}, prober)
	byID := make(map[string]DetectedAgent, len(detected))
	for _, a := range detected {
		byID[a.ID] = a
	}

	if got := byID[KindAgy]; !got.Available || !got.Enabled || got.Version != "agy 2.1.0" || got.BinaryPath != agyBin || len(got.Modes) != 3 {
		t.Fatalf("unexpected agy detection: %+v", got)
	}
	if got := byID[KindClaude]; !got.Available || got.Enabled {
		t.Fatalf("claude should be available=true enabled=false (overridden by policy): %+v", got)
	}
	if got := byID[KindCodex]; got.Available || got.Enabled {
		t.Fatalf("codex should be unavailable in isolated search dir: %+v", got)
	}
	if got := byID["my-agent"]; !got.Available || !got.Enabled || !got.Custom || !got.SupportsStream || got.Version != "my-agent 0.9" {
		t.Fatalf("unexpected custom agent detection: %+v", got)
	}

	enabled := EnabledAvailableAgents(detected)
	if len(enabled) != 2 {
		t.Fatalf("EnabledAvailableAgents len = %d, want 2 (%+v)", len(enabled), enabled)
	}
}

func TestExtraSearchDirsUnixNVMSemverAndWindows(t *testing.T) {
	home := t.TempDir()
	for _, ver := range []string{"v9.11.2", "v20.19.0", "v22.2.0", "v22.15.1"} {
		if err := os.MkdirAll(filepath.Join(home, ".nvm", "versions", "node", ver, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	unixDirs := extraSearchDirsFor("darwin", home, "", "")
	unixJoined := strings.Join(unixDirs, "|")
	for _, needle := range []string{
		"fnm", "mise", ".asdf", "pnpm", ".yarn", ".nodenv",
		filepath.Join(home, "bin"),
		filepath.Join(home, "go", "bin"),
		filepath.Join(home, ".gemini", "antigravity", "bin"),
		filepath.Join(home, "Library", "Application Support", "Antigravity", "bin"),
		filepath.Join(home, ".antigravity", "antigravity", "bin"),
		"/Applications/Codex.app/Contents/Resources",
	} {
		if !strings.Contains(unixJoined, needle) {
			t.Fatalf("darwin extra dirs missing %q: %v", needle, unixDirs)
		}
	}
	var nvmOrder []string
	for _, d := range unixDirs {
		if strings.Contains(d, ".nvm") {
			nvmOrder = append(nvmOrder, filepath.Base(filepath.Dir(d)))
		}
	}
	wantOrder := []string{"v22.15.1", "v22.2.0", "v20.19.0", "v9.11.2"}
	if len(nvmOrder) != len(wantOrder) {
		t.Fatalf("nvm dirs = %v, want %v", nvmOrder, wantOrder)
	}
	for i := range wantOrder {
		if nvmOrder[i] != wantOrder[i] {
			t.Fatalf("nvm order[%d] = %q, want %q (full: %v)", i, nvmOrder[i], wantOrder[i], nvmOrder)
		}
	}

	winDirs := extraSearchDirsFor("windows", `C:\Users\Alice`, `C:\Users\Alice\AppData\Local`, `C:\Users\Alice\AppData\Roaming`)
	joined := strings.Join(winDirs, "|")
	for _, needle := range []string{"Programs", "npm", ".local", ".cargo", "scoop", "fnm", "pnpm"} {
		if !strings.Contains(joined, needle) {
			t.Fatalf("windows extra dirs missing %q: %v", needle, winDirs)
		}
	}
}

func TestBuildCatalogIncludesAllAgentsAndProtectsDefaultsAndWorkspaces(t *testing.T) {
	allowed := t.TempDir()
	revoked := t.TempDir()
	p := DefaultPolicy()
	p.Enabled = true
	p.AllowedRoots = []string{allowed}

	detected := []DetectedAgent{
		{ID: KindCodex, Name: "OpenAI Codex CLI", Kind: KindCodex, BinaryPath: "/bin/codex", Available: true, Enabled: false, SupportsStream: true, SupportsPTY: true},
		{ID: KindClaude, Name: "Claude Code CLI", Kind: KindClaude, Available: false, Enabled: false, StatusReason: "Binary check failed: Missing optional dep", SupportsStream: true, SupportsPTY: true},
		{ID: KindAgy, Name: "Antigravity CLI", Kind: KindAgy, BinaryPath: "/bin/agy", Available: true, Enabled: true, SupportsStream: true, SupportsPTY: true, Modes: []string{"accept-edits", "plan", "auto"}, DefaultMode: "accept-edits"},
	}
	history := []protocol.AgentHistoryItem{
		{AgentID: KindAgy, Cwd: allowed, ConversationID: "c-valid", Title: "valid"},
		{AgentID: KindAgy, Cwd: revoked, ConversationID: "c-revoked", Title: "revoked"},
	}
	discovered := []protocol.AgentDiscoveredWorkspace{
		{Path: allowed, AgentIDs: []string{KindAgy}, Allowed: true, SessionCount: 2, LastUsedAt: 200},
		{Path: revoked, AgentIDs: []string{KindClaude}, Allowed: false, SessionCount: 5, LastUsedAt: 300},
	}

	cat := BuildCatalogWithWorkspaces(p, detected, history, discovered, false, true)
	if len(cat.Agents) != 3 {
		t.Fatalf("catalog agents len = %d, want 3: %+v", len(cat.Agents), cat.Agents)
	}
	// Ordering: enabled+available first (agy), disabled-installed next (codex), unavailable last (claude).
	if cat.Agents[0].ID != KindAgy || !cat.Agents[0].Available || cat.Agents[0].Disabled || cat.Agents[0].StatusReason != "" {
		t.Fatalf("unexpected agents[0]: %+v", cat.Agents[0])
	}
	if cat.Agents[1].ID != KindCodex || !cat.Agents[1].Available || !cat.Agents[1].Disabled || cat.Agents[1].StatusReason != "Disabled in host settings" {
		t.Fatalf("unexpected agents[1]: %+v", cat.Agents[1])
	}
	if cat.Agents[2].ID != KindClaude || cat.Agents[2].Available || cat.Agents[2].Disabled || !strings.Contains(cat.Agents[2].StatusReason, "Binary check failed") {
		t.Fatalf("unexpected agents[2]: %+v", cat.Agents[2])
	}
	if cat.DefaultAgentID != KindAgy || cat.DefaultCwd == "" {
		t.Fatalf("catalog defaults missing: %+v", cat)
	}
	if len(cat.RecentSessions) != 1 || cat.RecentSessions[0].ConversationID != "c-valid" {
		t.Fatalf("catalog history should exclude revoked dir: %+v", cat.RecentSessions)
	}
	// Guest mode (includeUnallowed=false) MUST hide unallowed paths and force CanManageRoots=false.
	if cat.CanManageRoots || len(cat.DiscoveredWorkspaces) != 1 || cat.DiscoveredWorkspaces[0].Path != allowed {
		t.Fatalf("guest catalog leaked unallowed workspaces or manage flag: %+v", cat)
	}

	// Owner mode (includeUnallowed=true, canManageRoots=true) exposes both workspaces and management.
	ownerCat := BuildCatalogWithWorkspaces(p, detected, history, discovered, true, true)
	if !ownerCat.CanManageRoots || len(ownerCat.DiscoveredWorkspaces) != 2 {
		t.Fatalf("owner catalog unexpected: %+v", ownerCat)
	}

	// When NO agent is enabled+available, DefaultAgentID MUST remain empty.
	noneSelectable := BuildCatalog(p, detected[:2], history)
	if noneSelectable.DefaultAgentID != "" {
		t.Fatalf("DefaultAgentID = %q when no agent is enabled+available, want empty", noneSelectable.DefaultAgentID)
	}
}

func TestProbeBinaryVersionNeverExecutesAsSystem(t *testing.T) {
	binDir := t.TempDir()
	fakeBin := createFakeExecutable(t, binDir, "user-owned-cli")

	// When running as Windows LocalSystem with no active console user,
	// directExec MUST NEVER be called (prevents SYSTEM LPE via user-writable PATH/policy).
	directCalls := 0
	consoleCalls := 0
	ver, ok := probeBinaryVersionWithPolicy(
		context.Background(),
		"windows",
		fakeBin,
		[]string{binDir},
		true, // isSystem == true
		func(_ context.Context, _ string, _ []string) (string, bool) {
			directCalls++
			return "SHOULD_NOT_RUN_AS_SYSTEM", true
		},
		func(_ context.Context, _ string, _ []string) (string, bool) {
			consoleCalls++
			return "", false // no interactive console user logged in
		},
	)
	if directCalls != 0 {
		t.Fatalf("CRITICAL LPE: directExec was called %d times while isSystem=true", directCalls)
	}
	if consoleCalls != 1 || ok || ver != "" {
		t.Fatalf("expected console-user probe attempt returning (\"\", false), got calls=%d ver=%q ok=%v", consoleCalls, ver, ok)
	}

	// When console user IS logged in, probe runs exclusively through consoleUserExec.
	directCalls = 0
	consoleCalls = 0
	ver, ok = probeBinaryVersionWithPolicy(
		context.Background(),
		"windows",
		fakeBin,
		[]string{binDir},
		true,
		func(_ context.Context, _ string, _ []string) (string, bool) {
			directCalls++
			return "BAD", true
		},
		func(_ context.Context, execBin string, execArgs []string) (string, bool) {
			consoleCalls++
			if execBin != fakeBin || len(execArgs) != 1 || execArgs[0] != "--version" {
				t.Errorf("unexpected console probe target: %q %v", execBin, execArgs)
			}
			return "1.2.3", true
		},
	)
	if directCalls != 0 || consoleCalls != 1 || !ok || ver != "1.2.3" {
		t.Fatalf("unexpected system console-user probe: direct=%d console=%d ver=%q ok=%v", directCalls, consoleCalls, ver, ok)
	}

	// Normal non-system user runs through directExec.
	directCalls = 0
	consoleCalls = 0
	ver, ok = probeBinaryVersionWithPolicy(
		context.Background(),
		"linux",
		fakeBin,
		[]string{binDir},
		false,
		func(_ context.Context, _ string, _ []string) (string, bool) {
			directCalls++
			return "2.0.0", true
		},
		func(_ context.Context, _ string, _ []string) (string, bool) {
			consoleCalls++
			return "", false
		},
	)
	if directCalls != 1 || consoleCalls != 0 || !ok || ver != "2.0.0" {
		t.Fatalf("unexpected non-system probe: direct=%d console=%d ver=%q ok=%v", directCalls, consoleCalls, ver, ok)
	}
}

func TestDetectionCacheKeyCoversAllEditableFields(t *testing.T) {
	base := Policy{
		Version:   1,
		UpdatedAt: 100,
		Agents: []AgentConfig{{
			ID:           "custom-1",
			Name:         "Name A",
			Kind:         KindCustom,
			Enabled:      true,
			BinaryPath:   "/bin/a",
			CustomMode:   CustomModePromptFlag,
			DefaultMode:  "plan",
			DefaultModel: "m1",
			PromptArgs:   []string{"--prompt={{prompt}}"},
			PTYArgs:      []string{"--tui"},
			ExtraArgs:    []string{"--verbose"},
		}},
	}
	baseKey := detectionCacheKey(base)
	muts := []struct {
		name string
		fn   func(*AgentConfig)
	}{
		{"name", func(a *AgentConfig) { a.Name = "Name B" }},
		{"default_mode", func(a *AgentConfig) { a.DefaultMode = "auto" }},
		{"default_model", func(a *AgentConfig) { a.DefaultModel = "m2" }},
		{"prompt_args", func(a *AgentConfig) { a.PromptArgs = []string{"ask", "{{prompt}}"} }},
		{"pty_args", func(a *AgentConfig) { a.PTYArgs = []string{"--raw"} }},
		{"extra_args", func(a *AgentConfig) { a.ExtraArgs = []string{"--quiet"} }},
	}
	for _, m := range muts {
		cp := base
		cp.Agents = append([]AgentConfig(nil), base.Agents...)
		m.fn(&cp.Agents[0])
		if detectionCacheKey(cp) == baseKey {
			t.Fatalf("detectionCacheKey ignored change to %s", m.name)
		}
	}
}

func TestDetectBuiltInMarksBrokenBinaryUnavailableAndFallsThroughToWorkingCandidate(t *testing.T) {
	t.Setenv("CODEX_CLI_PATH", "")
	badDir := t.TempDir()
	goodDir := t.TempDir()
	badCodex := createFakeExecutable(t, badDir, "codex")
	goodCodex := createFakeExecutable(t, goodDir, "codex")

	brokenStderr := "file:///usr/local/lib/node_modules/@openai/codex/bin/codex.js:108\n" +
		"  throw new Error(\n        ^\n\n" +
		"Error: Missing optional dependency @openai/codex-darwin-arm64. Reinstall Codex\n" +
		"    at findCodexExecutable (file:///usr/local/lib/node_modules/@openai/codex/bin/codex.js:108:9)\n" +
		"Node.js v22.15.1\n"

	// 1. Only broken binary exists -> Available MUST be false with clean StatusReason (no stack trace noise).
	onlyBroken := detectWithSearchDirs(context.Background(), DefaultPolicy(), []string{badDir}, func(_ context.Context, binPath string) (string, bool) {
		if binPath == badCodex {
			return sanitizeProbeFailure(brokenStderr, "", nil, nil), false
		}
		return "", false
	})
	var codexOnly DetectedAgent
	for _, a := range onlyBroken {
		if a.ID == KindCodex {
			codexOnly = a
		}
	}
	if codexOnly.Available || codexOnly.Enabled {
		t.Fatalf("broken codex must NOT be marked Available or Enabled: %+v", codexOnly)
	}
	if !strings.Contains(codexOnly.StatusReason, "Binary check failed:") ||
		!strings.Contains(codexOnly.StatusReason, "Missing optional dependency @openai/codex-darwin-arm64") {
		t.Fatalf("unexpected broken codex StatusReason: %q", codexOnly.StatusReason)
	}
	if strings.Contains(codexOnly.StatusReason, "at findCodexExecutable") || strings.Contains(codexOnly.StatusReason, "\n") {
		t.Fatalf("StatusReason leaked stack trace or newline: %q", codexOnly.StatusReason)
	}

	// 2. Broken first candidate + working second candidate -> falls through and selects working candidate.
	both := detectWithSearchDirs(context.Background(), DefaultPolicy(), []string{badDir, goodDir}, func(_ context.Context, binPath string) (string, bool) {
		switch binPath {
		case badCodex:
			return sanitizeProbeFailure(brokenStderr, "", nil, nil), false
		case goodCodex:
			return "codex-cli 0.45.0", true
		default:
			return "", false
		}
	})
	var codexGood DetectedAgent
	for _, a := range both {
		if a.ID == KindCodex {
			codexGood = a
		}
	}
	if !codexGood.Available || !codexGood.Enabled || codexGood.BinaryPath != goodCodex || codexGood.Version != "codex-cli 0.45.0" || codexGood.StatusReason != "" {
		t.Fatalf("expected fallthrough to working codex candidate, got %+v", codexGood)
	}
}

func TestDetectCachedSingleflightCoalescesAndInvalidates(t *testing.T) {
	ClearDetectionCache()
	origFn := detectWithPolicyFn
	t.Cleanup(func() {
		detectWithPolicyFn = origFn
		ClearDetectionCache()
	})

	var calls atomic.Int32
	gate := make(chan struct{})
	firstStarted := make(chan struct{}, 1)
	detectWithPolicyFn = func(_ context.Context, _ Policy) []DetectedAgent {
		n := calls.Add(1)
		if n == 1 {
			select {
			case firstStarted <- struct{}{}:
			default:
			}
			<-gate
		}
		return []DetectedAgent{{
			ID: KindAgy, Name: "Antigravity CLI", Kind: KindAgy,
			BinaryPath: "/bin/agy", Version: "1.0.0", Available: true, Enabled: true,
		}}
	}

	p := DefaultPolicy()
	const workers = 6
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			res := DetectCached(context.Background(), p, false)
			if len(res) != 1 || res[0].ID != KindAgy {
				t.Errorf("unexpected coalesced detect result: %+v", res)
			}
		}()
	}

	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for singleflight scan start")
	}
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("concurrent DetectCached scans = %d, want 1 (singleflight coalesced)", got)
	}

	// Cache hit should NOT rescan.
	_ = DetectCached(context.Background(), p, false)
	if got := calls.Load(); got != 1 {
		t.Fatalf("cached DetectCached rescanned unexpectedly: calls=%d", got)
	}

	// InvalidateDetectCache forces the next DetectCached to rescan.
	InvalidateDetectCache()
	_ = DetectCached(context.Background(), p, false)
	if got := calls.Load(); got != 2 {
		t.Fatalf("calls after InvalidateDetectCache = %d, want 2", got)
	}

	// forceRefresh=true also forces a fresh scan.
	_ = DetectCached(context.Background(), p, true)
	if got := calls.Load(); got != 3 {
		t.Fatalf("calls after forceRefresh = %d, want 3", got)
	}
}

func TestDetectCursorAgentSkipsGrokGenericAgentBinaryAndFindsGrok(t *testing.T) {
	t.Setenv("CODEX_CLI_PATH", "")
	base := t.TempDir()
	grokBinDir := filepath.Join(base, ".grok", "bin")
	genericBinDir := filepath.Join(base, "generic-bin")
	for _, d := range []string{grokBinDir, genericBinDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	grokAgentBin := createFakeExecutable(t, grokBinDir, "agent")
	grokExe := createFakeExecutable(t, grokBinDir, "grok")
	misplacedGrokAgent := createFakeExecutable(t, genericBinDir, "agent")

	probed := make(map[string]int)
	var probeMu sync.Mutex
	prober := func(_ context.Context, binPath string) (string, bool) {
		probeMu.Lock()
		probed[binPath]++
		probeMu.Unlock()
		switch binPath {
		case grokAgentBin, grokExe, misplacedGrokAgent:
			return "grok 1.0.112 (87734434fd21) [stable]", true
		default:
			return "", false
		}
	}

	detected := detectWithSearchDirs(context.Background(), DefaultPolicy(), []string{grokBinDir, genericBinDir}, prober)
	byID := make(map[string]DetectedAgent, len(detected))
	for _, a := range detected {
		byID[a.ID] = a
	}

	// Cursor MUST NOT match ~/.grok/bin/agent (excluded pre-probe) nor generic-bin/agent returning grok banner.
	if got := byID[KindCursor]; got.Available || got.BinaryPath != "" || got.StatusReason != "Not found in PATH" {
		t.Fatalf("Cursor Agent falsely matched Grok agent binary: %+v", got)
	}
	if probed[grokAgentBin] != 0 {
		t.Fatalf("expected ~/.grok/bin/agent to be excluded before version probe, probed=%d", probed[grokAgentBin])
	}
	// Grok Build MUST still be detected via grok binary.
	if got := byID[KindGrok]; !got.Available || got.BinaryPath != grokExe {
		t.Fatalf("expected Grok Build detected via %q, got %+v", grokExe, got)
	}

	// A genuine Cursor agent binary under a user home named "grok" (e.g. .../grok/.local/bin/agent)
	// MUST NOT be excluded by the ancestor username, while hyphenated/underscored foreign banners are rejected.
	cursorDir := filepath.Join(base, "grok", ".local", "bin")
	if err := os.MkdirAll(cursorDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realCursorAgent := createFakeExecutable(t, cursorDir, "agent")
	detectedWithCursor := detectWithSearchDirs(context.Background(), DefaultPolicy(), []string{grokBinDir, cursorDir}, func(_ context.Context, binPath string) (string, bool) {
		switch binPath {
		case grokExe:
			return "grok 1.0.112 (87734434fd21) [stable]", true
		case realCursorAgent:
			return "2026.02.15-9f8a7c1", true
		default:
			return "", false
		}
	})
	for _, a := range detectedWithCursor {
		if a.ID == KindCursor {
			if !a.Available || a.BinaryPath != realCursorAgent {
				t.Fatalf("expected genuine Cursor agent %q detected under user dir 'grok', got %+v", realCursorAgent, a)
			}
		}
	}

	// Hyphenated and underscored foreign version banners must be rejected for generic "agent" alias.
	cursorSpec := builtInSpec{ID: KindCursor, BinaryName: "cursor-agent", AltBinaryNames: []string{"agent"}}
	for _, badBanner := range []string{
		"datadog-agent 7.50.0",
		"grafana-agent v0.42.0",
		"elastic-agent 8.15.0",
		"buildkite-agent 3.70.0",
		"grok-cli 1.0.0",
		"claude-code 2.0.0",
		"zabbix_agentd 6.4.0",
		"OpenSSH ssh-agent 9.6",
	} {
		if isVersionCompatibleWithBuiltIn(cursorSpec, realCursorAgent, badBanner, runtime.GOOS) {
			t.Fatalf("expected foreign banner %q to be rejected for Cursor generic 'agent' alias", badBanner)
		}
	}

	// Explicit user binary override must bypass auto-discovery exclusion.
	explicitPol := DefaultPolicy()
	if err := explicitPol.UpsertAgentOverride(AgentConfig{ID: KindCursor, Kind: KindCursor, Enabled: true, BinaryPath: grokAgentBin}); err != nil {
		t.Fatal(err)
	}
	detectedExplicit := detectWithSearchDirs(context.Background(), explicitPol, []string{grokBinDir}, func(_ context.Context, binPath string) (string, bool) {
		if binPath == grokAgentBin {
			return "grok 1.0.112", true
		}
		return "", false
	})
	for _, a := range detectedExplicit {
		if a.ID == KindCursor && (!a.Available || a.BinaryPath != grokAgentBin) {
			t.Fatalf("explicit Cursor BinaryPath override must be honored, got %+v", a)
		}
	}
}

func TestWindowsNVMVersionDirsSemverAndSecurity(t *testing.T) {
	if runtime.GOOS != "windows" {
		// Still verify UNC/relative/bare-drive rejection on all platforms.
		dirs := windowsNVMVersionDirsFromRoots(`\\evil\share\nodejs`, []string{`\\evil\share\nvm`, `relative\nvm`, `C:\`})
		if len(dirs) != 0 {
			t.Fatalf("expected UNC/relative/drive-root NVM roots rejected, got %v", dirs)
		}
		return
	}
	base := t.TempDir()
	nvmRoot := filepath.Join(base, "nvm")
	outsideDir := filepath.Join(base, "outside-node")
	for _, d := range []string{
		filepath.Join(nvmRoot, "v20.19.0"),
		filepath.Join(nvmRoot, "v22.16.0"),
		filepath.Join(nvmRoot, "v22.18.0"),
		filepath.Join(nvmRoot, "2024-backup"),
		filepath.Join(nvmRoot, "temp"),
		filepath.Join(nvmRoot, "elevate"),
		outsideDir,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Rejects UNC, bare drive root C:\, non-semver dirs (2024-backup, temp), and deduplicates roots case-insensitively.
	canonNVMRoot, err := filepath.EvalSymlinks(nvmRoot)
	if err != nil {
		canonNVMRoot = nvmRoot
	}
	dirs := windowsNVMVersionDirsFromRoots(outsideDir, []string{`\\evil\share\nvm`, `C:\`, nvmRoot, strings.ToUpper(nvmRoot)})
	want := []string{
		filepath.Join(canonNVMRoot, "v22.18.0"),
		filepath.Join(canonNVMRoot, "v22.16.0"),
		filepath.Join(canonNVMRoot, "v20.19.0"),
	}
	if len(dirs) != len(want) {
		t.Fatalf("windowsNVMVersionDirsFromRoots = %v, want %v (outside NVM_SYMLINK must be rejected)", dirs, want)
	}
	for i := range want {
		if dirs[i] != want[i] {
			t.Fatalf("dirs[%d] = %q, want %q (all=%v)", i, dirs[i], want[i], dirs)
		}
	}

	// 2. Valid NVM_SYMLINK resolving INSIDE nvmRoot (e.g. pointing to v20.19.0) is placed first without duplicating.
	activeTarget := filepath.Join(nvmRoot, "v20.19.0")
	dirsActive := windowsNVMVersionDirsFromRoots(activeTarget, []string{nvmRoot})
	wantActive := []string{
		filepath.Join(canonNVMRoot, "v20.19.0"),
		filepath.Join(canonNVMRoot, "v22.18.0"),
		filepath.Join(canonNVMRoot, "v22.16.0"),
	}
	if len(dirsActive) != len(wantActive) {
		t.Fatalf("windowsNVMVersionDirsFromRoots(active) = %v, want %v", dirsActive, wantActive)
	}
	for i := range wantActive {
		if dirsActive[i] != wantActive[i] {
			t.Fatalf("dirsActive[%d] = %q, want %q (all=%v)", i, dirsActive[i], wantActive[i], dirsActive)
		}
	}
}
