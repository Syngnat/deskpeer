package main

import (
	"bytes"
	"context"
	"log"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/protocol"
)

// Minimal valid 320x180 1-frame YUV420P IVF keyframes used to verify that the
// active GPU driver truly supports hardware decoding for each codec instead of
// trusting FFmpeg's compile-time `-h decoder=<codec>` device list.
var (
	hardwareProbeAV1IVF = []byte{
		0x44, 0x4b, 0x49, 0x46, 0x00, 0x00, 0x20, 0x00, 0x41, 0x56, 0x30, 0x31, 0x40, 0x01, 0xb4, 0x00,
		0x1e, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x25, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x12, 0x00, 0x0a, 0x0b,
		0x02, 0x00, 0x00, 0x04, 0xa1, 0xe7, 0xf6, 0x62, 0x57, 0xc8, 0x02, 0x32, 0x14, 0x10, 0x00, 0x83,
		0x80, 0x02, 0x08, 0x00, 0x00, 0x00, 0x04, 0x00, 0x28, 0xe3, 0xf3, 0xb8, 0x0f, 0x82, 0xb9, 0xc4,
		0xfd,
	}
	hardwareProbeVP9IVF = []byte{
		0x44, 0x4b, 0x49, 0x46, 0x00, 0x00, 0x20, 0x00, 0x56, 0x50, 0x39, 0x30, 0x40, 0x01, 0xb4, 0x00,
		0x1e, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x45, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x82, 0x49, 0x83, 0x42,
		0x00, 0x13, 0xf0, 0x0b, 0x36, 0x06, 0x38, 0x24, 0x1c, 0x18, 0x42, 0x00, 0x00, 0x50, 0x43, 0xe8,
		0xbf, 0x40, 0x00, 0x6b, 0x38, 0xf7, 0xa6, 0x9b, 0x00, 0x4e, 0x06, 0xa4, 0x45, 0x54, 0x65, 0x38,
		0x14, 0xa0, 0xf8, 0x89, 0xcf, 0x3e, 0xb1, 0x57, 0xa3, 0xf2, 0xe9, 0xb6, 0x9c, 0xdc, 0x7f, 0xaf,
		0x03, 0xe9, 0xb8, 0xcd, 0x93, 0x4f, 0x26, 0xcc, 0xae, 0x27, 0xec, 0x6a, 0xa4, 0x8e, 0x5b, 0xa1,
		0x28,
	}

	verifyDesktopHardwareDecoderFn = verifyDesktopHardwareDecoder
	listDecoderHardwareDevicesFn   = listDecoderHardwareDevices
	probeDesktopRawVideoMuxerFn    = probeDesktopRawVideoMuxer
	probeNativeDecoderFn           = media.ProbeNativeDecoder
)

const (
	hardwareProbeRawWidth     = 64
	hardwareProbeRawHeight    = 64
	hardwareProbeRawNV12Bytes = hardwareProbeRawWidth * hardwareProbeRawHeight * 3 / 2
)

var (
	desktopVideoCodecsMu     sync.Mutex
	desktopVideoCodecsLoaded bool
	desktopVideoCodecsList   []protocol.VideoCodec
	desktopHasLibdav1d       bool
	desktopHasRawVideo       bool
	desktopRawVideoAtomic    atomic.Bool
	desktopRawVideoKnown     atomic.Bool
	desktopNativeAV1Decode   bool
	desktopHardwareDevices   map[protocol.VideoCodec]string
)

