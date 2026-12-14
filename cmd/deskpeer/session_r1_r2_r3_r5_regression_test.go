package main

import (
	"context"
	"errors"
	"image"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/rtp"

	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

type r1BlockingDecoder struct {
	gate     chan struct{}
	decoded  atomic.Int32
	decodeFn func(ctx context.Context, data []byte, pts time.Duration, key bool) ([]media.DecodedSurface, error)
}

func (d *r1BlockingDecoder) Backend() string { return "d3d11va" }
func (d *r1BlockingDecoder) Reset() error    { return nil }
func (d *r1BlockingDecoder) Close() error    { return nil }
func (d *r1BlockingDecoder) Decode(ctx context.Context, data []byte, pts time.Duration, key bool) ([]media.DecodedSurface, error) {
	if d.decodeFn != nil {
		return d.decodeFn(ctx, data, pts, key)
	}
	if d.gate != nil {
		select {
		case <-d.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	d.decoded.Add(1)
	return nil, nil
}

// TestR1NativeDecodeWorkerAbsorbsStalledReorderBurstWithoutOverflowOrPLI guards R1.2:
// worst-case stalled / jitter reorder bursts (150-400ms = 9-36 frames at 60-90fps)
// flushed synchronously into nativeDecodeWorker.Enqueue must NOT overflow the queue
// and return errRecoverableFrameDrop / requestKeyframeReset / spurious PLI.
func TestR1NativeDecodeWorkerAbsorbsStalledReorderBurstWithoutOverflowOrPLI(t *testing.T) {
	if nativeDecodeQueueCap < 48 {
		t.Fatalf("nativeDecodeQueueCap = %d, want >= 48 to absorb worst-case 400ms stalled reorder bursts", nativeDecodeQueueCap)
	}
	dec := &r1BlockingDecoder{gate: make(chan struct{})}
	var overflows atomic.Int32
	var plis atomic.Int32
	var releases atomic.Int32
	worker := newNativeDecodeWorker(nativeDecodeWorkerConfig{
		dec:             dec,
		requestPLI:      func() { plis.Add(1) },
		onQueueOverflow: func() { overflows.Add(1) },
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	worker.Start(ctx)
	defer worker.Close()

	// Enqueue 1 keyframe + 35 P-frames synchronously while Decode is blocked on frame 0.
	// Old nativeDecodeQueueCap = 8 overflowed deterministically on frame 9.
	const burstFrames = 36
	for i := 0; i < burstFrames; i++ {
		err := worker.Enqueue(VideoAccessUnit{
			Data:       []byte{byte(i + 1)},
			IsKeyframe: i == 0,
			Release:    func() { releases.Add(1) },
		})
		if err != nil {
			t.Fatalf("Enqueue frame %d during %d-frame reorder burst failed: %v", i, burstFrames, err)
		}
	}
	if overflows.Load() != 0 || plis.Load() != 0 {
		t.Fatalf("unexpected overflow=%d pli=%d during healthy %d-frame reorder burst", overflows.Load(), plis.Load(), burstFrames)
	}
	close(dec.gate)
	deadline := time.Now().Add(2 * time.Second)
	for dec.decoded.Load() < burstFrames && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := dec.decoded.Load(); got != burstFrames {
		t.Fatalf("decoded = %d, want %d", got, burstFrames)
	}

	// Low-latency keyframe catch-up: when a fresh keyframe arrives behind a
	// backlog (>= nativeDecodeKeyframeCatchupDepth stale P-frames, still below
	// nativeDecodeQueueCap), stale frames are evicted immediately without
	// counting an overflow or firing a PLI.
	t.Run("keyframe_catchup_evicts_stale_backlog_without_overflow", func(t *testing.T) {
		var mu sync.Mutex
		var decodedIDs []byte
		firstStarted := make(chan struct{})
		releaseFirst := make(chan struct{})
		customDec := &r1BlockingDecoder{
			decodeFn: func(_ context.Context, data []byte, _ time.Duration, _ bool) ([]media.DecodedSurface, error) {
				id := data[0]
				if id == 1 {
					close(firstStarted)
					<-releaseFirst
				}
				mu.Lock()
				decodedIDs = append(decodedIDs, id)
				mu.Unlock()
				return nil, nil
			},
		}
		var ov, pli, rel atomic.Int32
		w2 := newNativeDecodeWorker(nativeDecodeWorkerConfig{
			dec:             customDec,
			requestPLI:      func() { pli.Add(1) },
			onQueueOverflow: func() { ov.Add(1) },
		})
		c2, cancel2 := context.WithCancel(context.Background())
		defer cancel2()
		w2.Start(c2)
		defer w2.Close()

		if err := w2.Enqueue(VideoAccessUnit{Data: []byte{1}, IsKeyframe: true, Release: func() { rel.Add(1) }}); err != nil {
			t.Fatalf("enqueue #1: %v", err)
		}
		<-firstStarted
		// Queue 10 stale P-frames (< cap=60, >= catchup depth=4).
		for i := 0; i < 10; i++ {
			if err := w2.Enqueue(VideoAccessUnit{Data: []byte{byte(10 + i)}, IsKeyframe: false, Release: func() { rel.Add(1) }}); err != nil {
				t.Fatalf("enqueue stale P #%d: %v", i, err)
			}
		}
		// Fresh keyframe #99 evicts the 10 stale P-frames without overflow/PLI.
		if err := w2.Enqueue(VideoAccessUnit{Data: []byte{99}, IsKeyframe: true, Release: func() { rel.Add(1) }}); err != nil {
			t.Fatalf("enqueue catch-up keyframe: %v", err)
		}
		if ov.Load() != 0 || pli.Load() != 0 {
			t.Fatalf("keyframe catch-up should not trigger overflow=%d or pli=%d", ov.Load(), pli.Load())
		}
		close(releaseFirst)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			n := len(decodedIDs)
			mu.Unlock()
			if n >= 2 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		w2.Close()
		mu.Lock()
		gotIDs := append([]byte(nil), decodedIDs...)
		mu.Unlock()
		if len(gotIDs) != 2 || gotIDs[0] != 1 || gotIDs[1] != 99 {
			t.Fatalf("catch-up decoded IDs = %v, want [1 99] (evicting 10 stale P-frames)", gotIDs)
		}
		if rel.Load() != 12 {
			t.Fatalf("releases = %d, want 12 (1 + 10 evicted + 1 catch-up keyframe)", rel.Load())
		}
	})
}

type r2FakeSurface struct {
	w, h        int
	onCPUPlanes func()
	released    atomic.Int32
}

func (s *r2FakeSurface) Size() (int, int)          { return s.w, s.h }
func (s *r2FakeSurface) Format() media.PixelFormat { return media.PixelFormatBGRA }
func (s *r2FakeSurface) Timestamp() time.Duration  { return 0 }
func (s *r2FakeSurface) DirtyRects() []media.DirtyRect {
	return nil
}
func (s *r2FakeSurface) NativeHandle() uintptr  { return 0xBEEF }
func (s *r2FakeSurface) TextureHandle() uintptr { return 0xBEEF }
func (s *r2FakeSurface) CPUPlanes() ([][]byte, []int, bool) {
	if s.onCPUPlanes != nil {
		s.onCPUPlanes()
	}
	w, h := max(s.w, 4), max(s.h, 4)
	return [][]byte{make([]byte, w*h*4)}, []int{w * 4}, true
}
func (s *r2FakeSurface) Release() { s.released.Add(1) }

type r2FakePresenter struct {
	mu         sync.Mutex
	stats      display.PresenterStats
	setVPCount int
	setVPFn    func(x, y, w, h int) error
	primeFn    func(surface media.DecodedSurface) error
	presentFn  func(surface media.DecodedSurface) error
	setVisFn   func(visible bool)
	visible    bool
	events     []string
}

func (p *r2FakePresenter) Init(uintptr, int, int, bool) error { return nil }
func (p *r2FakePresenter) SetViewport(x, y, w, h int, _ display.ScaleMode, _, _ float64) error {
	p.mu.Lock()
	p.setVPCount++
	fn := p.setVPFn
	p.mu.Unlock()
	if fn != nil {
		return fn(x, y, w, h)
	}
	return nil
}
func (p *r2FakePresenter) SetVisible(v bool) {
	p.mu.Lock()
	p.visible = v
	if v {
		p.events = append(p.events, "set_visible(true)")
	} else {
		p.events = append(p.events, "set_visible(false)")
	}
	fn := p.setVisFn
	p.mu.Unlock()
	if fn != nil {
		fn(v)
	}
}
func (p *r2FakePresenter) PrimeSurface(_ context.Context, s media.DecodedSurface) error {
	p.mu.Lock()
	p.events = append(p.events, "prime")
	fn := p.primeFn
	p.mu.Unlock()
	if fn != nil {
		return fn(s)
	}
	p.mu.Lock()
	p.stats.PresentedFrames++
	p.stats.ZeroCopyFrames++
	p.mu.Unlock()
	return nil
}
func (p *r2FakePresenter) PresentSurface(_ context.Context, s media.DecodedSurface) error {
	p.mu.Lock()
	p.events = append(p.events, "present")
	fn := p.presentFn
	p.mu.Unlock()
	if fn != nil {
		return fn(s)
	}
	p.mu.Lock()
	p.stats.PresentedFrames++
	p.stats.ZeroCopyFrames++
	p.mu.Unlock()
	return nil
}
func (p *r2FakePresenter) PresentBGRA(context.Context, []byte, int, int, int) error { return nil }
func (p *r2FakePresenter) SupportsZeroCopy() bool                                   { return true }
func (p *r2FakePresenter) Stats() display.PresenterStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}
func (p *r2FakePresenter) Close() error { return nil }

// TestR2NativeStageDrawHookDoesNotHoldVideoPresentMutexDuringPrimeOrSetVisible guards R2.2:
// closing the Display popover runs nativeStageDrawHook -> PrimeSurface + SetVisible(true).
// cs.videoPresent.mu MUST NOT be held across PrimeSurface or SetVisible (otherwise
// videoDisplayLoop blocks/starves), AND replacing cs.videoPresent.presented concurrently
// must defer surf.Release() until PrimeSurface completes (inUse pin safety).
func TestR2NativeStageDrawHookDoesNotHoldVideoPresentMutexDuringPrimeOrSetVisible(t *testing.T) {
	cs := &controllerSession{
		id:        "sess-r2-lock",
		videoFree: make(chan []byte, 4),
		done:      make(chan struct{}),
	}
	cs.activeTab.Store(true)
	cs.firstFrameReady.Store(true)

	surf1 := &r2FakeSurface{w: 1920, h: 1080}
	frame1 := &decodedVideoFrame{nativeSurface: surf1, onRecycle: surf1.Release, sourceWidth: 1920, sourceHeight: 1080}
	surf2 := &r2FakeSurface{w: 1920, h: 1080}
	frame2 := &decodedVideoFrame{nativeSurface: surf2, onRecycle: surf2.Release, sourceWidth: 1920, sourceHeight: 1080}

	cs.videoPresent.mu.Lock()
	cs.videoPresent.presented = frame1
	cs.videoPresent.mu.Unlock()

	var primeLockFree, visLockFree bool
	var releasedDuringPrime int32
	pres := &r2FakePresenter{
		stats: display.PresenterStats{Backend: "d3d11-dxgi"},
	}
	pres.primeFn = func(_ media.DecodedSurface) error {
		// TryLock proves cs.videoPresent.mu is NOT held during PrimeSurface.
		if cs.videoPresent.mu.TryLock() {
			primeLockFree = true
			// Simulate concurrent videoDisplayLoop swapping cs.videoPresent.presented
			// while PrimeSurface is still running: frame1 must stay pinned!
			prev := cs.retirePresentedFrameLocked(cs.videoPresent.presented)
			cs.videoPresent.presented = frame2
			cs.videoPresent.mu.Unlock()
			if prev != nil {
				cs.recycleVideoBuffer(prev)
			}
		}
		releasedDuringPrime = surf1.released.Load()
		return nil
	}
	pres.setVisFn = func(visible bool) {
		if visible && cs.videoPresent.mu.TryLock() {
			visLockFree = true
			cs.videoPresent.mu.Unlock()
		}
	}

	cs.presenterBridge.mu.Lock()
	cs.presenterBridge.presenter = pres
	cs.presenterBridge.initAttempted = true
	cs.presenterBridge.visible = false
	cs.presenterBridge.needsPresent = true
	cs.presenterBridge.mu.Unlock()

	ok := cs.nativeStageDrawHook(ui.Rect{X: 0, Y: 0, W: 1920, H: 1080}, ui.Rect{X: 0, Y: 0, W: 1920, H: 1080}, 1920, 1080, 1.0, sessionFitContain, 0.5, 0.5)
	if !ok {
		t.Fatal("nativeStageDrawHook returned false on healthy prime")
	}
	if !primeLockFree {
		t.Fatal("cs.videoPresent.mu was HELD across PrimeSurface (blocks videoDisplayLoop on popover close)")
	}
	if !visLockFree {
		t.Fatal("cs.videoPresent.mu was HELD across SetVisible(true)")
	}
	if releasedDuringPrime != 0 {
		t.Fatalf("surf1 released prematurely while PrimeSurface was executing: count=%d", releasedDuringPrime)
	}
	if got := surf1.released.Load(); got != 1 {
		t.Fatalf("retired surf1 should be released exactly once after unpin, got %d", got)
	}
}

// TestR3SetViewportFailureDoesNotPoisonViewportCache guards R3.3:
// if SetViewport returns an error, b.lastVP / b.hasVP must NOT be cached so the
// next draw retries SetViewport cleanly.
func TestR3SetViewportFailureDoesNotPoisonViewportCache(t *testing.T) {
	cs := &controllerSession{
		id:   "sess-r3-vp",
		done: make(chan struct{}),
	}
	cs.activeTab.Store(true)
	cs.firstFrameReady.Store(true)

	surf := &r2FakeSurface{w: 1920, h: 1080}
	frame := &decodedVideoFrame{nativeSurface: surf, onRecycle: surf.Release, sourceWidth: 1920, sourceHeight: 1080}
	cs.videoPresent.presented = frame

	var failOnce atomic.Bool
	failOnce.Store(true)
	pres := &r2FakePresenter{
		stats: display.PresenterStats{Backend: "d3d11-dxgi"},
		setVPFn: func(_, _, _, _ int) error {
			if failOnce.Swap(false) {
				return errors.New("IDXGISwapChain::ResizeBuffers failed: 0x887a0005")
			}
			return nil
		},
	}
	cs.presenterBridge.presenter = pres
	cs.presenterBridge.initAttempted = true
	cs.presenterBridge.needsPresent = true

	rect := ui.Rect{X: 0, Y: 0, W: 1920, H: 1080}
	// Draw #1: SetViewport fails -> must NOT cache viewport.
	_ = cs.nativeStageDrawHook(rect, rect, 1920, 1080, 1.0, sessionFitContain, 0.5, 0.5)
	if pres.setVPCount != 1 {
		t.Fatalf("after draw #1 setVPCount = %d, want 1", pres.setVPCount)
	}
	// Draw #2 (same rect): must retry SetViewport and now succeed + cache.
	_ = cs.nativeStageDrawHook(rect, rect, 1920, 1080, 1.0, sessionFitContain, 0.5, 0.5)
	if pres.setVPCount != 2 {
		t.Fatalf("after draw #2 setVPCount = %d, want 2 (failed draw #1 poisoned viewport cache)", pres.setVPCount)
	}
	// Draw #3 (same rect): cached -> must NOT call SetViewport again.
	_ = cs.nativeStageDrawHook(rect, rect, 1920, 1080, 1.0, sessionFitContain, 0.5, 0.5)
	if pres.setVPCount != 2 {
		t.Fatalf("after draw #3 setVPCount = %d, want 2 (cached after success)", pres.setVPCount)
	}
}

// TestR5NativeAV1RecoveryRejectsHeaderlessPacket2OBUFrame guards R5.1:
// when requireAV1SeqHeaderOnRecovery is enabled (native D3D11VA/VideoToolbox path),
// a headerless Packet-2-only OBU_FRAME keyframe (missing N=1 / OBU_SEQUENCE_HEADER)
// must NOT be accepted as a recovery keyframe after a gap or reset.
func TestR5NativeAV1RecoveryRejectsHeaderlessPacket2OBUFrame(t *testing.T) {
	assembler := newRTPFrameAssembler(protocol.VideoCodecAV1)
	assembler.setRequireAV1SeqHeaderOnRecovery(true)

	var emitted [][]*rtp.Packet
	write := func(pkts []*rtp.Packet) error {
		emitted = append(emitted, append([]*rtp.Packet(nil), pkts...))
		return nil
	}

	// 1. Initial keyframe WITH N=1 / OBU_SEQUENCE_HEADER (0x18 = W=1, N=1; OBU_SEQUENCE_HEADER 0x0a).
	initSeqKey := &rtp.Packet{
		Header:  rtp.Header{SequenceNumber: 1, Timestamp: 9000, Marker: true},
		Payload: []byte{0x18, 0x0a, 0x01, 0x30, 0x10},
	}
	if !assembler.pushBatch([]*rtp.Packet{initSeqKey}, false, write) || assembler.waitingForKeyframe() {
		t.Fatal("initial AV1 sequence-header keyframe should succeed")
	}

	// 2. Packet gap forces waitingForKeyframe=true.
	gapP := &rtp.Packet{
		Header:  rtp.Header{SequenceNumber: 10, Timestamp: 12000, Marker: true},
		Payload: []byte{0x10, 0x30, 0x30, 0x01},
	}
	_ = assembler.pushBatch([]*rtp.Packet{gapP}, true, write)
	if !assembler.waitingForKeyframe() {
		t.Fatal("expected waitingForKeyframe=true after gap")
	}

	// 3. Packet-2-only headerless OBU_FRAME (frame_type=KEY_FRAME, missing N=1 and OBU_SEQUENCE_HEADER):
	// MUST be rejected on the native hardware AV1 recovery path!
	fragKeyStart := &rtp.Packet{
		Header:  rtp.Header{SequenceNumber: 20, Timestamp: 18000, Marker: false},
		Payload: []byte{0x50, 0x30, 0x10, 0xaa, 0xbb},
	}
	fragKeyEnd := &rtp.Packet{
		Header:  rtp.Header{SequenceNumber: 21, Timestamp: 18000, Marker: true},
		Payload: []byte{0x90, 0xcc, 0xdd},
	}
	_ = assembler.pushBatch([]*rtp.Packet{fragKeyStart, fragKeyEnd}, false, write)
	if !assembler.waitingForKeyframe() || len(emitted) != 1 {
		t.Fatalf("native AV1 recovery accepted headerless Packet-2 OBU_FRAME: waiting=%v emitted=%d",
			assembler.waitingForKeyframe(), len(emitted))
	}

	// 4. Complete recovery keyframe WITH OBU_SEQUENCE_HEADER (N=1) is accepted.
	recoverySeqKey := &rtp.Packet{
		Header:  rtp.Header{SequenceNumber: 22, Timestamp: 27000, Marker: true},
		Payload: []byte{0x18, 0x0a, 0x01, 0x30, 0x10},
	}
	_ = assembler.pushBatch([]*rtp.Packet{recoverySeqKey}, false, write)
	if assembler.waitingForKeyframe() || len(emitted) != 2 {
		t.Fatalf("native AV1 recovery rejected valid sequence-header keyframe: waiting=%v emitted=%d",
			assembler.waitingForKeyframe(), len(emitted))
	}
}

// TestR5WaitingKeyframeBounceInSingleBatchResetsSinceAndClearsStall guards R5.2:
// when a single pushBatch transitions waitingForKeyframe true -> false -> true,
// videoWaitingKeyframeSince must reset to now so videoDecodeStalled does NOT
// falsely report "stalled (last decoded frame 200ms ago)" using a stale timestamp.
func TestR5WaitingKeyframeBounceInSingleBatchResetsSinceAndClearsStall(t *testing.T) {
	cs := &controllerSession{}
	cs.firstFrameReady.Store(true)
	cs.activeTab.Store(true)
	now := time.Now()
	cs.lastDecodedFrameAt.Store(now.Add(-200 * time.Millisecond).UnixNano())

	assembler := newRTPFrameAssembler(protocol.VideoCodecAV1)
	// Seed an old waiting-for-keyframe latch from 5s ago (would normally report stalled).
	cs.syncVideoWaitingKeyframe(true, assembler.waitEpoch, assembler.lastWaitReason)
	cs.videoWaitingKeyframeSince.Store(now.Add(-5 * time.Second).UnixNano())
	if !cs.videoDecodeStalled(now) {
		t.Fatal("precondition: 5s-old waitingForKeyframe latch should report stalled")
	}

	// Single pushBatch: frame 1 is a valid keyframe (waiting flips true -> false),
	// frame 2 triggers errRecoverableFrameDrop (waiting flips false -> true).
	kf := &rtp.Packet{
		Header:  rtp.Header{SequenceNumber: 1, Timestamp: 9000, Marker: true},
		Payload: []byte{0x18, 0x0a, 0x01, 0x30, 0x10},
	}
	pf := &rtp.Packet{
		Header:  rtp.Header{SequenceNumber: 2, Timestamp: 10500, Marker: true},
		Payload: []byte{0x10, 0x30, 0x30, 0x01},
	}
	calls := 0
	ok := assembler.pushBatch([]*rtp.Packet{kf, pf}, false, func(_ []*rtp.Packet) error {
		calls++
		if calls == 2 {
			return errRecoverableFrameDrop
		}
		return nil
	})
	if !ok || !assembler.waitingForKeyframe() {
		t.Fatalf("expected pushBatch ok=true waiting=true, got ok=%v waiting=%v", ok, assembler.waitingForKeyframe())
	}

	cs.syncVideoWaitingKeyframe(assembler.waitingForKeyframe(), assembler.waitEpoch, assembler.lastWaitReason)
	since := time.Unix(0, cs.videoWaitingKeyframeSince.Load())
	if time.Since(since) >= time.Second {
		t.Fatalf("videoWaitingKeyframeSince stayed stale (%s ago) across true->false->true bounce", time.Since(since))
	}
	if cs.videoDecodeStalled(time.Now()) {
		t.Fatal("videoDecodeStalled falsely reported stalled right after true->false->true bounce with 200ms-old decoded frame")
	}
	if got := cs.videoWaitingKeyframeReasonSnapshot(); got != "recoverable_drop" {
		t.Fatalf("waiting reason = %q, want recoverable_drop", got)
	}
}

// TestR5OcclusionSyncsBitmapBeforeHidingPresenterInBothN4And12T guards R5.3:
// opening a popover must call refreshOccludedUIPart() and syncPresentedSurfaceToBitmap()
// BEFORE hideNativePresenter() in BOTH N4 (renderN4SessionView) and 12T (sessionView).
func TestR5OcclusionSyncsBitmapBeforeHidingPresenterInBothN4And12T(t *testing.T) {
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "en")
			a.accountPrefs.ThemePreset = preset

			var orderMu sync.Mutex
			var events []string
			record := func(ev string) {
				orderMu.Lock()
				events = append(events, ev)
				orderMu.Unlock()
			}

			surf := &r2FakeSurface{
				w: 64, h: 64,
				onCPUPlanes: func() { record("cpu_planes") },
			}
			frame := &decodedVideoFrame{nativeSurface: surf, onRecycle: surf.Release, sourceWidth: 64, sourceHeight: 64}
			pres := &r2FakePresenter{
				stats: display.PresenterStats{Backend: "d3d11-dxgi"},
				setVisFn: func(v bool) {
					if !v {
						record("hide_presenter")
					}
				},
			}

			cs := &controllerSession{
				app:              a,
				id:               "sess-r5-occ-" + preset,
				targetID:         "mac-1",
				targetName:       "macmini.local",
				targetPlatform:   "darwin",
				activeVideoCodec: protocol.VideoCodecAV1,
				videoSettings:    protocol.VideoSettings{Width: 64, Height: 64, FPS: 60},
				bitmap:           ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 64))),
				done:             make(chan struct{}),
			}
			cs.mediaConnected.Store(true)
			cs.firstFrameReady.Store(true)
			cs.activeTab.Store(true)
			cs.displayPopoverOpen = true
			cs.occludedUIPart.Store(false)
			cs.videoPresent.presented = frame
			cs.presenterBridge.presenter = pres
			cs.presenterBridge.visible = true
			cs.presenterBridge.bitmapSynced = false
			a.session = cs
			a.sessions = []*controllerSession{cs}

			_ = ui.NewTester(a.sessionView, 900, 620)

			if !cs.occludedUIPart.Load() {
				t.Fatalf("[%s] occludedUIPart was not refreshed before hiding presenter", preset)
			}
			orderMu.Lock()
			got := append([]string(nil), events...)
			orderMu.Unlock()
			cpuIdx, hideIdx := -1, -1
			for i, ev := range got {
				if ev == "cpu_planes" && cpuIdx == -1 {
					cpuIdx = i
				}
				if ev == "hide_presenter" && hideIdx == -1 {
					hideIdx = i
				}
			}
			if cpuIdx < 0 || hideIdx < 0 || cpuIdx > hideIdx {
				t.Fatalf("[%s] expected cpu_planes before hide_presenter, got events=%v", preset, got)
			}
		})
	}
}

