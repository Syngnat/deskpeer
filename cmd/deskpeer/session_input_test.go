package main

import (
	"encoding/json"
	"image"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func TestQueuePointerMoveCoalescesAndCancels(t *testing.T) {
	cs := &controllerSession{
		lastPointerSent: time.Now(),
	}
	cs.queuePointerMove(0.2, 0.3)
	cs.queuePointerMove(0.8, 0.9)

	cs.pointerMu.Lock()
	pending := cs.pendingPointer
	gotX, gotY := cs.pendingPointerX, cs.pendingPointerY
	cs.pointerMu.Unlock()

	if !pending || gotX != 0.8 || gotY != 0.9 {
		t.Fatalf("coalesced state = pending:%t pos:(%.2f,%.2f)", pending, gotX, gotY)
	}

	cs.cancelPendingPointerMove()

	cs.pointerMu.Lock()
	pendingAfter := cs.pendingPointer
	cs.pointerMu.Unlock()

	if pendingAfter {
		t.Fatalf("expected cancelled pointer move, got pending:%t", pendingAfter)
	}
}

func TestSessionViewKeepsVisibleCursorAndMapsPointerInput(t *testing.T) {
	origLocale, origChosen, origSet := appLocale, appChosenLocale, appSetLocale
	origVersion, origIsDev := appVersion, appIsDev
	t.Cleanup(func() {
		appLocale = origLocale
		appChosenLocale = origChosen
		appSetLocale = origSet
		appVersion = origVersion
		appIsDev = origIsDev
	})
	appLocale = func() string { return "en" }
	appChosenLocale = func() string { return "en" }
	appSetLocale = func(string) {}
	appVersion = func() string { return "0.0.24" }
	appIsDev = func() bool { return false }

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pc.Close()
	dc, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}

	cs := &controllerSession{
		bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
		monitors: []protocol.MonitorInfo{
			{ID: 0, Name: "Display 1", Width: 1920, Height: 1080, RefreshRate: 60, Primary: true},
		},
		selectedMonitor:   0,
		videoCodecChoices: []protocol.VideoCodec{protocol.VideoCodecAuto, protocol.VideoCodecVP8, protocol.VideoCodecVP9},
		permissions:       protocol.AllPermissions(),
		channels:          session.Channels{Input: dc},
		inputReady:        true,
	}
	cs.applyMonitorDefaults(cs.monitors[0])
	a := &app{session: cs}
	cs.app = a

	var viewCtx *ui.Context
	tt := ui.NewTester(func(c *ui.Context) {
		viewCtx = c
		a.sessionView(c)
	}, 1280, 800)

	tt.Move(640, 450)
	if got := tt.Cursor(); got == ui.CursorNone {
		t.Fatalf("session view hid local cursor (%v), want visible cursor fallback", got)
	}
	if viewCtx == nil {
		t.Fatal("sessionView context was not captured")
	}

	bounds := cs.screen.Bounds(viewCtx)
	if bounds.W <= 0 || bounds.H <= 0 {
		t.Fatalf("screen bounds invalid: %+v", bounds)
	}
	if bounds.Y+bounds.H > 800.5 {
		t.Fatalf("screen bounds clipped below window bottom: %+v", bounds)
	}

	localX := 640 - bounds.X
	localY := 450 - bounds.Y
	nx, ny, ok := cs.normalized(viewCtx, localX, localY)
	if !ok {
		t.Fatalf("normalized(%v, %v) returned ok=false (bounds=%+v)", localX, localY, bounds)
	}
	if math.Abs(nx-0.5) > 0.02 || ny <= 0 || ny >= 1 {
		t.Fatalf("normalized = (%.4f, %.4f), want x near 0.5 and y in (0, 1)", nx, ny)
	}

	// Ensure pointer click dispatch through HandleInput executes without panic.
	tt.ClickAt(640, 450)

	// Once the first video frame is active with mouse permission, single-cursor mode hides the local cursor.
	cs.firstFrameReady.Store(true)
	tt.Frame()
	tt.Move(641, 450)
	if got := tt.Cursor(); got != ui.CursorNone {
		t.Fatalf("after first frame cursor = %v, want ui.CursorNone", got)
	}

	// Toggling local cursor restores local pointer visibility.
	cs.toggleLocalCursor()
	tt.Frame()
	tt.Move(642, 450)
	if got := tt.Cursor(); got == ui.CursorNone {
		t.Fatalf("after toggleLocalCursor cursor = %v, want visible cursor", got)
	}

	// Moving does not claim UI input events (avoids full UI repaints), while presses/releases still do.
	if cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputPointerMove, X: localX, Y: localY}) {
		t.Fatal("handleInput(InputPointerMove) = true, want false to avoid 240 Hz full repaints")
	}
	if !cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputPointerDown, X: localX, Y: localY, Button: 0}) {
		t.Fatal("handleInput(InputPointerDown) = false, want true")
	}
	if !cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputPointerUp, X: localX, Y: localY, Button: 0}) {
		t.Fatal("handleInput(InputPointerUp) = false, want true")
	}
}

