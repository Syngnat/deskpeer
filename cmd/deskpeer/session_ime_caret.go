package main

import (
	"github.com/egoist/mygo/ui"
)

// imeCaretHeight is the caret box height reported to the system input method.
// Only X/Y steer the candidate window; the height keeps the box realistic.
const imeCaretHeight = 16

// computeIMECaretRect maps a remote normalized pointer position (0..1) onto
// the session stage element so the system IME places its candidate window at
// the remote cursor instead of the stage's top-left corner (2026-12-12 field
// report: "拼音候选框一直钉在左上角"). The stage element fills its box, so
// element-local coordinates are stage-local DIPs.
func computeIMECaretRect(bounds ui.Rect, nx, ny float32, fitMode, srcW, srcH int, actualW, actualH, actualPanX, actualPanY float32, displayScale float64) ui.Rect {
	rect := ui.Rect{X: 0, Y: 0, W: 1, H: imeCaretHeight}
	if bounds.W <= 0 || bounds.H <= 0 {
		return rect
	}
	switch fitMode {
	case sessionFitActual:
		if actualW <= 0 || actualH <= 0 {
			return rect
		}
		offX, offY := computeActualPixelPlacementSnapped(bounds.W, bounds.H, actualW, actualH, actualPanX, actualPanY, displayScale)
		rect.X = offX + nx*actualW
		rect.Y = offY + ny*actualH
	case sessionFitFill:
		rect.X = nx * bounds.W
		rect.Y = ny * bounds.H
	default: // sessionFitContain and anything unknown render letterboxed
		if srcW <= 0 || srcH <= 0 {
			return rect
		}
		scale := bounds.W / float32(srcW)
		if bounds.H/float32(srcH) < scale {
			scale = bounds.H / float32(srcH)
		}
		drawW := float32(srcW) * scale
		drawH := float32(srcH) * scale
		rect.X = (bounds.W-drawW)/2 + nx*drawW
		rect.Y = (bounds.H-drawH)/2 + ny*drawH
	}
	rect.X = min(max(rect.X, 0), bounds.W-1)
	rect.Y = min(max(rect.Y, 0), bounds.H-1)
	return rect
}

// imeCaretRect feeds the current remote pointer position to the stage's
// TextCaret so IME candidate windows follow the remote caret.
func (cs *controllerSession) imeCaretRect(c *ui.Context) ui.Rect {
	fallback := ui.Rect{X: 0, Y: 0, W: 1, H: imeCaretHeight}
	if cs == nil || c == nil || cs.bitmap == nil {
		return fallback
	}
	bounds := cs.screen.Bounds(c)
	if bounds.W <= 0 || bounds.H <= 0 {
		return fallback
	}
	srcW, srcH := cs.bitmap.Size()
	cs.inputMu.Lock()
	nx, ny := float32(cs.lastPointerX), float32(cs.lastPointerY)
	cs.inputMu.Unlock()
	if cs.fitMode == sessionFitActual {
		dipW, dipH := cs.actualModeDipSize()
		return computeIMECaretRect(bounds, nx, ny, cs.fitMode, srcW, srcH, dipW, dipH, cs.actualPanX, cs.actualPanY, cs.displayScaleFactor())
	}
	return computeIMECaretRect(bounds, nx, ny, cs.fitMode, srcW, srcH, 0, 0, 0, 0, 1)
}
