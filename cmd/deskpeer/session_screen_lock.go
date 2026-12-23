package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/ui/desktop/motion"
)

const (
	remoteSecureDesktopWarningMessage = "Remote PC is on the Windows lock screen or UAC prompt, and its DeskPeer background service is not running. Restart DeskPeer on the remote PC to restore lock screen and UAC control."
	remoteSASServiceWarningMessage    = "Ctrl+Alt+Del was not sent because the DeskPeer background service is not running on the remote Windows PC. Restart DeskPeer on the remote PC to restore it."
)

func isSecureDesktopControlError(code protocol.ErrorCode, message string) bool {
	if code == protocol.ErrorCodeInputSecureDesktop {
		return true
	}
	if code != protocol.ErrorCodeInputPrivilege {
		return false
	}
	lower := strings.ToLower(message)
	return strings.Contains(lower, "lock screen") ||
		strings.Contains(lower, "deskpeer system service") ||
		strings.Contains(lower, "background service")
}

func (cs *controllerSession) isRemoteScreenLocked() bool {
	if cs == nil {
		return false
	}
	return cs.remoteScreenLocked.Load()
}

func (cs *controllerSession) isRemoteSecureDesktopBlocked() bool {
	if cs == nil {
		return false
	}
	return cs.remoteSecureDesktopBlocked.Load()
}

func (cs *controllerSession) markRemoteSecureDesktopBlocked() {
	if cs == nil {
		return
	}
	cs.remoteSecureDesktopBlocked.Store(true)
}

func (cs *controllerSession) shouldShowRemoteScreenLockBanner() bool {
	return cs != nil && cs.isRemoteScreenLocked() && !cs.isRemoteSecureDesktopBlocked()
}

func (cs *controllerSession) hasOpenSessionPopover() bool {
	if cs == nil {
		return false
	}
	return cs.displayPopoverOpen || cs.audioPopoverOpen || cs.actionsPopoverOpen || cs.codecPrompt.open ||
		(cs.app != nil && cs.app.pfUI.openAtomic.Load())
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
	wasBlocked := false
	clearedWarn := false
	if locked {
		if prev != locked {
			cs.stageFocusPending.Store(true)
		}
	} else {
		wasBlocked = cs.remoteSecureDesktopBlocked.Swap(false)
		if code, _ := cs.activeRemoteWarning(); code == protocol.ErrorCodeInputSecureDesktop {
			cs.clearRemoteWarning()
			clearedWarn = true
		}
	}
	if prev == locked && !wasBlocked && !clearedWarn {
		return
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
	if cs == nil || cs.ended.Load() || stageOverlayVisible || cs.isNonDesktopMode() || cs.isFileManagerOpen() || !cs.shouldShowRemoteScreenLockBanner() {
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
