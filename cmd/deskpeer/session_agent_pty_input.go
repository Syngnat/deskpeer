package main

import (
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

const ptyAltTextSuppressWindow = 150 * time.Millisecond

// ptyInputEncoder translates focused PTY/terminal MyGo InputEvents into raw
// VT/xterm byte streams while deduplicating macOS Option+<key> fallback text.
type ptyInputEncoder struct {
	mu                   sync.Mutex
	suppressAltTextUntil time.Time
	nowFn                func() time.Time
	goos                 string
}

func (e *ptyInputEncoder) effectiveGOOS() string {
	if e != nil && e.goos != "" {
		return e.goos
	}
	return runtime.GOOS
}

func (e *ptyInputEncoder) now() time.Time {
	if e != nil && e.nowFn != nil {
		return e.nowFn()
	}
	return time.Now()
}

func (e *ptyInputEncoder) armAltSuppression() {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.suppressAltTextUntil = e.now().Add(ptyAltTextSuppressWindow)
	e.mu.Unlock()
}

func (e *ptyInputEncoder) consumeAltSuppression() bool {
	if e == nil {
		return false
	}
	now := e.now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.suppressAltTextUntil.IsZero() {
		return false
	}
	active := !now.After(e.suppressAltTextUntil)
	e.suppressAltTextUntil = time.Time{}
	return active
}

func (e *ptyInputEncoder) reset() {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.suppressAltTextUntil = time.Time{}
	e.mu.Unlock()
}

// encode translates a MyGo InputEvent from a focused PTY/terminal canvas into
// raw VT/xterm bytes suitable for AgentMsgPtyInput or TerminalMsgInput.
func (e *ptyInputEncoder) encode(ev ui.InputEvent, appCursorKeys bool) (data []byte, isPaste bool, handled bool) {
	switch ev.Kind {
	case ui.InputCompose:
		// Claim IME composition updates so macOS does not call discardComposition()
		// on every keystroke while the user is composing CJK text.
		return nil, false, true
	case ui.InputCommand:
		if ev.Text == "paste" || ev.Text == "pasteAndMatchStyle" {
			return nil, true, true
		}
		return nil, false, false
	case ui.InputText:
		if ev.Text == "" {
			return nil, false, false
		}
		// Control chords are emitted directly from InputKeyDown; avoid duplicating control chars.
		if ev.Mods&ui.Ctrl != 0 && len(ev.Text) == 1 && ev.Text[0] < 0x20 {
			return nil, false, true
		}
		if ev.Mods&ui.Super != 0 {
			return nil, false, false
		}
		// Drop the immediate follow-up macOS interpretKeys glyph (e.g. ∫, ƒ, ∂)
		// produced after InputKeyDown already sent an Alt/Option ESC sequence.
		// Never swallow ordinary ASCII typing (e.g. after Alt+Backspace or on Windows/Linux).
		if e != nil && isAltFollowUpText(ev) && e.consumeAltSuppression() {
			return nil, false, true
		}
		return []byte(ev.Text), false, true
	case ui.InputKeyDown:
		data, isPaste, handled = encodeAgentPtyKeyDownWithOptions(ev.Key, ev.Mods, appCursorKeys)
		if handled && e != nil && e.effectiveGOOS() == "darwin" && ev.Mods == ui.Alt && isAltTextProducingKey(ev.Key) {
			e.armAltSuppression()
		}
		return data, isPaste, handled
	default:
		return nil, false, false
	}
}

func isAltFollowUpText(ev ui.InputEvent) bool {
	if ev.Mods&ui.Alt != 0 {
		return true
	}
	for i := 0; i < len(ev.Text); i++ {
		if ev.Text[i] >= 0x80 {
			return true
		}
	}
	return false
}

func isAltTextProducingKey(key ui.Key) bool {
	return (key >= ui.KeyA && key <= ui.KeyZ) ||
		(key >= ui.Key0 && key <= ui.Key9)
}

// encodeAgentPtyInputEvent translates a stateless MyGo InputEvent into raw VT/xterm bytes.
func encodeAgentPtyInputEvent(ev ui.InputEvent) (data []byte, isPaste bool, handled bool) {
	return (*ptyInputEncoder)(nil).encode(ev, false)
}

func encodeAgentPtyKeyDown(key ui.Key, mods ui.Modifiers) ([]byte, bool, bool) {
	return encodeAgentPtyKeyDownWithOptions(key, mods, false)
}

func encodeAgentPtyKeyDownWithOptions(key ui.Key, mods ui.Modifiers, appCursorKeys bool) ([]byte, bool, bool) {
	// Never hijack macOS Cmd / OS Super shortcuts (Cmd+C, Cmd+V, Cmd+Q, etc.).
	if mods&ui.Super != 0 {
		return nil, false, false
	}

	// Windows/Linux standard terminal paste shortcut: Ctrl+Shift+V.
	if key == ui.KeyV && mods == (ui.Ctrl|ui.Shift) {
		return nil, true, true
	}

	// Control chords (Ctrl+A .. Ctrl+Z, Ctrl+[, Ctrl+\, Ctrl+], Ctrl+Space)
	if mods == ui.Ctrl {
		if key >= ui.KeyA && key <= ui.KeyZ {
			return []byte{byte(1 + (key - ui.KeyA))}, false, true
		}
		switch key {
		case ui.KeyBracketLeft:
			return []byte{0x1b}, false, true
		case ui.KeyBackslash:
			return []byte{0x1c}, false, true
		case ui.KeyBracketRight:
			return []byte{0x1d}, false, true
		case ui.KeySpace:
			return []byte{0x00}, false, true
		}
	}

	// Alt/Meta letter, digit, or Backspace shortcuts (ESC + byte)
	if mods == ui.Alt {
		if key >= ui.KeyA && key <= ui.KeyZ {
			return []byte{0x1b, byte('a' + (key - ui.KeyA))}, false, true
		}
		if key >= ui.Key0 && key <= ui.Key9 {
			return []byte{0x1b, byte('0' + (key - ui.Key0))}, false, true
		}
		if key == ui.KeyBackspace {
			return []byte{0x1b, 0x7f}, false, true
		}
	}

	modParam := xtermModifierParam(mods)

	switch key {
	case ui.KeyEnter:
		if mods == ui.Shift || mods == ui.Alt {
			return []byte("\x1b\r"), false, true
		}
		return []byte{'\r'}, false, true
	case ui.KeyBackspace:
		return []byte{0x7f}, false, true
	case ui.KeyTab:
		if mods == ui.Shift {
			return []byte("\x1b[Z"), false, true
		}
		return []byte{'\t'}, false, true
	case ui.KeyEscape:
		return []byte{0x1b}, false, true
	case ui.KeyDelete:
		return encodeXtermTildeKey(3, modParam), false, true
	case ui.KeyInsert:
		return encodeXtermTildeKey(2, modParam), false, true
	case ui.KeyUp:
		return encodeXtermCursorKey('A', modParam, appCursorKeys), false, true
	case ui.KeyDown:
		return encodeXtermCursorKey('B', modParam, appCursorKeys), false, true
	case ui.KeyRight:
		return encodeXtermCursorKey('C', modParam, appCursorKeys), false, true
	case ui.KeyLeft:
		return encodeXtermCursorKey('D', modParam, appCursorKeys), false, true
	case ui.KeyHome:
		return encodeXtermHomeEndKey('H', modParam), false, true
	case ui.KeyEnd:
		return encodeXtermHomeEndKey('F', modParam), false, true
	case ui.KeyPageUp:
		return encodeXtermTildeKey(5, modParam), false, true
	case ui.KeyPageDown:
		return encodeXtermTildeKey(6, modParam), false, true
	case ui.KeyF1:
		return []byte("\x1bOP"), false, true
	case ui.KeyF2:
		return []byte("\x1bOQ"), false, true
	case ui.KeyF3:
		return []byte("\x1bOR"), false, true
	case ui.KeyF4:
		return []byte("\x1bOS"), false, true
	case ui.KeyF5:
		return []byte("\x1b[15~"), false, true
	case ui.KeyF6:
		return []byte("\x1b[17~"), false, true
	case ui.KeyF7:
		return []byte("\x1b[18~"), false, true
	case ui.KeyF8:
		return []byte("\x1b[19~"), false, true
	case ui.KeyF9:
		return []byte("\x1b[20~"), false, true
	case ui.KeyF10:
		return []byte("\x1b[21~"), false, true
	case ui.KeyF11:
		return []byte("\x1b[23~"), false, true
	case ui.KeyF12:
		return []byte("\x1b[24~"), false, true
	default:
		// Let InputText deliver regular printable/IME characters cleanly.
		return nil, false, false
	}
}

func xtermModifierParam(mods ui.Modifiers) int {
	p := 1
	if mods&ui.Shift != 0 {
		p += 1
	}
	if mods&ui.Alt != 0 {
		p += 2
	}
	if mods&ui.Ctrl != 0 {
		p += 4
	}
	return p
}

func encodeXtermCursorKey(final byte, modParam int, appCursorKeys bool) []byte {
	if modParam > 1 {
		return []byte(fmt.Sprintf("\x1b[1;%d%c", modParam, final))
	}
	if appCursorKeys {
		return []byte{0x1b, 'O', final}
	}
	return []byte{0x1b, '[', final}
}

func encodeXtermHomeEndKey(final byte, modParam int) []byte {
	if modParam > 1 {
		return []byte(fmt.Sprintf("\x1b[1;%d%c", modParam, final))
	}
	return []byte{0x1b, '[', final}
}

func encodeXtermTildeKey(code int, modParam int) []byte {
	if modParam > 1 {
		return []byte(fmt.Sprintf("\x1b[%d;%d~", code, modParam))
	}
	return []byte(fmt.Sprintf("\x1b[%d~", code))
}
