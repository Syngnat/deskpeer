//go:build windows || darwin || linux

package agentapp

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"sync"

	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
)

func videoRawStdinArgs(
	inputPixelFormat string,
	srcWidth, srcHeight int,
	codec protocol.VideoCodec,
	encoder string,
	width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps int,
) []string {
	return videoRawStdinArgsWithChroma(inputPixelFormat, srcWidth, srcHeight, codec, encoder, width, height, fps, relay, fileActive, scale, maxBitrateKbps, false)
}

func videoRawStdinArgsWithChroma(
	inputPixelFormat string,
	srcWidth, srcHeight int,
	codec protocol.VideoCodec,
	encoder string,
	width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps int,
	chroma444 bool,
) []string {
	return videoRawStdinArgsWithRelayCap(inputPixelFormat, srcWidth, srcHeight, codec, encoder, width, height, fps, relay, fileActive, scale, maxBitrateKbps, 0, chroma444)
}

func videoRawStdinArgsWithRelayCap(
	inputPixelFormat string,
	srcWidth, srcHeight int,
	codec protocol.VideoCodec,
	encoder string,
	width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps, relayNodeMaxKbps int,
	chroma444 bool,
) []string {
	if srcWidth <= 0 {
		srcWidth = width
	}
	if srcHeight <= 0 {
		srcHeight = height
	}
	bitrate := effectiveVideoBitrateForEncoderWithRelayCap(width, height, fps, encoder, chroma444, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps)
	targetPixFmt := videoCapturePixelFormatWithChroma(encoder, chroma444)

	args := []string{
		"-hide_banner", "-loglevel", "warning", "-nostats",
		"-probesize", "32", "-analyzeduration", "0",
	}
	if shouldUseRawEncoderFilterThreads(inputPixelFormat, srcWidth, srcHeight, width, height, fps, chroma444) {
		args = append(args, "-filter_threads", strconv.Itoa(min(4, encoderThreads())))
	}
	if isVAAPIEncoder(encoder) {
		args = append(args, "-vaapi_device", vaapiRenderDevice())
	}
	args = append(args,
		"-f", "rawvideo",
		"-pixel_format", inputPixelFormat,
		"-video_size", fmt.Sprintf("%dx%d", srcWidth, srcHeight),
		"-framerate", strconv.Itoa(max(fps, 1)),
		"-i", "pipe:0",
		"-an",
	)
	if videoRawStdinNeedsFilter(srcWidth, srcHeight, width, height, inputPixelFormat, targetPixFmt, encoder) {
		vf := videoScaleFilterForEncoder(srcWidth, srcHeight, width, height, inputPixelFormat, targetPixFmt, encoder)
		args = append(args, "-vf", vf)
	}
	args = append(args, "-fps_mode", "passthrough")
	return append(args, videoEncoderArgsWithTransport(codec, encoder, width, bitrate, fps, chroma444, isTightRelayPacingForCap(relayNodeMaxKbps, relay))...)
}

// videoRawStdinNeedsFilter reports whether FFmpeg needs a -vf filtergraph for
// raw stdin frames. When capture already outputs the exact target resolution,
// pixel format, and YCbCr matrix (e.g. dxgi-yuv420p, gdi-yuv420p, or macOS SCK
// planar yuv420p feeding libsvtav1/libvpx-vp9), omitting -vf eliminates a
// redundant 5.5 MB/frame filter copy (~1.5-2.0 ms/f CPU on 2K60/90).
func videoRawStdinNeedsFilter(srcWidth, srcHeight, width, height int, inputPixelFormat, targetPixFmt, encoder string) bool {
	if srcWidth != width || srcHeight != height || inputPixelFormat != targetPixFmt || isVAAPIEncoder(encoder) {
		return true
	}
	if encoder == "libvpx" && (inputPixelFormat == "yuv420p" || inputPixelFormat == "yuv444p") {
		return true
	}
	return false
}

// shouldUseRawEncoderFilterThreads enables multi-threaded swscale in FFmpeg
// when converting raw BGRA capture frames for 4:4:4, cross-resolution scaling,
// or high-refresh (>= 90 fps 1080p+) pipelines where single-threaded swscale
// bottlenecks 2K/4K 120fps encoding.
func shouldUseRawEncoderFilterThreads(inputPixelFormat string, srcWidth, srcHeight, width, height, fps int, chroma444 bool) bool {
	if inputPixelFormat != "bgra" {
		return false
	}
	if chroma444 || srcWidth != width || srcHeight != height {
		return true
	}
	return int64(width)*int64(height)*int64(max(fps, 1)) >= 1920*1080*90
}

func videoY4MStdinArgs(
	codec protocol.VideoCodec,
	encoder string,
	width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps int,
) []string {
	return videoY4MStdinArgsWithChroma(codec, encoder, width, height, fps, relay, fileActive, scale, maxBitrateKbps, false)
}

func videoY4MStdinArgsWithChroma(
	codec protocol.VideoCodec,
	encoder string,
	width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps int,
	chroma444 bool,
) []string {
	return videoY4MStdinArgsWithRelayCap(codec, encoder, width, height, fps, relay, fileActive, scale, maxBitrateKbps, 0, chroma444)
}

