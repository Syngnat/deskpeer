package agentapp

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/rtcp"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestNextVideoBitrateScale(t *testing.T) {
	cases := []struct {
		current  int
		fraction uint8
		want     int
	}{
		{100, 0, 100},
		{100, 39, 85}, // 15% loss -> x0.85
		{80, 39, 68},
		{35, 39, 29},
		{15, 39, 12},
		{100, 64, 75}, // 25% -> x0.75
		{65, 72, 46},  // 28% -> x0.72
		{30, 72, 21},
		{100, 38, 86}, // 14% -> x0.86
		{80, 10, 80},  // 3% deadband
		{80, 6, 100},  // 2% -> grow x1.25+5
		{80, 3, 100},
		{15, 0, 23},
		{98, 0, 100},
		{0, 39, 85},
		{100, 200, 50}, // 78% -> never more than half per step
		{15, 127, 7},   // field log: old fixed -35 step went 15 -> 2
		{2, 200, 2},
	}
	for _, tc := range cases {
		if got := nextVideoBitrateScale(tc.current, tc.fraction); got != tc.want {
			t.Errorf("nextVideoBitrateScale(%d, %d) = %d, want %d", tc.current, tc.fraction, got, tc.want)
		}
	}
}

func TestBitrateAdaptationWaitsForFirstFrameAndSustainedLoss(t *testing.T) {
	disableSoftwareBitrateRestartGate(t)
	session := &liveSession{videoChanged: make(chan struct{}, 1)}
	session.videoBitrateScale.Store(100)

	session.adjustVideoBitrate(45)
	if got := int(session.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("bitrate scale changed before first frame: %d", got)
	}

	session.videoFrameSent.Store(true)
	session.videoFrameAt.Store(time.Now().Add(-6 * time.Second).UnixNano())

	// Fewer than 3 consecutive moderate-loss reports (~17%) must not trigger an FFmpeg restart.
	for i := 0; i < 2; i++ {
		session.adjustVideoBitrate(45)
	}
	if got := int(session.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("bitrate scale changed before 3 sustained moderate-loss reports: %d", got)
	}
	select {
	case <-session.videoChanged:
		t.Fatal("transient loss spike triggered encoder reconfigure")
	default:
	}

	// Third consecutive moderate-loss report reduces scale to 83 and reconfigures.
	session.adjustVideoBitrate(45)
	if got := int(session.videoBitrateScale.Load()); got != 83 {
		t.Fatalf("bitrate scale after sustained moderate loss = %d, want 83", got)
	}
	select {
	case <-session.videoChanged:
	default:
		t.Fatal("bitrate adaptation did not request encoder reconfigure")
	}

	// Severe loss (>= 25%, e.g. fraction 72 -> 28%) steps down x0.72 after 2 reports once the 5s severe cooldown elapses.
	session.lastBitrateChange.Store(time.Now().Add(-6 * time.Second).UnixNano())
	session.adjustVideoBitrate(72)
	if got := int(session.videoBitrateScale.Load()); got != 83 {
		t.Fatalf("bitrate scale changed after only 1 severe-loss report: %d", got)
	}
	session.adjustVideoBitrate(72)
	if got := int(session.videoBitrateScale.Load()); got != 59 {
		t.Fatalf("bitrate scale after sustained severe loss = %d, want 59", got)
	}
	select {
	case <-session.videoChanged:
	default:
		t.Fatal("severe loss adaptation did not request encoder reconfigure")
	}
}

