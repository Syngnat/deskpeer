package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAgentCLIHostApprovalModalHidesDesktopControlsAndNeverSetsScreen(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	cmdPath := filepath.Join(t.TempDir(), "host-approval-command.json")
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", cmdPath)

	a := &app{
		client:     client.New(defaultServerURL),
		appearance: appearanceLight,
	}
	state := hostsession.ApprovalState{
		SessionID:      "sess-agent-approve-1",
		SessionKind:    protocol.SessionKindAgent,
		ControllerID:   "ctrl-trusted-1",
		ControllerName: "Remote Dev Laptop",
		ControllerOS:   "darwin",
		TransportHint:  "p2p",
		Permissions:    protocol.AgentOnlyPermissions(),
		RequestedAt:    time.Now().Unix(),
	}
	a.applyHostApproval(state, true)

	// CRITICAL SECURITY CHECK: applyHostApproval MUST NOT run OrAllWhenEmpty() / set Screen=true!
	if a.hostApprovalPermissions != protocol.AgentOnlyPermissions() {
		t.Fatalf("applyHostApproval leaked desktop permissions for Agent CLI: %+v", a.hostApprovalPermissions)
	}

	// 1. N4 Approval Modal: shows Agent CLI copy/scope, hides desktop toggles, Trust, View only
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4 := ui.NewTester(a.view, 1060, 700)
	for _, want := range []string{"Remote AI Agent request", "Allow this device to run AI Agents?", "Whitelisted AI Agents in allowed workspaces · No screen/input/shell", "Allow AI Agent", "Decline"} {
		if !ttN4.HasText(want) {
			t.Fatalf("N4 Agent CLI approval modal missing %q; texts=%v", want, ttN4.Texts())
		}
	}
	for _, forbid := range []string{"View screen", "Mouse & keyboard", "File transfer", "Trust this device for future sessions", "View only", "Allow control"} {
		if ttN4.HasText(forbid) {
			t.Fatalf("N4 Agent CLI approval modal MUST hide %q; texts=%v", forbid, ttN4.Texts())
		}
	}

	// Calling ApproveViewOnly or SetApprovalTrust on N4 bridge MUST be strict no-ops
	hostAct := a.buildN4HostActions()
	hostAct.SetApprovalTrust(true)
	if a.hostApprovalTrust {
		t.Fatal("SetApprovalTrust must stay false for Agent CLI approval")
	}
	hostAct.ApproveViewOnly()
	if a.hostApprovalSubmitting {
		t.Fatal("ApproveViewOnly must be a no-op for Agent CLI approval")
	}

	// 2. Legacy 12T Approval Modal: shows Agent CLI copy/scope, hides desktop toggles, Trust, View only
	a.accountPrefs.ThemePreset = "12t"
	ttClassic := ui.NewTester(a.view, 1060, 700)
	for _, want := range []string{"Remote AI Agent request", "Allow this device to run AI Agents?", "Whitelisted AI Agents in allowed workspaces · No screen/input/shell", "Allow AI Agent", "Decline Access"} {
		if !ttClassic.HasText(want) {
			t.Fatalf("Classic Agent CLI approval modal missing %q; texts=%v", want, ttClassic.Texts())
		}
	}
	for _, forbid := range []string{"Mouse control", "Keyboard input", "File transfer", "System audio", "Trust this controller", "Allow View Only", "Approve & Connect"} {
		if ttClassic.HasText(forbid) {
			t.Fatalf("Classic Agent CLI approval modal MUST hide %q; texts=%v", forbid, ttClassic.Texts())
		}
	}

	// Clicking "Allow AI Agent" writes strictly AgentOnlyPermissions (Screen=false, TrustController=false)
	if err := ttClassic.Click("Allow AI Agent"); err != nil {
		t.Fatalf("Click(Allow AI Agent): %v", err)
	}
	cmd, err := hostsession.LoadApprovalCommand(cmdPath)
	if err != nil {
		t.Fatalf("LoadApprovalCommand: %v", err)
	}
	if cmd.Action != hostsession.ActionAllow || cmd.TrustController || cmd.Permissions != protocol.AgentOnlyPermissions() {
		t.Fatalf("Agent CLI approval wrote unsafe decision: %+v", cmd)
	}
}

