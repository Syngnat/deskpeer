package main

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

// TestPLIStormSkipArmsKeyframeRescue guards the 2026-12-12 0 fps field report:
// inside rtcpSoftwareKeyframeRestartCooldown the storm branch skips the restart
// (good, restart storms are not the remedy) but the controller is still waiting
// for a keyframe and decodes nothing. The skip branch must arm a short rescue
// restart so a keyframe lands within seconds instead of up to 20s of 0 fps.
func TestPLIStormSkipArmsKeyframeRescue(t *testing.T) {
	prevRescue := rtcpSoftwareKeyframeRescueDelay
	rtcpSoftwareKeyframeRescueDelay = 40 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareKeyframeRescueDelay = prevRescue })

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
	s.adjustVideoBitrate(0)
	t.Cleanup(s.stopKeyframeRescueTimer)

	storm := func(age time.Duration) {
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
	}

	// Storm #1 records a fresh software keyframe restart.
	storm(0)
	select {
	case <-s.videoChanged:
	case <-time.After(time.Second):
		t.Fatal("first software PLI storm did not request the encoder restart")
	}
	// Drain any trailing apply armed by storm #1 so the next signal is the rescue.
	for {
		select {
		case <-s.videoChanged:
			continue
		default:
		}
		break
	}

	// Storm #2 lands inside the 20s keyframe cooldown: no immediate restart...
	storm(rtcpSoftwareKeyframeRestartCooldown - time.Second)
	select {
	case <-s.videoChanged:
		t.Fatal("storm inside the cooldown restarted the encoder immediately")
	case <-time.After(10 * time.Millisecond):
	}

	// ...but the rescue must restart the encoder shortly after, producing the
	// keyframe the controller is starving for.
	select {
	case <-s.videoChanged:
	case <-time.After(2 * time.Second):
		t.Fatal("keyframe rescue never restarted the software encoder: controller stays at 0 fps until the 20s cooldown ends")
	}
}

func TestPendingKeyframeFlushesNativeForceIDROnSettleExpiry(t *testing.T) {
	prevSettle := rtcpEncoderSettleWindow
	rtcpEncoderSettleWindow = 60 * time.Millisecond
	t.Cleanup(func() { rtcpEncoderSettleWindow = prevSettle })

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 4),
	}
	t.Cleanup(s.stopPendingKeyframeTimer)
	s.setVideoCodec(protocol.VideoCodecHEVC)
	enc := &fakeNativePLIEncoder{}
	s.nativeCtrl.setActive(enc, videoEncoderFingerprint{codec: protocol.VideoCodecHEVC, width: 1920, height: 1080, fps: 60}, 120, nil)

	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().UnixNano())

	// PLI arrives inside settle window: must defer rather than firing immediately.
	s.requestKeyframe()
	if got := enc.forceIDRCount.Load(); got != 0 {
		t.Fatalf("ForceIDR fired during settle window: count=%d, want 0", got)
	}
	if !s.pendingKeyframe.Load() {
		t.Fatal("expected pendingKeyframe=true while unsettled")
	}

	// Once settle expires, the deferred timer MUST fire ForceIDR automatically
	// without waiting for another controller PLI tick.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if enc.forceIDRCount.Load() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := enc.forceIDRCount.Load(); got != 1 {
		t.Fatalf("ForceIDR count after settle expiry = %d, want 1", got)
	}
	if s.pendingKeyframe.Load() {
		t.Fatal("pendingKeyframe should be cleared after deferred flush")
	}
}

