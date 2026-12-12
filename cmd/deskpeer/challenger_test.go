package main

import (
	"encoding/json"
	"image"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

func TestChallengerPlayoutPacer601And1200VSyncZeroClobber(t *testing.T) {
	runScenario := func(name string, targetFPS int, decodeInterval, vsyncInterval time.Duration, totalFrames int) {
		t.Run(name, func(t *testing.T) {
			a := &app{}
			cs := &controllerSession{
				app:         a,
				id:          "sess-playout-" + name,
				bitmap:      ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2, 2))),
				videoFrames: make(chan *decodedVideoFrame, 4),
				videoFree:   make(chan []byte, 8),
				done:        make(chan struct{}),
			}
			cs.activeTab.Store(true)
			cs.targetVideoFPSAtomic.Store(int32(targetFPS))
			cs.videoPresent.invalidateFn = func() {}

			loopDone := make(chan struct{})
			go func() {
				defer close(loopDone)
				cs.videoDisplayLoop()
			}()

			var recycledBeforeCommit atomic.Int64
			var committedCount atomic.Int64
			var committedMu sync.Mutex
			committedSet := make(map[int]bool, totalFrames)

			// Start VSync ticker committing pending frames on the display cadence.
			vsyncDone := make(chan struct{})
			go func() {
				defer close(vsyncDone)
				ticker := time.NewTicker(vsyncInterval)
				defer ticker.Stop()
				for {
					select {
					case <-cs.done:
						return
					case <-ticker.C:
						cs.videoPresent.mu.Lock()
						pend := cs.videoPresent.pending
						cs.videoPresent.mu.Unlock()
						if cs.commitPendingVideoFrame() {
							committedCount.Add(1)
							if pend != nil && len(pend.buffer) > 0 {
								committedMu.Lock()
								committedSet[int(pend.buffer[0])] = true
								committedMu.Unlock()
							}
						}
					}
				}
			}()

			// Producer emits decoded frames at decodeInterval.
			for i := 1; i <= totalFrames; i++ {
				id := i
				buf := make([]byte, 2*2*3/2)
				buf[0] = byte(id)
				df := &decodedVideoFrame{
					image: &ui.YUVImage{
						Format:  ui.NV12,
						Width:   2,
						Height:  2,
						Planes:  [3][]byte{buf[:4], buf[4:6], nil},
						Strides: [3]int{2, 2, 0},
						Matrix:  ui.BT709,
					},
					buffer:       buf,
					sourceWidth:  2,
					sourceHeight: 2,
					onRecycle: func() {
						committedMu.Lock()
						wasCommitted := committedSet[id]
						committedMu.Unlock()
						if !wasCommitted {
							recycledBeforeCommit.Add(1)
						}
					},
				}
				cs.queueVideoFrame(df)
				time.Sleep(decodeInterval)
			}

			// Allow final queued frame(s) to drain through VSync.
			deadline := time.Now().Add(500 * time.Millisecond)
			for time.Now().Before(deadline) {
				if committedCount.Load() >= int64(totalFrames-2) {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}

			close(cs.done)
			<-vsyncDone
			<-loopDone

			// Allow small OS timer jitter (~2 drops max across ~0.5s), but reject beat-frequency collapse
			// (which previously clobbered ~20-25% of frames).
			dropped := recycledBeforeCommit.Load()
			if dropped > 3 {
				t.Fatalf("%s: clobbered/dropped %d of %d frames before VSync commit (committed=%d)",
					name, dropped, totalFrames, committedCount.Load())
			}
		})
	}

	// 60.1 fps decoded (~16.639 ms) on 60 Hz VSync (16.667 ms)
	runScenario("60.1fps_on_60Hz", 60, 16639*time.Microsecond, 16667*time.Microsecond, 30)
	// 120.0 fps decoded (8.333 ms) on 120 Hz VSync (8.333 ms)
	runScenario("120.0fps_on_120Hz", 120, 8333*time.Microsecond, 8333*time.Microsecond, 40)
}

