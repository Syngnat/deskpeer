package agentapp

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestIsMobileControllerOSAndPrimaryMouseRelease(t *testing.T) {
	for _, osName := range []string{"android", "Android", "iOS", "ios", " ios "} {
		if !isMobileControllerOS(osName) {
			t.Fatalf("isMobileControllerOS(%q) = false, want true", osName)
		}
	}
	for _, osName := range []string{"", "darwin", "windows", "linux", "web"} {
		if isMobileControllerOS(osName) {
			t.Fatalf("isMobileControllerOS(%q) = true, want false", osName)
		}
	}

	if !isPrimaryMouseRelease(input.Event{Type: "mouse", Action: "up", Button: "left"}) {
		t.Fatal("left mouse up must trigger focus probe")
	}
	if !isPrimaryMouseRelease(input.Event{Type: "mouse", Action: "up"}) {
		t.Fatal("default mouse up must trigger focus probe")
	}
	for _, ev := range []input.Event{
		{Type: "mouse", Action: "down", Button: "left"},
		{Type: "mouse", Action: "move"},
		{Type: "mouse", Action: "up", Button: "right"},
		{Type: "mouse", Action: "wheel", Delta: 120},
		{Type: "key", Action: "up", Key: "a"},
	} {
		if isPrimaryMouseRelease(ev) {
			t.Fatalf("isPrimaryMouseRelease(%+v) = true, want false", ev)
		}
	}
}

