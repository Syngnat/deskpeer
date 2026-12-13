package main

import (
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/terminal"
)

const maxTerminalDisplayLines = 400

var terminalClipboardWrite = func(txt string) error {
	return clipboard.New().Write(clipboard.KindText, []byte(txt))
}

var terminalClipboardRead = func() (clipboard.Kind, []byte, error) {
	return clipboard.New().Read()
}

func windowedTerminalSnapshot(scr *terminal.Screen) (styled []terminal.StyledLine, plain []string, curRow, curCol int, title string) {
	styled, plain, curRow, curCol, _, _, _, title = windowedTerminalSnapshotMeta(scr)
	return styled, plain, curRow, curCol, title
}

func windowedTerminalSnapshotMeta(scr *terminal.Screen) (
	styled []terminal.StyledLine,
	plain []string,
	curRow, curCol int,
	visibleScrollback, cols, rows int,
	title string,
) {
	if scr == nil {
		return nil, nil, 0, 0, 0, 0, 0, ""
	}
	scrollbackLen := scr.ScrollbackLen()
	styled, plain, curRow, curCol, cols, rows, title = scr.StyledSnapshot()
	drop := 0
	if len(plain) > maxTerminalDisplayLines {
		drop = len(plain) - maxTerminalDisplayLines
		plain = plain[drop:]
		if drop <= len(styled) {
			styled = styled[drop:]
		}
		curRow -= drop
		if curRow < 0 {
			curRow = 0
		}
	}
	visibleScrollback = scrollbackLen - drop
	if visibleScrollback < 0 {
		visibleScrollback = 0
	}
	return styled, plain, curRow, curCol, visibleScrollback, cols, rows, title
}

type terminalMouseController struct {
	mu         sync.Mutex
	downButton int // -1 = none, 0=left, 1=middle, 2=right
	lastCol    int
	lastRow    int
	wheelAccum float32
}

func (m *terminalMouseController) reset() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.downButton = -1
	m.lastCol = 0
	m.lastRow = 0
	m.wheelAccum = 0
	m.mu.Unlock()
}

func mapMyGoPointerButtonToXterm(btn int) (int, bool) {
	switch btn {
	case 0:
		return 0, true // left
	case 2:
		return 1, true // middle
	case 1:
		return 2, true // right
	default:
		return -1, false
	}
}

func mapMyGoModsToXterm(mods ui.Modifiers) terminal.MouseModifiers {
	var out terminal.MouseModifiers
	if mods&ui.Shift != 0 {
		out |= terminal.MouseModShift
	}
	if mods&ui.Alt != 0 {
		out |= terminal.MouseModMeta
	}
	if mods&ui.Ctrl != 0 {
		out |= terminal.MouseModCtrl
	}
	return out
}

func (m *terminalMouseController) consumeWheelTicks(dy float32, precise bool) int {
	if dy == 0 {
		return 0
	}
	const trackpadStep float32 = 24
	m.mu.Lock()
	defer m.mu.Unlock()
	if !precise {
		m.wheelAccum = 0
		if dy > 0 {
			return 1
		}
		return -1
	}
	// Reset accumulation when direction flips for responsive trackpad feel.
	if (m.wheelAccum > 0 && dy < 0) || (m.wheelAccum < 0 && dy > 0) {
		m.wheelAccum = 0
	}
	m.wheelAccum += dy
	ticks := int(m.wheelAccum / trackpadStep)
	if ticks != 0 {
		m.wheelAccum -= float32(ticks) * trackpadStep
	}
	if ticks > 5 {
		ticks = 5
	} else if ticks < -5 {
		ticks = -5
	}
	return ticks
}