func desktopVideoCodecs() []protocol.VideoCodec {
	desktopVideoCodecsMu.Lock()
	defer desktopVideoCodecsMu.Unlock()
	if desktopVideoCodecsLoaded {
		return append([]protocol.VideoCodec(nil), desktopVideoCodecsList...)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		desktopVideoCodecsLoaded = true
		return nil
	}

	// Route B patent compliance: H.264 and HEVC (including HEVC 4:4:4) are
	// probed and decoded STRICTLY via OS/GPU native media APIs, never FFmpeg.
	hevcBackend, hasHEVC := probeNativeDecoderFn(media.CodecHEVC, false)
	h264Backend, hasH264 := probeNativeDecoderFn(media.CodecH264, false)
	av1NativeBackend, hasNativeAV1 := probeNativeDecoderFn(media.CodecAV1, false)
	log.Printf("desktop native video decoder probe: hevc=%v(%s) h264=%v(%s) av1=%v(%s)", hasHEVC, hevcBackend, hasH264, h264Backend, hasNativeAV1, av1NativeBackend)

	hardware := make(map[protocol.VideoCodec]string)
	if hasNativeAV1 && av1NativeBackend != "" {
		hardware[protocol.VideoCodecAV1] = av1NativeBackend
	}
	var list []protocol.VideoCodec
	if hasHEVC {
		list = append(list, protocol.VideoCodecHEVC)
		if hevcBackend != "" {
			hardware[protocol.VideoCodecHEVC] = hevcBackend
		}
	}

	var ffmpegCodecs []protocol.VideoCodec
	hasSoftwareAV1 := false
	ffmpeg, err := mediaexec.FindFFmpeg()
	if err != nil {
		desktopHasLibdav1d = false
		desktopHasRawVideo = false
		desktopRawVideoAtomic.Store(false)
		desktopRawVideoKnown.Store(true)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-decoders")
		mediaexec.ConfigureProcess(cmd)
		output, decErr := cmd.CombinedOutput()
		if decErr != nil {
			desktopHasLibdav1d = false
			desktopHasRawVideo = false
			desktopRawVideoAtomic.Store(false)
			desktopRawVideoKnown.Store(true)
		} else {
			text := string(output)
			if hasAV1Decoder(text) {
				ffmpegCodecs = append(ffmpegCodecs, protocol.VideoCodecAV1)
			}
			if strings.Contains(text, " vp9 ") {
				ffmpegCodecs = append(ffmpegCodecs, protocol.VideoCodecVP9)
			}
			if strings.Contains(text, " vp8 ") {
				ffmpegCodecs = append(ffmpegCodecs, protocol.VideoCodecVP8)
			}
			desktopHasLibdav1d = strings.Contains(text, " libdav1d ")
			hasRawVideo := probeDesktopRawVideoMuxerFn(ctx, ffmpeg)
			desktopHasRawVideo = hasRawVideo
			desktopRawVideoAtomic.Store(hasRawVideo)
			desktopRawVideoKnown.Store(true)
			hasSoftwareAV1 = desktopHasLibdav1d || strings.Contains(text, " libaom-av1 ")
		}
	}

	if len(ffmpegCodecs) > 0 {
		var hwMu sync.Mutex
		var wg sync.WaitGroup
		for _, codec := range ffmpegCodecs {
			codec := codec
			wg.Add(1)
			go func() {
				defer wg.Done()
				probeCtx, probeCancel := context.WithTimeout(context.Background(), 3*time.Second)
				device := probeDesktopHardwareDecoder(probeCtx, ffmpeg, codec)
				probeCancel()
				if device != "" {
					hwMu.Lock()
					hardware[codec] = device
					hwMu.Unlock()
				}
			}()
		}
		wg.Wait()
	}

	hasFFmpegAV1 := false
	hasFFmpegVP9 := false
	hasFFmpegVP8 := false
	for _, c := range ffmpegCodecs {
		switch c {
		case protocol.VideoCodecAV1:
			if hasSoftwareAV1 || hardware[protocol.VideoCodecAV1] != "" {
				hasFFmpegAV1 = true
			}
		case protocol.VideoCodecVP9:
			hasFFmpegVP9 = true
		case protocol.VideoCodecVP8:
			hasFFmpegVP8 = true
		}
	}
	if hasFFmpegAV1 || hasNativeAV1 {
		list = append(list, protocol.VideoCodecAV1)
	}
	if hasH264 {
		list = append(list, protocol.VideoCodecH264)
		if h264Backend != "" {
			hardware[protocol.VideoCodecH264] = h264Backend
		}
	}
	if hasFFmpegVP9 {
		list = append(list, protocol.VideoCodecVP9)
	}
	if hasFFmpegVP8 {
		list = append(list, protocol.VideoCodecVP8)
	}

	desktopVideoCodecsList = list
	desktopHardwareDevices = hardware
	desktopNativeAV1Decode = hasNativeAV1 && av1NativeBackend != ""
	desktopVideoCodecsLoaded = true
	return append([]protocol.VideoCodec(nil), list...)
}

