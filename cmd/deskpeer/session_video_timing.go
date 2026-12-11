package main

import (
	"fmt"
	"sync"
	"time"
)

// videoPipelineTimings answers the question every latency investigation asks
// first: where did the milliseconds go? It samples three stages of the inbound
// path per frame:
//
//	arrive  -> decode: how long the decoder held the frame after its last RTP
//	                    packet was complete
//	decode  -> stage : how long the decoded frame waited for the video loop to
//	                    stage it for presentation
//	stage   -> display: how long it sat in videoPresent.pending before the UI
//	                    thread committed it in commitPendingVideoFrame
//
// Every stage keeps an exponential moving average plus a p95 over a short ring,
// which is enough to tell a capture-side stall (stage -> display spikes) from a
// decoder stall (arrive -> decode spikes) without instrumenting the agent.
// Percentiles, not means: a 60 fps stream with one 300 ms hiccup keeps a healthy
// mean while still feeling broken.
type videoPipelineTimings struct {
	mu sync.Mutex

	lastArriveAt time.Time
	lastDecodeAt time.Time
	lastStageAt  time.Time

	decodeSamples  []float64 // arrive -> decode, ms
	stageSamples   []float64 // decode -> stage, ms
	displaySamples []float64 // stage -> display, ms

	decodeEwma  float64
	stageEwma   float64
	displayEwma float64

	sampleCount int
	// fastPathSamples counts how many stage -> display samples were taken while
	// the GPU direct-present path was available. When the app falls back to the
	// UI-thread upload path (diagnostics drawer open, popovers, file drag) the
	// hop measures the slow path instead of the one users actually run with, so
	// the drawer must say so rather than present a contaminated number as truth.
	fastPathSamples int
	// fastPathProbe is pushed in by the presenter before each markDisplay.
	fastPathProbe bool
}

const videoTimingSampleWindow = 60

// VideoPipelineTimingSnapshot is the rendered, immutable view of the timings.
type VideoPipelineTimingSnapshot struct {
	DecodeMs            float64 // arrive -> decode, EMA
	DecodeP95Ms         float64
	StageMs             float64 // decode -> stage, EMA
	StageP95Ms          float64
	DisplayMs           float64 // stage -> display, EMA
	DisplayP95Ms        float64
	FrameToDisplayMs    float64 // arrive -> display, summed EMA
	FrameToDisplayP95Ms float64
	Samples             int
	// FastPathSamples counts how many display samples saw the GPU direct path
	// available. UIThreadOnly is true when none did, which means the displayed
	// figures describe the fallback path, not the normal one.
	FastPathSamples int
	UIThreadOnly    bool
}

func (t *videoPipelineTimings) markArrive(now time.Time) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.lastArriveAt = now
	t.mu.Unlock()
}

func (t *videoPipelineTimings) markDecode(now time.Time) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.lastDecodeAt = now
	if !t.lastArriveAt.IsZero() {
		t.decodeEwma = pushTimingSample(&t.decodeSamples, t.decodeEwma, msBetween(t.lastArriveAt, now))
		t.lastArriveAt = time.Time{}
	}
	t.mu.Unlock()
}

func (t *videoPipelineTimings) markStage(now time.Time) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.lastStageAt = now
	if !t.lastDecodeAt.IsZero() {
		t.stageEwma = pushTimingSample(&t.stageSamples, t.stageEwma, msBetween(t.lastDecodeAt, now))
		t.lastDecodeAt = time.Time{}
	}
	t.mu.Unlock()
}

// setFastPathProbe records whether the GPU direct-present path was available for
// the frame about to be committed. The presenter bridge reports false whenever
// the video stage is occluded (diagnostics drawer, popovers, file drag), which is
// exactly when the measurement must be labelled as a UI-thread fallback sample.
type fastPathProbeSetter interface{ setFastPathProbe(bool) }

func (t *videoPipelineTimings) setFastPathProbe(available bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.fastPathProbe = available
	t.mu.Unlock()
}

func (t *videoPipelineTimings) markDisplay(now time.Time) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if !t.lastStageAt.IsZero() {
		t.displayEwma = pushTimingSample(&t.displaySamples, t.displayEwma, msBetween(t.lastStageAt, now))
		t.lastStageAt = time.Time{}
		if t.fastPathProbe {
			t.fastPathSamples++
		}
	}
	t.sampleCount++
	t.mu.Unlock()
}

func (t *videoPipelineTimings) snapshot() VideoPipelineTimingSnapshot {
	if t == nil {
		return VideoPipelineTimingSnapshot{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	out := VideoPipelineTimingSnapshot{
		DecodeMs:        t.decodeEwma,
		DecodeP95Ms:     p95Timing(&t.decodeSamples, t.decodeEwma),
		StageMs:         t.stageEwma,
		StageP95Ms:      p95Timing(&t.stageSamples, t.stageEwma),
		DisplayMs:       t.displayEwma,
		DisplayP95Ms:    p95Timing(&t.displaySamples, t.displayEwma),
		Samples:         t.sampleCount,
		FastPathSamples: t.fastPathSamples,
		UIThreadOnly:    t.sampleCount > 0 && t.fastPathSamples == 0,
	}
	// End to end is the sum of the three stage means: each stage only records a
	// sample when the previous mark existed, so the sum is the honest path total.
	out.FrameToDisplayMs = out.DecodeMs + out.StageMs + out.DisplayMs
	out.FrameToDisplayP95Ms = out.DecodeP95Ms + out.StageP95Ms + out.DisplayP95Ms
	return out
}

// reset drops in-flight marks so a codec switch or reconnect never reports a
// bogus multi-second "stage" that was really a teardown.
func (t *videoPipelineTimings) reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.lastArriveAt, t.lastDecodeAt, t.lastStageAt = time.Time{}, time.Time{}, time.Time{}
	t.mu.Unlock()
}

func msBetween(from, to time.Time) float64 {
	if from.IsZero() || to.Before(from) {
		return 0
	}
	return float64(to.Sub(from).Microseconds()) / 1000.0
}

// pushTimingSample appends v to ring (capped at videoTimingSampleWindow) and
// returns the updated EMA with a 0.2 weight on the new sample, so one spike
// shows up immediately but does not dominate the reading.
func pushTimingSample(ring *[]float64, ewma float64, v float64) float64 {
	if v < 0 {
		v = 0
	}
	*ring = append(*ring, v)
	if len(*ring) > videoTimingSampleWindow {
		*ring = (*ring)[len(*ring)-videoTimingSampleWindow:]
	}
	if ewma == 0 {
		return v
	}
	return ewma*0.8 + v*0.2
}

func p95Timing(ring *[]float64, fallback float64) float64 {
	n := len(*ring)
	if n == 0 {
		return fallback
	}
	sorted := make([]float64, n)
	copy(sorted, *ring)
	// Insertion sort: n <= 60, and this runs at most once per repaint.
	for i := 1; i < n; i++ {
		for j := i; j > 0 && sorted[j] < sorted[j-1]; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	idx := (n*95 + 99) / 100
	if idx >= n {
		idx = n - 1
	}
	return sorted[idx]
}

// formatPipelineTiming renders one stage as "12.3 / 41 ms" (mean / p95) so the
// drawer shows both the typical value and the worst case users actually feel.
func formatPipelineTiming(mean, p95 float64) string {
	return fmt.Sprintf("%.1f / %.0f ms", mean, p95)
}