func TestChallengerDirectDisplayFrame1OcclusionAndMultiTab(t *testing.T) {
	// 1. Frame 1 cold start presentation (firstFrameReady starts false; no blank frame).
	mockP := display.NewMockPresenter()
	if err := mockP.Init(0x1234, 1920, 1080, true); err != nil {
		t.Fatal(err)
	}

	a := &app{}
	cs := &controllerSession{
		app:    a,
		id:     "sess-tab-1",
		bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 4, 4))),
		done:   make(chan struct{}),
	}
	a.session = cs
	a.activeSessionID = cs.id
	a.sessions = []*controllerSession{cs}
	cs.activeTab.Store(true)
	cs.initNativePresenterBridge()
	cs.presenterBridge.mu.Lock()
	cs.presenterBridge.presenter = mockP
	cs.presenterBridge.initAttempted = true
	cs.presenterBridge.visible = false
	cs.presenterBridge.needsPresent = true
	cs.presenterBridge.mu.Unlock()

	surf1 := &mockDecodedSurfaceStub{w: 1920, h: 1080, handle: 0xAA01}
	df1 := &decodedVideoFrame{nativeSurface: surf1, sourceWidth: 1920, sourceHeight: 1080}
	cs.videoPresent.invalidateFn = func() {}
	cs.stageVideoFrame(df1, "", nil)

	stageRect := ui.Rect{X: 0, Y: 0, W: 960, H: 540}
	// Simulate drawVideoStage on Frame 1: commitPendingVideoFrame + nativeStageDrawHook.
	if !cs.commitPendingVideoFrame() {
		t.Fatal("expected Frame 1 commitPendingVideoFrame = true")
	}
	if !cs.nativeStageDrawHook(stageRect, stageRect, 1920, 1080, 2.0, sessionFitContain, 0.5, 0.5) {
		t.Fatal("expected Frame 1 nativeStageDrawHook = true (no blank frame)")
	}
	st1 := mockP.Stats()
	if st1.PresentedFrames != 1 || st1.DroppedFrames != 0 || !mockP.Visible() {
		t.Fatalf("after Frame 1: stats=%+v visible=%v, want Presented=1 Dropped=0 visible=true", st1, mockP.Visible())
	}

	// 2. Occlusion (popovers, drawers/file-manager, toasts, file transfer, fullscreenChromePeek)
	// hides presenter (SetVisible(false)), and un-occlusion re-presents latest surface!
	surfCounter := uintptr(0xAA02)
	checkOcclusionRePresent := func(name string, setup, teardown func()) {
		t.Helper()
		setup()
		if !isVideoStageOccluded(cs) {
			t.Fatalf("%s: expected isVideoStageOccluded = true", name)
		}
		if cs.nativeStageDrawHook(stageRect, stageRect, 1920, 1080, 2.0, sessionFitContain, 0.5, 0.5) {
			t.Fatalf("%s: expected nativeStageDrawHook = false while occluded", name)
		}
		if mockP.Visible() {
			t.Fatalf("%s: expected presenter hidden while occluded", name)
		}

		// Update latest presented surface while occluded.
		surfCounter++
		newerSurf := &mockDecodedSurfaceStub{w: 1920, h: 1080, handle: surfCounter}
		newerDF := &decodedVideoFrame{nativeSurface: newerSurf, sourceWidth: 1920, sourceHeight: 1080}
		cs.stageVideoFrame(newerDF, "", nil)
		cs.commitPendingVideoFrame()

		beforeStats := mockP.Stats()
		teardown()
		if !cs.nativeStageDrawHook(stageRect, stageRect, 1920, 1080, 2.0, sessionFitContain, 0.5, 0.5) {
			t.Fatalf("%s: expected nativeStageDrawHook = true after un-occlusion", name)
		}
		afterStats := mockP.Stats()
		if !mockP.Visible() {
			t.Fatalf("%s: expected presenter visible after un-occlusion", name)
		}
		if afterStats.PresentedFrames != beforeStats.PresentedFrames+1 {
			t.Fatalf("%s: un-occlusion did not re-present latest surface (PresentedFrames %d -> %d, DroppedFrames %d -> %d)",
				name, beforeStats.PresentedFrames, afterStats.PresentedFrames, beforeStats.DroppedFrames, afterStats.DroppedFrames)
		}
		if afterStats.DroppedFrames != beforeStats.DroppedFrames {
			t.Fatalf("%s: un-occlusion dropped frame while presenter still hidden (DroppedFrames %d -> %d)",
				name, beforeStats.DroppedFrames, afterStats.DroppedFrames)
		}
	}

	checkOcclusionRePresent("fullscreenChromePeek",
		func() { a.fullscreenChromePeek = true },
		func() { a.fullscreenChromePeek = false },
	)
	// The collapsed fullscreen grab handle is no longer an occlusion: the native
	// video layer is punched through at the capsule (SetStageHole), so hovering
	// or dragging it must keep the live video visible.
	checkOcclusionRePresent("fileTransferCard",
		func() {
			cs.fileTransfer.mu.Lock()
			cs.fileTransfer.visible = true
			cs.fileTransfer.mu.Unlock()
			cs.fileTransferVisible.Store(true) // atomic mirror read by the per-frame hot path
		},
		func() {
			cs.fileTransfer.mu.Lock()
			cs.fileTransfer.visible = false
			cs.fileTransfer.mu.Unlock()
			cs.fileTransferVisible.Store(false)
		},
	)
	fm := cs.ensureFileManager()
	checkOcclusionRePresent("fileManagerDrawer",
		func() { fm.open.Store(true) },
		func() { fm.open.Store(false) },
	)
	checkOcclusionRePresent("displayPopover",
		func() { cs.displayPopoverOpen = true },
		func() { cs.displayPopoverOpen = false },
	)
	checkOcclusionRePresent("toastOverlay",
		func() { cs.sessionToastText = "Connecting"; cs.sessionToastTextAtomic.Store("Connecting") },
		func() { cs.sessionToastText = ""; cs.sessionToastTextAtomic.Store("") },
	)

	// 3. Multi-tab activateSessionTab must hide previous tab's native presenter!
	cs2 := &controllerSession{
		app:    a,
		id:     "sess-tab-2",
		bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 4, 4))),
		done:   make(chan struct{}),
	}
	a.sessions = append(a.sessions, cs2)
	a.activateSessionTab(cs2.id)
	if mockP.Visible() {
		t.Fatal("activateSessionTab(tab2) did not hide tab1's native presenter")
	}
	if cs.directDisplayActive() {
		t.Fatal("tab1 directDisplayActive() remained true after switching to tab2")
	}
}

