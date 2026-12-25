package display

import (
	"context"
	"errors"
	"math"
	"os"
	"strings"

	"syngnat.top/deskpeer/internal/media"
)

// ScaleMode controls how decoded video frames are mapped into the display viewport.
type ScaleMode int

const (
	ScaleModeFit ScaleMode = iota
	ScaleModeFill
	ScaleModeActual
)

// d3d11VideoProcessorColorSpace mirrors D3D11_VIDEO_PROCESSOR_COLOR_SPACE, a
// single 32-bit bitfield (Usage:1, RGBRange:1, YCbCrMatrix:1, YCbCr_xvYCC:1,
// NominalRange:2, Reserved:26) packed into Usage.
type d3d11VideoProcessorColorSpace struct {
	Usage uint32
}

// bt709LimitedYCbCrInput is the stream (input) color space for NV12/AYUV video
// produced by the host encoders: BT.709 matrix, limited/studio range. Without
// setting it, D3D11 VideoProcessor assumes BT.601 and the picture turns
// grey/green (2026-12-12 field report: AV1/HEVC/H.264 grey via GPU direct path).
// Bit layout of D3D11_VIDEO_PROCESSOR_COLOR_SPACE (d3d11.h, LSB first):
// Usage:1 (bit0), RGB_Range:1 (bit1, 0=full 0-255 / 1=studio 16-235),
// YCbCr_Matrix:1 (bit2, 0=BT.601 / 1=BT.709), YCbCr_xvYCC:1 (bit3),
// Nominal_Range:2 (bits4-5, D3D11_VIDEO_PROCESSOR_NOMINAL_RANGE:
// 0=UNDEFINED / 1=16_235 / 2=0_255).
const bt709LimitedYCbCrInput = (1 << 2) | (1 << 4) // YCbCr_Matrix=1 (BT.709), Nominal_Range=1 (16_235 limited)

// bt709FullRGBOutput is the output color space for the BGRA8 swapchain back
// buffer: full-range RGB 0-255 (RGB_Range=0, Nominal_Range=2).
const bt709FullRGBOutput = 2 << 4 // RGB_Range=0 (full 0-255), Nominal_Range=2 (0_255)

func (m ScaleMode) String() string {
	switch m {
	case ScaleModeFit:
		return "fit"
	case ScaleModeFill:
		return "fill"
	case ScaleModeActual:
		return "actual"
	default:
		return "unknown"
	}
}

// PresenterStats reports runtime counters and capabilities of a VideoPresenter.
type PresenterStats struct {
	Backend         string
	PresentedFrames uint64
	ZeroCopyFrames  uint64
	FallbackFrames  uint64
	DroppedFrames   uint64
	VRREnabled      bool
	LastError       string
}

var (
	// ErrPresenterUnavailable indicates native direct-to-display presentation is
	// not supported on the current host/window and callers must fall back to
	// MyGo shader rendering.
	ErrPresenterUnavailable = errors.New("native display presenter unavailable")

	// ErrPresenterClosed indicates the presenter has been closed.
	ErrPresenterClosed = errors.New("display presenter closed")

	// ErrPresenterNotInitialized indicates Init has not succeeded yet.
	ErrPresenterNotInitialized = errors.New("display presenter not initialized")
)

// ViewportState captures the viewport geometry and scaling parameters passed to SetViewport.
type ViewportState struct {
	X, Y int
	W, H int
	Mode ScaleMode
	PanX float64
	PanY float64
}

// VideoPresenter renders decoded video surfaces directly onto a native OS
// child surface / layer with optional zero-copy GPU texture import and VRR.
type VideoPresenter interface {
	Init(nativeHandle uintptr, w, h int, vrr bool) error
	SetViewport(x, y, w, h int, mode ScaleMode, panX, panY float64) error
	SetVisible(visible bool)
	PresentSurface(ctx context.Context, surface media.DecodedSurface) error
	PresentBGRA(ctx context.Context, pixels []byte, stride, w, h int) error
	SupportsZeroCopy() bool
	Stats() PresenterStats
	Close() error
}

// StageHolePresenter is implemented by native presenters that can punch a
// transparent, capsule-shaped rectangle through their video layer. MyGo draws
// the collapsed fullscreen pull handle beneath that layer, so the hole keeps
// the handle visible over live video. Coordinates are window points with a
// top-left origin; a non-positive width or height clears the hole.
type StageHolePresenter interface {
	SetStageHole(x, y, w, h int)
}

// PrimeablePresenter is implemented by native presenters that can render a
// decoded surface into their backing swapchain/layer while hidden so the
// subsequent SetVisible(true) reveals a fresh frame without flashing a stale
// pre-occlusion buffer.
type PrimeablePresenter interface {
	PrimeSurface(ctx context.Context, surface media.DecodedSurface) error
}

