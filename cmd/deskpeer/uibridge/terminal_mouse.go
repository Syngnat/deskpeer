package uibridge

import "github.com/egoist/mygo/ui"

// TerminalViewportCellFromPoint maps a scroll-local pointer coordinate (x, y)
// onto a 1-based VT viewport cell (col1, row1) for mouse event reporting.
// Returns ok=false when the pointer falls outside the live terminal grid (e.g.
// inside scrollback history above the active viewport).
func TerminalViewportCellFromPoint(
	x, y float32,
	scroll *ui.ScrollState,
	padX, padY, fontSize, lineHeight float32,
	scrollbackLen, gridCols, gridRows int,
) (col1, row1 int, ok bool) {
	if gridCols <= 0 || gridRows <= 0 {
		return 0, 0, false
	}
	if fontSize <= 0 {
		fontSize = 12.5
	}
	if lineHeight <= 0 {
		lineHeight = 1.4
	}
	scrollY := float32(0)
	scrollX := float32(0)
	if scroll != nil {
		if scroll.Y > 0 {
			if scroll.MaxY > 0 && scroll.Y > scroll.MaxY {
				scrollY = scroll.MaxY
			} else {
				scrollY = scroll.Y
			}
		}
		if scroll.X > 0 {
			if scroll.MaxX > 0 && scroll.X > scroll.MaxX {
				scrollX = scroll.MaxX
			} else {
				scrollX = scroll.X
			}
		}
	}
	lineH := fontSize * lineHeight
	charW := fontSize * 0.61
	cy := y + scrollY - padY
	cx := x + scrollX - padX
	if cy < 0 || cx < 0 {
		return 0, 0, false
	}
	absRow := int(cy / lineH)
	vRow := absRow - scrollbackLen
	if vRow < 0 || vRow >= gridRows {
		return 0, 0, false
	}
	col := int(cx/charW) + 1
	if col < 1 {
		col = 1
	}
	if col > gridCols {
		col = gridCols
	}
	return col, vRow + 1, true
}
