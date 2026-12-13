package terminal

import (
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	defaultMaxScrollback = 2000

	// wideContinuation occupies the trailing grid cell of a double-width glyph
	// (CJK ideographs, fullwidth punctuation, wide emoji). It is skipped when
	// rendering a grid row to text.
	wideContinuation rune = 0
)

type vtState int

const (
	vtNormal vtState = iota
	vtEsc
	vtCharset
	vtCSI
	vtOSC
	vtOSCEsc
	vtString
	vtStringEsc
)

type savedScreenBuffer struct {
	grid         [][]rune
	styleGrid    [][]CellStyle
	curRow       int
	curCol       int
	savedRow     int
	savedCol     int
	savedStyle   CellStyle
	scrollTop    int
	scrollBottom int
}

// Screen is a thread-safe lightweight VT100/xterm terminal grid with scrollback
// and full-screen TUI support (alternate screen buffers, DECSTBM scroll
// regions, line/character insert & delete, reverse index, SGR colors, and OSC titles).
type Screen struct {
	mu               sync.Mutex
	cols             int
	rows             int
	maxScrollback    int
	grid             [][]rune
	styleGrid        [][]CellStyle
	scrollback       []string
	scrollbackStyled []StyledLine
	curRow           int
	curCol           int
	curStyle         CellStyle
	savedRow         int
	savedCol         int
	savedStyle       CellStyle
	scrollTop        int
	scrollBottom     int
	altScreen        bool
	appCursorKeys    bool
	bracketedPaste   bool
	mouseMode        MouseTrackingMode
	mouseSGR         bool
	mainBuf          *savedScreenBuffer
	title            string
	state            vtState
	csiBuf           strings.Builder
	oscBuf           strings.Builder
	utf8Pending      []byte
}

func NewScreen(cols, rows int) *Screen {
	cols, rows = protocol.ClampTerminalSize(cols, rows)
	s := &Screen{
		cols:          cols,
		rows:          rows,
		maxScrollback: defaultMaxScrollback,
	}
	s.resetGrid()
	return s
}

func (s *Screen) resetGrid() {
	s.grid = makeBlankGrid(s.cols, s.rows)
	s.styleGrid = makeBlankStyleGrid(s.cols, s.rows)
	s.curRow = 0
	s.curCol = 0
	s.curStyle = CellStyle{}
	s.savedRow = 0
	s.savedCol = 0
	s.savedStyle = CellStyle{}
	s.scrollTop = 0
	s.scrollBottom = s.rows - 1
	s.altScreen = false
	s.appCursorKeys = false
	s.bracketedPaste = false
	s.mouseMode = MouseModeNone
	s.mouseSGR = false
	s.mainBuf = nil
}

func makeBlankGrid(cols, rows int) [][]rune {
	g := make([][]rune, rows)
	for r := 0; r < rows; r++ {
		g[r] = makeBlankRow(cols)
	}
	return g
}

func makeBlankRow(cols int) []rune {
	row := make([]rune, cols)
	for i := range row {
		row[i] = ' '
	}
	return row
}

func resizeGrid(src [][]rune, cols, rows int) [][]rune {
	next := make([][]rune, rows)
	for r := 0; r < rows; r++ {
		next[r] = makeBlankRow(cols)
		if r < len(src) {
			copy(next[r], src[r])
			if cols > 0 && len(src[r]) > cols && src[r][cols] == wideContinuation {
				next[r][cols-1] = ' '
			}
		}
	}
	return next
}

func (s *Screen) Resize(cols, rows int) {
	cols, rows = protocol.ClampTerminalSize(cols, rows)
	s.mu.Lock()
	defer s.mu.Unlock()
	if cols == s.cols && rows == s.rows {
		return
	}
	s.grid = resizeGrid(s.grid, cols, rows)
	s.styleGrid = resizeStyleGrid(s.styleGrid, cols, rows)
	if s.mainBuf != nil {
		s.mainBuf.grid = resizeGrid(s.mainBuf.grid, cols, rows)
		s.mainBuf.styleGrid = resizeStyleGrid(s.mainBuf.styleGrid, cols, rows)
		s.mainBuf.curRow = clampPos(s.mainBuf.curRow, rows)
		s.mainBuf.curCol = clampPos(s.mainBuf.curCol, cols)
		s.mainBuf.savedRow = clampPos(s.mainBuf.savedRow, rows)
		s.mainBuf.savedCol = clampPos(s.mainBuf.savedCol, cols)
		s.mainBuf.scrollTop = 0
		s.mainBuf.scrollBottom = rows - 1
	}
	s.cols = cols
	s.rows = rows
	s.scrollTop = 0
	s.scrollBottom = rows - 1
	s.curRow = clampPos(s.curRow, rows)
	s.curCol = clampPos(s.curCol, cols)
	s.savedRow = clampPos(s.savedRow, rows)
	s.savedCol = clampPos(s.savedCol, cols)
}

