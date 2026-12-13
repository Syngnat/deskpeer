package main

import (
	"unicode"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// imeCaretHeight is the caret box height reported to the system input method.
// Only X/Y steer the candidate window; the height keeps the box realistic.
const (
	imeCaretHeight   = 16
	imePreeditHeight = 30
	imePreeditMargin = 8
	imePreeditGap    = 6
)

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

// splitIMEPreeditText splits an active IME composition string at rune index caret.
// Negative caret indices default to the end of the string (matching platforms
// that omit an explicit caret offset).
func splitIMEPreeditText(text string, caret int) (before, after string) {
	runes := []rune(text)
	idx := caret
	if idx < 0 || idx > len(runes) {
		idx = len(runes)
	}
	return string(runes[:idx]), string(runes[idx:])
}

// estimateIMEPreeditWidth approximates the rendered width of the preedit pill
// in stage-local DIPs so horizontal clamping keeps the pill inside the viewport.
func estimateIMEPreeditWidth(text string) float32 {
	var w float32 = 24 // horizontal padding + caret + border
	for _, r := range text {
		if unicode.Is(unicode.Han, r) || r > 0x2e80 {
			w += 14
		} else {
			w += 8.2
		}
	}
	if w < 44 {
		w = 44
	}
	return w
}

// computeIMEPreeditPosition anchors the preedit pill directly above the IME
// caret (so it sits cleanly above the OS candidate window, which opens below
// caretRect), flipping below only near the top edge and clamping inside bounds.
func computeIMEPreeditPosition(stageBounds, caretRect ui.Rect, estWidth, pillHeight float32) (left, top float32) {
	if stageBounds.W <= 0 || stageBounds.H <= 0 {
		return imePreeditMargin, imePreeditMargin
	}
	if pillHeight <= 0 {
		pillHeight = imePreeditHeight
	}
	if estWidth <= 0 {
		estWidth = 44
	}
	maxLeft := stageBounds.W - estWidth - imePreeditMargin
	if maxLeft < imePreeditMargin {
		maxLeft = imePreeditMargin
	}
	left = caretRect.X - 6
	if left < imePreeditMargin {
		left = imePreeditMargin
	} else if left > maxLeft {
		left = maxLeft
	}

	top = caretRect.Y - pillHeight - imePreeditGap
	if top < imePreeditMargin {
		top = caretRect.Y + caretRect.H + imePreeditGap
	}
	maxTop := stageBounds.H - pillHeight - imePreeditMargin
	if maxTop < imePreeditMargin {
		maxTop = imePreeditMargin
	}
	if top > maxTop {
		top = maxTop
	}
	if top < imePreeditMargin {
		top = imePreeditMargin
	}
	return left, top
}

// imeCaretRect feeds the current remote pointer position to the stage's
// TextCaret so IME candidate windows follow the remote caret.
func (cs *controllerSession) imeCaretRect(c *ui.Context) ui.Rect {
	fallback := ui.Rect{X: 0, Y: 0, W: 1, H: imeCaretHeight}
	if cs == nil || c == nil {
		return fallback
	}
	bounds := cs.screen.Bounds(c)
	if bounds.W <= 0 || bounds.H <= 0 {
		return fallback
	}
	srcW, srcH := cs.remoteFrameSize()
	cs.inputMu.Lock()
	nx, ny := float32(cs.lastPointerX), float32(cs.lastPointerY)
	cs.inputMu.Unlock()
	if cs.fitMode == sessionFitActual {
		dipW, dipH := cs.actualModeDipSize()
		return computeIMECaretRect(bounds, nx, ny, cs.fitMode, srcW, srcH, dipW, dipH, cs.actualPanX, cs.actualPanY, cs.displayScaleFactor())
	}
	return computeIMECaretRect(bounds, nx, ny, cs.fitMode, srcW, srcH, 0, 0, 0, 0, 1)
}

// renderIMEPreeditOverlay draws the active IME composition (e.g. Pinyin letters)
// right above the IME caret so users can see what they are typing alongside the
// OS candidate window on both Classic 12T and N4 stages.
func (cs *controllerSession) renderIMEPreeditOverlay(c *ui.Context) {
	if cs == nil || c == nil {
		return
	}
	text, caret := cs.imeComposeSnapshot()
	if text == "" {
		return
	}
	bounds := cs.screen.Bounds(c)
	caretRect := cs.imeCaretRect(c)
	estW := estimateIMEPreeditWidth(text)
	left, top := computeIMEPreeditPosition(bounds, caretRect, estW, imePreeditHeight)
	before, after := splitIMEPreeditText(text, caret)

	dark := false
	if cs.app != nil {
		dark = cs.app.resolveDarkMode(c)
	} else if base := c.Theme(); base != nil {
		dark = base.Dark
	}
	tok := styles.Resolve(dark, c.Preferences().HighContrast)
	maxW := bounds.W - imePreeditMargin*2
	if maxW < 120 {
		maxW = 120
	}

	ui.Box(c).
		Key("session-ime-preedit").
		Absolute().
		Left(left).
		Top(top).
		ZIndex(18).
		MaxWidth(maxW).
		Padding(4, 10).
		Radius(styles.RadiusSM).
		Background(tok.ColorStageRaised).
		Border(1, tok.ColorStageAccent).
		PassThrough().
		Children(func() {
			ui.Column(c).Gap(2).PassThrough().Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(0).PassThrough().Children(func() {
					if before != "" {
						ui.Text(c, before).FontSize(13).FontWeight(500).TextColor(tok.ColorStageText).SingleLine()
					}
					ui.Box(c).Width(1.5).Height(15).Radius(1).Background(tok.ColorStageAccent).Shrink(0)
					if after != "" {
						ui.Text(c, after).FontSize(13).FontWeight(500).TextColor(tok.ColorStageText).SingleLine()
					}
				})
				ui.Box(c).WidthPercent(100).Height(1.5).Radius(1).Background(tok.ColorStageAccent)
			})
		})
}
