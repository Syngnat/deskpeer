package agentapp

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"

	"syngnat.top/deskpeer/internal/protocol"
)

// effectiveVideoFPS returns the frame rate the encoder is configured for.
// refreshHz is the captured monitor's refresh rate: DXGI desktop duplication
// and ScreenCaptureKit never deliver more distinct frames than the display
// composites, so requesting 90/120 fps on a 60 Hz monitor only made the
// encoder budget each frame for 120 fps (halving per-frame quality) without
// any extra motion. Unknown (< 30) refresh rates are not clamped.
func effectiveVideoFPS(codec protocol.VideoCodec, requested, width, height int, relay bool, refreshHz int) int {
	return effectiveVideoFPSWithRelayCap(codec, requested, width, height, relay, refreshHz, 0)
}

func snapMonitorRefreshRate(refreshHz int) int {
	switch refreshHz {
	case 59:
		return 60
	case 74:
		return 75
	case 99:
		return 100
	case 119:
		return 120
	case 143:
		return 144
	case 164:
		return 165
	case 179:
		return 180
	case 239:
		return 240
	case 299:
		return 300
	case 359:
		return 360
	case 479:
		return 480
	default:
		return refreshHz
	}
}

func effectiveVideoFPSWithRelayCap(codec protocol.VideoCodec, requested, width, height int, relay bool, refreshHz, relayNodeMaxKbps int) int {
	if requested <= 0 {
		requested = 60
	}
	refreshHz = snapMonitorRefreshRate(refreshHz)
	maxFPS := 120
	if relay {
		capBps := effectiveRelayCapBps(relayNodeMaxKbps)
		if capBps < 16_000_000 {
			maxFPS = min(maxFPS, 60)
		}
	}
	if refreshHz >= 30 && refreshHz < maxFPS {
		maxFPS = refreshHz
	}
	if requested > maxFPS {
		return maxFPS
	}
	return requested
}

const lockedDarwinCaptureMaxFPS = 30

// lockedDarwinCaptureFPS caps fresh lock-screen frames. Because
// LockedDisplayStream captures and converts to YUV420P asynchronously on a
// dedicated goroutine, fast Macs sustain 30 fresh fps while slower Macs never
// stall the encoder pump's nominal-FPS cadence.
func lockedDarwinCaptureFPS(requested int) int {
	if requested <= 0 {
		return lockedDarwinCaptureMaxFPS
	}
	return min(requested, lockedDarwinCaptureMaxFPS)
}

// shouldUseLockedDarwinCapture selects the lock-screen-safe capture path unless
// the operator explicitly forced ScreenCaptureKit or AVFoundation.
func shouldUseLockedDarwinCapture(screenLocked bool, backendEnv string) bool {
	if !screenLocked {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(backendEnv)) {
	case "avfoundation", "sck":
		return false
	default:
		return true
	}
}

func shouldTryLockedDarwinCapture(screenLocked bool, backendEnv string, allowNativeCapture bool) bool {
	return allowNativeCapture && shouldUseLockedDarwinCapture(screenLocked, backendEnv)
}

const (
	minVideoBitrateScale  = 2
	minVideoBitrateBps    = 500_000
	maxP2PVideoBitrateBps = 100_000_000
	// Default TURN server capacity is 4 Mbps (coturn max-bps=400000 = 3.2 Mbps
	// per session); keep auto video at 2.304 Mbps (72% of 3.2 Mbps) so +5%
	// CBR overshoot plus ~10-12% RTP/SRTP/TURN/UDP framing and control/audio
	// headroom stay cleanly below the 94% pacer ceiling (3.008 Mbps) without
	// saturating rtpSendQueue or triggering coturn policer drops.
	relayDefaultVideoBitrateBps = 2_304_000
	maxRelayVideoBitrateBps     = 3_200_000
	relayFileVideoBitrateBps    = 1_800_000
	// narrowTurnEncoderBitrateCeiling matches tight TURN (<= 6 Mbps, whose
	// explicit 80% video cap is 4.8 Mbps) while keeping P2P defaults (>= 5M)
	// on high-bitrate settings.
	narrowTurnEncoderBitrateCeiling = 4_800_000
)

func relayMaxVideoBitrateBps() int {
	raw := strings.TrimSpace(os.Getenv("DESKPEER_RELAY_MAX_BITRATE_KBPS"))
	if raw == "" {
		return maxRelayVideoBitrateBps
	}
	kbps, err := strconv.Atoi(raw)
	if err != nil || kbps < 1_000 || kbps > 1_000_000 {
		return maxRelayVideoBitrateBps
	}
	return min(kbps*1000, maxP2PVideoBitrateBps)
}

// effectiveRelayCapBps returns the usable video bitrate ceiling for the active
// TURN node. High-bandwidth TURN nodes (e.g. 200 Mbps or 1 Gbps) scale smoothly
// up to maxP2PVideoBitrateBps (100 Mbps), while low-bandwidth nodes (e.g. 3 Mbps
// or 4 Mbps) stay tightly bounded to avoid policer tail drops.
func effectiveRelayCapBps(relayNodeMaxKbps int) int {
	envRaw := strings.TrimSpace(os.Getenv("DESKPEER_RELAY_MAX_BITRATE_KBPS"))
	envCap := relayMaxVideoBitrateBps()
	if relayNodeMaxKbps >= 1_000 && relayNodeMaxKbps <= 1_000_000 {
		nodeCap := min(relayNodeMaxKbps*1000, maxP2PVideoBitrateBps)
		if envRaw != "" && envCap < nodeCap {
			return envCap
		}
		return nodeCap
	}
	return envCap
}

