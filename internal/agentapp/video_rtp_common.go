//go:build windows || darwin || linux

package agentapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/videostream"
	"syngnat.top/deskpeer/internal/winlock"
)

func (s *liveSession) selectVideoEncoder(codec protocol.VideoCodec) (string, bool) {
	if s == nil || s.agent == nil {
		return "", false
	}
	candidates := s.agent.videoEncoders(codec)
	if len(candidates) == 0 {
		return s.agent.videoEncoder(codec), false
	}
	s.disabledEncoderMu.Lock()
	defer s.disabledEncoderMu.Unlock()
	for i, name := range candidates {
		if s.disabledEncoders[name] {
			continue
		}
		hasNext := false
		for j := i + 1; j < len(candidates); j++ {
			if !s.disabledEncoders[candidates[j]] {
				hasNext = true
				break
			}
		}
		return name, hasNext
	}
	return "", false
}

func (s *liveSession) disableVideoEncoder(name string) {
	if s == nil || name == "" {
		return
	}
	s.disabledEncoderMu.Lock()
	if s.disabledEncoders == nil {
		s.disabledEncoders = make(map[string]bool)
	}
	s.disabledEncoders[name] = true
	s.disabledEncoderMu.Unlock()
}

func isNativeCaptureBackend(backend string) bool {
	switch backend {
	case "dxgi", "dxgi-nv12", "dxgi-yuv420p", "sck", "cgdisplay", "wayland-pipewire":
		return true
	default:
		return false
	}
}

const videoMidStreamHealthyReset = 30 * time.Second

var videoMidStreamStallTimeout = 6 * time.Second

func videoFirstFrameTimeout(codec protocol.VideoCodec) time.Duration {
	return videoFirstFrameTimeoutForBackend(codec, "")
}

func videoFirstFrameTimeoutForBackend(codec protocol.VideoCodec, captureBackend string) time.Duration {
	if isNativeCaptureBackend(captureBackend) {
		if codec == protocol.VideoCodecAV1 {
			return 6 * time.Second
		}
		return 5 * time.Second
	}
	if codec == protocol.VideoCodecAV1 {
		return 15 * time.Second
	}
	return 10 * time.Second
}

const (
	// ivfStampQueueCapacity keeps wall-clock RTP timestamping decoupled from
	// immediate downstream packetization without creating a deep FIFO backlog
	// (2 frames keeps total pre-network depth <= 5 frames so backpressure
	// reaches asyncRawPipeWriter quickly and drops stale raw frames instead of
	// queuing 300ms+ of hover/drag latency).
	ivfStampQueueCapacity = 2
)

type stampedIVFFrame struct {
	data []byte
	at   time.Time
}

// pacerBackpressureClock tracks cumulative time the IVF reader spent blocked
// on downstream pacing queues using a single mutex so begin/end/total never
// suffer lost-update or double-count ordering races between reader and watchdog.
type pacerBackpressureClock struct {
	mu         sync.Mutex
	blocked    time.Duration
	blockStart time.Time
}

func (c *pacerBackpressureClock) begin() {
	c.mu.Lock()
	if c.blockStart.IsZero() {
		c.blockStart = time.Now()
	}
	c.mu.Unlock()
}

func (c *pacerBackpressureClock) end() {
	c.mu.Lock()
	if !c.blockStart.IsZero() {
		if delta := time.Since(c.blockStart); delta > 0 {
			c.blocked += delta
		}
		c.blockStart = time.Time{}
	}
	c.mu.Unlock()
}

func (c *pacerBackpressureClock) total() time.Duration {
	c.mu.Lock()
	total := c.blocked
	if !c.blockStart.IsZero() {
		if inflight := time.Since(c.blockStart); inflight > 0 {
			total += inflight
		}
	}
	c.mu.Unlock()
	return total
}

func rtpSendQueueCapacity(relay bool, relayNodeMaxKbps int) int {
	if !relay {
		// Give P2P high-refresh streams (90/120fps) enough queue cushion (~50ms at
		// 120fps) so keyframe pacing bursts do not block the capture/encode loop.
		return 6
	}
	relayCapBps := effectiveRelayCapBps(relayNodeMaxKbps)
	if relayCapBps > 0 && relayCapBps <= 6_000_000 {
		return 5
	}
	return 3
}

type pooledFrameBatch struct {
	packets    []*videostream.PooledPacket
	frameID    uint16
	isKeyframe bool
}

const (
	fecActiveLossThreshold = 0.002 // >0.2% loss enables per-frame P-frame FEC
	fecHighLossThreshold   = 0.03  // >=3% loss upgrades large keyframes to 3 RS shards
	fecMinPFrameBurstPkts    = 5  // single 0%-loss storm: skip tiny 1..4 pkt P-frames
	fecMinPFrameStormPkts    = 2  // repeated PLI storms (NACK-masked loss): protect small desktop P-frames too
	fecMinWANBurstPFramePkts = 16 // cross-ISP WAN/wide-TURN motion P-frames: 1 XOR shard (<=6% overhead, 0ms tail-loss recovery)
)

// shouldEmitVideoFrameFEC gates auxiliary FEC emission so healthy zero-loss P2P
// links at 60/90/120fps do not double UDP packet rates with redundant parity on
// every small P-frame, while still protecting keyframes and any link with real
// observed loss or recent PLI storms.
func shouldEmitVideoFrameFEC(isKeyframe bool, packetCount int, lossRate float64, recentPLIStorms int) bool {
	if packetCount <= 0 {
		return false
	}
	if isKeyframe {
		return true
	}
	if lossRate > fecActiveLossThreshold {
		return true
	}
	if recentPLIStorms >= rtcpPLIStormStepDownThreshold && packetCount >= fecMinPFrameStormPkts {
		return true
	}
	if recentPLIStorms > 0 && packetCount >= fecMinPFrameBurstPkts {
		return true
	}
	return false
}

// shouldEmitVideoFrameFECForTransport additionally enables lightweight 1-shard
// XOR parity on multi-packet motion/drag P-frames (>= 16 pkts) over cross-ISP
// WAN direct (srflx/prflx) and wide TURN links so isolated 0.02% tail-dropped
// packets recover in 0 ms without SkipLastN(2)/NACK/rtp_gap freezes, while
// keeping LAN P2P and small P-frames at 0% FEC overhead.
func shouldEmitVideoFrameFECForTransport(isKeyframe bool, packetCount int, lossRate float64, recentPLIStorms int, wanDirect, wideRelay bool) bool {
	if shouldEmitVideoFrameFEC(isKeyframe, packetCount, lossRate, recentPLIStorms) {
		return true
	}
	return (wanDirect || wideRelay) && packetCount >= fecMinWANBurstPFramePkts
}

