package main

import (
	"encoding/json"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	uin4 "syngnat.top/deskpeer/cmd/deskpeer/ui_n4"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func TestControlScreenLockStateUpdatesStateAndRevealPasswordPromptDispatches(t *testing.T) {
	channels, ctrlMsgs, inputMsgs := newConnectedSessionChannels(t)
	cs := &controllerSession{
		targetPlatform: "darwin",
		permissions:    protocol.AllPermissions(),
		channels:       channels,
		inputReady:     true,
	}

	if cs.isRemoteScreenLocked() {
		t.Fatal("new session must start unlocked")
	}

	lockedTrue := true
	rawLocked, err := json.Marshal(protocol.ControlMessage{
		Type:   protocol.ControlScreenLockState,
		Locked: &lockedTrue,
	})
	if err != nil {
		t.Fatal(err)
	}
	cs.handleControl(rawLocked)
	if !cs.isRemoteScreenLocked() {
		t.Fatal("expected ControlScreenLockState(true) to set remoteScreenLocked")
	}

	// Legacy agent without reveal_password_prompt advertised falls back to Enter down/up.
	cs.sendRevealPasswordPrompt()
	for _, wantAction := range []string{"down", "up"} {
		select {
		case ev := <-inputMsgs:
			if ev.Type != "key" || ev.Action != wantAction || ev.Key != "enter" {
				t.Fatalf("fallback input event = %+v, want key %s enter", ev, wantAction)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for fallback Enter %s event", wantAction)
		}
	}

	// Modern agent advertising reveal_password_prompt receives ControlSystemAction.
	perms := protocol.AllPermissions()
	rawPerm, err := json.Marshal(protocol.ControlMessage{
		Type:          protocol.ControlPermissions,
		Permissions:   &perms,
		SystemActions: protocol.SupportedSystemActions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	cs.handleControl(rawPerm)
	cs.sendRevealPasswordPrompt()
	select {
	case msg := <-ctrlMsgs:
		if msg.Type != protocol.ControlSystemAction || msg.Action != protocol.SystemActionRevealPasswordPrompt {
			t.Fatalf("control msg = %#v, want system.action reveal_password_prompt", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for reveal_password_prompt control message")
	}

	// Unlock clears remoteScreenLocked.
	lockedFalse := false
	rawUnlocked, err := json.Marshal(protocol.ControlMessage{
		Type:   protocol.ControlScreenLockState,
		Locked: &lockedFalse,
	})
	if err != nil {
		t.Fatal(err)
	}
	cs.handleControl(rawUnlocked)
	if cs.isRemoteScreenLocked() {
		t.Fatal("expected ControlScreenLockState(false) to clear remoteScreenLocked")
	}
}

func TestDesktopVideoStageAutoFocusesOnFirstInteractiveFrameSoEnterWorksImmediately(t *testing.T) {
	var sent []input.Event
	interactive := false
	cs := &controllerSession{
		id:             "sess-lock-focus",
		targetName:     "MacBook-Pro",
		targetPlatform: "darwin",
		permissions:    protocol.AllPermissions(),
		bitmap:         ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16))),
		channels:       session.Channels{Input: new(webrtc.DataChannel)},
		inputReady:     true,
		inputSender: func(ev input.Event) {
			sent = append(sent, ev)
		},
	}

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			cs.renderVideoStageImage(c, interactive)
		})
	}, 960, 600)

	// Frame 1: still waiting for first video frame -> non-interactive.
	tt.Frame()
	// Frame 2: first video frame arrives -> transitions to interactive and claims focus.
	interactive = true
	tt.Frame()

	// Press Enter WITHOUT clicking the video stage first.
	tt.Key(0, ui.KeyEnter)

	foundEnterDown := false
	for _, ev := range sent {
		if ev.Type == "key" && ev.Action == "down" && (ev.Code == uint32(ui.CodeEnter) || ev.Key == "enter") {
			foundEnterDown = true
			break
		}
	}
	if !foundEnterDown {
		t.Fatalf("expected Enter keystroke forwarded without clicking canvas first; sent=%+v", sent)
	}
}