func (m *terminalMouseController) handleEvent(
	ev ui.InputEvent,
	scr *terminal.Screen,
	scroll *ui.ScrollState,
	sel *terminalSelectionController,
	padX, padY, fontSize, lineHeight float32,
	visibleScrollback, gridCols, gridRows int,
	sendBytes func([]byte),
) bool {
	if m == nil || scr == nil || sendBytes == nil {
		return false
	}
	mode := scr.MouseMode()
	sgr := scr.SGRMouse()
	altScreen := scr.AltScreen()
	shiftBypass := ev.Mods&ui.Shift != 0

	if ev.Kind == ui.InputScroll {
		if ev.DY == 0 || shiftBypass {
			return false
		}
		if mode != terminal.MouseModeNone && mode != terminal.MouseModeX10 {
			col1, row1, ok := uibridge.TerminalViewportCellFromPoint(ev.X, ev.Y, scroll, padX, padY, fontSize, lineHeight, visibleScrollback, gridCols, gridRows)
			if !ok {
				if !altScreen {
					return false
				}
				col1, row1 = 1, 1
			}
			ticks := m.consumeWheelTicks(ev.DY, ev.Precise)
			if ticks == 0 {
				return true
			}
			kind := terminal.MouseWheelDown
			count := ticks
			if ticks < 0 {
				kind = terminal.MouseWheelUp
				count = -ticks
			}
			xMods := mapMyGoModsToXterm(ev.Mods)
			var payload []byte
			for i := 0; i < count; i++ {
				payload = append(payload, terminal.EncodeMouseEvent(mode, sgr, kind, 0, col1, row1, xMods)...)
			}
			if len(payload) > 0 {
				sendBytes(payload)
			}
			return true
		}
		if altScreen {
			ticks := m.consumeWheelTicks(ev.DY, ev.Precise)
			if ticks == 0 {
				return true
			}
			keyName := "down"
			count := ticks
			if ticks < 0 {
				keyName = "up"
				count = -ticks
			}
			if !ev.Precise {
				count *= 3
			}
			if seq, ok := lookupTerminalSpecialKeySeq(keyName, scr.ApplicationCursorKeys()); ok {
				var payload []byte
				for i := 0; i < count; i++ {
					payload = append(payload, seq...)
				}
				sendBytes(payload)
			}
			return true
		}
		return false
	}

	if mode == terminal.MouseModeNone {
		m.reset()
		return false
	}

	m.mu.Lock()
	activeDown := m.downButton
	lastCol, lastRow := m.lastCol, m.lastRow
	m.mu.Unlock()

	switch ev.Kind {
	case ui.InputPointerDown:
		if shiftBypass {
			return false
		}
		xBtn, okBtn := mapMyGoPointerButtonToXterm(ev.Button)
		if !okBtn {
			return false
		}
		col1, row1, ok := uibridge.TerminalViewportCellFromPoint(ev.X, ev.Y, scroll, padX, padY, fontSize, lineHeight, visibleScrollback, gridCols, gridRows)
		if !ok {
			return false
		}
		if sel != nil {
			sel.clear()
		}
		m.mu.Lock()
		m.downButton = xBtn
		m.lastCol = col1
		m.lastRow = row1
		m.mu.Unlock()
		if seq := terminal.EncodeMouseEvent(mode, sgr, terminal.MousePress, xBtn, col1, row1, mapMyGoModsToXterm(ev.Mods)); len(seq) > 0 {
			sendBytes(seq)
		}
		return true

	case ui.InputPointerMove:
		if activeDown < 0 && (mode != terminal.MouseModeAny || shiftBypass) {
			return false
		}
		if activeDown >= 0 && mode != terminal.MouseModeButton && mode != terminal.MouseModeAny {
			return true
		}
		col1, row1, ok := uibridge.TerminalViewportCellFromPoint(ev.X, ev.Y, scroll, padX, padY, fontSize, lineHeight, visibleScrollback, gridCols, gridRows)
		if !ok {
			return activeDown >= 0
		}
		if col1 == lastCol && row1 == lastRow {
			return activeDown >= 0
		}
		m.mu.Lock()
		m.lastCol = col1
		m.lastRow = row1
		m.mu.Unlock()
		if seq := terminal.EncodeMouseEvent(mode, sgr, terminal.MouseMove, activeDown, col1, row1, mapMyGoModsToXterm(ev.Mods)); len(seq) > 0 {
			sendBytes(seq)
		}
		return activeDown >= 0

	case ui.InputPointerUp:
		if activeDown < 0 {
			return false
		}
		m.mu.Lock()
		btn := m.downButton
		m.downButton = -1
		fallbackCol, fallbackRow := m.lastCol, m.lastRow
		m.mu.Unlock()
		col1, row1, ok := uibridge.TerminalViewportCellFromPoint(ev.X, ev.Y, scroll, padX, padY, fontSize, lineHeight, visibleScrollback, gridCols, gridRows)
		if !ok {
			col1, row1 = fallbackCol, fallbackRow
			if col1 < 1 {
				col1 = 1
			}
			if row1 < 1 {
				row1 = 1
			}
		}
		if seq := terminal.EncodeMouseEvent(mode, sgr, terminal.MouseRelease, btn, col1, row1, mapMyGoModsToXterm(ev.Mods)); len(seq) > 0 {
			sendBytes(seq)
		}
		return true
	}
	return false
}

