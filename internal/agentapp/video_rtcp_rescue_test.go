package agentapp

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

// TestKeyframeRescueDisarmedOnEncoderRestartAndGenerationBump guards the
// 2026-12-13 0 fps restart-storm regression: an armed software keyframeRescue
// timer MUST be disarmed when the encoder restarts via requestUrgentVideoReconfigure,
// requestVideoReconfigure, or when videoEncoderRunGen advances, so a stale timer
// can never kill the newly started encoder 500ms later.
func TestKeyframeRescueDisarmedOnEncoderRestartAndGenerationBump(t *testing.T) {
	if rtcpKeyframeRescuePLIMaxAge >= rtcpSoftwareKeyframeRescueDelay {
		t.Fatalf("rtcpKeyframeRescuePLIMaxAge (%s) must be strictly less than rtcpSoftwareKeyframeRescueDelay (%s) so an isolated recovered PLI never false-fires on timer jitter",
			rtcpKeyframeRescuePLIMaxAge, rtcpSoftwareKeyframeRescueDelay)
	}

	prevRescue := rtcpSoftwareKeyframeRescueDelay
	rtcpSoftwareKeyframeRescueDelay = 45 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareKeyframeRescueDelay = prevRescue })

	// Case 1: requestUrgentVideoReconfigure (e.g. PLI storm restart) disarms an armed rescue timer.
	s1 := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 8),
	}
	t.Cleanup(s1.stopKeyframeRescueTimer)
	s1.setVideoCodec(protocol.VideoCodecVP8)
	s1.lastKeyframeRequest.Store(time.Now().UnixNano())
	s1.armKeyframeRescue()

	// Simulate encoder restart triggered before rescue fires.
	s1.requestUrgentVideoReconfigure()
	select {
	case <-s1.videoChanged:
	case <-time.After(time.Second):
		t.Fatal("expected requestUrgentVideoReconfigure signal")
	}
	select {
	case <-s1.videoChanged:
		t.Fatal("stale keyframe rescue fired a second restart after requestUrgentVideoReconfigure")
	case <-time.After(110 * time.Millisecond):
	}

	// Case 2: videoEncoderRunGen advancing (e.g. new rtpVideoLoop run started while callback was in flight)
	// aborts the rescue callback even without an explicit stop.
	s2 := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 8),
	}
	t.Cleanup(s2.stopKeyframeRescueTimer)
	s2.setVideoCodec(protocol.VideoCodecVP8)
	s2.lastKeyframeRequest.Store(time.Now().UnixNano())
	s2.armKeyframeRescue()
	s2.videoEncoderRunGen.Add(1)
	select {
	case <-s2.videoChanged:
		t.Fatal("stale keyframe rescue fired after videoEncoderRunGen incremented")
	case <-time.After(110 * time.Millisecond):
	}

	// Case 3: when rescue legitimately fires, it records lastSoftwareKeyframeAt/lastPLIRecovery
	// and resets pliBurstCount so an immediate follow-up PLI does not double-restart.
	s3 := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 8),
	}
	t.Cleanup(s3.stopKeyframeRescueTimer)
	s3.setVideoCodec(protocol.VideoCodecVP8)
	s3.lastKeyframeRequest.Store(time.Now().UnixNano())
	s3.pliMu.Lock()
	s3.pliBurstCount = 2
	s3.pliWindowStart = time.Now()
	s3.pliMu.Unlock()

	s3.armKeyframeRescue()
	select {
	case <-s3.videoChanged:
	case <-time.After(time.Second):
		t.Fatal("legitimate keyframe rescue did not fire")
	}
	s3.pliMu.Lock()
	gotKeyframeAt := s3.lastSoftwareKeyframeAt
	gotRecoveryAt := s3.lastPLIRecovery
	gotBurst := s3.pliBurstCount
	s3.pliMu.Unlock()
	if gotKeyframeAt.IsZero() || gotRecoveryAt.IsZero() {
		t.Fatalf("rescue did not record cooldown timestamps: lastSoftwareKeyframeAt=%v lastPLIRecovery=%v", gotKeyframeAt, gotRecoveryAt)
	}
	if gotBurst != 0 {
		t.Fatalf("rescue did not reset pliBurstCount: got %d, want 0", gotBurst)
	}
}

