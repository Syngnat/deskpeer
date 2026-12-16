package agentapp

import (
	"io"
	"log/slog"
	"testing"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
)

// stickyInjector records injected events and models held modifiers.
type stickyInjector struct {
	events []input.Event
	resets int
}

func (s *stickyInjector) Inject(event input.Event) error {
	s.events = append(s.events, event)
	return nil
}

func (s *stickyInjector) Reset() { s.resets++ }

// TestKeyUpAlwaysDispatchedWhenInputGateCloses guards L-132: when the input
// gate closes (pause / local preempt / permission change) a release event must
// still be dispatched, and the gate transition must reset the injector once so
// modifiers are not left stuck on the remote (they survived reconnects before).
func TestKeyUpAlwaysDispatchedWhenInputGateCloses(t *testing.T) {
	inj := &stickyInjector{}
	s := &liveSession{agent: &agent{injector: inj, log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	s.paused.Store(false)
	s.permsMu.Lock()
	s.permissions = protocol.Permissions{Keyboard: true, Mouse: true}
	s.permsMu.Unlock()

	// Open the gate with a normal key down.
	s.dispatchQueuedInput(input.Event{Type: "key", Action: "down", Key: "a", Code: 4})
	if len(inj.events) != 1 {
		t.Fatalf("key down injected = %d events, want 1", len(inj.events))
	}

	// Close the gate, then deliver the matching key up.
	s.paused.Store(true)
	s.dispatchQueuedInput(input.Event{Type: "key", Action: "up", Key: "a", Code: 4})
	if len(inj.events) != 2 || inj.events[1].Action != "up" {
		t.Fatalf("key up was swallowed by the closed gate: events=%d reset=%d", len(inj.events), inj.resets)
	}
	if inj.resets != 1 {
		t.Fatalf("gate transition reset injector %d times, want exactly 1", inj.resets)
	}

	// A second blocked event must not reset again.
	s.dispatchQueuedInput(input.Event{Type: "key", Action: "down", Key: "b", Code: 5})
	if inj.resets != 1 {
		t.Fatalf("closed gate reset injector again (%d), want 1 per transition", inj.resets)
	}
}
