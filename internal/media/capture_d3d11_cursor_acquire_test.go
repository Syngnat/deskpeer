package media

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestD3D11SlicedAcquireEliminatesWin32CursorTimeoutStall(t *testing.T) {
	// 1. Policy matrix for shouldUseSlicedAcquireForWin32Cursor.
	if shouldUseSlicedAcquireForWin32Cursor(false, false, false, false, false, false) {
		t.Fatal("before initial frame (hasFrame=false), must not slice AcquireNextFrame")
	}
	if shouldUseSlicedAcquireForWin32Cursor(true, true, false, false, false, false) {
		t.Fatal("hideCursor=true without toggle must keep single blocking AcquireNextFrame")
	}
	if !shouldUseSlicedAcquireForWin32Cursor(true, true, true, false, false, false) {
		t.Fatal("live HideCursor toggleEmit must probe AcquireNextFrame(0) immediately")
	}
	if !shouldUseSlicedAcquireForWin32Cursor(false, true, false, false, false, false) {
		t.Fatal("unseen DXGI hardware pointer with hideCursor=false must use sliced Win32 cursor acquire")
	}
	if !shouldUseSlicedAcquireForWin32Cursor(false, true, false, false, true, true) {
		t.Fatal("active Win32 fallback with hideCursor=false must use sliced Win32 cursor acquire")
	}
	if shouldUseSlicedAcquireForWin32Cursor(false, true, false, true, true, false) {
		t.Fatal("active DXGI hardware pointer without toggle must not slice")
	}

	// 2. Adaptive slice selection: 2 ms while moving or toggling, 10 ms when idle (> 250 ms).
	tBase := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	if got := selectD3D11Win32CursorAcquireSliceMs(tBase, time.Time{}, true); got != d3d11Win32CursorAcquireSliceMs {
		t.Fatalf("toggleEmit slice = %d, want %d", got, d3d11Win32CursorAcquireSliceMs)
	}
	if got := selectD3D11Win32CursorAcquireSliceMs(tBase, time.Time{}, false); got != d3d11Win32CursorIdleSliceMs {
		t.Fatalf("initial idle slice = %d, want %d", got, d3d11Win32CursorIdleSliceMs)
	}
	if got := selectD3D11Win32CursorAcquireSliceMs(tBase.Add(100*time.Millisecond), tBase, false); got != d3d11Win32CursorAcquireSliceMs {
		t.Fatalf("active motion slice = %d, want %d", got, d3d11Win32CursorAcquireSliceMs)
	}
	if got := selectD3D11Win32CursorAcquireSliceMs(tBase.Add(d3d11Win32CursorActiveWindow), tBase, false); got != d3d11Win32CursorIdleSliceMs {
		t.Fatalf("post-active idle slice = %d, want %d", got, d3d11Win32CursorIdleSliceMs)
	}

	// 3. When the Win32 cursor already moved (continuous remote mouse motion over
	// a static Windows 11 desktop), sliced acquire probes AcquireNextFrame(0)
	// and emits at 0 ms instead of blocking the full 21 ms timeout.
	tNow := tBase
	var waits []uint32
	produced, timedOutAll, err := runD3D11SlicedAcquire(
		21,
		true,
		d3d11Win32CursorAcquireSliceMs,
		func() time.Time { return tNow },
		func() bool { return false },
		func(waitMs uint32) (d3d11AcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			tNow = tNow.Add(time.Duration(waitMs) * time.Millisecond)
			return d3d11AcquireTimeout, nil
		},
		func() (bool, error) {
			return true, nil
		},
	)
	if err != nil || !produced || timedOutAll || !slices.Equal(waits, []uint32{0}) {
		t.Fatalf("instant Win32 move = (produced=%v, timedOut=%v, err=%v, waits=%v), want (true, false, nil, [0])", produced, timedOutAll, err, waits)
	}

	// 4. When mouse starts moving 3 ms into a 21 ms wait during active slicing,
	// wakes at 4 ms (waits: 0, 2, 2) instead of stalling the full 21 ms.
	tNow = tBase
	waits = nil
	produced, timedOutAll, err = runD3D11SlicedAcquire(
		21,
		true,
		d3d11Win32CursorAcquireSliceMs,
		func() time.Time { return tNow },
		func() bool { return false },
		func(waitMs uint32) (d3d11AcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			tNow = tNow.Add(time.Duration(waitMs) * time.Millisecond)
			return d3d11AcquireTimeout, nil
		},
		func() (bool, error) {
			return tNow.Sub(tBase) >= 3*time.Millisecond, nil
		},
	)
	if err != nil || !produced || timedOutAll || !slices.Equal(waits, []uint32{0, 2, 2}) {
		t.Fatalf("mid-wait active Win32 move = (produced=%v, timedOut=%v, err=%v, waits=%v), want (true, false, nil, [0 2 2])", produced, timedOutAll, err, waits)
	}

	// 5. Completely idle desktop with idle 10 ms slice exhausts full 21 ms budget
	// in only 4 probes ([0, 10, 10, 1]) instead of 12 probes at 500 Hz.
	tNow = tBase
	waits = nil
	produced, timedOutAll, err = runD3D11SlicedAcquire(
		21,
		true,
		d3d11Win32CursorIdleSliceMs,
		func() time.Time { return tNow },
		func() bool { return false },
		func(waitMs uint32) (d3d11AcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			tNow = tNow.Add(time.Duration(waitMs) * time.Millisecond)
			return d3d11AcquireTimeout, nil
		},
		func() (bool, error) { return false, nil },
	)
	if err != nil || produced || !timedOutAll || !slices.Equal(waits, []uint32{0, 10, 10, 1}) {
		t.Fatalf("idle full-budget timeout = (produced=%v, timedOut=%v, err=%v, waits=%v), want (false, true, nil, [0 10 10 1])", produced, timedOutAll, err, waits)
	}

	// 6. Unsliced path (hideCursor=true without toggle) preserves single AcquireNextFrame(timeoutMs).
	waits = nil
	produced, timedOutAll, err = runD3D11SlicedAcquire(
		21,
		false,
		d3d11Win32CursorAcquireSliceMs,
		func() time.Time { return tNow },
		func() bool { return false },
		func(waitMs uint32) (d3d11AcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			return d3d11AcquireTimeout, nil
		},
		func() (bool, error) { return false, nil },
	)
	if err != nil || produced || !timedOutAll || !slices.Equal(waits, []uint32{21}) {
		t.Fatalf("unsliced path = (produced=%v, timedOut=%v, err=%v, waits=%v), want (false, true, nil, [21])", produced, timedOutAll, err, waits)
	}

	// 7. timeoutMs == 0 with sliced=true runs exactly one 0 ms probe and returns timedOutAll=true if unchanged.
	tNow = tBase
	waits = nil
	produced, timedOutAll, err = runD3D11SlicedAcquire(
		0,
		true,
		d3d11Win32CursorAcquireSliceMs,
		func() time.Time { return tNow },
		func() bool { return false },
		func(waitMs uint32) (d3d11AcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			return d3d11AcquireTimeout, nil
		},
		func() (bool, error) { return false, nil },
	)
	if err != nil || produced || !timedOutAll || !slices.Equal(waits, []uint32{0}) {
		t.Fatalf("timeoutMs=0 sliced = (produced=%v, timedOut=%v, err=%v, waits=%v), want (false, true, nil, [0])", produced, timedOutAll, err, waits)
	}

	// 8. d3d11AcquireSkipped caps at d3d11MaxSlicedAcquireSkips without spinning.
	tNow = tBase
	waits = nil
	produced, timedOutAll, err = runD3D11SlicedAcquire(
		21,
		true,
		d3d11Win32CursorAcquireSliceMs,
		func() time.Time { return tNow },
		func() bool { return false },
		func(waitMs uint32) (d3d11AcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			tNow = tNow.Add(time.Duration(waitMs) * time.Millisecond)
			return d3d11AcquireSkipped, nil
		},
		func() (bool, error) { return false, nil },
	)
	if err != nil || produced || timedOutAll || len(waits) != d3d11MaxSlicedAcquireSkips {
		t.Fatalf("skipped cap = (produced=%v, timedOut=%v, err=%v, waits=%v), want (false, false, nil, len=%d)", produced, timedOutAll, err, waits, d3d11MaxSlicedAcquireSkips)
	}

	// 9. isClosed() stops immediately without invoking tryAcquire.
	calls := 0
	produced, timedOutAll, err = runD3D11SlicedAcquire(
		21,
		true,
		d3d11Win32CursorAcquireSliceMs,
		func() time.Time { return tBase },
		func() bool { return true },
		func(waitMs uint32) (d3d11AcquireAttemptOutcome, error) {
			calls++
			return d3d11AcquireTimeout, nil
		},
		func() (bool, error) { return false, nil },
	)
	if err != nil || produced || timedOutAll || calls != 0 {
		t.Fatalf("isClosed = (produced=%v, timedOut=%v, err=%v, calls=%d), want (false, false, nil, 0)", produced, timedOutAll, err, calls)
	}

	// 10. Stale DXGI pointer tracker matrix: SHOWING, SUPPRESSED (0x2), win32OK=false,
	// flags=0, dxgiVisible=false, and reset() on live DXGI mouse updates.
	var tracker d3d11StaleDXGIPointerTracker
	if tracker.observeNoDXGIMouseUpdate(true, true, win32CursorShowing, 500, 400) {
		t.Fatal("first observation must only record baseline Win32 position")
	}
	if tracker.observeNoDXGIMouseUpdate(true, true, win32CursorShowing, 500, 400) {
		t.Fatal("stationary cursor must not demote DXGI hardware pointer")
	}
	if !tracker.observeNoDXGIMouseUpdate(true, true, win32CursorShowing, 520, 400) {
		t.Fatal("Win32 cursor movement without DXGI LastMouseUpdateTime must demote stale DXGI pointer")
	}
	// CURSOR_SUPPRESSED (0x2) must also track and demote when coordinates move.
	if tracker.observeNoDXGIMouseUpdate(true, true, win32CursorSuppressed, 600, 400) {
		t.Fatal("post-demotion observation should establish fresh baseline")
	}
	if !tracker.observeNoDXGIMouseUpdate(true, true, win32CursorSuppressed, 610, 400) {
		t.Fatal("CURSOR_SUPPRESSED movement without DXGI LastMouseUpdateTime must demote stale DXGI pointer")
	}
	// win32OK=false, flags=0, or dxgiVisible=false must reset baseline rather than falsely demote.
	_ = tracker.observeNoDXGIMouseUpdate(true, true, win32CursorShowing, 700, 400)
	if tracker.observeNoDXGIMouseUpdate(true, false, win32CursorShowing, 750, 400) {
		t.Fatal("win32OK=false must reset baseline without demoting")
	}
	if tracker.observeNoDXGIMouseUpdate(true, true, win32CursorShowing, 760, 400) {
		t.Fatal("after win32OK=false reset, next observation must re-baseline")
	}
	if tracker.observeNoDXGIMouseUpdate(true, true, 0, 770, 400) {
		t.Fatal("flags=0 (app-hidden cursor) must reset baseline without demoting")
	}
	if tracker.observeNoDXGIMouseUpdate(true, true, win32CursorShowing, 780, 400) {
		t.Fatal("after flags=0 reset, next observation must re-baseline")
	}
	if tracker.observeNoDXGIMouseUpdate(false, true, win32CursorShowing, 790, 400) {
		t.Fatal("dxgiVisible=false must reset baseline without demoting")
	}
	if tracker.observeNoDXGIMouseUpdate(true, true, win32CursorShowing, 800, 400) {
		t.Fatal("after dxgiVisible=false reset, next observation must re-baseline")
	}
	tracker.reset()
	if tracker.observeNoDXGIMouseUpdate(true, true, win32CursorShowing, 850, 400) {
		t.Fatal("after reset() on DXGI LastMouseUpdateTime, next observation must re-baseline without demoting")
	}

	// 11. Static wiring contract: capture_d3d11_windows.go uses adaptive slice,
	// active+timeout stale demotion, and fail-safe toggleEmit preservation.
	srcBytes, rerr := os.ReadFile("capture_d3d11_windows.go")
	if rerr != nil {
		t.Fatalf("read capture_d3d11_windows.go: %v", rerr)
	}
	src := string(srcBytes)
	for _, needle := range []string{
		"shouldUseSlicedAcquireForWin32Cursor(",
		"selectD3D11Win32CursorAcquireSliceMs(",
		"runD3D11SlicedAcquire(",
		"checkStaleDXGIPointerAndSyncFallbackOnWorker()",
		"staleDXGIPtr.reset()",
		"cursorToggleEmitPending.Store(true)",
	} {
		if !strings.Contains(src, needle) {
			t.Fatalf("capture_d3d11_windows.go missing %q", needle)
		}
	}
}
