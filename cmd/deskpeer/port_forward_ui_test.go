package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/portforward"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/hostsession"
	pf "syngnat.top/deskpeer/internal/portforward"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func TestPortForwardModalN4RenderAndAnchorStability(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	for _, dark := range []bool{false, true} {
		tok := styles.Resolve(dark, false)
		st := uibridge.PortForwardState{
			Open:            true,
			DeviceID:        "dev-office-1",
			DeviceName:      "Office Workstation",
			DeviceOnline:    true,
			TunnelState:     "connected",
			TunnelMode:      "reused",
			TransportLabel:  "P2P",
			HostCapsKnown:   true,
			HostEnabled:     true,
			ActiveRuleCount: 2,
			ActiveConnCount: 3,
			Rules: []uibridge.PortForwardRuleItem{
				{
					ID:            "r-fwd",
					Name:          "Office MySQL",
					Direction:     "forward",
					LocalHost:     "127.0.0.1",
					LocalPort:     13306,
					RemoteHost:    "127.0.0.1",
					RemotePort:    3306,
					Enabled:       true,
					State:         "listening",
					ActiveConns:   2,
					BytesSentText: "1.2 MB",
					BytesRecvText: "8.4 MB",
				},
				{
					ID:            "r-rev",
					Name:          "Local Dev Webhook",
					Direction:     "reverse",
					LocalHost:     "127.0.0.1",
					LocalPort:     3000,
					RemoteHost:    "127.0.0.1",
					RemotePort:    18080,
					Enabled:       true,
					State:         "listening",
					ActiveConns:   1,
					BytesSentText: "12 KB",
					BytesRecvText: "64 KB",
				},
			},
		}
		act := uibridge.PortForwardActions{
			StartNew: func() {
				st.Editing = true
				st.FormDirection = "forward"
				st.FormEnableImmediately = true
			},
			SetDirection: func(dir string) {
				st.FormDirection = dir
			},
			CancelEdit: func() {
				st.Editing = false
			},
		}.Safe()

		view := func(c *ui.Context) {
			ui.Themed(c, styles.UITheme(tok, c.Preferences())).Fill().Background(tok.ColorCanvasBG).Children(func() {
				portforward.RenderModal(c, tok, st, act, tr, true)
			})
		}

		tt := ui.NewTester(view, 960, 720)
		for _, want := range []string{
			"Port forwarding",
			"Office Workstation",
			"Connected · Reused session (P2P)",
			"Office MySQL",
			"Local Dev Webhook",
			"Forward L→R",
			"Reverse R→L",
			"Stop forwarding",
		} {
			if !tt.HasText(want) {
				t.Fatalf("N4 dark=%v modal list missing %q; texts=%v", dark, want, tt.Texts())
			}
		}

		// Open inline form and check Forward <-> Reverse anchor stability (L-028).
		if err := tt.Click("Add mapping"); err != nil {
			t.Fatalf("N4 dark=%v click Add mapping: %v", dark, err)
		}
		tt.Advance(200 * time.Millisecond)

		ruleNameBefore, ok := tt.Find("Rule name")
		if !ok {
			t.Fatalf("N4 dark=%v missing Rule name in form; texts=%v", dark, tt.Texts())
		}
		enableBefore, ok := tt.Find("Enable immediately after saving")
		if !ok {
			t.Fatalf("N4 dark=%v missing Enable immediately after saving in form; texts=%v", dark, tt.Texts())
		}

		if err := tt.Click("Reverse (Local → Remote)"); err != nil {
			t.Fatalf("N4 dark=%v click Reverse segment: %v", dark, err)
		}
		for frame := 0; frame <= 20; frame++ {
			rn, ok := tt.Find("Rule name")
			if !ok {
				t.Fatalf("N4 dark=%v Rule name disappeared on frame %d", dark, frame)
			}
			if diff := rn.Y - ruleNameBefore.Y; diff < -0.5 || diff > 0.5 {
				t.Fatalf("N4 dark=%v Rule name shifted from %.2f to %.2f on Reverse toggle (L-028)", dark, ruleNameBefore.Y, rn.Y)
			}
			en, ok := tt.Find("Enable immediately after saving")
			if !ok {
				t.Fatalf("N4 dark=%v Enable immediately after saving disappeared on frame %d", dark, frame)
			}
			if diff := en.Y - enableBefore.Y; diff < -0.5 || diff > 0.5 {
				t.Fatalf("N4 dark=%v Enable toggle shifted from %.2f to %.2f on Reverse toggle (L-028)", dark, enableBefore.Y, en.Y)
			}
			tt.Advance(16 * time.Millisecond)
		}
		if !tt.HasText("Remote listen port") || !tt.HasText("Local target host") {
			t.Fatalf("N4 dark=%v Reverse form missing expected fields; texts=%v", dark, tt.Texts())
		}

		// Switch back to Forward and verify anchors settle at exact baseline.
		if err := tt.Click("Forward (Remote → Local)"); err != nil {
			t.Fatalf("N4 dark=%v click Forward segment: %v", dark, err)
		}
		tt.Advance(200 * time.Millisecond)
		if rn, ok := tt.Find("Rule name"); !ok || rn.Y < ruleNameBefore.Y-0.5 || rn.Y > ruleNameBefore.Y+0.5 {
			t.Fatalf("N4 dark=%v Rule name failed to stay anchored returning to Forward: got=%v want=%.2f", dark, rn, ruleNameBefore.Y)
		}
	}
}

