package input

import "strings"

const (
	uiaControlTypeComboBox int32 = 50003
	uiaControlTypeEdit     int32 = 50004
	uiaControlTypeDocument int32 = 50030
	uiaControlTypeWindow   int32 = 50032
	uiaControlTypePane     int32 = 50033

	// Small border/padding tolerance around a focused text control's bounding
	// rectangle: covers normalized 0..1 rounding (±2px) and input-wrapper borders
	// without bleeding across pane dividers (such as a chat sidebar adjacent to a
	// message composer).
	winFocusHitTolerancePx    = 12.0
	darwinFocusHitTolerancePt = 10.0
)

// TextInputFocusQuery describes the click context for host focused text-input
// probing. When HasPoint or UseCursorPos is true and AllowNonHitFocus is false,
// the focused text element must cover the clicked screen point so clicks on
// unrelated UI (e.g. a chat contact list that programmatically focuses the
// composer, or a non-focusable area while an older field keeps focus) do not
// spuriously summon the mobile keyboard.
type TextInputFocusQuery struct {
	HasPoint         bool
	NormX            float64
	NormY            float64
	UseCursorPos     bool
	AllowNonHitFocus bool
}

type focusBounds struct {
	Left   float64
	Top    float64
	Right  float64
	Bottom float64
}

func (b focusBounds) valid() bool {
	return b.Right > b.Left && b.Bottom > b.Top
}

func (b focusBounds) containsPoint(x, y, margin float64) bool {
	if !b.valid() {
		return false
	}
	return x >= b.Left-margin && x <= b.Right+margin &&
		y >= b.Top-margin && y <= b.Bottom+margin
}

type win32GUIFocusInfo struct {
	InMenuMode         bool
	CaretBlinking      bool
	CaretActiveOnFocus bool
	FocusClassName     string
	ActiveClassName    string
	FocusStyleReadOnly bool
	HasFocusBounds     bool
	FocusBounds        focusBounds
	HasClickPoint      bool
	ClickX             float64
	ClickY             float64
	AllowNonHitFocus   bool
}

type uiaFocusInfo struct {
	ControlType                int32
	Enabled                    bool
	IsPassword                 bool
	IsOffscreen                bool
	IsTextEditPatternAvailable bool
	IsTextPatternAvailable     bool
	IsValuePatternAvailable    bool
	HasValueReadOnly           bool
	ValueReadOnly              bool
	InTerminalWindow           bool
	HasBounds                  bool
	Bounds                     focusBounds
	HasClickPoint              bool
	ClickX                     float64
	ClickY                     float64
	AllowNonHitFocus           bool
}

// classifyWin32GUIFocus evaluates fast kernel-level Win32 GUITHREADINFO focus
// and caret state. When conclusive is false, the caller should fall through to
// UI Automation (needed for Chromium, Electron, WinUI 3, XAML, WPF, Qt, etc.).
func classifyWin32GUIFocus(info win32GUIFocusInfo) (focused bool, conclusive bool) {
	if info.InMenuMode {
		return false, true
	}
	cls := strings.ToLower(strings.TrimSpace(info.FocusClassName))
	activeCls := strings.ToLower(strings.TrimSpace(info.ActiveClassName))
	if isWin32EditClass(cls) {
		if info.FocusStyleReadOnly {
			return false, true
		}
		if info.HasClickPoint && !info.AllowNonHitFocus {
			if !info.HasFocusBounds || !info.FocusBounds.containsPoint(info.ClickX, info.ClickY, winFocusHitTolerancePx) {
				return false, true
			}
		}
		return true, true
	}
	if isWin32TerminalClass(cls) {
		// Windows Terminal hosts tab bars, chrome, and Settings buttons inside
		// CASCADIA_HOSTING_WINDOW_CLASS; when hit-testing an unlocked click,
		// defer to UIA so TermControl bounds exclude tabs and reject Settings
		// buttons (with client-rect fallback only if UIA is unavailable).
		if cls == "cascadia_hosting_window_class" && info.HasClickPoint && !info.AllowNonHitFocus {
			return false, false
		}
		if info.HasClickPoint && !info.AllowNonHitFocus {
			if !info.HasFocusBounds || !info.FocusBounds.containsPoint(info.ClickX, info.ClickY, winFocusHitTolerancePx) {
				return false, true
			}
		}
		return true, true
	}
	// Chromium/Electron/Gecko apps host the entire UI inside a single Win32
	// container HWND and attach a Win32 caret to it whenever an inner editor is
	// focused; always inspect the exact focused child and its bounding rect via
	// UI Automation rather than short-circuiting on the top-level HWND caret.
	if isWin32ChromiumClass(cls) || isWin32ChromiumClass(activeCls) {
		return false, false
	}
	if info.CaretBlinking || info.CaretActiveOnFocus {
		if info.HasClickPoint && !info.AllowNonHitFocus {
			return false, false
		}
		return true, true
	}
	return false, false
}

