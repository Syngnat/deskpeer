package theme

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/motion"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

// StatusPill renders a compact semantic status badge.
func StatusPill(c *ui.Context, st styles.ThemeStyle, text string, tone styles.Tone, withDot bool) ui.Element {
	tp := st.Tone(tone)
	el := ui.Row(c).
		Height(22).
		Padding(0, 9).
		Gap(5).
		Radius(st.Radius(styles.RadiusRolePill)).
		AlignItems(ui.Center).
		Background(tp.BG).
		Border(1, tp.Border).
		Shrink(0)
	motion.ApplySurfaceTransition(el, false)
	el.Children(func() {
		if withDot {
			ui.Box(c).Width(6).Height(6).Radius(st.Radius(styles.RadiusRolePill)).Background(tp.Dot).Shrink(0)
		}
		txt := ui.Text(c, text).FontSize(st.FontSize(styles.TextRoleCaption)).FontWeight(600).TextColor(tp.FG).SingleLine()
		motion.ApplyNumericTransition(txt, false)
	})
	return el
}
