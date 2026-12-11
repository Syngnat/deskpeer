package main

import (
	"testing"
	"time"
)

// P0: the stage timings must add up and must not invent values out of order
// (a teardown resetting the marks can never produce a multi-second sample).
func TestVideoPipelineTimingsRecordsEachHop(t *testing.T) {
	var tm videoPipelineTimings
	t0 := time.Unix(1_700_000_000, 0)

	tm.markArrive(t0)
	tm.markDecode(t0.Add(8 * time.Millisecond))
	tm.markStage(t0.Add(11 * time.Millisecond))
	tm.markDisplay(t0.Add(20 * time.Millisecond))

	snap := tm.snapshot()
	if snap.Samples != 1 {
		t.Fatalf("samples = %d, want 1", snap.Samples)
	}
	if snap.DecodeMs != 8 {
		t.Errorf("decode = %v, want 8", snap.DecodeMs)
	}
	if snap.StageMs != 3 {
		t.Errorf("stage = %v, want 3", snap.StageMs)
	}
	if snap.DisplayMs != 9 {
		t.Errorf("display = %v, want 9", snap.DisplayMs)
	}
	if snap.FrameToDisplayMs != 20 {
		t.Errorf("frame->display = %v, want 20 (sum of the three hops)", snap.FrameToDisplayMs)
	}

	// A reset (codec switch / reconnect) must drop in-flight marks so the next
	// frame never reports a bogus multi-second hop.
	tm.reset()
	tm.markDecode(t0.Add(time.Minute))
	if got := tm.snapshot().DecodeMs; got != 8 {
		t.Errorf("decode after reset = %v, want the previous EMA (no new bogus sample)", got)
	}
}

// p95 must track the tail rather than the mean: that is the whole point of
// showing it next to the average, because one 300 ms hitch reads as "laggy"
// while barely moving the mean.
func TestPipelineTimingP95TracksTail(t *testing.T) {
	var ring timingRing
	var ewma float64
	for i := 0; i < 19; i++ {
		ewma = ring.push(ewma, 5)
	}
	ewma = ring.push(ewma, 300)
	if p := ring.p95(ewma); p < 100 {
		t.Fatalf("p95 = %v, want the 300 ms outlier in the tail", p)
	}
	if ewma >= 100 {
		t.Fatalf("EMA = %v, want the single spike smoothed below 100", ewma)
	}
}

// TestTimingRingSteadyStateZeroAlloc guards the round-1 perf fix: once the ring
// is full, pushing samples must not allocate (the old append+reslice ring
// reallocated every videoTimingSampleWindow frames on the per-frame hot path).
func TestTimingRingSteadyStateZeroAlloc(t *testing.T) {
	var ring timingRing
	ewma := 0.0
	for i := 0; i < videoTimingSampleWindow+10; i++ {
		ewma = ring.push(ewma, float64(i))
	}
	allocs := testing.AllocsPerRun(1000, func() {
		ewma = ring.push(ewma, 1.5)
	})
	if allocs != 0 {
		t.Fatalf("steady-state timingRing.push allocated %v times per run, want 0", allocs)
	}
	if ring.n != videoTimingSampleWindow {
		t.Fatalf("ring.n = %d, want %d", ring.n, videoTimingSampleWindow)
	}
}
