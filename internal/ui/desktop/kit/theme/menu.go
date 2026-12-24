package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// MenuRow renders one navigation category row with an optional sliding thumb.
func MenuRow(c *ui.Context, st styles.ThemeStyle, opts MenuRowOpts) {
	key := opts.Key
	if key == "" {
		key = opts.Label
	}
	btn := ui.ButtonBase(c).
		Key(key).
		Label(opts.Label).
		WidthPercent(100).
		Height(36).
		Padding(0, 10).
		Radius(st.Radius(styles.RadiusRoleSM)).
		AlignItems(ui.Center).
		Disabled(opts.Disabled)
	if opts.Active {
		btn.ZIndex(1)
	} else {
		btn.ZIndex(2)
	}
	motion.ApplyTactilePose(btn, false, btn.Pressed(), opts.ReduceMotion)
	fg := st.Color(styles.ColorTextSecondary)
	const weight = 500
	if opts.Active {
		fg = st.Color(styles.ColorTextPrimary)
	} else if btn.Hovered() && !opts.Disabled {
		fg = st.Color(styles.ColorTextPrimary)
		btn = st.ApplySurface(btn, styles.RoleListRow, styles.SurfaceState{Hovered: true})
	}
	if btn.FocusVisible() {
		btn.FocusRingColor(st.Color(styles.ColorFocusRing))
	}
	btn.Children(func() {
		if opts.Active && opts.ShowThumb {
			thumbKey := opts.ThumbKey
			if thumbKey == "" {
				thumbKey = "menu-active-thumb"
			}
			thumb := ui.Box(c).
				Key(thumbKey).
				Absolute().Left(0).Top(0).Right(0).Bottom(0).
				Radius(st.Radius(styles.RadiusRoleSM)).
				PassThrough()
			st.ApplySurface(thumb, styles.RoleThumb, styles.SurfaceState{Hovered: btn.Hovered()})
			motion.ApplyMatchedThumb(thumb, opts.GroupKey, opts.ReduceMotion)
		}
		ui.Row(c).WidthPercent(100).Gap(8).AlignItems(ui.Center).ZIndex(1).Children(func() {
			if opts.Icon != 0 {
				ui.Icon(c, icons.SVG(opts.Icon)).Size(float32(icons.SizeSM), float32(icons.SizeSM)).TextColor(fg)
			}
			ui.Text(c, opts.Label).FontSize(st.FontSize(styles.TextRoleLabel)).FontWeight(weight).TextColor(fg).Grow(1).SingleLine().TruncateMiddle()
			if opts.Badge != "" {
				StatusPill(c, st, opts.Badge, opts.BadgeTone, false)
			}
		})
	})
	if btn.Clicked() && !opts.Disabled && opts.OnClick != nil {
		opts.OnClick()
	}
}
