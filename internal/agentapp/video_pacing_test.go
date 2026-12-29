package agentapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pion/rtp"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

// dropTailLink models a bottleneck (home uplink shaper / TURN relay egress)
// draining at rateBps with a FIFO buffer of bufferBytes.
type dropTailLink struct {
	rateBps     float64
	bufferBytes float64
	queued      float64
	last        time.Duration
	sent, lost  int
}

func (l *dropTailLink) offer(at time.Duration, size int) {
	if at > l.last {
		l.queued -= (at - l.last).Seconds() * l.rateBps / 8
		if l.queued < 0 {
			l.queued = 0
		}
		l.last = at
	}
	l.sent++
	if l.queued+float64(size) > l.bufferBytes {
		l.lost++
		return
	}
	l.queued += float64(size)
}

func packetSizesForFrame(frameBytes, mtu int) []int {
	var sizes []int
	for frameBytes > 0 {
		size := min(frameBytes, mtu)
		sizes = append(sizes, size)
		frameBytes -= size
	}
	return sizes
}

// simulateStream sends a CBR stream (keyframe every 2 s, ~10x a P-frame, like
// SVT-AV1/libvpx screen content) through the bottleneck using the production
// pacing schedule; wireOverheadBytes models RTP+SRTP+TURN+UDP+IP headers.
func simulateStream(t *testing.T, targetBps, fps int, relay bool, wireOverheadBytes int, link *dropTailLink) (keyLost, keySent int) {
	t.Helper()
	const mtu = 1200
	interval := time.Second / time.Duration(fps)
	pFrame := targetBps / 8 / fps
	keyFrame := pFrame * 10
	var busyUntil time.Duration
	for frame := 0; frame < fps*6; frame++ {
		isKey := frame%(fps*2) == 0
		size := pFrame
		if isKey {
			size = keyFrame
		}
		sizes := packetSizesForFrame(size, mtu)
		start := max(time.Duration(frame)*interval, busyUntil)
		offsets := rtpFrameSendOffsets(sizes, targetBps, fps, relay)
		lostBefore := link.lost
		for i, packetSize := range sizes {
			link.offer(start+offsets[i], packetSize+wireOverheadBytes)
		}
		if isKey {
			keySent += len(sizes)
			keyLost += link.lost - lostBefore
		}
		busyUntil = start + offsets[len(offsets)-1]
	}
	return keyLost, keySent
}

// Old pacing pushed every frame out within min(frameInterval/2, 10ms) and TURN
// sent 4–8 Mbps raw video into a 4 Mbps server; keyframes lost 42–85% of their
// packets, causing frozen video, PLI storms, and <20 fps.
func TestRTPPacingDeliversKeyframesThroughBottleneck(t *testing.T) {
	for _, tc := range []struct {
		name         string
		targetBps    int
		fps          int
		relay        bool
		overheadByte int
		linkBps      float64
		bufferMs     float64
	}{
		{"p2p 1080p60 12M over 20M uplink", 12_000_000, 60, false, 60, 20_000_000, 50},
		{"turn 1080p30 2.8M over 4M relay", 2_800_000, 30, true, 90, 4_000_000, 50},
		{"turn 1080p30 3.2M max over 4M relay", 3_200_000, 30, true, 90, 4_000_000, 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			link := &dropTailLink{rateBps: tc.linkBps, bufferBytes: tc.linkBps / 8 * tc.bufferMs / 1000}
			keyLost, keySent := simulateStream(t, tc.targetBps, tc.fps, tc.relay, tc.overheadByte, link)
			if keyLost != 0 {
				t.Fatalf("keyframe packets lost at bottleneck: %d/%d (%.1f%%); total lost %d/%d",
					keyLost, keySent, 100*float64(keyLost)/float64(keySent), link.lost, link.sent)
			}
			if link.lost != 0 {
				t.Fatalf("packets lost at bottleneck: %d/%d", link.lost, link.sent)
			}
		})
	}
}

func TestRTPFrameSendOffsetsBoundsLatency(t *testing.T) {
	// Small frames go out immediately.
	if offsets := rtpFrameSendOffsets([]int{1200, 1200, 800}, 12_000_000, 60, false); offsets[2] != 0 {
		t.Fatalf("small frame offsets = %v, want all zero", offsets)
	}
	// An average 1080p60 P-frame (25 KB at 12 Mbps) finishes well inside one
	// frame interval.
	p := rtpFrameSendOffsets(packetSizesForFrame(25_000, 1200), 12_000_000, 60, false)
	if last := p[len(p)-1]; last <= 0 || last > 10*time.Millisecond {
		t.Fatalf("P-frame send window = %s, want (0, 10ms]", last)
	}
	// A huge P2P keyframe spreads beyond the normal 90ms P-frame cap (up to 350ms)
	// so 1+ MB VP9 4:4:4 keyframes do not blast unpaced into home uplinks.
	k := rtpFrameSendOffsets(packetSizesForFrame(2_000_000, 1200), 12_000_000, 60, false)
	if last := k[len(k)-1]; last < 150*time.Millisecond || last > rtpRelayFrameSendWindowCap {
		t.Fatalf("keyframe send window = %s, want [150ms, %s]", last, rtpRelayFrameSendWindowCap)
	}
	if got := rtpFrameSendWindowCap(30, false); got <= rtpFrameSendWindowCap(60, false) || got > 150*time.Millisecond {
		t.Fatalf("30fps window cap = %s, want (%s, 150ms]", got, rtpFrameSendWindowCap(60, false))
	}
	// Relay pacing rate stays tight around targetBps so a 2.8 Mbps TURN stream
	// does not burst at 6 Mbps into a 4 Mbps relay.
	if got := rtpPacingRateBps(2_800_000, true); got >= 4_000_000 {
		t.Fatalf("relay pacing rate for 2.8M = %d, want < 4000000", got)
	}
	// Offsets are monotonic.
	for i := 1; i < len(k); i++ {
		if k[i] < k[i-1] {
			t.Fatalf("offsets not monotonic at %d: %s < %s", i, k[i], k[i-1])
		}
	}
}

