package main

import (
	"encoding/json"
	"image"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func newLoopbackPointerChannels(t *testing.T) (sender *webrtc.DataChannel, receiver <-chan input.Event, cleanup func()) {
	t.Helper()
	pc1, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection pc1: %v", err)
	}
	pc2, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		pc1.Close()
		t.Fatalf("NewPeerConnection pc2: %v", err)
	}

	ordered := true
	dc1, err := pc1.CreateDataChannel(protocol.DataChannelPointer, &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("CreateDataChannel: %v", err)
	}

	openCh := make(chan struct{})
	var openOnce sync.Once
	dc1.OnOpen(func() {
		openOnce.Do(func() { close(openCh) })
	})

	events := make(chan input.Event, 64)
	pc2.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			var ev input.Event
			if err := json.Unmarshal(msg.Data, &ev); err == nil {
				select {
				case events <- ev:
				default:
				}
			}
		})
	})

	offer, err := pc1.CreateOffer(nil)
	if err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("CreateOffer: %v", err)
	}
	if err := pc1.SetLocalDescription(offer); err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("pc1 SetLocalDescription: %v", err)
	}
	<-webrtc.GatheringCompletePromise(pc1)

	if err := pc2.SetRemoteDescription(*pc1.LocalDescription()); err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("pc2 SetRemoteDescription: %v", err)
	}
	answer, err := pc2.CreateAnswer(nil)
	if err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("CreateAnswer: %v", err)
	}
	if err := pc2.SetLocalDescription(answer); err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("pc2 SetLocalDescription: %v", err)
	}
	<-webrtc.GatheringCompletePromise(pc2)

	if err := pc1.SetRemoteDescription(*pc2.LocalDescription()); err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("pc1 SetRemoteDescription: %v", err)
	}

	select {
	case <-openCh:
	case <-time.After(5 * time.Second):
		pc1.Close()
		pc2.Close()
		t.Fatal("loopback DataChannel did not open")
	}

	return dc1, events, func() {
		_ = dc1.Close()
		_ = pc1.Close()
		_ = pc2.Close()
	}
}

func TestPointerSendLoopCoalescesAndOrdersMonotonicSeq(t *testing.T) {
	dc, events, cleanup := newLoopbackPointerChannels(t)
	defer cleanup()

	done := make(chan struct{})
	defer close(done)

	cs := &controllerSession{
		permissions:  protocol.AllPermissions(),
		channels:     session.Channels{Pointer: dc, Input: dc},
		inputReady:   true,
		pointerReady: true,
		done:         done,
	}

	// Rapid burst of moves should send immediately and coalesce intermediate moves
	// while keeping strictly monotonic sequence numbers.
	for i := 1; i <= 20; i++ {
		cs.queuePointerMove(float64(i)/20.0, float64(i)/40.0)
	}

	var received []input.Event
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-events:
			received = append(received, ev)
			if ev.X == 1.0 && ev.Y == 0.5 {
				goto verify
			}
		case <-deadline:
			t.Fatalf("timed out waiting for final coalesced move; received=%d last=%+v", len(received), received)
		}
	}

verify:
	if len(received) == 0 {
		t.Fatal("expected at least one pointer event")
	}
	if len(received) >= 20 {
		t.Fatalf("expected burst coalescing (<20 events), got %d", len(received))
	}
	last := received[len(received)-1]
	if last.X != 1.0 || last.Y != 0.5 {
		t.Fatalf("final event = %+v, want (1.0, 0.5)", last)
	}
	var prevSeq uint64
	for i, ev := range received {
		if ev.Seq <= prevSeq {
			t.Fatalf("received[%d].Seq = %d <= prevSeq %d", i, ev.Seq, prevSeq)
		}
		prevSeq = ev.Seq
	}
}