func fecMinParityForFrame(isKeyframe bool, packetCount int, lossRate float64, recentPLIStorms int) int {
	if packetCount <= 0 {
		return 0
	}
	// Large keyframes (> 100 packets / > 120 KB) occur at most once per 20s GOP
	// and are the primary 0 fps cliff on cross-ISP P2P bursts where 1 XOR shard
	// cannot recover 2 consecutive tail-dropped packets. Small keyframes on a
	// clean link keep lightweight 1-shard XOR (minParity = 0).
	if isKeyframe && packetCount > rtpLargeFramePackets {
		if lossRate >= fecHighLossThreshold {
			return 3
		}
		return 2
	}
	if lossRate <= fecActiveLossThreshold && recentPLIStorms == 0 {
		return 0
	}
	minParity := 0
	if isKeyframe || packetCount > rtpLargeFramePackets {
		if packetCount >= rtpLargeFramePackets && lossRate >= fecHighLossThreshold {
			minParity = 3
		} else {
			minParity = 2
		}
	} else if lossRate > fecActiveLossThreshold && packetCount >= fecMinPFrameStormPkts {
		minParity = 1
	} else if recentPLIStorms >= rtcpPLIStormStepDownThreshold && packetCount >= fecMinPFrameStormPkts {
		minParity = 1
	} else if recentPLIStorms > 0 && packetCount >= fecMinPFrameBurstPkts {
		minParity = 1
	}
	return minParity
}

func isEncodedFrameKeyframe(codec protocol.VideoCodec, frame []byte) bool {
	if len(frame) == 0 {
		return false
	}
	switch protocol.NormalizeVideoCodec(codec) {
	case protocol.VideoCodecVP8:
		return (frame[0] & 0x01) == 0
	case protocol.VideoCodecVP9:
		if (frame[0] >> 6) != 2 {
			return false
		}
		profile := ((frame[0] >> 5) & 1) | (((frame[0] >> 4) & 1) << 1)
		if profile == 3 {
			if (frame[0] & 0x04) != 0 {
				return false // show_existing_frame
			}
			return (frame[0] & 0x02) == 0
		}
		if (frame[0] & 0x08) != 0 {
			return false // show_existing_frame
		}
		return (frame[0] & 0x04) == 0
	case protocol.VideoCodecAV1:
		// Check for OBU_SEQUENCE_HEADER (type 1) or keyframe header in initial OBUs.
		off := 0
		for off < len(frame) && off < 64 {
			hdr := frame[off]
			obuType := (hdr >> 3) & 0x0f
			if obuType == 1 {
				return true
			}
			hasExt := (hdr & 0x04) != 0
			hasSize := (hdr & 0x02) != 0
			off++
			if hasExt {
				off++
			}
			if !hasSize {
				if (obuType == 3 || obuType == 6) && off < len(frame) && (frame[off]&0x80) == 0 && ((frame[off]>>5)&0x03) == 0 {
					return true
				}
				break
			}
			if off >= len(frame) {
				break
			}
			var sz uint64
			var shift uint
			for off < len(frame) && shift < 56 {
				b := frame[off]
				off++
				sz |= uint64(b&0x7f) << shift
				if (b & 0x80) == 0 {
					break
				}
				shift += 7
			}
			if obuType == 3 || obuType == 6 {
				if off < len(frame) && (frame[off]&0x80) == 0 && ((frame[off]>>5)&0x03) == 0 {
					return true
				}
			}
			if sz > uint64(len(frame)-off) {
				break
			}
			off += int(sz)
		}
		return false
	case protocol.VideoCodecH264:
		for i := 0; i+3 < len(frame) && i < 512; i++ {
			if frame[i] == 0 && frame[i+1] == 0 {
				nalStart := -1
				if frame[i+2] == 1 {
					nalStart = i + 3
				} else if i+4 < len(frame) && frame[i+2] == 0 && frame[i+3] == 1 {
					nalStart = i + 4
				}
				if nalStart >= 0 && nalStart < len(frame) {
					nalType := frame[nalStart] & 0x1f
					if nalType == 5 || nalType == 7 {
						return true
					}
					i = nalStart
				}
			}
		}
		return false
	case protocol.VideoCodecHEVC:
		for i := 0; i+4 < len(frame) && i < 512; i++ {
			if frame[i] == 0 && frame[i+1] == 0 {
				nalStart := -1
				if frame[i+2] == 1 {
					nalStart = i + 3
				} else if i+4 < len(frame) && frame[i+2] == 0 && frame[i+3] == 1 {
					nalStart = i + 4
				}
				if nalStart >= 0 && nalStart < len(frame) {
					nalType := (frame[nalStart] >> 1) & 0x3f
					if nalType == 19 || nalType == 20 || nalType == 21 || nalType == 32 || nalType == 33 {
						return true
					}
					i = nalStart
				}
			}
		}
		return false
	default:
		return false
	}
}

func (s *liveSession) ensureVideoPacketPool() *videostream.PacketPool {
	if s.videoPacketPool == nil {
		s.videoPacketPool = videostream.NewPacketPool(videostream.DefaultPacketPoolCapacity)
	}
	return s.videoPacketPool
}

func (s *liveSession) currentPacketLossRate() float64 {
	if s == nil {
		return 0
	}
	s.bitrateMu.Lock()
	lossRate := s.lastLossRate
	lossPct := s.lastLossPct
	lossAt := s.lastLossAt
	s.bitrateMu.Unlock()
	if lossAt.IsZero() || time.Since(lossAt) > 15*time.Second {
		return 0
	}
	if lossRate > 0 {
		return lossRate
	}
	if lossPct <= 0 {
		return 0
	}
	return float64(lossPct) / 100.0
}

// videoWireSeqTracker assigns contiguous per-codec wire RTP sequence numbers at
// actual send time (right before track.WriteRTP) so cancelled unsent batches in
// rtpSendQueue across FFmpeg/encoder restarts never leave RTP sequence gaps on
// the wire (which previously forced viewer reorder timeouts + waitingForKeyframe).
type videoWireSeqTracker struct {
	av1  atomic.Uint32
	vp9  atomic.Uint32
	vp8  atomic.Uint32
	h264 atomic.Uint32
	hevc atomic.Uint32
}

func (t *videoWireSeqTracker) next(codec protocol.VideoCodec) uint16 {
	if t == nil {
		return 0
	}
	switch protocol.NormalizeVideoCodec(codec) {
	case protocol.VideoCodecAV1:
		return uint16(t.av1.Add(1))
	case protocol.VideoCodecVP9:
		return uint16(t.vp9.Add(1))
	case protocol.VideoCodecVP8:
		return uint16(t.vp8.Add(1))
	case protocol.VideoCodecH264:
		return uint16(t.h264.Add(1))
	case protocol.VideoCodecHEVC:
		return uint16(t.hevc.Add(1))
	default:
		return uint16(t.av1.Add(1))
	}
}

