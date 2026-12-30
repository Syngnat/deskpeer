//go:build windows

package input

import (
	"time"
	"unsafe"

	"github.com/lxn/win"
)

var (
	procGetKeyState       = user32Input.NewProc("GetKeyState")
	procVkKeyScanW        = user32Input.NewProc("VkKeyScanW")
	procVkKeyScanExW      = user32Input.NewProc("VkKeyScanExW")
	procGetKeyboardLayout = user32Input.NewProc("GetKeyboardLayout")
	procMapVirtualKeyExW  = user32Input.NewProc("MapVirtualKeyExW")
)

func isWindowsCapsLockActive() bool {
	state, _, _ := procGetKeyState.Call(uintptr(win.VK_CAPITAL))
	return (state & 1) != 0
}

func isWindowsKeyPressed(vk uint16) bool {
	state, _, _ := procGetKeyState.Call(uintptr(vk))
	return (state & 0x8000) != 0
}

func readWindowsModifierState() winModifierState {
	return winModifierState{
		shift:  isWindowsKeyPressed(win.VK_SHIFT),
		lShift: isWindowsKeyPressed(win.VK_LSHIFT),
		rShift: isWindowsKeyPressed(win.VK_RSHIFT),
		ctrl:   isWindowsKeyPressed(win.VK_CONTROL),
		lCtrl:  isWindowsKeyPressed(win.VK_LCONTROL),
		rCtrl:  isWindowsKeyPressed(win.VK_RCONTROL),
		alt:    isWindowsKeyPressed(win.VK_MENU),
		lAlt:   isWindowsKeyPressed(win.VK_LMENU),
		rAlt:   isWindowsKeyPressed(win.VK_RMENU),
	}
}

func foregroundKeyboardLayout() uintptr {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd != 0 {
		tid, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
		if tid != 0 {
			if hkl, _, _ := procGetKeyboardLayout.Call(tid); hkl != 0 {
				return hkl
			}
		}
	}
	hkl, _, _ := procGetKeyboardLayout.Call(0)
	return hkl
}

func vkKeyScanForLayout(r rune, hkl uintptr) (vk uint16, shiftState uint8, ok bool) {
	var raw uintptr
	if hkl != 0 {
		raw, _, _ = procVkKeyScanExW.Call(uintptr(uint16(r)), hkl)
	} else {
		raw, _, _ = procVkKeyScanW.Call(uintptr(uint16(r)))
	}
	mapped := int16(raw)
	if mapped == -1 {
		return 0, 0, false
	}
	return uint16(mapped & 0xFF), uint8((mapped >> 8) & 0xFF), true
}

func scanCodeForVKWithLayout(vk uint16, hkl uintptr) uint16 {
	if hkl != 0 {
		if sc, _, _ := procMapVirtualKeyExW.Call(uintptr(vk), 0, hkl); sc != 0 {
			return uint16(sc)
		}
	}
	return scanCodeForVK(vk)
}

func sendVKWithScanCodeForLayout(vk uint16, up bool, hkl uintptr) error {
	var ki win.KEYBD_INPUT
	ki.Type = win.INPUT_KEYBOARD
	ki.Ki.WVk = vk
	ki.Ki.WScan = scanCodeForVKWithLayout(vk, hkl)
	if isExtendedVK(vk) {
		ki.Ki.DwFlags |= win.KEYEVENTF_EXTENDEDKEY
	}
	if up {
		ki.Ki.DwFlags |= win.KEYEVENTF_KEYUP
	}
	return sendInput(unsafe.Pointer(&ki), unsafe.Sizeof(ki))
}

func sendUnicodeUnitWin(code uint16) error {
	var ki win.KEYBD_INPUT
	ki.Type = win.INPUT_KEYBOARD
	ki.Ki.WScan = code
	ki.Ki.DwFlags = win.KEYEVENTF_UNICODE
	if err := sendInput(unsafe.Pointer(&ki), unsafe.Sizeof(ki)); err != nil {
		return err
	}
	ki.Ki.DwFlags = win.KEYEVENTF_UNICODE | win.KEYEVENTF_KEYUP
	return sendInput(unsafe.Pointer(&ki), unsafe.Sizeof(ki))
}

// injectTextForCurrentDesktop routes text events according to the active
// Windows desktop: normal unlocked desktops continue using KEYEVENTF_UNICODE
// so remote CJK IMEs never intercept mobile English/digits, whereas Winlogon /
// Lock Screen / UAC prompts emit real virtual keys + hardware scan codes so
// Windows 10/11 LogonUI (Windows Hello NgcPin & PasswordBox) accepts mobile
// unlock input reliably.
func (w *windowsInjector) injectTextForCurrentDesktop(text string) error {
	useHardwareKeys := w.lockProbeCache.IsLocked(
		w.desktopIsWinlogon.Load(),
		time.Now(),
		isSessionLockedForEnter,
	)
	if !useHardwareKeys {
		return injectText(text)
	}
	capsLockOn := isWindowsCapsLockActive()
	hkl := foregroundKeyboardLayout()
	steps := planWindowsTextSteps(text, true, capsLockOn, func(r rune) (uint16, uint8, bool) {
		return vkKeyScanForLayout(r, hkl)
	})
	held := readWindowsModifierState()
	settle := winlogonTextSettleDelayForBatch(len(steps))
	err := executeWinTextSteps(
		steps,
		held,
		settle,
		func(vk uint16, up bool) error {
			return sendVKWithScanCodeForLayout(vk, up, hkl)
		},
		sendUnicodeUnitWin,
		time.Sleep,
	)
	if err != nil {
		return err
	}
	return checkNonMouseUIPI()
}
