package main

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/hostsession"
)

func TestSettingsMCPGuardrailsAndAuditTimelineIn12TAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	for _, preset := range []string{"12t", "n4"} {
		for _, mode := range []int{appearanceLight, appearanceDark} {
			dir := t.TempDir()
			guardPath := filepath.Join(dir, "mcp-guardrails.json")
			auditPath := filepath.Join(dir, "mcp-audit-timeline.json")

			if err := hostsession.AppendMCPAuditEntry(auditPath, hostsession.MCPAuditEntry{
				Timestamp: time.Now().Unix(),
				Kind:      "guardrail",
				TargetApp: "1password",
				Summary:   "Blocked input on 1Password vault",
				Blocked:   true,
			}); err != nil {
				t.Fatalf("seed audit entry: %v", err)
			}

			a := newSettingsTestApp(mode)
			a.accountPrefs.ThemePreset = preset
			a.settingsCategory = settingsCatAIAgent
			st := a.ensureMCPSettingsState()
			st.testHomeDir = dir
			st.testAppDataDir = dir
			st.testGuardrailPath = guardPath
			st.testAuditPath = auditPath
			a.refreshMCPSettings()

			tt := ui.NewTester(a.view, 1280, 1400)
			if !tt.HasText("AI App Guardrails & Audit") {
				t.Fatalf("preset=%s mode=%v: missing guardrails card title", preset, mode)
			}
			if !tt.HasText("1password") || !tt.HasText("wechat") {
				t.Fatalf("preset=%s mode=%v: missing default built-in sensitive blacklist chips", preset, mode)
			}
			if !tt.HasText("Show AI Audit Timeline (1)") {
				t.Fatalf("preset=%s mode=%v: expected collapsed audit timeline toggle with count 1", preset, mode)
			}

			// Exercise real UI clicks for rule removal, mode switch, and audit timeline controls.
			if err := tt.Click("Remove 1password"); err != nil {
				t.Fatalf("preset=%s mode=%v: click Remove 1password failed: %v", preset, mode, err)
			}
			pol, err := hostsession.LoadMCPGuardrailPolicy(guardPath)
			if err != nil {
				t.Fatalf("load saved policy after chip removal: %v", err)
			}
			if slices.Contains(pol.BlockedApps, "1password") {
				t.Fatalf("preset=%s: expected 1password removed via UI click", preset)
			}

			// Set draft and click the real "Add Rule" button.
			act := a.buildBridgeMCPSettingsActions()
			act.SetGuardrailRuleDraft("MyCustomBank")
			tt = ui.NewTester(a.view, 1280, 1400)
			if err := tt.Click("Add Rule"); err != nil {
				t.Fatalf("preset=%s mode=%v: click Add Rule failed: %v", preset, mode, err)
			}
			pol, _ = hostsession.LoadMCPGuardrailPolicy(guardPath)
			if !slices.Contains(pol.BlockedApps, "mycustombank") {
				t.Fatalf("preset=%s: expected mycustombank saved via Add Rule click, got %v", preset, pol.BlockedApps)
			}

			// Click the real toggle row for confirmed file deletion.
			if err := tt.Click("Allow confirmed file deletion"); err != nil {
				t.Fatalf("preset=%s mode=%v: click Allow confirmed file deletion failed: %v", preset, mode, err)
			}
			pol, _ = hostsession.LoadMCPGuardrailPolicy(guardPath)
			if pol.EffectiveAllowDestructiveFS() {
				t.Fatalf("preset=%s: expected AllowDestructiveFS=false after clicking toggle", preset)
			}

			// Click the real segmented control to switch to strict whitelist mode.
			if err := tt.Click("Whitelist only"); err != nil {
				t.Fatalf("preset=%s mode=%v: click Whitelist only failed: %v", preset, mode, err)
			}
			act.SetGuardrailRuleDraft("vscode")
			tt = ui.NewTester(a.view, 1280, 1500)
			if err := tt.Click("Add Rule"); err != nil {
				t.Fatalf("preset=%s mode=%v: click Add Rule in whitelist mode failed: %v", preset, mode, err)
			}
			tt = ui.NewTester(a.view, 1280, 1500)
			if !tt.HasText("Allowed apps (strict whitelist)") || !tt.HasText("vscode") {
				t.Fatalf("preset=%s mode=%v: whitelist mode UI did not reflect allowed app", preset, mode)
			}

			// Click real audit timeline toggle to expand, verify blocked entry, then click Clear and Reset Defaults.
			if err := tt.Click("Show AI Audit Timeline (1)"); err != nil {
				t.Fatalf("preset=%s mode=%v: click Show AI Audit Timeline failed: %v", preset, mode, err)
			}
			tt = ui.NewTester(a.view, 1280, 1600)
			if !tt.HasText("Hide AI Audit Timeline (1)") || !tt.HasText("Blocked input on 1Password vault") || !tt.HasText("Blocked") {
				t.Fatalf("preset=%s mode=%v: expanded audit timeline missing blocked entry", preset, mode)
			}
			if err := tt.Click("Clear"); err != nil {
				t.Fatalf("preset=%s mode=%v: click Clear audit failed: %v", preset, mode, err)
			}
			if err := tt.Click("Reset Defaults"); err != nil {
				t.Fatalf("preset=%s mode=%v: click Reset Defaults failed: %v", preset, mode, err)
			}
			pol, _ = hostsession.LoadMCPGuardrailPolicy(guardPath)
			if pol.EffectiveMode() != hostsession.MCPGuardrailModeBlacklist || !pol.EffectiveAllowDestructiveFS() || !slices.Contains(pol.BlockedApps, "1password") {
				t.Fatalf("preset=%s: reset guardrails did not restore defaults: %+v", preset, pol)
			}
			entries, _ := hostsession.LoadMCPAuditTimeline(auditPath, 50)
			if len(entries) != 0 {
				t.Fatalf("preset=%s: expected cleared audit timeline, got %d", preset, len(entries))
			}
		}
	}
}
