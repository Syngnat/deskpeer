package main

import (
	"encoding/json"
	"log"
	"math"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/input"
)

const (
	pointerMoveIntervalDefault     = 4 * time.Millisecond
	pointerMoveIntervalHighFPS     = 2 * time.Millisecond
	pointerMoveIntervalCongested   = 8 * time.Millisecond
	pointerMoveIntervalHighBacklog = 12 * time.Millisecond
	pointerMoveIntervalFallback    = 12 * time.Millisecond
	pointerMoveIntervalFallbackRTT = 16 * time.Millisecond
	pointerCongestionThrottleBytes = 4 << 10
	pointerHighBacklogBytes        = 8 << 10
	pointerBackpressureBytes       = 16 << 10
	// inputSendBackpressureBytes is the SCTP buffered-amount threshold above which
	// a pure pointer-move may be skipped instead of letting a blocking reliable
	// Send stall the whole ordered input drain loop (key/up releases included).
	inputSendBackpressureBytes = 64 << 10
	orderedInputQueueSoftCap   = 256
	orderedInputQueueHardCap   = 1024
)

type dragPointerState struct {
	pending    bool
	pendingX   float64
	pendingY   float64
	hasSent    bool
	lastSentX  float64
	lastSentY  float64
	lastSentAt time.Time
}

type orderedInputQueue struct {
	mu     sync.Mutex
	once   sync.Once
	notify chan struct{}
	items  []input.Event
	head   int
}

func pointerMoveCadence(usePointerChannel bool, targetFPS int) time.Duration {
	if !usePointerChannel {
		return pointerMoveIntervalFallback
	}
	if targetFPS >= 90 {
		return pointerMoveIntervalHighFPS
	}
	return pointerMoveIntervalDefault
}

// pointerMoveCadenceForState preserves full 250-500 Hz pointer cadence whenever
// the active channel is uncongested (<= 4 KiB SCTP send backlog), regardless of
// TURN relay or RTT. Throttling an uncongested unordered Pointer channel on high
// RTT TURN (~113 ms, 0 B buffered, 0% loss) saves negligible bandwidth (~15 KB/s)
// while adding 0-12 ms send delay and a 12 ms vs 16.67 ms (60 fps) beat stutter.
// Backoff engages strictly when real SCTP send backlog builds up or when falling
// back to the reliable ordered Input channel.
func pointerMoveCadenceForState(usePointerChannel bool, targetFPS int, buffered uint64, relay bool, rttMs int) time.Duration {
	base := pointerMoveCadence(usePointerChannel, targetFPS)
	if !usePointerChannel {
		if buffered > pointerCongestionThrottleBytes {
			return max(base, pointerMoveIntervalFallbackRTT)
		}
		return base
	}
	if buffered <= pointerCongestionThrottleBytes {
		return base
	}
	if buffered > pointerHighBacklogBytes || (relay && rttMs >= 80) {
		return max(base, pointerMoveIntervalHighBacklog)
	}
	return max(base, pointerMoveIntervalCongested)
}

func sameRemotePointerPixel(x1, y1, x2, y2 float64, width, height int) bool {
	if width > 0 && height > 0 {
		clamp := func(v float64) float64 {
			if v < 0 {
				return 0
			}
			if v > 1 {
				return 1
			}
			return v
		}
		px1 := int(math.Round(clamp(x1) * float64(width-1)))
		py1 := int(math.Round(clamp(y1) * float64(height-1)))
		px2 := int(math.Round(clamp(x2) * float64(width-1)))
		py2 := int(math.Round(clamp(y2) * float64(height-1)))
		return px1 == px2 && py1 == py2
	}
	return x1 == x2 && y1 == y2
}

func (cs *controllerSession) bindAtomicInputChannels() {
	if cs == nil {
		return
	}
	cs.inputChAtomic.Store(cs.channels.Input)
	cs.pointerChAtomic.Store(cs.channels.Pointer)
	cs.channelsBound.Store(true)
}

func (cs *controllerSession) setInputReady(ready bool) {
	if cs == nil {
		return
	}
	cs.inputReadyAtomic.Store(ready)
	cs.mu.Lock()
	cs.inputReady = ready
	cs.mu.Unlock()
}

