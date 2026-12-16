package agentapp

import (
	"context"
	"errors"
	"image"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/vdd"
	"syngnat.top/deskpeer/internal/videostream"
)

type timeoutDXGICaptureStub struct {
	backend string
	diag    string
	closed  atomic.Bool
}

func (f *timeoutDXGICaptureStub) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	wait := time.Duration(timeoutMs) * time.Millisecond
	if wait <= 0 {
		wait = 5 * time.Millisecond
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
func (f *timeoutDXGICaptureStub) DeviceHandle() uintptr      { return 0 }
func (f *timeoutDXGICaptureStub) Backend() string            { return f.backend }
func (f *timeoutDXGICaptureStub) Desktop() string            { return "" }
func (f *timeoutDXGICaptureStub) CaptureDiagnostics() string { return f.diag }
func (f *timeoutDXGICaptureStub) Close() error {
	f.closed.Store(true)
	return nil
}

type readyGDICaptureStub struct {
	produced atomic.Int32
	closed   atomic.Bool
}

func (f *readyGDICaptureStub) ReadSurface(ctx context.Context, _ uint32) (media.FrameSurface, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	n := f.produced.Add(1)
	if n > 1 {
		timer := time.NewTimer(10 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return &media.CPUFrameSurface{
		Width:    16,
		Height:   16,
		PixelFmt: media.PixelFormatNV12,
		PTS:      time.Duration(time.Now().UnixNano()),
	}, nil
}
func (f *readyGDICaptureStub) DeviceHandle() uintptr { return 0 }
func (f *readyGDICaptureStub) Backend() string       { return "gdi" }
func (f *readyGDICaptureStub) CaptureMode() string   { return "gdi-cpu" }
func (f *readyGDICaptureStub) Desktop() string       { return "" }
func (f *readyGDICaptureStub) Close() error {
	f.closed.Store(true)
	return nil
}

type testHEVCPassEncoder struct {
	encoded    atomic.Int32
	failErr    error
	onFirstEnc func()
}

func (e *testHEVCPassEncoder) Encode(ctx context.Context, _ media.FrameSurface) (media.EncodedPacket, error) {
	if ctx.Err() != nil {
		return media.EncodedPacket{}, ctx.Err()
	}
	if e.failErr != nil {
		return media.EncodedPacket{}, e.failErr
	}
	n := e.encoded.Add(1)
	if n == 1 && e.onFirstEnc != nil {
		e.onFirstEnc()
	}
	return media.EncodedPacket{
		// Minimal valid HEVC IDR NAL unit (type 19 -> (19<<1)=0x26).
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x26, 0x01, 0xaf, 0x08},
		IsKeyframe: n == 1,
	}, nil
}
func (e *testHEVCPassEncoder) ForceIDR() error        { return nil }
func (e *testHEVCPassEncoder) SetBitrate(int64) error { return nil }
func (e *testHEVCPassEncoder) SetIntraRefresh(int) error {
	return nil
}
func (e *testHEVCPassEncoder) Backend() string { return "nvenc-d3d11" }
func (e *testHEVCPassEncoder) Close() error    { return nil }

func TestRunNativeMediaVideoRunDXGITimeoutFallsBackToGDIAndKeepsHEVC(t *testing.T) {
	origProbe := probeNativeVideoEncoderFn
	origOpen := openNativeVideoCaptureSourceFn
	origFallback := openNativeVideoCaptureFallbackFn
	origSupportsGDI := supportsNativeGDICaptureFallbackFn
	origNewEnc := newNativeVideoEncoderFn
	origTimeout := nativeFirstFrameTimeoutFn
	origLocked := sessionLockedCheckFn
	origScreenLocked := screenLockedCheckFn
	origWake := wakeDisplayForCaptureFn
	t.Cleanup(func() {
		probeNativeVideoEncoderFn = origProbe
		openNativeVideoCaptureSourceFn = origOpen
		openNativeVideoCaptureFallbackFn = origFallback
		supportsNativeGDICaptureFallbackFn = origSupportsGDI
		newNativeVideoEncoderFn = origNewEnc
		nativeFirstFrameTimeoutFn = origTimeout
		sessionLockedCheckFn = origLocked
		screenLockedCheckFn = origScreenLocked
		wakeDisplayForCaptureFn = origWake
	})

	probeNativeVideoEncoderFn = func(media.Codec, bool) (string, bool) { return "nvenc-d3d11", true }
	supportsNativeGDICaptureFallbackFn = func() bool { return true }
	nativeFirstFrameTimeoutFn = func(protocol.VideoCodec, string) time.Duration { return 60 * time.Millisecond }
	sessionLockedCheckFn = func() bool { return false }
	screenLockedCheckFn = func() bool { return false }
	wakeDisplayForCaptureFn = func() bool { return true }

	var dxgiOpens, gdiOpens atomic.Int32
	openNativeVideoCaptureSourceFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		dxgiOpens.Add(1)
		return &timeoutDXGICaptureStub{
			backend: "dxgi",
			diag:    `adapter="NVIDIA GeForce RTX 3060 Laptop GPU" output="\\.\DISPLAY1" timeouts=15 zeroPresent=0 emitted=0`,
		}, nil
	}
	gdiSrc := &readyGDICaptureStub{}
	openNativeVideoCaptureFallbackFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		gdiOpens.Add(1)
		return gdiSrc, nil
	}

	enc := &testHEVCPassEncoder{}
	newNativeVideoEncoderFn = func(media.EncoderConfig) (media.VideoEncoder, error) { return enc, nil }

	a := &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.headlessVDD.startFn = func(vdd.Mode) (headlessVDDHandle, error) { return nil, vdd.ErrDriverNotInstalled }
	s := &liveSession{
		agent:        a,
		id:           "sess-dxgi-timeout-hevc",
		videoChanged: make(chan struct{}, 2),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecH264, protocol.VideoCodecAV1, protocol.VideoCodecVP9},
	}
	s.setVideoCodec(protocol.VideoCodecHEVC)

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

	// 1. First run hits DXGI 0x887A0027 first-frame timeout: must switch to GDI
	// capture via errVideoReconfigure WITHOUT disabling native encoder or dropping HEVC.
	runErr := s.runNativeMediaVideoRun(context.Background(), protocol.VideoCodecHEVC, capture.Monitor{RefreshRate: 240}, 2560, 1440, 60, 20_000_000, false, false, false, 0, videoEncoderFingerprint{}, track, packetizer)
	if !errors.Is(runErr, errVideoReconfigure) {
		t.Fatalf("DXGI first-frame timeout err = %v, want errVideoReconfigure (must fall back to GDI instead of deleting HEVC)", runErr)
	}
	if !s.disableNativeCapture.Load() {
		t.Fatal("expected DXGI first-frame timeout to set disableNativeCapture=true")
	}
	if s.disableNativeEncoder.Load() {
		t.Fatal("DXGI first-frame timeout must NOT set disableNativeEncoder=true")
	}
	if !protocol.VideoCodecSupported(protocol.VideoCodecHEVC, s.videoCodecs) || !protocol.VideoCodecSupported(protocol.VideoCodecH264, s.videoCodecs) {
		t.Fatalf("HEVC/H.264 unexpectedly removed from session codecs: %v", s.videoCodecs)
	}

	// 2. Second run immediately opens GDI capture fallback and streams HEVC via NVENC.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	enc.onFirstEnc = func() {
		go func() {
			time.Sleep(25 * time.Millisecond)
			cancel2()
		}()
	}
	runErr2 := s.runNativeMediaVideoRun(ctx2, protocol.VideoCodecHEVC, capture.Monitor{RefreshRate: 240}, 2560, 1440, 60, 20_000_000, false, false, false, 0, videoEncoderFingerprint{}, track, packetizer)
	if runErr2 != nil {
		t.Fatalf("GDI fallback HEVC run err = %v, want nil on ctx cancel", runErr2)
	}
	if dxgiOpens.Load() != 1 || gdiOpens.Load() != 1 {
		t.Fatalf("capture opens = (dxgi=%d, gdi=%d), want (1, 1)", dxgiOpens.Load(), gdiOpens.Load())
	}
	if enc.encoded.Load() < 1 {
		t.Fatalf("expected GDI fallback HEVC run to encode frames via native encoder, got %d", enc.encoded.Load())
	}

	// 3. Termination guard: if GDI fallback itself times out before first frame,
	// it must NOT loop errVideoReconfigure forever.
	openNativeVideoCaptureFallbackFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		return &timeoutDXGICaptureStub{backend: "gdi"}, nil
	}
	runErr3 := s.runNativeMediaVideoRun(context.Background(), protocol.VideoCodecHEVC, capture.Monitor{RefreshRate: 60}, 1920, 1080, 60, 10_000_000, false, false, false, 0, videoEncoderFingerprint{}, track, packetizer)
	if !errors.Is(runErr3, errNativePipelineFallback) {
		t.Fatalf("GDI fallback timeout err = %v, want errNativePipelineFallback", runErr3)
	}
}