func TestPortForwardModal12TAndMinimalRenderAndAnchorStability(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	storePath := filepath.Join(t.TempDir(), "port-forwards.json")
	t.Setenv("DESKPEER_PORT_FORWARDS_PATH", storePath)

	dev := client.Device{
		ID:       "dev-nas-1",
		Name:     "Home NAS",
		Platform: "linux",
		Online:   false, // offline so openPortForwardModal won't dial network
	}
	if err := pf.SaveRules(storePath, []pf.Rule{{
		ID:         "rule-1",
		DeviceID:   dev.ID,
		Name:       "NAS Web UI",
		Direction:  pf.DirectionForward,
		LocalHost:  "127.0.0.1",
		LocalPort:  15000,
		RemoteHost: "127.0.0.1",
		RemotePort: 5000,
		Enabled:    true,
	}}); err != nil {
		t.Fatalf("SaveRules: %v", err)
	}

	for _, preset := range []string{"12t", PresetIDMinimal} {
		a := &app{
			client:     client.New(defaultServerURL),
			appearance: appearanceLight,
			devices:    []client.Device{dev},
		}
		a.accountPrefs.ThemePreset = preset
		a.openPortForwardModal(dev)
		t.Cleanup(a.closeAllPortForwards)

		tt := ui.NewTester(a.view, 1080, 720)
		for _, want := range []string{"Port forwarding", "Home NAS", "NAS Web UI", "Forward L→R", "Add mapping"} {
			if !tt.HasText(want) {
				t.Fatalf("preset=%s port forward modal missing %q; texts=%v", preset, want, tt.Texts())
			}
		}

		// Enter form and verify Forward <-> Reverse anchor stability (L-028).
		if err := tt.Click("Add mapping"); err != nil {
			t.Fatalf("preset=%s click Add mapping: %v", preset, err)
		}
		tt.Advance(250 * time.Millisecond)

		enableBefore, ok := tt.Find("Enable immediately after saving")
		if !ok {
			t.Fatalf("preset=%s form missing Enable immediately after saving; texts=%v", preset, tt.Texts())
		}
		if err := tt.Click("Reverse (Local → Remote)"); err != nil {
			t.Fatalf("preset=%s click Reverse segment: %v", preset, err)
		}
		tt.Advance(250 * time.Millisecond)
		enableAfter, ok := tt.Find("Enable immediately after saving")
		if !ok {
			t.Fatalf("preset=%s Reverse form missing Enable immediately after saving", preset)
		}
		if diff := enableAfter.Y - enableBefore.Y; diff < -0.5 || diff > 0.5 {
			t.Fatalf("preset=%s Enable toggle shifted from %.2f to %.2f on Forward->Reverse (L-028)", preset, enableBefore.Y, enableAfter.Y)
		}
		if !tt.HasText("Remote listen port") || !tt.HasText("Local target host") {
			t.Fatalf("preset=%s Reverse form missing expected fields; texts=%v", preset, tt.Texts())
		}
	}
}

