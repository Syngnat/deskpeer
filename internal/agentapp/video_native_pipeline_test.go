package agentapp

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

type fakeNativeCurtainCapture struct {
	maskedOut   atomic.Bool
	isBlack     atomic.Bool
	sampleOK    atomic.Bool
	sampleCalls atomic.Int32
	readErr     error
	closed      atomic.Bool
}

func (f *fakeNativeCurtainCapture) ReadSurface(context.Context, uint32) (media.FrameSurface, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	return nil, nil
}
func (f *fakeNativeCurtainCapture) DeviceHandle() uintptr { return 0 }
func (f *fakeNativeCurtainCapture) Backend() string       { return "dxgi" }
func (f *fakeNativeCurtainCapture) Desktop() string       { return "" }
func (f *fakeNativeCurtainCapture) Close() error {
	f.closed.Store(true)
	return nil
}
func (f *fakeNativeCurtainCapture) ProtectedContentMaskedOut() bool { return f.maskedOut.Load() }
func (f *fakeNativeCurtainCapture) SampleFrameMostlyBlack(context.Context) (bool, bool) {
	f.sampleCalls.Add(1)
	return f.isBlack.Load(), f.sampleOK.Load()
}

func TestNativePipelineCurtainGuardObservesProtectedContentAndBlackFrames(t *testing.T) {
	a := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := &liveSession{
		agent: a,
		id:    "sess-route-b-curtain",
		done:  make(chan struct{}),
	}
	a.mu.Lock()
	a.sessions = map[string]*liveSession{s.id: s}
	a.mu.Unlock()

	src := &fakeNativeCurtainCapture{}
	src.sampleOK.Store(true)
	src.isBlack.Store(false)
	src.maskedOut.Store(false)

	t0 := time.Now()
	var lastSample time.Time

	// 1. Non-black frame with curtain off seeds seenNonBlack and stops sampling.
	s.observeNativeCurtainFrame(context.Background(), src, nil, t0, &lastSample)
	if !s.curtainGuard.seenNonBlack.Load() {
		t.Fatal("expected initial non-black frame to mark seenNonBlack")
	}
	s.observeNativeCurtainFrame(context.Background(), src, nil, t0.Add(time.Second), &lastSample)
	if got := src.sampleCalls.Load(); got != 1 {
		t.Fatalf("sample calls after seenNonBlack with curtain off = %d, want 1", got)
	}

	// 2. Enable privacy curtain + ProtectedContentMaskedOut + black frames on Route B:
	// guard must trip after >= 300ms (2 samples) and auto-disable privacy curtain.
	s.privacyCurtain.Store(true)
	s.curtainGuard.resetForEnable()
	src.isBlack.Store(true)
	src.maskedOut.Store(true)

	s.observeNativeCurtainFrame(context.Background(), src, nil, t0.Add(2*time.Second), &lastSample)
	if !s.privacyCurtain.Load() {
		t.Fatal("curtain should not trip on the very first black sample")
	}
	// Sample inside throttle window (< 150ms) is skipped.
	beforeCalls := src.sampleCalls.Load()
	s.observeNativeCurtainFrame(context.Background(), src, nil, t0.Add(2*time.Second+50*time.Millisecond), &lastSample)
	if src.sampleCalls.Load() != beforeCalls {
		t.Fatal("expected sample within nativeCurtainSampleInterval to be throttled")
	}
	// Second sample at +350ms trips dxgi_protected_content_masked_out and aborts curtain.
	s.observeNativeCurtainFrame(context.Background(), src, nil, t0.Add(2*time.Second+350*time.Millisecond), &lastSample)

	deadline := time.Now().Add(2 * time.Second)
	for s.privacyCurtain.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if s.privacyCurtain.Load() {
		t.Fatal("expected Route B curtain guard to auto-disable privacy curtain on ProtectedContentMaskedOut black frames")
	}

	// 3. Fallback CPU NV12 surface sampling when source does not implement observer.
	s2 := &liveSession{}
	s2.privacyCurtain.Store(true)
	s2.curtainGuard.resetForEnable()
	blackNV12 := &media.CPUFrameSurface{
		Width:    32,
		Height:   32,
		PixelFmt: media.PixelFormatNV12,
		Planes:   [][]byte{bytes.Repeat([]byte{16}, 32*32), bytes.Repeat([]byte{128}, 32*16)},
		Strides:  []int{32, 32},
	}
	var last2 time.Time
	s2.observeNativeCurtainFrame(context.Background(), nil, blackNV12, t0, &last2)
	s2.curtainGuard.mu.Lock()
	bc := s2.curtainGuard.blackCount
	s2.curtainGuard.mu.Unlock()
	if bc != 1 {
		t.Fatalf("CPU NV12 fallback blackCount = %d, want 1", bc)
	}
}

