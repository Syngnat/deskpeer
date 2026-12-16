package agentapp

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

// TestPLIStormSkipStillAppliesScaleAfterCooldown proves the 2026-12-11 P2P 0 fps
// loop fix: when a PLI storm is detected inside rtcpSoftwareKeyframeRestartCooldown,
// requestKeyframe deliberately skips the software-encoder restart (restart storms
// deepen the freeze), but the stepped-down videoBitrateScale MUST still be applied
// afterwards via a trailing reconfigure.
//
// Old code only CAS'd the scale and returned, so a software encoder (which can only
// change bitrate by restarting) kept flooding the congested P2P uplink at the old
// bitrate forever: field evidence was PLI storms every ~8.75s and a permanent 0 fps
// on the controller while TURN at the same 24.88 Mbps was smooth. This test only
// uses identifiers that exist on the base commit (the skip window is exercised via
// the lastSoftwareKeyframeAt age, not by mutating the const), so on base it
// compiles and FAILS at the final wait: no reconfigure is ever signalled.
func TestPLIStormSkipStillAppliesScaleAfterCooldown(t *testing.T) {
	// Only the gate cooldown (already a var on base) is shrunk.
	prevBitrate := rtcpSoftwareBitrateRestartCooldown
	rtcpSoftwareBitrateRestartCooldown = 40 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareBitrateRestartCooldown = prevBitrate })

	videoCodecSupportMu.Lock()
	prevLoaded := videoCodecSupportLoaded
	prevData := videoCodecSupportData
	prevNeg := videoCodecSupportNegUntil
	videoCodecSupportLoaded = true
	videoCodecSupportNegUntil = time.Time{}
	videoCodecSupportData = videoCodecSupport{
		codecs:   []protocol.VideoCodec{protocol.VideoCodecVP9},
		encoders: map[protocol.VideoCodec]string{protocol.VideoCodecVP9: "libvpx-vp9"},
		encoderCandidates: map[protocol.VideoCodec][]string{
			protocol.VideoCodecVP9: {"libvpx-vp9"},
		},
	}
	videoCodecSupportMu.Unlock()
	t.Cleanup(func() {
		videoCodecSupportMu.Lock()
		videoCodecSupportLoaded = prevLoaded
		videoCodecSupportData = prevData
		videoCodecSupportNegUntil = prevNeg
		videoCodecSupportMu.Unlock()
	})

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 8),
	}
	s.setVideoCodec(protocol.VideoCodecVP9)
	s.videoBitrateScale.Store(100)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	s.videoSettings.Store(&protocol.VideoSettings{
		Width:             1920,
		Height:            1080,
		FPS:               60,
		Codec:             protocol.VideoCodecVP9,
		ChromaSubsampling: protocol.ChromaSubsampling444,
		MaxBitrateKbps:    100_000,
	})
	// NACK masks late losses, so RTCP ReceiverReport reports 0% loss; only the
	// PLI-storm path can step the scale down in that scenario.
	s.adjustVideoBitrate(0)

	storm := func(age time.Duration) (restarted bool) {
		s.pliMu.Lock()
		s.lastPLIRecovery = time.Now().Add(-(rtcpPLIStormRecoveryBackoff + time.Second))
		if age > 0 {
			s.lastSoftwareKeyframeAt = time.Now().Add(-age)
		}
		s.pliMu.Unlock()
		for i := 0; i < rtcpPLIStormThreshold; i++ {
			s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
			s.requestKeyframe()
		}
		select {
		case <-s.videoChanged:
			return true
		default:
			return false
		}
	}

	// Storm #1: no prior software keyframe restart, so the restart is allowed and
	// records lastSoftwareKeyframeAt.
	if !storm(0) {
		t.Fatal("first software PLI storm must request the encoder restart for a keyframe")
	}
	if got := int(s.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("scale after 1st zero-loss PLI storm = %d, want 100", got)
	}

	// Storm #2 with the last keyframe restart 19s ago (< 20s skip window): the
	// restart must be skipped...
	if storm(rtcpSoftwareKeyframeRestartCooldown - time.Second) {
		t.Fatal("second software PLI storm inside the restart cooldown restarted the encoder (0 fps loop)")
	}
	// ...but the scale step-down must have been stored...
	scaleAfter := int(s.videoBitrateScale.Load())
	if scaleAfter >= 100 {
		t.Fatalf("scale after repeated PLI storms = %d, want a step-down below 100", scaleAfter)
	}
	// ...and a trailing reconfigure applying it must arrive once the skip window
	// expires (here: ~1s). On base code this wait times out because the downgrade
	// is stored but never requested -> encoder stuck at the old bitrate -> the
	// PLI storm / 0 fps loop never ends.
	select {
	case <-s.videoChanged:
	case <-time.After(3 * time.Second):
		t.Fatalf("PLI-storm scale step-down (scale=%d) was never applied after the skip window: software encoder stuck at the old bitrate -> PLI storm / 0 fps loop", scaleAfter)
	}
}

// TestFlushSoftwareBitrateReconfigureNeverDropsSuppressedScale guards the L-104
// trailing-merge contract of the coalesced software-bitrate restart: when the armed
// trailing flush fires while the gate cooldown is busy again, the flush must
// re-arm for the new deadline instead of dropping the pending scale change.
//
// Deterministic scenario: defer one change with a short gate cooldown (arms a
// flush at the deadline), then move the gate's last-restart forward via admit so
// the armed flush finds the gate busy when it fires. Base code returns without
// rescheduling there (no further signal); fixed code re-arms and applies the
// scale at the new deadline. The gate var is only mutated before any timer is
// armed, so this stays race-clean.
func TestFlushSoftwareBitrateReconfigureNeverDropsSuppressedScale(t *testing.T) {
	prev := rtcpSoftwareBitrateRestartCooldown
	rtcpSoftwareBitrateRestartCooldown = 100 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareBitrateRestartCooldown = prev })

	s := &liveSession{videoChanged: make(chan struct{}, 8)}
	s.videoBitrateScale.Store(70)

	// t0: first change applies immediately and starts the cooldown.
	s.requestBitrateChangeReconfigure()
	select {
	case <-s.videoChanged:
	case <-time.After(time.Second):
		t.Fatal("first bitrate change was deferred; it must apply immediately")
	}
	// Inside the cooldown: deferred, trailing flush armed for ~t0+100ms.
	s.requestBitrateChangeReconfigure()
	select {
	case <-s.videoChanged:
		t.Fatal("second change restarted inside the cooldown")
	case <-time.After(30 * time.Millisecond):
	}
	// Move the gate's last-restart forward (as if another restart landed at
	// ~t0+150ms) so the flush armed at ~t0+100ms finds the gate busy again.
	s.softwareBitrateGate.admit(time.Now().Add(150*time.Millisecond), rtcpSoftwareBitrateRestartCooldown)
	// Base code: that flush sees !applyNow and returns without rescheduling ->
	// the suppressed scale change is dropped and no further signal ever comes.
	// Fixed code: the flush re-arms and applies the scale at the new deadline.
	select {
	case <-s.videoChanged:
	case <-time.After(3 * time.Second):
		t.Fatal("suppressed software bitrate change was dropped instead of re-armed at the cooldown deadline (L-104)")
	}
}
