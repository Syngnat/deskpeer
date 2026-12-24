package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	pf "syngnat.top/deskpeer/internal/portforward"
)

func TestPortForwardTwoLayerManagerInheritanceOverrideAndCrossDeviceConflict(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)
	storePath := filepath.Join(t.TempDir(), "port-forwards.json")
	t.Setenv("DESKPEER_PORT_FORWARDS_PATH", storePath)

	devA := client.Device{ID: "dev-a", Name: "Dev-A", Platform: "windows", Online: true}
	devB := client.Device{ID: "dev-b", Name: "Dev-B", Platform: "linux", Online: true}

	a := newSettingsTestApp(appearanceLight)
	a.devices = []client.Device{devA, devB}
	a.quitting.Store(true)
	mgr := a.ensurePortForwardManager()

	if err := mgr.saveGlobalRule(pf.Rule{
		ID:         "g-mysql",
		Name:       "Company MySQL",
		Direction:  pf.DirectionForward,
		LocalHost:  "127.0.0.1",
		LocalPort:  13306,
		RemoteHost: "127.0.0.1",
		RemotePort: 3306,
		Enabled:    true,
	}); err != nil {
		t.Fatalf("saveGlobalRule: %v", err)
	}

	effA := mgr.effectiveRulesForDevice(devA.ID)
	effB := mgr.effectiveRulesForDevice(devB.ID)
	if len(effA) != 1 || len(effB) != 1 {
		t.Fatalf("both devices must inherit global rule: devA=%d devB=%d", len(effA), len(effB))
	}
	if !effA[0].IsGlobal || effA[0].Overridden || effA[0].Rule.LocalPort != 13306 {
		t.Fatalf("unexpected devA inherited rule: %+v", effA[0])
	}

	// Simulate active connected tunnels on both Dev-A and Dev-B sharing local port 13306.
	muxA := pf.NewMux(pf.MuxOptions{Role: pf.RoleController})
	muxB := pf.NewMux(pf.MuxOptions{Role: pf.RoleController})
	t.Cleanup(func() {
		muxA.Close()
		muxB.Close()
	})
	mgr.mu.Lock()
	mgr.tunnels[devA.ID] = &pfDeviceTunnel{deviceID: devA.ID, device: devA, state: pfTunnelConnected, mode: pfModeStandalone, transportLabel: "P2P", mux: muxA}
	mgr.tunnels[devB.ID] = &pfDeviceTunnel{deviceID: devB.ID, device: devB, state: pfTunnelConnected, mode: pfModeReused, transportLabel: "TURN", mux: muxB}
	syncA := mgr.prepareSyncRulesLocked(devA.ID)
	syncB := mgr.prepareSyncRulesLocked(devB.ID)
	mgr.mu.Unlock()

	if len(syncA) != 1 || !syncA[0].Enabled {
		t.Fatalf("devA sync rule should remain enabled, got %+v", syncA)
	}
	if len(syncB) != 1 || syncB[0].Enabled {
		t.Fatalf("devB colliding sync rule must be disabled to prevent bind fight, got %+v", syncB)
	}
	runtimeID := pf.GlobalRuntimeRuleID("g-mysql")
	conflictMsg := mgr.deviceConflictForRule(devB.ID, runtimeID)
	if !strings.Contains(conflictMsg, "13306") || !strings.Contains(conflictMsg, "Dev-A") {
		t.Fatalf("expected cross-device conflict mentioning port 13306 and Dev-A, got %q", conflictMsg)
	}

	// Bridge state for Dev-B must surface the conflict error cleanly on that rule.
	a.pfUI.open = true
	a.pfUI.deviceID = devB.ID
	a.pfUI.deviceName = devB.Name
	stB := a.buildBridgePortForwardState()
	if len(stB.Rules) != 1 || stB.Rules[0].State != pf.RuleStateError || stB.Rules[0].ErrorText != conflictMsg {
		t.Fatalf("bridge state for Dev-B did not surface conflict error: %+v", stB.Rules)
	}

	// Active tunnels overview must report both connected devices.
	overviews := mgr.activeTunnelOverviews()
	if len(overviews) != 2 || overviews[0].DeviceName != "Dev-A" || overviews[1].DeviceName != "Dev-B" {
		t.Fatalf("unexpected activeTunnelOverviews: %+v", overviews)
	}

	// Override Dev-B's local port to 23306 -> resolves conflict without mutating global or Dev-A.
	if err := mgr.saveGlobalOverride(devB, "g-mysql", pf.GlobalRuleOverride{LocalPort: 23306}); err != nil {
		t.Fatalf("saveGlobalOverride: %v", err)
	}
	if got := mgr.deviceConflictForRule(devB.ID, runtimeID); got != "" {
		t.Fatalf("expected conflict cleared after port override, got %q", got)
	}
	effA = mgr.effectiveRulesForDevice(devA.ID)
	effB = mgr.effectiveRulesForDevice(devB.ID)
	if effA[0].Rule.LocalPort != 13306 || effA[0].Overridden {
		t.Fatalf("Dev-B override mutated Dev-A: %+v", effA[0])
	}
	if effB[0].Rule.LocalPort != 23306 || !effB[0].Overridden {
		t.Fatalf("Dev-B override not applied: %+v", effB[0])
	}
	globals := mgr.globalRulesSnapshot()
	if len(globals) != 1 || globals[0].LocalPort != 13306 {
		t.Fatalf("Dev-B override mutated global template: %+v", globals)
	}

	// Disabling inheritance hides global rules only on Dev-B; re-enabling restores override.
	if err := mgr.setDeviceInheritGlobal(devB, false); err != nil {
		t.Fatalf("setDeviceInheritGlobal(false): %v", err)
	}
	if got := mgr.effectiveRulesForDevice(devB.ID); len(got) != 0 {
		t.Fatalf("Dev-B should have 0 rules when inherit=false, got %+v", got)
	}
	if got := mgr.effectiveRulesForDevice(devA.ID); len(got) != 1 {
		t.Fatalf("Dev-A should still inherit global rules, got %+v", got)
	}
	if err := mgr.setDeviceInheritGlobal(devB, true); err != nil {
		t.Fatalf("setDeviceInheritGlobal(true): %v", err)
	}
	if got := mgr.effectiveRulesForDevice(devB.ID); len(got) != 1 || got[0].Rule.LocalPort != 23306 || !got[0].Overridden {
		t.Fatalf("re-enabling inheritance lost Dev-B override: %+v", got)
	}

	// Resetting override restores global default port 13306.
	if err := mgr.resetGlobalOverride(devB, "g-mysql"); err != nil {
		t.Fatalf("resetGlobalOverride: %v", err)
	}
	if got := mgr.effectiveRulesForDevice(devB.ID); len(got) != 1 || got[0].Rule.LocalPort != 13306 || got[0].Overridden {
		t.Fatalf("resetGlobalOverride did not restore default: %+v", got)
	}
}