// TestR5DirectFastPathRecordsTimingsAndDiagnosticsReportIncludesFullFields guards R5.4:
//  1. tryPresentNativeFastPath records stage -> display timings and marks FastPathSamples > 0.
//  2. diagnosticsMarkdownReport includes Decoder (with overflow/decErr), Direct Display,
//     Waiting Keyframe (with reason), and Presenter Stats (with LastError).
//  3. diagnosticsDrawer UI never displays the stale "this drawer occludes the video stage" text.
func TestR5DirectFastPathRecordsTimingsAndDiagnosticsReportIncludesFullFields(t *testing.T) {
	a := newTestWorkbenchApp(t, "en")
	a.accountPrefs.ThemePreset = PresetID12T

	surf := &r2FakeSurface{w: 1920, h: 1080}
	frame := &decodedVideoFrame{nativeSurface: surf, onRecycle: surf.Release, sourceWidth: 1920, sourceHeight: 1080}
	pres := &r2FakePresenter{
		stats: display.PresenterStats{
			Backend:         "d3d11-dxgi",
			PresentedFrames: 120,
			ZeroCopyFrames:  118,
			FallbackFrames:  2,
			DroppedFrames:   1,
			LastError:       "presentTexture: test-hresult",
		},
	}

	cs := &controllerSession{
		app:              a,
		id:               "sess-r5-diag",
		targetID:         "mac-1",
		targetName:       "macmini.local",
		targetPlatform:   "darwin",
		activeVideoCodec: protocol.VideoCodecAV1,
		videoSettings:    protocol.VideoSettings{Width: 1920, Height: 1080, FPS: 60},
		bitmap:           ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
		done:             make(chan struct{}),
	}
	cs.mediaConnected.Store(true)
	cs.firstFrameReady.Store(true)
	cs.activeTab.Store(true)
	cs.remoteVideoWidth.Store(1920)
	cs.remoteVideoHeight.Store(1080)
	cs.presenterBridge.presenter = pres
	cs.presenterBridge.visible = true
	cs.presenterBridge.needsPresent = false
	cs.nativeMedia.queueOverflows.Store(3)
	cs.nativeMedia.decodeErrors.Store(1)
	cs.nativeMedia.lastDecodeErr.Store("D3D11VA ProcessOutput failed: 0x80004005")
	cs.syncVideoWaitingKeyframe(false, 2, "rtp_gap")
	cs.diagnosticsOpen.Store(true)
	a.session = cs
	a.sessions = []*controllerSession{cs}

	// Record arrive & decode, then present via direct fast path.
	t0 := time.Now().Add(-5 * time.Millisecond)
	cs.videoTimings.markArrive(t0)
	cs.videoTimings.markDecode(t0.Add(2 * time.Millisecond))
	if !cs.tryPresentNativeFastPath(frame, "") {
		t.Fatal("tryPresentNativeFastPath returned false")
	}
	snap := cs.videoTimings.snapshot()
	if snap.Samples == 0 || snap.FastPathSamples == 0 || snap.UIThreadOnly {
		t.Fatalf("tryPresentNativeFastPath failed to record direct timings: %+v", snap)
	}

	md := cs.diagnosticsMarkdownReport()
	for _, want := range []string{
		"- **Decoder**:",
		"queueOverflow=3, decErr=1",
		"- **Direct Display**: active (`d3d11-dxgi`)",
		"- **Presenter Stats**: presented=121, zeroCopy=119, fallback=2, dropped=1 (lastErr=\"presentTexture: test-hresult\")",
		"- **Waiting Keyframe**: false (lastReason=rtp_gap)",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("diagnosticsMarkdownReport missing %q:\n%s", want, md)
		}
	}

	// Verify occluded race during PresentSurface does NOT double-record timings.
	csRace := &controllerSession{
		id:               "sess-r5-race-timing",
		activeVideoCodec: protocol.VideoCodecAV1,
		done:             make(chan struct{}),
	}
	csRace.firstFrameReady.Store(true)
	csRace.activeTab.Store(true)
	csRace.remoteVideoWidth.Store(1920)
	csRace.remoteVideoHeight.Store(1080)
	racePres := &r2FakePresenter{
		stats: display.PresenterStats{Backend: "d3d11-dxgi"},
		presentFn: func(_ media.DecodedSurface) error {
			// Simulate popover opening mid-PresentSurface.
			csRace.occludedUIPart.Store(true)
			return nil
		},
	}
	csRace.presenterBridge.presenter = racePres
	csRace.presenterBridge.visible = true
	csRace.presenterBridge.needsPresent = false
	csRace.videoTimings.markArrive(t0)
	csRace.videoTimings.markDecode(t0.Add(time.Millisecond))
	raceSurf := &r2FakeSurface{w: 1920, h: 1080}
	raceFrame := &decodedVideoFrame{nativeSurface: raceSurf, onRecycle: raceSurf.Release, sourceWidth: 1920, sourceHeight: 1080}
	if csRace.tryPresentNativeFastPath(raceFrame, "") {
		t.Fatal("tryPresentNativeFastPath should return false when occluded mid-present")
	}
	if raceSnap := csRace.videoTimings.snapshot(); raceSnap.Samples != 0 {
		t.Fatalf("aborted occluded fast-path present polluted videoTimings: %+v", raceSnap)
	}

	// Verify UI drawer does NOT show stale false claim when UIThreadOnly=true.
	cs2 := &controllerSession{
		app:              a,
		id:               "sess-r5-drawer-text",
		targetID:         "mac-1",
		targetName:       "macmini.local",
		targetPlatform:   "darwin",
		activeVideoCodec: protocol.VideoCodecAV1,
		videoSettings:    protocol.VideoSettings{Width: 1920, Height: 1080, FPS: 60},
		bitmap:           ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
		done:             make(chan struct{}),
	}
	cs2.mediaConnected.Store(true)
	cs2.firstFrameReady.Store(true)
	cs2.diagnosticsOpen.Store(true)
	cs2.videoTimings.markArrive(t0)
	cs2.videoTimings.markDecode(t0.Add(time.Millisecond))
	cs2.videoTimings.markStage(t0.Add(2 * time.Millisecond))
	cs2.videoTimings.setFastPathProbe(false)
	cs2.videoTimings.markDisplay(t0.Add(3 * time.Millisecond))
	a.session = cs2
	a.sessions = []*controllerSession{cs2}

	tt := ui.NewTester(a.sessionView, 1100, 720)
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "this drawer occludes") {
			t.Fatalf("diagnostics drawer still renders stale occlusion claim: %q", txt)
		}
	}
	if !tt.HasText("Measured on the UI-thread fallback path; GPU direct display is currently inactive.") {
		t.Fatalf("diagnostics drawer missing updated fallback path notice; texts=%v", tt.Texts())
	}
}

