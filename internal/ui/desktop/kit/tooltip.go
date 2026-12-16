package kit

import "github.com/egoist/mygo/ui"

// TooltipWithVisibility shows text above anchor with the same look as
// Element.Tooltip and calls onVisible whenever the tip is shown. Callers use
// onVisible to keep a native video presenter hidden while the MyGo-rendered
// tooltip overlaps the video stage.
func TooltipWithVisibility(c *ui.Context, anchor ui.Element, text string, shadow ui.Color, onVisible func()) ui.Element {
	if text == "" {
		return anchor
	}
	anchor = anchor.Description(text)
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		if onVisible != nil {
			onVisible()
		}
		t := c.Theme()
		if t == nil {
			return
		}
		fill, fg := t.Inverse, t.InverseText
		if fill == ui.Transparent {
			fill = t.Text
		}
		if fg == ui.Transparent {
			fg = t.Background
		}
		tip.MaxWidth(t.Space(80)).
			Padding(t.Space(1.25), t.Space(2)).
			Radius(t.Space(1.25)).
			Background(fill).
			TextColor(fg).
			FontSize(t.FontSize-1).
			Children(func() {
				ui.Text(c, text)
			}).
			AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).
			Margin(0, 0, t.Space(1.5), 0)
		if shadow.A > 0 {
			tip.Shadow(0, 2, 8, 0, shadow)
		}
	})
	return anchor
}
