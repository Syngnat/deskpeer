package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestRemoteShellThreeWaySelectorAndRequestIsolationClassicAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.user = client.User{ID: "u-1", Email: "dev@example.com"}
	a.devices = []client.Device{
		{ID: "dev-1", Name: "Workstation-01", Platform: "windows", Online: true, Role: "target"},
	}
	a.selected = "dev-1"

	// 1. N4 Devices Carousel 3-way selector
	a.accountPrefs.ThemePreset = PresetIDN4
	a.activeNav = navFleet
	a.fleetListView = false
	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.view(c)
	}, 1280, 820)
	if err := ttN4.Click("Remote Shell"); err != nil {
		t.Fatalf("click Remote Shell in N4 Carousel: %v", err)
	}
	ttN4.Frame()
	if a.connectSessionKind != 2 || a.selectedSessionKind() != protocol.SessionKindShell {
		t.Fatalf("connectSessionKind=%d selectedSessionKind=%q, want 2/shell", a.connectSessionKind, a.selectedSessionKind())
	}
	if !ttN4.HasText("Connect Remote Shell") {
		t.Fatalf("N4 Carousel missing Connect Remote Shell CTA; texts=%v", ttN4.Texts())
	}

	// 2. N4 Remote Code 3-way selector (decoupled from Devices tab)
	a.activeNav = navQuickConnect
	ttRC := ui.NewTester(func(c *ui.Context) {
		drain()
		a.view(c)
	}, 1280, 820)
	if a.selectedQuickConnectSessionKind() != protocol.SessionKindDesktop {
		t.Fatalf("Remote Code session kind must be decoupled from Devices tab, got %q", a.selectedQuickConnectSessionKind())
	}
	if err := ttRC.Click("Remote Shell"); err != nil {
		t.Fatalf("click Remote Shell in N4 Remote Code: %v", err)
	}
	ttRC.Frame()
	if a.quickConnectSessionKind != 2 || a.selectedQuickConnectSessionKind() != protocol.SessionKindShell {
		t.Fatalf("quickConnectSessionKind=%d, want 2", a.quickConnectSessionKind)
	}
	if !ttRC.HasText("Connect Remote Shell") {
		t.Fatalf("N4 Remote Code missing Connect Remote Shell CTA; texts=%v", ttRC.Texts())
	}

	// 3. Classic Devices 3-way selector + Classic Workbench hides desktop pre-connect channels
	a.accountPrefs.ThemePreset = "12t"
	a.activeNav = navWorkspace
	ttClassic := ui.NewTester(func(c *ui.Context) {
		drain()
		a.view(c)
	}, 1280, 820)
	if !ttClassic.HasText("Connect Remote Shell") {
		t.Fatalf("Classic Workbench missing Connect Remote Shell button; texts=%v", ttClassic.Texts())
	}
	if ttClassic.HasText("Pre-connect Channels") {
		t.Fatal("Classic Workbench must hide desktop Pre-connect Channels when Remote Shell is selected")
	}

	// 4. applySessionKindToRequest & session isolation for SessionKindShell
	sysP, micP := newSessionAudioPlayers(protocol.SessionKindShell)
	if sysP != nil || micP != nil {
		t.Fatalf("Remote Shell session must not allocate audio players; got (%v, %v)", sysP, micP)
	}
	cs := &controllerSession{
		app:                    a,
		targetName:             "Workstation-01",
		term:                   newSessionTerminalStateForKind(protocol.SessionKindShell, ""),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	req := protocol.SessionRequestPayload{
		VideoCodecs: []protocol.VideoCodec{protocol.VideoCodecVP8},
		VideoCodec:  protocol.VideoCodecVP8,
	}
	cs.applySessionKindToRequest(protocol.SessionKindShell, &req)
	if req.SessionKind != protocol.SessionKindShell || len(req.VideoCodecs) != 0 || req.VideoCodec != "" {
		t.Fatalf("unexpected shell SessionRequestPayload: %+v", req)
	}
	if req.RequestedPermissions == nil || *req.RequestedPermissions != protocol.ShellOnlyPermissions() {
		t.Fatalf("expected ShellOnlyPermissions, got %+v", req.RequestedPermissions)
	}
	cs.initDesktopBitmap()
	if cs.bitmap != nil {
		t.Fatal("Remote Shell session must not allocate desktop video bitmap")
	}
	cs.sessionWinFocused.Store(true)
	if cs.canCaptureWinKey() {
		t.Fatal("Remote Shell session must never capture desktop Win key hook")
	}
	if !cs.setupOfferVideoCodecs(nil) {
		t.Fatal("Remote Shell must skip video codec requirement")
	}
	// Older host accepting without SessionKindShell must fail cleanly.
	if cs.applySessionAcceptPayload(protocol.SessionAcceptPayload{SessionKind: protocol.SessionKindDesktop}) {
		t.Fatal("Remote Shell session must reject legacy desktop-only accept payload")
	}
}

