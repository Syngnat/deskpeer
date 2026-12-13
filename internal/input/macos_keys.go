package input

import "strings"

var hidMacKeycodes = map[uint32]uint16{
	0x04: 0, 0x05: 11, 0x06: 8, 0x07: 2, 0x08: 14, 0x09: 3, 0x0a: 5, 0x0b: 4,
	0x0c: 34, 0x0d: 38, 0x0e: 40, 0x0f: 37, 0x10: 46, 0x11: 45, 0x12: 31, 0x13: 35,
	0x14: 12, 0x15: 15, 0x16: 1, 0x17: 17, 0x18: 32, 0x19: 9, 0x1a: 13, 0x1b: 7,
	0x1c: 16, 0x1d: 6,
	0x1e: 18, 0x1f: 19, 0x20: 20, 0x21: 21, 0x22: 23, 0x23: 22, 0x24: 26, 0x25: 28,
	0x26: 25, 0x27: 29,
	0x28: 36, 0x29: 53, 0x2a: 51, 0x2b: 48, 0x2c: 49, 0x2d: 27, 0x2e: 24,
	0x2f: 33, 0x30: 30, 0x31: 42, 0x33: 41, 0x34: 39, 0x35: 50,
	0x36: 43, 0x37: 47, 0x38: 44, 0x39: 57,
	0x3a: 122, 0x3b: 120, 0x3c: 99, 0x3d: 118, 0x3e: 96, 0x3f: 97,
	0x40: 98, 0x41: 100, 0x42: 101, 0x43: 109, 0x44: 103, 0x45: 111,
	0x49: 114, 0x4a: 115, 0x4b: 116, 0x4c: 117, 0x4d: 119, 0x4e: 121,
	0x4f: 124, 0x50: 123, 0x51: 125, 0x52: 126,
	0x53: 71, 0x54: 75, 0x55: 67, 0x56: 78, 0x57: 69, 0x58: 76,
	0x59: 83, 0x5a: 84, 0x5b: 85, 0x5c: 86, 0x5d: 87, 0x5e: 88,
	0x5f: 89, 0x60: 91, 0x61: 92, 0x62: 82, 0x63: 65, 0x67: 81,
	0xe0: 59, 0xe1: 56, 0xe2: 58, 0xe3: 55, 0xe4: 62, 0xe5: 60, 0xe6: 61, 0xe7: 54,
}

func hidToMacKeycode(code uint32) (uint16, bool) {
	keycode, ok := hidMacKeycodes[code]
	return keycode, ok
}

func keyNameToMacKeycode(key string) (uint16, bool) {
	key = strings.ToLower(strings.TrimSpace(key))
	if len([]rune(key)) != 1 {
		keys := map[string]uint16{
			"enter": 36, "return": 36, "escape": 53, "esc": 53, "tab": 48, "backspace": 51,
			"space": 49, "delete": 117, "insert": 114, "home": 115, "end": 119,
			"pageup": 116, "pagedown": 121,
			"left": 123, "right": 124, "up": 126, "down": 125,
			"shift": 56, "ctrl": 59, "control": 59, "alt": 58, "meta": 55, "win": 55, "super": 55, "cmd": 55,
			"f1": 122, "f2": 120, "f3": 99, "f4": 118, "f5": 96, "f6": 97,
			"f7": 98, "f8": 100, "f9": 101, "f10": 109, "f11": 103, "f12": 111,
		}
		keycode, ok := keys[key]
		return keycode, ok
	}
	r := []rune(key)[0]
	if r >= 'a' && r <= 'z' {
		return hidMacKeycodes[0x04+uint32(r-'a')], true
	}
	if r >= '0' && r <= '9' {
		if r == '0' {
			return 29, true
		}
		return hidMacKeycodes[0x1e+uint32(r-'1')], true
	}
	punctuation := map[rune]uint16{
		'-': 27, '=': 24, '[': 33, ']': 30, '\\': 42, ';': 41, '\'': 39, '`': 50, ',': 43, '.': 47, '/': 44, ' ': 49,
	}
	keycode, ok := punctuation[r]
	return keycode, ok
}

// asciiRuneToMacKeycode maps printable US-ASCII characters (plus Tab/Return)
// to their macOS virtual keycode and Shift state. Used when injecting text
// events (e.g. mobile soft keyboard passwords) while macOS Secure Event Input
// is active on the lock screen or NSSecureTextField, where real CGKeyCode
// events are far more reliable than CGEventKeyboardSetUnicodeString(keycode=0).
func asciiRuneToMacKeycode(r rune) (keycode uint16, needShift bool, ok bool) {
	switch {
	case r >= 'a' && r <= 'z':
		return hidMacKeycodes[0x04+uint32(r-'a')], false, true
	case r >= 'A' && r <= 'Z':
		return hidMacKeycodes[0x04+uint32(r-'A')], true, true
	case r >= '1' && r <= '9':
		return hidMacKeycodes[0x1e+uint32(r-'1')], false, true
	case r == '0':
		return 29, false, true
	}
	switch r {
	case ' ':
		return 49, false, true
	case '\t':
		return 48, false, true
	case '\n', '\r':
		return 36, false, true
	case '-':
		return 27, false, true
	case '=':
		return 24, false, true
	case '[':
		return 33, false, true
	case ']':
		return 30, false, true
	case '\\':
		return 42, false, true
	case ';':
		return 41, false, true
	case '\'':
		return 39, false, true
	case '`':
		return 50, false, true
	case ',':
		return 43, false, true
	case '.':
		return 47, false, true
	case '/':
		return 44, false, true
	case '!':
		return 18, true, true
	case '@':
		return 19, true, true
	case '#':
		return 20, true, true
	case '$':
		return 21, true, true
	case '%':
		return 23, true, true
	case '^':
		return 22, true, true
	case '&':
		return 26, true, true
	case '*':
		return 28, true, true
	case '(':
		return 25, true, true
	case ')':
		return 29, true, true
	case '_':
		return 27, true, true
	case '+':
		return 24, true, true
	case '{':
		return 33, true, true
	case '}':
		return 30, true, true
	case '|':
		return 42, true, true
	case ':':
		return 41, true, true
	case '"':
		return 39, true, true
	case '~':
		return 50, true, true
	case '<':
		return 43, true, true
	case '>':
		return 47, true, true
	case '?':
		return 44, true, true
	default:
		return 0, false, false
	}
}