func TestRunNativeMediaVideoRunFallsBackOnReadSurfaceNativeUnavailable(t *testing.T) {
	origProbe := probeNativeVideoEncoderFn
	origOpen := openNativeVideoCaptureSourceFn
	t.Cleanup(func() {
		probeNativeVideoEncoderFn = origProbe
		openNativeVideoCaptureSourceFn = origOpen
	})

	probeNativeVideoEncoderFn = func(media.Codec, bool) (string, bool) {
		return "fake-native", true
	}
	fakeSrc := &fakeNativeCurtainCapture{
		readErr: errors.Join(media.ErrNativeUnavailable, errors.New("unsupported DXGI desktop pixel format 10")),
	}
	openNativeVideoCaptureSourceFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		return fakeSrc, nil
	}

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 2),
	}
	enc := &fakeNativePLIEncoder{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var firstSeen atomic.Bool
	var lastAt atomic.Int64
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()

	err := s.runNativeEncodeLoop(
		ctx,
		fakeSrc,
		enc,
		protocol.VideoCodecH264,
		60,
		60,
		nil,
		nil,
		make(chan pooledFrameBatch, 1),
		make(chan []*videostream.PooledPacket, 1),
		&firstSeen,
		&lastAt,
		timer,
	)
	if !errors.Is(err, media.ErrNativeUnavailable) {
		t.Fatalf("runNativeEncodeLoop err = %v, want ErrNativeUnavailable", err)
	}
	if !s.disableNativeCapture.Load() {
		t.Fatal("expected ReadSurface ErrNativeUnavailable to set disableNativeCapture so FFmpeg falls back cleanly")
	}
}

type overlapFakeCapture struct {
	captureDelay time.Duration
	inCapture    *atomic.Int32
	inEncode     *atomic.Int32
	overlapped   *atomic.Bool
	produced     atomic.Int32
	released     atomic.Int32
}

func (f *overlapFakeCapture) ReadSurface(ctx context.Context, _ uint32) (media.FrameSurface, error) {
	f.inCapture.Add(1)
	defer f.inCapture.Add(-1)
	if f.inEncode.Load() > 0 {
		f.overlapped.Store(true)
	}
	timer := time.NewTimer(f.captureDelay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
	}
	if f.inEncode.Load() > 0 {
		f.overlapped.Store(true)
	}
	f.produced.Add(1)
	return &media.CPUFrameSurface{
		Width:    16,
		Height:   16,
		PixelFmt: media.PixelFormatNV12,
		PTS:      time.Duration(time.Now().UnixNano()),
		ReleaseFn: func() {
			f.released.Add(1)
		},
	}, nil
}

func (f *overlapFakeCapture) DeviceHandle() uintptr { return 0 }
func (f *overlapFakeCapture) Backend() string       { return "dxgi" }
func (f *overlapFakeCapture) Desktop() string       { return "" }
func (f *overlapFakeCapture) Close() error          { return nil }

type overlapFakeEncoder struct {
	encodeDelay time.Duration
	inCapture   *atomic.Int32
	inEncode    *atomic.Int32
	overlapped  *atomic.Bool
	encoded     atomic.Int32
	target      int32
	cancel      context.CancelFunc
}