func TestSessionInputChannelOpenChecksReadyState(t *testing.T) {
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pc.Close()
	dc, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}

	cs := &controllerSession{}
	if cs.inputChannelOpen() {
		t.Fatal("inputChannelOpen() = true with nil Input channel")
	}

	cs.channels.Input = dc
	if cs.inputChannelOpen() {
		t.Fatal("inputChannelOpen() = true before inputReady or open ReadyState")
	}

	cs.inputReady = true
	if !cs.inputChannelOpen() {
		t.Fatal("inputChannelOpen() = false with inputReady=true and non-nil Input channel")
	}

	cs.closed.Store(true)
	if cs.inputChannelOpen() {
		t.Fatal("inputChannelOpen() = true after session closed")
	}
}

func TestRemoteWarningPersistsAndShowsLocalCursor(t *testing.T) {
	origLocale, origChosen, origSet := appLocale, appChosenLocale, appSetLocale
	t.Cleanup(func() {
		appLocale = origLocale
		appChosenLocale = origChosen
		appSetLocale = origSet
	})
	appLocale = func() string { return "en" }
	appChosenLocale = func() string { return "en" }
	appSetLocale = func(string) {}

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pc.Close()
	dc, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}

	cs := &controllerSession{
		bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
		monitors: []protocol.MonitorInfo{
			{ID: 0, Name: "Display 1", Width: 1920, Height: 1080, RefreshRate: 60, Primary: true},
		},
		selectedMonitor:   0,
		videoCodecChoices: []protocol.VideoCodec{protocol.VideoCodecAuto, protocol.VideoCodecVP8},
		permissions:       protocol.AllPermissions(),
		channels:          session.Channels{Input: dc},
		inputReady:        true,
	}
	cs.firstFrameReady.Store(true)
	cs.applyMonitorDefaults(cs.monitors[0])
	a := &app{session: cs}
	cs.app = a

	tt := ui.NewTester(func(c *ui.Context) {
		a.sessionView(c)
	}, 1280, 800)

	if !cs.shouldHideLocalCursor() {
		t.Fatal("expected local cursor hidden before UIPI warning")
	}

	raw, err := json.Marshal(protocol.ControlMessage{
		Type:    protocol.ControlError,
		Code:    protocol.ErrorCodeInputPrivilege,
		Message: "SendInput blocked by UIPI",
	})
	if err != nil {
		t.Fatalf("marshal control error: %v", err)
	}
	cs.handleControl(raw)

	code, warning := cs.activeRemoteWarning()
	if code != protocol.ErrorCodeInputPrivilege || !strings.Contains(warning, "UIPI") {
		t.Fatalf("activeRemoteWarning = (%q, %q), want UIPI warning", code, warning)
	}
	if cs.shouldHideLocalCursor() {
		t.Fatal("shouldHideLocalCursor() = true during active UIPI warning, want false")
	}

	// Simulate subsequent 1s video status FPS overwrite; persistent warning must remain visible.
	cs.status = "VP8 stream: 60 fps · 1920x1080"
	tt.Frame()
	tt.Move(640, 450)
	if got := tt.Cursor(); got == ui.CursorNone {
		t.Fatalf("cursor = %v while UIPI warning active, want visible cursor", got)
	}
	if _, persisted := cs.activeRemoteWarning(); persisted == "" {
		t.Fatal("remote warning vanished after status FPS update")
	}

	cs.dismissRemoteWarning()
	if c, w := cs.activeRemoteWarning(); c != "" || w != "" {
		t.Fatalf("after dismiss activeRemoteWarning = (%q, %q), want empty", c, w)
	}
	if !cs.shouldHideLocalCursor() {
		t.Fatal("expected local cursor hidden again after dismissing UIPI warning")
	}

	rawSecure, err := json.Marshal(protocol.ControlMessage{
		Type:    protocol.ControlError,
		Code:    protocol.ErrorCodeInputSecureDesktop,
		Message: "Remote PC is on the Windows lock screen or UAC prompt.",
	})
	if err != nil {
		t.Fatalf("marshal secure desktop error: %v", err)
	}
	cs.handleControl(rawSecure)
	secCode, secWarn := cs.activeRemoteWarning()
	if secCode != protocol.ErrorCodeInputSecureDesktop || (!strings.Contains(secWarn, "Restart DeskPeer") && !strings.Contains(secWarn, "重启远端 DeskPeer")) {
		t.Fatalf("activeRemoteWarning = (%q, %q), want objective secure desktop warning", secCode, secWarn)
	}
	if strings.Contains(strings.ToLower(secWarn), "settings") || strings.Contains(secWarn, "设置") {
		t.Fatalf("secure desktop warning must not tell user to enable service in Settings: %q", secWarn)
	}
	if !cs.isRemoteSecureDesktopBlocked() {
		t.Fatal("expected secure desktop error to mark remoteSecureDesktopBlocked=true")
	}
	if cs.shouldHideLocalCursor() {
		t.Fatal("shouldHideLocalCursor() = true during active secure desktop warning, want false")
	}
	cs.dismissRemoteWarning()
	if !cs.shouldHideLocalCursor() {
		t.Fatal("expected local cursor hidden again after dismissing warning")
	}

	// Legacy agent message mentioning "Enable DeskPeer System Service in Settings"
	// must also normalize to the objective wording with no Settings guidance.
	rawLegacy, err := json.Marshal(protocol.ControlMessage{
		Type:    protocol.ControlError,
		Code:    protocol.ErrorCodeInputSASService,
		Message: "Ctrl+Alt+Del requires DeskPeer System Service on the remote PC. Enable DeskPeer System Service in Settings on the remote PC.",
	})
	if err != nil {
		t.Fatalf("marshal legacy SAS error: %v", err)
	}
	cs.handleControl(rawLegacy)
	sasCode, sasWarn := cs.activeRemoteWarning()
	if sasCode != protocol.ErrorCodeInputSASService || (!strings.Contains(sasWarn, "Restart DeskPeer") && !strings.Contains(sasWarn, "重启远端 DeskPeer")) {
		t.Fatalf("SAS activeRemoteWarning = (%q, %q), want objective SAS warning", sasCode, sasWarn)
	}
	if strings.Contains(strings.ToLower(sasWarn), "settings") || strings.Contains(sasWarn, "设置") {
		t.Fatalf("SAS warning must not tell user to enable service in Settings: %q", sasWarn)
	}
}

