package agentapp

import (
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

// TestLibSVTAV1P2PShortGOPAndHighBitrateIntraCap guards L-165:
// P2P/wide-TURN libsvtav1 must emit a 5s periodic GOP so a missed recovery
// keyframe inside the 20s software PLI cooldown heals within <= 5s instead of
// stalling 20s+, while narrow TURN (<= 4.8 Mbps) keeps 20s GOP (-g 600) to
// avoid keyframe breathing. High-bitrate (>= 16 Mbps) streams tighten
// max-intra-bitrate-pct to 200 to prevent 72-108 Mbps WAN spikes.
func TestLibSVTAV1P2PShortGOPAndHighBitrateIntraCap(t *testing.T) {
	cases := []struct {
		name      string
		bitrate   int
		fps       int
		wantGOP   string
		wantIntra string
	}{
		{"p2p 30fps 16M", 16_000_000, 30, "-g 150 -keyint_min 150", "max-intra-bitrate-pct=200:"},
		{"p2p 60fps 24M", 24_000_000, 60, "-g 300 -keyint_min 300", "max-intra-bitrate-pct=200:"},
		{"p2p 90fps 28M", 28_000_000, 90, "-g 450 -keyint_min 450", "max-intra-bitrate-pct=200:"},
		{"p2p 120fps 32M", 32_000_000, 120, "-g 600 -keyint_min 600", "max-intra-bitrate-pct=200:"},
		{"p2p 60fps 12M", 12_000_000, 60, "-g 300 -keyint_min 300", "max-intra-bitrate-pct=300:"},
		{"narrow TURN 30fps 2.4M", 2_400_000, 30, "-g 600 -keyint_min 600", "max-intra-bitrate-pct=300:"},
	}
	for _, tc := range cases {
		args := strings.Join(videoEncoderArgsWithDimensions(protocol.VideoCodecAV1, "libsvtav1", 2560, tc.bitrate, tc.fps, false), " ")
		if !strings.Contains(args, tc.wantGOP) {
			t.Errorf("%s: missing %q in %s", tc.name, tc.wantGOP, args)
		}
		if !strings.Contains(args, tc.wantIntra) {
			t.Errorf("%s: missing %q in %s", tc.name, tc.wantIntra, args)
		}
	}
}

// TestRTCPPostCooldownRecoveryNotStretchedBySkippedStorm guards L-165:
// When a PLI storm hits inside the 20s software restart cooldown (e.g. at
// t=17.5s) and sets skipSoftwareRestart=true, lastPLIRecovery is bumped to
// throttle further step-downs, but once the 20s cooldown itself expires at
// t=20.1s the very next PLI storm must recover immediately instead of being
// stalled another 8s by rtcpPLIStormRecoveryBackoff.
func TestRTCPPostCooldownRecoveryNotStretchedBySkippedStorm(t *testing.T) {
	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 8),
	}
	t.Cleanup(func() {
		s.stopKeyframeRescueTimer()
		s.stopScaleApplyTimer()
		s.stopPendingKeyframeTimer()
		s.softwareBitrateGate.stop()
	})
	s.setVideoCodec(protocol.VideoCodecAV1)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-30 * time.Second).UnixNano())
	s.videoSettings.Store(&protocol.VideoSettings{
		Width:          2560,
		Height:         1440,
		FPS:            90,
		Codec:          protocol.VideoCodecAV1,
		MaxBitrateKbps: 100_000,
	})
	// Floor scale so scaleChanged == false (no trailing scaleApplyTimer).
	floorScale := minVideoBitrateScaleForBase(s.currentBaseBitrateBps())
	s.videoBitrateScale.Store(uint32(floorScale))

	// Step 1: Storm at t=17.5s into the 20s cooldown -> skipped, marks pliSkippedDuringCooldown.
	s.pliMu.Lock()
	s.lastSoftwareKeyframeAt = time.Now().Add(-17500 * time.Millisecond)
	s.lastPLIRecovery = time.Now().Add(-(rtcpPLIStormRecoveryBackoff + time.Second))
	s.pliStormCount = 2
	s.lastPLIStormAt = time.Now()
	s.pliMu.Unlock()
	for i := 0; i < rtcpPLIStormThreshold; i++ {
		s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		s.requestKeyframe()
	}
	select {
	case <-s.videoChanged:
		t.Fatal("storm inside 20s software cooldown must be skipped")
	default:
	}

	// Step 2: 2.6s later, 20s cooldown has now expired (20.1s ago), while
	// lastPLIRecovery is still only 2.6s old (< 8s backoff). The next storm
	// must trigger an immediate recovery restart instead of waiting 5.4s more.
	s.pliMu.Lock()
	s.lastSoftwareKeyframeAt = time.Now().Add(-(rtcpSoftwareKeyframeRestartCooldown + 100*time.Millisecond))
	s.pliMu.Unlock()
	for i := 0; i < rtcpPLIStormThreshold; i++ {
		s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		s.requestKeyframe()
	}
	select {
	case <-s.videoChanged:
	default:
		t.Fatal("post-cooldown storm was still blocked by skipped storm's lastPLIRecovery backoff")
	}
	s.pliMu.Lock()
	stillDeferred := s.pliSkippedDuringCooldown
	s.pliMu.Unlock()
	if stillDeferred {
		t.Fatal("pliSkippedDuringCooldown should clear after real recovery restart")
	}
}

