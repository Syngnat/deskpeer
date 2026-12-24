package main

import (
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/input"
)

const (
	pendingTextKeyMaxAge    = 120 * time.Millisecond
	postComposeDedupWindow  = 250 * time.Millisecond
	physicalTextDedupWindow = 80 * time.Millisecond

	imeInputModeRemote = "remote"
	imeInputModeLocal  = "local"
)

func normalizeIMEInputMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), imeInputModeLocal) {
		return imeInputModeLocal
	}
	return imeInputModeRemote
}

// useRemoteIME reports whether the session forwards raw physical keys directly
// to the remote OS input method (Option B: native inline composition inside the
// remote input box, with local OS IME disabled on the stage) rather than
// composing locally on the controller.
func (cs *controllerSession) useRemoteIME() bool {
	return cs == nil || !cs.localIME.Load()
}

func (cs *controllerSession) setRemoteIME(remote bool) {
	if cs == nil {
		return
	}
	wantLocal := !remote
	prevLocal := cs.localIME.Swap(wantLocal)
	if cs.app != nil {
		mode := imeInputModeRemote
		if wantLocal {
			mode = imeInputModeLocal
		}
		cs.app.localPrefs.IMEInputMode = mode
		_ = saveLocalPrefs(cs.app.localPrefs)
	}
	if remote {
		cs.inputMu.Lock()
		cs.pendingTextKey = nil
		cs.imeComposing = false
		cs.imeComposeText = ""
		cs.imeComposeCaret = 0
		cs.imeComposingAtomic.Store(false)
		cs.clearIMEOccludeHoldLocked()
		cs.inputMu.Unlock()
	}
	if prevLocal != wantLocal {
		if remote {
			cs.showSessionToast(tr("Switched to Remote IME (native inline composition on remote host)."), badgeNeutral)
		} else {
			cs.showSessionToast(tr("Switched to Local IME (compose with local input method)."), badgeNeutral)
		}
	}
	cs.notifyIMEPreeditChanged()
	cs.updateSessionUI(func() {})
}

// imeComposeHoldDuration keeps the MyGo stage active briefly after an IME
// composition commits so continuous multi-word Chinese/CJK typing does not
// hide and re-show the native zero-copy child HWND between words (L-146).
var imeComposeHoldDuration = 2500 * time.Millisecond

// pendingTextKey holds a printable KeyDown that is withheld on macOS until
// AppKit's interpretKeyEvents: finishes deciding whether the IME consumed it
// (InputCompose / floating candidate / IME-committed text) or typed raw ASCII.
type pendingTextKey struct {
	event input.Event
	key   heldKey
	uiKey ui.Key
	at    time.Time
}

func (cs *controllerSession) inputNow() time.Time {
	if cs != nil && cs.nowFn != nil {
		return cs.nowFn()
	}
	return time.Now()
}

func (cs *controllerSession) shouldDeferTextKeys() bool {
	if cs != nil && cs.useRemoteIME() {
		return false
	}
	if cs != nil && cs.deferTextKeys != nil {
		return *cs.deferTextKeys
	}
	return runtime.GOOS == "darwin"
}

func (cs *controllerSession) clearPendingTextKey() {
	if cs == nil {
		return
	}
	cs.inputMu.Lock()
	cs.pendingTextKey = nil
	cs.inputMu.Unlock()
}

func (cs *controllerSession) notifyIMEPreeditChanged() {
	if cs == nil {
		return
	}
	cs.markUIStateDirty()
	if cs.app != nil {
		if win := cs.app.sessionWin.Load(); win != nil {
			win.Invalidate()
		}
	}
}

func (cs *controllerSession) imeComposeSnapshot() (text string, caret int) {
	if cs == nil || !cs.imeComposingAtomic.Load() {
		return "", 0
	}
	cs.inputMu.Lock()
	text = cs.imeComposeText
	caret = cs.imeComposeCaret
	cs.inputMu.Unlock()
	return text, caret
}

