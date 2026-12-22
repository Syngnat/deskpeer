package agentapp

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/input"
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