// TestRTCPSoftwareABRSnapsNearFullCeilingAndBlocksMicroRestarts guards L-165:
// Field logs showed ABR climbing 79 -> 89 -> 99 -> 100, killing and restarting
// FFmpeg twice in the final stretch including a +1% (99 -> 100) micro-restart.
// Relaxing ceiling past 97% must snap directly to 100% in one step, and any
// < 4% final hop on a software encoder must be suppressed.
func TestRTCPSoftwareABRSnapsNearFullCeilingAndBlocksMicroRestarts(t *testing.T) {
	disableSoftwareBitrateRestartGate(t)

	// Case 1: Ceiling 89 + 10 = 99 (>= 97) snaps directly to 100 in one step.
	s := &liveSession{videoChanged: make(chan struct{}, 8)}
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	s.videoBitrateScale.Store(89)
	s.bitrateCeilingScale = 89
	s.lastCongestionAt = time.Now().Add(-95 * time.Second)
	s.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired; i++ {
		s.adjustVideoBitrate(0)
	}
	if got := int(s.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("scale after relaxing 89 ceiling = %d, want 100 (snapped past 99)", got)
	}

	// Case 2: Already at 98 on a software encoder -> do NOT restart FFmpeg for +2%.
	sMicro := &liveSession{videoChanged: make(chan struct{}, 8)}
	sMicro.videoFrameSent.Store(true)
	sMicro.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	sMicro.videoBitrateScale.Store(98)
	sMicro.bitrateCeilingScale = 100
	sMicro.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired+2; i++ {
		sMicro.adjustVideoBitrate(0)
	}
	if got := int(sMicro.videoBitrateScale.Load()); got != 98 {
		t.Fatalf("software ABR restarted for +2%% micro-hop: scale = %d, want 98", got)
	}
	select {
	case <-sMicro.videoChanged:
		t.Fatal("software ABR must not trigger FFmpeg restart for 98 -> 100 micro-hop")
	default:
	}
}