// AltScreen reports whether the terminal is currently displaying the alternate
// screen buffer (used by full-screen TUIs).
func (s *Screen) AltScreen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.altScreen
}

// ApplicationCursorKeys reports whether DECCKM (\x1b[?1h / \x1b[?1l) is
// currently enabled so arrow keys should encode as SS3 (\x1bOA..\x1bOD)
// instead of CSI (\x1b[A..\x1b[D).
func (s *Screen) ApplicationCursorKeys() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appCursorKeys
}

// BracketedPaste reports whether DEC private mode 2004 (\x1b[?2004h / \x1b[?2004l)
// is currently enabled by the remote shell or TUI.
func (s *Screen) BracketedPaste() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bracketedPaste
}

// MouseMode returns the currently active VT/xterm mouse tracking mode (?9/?1000/?1002/?1003).
func (s *Screen) MouseMode() MouseTrackingMode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mouseMode
}

// SGRMouse reports whether SGR extended mouse coordinates (?1006) are enabled.
func (s *Screen) SGRMouse() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mouseSGR
}

// GridSize returns the active terminal viewport dimensions in columns and rows.
func (s *Screen) GridSize() (cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cols, s.rows
}

// ScrollbackLen returns the number of scrollback lines preceding the live viewport
// in Snapshot/StyledSnapshot (0 while in alternate screen buffer).
func (s *Screen) ScrollbackLen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.altScreen {
		return 0
	}
	return len(s.scrollback)
}

func (s *Screen) Write(raw []byte) {
	if len(raw) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	buf := raw
	if len(s.utf8Pending) > 0 {
		buf = append(s.utf8Pending, raw...)
		s.utf8Pending = nil
	}
	for len(buf) > 0 {
		if buf[0] < utf8.RuneSelf {
			s.feedRune(rune(buf[0]))
			buf = buf[1:]
			continue
		}
		if !utf8.FullRune(buf) && len(buf) < utf8.UTFMax {
			s.utf8Pending = append([]byte(nil), buf...)
			break
		}
		r, size := utf8.DecodeRune(buf)
		s.feedRune(r)
		buf = buf[size:]
	}
}

func (s *Screen) feedRune(r rune) {
	switch s.state {
	case vtNormal:
		s.handleNormal(r)
	case vtEsc:
		s.handleEsc(r)
	case vtCharset:
		// Consume single charset designator byte (e.g. 'B' in ESC ( B).
		s.state = vtNormal
	case vtCSI:
		s.handleCSI(r)
	case vtOSC:
		if r == '\x07' {
			s.commitOSC()
			s.state = vtNormal
		} else if r == '\x1b' {
			s.state = vtOSCEsc
		} else if s.oscBuf.Len() < 512 {
			s.oscBuf.WriteRune(r)
		}
	case vtOSCEsc:
		if r == '\\' {
			s.commitOSC()
		}
		s.state = vtNormal
	case vtString:
		// Consume DCS/APC/PM/SOS control strings silently until ST (ESC \).
		if r == '\x1b' {
			s.state = vtStringEsc
		} else if r == '\x07' {
			s.state = vtNormal
		}
	case vtStringEsc:
		if r == '\\' {
			s.state = vtNormal
		} else if r != '\x1b' {
			s.state = vtString
		}
	}
}

