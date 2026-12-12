package theme

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/icons"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func segmentGroupKey(items []SegmentItem, pill bool) string {
	var b strings.Builder
	if pill {
		b.WriteString("pill:")
	} else {
		b.WriteString("seg:")
	}
	for idx, it := range items {
		if idx > 0 {
			b.WriteByte('|')
		}
		b.WriteString(it.Label)
	}
	return b.String()
}

// Segmented renders a themed segmented control with a matched-geometry thumb.
// The groove/track material comes from the theme; sizing and motion are shared.
func Segmented(c *ui.Context, st styles.ThemeStyle, items []SegmentItem, activeIdx int, opts SegmentedOpts) ui.Element {
	r := st.Radius(styles.RadiusRoleMD)
	itemR := st.Radius(styles.RadiusRoleSM)
	if opts.Pill {
		r = st.Radius(styles.RadiusRolePill)
		itemR = st.Radius(styles.RadiusRolePill)
	}
	if opts.TrackRadius > 0 {
		r = opts.TrackRadius
	}
	if opts.ItemRadius > 0 {
		itemR = opts.ItemRadius
	}
	padV, padH, gap := float32(3), float32(4), float32(3)
	if opts.PadV > 0 {
		padV = opts.PadV
	}
	if opts.PadH > 0 {
		padH = opts.PadH
	}
	if opts.Gap > 0 {
		gap = opts.Gap
	}
	groupKey := segmentGroupKey(items, opts.Pill)
	track := ui.Row(c).
		Padding(padV, padH).
		Gap(gap).
		Radius(r).
		AlignItems(ui.Center)
	if opts.Height > 0 {
		track.Height(opts.Height)
	} else if !opts.AutoHeight {
		track.Height(36)
	}
	if opts.FullWidth {
		track.WidthPercent(100)
	} else {
		track.Shrink(0)
	}
	track = st.ApplySurface(track, styles.RoleGroove, styles.SurfaceState{})
	if opts.TrackBackground != (ui.Color{}) {
		track.Background(opts.TrackBackground)
	}
	if opts.NoTrackBorder {
		track.Border(0, ui.Color{})
	} else if opts.TrackBorderColor != (ui.Color{}) {
		track.Border(1, opts.TrackBorderColor)
	}
	itemH, itemPadX, fontSize, weight := segmentItemMetrics(st, opts)
	track.Children(func() {
		for idx, it := range items {
			i := idx
			selected := i == activeIdx
			a11y := it.Label
			if it.A11yLabel != "" {
				a11y = it.A11yLabel
			}
			seg := ui.ButtonBase(c).
				Key(i).
				Label(a11y).
				Height(itemH).
				Padding(0, itemPadX).
				Radius(itemR).
				Center()
			if selected {
				seg.ZIndex(1)
			} else {
				seg.ZIndex(2)
			}
			if opts.FullWidth {
				seg.Grow(1)
				if opts.MinWidthZero {
					seg.MinWidth(0)
				}
			} else {
				seg.Shrink(0)
			}
			if it.Disabled {
				// Keep disabled options in place (L-095) at a gentler opacity.
				seg.Disabled(true).DimDisabled(false).Opacity(0.72)
			}
			if it.Tooltip != "" {
				seg.Tooltip(it.Tooltip)
			}
			motion.ApplyTactilePose(seg, false, !it.Disabled && seg.Pressed(), opts.ReduceMotion)
			fg := st.Color(styles.ColorTextSecondary)
			if opts.InactiveColor != (ui.Color{}) {
				fg = opts.InactiveColor
			}
			if it.Disabled {
				fg = st.Color(styles.ColorTextMuted)
			} else if selected || seg.Hovered() {
				fg = st.Color(styles.ColorTextPrimary)
			}
			if !selected && !it.Disabled {
				if seg.Pressed() && opts.PressedBackground != (ui.Color{}) {
					seg.Background(opts.PressedBackground)
					fg = st.Color(styles.ColorTextPrimary)
				} else if seg.Hovered() && opts.HoverBackground != (ui.Color{}) {
					seg.Background(opts.HoverBackground)
				}
			}
			seg.Children(func() {
				if selected {
					thumb := ui.Box(c).
						Key("active-thumb").
						Absolute().Left(0).Top(0).Right(0).Bottom(0).
						Radius(itemR).
						PassThrough()
					st.ApplySurface(thumb, styles.RoleThumb, styles.SurfaceState{Hovered: seg.Hovered()})
					if opts.ThumbBorderColor != (ui.Color{}) {
						thumb.Border(1, opts.ThumbBorderColor)
					}
					motion.ApplyMatchedThumb(thumb, groupKey, opts.ReduceMotion)
				}
				ui.Row(c).Gap(6).AlignItems(ui.Center).ZIndex(1).Children(func() {
					if it.Icon != 0 {
						ui.Icon(c, icons.SVG(it.Icon)).Size(float32(icons.SizeSM), float32(icons.SizeSM)).TextColor(fg)
					}
					ui.Text(c, it.Label).FontSize(fontSize).FontWeight(weight).TextColor(fg).SingleLine()
					if it.Badge != "" {
						badgeBG := st.Color(styles.ColorKeycap)
						badgeFG := st.Color(styles.ColorTextSecondary)
						if selected {
							badgeBG = st.Color(styles.ColorPrimaryFill)
							badgeFG = st.Color(styles.ColorTextOnPrimary)
						}
						badgeEl := ui.Box(c).Padding(1, 6).Radius(st.Radius(styles.RadiusRolePill)).Background(badgeBG)
						motion.ApplySurfaceTransition(badgeEl, opts.ReduceMotion)
						badgeEl.Children(func() {
							badgeTxt := ui.Text(c, it.Badge).FontSize(st.FontSize(styles.TextRoleCaption)).FontWeight(600).TextColor(badgeFG).SingleLine()
							motion.ApplyNumericTransition(badgeTxt, opts.ReduceMotion)
						})
					}
				})
			})
			if seg.Clicked() && !it.Disabled && opts.OnSelect != nil {
				opts.OnSelect(i)
			}
		}
	})
	return track
}

func segmentItemMetrics(st styles.ThemeStyle, opts SegmentedOpts) (itemH, itemPadX, fontSize float32, weight int) {
	itemH, itemPadX = 28, 12
	if opts.ItemHeight > 0 {
		itemH = opts.ItemHeight
	}
	if opts.ItemPadX > 0 {
		itemPadX = opts.ItemPadX
	}
	fontSize = st.FontSize(styles.TextRoleLabel)
	if opts.FontSize > 0 {
		fontSize = opts.FontSize
	}
	weight = 600
	if opts.FontWeight > 0 {
		weight = opts.FontWeight
	}
	return itemH, itemPadX, fontSize, weight
}
