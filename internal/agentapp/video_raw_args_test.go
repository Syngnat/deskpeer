//go:build windows || darwin || linux

package agentapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/videostream"
)

func TestVideoRawStdinArgsBuildPipeCommand(t *testing.T) {
	args := videoRawStdinArgs("nv12", 1920, 1080, protocol.VideoCodecVP9, "libvpx-vp9", 1920, 1080, 60, false, false, 100, 0)
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-probesize 32",
		"-analyzeduration 0",
		"-f rawvideo",
		"-pixel_format nv12",
		"-video_size 1920x1080",
		"-framerate 60",
		"-i pipe:0",
		"-fps_mode passthrough",
		"-c:v libvpx-vp9",
		"-qmin 8",
		"-qmax 34",
		"-overshoot-pct 15",
		"-max-intra-rate 300",
		"-static-thresh 1",
		"-aq-mode 3",
		"-sharpness 2",
		"-b:v 12000000",
		"-minrate 12000000",
		"-maxrate 12000000",
		"-bufsize 6000000",
		"-g 1200",
		"pipe:1",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("raw stdin args missing %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "-fflags nobuffer") {
		t.Fatalf("raw stdin args must not pass -fflags nobuffer (drops Frame #0): %s", joined)
	}
	if strings.Contains(joined, "-use_wallclock_as_timestamps") {
		t.Fatalf("steady-paced raw stdin args must not pass -use_wallclock_as_timestamps: %s", joined)
	}
	if slices.Contains(args, "-nostdin") {
		t.Fatalf("raw stdin args must not pass -nostdin: %s", joined)
	}

	scaled := strings.Join(videoRawStdinArgs("bgra", 2560, 1440, protocol.VideoCodecVP8, "libvpx", 1280, 720, 60, false, false, 100, 0), " ")
	if !strings.Contains(scaled, "scale=1280:720:flags=lanczos+accurate_rnd:out_color_matrix=bt470bg,format=yuv420p") {
		t.Fatalf("scaled VP8 raw args missing expected BT.601 lanczos scale filter: %s", scaled)
	}
	if !strings.Contains(scaled, "-slices 4") {
		t.Fatalf("scaled VP8 raw args missing -slices 4: %s", scaled)
	}

	raw444 := strings.Join(videoRawStdinArgsWithChroma("bgra", 2560, 1440, protocol.VideoCodecVP9, "libvpx-vp9", 1920, 1080, 60, false, false, 100, 50_000, true), " ")
	for _, want := range []string{"scale=1920:1080:flags=lanczos+accurate_rnd:out_color_matrix=bt709,format=yuv444p", "-profile:v 1", "-pix_fmt yuv444p", "-qmin 6", "-qmax 32", "-minrate 24000000"} {
		if !strings.Contains(raw444, want) {
			t.Fatalf("raw 444 stdin args missing %q: %s", want, raw444)
		}
	}

	raw444Native1440 := strings.Join(videoRawStdinArgsWithChroma("bgra", 2560, 1440, protocol.VideoCodecVP9, "libvpx-vp9", 2560, 1440, 60, false, false, 100, 100_000, true), " ")
	for _, want := range []string{"scale=flags=bilinear:out_color_matrix=bt709,format=yuv444p", "-profile:v 1", "-pix_fmt yuv444p", "-tile-columns 3", "-qmin 6", "-qmax 32", "-minrate 32000000"} {
		if !strings.Contains(raw444Native1440, want) {
			t.Fatalf("raw 1440p 444 stdin args missing %q: %s", want, raw444Native1440)
		}
	}

	rawHW1440 := strings.Join(videoRawStdinArgs("bgra", 2560, 1440, protocol.VideoCodecAV1, "av1_nvenc", 2560, 1440, 60, false, false, 100, 100_000), " ")
	if !strings.Contains(rawHW1440, "-minrate 66355200") {
		t.Fatalf("raw 1440p av1_nvenc should keep 0.30 bpp ceiling: %s", rawHW1440)
	}

	y4m := strings.Join(videoY4MStdinArgs(protocol.VideoCodecVP9, "libvpx-vp9", 1920, 1080, 60, false, false, 100, 0), " ")
	for _, want := range []string{"-probesize 32", "-analyzeduration 0", "-use_wallclock_as_timestamps 1", "-f yuv4mpegpipe", "-i pipe:0", "-vf format=yuv420p"} {
		if !strings.Contains(y4m, want) {
			t.Fatalf("y4m stdin args missing %q: %s", want, y4m)
		}
	}
	if strings.Contains(y4m, "-fflags nobuffer") {
		t.Fatalf("y4m stdin args must not pass -fflags nobuffer (drops Frame #0): %s", y4m)
	}
	if strings.Contains(y4m, "flags=lanczos") || strings.Contains(y4m, "flags=bicubic") {
		t.Fatalf("y4m stdin args should not run a redundant scale pass: %s", y4m)
	}
	y4mVP8 := strings.Join(videoY4MStdinArgs(protocol.VideoCodecVP8, "libvpx", 1920, 1080, 60, false, false, 100, 0), " ")
	if !strings.Contains(y4mVP8, "in_color_matrix=bt709:out_color_matrix=bt470bg,format=yuv420p") {
		t.Fatalf("y4m VP8 args missing bt709->bt470bg conversion: %s", y4mVP8)
	}
	y4mQSV := strings.Join(videoY4MStdinArgs(protocol.VideoCodecAV1, "av1_qsv", 1920, 1080, 60, false, false, 100, 0), " ")
	if !strings.Contains(y4mQSV, "in_color_matrix=bt709:out_color_matrix=bt709,format=nv12") {
		t.Fatalf("y4m av1_qsv args missing in_color_matrix=bt709: %s", y4mQSV)
	}
}