func (cs *controllerSession) stopIMEOccludeHoldTimerLocked() {
	if cs.imeOccludeHoldTimer != nil {
		cs.imeOccludeHoldTimer.Stop()
		cs.imeOccludeHoldTimer = nil
	}
}

func (cs *controllerSession) armIMEOccludeHoldLocked() {
	delay := imeComposeHoldDuration
	if delay <= 0 {
		cs.imeOccludeHoldGen++
		cs.stopIMEOccludeHoldTimerLocked()
		cs.imeOccludeHoldAtomic.Store(false)
		return
	}
	cs.imeOccludeHoldAtomic.Store(true)
	cs.imeOccludeHoldGen++
	gen := cs.imeOccludeHoldGen
	cs.stopIMEOccludeHoldTimerLocked()
	cs.imeOccludeHoldTimer = time.AfterFunc(delay, func() {
		cs.inputMu.Lock()
		if cs.imeOccludeHoldGen != gen || cs.imeComposing {
			cs.inputMu.Unlock()
			return
		}
		cs.imeOccludeHoldTimer = nil
		changed := cs.imeOccludeHoldAtomic.Swap(false)
		cs.inputMu.Unlock()
		if changed && !cs.closed.Load() {
			cs.notifyIMEPreeditChanged()
		}
	})
}

func (cs *controllerSession) clearIMEOccludeHoldLocked() bool {
	cs.imeOccludeHoldGen++
	cs.stopIMEOccludeHoldTimerLocked()
	return cs.imeOccludeHoldAtomic.Swap(false)
}

func (cs *controllerSession) clearIMEOccludeHold() {
	if cs == nil {
		return
	}
	cs.inputMu.Lock()
	changed := cs.clearIMEOccludeHoldLocked()
	cs.inputMu.Unlock()
	if changed && !cs.closed.Load() {
		cs.notifyIMEPreeditChanged()
	}
}

func (cs *controllerSession) handleComposeInput(text string, caret int) bool {
	if cs.useRemoteIME() {
		cs.inputMu.Lock()
		wasComposing := cs.imeComposing || cs.imeComposeText != ""
		cs.pendingTextKey = nil
		cs.imeComposing = false
		cs.imeComposeText = ""
		cs.imeComposeCaret = 0
		cs.imeComposingAtomic.Store(false)
		clearedHold := cs.clearIMEOccludeHoldLocked()
		cs.inputMu.Unlock()
		if wasComposing || clearedHold {
			cs.notifyIMEPreeditChanged()
			return true
		}
		return false
	}
	composing := text != ""
	cs.inputMu.Lock()
	cs.pendingTextKey = nil
	wasComposing := cs.imeComposing
	changed := cs.imeComposeText != text || cs.imeComposeCaret != caret || wasComposing != composing
	cs.imeComposing = composing
	cs.imeComposeText = text
	if composing {
		cs.imeComposeCaret = caret
		cs.imeOccludeHoldGen++
		cs.stopIMEOccludeHoldTimerLocked()
		cs.imeOccludeHoldAtomic.Store(true)
	} else {
		cs.imeComposeCaret = 0
		if wasComposing {
			cs.lastComposeEnded = cs.inputNow()
			cs.armIMEOccludeHoldLocked()
		}
	}
	cs.imeComposingAtomic.Store(composing)
	cs.inputMu.Unlock()
	if changed {
		cs.notifyIMEPreeditChanged()
	}
	return true
}

