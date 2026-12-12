package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// BottomBar renders the floating utility bar shared by desktop pages.
func BottomBar(c *ui.Context, st styles.ThemeStyle, opts BottomBarOpts, fn func()) {
	maxWidth, height := opts.MaxWidth, opts.Height
	padH, gap, radius := opts.PadH, opts.Gap, opts.Radius
	if maxWidth <= 0 {
		maxWidth = 1160
	}
	if height <= 0 {
		height = 54
	}
	if padH <= 0 {
		padH = 14
	}
	if gap <= 0 {
		gap = 12
	}
	if radius <= 0 {
		radius = st.Radius(styles.RadiusRoleLG)
	}
	ui.Row(c).WidthPercent(100).Justify(ui.Center).Padding(0, 20, 14, 20).Shrink(0).Children(func() {
		bar := ui.Row(c).
			WidthPercent(100).
			MaxWidth(maxWidth).
			Height(height).
			Padding(0, padH).
			Gap(gap).
			Radius(radius).
			AlignItems(ui.Center)
		st.ApplySurface(bar, styles.RoleCard, styles.SurfaceState{}).Children(fn)
	})
}
