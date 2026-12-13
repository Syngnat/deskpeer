package main

import (
	"testing"
	"time"
)

// Guard the jitter protection that fixed the 0-1 fps field regression
// (34.3 ms RTT + 39.26 ms jitter used to be cut below 108.6 ms).
func TestReorderTimeoutKeepsJitterGuardAndColdStartFloor(t *testing.T) {
	const dangerous = 108_600 * time.Microsecond
	got := videoReorderTimeoutForNetwork(false, 34_300*time.Microsecond, 39_260*time.Microsecond)
	if got <= dangerous {
		t.Fatalf("(rtt=34.3ms, jitter=39.26ms) = %s, must stay above %s to keep NACK recovery", got, dangerous)
	}

	const floor = 140 * time.Millisecond
	if got := videoReorderTimeoutForPathColdStart(false, true, true, 5*time.Millisecond, 0); got != floor {
		t.Fatalf("WAN cold-start floor = %s, want %s", got, floor)
	}
	if got := videoReorderTimeoutForPathColdStart(false, true, false, 5*time.Millisecond, 0); got != 50*time.Millisecond {
		t.Fatalf("post-cold-start P2P timeout = %s, want 50ms", got)
	}
}

func TestPlayoutBurstPacingHoldsDepth2Until75PctInterval(t *testing.T) {
	frame := func(tag byte) *decodedVideoFrame { return &decodedVideoFrame{buffer: []byte{tag}} }
	interval := playoutFrameInterval(60)
	t0 := time.Unix(1_700_000_000, 0)

	p := &videoPlayoutPacer{}
	p.push(frame(1))
	p.pop(t0) // establishes lastPresentedAt = t0
	p.push(frame(2))
	p.push(frame(3)) // depth 2

	half := t0.Add(interval/2 + time.Millisecond)
	if ready, wait := p.nextAction(half, 60, false); ready || wait <= 0 {
		t.Fatalf("depth-2 at half interval = (ready=%v, wait=%s), want to keep pacing", ready, wait)
	}
	atPace := t0.Add(interval * time.Duration(videoPlayoutBurstPacePct) / 100)
	if ready, wait := p.nextAction(atPace, 60, false); !ready || wait != 0 {
		t.Fatalf("depth-2 at 75%% interval = (ready=%v, wait=%s), want ready", ready, wait)
	}
}
