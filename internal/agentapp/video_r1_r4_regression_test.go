package agentapp

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

// TestR1PooledPacerWireSeqContinuousAcrossCancelledQueueAndRestart guards R1.1:
// when procCtx cancels while batches are queued in rtpSendQueue and a restarted
// encoder reuses the same Packetizer, actual wire RTP sequence numbers must stay
// strictly contiguous with zero skipped numbers (and FEC onBlock must observe
// the exact wire sequence numbers).
func TestR1PooledPacerWireSeqContinuousAcrossCancelledQueueAndRestart(t *testing.T) {
	s := &liveSession{}
	pool := videostream.NewPacketPool(64)
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecAV1, 60)
	if err != nil {
		t.Fatalf("NewPacketizer: %v", err)
	}

	makeBatch := func(frameID uint16, numPkts int, ts uint32) pooledFrameBatch {
		pkts := make([]*videostream.PooledPacket, numPkts)
		for i := 0; i < numPkts; i++ {
			// Packetizer mints sequence numbers ahead of queueing into rtpSendQueue.
			pp := pool.Acquire()
			pp.Header = rtp.Header{
				Version:        2,
				PayloadType:    96,
				SequenceNumber: uint16(frameID*10 + uint16(i) + 1),
				Timestamp:      ts,
				Marker:         i == numPkts-1,
			}
			pp.PayloadLen = copy(pp.Buf[:], []byte{0x10, byte(frameID), byte(i)})
			pkts[i] = pp
		}
		_ = packetizer
		return pooledFrameBatch{
			packets:    pkts,
			frameID:    frameID,
			isKeyframe: frameID == 1 || frameID == 5,
		}
	}

	var mu sync.Mutex
	var wireSeqs []uint16

	// Run 1: enqueue 4 frame batches (20 packets). Cancel procCtx right after
	// batch 1 (5 packets) is written so batches 2, 3, 4 (15 packets) are drained
	// and discarded by runPooledPacerLoopWithWriter's defer without calling writeRTP.
	run1Ctx, run1Cancel := context.WithCancel(context.Background())
	q1 := make(chan pooledFrameBatch, 6)
	rec1 := make(chan []*videostream.PooledPacket, 8)
	done1 := make(chan error, 2)
	q1 <- makeBatch(1, 5, 9000)
	q1 <- makeBatch(2, 5, 10500)
	q1 <- makeBatch(3, 5, 12000)
	q1 <- makeBatch(4, 5, 13500)
	close(q1)

	pacer1 := newRTPStreamPacer(12_000_000, 0, 60, false)
	s.runPooledPacerLoopWithWriter(run1Ctx, protocol.VideoCodecAV1, pacer1, pool, q1, rec1, nil, false, 0, 60, func(pkt *rtp.Packet) error {
		mu.Lock()
		wireSeqs = append(wireSeqs, pkt.Header.SequenceNumber)
		count := len(wireSeqs)
		mu.Unlock()
		if count == 5 {
			run1Cancel()
		}
		return nil
	}, done1)
	run1Cancel()

	// Run 2 (FFmpeg restart): batch 5 had pre-minted packetizer seqs 51..55
	// (simulating the 15 discarded packets + restart gap). Wire seqs MUST resume
	// immediately at 6..10 with zero gap!
	q2 := make(chan pooledFrameBatch, 4)
	rec2 := make(chan []*videostream.PooledPacket, 6)
	done2 := make(chan error, 2)
	q2 <- makeBatch(5, 5, 15000)
	close(q2)

	pacer2 := newRTPStreamPacer(12_000_000, 0, 60, false)
	s.runPooledPacerLoopWithWriter(context.Background(), protocol.VideoCodecAV1, pacer2, pool, q2, rec2, nil, false, 0, 60, func(pkt *rtp.Packet) error {
		mu.Lock()
		wireSeqs = append(wireSeqs, pkt.Header.SequenceNumber)
		mu.Unlock()
		return nil
	}, done2)

	if len(wireSeqs) != 10 {
		t.Fatalf("wrote %d packets, want 10 (5 from run1 + 5 from run2): seqs=%v", len(wireSeqs), wireSeqs)
	}
	for i := 1; i < len(wireSeqs); i++ {
		want := uint16(wireSeqs[i-1] + 1)
		if wireSeqs[i] != want {
			t.Fatalf("wire RTP sequence gap between idx %d and %d: got %d after %d (all=%v)",
				i-1, i, wireSeqs[i], wireSeqs[i-1], wireSeqs)
		}
	}

	// Verify writePooledFrameWithBlockHookAndSeq mutates pkt.Header.SequenceNumber
	// BEFORE onBlock fires so FEC blockBaseSeq matches the exact wire sequence number.
	batchFEC := makeBatch(9, 4, 24000)
	defer pool.ReleaseAll(batchFEC.packets)
	var scratch rtp.Packet
	var sentFECSeqs []uint16
	var observedBaseSeq uint16
	var observedBlocks int
	pacer3 := newRTPStreamPacer(12_000_000, 0, 60, false)
	defer pacer3.stop()
	err = writePooledFrameWithBlockHookAndSeq(
		pacer3,
		context.Background(),
		batchFEC.packets,
		&scratch,
		func(pkt *rtp.Packet) error {
			sentFECSeqs = append(sentFECSeqs, pkt.Header.SequenceNumber)
			return nil
		},
		func(blockStart, blockEnd int) {
			observedBlocks++
			observedBaseSeq = batchFEC.packets[blockStart].Header.SequenceNumber
		},
		func() uint16 { return s.wireSeq.next(protocol.VideoCodecAV1) },
	)
	if err != nil {
		t.Fatalf("writePooledFrameWithBlockHookAndSeq: %v", err)
	}
	if observedBlocks != 1 || len(sentFECSeqs) != 4 || observedBaseSeq != sentFECSeqs[0] || sentFECSeqs[0] != uint16(wireSeqs[len(wireSeqs)-1]+1) {
		t.Fatalf("FEC blockBaseSeq mismatch: blocks=%d base=%d sent=%v prevEnd=%d",
			observedBlocks, observedBaseSeq, sentFECSeqs, wireSeqs[len(wireSeqs)-1])
	}
}

