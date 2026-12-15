package main

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

type staticSingleFrameSource struct {
	delivered atomic.Bool
	pts       time.Duration
	dirty     []media.DirtyRect
}

func (s *staticSingleFrameSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	if s.delivered.CompareAndSwap(false, true) {
		return &media.CPUFrameSurface{
			Width:    64,
			Height:   64,
			PixelFmt: media.PixelFormatNV12,
			PTS:      s.pts,
			Rects:    append([]media.DirtyRect(nil), s.dirty...),
			Planes:   [][]byte{make([]byte, 64*64), make([]byte, 64*32)},
			Strides:  []int{64, 64},
		}, nil
	}
	wait := time.Duration(timeoutMs) * time.Millisecond
	if wait <= 0 || wait > 20*time.Millisecond {
		wait = 10 * time.Millisecond
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, nil
	}
}

func (s *staticSingleFrameSource) DeviceHandle() uintptr { return 0 }
func (s *staticSingleFrameSource) Backend() string       { return "dxgi" }
func (s *staticSingleFrameSource) Desktop() string       { return "Default" }
func (s *staticSingleFrameSource) Close() error          { return nil }

type strictTimestampProbeEncoder struct {
	mu           sync.Mutex
	hasPrev      bool
	prevPTS      time.Duration
	seenPTS      []time.Duration
	seenDirtyCnt []int
	seenContent  []uint64
	droppedDup   int
}

func (e *strictTimestampProbeEncoder) Backend() string { return "mft-d3d11-sim" }

func (e *strictTimestampProbeEncoder) Encode(_ context.Context, frame media.FrameSurface) (media.EncodedPacket, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	pts := frame.Timestamp()
	e.seenPTS = append(e.seenPTS, pts)
	e.seenDirtyCnt = append(e.seenDirtyCnt, len(frame.DirtyRects()))
	var cid uint64
	if idSurf, ok := frame.(media.ContentIdentitySurface); ok {
		cid = idSurf.ContentID()
	}
	e.seenContent = append(e.seenContent, cid)

	// Simulate Windows hardware MFT encoders (Intel QSV / AMD AMF / MF HEVC)
	// that drop samples when SetSampleTime is non-increasing.
	if e.hasPrev && pts <= e.prevPTS {
		e.droppedDup++
		return media.EncodedPacket{PTS: pts, Release: func() {}}, nil
	}
	e.hasPrev = true
	e.prevPTS = pts
	// Minimal Annex-B HEVC IDR/slice payload so PacketizeAtInto emits an RTP packet.
	return media.EncodedPacket{
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x26, 0x01, 0xaf, 0x08},
		PTS:        pts,
		IsKeyframe: len(e.seenPTS) == 1,
		Release:    func() {},
	}, nil
}

func (e *strictTimestampProbeEncoder) SetBitrate(int64) error    { return nil }
func (e *strictTimestampProbeEncoder) ForceIDR() error           { return nil }
func (e *strictTimestampProbeEncoder) SetIntraRefresh(int) error { return nil }
func (e *strictTimestampProbeEncoder) Close() error              { return nil }

func TestRunNativeEncodeLoopMonotonicPTSAndClearDirtyRectsOnRepeats(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 220*time.Millisecond)
	defer cancel()

	epochPTS := time.Duration(time.Now().UnixNano())
	src := &staticSingleFrameSource{
		pts:   epochPTS,
		dirty: []media.DirtyRect{{X: 10, Y: 20, Width: 30, Height: 40}},
	}
	enc := &strictTimestampProbeEncoder{}
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecHEVC, 60)
	if err != nil {
		t.Fatalf("NewPacketizer: %v", err)
	}
	pool := videostream.NewPacketPool(64)
	sendQ := make(chan pooledFrameBatch, 64)
	recycleCh := make(chan []*videostream.PooledPacket, 64)

	var sentCount atomic.Int32
	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		for batch := range sendQ {
			sentCount.Add(1)
			pool.ReleaseAll(batch.packets)
		}
	}()

	s := &liveSession{
		agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
	}
	s.curtainGuard.seenNonBlack.Store(true)

	var firstSeen atomic.Bool
	var lastFrameAt atomic.Int64
	firstTimer := time.NewTimer(5 * time.Second)
	defer firstTimer.Stop()

	runErr := s.runNativeEncodeLoop(
		ctx,
		src,
		enc,
		protocol.VideoCodecHEVC,
		60,
		60,
		packetizer,
		pool,
		sendQ,
		recycleCh,
		&firstSeen,
		&lastFrameAt,
		firstTimer,
	)
	close(sendQ)
	<-drainDone

	if runErr != nil {
		t.Fatalf("runNativeEncodeLoop returned error: %v", runErr)
	}

	enc.mu.Lock()
	defer enc.mu.Unlock()
	if len(enc.seenPTS) < 8 {
		t.Fatalf("expected >= 8 paced frames in 220ms at 60fps, got %d", len(enc.seenPTS))
	}
	if enc.droppedDup > 0 {
		t.Fatalf("repeat frames carried non-increasing timestamps (droppedDup=%d of %d, sent=%d)", enc.droppedDup, len(enc.seenPTS), sentCount.Load())
	}
	if gotSent := int(sentCount.Load()); gotSent < 8 {
		t.Fatalf("sent RTP frames = %d, want >= 8 (static desktop repeat cadence collapsed)", gotSent)
	}
	// Frame 0 starts near 0 (not 57-year Unix epoch) and retains its original dirty rect.
	if enc.seenPTS[0] < 0 || enc.seenPTS[0] > time.Second {
		t.Fatalf("initial emitted PTS = %v, want 0-based (< 1s)", enc.seenPTS[0])
	}
	if enc.seenDirtyCnt[0] != 1 {
		t.Fatalf("frame 0 dirty rect count = %d, want 1", enc.seenDirtyCnt[0])
	}
	if enc.seenContent[0] == 0 {
		t.Fatalf("frame 0 ContentID = 0, want non-zero capture content token")
	}
	for i := 1; i < len(enc.seenPTS); i++ {
		if enc.seenPTS[i] <= enc.seenPTS[i-1] {
			t.Fatalf("frame %d PTS %v <= previous %v", i, enc.seenPTS[i], enc.seenPTS[i-1])
		}
		if enc.seenDirtyCnt[i] != 0 {
			t.Fatalf("repeat frame %d leaked stale dirty rects (%d), want 0", i, enc.seenDirtyCnt[i])
		}
		if enc.seenContent[i] != enc.seenContent[0] {
			t.Fatalf("repeat frame %d ContentID = %d, want %d (same unchanged source frame)", i, enc.seenContent[i], enc.seenContent[0])
		}
	}
}