func desktopHardwareDecodeDevice(codec protocol.VideoCodec) (string, bool) {
	switch codec {
	case protocol.VideoCodecAuto:
		return "", false
	case protocol.VideoCodecHEVC:
		return probeNativeDecoderFn(media.CodecHEVC, false)
	case protocol.VideoCodecH264:
		return probeNativeDecoderFn(media.CodecH264, false)
	}
	if codec == protocol.VideoCodecAV1 {
		if nativeDev, ok := probeNativeDecoderFn(media.CodecAV1, false); ok && nativeDev != "" {
			return nativeDev, true
		}
	}
	_ = desktopVideoCodecs()
	desktopVideoCodecsMu.Lock()
	device, ok := desktopHardwareDevices[codec]
	desktopVideoCodecsMu.Unlock()
	return device, ok && device != ""
}

func listDecoderHardwareDevices(ctx context.Context, ffmpeg string, codec protocol.VideoCodec) []string {
	if codec == protocol.VideoCodecH264 || codec == protocol.VideoCodecHEVC {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-h", "decoder="+string(codec))
	mediaexec.ConfigureProcess(cmd)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil
	}
	return parseSupportedHardwareDevices(string(output))
}

func probeDesktopHardwareDecoder(ctx context.Context, ffmpeg string, codec protocol.VideoCodec) string {
	return probeDesktopHardwareDecoderForOS(ctx, runtime.GOOS, ffmpeg, codec)
}

func probeDesktopHardwareDecoderForOS(ctx context.Context, goos, ffmpeg string, codec protocol.VideoCodec) string {
	if codec == protocol.VideoCodecH264 || codec == protocol.VideoCodecHEVC {
		return ""
	}
	if ctx == nil {
		ctx = context.Background()
	}
	candidates := orderedDesktopHardwareDevicesForOS(goos, listDecoderHardwareDevicesFn(ctx, ffmpeg, codec))
	for _, device := range candidates {
		if verifyDesktopHardwareDecoderFn(ctx, ffmpeg, codec, device) {
			return device
		}
	}
	return ""
}

func hardwareProbeIVF(codec protocol.VideoCodec) []byte {
	switch codec {
	case protocol.VideoCodecAV1:
		return hardwareProbeAV1IVF
	case protocol.VideoCodecVP9:
		return hardwareProbeVP9IVF
	default:
		return nil
	}
}

func videoHardwareProbeArgs(codec protocol.VideoCodec, device string) []string {
	return videoHardwareProbeArgsForRawVideo(codec, device, true)
}

func videoHardwareProbeArgsForRawVideo(codec protocol.VideoCodec, device string, useRawVideo bool) []string {
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostats", "-nostdin",
		"-threads", "1",
		"-hwaccel", device,
		"-hwaccel_output_format", hardwareOutputFormat(device),
		"-c:v", string(codec),
		"-f", "ivf", "-i", "pipe:0",
		"-fps_mode", "passthrough",
	}
	if useRawVideo {
		return append(args,
			"-vf", "hwdownload,format=nv12,scale=64:64:flags=fast_bilinear",
			"-frames:v", "1",
			"-threads", "1",
			"-flush_packets", "1",
			"-f", "rawvideo", "-pix_fmt", "nv12", "pipe:1",
		)
	}
	return append(args,
		"-vf", "hwdownload,format=nv12,format=yuv420p",
		"-frames:v", "1",
		"-strict", "-1", "-f", "yuv4mpegpipe", "pipe:1",
	)
}

