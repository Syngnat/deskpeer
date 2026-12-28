//go:build windows

package input

import "testing"

func TestQueryCursorShapeOnDesktopWithTreatsSuppressedAsVisible(t *testing.T) {
	const (
		arrowHandle = uintptr(0x1001)
		ibeamHandle = uintptr(0x1002)
	)
	stdHandles := map[uintptr]string{
		arrowHandle: CursorDefault,
		ibeamHandle: CursorText,
	}

	tests := []struct {
		name      string
		ci        winCursorInfo
		ok        bool
		wantShape string
		wantOK    bool
	}{
		{
			name:      "GetCursorInfo failure",
			ok:        false,
			wantShape: "",
			wantOK:    false,
		},
		{
			name:      "app-hidden cursor flags=0 returns CursorNone",
			ci:        winCursorInfo{flags: 0, hCursor: arrowHandle},
			ok:        true,
			wantShape: CursorNone,
			wantOK:    true,
		},
		{
			name:      "CURSOR_SHOWING returns mapped handle shape",
			ci:        winCursorInfo{flags: win32CursorFlagShowing, hCursor: ibeamHandle},
			ok:        true,
			wantShape: CursorText,
			wantOK:    true,
		},
		{
			name:      "CURSOR_SUPPRESSED with handle stays visible instead of CursorNone",
			ci:        winCursorInfo{flags: win32CursorFlagSuppressed, hCursor: ibeamHandle},
			ok:        true,
			wantShape: CursorText,
			wantOK:    true,
		},
		{
			name:      "CURSOR_SUPPRESSED with nil handle falls back to CursorDefault",
			ci:        winCursorInfo{flags: win32CursorFlagSuppressed, hCursor: 0},
			ok:        true,
			wantShape: CursorDefault,
			wantOK:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cache := map[uintptr]string{}
			got, ok := queryCursorShapeOnDesktopWith(
				func() (winCursorInfo, bool) { return tc.ci, tc.ok },
				stdHandles,
				nil,
				cache,
				func(uintptr) (uint64, bool) { return 0, false },
			)
			if ok != tc.wantOK || got != tc.wantShape {
				t.Fatalf("queryCursorShapeOnDesktopWith() = (%q, %v), want (%q, %v)", got, ok, tc.wantShape, tc.wantOK)
			}
		})
	}
}
