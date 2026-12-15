package protocol

import (
	"fmt"
	"math"
	"strings"
)

var VideoFPSOptions = []int{30, 60, 90, 120}

type VideoCodec string

const (
	VideoCodecAuto VideoCodec = "auto"
	VideoCodecHEVC VideoCodec = "hevc"
	VideoCodecH264 VideoCodec = "h264"
	VideoCodecVP9  VideoCodec = "vp9"
	VideoCodecVP8  VideoCodec = "vp8"
	VideoCodecAV1  VideoCodec = "av1"
)

type VideoCodecCapabilities struct {
	HEVC444          bool         `json:"hevc_444,omitempty"`
	H264High         bool         `json:"h264_high,omitempty"`
	FEC              bool         `json:"fec,omitempty"`
	RelativeMouse    bool         `json:"relative_mouse,omitempty"`
	Gamepad          bool         `json:"gamepad,omitempty"`
	HardwareEncoders []VideoCodec `json:"hardware_encoders,omitempty"`
}

// Clone returns a deep copy of VideoCodecCapabilities so callers can safely
// store or snapshot slices without shared backing-array races.
func (c *VideoCodecCapabilities) Clone() *VideoCodecCapabilities {
	if c == nil {
		return nil
	}
	cp := *c
	if len(c.HardwareEncoders) > 0 {
		cp.HardwareEncoders = append([]VideoCodec(nil), c.HardwareEncoders...)
	}
	return &cp
}

// HasHardwareEncoder reports whether HardwareEncoders explicitly lists codec.
func (c *VideoCodecCapabilities) HasHardwareEncoder(codec VideoCodec) bool {
	if c == nil || len(c.HardwareEncoders) == 0 {
		return false
	}
	return VideoCodecSupported(NormalizeVideoCodec(codec), c.HardwareEncoders)
}

const (
	ChromaSubsampling420 = "420"
	ChromaSubsampling444 = "444"
)

type VideoSettings struct {
	FPS               int        `json:"fps"`
	Width             int        `json:"width"`
	Height            int        `json:"height"`
	Codec             VideoCodec `json:"codec,omitempty"`
	MaxBitrateKbps    int        `json:"max_bitrate_kbps,omitempty"`
	ChromaSubsampling string     `json:"chroma_subsampling,omitempty"`
	HideRemoteCursor  bool       `json:"hide_remote_cursor,omitempty"`
	// ForceHideRemoteCursor asks the agent to hide the remote OS cursor from
	// video capture even on host platforms without cursor-shape sync (e.g.
	// mobile Virtual Mouse mode, which renders its own local pointer overlay).
	ForceHideRemoteCursor bool `json:"force_hide_remote_cursor,omitempty"`
	// EncoderSpeed is the controller's requested software-encoder speed level
	// ("" / "auto", "quality", "balanced", "fast"). Omitted means auto.
	EncoderSpeed string `json:"encoder_speed,omitempty"`
	// EncoderSpeedActive is reported by the agent in video.status: the level
	// actually used ("quality", "balanced", "fast"); omitted for encoders
	// without speed levels.
	EncoderSpeedActive string `json:"encoder_speed_active,omitempty"`
	// LowLatency is deprecated and retained only for wire backward compatibility
	// with older peers. Current controllers do not send it and agents ignore it.
	LowLatency bool `json:"low_latency,omitempty"`
}

const (
	EncoderSpeedAuto     = "auto"
	EncoderSpeedQuality  = "quality"
	EncoderSpeedBalanced = "balanced"
	EncoderSpeedFast     = "fast"
)

// NormalizeEncoderSpeed maps the optional wire value to a known level; auto
// (and anything unknown) is returned as "" so it stays omitted on the wire.
func NormalizeEncoderSpeed(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case EncoderSpeedQuality:
		return EncoderSpeedQuality
	case EncoderSpeedBalanced:
		return EncoderSpeedBalanced
	case EncoderSpeedFast:
		return EncoderSpeedFast
	default:
		return ""
	}
}

// NormalizeChromaSubsampling normalizes the optional chroma subsampling wire
// value. Default 4:2:0 is omitted on the wire so older peers stay compatible.
func NormalizeChromaSubsampling(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case ChromaSubsampling444:
		return ChromaSubsampling444
	default:
		return ""
	}
}

