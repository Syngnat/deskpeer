package agentapp

import (
	"context"
	"time"

	"github.com/pion/rtp"

	"syngnat.top/deskpeer/internal/videostream"
)

// RTP pacing.
//
// The previous plan squeezed every frame into at most min(frameInterval/2,
// 10ms). A 1080p keyframe (150–300 KB) therefore left the host at 120–240 Mbps
// instantaneous rate, overflowing home-router / ISP shaper / TURN relay
// queues. The lost keyframe packets produced RTP gaps, the controller waited
// for the next keyframe (up to 2 s of frozen video) and sent PLIs, the agent
// counted a "PLI storm", restarted the encoder (another keyframe burst) and
// halved the bitrate — the FPS collapse and blur users reported.
//
// Frames are now sent at a multiple of the encoder target bitrate: 2x on P2P
// (ordinary frames finish inside one frame interval while keyframes spread
// over <= 4 intervals) and 1.2x on TURN relay (so a 2.8 Mbps stream paces at
// 3.36 Mbps video / ~3.7 Mbps wire, never overflowing a 4 Mbps TURN server
// even on keyframes).
const (
	// rtpPacingFactor: wide TURN and legacy stateless pacing drain at 2x target;
	// P2P stream pacing uses rtpP2PPacingFactorNum (3x) for normal P-frames so
	// active 60/90/120fps mouse-move / scroll bursts clear in <1 frame, and
	// rtpP2PLargeFramePacingFactorNum (2x) for large keyframes (> 120 KB) so
	// keyframes drain smoothly without pinning largeBurstActive or stalling
	// high-refresh capture loops.
	rtpPacingFactorNum              = 2
	rtpPacingFactorDen              = 1
	rtpP2PPacingFactorNum           = 3
	rtpP2PPacingFactorDen           = 1
	rtpP2PLargeFramePacingFactorNum = 2
	rtpP2PLargeFramePacingFactorDen = 1
	// rtpRelayPacingFactor: TURN relay drains at 1.1x target so even the
	// 3.2 Mbps relay ceiling stays under 4.0 Mbps on the wire (including
	// ~8–10% RTP/SRTP/TURN/UDP/IP overhead) during keyframe bursts.
	rtpRelayPacingFactorNum = 11
	rtpRelayPacingFactorDen = 10
	// rtpMinPacingBps keeps very low P2P targets from stretching small frames.
	rtpMinPacingBps = 6_000_000
	// rtpRelayMinPacingBps avoids bursting above a 4 Mbps TURN server when
	// targetBps is low (e.g. 2.8 Mbps default or file-transfer 1.8 Mbps).
	rtpRelayMinPacingBps = 2_000_000
	// rtpMinFrameSendWindowCap / rtpMaxFrameSendWindowCap bound how long a
	// single P2P (key)frame may be spread: about four frame intervals.
	rtpMinFrameSendWindowCap = 90 * time.Millisecond
	rtpMaxFrameSendWindowCap = 150 * time.Millisecond
	// rtpRelayFrameSendWindowCap gives TURN keyframes enough room to drain
	// cleanly at 1.1x target (e.g. 133 KB @ 3.52 Mbps = 302 ms).
	rtpRelayFrameSendWindowCap = 350 * time.Millisecond
	// rtpPacingBurstPackets are sent back to back before pacing starts.
	rtpPacingBurstPackets = 4
	// rtpPacingMinSleep avoids sub-millisecond sleeps that the OS rounds up.
	rtpPacingMinSleep = time.Millisecond
	// rtpWireOverheadBytes estimates IP + UDP + TURN ChannelData + SRTP auth
	// tag + RTP header framing added on the wire beyond Packet.MarshalSize().
	rtpWireOverheadBytes = 56
	// rtpRelayBurstPackets caps back-to-back burst packets on narrow TURN nodes
	// so small coturn token buckets (e.g. max-bps=400000 = 3.2 Mbps) never drop.
	rtpRelayBurstPackets = 2
	// rtpRelayWireCeilingNum / Den keeps tight-relay wire rate strictly under
	// the node's session cap (94%) so audio/control/RTCP retain headroom.
	rtpRelayWireCeilingNum = 94
	rtpRelayWireCeilingDen = 100
	// rtpLargeFrameWireBytes / rtpLargeFramePackets separate normal P-frames
	// (3x P2P burst for sub-frame mouse-move/scroll drain) from large keyframes
	// (2x P2P drain so 20-30 Mbps home broadband uplinks stay 0% drop-tail).
	rtpLargeFrameWireBytes = 120 * 1024
	rtpLargeFramePackets   = 100
	// rtpCatchupMaxRateBps bounds P2P/wide-relay catch-up pacing when an
	// oversized keyframe crosses frameDeadline so tail packets drain smoothly
	// instead of dumping at line rate into home router uplinks.
	rtpCatchupMaxRateBps = 40_000_000
	// rtpP2PMaxBurstPacingBps / rtpP2PLargeFrameMaxPacingBps prevent high-bitrate
	// targets (e.g. 25-37 Mbps) from multiplying 3x into 75-110 Mbps bursts, while
	// WAN direct (srflx/prflx) sessions further moderate startup and large-frame
	// bursts so residential WAN uplinks are not hammered at 50-75 Mbps.
	rtpP2PMaxBurstPacingBps      = 48_000_000
	rtpP2PLargeFrameMaxPacingBps = 48_000_000
	rtpWANMaxBurstPacingBps      = 36_000_000
	rtpWANLargeFrameMaxPacingBps = 24_000_000
	rtpP2PStartupCalmFrames      = 3
	rtpWANStartupMaxRateBps      = 24_000_000
	// Wide TURN relays (e.g. 200 Mbps Shenzhen relay at ~120 ms RTT) still
	// traverse residential WAN uplinks (typically 15-35 Mbps cross-ISP upload).
	// Calm initial keyframes at <= 16 Mbps (wide TURN) / <= 32 Mbps (WAN P2P),
	// counting only keyframes/burst frames over at most rtpStartupCalmMaxWindow
	// (6 s) rather than burning out in 50 ms on tiny 60 fps P-frames, and cap
	// wide-TURN heavy P-frame bursts (> 48 KB / > 40 pkts) + large keyframes at
	// <= 22 Mbps so high targets (e.g. 33-66 Mbps 1440p60) do not burst at
	// 50-94 Mbps into home routers and trigger rtp_gap / truncated_frame stalls.
	rtpWideRelayStartupCalmFrames      = 4
	rtpStartupCalmMaxWindow            = 6 * time.Second
	rtpWideRelayStartupMaxRateBps      = 16_000_000
	rtpWideRelayLargeFrameMaxPacingBps = 22_000_000
	rtpWideRelayBurstFrameWireBytes    = 48 * 1024
	rtpWideRelayBurstFramePackets      = 40
)