func TestWritePacedRTPStopsOnCancel(t *testing.T) {
	packets := make([]*rtp.Packet, 200)
	for i := range packets {
		packets[i] = &rtp.Packet{Payload: make([]byte, 1100)}
	}
	ctx, cancel := context.WithCancel(context.Background())
	written := 0
	err := writePacedRTP(ctx, packets, 1_000_000, 30, true, func(*rtp.Packet) error {
		written++
		if written == 10 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("writePacedRTP err = %v, want context.Canceled", err)
	}
	if written >= len(packets) {
		t.Fatalf("writePacedRTP kept writing after cancel: %d", written)
	}
}

func TestRTPStreamPacerP2P3xAndTransportQueueCapacity(t *testing.T) {
	// P2P (!relay) uses 3x pacing for normal P-frames so 60/90/120fps motion
	// bursts drain in <1 frame instead of stalling high-refresh capture loops.
	if got := rtpStreamPacingRateBps(12_000_000, 0, false); got != 36_000_000 {
		t.Fatalf("P2P 12M stream pacing rate = %d, want 36000000", got)
	}
	if got := rtpStreamPacingRateBps(16_000_000, 0, false); got != 48_000_000 {
		t.Fatalf("P2P 16M stream pacing rate = %d, want 48000000", got)
	}
	// Wide TURN (> 6M) keeps 2x pacing; tight TURN (<= 6M) drains at 1.28x capped by wireCeiling (94%).
	if got := rtpStreamPacingRateBps(12_000_000, 50_000, true); got != 24_000_000 {
		t.Fatalf("wide TURN 12M stream pacing rate = %d, want 24000000", got)
	}
	if got := rtpStreamPacingRateBps(2_304_000, 3200, true); got != 2_949_120 {
		t.Fatalf("tight TURN 3.2M auto (2.304M) stream pacing rate = %d, want 2949120", got)
	}
	if got := rtpStreamPacingRateBps(2_560_000, 3200, true); got != 3_008_000 {
		t.Fatalf("tight TURN 3.2M explicit (2.56M) stream pacing rate = %d, want 3008000", got)
	}
	if got := rtpStreamPacingRateBps(1_728_000, 2400, true); got != 2_211_840 {
		t.Fatalf("tight TURN 2.4M auto (1.728M) stream pacing rate = %d, want 2211840", got)
	}

	// Send queue capacity: P2P uses cap=6 (~50ms at 120fps) to prevent keyframe
	// drains from blocking 120fps capture/encode; wide (> 6M) TURN stays shallow
	// (cap=3); tight (<= 6M) TURN uses cap=5.
	if got := rtpSendQueueCapacity(false, 0); got != 6 {
		t.Fatalf("P2P rtpSendQueueCapacity = %d, want 6", got)
	}
	if got := rtpSendQueueCapacity(true, 16_000); got != 3 {
		t.Fatalf("wide TURN rtpSendQueueCapacity = %d, want 3", got)
	}
	if got := rtpSendQueueCapacity(true, 100_000); got != 3 {
		t.Fatalf("100M custom TURN rtpSendQueueCapacity = %d, want 3", got)
	}
	if got := rtpSendQueueCapacity(true, 3200); got != 5 {
		t.Fatalf("4M TURN rtpSendQueueCapacity = %d, want 5", got)
	}
	if got := rtpSendQueueCapacity(true, 2400); got != 5 {
		t.Fatalf("3M TURN rtpSendQueueCapacity = %d, want 5", got)
	}
	if got := rtpSendQueueCapacity(true, 0); got != 5 {
		t.Fatalf("legacy default TURN rtpSendQueueCapacity = %d, want 5", got)
	}
}

func TestRTPStreamPacerP2PDualRateNormal3xLargeKeyframe2x(t *testing.T) {
	makeFrame := func(packetCount, payloadBytes int) []*rtp.Packet {
		pkts := make([]*rtp.Packet, packetCount)
		for i := range pkts {
			pkts[i] = &rtp.Packet{Payload: make([]byte, payloadBytes)}
		}
		return pkts
	}

	pacer := newRTPStreamPacer(12_000_000, 0, 60, false)
	if pacer.rateBps != 36_000_000 || pacer.largeFrameRateBps != 24_000_000 {
		t.Fatalf("P2P 12M pacer rates = (normal=%d, large=%d), want (36000000, 24000000)", pacer.rateBps, pacer.largeFrameRateBps)
	}

	// Normal motion P-frame (~40 KB, 34 packets <= 100 pkts and <= 120 KB) uses 3x (36 Mbps).
	normalPFrame := makeFrame(34, 1180)
	if got := pacer.frameRateBps(normalPFrame); got != 36_000_000 {
		t.Fatalf("normal P-frame pacing rate = %d, want 36000000 (3x)", got)
	}

	// Large keyframe (> 120 KB wire bytes) uses 2x (24 Mbps).
	largeByBytes := makeFrame(98, 1200) // ~124 KB wire
	if got := pacer.frameRateBps(largeByBytes); got != 24_000_000 {
		t.Fatalf("large-byte keyframe pacing rate = %d, want 24000000 (2x)", got)
	}
	// Frame exceeding packet count threshold (> 100 packets) also uses 2x (24 Mbps).
	largeByCount := makeFrame(101, 800)
	if got := pacer.frameRateBps(largeByCount); got != 24_000_000 {
		t.Fatalf("large-packet-count keyframe pacing rate = %d, want 24000000 (2x)", got)
	}

	// Tight TURN stays on wireCeiling for both normal and large frames.
	turnPacer := newRTPStreamPacer(2_400_000, 3200, 60, true)
	if turnPacer.frameRateBps(normalPFrame) != turnPacer.frameRateBps(largeByBytes) {
		t.Fatalf("TURN pacer should use uniform rate, got normal=%d large=%d",
			turnPacer.frameRateBps(normalPFrame), turnPacer.frameRateBps(largeByBytes))
	}

	// Verify 12M 1080p60 stream with 250 KB keyframes + 25 KB P-frames passes a
	// 20 Mbps / 50ms home uplink drop-tail link with 0% packet loss using dual-rate stream pacer.
	link := &dropTailLink{rateBps: 20_000_000, bufferBytes: 20_000_000 / 8 * 50 / 1000}
	t0 := time.Unix(1_700_000_000, 0)
	interval := time.Second / 60
	var cursor time.Time
	for frame := 0; frame < 360; frame++ {
		frameBytes := 25_000
		if frame%300 == 0 {
			frameBytes = 250_000
		}
		sizes := packetSizesForFrame(frameBytes, 1200)
		pkts := make([]*rtp.Packet, len(sizes))
		for i, sz := range sizes {
			pkts[i] = &rtp.Packet{Payload: make([]byte, sz)}
		}
		arrival := t0.Add(time.Duration(frame) * interval)
		if arrival.After(cursor) {
			cursor = arrival
		}
		rate := pacer.selectFrameRateBps(arrival, pkts)
		if frame == 100 && rate != 36_000_000 {
			t.Fatalf("steady-state motion P-frame #%d rate = %d, want 36000000 (3x)", frame, rate)
		}
		if frame == 300 && rate != 24_000_000 {
			t.Fatalf("large keyframe #%d rate = %d, want 24000000 (2x)", frame, rate)
		}
		for _, pkt := range pkts {
			wire := pkt.MarshalSize() + rtpWireOverheadBytes
			sendAt := pacer.schedulePacketAtRate(cursor, wire, rate)
			if sendAt.After(cursor) {
				cursor = sendAt
			}
			link.offer(cursor.Sub(t0), wire)
		}
	}
	if link.lost != 0 {
		t.Fatalf("20 Mbps / 50ms home uplink dropped %d/%d packets with dual-rate P2P pacer", link.lost, link.sent)
	}
}

// coturnTokenBucket models coturn's max-bps policer (400000 B/s = 3.2 Mbps
// with a tight 20 KB burst allowance, matching 43.139.148.5 production logs).
type coturnTokenBucket struct {
	rateBps    float64
	burstBytes float64
	tokens     float64
	last       time.Time
	sent, lost int
}

func (b *coturnTokenBucket) offer(at time.Time, wireBytes int) {
	if !b.last.IsZero() && at.After(b.last) {
		b.tokens += at.Sub(b.last).Seconds() * b.rateBps / 8
		if b.tokens > b.burstBytes {
			b.tokens = b.burstBytes
		}
	}
	if b.last.IsZero() || at.After(b.last) {
		b.last = at
	}
	b.sent++
	if b.tokens < float64(wireBytes) {
		b.lost++
		return
	}
	b.tokens -= float64(wireBytes)
}

func TestRTPStreamPacerPreventsCoturnPolicerDrops(t *testing.T) {
	const (
		relayNodeMaxKbps = 3200
		targetBps        = 2_400_000
		fps              = 30
		mtu              = 1200
	)
	pacer := newRTPStreamPacer(targetBps, relayNodeMaxKbps, fps, true)
	if pacer.rateBps >= 3_200_000 {
		t.Fatalf("tight-relay pacer rate = %d bps, want < 3200000", pacer.rateBps)
	}
	// On tight relays (<= 6 Mbps), wireCeiling (94% of relayCapBps) must always
	// win over wireFloor so even an uncapped/explicit target never beats the
	// coturn policer (3.2 Mbps -> 3.008 Mbps max wire rate).
	if got := rtpStreamPacingRateBps(3_200_000, 3200, true); got != 3_008_000 {
		t.Fatalf("explicit-cap pacer rate = %d bps, want wireCeiling 3008000", got)
	}
	// Explicit 3M preset on 3.2M TURN caps video payload at 80% (2.56 Mbps),
	// leaving headroom for +5% overshoot + ~10% wire framing under 3.008 Mbps.
	explicit3M := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, false, 100, 3_000, 3200)
	if explicit3M != 2_560_000 {
		t.Fatalf("explicit 3M payload on 3.2M TURN = %d, want 2560000", explicit3M)
	}
	explicit3MRate := rtpStreamPacingRateBps(explicit3M, 3200, true)
	if explicit3MRate > 3_008_000 || explicit3MRate < explicit3M*108/100 {
		t.Fatalf("explicit 3M pacer rate = %d, want in [%d, 3008000]", explicit3MRate, explicit3M*108/100)
	}
	bucket := &coturnTokenBucket{
		rateBps:    3_200_000,
		burstBytes: 20_000,
		tokens:     20_000,
	}

	// Simulate 3 seconds of 30fps stream with 120 KB keyframes and 11 KB P-frames
	// (including wire framing overhead) over a strict 3.2 Mbps / 20 KB coturn policer.
	t0 := time.Unix(1_700_000_000, 0)
	frameInterval := time.Second / time.Duration(fps)
	var cursor time.Time
	for frame := 0; frame < fps*3; frame++ {
		frameBytes := 11_000
		if frame%(fps*2) == 0 {
			frameBytes = 120_000
		}
		arrival := t0.Add(time.Duration(frame) * frameInterval)
		if arrival.After(cursor) {
			cursor = arrival
		}
		for _, payloadBytes := range packetSizesForFrame(frameBytes, mtu) {
			wireBytes := payloadBytes + 12 + rtpWireOverheadBytes
			sendAt := pacer.schedulePacket(cursor, wireBytes)
			if sendAt.After(cursor) {
				cursor = sendAt
			}
			bucket.offer(cursor, wireBytes)
		}
	}
	if bucket.lost != 0 {
		t.Fatalf("coturn 3.2 Mbps policer dropped %d/%d packets (%.2f%%)",
			bucket.lost, bucket.sent, 100*float64(bucket.lost)/float64(bucket.sent))
	}
}

