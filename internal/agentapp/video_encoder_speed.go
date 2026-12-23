package agentapp

import (
	"runtime"
	"strconv"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

// Encoder speed levels trade CPU for quality on the software encoders.
// Measured with the bundled FFmpeg (SVT-AV1 v4.3.0) on 1080p desktop content
// at 12 Mbps CBR on an Apple M4: preset 8 = 56.3 dB PSNR / 166 fps, preset 9 =
// 54.2 dB / 286 fps, preset 10 = 51.2 dB / 466 fps. SVT-AV1 also disables its
// screen-content tools at preset >= 9, so "quality" is worth it whenever the
// host CPU can sustain it.
var encoderSpeedOrder = []string{protocol.EncoderSpeedQuality, protocol.EncoderSpeedBalanced, protocol.EncoderSpeedFast}

// encoderSpeedBalancedSCM is an internal intermediate auto-step-down tier for
// libsvtav1 at >= 60 fps: preset 8 with scm=2 and tile-columns=2. Because
// bundled SVT-AV1 v4.3.0 disables screen-content tools internally at preset >= 9,
// staying on preset 8 while widening tile-columns from 1 to 2 adds horizontal
// multi-thread encode throughput while genuinely preserving screen-content
// clarity before falling back to preset 11 + scm=0 (or VP9 in Auto codec mode).
const encoderSpeedBalancedSCM = "balanced-scm"

// wireEncoderSpeedActive maps internal speed tiers to public protocol speed
// tokens before publishing ControlVideoStatus so Android/iOS clients never see
// unknown values.
func wireEncoderSpeedActive(speed string) string {
	if speed == encoderSpeedBalancedSCM {
		return protocol.EncoderSpeedBalanced
	}
	return speed
}

func maxEncoderSpeedDowngradesForEncoder(encoder string) int {
	if encoder == "libsvtav1" {
		return maxEncoderSpeedDowngrades + 1
	}
	return maxEncoderSpeedDowngrades
}

func resolveSVTAV1AutoSpeedForHost(requested string, width, height, fps, downgrades, cpus int, arch string, chroma444 bool) string {
	if speed := protocol.NormalizeEncoderSpeed(requested); speed != "" {
		return speed
	}
	effFPS := fps
	if effFPS <= 0 {
		effFPS = 60
	}
	const ref1080p60 = int64(1920) * 1080 * 60
	if int64(width)*int64(height)*int64(effFPS) > ref1080p60 && isMotionGamingMode(chroma444, effFPS) {
		// Bundled SVT-AV1 v4.3.0 RTC mode (rtc=1) loses vertical-scroll motion
		// estimation at preset >= 12, making 2K60/2K90/4K60 scrolling burn
		// +16-28% more CPU, lose 16-41% FPS, overshoot CBR by +34-70%, and
		// drop -6.3 to -7.1 dB Y-PSNR vs preset 11 (Balanced). Keep capable
		// hosts (>= 6 logical CPUs) pinned at Balanced (preset 11) in Auto
		// mode so raw-pipe in-flight drops or adaptive capture cadence never
		// auto-downgrade scrolling into the slower preset 13; weak hosts
		// (< 6 CPUs) and explicit Fast requests still select Fast (preset 13).
		if cpus >= 6 {
			return protocol.EncoderSpeedBalanced
		}
		return protocol.EncoderSpeedFast
	}
	startSpeed := autoEncoderSpeedForChroma(width, height, fps, cpus, arch, chroma444)
	if isMotionGamingMode(chroma444, fps) && startSpeed == protocol.EncoderSpeedQuality {
		svtOrder := []string{
			protocol.EncoderSpeedQuality,
			encoderSpeedBalancedSCM,
			protocol.EncoderSpeedBalanced,
			protocol.EncoderSpeedFast,
		}
		return svtOrder[min(len(svtOrder)-1, max(downgrades, 0))]
	}
	return resolveEncoderSpeedForHostWithChroma(requested, width, height, fps, downgrades, cpus, arch, chroma444)
}

func encoderHasSpeedLevels(encoder string) bool {
	switch encoder {
	case "libsvtav1", "libvpx-vp9", "libvpx":
		return true
	default:
		return false
	}
}

func encoderSpeedIndex(speed string) int {
	for i, level := range encoderSpeedOrder {
		if level == speed {
			return i
		}
	}
	return 1
}

// autoEncoderSpeed picks the starting level from the host CPU and the pixel
// rate. Runtime throughput monitoring (encoderThroughputTracker) steps the
// level down when the guess was too optimistic for a thermal-throttled or
// older CPU.
func autoEncoderSpeed(width, height, fps, cpus int, arch string) string {
	return autoEncoderSpeedForChroma(width, height, fps, cpus, arch, false)
}

func autoEncoderSpeedForChroma(width, height, fps, cpus int, arch string, chroma444 bool) string {
	if fps <= 0 {
		fps = 60
	}
	pixelRate := width * height * fps
	if chroma444 {
		// 4:4:4 doubles chroma plane samples (3 bytes/px vs 1.5 bytes/px) and
		// pushes libvpx-vp9 cpu-used=7 near 100% CPU at 1080p60 even on M4.
		pixelRate *= 2
	}
	const ref1080p60 = 1920 * 1080 * 60
	strongCPU := cpus >= 12 || (arch == "arm64" && cpus >= 8)
	switch {
	case cpus >= 6 && pixelRate <= ref1080p60/2:
		// 1080p30 (e.g. TURN) or 720p60 has half the pixel load of 1080p60,
		// and preset 8 also saves ~28% bitrate with screen-content tools on.
		return protocol.EncoderSpeedQuality
	case strongCPU && pixelRate <= ref1080p60:
		return protocol.EncoderSpeedQuality
	case strongCPU && pixelRate <= 2*ref1080p60:
		return protocol.EncoderSpeedBalanced
	case cpus >= 4 && pixelRate <= ref1080p60:
		return protocol.EncoderSpeedBalanced
	default:
		return protocol.EncoderSpeedFast
	}
}

// resolveEncoderSpeed returns the level to run: an explicit controller choice
// wins; auto starts from autoEncoderSpeed and is stepped down by downgrades.
func resolveEncoderSpeed(requested string, width, height, fps, downgrades int) string {
	return resolveEncoderSpeedForHostWithChroma(requested, width, height, fps, downgrades, runtime.NumCPU(), runtime.GOARCH, false)
}

func resolveEncoderSpeedForHost(requested string, width, height, fps, downgrades, cpus int, arch string) string {
	return resolveEncoderSpeedForHostWithChroma(requested, width, height, fps, downgrades, cpus, arch, false)
}

func resolveEncoderSpeedForHostWithChroma(requested string, width, height, fps, downgrades, cpus int, arch string, chroma444 bool) string {
	if speed := protocol.NormalizeEncoderSpeed(requested); speed != "" {
		return speed
	}
	start := encoderSpeedIndex(autoEncoderSpeedForChroma(width, height, fps, cpus, arch, chroma444))
	return encoderSpeedOrder[min(len(encoderSpeedOrder)-1, start+max(downgrades, 0))]
}

func filterRouteBNativeCodecs(codecs []protocol.VideoCodec) []protocol.VideoCodec {
	out := make([]protocol.VideoCodec, 0, len(codecs))
	for _, c := range codecs {
		switch c {
		case protocol.VideoCodecHEVC:
			if _, ok := probeNativeEncoderFn(media.CodecHEVC, false); !ok {
				continue
			}
		case protocol.VideoCodecH264:
			if _, ok := probeNativeEncoderFn(media.CodecH264, false); !ok {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

// autoVideoCodecForHost selects the best codec when the controller requests
// av1EncodingSustainable reports whether AV1 can sustain the requested pixel
// rate at low latency. A hardware AV1 encoder always can; software SVT-AV1 only
// below 1080p60 and only when auto speed stays under preset 9 (preset >= 9
// disables its screen-content tools), while libaom-av1 is never suitable for
// live desktop streams.
func av1EncodingSustainable(encoder string, width, height, fps, cpus int, arch string) bool {
	if encoder == "" || !isSoftwareVideoEncoder(encoder) {
		return true
	}
	if encoder == "libaom-av1" {
		return false
	}
	if width <= 0 || height <= 0 {
		return true
	}
	if fps <= 0 {
		fps = 60
	}
	const ref1080p60 = int64(1920) * 1080 * 60
	if int64(width)*int64(height)*int64(fps) > ref1080p60 {
		return false
	}
	return svtAV1PresetForSpeed(autoEncoderSpeed(width, height, fps, cpus, arch)) < 9
}

// autoVideoCodecForHost selects the best codec when the controller requests
// "auto": prefer native OS/GPU HEVC when confirmed via internal/media, else
// AV1 (HW or fast SVT-AV1), else native OS/GPU H264 when confirmed, else
// VP9/VP8. On software-only AV1 hosts (libsvtav1 / libaom-av1), if auto speed
// would fall to SVT-AV1 preset >= 9 (disabling screen-content tools, losing
// ~8.2 dB) or pixel rate exceeds 1080p60 (where SVT-AV1's multi-frame thread
// pipeline queues 65–184 ms), fall back to native H264 (when confirmed) or
// low-latency libvpx-vp9.
func autoVideoCodecForHost(
	codecs []protocol.VideoCodec,
	av1Encoder string,
	width, height, fps, cpus int,
	arch string,
) protocol.VideoCodec {
	usable := filterRouteBNativeCodecs(codecs)
	chosen := protocol.AutoVideoCodec(usable)
	if chosen != protocol.VideoCodecAV1 {
		return chosen
	}
	fallbackCodec := chosen
	switch {
	case protocol.VideoCodecSupported(protocol.VideoCodecH264, usable):
		fallbackCodec = protocol.VideoCodecH264
	case protocol.VideoCodecSupported(protocol.VideoCodecVP9, usable):
		fallbackCodec = protocol.VideoCodecVP9
	case protocol.VideoCodecSupported(protocol.VideoCodecVP8, usable):
		fallbackCodec = protocol.VideoCodecVP8
	default:
		return chosen
	}
	if av1EncodingSustainable(av1Encoder, width, height, fps, cpus, arch) {
		return chosen
	}
	return fallbackCodec
}

// autoVideoCodecForHostWithEncoders filters HEVC and H264 to require confirmed
// native hardware support before applying autoVideoCodecForHost.
func autoVideoCodecForHostWithEncoders(
	codecs []protocol.VideoCodec,
	encoders map[protocol.VideoCodec]string,
	width, height, fps, cpus int,
	arch string,
) protocol.VideoCodec {
	filtered := make([]protocol.VideoCodec, 0, len(codecs))
	for _, c := range codecs {
		if c == protocol.VideoCodecHEVC || c == protocol.VideoCodecH264 {
			enc := encoders[c]
			if enc == "" || isSoftwareVideoEncoder(enc) {
				continue
			}
		}
		filtered = append(filtered, c)
	}
	return autoVideoCodecForHost(filtered, encoders[protocol.VideoCodecAV1], width, height, fps, cpus, arch)
}

func svtAV1PresetForSpeed(speed string) int {
	if speed == encoderSpeedBalancedSCM {
		return 8
	}
	return 8 + encoderSpeedIndex(speed)
}

func svtAV1PresetForSpeedAndFPS(speed string, fps int) int {
	if speed == encoderSpeedBalancedSCM {
		return 8
	}
	if fps >= 60 {
		switch encoderSpeedIndex(speed) {
		case 0:
			return 8
		case 1:
			return 11
		default:
			return 12
		}
	}
	return svtAV1PresetForSpeed(speed)
}

func extractSVTAV1FPSFromParams(params string) int {
	for _, tok := range strings.Split(params, ":") {
		if strings.HasPrefix(tok, "fps-num=") {
			if v, err := strconv.Atoi(strings.TrimPrefix(tok, "fps-num=")); err == nil && v > 0 {
				return v
			}
		}
	}
	return 0
}

func stripSVTAV1Param(params, key string) string {
	prefix := key + "="
	parts := strings.Split(params, ":")
	kept := parts[:0]
	for _, tok := range parts {
		if strings.HasPrefix(tok, prefix) {
			continue
		}
		kept = append(kept, tok)
	}
	return strings.Join(kept, ":")
}

func rewriteSVTAV1MotionParams(params string, motion bool) string {
	if motion {
		params = strings.ReplaceAll(params, "scm=2", "scm=0")
		params = strings.ReplaceAll(params, "tile-columns=1", "tile-columns=2")
		return params
	}
	params = strings.ReplaceAll(params, "scm=0", "scm=2")
	params = strings.ReplaceAll(params, "tile-columns=3", "tile-columns=1")
	params = strings.ReplaceAll(params, "tile-columns=2", "tile-columns=1")
	params = strings.ReplaceAll(params, "tile-rows=2", "tile-rows=1")
	params = stripSVTAV1Param(params, "lp")
	return params
}

// shouldSwitchSVTAV1ToVP9OnStepDown reports whether stepping libsvtav1 down to
// nextSpeed would cross into preset >= 9 (which disables SVT-AV1 screen-content
// tools, losing ~8 dB of desktop text clarity) and should instead fall back to
// low-latency libvpx-vp9 when the controller requested auto codec selection.
func shouldSwitchSVTAV1ToVP9OnStepDown(
	requestedCodec protocol.VideoCodec,
	encoder, nextSpeed string,
	codecs []protocol.VideoCodec,
) bool {
	if requestedCodec != protocol.VideoCodecAuto && requestedCodec != "" {
		return false
	}
	if encoder != "libsvtav1" {
		return false
	}
	if svtAV1PresetForSpeed(nextSpeed) < 9 {
		return false
	}
	return protocol.VideoCodecSupported(protocol.VideoCodecVP9, codecs)
}

// vp9CPUUsedForSpeed: FFmpeg's libvpx-vp9 accepts cpu-used -8..8 and the
// balanced default is already the fastest realtime level, so "fast" == 8.
func vp9CPUUsedForSpeed(speed string) int {
	return min(8, 7+encoderSpeedIndex(speed))
}

func vp8CPUUsedForSpeed(speed string) int {
	return 8 + 2*encoderSpeedIndex(speed)
}

// applyEncoderSpeed rewrites the speed knob in already-built FFmpeg encoder
// arguments (built at the "balanced" defaults: SVT-AV1 -preset 9 or 11 in
// Gaming/Motion mode, libvpx-vp9 -cpu-used 8, libvpx -cpu-used 10). Only when
// args were built in Gaming/Motion mode (scm=0 and fps >= 60) does libsvtav1
// Balanced/Fast unlock preset 11/12 with scm=0:tile-columns=2:tile-rows=1;
// SharpText (scm=2) and <60 fps streams preserve L-069/L-073 presets 8/9/10 and
// scm=2. Other encoders are returned unchanged.
func applyEncoderSpeed(args []string, encoder, speed string) []string {
	if !encoderHasSpeedLevels(encoder) || speed == "" {
		return args
	}
	out := append([]string(nil), args...)
	if encoder == "libsvtav1" {
		fps := 0
		motionGaming := false
		for i := 0; i+1 < len(out); i++ {
			if out[i] == "-svtav1-params" {
				fps = extractSVTAV1FPSFromParams(out[i+1])
				motionGaming = strings.Contains(out[i+1], "scm=0") && fps >= 60
				break
			}
		}
		return rewriteSVTAV1EncoderSpeed(out, speed, fps, motionGaming)
	}
	flag, value := "", 0
	switch encoder {
	case "libvpx-vp9":
		flag, value = "-cpu-used", vp9CPUUsedForSpeed(speed)
	case "libvpx":
		flag, value = "-cpu-used", vp8CPUUsedForSpeed(speed)
	}
	for i := 0; i+1 < len(out); i++ {
		if out[i] == flag {
			out[i+1] = strconv.Itoa(value)
		}
	}
	return out
}

func applyEncoderSpeedForMode(args []string, encoder, speed string, sharpText444 bool, fps int) []string {
	if !encoderHasSpeedLevels(encoder) || speed == "" {
		return args
	}
	if encoder != "libsvtav1" {
		return applyEncoderSpeed(args, encoder, speed)
	}
	out := append([]string(nil), args...)
	return rewriteSVTAV1EncoderSpeed(out, speed, fps, isMotionGamingMode(sharpText444, fps))
}

func extractVideoWidthFromArgs(args []string) int {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-video_size" {
			if wStr, _, ok := strings.Cut(args[i+1], "x"); ok {
				if w, err := strconv.Atoi(wStr); err == nil && w > 0 {
					return w
				}
			}
		}
	}
	return 0
}

func rewriteSVTAV1EncoderSpeed(out []string, speed string, fps int, motionGaming bool) []string {
	preset := svtAV1PresetForSpeed(speed)
	if motionGaming {
		preset = svtAV1PresetForSpeedAndFPS(speed, fps)
	}
	hasHighResTiles := false
	for i := 0; i+1 < len(out); i++ {
		if out[i] == "-svtav1-params" {
			hasHighResTiles = strings.Contains(out[i+1], "tile-columns=3") || strings.Contains(out[i+1], "tile-rows=2")
			break
		}
	}
	if motionGaming && speed == protocol.EncoderSpeedFast && hasHighResTiles {
		// At >= 2K, Fast mode serves sustained non-scroll 3D/game/video load
		// where preset 13 strictly outperforms preset 12 (+16% FPS, lower CPU,
		// virtually identical Y-PSNR).
		preset = 13
	}
	useMotionParams := motionGaming && preset >= 11
	keepSCMWithTiles := speed == encoderSpeedBalancedSCM
	for i := 0; i+1 < len(out); i++ {
		switch out[i] {
		case "-preset":
			out[i+1] = strconv.Itoa(preset)
		case "-svtav1-params":
			if keepSCMWithTiles {
				params := strings.ReplaceAll(out[i+1], "scm=0", "scm=2")
				params = strings.ReplaceAll(params, "tile-columns=1", "tile-columns=2")
				out[i+1] = params
			} else {
				out[i+1] = rewriteSVTAV1MotionParams(out[i+1], useMotionParams)
			}
		}
	}
	return out
}

func (s *liveSession) activeEncoderSpeed(encoder string, settings protocol.VideoSettings, width, height, fps int) string {
	return s.activeEncoderSpeedWithChroma(encoder, settings, width, height, fps, false)
}

func (s *liveSession) activeEncoderSpeedWithChroma(encoder string, settings protocol.VideoSettings, width, height, fps int, chroma444 bool) string {
	if !encoderHasSpeedLevels(encoder) {
		return ""
	}
	downgrades := 0
	if s != nil {
		downgrades = int(s.encoderSpeedDowngrades.Load())
	}
	if encoder == "libsvtav1" {
		return resolveSVTAV1AutoSpeedForHost(settings.EncoderSpeed, width, height, fps, downgrades, runtime.NumCPU(), runtime.GOARCH, chroma444)
	}
	return resolveEncoderSpeedForHostWithChroma(settings.EncoderSpeed, width, height, fps, downgrades, runtime.NumCPU(), runtime.GOARCH, chroma444)
}

// canAutoStepDownEncoderSpeed reports whether runtime FPS monitoring is valid
// and has a faster level available to step down to. Sparse/wallclock encoders
// (libvpx) intentionally deliver fewer frames on static screens unless fed by
// a steady nominal-FPS native raw-pipe backend.
func canAutoStepDownEncoderSpeed(requested, encoder, activeSpeed string) bool {
	return canAutoStepDownEncoderSpeedForBackend(requested, encoder, activeSpeed, "")
}

func encoderSpeedParamValue(encoder, speed string) (int, bool) {
	switch encoder {
	case "libsvtav1":
		return svtAV1PresetForSpeed(speed), true
	case "libvpx-vp9":
		return vp9CPUUsedForSpeed(speed), true
	case "libvpx":
		return vp8CPUUsedForSpeed(speed), true
	default:
		return 0, false
	}
}

func canAutoStepDownEncoderSpeedForBackend(requested, encoder, activeSpeed, captureBackend string) bool {
	if protocol.NormalizeEncoderSpeed(requested) != "" {
		return false
	}
	if !encoderHasSpeedLevels(encoder) {
		return false
	}
	// Wayland PipeWire keepalive-time=500 delivers sparse (~2fps) idle frames,
	// so FPS-based throughput monitoring would falsely kill software AV1/VP9.
	if captureBackend == "wayland-pipewire" {
		return false
	}
	steadyNativePipe := captureBackend == "dxgi" || captureBackend == "dxgi-nv12" || captureBackend == "dxgi-yuv420p" || captureBackend == "gdi-nv12" || captureBackend == "gdi-yuv420p" || captureBackend == "sck" || captureBackend == "cgdisplay"
	if encoderRateControlUsesWallclock(encoder) && !steadyNativePipe {
		return false
	}
	if activeSpeed == "" || activeSpeed == protocol.EncoderSpeedFast {
		return false
	}
	if activeSpeed == encoderSpeedBalancedSCM && encoder == "libsvtav1" {
		return true
	}
	idx := encoderSpeedIndex(activeSpeed)
	if idx+1 >= len(encoderSpeedOrder) {
		return false
	}
	// Only step down when the next speed level actually changes the effective
	// encoder knob (e.g. libvpx-vp9 balanced=8 and fast=8 are identical).
	curParam, okCur := encoderSpeedParamValue(encoder, activeSpeed)
	nextParam, okNext := encoderSpeedParamValue(encoder, encoderSpeedOrder[idx+1])
	return okCur && okNext && nextParam != curParam
}

// canAutoStepDownEncoderSpeedForStream extends canAutoStepDownEncoderSpeedForBackend
// by verifying that incrementing auto downgrades actually transitions to a
// different speed tier for the current resolution/FPS/host CPU (for example,
// high-res >=2K60 libsvtav1 stays pinned at Balanced on >=6-CPU hosts so
// throughput drops never cause a no-op reconfigure or preset-13 scroll regression).
func canAutoStepDownEncoderSpeedForStream(
	requested, encoder, activeSpeed, captureBackend string,
	width, height, fps, downgrades, cpus int,
	arch string,
	chroma444 bool,
) bool {
	if !canAutoStepDownEncoderSpeedForBackend(requested, encoder, activeSpeed, captureBackend) {
		return false
	}
	nextDowngrades := downgrades + 1
	maxDown := maxEncoderSpeedDowngradesForEncoder(encoder)
	if nextDowngrades > maxDown {
		nextDowngrades = maxDown
	}
	var nextSpeed string
	if encoder == "libsvtav1" {
		nextSpeed = resolveSVTAV1AutoSpeedForHost(requested, width, height, fps, nextDowngrades, cpus, arch, chroma444)
	} else {
		nextSpeed = resolveEncoderSpeedForHostWithChroma(requested, width, height, fps, nextDowngrades, cpus, arch, chroma444)
	}
	return nextSpeed != "" && nextSpeed != activeSpeed
}

const (
	encoderThroughputWarmup     = 3 * time.Second
	encoderThroughputWindow     = 3 * time.Second
	encoderThroughputStrikeStep = 2
	encoderThroughputStrikes    = 4
	encoderThroughputMinPct     = 88
	maxEncoderSpeedDowngrades   = 2
)

// encoderThroughputTracker watches the encoded frame count of a constant-rate
// software encoder run and signals a step-down when sustained or recurring
// slow windows accumulate enough strikes (+2 per slow window, -1 decay per
// healthy window, threshold 4: 2 consecutive slow windows still trigger, while
// a brief idle pause between mouse-move bursts decays instead of wiping).
type encoderThroughputTracker struct {
	targetFPS         int
	firstAt           time.Time
	windowStart       time.Time
	windowBase        uint64
	windowBaseBlocked time.Duration
	slowStrikes       int
}

func newEncoderThroughputTracker(targetFPS int) *encoderThroughputTracker {
	return &encoderThroughputTracker{targetFPS: max(targetFPS, 1)}
}

func (t *encoderThroughputTracker) observe(now time.Time, totalFrames uint64) bool {
	return t.observeWithBackpressure(now, totalFrames, 0)
}

// observeWithBackpressure adjusts the window measurement for cumulative time
// spent blocked on rtpSendQueue <- packets so narrow-TURN pacer backpressure
// does not masquerade as CPU encoder starvation and falsely downgrade AV1.
func (t *encoderThroughputTracker) observeWithBackpressure(now time.Time, totalFrames uint64, totalBlocked time.Duration) bool {
	if totalFrames == 0 {
		return false
	}
	if t.firstAt.IsZero() {
		t.firstAt = now
		return false
	}
	if now.Sub(t.firstAt) < encoderThroughputWarmup {
		return false
	}
	if t.windowStart.IsZero() {
		t.windowStart = now
		t.windowBase = totalFrames
		t.windowBaseBlocked = totalBlocked
		return false
	}
	elapsed := now.Sub(t.windowStart)
	if elapsed < encoderThroughputWindow {
		return false
	}
	produced := float64(totalFrames - t.windowBase)
	windowBlocked := totalBlocked - t.windowBaseBlocked
	if windowBlocked < 0 {
		windowBlocked = 0
	}
	t.windowStart = now
	t.windowBase = totalFrames
	t.windowBaseBlocked = totalBlocked

	unblocked := elapsed - windowBlocked
	if unblocked < time.Second {
		// Reader was mostly blocked waiting on downstream RTP pacing; suppress
		// slow-encoder strikes for this window.
		return false
	}
	actualFPS := produced / unblocked.Seconds()
	minFPS := float64(t.targetFPS*encoderThroughputMinPct) / 100.0
	if actualFPS < minFPS {
		t.slowStrikes += encoderThroughputStrikeStep
		if t.slowStrikes >= encoderThroughputStrikes {
			t.slowStrikes = 0
			return true
		}
		return false
	}
	if t.slowStrikes > 0 {
		t.slowStrikes--
	}
	return false
}