func relayFileTransferCapBps(relayCapBps int) int {
	return min(4_000_000, max(minVideoBitrateBps, relayCapBps*9/16))
}

func scaledVideoBitrate(base, scale int) int {
	if scale <= 0 || scale > 100 {
		scale = 100
	}
	if scale < minVideoBitrateScale {
		scale = minVideoBitrateScale
	}
	scaled := base * scale / 100
	if base >= minVideoBitrateBps && scaled < minVideoBitrateBps {
		return minVideoBitrateBps
	}
	return scaled
}

// minVideoBitrateScaleForBase returns the lowest ABR percentage scale that
// stays at or above minVideoBitrateBps for baseBps. Clamping ABR scale and
// congestion ceiling to this floor prevents narrow-TURN streams from collapsing
// deep below the floor (useless restarts + multi-minute recovery stalls).
func minVideoBitrateScaleForBase(baseBps int) int {
	if baseBps <= 0 {
		return minVideoBitrateScale
	}
	if baseBps <= minVideoBitrateBps {
		return 100
	}
	minScale := (minVideoBitrateBps*100 + baseBps - 1) / baseBps
	return max(minVideoBitrateScale, min(100, minScale))
}

func effectiveVideoBitrate(width, height int, relay, fileActive bool, scale, maxBitrateKbps int) int {
	return effectiveVideoBitrateForFPS(width, height, 60, relay, fileActive, scale, maxBitrateKbps)
}

func isSoftwareVideoEncoder(encoder string) bool {
	switch encoder {
	case "libvpx-vp9", "libvpx", "libsvtav1", "libaom-av1":
		return true
	default:
		return false
	}
}

func isVAAPIEncoder(encoder string) bool {
	return encoder == "av1_vaapi"
}

func vaapiRenderDevice() string {
	if dev := strings.TrimSpace(os.Getenv("DESKPEER_VAAPI_DEVICE")); dev != "" {
		return dev
	}
	return "/dev/dri/renderD128"
}

func encoderSupportsHEVC444(encoder string) bool {
	switch encoder {
	case "nvenc-d3d11", "videotoolbox", "vaapi":
		return true
	default:
		return false
	}
}

func isMotionGamingMode(sharpText444 bool, fps int) bool {
	return !sharpText444 && fps >= 60
}

// videoQualityCeilingBps is the highest useful target for a stream: roughly
// 0.3 bit per pixel per frame on hardware encoders, which is already visually
// lossless for desktop content with AV1/VP9. A user "bitrate cap" above this
// used to be treated as the CBR target (e.g. 100 Mbps for 1080p60), which
// saturated home uplinks, produced 75–89% RTCP loss, PLI storms and repeated
// encoder restarts, and the adaptive controller then crushed the stream to ~2%.
func videoQualityCeilingBps(width, height, fps int) int {
	return videoQualityCeilingBpsForEncoder(width, height, fps, "", false)
}

// videoQualityCeilingBpsForEncoder separates hardware encoders (0.30 bpp) from
// CPU software encoders (0.20 bpp: <= 24.9 Mbps @ 1080p60, <= 44.2 Mbps @
// 1440p60), CPU libsvtav1 above 1080p (<= 24 Mbps @ 1440p60, <= 28 Mbps @
// 1440p90, <= 32 Mbps @ 1440p120, <= 36 Mbps @ 4K60; sub-linear above 60 fps
// because higher frame rates have smaller inter-frame deltas and linear scaling
// blasted 36-48 Mbps keyframes into residential WAN uplinks), and CPU
// libvpx-vp9 SharpText 4:4:4 (<= 24 Mbps @ 1080p60, <= 32 Mbps @ 1440p60).
// Without this separation, a user's 100 Mbps cap forced 44.2-99.5 Mbps CBR on
// CPU 2K/4K SVT-AV1 and 66.4 Mbps on CPU 1440p60 VP9 4:4:4, collapsing drag FPS.
func videoQualityCeilingBpsForEncoder(width, height, fps int, encoder string, chroma444 bool) int {
	fps = max(fps, 1)
	if isSoftwareVideoEncoder(encoder) {
		ceiling20 := int(int64(width) * int64(height) * int64(fps) * 20 / 100)
		ceiling := min(maxP2PVideoBitrateBps, max(ceiling20, videoBitrateForFPS(width, height, fps, false, false)))
		if encoder == "libsvtav1" {
			pixels := int64(width) * int64(height)
			var baseAt60 int64
			switch {
			case pixels > 2560*1440:
				baseAt60 = 36_000_000
			case pixels > 1920*1080:
				baseAt60 = 24_000_000
			}
			if baseAt60 > 0 {
				var capSVT int
				if fps <= 60 {
					capSVT = int(baseAt60 * int64(fps) / 60)
				} else {
					capSVT = int(baseAt60 + baseAt60*int64(fps-60)/180)
				}
				capSVT = max(minVideoBitrateBps, capSVT)
				return min(ceiling, capSVT)
			}
		}
		if chroma444 && encoder == "libvpx-vp9" {
			pixels := int64(width) * int64(height)
			baseAt60 := int64(24_000_000)
			switch {
			case pixels > 2560*1440:
				baseAt60 = 48_000_000
			case pixels > 1920*1080:
				baseAt60 = 32_000_000
			}
			cap444 := max(minVideoBitrateBps, int(baseAt60*int64(fps)/60))
			return min(ceiling, cap444)
		}
		return ceiling
	}
	ceiling := int(int64(width) * int64(height) * int64(fps) * 3 / 10)
	return min(maxP2PVideoBitrateBps, max(ceiling, videoBitrateForFPS(width, height, fps, false, false)))
}

