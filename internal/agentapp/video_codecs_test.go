package agentapp

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

func resetVideoCodecSupportCacheForTest(t *testing.T) {
	t.Helper()
	origFind := findFFmpegCandidates
	origProbe := probeFFmpegEncodersFn
	origProbeHW := probeHardwareEncoderFn
	origProbeNative := probeNativeEncoderFn
	origNow := videoCodecNow
	probeNativeEncoderFn = func(media.Codec, bool) (string, bool) { return "", false }
	reset := func() {
		videoCodecSupportMu.Lock()
		videoCodecSupportLoaded = false
		videoCodecSupportData = videoCodecSupport{}
		videoCodecSupportNegUntil = time.Time{}
		videoCodecSupportMu.Unlock()
	}
	reset()
	t.Cleanup(func() {
		findFFmpegCandidates = origFind
		probeFFmpegEncodersFn = origProbe
		probeHardwareEncoderFn = origProbeHW
		probeNativeEncoderFn = origProbeNative
		videoCodecNow = origNow
		reset()
	})
}

func TestVideoCodecSupportFallsBackAcrossFFmpegCandidates(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("desktop-only video codec detection")
	}
	resetVideoCodecSupportCacheForTest(t)

	findFFmpegCandidates = func() []string {
		return []string{"/bad/ffmpeg", "/no-codecs/ffmpeg", "/good/ffmpeg"}
	}
	probeFFmpegEncodersFn = func(path string) (string, error) {
		switch path {
		case "/bad/ffmpeg":
			return "", errors.New("broken dll")
		case "/no-codecs/ffmpeg":
			return " V..... libx264 libx264 H.264\n", nil
		case "/good/ffmpeg":
			return " V..... libsvtav1 SVT-AV1\n V..... libvpx-vp9 libvpx VP9\n V..... libvpx libvpx VP8\n", nil
		default:
			return "", errors.New("unexpected candidate")
		}
	}

	got := detectVideoCodecSupport()
	wantCodecs := []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8}
	if !reflect.DeepEqual(got.codecs, wantCodecs) {
		t.Fatalf("codecs = %v, want %v", got.codecs, wantCodecs)
	}
	if got.ffmpegPath != "/good/ffmpeg" {
		t.Fatalf("ffmpegPath = %q, want /good/ffmpeg", got.ffmpegPath)
	}
}

func TestVideoCodecSupportRetriesTransientProbeFailure(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("desktop-only video codec detection")
	}
	resetVideoCodecSupportCacheForTest(t)

	attempts := 0
	findFFmpegCandidates = func() []string { return []string{"/slow-av/ffmpeg"} }
	probeFFmpegEncodersFn = func(path string) (string, error) {
		attempts++
		if attempts == 1 {
			return "", errors.New("context deadline exceeded")
		}
		return " V..... libvpx-vp9 libvpx VP9\n V..... libvpx libvpx VP8\n", nil
	}

	got := detectVideoCodecSupport()
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
	if got.ffmpegPath != "/slow-av/ffmpeg" || len(got.codecs) != 2 {
		t.Fatalf("got = %+v", got)
	}
}

func TestVideoCodecSupportDoesNotCacheAllFailedProbe(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("desktop-only video codec detection")
	}
	resetVideoCodecSupportCacheForTest(t)

	recovered := false
	findFFmpegCandidates = func() []string { return []string{"/flaky/ffmpeg"} }
	probeFFmpegEncodersFn = func(path string) (string, error) {
		if !recovered {
			return "", errors.New("antivirus lock")
		}
		return " V..... libvpx libvpx VP8\n", nil
	}

	first := detectVideoCodecSupport()
	if len(first.codecs) != 0 || !strings.Contains(first.probeErr, "antivirus lock") {
		t.Fatalf("first probe = %+v", first)
	}

	now := videoCodecNegativeTTL
	base := time.Now()
	videoCodecNow = func() time.Time { return base.Add(now + time.Second) }

	recovered = true
	second := detectVideoCodecSupport()
	if !reflect.DeepEqual(second.codecs, []protocol.VideoCodec{protocol.VideoCodecVP8}) {
		t.Fatalf("second probe after recovery = %+v", second)
	}
}

