package agentapp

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

type queuedInputItem struct {
	event        input.Event
	systemAction string
}

type inputQueue struct {
	mu     sync.Mutex
	items  []queuedInputItem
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
	if isMove && len(q.items) > 0 {
		last := &q.items[len(q.items)-1]
		if last.systemAction == "" && isMouseMoveEvent(last.event) && last.event.Relative == event.Relative {
			if event.Relative {
				last.event.DX = clampRelativeDelta(last.event.DX + event.DX)
				last.event.DY = clampRelativeDelta(last.event.DY + event.DY)
				if event.Seq > last.event.Seq {
					last.event.Seq = event.Seq
				}
			} else {
				last.event = event
			}
			q.mu.Unlock()
			q.signal()
			return
		}
	}
	if len(q.items) >= maxQueuedInputEvents {
		if !q.dropOldestMoveLocked() {
			if isMove && !event.Relative {
				q.mu.Unlock()
				return
			}
			if !q.dropOldestNonReleaseLocked() && event.Action != "up" {
				copy(q.items, q.items[1:])
				q.items[len(q.items)-1] = queuedInputItem{}
				q.items = q.items[:len(q.items)-1]
			}
		}
	}
	q.items = append(q.items, queuedInputItem{event: event})
	q.mu.Unlock()
	q.signal()
}

func (q *inputQueue) pushSystemAction(action string) {
	if q == nil || action == "" {
		return
	}
	select {
	case <-q.done:
		return
	default:
	}

	q.mu.Lock()
	// Coalesce duplicate pending triggers of the same OS system action (e.g. rapid
	// double-taps on "Show All Windows") so heavy desktop transitions never stack.
	for i := range q.items {
		if q.items[i].systemAction == action {
			q.mu.Unlock()
			return
		}
	}
	if len(q.items) >= maxQueuedInputEvents {
		if !q.dropOldestMoveLocked() {
			q.dropOldestNonReleaseLocked()
		}
	}
	q.items = append(q.items, queuedInputItem{systemAction: action})
	q.mu.Unlock()
	q.signal()
}

func (q *inputQueue) dropOldestMoveLocked() bool {
	for i := range q.items {
		if q.items[i].systemAction == "" && isMouseMoveEvent(q.items[i].event) && !q.items[i].event.Relative {
			copy(q.items[i:], q.items[i+1:])
			q.items[len(q.items)-1] = queuedInputItem{}
			q.items = q.items[:len(q.items)-1]
			return true
		}
	}
	firstRel := -1
	for i := range q.items {
		if q.items[i].systemAction == "" && isMouseMoveEvent(q.items[i].event) && q.items[i].event.Relative {
			if firstRel < 0 {
				firstRel = i
				continue
			}
			q.items[i].event.DX = clampRelativeDelta(q.items[i].event.DX + q.items[firstRel].event.DX)
			q.items[i].event.DY = clampRelativeDelta(q.items[i].event.DY + q.items[firstRel].event.DY)
			if q.items[firstRel].event.Seq > q.items[i].event.Seq {
				q.items[i].event.Seq = q.items[firstRel].event.Seq
			}
			copy(q.items[firstRel:], q.items[firstRel+1:])
			q.items[len(q.items)-1] = queuedInputItem{}
			q.items = q.items[:len(q.items)-1]
			return true
		}
	}
	return false
}

func (q *inputQueue) dropOldestNonReleaseLocked() bool {
	for i := range q.items {
		if q.items[i].systemAction == "" && q.items[i].event.Action != "up" {
			copy(q.items[i:], q.items[i+1:])
			q.items[len(q.items)-1] = queuedInputItem{}
			q.items = q.items[:len(q.items)-1]
			return true
		}
	}
	return false
}

func (q *inputQueue) pop() (input.Event, bool) {
	item, ok := q.popItem()
	return item.event, ok
}

func (q *inputQueue) popItem() (queuedInputItem, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return queuedInputItem{}, false
	}
	item := q.items[0]
	copy(q.items, q.items[1:])
	q.items[len(q.items)-1] = queuedInputItem{}
	q.items = q.items[:len(q.items)-1]
	return item, true
}

func (q *inputQueue) signal() {
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

func (q *inputQueue) run(handle func(input.Event), onDone ...func()) {
	q.runWithSystemAction(handle, nil, onDone...)
}

func (q *inputQueue) runWithSystemAction(handle func(input.Event), handleSystemAction func(string), onDone ...func()) {
	if q == nil || (handle == nil && handleSystemAction == nil) {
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
		if handle != nil {
			for k := range heldKeys {
				handle(input.Event{Type: "key", Action: "up", Code: k.code, Key: k.key})
			}
			for b := range heldButtons {
				handle(input.Event{Type: "mouse", Action: "up", Button: b, X: lastX, Y: lastY})
			}
		}
		clear(heldKeys)
		clear(heldButtons)
		for _, fn := range onDone {
			if fn != nil {
				fn()
			}
		}
	}
	trackAndHandle := func(item queuedInputItem) {
		defer func() {
			// A panic in inject (e.g. macOS accessibility mid-revocation) must not
			// kill this worker forever — that silently drops ALL input for the
			// session while video keeps flowing (2026-12-12 field report).
			if r := recover(); r != nil {
				if item.systemAction != "" {
					log.Printf("input queue: recovered panic while handling system action %q: %v", item.systemAction, r)
				} else {
					log.Printf("input queue: recovered panic while handling %s/%s: %v", item.event.Type, item.event.Action, r)
				}
			}
		}()
		if item.systemAction != "" {
			if handleSystemAction != nil {
				handleSystemAction(item.systemAction)
			}
			return
		}
		if handle == nil {
			return
		}
		ev := item.event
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
			item, ok := q.popItem()
			if !ok {
				break
			}
			select {
			case <-q.done:
				return
			default:
			}
			trackAndHandle(item)
		}
		select {
		case <-q.done:
			return
		case <-q.notify:
		}
	}
}