func TestBitrateAdaptationResetsStreakAndEnforcesCooldown(t *testing.T) {
	disableSoftwareBitrateRestartGate(t)
	session := &liveSession{videoChanged: make(chan struct{}, 1)}
	session.videoBitrateScale.Store(100)
	session.videoFrameSent.Store(true)
	session.videoFrameAt.Store(time.Now().Add(-90 * time.Second).UnixNano())

	// Clean report (<= 2% loss) resets high-loss streak.
	session.adjustVideoBitrate(45)
	session.adjustVideoBitrate(5) // 1% loss -> clean reset
	for i := 0; i < 2; i++ {
		session.adjustVideoBitrate(45)
	}
	if got := int(session.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("clean report failed to reset streak: scale=%d", got)
	}

	// 3rd consecutive moderate-loss report drops scale to 83.
	session.adjustVideoBitrate(45)
	if got := int(session.videoBitrateScale.Load()); got != 83 {
		t.Fatalf("scale = %d, want 83", got)
	}
	<-session.videoChanged

	// Immediate further loss reports are suppressed during the 8s moderate / 5s severe cooldowns.
	for i := 0; i < 4; i++ {
		session.adjustVideoBitrate(45)
	}
	if got := int(session.videoBitrateScale.Load()); got != 83 {
		t.Fatalf("downscale bypassed moderate cooldown: scale=%d", got)
	}
	for i := 0; i < 4; i++ {
		session.adjustVideoBitrate(200)
	}
	if got := int(session.videoBitrateScale.Load()); got != 83 {
		t.Fatalf("downscale bypassed severe cooldown: scale=%d", got)
	}

	// After the 15s upscale cooldown, recovery stays held below the 85%
	// congestion ceiling (no useless +2% FFmpeg restart right back into 100%).
	session.lastBitrateChange.Store(time.Now().Add(-16 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired; i++ {
		session.adjustVideoBitrate(0)
	}
	if got := int(session.videoBitrateScale.Load()); got != 83 {
		t.Fatalf("scale bounced back into congestion wall before relax window: %d, want 83", got)
	}

	// Once the 90s ceiling relax window elapses without congestion, recovery
	// requires 8 low-loss reports and steps smoothly up to ceiling+10 (95%).
	session.bitrateMu.Lock()
	session.lastCongestionAt = time.Now().Add(-(rtcpBitrateCeilingRelaxWindow + time.Second))
	session.bitrateMu.Unlock()
	for i := 0; i < rtcpLowLossReportsRequired-1; i++ {
		session.adjustVideoBitrate(0)
	}
	if got := int(session.videoBitrateScale.Load()); got != 83 {
		t.Fatalf("upscale happened before %d low-loss reports: scale=%d", rtcpLowLossReportsRequired, got)
	}
	session.adjustVideoBitrate(0)
	if got := int(session.videoBitrateScale.Load()); got != 95 {
		t.Fatalf("scale after %d low-loss reports and relax window = %d, want 95", rtcpLowLossReportsRequired, got)
	}
}

func TestDeadbandReportsHoldHighLossStreakAndClearLowLossStreak(t *testing.T) {
	disableSoftwareBitrateRestartGate(t)
	session := &liveSession{videoChanged: make(chan struct{}, 2)}
	session.videoBitrateScale.Store(100)
	session.videoFrameSent.Store(true)
	session.videoFrameAt.Store(time.Now().Add(-90 * time.Second).UnixNano())

	// Alternating 17% (45) and 3-4% deadband (10) must HOLD highLossStreak
	// rather than zeroing it, so the 3rd high-loss report steps down to 83.
	session.adjustVideoBitrate(45) // streak=1
	session.adjustVideoBitrate(10) // 3% deadband -> holds streak=1
	session.adjustVideoBitrate(45) // streak=2
	session.adjustVideoBitrate(11) // 4% deadband -> holds streak=2
	if got := int(session.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("premature downscale before 3rd high-loss report: scale=%d", got)
	}
	session.adjustVideoBitrate(45) // streak=3 -> downscale to 83
	if got := int(session.videoBitrateScale.Load()); got != 83 {
		t.Fatalf("deadband zeroed highLossStreak instead of holding: scale=%d, want 83", got)
	}

	// Deadband report MUST still clear lowLossStreak so recovery pauses cleanly.
	session.lastBitrateChange.Store(time.Now().Add(-16 * time.Second).UnixNano())
	session.bitrateMu.Lock()
	session.lastCongestionAt = time.Now().Add(-(rtcpBitrateCeilingRelaxWindow + time.Second))
	session.bitrateMu.Unlock()
	for i := 0; i < rtcpLowLossReportsRequired-1; i++ {
		session.adjustVideoBitrate(0)
	}
	session.adjustVideoBitrate(10) // 3% deadband -> resets lowLossStreak=0
	session.adjustVideoBitrate(0)
	if got := int(session.videoBitrateScale.Load()); got != 83 {
		t.Fatalf("deadband failed to clear lowLossStreak: scale=%d, want 83", got)
	}
}

func TestAdaptiveBitrateCeilingPreventsSawtoothOscillation(t *testing.T) {
	disableSoftwareBitrateRestartGate(t)
	session := &liveSession{videoChanged: make(chan struct{}, 8)}
	session.videoBitrateScale.Store(100)
	session.videoFrameSent.Store(true)
	session.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	session.videoSettings.Store(&protocol.VideoSettings{
		Width:          1920,
		Height:         1080,
		FPS:            60,
		MaxBitrateKbps: 100_000,
	})

	// High-bitrate PLI storm at 100% (37.3 Mbps) with confirmed recent RTCP loss
	// (>= 5% within 10s) halves scale to 50% and records an 85% congestion ceiling
	// so recovery stops below the failing 100% wall.
	session.adjustVideoBitrate(26) // ~10% loss confirms real network congestion
	for i := 0; i < rtcpPLIStormThreshold; i++ {
		session.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		session.requestKeyframe()
	}
	if got := int(session.videoBitrateScale.Load()); got != 50 {
		t.Fatalf("scale after PLI storm = %d, want 50", got)
	}
	<-session.videoChanged

	// Clean reports recover 50 -> 67 -> 85 (capped at ceiling), then hold steady
	// with zero further FFmpeg restarts during the 90s stability window.
	session.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired; i++ {
		session.adjustVideoBitrate(0)
	}
	if got := int(session.videoBitrateScale.Load()); got != 67 {
		t.Fatalf("first recovery step = %d, want 67", got)
	}
	<-session.videoChanged

	session.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired; i++ {
		session.adjustVideoBitrate(0)
	}
	if got := int(session.videoBitrateScale.Load()); got != 85 {
		t.Fatalf("second recovery step = %d, want ceiling 85", got)
	}
	<-session.videoChanged

	// Even after another 20s and many clean reports, scale must stay pinned at 85
	// without re-triggering FFmpeg restarts into the 100% wall.
	session.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired*2; i++ {
		session.adjustVideoBitrate(0)
	}
	if got := int(session.videoBitrateScale.Load()); got != 85 {
		t.Fatalf("scale oscillated past ceiling: %d, want 85", got)
	}
	select {
	case <-session.videoChanged:
		t.Fatal("unexpected encoder restart while holding at congestion ceiling")
	default:
	}

	// Resetting ceiling (e.g. transport switch or user bitrate change) allows
	// full 100% recovery again.
	session.resetAdaptiveBitrateCeiling()
	session.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired; i++ {
		session.adjustVideoBitrate(0)
	}
	if got := int(session.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("scale after ceiling reset = %d, want 100", got)
	}
}

func TestKeyframeRequestDoesNotRestartEncoderAfterFirstFrame(t *testing.T) {
	session := &liveSession{videoChanged: make(chan struct{}, 1)}
	session.videoFrameSent.Store(true)
	session.requestKeyframe()
	select {
	case <-session.videoChanged:
		t.Fatal("post-first-frame PLI restarted the encoder")
	case <-time.After(20 * time.Millisecond):
	}
}

func TestKeyframeRequestDoesNotRestartEncoderBeforeFirstFrame(t *testing.T) {
	session := &liveSession{videoChanged: make(chan struct{}, 1)}
	session.requestKeyframe()
	select {
	case <-session.videoChanged:
		t.Fatal("pre-first-frame PLI restarted the encoder")
	case <-time.After(20 * time.Millisecond):
	}
}

func TestSustainedPLIStormTriggersEncoderRecovery(t *testing.T) {
	session := &liveSession{videoChanged: make(chan struct{}, 1)}
	session.videoFrameSent.Store(true)
	session.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())

	// Space requests >1s apart via lastKeyframeRequest override so we don't sleep 3 seconds.
	for i := 0; i < rtcpPLIStormThreshold-1; i++ {
		session.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		session.requestKeyframe()
		select {
		case <-session.videoChanged:
			t.Fatalf("PLI burst #%d triggered recovery early", i+1)
		default:
		}
	}

	session.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
	session.requestKeyframe()
	select {
	case <-session.videoChanged:
	case <-time.After(50 * time.Millisecond):
		t.Fatal("sustained PLI storm did not trigger encoder recovery")
	}

	// Second storm immediately after recovery must respect backoff.
	for i := 0; i < rtcpPLIStormThreshold; i++ {
		session.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		session.requestKeyframe()
	}
	select {
	case <-session.videoChanged:
		t.Fatal("PLI recovery bypassed backoff window")
	case <-time.After(20 * time.Millisecond):
	}
}

func TestReceiverReportFractionLostFiltersByActiveSSRC(t *testing.T) {
	packets := []rtcp.Packet{
		&rtcp.ReceiverReport{
			Reports: []rtcp.ReceptionReport{
				{SSRC: 1111, FractionLost: 254},
				{SSRC: 2222, FractionLost: 4},
			},
		},
		&rtcp.PictureLossIndication{MediaSSRC: 1111},
	}

	lost, hasLoss, hasPLI := receiverReportFractionLost(packets, 2222)
	if !hasLoss || lost != 4 {
		t.Fatalf("filtered report = (%d, %v), want (4, true)", lost, hasLoss)
	}
	if hasPLI {
		t.Fatal("expected PLI for inactive SSRC 1111 to be ignored")
	}

	// Unknown active SSRC falls back to aggregating all reception reports.
	allLost, allHasLoss, allHasPLI := receiverReportFractionLost(packets, 0)
	if !allHasLoss || allLost != (254+4)/2 || !allHasPLI {
		t.Fatalf("unfiltered report = (%d, %v, %v), want (129, true, true)", allLost, allHasLoss, allHasPLI)
	}

	// Matching none produces hasLoss=false.
	_, noneHasLoss, _ := receiverReportFractionLost(packets, 3333)
	if noneHasLoss {
		t.Fatal("expected hasLoss=false when no report matches expectedSSRC")
	}
}

func TestHighBitrateFastBackoffAndPLIStormStepDown(t *testing.T) {
	disableSoftwareBitrateRestartGate(t)
	session := &liveSession{videoChanged: make(chan struct{}, 2)}
	session.videoBitrateScale.Store(100)
	session.videoFrameSent.Store(true)
	session.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	session.videoSettings.Store(&protocol.VideoSettings{
		Width:          1920,
		Height:         1080,
		FPS:            60,
		MaxBitrateKbps: 100_000,
	})

	// High-bitrate (> 32 Mbps) halves after 2 moderate-loss reports (~17%).
	session.adjustVideoBitrate(45)
	if got := int(session.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("high-bitrate scale changed after 1 moderate report: %d", got)
	}
	session.adjustVideoBitrate(45)
	if got := int(session.videoBitrateScale.Load()); got != 50 {
		t.Fatalf("high-bitrate scale after 2 moderate reports = %d, want 50", got)
	}
	select {
	case <-session.videoChanged:
	default:
		t.Fatal("high-bitrate fast backoff did not trigger encoder reconfigure")
	}

	// Second wave after 5s cooldown: 50% of the 37.3 Mbps 1080p60 ceiling is no
	// longer "high bitrate", so it needs 3 moderate reports and steps x0.83.
	session.lastBitrateChange.Store(time.Now().Add(-9 * time.Second).UnixNano())
	session.adjustVideoBitrate(45)
	session.adjustVideoBitrate(45)
	session.adjustVideoBitrate(45)
	if got := int(session.videoBitrateScale.Load()); got != 41 {
		t.Fatalf("high-bitrate second wave scale = %d, want 41", got)
	}
	select {
	case <-session.videoChanged:
	default:
		t.Fatal("high-bitrate second backoff did not trigger encoder reconfigure")
	}

	// Sustained PLI storm at the 37.3 Mbps ceiling (> 24 Mbps threshold) halves scale 100 -> 50.
	session.videoBitrateScale.Store(100)
	for i := 0; i < rtcpPLIStormThreshold; i++ {
		session.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		session.requestKeyframe()
	}
	if got := int(session.videoBitrateScale.Load()); got != 50 {
		t.Fatalf("high-bitrate PLI storm scale = %d, want 50", got)
	}
	select {
	case <-session.videoChanged:
	default:
		t.Fatal("high-bitrate PLI storm did not trigger reconfigure")
	}

	// Standard 16 Mbps (<= 24 Mbps threshold) PLI storm restarts without reducing scale.
	normalSession := &liveSession{videoChanged: make(chan struct{}, 2)}
	normalSession.videoBitrateScale.Store(100)
	normalSession.videoFrameSent.Store(true)
	normalSession.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	normalSession.videoSettings.Store(&protocol.VideoSettings{
		Width:          1920,
		Height:         1080,
		FPS:            60,
		MaxBitrateKbps: 16_000,
	})
	for i := 0; i < rtcpPLIStormThreshold; i++ {
		normalSession.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		normalSession.requestKeyframe()
	}
	if got := int(normalSession.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("standard-bitrate PLI storm altered scale = %d, want 100", got)
	}
	select {
	case <-normalSession.videoChanged:
	default:
		t.Fatal("standard-bitrate PLI storm did not trigger reconfigure")
	}
}

func TestHighBitratePLIStormRequiresRecentLossToHalveScale(t *testing.T) {
	disableSoftwareBitrateRestartGate(t)
	newHighSession := func() *liveSession {
		s := &liveSession{videoChanged: make(chan struct{}, 2)}
		s.videoBitrateScale.Store(100)
		s.videoFrameSent.Store(true)
		s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
		s.videoSettings.Store(&protocol.VideoSettings{
			Width:          1920,
			Height:         1080,
			FPS:            60,
			MaxBitrateKbps: 100_000,
		})
		return s
	}

	// 1) Zero/low RTCP loss (< 5%): PLI storm restarts encoder without halving scale.
	clean := newHighSession()
	clean.adjustVideoBitrate(5) // ~1% loss (< 5% threshold)
	for i := 0; i < rtcpPLIStormThreshold; i++ {
		clean.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		clean.requestKeyframe()
	}
	if got := int(clean.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("clean-link high-bitrate PLI storm halved scale to %d, want 100", got)
	}
	select {
	case <-clean.videoChanged:
	default:
		t.Fatal("clean-link PLI storm did not trigger keyframe restart")
	}

	// 2) Stale loss (> 10s old): PLI storm restarts without halving scale.
	stale := newHighSession()
	stale.lastLossPct = 20
	stale.lastLossAt = time.Now().Add(-15 * time.Second)
	for i := 0; i < rtcpPLIStormThreshold; i++ {
		stale.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		stale.requestKeyframe()
	}
	if got := int(stale.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("stale-loss high-bitrate PLI storm halved scale to %d, want 100", got)
	}

	// 3) Fresh elevated loss (>= 5% within 10s): PLI storm halves scale 100 -> 50.
	congested := newHighSession()
	congested.adjustVideoBitrate(16) // 16*100/256 = 6% >= 5%
	for i := 0; i < rtcpPLIStormThreshold; i++ {
		congested.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		congested.requestKeyframe()
	}
	if got := int(congested.videoBitrateScale.Load()); got != 50 {
		t.Fatalf("congested high-bitrate PLI storm scale = %d, want 50", got)
	}
}

func TestHighBitrateRelayPLIStormStepsDownOnFirstStormWithoutReportedLoss(t *testing.T) {
	disableSoftwareBitrateRestartGate(t)
	s := &liveSession{videoChanged: make(chan struct{}, 2)}
	s.videoBitrateScale.Store(100)
	s.relayTransport.Store(true)
	s.relayMaxBitrateKbps.Store(200_000)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	s.videoSettings.Store(&protocol.VideoSettings{
		Width:          2560,
		Height:         1440,
		FPS:            60,
		MaxBitrateKbps: 100_000,
	})

	// First PLI storm on a high-bitrate wide TURN relay with 0% reported RTCP
	// loss (e.g. cold-start keyframe drops before first decoded frame) must step
	// down immediately instead of waiting for storm #2+ across 20-40s windows.
	for i := 0; i < rtcpPLIStormThreshold; i++ {
		s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		s.requestKeyframe()
	}
	if got := int(s.videoBitrateScale.Load()); got != rtcpPLIStormHighStepNum {
		t.Fatalf("wide TURN first PLI storm scale = %d, want %d", got, rtcpPLIStormHighStepNum)
	}
}

func TestAdaptiveBitrateCeilingProbeExponentialBackoff(t *testing.T) {
	disableSoftwareBitrateRestartGate(t)
	s := &liveSession{videoChanged: make(chan struct{}, 16)}
	s.videoBitrateScale.Store(100)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())

	// Initial congestion sets ceiling=85 with base relax window 90s.
	for i := 0; i < rtcpHighLossReportsRequired; i++ {
		s.adjustVideoBitrate(30) // ~11% loss -> 100 -> 89, ceiling=85
	}
	if s.ceilingRelaxWindowLocked() != 90*time.Second {
		t.Fatalf("initial relax window = %v, want 90s", s.ceilingRelaxWindowLocked())
	}
	s.videoBitrateScale.Store(85)

	// Probe #1 succeeds in raising ceiling 85 -> 95 after 90s, then hits congestion -> backoff doubles to 180s.
	s.lastCongestionAt = time.Now().Add(-95 * time.Second)
	s.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired; i++ {
		s.adjustVideoBitrate(0)
	}
	if got := int(s.videoBitrateScale.Load()); got != 95 {
		t.Fatalf("scale after 1st 90s ceiling probe = %d, want 95", got)
	}
	s.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpHighLossReportsRequired; i++ {
		s.adjustVideoBitrate(30)
	}
	if s.ceilingRelaxWindowLocked() != 180*time.Second {
		t.Fatalf("relax window after 1st failed probe = %v, want 180s", s.ceilingRelaxWindowLocked())
	}

	// At 120s (< 180s), ceiling must NOT relax yet.
	s.videoBitrateScale.Store(80)
	s.bitrateCeilingScale = 80
	s.lastCongestionAt = time.Now().Add(-120 * time.Second)
	s.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired; i++ {
		s.adjustVideoBitrate(0)
	}
	if got := int(s.videoBitrateScale.Load()); got != 80 {
		t.Fatalf("scale probed before 180s backoff expired: %d, want 80", got)
	}

	// At 185s (>= 180s), probe #2 fires (80 -> 90), then fails -> backoff doubles to 360s (cap).
	s.lastCongestionAt = time.Now().Add(-185 * time.Second)
	s.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired; i++ {
		s.adjustVideoBitrate(0)
	}
	if got := int(s.videoBitrateScale.Load()); got != 90 {
		t.Fatalf("scale after 180s ceiling probe = %d, want 90", got)
	}
	s.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpHighLossReportsRequired; i++ {
		s.adjustVideoBitrate(30)
	}
	if s.ceilingRelaxWindowLocked() != 360*time.Second {
		t.Fatalf("relax window after 2nd failed probe = %v, want 360s", s.ceilingRelaxWindowLocked())
	}

	// Probe #3 fails -> still capped at 360s.
	s.bitrateCeilingScale = 76
	s.videoBitrateScale.Store(76)
	s.lastCongestionAt = time.Now().Add(-365 * time.Second)
	s.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired; i++ {
		s.adjustVideoBitrate(0)
	}
	s.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpHighLossReportsRequired; i++ {
		s.adjustVideoBitrate(30)
	}
	if s.ceilingRelaxWindowLocked() != 360*time.Second {
		t.Fatalf("relax window after 3rd failed probe = %v, want capped 360s", s.ceilingRelaxWindowLocked())
	}

	// Resetting ceiling restores base 90s relax window.
	s.resetAdaptiveBitrateCeiling()
	if s.ceilingRelaxWindowLocked() != 90*time.Second {
		t.Fatalf("relax window after reset = %v, want 90s", s.ceilingRelaxWindowLocked())
	}
}

