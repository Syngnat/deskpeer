package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// BrandMarkOpts supplies the brand artwork and its recipe. The mark is a
// square logo tile: rounded background, 1 px border and optional inset
// highlight. Colors fall back to accent roles when unset.
type BrandMarkOpts struct {
	Image        *ui.SVG
	Background   ui.Color
	BorderColor  ui.Color
	BorderWidth  float32
	RadiusFactor float32
	IconRatio    float32
	InsetShadow  ui.Color
}

// BrandMark renders the DeskPeer logo tile at the requested edge size.
func BrandMark(c *ui.Context, st styles.ThemeStyle, size float32, opts BrandMarkOpts) {
	bg := opts.Background
	if bg == (ui.Color{}) {
		bg = st.Color(styles.ColorAccentSoft)
	}
	border := opts.BorderColor
	if border == (ui.Color{}) {
		border = st.Color(styles.ColorAccentBorder)
	}
	borderWidth := opts.BorderWidth
	if borderWidth <= 0 {
		borderWidth = 1
	}
	radiusFactor := opts.RadiusFactor
	if radiusFactor <= 0 {
		radiusFactor = 0.26
	}
	iconRatio := opts.IconRatio
	if iconRatio <= 0 {
		iconRatio = 0.78
	}
	mark := ui.Column(c).
		Width(size).
		Height(size).
		Radius(size*radiusFactor).
		Background(bg).
		Border(borderWidth, border).
		Center().
		Shrink(0)
	if opts.InsetShadow != (ui.Color{}) {
		mark.InsetShadow(0, 1, 0, 0, opts.InsetShadow)
	}
	mark.Children(func() {
		if opts.Image != nil {
			ui.Image(c, opts.Image).Size(size*iconRatio, size*iconRatio).Fit(ui.Contain)
		}
	})
}
