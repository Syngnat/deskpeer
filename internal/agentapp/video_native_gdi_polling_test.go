package agentapp

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

// slowPollingGDICaptureStub simulates Windows 2560x1440 GDI BitBlt fallback
// (gdi-cpu) where each ReadSurface takes ~35ms (> 16.67ms 60fps interval)
// and paces itself with gdiCapturePacer, running on a 240Hz display.
type slowPollingGDICaptureStub struct {
	mu           sync.Mutex
	pacer        gdiCapturePacer
	captureDelay time.Duration
	captures     atomic.Int32
	closed       atomic.Bool
}

func (s *slowPollingGDICaptureStub) ReadSurface(ctx context.Context, _ uint32) (media.FrameSurface, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if wait := s.pacer.waitDuration(time.Now()); wait > 0 {
		if !sleepContext(ctx, wait) {
			return nil, ctx.Err()
		}
	}
	start := time.Now()
	if !sleepContext(ctx, s.captureDelay) {
		return nil, ctx.Err()
	}
	now := time.Now()
	s.pacer.markCapturedAt(start, now)
	s.captures.Add(1)
	return &media.CPUFrameSurface{
		Width:    16,
		Height:   16,
		PixelFmt: media.PixelFormatNV12,
		PTS:      time.Duration(now.UnixNano()),
	}, nil
}

func (s *slowPollingGDICaptureStub) DeviceHandle() uintptr  { return 0 }
func (s *slowPollingGDICaptureStub) Backend() string        { return "gdi" }
func (s *slowPollingGDICaptureStub) CaptureMode() string    { return "gdi-cpu" }
func (s *slowPollingGDICaptureStub) IsPollingCapture() bool { return true }
func (s *slowPollingGDICaptureStub) Desktop() string        { return "" }
func (s *slowPollingGDICaptureStub) Close() error {
	s.closed.Store(true)
	return nil
}

type countingLatencyEncoder struct {
	encodeDelay time.Duration
	mu          sync.Mutex
	seenCIDs    []uint64
	freshCount  int
	repeatCount int
	lastCID     uint64
}

func (e *countingLatencyEncoder) Encode(ctx context.Context, frame media.FrameSurface) (media.EncodedPacket, error) {
	if e.encodeDelay > 0 && !sleepContext(ctx, e.encodeDelay) {
		return media.EncodedPacket{}, ctx.Err()
	}
	var cid uint64
	if idSurf, ok := frame.(media.ContentIdentitySurface); ok {
		cid = idSurf.ContentID()
	}
	e.mu.Lock()
	e.seenCIDs = append(e.seenCIDs, cid)
	if cid != 0 && cid == e.lastCID {
		e.repeatCount++
	} else {
		e.freshCount++
		e.lastCID = cid
	}
	n := len(e.seenCIDs)
	e.mu.Unlock()
	return media.EncodedPacket{
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x26, 0x01, 0xaf, 0x08},
		IsKeyframe: n == 1,
	}, nil
}

func (e *countingLatencyEncoder) ForceIDR() error        { return nil }
func (e *countingLatencyEncoder) SetBitrate(int64) error { return nil }
func (e *countingLatencyEncoder) SetIntraRefresh(int) error {
	return nil
}
func (e *countingLatencyEncoder) Backend() string { return "nvenc-d3d11" }
func (e *countingLatencyEncoder) Close() error    { return nil }

func TestGDICapturePacerSlowFrameStartsNextImmediatelyWithoutIdlePenalty(t *testing.T) {
	p := newGDICapturePacer(60) // 16.67ms target interval
	t0 := time.Unix(1_700_000_000, 0)

	// Slow 35ms BitBlt frame on 2560x1440: capture started at t0 and finished
	// at t0+35ms (> 16.67ms interval). The next capture MUST start immediately
	// (0ms sleep) instead of adding a +16.67ms idle cooldown.
	p.markCapturedAt(t0, t0.Add(35*time.Millisecond))
	if w := p.waitDuration(t0.Add(35 * time.Millisecond)); w != 0 {
		t.Fatalf("after 35ms slow capture, waitDuration = %v, want 0 (no idle penalty)", w)
	}

	// Second consecutive slow 35ms frame must also incur 0ms sleep.
	p.markCapturedAt(t0.Add(35*time.Millisecond), t0.Add(70*time.Millisecond))
	if w := p.waitDuration(t0.Add(70 * time.Millisecond)); w != 0 {
		t.Fatalf("after 2nd 35ms slow capture, waitDuration = %v, want 0", w)
	}

	// Fast 5ms frame immediately after slow frames must resume steady 60fps
	// pacing without bursting (next slot at start+16.67ms -> wait ~11.67ms).
	p.markCapturedAt(t0.Add(70*time.Millisecond), t0.Add(75*time.Millisecond))
	if w := p.waitDuration(t0.Add(75 * time.Millisecond)); w <= 10*time.Millisecond || w > 12*time.Millisecond {
		t.Fatalf("after recovery fast 5ms capture, waitDuration = %v, want ~11.67ms", w)
	}
}

