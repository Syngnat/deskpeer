package main

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

// TestPLIStormSkipArmsKeyframeRescue guards the 2026-12-12 0 fps field report:
// inside rtcpSoftwareKeyframeRestartCooldown the storm branch skips the restart
// (good, restart storms are not the remedy) but the controller is still waiting
// for a keyframe and decodes nothing. The skip branch must arm a short rescue
// restart so a keyframe lands within seconds instead of up to 20s of 0 fps.
func TestPLIStormSkipArmsKeyframeRescue(t *testing.T) {
	prevRescue := rtcpSoftwareKeyframeRescueDelay
	rtcpSoftwareKeyframeRescueDelay = 40 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareKeyframeRescueDelay = prevRescue })

	prevBitrate := rtcpSoftwareBitrateRestartCooldown
	rtcpSoftwareBitrateRestartCooldown = 40 * time.Millisecond
	t.Cleanup(func() { rtcpSoftwareBitrateRestartCooldown = prevBitrate })

	videoCodecSupportMu.Lock()
	prevLoaded := videoCodecSupportLoaded
	prevData := videoCodecSupportData
	prevNeg := videoCodecSupportNegUntil
	videoCodecSupportLoaded = true
	videoCodecSupportNegUntil = time.Time{}
	videoCodecSupportData = videoCodecSupport{
		codecs:   []protocol.VideoCodec{protocol.VideoCodecVP9},
		encoders: map[protocol.VideoCodec]string{protocol.VideoCodecVP9: "libvpx-vp9"},
		encoderCandidates: map[protocol.VideoCodec][]string{
			protocol.VideoCodecVP9: {"libvpx-vp9"},
		},
	}
	videoCodecSupportMu.Unlock()
	t.Cleanup(func() {
		videoCodecSupportMu.Lock()
		videoCodecSupportLoaded = prevLoaded
		videoCodecSupportData = prevData
		videoCodecSupportNegUntil = prevNeg
		videoCodecSupportMu.Unlock()
	})

	s := &liveSession{
		agent:        &agent{log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		videoChanged: make(chan struct{}, 8),
	}
	s.setVideoCodec(protocol.VideoCodecVP9)
	s.videoBitrateScale.Store(100)
	s.videoFrameSent.Store(true)
	s.videoFrameAt.Store(time.Now().Add(-10 * time.Second).UnixNano())
	s.videoSettings.Store(&protocol.VideoSettings{
		Width:             1920,
		Height:            1080,
		FPS:               60,
		Codec:             protocol.VideoCodecVP9,
		ChromaSubsampling: protocol.ChromaSubsampling444,
		MaxBitrateKbps:    100_000,
	})
	s.adjustVideoBitrate(0)
	t.Cleanup(s.stopKeyframeRescueTimer)

	storm := func(age time.Duration) {
		s.pliMu.Lock()
		s.lastPLIRecovery = time.Now().Add(-(rtcpPLIStormRecoveryBackoff + time.Second))
		if age > 0 {
			s.lastSoftwareKeyframeAt = time.Now().Add(-age)
		}
		s.pliMu.Unlock()
		for i := 0; i < rtcpPLIStormThreshold; i++ {
			s.lastKeyframeRequest.Store(time.Now().Add(-2 * time.Second).UnixNano())
			s.requestKeyframe()
		}
	}

	// Storm #1 records a fresh software keyframe restart.
	storm(0)
	select {
	case <-s.videoChanged:
	case <-time.After(time.Second):
		t.Fatal("first software PLI storm did not request the encoder restart")
	}
	// Drain any trailing apply armed by storm #1 so the next signal is the rescue.
	for {
		select {
		case <-s.videoChanged:
			continue
		default:
		}
		break
	}

	// Storm #2 lands inside the 20s keyframe cooldown: no immediate restart...
	storm(rtcpSoftwareKeyframeRestartCooldown - time.Second)
	select {
	case <-s.videoChanged:
		t.Fatal("storm inside the cooldown restarted the encoder immediately")
	case <-time.After(10 * time.Millisecond):
	}

	// ...but the rescue must restart the encoder shortly after, producing the
	// keyframe the controller is starving for.
	select {
	case <-s.videoChanged:
	case <-time.After(2 * time.Second):
		t.Fatal("keyframe rescue never restarted the software encoder: controller stays at 0 fps until the 20s cooldown ends")
	}
}
