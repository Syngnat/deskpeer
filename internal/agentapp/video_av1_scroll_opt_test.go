package agentapp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

// TestSVTAV1HighResScrollOptimizationContracts guards L-170:
//  1. >= 2K Motion/Gaming SVT-AV1 uses 8x2 = 16 tall tiles (tile-columns=3:tile-rows=1)
//     to cut horizontal tile seams from 3 -> 1 during vertical scrolling.
//  2. Capable hosts (>= 6 CPUs) keep > 1080p60 software SVT-AV1 at Balanced
//     (preset 11) rather than auto-stepping down to Fast (preset 12/13, which
//     loses vertical-scroll ME in SVT-AV1 v4.3.0 RTC mode), while weak hosts
//     (< 6 CPUs) and explicit Fast requests still use Fast (preset 13).
//  3. Planar BT.709 4:2:0 encoders (libsvtav1, libvpx-vp9, av1_nvenc) select
//     direct yuv420p raw pipes on Windows DXGI/GDI and macOS SCK, and
//     videoRawStdinArgs omits -vf when input format/size/matrix already match.
func TestSVTAV1HighResScrollOptimizationContracts(t *testing.T) {
	// 1. Tall 8x2 tile layout at >= 2K + Balanced (preset 11) start on >= 6 CPUs.
	for _, tc := range []struct {
		name string
		w, h int
		fps  int
		cpus int
		arch string
		down int
		want string
	}{
		{"x86 16c 2K60 start", 2560, 1440, 60, 16, "amd64", 0, protocol.EncoderSpeedBalanced},
		{"x86 16c 2K90 start", 2560, 1440, 90, 16, "amd64", 0, protocol.EncoderSpeedBalanced},
		{"x86 16c 4K60 start", 3840, 2160, 60, 16, "amd64", 0, protocol.EncoderSpeedBalanced},
		{"arm64 10c 2K90 start", 2560, 1440, 90, 10, "arm64", 0, protocol.EncoderSpeedBalanced},
		{"arm64 10c 4K60 start", 3840, 2160, 60, 10, "arm64", 0, protocol.EncoderSpeedBalanced},
		{"x86 16c 2K60 stays balanced", 2560, 1440, 60, 16, "amd64", 1, protocol.EncoderSpeedBalanced},
		{"weak 4c 2K60 start", 2560, 1440, 60, 4, "amd64", 0, protocol.EncoderSpeedFast},
	} {
		if got := resolveSVTAV1AutoSpeedForHost("", tc.w, tc.h, tc.fps, tc.down, tc.cpus, tc.arch, false); got != tc.want {
			t.Errorf("%s: resolveSVTAV1AutoSpeedForHost = %q, want %q", tc.name, got, tc.want)
		}
	}

	svt2K60 := videoRawStdinArgs("yuv420p", 2560, 1440, protocol.VideoCodecAV1, "libsvtav1", 2560, 1440, 60, false, false, 100, 100_000)
	balancedJoined := strings.Join(applyEncoderSpeed(svt2K60, "libsvtav1", protocol.EncoderSpeedBalanced), " ")
	if !strings.Contains(balancedJoined, "-preset 11") || !strings.Contains(balancedJoined, "tile-columns=3:tile-rows=1:") {
		t.Fatalf("2K60 balanced SVT-AV1 args unexpected: %s", balancedJoined)
	}
	fastJoined := strings.Join(applyEncoderSpeed(svt2K60, "libsvtav1", protocol.EncoderSpeedFast), " ")
	if !strings.Contains(fastJoined, "-preset 13") || !strings.Contains(fastJoined, "tile-columns=3:tile-rows=1:") {
		t.Fatalf("2K60 fast SVT-AV1 args unexpected: %s", fastJoined)
	}
	qualityJoined := strings.Join(applyEncoderSpeed(svt2K60, "libsvtav1", protocol.EncoderSpeedQuality), " ")
	if !strings.Contains(qualityJoined, "-preset 8") || !strings.Contains(qualityJoined, "scm=2:") || !strings.Contains(qualityJoined, "tile-columns=1:tile-rows=1:") {
		t.Fatalf("2K60 quality override must restore scm=2 and 1x1 tiles: %s", qualityJoined)
	}

	// 2. Direct yuv420p raw-pipe selection and -vf filtergraph elision.
	if slices.Contains(svt2K60, "-vf") {
		t.Fatalf("same-size planar yuv420p -> libsvtav1 must omit redundant -vf: %s", strings.Join(svt2K60, " "))
	}
	vp9Direct := videoRawStdinArgs("yuv420p", 2560, 1440, protocol.VideoCodecVP9, "libvpx-vp9", 2560, 1440, 60, false, false, 100, 100_000)
	if slices.Contains(vp9Direct, "-vf") {
		t.Fatalf("same-size planar yuv420p -> libvpx-vp9 must omit redundant -vf: %s", strings.Join(vp9Direct, " "))
	}
	svtNV12 := videoRawStdinArgs("nv12", 2560, 1440, protocol.VideoCodecAV1, "libsvtav1", 2560, 1440, 60, false, false, 100, 100_000)
	if !slices.Contains(svtNV12, "-vf") {
		t.Fatalf("nv12 -> yuv420p libsvtav1 must retain -vf conversion: %s", strings.Join(svtNV12, " "))
	}
	svtScaled := videoRawStdinArgs("yuv420p", 2560, 1440, protocol.VideoCodecAV1, "libsvtav1", 1920, 1080, 60, false, false, 100, 100_000)
	if !slices.Contains(svtScaled, "-vf") {
		t.Fatalf("cross-resolution yuv420p -> libsvtav1 must retain Lanczos -vf: %s", strings.Join(svtScaled, " "))
	}
	vp8FromBT709 := videoRawStdinArgs("yuv420p", 1920, 1080, protocol.VideoCodecVP8, "libvpx", 1920, 1080, 60, false, false, 100, 0)
	if !slices.Contains(vp8FromBT709, "-vf") {
		t.Fatalf("BT.709 yuv420p -> BT.601 libvpx must retain color matrix -vf: %s", strings.Join(vp8FromBT709, " "))
	}

	// 3. Windows DXGI/GDI and macOS SCK raw-pipe format selectors.
	for _, enc := range []string{"libsvtav1", "libvpx-vp9", "av1_nvenc"} {
		if got := windowsDXGIRawPipeFormat(enc, false, 2560, 1440); got != "yuv420p" {
			t.Errorf("windowsDXGIRawPipeFormat(%q) = %q, want yuv420p", enc, got)
		}
	}
	for _, enc := range []string{"av1_mf", "av1_qsv", "av1_amf"} {
		if got := windowsDXGIRawPipeFormat(enc, false, 2560, 1440); got != "nv12" {
			t.Errorf("windowsDXGIRawPipeFormat(%q) = %q, want nv12", enc, got)
		}
	}
	if got := windowsDXGIRawPipeFormat("libvpx", false, 2560, 1440); got != "bgra" {
		t.Errorf("windowsDXGIRawPipeFormat(libvpx) = %q, want bgra", got)
	}
	if got := windowsDXGIRawPipeFormat("libvpx-vp9", true, 2560, 1440); got != "bgra" {
		t.Errorf("windowsDXGIRawPipeFormat(vp9 4:4:4) = %q, want bgra", got)
	}
	if got := darwinSCKRawPipeFormat("libsvtav1", false); got != "yuv420p" {
		t.Errorf("darwinSCKRawPipeFormat(libsvtav1) = %q, want yuv420p", got)
	}
	if got := darwinSCKRawPipeFormat("libvpx-vp9", false); got != "yuv420p" {
		t.Errorf("darwinSCKRawPipeFormat(libvpx-vp9) = %q, want yuv420p", got)
	}
	if got := darwinSCKRawPipeFormat("libvpx-vp9", true); got != "bgra" {
		t.Errorf("darwinSCKRawPipeFormat(vp9 4:4:4) = %q, want bgra", got)
	}
	if got := darwinSCKRawPipeFormat("libvpx", false); got != "nv12" {
		t.Errorf("darwinSCKRawPipeFormat(libvpx) = %q, want nv12", got)
	}

	// 4. Backend metadata contracts for dxgi-yuv420p and gdi-yuv420p.
	if !isNativeCaptureBackend("dxgi-yuv420p") {
		t.Fatal("dxgi-yuv420p must be recognized as native capture backend")
	}
	if !captureBackendSupportsPrivacyCurtain("windows", "dxgi-yuv420p") {
		t.Fatal("dxgi-yuv420p must support Windows privacy curtain")
	}
	if !canAutoStepDownEncoderSpeedForBackend("", "libsvtav1", protocol.EncoderSpeedBalanced, "dxgi-yuv420p") {
		t.Fatal("dxgi-yuv420p must allow steady-pipe software encoder speed step-down")
	}
	if isNativeCaptureBackend("gdi-yuv420p") {
		t.Fatal("gdi-yuv420p must not be classified as native DXGI backend")
	}
	if captureBackendSupportsPrivacyCurtain("windows", "gdi-yuv420p") {
		t.Fatal("gdi-yuv420p must auto-disable non-VDD DWM privacy curtain")
	}
	if !canAutoStepDownEncoderSpeedForBackend("", "libsvtav1", protocol.EncoderSpeedBalanced, "gdi-yuv420p") {
		t.Fatal("gdi-yuv420p must allow steady-pipe software encoder speed step-down")
	}
}

