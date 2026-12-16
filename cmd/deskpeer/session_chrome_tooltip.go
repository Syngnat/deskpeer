package main

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/kit"
)

func (a *app) sessionChromeTooltip(c *ui.Context, p palette, cs *controllerSession, anchor ui.Element, text string) ui.Element {
	if cs == nil && a != nil {
		cs = a.session
	}
	if cs == nil || text == "" {
		return anchor.Tooltip(text)
	}
	return kit.TooltipWithVisibility(c, anchor, text, p.CardShadow, func() {
		cs.chromeTooltipVisible = true
	})
}
