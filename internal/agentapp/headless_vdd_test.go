package agentapp

import (
	"errors"
	"image"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/vdd"
)

type fakeHeadlessVDDHandle struct {
	stopped atomic.Int32
}

func (h *fakeHeadlessVDDHandle) Stop() {
	h.stopped.Add(1)
}

func TestHeadlessVDDControllerLifecycleCooldownAndConcurrentDisable(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	var starts atomic.Int32
	var mu sync.Mutex
	var nextErr error
	var handles []*fakeHeadlessVDDHandle

	ctrl := &headlessVDDController{
		cooldown: 15 * time.Second,
		nowFn:    func() time.Time { return now },
		startFn: func(mode vdd.Mode) (headlessVDDHandle, error) {
			starts.Add(1)
			mu.Lock()
			err := nextErr
			mu.Unlock()
			if err != nil {
				return nil, err
			}
			h := &fakeHeadlessVDDHandle{}
			mu.Lock()
			handles = append(handles, h)
			mu.Unlock()
			return h, nil
		},
	}

	// 1. Privacy curtain already active -> must NOT touch VDD.
	if activated, err := ctrl.Ensure(vdd.Mode{Width: 1920, Height: 1080, Sync: 60}, true); activated || err != nil {
		t.Fatalf("Ensure(curtainActive=true) = (%v, %v), want (false, nil)", activated, err)
	}
	if starts.Load() != 0 {
		t.Fatalf("starts = %d, want 0 when privacy curtain active", starts.Load())
	}

	// 2. Failure triggers cooldown so transient retries do not spam SwDeviceCreate.
	mu.Lock()
	nextErr = vdd.ErrDriverNotInstalled
	mu.Unlock()
	if activated, err := ctrl.Ensure(vdd.Mode{Width: 1920, Height: 1080, Sync: 60}, false); activated || !errors.Is(err, vdd.ErrDriverNotInstalled) {
		t.Fatalf("Ensure(driver missing) = (%v, %v), want (false, ErrDriverNotInstalled)", activated, err)
	}
	if activated, err := ctrl.Ensure(vdd.Mode{Width: 1920, Height: 1080, Sync: 60}, false); activated || !errors.Is(err, errHeadlessVDDCooldown) {
		t.Fatalf("Ensure(during cooldown) = (%v, %v), want (false, errHeadlessVDDCooldown)", activated, err)
	}
	if starts.Load() != 1 {
		t.Fatalf("starts during cooldown = %d, want 1", starts.Load())
	}

	// 3. After cooldown elapses and driver becomes ready, activation succeeds and is idempotent.
	now = now.Add(20 * time.Second)
	mu.Lock()
	nextErr = nil
	mu.Unlock()
	if activated, err := ctrl.Ensure(vdd.Mode{Width: 1920, Height: 1080, Sync: 60}, false); !activated || err != nil {
		t.Fatalf("Ensure(ready) = (%v, %v), want (true, nil)", activated, err)
	}
	if !ctrl.Active() {
		t.Fatal("expected controller Active() == true")
	}
	if activated, err := ctrl.Ensure(vdd.Mode{Width: 1920, Height: 1080, Sync: 60}, false); activated || err != nil {
		t.Fatalf("Ensure(already active) = (%v, %v), want (false, nil)", activated, err)
	}
	if starts.Load() != 2 {
		t.Fatalf("starts after idempotent Ensure = %d, want 2", starts.Load())
	}

	// 4. Disable stops handle cleanly and clears active state.
	ctrl.Disable()
	if ctrl.Active() {
		t.Fatal("expected controller Active() == false after Disable")
	}
	if got := handles[0].stopped.Load(); got != 1 {
		t.Fatalf("handle Stop calls = %d, want 1", got)
	}

	// 5. Concurrent Disable while startFn is in flight MUST immediately tear down
	// the late handle so no ghost virtual monitor leaks after disconnect (L-044).
	inStart := make(chan struct{})
	releaseStart := make(chan struct{})
	lateHandle := &fakeHeadlessVDDHandle{}
	ctrl.startFn = func(vdd.Mode) (headlessVDDHandle, error) {
		close(inStart)
		<-releaseStart
		return lateHandle, nil
	}
	done := make(chan bool, 1)
	go func() {
		activated, _ := ctrl.Ensure(vdd.Mode{Width: 1920, Height: 1080, Sync: 60}, false)
		done <- activated
	}()
	<-inStart
	ctrl.Disable()
	close(releaseStart)
	if activated := <-done; activated {
		t.Fatal("expected Ensure to report activated=false after concurrent Disable")
	}
	if ctrl.Active() {
		t.Fatal("expected controller Active() == false after raced Disable")
	}
	if got := lateHandle.stopped.Load(); got != 1 {
		t.Fatalf("lateHandle Stop calls = %d, want 1", got)
	}
}

func TestLiveSessionTryActivateHeadlessVDDResetsMonitorsAndStopsOnSessionClose(t *testing.T) {
	handle := &fakeHeadlessVDDHandle{}
	var gotMode vdd.Mode
	a := &agent{}
	a.headlessVDD.startFn = func(mode vdd.Mode) (headlessVDDHandle, error) {
		gotMode = mode
		return handle, nil
	}
	s := &liveSession{
		agent: a,
		id:    "sess-lid-closed",
		monitors: []capture.Monitor{
			{ID: 0, Name: "Stale Closed Panel", Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60, Primary: true},
		},
		monitorsAt: time.Now(),
	}
	s.monitorID.Store(0)
	s.videoSettings.Store(&protocol.VideoSettings{Width: 2560, Height: 1440, FPS: 60})
	a.sessions = map[string]*liveSession{s.id: s}
	a.current = s

	activated, err := s.tryActivateHeadlessVDD("no_monitor")
	if err != nil || !activated {
		t.Fatalf("tryActivateHeadlessVDD = (%v, %v), want (true, nil)", activated, err)
	}
	if gotMode.Width != 2560 || gotMode.Height != 1440 || gotMode.Sync != 60 {
		t.Fatalf("headless VDD mode = %+v, want 2560x1440@60", gotMode)
	}
	if s.monitorID.Load() != -1 {
		t.Fatalf("monitorID = %d, want -1 so new virtual display is selected", s.monitorID.Load())
	}
	s.monitorsMu.RLock()
	cachedLen := len(s.monitors)
	s.monitorsMu.RUnlock()
	if cachedLen != 0 {
		t.Fatalf("cached monitors len = %d, want 0 after cache invalidation", cachedLen)
	}

	// Closing the last desktop session must automatically unplug the headless virtual display.
	a.sessionClosed(s)
	if a.isHeadlessVDDActive() {
		t.Fatal("expected headless VDD disabled after last desktop session closed")
	}
	if got := handle.stopped.Load(); got != 1 {
		t.Fatalf("headless VDD Stop calls = %d, want 1", got)
	}
}

func TestNoMonitorWarningUsesDesktopUnavailableGuidance(t *testing.T) {
	code, msg := transientCaptureWarningForError(errNoMonitorAvailable)
	if code != protocol.ErrorCodeDesktopUnavailable {
		t.Fatalf("code = %q, want %q", code, protocol.ErrorCodeDesktopUnavailable)
	}
	if msg != noMonitorDesktopUnavailableMsg {
		t.Fatalf("msg = %q, want %q", msg, noMonitorDesktopUnavailableMsg)
	}
}
