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
		{
			name:           "Electron or Chromium window with active Win32 caret still falls through to UIA",
			info:           win32GUIFocusInfo{FocusClassName: "Chrome_WidgetWin_1", CaretActiveOnFocus: true, CaretBlinking: true},
			wantFocused:    false,
			wantConclusive: false,
		},
		{
			name: "unlocked click inside Win32 Edit control bounds accepted",
			info: win32GUIFocusInfo{
				FocusClassName: "RichEditD2DPT",
				HasFocusBounds: true,
				FocusBounds:    focusBounds{Left: 100, Top: 120, Right: 1200, Bottom: 800},
				HasClickPoint:  true,
				ClickX:         500,
				ClickY:         400,
			},
			wantFocused:    true,
			wantConclusive: true,
		},
		{
			name: "unlocked click on Notepad titlebar outside RichEditD2DPT bounds rejected",
			info: win32GUIFocusInfo{
				FocusClassName: "RichEditD2DPT",
				HasFocusBounds: true,
				FocusBounds:    focusBounds{Left: 100, Top: 120, Right: 1200, Bottom: 800},
				HasClickPoint:  true,
				ClickX:         300,
				ClickY:         40,
			},
			wantFocused:    false,
			wantConclusive: true,
		},
		{
			name: "unlocked click on Windows Terminal defers to UIA for TermControl bounds",
			info: win32GUIFocusInfo{
				FocusClassName: "CASCADIA_HOSTING_WINDOW_CLASS",
				HasFocusBounds: true,
				FocusBounds:    focusBounds{Left: 0, Top: 0, Right: 1200, Bottom: 800},
				HasClickPoint:  true,
				ClickX:         300,
				ClickY:         20,
			},
			wantFocused:    false,
			wantConclusive: false,
		},
		{
			name: "unlocked click on custom Win32 widget with caret defers to UIA before caret fallback",
			info: win32GUIFocusInfo{
				FocusClassName:     "WeChatMainWndForPC",
				CaretBlinking:      true,
				CaretActiveOnFocus: true,
				HasClickPoint:      true,
				ClickX:             180,
				ClickY:             300,
			},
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
			name: "Windows PasswordBox and LogonUI PIN omit ValuePattern so UIA ValueIsReadOnly defaults true",
			info: uiaFocusInfo{
				ControlType:             uiaControlTypeEdit,
				Enabled:                 true,
				IsPassword:              true,
				IsValuePatternAvailable: false,
				HasValueReadOnly:        true,
				ValueReadOnly:           true,
			},
			want: true,
		},
		{
			name: "Electron or Win11 Notepad Document without ValuePattern ignores UIA default ValueIsReadOnly true",
			info: uiaFocusInfo{
				ControlType:                uiaControlTypeDocument,
				Enabled:                    true,
				IsTextEditPatternAvailable: true,
				IsValuePatternAvailable:    false,
				HasValueReadOnly:           true,
				ValueReadOnly:              true,
			},
			want: true,
		},
		{
			name: "Chrome or Electron Edit without ValuePattern ignores UIA default ValueIsReadOnly true",
			info: uiaFocusInfo{
				ControlType:             uiaControlTypeEdit,
				Enabled:                 true,
				IsValuePatternAvailable: false,
				HasValueReadOnly:        true,
				ValueReadOnly:           true,
			},
			want: true,
		},
		{
			name: "Windows Terminal TermControl without ValuePattern ignores UIA default ValueIsReadOnly true",
			info: uiaFocusInfo{
				ControlType:             uiaControlTypeDocument,
				Enabled:                 true,
				IsTextPatternAvailable:  true,
				IsValuePatternAvailable: false,
				HasValueReadOnly:        true,
				ValueReadOnly:           true,
				InTerminalWindow:        true,
			},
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

func TestClassifyDarwinAXFocusInfoExtended(t *testing.T) {
	cases := []struct {
		name string
		info darwinAXFocusInfo
		want bool
	}{
		{
			name: "macOS lock screen loginwindow falls back to SecureEventInput when AX unavailable",
			info: darwinAXFocusInfo{AXAvailable: false, SecureInputEnabled: true},
			want: true,
		},
		{
			name: "AX unavailable without SecureEventInput is not focused text",
			info: darwinAXFocusInfo{AXAvailable: false, SecureInputEnabled: false},
			want: false,
		},
		{
			name: "AXButton stays rejected even while SecureEventInput is enabled",
			info: darwinAXFocusInfo{AXAvailable: true, Role: "AXButton", Enabled: true, SecureInputEnabled: true},
			want: false,
		},
		{
			name: "disabled AXTextField is rejected",
			info: darwinAXFocusInfo{AXAvailable: true, Role: "AXTextField", Enabled: false, ValueSettable: true, Editable: true},
			want: false,
		},
		{
			name: "Terminal.app AXTextArea without settable AXValue is recognized",
			info: darwinAXFocusInfo{AXAvailable: true, Role: "AXTextArea", Enabled: true, SelectedRangeSettable: true, InTerminalApp: true},
			want: true,
		},
		{
			name: "read-only AXTextArea outside terminal is rejected",
			info: darwinAXFocusInfo{AXAvailable: true, Role: "AXTextArea", Enabled: true, SelectedRangeSettable: true, InTerminalApp: false},
			want: false,
		},
		{
			name: "WebKit/Safari editable field via settable AXSelectedText is recognized",
			info: darwinAXFocusInfo{AXAvailable: true, Role: "AXGroup", Enabled: true, SelectedTextSettable: true},
			want: true,
		},
		{
			name: "macOS password AXTextField under SecureEventInput without settable AXValue is recognized",
			info: darwinAXFocusInfo{AXAvailable: true, Role: "AXTextField", Enabled: true, SecureInputEnabled: true},
			want: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyDarwinAXFocusInfo(tc.info); got != tc.want {
				t.Fatalf("classifyDarwinAXFocusInfo(%+v) = %v, want %v", tc.info, got, tc.want)
			}
		})
	}
	if !isDarwinTerminalBundleID("com.apple.Terminal") || !isDarwinTerminalBundleID("com.googlecode.iterm2") {
		t.Fatal("expected macOS Terminal and iTerm2 bundle IDs to be recognized")
	}
	if isDarwinTerminalBundleID("com.apple.finder") {
		t.Fatal("Finder must not be treated as a terminal")
	}
}

