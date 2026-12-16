package agentapp

import (
	"image"
	"io"
	"log/slog"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestVideoFallbackGoesAV1ToVP9ToVP8ThenStops(t *testing.T) {
	session := &liveSession{
		videoChanged: make(chan struct{}, 1),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8},
	}
	session.videoRTP.Store(true)
	session.setVideoCodec(protocol.VideoCodecAV1)
	if !session.fallbackVideo("av1 encoder failed", protocol.VideoCodecAuto) {
		t.Fatal("AV1 did not fall back to VP9")
	}
	if session.currentVideoCodec() != protocol.VideoCodecVP9 || !session.videoRTP.Load() {
		t.Fatalf("AV1 fallback = %q, want vp9", session.currentVideoCodec())
	}
	if protocol.VideoCodecSupported(protocol.VideoCodecAV1, session.videoCodecs) {
		t.Fatalf("failed AV1 should be removed from active session videoCodecs: %v", session.videoCodecs)
	}
	if !session.fallbackVideo("vp9 encoder failed", protocol.VideoCodecAuto) {
		t.Fatal("VP9 did not fall back to VP8")
	}
	if session.currentVideoCodec() != protocol.VideoCodecVP8 || !session.videoRTP.Load() {
		t.Fatalf("VP9 fallback = %q, want vp8", session.currentVideoCodec())
	}
	if session.fallbackVideo("vp8 encoder failed", protocol.VideoCodecAuto) {
		t.Fatal("VP8 unexpectedly fell back")
	}
	if session.currentVideoCodec() != protocol.VideoCodecVP8 {
		t.Fatalf("VP8 failure changed active codec to %q", session.currentVideoCodec())
	}
}

func TestVideoFallbackGoesVP9ToVP8ThenStops(t *testing.T) {
	session := &liveSession{
		videoChanged: make(chan struct{}, 1),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecVP9, protocol.VideoCodecVP8},
	}
	session.videoRTP.Store(true)
	session.setVideoCodec(protocol.VideoCodecVP9)
	if !session.fallbackVideo("encoder failed", protocol.VideoCodecAuto) {
		t.Fatal("VP9 did not fall back to VP8")
	}
	if session.currentVideoCodec() != protocol.VideoCodecVP8 || !session.videoRTP.Load() {
		t.Fatal("VP8 fallback did not remain on RTP")
	}
	if session.fallbackVideo("encoder failed", protocol.VideoCodecAuto) {
		t.Fatal("VP8 unexpectedly fell back")
	}
	if session.currentVideoCodec() != protocol.VideoCodecVP8 {
		t.Fatal("VP8 failure changed the active codec")
	}
}

func TestFallbackVideoFromConcurrentSwitchReturnsTrue(t *testing.T) {
	session := &liveSession{
		videoChanged: make(chan struct{}, 1),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecVP9, protocol.VideoCodecVP8},
	}
	session.videoRTP.Store(true)
	session.setVideoCodec(protocol.VideoCodecVP8)
	// Stale VP9 failure after control already switched to VP8 must reconfigure, not terminate video.
	if !session.fallbackVideoFrom(protocol.VideoCodecVP9, "vp9 stopped", protocol.VideoCodecAuto) {
		t.Fatal("stale VP9 failure terminated active VP8 video")
	}
}

func TestStaleRequestedFallbackDoesNotTerminateActiveVP8(t *testing.T) {
	session := &liveSession{
		videoChanged: make(chan struct{}, 1),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecVP8},
	}
	session.videoRTP.Store(true)
	session.setVideoCodec(protocol.VideoCodecVP8)
	// Stale controller fallback asking to fall back to VP9 (already removed after AV1->VP9->VP8).
	if !session.fallbackVideo("controller stale vp9 fallback", protocol.VideoCodecVP9) {
		t.Fatal("stale ControlVideoFallback(vp9) terminated active VP8 video")
	}
	if session.currentVideoCodec() != protocol.VideoCodecVP8 {
		t.Fatalf("codec = %q, want vp8", session.currentVideoCodec())
	}
}
func TestFileTransferActiveTracksBothDirections(t *testing.T) {
	session := &liveSession{}
	session.setIncomingFileActive(true)
	if !session.fileTransferActive() {
		t.Fatal("incoming transfer was not active")
	}
	session.setOutgoingFileActive(true)
	session.setIncomingFileActive(false)
	if !session.fileTransferActive() {
		t.Fatal("outgoing transfer ended early")
	}
	session.setOutgoingFileActive(false)
	if session.fileTransferActive() {
		t.Fatal("transfer state remained active")
	}
}