func TestAgentCLIActiveHostBannerAndFloatingOverlayHideDesktopControls(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a := &app{
		client:            client.New(defaultServerURL),
		appearance:        appearanceLight,
		hostSessionActive: true,
		hostSession: hostsession.State{
			Active:         true,
			SessionID:      "sess-agent-live-1",
			SessionKind:    protocol.SessionKindAgent,
			ControllerID:   "ctrl-1",
			ControllerName: "Studio MacBook",
			Transport:      "p2p",
			Permissions:    protocol.AgentOnlyPermissions(),
			StartedAt:      time.Now().Unix(),
			UpdatedAt:      time.Now().Unix(),
		},
	}

	// Shield expansion MUST be blocked for Agent CLI sessions
	a.toggleHostShieldExpanded()
	if a.hostShieldExpanded {
		t.Fatal("toggleHostShieldExpanded must be no-op for Agent CLI host session")
	}

	// 1. N4 Active Host Banner + Floating Overlay
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4Banner := ui.NewTester(a.view, 1200, 760)
	if !ttN4Banner.HasText("Remote AI Agent active") || !ttN4Banner.HasText("Kill Switch") {
		t.Fatalf("N4 active Agent CLI host banner missing status/disconnect; texts=%v", ttN4Banner.Texts())
	}
	for _, forbid := range []string{"Pause input", "Send file…"} {
		if ttN4Banner.HasText(forbid) {
			t.Fatalf("N4 active Agent CLI host banner MUST hide %q; texts=%v", forbid, ttN4Banner.Texts())
		}
	}

	ttN4Overlay := ui.NewTester(a.renderN4HostOverlay, 660, 82)
	if !ttN4Overlay.HasText("Remote AI Agent active") || !ttN4Overlay.HasText("Kill Switch") {
		t.Fatalf("N4 Agent CLI floating overlay missing status/disconnect; texts=%v", ttN4Overlay.Texts())
	}
	for _, forbid := range []string{"Pause", "Send file", "Shield", "Privacy curtain", "Local input priority"} {
		if ttN4Overlay.HasText(forbid) {
			t.Fatalf("N4 Agent CLI floating overlay MUST hide %q; texts=%v", forbid, ttN4Overlay.Texts())
		}
	}

	// 2. Legacy 12T Active Host Banner + Expanded Floating Dock
	a.accountPrefs.ThemePreset = "12t"
	ttClassicBanner := ui.NewTester(a.view, 1200, 760)
	if !ttClassicBanner.HasText("Remote AI Agent active") || !ttClassicBanner.HasText("Kill Switch") {
		t.Fatalf("Classic active Agent CLI host banner missing status/disconnect; texts=%v", ttClassicBanner.Texts())
	}
	for _, forbid := range []string{"Pause Remote Input", "Send file…"} {
		if ttClassicBanner.HasText(forbid) {
			t.Fatalf("Classic active Agent CLI host banner MUST hide %q; texts=%v", forbid, ttClassicBanner.Texts())
		}
	}

	a.hostOverlayExpanded = true
	ttClassicDock := ui.NewTester(a.hostSessionOverlayView, hostSessionPanelWidth, hostSessionPanelCompactHeight)
	if !ttClassicDock.HasText("Remote AI Agent active") || !ttClassicDock.HasText("Kill Switch") {
		t.Fatalf("Classic Agent CLI expanded overlay missing status/disconnect; texts=%v", ttClassicDock.Texts())
	}
	for _, forbid := range []string{"Pause Remote Input", "Send file…", "Expand Shield", "Privacy Curtain", "Local Input Priority"} {
		if ttClassicDock.HasText(forbid) {
			t.Fatalf("Classic Agent CLI expanded overlay MUST hide %q; texts=%v", forbid, ttClassicDock.Texts())
		}
	}
}
