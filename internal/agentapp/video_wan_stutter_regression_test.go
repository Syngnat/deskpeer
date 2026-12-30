package agentapp

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/videostream"
)

// TestWANDirectHighTargetBoundsBurstsOnResidentialUplink reproduces the
// 2026-12-30 Windows -> macOS srflx<->srflx diagnostics (1920x1080@60 H264,
// VideoToolbox target 37.3 Mbps, 34.9 ms RTT, 0.02% loss, Waiting Keyframe:
// reason=rtp_gap) where wanDirect let targetBps*3/2 (56 Mbps) and
// targetBps*5/4 (46.6 Mbps) override residential WAN burst caps and treated
// heavy 48-119 KB drag/scroll P-frames as unthrottled bursts.
func TestWANDirectHighTargetBoundsBurstsOnResidentialUplink(t *testing.T) {
	const (
		targetBps = 37_324_800 // 1920*1080*60*0.30 (exact macOS VideoToolbox target)
		fps       = 60
	)
	pacer := newRTPStreamPacerForTransport(targetBps, 0, fps, false, true)
	if !pacer.wanDirect {
		t.Fatal("expected wanDirect=true for srflx<->srflx pacer")
	}
	if pacer.rateBps > rtpWANMaxBurstPacingBps {
		t.Fatalf("WAN direct rateBps = %d bps, want <= %d bps (must not blow up to 1.5x = 56 Mbps)", pacer.rateBps, rtpWANMaxBurstPacingBps)
	}
	if pacer.largeFrameRateBps > rtpWANLargeFrameMaxPacingBps {
		t.Fatalf("WAN direct largeFrameRateBps = %d bps, want <= %d bps (must not blow up to 1.25x = 46.6 Mbps)", pacer.largeFrameRateBps, rtpWANLargeFrameMaxPacingBps)
	}

	makePkts := func(count, payloadBytes int) []*rtp.Packet {
		pkts := make([]*rtp.Packet, count)
		for i := range pkts {
			pkts[i] = &rtp.Packet{Payload: make([]byte, payloadBytes)}
		}
		return pkts
	}
	smallP := makePkts(12, 1100)   // ~14 KB steady desktop P-frame
	heavyDrag := makePkts(60, 1160) // ~73 KB macOS window-drag P-frame (> 48 KB, < 120 KB)
	largeIDR := makePkts(200, 1160) // ~245 KB 1080p H264 IDR keyframe

	t0 := time.Unix(1_700_000_000, 0)
	// Startup keyframe stays <= rtpWANStartupMaxRateBps (24 Mbps).
	if got := pacer.selectFrameRateBps(t0, largeIDR); got > rtpWANStartupMaxRateBps {
		t.Fatalf("WAN startup IDR rate = %d bps, want <= %d bps", got, rtpWANStartupMaxRateBps)
	}

	// Post-startup: small P-frames keep low-latency drain (<= 36 Mbps), while
	// heavy 73 KB drag P-frames and large IDRs stay bounded at <= 24 Mbps,
	// and burst catch-up stays bounded at <= 24 Mbps (never jumping to 40-56 Mbps).
	postStartup := t0.Add(rtpStartupCalmMaxWindow + time.Second)
	if got := pacer.selectFrameRateBps(postStartup, smallP); got < 24_000_000 || got > rtpWANMaxBurstPacingBps {
		t.Fatalf("WAN post-startup small P-frame rate = %d bps, want in [24M, %d]", got, rtpWANMaxBurstPacingBps)
	}
	if got := pacer.selectFrameRateBps(postStartup.Add(time.Second), heavyDrag); got > rtpWANLargeFrameMaxPacingBps {
		t.Fatalf("WAN post-startup heavy drag P-frame rate = %d bps, want <= %d bps", got, rtpWANLargeFrameMaxPacingBps)
	}
	if got := pacer.catchupRateBps(pacer.largeFrameRateBps); got > rtpWANLargeFrameMaxPacingBps {
		t.Fatalf("WAN burst catchup rate = %d bps, want <= %d bps", got, rtpWANLargeFrameMaxPacingBps)
	}

	// 25 Mbps / 40 ms cross-ISP residential uplink drop-tail simulation:
	// cold-start IDR, recovery IDR, and consecutive 80 KB window-drag P-frames
	// must transmit with 0 dropped packets.
	simPacer := newRTPStreamPacerForTransport(targetBps, 0, fps, false, true)
	link := &dropTailLink{rateBps: 25_000_000, bufferBytes: 25_000_000 / 8 * 40 / 1000}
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
			sendFrame(at, 240_000)
		case frame >= fps*7 && frame < fps*7+6:
			sendFrame(at, 85_000) // 6 consecutive heavy drag frames
		default:
			sendFrame(at, 12_000)
		}
	}
	if link.lost != 0 {
		t.Fatalf("25 Mbps / 40 ms cross-ISP WAN uplink dropped %d/%d packets", link.lost, link.sent)
	}

	// Fast 50-100 Mbps symmetric WAN fiber sustained high-bitrate stream:
	// continuous 40 Mbps motion (> 20.4 Mbps over 500 ms window) must unlock
	// sustainedFloorBps (>= 40 Mbps) so high-speed fiber does not back up at 24 Mbps,
	// while keyframes STILL remain capped at <= 24 Mbps.
	fiberPacer := newRTPStreamPacerForTransport(66_355_200, 0, fps, false, true)
	fiberStart := t0.Add(rtpStartupCalmMaxWindow + time.Second)
	fiberFrame := makePkts(72, 1160) // ~88 KB/frame * 60 fps ~= 42 Mbps sustained
	var lastFiberRate int
	for i := 0; i < 40; i++ {
		lastFiberRate = fiberPacer.selectFrameRateBps(fiberStart.Add(time.Duration(i)*interval), fiberFrame)
	}
	if lastFiberRate < 40_000_000 {
		t.Fatalf("sustained 42 Mbps WAN fiber P-frame rate = %d bps, want >= 40 Mbps (must not stay clamped at 24 Mbps)", lastFiberRate)
	}
	if keyRate := fiberPacer.selectRateForFrameWithBytes(fiberStart.Add(40*interval), rtpPacketsWireBytes(largeIDR), true, true); keyRate > rtpWANLargeFrameMaxPacingBps {
		t.Fatalf("WAN fiber keyframe rate = %d bps, want <= %d bps", keyRate, rtpWANLargeFrameMaxPacingBps)
	}
}