func TestRTCPCurrentEffectiveBitrateUsesEncoderAndChroma444Ceiling(t *testing.T) {
	videoCodecSupportMu.Lock()
	prevLoaded := videoCodecSupportLoaded
	prevData := videoCodecSupportData
	prevNeg := videoCodecSupportNegUntil
	videoCodecSupportLoaded = true
	videoCodecSupportNegUntil = time.Time{}
	videoCodecSupportData = videoCodecSupport{
		codecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		encoders: map[protocol.VideoCodec]string{
			protocol.VideoCodecAV1: "av1_nvenc",
			protocol.VideoCodecVP9: "libvpx-vp9",
		},
		encoderCandidates: map[protocol.VideoCodec][]string{
			protocol.VideoCodecAV1: {"av1_nvenc", "libsvtav1"},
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

	newSession := func(codec protocol.VideoCodec, w, h int, chroma string) *liveSession {
		s := &liveSession{
			agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
			videoChanged: make(chan struct{}, 4),
		}
		s.setVideoCodec(codec)
		s.videoBitrateScale.Store(100)
		s.videoFrameSent.Store(true)
		s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
		s.videoSettings.Store(&protocol.VideoSettings{
			Width:             w,
			Height:            h,
			FPS:               60,
			Codec:             codec,
			ChromaSubsampling: chroma,
			MaxBitrateKbps:    100_000,
		})
		return s
	}

	// 1080p60 (24M) and 1440p60 (32M) libvpx-vp9 4:4:4 with MaxBitrateKbps=100_000
	// must NOT report 37.3M / 66.4M hardware 0.30 bpp ceilings, so moderate 10%
	// loss does NOT fast-halve after 2 reports (both <= 32M threshold).
	for _, tc := range []struct {
		name         string
		w, h         int
		wantBps      int
		wantPLIScale int
	}{
		{"1080p60_vp9_444", 1920, 1080, 24_000_000, 50},
		{"1440p60_vp9_444", 2560, 1440, 32_000_000, 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSession(protocol.VideoCodecVP9, tc.w, tc.h, protocol.ChromaSubsampling444)
			if got := s.currentEffectiveBitrateBps(); got != tc.wantBps {
				t.Fatalf("currentEffectiveBitrateBps() = %d, want %d", got, tc.wantBps)
			}
			// Two moderate-loss reports (~10%, fraction=26) must NOT trigger >32M fast halving.
			s.adjustVideoBitrate(26)
			s.adjustVideoBitrate(26)
			if got := int(s.videoBitrateScale.Load()); got != 100 {
				t.Fatalf("scale changed after 2 moderate reports on %d bps stream: got %d, want 100", tc.wantBps, got)
			}
			// Third moderate report steps gently to 90 (not halved to 50).
			s.adjustVideoBitrate(26)
			if got := int(s.videoBitrateScale.Load()); got != 90 {
				t.Fatalf("scale after 3 moderate reports = %d, want 90 (gentle, not halved)", got)
			}
			<-s.videoChanged

			// Reset to 100%; confirmed PLI storm with fresh loss halves >= 24M streams (including exact 24 Mbps 1080p60 VP9 4:4:4).
			s.videoBitrateScale.Store(100)
			s.adjustVideoBitrate(26)
			for i := 0; i < rtcpPLIStormThreshold; i++ {
				s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
				s.requestKeyframe()
			}
			if got := int(s.videoBitrateScale.Load()); got != tc.wantPLIScale {
				t.Fatalf("PLI storm scale on %d bps VP9-444 stream = %d, want %d", tc.wantBps, got, tc.wantPLIScale)
			}
		})
	}

	// Hardware av1_nvenc 1440p60 with MaxBitrateKbps=100_000 retains full 0.30 bpp (66.36M)
	// and fast high-bitrate backoff.
	hw := newSession(protocol.VideoCodecAV1, 2560, 1440, "")
	if got := hw.currentEffectiveBitrateBps(); got != 66_355_200 {
		t.Fatalf("av1_nvenc 1440p60 currentEffectiveBitrateBps() = %d, want 66355200", got)
	}
	hw.adjustVideoBitrate(26)
	hw.adjustVideoBitrate(26)
	if got := int(hw.videoBitrateScale.Load()); got != 50 {
		t.Fatalf("av1_nvenc 66.4M scale after 2 moderate reports = %d, want 50", got)
	}
}

func TestABRClampsScaleFloorAndSkipsNoOpRestartsOnNarrowTURN(t *testing.T) {
	s := &liveSession{videoChanged: make(chan struct{}, 16)}
	s.relayTransport.Store(true)
	s.relayMaxBitrateKbps.Store(3200) // base auto bitrate = 2_304_000 bps -> minScale = 22
	s.videoBitrateScale.Store(100)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-30 * time.Second).UnixNano())
	s.videoSettings.Store(&protocol.VideoSettings{
		Width:  1920,
		Height: 1080,
		FPS:    60,
	})

	baseBps := s.currentBaseBitrateBps()
	if baseBps != 2_304_000 {
		t.Fatalf("baseBps = %d, want 2304000", baseBps)
	}
	wantMinScale := minVideoBitrateScaleForBase(baseBps)
	if wantMinScale != 22 {
		t.Fatalf("minScale = %d, want 22", wantMinScale)
	}

	// Repeated severe loss waves must step down to minScale (22) and STOP
	// restarting once the effective bitrate hits the floor (never plunging to 2%).
	restarts := 0
	for wave := 0; wave < 10; wave++ {
		s.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
		for i := 0; i < rtcpSevereLossReportsRequired; i++ {
			s.adjustVideoBitrate(200) // ~78% severe loss
		}
		select {
		case <-s.videoChanged:
			restarts++
		default:
		}
	}
	if got := int(s.videoBitrateScale.Load()); got != wantMinScale {
		t.Fatalf("scale after 10 severe loss waves = %d, want clamped floor %d", got, wantMinScale)
	}
	if s.bitrateCeilingScale < wantMinScale {
		t.Fatalf("bitrateCeilingScale = %d, must not plunge below floor %d", s.bitrateCeilingScale, wantMinScale)
	}
	// 100 -> 50 -> 25 -> 22 is at most 3 restarts (old code restarted 7+ times all the way to scale=2).
	if restarts > 3 {
		t.Fatalf("narrow TURN floor triggered %d restarts, want <= 3", restarts)
	}

	// Further loss at floor must produce zero restarts and leave scale untouched.
	s.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < 6; i++ {
		s.adjustVideoBitrate(200)
	}
	select {
	case <-s.videoChanged:
		t.Fatal("further loss at bitrate floor triggered a no-op encoder restart")
	default:
	}

	// Recovery after a single relax window immediately leaves the floor.
	s.bitrateMu.Lock()
	s.lastCongestionAt = time.Now().Add(-(rtcpBitrateCeilingRelaxWindow + time.Second))
	s.bitrateMu.Unlock()
	s.lastBitrateChange.Store(time.Now().Add(-20 * time.Second).UnixNano())
	for i := 0; i < rtcpLowLossReportsRequired; i++ {
		s.adjustVideoBitrate(0)
	}
	if got := int(s.videoBitrateScale.Load()); got <= wantMinScale {
		t.Fatalf("scale after first recovery probe = %d, want > %d", got, wantMinScale)
	}
}