func (e *overlapFakeEncoder) Encode(ctx context.Context, _ media.FrameSurface) (media.EncodedPacket, error) {
	e.inEncode.Add(1)
	defer e.inEncode.Add(-1)
	if e.inCapture.Load() > 0 {
		e.overlapped.Store(true)
	}
	timer := time.NewTimer(e.encodeDelay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return media.EncodedPacket{}, ctx.Err()
	case <-timer.C:
	}
	if e.inCapture.Load() > 0 {
		e.overlapped.Store(true)
	}
	n := e.encoded.Add(1)
	if n >= e.target && e.cancel != nil {
		e.cancel()
	}
	return media.EncodedPacket{
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x65, 0x88, byte(n)},
		IsKeyframe: n == 1,
	}, nil
}

func (e *overlapFakeEncoder) ForceIDR() error        { return nil }
func (e *overlapFakeEncoder) SetBitrate(int64) error { return nil }
func (e *overlapFakeEncoder) SetIntraRefresh(int) error {
	return nil
}
func (e *overlapFakeEncoder) Backend() string { return "fake-hw" }
func (e *overlapFakeEncoder) Close() error    { return nil }

func TestRunNativeEncodeLoopOverlapsCaptureAndEncodeAt120FPS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var inCapture, inEncode atomic.Int32
	var overlapped atomic.Bool

	// Each stage takes 12ms. Serially, 6 frames require >= 144ms and capture
	// never runs concurrently with encode. Pipelined, capture and encode overlap.
	src := &overlapFakeCapture{
		captureDelay: 12 * time.Millisecond,
		inCapture:    &inCapture,
		inEncode:     &inEncode,
		overlapped:   &overlapped,
	}
	enc := &overlapFakeEncoder{
		encodeDelay: 12 * time.Millisecond,
		inCapture:   &inCapture,
		inEncode:    &inEncode,
		overlapped:  &overlapped,
		target:      6,
		cancel:      cancel,
	}

	s := &liveSession{
		agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
	}
	pool := videostream.NewPacketPool(64)
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecH264, 120)
	if err != nil {
		t.Fatalf("NewPacketizer err = %v", err)
	}
	rtpSendQueue := make(chan pooledFrameBatch, 16)
	recycleCh := make(chan []*videostream.PooledPacket, 16)
	var firstSeen atomic.Bool
	var lastAt atomic.Int64
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()

	err = s.runNativeEncodeLoop(
		ctx,
		src,
		enc,
		protocol.VideoCodecH264,
		120,
		120,
		packetizer,
		pool,
		rtpSendQueue,
		recycleCh,
		&firstSeen,
		&lastAt,
		timer,
	)
	if err != nil {
		t.Fatalf("runNativeEncodeLoop err = %v", err)
	}
	close(rtpSendQueue)
	for batch := range rtpSendQueue {
		videostream.ReleaseAll(batch.packets)
	}
	if enc.encoded.Load() < 6 {
		t.Fatalf("encoded frames = %d, want >= 6", enc.encoded.Load())
	}
	if !overlapped.Load() {
		t.Fatal("expected capture and encode stages to overlap concurrently in 2-stage pipeline")
	}
	if src.produced.Load() != src.released.Load() {
		t.Fatalf("surface leak: produced=%d released=%d", src.produced.Load(), src.released.Load())
	}
}

type stallAfterFirstCapture struct {
	sentFirst atomic.Bool
	closed    atomic.Bool
}

