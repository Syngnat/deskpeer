package main

import (
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/ui/desktop/kit"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

const (
	chromeOccTooltip uint8 = 1 << iota
	chromeOccPressHold
	chromeOccPopover
	chromeOccModal
)

const (
	chromeExitHoldMargin = 20 * time.Millisecond
	chromeTooltipGapHold = 120 * time.Millisecond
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

func (cs *controllerSession) currentChromeOverlayMask() uint8 {
	if cs == nil {
		return 0
	}
	var mask uint8
	if cs.chromeTooltipVisible {
		mask |= chromeOccTooltip
	}
	if cs.chromePressOcclusionHold {
		mask |= chromeOccPressHold
	}
	if cs.displayPopoverOpen || cs.audioPopoverOpen || cs.actionsPopoverOpen {
		mask |= chromeOccPopover
	}
	if cs.codecPrompt.open || (cs.app != nil && (cs.app.pfUI.openAtomic.Load() || cs.app.sessionClosePromptOpen)) {
		mask |= chromeOccModal
	}
	return mask
}

func (cs *controllerSession) beginSessionChromeOcclusionPass() uint8 {
	if cs == nil {
		return 0
	}
	// Union the previous completed frame's overlay mask with the pre-Build live
	// state so overlays closed between frames (e.g. Escape, closePortForwardModal,
	// or PressedOutside before Build) still trigger exit-transition holds.
	b := &cs.presenterBridge
	b.mu.Lock()
	lastMask := b.lastChromeOverlayMask
	b.mu.Unlock()
	prevMask := lastMask | cs.currentChromeOverlayMask()
	cs.chromeTooltipVisible = false
	cs.chromeButtonPressed = false
	return prevMask
}

func (cs *controllerSession) updateChromeExitOcclusionHold(c *ui.Context, prevMask uint8) {
	if cs == nil {
		return
	}
	b := &cs.presenterBridge
	liveWindow := b.forceChromeExitHold || (cs.app != nil && cs.app.sessionWin.Load() != nil)
	if !liveWindow || c == nil || cs.isFileManagerOpen() || cs.isNonDesktopMode() || cs.currentChromeOverlayMask() != 0 {
		b.mu.Lock()
		b.chromeExitHoldUntil = time.Time{}
		b.mu.Unlock()
		b.chromeExitHoldActive.Store(false)
		return
	}
	now := c.Now()
	rm := reduceMotion12T(c)
	var holdDur time.Duration
	switch {
	case prevMask&chromeOccModal != 0:
		if rm {
			holdDur = motion.DurationReducedFade + chromeExitHoldMargin
		} else {
			holdDur = motion.DurationPopOut + chromeExitHoldMargin
		}
	case prevMask&chromeOccPopover != 0:
		if rm {
			holdDur = motion.DurationReducedFade + chromeExitHoldMargin
		} else {
			holdDur = motion.ToolbarPopoverExit + chromeExitHoldMargin
		}
	case prevMask&(chromeOccTooltip|chromeOccPressHold) != 0:
		holdDur = chromeTooltipGapHold
	}
	// Only hold fallback across overlay exit animations / button-gap hops when
	// Direct Display was actually hidden (b.visible == false). If a brief hover
	// or click cleared while a deferred hide was still pending (b.visible == true),
	// never arm a hold that would force an unnecessary hide.
	var remaining time.Duration
	b.mu.Lock()
	wasHidden := b.presenter != nil && !b.visible
	if !wasHidden {
		b.chromeExitHoldUntil = time.Time{}
	} else {
		if holdDur > 0 {
			until := now.Add(holdDur)
			if until.After(b.chromeExitHoldUntil) {
				b.chromeExitHoldUntil = until
			}
		}
		if !b.chromeExitHoldUntil.IsZero() && now.Before(b.chromeExitHoldUntil) {
			remaining = b.chromeExitHoldUntil.Sub(now)
		} else {
			b.chromeExitHoldUntil = time.Time{}
		}
	}
	b.mu.Unlock()
	if remaining > 0 {
		b.chromeExitHoldActive.Store(true)
		c.After(remaining + 5*time.Millisecond)
		return
	}
	b.chromeExitHoldActive.Store(false)
}

func (cs *controllerSession) finishSessionChromeOcclusionPass(c *ui.Context, prevMask uint8) {
	if cs == nil {
		return
	}
	hadChromeOcclusion := prevMask&(chromeOccTooltip|chromeOccPressHold|chromeOccPopover) != 0
	cs.chromePressOcclusionHold = hadChromeOcclusion && cs.chromeButtonPressed
	cs.updateChromeExitOcclusionHold(c, prevMask)
	curMask := cs.currentChromeOverlayMask()
	b := &cs.presenterBridge
	b.mu.Lock()
	b.lastChromeOverlayMask = curMask
	b.mu.Unlock()
	cs.handleOccludedPresenterBeforeHide()
	cs.markUIFramePainted()
}