func TestRTCPHandlesFIRAndMild5To9PercentLossAndSettleTokenPreservation(t *testing.T) {
	// 1) FIR triggers PLI path for matching SSRC and ignores mismatched SSRC.
	firPackets := []rtcp.Packet{
		&rtcp.FullIntraRequest{
			MediaSSRC: 0,
			FIR:       []rtcp.FIREntry{{SSRC: 2222, SequenceNumber: 1}},
		},
	}
	if _, _, hasPLI := receiverReportFractionLost(firPackets, 2222); !hasPLI {
		t.Fatal("expected FIR targeting active SSRC 2222 to trigger keyframe path")
	}
	if _, _, hasPLI := receiverReportFractionLost(firPackets, 9999); hasPLI {
		t.Fatal("expected FIR targeting inactive SSRC 2222 to be ignored for 9999")
	}

	// 2) Mild 5-9% sustained loss (fraction=18 -> 7%) trims gently after 4 reports, not on 1-3 reports.
	s := &liveSession{videoChanged: make(chan struct{}, 4)}
	s.videoBitrateScale.Store(100)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	for i := 0; i < rtcpMildLossReportsRequired-1; i++ {
		s.adjustVideoBitrate(18) // 7%
	}
	if got := int(s.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("mild 7%% loss changed scale early: got %d, want 100", got)
	}
	s.adjustVideoBitrate(18)
	if got := int(s.videoBitrateScale.Load()); got != 90 {
		t.Fatalf("mild 7%% sustained loss scale = %d, want 90", got)
	}

	// 3) PLI during settle window must NOT consume the 1s lastKeyframeRequest token.
	p := &liveSession{videoChanged: make(chan struct{}, 2)}
	p.videoFrameSent.Store(true)
	p.videoFrameAt.Store(time.Now().Add(-2 * time.Second).UnixNano()) // still settling (< 3s)
	p.requestKeyframe()
	if got := p.lastKeyframeRequest.Load(); got != 0 {
		t.Fatalf("unsettled PLI consumed lastKeyframeRequest token: %d", got)
	}
	// Immediately after settle completes, the very next PLI is counted.
	p.videoFrameAt.Store(time.Now().Add(-4 * time.Second).UnixNano())
	p.requestKeyframe()
	p.pliMu.Lock()
	burst := p.pliBurstCount
	p.pliMu.Unlock()
	if burst != 1 {
		t.Fatalf("first settled PLI burstCount = %d, want 1", burst)
	}
}