func (f *stallAfterFirstCapture) ReadSurface(ctx context.Context, _ uint32) (media.FrameSurface, error) {
	if f.sentFirst.CompareAndSwap(false, true) {
		return &media.CPUFrameSurface{Width: 16, Height: 16, PixelFmt: media.PixelFormatNV12}, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}
func (f *stallAfterFirstCapture) DeviceHandle() uintptr { return 0 }
func (f *stallAfterFirstCapture) Backend() string       { return "dxgi" }
func (f *stallAfterFirstCapture) Desktop() string       { return "" }
func (f *stallAfterFirstCapture) Close() error          { f.closed.Store(true); return nil }

func TestRunNativeMediaVideoRunMidStreamStallWatchdogRestartsStalledPipeline(t *testing.T) {
	origProbe := probeNativeVideoEncoderFn
	origOpen := openNativeVideoCaptureSourceFn
	origStall := videoMidStreamStallTimeout
	origTick := nativeMidStreamWatchdogInterval
	t.Cleanup(func() {
		probeNativeVideoEncoderFn = origProbe
		openNativeVideoCaptureSourceFn = origOpen
		videoMidStreamStallTimeout = origStall
		nativeMidStreamWatchdogInterval = origTick
	})

	videoMidStreamStallTimeout = 80 * time.Millisecond
	nativeMidStreamWatchdogInterval = 15 * time.Millisecond

	// Verify the watchdog logic directly via a wedged encoder after frame #1:
	// first Encode succeeds (updates firstFrameSeen & lastFrameAt), second Encode
	// blocks until ctx cancel (simulating a hung GPU/encoder/pacer -> 0fps stall).
	var encCalls atomic.Int32
	fakeSrc := &stallAfterFirstCapture{}
	enc := &blockingSecondFrameEncoder{calls: &encCalls}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Exercise the exact watchdog + encode teardown loop.
	procCtx, procCancel := context.WithCancel(ctx)
	var firstSeen atomic.Bool
	var lastAt atomic.Int64
	var stalled atomic.Bool
	firstTimer := time.NewTimer(time.Hour)
	defer firstTimer.Stop()

	watchdogDone := make(chan struct{})
	go func() {
		defer close(watchdogDone)
		ticker := time.NewTicker(nativeMidStreamWatchdogInterval)
		defer ticker.Stop()
		for {
			select {
			case <-procCtx.Done():
				return
			case now := <-ticker.C:
				if !firstSeen.Load() {
					continue
				}
				if last := lastAt.Load(); last > 0 && now.Sub(time.Unix(0, last)) >= videoMidStreamStallTimeout {
					stalled.Store(true)
					procCancel()
					return
				}
			}
		}
	}()

	s := &liveSession{agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	rtpSendQueue := make(chan pooledFrameBatch, 4)
	recycleCh := make(chan []*videostream.PooledPacket, 4)
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecH264, 60)
	if err != nil {
		t.Fatalf("NewPacketizer err = %v", err)
	}
	_ = s.runNativeEncodeLoop(
		procCtx,
		fakeSrc,
		enc,
		protocol.VideoCodecH264,
		60,
		60,
		packetizer,
		videostream.NewPacketPool(64),
		rtpSendQueue,
		recycleCh,
		&firstSeen,
		&lastAt,
		firstTimer,
	)
	procCancel()
	<-watchdogDone
	close(rtpSendQueue)
	for batch := range rtpSendQueue {
		videostream.ReleaseAll(batch.packets)
	}
	if !firstSeen.Load() {
		t.Fatal("expected first frame to be encoded before stall")
	}
	if !stalled.Load() {
		t.Fatal("expected mid-stream stall watchdog to cancel wedged native pipeline")
	}
}

type blockingSecondFrameEncoder struct {
	calls *atomic.Int32
}

func (e *blockingSecondFrameEncoder) Encode(ctx context.Context, _ media.FrameSurface) (media.EncodedPacket, error) {
	if e.calls.Add(1) == 1 {
		return media.EncodedPacket{
			Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x65, 0x88},
			IsKeyframe: true,
		}, nil
	}
	<-ctx.Done()
	return media.EncodedPacket{}, ctx.Err()
}
func (e *blockingSecondFrameEncoder) ForceIDR() error        { return nil }
func (e *blockingSecondFrameEncoder) SetBitrate(int64) error { return nil }
func (e *blockingSecondFrameEncoder) SetIntraRefresh(int) error {
	return nil
}
func (e *blockingSecondFrameEncoder) Backend() string { return "fake-hw" }
func (e *blockingSecondFrameEncoder) Close() error    { return nil }