func (s *Screen) handleNormal(r rune) {
	switch r {
	case '\x1b':
		s.state = vtEsc
	case '\r':
		s.curCol = 0
	case '\n', '\v', '\f':
		s.lineFeed()
	case '\b':
		if s.curCol >= s.cols {
			s.curCol = s.cols - 1
		}
		if s.curCol > 0 {
			s.curCol--
		}
	case '\t':
		next := ((s.curCol / 8) + 1) * 8
		if next >= s.cols {
			next = s.cols - 1
		}
		s.curCol = next
	case '\x00', '\x07', '\x0e', '\x0f':
		// ignore NUL, BEL, SO/SI
	default:
		if r < 0x20 || r == 0x7f {
			return
		}
		w := runeDisplayWidth(r)
		if w == 0 {
			return
		}
		if w == 2 && s.cols >= 2 {
			if s.curCol >= s.cols-1 {
				if s.curCol == s.cols-1 {
					clearWideBoundary(s.grid[s.curRow], s.styleGrid[s.curRow], s.curCol)
					s.grid[s.curRow][s.curCol] = ' '
					s.styleGrid[s.curRow][s.curCol] = CellStyle{}
				}
				s.curCol = 0
				s.lineFeed()
			}
			row := s.grid[s.curRow]
			srow := s.styleGrid[s.curRow]
			clearWideBoundary(row, srow, s.curCol)
			clearWideBoundary(row, srow, s.curCol+1)
			row[s.curCol] = r
			row[s.curCol+1] = wideContinuation
			srow[s.curCol] = s.curStyle
			srow[s.curCol+1] = s.curStyle
			s.curCol += 2
			return
		}
		if s.curCol >= s.cols {
			s.curCol = 0
			s.lineFeed()
		}
		row := s.grid[s.curRow]
		srow := s.styleGrid[s.curRow]
		clearWideBoundary(row, srow, s.curCol)
		row[s.curCol] = r
		srow[s.curCol] = s.curStyle
		s.curCol++
	}
}

func (s *Screen) handleEsc(r rune) {
	switch r {
	case '[':
		s.csiBuf.Reset()
		s.state = vtCSI
	case ']':
		s.oscBuf.Reset()
		s.state = vtOSC
	case 'P', '_', '^', 'X':
		// DCS, APC, PM, SOS strings terminated by ST (ESC \).
		s.state = vtString
	case '7':
		s.savedRow, s.savedCol, s.savedStyle = s.curRow, s.curCol, s.curStyle
		s.state = vtNormal
	case '8':
		s.curRow, s.curCol = clampPos(s.savedRow, s.rows), clampPos(s.savedCol, s.cols)
		s.curStyle = s.savedStyle
		s.state = vtNormal
	case 'D':
		// IND (Index): move down one line, scrolling within region if at bottom.
		s.lineFeed()
		s.state = vtNormal
	case 'E':
		// NEL (Next Line).
		s.curCol = 0
		s.lineFeed()
		s.state = vtNormal
	case 'M':
		// RI (Reverse Index): move up one line, scrolling region down if at top.
		s.reverseIndex()
		s.state = vtNormal
	case 'c':
		s.resetGrid()
		s.state = vtNormal
	case '(', ')', '*', '+':
		// Charset designation (G0-G3); consume the following designator byte.
		s.state = vtCharset
	default:
		s.state = vtNormal
	}
}

func (s *Screen) handleCSI(r rune) {
	if r >= 0x40 && r <= 0x7e {
		s.dispatchCSI(s.csiBuf.String(), r)
		s.csiBuf.Reset()
		s.state = vtNormal
		return
	}
	if s.csiBuf.Len() < 256 {
		s.csiBuf.WriteRune(r)
	}
}

