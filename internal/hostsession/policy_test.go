package hostsession

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPolicyDefaultsRoundTripAndEnvOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host-policy.json")

	policy, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy missing file: %v", err)
	}
	if !policy.PrivacyCurtain || policy.Version != PolicyVersion {
		t.Fatalf("expected PrivacyCurtain=true and Version=%d by default, got %#v", PolicyVersion, policy)
	}
	if policy.AutoUnlock || policy.AutoLockOnDisconnect {
		t.Fatalf("expected AutoUnlock and AutoLockOnDisconnect false by default, got %#v", policy)
	}

	if err := SavePolicy(path, Policy{PrivacyCurtain: true, AutoUnlock: true, AutoLockOnDisconnect: true}); err != nil {
		t.Fatalf("SavePolicy(true): %v", err)
	}
	loaded, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy(true): %v", err)
	}
	if !loaded.PrivacyCurtain || !loaded.AutoUnlock || !loaded.AutoLockOnDisconnect || loaded.Version != PolicyVersion || loaded.UpdatedAt <= 0 {
		t.Fatalf("loaded = %#v", loaded)
	}

	if err := SavePolicy(path, Policy{PrivacyCurtain: false, AutoLockOnDisconnect: false}); err != nil {
		t.Fatalf("SavePolicy(false): %v", err)
	}
	loaded, err = LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy(false): %v", err)
	}
	if loaded.PrivacyCurtain || loaded.AutoLockOnDisconnect {
		t.Fatalf("expected PrivacyCurtain and AutoLockOnDisconnect false after disable, got %#v", loaded)
	}

	custom := filepath.Join(t.TempDir(), "custom-policy.json")
	t.Setenv("DESKPEER_HOST_POLICY_PATH", custom)
	if got := PolicyPath(); got != custom {
		t.Fatalf("PolicyPath() = %q, want %q", got, custom)
	}
}

func TestPolicyLegacyV1MigrationAndExplicitV2Disable(t *testing.T) {
	dir := t.TempDir()

	v1Path := filepath.Join(dir, "v1-policy.json")
	v1JSON := `{"version":1,"privacy_curtain":false,"auto_unlock":true,"auto_lock_on_disconnect":true,"default_shell":"  PWSH "}`
	if err := os.WriteFile(v1Path, []byte(v1JSON), 0o600); err != nil {
		t.Fatal(err)
	}
	gotV1, err := LoadPolicy(v1Path)
	if err != nil {
		t.Fatalf("LoadPolicy(v1): %v", err)
	}
	if !gotV1.PrivacyCurtain || gotV1.Version != PolicyVersion {
		t.Fatalf("expected v1 migration to enable PrivacyCurtain and bump version to %d, got %#v", PolicyVersion, gotV1)
	}
	if !gotV1.AutoUnlock || !gotV1.AutoLockOnDisconnect || gotV1.DefaultShell != "pwsh" {
		t.Fatalf("v1 migration lost fields: %#v", gotV1)
	}

	v0Path := filepath.Join(dir, "v0-policy.json")
	if err := os.WriteFile(v0Path, []byte(`{"privacy_curtain":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	gotV0, err := LoadPolicy(v0Path)
	if err != nil {
		t.Fatalf("LoadPolicy(v0): %v", err)
	}
	if !gotV0.PrivacyCurtain || gotV0.Version != PolicyVersion {
		t.Fatalf("expected v0 migration to enable PrivacyCurtain and bump version to %d, got %#v", PolicyVersion, gotV0)
	}

	v2Path := filepath.Join(dir, "v2-policy.json")
	if err := SavePolicy(v2Path, Policy{PrivacyCurtain: false, AutoUnlock: true}); err != nil {
		t.Fatalf("SavePolicy(v2): %v", err)
	}
	gotV2, err := LoadPolicy(v2Path)
	if err != nil {
		t.Fatalf("LoadPolicy(v2): %v", err)
	}
	if gotV2.PrivacyCurtain || !gotV2.AutoUnlock || gotV2.Version != PolicyVersion {
		t.Fatalf("explicit v2 disable must stay false and preserve AutoUnlock, got %#v", gotV2)
	}
}

func TestResolvePolicyPathForAgentFallsBackFromSystemProfileToConsoleUser(t *testing.T) {
	wantUserPolicy := `C:\Users\alice\AppData\Roaming\DeskPeer\host-policy.json`
	if got := ResolvePolicyPathForAgent(`C:\Windows\System32\config\systemprofile\AppData\Roaming\DeskPeer\host-policy.json`, `C:\Users\alice`, true); got != wantUserPolicy {
		t.Fatalf("systemprofile fallback = %q, want %q", got, wantUserPolicy)
	}
	if got := ResolvePolicyPathForAgent("", `C:\Users\alice\`, true); got != wantUserPolicy {
		t.Fatalf("empty configured path fallback = %q, want %q", got, wantUserPolicy)
	}
	explicit := `D:\DeskPeer\host-policy.json`
	if got := ResolvePolicyPathForAgent(explicit, `C:\Users\alice`, true); got != explicit {
		t.Fatalf("explicit non-systemprofile path = %q, want %q", got, explicit)
	}
	if got := ResolvePolicyPathForAgent(`C:\Windows\System32\config\systemprofile\host-policy.json`, `C:\Users\alice`, false); got != `C:\Windows\System32\config\systemprofile\host-policy.json` {
		t.Fatalf("non-system process should keep configured path, got %q", got)
	}
}

func TestPolicyDefaultShellRoundTripAndNormalization(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host-policy.json")
	if err := SavePolicy(path, Policy{DefaultShell: "  PWSH  "}); err != nil {
		t.Fatalf("SavePolicy: %v", err)
	}
	loaded, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy: %v", err)
	}
	if loaded.DefaultShell != "pwsh" {
		t.Fatalf("DefaultShell = %q, want pwsh", loaded.DefaultShell)
	}
	if err := SavePolicy(path, Policy{DefaultShell: ""}); err != nil {
		t.Fatalf("SavePolicy clear: %v", err)
	}
	loaded, err = LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy clear: %v", err)
	}
	if loaded.DefaultShell != "" {
		t.Fatalf("DefaultShell after clear = %q, want empty", loaded.DefaultShell)
	}
}

func TestPolicyPortForwardDefaultsAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host-policy.json")
	legacyJSON := `{"version":2,"privacy_curtain":true}`
	if err := os.WriteFile(path, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy legacy: %v", err)
	}
	if !got.EffectivePortForwardEnabled() || got.PortForwardLoopbackOnly {
		t.Fatalf("legacy policy should default port forward enabled=true loopbackOnly=false, got %#v", got)
	}

	got.SetPortForwardEnabled(false)
	got.PortForwardLoopbackOnly = true
	if err := SavePolicy(path, got); err != nil {
		t.Fatalf("SavePolicy port forward: %v", err)
	}
	reloaded, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy port forward: %v", err)
	}
	if reloaded.EffectivePortForwardEnabled() || !reloaded.PortForwardLoopbackOnly {
		t.Fatalf("unexpected reloaded port forward policy: %#v", reloaded)
	}
}
