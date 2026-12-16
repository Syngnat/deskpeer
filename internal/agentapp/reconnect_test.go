package agentapp

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestNextSignalBackoff(t *testing.T) {
	short := 5 * time.Second
	stable := 45 * time.Second
	plainErr := errors.New("eof")
	conflictErr := fmt.Errorf("read failed: %w", websocket.CloseError{Code: websocket.StatusPolicyViolation, Reason: "device connected elsewhere"})

	if got, conflict := nextSignalBackoff(time.Second, short, plainErr); conflict || got != 2*time.Second {
		t.Fatalf("short disconnect = (%v, %t), want (2s, false)", got, conflict)
	}
	if got, conflict := nextSignalBackoff(16*time.Second, short, plainErr); conflict || got != 30*time.Second {
		t.Fatalf("capped disconnect = (%v, %t), want (30s, false)", got, conflict)
	}
	if got, conflict := nextSignalBackoff(16*time.Second, stable, plainErr); conflict || got != time.Second {
		t.Fatalf("stable disconnect = (%v, %t), want (1s, false)", got, conflict)
	}

	b := time.Second
	for _, want := range []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second, 60 * time.Second, 60 * time.Second} {
		var conflict bool
		b, conflict = nextSignalBackoff(b, stable, conflictErr)
		if !conflict || b != want {
			t.Fatalf("conflict progression got (%v, %t), want (%v, true)", b, conflict, want)
		}
	}
}

func TestRunSignalKeepaliveToleratesTransientFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var calls atomic.Int32
	var deadCalls atomic.Int32
	done := make(chan struct{})
	// Sequence: fail, succeed (resets counter), fail (still < 2), succeed -> cancel.
	go func() {
		defer close(done)
		runSignalKeepalive(
			ctx,
			5*time.Millisecond,
			50*time.Millisecond,
			5*time.Millisecond,
			2,
			func(context.Context) error {
				n := calls.Add(1)
				switch n {
				case 1, 3:
					return errors.New("transient ping timeout")
				case 4:
					cancel()
					return nil
				default:
					return nil
				}
			},
			nil,
			func(error) {
				deadCalls.Add(1)
			},
		)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("keepalive did not exit after cancel")
	}
	if deadCalls.Load() != 0 {
		t.Fatalf("deadCalls = %d, want 0 after isolated transient failures", deadCalls.Load())
	}
}

func TestRunSignalKeepaliveClosesAfterConsecutiveFailures(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var failures []int
	var deadCalls atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		runSignalKeepalive(
			ctx,
			5*time.Millisecond,
			50*time.Millisecond,
			5*time.Millisecond,
			2,
			func(context.Context) error {
				return errors.New("network unreachable")
			},
			func(consecutive int, _ error) {
				failures = append(failures, consecutive)
			},
			func(error) {
				deadCalls.Add(1)
			},
		)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("keepalive did not return after consecutive failures")
	}
	if deadCalls.Load() != 1 {
		t.Fatalf("deadCalls = %d, want 1", deadCalls.Load())
	}
	if len(failures) != 2 || failures[0] != 1 || failures[1] != 2 {
		t.Fatalf("failures = %v, want [1 2]", failures)
	}
}