func (cs *controllerSession) setPointerReady(ready bool) {
	if cs == nil {
		return
	}
	cs.pointerReadyAtomic.Store(ready)
	cs.mu.Lock()
	cs.pointerReady = ready
	cs.mu.Unlock()
}

func (cs *controllerSession) inputDataChannel() *webrtc.DataChannel {
	if cs == nil {
		return nil
	}
	if cs.channelsBound.Load() {
		return cs.inputChAtomic.Load()
	}
	cs.mu.Lock()
	ch := cs.channels.Input
	cs.mu.Unlock()
	return ch
}

func (cs *controllerSession) rawPointerDataChannel() *webrtc.DataChannel {
	if cs == nil {
		return nil
	}
	if cs.channelsBound.Load() {
		return cs.pointerChAtomic.Load()
	}
	cs.mu.Lock()
	ch := cs.channels.Pointer
	cs.mu.Unlock()
	return ch
}

func (cs *controllerSession) pointerMoveChannel() (*webrtc.DataChannel, bool) {
	if cs == nil {
		return nil, false
	}
	if cs.channelsBound.Load() {
		ch := cs.pointerChAtomic.Load()
		if ch != nil && (cs.pointerReadyAtomic.Load() || ch.ReadyState() == webrtc.DataChannelStateOpen) {
			return ch, true
		}
		return cs.inputChAtomic.Load(), false
	}
	cs.mu.Lock()
	ch := cs.channels.Pointer
	ready := cs.pointerReady
	inputCh := cs.channels.Input
	cs.mu.Unlock()
	if ch != nil && (ready || ch.ReadyState() == webrtc.DataChannelStateOpen) {
		return ch, true
	}
	return inputCh, false
}

func (cs *controllerSession) pointerBufferedAmountAndMode() (uint64, bool) {
	ch, usePointer := cs.pointerMoveChannel()
	if ch == nil {
		return 0, usePointer
	}
	return ch.BufferedAmount(), usePointer
}

func (cs *controllerSession) inputBufferedAmount() uint64 {
	ch := cs.inputDataChannel()
	if ch == nil {
		return 0
	}
	return ch.BufferedAmount()
}

func (cs *controllerSession) currentPointerMoveInterval(usePointer bool, buffered uint64) time.Duration {
	if cs == nil {
		return pointerMoveCadence(usePointer, 60)
	}
	relay := cs.forceRelay || cs.videoRelayActive.Load()
	rttMs := compactSessionRTTMillis(cs.measuredRTTMicros.Load())
	return pointerMoveCadenceForState(usePointer, int(cs.targetVideoFPSAtomic.Load()), buffered, relay, rttMs)
}

func (cs *controllerSession) remotePointerDimensions() (int, int) {
	if cs == nil {
		return 0, 0
	}
	return int(cs.remoteVideoWidth.Load()), int(cs.remoteVideoHeight.Load())
}

func (q *orderedInputQueue) compactLocked() {
	if q.head == 0 {
		return
	}
	remaining := copy(q.items, q.items[q.head:])
	clear(q.items[remaining:])
	q.items = q.items[:remaining]
	q.head = 0
}

