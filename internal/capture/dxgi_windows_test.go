//go:build windows

package capture

import (
	"image"
	"testing"
)

func TestMatchDXGIOutputIndexPrefersExactBounds(t *testing.T) {
	candidates := []dxgiOutputCandidate{
		{index: 0, bounds: image.Rect(0, 0, 1920, 1080)},
		{index: 1, bounds: image.Rect(1920, 0, 4480, 1440)},
	}
	got := matchDXGIOutputIndex(candidates, Monitor{ID: 0, Bounds: image.Rect(1920, 0, 4480, 1440)})
	if got != 1 {
		t.Fatalf("matchDXGIOutputIndex = %d, want 1", got)
	}
	fallback := matchDXGIOutputIndex(candidates, Monitor{ID: 1, Bounds: image.Rect(99, 99, 200, 200)})
	if fallback != 1 {
		t.Fatalf("fallback matchDXGIOutputIndex = %d, want 1", fallback)
	}
}

func TestCompositeDXGIPointerMonochromeAndColor(t *testing.T) {
	// 4x4 white background BGRA
	bgra := make([]byte, 4*4*4)
	for i := 0; i < len(bgra); i += 4 {
		bgra[i], bgra[i+1], bgra[i+2], bgra[i+3] = 200, 200, 200, 255
	}
	// 2x1 monochrome cursor (height reported as 2: AND row + XOR row)
	// pixel (0,0): AND=0, XOR=0 -> black
	// pixel (1,0): AND=1, XOR=1 -> inverted (55, 55, 55)
	monoShape := []byte{
		0x40, // AND: bit0=0, bit1=1 (0100_0000)
		0x40, // XOR: bit0=0, bit1=1
	}
	compositeDXGIPointer(bgra, 4, 4, 1, 1, dxgiOutDuplPointerShapeInfo{
		Type:   dxgiOutDuplPointerMonochrome,
		Width:  2,
		Height: 2,
		Pitch:  1,
	}, monoShape)

	p0 := (1*4 + 1) * 4
	if bgra[p0] != 0 || bgra[p0+1] != 0 || bgra[p0+2] != 0 {
		t.Fatalf("monochrome black pixel = %v, want [0 0 0]", bgra[p0:p0+3])
	}
	p1 := (1*4 + 2) * 4
	if bgra[p1] != 55 || bgra[p1+1] != 55 || bgra[p1+2] != 55 {
		t.Fatalf("monochrome xor pixel = %v, want [55 55 55]", bgra[p1:p1+3])
	}

	// Color cursor 1x1 semi-transparent red over (0,0)=200,200,200
	colorShape := []byte{0, 0, 255, 128}
	compositeDXGIPointer(bgra, 4, 4, 0, 0, dxgiOutDuplPointerShapeInfo{
		Type:   dxgiOutDuplPointerColor,
		Width:  1,
		Height: 1,
		Pitch:  4,
	}, colorShape)
	if bgra[2] <= 220 || bgra[0] >= 120 {
		t.Fatalf("color alpha blend pixel = %v", bgra[:4])
	}
}

func TestCompositeDXGIPointerBoundsGuards(t *testing.T) {
	// Truncated frame buffer must not panic.
	compositeDXGIPointer(make([]byte, 8), 4, 4, 0, 0, dxgiOutDuplPointerShapeInfo{
		Type:   dxgiOutDuplPointerColor,
		Width:  2,
		Height: 2,
		Pitch:  8,
	}, make([]byte, 16))

	// Monochrome cursor with pitch smaller than (width+7)/8 must not panic.
	bgra := make([]byte, 4*4*4)
	compositeDXGIPointer(bgra, 4, 4, 0, 0, dxgiOutDuplPointerShapeInfo{
		Type:   dxgiOutDuplPointerMonochrome,
		Width:  16,
		Height: 2,
		Pitch:  1,
	}, []byte{0xFF, 0xFF})
}

