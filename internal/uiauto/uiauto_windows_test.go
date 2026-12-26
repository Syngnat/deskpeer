//go:build windows

package uiauto

import (
	"errors"
	"testing"
)

func TestWindowsSession0AndLocalSystemFailClosed(t *testing.T) {
	// Session 0 must always fail closed immediately without touching user32 window enumeration.
	if err := checkWindowsSessionInteractive(0, false, false, "Default", nil); !errors.Is(err, ErrInteractiveDesktopUnavailable) {
		t.Fatalf("Session 0 non-system must fail closed, got %v", err)
	}
	if err := checkWindowsSessionInteractive(0, true, false, "Default", nil); !errors.Is(err, ErrInteractiveDesktopUnavailable) {
		t.Fatalf("Session 0 LocalSystem must fail closed, got %v", err)
	}
	// LocalSystem in Session 1 on Winlogon / locked desktop must fail closed.
	if err := checkWindowsSessionInteractive(1, true, true, "Default", nil); !errors.Is(err, ErrInteractiveDesktopUnavailable) {
		t.Fatalf("Locked LocalSystem must fail closed, got %v", err)
	}
	if err := checkWindowsSessionInteractive(1, true, false, "Winlogon", nil); !errors.Is(err, ErrInteractiveDesktopUnavailable) {
		t.Fatalf("Winlogon LocalSystem must fail closed, got %v", err)
	}
	if err := checkWindowsSessionInteractive(1, true, false, "Default", errors.New("access denied")); !errors.Is(err, ErrInteractiveDesktopUnavailable) {
		t.Fatalf("Desktop query error under LocalSystem must fail closed, got %v", err)
	}
	// Interactive user desktop in Session 1 is permitted.
	if err := checkWindowsSessionInteractive(1, false, false, "Default", nil); err != nil {
		t.Fatalf("Session 1 user desktop unexpectedly rejected: %v", err)
	}
	if err := checkWindowsSessionInteractive(1, true, false, "Default", nil); err != nil {
		t.Fatalf("Session 1 unlocked Default desktop unexpectedly rejected: %v", err)
	}
}
