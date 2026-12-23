package main

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

const (
	winVKLWin     uint32 = 0x5B
	winVKRWin     uint32 = 0x5C
	winVKShift    uint32 = 0x10
	winVKLShift   uint32 = 0xA0
	winVKRShift   uint32 = 0xA1
	winVKControl  uint32 = 0x11
	winVKLControl uint32 = 0xA2
	winVKRControl uint32 = 0xA3
	winVKMenu     uint32 = 0x12
	winVKLMenu    uint32 = 0xA4
	winVKRMenu    uint32 = 0xA5
)

// winKeyHookState tracks Windows low-level Win-key capture while a DeskPeer
// session window is focused, preventing Windows shell hotkeys (Win+C/V/Z/A/S/
// Space/Tab/L and Start Menu) from stealing remote shortcuts.
type winKeyHookState struct {
	mu           sync.Mutex
	heldLWin     bool
	heldRWin     bool
	capturedKeys map[uint32]bool
}

func (s *winKeyHookState) reset() {
	s.mu.Lock()
	s.heldLWin = false
	s.heldRWin = false
	clear(s.capturedKeys)
	s.mu.Unlock()
}

func (s *winKeyHookState) process(vk uint32, scan uint16, extended, down, active bool) (bool, ui.InputEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if vk == winVKLWin || vk == winVKRWin {
		code := ui.CodeSuperLeft
		heldPtr := &s.heldLWin
		if vk == winVKRWin {
			code = ui.CodeSuperRight
			heldPtr = &s.heldRWin
		}
		if down {
			if !active {
				return false, ui.InputEvent{}
			}
			*heldPtr = true
			return true, ui.InputEvent{Kind: ui.InputKeyDown, Code: code, Mods: ui.Super}
		}
		if !*heldPtr {
			return false, ui.InputEvent{}
		}
		*heldPtr = false
		return true, ui.InputEvent{Kind: ui.InputKeyUp, Code: code}
	}

	if isWinModifierVK(vk) {
		return false, ui.InputEvent{}
	}

	code, key := winHookResolveKey(vk, scan, extended)
	if code == ui.CodeUnknown {
		return false, ui.InputEvent{}
	}

	if down {
		if !active || (!s.heldLWin && !s.heldRWin) {
			return false, ui.InputEvent{}
		}
		if s.capturedKeys == nil {
			s.capturedKeys = make(map[uint32]bool)
		}
		s.capturedKeys[uint32(code)] = true
		return true, ui.InputEvent{Kind: ui.InputKeyDown, Key: key, PhysicalKey: key, Code: code, Mods: ui.Super}
	}

	if s.capturedKeys[uint32(code)] {
		delete(s.capturedKeys, uint32(code))
		return true, ui.InputEvent{Kind: ui.InputKeyUp, Key: key, PhysicalKey: key, Code: code}
	}
	return false, ui.InputEvent{}
}

func isWinModifierVK(vk uint32) bool {
	switch vk {
	case winVKShift, winVKLShift, winVKRShift,
		winVKControl, winVKLControl, winVKRControl,
		winVKMenu, winVKLMenu, winVKRMenu:
		return true
	default:
		return false
	}
}

func winHookResolveKey(vk uint32, scan uint16, extended bool) (ui.KeyCode, ui.Key) {
	if code := winHookXTToKeyCode(uint8(scan), extended); code != ui.CodeUnknown {
		return code, winHookVKToKey(vk)
	}
	key := winHookVKToKey(vk)
	if key != ui.KeyUnknown {
		return keyNameCode(key), key
	}
	return ui.CodeUnknown, ui.KeyUnknown
}

func winHookVKToKey(vk uint32) ui.Key {
	switch {
	case vk >= 'A' && vk <= 'Z':
		return ui.KeyA + ui.Key(vk-'A')
	case vk >= '0' && vk <= '9':
		return ui.Key0 + ui.Key(vk-'0')
	case vk >= 0x70 && vk <= 0x7B:
		return ui.KeyF1 + ui.Key(vk-0x70)
	}
	switch vk {
	case 0x08:
		return ui.KeyBackspace
	case 0x09:
		return ui.KeyTab
	case 0x0D:
		return ui.KeyEnter
	case 0x1B:
		return ui.KeyEscape
	case 0x20:
		return ui.KeySpace
	case 0x21:
		return ui.KeyPageUp
	case 0x22:
		return ui.KeyPageDown
	case 0x23:
		return ui.KeyEnd
	case 0x24:
		return ui.KeyHome
	case 0x25:
		return ui.KeyLeft
	case 0x26:
		return ui.KeyUp
	case 0x27:
		return ui.KeyRight
	case 0x28:
		return ui.KeyDown
	case 0x2D:
		return ui.KeyInsert
	case 0x2E:
		return ui.KeyDelete
	case 0xBA:
		return ui.KeySemicolon
	case 0xBB:
		return ui.KeyEqual
	case 0xBC:
		return ui.KeyComma
	case 0xBD:
		return ui.KeyMinus
	case 0xBE:
		return ui.KeyPeriod
	case 0xBF:
		return ui.KeySlash
	case 0xC0:
		return ui.KeyBackquote
	case 0xDB:
		return ui.KeyBracketLeft
	case 0xDC:
		return ui.KeyBackslash
	case 0xDD:
		return ui.KeyBracketRight
	case 0xDE:
		return ui.KeyQuote
	default:
		return ui.KeyUnknown
	}
}

