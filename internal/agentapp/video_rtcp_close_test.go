package agentapp

import (
	"testing"
	"time"
)

// TestLiveSessionCloseStopsPendingBitrateTimers guards the round-2 lifecycle fix:
// the PLI-storm trailing apply timer (scheduleSoftwareBitrateApply) and the
// coalesced software bitrate restart gate timer must both be disarmed by
// liveSession.close, so no reconfigure signal is emitted into a dead session.
func TestLiveSessionCloseStopsPendingBitrateTimers(t *testing.T) {
	prev := rtcpSoftwareBitrateRestartCooldown
	rtcpSoftwareBitrateRestartCooldown = 50 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareBitrateRestartCooldown = prev })

	s := &liveSession{videoChanged: make(chan struct{}, 8), done: make(chan struct{})}
	s.videoBitrateScale.Store(70)

	// Arm the gate's trailing flush.
	s.requestBitrateChangeReconfigure() // applies immediately, starts cooldown
	select {
	case <-s.videoChanged:
	case <-time.After(time.Second):
		t.Fatal("first change must apply immediately")
	}
	s.requestBitrateChangeReconfigure() // deferred -> arms gate timer
	s.scheduleSoftwareBitrateApply(40 * time.Millisecond)

	s.close()

	// Drain anything already queued, then assert nothing more arrives after both
	// cooldowns would have expired.
	for {
		select {
		case <-s.videoChanged:
			continue
		default:
		}
		break
	}
	select {
	case <-s.videoChanged:
		t.Fatal("bitrate timer fired after liveSession.close (post-close reconfigure hazard)")
	case <-time.After(300 * time.Millisecond):
	}
	if s.scaleApplyTimer != nil {
		t.Fatal("scaleApplyTimer still armed after close")
	}
}
