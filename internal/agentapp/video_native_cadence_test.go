package agentapp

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

type fakeGPUSurface struct {
	handle uintptr
	pts    time.Duration
	dirty  []media.DirtyRect
}

func (f *fakeGPUSurface) Size() (int, int)                   { return 2560, 1440 }
func (f *fakeGPUSurface) Format() media.PixelFormat          { return media.PixelFormatNV12 }
func (f *fakeGPUSurface) Timestamp() time.Duration           { return f.pts }
func (f *fakeGPUSurface) DirtyRects() []media.DirtyRect      { return f.dirty }
func (f *fakeGPUSurface) NativeHandle() uintptr              { return f.handle }
func (f *fakeGPUSurface) CPUPlanes() ([][]byte, []int, bool) { return nil, nil, false }
func (f *fakeGPUSurface) Release()                           {}

type sharedD3D11ContentionSource struct {
	deviceMu          sync.Mutex
	inReadSurface     atomic.Bool
	concurrentOverlap atomic.Int32
	delivered         atomic.Bool
	readCalls         atomic.Int32
}

func (s *sharedD3D11ContentionSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	s.readCalls.Add(1)
	s.deviceMu.Lock()
	s.inReadSurface.Store(true)
	defer func() {
		s.inReadSurface.Store(false)
		s.deviceMu.Unlock()
	}()

	if s.delivered.CompareAndSwap(false, true) {
		return &fakeGPUSurface{
			handle: 0x1001,
			pts:    time.Duration(time.Now().UnixNano()),
			dirty:  []media.DirtyRect{{X: 0, Y: 0, Width: 64, Height: 64}},
		}, nil
	}
	if timeoutMs == 0 {
		return nil, nil
	}
	timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, nil
	}
}

func (s *sharedD3D11ContentionSource) DeviceHandle() uintptr { return 0xD3D11 }
func (s *sharedD3D11ContentionSource) Backend() string       { return "dxgi" }
func (s *sharedD3D11ContentionSource) Desktop() string       { return "Default" }
func (s *sharedD3D11ContentionSource) Close() error          { return nil }

type sharedD3D11ContentionEncoder struct {
	src     *sharedD3D11ContentionSource
	encoded atomic.Int32
}

func (e *sharedD3D11ContentionEncoder) Backend() string { return "nvenc-d3d11-sim" }

func (e *sharedD3D11ContentionEncoder) Encode(ctx context.Context, frame media.FrameSurface) (media.EncodedPacket, error) {
	// Simulate NvEncMapInputResource, NvEncEncodePicture, NvEncUnmapInputResource
	// touching the same multithread-protected ID3D11Device as AcquireNextFrame.
	for step := 0; step < 3; step++ {
		if e.src.inReadSurface.Load() {
			e.src.concurrentOverlap.Add(1)
		}
		e.src.deviceMu.Lock()
		time.Sleep(300 * time.Microsecond)
		e.src.deviceMu.Unlock()
	}
	if ctx.Err() != nil {
		return media.EncodedPacket{}, nil
	}
	n := e.encoded.Add(1)
	return media.EncodedPacket{
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x26, 0x01, 0xaf, 0x08},
		PTS:        frame.Timestamp(),
		IsKeyframe: n == 1,
		Release:    func() {},
	}, nil
}

func (e *sharedD3D11ContentionEncoder) SetBitrate(int64) error    { return nil }
func (e *sharedD3D11ContentionEncoder) ForceIDR() error           { return nil }
func (e *sharedD3D11ContentionEncoder) SetIntraRefresh(int) error { return nil }
func (e *sharedD3D11ContentionEncoder) Close() error              { return nil }

