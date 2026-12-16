//go:build darwin

package agentapp

import (
	"context"
	"errors"
	"image"
	"io"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestVP9CaptureArgsUseLibvpxAndSelectedScreen(t *testing.T) {
	prev := avfoundationScreenIndex
	avfoundationScreenIndex = func(displayIndex int) int {
		if displayIndex == 1 {
			return 2
		}
		return displayIndex
	}
	defer func() { avfoundationScreenIndex = prev }()

	monitor := capture.Monitor{ID: 1, Bounds: image.Rect(0, 0, 2048, 1152), RefreshRate: 60}
	args := videoCaptureArgs(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1920, 1080, 60, false, false, 100)
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-f avfoundation",
		"-pixel_format nv12",
		"-i Capture screen 2:none",
		"libvpx-vp9",
		"-deadline realtime",
		"-cpu-used 8",
		"-qmin 8",
		"-qmax 34",
		"-undershoot-pct 95",
		"-overshoot-pct 15",
		"-max-intra-rate 300",
		"-static-thresh 1",
		"-tile-columns 2",
		"-row-mt 1",
		"-tune-content default",
		"-capture_cursor 1",
		"-framerate 60",
		"-b:v 12000000",
		"-minrate 12000000",
		"-maxrate 12000000",
		"-bufsize 6000000",
		"-threads",
		"-g 1200",
		"scale=1920:1080:flags=lanczos+accurate_rnd:in_color_matrix=bt709:out_color_matrix=bt709,format=yuv420p",
		"-fps_mode vfr",
		"-f ivf",
		"pipe:1",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("VP9 args missing %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "h264") || strings.Contains(joined, "libx264") {
		t.Fatalf("VP9 args must not use H.264: %s", joined)
	}
	if strings.Contains(joined, "fps=") {
		t.Fatalf("capture arguments must not use the fps filter: %s", joined)
	}
	// FFmpeg 9.0+ rejects muxer option -thread_queue_size when passed before an input.
	if strings.Contains(joined, "-thread_queue_size") {
		t.Fatalf("capture arguments must not pass -thread_queue_size as input option: %s", joined)
	}

	// SharpText 4:4:4 at < 60 fps keeps -tune-content screen.
	sharp30 := strings.Join(videoCaptureArgsWithChroma(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1920, 1080, 30, false, false, 100, 0, true, false), " ")
	if !strings.Contains(sharp30, "-tune-content screen") {
		t.Fatalf("VP9 4:4:4 30fps missing -tune-content screen: %s", sharp30)
	}
}

func TestVP8CaptureArgsUseLibvpx(t *testing.T) {
	prev := avfoundationScreenIndex
	avfoundationScreenIndex = func(displayIndex int) int { return displayIndex }
	defer func() { avfoundationScreenIndex = prev }()

	monitor := capture.Monitor{ID: 0, Bounds: image.Rect(0, 0, 1280, 720), RefreshRate: 60}
	args := videoCaptureArgs(protocol.VideoCodecVP8, "libvpx", monitor, 1280, 720, 30, false, false, 100)
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "-thread_queue_size") {
		t.Fatalf("VP8 args must not pass -thread_queue_size as input option: %s", joined)
	}
	if !strings.Contains(joined, "-i Capture screen 0:none") || !strings.Contains(joined, "-c:v libvpx") || !strings.Contains(joined, "-cpu-used 10") || !strings.Contains(joined, "-slices 4") || !strings.Contains(joined, "-screen-content-mode 1") || !strings.Contains(joined, "-auto-alt-ref 0") || !strings.Contains(joined, "scale=flags=fast_bilinear:in_color_matrix=bt470bg:out_color_matrix=bt470bg,format=yuv420p") || !strings.Contains(joined, "-fps_mode vfr") || !strings.Contains(joined, "-f ivf") {
		t.Fatalf("VP8 args = %s", joined)
	}
}