func TestRTPStreamPacer60FPSExplicit3MZeroCoturnDrops(t *testing.T) {
	cases := []struct {
		name             string
		relayNodeMaxKbps int
		wantPayloadBps   int
	}{
		{"4M_TURN_3.2M_policer", 3200, 2_560_000},
		{"3M_TURN_2.4M_policer", 2400, 1_920_000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const (
				fps = 60
				mtu = 1200
			)
			targetBps := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, fps, true, false, 100, 3_000, tc.relayNodeMaxKbps)
			if targetBps != tc.wantPayloadBps {
				t.Fatalf("effective explicit 3M bitrate = %d, want %d", targetBps, tc.wantPayloadBps)
			}
			pacer := newRTPStreamPacer(targetBps, tc.relayNodeMaxKbps, fps, true)
			if pacer.rateBps >= tc.relayNodeMaxKbps*1000 {
				t.Fatalf("pacer rate = %d bps, want < %d", pacer.rateBps, tc.relayNodeMaxKbps*1000)
			}
			bucket := &coturnTokenBucket{
				rateBps:    float64(tc.relayNodeMaxKbps * 1000),
				burstBytes: 20_000,
				tokens:     20_000,
			}
			t0 := time.Unix(1_700_000_000, 0)
			frameInterval := time.Second / time.Duration(fps)
			pFrameBytes := targetBps / 8 / fps
			var cursor time.Time
			for frame := 0; frame < fps*5; frame++ {
				frameBytes := pFrameBytes
				if frame%(fps*5) == 0 {
					frameBytes = 65_000 // compact narrow-TURN keyframe
				}
				arrival := t0.Add(time.Duration(frame) * frameInterval)
				if arrival.After(cursor) {
					cursor = arrival
				}
				for _, payloadBytes := range packetSizesForFrame(frameBytes, mtu) {
					wireBytes := payloadBytes + 12 + rtpWireOverheadBytes
					sendAt := pacer.schedulePacket(cursor, wireBytes)
					if sendAt.After(cursor) {
						cursor = sendAt
					}
					bucket.offer(cursor, wireBytes)
				}
			}
			if bucket.lost != 0 {
				t.Fatalf("%s dropped %d/%d packets (%.2f%%)",
					tc.name, bucket.lost, bucket.sent, 100*float64(bucket.lost)/float64(bucket.sent))
			}
		})
	}
}

