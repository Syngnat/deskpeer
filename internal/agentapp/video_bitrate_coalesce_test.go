package agentapp

import (
	"testing"
	"time"
)

// disableSoftwareBitrateRestartGate turns the software-encoder restart pacing off
// for tests that assert the ABR decision itself (step size, cooldown, ceiling).
// Those tests exercise a stream with no native encoder, so the gate would
// otherwise coalesce their consecutive steps into one trailing restart and hide
// the reconfigure they check for. The gate's own behaviour is covered by
// TestSoftwareBitrateRestartCoalescesInsideCooldownAndStillApplies.
func disableSoftwareBitrateRestartGate(t *testing.T) {
	t.Helper()
	prev := rtcpSoftwareBitrateRestartCooldown
	rtcpSoftwareBitrateRestartCooldown = 0
	t.Cleanup(func() { rtcpSoftwareBitrateRestartCooldown = prev })
}

// TestSoftwareBitrateRestartCoalescesInsideCooldownAndStillApplies proves the
// trailing-edge contract that a naive "skip the restart" throttle got wrong:
// a burst of ABR steps inside the cooldown must produce exactly one restart, and
// that restart must land after the cooldown and carry the final bitrate.
//
// Deferring without converging would leave the encoder at the old (too high)
// bitrate forever, which is worse than the restart storm it replaced.
func TestSoftwareBitrateRestartCoalescesInsideCooldownAndStillApplies(t *testing.T) {
	prevCooldown := rtcpSoftwareBitrateRestartCooldown
	rtcpSoftwareBitrateRestartCooldown = 40 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareBitrateRestartCooldown = prevCooldown })

	s := &liveSession{videoChanged: make(chan struct{}, 8)}
	s.videoBitrateScale.Store(100)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())

	// First change has no prior restart on record: it must apply immediately.
	s.requestBitrateChangeReconfigure()
	select {
	case <-s.videoChanged:
	case <-time.After(time.Second):
		t.Fatal("first bitrate change was deferred; it must restart immediately")
	}

	// A second change inside the cooldown must NOT restart right away.
	s.requestBitrateChangeReconfigure()
	select {
	case <-s.videoChanged:
		t.Fatal("second bitrate change restarted the software encoder inside the cooldown")
	case <-time.After(15 * time.Millisecond):
	}

	// ...and must still be applied once the cooldown expires (trailing edge).
	select {
	case <-s.videoChanged:
	case <-time.After(2 * time.Second):
		t.Fatal("coalesced bitrate change never applied after the cooldown (encoder stuck at the old bitrate)")
	}

	// A burst of further steps inside one window must collapse into exactly one
	// trailing restart rather than one per step.
	for i := 0; i < 20; i++ {
		s.requestBitrateChangeReconfigure()
	}
	select {
	case <-s.videoChanged:
	case <-time.After(2 * time.Second):
		t.Fatal("coalesced restart never fired for the burst")
	}
	// After that trailing restart the gate is closed again for one cooldown and
	// no new timer is pending, so a second restart here would mean the burst
	// restarted per step instead of once.
	select {
	case <-s.videoChanged:
		t.Fatal("burst of steps restarted the software encoder more than once inside a single cooldown window")
	case <-time.After(150 * time.Millisecond):
	}
}