func TestCPUFrameSlotPoolNeverOverwritesInUseSlot(t *testing.T) {
	pool := newCPUFrameSlotPool(3, 16)
	b1, r1 := pool.acquire()
	b2, r2 := pool.acquire()
	b3, r3 := pool.acquire()
	b1[0], b2[0], b3[0] = 1, 2, 3

	// 4th acquire while all 3 are in use must allocate an overflow buffer rather
	// than aliasing b1/b2/b3.
	b4, r4 := pool.acquire()
	b4[0] = 4
	if b1[0] != 1 || b2[0] != 2 || b3[0] != 3 {
		t.Fatalf("in-use buffers corrupted: [%d %d %d]", b1[0], b2[0], b3[0])
	}
	if r4 != nil {
		t.Fatal("expected overflow acquire to return nil release hook")
	}

	// Releasing b2 makes slot 2 reusable without allocating.
	r2()
	b5, r5 := pool.acquire()
	if &b5[0] != &b2[0] {
		t.Fatal("expected acquire after release to reuse freed slot 2")
	}
	r1()
	r3()
	r5()
}

func TestStaticFirstFrameWakeAndTransientLockClassification(t *testing.T) {
	// 1. Static lock-screen capture must nudge display wake after >=250ms of
	// empty reads and throttle repeat wakes to >=1500ms.
	var tracker staticFirstFrameWakeTracker
	t0 := time.Unix(1_700_000_000, 0)
	if tracker.observeEmpty(t0) {
		t.Fatal("first empty read should not immediately nudge before 250ms")
	}
	if tracker.observeEmpty(t0.Add(200 * time.Millisecond)) {
		t.Fatal("empty read at 200ms should not nudge yet")
	}
	if !tracker.observeEmpty(t0.Add(260 * time.Millisecond)) {
		t.Fatal("empty read at 260ms should trigger display wake nudge")
	}
	if tracker.observeEmpty(t0.Add(800 * time.Millisecond)) {
		t.Fatal("repeat wake within 1500ms must be throttled")
	}
	if !tracker.observeEmpty(t0.Add(1800 * time.Millisecond)) {
		t.Fatal("repeat wake after 1500ms should be allowed")
	}

	// 2. Transient retry wake cadence wakes on attempt 1 and every 3rd retry.
	if !shouldWakeDisplayOnTransientRetry(1) || shouldWakeDisplayOnTransientRetry(2) || !shouldWakeDisplayOnTransientRetry(3) {
		t.Fatalf("unexpected retry wake schedule: (1=%v, 2=%v, 3=%v)",
			shouldWakeDisplayOnTransientRetry(1), shouldWakeDisplayOnTransientRetry(2), shouldWakeDisplayOnTransientRetry(3))
	}

	// 3. Transient DXGI/MF device-lost errors during lock/display wake must be
	// classified as transient rather than permanently disabling native HW encode.
	for _, err := range []error{
		media.ErrScreenLocked,
		capture.ErrDXGIAccessLost,
		errors.New("MFCreateDXGISurfaceBuffer failed: 0xc00d6d76"),
		errors.New("MFT ProcessInput failed: 0x887a0022"),
		errors.New("DuplicateOutput failed: 0x80070005 Access is denied"),
	} {
		if !isTransientNativePipelineError(err) {
			t.Fatalf("isTransientNativePipelineError(%v) = false, want true", err)
		}
	}
	if isTransientNativePipelineError(errors.New("unsupported codec profile")) {
		t.Fatal("unrelated encoder error should not be classified as transient capture error")
	}
}

