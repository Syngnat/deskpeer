package main

import (
	"image"
	"sync/atomic"
	"testing"
	"time"
)

func TestNoteDecodedFrameArrivalResetsWindowOnFirstFrameAndStallRecovery(t *testing.T) {
	cs := &controllerSession{}
	t0 := time.Unix(1_700_000_000, 0)

	// First decoded frame must restart the FPS measurement window so connect
	// handshake latency does not divide 0 rendered frames over >1s into "0fps".
	if !cs.noteDecodedFrameArrival(t0) {
		t.Fatal("first decoded frame must trigger FPS window reset")
	}
	// Normal 60/120 fps cadence must not reset the window.
	if cs.noteDecodedFrameArrival(t0.Add(16 * time.Millisecond)) {
		t.Fatal("normal frame interval must not reset FPS window")
	}
	if cs.noteDecodedFrameArrival(t0.Add(500 * time.Millisecond)) {
		t.Fatal("sub-1s gap must not reset FPS window")
	}
	// Recovery after a >=1s decode stall must reset the window.
	if !cs.noteDecodedFrameArrival(t0.Add(1600 * time.Millisecond)) {
		t.Fatal("post-stall recovery frame must trigger FPS window reset")
	}
}

func TestVideoDecodeStalledIgnoresUIOcclusionWhileDecodingContinues(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	cs := &controllerSession{}
	cs.firstFrameReady.Store(true)
	cs.activeTab.Store(true)
	// UI has not presented for 5s (occluded/minimized/dragged), but decoder delivered a frame 100ms ago.
	cs.lastRenderedFrameAt.Store(t0.Add(-5 * time.Second).UnixNano())
	cs.lastDecodedFrameAt.Store(t0.Add(-100 * time.Millisecond).UnixNano())

	if cs.videoDecodeStalled(t0) {
		t.Fatal("videoDecodeStalled must be false while decoder is still delivering frames")
	}
	// Genuine stream stall (>= 2s without decoded frames while the encoder
	// keeps sending bytes) must report stalled.
	cs.telemetryMu.Lock()
	cs.bitrateMbps = 1.0
	cs.telemetryMu.Unlock()
	if !cs.videoDecodeStalled(t0.Add(2100 * time.Millisecond)) {
		t.Fatal("videoDecodeStalled must be true when no frame decoded for >= 2s while bytes still arrive")
	}
	// A silent stream (unchanged desktop, encoder quiet) is idle, not stalled.
	cs.telemetryMu.Lock()
	cs.bitrateMbps = 0
	cs.telemetryMu.Unlock()
	if cs.videoDecodeStalled(t0.Add(2100 * time.Millisecond)) {
		t.Fatal("videoDecodeStalled must be false for an idle desktop with no inbound bytes")
	}
	// Waiting for a keyframe is a real stall once it has lasted the grace window.
	cs.videoWaitingKeyframe.Store(true)
	cs.videoWaitingKeyframeSince.Store(t0.Add(-3 * time.Second).UnixNano())
	if !cs.videoDecodeStalled(t0.Add(100 * time.Millisecond)) {
		t.Fatal("videoDecodeStalled must be true while the assembler waits for a keyframe")
	}
	// A fresh keyframe wait is not a stall (decoder restarts do this).
	cs.videoWaitingKeyframeSince.Store(t0.UnixNano())
	if cs.videoDecodeStalled(t0.Add(100 * time.Millisecond)) {
		t.Fatal("a keyframe wait shorter than the grace window must not report a stall")
	}
}