func (cs *controllerSession) handleTextInput(text string) bool {
	if text == "" {
		return false
	}
	if cs.useRemoteIME() {
		// Remote IME mode forwards every physical KeyDown/KeyUp directly to the
		// remote OS; drop local WM_CHAR/InputText events without requesting a
		// redundant MyGo UI frame on every character typed.
		cs.inputMu.Lock()
		cs.pendingTextKey = nil
		cs.inputMu.Unlock()
		return false
	}
	cs.inputMu.Lock()
	now := cs.inputNow()
	wasComposing := cs.imeComposing
	composeEnded := cs.lastComposeEnded
	physicalAt := cs.lastPhysicalKey
	physicalUIKey := cs.lastPhysicalUIKey
	pending := cs.pendingTextKey
	cs.pendingTextKey = nil
	cs.imeComposing = false
	cs.imeComposeText = ""
	cs.imeComposeCaret = 0
	cs.imeComposingAtomic.Store(false)
	if wasComposing {
		cs.lastComposeEnded = now
		composeEnded = now
		cs.armIMEOccludeHoldLocked()
	} else if cs.imeOccludeHoldAtomic.Load() {
		// Extend the typing hold across mid-sentence punctuation/ASCII commits
		// so mixed CJK+English typing never drops out of hold between words.
		cs.armIMEOccludeHoldLocked()
	}
	if cs.shouldDeferTextKeys() {
		if pending != nil && !wasComposing && !hasNonASCII(text) &&
			now.Sub(pending.at) <= pendingTextKeyMaxAge &&
			matchesPendingTextKey(text, pending.uiKey) {
			if cs.heldKeys == nil {
				cs.heldKeys = make(map[heldKey]bool)
			}
			cs.heldKeys[pending.key] = true
			cs.lastPhysicalKey = now
			cs.lastPhysicalUIKey = pending.uiKey
			cs.inputMu.Unlock()
			cs.sendInput(pending.event)
			return true
		}
		cs.inputMu.Unlock()
		if wasComposing {
			cs.notifyIMEPreeditChanged()
		}
		cs.sendInput(input.Event{Type: "text", Text: text})
		return true
	}
	cs.inputMu.Unlock()
	if wasComposing {
		cs.notifyIMEPreeditChanged()
	}

	recentPhysical := !physicalAt.IsZero() && now.Sub(physicalAt) <= physicalTextDedupWindow
	recentCompose := !composeEnded.IsZero() && now.Sub(composeEnded) <= postComposeDedupWindow
	physicalAfterCompose := composeEnded.IsZero() || !physicalAt.Before(composeEnded)
	if !wasComposing && !hasNonASCII(text) && len(text) == 1 &&
		recentPhysical && physicalAfterCompose &&
		(!recentCompose || matchesPendingTextKey(text, physicalUIKey)) {
		// Printable ASCII keydown already emitted the physical keystroke.
		return true
	}
	cs.sendInput(input.Event{Type: "text", Text: text})
	return true
}

func (cs *controllerSession) handleKey(ev ui.InputEvent) bool {
	if cs.tryHandleShortcutKeyEvent(ev) {
		cs.clearPendingTextKey()
		return true
	}
	if cs.tryHandleClipboardFileKey(ev) {
		cs.clearPendingTextKey()
		return true
	}
	code := resolveInputKeyCode(ev)
	action := "down"
	if ev.Kind == ui.InputKeyUp {
		action = "up"
	}

	keyLabel := keyName(ev.Key)
	code, keyLabel = mapSessionModifierCode(code, keyLabel, cs.swapCmdCtrl, cs.targetPlatform)
	event := input.Event{Type: "key", Action: action}
	if code != 0 {
		event.Code = code
	} else if keyLabel != "" {
		event.Key = keyLabel
	} else {
		return false
	}
	key := heldKey{Code: event.Code, Key: event.Key}
	textUIKey := resolvedTextUIKey(ev)
	textKey := isTextKey(textUIKey)

	cs.inputMu.Lock()
	if cs.textKeys == nil {
		cs.textKeys = make(map[uint32]bool)
	}
	if cs.heldKeys == nil {
		cs.heldKeys = make(map[heldKey]bool)
	}
	if cs.imeComposing {
		cs.pendingTextKey = nil
		if action == "down" {
			cs.inputMu.Unlock()
			return true
		}
		// Still release keys that were pressed down before IME composition started.
		if !cs.heldKeys[key] {
			cs.inputMu.Unlock()
			return true
		}
	}
	if action == "down" {
		if cs.shouldDeferTextKeys() && textKey && !hasCommandMods(ev.Mods) {
			cs.pendingTextKey = &pendingTextKey{
				event: event,
				key:   key,
				uiKey: textUIKey,
				at:    cs.inputNow(),
			}
			cs.inputMu.Unlock()
			return true
		}
		cs.pendingTextKey = nil
		cs.heldKeys[key] = true
		if textKey && (!hasCommandMods(ev.Mods) || ev.Mods&ui.Super != 0) {
			cs.lastPhysicalKey = cs.inputNow()
			cs.lastPhysicalUIKey = textUIKey
			if !hasCommandMods(ev.Mods) && cs.imeOccludeHoldAtomic.Load() {
				cs.armIMEOccludeHoldLocked()
			}
		}
	} else {
		wasHeld := cs.heldKeys[key]
		delete(cs.heldKeys, key)
		if cs.pendingTextKey != nil && cs.pendingTextKey.key == key {
			cs.pendingTextKey = nil
		}
		if cs.shouldDeferTextKeys() && textKey && !wasHeld {
			// Drop orphan KeyUp for a deferred key that was consumed by the IME.
			cs.inputMu.Unlock()
			return true
		}
	}
	cs.inputMu.Unlock()
	cs.sendInput(event)
	return true
}