// rtpStreamPacer is a stateful inter-frame leaky-bucket wire pacer. Unlike
// stateless per-frame pacing (which reset its clock on every frame, skipped
// pacing on <= 4-packet frames, and ignored SRTP/TURN/UDP/IP wire overhead),
// rtpStreamPacer bounds continuous wire rate across consecutive frames.
type rtpStreamPacer struct {
	targetBps            int
	rateBps              int
	largeFrameRateBps    int
	sustainedFloorBps    int
	activeFrameRateBps   int
	startupFramesLeft    int
	startupMaxRateBps    int
	startupCalmStarted   time.Time
	rateWindowStart      time.Time
	rateWindowBytes      int64
	sustainedBps         int
	wanDirect            bool
	wideRelay            bool
	burstWindow          time.Duration
	maxBacklog           time.Duration
	largeFrameMaxBacklog time.Duration
	tightRelay           bool
	debtEnd              time.Time
	largeBurstActive     bool
	timer                *time.Timer
}

func rtpStreamPacingRateBps(targetBps, relayNodeMaxKbps int, relay bool) int {
	if relay {
		relayCapBps := effectiveRelayCapBps(relayNodeMaxKbps)
		wireCeiling := max(minVideoBitrateBps, relayCapBps*rtpRelayWireCeilingNum/rtpRelayWireCeilingDen)
		if isTightRelayPacingForCap(relayNodeMaxKbps, relay) {
			targetRate := max(rtpRelayMinPacingBps, targetBps*128/100)
			// Never pace above wireCeiling (94%) on TURN relays: exceeding the
			// node's session cap (e.g. 3.2 Mbps coturn max-bps) triggers
			// immediate policer tail drops. Auto targets (72%) drain at 1.28x
			// (~92% of relayCapBps) and explicit presets (capped at 80%) drain at
			// wireCeiling (94%), giving genuine headroom above +5% CBR overshoot
			// plus ~10% wire framing so rtpSendQueue never pegs full during drag.
			wireFloor := max(minVideoBitrateBps, targetBps*108/100)
			return min(wireCeiling, max(wireFloor, targetRate))
		}
		rate := max(rtpMinPacingBps, targetBps*rtpPacingFactorNum/rtpPacingFactorDen)
		wanCap := max(rtpWANMaxBurstPacingBps, targetBps*3/2)
		if rate > wanCap {
			rate = wanCap
		}
		if relayCapBps > 0 && rate > wireCeiling {
			return wireCeiling
		}
		return rate
	}
	rate := max(rtpMinPacingBps, targetBps*rtpP2PPacingFactorNum/rtpP2PPacingFactorDen)
	if rate > rtpP2PMaxBurstPacingBps {
		rate = max(rtpP2PMaxBurstPacingBps, targetBps*3/2)
	}
	return rate
}