func effectiveVideoBitrateForFPS(width, height, fps int, relay, fileActive bool, scale, maxBitrateKbps int) int {
	return effectiveVideoBitrateForFPSWithRelayCap(width, height, fps, relay, fileActive, scale, maxBitrateKbps, 0)
}

func effectiveVideoBitrateForFPSWithRelayCap(width, height, fps int, relay, fileActive bool, scale, maxBitrateKbps, relayNodeMaxKbps int) int {
	return effectiveVideoBitrateForEncoderWithRelayCap(width, height, fps, "", false, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps)
}

func effectiveVideoBitrateForEncoderWithRelayCap(width, height, fps int, encoder string, chroma444, relay, fileActive bool, scale, maxBitrateKbps, relayNodeMaxKbps int) int {
	if relay {
		relayCapBps := effectiveRelayCapBps(relayNodeMaxKbps)
		fileCapBps := relayFileTransferCapBps(relayCapBps)
		var targetBps int
		if maxBitrateKbps <= 0 {
			p2pAutoBps := videoBitrateForFPS(width, height, fps, false, false)
			var nodeAutoBps int
			switch {
			case relayCapBps <= 4_000_000:
				nodeAutoBps = max(minVideoBitrateBps, relayCapBps*72/100)
			case relayCapBps <= 6_000_000:
				nodeAutoBps = max(minVideoBitrateBps, relayCapBps*75/100)
			default:
				nodeAutoBps = max(minVideoBitrateBps, relayCapBps*7/8)
			}
			targetBps = min(p2pAutoBps, nodeAutoBps)
			if width > 0 && height > 0 && chroma444 && encoder == "libvpx-vp9" {
				targetBps = min(targetBps, videoQualityCeilingBpsForEncoder(width, height, fps, encoder, chroma444))
			}
		} else {
			explicitCapBps := relayCapBps
			if relayCapBps <= 6_000_000 {
				// Reserve 20% of tight TURN session bandwidth for +5% CBR
				// overshoot, ~10% RTP/SRTP/TURN/UDP framing, audio, control,
				// and RTCP so explicit user presets (e.g. 3 Mbps on a 3.2 Mbps
				// coturn node -> 2.56 Mbps) stay safely below the 94% wire
				// pacing ceiling without filling rtpSendQueue or hitting coturn.
				// Note: Desktop/Android/iOS integer-Mbps sliders intentionally
				// keep an 85% UI bound so 2.4 Mbps TURN retains a 2 Mbps slider
				// step (clamped harmlessly by 4% to 1.92 Mbps here) instead of
				// collapsing to 1 Mbps.
				explicitCapBps = max(minVideoBitrateBps, relayCapBps*80/100)
			}
			targetBps = min(maxBitrateKbps*1000, explicitCapBps)
			if width > 0 && height > 0 {
				targetBps = min(targetBps, videoQualityCeilingBpsForEncoder(width, height, fps, encoder, chroma444))
			}
			targetBps = max(minVideoBitrateBps, targetBps)
		}
		if fileActive && targetBps > fileCapBps {
			targetBps = fileCapBps
		}
		return scaledVideoBitrate(targetBps, scale)
	}
	if maxBitrateKbps <= 0 {
		targetBps := videoBitrateForFPS(width, height, fps, false, fileActive)
		if width > 0 && height > 0 && chroma444 && encoder == "libvpx-vp9" {
			targetBps = min(targetBps, videoQualityCeilingBpsForEncoder(width, height, fps, encoder, chroma444))
		}
		return scaledVideoBitrate(targetBps, scale)
	}
	targetBps := maxBitrateKbps * 1000
	if width > 0 && height > 0 {
		targetBps = min(targetBps, videoQualityCeilingBpsForEncoder(width, height, fps, encoder, chroma444))
	}
	targetBps = max(minVideoBitrateBps, min(targetBps, maxP2PVideoBitrateBps))
	if fileActive && targetBps > 4_000_000 {
		targetBps = 4_000_000
	}
	return scaledVideoBitrate(targetBps, scale)
}

func videoCapturePixelFormat(encoder string) string {
	return videoCapturePixelFormatWithChroma(encoder, false)
}

