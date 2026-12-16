package agentapp

import (
	"image"
	"testing"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/input"
)

func TestLiveSessionMapsInputToSelectedMonitor(t *testing.T) {
	s := &liveSession{monitors: []capture.Monitor{
		{ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), Primary: true},
		{ID: 1, Bounds: image.Rect(1920, 0, 3840, 1080)},
	}}
	s.monitorID.Store(1)
	event, err := s.mapInput(input.Event{Type: "mouse", Action: "move", X: 0.5, Y: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	if event.X != 0.75 || event.Y != 0.5 {
		t.Fatalf("mapped = %v,%v", event.X, event.Y)
	}
	text, err := s.mapInput(input.Event{Type: "text", Text: "hello"})
	if err != nil || text.Text != "hello" {
		t.Fatalf("text changed: %#v err=%v", text, err)
	}
}