func TestVideoPresentRearmBreaksStuckRedrawQueuedLatch(t *testing.T) {
	var invalidates atomic.Int32
	cs := &controllerSession{
		videoFree: make(chan []byte, 4),
	}
	cs.activeTab.Store(true)
	cs.videoPresent.invalidateFn = func() { invalidates.Add(1) }

	frame := &decodedVideoFrame{
		rgba: image.NewRGBA(image.Rect(0, 0, 16, 16)),
	}
	cs.stageVideoFrame(frame, "", nil)
	if got := invalidates.Load(); got != 1 {
		t.Fatalf("initial stageVideoFrame invalidates = %d, want 1", got)
	}
	// Staging a replacement while redrawQueued is latched does not re-invalidate by itself.
	cs.stageVideoFrame(&decodedVideoFrame{rgba: image.NewRGBA(image.Rect(0, 0, 16, 16))}, "", nil)
	if got := invalidates.Load(); got != 1 {
		t.Fatalf("latched second stageVideoFrame invalidates = %d, want 1", got)
	}

	var rearm videoPresentRearm
	defer rearm.stop()
	rearm.ensureArmed()

	// Before backoff elapses, onFire must not force a redraw.
	if forced := rearm.onFire(cs, time.Now().Add(20*time.Millisecond), nil); forced {
		t.Fatal("onFire forced redraw before videoPresentRearmAfter elapsed")
	}
	// Once age >= backoff, onFire clears redrawQueued and forces a fresh invalidate with exponential backoff.
	if forced := rearm.onFire(cs, time.Now().Add(videoPresentRearmAfter+10*time.Millisecond), nil); !forced {
		t.Fatal("onFire did not force redraw for stale staged frame")
	}
	if got := invalidates.Load(); got != 2 {
		t.Fatalf("invalidates after rearm = %d, want 2", got)
	}
	if rearm.backoff != videoPresentRearmAfter*2 {
		t.Fatalf("backoff = %v, want %v", rearm.backoff, videoPresentRearmAfter*2)
	}

	// Once consumed, onFire disarms and resets backoff.
	cs.clearVideoPresentFrames()
	if forced := rearm.onFire(cs, time.Now().Add(time.Second), nil); forced || rearm.backoff != 0 {
		t.Fatalf("after consume: forced=%v backoff=%v, want false & 0", forced, rearm.backoff)
	}
}

func TestShouldPublishVideoFPSReportRecoversFastFromZeroFPS(t *testing.T) {
	// Normal stream waits for full 1s window.
	if shouldPublishVideoFPSReport(300*time.Millisecond, true, 60, 18) {
		t.Fatal("normal non-zero FPS stream should wait for 1s reporting window")
	}
	if !shouldPublishVideoFPSReport(time.Second, true, 60, 60) {
		t.Fatal("1s elapsed must publish report")
	}
	// Stream currently showing 0 fps recovers promptly at 250ms once frames actually present.
	if shouldPublishVideoFPSReport(100*time.Millisecond, true, 0, 6) {
		t.Fatal("should not publish noisy recovery report before 250ms")
	}
	if shouldPublishVideoFPSReport(300*time.Millisecond, true, 0, 0) {
		t.Fatal("should not trigger fast recovery when renderedDelta is still 0")
	}
	if !shouldPublishVideoFPSReport(250*time.Millisecond, true, 0, 15) {
		t.Fatal("0fps recovery with rendered frames must publish promptly at 250ms")
	}
}

func TestHasMoreVideoFramesToDrawBridgesPacerQueueWithoutIdleSpin(t *testing.T) {
	cs := &controllerSession{}
	// Idle: neither pending nor queued -> strictly false (L-073 zero idle AnimationFrame spin).
	if cs.hasMoreVideoFramesToDraw() {
		t.Fatal("idle session must not request AnimationFrame")
	}
	// Frame already queued in videoDisplayLoop pacer while pending was just consumed -> true for 120Hz VSync continuity.
	cs.videoPresent.queuedCount.Store(1)
	if !cs.hasMoreVideoFramesToDraw() {
		t.Fatal("queued pacer frame must keep next VSync AnimationFrame scheduled")
	}
	cs.videoPresent.queuedCount.Store(0)
	if cs.hasMoreVideoFramesToDraw() {
		t.Fatal("clearing queuedCount with nil pending must return false immediately")
	}
}