func TestTextInputFocusProberEmitsOnceOnDelayedChromiumUIAWakeup(t *testing.T) {
	tickCh := make(chan time.Time, 4)
	var probes atomic.Int32
	var sends atomic.Int32
	sentCh := make(chan struct{}, 2)

	prober := &textInputFocusProber{
		delays: []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond},
		afterFn: func(time.Duration) <-chan time.Time {
			return tickCh
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	prober.schedule(ctx, func() (bool, bool) {
		n := probes.Add(1)
		// First probe triggers Chromium's lazy WM_GETOBJECT wakeup and returns false;
		// second probe sees the newly focused <input> and returns true.
		return n >= 2, true
	}, func() {
		sends.Add(1)
		sentCh <- struct{}{}
	})

	tickCh <- time.Now()
	tickCh <- time.Now()

	select {
	case <-sentCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected ControlTextInputFocus emit after second probe")
	}

	// Extra ticks must not trigger further probes or duplicate emits.
	tickCh <- time.Now()
	time.Sleep(20 * time.Millisecond)
	if got := sends.Load(); got != 1 {
		t.Fatalf("send count = %d, want 1", got)
	}
	if got := probes.Load(); got != 2 {
		t.Fatalf("probe count = %d, want 2 (stop immediately after positive match)", got)
	}
}

func TestTextInputFocusProberCoalescesRapidClicksAndCancelsOnClose(t *testing.T) {
	step1 := make(chan time.Time)
	step2 := make(chan time.Time)
	var callIdx atomic.Int32
	var sends atomic.Int32
	sentCh := make(chan struct{}, 2)

	prober := &textInputFocusProber{
		delays: []time.Duration{time.Millisecond},
		afterFn: func(time.Duration) <-chan time.Time {
			if callIdx.Add(1) == 1 {
				return step1
			}
			return step2
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Click 1 would have emitted, but click 2 supersedes it before its timer fires.
	prober.schedule(ctx, func() (bool, bool) { return true, true }, func() {
		sends.Add(10)
	})
	prober.schedule(ctx, func() (bool, bool) { return true, true }, func() {
		sends.Add(1)
		sentCh <- struct{}{}
	})

	close(step1)
	close(step2)

	select {
	case <-sentCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected second click's probe to emit")
	}
	if got := sends.Load(); got != 1 {
		t.Fatalf("sends = %d, want 1 (superseded first click must not emit)", got)
	}

	// Cancelled parent context must not emit.
	cancel()
	prober.schedule(ctx, func() (bool, bool) { return true, true }, func() {
		sends.Add(100)
	})
	if got := sends.Load(); got != 1 {
		t.Fatalf("sends after cancel = %d, want 1", got)
	}
}

func TestDefaultTextFocusProbeDelaysCoverLockScreenTransitionWithinTapWindow(t *testing.T) {
	if len(defaultTextFocusProbeDelays) < 4 {
		t.Fatalf("defaultTextFocusProbeDelays len = %d, want >= 4", len(defaultTextFocusProbeDelays))
	}
	if defaultTextFocusProbeDelays[0] > 50*time.Millisecond {
		t.Fatalf("first probe delay = %v, want <= 50ms", defaultTextFocusProbeDelays[0])
	}
	var total time.Duration
	for _, d := range defaultTextFocusProbeDelays {
		total += d
	}
	if total < 700*time.Millisecond || total >= 1100*time.Millisecond {
		t.Fatalf("cumulative probe delay = %v, want [700ms, 1100ms) inside mobile 1200ms tap window", total)
	}
}

func TestBuildTextInputFocusQueryAndDynamicLockStateReevaluation(t *testing.T) {
	qAbs := buildTextInputFocusQuery(input.Event{Type: "mouse", Action: "up", Button: "left", X: 0.12, Y: 0.28}, false)
	if !qAbs.HasPoint || qAbs.UseCursorPos || qAbs.AllowNonHitFocus || qAbs.NormX != 0.12 || qAbs.NormY != 0.28 {
		t.Fatalf("unexpected absolute unlocked query: %+v", qAbs)
	}

	qRel := buildTextInputFocusQuery(input.Event{Type: "mouse", Action: "up", Button: "left", Relative: true}, false)
	if qRel.HasPoint || !qRel.UseCursorPos || qRel.AllowNonHitFocus {
		t.Fatalf("unexpected relative unlocked query: %+v", qRel)
	}

	qLocked := buildTextInputFocusQuery(input.Event{Type: "mouse", Action: "up", Button: "left", X: 0.5, Y: 0.3}, true)
	if !qLocked.AllowNonHitFocus {
		t.Fatalf("expected locked query to set AllowNonHitFocus=true: %+v", qLocked)
	}

	// Simulate clicking the lock-screen submit arrow while locked (probe 1),
	// then Windows/macOS unlocking before probe 2 reveals Feishu with its
	// bottom-right composer focused: AllowNonHitFocus must re-evaluate to false
	// on probe 2 so Feishu does not spuriously summon the mobile IME.
	origSupported := focusedTextInputSupportedFn
	origLocked := hostScreenLockedFn
	origProbe := focusedTextInputAtFn
	defer func() {
		focusedTextInputSupportedFn = origSupported
		hostScreenLockedFn = origLocked
		focusedTextInputAtFn = origProbe
	}()

	focusedTextInputSupportedFn = func() bool { return true }
	var locked atomic.Bool
	locked.Store(true)
	hostScreenLockedFn = locked.Load

	var queriesMu sync.Mutex
	var queries []input.TextInputFocusQuery
	var probeCount atomic.Int32
	probeDone := make(chan int32, 4)
	focusedTextInputAtFn = func(q input.TextInputFocusQuery) (bool, bool) {
		queriesMu.Lock()
		queries = append(queries, q)
		queriesMu.Unlock()
		n := probeCount.Add(1)
		probeDone <- n
		if n == 1 {
			// Still dismissing lock screen on probe 1; unlock completes right after.
			locked.Store(false)
			return false, true
		}
		// Unlocked desktop now has Feishu composer focused far from click (0.12, 0.28).
		return q.AllowNonHitFocus, true
	}

	tickCh := make(chan time.Time, 4)
	var emitted atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s := &liveSession{
		ctx:          ctx,
		controllerOS: "ios",
		permissions:  protocol.Permissions{Screen: true, Mouse: true, Keyboard: true},
		textFocusProber: textInputFocusProber{
			delays: []time.Duration{time.Millisecond, time.Millisecond},
			afterFn: func(time.Duration) <-chan time.Time {
				return tickCh
			},
			sendFn: func() {
				emitted.Add(1)
			},
		},
	}

	clickEv := input.Event{Type: "mouse", Action: "up", Button: "left", X: 0.12, Y: 0.28}
	s.maybeProbeTextInputFocusAfterClick(clickEv)

	tickCh <- time.Now()
	if n := <-probeDone; n != 1 {
		t.Fatalf("probe 1 seq = %d, want 1", n)
	}
	tickCh <- time.Now()
	if n := <-probeDone; n != 2 {
		t.Fatalf("probe 2 seq = %d, want 2", n)
	}

	queriesMu.Lock()
	gotQueries := append([]input.TextInputFocusQuery(nil), queries...)
	queriesMu.Unlock()
	if len(gotQueries) != 2 {
		t.Fatalf("query count = %d, want 2", len(gotQueries))
	}
	if !gotQueries[0].AllowNonHitFocus {
		t.Fatalf("probe 1 expected AllowNonHitFocus=true while locked, got %+v", gotQueries[0])
	}
	if gotQueries[1].AllowNonHitFocus {
		t.Fatalf("probe 2 expected AllowNonHitFocus=false after unlock, got %+v", gotQueries[1])
	}
	if gotQueries[1].NormX != 0.12 || gotQueries[1].NormY != 0.28 || !gotQueries[1].HasPoint {
		t.Fatalf("probe 2 lost click coordinates: %+v", gotQueries[1])
	}
	if got := emitted.Load(); got != 0 {
		t.Fatalf("emitted = %d, want 0 (unlocked desktop must not spuriously open IME)", got)
	}

	// Verify lock-screen wallpaper tap still emits when AllowNonHitFocus stays true.
	locked.Store(true)
	emitCh := make(chan struct{}, 1)
	s.textFocusProber.sendFn = func() {
		emitted.Add(1)
		emitCh <- struct{}{}
	}
	focusedTextInputAtFn = func(q input.TextInputFocusQuery) (bool, bool) {
		return q.AllowNonHitFocus, true
	}
	s.maybeProbeTextInputFocusAfterClick(input.Event{Type: "mouse", Action: "up", Button: "left", X: 0.5, Y: 0.3})
	tickCh <- time.Now()
	select {
	case <-emitCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected lock-screen wallpaper tap to still emit ControlTextInputFocus")
	}
	if got := emitted.Load(); got != 1 {
		t.Fatalf("emitted after lock-screen tap = %d, want 1", got)
	}
}
