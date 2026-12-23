package agentapp

import (
	"errors"
	"image"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestAutoEncoderSpeedByHostPerformanceAndLoad(t *testing.T) {
	cases := []struct {
		name            string
		w, h, fps, cpus int
		arch            string
		want            string
	}{
		{"apple silicon 1080p60", 1920, 1080, 60, 10, "arm64", protocol.EncoderSpeedQuality},
		{"apple silicon 1440p60", 2560, 1440, 60, 10, "arm64", protocol.EncoderSpeedBalanced},
		{"strong x86 1080p60", 1920, 1080, 60, 16, "amd64", protocol.EncoderSpeedQuality},
		{"strong x86 1440p120", 2560, 1440, 120, 16, "amd64", protocol.EncoderSpeedFast},
		{"mid x86 1080p60", 1920, 1080, 60, 8, "amd64", protocol.EncoderSpeedBalanced},
		{"mid x86 1080p30 turn", 1920, 1080, 30, 8, "amd64", protocol.EncoderSpeedQuality},
		{"mid x86 1440p60", 2560, 1440, 60, 8, "amd64", protocol.EncoderSpeedFast},
		{"weak cpu 1080p60", 1920, 1080, 60, 2, "amd64", protocol.EncoderSpeedFast},
	}
	for _, tc := range cases {
		if got := autoEncoderSpeed(tc.w, tc.h, tc.fps, tc.cpus, tc.arch); got != tc.want {
			t.Errorf("%s: autoEncoderSpeed = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestResolveEncoderSpeedManualOverridesAutoAndDowngrades(t *testing.T) {
	// Auto steps down quality -> balanced -> fast as downgrades increments.
	if got := resolveEncoderSpeedForHost("", 1920, 1080, 60, 0, 16, "amd64"); got != protocol.EncoderSpeedQuality {
		t.Fatalf("auto 0 downgrades = %q, want quality", got)
	}
	if got := resolveEncoderSpeedForHost("auto", 1920, 1080, 60, 1, 16, "amd64"); got != protocol.EncoderSpeedBalanced {
		t.Fatalf("auto 1 downgrade = %q, want balanced", got)
	}
	if got := resolveEncoderSpeedForHost("", 1920, 1080, 60, 5, 16, "amd64"); got != protocol.EncoderSpeedFast {
		t.Fatalf("auto clamped downgrades = %q, want fast", got)
	}
	// Explicit manual choice always wins regardless of CPU or downgrades.
	if got := resolveEncoderSpeedForHost(protocol.EncoderSpeedQuality, 2560, 1440, 120, 2, 2, "amd64"); got != protocol.EncoderSpeedQuality {
		t.Fatalf("manual quality = %q, want quality", got)
	}
	if got := resolveEncoderSpeedForHost(protocol.EncoderSpeedFast, 1920, 1080, 30, 0, 16, "arm64"); got != protocol.EncoderSpeedFast {
		t.Fatalf("manual fast = %q, want fast", got)
	}
}

func TestApplyEncoderSpeedRewritesEncoderKnobs(t *testing.T) {
	// At >= 60 fps, Balanced/Fast unlock preset 11/12 with scm=0:tile-columns=2 for high-motion throughput.
	svt60Base := videoEncoderArgs(protocol.VideoCodecAV1, "libsvtav1", 12_000_000, 60)
	if got := strings.Join(applyEncoderSpeed(svt60Base, "libsvtav1", protocol.EncoderSpeedQuality), " "); !strings.Contains(got, "-preset 8") || !strings.Contains(got, "scm=2:") {
		t.Fatalf("svt 60fps quality args mismatch: %s", got)
	}
	if got := strings.Join(applyEncoderSpeed(svt60Base, "libsvtav1", protocol.EncoderSpeedBalanced), " "); !strings.Contains(got, "-preset 11") || !strings.Contains(got, "scm=0:") || !strings.Contains(got, "tile-columns=2:") {
		t.Fatalf("svt 60fps balanced args mismatch: %s", got)
	}
	if got := strings.Join(applyEncoderSpeed(svt60Base, "libsvtav1", protocol.EncoderSpeedFast), " "); !strings.Contains(got, "-preset 12") || !strings.Contains(got, "scm=0:") {
		t.Fatalf("svt 60fps fast args mismatch: %s", got)
	}

	// At 30 fps (< 60 fps), Balanced keeps -preset 9 and Fast uses -preset 10.
	svt30Base := videoEncoderArgs(protocol.VideoCodecAV1, "libsvtav1", 12_000_000, 30)
	if got := strings.Join(applyEncoderSpeed(svt30Base, "libsvtav1", protocol.EncoderSpeedBalanced), " "); !strings.Contains(got, "-preset 9") {
		t.Fatalf("svt 30fps balanced args missing -preset 9: %s", got)
	}
	if got := strings.Join(applyEncoderSpeed(svt30Base, "libsvtav1", protocol.EncoderSpeedFast), " "); !strings.Contains(got, "-preset 10") {
		t.Fatalf("svt 30fps fast args missing -preset 10: %s", got)
	}

	if !isMotionGamingMode(false, 60) || isMotionGamingMode(true, 60) || isMotionGamingMode(false, 30) {
		t.Fatal("isMotionGamingMode mismatch")
	}

	vp9Base := videoEncoderArgs(protocol.VideoCodecVP9, "libvpx-vp9", 12_000_000, 60)
	if got := strings.Join(applyEncoderSpeed(vp9Base, "libvpx-vp9", protocol.EncoderSpeedQuality), " "); !strings.Contains(got, "-cpu-used 7") {
		t.Fatalf("vp9 quality args missing -cpu-used 7: %s", got)
	}
	if got := strings.Join(applyEncoderSpeed(vp9Base, "libvpx-vp9", protocol.EncoderSpeedFast), " "); !strings.Contains(got, "-cpu-used 8") {
		t.Fatalf("vp9 fast args must stay within valid <= 8 range: %s", got)
	}

	vp8Base := videoEncoderArgs(protocol.VideoCodecVP8, "libvpx", 12_000_000, 60)
	if got := strings.Join(applyEncoderSpeed(vp8Base, "libvpx", protocol.EncoderSpeedQuality), " "); !strings.Contains(got, "-cpu-used 8") {
		t.Fatalf("vp8 quality args missing -cpu-used 8: %s", got)
	}
	if got := strings.Join(applyEncoderSpeed(vp8Base, "libvpx", protocol.EncoderSpeedFast), " "); !strings.Contains(got, "-cpu-used 12") {
		t.Fatalf("vp8 fast args missing -cpu-used 12: %s", got)
	}

	// Hardware encoders are untouched.
	nvenc := videoEncoderArgs(protocol.VideoCodecAV1, "av1_nvenc", 12_000_000, 60)
	if got := strings.Join(applyEncoderSpeed(nvenc, "av1_nvenc", protocol.EncoderSpeedQuality), " "); !strings.Contains(got, "-preset p4") {
		t.Fatalf("hardware encoder args altered: %s", got)
	}
}

func TestEncoderThroughputTrackerStepsDownOnlyOnSustainedSlowEncoding(t *testing.T) {
	tr := newEncoderThroughputTracker(60)
	t0 := time.Unix(1_700_000_000, 0)

	// Warmup (0..3s) never triggers even at low FPS.
	if tr.observe(t0, 1) || tr.observe(t0.Add(2*time.Second), 30) {
		t.Fatal("triggered during warmup")
	}
	// Baseline window opens at t+3s.
	if tr.observe(t0.Add(3*time.Second), 60) {
		t.Fatal("triggered while opening window")
	}
	// Window 1 (t+6s): 100 frames in 3s = 33.3 fps (< 75% of 60 = 45 fps) -> strike 1, not yet triggered.
	if tr.observe(t0.Add(6*time.Second), 160) {
		t.Fatal("triggered after only 1 slow window")
	}
	// Window 2 (t+9s): healthy 170 frames in 3s = 56.7 fps -> resets strikes.
	if tr.observe(t0.Add(9*time.Second), 330) {
		t.Fatal("triggered on healthy window")
	}
	// Two consecutive slow windows (t+12s and t+15s): ~30 fps each -> must trigger step-down.
	if tr.observe(t0.Add(12*time.Second), 420) {
		t.Fatal("triggered on first consecutive slow window")
	}
	if !tr.observe(t0.Add(15*time.Second), 510) {
		t.Fatal("did not trigger step-down after 2 consecutive slow windows")
	}
}

func TestEncoderThroughputTrackerDecaysOnIntermittentMotion(t *testing.T) {
	tr := newEncoderThroughputTracker(60)
	t0 := time.Unix(1_700_000_000, 0)

	// Warmup + baseline window.
	tr.observe(t0, 1)
	tr.observe(t0.Add(3*time.Second), 60)

	// Intermittent mouse-move pattern: slow (+2 -> 2), brief idle (-1 -> 1),
	// slow (+2 -> 3), brief idle (-1 -> 2), slow (+2 -> 4 -> triggers step-down!).
	frames := uint64(60)
	steps := []struct {
		deltaFrames uint64
		wantTrigger bool
	}{
		{90, false},  // 30 fps (slow): 0 -> 2
		{180, false}, // 60 fps (idle): 2 -> 1
		{90, false},  // 30 fps (slow): 1 -> 3
		{180, false}, // 60 fps (idle): 3 -> 2
		{90, true},   // 30 fps (slow): 2 -> 4 -> trigger!
	}
	now := t0.Add(3 * time.Second)
	for i, st := range steps {
		now = now.Add(3 * time.Second)
		frames += st.deltaFrames
		if got := tr.observe(now, frames); got != st.wantTrigger {
			t.Fatalf("step %d (delta=%d): observe = %v, want %v (strikes=%d)", i+1, st.deltaFrames, got, st.wantTrigger, tr.slowStrikes)
		}
	}

	// Single isolated dip followed by two healthy windows decays cleanly back to 0.
	now = now.Add(3 * time.Second)
	frames += 90 // slow: 0 -> 2
	if tr.observe(now, frames) {
		t.Fatal("single isolated slow dip must not trigger")
	}
	now = now.Add(3 * time.Second)
	frames += 180 // healthy: 2 -> 1
	tr.observe(now, frames)
	now = now.Add(3 * time.Second)
	frames += 180 // healthy: 1 -> 0
	tr.observe(now, frames)
	if tr.slowStrikes != 0 {
		t.Fatalf("slowStrikes after 2 healthy windows = %d, want 0", tr.slowStrikes)
	}
}

func TestCanAutoStepDownEncoderSpeedGuards(t *testing.T) {
	if !canAutoStepDownEncoderSpeed("", "libsvtav1", protocol.EncoderSpeedQuality) {
		t.Fatal("auto libsvtav1 quality should allow runtime step-down")
	}
	if canAutoStepDownEncoderSpeed(protocol.EncoderSpeedQuality, "libsvtav1", protocol.EncoderSpeedQuality) {
		t.Fatal("explicit manual quality must not auto step-down")
	}
	if canAutoStepDownEncoderSpeed("", "libsvtav1", protocol.EncoderSpeedFast) {
		t.Fatal("already at fast should not step down further")
	}
	if canAutoStepDownEncoderSpeed("", "libvpx-vp9", protocol.EncoderSpeedQuality) {
		t.Fatal("sparse wallclock libvpx-vp9 must not step down on static desktop FPS")
	}
	if canAutoStepDownEncoderSpeed("", "av1_nvenc", "") {
		t.Fatal("hardware encoder should not step down")
	}
	// Steady raw-pipe native backends (dxgi/sck/cgdisplay) feed nominal FPS so
	// libvpx-vp9 / libvpx CAN step down when software encoding cannot keep up.
	for _, backend := range []string{"dxgi", "sck", "cgdisplay"} {
		if !canAutoStepDownEncoderSpeedForBackend("", "libvpx-vp9", protocol.EncoderSpeedQuality, backend) {
			t.Fatalf("steady native backend %q should allow libvpx-vp9 step-down", backend)
		}
	}
	if canAutoStepDownEncoderSpeedForBackend("", "libvpx-vp9", protocol.EncoderSpeedQuality, "avfoundation") {
		t.Fatal("sparse avfoundation backend must not step down libvpx-vp9")
	}
	// P1-1: Wayland PipeWire keepalive-time=500 is sparse (~2fps idle), so even
	// libsvtav1 must not auto-step-down on wayland-pipewire.
	if canAutoStepDownEncoderSpeedForBackend("", "libsvtav1", protocol.EncoderSpeedQuality, "wayland-pipewire") {
		t.Fatal("sparse wayland-pipewire backend must not auto step-down libsvtav1")
	}
	// P1-3: libvpx-vp9 balanced and fast both map to -cpu-used 8; balanced -> fast
	// would be a no-op encoder restart and must be disallowed.
	if canAutoStepDownEncoderSpeedForBackend("", "libvpx-vp9", protocol.EncoderSpeedBalanced, "dxgi") {
		t.Fatal("libvpx-vp9 balanced -> fast has identical -cpu-used 8 and must not trigger no-op restart")
	}
	if !canAutoStepDownEncoderSpeedForBackend("", "libvpx", protocol.EncoderSpeedBalanced, "dxgi") {
		t.Fatal("libvpx balanced (10) -> fast (12) should still allow step-down")
	}
}

func TestEncoderThroughputTrackerSuppressesPacerBackpressureStrikes(t *testing.T) {
	tr := newEncoderThroughputTracker(60)
	t0 := time.Unix(1_700_000_000, 0)

	// Warmup + open window.
	tr.observeWithBackpressure(t0, 1, 0)
	tr.observeWithBackpressure(t0.Add(3*time.Second), 60, 0)

	// Narrow TURN pacer blocks reader for 1.0s out of each 3.0s window, leaving
	// 2.0s unblocked during which the encoder produces 120 frames (60 fps unblocked,
	// 40 fps raw). Must NOT accumulate strikes or falsely kill SVT-AV1!
	if tr.observeWithBackpressure(t0.Add(6*time.Second), 180, 1*time.Second) {
		t.Fatal("pacer-backpressured window #1 falsely triggered step-down")
	}
	if tr.observeWithBackpressure(t0.Add(9*time.Second), 300, 2*time.Second) {
		t.Fatal("pacer-backpressured window #2 falsely triggered step-down")
	}
	if tr.slowStrikes != 0 {
		t.Fatalf("pacer-backpressured windows accumulated %d strikes, want 0", tr.slowStrikes)
	}

	// Genuine CPU starvation (0ms pacer backpressure, only 120 frames in 3.0s = 40 fps)
	// still triggers after 2 slow windows.
	if tr.observeWithBackpressure(t0.Add(12*time.Second), 420, 2*time.Second) {
		t.Fatal("triggered on first genuine slow window")
	}
	if !tr.observeWithBackpressure(t0.Add(15*time.Second), 540, 2*time.Second) {
		t.Fatal("two genuine slow windows without pacer backpressure must trigger step-down")
	}
}

func TestAutoEncoderSpeedForChromaWeights444Load(t *testing.T) {
	// Apple Silicon 1080p60 4:2:0 uses quality, while 4:4:4 (double chroma
	// planes, ~65 fps ceiling at cpu-used=7) steps straight to balanced (cpu-used=8).
	if got := autoEncoderSpeedForChroma(1920, 1080, 60, 10, "arm64", false); got != protocol.EncoderSpeedQuality {
		t.Fatalf("arm64 1080p60 4:2:0 = %q, want quality", got)
	}
	if got := autoEncoderSpeedForChroma(1920, 1080, 60, 10, "arm64", true); got != protocol.EncoderSpeedBalanced {
		t.Fatalf("arm64 1080p60 4:4:4 = %q, want balanced", got)
	}
	// Explicit manual quality still wins even in 4:4:4 mode.
	if got := resolveEncoderSpeedForHostWithChroma(protocol.EncoderSpeedQuality, 1920, 1080, 60, 0, 10, "arm64", true); got != protocol.EncoderSpeedQuality {
		t.Fatalf("manual quality 4:4:4 = %q, want quality", got)
	}
}

func TestApplyVideoSettingsResetsDowngradesAndReconfiguresOnSpeedChange(t *testing.T) {
	s := newMonitorTestSession([]capture.Monitor{
		{ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60, Primary: true},
	})
	s.monitorID.Store(0)
	s.applyVideoSettings(&protocol.VideoSettings{FPS: 60})
	select {
	case <-s.videoChanged:
	default:
	}
	s.encoderSpeedDowngrades.Store(2)

	// Switching to explicit quality resets downgrades and triggers encoder restart.
	got := s.applyVideoSettings(&protocol.VideoSettings{FPS: 60, EncoderSpeed: protocol.EncoderSpeedQuality})
	if got.EncoderSpeed != protocol.EncoderSpeedQuality {
		t.Fatalf("EncoderSpeed = %q, want quality", got.EncoderSpeed)
	}
	if s.encoderSpeedDowngrades.Load() != 0 {
		t.Fatalf("downgrades = %d, want 0 after speed change", s.encoderSpeedDowngrades.Load())
	}
	select {
	case <-s.videoChanged:
	default:
		t.Fatal("changing encoder speed did not trigger videoChanged")
	}

	// Switching back to auto ("" / "auto") normalizes to "" and triggers restart.
	got = s.applyVideoSettings(&protocol.VideoSettings{FPS: 60, EncoderSpeed: protocol.EncoderSpeedAuto})
	if got.EncoderSpeed != "" {
		t.Fatalf("auto EncoderSpeed = %q, want empty (omitted on wire)", got.EncoderSpeed)
	}
	select {
	case <-s.videoChanged:
	default:
		t.Fatal("switching back to auto did not trigger videoChanged")
	}
}

func TestAgentSessionICEPolicySingleLegTURN(t *testing.T) {
	// Controller requested TURN, no agent env override -> agent allows direct
	// host/srflx + relay candidates so ICE picks single-leg controller-relay <-> agent-srflx.
	turnReq, forceRelay, p2pOnly := agentSessionICEPolicy(protocol.SessionTransportTURN, false)
	if !turnReq || forceRelay || p2pOnly {
		t.Fatalf("turn mode = (turnReq=%v, forceRelay=%v, p2pOnly=%v), want (true, false, false)", turnReq, forceRelay, p2pOnly)
	}
	// Agent DESKPEER_FORCE_TURN=1 keeps local relay-only.
	turnReq, forceRelay, p2pOnly = agentSessionICEPolicy(protocol.SessionTransportP2P, true)
	if !turnReq || !forceRelay || p2pOnly {
		t.Fatalf("env forceRelay = (turnReq=%v, forceRelay=%v, p2pOnly=%v), want (true, true, false)", turnReq, forceRelay, p2pOnly)
	}
	// Normal P2P stays p2pOnly.
	turnReq, forceRelay, p2pOnly = agentSessionICEPolicy(protocol.SessionTransportP2P, false)
	if turnReq || forceRelay || !p2pOnly {
		t.Fatalf("p2p mode = (turnReq=%v, forceRelay=%v, p2pOnly=%v), want (false, false, true)", turnReq, forceRelay, p2pOnly)
	}
	// Sanity: activeEncoderSpeed returns empty for hardware encoders.
	ls := &liveSession{agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	if got := ls.activeEncoderSpeed("av1_nvenc", protocol.VideoSettings{}, 1920, 1080, 60); got != "" {
		t.Fatalf("hardware activeEncoderSpeed = %q, want empty", got)
	}
}

func TestAutoVideoCodecForHostAvoidsSVTAV1M9AndHighPixelRateQueueing(t *testing.T) {
	both := []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8}
	av1Only := []protocol.VideoCodec{protocol.VideoCodecAV1}

	// Hardware AV1 always keeps #1 priority regardless of resolution or CPU count.
	for _, hw := range []string{"av1_nvenc", "av1_qsv", "av1_mf"} {
		if got := autoVideoCodecForHost(both, hw, 2560, 1440, 60, 4, "amd64"); got != protocol.VideoCodecAV1 {
			t.Errorf("hw %s 1440p60 = %s, want av1", hw, got)
		}
	}

	// Software SVT-AV1 keeps AV1 ONLY when preset 8 (SCM ON) has genuine CPU headroom
	// (<= 1080p60 on >= 12 threads / Apple Silicon, or <= 1080p30 on >= 6 threads).
	if got := autoVideoCodecForHost(both, "libsvtav1", 1920, 1080, 60, 16, "amd64"); got != protocol.VideoCodecAV1 {
		t.Fatalf("16c amd64 1080p60 libsvtav1 = %s, want av1 (preset 8)", got)
	}
	if got := autoVideoCodecForHost(both, "libsvtav1", 1920, 1080, 60, 10, "arm64"); got != protocol.VideoCodecAV1 {
		t.Fatalf("10c arm64 1080p60 libsvtav1 = %s, want av1 (preset 8)", got)
	}
	if got := autoVideoCodecForHost(both, "libsvtav1", 1920, 1080, 30, 8, "amd64"); got != protocol.VideoCodecAV1 {
		t.Fatalf("8c amd64 1080p30 libsvtav1 = %s, want av1 (preset 8)", got)
	}

	// Software SVT-AV1 falling to preset >= 9 (-8.24 dB SCM off) or > 1080p60
	// (multi-frame pipeline queueing) prefers low-latency libvpx-vp9.
	if got := autoVideoCodecForHost(both, "libsvtav1", 1920, 1080, 60, 8, "amd64"); got != protocol.VideoCodecVP9 {
		t.Fatalf("8c amd64 1080p60 libsvtav1 = %s, want vp9", got)
	}
	if got := autoVideoCodecForHost(both, "libsvtav1", 2560, 1440, 60, 16, "amd64"); got != protocol.VideoCodecVP9 {
		t.Fatalf("16c amd64 1440p60 libsvtav1 = %s, want vp9", got)
	}
	if got := autoVideoCodecForHost(both, "libsvtav1", 2560, 1440, 60, 10, "arm64"); got != protocol.VideoCodecVP9 {
		t.Fatalf("10c arm64 1440p60 libsvtav1 = %s, want vp9", got)
	}
	if got := autoVideoCodecForHost(both, "libaom-av1", 1920, 1080, 60, 16, "amd64"); got != protocol.VideoCodecVP9 {
		t.Fatalf("libaom-av1 = %s, want vp9", got)
	}
	// If VP9 is unavailable, AV1 remains selected.
	if got := autoVideoCodecForHost(av1Only, "libsvtav1", 2560, 1440, 60, 8, "amd64"); got != protocol.VideoCodecAV1 {
		t.Fatalf("av1-only fallback = %s, want av1", got)
	}
}

func TestEncoderThroughputTracker88PctThresholdCatches50FPSStutter(t *testing.T) {
	tr := newEncoderThroughputTracker(60)
	t0 := time.Unix(1_700_000_000, 0)
	tr.observe(t0, 1)
	tr.observe(t0.Add(3*time.Second), 60)

	// Two consecutive 50 fps windows (150 frames / 3s = 83.3% < 88% threshold)
	// must now trigger step-down instead of letting 48-52 fps stutter forever.
	if tr.observe(t0.Add(6*time.Second), 210) {
		t.Fatal("triggered on first 50fps window")
	}
	if !tr.observe(t0.Add(9*time.Second), 360) {
		t.Fatal("expected two consecutive 50fps windows (< 88% of 60) to trigger step-down")
	}
	// 55 fps (165 frames / 3s = 91.7% >= 88%) stays healthy.
	if tr.observe(t0.Add(12*time.Second), 525) || tr.observe(t0.Add(15*time.Second), 690) {
		t.Fatal("healthy 55fps stream should not trigger step-down")
	}
}

func TestShouldSwitchSVTAV1ToVP9OnStepDownPreventsSCMOffPreset9(t *testing.T) {
	both := []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8}
	av1Only := []protocol.VideoCodec{protocol.VideoCodecAV1}

	if !shouldSwitchSVTAV1ToVP9OnStepDown(protocol.VideoCodecAuto, "libsvtav1", protocol.EncoderSpeedBalanced, both) {
		t.Fatal("auto libsvtav1 stepping down to preset 9 (SCM off) should switch to VP9")
	}
	if !shouldSwitchSVTAV1ToVP9OnStepDown("", "libsvtav1", protocol.EncoderSpeedFast, both) {
		t.Fatal("empty (auto) libsvtav1 stepping down to preset 10 should switch to VP9")
	}
	if shouldSwitchSVTAV1ToVP9OnStepDown(protocol.VideoCodecAuto, "libsvtav1", protocol.EncoderSpeedQuality, both) {
		t.Fatal("preset 8 (SCM on) should stay on libsvtav1")
	}
	if shouldSwitchSVTAV1ToVP9OnStepDown(protocol.VideoCodecAV1, "libsvtav1", protocol.EncoderSpeedBalanced, both) {
		t.Fatal("explicit AV1 request should respect user codec choice")
	}
	if shouldSwitchSVTAV1ToVP9OnStepDown(protocol.VideoCodecAuto, "av1_nvenc", protocol.EncoderSpeedBalanced, both) {
		t.Fatal("hardware AV1 should not switch to VP9")
	}
	if shouldSwitchSVTAV1ToVP9OnStepDown(protocol.VideoCodecAuto, "libsvtav1", protocol.EncoderSpeedBalanced, av1Only) {
		t.Fatal("cannot switch when VP9 is not negotiated")
	}
}

func TestResolveSVTAV1AutoSpeedHighResStartsBalancedAndFastUsesPreset13(t *testing.T) {
	// On capable hosts (>= 6 logical CPUs), > 1080p60 software SVT-AV1 stays
	// pinned at Balanced (preset 11) in Auto mode because SVT-AV1 v4.3.0 RTC
	// preset >= 12 loses vertical-scroll ME (+16-28% more CPU, -16-41% FPS,
	// +34-70% CBR overrun, -6.3 to -7.1 dB on scrolling). Weak hosts (< 6 CPUs)
	// and explicit Fast requests still select Fast (preset 13).
	if got := resolveSVTAV1AutoSpeedForHost("", 2560, 1440, 60, 0, 16, "amd64", false); got != protocol.EncoderSpeedBalanced {
		t.Fatalf("x86 16c 1440p60 SVT-AV1 auto speed = %q, want balanced", got)
	}
	if got := resolveSVTAV1AutoSpeedForHost("", 2560, 1440, 90, 0, 16, "amd64", false); got != protocol.EncoderSpeedBalanced {
		t.Fatalf("x86 16c 1440p90 SVT-AV1 auto speed = %q, want balanced", got)
	}
	if got := resolveSVTAV1AutoSpeedForHost("", 3840, 2160, 60, 0, 16, "amd64", false); got != protocol.EncoderSpeedBalanced {
		t.Fatalf("x86 16c 4K60 SVT-AV1 auto speed = %q, want balanced", got)
	}
	if got := resolveSVTAV1AutoSpeedForHost("", 2560, 1440, 90, 0, 10, "arm64", false); got != protocol.EncoderSpeedBalanced {
		t.Fatalf("arm64 10c 1440p90 SVT-AV1 auto speed = %q, want balanced", got)
	}
	if got := resolveSVTAV1AutoSpeedForHost("", 2560, 1440, 60, 1, 16, "amd64", false); got != protocol.EncoderSpeedBalanced {
		t.Fatalf("x86 16c 1440p60 after downgrade must stay balanced (avoid preset 13 scroll regression), got %q", got)
	}
	if got := resolveSVTAV1AutoSpeedForHost("", 3840, 2160, 60, 2, 10, "arm64", false); got != protocol.EncoderSpeedBalanced {
		t.Fatalf("arm64 10c 4K60 after downgrade must stay balanced (avoid preset 13 scroll regression), got %q", got)
	}
	if canAutoStepDownEncoderSpeedForStream("", "libsvtav1", protocol.EncoderSpeedBalanced, "sck", 3840, 2160, 60, 0, 10, "arm64", false) {
		t.Fatal("4K60 libsvtav1 balanced on 10c host must not auto-step-down to preset 13")
	}
	if canAutoStepDownEncoderSpeedForStream("", "libsvtav1", protocol.EncoderSpeedBalanced, "dxgi-nv12", 2560, 1440, 60, 0, 16, "amd64", false) {
		t.Fatal("2K60 libsvtav1 balanced on 16c host must not auto-step-down to preset 13")
	}
	if !canAutoStepDownEncoderSpeedForStream("", "libsvtav1", protocol.EncoderSpeedQuality, "dxgi-nv12", 1920, 1080, 60, 0, 16, "amd64", false) {
		t.Fatal("1080p60 libsvtav1 quality should still allow auto step-down")
	}
	if got := resolveSVTAV1AutoSpeedForHost("", 2560, 1440, 60, 0, 4, "amd64", false); got != protocol.EncoderSpeedFast {
		t.Fatalf("weak 4c 1440p60 SVT-AV1 auto speed = %q, want fast", got)
	}
	// 1080p60 on x86_64 keeps Quality (preset 8, SCM on), 1440p30 keeps Quality,
	// arm64 1440p60 keeps Balanced, and explicit manual speed always wins.
	if got := resolveSVTAV1AutoSpeedForHost("", 1920, 1080, 60, 0, 16, "amd64", false); got != protocol.EncoderSpeedQuality {
		t.Fatalf("x86 16c 1080p60 SVT-AV1 auto speed = %q, want quality", got)
	}
	if got := resolveSVTAV1AutoSpeedForHost("", 2560, 1440, 30, 0, 16, "amd64", false); got != protocol.EncoderSpeedQuality {
		t.Fatalf("x86 16c 1440p30 SVT-AV1 auto speed = %q, want quality", got)
	}
	if got := resolveSVTAV1AutoSpeedForHost("", 2560, 1440, 60, 0, 10, "arm64", false); got != protocol.EncoderSpeedBalanced {
		t.Fatalf("arm64 10c 1440p60 SVT-AV1 auto speed = %q, want balanced", got)
	}
	if got := resolveSVTAV1AutoSpeedForHost(protocol.EncoderSpeedFast, 2560, 1440, 60, 0, 16, "amd64", false); got != protocol.EncoderSpeedFast {
		t.Fatalf("explicit fast 1440p60 = %q, want fast", got)
	}
	// Switching 2K60 args to explicit Quality restores tile-columns=1:tile-rows=1 + scm=2.
	svt2K := videoEncoderArgsWithDimensions(protocol.VideoCodecAV1, "libsvtav1", 2560, 24_000_000, 60, false)
	svt2KQuality := strings.Join(applyEncoderSpeedForMode(svt2K, "libsvtav1", protocol.EncoderSpeedQuality, false, 60), " ")
	if !strings.Contains(svt2KQuality, "-preset 8") || !strings.Contains(svt2KQuality, "scm=2:") || !strings.Contains(svt2KQuality, "tile-columns=1:tile-rows=1:") {
		t.Fatalf("svt 2K60 quality override mismatch: %s", svt2KQuality)
	}
	svt2KBalanced := strings.Join(applyEncoderSpeedForMode(svt2K, "libsvtav1", protocol.EncoderSpeedBalanced, false, 60), " ")
	if !strings.Contains(svt2KBalanced, "-preset 11") || !strings.Contains(svt2KBalanced, "tile-columns=3:tile-rows=1:") {
		t.Fatalf("svt 2K60 balanced args mismatch: %s", svt2KBalanced)
	}
	svt2KFast := strings.Join(applyEncoderSpeedForMode(svt2K, "libsvtav1", protocol.EncoderSpeedFast, false, 60), " ")
	if !strings.Contains(svt2KFast, "-preset 13") || !strings.Contains(svt2KFast, "tile-columns=3:tile-rows=1:") {
		t.Fatalf("svt 2K60 fast args mismatch: %s", svt2KFast)
	}

	// 2K90+ and 4K60+ software SVT-AV1 Fast also use preset 13 + 8x2 tall tiles,
	// while 1080p120 stays on preset 12 + 4x2 tiles.
	svt2K90 := videoRawStdinArgs("yuv420p", 2560, 1440, protocol.VideoCodecAV1, "libsvtav1", 2560, 1440, 90, false, false, 100, 100_000)
	svt2K90Fast := strings.Join(applyEncoderSpeed(svt2K90, "libsvtav1", protocol.EncoderSpeedFast), " ")
	if !strings.Contains(svt2K90Fast, "-preset 13") || !strings.Contains(svt2K90Fast, "tile-columns=3:tile-rows=1:") {
		t.Fatalf("svt 2K90 fast args missing -preset 13 / tile-columns=3:tile-rows=1: %s", svt2K90Fast)
	}
	svt4K60 := videoRawStdinArgs("yuv420p", 3840, 2160, protocol.VideoCodecAV1, "libsvtav1", 3840, 2160, 60, false, false, 100, 100_000)
	svt4K60Fast := strings.Join(applyEncoderSpeed(svt4K60, "libsvtav1", protocol.EncoderSpeedFast), " ")
	if !strings.Contains(svt4K60Fast, "-preset 13") || !strings.Contains(svt4K60Fast, "tile-columns=3:tile-rows=1:") {
		t.Fatalf("svt 4K60 fast args missing -preset 13 / tile-columns=3:tile-rows=1: %s", svt4K60Fast)
	}
	svt1080p120 := videoRawStdinArgs("yuv420p", 1920, 1080, protocol.VideoCodecAV1, "libsvtav1", 1920, 1080, 120, false, false, 100, 100_000)
	svt1080p120Fast := strings.Join(applyEncoderSpeed(svt1080p120, "libsvtav1", protocol.EncoderSpeedFast), " ")
	if !strings.Contains(svt1080p120Fast, "-preset 12") {
		t.Fatalf("svt 1080p120 fast args should keep -preset 12: %s", svt1080p120Fast)
	}
}

func TestWindowsDXGINV12PipePolicyAndBackendContracts(t *testing.T) {
	// BT.709 4:2:0 FFmpeg codecs use GPU NV12 pipe; 4:4:4 and BT.601 VP8 stay on BGRA.
	for _, enc := range []string{"libsvtav1", "libvpx-vp9", "av1_nvenc", "av1_qsv", "av1_amf", "av1_mf"} {
		if !shouldUseWindowsDXGINV12Pipe(enc, false, 2560, 1440) {
			t.Errorf("shouldUseWindowsDXGINV12Pipe(%q, false, 2560, 1440) = false, want true", enc)
		}
	}
	if shouldUseWindowsDXGINV12Pipe("libvpx-vp9", true, 2560, 1440) {
		t.Fatal("chroma444 must stay on BGRA pipe")
	}
	if shouldUseWindowsDXGINV12Pipe("libvpx", false, 2560, 1440) {
		t.Fatal("BT.601 libvpx (VP8) must stay on BGRA pipe")
	}
	if shouldUseWindowsDXGINV12Pipe("libsvtav1", false, 1921, 1080) {
		t.Fatal("odd dimensions must not select NV12 pipe")
	}

	// Lock-screen/UAC errors must retry transiently; HDR/VideoProcessor errors fall back to BGRA DXGI.
	if shouldFallbackFromD3D11NV12StartError(errors.Join(media.ErrScreenLocked, errors.New("Winlogon"))) {
		t.Fatal("ErrScreenLocked must not fall back to BGRA DXGI")
	}
	if shouldFallbackFromD3D11NV12StartError(errors.Join(capture.ErrDXGIAccessLost, errors.New("access lost"))) {
		t.Fatal("ErrDXGIAccessLost must not fall back to BGRA DXGI")
	}
	if !shouldFallbackFromD3D11NV12StartError(errors.Join(media.ErrNativeUnavailable, errors.New("unsupported HDR format"))) {
		t.Fatal("ErrNativeUnavailable should fall back to BGRA DXGI")
	}

	// dxgi-nv12 must be treated identically to dxgi for privacy curtain, native timeout, and steady-pipe speed step-down.
	if !captureBackendSupportsPrivacyCurtain("windows", "dxgi-nv12") {
		t.Fatal("dxgi-nv12 must support Windows privacy curtain")
	}
	if !isNativeCaptureBackend("dxgi-nv12") {
		t.Fatal("dxgi-nv12 must be recognized as native capture backend")
	}
	if !canAutoStepDownEncoderSpeedForBackend("", "libsvtav1", protocol.EncoderSpeedQuality, "dxgi-nv12") {
		t.Fatal("dxgi-nv12 must allow steady-pipe software encoder speed step-down")
	}
}
