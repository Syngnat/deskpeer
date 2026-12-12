package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// Card renders a themed surface container. CardBase is a raised card, CardHero
// is the elevated focal card, and CardInset is a recessed groove.
func Card(c *ui.Context, st styles.ThemeStyle, variant CardVariant, opts CardOpts, fn func()) ui.Element {
	role := styles.RoleCard
	radius := opts.Radius
	switch variant {
	case CardHero:
		role = styles.RoleHero
		if radius <= 0 {
			radius = st.Radius(styles.RadiusRoleXL)
		}
	case CardInset:
		role = styles.RoleGroove
		if radius <= 0 {
			radius = st.Radius(styles.RadiusRoleMD)
		}
	case CardDanger:
		role = styles.RoleDanger
		if radius <= 0 {
			radius = st.Radius(styles.RadiusRoleSM)
		}
	default:
		if radius <= 0 {
			radius = st.Radius(styles.RadiusRoleLG)
		}
	}

	var el ui.Element
	if opts.Row {
		row := ui.Row(c).
			WidthPercent(100).
			Padding(opts.PadV, opts.PadH).
			Gap(opts.Gap).
			Radius(radius)
		if opts.AlignStart {
			row.AlignItems(ui.Start)
		} else {
			row.AlignItems(ui.Center)
		}
		el = row
	} else {
		el = ui.Column(c).
			WidthPercent(100).
			Padding(opts.PadV, opts.PadH).
			Gap(opts.Gap).
			Radius(radius)
	}
	return st.ApplySurface(el, role, styles.SurfaceState{}).Children(fn)
}
