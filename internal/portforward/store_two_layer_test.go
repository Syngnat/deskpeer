package portforward

import (
	"os"
	"path/filepath"
	"testing"
)

func boolPtr(v bool) *bool { return &v }

func TestStoreTwoLayerInheritanceAndOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "port-forwards.json")

	// 1. Legacy v1 JSON loads cleanly with default InheritGlobal=true.
	v1 := `{"version":1,"rules":[{"id":"r-dev-1","device_id":"dev-a","name":"Dev MySQL","direction":"forward","local_host":"127.0.0.1","local_port":13306,"remote_host":"127.0.0.1","remote_port":3306,"enabled":true}]}`
	if err := os.WriteFile(path, []byte(v1), 0o600); err != nil {
		t.Fatalf("write v1: %v", err)
	}
	loaded, err := LoadStore(path)
	if err != nil {
		t.Fatalf("LoadStore v1: %v", err)
	}
	if len(loaded.Rules) != 1 || loaded.Rules[0].ID != "r-dev-1" {
		t.Fatalf("unexpected v1 rules: %+v", loaded.Rules)
	}
	if !loaded.DeviceConfigs["dev-a"].EffectiveInheritGlobal() {
		t.Fatal("default InheritGlobal should be true")
	}

	// 2. Add global rules + per-device overrides and persist round-trip.
	loaded.GlobalRules = []Rule{
		{
			ID:         "g-ssh",
			Name:       "SSH",
			Direction:  DirectionForward,
			LocalHost:  "127.0.0.1",
			LocalPort:  2222,
			RemoteHost: "127.0.0.1",
			RemotePort: 22,
			Enabled:    true,
		},
		{
			ID:         "g-web",
			Name:       "Web UI",
			Direction:  DirectionForward,
			LocalHost:  "127.0.0.1",
			LocalPort:  18080,
			RemoteHost: "127.0.0.1",
			RemotePort: 80,
			Enabled:    true,
		},
	}
	loaded.DeviceConfigs = map[string]DeviceConfig{
		"dev-a": {
			GlobalOverrides: map[string]GlobalRuleOverride{
				"g-ssh": {LocalPort: 2223},
				"g-web": {Enabled: boolPtr(false)},
			},
		},
		"dev-b": {
			InheritGlobal: boolPtr(false),
		},
	}
	if err := SaveStore(path, loaded); err != nil {
		t.Fatalf("SaveStore: %v", err)
	}

	reloaded, err := LoadStore(path)
	if err != nil {
		t.Fatalf("LoadStore v2: %v", err)
	}

	// dev-a: 1 device rule + 2 inherited global rules (g-ssh overridden port, g-web disabled).
	effA := ResolveEffectiveRules(reloaded, "dev-a")
	if len(effA) != 3 {
		t.Fatalf("dev-a effective count = %d, want 3: %+v", len(effA), effA)
	}
	if effA[0].IsGlobal || effA[0].Rule.ID != "r-dev-1" {
		t.Fatalf("expected device rule first: %+v", effA[0])
	}
	if !effA[1].IsGlobal || effA[1].GlobalRuleID != "g-ssh" || effA[1].Rule.ID != "global:g-ssh" || effA[1].Rule.LocalPort != 2223 || !effA[1].Overridden || !effA[1].Rule.Enabled {
		t.Fatalf("dev-a g-ssh override mismatch: %+v", effA[1])
	}
	if !effA[2].IsGlobal || effA[2].GlobalRuleID != "g-web" || effA[2].Rule.Enabled || !effA[2].Overridden {
		t.Fatalf("dev-a g-web disable override mismatch: %+v", effA[2])
	}

	// dev-b: InheritGlobal=false => inherits 0 global rules.
	effB := ResolveEffectiveRules(reloaded, "dev-b")
	if len(effB) != 0 {
		t.Fatalf("dev-b with InheritGlobal=false should have 0 rules, got %+v", effB)
	}

	// dev-c: untouched device inherits unmodified global templates.
	effC := ResolveEffectiveRules(reloaded, "dev-c")
	if len(effC) != 2 || effC[0].Rule.LocalPort != 2222 || effC[0].Overridden || !effC[1].Rule.Enabled {
		t.Fatalf("dev-c default inheritance mismatch: %+v", effC)
	}

	// SaveRules backward-compatible helper preserves GlobalRules and DeviceConfigs.
	if err := SaveRules(path, loaded.Rules); err != nil {
		t.Fatalf("SaveRules: %v", err)
	}
	afterSaveRules, err := LoadStore(path)
	if err != nil {
		t.Fatalf("LoadStore after SaveRules: %v", err)
	}
	if len(afterSaveRules.GlobalRules) != 2 || afterSaveRules.DeviceConfigs["dev-b"].EffectiveInheritGlobal() {
		t.Fatalf("SaveRules lost global rules or device configs: %+v", afterSaveRules)
	}
}

func TestDetectGlobalTemplateConflict(t *testing.T) {
	globals := []Rule{
		{ID: "g1", Name: "SSH", Direction: DirectionForward, LocalHost: "127.0.0.1", LocalPort: 2222, RemoteHost: "127.0.0.1", RemotePort: 22, Enabled: true},
		{ID: "g2", Name: "Hook", Direction: DirectionReverse, LocalHost: "127.0.0.1", LocalPort: 3000, RemoteHost: "127.0.0.1", RemotePort: 9000, Enabled: true},
	}
	if conflict, ok := DetectGlobalTemplateConflict(globals, Rule{
		ID: "g3", Name: "SSH2", Direction: DirectionForward, LocalHost: "0.0.0.0", LocalPort: 2222, RemoteHost: "127.0.0.1", RemotePort: 22, Enabled: true,
	}); !ok || conflict.ID != "g1" {
		t.Fatalf("expected forward local port conflict with g1, got (%+v, %v)", conflict, ok)
	}
	if conflict, ok := DetectGlobalTemplateConflict(globals, Rule{
		ID: "g4", Name: "Hook2", Direction: DirectionReverse, LocalHost: "127.0.0.1", LocalPort: 4000, RemoteHost: "127.0.0.1", RemotePort: 9000, Enabled: true,
	}); !ok || conflict.ID != "g2" {
		t.Fatalf("expected reverse remote port conflict with g2, got (%+v, %v)", conflict, ok)
	}
	if _, ok := DetectGlobalTemplateConflict(globals, Rule{
		ID: "g1", Name: "SSH updated", Direction: DirectionForward, LocalHost: "127.0.0.1", LocalPort: 2222, RemoteHost: "127.0.0.1", RemotePort: 2200, Enabled: true,
	}); ok {
		t.Fatal("editing same global rule ID should not self-conflict")
	}
}