func isWin32EditClass(lowerClass string) bool {
	if lowerClass == "" {
		return false
	}
	if lowerClass == "edit" || lowerClass == "scintilla" {
		return true
	}
	return strings.HasPrefix(lowerClass, "richedit") || strings.HasPrefix(lowerClass, "riched20")
}

func isWin32TerminalClass(lowerClass string) bool {
	switch lowerClass {
	case "consolewindowclass",
		"cascadia_hosting_window_class",
		"mintty",
		"virtualconsoleclass",
		"putty":
		return true
	default:
		return false
	}
}

func isWin32ChromiumClass(lowerClass string) bool {
	if lowerClass == "" {
		return false
	}
	if lowerClass == "chrome_renderwidgethosthwnd" || lowerClass == "intermediate d3d window" {
		return true
	}
	return strings.HasPrefix(lowerClass, "chrome_widgetwin") ||
		strings.HasPrefix(lowerClass, "cefbrowserwindow") ||
		strings.HasPrefix(lowerClass, "mozilla")
}

func isUIAGenericContainerControlType(controlType int32) bool {
	return controlType == uiaControlTypeWindow || controlType == uiaControlTypePane
}

// win32CaretMatchesClick verifies that an unlocked click inside a legacy
// non-Chromium Win32 custom widget (where UIA does not expose child controls)
// is geometrically consistent with the widget's screen-mapped caret rectangle.
func win32CaretMatchesClick(
	clickX, clickY float64,
	hasWindowBounds bool, windowBounds focusBounds,
	hasCaretBounds bool, caretBounds focusBounds,
) bool {
	if !hasCaretBounds || !caretBounds.valid() {
		return false
	}
	if hasWindowBounds && !windowBounds.containsPoint(clickX, clickY, winFocusHitTolerancePx) {
		return false
	}
	lineH := caretBounds.Bottom - caretBounds.Top
	if lineH < 16 {
		lineH = 16
	} else if lineH > 48 {
		lineH = 48
	}
	tol := lineH
	if tol < 24 {
		tol = 24
	}
	maxBelow := lineH * 5
	if maxBelow < 120 {
		maxBelow = 120
	}
	if clickY < caretBounds.Top-tol || clickY > caretBounds.Bottom+maxBelow {
		return false
	}
	return clickX >= caretBounds.Left-tol
}

func isUIATextInputElement(info uiaFocusInfo) bool {
	if !info.Enabled {
		return false
	}
	// Windows UI Automation returns VARIANT_TRUE as the default value for
	// UIA_ValueIsReadOnlyPropertyId whenever an element does not implement
	// ValuePattern (including PasswordBox / LogonUI PIN fields, Electron &
	// Chromium contenteditable/Monaco editors, Win11 Notepad, and Windows
	// Terminal). Only honor ValueReadOnly when ValuePattern is available.
	if info.IsValuePatternAvailable && info.HasValueReadOnly && info.ValueReadOnly {
		return false
	}
	if info.IsPassword {
		return true
	}
	switch info.ControlType {
	case uiaControlTypeEdit:
		return true
	case uiaControlTypeDocument:
		if info.IsTextEditPatternAvailable {
			return true
		}
		if info.InTerminalWindow && info.IsTextPatternAvailable {
			return true
		}
		return info.IsValuePatternAvailable && info.HasValueReadOnly && !info.ValueReadOnly
	case uiaControlTypeComboBox:
		if info.IsTextEditPatternAvailable {
			return true
		}
		return info.IsValuePatternAvailable && info.HasValueReadOnly && !info.ValueReadOnly
	default:
		// Custom Qt/DirectUI/Electron editors that expose TextEditPattern even
		// under ControlType=Custom/Pane still accept keyboard input.
		return info.IsTextEditPatternAvailable
	}
}