func (s *Screen) dispatchCSI(rawParams string, cmd rune) {
	if strings.HasPrefix(rawParams, "?") {
		s.dispatchDECPrivateMode(rawParams[1:], cmd)
		return
	}
	if strings.HasPrefix(rawParams, ">") || strings.HasPrefix(rawParams, "=") || strings.HasPrefix(rawParams, "<") {
		return
	}
	// Ignore CSI sequences carrying intermediate bytes (e.g. DECSCUSR "2 q").
	if strings.ContainsAny(rawParams, " !\"#$%&'()*+,-./") {
		return
	}
	if cmd == 'm' {
		s.applySGR(rawParams)
		return
	}
	params := parseCSIParams(rawParams)
	arg := func(idx, def int) int {
		if idx < len(params) && params[idx] > 0 {
			return params[idx]
		}
		return def
	}
	switch cmd {
	case 'A':
		s.curRow = clampPos(s.curRow-arg(0, 1), s.rows)
	case 'B':
		s.curRow = clampPos(s.curRow+arg(0, 1), s.rows)
	case 'C':
		s.curCol = clampPos(s.curCol+arg(0, 1), s.cols)
	case 'D':
		s.curCol = clampPos(s.curCol-arg(0, 1), s.cols)
	case 'E':
		s.curRow = clampPos(s.curRow+arg(0, 1), s.rows)
		s.curCol = 0
	case 'F':
		s.curRow = clampPos(s.curRow-arg(0, 1), s.rows)
		s.curCol = 0
	case 'G':
		s.curCol = clampPos(arg(0, 1)-1, s.cols)
	case 'd':
		s.curRow = clampPos(arg(0, 1)-1, s.rows)
	case 'e':
		s.curRow = clampPos(s.curRow+arg(0, 1), s.rows)
	case 'H', 'f':
		row := arg(0, 1) - 1
		col := arg(1, 1) - 1
		s.curRow = clampPos(row, s.rows)
		s.curCol = clampPos(col, s.cols)
	case 'J':
		mode := 0
		if len(params) > 0 {
			mode = params[0]
		}
		s.eraseDisplay(mode)
	case 'K':
		mode := 0
		if len(params) > 0 {
			mode = params[0]
		}
		s.eraseLine(mode)
	case 'L':
		s.insertLines(arg(0, 1))
	case 'M':
		s.deleteLines(arg(0, 1))
	case '@':
		s.insertChars(arg(0, 1))
	case 'P':
		s.deleteChars(arg(0, 1))
	case 'X':
		s.eraseChars(arg(0, 1))
	case 'S':
		s.scrollRegionUp(arg(0, 1))
	case 'T':
		s.scrollRegionDown(arg(0, 1))
	case 'r':
		s.setScrollRegion(params)
	case 's':
		s.savedRow, s.savedCol = s.curRow, s.curCol
	case 'u':
		s.curRow, s.curCol = clampPos(s.savedRow, s.rows), clampPos(s.savedCol, s.cols)
	}
}

func (s *Screen) dispatchDECPrivateMode(rawParams string, cmd rune) {
	if cmd != 'h' && cmd != 'l' {
		return
	}
	enable := cmd == 'h'
	params := parseCSIParams(rawParams)
	for _, mode := range params {
		switch mode {
		case 1:
			s.appCursorKeys = enable
		case 9:
			if enable {
				s.mouseMode = MouseModeX10
			} else if s.mouseMode == MouseModeX10 {
				s.mouseMode = MouseModeNone
			}
		case 1000:
			if enable {
				s.mouseMode = MouseModeNormal
			} else if s.mouseMode == MouseModeNormal {
				s.mouseMode = MouseModeNone
			}
		case 1002:
			if enable {
				s.mouseMode = MouseModeButton
			} else if s.mouseMode == MouseModeButton {
				s.mouseMode = MouseModeNone
			}
		case 1003:
			if enable {
				s.mouseMode = MouseModeAny
			} else if s.mouseMode == MouseModeAny {
				s.mouseMode = MouseModeNone
			}
		case 1006:
			s.mouseSGR = enable
		case 2004:
			s.bracketedPaste = enable
		case 1049:
			if enable {
				s.enterAltScreen(true, true)
			} else {
				s.leaveAltScreen(true)
			}
		case 1047:
			if enable {
				s.enterAltScreen(false, true)
			} else {
				s.leaveAltScreen(false)
			}
		case 47:
			if enable {
				s.enterAltScreen(false, false)
			} else {
				s.leaveAltScreen(false)
			}
		}
	}
}

func (s *Screen) enterAltScreen(saveCursor, clearAlt bool) {
	if saveCursor {
		s.savedRow, s.savedCol, s.savedStyle = s.curRow, s.curCol, s.curStyle
	}
	if s.altScreen {
		if clearAlt {
			s.grid = makeBlankGrid(s.cols, s.rows)
			s.styleGrid = makeBlankStyleGrid(s.cols, s.rows)
			s.scrollTop = 0
			s.scrollBottom = s.rows - 1
			if saveCursor {
				s.curRow = 0
				s.curCol = 0
			}
		}
		return
	}
	s.mainBuf = &savedScreenBuffer{
		grid:         s.grid,
		styleGrid:    s.styleGrid,
		curRow:       s.curRow,
		curCol:       s.curCol,
		savedRow:     s.savedRow,
		savedCol:     s.savedCol,
		savedStyle:   s.savedStyle,
		scrollTop:    s.scrollTop,
		scrollBottom: s.scrollBottom,
	}
	s.altScreen = true
	s.grid = makeBlankGrid(s.cols, s.rows)
	s.styleGrid = makeBlankStyleGrid(s.cols, s.rows)
	s.scrollTop = 0
	s.scrollBottom = s.rows - 1
	if saveCursor {
		s.curRow = 0
		s.curCol = 0
		s.savedRow = 0
		s.savedCol = 0
	}
}