func videoY4MStdinArgsWithRelayCap(
	codec protocol.VideoCodec,
	encoder string,
	width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps, relayNodeMaxKbps int,
	chroma444 bool,
) []string {
	bitrate := effectiveVideoBitrateForEncoderWithRelayCap(width, height, fps, encoder, chroma444, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps)
	targetPixFmt := videoCapturePixelFormatWithChroma(encoder, chroma444)
	// Wayland GStreamer already scales to even (w, h) and converts to BT.709
	// I420 (yuv420p) or Y444 (yuv444p). Passing actual source dimensions and
	// pixel format avoids a redundant bicubic scale pass and prevents swscale
	// from assuming BT.601 on BT.709 Y4M frames.
	srcW := (max(width, 2) + 1) &^ 1
	srcH := (max(height, 2) + 1) &^ 1
	inputPixFmt := "yuv420p"
	if chroma444 && encoder == "libvpx-vp9" {
		inputPixFmt = "yuv444p"
	}
	vf := videoScaleFilterForEncoder(srcW, srcH, width, height, inputPixFmt, targetPixFmt, encoder)
	args := []string{
		"-hide_banner", "-loglevel", "warning", "-nostats",
		"-probesize", "32", "-analyzeduration", "0",
	}
	if isVAAPIEncoder(encoder) {
		args = append(args, "-vaapi_device", vaapiRenderDevice())
	}
	if encoder != "libsvtav1" {
		args = append(args, "-use_wallclock_as_timestamps", "1")
	}
	args = append(args,
		"-f", "yuv4mpegpipe",
		"-i", "pipe:0",
		"-an",
		"-vf", vf,
	)
	args = append(args, videoCaptureFPSArgs(encoder, fps)...)
	return append(args, videoEncoderArgsWithTransport(codec, encoder, width, bitrate, fps, chroma444, isTightRelayPacingForCap(relayNodeMaxKbps, relay))...)
}

type rawPipeCaptureProcess struct {
	cmd      *exec.Cmd
	stdout   io.ReadCloser
	stopOnce sync.Once
	stopFn   func()
	diagFn   func() string
	pumpDone chan struct{}
	pumpErr  error
	desktop  string
}

func startRawPipeEncoder(
	ctx context.Context,
	ffmpegPath string,
	args []string,
	stderr io.Writer,
	desktop string,
	pump func(stdin io.WriteCloser) error,
	stopFn func(),
) (captureProcess, error) {
	return startRawPipeEncoderWithDiag(ctx, ffmpegPath, args, stderr, desktop, pump, stopFn, nil)
}

func startRawPipeEncoderWithDiag(
	ctx context.Context,
	ffmpegPath string,
	args []string,
	stderr io.Writer,
	desktop string,
	pump func(stdin io.WriteCloser) error,
	stopFn func(),
	diagFn func() string,
) (captureProcess, error) {
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	mediaexec.ConfigureProcess(cmd)
	stdinR, stdinW, err := newRawEncoderStdinPipe()
	if err != nil {
		if stopFn != nil {
			stopFn()
		}
		return nil, fmt.Errorf("open ffmpeg stdin: %w", err)
	}
	cmd.Stdin = stdinR
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		if stopFn != nil {
			stopFn()
		}
		return nil, fmt.Errorf("open ffmpeg stdout: %w", err)
	}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		if stopFn != nil {
			stopFn()
		}
		return nil, err
	}
	_ = stdinR.Close()
	// The windowless ffmpeg.exe encoder is "background" to Windows 11 even
	// while a remote session streams: opt it out of EcoQoS so software
	// VP9/SVT-AV1 encoding at 90/120 fps is not parked on efficiency cores.
	_ = mediaexec.MarkRealtimeChild(cmd)
	pumpDone := make(chan struct{})
	proc := &rawPipeCaptureProcess{
		cmd:      cmd,
		stdout:   stdout,
		stopFn:   stopFn,
		diagFn:   diagFn,
		pumpDone: pumpDone,
		desktop:  desktop,
	}
	go func() {
		defer close(pumpDone)
		defer func() { _ = stdinW.Close() }()
		if pump != nil {
			proc.pumpErr = pump(stdinW)
		}
	}()
	return proc, nil
}

func (p *rawPipeCaptureProcess) Stdout() io.ReadCloser { return p.stdout }
func (p *rawPipeCaptureProcess) Desktop() string       { return p.desktop }
func (p *rawPipeCaptureProcess) CaptureDiagnostics() string {
	if p == nil || p.diagFn == nil {
		return ""
	}
	return p.diagFn()
}

func (p *rawPipeCaptureProcess) Wait() error {
	p.stopOnce.Do(func() {
		if p.stopFn != nil {
			p.stopFn()
		}
	})
	if p.pumpDone != nil {
		<-p.pumpDone
	}
	waitErr := p.cmd.Wait()
	if waitErr == nil && p.pumpErr != nil {
		return p.pumpErr
	}
	if waitErr != nil && p.pumpErr != nil {
		return fmt.Errorf("%w (capture pump: %w)", waitErr, p.pumpErr)
	}
	return waitErr
}