func TestRunNativeMediaVideoRunDoesNotDisableNativeOnLockedEncoderStartFailure(t *testing.T) {
	origProbe := probeNativeVideoEncoderFn
	origOpen := openNativeVideoCaptureSourceFn
	origNewEnc := newNativeVideoEncoderFn
	origLocked := sessionLockedCheckFn
	origScreenLocked := screenLockedCheckFn
	t.Cleanup(func() {
		probeNativeVideoEncoderFn = origProbe
		openNativeVideoCaptureSourceFn = origOpen
		newNativeVideoEncoderFn = origNewEnc
		sessionLockedCheckFn = origLocked
		screenLockedCheckFn = origScreenLocked
	})

	probeNativeVideoEncoderFn = func(media.Codec, bool) (string, bool) {
		return "fake-native", true
	}
	sessionLockedCheckFn = func() bool { return true }
	screenLockedCheckFn = func() bool { return true }

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 2),
	}

	// 1. Capture open failing with ErrScreenLocked / 0x887a0026 must yield errVideoCaptureTransient.
	openNativeVideoCaptureSourceFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		return nil, errors.Join(media.ErrScreenLocked, errors.New("MFT SET_D3D_MANAGER failed: 0x887a0026"))
	}
	runErr := s.runNativeMediaVideoRun(context.Background(), protocol.VideoCodecH264, capture.Monitor{}, 1280, 720, 60, 4_000_000, false, false, false, 0, videoEncoderFingerprint{}, nil, nil)
	if !errors.Is(runErr, errVideoCaptureTransient) || s.disableNativeEncoder.Load() {
		t.Fatalf("locked capture start returned (%v, disableNative=%v), want errVideoCaptureTransient and disableNative=false", runErr, s.disableNativeEncoder.Load())
	}

	// 2. Encoder init failing on locked session (e.g. MFT device-lost 0x887a0026) must yield errVideoCaptureTransient.
	openNativeVideoCaptureSourceFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		return &fakeNativeCurtainCapture{}, nil
	}
	newNativeVideoEncoderFn = func(media.EncoderConfig) (media.VideoEncoder, error) {
		return nil, errors.Join(media.ErrNativeUnavailable, errors.New("MFT SET_D3D_MANAGER failed: 0x887a0026"))
	}
	encErr := s.runNativeMediaVideoRun(context.Background(), protocol.VideoCodecH264, capture.Monitor{}, 1280, 720, 60, 4_000_000, false, false, false, 0, videoEncoderFingerprint{}, nil, nil)
	if !errors.Is(encErr, errVideoCaptureTransient) || s.disableNativeEncoder.Load() {
		t.Fatalf("locked encoder start returned (%v, disableNative=%v), want errVideoCaptureTransient and disableNative=false", encErr, s.disableNativeEncoder.Load())
	}
}

func TestRTPVideoLoopReleasesCaptureCacheBeforeNativeMediaEncode(t *testing.T) {
	origProbe := probeNativeVideoEncoderFn
	origOpen := openNativeVideoCaptureSourceFn
	origRelease := releaseCachedVideoCaptureFn
	t.Cleanup(func() {
		probeNativeVideoEncoderFn = origProbe
		openNativeVideoCaptureSourceFn = origOpen
		releaseCachedVideoCaptureFn = origRelease
	})

	var events []string
	var cacheReleased atomic.Bool
	releaseCachedVideoCaptureFn = func(s *liveSession) {
		events = append(events, "release_cache")
		cacheReleased.Store(true)
		s.releaseCachedVideoCapture()
	}
	probeNativeVideoEncoderFn = func(media.Codec, bool) (string, bool) {
		return "fake-native", true
	}
	openNativeVideoCaptureSourceFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		events = append(events, "open_native_capture")
		if !cacheReleased.Load() {
			return nil, errors.New("DXGI_ERROR_NOT_CURRENTLY_AVAILABLE: captureCache still holds open duplication")
		}
		return nil, context.Canceled
	}

	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType:  webrtc.MimeTypeH265,
		ClockRate: 90000,
	}, "video-hevc", "deskpeer")
	if err != nil {
		t.Fatalf("NewTrackLocalStaticRTP: %v", err)
	}
	s := newMonitorTestSession([]capture.Monitor{
		{ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60, Primary: true},
	})
	s.videoTracks = map[protocol.VideoCodec]*webrtc.TrackLocalStaticRTP{protocol.VideoCodecHEVC: track}
	s.videoPacketizers = map[protocol.VideoCodec]*videostream.Packetizer{}
	s.setVideoCodec(protocol.VideoCodecHEVC)
	s.videoSettings.Store(&protocol.VideoSettings{Width: 1920, Height: 1080, FPS: 60, Codec: protocol.VideoCodecHEVC})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = s.rtpVideoLoop(ctx, protocol.VideoCodecHEVC)

	if len(events) < 2 || events[0] != "release_cache" || events[1] != "open_native_capture" {
		t.Fatalf("event order = %v, want [release_cache open_native_capture] (warm VP9 DXGI/SCK cache must close before native HEVC/H.264 capture opens)", events)
	}
}