func TestRemoteShellSwitchingRequestIDIsolationSetDefaultAndUI(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceDark)
	cs := &controllerSession{
		app:                    a,
		targetName:             "Win-Build-01",
		term:                   newSessionTerminalStateForKind(protocol.SessionKindShell, ""),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		done:                   make(chan struct{}),
	}
	cs.enableShellMode("")
	var sent []protocol.TerminalMessage
	cs.term.sendFn = func(msg protocol.TerminalMessage) error {
		sent = append(sent, msg)
		return nil
	}
	a.session = cs

	// Host pushes available shells + CanManageShells=true
	shellsRaw, _ := json.Marshal(protocol.TerminalMessage{
		Type:            protocol.TerminalMsgShells,
		DefaultShell:    "pwsh",
		CanManageShells: true,
		Shells: []protocol.ShellProfile{
			{ID: "pwsh", Name: "PowerShell 7", Path: `C:\Program Files\PowerShell\7\pwsh.exe`, IsDefault: true},
			{ID: "cmd", Name: "CMD", Path: `C:\Windows\System32\cmd.exe`},
			{ID: "git-bash", Name: "Git Bash", Path: `C:\Program Files\Git\bin\bash.exe`},
		},
	})
	cs.handleTerminalMessage(shellsRaw)
	drain()

	// Open initial shell
	cs.openRemoteTerminal()
	if len(sent) != 1 || sent[0].Type != protocol.TerminalMsgOpen || sent[0].RequestID == "" {
		t.Fatalf("expected initial TerminalMsgOpen with RequestID, got %+v", sent)
	}
	req1 := sent[0].RequestID

	ready1, _ := json.Marshal(protocol.TerminalMessage{
		Type:            protocol.TerminalMsgReady,
		RequestID:       req1,
		ShellID:         "pwsh",
		Shell:           "pwsh.exe",
		DefaultShell:    "pwsh",
		CanManageShells: true,
		Cols:            80,
		Rows:            24,
	})
	cs.handleTerminalMessage(ready1)
	out1, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgOutput,
		RequestID: req1,
		Data:      protocol.EncodeTerminalData([]byte("PS C:\\> whoami\r\nold-shell-output\r\n")),
	})
	cs.handleTerminalMessage(out1)
	drain()

	// Switch to CMD: clears screen, emits fresh RequestID + ShellID="cmd"
	cs.switchRemoteShell("cmd")
	if len(sent) < 2 || sent[len(sent)-1].Type != protocol.TerminalMsgOpen || sent[len(sent)-1].ShellID != "cmd" {
		t.Fatalf("expected TerminalMsgOpen for cmd, got %+v", sent)
	}
	req2 := sent[len(sent)-1].RequestID
	if req2 == "" || req2 == req1 {
		t.Fatalf("expected distinct RequestID on shell switch: req1=%q req2=%q", req1, req2)
	}

	// Stale output & exit from req1 MUST be dropped!
	staleOut, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgOutput,
		RequestID: req1,
		Data:      protocol.EncodeTerminalData([]byte("STALE_LEAK_FROM_PWSH\r\n")),
	})
	staleExit, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgExit,
		RequestID: req1,
		Code:      9,
	})
	cs.handleTerminalMessage(staleOut)
	cs.handleTerminalMessage(staleExit)

	ready2, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgReady,
		RequestID: req2,
		ShellID:   "cmd",
		Shell:     "cmd.exe",
		Cols:      80,
		Rows:      24,
	})
	out2, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgOutput,
		RequestID: req2,
		Data:      protocol.EncodeTerminalData([]byte("C:\\> ver\r\nMicrosoft Windows\r\n")),
	})
	cs.handleTerminalMessage(ready2)
	cs.handleTerminalMessage(out2)
	drain()

	snap := cs.terminalSnapshot()
	joined := strings.Join(snap.Lines, "\n")
	if strings.Contains(joined, "STALE_LEAK_FROM_PWSH") || strings.Contains(joined, "old-shell-output") {
		t.Fatalf("stale output leaked into switched shell screen:\n%s", joined)
	}
	if !strings.Contains(joined, "Microsoft Windows") || snap.Exited || snap.ShellID != "cmd" {
		t.Fatalf("unexpected switched shell snapshot: exited=%v shellID=%q lines=%q", snap.Exited, snap.ShellID, joined)
	}

	// Set as default sends TerminalMsgSetDefault{ShellID: "cmd"}
	cs.setRemoteDefaultShell("cmd")
	last := sent[len(sent)-1]
	if last.Type != protocol.TerminalMsgSetDefault || last.ShellID != "cmd" {
		t.Fatalf("expected TerminalMsgSetDefault(cmd), got %+v", last)
	}

	// Render both N4 & Classic Remote Shell views; verify Shell switcher + Set as default + desktop controls hidden
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4 := ui.NewTester(func(c *ui.Context) {
		drain()
		a.sessionView(c)
	}, 1280, 760)
	for _, want := range []string{"Remote Shell · CMD", "PowerShell 7 · Default", "Git Bash", "Set as default", "Microsoft Windows"} {
		if !ttN4.HasText(want) {
			t.Fatalf("N4 Remote Shell view missing %q; texts=%v", want, ttN4.Texts())
		}
	}
	for _, forbid := range []string{"Display", "Audio", "Actions", "Send file", "Diagnostics"} {
		if ttN4.HasText(forbid) {
			t.Fatalf("N4 Remote Shell toolbar must hide desktop control %q", forbid)
		}
	}

	a.accountPrefs.ThemePreset = "12t"
	ttClassic := ui.NewTester(func(c *ui.Context) {
		drain()
		a.sessionView(c)
	}, 1280, 760)
	for _, want := range []string{"Remote Shell · CMD", "PowerShell 7 · Default", "Set as default", "Microsoft Windows"} {
		if !ttClassic.HasText(want) {
			t.Fatalf("Classic Remote Shell view missing %q; texts=%v", want, ttClassic.Texts())
		}
	}
	if ttClassic.HasText("Display") {
		t.Fatal("Classic Remote Shell toolbar must hide Desktop Display button")
	}

	// Direct close sends TerminalMsgClose synchronously.
	cs.close()
	closedSent := false
	for _, m := range sent {
		if m.Type == protocol.TerminalMsgClose {
			closedSent = true
		}
	}
	if !closedSent {
		t.Fatalf("cs.close() must send TerminalMsgClose synchronously; sent=%+v", sent)
	}
}

