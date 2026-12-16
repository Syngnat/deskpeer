package agentapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
)

const (
	ffmpegProbeTimeout    = 5 * time.Second
	hardwareProbeTimeout  = 3 * time.Second
	videoCodecNegativeTTL = 10 * time.Second
)

type videoCodecSupport struct {
	codecs            []protocol.VideoCodec
	encoders          map[protocol.VideoCodec]string
	encoderCandidates map[protocol.VideoCodec][]string
	hevc444           bool
	ffmpegPath        string
	probeErr          string
}

var (
	videoCodecSupportMu       sync.Mutex
	videoCodecSupportLoaded   bool
	videoCodecSupportData     videoCodecSupport
	videoCodecSupportNegUntil time.Time

	findFFmpegCandidates   = mediaexec.FindFFmpegCandidates
	probeFFmpegEncodersFn  = probeFFmpegEncoders
	probeHardwareEncoderFn = probeHardwareEncoder
	probeNativeEncoderFn   = media.ProbeNativeEncoder
	videoCodecNow          = time.Now
)

func detectVideoCodecSupport() videoCodecSupport {
	return detectVideoCodecSupportWithLogger(nil)
}

func detectVideoCodecSupportWithLogger(logger *slog.Logger) videoCodecSupport {
	videoCodecSupportMu.Lock()
	defer videoCodecSupportMu.Unlock()
	if videoCodecSupportLoaded {
		return videoCodecSupportData
	}
	now := videoCodecNow()
	if !videoCodecSupportNegUntil.IsZero() && now.Before(videoCodecSupportNegUntil) {
		return videoCodecSupportData
	}
	support := loadVideoCodecSupport(logger)
	if len(support.codecs) > 0 || (runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux") {
		videoCodecSupportData = support
		videoCodecSupportLoaded = true
		videoCodecSupportNegUntil = time.Time{}
	} else {
		videoCodecSupportData = support
		videoCodecSupportNegUntil = now.Add(videoCodecNegativeTTL)
	}
	return support
}

func warmVideoCodecSupport(logger *slog.Logger) {
	support := detectVideoCodecSupportWithLogger(logger)
	if logger == nil {
		return
	}
	if len(support.codecs) > 0 {
		logger.Info("video encoders ready", "ffmpeg", support.ffmpegPath, "codecs", support.codecs)
	} else if support.probeErr != "" {
		logger.Warn("video encoder prewarm found no usable codecs", "reason", support.probeErr)
	}
}

func probeNativeVideoSupport(support *videoCodecSupport, logger *slog.Logger) {
	if support == nil {
		return
	}
	hevcBackend, hasHEVC := probeNativeEncoderFn(media.CodecHEVC, false)
	hevc444Backend, hasHEVC444 := probeNativeEncoderFn(media.CodecHEVC, true)
	if hasHEVC444 && !hasHEVC {
		hasHEVC = true
		hevcBackend = hevc444Backend
	}
	h264Backend, hasH264 := probeNativeEncoderFn(media.CodecH264, false)

	var ordered []protocol.VideoCodec
	if hasHEVC {
		if hevcBackend == "" {
			hevcBackend = "native"
		}
		ordered = append(ordered, protocol.VideoCodecHEVC)
		support.encoders[protocol.VideoCodecHEVC] = hevcBackend
		support.encoderCandidates[protocol.VideoCodecHEVC] = []string{hevcBackend}
		support.hevc444 = hasHEVC444
		if logger != nil {
			logger.Info("native HEVC encoder ready", "backend", hevcBackend, "hevc_444", hasHEVC444)
		}
	}
	if protocol.VideoCodecSupported(protocol.VideoCodecAV1, support.codecs) {
		ordered = append(ordered, protocol.VideoCodecAV1)
	}
	if hasH264 {
		if h264Backend == "" {
			h264Backend = "native"
		}
		ordered = append(ordered, protocol.VideoCodecH264)
		support.encoders[protocol.VideoCodecH264] = h264Backend
		support.encoderCandidates[protocol.VideoCodecH264] = []string{h264Backend}
		if logger != nil {
			logger.Info("native H264 encoder ready", "backend", h264Backend)
		}
	}
	if protocol.VideoCodecSupported(protocol.VideoCodecVP9, support.codecs) {
		ordered = append(ordered, protocol.VideoCodecVP9)
	}
	if protocol.VideoCodecSupported(protocol.VideoCodecVP8, support.codecs) {
		ordered = append(ordered, protocol.VideoCodecVP8)
	}
	support.codecs = ordered
}

