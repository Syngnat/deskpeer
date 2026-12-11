package main

import (
	"testing"

	"syngnat.top/deskpeer/internal/input"
)

// TestShouldSkipCongestedMove guards the input backpressure fix: only bare
// pointer moves may be skipped under SCTP congestion — every release-type or
// key event must always be delivered (L-064), and moves below the threshold must
// go through normally.
func TestShouldSkipCongestedMove(t *testing.T) {
	move := input.Event{Type: "mouse", Action: "move", X: 10, Y: 20}
	if shouldSkipCongestedMove(move, inputSendBackpressureBytes) {
		t.Fatal("move at exactly the threshold must be sent")
	}
	if !shouldSkipCongestedMove(move, inputSendBackpressureBytes+1) {
		t.Fatal("congested bare move must be skippable (coalescable)")
	}
	for _, ev := range []input.Event{
		{Type: "mouse", Action: "down", Button: "left"},
		{Type: "mouse", Action: "up", Button: "left"},
		{Type: "key", Action: "down", Key: "a"},
		{Type: "key", Action: "up", Key: "a"},
		{Type: "mouse", Action: "wheel", DX: 1},
		{Type: "mouse", Action: "move", Button: "left"}, // drag move carries button state
	} {
		if shouldSkipCongestedMove(ev, 1<<30) {
			t.Fatalf("event %s/%s button=%q must never be skipped under congestion", ev.Type, ev.Action, ev.Button)
		}
	}
}
