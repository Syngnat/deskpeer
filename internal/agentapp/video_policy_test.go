package agentapp

import (
	"image"
	"io"
	"log/slog"
	"net"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestEffectiveVideoFPSCapsSoftwareCodecs(t *testing.T) {
	cases := []struct {
		codec                    protocol.VideoCodec
		requested, width, height int
		relay                    bool
		want                     int
	}{
		{protocol.VideoCodecVP9, 120, 1920, 1080, false, 120},
		{protocol.VideoCodecAV1, 90, 2560, 1440, false, 90},
		{protocol.VideoCodecVP8, 60, 1920, 1080, false, 60},
		{protocol.VideoCodecVP8, 60, 2048, 1152, false, 60},
		{protocol.VideoCodecVP9, 60, 2048, 1152, false, 60},
		{protocol.VideoCodecAV1, 60, 2048, 1152, false, 60},
		{protocol.VideoCodecVP9, 120, 1280, 720, false, 120},
		{protocol.VideoCodecVP9, 144, 1920, 1080, false, 120},
		{protocol.VideoCodecVP9, 120, 1920, 1080, true, 60},
		{protocol.VideoCodecVP9, 60, 3840, 2160, false, 60},
		{protocol.VideoCodecVP9, 90, 3840, 2160, false, 90},
		{protocol.VideoCodecVP9, 120, 3840, 2160, false, 120},
		{protocol.VideoCodecVP9, 144, 3840, 2160, false, 120},
		{protocol.VideoCodecVP9, 60, 2560, 1440, false, 60},
		{protocol.VideoCodecAV1, 60, 1920, 1080, false, 60},
	}
	for _, tc := range cases {
		if got := effectiveVideoFPS(tc.codec, tc.requested, tc.width, tc.height, tc.relay, 0); got != tc.want {
			t.Errorf("effectiveVideoFPS(%s,%d,%dx%d,relay=%v)=%d, want %d", tc.codec, tc.requested, tc.width, tc.height, tc.relay, got, tc.want)
		}
	}
	if got := videoBitrate(1920, 1080, false, false); got != 12_000_000 {
		t.Fatalf("1080p bitrate = %d, want 12000000", got)
	}
	if got := videoBitrate(2560, 1440, false, false); got != 16_000_000 {
		t.Fatalf("1440p bitrate = %d, want 16000000", got)
	}
	if videoBitrate(1920, 1080, true, false) > 5_000_000 {
		t.Fatal("TURN bitrate is too high")
	}
}

func TestVideoFrameSizeRoundsForYUV420(t *testing.T) {
	width, height := videoFrameSize(protocol.VideoSettings{Width: 1365, Height: 769}, false)
	if width != 1364 || height != 768 {
		t.Fatalf("videoFrameSize = %dx%d, want 1364x768", width, height)
	}
	rw, rh := videoFrameSize(protocol.VideoSettings{Width: 1600, Height: 1200}, true)
	if rw != 1600 || rh != 1200 {
		t.Fatalf("relay videoFrameSize = %dx%d, want 1600x1200", rw, rh)
	}
}

func TestVideoFrameSizeForCodecAllows4KAndCaps5K(t *testing.T) {
	width, height := videoFrameSizeForCodec(protocol.VideoSettings{Width: 3840, Height: 2160}, false, protocol.VideoCodecVP9)
	if width != 3840 || height != 2160 {
		t.Fatalf("VP9 P2P 4K size = %dx%d, want 3840x2160", width, height)
	}
	width, height = videoFrameSizeForCodec(protocol.VideoSettings{Width: 5120, Height: 2880}, false, protocol.VideoCodecVP9)
	if width > 4096 || height > 2400 || width%2 != 0 || height%2 != 0 {
		t.Fatalf("VP9 5K cap = %dx%d, want <= 4096x2400 and even", width, height)
	}
}

func TestLockedDarwinCapturePolicy(t *testing.T) {
	tests := []struct {
		name    string
		locked  bool
		backend string
		want    bool
	}{
		{"unlocked", false, "", false},
		{"locked auto", true, "", true},
		{"locked sck override", true, "sck", false},
		{"locked avfoundation override", true, "avfoundation", false},
		{"locked explicit locked", true, "locked", true},
	}
	for _, tt := range tests {
		if got := shouldUseLockedDarwinCapture(tt.locked, tt.backend); got != tt.want {
			t.Errorf("%s: shouldUseLockedDarwinCapture(%v, %q) = %v, want %v", tt.name, tt.locked, tt.backend, got, tt.want)
		}
	}
}

func TestLockedDarwinCaptureHonorsNativeDisable(t *testing.T) {
	if shouldTryLockedDarwinCapture(true, "", false) {
		t.Fatal("locked capture must not run after native capture was disabled")
	}
	if !shouldTryLockedDarwinCapture(true, "", true) {
		t.Fatal("locked capture should run when native capture is allowed")
	}
}

func TestLockedDarwinCaptureFPS(t *testing.T) {
	tests := []struct {
		requested int
		want      int
	}{
		{0, 30},
		{5, 5},
		{15, 15},
		{30, 30},
		{120, 30},
	}
	for _, tt := range tests {
		if got := lockedDarwinCaptureFPS(tt.requested); got != tt.want {
			t.Errorf("lockedDarwinCaptureFPS(%d) = %d, want %d", tt.requested, got, tt.want)
		}
	}
}

func TestVideoBitrateYieldsToFiles(t *testing.T) {
	if got := videoBitrate(1920, 1080, false, true); got != 4_000_000 {
		t.Fatalf("file transfer P2P bitrate = %d, want 4 Mbps", got)
	}
	if got := videoBitrate(1920, 1080, true, true); got != 1_800_000 {
		t.Fatalf("file transfer TURN bitrate = %d, want 1.8 Mbps", got)
	}
}

func TestScaledVideoBitrateClampsAndScales(t *testing.T) {
	if got := scaledVideoBitrate(16_000_000, 100); got != 16_000_000 {
		t.Fatalf("100%% scale = %d", got)
	}
	if got := scaledVideoBitrate(16_000_000, 50); got != 8_000_000 {
		t.Fatalf("50%% scale = %d", got)
	}
	if got := scaledVideoBitrate(16_000_000, 20); got != 3_200_000 {
		t.Fatalf("20%% scale = %d, want 3200000", got)
	}
	if got := scaledVideoBitrate(16_000_000, 1); got != minVideoBitrateBps {
		t.Fatalf("minimum scale floor = %d, want %d", got, minVideoBitrateBps)
	}
	if got := minVideoBitrateScaleForBase(2_304_000); got != 22 {
		t.Fatalf("minVideoBitrateScaleForBase(2.304M) = %d, want 22", got)
	}
	if got := minVideoBitrateScaleForBase(500_000); got != 100 {
		t.Fatalf("minVideoBitrateScaleForBase(500k) = %d, want 100", got)
	}
	if got := scaledVideoBitrate(100_000_000, 1); got != 2_000_000 {
		t.Fatalf("100 Mbps minimum scale = %d, want 2000000", got)
	}
}

func TestVideoEncoderArgsUseIVFAndAvoidAV1BitrateOverride(t *testing.T) {
	vp9 := strings.Join(videoEncoderArgs(protocol.VideoCodecVP9, "libvpx-vp9", 16_000_000, 60), " ")
	for _, want := range []string{
		"-f ivf",
		"libvpx-vp9",
		"-cpu-used 8",
		"-qmin 8",
		"-qmax 34",
		"-overshoot-pct 15",
		"-max-intra-rate 300",
		"-static-thresh 1",
		"-tile-columns 2",
		"-aq-mode 3",
		"-sharpness 2",
		"-threads ",
		"-b:v 16000000",
		"-minrate 16000000",
		"-maxrate 16000000",
		"-bufsize 8000000",
		"-color_primaries bt709",
		"-color_trc bt709",
		"-colorspace bt709",
		"-color_range tv",
		"-g 1200",
	} {
		if !strings.Contains(vp9, want) {
			t.Fatalf("VP9 encoder args missing %q: %s", want, vp9)
		}
	}
	for _, unwanted := range []string{"-crf", "h264", "-error-resilient"} {
		if strings.Contains(vp9, unwanted) {
			t.Fatalf("VP9 encoder args should not contain %q: %s", unwanted, vp9)
		}
	}
	vp9Wide := strings.Join(videoEncoderArgsWithDimensions(protocol.VideoCodecVP9, "libvpx-vp9", 2560, 16_000_000, 60, false), " ")
	if !strings.Contains(vp9Wide, "-tile-columns 3") {
		t.Fatalf("VP9 >= 2048px width missing -tile-columns 3: %s", vp9Wide)
	}

	vp8 := strings.Join(videoEncoderArgs(protocol.VideoCodecVP8, "libvpx", 12_000_000, 60), " ")
	for _, want := range []string{
		"-cpu-used 10",
		"-slices 4",
		"-qmin 8",
		"-qmax 42",
		"-overshoot-pct 15",
		"-max-intra-rate 300",
		"-screen-content-mode 1",
		"-auto-alt-ref 0",
		"-threads ",
		"-static-thresh 1",
		"-b:v 12000000",
		"-minrate 12000000",
		"-maxrate 12000000",
		"-bufsize 6000000",
		"-g 1200",
	} {
		if !strings.Contains(vp8, want) {
			t.Fatalf("VP8 encoder args missing %q: %s", want, vp8)
		}
	}
	for _, unwanted := range []string{"-crf", "-drop-threshold", "-error-resilient"} {
		if strings.Contains(vp8, unwanted) {
			t.Fatalf("VP8 encoder args should not contain %q: %s", unwanted, vp8)
		}
	}

	vp8At30 := strings.Join(videoEncoderArgs(protocol.VideoCodecVP8, "libvpx", 2_800_000, 30), " ")
	for _, want := range []string{"-g 600", "-qmin 10", "-qmax 63", "-undershoot-pct 15", "-overshoot-pct 5", "-max-intra-rate 150", "-drop-threshold 20", "-minrate 2800000", "-bufsize 700000"} {
		if !strings.Contains(vp8At30, want) {
			t.Fatalf("VP8 30fps TURN encoder args missing %q: %s", want, vp8At30)
		}
	}
	vp9At30 := strings.Join(videoEncoderArgs(protocol.VideoCodecVP9, "libvpx-vp9", 2_400_000, 30), " ")
	for _, want := range []string{"-g 600", "-qmin 10", "-qmax 60", "-undershoot-pct 50", "-overshoot-pct 5", "-max-intra-rate 200", "-aq-mode 3", "-minrate 2400000", "-bufsize 300000", "-color_primaries bt709"} {
		if !strings.Contains(vp9At30, want) {
			t.Fatalf("VP9 30fps TURN encoder args missing %q: %s", want, vp9At30)
		}
	}
	vp9Mid := strings.Join(videoEncoderArgs(protocol.VideoCodecVP9, "libvpx-vp9", 8_000_000, 60), " ")
	if !strings.Contains(vp9Mid, "-qmin 8 -qmax 38") || !strings.Contains(vp9Mid, "-undershoot-pct 95 -overshoot-pct 15") || !strings.Contains(vp9Mid, "-max-intra-rate 300") {
		t.Fatalf("VP9 mid-bitrate encoder args mismatch: %s", vp9Mid)
	}
	av1 := strings.Join(videoEncoderArgs(protocol.VideoCodecAV1, "libsvtav1", 16_000_000, 30), " ")
	if !strings.Contains(av1, "-b:v 16000000") || !strings.Contains(av1, "-g 150") || !strings.Contains(av1, "-preset 9") || !strings.Contains(av1, "-svtav1-params rtc=1:rc=2:scm=2:pred-struct=1:fast-decode=1:tile-columns=1:tile-rows=1:lookahead=0:sharpness=2:buf-sz=1000:buf-initial-sz=500:buf-optimal-sz=650:undershoot-pct=95:overshoot-pct=15:max-qp=46:max-intra-bitrate-pct=200:color-primaries=1:transfer-characteristics=1:matrix-coefficients=1:color-range=0:fps-num=30:fps-denom=1") || strings.Contains(av1, "-maxrate") || strings.Contains(av1, "lp=") {
		t.Fatalf("AV1 RTC CBR low-delay encoder args = %s", av1)
	}
	av1Narrow := strings.Join(videoEncoderArgs(protocol.VideoCodecAV1, "libsvtav1", 2_400_000, 30), " ")
	if !strings.Contains(av1Narrow, "scm=2:") || !strings.Contains(av1Narrow, "sharpness=2:buf-sz=600:buf-initial-sz=300:buf-optimal-sz=400:undershoot-pct=95:overshoot-pct=5:max-qp=52:max-intra-bitrate-pct=300:color-primaries=1:transfer-characteristics=1:matrix-coefficients=1:color-range=0:fps-num=30:fps-denom=1") || !strings.Contains(av1Narrow, "-g 600") || strings.Contains(av1Narrow, "lp=") {
		t.Fatalf("AV1 narrow TURN encoder args = %s", av1Narrow)
	}
	// VP9 4:4:4 (profile=1) must omit -aq-mode 3 (which inflates CBR overshoot
	// and slows down 4:4:4) while keeping -sharpness 2 (verified +0.6..+0.7 dB
	// sharper without throughput loss) and -tile-columns 3 at >=2K.
	vp9Sharp444 := strings.Join(videoEncoderArgsWithDimensions(protocol.VideoCodecVP9, "libvpx-vp9", 2560, 32_000_000, 60, true), " ")
	if !strings.Contains(vp9Sharp444, "-profile:v 1") || !strings.Contains(vp9Sharp444, "-tile-columns 3") || !strings.Contains(vp9Sharp444, "-sharpness 2") || strings.Contains(vp9Sharp444, "-aq-mode 3") {
		t.Fatalf("VP9 4:4:4 encoder args unexpected: %s", vp9Sharp444)
	}
	// Hardware AV1 1-frame probe must use P2P bitrate (8 Mbps -> 1.6 Mbps VBV),
	// not narrow-TURN 500 Kbps VBV that risks false fallback to software libsvtav1.
	nvencProbe := strings.Join(hardwareProbeArgs("av1_nvenc"), " ")
	if !strings.Contains(nvencProbe, "-b:v 8000000") || !strings.Contains(nvencProbe, "-bufsize 1600000") {
		t.Fatalf("av1_nvenc hardwareProbeArgs unexpected: %s", nvencProbe)
	}
	if ivfStampQueueCapacity > 2 {
		t.Fatalf("ivfStampQueueCapacity = %d, want <= 2 to prevent deep FIFO hover lag", ivfStampQueueCapacity)
	}
	vp9At120 := strings.Join(videoEncoderArgs(protocol.VideoCodecVP9, "libvpx-vp9", 16_000_000, 120), " ")
	if !strings.Contains(vp9At120, "-g 2400") || !strings.Contains(vp9At120, "-keyint_min 2400") {
		t.Fatalf("VP9 120fps encoder args missing 20s keyframe interval (-g 2400): %s", vp9At120)
	}
	av1At120 := strings.Join(videoEncoderArgs(protocol.VideoCodecAV1, "libsvtav1", 16_000_000, 120), " ")
	if !strings.Contains(av1At120, "-g 600") || !strings.Contains(av1At120, "-keyint_min 600") || !strings.Contains(av1At120, "-preset 11") || !strings.Contains(av1At120, "rtc=1:") || !strings.Contains(av1At120, "scm=0:pred-struct=1:fast-decode=1:tile-columns=2:tile-rows=1:") || !strings.Contains(av1At120, "buf-sz=1000:") || !strings.Contains(av1At120, "max-intra-bitrate-pct=200:") || !strings.Contains(av1At120, "fps-num=120:fps-denom=1") {
		t.Fatalf("AV1 120fps Gaming/Motion encoder args mismatch: %s", av1At120)
	}
	av1SharpAt120 := strings.Join(videoEncoderArgsWithChroma(protocol.VideoCodecAV1, "libsvtav1", 16_000_000, 120, true), " ")
	if !strings.Contains(av1SharpAt120, "-preset 9") || !strings.Contains(av1SharpAt120, "scm=2:pred-struct=1:fast-decode=1:tile-columns=1:tile-rows=1:") {
		t.Fatalf("AV1 120fps SharpText444 encoder args mismatch: %s", av1SharpAt120)
	}
	av1Clamped := strings.Join(videoEncoderArgs(protocol.VideoCodecAV1, "libsvtav1", 200_000_000, 60), " ")
	if !strings.Contains(av1Clamped, "-b:v 100000000") {
		t.Fatalf("AV1 bitrate > 100 Mbps was not clamped to encoder max: %s", av1Clamped)
	}
	av1MF := strings.Join(videoEncoderArgs(protocol.VideoCodecAV1, "av1_mf", 24_000_000, 60), " ")
	for _, want := range []string{"-pix_fmt nv12", "-rate_control cbr", "-quality 90", "-b:v 24000000", "-maxrate 24000000", "-bufsize 4800000", "-color_primaries bt709"} {
		if !strings.Contains(av1MF, want) {
			t.Fatalf("av1_mf encoder args missing %q: %s", want, av1MF)
		}
	}
	nvenc := strings.Join(videoEncoderArgs(protocol.VideoCodecAV1, "av1_nvenc", 20_000_000, 60), " ")
	for _, want := range []string{"-preset p4", "-tune ll", "-rc cbr", "-spatial-aq 1", "-zerolatency 1", "-rc-lookahead 0", "-no-scenecut 1", "-b:v 20000000", "-minrate 20000000", "-maxrate 20000000", "-bufsize 4000000", "-color_primaries bt709"} {
		if !strings.Contains(nvenc, want) {
			t.Fatalf("av1_nvenc encoder args missing %q: %s", want, nvenc)
		}
	}
	nvencNarrow := strings.Join(videoEncoderArgs(protocol.VideoCodecAV1, "av1_nvenc", 2_400_000, 60), " ")
	if !strings.Contains(nvencNarrow, "-bufsize 300000") {
		t.Fatalf("av1_nvenc narrow TURN missing tightened bitrate/8 bufsize: %s", nvencNarrow)
	}
	qsv := strings.Join(videoEncoderArgs(protocol.VideoCodecAV1, "av1_qsv", 12_000_000, 60), " ")
	for _, want := range []string{"-pix_fmt nv12", "-preset veryfast", "-low_power 1", "-async_depth 1", "-b:v 12000000", "-minrate 12000000", "-maxrate 12000000", "-bufsize 2400000"} {
		if !strings.Contains(qsv, want) {
			t.Fatalf("av1_qsv encoder args missing %q: %s", want, qsv)
		}
	}
	amf := strings.Join(videoEncoderArgs(protocol.VideoCodecAV1, "av1_amf", 12_000_000, 60), " ")
	for _, want := range []string{"-pix_fmt nv12", "-usage ultralowlatency", "-rc cbr", "-quality speed", "-bufsize 2400000"} {
		if !strings.Contains(amf, want) {
			t.Fatalf("av1_amf encoder args missing %q: %s", want, amf)
		}
	}
	if strings.Contains(qsv, "-look_ahead") {
		t.Fatalf("av1_qsv must not emit unsupported -look_ahead option: %s", qsv)
	}
	libaom := strings.Join(videoEncoderArgs(protocol.VideoCodecAV1, "libaom-av1", 2_400_000, 60), " ")
	for _, want := range []string{"-usage realtime", "-cpu-used 8", "-row-mt 1", "-lag-in-frames 0", "-b:v 2400000", "-minrate 2400000", "-maxrate 2400000", "-bufsize 1200000"} {
		if !strings.Contains(libaom, want) {
			t.Fatalf("libaom-av1 encoder args missing %q: %s", want, libaom)
		}
	}
	if strings.Contains(libaom, "-end-usage") {
		t.Fatalf("libaom-av1 must not emit unsupported -end-usage option: %s", libaom)
	}

	// High-bitrate VP9 (>= 24 Mbps) tightens qmin/qmax in true CBR mode while keeping keyframe spikes bounded and supports Profile 1 yuv444p.
	vp9444 := strings.Join(videoEncoderArgsWithChroma(protocol.VideoCodecVP9, "libvpx-vp9", 50_000_000, 60, true), " ")
	for _, want := range []string{"-profile:v 1", "-pix_fmt yuv444p", "-qmin 6", "-qmax 32", "-max-intra-rate 300", "-b:v 50000000", "-minrate 50000000", "-maxrate 50000000"} {
		if !strings.Contains(vp9444, want) {
			t.Fatalf("VP9 444 high-bitrate args missing %q: %s", want, vp9444)
		}
	}
	if strings.Contains(vp9444, "-crf") {
		t.Fatalf("VP9 444 args must use true CBR without -crf: %s", vp9444)
	}
	if got := videoScaleFilter(1920, 1080, 1920, 1080, "bgra", "yuv444p"); got != "scale=flags=bilinear:out_color_matrix=bt709,format=yuv444p" {
		t.Fatalf("videoScaleFilter(444 same-size bgra) = %q", got)
	}
	if got := videoScaleFilter(2560, 1440, 1920, 1080, "bgra", "yuv444p"); got != "scale=1920:1080:flags=lanczos+accurate_rnd:out_color_matrix=bt709,format=yuv444p" {
		t.Fatalf("videoScaleFilter(444 scaled) = %q", got)
	}
	if got := videoScaleFilter(1920, 1080, 1920, 1080, "bgra", "yuv420p"); got != "scale=flags=bilinear+full_chroma_inp+accurate_rnd:out_color_matrix=bt709,format=yuv420p" {
		t.Fatalf("videoScaleFilter(420 same-size bgra) = %q", got)
	}
	if got := videoScaleFilter(2560, 1440, 1920, 1080, "bgra", "yuv420p"); got != "scale=1920:1080:flags=lanczos+accurate_rnd:out_color_matrix=bt709,format=yuv420p" {
		t.Fatalf("videoScaleFilter(420 scaled bgra) = %q", got)
	}
	if got := videoScaleFilter(1920, 1080, 1920, 1080, "nv12", "yuv420p"); got != "scale=flags=fast_bilinear:in_color_matrix=bt709:out_color_matrix=bt709,format=yuv420p" {
		t.Fatalf("videoScaleFilter(420 same-size nv12) = %q", got)
	}
	if got := videoScaleFilter(2560, 1440, 1920, 1080, "nv12", "yuv420p"); got != "scale=1920:1080:flags=lanczos+accurate_rnd:in_color_matrix=bt709:out_color_matrix=bt709,format=yuv420p" {
		t.Fatalf("videoScaleFilter(420 scaled nv12) = %q", got)
	}
	if got := videoScaleFilterForEncoder(2560, 1440, 1280, 720, "bgra", "yuv420p", "libvpx"); got != "scale=1280:720:flags=lanczos+accurate_rnd:out_color_matrix=bt470bg,format=yuv420p" {
		t.Fatalf("videoScaleFilterForEncoder(VP8 scaled bgra) = %q", got)
	}
	if got := videoScaleFilterForEncoder(1920, 1080, 1920, 1080, "nv12", "yuv420p", "libvpx"); got != "scale=flags=fast_bilinear:in_color_matrix=bt470bg:out_color_matrix=bt470bg,format=yuv420p" {
		t.Fatalf("videoScaleFilterForEncoder(VP8 same-size nv12) = %q", got)
	}
	if !effectiveChroma444(protocol.VideoSettings{ChromaSubsampling: protocol.ChromaSubsampling444}, protocol.VideoCodecVP9, "libvpx-vp9", false) {
		t.Fatal("expected effectiveChroma444=true for P2P libvpx-vp9")
	}
	if effectiveChroma444(protocol.VideoSettings{ChromaSubsampling: protocol.ChromaSubsampling444}, protocol.VideoCodecVP9, "libvpx-vp9", true) {
		t.Fatal("expected effectiveChroma444=false on TURN relay")
	}
	if effectiveChroma444(protocol.VideoSettings{ChromaSubsampling: protocol.ChromaSubsampling444}, protocol.VideoCodecAV1, "libsvtav1", false) {
		t.Fatal("expected effectiveChroma444=false on libsvtav1")
	}
}

func TestEffectiveVideoBitrateHonorsMaxCapAndRelayBounds(t *testing.T) {
	// Upper cap below resolution default scales bitrate down.
	if got := effectiveVideoBitrate(1920, 1080, false, false, 100, 5_000); got != 5_000_000 {
		t.Fatalf("P2P capped bitrate = %d, want 5000000", got)
	}
	// Explicit P2P user cap above resolution default raises the target up to
	// the quality ceiling (~0.3 bpp: 1080p60 = 37.3 Mbps), never to the raw cap.
	if got := effectiveVideoBitrate(1920, 1080, false, false, 100, 24_000); got != 24_000_000 {
		t.Fatalf("P2P raised bitrate = %d, want 24000000", got)
	}
	if got := effectiveVideoBitrate(1920, 1080, false, false, 100, 50_000); got != 37_324_800 {
		t.Fatalf("P2P 50 Mbps cap = %d, want 1080p60 ceiling 37324800", got)
	}
	if got := effectiveVideoBitrate(1920, 1080, false, false, 100, 100_000); got != 37_324_800 {
		t.Fatalf("P2P 100 Mbps cap = %d, want 1080p60 ceiling 37324800", got)
	}
	if got := effectiveVideoBitrate(1920, 1080, false, false, 100, 250_000); got != 37_324_800 {
		t.Fatalf("P2P high-cap bitrate = %d, want 37324800", got)
	}
	// Tight TURN relays (<= 6 Mbps) cap explicit user video targets at 80% of
	// relayCapBps (3.2 Mbps -> 2.56 Mbps) so +5% overshoot + ~10% wire framing
	// stay safely below the 94% pacing ceiling without filling rtpSendQueue.
	if got := effectiveVideoBitrate(1920, 1080, true, false, 100, 20_000); got != 2_560_000 {
		t.Fatalf("TURN high-cap bitrate = %d, want 2560000", got)
	}
	if got := effectiveVideoBitrate(1920, 1080, true, false, 100, 2_000); got != 2_000_000 {
		t.Fatalf("TURN lower-cap bitrate = %d, want 2000000", got)
	}
	if got := effectiveVideoBitrate(1920, 1080, false, true, 100, 35_000); got != 4_000_000 {
		t.Fatalf("file-active bitrate = %d, want 4000000", got)
	}
	if got := videoCapturePixelFormat("av1_qsv"); got != "nv12" {
		t.Fatalf("av1_qsv capture pixel format = %q, want nv12", got)
	}
}

func TestVideoCaptureFPSArgsUsePassthroughForSVTAV1(t *testing.T) {
	if got := strings.Join(videoCaptureFPSArgs("libsvtav1", 30), " "); got != "-fps_mode passthrough" {
		t.Fatalf("libsvtav1 capture fps args = %q, want %q", got, "-fps_mode passthrough")
	}
	if got := strings.Join(videoCaptureFPSArgs("libvpx-vp9", 60), " "); got != "-fps_mode vfr" {
		t.Fatalf("libvpx-vp9 capture fps args = %q, want %q", got, "-fps_mode vfr")
	}
	if got := strings.Join(videoCaptureFPSArgs("libvpx", 30), " "); got != "-fps_mode vfr" {
		t.Fatalf("libvpx capture fps args = %q, want %q", got, "-fps_mode vfr")
	}
}

func TestApplyVideoSettingsUsesRetinaPixelDimensions(t *testing.T) {
	ls := &liveSession{
		agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		monitors: []capture.Monitor{{
			ID:          0,
			Name:        "Display 1",
			Bounds:      image.Rect(0, 0, 1512, 982),
			PixelWidth:  3024,
			PixelHeight: 1964,
			RefreshRate: 60,
			Primary:     true,
		}},
		monitorsAt: time.Now(),
	}
	ls.monitorID.Store(0)

	// Selecting 1080p must NOT clamp down to logical DIP 1512x982.
	s1080 := ls.applyVideoSettings(&protocol.VideoSettings{FPS: 60, Width: 1920, Height: 1080, Codec: protocol.VideoCodecVP9})
	if s1080.Width != 1920 || s1080.Height != 1080 {
		t.Fatalf("1080p settings = %dx%d, want 1920x1080", s1080.Width, s1080.Height)
	}

	// Native settings must exceed logical 1512x982 and stream full 3024x1964 retina pixels on P2P.
	native := ls.applyVideoSettings(&protocol.VideoSettings{FPS: 60, Width: 3024, Height: 1964, Codec: protocol.VideoCodecVP9})
	if native.Width != 3024 || native.Height != 1964 {
		t.Fatalf("native retina settings = %dx%d, want 3024x1964", native.Width, native.Height)
	}
	cw, ch := videoFrameSizeForCodec(native, false, protocol.VideoCodecVP9)
	if cw != 3024 || ch != 1964 {
		t.Fatalf("P2P retina frame size = %dx%d, want 3024x1964", cw, ch)
	}
}

func TestEffectiveVideoBitrateRespectsUserTargetAndBounds(t *testing.T) {
	// Auto (0) uses resolution baseline including dedicated 4K tier.
	if got := effectiveVideoBitrate(3840, 2160, false, false, 100, 0); got != 28_000_000 {
		t.Fatalf("auto 4K P2P = %d, want 28000000", got)
	}
	if got := effectiveVideoBitrateForFPS(3840, 2160, 120, false, false, 100, 0); got != 36_400_000 {
		t.Fatalf("auto 4K120 P2P = %d, want 36400000", got)
	}
	if got := effectiveVideoBitrateForEncoderWithRelayCap(3840, 2160, 60, "av1_nvenc", false, false, false, 100, 100_000, 0); got != 100_000_000 {
		t.Fatalf("4K60 HW AV1 100M cap = %d, want 100000000", got)
	}
	if got := effectiveVideoBitrateForEncoderWithRelayCap(3840, 2160, 60, "libvpx-vp9", true, false, false, 100, 100_000, 0); got != 48_000_000 {
		t.Fatalf("4K60 VP9 4:4:4 100M cap = %d, want 48000000", got)
	}
	if got := effectiveVideoBitrateForEncoderWithRelayCap(3840, 2160, 120, "libvpx-vp9", true, false, false, 100, 100_000, 0); got != 96_000_000 {
		t.Fatalf("4K120 VP9 4:4:4 100M cap = %d, want 96000000", got)
	}
	if got := effectiveVideoBitrate(2560, 1440, false, false, 100, 0); got != 16_000_000 {
		t.Fatalf("auto 1440p P2P = %d, want 16000000", got)
	}
	if got := effectiveVideoBitrate(1920, 1080, false, false, 100, 0); got != 12_000_000 {
		t.Fatalf("auto 1080p P2P = %d, want 12000000", got)
	}
	if got := effectiveVideoBitrate(1920, 1080, true, false, 100, 0); got != 2_304_000 {
		t.Fatalf("auto TURN = %d, want 2304000", got)
	}

	// Lowering OR raising explicit P2P bitrate target takes effect up to the
	// resolution quality ceiling (1440p60 = 66.4 Mbps).
	if got := effectiveVideoBitrate(1920, 1080, false, false, 100, 8_000); got != 8_000_000 {
		t.Fatalf("explicit 8M P2P = %d, want 8000000", got)
	}
	if got := effectiveVideoBitrate(1920, 1080, false, false, 100, 24_000); got != 24_000_000 {
		t.Fatalf("explicit 24M P2P = %d, want 24000000", got)
	}
	if got := effectiveVideoBitrate(2560, 1440, false, false, 100, 50_000); got != 50_000_000 {
		t.Fatalf("explicit 50M P2P = %d, want 50000000", got)
	}
	if got := effectiveVideoBitrate(2560, 1440, false, false, 100, 100_000); got != 66_355_200 {
		t.Fatalf("explicit 100M P2P = %d, want 1440p60 ceiling 66355200", got)
	}
	if got := effectiveVideoBitrate(2560, 1440, false, false, 100, 261_000); got != 66_355_200 {
		t.Fatalf("clamped 261M P2P = %d, want 66355200", got)
	}

	// Tight TURN (3.2 Mbps) caps explicit targets at 80% (2.56 Mbps) so 3M
	// presets stay below the 94% pacer ceiling; file transfers yield to 4M / 1.8M.
	if got := effectiveVideoBitrate(1920, 1080, true, false, 100, 3_000); got != 2_560_000 {
		t.Fatalf("explicit 3M TURN = %d, want 2560000", got)
	}
	if got := effectiveVideoBitrate(1920, 1080, true, false, 100, 24_000); got != 2_560_000 {
		t.Fatalf("clamped 24M TURN = %d, want 2560000", got)
	}
	if got := effectiveVideoBitrate(2560, 1440, false, true, 100, 50_000); got != 4_000_000 {
		t.Fatalf("file transfer 50M P2P = %d, want 4000000", got)
	}
	if got := effectiveVideoBitrate(1920, 1080, true, true, 100, 8_000); got != 1_800_000 {
		t.Fatalf("file transfer 8M TURN = %d, want 1800000", got)
	}
	// DESKPEER_RELAY_MAX_BITRATE_KBPS lets faster self-hosted TURN servers raise the cap.
	t.Setenv("DESKPEER_RELAY_MAX_BITRATE_KBPS", "8000")
	if got := effectiveVideoBitrate(1920, 1080, true, false, 100, 24_000); got != 8_000_000 {
		t.Fatalf("env-raised TURN cap = %d, want 8000000", got)
	}
}

func TestPerNodeTURNBitrateCapScalesFrom3MbpsTo1Gbps(t *testing.T) {
	// 3 Mbps TURN (max_kbps=2400): 1.728M auto (72% headroom), 1.92M explicit cap (80% payload headroom), 60 fps unlocked.
	if got := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, false, 100, 0, 2400); got != 1_728_000 {
		t.Fatalf("3M auto effective bitrate = %d, want 1728000", got)
	}
	if got := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, false, 100, 100_000, 2400); got != 1_920_000 {
		t.Fatalf("3M 100M-clamped effective bitrate = %d, want 1920000", got)
	}
	if got := effectiveVideoFPSWithRelayCap(protocol.VideoCodecAV1, 120, 1920, 1080, true, 120, 2400); got != 60 {
		t.Fatalf("3M TURN fps = %d, want 60", got)
	}

	// 4 Mbps TURN (max_kbps=3200): 2.304M auto (72%), 2.56M explicit cap (80%), 1.8M file transfer, 60 fps unlocked.
	if got := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, false, 100, 0, 3200); got != 2_304_000 {
		t.Fatalf("4M auto effective bitrate = %d, want 2304000", got)
	}
	if got := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, false, 100, 3_000, 3200); got != 2_560_000 {
		t.Fatalf("4M 3M-explicit effective bitrate = %d, want 2560000", got)
	}
	if got := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, true, 100, 100_000, 3200); got != 1_800_000 {
		t.Fatalf("4M file transfer bitrate = %d, want 1800000", got)
	}
	if got := effectiveVideoFPSWithRelayCap(protocol.VideoCodecVP9, 120, 1920, 1080, true, 120, 3200); got != 60 {
		t.Fatalf("4M TURN fps = %d, want 60", got)
	}
	// 6 Mbps tight boundary caps auto at 75% (4.5M) and explicit at 80% (4.8M); 10 Mbps (> 6M) honors full 10M and caps at 60 fps (< 16M).
	if got := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, false, 100, 0, 6000); got != 4_500_000 {
		t.Fatalf("6M TURN auto = %d, want 4500000", got)
	}
	if got := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, false, 100, 6_000, 6000); got != 4_800_000 {
		t.Fatalf("6M TURN explicit cap = %d, want 4800000", got)
	}
	if got := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, false, 100, 10_000, 10000); got != 10_000_000 {
		t.Fatalf("10M TURN explicit cap = %d, want 10000000", got)
	}
	if got := effectiveVideoFPSWithRelayCap(protocol.VideoCodecAV1, 120, 1920, 1080, true, 120, 10000); got != 60 {
		t.Fatalf("10M TURN fps = %d, want 60", got)
	}

	// 20 Mbps TURN (max_kbps=16000): 12M 1080p60 auto, 16M cap, up to 120 fps.
	if got := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, false, 100, 0, 16000); got != 12_000_000 {
		t.Fatalf("20M TURN 1080p60 auto = %d, want 12000000", got)
	}
	if got := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, false, 100, 50_000, 16000); got != 16_000_000 {
		t.Fatalf("20M TURN 50M-clamped = %d, want 16000000", got)
	}
	if got := effectiveVideoFPSWithRelayCap(protocol.VideoCodecAV1, 60, 1920, 1080, true, 60, 16000); got != 60 {
		t.Fatalf("20M TURN fps = %d, want 60", got)
	}

	// 200 Mbps TURN (max_kbps=160000) & 1 Gbps TURN (max_kbps=800000): unlock P2P-grade bitrate & 120 fps!
	if got := effectiveVideoBitrateForFPSWithRelayCap(2560, 1440, 120, true, false, 100, 0, 160000); got != 20_800_000 {
		t.Fatalf("200M TURN 1440p120 auto = %d, want 20800000", got)
	}
	if got := effectiveVideoBitrateForFPSWithRelayCap(2560, 1440, 120, true, false, 100, 100_000, 800000); got != 100_000_000 {
		t.Fatalf("1G TURN 1440p120 100M manual = %d, want 100000000", got)
	}
	if got := effectiveVideoFPSWithRelayCap(protocol.VideoCodecAV1, 120, 2560, 1440, true, 120, 800000); got != 120 {
		t.Fatalf("1G TURN fps = %d, want 120", got)
	}
	// P2P mode ignores TURN node cap.
	if got := effectiveVideoBitrateForFPSWithRelayCap(2560, 1440, 60, false, false, 100, 50_000, 2400); got != 50_000_000 {
		t.Fatalf("P2P ignores TURN node cap = %d, want 50000000", got)
	}

	// Uncapped custom TURN node (Custom: true, MaxKbps: 0) resolves to
	// DefaultUncappedCustomTURNMaxKbps (100 Mbps), unlocking 60/120 fps,
	// P2P-grade auto bitrate (12M 1080p / 16M 1440p), and Sharp Text 4:4:4.
	customCreds := client.ICECredentials{
		TurnNodes: []client.TURNNode{
			{Host: "custom-vps.example", Custom: true, MaxKbps: 0, URLs: []string{"turn:custom-vps.example:3478?transport=udp"}},
		},
	}
	nodeCap := client.TURNNodeMaxKbps(customCreds, "custom-vps.example")
	if nodeCap != client.DefaultUncappedCustomTURNMaxKbps {
		t.Fatalf("uncapped custom TURNNodeMaxKbps = %d, want %d", nodeCap, client.DefaultUncappedCustomTURNMaxKbps)
	}
	if got := effectiveVideoFPSWithRelayCap(protocol.VideoCodecVP9, 120, 1920, 1080, true, 120, nodeCap); got != 120 {
		t.Fatalf("uncapped custom TURN fps = %d, want 120", got)
	}
	if got := effectiveVideoBitrateForFPSWithRelayCap(1920, 1080, 60, true, false, 100, 0, nodeCap); got != 12_000_000 {
		t.Fatalf("uncapped custom TURN 1080p60 auto bitrate = %d, want 12000000", got)
	}
	if got := effectiveVideoBitrateForFPSWithRelayCap(2560, 1440, 60, true, false, 100, 0, nodeCap); got != 16_000_000 {
		t.Fatalf("uncapped custom TURN 1440p60 auto bitrate = %d, want 16000000", got)
	}
	if !effectiveChroma444WithRelayCap(protocol.VideoSettings{ChromaSubsampling: protocol.ChromaSubsampling444}, protocol.VideoCodecVP9, "libvpx-vp9", true, nodeCap) {
		t.Fatal("uncapped custom TURN must unlock Sharp Text 4:4:4 on libvpx-vp9")
	}
	// Official 4M node (MaxKbps: 3200) keeps 4:4:4 disabled and 2.4M/30fps caps.
	if effectiveChroma444WithRelayCap(protocol.VideoSettings{ChromaSubsampling: protocol.ChromaSubsampling444}, protocol.VideoCodecVP9, "libvpx-vp9", true, 3200) {
		t.Fatal("4M official TURN must keep Sharp Text 4:4:4 disabled")
	}
}