func videoCapturePixelFormatWithChroma(encoder string, chroma444 bool) string {
	if chroma444 && encoder == "libvpx-vp9" {
		return "yuv444p"
	}
	switch encoder {
	case "av1_qsv", "av1_mf", "av1_amf", "av1_vaapi":
		return "nv12"
	}
	return "yuv420p"
}

func effectiveChroma444(settings protocol.VideoSettings, codec protocol.VideoCodec, encoder string, relay bool) bool {
	return effectiveChroma444WithRelayCap(settings, codec, encoder, relay, 0)
}

func resolveAutoChroma444Codec(videoCodecs []protocol.VideoCodec, hevc444Negotiated bool, width, height, fps int) protocol.VideoCodec {
	if hevc444Negotiated && protocol.VideoCodecSupported(protocol.VideoCodecHEVC, videoCodecs) {
		return protocol.VideoCodecHEVC
	}
	// Never downgrade hardware HEVC to CPU software VP9 4:4:4 when HEVC 4:4:4
	// was not negotiated, and never auto-switch to software VP9 4:4:4 above
	// 1080p60 pixel rate (where 4K60 CPU VP9 4:4:4 collapses to ~13 fps).
	if protocol.VideoCodecSupported(protocol.VideoCodecHEVC, videoCodecs) {
		return protocol.VideoCodecAuto
	}
	const maxAutoSoftware444PixelRate = int64(1920) * 1080 * 60
	pixelRate := int64(max(width, 1)) * int64(max(height, 1)) * int64(max(fps, 1))
	if pixelRate <= maxAutoSoftware444PixelRate && protocol.VideoCodecSupported(protocol.VideoCodecVP9, videoCodecs) {
		return protocol.VideoCodecVP9
	}
	return protocol.VideoCodecAuto
}

// resolveRequestedVideoCodec honors explicit user codec requests whenever the
// host advertises the codec (including 2K and 4K AV1 via software SVT-AV1).
// Hardware-first fallback over software AV1 still applies to Auto mode via
// autoVideoCodecForHost.
func resolveRequestedVideoCodec(requested protocol.VideoCodec, videoCodecs []protocol.VideoCodec, av1Encoder string, width, height, fps, cpus int, arch string) protocol.VideoCodec {
	_, _, _, _, _, _, _ = videoCodecs, av1Encoder, width, height, fps, cpus, arch
	return requested
}

func effectiveChroma444WithRelayCap(settings protocol.VideoSettings, codec protocol.VideoCodec, encoder string, relay bool, relayNodeMaxKbps int) bool {
	if relay && effectiveRelayCapBps(relayNodeMaxKbps) < 12_000_000 {
		return false
	}
	if settings.ChromaSubsampling != protocol.ChromaSubsampling444 {
		return false
	}
	switch codec {
	case protocol.VideoCodecVP9:
		return encoder == "libvpx-vp9"
	case protocol.VideoCodecHEVC:
		return encoderSupportsHEVC444(encoder)
	default:
		return false
	}
}

func vpxQualityParams(encoder string, bitrate int) (qmin, qmax int) {
	return vpxQualityParamsForFPS(encoder, bitrate, 60)
}

// vpxQualityParamsForFPS tunes libvpx/libvpx-vp9 QP bounds. At high refresh
// rates (>= 90 fps), per-frame bit budgets are half of 60 fps; keeping qmax at
// 32 on 2K/4K 120fps VP9 4:4:4 prevents CBR from shedding bits during motion
// (measured 159 Mbps burst at 24 Mbps target -> saturates pacer & drops to 1fps).
// Raising qmax to 48 at >= 90 fps keeps static/normal text at qmin=6 while
// letting motion stay within CBR and boosting 2K 120fps 4:4:4 encode speed +57%.
func vpxQualityParamsForFPS(encoder string, bitrate, fps int) (qmin, qmax int) {
	if encoder == "libvpx" {
		switch {
		case bitrate >= 24_000_000:
			return 6, 38
		case bitrate >= 12_000_000:
			return 8, 42
		case bitrate <= narrowTurnEncoderBitrateCeiling:
			return 10, 63
		default:
			return 8, 46
		}
	}
	switch {
	case bitrate >= 24_000_000:
		qmin, qmax = 6, 32
	case bitrate >= 12_000_000:
		qmin, qmax = 8, 34
	case bitrate <= narrowTurnEncoderBitrateCeiling:
		qmin, qmax = 10, 60
	default:
		qmin, qmax = 8, 38
	}
	if fps >= 90 && qmax < 48 {
		qmax = 48
	}
	return qmin, qmax
}

func vpxOvershootParamsForEncoder(encoder string, bitrate int) (undershootPct, overshootPct int) {
	if bitrate <= narrowTurnEncoderBitrateCeiling {
		if encoder == "libvpx-vp9" {
			return 50, 5
		}
		return 15, 5
	}
	return 95, 15
}

func vpxMaxIntraRatePctForEncoder(encoder string, bitrate int) int {
	if bitrate <= narrowTurnEncoderBitrateCeiling {
		if encoder == "libvpx-vp9" {
			return 200
		}
		return 150
	}
	return 300
}

func vpxMaxIntraRatePct(bitrate int) int {
	return vpxMaxIntraRatePctForEncoder("libvpx", bitrate)
}