func resolvedTextUIKey(ev ui.InputEvent) ui.Key {
	if ev.Key != ui.KeyUnknown {
		return ev.Key
	}
	return ev.PhysicalKey
}

// mapSessionModifierCode translates Cmd/Win (Super) and Ctrl keys across OSes
// when cross-OS Cmd<->Ctrl swapping is active.
//   - Controlling macOS: Control <-> Super symmetrically, so Windows/Linux Ctrl+C/V/Z
//     triggers macOS Cmd+C/V/Z while Win+key remains available as macOS Control.
//   - Controlling Windows/Linux: Super -> Control, preserving Ctrl for terminal interrupts.
func mapSessionModifierCode(code uint32, keyLabel string, swapCmdCtrl bool, targetPlatform string) (uint32, string) {
	if !swapCmdCtrl {
		return code, keyLabel
	}
	targetIsMac := strings.EqualFold(strings.TrimSpace(targetPlatform), "darwin")
	switch code {
	case uint32(ui.CodeSuperLeft):
		return uint32(ui.CodeControlLeft), "ctrl"
	case uint32(ui.CodeSuperRight):
		return uint32(ui.CodeControlRight), "ctrl"
	case uint32(ui.CodeControlLeft):
		if targetIsMac {
			return uint32(ui.CodeSuperLeft), "super"
		}
	case uint32(ui.CodeControlRight):
		if targetIsMac {
			return uint32(ui.CodeSuperRight), "super"
		}
	}
	return code, keyLabel
}

func matchesPendingTextKey(text string, key ui.Key) bool {
	if len(text) != 1 {
		return false
	}
	b := text[0]
	if key >= ui.KeyA && key <= ui.KeyZ {
		offset := byte(key - ui.KeyA)
		return b == 'a'+offset || b == 'A'+offset
	}
	if key >= ui.Key0 && key <= ui.Key9 {
		const shiftedDigits = ")!@#$%^&*("
		offset := int(key - ui.Key0)
		return b == '0'+byte(offset) || b == shiftedDigits[offset]
	}
	switch key {
	case ui.KeySpace:
		return b == ' '
	case ui.KeyMinus:
		return b == '-' || b == '_'
	case ui.KeyEqual:
		return b == '=' || b == '+'
	case ui.KeyBracketLeft:
		return b == '[' || b == '{'
	case ui.KeyBracketRight:
		return b == ']' || b == '}'
	case ui.KeyBackslash:
		return b == '\\' || b == '|'
	case ui.KeySemicolon:
		return b == ';' || b == ':'
	case ui.KeyQuote:
		return b == '\'' || b == '"'
	case ui.KeyBackquote:
		return b == '`' || b == '~'
	case ui.KeyComma:
		return b == ',' || b == '<'
	case ui.KeyPeriod:
		return b == '.' || b == '>'
	case ui.KeySlash:
		return b == '/' || b == '?'
	default:
		return false
	}
}
