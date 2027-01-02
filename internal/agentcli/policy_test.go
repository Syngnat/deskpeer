package agentcli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDefaultPolicyEnabledForOwnersGuestFailClosed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing-policy.json")
	p, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy missing: %v", err)
	}
	if !p.Enabled {
		t.Fatal("default policy must be enabled for same-account owners")
	}
	if p.AllowExternalGuest {
		t.Fatal("default policy must disallow external guests")
	}
	if len(p.AllowedRoots) != 0 {
		t.Fatalf("default raw policy should have empty explicit roots, got %v", p.AllowedRoots)
	}

	// Legacy v1 disabled file auto-upgrades to enabled.
	v1Path := filepath.Join(dir, "legacy-v1.json")
	if err := os.WriteFile(v1Path, []byte(`{"version":1,"enabled":false,"allow_external_guest":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	upgraded, err := LoadPolicy(v1Path)
	if err != nil {
		t.Fatalf("LoadPolicy legacy v1: %v", err)
	}
	if !upgraded.Enabled {
		t.Fatal("legacy v1 policy should auto-upgrade Enabled to true")
	}

	// Explicit v2 disable saved via SavePolicy remains disabled.
	v2Path := filepath.Join(dir, "explicit-v2-disabled.json")
	explicitOff := DefaultPolicy()
	explicitOff.Enabled = false
	if err := SavePolicy(v2Path, explicitOff); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadPolicy(v2Path)
	if err != nil {
		t.Fatalf("LoadPolicy v2 disabled: %v", err)
	}
	if reloaded.Enabled {
		t.Fatal("explicit v2 disabled policy must stay disabled on reload")
	}
}

func TestPolicySaveLoadAtomicAndPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "agent-cli-policy.json")
	t.Setenv("DESKPEER_AGENT_CLI_POLICY_PATH", path)
	if got := PolicyPath(); got != path {
		t.Fatalf("PolicyPath() = %q, want %q", got, path)
	}

	root := t.TempDir()
	p := DefaultPolicy()
	p.Enabled = true
	p.AllowExternalGuest = true
	if _, err := p.AddAllowedRoot(root); err != nil {
		t.Fatalf("AddAllowedRoot: %v", err)
	}
	// Duplicate add should be deduplicated.
	if _, err := p.AddAllowedRoot(root); err != nil {
		t.Fatalf("duplicate AddAllowedRoot: %v", err)
	}
	if len(p.AllowedRoots) != 1 {
		t.Fatalf("AllowedRoots len = %d, want 1", len(p.AllowedRoots))
	}
	if err := p.SetAgentEnabled(KindCodex, false); err != nil {
		t.Fatalf("SetAgentEnabled: %v", err)
	}
	if err := SavePolicy(path, p); err != nil {
		t.Fatalf("SavePolicy: %v", err)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat saved policy: %v", err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("policy file perm = %o, want 0600", mode)
		}
	}

	loaded, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy: %v", err)
	}
	if !loaded.Enabled || !loaded.AllowExternalGuest || len(loaded.AllowedRoots) != 1 {
		t.Fatalf("loaded policy mismatch: %+v", loaded)
	}
	cfg, ok := loaded.FindAgentConfig(KindCodex)
	if !ok || cfg.Enabled {
		t.Fatalf("expected codex disabled override, got ok=%v cfg=%+v", ok, cfg)
	}
}

func TestResolvePolicyPathForAgentSystemProfile(t *testing.T) {
	got := ResolvePolicyPathForAgent(
		`C:\Windows\System32\config\systemprofile\AppData\Roaming\DeskPeer\agent-cli-policy.json`,
		`C:\Users\Alice`,
		true,
	)
	want := `C:\Users\Alice\AppData\Roaming\DeskPeer\agent-cli-policy.json`
	if got != want {
		t.Fatalf("ResolvePolicyPathForAgent = %q, want %q", got, want)
	}
	// Non-system process keeps configured path unchanged.
	unchanged := ResolvePolicyPathForAgent(`C:\Custom\agent-cli-policy.json`, `C:\Users\Alice`, true)
	if unchanged != `C:\Custom\agent-cli-policy.json` {
		t.Fatalf("explicit custom path was unexpectedly rewritten: %q", unchanged)
	}
}

func TestValidateWorkspaceDirBlocksTraversalAndSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	allowed := filepath.Join(base, "work")
	sibling := filepath.Join(base, "work2")
	outside := filepath.Join(base, "secret")
	sub := filepath.Join(allowed, "repo", "nested")
	for _, d := range []string{allowed, sibling, outside, sub} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	regularFile := filepath.Join(allowed, "file.txt")
	if err := os.WriteFile(regularFile, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}

	escapeLink := filepath.Join(allowed, "escape-link")
	insideLink := filepath.Join(allowed, "inside-link")
	rootSymlink := filepath.Join(base, "work-link")
	symlinksSupported := true
	if err := os.Symlink(outside, escapeLink); err != nil {
		symlinksSupported = false
	} else {
		if err := os.Symlink(sub, insideLink); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(allowed, rootSymlink); err != nil {
			t.Fatal(err)
		}
	}

	// Empty allowed roots must deny everything.
	if _, err := ValidateWorkspaceDir(allowed, nil); !errors.Is(err, ErrNoAllowedRoots) {
		t.Fatalf("empty roots err = %v, want ErrNoAllowedRoots", err)
	}

	roots := []string{allowed}

	// Valid exact root and nested subdir.
	if got, err := ValidateWorkspaceDir(allowed, roots); err != nil || got == "" {
		t.Fatalf("exact root failed: got=%q err=%v", got, err)
	}
	if got, err := ValidateWorkspaceDir(sub, roots); err != nil || got == "" {
		t.Fatalf("nested subdir failed: got=%q err=%v", got, err)
	}

	// Blocked cases: traversal, sibling prefix spoof, outside, relative, file, NUL byte.
	blocked := []struct {
		name string
		path string
	}{
		{"dotdot_escape", filepath.Join(allowed, "repo", "..", "..", "secret")},
		{"sibling_prefix", sibling},
		{"outside_direct", outside},
		{"relative_path", "repo/nested"},
		{"empty_path", ""},
		{"nul_byte", allowed + "\x00/repo"},
		{"regular_file", regularFile},
		{"nonexistent", filepath.Join(allowed, "does-not-exist")},
	}
	for _, tc := range blocked {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := ValidateWorkspaceDir(tc.path, roots); err == nil {
				t.Fatalf("expected %s (%q) to be blocked, got %q", tc.name, tc.path, got)
			}
		})
	}

	if symlinksSupported {
		// Symlink escaping allowed root must be blocked.
		if got, err := ValidateWorkspaceDir(escapeLink, roots); err == nil {
			t.Fatalf("symlink escape was NOT blocked: got %q", got)
		}
		if runtime.GOOS == "windows" {
			// On Windows, reparse points (symlinks/junctions) are rejected before EvalSymlinks.
			if got, err := ValidateWorkspaceDir(insideLink, roots); err == nil {
				t.Fatalf("windows reparse-point workspace dir should be blocked, got %q", got)
			}
			if got, err := ValidateWorkspaceDir(sub, []string{rootSymlink}); err == nil {
				t.Fatalf("windows reparse-point allowed root should be blocked, got %q", got)
			}
		} else {
			// On POSIX, symlink staying inside allowed root resolves and succeeds.
			realSub, _ := filepath.EvalSymlinks(sub)
			got, err := ValidateWorkspaceDir(insideLink, roots)
			if err != nil {
				t.Fatalf("inside symlink should succeed: %v", err)
			}
			if got != realSub {
				t.Fatalf("inside symlink resolved to %q, want %q", got, realSub)
			}
			// Allowed root configured via symlink must still permit target inside it.
			if _, err := ValidateWorkspaceDir(sub, []string{rootSymlink}); err != nil {
				t.Fatalf("symlinked root should allow nested dir: %v", err)
			}
		}
	}
}

func TestListSubdirsContainmentAndFiltering(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "projects")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{
		filepath.Join(root, "alpha", "child"),
		filepath.Join(root, "beta"),
		filepath.Join(root, ".git"),
		filepath.Join(root, "node_modules"),
		filepath.Join(root, ".hidden-secret"),
		filepath.Join(root, ".github"),
		outside,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(outside, filepath.Join(root, "bad-link"))

	roots := []string{root}

	// Empty dir lists the allowed root itself.
	top, err := ListSubdirs("", roots)
	if err != nil {
		t.Fatalf("ListSubdirs empty: %v", err)
	}
	if len(top) != 1 || top[0].Name != "projects" || !top[0].HasChildren {
		t.Fatalf("unexpected top roots: %+v", top)
	}

	entries, err := ListSubdirs(root, roots)
	if err != nil {
		t.Fatalf("ListSubdirs root: %v", err)
	}
	names := make(map[string]bool, len(entries))
	for _, e := range entries {
		names[e.Name] = e.HasChildren
	}
	for _, forbidden := range []string{".git", "node_modules", ".DS_Store", ".hidden-secret", "README.md", "bad-link"} {
		if _, found := names[forbidden]; found {
			t.Fatalf("ListSubdirs leaked forbidden entry %q: %+v", forbidden, entries)
		}
	}
	if !names["alpha"] {
		t.Fatalf("expected alpha with HasChildren=true, got %+v", entries)
	}
	if has, ok := names["beta"]; !ok || has {
		t.Fatalf("expected beta with HasChildren=false, got %+v", entries)
	}
	if _, ok := names[".github"]; !ok {
		t.Fatalf("expected allowlisted .github dir, got %+v", entries)
	}

	// Cap at MaxListSubdirs (200).
	many := filepath.Join(base, "many")
	for i := 0; i < 215; i++ {
		if err := os.MkdirAll(filepath.Join(many, fmt.Sprintf("dir-%03d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	capped, err := ListSubdirs(many, []string{many})
	if err != nil {
		t.Fatalf("ListSubdirs many: %v", err)
	}
	if len(capped) != MaxListSubdirs {
		t.Fatalf("ListSubdirs len = %d, want cap %d", len(capped), MaxListSubdirs)
	}
}

func TestPolicyCustomAgentMutators(t *testing.T) {
	p := DefaultPolicy()
	absBin := filepath.Join(t.TempDir(), "my-cli")

	if err := p.UpsertCustomAgent(AgentConfig{ID: "agy", BinaryPath: absBin}); err == nil {
		t.Fatal("expected reserved built-in id to be rejected")
	}
	if err := p.UpsertCustomAgent(AgentConfig{ID: "my-cli", BinaryPath: "relative/bin"}); err == nil {
		t.Fatal("expected relative binary path to be rejected")
	}
	if err := p.UpsertCustomAgent(AgentConfig{
		ID:         "my-cli",
		BinaryPath: absBin,
		CustomMode: CustomModePromptFlag,
		PromptArgs: []string{"-p"}, // missing {{prompt}}
	}); err == nil {
		t.Fatal("expected missing {{prompt}} placeholder to be rejected")
	}
	if err := p.UpsertCustomAgent(AgentConfig{
		ID:         "my-cli",
		Name:       "My Custom Agent",
		Enabled:    true,
		BinaryPath: absBin,
		CustomMode: CustomModePromptFlag,
		PromptArgs: []string{"--prompt", "{{prompt}}"},
		PTYArgs:    []string{"--interactive"},
	}); err != nil {
		t.Fatalf("valid custom agent rejected: %v", err)
	}
	if !p.RemoveCustomAgent("my-cli") {
		t.Fatal("RemoveCustomAgent returned false")
	}
	if p.RemoveCustomAgent("agy") {
		t.Fatal("RemoveCustomAgent must not delete built-in id")
	}
}

func TestPolicyBuiltInAgentOverrideUpsertAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "policy.json")
	absBin := filepath.Join(dir, "codex-bin")

	p := DefaultPolicy()
	if err := p.UpsertAgentOverride(AgentConfig{ID: "unknown-id", Enabled: true}); err == nil {
		t.Fatal("expected unknown built-in agent id to fail")
	}
	if err := p.UpsertAgentOverride(AgentConfig{ID: KindCodex, BinaryPath: "relative/codex", Enabled: true}); err == nil {
		t.Fatal("expected relative binary_path to fail")
	}
	if err := p.UpsertAgentOverride(AgentConfig{ID: KindCodex, DefaultMode: "bogus", Enabled: true}); err == nil {
		t.Fatal("expected invalid codex default_mode to fail")
	}
	if err := p.UpsertAgentOverride(AgentConfig{ID: KindClaude, DefaultMode: "bogus", Enabled: true}); err == nil {
		t.Fatal("expected invalid claude default_mode to fail")
	}
	if err := p.UpsertAgentOverride(AgentConfig{
		ID:           KindCodex,
		Enabled:      true,
		BinaryPath:   absBin,
		DefaultMode:  "full-auto",
		DefaultModel: "gpt-5-codex",
		ExtraArgs:    []string{"-c", "model_reasoning_effort=high"},
	}); err != nil {
		t.Fatalf("valid UpsertAgentOverride failed: %v", err)
	}
	if err := SavePolicy(path, p); err != nil {
		t.Fatalf("SavePolicy: %v", err)
	}
	loaded, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy: %v", err)
	}
	cfg, ok := loaded.FindAgentConfig(KindCodex)
	if !ok {
		t.Fatal("expected codex override in loaded policy")
	}
	if !cfg.Enabled || cfg.BinaryPath != absBin || cfg.DefaultMode != "full-auto" || cfg.DefaultModel != "gpt-5-codex" || len(cfg.ExtraArgs) != 2 {
		t.Fatalf("loaded codex override mismatch: %+v", cfg)
	}
}