func vpxBufsize(bitrate int) int {
	return max(bitrate/2, 500_000)
}

func shouldEnableVP8DropThreshold(bitrate, fps int) bool {
	if bitrate <= 0 || bitrate > narrowTurnEncoderBitrateCeiling || bitrate < 2_000_000 {
		return false
	}
	// Below ~65 kbits/frame (e.g. 1080p60 at <= 3.9 Mbps or stepped-down
	// 746 Kbps), libvpx -drop-threshold 20 with a 250ms VBV drops 29%-93% of
	// frames after complex desktop keyframes and starves the controller into
	// 0 fps watchdog PLI storms. Keep strict frame-dropping only for narrow-TURN
	// 30fps streams with sufficient per-frame VBV headroom.
	return bitrate/max(fps, 1) >= 65_000
}

func vpxBufsizeForEncoder(encoder string, bitrate int) int {
	return vpxBufsizeForEncoderWithFPS(encoder, bitrate, 30)
}

func vpxBufsizeForEncoderWithFPS(encoder string, bitrate, fps int) int {
	switch encoder {
	case "av1_nvenc", "av1_qsv", "av1_mf", "av1_amf", "av1_vaapi":
		if bitrate <= narrowTurnEncoderBitrateCeiling {
			return max(bitrate/8, 250_000)
		}
		return max(bitrate/5, 500_000)
	}
	if bitrate <= narrowTurnEncoderBitrateCeiling {
		switch encoder {
		case "libvpx-vp9":
			// 125ms VBV prevents static-scene buffer stockpiling from bursting
			// drag motion into narrow-TURN rtpSendQueue.
			return max(bitrate/8, 250_000)
		case "libvpx":
			if shouldEnableVP8DropThreshold(bitrate, fps) {
				// 250ms VBV keeps VP8 -drop-threshold 20 smooth while bounding bursts.
				return max(bitrate/4, 250_000)
			}
		}
	}
	return vpxBufsize(bitrate)
}

func svtAV1Params(bitrate, fps int) string {
	return svtAV1ParamsForMode(bitrate, fps, false)
}

func svtAV1ParamsForMode(bitrate, fps int, motionGaming bool) string {
	return svtAV1ParamsForDimensions(0, bitrate, fps, motionGaming)
}

func svtAV1ParallelismParam(cpus int) string {
	switch {
	case cpus >= 8:
		return ":lp=6"
	case cpus >= 6:
		return ":lp=4"
	default:
		return ""
	}
}

func svtAV1ParamsForDimensions(width, bitrate, fps int, motionGaming bool) string {
	return svtAV1ParamsForDimensionsWithCPUs(width, bitrate, fps, motionGaming, runtime.NumCPU())
}

func svtAV1ParamsForDimensionsWithCPUs(width, bitrate, fps int, motionGaming bool, cpus int) string {
	bufSz, bufInit, bufOpt := 1000, 500, 650
	overshoot := 15
	maxQP := 46
	maxIntraPct := 300
	if bitrate <= narrowTurnEncoderBitrateCeiling {
		// 600ms VBV + max-qp=52 + max-intra-bitrate-pct=300 keeps the narrow-TURN
		// keyframe bounded to 3x the average rate (a 800% burst was a 21 dB
		// collapse fix for SD content, but on a 24 Mbps P2P tier it produced a
		// ~192 Mbps spike, real UDP loss, and a PLI restart loop).
		bufSz, bufInit, bufOpt = 600, 300, 400
		overshoot = 5
		maxQP = 52
		maxIntraPct = 300
	} else if bitrate >= 16_000_000 {
		// On high-bitrate P2P/wide-TURN streams (>= 16 Mbps), cap intra frames
		// at 200% instead of 300% so periodic and recovery keyframes do not
		// spike 72-108 Mbps into residential WAN uplinks (L-165).
		maxIntraPct = 200
	}
	scm := 2
	tileCols := 1
	tileRows := 1
	extraParams := ""
	if motionGaming {
		scm = 0
		tileCols = 2
		tileRows = 1
		if width >= 2048 {
			// 8x2 = 16 tall tiles at >= 2K keeps 12-16 thread CPUs busy while
			// cutting horizontal tile seams from 3 (4x4) down to 1, preventing
			// vertical-scroll motion-vector cuts (+17% FPS, -20% p95 latency,
			// +0.23 dB sharper on bundled SVT-AV1 v4.3.0; within AV1 Level
			// 4.0-5.3 MaxTileCols=8 and >= 256px / 4 superblocks per column).
			// Raise max-qp from 46 to 56 and scale SVT-AV1 parallelism by CPU
			// count (lp=6 on >=8 cores, lp=4 on 6-7 cores, default on <=4 cores)
			// so 4K60 heavy scrolling does not blow past CBR by 4-6x (163 -> 36
			// Mbps) or collapse to 30 fps while avoiding thread oversubscription
			// on small VMs and preserving 0.00 dB Y-PSNR on normal 4K text.
			tileCols = 3
			tileRows = 1
			if maxQP < 56 {
				maxQP = 56
			}
			extraParams = svtAV1ParallelismParam(cpus)
		}
	}
	return fmt.Sprintf(
		"rtc=1:rc=2:scm=%d:pred-struct=1:fast-decode=1:tile-columns=%d:tile-rows=%d:lookahead=0:sharpness=2:buf-sz=%d:buf-initial-sz=%d:buf-optimal-sz=%d:undershoot-pct=95:overshoot-pct=%d:max-qp=%d:max-intra-bitrate-pct=%d:color-primaries=1:transfer-characteristics=1:matrix-coefficients=1:color-range=0:fps-num=%d:fps-denom=1%s",
		scm, tileCols, tileRows, bufSz, bufInit, bufOpt, overshoot, maxQP, maxIntraPct, max(fps, 1), extraParams,
	)
}

