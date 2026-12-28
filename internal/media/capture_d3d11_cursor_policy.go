package media

import (
	"image"
	"time"
)

const (
	win32CursorShowing             uint32 = 0x00000001
	win32CursorSuppressed          uint32 = 0x00000002
	d3d11Win32CursorAcquireSliceMs uint32 = 2
	d3d11Win32CursorIdleSliceMs    uint32 = 10
	d3d11Win32CursorActiveWindow          = 250 * time.Millisecond
	d3d11MaxSlicedAcquireSkips            = 2
)

type d3d11CursorSourceMode uint8

const (
	d3d11CursorDrawNone d3d11CursorSourceMode = iota
	d3d11CursorDrawDXGI
	d3d11CursorDrawWin32ShapeAtDXGIPos
	d3d11CursorDrawWin32Full
)

type d3d11AcquireAttemptOutcome uint8

const (
	d3d11AcquireTimeout d3d11AcquireAttemptOutcome = iota
	d3d11AcquireProduced
	d3d11AcquireSkipped
	d3d11AcquireError
)

// shouldUseSlicedAcquireForWin32Cursor reports whether captureFrameOnWorker
// should poll AcquireNextFrame(0) immediately and slice any remaining wait into
// d3d11Win32CursorAcquireSliceMs steps to check Win32 GetCursorInfo.
// On Windows 10/11 hosts driven via SendInput/SetCursorPos (or with suppressed
// hardware cursor sprites), IDXGIOutputDuplication::AcquireNextFrame does not
// wake on pointer-only moves and otherwise blocks for the full timeoutMs
// (21–38 ms), slashing remote cursor FPS and adding 20–40 ms of input lag.
func shouldUseSlicedAcquireForWin32Cursor(
	hideCursor bool,
	hasFrame bool,
	toggleEmit bool,
	dxgiVisible bool,
	seenDXGIVisible bool,
	fallbackVisible bool,
) bool {
	if !hasFrame {
		return false
	}
	if toggleEmit {
		return true
	}
	if hideCursor || dxgiVisible {
		return false
	}
	return fallbackVisible || !seenDXGIVisible
}

// selectD3D11Win32CursorAcquireSliceMs picks the per-slice wait duration for
// sliced AcquireNextFrame polling. Active cursor motion and live HideCursor
// toggles use a 2 ms slice for 0–2 ms responsiveness; a stationary cursor backs
// off to 10 ms after 250 ms so an idle desktop does not wake the GPU/CPU at
// 500 Hz.
func selectD3D11Win32CursorAcquireSliceMs(now, lastCursorMoveAt time.Time, toggleEmit bool) uint32 {
	if toggleEmit {
		return d3d11Win32CursorAcquireSliceMs
	}
	if !lastCursorMoveAt.IsZero() && now.Sub(lastCursorMoveAt) < d3d11Win32CursorActiveWindow {
		return d3d11Win32CursorAcquireSliceMs
	}
	return d3d11Win32CursorIdleSliceMs
}

// d3d11StaleDXGIPointerTracker detects when DXGI previously reported a visible
// hardware cursor (dxgiVisible=true) but stopped emitting LastMouseUpdateTime
// while Win32 GetCursorInfo coordinates keep moving (e.g. remote SendInput
// after an earlier physical mouse touch on Windows 11), whether on capture
// timeouts or during active desktop animations with LastMouseUpdateTime == 0.
// Stationary cursors or active DXGI mouse streams never trigger demotion.
type d3d11StaleDXGIPointerTracker struct {
	hasBaseline bool
	baseX       int
	baseY       int
}

func (t *d3d11StaleDXGIPointerTracker) reset() {
	t.hasBaseline = false
	t.baseX = 0
	t.baseY = 0
}

func (t *d3d11StaleDXGIPointerTracker) observeNoDXGIMouseUpdate(
	dxgiVisible bool,
	win32OK bool,
	win32Flags uint32,
	screenX, screenY int,
) bool {
	if !dxgiVisible || !win32OK || win32Flags&(win32CursorShowing|win32CursorSuppressed) == 0 {
		t.reset()
		return false
	}
	if !t.hasBaseline {
		t.hasBaseline = true
		t.baseX = screenX
		t.baseY = screenY
		return false
	}
	if screenX != t.baseX || screenY != t.baseY {
		t.reset()
		return true
	}
	return false
}