type ResolutionPreset struct {
	Name   string
	Width  int
	Height int
}

// DefaultFPS keeps RTP video responsive. Higher frame rates remain explicit
// opt-ins instead of following monitor refresh.
func DefaultFPS(int) int { return 60 }

// ParseVideoCodec maps a wire codec name or common alias (case-insensitively)
// to a canonical VideoCodec constant, returning VideoCodecAuto for unknown values.
func ParseVideoCodec(value string) VideoCodec {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "hevc", "h265", "h.265":
		return VideoCodecHEVC
	case "h264", "h.264", "avc":
		return VideoCodecH264
	case "av1":
		return VideoCodecAV1
	case "vp9":
		return VideoCodecVP9
	case "vp8":
		return VideoCodecVP8
	default:
		return VideoCodecAuto
	}
}

func NormalizeVideoCodec(codec VideoCodec) VideoCodec {
	return ParseVideoCodec(string(codec))
}

func VideoCodecMime(codec VideoCodec) string {
	switch ParseVideoCodec(string(codec)) {
	case VideoCodecHEVC:
		return "video/H265"
	case VideoCodecH264:
		return "video/H264"
	case VideoCodecAV1:
		return "video/AV1"
	case VideoCodecVP9:
		return "video/VP9"
	case VideoCodecVP8:
		return "video/VP8"
	default:
		return ""
	}
}

func VideoTransport(codec VideoCodec) string {
	switch ParseVideoCodec(string(codec)) {
	case VideoCodecHEVC:
		return "hevc-rtp"
	case VideoCodecH264:
		return "h264-rtp"
	case VideoCodecVP9:
		return "vp9-rtp"
	case VideoCodecVP8:
		return "vp8-rtp"
	case VideoCodecAV1:
		return "av1-rtp"
	default:
		return ""
	}
}

func VideoCodecFromTransport(transport string) VideoCodec {
	switch strings.ToLower(strings.TrimSpace(transport)) {
	case "hevc-rtp":
		return VideoCodecHEVC
	case "h264-rtp":
		return VideoCodecH264
	case "vp9-rtp":
		return VideoCodecVP9
	case "vp8-rtp":
		return VideoCodecVP8
	case "av1-rtp":
		return VideoCodecAV1
	default:
		return VideoCodecAuto
	}
}

var videoCodecPriorityOrder = []VideoCodec{
	VideoCodecHEVC,
	VideoCodecAV1,
	VideoCodecH264,
	VideoCodecVP9,
	VideoCodecVP8,
}

func VideoCodecFallbackOrder(requested VideoCodec) []VideoCodec {
	switch NormalizeVideoCodec(requested) {
	case VideoCodecVP8:
		return []VideoCodec{VideoCodecVP8}
	case VideoCodecVP9:
		return []VideoCodec{VideoCodecVP9, VideoCodecVP8}
	case VideoCodecH264:
		return []VideoCodec{VideoCodecH264, VideoCodecVP9, VideoCodecVP8}
	case VideoCodecAV1:
		return []VideoCodec{VideoCodecAV1, VideoCodecH264, VideoCodecVP9, VideoCodecVP8}
	case VideoCodecHEVC:
		return []VideoCodec{VideoCodecHEVC, VideoCodecAV1, VideoCodecH264, VideoCodecVP9, VideoCodecVP8}
	default:
		return []VideoCodec{VideoCodecHEVC, VideoCodecAV1, VideoCodecH264, VideoCodecVP9, VideoCodecVP8}
	}
}

func VideoCodecSupported(codec VideoCodec, available []VideoCodec) bool {
	for _, candidate := range available {
		if candidate == codec {
			return true
		}
	}
	return false
}

// AutoVideoCodec selects the highest-priority mutually supported codec in
// HEVC -> AV1 -> H264 -> VP9 -> VP8 order.
func AutoVideoCodec(available []VideoCodec) VideoCodec {
	for _, codec := range videoCodecPriorityOrder {
		if VideoCodecSupported(codec, available) {
			return codec
		}
	}
	return VideoCodecAuto
}

func NegotiateVideoCodecs(requested VideoCodec, controller, agent []VideoCodec) []VideoCodec {
	available := make(map[VideoCodec]bool)
	for _, codec := range controller {
		if VideoCodecSupported(codec, agent) {
			available[codec] = true
		}
	}
	out := make([]VideoCodec, 0, len(videoCodecPriorityOrder))
	for _, codec := range VideoCodecFallbackOrder(requested) {
		if available[codec] {
			out = append(out, codec)
		}
	}
	return out
}

