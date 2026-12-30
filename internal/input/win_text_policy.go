package input

import "time"

const (
	winVKTab      uint16 = 0x09
	winVKReturn   uint16 = 0x0D
	winVKShift    uint16 = 0x10
	winVKControl  uint16 = 0x11
	winVKMenu     uint16 = 0x12
	winVKCapital  uint16 = 0x14
	winVKSpace    uint16 = 0x20
	winVKLShift   uint16 = 0xA0
	winVKRShift   uint16 = 0xA1
	winVKLControl uint16 = 0xA2
	winVKRControl uint16 = 0xA3
	winVKLMenu    uint16 = 0xA4
	winVKRMenu    uint16 = 0xA5

	winlogonTextKeySettleDelay       = 8 * time.Millisecond
	winlogonTextMediumSettleDelay    = 2 * time.Millisecond
	winlogonTextFullSettleMaxSteps   = 48
	winlogonTextMediumSettleMaxSteps = 128
)

type winTextKeyStep struct {
	isUnicode bool
	utf16Unit uint16
	vk        uint16
	shift     bool
	ctrlAlt   bool
}

type winModifierState struct {
	shift  bool
	lShift bool
	rShift bool
	ctrl   bool
	lCtrl  bool
	rCtrl  bool
	alt    bool
	lAlt   bool
	rAlt   bool
}

func (m winModifierState) shiftVKs() []uint16 {
	var out []uint16
	if m.lShift {
		out = append(out, winVKLShift)
	}
	if m.rShift {
		out = append(out, winVKRShift)
	}
	if len(out) == 0 && m.shift {
		out = append(out, winVKShift)
	}
	return out
}

func (m winModifierState) ctrlVKs() []uint16 {
	var out []uint16
	if m.lCtrl {
		out = append(out, winVKLControl)
	}
	if m.rCtrl {
		out = append(out, winVKRControl)
	}
	if len(out) == 0 && m.ctrl {
		out = append(out, winVKControl)
	}
	return out
}

func (m winModifierState) altVKs() []uint16 {
	var out []uint16
	if m.lAlt {
		out = append(out, winVKLMenu)
	}
	if m.rAlt {
		out = append(out, winVKRMenu)
	}
	if len(out) == 0 && m.alt {
		out = append(out, winVKMenu)
	}
	return out
}

// winlogonTextSettleDelayForBatch bounds per-step sleep so short PINs/passwords
// keep the full 8ms anti-coalesce spacing for LogonUI/NgcPin, while large pasted
// payloads (up to MaxTextRunes = 1024) cannot block the serialized inputQueue
// worker for tens of seconds.
func winlogonTextSettleDelayForBatch(stepCount int) time.Duration {
	switch {
	case stepCount <= winlogonTextFullSettleMaxSteps:
		return winlogonTextKeySettleDelay
	case stepCount <= winlogonTextMediumSettleMaxSteps:
		return winlogonTextMediumSettleDelay
	default:
		return 0
	}
}

func utf16Units(r rune) []uint16 {
	if r <= 0xffff {
		return []uint16{uint16(r)}
	}
	r -= 0x10000
	return []uint16{uint16(0xd800 + (r >> 10)), uint16(0xdc00 + (r & 0x3ff))}
}

func isASCIILatinLetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// asciiDirectVKForText maps ASCII digits, Latin letters, and space directly to
// canonical Windows virtual keys while compensating for Caps Lock state. Used
// only when no active keyboard layout (vkScan) is available.
func asciiDirectVKForText(r rune, capsLockOn bool) (vk uint16, shift bool, ok bool) {
	switch {
	case r >= '0' && r <= '9':
		return uint16(r), false, true
	case r >= 'a' && r <= 'z':
		return uint16('A' + (r - 'a')), capsLockOn, true
	case r >= 'A' && r <= 'Z':
		return uint16(r), !capsLockOn, true
	case r == ' ':
		return winVKSpace, false, true
	default:
		return 0, false, false
	}
}