// TestSVTAV1DirectYUV420PNoVFAndTallTilesEncodeValidIVF verifies end-to-end
// against local FFmpeg/SVT-AV1 that direct planar yuv420p stdin with no -vf
// and >= 2K 8x2 tall tiles (tile-columns=3:tile-rows=1, preset 11) produces
// valid AV1 IVF frames starting with a keyframe sequence header.
func TestSVTAV1DirectYUV420PNoVFAndTallTilesEncodeValidIVF(t *testing.T) {
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	encoders, err := probeFFmpegEncoders(ffmpeg)
	if err != nil || !hasEncoder(encoders, "libsvtav1") {
		t.Skip("libsvtav1 encoder unavailable in local ffmpeg")
	}

	const (
		w           = 2048
		h           = 1152
		targetFPS   = 60
		inputFrames = 6
	)
	args := applyEncoderSpeed(
		videoRawStdinArgs("yuv420p", w, h, protocol.VideoCodecAV1, "libsvtav1", w, h, targetFPS, false, false, 100, 100_000),
		"libsvtav1",
		protocol.EncoderSpeedBalanced,
	)
	if slices.Contains(args, "-vf") {
		t.Fatalf("expected direct yuv420p args without -vf: %s", strings.Join(args, " "))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	proc, err := startRawPipeEncoder(ctx, ffmpeg, args, &stderr, "", func(stdin io.WriteCloser) error {
		frame := make([]byte, w*h*3/2)
		for i := range frame[w*h:] {
			frame[w*h+i] = 128
		}
		for i := 0; i < inputFrames; i++ {
			for y := 0; y < 64; y++ {
				row := ((y + i*16) % h) * w
				for x := 0; x < 256; x++ {
					frame[row+x] = byte(40 + ((x + i*19) & 0x7f))
				}
			}
			if _, werr := stdin.Write(frame); werr != nil {
				return werr
			}
		}
		return nil
	}, nil)
	if err != nil {
		t.Fatalf("startRawPipeEncoder: %v", err)
	}

	reader, err := videostream.NewIVFFrameReader(proc.Stdout(), protocol.VideoCodecAV1)
	if err != nil {
		_ = proc.Wait()
		t.Fatalf("NewIVFFrameReader: %v (stderr=%s)", err, stderr.String())
	}
	encoded := 0
	sawKey := false
	for {
		frame, rerr := reader.ReadFrame()
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			_ = proc.Wait()
			t.Fatalf("ReadFrame: %v (stderr=%s)", rerr, stderr.String())
		}
		if encoded == 0 && isEncodedFrameKeyframe(protocol.VideoCodecAV1, frame) {
			sawKey = true
		}
		encoded++
	}
	if werr := proc.Wait(); werr != nil {
		t.Fatalf("proc.Wait: %v (stderr=%s)", werr, stderr.String())
	}
	if encoded != inputFrames {
		t.Fatalf("encoded %d frames, want %d (stderr=%s)", encoded, inputFrames, stderr.String())
	}
	if !sawKey {
		t.Fatalf("first encoded AV1 frame missing OBU_SEQUENCE_HEADER keyframe (stderr=%s)", stderr.String())
	}
}

