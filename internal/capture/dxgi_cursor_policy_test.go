package capture

import (
	"image"
	"os"
	"strings"
	"testing"
)

func TestDXGICursorWin32FallbackPolicyAndComposite(t *testing.T) {
	if got := resolveDXGICursorSourceMode(true, true, true, true, true, dxgiWin32CursorShowing); got != dxgiCursorDrawNone {
		t.Fatalf("hideCursor=true mode = %v, want None", got)
	}
	if got := resolveDXGICursorSourceMode(false, true, true, true, true, dxgiWin32CursorShowing); got != dxgiCursorDrawDXGI {
		t.Fatalf("dxgiVisible+shape mode = %v, want DXGI", got)
	}
	if got := resolveDXGICursorSourceMode(false, true, false, true, true, dxgiWin32CursorShowing); got != dxgiCursorDrawWin32ShapeAtDXGIPos {
		t.Fatalf("dxgiVisible without shape mode = %v, want Win32ShapeAtDXGIPos", got)
	}
	if got := resolveDXGICursorSourceMode(false, false, false, true, true, dxgiWin32CursorSuppressed); got != dxgiCursorDrawWin32Full {
		t.Fatalf("CURSOR_SUPPRESSED mode = %v, want Win32Full", got)
	}
	if got := resolveDXGICursorSourceMode(false, false, false, false, true, dxgiWin32CursorShowing); got != dxgiCursorDrawWin32Full {
		t.Fatalf("unseen DXGI + CURSOR_SHOWING mode = %v, want Win32Full", got)
	}
	if got := resolveDXGICursorSourceMode(false, false, false, true, true, dxgiWin32CursorShowing); got != dxgiCursorDrawNone {
		t.Fatalf("seenDXGIVisible + dxgiVisible=false + CURSOR_SHOWING mode = %v, want None", got)
	}

	bounds := image.Rect(0, 0, 2560, 1440)
	px, py, ok := mapDXGIWin32CursorToMonitor(100, 200, 3, 5, 32, 32, bounds)
	if !ok || px != 97 || py != 195 {
		t.Fatalf("mapDXGIWin32CursorToMonitor = (%d,%d,%v), want (97,195,true)", px, py, ok)
	}
	if _, _, ok := mapDXGIWin32CursorToMonitor(2600, 200, 0, 0, 32, 32, bounds); ok {
		t.Fatal("off-monitor cursor should not map onto monitor bounds")
	}

	arrow, aw, ah, _, _ := builtinDXGIFallbackArrowCursorBGRA()
	if aw != 16 || ah != 16 || len(arrow) != 16*16*4 {
		t.Fatalf("unexpected builtin fallback arrow %dx%d len=%d", aw, ah, len(arrow))
	}
	bgra := make([]byte, 32*32*4)
	for i := 0; i < len(bgra); i += 4 {
		bgra[i], bgra[i+1], bgra[i+2], bgra[i+3] = 250, 250, 250, 255
	}
	compositeStraightAlphaCursorBGRA(bgra, 32, 32, 4, 6, arrow, aw, ah)
	tip := (6*32 + 4) * 4
	if bgra[tip] != 0 || bgra[tip+1] != 0 || bgra[tip+2] != 0 {
		t.Fatalf("composited fallback arrow tip = %v, want [0 0 0]", bgra[tip:tip+3])
	}
	outside := (6*32 + 4 + 8) * 4
	if bgra[outside] != 250 || bgra[outside+1] != 250 || bgra[outside+2] != 250 {
		t.Fatalf("transparent cursor pixel modified background to %v, want [250 250 250]", bgra[outside:outside+3])
	}

	dxgiSrc, err := os.ReadFile("dxgi_windows.go")
	if err != nil {
		t.Fatalf("read dxgi_windows.go: %v", err)
	}
	win32Src, err := os.ReadFile("dxgi_win32cursor_windows.go")
	if err != nil {
		t.Fatalf("read dxgi_win32cursor_windows.go: %v", err)
	}
	combined := string(dxgiSrc) + "\n" + string(win32Src)
	for _, needle := range []string{
		"func (s *DXGIDisplayStream) SetHideCursor(",
		"hydrateLastBGRAFromStagingLocked()",
		"syncWin32CursorFallbackOnWorker()",
		"dxgiErrMoreData",
	} {
		if !strings.Contains(combined, needle) {
			t.Fatalf("DXGIDisplayStream missing required cursor resilience hook %q", needle)
		}
	}
}