func TestSyncedNativeCursorShapeAndFallbackMode(t *testing.T) {
	setupSettingsTestLocale(t, "en")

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
		monitors:          []protocol.MonitorInfo{{ID: 0, Name: "Display 1", Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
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

	var viewCtx *ui.Context
	tt := ui.NewTester(func(c *ui.Context) {
		viewCtx = c
		a.sessionView(c)
	}, 1280, 800)

	// Default (Local cursor OFF): sends HideRemoteCursor=false and hides local cursor
	// even if a stale ControlVideoStatus reports HideRemoteCursor=true (prevents
	// permanent double cursors when Windows DWM bakes a software cursor into DXGI).
	if cfg, ok := cs.currentVideoSettings(); !ok || cfg.HideRemoteCursor {
		t.Fatalf("Local cursor OFF currentVideoSettings().HideRemoteCursor = %v (ok=%v), want false", cfg.HideRemoteCursor, ok)
	}
	statusFallback, err := json.Marshal(protocol.ControlMessage{
		Type:  protocol.ControlVideoStatus,
		Video: &protocol.VideoSettings{FPS: 60, Width: 1920, Height: 1080, HideRemoteCursor: false},
	})
	if err != nil {
		t.Fatal(err)
	}
	cs.handleControl(statusFallback)
	tt.Frame()
	tt.Move(640, 450)
	if got := tt.Cursor(); got != ui.CursorNone {
		t.Fatalf("Local cursor OFF + HideRemoteCursor=false cursor = %v, want ui.CursorNone", got)
	}

	statusHidden, err := json.Marshal(protocol.ControlMessage{
		Type:  protocol.ControlVideoStatus,
		Video: &protocol.VideoSettings{FPS: 60, Width: 1920, Height: 1080, HideRemoteCursor: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	cs.handleControl(statusHidden)
	tt.Frame()
	tt.Move(641, 450)
	if got := tt.Cursor(); got != ui.CursorNone {
		t.Fatalf("Local cursor OFF + stale HideRemoteCursor=true cursor = %v, want ui.CursorNone", got)
	}

	// Local cursor ON: sends HideRemoteCursor=true and renders native synced cursor
	// shapes when the Windows host confirms HideRemoteCursor=true.
	cs.toggleLocalCursor()
	if cfg, ok := cs.currentVideoSettings(); !ok || !cfg.HideRemoteCursor {
		t.Fatalf("Local cursor ON currentVideoSettings().HideRemoteCursor = %v (ok=%v), want true", cfg.HideRemoteCursor, ok)
	}
	tt.Frame()
	tt.Move(642, 450)
	if got := tt.Cursor(); got != ui.CursorDefault {
		t.Fatalf("Local cursor ON + HideRemoteCursor=true default cursor = %v, want ui.CursorDefault", got)
	}

	for token, want := range map[string]ui.Cursor{
		input.CursorText:       ui.CursorText,
		input.CursorPointer:    ui.CursorPointer,
		input.CursorResizeNWSE: ui.CursorResizeNWSE,
		input.CursorNone:       ui.CursorNone,
	} {
		msg, err := json.Marshal(protocol.ControlMessage{Type: protocol.ControlCursor, Cursor: token})
		if err != nil {
			t.Fatal(err)
		}
		cs.handleControl(msg)
		tt.Frame()
		tt.Move(643, 450)
		if got := tt.Cursor(); got != want {
			t.Fatalf("ControlCursor(%q) rendered %v, want %v", token, got, want)
		}
	}

	// Non-Windows / legacy host (HideRemoteCursor=false) with Local cursor ON:
	// shows visible local pointer instead of hiding it.
	cs.handleControl(statusFallback)
	tt.Frame()
	tt.Move(644, 450)
	if got := tt.Cursor(); got == ui.CursorNone {
		t.Fatalf("Local cursor ON + HideRemoteCursor=false cursor = %v, want visible local pointer", got)
	}

	// N4 bridge exposes LocalCursor state and ToggleLocalCursor action symmetrically.
	acts := a.buildN4SessionActions(cs)
	if !a.buildN4SessionState(viewCtx, cs, sessionStageStatus{}).LocalCursor {
		t.Fatal("N4 SessionState.LocalCursor = false, want true")
	}
	acts.ToggleLocalCursor(false)
	if cs.showLocalCursor.Load() {
		t.Fatal("N4 ToggleLocalCursor(false) did not turn off showLocalCursor")
	}
	if a.buildN4SessionState(viewCtx, cs, sessionStageStatus{}).LocalCursor {
		t.Fatal("N4 SessionState.LocalCursor = true after ToggleLocalCursor(false), want false")
	}
}

func TestToggleLocalCursorAndControlCursorAreRaceFree(t *testing.T) {
	cs := &controllerSession{
		remoteCursorHidden: true,
	}
	cs.remoteCursorHiddenAtomic.Store(true)
	cs.remoteCursorBound.Store(true)
	cs.videoPresent.invalidateFn = func() {
		cs.videoPresent.redrawQueued.Store(false)
	}

	shapes := []string{input.CursorPointer, input.CursorText, input.CursorDefault}
	msgs := make([][]byte, len(shapes))
	for i, s := range shapes {
		raw, err := json.Marshal(protocol.ControlMessage{Type: protocol.ControlCursor, Cursor: s})
		if err != nil {
			t.Fatal(err)
		}
		msgs[i] = raw
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 400; i++ {
			cs.toggleLocalCursor()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 400; i++ {
			cs.handleControl(msgs[i%len(msgs)])
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 400; i++ {
			_ = cs.localCursorEnabled()
			_, _ = cs.currentVideoSettings()
			_, _ = cs.activePointerCursor()
		}
	}()
	wg.Wait()
}

func TestPointerMoveCadenceAdaptiveAndFallback(t *testing.T) {
	if got := pointerMoveCadence(true, 60); got != 4*time.Millisecond {
		t.Fatalf("pointer 60fps cadence = %s, want 4ms", got)
	}
	if got := pointerMoveCadence(true, 90); got != 2*time.Millisecond {
		t.Fatalf("pointer 90fps cadence = %s, want 2ms", got)
	}
	if got := pointerMoveCadence(true, 120); got != 2*time.Millisecond {
		t.Fatalf("pointer 120fps cadence = %s, want 2ms", got)
	}
	if got := pointerMoveCadence(false, 60); got != 12*time.Millisecond {
		t.Fatalf("reliable Input fallback 60fps cadence = %s, want 12ms", got)
	}
	if got := pointerMoveCadence(false, 120); got != 12*time.Millisecond {
		t.Fatalf("reliable Input fallback 120fps cadence = %s, want 12ms", got)
	}
}

func TestPointerMoveDeduplicatesSameRemotePixel(t *testing.T) {
	if !sameRemotePointerPixel(0.5000, 0.5000, 0.5001, 0.5001, 1920, 1080) {
		t.Fatal("expected sub-pixel jitter within same 1080p pixel to deduplicate")
	}
	if sameRemotePointerPixel(0.5000, 0.5000, 0.5020, 0.5000, 1920, 1080) {
		t.Fatal("expected multi-pixel move not to deduplicate")
	}

	done := make(chan struct{})
	defer close(done)
	var mu sync.Mutex
	var sent []input.Event
	cs := &controllerSession{
		permissions: protocol.AllPermissions(),
		done:        done,
		inputSender: func(ev input.Event) {
			mu.Lock()
			sent = append(sent, ev)
			mu.Unlock()
		},
	}
	cs.remoteVideoWidth.Store(1920)
	cs.remoteVideoHeight.Store(1080)

	cs.queuePointerMove(0.5000, 0.5000)
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(sent)
		mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Sub-pixel jitter on same remote pixel (960, 540) must NOT emit another move.
	cs.queuePointerMove(0.50005, 0.50005)
	time.Sleep(25 * time.Millisecond)
	mu.Lock()
	afterDup := len(sent)
	mu.Unlock()
	if afterDup != 1 {
		t.Fatalf("sub-pixel duplicate sent %d events, want 1", afterDup)
	}

	// Genuine move to a distinct pixel must emit.
	cs.queuePointerMove(0.5100, 0.5000)
	deadline = time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(sent)
		mu.Unlock()
		if n >= 2 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("expected distinct pixel move to emit")
}

func TestPointerHotPathIsLockFreeOfSessionMutex(t *testing.T) {
	dc, _, cleanup := newLoopbackPointerChannels(t)
	defer cleanup()

	done := make(chan struct{})
	defer close(done)
	cs := &controllerSession{
		permissions: protocol.AllPermissions(),
		channels:    session.Channels{Pointer: dc, Input: dc},
		done:        done,
	}
	cs.bindAtomicInputChannels()
	cs.setInputReady(true)
	cs.setPointerReady(true)
	cs.firstFrameReady.Store(true)
	cs.showLocalCursor.Store(true)
	cs.remoteCursorHiddenAtomic.Store(true)
	cs.remoteCursorUIAtomic.Store(int32(ui.CursorPointer))
	cs.remoteCursorBound.Store(true)

	// Hold cs.mu across all hot-path operations; any cs.mu.Lock() would deadlock.
	cs.mu.Lock()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if !cs.inputChannelOpen() {
			t.Error("inputChannelOpen() = false")
		}
		ch, usePtr := cs.pointerMoveChannel()
		if ch != dc || !usePtr {
			t.Errorf("pointerMoveChannel = (%v, %v), want (dc, true)", ch, usePtr)
		}
		cur, ok := cs.activePointerCursor()
		if !ok || cur != ui.CursorPointer {
			t.Errorf("activePointerCursor = (%v, %v), want (CursorPointer, true)", cur, ok)
		}
		cs.queuePointerMove(0.25, 0.75)
	}()
	select {
	case <-finished:
		cs.mu.Unlock()
	case <-time.After(time.Second):
		cs.mu.Unlock()
		t.Fatal("pointer hot path deadlocked on cs.mu")
	}
}

func TestOrderedAsyncInputPreservesFIFOOffUIThread(t *testing.T) {
	dc, events, cleanup := newLoopbackPointerChannels(t)
	defer cleanup()

	done := make(chan struct{})
	defer close(done)
	cs := &controllerSession{
		permissions: protocol.AllPermissions(),
		channels:    session.Channels{Pointer: dc, Input: dc},
		done:        done,
	}
	cs.showLocalCursor.Store(true)
	cs.bindAtomicInputChannels()
	cs.setInputReady(true)

	want := []input.Event{
		{Type: "mouse", Action: "down", X: 0.4, Y: 0.5, Button: "left"},
		{Type: "key", Action: "down", Key: "a"},
		{Type: "key", Action: "up", Key: "a"},
		{Type: "mouse", Action: "up", X: 0.4, Y: 0.5, Button: "left"},
	}
	for _, ev := range want {
		cs.sendInput(ev)
	}
	for i, w := range want {
		select {
		case got := <-events:
			if got.Type != w.Type || got.Action != w.Action || got.Key != w.Key || got.Button != w.Button {
				t.Fatalf("event[%d] = %+v, want %+v", i, got, w)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for ordered input event %d", i)
		}
	}
}

func TestControlCursorSuppressesNoOpRedraws(t *testing.T) {
	redraws := 0
	cs := &controllerSession{
		remoteCursorHidden: true,
	}
	cs.remoteCursorHiddenAtomic.Store(true)
	cs.remoteCursorBound.Store(true)
	cs.videoPresent.invalidateFn = func() {
		redraws++
		// Simulate UI consuming the invalidation so subsequent real changes can trigger again.
		cs.videoPresent.redrawQueued.Store(false)
	}

	sendCursor := func(shape string) {
		raw, _ := json.Marshal(protocol.ControlMessage{Type: protocol.ControlCursor, Cursor: shape})
		cs.handleControl(raw)
	}
	// With Local cursor OFF, remote shape updates must NOT trigger UI redraws.
	sendCursor(input.CursorPointer)
	if redraws != 0 {
		t.Fatalf("Local cursor OFF cursor shape caused %d redraws, want 0", redraws)
	}
	sendCursor("default")
	cs.showLocalCursor.Store(true)
	// "" and "default" both map to ui.CursorDefault: must NOT trigger a redraw.
	sendCursor("default")
	if redraws != 0 {
		t.Fatalf("no-op default cursor caused %d redraws, want 0", redraws)
	}
	// Changing to text triggers 1 redraw; duplicate text triggers 0 more.
	sendCursor(input.CursorText)
	sendCursor(input.CursorText)
	if redraws != 1 {
		t.Fatalf("text cursor redraws = %d, want 1", redraws)
	}
}

func TestOrderedInputQueueNeverDropsReleaseEventsUnderSaturation(t *testing.T) {
	// Case 1: 260 wheel events + down + release events -> wheels coalesce/evict,
	// release events (key/up, mouse/up) are NEVER dropped and stay in FIFO order.
	var q orderedInputQueue
	for i := 0; i < 260; i++ {
		q.push(input.Event{Type: "mouse", Action: "wheel", Delta: 10})
	}
	if !q.push(input.Event{Type: "key", Action: "down", Key: "shift"}) {
		t.Fatal("expected key/down to evict stateless wheel when queue is full of wheels")
	}
	if !q.push(input.Event{Type: "key", Action: "up", Key: "shift"}) {
		t.Fatal("expected key/up to be accepted under wheel saturation")
	}
	if !q.push(input.Event{Type: "mouse", Action: "up", Button: "left"}) {
		t.Fatal("expected mouse/up to be accepted under wheel saturation")
	}
	var gotReleases []string
	for {
		ev, ok := q.pop()
		if !ok {
			break
		}
		if ev.Action == "up" {
			gotReleases = append(gotReleases, ev.Type+"/"+ev.Key+ev.Button)
		}
	}
	if len(gotReleases) != 2 || gotReleases[0] != "key/shift" || gotReleases[1] != "mouse/left" {
		t.Fatalf("releases after wheel saturation = %v, want [key/shift mouse/left]", gotReleases)
	}

	// Case 2: Saturate beyond softCap (256) with non-wheel key/down events, then
	// push key/up + mouse/up; both releases MUST be preserved above softCap up to hardCap.
	for i := 0; i < orderedInputQueueSoftCap+40; i++ {
		q.push(input.Event{Type: "key", Action: "down", Key: "a"})
	}
	if !q.push(input.Event{Type: "key", Action: "up", Key: "a"}) {
		t.Fatal("key/up dropped when queue exceeded softCap")
	}
	if !q.push(input.Event{Type: "mouse", Action: "up", Button: "right"}) {
		t.Fatal("mouse/up dropped when queue exceeded softCap")
	}
	gotReleases = nil
	for {
		ev, ok := q.pop()
		if !ok {
			break
		}
		if ev.Action == "up" {
			gotReleases = append(gotReleases, ev.Type+"/"+ev.Key+ev.Button)
		}
	}
	if len(gotReleases) != 2 || gotReleases[0] != "key/a" || gotReleases[1] != "mouse/right" {
		t.Fatalf("releases after non-wheel saturation = %v, want [key/a mouse/right]", gotReleases)
	}
}

func newLoopbackInputAndPointerChannels(t *testing.T) (inputDC, pointerDC *webrtc.DataChannel, inputEvents, pointerEvents <-chan input.Event, cleanup func()) {
	t.Helper()
	pc1, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection pc1: %v", err)
	}
	pc2, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		pc1.Close()
		t.Fatalf("NewPeerConnection pc2: %v", err)
	}

	orderedTrue := true
	orderedFalse := false
	maxRetransmits := uint16(0)
	inDC, err := pc1.CreateDataChannel(protocol.DataChannelInput, &webrtc.DataChannelInit{Ordered: &orderedTrue})
	if err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("CreateDataChannel(input): %v", err)
	}
	ptrDC, err := pc1.CreateDataChannel(protocol.DataChannelPointer, &webrtc.DataChannelInit{
		Ordered:        &orderedFalse,
		MaxRetransmits: &maxRetransmits,
	})
	if err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("CreateDataChannel(pointer): %v", err)
	}

	inOpen := make(chan struct{})
	ptrOpen := make(chan struct{})
	var inOnce, ptrOnce sync.Once
	inDC.OnOpen(func() { inOnce.Do(func() { close(inOpen) }) })
	ptrDC.OnOpen(func() { ptrOnce.Do(func() { close(ptrOpen) }) })

	inEvs := make(chan input.Event, 128)
	ptrEvs := make(chan input.Event, 128)
	pc2.OnDataChannel(func(dc *webrtc.DataChannel) {
		target := inEvs
		if dc.Label() == protocol.DataChannelPointer {
			target = ptrEvs
		}
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			var ev input.Event
			if err := json.Unmarshal(msg.Data, &ev); err == nil {
				select {
				case target <- ev:
				default:
				}
			}
		})
	})

	offer, err := pc1.CreateOffer(nil)
	if err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("CreateOffer: %v", err)
	}
	if err := pc1.SetLocalDescription(offer); err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("pc1 SetLocalDescription: %v", err)
	}
	<-webrtc.GatheringCompletePromise(pc1)

	if err := pc2.SetRemoteDescription(*pc1.LocalDescription()); err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("pc2 SetRemoteDescription: %v", err)
	}
	answer, err := pc2.CreateAnswer(nil)
	if err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("CreateAnswer: %v", err)
	}
	if err := pc2.SetLocalDescription(answer); err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("pc2 SetLocalDescription: %v", err)
	}
	<-webrtc.GatheringCompletePromise(pc2)

	if err := pc1.SetRemoteDescription(*pc2.LocalDescription()); err != nil {
		pc1.Close()
		pc2.Close()
		t.Fatalf("pc1 SetRemoteDescription: %v", err)
	}

	for _, ch := range []struct {
		name string
		c    <-chan struct{}
	}{{"input", inOpen}, {"pointer", ptrOpen}} {
		select {
		case <-ch.c:
		case <-time.After(5 * time.Second):
			pc1.Close()
			pc2.Close()
			t.Fatalf("loopback %s DataChannel did not open", ch.name)
		}
	}

	return inDC, ptrDC, inEvs, ptrEvs, func() {
		_ = inDC.Close()
		_ = ptrDC.Close()
		_ = pc1.Close()
		_ = pc2.Close()
	}
}