// TestR5TelemetryZeroFPSOverwriteRecoveredViaFastPath guards R5.2 top-bar stale
// "0 fps" recovery: runs videoDisplayLoop end-to-end and verifies that once
// telemetryLoop overwrites cs.status with "0 fps" and zeroes renderedFPS during
// a stall, subsequent frames flowing on tryPresentNativeFastPath clear
// lastStatus, restore renderedFPS > 0, overwrite cs.status away from "0 fps",
// and trigger a UI repaint (even when formatted FPS matches the pre-stall value).
func TestR5TelemetryZeroFPSOverwriteRecoveredViaFastPath(t *testing.T) {
	a := newTestWorkbenchApp(t, "en")
	var uiMu sync.Mutex
	a.updateFn = func(fn func()) {
		uiMu.Lock()
		defer uiMu.Unlock()
		fn()
	}
	cs := &controllerSession{
		app:              a,
		id:               "sess-r5-zero-fps-recover",
		activeVideoCodec: protocol.VideoCodecAV1,
		videoSettings:    protocol.VideoSettings{Width: 1920, Height: 1080, FPS: 60},
		videoFrames:      make(chan *decodedVideoFrame, 32),
		videoFree:        make(chan []byte, 4),
		done:             make(chan struct{}),
	}
	a.session = cs
	a.sessions = []*controllerSession{cs}
	cs.activeTab.Store(true)
	cs.firstFrameReady.Store(true)
	cs.firstFrameReady.Store(true)
	cs.remoteVideoWidth.Store(1920)
	cs.remoteVideoHeight.Store(1080)
	cs.hasMeasuredFPS.Store(true)
	cs.renderedFPS.Store(0)
	cs.videoPresent.invalidateFn = func() {}

	pres := &r2FakePresenter{stats: display.PresenterStats{Backend: "d3d11-dxgi"}}
	cs.presenterBridge.presenter = pres
	cs.presenterBridge.visible = true
	cs.presenterBridge.needsPresent = false

	// Simulate telemetryLoop's stall overwrite ("0 fps").
	cs.status = "AV1 stream: 0 fps · 1920x1080"
	cs.statusStallOverwritten.Store(true)
	beforeVer := cs.uiStateVersion.Load()

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		cs.videoDisplayLoop()
	}()

	pushFrame := func() {
		surf := &r2FakeSurface{w: 1920, h: 1080}
		select {
		case cs.videoFrames <- &decodedVideoFrame{
			nativeSurface: surf,
			onRecycle:     surf.Release,
			sourceWidth:   1920,
			sourceHeight:  1080,
		}:
		default:
			surf.Release()
		}
	}

	// Phase 1: Establish a genuine pre-stall non-zero lastStatus inside
	// videoDisplayLoop so the subsequent recovery exercises the exact
	// statusStallOverwritten -> lastStatus="" collision path.
	readStatus := func() string {
		var s string
		a.update(func() { s = cs.status })
		return s
	}
	phase1Deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(phase1Deadline) {
		pushFrame()
		curStatus := readStatus()
		if cs.renderedFPS.Load() > 0 && strings.Contains(curStatus, "fps") && !strings.Contains(curStatus, "0 fps") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if curStatus := readStatus(); cs.renderedFPS.Load() <= 0 || strings.Contains(curStatus, "0 fps") {
		close(cs.done)
		<-loopDone
		t.Fatalf("Phase 1 failed to establish healthy pre-stall FPS/status: fps=%d status=%q", cs.renderedFPS.Load(), curStatus)
	}

	// Phase 2: Simulate telemetryLoop's stall overwrite ("0 fps") + zeroed FPS.
	cs.renderedFPS.Store(0)
	a.update(func() { cs.status = "AV1 stream: 0 fps · 1920x1080" })
	cs.statusStallOverwritten.Store(true)
	beforeVer = cs.uiStateVersion.Load()

	// Phase 3: Keep driving frames continuously until videoDisplayLoop publishes
	// a recovered non-zero FPS report on the fast path (CI-load immune).
	phase3Deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(phase3Deadline) {
		pushFrame()
		curStatus := readStatus()
		if cs.renderedFPS.Load() > 0 && !cs.statusStallOverwritten.Load() && !strings.Contains(curStatus, "0 fps") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	close(cs.done)
	<-loopDone

	if gotFPS := cs.renderedFPS.Load(); gotFPS <= 0 {
		t.Fatalf("renderedFPS after fast-path recovery = %d, want > 0", gotFPS)
	}
	finalStatus := readStatus()
	if strings.Contains(finalStatus, "0 fps") || !strings.Contains(finalStatus, "fps") {
		t.Fatalf("cs.status stayed stale after fast-path recovery: %q", finalStatus)
	}
	if cs.uiStateVersion.Load() <= beforeVer {
		t.Fatal("fast-path recovery from telemetry 0 fps did not markUIStateDirty for top-bar repaint")
	}
	if cs.statusStallOverwritten.Load() {
		t.Fatal("videoDisplayLoop did not consume statusStallOverwritten latch on recovery")
	}
}

// TestR2ViewportChangeTriggersImmediateRePresentAndBufferKeepSafety guards:
//  1. When nativeStageDrawHook runs SetViewport (e.g. window resize or
//     diagnostics drawer toggle) while the remote screen is static, it must
//     re-present the pinned surface immediately so Windows ResizeBuffers never
//     leaves a black swapchain backbuffer.
//  2. Retiring a presented CPU-aliased frame via clearVideoPresentFrames or
//     tryPresentNativeFastPath must NOT push frame.buffer back into cs.videoFree
//     while cs.bitmap may still alias it.
func TestR2ViewportChangeTriggersImmediateRePresentAndBufferKeepSafety(t *testing.T) {
	a := newTestWorkbenchApp(t, "en")
	cs := &controllerSession{
		app:       a,
		id:        "sess-r2-vp-represent",
		videoFree: make(chan []byte, 4),
	}
	a.session = cs
	a.sessions = []*controllerSession{cs}
	cs.activeTab.Store(true)
	cs.firstFrameReady.Store(true)

	surf := &r2FakeSurface{w: 1920, h: 1080}
	buf := make([]byte, 16)
	recycled := false
	frame := &decodedVideoFrame{
		nativeSurface: surf,
		rgba:          &image.RGBA{Pix: buf, Stride: 16, Rect: image.Rect(0, 0, 4, 1)},
		buffer:        buf,
		onRecycle:     func() { recycled = true },
		sourceWidth:   1920,
		sourceHeight:  1080,
	}
	pres := &r2FakePresenter{stats: display.PresenterStats{Backend: "d3d11-dxgi"}}
	cs.presenterBridge.presenter = pres
	cs.presenterBridge.visible = true
	cs.presenterBridge.needsPresent = false
	cs.presenterBridge.hasVP = true
	cs.presenterBridge.lastVP = display.ViewportState{X: 0, Y: 0, W: 1280, H: 720, Mode: display.ScaleModeFit}
	cs.presenterBridge.presentedFrame = frame
	cs.videoPresent.presented = frame

	// Static remote screen (pres == lastPresented) + viewport resize -> MUST re-present!
	r := ui.Rect{X: 0, Y: 0, W: 1440, H: 810}
	ok := cs.nativeStageDrawHook(r, r, 1920, 1080, 1.0, sessionFitContain, 0.5, 0.5)
	if !ok {
		t.Fatal("nativeStageDrawHook returned false on viewport resize")
	}
	if got := pres.Stats().PresentedFrames; got != 1 {
		t.Fatalf("PresentedFrames after SetViewport resize on static desktop = %d, want 1", got)
	}

	// Clearing while pinned must invoke onRecycle on unpin WITHOUT recycling buffer into videoFree.
	pinned := cs.pinPresentedFrame()
	cs.clearVideoPresentFrames()
	if recycled {
		t.Fatal("onRecycle ran before unpinPresentedFrame")
	}
	cs.unpinPresentedFrame(pinned)
	if !recycled {
		t.Fatal("onRecycle did not run on unpinPresentedFrame")
	}
	select {
	case <-cs.videoFree:
		t.Fatal("clearVideoPresentFrames recycled CPU-aliased buffer back into cs.videoFree")
	default:
	}
}
