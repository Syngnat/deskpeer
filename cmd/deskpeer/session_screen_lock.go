package main

import (
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

func (cs *controllerSession) isRemoteScreenLocked() bool {
	if cs == nil {
		return false
	}
	return cs.remoteScreenLocked.Load()
}

func (cs *controllerSession) hasOpenSessionPopover() bool {
	if cs == nil {
		return false
	}
	return cs.displayPopoverOpen || cs.audioPopoverOpen || cs.actionsPopoverOpen || cs.codecPrompt.open
}

func (cs *controllerSession) requestStageFocus() {
	if cs == nil {
		return
	}
	cs.stageFocusPending.Store(true)
	cs.markUIStateDirty()
	if cs.app != nil {
		if win := cs.app.sessionWin.Load(); win != nil {
			win.Invalidate()
		}
	}
}

func (cs *controllerSession) consumeStageFocusPending(interactive bool) bool {
	if cs == nil {
		return false
	}
	if !interactive {
		cs.stageWasInteractive.Store(false)
		return false
	}
	justBecameInteractive := !cs.stageWasInteractive.Swap(true)
	explicit := cs.stageFocusPending.Swap(false)
	if !justBecameInteractive && !explicit {
		return false
	}
	return !cs.hasOpenSessionPopover()
}

func (cs *controllerSession) handleControlScreenLockState(message protocol.ControlMessage) {
	if cs == nil || message.Locked == nil {
		return
	}
	locked := *message.Locked
	prev := cs.remoteScreenLocked.Swap(locked)
	if prev == locked {
		return
	}
	if locked {
		cs.stageFocusPending.Store(true)
	}
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) sendRevealPasswordPrompt() {
	if cs == nil {
		return
	}
	if cs.triggerRemoteSystemAction(protocol.SystemActionRevealPasswordPrompt) {
		cs.closeAllSessionPopovers()
		cs.requestStageFocus()
		cs.showSessionToast(tr("Sent Enter to reveal password box"), badgeAccent)
	}
}

func (cs *controllerSession) render12TRemoteScreenLockBanner(c *ui.Context, p palette, stageOverlayVisible bool) {
	if cs == nil || cs.ended.Load() || stageOverlayVisible || cs.isNonDesktopMode() || cs.isFileManagerOpen() || !cs.isRemoteScreenLocked() {
		return
	}
	canKey := cs.inputAllowed("key")
	wrap := ui.Column(c).WidthPercent(100).Shrink(0)
	motion.ApplyCollapseTransition(wrap, "12t-remote-lock-banner", reduceMotion12T(c)).Children(func() {
		ui.Row(c).WidthPercent(100).Shrink(0).Padding(7, 12).Gap(8).AlignItems(ui.Center).Background(p.AccentSoft).Children(func() {
			ui.Icon(c, lockSVG).Size(15, 15).TextColor(p.Accent)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tr("Remote screen is locked. Press Enter or click to show the password box.")).
					FontSize(12).LineHeight(1.35).TextColor(p.Text)
			})
			sessionToolButton(c, p, tr("Show password box"), true, !canKey, false, cs.sendRevealPasswordPrompt).Height(26)
		})
		ui.Box(c).Height(1).WidthPercent(100).Shrink(0).Background(p.AccentBorder)
	})
}