func (q *orderedInputQueue) push(event input.Event) (accepted bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.head >= 64 || (q.head > 0 && len(q.items) >= orderedInputQueueSoftCap) {
		q.compactLocked()
	}
	queued := len(q.items) - q.head
	isRelease := event.Action == "up"
	isWheel := event.Type == "mouse" && event.Action == "wheel"
	isMove := event.Type == "mouse" && event.Action == "move"
	if isMove {
		// Always coalesce consecutive pending drag moves in the ordered queue so
		// dragging stays responsive and never builds backlog ahead of mouse/up.
		if last := len(q.items) - 1; last >= q.head && q.items[last].Type == "mouse" && q.items[last].Action == "move" {
			q.items[last].X = event.X
			q.items[last].Y = event.Y
			if event.Seq != 0 {
				q.items[last].Seq = event.Seq
			}
			return true
		}
	}
	if queued >= orderedInputQueueSoftCap {
		if isMove {
			return false
		}
		if isWheel {
			// Coalesce into a trailing wheel event if present; otherwise drop stateless wheel.
			if last := len(q.items) - 1; last >= q.head && q.items[last].Type == "mouse" && q.items[last].Action == "wheel" {
				q.items[last].X = event.X
				q.items[last].Y = event.Y
				q.items[last].Delta = clampScrollDelta(q.items[last].Delta + event.Delta)
				q.items[last].DeltaX = clampScrollDelta(q.items[last].DeltaX + event.DeltaX)
				return true
			}
			return false
		}
		// Make room by evicting the oldest stateless mouse/wheel or drag mouse/move first.
		for i := q.head; i < len(q.items); i++ {
			if q.items[i].Type == "mouse" && (q.items[i].Action == "wheel" || q.items[i].Action == "move") {
				copy(q.items[i:], q.items[i+1:])
				q.items[len(q.items)-1] = input.Event{}
				q.items = q.items[:len(q.items)-1]
				queued--
				break
			}
		}
		if queued >= orderedInputQueueSoftCap {
			if !isRelease {
				return false
			}
			// Never drop key/up or mouse/up below hard cap; even at hard cap,
			// evict the oldest non-release event so buttons/keys cannot stick.
			if queued >= orderedInputQueueHardCap {
				evicted := false
				for i := q.head; i < len(q.items); i++ {
					if q.items[i].Action != "up" {
						copy(q.items[i:], q.items[i+1:])
						q.items[len(q.items)-1] = input.Event{}
						q.items = q.items[:len(q.items)-1]
						evicted = true
						break
					}
				}
				if !evicted {
					return false
				}
			}
		}
	}
	q.items = append(q.items, event)
	return true
}

func (q *orderedInputQueue) pop() (input.Event, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.head >= len(q.items) {
		q.items = q.items[:0]
		q.head = 0
		return input.Event{}, false
	}
	ev := q.items[q.head]
	q.items[q.head] = input.Event{}
	q.head++
	if q.head >= len(q.items) {
		q.items = q.items[:0]
		q.head = 0
	} else if q.head >= 64 {
		q.compactLocked()
	}
	return ev, true
}

func (cs *controllerSession) ensureInputSendLoop() chan struct{} {
	if cs == nil || cs.done == nil {
		return nil
	}
	cs.inputQueue.once.Do(func() {
		notify := make(chan struct{}, 1)
		cs.inputQueue.mu.Lock()
		cs.inputQueue.notify = notify
		cs.inputQueue.mu.Unlock()
		go cs.inputSendLoop(notify)
	})
	cs.inputQueue.mu.Lock()
	notify := cs.inputQueue.notify
	cs.inputQueue.mu.Unlock()
	return notify
}

func (cs *controllerSession) inputSendLoop(notify <-chan struct{}) {
	for {
		for {
			ev, ok := cs.inputQueue.pop()
			if !ok {
				break
			}
			cs.sendOrderedInputDirect(ev)
		}
		select {
		case <-notify:
		case <-cs.done:
			for {
				ev, ok := cs.inputQueue.pop()
				if !ok {
					return
				}
				cs.sendOrderedInputDirect(ev)
			}
		}
	}
}

func (cs *controllerSession) enqueueOrderedInput(event input.Event) {
	if event.Type == "mouse" && event.Seq == 0 {
		event.Seq = cs.pointerSeq.Add(1)
	}
	notify := cs.ensureInputSendLoop()
	if notify == nil {
		cs.sendOrderedInputDirect(event)
		return
	}
	if !cs.inputQueue.push(event) {
		now := time.Now().Unix()
		prev := cs.lastInputSendErr.Load()
		if now-prev >= 5 && cs.lastInputSendErr.CompareAndSwap(prev, now) {
			log.Printf("session %s ordered input queue full; dropped %s/%s", cs.id, event.Type, event.Action)
		}
		return
	}
	select {
	case notify <- struct{}{}:
	default:
	}
}

func (cs *controllerSession) sendOrderedInputDirect(event input.Event) {
	cs.sendInputOnChannel(event, cs.inputDataChannel())
}

func (cs *controllerSession) sendInputDirect(event input.Event) {
	target := cs.inputDataChannel()
	if event.Type == "mouse" && event.Action == "move" {
		if ch, usePointer := cs.pointerMoveChannel(); usePointer && ch != nil {
			target = ch
		}
	}
	cs.sendInputOnChannel(event, target)
}