// TestRunNativeEncodeLoopSharedD3D11DeviceDoesNotContendOnStaticDesktop
// reproduces the Windows RTX 3060 240Hz / 60fps static-desktop collapse
// (~11 fps while dragging jumped to 60 fps): when capture and encoder share one
// ID3D11Device (DeviceHandle() != 0), an async capture goroutine looping inside
// AcquireNextFrame(21ms) holds the D3D11 device critical section 99.9% of the
// time and stalls nvencEncoder.Encode() to ~10-15 fps.
func TestRunNativeEncodeLoopSharedD3D11DeviceDoesNotContendOnStaticDesktop(t *testing.T) {
	const runDuration = 400 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), runDuration)
	defer cancel()

	src := &sharedD3D11ContentionSource{}
	enc := &sharedD3D11ContentionEncoder{src: src}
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

	if err := s.runNativeEncodeLoop(
		ctx, src, enc, protocol.VideoCodecHEVC, 240, 60,
		packetizer, pool, sendQ, recycleCh, &firstSeen, &lastFrameAt, firstTimer,
	); err != nil {
		t.Fatalf("runNativeEncodeLoop: %v", err)
	}
	close(sendQ)
	<-drainDone

	gotFrames := int(sentCount.Load())
	gotFPS := float64(gotFrames) / runDuration.Seconds()
	overlaps := src.concurrentOverlap.Load()
	t.Logf("shared D3D11 static desktop: sent=%d frames in %v (%.1f fps), overlaps=%d, readCalls=%d",
		gotFrames, runDuration, gotFPS, overlaps, src.readCalls.Load())
	if overlaps > 0 {
		t.Errorf("shared D3D11 device contended between ReadSurface and Encode (%d concurrent overlaps); sent=%d (%.1f fps)", overlaps, gotFrames, gotFPS)
	}
	if gotFrames < 18 {
		t.Fatalf("static desktop cadence on shared D3D11 device collapsed: sent=%d frames in %v (%.1f fps), want >= 18 (>= 45 fps)", gotFrames, runDuration, gotFPS)
	}
}

type sharedD3D11Active240HzSource struct {
	deviceMu          sync.Mutex
	inReadSurface     atomic.Bool
	concurrentOverlap atomic.Int32
	readCalls         atomic.Int32
	frameSeq          atomic.Int64
}

func (s *sharedD3D11Active240HzSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	s.readCalls.Add(1)
	s.deviceMu.Lock()
	s.inReadSurface.Store(true)
	defer func() {
		s.inReadSurface.Store(false)
		s.deviceMu.Unlock()
	}()
	// Simulate 240Hz display VSync (4.17ms) wait when blocking, or immediate return on non-blocking poll.
	if timeoutMs > 0 {
		wait := min(2*time.Millisecond, time.Duration(timeoutMs)*time.Millisecond)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	seq := s.frameSeq.Add(1)
	return &fakeGPUSurface{
		handle: uintptr(0x2000 + seq),
		pts:    time.Duration(time.Now().UnixNano()),
		dirty:  []media.DirtyRect{{X: 0, Y: 0, Width: 128, Height: 128}},
	}, nil
}

func (s *sharedD3D11Active240HzSource) DeviceHandle() uintptr { return 0xD3D11 }
func (s *sharedD3D11Active240HzSource) Backend() string       { return "dxgi" }
func (s *sharedD3D11Active240HzSource) Desktop() string       { return "Default" }
func (s *sharedD3D11Active240HzSource) Close() error          { return nil }

type sharedD3D11ActiveEncoder struct {
	mu                *sync.Mutex
	inReadSurface     *atomic.Bool
	concurrentOverlap *atomic.Int32
	encoded           atomic.Int32
}

func (e *sharedD3D11ActiveEncoder) Backend() string { return "nvenc-d3d11-sim" }
func (e *sharedD3D11ActiveEncoder) Encode(ctx context.Context, frame media.FrameSurface) (media.EncodedPacket, error) {
	if e.inReadSurface.Load() {
		e.concurrentOverlap.Add(1)
	}
	e.mu.Lock()
	time.Sleep(1 * time.Millisecond)
	e.mu.Unlock()
	if ctx.Err() != nil {
		return media.EncodedPacket{}, nil
	}
	n := e.encoded.Add(1)
	return media.EncodedPacket{
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x26, 0x01, 0xaf, 0x08},
		PTS:        frame.Timestamp(),
		IsKeyframe: n == 1,
		Release:    func() {},
	}, nil
}
func (e *sharedD3D11ActiveEncoder) SetBitrate(int64) error    { return nil }
func (e *sharedD3D11ActiveEncoder) ForceIDR() error           { return nil }
func (e *sharedD3D11ActiveEncoder) SetIntraRefresh(int) error { return nil }
func (e *sharedD3D11ActiveEncoder) Close() error              { return nil }