// runD3D11SlicedAcquire executes AcquireNextFrame with an instant 0 ms probe
// and short Win32-cursor polling slices when sliced is true, or a single direct
// AcquireNextFrame(timeoutMs) call when sliced is false.
func runD3D11SlicedAcquire(
	timeoutMs uint32,
	sliced bool,
	sliceMs uint32,
	now func() time.Time,
	isClosed func() bool,
	tryAcquire func(waitMs uint32) (d3d11AcquireAttemptOutcome, error),
	onTimeout func() (bool, error),
) (produced bool, timedOutAll bool, err error) {
	if !sliced {
		outcome, aerr := tryAcquire(timeoutMs)
		switch outcome {
		case d3d11AcquireProduced:
			return true, false, nil
		case d3d11AcquireError:
			return false, false, aerr
		case d3d11AcquireSkipped:
			return false, false, nil
		default:
			emitted, terr := onTimeout()
			if terr != nil {
				return false, false, terr
			}
			return emitted, !emitted, nil
		}
	}
	if sliceMs == 0 {
		sliceMs = d3d11Win32CursorAcquireSliceMs
	}
	if now == nil {
		now = time.Now
	}
	deadline := now().Add(time.Duration(timeoutMs) * time.Millisecond)
	sawTimeout := false
	skippedCount := 0
	for attempt := 0; ; attempt++ {
		if isClosed != nil && isClosed() {
			return false, false, nil
		}
		var waitMs uint32
		if attempt == 0 {
			waitMs = 0
		} else {
			rem := deadline.Sub(now())
			if rem <= 0 {
				return false, sawTimeout, nil
			}
			remMs := uint32((rem + time.Millisecond - 1) / time.Millisecond)
			if remMs > sliceMs {
				remMs = sliceMs
			}
			waitMs = remMs
		}
		outcome, aerr := tryAcquire(waitMs)
		switch outcome {
		case d3d11AcquireProduced:
			return true, false, nil
		case d3d11AcquireError:
			return false, false, aerr
		case d3d11AcquireTimeout:
			sawTimeout = true
			skippedCount = 0
			emitted, terr := onTimeout()
			if terr != nil {
				return false, false, terr
			}
			if emitted {
				return true, false, nil
			}
			if timeoutMs == 0 {
				return false, true, nil
			}
		case d3d11AcquireSkipped:
			skippedCount++
			if timeoutMs == 0 || skippedCount >= d3d11MaxSlicedAcquireSkips {
				return false, false, nil
			}
		}
	}
}

// resolveD3D11CursorSourceMode decides how D3D11CaptureStream should source the
// remote cursor bitmap and position on a frame.
//   - Normal hardware pointer with DXGI shape: use DXGI directly (zero GDI calls).
//   - DXGI reports Visible=1 without a shape (e.g. mid-session HideCursor toggle
//     or cursor unhidden after typing without a shape change): seed shape via
//     Win32 GetCursorInfo / GetIconInfo and draw at DXGI's exact coordinates.
//   - Windows suppressed the hardware cursor sprite (CURSOR_SUPPRESSED on
//     headless / lid-closed / no-physical-mouse hosts driven by SendInput) or
//     DXGI has never reported a visible hardware cursor yet while Win32 reports
//     CURSOR_SHOWING: fall back to Win32 cursor position + shape.
//   - Win32 flags == 0 (app/typing explicitly hid the cursor) or DXGI hid a
//     previously-active hardware sprite while CURSOR_SHOWING (e.g. DWM baked a
//     software cursor or cursor moved to another monitor): draw nothing.
func resolveD3D11CursorSourceMode(
	hideCursor bool,
	dxgiVisible bool,
	hasDXGIShape bool,
	seenDXGIVisible bool,
	win32OK bool,
	win32Flags uint32,
) d3d11CursorSourceMode {
	if hideCursor {
		return d3d11CursorDrawNone
	}
	if dxgiVisible {
		if hasDXGIShape {
			return d3d11CursorDrawDXGI
		}
		return d3d11CursorDrawWin32ShapeAtDXGIPos
	}
	if !win32OK {
		return d3d11CursorDrawNone
	}
	if win32Flags&win32CursorSuppressed != 0 {
		return d3d11CursorDrawWin32Full
	}
	if !seenDXGIVisible && win32Flags&win32CursorShowing != 0 {
		return d3d11CursorDrawWin32Full
	}
	return d3d11CursorDrawNone
}

