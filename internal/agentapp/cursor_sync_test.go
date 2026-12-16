package agentapp

import (
	"context"
	"sync"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestEffectiveHideRemoteCursorRespectsForceFlagAcrossPlatforms(t *testing.T) {
	s := &liveSession{}
	if s.effectiveHideRemoteCursor(protocol.VideoSettings{}) {
		t.Fatal("default VideoSettings must not hide remote cursor")
	}
	if got := s.effectiveHideRemoteCursor(protocol.VideoSettings{HideRemoteCursor: true}); got != input.CurrentCursorShapeSupported() {
		t.Fatalf("HideRemoteCursor=true returned %v, want %v (CurrentCursorShapeSupported)", got, input.CurrentCursorShapeSupported())
	}
	if !s.effectiveHideRemoteCursor(protocol.VideoSettings{ForceHideRemoteCursor: true}) {
		t.Fatal("ForceHideRemoteCursor=true must hide remote cursor on all host platforms (Windows/macOS/Linux)")
	}
	if (*liveSession)(nil).effectiveHideRemoteCursor(protocol.VideoSettings{ForceHideRemoteCursor: true}) {
		t.Fatal("nil liveSession must return false")
	}
}

func TestRunCursorShapeSyncDeduplicatesAndStopsOnCancel(t *testing.T) {
	shapes := []struct {
		shape string
		ok    bool
	}{
		{"default", true},
		{"default", true},
		{"", false},
		{"text", true},
		{"text", true},
		{"pointer", true},
	}

	var mu sync.Mutex
	idx := 0
	var sent []string

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		runCursorShapeSyncWith(ctx, 2*time.Millisecond, func() (string, bool) {
			mu.Lock()
			defer mu.Unlock()
			if idx >= len(shapes) {
				cancel()
				return "pointer", true
			}
			item := shapes[idx]
			idx++
			return item.shape, item.ok
		}, func(shape string) {
			mu.Lock()
			sent = append(sent, shape)
			mu.Unlock()
		})
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runCursorShapeSyncWith did not exit on context cancel")
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"default", "text", "pointer"}
	if len(sent) != len(want) {
		t.Fatalf("sent shapes = %v, want %v", sent, want)
	}
	for i := range want {
		if sent[i] != want[i] {
			t.Fatalf("sent[%d] = %q, want %q (all=%v)", i, sent[i], want[i], sent)
		}
	}
}

func TestCursorShapePollIntervalIs60Hz(t *testing.T) {
	if cursorShapePollInterval != 16*time.Millisecond {
		t.Fatalf("cursorShapePollInterval = %v, want 16ms (60Hz)", cursorShapePollInterval)
	}
}