func TestPortForwardHostApprovalModalHidesDesktopControlsAndNeverSetsScreen(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	cmdPath := filepath.Join(t.TempDir(), "host-approval-command.json")
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", cmdPath)

	a := &app{
		client:     client.New(defaultServerURL),
		appearance: appearanceLight,
	}
	state := hostsession.ApprovalState{
		SessionID:      "sess-pf-approve-1",
		SessionKind:    protocol.SessionKindPortForward,
		ControllerID:   "guest-ext-1",
		ControllerName: "External Laptop",
		ControllerOS:   "windows",
		TransportHint:  "p2p",
		Permissions:    protocol.PortForwardOnlyPermissions(),
		RequestedAt:    time.Now().Unix(),
	}
	a.applyHostApproval(state, true)

	// CRITICAL SECURITY CHECK: applyHostApproval MUST NOT set Screen=true!
	if a.hostApprovalPermissions != protocol.PortForwardOnlyPermissions() {
		t.Fatalf("applyHostApproval leaked desktop permissions for Port Forwarding: %+v", a.hostApprovalPermissions)
	}

	// 1. N4 Approval Modal
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4 := ui.NewTester(a.view, 1060, 700)
	for _, want := range []string{
		"Port Forwarding request",
		"Allow this device to forward TCP ports?",
		"Bidirectional TCP port forwarding · No screen/mouse/keyboard/files",
		"Allow Port Forwarding",
		"Decline",
	} {
		if !ttN4.HasText(want) {
			t.Fatalf("N4 Port Forwarding approval modal missing %q; texts=%v", want, ttN4.Texts())
		}
	}
	for _, forbid := range []string{
		"View screen",
		"Mouse & keyboard",
		"File transfer",
		"Trust this device for future sessions",
		"View only",
		"Allow control",
	} {
		if ttN4.HasText(forbid) {
			t.Fatalf("N4 Port Forwarding approval modal MUST hide %q; texts=%v", forbid, ttN4.Texts())
		}
	}

	hostAct := a.buildN4HostActions()
	hostAct.SetApprovalTrust(true)
	if a.hostApprovalTrust {
		t.Fatal("SetApprovalTrust must stay false for Port Forwarding approval")
	}
	hostAct.ApproveViewOnly()
	if a.hostApprovalSubmitting {
		t.Fatal("ApproveViewOnly must be a no-op for Port Forwarding approval")
	}

	// 2. Classic 12T Approval Modal
	a.accountPrefs.ThemePreset = "12t"
	ttClassic := ui.NewTester(a.view, 1060, 700)
	for _, want := range []string{
		"Port Forwarding request",
		"Allow this device to forward TCP ports?",
		"Bidirectional TCP port forwarding · No screen/mouse/keyboard/files",
		"Allow Port Forwarding",
		"Decline Access",
	} {
		if !ttClassic.HasText(want) {
			t.Fatalf("Classic Port Forwarding approval modal missing %q; texts=%v", want, ttClassic.Texts())
		}
	}
	for _, forbid := range []string{
		"Mouse control",
		"Keyboard input",
		"File transfer",
		"System audio",
		"Trust this controller",
		"Allow View Only",
		"Approve & Connect",
	} {
		if ttClassic.HasText(forbid) {
			t.Fatalf("Classic Port Forwarding approval modal MUST hide %q; texts=%v", forbid, ttClassic.Texts())
		}
	}

	if err := ttClassic.Click("Allow Port Forwarding"); err != nil {
		t.Fatalf("Click(Allow Port Forwarding): %v", err)
	}
	cmd, err := hostsession.LoadApprovalCommand(cmdPath)
	if err != nil {
		t.Fatalf("LoadApprovalCommand: %v", err)
	}
	if cmd.Action != hostsession.ActionAllow || cmd.TrustController || cmd.Permissions != protocol.PortForwardOnlyPermissions() {
		t.Fatalf("Port Forwarding approval wrote unsafe decision: %+v", cmd)
	}
}

