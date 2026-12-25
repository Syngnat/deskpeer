package main

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/kit"
)

func (a *app) sessionChromeTooltip(c *ui.Context, p palette, cs *controllerSession, anchor ui.Element, text string) ui.Element {
	if cs == nil && a != nil {
		cs = a.session
	}
	if cs != nil && anchor.Pressed() {
		cs.chromeButtonPressed = true
	}
	if cs == nil || text == "" {
		return anchor.Tooltip(text)
	}
	return kit.TooltipWithVisibility(c, anchor, text, p.CardShadow, func() {
		cs.chromeTooltipVisible = true
	})
}

func (cs *controllerSession) beginSessionChromeOcclusionPass() bool {
	if cs == nil {
		return false
	}
	hadChromeOcclusion := cs.chromeTooltipVisible ||
		cs.chromePressOcclusionHold ||
		cs.displayPopoverOpen ||
		cs.audioPopoverOpen ||
		cs.actionsPopoverOpen
	cs.chromeTooltipVisible = false
	cs.chromeButtonPressed = false
	return hadChromeOcclusion
}

func (cs *controllerSession) finishSessionChromeOcclusionPass(hadChromeOcclusion bool) {
	if cs == nil {
		return
	}
	cs.chromePressOcclusionHold = hadChromeOcclusion && cs.chromeButtonPressed
	cs.handleOccludedPresenterBeforeHide()
	cs.markUIFramePainted()
}
