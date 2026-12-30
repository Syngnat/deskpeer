package input

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func usLayoutVKScan(r rune) (uint16, uint8, bool) {
	switch {
	case r >= '0' && r <= '9':
		return uint16(r), 0, true
	case r >= 'a' && r <= 'z':
		return uint16('A' + (r - 'a')), 0, true
	case r >= 'A' && r <= 'Z':
		return uint16(r), 1, true
	case r == '!':
		return '1', 1, true // Shift+1
	case r == '-':
		return 0xBD, 0, true // OEM_MINUS
	case r == '@':
		return 'Q', 6, true // AltGr+Q (European layout)
	default:
		return 0, 0, false
	}
}

func TestPlanWindowsTextStepsUnlockedKeepsUnicode(t *testing.T) {
	steps := planWindowsTextSteps("Ab12!你好", false, false, func(r rune) (uint16, uint8, bool) {
		t.Fatalf("unlocked desktop must not invoke vkScan for %q", r)
		return 0, 0, false
	})
	if len(steps) != 7 {
		t.Fatalf("len(steps) = %d, want 7", len(steps))
	}
	for i, s := range steps {
		if !s.isUnicode || s.vk != 0 {
			t.Fatalf("step[%d] = %+v, want pure KEYEVENTF_UNICODE on unlocked desktop", i, s)
		}
	}
}

