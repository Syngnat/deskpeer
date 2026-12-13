package terminal

import "fmt"

// MouseTrackingMode represents active xterm/VT mouse reporting modes enabled by
// DEC private modes (?9, ?1000, ?1002, ?1003).
type MouseTrackingMode uint8

const (
	MouseModeNone   MouseTrackingMode = iota
	MouseModeX10                      // ?9: button press only
	MouseModeNormal                   // ?1000: button press & release + wheel
	MouseModeButton                   // ?1002: press, release, drag motion + wheel
	MouseModeAny                      // ?1003: all motion + press, release + wheel
)

// MouseEventKind identifies the type of pointer interaction forwarded to a PTY.
type MouseEventKind uint8

const (
	MousePress MouseEventKind = iota
	MouseRelease
	MouseMove
	MouseWheelUp
	MouseWheelDown
)

// MouseModifiers matches xterm mouse event modifier bits (Shift=4, Meta=8, Ctrl=16).
type MouseModifiers uint8

const (
	MouseModShift MouseModifiers = 1 << 2
	MouseModMeta  MouseModifiers = 1 << 3
	MouseModCtrl  MouseModifiers = 1 << 4
)

// EncodeMouseEvent encodes a 1-based terminal cell mouse event according to the
// terminal's active tracking mode and SGR (?1006) encoding flag.
//
// button uses standard xterm numbering: 0=left, 1=middle, 2=right, 3=none.
// Returns nil when the current tracking mode does not report this event kind.
func EncodeMouseEvent(
	mode MouseTrackingMode,
	sgr bool,
	kind MouseEventKind,
	button int,
	col1, row1 int,
	mods MouseModifiers,
) []byte {
	if mode == MouseModeNone {
		return nil
	}
	if col1 < 1 {
		col1 = 1
	}
	if row1 < 1 {
		row1 = 1
	}

	var cb int
	finalByte := byte('M')
	switch kind {
	case MousePress:
		if button < 0 || button > 2 {
			return nil
		}
		cb = button | int(mods)
	case MouseRelease:
		if mode == MouseModeX10 {
			return nil
		}
		if sgr {
			if button < 0 || button > 2 {
				button = 0
			}
			cb = button | int(mods)
			finalByte = 'm'
		} else {
			cb = 3 | int(mods)
		}
	case MouseMove:
		if mode != MouseModeButton && mode != MouseModeAny {
			return nil
		}
		if button >= 0 && button <= 2 {
			cb = 32 | button | int(mods)
		} else if mode == MouseModeAny {
			cb = 32 | 3 | int(mods)
		} else {
			return nil
		}
	case MouseWheelUp:
		if mode == MouseModeX10 {
			return nil
		}
		cb = 64 | int(mods)
	case MouseWheelDown:
		if mode == MouseModeX10 {
			return nil
		}
		cb = 65 | int(mods)
	default:
		return nil
	}

	if sgr {
		return []byte(fmt.Sprintf("\x1b[<%d;%d;%d%c", cb, col1, row1, finalByte))
	}
	if col1 > 223 {
		col1 = 223
	}
	if row1 > 223 {
		row1 = 223
	}
	return []byte{0x1b, '[', 'M', byte(32 + cb), byte(32 + col1), byte(32 + row1)}
}