// TestR3SVTAV1PreservesSCMAtLowBitrateAndIntermediateAutoStepDown guards R3.4:
//  1. At constrained bitrates (<= 4 Mbps, e.g. ABR floor or narrow TURN at 60fps),
//     libsvtav1 must preserve scm=2 so desktop text avoids the scm=0 sharpness cliff.
//  2. Under moderate CPU pressure (downgrades == 1), auto step-down from quality
//     inserts an intermediate screen-content-preserving step (preset 8, scm=2,
//     tile-columns=2 — staying < preset 9 so SVT-AV1 v4.3.0 keeps screen-content
//     tools active and Auto-codec does not prematurely abandon AV1 for VP9),
//     normalizing to a public protocol wire speed on ControlVideoStatus.
func TestR3SVTAV1PreservesSCMAtLowBitrateAndIntermediateAutoStepDown(t *testing.T) {
	lowBitrate60 := strings.Join(videoEncoderArgsWithDimensions(protocol.VideoCodecAV1, "libsvtav1", 1920, 2_400_000, 60, false), " ")
	if !strings.Contains(lowBitrate60, "scm=2:") || strings.Contains(lowBitrate60, "scm=0:") {
		t.Fatalf("low-bitrate 60fps SVT-AV1 dropped scm=2: %s", lowBitrate60)
	}

	// Apple Silicon 10-core 1080p60 starts at quality, steps to balanced-scm on
	// downgrade #1, balanced on #2, and fast on #3.
	if got := resolveSVTAV1AutoSpeedForHost("", 1920, 1080, 60, 0, 10, "arm64", false); got != protocol.EncoderSpeedQuality {
		t.Fatalf("downgrade 0 = %q, want quality", got)
	}
	step1 := resolveSVTAV1AutoSpeedForHost("", 1920, 1080, 60, 1, 10, "arm64", false)
	if step1 != encoderSpeedBalancedSCM {
		t.Fatalf("downgrade 1 = %q, want %q", step1, encoderSpeedBalancedSCM)
	}
	if wire := wireEncoderSpeedActive(step1); wire != protocol.EncoderSpeedBalanced {
		t.Fatalf("wireEncoderSpeedActive(%q) = %q, want %q", step1, wire, protocol.EncoderSpeedBalanced)
	}
	if shouldSwitchSVTAV1ToVP9OnStepDown(protocol.VideoCodecAuto, "libsvtav1", step1, []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9}) {
		t.Fatal("Auto-codec must try balanced-scm (preset 8 + tile-columns=2) before abandoning AV1 for VP9")
	}
	base60 := videoEncoderArgsWithDimensions(protocol.VideoCodecAV1, "libsvtav1", 1920, 12_000_000, 60, false)
	step1Args := strings.Join(applyEncoderSpeed(base60, "libsvtav1", step1), " ")
	if !strings.Contains(step1Args, "-preset 8") || !strings.Contains(step1Args, "scm=2:") || !strings.Contains(step1Args, "tile-columns=2:") {
		t.Fatalf("intermediate step 1 args must keep scm=2 with preset 8 & tile-columns=2: %s", step1Args)
	}
	if !canAutoStepDownEncoderSpeedForBackend("", "libsvtav1", step1, "sck") {
		t.Fatal("intermediate step balanced-scm must still allow further step-down to balanced if CPU stays starved")
	}
	if got := resolveSVTAV1AutoSpeedForHost("", 1920, 1080, 60, 2, 10, "arm64", false); got != protocol.EncoderSpeedBalanced {
		t.Fatalf("downgrade 2 = %q, want balanced", got)
	}
	if got := resolveSVTAV1AutoSpeedForHost("", 1920, 1080, 60, 3, 10, "arm64", false); got != protocol.EncoderSpeedFast {
		t.Fatalf("downgrade 3 = %q, want fast", got)
	}
}

