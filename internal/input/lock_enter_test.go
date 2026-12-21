package input

import (
	"testing"
	"time"
)

func TestIsEnterKeyEventAndUnmodifiedDown(t *testing.T) {
	cases := []struct {
		name      string
		event     Event
		heldCodes map[uint32]bool
		heldKeys  map[string]bool
		wantEnter bool
		wantUnmod bool
	}{
		{
			name:      "hid return down",
			event:     Event{Type: "key", Action: "down", Code: 0x28},
			wantEnter: true,
			wantUnmod: true,
		},
		{
			name:      "hid numpad enter down with kind",
			event:     Event{Kind: "key", Action: "down", Code: 0x58},
			wantEnter: true,
			wantUnmod: true,
		},
		{
			name:      "key name enter down",
			event:     Event{Type: "key", Action: "down", Key: " enter "},
			wantEnter: true,
			wantUnmod: true,
		},
		{
			name:      "key name return down",
			event:     Event{Type: "key", Action: "down", Key: "Return"},
			wantEnter: true,
			wantUnmod: true,
		},
		{
			name:      "enter keyup",
			event:     Event{Type: "key", Action: "up", Code: 0x28},
			wantEnter: true,
			wantUnmod: false,
		},
		{
			name:      "non enter key",
			event:     Event{Type: "key", Action: "down", Key: "space", Code: 0x2C},
			wantEnter: false,
			wantUnmod: false,
		},
		{
			name:      "non key event",
			event:     Event{Type: "mouse", Action: "down", Key: "enter"},
			wantEnter: false,
			wantUnmod: false,
		},
		{
			name:      "ctrl key held",
			event:     Event{Type: "key", Action: "down", Key: "enter"},
			heldKeys:  map[string]bool{"ctrl": true},
			wantEnter: true,
			wantUnmod: false,
		},
		{
			name:      "alt key held",
			event:     Event{Type: "key", Action: "down", Key: "enter"},
			heldKeys:  map[string]bool{"alt": true},
			wantEnter: true,
			wantUnmod: false,
		},
		{
			name:      "shift key held",
			event:     Event{Type: "key", Action: "down", Key: "enter"},
			heldKeys:  map[string]bool{"shift": true},
			wantEnter: true,
			wantUnmod: false,
		},
		{
			name:      "win key held",
			event:     Event{Type: "key", Action: "down", Key: "enter"},
			heldKeys:  map[string]bool{"win": true},
			wantEnter: true,
			wantUnmod: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isEnterKeyEvent(tc.event); got != tc.wantEnter {
				t.Fatalf("isEnterKeyEvent() = %v, want %v", got, tc.wantEnter)
			}
			if got := isUnmodifiedEnterKeyDown(tc.event, tc.heldCodes, tc.heldKeys); got != tc.wantUnmod {
				t.Fatalf("isUnmodifiedEnterKeyDown() = %v, want %v", got, tc.wantUnmod)
			}
		})
	}

	for code := uint32(0xE0); code <= 0xE7; code++ {
		ev := Event{Type: "key", Action: "down", Code: 0x28}
		if isUnmodifiedEnterKeyDown(ev, map[uint32]bool{code: true}, nil) {
			t.Fatalf("expected HID modifier 0x%X to block unmodified enter", code)
		}
	}
}