type terminalSelectionController struct {
	mu       sync.Mutex
	sel      uibridge.TerminalSelection
	dragging bool
}

func (c *terminalSelectionController) snapshot() uibridge.TerminalSelection {
	if c == nil {
		return uibridge.TerminalSelection{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sel
}

func (c *terminalSelectionController) clear() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	had := c.sel.Active || c.dragging
	c.sel = uibridge.TerminalSelection{}
	c.dragging = false
	return had
}

func (c *terminalSelectionController) hasSelection() bool {
	_, _, _, _, ok := c.snapshot().Normalized()
	return ok
}

func (c *terminalSelectionController) selectAll(lines []string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dragging = false
	if len(lines) == 0 {
		c.sel = uibridge.TerminalSelection{}
		return
	}
	lastRow := len(lines) - 1
	c.sel = uibridge.TerminalSelection{
		Active:   true,
		StartRow: 0,
		StartCol: 0,
		EndRow:   lastRow,
		EndCol:   len([]rune(lines[lastRow])),
	}
}

func (c *terminalSelectionController) selectedText(lines []string) string {
	return uibridge.TerminalSelectedText(lines, c.snapshot())
}

func (c *terminalSelectionController) handlePointer(
	ev ui.InputEvent,
	scroll *ui.ScrollState,
	padX, padY, fontSize, lineHeight float32,
	lines []string,
) bool {
	if c == nil {
		return false
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		// Leave secondary/right-click unhandled so MyGo opens the terminal ContextMenu.
		if ev.Button != 0 {
			return false
		}
		row, col := uibridge.TerminalCellFromPoint(ev.X, ev.Y, scroll, padX, padY, fontSize, lineHeight, lines)
		c.mu.Lock()
		if len(lines) == 0 {
			c.sel = uibridge.TerminalSelection{}
			c.dragging = false
		} else if ev.Clicks >= 3 {
			c.sel = uibridge.TerminalSelection{
				Active:   true,
				StartRow: row,
				StartCol: 0,
				EndRow:   row,
				EndCol:   len([]rune(lines[row])),
			}
			c.dragging = false
		} else if ev.Clicks == 2 {
			startCol, endCol := uibridge.TerminalWordBounds(lines[row], col)
			c.sel = uibridge.TerminalSelection{
				Active:   true,
				StartRow: row,
				StartCol: startCol,
				EndRow:   row,
				EndCol:   endCol,
			}
			c.dragging = false
		} else {
			c.sel = uibridge.TerminalSelection{
				Active:   true,
				StartRow: row,
				StartCol: col,
				EndRow:   row,
				EndCol:   col,
			}
			c.dragging = true
		}
		c.mu.Unlock()
		return true

	case ui.InputPointerMove:
		c.mu.Lock()
		if !c.dragging {
			c.mu.Unlock()
			return false
		}
		c.mu.Unlock()
		row, col := uibridge.TerminalCellFromPoint(ev.X, ev.Y, scroll, padX, padY, fontSize, lineHeight, lines)
		c.mu.Lock()
		if c.dragging {
			c.sel.Active = true
			c.sel.EndRow = row
			c.sel.EndCol = col
		}
		c.mu.Unlock()
		return true

	case ui.InputPointerUp:
		c.mu.Lock()
		if !c.dragging {
			c.mu.Unlock()
			return false
		}
		c.dragging = false
		if ev.Canceled || (c.sel.StartRow == c.sel.EndRow && c.sel.StartCol == c.sel.EndCol) {
			c.sel = uibridge.TerminalSelection{}
		}
		c.mu.Unlock()
		return true

	default:
		return false
	}
}

func (c *terminalSelectionController) handleSelectionInput(
	ev ui.InputEvent,
	goos string,
	lines []string,
	copyFn func(string),
) (handled bool) {
	if c == nil {
		return false
	}
	if goos == "" {
		goos = runtime.GOOS
	}
	switch ev.Kind {
	case ui.InputCommand:
		switch ev.Text {
		case "copy":
			if txt := c.selectedText(lines); txt != "" {
				if copyFn != nil {
					copyFn(txt)
				}
				return true
			}
			return false
		case "selectAll":
			c.selectAll(lines)
			return true
		}
	case ui.InputKeyDown:
		if ev.Mods == ui.Super && ev.Key == ui.KeyC {
			if txt := c.selectedText(lines); txt != "" {
				if copyFn != nil {
					copyFn(txt)
				}
				return true
			}
			return false
		}
		if ev.Mods == ui.Super && ev.Key == ui.KeyA {
			c.selectAll(lines)
			return true
		}
		if ev.Mods == (ui.Ctrl|ui.Shift) && ev.Key == ui.KeyC {
			if txt := c.selectedText(lines); txt != "" && copyFn != nil {
				copyFn(txt)
			}
			return true
		}
		if ev.Mods == (ui.Ctrl|ui.Shift) && ev.Key == ui.KeyA {
			c.selectAll(lines)
			return true
		}
		if goos != "darwin" && ev.Mods == ui.Ctrl && ev.Key == ui.KeyC && c.hasSelection() {
			txt := c.selectedText(lines)
			c.clear()
			if txt != "" && copyFn != nil {
				copyFn(txt)
			}
			return true
		}
	}
	return false
}

func (cs *controllerSession) copyTerminalTextToClipboard(txt string) {
	if cs == nil || strings.TrimRight(txt, "\n") == "" {
		return
	}
	if err := terminalClipboardWrite(txt); err != nil {
		cs.showSessionToast(tr("Copy failed"), badgeDanger)
		return
	}
	cs.showSessionToast(tr("Copied to clipboard"), badgeSuccess)
}

func (cs *controllerSession) handleTerminalPointer(ev ui.InputEvent, padX, padY, fontSize, lineHeight float32) bool {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return false
	}
	_, lines, _, _, visScrollback, cols, rows, _ := windowedTerminalSnapshotMeta(ts.screen)
	ts.mu.Lock()
	active := ts.ready.Load() && !ts.exited
	ts.mu.Unlock()
	if active && ts.mouse.handleEvent(ev, ts.screen, &ts.scroll, &ts.selection, padX, padY, fontSize, lineHeight, visScrollback, cols, rows, cs.sendTerminalBytes) {
		return true
	}
	return ts.selection.handlePointer(ev, &ts.scroll, padX, padY, fontSize, lineHeight, lines)
}

