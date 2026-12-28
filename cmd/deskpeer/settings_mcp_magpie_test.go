package main

import (
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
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
		t.Fatalf("timed out waiting for MCP settings operation to become idle")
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
		// Sidebar badge must reflect effective routed client count (2 MCP) and danger tone while Magpie has a ConfigIssue.
		if meta, tone := a.aiAgentSidebarMeta(); meta != "2 MCP" || tone != badgeDanger {
			t.Fatalf("preset=%s: expected sidebar '2 MCP' danger tone for broken Magpie path, got (%q, %v)", preset, meta, tone)
		}

		tt := ui.NewTester(a.view, 1280, 1080)
		for _, wantText := range []string{
			"2 MCP",
			"Magpie",
			"Cross-OS PATH",
			"Cross-OS path error",
			"Routed via Magpie (2)",
			"Claude Code",
			"OpenAI Codex",
			"Other detected clients",
			"Cursor",
			"Repair",
		} {
			if !tt.HasText(wantText) {
				t.Fatalf("preset=%s: expected text %q in Settings -> AI Agent UI", preset, wantText)
			}
		}

		// Only Cursor (not managed by Magpie) should have an "Install MCP + Skill" button;
		// Claude Code and Codex are folded inside the Magpie Hub Card with zero redundant "Managed by Magpie" buttons.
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
		if got := countExact(texts, "Managed by Magpie"); got != 0 {
			t.Fatalf("preset=%s: expected zero redundant 'Managed by Magpie' flat rows/buttons when folded into Magpie card, got %d", preset, got)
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
		if meta, tone := a.aiAgentSidebarMeta(); meta != "2 MCP" || tone != badgeSuccess {
			t.Fatalf("preset=%s: expected sidebar '2 MCP' success tone after Repair, got (%q, %v)", preset, meta, tone)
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

	// Hybrid client (both local deskpeer entry — e.g. Magpie direct sync into Claude Desktop/Claude Code —
	// and ManagedBy == "magpie"): folded cleanly into the Magpie Hub Card with NO duplicate Remove button
	// and deduplicated effective sidebar count (1 MCP, NOT 2 MCP), while SetReadOnly updates Magpie only.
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
	countExactGlobal := func(texts []string, target string) int {
		n := 0
		for _, s := range texts {
			if s == target {
				n++
			}
		}
		return n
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
		if meta, tone := aHyb.aiAgentSidebarMeta(); meta != "1 MCP" || tone != badgeSuccess {
			t.Fatalf("preset=%s: expected deduplicated sidebar '1 MCP' (not 2 MCP) for Magpie-synced client, got (%q, %v)", preset, meta, tone)
		}
		ttHyb := ui.NewTester(aHyb.view, 1280, 1080)
		hybTexts := ttHyb.Texts()
		if !ttHyb.HasText("1 MCP") || !ttHyb.HasText("Routed via Magpie (1)") || !ttHyb.HasText("Claude Code") {
			t.Fatalf("preset=%s: expected sidebar '1 MCP' and Magpie-synced client folded inside Magpie Hub Card", preset)
		}
		// Only Magpie itself should have a Remove button (2 text nodes), NOT a second confusing Remove on Claude Code.
		if got := countExactGlobal(hybTexts, "Remove"); got != 2 {
			t.Fatalf("preset=%s: expected exactly 1 Remove button (Magpie only = 2 text nodes), got %d", preset, got)
		}
		if got := countExactGlobal(hybTexts, "Managed by Magpie"); got != 0 {
			t.Fatalf("preset=%s: expected zero redundant 'Managed by Magpie' buttons, got %d", preset, got)
		}
	}
	// Independent local ConfigIssue on a Magpie-managed child while Magpie itself is healthy
	// MUST surface an actionable Repair button in BOTH 12T and N4 so the panel matches the sidebar danger tone.
	if err := os.WriteFile(hybridClaude, []byte(`{"mcpServers":{"deskpeer":{"command":"D:\\Broken\\DeskPeer.exe","args":["--mcp"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, preset := range []string{"12t", "n4"} {
		aChildErr := newSettingsTestApp(appearanceLight)
		aChildErr.accountPrefs.ThemePreset = preset
		aChildErr.settingsCategory = settingsCatAIAgent
		stCE := aChildErr.ensureMCPSettingsState()
		stCE.testHomeDir = hybridHome
		stCE.testAppDataDir = hybridAppData
		stCE.testGOOS = "darwin"
		stCE.testExecutable = "deskpeer"
		stCE.testPathCandidateDirs = []string{testBinDir}
		stCE.testSkipSelfHeal = true
		aChildErr.refreshMCPSettings()
		if meta, tone := aChildErr.aiAgentSidebarMeta(); meta != "1 MCP" || tone != badgeDanger {
			t.Fatalf("preset=%s: expected sidebar '1 MCP' danger for broken child config, got (%q, %v)", preset, meta, tone)
		}
		ttCE := ui.NewTester(aChildErr.view, 1280, 1080)
		if !ttCE.HasText("Cross-OS path error") || !ttCE.HasText("Repair") {
			t.Fatalf("preset=%s: expected independent broken managed child to show Cross-OS path error + Repair", preset)
		}
	}
	// Restore clean hybridClaude before SetReadOnly check.
	if err := os.WriteFile(hybridClaude, []byte(`{"mcpServers":{"deskpeer":{"command":"deskpeer","args":["--mcp"]}}}`), 0o600); err != nil {
		t.Fatal(err)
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

func TestSettingsMCPMagpieRenderZhHansPreview(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")

	home := t.TempDir()
	appData := t.TempDir()
	magpieDir := filepath.Join(home, ".config", "magpie")
	if err := os.MkdirAll(filepath.Join(magpieDir, "library", "skills", "deskpeer"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(magpieDir, "library", "skills", "deskpeer", "SKILL.md"), []byte("# deskpeer\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(magpieDir, "library.json"), []byte(`{
  "mcpHub": true,
  "mcp": [
    {
      "name": "deskpeer",
      "transport": "stdio",
      "command": "deskpeer",
      "args": ["--mcp"],
      "agents": ["claude-desktop", "claude", "codex", "antigravity", "opencode", "copilot"]
    }
  ]
}
`), 0o600); err != nil {
		t.Fatal(err)
	}

	testBinDir := filepath.Join(home, ".local", "bin")
	if runtime.GOOS != "windows" {
		fakeAppExe := filepath.Join(t.TempDir(), "DeskPeer.app", "Contents", "MacOS", "DeskPeer")
		_ = os.MkdirAll(filepath.Dir(fakeAppExe), 0o755)
		_ = os.WriteFile(fakeAppExe, []byte("#!/bin/sh\n"), 0o755)
		_, _ = mcpsrv.EnsureCLIOnPath(mcpsrv.PathCLIOptions{Executable: fakeAppExe, CandidateDirs: []string{testBinDir}})
	}

	// Mirror user's real macOS setup: 6 Magpie-managed clients (including Magpie direct-synced Claude Desktop) + unmanaged Windsurf.
	claudeDesktopCfg := filepath.Join(appData, "Claude", "claude_desktop_config.json")
	_ = os.MkdirAll(filepath.Dir(claudeDesktopCfg), 0o755)
	_ = os.WriteFile(claudeDesktopCfg, []byte(`{"mcpServers":{"deskpeer":{"command":"deskpeer","args":["--mcp"]}}}`), 0o600)
	_ = os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers":{"magpie":{"url":"http://127.0.0.1:3425/mcp/magpie/hub/claude"}}}`), 0o600)
	_ = os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("[mcp_servers.magpie]\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(home, ".gemini", "config"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".gemini", "config", "mcp_config.json"), []byte(`{}`), 0o600)
	_ = os.MkdirAll(filepath.Join(home, ".config", "opencode"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".config", "opencode", "opencode.json"), []byte(`{}`), 0o600)
	vscodeCfg := filepath.Join(appData, "Code", "User", "mcp.json")
	_ = os.MkdirAll(filepath.Dir(vscodeCfg), 0o755)
	_ = os.WriteFile(vscodeCfg, []byte(`{}`), 0o600)
	windsurfCfg := filepath.Join(home, ".codeium", "windsurf", "mcp_config.json")
	_ = os.MkdirAll(filepath.Dir(windsurfCfg), 0o755)
	_ = os.WriteFile(windsurfCfg, []byte(`{}`), 0o600)

	previewDir := os.Getenv("DESKPEER_MCP_PREVIEW_DIR")
	for _, preset := range []string{"12t", PresetIDN4} {
		a := newSettingsTestApp(appearanceLight)
		a.accountPrefs.ThemePreset = preset
		a.user = client.User{ID: "u-preview", Email: "user@example.com"}
		a.settingsCategory = settingsCatAIAgent
		a.updates.phase = updateAvailable
		a.updates.release = &mygo.Update{Version: "0.1.66"}
		a.availableUpdateVersion = "v0.1.66"
		st := a.ensureMCPSettingsState()
		st.testHomeDir = home
		st.testAppDataDir = appData
		st.testGOOS = "darwin"
		st.testExecutable = "deskpeer"
		st.testPathCandidateDirs = []string{testBinDir}
		st.testSkipSelfHeal = true
		a.refreshMCPSettings()

		if meta, tone := a.aiAgentSidebarMeta(); meta != "6 MCP" || tone != badgeSuccess {
			t.Fatalf("preset=%s: expected sidebar '6 MCP' success, got (%q, %v)", preset, meta, tone)
		}
		tt := ui.NewTester(func(c *ui.Context) {
			if preset == PresetIDN4 {
				a.renderN4View(c)
			} else {
				a.view(c)
			}
		}, 1220, 860)

		for _, want := range []string{"Magpie", "已统一托管 6 个客户端", "Claude Desktop", "Claude Code", "OpenAI Codex", "Antigravity", "OpenCode", "其他已检测客户端", "Windsurf", "6 MCP"} {
			if !tt.HasText(want) {
				t.Fatalf("preset=%s: missing %q in zh-Hans preview; texts=%v", preset, want, tt.Texts())
			}
		}
		if tt.HasText("由 Magpie 托管") {
			t.Fatalf("preset=%s: must not render redundant '由 Magpie 托管' flat rows", preset)
		}
		if preset == PresetIDN4 && (tt.HasText("vv0.1.66") || !tt.HasText("v0.1.66")) {
			t.Fatalf("n4: expected single-v v0.1.66 in top bar, texts=%v", tt.Texts())
		}
		if previewDir != "" {
			_ = os.MkdirAll(previewDir, 0o755)
			outPath := filepath.Join(previewDir, preset+"-mcp-magpie.png")
			f, err := os.Create(outPath)
			if err != nil {
				t.Fatalf("create %s: %v", outPath, err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				_ = f.Close()
				t.Fatalf("encode %s: %v", outPath, err)
			}
			_ = f.Close()
		}
	}
}

func TestSettingsMCPMagpieOverflowCollapseAndExpand12TAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")

	// Build a realistic 14-client Magpie-managed list (13 built-in clients + 1 extra custom agent).
	managedIDs := []mcpsrv.ClientID{
		mcpsrv.ClientClaudeCode, mcpsrv.ClientCodex, mcpsrv.ClientAntigravity,
		mcpsrv.ClientCursor, mcpsrv.ClientGeminiCLI, mcpsrv.ClientOpenCode,
		mcpsrv.ClientClaudeDesktop, mcpsrv.ClientWindsurf, mcpsrv.ClientVSCode,
		mcpsrv.ClientCline, mcpsrv.ClientRooCode, mcpsrv.ClientKiro,
		mcpsrv.ClientZed, mcpsrv.ClientID("Trae"),
	}
	clients := []mcpsrv.ClientTarget{
		{
			ID:             mcpsrv.ClientMagpie,
			Name:           "Magpie",
			ConfigPath:     "/Users/demo/.config/magpie/library.json",
			SkillPath:      "/Users/demo/.config/magpie/library/skills/deskpeer/SKILL.md",
			ClientPresent:  true,
			MCPInstalled:   true,
			SkillInstalled: true,
			ManagedClients: managedIDs,
		},
		{ID: mcpsrv.ClientClaudeCode, Name: "Claude Code", ClientPresent: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientCodex, Name: "OpenAI Codex", ClientPresent: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientAntigravity, Name: "Antigravity", ClientPresent: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientCursor, Name: "Cursor", ClientPresent: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientGeminiCLI, Name: "Gemini CLI", ClientPresent: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientOpenCode, Name: "OpenCode", ClientPresent: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientClaudeDesktop, Name: "Claude Desktop", ClientPresent: true, MCPInstalled: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientWindsurf, Name: "Windsurf", ClientPresent: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientVSCode, Name: "VS Code (Copilot MCP)", ClientPresent: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientCline, Name: "Cline", ClientPresent: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientRooCode, Name: "Roo Code", ClientPresent: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientKiro, Name: "Kiro", ClientPresent: true, ManagedBy: "magpie"},
		{ID: mcpsrv.ClientZed, Name: "Zed", ClientPresent: true, ManagedBy: "magpie"},
	}

	previewDir := os.Getenv("DESKPEER_MCP_PREVIEW_DIR")
	savePNG := func(name string, tt *ui.Tester) {
		if previewDir == "" {
			return
		}
		_ = os.MkdirAll(previewDir, 0o755)
		if f, err := os.Create(filepath.Join(previewDir, name)); err == nil {
			_ = png.Encode(f, tt.Image())
			_ = f.Close()
		}
	}

	for _, preset := range []string{"12t", PresetIDN4} {
		a := newSettingsTestApp(appearanceLight)
		a.accountPrefs.ThemePreset = preset
		a.user = client.User{ID: "u-overflow", Email: "user@example.com"}
		a.settingsCategory = settingsCatAIAgent
		a.updates.phase = updateAvailable
		a.updates.release = &mygo.Update{Version: "0.1.66"}
		a.availableUpdateVersion = "v0.1.66"
		st := a.ensureMCPSettingsState()
		st.mu.Lock()
		st.loaded = true
		st.commandLine = "deskpeer --mcp"
		st.portableCommand = true
		st.mcpAuthReady = true
		st.clients = append([]mcpsrv.ClientTarget(nil), clients...)
		st.mu.Unlock()

		if meta, tone := a.aiAgentSidebarMeta(); meta != "14 MCP" || tone != badgeSuccess {
			t.Fatalf("preset=%s: expected sidebar '14 MCP' success, got (%q, %v)", preset, meta, tone)
		}

		render := func(c *ui.Context) {
			if preset == PresetIDN4 {
				a.renderN4View(c)
			} else {
				a.view(c)
			}
		}

		// 1. Collapsed by default: first 6 visible + "+8 展开", 7th..14th hidden.
		tt := ui.NewTester(render, 1220, 860)
		for _, want := range []string{"14 MCP", "已统一托管 14 个客户端", "Claude Code", "OpenCode", "+8 展开"} {
			if !tt.HasText(want) {
				t.Fatalf("preset=%s collapsed: missing %q; texts=%v", preset, want, tt.Texts())
			}
		}
		for _, hidden := range []string{"Claude Desktop", "Windsurf", "Zed", "Trae", "收起"} {
			if tt.HasText(hidden) {
				t.Fatalf("preset=%s collapsed: expected %q hidden behind +8 展开", preset, hidden)
			}
		}
		savePNG(preset+"-mcp-magpie-14-collapsed.png", tt)

		// 2. Click "+8 展开" -> all 14 visible + "收起".
		if err := tt.Click("+8 展开"); err != nil {
			t.Fatalf("preset=%s: click +8 展开 failed: %v", preset, err)
		}
		tt.Frame()
		for _, want := range []string{"Claude Desktop", "Windsurf", "Zed", "Trae", "收起"} {
			if !tt.HasText(want) {
				t.Fatalf("preset=%s expanded: missing %q; texts=%v", preset, want, tt.Texts())
			}
		}
		if tt.HasText("+8 展开") {
			t.Fatalf("preset=%s expanded: +8 展开 must disappear once expanded", preset)
		}
		savePNG(preset+"-mcp-magpie-14-expanded.png", tt)

		// 3. Click "收起" -> back to compact 6 + "+8 展开".
		if err := tt.Click("收起"); err != nil {
			t.Fatalf("preset=%s: click 收起 failed: %v", preset, err)
		}
		tt.Frame()
		if !tt.HasText("+8 展开") || tt.HasText("Zed") {
			t.Fatalf("preset=%s re-collapsed: expected +8 展开 back and Zed hidden", preset)
		}
	}
}
