//go:build windows

package screenlock

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestLockActiveConsoleSessionReturnsErrorWhenStillUnlockedAfterDisconnect(t *testing.T) {
	// 1. Disconnect returns nil, but session never enters locked state -> must return error.
	err := lockActiveConsoleSessionWith(
		func() (bool, error) { return false, nil },
		func() uint32 { return 1 },
		func(uint32) error { return nil },
		func(time.Duration) bool { return false },
	)
	if err == nil || !strings.Contains(err.Error(), "remained unlocked") {
		t.Fatalf("expected error when console session remains unlocked, got: %v", err)
	}

	// 2. Service error + disconnect nil + still unlocked -> must preserve prior service error.
	err = lockActiveConsoleSessionWith(
		func() (bool, error) { return true, errors.New("service pipe denied") },
		func() uint32 { return 2 },
		func(uint32) error { return nil },
		func(time.Duration) bool { return false },
	)
	if err == nil || !strings.Contains(err.Error(), "service pipe denied") || !strings.Contains(err.Error(), "remained unlocked") {
		t.Fatalf("expected combined service + unlocked error, got: %v", err)
	}

	// 3. Disconnect returns nil and session becomes locked -> returns nil.
	err = lockActiveConsoleSessionWith(
		func() (bool, error) { return false, nil },
		func() uint32 { return 1 },
		func(uint32) error { return nil },
		func(time.Duration) bool { return true },
	)
	if err != nil {
		t.Fatalf("expected nil when console session locks after disconnect, got: %v", err)
	}
}