func TestDarwinCaptureArgsHonorHideCursor(t *testing.T) {
	prev := avfoundationScreenIndex
	avfoundationScreenIndex = func(displayIndex int) int { return displayIndex }
	defer func() { avfoundationScreenIndex = prev }()

	monitor := capture.Monitor{ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60}
	shown := strings.Join(videoCaptureArgsWithOptions(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1920, 1080, 60, false, false, 100, 0, false), " ")
	if !strings.Contains(shown, "-capture_cursor 1") {
		t.Fatalf("hideCursor=false missing -capture_cursor 1: %s", shown)
	}
	hidden := strings.Join(videoCaptureArgsWithOptions(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1920, 1080, 60, false, false, 100, 0, true), " ")
	if !strings.Contains(hidden, "-capture_cursor 0") {
		t.Fatalf("hideCursor=true missing -capture_cursor 0: %s", hidden)
	}
}

func TestDarwinCaptureBackendEnvOverride(t *testing.T) {
	t.Setenv("DESKPEER_CAPTURE_BACKEND", "")
	if !shouldUseScreenCaptureKitStream() {
		t.Fatal("expected ScreenCaptureKit stream enabled by default")
	}
	t.Setenv("DESKPEER_CAPTURE_BACKEND", "avfoundation")
	if shouldUseScreenCaptureKitStream() {
		t.Fatal("expected DESKPEER_CAPTURE_BACKEND=avfoundation to disable ScreenCaptureKit stream")
	}
}

func TestAV1CaptureArgsUsePassthroughAndExplicitSVTAV1Rate(t *testing.T) {
	prev := avfoundationScreenIndex
	avfoundationScreenIndex = func(displayIndex int) int { return displayIndex }
	defer func() { avfoundationScreenIndex = prev }()

	monitor := capture.Monitor{ID: 0, Bounds: image.Rect(0, 0, 2048, 1152), RefreshRate: 60}
	args := videoCaptureArgs(protocol.VideoCodecAV1, "libsvtav1", monitor, 2048, 1152, 30, false, false, 100)
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-fps_mode passthrough",
		"-c:v libsvtav1",
		"-preset 9",
		"-svtav1-params rtc=1:rc=2:scm=2:pred-struct=1:fast-decode=1:tile-columns=1:tile-rows=1:lookahead=0:sharpness=2:buf-sz=1000:buf-initial-sz=500:buf-optimal-sz=650:undershoot-pct=95:overshoot-pct=15:max-qp=46:max-intra-bitrate-pct=300:color-primaries=1:transfer-characteristics=1:matrix-coefficients=1:color-range=0:fps-num=30:fps-denom=1",
		"-f ivf",
		"pipe:1",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("AV1 args missing %q: %s", want, joined)
		}
	}
	for _, unwanted := range []string{"-fps_mode cfr", "-r 30", "-fps_mode vfr", "fps=", "-thread_queue_size"} {
		if strings.Contains(joined, unwanted) {
			t.Fatalf("AV1 args must not contain %q: %s", unwanted, joined)
		}
	}
}

func TestStartVideoCaptureRetriesScreenCaptureKitOnceBeforeAvfoundation(t *testing.T) {
	t.Setenv("DESKPEER_CAPTURE_BACKEND", "")
	prevStream := startDarwinDisplayStreamPlanar
	prevDelay := darwinSCKRetryDelay
	prevIndex := avfoundationScreenIndex
	darwinSCKRetryDelay = time.Millisecond
	avfoundationScreenIndex = func(displayIndex int) int { return displayIndex }
	defer func() {
		startDarwinDisplayStreamPlanar = prevStream
		darwinSCKRetryDelay = prevDelay
		avfoundationScreenIndex = prevIndex
	}()

	attempts := 0
	startDarwinDisplayStreamPlanar = func(ctx context.Context, displayIndex, width, height, fps int, hideCursor bool) (*capture.DisplayStream, error) {
		attempts++
		return nil, errors.New("transient SCK error")
	}

	monitor := capture.Monitor{ID: 0, Bounds: image.Rect(0, 0, 1280, 720), RefreshRate: 60}
	_, _, err := startVideoCapture(
		context.Background(),
		nil,
		"/nonexistent/deskpeer-missing-ffmpeg",
		protocol.VideoCodecAV1,
		"libsvtav1",
		"",
		monitor,
		1280,
		720,
		60,
		false,
		false,
		100,
		0,
		false,
		false,
		true,
		io.Discard,
	)
	if err == nil {
		t.Fatal("expected error from missing ffmpeg after SCK fallback")
	}
	if attempts != 2 {
		t.Fatalf("SCK startup attempts = %d, want 2", attempts)
	}
}

