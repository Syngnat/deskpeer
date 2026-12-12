package main

import (
	"log"
	"math"
	"sync"

	"syngnat.top/deskpeer/internal/input"
)

func isMouseMoveEvent(ev input.Event) bool {
	return (ev.Type == "mouse" && ev.Action == "move") || ev.Kind == input.KindMouseMove
}

func clampRelativeDelta(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v > 32767 {
		return 32767
	}
	if v < -32767 {
		return -32767
	}
	return v
}

const maxQueuedInputEvents = 256

type inputQueue struct {
	mu     sync.Mutex
	events []input.Event
	notify chan struct{}
	done   <-chan struct{}
}

func newInputQueue(done <-chan struct{}) *inputQueue {
	return &inputQueue{
		notify: make(chan struct{}, 1),
		done:   done,
	}
}

func (q *inputQueue) push(event input.Event) {
	if q == nil {
		return
	}
	select {
	case <-q.done:
		return
	default:
	}

	q.mu.Lock()
	isMove := isMouseMoveEvent(event)
	if isMove && len(q.events) > 0 {
		last := &q.events[len(q.events)-1]
		if isMouseMoveEvent(*last) && last.Relative == event.Relative {
			if event.Relative {
				last.DX = clampRelativeDelta(last.DX + event.DX)
				last.DY = clampRelativeDelta(last.DY + event.DY)
				if event.Seq > last.Seq {
					last.Seq = event.Seq
				}
			} else {
				*last = event
			}
			q.mu.Unlock()
			q.signal()
			return
		}
	}
	if len(q.events) >= maxQueuedInputEvents {
		if !q.dropOldestMoveLocked() {
			if isMove && !event.Relative {
				q.mu.Unlock()
				return
			}
			if !q.dropOldestNonReleaseLocked() && event.Action != "up" {
				copy(q.events, q.events[1:])
				q.events[len(q.events)-1] = input.Event{}
				q.events = q.events[:len(q.events)-1]
			}
		}
	}
	q.events = append(q.events, event)
	q.mu.Unlock()
	q.signal()
}

func (q *inputQueue) dropOldestMoveLocked() bool {
	for i := range q.events {
		if isMouseMoveEvent(q.events[i]) && !q.events[i].Relative {
			copy(q.events[i:], q.events[i+1:])
			q.events[len(q.events)-1] = input.Event{}
			q.events = q.events[:len(q.events)-1]
			return true
		}
	}
	firstRel := -1
	for i := range q.events {
		if isMouseMoveEvent(q.events[i]) && q.events[i].Relative {
			if firstRel < 0 {
				firstRel = i
				continue
			}
			q.events[i].DX = clampRelativeDelta(q.events[i].DX + q.events[firstRel].DX)
			q.events[i].DY = clampRelativeDelta(q.events[i].DY + q.events[firstRel].DY)
			if q.events[firstRel].Seq > q.events[i].Seq {
				q.events[i].Seq = q.events[firstRel].Seq
			}
			copy(q.events[firstRel:], q.events[firstRel+1:])
			q.events[len(q.events)-1] = input.Event{}
			q.events = q.events[:len(q.events)-1]
			return true
		}
	}
	return false
}

func (q *inputQueue) dropOldestNonReleaseLocked() bool {
	for i := range q.events {
		if q.events[i].Action != "up" {
			copy(q.events[i:], q.events[i+1:])
			q.events[len(q.events)-1] = input.Event{}
			q.events = q.events[:len(q.events)-1]
			return true
		}
	}
	return false
}

func (q *inputQueue) pop() (input.Event, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.events) == 0 {
		return input.Event{}, false
	}
	event := q.events[0]
	copy(q.events, q.events[1:])
	q.events[len(q.events)-1] = input.Event{}
	q.events = q.events[:len(q.events)-1]
	return event, true
}

func (q *inputQueue) signal() {
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

func (q *inputQueue) run(handle func(input.Event), onDone ...func()) {
	if q == nil || handle == nil {
		return
	}
	type heldKey struct {
		code uint32
		key  string
	}
	heldKeys := make(map[heldKey]struct{})
	heldButtons := make(map[string]struct{})
	lastX, lastY := 0.5, 0.5
	releaseAll := func() {
		for k := range heldKeys {
			handle(input.Event{Type: "key", Action: "up", Code: k.code, Key: k.key})
		}
		clear(heldKeys)
		for b := range heldButtons {
			handle(input.Event{Type: "mouse", Action: "up", Button: b, X: lastX, Y: lastY})
		}
		clear(heldButtons)
		for _, fn := range onDone {
			if fn != nil {
				fn()
			}
		}
	}
	trackAndHandle := func(ev input.Event) {
		defer func() {
			// A panic in inject (e.g. macOS accessibility mid-revocation) must not
			// kill this worker forever — that silently drops ALL input for the
			// session while video keeps flowing (2026-12-12 field report).
			if r := recover(); r != nil {
				log.Printf("input queue: recovered panic while handling %s/%s: %v", ev.Type, ev.Action, r)
			}
		}()
		switch ev.Type {
		case "key":
			hk := heldKey{code: ev.Code, key: ev.Key}
			if hk.code != 0 {
				hk.key = ""
			}
			if ev.Action == "down" {
				heldKeys[hk] = struct{}{}
			} else if ev.Action == "up" {
				delete(heldKeys, hk)
			}
		case "mouse":
			if !ev.Relative && ev.Action != "wheel" && ev.X >= 0 && ev.X <= 1 && ev.Y >= 0 && ev.Y <= 1 {
				lastX, lastY = ev.X, ev.Y
			}
			btn := ev.Button
			if btn == "" {
				btn = "left"
			}
			if ev.Action == "down" {
				heldButtons[btn] = struct{}{}
			} else if ev.Action == "up" {
				delete(heldButtons, btn)
			}
		}
		handle(ev)
	}
	defer releaseAll()
	for {
		for {
			event, ok := q.pop()
			if !ok {
				break
			}
			select {
			case <-q.done:
				return
			default:
			}
			trackAndHandle(event)
		}
		select {
		case <-q.done:
			return
		case <-q.notify:
		}
	}
}