func TestOrderedInputQueueCoalescesConsecutiveDragMoves(t *testing.T) {
	var q orderedInputQueue
	q.push(input.Event{Type: "mouse", Action: "down", X: 0.2, Y: 0.5, Button: "left", Seq: 1})
	q.push(input.Event{Type: "mouse", Action: "move", X: 0.3, Y: 0.5, Seq: 2})
	q.push(input.Event{Type: "mouse", Action: "move", X: 0.5, Y: 0.5, Seq: 3})
	q.push(input.Event{Type: "mouse", Action: "move", X: 0.8, Y: 0.5, Seq: 4})
	q.push(input.Event{Type: "mouse", Action: "up", X: 0.8, Y: 0.5, Button: "left", Seq: 5})

	var got []input.Event
	for {
		ev, ok := q.pop()
		if !ok {
			break
		}
		got = append(got, ev)
	}
	if len(got) != 3 {
		t.Fatalf("coalesced queue len = %d (%+v), want 3 [down, move(0.8), up]", len(got), got)
	}
	if got[0].Action != "down" || got[1].Action != "move" || got[1].X != 0.8 || got[1].Seq != 4 || got[2].Action != "up" {
		t.Fatalf("coalesced events = %+v, want [down, move(x=0.8,seq=4), up]", got)
	}
}