func TestRunNativeEncodeLoopSharedD3D11Active240HzDecimatesAndHolds60FPS(t *testing.T) {
	const runDuration = 350 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), runDuration)
	defer cancel()

	src := &sharedD3D11Active240HzSource{}
	enc := &sharedD3D11ActiveEncoder{
		mu:                &src.deviceMu,
		inReadSurface:     &src.inReadSurface,
		concurrentOverlap: &src.concurrentOverlap,
	}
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

	s := &liveSession{agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	s.curtainGuard.seenNonBlack.Store(true)

	var firstSeen atomic.Bool
	var lastFrameAt atomic.Int64
	firstTimer := time.NewTimer(5 * time.Second)
	defer firstTimer.Stop()

	if err := s.runNativeEncodeLoop(
		ctx, src, enc, protocol.VideoCodecHEVC, 240, 60,
		packetizer, pool, sendQ, recycleCh, &firstSeen, &lastFrameAt, firstTimer,
	); err != nil {
		t.Fatalf("runNativeEncodeLoop: %v", err)
	}
	close(sendQ)
	<-drainDone

	gotFrames := int(sentCount.Load())
	readCalls := int(src.readCalls.Load())
	t.Logf("shared D3D11 active 240Hz: sent=%d (%.1f fps), readCalls=%d, overlaps=%d",
		gotFrames, float64(gotFrames)/runDuration.Seconds(), readCalls, src.concurrentOverlap.Load())
	if src.concurrentOverlap.Load() > 0 {
		t.Fatalf("expected 0 overlaps, got %d", src.concurrentOverlap.Load())
	}
	if gotFrames < 16 {
		t.Fatalf("active 240Hz cadence collapsed: sent=%d frames in %v, want >= 16", gotFrames, runDuration)
	}
	// At 60 fps in 350ms (~21 ticks), decimated capture should stay near ~1x-2x
	// emitted frames instead of hammering 240Hz (~84+ calls).
	if readCalls > gotFrames*2+4 {
		t.Fatalf("active 240Hz capture was not decimated: readCalls=%d for sent=%d frames", readCalls, gotFrames)
	}
}

type sharedD3D11WakeMidIdleSource struct {
	mu      sync.Mutex
	emitted int
	second  chan struct{}
}

func (s *sharedD3D11WakeMidIdleSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	s.mu.Lock()
	idx := s.emitted
	if idx == 0 {
		s.emitted = 1
		s.mu.Unlock()
		return &fakeGPUSurface{
			handle: 0x3001,
			pts:    time.Duration(time.Now().UnixNano()),
			dirty:  []media.DirtyRect{{X: 0, Y: 0, Width: 16, Height: 16}},
		}, nil
	}
	s.mu.Unlock()

	if timeoutMs == 0 {
		if idx == 1 {
			select {
			case <-s.second:
				s.mu.Lock()
				if s.emitted == 1 {
					s.emitted = 2
					s.mu.Unlock()
					return &fakeGPUSurface{
						handle: 0x3002,
						pts:    time.Duration(time.Now().UnixNano()),
						dirty:  []media.DirtyRect{{X: 16, Y: 16, Width: 24, Height: 24}, {X: 40, Y: 0, Width: 8, Height: 8}},
					}, nil
				}
				s.mu.Unlock()
			default:
			}
		}
		return nil, nil
	}

	timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer timer.Stop()
	if idx == 1 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-s.second:
			s.mu.Lock()
			if s.emitted == 1 {
				s.emitted = 2
				s.mu.Unlock()
				return &fakeGPUSurface{
					handle: 0x3002,
					pts:    time.Duration(time.Now().UnixNano()),
					dirty:  []media.DirtyRect{{X: 16, Y: 16, Width: 24, Height: 24}, {X: 40, Y: 0, Width: 8, Height: 8}},
				}, nil
			}
			s.mu.Unlock()
			return nil, nil
		case <-timer.C:
			return nil, nil
		}
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, nil
	}
}

func (s *sharedD3D11WakeMidIdleSource) DeviceHandle() uintptr { return 0xD3D11 }
func (s *sharedD3D11WakeMidIdleSource) Backend() string       { return "dxgi" }
func (s *sharedD3D11WakeMidIdleSource) Desktop() string       { return "Default" }
func (s *sharedD3D11WakeMidIdleSource) Close() error          { return nil }