func newRTPStreamPacer(targetBps, relayNodeMaxKbps, fps int, relay bool) *rtpStreamPacer {
	return newRTPStreamPacerForTransport(targetBps, relayNodeMaxKbps, fps, relay, false)
}

func newRTPStreamPacerForTransport(targetBps, relayNodeMaxKbps, fps int, relay, wanDirect bool) *rtpStreamPacer {
	tightRelay := isTightRelayPacingForCap(relayNodeMaxKbps, relay)
	rateBps := rtpStreamPacingRateBps(targetBps, relayNodeMaxKbps, relay)
	largeRateBps := rateBps
	sustainedFloorBps := 0
	startupFrames := 0
	startupMaxRateBps := 0
	if !relay {
		largeCandidate := max(rtpMinPacingBps, targetBps*rtpP2PLargeFramePacingFactorNum/rtpP2PLargeFramePacingFactorDen)
		if largeCandidate > rtpP2PLargeFrameMaxPacingBps {
			largeCandidate = max(rtpP2PLargeFrameMaxPacingBps, targetBps*5/4)
		}
		if wanDirect {
			if rateBps > rtpWANMaxBurstPacingBps {
				rateBps = rtpWANMaxBurstPacingBps
			}
			if largeCandidate > rtpWANLargeFrameMaxPacingBps {
				largeCandidate = rtpWANLargeFrameMaxPacingBps
			}
			sustainedFloorBps = min(max(rtpWANLargeFrameMaxPacingBps, targetBps*11/10), rtpP2PMaxBurstPacingBps)
			startupFrames = rtpP2PStartupCalmFrames
			startupMaxRateBps = rtpWANStartupMaxRateBps
		}
		largeRateBps = min(rateBps, largeCandidate)
	} else if !tightRelay {
		largeRateBps = min(rateBps, rtpWideRelayLargeFrameMaxPacingBps)
		startupFrames = rtpWideRelayStartupCalmFrames
		startupMaxRateBps = rtpWideRelayStartupMaxRateBps
	}
	burstPkts := rtpPacingBurstPackets
	if tightRelay {
		burstPkts = rtpRelayBurstPackets
	}
	burstBytes := burstPkts * (videostream.RTPMTU + rtpWireOverheadBytes)
	burstWindow := time.Duration(int64(burstBytes) * 8 * int64(time.Second) / int64(rateBps))
	maxBacklog := rtpFrameSendWindowCap(fps, tightRelay)
	return &rtpStreamPacer{
		targetBps:            targetBps,
		rateBps:              rateBps,
		largeFrameRateBps:    largeRateBps,
		sustainedFloorBps:    sustainedFloorBps,
		startupFramesLeft:    startupFrames,
		startupMaxRateBps:    startupMaxRateBps,
		wanDirect:            wanDirect && !relay,
		wideRelay:            relay && !tightRelay,
		burstWindow:          burstWindow,
		maxBacklog:           maxBacklog,
		largeFrameMaxBacklog: max(maxBacklog, rtpRelayFrameSendWindowCap),
		tightRelay:           tightRelay,
	}
}

