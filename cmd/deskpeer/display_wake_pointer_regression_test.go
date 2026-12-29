package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestApplyMonitorDefaultsPreservesNativeWhenHostWakesFromSimulatedResolution(t *testing.T) {
	cs := &controllerSession{
		selectedMonitor: 0,
		videoFPSIndex:   protocol.FPSIndex(60),
	}

	// Case 1: Host initially reported 1024x768 (Windows simulated display); user stayed on Native (index 0).
	monSim := protocol.MonitorInfo{ID: 0, Name: "Display 1", Width: 1024, Height: 768, RefreshRate: 60, Primary: true}
	cs.monitors = []protocol.MonitorInfo{monSim}
	cs.applyMonitorDefaults(monSim)
	if cs.videoResolutionIndex != 0 || cs.resolutionPresets[0].Width != 1024 || cs.resolutionPresets[0].Height != 768 {
		t.Fatalf("initial simulated presets = %+v (idx=%d)", cs.resolutionPresets, cs.videoResolutionIndex)
	}

	// Host wakes up through 1280x720 -> must stay Native (index 0).
	mon720 := protocol.MonitorInfo{ID: 0, Name: "Display 1", Width: 1280, Height: 720, RefreshRate: 60, Primary: true}
	cs.monitors = []protocol.MonitorInfo{mon720}
	cs.applyMonitorDefaultsPreservingResolution(mon720, true)
	if cs.videoResolutionIndex != 0 {
		t.Fatalf("after 1024x768 -> 1280x720, videoResolutionIndex = %d, want 0 (Native)", cs.videoResolutionIndex)
	}

	// Host finishes waking up to 2560x1440 on the same monitor ID 0.
	// Because the user was on Native (index 0), they must upgrade to Native 2560x1440 (index 0),
	// NOT get trapped on the 720p downscale preset simply because 1280x720 exists in the new preset list.
	monWoken := protocol.MonitorInfo{ID: 0, Name: "Display 1", Width: 2560, Height: 1440, RefreshRate: 144, Primary: true}
	cs.monitors = []protocol.MonitorInfo{monWoken}
	cs.applyMonitorDefaultsPreservingResolution(monWoken, true)
	if cs.videoResolutionIndex != 0 {
		t.Fatalf("after host woke 1280x720 -> 2560x1440, videoResolutionIndex = %d (%+v), want 0 (Native 2560x1440)",
			cs.videoResolutionIndex, cs.resolutionPresets[cs.videoResolutionIndex])
	}
	if cs.resolutionPresets[0].Width != 2560 || cs.resolutionPresets[0].Height != 1440 {
		t.Fatalf("Native preset = %+v, want 2560x1440", cs.resolutionPresets[0])
	}

	// Case 2: If the user explicitly chose a downscaled preset (1080p, index > 0),
	// same-monitor refreshes must continue preserving that choice.
	idx1080 := -1
	for i, p := range cs.resolutionPresets {
		if p.Width == 1920 && p.Height == 1080 {
			idx1080 = i
			break
		}
	}
	if idx1080 <= 0 {
		t.Fatalf("expected 1080p preset at index > 0 for 2560x1440, presets=%+v", cs.resolutionPresets)
	}
	cs.videoResolutionIndex = idx1080
	cs.applyMonitorDefaultsPreservingResolution(monWoken, true)
	if cs.videoResolutionIndex != idx1080 {
		t.Fatalf("explicit 1080p preset lost on same-monitor refresh: got idx %d, want %d", cs.videoResolutionIndex, idx1080)
	}
}

