package main

import (
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentComposerUnifiedPermissionModeMenuAcrossThemesAndCLIs(t *testing.T) {
	setupSettingsTestLocale(t, "zh")
	isolateThemeHooksForTest(t)

	presets := []struct {
		name   string
		preset string
	}{
		{name: "N4", preset: PresetIDN4},
		{name: "12T", preset: "12t"},
		{name: "Minimal", preset: PresetIDMinimal},
	}

	for _, preset := range presets {
		t.Run(preset.name, func(t *testing.T) {
			a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
			a.accountPrefs.ThemePreset = preset.preset
			cs := &controllerSession{
				app:                    a,
				targetName:             "DESKTOP-P68O8P6",
				agent:                  newSessionAgentStateForKind(protocol.SessionKindAgent),
				heldKeys:               make(map[heldKey]bool),
				suppressedShortcutKeys: make(map[uint32]bool),
				done:                   make(chan struct{}),
			}
			cs.mediaConnected.Store(true)
			a.session = cs

			var (
				mu   sync.Mutex
				sent []protocol.AgentMessage
			)
			cs.agent.sendFn = func(msg protocol.AgentMessage) error {
				mu.Lock()
				sent = append(sent, msg)
				mu.Unlock()
				return nil
			}

			// Mix modern canonical agent (codex), legacy raw-mode agent (claude), and empty-modes agent (deepseek).
			cs.handleAgentCatalog(&protocol.AgentCatalog{
				Agents: []protocol.AgentDescriptor{
					{
						ID: "codex", Name: "OpenAI Codex CLI", Kind: "codex", Available: true,
						SupportsStream: true, SupportsPty: true,
						Modes: []string{"ask", "approve-for-me", "full-access"}, DefaultMode: "ask",
					},
					{
						ID: "claude", Name: "Claude Code CLI", Kind: "claude", Available: true,
						SupportsStream: true, SupportsPty: true,
						Modes: []string{"acceptEdits", "plan", "dontAsk", "default"}, DefaultMode: "acceptEdits",
					},
					{
						ID: "deepseek", Name: "DeepSeek Harness", Kind: "deepseek", Available: true,
						SupportsStream: true, SupportsPty: true,
					},
				},
				AllowedRoots:   []string{"/work/deskpeer"},
				DefaultAgentID: "codex",
				DefaultCwd:     "/work/deskpeer",
			})
			drain()

			tt := ui.NewTester(a.sessionView, 1280, 820)
			tt.Frame()

			// Default mode chip displays verbatim Chinese "请求批准", and the redundant "粘贴截图" button is gone.
			if !tt.HasText("请求批准") {
				t.Fatalf("%s: expected default mode label '请求批准'; texts=%v", preset.name, tt.Texts())
			}
			if tt.HasText("粘贴截图") || tt.HasText("Paste image") {
				t.Fatalf("%s: redundant paste-image toolbar button should be removed; texts=%v", preset.name, tt.Texts())
			}

			// Open approval mode popover and verify all 3 verbatim titles + subtitles.
			if err := tt.Click("请求批准"); err != nil {
				t.Fatalf("%s: failed to click mode menu trigger: %v", preset.name, err)
			}
			tt.Frame()
			wantTexts := []string{
				"请求批准",
				"编辑外部文件和使用互联网时始终询问",
				"帮我批准",
				"仅对检测到的风险操作请求批准",
				"完全访问权限",
				"可不受限制地访问互联网和你电脑上的任何文件",
			}
			for _, w := range wantTexts {
				if !tt.HasText(w) {
					t.Fatalf("%s: approval mode popover missing exact copy %q; texts=%v", preset.name, w, tt.Texts())
				}
			}

			// Choose "完全访问权限" on modern Codex -> sends canonical "full-access".
			if err := tt.ChooseMenuItem("完全访问权限"); err != nil {
				t.Fatalf("%s: failed to choose '完全访问权限': %v", preset.name, err)
			}
			drain()
			tt.Frame()
			if got := cs.agentSnapshot().SelectedMode; got != uibridge.AgentModeFullAccess {
				t.Fatalf("%s/codex: selectedMode = %q, want %q", preset.name, got, uibridge.AgentModeFullAccess)
			}
			if !tt.HasText("完全访问权限") {
				t.Fatalf("%s/codex: trigger pill did not update to '完全访问权限'; texts=%v", preset.name, tt.Texts())
			}
			if !cs.submitAgentDraft("check host") {
				t.Fatalf("%s/codex: submitAgentDraft failed", preset.name)
			}
			drain()

			// Switch to legacy Claude host descriptor (advertises only raw modes) -> still shows unified 3-tier shell and maps safely.
			cs.selectAgent("claude")
			drain()
			tt.Frame()
			if !tt.HasText("请求批准") {
				t.Fatalf("%s/claude: expected unified default label '请求批准'; texts=%v", preset.name, tt.Texts())
			}
			if err := tt.Click("请求批准"); err != nil {
				t.Fatalf("%s/claude: click mode trigger failed: %v", preset.name, err)
			}
			if err := tt.ChooseMenuItem("帮我批准"); err != nil {
				t.Fatalf("%s/claude: choose '帮我批准' failed: %v", preset.name, err)
			}
			drain()
			if got := cs.agentSnapshot().SelectedMode; got != "dontAsk" {
				t.Fatalf("%s/claude (legacy host): selectedMode = %q, want closest advertised 'dontAsk'", preset.name, got)
			}

			// Switch to DeepSeek with empty Modes slice -> unified 3-tier menu STILL appears and selects canonical wire value.
			cs.selectAgent("deepseek")
			drain()
			tt.Frame()
			if !tt.HasText("请求批准") {
				t.Fatalf("%s/deepseek: expected unified mode menu even when descriptor.Modes is empty; texts=%v", preset.name, tt.Texts())
			}
			if err := tt.Click("请求批准"); err != nil {
				t.Fatalf("%s/deepseek: click mode trigger failed: %v", preset.name, err)
			}
			if err := tt.ChooseMenuItem("帮我批准"); err != nil {
				t.Fatalf("%s/deepseek: choose '帮我批准' failed: %v", preset.name, err)
			}
			drain()
			if got := cs.agentSnapshot().SelectedMode; got != uibridge.AgentModeApproveForMe {
				t.Fatalf("%s/deepseek: selectedMode = %q, want %q", preset.name, got, uibridge.AgentModeApproveForMe)
			}

			mu.Lock()
			var codexRunMode string
			for _, m := range sent {
				if m.Type == protocol.AgentMsgRun && m.AgentID == "codex" {
					codexRunMode = m.Mode
				}
			}
			mu.Unlock()
			if codexRunMode != uibridge.AgentModeFullAccess {
				t.Fatalf("%s: AgentMsgRun.Mode for codex = %q, want %q", preset.name, codexRunMode, uibridge.AgentModeFullAccess)
			}
		})
	}
}
