package main

import (
	"testing"
	"time"

	"github.com/pion/rtp"
	"syngnat.top/deskpeer/internal/protocol"
)

// TestVideoReorderTimeoutWhileStalledWidensWindow guards the controller-side half
// of the 2026-12-11 P2P 0 fps fix: while the assembler is already waiting for a
// keyframe, the reorder window must widen well beyond the healthy-path value so
// late NACK/FEC-recovered packets can still complete the in-progress keyframe AU
// instead of the gap flush killing it.
func TestVideoReorderTimeoutWhileStalledWidensWindow(t *testing.T) {
	// Field case: P2P Direct srflx pair, RTT 36.9ms, jitter 10.34ms.
	rtt := 36900 * time.Microsecond
	jitter := 10340 * time.Microsecond
	healthy := videoReorderTimeoutForNetwork(false, rtt, jitter) // ~114ms
	stalled := videoReorderTimeoutWhileStalled(false, rtt, jitter)
	if stalled <= healthy {
		t.Fatalf("stalled P2P reorder timeout = %v, must widen beyond healthy %v", stalled, healthy)
	}
	// Sanity: stalled window stays bounded.
	if got := videoReorderTimeoutWhileStalled(false, 5*time.Second, 5*time.Second); got > 400*time.Millisecond {
		t.Fatalf("stalled P2P reorder timeout = %v, want <= 400ms cap", got)
	}
	if got := videoReorderTimeoutWhileStalled(false, 0, 0); got < 150*time.Millisecond {
		t.Fatalf("stalled P2P reorder timeout with unknown RTT = %v, want >= 150ms floor", got)
	}
	// Relay stalled window widens too but stays capped.
	relayHealthy := videoReorderTimeoutForNetwork(true, rtt, jitter)
	relayStalled := videoReorderTimeoutWhileStalled(true, rtt, jitter)
	if relayStalled < relayHealthy || relayStalled > 400*time.Millisecond {
		t.Fatalf("stalled relay reorder timeout = %v (healthy %v), want within [healthy, 400ms]", relayStalled, relayHealthy)
	}
}

// TestShouldRequestPLIOnGapOnlyOnTransitionIntoWaiting guards the PLI-storm
// feedback-loop fix: gap-driven PLIs must fire when the assembler ENTERS
// waiting-for-keyframe (or on decoder queue overflow), but not on every
// repeated gap while already waiting — the 2s periodic watchdog PLI already
// covers recovery, and extra PLIs only trip the agent's 3-in-8s storm detector
// (field 2026-12-11: storm every ~8.75s).
func TestShouldRequestPLIOnGapOnlyOnTransitionIntoWaiting(t *testing.T) {
	if !shouldRequestPLIOnGap(false, true, false) {
		t.Fatal("transition into waitingForKeyframe must fire PLI")
	}
	if shouldRequestPLIOnGap(true, true, false) {
		t.Fatal("repeated gap while already waiting for a keyframe must not fire another gap PLI (periodic watchdog covers it)")
	}
	if !shouldRequestPLIOnGap(true, true, true) {
		t.Fatal("decoder queue overflow must always fire PLI")
	}
	if shouldRequestPLIOnGap(false, false, false) {
		t.Fatal("healthy path must not fire PLI")
	}
}

// TestRTPFrameAssemblerGapLatchFeedsPLISuppression drives the real assembler
// through the field sequence (keyframe AU killed by a gap, then more gaps while
// waiting) and asserts the predicate used by writePackets fires PLI exactly on the
// transition into waiting, not on later gaps — the 2026-12-11 PLI-storm feedback.
func TestRTPFrameAssemblerGapLatchFeedsPLISuppression(t *testing.T) {
	assembler := newRTPFrameAssembler(protocol.VideoCodecVP8)
	write := func([]*rtp.Packet) error { return nil }
	key := func(seq uint16, ts uint32) *rtp.Packet {
		return &rtp.Packet{Header: rtp.Header{SequenceNumber: seq, Timestamp: ts, Marker: true}, Payload: []byte{0x10, 0x00}}
	}
	pStart := func(seq uint16, ts uint32) *rtp.Packet {
		return &rtp.Packet{Header: rtp.Header{SequenceNumber: seq, Timestamp: ts, Marker: true}, Payload: []byte{0x10, 0x01}}
	}

	if !assembler.pushBatch([]*rtp.Packet{key(1, 1000)}, false, write) || assembler.waitingForKeyframe() {
		t.Fatal("expected assembler active after initial keyframe")
	}
	// Gap kills the in-progress frame and latches waiting: PLI must fire here.
	wasWaiting := assembler.waitingForKeyframe()
	assembler.pushBatch([]*rtp.Packet{pStart(3, 2000)}, true, write)
	if !shouldRequestPLIOnGap(wasWaiting, assembler.waitingForKeyframe(), false) {
		t.Fatal("gap transitioning into waitingForKeyframe must fire PLI")
	}
	// Further gaps while already waiting must NOT fire extra gap PLIs.
	wasWaiting = assembler.waitingForKeyframe()
	assembler.pushBatch([]*rtp.Packet{pStart(5, 3000)}, true, write)
	if shouldRequestPLIOnGap(wasWaiting, assembler.waitingForKeyframe(), false) {
		t.Fatal("gap while already waiting for a keyframe must not fire another PLI (storm feedback)")
	}
}
