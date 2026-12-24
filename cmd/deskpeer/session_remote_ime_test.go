package main

import (
	"image"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func TestRemoteIMEIsDefaultAndDisablesLocalStageTextInput(t *testing.T) {
	prefsPath := filepath.Join(t.TempDir(), "ui-prefs.json")
	t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)

	def := defaultLocalUIPrefs()
	if def.IMEInputMode != imeInputModeRemote {
		t.Fatalf("defaultLocalUIPrefs().IMEInputMode = %q, want %q", def.IMEInputMode, imeInputModeRemote)
	}

	a := newSettingsTestApp(appearanceLight)
	cs := &controllerSession{
		app:         a,
		bitmap:      ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
		permissions: protocol.AllPermissions(),
	}
	cs.firstFrameReady.Store(true)
	cs.stageFocusPending.Store(true)

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			cs.renderVideoStageImage(c, true)
		})
	}, 960, 540)

	if active, _ := tt.TextInputActive(); active {
		t.Fatalf("default remote-IME stage must disable local OS text input (TextInputActive=%v, want false)", active)
	}

	// Switch to Local IME: stage enables OS TextCaret and preedit overlay works.
	cs.setRemoteIME(false)
	tt.Frame()
	if active, _ := tt.TextInputActive(); !active {
		t.Fatalf("local-IME stage must enable OS text input (TextInputActive=%v, want true)", active)
	}
	if loaded := loadLocalPrefsFromPath(prefsPath); loaded.IMEInputMode != imeInputModeLocal {
		t.Fatalf("persisted IMEInputMode = %q, want %q", loaded.IMEInputMode, imeInputModeLocal)
	}

	// Start composing locally, then switch back to Remote IME: composition & occlusion clear immediately.
	cs.handleComposeInput("w'w'w", 5)
	if !isVideoStageOccluded(cs) {
		t.Fatal("expected local IME composition to occlude stage before switching back")
	}
	cs.setRemoteIME(true)
	tt.Frame()
	if active, _ := tt.TextInputActive(); active {
		t.Fatalf("switching back to remote-IME must disable local OS text input (TextInputActive=%v, want false)", active)
	}
	if txt, _ := cs.imeComposeSnapshot(); txt != "" {
		t.Fatalf("switching to remote-IME left stale preedit %q", txt)
	}
	if cs.imeComposingAtomic.Load() || cs.imeOccludeHoldAtomic.Load() {
		t.Fatalf("switching to remote-IME must immediately clear IME composing/hold flags (composing=%v hold=%v)",
			cs.imeComposingAtomic.Load(), cs.imeOccludeHoldAtomic.Load())
	}
	if loaded := loadLocalPrefsFromPath(prefsPath); loaded.IMEInputMode != imeInputModeRemote {
		t.Fatalf("persisted IMEInputMode after switching back = %q, want %q", loaded.IMEInputMode, imeInputModeRemote)
	}
}

func TestRemoteIMEForwardsPhysicalKeysImmediatelyAndDropsDuplicateTextOrCompose(t *testing.T) {
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	dc, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}
	deferOn := true
	var sent []input.Event
	cs := &controllerSession{
		bitmap:        ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 100, 100))),
		permissions:   protocol.AllPermissions(),
		channels:      session.Channels{Input: dc},
		inputReady:    true,
		deferTextKeys: &deferOn,
		inputSender: func(ev input.Event) {
			sent = append(sent, ev)
		},
	}
	cs.firstFrameReady.Store(true)

	// In default remote-IME mode (Option B), macOS must NOT withhold printable keys
	// waiting for local IME interpretKeyEvents:, so 'w' forwards immediately as physical KeyDown.
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyW, Code: ui.CodeKeyW})
	if len(sent) != 1 || sent[0].Type != "key" || sent[0].Action != "down" || sent[0].Code != uint32(ui.CodeKeyW) {
		t.Fatalf("remote-IME keyDown sent = %#v, want immediate physical KeyW down", sent)
	}
	// Duplicate WM_CHAR InputText or stray InputCompose must be ignored (no double text,
	// no presenter occlusion, and return false so MyGo skips redundant WM_PAINT frames).
	if cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "w"}) {
		t.Fatal("remote-IME dropped InputText must return false to avoid redundant WM_PAINT per keystroke")
	}
	if cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "w'w", Caret: 3}) {
		t.Fatal("remote-IME no-op InputCompose must return false to avoid redundant WM_PAINT")
	}
	if len(sent) != 1 {
		t.Fatalf("remote-IME must ignore local InputText/InputCompose; sent = %#v", sent)
	}
	if txt, _ := cs.imeComposeSnapshot(); txt != "" {
		t.Fatalf("remote-IME must not display local preedit overlay; got %q", txt)
	}
	if isVideoStageOccluded(cs) {
		t.Fatal("remote-IME must not occlude zero-copy native presenter")
	}
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyW, Code: ui.CodeKeyW})
	if len(sent) != 2 || sent[1].Type != "key" || sent[1].Action != "up" || sent[1].Code != uint32(ui.CodeKeyW) {
		t.Fatalf("remote-IME keyUp sent = %#v, want physical KeyW up", sent)
	}

	// Shift key (common Windows IME Chinese/English toggle) passes straight through.
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Code: ui.CodeShiftLeft})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Code: ui.CodeShiftLeft})
	if len(sent) != 4 || sent[2].Code != uint32(ui.CodeShiftLeft) || sent[2].Action != "down" || sent[3].Action != "up" {
		t.Fatalf("remote-IME shift toggle events = %#v", sent)
	}
}

func TestRemoteIMEToggleExposedAcross12TN4AndMinimal(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	prefsPath := filepath.Join(t.TempDir(), "ui-prefs.json")
	t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)

	for _, preset := range []string{PresetID12T, PresetIDN4, PresetIDMinimal} {
		t.Run(preset, func(t *testing.T) {
			a := newSettingsTestApp(appearanceLight)
			a.accountPrefs.ThemePreset = preset
			cs := &controllerSession{
				app:                a,
				id:                 "sess-remote-ime-" + preset,
				targetID:           "dev-1",
				targetName:         "Office-PC",
				targetPlatform:     "windows",
				bitmap:             ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
				permissions:        protocol.AllPermissions(),
				actionsPopoverOpen: true,
			}
			cs.mediaConnected.Store(true)
			cs.firstFrameReady.Store(true)
			a.sessions = []*controllerSession{cs}
			a.activeSessionID = cs.id
			a.session = cs

			var viewCtx *ui.Context
			tt := ui.NewTester(func(c *ui.Context) {
				viewCtx = c
				a.sessionView(c)
			}, 1280, 800)

			found := false
			for _, txt := range tt.Texts() {
				if strings.Contains(txt, "远端输入法") {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("preset %s actions popover missing 远端输入法 toggle; texts=%v", preset, tt.Texts())
			}
			if !cs.useRemoteIME() {
				t.Fatalf("preset %s expected default Remote IME = true", preset)
			}
			st := a.buildN4SessionState(viewCtx, cs, sessionStageStatus{})
			if !st.RemoteIME {
				t.Fatalf("preset %s uibridge SessionState.RemoteIME = false, want true", preset)
			}
			acts := a.buildN4SessionActions(cs)
			acts.ToggleRemoteIME(false)
			if cs.useRemoteIME() {
				t.Fatalf("preset %s ToggleRemoteIME(false) did not switch to local IME", preset)
			}
		})
	}
}