func marshalInputEvent(event input.Event) ([]byte, error) {
	if event.Type == "mouse" && event.Action == "move" && !event.Relative && event.Kind == "" &&
		event.Button == "" && event.Key == "" && event.Code == 0 && event.Text == "" &&
		event.Delta == 0 && event.DeltaX == 0 && event.DX == 0 && event.DY == 0 && event.Gamepad == nil {
		if math.IsNaN(event.X) || math.IsInf(event.X, 0) || math.IsNaN(event.Y) || math.IsInf(event.Y, 0) {
			return json.Marshal(event)
		}
		buf := make([]byte, 0, 96)
		buf = append(buf, `{"type":"mouse","action":"move","x":`...)
		buf = strconv.AppendFloat(buf, event.X, 'f', 6, 64)
		buf = append(buf, `,"y":`...)
		buf = strconv.AppendFloat(buf, event.Y, 'f', 6, 64)
		if event.Seq != 0 {
			buf = append(buf, `,"seq":`...)
			buf = strconv.AppendUint(buf, event.Seq, 10)
		}
		buf = append(buf, '}')
		return buf, nil
	}
	return json.Marshal(event)
}

// shouldSkipCongestedMove reports whether a pure pointer move may be dropped
// because the target DataChannel is congested. Only bare moves qualify — key
// presses/releases, mouse down/up, wheel and everything else must always be
// delivered (L-064: never drop release events).
func shouldSkipCongestedMove(event input.Event, buffered uint64) bool {
	return event.Type == "mouse" && event.Action == "move" && event.Button == "" &&
		buffered > inputSendBackpressureBytes
}

func (cs *controllerSession) sendInputOnChannel(event input.Event, target *webrtc.DataChannel) {
	if (event.Type == "mouse" || event.Kind == input.KindMouseMove) && event.Seq == 0 {
		event.Seq = cs.pointerSeq.Add(1)
	}
	data, err := marshalInputEvent(event)
	if err != nil || target == nil {
		return
	}
	// A blocking Send on a congested reliable channel would stall the ordered input
	// drain loop behind this event; coalescable moves are safe to skip.
	if shouldSkipCongestedMove(event, target.BufferedAmount()) {
		return
	}
	if err := target.Send(data); err != nil {
		now := time.Now().Unix()
		prev := cs.lastInputSendErr.Load()
		if now-prev >= 5 && cs.lastInputSendErr.CompareAndSwap(prev, now) {
			log.Printf("session %s input send failed (%s/%s): %v", cs.id, event.Type, event.Action, err)
		}
	}
}

// currentPointerTime returns the clock used for pointer cadence. Tests inject a
// fake clock so cadence assertions do not depend on runner scheduling.
func (cs *controllerSession) currentPointerTime() time.Time {
	if cs != nil && cs.nowFn != nil {
		return cs.nowFn()
	}
	return time.Now()
}

func (cs *controllerSession) queueDragMove(x, y float64) {
	if cs == nil || cs.closed.Load() || !cs.inputAllowed("mouse") {
		return
	}
	if cs.inputSender != nil {
		cs.inputSender(input.Event{Type: "mouse", Action: "move", X: x, Y: y})
		return
	}
	cs.ensurePointerLoop()
	w, h := cs.remotePointerDimensions()
	now := cs.currentPointerTime()
	cs.pointerMu.Lock()
	if cs.closed.Load() {
		cs.pointerMu.Unlock()
		return
	}
	if !cs.dragState.pending && cs.dragState.hasSent && sameRemotePointerPixel(x, y, cs.dragState.lastSentX, cs.dragState.lastSentY, w, h) {
		cs.pointerMu.Unlock()
		return
	}
	if cs.dragState.lastSentAt.IsZero() || now.Sub(cs.dragState.lastSentAt) >= cs.currentPointerMoveInterval(true, cs.inputBufferedAmount()) {
		cs.dragState.pending = false
		cs.dragState.hasSent = true
		cs.dragState.lastSentX = x
		cs.dragState.lastSentY = y
		cs.dragState.lastSentAt = now
		seq := cs.pointerSeq.Add(1)
		cs.enqueueOrderedInput(input.Event{Type: "mouse", Action: "move", X: x, Y: y, Seq: seq})
		cs.pointerMu.Unlock()
		return
	}
	cs.dragState.pending = true
	cs.dragState.pendingX = x
	cs.dragState.pendingY = y
	notify := cs.pointerNotify
	cs.pointerMu.Unlock()
	if notify != nil {
		select {
		case notify <- struct{}{}:
		default:
		}
	}
}

