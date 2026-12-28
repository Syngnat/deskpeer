package mcpsrv

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var allExpected14Clients = []ClientID{
	ClientMagpie,
	ClientClaudeCode,
	ClientCodex,
	ClientAntigravity,
	ClientCursor,
	ClientGeminiCLI,
	ClientOpenCode,
	ClientClaudeDesktop,
	ClientWindsurf,
	ClientVSCode,
	ClientCline,
	ClientRooCode,
	ClientKiro,
	ClientZed,
}

func TestInstallerMatrixAll14ClientsAcrossOSLayouts(t *testing.T) {
	// Poison host APPDATA & XDG_CONFIG_HOME to prove explicit HomeDir never leaks outside TempDir.
	poisonDir := filepath.Join(t.TempDir(), "DO_NOT_TOUCH_HOST_APPDATA")
	t.Setenv("APPDATA", poisonDir)
	t.Setenv("XDG_CONFIG_HOME", poisonDir)

	for _, goos := range []string{"windows", "darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			home := t.TempDir()
			opts := InstallOptions{
				HomeDir:    home,
				GOOS:       goos,
				Executable: "/opt/deskpeer/DeskPeer",
				Args:       []string{"--mcp"},
				WithSkill:  true,
			}

			initialTargets := AllClientTargets(opts)
			if len(initialTargets) != 14 {
				t.Fatalf("GOOS=%s: expected 14 client targets, got %d", goos, len(initialTargets))
			}

			gotIDs := make([]ClientID, 0, len(initialTargets))
			for _, ct := range initialTargets {
				gotIDs = append(gotIDs, ct.ID)
				if !strings.HasPrefix(ct.ConfigPath, home) {
					t.Fatalf("GOOS=%s client=%s: config path %q escaped HomeDir %q", goos, ct.ID, ct.ConfigPath, home)
				}
				if ct.ClientPresent || ct.MCPInstalled || ct.SkillInstalled {
					t.Fatalf("GOOS=%s client=%s: expected clean empty initial state, got %+v", goos, ct.ID, ct)
				}
			}
			for _, wantID := range allExpected14Clients {
				if !slices.Contains(gotIDs, wantID) {
					t.Fatalf("GOOS=%s: missing expected ClientID %q in %v", goos, wantID, gotIDs)
				}
			}

			// Verify OS-specific path expectations.
			byID := func(targets []ClientTarget) map[ClientID]ClientTarget {
				m := make(map[ClientID]ClientTarget, len(targets))
				for _, ct := range targets {
					m[ct.ID] = ct
				}
				return m
			}
			initMap := byID(initialTargets)
			switch goos {
			case "windows":
				wantAppData := filepath.Join(home, "AppData", "Roaming")
				if initMap[ClientClaudeDesktop].ConfigPath != filepath.Join(wantAppData, "Claude", "claude_desktop_config.json") {
					t.Fatalf("unexpected windows claude-desktop path: %s", initMap[ClientClaudeDesktop].ConfigPath)
				}
				if initMap[ClientVSCode].ConfigPath != filepath.Join(wantAppData, "Code", "User", "mcp.json") {
					t.Fatalf("unexpected windows vscode path: %s", initMap[ClientVSCode].ConfigPath)
				}
				if initMap[ClientZed].ConfigPath != filepath.Join(wantAppData, "Zed", "settings.json") {
					t.Fatalf("unexpected windows zed path: %s", initMap[ClientZed].ConfigPath)
				}
			case "darwin":
				wantSupport := filepath.Join(home, "Library", "Application Support")
				if initMap[ClientClaudeDesktop].ConfigPath != filepath.Join(wantSupport, "Claude", "claude_desktop_config.json") {
					t.Fatalf("unexpected darwin claude-desktop path: %s", initMap[ClientClaudeDesktop].ConfigPath)
				}
				if initMap[ClientVSCode].ConfigPath != filepath.Join(wantSupport, "Code", "User", "mcp.json") {
					t.Fatalf("unexpected darwin vscode path: %s", initMap[ClientVSCode].ConfigPath)
				}
				if initMap[ClientZed].ConfigPath != filepath.Join(home, ".config", "zed", "settings.json") {
					t.Fatalf("unexpected darwin zed path: %s", initMap[ClientZed].ConfigPath)
				}
			case "linux":
				wantCfg := filepath.Join(home, ".config")
				if initMap[ClientClaudeDesktop].ConfigPath != filepath.Join(wantCfg, "Claude", "claude_desktop_config.json") {
					t.Fatalf("unexpected linux claude-desktop path: %s", initMap[ClientClaudeDesktop].ConfigPath)
				}
				if initMap[ClientVSCode].ConfigPath != filepath.Join(wantCfg, "Code", "User", "mcp.json") {
					t.Fatalf("unexpected linux vscode path: %s", initMap[ClientVSCode].ConfigPath)
				}
				if initMap[ClientZed].ConfigPath != filepath.Join(wantCfg, "zed", "settings.json") {
					t.Fatalf("unexpected linux zed path: %s", initMap[ClientZed].ConfigPath)
				}
			}

			// Seed every client with realistic pre-existing user configuration and sibling MCP servers.
			for _, ct := range initialTargets {
				if err := os.MkdirAll(filepath.Dir(ct.ConfigPath), 0o755); err != nil {
					t.Fatal(err)
				}
				var seed string
				switch ct.Format {
				case FormatJSONMagpieLibrary:
					seed = `{"mcpHub":true,"instructions":"keep-me","mcp":[{"name":"context7","transport":"http","url":"https://mcp.context7.com/mcp","agents":["claude"]}]}`
				case FormatTOMLCodex:
					seed = "model = \"gpt-5\"\n\n[mcp_servers.other_tool]\ncommand = \"uvx\"\nargs = [\"mcp-other\"]\n"
				case FormatJSONOpenCode:
					seed = `{"$schema":"https://opencode.ai/config.json","mcp":{"other_tool":{"type":"local","command":["npx","other"],"enabled":true}}}`
				case FormatJSONVSCodeServers:
					seed = "{\n  \"inputs\": [\n    {\"id\": \"gh_token\", \"type\": \"promptString\"}\n  ],\n  \"servers\": {\n    \"github\": {\"type\": \"stdio\", \"command\": \"npx\", \"args\": [\"-y\", \"@modelcontextprotocol/server-github\"]}\n  }\n}\n"
				case FormatJSONZedContextSrvs:
					seed = "// Zed settings with JSONC comments and trailing commas\n{\n  \"theme\": \"One Dark\",\n  \"docs_url\": \"https://zed.dev/docs/configuring-zed\",\n  // Existing context server\n  \"context_servers\": {\n    \"postgres\": {\n      \"command\": {\n        \"path\": \"/usr/local/bin/pg-mcp\",\n        \"args\": [\"--readonly\",],\n      },\n    },\n  },\n}\n"
				default:
					seed = `{"userPref":"keep-me","mcpServers":{"other_tool":{"command":"node","args":["index.js"]}}}`
				}
				if err := os.WriteFile(ct.ConfigPath, []byte(seed), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			// Verify detection sees all 13 clients present, 0 installed.
			detectedTargets := AllClientTargets(opts)
			for _, ct := range detectedTargets {
				if !ct.ClientPresent {
					t.Fatalf("GOOS=%s client=%s: expected ClientPresent=true after seeding config", goos, ct.ID)
				}
				if ct.MCPInstalled {
					t.Fatalf("GOOS=%s client=%s: expected MCPInstalled=false before install", goos, ct.ID)
				}
			}

			// Install all 13 clients and verify format-specific schemas & Skill presence.
			for _, ct := range detectedTargets {
				res, err := InstallClient(ct.ID, opts)
				if err != nil {
					t.Fatalf("GOOS=%s InstallClient(%s): %v", goos, ct.ID, err)
				}
				if !res.MCPInstalled {
					t.Fatalf("GOOS=%s client=%s: expected MCPInstalled=true", goos, ct.ID)
				}
				wantSkill := ct.SkillPath != ""
				if res.SkillInstalled != wantSkill {
					t.Fatalf("GOOS=%s client=%s: SkillInstalled=%v, want %v (SkillPath=%q)", goos, ct.ID, res.SkillInstalled, wantSkill, ct.SkillPath)
				}
			}

			// Inspect Magpie, VS Code & Zed schemas specifically.
			magpieRaw, err := os.ReadFile(initMap[ClientMagpie].ConfigPath)
			if err != nil {
				t.Fatal(err)
			}
			var magpieRoot map[string]any
			if err := json.Unmarshal(magpieRaw, &magpieRoot); err != nil {
				t.Fatalf("magpie library.json invalid JSON: %v", err)
			}
			if magpieRoot["instructions"] != "keep-me" || magpieRoot["mcpHub"] != true {
				t.Fatalf("magpie top-level fields clobbered: %+v", magpieRoot)
			}
			magpieMCP, _ := magpieRoot["mcp"].([]any)
			if len(magpieMCP) != 2 {
				t.Fatalf("expected 2 magpie mcp servers (context7 + deskpeer), got %d", len(magpieMCP))
			}
			magpieDP := magpieMCP[1].(map[string]any)
			if magpieDP["name"] != "deskpeer" || magpieDP["transport"] != "stdio" || magpieDP["command"] != opts.Executable {
				t.Fatalf("unexpected magpie deskpeer entry: %+v", magpieDP)
			}

			// Inspect VS Code & Zed schemas specifically.
			vscodeRaw, err := os.ReadFile(initMap[ClientVSCode].ConfigPath)
			if err != nil {
				t.Fatal(err)
			}
			var vscodeRoot map[string]any
			if err := json.Unmarshal(vscodeRaw, &vscodeRoot); err != nil {
				t.Fatalf("vscode mcp.json invalid JSON: %v", err)
			}
			if _, ok := vscodeRoot["inputs"].([]any); !ok {
				t.Fatalf("vscode inputs array clobbered: %+v", vscodeRoot)
			}
			vscodeServers := vscodeRoot["servers"].(map[string]any)
			if _, ok := vscodeServers["github"]; !ok {
				t.Fatalf("vscode sibling github server clobbered: %+v", vscodeServers)
			}
			vscodeDP := vscodeServers["deskpeer"].(map[string]any)
			if vscodeDP["type"] != "stdio" || vscodeDP["command"] != opts.Executable {
				t.Fatalf("unexpected vscode deskpeer entry: %+v", vscodeDP)
			}

			zedRaw, err := os.ReadFile(initMap[ClientZed].ConfigPath)
			if err != nil {
				t.Fatal(err)
			}
			var zedRoot map[string]any
			if err := json.Unmarshal(zedRaw, &zedRoot); err != nil {
				t.Fatalf("zed settings.json invalid JSON: %v", err)
			}
			if zedRoot["theme"] != "One Dark" || zedRoot["docs_url"] != "https://zed.dev/docs/configuring-zed" {
				t.Fatalf("zed sibling settings clobbered: %+v", zedRoot)
			}
			zedCtx := zedRoot["context_servers"].(map[string]any)
			if _, ok := zedCtx["postgres"]; !ok {
				t.Fatalf("zed sibling postgres context_server clobbered: %+v", zedCtx)
			}
			zedDP := zedCtx["deskpeer"].(map[string]any)
			zedCmd := zedDP["command"].(map[string]any)
			if zedCmd["path"] != opts.Executable {
				t.Fatalf("unexpected zed deskpeer command: %+v", zedCmd)
			}

			// Verify status after install across all 13 clients.
			afterInstall := AllClientTargets(opts)
			for _, ct := range afterInstall {
				if !ct.MCPInstalled {
					t.Fatalf("GOOS=%s client=%s: AllClientTargets reported MCPInstalled=false after install", goos, ct.ID)
				}
			}

			// Non-destructive uninstall across all 13 clients.
			for _, ct := range afterInstall {
				res, err := UninstallClient(ct.ID, opts)
				if err != nil {
					t.Fatalf("GOOS=%s UninstallClient(%s): %v", goos, ct.ID, err)
				}
				if res.MCPInstalled || res.SkillInstalled {
					t.Fatalf("GOOS=%s client=%s: expected clean uninstall, got %+v", goos, ct.ID, res)
				}
			}

			// Confirm sibling entries survived uninstall across all 5 formats.
			for _, ct := range initialTargets {
				raw, err := os.ReadFile(ct.ConfigPath)
				if err != nil {
					t.Fatalf("read %s after uninstall: %v", ct.ConfigPath, err)
				}
				switch ct.Format {
				case FormatJSONMagpieLibrary:
					var obj map[string]any
					if err := json.Unmarshal(raw, &obj); err != nil {
						t.Fatal(err)
					}
					if obj["instructions"] != "keep-me" || obj["mcpHub"] != true {
						t.Fatalf("magpie sibling fields lost: %+v", obj)
					}
					mcpArr, _ := obj["mcp"].([]any)
					if len(mcpArr) != 1 {
						t.Fatalf("magpie sibling mcp list corrupted after uninstall: %+v", mcpArr)
					}
				case FormatTOMLCodex:
					s := string(raw)
					if !strings.Contains(s, `model = "gpt-5"`) || !strings.Contains(s, `[mcp_servers.other_tool]`) {
						t.Fatalf("codex sibling config lost after uninstall:\n%s", s)
					}
				case FormatJSONOpenCode:
					var obj map[string]any
					if err := json.Unmarshal(raw, &obj); err != nil {
						t.Fatal(err)
					}
					if _, ok := obj["mcp"].(map[string]any)["other_tool"]; !ok {
						t.Fatalf("opencode sibling server lost: %+v", obj)
					}
				case FormatJSONVSCodeServers:
					var obj map[string]any
					if err := json.Unmarshal(raw, &obj); err != nil {
						t.Fatal(err)
					}
					if _, ok := obj["inputs"]; !ok {
						t.Fatalf("vscode inputs lost: %+v", obj)
					}
					if _, ok := obj["servers"].(map[string]any)["github"]; !ok {
						t.Fatalf("vscode github server lost: %+v", obj)
					}
				case FormatJSONZedContextSrvs:
					var obj map[string]any
					if err := json.Unmarshal(raw, &obj); err != nil {
						t.Fatal(err)
					}
					if obj["theme"] != "One Dark" {
						t.Fatalf("zed theme lost: %+v", obj)
					}
					if _, ok := obj["context_servers"].(map[string]any)["postgres"]; !ok {
						t.Fatalf("zed postgres server lost: %+v", obj)
					}
				default:
					var obj map[string]any
					if err := json.Unmarshal(raw, &obj); err != nil {
						t.Fatal(err)
					}
					if obj["userPref"] != "keep-me" {
						t.Fatalf("%s userPref lost: %+v", ct.ID, obj)
					}
					if _, ok := obj["mcpServers"].(map[string]any)["other_tool"]; !ok {
						t.Fatalf("%s other_tool lost: %+v", ct.ID, obj)
					}
				}
			}
		})
	}

	if _, err := os.Stat(poisonDir); !os.IsNotExist(err) {
		t.Fatalf("expected poisoned host APPDATA dir %q never to be touched", poisonDir)
	}
}