// TestR4DoubleCooldownBypassAndNoOpFloorApplyFixed guards R4.1 & R4.2:
//  1. Inside rtcpSoftwareKeyframeRestartCooldown when scale is already at the floor
//     (scaleChanged == false), skipSoftwareRestart must NOT fire a 3s rescue OR a
//     no-op trailing bitrate apply that burns softwareBitrateGate.
//  2. A pending settle-window PLI consumed right after a recent software restart
//     must respect rtcpSoftwareKeyframeRestartCooldown instead of arming a 6.2s loop.
func TestR4DoubleCooldownBypassAndNoOpFloorApplyFixed(t *testing.T) {
	prevRescue := rtcpSoftwareKeyframeRescueDelay
	rtcpSoftwareKeyframeRescueDelay = 30 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareKeyframeRescueDelay = prevRescue })

	prevBitrate := rtcpSoftwareBitrateRestartCooldown
	rtcpSoftwareBitrateRestartCooldown = 30 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareBitrateRestartCooldown = prevBitrate })

	videoCodecSupportMu.Lock()
	prevLoaded := videoCodecSupportLoaded
	prevData := videoCodecSupportData
	prevNeg := videoCodecSupportNegUntil
	videoCodecSupportLoaded = true
	videoCodecSupportNegUntil = time.Time{}
	videoCodecSupportData = videoCodecSupport{
		codecs:            []protocol.VideoCodec{protocol.VideoCodecAV1},
		encoders:          map[protocol.VideoCodec]string{protocol.VideoCodecAV1: "libsvtav1"},
		encoderCandidates: map[protocol.VideoCodec][]string{protocol.VideoCodecAV1: {"libsvtav1"}},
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
	t.Cleanup(func() {
		s.stopKeyframeRescueTimer()
		s.stopScaleApplyTimer()
		s.stopPendingKeyframeTimer()
		s.softwareBitrateGate.stop()
	})
	s.setVideoCodec(protocol.VideoCodecAV1)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	s.videoSettings.Store(&protocol.VideoSettings{
		Width:          1920,
		Height:         1080,
		FPS:            60,
		Codec:          protocol.VideoCodecAV1,
		MaxBitrateKbps: 100_000,
	})
	baseBps := s.currentBaseBitrateBps()
	floorScale := minVideoBitrateScaleForBase(baseBps)
	s.videoBitrateScale.Store(uint32(floorScale))

	// Case 1: Storm inside cooldown at the bitrate floor -> neither rescue nor
	// no-op scaleApply may restart the encoder.
	s.pliMu.Lock()
	s.lastSoftwareKeyframeAt = time.Now().Add(-2 * time.Second)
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
		t.Fatal("skipSoftwareRestart at bitrate floor bypassed 20s cooldown via rescue or no-op scaleApply")
	case <-time.After(120 * time.Millisecond):
	}
	s.scaleApplyMu.Lock()
	armedTimer := s.scaleApplyTimer
	s.scaleApplyMu.Unlock()
	if armedTimer != nil {
		t.Fatal("no-op bitrate floor storm armed scaleApplyTimer even though scale did not change")
	}

	// Case 2: Recent software restart + settle-window pendingKeyframe -> first
	// settled PLI inside cooldown must NOT bypass cooldown into a 6.2s rescue loop.
	s.pliMu.Lock()
	s.lastSoftwareKeyframeAt = time.Now().Add(-4 * time.Second)
	s.pliBurstCount = 0
	s.pliMu.Unlock()
	s.pendingKeyframe.Store(true)
	s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
	s.requestKeyframe()
	select {
	case <-s.videoChanged:
		t.Fatal("wasPending settled PLI bypassed rtcpSoftwareKeyframeRestartCooldown into rescue loop")
	case <-time.After(120 * time.Millisecond):
	}

	// Case 3: Rescue armed when lastSoftwareKeyframeAt was zero, then a storm
	// restart records lastSoftwareKeyframeAt BEFORE the rescue timer fires (and
	// before videoEncoderRunGen increments): the rescue callback MUST re-check
	// cooldown at fire time and abort without restarting or wiping pliBurstCount.
	// Hold s.pliMu across armKeyframeRescue and setting lastSoftwareKeyframeAt
	// so CI scheduler preemption cannot fire the 30ms callback before the storm
	// timestamp is recorded (armKeyframeRescue only locks s.keyframeRescueMu).
	s.pliMu.Lock()
	s.lastSoftwareKeyframeAt = time.Time{}
	s.pliBurstCount = 2
	s.lastKeyframeRequest.Store(time.Now().UnixNano())
	s.armKeyframeRescue()
	s.lastSoftwareKeyframeAt = time.Now()
	s.pliMu.Unlock()
	select {
	case <-s.videoChanged:
		t.Fatal("armKeyframeRescue fire callback bypassed cooldown when a storm restart raced ahead")
	case <-time.After(120 * time.Millisecond):
	}
	s.pliMu.Lock()
	gotBurst := s.pliBurstCount
	s.pliMu.Unlock()
	if gotBurst != 2 {
		t.Fatalf("aborted rescue wiped pliBurstCount = %d, want 2", gotBurst)
	}
}