func TestDragMovesStayStrictlyOrderedOnInputChannelAndHoverUsesPointerChannel(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	inDC, ptrDC, inEvents, ptrEvents, cleanup := newLoopbackInputAndPointerChannels(t)
	defer cleanup()

	done := make(chan struct{})
	defer close(done)

	cs := &controllerSession{
		bitmap:                 ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
		monitors:               []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
		videoCodecChoices:      []protocol.VideoCodec{protocol.VideoCodecAuto, protocol.VideoCodecVP9},
		permissions:            protocol.AllPermissions(),
		channels:               session.Channels{Input: inDC, Pointer: ptrDC},
		done:                   done,
		heldButtons:            make(map[string]bool),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	cs.bindAtomicInputChannels()
	cs.setInputReady(true)
	cs.setPointerReady(true)
	cs.firstFrameReady.Store(true)
	cs.remoteVideoWidth.Store(1920)
	cs.remoteVideoHeight.Store(1080)
	cs.applyMonitorDefaults(cs.monitors[0])
	a := &app{session: cs}
	a.user.ID = ""
	cs.app = a

	var viewCtx *ui.Context
	tt := ui.NewTester(func(c *ui.Context) {
		viewCtx = c
		a.sessionView(c)
	}, 1280, 800)
	tt.Frame()
	bounds := cs.screen.Bounds(viewCtx)
	if bounds.W <= 0 || bounds.H <= 0 {
		t.Fatalf("invalid screen bounds: %+v", bounds)
	}

	// 1. Hover move (no button held) must stay on the unordered Pointer channel.
	cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputPointerMove, X: bounds.W * 0.25, Y: bounds.H * 0.5})
	select {
	case ev := <-ptrEvents:
		if ev.Type != "mouse" || ev.Action != "move" {
			t.Fatalf("pointer channel got %+v, want hover mouse/move", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for hover mouse/move on unordered Pointer channel")
	}
	select {
	case ev := <-inEvents:
		t.Fatalf("hover move unexpectedly sent on ordered Input channel: %+v", ev)
	case <-time.After(30 * time.Millisecond):
	}

	// 2. Drag sequence (down -> 25 rapid moves -> up) must travel exclusively on ordered Input channel,
	// with intermediate moves throttled/coalesced and the final drag endpoint + release preserved in order.
	if !cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputPointerDown, X: bounds.W * 0.2, Y: bounds.H * 0.5, Button: 0}) {
		t.Fatal("InputPointerDown returned false")
	}
	for i := 1; i <= 25; i++ {
		frac := 0.2 + 0.6*float64(i)/25.0
		cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputPointerMove, X: bounds.W * float32(frac), Y: bounds.H * 0.5})
	}
	if !cs.handleInput(viewCtx, ui.InputEvent{Kind: ui.InputPointerUp, X: bounds.W * 0.8, Y: bounds.H * 0.5, Button: 0}) {
		t.Fatal("InputPointerUp returned false")
	}

	var dragSeq []input.Event
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-inEvents:
			dragSeq = append(dragSeq, ev)
			if ev.Action == "up" {
				goto verifyDrag
			}
		case <-deadline:
			t.Fatalf("timed out waiting for ordered drag up; received=%+v", dragSeq)
		}
	}