func TestRTPStreamPacerWriteFrameStopsOnCancel(t *testing.T) {
	packets := make([]*rtp.Packet, 200)
	for i := range packets {
		packets[i] = &rtp.Packet{Payload: make([]byte, 1100)}
	}
	pacer := newRTPStreamPacer(1_800_000, 3200, 30, true)
	ctx, cancel := context.WithCancel(context.Background())
	written := 0
	err := pacer.writeFrame(ctx, packets, func(*rtp.Packet) error {
		written++
		if written == 5 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("writeFrame err = %v, want context.Canceled", err)
	}
	if written >= len(packets) {
		t.Fatalf("writeFrame kept writing after cancel: %d", written)
	}
}

func TestRTPStreamPacerDoesNotClampLargeP2PKeyframeAt90ms(t *testing.T) {
	// Simulate a 1080p60 P2P VP9 4:4:4 24 Mbps stream encountering a 1.05 MB
	// keyframe + catch-up pair: pacing at 2x (48 Mbps) requires ~180ms and must
	// not clamp debtEnd at 90ms and release the tail unpaced.
	pacer := newRTPStreamPacer(24_000_000, 0, 60, false)
	t0 := time.Unix(1_700_000_000, 0)
	sizes := packetSizesForFrame(1_050_000, 1200)
	pkts := make([]*rtp.Packet, len(sizes))
	for i, sz := range sizes {
		pkts[i] = &rtp.Packet{Payload: make([]byte, sz)}
	}
	rate := pacer.selectFrameRateBps(t0, pkts)
	if rate != 48_000_000 {
		t.Fatalf("large keyframe pacing rate = %d, want 48000000 (2x)", rate)
	}
	var lastSend time.Time
	for _, sz := range sizes {
		lastSend = pacer.schedulePacketAtRate(t0, sz+12+rtpWireOverheadBytes, rate)
	}
	span := lastSend.Sub(t0)
	if span < 150*time.Millisecond {
		t.Fatalf("1.05 MB P2P keyframe burst clamped at %s (want >= 150ms paced drain)", span)
	}
}

func TestRTPStreamPacerCapsWideTURNAt94PctWireCeilingAndReusesTimer(t *testing.T) {
	// Wide TURN (> 6 Mbps, e.g. 10 Mbps or 16 Mbps node) must ALSO respect
	// wireCeiling = relayCapBps * 94 / 100 instead of bursting 2x over the node cap!
	if got := rtpStreamPacingRateBps(10_000_000, 10_000, true); got != 9_400_000 {
		t.Fatalf("10M TURN 10M target pacing rate = %d, want wireCeiling 9400000", got)
	}
	if got := rtpStreamPacingRateBps(12_000_000, 16_000, true); got != 15_040_000 {
		t.Fatalf("16M TURN 12M target pacing rate = %d, want wireCeiling 15040000", got)
	}
	// Very wide TURN (50M / 100M) still paces at 2x when below 94% ceiling.
	if got := rtpStreamPacingRateBps(12_000_000, 50_000, true); got != 24_000_000 {
		t.Fatalf("50M TURN 12M target pacing rate = %d, want 24000000", got)
	}

	// Verify rtpStreamPacer reuses a single timer across multiple sleeps.
	pacer := newRTPStreamPacer(2_304_000, 3200, 60, true)
	defer pacer.stop()
	pkts := make([]*rtp.Packet, 10)
	for i := range pkts {
		pkts[i] = &rtp.Packet{Payload: make([]byte, 1200)}
	}
	if err := pacer.writeFrame(context.Background(), pkts, func(*rtp.Packet) error { return nil }); err != nil {
		t.Fatalf("writeFrame: %v", err)
	}
	firstTimer := pacer.timer
	if firstTimer == nil {
		t.Fatal("expected pacer.timer to be allocated on multi-packet paced write")
	}
	if err := pacer.writeFrame(context.Background(), pkts, func(*rtp.Packet) error { return nil }); err != nil {
		t.Fatalf("second writeFrame: %v", err)
	}
	if pacer.timer != firstTimer {
		t.Fatal("expected rtpStreamPacer to reuse the same time.Timer across frames")
	}
}

func TestRTPStreamPacerTightRelayKeyedOffRelayCapAndNoDeadlineCliffDump(t *testing.T) {
	// isTightRelayPacingForCap must align with rtpSendQueueCapacity:
	// a 20 Mbps wide TURN node sending a 4 Mbps target (e.g. file transfer) is NOT tight relay,
	// whereas a 3.2 Mbps narrow TURN node IS tight relay.
	if isTightRelayPacingForCap(20_000, true) {
		t.Fatal("20 Mbps TURN node must not be classified as tight relay")
	}
	if !isTightRelayPacingForCap(3_200, true) {
		t.Fatal("3.2 Mbps TURN node must be classified as tight relay")
	}
	if isTightRelayPacingForCap(3_200, false) {
		t.Fatal("P2P must never be classified as tight relay")
	}
	// On a 20M wide TURN node throttled to 4 Mbps during file transfer, pacer
	// should use wide-relay 2x pacing (8 Mbps) rather than tight-relay 1.28x (5.12 Mbps).
	if got := rtpStreamPacingRateBps(4_000_000, 20_000, true); got != 8_000_000 {
		t.Fatalf("20M wide TURN at 4M target pacing rate = %d, want 8000000 (2x wide relay)", got)
	}

	// Catch-up pacing rate caps at min(rate*2, 40 Mbps) (or rate if already > 40 Mbps).
	if got := rtpCatchupPacingRateBps(12_000_000); got != 24_000_000 {
		t.Fatalf("catchup(12M) = %d, want 24000000", got)
	}
	if got := rtpCatchupPacingRateBps(24_000_000); got != 40_000_000 {
		t.Fatalf("catchup(24M) = %d, want 40000000 cap", got)
	}
	if got := rtpCatchupPacingRateBps(48_000_000); got != 48_000_000 {
		t.Fatalf("catchup(48M) = %d, want 48000000", got)
	}

	// Oversized P2P frame crossing frameDeadline must drain tail packets smoothly
	// at bounded catch-up rate rather than cliff-dumping all tail packets at 0ms.
	pacer := newRTPStreamPacer(6_000_000, 0, 60, false)
	defer pacer.stop()
	pacer.maxBacklog = 20 * time.Millisecond
	pacer.largeFrameMaxBacklog = 20 * time.Millisecond
	// 120 packets * ~1228B = ~147 KB; at 12 Mbps -> ~98ms; crosses 20ms deadline
	// after ~25 packets; remaining ~95 packets (~117 KB) at 24 Mbps catch-up take ~39ms.
	pkts := make([]*rtp.Packet, 120)
	for i := range pkts {
		pkts[i] = &rtp.Packet{Payload: make([]byte, 1160)}
	}
	var writeTimes []time.Time
	start := time.Now()
	if err := pacer.writeFrame(context.Background(), pkts, func(*rtp.Packet) error {
		writeTimes = append(writeTimes, time.Now())
		return nil
	}); err != nil {
		t.Fatalf("writeFrame: %v", err)
	}
	totalSpan := time.Since(start)
	// Tail packets written after the 20ms deadline must span >= 25ms (not a 0ms cliff dump!).
	var firstPostDeadline, lastPostDeadline time.Time
	for _, ts := range writeTimes {
		if ts.Sub(start) >= 20*time.Millisecond {
			if firstPostDeadline.IsZero() {
				firstPostDeadline = ts
			}
			lastPostDeadline = ts
		}
	}
	if firstPostDeadline.IsZero() {
		t.Fatalf("test setup did not cross 20ms deadline (totalSpan=%v)", totalSpan)
	}
	tailSpan := lastPostDeadline.Sub(firstPostDeadline)
	if tailSpan < 20*time.Millisecond {
		t.Fatalf("P2P frameDeadline cliff-dump detected: post-deadline tail spanned only %v (totalSpan=%v)", tailSpan, totalSpan)
	}
}

func TestWritePooledFrameWithBlockHookInterleavesPerBlockFECAndKeyframeRS(t *testing.T) {
	pool := videostream.NewPacketPool(1024)
	const totalPkts = 500 // 3 FEC blocks: [0:240], [240:480], [480:500]
	pkts := make([]*videostream.PooledPacket, totalPkts)
	for i := 0; i < totalPkts; i++ {
		p := pool.Acquire()
		p.Header.SequenceNumber = uint16(1000 + i)
		p.PayloadLen = 100
		pkts[i] = p
	}
	defer videostream.ReleaseAll(pkts)

	pacer := newRTPStreamPacer(100_000_000, 0, 60, false)
	defer pacer.stop()
	var scratch rtp.Packet
	written := 0
	type blockEvent struct {
		start, end, writtenSoFar int
	}
	var events []blockEvent
	err := writePooledFrameWithBlockHook(pacer, context.Background(), pkts, &scratch, func(*rtp.Packet) error {
		written++
		return nil
	}, func(blockStart, blockEnd int) {
		events = append(events, blockEvent{start: blockStart, end: blockEnd, writtenSoFar: written})
	})
	if err != nil {
		t.Fatalf("writePooledFrameWithBlockHook: %v", err)
	}
	want := []blockEvent{
		{0, 240, 240},
		{240, 480, 480},
		{480, 500, 500},
	}
	if len(events) != len(want) {
		t.Fatalf("block events = %+v, want %+v", events, want)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Fatalf("block event[%d] = %+v, want %+v (parity must interleave per block, not batch at frame end)", i, events[i], want[i])
		}
	}

	// Verify zero-loss P2P gating and loss/PLI-aware RS parity policy.
	if shouldEmitVideoFrameFEC(false, 20, 0, 0) {
		t.Fatal("clean zero-loss P2P P-frame should skip redundant FEC parity")
	}
	if !shouldEmitVideoFrameFEC(true, 40, 0, 0) {
		t.Fatal("keyframe should emit lightweight FEC even at zero loss")
	}
	if !shouldEmitVideoFrameFEC(false, 20, 0.01, 0) {
		t.Fatal("P-frame under active loss (>0.2%) should emit FEC")
	}
	if shouldEmitVideoFrameFEC(false, 4, 0, 1) {
		t.Fatal("tiny post-PLI P-frame (<8 pkts) at zero loss should not double packet rate")
	}
	if !shouldEmitVideoFrameFEC(false, 20, 0, 1) {
		t.Fatal("multi-packet post-PLI P-frame should emit FEC")
	}
	if got := fecMinParityForFrame(false, 20, 0, 0); got != 0 {
		t.Fatalf("normal clean P-frame minParity = %d, want 0", got)
	}
	if got := fecMinParityForFrame(true, 40, 0, 0); got != 0 {
		t.Fatalf("clean zero-loss keyframe minParity = %d, want 0 (lightweight XOR)", got)
	}
	if got := fecMinParityForFrame(true, 180, 0, 0); got != 2 {
		t.Fatalf("large zero-loss keyframe (>100 pkts) minParity = %d, want 2 (survive 2-pkt cross-ISP burst)", got)
	}
	if got := fecMinParityForFrame(true, 200, 0.01, 0); got != 2 {
		t.Fatalf("lossy keyframe minParity = %d, want 2", got)
	}
	if got := fecMinParityForFrame(true, 200, 0.04, 0); got != 3 {
		t.Fatalf("high-loss large keyframe minParity = %d, want 3", got)
	}
	if got := fecMinParityForFrame(false, 20, 0, 1); got != 1 {
		t.Fatalf("post-PLI-storm P-frame minParity = %d, want 1", got)
	}
	if got := rtpSendQueueCapacity(false, 0); got < 6 {
		t.Fatalf("P2P rtpSendQueueCapacity = %d, want >= 6 for 120fps headroom", got)
	}

	// Verify keyframe detection across codecs including AV1 no-size OBU_FRAME and HEVC CRA/SPS.
	av1NoSizeKey := []byte{6 << 3, 0x00} // OBU_FRAME, has_size=0, show_existing=0, frame_type=KEY_FRAME(0)
	if !isEncodedFrameKeyframe(protocol.VideoCodecAV1, av1NoSizeKey) {
		t.Fatal("expected AV1 no-size OBU_FRAME keyframe to be detected")
	}
	hevcCRA := []byte{0, 0, 0, 1, 21 << 1, 0x01}
	if !isEncodedFrameKeyframe(protocol.VideoCodecHEVC, hevcCRA) {
		t.Fatal("expected HEVC CRA (NAL 21) to be detected as keyframe")
	}
	vp9Profile1Key := []byte{0xA0, 0x00} // marker=2, profile=1 (4:4:4), show_existing=0, key=0
	if !isEncodedFrameKeyframe(protocol.VideoCodecVP9, vp9Profile1Key) {
		t.Fatal("expected VP9 profile 1 (4:4:4) keyframe to be detected")
	}
	vp9Profile1Inter := []byte{0xA4, 0x00}
	if isEncodedFrameKeyframe(protocol.VideoCodecVP9, vp9Profile1Inter) {
		t.Fatal("expected VP9 profile 1 (4:4:4) interframe not to be detected as keyframe")
	}
}