func isLargeRTPFrame(packets []*rtp.Packet) bool {
	return exceedsRTPFrameThreshold(packets, rtpLargeFramePackets, rtpLargeFrameWireBytes)
}

func exceedsRTPFrameThreshold(packets []*rtp.Packet, maxPackets, maxWireBytes int) bool {
	if len(packets) > maxPackets {
		return true
	}
	wireBytes := 0
	for _, packet := range packets {
		if packet == nil {
			continue
		}
		wireBytes += packet.MarshalSize() + rtpWireOverheadBytes
		if wireBytes > maxWireBytes {
			return true
		}
	}
	return false
}

func (p *rtpStreamPacer) isBurstRTPFrame(packets []*rtp.Packet) bool {
	if p != nil && (p.wideRelay || p.wanDirect) {
		return exceedsRTPFrameThreshold(packets, rtpWideRelayBurstFramePackets, rtpWideRelayBurstFrameWireBytes)
	}
	return isLargeRTPFrame(packets)
}

func (p *rtpStreamPacer) frameRateBps(packets []*rtp.Packet) int {
	if p == nil {
		return 0
	}
	if p.largeFrameRateBps > 0 && p.largeFrameRateBps < p.rateBps && p.isBurstRTPFrame(packets) {
		return p.largeFrameRateBps
	}
	return p.rateBps
}

// selectRateForFrame picks the pacing rate for a frame arriving at now.
// Large keyframes (and heavy >48 KB bursts on wide TURN relays) drop to
// largeFrameRateBps and hold it while their backlog drains (now < debtEnd) so
// queued catch-up P-frames do not burst into an already-warm home uplink buffer;
// once debtEnd clears, normal small P-frames resume full low-latency drain.
// For both wide TURN (<= 16 Mbps) and WAN direct P2P (<= 32 Mbps), startup
// calming counts only keyframes/burst frames (bounded by rtpStartupCalmMaxWindow
// = 6 s) so tiny 60 fps P-frames do not burn out the startup calm window in
// 50 ms before the first PLI recovery IDR even fires.
func (p *rtpStreamPacer) observeFrameBytes(now time.Time, wireBytes int64) {
	if p == nil || wireBytes <= 0 || !p.wanDirect {
		return
	}
	const (
		sustainedWindow = 500 * time.Millisecond
		sustainedReset  = 2 * time.Second
	)
	if p.rateWindowStart.IsZero() || now.Sub(p.rateWindowStart) > sustainedReset {
		p.rateWindowStart = now
		p.rateWindowBytes = wireBytes
		p.sustainedBps = 0
		return
	}
	p.rateWindowBytes += wireBytes
	if elapsed := now.Sub(p.rateWindowStart); elapsed >= sustainedWindow {
		p.sustainedBps = int(p.rateWindowBytes * 8 * int64(time.Second) / int64(elapsed))
		p.rateWindowStart = now
		p.rateWindowBytes = 0
	}
}

func (p *rtpStreamPacer) wanSustainedHighRateActive() bool {
	if p == nil || !p.wanDirect || p.sustainedFloorBps <= p.largeFrameRateBps {
		return false
	}
	return p.sustainedBps > rtpWANLargeFrameMaxPacingBps*85/100
}

func (p *rtpStreamPacer) selectRateForFrameWithBytes(now time.Time, wireBytes int64, isBurst, isKeyframe bool) int {
	p.observeFrameBytes(now, wireBytes)
	return p.selectRateForFrame(now, isBurst, isKeyframe)
}