func TestStartVideoCaptureSkipsSCKRetryOnTimeoutAndPermanentErrors(t *testing.T) {
	t.Setenv("DESKPEER_CAPTURE_BACKEND", "")
	prevStream := startDarwinDisplayStreamPlanar
	prevDelay := darwinSCKRetryDelay
	prevIndex := avfoundationScreenIndex
	darwinSCKRetryDelay = time.Millisecond
	avfoundationScreenIndex = func(displayIndex int) int { return displayIndex }
	defer func() {
		startDarwinDisplayStreamPlanar = prevStream
		darwinSCKRetryDelay = prevDelay
		avfoundationScreenIndex = prevIndex
	}()

	permanentErrs := []struct {
		name string
		err  error
	}{
		{"startup_timeout", errors.New("ScreenCaptureKit stream: startup timed out")},
		{"unsupported_macos", errors.New("ScreenCaptureKit stream requires macOS 13 or newer")},
		{"cgo_disabled", errors.New("ScreenCaptureKit stream requires CGO")},
		{"tcc_declined", errors.New("ScreenCaptureKit stream: The user declined TCCs for application, window, display capture")},
		{"permission_denied", errors.New("ScreenCaptureKit stream: Screen Recording permission denied")},
	}
	monitor := capture.Monitor{ID: 0, Bounds: image.Rect(0, 0, 1280, 720), RefreshRate: 60}
	for _, tc := range permanentErrs {
		t.Run(tc.name, func(t *testing.T) {
			attempts := 0
			startDarwinDisplayStreamPlanar = func(ctx context.Context, displayIndex, width, height, fps int, hideCursor bool) (*capture.DisplayStream, error) {
				attempts++
				return nil, tc.err
			}
			_, _, err := startVideoCapture(
				context.Background(),
				nil,
				"/nonexistent/deskpeer-missing-ffmpeg",
				protocol.VideoCodecAV1,
				"libsvtav1",
				"",
				monitor,
				1280,
				720,
				60,
				false,
				false,
				100,
				0,
				false,
				false,
				true,
				io.Discard,
			)
			if err == nil {
				t.Fatal("expected error from missing ffmpeg after SCK fallback")
			}
			if attempts != 1 {
				t.Fatalf("SCK attempts for %s = %d, want 1 (no retry)", tc.name, attempts)
			}
		})
	}

	t.Run("context_canceled", func(t *testing.T) {
		attempts := 0
		ctx, cancel := context.WithCancel(context.Background())
		startDarwinDisplayStreamPlanar = func(ctx context.Context, displayIndex, width, height, fps int, hideCursor bool) (*capture.DisplayStream, error) {
			attempts++
			cancel()
			return nil, context.Canceled
		}
		_, _, err := startVideoCapture(
			ctx,
			nil,
			"/nonexistent/deskpeer-missing-ffmpeg",
			protocol.VideoCodecAV1,
			"libsvtav1",
			"",
			monitor,
			1280,
			720,
			60,
			false,
			false,
			100,
			0,
			false,
			false,
			true,
			io.Discard,
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if attempts != 1 {
			t.Fatalf("SCK attempts for canceled ctx = %d, want 1", attempts)
		}
	})
}

func TestDarwinSCKKeepaliveInterval(t *testing.T) {
	// All raw-pipe encoders receive a steady nominal frame cadence so ScreenCaptureKit
	// never collapses the reported FPS to 2 fps on idle desktops.
	if got := sckKeepaliveInterval("libsvtav1", 60); got != time.Second/60 {
		t.Fatalf("sckKeepaliveInterval(libsvtav1, 60) = %s, want %s", got, time.Second/60)
	}
	if got := sckKeepaliveInterval("libvpx-vp9", 60); got != time.Second/60 {
		t.Fatalf("sckKeepaliveInterval(libvpx-vp9, 60) = %s, want %s", got, time.Second/60)
	}
	if got := sckKeepaliveInterval("libvpx", 30); got != time.Second/30 {
		t.Fatalf("sckKeepaliveInterval(libvpx, 30) = %s, want %s", got, time.Second/30)
	}
}

type fakeDarwinFrameStream struct {
	frameSize int
	delay     time.Duration
	frames    int
}

func (f *fakeDarwinFrameStream) ReadFrame(dst []byte, timeoutMs int) (bool, error) {
	wait := f.delay
	if timeout := time.Duration(timeoutMs) * time.Millisecond; timeout > 0 && timeout < wait {
		wait = timeout
	}
	if wait > 0 {
		time.Sleep(wait)
	}
	f.frames++
	if len(dst) > 0 {
		dst[0] = byte(f.frames)
	}
	return true, nil
}

func (f *fakeDarwinFrameStream) FrameSize() int { return f.frameSize }

type slowPipeWriter struct {
	writeDelay time.Duration
	writes     int
	onWrite    func(writes int)
}

func (w *slowPipeWriter) Write(p []byte) (int, error) {
	if w.writeDelay > 0 {
		time.Sleep(w.writeDelay)
	}
	w.writes++
	if w.onWrite != nil {
		w.onWrite(w.writes)
	}
	return len(p), nil
}

func (w *slowPipeWriter) Close() error { return nil }

func TestPumpDarwinFramesDecouplesSlowPipeWrites(t *testing.T) {
	// 1. At 30 fps (33.3ms interval) over 220ms, Fix 2 single-readback sleeps
	// until minReady before calling ReadFrame, so an 8ms-capable stream performs
	// ~7 readbacks (1 per emitted frame), NOT 2x-4x speculative readbacks.
	ctx30, cancel30 := context.WithTimeout(context.Background(), 220*time.Millisecond)
	defer cancel30()
	stream30 := &fakeDarwinFrameStream{frameSize: 64, delay: 8 * time.Millisecond}
	sink30 := &slowPipeWriter{writeDelay: 30 * time.Millisecond}
	if err := pumpDarwinFrames(ctx30, stream30, time.Second/30, sink30, capture.ScreenLocked()); err != nil {
		t.Fatalf("pumpDarwinFrames(30fps) returned error: %v", err)
	}
	if stream30.frames < 5 || stream30.frames > 10 {
		t.Fatalf("30fps single-readback frames = %d in 220ms, want [5..10]", stream30.frames)
	}

	// 2. At 120 fps (8.33ms interval) over 220ms with 30ms slow pipe writes,
	// triple-buffered asyncRawPipeWriter decouples capture so stream reads >= 12 frames.
	ctx120, cancel120 := context.WithTimeout(context.Background(), 220*time.Millisecond)
	defer cancel120()
	stream120 := &fakeDarwinFrameStream{frameSize: 64, delay: 4 * time.Millisecond}
	sink120 := &slowPipeWriter{writeDelay: 30 * time.Millisecond}
	if err := pumpDarwinFrames(ctx120, stream120, time.Second/120, sink120, capture.ScreenLocked()); err != nil {
		t.Fatalf("pumpDarwinFrames(120fps) returned error: %v", err)
	}
	if stream120.frames < 12 {
		t.Fatalf("120fps capture stalled behind slow pipe writer: read only %d frames in 220ms", stream120.frames)
	}
	if sink120.writes < 3 {
		t.Fatalf("encoder pipe received too few frames: %d", sink120.writes)
	}
}

type fakeWarmDarwinStream struct {
	frameSize int
	static    bool
	closed    int
	reads     int
	readErr   error
}

func (f *fakeWarmDarwinStream) ReadFrame(dst []byte, timeoutMs int) (bool, error) {
	f.reads++
	if f.readErr != nil {
		return false, f.readErr
	}
	if f.static {
		if timeoutMs > 0 {
			time.Sleep(time.Duration(min(timeoutMs, 10)) * time.Millisecond)
		}
		return false, nil
	}
	if len(dst) > 0 {
		dst[0] = byte(f.reads)
	}
	return true, nil
}

func (f *fakeWarmDarwinStream) FrameSize() int { return f.frameSize }
func (f *fakeWarmDarwinStream) Close() error {
	f.closed++
	return nil
}

func TestDarwinWarmCaptureCacheReusesSeedsStaticDesktopAndInvalidates(t *testing.T) {
	var cache sessionVideoCaptureCache
	keyA := warmCaptureKey{
		monitorID:   0,
		bounds:      image.Rect(0, 0, 1920, 1080),
		width:       1920,
		height:      1080,
		fps:         60,
		hideCursor:  false,
		pixelFormat: "nv12",
		bt601:       false,
	}
	streamA := &fakeWarmDarwinStream{frameSize: 64}
	entryA := &cachedDarwinStream{stream: streamA, width: 1920, height: 1080}
	cache.store(keyA, entryA)

	// Run #1 captures a frame and saves it to the warm cache on clean cancel.
	// Cancel deterministically after the first encoded write so slow CI
	// scheduling cannot expire the context before a frame is pumped.
	ctx1, cancel1 := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel1()
	sink1 := &slowPipeWriter{}
	sink1.onWrite = func(int) { cancel1() }
	lastFrame, readErr, pumpErr := pumpDarwinFramesWithSeed(ctx1, entryA.stream, time.Second/60, 60, 60, sink1, capture.ScreenLocked(), nil)
	if readErr != nil || pumpErr != nil {
		t.Fatalf("run #1 unexpected errors: readErr=%v pumpErr=%v", readErr, pumpErr)
	}
	if len(lastFrame) != 64 || lastFrame[0] == 0 {
		t.Fatalf("run #1 did not capture seed frame: len=%d", len(lastFrame))
	}
	cache.saveLastFrame(entryA, lastFrame)

	// Matching key returns the exact same warm stream + seed frame without closing.
	hit, seed := cache.getIfMatch(keyA)
	if hit != entryA || len(seed) != 64 || streamA.closed != 0 {
		t.Fatalf("cache hit mismatch: hit=%v seedLen=%d closed=%d", hit == entryA, len(seed), streamA.closed)
	}

	// Run #2 on a 100% STATIC desktop emits Frame #0 immediately from seedFrame!
	streamA.static = true
	ctx2, cancel2 := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel2()
	sink2 := &slowPipeWriter{}
	sink2.onWrite = func(int) { cancel2() }
	_, readErr2, pumpErr2 := pumpDarwinFramesWithSeed(ctx2, hit.stream, time.Second/60, 60, 60, sink2, capture.ScreenLocked(), seed)
	if readErr2 != nil || pumpErr2 != nil {
		t.Fatalf("run #2 static reattach errors: readErr=%v pumpErr=%v", readErr2, pumpErr2)
	}
	if sink2.writes == 0 {
		t.Fatal("static desktop warm reattach did not immediately emit seeded Frame #0")
	}

	// Capture read error invalidates and closes the cached stream.
	streamA.readErr = errors.New("SCK stream stopped")
	ctx3, cancel3 := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel3()
	_, readErr3, _ := pumpDarwinFramesWithSeed(ctx3, hit.stream, time.Second/60, 60, 60, &slowPipeWriter{}, capture.ScreenLocked(), nil)
	if readErr3 == nil {
		t.Fatal("expected capture readErr to be reported")
	}
	cache.invalidate(hit)
	if streamA.closed != 1 {
		t.Fatalf("invalidate did not close errored stream: closed=%d", streamA.closed)
	}

	// Key mismatch closes previous stream and returns cache miss.
	streamB := &fakeWarmDarwinStream{frameSize: 64}
	cache.store(keyA, &cachedDarwinStream{stream: streamB, width: 1920, height: 1080})
	keyDifferentFPS := keyA
	keyDifferentFPS.fps = 30
	if miss, _ := cache.getIfMatch(keyDifferentFPS); miss != nil {
		t.Fatal("expected cache miss on fps mismatch")
	}
	if streamB.closed != 1 {
		t.Fatalf("key mismatch did not close old cached stream: closed=%d", streamB.closed)
	}

	// Release closes active cached stream cleanly and does not affect another session's cache.
	var otherCache sessionVideoCaptureCache
	streamC1 := &fakeWarmDarwinStream{frameSize: 64}
	streamC2 := &fakeWarmDarwinStream{frameSize: 64}
	cache.store(keyA, &cachedDarwinStream{stream: streamC1, width: 1920, height: 1080})
	otherCache.store(keyA, &cachedDarwinStream{stream: streamC2, width: 1920, height: 1080})
	cache.Release()
	if streamC1.closed != 1 || streamC2.closed != 0 {
		t.Fatalf("session cache isolation broken: s1.closed=%d s2.closed=%d", streamC1.closed, streamC2.closed)
	}
	otherCache.Release()
	if streamC2.closed != 1 {
		t.Fatalf("otherCache.Release did not close streamC2: closed=%d", streamC2.closed)
	}
}
