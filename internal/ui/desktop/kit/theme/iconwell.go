package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// IconWellOpts overrides the icon tile recipe. Zero values keep the semantic
// theme defaults.
type IconWellOpts struct {
	Background  ui.Color
	Foreground  ui.Color
	BorderColor ui.Color
	BorderWidth float32
	Radius      float32
	IconRatio   float32
}

// IconWell renders the fixed-size icon tile used by device rows, empty states
// and headers. Accent selects the soft accent fill used for active/online
// affordances; the border only paints in high contrast unless explicitly set.
func IconWell(c *ui.Context, st styles.ThemeStyle, icon *ui.SVG, size float32, accent bool, opts IconWellOpts) {
	bg := st.Color(styles.ColorSurfaceAlt)
	fg := st.Color(styles.ColorTextMuted)
	border := st.Color(styles.ColorBorder)
	if accent {
		bg = st.Color(styles.ColorAccentSoft)
		fg = st.Color(styles.ColorFocusRing)
		border = st.Color(styles.ColorAccentBorder)
	}
	if opts.Background != (ui.Color{}) {
		bg = opts.Background
	}
	if opts.Foreground != (ui.Color{}) {
		fg = opts.Foreground
	}
	if opts.BorderColor != (ui.Color{}) {
		border = opts.BorderColor
	}
	radius := opts.Radius
	if radius <= 0 {
		radius = 8
	}
	ratio := opts.IconRatio
	if ratio <= 0 {
		ratio = 0.48
	}
	well := ui.Column(c).
		Width(size).
		Height(size).
		Radius(radius).
		Background(bg).
		Center().
		Shrink(0)
	borderWidth := opts.BorderWidth
	if borderWidth <= 0 && c.Preferences().HighContrast {
		borderWidth = 1
	}
	if borderWidth > 0 {
		well.Border(borderWidth, border)
	}
	well.Children(func() {
		ui.Icon(c, icon).Size(size*ratio, size*ratio).TextColor(fg)
	})
}