func TestPortForwardWorkbenchTabSettingsPageAndModalOverrideAcrossThemes(t *testing.T) {
	isolateThemeHooksForTest(t)

	for _, lang := range []struct {
		tag           string
		pfTab         string
		openPFCTA     string
		globalCard    string
		addGlobalBtn  string
		inheritLabel  string
		inheritedPill string
		overridePill  string
		globalJumpBtn string
		overrideTitle string
		resetBtn      string
	}{
		{
			tag:           "en",
			pfTab:         "Port forwarding",
			openPFCTA:     "Open Port Forwarding",
			globalCard:    "Global Mapping Rules",
			addGlobalBtn:  "Add global rule",
			inheritLabel:  "Inherit global rules",
			inheritedPill: "Inherited",
			overridePill:  "Overridden",
			globalJumpBtn: "Global rules",
			overrideTitle: "Override global rule (this device only)",
			resetBtn:      "Reset to global",
		},
		{
			tag:           "zh-Hans",
			pfTab:         "端口转发",
			openPFCTA:     "打开端口转发",
			globalCard:    "全局端口映射规则",
			addGlobalBtn:  "新增全局规则",
			inheritLabel:  "继承全局规则",
			inheritedPill: "全局",
			overridePill:  "已覆写",
			globalJumpBtn: "管理全局规则",
			overrideTitle: "覆写全局规则（仅对当前设备生效）",
			resetBtn:      "恢复全局默认",
		},
	} {
		for _, preset := range []string{"12t", PresetIDMinimal, PresetIDN4} {
			t.Run(preset+"/"+lang.tag, func(t *testing.T) {
				setupSettingsTestLocale(t, lang.tag)
				storePath := filepath.Join(t.TempDir(), "port-forwards.json")
				t.Setenv("DESKPEER_PORT_FORWARDS_PATH", storePath)

				dev := client.Device{ID: "dev-work-1", Name: "Work-PC", Platform: "windows", Online: false}
				a := newSettingsTestApp(appearanceLight)
				a.accountPrefs.ThemePreset = preset
				a.activeNav = navWorkspace
				a.devices = []client.Device{dev}
				a.selected = dev.ID
				a.quitting.Store(true)

				mgr := a.ensurePortForwardManager()
				if err := mgr.saveGlobalRule(pf.Rule{
					ID:         "g-ssh",
					Name:       "Office SSH",
					Direction:  pf.DirectionForward,
					LocalHost:  "127.0.0.1",
					LocalPort:  2222,
					RemoteHost: "127.0.0.1",
					RemotePort: 22,
					Enabled:    true,
				}); err != nil {
					t.Fatalf("saveGlobalRule: %v", err)
				}
				if err := mgr.saveGlobalOverride(dev, "g-ssh", pf.GlobalRuleOverride{LocalPort: 12222}); err != nil {
					t.Fatalf("saveGlobalOverride: %v", err)
				}

				// 1. Workbench 1-click Port forwarding button opens the modal immediately across all 3 themes (even offline).
				tt := ui.NewTester(a.view, 1060, 700)
				if err := tt.Click(lang.pfTab); err != nil {
					t.Fatalf("%s click 1-click %q button: %v; texts=%v", preset, lang.pfTab, err, tt.Texts())
				}
				if !a.pfUI.open {
					t.Fatalf("%s clicking %q did not open port forward modal immediately", preset, lang.pfTab)
				}
				if a.connectSessionKind != 0 {
					t.Fatalf("%s clicking %q should not alter session mode (got %d)", preset, lang.pfTab, a.connectSessionKind)
				}

				// 2. Per-device modal renders inheritance bar, Inherited + Overridden pills, and override form.
				for _, want := range []string{lang.inheritLabel, lang.inheritedPill, lang.overridePill, lang.globalJumpBtn, "Office SSH"} {
					if !tt.HasText(want) {
						t.Fatalf("%s/%s modal missing %q; texts=%v", preset, lang.tag, want, tt.Texts())
					}
				}
				// Toggling Inherit global rules moves focus away from the header's Add mapping button;
				// Add mapping width/position must stay bit-exact across focus loss (L-028 / L-213).
				addBtnLabel := tr("Add mapping")
				if addBefore, ok := tt.Find(addBtnLabel); ok {
					if err := tt.Click(lang.inheritLabel); err != nil {
						t.Fatalf("%s/%s toggle %q: %v", preset, lang.tag, lang.inheritLabel, err)
					}
					addAfter, ok := tt.Find(addBtnLabel)
					if !ok {
						t.Fatalf("%s/%s %q disappeared after toggling inheritance", preset, lang.tag, addBtnLabel)
					}
					if diffW := addAfter.W - addBefore.W; diffW < -0.1 || diffW > 0.1 {
						t.Fatalf("%s/%s %q width shifted from %.2f to %.2f after focus change (L-028)", preset, lang.tag, addBtnLabel, addBefore.W, addAfter.W)
					}
					if diffX := addAfter.X - addBefore.X; diffX < -0.1 || diffX > 0.1 {
						t.Fatalf("%s/%s %q X shifted from %.2f to %.2f after focus change (L-028)", preset, lang.tag, addBtnLabel, addBefore.X, addAfter.X)
					}
					// Restore inheritance for the remaining override assertions.
					if err := tt.Click(lang.inheritLabel); err != nil {
						t.Fatalf("%s/%s restore %q: %v", preset, lang.tag, lang.inheritLabel, err)
					}
				}
				a.startEditPortForwardRule(mgr.effectiveRulesForDevice(dev.ID)[0].Rule)
				ttEdit := ui.NewTester(a.view, 1280, 800)
				for _, want := range []string{lang.overrideTitle, lang.resetBtn} {
					if !ttEdit.HasText(want) {
						t.Fatalf("%s/%s override form missing %q; texts=%v", preset, lang.tag, want, ttEdit.Texts())
					}
				}
				a.cancelPortForwardEdit()

				// 3. Clicking Global rules button closes modal and jumps to Settings -> Port forwarding.
				ttList := ui.NewTester(a.view, 1280, 800)
				if err := ttList.Click(lang.globalJumpBtn); err != nil {
					t.Fatalf("%s/%s click %q: %v", preset, lang.tag, lang.globalJumpBtn, err)
				}
				if a.pfUI.open {
					t.Fatalf("%s/%s modal should close after jumping to global settings", preset, lang.tag)
				}
				if a.activeNav != navSettings || a.settingsCategory != settingsCatPortForward {
					t.Fatalf("%s/%s jump landed on nav=%d cat=%d, want settings/%d", preset, lang.tag, a.activeNav, a.settingsCategory, settingsCatPortForward)
				}
				for _, want := range []string{lang.globalCard, lang.addGlobalBtn, "Office SSH"} {
					if !ttList.HasText(want) {
						t.Fatalf("%s/%s Settings -> Port forwarding missing %q; texts=%v", preset, lang.tag, want, ttList.Texts())
					}
				}
			})
		}
	}
}