func TestChallengerFECReaderIdempotencyAndRecovery(t *testing.T) {
	// 1. wrapRTPReaderWithFEC must return the exact same closure for repeated calls
	// on the same TrackRemote (e.g. FFmpeg feedVideoRTP and native RunVideoRTPIngest).
	cs := &controllerSession{done: make(chan struct{})}
	track := &webrtc.TrackRemote{}
	r1 := cs.wrapRTPReaderWithFEC(track)
	r2 := cs.wrapRTPReaderWithFEC(track)
	if r1 == nil || r2 == nil {
		t.Fatal("wrapRTPReaderWithFEC returned nil")
	}
	if reflect.ValueOf(r1).Pointer() != reflect.ValueOf(r2).Pointer() {
		t.Fatal("wrapRTPReaderWithFEC double-wrapped the same TrackRemote")
	}

	// 2. FEC receiver recovers a lost primary RTP packet using XOR parity shard.
	rx := cs.ensureFECReceiver()
	p0 := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: 100, Timestamp: 90000}, Payload: []byte{0x11, 0x22, 0x33, 0x44}}
	p1 := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: 101, Timestamp: 90000}, Payload: []byte{0x55, 0x66, 0x77, 0x88}}
	p2 := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: 102, Timestamp: 90000, Marker: true}, Payload: []byte{0x99, 0xAA, 0xBB, 0xCC}}

	pool := videostream.NewPacketPool(32)
	var pooled []*videostream.PooledPacket
	for _, src := range []*rtp.Packet{p0, p1, p2} {
		pp := pool.Acquire()
		pp.Header = src.Header
		copy(pp.Buf[:], src.Payload)
		pp.PayloadLen = len(src.Payload)
		pooled = append(pooled, pp)
	}
	fecEnc := videostream.NewFECEncoder()
	shards, err := fecEnc.EncodeInto(1, 100, pooled, 0.005, pool, nil)
	if err != nil || len(shards) != 1 {
		t.Fatalf("EncodeInto = %d shards, err=%v", len(shards), err)
	}
	rawShard := shards[0].Payload()
	fecHdr, err := videostream.ParseFECPacketHeader(rawShard)
	if err != nil {
		t.Fatalf("ParseFECPacketHeader: %v", err)
	}
	fecPayload := append([]byte(nil), rawShard[videostream.FECHeaderSize:]...)
	videostream.ReleaseAll(pooled)
	videostream.ReleaseAll(shards)

	// Record p0 and p2 (drop p1 = seq 101) + deliver parity shard.
	rx.recordPrimary(p0)
	rx.recordPrimary(p2)
	rx.onFECPacket(fecHdr, fecPayload)

	rec, ok := rx.tryRecoverSeq(101)
	if !ok || rec == nil {
		t.Fatal("expected FEC recovery for dropped seq 101")
	}
	if rec.SequenceNumber != 101 || len(rec.Payload) != len(p1.Payload) {
		t.Fatalf("recovered packet mismatch: seq=%d len=%d", rec.SequenceNumber, len(rec.Payload))
	}
	for i := range p1.Payload {
		if rec.Payload[i] != p1.Payload[i] {
			t.Fatalf("recovered payload[%d] = 0x%02x, want 0x%02x", i, rec.Payload[i], p1.Payload[i])
		}
	}
}

type mockGamepadReader struct {
	mu      sync.Mutex
	reports []input.GamepadReport
	polls   atomic.Int32
	closed  atomic.Bool
}

func (m *mockGamepadReader) SetReports(r []input.GamepadReport) {
	m.mu.Lock()
	m.reports = append([]input.GamepadReport(nil), r...)
	m.mu.Unlock()
}