func TestWANDirectHeavyDragPFrameEmitsLightweightXORFECWhileLANAndSmallSkip(t *testing.T) {
	// 0.02% background cross-ISP loss (below 0.2% fecActiveLossThreshold):
	// multi-packet WAN drag/scroll P-frames (>= 16 pkts) emit 1 lightweight XOR
	// parity packet (minParity=0 -> AdaptiveFECParams XOR/1) for 0ms tail-loss
	// recovery, while small P-frames (< 16 pkts) and LAN P2P stay 0% overhead.
	const lowWANLoss = 0.0002
	if !shouldEmitVideoFrameFECForTransport(false, 24, lowWANLoss, 0, true, false) {
		t.Fatal("expected 24-packet WAN direct drag P-frame to emit lightweight XOR FEC")
	}
	if !shouldEmitVideoFrameFECForTransport(false, 24, lowWANLoss, 0, false, true) {
		t.Fatal("expected 24-packet wide-TURN drag P-frame to emit lightweight XOR FEC")
	}
	if got := fecMinParityForFrame(false, 24, lowWANLoss, 0); got != 0 {
		t.Fatalf("WAN burst P-frame minParity = %d, want 0 (lightweight 1-shard XOR)", got)
	}
	if shouldEmitVideoFrameFECForTransport(false, 10, lowWANLoss, 0, true, false) {
		t.Fatal("small 10-packet WAN P-frame should skip redundant FEC at 0.02% loss")
	}
	if shouldEmitVideoFrameFECForTransport(false, 24, lowWANLoss, 0, false, false) {
		t.Fatal("LAN P2P P-frame at 0.02% loss should skip redundant FEC")
	}
}

type fakeFECWriteStream struct {
	mu      sync.Mutex
	packets []*rtp.Packet
}

func (f *fakeFECWriteStream) WriteRTP(header *rtp.Header, payload []byte) (int, error) {
	cp := &rtp.Packet{
		Header:  *header,
		Payload: append([]byte(nil), payload...),
	}
	f.mu.Lock()
	f.packets = append(f.packets, cp)
	f.mu.Unlock()
	return len(payload), nil
}

func (f *fakeFECWriteStream) Write(b []byte) (int, error) { return len(b), nil }

type fakeFECTrackLocalContext struct {
	codec  webrtc.RTPCodecParameters
	writer webrtc.TrackLocalWriter
}

func (c *fakeFECTrackLocalContext) CodecParameters() []webrtc.RTPCodecParameters {
	return []webrtc.RTPCodecParameters{c.codec}
}
func (c *fakeFECTrackLocalContext) HeaderExtensions() []webrtc.RTPHeaderExtensionParameter {
	return nil
}
func (c *fakeFECTrackLocalContext) SSRC() webrtc.SSRC                       { return 0x12345678 }
func (c *fakeFECTrackLocalContext) SSRCRetransmission() webrtc.SSRC         { return 0 }
func (c *fakeFECTrackLocalContext) SSRCForwardErrorCorrection() webrtc.SSRC { return 0 }
func (c *fakeFECTrackLocalContext) WriteStream() webrtc.TrackLocalWriter {
	return c.writer
}
func (c *fakeFECTrackLocalContext) ID() string { return "fec-test-binding" }
func (c *fakeFECTrackLocalContext) RTCPReader() interceptor.RTCPReader {
	return nil
}