func TestRunNativeMediaVideoRunDXGIReadUnavailableSwitchesToGDIWithoutDisablingEncoder(t *testing.T) {
	origProbe := probeNativeVideoEncoderFn
	origOpen := openNativeVideoCaptureSourceFn
	origSupportsGDI := supportsNativeGDICaptureFallbackFn
	origNewEnc := newNativeVideoEncoderFn
	origLocked := sessionLockedCheckFn
	origScreenLocked := screenLockedCheckFn
	t.Cleanup(func() {
		probeNativeVideoEncoderFn = origProbe
		openNativeVideoCaptureSourceFn = origOpen
		supportsNativeGDICaptureFallbackFn = origSupportsGDI
		newNativeVideoEncoderFn = origNewEnc
		sessionLockedCheckFn = origLocked
		screenLockedCheckFn = origScreenLocked
	})

	probeNativeVideoEncoderFn = func(media.Codec, bool) (string, bool) { return "nvenc-d3d11", true }
	supportsNativeGDICaptureFallbackFn = func() bool { return true }
	sessionLockedCheckFn = func() bool { return false }
	screenLockedCheckFn = func() bool { return false }

	// 1. Capture ReadSurface ErrNativeUnavailable (e.g. HDR 10-bit DXGI format)
	// must switch to GDI capture (errVideoReconfigure) without disabling hardware encoder.
	openNativeVideoCaptureSourceFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		return &fakeNativeCurtainCapture{
			readErr: errors.Join(media.ErrNativeUnavailable, errors.New("unsupported DXGI desktop pixel format 10")),
		}, nil
	}
	newNativeVideoEncoderFn = func(media.EncoderConfig) (media.VideoEncoder, error) {
		return &testHEVCPassEncoder{}, nil
	}
	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 2),
	}
	err := s.runNativeMediaVideoRun(context.Background(), protocol.VideoCodecHEVC, capture.Monitor{RefreshRate: 60}, 1920, 1080, 60, 10_000_000, false, false, false, 0, videoEncoderFingerprint{}, nil, nil)
	if !errors.Is(err, errVideoReconfigure) {
		t.Fatalf("capture ErrNativeUnavailable err = %v, want errVideoReconfigure", err)
	}
	if !s.disableNativeCapture.Load() || s.disableNativeEncoder.Load() {
		t.Fatalf("flags = (disableCapture=%v, disableEncoder=%v), want (true, false)", s.disableNativeCapture.Load(), s.disableNativeEncoder.Load())
	}

	// 2. Encoder Encode() ErrNativeUnavailable must still disable native encoder and fall back.
	s2 := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 2),
	}
	openNativeVideoCaptureSourceFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		return &readyGDICaptureStub{}, nil
	}
	newNativeVideoEncoderFn = func(media.EncoderConfig) (media.VideoEncoder, error) {
		return &testHEVCPassEncoder{failErr: errors.Join(media.ErrNativeUnavailable, errors.New("nvenc session failed"))}, nil
	}
	err2 := s2.runNativeMediaVideoRun(context.Background(), protocol.VideoCodecHEVC, capture.Monitor{RefreshRate: 60}, 1920, 1080, 60, 10_000_000, false, false, false, 0, videoEncoderFingerprint{}, nil, nil)
	if !errors.Is(err2, errNativePipelineFallback) || !s2.disableNativeEncoder.Load() {
		t.Fatalf("encoder ErrNativeUnavailable = (%v, disableEncoder=%v), want (errNativePipelineFallback, true)", err2, s2.disableNativeEncoder.Load())
	}
}