func TestRunNativeEncodeLoopSharedD3D11WakesImmediatelyMidIdle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 280*time.Millisecond)
	defer cancel()

	src := &sharedD3D11WakeMidIdleSource{second: make(chan struct{})}
	time.AfterFunc(95*time.Millisecond, func() { close(src.second) })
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

	s := &liveSession{agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	s.curtainGuard.seenNonBlack.Store(true)

	var firstSeen atomic.Bool
	var lastFrameAt atomic.Int64
	firstTimer := time.NewTimer(5 * time.Second)
	defer firstTimer.Stop()

	if err := s.runNativeEncodeLoop(
		ctx, src, enc, protocol.VideoCodecHEVC, 240, 60,
		packetizer, pool, sendQ, recycleCh, &firstSeen, &lastFrameAt, firstTimer,
	); err != nil {
		t.Fatalf("runNativeEncodeLoop: %v", err)
	}
	close(sendQ)
	<-drainDone

	enc.mu.Lock()
	defer enc.mu.Unlock()
	if len(enc.seenContent) < 12 {
		t.Fatalf("expected >= 12 encoded frames in 280ms, got %d", len(enc.seenContent))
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
		t.Fatalf("serialized shared-D3D11 loop did not wake for mid-idle fresh frame (all ContentID=%d)", firstCID)
	}
	if enc.seenDirtyCnt[secondIdx] != 2 {
		t.Fatalf("second fresh frame dirty rects = %d, want 2", enc.seenDirtyCnt[secondIdx])
	}
	for i := secondIdx + 1; i < len(enc.seenDirtyCnt); i++ {
		if enc.seenDirtyCnt[i] != 0 {
			t.Fatalf("repeat %d leaked %d dirty rects", i, enc.seenDirtyCnt[i])
		}
	}
}

type sharedD3D11SwitchToCPUSource struct {
	switched  atomic.Bool
	delivered atomic.Bool
	cpuReads  atomic.Int32
}

func (s *sharedD3D11SwitchToCPUSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	if !s.switched.Load() {
		if s.delivered.CompareAndSwap(false, true) {
			return &fakeGPUSurface{handle: 0x4001, pts: time.Duration(time.Now().UnixNano())}, nil
		}
		return nil, nil
	}
	if s.cpuReads.Add(1) == 1 {
		return &media.CPUFrameSurface{
			Width:    64,
			Height:   64,
			PixelFmt: media.PixelFormatNV12,
			PTS:      time.Duration(time.Now().UnixNano()),
			Planes:   [][]byte{make([]byte, 64*64), make([]byte, 64*32)},
			Strides:  []int{64, 64},
		}, nil
	}
	wait := min(15*time.Millisecond, max(time.Millisecond, time.Duration(timeoutMs)*time.Millisecond))
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, nil
	}
}

func (s *sharedD3D11SwitchToCPUSource) SwitchToCPU() bool {
	return s.switched.CompareAndSwap(false, true)
}

func (s *sharedD3D11SwitchToCPUSource) DeviceHandle() uintptr {
	if s.switched.Load() {
		return 0
	}
	return 0xD3D11
}

func (s *sharedD3D11SwitchToCPUSource) Backend() string { return "dxgi" }
func (s *sharedD3D11SwitchToCPUSource) CaptureMode() string {
	if s.switched.Load() {
		return "dxgi-cpu"
	}
	return "dxgi-d3d11-zerocopy"
}
func (s *sharedD3D11SwitchToCPUSource) Desktop() string { return "Default" }
func (s *sharedD3D11SwitchToCPUSource) Close() error    { return nil }

type gpuRejectOnceEncoder struct {
	gpuRejects atomic.Int32
	cpuFrames  atomic.Int32
}

func (e *gpuRejectOnceEncoder) Backend() string { return "nvenc-d3d11-optimus-sim" }
func (e *gpuRejectOnceEncoder) Encode(_ context.Context, frame media.FrameSurface) (media.EncodedPacket, error) {
	if frame.NativeHandle() != 0 {
		e.gpuRejects.Add(1)
		return media.EncodedPacket{}, media.ErrNativeUnavailable
	}
	n := e.cpuFrames.Add(1)
	return media.EncodedPacket{
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x26, 0x01, 0xaf, 0x08},
		PTS:        frame.Timestamp(),
		IsKeyframe: n == 1,
		Release:    func() {},
	}, nil
}
func (e *gpuRejectOnceEncoder) SetBitrate(int64) error    { return nil }
func (e *gpuRejectOnceEncoder) ForceIDR() error           { return nil }
func (e *gpuRejectOnceEncoder) SetIntraRefresh(int) error { return nil }
func (e *gpuRejectOnceEncoder) Close() error              { return nil }