// TestR4FractionalLossVisibleToFECAndBlocksMidStormUpscales guards R4.3:
//  1. fractionLost=1 (0.39%) and fractionLost=2 (0.78%) must not truncate to 0%
//     in currentPacketLossRate() and must enable FEC for small desktop P-frames.
//  2. Repeated PLI storms (>= 2) must enable FEC on small desktop P-frames (>= 2 pkts).
//  3. ABR must block upscales while fractionLost > 0, during an active PLI burst,
//     or while repeated PLI storms are active in the step-down window.
func TestR4FractionalLossVisibleToFECAndBlocksMidStormUpscales(t *testing.T) {
	disableSoftwareBitrateRestartGate(t)
	s := &liveSession{videoChanged: make(chan struct{}, 8)}
	s.videoBitrateScale.Store(50)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-20 * time.Second).UnixNano())
	s.lastBitrateChange.Store(time.Now().Add(-30 * time.Second).UnixNano())

	// fractionLost = 1 (~0.39%): previously truncated to 0 by int(1)*100/256!
	s.adjustVideoBitrate(1)
	if got := s.currentPacketLossRate(); got < 0.003 || got > 0.005 {
		t.Fatalf("currentPacketLossRate(fractionLost=1) = %f, want ~0.0039 (1/256)", got)
	}
	if !shouldEmitVideoFrameFEC(false, 3, s.currentPacketLossRate(), 0) {
		t.Fatal("0.39% fractional loss must enable P-frame FEC for 3-packet desktop P-frame")
	}
	if got := fecMinParityForFrame(false, 3, s.currentPacketLossRate(), 0); got < 1 {
		t.Fatalf("fecMinParityForFrame(3-pkt P-frame, 0.39%% loss) = %d, want >= 1", got)
	}
	// Repeated 0%-loss PLI storms (NACK-masked loss) also protect 3-pkt P-frames.
	if !shouldEmitVideoFrameFEC(false, 3, 0, 2) || fecMinParityForFrame(false, 3, 0, 2) < 1 {
		t.Fatal("repeated PLI storms (>=2) must enable FEC parity for small desktop P-frames")
	}

	// Sustained 0.39% loss (fractionLost=1) must NEVER trigger an ABR upscale.
	for i := 0; i < rtcpLowLossReportsRequired+4; i++ {
		s.adjustVideoBitrate(1)
	}
	if got := int(s.videoBitrateScale.Load()); got != 50 {
		t.Fatalf("ABR upscaled to %d during active 0.39%% packet loss (fractionLost=1)", got)
	}

	// However, an isolated single-packet loss (fractionLost=1) amidst clean
	// zero-loss reports with no PLIs must only gently decay lowLossStreak by 1
	// instead of pinning residential WAN links at the floor forever.
	for i := 0; i < rtcpLowLossReportsRequired-2; i++ {
		s.adjustVideoBitrate(0)
	}
	s.adjustVideoBitrate(1) // decays streak by 1 (not hard reset to 0)
	for i := 0; i < 3; i++ {
		s.adjustVideoBitrate(0)
	}
	if got := int(s.videoBitrateScale.Load()); got <= 50 {
		t.Fatalf("isolated single fractionLost=1 report pinned ABR at %d instead of recovering on subsequent clean reports", got)
	}
	s.videoBitrateScale.Store(50)
	s.lastBitrateChange.Store(time.Now().Add(-30 * time.Second).UnixNano())

	// Active PLI burst must block ABR upscale even at fractionLost=0.
	s.pliMu.Lock()
	s.pliBurstCount = 1
	s.pliWindowStart = time.Now()
	s.pliMu.Unlock()
	for i := 0; i < rtcpLowLossReportsRequired+4; i++ {
		s.adjustVideoBitrate(0)
	}
	if got := int(s.videoBitrateScale.Load()); got != 50 {
		t.Fatalf("ABR upscaled to %d during active PLI burst", got)
	}

	// Repeated PLI storms (>= 2 within 40s window) must block ABR upscale.
	s.pliMu.Lock()
	s.pliBurstCount = 0
	s.pliStormCount = 2
	s.lastPLIStormAt = time.Now()
	s.pliMu.Unlock()
	for i := 0; i < rtcpLowLossReportsRequired+4; i++ {
		s.adjustVideoBitrate(0)
	}
	if got := int(s.videoBitrateScale.Load()); got != 50 {
		t.Fatalf("ABR upscaled to %d during repeated PLI storms (stormCount=2)", got)
	}
}

