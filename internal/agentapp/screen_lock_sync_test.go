package agentapp

import (
	"context"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

func TestRunScreenLockSyncLoopInitialLockedAndTransitions(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	ticks := make(chan time.Time)

	var locked atomic.Bool
	locked.Store(true)

	sentCh := make(chan bool, 8)
	var (
		mu   sync.Mutex
		sent []bool
	)
	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		runScreenLockSyncLoop(ctx, done, ticks, locked.Load, func(v bool) bool {
			mu.Lock()
			sent = append(sent, v)
			mu.Unlock()
			sentCh <- v
			return true
		})
	}()

	// Initial check while already locked must emit true immediately.
	select {
	case v := <-sentCh:
		if !v {
			t.Fatalf("initial lock state = %v, want true", v)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial locked=true event")
	}

	// Unchanged tick must not re-emit.
	ticks <- time.Now()
	// Transition locked -> unlocked must emit false.
	locked.Store(false)
	ticks <- time.Now()
	select {
	case v := <-sentCh:
		if v {
			t.Fatalf("unlock event = %v, want false", v)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for unlocked=false event")
	}

	// Mid-session re-lock must emit true again.
	locked.Store(true)
	ticks <- time.Now()
	select {
	case v := <-sentCh:
		if !v {
			t.Fatalf("relock event = %v, want true", v)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for relock=true event")
	}

	cancel()
	select {
	case <-loopDone:
	case <-time.After(time.Second):
		t.Fatal("screen lock sync loop did not exit on context cancel")
	}

	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(sent, []bool{true, false, true}) {
		t.Fatalf("emitted lock states = %v, want [true false true]", sent)
	}
}

func TestRunScreenLockSyncLoopUnlockedStartEmitsNothingUntilLocked(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	ticks := make(chan time.Time)

	var locked atomic.Bool
	sentCh := make(chan bool, 4)

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		runScreenLockSyncLoop(ctx, done, ticks, locked.Load, func(v bool) bool {
			sentCh <- v
			return true
		})
	}()

	// Two unlocked ticks should not emit any control traffic.
	ticks <- time.Now()
	ticks <- time.Now()

	locked.Store(true)
	ticks <- time.Now()
	select {
	case v := <-sentCh:
		if !v {
			t.Fatalf("first emitted lock state = %v, want true", v)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for lock state after locking")
	}

	close(done)
	select {
	case <-loopDone:
	case <-time.After(time.Second):
		t.Fatal("screen lock sync loop did not exit on done close")
	}
}

func TestLiveSessionStartScreenLockSyncSendsOverControlChannel(t *testing.T) {
	origCheck := hostScreenLockedFn
	defer func() { hostScreenLockedFn = origCheck }()

	var locked atomic.Bool
	locked.Store(true)
	hostScreenLockedFn = locked.Load

	dc, msgs := newConnectedControlPair(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &liveSession{
		ctx:         ctx,
		permissions: protocol.AllPermissions(),
		done:        make(chan struct{}),
	}
	s.channels.Control = dc
	t.Cleanup(func() { close(s.done) })

	s.startScreenLockSync()
	// Repeated calls must be a no-op and never spawn duplicate pollers.
	s.startScreenLockSync()

	select {
	case msg := <-msgs:
		if msg.Type != protocol.ControlScreenLockState || msg.Locked == nil || !*msg.Locked {
			t.Fatalf("control msg = %#v, want screen.lock_state locked=true", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for screen.lock_state control message")
	}

	select {
	case extra := <-msgs:
		t.Fatalf("unexpected duplicate screen.lock_state message from second startScreenLockSync call: %#v", extra)
	case <-time.After(80 * time.Millisecond):
	}
}
