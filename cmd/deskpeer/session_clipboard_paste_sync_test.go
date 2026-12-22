package main

import (
	"bytes"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func makeDistinctTestPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, c)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func setupClipboardPasteTestSession(t *testing.T, backend *fakeClipboardBackend) (*controllerSession, chan []byte, *[]input.Event, *sync.Mutex, chan struct{}) {
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	inputDC, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}

	cs, clipSent, _, _ := newTestClipboardSession(t, backend)
	cs.bitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720)))
	cs.channels.Input = inputDC
	cs.inputReady = true
	cs.targetPlatform = "windows"
	cs.clipboardSyncEnabled.Store(true)
	cs.sessionWinFocused.Store(true)

	var inMu sync.Mutex
	var sentInputs []input.Event
	pasteVCh := make(chan struct{}, 8)
	cs.inputSender = func(ev input.Event) {
		inMu.Lock()
		sentInputs = append(sentInputs, ev)
		inMu.Unlock()
		if ev.Type == "key" && ev.Action == "down" && (ev.Code == uint32(ui.CodeKeyV) || ev.Key == "v") {
			select {
			case pasteVCh <- struct{}{}:
			default:
			}
		}
	}
	return cs, clipSent, &sentInputs, &inMu, pasteVCh
}

func TestPasteWaitsForFreshScreenshotClipboardSyncBeforeSendingPasteChord(t *testing.T) {
	backend := &fakeClipboardBackend{}
	oldPNG := makeMinimalPNG(t)
	backend.set(clipboard.KindPNG, oldPNG)

	cs, clipSent, sentInputs, inMu, pasteVCh := setupClipboardPasteTestSession(t, backend)
	cs.clipSync.initialApplyWait = 400 * time.Millisecond
	cs.clipSync.ackedApplyWait = 2 * time.Second

	// Sync initial screenshot and acknowledge it from remote host.
	_ = cs.syncLocalClipboardOnce()
	select {
	case <-clipSent:
	case <-time.After(time.Second):
		t.Fatal("initial screenshot did not sync")
	}
	oldSum := clipboardHash(clipboard.KindPNG, oldPNG)
	ok := true
	cs.handleControlClipboardApplied(protocol.ControlMessage{
		Type:          protocol.ControlClipboardApplied,
		ClipboardHash: hex.EncodeToString(oldSum[:]),
		Enabled:       &ok,
	})

	// Controller unfocuses to take a fresh screenshot and copies it locally.
	cs.sessionWinFocused.Store(false)
	freshPNG := makeDistinctTestPNG(t, 4, 3, color.RGBA{R: 220, G: 40, B: 60, A: 255})
	backend.set(clipboard.KindPNG, freshPNG)

	// User clicks back into the remote input box and immediately hits Ctrl+V
	// before clipboardLoop has synced the fresh screenshot.
	readsBeforePaste, _, _ := backend.stats()
	cs.sessionWinFocused.Store(true)
	cs.handleInput(nil, ui.InputEvent{
		Kind: ui.InputKeyDown,
		Key:  ui.KeyV,
		Code: ui.CodeKeyV,
		Mods: ui.Ctrl,
	})

	// Raw Ctrl+V MUST NOT leak before the fresh screenshot is sent & acknowledged.
	inMu.Lock()
	for _, ev := range *sentInputs {
		if ev.Type == "key" && (ev.Code == uint32(ui.CodeKeyV) || ev.Key == "v") {
			inMu.Unlock()
			t.Fatalf("Ctrl+V leaked to remote BEFORE fresh screenshot synced; sentInputs=%#v", *sentInputs)
		}
	}
	inMu.Unlock()

	// Fresh screenshot frame is synced over the clipboard channel.
	select {
	case frame := <-clipSent:
		rawKind, payload, derr := session.DecodeFrame(frame)
		if derr != nil {
			t.Fatalf("DecodeFrame: %v", derr)
		}
		if clipboard.Kind(rawKind) != clipboard.KindPNG || !bytes.Equal(payload, freshPNG) {
			t.Fatalf("synced frame kind=%d len=%d, want fresh PNG len=%d", rawKind, len(payload), len(freshPNG))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fresh screenshot to sync on paste")
	}

	// Paste chord still waits until remote host confirms it wrote the PNG to OS clipboard.
	select {
	case <-pasteVCh:
		t.Fatal("paste chord replayed before remote host acknowledged clipboard write")
	case <-time.After(40 * time.Millisecond):
	}

	// Remote host finishes Write() and sends ControlClipboardApplied -> paste replays immediately!
	freshSum := clipboardHash(clipboard.KindPNG, freshPNG)
	cs.handleControlClipboardApplied(protocol.ControlMessage{
		Type:          protocol.ControlClipboardApplied,
		ClipboardHash: hex.EncodeToString(freshSum[:]),
		Enabled:       &ok,
	})
	select {
	case <-pasteVCh:
	case <-time.After(2 * time.Second):
		t.Fatal("paste chord did not replay after ControlClipboardApplied")
	}
	readsAfterPaste, _, _ := backend.stats()
	if got := readsAfterPaste - readsBeforePaste; got != 1 {
		t.Fatalf("fresh screenshot should be read exactly once off the UI thread, got %d reads", got)
	}

	// Second Ctrl+V of the same screenshot passes straight through with zero barrier wait.
	cs.handleInput(nil, ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyV, Code: ui.CodeKeyV})
	beforeLen := func() int {
		inMu.Lock()
		defer inMu.Unlock()
		return len(*sentInputs)
	}()
	cs.handleInput(nil, ui.InputEvent{
		Kind: ui.InputKeyDown,
		Key:  ui.KeyV,
		Code: ui.CodeKeyV,
		Mods: ui.Ctrl,
	})
	inMu.Lock()
	afterLen := len(*sentInputs)
	inMu.Unlock()
	if afterLen <= beforeLen {
		t.Fatal("already-synced screenshot should pass Ctrl+V straight through without re-intercepting")
	}
}