func hasValidY4MFrame(output []byte) bool {
	if !bytes.HasPrefix(output, []byte("YUV4MPEG2 ")) {
		return false
	}
	idx := bytes.Index(output, []byte("\nFRAME"))
	if idx < 0 {
		return false
	}
	afterTag := output[idx+len("\nFRAME"):]
	nl := bytes.IndexByte(afterTag, '\n')
	if nl < 0 {
		return false
	}
	return len(afterTag[nl+1:]) > 0
}

func verifyDesktopHardwareDecoder(ctx context.Context, ffmpeg string, codec protocol.VideoCodec, device string) bool {
	useRawVideo := false
	if desktopRawVideoKnown.Load() {
		useRawVideo = desktopRawVideoAtomic.Load()
	} else {
		useRawVideo = probeDesktopRawVideoMuxerFn(ctx, ffmpeg)
	}
	return verifyDesktopHardwareDecoderWithRawVideo(ctx, ffmpeg, codec, device, useRawVideo)
}

func verifyDesktopHardwareDecoderWithRawVideo(ctx context.Context, ffmpeg string, codec protocol.VideoCodec, device string, useRawVideo bool) bool {
	if codec == protocol.VideoCodecH264 || codec == protocol.VideoCodecHEVC {
		return false
	}
	probe := hardwareProbeIVF(codec)
	if len(probe) == 0 || strings.TrimSpace(ffmpeg) == "" || strings.TrimSpace(device) == "" {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, ffmpeg, videoHardwareProbeArgsForRawVideo(codec, device, useRawVideo)...)
	mediaexec.ConfigureProcess(cmd)
	cmd.Stdin = bytes.NewReader(probe)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return false
	}
	if useRawVideo {
		return len(stdout.Bytes()) == hardwareProbeRawNV12Bytes
	}
	return hasValidY4MFrame(stdout.Bytes())
}

func hasRawVideoMuxer(muxerList string) bool {
	for _, line := range strings.Split(muxerList, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.Contains(fields[0], "E") && fields[1] == "rawvideo" {
			return true
		}
	}
	return false
}

func hasRawVideoEncoder(encoderList string) bool {
	for _, line := range strings.Split(encoderList, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.HasPrefix(fields[0], "V") && fields[1] == "rawvideo" {
			return true
		}
	}
	return false
}