func TestN4And12TRemoteScreenLockBannerVisibilityAndAction(t *testing.T) {
	origLocale := appLocale
	appLocale = func() string { return "en" }
	t.Cleanup(func() { appLocale = origLocale })

	// 1. N4 session window banner + button
	revealed := 0
	locked := false
	ttN4 := ui.NewTester(func(c *ui.Context) {
		uin4.RenderSessionWindow(c, uibridge.SessionState{
			Dark:               false,
			DeviceName:         "Studio-Mac",
			Connected:          true,
			HasVideoFrame:      true,
			KeyboardAllowed:    true,
			RemoteScreenLocked: locked,
		}, uibridge.SessionActions{
			SendRevealPasswordPrompt: func() { revealed++ },
		}, nil)
	}, 1200, 720)
	if err := ttN4.Click("Show password box"); err == nil {
		t.Fatal("N4 Show password box button must be hidden when remote screen is unlocked")
	}
	locked = true
	ttN4.Frame()
	ttN4.Advance(300 * time.Millisecond)
	if err := ttN4.Click("Show password box"); err != nil {
		t.Fatalf("expected N4 Show password box button when locked: %v", err)
	}
	if revealed != 1 {
		t.Fatalf("N4 reveal callback count = %d, want 1", revealed)
	}

	// 2. 12T session view banner + button + focus handoff back to canvas
	var sent []input.Event
	cs := &controllerSession{
		id:             "sess-12t-lock",
		targetName:     "Studio-Mac",
		targetPlatform: "darwin",
		permissions:    protocol.AllPermissions(),
		bitmap:         ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16))),
		channels:       session.Channels{Input: new(webrtc.DataChannel)},
		inputReady:     true,
		inputSender: func(ev input.Event) {
			sent = append(sent, ev)
		},
	}
	cs.mediaConnected.Store(true)
	cs.firstFrameReady.Store(true)
	a := &app{
		session: cs,
	}
	a.accountPrefs.ThemePreset = "12t"
	tt12T := ui.NewTester(a.sessionView, 1200, 720)
	if err := tt12T.Click("Show password box"); err == nil {
		t.Fatal("12T Show password box button must be hidden when unlocked")
	}

	cs.remoteScreenLocked.Store(true)
	tt12T.Frame()
	tt12T.Advance(300 * time.Millisecond)
	if err := tt12T.Click("Show password box"); err != nil {
		t.Fatalf("expected 12T Show password box button when locked: %v", err)
	}
	if len(sent) < 2 || sent[0].Key != "enter" || sent[0].Action != "down" || sent[1].Key != "enter" || sent[1].Action != "up" {
		t.Fatalf("expected 12T Show password box click to emit Enter down/up, got %+v", sent)
	}
	// Next frame applies focus handoff so typing goes straight to the Mac password box.
	tt12T.Frame()
	sent = nil
	tt12T.Key(0, ui.KeyEnter)
	if len(sent) == 0 {
		t.Fatal("expected focus returned to video canvas after clicking Show password box")
	}
}

