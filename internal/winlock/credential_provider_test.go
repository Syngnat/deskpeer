package winlock

import (
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

func TestIsBiometricProviderGUIDAndNormalization(t *testing.T) {
	if got := NormalizeProviderGUID("  {8af662bf-65a0-4d0a-a540-a338a999d36f} "); got != ProviderGUIDFace {
		t.Fatalf("NormalizeProviderGUID = %q, want %q", got, ProviderGUIDFace)
	}
	if !IsBiometricProviderGUID(ProviderGUIDFace) || !IsBiometricProviderGUID("{bec09223-b018-416d-a0ac-523971b639f5}") {
		t.Fatal("Face and Fingerprint GUIDs must be recognized as biometric")
	}
	if IsBiometricProviderGUID(ProviderGUIDPIN) || IsBiometricProviderGUID(ProviderGUIDPassword) || IsBiometricProviderGUID("") {
		t.Fatal("PIN, Password, and empty GUID must not be treated as biometric")
	}
	if !IsTextInputProviderGUID(ProviderGUIDPIN) || !IsTextInputProviderGUID(ProviderGUIDPassword) {
		t.Fatal("PIN and Password GUIDs must be recognized as text input")
	}
	if IsTextInputProviderGUID(ProviderGUIDFace) || IsTextInputProviderGUID(ProviderGUIDFingerprint) {
		t.Fatal("Biometric GUIDs must not be treated as text input")
	}
}

func TestPlanUnlockProviderSequence(t *testing.T) {
	cases := []struct {
		name           string
		current        string
		secret         string
		hasPINProvider bool
		want           []string
	}{
		{
			name:           "face_with_numeric_pin",
			current:        ProviderGUIDFace,
			secret:         "123456",
			hasPINProvider: true,
			want:           []string{ProviderGUIDPIN, ProviderGUIDPassword},
		},
		{
			name:           "face_with_password",
			current:        ProviderGUIDFace,
			secret:         "MyPass!9",
			hasPINProvider: true,
			want:           []string{ProviderGUIDPassword, ProviderGUIDPIN},
		},
		{
			name:           "face_without_pin_provider",
			current:        ProviderGUIDFace,
			secret:         "MyPass!9",
			hasPINProvider: false,
			want:           []string{ProviderGUIDPassword},
		},
		{
			name:           "numeric_secret_without_pin_provider",
			current:        ProviderGUIDFace,
			secret:         "1234",
			hasPINProvider: false,
			want:           []string{ProviderGUIDPassword},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := PlanUnlockProviderSequence(tc.current, tc.secret, tc.hasPINProvider)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("PlanUnlockProviderSequence = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestChooseRevealTextProviderGUID(t *testing.T) {
	if target, need := ChooseRevealTextProviderGUID(ProviderGUIDFace, true); !need || target != ProviderGUIDPIN {
		t.Fatalf("Face + hasPIN = (%q, %v), want (%q, true)", target, need, ProviderGUIDPIN)
	}
	if target, need := ChooseRevealTextProviderGUID(ProviderGUIDFingerprint, false); !need || target != ProviderGUIDPassword {
		t.Fatalf("Fingerprint + !hasPIN = (%q, %v), want (%q, true)", target, need, ProviderGUIDPassword)
	}
	if target, need := ChooseRevealTextProviderGUID(ProviderGUIDPIN, true); need || target != "" {
		t.Fatalf("PIN = (%q, %v), want (\"\", false)", target, need)
	}
	if target, need := ChooseRevealTextProviderGUID(ProviderGUIDPassword, true); need || target != "" {
		t.Fatalf("Password = (%q, %v), want (\"\", false)", target, need)
	}
}

func TestManualRevealCoordinatorSerializesAndRetriesSAS(t *testing.T) {
	t.Run("concurrent_calls_only_set_and_watch_once", func(t *testing.T) {
		var coord manualRevealCoordinator
		var setCalls, watchCalls atomic.Int32
		var switchedCount atomic.Int32

		query := func() unlockProviderState {
			return unlockProviderState{
				UserSID:              "S-1-5-21-1000",
				CurrentProvider:      ProviderGUIDFace,
				LastLoggedOnProvider: ProviderGUIDFace,
				HasPINProvider:       true,
			}
		}
		setFn := func(sid, guid string) error {
			setCalls.Add(1)
			if sid != "S-1-5-21-1000" || guid != ProviderGUIDPIN {
				return errors.New("unexpected args")
			}
			return nil
		}
		desk := func() (string, error) { return "Winlogon", nil }
		sas := func() (bool, error) { return true, nil }
		startWatch := func() { watchCalls.Add(1) }

		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sw, _ := coord.prepare(query, setFn, desk, sas, startWatch)
				if sw {
					switchedCount.Add(1)
				}
			}()
		}
		wg.Wait()

		if setCalls.Load() != 1 || watchCalls.Load() != 1 || switchedCount.Load() != 1 {
			t.Fatalf("got set=%d watch=%d switched=%d, want 1/1/1", setCalls.Load(), watchCalls.Load(), switchedCount.Load())
		}
	})

	t.Run("set_failure_leaves_pending_nil_and_next_call_starts_watcher", func(t *testing.T) {
		var coord manualRevealCoordinator
		fail := true
		watchCalls := 0
		query := func() unlockProviderState {
			return unlockProviderState{
				UserSID:         "S-1-5-21-1000",
				CurrentProvider: ProviderGUIDFace,
				HasPINProvider:  true,
			}
		}
		setFn := func(_, _ string) error {
			if fail {
				return errors.New("registry denied")
			}
			return nil
		}

		sw, ref := coord.prepare(query, setFn, func() (string, error) { return "Winlogon", nil }, func() (bool, error) { return true, nil }, func() { watchCalls++ })
		if sw || ref || watchCalls != 0 || coord.takePending() != nil {
			t.Fatalf("failed set leaked state: sw=%v ref=%v watch=%d", sw, ref, watchCalls)
		}

		fail = false
		sw, ref = coord.prepare(query, setFn, func() (string, error) { return "Winlogon", nil }, func() (bool, error) { return true, nil }, func() { watchCalls++ })
		if !sw || !ref || watchCalls != 1 {
			t.Fatalf("retry after failed set got sw=%v ref=%v watch=%d, want true/true/1", sw, ref, watchCalls)
		}
		p := coord.takePending()
		if p == nil || p.originalUserTile != ProviderGUIDFace {
			t.Fatalf("unexpected pending state: %+v", p)
		}
	})

	t.Run("winlogon_sas_failure_allows_retry_then_stops_intercepting", func(t *testing.T) {
		var coord manualRevealCoordinator
		sasCalls := 0
		watchCalls := 0
		query := func() unlockProviderState {
			return unlockProviderState{
				UserSID:         "S-1-5-21-1000",
				CurrentProvider: ProviderGUIDFace,
				HasPINProvider:  true,
			}
		}
		setFn := func(_, _ string) error { return nil }
		desk := func() (string, error) { return "Winlogon", nil }
		sas := func() (bool, error) {
			sasCalls++
			if sasCalls == 1 {
				return true, errors.New("pipe timeout")
			}
			return true, nil
		}

		sw, ref := coord.prepare(query, setFn, desk, sas, func() { watchCalls++ })
		if !sw || ref || watchCalls != 1 || sasCalls != 1 {
			t.Fatalf("first attempt got sw=%v ref=%v watch=%d sas=%d", sw, ref, watchCalls, sasCalls)
		}

		// Second attempt retries SAS without rewriting registry or starting another watcher.
		sw, ref = coord.prepare(query, func(_, _ string) error {
			t.Fatal("setFn must not be called during SAS retry")
			return nil
		}, desk, sas, func() {
			t.Fatal("watcher must not be started twice")
		})
		if !sw || !ref || sasCalls != 2 {
			t.Fatalf("retry attempt got sw=%v ref=%v sas=%d", sw, ref, sasCalls)
		}

		// Third attempt passes straight through so Enter submits PIN.
		sw, ref = coord.prepare(query, setFn, desk, sas, func() {})
		if sw || ref || sasCalls != 2 {
			t.Fatalf("post-refresh call must pass through: sw=%v ref=%v sas=%d", sw, ref, sasCalls)
		}
	})

	t.Run("lockapp_switch_passes_subsequent_enter_through", func(t *testing.T) {
		var coord manualRevealCoordinator
		query := func() unlockProviderState {
			return unlockProviderState{
				UserSID:         "S-1-5-21-1000",
				CurrentProvider: ProviderGUIDFace,
				HasPINProvider:  true,
			}
		}
		sw, ref := coord.prepare(
			query,
			func(_, _ string) error { return nil },
			func() (string, error) { return "Default", nil },
			func() (bool, error) {
				t.Fatal("SAS must not be called on LockApp Default desktop")
				return false, nil
			},
			func() {},
		)
		if !sw || ref {
			t.Fatalf("LockApp switch got sw=%v ref=%v, want true/false", sw, ref)
		}
		// Next Enter (even after transitioning to Winlogon) must pass through to submit PIN.
		sw, ref = coord.prepare(
			query,
			func(_, _ string) error {
				t.Fatal("setFn must not be called again")
				return nil
			},
			func() (string, error) { return "Winlogon", nil },
			func() (bool, error) {
				t.Fatal("SAS must not be called after LockApp switch")
				return false, nil
			},
			func() {},
		)
		if sw || ref {
			t.Fatalf("subsequent Enter after LockApp switch must pass through: sw=%v ref=%v", sw, ref)
		}
	})
}
