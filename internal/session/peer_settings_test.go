package session

import (
	"testing"
	"time"
)

func TestRelayAcceptanceMinWait(t *testing.T) {
	t.Setenv("DESKPEER_RELAY_ACCEPTANCE_MS", "")
	if got := relayAcceptanceMinWait(); got != time.Second {
		t.Fatalf("default relay wait = %s, want 1s", got)
	}

	t.Setenv("DESKPEER_RELAY_ACCEPTANCE_MS", "750")
	if got := relayAcceptanceMinWait(); got != 750*time.Millisecond {
		t.Fatalf("configured relay wait = %s, want 750ms", got)
	}

	t.Setenv("DESKPEER_RELAY_ACCEPTANCE_MS", "invalid")
	if got := relayAcceptanceMinWait(); got != time.Second {
		t.Fatalf("invalid relay wait = %s, want 1s", got)
	}
}

func TestRelayAcceptanceMinWaitForOptionsSkipsDelayOnForceRelay(t *testing.T) {
	t.Setenv("DESKPEER_RELAY_ACCEPTANCE_MS", "")
	if got := relayAcceptanceMinWaitForOptions(true); got != 0 {
		t.Fatalf("ForceRelay wait = %s, want 0 (no P2P candidates to wait for)", got)
	}
	if got := relayAcceptanceMinWaitForOptions(false); got != time.Second {
		t.Fatalf("auto transport relay wait = %s, want 1s", got)
	}
}
