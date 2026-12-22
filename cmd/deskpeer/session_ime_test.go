package main

import (
	"image"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func newTestIMESession(t *testing.T, deferText bool) (*controllerSession, *time.Time, *[]input.Event) {
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	dc, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	var sent []input.Event
	cs := &controllerSession{
		bitmap:        ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 100, 100))),
		permissions:   protocol.AllPermissions(),
		channels:      session.Channels{Input: dc},
		inputReady:    true,
		deferTextKeys: &deferText,
		nowFn:         func() time.Time { return now },
		inputSender: func(ev input.Event) {
			sent = append(sent, ev)
		},
	}
	cs.localIME.Store(true)
	return cs, &now, &sent
}

func TestSessionIMEDarwinInlinePinyinNoLeakedLetters(t *testing.T) {
	cs, now, sent := newTestIMESession(t, true)

	// macOS AppKit sends KeyPressed before interpretKeyEvents:/setMarkedText:
	// when markedText is currently empty (the first syllable letter 'n').
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyN, Code: ui.CodeKeyN})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "n"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyN, Code: ui.CodeKeyN})

	for _, ev := range []ui.InputEvent{
		{Kind: ui.InputKeyDown, Key: ui.KeyI, Code: ui.CodeKeyI},
		{Kind: ui.InputKeyUp, Key: ui.KeyI, Code: ui.CodeKeyI},
		{Kind: ui.InputKeyDown, Key: ui.KeyH, Code: ui.CodeKeyH},
		{Kind: ui.InputKeyUp, Key: ui.KeyH, Code: ui.CodeKeyH},
		{Kind: ui.InputKeyDown, Key: ui.KeyA, Code: ui.CodeKeyA},
		{Kind: ui.InputKeyUp, Key: ui.KeyA, Code: ui.CodeKeyA},
		{Kind: ui.InputKeyDown, Key: ui.KeyO, Code: ui.CodeKeyO},
		{Kind: ui.InputKeyUp, Key: ui.KeyO, Code: ui.CodeKeyO},
	} {
		cs.handleInput(nil, ev)
	}
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "nihao"})

	*now = now.Add(20 * time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeySpace, Code: ui.CodeSpace})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: ""})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "你好"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeySpace, Code: ui.CodeSpace})

	want := []input.Event{{Type: "text", Text: "你好"}}
	if !reflect.DeepEqual(*sent, want) {
		t.Fatalf("sent events = %#v, want %#v", *sent, want)
	}
}

func TestSessionIMEDarwinConsecutiveSyllablesNoTrailingH(t *testing.T) {
	cs, now, sent := newTestIMESession(t, true)

	// Type "ni" -> "你"
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyN, Code: ui.CodeKeyN})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "n"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyN, Code: ui.CodeKeyN})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "ni"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeySpace, Code: ui.CodeSpace})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: ""})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "你"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeySpace, Code: ui.CodeSpace})

	// Immediately type "hao" -> "好" 30ms later; 'h' arrives while imeComposing == false.
	*now = now.Add(30 * time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyH, Code: ui.CodeKeyH})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "h"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyH, Code: ui.CodeKeyH})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "hao"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeySpace, Code: ui.CodeSpace})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: ""})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "好"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeySpace, Code: ui.CodeSpace})

	want := []input.Event{
		{Type: "text", Text: "你"},
		{Type: "text", Text: "好"},
	}
	if !reflect.DeepEqual(*sent, want) {
		t.Fatalf("sent events = %#v, want %#v", *sent, want)
	}
}

