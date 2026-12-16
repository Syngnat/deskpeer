package agentapp

import (
	"image"
	"math"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/input"
)

func TestMapInputUsesSelectedMonitor(t *testing.T) {
	s := &liveSession{}
	s.monitors = []capture.Monitor{
		{ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), Primary: true},
		{ID: 1, Bounds: image.Rect(1920, 0, 3840, 1080)},
	}
	s.monitorID.Store(1)
	event, err := s.mapInput(input.Event{Type: "mouse", Action: "move", X: 0.5, Y: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	if event.X != 0.75 || event.Y != 0.5 {
		t.Fatalf("mapped point = %v,%v", event.X, event.Y)
	}
}

func TestSessionDefaultsToPrimaryMonitorWhenDisplay2IsPrimary(t *testing.T) {
	s := &liveSession{}
	s.monitors = []capture.Monitor{
		{ID: 0, Name: "Display 1", Bounds: image.Rect(-1920, 0, 0, 1080), RefreshRate: 60, Primary: false},
		{ID: 1, Name: "Display 2", Bounds: image.Rect(0, 0, 2560, 1440), RefreshRate: 144, Primary: true},
	}
	s.monitorsAt = time.Now()
	s.monitorID.Store(-1)

	if hz := s.currentRefreshRate(); hz != 144 {
		t.Fatalf("currentRefreshRate() before resolve = %d, want 144 (primary display)", hz)
	}

	mon, ok := s.currentMonitor()
	if !ok || mon.ID != 1 || !mon.Primary {
		t.Fatalf("currentMonitor() = (%#v, %v), want Display 2 (ID=1, Primary=true)", mon, ok)
	}
	if got := s.monitorID.Load(); got != 1 {
		t.Fatalf("stored monitorID = %d, want 1", got)
	}

	// Mouse input must map to Display 2 (primary), not Display 1.
	s.monitorID.Store(-1)
	event, err := s.mapInput(input.Event{Type: "mouse", Action: "move", X: 0.5, Y: 0.5})
	if err != nil {
		t.Fatalf("mapInput failed: %v", err)
	}
	// Display 2 center is (1280, 720) inside virtual rect (-1920, 0)-(2560, 1440) => x = 3200/4480.
	wantX := 3200.0 / 4480.0
	if math.Abs(event.X-wantX) > 1e-6 || math.Abs(event.Y-0.5) > 1e-6 {
		t.Fatalf("mapped point = (%v, %v), want (%v, 0.5)", event.X, event.Y, wantX)
	}

	// Unplugged/stale monitor ID falls back to the primary display instead of failing capture.
	s.monitorID.Store(99)
	fallback, ok := s.currentMonitor()
	if !ok || fallback.ID != 1 {
		t.Fatalf("stale monitorID fallback = (%#v, %v), want Display 2 (ID=1)", fallback, ok)
	}
}