func videoScaleFilter(srcWidth, srcHeight, width, height int, inputPixelFormat, targetPixFmt string) string {
	return videoScaleFilterForEncoder(srcWidth, srcHeight, width, height, inputPixelFormat, targetPixFmt, "")
}

func videoScaleFilterForEncoder(srcWidth, srcHeight, width, height int, inputPixelFormat, targetPixFmt, encoder string) string {
	// 1:1 same-size pixel conversion:
	// - RGB -> YUV420P/NV12 uses bilinear+full_chroma_inp+accurate_rnd so 1px
	//   colored text edges avoid nearest/fast_bilinear chroma bleed and rounding error.
	// - SharpText yuv444p keeps bilinear (bit-exact with lower CPU overhead).
	// - Same-size YUV -> YUV (e.g. NV12 -> YUV420P) uses fast_bilinear (zero chroma resample).
	// Cross-resolution scaling uses lanczos+accurate_rnd for crisp downscaled UI text.
	// VP8 (libvpx) specifies BT.601 (bt470bg) YCbCr; AV1 and VP9 use BT.709.
	outMatrix := "bt709"
	if encoder == "libvpx" {
		outMatrix = "bt470bg"
	}
	inMatrix := ""
	switch inputPixelFormat {
	case "nv12":
		inMatrix = outMatrix
	case "yuv420p", "yuv444p":
		inMatrix = "bt709"
	}
	sameSizeFlags := "fast_bilinear"
	if targetPixFmt == "yuv444p" {
		sameSizeFlags = "bilinear"
	} else if inMatrix == "" && (targetPixFmt == "yuv420p" || targetPixFmt == "nv12") {
		sameSizeFlags = "bilinear+full_chroma_inp+accurate_rnd"
	}
	scaleFlags := "lanczos+accurate_rnd"
	var vf string
	if srcWidth == width && srcHeight == height {
		if inputPixelFormat == targetPixFmt && (inMatrix == "" || inMatrix == outMatrix) {
			vf = "format=" + targetPixFmt
		} else if inMatrix != "" {
			vf = fmt.Sprintf("scale=flags=%s:in_color_matrix=%s:out_color_matrix=%s,format=%s", sameSizeFlags, inMatrix, outMatrix, targetPixFmt)
		} else {
			vf = fmt.Sprintf("scale=flags=%s:out_color_matrix=%s,format=%s", sameSizeFlags, outMatrix, targetPixFmt)
		}
	} else if inMatrix != "" {
		vf = fmt.Sprintf("scale=%d:%d:flags=%s:in_color_matrix=%s:out_color_matrix=%s,format=%s", width, height, scaleFlags, inMatrix, outMatrix, targetPixFmt)
	} else {
		vf = fmt.Sprintf("scale=%d:%d:flags=%s:out_color_matrix=%s,format=%s", width, height, scaleFlags, outMatrix, targetPixFmt)
	}
	if isVAAPIEncoder(encoder) {
		vf += ",hwupload"
	}
	return vf
}

func videoBitrate(width, height int, relay, fileActive bool) int {
	return videoBitrateForFPS(width, height, 60, relay, fileActive)
}

func videoBitrateForFPS(width, height, fps int, relay, fileActive bool) int {
	bitrate := 0
	if relay {
		bitrate = min(relayDefaultVideoBitrateBps, relayMaxVideoBitrateBps())
	} else {
		pixels := width * height
		switch {
		case pixels >= 3840*2160:
			bitrate = 28_000_000
		case pixels >= 2560*1440:
			bitrate = 16_000_000
		case pixels >= 1920*1080:
			bitrate = 12_000_000
		case pixels >= 1280*720:
			bitrate = 8_000_000
		default:
			bitrate = 5_000_000
		}
		if fps >= 90 {
			bitrate = min(bitrate*13/10, maxP2PVideoBitrateBps)
		}
	}
	if fileActive {
		if relay && bitrate > relayFileVideoBitrateBps {
			return relayFileVideoBitrateBps
		}
		if !relay && bitrate > 4_000_000 {
			return 4_000_000
		}
	}
	return bitrate
}

func encoderThreads() int {
	cpus := runtime.NumCPU()
	threads := cpus - 1
	if cpus >= 12 {
		threads = cpus * 3 / 4
	}
	if threads < 2 {
		return 2
	}
	if threads > 12 {
		return 12
	}
	return threads
}