func TestConsecutivePLIStormsStepDownBitrateEvenWithZeroRTCPLoss(t *testing.T) {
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
	// Simulate NACK masking late losses so RTCP ReceiverReport reports 0% loss.
	s.adjustVideoBitrate(0)

	triggerStorm := func(expectRestart bool) {
		s.pliMu.Lock()
		s.lastPLIRecovery = time.Now().Add(-(rtcpPLIStormRecoveryBackoff + time.Second))
		s.pliMu.Unlock()
		for i := 0; i < rtcpPLIStormThreshold; i++ {
			s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
			s.requestKeyframe()
		}
		select {
		case <-s.videoChanged:
			if !expectRestart {
				t.Fatal("software keyframe restart repeated inside the cooldown window")
			}
		default:
			if expectRestart {
				t.Fatal("expected PLI storm to request encoder reconfigure")
			}
		}
	}

	// Storm #1 with lastLossPct==0: restarts without stepping down yet.
	triggerStorm(true)
	if got := int(s.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("scale after 1st zero-loss PLI storm = %d, want 100", got)
	}

	// Non-PLI encoder restart resets pliBurstCount/pliWindowStart without wiping pliStormCount.
	s.pliMu.Lock()
	s.pliBurstCount = 2
	s.pliWindowStart = time.Now()
	s.pliMu.Unlock()
	s.resetPLIBurstState()
	s.pliMu.Lock()
	if s.pliBurstCount != 0 || !s.pliWindowStart.IsZero() {
		s.pliMu.Unlock()
		t.Fatal("resetPLIBurstState did not clear burst count/window")
	}
	s.pliMu.Unlock()
	if got := s.recentPLIStormCount(time.Now()); got != 1 {
		t.Fatalf("recentPLIStormCount after resetPLIBurstState = %d, want 1", got)
	}

	// Storm #2 within rolling window with lastLossPct==0 MUST step down scale (100 -> 70).
	// The software keyframe restart is cooldown-bounded: one restart per 20s, any
	// further storm inside the window must still step the bitrate down instead of
	// tearing the encoder down again (that restart loop caused the 0 fps field bug).
	triggerStorm(false)
	if got := int(s.videoBitrateScale.Load()); got != 70 {
		t.Fatalf("scale after 2nd consecutive zero-loss PLI storm = %d, want 70", got)
	}
	if s.bitrateCeilingScale != 85 {
		t.Fatalf("congestion ceiling after 2nd PLI storm = %d, want 85", s.bitrateCeilingScale)
	}

	// Storm #3 steps down further (70 -> 52, since 70% of 24M = 16.8M < 24M uses 75% step).
	triggerStorm(false)
	if got := int(s.videoBitrateScale.Load()); got != 52 {
		t.Fatalf("scale after 3rd consecutive zero-loss PLI storm = %d, want 52", got)
	}

	// resetAdaptiveBitrateCeiling clears storm history.
	s.resetAdaptiveBitrateCeiling()
	if got := s.recentPLIStormCount(time.Now()); got != 0 {
		t.Fatalf("recentPLIStormCount after resetAdaptiveBitrateCeiling = %d, want 0", got)
	}

	// Uninitialized videoBitrateScale (0 meaning 100%) must also CAS cleanly on 2nd storm.
	s.videoBitrateScale.Store(0)
	triggerStorm(false)
	triggerStorm(false)
	if got := int(s.videoBitrateScale.Load()); got != 70 {
		t.Fatalf("scale from zero-initialized atomic after 2nd PLI storm = %d, want 70", got)
	}
}