func TestHighFPSAutoBitrateBumpRespectsCapsAndExplicitMaxBitrate(t *testing.T) {
	// 60 fps uses resolution baselines unchanged.
	if got := effectiveVideoBitrateForFPS(1920, 1080, 60, false, false, 100, 0); got != 12_000_000 {
		t.Fatalf("1080p60 P2P auto = %d, want 12000000", got)
	}
	if got := effectiveVideoBitrateForFPS(2560, 1440, 60, false, false, 100, 0); got != 16_000_000 {
		t.Fatalf("1440p60 P2P auto = %d, want 16000000", got)
	}

	// >= 90 fps P2P auto receives a 1.3x bump.
	if got := effectiveVideoBitrateForFPS(1920, 1080, 90, false, false, 100, 0); got != 15_600_000 {
		t.Fatalf("1080p90 P2P auto = %d, want 15600000", got)
	}
	if got := effectiveVideoBitrateForFPS(1920, 1080, 120, false, false, 100, 0); got != 15_600_000 {
		t.Fatalf("1080p120 P2P auto = %d, want 15600000", got)
	}
	if got := effectiveVideoBitrateForFPS(2560, 1440, 120, false, false, 100, 0); got != 20_800_000 {
		t.Fatalf("1440p120 P2P auto = %d, want 20800000", got)
	}
	if got := effectiveVideoBitrateForFPS(1280, 720, 90, false, false, 100, 0); got != 10_400_000 {
		t.Fatalf("720p90 P2P auto = %d, want 10400000", got)
	}

	// TURN relay, file transfers, and explicit maxBitrateKbps are never exceeded by the 90/120fps bump.
	if got := effectiveVideoBitrateForFPS(1920, 1080, 120, true, false, 100, 0); got != 2_304_000 {
		t.Fatalf("1080p120 TURN auto = %d, want 2304000", got)
	}
	if got := effectiveVideoBitrateForFPS(2560, 1440, 120, false, true, 100, 0); got != 4_000_000 {
		t.Fatalf("1440p120 P2P file transfer = %d, want 4000000", got)
	}
	if got := effectiveVideoBitrateForFPS(1920, 1080, 120, true, true, 100, 0); got != 1_800_000 {
		t.Fatalf("1080p120 TURN file transfer = %d, want 1800000", got)
	}
	if got := effectiveVideoBitrateForFPS(2560, 1440, 120, false, false, 100, 10_000); got != 10_000_000 {
		t.Fatalf("1440p120 explicit 10M cap = %d, want 10000000", got)
	}
}

