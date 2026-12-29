package agentapp

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/videostream"
)

func TestPreferredHeadlessVDDModeRejectsSimulated1024x768Fallback(t *testing.T) {
	s := &liveSession{}
	s.videoSettings.Store(&protocol.VideoSettings{Width: 1024, Height: 768, FPS: 60})

	got := s.preferredHeadlessVDDMode()
	if got.Width != 1920 || got.Height != 1080 || got.Sync != 60 {
		t.Fatalf("preferredHeadlessVDDMode() with 1024x768 settings = %+v, want 1920x1080@60 (must not clone Windows simulated fallback)", got)
	}

	// Higher real desktop resolutions (e.g. 2560x1440@120) must still be preserved.
	s.videoSettings.Store(&protocol.VideoSettings{Width: 2560, Height: 1440, FPS: 120})
	gotQHD := s.preferredHeadlessVDDMode()
	if gotQHD.Width != 2560 || gotQHD.Height != 1440 || gotQHD.Sync != 120 {
		t.Fatalf("preferredHeadlessVDDMode() with 2560x1440@120 = %+v, want 2560x1440@120", gotQHD)
	}
}

func TestIsTransientNativePipelineErrorRecognizesDXGIDimensionChange(t *testing.T) {
	for _, msg := range []string{
		"DXGI output dimensions changed (1024x768 -> 2560x1440)",
		"DXGI frame texture has zero size",
	} {
		if !isTransientNativePipelineError(errors.New(msg)) {
			t.Fatalf("isTransientNativePipelineError(%q) = false, want true", msg)
		}
	}
}

type testTimedNativeSurface struct {
	w, h   int
	handle uintptr
}

func (s *testTimedNativeSurface) Size() (int, int)            { return s.w, s.h }
func (s *testTimedNativeSurface) Format() media.PixelFormat   { return media.PixelFormatNV12 }
func (s *testTimedNativeSurface) Timestamp() time.Duration    { return 0 }
func (s *testTimedNativeSurface) DirtyRects() []media.DirtyRect { return nil }
func (s *testTimedNativeSurface) NativeHandle() uintptr       { return s.handle }
func (s *testTimedNativeSurface) CPUPlanes() ([][]byte, []int, bool) {
	return nil, nil, false
}
func (s *testTimedNativeSurface) Release() {}

type timedMouseNilThenFrameSource struct {
	calls             atomic.Int32
	fourthCallHadWait atomic.Bool
	emittedFresh      atomic.Bool
}

func (s *timedMouseNilThenFrameSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	n := s.calls.Add(1)
	if n == 1 {
		return &testTimedNativeSurface{w: 1920, h: 1080, handle: 0x1001}, nil
	}
	// Simulate 2 mouse-move DXGI wakes (each taking ~2ms inside AcquireNextFrame
	// with LastMouseUpdateTime != 0, LastPresentTime == 0) inside the same frame
	// window. Call #4 must STILL receive timeoutMs > 0 to wait for the real DWM
	// desktop paint at ~6ms instead of sleeping blindly until repeatDeadline and
	// polling with timeoutMs == 0.
	if n == 2 || n == 3 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Millisecond):
			return nil, nil
		}
	}
	if n == 4 {
		if timeoutMs > 0 {
			s.fourthCallHadWait.Store(true)
			s.emittedFresh.Store(true)
			return &testTimedNativeSurface{w: 1920, h: 1080, handle: 0x1002}, nil
		}
		return nil, nil
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(time.Duration(max(timeoutMs, 1)) * time.Millisecond):
		return nil, nil
	}
}

func (s *timedMouseNilThenFrameSource) DeviceHandle() uintptr { return 0x1 }
func (s *timedMouseNilThenFrameSource) Backend() string       { return "dxgi" }
func (s *timedMouseNilThenFrameSource) Desktop() string       { return "" }
func (s *timedMouseNilThenFrameSource) Close() error          { return nil }