// PrimeAndShowPresenter is implemented by native presenters (such as macOS
// CAMetalLayer with CATransaction + presentsWithTransaction) that can present
// a decoded surface and flip layer visibility in a single atomic compositor
// transaction, avoiding any two-transaction gap between prime and show.
type PrimeAndShowPresenter interface {
	PrimeAndShowSurface(ctx context.Context, surface media.DecodedSurface) error
}

// IsNativeDisabled reports whether direct-to-display native presentation is
// disabled via DESKPEER_DISPLAY_NATIVE=0.
func IsNativeDisabled() bool {
	v := strings.TrimSpace(os.Getenv("DESKPEER_DISPLAY_NATIVE"))
	return v == "0" || strings.EqualFold(v, "false")
}

// NewVideoPresenter creates a platform-specific VideoPresenter. Call Init to
// bind it to a native window handle; unsupported platforms or disabled hosts
// return ErrPresenterUnavailable from Init.
func NewVideoPresenter() VideoPresenter {
	if IsNativeDisabled() {
		return NewFallbackPresenter()
	}
	return newPlatformPresenter()
}

// NewFallbackPresenter returns a deterministic presenter whose Init returns
// ErrPresenterUnavailable so callers fall back to MyGo shader rendering.
func NewFallbackPresenter() VideoPresenter {
	return &fallbackPresenter{}
}

type fallbackPresenter struct{}

func (f *fallbackPresenter) Init(uintptr, int, int, bool) error {
	return ErrPresenterUnavailable
}

func (f *fallbackPresenter) SetViewport(int, int, int, int, ScaleMode, float64, float64) error {
	return ErrPresenterUnavailable
}

func (f *fallbackPresenter) SetVisible(bool) {}

func (f *fallbackPresenter) PresentSurface(context.Context, media.DecodedSurface) error {
	return ErrPresenterUnavailable
}

func (f *fallbackPresenter) PresentBGRA(context.Context, []byte, int, int, int) error {
	return ErrPresenterUnavailable
}

func (f *fallbackPresenter) SupportsZeroCopy() bool { return false }

func (f *fallbackPresenter) Stats() PresenterStats {
	return PresenterStats{Backend: "fallback"}
}

func (f *fallbackPresenter) Close() error { return nil }

type rectI struct {
	X, Y, W, H int
}

// computeBlitRects computes source crop rectangle (in source frame pixels) and
// destination rectangle (relative to viewport origin (0,0) in viewport pixels)
// matching Fit, Fill, and 1:1 Actual modes with normalized panX/panY in [0,1].
func computeBlitRects(srcW, srcH, vpW, vpH int, mode ScaleMode, panX, panY float64) (src rectI, dst rectI) {
	if srcW <= 0 || srcH <= 0 || vpW <= 0 || vpH <= 0 {
		return rectI{}, rectI{}
	}
	switch mode {
	case ScaleModeFill:
		return rectI{0, 0, srcW, srcH}, rectI{0, 0, vpW, vpH}
	case ScaleModeActual:
		var sx, sy, sw, sh, dx, dy, dw, dh int
		if srcW <= vpW {
			sx, sw = 0, srcW
			dx, dw = (vpW-srcW)/2, srcW
		} else {
			px := clamp01(panX)
			sx = int(math.Round(px * float64(srcW-vpW)))
			if sx < 0 {
				sx = 0
			} else if sx > srcW-vpW {
				sx = srcW - vpW
			}
			sw = vpW
			dx, dw = 0, vpW
		}
		if srcH <= vpH {
			sy, sh = 0, srcH
			dy, dh = (vpH-srcH)/2, srcH
		} else {
			py := clamp01(panY)
			sy = int(math.Round(py * float64(srcH-vpH)))
			if sy < 0 {
				sy = 0
			} else if sy > srcH-vpH {
				sy = srcH - vpH
			}
			sh = vpH
			dy, dh = 0, vpH
		}
		return rectI{sx, sy, sw, sh}, rectI{dx, dy, dw, dh}
	default: // ScaleModeFit
		scale := math.Min(float64(vpW)/float64(srcW), float64(vpH)/float64(srcH))
		dw := int(math.Round(float64(srcW) * scale))
		dh := int(math.Round(float64(srcH) * scale))
		if dw < 1 {
			dw = 1
		} else if dw > vpW {
			dw = vpW
		}
		if dh < 1 {
			dh = 1
		} else if dh > vpH {
			dh = vpH
		}
		dx := (vpW - dw) / 2
		dy := (vpH - dh) / 2
		return rectI{0, 0, srcW, srcH}, rectI{dx, dy, dw, dh}
	}
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func validateBGRAFrame(pixels []byte, stride, w, h int) error {
	if w <= 0 || h <= 0 {
		return errors.New("invalid BGRA frame dimensions")
	}
	if stride < w*4 {
		return errors.New("BGRA stride smaller than width*4")
	}
	need := stride*(h-1) + w*4
	if len(pixels) < need {
		return errors.New("BGRA pixel buffer too small")
	}
	return nil
}