// 90/120 fps used to be accepted verbatim even when the captured monitor only
// refreshes at 60 Hz (field log: "video settings fps=120 ... refresh_hz=60" ->
// "video encoder started ... fps=120"). DXGI / ScreenCaptureKit never deliver
// more than the refresh rate, so the encoder budgeted each real frame for 120
// fps (half the bits) without any extra motion.
func TestEffectiveVideoFPSClampsToMonitorRefresh(t *testing.T) {
	cases := []struct {
		requested, refresh int
		relay              bool
		want               int
	}{
		{120, 60, false, 60},
		{90, 60, false, 60},
		{120, 144, false, 120},
		{120, 120, false, 120},
		{90, 120, false, 90},
		{120, 75, false, 75},
		{60, 60, false, 60},
		{120, 0, false, 120}, // unknown refresh is not clamped
		{120, 60, true, 60},
		{120, 120, true, 60},
		{30, 60, false, 30},
	}
	for _, tc := range cases {
		if got := effectiveVideoFPS(protocol.VideoCodecAV1, tc.requested, 1920, 1080, tc.relay, tc.refresh); got != tc.want {
			t.Errorf("effectiveVideoFPS(req=%d, refresh=%d, relay=%v) = %d, want %d", tc.requested, tc.refresh, tc.relay, got, tc.want)
		}
	}
}