// TestSoftwarePLIStormRestartIsCooldownBounded proves the 0 fps field fix:
// a software encoder (libsvtav1 / libvpx / libaom) can only answer a PLI by
// restarting, and every restart throws away the reference frames the controller
// needs. The very first storm may restart once, but a second storm inside
// rtcpSoftwareKeyframeRestartCooldown must NOT restart again (it used to loop:
// restart -> lost keyframe -> PLI -> restart, permanent 0 fps). After the
// cooldown a restart is allowed again so a genuinely stuck decoder can recover.
func TestSoftwarePLIStormRestartIsCooldownBounded(t *testing.T) {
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

	if !storm(0) {
		t.Fatal("first software PLI storm must restart the encoder for a keyframe")
	}
	if storm(time.Second) {
		t.Fatal("second software PLI storm inside the restart cooldown restarted the encoder (0 fps loop)")
	}
	if storm(rtcpSoftwareKeyframeRestartCooldown - time.Second) {
		t.Fatal("software restart cooldown expired too early")
	}
	if !storm(rtcpSoftwareKeyframeRestartCooldown + time.Second) {
		t.Fatal("software PLI storm after the cooldown should be allowed one restart")
	}
}

type fakeNativePLIEncoder struct {
	forceIDRCount atomic.Int32
}