func TestSessionIMEDarwinFloatingWindowThirdPartyIME(t *testing.T) {
	cs, now, sent := newTestIMESession(t, true)

	// Third-party floating-window Pinyin IME (Sogou/WeChat/Doubao) may swallow keys
	// into its own candidate window without calling setMarkedText:/InputCompose.
	keys := []struct {
		key  ui.Key
		code ui.KeyCode
	}{
		{ui.KeyN, ui.CodeKeyN},
		{ui.KeyI, ui.CodeKeyI},
		{ui.KeyH, ui.CodeKeyH},
		{ui.KeyA, ui.CodeKeyA},
		{ui.KeyO, ui.CodeKeyO},
	}
	for _, k := range keys {
		*now = now.Add(15 * time.Millisecond)
		cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: k.key, Code: k.code})
		cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: k.key, Code: k.code})
	}
	*now = now.Add(15 * time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeySpace, Code: ui.CodeSpace})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "你好"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeySpace, Code: ui.CodeSpace})

	// ASCII word committed from floating candidate popup must emit text, not keystrokes.
	*now = now.Add(20 * time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyO, Code: ui.CodeKeyO})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyO, Code: ui.CodeKeyO})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyK, Code: ui.CodeKeyK})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyK, Code: ui.CodeKeyK})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeySpace, Code: ui.CodeSpace})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "ok"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeySpace, Code: ui.CodeSpace})

	// Candidate selection '1' committing English candidate "a".
	*now = now.Add(20 * time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.Key1, Code: ui.CodeDigit1})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "a"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.Key1, Code: ui.CodeDigit1})

	// Chinese comma '，' on KeyComma must not leak ASCII comma.
	*now = now.Add(20 * time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyComma, Code: ui.CodeComma})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "，"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyComma, Code: ui.CodeComma})

	want := []input.Event{
		{Type: "text", Text: "你好"},
		{Type: "text", Text: "ok"},
		{Type: "text", Text: "a"},
		{Type: "text", Text: "，"},
	}
	if !reflect.DeepEqual(*sent, want) {
		t.Fatalf("sent events = %#v, want %#v", *sent, want)
	}
}

func TestSessionIMEDarwinEnglishTypingSpaceAndRepeatPreserved(t *testing.T) {
	cs, now, sent := newTestIMESession(t, true)

	// English letter
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyH, Code: ui.CodeKeyH})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "h"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyH, Code: ui.CodeKeyH})

	// Spacebar (playback / shortcut / typing)
	*now = now.Add(20 * time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeySpace, Code: ui.CodeSpace})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: " "})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeySpace, Code: ui.CodeSpace})

	// Shifted symbol '@' on Key2
	*now = now.Add(20 * time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.Key2, Code: ui.CodeDigit2, Mods: ui.Shift})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "@"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.Key2, Code: ui.CodeDigit2, Mods: ui.Shift})

	// Key repeat
	*now = now.Add(20 * time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyW, Code: ui.CodeKeyW, Repeat: true})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "w"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyW, Code: ui.CodeKeyW})

	want := []input.Event{
		{Type: "key", Action: "down", Code: uint32(ui.CodeKeyH)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeKeyH)},
		{Type: "key", Action: "down", Code: uint32(ui.CodeSpace)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeSpace)},
		{Type: "key", Action: "down", Code: uint32(ui.CodeDigit2)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeDigit2)},
		{Type: "key", Action: "down", Code: uint32(ui.CodeKeyW)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeKeyW)},
	}
	if !reflect.DeepEqual(*sent, want) {
		t.Fatalf("sent events = %#v, want %#v", *sent, want)
	}
}

func TestSessionIMEDarwinShortcutsAndStalePendingReset(t *testing.T) {
	cs, now, sent := newTestIMESession(t, true)

	// Command-modified key must not be deferred and clears any pending key.
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyN, Code: ui.CodeKeyN})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyC, Code: ui.CodeKeyC, Mods: ui.Ctrl})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyC, Code: ui.CodeKeyC, Mods: ui.Ctrl})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyF, Code: ui.CodeKeyF, Mods: ui.Alt})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyF, Code: ui.CodeKeyF, Mods: ui.Alt})

	// Stale pending key (> 120ms) must not be promoted into a physical KeyDown.
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyA, Code: ui.CodeKeyA})
	*now = now.Add(pendingTextKeyMaxAge + time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "a"})

	// Pending key is cleared on releaseHeldKeys / releaseAll without emitting KeyUp.
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyB, Code: ui.CodeKeyB})
	cs.releaseHeldKeys()
	cs.releaseAll()
	if cs.pendingTextKey != nil {
		t.Fatal("expected pendingTextKey cleared after releaseAll")
	}

	want := []input.Event{
		{Type: "key", Action: "down", Code: uint32(ui.CodeKeyC)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeKeyC)},
		{Type: "key", Action: "down", Code: uint32(ui.CodeKeyF)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeKeyF)},
		{Type: "text", Text: "a"},
	}
	if !reflect.DeepEqual(*sent, want) {
		t.Fatalf("sent events = %#v, want %#v", *sent, want)
	}
}