func TestNarrowTURNCapsFrameSizeTo1080pWhileWideTURNAndP2PKeep1440p(t *testing.T) {
	// Narrow TURN (<= 4 Mbps) caps 1440p and 4K unconditionally to <= 1920x1080
	// preserving aspect ratio (even when clients send explicit native monitor WxH).
	w, h := videoFrameSizeForCodecWithRelayCap(protocol.VideoSettings{Width: 2560, Height: 1440}, true, protocol.VideoCodecAV1, 3200)
	if w != 1920 || h != 1080 {
		t.Fatalf("4M TURN 1440p = %dx%d, want 1920x1080", w, h)
	}
	w, h = videoFrameSizeForCodecWithRelayCap(protocol.VideoSettings{Width: 3840, Height: 2160}, true, protocol.VideoCodecVP9, 2400)
	if w != 1920 || h != 1080 {
		t.Fatalf("3M TURN 4K = %dx%d, want 1920x1080", w, h)
	}
	// Legacy official node (relayNodeMaxKbps == 0 -> 3.2 Mbps default) also caps to 1920x1080.
	w, h = videoFrameSizeForCodecWithRelayCap(protocol.VideoSettings{Width: 2560, Height: 1440}, true, protocol.VideoCodecAV1, 0)
	if w != 1920 || h != 1080 {
		t.Fatalf("legacy TURN 1440p = %dx%d, want 1920x1080", w, h)
	}
	// 16:10 display preserves aspect ratio with even dimensions.
	w, h = videoFrameSizeForCodecWithRelayCap(protocol.VideoSettings{Width: 2560, Height: 1600}, true, protocol.VideoCodecAV1, 3200)
	if w != 1728 || h != 1080 {
		t.Fatalf("4M TURN 2560x1600 = %dx%d, want 1728x1080", w, h)
	}
	// Smaller explicit resolutions (e.g. 720p) are never upscaled.
	w, h = videoFrameSizeForCodecWithRelayCap(protocol.VideoSettings{Width: 1280, Height: 720}, true, protocol.VideoCodecAV1, 3200)
	if w != 1280 || h != 720 {
		t.Fatalf("4M TURN 720p = %dx%d, want 1280x720", w, h)
	}
	// Wide TURN (> 4 Mbps, e.g. 16M or uncapped 100M custom TURN) and P2P keep 2560x1440.
	w, h = videoFrameSizeForCodecWithRelayCap(protocol.VideoSettings{Width: 2560, Height: 1440}, true, protocol.VideoCodecAV1, 16000)
	if w != 2560 || h != 1440 {
		t.Fatalf("16M TURN 1440p = %dx%d, want 2560x1440", w, h)
	}
	w, h = videoFrameSizeForCodecWithRelayCap(protocol.VideoSettings{Width: 2560, Height: 1440}, true, protocol.VideoCodecAV1, client.DefaultUncappedCustomTURNMaxKbps)
	if w != 2560 || h != 1440 {
		t.Fatalf("100M custom TURN 1440p = %dx%d, want 2560x1440", w, h)
	}
	w, h = videoFrameSizeForCodecWithRelayCap(protocol.VideoSettings{Width: 2560, Height: 1440}, false, protocol.VideoCodecAV1, 3200)
	if w != 2560 || h != 1440 {
		t.Fatalf("P2P 1440p = %dx%d, want 2560x1440", w, h)
	}
}

