package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/mcpsrv"
)

func TestSettingsMCPMagpieManagedAwarenessBrokenPathRepairAndBulkSkipIn12TAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	home := t.TempDir()
	appData := t.TempDir()
	magpieDir := filepath.Join(home, ".config", "magpie")
	if err := os.MkdirAll(magpieDir, 0o755); err != nil {
		t.Fatal(err)
	}
	libPath := filepath.Join(magpieDir, "library.json")
	brokenMagpieJSON := `{
  "mcpHub": true,
  "mcp": [
    {
      "name": "deskpeer",
      "transport": "stdio",
      "command": "D:\\Personal\\Tools\\DeskPeer\\DeskPeer\\DeskPeer.exe",
      "args": ["--mcp"],
      "agents": ["claude", "codex"]
    }
  ]
}
`
	if err := os.WriteFile(libPath, []byte(brokenMagpieJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	// Seed a linked fake `deskpeer` CLI in an isolated test bin dir so portable
	// command verification is 100% deterministic regardless of host PATH state.
	testBinDir := filepath.Join(home, ".local", "bin")
	if runtime.GOOS != "windows" {
		fakeAppExe := filepath.Join(t.TempDir(), "DeskPeer.app", "Contents", "MacOS", "DeskPeer")
		if err := os.MkdirAll(filepath.Dir(fakeAppExe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fakeAppExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := mcpsrv.EnsureCLIOnPath(mcpsrv.PathCLIOptions{
			Executable:    fakeAppExe,
			CandidateDirs: []string{testBinDir},
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Seed Claude Code and Codex (managed by Magpie), Claude Desktop (BOTH direct MCPInstalled and managed by Magpie),
	// plus Cursor (present, NOT managed by Magpie).
	claudeCfg := filepath.Join(home, ".claude.json")
	if err := os.WriteFile(claudeCfg, []byte(`{"mcpServers":{"magpie":{"url":"http://127.0.0.1:3425/mcp/magpie/hub/claude"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	codexCfg := filepath.Join(home, ".codex", "config.toml")
	if err := os.WriteFile(codexCfg, []byte("[mcp_servers.magpie]\ncommand = \"/Applications/magpie.app/Contents/MacOS/magpie\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}

	waitMCPIdle := func(st *mcpSettingsState) {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			st.mu.Lock()
			busy := st.busy
			st.mu.Unlock()
			if !busy {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	for _, preset := range []string{"12t", "n4"} {
		// Each preset gets a fresh broken library.json so we can test clicking the real "Repair" button in BOTH themes!
		if err := os.WriteFile(libPath, []byte(brokenMagpieJSON), 0o600); err != nil {
			t.Fatal(err)
		}
		a := newSettingsTestApp(appearanceLight)
		a.accountPrefs.ThemePreset = preset
		a.settingsCategory = settingsCatAIAgent
		st := a.ensureMCPSettingsState()
		st.testHomeDir = home
		st.testAppDataDir = appData
		st.testGOOS = "darwin"
		st.testExecutable = "deskpeer"
		st.testPathCandidateDirs = []string{testBinDir}
		// Simulate WebDAV pull happening after startup self-heal already ran.
		st.testSkipSelfHeal = true
		a.refreshMCPSettings()

		snap := a.buildBridgeMCPSettingsState()
		if !snap.PortableCommand || snap.CommandLine != "deskpeer --mcp" {
			t.Fatalf("preset=%s: expected portable command 'deskpeer --mcp', got portable=%v cmd=%q", preset, snap.PortableCommand, snap.CommandLine)
		}
		// Magpie MUST sort first (index 0) and report Routing 2 clients + foreign_os_path issue.
		if snap.Clients[0].ID != "magpie" || snap.Clients[0].ConfigIssue != "foreign_os_path" || snap.Clients[0].ManagedCount != 2 {
			t.Fatalf("preset=%s: unexpected top Magpie item: %+v", preset, snap.Clients[0])
		}
		// Sidebar badge must reflect danger tone while Magpie has a ConfigIssue.
		if _, tone := a.aiAgentSidebarMeta(); tone != badgeDanger {
			t.Fatalf("preset=%s: expected sidebar danger tone for broken Magpie path, got %v", preset, tone)
		}

		tt := ui.NewTester(a.view, 1280, 1080)
		for _, wantText := range []string{
			"Magpie",
			"Cross-OS PATH",
			"Cross-OS path error",
			"Routing 2 clients",
			"Managed by Magpie",
			"Repair",
		} {
			if !tt.HasText(wantText) {
				t.Fatalf("preset=%s: expected text %q in Settings -> AI Agent UI", preset, wantText)
			}
		}

		// Only Cursor (not managed by Magpie) should have an "Install MCP + Skill" button;
		// Claude Code and Codex are managed by Magpie and must NOT have direct install buttons.
		countExact := func(texts []string, target string) int {
			n := 0
			for _, s := range texts {
				if s == target {
					n++
				}
			}
			return n
		}
		texts := tt.Texts()
		// MyGo ButtonBase emits 2 texts per button (accessibility label + inner text).
		if got := countExact(texts, "Install MCP + Skill"); got != 2 {
			t.Fatalf("preset=%s: expected exactly 1 clickable 'Install MCP + Skill' button (Cursor only, 2 text nodes), got %d", preset, got)
		}

		// Click the real "Repair" button in UI and verify library.json heals and button flips to "Reinstall"!
		if err := tt.Click("Repair"); err != nil {
			t.Fatalf("preset=%s: clicking Repair button failed: %v", preset, err)
		}
		waitMCPIdle(st)
		repairedSnap := a.buildBridgeMCPSettingsState()
		if repairedSnap.Clients[0].ID != "magpie" || repairedSnap.Clients[0].ConfigIssue != "" {
			t.Fatalf("preset=%s: expected Magpie ConfigIssue cleared after clicking Repair, got %+v", preset, repairedSnap.Clients[0])
		}
		if _, tone := a.aiAgentSidebarMeta(); tone != badgeSuccess {
			t.Fatalf("preset=%s: expected sidebar success tone after Repair, got %v", preset, tone)
		}
		ttAfter := ui.NewTester(a.view, 1280, 1080)
		afterTexts := ttAfter.Texts()
		if countExact(afterTexts, "Reinstall") != 2 || countExact(afterTexts, "Repair") != 0 {
			t.Fatalf("preset=%s: expected Repair button to flip to Reinstall after repair (reinstall=%d repair=%d)",
				preset, countExact(afterTexts, "Reinstall"), countExact(afterTexts, "Repair"))
		}
	}

	// Restore broken Magpie JSON to verify bulk "Install All Detected" repairs Magpie,
	// installs unmanaged Cursor, and skips Magpie-managed Claude Code & Codex.
	if err := os.WriteFile(libPath, []byte(brokenMagpieJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newSettingsTestApp(appearanceLight)
	st := a.ensureMCPSettingsState()
	st.testHomeDir = home
	st.testAppDataDir = appData
	st.testGOOS = "darwin"
	st.testExecutable = "deskpeer"
	st.testPathCandidateDirs = []string{testBinDir}
	st.testSkipSelfHeal = true
	a.refreshMCPSettings()
	a.installAllDetectedMCPClientsAsync()
	waitMCPIdle(st)

	claudeAfter, _ := os.ReadFile(claudeCfg)
	if string(claudeAfter) != `{"mcpServers":{"magpie":{"url":"http://127.0.0.1:3425/mcp/magpie/hub/claude"}}}` {
		t.Fatalf("InstallAllDetected must NOT inject direct deskpeer into Magpie-managed Claude Code: %s", claudeAfter)
	}
	codexAfter, _ := os.ReadFile(codexCfg)
	if string(codexAfter) != "[mcp_servers.magpie]\ncommand = \"/Applications/magpie.app/Contents/MacOS/magpie\"\n" {
		t.Fatalf("InstallAllDetected must NOT inject direct deskpeer into Magpie-managed Codex: %s", codexAfter)
	}
	if _, err := os.Stat(filepath.Join(home, ".cursor", "mcp.json")); err != nil {
		t.Fatalf("expected unmanaged Cursor to be installed by InstallAllDetected: %v", err)
	}
	// Magpie itself must now be repaired to portable `deskpeer` with `shared` preserving the Windows command.
	magpieAfter, _ := os.ReadFile(libPath)
	if !containsAll(string(magpieAfter), `"command": "deskpeer"`, `"shared"`, `DeskPeer.exe`) {
		t.Fatalf("expected Magpie library.json repaired to deskpeer with shared backup, got:\n%s", magpieAfter)
	}

	// Fresh InstallAllDetected when Magpie is present (not yet configured) alongside Claude Code & Codex
	// MUST install Magpie first and skip injecting duplicate direct entries into Claude/Codex in the SAME pass!
	freshHome := t.TempDir()
	freshAppData := t.TempDir()
	for _, d := range []string{
		filepath.Join(freshHome, ".config", "magpie"),
		filepath.Join(freshHome, ".claude"),
		filepath.Join(freshHome, ".codex"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	aFresh := newSettingsTestApp(appearanceLight)
	stFresh := aFresh.ensureMCPSettingsState()
	stFresh.testHomeDir = freshHome
	stFresh.testAppDataDir = freshAppData
	stFresh.testGOOS = "darwin"
	stFresh.testExecutable = "deskpeer"
	stFresh.testPathCandidateDirs = []string{testBinDir}
	stFresh.testSkipSelfHeal = true
	aFresh.refreshMCPSettings()
	aFresh.installAllDetectedMCPClientsAsync()
	waitMCPIdle(stFresh)
	if _, err := os.Stat(filepath.Join(freshHome, ".config", "magpie", "library.json")); err != nil {
		t.Fatalf("expected Magpie library.json created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(freshHome, ".claude.json")); !os.IsNotExist(err) {
		t.Fatalf("fresh InstallAllDetected with Magpie must NOT create duplicate direct ~/.claude.json, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(freshHome, ".codex", "config.toml")); !os.IsNotExist(err) {
		t.Fatalf("fresh InstallAllDetected with Magpie must NOT create duplicate direct ~/.codex/config.toml, err=%v", err)
	}

	// Hybrid row (MCPInstalled && ManagedBy != ""): renders disabled Managed by Magpie + clickable Remove,
	// and SetReadOnly skips it while updating Magpie non-destructively.
	hybridHome := t.TempDir()
	hybridAppData := t.TempDir()
	hybridMagpieDir := filepath.Join(hybridHome, ".config", "magpie")
	if err := os.MkdirAll(hybridMagpieDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hybridMagpieDir, "library.json"), []byte(`{"mcp":[{"name":"deskpeer","transport":"stdio","command":"deskpeer","args":["--mcp","--allow-devices=lab"],"agents":["claude"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	hybridClaude := filepath.Join(hybridHome, ".claude.json")
	if err := os.WriteFile(hybridClaude, []byte(`{"mcpServers":{"deskpeer":{"command":"deskpeer","args":["--mcp"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, preset := range []string{"12t", "n4"} {
		aHyb := newSettingsTestApp(appearanceLight)
		aHyb.accountPrefs.ThemePreset = preset
		aHyb.settingsCategory = settingsCatAIAgent
		stHyb := aHyb.ensureMCPSettingsState()
		stHyb.testHomeDir = hybridHome
		stHyb.testAppDataDir = hybridAppData
		stHyb.testGOOS = "darwin"
		stHyb.testExecutable = "deskpeer"
		stHyb.testPathCandidateDirs = []string{testBinDir}
		stHyb.testSkipSelfHeal = true
		aHyb.refreshMCPSettings()
		ttHyb := ui.NewTester(aHyb.view, 1280, 1080)
		if !ttHyb.HasText("Managed by Magpie") || !ttHyb.HasText("Remove") {
			t.Fatalf("preset=%s: expected hybrid row to show Managed by Magpie + Remove", preset)
		}
	}
	aRO := newSettingsTestApp(appearanceLight)
	stRO := aRO.ensureMCPSettingsState()
	stRO.testHomeDir = hybridHome
	stRO.testAppDataDir = hybridAppData
	stRO.testGOOS = "darwin"
	stRO.testExecutable = "deskpeer"
	stRO.testPathCandidateDirs = []string{testBinDir}
	stRO.testSkipSelfHeal = true
	aRO.refreshMCPSettings()
	aRO.setMCPReadOnly(true)
	waitMCPIdle(stRO)
	hybMagpieRaw, _ := os.ReadFile(filepath.Join(hybridMagpieDir, "library.json"))
	if !containsAll(string(hybMagpieRaw), `"--allow-devices=lab"`, `"--readonly"`) {
		t.Fatalf("SetReadOnly must preserve custom args and add --readonly in Magpie, got:\n%s", hybMagpieRaw)
	}
	hybClaudeRaw, _ := os.ReadFile(hybridClaude)
	if containsAll(string(hybClaudeRaw), `"--readonly"`) {
		t.Fatalf("SetReadOnly must skip Magpie-managed direct client entry, got:\n%s", hybClaudeRaw)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if len(sub) == 0 {
			continue
		}
		found := false
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
