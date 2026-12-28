package mcpsrv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestMagpieManagedDetectionAndForeignOSDiagnostics(t *testing.T) {
	home := t.TempDir()
	// Seed Magpie library synced from Windows via WebDAV with a Windows drive path!
	magpieDir := filepath.Join(home, ".config", "magpie")
	if err := os.MkdirAll(magpieDir, 0o755); err != nil {
		t.Fatal(err)
	}
	libJSON := `{
  "mcpHub": true,
  "instructions": "keep-instructions",
  "mcp": [
    {
      "name": "cloudflare-docs",
      "transport": "http",
      "url": "https://docs.mcp.cloudflare.com/mcp",
      "agents": ["claude", "codex"]
    },
    {
      "name": "deskpeer",
      "transport": "stdio",
      "command": "D:\\Personal\\Tools\\DeskPeer\\DeskPeer\\DeskPeer.exe",
      "args": ["--mcp", "--readonly"],
      "agents": ["agy", "antigravity", "claude", "codex", "opencode", "windsurf"]
    }
  ]
}
`
	if err := os.WriteFile(filepath.Join(magpieDir, "library.json"), []byte(libJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	// Seed local clients on this Mac: Claude Code, Codex, Antigravity (migrated ~/.gemini/config/mcp_config.json), OpenCode.
	// Notably Windsurf is NOT installed on this Mac (even though it is listed in Windows-synced Magpie agents).
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers":{"magpie":{"url":"http://127.0.0.1:3425/mcp/magpie/hub/claude"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("[mcp_servers.magpie]\ncommand = \"/Applications/magpie.app/Contents/MacOS/magpie\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".gemini", "config", "mcp_config.json"), []byte(`{"mcpServers":{"magpie":{"serverUrl":"http://127.0.0.1:3425/mcp/magpie/hub/agy"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".config", "opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "opencode", "opencode.json"), []byte(`{"mcp":{"magpie":{"type":"remote"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	opts := InstallOptions{
		HomeDir:    home,
		GOOS:       "darwin",
		Executable: "deskpeer",
	}
	targets := AllClientTargets(opts)
	byID := make(map[ClientID]ClientTarget, len(targets))
	for _, ct := range targets {
		byID[ct.ID] = ct
	}

	magpie := byID[ClientMagpie]
	if !magpie.ClientPresent || !magpie.MCPInstalled {
		t.Fatalf("expected Magpie ClientPresent=true MCPInstalled=true, got %+v", magpie)
	}
	if magpie.ConfigIssue != ConfigIssueForeignOSPath {
		t.Fatalf("expected Magpie ConfigIssue=%q for Windows drive path on darwin, got %q", ConfigIssueForeignOSPath, magpie.ConfigIssue)
	}
	if magpie.ConfiguredCommand != `D:\Personal\Tools\DeskPeer\DeskPeer\DeskPeer.exe` {
		t.Fatalf("unexpected ConfiguredCommand: %q", magpie.ConfiguredCommand)
	}

	// Antigravity migrated config path ~/.gemini/config/mcp_config.json must be picked up.
	agy := byID[ClientAntigravity]
	if agy.ConfigPath != filepath.Join(home, ".gemini", "config", "mcp_config.json") {
		t.Fatalf("expected migrated Antigravity config path, got %q", agy.ConfigPath)
	}

	// Present clients routed by Magpie must report ManagedBy="magpie" and propagate the foreign-OS issue.
	for _, id := range []ClientID{ClientClaudeCode, ClientCodex, ClientAntigravity, ClientOpenCode} {
		ct := byID[id]
		if ct.ManagedBy != string(ClientMagpie) {
			t.Fatalf("client %s: expected ManagedBy=magpie, got %+v", id, ct)
		}
		if ct.MCPInstalled {
			t.Fatalf("client %s: expected direct MCPInstalled=false when routed through Magpie, got %+v", id, ct)
		}
		if ct.ConfigIssue != ConfigIssueForeignOSPath {
			t.Fatalf("client %s: expected propagated ConfigIssue=%q, got %q", id, ConfigIssueForeignOSPath, ct.ConfigIssue)
		}
	}

	// Windsurf is NOT installed locally, so it must NOT be promoted to ManagedBy="magpie" on this Mac.
	if ws := byID[ClientWindsurf]; ws.ClientPresent || ws.ManagedBy != "" {
		t.Fatalf("uninstalled Windsurf must stay undetected and unmanaged on this Mac, got %+v", ws)
	}

	// Magpie ManagedClients should match the 4 locally present managed clients.
	if len(magpie.ManagedClients) != 4 {
		t.Fatalf("expected Magpie ManagedClients len=4, got %v", magpie.ManagedClients)
	}

	// Disabled Magpie deskpeer entry must NOT mark clients as ManagedBy="magpie".
	disabledJSON := `{"mcpHub":true,"mcp":[{"name":"deskpeer","transport":"stdio","command":"deskpeer","args":["--mcp"],"disabled":true,"agents":["claude","codex"]}]}`
	if err := os.WriteFile(filepath.Join(magpieDir, "library.json"), []byte(disabledJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	afterDisabled := AllClientTargets(opts)
	for _, ct := range afterDisabled {
		if ct.ManagedBy != "" {
			t.Fatalf("disabled Magpie deskpeer entry must not mark %s as ManagedBy=%q", ct.ID, ct.ManagedBy)
		}
	}

	// Verify portable `deskpeer` command diagnostic: missing from PATH -> command_not_in_path,
	// linked on PATH -> clean (no ConfigIssue).
	if runtime.GOOS != "windows" {
		portableJSON := `{"mcpHub":true,"mcp":[{"name":"deskpeer","transport":"stdio","command":"deskpeer","args":["--mcp"],"agents":["claude"]}]}`
		if err := os.WriteFile(filepath.Join(magpieDir, "library.json"), []byte(portableJSON), 0o600); err != nil {
			t.Fatal(err)
		}
		fakeBin := filepath.Join(t.TempDir(), "bin")
		if err := os.MkdirAll(fakeBin, 0o755); err != nil {
			t.Fatal(err)
		}
		fakeAppExe := filepath.Join(t.TempDir(), "DeskPeer.app", "Contents", "MacOS", "DeskPeer")
		if err := os.MkdirAll(filepath.Dir(fakeAppExe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fakeAppExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		diagOpts := InstallOptions{
			HomeDir:           home,
			GOOS:              runtime.GOOS,
			Executable:        "deskpeer",
			PathCandidateDirs: []string{fakeBin},
		}
		beforeLink, _ := findClientTarget(ClientMagpie, diagOpts)
		if beforeLink.ConfigIssue != ConfigIssueCommandNotInPath {
			t.Fatalf("expected ConfigIssue=%q before linking deskpeer on PATH, got %q", ConfigIssueCommandNotInPath, beforeLink.ConfigIssue)
		}
		if _, err := EnsureCLIOnPath(PathCLIOptions{Executable: fakeAppExe, CandidateDirs: []string{fakeBin}}); err != nil {
			t.Fatal(err)
		}
		afterLink, _ := findClientTarget(ClientMagpie, diagOpts)
		if afterLink.ConfigIssue != "" {
			t.Fatalf("expected clean ConfigIssue after linking deskpeer on PATH, got %q", afterLink.ConfigIssue)
		}
	}
}

func TestSelfHealMagpieForeignOSPathPreservesSharedAndConvergesToPortable(t *testing.T) {
	home := t.TempDir()
	magpieDir := filepath.Join(home, ".config", "magpie")
	if err := os.MkdirAll(magpieDir, 0o755); err != nil {
		t.Fatal(err)
	}
	libPath := filepath.Join(magpieDir, "library.json")
	seed := `{
  "mcpHub": true,
  "skillRouter": true,
  "mcp": [
    {
      "name": "cloudflare-docs",
      "transport": "http",
      "url": "https://docs.mcp.cloudflare.com/mcp",
      "agents": ["claude"]
    },
    {
      "name": "deskpeer",
      "transport": "stdio",
      "command": "D:\\Personal\\Tools\\DeskPeer\\DeskPeer\\DeskPeer.exe",
      "args": ["--mcp", "--readonly"],
      "agents": ["agy", "claude", "codex"],
      "timeout": 45
    }
  ]
}
`
	if err := os.WriteFile(libPath, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Self-heal on macOS with portable `deskpeer` command:
	//    - heals top-level `command` to "deskpeer"
	//    - preserves `--readonly`, `agents`, `timeout`, and sibling servers
	//    - preserves original Windows path in `shared` so WebDAV doesn't break an un-upgraded Windows peer
	healed, err := SelfHealInstalledClients(InstallOptions{
		HomeDir:    home,
		GOOS:       "darwin",
		Executable: "deskpeer",
	})
	if err != nil {
		t.Fatalf("SelfHealInstalledClients failed: %v", err)
	}
	if !slices.Equal(healed, []ClientID{ClientMagpie}) {
		t.Fatalf("expected [magpie] healed, got %v", healed)
	}

	readDeskPeerEntry := func() map[string]any {
		t.Helper()
		raw, rErr := os.ReadFile(libPath)
		if rErr != nil {
			t.Fatal(rErr)
		}
		var root map[string]any
		if err := json.Unmarshal(raw, &root); err != nil {
			t.Fatal(err)
		}
		if root["mcpHub"] != true || root["skillRouter"] != true {
			t.Fatalf("top-level Magpie settings clobbered: %+v", root)
		}
		list := root["mcp"].([]any)
		if len(list) != 2 {
			t.Fatalf("expected 2 MCP servers preserved, got %d", len(list))
		}
		return list[1].(map[string]any)
	}

	entry := readDeskPeerEntry()
	if entry["command"] != "deskpeer" {
		t.Fatalf("expected healed command=deskpeer, got %v", entry["command"])
	}
	gotArgs, _ := toStringSlice(entry["args"])
	if !slices.Equal(gotArgs, []string{"--mcp", "--readonly"}) {
		t.Fatalf("expected preserved --readonly flag, got %v", gotArgs)
	}
	if entry["timeout"] != float64(45) {
		t.Fatalf("expected custom timeout preserved, got %v", entry["timeout"])
	}
	shared, ok := entry["shared"].(map[string]any)
	if !ok || shared["command"] != `D:\Personal\Tools\DeskPeer\DeskPeer\DeskPeer.exe` {
		t.Fatalf("expected original Windows command preserved in Magpie shared field, got %+v", entry["shared"])
	}

	// 2. Second self-heal run must be an idempotent zero-op.
	healedAgain, err := SelfHealInstalledClients(InstallOptions{
		HomeDir:    home,
		GOOS:       "darwin",
		Executable: "deskpeer",
	})
	if err != nil || len(healedAgain) != 0 {
		t.Fatalf("expected 0 healed on second run, got %v err=%v", healedAgain, err)
	}

	// 3. Simulate Windows upgrading to portable `deskpeer` and WebDAV updating `shared` to `deskpeer`:
	//    next self-heal drops the now-redundant `shared` wrapper!
	convergedSeed := `{
  "mcpHub": true,
  "skillRouter": true,
  "mcp": [
    {
      "name": "cloudflare-docs",
      "transport": "http",
      "url": "https://docs.mcp.cloudflare.com/mcp",
      "agents": ["claude"]
    },
    {
      "name": "deskpeer",
      "transport": "stdio",
      "command": "deskpeer",
      "args": ["--mcp", "--readonly"],
      "agents": ["agy", "claude", "codex"],
      "timeout": 45,
      "shared": {
        "command": "deskpeer",
        "args": ["--mcp", "--readonly"]
      }
    }
  ]
}
`
	if err := os.WriteFile(libPath, []byte(convergedSeed), 0o600); err != nil {
		t.Fatal(err)
	}
	healedCleanup, err := SelfHealInstalledClients(InstallOptions{
		HomeDir:    home,
		GOOS:       "darwin",
		Executable: "deskpeer",
	})
	if err != nil || !slices.Equal(healedCleanup, []ClientID{ClientMagpie}) {
		t.Fatalf("expected [magpie] redundant shared cleanup, got %v err=%v", healedCleanup, err)
	}
	entryAfter := readDeskPeerEntry()
	if _, stillHasShared := entryAfter["shared"]; stillHasShared {
		t.Fatalf("expected redundant shared wrapper removed after convergence, got %+v", entryAfter)
	}

	// 4. Same-OS upgrade on Windows (D:\...\DeskPeer.exe -> portable `deskpeer`) updates directly WITHOUT adding `shared`.
	winHome := t.TempDir()
	winLib := filepath.Join(winHome, ".config", "magpie", "library.json")
	if err := os.MkdirAll(filepath.Dir(winLib), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(winLib, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	winHealed, err := SelfHealInstalledClients(InstallOptions{
		HomeDir:    winHome,
		GOOS:       "windows",
		Executable: "deskpeer",
	})
	if err != nil || !slices.Equal(winHealed, []ClientID{ClientMagpie}) {
		t.Fatalf("expected windows same-OS upgrade to heal [magpie], got %v err=%v", winHealed, err)
	}
	winRaw, _ := os.ReadFile(winLib)
	var winRoot map[string]any
	_ = json.Unmarshal(winRaw, &winRoot)
	winEntry := winRoot["mcp"].([]any)[1].(map[string]any)
	if winEntry["command"] != "deskpeer" {
		t.Fatalf("expected windows command updated to deskpeer, got %v", winEntry["command"])
	}
	if _, hasShared := winEntry["shared"]; hasShared {
		t.Fatalf("same-OS migration to portable deskpeer must NOT add shared override: %+v", winEntry)
	}
}

func TestMagpieFreshInstallUninstallNonStdioSharedExtraKeysAndSetReadOnly(t *testing.T) {
	// 1. Fresh InstallClient(ClientMagpie) when library.json does NOT exist yet:
	//    populates `agents` from locally detected clients, writes SKILL.md, and UninstallClient cleans up.
	freshHome := t.TempDir()
	if err := os.MkdirAll(filepath.Join(freshHome, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(freshHome, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	freshOpts := InstallOptions{
		HomeDir:    freshHome,
		GOOS:       "darwin",
		Executable: "deskpeer",
		Args:       []string{"--mcp"},
		WithSkill:  true,
	}
	installed, err := InstallClient(ClientMagpie, freshOpts)
	if err != nil {
		t.Fatalf("fresh InstallClient(magpie): %v", err)
	}
	if !installed.MCPInstalled || !installed.SkillInstalled {
		t.Fatalf("expected MCPInstalled=true SkillInstalled=true, got %+v", installed)
	}
	if !slices.Contains(installed.ManagedClients, ClientClaudeCode) || !slices.Contains(installed.ManagedClients, ClientCodex) {
		t.Fatalf("expected fresh Magpie install to populate detected ManagedClients [claude, codex], got %v", installed.ManagedClients)
	}
	if _, err := os.Stat(installed.SkillPath); err != nil {
		t.Fatalf("expected Magpie SKILL.md written at %s: %v", installed.SkillPath, err)
	}
	uninstalled, err := UninstallClient(ClientMagpie, freshOpts)
	if err != nil {
		t.Fatalf("UninstallClient(magpie): %v", err)
	}
	if uninstalled.MCPInstalled || uninstalled.SkillInstalled {
		t.Fatalf("expected clean Magpie uninstall, got %+v", uninstalled)
	}

	// 2. Non-stdio (`http`) Magpie deskpeer entry must NOT trigger missing_command or be overwritten by SelfHeal / SetClientReadOnly.
	httpHome := t.TempDir()
	httpLib := filepath.Join(httpHome, ".config", "magpie", "library.json")
	if err := os.MkdirAll(filepath.Dir(httpLib), 0o755); err != nil {
		t.Fatal(err)
	}
	httpSeed := `{"mcp":[{"name":"deskpeer","transport":"http","url":"https://mcp.example.com/deskpeer","agents":["claude"]}]}`
	if err := os.WriteFile(httpLib, []byte(httpSeed), 0o600); err != nil {
		t.Fatal(err)
	}
	httpOpts := InstallOptions{HomeDir: httpHome, GOOS: "darwin", Executable: "deskpeer"}
	httpTarget, _ := findClientTarget(ClientMagpie, httpOpts)
	if !httpTarget.MCPInstalled || httpTarget.ConfigIssue != "" {
		t.Fatalf("non-stdio Magpie entry must be installed without ConfigIssue, got %+v", httpTarget)
	}
	healedHTTP, err := SelfHealInstalledClients(httpOpts)
	if err != nil || len(healedHTTP) != 0 {
		t.Fatalf("SelfHeal must skip non-stdio Magpie entry, got healed=%v err=%v", healedHTTP, err)
	}
	if err := SetClientReadOnly(ClientMagpie, true, httpOpts); err != nil {
		t.Fatalf("SetClientReadOnly on non-stdio Magpie entry failed: %v", err)
	}
	httpAfter, _ := os.ReadFile(httpLib)
	if string(httpAfter) != httpSeed {
		t.Fatalf("non-stdio Magpie entry was unexpectedly modified:\n%s", httpAfter)
	}

	// 3. Redundant `shared` convergence preserves extra keys inside `shared` (e.g. `env`), and stays idempotent.
	extraHome := t.TempDir()
	extraLib := filepath.Join(extraHome, ".config", "magpie", "library.json")
	if err := os.MkdirAll(filepath.Dir(extraLib), 0o755); err != nil {
		t.Fatal(err)
	}
	extraSeed := `{
  "mcp": [
    {
      "name": "deskpeer",
      "transport": "stdio",
      "command": "deskpeer",
      "args": ["--mcp"],
      "shared": {
        "command": "deskpeer",
        "args": ["--mcp"],
        "env": {"FOO": "bar"}
      }
    }
  ]
}
`
	if err := os.WriteFile(extraLib, []byte(extraSeed), 0o600); err != nil {
		t.Fatal(err)
	}
	extraOpts := InstallOptions{HomeDir: extraHome, GOOS: "darwin", Executable: "deskpeer"}
	if healed, err := SelfHealInstalledClients(extraOpts); err != nil || !slices.Equal(healed, []ClientID{ClientMagpie}) {
		t.Fatalf("expected [magpie] cleanup for shared command/args, got %v err=%v", healed, err)
	}
	rawExtra, _ := os.ReadFile(extraLib)
	var extraRoot map[string]any
	_ = json.Unmarshal(rawExtra, &extraRoot)
	extraEntry := extraRoot["mcp"].([]any)[0].(map[string]any)
	extraShared, ok := extraEntry["shared"].(map[string]any)
	if !ok || extraShared["env"] == nil {
		t.Fatalf("expected extra `env` key inside `shared` to be preserved, got %+v", extraEntry["shared"])
	}
	if _, hasCmd := extraShared["command"]; hasCmd {
		t.Fatalf("expected redundant shared.command removed, got %+v", extraShared)
	}
	if healedAgain, err := SelfHealInstalledClients(extraOpts); err != nil || len(healedAgain) != 0 {
		t.Fatalf("expected zero-op on second run after keeping extra shared keys, got %v err=%v", healedAgain, err)
	}

	// 4. SetClientReadOnly preserves custom flags (`--allow-devices`) AND preserves Magpie `disabled: true` + `shared`.
	roHome := t.TempDir()
	roLib := filepath.Join(roHome, ".config", "magpie", "library.json")
	if err := os.MkdirAll(filepath.Dir(roLib), 0o755); err != nil {
		t.Fatal(err)
	}
	roSeed := `{
  "mcp": [
    {
      "name": "deskpeer",
      "transport": "stdio",
      "command": "deskpeer",
      "args": ["--mcp", "--allow-devices=work-pc"],
      "disabled": true,
      "agents": ["claude"],
      "shared": {
        "command": "D:\\DeskPeer\\DeskPeer.exe",
        "args": ["--mcp"]
      }
    }
  ]
}
`
	if err := os.WriteFile(roLib, []byte(roSeed), 0o600); err != nil {
		t.Fatal(err)
	}
	roOpts := InstallOptions{HomeDir: roHome, GOOS: "darwin", Executable: "deskpeer"}
	if err := SetClientReadOnly(ClientMagpie, true, roOpts); err != nil {
		t.Fatalf("SetClientReadOnly(true): %v", err)
	}
	roRaw, _ := os.ReadFile(roLib)
	var roRoot map[string]any
	_ = json.Unmarshal(roRaw, &roRoot)
	roEntry := roRoot["mcp"].([]any)[0].(map[string]any)
	if roEntry["disabled"] != true {
		t.Fatalf("SetClientReadOnly must NOT clear disabled=true on Magpie entry: %+v", roEntry)
	}
	roArgs, _ := toStringSlice(roEntry["args"])
	if !slices.Equal(roArgs, []string{"--mcp", "--allow-devices=work-pc", "--readonly"}) {
		t.Fatalf("expected preserved custom args + --readonly, got %v", roArgs)
	}
	if _, ok := roEntry["shared"].(map[string]any); !ok {
		t.Fatalf("expected shared preserved by SetClientReadOnly: %+v", roEntry)
	}
	if err := SetClientReadOnly(ClientMagpie, false, roOpts); err != nil {
		t.Fatalf("SetClientReadOnly(false): %v", err)
	}
	roRaw2, _ := os.ReadFile(roLib)
	_ = json.Unmarshal(roRaw2, &roRoot)
	roArgs2, _ := toStringSlice(roRoot["mcp"].([]any)[0].(map[string]any)["args"])
	if !slices.Equal(roArgs2, []string{"--mcp", "--allow-devices=work-pc"}) {
		t.Fatalf("expected --readonly stripped while keeping --allow-devices, got %v", roArgs2)
	}
}
