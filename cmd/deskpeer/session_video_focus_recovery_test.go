package main

import (
	"image"
	"testing"
	"time"
)

func TestVideoReorderTimeoutWhileUnfocusedAndStalled(t *testing.T) {
	rtt := 30700 * time.Microsecond
	jitter := 8990 * time.Microsecond
	healthy := videoReorderTimeoutForNetwork(false, rtt, jitter)

	if got := videoReorderTimeoutForFocus(healthy, true, false, rtt, jitter); got != healthy {
		t.Fatalf("focused reorder timeout = %v, want unchanged healthy %v", got, healthy)
	}
	unfocused := videoReorderTimeoutForFocus(healthy, false, false, rtt, jitter)
	if unfocused < 250*time.Millisecond || unfocused > 400*time.Millisecond {
		t.Fatalf("unfocused reorder timeout = %v, want within [250ms, 400ms]", unfocused)
	}
	stalled := videoReorderTimeoutWhileStalled(false, rtt, jitter)
	if stalled < 250*time.Millisecond || stalled > 400*time.Millisecond {
		t.Fatalf("stalled P2P reorder timeout = %v, want within [250ms, 400ms]", stalled)
	}
}

func TestOnSessionWindowFocusTriggersRedrawAndKeyframePLI(t *testing.T) {
	invalidates := 0
	cs := &controllerSession{
		videoFree: make(chan []byte, 4),
	}
	cs.activeTab.Store(true)
	cs.videoPresent.invalidateFn = func() {
		invalidates++
	}

	// Stage a frame while unfocused so redrawQueued stays latched (invalidateCount == 1).
	cs.stageVideoFrame(&decodedVideoFrame{rgba: image.NewRGBA(image.Rect(0, 0, 16, 16))}, "", nil)
	if invalidates != 1 {
		t.Fatalf("initial stageVideoFrame invalidates = %d, want 1", invalidates)
	}
	cs.videoWaitingKeyframe.Store(true)

	pliCount := 0
	cs.nudgeVideoOnFocusWith(func() { pliCount++ })
	if invalidates != 2 {
		t.Fatalf("nudgeVideoOnFocusWith invalidates = %d, want 2 (immediate redraw)", invalidates)
	}
	if pliCount != 1 {
		t.Fatalf("nudgeVideoOnFocusWith pliCount = %d, want 1", pliCount)
	}

	// When not waiting for keyframe and no pending frames, no spurious redraw or PLI.
	cs.clearVideoPresentFrames()
	cs.videoWaitingKeyframe.Store(false)
	pliCount = 0
	invalidates = 0
	cs.nudgeVideoOnFocusWith(func() { pliCount++ })
	if invalidates != 0 {
		t.Fatalf("idle nudgeVideoOnFocusWith invalidates = %d, want 0", invalidates)
	}
	if pliCount != 0 {
		t.Fatalf("idle nudgeVideoOnFocusWith pliCount = %d, want 0", pliCount)
	}
}