func TestControlVideoStatusUnchangedPolicyEchoPreservesDecodedRemoteSize(t *testing.T) {
	// Case 1: Initial ControlVideoStatus arriving AFTER decoded frames already
	// established an aligned surface size (1376x768) must not clobber it back to 1366x768.
	csInitial := &controllerSession{}
	csInitial.remoteVideoWidth.Store(1376)
	csInitial.remoteVideoHeight.Store(768)

	initialMsg, err := json.Marshal(protocol.ControlMessage{
		Type:      protocol.ControlVideoStatus,
		Transport: protocol.VideoTransport(protocol.VideoCodecHEVC),
		Codec:     protocol.VideoCodecHEVC,
		Video:     &protocol.VideoSettings{Width: 1366, Height: 768, FPS: 60, Codec: protocol.VideoCodecHEVC},
	})
	if err != nil {
		t.Fatalf("marshal initial: %v", err)
	}
	csInitial.handleControl(initialMsg)
	if gotW, gotH := csInitial.remoteVideoWidth.Load(), csInitial.remoteVideoHeight.Load(); gotW != 1376 || gotH != 768 {
		t.Fatalf("initial ControlVideoStatus overwrote decoded remoteVideoSize to %dx%d, want 1376x768", gotW, gotH)
	}

	// Case 2: Subsequent unchanged ControlVideoStatus echo also preserves decoded 1376x768.
	cs := &controllerSession{
		videoSettings: protocol.VideoSettings{Width: 1366, Height: 768, FPS: 60, Codec: protocol.VideoCodecHEVC},
	}
	cs.remoteVideoWidth.Store(1376)
	cs.remoteVideoHeight.Store(768)

	echo, err := json.Marshal(protocol.ControlMessage{
		Type:      protocol.ControlVideoStatus,
		Transport: protocol.VideoTransport(protocol.VideoCodecHEVC),
		Codec:     protocol.VideoCodecHEVC,
		Video:     &protocol.VideoSettings{Width: 1366, Height: 768, FPS: 60, Codec: protocol.VideoCodecHEVC},
	})
	if err != nil {
		t.Fatalf("marshal echo: %v", err)
	}
	cs.handleControl(echo)
	if gotW, gotH := cs.remoteVideoWidth.Load(), cs.remoteVideoHeight.Load(); gotW != 1376 || gotH != 768 {
		t.Fatalf("unchanged ControlVideoStatus echo overwrote decoded remoteVideoSize to %dx%d, want 1376x768", gotW, gotH)
	}

	// A genuine resolution change (1366x768 -> 2560x1440) MUST update remoteVideoWidth/Height.
	resize, err := json.Marshal(protocol.ControlMessage{
		Type:      protocol.ControlVideoStatus,
		Transport: protocol.VideoTransport(protocol.VideoCodecHEVC),
		Codec:     protocol.VideoCodecHEVC,
		Video:     &protocol.VideoSettings{Width: 2560, Height: 1440, FPS: 60, Codec: protocol.VideoCodecHEVC},
	})
	if err != nil {
		t.Fatalf("marshal resize: %v", err)
	}
	cs.handleControl(resize)
	if gotW, gotH := cs.remoteVideoWidth.Load(), cs.remoteVideoHeight.Load(); gotW != 2560 || gotH != 1440 {
		t.Fatalf("real resolution change ControlVideoStatus left remoteVideoSize at %dx%d, want 2560x1440", gotW, gotH)
	}
}

type fakeRetryPresenter struct {
	initErr error
	inits   int
	closed  bool
}

func (p *fakeRetryPresenter) Init(_ uintptr, _, _ int, _ bool) error {
	p.inits++
	return p.initErr
}
func (p *fakeRetryPresenter) SetViewport(_, _, _, _ int, _ display.ScaleMode, _, _ float64) error {
	return nil
}
func (p *fakeRetryPresenter) SetVisible(_ bool)                                       {}
func (p *fakeRetryPresenter) PresentSurface(_ context.Context, _ media.DecodedSurface) error { return nil }
func (p *fakeRetryPresenter) PresentBGRA(_ context.Context, _ []byte, _, _, _ int) error     { return nil }
func (p *fakeRetryPresenter) SupportsZeroCopy() bool                                  { return true }
func (p *fakeRetryPresenter) Stats() display.PresenterStats                           { return display.PresenterStats{Backend: "fake"} }
func (p *fakeRetryPresenter) Close() error {
	p.closed = true
	return nil
}

