package input

import "strings"

const (
	uiaControlTypeComboBox int32 = 50003
	uiaControlTypeEdit     int32 = 50004
	uiaControlTypeDocument int32 = 50030
)

type win32GUIFocusInfo struct {
	InMenuMode         bool
	CaretBlinking      bool
	CaretActiveOnFocus bool
	FocusClassName     string
	FocusStyleReadOnly bool
}

type uiaFocusInfo struct {
	ControlType                int32
	Enabled                    bool
	IsPassword                 bool
	IsTextEditPatternAvailable bool
	IsTextPatternAvailable     bool
	IsValuePatternAvailable    bool
	HasValueReadOnly           bool
	ValueReadOnly              bool
	InTerminalWindow           bool
}

// classifyWin32GUIFocus evaluates fast kernel-level Win32 GUITHREADINFO focus
// and caret state. When conclusive is false, the caller should fall through to
// UI Automation (needed for Chromium, Electron, WinUI 3, XAML, WPF, Qt, etc.).
func classifyWin32GUIFocus(info win32GUIFocusInfo) (focused bool, conclusive bool) {
	if info.InMenuMode {
		return false, true
	}
	cls := strings.ToLower(strings.TrimSpace(info.FocusClassName))
	if isWin32EditClass(cls) {
		if info.FocusStyleReadOnly {
			return false, true
		}
		return true, true
	}
	if isWin32TerminalClass(cls) {
		return true, true
	}
	if info.CaretBlinking || info.CaretActiveOnFocus {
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

// classifyUIATextInputFocus decides whether a focused Windows UI Automation
// element accepts live text entry without false positives on buttons, links,
// desktops, or read-only web documents.
func classifyUIATextInputFocus(info uiaFocusInfo) bool {
	if !info.Enabled {
		return false
	}
	if info.HasValueReadOnly && info.ValueReadOnly {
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

// classifyDarwinAXFocus decides whether a focused macOS Accessibility element
// accepts live text entry.
func classifyDarwinAXFocus(role, subrole string, valueSettable, editable bool) bool {
	switch strings.TrimSpace(role) {
	case "AXTextField", "AXTextArea", "AXSearchField":
		return editable || valueSettable || strings.TrimSpace(subrole) == "AXSecureTextField"
	case "AXComboBox":
		return editable || valueSettable
	case "AXWebArea", "AXGroup":
		return editable
	default:
		return editable
	}
}