func (cs *controllerSession) selectAllTerminalOutput() {
	ts := cs.ensureTerminalState()
	if ts == nil {
		return
	}
	_, lines, _, _, _ := windowedTerminalSnapshot(ts.screen)
	ts.selection.selectAll(lines)
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) handleAgentPtyPointer(ev ui.InputEvent, padX, padY, fontSize, lineHeight float32) bool {
	as := cs.ensureAgentState()
	if as == nil {
		return false
	}
	_, lines, _, _, visScrollback, cols, rows, _ := windowedTerminalSnapshotMeta(as.ptyScreen)
	as.mu.Lock()
	active := as.ptyReady && !as.ptyExited
	as.mu.Unlock()
	if active && as.ptyMouse.handleEvent(ev, as.ptyScreen, &as.ptyScroll, &as.ptySelection, padX, padY, fontSize, lineHeight, visScrollback, cols, rows, cs.sendAgentPtyBytes) {
		return true
	}
	return as.ptySelection.handlePointer(ev, &as.ptyScroll, padX, padY, fontSize, lineHeight, lines)
}

func (cs *controllerSession) selectAllAgentPtyOutput() {
	as := cs.ensureAgentState()
	if as == nil {
		return
	}
	_, lines, _, _, _ := windowedTerminalSnapshot(as.ptyScreen)
	as.ptySelection.selectAll(lines)
	cs.updateSessionUI(func() {})
}