func TestPollingGDINativeLoopAvoidsDoubleSleepAndFake60FPSRepeatFlood(t *testing.T) {
	src := &slowPollingGDICaptureStub{
		pacer:        newGDICapturePacer(60),
		captureDelay: 35 * time.Millisecond,
	}
	enc := &countingLatencyEncoder{
		encodeDelay: 10 * time.Millisecond,
	}

	a := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := &liveSession{
		agent:        a,
		id:           "sess-gdi-polling-cadence",
		videoChanged: make(chan struct{}, 2),
	}
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType:  webrtc.MimeTypeH265,
		ClockRate: 90000,
	}, "video-hevc", "deskpeer")
	if err != nil {
		t.Fatalf("NewTrackLocalStaticRTP: %v", err)
	}
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecHEVC, 60)
	if err != nil {
		t.Fatalf("NewPacketizer: %v", err)
	}
	pool := s.ensureVideoPacketPool()
	rtpSendQueue := make(chan pooledFrameBatch, 64)
	recycleCh := make(chan []*videostream.PooledPacket, 64)
	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		for b := range rtpSendQueue {
			videostream.ReleaseAll(b.packets)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 420*time.Millisecond)
	defer cancel()

	var firstSeen atomic.Bool
	var lastFrameAt atomic.Int64
	firstTimer := time.NewTimer(time.Hour)
	defer firstTimer.Stop()
	stats := newHostVideoStatsTracker("nvenc-d3d11", "gdi-cpu", false, 60, 66_000_000)

	// 240Hz monitor targeting 60fps (previously triggered decimateCapture=12.5ms
	// + gdiCapturePacer=4.17ms double-sleep AND 41.5/s blocking repeat encodes).
	runErr := s.runNativeEncodeLoopWithStats(
		ctx, src, enc, protocol.VideoCodecHEVC,
		240, 60, packetizer, pool, rtpSendQueue, recycleCh,
		&firstSeen, &lastFrameAt, firstTimer, stats,
	)
	close(rtpSendQueue)
	<-drainDone
	if runErr != nil && ctx.Err() == nil {
		t.Fatalf("runNativeEncodeLoopWithStats err = %v", runErr)
	}
	_ = track

	enc.mu.Lock()
	fresh := enc.freshCount
	repeats := enc.repeatCount
	enc.mu.Unlock()
	captures := int(src.captures.Load())

	// In 420ms with 35ms capture and 0ms idle sleep, we should capture ~10-12
	// fresh frames (>= 9 even under CI scheduling jitter). With the old 54ms
	// double-sleep bug (35ms + 16.67ms), only 6-7 frames could be captured.
	if captures < 9 {
		t.Fatalf("slow polling GDI captured only %d frames in 420ms (fresh=%d, repeats=%d); expected >= 9 without double-sleep penalty", captures, fresh, repeats)
	}
	if fresh < 8 {
		t.Fatalf("slow polling GDI encoded only %d fresh frames in 420ms (captures=%d, repeats=%d); expected >= 8", fresh, captures, repeats)
	}
	// Continuous 35ms polling GDI must NOT flood 60fps fake repeat frames
	// (old code emitted ~16 repeats in 420ms while blocking fresh frames).
	if repeats > 0 {
		t.Fatalf("continuous 35ms polling GDI emitted %d fake repeat frames (fresh=%d); expected 0 repeats while fresh frames flow every 35ms", repeats, fresh)
	}
}

type blockedPollingGDICaptureStub struct {
	emittedFirst atomic.Bool
	unblock      chan struct{}
}

func (s *blockedPollingGDICaptureStub) ReadSurface(ctx context.Context, _ uint32) (media.FrameSurface, error) {
	if s.emittedFirst.CompareAndSwap(false, true) {
		return &media.CPUFrameSurface{
			Width:    16,
			Height:   16,
			PixelFmt: media.PixelFormatNV12,
			PTS:      time.Duration(time.Now().UnixNano()),
		}, nil
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.unblock:
		return nil, nil
	}
}

