package capture

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDXGISlicedAcquireEliminatesWin32CursorTimeoutStall(t *testing.T) {
	// 1. Policy matrix.
	if shouldUseSlicedAcquireForDXGIWin32Cursor(false, false, false, false, false, false) {
		t.Fatal("before initial frame (hasFrame=false), must not slice AcquireNextFrame")
	}
	if shouldUseSlicedAcquireForDXGIWin32Cursor(true, true, false, false, false, false) {
		t.Fatal("hideCursor=true without toggle must keep single blocking AcquireNextFrame")
	}
	if !shouldUseSlicedAcquireForDXGIWin32Cursor(true, true, true, false, false, false) {
		t.Fatal("live HideCursor toggleEmit must probe AcquireNextFrame(0) immediately")
	}
	if !shouldUseSlicedAcquireForDXGIWin32Cursor(false, true, false, false, false, false) {
		t.Fatal("unseen DXGI hardware pointer with hideCursor=false must use sliced Win32 cursor acquire")
	}
	if !shouldUseSlicedAcquireForDXGIWin32Cursor(false, true, false, false, true, true) {
		t.Fatal("active Win32 fallback with hideCursor=false must use sliced Win32 cursor acquire")
	}
	if shouldUseSlicedAcquireForDXGIWin32Cursor(false, true, false, true, true, false) {
		t.Fatal("active DXGI hardware pointer without toggle must not slice")
	}

	// 2. Adaptive slice selection: 2 ms while active or toggling, 10 ms when idle.
	tStart := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	if got := selectDXGIWin32CursorAcquireSliceMs(tStart, time.Time{}, true); got != dxgiWin32CursorAcquireSliceMs {
		t.Fatalf("toggleEmit slice = %d, want %d", got, dxgiWin32CursorAcquireSliceMs)
	}
	if got := selectDXGIWin32CursorAcquireSliceMs(tStart, time.Time{}, false); got != dxgiWin32CursorIdleSliceMs {
		t.Fatalf("initial idle slice = %d, want %d", got, dxgiWin32CursorIdleSliceMs)
	}
	if got := selectDXGIWin32CursorAcquireSliceMs(tStart.Add(100*time.Millisecond), tStart, false); got != dxgiWin32CursorAcquireSliceMs {
		t.Fatalf("active motion slice = %d, want %d", got, dxgiWin32CursorAcquireSliceMs)
	}
	if got := selectDXGIWin32CursorAcquireSliceMs(tStart.Add(dxgiWin32CursorActiveWindow), tStart, false); got != dxgiWin32CursorIdleSliceMs {
		t.Fatalf("post-active idle slice = %d, want %d", got, dxgiWin32CursorIdleSliceMs)
	}

	// 3. Continuous remote mouse motion over static desktop emits at 0 ms (no 21 ms stall).
	tNow := tStart
	var waits []uint32
	produced, err := runDXGISlicedAcquire(
		21,
		true,
		dxgiWin32CursorAcquireSliceMs,
		func() time.Time { return tNow },
		func() bool { return false },
		func(waitMs uint32) (dxgiAcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			tNow = tNow.Add(time.Duration(waitMs) * time.Millisecond)
			return dxgiAcquireTimeout, nil
		},
		func() (bool, error) { return true, nil },
	)
	if err != nil || !produced || !slices.Equal(waits, []uint32{0}) {
		t.Fatalf("instant Win32 move = (produced=%v, err=%v, waits=%v), want (true, nil, [0])", produced, err, waits)
	}

	// 4. Active motion 3 ms into a 21 ms wait wakes at 4 ms instead of 21 ms.
	tNow = tStart
	waits = nil
	produced, err = runDXGISlicedAcquire(
		21,
		true,
		dxgiWin32CursorAcquireSliceMs,
		func() time.Time { return tNow },
		func() bool { return false },
		func(waitMs uint32) (dxgiAcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			tNow = tNow.Add(time.Duration(waitMs) * time.Millisecond)
			return dxgiAcquireTimeout, nil
		},
		func() (bool, error) { return tNow.Sub(tStart) >= 3*time.Millisecond, nil },
	)
	if err != nil || !produced || !slices.Equal(waits, []uint32{0, 2, 2}) {
		t.Fatalf("mid-wait Win32 move = (produced=%v, err=%v, waits=%v), want (true, nil, [0 2 2])", produced, err, waits)
	}

	// 5. Completely idle desktop with idle 10 ms slice exhausts 21 ms in 4 probes.
	tNow = tStart
	waits = nil
	produced, err = runDXGISlicedAcquire(
		21,
		true,
		dxgiWin32CursorIdleSliceMs,
		func() time.Time { return tNow },
		func() bool { return false },
		func(waitMs uint32) (dxgiAcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			tNow = tNow.Add(time.Duration(waitMs) * time.Millisecond)
			return dxgiAcquireTimeout, nil
		},
		func() (bool, error) { return false, nil },
	)
	if err != nil || produced || !slices.Equal(waits, []uint32{0, 10, 10, 1}) {
		t.Fatalf("idle full-budget timeout = (produced=%v, err=%v, waits=%v), want (false, nil, [0 10 10 1])", produced, err, waits)
	}

	// 6. Unsliced path preserves single AcquireNextFrame(timeoutMs).
	waits = nil
	produced, err = runDXGISlicedAcquire(
		21,
		false,
		dxgiWin32CursorAcquireSliceMs,
		func() time.Time { return tNow },
		func() bool { return false },
		func(waitMs uint32) (dxgiAcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			return dxgiAcquireTimeout, nil
		},
		func() (bool, error) { return false, nil },
	)
	if err != nil || produced || !slices.Equal(waits, []uint32{21}) {
		t.Fatalf("unsliced path = (produced=%v, err=%v, waits=%v), want (false, nil, [21])", produced, err, waits)
	}

	// 7. timeoutMs == 0 with sliced=true runs exactly one 0 ms probe.
	waits = nil
	produced, err = runDXGISlicedAcquire(
		0,
		true,
		dxgiWin32CursorAcquireSliceMs,
		func() time.Time { return tStart },
		func() bool { return false },
		func(waitMs uint32) (dxgiAcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			return dxgiAcquireTimeout, nil
		},
		func() (bool, error) { return false, nil },
	)
	if err != nil || produced || !slices.Equal(waits, []uint32{0}) {
		t.Fatalf("timeoutMs=0 sliced = (produced=%v, err=%v, waits=%v), want (false, nil, [0])", produced, err, waits)
	}

	// 8. dxgiAcquireSkipped caps at dxgiMaxSlicedAcquireSkips without spinning.
	tNow = tStart
	waits = nil
	produced, err = runDXGISlicedAcquire(
		21,
		true,
		dxgiWin32CursorAcquireSliceMs,
		func() time.Time { return tNow },
		func() bool { return false },
		func(waitMs uint32) (dxgiAcquireAttemptOutcome, error) {
			waits = append(waits, waitMs)
			tNow = tNow.Add(time.Duration(waitMs) * time.Millisecond)
			return dxgiAcquireSkipped, nil
		},
		func() (bool, error) { return false, nil },
	)
	if err != nil || produced || len(waits) != dxgiMaxSlicedAcquireSkips {
		t.Fatalf("skipped cap = (produced=%v, err=%v, waits=%v), want (false, nil, len=%d)", produced, err, waits, dxgiMaxSlicedAcquireSkips)
	}

	// 9. isClosed() stops immediately without invoking tryAcquire.
	calls := 0
	produced, err = runDXGISlicedAcquire(
		21,
		true,
		dxgiWin32CursorAcquireSliceMs,
		func() time.Time { return tStart },
		func() bool { return true },
		func(waitMs uint32) (dxgiAcquireAttemptOutcome, error) {
			calls++
			return dxgiAcquireTimeout, nil
		},
		func() (bool, error) { return false, nil },
	)
	if err != nil || produced || calls != 0 {
		t.Fatalf("isClosed = (produced=%v, err=%v, calls=%d), want (false, nil, 0)", produced, err, calls)
	}

	// 10. Stale DXGI pointer tracker matrix: SHOWING, SUPPRESSED (0x2), resets.
	var tracker dxgiStalePointerTracker
	if tracker.observeNoDXGIMouseUpdate(true, true, dxgiWin32CursorShowing, 100, 200) {
		t.Fatal("first observation must only record baseline")
	}
	if tracker.observeNoDXGIMouseUpdate(true, true, dxgiWin32CursorShowing, 100, 200) {
		t.Fatal("stationary cursor must not demote DXGI pointer")
	}
	if !tracker.observeNoDXGIMouseUpdate(true, true, dxgiWin32CursorShowing, 140, 200) {
		t.Fatal("moved Win32 cursor without DXGI update must demote stale DXGI pointer")
	}
	if tracker.observeNoDXGIMouseUpdate(true, true, dxgiWin32CursorSuppressed, 200, 200) {
		t.Fatal("post-demotion observation must establish fresh baseline")
	}
	if !tracker.observeNoDXGIMouseUpdate(true, true, dxgiWin32CursorSuppressed, 210, 200) {
		t.Fatal("CURSOR_SUPPRESSED movement without DXGI update must demote stale DXGI pointer")
	}
	_ = tracker.observeNoDXGIMouseUpdate(true, true, dxgiWin32CursorShowing, 300, 200)
	if tracker.observeNoDXGIMouseUpdate(true, false, dxgiWin32CursorShowing, 320, 200) {
		t.Fatal("win32OK=false must reset baseline without demoting")
	}
	if tracker.observeNoDXGIMouseUpdate(true, true, dxgiWin32CursorShowing, 330, 200) {
		t.Fatal("after win32OK=false reset, next observation must re-baseline")
	}
	tracker.reset()
	if tracker.observeNoDXGIMouseUpdate(true, true, dxgiWin32CursorShowing, 360, 200) {
		t.Fatal("after reset() on DXGI LastMouseUpdateTime, next observation must re-baseline")
	}

	// 11. Static wiring contract on dxgi_windows.go.
	srcBytes, rerr := os.ReadFile("dxgi_windows.go")
	if rerr != nil {
		t.Fatalf("read dxgi_windows.go: %v", rerr)
	}
	src := string(srcBytes)
	for _, needle := range []string{
		"shouldUseSlicedAcquireForDXGIWin32Cursor(",
		"selectDXGIWin32CursorAcquireSliceMs(",
		"runDXGISlicedAcquire(",
		"checkStaleDXGIPointerAndSyncFallbackOnWorker()",
		"staleDXGIPtr.reset()",
		"cursorToggleEmitPending.Store(true)",
	} {
		if !strings.Contains(src, needle) {
			t.Fatalf("dxgi_windows.go missing %q", needle)
		}
	}
}