func TestDXGISkipUnchangedFrameAndPointerState(t *testing.T) {
	// hideCursor=true + LastPresentTime==0 + hasFrame=true MUST skip (0 bytes copied).
	if !shouldSkipDXGIUnchangedFrame(true, true, 0, true) {
		t.Fatal("hideCursor=true mouse-only update must skip copy")
	}
	if !shouldSkipDXGIUnchangedFrame(true, true, 0, false) {
		t.Fatal("hideCursor=true unchanged update must skip copy")
	}
	// First frame (hasFrame=false) or real desktop present (LastPresentTime!=0) must never skip.
	if shouldSkipDXGIUnchangedFrame(true, false, 0, false) {
		t.Fatal("initial frame must not be skipped")
	}
	if shouldSkipDXGIUnchangedFrame(true, true, 12345, false) {
		t.Fatal("real desktop present must not be skipped")
	}
	// hideCursor=false skips only when pointer position/visibility/shape did not change.
	if !shouldSkipDXGIUnchangedFrame(false, true, 0, false) {
		t.Fatal("hideCursor=false unchanged pointer with LastPresentTime==0 must skip copy")
	}
	if shouldSkipDXGIUnchangedFrame(false, true, 0, true) {
		t.Fatal("hideCursor=false pointer change must emit frame")
	}

	// Pointer state diff checks.
	if dxgiPointerStateChanged(true, true, 100, 200, 100, 200, 0) {
		t.Fatal("identical visible pointer must report unchanged")
	}
	if dxgiPointerStateChanged(false, false, 100, 200, 300, 400, 0) {
		t.Fatal("hidden pointer position delta without shape change must report unchanged")
	}
	if !dxgiPointerStateChanged(true, true, 100, 200, 101, 200, 0) {
		t.Fatal("visible pointer move must report changed")
	}
	if !dxgiPointerStateChanged(false, true, 100, 200, 100, 200, 0) {
		t.Fatal("pointer visibility toggle must report changed")
	}
	if !dxgiPointerStateChanged(true, true, 100, 200, 100, 200, 64) {
		t.Fatal("pointer shape update must report changed")
	}

	// Cursor compositing fast-path guard: only visible hardware pointers need s.lastBGRA compositing.
	if dxgiNeedsCursorComposite(true, true, true) {
		t.Fatal("hideCursor=true must never composite cursor")
	}
	if dxgiNeedsCursorComposite(false, false, true) {
		t.Fatal("hidden pointer (pointerVis=false) must skip cursor composite and double copy")
	}
	if dxgiNeedsCursorComposite(false, true, false) {
		t.Fatal("missing pointer shape (hasPointer=false) must skip cursor composite")
	}
	if !dxgiNeedsCursorComposite(false, true, true) {
		t.Fatal("visible hardware pointer must composite cursor")
	}
	// Backbuffer bypass guard: only hideCursor=true may skip maintaining s.lastBGRA,
	// so hidden->visible cursor transitions with LastPresentTime==0 always have a
	// fresh clean desktop copy.
	if !dxgiShouldBypassBackbuffer(true) {
		t.Fatal("hideCursor=true should bypass backbuffer copy")
	}
	if dxgiShouldBypassBackbuffer(false) {
		t.Fatal("hideCursor=false must keep s.lastBGRA updated even when cursor is transiently hidden")
	}
}

func TestDXGICheckStaleDXGIPointerAndSyncFallbackSingleQueryAndDemotion(t *testing.T) {
	queries := 0
	cur := dxgiWin32CursorInfo{
		Flags:       dxgiWin32CursorShowing,
		PtScreenPos: dxgiPoint{X: 400, Y: 300},
	}
	s := &DXGIDisplayStream{
		Width:           1920,
		Height:          1080,
		bounds:          image.Rect(0, 0, 1920, 1080),
		hasFrame:        true,
		pointerVis:      true,
		seenDXGIVisible: true,
		hasPointer:      true,
		queryCursorFn: func() (dxgiWin32CursorInfo, bool) {
			queries++
			return cur, true
		},
	}

	// 1. Baseline observation: single query, no demotion.
	demoted, fbChanged := s.checkStaleDXGIPointerAndSyncFallbackOnWorker()
	if demoted || fbChanged || queries != 1 || !s.pointerVis {
		t.Fatalf("baseline call = (demoted=%v fbChanged=%v queries=%d ptrVis=%v), want (false false 1 true)", demoted, fbChanged, queries, s.pointerVis)
	}

	// 2. Stationary cursor: single query, no demotion.
	demoted, fbChanged = s.checkStaleDXGIPointerAndSyncFallbackOnWorker()
	if demoted || fbChanged || queries != 2 || !s.pointerVis {
		t.Fatalf("stationary call = (demoted=%v fbChanged=%v queries=%d ptrVis=%v), want (false false 2 true)", demoted, fbChanged, queries, s.pointerVis)
	}

	// 3. Win32 cursor moves on-monitor with CURSOR_SUPPRESSED (0x2): demotes stale
	// DXGI pointer and populates Win32 fallback in ONE GetCursorInfo query.
	cur = dxgiWin32CursorInfo{
		Flags:       dxgiWin32CursorSuppressed,
		PtScreenPos: dxgiPoint{X: 460, Y: 320},
	}
	demoted, fbChanged = s.checkStaleDXGIPointerAndSyncFallbackOnWorker()
	if !demoted || !fbChanged || queries != 3 || s.pointerVis || s.seenDXGIVisible || s.hasPointer || !s.fallbackVis || len(s.fallbackBGRA) == 0 {
		t.Fatalf("demote call = (demoted=%v fbChanged=%v queries=%d ptrVis=%v seen=%v hasPtr=%v fbVis=%v bgraLen=%d)", demoted, fbChanged, queries, s.pointerVis, s.seenDXGIVisible, s.hasPointer, s.fallbackVis, len(s.fallbackBGRA))
	}
}