func TestInstallerExplicitAppDataDirOverrideAndNoSkillClientGuard(t *testing.T) {
	home := t.TempDir()
	customAppData := filepath.Join(t.TempDir(), "CustomRoaming")
	opts := InstallOptions{
		HomeDir:    home,
		AppDataDir: customAppData,
		GOOS:       "windows",
		Executable: `C:\Program Files\DeskPeer\DeskPeer.exe`,
		ReadOnly:   true,
		WithSkill:  true,
	}

	res, err := InstallClient(ClientClaudeDesktop, opts)
	if err != nil {
		t.Fatalf("InstallClient(claude-desktop): %v", err)
	}
	wantCfg := filepath.Join(customAppData, "Claude", "claude_desktop_config.json")
	if res.ConfigPath != wantCfg {
		t.Fatalf("got ConfigPath %q, want %q", res.ConfigPath, wantCfg)
	}
	if res.SkillInstalled {
		t.Fatal("claude-desktop has no SkillPath and must report SkillInstalled=false")
	}
	if _, err := InstallSkillOnly(ClientClaudeDesktop, opts); err == nil {
		t.Fatal("expected InstallSkillOnly(claude-desktop) to return an error because SkillPath is empty")
	}
}

func TestInstallerZedFailClosedOnNonStandardCommentsNeverCorruptsConfig(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{
			name:    "hash_comment",
			content: "# non-standard YAML/TOML comment\n{\n  \"theme\": \"Ayu Dark\"\n}\n",
		},
		{
			name:    "unterminated_block_comment",
			content: "/* unclosed comment\n{\n  \"theme\": \"Ayu Dark\"\n}\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			opts := InstallOptions{
				HomeDir:    home,
				GOOS:       "linux",
				Executable: "/usr/bin/DeskPeer",
			}
			zedTarget, ok := findClientTarget(ClientZed, opts)
			if !ok {
				t.Fatal("missing zed client target")
			}
			if err := os.MkdirAll(filepath.Dir(zedTarget.ConfigPath), 0o755); err != nil {
				t.Fatal(err)
			}
			orig := []byte(tc.content)
			if err := os.WriteFile(zedTarget.ConfigPath, orig, 0o600); err != nil {
				t.Fatal(err)
			}

			if _, err := InstallClient(ClientZed, opts); err == nil {
				t.Fatalf("%s: expected InstallClient to fail closed on non-standard syntax", tc.name)
			}
			afterInstall, err := os.ReadFile(zedTarget.ConfigPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(afterInstall, orig) {
				t.Fatalf("%s: user config was mutated after failed install!\ngot:\n%s\nwant:\n%s", tc.name, afterInstall, orig)
			}

			if _, err := UninstallClient(ClientZed, opts); err == nil {
				t.Fatalf("%s: expected UninstallClient to fail closed on non-standard syntax", tc.name)
			}
			afterUninstall, err := os.ReadFile(zedTarget.ConfigPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(afterUninstall, orig) {
				t.Fatalf("%s: user config was mutated after failed uninstall!", tc.name)
			}
		})
	}
}