func loadVideoCodecSupport(logger *slog.Logger) videoCodecSupport {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return videoCodecSupport{
			encoders:          map[protocol.VideoCodec]string{},
			encoderCandidates: map[protocol.VideoCodec][]string{},
		}
	}
	candidates := findFFmpegCandidates()
	if len(candidates) == 0 {
		if logger != nil {
			logger.Warn("no ffmpeg executable found for RTP video")
		}
		nativeOnly := videoCodecSupport{
			encoders:          map[protocol.VideoCodec]string{},
			encoderCandidates: map[protocol.VideoCodec][]string{},
		}
		probeNativeVideoSupport(&nativeOnly, logger)
		if len(nativeOnly.codecs) > 0 {
			return nativeOnly
		}
		nativeOnly.probeErr = "ffmpeg is not available"
		return nativeOnly
	}

	var failures []string
	for _, ffmpeg := range candidates {
		output, err := probeFFmpegEncodersWithRetry(ffmpeg)
		if err != nil {
			msg := fmt.Sprintf("%s: %v", ffmpeg, err)
			failures = append(failures, msg)
			if logger != nil {
				logger.Warn("ffmpeg video encoder probe failed", "path", ffmpeg, "err", err)
			}
			continue
		}
		support := parseVideoEncoderSupport(string(output))
		verifyHardwareAV1Candidates(ffmpeg, &support, logger)
		probeNativeVideoSupport(&support, logger)
		if len(support.codecs) > 0 {
			support.ffmpegPath = ffmpeg
			return support
		}
		msg := fmt.Sprintf("%s: missing AV1/VP9/VP8 encoders", ffmpeg)
		failures = append(failures, msg)
		if logger != nil {
			logger.Warn("ffmpeg candidate lacks AV1/VP9/VP8 encoders", "path", ffmpeg)
		}
	}

	nativeOnly := videoCodecSupport{
		encoders:          map[protocol.VideoCodec]string{},
		encoderCandidates: map[protocol.VideoCodec][]string{},
	}
	probeNativeVideoSupport(&nativeOnly, logger)
	if len(nativeOnly.codecs) > 0 {
		return nativeOnly
	}

	return videoCodecSupport{
		encoders:          map[protocol.VideoCodec]string{},
		encoderCandidates: map[protocol.VideoCodec][]string{},
		probeErr:          strings.Join(failures, "; "),
	}
}

func probeFFmpegEncodersWithRetry(ffmpeg string) (string, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		out, err := probeFFmpegEncodersFn(ffmpeg)
		if err == nil {
			return out, nil
		}
		lastErr = err
		if errors.Is(err, context.DeadlineExceeded) {
			break
		}
	}
	return "", lastErr
}

func probeFFmpegEncoders(ffmpeg string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ffmpegProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-encoders")
	mediaexec.ConfigureProcess(cmd)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		detail := strings.TrimSpace(string(output))
		if detail != "" {
			if len(detail) > 200 {
				detail = detail[:200]
			}
			return "", fmt.Errorf("%w (%s)", err, detail)
		}
		return "", err
	}
	return string(output), nil
}

func isHardwareAV1Encoder(name string) bool {
	switch name {
	case "av1_nvenc", "av1_qsv", "av1_amf", "av1_mf", "av1_vaapi":
		return true
	default:
		return false
	}
}

func isProhibitedFFmpegEncoder(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.Contains(lower, "h264") ||
		strings.Contains(lower, "hevc") ||
		strings.Contains(lower, "265") ||
		strings.Contains(lower, "x264")
}

func verifyHardwareAV1Candidates(ffmpeg string, support *videoCodecSupport, logger *slog.Logger) {
	if support == nil {
		return
	}
	candidates := support.encoderCandidates[protocol.VideoCodecAV1]
	if len(candidates) == 0 {
		return
	}
	usable := make([]string, 0, len(candidates))
	for _, enc := range candidates {
		if !isHardwareAV1Encoder(enc) {
			usable = append(usable, enc)
			continue
		}
		if err := probeHardwareEncoderFn(ffmpeg, enc); err != nil {
			if logger != nil {
				logger.Info("hardware AV1 encoder unavailable on host; skipping", "encoder", enc, "err", err)
			}
			continue
		}
		usable = append(usable, enc)
	}
	if len(usable) == 0 {
		delete(support.encoderCandidates, protocol.VideoCodecAV1)
		delete(support.encoders, protocol.VideoCodecAV1)
		filtered := make([]protocol.VideoCodec, 0, len(support.codecs))
		for _, c := range support.codecs {
			if c != protocol.VideoCodecAV1 {
				filtered = append(filtered, c)
			}
		}
		support.codecs = filtered
		return
	}
	support.encoderCandidates[protocol.VideoCodecAV1] = usable
	support.encoders[protocol.VideoCodecAV1] = usable[0]
}

