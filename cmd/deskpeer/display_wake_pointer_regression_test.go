package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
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

func TestPointerMoveCadenceForStatePreservesFullRateWhenUncongestedAndBacksOffOnBacklog(t *testing.T) {
	// LAN / low-RTT P2P preserves full 250 Hz (60fps) and 500 Hz (>=90fps).
	if got := pointerMoveCadenceForState(true, 60, 0, false, 5); got != 4*time.Millisecond {
		t.Fatalf("LAN P2P 60fps = %v, want 4ms", got)
	}
	if got := pointerMoveCadenceForState(true, 120, 0, false, 5); got != 2*time.Millisecond {
		t.Fatalf("LAN P2P 120fps = %v, want 2ms", got)
	}

	// Uncongested TURN relay (0 B buffered), even at 113 ms RTT (field report),
	// MUST keep full native 4ms/2ms cadence instead of adding 0-12 ms coalescing
	// lag and 12ms vs 16.67ms beat stutter on top of WAN RTT.
	if got := pointerMoveCadenceForState(true, 60, 0, true, 113); got != 4*time.Millisecond {
		t.Fatalf("uncongested TURN 113ms 60fps = %v, want 4ms", got)
	}
	if got := pointerMoveCadenceForState(true, 120, 0, true, 113); got != 2*time.Millisecond {
		t.Fatalf("uncongested TURN 113ms 120fps = %v, want 2ms", got)
	}
	if got := pointerMoveCadenceForState(true, 60, pointerCongestionThrottleBytes, true, 113); got != 4*time.Millisecond {
		t.Fatalf("at 4KiB threshold TURN 113ms = %v, want 4ms", got)
	}

	// Moderate SCTP backlog (> 4 KiB) backs off to 8 ms on low/mid RTT, or 12 ms on high-RTT TURN.
	if got := pointerMoveCadenceForState(true, 60, pointerCongestionThrottleBytes+1, true, 53); got != 8*time.Millisecond {
		t.Fatalf("congested TURN 53ms = %v, want 8ms", got)
	}
	if got := pointerMoveCadenceForState(true, 60, pointerCongestionThrottleBytes+1, true, 113); got != 12*time.Millisecond {
		t.Fatalf("congested TURN 113ms = %v, want 12ms", got)
	}
	if got := pointerMoveCadenceForState(true, 60, pointerHighBacklogBytes+1, false, 15); got != 12*time.Millisecond {
		t.Fatalf("high backlog P2P = %v, want 12ms", got)
	}

	// Ordered Input fallback stays at 12 ms when uncongested and backs off to 16 ms when congested.
	if got := pointerMoveCadenceForState(false, 60, 0, true, 113); got != 12*time.Millisecond {
		t.Fatalf("uncongested fallback = %v, want 12ms", got)
	}
	if got := pointerMoveCadenceForState(false, 60, pointerCongestionThrottleBytes+1, true, 113); got != 16*time.Millisecond {
		t.Fatalf("congested fallback = %v, want 16ms", got)
	}

	// Verify controllerSession.currentPointerMoveInterval & diagnostics report pointer/cursor visibility.
	cs := &controllerSession{id: "sess-ptr-diag", targetName: "cky", targetPlatform: "windows"}
	cs.targetVideoFPSAtomic.Store(60)
	cs.videoRelayActive.Store(true)
	cs.measuredRTTMicros.Store(113_500)
	cs.showLocalCursor.Store(false)
	if got := cs.currentPointerMoveInterval(true, 0); got != 4*time.Millisecond {
		t.Fatalf("cs.currentPointerMoveInterval(TURN 113.5ms, 0B) = %v, want 4ms", got)
	}
	if got := cs.currentPointerMoveInterval(true, pointerCongestionThrottleBytes+1); got != 12*time.Millisecond {
		t.Fatalf("cs.currentPointerMoveInterval(TURN 113.5ms, >4KiB) = %v, want 12ms", got)
	}
	report := cs.diagnosticsMarkdownReport()
	if !strings.Contains(report, "- **Pointer Channel**: nil (input-fallback via nil, cadence 12ms)\n") {
		t.Fatalf("diagnostics missing Pointer Channel line:\n%s", report)
	}
	if !strings.Contains(report, "- **Cursor Mode**: local=false, remoteHidden=false, relative=false\n") {
		t.Fatalf("diagnostics missing Cursor Mode line:\n%s", report)
	}
}