func (s *Screen) leaveAltScreen(restoreCursor bool) {
	if !s.altScreen {
		return
	}
	if s.mainBuf != nil {
		s.grid = s.mainBuf.grid
		s.styleGrid = s.mainBuf.styleGrid
		s.scrollTop = s.mainBuf.scrollTop
		s.scrollBottom = s.mainBuf.scrollBottom
		s.savedRow = s.mainBuf.savedRow
		s.savedCol = s.mainBuf.savedCol
		s.savedStyle = s.mainBuf.savedStyle
		if restoreCursor {
			s.curRow = clampPos(s.mainBuf.savedRow, s.rows)
			s.curCol = clampPos(s.mainBuf.savedCol, s.cols)
			s.curStyle = s.mainBuf.savedStyle
		} else {
			s.curRow = clampPos(s.curRow, s.rows)
			s.curCol = clampPos(s.curCol, s.cols)
		}
	}
	s.altScreen = false
	s.mainBuf = nil
}

func (s *Screen) setScrollRegion(params []int) {
	top := 0
	bottom := s.rows - 1
	if len(params) >= 1 && params[0] > 0 {
		top = params[0] - 1
	}
	if len(params) >= 2 && params[1] > 0 {
		bottom = params[1] - 1
	}
	top = clampPos(top, s.rows)
	bottom = clampPos(bottom, s.rows)
	if top < bottom {
		s.scrollTop = top
		s.scrollBottom = bottom
	} else {
		s.scrollTop = 0
		s.scrollBottom = s.rows - 1
	}
	s.curRow = 0
	s.curCol = 0
}

func (s *Screen) eraseDisplay(mode int) {
	switch mode {
	case 0:
		s.eraseLine(0)
		for r := s.curRow + 1; r < s.rows; r++ {
			s.grid[r] = makeBlankRow(s.cols)
			s.styleGrid[r] = make([]CellStyle, s.cols)
		}
	case 1:
		for r := 0; r < s.curRow; r++ {
			s.grid[r] = makeBlankRow(s.cols)
			s.styleGrid[r] = make([]CellStyle, s.cols)
		}
		s.eraseLine(1)
	case 2, 3:
		for r := 0; r < s.rows; r++ {
			s.grid[r] = makeBlankRow(s.cols)
			s.styleGrid[r] = make([]CellStyle, s.cols)
		}
		if mode == 3 && !s.altScreen {
			s.scrollback = nil
			s.scrollbackStyled = nil
		}
	}
}

func (s *Screen) eraseLine(mode int) {
	row := s.grid[s.curRow]
	srow := s.styleGrid[s.curRow]
	switch mode {
	case 0:
		if s.curCol < s.cols {
			clearWideBoundary(row, srow, s.curCol)
		}
		for c := s.curCol; c < s.cols; c++ {
			row[c] = ' '
			srow[c] = CellStyle{}
		}
	case 1:
		if s.curCol < s.cols {
			clearWideBoundary(row, srow, s.curCol)
		}
		for c := 0; c <= s.curCol && c < s.cols; c++ {
			row[c] = ' '
			srow[c] = CellStyle{}
		}
	case 2:
		s.grid[s.curRow] = makeBlankRow(s.cols)
		s.styleGrid[s.curRow] = make([]CellStyle, s.cols)
	}
}

func (s *Screen) insertLines(n int) {
	if n <= 0 || s.curRow < s.scrollTop || s.curRow > s.scrollBottom {
		return
	}
	limit := s.scrollBottom - s.curRow + 1
	if n > limit {
		n = limit
	}
	for r := s.scrollBottom; r >= s.curRow+n; r-- {
		s.grid[r] = s.grid[r-n]
		s.styleGrid[r] = s.styleGrid[r-n]
	}
	for r := s.curRow; r < s.curRow+n; r++ {
		s.grid[r] = makeBlankRow(s.cols)
		s.styleGrid[r] = make([]CellStyle, s.cols)
	}
}