func (cs *controllerSession) flushPendingDragMove() {
	_ = cs.flushPendingDragMoveWithSeq(false)
}

func (cs *controllerSession) flushPendingDragMoveWithSeq(allocNextSeq bool) uint64 {
	if cs == nil {
		return 0
	}
	var directSender func(input.Event)
	var directEvent input.Event
	var nextSeq uint64
	cs.pointerMu.Lock()
	cs.pendingPointer = false
	cs.hasSentPointer = false
	if cs.dragState.pending && !cs.closed.Load() {
		x, y := cs.dragState.pendingX, cs.dragState.pendingY
		cs.dragState.pending = false
		cs.dragState.hasSent = true
		cs.dragState.lastSentX = x
		cs.dragState.lastSentY = y
		cs.dragState.lastSentAt = time.Now()
		if cs.inputAllowed("mouse") {
			ev := input.Event{Type: "mouse", Action: "move", X: x, Y: y, Seq: cs.pointerSeq.Add(1)}
			if cs.inputSender != nil {
				directSender = cs.inputSender
				directEvent = ev
			} else {
				cs.enqueueOrderedInput(ev)
			}
		}
	}
	if cs.heldMouseButtonsCount.Load() == 0 {
		cs.dragState = dragPointerState{}
	}
	if allocNextSeq {
		nextSeq = cs.pointerSeq.Add(1)
	}
	cs.pointerMu.Unlock()
	if directSender != nil {
		directSender(directEvent)
	}
	return nextSeq
}

func (cs *controllerSession) ensurePointerLoop() {
	if cs == nil || cs.done == nil {
		return
	}
	cs.pointerLoopOnce.Do(func() {
		cs.pointerMu.Lock()
		if cs.pointerNotify == nil {
			cs.pointerNotify = make(chan struct{}, 1)
		}
		notify := cs.pointerNotify
		cs.pointerMu.Unlock()
		go cs.pointerSendLoop(notify)
	})
}

func (cs *controllerSession) queuePointerMove(x, y float64) {
	if cs == nil || cs.closed.Load() {
		return
	}
	cs.ensurePointerLoop()
	w, h := cs.remotePointerDimensions()
	cs.pointerMu.Lock()
	if cs.closed.Load() {
		cs.pointerMu.Unlock()
		return
	}
	if !cs.pendingPointer && cs.hasSentPointer && sameRemotePointerPixel(x, y, cs.lastSentPointerX, cs.lastSentPointerY, w, h) {
		cs.pointerMu.Unlock()
		return
	}
	cs.pendingPointer = true
	cs.pendingPointerX = x
	cs.pendingPointerY = y
	notify := cs.pointerNotify
	cs.pointerMu.Unlock()
	if notify != nil {
		select {
		case notify <- struct{}{}:
		default:
		}
	}
}

