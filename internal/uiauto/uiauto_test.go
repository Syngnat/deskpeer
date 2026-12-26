package uiauto

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestNormalizeTreeOptionsAndSanitize(t *testing.T) {
	opts := NormalizeTreeOptions(TreeOptions{
		WindowID:    "  0x1024 ",
		WindowQuery: " Notepad ",
	})
	if opts.WindowID != "0x1024" || opts.WindowQuery != "Notepad" {
		t.Fatalf("unexpected trimmed options: %+v", opts)
	}
	if opts.MaxDepth != DefaultMaxDepth || opts.MaxNodes != DefaultMaxNodes {
		t.Fatalf("expected default depth/nodes (%d/%d), got %+v", DefaultMaxDepth, DefaultMaxNodes, opts)
	}

	clamped := NormalizeTreeOptions(TreeOptions{MaxDepth: 99, MaxNodes: 99999})
	if clamped.MaxDepth != MaxAllowedDepth || clamped.MaxNodes != MaxAllowedNodes {
		t.Fatalf("expected clamped depth/nodes (%d/%d), got %+v", MaxAllowedDepth, MaxAllowedNodes, clamped)
	}

	longText := strings.Repeat("A", 400) + "\n\tB"
	node := SanitizeNode(protocol.UITreeNode{
		ID:      "0x99",
		Role:    "",
		Name:    longText,
		Value:   longText,
		X:       100,
		Y:       200,
		Width:   80,
		Height:  40,
		Enabled: true,
	})
	if node.Role != "control" {
		t.Fatalf("expected fallback role 'control', got %q", node.Role)
	}
	if node.CenterX != 140 || node.CenterY != 220 {
		t.Fatalf("expected center (140, 220), got (%d, %d)", node.CenterX, node.CenterY)
	}
	if len([]rune(node.Name)) != 200 || len([]rune(node.Value)) != 300 {
		t.Fatalf("expected sanitized Name/Value lengths 200/300, got %d/%d", len([]rune(node.Name)), len([]rune(node.Value)))
	}
}

func TestMatchWindowAndNormalizeWindowID(t *testing.T) {
	wins := []protocol.UIWindowInfo{
		{ID: "0x1a2b", Title: "DeskPeer - Remote Control", App: "DeskPeer.exe", PID: 100},
		{ID: "0x2000", Title: "Untitled - Notepad", App: "notepad.exe", PID: 200},
		{ID: "0x3000", Title: "Terminal - PowerShell", App: "WindowsTerminal.exe", PID: 300},
	}

	// Match by hex ID (case-insensitive) and decimal representation (0x1a2b == 6699).
	if m, ok := MatchWindow(wins, "0X1A2B", ""); !ok || m.PID != 100 {
		t.Fatalf("expected hex ID match for 0X1A2B, got ok=%v m=%+v", ok, m)
	}
	if m, ok := MatchWindow(wins, "6699", ""); !ok || m.PID != 100 {
		t.Fatalf("expected decimal ID match for 6699 (0x1a2b), got ok=%v m=%+v", ok, m)
	}

	// Match by app stem ("notepad") and title substring ("powershell").
	if m, ok := MatchWindow(wins, "", "notepad"); !ok || m.PID != 200 {
		t.Fatalf("expected app stem match for notepad, got ok=%v m=%+v", ok, m)
	}
	if m, ok := MatchWindow(wins, "", "powershell"); !ok || m.PID != 300 {
		t.Fatalf("expected title substring match for powershell, got ok=%v m=%+v", ok, m)
	}
	if _, ok := MatchWindow(wins, "0xdeadbeef", "notepad"); ok {
		t.Fatal("explicit missing WindowID must not fall back to WindowQuery")
	}
}