func TestQueueDragMoveAndPointerSendLoopPreserve4msCadenceOnUncongestedHighRTTTURN(t *testing.T) {
	t.Run("queueDragMove emits at 4ms boundary on uncongested 113.5ms TURN", func(t *testing.T) {
		inputDC, events, cleanup := newLoopbackPointerChannels(t)
		defer cleanup()

		done := make(chan struct{})
		defer close(done)

		now := time.Date(2026, 12, 29, 13, 35, 0, 0, time.UTC)
		cs := &controllerSession{
			id:          "sess-drag-turn",
			permissions: protocol.AllPermissions(),
			channels:    session.Channels{Input: inputDC},
			done:        done,
			nowFn:       func() time.Time { return now },
		}
		cs.bindAtomicInputChannels()
		cs.setInputReady(true)
		cs.targetVideoFPSAtomic.Store(60)
		cs.videoRelayActive.Store(true)
		cs.measuredRTTMicros.Store(113_500)
		cs.remoteVideoWidth.Store(2560)
		cs.remoteVideoHeight.Store(1440)
		cs.heldMouseButtonsCount.Store(1)

		// First drag move emits immediately.
		cs.queueDragMove(0.10, 0.10)
		ev1 := waitLoopbackInputEvent(t, events)
		if ev1.X != 0.10 || ev1.Y != 0.10 {
			t.Fatalf("first drag move = (%.2f, %.2f), want (0.10, 0.10)", ev1.X, ev1.Y)
		}

		// At +2ms (< 4ms), move must coalesce into dragState.pending without immediate emit.
		now = now.Add(2 * time.Millisecond)
		cs.queueDragMove(0.20, 0.20)
		cs.pointerMu.Lock()
		pendingAt2ms := cs.dragState.pending
		cs.pointerMu.Unlock()
		if !pendingAt2ms {
			t.Fatal("expected drag move at +2ms to coalesce into dragState.pending")
		}

		// At +4ms (native 250 Hz boundary, well below v0.1.67's 12ms TURN throttle),
		// queueDragMove MUST emit immediately instead of staying throttled in pending.
		now = now.Add(2 * time.Millisecond)
		cs.queueDragMove(0.30, 0.30)
		cs.pointerMu.Lock()
		pendingAt4ms := cs.dragState.pending
		cs.pointerMu.Unlock()
		if pendingAt4ms {
			t.Fatal("drag move at +4ms on uncongested 113.5ms TURN remained pending (regressed to >4ms throttle)")
		}
		ev2 := waitLoopbackInputEvent(t, events)
		if ev2.X != 0.30 || ev2.Y != 0.30 || ev2.Seq <= ev1.Seq {
			t.Fatalf("second drag move = %+v (prev seq=%d), want (0.30, 0.30) with monotonic seq", ev2, ev1.Seq)
		}
	})

	t.Run("pointerSendLoop and diagnostics cover open Pointer channel and cursor snapshots", func(t *testing.T) {
		ptrDC, events, cleanup := newLoopbackPointerChannels(t)
		defer cleanup()

		done := make(chan struct{})
		defer close(done)

		cs := &controllerSession{
			id:             "sess-ptr-open",
			targetName:     "cky",
			targetPlatform: "windows",
			permissions:    protocol.AllPermissions(),
			channels:       session.Channels{Pointer: ptrDC, Input: ptrDC},
			done:           done,
		}
		cs.bindAtomicInputChannels()
		cs.setInputReady(true)
		cs.setPointerReady(true)
		cs.targetVideoFPSAtomic.Store(60)
		cs.videoRelayActive.Store(true)
		cs.measuredRTTMicros.Store(113_500)
		cs.remoteVideoWidth.Store(2560)
		cs.remoteVideoHeight.Store(1440)
		cs.showLocalCursor.Store(true)
		cs.remoteCursorHiddenAtomic.Store(true)
		cs.remoteCursorBound.Store(true)
		cs.relMouse.locked.Store(true)

		// Verify open Pointer DataChannel end-to-end delivery under high-RTT TURN.
		cs.queuePointerMove(0.15, 0.25)
		ev1 := waitLoopbackInputEvent(t, events)
		time.Sleep(5 * time.Millisecond)
		cs.queuePointerMove(0.65, 0.75)
		ev2 := waitLoopbackInputEvent(t, events)
		if ev2.X != 0.65 || ev2.Y != 0.75 || ev2.Seq <= ev1.Seq {
			t.Fatalf("second pointer move = %+v (prev seq=%d), want (0.65, 0.75) with monotonic seq", ev2, ev1.Seq)
		}

		// Diagnostics on open Pointer channel + bound atomic cursor snapshot.
		// Note: pion/sctp may still report the last 66 B packet in BufferedAmount()
		// until its SACK arrives on loopback, while still well below the 4 KiB
		// congestion threshold (cadence stays 4ms).
		openReport := cs.diagnosticsMarkdownReport()
		if !strings.Contains(openReport, "- **Pointer Channel**: open (") ||
			!strings.Contains(openReport, " B) (pointer, cadence 4ms)\n") {
			t.Fatalf("open Pointer diagnostics mismatch:\n%s", openReport)
		}
		if !strings.Contains(openReport, "- **Cursor Mode**: local=true, remoteHidden=true, relative=true\n") {
			t.Fatalf("bound Cursor Mode diagnostics mismatch:\n%s", openReport)
		}

		// Diagnostics on nil Pointer fallback via open Input + unbound mutex cursor snapshot.
		csFallback := &controllerSession{
			id:                 "sess-ptr-fallback",
			targetName:         "cky",
			targetPlatform:     "windows",
			channels:           session.Channels{Input: ptrDC},
			remoteCursorHidden: true,
		}
		csFallback.targetVideoFPSAtomic.Store(60)
		csFallback.videoRelayActive.Store(true)
		csFallback.measuredRTTMicros.Store(113_500)
		fbReport := csFallback.diagnosticsMarkdownReport()
		if !strings.Contains(fbReport, "- **Pointer Channel**: nil (input-fallback via open (") ||
			!strings.Contains(fbReport, " B), cadence 12ms)\n") {
			t.Fatalf("fallback Pointer diagnostics mismatch:\n%s", fbReport)
		}
		if !strings.Contains(fbReport, "- **Cursor Mode**: local=false, remoteHidden=true, relative=false\n") {
			t.Fatalf("unbound Cursor Mode diagnostics mismatch:\n%s", fbReport)
		}
	})
}

func waitLoopbackInputEvent(t *testing.T, events <-chan input.Event) input.Event {
	t.Helper()
	select {
	case ev := <-events:
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for loopback input event")
		return input.Event{}
	}
}