func (s *blockedPollingGDICaptureStub) DeviceHandle() uintptr  { return 0 }
func (s *blockedPollingGDICaptureStub) Backend() string        { return "gdi" }
func (s *blockedPollingGDICaptureStub) CaptureMode() string    { return "gdi-cpu" }
func (s *blockedPollingGDICaptureStub) IsPollingCapture() bool { return true }
func (s *blockedPollingGDICaptureStub) Desktop() string        { return "" }
func (s *blockedPollingGDICaptureStub) Close() error           { return nil }

func TestPollingGDINativeLoopEmitsSafetyKeepaliveOnlyWhenCapturePauses(t *testing.T) {
	origKeepalive := pollingNativeKeepaliveInterval
	pollingNativeKeepaliveInterval = 40 * time.Millisecond
	t.Cleanup(func() { pollingNativeKeepaliveInterval = origKeepalive })

	src := &blockedPollingGDICaptureStub{unblock: make(chan struct{})}
	defer close(src.unblock)
	enc := &countingLatencyEncoder{}

	a := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := &liveSession{
		agent:        a,
		id:           "sess-gdi-polling-keepalive",
		videoChanged: make(chan struct{}, 2),
	}
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecHEVC, 60)
	if err != nil {
		t.Fatalf("NewPacketizer: %v", err)
	}
	pool := s.ensureVideoPacketPool()
	rtpSendQueue := make(chan pooledFrameBatch, 64)
	recycleCh := make(chan []*videostream.PooledPacket, 64)
	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		for b := range rtpSendQueue {
			videostream.ReleaseAll(b.packets)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	var firstSeen atomic.Bool
	var lastFrameAt atomic.Int64
	firstTimer := time.NewTimer(time.Hour)
	defer firstTimer.Stop()

	_ = s.runNativeEncodeLoopWithStats(
		ctx, src, enc, protocol.VideoCodecHEVC,
		60, 60, packetizer, pool, rtpSendQueue, recycleCh,
		&firstSeen, &lastFrameAt, firstTimer, nil,
	)
	close(rtpSendQueue)
	<-drainDone

	enc.mu.Lock()
	fresh := enc.freshCount
	repeats := enc.repeatCount
	enc.mu.Unlock()

	if fresh != 1 {
		t.Fatalf("freshCount = %d, want 1", fresh)
	}
	// With 40ms keepalive in 150ms, expect 2-4 safety keepalive repeats (not 0 and not 60fps=9).
	if repeats < 1 || repeats > 5 {
		t.Fatalf("repeatCount = %d, want [1, 5] low-rate safety keepalives while polling capture is paused", repeats)
	}
}

type slowPollingRawWarmStreamStub struct {
	delay   time.Duration
	size    int
	reads   atomic.Int32
}

func (s *slowPollingRawWarmStreamStub) ReadFrame(out []byte, _ uint32) (bool, error) {
	time.Sleep(s.delay)
	if len(out) > 0 {
		out[0] = byte(s.reads.Add(1))
	} else {
		s.reads.Add(1)
	}
	return true, nil
}
func (s *slowPollingRawWarmStreamStub) FrameSize() int                  { return s.size }
func (s *slowPollingRawWarmStreamStub) ProtectedContentMaskedOut() bool { return false }
func (s *slowPollingRawWarmStreamStub) IsPollingCapture() bool          { return true }

type discardWriteCloser struct{}

func (discardWriteCloser) Write(p []byte) (int, error) { return len(p), nil }
func (discardWriteCloser) Close() error                { return nil }

func TestPumpPollingWarmStreamFramesAvoidsPreReadIdleSleep(t *testing.T) {
	stream := &slowPollingRawWarmStreamStub{
		delay: 35 * time.Millisecond,
		size:  64,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 380*time.Millisecond)
	defer cancel()

	writer := newAsyncRawPipeWriter(ctx, stream.FrameSize(), discardWriteCloser{})
	cadence := newAdaptivePipeCadence(60, true)
	capErr, err := pumpPollingWarmStreamFrames(ctx, stream, 8, 8, 60, nil, writer, &cadence)
	_ = writer.close()
	if capErr != nil || err != nil {
		t.Fatalf("pumpPollingWarmStreamFrames = (capErr=%v, err=%v), want (nil, nil)", capErr, err)
	}
	// In 380ms with 35ms ReadFrame and 0ms pre-read idle sleep, we should push
	// ~10 frames (>= 8 even with CI jitter). With rawFramePacer's 14.7ms
	// pre-read sleep, only ~6-7 frames could be read.
	if got := writer.EnqueuedFrames(); got < 8 {
		t.Fatalf("enqueued polling raw frames = %d in 380ms (reads=%d), want >= 8 without pre-read idle sleep", got, stream.reads.Load())
	}
}