func (s *Screen) deleteLines(n int) {
	if n <= 0 || s.curRow < s.scrollTop || s.curRow > s.scrollBottom {
		return
	}
	limit := s.scrollBottom - s.curRow + 1
	if n > limit {
		n = limit
	}
	for r := s.curRow; r <= s.scrollBottom-n; r++ {
		s.grid[r] = s.grid[r+n]
		s.styleGrid[r] = s.styleGrid[r+n]
	}
	for r := s.scrollBottom - n + 1; r <= s.scrollBottom; r++ {
		s.grid[r] = makeBlankRow(s.cols)
		s.styleGrid[r] = make([]CellStyle, s.cols)
	}
}

func (s *Screen) insertChars(n int) {
	if n <= 0 {
		return
	}
	col := clampPos(s.curCol, s.cols)
	row := s.grid[s.curRow]
	srow := s.styleGrid[s.curRow]
	if n > s.cols-col {
		n = s.cols - col
	}
	clearWideBoundary(row, srow, col)
	if s.cols-n < s.cols {
		clearWideBoundary(row, srow, s.cols-n)
	}
	copy(row[col+n:], row[col:s.cols-n])
	copy(srow[col+n:], srow[col:s.cols-n])
	for c := col; c < col+n; c++ {
		row[c] = ' '
		srow[c] = CellStyle{}
	}
	if s.cols > 0 && runeDisplayWidth(row[s.cols-1]) == 2 {
		row[s.cols-1] = ' '
		srow[s.cols-1] = CellStyle{}
	}
}

func (s *Screen) deleteChars(n int) {
	if n <= 0 {
		return
	}
	col := clampPos(s.curCol, s.cols)
	row := s.grid[s.curRow]
	srow := s.styleGrid[s.curRow]
	if n > s.cols-col {
		n = s.cols - col
	}
	clearWideBoundary(row, srow, col)
	if col+n < s.cols {
		clearWideBoundary(row, srow, col+n)
	}
	copy(row[col:], row[col+n:])
	copy(srow[col:], srow[col+n:])
	for c := s.cols - n; c < s.cols; c++ {
		row[c] = ' '
		srow[c] = CellStyle{}
	}
}

func (s *Screen) eraseChars(n int) {
	if n <= 0 {
		return
	}
	col := clampPos(s.curCol, s.cols)
	row := s.grid[s.curRow]
	srow := s.styleGrid[s.curRow]
	if n > s.cols-col {
		n = s.cols - col
	}
	clearWideBoundary(row, srow, col)
	if col+n-1 < s.cols {
		clearWideBoundary(row, srow, col+n-1)
	}
	for c := col; c < col+n; c++ {
		row[c] = ' '
		srow[c] = CellStyle{}
	}
}

func (s *Screen) lineFeed() {
	if s.curRow == s.scrollBottom {
		s.scrollRegionUp(1)
		return
	}
	if s.curRow+1 < s.rows {
		s.curRow++
	}
}

func (s *Screen) reverseIndex() {
	if s.curRow == s.scrollTop {
		s.scrollRegionDown(1)
		return
	}
	if s.curRow > 0 {
		s.curRow--
	}
}

func (s *Screen) scrollRegionUp(n int) {
	if n <= 0 {
		return
	}
	regionRows := s.scrollBottom - s.scrollTop + 1
	if n > regionRows {
		n = regionRows
	}
	recordScrollback := !s.altScreen && s.scrollTop == 0 && s.scrollBottom == s.rows-1
	for i := 0; i < n; i++ {
		if recordScrollback {
			top := trimRow(s.grid[0])
			s.scrollback = append(s.scrollback, top)
			s.scrollbackStyled = append(s.scrollbackStyled, buildStyledRow(s.grid[0], s.styleGrid[0]))
		}
		copy(s.grid[s.scrollTop:s.scrollBottom], s.grid[s.scrollTop+1:s.scrollBottom+1])
		s.grid[s.scrollBottom] = makeBlankRow(s.cols)
		copy(s.styleGrid[s.scrollTop:s.scrollBottom], s.styleGrid[s.scrollTop+1:s.scrollBottom+1])
		s.styleGrid[s.scrollBottom] = make([]CellStyle, s.cols)
	}
	if recordScrollback && len(s.scrollback) > s.maxScrollback {
		drop := len(s.scrollback) - s.maxScrollback
		copy(s.scrollback, s.scrollback[drop:])
		clear(s.scrollback[s.maxScrollback:])
		s.scrollback = s.scrollback[:s.maxScrollback]
		if len(s.scrollbackStyled) > s.maxScrollback {
			sDrop := len(s.scrollbackStyled) - s.maxScrollback
			copy(s.scrollbackStyled, s.scrollbackStyled[sDrop:])
			clear(s.scrollbackStyled[s.maxScrollback:])
			s.scrollbackStyled = s.scrollbackStyled[:s.maxScrollback]
		}
	}
}