// mapWin32CursorToMonitor converts virtual-screen cursor coordinates and icon
// hotspot into monitor-local top-left draw coordinates, returning ok=false when
// the hotspot belongs to a different monitor or the cursor falls fully outside
// the captured output.
func mapWin32CursorToMonitor(
	screenX, screenY, hotX, hotY, cursorW, cursorH int,
	bounds image.Rectangle,
) (px, py int, ok bool) {
	if bounds.Empty() || cursorW <= 0 || cursorH <= 0 {
		return 0, 0, false
	}
	if screenX < bounds.Min.X || screenX >= bounds.Max.X || screenY < bounds.Min.Y || screenY >= bounds.Max.Y {
		return 0, 0, false
	}
	px = screenX - bounds.Min.X - hotX
	py = screenY - bounds.Min.Y - hotY
	if px+cursorW <= 0 || py+cursorH <= 0 || px >= bounds.Dx() || py >= bounds.Dy() {
		return 0, 0, false
	}
	return px, py, true
}

// decodeWin32ColorCursorBGRA converts a top-down 32-bit BGRA GetDIBits color
// cursor buffer (plus optional 1-bpp top-down hbmMask) into straight-alpha BGRA.
// If the color DIB contains a premultiplied alpha channel, channels are safely
// un-premultiplied with clamping; if all alpha bytes are zero, rawMask provides
// binary transparency (1=transparent, 0=opaque).
func decodeWin32ColorCursorBGRA(dst, rawColor, rawMask []byte, width, height, maskStride int) bool {
	if width <= 0 || height <= 0 {
		return false
	}
	need := width * height * 4
	if len(dst) < need || len(rawColor) < need {
		return false
	}
	hasAlpha := false
	maybePremul := true
	hasSemiAlphaColor := false
	for i := 0; i < need; i += 4 {
		b, g, r, a := rawColor[i], rawColor[i+1], rawColor[i+2], rawColor[i+3]
		if a != 0 {
			hasAlpha = true
		}
		if b > a || g > a || r > a {
			maybePremul = false
		}
		if a > 0 && a < 255 && (b > 0 || g > 0 || r > 0) {
			hasSemiAlphaColor = true
		}
	}
	unpremul := hasAlpha && maybePremul && hasSemiAlphaColor
	if hasAlpha {
		for i := 0; i < need; i += 4 {
			b, g, r, a := rawColor[i], rawColor[i+1], rawColor[i+2], rawColor[i+3]
			if unpremul && a > 0 && a < 255 {
				b = byte(min(255, (uint32(b)*255+uint32(a)/2)/uint32(a)))
				g = byte(min(255, (uint32(g)*255+uint32(a)/2)/uint32(a)))
				r = byte(min(255, (uint32(r)*255+uint32(a)/2)/uint32(a)))
			}
			dst[i], dst[i+1], dst[i+2], dst[i+3] = b, g, r, a
		}
		return true
	}
	useMask := len(rawMask) >= maskStride*height && maskStride >= (width+7)/8
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			off := (y*width + x) * 4
			b, g, r := rawColor[off], rawColor[off+1], rawColor[off+2]
			transparent := false
			if useMask {
				maskBit := (rawMask[y*maskStride+(x>>3)] & byte(0x80>>(uint(x)&7))) != 0
				transparent = maskBit && b == 0 && g == 0 && r == 0
			}
			if transparent {
				dst[off], dst[off+1], dst[off+2], dst[off+3] = 0, 0, 0, 0
			} else {
				dst[off], dst[off+1], dst[off+2], dst[off+3] = b, g, r, 255
			}
		}
	}
	return true
}