func (cs *controllerSession) pointerSendLoop(notify <-chan struct{}) {
	var waitTimer *time.Timer
	var waitC <-chan time.Time
	var waitDeadline time.Time
	stopTimer := func() {
		if waitTimer != nil {
			if !waitTimer.Stop() {
				select {
				case <-waitTimer.C:
				default:
				}
			}
			waitTimer = nil
			waitC = nil
			waitDeadline = time.Time{}
		}
	}
	defer stopTimer()

	armTimer := func(now time.Time, d time.Duration) {
		if d < 500*time.Microsecond {
			d = 500 * time.Microsecond
		}
		target := now.Add(d)
		if waitTimer != nil && !waitDeadline.IsZero() {
			diff := target.Sub(waitDeadline)
			if diff < 0 {
				diff = -diff
			}
			if diff <= 500*time.Microsecond {
				// Avoid Stop/Reset churn when high-rate mouse moves update coordinates
				// inside the same active trailing-edge cadence window.
				return
			}
		}
		waitDeadline = target
		if waitTimer == nil {
			waitTimer = time.NewTimer(d)
			waitC = waitTimer.C
			return
		}
		if !waitTimer.Stop() {
			select {
			case <-waitTimer.C:
			default:
			}
		}
		waitTimer.Reset(d)
		waitC = waitTimer.C
	}

	for {
		cs.pointerMu.Lock()
		dragPending := cs.dragState.pending
		dragLastSent := cs.dragState.lastSentAt
		pending := cs.pendingPointer
		lastSent := cs.lastPointerSent
		cs.pointerMu.Unlock()

		var waitDur time.Duration
		if dragPending && cs.heldMouseButtonsCount.Load() > 0 && !cs.closed.Load() {
			dragInterval := cs.currentPointerMoveInterval(true, cs.inputBufferedAmount())
			now := time.Now()
			elapsed := now.Sub(dragLastSent)
			if !dragLastSent.IsZero() && elapsed < dragInterval {
				waitDur = dragInterval - elapsed
			} else {
				stopTimer()
				w, h := cs.remotePointerDimensions()
				flushed := false
				cs.pointerMu.Lock()
				if !cs.closed.Load() && cs.dragState.pending && cs.heldMouseButtonsCount.Load() > 0 {
					x, y := cs.dragState.pendingX, cs.dragState.pendingY
					cs.dragState.pending = false
					flushed = true
					if !cs.dragState.hasSent || !sameRemotePointerPixel(x, y, cs.dragState.lastSentX, cs.dragState.lastSentY, w, h) {
						cs.dragState.hasSent = true
						cs.dragState.lastSentX = x
						cs.dragState.lastSentY = y
						cs.dragState.lastSentAt = now
						if cs.inputAllowed("mouse") {
							seq := cs.pointerSeq.Add(1)
							cs.enqueueOrderedInput(input.Event{Type: "mouse", Action: "move", X: x, Y: y, Seq: seq})
						}
					}
				}
				cs.pointerMu.Unlock()
				if flushed {
					continue
				}
			}
		}

		if pending && !cs.closed.Load() {
			buffered, usePointer := cs.pointerBufferedAmountAndMode()
			interval := cs.currentPointerMoveInterval(usePointer, buffered)
			now := time.Now()
			elapsed := now.Sub(lastSent)
			switch {
			case buffered > pointerBackpressureBytes:
				if waitDur == 0 || interval < waitDur {
					waitDur = interval
				}
			case !lastSent.IsZero() && elapsed < interval:
				rem := interval - elapsed
				if waitDur == 0 || rem < waitDur {
					waitDur = rem
				}
			default:
				stopTimer()
				w, h := cs.remotePointerDimensions()
				cs.pointerMu.Lock()
				if cs.closed.Load() || !cs.pendingPointer {
					cs.pointerMu.Unlock()
					continue
				}
				x, y := cs.pendingPointerX, cs.pendingPointerY
				cs.pendingPointer = false
				if cs.hasSentPointer && sameRemotePointerPixel(x, y, cs.lastSentPointerX, cs.lastSentPointerY, w, h) {
					cs.pointerMu.Unlock()
					continue
				}
				cs.hasSentPointer = true
				cs.lastSentPointerX = x
				cs.lastSentPointerY = y
				cs.lastPointerSent = now
				seq := cs.pointerSeq.Add(1)
				cs.pointerMu.Unlock()
				cs.sendInput(input.Event{Type: "mouse", Action: "move", X: x, Y: y, Seq: seq})
				continue
			}
		}
		if waitDur > 0 {
			armTimer(time.Now(), waitDur)
		}

		select {
		case <-cs.done:
			return
		case <-notify:
		case <-waitC:
			waitTimer = nil
			waitC = nil
			waitDeadline = time.Time{}
		}
	}
}

func (cs *controllerSession) cancelPendingPointerMove() {
	if cs == nil {
		return
	}
	cs.pointerMu.Lock()
	cs.pendingPointer = false
	cs.hasSentPointer = false
	cs.dragState = dragPointerState{}
	cs.pointerMu.Unlock()
}