func TestSerializedCaptureLoopDoesNotSleepPastDWMPresentAfterTimedMouseNils(t *testing.T) {
	// Use 5 fps (200ms frame interval -> ~60ms slack between minReadyAt and
	// repeatDeadline) so two timed 2ms mouse-move waits stay safely inside the
	// same frame window even on loaded CI runners or Windows 15.6ms timers (L-108).
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	src := &timedMouseNilThenFrameSource{}
	enc := &strictTimestampProbeEncoder{}
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecHEVC, 5)
	if err != nil {
		t.Fatalf("NewPacketizer: %v", err)
	}
	pool := videostream.NewPacketPool(32)
	sendQ := make(chan pooledFrameBatch, 32)
	recycleCh := make(chan []*videostream.PooledPacket, 32)
	go func() {
		for batch := range sendQ {
			pool.ReleaseAll(batch.packets)
		}
	}()

	s := &liveSession{agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	s.curtainGuard.seenNonBlack.Store(true)
	var firstSeen atomic.Bool
	var lastFrameAt atomic.Int64
	firstTimer := time.NewTimer(5 * time.Second)
	defer firstTimer.Stop()

	if err := s.runNativeEncodeLoop(
		ctx, src, enc, protocol.VideoCodecHEVC, 5, 5,
		packetizer, pool, sendQ, recycleCh, &firstSeen, &lastFrameAt, firstTimer,
	); err != nil {
		t.Fatalf("runNativeEncodeLoop: %v", err)
	}
	close(sendQ)

	if !src.fourthCallHadWait.Load() || !src.emittedFresh.Load() {
		t.Fatalf("serialized loop slept blindly past DWM frame after 2 timed mouse-move nils (fourthCallHadWait=%v, emittedFresh=%v, calls=%d)",
			src.fourthCallHadWait.Load(), src.emittedFresh.Load(), src.calls.Load())
	}
	enc.mu.Lock()
	seen := append([]uint64(nil), enc.seenContent...)
	enc.mu.Unlock()
	if len(seen) < 2 || seen[0] != 1 || seen[1] != 2 {
		t.Fatalf("expected second emitted frame to be fresh contentID=2 without an intervening repeat frame, got seenContent=%v", seen)
	}
}

func newDisplayWakeControlPair(t *testing.T) (*webrtc.DataChannel, <-chan protocol.ControlMessage, func()) {
	t.Helper()
	pc1, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection pc1: %v", err)
	}
	pc2, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		_ = pc1.Close()
		t.Fatalf("NewPeerConnection pc2: %v", err)
	}
	dc1, err := pc1.CreateDataChannel(protocol.DataChannelControl, nil)
	if err != nil {
		_ = pc1.Close()
		_ = pc2.Close()
		t.Fatalf("CreateDataChannel: %v", err)
	}
	opened := make(chan struct{})
	var openOnce sync.Once
	dc1.OnOpen(func() { openOnce.Do(func() { close(opened) }) })

	msgs := make(chan protocol.ControlMessage, 16)
	pc2.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			if decoded, derr := session.DecodeControl(msg.Data); derr == nil {
				msgs <- decoded
			}
		})
	})

	offer, err := pc1.CreateOffer(nil)
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}
	if err := pc1.SetLocalDescription(offer); err != nil {
		t.Fatalf("SetLocalDescription offer: %v", err)
	}
	<-webrtc.GatheringCompletePromise(pc1)
	if err := pc2.SetRemoteDescription(*pc1.LocalDescription()); err != nil {
		t.Fatalf("SetRemoteDescription offer: %v", err)
	}
	answer, err := pc2.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("CreateAnswer: %v", err)
	}
	if err := pc2.SetLocalDescription(answer); err != nil {
		t.Fatalf("SetLocalDescription answer: %v", err)
	}
	<-webrtc.GatheringCompletePromise(pc2)
	if err := pc1.SetRemoteDescription(*pc2.LocalDescription()); err != nil {
		t.Fatalf("SetRemoteDescription answer: %v", err)
	}
	select {
	case <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("loopback control DataChannel did not open")
	}
	return dc1, msgs, func() {
		_ = dc1.Close()
		_ = pc1.Close()
		_ = pc2.Close()
	}
}