func TestVideoFallbackPreservesDisabledNativeCaptureAndResetsPLIState(t *testing.T) {
	session := &liveSession{
		videoChanged: make(chan struct{}, 2),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8},
	}
	session.videoRTP.Store(true)
	session.setVideoCodec(protocol.VideoCodecAV1)
	session.disableNativeCapture.Store(true)
	session.videoFrameSent.Store(true)
	session.videoFrameAt.Store(time.Now().Add(-5 * time.Second).UnixNano())
	session.pliMu.Lock()
	session.pliBurstCount = rtcpPLIStormThreshold - 1
	session.pliWindowStart = time.Now()
	session.pliMu.Unlock()

	if !session.fallbackVideo("av1 encoder timed out", protocol.VideoCodecAuto) {
		t.Fatal("expected AV1 fallback to VP9")
	}
	// Drain reconfigure triggered by fallback.
	select {
	case <-session.videoChanged:
	default:
		t.Fatal("expected fallback to signal videoChanged")
	}
	if !session.disableNativeCapture.Load() {
		t.Fatal("expected fallbackVideo to preserve disableNativeCapture=true so broken native capture does not cascade VP9 -> VP8")
	}
	if session.videoFrameSent.Load() || session.videoFrameAt.Load() != 0 {
		t.Fatalf("fallback did not reset first-frame tracking: sent=%v at=%d", session.videoFrameSent.Load(), session.videoFrameAt.Load())
	}
	session.pliMu.Lock()
	burstCount := session.pliBurstCount
	windowStart := session.pliWindowStart
	session.pliMu.Unlock()
	if burstCount != 0 || !windowStart.IsZero() {
		t.Fatalf("fallback did not reset PLI storm counters: burst=%d window=%v", burstCount, windowStart)
	}

	// Pre-first-frame PLI requests after fallback must be suppressed.
	for i := 0; i < rtcpPLIStormThreshold; i++ {
		session.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		session.requestKeyframe()
	}
	select {
	case <-session.videoChanged:
		t.Fatal("pre-first-frame PLI storm restarted encoder after fallback")
	default:
	}
}

func TestApplyVideoSettingsCodecSwitchResetsStateAndSuppressesPreFirstFramePLIStorm(t *testing.T) {
	session := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 2),
		videoCodecs:  []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8},
		monitors:     []capture.Monitor{{ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60}},
		monitorsAt:   time.Now(),
	}
	session.monitorID.Store(0)
	session.setVideoCodec(protocol.VideoCodecVP8)
	session.disableNativeCapture.Store(true)
	session.videoFrameSent.Store(true)
	session.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	session.pliMu.Lock()
	session.pliBurstCount = rtcpPLIStormThreshold - 1
	session.pliWindowStart = time.Now()
	session.pliMu.Unlock()

	// Re-applying the active codec preserves disableNativeCapture and active stream tracking
	// so mid-session fps/resolution tweaks do not thrash back to a failed capture backend.
	session.applyVideoSettings(&protocol.VideoSettings{Codec: protocol.VideoCodecVP8, FPS: 30})
	if !session.disableNativeCapture.Load() {
		t.Fatal("re-applying same codec should keep disableNativeCapture=true")
	}
	if !session.videoFrameSent.Load() || session.videoFrameAt.Load() == 0 {
		t.Fatal("re-applying same codec should preserve active stream first-frame state")
	}
	select {
	case <-session.videoChanged:
	default:
	}

	// Switching to a different codec re-enables native capture AND resets first-frame + PLI storm state.
	session.applyVideoSettings(&protocol.VideoSettings{Codec: protocol.VideoCodecAV1, FPS: 60})
	if session.currentVideoCodec() != protocol.VideoCodecAV1 {
		t.Fatalf("codec = %q, want av1", session.currentVideoCodec())
	}
	if session.disableNativeCapture.Load() {
		t.Fatal("expected codec switch to reset disableNativeCapture to false")
	}
	if session.videoFrameSent.Load() || session.videoFrameAt.Load() != 0 {
		t.Fatalf("codec switch left stale frame state: sent=%v at=%d", session.videoFrameSent.Load(), session.videoFrameAt.Load())
	}
	session.pliMu.Lock()
	burstCount := session.pliBurstCount
	windowStart := session.pliWindowStart
	session.pliMu.Unlock()
	if burstCount != 0 || !windowStart.IsZero() {
		t.Fatalf("codec switch left stale PLI counters: burst=%d window=%v", burstCount, windowStart)
	}
	// Drain reconfigure triggered by codec switch.
	select {
	case <-session.videoChanged:
	default:
		t.Fatal("expected codec switch to signal videoChanged")
	}

	// Sustained PLI bursts arriving before the new codec emits its first frame must NOT restart the encoder.
	for i := 0; i < rtcpPLIStormThreshold+1; i++ {
		session.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
		session.requestKeyframe()
	}
	select {
	case <-session.videoChanged:
		t.Fatal("pre-first-frame PLI storm restarted encoder after explicit codec switch")
	default:
	}
}