// TestZeroLossP2PPLIStormRespectsBitrateFloor guards against repeated 0%-loss
// PLI storms crushing P2P 1080p60 bitrate down to <1 Mbps (which destroys text
// sharpness and triggers VP8 VBV starvation), while still letting real RTCP
// packet loss step below the floor.
func TestZeroLossP2PPLIStormRespectsBitrateFloor(t *testing.T) {
	videoCodecSupportMu.Lock()
	prevLoaded := videoCodecSupportLoaded
	prevData := videoCodecSupportData
	prevNeg := videoCodecSupportNegUntil
	videoCodecSupportLoaded = true
	videoCodecSupportNegUntil = time.Time{}
	videoCodecSupportData = videoCodecSupport{
		codecs:   []protocol.VideoCodec{protocol.VideoCodecVP8},
		encoders: map[protocol.VideoCodec]string{protocol.VideoCodecVP8: "libvpx"},
		encoderCandidates: map[protocol.VideoCodec][]string{
			protocol.VideoCodecVP8: {"libvpx"},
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
		videoChanged: make(chan struct{}, 16),
	}
	t.Cleanup(s.stopKeyframeRescueTimer)
	s.setVideoCodec(protocol.VideoCodecVP8)
	s.videoBitrateScale.Store(100)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	s.videoSettings.Store(&protocol.VideoSettings{
		Width:          1920,
		Height:         1080,
		FPS:            60,
		Codec:          protocol.VideoCodecVP8,
		MaxBitrateKbps: 100_000,
	})
	// Record 0% RTCP loss on direct P2P.
	s.adjustVideoBitrate(0)
	baseBps := s.currentBaseBitrateBps()
	if baseBps <= rtcpNoLossP2PPLIFloorBps {
		t.Fatalf("unexpected baseBps=%d <= floor=%d", baseBps, rtcpNoLossP2PPLIFloorBps)
	}

	// Simulate 12 consecutive zero-loss PLI storms through the full requestKeyframe path.
	triggerStorm := func() {
		s.pliMu.Lock()
		s.lastPLIRecovery = time.Now().Add(-(rtcpPLIStormRecoveryBackoff + time.Second))
		s.lastSoftwareKeyframeAt = time.Time{}
		s.pliMu.Unlock()
		for j := 0; j < rtcpPLIStormThreshold; j++ {
			s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
			s.requestKeyframe()
		}
		for {
			select {
			case <-s.videoChanged:
				continue
			default:
			}
			break
		}
	}

	for i := 0; i < 12; i++ {
		s.lastBitrateChange.Store(0)
		triggerStorm()
	}
	scaleAfterZeroLoss := int(s.videoBitrateScale.Load())
	effectiveAfterZeroLoss := scaledVideoBitrate(baseBps, scaleAfterZeroLoss)
	if effectiveAfterZeroLoss < rtcpNoLossP2PPLIFloorBps {
		t.Fatalf("zero-loss P2P PLI storms crushed bitrate to %d bps (scale=%d%%), want >= %d bps",
			effectiveAfterZeroLoss, scaleAfterZeroLoss, rtcpNoLossP2PPLIFloorBps)
	}

	// Now inject genuine 15% RTCP loss: ABR MUST still be allowed to step below 5 Mbps.
	s.bitrateMu.Lock()
	s.lastLossPct = 15
	s.lastLossAt = time.Now()
	s.bitrateMu.Unlock()
	for i := 0; i < 10; i++ {
		s.lastBitrateChange.Store(0)
		triggerStorm()
	}
	scaleAfterRealLoss := int(s.videoBitrateScale.Load())
	effectiveAfterRealLoss := scaledVideoBitrate(baseBps, scaleAfterRealLoss)
	if effectiveAfterRealLoss >= rtcpNoLossP2PPLIFloorBps {
		t.Fatalf("genuine 15%% RTCP loss was blocked by zero-loss floor: got %d bps (scale=%d%%), want < %d bps",
			effectiveAfterRealLoss, scaleAfterRealLoss, rtcpNoLossP2PPLIFloorBps)
	}
}

func TestNativeStartupForceIDRBypasses3sSettleWithoutCountingPLIStorm(t *testing.T) {
	prevStartup := rtcpNativeStartupForceIDRWindow
	rtcpNativeStartupForceIDRWindow = 40 * time.Millisecond
	t.Cleanup(func() { rtcpNativeStartupForceIDRWindow = prevStartup })

	// Keep the full 3s rtcpEncoderSettleWindow intact to verify native encoders
	// recover cold-start PLIs in ~40ms instead of stalling 3s while software
	// encoders remain protected for the full 3s window.
	if rtcpEncoderSettleWindow < 2*time.Second {
		t.Fatalf("unexpected rtcpEncoderSettleWindow=%s", rtcpEncoderSettleWindow)
	}

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 4),
	}
	t.Cleanup(s.stopPendingKeyframeTimer)
	s.setVideoCodec(protocol.VideoCodecHEVC)
	s.videoBitrateScale.Store(100)
	enc := &fakeNativePLIEncoder{}
	s.nativeCtrl.setActive(enc, videoEncoderFingerprint{codec: protocol.VideoCodecHEVC, width: 2560, height: 1440, fps: 60}, 120, nil)

	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().UnixNano())

	// Inside the short native startup guard, PLI defers and flushes on guard expiry.
	s.requestKeyframe()
	if got := enc.forceIDRCount.Load(); got != 0 {
		t.Fatalf("ForceIDR fired inside native startup guard: count=%d, want 0", got)
	}
	if !s.pendingKeyframe.Load() {
		t.Fatal("expected pendingKeyframe=true inside native startup guard")
	}

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if enc.forceIDRCount.Load() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := enc.forceIDRCount.Load(); got != 1 {
		t.Fatalf("ForceIDR count after native startup guard expiry = %d, want 1 (well before 3s settle)", got)
	}

	// A PLI arriving past the native startup guard (e.g. 1s after Frame #0) while
	// still inside the 3s settle window serves ForceIDR immediately once cooldown
	// allows, without incrementing pliBurstCount or triggering ABR/reconfigure.
	s.videoFrameAt.Store(time.Now().Add(-1 * time.Second).UnixNano())
	s.nativeCtrl.lastForceIDR.Store(time.Now().Add(-(rtcpNativeForceIDRCooldown + 50*time.Millisecond)).UnixNano())
	s.requestKeyframe()
	if got := enc.forceIDRCount.Load(); got != 2 {
		t.Fatalf("ForceIDR count after post-guard startup PLI = %d, want 2", got)
	}
	s.pliMu.Lock()
	burstCount := s.pliBurstCount
	s.pliMu.Unlock()
	if burstCount != 0 {
		t.Fatalf("startup ForceIDR incremented pliBurstCount to %d, want 0", burstCount)
	}
	if got := int(s.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("startup ForceIDR altered videoBitrateScale to %d, want 100", got)
	}
	select {
	case <-s.videoChanged:
		t.Fatal("startup native ForceIDR triggered unexpected encoder reconfigure")
	default:
	}

	// Software encoder (no active nativeCtrl) must still defer for the full 3s settle window.
	s.nativeCtrl.clearActive(enc)
	s.pendingKeyframe.Store(false)
	s.videoFrameAt.Store(time.Now().Add(-1 * time.Second).UnixNano())
	s.requestKeyframe()
	if !s.pendingKeyframe.Load() {
		t.Fatal("software encoder failed to defer PLI during 3s settle window")
	}
	select {
	case <-s.videoChanged:
		t.Fatal("software encoder unexpectedly reconfigured during 3s settle window")
	default:
	}
}