func videoCaptureFPSArgs(encoder string, fps int) []string {
	_ = fps
	if encoder == "libsvtav1" {
		// Pass captured frames through 1:1 without CFR frame duplication while
		// SVT-AV1 receives its explicit nominal rate via fps-num/fps-denom in
		// -svtav1-params. Using -fps_mode cfr -r <fps> on capture backends
		// (gdigrab/avfoundation/x11grab or raw pipes) causes FFmpeg to synthesize
		// exponential duplicate frames whenever capture or CPU encoding is slower
		// than <fps>, collapsing effective FPS and inflating frame size spikes.
		return []string{"-fps_mode", "passthrough"}
	}
	return []string{"-fps_mode", "vfr"}
}

func videoEncoderArgs(codec protocol.VideoCodec, encoder string, bitrate, fps int) []string {
	return videoEncoderArgsWithDimensions(codec, encoder, 0, bitrate, fps, false)
}

func videoEncoderArgsWithChroma(codec protocol.VideoCodec, encoder string, bitrate, fps int, chroma444 bool) []string {
	return videoEncoderArgsWithDimensions(codec, encoder, 0, bitrate, fps, chroma444)
}

func periodicKeyframeInterval(encoder string, fps int, narrowTurn bool) int {
	if !narrowTurn && isSoftwareVideoEncoder(encoder) {
		return min(max(fps*5, 150), 600)
	}
	return min(max(fps*20, 600), 2400)
}

// videoEncoderArgsWithDimensions builds FFmpeg encoder arguments strictly for
// royalty-free codecs (AV1 / VP9 / VP8 -> IVF). Under Route B, H.264 and HEVC
// execute exclusively via internal/media native OS/GPU APIs and are refused here.
func videoEncoderArgsWithDimensions(codec protocol.VideoCodec, encoder string, width, bitrate, fps int, chroma444 bool) []string {
	return videoEncoderArgsWithTransport(codec, encoder, width, bitrate, fps, chroma444, bitrate <= narrowTurnEncoderBitrateCeiling)
}

