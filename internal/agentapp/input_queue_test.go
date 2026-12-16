package agentapp

import (
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/input"
)

func TestInputQueueCoalescesMovesAndPreservesClicks(t *testing.T) {
	done := make(chan struct{})
	q := newInputQueue(done)

	q.push(input.Event{Type: "mouse", Action: "move", X: 0.1, Y: 0.1})
	q.push(input.Event{Type: "mouse", Action: "move", X: 0.2, Y: 0.2})
	q.push(input.Event{Type: "mouse", Action: "down", X: 0.2, Y: 0.2, Button: "left"})
	q.push(input.Event{Type: "mouse", Action: "move", X: 0.3, Y: 0.3})
	q.push(input.Event{Type: "mouse", Action: "move", X: 0.4, Y: 0.4})
	q.push(input.Event{Type: "mouse", Action: "up", X: 0.4, Y: 0.4, Button: "left"})

	var got []input.Event
	workerDone := make(chan struct{})
	allDelivered := make(chan struct{})
	go func() {
		defer close(workerDone)
		q.run(func(ev input.Event) {
			got = append(got, ev)
			if len(got) == 4 {
				close(allDelivered)
			}
		})
	}()

	select {
	case <-allDelivered:
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for coalesced events, got %d", len(got))
	}
	close(done)

	select {
	case <-workerDone:
	case <-time.After(time.Second):
		t.Fatal("input queue worker did not exit when done closed")
	}

	if len(got) != 4 {
		t.Fatalf("got %d events, want 4: %+v", len(got), got)
	}
	if got[0].Action != "move" || got[0].X != 0.2 {
		t.Fatalf("event[0] = %+v, want move to 0.2", got[0])
	}
	if got[1].Action != "down" || got[1].Button != "left" {
		t.Fatalf("event[1] = %+v, want down left", got[1])
	}
	if got[2].Action != "move" || got[2].X != 0.4 {
		t.Fatalf("event[2] = %+v, want move to 0.4", got[2])
	}
	if got[3].Action != "up" || got[3].Button != "left" {
		t.Fatalf("event[3] = %+v, want up left", got[3])
	}
}

func TestInputQueueNeverDropsReleaseEventsWhenFull(t *testing.T) {
	done := make(chan struct{})
	defer close(done)
	q := newInputQueue(done)

	for i := 0; i < maxQueuedInputEvents; i++ {
		q.push(input.Event{Type: "key", Action: "down", Key: "a"})
	}
	q.push(input.Event{Type: "key", Action: "up", Key: "a"})
	q.push(input.Event{Type: "mouse", Action: "up", Button: "left", X: 0.3, Y: 0.4})

	var upKeys, upMouse int
	for {
		ev, ok := q.pop()
		if !ok {
			break
		}
		if ev.Type == "key" && ev.Action == "up" {
			upKeys++
		}
		if ev.Type == "mouse" && ev.Action == "up" {
			upMouse++
		}
	}
	if upKeys != 1 || upMouse != 1 {
		t.Fatalf("release events dropped: upKeys=%d upMouse=%d, want 1/1", upKeys, upMouse)
	}
}

func TestInputQueueCoalescesDuplicatePendingSystemActions(t *testing.T) {
	done := make(chan struct{})
	defer close(done)
	q := newInputQueue(done)

	q.pushSystemAction("show_all_windows")
	q.pushSystemAction("show_all_windows")
	q.pushSystemAction("show_desktop")
	q.pushSystemAction("show_all_windows")

	var actions []string
	for {
		item, ok := q.popItem()
		if !ok {
			break
		}
		if item.systemAction != "" {
			actions = append(actions, item.systemAction)
		}
	}
	if len(actions) != 2 || actions[0] != "show_all_windows" || actions[1] != "show_desktop" {
		t.Fatalf("queued system actions = %#v, want [show_all_windows show_desktop]", actions)
	}
}