// planWindowsTextSteps converts a remote Event{Type: "text"} payload into
// ordered SendInput steps.
//
// On a normal unlocked desktop (useHardwareKeys == false), text stays on
// KEYEVENTF_UNICODE so typing English/digits from a mobile keyboard is never
// hijacked by a remote Chinese/CJK IME.
//
// On the Windows Winlogon secure desktop / Lock Screen (useHardwareKeys == true),
// LogonUI.exe (Windows Hello NgcPin & XAML PasswordBox) and UAC prompts ignore
// or drop KEYEVENTF_UNICODE (VK_PACKET = 0xE7), so printable ASCII, Enter, and
// Tab are translated into real virtual keys + hardware scan codes (consulting
// the foreground keyboard layout via vkScan first so non-US layouts like French
// AZERTY emit layout-accurate Shift/AltGr states, and non-Latin layouts fall
// back to KEYEVENTF_UNICODE instead of emitting wrong script characters).
func planWindowsTextSteps(
	text string,
	useHardwareKeys bool,
	capsLockOn bool,
	vkScan func(r rune) (vk uint16, shiftState uint8, ok bool),
) []winTextKeyStep {
	if text == "" {
		return nil
	}
	steps := make([]winTextKeyStep, 0, len(text))
	if !useHardwareKeys {
		for _, r := range text {
			for _, u := range utf16Units(r) {
				steps = append(steps, winTextKeyStep{isUnicode: true, utf16Unit: u})
			}
		}
		return steps
	}

	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\r' {
			if i+1 < len(runes) && runes[i+1] == '\n' {
				i++
			}
			steps = append(steps, winTextKeyStep{vk: winVKReturn})
			continue
		}
		if r == '\n' {
			steps = append(steps, winTextKeyStep{vk: winVKReturn})
			continue
		}
		if r == '\t' {
			steps = append(steps, winTextKeyStep{vk: winVKTab})
			continue
		}
		if r == ' ' {
			steps = append(steps, winTextKeyStep{vk: winVKSpace})
			continue
		}
		if r >= 0x21 && r <= 0x7E {
			if vkScan != nil {
				if vk, shiftState, ok := vkScan(r); ok && vk != 0 {
					if isASCIILatinLetter(r) && (shiftState == 0 || shiftState == 1) {
						needShift := (shiftState == 1) != capsLockOn
						steps = append(steps, winTextKeyStep{vk: vk, shift: needShift})
						continue
					}
					switch shiftState {
					case 0:
						steps = append(steps, winTextKeyStep{vk: vk})
						continue
					case 1:
						steps = append(steps, winTextKeyStep{vk: vk, shift: true})
						continue
					case 6:
						steps = append(steps, winTextKeyStep{vk: vk, ctrlAlt: true})
						continue
					case 7:
						steps = append(steps, winTextKeyStep{vk: vk, shift: true, ctrlAlt: true})
						continue
					}
				}
			} else if vk, needShift, ok := asciiDirectVKForText(r, capsLockOn); ok {
				steps = append(steps, winTextKeyStep{vk: vk, shift: needShift})
				continue
			}
		}
		for _, u := range utf16Units(r) {
			steps = append(steps, winTextKeyStep{isUnicode: true, utf16Unit: u})
		}
	}
	return steps
}

// executeWinTextSteps replays planned Winlogon text steps while isolating
// already-held caller/OS modifiers (temporarily releasing conflicting held
// modifiers and avoiding double-press/premature-release of modifiers that are
// already held, restoring original state on completion or error).
func executeWinTextSteps(
	steps []winTextKeyStep,
	held winModifierState,
	settle time.Duration,
	sendVK func(vk uint16, up bool) error,
	sendUnicode func(code uint16) error,
	sleep func(time.Duration),
) error {
	doSleep := func() {
		if settle > 0 && sleep != nil {
			sleep(settle)
		}
	}
	for i, step := range steps {
		if err := executeSingleWinTextStep(step, held, sendVK, sendUnicode, doSleep); err != nil {
			return err
		}
		if i+1 < len(steps) {
			doSleep()
		}
	}
	return nil
}

func executeSingleWinTextStep(
	step winTextKeyStep,
	held winModifierState,
	sendVK func(vk uint16, up bool) error,
	sendUnicode func(code uint16) error,
	doSleep func(),
) error {
	if step.isUnicode {
		return sendUnicode(step.utf16Unit)
	}
	wantShift := step.shift
	wantCtrl := step.ctrlAlt
	wantAlt := step.ctrlAlt

	heldShift := held.shiftVKs()
	heldCtrl := held.ctrlVKs()
	heldAlt := held.altVKs()

	var tempReleased []uint16
	var pressedMods []uint16

	restoreMods := func() {
		for i := len(pressedMods) - 1; i >= 0; i-- {
			_ = sendVK(pressedMods[i], true)
		}
		for i := len(tempReleased) - 1; i >= 0; i-- {
			_ = sendVK(tempReleased[i], false)
		}
	}

	releaseConflict := func(vks []uint16) error {
		for _, vk := range vks {
			if err := sendVK(vk, true); err != nil {
				return err
			}
			tempReleased = append(tempReleased, vk)
		}
		return nil
	}
	pressRequired := func(vk uint16) error {
		if err := sendVK(vk, false); err != nil {
			return err
		}
		pressedMods = append(pressedMods, vk)
		return nil
	}

	if !wantShift && len(heldShift) > 0 {
		if err := releaseConflict(heldShift); err != nil {
			restoreMods()
			return err
		}
	}
	if !wantCtrl && len(heldCtrl) > 0 {
		if err := releaseConflict(heldCtrl); err != nil {
			restoreMods()
			return err
		}
	}
	if !wantAlt && len(heldAlt) > 0 {
		if err := releaseConflict(heldAlt); err != nil {
			restoreMods()
			return err
		}
	}
	if wantCtrl && len(heldCtrl) == 0 {
		if err := pressRequired(winVKControl); err != nil {
			restoreMods()
			return err
		}
	}
	if wantAlt && len(heldAlt) == 0 {
		if err := pressRequired(winVKMenu); err != nil {
			restoreMods()
			return err
		}
	}
	if wantShift && len(heldShift) == 0 {
		if err := pressRequired(winVKShift); err != nil {
			restoreMods()
			return err
		}
	}

	modsChanged := len(tempReleased) > 0 || len(pressedMods) > 0
	if modsChanged {
		doSleep()
	}
	err := sendVK(step.vk, false)
	if err == nil {
		doSleep()
		err = sendVK(step.vk, true)
	}
	if modsChanged {
		doSleep()
		restoreMods()
	}
	return err
}

// shouldSendSASForRevealPasswordPrompt reports whether "Show password box"
// must invoke Session 0 SendSAS(FALSE) to dismiss a Ctrl+Alt+Del lock curtain
// (DisableCAD == 0) when biometric tile switching did not already send SAS.
func shouldSendSASForRevealPasswordPrompt(isLocalSystem, cadRequired, sessionLocked bool) bool {
	return isLocalSystem && cadRequired && sessionLocked
}
