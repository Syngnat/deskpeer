//go:build windows

package screenlock

import (
	"fmt"
	"time"

	"golang.org/x/sys/windows"
	"syngnat.top/deskpeer/internal/winlock"
)

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	procLockWorkStation = user32.NewProc("LockWorkStation")
)

func lockScreen() error {
	if winlock.IsSessionLocked() {
		return nil
	}
	if winlock.IsRunningAsSystem() {
		return lockActiveConsoleSessionAsUser()
	}
	return callLockWorkStation()
}

func lockCurrentUser() error {
	if winlock.IsSessionLocked() {
		return nil
	}
	return callLockWorkStation()
}

func callLockWorkStation() error {
	ok, _, err := procLockWorkStation.Call()
	if ok == 0 {
		return fmt.Errorf("LockWorkStation: %w", err)
	}
	return nil
}

func waitUntilSessionLocked(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if winlock.IsSessionLocked() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func lockActiveConsoleSessionAsUser() error {
	return lockActiveConsoleSessionWith(
		winlock.LockSessionViaService,
		windows.WTSGetActiveConsoleSessionId,
		winlock.DisconnectConsoleSession,
		waitUntilSessionLocked,
	)
}

func lockActiveConsoleSessionWith(
	lockViaService func() (bool, error),
	activeConsoleSession func() uint32,
	disconnectConsole func(uint32) error,
	waitLocked func(time.Duration) bool,
) error {
	// Prefer delegating console lock to Session 0 DeskPeerService, which runs
	// with the real SCM service token and falls back cleanly from native
	// LockWorkStation -> WTSDisconnectSession.
	var firstErr error
	if handled, svcErr := lockViaService(); handled {
		if svcErr == nil {
			return nil
		}
		firstErr = svcErr
	}

	sessionID := activeConsoleSession()
	if sessionID == 0 || sessionID == 0xFFFFFFFF {
		return nil
	}

	// Fallback: WTSDisconnectSession disconnects the console session directly
	// to the Winlogon lock screen without closing apps or spawning external
	// helper binaries.
	if discErr := disconnectConsole(sessionID); discErr == nil {
		if waitLocked(1500 * time.Millisecond) {
			return nil
		}
		if firstErr != nil {
			return fmt.Errorf("%v; WTSDisconnectSession succeeded but console session %d remained unlocked", firstErr, sessionID)
		}
		return fmt.Errorf("WTSDisconnectSession succeeded but console session %d remained unlocked", sessionID)
	} else if firstErr != nil {
		return fmt.Errorf("%v; WTSDisconnectSession failed: %w", firstErr, discErr)
	} else {
		return discErr
	}
}