func TestRemoteShellHostApprovalOverlayAndDefaultShellSettings(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	tmp := t.TempDir()
	policyPath := filepath.Join(tmp, "host-policy.json")
	cmdPath := filepath.Join(tmp, "host-approval-command.json")
	t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)
	t.Setenv("DESKPEER_HOST_APPROVAL_COMMAND_PATH", cmdPath)

	a := &app{
		client:     client.New(defaultServerURL),
		appearance: appearanceLight,
	}

	// 1. Default Shell Settings persistence (Settings -> Security)
	a.setPersistentHostDefaultShell("zsh")
	pol, err := hostsession.LoadPolicy(policyPath)
	if err != nil || pol.DefaultShell != "zsh" {
		t.Fatalf("host policy DefaultShell = %q err=%v, want zsh", pol.DefaultShell, err)
	}
	a.hostDefaultShell = ""
	a.loadLocalHostPolicy()
	if a.hostDefaultShell != "zsh" {
		t.Fatalf("loadLocalHostPolicy did not restore DefaultShell=zsh, got %q", a.hostDefaultShell)
	}
	a.accountPrefs.ThemePreset = PresetIDN4
	a.activeNav = navSettings
	a.settingsCategory = settingsCatSecurity
	ttSettings := ui.NewTester(a.view, 1280, 2200)
	if !ttSettings.HasText("Remote Shell") || !ttSettings.HasText("Choose the default command-line shell") {
		t.Fatalf("N4 Security settings missing Remote Shell card; texts=%v", ttSettings.Texts())
	}

	// 2. Host Approval Modal for SessionKindShell (N4 + Classic)
	state := hostsession.ApprovalState{
		SessionID:      "sess-shell-approve-1",
		SessionKind:    protocol.SessionKindShell,
		ControllerID:   "ctrl-guest-1",
		ControllerName: "Mobile Phone",
		ControllerOS:   "ios",
		TransportHint:  "p2p",
		Permissions:    protocol.ShellOnlyPermissions(),
		RequestedAt:    time.Now().Unix(),
	}
	a.applyHostApproval(state, true)
	if a.hostApprovalPermissions != protocol.ShellOnlyPermissions() {
		t.Fatalf("applyHostApproval leaked desktop permissions for Remote Shell: %+v", a.hostApprovalPermissions)
	}

	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4Appr := ui.NewTester(a.view, 1060, 700)
	for _, want := range []string{"Remote Shell request (video-free command line)", "Allow this device to open a Remote Shell?", "Interactive command-line shell · No screen/mouse/keyboard/files", "Allow Remote Shell"} {
		if !ttN4Appr.HasText(want) {
			t.Fatalf("N4 Remote Shell approval modal missing %q; texts=%v", want, ttN4Appr.Texts())
		}
	}
	for _, forbid := range []string{"View screen", "Mouse & keyboard", "File transfer", "Trust this device for future sessions", "View only", "Allow control"} {
		if ttN4Appr.HasText(forbid) {
			t.Fatalf("N4 Remote Shell approval modal must hide %q", forbid)
		}
	}
	hostAct := a.buildN4HostActions()
	hostAct.SetApprovalTrust(true)
	hostAct.ApproveViewOnly()
	if a.hostApprovalTrust || a.hostApprovalSubmitting {
		t.Fatal("Trust and ViewOnly must be strict no-ops for Remote Shell approval")
	}

	a.accountPrefs.ThemePreset = "12t"
	ttClassicAppr := ui.NewTester(a.view, 1060, 700)
	if err := ttClassicAppr.Click("Allow Remote Shell"); err != nil {
		t.Fatalf("click Allow Remote Shell: %v", err)
	}
	cmd, err := hostsession.LoadApprovalCommand(cmdPath)
	if err != nil || cmd.Action != hostsession.ActionAllow || cmd.TrustController || cmd.Permissions != protocol.ShellOnlyPermissions() {
		t.Fatalf("Remote Shell approval wrote unsafe decision: cmd=%+v err=%v", cmd, err)
	}

	// 3. Active Host Banner & Floating Overlay for SessionKindShell (N4 + Classic)
	a.hostApprovalOpen = false
	a.hostSessionActive = true
	a.hostSession = hostsession.State{
		Active:         true,
		SessionID:      "sess-shell-live-1",
		SessionKind:    protocol.SessionKindShell,
		ControllerID:   "ctrl-1",
		ControllerName: "MacBook Pro",
		Transport:      "p2p",
		Permissions:    protocol.ShellOnlyPermissions(),
		StartedAt:      time.Now().Unix(),
		UpdatedAt:      time.Now().Unix(),
	}
	a.toggleHostShieldExpanded()
	if a.hostShieldExpanded {
		t.Fatal("toggleHostShieldExpanded must be no-op for Remote Shell host session")
	}

	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4Banner := ui.NewTester(a.view, 1200, 760)
	if !ttN4Banner.HasText("Remote Shell active") || !ttN4Banner.HasText("Kill Switch") {
		t.Fatalf("N4 active Remote Shell host banner missing status/disconnect; texts=%v", ttN4Banner.Texts())
	}
	for _, forbid := range []string{"Pause input", "Send file…"} {
		if ttN4Banner.HasText(forbid) {
			t.Fatalf("N4 Remote Shell host banner must hide %q", forbid)
		}
	}
	ttN4Overlay := ui.NewTester(a.renderN4HostOverlay, 660, 82)
	if !ttN4Overlay.HasText("Remote Shell active") || !ttN4Overlay.HasText("Kill Switch") {
		t.Fatalf("N4 Remote Shell overlay missing status/disconnect; texts=%v", ttN4Overlay.Texts())
	}
	for _, forbid := range []string{"Pause", "Send file", "Shield", "Privacy curtain"} {
		if ttN4Overlay.HasText(forbid) {
			t.Fatalf("N4 Remote Shell overlay must hide %q", forbid)
		}
	}

	a.accountPrefs.ThemePreset = "12t"
	a.hostOverlayExpanded = true
	ttClassicDock := ui.NewTester(a.hostSessionOverlayView, hostSessionPanelWidth, hostSessionPanelCompactHeight)
	if !ttClassicDock.HasText("Remote Shell active") || !ttClassicDock.HasText("Kill Switch") {
		t.Fatalf("Classic Remote Shell dock missing status/disconnect; texts=%v", ttClassicDock.Texts())
	}
	for _, forbid := range []string{"Pause Remote Input", "Send file…", "Expand Shield", "Privacy Curtain"} {
		if ttClassicDock.HasText(forbid) {
			t.Fatalf("Classic Remote Shell dock must hide %q", forbid)
		}
	}
}