func TestWideTURNStartupAndLargeKeyframePacingCapsResidentialUplinkBurst(t *testing.T) {
	// Reproduces 2026-12-24 Shenzhen 200 Mbps TURN report: 2560x1440@60 HEVC
	// target 66.4 Mbps previously set startupFrames=0 and paced keyframes at
	// 2x = 132.8 Mbps, overflowing 30-50 Mbps residential uplinks and stalling
	// first-frame delivery for 3-4 minutes.
	const (
		targetBps        = 66_355_200
		relayNodeMaxKbps = 200_000
		fps              = 60
	)
	pacer := newRTPStreamPacerForTransport(targetBps, relayNodeMaxKbps, fps, true, false)
	if pacer.tightRelay {
		t.Fatal("200 Mbps TURN should not be classified as tightRelay")
	}
	if pacer.startupFramesLeft != rtpWideRelayStartupCalmFrames {
		t.Fatalf("wide TURN startupFramesLeft = %d, want %d", pacer.startupFramesLeft, rtpWideRelayStartupCalmFrames)
	}
	if pacer.largeFrameRateBps > rtpWideRelayLargeFrameMaxPacingBps {
		t.Fatalf("wide TURN largeFrameRateBps = %d, want <= %d", pacer.largeFrameRateBps, rtpWideRelayLargeFrameMaxPacingBps)
	}

	largeKey := make([]*rtp.Packet, 250)
	for i := range largeKey {
		largeKey[i] = &rtp.Packet{Payload: make([]byte, 1160)}
	}
	smallP := make([]*rtp.Packet, 20)
	for i := range smallP {
		smallP[i] = &rtp.Packet{Payload: make([]byte, 1100)}
	}

	t0 := time.Unix(1_700_000_000, 0)
	// First rtpWideRelayStartupCalmFrames frames must pace at <= 20 Mbps.
	for i := 0; i < rtpWideRelayStartupCalmFrames; i++ {
		got := pacer.selectFrameRateBps(t0.Add(time.Duration(i)*200*time.Millisecond), largeKey)
		if got > rtpWideRelayStartupMaxRateBps {
			t.Fatalf("wide TURN startup frame %d rate = %d bps, want <= %d bps", i, got, rtpWideRelayStartupMaxRateBps)
		}
	}
	// Post-startup large IDR keyframe (> 120 KB) stays bounded at <= 28 Mbps.
	afterStartup := t0.Add(2 * time.Second)
	if got := pacer.selectFrameRateBps(afterStartup, largeKey); got > rtpWideRelayLargeFrameMaxPacingBps {
		t.Fatalf("wide TURN post-startup large keyframe rate = %d bps, want <= %d bps", got, rtpWideRelayLargeFrameMaxPacingBps)
	}
	// Normal P-frames after backlog clears still drain at full rateBps (>= targetBps, <= wireCeiling).
	if got := pacer.selectFrameRateBps(afterStartup.Add(time.Second), smallP); got < targetBps || got > 94_000_000 {
		t.Fatalf("wide TURN normal P-frame rate = %d bps, want in [%d, 94000000]", got, targetBps)
	}
}