type twoFrameSource struct {
	mu      sync.Mutex
	emitted int
	second  chan struct{}
}

func (s *twoFrameSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	s.mu.Lock()
	idx := s.emitted
	if idx == 0 {
		s.emitted = 1
		s.mu.Unlock()
		return &media.CPUFrameSurface{
			Width:    64,
			Height:   64,
			PixelFmt: media.PixelFormatNV12,
			PTS:      time.Duration(time.Now().UnixNano()),
			Rects:    []media.DirtyRect{{X: 0, Y: 0, Width: 16, Height: 16}},
			Planes:   [][]byte{make([]byte, 64*64), make([]byte, 64*32)},
			Strides:  []int{64, 64},
		}, nil
	}
	s.mu.Unlock()

	if idx == 1 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-s.second:
			s.mu.Lock()
			s.emitted = 2
			s.mu.Unlock()
			return &media.CPUFrameSurface{
				Width:    64,
				Height:   64,
				PixelFmt: media.PixelFormatNV12,
				PTS:      time.Duration(time.Now().UnixNano()),
				Rects:    []media.DirtyRect{{X: 16, Y: 16, Width: 24, Height: 24}, {X: 40, Y: 0, Width: 8, Height: 8}},
				Planes:   [][]byte{make([]byte, 64*64), make([]byte, 64*32)},
				Strides:  []int{64, 64},
			}, nil
		}
	}

	wait := time.Duration(timeoutMs) * time.Millisecond
	if wait <= 0 || wait > 20*time.Millisecond {
		wait = 10 * time.Millisecond
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, nil
	}
}

func (s *twoFrameSource) DeviceHandle() uintptr { return 0 }
func (s *twoFrameSource) Backend() string       { return "dxgi" }
func (s *twoFrameSource) Desktop() string       { return "Default" }
func (s *twoFrameSource) Close() error          { return nil }

func TestRunNativeEncodeLoopAdvancesContentIDAndDirtyRectsOnNewSurface(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 260*time.Millisecond)
	defer cancel()

	src := &twoFrameSource{second: make(chan struct{})}
	time.AfterFunc(90*time.Millisecond, func() { close(src.second) })

	enc := &strictTimestampProbeEncoder{}
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecHEVC, 60)
	if err != nil {
		t.Fatalf("NewPacketizer: %v", err)
	}
	pool := videostream.NewPacketPool(64)
	sendQ := make(chan pooledFrameBatch, 64)
	recycleCh := make(chan []*videostream.PooledPacket, 64)

	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		for batch := range sendQ {
			pool.ReleaseAll(batch.packets)
		}
	}()

	s := &liveSession{
		agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
	}
	s.curtainGuard.seenNonBlack.Store(true)

	var firstSeen atomic.Bool
	var lastFrameAt atomic.Int64
	firstTimer := time.NewTimer(5 * time.Second)
	defer firstTimer.Stop()

	if err := s.runNativeEncodeLoop(
		ctx, src, enc, protocol.VideoCodecHEVC, 60, 60,
		packetizer, pool, sendQ, recycleCh, &firstSeen, &lastFrameAt, firstTimer,
	); err != nil {
		t.Fatalf("runNativeEncodeLoop: %v", err)
	}
	close(sendQ)
	<-drainDone

	enc.mu.Lock()
	defer enc.mu.Unlock()
	if len(enc.seenContent) < 10 {
		t.Fatalf("expected >= 10 encoded frames, got %d", len(enc.seenContent))
	}
	firstCID := enc.seenContent[0]
	secondIdx := -1
	for i := 1; i < len(enc.seenContent); i++ {
		if enc.seenContent[i] != firstCID {
			secondIdx = i
			break
		}
	}
	if secondIdx < 0 {
		t.Fatalf("never observed incremented ContentID after second fresh frame (all %d)", firstCID)
	}
	if enc.seenContent[secondIdx] <= firstCID {
		t.Fatalf("second frame ContentID %d <= first %d", enc.seenContent[secondIdx], firstCID)
	}
	if enc.seenDirtyCnt[secondIdx] != 2 {
		t.Fatalf("second fresh frame dirty rect count = %d, want 2", enc.seenDirtyCnt[secondIdx])
	}
	if secondIdx+1 >= len(enc.seenDirtyCnt) {
		t.Fatalf("expected at least one repeat after second fresh frame")
	}
	for i := secondIdx + 1; i < len(enc.seenDirtyCnt); i++ {
		if enc.seenContent[i] != enc.seenContent[secondIdx] {
			t.Fatalf("repeat %d ContentID = %d, want %d", i, enc.seenContent[i], enc.seenContent[secondIdx])
		}
		if enc.seenDirtyCnt[i] != 0 {
			t.Fatalf("repeat %d after second fresh frame leaked %d dirty rects", i, enc.seenDirtyCnt[i])
		}
	}
}
