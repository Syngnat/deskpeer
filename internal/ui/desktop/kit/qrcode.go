package kit

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// QRCode draws a vector QR matrix with a full ISO/IEC 18004 4-module quiet zone
// inside a fixed size x size box using a single canvas node.
func QRCode(c *ui.Context, tok styles.Tokens, matrix [][]bool, size float32) {
	bg, fg := styles.QRColors(tok)
	ui.Column(c).
		Width(size).
		Height(size).
		Radius(styles.RadiusMD).
		Background(bg).
		Border(1, tok.ColorDivider).
		Padding(2).
		Center().
		Children(func() {
			ui.Box(c).Fill().Draw(func(painter *ui.Painter, rect ui.Rect) {
				n := len(matrix)
				if n == 0 {
					return
				}
				const quietModules = 4
				totalModules := float32(n + quietModules*2)
				cell := min(rect.W, rect.H) / totalModules
				ox := rect.X + (rect.W-cell*float32(n))*0.5
				oy := rect.Y + (rect.H-cell*float32(n))*0.5
				for r, row := range matrix {
					for col, dark := range row {
						if dark {
							painter.Fill(ui.Rect{
								X: ox + float32(col)*cell,
								Y: oy + float32(r)*cell,
								W: cell + 0.15,
								H: cell + 0.15,
							}, fg, 0)
						}
					}
				}
			})
		})
}
