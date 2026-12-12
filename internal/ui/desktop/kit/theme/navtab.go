package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// NavTab renders one horizontal top-navigation tab. The active tab paints a
// matched-geometry thumb behind its icon/label/badge.
func NavTab(c *ui.Context, st styles.ThemeStyle, opts NavTabOpts) ui.Element {
	h := opts.Height
	if h <= 0 {
		h = 32
	}
	padX := opts.PadX
	if padX <= 0 {
		padX = 11
	}
	gap := opts.Gap
	if gap <= 0 {
		gap = 6
	}
	r := opts.Radius
	if r <= 0 {
		r = st.Radius(styles.RadiusRoleSM)
	}
	btn := ui.ButtonBase(c).
		Label(opts.Label).
		Height(h).
		Padding(0, padX).
		Radius(r).
		Gap(gap).
		AlignItems(ui.Center).
		Shrink(0)
	if opts.Active {
		btn.ZIndex(1)
	} else {
		btn.ZIndex(2)
	}
	motion.ApplyTactilePose(btn, false, btn.Pressed(), opts.ReduceMotion)
	motion.ApplySurfaceTransition(btn, opts.ReduceMotion)

	textCol := opts.InactiveColor
	if textCol == (ui.Color{}) {
		textCol = st.Color(styles.ColorTextSecondary)
	}
	if opts.Active {
		textCol = opts.ActiveColor
		if textCol == (ui.Color{}) {
			textCol = st.Color(styles.ColorTextPrimary)
		}
	} else if btn.Hovered() || btn.Pressed() {
		textCol = opts.ActiveColor
		if textCol == (ui.Color{}) {
			textCol = st.Color(styles.ColorTextPrimary)
		}
	}
	iconCol := opts.InactiveColor
	if iconCol == (ui.Color{}) {
		iconCol = st.Color(styles.ColorTextMuted)
	}
	if opts.Active {
		iconCol = opts.ActiveIconColor
		if iconCol == (ui.Color{}) {
			iconCol = st.Color(styles.ColorTextPrimary)
		}
	}
	if !opts.Active {
		st.ApplySurface(btn, styles.RoleGhost, styles.SurfaceState{
			Hovered: btn.Hovered(),
			Pressed: btn.Pressed(),
		})
		if opts.PressedBackground != (ui.Color{}) && btn.Pressed() {
			btn.Background(opts.PressedBackground)
		} else if opts.HoverBackground != (ui.Color{}) && btn.Hovered() {
			btn.Background(opts.HoverBackground)
		}
	}
	btn.Children(func() {
		if opts.Active && opts.ShowThumb {
			thumbKey := opts.ThumbKey
			if thumbKey == "" {
				thumbKey = "nav-active-thumb"
			}
			thumb := ui.Box(c).
				Key(thumbKey).
				Absolute().Left(0).Top(0).Right(0).Bottom(0).
				Radius(r).
				PassThrough()
			if opts.ThumbBackground != (ui.Color{}) {
				thumb.Background(opts.ThumbBackground)
			} else {
				st.ApplySurface(thumb, styles.RoleThumb, styles.SurfaceState{Hovered: btn.Hovered()})
			}
			if opts.ThumbBorderColor != (ui.Color{}) {
				thumb.Border(1, opts.ThumbBorderColor)
			}
			motion.ApplyMatchedThumb(thumb, opts.GroupKey, opts.ReduceMotion)
		}
		ui.Row(c).Gap(gap).AlignItems(ui.Center).ZIndex(1).Children(func() {
			svg := opts.IconSVG
			if svg == nil && opts.Icon != 0 {
				svg = icons.SVG(opts.Icon)
			}
			if svg != nil {
				size := float32(15)
				if opts.IconSize > 0 {
					size = opts.IconSize
				}
				ui.Icon(c, svg).Size(size, size).TextColor(iconCol)
			}
			fontSize := st.FontSize(styles.TextRoleLabel)
			if opts.FontSize > 0 {
				fontSize = opts.FontSize
			}
			weight := 600
			if opts.FontWeight > 0 {
				weight = opts.FontWeight
			}
			ui.Text(c, opts.Label).FontSize(fontSize).FontWeight(weight).TextColor(textCol)
			if opts.Badge != "" {
				badgeBG, badgeFG := opts.BadgeBackground, opts.BadgeTextColor
				if opts.Active {
					badgeBG, badgeFG = opts.BadgeActiveBackground, opts.BadgeActiveTextColor
				}
				Badge(c, st, opts.Badge, BadgeOpts{
					Background:    badgeBG,
					TextColor:     badgeFG,
					PadV:          1,
					PadLeft:       6,
					PadRight:      6,
					FontSize:      10.5,
					FontWeight:    600,
					NumericMotion: true,
					ReduceMotion:  opts.ReduceMotion,
				})
			}
		})
	})
	if btn.Clicked() && opts.OnClick != nil {
		opts.OnClick()
	}
	return btn
}
