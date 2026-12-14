package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseServiceArgs(t *testing.T) {
	dir := t.TempDir()
	agent := filepath.Join(dir, "deskpeer-agent.exe")
	config := filepath.Join(dir, "agent.json")
	for _, path := range []string{agent, config} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := parseServiceArgs([]string{"--agent", agent, "--config=" + config})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AgentPath != agent || cfg.ConfigPath != config {
		t.Fatalf("config = %#v", cfg)
	}
	command, err := buildAgentCommand(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(command, `"`) || !strings.Contains(command, `--config "`) {
		t.Fatalf("command = %q", command)
	}
}

func TestParseServiceArgsRejectsMissingPaths(t *testing.T) {
	if _, err := parseServiceArgs([]string{"--agent", "agent.exe"}); err == nil {
		t.Fatal("missing config was accepted")
	}
	if _, err := parseServiceArgs([]string{"--unknown", "value"}); err == nil {
		t.Fatal("unknown argument was accepted")
	}
}

func TestParseServiceArgsAllowMissingConfigCreatesInstallFriendlyConfig(t *testing.T) {
	dir := t.TempDir()
	agent := filepath.Join(dir, "deskpeer-agent.exe")
	config := filepath.Join(dir, "missing", "service-agent.json")
	if err := os.WriteFile(agent, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := parseServiceArgs([]string{"--agent", agent, "--config", config}); err == nil {
		t.Fatal("parseServiceArgs unexpectedly accepted missing config file")
	}
	cfg, err := parseServiceArgsAllowMissingConfig([]string{"--agent", agent, "--config", config, "--owner-sid", "S-1-5-21-1-2-3-1001"})
	if err != nil {
		t.Fatalf("parseServiceArgsAllowMissingConfig: %v", err)
	}
	if cfg.OwnerSID != "S-1-5-21-1-2-3-1001" || cfg.ConfigPath != config {
		t.Fatalf("cfg = %#v", cfg)
	}
}

func TestParseServiceArgsRejectsInvalidOwnerSID(t *testing.T) {
	dir := t.TempDir()
	agent := filepath.Join(dir, "deskpeer-agent.exe")
	config := filepath.Join(dir, "service-agent.json")
	for _, p := range []string{agent, config} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, badSID := range []string{"S-1-1-0", "S-1-5", "S-1-5-21-100", "not-a-sid"} {
		if _, err := parseServiceArgs([]string{"--agent", agent, "--config", config, "--owner-sid", badSID}); err == nil {
			t.Errorf("parseServiceArgs accepted invalid --owner-sid %q", badSID)
		}
	}
	if cfg, err := parseServiceArgs([]string{"--agent", agent, "--config", config, "--owner-sid", "S-1-12-1-10-20-30-40"}); err != nil || cfg.OwnerSID != "S-1-12-1-10-20-30-40" {
		t.Fatalf("parseServiceArgs rejected valid AzureAD SID: cfg=%#v err=%v", cfg, err)
	}
}

func TestResolveSetupInstallArgs(t *testing.T) {
	svcArgs, skipVDD, err := resolveSetupInstallArgs(nil, `C:\DeskPeer\deskpeer-agent.exe`, `C:\ProgramData\DeskPeer\service-agent.json`)
	if err != nil {
		t.Fatalf("resolveSetupInstallArgs defaults: %v", err)
	}
	if skipVDD {
		t.Fatal("expected skipVDD=false by default")
	}
	want := []string{"--agent", `C:\DeskPeer\deskpeer-agent.exe`, "--config", `C:\ProgramData\DeskPeer\service-agent.json`}
	if len(svcArgs) != len(want) {
		t.Fatalf("svcArgs = %v, want %v", svcArgs, want)
	}
	for i := range want {
		if svcArgs[i] != want[i] {
			t.Fatalf("svcArgs[%d] = %q, want %q", i, svcArgs[i], want[i])
		}
	}

	svcArgs, skipVDD, err = resolveSetupInstallArgs([]string{"--skip-vdd", "--owner-sid", "S-1-5-21-1-2-3-1001"}, `C:\A\agent.exe`, `C:\C\cfg.json`)
	if err != nil {
		t.Fatalf("resolveSetupInstallArgs flags: %v", err)
	}
	if !skipVDD {
		t.Fatal("expected skipVDD=true")
	}
	if len(svcArgs) != 6 || svcArgs[4] != "--owner-sid" || svcArgs[5] != "S-1-5-21-1-2-3-1001" {
		t.Fatalf("unexpected svcArgs: %v", svcArgs)
	}

	if _, _, err := resolveSetupInstallArgs([]string{"--bogus"}, `C:\A\agent.exe`, `C:\C\cfg.json`); err == nil {
		t.Fatal("expected error for unknown setup-install flag")
	}
}