func TestTryActivateHeadlessVDDNotBlockedByNonVDDPrivacyCurtain(t *testing.T) {
	handle := &fakeHeadlessVDDHandle{}
	curtain := &fakeCurtain{}
	_ = curtain.Enable(nil)
	a := &agent{
		log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		curtain: curtain,
	}
	a.headlessVDD.startFn = func(vdd.Mode) (headlessVDDHandle, error) {
		return handle, nil
	}
	s := &liveSession{
		agent: a,
		id:    "sess-dwm-curtain-vdd",
	}
	s.videoSettings.Store(&protocol.VideoSettings{Width: 2560, Height: 1440, FPS: 60})
	s.privacyCurtain.Store(true)
	// Non-VDD DWM blackout overlay (Win10 2004+ / Win11 WDA_EXCLUDEFROMCAPTURE):
	// topologyChanged is false, so headless VDD must NOT be blocked.
	s.curtainGuard.topologyChanged.Store(false)

	activated, err := s.tryActivateHeadlessVDD("native_first_frame_timeout")
	if err != nil || !activated {
		t.Fatalf("tryActivateHeadlessVDD with DWM overlay curtain = (%v, %v), want (true, nil)", activated, err)
	}
	if curtain.Active() {
		t.Fatal("expected redundant DWM overlay curtain to be disabled after headless VDD took over")
	}
	if !s.curtainGuard.topologyChanged.Load() {
		t.Fatal("expected topologyChanged=true after headless VDD replaced DWM overlay curtain")
	}

	// VDD-backed privacy curtain (topologyChanged == true) must still skip headless VDD.
	a2 := &agent{}
	var vddStarts atomic.Int32
	a2.headlessVDD.startFn = func(vdd.Mode) (headlessVDDHandle, error) {
		vddStarts.Add(1)
		return &fakeHeadlessVDDHandle{}, nil
	}
	s2 := &liveSession{agent: a2, id: "sess-vdd-curtain"}
	s2.privacyCurtain.Store(true)
	s2.curtainGuard.topologyChanged.Store(true)
	if act2, err2 := s2.tryActivateHeadlessVDD("native_first_frame_timeout"); act2 || err2 != nil || vddStarts.Load() != 0 {
		t.Fatalf("VDD-backed curtain result = (%v, %v, starts=%d), want (false, nil, 0)", act2, err2, vddStarts.Load())
	}
}