func TestPortForwardHostActiveBannerAndOverlayHideDesktopControls(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a := &app{
		client:            client.New(defaultServerURL),
		appearance:        appearanceLight,
		hostSessionActive: true,
		hostSession: hostsession.State{
			Active:         true,
			SessionID:      "sess-pf-live-1",
			SessionKind:    protocol.SessionKindPortForward,
			ControllerID:   "ctrl-1",
			ControllerName: "Office MacBook",
			Transport:      "p2p",
			Permissions:    protocol.PortForwardOnlyPermissions(),
			StartedAt:      time.Now().Unix(),
			UpdatedAt:      time.Now().Unix(),
		},
	}

	a.toggleHostShieldExpanded()
	if a.hostShieldExpanded {
		t.Fatal("toggleHostShieldExpanded must be no-op for Port Forwarding host session")
	}

	// 1. N4 Active Host Banner + Floating Overlay
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4Banner := ui.NewTester(a.view, 1200, 760)
	if !ttN4Banner.HasText("Port Forwarding active") || !ttN4Banner.HasText("Kill Switch") {
		t.Fatalf("N4 active Port Forwarding host banner missing status/disconnect; texts=%v", ttN4Banner.Texts())
	}
	for _, forbid := range []string{"Pause input", "Send file…"} {
		if ttN4Banner.HasText(forbid) {
			t.Fatalf("N4 active Port Forwarding host banner MUST hide %q; texts=%v", forbid, ttN4Banner.Texts())
		}
	}

	ttN4Overlay := ui.NewTester(a.renderN4HostOverlay, 660, 82)
	if !ttN4Overlay.HasText("Port Forwarding active") || !ttN4Overlay.HasText("Kill Switch") {
		t.Fatalf("N4 Port Forwarding floating overlay missing status/disconnect; texts=%v", ttN4Overlay.Texts())
	}
	for _, forbid := range []string{"Pause", "Send file", "Shield", "Privacy curtain", "Local input priority"} {
		if ttN4Overlay.HasText(forbid) {
			t.Fatalf("N4 Port Forwarding floating overlay MUST hide %q; texts=%v", forbid, ttN4Overlay.Texts())
		}
	}

	// 2. Classic 12T Active Host Banner + Floating Dock
	a.accountPrefs.ThemePreset = "12t"
	ttClassicBanner := ui.NewTester(a.view, 1200, 760)
	if !ttClassicBanner.HasText("Port Forwarding active") || !ttClassicBanner.HasText("Kill Switch") {
		t.Fatalf("Classic active Port Forwarding host banner missing status/disconnect; texts=%v", ttClassicBanner.Texts())
	}
	for _, forbid := range []string{"Pause Remote Input", "Send file…"} {
		if ttClassicBanner.HasText(forbid) {
			t.Fatalf("Classic active Port Forwarding host banner MUST hide %q; texts=%v", forbid, ttClassicBanner.Texts())
		}
	}

	a.hostOverlayExpanded = true
	ttClassicDock := ui.NewTester(a.hostSessionOverlayView, hostSessionPanelWidth, hostSessionPanelCompactHeight)
	if !ttClassicDock.HasText("Port Forwarding active") || !ttClassicDock.HasText("Kill Switch") {
		t.Fatalf("Classic Port Forwarding overlay missing status/disconnect; texts=%v", ttClassicDock.Texts())
	}
	for _, forbid := range []string{"Pause Remote Input", "Send file…", "Expand Shield", "Privacy Curtain", "Local Input Priority"} {
		if ttClassicDock.HasText(forbid) {
			t.Fatalf("Classic Port Forwarding overlay MUST hide %q; texts=%v", forbid, ttClassicDock.Texts())
		}
	}
}

