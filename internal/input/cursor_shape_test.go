package input

import "testing"

func TestMapCursorHandle(t *testing.T) {
	known := map[uintptr]string{
		100: CursorDefault,
		101: CursorText,
		102: CursorPointer,
		103: CursorMove,
		104: CursorResizeEW,
		105: CursorResizeNS,
		106: CursorResizeNWSE,
		107: CursorResizeNESW,
		108: CursorNotAllowed,
		109: CursorCrosshair,
		110: CursorProgress,
		111: CursorWait,
		112: CursorHelp,
	}

	if got := mapCursorHandle(false, 100, known); got != CursorNone {
		t.Fatalf("mapCursorHandle(hidden) = %q, want %q", got, CursorNone)
	}
	if got := mapCursorHandle(false, 0, known); got != CursorNone {
		t.Fatalf("mapCursorHandle(hidden, 0) = %q, want %q", got, CursorNone)
	}
	for handle, want := range known {
		if got := mapCursorHandle(true, handle, known); got != want {
			t.Fatalf("mapCursorHandle(%d) = %q, want %q", handle, got, want)
		}
	}
	if got := mapCursorHandle(true, 9999, known); got != CursorDefault {
		t.Fatalf("mapCursorHandle(unknown) = %q, want %q", got, CursorDefault)
	}
}

func TestResolveCursorShapeFallsBackToFingerprintForCustomNonSharedHandle(t *testing.T) {
	knownHandles := map[uintptr]string{
		100: CursorDefault,
		101: CursorText,
	}
	knownFingerprints := map[uint64]string{
		0xdeadbeef01: CursorText,
		0xdeadbeef02: CursorPointer,
	}
	fpFn := func(h uintptr) (uint64, bool) {
		switch h {
		case 2001:
			return 0xdeadbeef01, true
		case 2002:
			return 0xdeadbeef02, true
		default:
			return 0, false
		}
	}

	// Non-shared / DPI-scaled copy of IDC_IBEAM (handle 2001 != 101): old
	// mapCursorHandle fell back to "default", while fingerprint fallback matches "text".
	if got := mapCursorHandle(true, 2001, knownHandles); got != CursorDefault {
		t.Fatalf("baseline handle-only lookup(2001) = %q, want %q", got, CursorDefault)
	}
	if got := resolveCursorShape(true, 2001, knownHandles, fpFn, knownFingerprints); got != CursorText {
		t.Fatalf("resolveCursorShape(2001) = %q, want %q", got, CursorText)
	}
	if got := resolveCursorShape(true, 2002, knownHandles, fpFn, knownFingerprints); got != CursorPointer {
		t.Fatalf("resolveCursorShape(2002) = %q, want %q", got, CursorPointer)
	}
	if got := resolveCursorShape(false, 2001, knownHandles, fpFn, knownFingerprints); got != CursorNone {
		t.Fatalf("resolveCursorShape(hidden, 2001) = %q, want %q", got, CursorNone)
	}
	if got := resolveCursorShape(true, 9999, knownHandles, fpFn, knownFingerprints); got != CursorDefault {
		t.Fatalf("resolveCursorShape(unknown) = %q, want %q", got, CursorDefault)
	}
}

func TestWin32CursorFlagsVisibleTreatsSuppressedAsVisible(t *testing.T) {
	if win32CursorFlagsVisible(0) {
		t.Fatal("flags=0 (app-hidden cursor) must not be treated as visible")
	}
	if !win32CursorFlagsVisible(win32CursorFlagShowing) {
		t.Fatal("CURSOR_SHOWING (0x1) must be treated as visible")
	}
	if !win32CursorFlagsVisible(win32CursorFlagSuppressed) {
		t.Fatal("CURSOR_SUPPRESSED (0x2) must be treated as visible to match L-224")
	}
	if !win32CursorFlagsVisible(win32CursorFlagShowing | win32CursorFlagSuppressed) {
		t.Fatal("CURSOR_SHOWING|CURSOR_SUPPRESSED must be treated as visible")
	}
}
