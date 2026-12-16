//go:build linux

package agentapp

import (
	"context"
	"image"
	"strings"
	"sync"
	"testing"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestLinuxX11GrabArgsSupportAV1VP9VP8AndDisplayEnv(t *testing.T) {
	monitor := capture.Monitor{Bounds: image.Rect(100, 200, 2020, 1280), RefreshRate: 60}

	t.Setenv("DISPLAY", ":1")
	av1Args := strings.Join(videoCaptureArgs(protocol.VideoCodecAV1, "libsvtav1", monitor, 1920, 1080, 60, false, false, 100), " ")
	for _, want := range []string{
		"-f x11grab",
		"-framerate 60",
		"-video_size 1920x1080",
		"-i :1+100,200",
		"-fps_mode passthrough",
		"-c:v libsvtav1",
		"-preset 11",
		"-svtav1-params rtc=1:rc=2:scm=0:pred-struct=1:fast-decode=1:tile-columns=2:tile-rows=1:lookahead=0:sharpness=2:buf-sz=1000:buf-initial-sz=500:buf-optimal-sz=650:undershoot-pct=95:overshoot-pct=15:max-qp=46:max-intra-bitrate-pct=300:color-primaries=1:transfer-characteristics=1:matrix-coefficients=1:color-range=0:fps-num=60:fps-denom=1",
		"-f ivf",
		"pipe:1",
	} {
		if !strings.Contains(av1Args, want) {
			t.Errorf("Linux AV1 args missing %q: %s", want, av1Args)
		}
	}
	av1SharpArgs := strings.Join(videoCaptureArgs(protocol.VideoCodecAV1, "libsvtav1", monitor, 1920, 1080, 30, false, false, 100), " ")
	for _, want := range []string{
		"-preset 9",
		"-svtav1-params rtc=1:rc=2:scm=2:pred-struct=1:fast-decode=1:tile-columns=1:tile-rows=1:",
	} {
		if !strings.Contains(av1SharpArgs, want) {
			t.Errorf("Linux 30fps SharpText AV1 args missing %q: %s", want, av1SharpArgs)
		}
	}
	for _, unwanted := range []string{"-fps_mode cfr", "-r 60"} {
		if strings.Contains(av1Args, unwanted) {
			t.Fatalf("Linux AV1 args must not contain %q: %s", unwanted, av1Args)
		}
	}

	t.Setenv("DISPLAY", "")
	vp9Args := strings.Join(videoCaptureArgs(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1920, 1080, 60, false, false, 100), " ")
	for _, want := range []string{
		"-f x11grab",
		"-video_size 1920x1080",
		"-i :0.0+100,200",
		"scale=flags=bilinear+full_chroma_inp+accurate_rnd:out_color_matrix=bt709,format=yuv420p",
		"-c:v libvpx-vp9",
		"-fps_mode vfr",
		"-f ivf",
	} {
		if !strings.Contains(vp9Args, want) {
			t.Errorf("Linux VP9 args missing %q: %s", want, vp9Args)
		}
	}

	vp8Args := strings.Join(videoCaptureArgs(protocol.VideoCodecVP8, "libvpx", monitor, 1280, 720, 30, true, false, 100), " ")
	for _, want := range []string{
		"-f x11grab",
		"-draw_mouse 1",
		"-video_size 1920x1080",
		"-i :0.0+100,200",
		"scale=1280:720:flags=lanczos+accurate_rnd:out_color_matrix=bt470bg,format=yuv420p",
		"-c:v libvpx",
		"-cpu-used 10",
		"-slices 4",
		"-fps_mode vfr",
		"-f ivf",
	} {
		if !strings.Contains(vp8Args, want) {
			t.Errorf("Linux VP8 args missing %q: %s", want, vp8Args)
		}
	}

	hiddenCursorArgs := strings.Join(videoCaptureArgsWithOptions(protocol.VideoCodecVP9, "libvpx-vp9", monitor, 1920, 1080, 60, false, false, 100, 0, true), " ")
	if !strings.Contains(hiddenCursorArgs, "-draw_mouse 0") {
		t.Fatalf("hideCursor=true args missing -draw_mouse 0: %s", hiddenCursorArgs)
	}

	t.Setenv("XDG_SESSION_TYPE", "wayland")
	t.Setenv("DESKPEER_CAPTURE_BACKEND", "")
	if !shouldUseWaylandPipeWire() {
		t.Fatal("expected Wayland PipeWire capture enabled under XDG_SESSION_TYPE=wayland")
	}
	t.Setenv("DESKPEER_CAPTURE_BACKEND", "x11grab")
	if shouldUseWaylandPipeWire() {
		t.Fatal("expected DESKPEER_CAPTURE_BACKEND=x11grab to force x11grab")
	}
	gst := strings.Join(waylandGstLaunchArgs(42, 1921, 1081, 60), " ")
	for _, want := range []string{"pipewiresrc fd=3 path=42", "! videoscale method=lanczos ! videoconvert !", "format=I420,width=1922,height=1082,colorimetry=bt709", "y4menc", "fdsink fd=1"} {
		if !strings.Contains(gst, want) {
			t.Fatalf("waylandGstLaunchArgs missing %q: %s", want, gst)
		}
	}
	gst444 := strings.Join(waylandGstLaunchArgsWithChroma(42, 1921, 1081, 60, true), " ")
	if !strings.Contains(gst444, "format=Y444,width=1922,height=1082,colorimetry=bt709") {
		t.Fatalf("waylandGstLaunchArgsWithChroma(444) = %s", gst444)
	}
	if strings.Contains(gst, "framerate=") {
		t.Fatalf("waylandGstLaunchArgs must not force fixed framerate caps: %s", gst)
	}
}

func TestWaylandPortalStreamMutexAndPerSessionIsolation(t *testing.T) {
	// Concurrent Close and openPipeWireRemote on an empty/closed portal must be race-free.
	portal := &waylandPortalStream{}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			portal.Close()
		}()
		go func() {
			defer wg.Done()
			_, _ = portal.openPipeWireRemote(context.Background())
		}()
	}
	wg.Wait()

	// Ending one liveSession must not invalidate another session's Wayland portal cache.
	var s1, s2 liveSession
	p1 := &waylandPortalStream{nodeID: 11}
	p2 := &waylandPortalStream{nodeID: 22}
	s1.captureCache.portal = p1
	s2.captureCache.portal = p2
	s1.releaseCachedVideoCapture()
	if s1.captureCache.portal != nil {
		t.Fatal("s1.releaseCachedVideoCapture did not clear s1 portal")
	}
	if s2.captureCache.portal != p2 {
		t.Fatal("s1.releaseCachedVideoCapture unexpectedly cleared s2 portal")
	}
	s2.releaseCachedVideoCapture()
	if s2.captureCache.portal != nil {
		t.Fatal("s2.releaseCachedVideoCapture did not clear s2 portal")
	}
}