func (s *Screen) scrollRegionDown(n int) {
	if n <= 0 {
		return
	}
	regionRows := s.scrollBottom - s.scrollTop + 1
	if n > regionRows {
		n = regionRows
	}
	for i := 0; i < n; i++ {
		copy(s.grid[s.scrollTop+1:s.scrollBottom+1], s.grid[s.scrollTop:s.scrollBottom])
		s.grid[s.scrollTop] = makeBlankRow(s.cols)
		copy(s.styleGrid[s.scrollTop+1:s.scrollBottom+1], s.styleGrid[s.scrollTop:s.scrollBottom])
		s.styleGrid[s.scrollTop] = make([]CellStyle, s.cols)
	}
}

func (s *Screen) commitOSC() {
	raw := s.oscBuf.String()
	s.oscBuf.Reset()
	code, text, ok := strings.Cut(raw, ";")
	if !ok {
		return
	}
	if code == "0" || code == "2" {
		s.title = strings.TrimSpace(text)
	}
}

func (s *Screen) Snapshot() (lines []string, curRow, curCol, cols, rows int, title string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lastNonEmpty := s.curRow
	for r := s.rows - 1; r > lastNonEmpty; r-- {
		if trimRow(s.grid[r]) != "" {
			lastNonEmpty = r
			break
		}
	}
	if s.altScreen {
		out := make([]string, 0, lastNonEmpty+1)
		for r := 0; r <= lastNonEmpty; r++ {
			out = append(out, trimRow(s.grid[r]))
		}
		return out, s.curRow, s.curCol, s.cols, s.rows, s.title
	}
	out := make([]string, 0, len(s.scrollback)+lastNonEmpty+1)
	out = append(out, s.scrollback...)
	for r := 0; r <= lastNonEmpty; r++ {
		out = append(out, trimRow(s.grid[r]))
	}
	return out, len(s.scrollback) + s.curRow, s.curCol, s.cols, s.rows, s.title
}

// StyledSnapshot returns both SGR-styled spans and plain text lines along with
// cursor and viewport dimensions.
func (s *Screen) StyledSnapshot() (styled []StyledLine, plain []string, curRow, curCol, cols, rows int, title string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lastNonEmpty := s.curRow
	for r := s.rows - 1; r > lastNonEmpty; r-- {
		if trimRow(s.grid[r]) != "" || hasStyledContent(s.styleGrid[r]) {
			lastNonEmpty = r
			break
		}
	}
	if s.altScreen {
		styled = make([]StyledLine, 0, lastNonEmpty+1)
		plain = make([]string, 0, lastNonEmpty+1)
		for r := 0; r <= lastNonEmpty; r++ {
			styled = append(styled, buildStyledRow(s.grid[r], s.styleGrid[r]))
			plain = append(plain, trimRow(s.grid[r]))
		}
		return styled, plain, s.curRow, s.curCol, s.cols, s.rows, s.title
	}
	styled = make([]StyledLine, 0, len(s.scrollbackStyled)+lastNonEmpty+1)
	for _, sl := range s.scrollbackStyled {
		styled = append(styled, cloneStyledLine(sl))
	}
	plain = make([]string, 0, len(s.scrollback)+lastNonEmpty+1)
	plain = append(plain, s.scrollback...)
	for r := 0; r <= lastNonEmpty; r++ {
		styled = append(styled, buildStyledRow(s.grid[r], s.styleGrid[r]))
		plain = append(plain, trimRow(s.grid[r]))
	}
	return styled, plain, len(s.scrollback) + s.curRow, s.curCol, s.cols, s.rows, s.title
}

func hasStyledContent(styles []CellStyle) bool {
	for _, st := range styles {
		if st.BG.Kind != ColorDefault || st.Attr&AttrInverse != 0 {
			return true
		}
	}
	return false
}

func (s *Screen) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scrollback = nil
	s.scrollbackStyled = nil
	s.resetGrid()
}