func (p *rtpStreamPacer) selectRateForFrame(now time.Time, isBurst, isKeyframe bool) int {
	if p == nil {
		return 0
	}
	if !now.Before(p.debtEnd) {
		p.largeBurstActive = false
	}
	sustainedHigh := !isKeyframe && p.wanSustainedHighRateActive()
	if !p.tightRelay && (isKeyframe || (isBurst && !sustainedHigh)) {
		p.largeBurstActive = true
	}
	if p.startupFramesLeft > 0 {
		if p.startupCalmStarted.IsZero() {
			p.startupCalmStarted = now
		} else if now.Sub(p.startupCalmStarted) >= rtpStartupCalmMaxWindow {
			p.startupFramesLeft = 0
		}
	}
	if p.startupFramesLeft > 0 {
		if isBurst || isKeyframe {
			p.startupFramesLeft--
		}
		capRate := p.startupMaxRateBps
		if capRate <= 0 {
			capRate = rtpWANStartupMaxRateBps
		}
		var rate int
		if p.largeFrameRateBps > 0 {
			rate = min(p.largeFrameRateBps, capRate)
		} else {
			rate = min(p.rateBps, capRate)
		}
		p.activeFrameRateBps = rate
		return rate
	}
	rate := p.rateBps
	if isKeyframe && p.wanDirect && p.largeFrameRateBps > 0 && p.largeFrameRateBps < rate {
		rate = p.largeFrameRateBps
	} else if sustainedHigh {
		rate = max(rate, p.sustainedFloorBps)
	} else if p.largeBurstActive && p.largeFrameRateBps > 0 && p.largeFrameRateBps < p.rateBps {
		rate = p.largeFrameRateBps
	}
	p.activeFrameRateBps = rate
	return rate
}

func (p *rtpStreamPacer) parityRateBps() int {
	if p == nil {
		return 0
	}
	if p.activeFrameRateBps > 0 {
		return p.activeFrameRateBps
	}
	rateBps := p.rateBps
	if p.largeBurstActive && p.largeFrameRateBps > 0 && p.largeFrameRateBps < rateBps {
		rateBps = p.largeFrameRateBps
	}
	return rateBps
}

func rtpPacketsWireBytes(packets []*rtp.Packet) int64 {
	var total int64
	for _, packet := range packets {
		if packet == nil {
			continue
		}
		total += int64(packet.MarshalSize() + rtpWireOverheadBytes)
	}
	return total
}

func (p *rtpStreamPacer) selectFrameRateBps(now time.Time, packets []*rtp.Packet) int {
	if p == nil {
		return 0
	}
	return p.selectRateForFrameWithBytes(now, rtpPacketsWireBytes(packets), p.isBurstRTPFrame(packets), false)
}

func (p *rtpStreamPacer) catchupRateBps(rateBps int) int {
	catchup := rtpCatchupPacingRateBps(rateBps)
	if p != nil && p.wideRelay && p.largeFrameRateBps > 0 {
		capRate := max(rateBps, p.largeFrameRateBps)
		if catchup > capRate {
			return capRate
		}
	}
	if p != nil && p.wanDirect && p.largeFrameRateBps > 0 {
		capRate := max(rateBps, p.largeFrameRateBps)
		if p.wanSustainedHighRateActive() && p.sustainedFloorBps > capRate {
			capRate = p.sustainedFloorBps
		} else if !p.largeBurstActive && rateBps > p.largeFrameRateBps && p.rateBps > capRate {
			capRate = p.rateBps
		}
		if catchup > capRate {
			return capRate
		}
	}
	return catchup
}

func (p *rtpStreamPacer) schedulePacket(now time.Time, wireBytes int) time.Time {
	if p == nil {
		return now
	}
	return p.schedulePacketAtRate(now, wireBytes, p.rateBps)
}

func (p *rtpStreamPacer) frameBacklogCap() time.Duration {
	if p == nil {
		return 0
	}
	backlogCap := p.maxBacklog
	if p.largeBurstActive && p.largeFrameMaxBacklog > backlogCap {
		backlogCap = p.largeFrameMaxBacklog
	}
	return backlogCap
}