func TestApplyVideoSettingsSharpText444OnHighBWTURNAndScaleReset(t *testing.T) {
	ls := &liveSession{
		agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		monitors: []capture.Monitor{{
			ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60, Primary: true,
		}},
		monitorsAt:   time.Now(),
		videoChanged: make(chan struct{}, 4),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
	}
	ls.setVideoCodec(protocol.VideoCodecAV1)
	ls.relayTransport.Store(true)
	ls.relayMaxBitrateKbps.Store(3200)
	ls.videoBitrateScale.Store(100)

	// Narrow 4M TURN: 4:4:4 must NOT auto-switch AV1 -> VP9.
	narrow := ls.applyVideoSettings(&protocol.VideoSettings{
		Width: 1920, Height: 1080, FPS: 60, Codec: protocol.VideoCodecAV1, ChromaSubsampling: protocol.ChromaSubsampling444,
	})
	if narrow.Codec != protocol.VideoCodecAV1 {
		t.Fatalf("narrow 4M TURN 4:4:4 switched codec to %s, want av1", narrow.Codec)
	}

	// High-BW TURN (>= 12 Mbps): explicit AV1 must NOT be hijacked by 4:4:4.
	ls.relayMaxBitrateKbps.Store(client.DefaultUncappedCustomTURNMaxKbps)
	explicitAV1 := ls.applyVideoSettings(&protocol.VideoSettings{
		Width: 1920, Height: 1080, FPS: 60, Codec: protocol.VideoCodecAV1, ChromaSubsampling: protocol.ChromaSubsampling444,
	})
	if explicitAV1.Codec != protocol.VideoCodecAV1 {
		t.Fatalf("explicit AV1 with 4:4:4 hijacked to %s, want av1", explicitAV1.Codec)
	}

	// High-BW TURN (>= 12 Mbps, e.g. 100M uncapped custom TURN): Auto + 4:4:4 auto-switches to VP9 (P2-9).
	ls.videoBitrateScale.Store(55)
	wide := ls.applyVideoSettings(&protocol.VideoSettings{
		Width: 1920, Height: 1080, FPS: 60, Codec: protocol.VideoCodecAuto, ChromaSubsampling: protocol.ChromaSubsampling444,
	})
	if wide.Codec != protocol.VideoCodecVP9 {
		t.Fatalf("100M TURN Auto + 4:4:4 codec = %s, want vp9", wide.Codec)
	}
	// Codec change must also reset videoBitrateScale back to 100 (P2-10).
	if got := int(ls.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("scale after codec change = %d, want 100", got)
	}

	// Resolution change resets scale back to 100 (P2-10).
	ls.videoBitrateScale.Store(60)
	ls.applyVideoSettings(&protocol.VideoSettings{Width: 1280, Height: 720, FPS: 60, Codec: protocol.VideoCodecVP9})
	if got := int(ls.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("scale after resolution change = %d, want 100", got)
	}

	// FPS change resets scale back to 100 (P2-10).
	ls.videoBitrateScale.Store(65)
	ls.applyVideoSettings(&protocol.VideoSettings{Width: 1280, Height: 720, FPS: 30, Codec: protocol.VideoCodecVP9})
	if got := int(ls.videoBitrateScale.Load()); got != 100 {
		t.Fatalf("scale after FPS change = %d, want 100", got)
	}
}