func TestResolveLockScreenEnterAction(t *testing.T) {
	t.Run("winlogon biometric tile suppresses down and matching up then allows next enter", func(t *testing.T) {
		var suppressUp bool
		calls := 0
		prepare := func() (bool, bool) {
			calls++
			return true, true
		}

		suppress, recheck := resolveLockScreenEnterAction(
			Event{Type: "key", Action: "down", Code: 0x28},
			true,
			&suppressUp,
			prepare,
		)
		if !suppress || !recheck || !suppressUp || calls != 1 {
			t.Fatalf("down got suppress=%v recheck=%v suppressUp=%v calls=%d", suppress, recheck, suppressUp, calls)
		}

		suppress, recheck = resolveLockScreenEnterAction(
			Event{Type: "key", Action: "up", Code: 0x28},
			false,
			&suppressUp,
			prepare,
		)
		if !suppress || recheck || suppressUp || calls != 1 {
			t.Fatalf("up got suppress=%v recheck=%v suppressUp=%v calls=%d", suppress, recheck, suppressUp, calls)
		}

		suppress, recheck = resolveLockScreenEnterAction(
			Event{Type: "key", Action: "down", Code: 0x28},
			true,
			&suppressUp,
			func() (bool, bool) { return false, false },
		)
		if suppress || recheck || suppressUp {
			t.Fatalf("next down got suppress=%v recheck=%v suppressUp=%v", suppress, recheck, suppressUp)
		}
	})

	t.Run("lockapp biometric tile passes enter through and forces desktop recheck", func(t *testing.T) {
		var suppressUp bool
		suppress, recheck := resolveLockScreenEnterAction(
			Event{Type: "key", Action: "down", Key: "Enter"},
			true,
			&suppressUp,
			func() (bool, bool) { return true, false },
		)
		if suppress || !recheck || suppressUp {
			t.Fatalf("down got suppress=%v recheck=%v suppressUp=%v", suppress, recheck, suppressUp)
		}

		suppress, recheck = resolveLockScreenEnterAction(
			Event{Type: "key", Action: "up", Key: "Enter"},
			false,
			&suppressUp,
			func() (bool, bool) {
				t.Fatal("prepareFn must not be called on keyup")
				return false, false
			},
		)
		if suppress || recheck {
			t.Fatalf("up got suppress=%v recheck=%v", suppress, recheck)
		}
	})

	t.Run("unlocked or text input tile passes through untouched", func(t *testing.T) {
		var suppressUp bool
		suppress, recheck := resolveLockScreenEnterAction(
			Event{Type: "key", Action: "down", Code: 0x28},
			true,
			&suppressUp,
			func() (bool, bool) { return false, false },
		)
		if suppress || recheck || suppressUp {
			t.Fatalf("got suppress=%v recheck=%v suppressUp=%v", suppress, recheck, suppressUp)
		}
	})

	t.Run("modified enter never calls prepareFn", func(t *testing.T) {
		var suppressUp bool
		suppress, recheck := resolveLockScreenEnterAction(
			Event{Type: "key", Action: "down", Code: 0x28},
			isUnmodifiedEnterKeyDown(
				Event{Type: "key", Action: "down", Code: 0x28},
				map[uint32]bool{0xE0: true},
				nil,
			),
			&suppressUp,
			func() (bool, bool) {
				t.Fatal("prepareFn must not be called for Ctrl+Enter")
				return false, false
			},
		)
		if suppress || recheck {
			t.Fatalf("got suppress=%v recheck=%v", suppress, recheck)
		}

		suppress, recheck = resolveLockScreenEnterAction(
			Event{Type: "key", Action: "down", Key: "enter"},
			isUnmodifiedEnterKeyDown(
				Event{Type: "key", Action: "down", Key: "enter"},
				nil,
				map[string]bool{"shift": true},
			),
			&suppressUp,
			func() (bool, bool) {
				t.Fatal("prepareFn must not be called for Shift+Enter")
				return false, false
			},
		)
		if suppress || recheck {
			t.Fatalf("got suppress=%v recheck=%v", suppress, recheck)
		}
	})
}

func TestLockScreenProbeCache(t *testing.T) {
	base := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

	t.Run("non_system_never_probes", func(t *testing.T) {
		var cache lockScreenProbeCache
		probes := 0
		if cache.ShouldTryManualUnlock(false, true, base, func() bool { probes++; return true }) {
			t.Fatal("non-system process must never trigger manual unlock switch")
		}
		if probes != 0 {
			t.Fatalf("probes = %d, want 0", probes)
		}
	})

	t.Run("hints_avoid_probes_and_winlogon_overrides_false_hint", func(t *testing.T) {
		var cache lockScreenProbeCache
		probes := 0
		probe := func() bool { probes++; return true }

		cache.SetHint(false)
		if cache.ShouldTryManualUnlock(true, false, base, probe) {
			t.Fatal("false hint on Default desktop must return false")
		}
		if !cache.ShouldTryManualUnlock(true, true, base, probe) {
			t.Fatal("Winlogon desktop must override false hint")
		}
		cache.SetHint(true)
		if !cache.ShouldTryManualUnlock(true, false, base, probe) {
			t.Fatal("true hint must return true")
		}
		if probes != 0 {
			t.Fatalf("probes = %d, want 0 when hint is known", probes)
		}
	})

	t.Run("ttl_caches_probe_without_hint", func(t *testing.T) {
		var cache lockScreenProbeCache
		probes := 0
		probeVal := false
		probe := func() bool {
			probes++
			return probeVal
		}

		if cache.ShouldTryManualUnlock(true, false, base, probe) || probes != 1 {
			t.Fatalf("first probe got probes=%d, want 1", probes)
		}
		probeVal = true
		if cache.ShouldTryManualUnlock(true, false, base.Add(200*time.Millisecond), probe) || probes != 1 {
			t.Fatalf("expected cached false within TTL, probes=%d", probes)
		}
		if !cache.ShouldTryManualUnlock(true, false, base.Add(lockScreenProbeTTL), probe) || probes != 2 {
			t.Fatalf("expected re-probe after TTL expiry, probes=%d", probes)
		}
	})
}