func TestHandleKeyAndIMESafetyAndDragClamping(t *testing.T) {
	origLocale, origChosen, origSet := appLocale, appChosenLocale, appSetLocale
	origVersion, origIsDev := appVersion, appIsDev
	t.Cleanup(func() {
		appLocale = origLocale
		appChosenLocale = origChosen
		appSetLocale = origSet
		appVersion = origVersion
		appIsDev = origIsDev
	})
	appLocale = func() string { return "en" }
	appChosenLocale = func() string { return "en" }
	appSetLocale = func(string) {}
	appVersion = func() string { return "0.0.24" }
	appIsDev = func() bool { return false }

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pc.Close()
	dc, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}
	cs := &controllerSession{
		bitmap:            ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
		permissions:       protocol.AllPermissions(),
		channels:          session.Channels{Input: dc},
		inputReady:        true,
		targetPlatform:    "windows",
		swapCmdCtrl:       true,
		lastPointerX:      0.5,
		lastPointerY:      0.5,
		monitors:          []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
		selectedMonitor:   0,
		videoCodecChoices: []protocol.VideoCodec{protocol.VideoCodecAuto, protocol.VideoCodecVP8},
	}
	a := &app{session: cs}
	cs.app = a
	var viewCtx *ui.Context
	ui.NewTester(func(c *ui.Context) {
		viewCtx = c
		a.sessionView(c)
	}, 1280, 800)

	// Normal Spacebar keydown must not be swallowed (tracked in heldKeys).
	if !cs.handleKey(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeySpace, Code: ui.CodeSpace}) {
		t.Fatal("handleKey(KeySpace down) = false")
	}
	if cs.shouldDeferTextKeys() {
		if !cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputText, Text: " "}) {
			t.Fatal("handleInput(InputText space) = false")
		}
	}
	if _, held := cs.heldKeys[heldKey{Code: uint32(ui.CodeSpace)}]; !held {
		t.Fatal("expected Spacebar recorded in heldKeys instead of swallowed")
	}
	if !cs.handleKey(ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeySpace, Code: ui.CodeSpace}) {
		t.Fatal("handleKey(KeySpace up) = false")
	}

	// SuperLeft maps to ControlLeft when swapCmdCtrl is enabled.
	if !cs.handleKey(ui.InputEvent{Kind: ui.InputKeyDown, Code: ui.CodeSuperLeft}) {
		t.Fatal("handleKey(CodeSuperLeft) = false")
	}
	if _, held := cs.heldKeys[heldKey{Code: uint32(ui.CodeControlLeft)}]; !held {
		t.Fatal("expected SuperLeft swapped to ControlLeft in heldKeys")
	}
	cs.handleKey(ui.InputEvent{Kind: ui.InputKeyUp, Code: ui.CodeSuperLeft})

	// Active local-IME composition blocks raw KeyDown until committed.
	cs.localIME.Store(true)
	if !cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputCompose, Text: "nih"}) {
		t.Fatal("InputCompose did not return true")
	}
	cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEnter, Code: ui.CodeEnter})
	if _, held := cs.heldKeys[heldKey{Code: uint32(ui.CodeEnter)}]; held {
		t.Fatal("Enter keydown leaked while IME composing")
	}
	cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputCompose, Text: ""})
	if !cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputText, Text: "你好"}) {
		t.Fatal("InputText commit returned false")
	}
	cs.localIME.Store(false)

	// Drag outside fitted bounds clamps and releases at last pointer position cleanly.
	bounds := cs.screen.Bounds(viewCtx)
	if !cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputPointerDown, X: bounds.W / 2, Y: bounds.H / 2, Button: 0}) {
		t.Fatal("InputPointerDown failed")
	}
	if cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputPointerMove, X: bounds.W + 200, Y: bounds.H / 2}) {
		t.Fatal("drag move should still return false to avoid full rebuilds")
	}
	if cs.lastPointerX != 1.0 {
		t.Fatalf("drag edge clamp lastPointerX = %v, want 1.0", cs.lastPointerX)
	}
	if !cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputPointerUp, X: bounds.W + 250, Y: -50, Button: 0}) {
		t.Fatal("InputPointerUp outside bounds dropped button release")
	}
	if cs.hasHeldButton() {
		t.Fatal("heldButtons not cleared when released outside bounds")
	}

	// Verify scroll clamping and InputCommand return value.
	if got := clampScrollDelta(99999); got != maxScrollDelta {
		t.Fatalf("clampScrollDelta(99999) = %d, want %d", got, maxScrollDelta)
	}
	if !cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputCommand, Text: "copy"}) {
		t.Fatal("InputCommand(copy) returned false")
	}
	if len(input.Event{}.Type) != 0 {
		t.Fatal("unexpected zero value")
	}
}