func TestPlanWindowsTextStepsWinlogonUsesVirtualKeysForASCIIAndPIN(t *testing.T) {
	t.Run("numeric_pin_and_enter", func(t *testing.T) {
		got := planWindowsTextSteps("123456\r\n", true, true, usLayoutVKScan)
		want := []winTextKeyStep{
			{vk: '1'}, {vk: '2'}, {vk: '3'}, {vk: '4'}, {vk: '5'}, {vk: '6'},
			{vk: winVKReturn},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("mixed_case_punctuation_and_capslock_off", func(t *testing.T) {
		got := planWindowsTextSteps("Ab!-@ \t你", true, false, usLayoutVKScan)
		want := []winTextKeyStep{
			{vk: 'A', shift: true},
			{vk: 'B', shift: false},
			{vk: '1', shift: true},
			{vk: 0xBD, shift: false},
			{vk: 'Q', ctrlAlt: true},
			{vk: winVKSpace},
			{vk: winVKTab},
			{isUnicode: true, utf16Unit: uint16('你')},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("mixed_case_compensates_for_capslock_on", func(t *testing.T) {
		got := planWindowsTextSteps("Ab9", true, true, usLayoutVKScan)
		want := []winTextKeyStep{
			{vk: 'A', shift: false},
			{vk: 'B', shift: true},
			{vk: '9', shift: false},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("french_azerty_digits_require_shift_from_vkScan", func(t *testing.T) {
		azertyScan := func(r rune) (uint16, uint8, bool) {
			if r >= '0' && r <= '9' {
				return uint16(r), 1, true // AZERTY top-row digits require Shift
			}
			return 0, 0, false
		}
		got := planWindowsTextSteps("12", true, false, azertyScan)
		want := []winTextKeyStep{
			{vk: '1', shift: true},
			{vk: '2', shift: true},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("AZERTY digits got %+v, want %+v", got, want)
		}
	})

	t.Run("non_latin_layout_falls_back_to_unicode_instead_of_wrong_script_vk", func(t *testing.T) {
		cyrillicScan := func(r rune) (uint16, uint8, bool) {
			if r >= '0' && r <= '9' {
				return uint16(r), 0, true
			}
			// Cyrillic layout returns -1 for Latin letters.
			return 0, 0, false
		}
		got := planWindowsTextSteps("a1", true, false, cyrillicScan)
		want := []winTextKeyStep{
			{isUnicode: true, utf16Unit: uint16('a')},
			{vk: '1', shift: false},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Cyrillic layout got %+v, want %+v", got, want)
		}
	})

	t.Run("nil_vkScan_falls_back_to_canonical_ascii_direct_vk", func(t *testing.T) {
		got := planWindowsTextSteps("Ab1 ", true, false, nil)
		want := []winTextKeyStep{
			{vk: 'A', shift: true},
			{vk: 'B', shift: false},
			{vk: '1', shift: false},
			{vk: winVKSpace},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("nil vkScan got %+v, want %+v", got, want)
		}
	})

	t.Run("unmapped_ascii_punctuation_falls_back_to_unicode", func(t *testing.T) {
		got := planWindowsTextSteps("~", true, false, usLayoutVKScan)
		want := []winTextKeyStep{{isUnicode: true, utf16Unit: uint16('~')}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}

func TestWinlogonTextSettleDelayCapsLongPastes(t *testing.T) {
	if got := winlogonTextSettleDelayForBatch(6); got != 8*time.Millisecond {
		t.Fatalf("PIN batch settle = %v, want 8ms", got)
	}
	if got := winlogonTextSettleDelayForBatch(winlogonTextFullSettleMaxSteps); got != 8*time.Millisecond {
		t.Fatalf("max full-settle batch = %v, want 8ms", got)
	}
	if got := winlogonTextSettleDelayForBatch(80); got != 2*time.Millisecond {
		t.Fatalf("medium batch settle = %v, want 2ms", got)
	}
	if got := winlogonTextSettleDelayForBatch(MaxTextRunes); got != 0 {
		t.Fatalf("1024-rune batch settle = %v, want 0 (must not stall serialized inputQueue)", got)
	}
}

func TestExecuteWinTextStepsIsolatesHeldModifiersAndRollsBackOnError(t *testing.T) {
	type vkCall struct {
		vk uint16
		up bool
	}

	t.Run("reuses_already_held_shift_without_releasing_caller_shift", func(t *testing.T) {
		var calls []vkCall
		err := executeWinTextSteps(
			[]winTextKeyStep{{vk: 'A', shift: true}},
			winModifierState{lShift: true},
			0,
			func(vk uint16, up bool) error {
				calls = append(calls, vkCall{vk: vk, up: up})
				return nil
			},
			func(uint16) error { return nil },
			nil,
		)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := []vkCall{{vk: 'A', up: false}, {vk: 'A', up: true}}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %+v, want %+v", calls, want)
		}
	})

	t.Run("temporarily_releases_conflicting_held_shift_and_ctrl_then_restores", func(t *testing.T) {
		var calls []vkCall
		err := executeWinTextSteps(
			[]winTextKeyStep{{vk: '1', shift: false}},
			winModifierState{lShift: true, lCtrl: true},
			0,
			func(vk uint16, up bool) error {
				calls = append(calls, vkCall{vk: vk, up: up})
				return nil
			},
			func(uint16) error { return nil },
			nil,
		)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := []vkCall{
			{vk: winVKLShift, up: true},
			{vk: winVKLControl, up: true},
			{vk: '1', up: false},
			{vk: '1', up: true},
			{vk: winVKLControl, up: false},
			{vk: winVKLShift, up: false},
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %+v, want %+v", calls, want)
		}
	})

	t.Run("restores_and_releases_modifiers_when_key_send_fails", func(t *testing.T) {
		var calls []vkCall
		sendErr := errors.New("uipi blocked")
		err := executeWinTextSteps(
			[]winTextKeyStep{{vk: 'A', shift: true}},
			winModifierState{lCtrl: true},
			0,
			func(vk uint16, up bool) error {
				calls = append(calls, vkCall{vk: vk, up: up})
				if vk == 'A' && !up {
					return sendErr
				}
				return nil
			},
			func(uint16) error { return nil },
			nil,
		)
		if !errors.Is(err, sendErr) {
			t.Fatalf("err = %v, want %v", err, sendErr)
		}
		want := []vkCall{
			{vk: winVKLControl, up: true},
			{vk: winVKShift, up: false},
			{vk: 'A', up: false},
			{vk: winVKShift, up: true},
			{vk: winVKLControl, up: false},
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %+v, want %+v", calls, want)
		}
	})
}

func TestLockScreenProbeCacheIsLockedAndRevealCADPolicy(t *testing.T) {
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	var cache lockScreenProbeCache
	probes := 0
	probe := func() bool { probes++; return false }

	if !cache.IsLocked(true, now, probe) {
		t.Fatal("Winlogon desktop must report locked=true even without hint")
	}
	if probes != 0 {
		t.Fatalf("Winlogon fast path must not invoke probe, got %d", probes)
	}
	cache.SetHint(true)
	if !cache.IsLocked(false, now, probe) {
		t.Fatal("true lock hint must report locked=true")
	}
	cache.SetHint(false)
	if cache.IsLocked(false, now, probe) {
		t.Fatal("false lock hint on Default desktop must report locked=false")
	}

	if !shouldSendSASForRevealPasswordPrompt(true, true, true) {
		t.Fatal("expected LocalSystem + DisableCAD=0 + locked to send SAS on reveal_password_prompt")
	}
	if shouldSendSASForRevealPasswordPrompt(false, true, true) {
		t.Fatal("non-LocalSystem must not attempt Session 0 SAS")
	}
	if shouldSendSASForRevealPasswordPrompt(true, false, true) {
		t.Fatal("DisableCAD!=0 should keep standard Enter reveal")
	}
	if shouldSendSASForRevealPasswordPrompt(true, true, false) {
		t.Fatal("unlocked desktop must not send SAS")
	}
}