func TestPendingKeyframeFlushIgnoresStaleEncoderGeneration(t *testing.T) {
	prevStartup := rtcpNativeStartupForceIDRWindow
	rtcpNativeStartupForceIDRWindow = 30 * time.Millisecond
	t.Cleanup(func() { rtcpNativeStartupForceIDRWindow = prevStartup })

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 4),
	}
	t.Cleanup(s.stopPendingKeyframeTimer)
	s.setVideoCodec(protocol.VideoCodecHEVC)
	enc := &fakeNativePLIEncoder{}
	s.nativeCtrl.setActive(enc, videoEncoderFingerprint{codec: protocol.VideoCodecHEVC, width: 2560, height: 1440, fps: 60}, 120, nil)

	s.videoEncoderRunGen.Store(1)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().UnixNano())
	s.pendingKeyframe.Store(true)

	// Arm a deferred flush for generation 1, then simulate an encoder restart
	// bumping videoEncoderRunGen to 2 before the timer callback executes.
	s.armPendingKeyframeFlush(35 * time.Millisecond)
	s.videoEncoderRunGen.Store(2)
	s.videoFrameAt.Store(time.Now().Add(-100 * time.Millisecond).UnixNano())

	time.Sleep(80 * time.Millisecond)
	if got := enc.forceIDRCount.Load(); got != 0 {
		t.Fatalf("stale generation flush fired ForceIDR: count=%d, want 0", got)
	}
	if !s.pendingKeyframe.Load() {
		t.Fatal("stale generation flush cleared pendingKeyframe belonging to newer encoder run")
	}
}