func (f *fakeNativePLIEncoder) Backend() string { return "fake-native" }
func (f *fakeNativePLIEncoder) Encode(context.Context, media.FrameSurface) (media.EncodedPacket, error) {
	return media.EncodedPacket{}, nil
}
func (f *fakeNativePLIEncoder) SetBitrate(int64) error    { return nil }
func (f *fakeNativePLIEncoder) SetIntraRefresh(int) error { return nil }
func (f *fakeNativePLIEncoder) Close() error              { return nil }
func (f *fakeNativePLIEncoder) ForceIDR() error {
	f.forceIDRCount.Add(1)
	return nil
}

func TestRequestKeyframeTriggersFastNativeForceIDRWithRateLimit(t *testing.T) {
	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 4),
	}
	s.setVideoCodec(protocol.VideoCodecHEVC)
	enc := &fakeNativePLIEncoder{}
	s.nativeCtrl.setActive(enc, videoEncoderFingerprint{codec: protocol.VideoCodecHEVC, width: 1920, height: 1080, fps: 60}, 120, nil)

	// During the 3s encoder settle window, PLI must NOT fire ForceIDR (the
	// fresh encoder already emitted its initial keyframe; early ForceIDR caused
	// back-to-back IDR bursts and P2P packet loss storms).
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-500 * time.Millisecond).UnixNano())
	s.requestKeyframe()
	if got := enc.forceIDRCount.Load(); got != 0 {
		t.Fatalf("ForceIDR count during settle = %d, want 0", got)
	}

	// Once settled, the first PLI triggers ForceIDR immediately without restarting encoder.
	s.videoFrameAt.Store(time.Now().Add(-5 * time.Second).UnixNano())
	s.requestKeyframe()
	if got := enc.forceIDRCount.Load(); got != 1 {
		t.Fatalf("ForceIDR count after 1st settled PLI = %d, want 1", got)
	}
	select {
	case <-s.videoChanged:
		t.Fatal("1st native PLI should not trigger full encoder reconfigure/restart")
	default:
	}

	// Second PLI within 2s cooldown is suppressed (prevents 500ms IDR storms).
	s.requestKeyframe()
	if got := enc.forceIDRCount.Load(); got != 1 {
		t.Fatalf("ForceIDR count within 2s cooldown = %d, want 1", got)
	}

	// After 2s cooldown elapses, the next PLI triggers ForceIDR again, and 3
	// PLIs handled by ForceIDR must NOT tear down the healthy native encoder.
	for i := 0; i < 2; i++ {
		s.nativeCtrl.lastForceIDR.Store(time.Now().Add(-(rtcpNativeForceIDRCooldown + 50*time.Millisecond)).UnixNano())
		s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		s.requestKeyframe()
	}
	if got := enc.forceIDRCount.Load(); got != 3 {
		t.Fatalf("ForceIDR count after 3 spaced PLIs = %d, want 3", got)
	}
	select {
	case <-s.videoChanged:
		t.Fatal("3 native PLIs handled by ForceIDR must not restart hardware encoder")
	default:
	}

	// Sustained 5 PLIs still escalate to encoder reconfigure as a safety net.
	for i := 0; i < 2; i++ {
		s.nativeCtrl.lastForceIDR.Store(time.Now().Add(-(rtcpNativeForceIDRCooldown + 50*time.Millisecond)).UnixNano())
		s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		s.requestKeyframe()
	}
	select {
	case <-s.videoChanged:
	default:
		t.Fatal("5 sustained native PLIs should escalate to reconfigure safety net")
	}

	// Once cleared, PLI does not call ForceIDR on the inactive encoder.
	s.nativeCtrl.clearActive(enc)
	s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
	s.requestKeyframe()
	if got := enc.forceIDRCount.Load(); got != 5 {
		t.Fatalf("ForceIDR count after clearActive = %d, want 5", got)
	}
}