func (cs *controllerSession) cancelPendingPointerMoveWithSeq() uint64 {
	if cs == nil {
		return 0
	}
	cs.pointerMu.Lock()
	cs.pendingPointer = false
	cs.hasSentPointer = false
	cs.dragState = dragPointerState{}
	seq := cs.pointerSeq.Add(1)
	cs.pointerMu.Unlock()
	return seq
}

func (cs *controllerSession) allocPointerSeq() uint64 {
	if cs == nil {
		return 0
	}
	cs.pointerMu.Lock()
	seq := cs.pointerSeq.Add(1)
	cs.pointerMu.Unlock()
	return seq
}

func mapRemoteCursorShape(shape string) ui.Cursor {
	switch shape {
	case input.CursorPointer:
		return ui.CursorPointer
	case input.CursorText:
		return ui.CursorText
	case input.CursorMove:
		return ui.CursorMove
	case input.CursorResizeEW:
		return ui.CursorResizeEW
	case input.CursorResizeNS:
		return ui.CursorResizeNS
	case input.CursorResizeNWSE:
		return ui.CursorResizeNWSE
	case input.CursorResizeNESW:
		return ui.CursorResizeNESW
	case input.CursorNotAllowed:
		return ui.CursorNotAllowed
	case input.CursorCrosshair:
		return ui.CursorCrosshair
	case input.CursorProgress:
		return ui.CursorProgress
	case input.CursorWait:
		return ui.CursorWait
	case input.CursorHelp:
		return ui.CursorHelp
	case input.CursorNone:
		return ui.CursorNone
	default:
		return ui.CursorDefault
	}
}

func (cs *controllerSession) localCursorEnabled() bool {
	if cs == nil {
		return false
	}
	return cs.showLocalCursor.Load()
}

func (cs *controllerSession) remoteCursorHiddenSnapshot() bool {
	if cs == nil {
		return false
	}
	if cs.remoteCursorBound.Load() {
		return cs.remoteCursorHiddenAtomic.Load()
	}
	cs.mu.Lock()
	hidden := cs.remoteCursorHidden
	cs.mu.Unlock()
	return hidden
}

// toggleLocalCursor flips the local cursor preference atomically and sends
// updated video settings. Must be invoked on the UI thread when cs.app != nil
// because it updates cs.app.localPrefs and persists ui-prefs.json.
func (cs *controllerSession) toggleLocalCursor() {
	if cs == nil {
		return
	}
	var next bool
	for {
		cur := cs.showLocalCursor.Load()
		next = !cur
		if cs.showLocalCursor.CompareAndSwap(cur, next) {
			break
		}
	}
	if cs.app != nil {
		v := next
		cs.app.localPrefs.ShowLocalCursor = &v
		_ = saveLocalPrefs(cs.app.localPrefs)
	}
	cs.sendVideoSettings()
	cs.requestCursorRedraw()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) activePointerCursor() (ui.Cursor, bool) {
	if cs == nil {
		return 0, false
	}
	if cs.isRelativeMouseLocked() {
		return ui.CursorNone, true
	}
	if cs.remoteInputBlockedWarning.Load() {
		if code, msg := cs.activeRemoteWarning(); msg != "" && isInputBlockedWarningCode(code) {
			return 0, false
		}
	}
	if !(cs.firstFrameReady.Load() && cs.inputChannelOpen() && cs.permissionSnapshot().Mouse) {
		return 0, false
	}
	if !cs.showLocalCursor.Load() {
		return ui.CursorNone, true
	}
	if cs.remoteCursorBound.Load() {
		if cs.remoteCursorHiddenAtomic.Load() {
			return ui.Cursor(cs.remoteCursorUIAtomic.Load()), true
		}
		return 0, false
	}
	cs.mu.Lock()
	hiddenRemote := cs.remoteCursorHidden
	shape := cs.remoteCursorShape
	cs.mu.Unlock()
	if hiddenRemote {
		return mapRemoteCursorShape(shape), true
	}
	return 0, false
}

func (cs *controllerSession) shouldHideLocalCursor() bool {
	cursor, ok := cs.activePointerCursor()
	return ok && cursor == ui.CursorNone
}