func TestVideoCodecSupportSkipsRetryOnDeadlineExceededAndUsesNegativeTTL(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("desktop-only video codec detection")
	}
	resetVideoCodecSupportCacheForTest(t)

	currentTime := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	videoCodecNow = func() time.Time { return currentTime }

	attempts := 0
	findFFmpegCandidates = func() []string { return []string{"/hung/ffmpeg"} }
	probeFFmpegEncodersFn = func(path string) (string, error) {
		attempts++
		if attempts == 1 {
			return "", context.DeadlineExceeded
		}
		return " V..... libvpx libvpx VP8\n", nil
	}

	first := detectVideoCodecSupport()
	if attempts != 1 {
		t.Fatalf("attempts on DeadlineExceeded = %d, want 1", attempts)
	}
	if len(first.codecs) != 0 {
		t.Fatalf("expected empty codecs on first timed-out probe, got %+v", first)
	}

	// Within negative TTL window, detectVideoCodecSupport should return cached failure without probing.
	currentTime = currentTime.Add(5 * time.Second)
	cached := detectVideoCodecSupport()
	if attempts != 1 {
		t.Fatalf("attempts inside negative TTL = %d, want 1", attempts)
	}
	if len(cached.codecs) != 0 {
		t.Fatalf("expected cached empty codecs inside TTL, got %+v", cached)
	}

	// Once TTL expires, it should re-probe and recover cleanly.
	currentTime = currentTime.Add(videoCodecNegativeTTL)
	recovered := detectVideoCodecSupport()
	if attempts != 2 {
		t.Fatalf("attempts after negative TTL = %d, want 2", attempts)
	}
	if !reflect.DeepEqual(recovered.codecs, []protocol.VideoCodec{protocol.VideoCodecVP8}) {
		t.Fatalf("recovered codecs = %+v, want [vp8]", recovered.codecs)
	}
}

func TestParseVideoEncoderSupportPrefersHardwareAV1OverSoftware(t *testing.T) {
	parsed := parseVideoEncoderSupport(" V..... libaom-av1 AOMedia AV1\n V..... libsvtav1 SVT-AV1\n V..... av1_nvenc NVIDIA NVENC AV1\n V..... libvpx-vp9 VP9\n")
	if got := parsed.encoders[protocol.VideoCodecAV1]; got != "av1_nvenc" {
		t.Fatalf("AV1 encoder = %q, want av1_nvenc", got)
	}
	parsedQSV := parseVideoEncoderSupport(" V..... libsvtav1 SVT-AV1\n V..... av1_qsv Intel QSV AV1\n")
	if got := parsedQSV.encoders[protocol.VideoCodecAV1]; got != "av1_qsv" {
		t.Fatalf("AV1 encoder = %q, want av1_qsv", got)
	}
	parsedMF := parseVideoEncoderSupport(" V..... libsvtav1 SVT-AV1\n V..... av1_mf MediaFoundation AV1\n")
	if got := parsedMF.encoders[protocol.VideoCodecAV1]; got != "av1_mf" {
		t.Fatalf("AV1 encoder = %q, want av1_mf", got)
	}
	parsedSW := parseVideoEncoderSupport(" V..... libaom-av1 AOMedia AV1\n V..... libsvtav1 SVT-AV1\n")
	if got := parsedSW.encoders[protocol.VideoCodecAV1]; got != "libsvtav1" {
		t.Fatalf("software AV1 encoder = %q, want libsvtav1", got)
	}
}