func TestVideoRawStdinArgsSVTAV1AvoidsWallclockCFRDuplicationSpiral(t *testing.T) {
	raw := strings.Join(videoRawStdinArgs("bgra", 2560, 1440, protocol.VideoCodecAV1, "libsvtav1", 2560, 1440, 60, false, false, 100, 0), " ")
	for _, want := range []string{
		"-f rawvideo",
		"-framerate 60",
		"-fps_mode passthrough",
		"-c:v libsvtav1",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("SVT-AV1 raw stdin args missing %q: %s", want, raw)
		}
	}
	for _, unwanted := range []string{"-use_wallclock_as_timestamps 1", "-fps_mode cfr", "-r 60"} {
		if strings.Contains(raw, unwanted) {
			t.Fatalf("SVT-AV1 raw stdin args must not contain %q (causes CFR duplication spiral): %s", unwanted, raw)
		}
	}

	y4m := strings.Join(videoY4MStdinArgs(protocol.VideoCodecAV1, "libsvtav1", 2560, 1440, 60, false, false, 100, 0), " ")
	if !strings.Contains(y4m, "-fps_mode passthrough") {
		t.Fatalf("SVT-AV1 y4m stdin args missing -fps_mode passthrough: %s", y4m)
	}
	for _, unwanted := range []string{"-use_wallclock_as_timestamps 1", "-fps_mode cfr", "-r 60"} {
		if strings.Contains(y4m, unwanted) {
			t.Fatalf("SVT-AV1 y4m stdin args must not contain %q: %s", unwanted, y4m)
		}
	}
}