verifyDrag:
	if len(dragSeq) < 3 {
		t.Fatalf("expected at least [down, move..., up] on ordered Input channel, got %+v", dragSeq)
	}
	if len(dragSeq) >= 27 {
		t.Fatalf("expected rapid drag burst to coalesce (<27 events), got %d", len(dragSeq))
	}
	if dragSeq[0].Action != "down" || dragSeq[len(dragSeq)-1].Action != "up" {
		t.Fatalf("drag sequence boundaries invalid: first=%+v last=%+v", dragSeq[0], dragSeq[len(dragSeq)-1])
	}
	var prevSeq uint64
	for i, ev := range dragSeq {
		if ev.Type != "mouse" {
			t.Fatalf("dragSeq[%d] type=%q, want mouse", i, ev.Type)
		}
		if i > 0 && i < len(dragSeq)-1 && ev.Action != "move" {
			t.Fatalf("dragSeq[%d] action=%q, want move", i, ev.Action)
		}
		if ev.Seq <= prevSeq {
			t.Fatalf("dragSeq[%d].Seq=%d <= prev %d", i, ev.Seq, prevSeq)
		}
		prevSeq = ev.Seq
	}
	finalMove := dragSeq[len(dragSeq)-2]
	if finalMove.Action != "move" || finalMove.X < 0.78 {
		t.Fatalf("final drag move before release = %+v, want X >= 0.78 (final drag endpoint preserved)", finalMove)
	}
	if dragSeq[len(dragSeq)-1].X < 0.78 {
		t.Fatalf("release event = %+v, want X >= 0.78", dragSeq[len(dragSeq)-1])
	}
	// Confirm zero drag moves leaked onto unordered Pointer channel.
	select {
	case ev := <-ptrEvents:
		t.Fatalf("drag move unexpectedly leaked onto unordered Pointer channel: %+v", ev)
	case <-time.After(40 * time.Millisecond):
	}
}

