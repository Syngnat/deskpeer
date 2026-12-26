package uiauto

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode"

	"syngnat.top/deskpeer/internal/protocol"
)

const (
	DefaultMaxDepth = 6
	MaxAllowedDepth = 16
	DefaultMaxNodes = 120
	MaxAllowedNodes = 500
)

var (
	ErrUnsupported                   = errors.New("UI automation is not supported on this host")
	ErrWindowNotFound                = errors.New("matching window not found")
	ErrInteractiveDesktopUnavailable = errors.New("interactive desktop is unavailable in non-interactive service context")
)

// TreeOptions configures host UI control-tree inspection.
type TreeOptions struct {
	WindowID        string
	WindowQuery     string
	MaxDepth        int
	MaxNodes        int
	InteractiveOnly bool
}

// NormalizeTreeOptions clamps zero or out-of-range tree bounds to safe defaults.
func NormalizeTreeOptions(opts TreeOptions) TreeOptions {
	opts.WindowID = strings.TrimSpace(opts.WindowID)
	opts.WindowQuery = strings.TrimSpace(opts.WindowQuery)
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = DefaultMaxDepth
	} else if opts.MaxDepth > MaxAllowedDepth {
		opts.MaxDepth = MaxAllowedDepth
	}
	if opts.MaxNodes <= 0 {
		opts.MaxNodes = DefaultMaxNodes
	} else if opts.MaxNodes > MaxAllowedNodes {
		opts.MaxNodes = MaxAllowedNodes
	}
	return opts
}

// ListWindows enumerates visible top-level OS windows on the active host desktop.
func ListWindows(ctx context.Context) ([]protocol.UIWindowInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return listWindowsOS(ctx)
}

// FocusWindow brings a matching top-level window to the foreground (restoring
// it first if minimized) by exact window ID or case-insensitive title/app query.
func FocusWindow(ctx context.Context, windowID, query string) (protocol.UIWindowInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	windowID = strings.TrimSpace(windowID)
	query = strings.TrimSpace(query)
	if windowID == "" && query == "" {
		return protocol.UIWindowInfo{}, errors.New("window_id or window_query is required")
	}
	return focusWindowOS(ctx, windowID, query)
}

// InspectTree builds a bounded accessibility / control tree of UI elements on
// the active host desktop, optionally scoped to a target window.
func InspectTree(ctx context.Context, opts TreeOptions) ([]protocol.UITreeNode, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return inspectTreeOS(ctx, NormalizeTreeOptions(opts))
}

// CursorPosition returns the current global desktop cursor pixel coordinates.
func CursorPosition() (x, y int, ok bool) {
	return cursorPositionOS()
}

// CenterOfRect returns the integer center point of a rectangle.
func CenterOfRect(x, y, w, h int) (int, int) {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return x + w/2, y + h/2
}

// TruncateRunes strips control characters (collapsing whitespace runs to single
// spaces) and caps the string to maxRunes Unicode code points.
func TruncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || s == "" {
		return ""
	}
	var b strings.Builder
	count := 0
	lastSpace := true
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			if !lastSpace && count < maxRunes {
				b.WriteByte(' ')
				count++
				lastSpace = true
			}
			continue
		}
		if count >= maxRunes {
			break
		}
		b.WriteRune(r)
		count++
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}

// SanitizeWindow normalizes text fields on a UIWindowInfo.
func SanitizeWindow(w protocol.UIWindowInfo) protocol.UIWindowInfo {
	w.ID = TruncateRunes(w.ID, 64)
	w.Title = TruncateRunes(w.Title, 256)
	w.App = TruncateRunes(w.App, 128)
	return w
}

// SanitizeNode computes CenterX/CenterY and caps string field lengths so
// individual nodes remain compact on SCTP DataChannels.
func SanitizeNode(n protocol.UITreeNode) protocol.UITreeNode {
	n.ID = TruncateRunes(n.ID, 64)
	n.Role = TruncateRunes(n.Role, 32)
	if n.Role == "" {
		n.Role = "control"
	}
	n.Name = TruncateRunes(n.Name, 200)
	n.Value = TruncateRunes(n.Value, 300)
	n.CenterX, n.CenterY = CenterOfRect(n.X, n.Y, n.Width, n.Height)
	return n
}

// NormalizeWindowID parses hex ("0x1a2b") or decimal ("6699") window handles
// so callers can match IDs regardless of hex case or leading zeros.
func NormalizeWindowID(raw string) (uint64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		v, err := strconv.ParseUint(s[2:], 16, 64)
		return v, err == nil && v != 0
	}
	if v, err := strconv.ParseUint(s, 10, 64); err == nil && v != 0 {
		return v, true
	}
	if v, err := strconv.ParseUint(s, 16, 64); err == nil && v != 0 {
		return v, true
	}
	return 0, false
}

func windowIDMatches(candidateID, targetID string) bool {
	c := strings.TrimSpace(candidateID)
	t := strings.TrimSpace(targetID)
	if c == "" || t == "" {
		return false
	}
	if strings.EqualFold(c, t) {
		return true
	}
	cn, cok := NormalizeWindowID(c)
	tn, tok := NormalizeWindowID(t)
	return cok && tok && cn == tn
}