// TestSVTAV1HighResCBRAndParallelismParams guards L-202:
//  1. >= 2K Motion/Gaming SVT-AV1 raises max-qp to 56 (preventing 4-6x CBR
//     overshoot on 4K60 scrolling) and sets lp=6 (max SVT-AV1 v4.3.0
//     parallelism level [0-6], zero warnings).
//  2. 1080p60, 30fps, Quality override, and narrow-TURN streams preserve
//     existing max-qp=46/52 and omit lp=6.
//  3. rawPipeMaxInFlight bounds libsvtav1 to 2 (<= 60fps) / 3 (> 60fps) and
//     stays disabled (0) for libvpx/libvpx-vp9/hardware encoders so libvpx
//     -drop-threshold 20 can never starve frame credits.
func TestSVTAV1HighResCBRAndParallelismParams(t *testing.T) {
	p4K60 := svtAV1ParamsForDimensionsWithCPUs(3840, 28_000_000, 60, true, 10)
	if !strings.Contains(p4K60, "max-qp=56:") || !strings.HasSuffix(p4K60, ":lp=6") {
		t.Fatalf("4K60 10c motion SVT-AV1 params = %q, want max-qp=56 and :lp=6", p4K60)
	}
	p2K60 := svtAV1ParamsForDimensionsWithCPUs(2560, 16_000_000, 60, true, 8)
	if !strings.Contains(p2K60, "max-qp=56:") || !strings.HasSuffix(p2K60, ":lp=6") {
		t.Fatalf("2K60 8c motion SVT-AV1 params = %q, want max-qp=56 and :lp=6", p2K60)
	}
	p4K60SixCore := svtAV1ParamsForDimensionsWithCPUs(3840, 28_000_000, 60, true, 6)
	if !strings.Contains(p4K60SixCore, "max-qp=56:") || !strings.HasSuffix(p4K60SixCore, ":lp=4") {
		t.Fatalf("4K60 6c motion SVT-AV1 params = %q, want max-qp=56 and :lp=4", p4K60SixCore)
	}
	p4K60FourCore := svtAV1ParamsForDimensionsWithCPUs(3840, 28_000_000, 60, true, 4)
	if !strings.Contains(p4K60FourCore, "max-qp=56:") || strings.Contains(p4K60FourCore, "lp=") {
		t.Fatalf("4K60 4c motion SVT-AV1 params = %q, want max-qp=56 and no lp=", p4K60FourCore)
	}
	p1080p60 := svtAV1ParamsForDimensionsWithCPUs(1920, 12_000_000, 60, true, 10)
	if !strings.Contains(p1080p60, "max-qp=46:") || strings.Contains(p1080p60, "lp=") {
		t.Fatalf("1080p60 motion SVT-AV1 params = %q, want max-qp=46 and no lp=", p1080p60)
	}
	pNarrow := svtAV1ParamsForDimensionsWithCPUs(3840, 2_304_000, 30, false, 10)
	if !strings.Contains(pNarrow, "max-qp=52:") || strings.Contains(pNarrow, "lp=") {
		t.Fatalf("narrow-TURN SVT-AV1 params = %q, want max-qp=52 and no lp=", pNarrow)
	}
	for _, sample := range []string{p4K60, p4K60SixCore} {
		stripped := rewriteSVTAV1MotionParams(sample, false)
		if strings.Contains(stripped, "lp=") {
			t.Fatalf("Quality override must strip lp= from %q, got %q", sample, stripped)
		}
	}
	svt4K60 := videoRawStdinArgs("yuv420p", 3840, 2160, protocol.VideoCodecAV1, "libsvtav1", 3840, 2160, 60, false, false, 100, 100_000)
	qualityJoined := strings.Join(applyEncoderSpeed(svt4K60, "libsvtav1", protocol.EncoderSpeedQuality), " ")
	if strings.Contains(qualityJoined, "lp=") {
		t.Fatalf("4K60 Quality override must strip :lp=: %s", qualityJoined)
	}

	if got := rawPipeMaxInFlight("libsvtav1", 60); got != 2 {
		t.Fatalf("rawPipeMaxInFlight(libsvtav1, 60) = %d, want 2", got)
	}
	if got := rawPipeMaxInFlight("libsvtav1", 30); got != 2 {
		t.Fatalf("rawPipeMaxInFlight(libsvtav1, 30) = %d, want 2", got)
	}
	if got := rawPipeMaxInFlight("libsvtav1", 90); got != 3 {
		t.Fatalf("rawPipeMaxInFlight(libsvtav1, 90) = %d, want 3", got)
	}
	for _, enc := range []string{"libvpx", "libvpx-vp9", "av1_nvenc", "av1_qsv", "libaom-av1", ""} {
		if got := rawPipeMaxInFlight(enc, 60); got != 0 {
			t.Fatalf("rawPipeMaxInFlight(%q, 60) = %d, want 0", enc, got)
		}
	}
}