func TestSessionIMENonDeferredPostComposeNoDoubleASCII(t *testing.T) {
	cs, now, sent := newTestIMESession(t, false)

	// Commit Chinese text from composition.
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "nihao"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: ""})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "你好"})

	// Within 250ms of composition ending, user switches or types a physical ASCII key 'h'.
	*now = now.Add(50 * time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyH, Code: ui.CodeKeyH})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "h"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyH, Code: ui.CodeKeyH})

	// Composition committing ASCII 'a' with no physical key pressed after composeEnded still sends text:"a".
	*now = now.Add(50 * time.Millisecond)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: "a"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputCompose, Text: ""})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "a"})

	want := []input.Event{
		{Type: "text", Text: "你好"},
		{Type: "key", Action: "down", Code: uint32(ui.CodeKeyH)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeKeyH)},
		{Type: "text", Text: "a"},
	}
	if !reflect.DeepEqual(*sent, want) {
		t.Fatalf("sent events = %#v, want %#v", *sent, want)
	}
}

func TestWindowsToMacCrossOSCmdCtrlShortcutsAndSuperDedup(t *testing.T) {
	// Windows controller (non-deferred text keys) controlling macOS with Auto swap enabled.
	cs, _, sent := newTestIMESession(t, false)
	cs.targetPlatform = "darwin"
	cs.swapCmdCtrl = resolveSwapCmdCtrl(crossOSKeyMapAuto, "windows", "darwin")
	if !cs.swapCmdCtrl {
		t.Fatal("expected swapCmdCtrl = true for windows -> darwin in auto mode")
	}

	// Ctrl+C -> Cmd+C (SuperLeft + C)
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Code: ui.CodeControlLeft, Mods: ui.Ctrl})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyC, Code: ui.CodeKeyC, Mods: ui.Ctrl})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyC, Code: ui.CodeKeyC, Mods: ui.Ctrl})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Code: ui.CodeControlLeft})

	// Win+C -> Control+C (ControlLeft + C), and any stray WM_CHAR("c") from Windows must be dropped.
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Code: ui.CodeSuperLeft, Mods: ui.Super})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyC, Code: ui.CodeKeyC, Mods: ui.Super})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputText, Text: "c"})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyC, Code: ui.CodeKeyC, Mods: ui.Super})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Code: ui.CodeSuperLeft})

	want := []input.Event{
		{Type: "key", Action: "down", Code: uint32(ui.CodeSuperLeft)},
		{Type: "key", Action: "down", Code: uint32(ui.CodeKeyC)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeKeyC)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeSuperLeft)},
		{Type: "key", Action: "down", Code: uint32(ui.CodeControlLeft)},
		{Type: "key", Action: "down", Code: uint32(ui.CodeKeyC)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeKeyC)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeControlLeft)},
	}
	if !reflect.DeepEqual(*sent, want) {
		t.Fatalf("windows->darwin swapped events = %#v, want %#v", *sent, want)
	}

	// Edit command ("copy") targeting darwin always emits super even when swapCmdCtrl is true.
	*sent = nil
	if !cs.handleEditCommand("copy") {
		t.Fatal("handleEditCommand(copy) = false")
	}
	wantEdit := []input.Event{
		{Type: "key", Action: "down", Key: "super"},
		{Type: "key", Action: "down", Code: uint32(ui.CodeKeyC), Key: "c"},
		{Type: "key", Action: "up", Code: uint32(ui.CodeKeyC), Key: "c"},
		{Type: "key", Action: "up", Key: "super"},
	}
	if !reflect.DeepEqual(*sent, wantEdit) {
		t.Fatalf("edit command events = %#v, want %#v", *sent, wantEdit)
	}

	// Mac -> Windows with swapCmdCtrl keeps physical Control as Control (for terminal interrupts).
	cs.targetPlatform = "windows"
	*sent = nil
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Code: ui.CodeSuperLeft, Mods: ui.Super})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Code: ui.CodeSuperLeft})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyDown, Code: ui.CodeControlLeft, Mods: ui.Ctrl})
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Code: ui.CodeControlLeft})
	wantMacToWin := []input.Event{
		{Type: "key", Action: "down", Code: uint32(ui.CodeControlLeft)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeControlLeft)},
		{Type: "key", Action: "down", Code: uint32(ui.CodeControlLeft)},
		{Type: "key", Action: "up", Code: uint32(ui.CodeControlLeft)},
	}
	if !reflect.DeepEqual(*sent, wantMacToWin) {
		t.Fatalf("darwin->windows events = %#v, want %#v", *sent, wantMacToWin)
	}
}
