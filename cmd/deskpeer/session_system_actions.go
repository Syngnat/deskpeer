package main

import (
	"strings"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func remoteSystemActionHint(targetPlatform, action string) string {
	normPlatform := strings.ToLower(strings.TrimSpace(targetPlatform))
	switch strings.ToLower(strings.TrimSpace(action)) {
	case protocol.SystemActionShowAllWindows:
		switch normPlatform {
		case "darwin", "macos":
			return "⌃↑"
		case "linux":
			return "Super"
		default:
			return "Win+Tab"
		}
	case protocol.SystemActionShowDesktop:
		switch normPlatform {
		case "darwin", "macos":
			return "F11"
		case "linux":
			return "Super+D"
		default:
			return "Win+D"
		}
	case protocol.SystemActionRevealPasswordPrompt:
		return "Enter"
	default:
		return ""
	}
}

func (cs *controllerSession) setRemoteSystemActions(actions []string) {
	if cs == nil {
		return
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if len(actions) == 0 {
		cs.remoteSystemActions = nil
		return
	}
	next := make(map[string]bool, len(actions))
	for _, action := range actions {
		norm := strings.ToLower(strings.TrimSpace(action))
		if norm != "" {
			next[norm] = true
		}
	}
	cs.remoteSystemActions = next
}

func (cs *controllerSession) supportsRemoteSystemAction(action string) bool {
	if cs == nil {
		return false
	}
	norm := strings.ToLower(strings.TrimSpace(action))
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.remoteSystemActions[norm]
}

func (cs *controllerSession) triggerRemoteSystemAction(action string) bool {
	if cs == nil || !protocol.IsValidSystemAction(action) {
		return false
	}
	if !cs.inputAllowed("key") {
		return false
	}
	if cs.supportsRemoteSystemAction(action) {
		cs.mu.Lock()
		control := cs.channels.Control
		cs.mu.Unlock()
		if control != nil && control.ReadyState() == webrtc.DataChannelStateOpen {
			if err := session.SendControl(control, protocol.ControlMessage{
				Type:   protocol.ControlSystemAction,
				Action: action,
			}); err == nil {
				return true
			}
		}
	}
	seq, ok := input.SystemActionKeySequence(cs.targetPlatform, action)
	if !ok {
		return false
	}
	for _, ev := range seq {
		cs.sendInput(ev)
	}
	return true
}

func (cs *controllerSession) sendShowAllWindows() {
	if cs.triggerRemoteSystemAction(protocol.SystemActionShowAllWindows) {
		cs.showSessionToast(tr("Opened all windows"), badgeAccent)
	}
}

func (cs *controllerSession) sendShowDesktop() {
	if cs.triggerRemoteSystemAction(protocol.SystemActionShowDesktop) {
		cs.showSessionToast(tr("Toggled Show Desktop"), badgeAccent)
	}
}

// syncInitialLockOnDisconnectControl sends ControlLockOnDisconnect on initial
// Control DataChannel open ONLY when enabled (true). Leaving it unset when
// false preserves the remote host's own host-policy.json AutoLockOnDisconnect
// security setting unless the controller explicitly toggles it OFF.
func (cs *controllerSession) syncInitialLockOnDisconnectControl() {
	if cs == nil || cs.isNonDesktopMode() || !cs.permissionSnapshot().Keyboard {
		return
	}
	if !cs.lockOnDisconnect.Load() {
		return
	}
	cs.syncLockOnDisconnectControl()
}

func (cs *controllerSession) syncLockOnDisconnectControl() {
	if cs == nil || cs.isNonDesktopMode() || !cs.permissionSnapshot().Keyboard {
		return
	}
	on := cs.lockOnDisconnect.Load()
	msg := protocol.ControlMessage{
		Type:    protocol.ControlLockOnDisconnect,
		Enabled: &on,
	}
	if cs.controlSendFn != nil {
		_ = cs.controlSendFn(msg)
		return
	}
	cs.mu.Lock()
	control := cs.channels.Control
	cs.mu.Unlock()
	if control != nil && control.ReadyState() == webrtc.DataChannelStateOpen {
		_ = session.SendControl(control, msg)
	}
}

func (a *app) autoLockScope() string {
	if a == nil {
		return autoLockScopeGlobal
	}
	return normalizeAutoLockScope(a.localPrefs.AutoLockScope)
}

func (a *app) effectiveGlobalAutoLockOnDisconnect() bool {
	if a == nil {
		return false
	}
	return a.autoLockScope() == autoLockScopeGlobal && a.accountPrefs.AutoLockOnDisconnect
}

func (a *app) syncActiveSessionsLockOnDisconnect(on bool) {
	if a == nil {
		return
	}
	for _, s := range a.activeSessionList() {
		if s == nil || s.isNonDesktopMode() || s.ended.Load() {
			continue
		}
		if !s.permissionSnapshot().Keyboard {
			s.lockOnDisconnect.Store(false)
			s.markUIStateDirty()
			continue
		}
		if s.lockOnDisconnect.Swap(on) != on {
			s.syncLockOnDisconnectControl()
		}
		s.markUIStateDirty()
	}
	a.invalidateSessionWindow()
}

func (a *app) setGlobalAutoLockOnDisconnect(on, quietServerToast bool) {
	if a == nil {
		return
	}
	next := a.currentEditedAccountPrefs()
	next.AutoLockOnDisconnect = on
	next.AutoLockKnown = true
	a.saveAccountPreferencesToServerQuiet(next, quietServerToast)
}

func (a *app) setAutoLockScope(scope string, fromSession *controllerSession) {
	if a == nil {
		return
	}
	norm := normalizeAutoLockScope(scope)
	if a.autoLockScope() == norm {
		return
	}
	a.localPrefs.AutoLockScope = norm
	_ = saveLocalPrefs(a.localPrefs)

	if norm == autoLockScopeGlobal {
		canPromoteFromSession := fromSession != nil &&
			!fromSession.isNonDesktopMode() &&
			fromSession.permissionSnapshot().Keyboard &&
			fromSession.lockOnDisconnect.Load()
		if canPromoteFromSession && !a.accountPrefs.AutoLockOnDisconnect {
			a.setGlobalAutoLockOnDisconnect(true, true)
		} else {
			effective := a.effectiveGlobalAutoLockOnDisconnect()
			a.syncHostAutoLockPolicy(effective)
			a.syncActiveSessionsLockOnDisconnect(effective)
			if fromSession != nil && !fromSession.isNonDesktopMode() && !fromSession.ended.Load() && fromSession.permissionSnapshot().Keyboard {
				if fromSession.lockOnDisconnect.Swap(effective) != effective {
					fromSession.syncLockOnDisconnectControl()
				}
				fromSession.markUIStateDirty()
			}
		}
		if fromSession != nil {
			if a.effectiveGlobalAutoLockOnDisconnect() {
				fromSession.showSessionToast(tr("Switched to global auto-lock (ON)"), badgeAccent)
			} else {
				fromSession.showSessionToast(tr("Switched to global auto-lock (OFF)"), badgeNeutral)
			}
		} else {
			a.showToast(tr("Auto-lock switched to global mode"), badgeAccent)
		}
	} else {
		a.syncHostAutoLockPolicy(false)
		for _, s := range a.activeSessionList() {
			if s != nil {
				s.markUIStateDirty()
			}
		}
		if fromSession != nil {
			fromSession.markUIStateDirty()
			fromSession.showSessionToast(tr("Switched auto-lock to per-session mode"), badgeNeutral)
		} else {
			a.showToast(tr("Auto-lock switched to per-session mode"), badgeNeutral)
		}
	}
	a.invalidateSessionWindow()
	if a.win != nil {
		a.win.Invalidate()
	}
	if fromSession != nil {
		fromSession.updateSessionUI(func() {})
	}
}

func (cs *controllerSession) setLockOnDisconnect(on bool) {
	if cs == nil || cs.isNonDesktopMode() || !cs.permissionSnapshot().Keyboard {
		return
	}
	if cs.app != nil && cs.app.autoLockScope() == autoLockScopeGlobal {
		cs.app.setGlobalAutoLockOnDisconnect(on, true)
		if cs.lockOnDisconnect.Swap(on) != on {
			cs.syncLockOnDisconnectControl()
		}
		if on {
			cs.showSessionToast(tr("Auto-lock on disconnect enabled globally"), badgeAccent)
		} else {
			cs.showSessionToast(tr("Auto-lock on disconnect disabled globally"), badgeNeutral)
		}
	} else {
		cs.lockOnDisconnect.Store(on)
		cs.syncLockOnDisconnectControl()
		if on {
			cs.showSessionToast(tr("Will lock remote screen on disconnect"), badgeAccent)
		} else {
			cs.showSessionToast(tr("Auto-lock on disconnect turned off"), badgeNeutral)
		}
	}
	cs.markUIStateDirty()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleLockOnDisconnect() {
	if cs == nil {
		return
	}
	cs.setLockOnDisconnect(!cs.lockOnDisconnect.Load())
}