func TestPortForwardHostSecuritySettingsPersistence(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	policyPath := filepath.Join(t.TempDir(), "host-policy.json")
	t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)

	a := &app{
		client:     client.New(defaultServerURL),
		appearance: appearanceLight,
	}
	a.loadLocalHostPolicy()
	if !a.hostPortForwardEnabled || a.hostPortForwardLoopbackOnly {
		t.Fatalf("unexpected default host port-forward policy: enabled=%v loopbackOnly=%v",
			a.hostPortForwardEnabled, a.hostPortForwardLoopbackOnly)
	}

	// Verify N4 SettingsActions update and persist both switches.
	act := a.buildN4SettingsActions()
	act.SetHostPortForwardLoopbackOnly(true)
	act.SetHostPortForwardEnabled(false)

	saved, err := hostsession.LoadPolicy(policyPath)
	if err != nil {
		t.Fatalf("LoadPolicy: %v", err)
	}
	if saved.EffectivePortForwardEnabled() {
		t.Fatal("expected saved PortForwardEnabled=false")
	}
	if !saved.PortForwardLoopbackOnly {
		t.Fatal("expected saved PortForwardLoopbackOnly=true")
	}

	// Verify N4 state snapshot reflects updated policy.
	a.accountPrefs.ThemePreset = PresetIDN4
	st := a.buildN4SettingsState()
	if st.HostPortForwardEnabled || !st.HostPortForwardLoopbackOnly {
		t.Fatalf("N4 settings state mismatch: enabled=%v loopbackOnly=%v",
			st.HostPortForwardEnabled, st.HostPortForwardLoopbackOnly)
	}
}

func TestPortForwardModalOwnerIsolationAcrossMainAndSessionWindows(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)
	storePath := filepath.Join(t.TempDir(), "port-forwards.json")
	t.Setenv("DESKPEER_PORT_FORWARDS_PATH", storePath)
	dev := client.Device{ID: "dev-owner-1", Name: "Owner Host", Platform: "linux", Online: false}
	a := &app{
		client:     client.New(defaultServerURL),
		appearance: appearanceLight,
		devices:    []client.Device{dev},
	}
	a.accountPrefs.ThemePreset = "12t"
	a.openPortForwardModalWithOwner(dev, "session:sess-A")
	t.Cleanup(a.closeAllPortForwards)

	modalView := func(ownerSession string) func(*ui.Context) {
		return func(c *ui.Context) {
			p := a.resolvePalette(c, false)
			ui.Themed(c, p.uiTheme(c.Preferences())).Fill().Children(func() {
				a.portForwardModal(c, p)
				a.portForwardModalForSession(c, p, ownerSession)
			})
		}
	}
	renderCount := func(ownerSession string) int {
		tt := ui.NewTester(modalView(ownerSession), 1080, 720)
		count := 0
		for _, text := range tt.Texts() {
			if text == "TCP end-to-end encrypted via WebRTC DataChannel" {
				count++
			}
		}
		return count
	}
	if got := renderCount("sess-A"); got != 1 {
		t.Fatalf("session-owned modal render count on owning session = %d, want 1", got)
	}
	if got := renderCount("sess-B"); got != 0 {
		t.Fatalf("session-owned modal leaked into another session: count=%d", got)
	}
	a.pfUI.modalOwner = "main"
	if got := renderCount("sess-A"); got != 1 {
		t.Fatalf("main-owned modal render count in main window = %d, want 1", got)
	}

	a.pfUI.modalOwner = "session:sess-A"
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4Main := ui.NewTester(a.view, 1280, 800)
	if ttN4Main.HasText("Add mapping") {
		t.Fatal("N4 main window rendered a session-owned port-forward modal")
	}
	a.pfUI.modalOwner = "main"
	ttN4Main = ui.NewTester(a.view, 1280, 800)
	if !ttN4Main.HasText("Add mapping") {
		t.Fatal("N4 main window did not render a main-owned port-forward modal")
	}
}

func TestPortForwardHostSettingsVisibleOutsideWindows(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)
	origOS := currentSettingsOS
	t.Cleanup(func() { currentSettingsOS = origOS })
	currentSettingsOS = func() string { return "darwin" }

	for _, preset := range []string{"12t", PresetIDMinimal} {
		a := newSettingsTestApp(appearanceLight)
		a.accountPrefs.ThemePreset = preset
		a.settingsCategory = settingsCatSecurity
		tt := ui.NewTester(a.view, 1280, 800)
		for _, want := range []string{
			"Allow port forwarding on this PC",
			"Restrict port forwarding to 127.0.0.1 only",
		} {
			if !tt.HasText(want) {
				t.Fatalf("preset=%s missing cross-platform host setting %q; texts=%v", preset, want, tt.Texts())
			}
		}
		if tt.HasText("DeskPeer System Service") {
			t.Fatalf("preset=%s rendered Windows-only service card on darwin", preset)
		}
	}
}
