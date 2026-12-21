//go:build darwin

package agentapp

import (
	"fmt"
	"strconv"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

var avfoundationScreenIndex = capture.AVFoundationScreenIndex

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
	bitrate := effectiveVideoBitrateForEncoderWithRelayCap(width, height, fps, encoder, chroma444, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps)
	screenIdx := avfoundationScreenIndex(monitor.ID)
	captureCursor := "1"
	if hideCursor {
		captureCursor = "0"
	}
	inputPixFmt := "nv12"
	targetPixFmt := videoCapturePixelFormatWithChroma(encoder, chroma444)
	if chroma444 && targetPixFmt == "yuv444p" {
		inputPixFmt = "bgr0"
	}
	vf := videoScaleFilterForEncoder(monitor.CaptureWidth(), monitor.CaptureHeight(), width, height, inputPixFmt, targetPixFmt, encoder)
	args := []string{
		"-hide_banner", "-loglevel", "warning", "-nostats", "-nostdin",
		"-fflags", "nobuffer",
		"-f", "avfoundation",
		"-pixel_format", inputPixFmt,
		"-framerate", strconv.Itoa(fps),
		"-capture_cursor", captureCursor,
		"-drop_late_frames", "1",
		"-i", fmt.Sprintf("Capture screen %d:none", screenIdx),
		"-an",
		"-vf", vf,
	}
	args = append(args, videoCaptureFPSArgs(encoder, fps)...)
	return append(args, videoEncoderArgsWithTransport(codec, encoder, width, bitrate, fps, chroma444, isTightRelayPacingForCap(relayNodeMaxKbps, relay))...)
}
