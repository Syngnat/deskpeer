//go:build windows

package agentapp

import (
	"context"
	"errors"
	"image"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestDXGIKeepaliveIntervalFeedsNominalRate(t *testing.T) {
	// All raw-pipe encoders receive a steady nominal frame cadence so DXGI
	// never collapses the reported FPS to 2 fps on idle desktops.
	if got := dxgiKeepaliveInterval("libsvtav1", 60); got != time.Second/60 {
		t.Fatalf("dxgiKeepaliveInterval(libsvtav1, 60) = %s, want %s", got, time.Second/60)
	}
	if got := dxgiKeepaliveInterval("libvpx-vp9", 60); got != time.Second/60 {
		t.Fatalf("dxgiKeepaliveInterval(libvpx-vp9, 60) = %s, want %s", got, time.Second/60)
	}
}

func TestVP9CaptureArgsUseLibvpxAndSelectedMonitor(t *testing.T) {
	monitor := capture.Monitor{Bounds: image.Rect(100, 200, 2020, 1280), RefreshRate: 60}
	args := videoCaptureArgs(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1920, 1080, 60, false, false, 100)
	joined := strings.Join(args, " ")
	for _, want := range []string{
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
		"-offset_x 100",
		"-offset_y 200",
		"-video_size 1920x1080",
		"-framerate 60",
		"-b:v 12000000",
		"-minrate 12000000",
		"-maxrate 12000000",
		"-bufsize 6000000",
		"-threads",
		"-g 1200",
		"scale=flags=bilinear+full_chroma_inp+accurate_rnd:out_color_matrix=bt709,format=yuv420p",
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
		t.Fatalf("minimal Windows FFmpeg has no fps filter: %s", joined)
	}
	// FFmpeg 9.0+ rejects muxer option -thread_queue_size when passed before an input.
	if strings.Contains(joined, "-thread_queue_size") {
		t.Fatalf("capture arguments must not pass -thread_queue_size as input option: %s", joined)
	}

	// Cross-resolution gdigrab scaling uses bicubic; 1:1 SharpText 4:4:4 uses bilinear + 16M cap.
	monitor1440 := capture.Monitor{Bounds: image.Rect(0, 0, 2560, 1440), RefreshRate: 60}
	scaled := strings.Join(videoCaptureArgs(protocol.VideoCodecVP9, "libvpx-vp9", monitor1440, 1920, 1080, 60, true, false, 100), " ")
	if !strings.Contains(scaled, "scale=1920:1080:flags=lanczos+accurate_rnd:out_color_matrix=bt709,format=yuv420p") {
		t.Fatalf("cross-resolution gdigrab args missing lanczos scale: %s", scaled)
	}
	sharp444 := strings.Join(videoCaptureArgsWithChroma(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1920, 1080, 60, false, false, 100, 100_000, true, false), " ")
	for _, want := range []string{"scale=flags=bilinear:out_color_matrix=bt709,format=yuv444p", "-minrate 24000000", "-tune-content default"} {
		if !strings.Contains(sharp444, want) {
			t.Fatalf("1:1 4:4:4 60fps gdigrab args missing %q: %s", want, sharp444)
		}
	}
	sharp444At30 := strings.Join(videoCaptureArgsWithChroma(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1920, 1080, 30, false, false, 100, 100_000, true, false), " ")
	if !strings.Contains(sharp444At30, "-tune-content screen") {
		t.Fatalf("1:1 4:4:4 30fps gdigrab args missing -tune-content screen: %s", sharp444At30)
	}
}

func TestAV1CaptureArgsUsePassthroughAndExplicitSVTAV1Rate(t *testing.T) {
	monitor := capture.Monitor{Bounds: image.Rect(0, 0, 2048, 1152), RefreshRate: 60}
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

func TestCaptureArgsHideRemoteCursorDisablesDrawMouse(t *testing.T) {
	monitor := capture.Monitor{Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60}

	shown := strings.Join(videoCaptureArgsWithOptions(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1920, 1080, 60, false, false, 100, 0, false), " ")
	if !strings.Contains(shown, "-draw_mouse 1") {
		t.Fatalf("hideCursor=false args missing -draw_mouse 1: %s", shown)
	}

	hidden := strings.Join(videoCaptureArgsWithOptions(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1920, 1080, 60, false, false, 100, 0, true), " ")
	if !strings.Contains(hidden, "-draw_mouse 0") {
		t.Fatalf("hideCursor=true args missing -draw_mouse 0: %s", hidden)
	}
}

type fakeWarmDXGIStream struct {
	frameSize int
	static    bool
	closed    int
	reads     int
	readErr   error
}

func (f *fakeWarmDXGIStream) ReadFrame(out []byte, timeoutMs uint32) (bool, error) {
	f.reads++
	if f.readErr != nil {
		return false, f.readErr
	}
	if f.static {
		if timeoutMs > 0 {
			time.Sleep(time.Duration(min(int(timeoutMs), 10)) * time.Millisecond)
		}
		return false, nil
	}
	if len(out) > 0 {
		out[0] = byte(f.reads)
	}
	return true, nil
}

func (f *fakeWarmDXGIStream) FrameSize() int                  { return f.frameSize }
func (f *fakeWarmDXGIStream) ProtectedContentMaskedOut() bool { return false }
func (f *fakeWarmDXGIStream) Close() error {
	f.closed++
	return nil
}

type countingDXGIPipe struct {
	writes  int
	onWrite func(writes int)
}

func (p *countingDXGIPipe) Write(b []byte) (int, error) {
	p.writes++
	if p.onWrite != nil {
		p.onWrite(p.writes)
	}
	return len(b), nil
}

func (p *countingDXGIPipe) Close() error { return nil }

func TestDXGIWarmCaptureCacheReusesSeedsAndInvalidates(t *testing.T) {
	var cache sessionVideoCaptureCache
	key := warmCaptureKey{
		monitorID:   0,
		bounds:      image.Rect(0, 0, 1920, 1080),
		width:       1920,
		height:      1080,
		hideCursor:  false,
		pixelFormat: "bgra",
	}
	s1 := &fakeWarmDXGIStream{frameSize: 64}
	entry := &cachedDXGIStream{stream: s1, width: 4, height: 4, desktop: "Default"}
	cache.store(key, entry)

	// Cancel deterministically after the first encoded write so slow CI
	// scheduling cannot expire the context before a frame is pumped.
	ctx1, cancel1 := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel1()
	sink1 := &countingDXGIPipe{}
	sink1.onWrite = func(int) { cancel1() }
	lastFrame, readErr, pumpErr := pumpDXGIFramesWithSeed(ctx1, entry.stream, 4, 4, 60, 60, time.Second/60, sink1, nil)
	if readErr != nil || pumpErr != nil || len(lastFrame) != 64 {
		t.Fatalf("run #1 = (len=%d, readErr=%v, pumpErr=%v)", len(lastFrame), readErr, pumpErr)
	}
	cache.saveLastFrame(entry, lastFrame)

	hit, seed := cache.getIfMatch(key)
	if hit != entry || len(seed) != 64 || s1.closed != 0 {
		t.Fatalf("expected warm DXGI hit: hit=%v seedLen=%d closed=%d", hit == entry, len(seed), s1.closed)
	}
	s1.static = true
	sink := &countingDXGIPipe{}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel2()
	sink.onWrite = func(int) { cancel2() }
	_, readErr2, pumpErr2 := pumpDXGIFramesWithSeed(ctx2, hit.stream, 4, 4, 60, 60, time.Second/60, sink, seed)
	if readErr2 != nil || pumpErr2 != nil || sink.writes == 0 {
		t.Fatalf("static reattach failed: writes=%d readErr=%v pumpErr=%v", sink.writes, readErr2, pumpErr2)
	}

	s1.readErr = errors.New("access lost")
	ctx3, cancel3 := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel3()
	_, readErr3, _ := pumpDXGIFramesWithSeed(ctx3, hit.stream, 4, 4, 60, 60, time.Second/60, &countingDXGIPipe{}, nil)
	if readErr3 == nil {
		t.Fatal("expected DXGI read error")
	}
	cache.invalidate(hit)
	if s1.closed != 1 {
		t.Fatalf("invalidate did not close DXGI stream: closed=%d", s1.closed)
	}
}

func TestScaleBGRAScaledAndPreferBGRA444Propagation(t *testing.T) {
	// 1:1 exact BGRA copy preserves pixels.
	src := []byte{
		1, 2, 3, 255, 10, 20, 30, 255,
		40, 50, 60, 255, 70, 80, 90, 255,
	}
	same := make([]byte, len(src))
	scaleBGRAScaled(src, 2, 2, same, 2, 2)
	for i := range src {
		if same[i] != src[i] {
			t.Fatalf("1:1 BGRA byte[%d] = %d, want %d", i, same[i], src[i])
		}
	}

	// Parallel 2x upscale (2x2 -> 4x4) fills all pixels cleanly without out-of-bounds.
	upscaled := make([]byte, 4*4*4)
	scaleBGRAScaled(src, 2, 2, upscaled, 4, 4)
	if upscaled[0] != 1 || upscaled[1] != 2 || upscaled[2] != 3 || upscaled[3] != 255 {
		t.Fatalf("top-left pixel = %v, want [1 2 3 255]", upscaled[:4])
	}
	if got := upscaled[len(upscaled)-4:]; got[0] != 70 || got[1] != 80 || got[2] != 90 || got[3] != 255 {
		t.Fatalf("bottom-right pixel = %v, want [70 80 90 255]", got)
	}

	// SetPreferBGRA444 propagates to both pending SwitchToCPU and active cpuSrc.
	capSrc := &d3d11NativeCaptureSource{chroma444: true}
	cpuSrc := &dxgiScaledNativeSource{chroma444: true}
	capSrc.SetPreferBGRA444(true)
	if !capSrc.preferBGRA444.Load() {
		t.Fatal("expected preferBGRA444 = true")
	}
	capSrc.mu.Lock()
	capSrc.cpuSrc = cpuSrc
	capSrc.mu.Unlock()
	capSrc.SetPreferBGRA444(true)
	if !cpuSrc.preferBGRA444 {
		t.Fatal("expected SetPreferBGRA444 to propagate to active dxgiScaledNativeSource")
	}
}