func TestNewDesktopSessionDefaultsLocalCursorOnAndPersistsToggle(t *testing.T) {
	prefsFile := t.TempDir() + "/ui-prefs.json"
	t.Setenv("DESKPEER_UI_PREFS_PATH", prefsFile)

	// Simulate an existing v0.1.54 user's ui-prefs.json without show_local_cursor:
	// loading prefs and starting a new desktop session MUST default to
	// showLocalCursor=true (0ms synced local hardware cursor, HideRemoteCursor=true).
	loaded := loadLocalPrefsFromPath(prefsFile)
	rawStartSrc, err := json.Marshal(loaded)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{localPrefs: loaded}
	cs := &controllerSession{
		app:               a,
		monitors:          []protocol.MonitorInfo{{ID: 0, Width: 2560, Height: 1440, RefreshRate: 240, Primary: true}},
		selectedMonitor:   0,
		videoCodecChoices: []protocol.VideoCodec{protocol.VideoCodecHEVC},
		permissions:       protocol.AllPermissions(),
	}
	cs.applyMonitorDefaults(cs.monitors[0])

	// Verify session_start.go initializes showLocalCursor from app prefs (default true)
	// rather than leaving it at Go's zero-value false.
	startBytes, rErr := os.ReadFile("session_start.go")
	if rErr != nil {
		t.Fatalf("read session_start.go: %v", rErr)
	}
	if !strings.Contains(string(startBytes), "showLocalCursor.Store(a.effectiveShowLocalCursor())") {
		t.Fatalf("session_start.go leaves controllerSession.showLocalCursor at false zero-value (prefs=%s); must initialize from effectiveShowLocalCursor() so new sessions get 0ms local hardware cursor", string(rawStartSrc))
	}

	readPersistedShowLocal := func() (bool, bool) {
		data, err := os.ReadFile(prefsFile)
		if err != nil {
			return false, false
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			return false, false
		}
		v, ok := m["show_local_cursor"].(bool)
		return v, ok
	}

	defaultOn := loaded.effectiveShowLocalCursor()
	if !defaultOn {
		t.Fatal("missing show_local_cursor in ui-prefs.json must default to true")
	}
	cs.showLocalCursor.Store(defaultOn)
	dc, _, cleanup := newLoopbackPointerChannels(t)
	defer cleanup()
	cs.channels = session.Channels{Pointer: dc, Input: dc}
	cs.bindAtomicInputChannels()
	cs.firstFrameReady.Store(true)
	cs.setInputReady(true)
	cs.remoteCursorHidden = true
	cs.remoteCursorHiddenAtomic.Store(true)
	cs.remoteCursorUIAtomic.Store(int32(ui.CursorDefault))
	cs.remoteCursorBound.Store(true)
	if cfg, ok := cs.currentVideoSettings(); !ok || !cfg.HideRemoteCursor {
		t.Fatalf("default session currentVideoSettings().HideRemoteCursor = %v (ok=%v), want true for 0ms local cursor", cfg.HideRemoteCursor, ok)
	}
	if cur, ok := cs.activePointerCursor(); !ok || cur != ui.CursorDefault {
		t.Fatalf("default session activePointerCursor() = (%v, %v), want (ui.CursorDefault, true)", cur, ok)
	}

	// Toggling Local cursor OFF must persist show_local_cursor=false and switch
	// activePointerCursor() immediately to ui.CursorNone.
	cs.toggleLocalCursor()
	if got, ok := readPersistedShowLocal(); !ok || got {
		t.Fatalf("after toggling Local cursor OFF, persisted show_local_cursor = (%v, %v), want (false, true)", got, ok)
	}
	if loadLocalPrefsFromPath(prefsFile).effectiveShowLocalCursor() {
		t.Fatal("reloaded prefs after toggling Local cursor OFF returned effectiveShowLocalCursor()=true, want false")
	}
	if cur, ok := cs.activePointerCursor(); !ok || cur != ui.CursorNone {
		t.Fatalf("after toggling Local cursor OFF, activePointerCursor() = (%v, %v), want (ui.CursorNone, true)", cur, ok)
	}

	// Toggling Local cursor back ON must persist show_local_cursor=true and restore
	// 0ms local cursor.
	cs.toggleLocalCursor()
	if got, ok := readPersistedShowLocal(); !ok || !got {
		t.Fatalf("after toggling Local cursor ON, persisted show_local_cursor = (%v, %v), want (true, true)", got, ok)
	}
	if !loadLocalPrefsFromPath(prefsFile).effectiveShowLocalCursor() {
		t.Fatal("reloaded prefs after toggling Local cursor ON returned effectiveShowLocalCursor()=false, want true")
	}
	if cur, ok := cs.activePointerCursor(); !ok || cur != ui.CursorDefault {
		t.Fatalf("after toggling Local cursor ON, activePointerCursor() = (%v, %v), want (ui.CursorDefault, true)", cur, ok)
	}
}