func TestGDICapturePacerCursorPosAndGDINV12PipePolicy(t *testing.T) {
	// 1. Pacer delivers frame 0 immediately, then holds steady 60fps interval.
	p := newGDICapturePacer(60)
	t0 := time.Unix(1_700_000_000, 0)
	if w := p.waitDuration(t0); w != 0 {
		t.Fatalf("frame 0 waitDuration = %v, want 0", w)
	}
	p.markCaptured(t0)
	if w := p.waitDuration(t0.Add(5 * time.Millisecond)); w <= 10*time.Millisecond || w > 12*time.Millisecond {
		t.Fatalf("frame 1 waitDuration = %v, want ~11.67ms", w)
	}
	// Behind by >2 frames clamps cleanly to now+interval.
	p.markCaptured(t0.Add(100 * time.Millisecond))
	if w := p.waitDuration(t0.Add(105 * time.Millisecond)); w <= 10*time.Millisecond || w > 12*time.Millisecond {
		t.Fatalf("post-stall waitDuration = %v, want ~11.67ms", w)
	}

	// 2. Cursor positioning supports negative-origin secondary monitors and hotspots.
	monBounds := image.Rect(-2560, 0, 0, 1440)
	x, y, vis := gdiCursorDrawPos(-1000, 500, 4, 6, monBounds)
	if !vis || x != 1556 || y != 494 {
		t.Fatalf("gdiCursorDrawPos = (%d, %d, %v), want (1556, 494, true)", x, y, vis)
	}
	if _, _, visOff := gdiCursorDrawPos(500, 500, 0, 0, monBounds); visOff {
		t.Fatal("expected cursor far outside monitor bounds to be invisible")
	}

	// 3. FFmpeg GDI parallel NV12 fallback policy + steady-pipe & privacy curtain contracts.
	if !shouldUseWindowsGDINV12Pipe(false, true, "libsvtav1", false, 2560, 1440) {
		t.Fatal("expected gdi-nv12 enabled for libsvtav1 when DXGI disabled and env allows DXGI/GDI")
	}
	if !shouldUseWindowsGDINV12Pipe(false, true, "libvpx-vp9", false, 2560, 1440) {
		t.Fatal("expected gdi-nv12 enabled for libvpx-vp9 when DXGI disabled")
	}
	if shouldUseWindowsGDINV12Pipe(true, true, "libsvtav1", false, 2560, 1440) {
		t.Fatal("gdi-nv12 must not activate while native DXGI capture is still enabled")
	}
	if shouldUseWindowsGDINV12Pipe(false, false, "libsvtav1", false, 2560, 1440) {
		t.Fatal("explicit DESKPEER_CAPTURE_BACKEND=gdigrab must bypass gdi-nv12")
	}
	if shouldUseWindowsGDINV12Pipe(false, true, "libvpx", false, 2560, 1440) {
		t.Fatal("BT.601 VP8 must not use BT.709 gdi-nv12")
	}
	if shouldUseWindowsGDINV12Pipe(false, true, "libvpx-vp9", true, 2560, 1440) {
		t.Fatal("4:4:4 must not use 4:2:0 gdi-nv12")
	}
	if !canAutoStepDownEncoderSpeedForBackend("", "libvpx-vp9", protocol.EncoderSpeedQuality, "gdi-nv12") {
		t.Fatal("gdi-nv12 must allow steady-pipe VP9 auto speed step-down from quality")
	}
	if canAutoStepDownEncoderSpeedForBackend("", "libvpx-vp9", protocol.EncoderSpeedQuality, "gdigrab") {
		t.Fatal("gdigrab must remain excluded from steady-pipe VP9 auto speed step-down")
	}
	if captureBackendSupportsPrivacyCurtain("windows", "gdi") || captureBackendSupportsPrivacyCurtain("windows", "gdi-nv12") {
		t.Fatal("non-VDD DWM privacy curtain must auto-disable on gdi / gdi-nv12 to avoid blackout")
	}
}