func TestSelfHealInstalledClientsPreservesFlagsRefreshesSkillAndSkipsUninstalled(t *testing.T) {
	home := t.TempDir()
	staleExe := `C:\Users\alice\Downloads\DeskPeer-0.1.58.exe`
	freshExe := `C:\Program Files\DeskPeer\DeskPeer.exe`
	preservedFlags := []string{"--mcp", "--readonly", "--allow-devices=work-pc,mac-studio"}

	// Install across all 5 distinct formats + Windsurf & Kiro with stale executable path and custom flags.
	installedClients := []ClientID{
		ClientClaudeCode, // json_mcpServers + SKILL.md
		ClientCodex,      // toml_codex + SKILL.md
		ClientOpenCode,   // json_opencode + SKILL.md
		ClientVSCode,     // json_vscode_servers
		ClientZed,        // json_zed_context_servers
		ClientWindsurf,   // json_mcpServers + SKILL.md
		ClientKiro,       // json_mcpServers + SKILL.md
	}

	staleOpts := InstallOptions{
		HomeDir:    home,
		GOOS:       "windows",
		Executable: staleExe,
		Args:       preservedFlags,
		WithSkill:  true,
	}
	for _, id := range installedClients {
		res, err := InstallClient(id, staleOpts)
		if err != nil {
			t.Fatalf("seed InstallClient(%s): %v", id, err)
		}
		if res.SkillPath != "" {
			// Simulate drifted / outdated SKILL.md from an older DeskPeer release.
			if err := os.WriteFile(res.SkillPath, []byte("# Outdated DeskPeer Skill v0.0.1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Pre-create an uninstalled client config (Cursor) with a different MCP server to prove SelfHeal never installs into it.
	cursorTarget, _ := findClientTarget(ClientCursor, staleOpts)
	if err := os.MkdirAll(filepath.Dir(cursorTarget.ConfigPath), 0o755); err != nil {
		t.Fatal(err)
	}
	cursorOrig := []byte(`{"mcpServers":{"playwright":{"command":"npx","args":["@playwright/mcp"]}}}`)
	if err := os.WriteFile(cursorTarget.ConfigPath, cursorOrig, 0o600); err != nil {
		t.Fatal(err)
	}

	// Run self-heal with the upgraded executable path (and default ReadOnly=false in options!).
	healOpts := InstallOptions{
		HomeDir:    home,
		GOOS:       "windows",
		Executable: freshExe,
	}
	healed, err := SelfHealInstalledClients(healOpts)
	if err != nil {
		t.Fatalf("SelfHealInstalledClients failed: %v", err)
	}
	if len(healed) != len(installedClients) {
		t.Fatalf("expected %d healed clients, got %d (%v)", len(installedClients), len(healed), healed)
	}
	for _, wantID := range installedClients {
		if !slices.Contains(healed, wantID) {
			t.Fatalf("expected %s in healed list %v", wantID, healed)
		}
	}

	// Verify every installed client now points to freshExe, kept --readonly & --allow-devices, and has fresh SKILL.md.
	targetsAfter := AllClientTargets(healOpts)
	for _, ct := range targetsAfter {
		if slices.Contains(installedClients, ct.ID) {
			if !ct.MCPInstalled {
				t.Fatalf("client %s lost MCPInstalled after self-heal", ct.ID)
			}
			gotExe, gotArgs, found, rErr := readInstalledMCPCommand(ct)
			if rErr != nil || !found {
				t.Fatalf("client %s readInstalledMCPCommand: found=%v err=%v", ct.ID, found, rErr)
			}
			if gotExe != freshExe {
				t.Fatalf("client %s executable not healed: got %q, want %q", ct.ID, gotExe, freshExe)
			}
			if !slices.Equal(gotArgs, preservedFlags) {
				t.Fatalf("client %s flags not preserved: got %v, want %v", ct.ID, gotArgs, preservedFlags)
			}
			if ct.SkillPath != "" {
				skillBytes, sErr := os.ReadFile(ct.SkillPath)
				if sErr != nil {
					t.Fatalf("client %s read healed SKILL.md: %v", ct.ID, sErr)
				}
				if string(skillBytes) != EmbeddedSkillMarkdown() {
					t.Fatalf("client %s SKILL.md was not refreshed to EmbeddedSkillMarkdown()", ct.ID)
				}
			}
		} else {
			if ct.MCPInstalled || ct.SkillInstalled {
				t.Fatalf("uninstalled client %s must NEVER be auto-installed by SelfHeal: %+v", ct.ID, ct)
			}
		}
	}

	cursorAfter, err := os.ReadFile(cursorTarget.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(cursorAfter, cursorOrig) {
		t.Fatalf("uninstalled cursor config was unexpectedly modified:\n%s", cursorAfter)
	}

	// Second run with identical executable and up-to-date SKILL.md must be a zero-op.
	healedAgain, err := SelfHealInstalledClients(healOpts)
	if err != nil {
		t.Fatalf("second SelfHealInstalledClients failed: %v", err)
	}
	if len(healedAgain) != 0 {
		t.Fatalf("expected 0 healed clients on idempotent second run, got %v", healedAgain)
	}

	// Drift ONLY Windsurf's SKILL.md while keeping executable identical -> only Windsurf should heal.
	wsTarget, _ := findClientTarget(ClientWindsurf, healOpts)
	if err := os.WriteFile(wsTarget.SkillPath, []byte("drifted skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	healedSkillOnly, err := SelfHealInstalledClients(healOpts)
	if err != nil {
		t.Fatalf("skill-only SelfHealInstalledClients failed: %v", err)
	}
	if !slices.Equal(healedSkillOnly, []ClientID{ClientWindsurf}) {
		t.Fatalf("expected only [windsurf] healed on SKILL.md drift, got %v", healedSkillOnly)
	}
	wsSkill, _ := os.ReadFile(wsTarget.SkillPath)
	if string(wsSkill) != EmbeddedSkillMarkdown() {
		t.Fatal("expected windsurf SKILL.md to match EmbeddedSkillMarkdown() after skill-only heal")
	}

	// Transition from GUI binary (--mcp) to standalone deskpeer-agent binary (mcp) must adjust entrypoint arg while keeping flags.
	agentExe := `/usr/local/bin/deskpeer-agent`
	healedToAgent, err := SelfHealInstalledClients(InstallOptions{
		HomeDir:    home,
		GOOS:       "windows",
		Executable: agentExe,
	})
	if err != nil {
		t.Fatalf("agent transition SelfHealInstalledClients failed: %v", err)
	}
	if len(healedToAgent) != len(installedClients) {
		t.Fatalf("expected all %d installed clients healed on agent binary switch, got %v", len(installedClients), healedToAgent)
	}
	codexAfter, _ := findClientTarget(ClientCodex, InstallOptions{HomeDir: home, GOOS: "windows", Executable: agentExe})
	gotCodexExe, gotCodexArgs, _, err := readInstalledMCPCommand(codexAfter)
	if err != nil {
		t.Fatal(err)
	}
	wantAgentArgs := []string{"mcp", "--readonly", "--allow-devices=work-pc,mac-studio"}
	if gotCodexExe != agentExe || !slices.Equal(gotCodexArgs, wantAgentArgs) {
		t.Fatalf("unexpected codex command after agent binary switch: exe=%q args=%v", gotCodexExe, gotCodexArgs)
	}
}

func TestDetectClientPresentDoesNotFalsePositiveGeminiCLIOnAntigravityDir(t *testing.T) {
	home := t.TempDir()
	// Antigravity creates ~/.gemini/antigravity and ~/.gemini/config without installing Gemini CLI.
	for _, sub := range []string{
		filepath.Join(home, ".gemini", "antigravity"),
		filepath.Join(home, ".gemini", "config"),
		filepath.Join(home, ".gemini", "sandbox"),
	} {
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	opts := InstallOptions{
		HomeDir:    home,
		GOOS:       "windows",
		Executable: `C:\DeskPeer\DeskPeer.exe`,
	}
	byID := func(targets []ClientTarget) map[ClientID]ClientTarget {
		m := make(map[ClientID]ClientTarget, len(targets))
		for _, ct := range targets {
			m[ct.ID] = ct
		}
		return m
	}

	got := byID(AllClientTargets(opts))
	if !got[ClientAntigravity].ClientPresent {
		t.Fatal("expected Antigravity ClientPresent=true when ~/.gemini/antigravity exists")
	}
	if got[ClientGeminiCLI].ClientPresent {
		t.Fatal("Gemini CLI MUST NOT be marked ClientPresent=true merely because Antigravity created ~/.gemini")
	}

	// Host CLI detection hint marks Gemini CLI present even before ~/.gemini/settings.json exists.
	optsWithHint := opts
	optsWithHint.DetectedCLIs = map[ClientID]bool{ClientGeminiCLI: true}
	if !byID(AllClientTargets(optsWithHint))[ClientGeminiCLI].ClientPresent {
		t.Fatal("expected Gemini CLI ClientPresent=true when DetectedCLIs reports gemini CLI installed")
	}

	// Gemini CLI's own settings.json, oauth_creds.json, GEMINI.md, or installation_id marks it present
	// even when DetectedCLIs explicitly maps ClientGeminiCLI to false.
	for _, marker := range []string{"settings.json", "oauth_creds.json", "GEMINI.md", "installation_id"} {
		markerHome := t.TempDir()
		if err := os.MkdirAll(filepath.Join(markerHome, ".gemini", "antigravity"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(markerHome, ".gemini", marker), []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
		mOpts := InstallOptions{
			HomeDir:      markerHome,
			GOOS:         "windows",
			Executable:   `C:\DeskPeer\DeskPeer.exe`,
			DetectedCLIs: map[ClientID]bool{ClientGeminiCLI: false},
		}
		if !byID(AllClientTargets(mOpts))[ClientGeminiCLI].ClientPresent {
			t.Fatalf("expected Gemini CLI ClientPresent=true when ~/.gemini/%s exists (even with DetectedCLIs[gemini]=false)", marker)
		}
	}
}
