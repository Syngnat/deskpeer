package agentapp

import (
	"image"
	"sync/atomic"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

// TestNativeAdaptiveBitrateDoesNotDeadlockOnBitrateMutex is the regression guard
// for a self-deadlock that froze whole sessions to a permanent 0 fps.
//
// adjustVideoBitrate() lowered videoBitrateScale while holding s.bitrateMu and
// then called requestVideoReconfigure(). With a native encoder active that call
// reaches tryApplyNativeDynamicBitrate -> syncNativeIntraRefresh ->
// desiredNativeIntraRefreshFrames, which locks s.bitrateMu again. sync.Mutex is
// not reentrant, so the RTCP reader that owned the lock parked forever, the RTP
// pacer stalled behind it and the picture went to 0 fps with the encoder still
// healthy in the logs.
//
// The guard runs the real code path on a goroutine and fails on timeout, so a
// regression shows up as a fast, deterministic test failure instead of a hang.
func TestNativeAdaptiveBitrateDoesNotDeadlockOnBitrateMutex(t *testing.T) {
	s := newMonitorTestSession([]capture.Monitor{
		{ID: 0, Bounds: image.Rect(0, 0, 1920, 1080), RefreshRate: 60, Primary: true},
	})
	s.monitorID.Store(0)
	s.videoBitrateScale.Store(100)
	s.setVideoCodec(protocol.VideoCodecHEVC)
	s.applyVideoSettings(&protocol.VideoSettings{Width: 1920, Height: 1080, FPS: 60, Codec: protocol.VideoCodecHEVC})
	s.drainVideoChanged()
	s.drainVideoChanged()
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())

	fp, ok := s.currentVideoEncoderFingerprint()
	if !ok {
		t.Fatal("expected a valid encoder fingerprint")
	}
	enc := &mockDynamicVideoEncoder{}
	var pacerBps atomic.Int64
	s.nativeCtrl.setActive(enc, fp, 120, func(bps int64) { pacerBps.Store(bps) })

	done := make(chan struct{})
	go func() {
		defer close(done)
		// Two severe reports exceed the 2-report threshold and force a scale
		// step-down, which is the branch that used to call back into
		// bitrateMu while still holding it.
		s.adjustVideoBitrate(200)
		s.adjustVideoBitrate(200)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("adjustVideoBitrate deadlocked while re-entering s.bitrateMu (permanent 0 fps freeze)")
	}

	if got := int(s.videoBitrateScale.Load()); got >= 100 {
		t.Fatalf("severe loss did not step the bitrate down: scale=%d", got)
	}
	if pacerBps.Load() <= 0 {
		t.Fatal("native encoder pacer was not told about the lower bitrate")
	}
}