func TestSyncMonitorsTopologyReexpandsVideoSettingsClearsNativeFallbackAndPushesControlMonitors(t *testing.T) {
	origWakePlatform := shouldAutoWakeLowResMonitorPlatform
	origWakeFn := wakeDisplayForCaptureFn
	t.Cleanup(func() {
		shouldAutoWakeLowResMonitorPlatform = origWakePlatform
		wakeDisplayForCaptureFn = origWakeFn
	})
	var wakeCalls atomic.Int32
	shouldAutoWakeLowResMonitorPlatform = func() bool { return true }
	wakeDisplayForCaptureFn = func() bool {
		wakeCalls.Add(1)
		return true
	}

	ctrlDC, recvMsgs, cleanup := newDisplayWakeControlPair(t)
	defer cleanup()

	var monMu sync.Mutex
	activeMonitors := []capture.Monitor{
		{ID: 0, Name: "Display 1", Bounds: image.Rect(0, 0, 1024, 768), RefreshRate: 60, Primary: true},
	}

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		channels:     session.Channels{Control: ctrlDC},
		videoChanged: make(chan struct{}, 4),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecVP9},
		monitorsProviderFn: func() []capture.Monitor {
			monMu.Lock()
			defer monMu.Unlock()
			return append([]capture.Monitor(nil), activeMonitors...)
		},
	}
	s.setVideoCodec(protocol.VideoCodecHEVC)

	// 1. Initial connect while host is on Windows 1024x768 simulated display.
	s.sendMonitors()
	select {
	case msg := <-recvMsgs:
		if msg.Type != protocol.ControlMonitors || len(msg.Monitors) != 1 || msg.Monitors[0].Width != 1024 || msg.Monitors[0].Height != 768 {
			t.Fatalf("initial ControlMonitors = %+v, want single 1024x768 monitor", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial ControlMonitors")
	}
	// Simulated 1024x768 sole monitor should trigger an async WakeDisplay nudge.
	deadline := time.Now().Add(time.Second)
	for wakeCalls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if wakeCalls.Load() == 0 {
		t.Fatal("expected initial 1024x768 simulated display to trigger WakeDisplay")
	}

	// Controller requests Native 1024x768 HEVC with HideRemoteCursor=true; host also falls back to GDI.
	s.applyVideoSettings(&protocol.VideoSettings{
		Width:            1024,
		Height:           768,
		FPS:              60,
		Codec:            protocol.VideoCodecHEVC,
		MaxBitrateKbps:   100_000,
		HideRemoteCursor: true,
	})
	s.markNativeCaptureDisabled(false)

	// 2. Physical monitor wakes up to 2560x1440@144!
	monMu.Lock()
	activeMonitors = []capture.Monitor{
		{ID: 0, Name: "Display 1", Bounds: image.Rect(0, 0, 2560, 1440), RefreshRate: 144, Primary: true},
	}
	monMu.Unlock()

	if !s.syncMonitorsTopology(true) {
		t.Fatal("syncMonitorsTopology(true) = false after 1024x768 -> 2560x1440 wake, want true")
	}
	gotSettings := s.currentVideoSettings()
	if gotSettings.Width != 2560 || gotSettings.Height != 1440 {
		t.Fatalf("videoSettings after wake = %dx%d, want 2560x1440", gotSettings.Width, gotSettings.Height)
	}
	if gotSettings.FPS != 60 || gotSettings.Codec != protocol.VideoCodecHEVC || !gotSettings.HideRemoteCursor || gotSettings.MaxBitrateKbps != 100_000 {
		t.Fatalf("videoSettings lost user preferences after wake: %+v", gotSettings)
	}
	if s.disableNativeCapture.Load() {
		t.Fatal("expected display topology change to clear disableNativeCapture so DXGI zero-copy resumes")
	}

	select {
	case msg := <-recvMsgs:
		if msg.Type != protocol.ControlMonitors || len(msg.Monitors) != 1 || msg.Monitors[0].Width != 2560 || msg.Monitors[0].Height != 1440 || msg.Monitors[0].RefreshRate != 144 {
			t.Fatalf("resynced ControlMonitors = %+v, want 2560x1440@144", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for resynced ControlMonitors after monitor wake")
	}

	// 3. Explicit user downscale (1280x720 on 2560x1440) must NOT be clobbered on a refresh-only update.
	s.applyVideoSettings(&protocol.VideoSettings{Width: 1280, Height: 720, FPS: 60, Codec: protocol.VideoCodecHEVC})
	monMu.Lock()
	activeMonitors[0].RefreshRate = 120
	monMu.Unlock()
	if !s.syncMonitorsTopology(true) {
		t.Fatal("expected refresh-rate change to sync ControlMonitors")
	}
	afterRefresh := s.currentVideoSettings()
	if afterRefresh.Width != 1280 || afterRefresh.Height != 720 {
		t.Fatalf("explicit 720p downscale was clobbered on refresh change: got %dx%d", afterRefresh.Width, afterRefresh.Height)
	}
}

func TestAutoRecoverNativeCaptureFromGDIFallbackCooldownAndPermanentGuard(t *testing.T) {
	origCooldowns := nativeCaptureAutoRecoveryCooldowns
	origLocked := sessionLockedCheckFn
	origScreenLocked := screenLockedCheckFn
	t.Cleanup(func() {
		nativeCaptureAutoRecoveryCooldowns = origCooldowns
		sessionLockedCheckFn = origLocked
		screenLockedCheckFn = origScreenLocked
	})
	nativeCaptureAutoRecoveryCooldowns = []time.Duration{10 * time.Second, 30 * time.Second}
	sessionLockedCheckFn = func() bool { return false }
	screenLockedCheckFn = func() bool { return false }

	s := &liveSession{agent: &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	s.markNativeCaptureDisabled(false)
	t0 := time.Unix(0, s.nativeCaptureFallbackAt.Load())

	// Before first cooldown -> must not recover early.
	if s.tryAutoRecoverNativeCapture(t0.Add(5 * time.Second)) {
		t.Fatal("recovered before 10s cooldown elapsed")
	}
	if !s.disableNativeCapture.Load() {
		t.Fatal("disableNativeCapture unexpectedly cleared before cooldown")
	}

	// Locked session defers recovery even after cooldown.
	sessionLockedCheckFn = func() bool { return true }
	if s.tryAutoRecoverNativeCapture(t0.Add(11 * time.Second)) {
		t.Fatal("must not auto-recover DXGI while session is locked")
	}
	sessionLockedCheckFn = func() bool { return false }

	// After 1st cooldown -> clears disableNativeCapture (attempt 1/2).
	if !s.tryAutoRecoverNativeCapture(t0.Add(11 * time.Second)) {
		t.Fatal("expected 1st auto-recovery after 10s cooldown")
	}
	if s.disableNativeCapture.Load() {
		t.Fatal("expected disableNativeCapture=false after auto-recovery")
	}

	// Second failure uses 30s cooldown (attempt 2/2).
	s.markNativeCaptureDisabled(false)
	t1 := time.Unix(0, s.nativeCaptureFallbackAt.Load())
	if s.tryAutoRecoverNativeCapture(t1.Add(15 * time.Second)) {
		t.Fatal("2nd retry fired before 30s cooldown")
	}
	if !s.tryAutoRecoverNativeCapture(t1.Add(31 * time.Second)) {
		t.Fatal("expected 2nd auto-recovery after 30s cooldown")
	}

	// Third failure exhausts bounded retry cap (no endless flapping).
	s.markNativeCaptureDisabled(false)
	t2 := time.Unix(0, s.nativeCaptureFallbackAt.Load())
	if s.tryAutoRecoverNativeCapture(t2.Add(5 * time.Minute)) {
		t.Fatal("must stop auto-retrying after exhausting bounded retry cap")
	}

	// Permanent incompatibility (e.g. 10-bit HDR pixel format) never auto-retries on timer.
	s2 := &liveSession{}
	s2.markNativeCaptureDisabled(isPermanentNativeCaptureError(errors.New("unsupported DXGI desktop pixel format 10")))
	if s2.tryAutoRecoverNativeCapture(time.Now().Add(time.Hour)) {
		t.Fatal("permanent pixel-format fallback must not auto-retry on timer")
	}
}

func TestLiveNativeWatchdogDetectsMonitorWakeWhileOnGDIFallback(t *testing.T) {
	origProbe := probeNativeVideoEncoderFn
	origOpenFallback := openNativeVideoCaptureFallbackFn
	origSupportsGDI := supportsNativeGDICaptureFallbackFn
	origNewEnc := newNativeVideoEncoderFn
	origWatchdog := nativeMidStreamWatchdogInterval
	origFastInterval := monitorWatchFastInterval
	origLocked := sessionLockedCheckFn
	origScreenLocked := screenLockedCheckFn
	t.Cleanup(func() {
		probeNativeVideoEncoderFn = origProbe
		openNativeVideoCaptureFallbackFn = origOpenFallback
		supportsNativeGDICaptureFallbackFn = origSupportsGDI
		newNativeVideoEncoderFn = origNewEnc
		nativeMidStreamWatchdogInterval = origWatchdog
		monitorWatchFastInterval = origFastInterval
		sessionLockedCheckFn = origLocked
		screenLockedCheckFn = origScreenLocked
	})

	probeNativeVideoEncoderFn = func(media.Codec, bool) (string, bool) { return "nvenc-d3d11", true }
	supportsNativeGDICaptureFallbackFn = func() bool { return true }
	openNativeVideoCaptureFallbackFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		return &readyGDICaptureStub{}, nil
	}
	newNativeVideoEncoderFn = func(media.EncoderConfig) (media.VideoEncoder, error) {
		return &testHEVCPassEncoder{}, nil
	}
	nativeMidStreamWatchdogInterval = 15 * time.Millisecond
	monitorWatchFastInterval = 20 * time.Millisecond
	sessionLockedCheckFn = func() bool { return false }
	screenLockedCheckFn = func() bool { return false }

	var monMu sync.Mutex
	monitors := []capture.Monitor{
		{ID: 0, Name: "Display 1", Bounds: image.Rect(0, 0, 1024, 768), RefreshRate: 60, Primary: true},
	}

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 4),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecHEVC},
		monitorsProviderFn: func() []capture.Monitor {
			monMu.Lock()
			defer monMu.Unlock()
			return append([]capture.Monitor(nil), monitors...)
		},
	}
	s.setVideoCodec(protocol.VideoCodecHEVC)
	s.recordPublishedMonitors(monitorInfosFromCapture(monitors), 0)
	s.applyVideoSettings(&protocol.VideoSettings{Width: 1024, Height: 768, FPS: 60, Codec: protocol.VideoCodecHEVC})
	s.drainVideoChanged()
	s.markNativeCaptureDisabled(false)

	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType:  webrtc.MimeTypeH265,
		ClockRate: 90000,
	}, "video-hevc", "deskpeer")
	if err != nil {
		t.Fatalf("NewTrackLocalStaticRTP: %v", err)
	}
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecHEVC, 60)
	if err != nil {
		t.Fatalf("NewPacketizer: %v", err)
	}

	initialMonitor := monitors[0]
	// Simulate physical monitor waking up 40ms into the GDI fallback run.
	go func() {
		time.Sleep(40 * time.Millisecond)
		monMu.Lock()
		monitors = []capture.Monitor{
			{ID: 0, Name: "Display 1", Bounds: image.Rect(0, 0, 2560, 1440), RefreshRate: 144, Primary: true},
		}
		monMu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	runErr := s.runNativeMediaVideoRun(
		ctx, protocol.VideoCodecHEVC, initialMonitor, 1024, 768, 60, 10_000_000,
		false, true, false, 0, videoEncoderFingerprint{width: 1024, height: 768, fps: 60, allowNative: false},
		track, packetizer,
	)
	if !errors.Is(runErr, errVideoReconfigure) {
		t.Fatalf("runNativeMediaVideoRun err = %v, want errVideoReconfigure when display wakes from 1024x768 -> 2560x1440", runErr)
	}
	if s.disableNativeCapture.Load() {
		t.Fatal("expected watchdog topology wake to clear disableNativeCapture")
	}
	got := s.currentVideoSettings()
	if got.Width != 2560 || got.Height != 1440 {
		t.Fatalf("videoSettings after live GDI watchdog wake = %dx%d, want 2560x1440", got.Width, got.Height)
	}
}