func TestDetectRelayTransportRefreshesTURNNodeBitrateCap(t *testing.T) {
	creds := client.ICECredentials{
		TurnNodes: []client.TURNNode{
			{Host: "custom.turn.example", Custom: true, MaxKbps: 0, URLs: []string{"turn:custom.turn.example:3478?transport=udp"}},
			{Host: "43.139.148.5", Custom: false, MaxKbps: 3200, URLs: []string{"turn:43.139.148.5:3478?transport=udp"}},
			{Host: "legacy.turn.example", Custom: false, MaxKbps: 0, URLs: []string{"turn:legacy.turn.example:3478?transport=udp"}},
		},
	}
	fakeLookup := func(host string) ([]net.IP, error) {
		switch host {
		case "custom.turn.example":
			return []net.IP{net.ParseIP("198.51.100.10")}, nil
		case "legacy.turn.example":
			return []net.IP{net.ParseIP("203.0.113.20")}, nil
		default:
			return nil, nil
		}
	}

	// Start with controller preferring 100M custom TURN, then ICE actually falls back to 43.139.148.5 (3.2M official).
	ls := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		iceCreds:     creds,
		videoChanged: make(chan struct{}, 2),
		headless:     true, // skip control channel send in unit test
	}
	ls.relayTransport.Store(true)
	ls.relayMaxBitrateKbps.Store(client.DefaultUncappedCustomTURNMaxKbps)
	ls.videoBitrateScale.Store(70)
	ls.bitrateCeilingScale = 80

	relay, changed, capKbps := ls.applySelectedCandidatePair(
		webrtc.ICECandidateTypeRelay, "43.139.148.5",
		webrtc.ICECandidateTypeSrflx, "192.0.2.99",
		fakeLookup,
	)
	if !relay || !changed || capKbps != 3200 || ls.relayMaxBitrateKbps.Load() != 3200 {
		t.Fatalf("fallback to 43.139.148.5 = (relay=%v, changed=%v, cap=%d, stored=%d), want (true, true, 3200, 3200)",
			relay, changed, capKbps, ls.relayMaxBitrateKbps.Load())
	}
	if ls.videoBitrateScale.Load() != 100 || ls.bitrateCeilingScale != 0 {
		t.Fatalf("fallback did not reset scale/ceiling: scale=%d ceiling=%d", ls.videoBitrateScale.Load(), ls.bitrateCeilingScale)
	}
	select {
	case <-ls.videoChanged:
	default:
		t.Fatal("TURN node cap change did not trigger video reconfigure")
	}

	// DNS-matched custom node restores 100M cap.
	relay, changed, capKbps = ls.applySelectedCandidatePair(
		webrtc.ICECandidateTypeHost, "10.0.0.2",
		webrtc.ICECandidateTypeRelay, "198.51.100.10",
		fakeLookup,
	)
	if !relay || !changed || capKbps != client.DefaultUncappedCustomTURNMaxKbps {
		t.Fatalf("DNS-matched custom TURN = (relay=%v, changed=%v, cap=%d), want (true, true, %d)",
			relay, changed, capKbps, client.DefaultUncappedCustomTURNMaxKbps)
	}
	<-ls.videoChanged

	// DNS-matched legacy official node (MaxKbps: 0) resets cap from 100_000 back to 0 (3.2M default).
	relay, changed, capKbps = ls.applySelectedCandidatePair(
		webrtc.ICECandidateTypeRelay, "203.0.113.20",
		webrtc.ICECandidateTypeHost, "10.0.0.3",
		fakeLookup,
	)
	if !relay || !changed || capKbps != 0 || ls.relayMaxBitrateKbps.Load() != 0 {
		t.Fatalf("fallback to legacy official TURN = (relay=%v, changed=%v, cap=%d, stored=%d), want (true, true, 0, 0)",
			relay, changed, capKbps, ls.relayMaxBitrateKbps.Load())
	}
}

