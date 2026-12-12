package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// Toast renders a floating top-center status pill with a leading tone dot.
// Call inside kit.OverlayHost so enter and exit transitions play smoothly.
func Toast(c *ui.Context, st styles.ThemeStyle, text string, opts ToastOpts) {
	if text == "" {
		return
	}
	reduceMotion := c.Preferences().ReduceMotion
	tp := st.Tone(opts.Tone)
	top := opts.Top
	if top <= 0 {
		top = 64
	}
	key := opts.Key
	if key == "" {
		key = "toast:" + text
	}
	wrap := ui.Row(c).Absolute().Left(0).Right(0).Top(top).Justify(ui.Center).ZIndex(40).PassThrough()
	motion.ApplyToastTransition(wrap, key, reduceMotion).Children(func() {
		padV, padH, gap := float32(8), float32(16), float32(8)
		if opts.PadV > 0 {
			padV = opts.PadV
		}
		if opts.PadH > 0 {
			padH = opts.PadH
		}
		if opts.Gap > 0 {
			gap = opts.Gap
		}
		radius := st.Radius(styles.RadiusRolePill)
		if opts.Radius > 0 {
			radius = opts.Radius
		}
		pill := ui.Row(c).Padding(padV, padH).Gap(gap).Radius(radius).AlignItems(ui.Center).PassThrough()
		if opts.MaxWidth > 0 {
			pill.MaxWidth(opts.MaxWidth)
		}
		if !opts.NoSurface {
			st.ApplySurface(pill, styles.RoleModal, styles.SurfaceState{})
		}
		if opts.Background != (ui.Color{}) {
			pill.Background(opts.Background)
		}
		if opts.BorderColor != (ui.Color{}) {
			width := opts.BorderWidth
			if width <= 0 {
				width = 1
			}
			pill.Border(width, opts.BorderColor)
		}
		if opts.ShadowColor != (ui.Color{}) {
			pill.Shadow(opts.ShadowX, opts.ShadowY, opts.ShadowBlur, opts.ShadowSpread, opts.ShadowColor)
		}
		pill.Children(func() {
			dotCol := tp.Dot
			if opts.DotColor != (ui.Color{}) {
				dotCol = opts.DotColor
			}
			dotR := st.Radius(styles.RadiusRolePill)
			if opts.DotRadius > 0 {
				dotR = opts.DotRadius
			}
			ui.Box(c).Width(7).Height(7).Radius(dotR).Background(dotCol)
			fontSize := st.FontSize(styles.TextRoleLabel)
			if opts.FontSize > 0 {
				fontSize = opts.FontSize
			}
			weight := 500
			if opts.FontWeight > 0 {
				weight = opts.FontWeight
			}
			textCol := st.Color(styles.ColorTextPrimary)
			if opts.TextColor != (ui.Color{}) {
				textCol = opts.TextColor
			}
			ui.Text(c, text).FontSize(fontSize).FontWeight(weight).TextColor(textCol).SingleLine()
		})
	})
}