func winHookXTToKeyCode(scan uint8, extended bool) ui.KeyCode {
	if extended {
		switch scan {
		case 0x1C:
			return ui.CodeNumpadEnter
		case 0x35:
			return ui.CodeNumpadDivide
		case 0x37:
			return ui.CodePrintScreen
		case 0x45:
			return ui.CodeNumLock
		case 0x47:
			return ui.CodeHome
		case 0x48:
			return ui.CodeArrowUp
		case 0x49:
			return ui.CodePageUp
		case 0x4B:
			return ui.CodeArrowLeft
		case 0x4D:
			return ui.CodeArrowRight
		case 0x4F:
			return ui.CodeEnd
		case 0x50:
			return ui.CodeArrowDown
		case 0x51:
			return ui.CodePageDown
		case 0x52:
			return ui.CodeInsert
		case 0x53:
			return ui.CodeDelete
		case 0x5B:
			return ui.CodeSuperLeft
		case 0x5C:
			return ui.CodeSuperRight
		case 0x5D:
			return ui.CodeContextMenu
		default:
			return ui.CodeUnknown
		}
	}
	if int(scan) < len(winHookXTBaseCodes) {
		return winHookXTBaseCodes[scan]
	}
	return ui.CodeUnknown
}

var winHookXTBaseCodes = [...]ui.KeyCode{
	0x01: ui.CodeEscape,
	0x02: ui.CodeDigit1, 0x03: ui.CodeDigit2, 0x04: ui.CodeDigit3, 0x05: ui.CodeDigit4, 0x06: ui.CodeDigit5,
	0x07: ui.CodeDigit6, 0x08: ui.CodeDigit7, 0x09: ui.CodeDigit8, 0x0A: ui.CodeDigit9, 0x0B: ui.CodeDigit0,
	0x0C: ui.CodeMinus, 0x0D: ui.CodeEqual, 0x0E: ui.CodeBackspace, 0x0F: ui.CodeTab,
	0x10: ui.CodeKeyQ, 0x11: ui.CodeKeyW, 0x12: ui.CodeKeyE, 0x13: ui.CodeKeyR, 0x14: ui.CodeKeyT,
	0x15: ui.CodeKeyY, 0x16: ui.CodeKeyU, 0x17: ui.CodeKeyI, 0x18: ui.CodeKeyO, 0x19: ui.CodeKeyP,
	0x1A: ui.CodeBracketLeft, 0x1B: ui.CodeBracketRight, 0x1C: ui.CodeEnter,
	0x1E: ui.CodeKeyA, 0x1F: ui.CodeKeyS, 0x20: ui.CodeKeyD, 0x21: ui.CodeKeyF, 0x22: ui.CodeKeyG,
	0x23: ui.CodeKeyH, 0x24: ui.CodeKeyJ, 0x25: ui.CodeKeyK, 0x26: ui.CodeKeyL,
	0x27: ui.CodeSemicolon, 0x28: ui.CodeQuote, 0x29: ui.CodeBackquote,
	0x2B: ui.CodeBackslash,
	0x2C: ui.CodeKeyZ, 0x2D: ui.CodeKeyX, 0x2E: ui.CodeKeyC, 0x2F: ui.CodeKeyV, 0x30: ui.CodeKeyB,
	0x31: ui.CodeKeyN, 0x32: ui.CodeKeyM, 0x33: ui.CodeComma, 0x34: ui.CodePeriod, 0x35: ui.CodeSlash,
	0x39: ui.CodeSpace, 0x3A: ui.CodeCapsLock,
	0x3B: ui.CodeF1, 0x3C: ui.CodeF2, 0x3D: ui.CodeF3, 0x3E: ui.CodeF4, 0x3F: ui.CodeF5,
	0x40: ui.CodeF6, 0x41: ui.CodeF7, 0x42: ui.CodeF8, 0x43: ui.CodeF9, 0x44: ui.CodeF10,
	0x57: ui.CodeF11, 0x58: ui.CodeF12,
}

func (cs *controllerSession) canCaptureWinKey() bool {
	if cs == nil || cs.closed.Load() || cs.isNonDesktopMode() || cs.isHeadlessMode() || cs.isFileManagerOpen() || !cs.sessionWinFocused.Load() {
		return false
	}
	if cs.app != nil && cs.app.sessionClosePromptOpen {
		return false
	}
	if cs.displayPopoverOpen || cs.audioPopoverOpen || cs.actionsPopoverOpen || cs.codecPrompt.open ||
		(cs.app != nil && cs.app.pfUI.openAtomic.Load()) {
		return false
	}
	if !cs.inputChannelOpen() || !cs.permissionSnapshot().Keyboard {
		return false
	}
	return true
}

func (cs *controllerSession) onSessionWindowFocus() {
	if cs == nil {
		return
	}
	cs.sessionWinFocused.Store(true)
	cs.wakeClipboardSync()
	cs.nudgeVideoOnFocus()
}

func (cs *controllerSession) onSessionWindowBlur() {
	if cs == nil {
		return
	}
	cs.sessionWinFocused.Store(false)
	if cs.winKeyHook != nil {
		cs.winKeyHook.resetState()
	}
	cs.releaseAll()
}