func (p *rtpStreamPacer) schedulePacketAtRate(now time.Time, wireBytes, rateBps int) time.Time {
	if p == nil || rateBps <= 0 || wireBytes <= 0 {
		return now
	}
	if p.debtEnd.Before(now) {
		p.debtEnd = now
	}
	pktDur := time.Duration(int64(wireBytes) * 8 * int64(time.Second) / int64(rateBps))
	sendAt := p.debtEnd.Add(-p.burstWindow)
	if sendAt.Before(now) {
		sendAt = now
	}
	backlogCap := p.frameBacklogCap()
	maxSendAt := now.Add(backlogCap)
	if backlogCap > 0 && sendAt.After(maxSendAt) {
		sendAt = maxSendAt
	}
	p.debtEnd = p.debtEnd.Add(pktDur)
	if backlogCap > 0 {
		maxDebtEnd := maxSendAt.Add(p.burstWindow)
		if p.debtEnd.After(maxDebtEnd) {
			p.debtEnd = maxDebtEnd
		}
	}
	return sendAt
}

// sleep waits for wait using a reusable timer on p (avoiding per-packet timer
// heap allocations) and returns early if ctx is canceled.
func (p *rtpStreamPacer) sleep(ctx context.Context, wait time.Duration) error {
	if wait <= 0 {
		return ctx.Err()
	}
	if p.timer == nil {
		p.timer = time.NewTimer(wait)
	} else {
		if !p.timer.Stop() {
			select {
			case <-p.timer.C:
			default:
			}
		}
		p.timer.Reset(wait)
	}
	select {
	case <-ctx.Done():
		if !p.timer.Stop() {
			select {
			case <-p.timer.C:
			default:
			}
		}
		return ctx.Err()
	case <-p.timer.C:
		return nil
	}
}

// stop releases the reusable timer owned by p.
func (p *rtpStreamPacer) stop() {
	if p == nil || p.timer == nil {
		return
	}
	if !p.timer.Stop() {
		select {
		case <-p.timer.C:
		default:
		}
	}
}

func rtpCatchupPacingRateBps(rateBps int) int {
	if rateBps <= 0 {
		return rtpCatchupMaxRateBps
	}
	doubled := rateBps * 2
	if doubled > rtpCatchupMaxRateBps {
		return max(rateBps, rtpCatchupMaxRateBps)
	}
	return doubled
}

func (p *rtpStreamPacer) writeFrame(ctx context.Context, packets []*rtp.Packet, write func(*rtp.Packet) error) error {
	frameStart := time.Now()
	rateBps := p.selectFrameRateBps(frameStart, packets)
	var frameDeadline time.Time
	// Enforce a frame-level catch-up transition on P2P and wide relays so a
	// single oversized frame drains smoothly at a bounded catch-up rate
	// (min(rate*2, 40 Mbps)) instead of cliff-dumping tail packets at line rate.
	// Tight TURN relays stay strictly wire-rate paced so tail packets never
	// burst past coturn's 20 KB token bucket.
	if !p.tightRelay {
		if capWindow := p.frameBacklogCap(); capWindow > 0 {
			frameDeadline = frameStart.Add(capWindow)
		}
	}
	catchupActive := false
	catchupRateBps := p.catchupRateBps(rateBps)
	for _, packet := range packets {
		if packet == nil {
			continue
		}
		now := time.Now()
		activeRate := rateBps
		if catchupActive {
			activeRate = catchupRateBps
		} else if !frameDeadline.IsZero() && !now.Before(frameDeadline) {
			catchupActive = true
			activeRate = catchupRateBps
			maxCarry := now.Add(p.burstWindow)
			if p.debtEnd.After(maxCarry) {
				p.debtEnd = maxCarry
			}
		}
		wireBytes := packet.MarshalSize() + rtpWireOverheadBytes
		sendAt := p.schedulePacketAtRate(now, wireBytes, activeRate)
		if !catchupActive && !frameDeadline.IsZero() && sendAt.After(frameDeadline) {
			catchupActive = true
			activeRate = catchupRateBps
			p.debtEnd = frameDeadline
			sendAt = p.schedulePacketAtRate(now, wireBytes, activeRate)
		}
		if wait := sendAt.Sub(now); wait >= rtpPacingMinSleep {
			if err := p.sleep(ctx, wait); err != nil {
				return err
			}
		}
		if err := write(packet); err != nil {
			return err
		}
	}
	return nil
}

