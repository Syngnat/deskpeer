//go:build windows

package agentapp

import (
	"fmt"
	"strconv"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

func videoCaptureArgs(codec protocol.VideoCodec, encoder string, monitor capture.Monitor, width, height, fps int, relay, fileActive bool, scale int) []string {
	return videoCaptureArgsWithOptions(codec, encoder, monitor, width, height, fps, relay, fileActive, scale, 0, false)
}

func videoCaptureArgsWithCap(codec protocol.VideoCodec, encoder string, monitor capture.Monitor, width, height, fps int, relay, fileActive bool, scale, maxBitrateKbps int) []string {
	return videoCaptureArgsWithOptions(codec, encoder, monitor, width, height, fps, relay, fileActive, scale, maxBitrateKbps, false)
}

func videoCaptureArgsWithOptions(codec protocol.VideoCodec, encoder string, monitor capture.Monitor, width, height, fps int, relay, fileActive bool, scale, maxBitrateKbps int, hideCursor bool) []string {
	return videoCaptureArgsWithChroma(codec, encoder, monitor, width, height, fps, relay, fileActive, scale, maxBitrateKbps, false, hideCursor)
}

func videoCaptureArgsWithChroma(codec protocol.VideoCodec, encoder string, monitor capture.Monitor, width, height, fps int, relay, fileActive bool, scale, maxBitrateKbps int, chroma444, hideCursor bool) []string {
	return videoCaptureArgsWithRelayCap(codec, encoder, monitor, width, height, fps, relay, fileActive, scale, maxBitrateKbps, 0, chroma444, hideCursor)
}

func videoCaptureArgsWithRelayCap(codec protocol.VideoCodec, encoder string, monitor capture.Monitor, width, height, fps int, relay, fileActive bool, scale, maxBitrateKbps, relayNodeMaxKbps int, chroma444, hideCursor bool) []string {
	captureWidth := monitor.Bounds.Dx()
	captureHeight := monitor.Bounds.Dy()
	bitrate := effectiveVideoBitrateForEncoderWithRelayCap(width, height, fps, encoder, chroma444, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps)
	targetPixFmt := videoCapturePixelFormatWithChroma(encoder, chroma444)
	drawMouse := "1"
	if hideCursor {
		drawMouse = "0"
	}
	args := []string{
		"-hide_banner", "-loglevel", "warning", "-nostats", "-nostdin",
		"-fflags", "nobuffer",
		"-f", "gdigrab",
		"-framerate", strconv.Itoa(fps),
		"-draw_mouse", drawMouse,
		"-offset_x", strconv.Itoa(monitor.Bounds.Min.X),
		"-offset_y", strconv.Itoa(monitor.Bounds.Min.Y),
		"-video_size", fmt.Sprintf("%dx%d", captureWidth, captureHeight),
		"-i", "desktop",
		"-an",
		"-vf", videoScaleFilterForEncoder(captureWidth, captureHeight, width, height, "bgra", targetPixFmt, encoder),
	}
	args = append(args, videoCaptureFPSArgs(encoder, fps)...)
	return append(args, videoEncoderArgsWithTransport(codec, encoder, width, bitrate, fps, chroma444, isTightRelayPacingForCap(relayNodeMaxKbps, relay))...)
}