func TestWideTURNStartupCalmSurvivesPFramesAndBoundsHeavyBurstsOnResidentialUplink(t *testing.T) {
	// Reproduces 2026-12-29 Shenzhen 200 Mbps TURN diagnostics (2560x1440@60 HEVC,
	// 100M slider -> 66.4 Mbps target / 33.2 Mbps after ABR, 121.8 ms RTT,
	// rtp_gap / truncated_frame stalls on 20-30 Mbps residential uplinks):
	// 1. 60 fps small P-frames must NOT burn out startupFramesLeft in 50 ms before
	//    the first PLI recovery IDR arrives.
	// 2. Post-startup heavy P-frame bursts (> 48 KB / > 40 pkts) must pace at
	//    <= rtpWideRelayLargeFrameMaxPacingBps (22 Mbps) instead of 50-94 Mbps.
	// 3. Wide-TURN catch-up rate must stay capped at <= 22 Mbps (never 40 Mbps).
	const (
		targetBps        = 66_355_200
		relayNodeMaxKbps = 200_000
		fps              = 60
	)
	pacer := newRTPStreamPacerForTransport(targetBps, relayNodeMaxKbps, fps, true, false)
	if !pacer.wideRelay {
		t.Fatal("expected 200M TURN pacer to set wideRelay=true")
	}

	makePkts := func(count, payloadBytes int) []*rtp.Packet {
		pkts := make([]*rtp.Packet, count)
		for i := range pkts {
			pkts[i] = &rtp.Packet{Payload: make([]byte, payloadBytes)}
		}
		return pkts
	}
	smallP := makePkts(14, 1100)  // ~16 KB steady desktop P-frame
	heavyP := makePkts(60, 1160)  // ~73 KB window-scroll P-frame (< 120 KB, > 48 KB)
	largeIDR := makePkts(190, 1160) // ~233 KB 1440p HEVC IDR

	t0 := time.Unix(1_700_000_000, 0)
	// Frame #0 (IDR) consumes 1 of 4 startup calm slots at <= 16 Mbps.
	if got := pacer.selectFrameRateBps(t0, largeIDR); got > rtpWideRelayStartupMaxRateBps {
		t.Fatalf("Frame #0 IDR rate = %d bps, want <= %d bps", got, rtpWideRelayStartupMaxRateBps)
	}
	if pacer.startupFramesLeft != rtpWideRelayStartupCalmFrames-1 {
		t.Fatalf("startupFramesLeft after Frame #0 = %d, want %d", pacer.startupFramesLeft, rtpWideRelayStartupCalmFrames-1)
	}

	// 47 small 60 fps P-frames (~783 ms) must NOT consume remaining startup slots.
	for i := 1; i <= 47; i++ {
		got := pacer.selectFrameRateBps(t0.Add(time.Duration(i)*time.Second/fps), smallP)
		if got > rtpWideRelayStartupMaxRateBps {
			t.Fatalf("startup P-frame #%d rate = %d bps, want <= %d bps", i, got, rtpWideRelayStartupMaxRateBps)
		}
	}
	if pacer.startupFramesLeft != rtpWideRelayStartupCalmFrames-1 {
		t.Fatalf("small P-frames burned startupFramesLeft down to %d, want %d", pacer.startupFramesLeft, rtpWideRelayStartupCalmFrames-1)
	}

	// PLI recovery IDR at t = 800 ms must STILL get the calm 16 Mbps startup rate.
	if got := pacer.selectFrameRateBps(t0.Add(800*time.Millisecond), largeIDR); got > rtpWideRelayStartupMaxRateBps {
		t.Fatalf("recovery IDR at 800ms rate = %d bps, want <= %d bps", got, rtpWideRelayStartupMaxRateBps)
	}
	if got := pacer.catchupRateBps(rtpWideRelayStartupMaxRateBps); got > rtpWideRelayLargeFrameMaxPacingBps {
		t.Fatalf("wide-TURN catchup rate = %d bps, want <= %d bps (must not jump to 40 Mbps)", got, rtpWideRelayLargeFrameMaxPacingBps)
	}

	// After the 6 s startup calm window expires, startup calming ends automatically:
	// small P-frames drain at full rateBps while heavy 73 KB P-frames stay <= 22 Mbps.
	postStartup := t0.Add(rtpStartupCalmMaxWindow + time.Second)
	if got := pacer.selectFrameRateBps(postStartup, smallP); got < targetBps {
		t.Fatalf("post-startup small P-frame rate = %d bps, want >= %d bps", got, targetBps)
	}
	if got := pacer.selectFrameRateBps(postStartup.Add(time.Second), heavyP); got > rtpWideRelayLargeFrameMaxPacingBps {
		t.Fatalf("post-startup heavy 73 KB P-frame rate = %d bps, want <= %d bps", got, rtpWideRelayLargeFrameMaxPacingBps)
	}

	// Dynamic bitrate update must preserve wideRelay classification and caps.
	updateStreamPacerRate(pacer, 33_177_600, relayNodeMaxKbps, fps, true)
	if !pacer.wideRelay || pacer.largeFrameRateBps > rtpWideRelayLargeFrameMaxPacingBps {
		t.Fatalf("after dynamic ABR update: wideRelay=%v largeFrameRateBps=%d", pacer.wideRelay, pacer.largeFrameRateBps)
	}

	// End-to-end 20 Mbps / 50 ms residential uplink simulation: Frame #0 IDR,
	// 47 steady 15 KB P-frames, 800ms recovery IDR, and post-startup 80 KB
	// window-scroll P-frames must all clear with 0 dropped packets.
	simPacer := newRTPStreamPacerForTransport(targetBps, relayNodeMaxKbps, fps, true, false)
	link := &dropTailLink{rateBps: 20_000_000, bufferBytes: 20_000_000 / 8 * 50 / 1000}
	interval := time.Second / fps
	var cursor time.Time
	sendFrame := func(at time.Time, frameBytes int) {
		if at.After(cursor) {
			cursor = at
		}
		sizes := packetSizesForFrame(frameBytes, 1160)
		pkts := make([]*rtp.Packet, len(sizes))
		for i, sz := range sizes {
			pkts[i] = &rtp.Packet{Payload: make([]byte, sz)}
		}
		rate := simPacer.selectFrameRateBps(cursor, pkts)
		for _, pkt := range pkts {
			wire := pkt.MarshalSize() + rtpWireOverheadBytes
			sendAt := simPacer.schedulePacketAtRate(cursor, wire, rate)
			if sendAt.After(cursor) {
				cursor = sendAt
			}
			link.offer(cursor.Sub(t0), wire)
		}
	}
	for frame := 0; frame < fps*8; frame++ {
		at := t0.Add(time.Duration(frame) * interval)
		switch {
		case frame == 0 || frame == 48:
			sendFrame(at, 220_000) // cold-start IDR + 800ms recovery IDR
		case frame == fps*7 || frame == fps*7+15:
			sendFrame(at, 80_000) // post-startup heavy desktop P-frames
		default:
			sendFrame(at, 15_000) // ~7.2 Mbps steady desktop motion
		}
	}
	if link.lost != 0 {
		t.Fatalf("20 Mbps / 50 ms residential uplink dropped %d/%d packets on wide TURN", link.lost, link.sent)
	}
}