// decodeWin32MonoCursorBGRA converts a top-down 1-bpp Win32 monochrome cursor
// DIB (top half AND mask, bottom half XOR mask, height = actual cursor height)
// into straight-alpha BGRA.
func decodeWin32MonoCursorBGRA(dst, monoBits []byte, width, height, monoStride int) bool {
	if width <= 0 || height <= 0 || monoStride < (width+7)/8 {
		return false
	}
	if len(dst) < width*height*4 || len(monoBits) < monoStride*height*2 {
		return false
	}
	xorOff := height * monoStride
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			bIdx := x >> 3
			mask := byte(0x80 >> (uint(x) & 7))
			andBit := (monoBits[y*monoStride+bIdx] & mask) != 0
			xorBit := (monoBits[xorOff+y*monoStride+bIdx] & mask) != 0
			off := (y*width + x) * 4
			if !andBit {
				if xorBit {
					dst[off], dst[off+1], dst[off+2], dst[off+3] = 255, 255, 255, 255
				} else {
					dst[off], dst[off+1], dst[off+2], dst[off+3] = 0, 0, 0, 255
				}
			} else if xorBit {
				dst[off], dst[off+1], dst[off+2], dst[off+3] = 96, 96, 96, 235
			} else {
				dst[off], dst[off+1], dst[off+2], dst[off+3] = 0, 0, 0, 0
			}
		}
	}
	return true
}

// builtinFallbackArrowCursorBGRA returns a crisp 16x16 white-fill black-outline
// straight-alpha arrow cursor (hotspot 0,0) as a last-resort guarantee if Win32
// GetIconInfo fails on a headless or restricted desktop.
func builtinFallbackArrowCursorBGRA() ([]byte, int, int, int, int) {
	const w, h = 16, 16
	rows := [h]string{
		"X...............",
		"XX..............",
		"XOX.............",
		"XOOX............",
		"XOOOX...........",
		"XOOOOX..........",
		"XOOOOOX.........",
		"XOOOOOOX........",
		"XOOOOOOOX.......",
		"XOOOOOOOOX......",
		"XOOOOXXXXX......",
		"XOOXOOX.........",
		"XOX.XOOX........",
		"XX..XOOX........",
		".....XOOX.......",
		"......XX........",
	}
	out := make([]byte, w*h*4)
	for y, row := range rows {
		for x := 0; x < w && x < len(row); x++ {
			off := (y*w + x) * 4
			switch row[x] {
			case 'X':
				out[off], out[off+1], out[off+2], out[off+3] = 0, 0, 0, 255
			case 'O':
				out[off], out[off+1], out[off+2], out[off+3] = 255, 255, 255, 255
			}
		}
	}
	return out, w, h, 0, 0
}

// blendStraightAlphaCursorSubrectBGRA blends the clipped cursor sub-rectangle
// [srcL..srcL+patchW, srcT..srcT+patchH] onto a tightly packed patchW x patchH
// BGRA patch in place using straight-alpha SRC_ALPHA / INV_SRC_ALPHA.
func blendStraightAlphaCursorSubrectBGRA(
	patchBGRA []byte,
	patchW, patchH int,
	cursorBGRA []byte,
	cursorW, cursorH, srcL, srcT int,
) bool {
	if patchW <= 0 || patchH <= 0 || cursorW <= 0 || cursorH <= 0 {
		return false
	}
	if srcL < 0 || srcT < 0 || srcL+patchW > cursorW || srcT+patchH > cursorH {
		return false
	}
	if len(patchBGRA) < patchW*patchH*4 || len(cursorBGRA) < cursorW*cursorH*4 {
		return false
	}
	for row := 0; row < patchH; row++ {
		sy := srcT + row
		for col := 0; col < patchW; col++ {
			sx := srcL + col
			sOff := (sy*cursorW + sx) * 4
			dOff := (row*patchW + col) * 4
			a := uint32(cursorBGRA[sOff+3])
			if a == 0 {
				continue
			}
			if a == 255 {
				patchBGRA[dOff+0] = cursorBGRA[sOff+0]
				patchBGRA[dOff+1] = cursorBGRA[sOff+1]
				patchBGRA[dOff+2] = cursorBGRA[sOff+2]
				patchBGRA[dOff+3] = 255
				continue
			}
			inv := 255 - a
			patchBGRA[dOff+0] = byte((uint32(cursorBGRA[sOff+0])*a + uint32(patchBGRA[dOff+0])*inv + 127) / 255)
			patchBGRA[dOff+1] = byte((uint32(cursorBGRA[sOff+1])*a + uint32(patchBGRA[dOff+1])*inv + 127) / 255)
			patchBGRA[dOff+2] = byte((uint32(cursorBGRA[sOff+2])*a + uint32(patchBGRA[dOff+2])*inv + 127) / 255)
			outA := uint32(255)
			if curA := uint32(patchBGRA[dOff+3]); curA < 255 {
				outA = min(255, a+(curA*inv+127)/255)
			}
			patchBGRA[dOff+3] = byte(outA)
		}
	}
	return true
}