// TestAdaptivePipeCadenceConvergesAndRecoversWithoutRestart guards L-165:
// Sustained raw-pipe drops (>= 8% across 2 consecutive 1s windows) smoothly
// lower the pacer FPS to match sustainable software-encoder drain rate and
// ramp back up (+5 fps per 3 drop-free 1s windows) once load subsides.
func TestAdaptivePipeCadenceConvergesAndRecoversWithoutRestart(t *testing.T) {
	cadence := newAdaptivePipeCadence(90, true)
	pacer := newRawFramePacerForRefresh(time.Second/90, 240, 90)
	t0 := time.Date(2026, 12, 15, 17, 34, 0, 0, time.UTC)
	pacer.markEmitted(t0)

	// Initialize window.
	if _, changed := cadence.observe(t0, 0, 0); changed {
		t.Fatal("first observation should only anchor window")
	}

	// Window 1: 90 enqueued, 26 dropped (~29%) -> 1st high-drop window, not yet lowered.
	if _, changed := cadence.observe(t0.Add(time.Second), 90, 26); changed {
		t.Fatal("single 1s drop spike must not throttle immediately")
	}

	// Window 2: another 90 enqueued, 26 dropped (~64 fps drained) -> converges to 60 fps.
	nextInterval, changed := cadence.observe(t0.Add(2*time.Second), 180, 52)
	if !changed {
		t.Fatal("2 consecutive high-drop windows must lower capture cadence")
	}
	if cadence.currentFPS != 60 || nextInterval != time.Second/60 {
		t.Fatalf("converged cadence = %d fps (%v), want 60 fps (%v)", cadence.currentFPS, nextInterval, time.Second/60)
	}
	pacer.setInterval(nextInterval)
	if pacer.interval != time.Second/60 {
		t.Fatalf("pacer.interval = %v, want %v", pacer.interval, time.Second/60)
	}

	// 2 clean windows are not enough to ramp back up yet.
	if _, changed := cadence.observe(t0.Add(3*time.Second), 240, 52); changed {
		t.Fatal("1 clean window should not ramp up yet")
	}
	if _, changed := cadence.observe(t0.Add(4*time.Second), 300, 52); changed {
		t.Fatal("2 clean windows should not ramp up yet")
	}
	// 3rd consecutive clean window ramps +5 fps -> 65 fps.
	upInterval, changed := cadence.observe(t0.Add(5*time.Second), 360, 52)
	if !changed || cadence.currentFPS != 65 || upInterval != time.Second/65 {
		t.Fatalf("after 3 clean windows = %d fps (%v, changed=%v), want 65 fps", cadence.currentFPS, upInterval, changed)
	}

	// Disabled cadence (e.g. hardware encoder) never modifies interval.
	disabled := newAdaptivePipeCadence(90, false)
	disabled.observe(t0, 0, 0)
	disabled.observe(t0.Add(time.Second), 90, 40)
	if _, changed := disabled.observe(t0.Add(2*time.Second), 180, 80); changed {
		t.Fatal("disabled adaptivePipeCadence must never throttle")
	}
}

func TestHostVideoCapsReportsHardwareEncodersAccurately(t *testing.T) {
	a := &agent{}
	codecs := []protocol.VideoCodec{
		protocol.VideoCodecHEVC,
		protocol.VideoCodecAV1,
		protocol.VideoCodecH264,
		protocol.VideoCodecVP9,
		protocol.VideoCodecVP8,
	}

	// RTX 3060-class host: native HEVC + H.264, software libsvtav1 for AV1.
	capsSoftAV1 := a.hostVideoCapsWithSupport(
		codecs,
		nativeMediaCaps{hevc: true, hevc444: true, h264High: true},
		map[protocol.VideoCodec]string{
			protocol.VideoCodecAV1: "libsvtav1",
			protocol.VideoCodecVP9: "libvpx-vp9",
			protocol.VideoCodecVP8: "libvpx",
		},
	)
	wantSoft := []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecH264}
	if !slices.Equal(capsSoftAV1.HardwareEncoders, wantSoft) {
		t.Fatalf("RTX 3060 HardwareEncoders = %v, want %v", capsSoftAV1.HardwareEncoders, wantSoft)
	}

	// RTX 40/50-class host: native HEVC + H.264 plus verified av1_nvenc.
	capsHWAV1 := a.hostVideoCapsWithSupport(
		codecs,
		nativeMediaCaps{hevc: true, hevc444: true, h264High: true},
		map[protocol.VideoCodec]string{
			protocol.VideoCodecAV1: "av1_nvenc",
			protocol.VideoCodecVP9: "libvpx-vp9",
		},
	)
	wantHW := []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264}
	if !slices.Equal(capsHWAV1.HardwareEncoders, wantHW) {
		t.Fatalf("RTX 4090 HardwareEncoders = %v, want %v", capsHWAV1.HardwareEncoders, wantHW)
	}
}