func TestInlineGDIFallbackSyncsFingerprintAndAutoRecoversWithoutKillingWatchdog(t *testing.T) {
	origProbe := probeNativeVideoEncoderFn
	origOpen := openNativeVideoCaptureSourceFn
	origOpenFallback := openNativeVideoCaptureFallbackFn
	origSupportsGDI := supportsNativeGDICaptureFallbackFn
	origNewEnc := newNativeVideoEncoderFn
	origWatchdog := nativeMidStreamWatchdogInterval
	origFastInterval := monitorWatchFastInterval
	origCooldowns := nativeCaptureAutoRecoveryCooldowns
	origLocked := sessionLockedCheckFn
	origScreenLocked := screenLockedCheckFn
	t.Cleanup(func() {
		probeNativeVideoEncoderFn = origProbe
		openNativeVideoCaptureSourceFn = origOpen
		openNativeVideoCaptureFallbackFn = origOpenFallback
		supportsNativeGDICaptureFallbackFn = origSupportsGDI
		newNativeVideoEncoderFn = origNewEnc
		nativeMidStreamWatchdogInterval = origWatchdog
		monitorWatchFastInterval = origFastInterval
		nativeCaptureAutoRecoveryCooldowns = origCooldowns
		sessionLockedCheckFn = origLocked
		screenLockedCheckFn = origScreenLocked
	})

	probeNativeVideoEncoderFn = func(media.Codec, bool) (string, bool) { return "nvenc-d3d11", true }
	supportsNativeGDICaptureFallbackFn = func() bool { return true }
	openNativeVideoCaptureSourceFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		return nil, errors.Join(media.ErrNativeUnavailable, errors.New("temporary DXGI open failure"))
	}
	openNativeVideoCaptureFallbackFn = func(context.Context, capture.Monitor, int, int, int, bool, bool) (nativeVideoCaptureSource, error) {
		return &readyGDICaptureStub{}, nil
	}
	newNativeVideoEncoderFn = func(media.EncoderConfig) (media.VideoEncoder, error) {
		return &testHEVCPassEncoder{}, nil
	}
	nativeMidStreamWatchdogInterval = 15 * time.Millisecond
	monitorWatchFastInterval = 15 * time.Millisecond
	nativeCaptureAutoRecoveryCooldowns = []time.Duration{40 * time.Millisecond}
	sessionLockedCheckFn = func() bool { return false }
	screenLockedCheckFn = func() bool { return false }

	var monMu sync.Mutex
	monitors := []capture.Monitor{
		{ID: 0, Name: "Display 1", Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60, Primary: true},
	}

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 4),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecHEVC},
		monitorsProviderFn: func() []capture.Monitor {
			monMu.Lock()
			defer monMu.Unlock()
			return append([]capture.Monitor(nil), monitors...)
		},
	}
	s.setVideoCodec(protocol.VideoCodecHEVC)
	s.recordPublishedMonitors(monitorInfosFromCapture(monitors), 0)
	s.applyVideoSettings(&protocol.VideoSettings{Width: 1920, Height: 1080, FPS: 60, Codec: protocol.VideoCodecHEVC})
	s.drainVideoChanged()

	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType:  webrtc.MimeTypeH265,
		ClockRate: 90000,
	}, "video-hevc", "deskpeer")
	if err != nil {
		t.Fatalf("NewTrackLocalStaticRTP: %v", err)
	}
	packetizer, err := videostream.NewPacketizer(protocol.VideoCodecHEVC, 60)
	if err != nil {
		t.Fatalf("NewPacketizer: %v", err)
	}

	initialMonitor := monitors[0]
	// Trigger a non-geometry topology change (refresh rate 60 -> 120 Hz on the
	// same 1920x1080 monitor at constant 60 fps) at 20ms while on inline GDI
	// fallback: monitorGeometryChanged is false so fallback state is NOT cleared
	// early, watchdog must stay alive instead of exiting, and DXGI auto-recovery
	// must fire after the 40ms cooldown with activeFP.allowNative == false -> true!
	go func() {
		time.Sleep(20 * time.Millisecond)
		monMu.Lock()
		monitors = []capture.Monitor{
			{ID: 0, Name: "Display 1", Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 120, Primary: true},
		}
		monMu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// Pass allowNative=true (as rtpVideoLoop does before inline DXGI->GDI fallback).
	runErr := s.runNativeMediaVideoRun(
		ctx, protocol.VideoCodecHEVC, initialMonitor, 1920, 1080, 60, 10_000_000,
		false, true, false, 0, videoEncoderFingerprint{
			codec: protocol.VideoCodecHEVC, width: 1920, height: 1080, fps: 60,
			monitorID: 0, monitorBounds: initialMonitor.Bounds, allowNative: true,
		},
		track, packetizer,
	)
	if !errors.Is(runErr, errVideoReconfigure) {
		t.Fatalf("inline GDI fallback did not trigger structural errVideoReconfigure on recovery: %v", runErr)
	}
	if s.disableNativeCapture.Load() {
		t.Fatal("expected disableNativeCapture=false after recovery")
	}
	if gotRetries := s.nativeCaptureRetryCount.Load(); gotRetries != 1 {
		t.Fatalf("nativeCaptureRetryCount = %d, want 1 (proving cooldown auto-recovery actually fired after non-geometry refresh change)", gotRetries)
	}
}