func TestClickPointHitTestingPreventsSpuriousComposerAndStaleFocusPopups(t *testing.T) {
	feishuComposer := focusBounds{Left: 500, Top: 820, Right: 1880, Bottom: 1000}

	uiaCases := []struct {
		name           string
		info           uiaFocusInfo
		wantFocused    bool
		wantConclusive bool
	}{
		{
			name: "Feishu left contact click rejected even when bottom-right composer auto-focuses",
			info: uiaFocusInfo{
				ControlType:                uiaControlTypeDocument,
				Enabled:                    true,
				IsTextEditPatternAvailable: true,
				HasBounds:                  true,
				Bounds:                     feishuComposer,
				HasClickPoint:              true,
				ClickX:                     180,
				ClickY:                     300,
			},
			wantFocused:    false,
			wantConclusive: true,
		},
		{
			name: "Feishu taskbar activation click rejected while composer retains focus",
			info: uiaFocusInfo{
				ControlType:   uiaControlTypeEdit,
				Enabled:       true,
				HasBounds:     true,
				Bounds:        feishuComposer,
				HasClickPoint: true,
				ClickX:        700,
				ClickY:        1420,
			},
			wantFocused:    false,
			wantConclusive: true,
		},
		{
			name: "Feishu bottom sidebar click adjacent to composer divider stays rejected",
			info: uiaFocusInfo{
				ControlType:                uiaControlTypeDocument,
				Enabled:                    true,
				IsTextEditPatternAvailable: true,
				HasBounds:                  true,
				Bounds:                     feishuComposer,
				HasClickPoint:              true,
				ClickX:                     470,
				ClickY:                     880,
			},
			wantFocused:    false,
			wantConclusive: true,
		},
		{
			name: "Feishu click inside composer accepted",
			info: uiaFocusInfo{
				ControlType:                uiaControlTypeDocument,
				Enabled:                    true,
				IsTextEditPatternAvailable: true,
				HasBounds:                  true,
				Bounds:                     feishuComposer,
				HasClickPoint:              true,
				ClickX:                     700,
				ClickY:                     880,
			},
			wantFocused:    true,
			wantConclusive: true,
		},
		{
			name: "click on input border within 12px tolerance accepted",
			info: uiaFocusInfo{
				ControlType:   uiaControlTypeEdit,
				Enabled:       true,
				HasBounds:     true,
				Bounds:        focusBounds{Left: 80, Top: 36, Right: 320, Bottom: 66},
				HasClickPoint: true,
				ClickX:        72,
				ClickY:        50,
			},
			wantFocused:    true,
			wantConclusive: true,
		},
		{
			name: "offscreen or zero-size hidden Electron focus trap rejected on unlocked click",
			info: uiaFocusInfo{
				ControlType:   uiaControlTypeEdit,
				Enabled:       true,
				IsOffscreen:   true,
				HasBounds:     true,
				Bounds:        feishuComposer,
				HasClickPoint: true,
				ClickX:        700,
				ClickY:        880,
			},
			wantFocused:    false,
			wantConclusive: true,
		},
		{
			name: "missing UIA bounds rejected on unlocked click",
			info: uiaFocusInfo{
				ControlType:   uiaControlTypeEdit,
				Enabled:       true,
				HasBounds:     false,
				HasClickPoint: true,
				ClickX:        700,
				ClickY:        880,
			},
			wantFocused:    false,
			wantConclusive: true,
		},
		{
			name: "Windows lock screen wallpaper tap still opens password box via AllowNonHitFocus",
			info: uiaFocusInfo{
				ControlType:      uiaControlTypeEdit,
				Enabled:          true,
				IsPassword:       true,
				HasBounds:        true,
				Bounds:           focusBounds{Left: 800, Top: 700, Right: 1120, Bottom: 740},
				HasClickPoint:    true,
				ClickX:           960,
				ClickY:           260,
				AllowNonHitFocus: true,
			},
			wantFocused:    true,
			wantConclusive: true,
		},
		{
			name: "generic UIA Pane remains inconclusive so non-Chromium legacy caret fallback may run",
			info: uiaFocusInfo{
				ControlType:   uiaControlTypePane,
				Enabled:       true,
				HasClickPoint: true,
				ClickX:        600,
				ClickY:        860,
			},
			wantFocused:    false,
			wantConclusive: false,
		},
		{
			name: "explicit UIA ListItem is conclusively non-text",
			info: uiaFocusInfo{
				ControlType:   50007, // ListItem
				Enabled:       true,
				HasClickPoint: true,
				ClickX:        180,
				ClickY:        300,
			},
			wantFocused:    false,
			wantConclusive: true,
		},
	}

	for _, tc := range uiaCases {
		t.Run("uia/"+tc.name, func(t *testing.T) {
			gotFocused, gotConclusive := evaluateUIATextInputFocus(tc.info)
			if gotFocused != tc.wantFocused || gotConclusive != tc.wantConclusive {
				t.Fatalf("evaluateUIATextInputFocus(%+v) = (%v, %v), want (%v, %v)",
					tc.info, gotFocused, gotConclusive, tc.wantFocused, tc.wantConclusive)
			}
		})
	}

	darwinCases := []struct {
		name string
		info darwinAXFocusInfo
		want bool
	}{
		{
			name: "macOS Lark/Feishu left sidebar click rejected when composer auto-focuses",
			info: darwinAXFocusInfo{
				AXAvailable:   true,
				Role:          "AXTextArea",
				Enabled:       true,
				Editable:      true,
				HasBounds:     true,
				Bounds:        focusBounds{Left: 380, Top: 680, Right: 1280, Bottom: 820},
				HasClickPoint: true,
				ClickX:        140,
				ClickY:        260,
			},
			want: false,
		},
		{
			name: "macOS Lark/Feishu click inside composer accepted",
			info: darwinAXFocusInfo{
				AXAvailable:   true,
				Role:          "AXTextArea",
				Enabled:       true,
				Editable:      true,
				HasBounds:     true,
				Bounds:        focusBounds{Left: 380, Top: 680, Right: 1280, Bottom: 820},
				HasClickPoint: true,
				ClickX:        560,
				ClickY:        740,
			},
			want: true,
		},
		{
			name: "macOS unlocked click with missing AX bounds rejected",
			info: darwinAXFocusInfo{
				AXAvailable:   true,
				Role:          "AXGroup",
				Enabled:       true,
				Editable:      true,
				HasBounds:     false,
				HasClickPoint: true,
				ClickX:        140,
				ClickY:        260,
			},
			want: false,
		},
		{
			name: "macOS lock screen wallpaper tap exempts bounds when AllowNonHitFocus or AX unavailable",
			info: darwinAXFocusInfo{
				AXAvailable:        false,
				SecureInputEnabled: true,
				HasClickPoint:      true,
				ClickX:             500,
				ClickY:             200,
				AllowNonHitFocus:   true,
			},
			want: true,
		},
		{
			name: "macOS secondary monitor with negative coordinates inside bounds accepted",
			info: darwinAXFocusInfo{
				AXAvailable:   true,
				Role:          "AXTextField",
				Enabled:       true,
				ValueSettable: true,
				HasBounds:     true,
				Bounds:        focusBounds{Left: -1200, Top: 100, Right: -400, Bottom: 136},
				HasClickPoint: true,
				ClickX:        -800,
				ClickY:        118,
			},
			want: true,
		},
	}

	for _, tc := range darwinCases {
		t.Run("darwin/"+tc.name, func(t *testing.T) {
			if got := classifyDarwinAXFocusInfo(tc.info); got != tc.want {
				t.Fatalf("classifyDarwinAXFocusInfo(%+v) = %v, want %v", tc.info, got, tc.want)
			}
		})
	}
}