func isTightRelayPacingForCap(relayNodeMaxKbps int, relay bool) bool {
	if !relay {
		return false
	}
	relayCapBps := effectiveRelayCapBps(relayNodeMaxKbps)
	return relayCapBps > 0 && relayCapBps <= 6_000_000
}

func isTightRelayPacing(targetBps int, relay bool) bool {
	return relay && targetBps <= 6_000_000
}

func rtpPacingRateBps(targetBps int, relay bool) int {
	if isTightRelayPacing(targetBps, relay) {
		return max(rtpRelayMinPacingBps, targetBps*rtpRelayPacingFactorNum/rtpRelayPacingFactorDen)
	}
	return max(rtpMinPacingBps, targetBps*rtpPacingFactorNum/rtpPacingFactorDen)
}

func rtpFrameSendWindowCap(fps int, relay bool) time.Duration {
	if relay {
		return rtpRelayFrameSendWindowCap
	}
	if fps <= 0 {
		fps = 60
	}
	return min(rtpMaxFrameSendWindowCap, max(rtpMinFrameSendWindowCap, 4*time.Second/time.Duration(fps)))
}

// rtpFrameSendWindow is the time budget for sending one encoded frame.
func rtpFrameSendWindow(frameBytes, targetBps, fps int, relay bool) time.Duration {
	return rtpFrameSendWindowForPackets(frameBytes, 0, targetBps, fps, relay)
}

func rtpFrameSendWindowForPackets(frameBytes, packetCount, targetBps, fps int, relay bool) time.Duration {
	if frameBytes <= 0 {
		return 0
	}
	tightRelay := isTightRelayPacing(targetBps, relay)
	rate := rtpPacingRateBps(targetBps, relay)
	if !relay && (packetCount > rtpLargeFramePackets || frameBytes+packetCount*rtpWireOverheadBytes > rtpLargeFrameWireBytes) {
		rate = min(rate, max(rtpMinPacingBps, targetBps*rtpP2PLargeFramePacingFactorNum/rtpP2PLargeFramePacingFactorDen))
	}
	window := time.Duration(int64(frameBytes) * 8 * int64(time.Second) / int64(rate))
	capWindow := rtpFrameSendWindowCap(fps, tightRelay)
	if !tightRelay && (frameBytes > rtpLargeFrameWireBytes || packetCount > rtpLargeFramePackets) {
		capWindow = max(capWindow, rtpRelayFrameSendWindowCap)
	}
	return min(window, capWindow)
}

// rtpFrameSendOffsets returns, for every packet of a frame, the offset from
// the start of the frame at which it may be written. Offsets are proportional
// to the bytes sent before the packet so the frame drains at a steady rate.
func rtpFrameSendOffsets(sizes []int, targetBps, fps int, relay bool) []time.Duration {
	offsets := make([]time.Duration, len(sizes))
	if len(sizes) <= rtpPacingBurstPackets {
		return offsets
	}
	total := 0
	for _, size := range sizes {
		total += size
	}
	window := rtpFrameSendWindowForPackets(total, len(sizes), targetBps, fps, relay)
	if window <= 0 || total <= 0 {
		return offsets
	}
	sent := 0
	for i, size := range sizes {
		if i >= rtpPacingBurstPackets {
			offsets[i] = time.Duration(int64(window) * int64(sent) / int64(total))
		}
		sent += size
	}
	return offsets
}

func rtpPacketSizes(packets []*rtp.Packet) []int {
	sizes := make([]int, len(packets))
	for i, packet := range packets {
		if packet == nil {
			continue
		}
		sizes[i] = packet.MarshalSize()
	}
	return sizes
}

// writePacedRTP writes one frame's packets following rtpFrameSendOffsets.
func writePacedRTP(ctx context.Context, packets []*rtp.Packet, targetBps, fps int, relay bool, write func(*rtp.Packet) error) error {
	offsets := rtpFrameSendOffsets(rtpPacketSizes(packets), targetBps, fps, relay)
	start := time.Now()
	for i, packet := range packets {
		if wait := time.Until(start.Add(offsets[i])); wait >= rtpPacingMinSleep {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		if err := write(packet); err != nil {
			return err
		}
	}
	return nil
}
