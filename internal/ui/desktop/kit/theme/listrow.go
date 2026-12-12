package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// ListRow renders an interactive row. Selection uses the theme's thumb surface;
// hover and focus are resolved by the theme surface adapter.
func ListRow(c *ui.Context, st styles.ThemeStyle, label string, selected bool, opts ListRowOpts, onClick func(), fn func()) ui.Element {
	key := opts.Key
	if key == "" {
		key = label
	}
	padV, padH, gap := opts.PadV, opts.PadH, opts.Gap
	if padV <= 0 {
		padV = 12
	}
	if padH <= 0 {
		padH = 14
	}
	if gap <= 0 {
		gap = 12
	}
	radius := opts.Radius
	if radius <= 0 {
		radius = st.Radius(styles.RadiusRoleMD)
	}
	row := ui.ButtonBase(c).
		Key(key).
		Label(label).
		WidthPercent(100).
		Padding(padV, padH).
		Gap(gap).
		Radius(radius).
		AlignItems(ui.Center).
		Disabled(opts.Disabled)
	motion.ApplySurfaceTransition(row, opts.ReduceMotion)
	st.ApplySurface(row, styles.RoleListRow, styles.SurfaceState{
		Hovered:  row.Hovered(),
		Focused:  row.Focused(),
		Selected: selected,
		Disabled: opts.Disabled,
	}).Children(fn)
	if row.Clicked() && !opts.Disabled && onClick != nil {
		onClick()
	}
	return row
}