func TestPasteReplaysAfterBoundedGraceOnLegacyAgentWithoutClipboardAck(t *testing.T) {
	backend := &fakeClipboardBackend{}
	cs, clipSent, _, _, pasteVCh := setupClipboardPasteTestSession(t, backend)
	cs.clipSync.initialApplyWait = 45 * time.Millisecond

	freshPNG := makeDistinctTestPNG(t, 3, 3, color.RGBA{R: 10, G: 200, B: 90, A: 255})
	backend.set(clipboard.KindPNG, freshPNG)

	cs.handleInput(nil, ui.InputEvent{
		Kind: ui.InputKeyDown,
		Key:  ui.KeyV,
		Code: ui.CodeKeyV,
		Mods: ui.Ctrl,
	})

	select {
	case <-clipSent:
	case <-time.After(2 * time.Second):
		t.Fatal("expected clipboard frame sent on paste")
	}
	// Legacy agent sends no ControlClipboardApplied; controller must still replay paste after grace window.
	select {
	case <-pasteVCh:
	case <-time.After(2 * time.Second):
		t.Fatal("paste chord was swallowed on legacy agent without ControlClipboardApplied")
	}
}

func TestEditCommandPasteWaitsForFreshClipboardSync(t *testing.T) {
	backend := &fakeClipboardBackend{}
	cs, clipSent, _, _, pasteVCh := setupClipboardPasteTestSession(t, backend)
	cs.clipSync.initialApplyWait = 40 * time.Millisecond

	backend.set(clipboard.KindText, []byte("fresh text from mac edit menu"))
	if !cs.handleEditCommand("paste") {
		t.Fatal("handleEditCommand(paste) = false")
	}
	select {
	case frame := <-clipSent:
		rawKind, payload, err := session.DecodeFrame(frame)
		if err != nil || clipboard.Kind(rawKind) != clipboard.KindText || string(payload) != "fresh text from mac edit menu" {
			t.Fatalf("unexpected frame: kind=%d payload=%q err=%v", rawKind, string(payload), err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected clipboard sync on Edit->Paste")
	}
	select {
	case <-pasteVCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected paste chord replay after Edit->Paste sync")
	}
}

func TestRemoteCopyToLocalDoesNotLoopOrBlockImmediateRemotePaste(t *testing.T) {
	backend := &fakeClipboardBackend{}
	cs, clipSent, sentInputs, inMu, _ := setupClipboardPasteTestSession(t, backend)

	// Remote host sends copied text to controller; controller writes it locally.
	cs.handleClipboard(session.EncodeFrame(byte(clipboard.KindText), []byte("copied on remote")))
	if cs.needsClipboardSyncBarrierForPaste() {
		t.Fatal("remote->local clipboard write must mark local state synced+applied so immediate paste has zero barrier")
	}

	// Immediate Ctrl+V on remote passes straight through without re-sending clipboard frame.
	cs.handleInput(nil, ui.InputEvent{
		Kind: ui.InputKeyDown,
		Key:  ui.KeyV,
		Code: ui.CodeKeyV,
		Mods: ui.Ctrl,
	})
	inMu.Lock()
	gotInputs := len(*sentInputs)
	inMu.Unlock()
	if gotInputs == 0 {
		t.Fatal("expected immediate Ctrl+V pass-through after remote copy")
	}
	select {
	case f := <-clipSent:
		t.Fatalf("unexpected loopback clipboard send after remote copy: %d bytes", len(f))
	default:
	}
}

type noChangeCounterClipboardBackend struct {
	inner *fakeClipboardBackend
}

func (n *noChangeCounterClipboardBackend) Read() (clipboard.Kind, []byte, error) {
	return n.inner.Read()
}

func (n *noChangeCounterClipboardBackend) Write(kind clipboard.Kind, data []byte) error {
	return n.inner.Write(kind, data)
}

func TestPasteWaitsForInFlightAckOnNoChangeCounterBackend(t *testing.T) {
	inner := &fakeClipboardBackend{}
	backend := &noChangeCounterClipboardBackend{inner: inner}
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	inputDC, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}

	cs, clipSent, _, _ := newTestClipboardSession(t, backend)
	cs.bitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720)))
	cs.channels.Input = inputDC
	cs.inputReady = true
	cs.targetPlatform = "windows"
	cs.sessionWinFocused.Store(true)
	cs.clipSync.initialApplyWait = 400 * time.Millisecond
	cs.clipSync.ackedApplyWait = 2 * time.Second
	cs.clipSync.remoteSupportsAck.Store(true)

	pasteVCh := make(chan struct{}, 4)
	cs.inputSender = func(ev input.Event) {
		if ev.Type == "key" && ev.Action == "down" && (ev.Code == uint32(ui.CodeKeyV) || ev.Key == "v") {
			select {
			case pasteVCh <- struct{}{}:
			default:
			}
		}
	}

	freshPNG := makeDistinctTestPNG(t, 4, 4, color.RGBA{R: 50, G: 110, B: 240, A: 255})
	inner.set(clipboard.KindPNG, freshPNG)

	// Background poll already sent freshPNG, but remote host has NOT acked yet.
	_ = cs.syncLocalClipboardOnce()
	select {
	case <-clipSent:
	case <-time.After(time.Second):
		t.Fatal("expected initial send")
	}

	// User hits Ctrl+V before remote host writes the PNG.
	cs.handleInput(nil, ui.InputEvent{
		Kind: ui.InputKeyDown,
		Key:  ui.KeyV,
		Code: ui.CodeKeyV,
		Mods: ui.Ctrl,
	})
	select {
	case <-pasteVCh:
		t.Fatal("paste replayed before host ack on non-ChangeCounter backend")
	case <-time.After(50 * time.Millisecond):
	}

	freshSum := clipboardHash(clipboard.KindPNG, freshPNG)
	ok := true
	cs.handleControlClipboardApplied(protocol.ControlMessage{
		Type:          protocol.ControlClipboardApplied,
		ClipboardHash: hex.EncodeToString(freshSum[:]),
		Enabled:       &ok,
	})
	select {
	case <-pasteVCh:
	case <-time.After(2 * time.Second):
		t.Fatal("paste did not replay after host ack on non-ChangeCounter backend")
	}
}