func TestEnsureNativePresenterDefersZeroHandleAndRetriesTransientInit(t *testing.T) {
	origFactory := newVideoPresenterFn
	t.Cleanup(func() { newVideoPresenterFn = origFactory })

	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	var handle uintptr
	var nextInitErr error
	var created []*fakeRetryPresenter
	newVideoPresenterFn = func() display.VideoPresenter {
		p := &fakeRetryPresenter{initErr: nextInitErr}
		created = append(created, p)
		return p
	}

	cs := &controllerSession{id: "sess-presenter-retry"}
	cs.presenterBridge.nativeHandleFn = func() uintptr { return handle }
	cs.presenterBridge.initNowFn = func() time.Time { return now }

	// 1. Zero handle (window not yet realized) must NOT latch unavailable=true.
	cs.presenterBridge.mu.Lock()
	p := cs.ensureNativePresenterLocked(1280, 720)
	cs.presenterBridge.mu.Unlock()
	if p != nil {
		t.Fatal("expected nil presenter when handle == 0")
	}
	if cs.nativePresenterUnavailable() {
		t.Fatal("handle == 0 permanently latched presenterBridge.unavailable=true")
	}

	// 2. Transient Init failure (non-ErrPresenterUnavailable) retries after cooldown.
	handle = 0x1234
	nextInitErr = errors.New("DXGI_ERROR_DEVICE_RESET temporary")
	cs.presenterBridge.mu.Lock()
	p = cs.ensureNativePresenterLocked(1280, 720)
	cs.presenterBridge.mu.Unlock()
	if p != nil || cs.nativePresenterUnavailable() {
		t.Fatalf("transient init err latched unavailable=%v (p=%v), want retryable", cs.nativePresenterUnavailable(), p)
	}

	// Still inside cooldown -> skips retry without constructing a new presenter.
	beforeCount := len(created)
	now = now.Add(500 * time.Millisecond)
	cs.presenterBridge.mu.Lock()
	p = cs.ensureNativePresenterLocked(1280, 720)
	cs.presenterBridge.mu.Unlock()
	if p != nil || len(created) != beforeCount {
		t.Fatalf("retried inside cooldown: p=%v created=%d->%d", p, beforeCount, len(created))
	}

	// After cooldown -> succeeds and attaches Direct Display.
	now = now.Add(time.Second)
	nextInitErr = nil
	cs.presenterBridge.mu.Lock()
	p = cs.ensureNativePresenterLocked(1280, 720)
	cs.presenterBridge.mu.Unlock()
	if p == nil || cs.nativePresenterUnavailable() {
		t.Fatalf("expected presenter init recovery after cooldown, got p=%v unavailable=%v", p, cs.nativePresenterUnavailable())
	}

	// 3. Permanent display.ErrPresenterUnavailable must latch unavailable=true immediately.
	csPerm := &controllerSession{id: "sess-presenter-perm"}
	csPerm.presenterBridge.nativeHandleFn = func() uintptr { return 0x5678 }
	csPerm.presenterBridge.initNowFn = func() time.Time { return now }
	nextInitErr = display.ErrPresenterUnavailable
	csPerm.presenterBridge.mu.Lock()
	pPerm := csPerm.ensureNativePresenterLocked(1280, 720)
	csPerm.presenterBridge.mu.Unlock()
	if pPerm != nil || !csPerm.nativePresenterUnavailable() {
		t.Fatalf("ErrPresenterUnavailable = (p=%v, unavailable=%v), want (nil, true)", pPerm, csPerm.nativePresenterUnavailable())
	}
}

func TestPointerMoveCadenceForLinkAdaptsOnTURNAndPreservesLANP2P(t *testing.T) {
	// LAN / low-RTT P2P preserves full 250 Hz (60fps) and 500 Hz (>=90fps).
	if got := pointerMoveCadenceForLink(true, 60, false, 5); got != 4*time.Millisecond {
		t.Fatalf("LAN P2P 60fps = %v, want 4ms", got)
	}
	if got := pointerMoveCadenceForLink(true, 120, false, 5); got != 2*time.Millisecond {
		t.Fatalf("LAN P2P 120fps = %v, want 2ms", got)
	}

	// TURN relay at 53 ms (field report Shenzhen 200M relay): caps to 8 ms (125 Hz).
	if got := pointerMoveCadenceForLink(true, 60, true, 53); got != 8*time.Millisecond {
		t.Fatalf("TURN 53ms 60fps = %v, want 8ms", got)
	}
	if got := pointerMoveCadenceForLink(true, 120, true, 53); got != 8*time.Millisecond {
		t.Fatalf("TURN 53ms 120fps = %v, want 8ms", got)
	}

	// High-RTT TURN relay (>= 80 ms): 12 ms on pointer channel, 16 ms on ordered input fallback.
	if got := pointerMoveCadenceForLink(true, 60, true, 95); got != 12*time.Millisecond {
		t.Fatalf("TURN 95ms pointer = %v, want 12ms", got)
	}
	if got := pointerMoveCadenceForLink(false, 60, true, 95); got != 16*time.Millisecond {
		t.Fatalf("TURN 95ms fallback = %v, want 16ms", got)
	}

	// High-RTT WAN P2P (>= 60 ms): 8 ms.
	if got := pointerMoveCadenceForLink(true, 60, false, 70); got != 8*time.Millisecond {
		t.Fatalf("WAN P2P 70ms = %v, want 8ms", got)
	}

	// Verify controllerSession.currentPointerMoveInterval wires relay + RTT atomics cleanly.
	cs := &controllerSession{}
	cs.targetVideoFPSAtomic.Store(60)
	cs.videoRelayActive.Store(true)
	cs.measuredRTTMicros.Store(53_000)
	if got := cs.currentPointerMoveInterval(true); got != 8*time.Millisecond {
		t.Fatalf("cs.currentPointerMoveInterval(TURN 53ms) = %v, want 8ms", got)
	}
}