// MatchWindow selects the best matching window by ID or case-insensitive title/app query.
func MatchWindow(windows []protocol.UIWindowInfo, windowID, query string) (protocol.UIWindowInfo, bool) {
	matches := FilterWindows(windows, windowID, query)
	if len(matches) == 0 {
		return protocol.UIWindowInfo{}, false
	}
	return matches[0], true
}

// FilterWindows returns windows matching windowID (if non-empty) or ranked by query.
func FilterWindows(windows []protocol.UIWindowInfo, windowID, query string) []protocol.UIWindowInfo {
	id := strings.TrimSpace(windowID)
	q := strings.ToLower(strings.TrimSpace(query))
	if id != "" {
		var out []protocol.UIWindowInfo
		for _, w := range windows {
			if windowIDMatches(w.ID, id) {
				out = append(out, w)
			}
		}
		return out
	}
	if q == "" {
		return append([]protocol.UIWindowInfo(nil), windows...)
	}

	var exact, prefix, substr []protocol.UIWindowInfo
	for _, w := range windows {
		titleLower := strings.ToLower(strings.TrimSpace(w.Title))
		appLower := strings.ToLower(strings.TrimSpace(w.App))
		appStem := strings.TrimSuffix(appLower, ".exe")
		switch {
		case titleLower == q || appLower == q || appStem == q:
			exact = append(exact, w)
		case strings.HasPrefix(titleLower, q) || strings.HasPrefix(appLower, q):
			prefix = append(prefix, w)
		case strings.Contains(titleLower, q) || strings.Contains(appLower, q) || strings.Contains(titleLower+" "+appLower, q):
			substr = append(substr, w)
		}
	}
	out := make([]protocol.UIWindowInfo, 0, len(exact)+len(prefix)+len(substr))
	out = append(out, exact...)
	out = append(out, prefix...)
	out = append(out, substr...)
	return out
}

// IsInteractiveRole reports whether a normalized role represents a user-actionable control.
func IsInteractiveRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "button", "edit", "textfield", "textarea", "checkbox", "radiobutton",
		"combobox", "listbox", "list", "listitem", "menuitem", "menu", "menubar",
		"tab", "tabitem", "tree", "treeitem", "table", "row", "cell", "link",
		"slider", "spinbutton", "scrollbar", "toolbar", "switch", "searchbox",
		"datepicker", "document", "terminal", "canvas":
		return true
	default:
		return false
	}
}

const (
	win32BSTypeMask        uint32 = 0x0000000F
	win32BSCheckBox        uint32 = 0x00000002
	win32BSAutoCheckBox    uint32 = 0x00000003
	win32BSRadioButton     uint32 = 0x00000004
	win32BS3State          uint32 = 0x00000005
	win32BSAuto3State      uint32 = 0x00000006
	win32BSGroupBox        uint32 = 0x00000007
	win32BSAutoRadioButton uint32 = 0x00000009
	win32SSNotify          uint32 = 0x00000100
)

// ClassifyWin32Class maps a Win32 window class name (and GWL_STYLE bits) to a
// normalized UI role and whether it is interactive.
func ClassifyWin32Class(className, realClassName string, style uint32) (role string, interactive bool) {
	cls := strings.ToLower(strings.TrimSpace(realClassName))
	if cls == "" {
		cls = strings.ToLower(strings.TrimSpace(className))
	}
	rawCls := strings.ToLower(strings.TrimSpace(className))

	checkOne := func(c string) (string, bool, bool) {
		switch {
		case c == "button" || strings.HasSuffix(c, ".button"):
			switch style & win32BSTypeMask {
			case win32BSCheckBox, win32BSAutoCheckBox, win32BS3State, win32BSAuto3State:
				return "checkbox", true, true
			case win32BSRadioButton, win32BSAutoRadioButton:
				return "radiobutton", true, true
			case win32BSGroupBox:
				return "group", false, true
			default:
				return "button", true, true
			}
		case c == "edit" || strings.HasPrefix(c, "richedit") || c == "scintilla" || strings.HasSuffix(c, ".edit"):
			return "edit", true, true
		case c == "combobox" || c == "comboboxex32" || strings.HasSuffix(c, ".combobox"):
			return "combobox", true, true
		case c == "listbox" || c == "comboboxlistbox":
			return "listbox", true, true
		case c == "syslistview32":
			return "list", true, true
		case c == "systreeview32":
			return "tree", true, true
		case c == "systabcontrol32":
			return "tab", true, true
		case c == "toolbarwindow32" || c == "rebarwindow32":
			return "toolbar", true, true
		case c == "msctls_trackbar32":
			return "slider", true, true
		case c == "msctls_updown32":
			return "spinbutton", true, true
		case c == "scrollbar":
			return "scrollbar", true, true
		case c == "syslink":
			return "link", true, true
		case c == "sysdatetimepick32" || c == "sysmonthcal32":
			return "datepicker", true, true
		case c == "msctls_progress32":
			return "progressbar", false, true
		case c == "msctls_statusbar32":
			return "statusbar", false, true
		case c == "static":
			if style&win32SSNotify != 0 {
				return "link", true, true
			}
			return "text", false, true
		case c == "#32768":
			return "menu", true, true
		case c == "#32770":
			return "dialog", false, true
		case c == "chrome_renderwidgethosthwnd":
			return "document", true, true
		case c == "cascadia_hosting_window_class" || c == "consolewindowclass":
			return "terminal", true, true
		case c == "directuihwnd" || c == "desktopwindowxamlsource" || c == "windows.ui.core.corewindow":
			return "canvas", true, true
		default:
			return "", false, false
		}
	}

	if r, inter, ok := checkOne(cls); ok {
		return r, inter
	}
	if rawCls != cls {
		if r, inter, ok := checkOne(rawCls); ok {
			return r, inter
		}
	}
	return "pane", false
}

