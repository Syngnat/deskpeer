package main

import (
	"testing"
	"time"
)

// P1 regression guard (2026-12-11 field report).
//
// The first version of damage-driven capture only kept an interval/3 floor. On a
// 240 Hz panel the display delivers damage every ~4.17 ms, which is under the
// 5.56 ms floor at 60 fps, so the pump could feed the encoder ~180 fps for a
// 60 fps target. Low latency must therefore skip the phase gate but NEVER exceed
// one target frame interval.
func TestRawFramePacerDamageDrivenNeverExceedsTargetRate(t *testing.T) {
	interval := time.Second / 60 // 16.67 ms; the defective floor was 5.56 ms
	t0 := time.Unix(1_700_000_000, 0)

	fast := newRawFramePacer(interval)
	fast.damageDriven = true
	fast.markEmitted(t0)

	// A 240 Hz display delivers a new frame every ~4.17 ms. None of those may be
	// emitted before roughly one target interval has elapsed.
	for _, at := range []time.Duration{
		4 * time.Millisecond,
		8 * time.Millisecond,
		12 * time.Millisecond,
		interval / 3, // 5.56 ms: the old floor must NOT be enough
	} {
		if fast.shouldEmit(t0.Add(at), true) {
			t.Fatalf("damage-driven pacer emitted at +%s, under one %s target interval; a 240 Hz panel would over-feed the encoder", at, interval)
		}
	}

	slack := min(2*time.Millisecond, interval/8)
	readyAt := t0.Add(interval - slack)
	if !fast.shouldEmit(readyAt, true) {
		t.Fatalf("damage-driven pacer must emit at one target interval (%s)", readyAt.Sub(t0))
	}
	if wait := fast.waitUntilReady(readyAt); wait != 0 {
		t.Fatalf("waitUntilReady at one interval = %s, want 0", wait)
	}
}

// The balanced (default) path must be untouched: the 70-88% gate still holds.
func TestRawFramePacerBalancedGateUnchanged(t *testing.T) {
	interval := time.Second / 60
	t0 := time.Unix(1_700_000_000, 0)

	p := newRawFramePacer(interval)
	p.markEmitted(t0)
	if p.shouldEmit(t0.Add(6*time.Millisecond), true) {
		t.Fatal("balanced pacer must hold a fresh frame that early")
	}
	if !p.shouldEmit(p.minReadyAt(), true) {
		t.Fatal("balanced pacer must emit at its minReadyAt gate")
	}
}

// The low-latency capture flag travels as a context value so every backend keeps
// its signature; absent must mean "balanced".
func TestLowLatencyCaptureContextFlag(t *testing.T) {
	ctx := withLowLatencyCapture(t.Context(), false)
	if lowLatencyCaptureRequested(ctx) {
		t.Fatal("disabled flag must not request low-latency capture")
	}
	ctx = withLowLatencyCapture(t.Context(), true)
	if !lowLatencyCaptureRequested(ctx) {
		t.Fatal("enabled flag must request low-latency capture")
	}
	if lowLatencyCaptureRequested(t.Context()) {
		t.Fatal("a plain context must default to balanced capture")
	}
}