// classifyUIATextInputFocus decides whether a focused Windows UI Automation
// element accepts live text entry without false positives on buttons, links,
// desktops, read-only web documents, or unfocused-by-click distant inputs.
func classifyUIATextInputFocus(info uiaFocusInfo) bool {
	if !isUIATextInputElement(info) {
		return false
	}
	if info.HasClickPoint && !info.AllowNonHitFocus {
		if info.IsOffscreen {
			return false
		}
		if !info.HasBounds || !info.Bounds.containsPoint(info.ClickX, info.ClickY, winFocusHitTolerancePx) {
			return false
		}
	}
	return true
}

// evaluateUIATextInputFocus classifies a UIA focused element and reports
// whether the decision is conclusive (preventing a window-level Win32 caret
// fallback from overriding a UIA bounds miss or explicit non-text element).
func evaluateUIATextInputFocus(info uiaFocusInfo) (focused bool, conclusive bool) {
	if isUIATextInputElement(info) {
		return classifyUIATextInputFocus(info), true
	}
	if isUIAGenericContainerControlType(info.ControlType) {
		return false, false
	}
	return false, true
}

type darwinAXFocusInfo struct {
	AXAvailable           bool
	Role                  string
	Subrole               string
	Enabled               bool
	ValueSettable         bool
	SelectedTextSettable  bool
	SelectedRangeSettable bool
	Editable              bool
	SecureInputEnabled    bool
	InTerminalApp         bool
	HasBounds             bool
	Bounds                focusBounds
	HasClickPoint         bool
	ClickX                float64
	ClickY                float64
	AllowNonHitFocus      bool
}

func isDarwinTerminalBundleID(bundleID string) bool {
	switch strings.ToLower(strings.TrimSpace(bundleID)) {
	case "com.apple.terminal",
		"com.googlecode.iterm2",
		"dev.warp.warp-stable",
		"com.mitchellh.ghostty",
		"net.kovidgoyal.kitty",
		"org.alacritty",
		"com.github.wez.wezterm",
		"co.zeit.hyper",
		"com.raphaelamorim.rio":
		return true
	default:
		return false
	}
}

func isDarwinEditableAXElement(info darwinAXFocusInfo) bool {
	if !info.Enabled {
		return false
	}
	role := strings.TrimSpace(info.Role)
	subrole := strings.TrimSpace(info.Subrole)
	switch role {
	case "AXTextField", "AXTextArea", "AXSearchField":
		if info.Editable || info.ValueSettable || info.SelectedTextSettable || subrole == "AXSecureTextField" {
			return true
		}
		if role == "AXTextArea" && info.InTerminalApp {
			return true
		}
		return info.SecureInputEnabled
	case "AXComboBox":
		return info.Editable || info.ValueSettable || info.SelectedTextSettable
	case "AXWebArea", "AXGroup":
		return info.Editable || info.SelectedTextSettable
	default:
		return info.Editable || info.SelectedTextSettable
	}
}

// classifyDarwinAXFocusInfo decides whether a focused macOS Accessibility
// element (or lock-screen / secure password prompt when AX is unavailable)
// accepts live text entry.
func classifyDarwinAXFocusInfo(info darwinAXFocusInfo) bool {
	if !info.AXAvailable {
		// macOS lock screen (loginwindow) and secure password sheets do not
		// expose an AX focused element to user-session agents, but do activate
		// Secure Event Input while the password box has focus.
		return info.SecureInputEnabled
	}
	if !isDarwinEditableAXElement(info) {
		return false
	}
	if info.HasClickPoint && !info.AllowNonHitFocus {
		if !info.HasBounds || !info.Bounds.containsPoint(info.ClickX, info.ClickY, darwinFocusHitTolerancePt) {
			return false
		}
	}
	return true
}

// classifyDarwinAXFocus decides whether a focused macOS Accessibility element
// accepts live text entry.
func classifyDarwinAXFocus(role, subrole string, valueSettable, editable bool) bool {
	return classifyDarwinAXFocusInfo(darwinAXFocusInfo{
		AXAvailable:   true,
		Role:          role,
		Subrole:       subrole,
		Enabled:       true,
		ValueSettable: valueSettable,
		Editable:      editable,
	})
}
