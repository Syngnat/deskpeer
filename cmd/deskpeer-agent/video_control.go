package main

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

var (
	errVideoFallbackRequested  = errors.New("video fallback requested")
	errVideoReconfigure        = errors.New("video reconfigure requested")
	errVideoCaptureTransient   = errors.New("transient video capture interruption")
)

func (s *liveSession) requestVideoReconfigure() {
	if s.videoChanged == nil {
		return
	}
	select {
	case s.videoChanged <- struct{}{}:
	default:
	}
}

// Reconfigure requests are coalesced: every FFmpeg restart costs a capture
// restart plus a fresh keyframe burst, so a burst of settings messages (the
// controller's bitrate slider sends one per step; field logs showed five
// restarts in four seconds) must collapse into a single restart.
var (
	videoReconfigureQuiet    = 200 * time.Millisecond
	videoReconfigureMaxDelay = 700 * time.Millisecond
)

// settleVideoReconfigure waits until no further reconfigure request arrived
// for videoReconfigureQuiet (bounded by videoReconfigureMaxDelay) while the
// current encoder keeps streaming. It returns early if the session ends or
// the running encoder exits on its own (done receives).
func (s *liveSession) settleVideoReconfigure(ctx context.Context, done <-chan error) {
	quiet := time.NewTimer(videoReconfigureQuiet)
	defer quiet.Stop()
	limit := time.NewTimer(videoReconfigureMaxDelay)
	defer limit.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-limit.C:
			return
		case <-quiet.C:
			return
		case <-s.videoChanged:
			if !quiet.Stop() {
				select {
				case <-quiet.C:
				default:
				}
			}
			quiet.Reset(videoReconfigureQuiet)
		}
	}
}

// currentRefreshRate returns the refresh rate of the selected monitor from the
// cached monitor list (never enumerating displays), or 0 when unknown.
func (s *liveSession) currentRefreshRate() int {
	if s == nil {
		return 0
	}
	id := int(s.monitorID.Load())
	s.monitorsMu.RLock()
	defer s.monitorsMu.RUnlock()
	if id >= 0 {
		for _, monitor := range s.monitors {
			if monitor.ID == id {
				return monitor.RefreshRate
			}
		}
	}
	if def, ok := capture.DefaultMonitor(s.monitors); ok {
		return def.RefreshRate
	}
	return 0
}

func (s *liveSession) currentVideoCodec() protocol.VideoCodec {
	if value := s.videoCodec.Load(); value != nil {
		if codec, ok := value.(protocol.VideoCodec); ok {
			return codec
		}
	}
	return protocol.VideoCodecAuto
}

func (s *liveSession) snapshotVideoCodecs() []protocol.VideoCodec {
	if s == nil {
		return nil
	}
	s.videoCodecMu.Lock()
	out := append([]protocol.VideoCodec(nil), s.videoCodecs...)
	s.videoCodecMu.Unlock()
	return out
}

func (s *liveSession) setVideoCodec(codec protocol.VideoCodec) {
	s.videoCodec.Store(codec)
}

func (s *liveSession) resetVideoCodecStreamState() {
	s.videoFrameSent.Store(false)
	s.videoFrameAt.Store(0)
	s.videoMidStreamStalls.Store(0)
	s.pliMu.Lock()
	s.pliBurstCount = 0
	s.pliWindowStart = time.Time{}
	s.pliMu.Unlock()
}

func (s *liveSession) fallbackVideo(reason string, requested protocol.VideoCodec) bool {
	return s.fallbackVideoFrom(s.currentVideoCodec(), reason, requested)
}

