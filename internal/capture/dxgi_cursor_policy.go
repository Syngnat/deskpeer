package capture

import "image"

const (
	dxgiWin32CursorShowing    uint32 = 0x00000001
	dxgiWin32CursorSuppressed uint32 = 0x00000002
)

type dxgiCursorSourceMode uint8

const (
	dxgiCursorDrawNone dxgiCursorSourceMode = iota
	dxgiCursorDrawDXGI
	dxgiCursorDrawWin32ShapeAtDXGIPos
	dxgiCursorDrawWin32Full
)

// resolveDXGICursorSourceMode chooses between DXGI pointer metadata and Win32
// GetCursorInfo fallback for DXGIDisplayStream (matching D3D11CaptureStream).
func resolveDXGICursorSourceMode(
	hideCursor bool,
	dxgiVisible bool,
	hasDXGIShape bool,
	seenDXGIVisible bool,
	win32OK bool,
	win32Flags uint32,
) dxgiCursorSourceMode {
	if hideCursor {
		return dxgiCursorDrawNone
	}
	if dxgiVisible {
		if hasDXGIShape {
			return dxgiCursorDrawDXGI
		}
		return dxgiCursorDrawWin32ShapeAtDXGIPos
	}
	if !win32OK {
		return dxgiCursorDrawNone
	}
	if win32Flags&dxgiWin32CursorSuppressed != 0 {
		return dxgiCursorDrawWin32Full
	}
	if !seenDXGIVisible && win32Flags&dxgiWin32CursorShowing != 0 {
		return dxgiCursorDrawWin32Full
	}
	return dxgiCursorDrawNone
}

func mapDXGIWin32CursorToMonitor(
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

func decodeDXGIWin32ColorCursorBGRA(dst, rawColor, rawMask []byte, width, height, maskStride int) bool {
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

func decodeDXGIWin32MonoCursorBGRA(dst, monoBits []byte, width, height, monoStride int) bool {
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

func builtinDXGIFallbackArrowCursorBGRA() ([]byte, int, int, int, int) {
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

func compositeStraightAlphaCursorBGRA(bgra []byte, width, height, px, py int, cursorBGRA []byte, cw, ch int) {
	if width <= 0 || height <= 0 || cw <= 0 || ch <= 0 {
		return
	}
	stride := width * 4
	if len(bgra) < height*stride || len(cursorBGRA) < cw*ch*4 {
		return
	}
	for row := 0; row < ch; row++ {
		dy := py + row
		if dy < 0 || dy >= height {
			continue
		}
		for col := 0; col < cw; col++ {
			dx := px + col
			if dx < 0 || dx >= width {
				continue
			}
			sOff := (row*cw + col) * 4
			a := uint32(cursorBGRA[sOff+3])
			if a == 0 {
				continue
			}
			dOff := dy*stride + dx*4
			if a == 255 {
				bgra[dOff] = cursorBGRA[sOff]
				bgra[dOff+1] = cursorBGRA[sOff+1]
				bgra[dOff+2] = cursorBGRA[sOff+2]
				bgra[dOff+3] = 255
				continue
			}
			inv := 255 - a
			bgra[dOff] = byte((uint32(cursorBGRA[sOff])*a + uint32(bgra[dOff])*inv + 127) / 255)
			bgra[dOff+1] = byte((uint32(cursorBGRA[sOff+1])*a + uint32(bgra[dOff+1])*inv + 127) / 255)
			bgra[dOff+2] = byte((uint32(cursorBGRA[sOff+2])*a + uint32(bgra[dOff+2])*inv + 127) / 255)
			bgra[dOff+3] = 255
		}
	}
}