// videoEncoderArgsWithTransport builds FFmpeg encoder arguments with explicit
// transport awareness so P2P/wide-TURN software streams keep a 5s periodic GOP
// even when ABR steps bitrate below narrowTurnEncoderBitrateCeiling (<= 4.8 Mbps),
// avoiding 14-20s 0 fps dead zones inside the 20s software restart cooldown.
func videoEncoderArgsWithTransport(codec protocol.VideoCodec, encoder string, width, bitrate, fps int, chroma444, narrowTurn bool) []string {
	if codec == protocol.VideoCodecHEVC || codec == protocol.VideoCodecH264 || isProhibitedFFmpegEncoder(encoder) {
		return nil
	}
	// Use a 5s periodic GOP on P2P / wide TURN for all software encoders
	// (libvpx-vp9, libvpx, libsvtav1, libaom-av1) because they cannot issue
	// in-place ForceIDR and are gated by a 20s PLI restart cooldown. Keep 20s
	// periodic GOP on narrow TURN relays to prevent keyframe blur breathing.
	keyframe := periodicKeyframeInterval(encoder, fps, narrowTurn)
	threads := strconv.Itoa(encoderThreads())
	args := []string{"-c:v", encoder}
	strictCBR := false
	cappedCBR := false
	switch encoder {
	case "libvpx-vp9":
		strictCBR = true
		qmin, qmax := vpxQualityParamsForFPS(encoder, bitrate, fps)
		undershoot, overshoot := vpxOvershootParamsForEncoder(encoder, bitrate)
		profile := "0"
		pixFmt := "yuv420p"
		if chroma444 {
			profile = "1"
			pixFmt = "yuv444p"
		}
		tileCols := "2"
		if width >= 2048 {
			tileCols = "3"
		}
		tuneContent := "default"
		if chroma444 && fps > 0 && fps < 60 {
			tuneContent = "screen"
		}
		args = append(args,
			"-profile:v", profile,
			"-pix_fmt", pixFmt,
			"-deadline", "realtime",
			"-cpu-used", "8",
			"-qmin", strconv.Itoa(qmin),
			"-qmax", strconv.Itoa(qmax),
			"-undershoot-pct", strconv.Itoa(undershoot),
			"-overshoot-pct", strconv.Itoa(overshoot),
			"-max-intra-rate", strconv.Itoa(vpxMaxIntraRatePctForEncoder(encoder, bitrate)),
			"-static-thresh", "1",
			"-tile-columns", tileCols,
			"-threads", threads,
			"-row-mt", "1",
			"-lag-in-frames", "0",
			"-tune-content", tuneContent,
			"-sharpness", "2",
		)
		if !chroma444 {
			// -aq-mode 3 speeds up 4:2:0 (+22-40%) while keeping CBR tight,
			// but on profile=1 (4:4:4) it inflates CBR overshoot and cuts
			// scroll throughput; -sharpness 2 alone improves 4:4:4 edge
			// clarity (+0.6..+0.7 dB) without slowing down encoding.
			args = append(args, "-aq-mode", "3")
		}
	case "libvpx":
		strictCBR = true
		qmin, qmax := vpxQualityParams(encoder, bitrate)
		undershoot, overshoot := vpxOvershootParamsForEncoder(encoder, bitrate)
		args = append(args,
			"-pix_fmt", "yuv420p",
			"-deadline", "realtime",
			"-cpu-used", "10",
			"-slices", "4",
			"-qmin", strconv.Itoa(qmin),
			"-qmax", strconv.Itoa(qmax),
			"-undershoot-pct", strconv.Itoa(undershoot),
			"-overshoot-pct", strconv.Itoa(overshoot),
			"-max-intra-rate", strconv.Itoa(vpxMaxIntraRatePctForEncoder(encoder, bitrate)),
			"-screen-content-mode", "1",
			"-threads", threads,
			"-lag-in-frames", "0",
			"-auto-alt-ref", "0",
			"-static-thresh", "1",
		)
		if shouldEnableVP8DropThreshold(bitrate, fps) {
			// Enforce strict CBR on narrow-TURN 30 fps scrolling without starving
			// 60 fps or sub-2 Mbps streams into 4 fps encoder drops.
			args = append(args, "-drop-threshold", "20")
		}
	case "libsvtav1":
		// Keep scm=2 (screen-content tools) whenever bitrate is constrained
		// (<= 4 Mbps narrow TURN or ABR-stepped-down P2P desktop) so desktop
		// text does not suffer the -8..-12 dB scm=0 sharpness cliff.
		motionGaming := isMotionGamingMode(chroma444, fps) && bitrate > narrowTurnEncoderBitrateCeiling
		defaultPreset := "9"
		if motionGaming {
			defaultPreset = "11"
		}
		args = append(args,
			"-pix_fmt", "yuv420p",
			"-preset", defaultPreset,
			"-svtav1-params", svtAV1ParamsForDimensions(width, bitrate, fps, motionGaming),
		)
	case "libaom-av1":
		// In FFmpeg libaomenc.c, setting -minrate == -maxrate == -b:v selects
		// AOM_CBR automatically (libaom-av1 has no -end-usage AVOption).
		strictCBR = true
		args = append(args,
			"-pix_fmt", "yuv420p",
			"-usage", "realtime",
			"-cpu-used", "8",
			"-row-mt", "1",
			"-lag-in-frames", "0",
		)
	case "av1_mf":
		cappedCBR = true
		args = append(args,
			"-pix_fmt", "nv12",
			"-scenario", "display_remoting",
			"-rate_control", "cbr",
			"-quality", "90",
		)
	case "av1_nvenc":
		strictCBR = true
		args = append(args,
			"-pix_fmt", "yuv420p",
			"-preset", "p4",
			"-tune", "ll",
			"-rc", "cbr",
			"-spatial-aq", "1",
			"-zerolatency", "1",
			"-rc-lookahead", "0",
			"-no-scenecut", "1",
		)
	case "av1_qsv":
		// In FFmpeg qsvenc.c, setting -maxrate == -b:v selects MFX_RATECONTROL_CBR;
		// qsvenc_av1.c exposes -async_depth (not -look_ahead).
		strictCBR = true
		args = append(args,
			"-pix_fmt", "nv12",
			"-preset", "veryfast",
			"-low_power", "1",
			"-async_depth", "1",
		)
	case "av1_amf":
		strictCBR = true
		args = append(args,
			"-pix_fmt", "nv12",
			"-usage", "ultralowlatency",
			"-rc", "cbr",
			"-quality", "speed",
		)
	case "av1_vaapi":
		strictCBR = true
		args = append(args,
			"-rc_mode", "CBR",
		)
	default:
		args = append(args, "-pix_fmt", "yuv420p")
	}
	if encoder == "libsvtav1" {
		svtBitrate := min(bitrate, maxP2PVideoBitrateBps)
		return append(args,
			"-b:v", strconv.Itoa(svtBitrate),
			"-g", strconv.Itoa(keyframe),
			"-keyint_min", strconv.Itoa(keyframe),
			"-bf", "0",
			"-flush_packets", "1",
			"-f", "ivf",
			"pipe:1",
		)
	}
	rateStr := strconv.Itoa(bitrate)
	switch {
	case strictCBR:
		args = append(args,
			"-b:v", rateStr,
			"-minrate", rateStr,
			"-maxrate", rateStr,
			"-bufsize", strconv.Itoa(vpxBufsizeForEncoderWithFPS(encoder, bitrate, fps)),
		)
	case cappedCBR:
		args = append(args,
			"-b:v", rateStr,
			"-maxrate", rateStr,
			"-bufsize", strconv.Itoa(vpxBufsizeForEncoderWithFPS(encoder, bitrate, fps)),
		)
	default:
		maxRate := bitrate * 6 / 5
		args = append(args,
			"-b:v", rateStr,
			"-maxrate", strconv.Itoa(maxRate),
			"-bufsize", rateStr,
		)
	}
	if encoder != "libvpx" {
		args = append(args,
			"-color_primaries", "bt709",
			"-color_trc", "bt709",
			"-colorspace", "bt709",
			"-color_range", "tv",
		)
	}
	args = append(args,
		"-g", strconv.Itoa(keyframe),
		"-keyint_min", strconv.Itoa(keyframe),
		"-bf", "0",
		"-flush_packets", "1",
		"-f", "ivf",
	)
	args = append(args, "pipe:1")
	return args
}