func TestRunNativeEncodeLoopSharedD3D11SwitchToCPUHandsOffToPipelined(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 260*time.Millisecond)
	defer cancel()

	src := &sharedD3D11SwitchToCPUSource{}
	enc := &gpuRejectOnceEncoder{}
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

	s := &liveSession{agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	s.curtainGuard.seenNonBlack.Store(true)

	var firstSeen atomic.Bool
	var lastFrameAt atomic.Int64
	firstTimer := time.NewTimer(5 * time.Second)
	defer firstTimer.Stop()

	if err := s.runNativeEncodeLoop(
		ctx, src, enc, protocol.VideoCodecHEVC, 240, 60,
		packetizer, pool, sendQ, recycleCh, &firstSeen, &lastFrameAt, firstTimer,
	); err != nil {
		t.Fatalf("runNativeEncodeLoop: %v", err)
	}
	close(sendQ)
	<-drainDone

	if !src.switched.Load() {
		t.Fatal("expected Frame 0 GPU error to trigger SwitchToCPU()")
	}
	if enc.gpuRejects.Load() != 1 {
		t.Fatalf("gpuRejects = %d, want 1", enc.gpuRejects.Load())
	}
	if got := int(sentCount.Load()); got < 10 {
		t.Fatalf("post-SwitchToCPU pipelined cadence collapsed: sent=%d in 260ms, want >= 10", got)
	}
}

type suppressedNilStormSource struct {
	delivered atomic.Bool
	readCalls atomic.Int32
}

func (s *suppressedNilStormSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	s.readCalls.Add(1)
	if s.delivered.CompareAndSwap(false, true) {
		return &fakeGPUSurface{handle: 0x5001, pts: time.Duration(time.Now().UnixNano())}, nil
	}
	// Simulate 4000Hz hideCursor=true pointer-only wakes returning (nil, nil) immediately.
	return nil, nil
}
func (s *suppressedNilStormSource) DeviceHandle() uintptr { return 0xD3D11 }
func (s *suppressedNilStormSource) Backend() string       { return "dxgi" }
func (s *suppressedNilStormSource) Desktop() string       { return "Default" }
func (s *suppressedNilStormSource) Close() error          { return nil }

func TestRunNativeEncodeLoopSharedD3D11SuppressedNilStormDoesNotSpin(t *testing.T) {
	const testWindow = 400 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), testWindow)
	defer cancel()

	src := &suppressedNilStormSource{}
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

	s := &liveSession{agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	s.curtainGuard.seenNonBlack.Store(true)

	var firstSeen atomic.Bool
	var lastFrameAt atomic.Int64
	firstTimer := time.NewTimer(5 * time.Second)
	defer firstTimer.Stop()

	if err := s.runNativeEncodeLoop(
		ctx, src, enc, protocol.VideoCodecHEVC, 240, 60,
		packetizer, pool, sendQ, recycleCh, &firstSeen, &lastFrameAt, firstTimer,
	); err != nil {
		t.Fatalf("runNativeEncodeLoop: %v", err)
	}
	close(sendQ)
	<-drainDone

	gotFrames := int(sentCount.Load())
	reads := int(src.readCalls.Load())
	t.Logf("suppressed nil storm: sent=%d frames, readCalls=%d", gotFrames, reads)
	// Cadence is covered by pacer unit tests; keep only a generous progress
	// floor so a loaded macOS CI runner (6 frames / 240ms observed) cannot
	// fail the anti-spin assertion below.
	if gotFrames < 4 {
		t.Fatalf("sent=%d frames in %s, want >= 4", gotFrames, testWindow)
	}
	// Each tick must perform at most serializedMaxEarlyNilRetries + 1 polls (3).
	if reads > gotFrames*(serializedMaxEarlyNilRetries+2)+4 {
		t.Fatalf("suppressed nil storm spun CPU: readCalls=%d for sent=%d frames", reads, gotFrames)
	}
}
