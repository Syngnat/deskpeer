package session

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

func sessionTooltip(c *ui.Context, tok styles.Tokens, act uibridge.SessionActions, anchor ui.Element, text string) ui.Element {
	if anchor.Pressed() && act.MarkChromeButtonPressed != nil {
		act.MarkChromeButtonPressed()
	}
	shadow := ui.Transparent
	if n := len(tok.ShadowCardElevation); n > 0 {
		shadow = tok.ShadowCardElevation[n-1].Color
	}
	return kit.TooltipWithVisibility(c, anchor, text, shadow, act.MarkTooltipVisible)
}