// TestAsyncRawPipeWriterInFlightGateDropsStaleFramesAndAvoidsDeadlock verifies
// that attaching rawPipeInFlightGate(2) caps stdin writes to 2 ahead of
// encoded outputs, overwrites stale intermediate frames so the freshest frame
// is written next, and unblocks promptly on writer close without waiting for
// the safety timeout.
func TestAsyncRawPipeWriterInFlightGateDropsStaleFramesAndAvoidsDeadlock(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	gate := newRawPipeInFlightGateWithTimeout(ctx, 2, 5*time.Second)
	defer gate.Close()

	var mu sync.Mutex
	var writtenIDs []byte
	wroteCh := make(chan byte, 16)
	sink := writerFunc(func(p []byte) (int, error) {
		id := p[0]
		mu.Lock()
		writtenIDs = append(writtenIDs, id)
		mu.Unlock()
		wroteCh <- id
		return len(p), nil
	})

	w := newAsyncRawPipeWriter(withRawPipeInFlightGate(ctx, gate), 16, sink)

	submitID := func(id byte) {
		t.Helper()
		slot, buf, err := w.captureBuffer()
		if err != nil {
			t.Fatalf("captureBuffer(%d): %v", id, err)
		}
		buf[0] = id
		if err := w.submitFresh(slot); err != nil {
			t.Fatalf("submitFresh(%d): %v", id, err)
		}
	}

	// First 2 frames consume both initial credits and reach stdin immediately.
	submitID(1)
	select {
	case id := <-wroteCh:
		if id != 1 {
			t.Fatalf("first written frame = %d, want 1", id)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for frame 1")
	}
	submitID(2)
	select {
	case id := <-wroteCh:
		if id != 2 {
			t.Fatalf("second written frame = %d, want 2", id)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for frame 2")
	}

	// While encoder has not emitted any frame yet, submit frames 3, 4, 5.
	// None may enter stdin until a credit is released, and 3 & 4 must be
	// overwritten in latestSlot so only the freshest frame (5) is encoded next.
	submitID(3)
	time.Sleep(15 * time.Millisecond)
	submitID(4)
	time.Sleep(15 * time.Millisecond)
	submitID(5)

	select {
	case extra := <-wroteCh:
		t.Fatalf("unexpected 3rd in-flight write (frame %d) before gate.Release()", extra)
	case <-time.After(40 * time.Millisecond):
	}

	if drops := w.DroppedFrames(); drops < 2 {
		t.Fatalf("DroppedFrames = %d, want >= 2 while blocked on in-flight gate", drops)
	}

	gate.Release()
	select {
	case id := <-wroteCh:
		if id != 5 {
			t.Fatalf("post-release written frame = %d, want freshest frame 5 (stale frames 3,4 must be dropped)", id)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for frame 5 after gate.Release()")
	}

	// Submit one more frame with zero credits left, then close writer directly;
	// close() must unblock immediately instead of waiting for the 5s timeout.
	submitID(6)
	closeStart := time.Now()
	if err := w.close(); err != nil {
		t.Fatalf("w.close(): %v", err)
	}
	if elapsed := time.Since(closeStart); elapsed > 500*time.Millisecond {
		t.Fatalf("w.close() took %s while parked on inFlightGate, want immediate unblock", elapsed)
	}
}

type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// TestSVTAV1InFlightGateEndToEndWithLocalFFmpeg verifies against the local
// FFmpeg/libsvtav1 binary that >= 2K max-qp=56 + lp=6 emits zero SVT-AV1
// warnings and keeps in-flight frames bounded to <= 2 via rawPipeInFlightGate.
func TestSVTAV1InFlightGateEndToEndWithLocalFFmpeg(t *testing.T) {
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	encoders, err := probeFFmpegEncoders(ffmpeg)
	if err != nil || !hasEncoder(encoders, "libsvtav1") {
		t.Skip("libsvtav1 encoder unavailable in local ffmpeg")
	}

	const (
		w           = 2048
		h           = 1152
		targetFPS   = 60
		inputFrames = 8
	)
	args := applyEncoderSpeed(
		videoRawStdinArgs("yuv420p", w, h, protocol.VideoCodecAV1, "libsvtav1", w, h, targetFPS, false, false, 100, 100_000),
		"libsvtav1",
		protocol.EncoderSpeedBalanced,
	)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	gate := newRawPipeInFlightGate(ctx, rawPipeMaxInFlight("libsvtav1", targetFPS))
	defer gate.Close()

	var written atomic.Int64
	var readOut atomic.Int64
	var maxInFlight atomic.Int64
	var stderr bytes.Buffer

	proc, err := startRawPipeEncoder(ctx, ffmpeg, args, &stderr, "", func(stdin io.WriteCloser) error {
		frame := make([]byte, w*h*3/2)
		for i := range frame[w*h:] {
			frame[w*h+i] = 128
		}
		for i := 0; i < inputFrames; i++ {
			if !gate.Acquire(ctx, nil) {
				return ctx.Err()
			}
			for y := 0; y < 64; y++ {
				row := ((y + i*16) % h) * w
				for x := 0; x < 256; x++ {
					frame[row+x] = byte(40 + ((x + i*23) & 0x7f))
				}
			}
			cur := written.Add(1) - readOut.Load()
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			if _, werr := stdin.Write(frame); werr != nil {
				return werr
			}
		}
		return nil
	}, nil)
	if err != nil {
		t.Fatalf("startRawPipeEncoder: %v", err)
	}

	reader, err := videostream.NewIVFFrameReader(proc.Stdout(), protocol.VideoCodecAV1)
	if err != nil {
		_ = proc.Wait()
		t.Fatalf("NewIVFFrameReader: %v (stderr=%s)", err, stderr.String())
	}
	encoded := 0
	for {
		_, rerr := reader.ReadFrame()
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			_ = proc.Wait()
			t.Fatalf("ReadFrame: %v (stderr=%s)", rerr, stderr.String())
		}
		readOut.Add(1)
		gate.Release()
		encoded++
	}
	if werr := proc.Wait(); werr != nil {
		t.Fatalf("proc.Wait: %v (stderr=%s)", werr, stderr.String())
	}
	if encoded != inputFrames {
		t.Fatalf("encoded %d frames, want %d (stderr=%s)", encoded, inputFrames, stderr.String())
	}
	if got := maxInFlight.Load(); got > 2 {
		t.Fatalf("maxInFlight = %d, want <= 2", got)
	}
	if strings.Contains(stderr.String(), "Level of parallelism supports") {
		t.Fatalf("SVT-AV1 rejected lp parameter in stderr: %s", stderr.String())
	}
	switch {
	case runtime.NumCPU() >= 8:
		if !strings.Contains(stderr.String(), "Level of Parallelism: 6") {
			t.Fatalf("expected SVT-AV1 Level of Parallelism: 6 in stderr: %s", stderr.String())
		}
	case runtime.NumCPU() >= 6:
		if !strings.Contains(stderr.String(), "Level of Parallelism: 4") {
			t.Fatalf("expected SVT-AV1 Level of Parallelism: 4 in stderr: %s", stderr.String())
		}
	}
}