func TestVideoRawStdinSVTAV1DoesNotDuplicateFramesWhenInputSlowerThanTargetFPS(t *testing.T) {
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	encoders, err := probeFFmpegEncoders(ffmpeg)
	if err != nil || !hasEncoder(encoders, "libsvtav1") {
		t.Skip("libsvtav1 encoder unavailable in local ffmpeg")
	}

	const (
		w           = 320
		h           = 180
		targetFPS   = 60
		inputFrames = 10
	)
	args := videoRawStdinArgs("bgra", w, h, protocol.VideoCodecAV1, "libsvtav1", w, h, targetFPS, false, false, 100, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var stderr bytes.Buffer
	proc, err := startRawPipeEncoder(ctx, ffmpeg, args, &stderr, "", func(stdin io.WriteCloser) error {
		frame := make([]byte, w*h*4)
		for i := 0; i < inputFrames; i++ {
			frame[0] = byte(i * 23)
			if _, werr := stdin.Write(frame); werr != nil {
				return werr
			}
			// Feed at ~20fps (50ms/frame) while target is 60fps: CFR+wallclock would
			// synthesize ~30 duplicate frames; passthrough must stay 1:1 (10 frames).
			time.Sleep(50 * time.Millisecond)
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
		encoded++
	}
	if werr := proc.Wait(); werr != nil {
		t.Fatalf("proc.Wait: %v (stderr=%s)", werr, stderr.String())
	}
	if encoded < inputFrames-2 || encoded > inputFrames {
		t.Fatalf("SVT-AV1 raw-pipe encoded %d frames for %d slow input frames (want <= %d, no CFR duplication); stderr=%s", encoded, inputFrames, inputFrames, stderr.String())
	}
}

func TestVideoCaptureSVTAV1WallclockInputDoesNotDuplicateFrames(t *testing.T) {
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	encoders, err := probeFFmpegEncoders(ffmpeg)
	if err != nil || !hasEncoder(encoders, "libsvtav1") {
		t.Skip("libsvtav1 encoder unavailable in local ffmpeg")
	}

	const (
		w           = 320
		h           = 180
		targetFPS   = 60
		inputFrames = 10
	)
	// Simulate gdigrab / avfoundation / x11grab microsecond wallclock timestamps
	// arriving slower than targetFPS (~20fps vs 60fps target).
	args := []string{
		"-hide_banner", "-loglevel", "warning", "-nostats",
		"-fflags", "nobuffer",
		"-use_wallclock_as_timestamps", "1",
		"-f", "rawvideo",
		"-pixel_format", "bgra",
		"-video_size", "320x180",
		"-framerate", "60",
		"-i", "pipe:0",
		"-an",
		"-vf", "scale=320:180:flags=bilinear:out_color_matrix=bt709,format=yuv420p",
	}
	args = append(args, videoCaptureFPSArgs("libsvtav1", targetFPS)...)
	args = append(args, videoEncoderArgs(protocol.VideoCodecAV1, "libsvtav1", 4_000_000, targetFPS)...)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var stderr bytes.Buffer
	proc, err := startRawPipeEncoder(ctx, ffmpeg, args, &stderr, "", func(stdin io.WriteCloser) error {
		frame := make([]byte, w*h*4)
		for i := 0; i < inputFrames; i++ {
			frame[0] = byte(i * 29)
			if _, werr := stdin.Write(frame); werr != nil {
				return werr
			}
			time.Sleep(50 * time.Millisecond)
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
		encoded++
	}
	if werr := proc.Wait(); werr != nil {
		t.Fatalf("proc.Wait: %v (stderr=%s)", werr, stderr.String())
	}
	if encoded < inputFrames-2 || encoded > inputFrames {
		t.Fatalf("SVT-AV1 wallclock capture encoded %d frames for %d slow input frames (want <= %d, no CFR duplication); stderr=%s", encoded, inputFrames, inputFrames, stderr.String())
	}
}

func TestVideoY4MStdinSVTAV1DoesNotDuplicateFramesWhenInputSlowerThanTargetFPS(t *testing.T) {
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	encoders, err := probeFFmpegEncoders(ffmpeg)
	if err != nil || !hasEncoder(encoders, "libsvtav1") {
		t.Skip("libsvtav1 encoder unavailable in local ffmpeg")
	}

	const (
		w           = 320
		h           = 180
		targetFPS   = 60
		inputFrames = 8
	)
	args := videoY4MStdinArgs(protocol.VideoCodecAV1, "libsvtav1", w, h, targetFPS, false, false, 100, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var stderr bytes.Buffer
	proc, err := startRawPipeEncoder(ctx, ffmpeg, args, &stderr, "", func(stdin io.WriteCloser) error {
		header := fmt.Sprintf("YUV4MPEG2 W%d H%d F%d:1 Ip A1:1 C420jpeg\n", w, h, targetFPS)
		if _, werr := io.WriteString(stdin, header); werr != nil {
			return werr
		}
		frame := make([]byte, w*h*3/2)
		for i := 0; i < inputFrames; i++ {
			frame[0] = byte(i * 31)
			if _, werr := io.WriteString(stdin, "FRAME\n"); werr != nil {
				return werr
			}
			if _, werr := stdin.Write(frame); werr != nil {
				return werr
			}
			time.Sleep(50 * time.Millisecond)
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
		encoded++
	}
	if werr := proc.Wait(); werr != nil {
		t.Fatalf("proc.Wait: %v (stderr=%s)", werr, stderr.String())
	}
	if encoded < inputFrames-2 || encoded > inputFrames {
		t.Fatalf("SVT-AV1 Y4M pipe encoded %d frames for %d slow input frames (want <= %d, no CFR duplication); stderr=%s", encoded, inputFrames, inputFrames, stderr.String())
	}
}

func TestMinimalFFmpegSVTAV1SmokeEncodeAndDecode(t *testing.T) {
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	encoders, err := probeFFmpegEncoders(ffmpeg)
	if err != nil || !hasEncoder(encoders, "libsvtav1") {
		t.Skip("libsvtav1 encoder unavailable in local ffmpeg")
	}

	tmpDir := t.TempDir()
	smokeRaw := filepath.Join(tmpDir, "smoke.yuv")
	smokeIVF := filepath.Join(tmpDir, "smoke.ivf")
	smokeY4M := filepath.Join(tmpDir, "smoke.y4m")
	if err := os.WriteFile(smokeRaw, make([]byte, 320*180*3/2*2), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Exact smoke-test flags used by tools/build-ffmpeg-minimal* and release.yml.
	encArgs := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "rawvideo", "-pixel_format", "yuv420p", "-video_size", "320x180", "-framerate", "30",
		"-i", smokeRaw, "-frames:v", "2", "-an",
		"-vf", "scale=320:180:flags=bilinear:out_color_matrix=bt709,format=yuv420p",
		"-fps_mode", "passthrough",
		"-c:v", "libsvtav1", "-pix_fmt", "yuv420p", "-preset", "9",
		"-svtav1-params", "rc=2:pred-struct=1:fast-decode=1:tile-columns=1:tile-rows=1:lookahead=0:fps-num=30:fps-denom=1",
		"-b:v", "1000000", "-f", "ivf", smokeIVF,
	}
	encCmd := exec.CommandContext(ctx, ffmpeg, encArgs...)
	if out, err := encCmd.CombinedOutput(); err != nil {
		t.Fatalf("SVT-AV1 smoke encode failed: %v (output=%s)", err, string(out))
	}
	ivfData, err := os.ReadFile(smokeIVF)
	if err != nil {
		t.Fatal(err)
	}
	if len(ivfData) < 32 || string(ivfData[:4]) != "DKIF" {
		t.Fatalf("SVT-AV1 smoke IVF missing DKIF header (len=%d)", len(ivfData))
	}

	decCmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-decoders")
	decOut, err := decCmd.CombinedOutput()
	if err == nil && strings.Contains(string(decOut), " libdav1d ") {
		decode := exec.CommandContext(ctx, ffmpeg,
			"-y", "-hide_banner", "-loglevel", "error",
			"-c:v", "libdav1d", "-f", "ivf", "-i", smokeIVF,
			"-f", "yuv4mpegpipe", "-pix_fmt", "yuv420p", smokeY4M,
		)
		if out, err := decode.CombinedOutput(); err != nil {
			t.Fatalf("libdav1d smoke decode failed: %v (output=%s)", err, string(out))
		}
		y4mData, err := os.ReadFile(smokeY4M)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(y4mData, []byte("YUV4MPEG2")) {
			t.Fatalf("libdav1d smoke output missing YUV4MPEG2 header (len=%d)", len(y4mData))
		}
	}
}

func TestVideoRawAndY4MPipePreserveFrameZero(t *testing.T) {
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}
	encoders, err := probeFFmpegEncoders(ffmpeg)
	if err != nil || !hasEncoder(encoders, "libvpx-vp9") {
		t.Skip("libvpx-vp9 encoder unavailable in local ffmpeg")
	}

	const (
		w           = 320
		h           = 180
		inputFrames = 3
	)
	runAndCount := func(name string, args []string, feed func(io.WriteCloser) error) (int, string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var stderr bytes.Buffer
		proc, err := startRawPipeEncoder(ctx, ffmpeg, args, &stderr, "", feed, nil)
		if err != nil {
			t.Fatalf("%s startRawPipeEncoder: %v", name, err)
		}
		reader, err := videostream.NewIVFFrameReader(proc.Stdout(), protocol.VideoCodecVP9)
		if err != nil {
			_ = proc.Wait()
			t.Fatalf("%s NewIVFFrameReader: %v (stderr=%s)", name, err, stderr.String())
		}
		count := 0
		for {
			_, rerr := reader.ReadFrame()
			if errors.Is(rerr, io.EOF) {
				break
			}
			if rerr != nil {
				_ = proc.Wait()
				t.Fatalf("%s ReadFrame: %v (stderr=%s)", name, rerr, stderr.String())
			}
			count++
		}
		if werr := proc.Wait(); werr != nil {
			t.Fatalf("%s proc.Wait: %v (stderr=%s)", name, werr, stderr.String())
		}
		return count, stderr.String()
	}

	rawArgs := videoRawStdinArgs("bgra", w, h, protocol.VideoCodecVP9, "libvpx-vp9", w, h, 60, false, false, 100, 0)
	if got, stderr := runAndCount("rawvideo", rawArgs, func(stdin io.WriteCloser) error {
		frame := make([]byte, w*h*4)
		for i := 0; i < inputFrames; i++ {
			frame[0] = byte(i * 40)
			if _, werr := stdin.Write(frame); werr != nil {
				return werr
			}
			// Y4M VP9 uses -use_wallclock_as_timestamps 1 + -fps_mode vfr, so space
			// frames by 25ms to avoid identical-microsecond VFR deduplication.
			time.Sleep(25 * time.Millisecond)
		}
		return nil
	}); got != inputFrames {
		t.Fatalf("rawvideo encoded %d/%d frames (Frame #0 dropped!); stderr=%s", got, inputFrames, stderr)
	}

	y4mArgs := videoY4MStdinArgs(protocol.VideoCodecVP9, "libvpx-vp9", w, h, 60, false, false, 100, 0)
	if got, stderr := runAndCount("yuv4mpegpipe", y4mArgs, func(stdin io.WriteCloser) error {
		// -use_wallclock_as_timestamps samples the clock when FFmpeg reads the
		// frame. Wait for the encoder process to start and block on stdin, then
		// space frames well beyond one 60fps interval: otherwise a slow start
		// buffers frames that are read back-to-back with identical timestamps,
		// and -fps_mode vfr drops one before encoding.
		time.Sleep(500 * time.Millisecond)
		if _, werr := io.WriteString(stdin, fmt.Sprintf("YUV4MPEG2 W%d H%d F60:1 Ip A1:1 C420jpeg\n", w, h)); werr != nil {
			return werr
		}
		frame := make([]byte, w*h*3/2)
		for i := 0; i < inputFrames; i++ {
			frame[0] = byte(i * 40)
			if _, werr := io.WriteString(stdin, "FRAME\n"); werr != nil {
				return werr
			}
			if _, werr := stdin.Write(frame); werr != nil {
				return werr
			}
			time.Sleep(100 * time.Millisecond)
		}
		return nil
	}); got != inputFrames {
		t.Fatalf("yuv4mpegpipe encoded %d/%d frames (Frame #0 dropped!); stderr=%s", got, inputFrames, stderr)
	}
}
