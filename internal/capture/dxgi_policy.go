package capture

import "fmt"

const (
	dxgiHResultAccessDenied          uint32 = 0x80070005
	dxgiHResultInvalidCall           uint32 = 0x887A0001
	dxgiHResultNotCurrentlyAvailable uint32 = 0x887A0022
	dxgiHResultAccessLost            uint32 = 0x887A0026
	dxgiHResultSessionDisconnected   uint32 = 0x887A0028
)

// isTransientDXGIHRESULT reports whether a DXGI HRESULT indicates a
// recoverable desktop switch, UAC/lock-screen secure desktop transition, or
// session disconnect rather than permanent DXGI unavailability.
func isTransientDXGIHRESULT(hr uint32) bool {
	switch hr {
	case dxgiHResultAccessLost,
		dxgiHResultAccessDenied,
		dxgiHResultSessionDisconnected,
		dxgiHResultNotCurrentlyAvailable:
		return true
	default:
		return false
	}
}

// isTransientDXGIError reports whether a DXGI failure for op is recoverable.
// In addition to standard transient HRESULTs, AcquireNextFrame can return
// DXGI_ERROR_INVALID_CALL (0x887A0001) during a Default <-> Winlogon desktop
// transition before ACCESS_LOST surfaces.
func isTransientDXGIError(op string, hr uint32) bool {
	if isTransientDXGIHRESULT(hr) {
		return true
	}
	return op == "AcquireNextFrame" && hr == dxgiHResultInvalidCall
}

func classifyDXGIHRESULT(op string, hr uint32) error {
	if isTransientDXGIError(op, hr) {
		return fmt.Errorf("%w: %s failed: 0x%08x", ErrDXGIAccessLost, op, hr)
	}
	return fmt.Errorf("%s failed: 0x%08x", op, hr)
}

// IsBGRAFrameMostlyBlack samples a uniform 16x16 grid across a tightly packed
// BGRA frame and reports whether at least 255 of 256 sample points are near
// pure black (B, G, R <= 8). Allowing 1 non-black sample still catches a fully
// blacked-out display even when the remote cursor falls on a grid coordinate,
// while normal dark-mode desktops remain well below the threshold.
func IsBGRAFrameMostlyBlack(bgra []byte, width, height int) bool {
	if width <= 0 || height <= 0 {
		return false
	}
	need := width * height * 4
	if need <= 0 || len(bgra) < need {
		return false
	}
	const grid = 16
	samples := 0
	black := 0
	for gy := 0; gy < grid; gy++ {
		y := (gy*height + height/2) / grid
		if y >= height {
			y = height - 1
		}
		rowOff := y * width * 4
		for gx := 0; gx < grid; gx++ {
			x := (gx*width + width/2) / grid
			if x >= width {
				x = width - 1
			}
			off := rowOff + x*4
			if bgra[off] <= 8 && bgra[off+1] <= 8 && bgra[off+2] <= 8 {
				black++
			}
			samples++
		}
	}
	return samples > 0 && black >= samples-1
}

// IsNV12FrameMostlyBlack samples a uniform 16x16 grid across the Y (luma) plane
// of a tightly packed NV12 frame and reports whether at least 255 of 256 sample
// points are near black (Y <= 23, matching RGB <= 8 in BT.709 studio range
// where pure black is Y=16 and dark-mode desktops sit at Y >= 37).
func IsNV12FrameMostlyBlack(nv12 []byte, width, height int) bool {
	if width <= 0 || height <= 0 {
		return false
	}
	need := width * height * 3 / 2
	if need <= 0 || len(nv12) < need {
		return false
	}
	const grid = 16
	samples := 0
	black := 0
	for gy := 0; gy < grid; gy++ {
		y := (gy*height + height/2) / grid
		if y >= height {
			y = height - 1
		}
		rowOff := y * width
		for gx := 0; gx < grid; gx++ {
			x := (gx*width + width/2) / grid
			if x >= width {
				x = width - 1
			}
			if nv12[rowOff+x] <= 23 {
				black++
			}
			samples++
		}
	}
	return samples > 0 && black >= samples-1
}
