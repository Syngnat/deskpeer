package input

import "testing"

func TestClassifyWin32GUIFocus(t *testing.T) {
	cases := []struct {
		name           string
		info           win32GUIFocusInfo
		wantFocused    bool
		wantConclusive bool
	}{
		{
			name:           "open menu is never a text input",
			info:           win32GUIFocusInfo{InMenuMode: true, CaretBlinking: true, FocusClassName: "Edit"},
			wantFocused:    false,
			wantConclusive: true,
		},
		{
			name:           "editable Win32 Edit control",
			info:           win32GUIFocusInfo{FocusClassName: "Edit"},
			wantFocused:    true,
			wantConclusive: true,
		},
		{
			name:           "read-only Win32 Edit control is rejected",
			info:           win32GUIFocusInfo{FocusClassName: "Edit", FocusStyleReadOnly: true},
			wantFocused:    false,
			wantConclusive: true,
		},
		{
			name:           "Windows 11 Notepad RichEditD2DPT",
			info:           win32GUIFocusInfo{FocusClassName: "RichEditD2DPT"},
			wantFocused:    true,
			wantConclusive: true,
		},
		{
			name:           "Windows Terminal and ConsoleWindowClass",
			info:           win32GUIFocusInfo{FocusClassName: "CASCADIA_HOSTING_WINDOW_CLASS"},
			wantFocused:    true,
			wantConclusive: true,
		},
		{
			name:           "blinking Win32 caret inside custom widget",
			info:           win32GUIFocusInfo{FocusClassName: "WeChatMainWndForPC", CaretBlinking: true},
			wantFocused:    true,
			wantConclusive: true,
		},
		{
			name:           "active caret on focused window during blink-off phase",
			info:           win32GUIFocusInfo{FocusClassName: "WeChatMainWndForPC", CaretActiveOnFocus: true},
			wantFocused:    true,
			wantConclusive: true,
		},
		{
			name:           "Chrome window without Win32 caret falls through to UIA",
			info:           win32GUIFocusInfo{FocusClassName: "Chrome_RenderWidgetHostHWND"},
			wantFocused:    false,
			wantConclusive: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotFocused, gotConclusive := classifyWin32GUIFocus(tc.info)
			if gotFocused != tc.wantFocused || gotConclusive != tc.wantConclusive {
				t.Fatalf("classifyWin32GUIFocus(%+v) = (%v, %v), want (%v, %v)",
					tc.info, gotFocused, gotConclusive, tc.wantFocused, tc.wantConclusive)
			}
		})
	}
}

func TestClassifyUIATextInputFocus(t *testing.T) {
	cases := []struct {
		name string
		info uiaFocusInfo
		want bool
	}{
		{
			name: "Chrome or Electron Edit input box",
			info: uiaFocusInfo{ControlType: uiaControlTypeEdit, Enabled: true, IsValuePatternAvailable: true, HasValueReadOnly: true, ValueReadOnly: false},
			want: true,
		},
		{
			name: "Edit without ValuePattern still editable",
			info: uiaFocusInfo{ControlType: uiaControlTypeEdit, Enabled: true},
			want: true,
		},
		{
			name: "read-only Edit control rejected",
			info: uiaFocusInfo{ControlType: uiaControlTypeEdit, Enabled: true, IsValuePatternAvailable: true, HasValueReadOnly: true, ValueReadOnly: true},
			want: false,
		},
		{
			name: "disabled Edit control rejected",
			info: uiaFocusInfo{ControlType: uiaControlTypeEdit, Enabled: false},
			want: false,
		},
		{
			name: "password field accepted even with custom control type",
			info: uiaFocusInfo{ControlType: 50025, Enabled: true, IsPassword: true},
			want: true,
		},
		{
			name: "read-only web page Document rejected (no false positive on webpage tap)",
			info: uiaFocusInfo{ControlType: uiaControlTypeDocument, Enabled: true, IsTextPatternAvailable: true},
			want: false,
		},
		{
			name: "editable Document (Word / Win11 Notepad / contenteditable) via TextEditPattern",
			info: uiaFocusInfo{ControlType: uiaControlTypeDocument, Enabled: true, IsTextEditPatternAvailable: true},
			want: true,
		},
		{
			name: "editable Document via writable ValuePattern",
			info: uiaFocusInfo{ControlType: uiaControlTypeDocument, Enabled: true, IsValuePatternAvailable: true, HasValueReadOnly: true, ValueReadOnly: false},
			want: true,
		},
		{
			name: "Windows Terminal TermControl Document accepted",
			info: uiaFocusInfo{ControlType: uiaControlTypeDocument, Enabled: true, IsTextPatternAvailable: true, InTerminalWindow: true},
			want: true,
		},
		{
			name: "Button inside Windows Terminal Settings rejected",
			info: uiaFocusInfo{ControlType: 50000, Enabled: true, InTerminalWindow: true},
			want: false,
		},
		{
			name: "editable ComboBox accepted",
			info: uiaFocusInfo{ControlType: uiaControlTypeComboBox, Enabled: true, IsValuePatternAvailable: true, HasValueReadOnly: true, ValueReadOnly: false},
			want: true,
		},
		{
			name: "non-editable dropdown ComboBox rejected",
			info: uiaFocusInfo{ControlType: uiaControlTypeComboBox, Enabled: true, IsValuePatternAvailable: true, HasValueReadOnly: true, ValueReadOnly: true},
			want: false,
		},
		{
			name: "custom Qt/WeChat editor exposing TextEditPattern accepted",
			info: uiaFocusInfo{ControlType: 50025, Enabled: true, IsTextEditPatternAvailable: true},
			want: true,
		},
		{
			name: "generic Button rejected",
			info: uiaFocusInfo{ControlType: 50000, Enabled: true},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyUIATextInputFocus(tc.info); got != tc.want {
				t.Fatalf("classifyUIATextInputFocus(%+v) = %v, want %v", tc.info, got, tc.want)
			}
		})
	}
}

func TestClassifyDarwinAXFocus(t *testing.T) {
	if !classifyDarwinAXFocus("AXTextField", "", true, false) {
		t.Fatal("writable AXTextField should be recognized")
	}
	if !classifyDarwinAXFocus("AXTextField", "AXSecureTextField", false, false) {
		t.Fatal("AXSecureTextField should be recognized")
	}
	if classifyDarwinAXFocus("AXTextField", "", false, false) {
		t.Fatal("read-only AXTextField should not be recognized")
	}
	if !classifyDarwinAXFocus("AXTextArea", "", true, true) {
		t.Fatal("editable AXTextArea should be recognized")
	}
	if !classifyDarwinAXFocus("AXWebArea", "", false, true) {
		t.Fatal("contenteditable AXWebArea should be recognized")
	}
	if classifyDarwinAXFocus("AXWebArea", "", false, false) {
		t.Fatal("read-only AXWebArea must not be recognized")
	}
	if classifyDarwinAXFocus("AXButton", "", false, false) {
		t.Fatal("AXButton must not be recognized")
	}
}