func TestPooledSmallKeyframeAndFECParityHonorStartupAndBurstPacing(t *testing.T) {
	const (
		targetBps        = 66_355_200
		relayNodeMaxKbps = 200_000
		fps              = 60
	)
	pool := videostream.NewPacketPool(256)
	makePooled := func(count, payloadLen int) []*videostream.PooledPacket {
		pkts := make([]*videostream.PooledPacket, count)
		for i := range pkts {
			p := pool.Acquire()
			p.PayloadLen = payloadLen
			pkts[i] = p
		}
		return pkts
	}

	pacer := newRTPStreamPacerForTransport(targetBps, relayNodeMaxKbps, fps, true, false)
	defer pacer.stop()
	t0 := time.Unix(1_700_000_000, 0)

	// Small non-keyframe (10 pkts <= 40, ~11 KB <= 48 KB): paces at startup cap
	// (16 Mbps) WITHOUT decrementing startupFramesLeft.
	smallP := makePooled(10, 1000)
	defer videostream.ReleaseAll(smallP)
	if got := selectPooledFrameRateBpsWithKey(pacer, t0, smallP, false); got != rtpWideRelayStartupMaxRateBps {
		t.Fatalf("small startup P-frame rate = %d, want %d", got, rtpWideRelayStartupMaxRateBps)
	}
	if pacer.startupFramesLeft != rtpWideRelayStartupCalmFrames {
		t.Fatalf("small non-keyframe decremented startupFramesLeft to %d, want %d", pacer.startupFramesLeft, rtpWideRelayStartupCalmFrames)
	}
	if got := pacer.parityRateBps(); got != rtpWideRelayStartupMaxRateBps {
		t.Fatalf("startup parityRateBps = %d, want %d", got, rtpWideRelayStartupMaxRateBps)
	}

	// Small keyframe (10 pkts <= 40, ~11 KB <= 48 KB, isKeyframe=true): MUST
	// decrement startupFramesLeft while still pacing at 16 Mbps.
	if got := selectPooledFrameRateBpsWithKey(pacer, t0.Add(16*time.Millisecond), smallP, true); got != rtpWideRelayStartupMaxRateBps {
		t.Fatalf("small startup keyframe rate = %d, want %d", got, rtpWideRelayStartupMaxRateBps)
	}
	if pacer.startupFramesLeft != rtpWideRelayStartupCalmFrames-1 {
		t.Fatalf("small keyframe startupFramesLeft = %d, want %d", pacer.startupFramesLeft, rtpWideRelayStartupCalmFrames-1)
	}

	// Drive runPooledPacerLoopWithWriter end-to-end with small keyframe + small
	// P-frame batches to verify writePooledFrameWithKey propagates batch.isKeyframe
	// and keeps parityRateBps pinned to startup rate during onBlock execution.
	loopPacer := newRTPStreamPacerForTransport(targetBps, relayNodeMaxKbps, fps, true, false)
	ls := &liveSession{}
	q := make(chan pooledFrameBatch, 4)
	rec := make(chan []*videostream.PooledPacket, 4)
	doneCh := make(chan error, 1)
	q <- pooledFrameBatch{packets: makePooled(4, 500), isKeyframe: false}
	q <- pooledFrameBatch{packets: makePooled(4, 500), isKeyframe: true}
	close(q)
	ls.runPooledPacerLoopWithWriter(context.Background(), protocol.VideoCodecHEVC, loopPacer, pool, q, rec, nil, true, relayNodeMaxKbps, fps, func(*rtp.Packet) error { return nil }, doneCh)
	if loopPacer.startupFramesLeft != rtpWideRelayStartupCalmFrames-1 {
		t.Fatalf("runPooledPacerLoopWithWriter startupFramesLeft = %d, want %d (1 keyframe decremented, 1 P-frame preserved)",
			loopPacer.startupFramesLeft, rtpWideRelayStartupCalmFrames-1)
	}
	if got := loopPacer.parityRateBps(); got != rtpWideRelayStartupMaxRateBps {
		t.Fatalf("runPooledPacerLoopWithWriter active parityRateBps = %d, want %d", got, rtpWideRelayStartupMaxRateBps)
	}

	// Verify writePooledFrameWithKey invokes onBlock while parityRateBps reflects
	// startup rate (16 Mbps), post-startup heavy burst rate (22 Mbps), and
	// post-startup small P-frame rate (>= targetBps).
	var scratch rtp.Packet
	hookPacer := newRTPStreamPacerForTransport(targetBps, relayNodeMaxKbps, fps, true, false)
	defer hookPacer.stop()
	var observedStartupParity int
	if err := writePooledFrameWithKey(hookPacer, context.Background(), smallP[:4], true, &scratch, func(*rtp.Packet) error { return nil }, func(int, int) {
		observedStartupParity = hookPacer.parityRateBps()
	}, nil); err != nil {
		t.Fatalf("writePooledFrameWithKey startup: %v", err)
	}
	if observedStartupParity != rtpWideRelayStartupMaxRateBps {
		t.Fatalf("onBlock startup parityRateBps = %d, want %d", observedStartupParity, rtpWideRelayStartupMaxRateBps)
	}

	// Post-startup heavy 55-pkt burst P-frame (~64 KB > 48 KB): parityRateBps must cap at 22 Mbps.
	hookPacer.startupFramesLeft = 0
	heavyP := makePooled(55, 1100)
	defer videostream.ReleaseAll(heavyP)
	if got := selectPooledFrameRateBpsWithKey(hookPacer, time.Now(), heavyP, false); got != rtpWideRelayLargeFrameMaxPacingBps {
		t.Fatalf("post-startup heavy pooled P-frame rate = %d, want %d", got, rtpWideRelayLargeFrameMaxPacingBps)
	}
	if got := hookPacer.parityRateBps(); got != rtpWideRelayLargeFrameMaxPacingBps {
		t.Fatalf("post-startup heavy burst parityRateBps = %d, want %d", got, rtpWideRelayLargeFrameMaxPacingBps)
	}

	// Once debt clears, small pooled P-frame resumes full rateBps and parityRateBps follows.
	hookPacer.debtEnd = time.Time{}
	if got := selectPooledFrameRateBpsWithKey(hookPacer, time.Now(), smallP, false); got < targetBps {
		t.Fatalf("post-startup small pooled P-frame rate = %d, want >= %d", got, targetBps)
	}
	if got := hookPacer.parityRateBps(); got < targetBps {
		t.Fatalf("post-startup small P-frame parityRateBps = %d, want >= %d", got, targetBps)
	}
}