func TestPortForwardTwoLayerRenderPreviews(t *testing.T) {
	outDir := os.Getenv("DESKPEER_PF_PREVIEW_DIR")
	if outDir == "" {
		return
	}
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)
	storePath := filepath.Join(t.TempDir(), "port-forwards.json")
	t.Setenv("DESKPEER_PORT_FORWARDS_PATH", storePath)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	devA := client.Device{ID: "dev-a", Name: "DESKTOP-P68O8P6", Platform: "windows", Online: true, AppVersion: "0.1.52"}
	devB := client.Device{ID: "dev-b", Name: "MacMini-Home", Platform: "darwin", Online: true, AppVersion: "0.1.52"}

	savePNG := func(name string, view func(*ui.Context), w, h int) {
		img := ui.Render(view, w, h, 2)
		if img == nil {
			t.Fatalf("render %s produced nil image", name)
		}
		f, err := os.Create(filepath.Join(outDir, name))
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if err := png.Encode(f, img); err != nil {
			_ = f.Close()
			t.Fatalf("encode %s: %v", name, err)
		}
		_ = f.Close()
	}

	for _, preset := range []string{"12t", PresetIDN4} {
		a := newSettingsTestApp(appearanceLight)
		a.accountPrefs.ThemePreset = preset
		a.hostPortForwardEnabled = true
		a.devices = []client.Device{devA, devB}
		a.selected = devA.ID
		a.quitting.Store(true)

		mgr := a.ensurePortForwardManager()
		_ = mgr.saveGlobalRule(pf.Rule{
			ID: "g-mysql", Name: "公司 MySQL", Direction: pf.DirectionForward,
			LocalHost: "127.0.0.1", LocalPort: 13306, RemoteHost: "127.0.0.1", RemotePort: 3306, Enabled: true,
		})
		_ = mgr.saveGlobalRule(pf.Rule{
			ID: "g-web", Name: "本地开发服务", Direction: pf.DirectionReverse,
			LocalHost: "127.0.0.1", LocalPort: 3000, RemoteHost: "127.0.0.1", RemotePort: 18080, Enabled: true,
		})
		_ = mgr.saveGlobalOverride(devA, "g-mysql", pf.GlobalRuleOverride{LocalPort: 23306})
		_ = mgr.saveRule(devA, pf.Rule{
			ID: "r-nas", DeviceID: devA.ID, Name: "群晖 NAS 后台", Direction: pf.DirectionForward,
			LocalHost: "127.0.0.1", LocalPort: 15000, RemoteHost: "192.168.1.10", RemotePort: 5000, Enabled: true,
		})
		muxA := pf.NewMux(pf.MuxOptions{Role: pf.RoleController})
		t.Cleanup(func() { muxA.Close() })
		mgr.mu.Lock()
		mgr.tunnels[devA.ID] = &pfDeviceTunnel{
			deviceID: devA.ID, device: devA, state: pfTunnelConnected, mode: pfModeStandalone, transportLabel: "P2P", mux: muxA,
		}
		mgr.mu.Unlock()

		// 1. Workbench with 1-click Port forwarding button
		a.activeNav = navWorkspace
		a.connectSessionKind = 0
		savePNG(preset+"_workbench_pf_1280.png", a.view, 1280, 800)
		if preset == PresetIDN4 {
			a.fleetListView = true
			savePNG("n4_workbench_list_zh_1280.png", a.view, 1280, 800)
			a.fleetListView = false
			appLocale = func() string { return "en" }
			savePNG("n4_workbench_pf_en_1280.png", a.view, 1280, 800)
			a.fleetListView = true
			savePNG("n4_workbench_list_en_1280.png", a.view, 1280, 800)
			a.fleetListView = false
			appLocale = func() string { return "zh-Hans" }
		} else {
			appLocale = func() string { return "en" }
			savePNG("12t_workbench_pf_en_1060.png", a.view, 1060, 700)
			appLocale = func() string { return "zh-Hans" }
		}

		// 2. Settings -> Port forwarding page
		a.activeNav = navSettings
		a.settingsCategory = settingsCatPortForward
		savePNG(preset+"_settings_pf_1280.png", a.view, 1280, 800)

		// 3. Per-device modal (inherited + overridden + device-local)
		a.activeNav = navWorkspace
		a.pfUI.open = true
		a.pfUI.modalOwner = "main"
		a.pfUI.deviceID = devA.ID
		a.pfUI.deviceName = devA.Name
		savePNG(preset+"_modal_pf_1280.png", a.view, 1280, 800)
		a.pfUI.open = false
	}
}