func TestLocalViewOnlyBlocksSystemActionsAndDisablesLockPromptButtons(t *testing.T) {
	origLocale := appLocale
	appLocale = func() string { return "en" }
	t.Cleanup(func() { appLocale = origLocale })

	channels, ctrlMsgs, inputMsgs := newConnectedSessionChannels(t)
	cs := &controllerSession{
		id:             "sess-view-only",
		targetName:     "Studio-Mac",
		targetPlatform: "darwin",
		permissions:    protocol.AllPermissions(),
		bitmap:         ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16))),
		channels:       channels,
		inputReady:     true,
	}
	cs.setRemoteSystemActions(protocol.SupportedSystemActions())
	cs.mediaConnected.Store(true)
	cs.firstFrameReady.Store(true)
	cs.remoteScreenLocked.Store(true)
	cs.localViewOnly.Store(true)

	for _, action := range protocol.SupportedSystemActions() {
		if cs.triggerRemoteSystemAction(action) {
			t.Fatalf("triggerRemoteSystemAction(%q) must be blocked in localViewOnly mode", action)
		}
	}
	select {
	case msg := <-ctrlMsgs:
		t.Fatalf("unexpected control action sent in localViewOnly mode: %#v", msg)
	case ev := <-inputMsgs:
		t.Fatalf("unexpected input event sent in localViewOnly mode: %#v", ev)
	default:
	}

	// N4 banner button must be disabled in LocalViewOnly mode.
	revealed := 0
	ttN4 := ui.NewTester(func(c *ui.Context) {
		uin4.RenderSessionWindow(c, uibridge.SessionState{
			DeviceName:         "Studio-Mac",
			Connected:          true,
			HasVideoFrame:      true,
			KeyboardAllowed:    true,
			LocalViewOnly:      true,
			RemoteScreenLocked: true,
		}, uibridge.SessionActions{
			SendRevealPasswordPrompt: func() { revealed++ },
		}, nil)
	}, 1200, 720)
	ttN4.Advance(300 * time.Millisecond)
	_ = ttN4.Click("Show password box")
	if revealed != 0 {
		t.Fatalf("N4 Show password box clicked in LocalViewOnly mode: revealed=%d, want 0", revealed)
	}

	// 12T banner button must also be disabled in localViewOnly mode.
	a := &app{session: cs}
	a.accountPrefs.ThemePreset = "12t"
	tt12T := ui.NewTester(a.sessionView, 1200, 720)
	tt12T.Advance(300 * time.Millisecond)
	_ = tt12T.Click("Show password box")
	select {
	case msg := <-ctrlMsgs:
		t.Fatalf("12T Show password box sent control action in localViewOnly mode: %#v", msg)
	case ev := <-inputMsgs:
		t.Fatalf("12T Show password box sent input in localViewOnly mode: %#v", ev)
	default:
	}
}

func TestN4RenderSessionViewRevealButtonAndTabSwitchHandFocusToCanvas(t *testing.T) {
	origLocale := appLocale
	appLocale = func() string { return "en" }
	t.Cleanup(func() { appLocale = origLocale })

	var sentA []input.Event
	csA := &controllerSession{
		id:             "sess-mac-a",
		targetName:     "Mac-A",
		targetPlatform: "darwin",
		permissions:    protocol.AllPermissions(),
		bitmap:         ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16))),
		channels:       session.Channels{Input: new(webrtc.DataChannel)},
		inputReady:     true,
		inputSender:    func(ev input.Event) { sentA = append(sentA, ev) },
	}
	csA.mediaConnected.Store(true)
	csA.firstFrameReady.Store(true)
	csA.remoteScreenLocked.Store(true)

	csB := &controllerSession{
		id:             "sess-win-b",
		targetName:     "Win-B",
		targetPlatform: "windows",
		permissions:    protocol.AllPermissions(),
		bitmap:         ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16))),
		channels:       session.Channels{Input: new(webrtc.DataChannel)},
		inputReady:     true,
	}
	csB.mediaConnected.Store(true)
	csB.firstFrameReady.Store(true)

	a := &app{
		session:         csA,
		activeSessionID: csA.id,
		sessions:        []*controllerSession{csA, csB},
	}
	a.accountPrefs.ThemePreset = PresetIDN4
	csA.app = a
	csB.app = a

	tt := ui.NewTester(a.renderN4SessionView, 1200, 720)
	tt.Advance(300 * time.Millisecond)

	// 1. Clicking N4 Show password box sends Enter AND hands focus back to video stage.
	if err := tt.Click("Show password box"); err != nil {
		t.Fatalf("click N4 Show password box: %v", err)
	}
	if len(sentA) < 2 || sentA[0].Key != "enter" || sentA[1].Key != "enter" {
		t.Fatalf("expected N4 Show password box to emit Enter down/up, got %+v", sentA)
	}
	tt.Frame()
	sentA = nil
	tt.Key(0, ui.KeyEnter)
	if len(sentA) == 0 {
		t.Fatal("expected N4 focus returned to video canvas after clicking Show password box")
	}

	// 2. Switching Tab A -> Tab B -> Tab A restores focus to Tab A canvas so Enter works immediately.
	a.activateSessionTab(csB.id)
	tt.Frame()
	a.activateSessionTab(csA.id)
	tt.Frame()
	sentA = nil
	tt.Key(0, ui.KeyEnter)
	if len(sentA) == 0 {
		t.Fatal("expected Enter forwarded to locked Mac tab immediately after switching back to it")
	}
}