func TestClassifyWin32AndDarwinRoles(t *testing.T) {
	cases := []struct {
		cls         string
		realCls     string
		style       uint32
		wantRole    string
		wantInter   bool
	}{
		{"Button", "", 0x0000, "button", true},
		{"Button", "", win32BSAutoCheckBox, "checkbox", true},
		{"Button", "", win32BSAutoRadioButton, "radiobutton", true},
		{"Button", "", win32BSGroupBox, "group", false},
		{"Edit", "", 0, "edit", true},
		{"RichEditD2DPT", "", 0, "edit", true},
		{"ComboBox", "", 0, "combobox", true},
		{"ListBox", "", 0, "listbox", true},
		{"SysListView32", "", 0, "list", true},
		{"SysTreeView32", "", 0, "tree", true},
		{"ToolbarWindow32", "", 0, "toolbar", true},
		{"Static", "", 0, "text", false},
		{"Static", "", win32SSNotify, "link", true},
		{"Chrome_RenderWidgetHostHWND", "", 0, "document", true},
	}
	for _, tc := range cases {
		role, inter := ClassifyWin32Class(tc.cls, tc.realCls, tc.style)
		if role != tc.wantRole || inter != tc.wantInter {
			t.Fatalf("ClassifyWin32Class(%q, %q, 0x%x) = (%q, %v), want (%q, %v)",
				tc.cls, tc.realCls, tc.style, role, inter, tc.wantRole, tc.wantInter)
		}
	}

	if role, inter := MapDarwinAXRole("AXButton"); role != "button" || !inter {
		t.Fatalf("MapDarwinAXRole(AXButton) = (%q, %v)", role, inter)
	}
	if role, inter := MapDarwinAXRole("AXTextField"); role != "edit" || !inter {
		t.Fatalf("MapDarwinAXRole(AXTextField) = (%q, %v)", role, inter)
	}
	if role, inter := MapDarwinAXRole("AXStaticText"); role != "text" || inter {
		t.Fatalf("MapDarwinAXRole(AXStaticText) = (%q, %v)", role, inter)
	}
}

func TestParseLinuxWmctrlAndXdotoolOutputs(t *testing.T) {
	wmctrlSample := `
0x01200003  0 1420   0    0    1920 1080 ubuntu-box Desktop
0x03400007  0 2581   120  80   1280 720  ubuntu-box Mozilla Firefox - DeskPeer Docs
0x03600010  1 3100   400  200  800  600  ubuntu-box Visual Studio Code
`
	wins := ParseWmctrlOutput(wmctrlSample, 0x03400007, func(pid int) string {
		if pid == 2581 {
			return "firefox"
		}
		return "app"
	})
	if len(wins) != 3 {
		t.Fatalf("expected 3 parsed wmctrl windows, got %d: %+v", len(wins), wins)
	}
	if wins[1].Title != "Mozilla Firefox - DeskPeer Docs" || wins[1].App != "firefox" || !wins[1].Focused {
		t.Fatalf("unexpected firefox window info: %+v", wins[1])
	}
	if wins[1].X != 120 || wins[1].Y != 80 || wins[1].Width != 1280 || wins[1].Height != 720 {
		t.Fatalf("unexpected firefox geometry: %+v", wins[1])
	}

	kv := ParseXdotoolShellKV("WINDOW=54525959\nX=512\nY=384\nSCREEN=0\n")
	if kv["X"] != 512 || kv["Y"] != 384 {
		t.Fatalf("unexpected xdotool shell kv: %+v", kv)
	}
}

func TestFocusWindowRequiresTargetAndLiveSmoke(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if _, err := FocusWindow(ctx, "   ", "   "); err == nil {
		t.Fatal("expected error when both windowID and query are empty")
	}

	// Smoke-check ListWindows & InspectTree on the active runner OS without mutating focus:
	// in headless/Session-0 CI it must return a clean error without hanging or panicking.
	wins, err := ListWindows(ctx)
	if err != nil {
		if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && runtime.GOOS != "linux" && !errors.Is(err, ErrUnsupported) {
			t.Fatalf("expected ErrUnsupported on %s, got %v", runtime.GOOS, err)
		}
		return
	}
	if len(wins) > 0 {
		nodes, tErr := InspectTree(ctx, TreeOptions{
			WindowID:        wins[0].ID,
			MaxDepth:        2,
			MaxNodes:        15,
			InteractiveOnly: true,
		})
		if tErr != nil {
			t.Fatalf("InspectTree(%q) failed: %v", wins[0].ID, tErr)
		}
		if len(nodes) == 0 || nodes[0].Role != "window" || len(nodes) > 15 {
			t.Fatalf("unexpected tree nodes for %q: count=%d first=%+v", wins[0].ID, len(nodes), nodes)
		}
	}
}