// MapDarwinAXRole maps a macOS Accessibility role (e.g. "AXButton") to a
// normalized cross-platform role and interactivity flag.
func MapDarwinAXRole(axRole string) (role string, interactive bool) {
	r := strings.ToLower(strings.TrimSpace(axRole))
	r = strings.TrimPrefix(r, "ax")
	switch r {
	case "button", "disclosuretriangle":
		return "button", true
	case "textfield", "searchfield":
		return "edit", true
	case "textarea":
		return "textarea", true
	case "checkbox":
		return "checkbox", true
	case "radiobutton":
		return "radiobutton", true
	case "popupbutton", "combobox":
		return "combobox", true
	case "menuitem", "menubaritem":
		return "menuitem", true
	case "menu", "menubar":
		return "menu", true
	case "tabgroup", "radiogroup":
		return "tab", true
	case "list":
		return "list", true
	case "outline":
		return "tree", true
	case "table":
		return "table", true
	case "row":
		return "row", true
	case "cell":
		return "cell", true
	case "link":
		return "link", true
	case "slider":
		return "slider", true
	case "incrementor":
		return "spinbutton", true
	case "scrollbar":
		return "scrollbar", true
	case "toolbar":
		return "toolbar", true
	case "webarea":
		return "document", true
	case "statictext":
		return "text", false
	case "window":
		return "window", false
	case "group", "splitgroup", "scrollarea":
		return "group", false
	default:
		if r == "" {
			return "control", false
		}
		return r, IsInteractiveRole(r)
	}
}

// ParseWmctrlOutput parses `wmctrl -lpG` output lines into UIWindowInfo records.
// Format per line: <win_id_hex> <desktop> <pid> <x> <y> <w> <h> <host> <title...>
func ParseWmctrlOutput(out string, activeWinID uint64, procNameFn func(pid int) string) []protocol.UIWindowInfo {
	var wins []protocol.UIWindowInfo
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		idStr := fields[0]
		desk := fields[1]
		// Desktop "-1" in wmctrl is sticky desktop panel/dock unless normal window; keep if titled and positive bounds.
		_ = desk
		pid, _ := strconv.Atoi(fields[2])
		x, errX := strconv.Atoi(fields[3])
		y, errY := strconv.Atoi(fields[4])
		w, errW := strconv.Atoi(fields[5])
		h, errH := strconv.Atoi(fields[6])
		if errX != nil || errY != nil || errW != nil || errH != nil || w <= 0 || h <= 0 {
			continue
		}
		// Extract title after the 8th whitespace-separated token (client machine name).
		title := extractAfterNthField(line, 8)
		title = strings.TrimSpace(title)
		if title == "" {
			continue
		}
		app := ""
		if pid > 0 && procNameFn != nil {
			app = strings.TrimSpace(procNameFn(pid))
		}
		winNum, hasNum := NormalizeWindowID(idStr)
		focused := hasNum && activeWinID != 0 && winNum == activeWinID
		wins = append(wins, SanitizeWindow(protocol.UIWindowInfo{
			ID:      idStr,
			Title:   title,
			App:     app,
			PID:     pid,
			X:       x,
			Y:       y,
			Width:   w,
			Height:  h,
			Focused: focused,
		}))
	}
	return wins
}

func extractAfterNthField(s string, n int) string {
	idx := 0
	for field := 0; field < n; field++ {
		for idx < len(s) && (s[idx] == ' ' || s[idx] == '\t') {
			idx++
		}
		if idx >= len(s) {
			return ""
		}
		for idx < len(s) && s[idx] != ' ' && s[idx] != '\t' {
			idx++
		}
	}
	for idx < len(s) && (s[idx] == ' ' || s[idx] == '\t') {
		idx++
	}
	return s[idx:]
}

// ParseXdotoolShellKV parses KEY=INT lines emitted by `xdotool ... --shell`.
func ParseXdotoolShellKV(out string) map[string]int {
	res := make(map[string]int)
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			res[strings.ToUpper(strings.TrimSpace(k))] = n
		}
	}
	return res
}
