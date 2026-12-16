package agentapp

import (
	"errors"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
)

// shouldUseWindowsDXGINV12Pipe reports whether Windows FFmpeg raw-pipe capture
// should convert BGRA -> NV12 (BT.709 limited) and scale on the GPU via
// D3D11CaptureStream before writing to FFmpeg stdin. Compared to piping raw
// BGRA (14.75 MB/frame @ 2K), GPU NV12 cuts PCIe readback and Windows pipe I/O
// by 2.67x (5.53 MB/frame) and eliminates multi-threaded CPU swscale inside
// FFmpeg (nearly doubling 2K90 libsvtav1 throughput). Excluded for 4:4:4
// (needs full-chroma BGRA -> yuv444p) and libvpx VP8 (BT.601 color matrix).
func shouldUseWindowsDXGINV12Pipe(encoder string, chroma444 bool, width, height int) bool {
	if chroma444 || encoder == "libvpx" {
		return false
	}
	return width >= 2 && height >= 2 && (width&1) == 0 && (height&1) == 0
}

// windowsDXGIRawPipeFormat selects the raw pixel format written to FFmpeg stdin
// for Windows D3D11/GDI 4:2:0 pipelines. Encoders that consume planar yuv420p
// (libsvtav1, libvpx-vp9, libaom-av1, av1_nvenc) receive planar yuv420p
// directly (de-interleaved during staging readback / parallel GDI conversion)
// so FFmpeg skips its single-threaded NV12->YUV420P swscale pass completely;
// NV12 hardware encoders (av1_mf/av1_qsv/av1_amf) keep nv12.
func windowsDXGIRawPipeFormat(encoder string, chroma444 bool, width, height int) string {
	if !shouldUseWindowsDXGINV12Pipe(encoder, chroma444, width, height) {
		return "bgra"
	}
	if videoCapturePixelFormatWithChroma(encoder, chroma444) == "yuv420p" {
		return "yuv420p"
	}
	return "nv12"
}

// darwinSCKRawPipeFormat selects the raw pixel format produced by macOS
// ScreenCaptureKit for FFmpeg stdin. BT.709 4:2:0 encoders that consume planar
// yuv420p (libsvtav1, libvpx-vp9) receive planar yuv420p directly to skip
// FFmpeg's NV12->YUV420P swscale filter pass; 4:4:4 keeps bgra and BT.601 VP8
// keeps nv12.
func darwinSCKRawPipeFormat(encoder string, chroma444 bool) string {
	if chroma444 {
		return "bgra"
	}
	if encoder != "libvpx" && videoCapturePixelFormatWithChroma(encoder, chroma444) == "yuv420p" {
		return "yuv420p"
	}
	return "nv12"
}

// shouldFallbackFromD3D11NV12StartError reports whether a D3D11CaptureStream
// open failure should fall back to BGRA DXGIDisplayStream (e.g. HDR 10-bit
// desktop or driver lacking ID3D11VideoProcessor) rather than treating the
// failure as a transient lock-screen/UAC secure-desktop interruption.
func shouldFallbackFromD3D11NV12StartError(err error) bool {
	return err != nil && !errors.Is(err, media.ErrScreenLocked) && !errors.Is(err, capture.ErrDXGIAccessLost)
}

// shouldFallbackFromDXGIStartError reports whether a StartDXGIDisplayStream
// error warrants falling back to legacy gdigrab capture. Transient access-lost
// / secure-desktop errors (capture.ErrDXGIAccessLost) must NOT fall back to
// gdigrab because gdigrab cannot capture an inaccessible Winlogon/UAC desktop
// either and switching to gdigrab spuriously aborts the privacy curtain.
func shouldFallbackFromDXGIStartError(err error) bool {
	return err != nil && !errors.Is(err, capture.ErrDXGIAccessLost) && !errors.Is(err, media.ErrScreenLocked)
}

// shouldDisableNativeCaptureOnFirstFrameTimeout reports whether a first-frame
// timeout should permanently disable native capture for the session. Transient
// errors and locked-screen sessions (where the display may be blanked or
// switching Default <-> Winlogon) must retry transiently instead of permanently
// downgrading DXGI to gdigrab.
func shouldDisableNativeCaptureOnFirstFrameTimeout(captureBackend string, isTransient, sessionLocked bool) bool {
	if isTransient || sessionLocked {
		return false
	}
	return isNativeCaptureBackend(captureBackend)
}