func hardwareProbeArgs(encoder string) []string {
	if isProhibitedFFmpegEncoder(encoder) {
		return nil
	}
	pixFmt := videoCapturePixelFormat(encoder)
	args := []string{
		"-hide_banner", "-loglevel", "error",
		"-probesize", "32", "-analyzeduration", "0",
	}
	if isVAAPIEncoder(encoder) {
		args = append(args, "-vaapi_device", vaapiRenderDevice())
	}
	args = append(args,
		"-f", "rawvideo", "-pixel_format", pixFmt, "-video_size", "256x256", "-framerate", "30",
		"-i", "pipe:0",
		"-frames:v", "1",
	)
	if isVAAPIEncoder(encoder) {
		args = append(args, "-vf", "format=nv12,hwupload")
	}
	// Probe at a P2P bitrate (> narrowTurnEncoderBitrateCeiling) so HW AV1
	// encoders receive a healthy 200ms VBV buffer instead of narrow-TURN's
	// 125ms (bitrate/8) buffer, avoiding false fallback to software libsvtav1.
	return append(args, videoEncoderArgs(protocol.VideoCodecAV1, encoder, 8_000_000, 30)...)
}

func probeHardwareEncoder(ffmpeg, encoder string) error {
	if isProhibitedFFmpegEncoder(encoder) {
		return fmt.Errorf("encoder %q is disallowed on FFmpeg under Route B", encoder)
	}
	args := hardwareProbeArgs(encoder)
	if len(args) == 0 {
		return fmt.Errorf("no FFmpeg probe args for encoder %q", encoder)
	}
	ctx, cancel := context.WithTimeout(context.Background(), hardwareProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	mediaexec.ConfigureProcess(cmd)
	// Single zeroed 256x256 YUV420P/NV12 frame = 256*256*3/2 = 98304 bytes.
	cmd.Stdin = bytes.NewReader(make([]byte, 256*256*3/2))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			if len(detail) > 200 {
				detail = detail[:200]
			}
			return fmt.Errorf("%w (%s)", err, detail)
		}
		return err
	}
	return nil
}

// parseVideoEncoderSupport parses FFmpeg -encoders strictly for royalty-free
// codecs (AV1 / VP9 / VP8). H.264 and HEVC are exclusively probed and run
// through internal/media native OS/GPU APIs under Route B.
func parseVideoEncoderSupport(text string) videoCodecSupport {
	support := videoCodecSupport{
		encoders:          map[protocol.VideoCodec]string{},
		encoderCandidates: map[protocol.VideoCodec][]string{},
	}
	var av1Candidates []string
	for _, name := range []string{"av1_nvenc", "av1_qsv", "av1_amf", "av1_mf", "av1_vaapi", "libsvtav1", "libaom-av1"} {
		if hasEncoder(text, name) {
			av1Candidates = append(av1Candidates, name)
		}
	}
	if len(av1Candidates) > 0 {
		support.codecs = append(support.codecs, protocol.VideoCodecAV1)
		support.encoderCandidates[protocol.VideoCodecAV1] = av1Candidates
		support.encoders[protocol.VideoCodecAV1] = av1Candidates[0]
	}
	if hasEncoder(text, "libvpx-vp9") {
		support.codecs = append(support.codecs, protocol.VideoCodecVP9)
		support.encoderCandidates[protocol.VideoCodecVP9] = []string{"libvpx-vp9"}
		support.encoders[protocol.VideoCodecVP9] = "libvpx-vp9"
	}
	if hasEncoder(text, "libvpx") {
		support.codecs = append(support.codecs, protocol.VideoCodecVP8)
		support.encoderCandidates[protocol.VideoCodecVP8] = []string{"libvpx"}
		support.encoders[protocol.VideoCodecVP8] = "libvpx"
	}
	return support
}

func hasEncoder(output, name string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == name {
			return true
		}
	}
	return false
}

func (a *agent) loggerOrNil() *slog.Logger {
	if a == nil {
		return nil
	}
	return a.log
}

func (a *agent) videoCodecCapabilities() []protocol.VideoCodec {
	return append([]protocol.VideoCodec(nil), detectVideoCodecSupportWithLogger(a.loggerOrNil()).codecs...)
}

func (a *agent) supportsHEVC444() bool {
	return detectVideoCodecSupportWithLogger(a.loggerOrNil()).hevc444
}

func (a *agent) videoEncoder(codec protocol.VideoCodec) string {
	return detectVideoCodecSupportWithLogger(a.loggerOrNil()).encoders[codec]
}

func (a *agent) videoEncoders(codec protocol.VideoCodec) []string {
	support := detectVideoCodecSupportWithLogger(a.loggerOrNil())
	if cands := support.encoderCandidates[codec]; len(cands) > 0 {
		return append([]string(nil), cands...)
	}
	if single := support.encoders[codec]; single != "" {
		return []string{single}
	}
	return nil
}

func (a *agent) videoFFmpegPath() string {
	support := detectVideoCodecSupportWithLogger(a.loggerOrNil())
	if support.ffmpegPath != "" {
		return support.ffmpegPath
	}
	path, err := mediaexec.FindFFmpeg()
	if err != nil {
		return ""
	}
	return path
}