func (m *mockGamepadReader) Poll() ([]input.GamepadReport, error) {
	m.polls.Add(1)
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]input.GamepadReport, len(m.reports))
	copy(out, m.reports)
	return out, nil
}

func (m *mockGamepadReader) Close() error {
	m.closed.Store(true)
	return nil
}

func TestChallengerRelativeMouseUnlockTriggersAndGamepad125HzRace(t *testing.T) {
	var sentMu sync.Mutex
	var sentControl []protocol.ControlMessage
	var sentInputs []input.Event

	cs := &controllerSession{
		id: "sess-gaming-unlock",
		permissions: protocol.Permissions{
			Screen:   true,
			Mouse:    true,
			Keyboard: true,
		},
		done: make(chan struct{}),
		controlSendFn: func(msg protocol.ControlMessage) error {
			sentMu.Lock()
			sentControl = append(sentControl, msg)
			sentMu.Unlock()
			return nil
		},
		inputSender: func(ev input.Event) {
			sentMu.Lock()
			sentInputs = append(sentInputs, ev)
			sentMu.Unlock()
		},
	}
	cs.activeTab.Store(true)

	// 1. Unlock via ESC
	cs.setRelativeMouseLocked(true)
	if !cs.isRelativeMouseLocked() {
		t.Fatal("expected lock = true")
	}
	if !cs.tryHandleRelativeMouseShortcut(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEscape}) || cs.isRelativeMouseLocked() {
		t.Fatal("ESC did not unlock relative mouse")
	}

	// 2. Unlock via window blur
	cs.setRelativeMouseLocked(true)
	cs.onSessionWindowBlur()
	if cs.isRelativeMouseLocked() {
		t.Fatal("onSessionWindowBlur did not unlock relative mouse")
	}

	// 3. Unlock via remote ControlMouseLock{Locked: false}
	cs.setRelativeMouseLocked(true)
	falseVal := false
	rawCtrl, err := json.Marshal(protocol.ControlMessage{Type: protocol.ControlMouseLock, Locked: &falseVal})
	if err != nil {
		t.Fatal(err)
	}
	cs.handleControl(rawCtrl)
	if cs.isRelativeMouseLocked() {
		t.Fatal("remote ControlMouseLock(false) did not unlock relative mouse")
	}

	// 4. 125 Hz Gamepad polling lifecycle under -race: connect -> delta -> stop (disconnect report) -> close.
	if gamepadPollInterval != 8*time.Millisecond {
		t.Fatalf("gamepadPollInterval = %v, want 8ms (125 Hz)", gamepadPollInterval)
	}
	reader := &mockGamepadReader{}
	reader.SetReports([]input.GamepadReport{{Index: 0, Connected: true, Buttons: input.GamepadButtonA, ThumbLX: 12000}})
	cs.gamepad.readerFn = func() input.GamepadReader { return reader }

	cs.setGamepadPassthrough(true)
	if !cs.isGamepadPassthroughEnabled() {
		t.Fatal("expected gamepad passthrough enabled")
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for reader.polls.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	// Update pad state -> emits delta report.
	reader.SetReports([]input.GamepadReport{{Index: 0, Connected: true, Buttons: input.GamepadButtonB, ThumbLX: -15000}})
	time.Sleep(30 * time.Millisecond)

	cs.setGamepadPassthrough(false)
	if cs.isGamepadPassthroughEnabled() {
		t.Fatal("expected gamepad passthrough disabled")
	}
	if !reader.closed.Load() {
		t.Fatal("expected gamepad reader closed on stop")
	}

	sentMu.Lock()
	var gamepads []input.GamepadReport
	for _, ev := range sentInputs {
		if ev.Kind == input.KindGamepad && ev.Gamepad != nil {
			gamepads = append(gamepads, *ev.Gamepad)
		}
	}
	sentMu.Unlock()
	if len(gamepads) < 3 {
		t.Fatalf("expected >= 3 gamepad reports (connect, change, disconnect), got %d: %+v", len(gamepads), gamepads)
	}
	if !gamepads[0].Connected || gamepads[0].Buttons != input.GamepadButtonA {
		t.Fatalf("first gamepad report = %+v, want Connected=true ButtonA", gamepads[0])
	}
	last := gamepads[len(gamepads)-1]
	if last.Connected {
		t.Fatalf("final gamepad report after stop = %+v, want Connected=false", last)
	}

	// 5. Disconnect (cs.close()) unlocks relative mouse cleanly.
	cs.setRelativeMouseLocked(true)
	if !cs.isRelativeMouseLocked() {
		t.Fatal("expected lock = true before cs.close()")
	}
	cs.close()
	if cs.isRelativeMouseLocked() {
		t.Fatal("cs.close() did not unlock relative mouse")
	}
}