// TestRunPooledPacerLoopWANDirectEmitsXORFECOnHeavyDragPFrame exercises the real
// runPooledPacerLoopWithWriter seam with a bound PT 112 FEC track and verifies:
//  1. Heavy 48+ KB drag P-frame on wanDirect triggers isBurstPooledFrame pacing
//     (<= 24 Mbps, largeBurstActive=true).
//  2. Multi-packet WAN drag P-frame (>= 16 pkts) at 0.02% background loss emits
//     exactly 1 valid PT 112 XOR parity shard protecting all frame packets.
func TestRunPooledPacerLoopWANDirectEmitsXORFECOnHeavyDragPFrame(t *testing.T) {
	peer, err := session.New(client.ICECredentials{})
	if err != nil {
		t.Fatalf("session.New: %v", err)
	}
	defer peer.Close()

	fecTrack, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType:  session.MimeTypeFEC,
		ClockRate: 90000,
	}, "screen-fec", "deskpeer")
	if err != nil {
		t.Fatalf("NewTrackLocalStaticRTP: %v", err)
	}
	fecWriter := &fakeFECWriteStream{}
	if _, err := fecTrack.Bind(&fakeFECTrackLocalContext{
		codec: webrtc.RTPCodecParameters{
			RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: session.MimeTypeFEC, ClockRate: 90000},
			PayloadType:        session.FECPayloadType,
		},
		writer: fecWriter,
	}); err != nil {
		t.Fatalf("fecTrack.Bind: %v", err)
	}

	ls := &liveSession{
		peer:      peer,
		fecSender: session.NewVideoFECSender(peer, fecTrack),
	}
	ls.wanDirectTransport.Store(true)
	ls.bitrateMu.Lock()
	ls.lastLossRate = 0.0002 // 0.02% cross-ISP background loss
	ls.lastLossAt = time.Now()
	ls.bitrateMu.Unlock()

	pacer := newRTPStreamPacerForTransport(37_324_800, 0, 60, false, true)
	pacer.startupFramesLeft = 0 // test post-startup steady drag frame
	defer pacer.stop()

	pool := videostream.NewPacketPool(128)
	const dragPkts = 48 // > 40 pkts / > 48 KB burst threshold and >= 16 pkts FEC threshold
	batchPkts := make([]*videostream.PooledPacket, dragPkts)
	for i := 0; i < dragPkts; i++ {
		pkt := pool.Acquire()
		pkt.PayloadLen = 1100
		batchPkts[i] = pkt
	}

	rtpQueue := make(chan pooledFrameBatch, 1)
	recycleCh := make(chan []*videostream.PooledPacket, 2)
	doneCh := make(chan error, 1)
	rtpQueue <- pooledFrameBatch{packets: batchPkts, frameID: 42, isKeyframe: false}
	close(rtpQueue)

	primaryWritten := 0
	ls.runPooledPacerLoopWithWriter(
		context.Background(),
		protocol.VideoCodecH264,
		pacer,
		pool,
		rtpQueue,
		recycleCh,
		nil,
		false,
		0,
		60,
		func(*rtp.Packet) error {
			primaryWritten++
			return nil
		},
		doneCh,
	)

	if primaryWritten != dragPkts {
		t.Fatalf("primaryWritten = %d, want %d", primaryWritten, dragPkts)
	}
	if pacer.activeFrameRateBps > rtpWANLargeFrameMaxPacingBps {
		t.Fatalf("pooled WAN heavy drag P-frame activeFrameRateBps = %d, want <= %d", pacer.activeFrameRateBps, rtpWANLargeFrameMaxPacingBps)
	}

	fecWriter.mu.Lock()
	fecPkts := append([]*rtp.Packet(nil), fecWriter.packets...)
	fecWriter.mu.Unlock()
	if len(fecPkts) != 1 {
		t.Fatalf("WAN drag P-frame emitted %d FEC parity packets, want 1 lightweight XOR shard", len(fecPkts))
	}
	hdr, err := videostream.ParseFECPacketHeader(fecPkts[0].Payload)
	if err != nil {
		t.Fatalf("ParseFECPacketHeader: %v", err)
	}
	if hdr.Mode != videostream.FECModeXOR || hdr.DataCount != dragPkts || hdr.ParityCount != 1 || hdr.FrameID != 42 {
		t.Fatalf("FEC header = %+v, want XOR DataCount=%d ParityCount=1 FrameID=42", hdr, dragPkts)
	}
}