func TestFirstFrameCommitTriggersRedrawToApplyLocalCursorOff(t *testing.T) {
	dc, _, cleanup := newLoopbackPointerChannels(t)
	defer cleanup()

	var (
		invalidateCount          atomic.Int32
		redrawQueuedAtInvalidate atomic.Bool
		cursorAtInvalidate       ui.Cursor
		tt                       *ui.Tester
	)
	cs := &controllerSession{
		id:                "first-frame-cursor-off",
		bitmap:            ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
		monitors:          []protocol.MonitorInfo{{ID: 0, Width: 1280, Height: 720, Primary: true}},
		selectedMonitor:   0,
		videoCodecChoices: []protocol.VideoCodec{protocol.VideoCodecHEVC},
		permissions:       protocol.AllPermissions(),
		channels:          session.Channels{Pointer: dc, Input: dc},
		inputReady:        true,
	}
	cs.activeTab.Store(true)
	cs.mediaConnected.Store(true)
	cs.showLocalCursor.Store(false) // Local cursor OFF
	cs.bindAtomicInputChannels()
	cs.setInputReady(true)
	cs.applyMonitorDefaults(cs.monitors[0])
	cs.videoPresent.invalidateFn = func() {
		invalidateCount.Add(1)
		redrawQueuedAtInvalidate.Store(cs.videoPresent.redrawQueued.Load())
		if tt != nil {
			cursorAtInvalidate = tt.Cursor()
		}
	}
	a := &app{session: cs}
	cs.app = a

	// 1. Cold start before Frame 0 arrives: firstFrameReady is false, so hovering
	// the stage keeps the default cursor (not ui.CursorNone) and no redraw is queued.
	tt = ui.NewTester(a.sessionView, 1280, 800)
	tt.Move(640, 450)
	if cs.firstFrameReady.Load() {
		t.Fatal("expected firstFrameReady=false before any decoded frame is staged")
	}
	if got := tt.Cursor(); got == ui.CursorNone {
		t.Fatalf("expected pre-first-frame cursor to stay visible (non-none), got %v", got)
	}
	if invalidateCount.Load() != 0 {
		t.Fatalf("expected 0 invalidations before Frame 0, got %d", invalidateCount.Load())
	}

	// 2. Stage Frame 0 and render: Frame 1 Build runs while firstFrameReady == false
	// (cursor is still non-none), then Paint commits Frame 0, flipping
	// firstFrameReady false -> true. Commit MUST call requestCursorRedraw()
	// (latching redrawQueued=true and invoking Invalidate) so MyGo rebuilds
	// interactive=true and applies ui.CursorNone even when Direct Display fast-path
	// handles all subsequent video frames.
	frame0 := &decodedVideoFrame{
		rgba:         image.NewRGBA(image.Rect(0, 0, 1280, 720)),
		sourceWidth:  1280,
		sourceHeight: 720,
	}
	cs.videoPresent.mu.Lock()
	cs.videoPresent.pending = frame0
	cs.pendingVideoFrameFlag.Store(true)
	cs.videoPresent.mu.Unlock()

	tt.Frame()
	if !cs.firstFrameReady.Load() {
		t.Fatal("expected Frame 1 paint to commit pending frame and set firstFrameReady=true")
	}
	if invalidateCount.Load() == 0 {
		t.Fatal("firstFrameReady false->true transition during Paint did not request a follow-up UI redraw to apply ui.CursorNone")
	}
	if !redrawQueuedAtInvalidate.Load() {
		t.Fatal("expected requestCursorRedraw() to latch redrawQueued=true when scheduling follow-up UI build")
	}
	if cursorAtInvalidate == ui.CursorNone {
		t.Fatalf("expected cursor during Frame 1 Paint (before follow-up rebuild) to remain non-none, got %v", cursorAtInvalidate)
	}

	// 3. Follow-up frame triggered by Invalidate applies ui.CursorNone over the canvas.
	tt.Frame()
	tt.Move(640, 450)
	if got := tt.Cursor(); got != ui.CursorNone {
		t.Fatalf("cursor after first-frame follow-up rebuild = %v, want ui.CursorNone", got)
	}
}