func TestApplySelectedCandidatePairReevaluatesAutoCodecOnTURNResolutionCap(t *testing.T) {
	videoCodecSupportMu.Lock()
	prevLoaded := videoCodecSupportLoaded
	prevData := videoCodecSupportData
	prevNeg := videoCodecSupportNegUntil
	videoCodecSupportLoaded = true
	videoCodecSupportNegUntil = time.Time{}
	videoCodecSupportData = videoCodecSupport{
		codecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		encoders: map[protocol.VideoCodec]string{
			protocol.VideoCodecAV1: "libsvtav1",
			protocol.VideoCodecVP9: "libvpx-vp9",
		},
		encoderCandidates: map[protocol.VideoCodec][]string{
			protocol.VideoCodecAV1: {"libsvtav1"},
			protocol.VideoCodecVP9: {"libvpx-vp9"},
		},
	}
	videoCodecSupportMu.Unlock()
	t.Cleanup(func() {
		videoCodecSupportMu.Lock()
		videoCodecSupportLoaded = prevLoaded
		videoCodecSupportData = prevData
		videoCodecSupportNegUntil = prevNeg
		videoCodecSupportMu.Unlock()
	})

	creds := client.ICECredentials{
		TurnNodes: []client.TURNNode{
			{Host: "43.139.148.5", Custom: false, MaxKbps: 3200, URLs: []string{"turn:43.139.148.5:3478?transport=udp"}},
		},
	}
	ls := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		iceCreds:     creds,
		videoChanged: make(chan struct{}, 4),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		monitors: []capture.Monitor{{
			ID: 0, Bounds: image.Rect(0, 0, 2560, 1440), RefreshRate: 60, Primary: true,
		}},
		monitorsAt: time.Now(),
	}
	ls.monitorID.Store(0)
	ls.setVideoCodec(protocol.VideoCodecAV1)

	// Start in P2P Auto mode on 1440p60: software SVT-AV1 at >1080p60 picks VP9.
	ls.applyVideoSettings(&protocol.VideoSettings{Width: 2560, Height: 1440, FPS: 60, Codec: protocol.VideoCodecAuto})
	if got := ls.currentVideoCodec(); got != protocol.VideoCodecVP9 {
		t.Fatalf("initial P2P 1440p60 auto codec = %s, want vp9", got)
	}

	// Switch to 3.2 Mbps TURN (caps resolution to 1080p60): applySelectedCandidatePair
	// must re-evaluate Auto codec with the new relay/cap state.
	ls.applySelectedCandidatePair(
		webrtc.ICECandidateTypeRelay, "43.139.148.5",
		webrtc.ICECandidateTypeSrflx, "192.0.2.99",
		nil,
	)
	wantAfterTURN := autoVideoCodecForHost(
		ls.videoCodecs, "libsvtav1", 1920, 1080, 60,
		runtime.NumCPU(),
		runtime.GOARCH,
	)
	if got := ls.currentVideoCodec(); got != wantAfterTURN {
		t.Fatalf("post-TURN 1080p60 auto codec = %s, want %s", got, wantAfterTURN)
	}
}

func TestVideoQualityCeilingSeparatesSoftwareHardwareAndSharpText444(t *testing.T) {
	// Software encoders (libvpx-vp9, libvpx, libaom-av1) cap desktop quality
	// ceiling at 0.20 bpp (1080p60 = 24.88M, 1440p60 = 44.24M) even when user
	// bitrate_cap_mbps is 100 Mbps.
	for _, enc := range []string{"libvpx-vp9", "libvpx", "libaom-av1"} {
		if got := effectiveVideoBitrateForEncoderWithRelayCap(1920, 1080, 60, enc, false, false, false, 100, 100_000, 0); got != 24_883_200 {
			t.Errorf("%s 1080p60 100M cap = %d, want 24883200 (0.20 bpp)", enc, got)
		}
		if got := effectiveVideoBitrateForEncoderWithRelayCap(2560, 1440, 60, enc, false, false, false, 100, 100_000, 0); got != 44_236_800 {
			t.Errorf("%s 1440p60 100M cap = %d, want 44236800 (0.20 bpp)", enc, got)
		}
	}
	// CPU libsvtav1 keeps 24.88 Mbps at 1080p60 and caps above 1080p at
	// 24 Mbps (1440p60) / 28 Mbps (1440p90) / 32 Mbps (1440p120) / 36 Mbps
	// (4K60) / 42 Mbps (4K90), scaling sub-linearly above 60 fps so 2K/4K
	// high-FPS motion stays crisp without 36-48 Mbps WAN keyframe bursts.
	casesSVT := []struct {
		name        string
		w, h, fps   int
		wantBitrate int
	}{
		{"1080p60 100M", 1920, 1080, 60, 24_883_200},
		{"1440p60 100M", 2560, 1440, 60, 24_000_000},
		{"1440p30 100M", 2560, 1440, 30, 12_000_000},
		{"1440p90 100M", 2560, 1440, 90, 28_000_000},
		{"1440p120 100M", 2560, 1440, 120, 32_000_000},
		{"4K60 100M", 3840, 2160, 60, 36_000_000},
		{"4K90 100M", 3840, 2160, 90, 42_000_000},
	}
	for _, tc := range casesSVT {
		if got := effectiveVideoBitrateForEncoderWithRelayCap(tc.w, tc.h, tc.fps, "libsvtav1", false, false, false, 100, 100_000, 0); got != tc.wantBitrate {
			t.Errorf("libsvtav1 %s = %d, want %d", tc.name, got, tc.wantBitrate)
		}
	}
	// At >= 2K in Motion/Gaming mode, libsvtav1 enables 8x2 = 16 tall parallel
	// tiles (tile-columns=3:tile-rows=1) to cut horizontal tile seams from 3 to 1
	// during vertical scrolling while 1080p keeps tile-columns=2:tile-rows=1.
	svt2K := strings.Join(videoEncoderArgsWithDimensions(protocol.VideoCodecAV1, "libsvtav1", 2560, 24_000_000, 60, false), " ")
	if !strings.Contains(svt2K, "tile-columns=3:tile-rows=1:") {
		t.Fatalf("libsvtav1 2K60 missing 8x2 tall tile grid (tile-columns=3:tile-rows=1): %s", svt2K)
	}
	svt1080 := strings.Join(videoEncoderArgsWithDimensions(protocol.VideoCodecAV1, "libsvtav1", 1920, 24_000_000, 60, false), " ")
	if !strings.Contains(svt1080, "tile-columns=2:tile-rows=1:") {
		t.Fatalf("libsvtav1 1080p60 should retain tile-columns=2:tile-rows=1: %s", svt1080)
	}

	// CPU libvpx-vp9 SharpText 4:4:4 caps at <= 24 Mbps (1080p60) and <= 32 Mbps
	// (1440p60), scaling proportionally with FPS so 100M cap stays crisp without
	// creating a 66.4 Mbps CPU cliff.
	cases444 := []struct {
		name        string
		w, h, fps   int
		maxKbps     int
		wantBitrate int
	}{
		{"1080p60 100M", 1920, 1080, 60, 100_000, 24_000_000},
		{"1080p30 100M", 1920, 1080, 30, 100_000, 12_000_000},
		{"1080p120 100M", 1920, 1080, 120, 100_000, 48_000_000},
		{"1440p60 100M", 2560, 1440, 60, 100_000, 32_000_000},
		{"1440p30 100M", 2560, 1440, 30, 100_000, 16_000_000},
		{"1440p120 100M", 2560, 1440, 120, 100_000, 64_000_000},
		{"720p60 100M", 1280, 720, 60, 100_000, 11_059_200},
		{"1440p60 auto", 2560, 1440, 60, 0, 16_000_000},
		{"1440p30 auto", 2560, 1440, 30, 0, 16_000_000},
	}
	for _, tc := range cases444 {
		if got := effectiveVideoBitrateForEncoderWithRelayCap(tc.w, tc.h, tc.fps, "libvpx-vp9", true, false, false, 100, tc.maxKbps, 0); got != tc.wantBitrate {
			t.Errorf("VP9-444 %s = %d, want %d", tc.name, got, tc.wantBitrate)
		}
	}

	// Hardware encoders keep the full 0.30 bpp quality ceiling.
	for _, enc := range []string{"av1_nvenc", "av1_qsv", "av1_amf", "av1_mf"} {
		if got := effectiveVideoBitrateForEncoderWithRelayCap(1920, 1080, 60, enc, false, false, false, 100, 100_000, 0); got != 37_324_800 {
			t.Errorf("%s 1080p60 100M cap = %d, want 37324800 (0.30 bpp)", enc, got)
		}
		if got := effectiveVideoBitrateForEncoderWithRelayCap(2560, 1440, 60, enc, false, false, false, 100, 100_000, 0); got != 66_355_200 {
			t.Errorf("%s 1440p60 100M cap = %d, want 66355200 (0.30 bpp)", enc, got)
		}
	}
}