func TestVideoCodecSupportFallsBackToSoftwareAV1WhenHardwareProbeFails(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("desktop-only video codec detection")
	}
	resetVideoCodecSupportCacheForTest(t)

	findFFmpegCandidates = func() []string { return []string{"/mixed/ffmpeg"} }
	probeFFmpegEncodersFn = func(path string) (string, error) {
		return " V..... av1_nvenc NVIDIA NVENC AV1\n V..... av1_mf MediaFoundation AV1\n V..... libsvtav1 SVT-AV1\n V..... libvpx-vp9 VP9\n V..... libvpx VP8\n", nil
	}
	probeHardwareEncoderFn = func(_, enc string) error {
		return errors.New("no hardware AV1 encoder: " + enc)
	}

	got := detectVideoCodecSupport()
	if got.encoders[protocol.VideoCodecAV1] != "libsvtav1" {
		t.Fatalf("AV1 encoder = %q, want libsvtav1 fallback when HW AV1 fails runtime probe", got.encoders[protocol.VideoCodecAV1])
	}
	wantCodecs := []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8}
	if !reflect.DeepEqual(got.codecs, wantCodecs) {
		t.Fatalf("codecs = %v, want %v", got.codecs, wantCodecs)
	}
}

func TestVideoCodecSupportDropsAV1WhenOnlyFailingHardwareAV1Exists(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("desktop-only video codec detection")
	}
	resetVideoCodecSupportCacheForTest(t)

	findFFmpegCandidates = func() []string { return []string{"/hw-only/ffmpeg"} }
	probeFFmpegEncodersFn = func(path string) (string, error) {
		return " V..... av1_nvenc NVIDIA NVENC AV1\n V..... libvpx-vp9 VP9\n", nil
	}
	probeHardwareEncoderFn = func(_, enc string) error {
		return errors.New("driver lacks AV1")
	}

	got := detectVideoCodecSupport()
	if got.encoders[protocol.VideoCodecAV1] != "" {
		t.Fatalf("AV1 encoder = %q, want empty when HW probe fails and no SW AV1 exists", got.encoders[protocol.VideoCodecAV1])
	}
	if !reflect.DeepEqual(got.codecs, []protocol.VideoCodec{protocol.VideoCodecVP9}) {
		t.Fatalf("codecs = %v, want [vp9]", got.codecs)
	}
}

func TestHardwareProbeArgsUseRealisticRuntimeFlagsAndSupportAMF(t *testing.T) {
	parsedAMF := parseVideoEncoderSupport(" V..... libsvtav1 SVT-AV1\n V..... av1_amf AMD AMF AV1\n")
	if got := parsedAMF.encoders[protocol.VideoCodecAV1]; got != "av1_amf" {
		t.Fatalf("AV1 encoder = %q, want av1_amf", got)
	}
	if !isHardwareAV1Encoder("av1_amf") {
		t.Fatal("av1_amf must be treated as hardware AV1 encoder")
	}

	cases := []struct {
		encoder string
		wants   []string
	}{
		{"av1_nvenc", []string{"-pixel_format yuv420p", "-preset p4", "-tune ll", "-rc cbr", "-rc-lookahead 0", "-no-scenecut 1"}},
		{"av1_qsv", []string{"-pixel_format nv12", "-pix_fmt nv12", "-low_power 1", "-async_depth 1"}},
		{"av1_amf", []string{"-pixel_format nv12", "-pix_fmt nv12", "-usage ultralowlatency", "-rc cbr"}},
		{"av1_mf", []string{"-pixel_format nv12", "-pix_fmt nv12", "-scenario display_remoting", "-rate_control cbr"}},
	}
	for _, tc := range cases {
		joined := strings.Join(hardwareProbeArgs(tc.encoder), " ")
		for _, want := range tc.wants {
			if !strings.Contains(joined, want) {
				t.Errorf("hardwareProbeArgs(%s) missing %q: %s", tc.encoder, want, joined)
			}
		}
	}
}