func TestWin32CaretMatchesClick(t *testing.T) {
	winRect := focusBounds{Left: 100, Top: 80, Right: 1500, Bottom: 1000}
	caretRect := focusBounds{Left: 520, Top: 850, Right: 522, Bottom: 870}

	cases := []struct {
		name           string
		clickX, clickY float64
		want           bool
	}{
		{name: "click directly on caret", clickX: 521, clickY: 860, want: true},
		{name: "click empty space to right of caret on same line", clickX: 900, clickY: 862, want: true},
		{name: "click empty lower line of multiline composer", clickX: 700, clickY: 930, want: true},
		{name: "click left contact sidebar above composer rejected", clickX: 180, clickY: 300, want: false},
		{name: "click left contact sidebar at same Y height as composer rejected", clickX: 180, clickY: 860, want: false},
		{name: "click chat history above composer rejected", clickX: 700, clickY: 420, want: false},
		{name: "click taskbar outside window rejected", clickX: 700, clickY: 1050, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := win32CaretMatchesClick(tc.clickX, tc.clickY, true, winRect, true, caretRect); got != tc.want {
				t.Fatalf("win32CaretMatchesClick((%.0f,%.0f)) = %v, want %v", tc.clickX, tc.clickY, got, tc.want)
			}
		})
	}
}