func parseCSIParams(raw string) []int {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ";")
	out := make([]int, len(parts))
	for i, part := range parts {
		if part == "" {
			continue
		}
		if n, err := strconv.Atoi(part); err == nil && n >= 0 {
			out[i] = n
		}
	}
	return out
}

func clampPos(v, limit int) int {
	if v < 0 {
		return 0
	}
	if v >= limit {
		return limit - 1
	}
	return v
}

func clearWideBoundary(row []rune, srow []CellStyle, col int) {
	if col < 0 || col >= len(row) {
		return
	}
	if row[col] == wideContinuation {
		row[col] = ' '
		if col < len(srow) {
			srow[col] = CellStyle{}
		}
		if col > 0 {
			row[col-1] = ' '
			if col-1 < len(srow) {
				srow[col-1] = CellStyle{}
			}
		}
		return
	}
	if col+1 < len(row) && row[col+1] == wideContinuation {
		row[col] = ' '
		row[col+1] = ' '
		if col < len(srow) {
			srow[col] = CellStyle{}
		}
		if col+1 < len(srow) {
			srow[col+1] = CellStyle{}
		}
	}
}

// RuneDisplayWidth returns the monospace terminal cell width (0, 1, or 2) for r.
func RuneDisplayWidth(r rune) int {
	return runeDisplayWidth(r)
}

// runeDisplayWidth returns the monospace terminal cell width (0, 1, or 2) for r,
// covering East Asian Wide/Fullwidth ranges (UAX #11) and wide emoji without
// marking box-drawing or narrow TUI symbols as double-width.
func runeDisplayWidth(r rune) int {
	if r < 0x20 || r == 0x7f {
		return 0
	}
	if r < 0x0300 {
		return 1
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
		return 0
	}
	switch {
	case r == 0x200B || r == 0x200C || r == 0x200D || r == 0xFEFF || (r >= 0xFE00 && r <= 0xFE0F):
		return 0
	case (r >= 0x1100 && r <= 0x115F) ||
		r == 0x2329 || r == 0x232A ||
		(r >= 0x2E80 && r <= 0x303E) ||
		(r >= 0x3040 && r <= 0x33FF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0xA000 && r <= 0xA4CF) ||
		(r >= 0xA960 && r <= 0xA97C) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE19) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF01 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x1B000 && r <= 0x1B12F) ||
		(r >= 0x1B150 && r <= 0x1B167) ||
		(r >= 0x20000 && r <= 0x2FFFD) ||
		(r >= 0x30000 && r <= 0x3FFFD):
		return 2
	case (r >= 0x231A && r <= 0x231B) ||
		(r >= 0x23E9 && r <= 0x23EC) ||
		r == 0x23F0 || r == 0x23F3 ||
		(r >= 0x25FD && r <= 0x25FE) ||
		(r >= 0x2614 && r <= 0x2615) ||
		(r >= 0x2648 && r <= 0x2653) ||
		r == 0x267F || r == 0x2693 || r == 0x26A1 ||
		(r >= 0x26AA && r <= 0x26AB) ||
		(r >= 0x26BD && r <= 0x26BE) ||
		(r >= 0x26C4 && r <= 0x26C5) ||
		r == 0x26CE || r == 0x26D4 || r == 0x26EA ||
		(r >= 0x26F2 && r <= 0x26F3) ||
		r == 0x26F5 || r == 0x26FA || r == 0x26FD ||
		r == 0x2705 || (r >= 0x270A && r <= 0x270B) ||
		r == 0x2728 || r == 0x274C || r == 0x274E ||
		(r >= 0x2753 && r <= 0x2755) || r == 0x2757 ||
		(r >= 0x2795 && r <= 0x2797) || r == 0x27B0 || r == 0x27BF ||
		(r >= 0x2B1B && r <= 0x2B1C) || r == 0x2B50 || r == 0x2B55 ||
		(r >= 0x1F300 && r <= 0x1F64F) ||
		(r >= 0x1F680 && r <= 0x1F6FF) ||
		(r >= 0x1F900 && r <= 0x1F9FF) ||
		(r >= 0x1FA70 && r <= 0x1FAFF):
		return 2
	default:
		return 1
	}
}

func trimRow(row []rune) string {
	end := len(row)
	for end > 0 && row[end-1] == ' ' {
		end--
	}
	if end == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(end)
	for i := 0; i < end; i++ {
		if row[i] == wideContinuation {
			continue
		}
		b.WriteRune(row[i])
	}
	return b.String()
}