// TestR4WANDirectStartupBurstPacingModerated guards R4.3 WAN pacing moderation:
// srflx <-> srflx WAN direct sessions with ~25 Mbps target must not blast
// startup keyframes or bursts at 50-75 Mbps into residential uplinks.
func TestR4WANDirectStartupBurstPacingModerated(t *testing.T) {
	ls := &liveSession{videoChanged: make(chan struct{}, 4)}
	relay, _, _ := ls.applySelectedCandidatePair(
		webrtc.ICECandidateTypeSrflx, "120.229.121.120",
		webrtc.ICECandidateTypeSrflx, "14.216.14.164",
		nil,
	)
	if relay || !ls.wanDirectTransport.Load() {
		t.Fatalf("srflx<->srflx pair: relay=%v wanDirect=%v, want false & true", relay, ls.wanDirectTransport.Load())
	}

	pacer := newRTPStreamPacerForTransport(24_883_200, 0, 60, false, true)
	if pacer.rateBps > 38_000_000 {
		t.Fatalf("WAN direct 24.88M burst rate = %d bps, want <= 38 Mbps (was 74.6 Mbps)", pacer.rateBps)
	}
	if pacer.largeFrameRateBps > 32_000_000 {
		t.Fatalf("WAN direct 24.88M keyframe rate = %d bps, want <= 32 Mbps (was 49.8 Mbps)", pacer.largeFrameRateBps)
	}
	// First startup frame (even a medium keyframe) stays capped at <= 32 Mbps.
	smallStart := []*rtp.Packet{{Payload: make([]byte, 1000)}}
	if got := pacer.selectFrameRateBps(time.Now(), smallStart); got > rtpWANStartupMaxRateBps {
		t.Fatalf("WAN startup frame pacing rate = %d bps, want <= %d bps", got, rtpWANStartupMaxRateBps)
	}

	// Dynamic bitrate updates via updateStreamPacerRate MUST preserve wanDirect
	// caps instead of reverting to LAN P2P 48 Mbps ceilings.
	updateStreamPacerRate(pacer, 24_883_200, 0, 60, false)
	if !pacer.wanDirect {
		t.Fatal("updateStreamPacerRate cleared wanDirect flag")
	}
	if pacer.rateBps > 38_000_000 {
		t.Fatalf("WAN direct rateBps after dynamic update = %d bps, want <= 38 Mbps", pacer.rateBps)
	}
	if pacer.largeFrameRateBps > 32_000_000 {
		t.Fatalf("WAN direct largeFrameRateBps after dynamic update = %d bps, want <= 32 Mbps", pacer.largeFrameRateBps)
	}

	// Late srflx <-> srflx detection after streamPacer starts in LAN mode must
	// dynamically tighten an active pacer inside runPooledPacerLoopWithWriter.
	lanPacer := newRTPStreamPacerForTransport(24_883_200, 0, 60, false, false)
	if lanPacer.wanDirect || lanPacer.rateBps <= 38_000_000 {
		t.Fatalf("expected LAN initial pacer > 38 Mbps, got wanDirect=%v rate=%d", lanPacer.wanDirect, lanPacer.rateBps)
	}
	pool := videostream.NewPacketPool(4)
	q := make(chan pooledFrameBatch, 2)
	rec := make(chan []*videostream.PooledPacket, 2)
	doneCh := make(chan error, 1)
	pkt := pool.Acquire()
	pkt.PayloadLen = 100
	q <- pooledFrameBatch{packets: []*videostream.PooledPacket{pkt}}
	close(q)
	ls.runPooledPacerLoopWithWriter(context.Background(), protocol.VideoCodecAV1, lanPacer, pool, q, rec, nil, false, 0, 60, func(*rtp.Packet) error { return nil }, doneCh)
	if !lanPacer.wanDirect || lanPacer.rateBps > 38_000_000 {
		t.Fatalf("late wanDirectTransport flip did not tighten active pacer: wanDirect=%v rateBps=%d", lanPacer.wanDirect, lanPacer.rateBps)
	}
}
