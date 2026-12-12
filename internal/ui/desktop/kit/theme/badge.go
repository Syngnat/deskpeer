package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// Badge renders a compact status pill with an optional leading decoration.
func Badge(c *ui.Context, st styles.ThemeStyle, text string, opts BadgeOpts) ui.Element {
	tp := st.Tone(styles.ToneNeutral)
	bg := tp.BG
	fg := tp.FG
	if opts.Background != (ui.Color{}) {
		bg = opts.Background
	}
	if opts.TextColor != (ui.Color{}) {
		fg = opts.TextColor
	}
	padV, padL, padR, gap := float32(3), float32(9), float32(9), float32(5)
	if opts.PadV > 0 {
		padV = opts.PadV
	}
	if opts.PadLeft > 0 {
		padL = opts.PadLeft
	}
	if opts.PadRight > 0 {
		padR = opts.PadRight
	}
	if opts.Gap > 0 {
		gap = opts.Gap
	}
	radius := st.Radius(styles.RadiusRolePill)
	if opts.Radius > 0 {
		radius = opts.Radius
	}
	el := ui.Row(c).
		Gap(gap).
		Padding(padV, padR, padV, padL).
		Radius(radius).
		AlignItems(ui.Center).
		Background(bg).
		Shrink(0)
	if opts.Height > 0 {
		el.Height(opts.Height)
	}
	if opts.BorderWidth > 0 && opts.BorderColor != (ui.Color{}) {
		el.Border(opts.BorderWidth, opts.BorderColor)
	}
	motion.ApplySurfaceTransition(el, opts.ReduceMotion)
	el.Children(func() {
		if opts.Leading != nil {
			opts.Leading(c)
		}
		fontSize := st.FontSize(styles.TextRoleCaption)
		if opts.FontSize > 0 {
			fontSize = opts.FontSize
		}
		weight := 600
		if opts.FontWeight > 0 {
			weight = opts.FontWeight
		}
		txt := ui.Text(c, text).FontSize(fontSize).FontWeight(weight).TextColor(fg)
		if opts.SingleLine || opts.TruncateMiddle {
			txt.SingleLine()
		}
		if opts.MaxWidth > 0 {
			txt.MaxWidth(opts.MaxWidth)
		}
		if opts.TruncateMiddle {
			txt.TruncateMiddle()
		}
		if opts.NumericMotion {
			motion.ApplyNumericTransition(txt, opts.ReduceMotion)
		}
	})
	return el
}