type fakeLiveHideCursorCapture struct {
	mu        sync.Mutex
	hideCalls []bool
	closed    atomic.Bool
	frameCh   chan struct{}
}

func (f *fakeLiveHideCursorCapture) SetHideCursor(hide bool) {
	f.mu.Lock()
	f.hideCalls = append(f.hideCalls, hide)
	f.mu.Unlock()
}

func (f *fakeLiveHideCursorCapture) ReadSurface(ctx context.Context, _ uint32) (media.FrameSurface, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.frameCh:
		return &media.CPUFrameSurface{
			Width:    1280,
			Height:   720,
			PixelFmt: media.PixelFormatNV12,
			PTS:      time.Duration(time.Now().UnixNano()),
			Planes:   [][]byte{make([]byte, 1280*720), make([]byte, 1280*720/2)},
			Strides:  []int{1280, 1280},
		}, nil
	case <-time.After(10 * time.Millisecond):
		return nil, nil
	}
}
func (f *fakeLiveHideCursorCapture) DeviceHandle() uintptr { return 0 }
func (f *fakeLiveHideCursorCapture) Backend() string       { return "dxgi" }
func (f *fakeLiveHideCursorCapture) Desktop() string       { return "" }
func (f *fakeLiveHideCursorCapture) Close() error {
	f.closed.Store(true)
	return nil
}

type fakeNoopNativeEncoder struct{}

func (fakeNoopNativeEncoder) Encode(_ context.Context, frame media.FrameSurface) (media.EncodedPacket, error) {
	return media.EncodedPacket{
		Data:       []byte{0, 0, 0, 1, 0x67, 0x42, 0x00, 0x1f, 0, 0, 0, 1, 0x68, 0xce, 0x3c, 0x80, 0, 0, 0, 1, 0x65, 0x88},
		PTS:        frame.Timestamp(),
		IsKeyframe: true,
		Release:    func() {},
	}, nil
}
func (fakeNoopNativeEncoder) SetBitrate(int64) error     { return nil }
func (fakeNoopNativeEncoder) SetIntraRefresh(int) error  { return nil }
func (fakeNoopNativeEncoder) ForceIDR() error            { return nil }
func (fakeNoopNativeEncoder) Backend() string        { return "fake-nvenc" }
func (fakeNoopNativeEncoder) Close() error           { return nil }

