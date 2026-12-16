package agentapp

import (
	"image"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
)

type stubCursorInjector struct {
	onInject func(input.Event)
}

func (s *stubCursorInjector) Inject(event input.Event) error {
	if s.onInject != nil {
		s.onInject(event)
	}
	return nil
}

func TestThrottledRemoteMouseFlickDoesNotTriggerFalseLocalPreemption(t *testing.T) {
	curX, curY := 100.0, 100.0
	inj := &stubCursorInjector{
		onInject: func(ev input.Event) {
			if ev.Type == "mouse" && ev.Action == "move" {
				curX = ev.X * 1920
				curY = ev.Y * 1080
			}
		},
	}

	s := &liveSession{
		agent:       &agent{injector: inj},
		permissions: protocol.Permissions{Mouse: true, Keyboard: true},
		monitors:    []capture.Monitor{{ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), Primary: true}},
		cursorPosFn: func() (float64, float64, bool) { return curX, curY, true },
	}
	s.localPriority.Store(true)

	// First move establishes cursor baseline at (192, 108).
	s.dispatchQueuedInput(input.Event{Type: "mouse", Action: "move", X: 0.1, Y: 0.1})
	// Rapid flick <50ms later moves OS cursor to (1536, 540), hitting the 50ms
	// tracking throttle so lastCursorX/Y stay at the older position.
	s.dispatchQueuedInput(input.Event{Type: "mouse", Action: "move", X: 0.8, Y: 0.5})
	if !s.cursorTrackStale.Load() {
		t.Fatal("expected cursorTrackStale=true after throttled mouse move")
	}

	// Simulate >150ms idle before the remote user starts typing: localPreemptActive
	// MUST re-sync the stale baseline instead of misreading the remote flick as
	// local human mouse movement and freezing input for 1.5s.
	s.lastRemoteMouseAt.Store(time.Now().Add(-300 * time.Millisecond).UnixMilli())
	if s.localPreemptActive() {
		t.Fatal("throttled remote mouse flick triggered false 1.5s local preemption")
	}
	if s.cursorTrackStale.Load() {
		t.Fatal("cursorTrackStale should be cleared after re-syncing baseline")
	}

	// Now simulate genuine local physical mouse movement >12px: preemption MUST trigger.
	curX += 120
	if !s.localPreemptActive() {
		t.Fatal("genuine local cursor movement after baseline sync failed to preempt")
	}
}