func TestZeroMonitorConnectBaselineAndControlSelectMonitorResetsFallback(t *testing.T) {
	ctrlDC, recvMsgs, cleanup := newDisplayWakeControlPair(t)
	defer cleanup()

	var monMu sync.Mutex
	var monitors []capture.Monitor // 0 monitors at initial connect (lid closed)

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		channels:     session.Channels{Control: ctrlDC},
		videoChanged: make(chan struct{}, 4),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecHEVC},
		monitorsProviderFn: func() []capture.Monitor {
			monMu.Lock()
			defer monMu.Unlock()
			return append([]capture.Monitor(nil), monitors...)
		},
	}
	s.setVideoCodec(protocol.VideoCodecHEVC)

	// 1. Connect with 0 monitors -> sendMonitors must still establish watch baseline.
	s.sendMonitors()
	if !s.hasSentMonitors.Load() {
		t.Fatal("sendMonitors() with 0 monitors did not establish hasSentMonitors baseline")
	}
	select {
	case msg := <-recvMsgs:
		if msg.Type != protocol.ControlMonitors || len(msg.Monitors) != 0 {
			t.Fatalf("initial empty ControlMonitors = %+v, want 0 monitors", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial empty ControlMonitors")
	}

	// Physical displays wake up -> syncMonitorsTopology must detect 0 -> 2 monitors.
	monMu.Lock()
	monitors = []capture.Monitor{
		{ID: 0, Name: "Display 1", Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60, Primary: true},
		{ID: 1, Name: "Display 2", Bounds: image.Rect(1920, 0, 4480, 1440), RefreshRate: 144, Primary: false},
	}
	monMu.Unlock()
	if !s.syncMonitorsTopology(true) {
		t.Fatal("syncMonitorsTopology did not detect 0 -> 2 monitors wake")
	}
	select {
	case msg := <-recvMsgs:
		if msg.Type != protocol.ControlMonitors || len(msg.Monitors) != 2 {
			t.Fatalf("woken ControlMonitors = %+v, want 2 monitors", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for woken ControlMonitors")
	}

	// 2. Switching to Monitor 1 via ControlSelectMonitor must reset Monitor 0's DXGI fallback latch.
	s.markNativeCaptureDisabled(true)
	selectPayload, err := json.Marshal(protocol.ControlMessage{
		Type:      protocol.ControlSelectMonitor,
		MonitorID: 1,
	})
	if err != nil {
		t.Fatalf("marshal ControlSelectMonitor: %v", err)
	}
	s.handleControl(selectPayload)
	if s.disableNativeCapture.Load() || s.nativeCapturePermanent.Load() {
		t.Fatalf("ControlSelectMonitor kept stale fallback latch from previous monitor (disable=%v, perm=%v)",
			s.disableNativeCapture.Load(), s.nativeCapturePermanent.Load())
	}
}