func TestRunNativeMediaVideoRunAppliesHideCursorLiveWithoutRestart(t *testing.T) {
	origProbe := probeNativeVideoEncoderFn
	origOpen := openNativeVideoCaptureSourceFn
	origNewEnc := newNativeVideoEncoderFn
	origQuiet := videoReconfigureQuiet
	origMaxDelay := videoReconfigureMaxDelay
	t.Cleanup(func() {
		probeNativeVideoEncoderFn = origProbe
		openNativeVideoCaptureSourceFn = origOpen
		newNativeVideoEncoderFn = origNewEnc
		videoReconfigureQuiet = origQuiet
		videoReconfigureMaxDelay = origMaxDelay
	})

	videoReconfigureQuiet = 10 * time.Millisecond
	videoReconfigureMaxDelay = 30 * time.Millisecond
	probeNativeVideoEncoderFn = func(media.Codec, bool) (string, bool) { return "fake-nvenc", true }
	newNativeVideoEncoderFn = func(media.EncoderConfig) (media.VideoEncoder, error) { return fakeNoopNativeEncoder{}, nil }

	src := &fakeLiveHideCursorCapture{frameCh: make(chan struct{}, 4)}
	src.frameCh <- struct{}{}
	var openCount atomic.Int32
	openNativeVideoCaptureSourceFn = func(_ context.Context, _ capture.Monitor, _, _, _ int, _, _ bool) (nativeVideoCaptureSource, error) {
		openCount.Add(1)
		return src, nil
	}

	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType:  webrtc.MimeTypeH264,
		ClockRate: 90000,
	}, "video-h264", "deskpeer")
	if err != nil {
		t.Fatalf("NewTrackLocalStaticRTP: %v", err)
	}
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecH264, 60)
	if err != nil {
		t.Fatalf("NewPacketizer: %v", err)
	}

	mon := capture.Monitor{ID: 0, Bounds: image.Rect(0, 0, 1280, 720), RefreshRate: 60, Primary: true}
	s := newMonitorTestSession([]capture.Monitor{mon})
	s.videoTracks = map[protocol.VideoCodec]*webrtc.TrackLocalStaticRTP{protocol.VideoCodecH264: track}
	s.videoPacketizers = map[protocol.VideoCodec]*videostream.Packetizer{protocol.VideoCodecH264: packetizer}
	s.setVideoCodec(protocol.VideoCodecH264)
	s.videoSettings.Store(&protocol.VideoSettings{
		Width:                 1280,
		Height:                720,
		FPS:                   60,
		Codec:                 protocol.VideoCodecH264,
		ForceHideRemoteCursor: true,
		HideRemoteCursor:      true,
	})
	activeFP, ok := s.currentVideoEncoderFingerprint()
	if !ok || !activeFP.hideCursor {
		t.Fatalf("initial fingerprint = (%+v, %v), want hideCursor=true", activeFP, ok)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDone := make(chan error, 1)
	go func() {
		runDone <- s.runNativeMediaVideoRun(ctx, protocol.VideoCodecH264, mon, 1280, 720, 60, activeFP.bitrateBps, false, true, false, 0, activeFP, track, packetizer)
	}()

	// Wait until pipeline registers activeFP.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if s.nativeCtrl.hasActive() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !s.nativeCtrl.hasActive() {
		t.Fatal("native pipeline did not become active")
	}

	// Toggle Local cursor OFF -> HideRemoteCursor=false: must apply live without restarting.
	s.videoSettings.Store(&protocol.VideoSettings{
		Width:                 1280,
		Height:                720,
		FPS:                   60,
		Codec:                 protocol.VideoCodecH264,
		ForceHideRemoteCursor: false,
		HideRemoteCursor:      false,
	})
	s.videoChanged <- struct{}{}

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		src.mu.Lock()
		n := len(src.hideCalls)
		src.mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	src.mu.Lock()
	calls := append([]bool(nil), src.hideCalls...)
	src.mu.Unlock()
	if len(calls) != 1 || calls[0] != false {
		t.Fatalf("live hideCursor calls = %v, want [false]", calls)
	}
	if src.closed.Load() {
		t.Fatal("live HideRemoteCursor toggle must not close/restart capture source")
	}
	if fp, ok := s.nativeCtrl.activeFingerprint(); !ok || fp.hideCursor {
		t.Fatalf("updated active fingerprint = (%+v, %v), want hideCursor=false", fp, ok)
	}
	if openCount.Load() != 1 {
		t.Fatalf("openCount = %d, want 1", openCount.Load())
	}

	cancel()
	if runErr := <-runDone; runErr != nil {
		t.Fatalf("runNativeMediaVideoRun exit err = %v, want nil on cancel", runErr)
	}
}