func TestRemoteShellCR3StaleReadySetDefaultErrorAndRequestID(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	var sent []protocol.TerminalMessage
	cs := &controllerSession{
		id:   "sess-shell-cr3",
		done: make(chan struct{}),
		term: newSessionTerminalStateForKind(protocol.SessionKindShell, ""),
	}
	cs.term.sendFn = func(m protocol.TerminalMessage) error {
		sent = append(sent, m)
		return nil
	}

	// 1. Open shell -> records activeRequestID and stays !ready until matching Ready arrives.
	cs.openRemoteTerminalWithShell("pwsh")
	if len(sent) != 1 || sent[0].Type != protocol.TerminalMsgOpen || sent[0].RequestID == "" {
		t.Fatalf("unexpected open message: %+v", sent)
	}
	openReqID := sent[0].RequestID

	// Stale Ready with mismatched RequestID must NOT flip ready=true!
	staleReady, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgReady,
		RequestID: "old-req-id",
		ShellID:   "cmd",
	})
	cs.handleTerminalMessage(staleReady)
	if cs.term.ready.Load() {
		t.Fatal("stale TerminalMsgReady must NOT flip ts.ready to true")
	}

	// Matching Ready flips ready=true.
	goodReady, _ := json.Marshal(protocol.TerminalMessage{
		Type:            protocol.TerminalMsgReady,
		RequestID:       openReqID,
		ShellID:         "pwsh",
		CanManageShells: true,
	})
	cs.handleTerminalMessage(goodReady)
	if !cs.term.ready.Load() {
		t.Fatal("matching TerminalMsgReady did not mark terminal ready")
	}

	// 2. Non-active set_default error ("shell_not_found") must NOT clear activeRequestID or openSent!
	setDefErr, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgError,
		RequestID: "set-def-req-99",
		ErrorCode: "shell_not_found",
		Error:     "requested shell is not available",
	})
	cs.handleTerminalMessage(setDefErr)
	cs.term.mu.Lock()
	gotActiveReq := cs.term.activeRequestID
	cs.term.mu.Unlock()
	if gotActiveReq != openReqID || !cs.term.openSent.Load() {
		t.Fatalf("unrelated set_default error corrupted active shell state: activeReq=%q openSent=%v", gotActiveReq, cs.term.openSent.Load())
	}

	// 3. sendTerminalBytes attaches activeRequestID to TerminalMsgInput.
	cs.sendTerminalBytes([]byte("ls\r"))
	if len(sent) < 2 || sent[len(sent)-1].Type != protocol.TerminalMsgInput || sent[len(sent)-1].RequestID != openReqID {
		t.Fatalf("TerminalMsgInput missing activeRequestID: %+v", sent[len(sent)-1])
	}

	// 4. switchRemoteShell resets ready=false until new Ready arrives.
	cs.switchRemoteShell("cmd")
	if cs.term.ready.Load() {
		t.Fatal("switchRemoteShell must clear ts.ready until the new shell emits Ready")
	}
}