func TestPendingKeyframeArmsSoftwareRescueOnFirstSettledPLI(t *testing.T) {
	prevRescue := rtcpSoftwareKeyframeRescueDelay
	rtcpSoftwareKeyframeRescueDelay = 40 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareKeyframeRescueDelay = prevRescue })

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 4),
	}
	t.Cleanup(s.stopKeyframeRescueTimer)
	t.Cleanup(s.stopPendingKeyframeTimer)
	s.setVideoCodec(protocol.VideoCodecAV1)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-500 * time.Millisecond).UnixNano())

	// Unsettled PLI sets pendingKeyframe.
	s.requestKeyframe()
	if !s.pendingKeyframe.Load() {
		t.Fatal("expected pendingKeyframe=true during settle window")
	}

	// First settled PLI consumes pendingKeyframe and arms rescue without waiting
	// for 3 settled PLIs, while keeping pliBurstCount == 1.
	s.videoFrameAt.Store(time.Now().Add(-5 * time.Second).UnixNano())
	s.requestKeyframe()
	if s.pendingKeyframe.Load() {
		t.Fatal("expected pendingKeyframe cleared on first settled PLI")
	}
	select {
	case <-s.videoChanged:
	case <-time.After(time.Second):
		t.Fatal("software rescue did not fire after consuming settle-window pendingKeyframe")
	}
}

func TestKeyframeRescueChecksStalePLIBeforeLoggingAndAllows2sPeriodicPLI(t *testing.T) {
	prevRescue := rtcpSoftwareKeyframeRescueDelay
	rtcpSoftwareKeyframeRescueDelay = 25 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareKeyframeRescueDelay = prevRescue })

	// 1) Stale PLI (> rtcpKeyframeRescuePLIMaxAge) must skip WITHOUT logging a warning.
	var staleBuf bytes.Buffer
	sStale := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(&staleBuf, nil))},
		videoChanged: make(chan struct{}, 4),
	}
	t.Cleanup(sStale.stopKeyframeRescueTimer)
	sStale.setVideoCodec(protocol.VideoCodecVP9)
	sStale.lastKeyframeRequest.Store(time.Now().Add(-(rtcpKeyframeRescuePLIMaxAge + time.Second)).UnixNano())
	sStale.armKeyframeRescue()
	select {
	case <-sStale.videoChanged:
		t.Fatal("stale PLI unexpectedly triggered keyframe rescue restart")
	case <-time.After(80 * time.Millisecond):
	}
	if strings.Contains(staleBuf.String(), "keyframe rescue") {
		t.Fatalf("stale PLI logged misleading rescue warning: %s", staleBuf.String())
	}

	// 2) A 2-second-old PLI (desktop periodic PLI cadence) must still qualify for rescue.
	var freshBuf bytes.Buffer
	sFresh := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(&freshBuf, nil))},
		videoChanged: make(chan struct{}, 4),
	}
	t.Cleanup(sFresh.stopKeyframeRescueTimer)
	sFresh.setVideoCodec(protocol.VideoCodecVP9)
	sFresh.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
	sFresh.armKeyframeRescue()
	select {
	case <-sFresh.videoChanged:
	case <-time.After(time.Second):
		t.Fatal("2s-old periodic PLI was wrongly skipped by keyframe rescue cutoff")
	}
	if !strings.Contains(freshBuf.String(), "keyframe rescue") {
		t.Fatalf("expected rescue warning when restart actually ran, got: %s", freshBuf.String())
	}
}

func TestPendingKeyframeEarlyTimerWakeupRearmsInsteadOfDropping(t *testing.T) {
	prevSettle := rtcpEncoderSettleWindow
	rtcpEncoderSettleWindow = 60 * time.Millisecond
	t.Cleanup(func() { rtcpEncoderSettleWindow = prevSettle })

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 4),
	}
	t.Cleanup(s.stopPendingKeyframeTimer)
	s.setVideoCodec(protocol.VideoCodecHEVC)
	enc := &fakeNativePLIEncoder{}
	s.nativeCtrl.setActive(enc, videoEncoderFingerprint{codec: protocol.VideoCodecHEVC, width: 1920, height: 1080, fps: 60}, 120, nil)

	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().UnixNano())
	s.pendingKeyframe.Store(true)

	// Simulate an OS timer waking 40ms too early (after only 15ms of the 60ms settle window).
	s.armPendingKeyframeFlush(15 * time.Millisecond)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if enc.forceIDRCount.Load() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := enc.forceIDRCount.Load(); got != 1 {
		t.Fatalf("ForceIDR count after early timer wakeup = %d, want 1 (re-armed until settled)", got)
	}
	if s.pendingKeyframe.Load() {
		t.Fatal("pendingKeyframe should be cleared after re-armed ForceIDR fired")
	}
}