func isLargePooledFrame(packets []*videostream.PooledPacket) bool {
	return exceedsPooledFrameThreshold(packets, rtpLargeFramePackets, rtpLargeFrameWireBytes)
}

func exceedsPooledFrameThreshold(packets []*videostream.PooledPacket, maxPackets, maxWireBytes int) bool {
	if len(packets) > maxPackets {
		return true
	}
	wireBytes := 0
	for _, pkt := range packets {
		if pkt == nil {
			continue
		}
		wireBytes += pkt.Header.MarshalSize() + pkt.PayloadLen + rtpWireOverheadBytes
		if wireBytes > maxWireBytes {
			return true
		}
	}
	return false
}

func isBurstPooledFrame(p *rtpStreamPacer, packets []*videostream.PooledPacket) bool {
	if p != nil && (p.wideRelay || p.wanDirect) {
		return exceedsPooledFrameThreshold(packets, rtpWideRelayBurstFramePackets, rtpWideRelayBurstFrameWireBytes)
	}
	return isLargePooledFrame(packets)
}

func selectPooledFrameRateBps(p *rtpStreamPacer, now time.Time, packets []*videostream.PooledPacket) int {
	return selectPooledFrameRateBpsWithKey(p, now, packets, false)
}

func pooledPacketsWireBytes(packets []*videostream.PooledPacket) int64 {
	var total int64
	for _, pkt := range packets {
		if pkt == nil {
			continue
		}
		total += int64(pkt.Header.MarshalSize() + pkt.PayloadLen + rtpWireOverheadBytes)
	}
	return total
}

func selectPooledFrameRateBpsWithKey(p *rtpStreamPacer, now time.Time, packets []*videostream.PooledPacket, isKeyframe bool) int {
	if p == nil {
		return 0
	}
	return p.selectRateForFrameWithBytes(now, pooledPacketsWireBytes(packets), isBurstPooledFrame(p, packets), isKeyframe)
}

func updateStreamPacerRate(p *rtpStreamPacer, targetBps, relayCapKbps, fps int, relay bool) {
	if p == nil {
		return
	}
	updateStreamPacerRateForTransport(p, targetBps, relayCapKbps, fps, relay, p.wanDirect)
}

func updateStreamPacerRateForTransport(p *rtpStreamPacer, targetBps, relayCapKbps, fps int, relay, wanDirect bool) {
	if p == nil || targetBps <= 0 {
		return
	}
	updated := newRTPStreamPacerForTransport(targetBps, relayCapKbps, fps, relay, wanDirect)
	p.targetBps = updated.targetBps
	p.rateBps = updated.rateBps
	p.largeFrameRateBps = updated.largeFrameRateBps
	p.sustainedFloorBps = updated.sustainedFloorBps
	p.startupMaxRateBps = updated.startupMaxRateBps
	p.burstWindow = updated.burstWindow
	p.maxBacklog = updated.maxBacklog
	p.largeFrameMaxBacklog = updated.largeFrameMaxBacklog
	p.tightRelay = updated.tightRelay
	p.wanDirect = updated.wanDirect
	p.wideRelay = updated.wideRelay
}

func writePooledFrame(p *rtpStreamPacer, ctx context.Context, packets []*videostream.PooledPacket, rtpPkt *rtp.Packet, write func(*rtp.Packet) error) error {
	return writePooledFrameWithBlockHookAndSeq(p, ctx, packets, rtpPkt, write, nil, nil)
}

func writePooledFrameWithBlockHook(p *rtpStreamPacer, ctx context.Context, packets []*videostream.PooledPacket, rtpPkt *rtp.Packet, write func(*rtp.Packet) error, onBlock func(blockStart, blockEnd int)) error {
	return writePooledFrameWithBlockHookAndSeq(p, ctx, packets, rtpPkt, write, onBlock, nil)
}

func writePooledFrameWithBlockHookAndSeq(p *rtpStreamPacer, ctx context.Context, packets []*videostream.PooledPacket, rtpPkt *rtp.Packet, write func(*rtp.Packet) error, onBlock func(blockStart, blockEnd int), assignSeq func() uint16) error {
	return writePooledFrameWithKey(p, ctx, packets, false, rtpPkt, write, onBlock, assignSeq)
}