func TestDesktopSessionIgnoresUnsolicitedTerminalShellsWithoutEnteringHeadless(t *testing.T) {
	cs := &controllerSession{
		done: make(chan struct{}),
		term: newSessionTerminalStateForKind(protocol.SessionKindDesktop, ""),
	}
	shellsRaw, _ := json.Marshal(protocol.TerminalMessage{
		Type:            protocol.TerminalMsgShells,
		DefaultShell:    "pwsh",
		CanManageShells: true,
		Shells: []protocol.ShellProfile{
			{ID: "pwsh", Name: "PowerShell 7", IsDefault: true},
		},
	})
	cs.handleTerminalMessage(shellsRaw)
	if cs.isHeadlessMode() || cs.isShellMode() {
		t.Fatalf("unsolicited TerminalMsgShells must never hijack a desktop session into headless/shell mode (headless=%v shell=%v)", cs.isHeadlessMode(), cs.isShellMode())
	}
	cs.term.mu.Lock()
	gotDefault := cs.term.defaultShell
	gotManage := cs.term.canManageShells
	gotShellCount := len(cs.term.shells)
	cs.term.activeRequestID = "req-active"
	cs.term.mu.Unlock()
	if gotDefault != "pwsh" || !gotManage || gotShellCount != 1 {
		t.Fatalf("shells catalog metadata was not retained: default=%q canManage=%v count=%d", gotDefault, gotManage, gotShellCount)
	}

	// Stale TerminalMsgReady must be discarded without flipping headless mode.
	staleReadyRaw, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgReady,
		RequestID: "req-stale",
		Shell:     "/bin/bash",
	})
	cs.handleTerminalMessage(staleReadyRaw)
	if cs.isHeadlessMode() {
		t.Fatal("stale TerminalMsgReady must not flip ts.headless to true")
	}

	// Dedicated agentMode and filesMode sessions must never flip ts.headless on Ready or Output.
	readyRaw, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgReady,
		RequestID: "req-active",
		Shell:     "/bin/bash",
	})
	outputRaw, _ := json.Marshal(protocol.TerminalMessage{
		Type:      protocol.TerminalMsgOutput,
		RequestID: "req-active",
		Data:      protocol.EncodeTerminalData([]byte("hello\r\n")),
	})

	agentCS := &controllerSession{
		done:  make(chan struct{}),
		term:  newSessionTerminalStateForKind(protocol.SessionKindDesktop, ""),
		agent: newSessionAgentState(),
	}
	agentCS.agent.active.Store(true)
	agentCS.handleTerminalMessage(readyRaw)
	agentCS.handleTerminalMessage(outputRaw)
	if agentCS.isHeadlessMode() {
		t.Fatal("agentMode session must not enter headless mode on TerminalMsgReady/TerminalMsgOutput")
	}

	filesCS := &controllerSession{
		done:    make(chan struct{}),
		term:    newSessionTerminalStateForKind(protocol.SessionKindDesktop, ""),
		fileMgr: &sessionFileManager{},
	}
	filesCS.fileMgr.standalone.Store(true)
	filesCS.fileMgrPtr.Store(filesCS.fileMgr)
	filesCS.handleTerminalMessage(readyRaw)
	filesCS.handleTerminalMessage(outputRaw)
	if filesCS.isHeadlessMode() {
		t.Fatal("filesMode session must not enter headless mode on TerminalMsgReady/TerminalMsgOutput")
	}

	// A matching active TerminalMsgReady on a pure desktop session still promotes to legacy headless CLI mode.
	cs.handleTerminalMessage(readyRaw)
	if !cs.isHeadlessMode() {
		t.Fatal("matching TerminalMsgReady on a desktop session should promote to headless mode")
	}
}