func (s *liveSession) fallbackVideoFrom(failedCodec protocol.VideoCodec, reason string, requested protocol.VideoCodec) bool {
	s.videoCodecMu.Lock()
	current := s.currentVideoCodec()
	if failedCodec != "" && current != failedCodec {
		s.videoCodecMu.Unlock()
		s.sendVideoPolicy()
		return true
	}
	next := protocol.NormalizeVideoCodec(requested)
	if next != "" && next != protocol.VideoCodecAuto && !protocol.VideoCodecSupported(next, s.videoCodecs) {
		if next != current && len(s.videoCodecs) > 0 && protocol.VideoCodecSupported(current, s.videoCodecs) {
			s.videoCodecMu.Unlock()
			s.sendVideoPolicy()
			return true
		}
		s.videoCodecMu.Unlock()
		s.reportVideoFailure(errors.New(reason))
		return false
	}
	if next == protocol.VideoCodecAuto {
		next = protocol.NextVideoFallback(current, s.videoCodecs)
	}
	if next == protocol.VideoCodecAuto || !protocol.VideoCodecSupported(next, s.videoCodecs) {
		s.videoCodecMu.Unlock()
		s.reportVideoFailure(errors.New(reason))
		return false
	}
	if next == current {
		s.videoCodecMu.Unlock()
		s.sendVideoPolicy()
		return true
	}
	if len(s.videoCodecs) > 1 {
		filtered := make([]protocol.VideoCodec, 0, len(s.videoCodecs)-1)
		for _, c := range s.videoCodecs {
			if c != current {
				filtered = append(filtered, c)
			}
		}
		if len(filtered) > 0 {
			s.videoCodecs = filtered
		}
	}
	s.setVideoCodec(next)
	if prev := s.videoSettings.Load(); prev != nil {
		updated := *prev
		updated.Codec = next
		s.videoSettings.Store(&updated)
	}
	s.resetVideoCodecStreamState()
	s.videoCodecMu.Unlock()
	if s.agent != nil {
		s.agent.log.Warn("video codec fallback", "from", current, "to", next, "reason", reason)
	}
	s.sendVideoPolicy()
	s.requestVideoReconfigure()
	return true
}

func (s *liveSession) fileTransferActive() bool {
	return s.incomingFileActive.Load() || s.outgoingFileActive.Load()
}

func (s *liveSession) setIncomingFileActive(active bool) {
	s.setFileActiveFlag(&s.incomingFileActive, active)
}

func (s *liveSession) setOutgoingFileActive(active bool) {
	s.setFileActiveFlag(&s.outgoingFileActive, active)
}

func (s *liveSession) setFileActiveFlag(flag *atomic.Bool, active bool) {
	if flag.Swap(active) == active {
		return
	}
	if s.headless || s.agentOnly || s.shellOnly || s.filesOnly {
		return
	}
	s.requestVideoReconfigure()
	s.sendVideoPolicy()
}

func (s *liveSession) detectRelayTransport(peer *session.Peer) {
	if peer == nil {
		return
	}
	for attempt := 0; attempt < 10; attempt++ {
		pair, err := peer.SelectedCandidatePair()
		if err == nil && pair != nil && pair.Local != nil && pair.Remote != nil {
			relay := pair.Local.Typ == webrtc.ICECandidateTypeRelay || pair.Remote.Typ == webrtc.ICECandidateTypeRelay
			changed := s.relayTransport.Swap(relay) != relay
			s.agent.log.Info(
				"selected transport",
				"relay", relay,
				"local_type", pair.Local.Typ.String(),
				"local_addr", pair.Local.Address,
				"local_port", pair.Local.Port,
				"remote_type", pair.Remote.Typ.String(),
				"remote_addr", pair.Remote.Address,
				"remote_port", pair.Remote.Port,
			)
			if changed {
				s.resetAdaptiveBitrateCeiling()
				s.videoBitrateScale.Store(100)
				s.requestVideoReconfigure()
				s.sendVideoPolicy()
			}
			return
		}
		delay := time.Duration(50*(attempt+1)) * time.Millisecond
		if delay > 300*time.Millisecond {
			delay = 300 * time.Millisecond
		}
		time.Sleep(delay)
	}
	s.agent.log.Warn("could not determine selected transport")
}