func TestRouteBNativeHEVCAndH264AndFFmpegRefusal(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("desktop-only video codec detection")
	}
	resetVideoCodecSupportCacheForTest(t)

	// 1. FFmpeg encoder arg builders MUST return nil for H.264 / HEVC and any prohibited encoder.
	for _, tc := range []struct {
		codec protocol.VideoCodec
		enc   string
	}{
		{protocol.VideoCodecH264, "h264_nvenc"},
		{protocol.VideoCodecH264, "libx264"},
		{protocol.VideoCodecHEVC, "hevc_nvenc"},
		{protocol.VideoCodecHEVC, "libx265"},
		{protocol.VideoCodecAV1, "h264_amf"},
		{protocol.VideoCodecVP9, "hevc_videotoolbox"},
	} {
		if args := videoEncoderArgsWithDimensions(tc.codec, tc.enc, 1920, 12_000_000, 60, false); args != nil {
			t.Fatalf("Route B violated: videoEncoderArgsWithDimensions(%s, %s) returned %v, want nil", tc.codec, tc.enc, args)
		}
		if args := hardwareProbeArgs(tc.enc); args != nil {
			t.Fatalf("Route B violated: hardwareProbeArgs(%s) returned %v, want nil", tc.enc, args)
		}
		if err := probeHardwareEncoder("ffmpeg", tc.enc); err == nil {
			t.Fatalf("Route B violated: probeHardwareEncoder(%s) succeeded, want error", tc.enc)
		}
	}

	// 2. Native H.264 / HEVC must ALWAYS route via native pipeline (never FFmpeg), even if allowNative=false.
	for _, codec := range []protocol.VideoCodec{protocol.VideoCodecH264, protocol.VideoCodecHEVC} {
		if !shouldTryNativeMediaEncode(codec, false) {
			t.Fatalf("shouldTryNativeMediaEncode(%s, false) = false, want true under Route B", codec)
		}
	}

	// 3. When native HEVC (with 4:4:4) and H264 are probed, advertise HEVC -> AV1 -> H264 -> VP9 -> VP8.
	probeNativeEncoderFn = func(codec media.Codec, chroma444 bool) (string, bool) {
		switch codec {
		case media.CodecHEVC:
			return "nvenc-d3d11", true
		case media.CodecH264:
			if !chroma444 {
				return "nvenc-d3d11", true
			}
		}
		return "", false
	}
	findFFmpegCandidates = func() []string { return []string{"/rf/ffmpeg"} }
	probeFFmpegEncodersFn = func(string) (string, error) {
		return " V..... libsvtav1 SVT-AV1\n V..... libvpx-vp9 VP9\n V..... libvpx VP8\n", nil
	}
	got := detectVideoCodecSupport()
	want := []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264, protocol.VideoCodecVP9, protocol.VideoCodecVP8}
	if !reflect.DeepEqual(got.codecs, want) {
		t.Fatalf("codecs with native HEVC+H264 = %v, want %v", got.codecs, want)
	}
	if !got.hevc444 {
		t.Fatal("expected hevc444 = true when native HEVC 444 probes true")
	}

	// 4. autoVideoCodecForHost falls back to royalty-free AV1/VP9/VP8 when native H264/HEVC unavailable.
	probeNativeEncoderFn = func(media.Codec, bool) (string, bool) { return "", false }
	if selected := autoVideoCodecForHost(want, "av1_nvenc", 1920, 1080, 60, 16, "amd64"); selected != protocol.VideoCodecAV1 {
		t.Fatalf("autoVideoCodecForHost without native H264/HEVC = %s, want av1", selected)
	}
	if selected := autoVideoCodecForHost(want, "libsvtav1", 2560, 1440, 60, 8, "amd64"); selected != protocol.VideoCodecVP9 {
		t.Fatalf("autoVideoCodecForHost 1440p60 SW AV1 without native = %s, want vp9", selected)
	}
}
