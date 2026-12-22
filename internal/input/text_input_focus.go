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