// d3d11CursorUVUniforms holds the 16-byte HLSL constant-buffer payload
// mapping [0..1]x[0..1] cursor quad coordinates to the clipped cursor sub-rect.
type d3d11CursorUVUniforms struct {
	U0 float32
	V0 float32
	U1 float32
	V1 float32
}

// computeD3D11CursorQuadUV converts clipped texel bounds [srcL..srcR, srcT..srcB]
// within a cursorW x cursorH cursor texture into normalized UV coordinates.
func computeD3D11CursorQuadUV(srcL, srcT, srcR, srcB int32, cursorW, cursorH int) (d3d11CursorUVUniforms, bool) {
	if cursorW <= 0 || cursorH <= 0 || srcR <= srcL || srcB <= srcT {
		return d3d11CursorUVUniforms{}, false
	}
	if srcL < 0 || srcT < 0 || int(srcR) > cursorW || int(srcB) > cursorH {
		return d3d11CursorUVUniforms{}, false
	}
	invW := 1.0 / float32(cursorW)
	invH := 1.0 / float32(cursorH)
	return d3d11CursorUVUniforms{
		U0: float32(srcL) * invW,
		V0: float32(srcT) * invH,
		U1: float32(srcR) * invW,
		V1: float32(srcB) * invH,
	}, true
}

// blendStraightAlphaCursorPatchBGRA is the pure-Go reference model for
// D3D11CaptureStream's straight-alpha BGRA cursor compositor
// (SrcBlend=SRC_ALPHA, DestBlend=INV_SRC_ALPHA, SrcBlendAlpha=ONE,
// DestBlendAlpha=INV_SRC_ALPHA). Transparent (0,0,0,0) cursor pixels leave the
// underlying desktop BGRA pixels untouched instead of overwriting them with
// opaque black (0,0,0).
func blendStraightAlphaCursorPatchBGRA(
	dstBGRA []byte,
	dstStride, dstW, dstH int,
	cursorBGRA []byte,
	cursorW, cursorH, px, py int,
) bool {
	if dstW <= 0 || dstH <= 0 || dstStride < dstW*4 || len(dstBGRA) < (dstH-1)*dstStride+dstW*4 {
		return false
	}
	if cursorW <= 0 || cursorH <= 0 || len(cursorBGRA) < cursorW*cursorH*4 {
		return false
	}
	sl, st, sr, sb, dl, dt, dr, db, ok := clipD3D11CursorRects(
		px, py, cursorW, cursorH, dstW, dstH, dstW, dstH, false,
	)
	if !ok {
		return false
	}
	w := int(dr - dl)
	h := int(db - dt)
	if w <= 0 || h <= 0 || int(sr-sl) != w || int(sb-st) != h {
		return false
	}
	for row := 0; row < h; row++ {
		sy := int(st) + row
		dy := int(dt) + row
		for col := 0; col < w; col++ {
			sx := int(sl) + col
			dx := int(dl) + col
			sOff := (sy*cursorW + sx) * 4
			dOff := dy*dstStride + dx*4
			a := uint32(cursorBGRA[sOff+3])
			if a == 0 {
				continue
			}
			if a == 255 {
				dstBGRA[dOff+0] = cursorBGRA[sOff+0]
				dstBGRA[dOff+1] = cursorBGRA[sOff+1]
				dstBGRA[dOff+2] = cursorBGRA[sOff+2]
				dstBGRA[dOff+3] = 255
				continue
			}
			inv := 255 - a
			dstBGRA[dOff+0] = byte((uint32(cursorBGRA[sOff+0])*a + uint32(dstBGRA[dOff+0])*inv + 127) / 255)
			dstBGRA[dOff+1] = byte((uint32(cursorBGRA[sOff+1])*a + uint32(dstBGRA[dOff+1])*inv + 127) / 255)
			dstBGRA[dOff+2] = byte((uint32(cursorBGRA[sOff+2])*a + uint32(dstBGRA[dOff+2])*inv + 127) / 255)
			outA := uint32(255)
			if curA := uint32(dstBGRA[dOff+3]); curA < 255 {
				outA = min(255, a+(curA*inv+127)/255)
			}
			dstBGRA[dOff+3] = byte(outA)
		}
	}
	return true
}
