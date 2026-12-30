//go:build windows

package input

import (
	"fmt"
	"strings"
	"unsafe"

	"github.com/lxn/win"
	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/winlock"
)

func buildWindowsSystemActionInputs(action string) ([]win.KEYBD_INPUT, error) {
	seq, ok := SystemActionKeySequence("windows", action)
	if !ok {
		return nil, fmt.Errorf("unsupported system action %q", action)
	}
	inputs := make([]win.KEYBD_INPUT, 0, len(seq))
	for _, ev := range seq {
		vk, ok := virtualKey(ev.Key)
		if !ok {
			return nil, fmt.Errorf("unsupported key %q", ev.Key)
		}
		var ki win.KEYBD_INPUT
		ki.Type = win.INPUT_KEYBOARD
		ki.Ki.WVk = vk
		ki.Ki.WScan = scanCodeForVK(vk)
		if isExtendedVK(vk) {
			ki.Ki.DwFlags |= win.KEYEVENTF_EXTENDEDKEY
		}
		if ev.Action == "up" {
			ki.Ki.DwFlags |= win.KEYEVENTF_KEYUP
		}
		inputs = append(inputs, ki)
	}
	return inputs, nil
}

func (w *windowsInjector) PerformSystemAction(action string) error {
	inputs, err := buildWindowsSystemActionInputs(action)
	if err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(action), ActionRevealPasswordPrompt) {
		capture.WakeDisplay()
		switched, refreshedViaSAS := prepareTextInputTileForManualUnlock()
		if switched {
			w.forceDesktopCheck.Store(true)
		}
		if switched && refreshedViaSAS {
			return nil
		}
		if shouldSendSASForRevealPasswordPrompt(currentProcessIsLocalSystem(), winlock.IsCADRequired(), isSessionLockedForEnter()) {
			w.forceDesktopCheck.Store(true)
			if err := trySendSAS(); err == nil {
				return nil
			}
		}
	}
	// Inject the entire chord (e.g. LWIN down, TAB down, TAB up, LWIN up) in one
	// atomic SendInput batch on the active input desktop so concurrent mouse/key
	// events cannot interleave and VK_LWIN can never stick down on UIPI errors.
	return w.runOnInputDesktop(func() error {
		if err := sendInputBatch(unsafe.Pointer(&inputs[0]), len(inputs), unsafe.Sizeof(inputs[0])); err != nil {
			return err
		}
		return checkNonMouseUIPI()
	})
}
