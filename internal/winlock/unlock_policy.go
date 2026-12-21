package winlock

const (
	wtsSessionStateLock   int32  = 0
	wtsSessionStateUnlock int32  = 1
	wtsConnectStateActive uint32 = 0
	wtsConnectStateDisc   uint32 = 4
)

// requiresCADForUnlock reports whether Windows enforces "Press Ctrl+Alt+Del to
// unlock" based on HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System\DisableCAD.
// Windows treats an explicit 0 value as CAD required; 1 (or absent on home/pro
// consumer defaults) means Space/swipe dismisses the lock curtain without SAS.
func requiresCADForUnlock(disableCADValue uint32, exists bool) bool {
	return exists && disableCADValue == 0
}

// shouldSendSASOnUnlockAttempt decides whether the unlock flow should invoke
// Session 0 SendSAS(FALSE) before typing credentials. Always true when
// DisableCAD==0, and also enabled on retry attempts in case a corporate policy
// or lock-screen state ignored VK_SPACE on attempt 0.
func shouldSendSASOnUnlockAttempt(cadRequired bool, attempt int) bool {
	return cadRequired || attempt > 0
}

// shouldSendSASForUnlock extends shouldSendSASOnUnlockAttempt to also trigger
// Session 0 SendSAS(FALSE) when LogonUI is already on the Winlogon desktop and
// we switched credential providers (e.g. away from Windows Hello Face to PIN or
// Password) so LogonUI reloads the newly selected tile.
func shouldSendSASForUnlock(cadRequired bool, attempt int, switchedProviderOnWinlogon bool) bool {
	return shouldSendSASOnUnlockAttempt(cadRequired, attempt) || switchedProviderOnWinlogon
}

// asciiDirectVK maps ASCII digits and Latin letters directly to canonical
// Windows virtual key codes while accounting for Caps Lock state, avoiding
// LocalSystem thread keyboard layout / IME quirks from VkKeyScanW.
func asciiDirectVK(r rune, capsLockOn bool) (vk uint16, shift bool, ok bool) {
	switch {
	case r >= '0' && r <= '9':
		return uint16(r), false, true
	case r >= 'a' && r <= 'z':
		return uint16('A' + (r - 'a')), capsLockOn, true
	case r >= 'A' && r <= 'Z':
		return uint16(r), !capsLockOn, true
	default:
		return 0, false, false
	}
}

// wtsSessionFlagsLocked interprets WTSINFOEX_LEVEL1_W SessionState and
// SessionFlags across Windows versions. On Windows 8 / 10 / 11 (version >= 6.2),
// SessionFlags==0 is WTS_SESSIONSTATE_LOCK and 1 is WTS_SESSIONSTATE_UNLOCK;
// Windows 7 / Server 2008 R2 (6.1) famously inverted those two flags.
func wtsSessionFlagsLocked(majorVersion, minorVersion uint32, sessionState uint32, sessionFlags int32) (locked bool, known bool) {
	if sessionState == wtsConnectStateDisc {
		return true, true
	}
	win8OrNewer := majorVersion > 6 || (majorVersion == 6 && minorVersion >= 2)
	if !win8OrNewer {
		if sessionFlags == wtsSessionStateLock {
			return false, true
		}
		if sessionFlags == wtsSessionStateUnlock {
			return true, true
		}
		return false, false
	}
	if sessionFlags == wtsSessionStateLock {
		return true, true
	}
	if sessionFlags == wtsSessionStateUnlock {
		return false, true
	}
	return false, false
}
