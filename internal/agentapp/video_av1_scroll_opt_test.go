package agentapp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

// TestSVTAV1HighResScrollOptimizationContracts guards L-170:
//  1. >= 2K Motion/Gaming SVT-AV1 uses 8x2 = 16 tall tiles (tile-columns=3:tile-rows=1)
//     to cut horizontal tile seams from 3 -> 1 during vertical scrolling.
//  2. Capable hosts (>= 6 CPUs) start > 1080p60 software SVT-AV1 at Balanced
//     (preset 11) rather than Fast (preset 12/13, which loses vertical-scroll ME
//     in SVT-AV1 v4.3.0 RTC mode), stepping down to Fast (preset 13) only on
//     sustained overload.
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
		{"x86 16c 2K60 step-down", 2560, 1440, 60, 16, "amd64", 1, protocol.EncoderSpeedFast},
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