func (cs *controllerSession) lockedFallbackNormCoords() (float64, float64) {
	cs.inputMu.Lock()
	x, y := cs.lastPointerX, cs.lastPointerY
	cs.inputMu.Unlock()
	if x == 0 && y == 0 {
		return 0.5, 0.5
	}
	return x, y
}

func (cs *controllerSession) handlePointerInput(c *ui.Context, ev ui.InputEvent) bool {
	relLocked := cs.isRelativeMouseLocked()
	switch ev.Kind {
	case ui.InputPointerMove:
		if relLocked {
			return false
		}
		if cs.fitMode == sessionFitActual {
			cs.updateActualPanOnPointer(c, ev.X, ev.Y)
		}
		x, y, inside, ok := cs.normalizedBounds(c, ev.X, ev.Y)
		held := cs.hasHeldButton()
		if !ok || (!inside && !held) {
			return false
		}
		cs.inputMu.Lock()
		cs.lastPointerX, cs.lastPointerY = x, y
		cs.inputMu.Unlock()
		if held {
			cs.queueDragMove(x, y)
		} else {
			cs.queuePointerMove(x, y)
		}
		return false
	case ui.InputPointerDown:
		x, y, inside, ok := cs.normalizedBounds(c, ev.X, ev.Y)
		if !ok || !inside {
			if !relLocked {
				return false
			}
			x, y = cs.lockedFallbackNormCoords()
		}
		cs.flushScroll()
		seq := cs.cancelPendingPointerMoveWithSeq()
		button := mouseButton(ev.Button)
		cs.inputMu.Lock()
		if cs.heldButtons == nil {
			cs.heldButtons = make(map[string]bool)
		}
		cs.heldButtons[button] = true
		cs.heldMouseButtonsCount.Store(int32(len(cs.heldButtons)))
		cs.lastPointerX, cs.lastPointerY = x, y
		cs.inputMu.Unlock()
		cs.sendInput(input.Event{Type: "mouse", Action: "down", X: x, Y: y, Relative: relLocked, Button: button, Seq: seq})
		return true
	case ui.InputPointerUp:
		button := mouseButton(ev.Button)
		cs.flushScroll()
		x, y, _, ok := cs.normalizedBounds(c, ev.X, ev.Y)
		cs.inputMu.Lock()
		if ok {
			cs.lastPointerX, cs.lastPointerY = x, y
		} else if cs.lastPointerX == 0 && cs.lastPointerY == 0 {
			x, y = 0.5, 0.5
		} else {
			x, y = cs.lastPointerX, cs.lastPointerY
		}
		delete(cs.heldButtons, button)
		cs.heldMouseButtonsCount.Store(int32(len(cs.heldButtons)))
		cs.inputMu.Unlock()
		seq := cs.flushPendingDragMoveWithSeq(true)
		cs.sendInput(input.Event{Type: "mouse", Action: "up", X: x, Y: y, Relative: relLocked, Button: button, Seq: seq})
		return true
	case ui.InputScroll:
		x, y, inside, ok := cs.normalizedBounds(c, ev.X, ev.Y)
		if !ok || !inside {
			if !relLocked {
				return false
			}
			x, y = cs.lockedFallbackNormCoords()
		}
		cs.inputMu.Lock()
		deltaX, deltaY, nextRemX, nextRemY := scaleInputScrollDelta(
			runtime.GOOS, ev.Precise, float64(ev.DX), float64(ev.DY), cs.scrollRemX, cs.scrollRemY,
		)
		cs.scrollRemX = nextRemX
		cs.scrollRemY = nextRemY
		cs.inputMu.Unlock()
		if deltaY == 0 && deltaX == 0 {
			return false
		}
		if ev.Precise {
			cs.flushPendingDragMove()
			cs.queueScroll(x, y, deltaX, deltaY)
		} else {
			cs.flushScroll()
			seq := cs.flushPendingDragMoveWithSeq(true)
			cs.sendInput(input.Event{Type: "mouse", Action: "wheel", X: x, Y: y, Relative: relLocked, Delta: deltaY, DeltaX: deltaX, Seq: seq})
		}
		return false
	}
	return false
}