func TestApplySelectedCandidatePairSerializesCachesDNSAndHandlesRelayToP2P(t *testing.T) {
	creds := client.ICECredentials{
		TurnNodes: []client.TURNNode{
			{Host: "turn.cached.example", Custom: false, MaxKbps: 3200, URLs: []string{"turn:turn.cached.example:3478?transport=udp"}},
		},
	}
	var lookups atomic.Int32
	countingLookup := func(host string) ([]net.IP, error) {
		lookups.Add(1)
		if host == "turn.cached.example" {
			return []net.IP{net.ParseIP("198.51.100.42")}, nil
		}
		return nil, nil
	}
	ls := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		iceCreds:     creds,
		videoChanged: make(chan struct{}, 8),
		headless:     true,
	}

	// Concurrent Relay candidate applications must serialize cleanly and hit DNS cache.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ls.applySelectedCandidatePair(
				webrtc.ICECandidateTypeRelay, "198.51.100.42",
				webrtc.ICECandidateTypeSrflx, "203.0.113.5",
				countingLookup,
			)
		}()
	}
	wg.Wait()
	if !ls.relayTransport.Load() || ls.relayMaxBitrateKbps.Load() != 3200 {
		t.Fatalf("after relay selection: relay=%v cap=%d", ls.relayTransport.Load(), ls.relayMaxBitrateKbps.Load())
	}
	if got := lookups.Load(); got != 1 {
		t.Fatalf("TURN DNS lookup count = %d, want 1 (cached per session)", got)
	}

	// Subsequent ICE pair transition Relay -> P2P clears relayTransport cleanly.
	relay, changed, _ := ls.applySelectedCandidatePair(
		webrtc.ICECandidateTypeSrflx, "192.0.2.10",
		webrtc.ICECandidateTypeSrflx, "203.0.113.5",
		countingLookup,
	)
	if relay || !changed || ls.relayTransport.Load() {
		t.Fatalf("Relay->P2P transition = (relay=%v, changed=%v, stored=%v), want (false, true, false)",
			relay, changed, ls.relayTransport.Load())
	}
}

func TestOfferHEVC444NegotiationAndAuto444HardwareFirstGuardrail(t *testing.T) {
	caps444 := &protocol.VideoCodecCapabilities{HEVC444: true, H264High: true}
	caps420 := &protocol.VideoCodecCapabilities{HEVC444: false, H264High: true}

	// At SDP Offer arrival (videoSettings == nil), mutual HEVC444 + SDP profile-id=4 must negotiate HEVC444Fmtp.
	if !shouldNegotiateOfferHEVC444(nil, caps444, caps444, true) {
		t.Fatal("expected nil videoSettings at SDP Offer time to negotiate HEVC444 when mutually supported")
	}
	if shouldNegotiateOfferHEVC444(nil, caps444, caps420, true) {
		t.Fatal("expected non-444 remote peer to stay on HEVC Main")
	}
	if shouldNegotiateOfferHEVC444(nil, caps444, caps444, false) {
		t.Fatal("expected SDP without profile-id=4 to stay on HEVC Main")
	}

	// Legacy Auto + 4:4:4 must never downgrade hardware HEVC to software VP9 4:4:4,
	// and must never auto-select software VP9 4:4:4 at 4K60 (> 1080p60 pixel rate).
	hevcAndVP9 := []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecVP9}
	if got := resolveAutoChroma444Codec(hevcAndVP9, true, 3840, 2160, 60); got != protocol.VideoCodecHEVC {
		t.Fatalf("4K60 Auto+444 with negotiated HEVC444 = %s, want hevc", got)
	}
	if got := resolveAutoChroma444Codec(hevcAndVP9, false, 1920, 1080, 60); got != protocol.VideoCodecAuto {
		t.Fatalf("1080p60 Auto+444 with HEVC 4:2:0 only = %s, want auto (keep HW HEVC, do not downgrade to SW VP9)", got)
	}
	royaltyFree := []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9}
	if got := resolveAutoChroma444Codec(royaltyFree, false, 3840, 2160, 60); got != protocol.VideoCodecAuto {
		t.Fatalf("4K60 Auto+444 without HEVC = %s, want auto (must not auto-hijack 4K60 into CPU VP9 4:4:4)", got)
	}
	if got := resolveAutoChroma444Codec(royaltyFree, false, 1920, 1080, 60); got != protocol.VideoCodecVP9 {
		t.Fatalf("1080p60 Auto+444 without HEVC = %s, want vp9", got)
	}
}

func TestExplicitAV1RequestKeepsAV1OnlyWhenSustainable(t *testing.T) {
	prevProbe := probeNativeEncoderFn
	probeNativeEncoderFn = func(codec media.Codec, chroma444 bool) (string, bool) {
		switch codec {
		case media.CodecHEVC:
			return "hevc_videotoolbox", true
		case media.CodecH264:
			return "h264_videotoolbox", true
		}
		return "", false
	}
	t.Cleanup(func() { probeNativeEncoderFn = prevProbe })

	hevcAndVP9 := []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecVP9}

	// Explicit 2K/4K AV1 requests must be honored even when AV1 uses software
	// SVT-AV1 (Auto mode still prefers hardware HEVC via autoVideoCodecForHost).
	if got := resolveRequestedVideoCodec(protocol.VideoCodecAV1, hevcAndVP9, "libsvtav1", 3840, 2160, 60, 8, "arm64"); got != protocol.VideoCodecAV1 {
		t.Fatalf("4K60 explicit AV1 with software SVT-AV1 = %s, want av1", got)
	}
	// 1080p60 software SVT-AV1 on a strong CPU is sustainable: keep AV1.
	if got := resolveRequestedVideoCodec(protocol.VideoCodecAV1, hevcAndVP9, "libsvtav1", 1920, 1080, 60, 12, "arm64"); got != protocol.VideoCodecAV1 {
		t.Fatalf("1080p60 explicit AV1 with software SVT-AV1 = %s, want av1", got)
	}
	// Hardware AV1 encoders (NVENC/AMF/QSV) sustain 4K60: keep AV1.
	if got := resolveRequestedVideoCodec(protocol.VideoCodecAV1, hevcAndVP9, "av1_nvenc", 3840, 2160, 60, 8, "amd64"); got != protocol.VideoCodecAV1 {
		t.Fatalf("4K60 explicit AV1 with av1_nvenc = %s, want av1", got)
	}
	// No hardware HEVC/H264 to fall back to: never downgrade AV1 to another
	// software codec just to change the label.
	royaltyFree := []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8}
	if got := resolveRequestedVideoCodec(protocol.VideoCodecAV1, royaltyFree, "libsvtav1", 3840, 2160, 60, 8, "arm64"); got != protocol.VideoCodecAV1 {
		t.Fatalf("4K60 explicit AV1 without hardware fallback = %s, want av1", got)
	}
	// Other explicit codec requests are untouched.
	if got := resolveRequestedVideoCodec(protocol.VideoCodecVP9, royaltyFree, "libsvtav1", 3840, 2160, 60, 8, "arm64"); got != protocol.VideoCodecVP9 {
		t.Fatalf("explicit VP9 request = %s, want vp9", got)
	}
}

func TestExplicitAV1RequestHonoredAt2KAnd4K(t *testing.T) {
	prevProbe := probeNativeEncoderFn
	probeNativeEncoderFn = func(codec media.Codec, chroma444 bool) (string, bool) {
		switch codec {
		case media.CodecHEVC:
			return "nvenc-d3d11", true
		case media.CodecH264:
			return "nvenc-d3d11", true
		}
		return "", false
	}
	t.Cleanup(func() { probeNativeEncoderFn = prevProbe })

	codecs := []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264, protocol.VideoCodecVP9}
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"2K60", 2560, 1440},
		{"4K60", 3840, 2160},
	} {
		if got := resolveRequestedVideoCodec(protocol.VideoCodecAV1, codecs, "libsvtav1", tc.w, tc.h, 60, 16, "amd64"); got != protocol.VideoCodecAV1 {
			t.Fatalf("%s explicit AV1 with software SVT-AV1 = %s, want av1", tc.name, got)
		}
		// Auto mode must still prefer hardware HEVC over software SVT-AV1 at 2K/4K.
		if got := autoVideoCodecForHost(codecs, "libsvtav1", tc.w, tc.h, 60, 16, "amd64"); got != protocol.VideoCodecHEVC {
			t.Fatalf("%s Auto codec = %s, want hevc", tc.name, got)
		}
	}
}

func TestVP8DropThresholdOmittedFor60FPSAndLowBitrateToPreventVBVStarvation(t *testing.T) {
	// Narrow TURN 30fps @ 2.8 Mbps keeps -drop-threshold 20 and 250ms VBV.
	turn30 := strings.Join(videoEncoderArgs(protocol.VideoCodecVP8, "libvpx", 2_800_000, 30), " ")
	if !strings.Contains(turn30, "-drop-threshold 20") || !strings.Contains(turn30, "-bufsize 700000") {
		t.Fatalf("VP8 2.8M@30fps should retain narrow TURN drop-threshold/250ms VBV: %s", turn30)
	}

	// Low-bitrate 60fps (e.g. post-ABR 746K or 3.73M @ 60fps) and <2M @ 30fps must
	// omit -drop-threshold and use 500ms VBV so libvpx does not drop 29-93% of frames
	// during typing/cursor motion.
	cases := []struct {
		name        string
		bitrate     int
		fps         int
		wantBufsize string
	}{
		{"746K_60fps", 746_496, 60, "-bufsize 500000"},
		{"3.73M_60fps", 3_732_480, 60, "-bufsize 1866240"},
		{"1.4M_30fps", 1_400_000, 30, "-bufsize 700000"},
	}
	for _, tc := range cases {
		args := strings.Join(videoEncoderArgs(protocol.VideoCodecVP8, "libvpx", tc.bitrate, tc.fps), " ")
		if strings.Contains(args, "-drop-threshold") {
			t.Fatalf("%s unexpectedly enabled -drop-threshold: %s", tc.name, args)
		}
		if !strings.Contains(args, tc.wantBufsize) {
			t.Fatalf("%s missing 500ms %s: %s", tc.name, tc.wantBufsize, args)
		}
	}
}