func TestSecureDesktopErrorHidesConflictingLockBannerAndClearsOnUnlock(t *testing.T) {
	origLocale := appLocale
	appLocale = func() string { return "en" }
	t.Cleanup(func() { appLocale = origLocale })

	cs := &controllerSession{
		id:             "sess-sec-desk-conflict",
		targetName:     "Windows-PC",
		targetPlatform: "windows",
		permissions:    protocol.AllPermissions(),
		bitmap:         ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16))),
		channels:       session.Channels{Input: new(webrtc.DataChannel)},
		inputReady:     true,
	}
	cs.mediaConnected.Store(true)
	cs.firstFrameReady.Store(true)
	cs.remoteScreenLocked.Store(true)

	a := &app{session: cs, activeSessionID: cs.id, sessions: []*controllerSession{cs}}
	a.accountPrefs.ThemePreset = PresetID12T

	tt12T := ui.NewTester(a.sessionView, 1200, 720)
	tt12T.Advance(300 * time.Millisecond)
	if !tt12T.HasText("Show password box") {
		t.Fatal("12T should show 'Show password box' banner while locked and not blocked")
	}
	ttN4 := ui.NewTester(a.renderN4SessionView, 1200, 720)
	ttN4.Advance(300 * time.Millisecond)
	if !ttN4.HasText("Show password box") {
		t.Fatal("N4 should show 'Show password box' banner while locked and not blocked")
	}

	rawErr, err := json.Marshal(protocol.ControlMessage{
		Type:    protocol.ControlError,
		Code:    protocol.ErrorCodeInputSecureDesktop,
		Message: "Remote PC is on the Windows lock screen or UAC prompt.",
	})
	if err != nil {
		t.Fatalf("marshal secure desktop error: %v", err)
	}
	cs.handleControl(rawErr)

	tt12T.Frame()
	tt12T.Advance(300 * time.Millisecond)
	if tt12T.HasText("Show password box") {
		t.Fatal("12T must hide conflicting 'Show password box' banner after secure desktop block")
	}
	if !tt12T.HasText(remoteSecureDesktopWarningMessage) {
		t.Fatal("12T should show objective secure desktop warning text")
	}

	ttN4.Frame()
	ttN4.Advance(300 * time.Millisecond)
	if ttN4.HasText("Show password box") {
		t.Fatal("N4 must hide conflicting 'Show password box' banner after secure desktop block")
	}
	if !ttN4.HasText(remoteSecureDesktopWarningMessage) {
		t.Fatal("N4 should show objective secure desktop warning text")
	}

	// Dismissing the warning banner keeps the conflicting lock prompt hidden until unlock.
	cs.dismissRemoteWarning()
	tt12T.Frame()
	ttN4.Frame()
	if tt12T.HasText("Show password box") || ttN4.HasText("Show password box") {
		t.Fatal("dismissing secure desktop warning must keep 'Show password box' hidden until unlock")
	}

	// Re-emit warning, then unlock -> clears both remoteSecureDesktopBlocked and warning.
	cs.handleControl(rawErr)
	unlocked := false
	rawUnlock, _ := json.Marshal(protocol.ControlMessage{Type: protocol.ControlScreenLockState, Locked: &unlocked})
	cs.handleControl(rawUnlock)
	if cs.isRemoteSecureDesktopBlocked() {
		t.Fatal("unlock must clear remoteSecureDesktopBlocked")
	}
	if code, msg := cs.activeRemoteWarning(); code != "" || msg != "" {
		t.Fatalf("unlock must clear stale secure desktop warning, got (%q, %q)", code, msg)
	}
}