func writePooledFrameWithKey(p *rtpStreamPacer, ctx context.Context, packets []*videostream.PooledPacket, isKeyframe bool, rtpPkt *rtp.Packet, write func(*rtp.Packet) error, onBlock func(blockStart, blockEnd int), assignSeq func() uint16) error {
	frameStart := time.Now()
	rateBps := selectPooledFrameRateBpsWithKey(p, frameStart, packets, isKeyframe)
	var frameDeadline time.Time
	if !p.tightRelay {
		if capWindow := p.frameBacklogCap(); capWindow > 0 {
			frameDeadline = frameStart.Add(capWindow)
		}
	}
	catchupActive := false
	catchupRateBps := p.catchupRateBps(rateBps)
	blockStart := 0
	for i, pkt := range packets {
		if pkt != nil {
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
			wireBytes := pkt.Header.MarshalSize() + pkt.PayloadLen + rtpWireOverheadBytes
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
			} else if err := ctx.Err(); err != nil {
				return err
			}
			// Assign contiguous wire RTP sequence numbers right before write so
			// cancelled rtpSendQueue batches never skip sequence numbers, while
			// mutating pkt.Header in place so onBlock FEC uses the exact wire seqs.
			if assignSeq != nil {
				pkt.Header.SequenceNumber = assignSeq()
			}
			rtpPkt.Header = pkt.Header
			rtpPkt.Payload = pkt.Payload()
			if err := write(rtpPkt); err != nil {
				return err
			}
		}
		if onBlock != nil && ((i+1-blockStart) >= videostream.MaxFECDataShards || i == len(packets)-1) {
			onBlock(blockStart, i+1)
			blockStart = i + 1
			if err := ctx.Err(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *liveSession) runPooledPacerLoop(
	ctx context.Context,
	codec protocol.VideoCodec,
	streamPacer *rtpStreamPacer,
	pool *videostream.PacketPool,
	rtpSendQueue <-chan pooledFrameBatch,
	recycleCh chan<- []*videostream.PooledPacket,
	pendingPacerBps *atomic.Int64,
	relay bool,
	relayCapKbps int,
	fps int,
	track *webrtc.TrackLocalStaticRTP,
	done chan<- error,
) {
	s.runPooledPacerLoopWithWriter(ctx, codec, streamPacer, pool, rtpSendQueue, recycleCh, pendingPacerBps, relay, relayCapKbps, fps, track.WriteRTP, done)
}

func (s *liveSession) runPooledPacerLoopWithWriter(
	ctx context.Context,
	codec protocol.VideoCodec,
	streamPacer *rtpStreamPacer,
	pool *videostream.PacketPool,
	rtpSendQueue <-chan pooledFrameBatch,
	recycleCh chan<- []*videostream.PooledPacket,
	pendingPacerBps *atomic.Int64,
	relay bool,
	relayCapKbps int,
	fps int,
	writeRTP func(*rtp.Packet) error,
	done chan<- error,
) {
	defer streamPacer.stop()
	defer func() {
		for batch := range rtpSendQueue {
			pool.ReleaseAll(batch.packets)
		}
	}()
	assignSeq := func() uint16 {
		return s.wireSeq.next(codec)
	}
	var rtpScratch rtp.Packet
	paceParity := func(wireBytes int) error {
		now := time.Now()
		rateBps := streamPacer.parityRateBps()
		sendAt := streamPacer.schedulePacketAtRate(now, wireBytes, rateBps)
		if wait := sendAt.Sub(now); wait >= rtpPacingMinSleep {
			return streamPacer.sleep(ctx, wait)
		}
		return ctx.Err()
	}
	for batch := range rtpSendQueue {
		if ctx.Err() != nil {
			pool.ReleaseAll(batch.packets)
			return
		}
		var newBps int64
		if pendingPacerBps != nil {
			newBps = pendingPacerBps.Swap(0)
		}
		wanDirect := !relay && s.wanDirectTransport.Load()
		if newBps > 0 || (wanDirect != streamPacer.wanDirect && streamPacer.targetBps > 0) {
			effectiveBps := int(newBps)
			if effectiveBps <= 0 {
				effectiveBps = streamPacer.targetBps
			}
			updateStreamPacerRateForTransport(streamPacer, effectiveBps, relayCapKbps, fps, relay, wanDirect)
		}
		var onBlock func(blockStart, blockEnd int)
		if s.fecSender != nil && s.peer != nil && s.peer.ShouldEmitVideoFEC() && len(batch.packets) > 0 {
			lossRate := s.currentPacketLossRate()
			recentStorms := s.recentPLIStormCount(time.Now())
			if shouldEmitVideoFrameFECForTransport(batch.isKeyframe, len(batch.packets), lossRate, recentStorms, streamPacer.wanDirect, streamPacer.wideRelay) {
				minParity := fecMinParityForFrame(batch.isKeyframe, len(batch.packets), lossRate, recentStorms)
				totalPkts := len(batch.packets)
				onBlock = func(blockStart, blockEnd int) {
					if blockStart >= blockEnd || batch.packets[blockStart] == nil {
						return
					}
					blockPkts := batch.packets[blockStart:blockEnd]
					blockBaseSeq := batch.packets[blockStart].Header.SequenceNumber
					_, _ = s.fecSender.EmitBlockParityPaced(
						batch.frameID,
						blockBaseSeq,
						blockPkts,
						blockEnd == totalPkts,
						lossRate,
						minParity,
						pool,
						paceParity,
					)
				}
			}
		}
		if err := writePooledFrameWithKey(streamPacer, ctx, batch.packets, batch.isKeyframe, &rtpScratch, writeRTP, onBlock, assignSeq); err != nil {
			pool.ReleaseAll(batch.packets)
			if ctx.Err() == nil {
				done <- err
			}
			return
		}
		pool.ReleaseAll(batch.packets)
		select {
		case recycleCh <- batch.packets[:0]:
		default:
		}
		if s.videoFrameAt.Load() == 0 {
			s.videoFrameAt.CompareAndSwap(0, time.Now().UnixNano())
		}
		s.videoFrameSent.Store(true)
		s.videoFramesSent.Add(1)
	}
}

type videoFrameReader interface {
	ReadFrame() ([]byte, error)
}

type annexBFrameReader struct {
	r        io.Reader
	splitter *videostream.AnnexBSplitter
	buf      []byte
	pending  []videostream.AccessUnit
	head     int
	eof      bool
}

func newAnnexBFrameReader(r io.Reader, codec protocol.VideoCodec) (*annexBFrameReader, error) {
	splitter, err := videostream.NewAnnexBSplitter(codec)
	if err != nil {
		return nil, err
	}
	return &annexBFrameReader{
		r:        r,
		splitter: splitter,
		buf:      make([]byte, 64<<10),
	}, nil
}

func (a *annexBFrameReader) ReadFrame() ([]byte, error) {
	for a.head >= len(a.pending) {
		a.pending = a.pending[:0]
		a.head = 0
		if a.eof {
			return nil, io.EOF
		}
		n, err := a.r.Read(a.buf)
		if n > 0 {
			aus := a.splitter.Feed(a.buf[:n])
			a.pending = append(a.pending, aus...)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				a.eof = true
				aus := a.splitter.Flush()
				a.pending = append(a.pending, aus...)
				if len(a.pending) == 0 {
					return nil, io.EOF
				}
				break
			}
			if len(a.pending) == 0 {
				return nil, err
			}
			a.eof = true
		}
	}
	au := a.pending[a.head]
	a.head++
	return au.Data, nil
}

func newVideoStreamFrameReader(r io.Reader, codec protocol.VideoCodec) (videoFrameReader, error) {
	norm := protocol.NormalizeVideoCodec(codec)
	if norm == protocol.VideoCodecH264 || norm == protocol.VideoCodecHEVC {
		return newAnnexBFrameReader(r, norm)
	}
	return videostream.NewIVFFrameReader(r, codec)
}

// runIVFToRTPPipeline reads IVF (or Annex-B H264/HEVC) frames from r in a
// dedicated non-blocking reader goroutine that stamps time.Now() immediately on
// read, then packetizes and forwards into rtpSendQueue so downstream pacer
// stalls never skew RTP timestamps. Closes rtpSendQueue when finished.
func runIVFToRTPPipeline(
	ctx context.Context,
	r io.Reader,
	codec protocol.VideoCodec,
	packetizer *videostream.Packetizer,
	rtpSendQueue chan<- []*rtp.Packet,
	backpressure *pacerBackpressureClock,
	onFrame func(now time.Time),
	done chan<- error,
) {
	defer close(rtpSendQueue)
	reader, err := newVideoStreamFrameReader(r, codec)
	if err != nil {
		done <- err
		return
	}
	stampedQueue := make(chan stampedIVFFrame, ivfStampQueueCapacity)
	ivfDone := make(chan struct{})
	go func() {
		defer close(ivfDone)
		defer close(stampedQueue)
		for {
			frame, rerr := reader.ReadFrame()
			if rerr != nil {
				if errors.Is(rerr, io.EOF) {
					done <- nil
				} else {
					done <- rerr
				}
				return
			}
			now := time.Now()
			if onFrame != nil {
				onFrame(now)
			}
			item := stampedIVFFrame{data: frame, at: now}
			select {
			case stampedQueue <- item:
			default:
				if backpressure != nil {
					backpressure.begin()
				}
				select {
				case stampedQueue <- item:
					if backpressure != nil {
						backpressure.end()
					}
				case <-ctx.Done():
					if backpressure != nil {
						backpressure.end()
					}
					return
				}
			}
		}
	}()

loop:
	for item := range stampedQueue {
		if ctx.Err() != nil {
			break loop
		}
		packets := packetizer.PacketizeAt(item.data, item.at)
		if len(packets) == 0 {
			continue
		}
		select {
		case rtpSendQueue <- packets:
		case <-ctx.Done():
			break loop
		}
	}
	<-ivfDone
}

func (s *liveSession) nextFECFrameID() uint16 {
	if s == nil {
		return 0
	}
	return uint16(s.fecFrameID.Add(1))
}

// runPooledStreamToRTPPipeline reads IVF or Annex-B frames from r and
// packetizes directly into pre-allocated PooledPacket buffers from pool.
func runPooledStreamToRTPPipeline(
	ctx context.Context,
	r io.Reader,
	codec protocol.VideoCodec,
	packetizer *videostream.Packetizer,
	pool *videostream.PacketPool,
	nextFrameID func() uint16,
	rtpSendQueue chan<- pooledFrameBatch,
	recycleCh <-chan []*videostream.PooledPacket,
	backpressure *pacerBackpressureClock,
	onFrame func(now time.Time),
	done chan<- error,
) {
	defer close(rtpSendQueue)
	reader, err := newVideoStreamFrameReader(r, codec)
	if err != nil {
		done <- err
		return
	}
	stampedQueue := make(chan stampedIVFFrame, ivfStampQueueCapacity)
	ivfDone := make(chan struct{})
	go func() {
		defer close(ivfDone)
		defer close(stampedQueue)
		for {
			frame, rerr := reader.ReadFrame()
			if rerr != nil {
				if errors.Is(rerr, io.EOF) {
					done <- nil
				} else {
					done <- rerr
				}
				return
			}
			now := time.Now()
			if onFrame != nil {
				onFrame(now)
			}
			item := stampedIVFFrame{data: frame, at: now}
			select {
			case stampedQueue <- item:
			default:
				if backpressure != nil {
					backpressure.begin()
				}
				select {
				case stampedQueue <- item:
					if backpressure != nil {
						backpressure.end()
					}
				case <-ctx.Done():
					if backpressure != nil {
						backpressure.end()
					}
					return
				}
			}
		}
	}()

	var localFrameID uint16
loop:
	for item := range stampedQueue {
		if ctx.Err() != nil {
			break loop
		}
		var dst []*videostream.PooledPacket
		select {
		case dst = <-recycleCh:
		default:
		}
		pkts, perr := packetizer.PacketizeAtInto(codec, item.data, item.at, videostream.RTPMTU, pool, dst)
		if perr != nil || len(pkts) == 0 {
			videostream.ReleaseAll(pkts)
			continue
		}
		var frameID uint16
		if nextFrameID != nil {
			frameID = nextFrameID()
		} else {
			localFrameID++
			frameID = localFrameID
		}
		isKey := isEncodedFrameKeyframe(codec, item.data)
		select {
		case rtpSendQueue <- pooledFrameBatch{packets: pkts, frameID: frameID, isKeyframe: isKey}:
		case <-ctx.Done():
			videostream.ReleaseAll(pkts)
			break loop
		}
	}
	<-ivfDone
}

func (s *liveSession) rtpVideoLoop(ctx context.Context, codec protocol.VideoCodec) error {
	endTimer := beginVideoHighResTimer()
	defer endTimer()
	endRealtime := mediaexec.BeginRealtimeMedia()
	defer endRealtime()

	track := s.videoTracks[codec]
	if track == nil {
		return fmt.Errorf("%s RTP track is not configured", codec)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return fmt.Errorf("%s RTP video unsupported on %s", codec, runtime.GOOS)
	}
	for {
		encoder, hasAltEncoder := s.selectVideoEncoder(codec)
		if err := ctx.Err(); err != nil {
			return nil
		}
		if s.drainVideoChanged() {
			return errVideoReconfigure
		}
		monitor, ok := s.currentMonitor()
		if !ok {
			if activated, vddErr := s.tryActivateHeadlessVDD("no_monitor"); activated {
				return errVideoReconfigure
			} else if vddErr != nil && !errors.Is(vddErr, errHeadlessVDDCooldown) && s.agent != nil && s.agent.log != nil {
				s.agent.log.Warn("headless virtual display unavailable for zero-monitor host", "err", vddErr)
			}
			return fmt.Errorf("%w: %w", errVideoCaptureTransient, errNoMonitorAvailable)
		}
		if s.hasMonitorWatchBaseline() || s.reexpandVideoOnNextMonitor.Load() {
			if s.syncMonitorsTopology(false) {
				// Re-resolve monitor and drop the self-queued videoChanged
				// token before launching capture with the refreshed settings.
				if updated, ok2 := s.currentMonitor(); ok2 {
					monitor = updated
				}
				s.drainVideoChanged()
			}
		}
		settings := s.currentVideoSettings()
		relay := s.relayTransport.Load()
		relayCapKbps := int(s.relayMaxBitrateKbps.Load())
		fileActive := s.fileTransferActive()
		width, height := videoFrameSizeForCodecWithRelayCap(settings, relay, codec, relayCapKbps)
		fps := effectiveVideoFPSWithRelayCap(codec, settings.FPS, width, height, relay, monitor.RefreshRate, relayCapKbps)
		if fileActive {
			fps = min(fps, 15)
		}
		scale := int(s.videoBitrateScale.Load())
		if scale <= 0 {
			scale = 100
		}
		chroma444 := s.effectiveSessionChroma444(settings, codec, encoder, relay, relayCapKbps)
		pacingBps := effectiveVideoBitrateForEncoderWithRelayCap(width, height, fps, encoder, chroma444, relay, fileActive, scale, settings.MaxBitrateKbps, relayCapKbps)
		packetizer := s.videoPacketizers[codec]
		if packetizer == nil {
			var err error
			packetizer, err = videostream.NewPacketizer(codec, fps)
			if err != nil {
				return err
			}
			if s.videoPacketizers != nil {
				s.videoPacketizers[codec] = packetizer
			}
		} else {
			packetizer.SetFPS(fps)
		}
		if sender := s.videoSenders[codec]; sender != nil {
			packetizer.SetPlayoutDelayExtID(session.PlayoutDelayExtensionID(sender))
		}
		s.sendVideoPolicy()

		hideCursor := s.effectiveHideRemoteCursor(settings)
		encoderSpeed := s.activeEncoderSpeedWithChroma(encoder, settings, width, height, fps, chroma444)
		activeFP := videoEncoderFingerprint{
			codec:         codec,
			encoder:       encoder,
			width:         width,
			height:        height,
			fps:           fps,
			bitrateBps:    pacingBps,
			chroma444:     chroma444,
			hideCursor:    hideCursor,
			encoderSpeed:  encoderSpeed,
			monitorID:     monitor.ID,
			monitorBounds: monitor.Bounds,
			relay:         relay,
			relayCapKbps:  relayCapKbps,
			allowNative:   !s.disableNativeCapture.Load(),
		}

		if shouldTryNativeMediaEncode(codec, activeFP.allowNative) {
			// Release any warm FFmpeg capture stream (Windows DXGIDisplayStream /
			// macOS SCStream) left in captureCache by VP9/VP8/AV1 before native
			// capture opens a new IDXGIOutputDuplication / SCStream on the same
			// display; otherwise Windows DuplicateOutput collides and blocks
			// switching back from VP9 to HEVC/H.264/AV1.
			releaseCachedVideoCaptureFn(s)
			nativeErr := s.runNativeMediaVideoRun(ctx, codec, monitor, width, height, fps, pacingBps, chroma444, hideCursor, relay, relayCapKbps, activeFP, track, packetizer)
			if !errors.Is(nativeErr, errNativePipelineFallback) {
				return nativeErr
			}
			if isNativeOnlyPatentCodec(codec) {
				// Route B: H.264/HEVC must never execute via bundled FFmpeg.
				return fmt.Errorf("%w: %s requires native hardware encoder (%v)", media.ErrNativeUnavailable, codec, nativeErr)
			}
		}

		if s.ffmpegPath == "" {
			return errors.New("ffmpeg is not configured")
		}
		if encoder == "" {
			return fmt.Errorf("%s encoder is unavailable", codec)
		}

		procCtx, cancel := context.WithCancel(ctx)
		stderr := &limitedLogBuffer{limit: 16 << 10}
		// Refresh allowNative after runNativeMediaVideoRun may have disabled
		// native capture (e.g. unsupported HDR DXGI desktop format) so FFmpeg
		// falls back immediately instead of retrying DXGI or mismatching activeFP.
		allowNative := !s.disableNativeCapture.Load()
		activeFP.allowNative = allowNative
		// Each encoder run starts a fresh RTCP settle window: loss reports and
		// PLIs that describe the previous process (or this run's first
		// keyframe) must not immediately trigger another restart.
		s.videoEncoderRunGen.Add(1)
		s.videoFrameAt.Store(0)
		s.pendingKeyframe.Store(false)
		s.stopPendingKeyframeTimer()
		s.stopKeyframeRescueTimer()
		s.resetPLIBurstState()
		var activePipeWriter atomic.Pointer[asyncRawPipeWriter]
		inFlightGate := newRawPipeInFlightGate(procCtx, rawPipeMaxInFlight(encoder, fps))
		captureCtx := withRawFrameObserver(procCtx, s.observeCapturedBGRAFrame)
		captureCtx = withRawNV12FrameObserver(captureCtx, s.observeCapturedNV12Frame)
		captureCtx = withVideoCaptureCache(captureCtx, &s.captureCache)
		captureCtx = withRawPipeInFlightGate(captureCtx, inFlightGate)
		captureCtx = withRawPipeWriterObserver(captureCtx, func(w *asyncRawPipeWriter) {
			activePipeWriter.Store(w)
		})
		proc, captureBackend, err := startVideoCaptureWithRelayCap(captureCtx, s.agent.loggerOrNil(), s.ffmpegPath, codec, encoder, encoderSpeed, monitor, width, height, fps, relay, fileActive, scale, settings.MaxBitrateKbps, relayCapKbps, chroma444, hideCursor, allowNative, stderr)
		if err != nil {
			inFlightGate.Close()
			cancel()
			return fmt.Errorf("start %s encoder: %w", codec, err)
		}
		s.setActiveCaptureBackend(captureBackend)
		stdout := proc.Stdout()
		go watchDesktopSwitch(procCtx, proc.Desktop(), s.requestUrgentVideoReconfigure)
		// Always publish the cursor shape (see the Route B comment): mobile
		// controllers depend on it to open their IME on a remote text field.
		go s.runCursorShapeSync(procCtx)
		s.agent.log.Info("video encoder started", "codec", codec, "encoder", encoder, "encoder_speed", encoderSpeed, "capture", captureBackend, "path", s.ffmpegPath, "width", width, "height", height, "fps", fps, "refresh_hz", monitor.RefreshRate, "monitor", monitor.ID, "bitrate", pacingBps, "relay", relay, "file_active", fileActive, "chroma444", chroma444, "desktop", proc.Desktop())

		var firstFrameSeen atomic.Bool
		var firstFrameTimedOut atomic.Bool
		var lastFrameAt atomic.Int64
		var runFrames atomic.Uint64
		var backpressure pacerBackpressureClock
		var midStreamStalled atomic.Bool
		runStartedAt := time.Now()
		firstFrameTimeout := videoFirstFrameTimeoutForBackend(codec, captureBackend)
		firstFrameTimer := time.AfterFunc(firstFrameTimeout, func() {
			if !firstFrameSeen.Load() {
				firstFrameTimedOut.Store(true)
				cancel()
			}
		})

		done := make(chan error, 2)
		pool := s.ensureVideoPacketPool()
		qCap := rtpSendQueueCapacity(relay, relayCapKbps)
		rtpSendQueue := make(chan pooledFrameBatch, qCap)
		recycleCh := make(chan []*videostream.PooledPacket, qCap+2)
		s.syncPeerVideoWireRateCap()
		streamPacer := newRTPStreamPacerForTransport(pacingBps, relayCapKbps, fps, relay, s.wanDirectTransport.Load())
		pacerDone := make(chan struct{})
		go func() {
			defer close(pacerDone)
			s.runPooledPacerLoop(procCtx, codec, streamPacer, pool, rtpSendQueue, recycleCh, nil, relay, relayCapKbps, fps, track, done)
		}()

		readerDone := make(chan struct{})
		go func() {
			defer close(readerDone)
			runPooledStreamToRTPPipeline(procCtx, stdout, codec, packetizer, pool, s.nextFECFrameID, rtpSendQueue, recycleCh, &backpressure, func(now time.Time) {
				// Release one raw-pipe in-flight credit immediately upon
				// encoded frame emergence so libsvtav1 stays bounded at 1-2
				// frames instead of buffering 16 frames (350-650 ms).
				inFlightGate.Release()
				// Count encoder output pre-pacer so tight-relay RTP pacing
				// backpressure never masquerades as CPU starvation and triggers
				// permanent SVT-AV1 preset downgrades (p8 -> p9).
				runFrames.Add(1)
				lastFrameAt.Store(now.UnixNano())
				if firstFrameSeen.CompareAndSwap(false, true) {
					firstFrameTimer.Stop()
				}
			}, done)
		}()

		monitorThroughput := canAutoStepDownEncoderSpeedForStream(
			settings.EncoderSpeed,
			encoder,
			encoderSpeed,
			captureBackend,
			width,
			height,
			fps,
			int(s.encoderSpeedDowngrades.Load()),
			runtime.NumCPU(),
			runtime.GOARCH,
			chroma444,
		)
		pollingGDIPipe := captureBackend == "gdi-nv12" || captureBackend == "gdi-yuv420p"
		throughputTracker := newEncoderThroughputTracker(fps)
		watchdogDone := make(chan struct{})
		go func() {
			defer close(watchdogDone)
			ticker := time.NewTicker(1 * time.Second)
			defer ticker.Stop()
			statsWindowAt := time.Now()
			lastMonitorCheckAt := statsWindowAt
			var statsWindowFrames uint64
			var statsWindowPipeDrops uint64
			var lastThroughputPipeDrops uint64
			nativeHealthyMarked := false
			encoderLabel := encoder
			if encoderSpeed != "" {
				encoderLabel = encoder + "/" + wireEncoderSpeedActive(encoderSpeed)
			}
			for {
				select {
				case <-procCtx.Done():
					return
				case now := <-ticker.C:
					if !firstFrameSeen.Load() {
						continue
					}
					if !nativeHealthyMarked && isNativeCaptureBackend(captureBackend) {
						nativeHealthyMarked = true
						s.markNativeCaptureHealthy()
					}
					if s.hasMonitorWatchBaseline() && now.Sub(lastMonitorCheckAt) >= s.monitorWatchInterval(monitor) {
						lastMonitorCheckAt = now
						if s.syncMonitorsTopology(true) {
							s.requestUrgentVideoReconfigure()
						}
					}
					if !isNativeCaptureBackend(captureBackend) && s.tryAutoRecoverNativeCapture(now) {
						s.requestUrgentVideoReconfigure()
					}
					last := lastFrameAt.Load()
					if last <= 0 {
						continue
					}
					stall := now.Sub(time.Unix(0, last))
					if stall >= videoMidStreamStallTimeout {
						if midStreamStalled.CompareAndSwap(false, true) {
							if logger := s.agent.loggerOrNil(); logger != nil {
								logger.Warn("video encoder stalled mid-stream; restarting", "codec", codec, "encoder", encoder, "capture", captureBackend, "stall", stall)
							}
							cancel()
						}
						return
					}
					curFrames := runFrames.Load()
					if dt := now.Sub(statsWindowAt); dt >= hostVideoStatsPublishInterval {
						delta := curFrames - statsWindowFrames
						statsWindowAt = now
						statsWindowFrames = curFrames
						curPipeDrops := activePipeWriter.Load().DroppedFrames()
						deltaPipeDrops := curPipeDrops - statsWindowPipeDrops
						statsWindowPipeDrops = curPipeDrops
						s.sendHostVideoStats(protocol.HostVideoStats{
							Encoder:     encoderLabel,
							Capture:     captureBackend,
							TargetFPS:   fps,
							EncodeFPS:   round1(float64(delta) / dt.Seconds()),
							PipeDropped: deltaPipeDrops,
							BitrateKbps: pacingBps / 1000,
						})
					}
					totalBlocked := backpressure.total()
					allowStepDown := monitorThroughput
					if allowStepDown && pollingGDIPipe {
						// Polling GDI BitBlt at 2K/4K is bounded by capture cadence (~25-30fps),
						// not encoder starvation; only allow throughput step-down when raw-pipe
						// drops prove the software encoder is actually falling behind GDI.
						curPipeDrops := activePipeWriter.Load().DroppedFrames()
						if curPipeDrops <= lastThroughputPipeDrops {
							allowStepDown = false
						} else {
							lastThroughputPipeDrops = curPipeDrops
						}
					}
					if allowStepDown && throughputTracker.observeWithBackpressure(now, curFrames, totalBlocked) {
						downgrades := s.encoderSpeedDowngrades.Add(1)
						maxDown := int32(maxEncoderSpeedDowngradesForEncoder(encoder))
						if downgrades > maxDown {
							s.encoderSpeedDowngrades.Store(maxDown)
						}
						nextSpeed := s.activeEncoderSpeedWithChroma(encoder, settings, width, height, fps, chroma444)
						if nextSpeed == "" || nextSpeed == encoderSpeed {
							continue
						}
						reqCodec, _ := s.requestedVideoCodec.Load().(protocol.VideoCodec)
						if shouldSwitchSVTAV1ToVP9OnStepDown(reqCodec, encoder, nextSpeed, s.snapshotVideoCodecs()) {
							if s.fallbackVideo("libsvtav1 throughput fell below preset 8 (SCM disabled)", protocol.VideoCodecAuto) {
								if logger := s.agent.loggerOrNil(); logger != nil {
									logger.Warn("switching from libsvtav1 to vp9 instead of preset 9 (SCM off)", "from_speed", encoderSpeed, "target_fps", fps)
								}
								return
							}
						}
						if logger := s.agent.loggerOrNil(); logger != nil {
							logger.Warn("auto encoder speed stepped down due to low throughput", "encoder", encoder, "from", encoderSpeed, "to", nextSpeed, "target_fps", fps)
						}
						s.requestVideoReconfigure()
						return
					}
				}
			}
		}()

		teardownRun := func() error {
			firstFrameTimer.Stop()
			inFlightGate.Close()
			cancel()
			if s.peer != nil {
				s.peer.ResetVideoWirePacer()
			}
			<-watchdogDone
			<-readerDone
			<-pacerDone
			waitErr := proc.Wait()
			if pw := activePipeWriter.Load(); pw != nil {
				dropped := pw.DroppedFrames()
				blockedNs := pw.LastBlockedNs()
				enqueued := pw.EnqueuedFrames()
				if dropped > 0 && s.agent != nil && s.agent.log != nil {
					s.agent.log.Warn("ffmpeg raw pipe writer dropped frames", "dropped_frames", dropped, "last_blocked_ns", blockedNs, "enqueued_frames", enqueued, "codec", codec, "encoder", encoder, "capture", captureBackend)
				} else if blockedNs > 0 && s.agent != nil && s.agent.log != nil {
					s.agent.log.Info("ffmpeg raw pipe writer backpressure telemetry", "last_blocked_ns", blockedNs, "enqueued_frames", enqueued, "codec", codec, "encoder", encoder, "capture", captureBackend)
				}
			}
			return waitErr
		}

		classifyExit := func(err error, wasCancelled bool) error {
			waitErr := teardownRun()
			if ctx.Err() != nil {
				return nil
			}
			if !midStreamStalled.Load() && firstFrameSeen.Load() && time.Since(runStartedAt) >= videoMidStreamHealthyReset {
				s.videoMidStreamStalls.Store(0)
			}
			if midStreamStalled.Load() {
				return s.handleMidStreamStall(codec, encoder, captureBackend, hasAltEncoder)
			}
			stderrText := stderr.String()
			if err == nil {
				err = waitErr
			}
			isTransient := errors.Is(err, errVideoCaptureTransient) || errors.Is(err, capture.ErrDXGIAccessLost) || errors.Is(waitErr, capture.ErrDXGIAccessLost) || errors.Is(waitErr, media.ErrScreenLocked) || isTransientNativePipelineError(err) || isTransientNativePipelineError(waitErr) || isTransientCaptureStderr(stderrText)
			if firstFrameTimedOut.Load() {
				captureDiag := nativeCaptureDiagnostics(proc)
				if isNativeCaptureBackend(captureBackend) {
					if activated, vddErr := s.tryActivateHeadlessVDD("first_frame_timeout"); activated {
						return errVideoReconfigure
					} else if vddErr != nil && !errors.Is(vddErr, errHeadlessVDDCooldown) {
						if logger := s.agent.loggerOrNil(); logger != nil {
							logger.Warn("headless virtual display unavailable on first-frame timeout", "codec", codec, "backend", captureBackend, "vdd_err", vddErr, "capture_diag", captureDiag)
						}
					}
				}
				sessionLocked := winlock.IsSessionLocked()
				if isTransient || sessionLocked {
					return fmt.Errorf("%w: %s encoder produced no frames within %s; %s", errVideoCaptureTransient, codec, firstFrameTimeout, stderrText)
				}
				if shouldDisableNativeCaptureOnFirstFrameTimeout(captureBackend, isTransient, sessionLocked) && !s.disableNativeCapture.Load() {
					s.markNativeCaptureDisabled(false)
					if logger := s.agent.loggerOrNil(); logger != nil {
						logger.Warn("native capture timed out before first frame; falling back to legacy capture", "codec", codec, "backend", captureBackend, "capture_diag", captureDiag)
					}
					return errVideoReconfigure
				}
				if hasAltEncoder {
					s.disableVideoEncoder(encoder)
					if logger := s.agent.loggerOrNil(); logger != nil {
						logger.Warn("encoder timed out before first frame; trying alternate encoder", "codec", codec, "encoder", encoder)
					}
					return errVideoReconfigure
				}
				return fmt.Errorf("%s encoder produced no frames within %s; %s", codec, firstFrameTimeout, stderrText)
			}
			if firstFrameSeen.Load() && (!wasCancelled || isTransient) {
				return fmt.Errorf("%w: %s capture interrupted: %w; %s", errVideoCaptureTransient, codec, err, stderrText)
			}
			if isTransient {
				return fmt.Errorf("%w: %s capture blocked: %v; %s", errVideoCaptureTransient, codec, err, stderrText)
			}
			if !firstFrameSeen.Load() {
				if isNativeCaptureBackend(captureBackend) && !s.disableNativeCapture.Load() {
					s.markNativeCaptureDisabled(isPermanentNativeCaptureError(err) || isPermanentNativeCaptureError(waitErr))
					if logger := s.agent.loggerOrNil(); logger != nil {
						logger.Warn("native capture failed before first frame; falling back to legacy capture", "codec", codec, "backend", captureBackend, "err", err)
					}
					return errVideoReconfigure
				}
				if hasAltEncoder {
					s.disableVideoEncoder(encoder)
					if logger := s.agent.loggerOrNil(); logger != nil {
						logger.Warn("encoder failed before first frame; trying alternate encoder", "codec", codec, "encoder", encoder, "err", err)
					}
					return errVideoReconfigure
				}
			}
			if err != nil {
				return fmt.Errorf("%s encoder stopped: %w; %s", codec, err, stderrText)
			}
			return fmt.Errorf("%s encoder exited without an error; %s", codec, stderrText)
		}

		for {
			select {
			case <-ctx.Done():
				_ = teardownRun()
				return nil
			case <-s.videoChanged:
				// Keep streaming while further changes (e.g. a bitrate slider being
				// dragged) arrive, then restart the encoder once. Urgent PLI
				// recoveries bypass the quiet delay immediately; non-urgent
				// reconfigures whose settled effective config matches activeFP
				// (e.g. a tiny file transfer starting and ending within 200ms)
				// skip killing and restarting capture/FFmpeg altogether.
				urgent, exitErr, exited := s.settleVideoReconfigure(ctx, done)
				if exited {
					return classifyExit(exitErr, procCtx.Err() != nil)
				}
				if !urgent && ctx.Err() == nil {
					if nextFP, ok := s.currentVideoEncoderFingerprint(); ok && nextFP == activeFP {
						continue
					}
				}
				_ = teardownRun()
				if ctx.Err() != nil {
					return nil
				}
				return errVideoReconfigure
			case err := <-done:
				return classifyExit(err, procCtx.Err() != nil)
			}
		}
	}
}

func (s *liveSession) handleMidStreamStall(codec protocol.VideoCodec, encoder, captureBackend string, hasAltEncoder bool) error {
	stalls := s.videoMidStreamStalls.Add(1)
	if stalls >= 2 {
		if isNativeCaptureBackend(captureBackend) && !s.disableNativeCapture.Load() {
			s.markNativeCaptureDisabled(false)
			if logger := s.agent.loggerOrNil(); logger != nil {
				logger.Warn("native capture stalled repeatedly mid-stream; falling back to legacy capture", "codec", codec, "encoder", encoder, "backend", captureBackend)
			}
			s.videoMidStreamStalls.Store(0)
			return errVideoReconfigure
		}
		if hasAltEncoder {
			s.disableVideoEncoder(encoder)
			if logger := s.agent.loggerOrNil(); logger != nil {
				logger.Warn("encoder stalled repeatedly mid-stream; trying alternate encoder", "codec", codec, "encoder", encoder)
			}
			s.videoMidStreamStalls.Store(0)
			return errVideoReconfigure
		}
	}
	return errVideoReconfigure
}

func isTransientCaptureStderr(stderrText string) bool {
	lower := strings.ToLower(stderrText)
	for _, needle := range []string{
		"access is denied",
		"getdibits",
		"bitblt",
		"failed to capture image",
		"can't find window",
		"could not enumerate",
		"desktop is locked",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

type limitedLogBuffer struct {
	mu    sync.Mutex
	limit int
	buf   bytes.Buffer
}

func (b *limitedLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	if b.limit > 0 {
		if len(p) > b.limit {
			p = p[:b.limit]
		}
		if b.buf.Len()+len(p) > b.limit {
			trim := b.buf.Len() + len(p) - b.limit
			data := b.buf.Bytes()
			if trim >= len(data) {
				b.buf.Reset()
			} else {
				copy(data, data[trim:])
				b.buf.Truncate(len(data) - trim)
			}
		}
	}
	_, _ = b.buf.Write(p)
	return n, nil
}

func (b *limitedLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