// VideoCodecNegotiationOrder advertises every codec both peers can handle in
// HEVC -> AV1 -> H264 -> VP9 -> VP8 order.
func VideoCodecNegotiationOrder(controller, agent []VideoCodec) []VideoCodec {
	out := make([]VideoCodec, 0, len(videoCodecPriorityOrder))
	for _, codec := range videoCodecPriorityOrder {
		if VideoCodecSupported(codec, controller) && VideoCodecSupported(codec, agent) {
			out = append(out, codec)
		}
	}
	return out
}

func NextVideoFallback(codec VideoCodec, available []VideoCodec) VideoCodec {
	switch NormalizeVideoCodec(codec) {
	case VideoCodecHEVC:
		for _, candidate := range []VideoCodec{VideoCodecAV1, VideoCodecH264, VideoCodecVP9, VideoCodecVP8} {
			if VideoCodecSupported(candidate, available) {
				return candidate
			}
		}
		return VideoCodecAuto
	case VideoCodecAV1:
		for _, candidate := range []VideoCodec{VideoCodecH264, VideoCodecVP9, VideoCodecVP8} {
			if VideoCodecSupported(candidate, available) {
				return candidate
			}
		}
		return VideoCodecAuto
	case VideoCodecH264:
		for _, candidate := range []VideoCodec{VideoCodecVP9, VideoCodecVP8} {
			if VideoCodecSupported(candidate, available) {
				return candidate
			}
		}
		return VideoCodecAuto
	case VideoCodecVP9:
		if VideoCodecSupported(VideoCodecVP8, available) {
			return VideoCodecVP8
		}
		return VideoCodecAuto
	default:
		return VideoCodecAuto
	}
}

func FPSIndex(fps int) int {
	for index, option := range VideoFPSOptions {
		if option == fps {
			return index
		}
	}
	return -1
}

func ResolutionPresets(width, height int) []ResolutionPreset {
	if width <= 0 || height <= 0 {
		return nil
	}
	out := []ResolutionPreset{{Name: fmt.Sprintf("Native %dx%d", width, height), Width: width, Height: height}}
	for _, targetHeight := range []int{2160, 1440, 1080, 720} {
		if targetHeight >= height {
			continue
		}
		targetWidth := int(math.Round(float64(width) * float64(targetHeight) / float64(height)))
		targetWidth &^= 1
		if targetWidth < 2 {
			targetWidth = 2
		}
		out = append(out, ResolutionPreset{Name: fmt.Sprintf("%dp", targetHeight), Width: targetWidth, Height: targetHeight})
	}
	return out
}

func DefaultVideoSettings(width, height, refreshRate int) VideoSettings {
	return VideoSettings{FPS: DefaultFPS(refreshRate), Width: width, Height: height, Codec: VideoCodecAuto}
}

func NormalizeVideoSettings(settings *VideoSettings, nativeWidth, nativeHeight, refreshRate int) VideoSettings {
	out := DefaultVideoSettings(nativeWidth, nativeHeight, refreshRate)
	if settings == nil {
		return out
	}
	out.Codec = NormalizeVideoCodec(settings.Codec)
	out.ChromaSubsampling = NormalizeChromaSubsampling(settings.ChromaSubsampling)
	out.HideRemoteCursor = settings.HideRemoteCursor || settings.ForceHideRemoteCursor
	out.ForceHideRemoteCursor = settings.ForceHideRemoteCursor
	out.EncoderSpeed = NormalizeEncoderSpeed(settings.EncoderSpeed)
	if FPSIndex(settings.FPS) >= 0 {
		out.FPS = settings.FPS
	}
	if settings.Width > 0 {
		out.Width = min(settings.Width, nativeWidth)
	}
	if settings.Height > 0 {
		out.Height = min(settings.Height, nativeHeight)
	}
	if out.Width <= 0 {
		out.Width = nativeWidth
	}
	if out.Height <= 0 {
		out.Height = nativeHeight
	}
	if settings.MaxBitrateKbps > 0 {
		out.MaxBitrateKbps = min(settings.MaxBitrateKbps, 100_000)
	}
	return out
}