func probeDesktopRawVideoMuxer(ctx context.Context, ffmpeg string) bool {
	if strings.TrimSpace(ffmpeg) == "" {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	muxCmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-muxers")
	mediaexec.ConfigureProcess(muxCmd)
	muxOut, err := muxCmd.CombinedOutput()
	if err != nil || !hasRawVideoMuxer(string(muxOut)) {
		return false
	}
	encCmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-encoders")
	mediaexec.ConfigureProcess(encCmd)
	encOut, err := encCmd.CombinedOutput()
	if err != nil {
		return false
	}
	return hasRawVideoEncoder(string(encOut))
}

func preferSoftwareDecoderInAutoForOS(goos string, codec protocol.VideoCodec, hardwareDevice string) bool {
	// Apple Silicon lacks dedicated VP9 hardware silicon: VideoToolbox VP9 routes
	// through VTDecoderXPCService + hwdownload with ~5.6x higher 1440p60 tail
	// latency than slice-threaded software VP9. Keep VideoToolbox for AV1 (real
	// hardware silicon) and honor explicit Hardware mode if selected by the user.
	return goos == "darwin" &&
		codec == protocol.VideoCodecVP9 &&
		strings.EqualFold(strings.TrimSpace(hardwareDevice), "videotoolbox")
}

func resolveDesktopDecoderBackendForCodec(goos, mode string, codec protocol.VideoCodec, blocked bool, hardwareDevice string, hardwareAvailable bool) (string, bool) {
	normMode := normalizeDesktopDecoderMode(mode)
	if normMode == desktopDecoderModeAuto && preferSoftwareDecoderInAutoForOS(goos, codec, hardwareDevice) {
		return "", true
	}
	return resolveDesktopDecoderBackend(normMode, blocked, hardwareDevice, hardwareAvailable)
}

func parseSupportedHardwareDevices(output string) []string {
	for _, line := range strings.Split(output, "\n") {
		index := strings.Index(line, "Supported hardware devices:")
		if index < 0 {
			continue
		}
		return strings.Fields(line[index+len("Supported hardware devices:"):])
	}
	return nil
}

func orderedDesktopHardwareDevicesForOS(goos string, devices []string) []string {
	if len(devices) == 0 {
		return nil
	}
	var preferred []string
	switch goos {
	case "windows":
		preferred = []string{"d3d11va", "dxva2"}
	case "darwin":
		preferred = []string{"videotoolbox"}
	case "linux":
		preferred = []string{"vaapi", "vulkan"}
	default:
		preferred = []string{"d3d11va", "dxva2", "videotoolbox", "vaapi", "cuda", "vulkan"}
	}
	var out []string
	for _, want := range preferred {
		for _, got := range devices {
			if strings.EqualFold(strings.TrimSpace(got), want) {
				out = append(out, want)
				break
			}
		}
	}
	return out
}

func selectDesktopHardwareDeviceForOS(goos string, devices []string) string {
	ordered := orderedDesktopHardwareDevicesForOS(goos, devices)
	if len(ordered) == 0 {
		return ""
	}
	return ordered[0]
}

func desktopSupportsLibdav1d() bool {
	desktopVideoCodecsMu.Lock()
	loaded := desktopVideoCodecsLoaded
	has := desktopHasLibdav1d
	desktopVideoCodecsMu.Unlock()
	if loaded {
		return has
	}
	_ = desktopVideoCodecs()
	desktopVideoCodecsMu.Lock()
	has = desktopHasLibdav1d
	desktopVideoCodecsMu.Unlock()
	return has
}

func desktopSupportsRawVideo() bool {
	desktopVideoCodecsMu.Lock()
	loaded := desktopVideoCodecsLoaded
	has := desktopHasRawVideo
	desktopVideoCodecsMu.Unlock()
	if loaded {
		return has
	}
	_ = desktopVideoCodecs()
	desktopVideoCodecsMu.Lock()
	has = desktopHasRawVideo
	desktopVideoCodecsMu.Unlock()
	return has
}

func desktopSupportsHEVC444() bool {
	_, ok := probeNativeDecoderFn(media.CodecHEVC, true)
	return ok
}

func desktopHEVC444DecodeDevice() (string, bool) {
	return probeNativeDecoderFn(media.CodecHEVC, true)
}

func desktopVideoCodecCapabilities() protocol.VideoCodecCapabilities {
	_, hasHEVC444 := probeNativeDecoderFn(media.CodecHEVC, true)
	_, hasH264 := probeNativeDecoderFn(media.CodecH264, false)
	return protocol.VideoCodecCapabilities{
		HEVC444:  hasHEVC444,
		H264High: hasH264,
	}
}

func hasAV1Decoder(decoderList string) bool {
	return strings.Contains(decoderList, " libdav1d ") ||
		strings.Contains(decoderList, " libaom-av1 ") ||
		hasHardwareAV1Decoder(decoderList)
}

func hasHardwareAV1Decoder(decoderList string) bool {
	for _, name := range []string{
		" av1_videotoolbox ",
		" av1_d3d11va ",
		" av1_dxva2 ",
		" av1_cuda ",
		" av1_qsv ",
		" av1_vaapi ",
		" av1_vulkan ",
	} {
		if strings.Contains(decoderList, name) {
			return true
		}
	}
	return false
}
