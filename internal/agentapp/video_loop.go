package agentapp

import (
	"context"
	"errors"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

var wakeDisplayForCaptureFn = capture.WakeDisplay

func shouldWakeDisplayOnTransientRetry(attempt int) bool {
	return attempt == 1 || attempt%3 == 0
}

type staticFirstFrameWakeTracker struct {
	emptySince time.Time
	lastWakeAt time.Time
}

func (w *staticFirstFrameWakeTracker) observeEmpty(now time.Time) bool {
	if w.emptySince.IsZero() {
		w.emptySince = now
		return false
	}
	if now.Sub(w.emptySince) < 250*time.Millisecond {
		return false
	}
	if !w.lastWakeAt.IsZero() && now.Sub(w.lastWakeAt) < 1500*time.Millisecond {
		return false
	}
	w.lastWakeAt = now
	return true
}

const transientDesktopUnavailableMessage = "Remote desktop video is temporarily unavailable while capture reconfigures. Waiting to resume..."

func transientCaptureWarningError() (protocol.ErrorCode, string) {
	return protocol.ErrorCodeDesktopUnavailable, transientDesktopUnavailableMessage
}

func transientCaptureRetryDelay(attempt int) time.Duration {
	switch {
	case attempt <= 1:
		return 150 * time.Millisecond
	case attempt == 2:
		return 350 * time.Millisecond
	default:
		return 750 * time.Millisecond
	}
}

func (s *liveSession) videoLoop(ctx context.Context) {
	defer s.releaseCachedVideoCapture()
	if s.peer != nil && !s.relayTransportDetected.Load() {
		if s.probeRelayTransportBounded(ctx, s.peer, startupRelayProbeTimeout) {
			// Drain any reconfigure token queued by applySelectedCandidatePair
			// before the very first encoder has even launched.
			s.drainVideoChanged()
		}
	}
	var transientSince time.Time
	transientWarned := false
	transientAttempts := 0
	for {
		codec := s.currentVideoCodec()
		if !s.videoRTP.Load() || codec == "" {
			s.reportVideoFailure(errors.New("RTP video is not configured"))
			return
		}
		framesBefore := s.videoFramesSent.Load()
		err := s.rtpVideoLoop(ctx, codec)
		if ctx.Err() != nil {
			return
		}
		if s.videoFramesSent.Load() > framesBefore {
			transientSince = time.Time{}
			transientWarned = false
			transientAttempts = 0
		}
		if errors.Is(err, errVideoReconfigure) {
			transientSince = time.Time{}
			transientWarned = false
			transientAttempts = 0
			if s.hasMonitorWatchBaseline() {
				s.syncMonitorsTopology(false)
			}
			continue
		}
		if errors.Is(err, errVideoCaptureTransient) {
			if s.agent != nil {
				s.agent.log.Warn("transient RTP capture interruption; retrying", "codec", codec, "err", err)
			}
			if transientSince.IsZero() {
				transientSince = time.Now()
			}
			transientAttempts++
			if shouldWakeDisplayOnTransientRetry(transientAttempts) {
				go wakeDisplayForCaptureFn()
			}
			if s.hasMonitorWatchBaseline() {
				s.syncMonitorsTopology(true)
			} else if transientAttempts == headlessTransientTriggerThreshold-1 {
				s.invalidateMonitorCache()
			}
			if transientAttempts >= headlessTransientTriggerThreshold {
				if activated, vddErr := s.tryActivateHeadlessVDD("transient_capture_stalled"); activated {
					transientSince = time.Time{}
					transientWarned = false
					transientAttempts = 0
					continue
				} else if vddErr != nil && !errors.Is(vddErr, errHeadlessVDDCooldown) && s.agent != nil && s.agent.log != nil {
					s.agent.log.Debug("headless virtual display retry skipped", "err", vddErr)
				}
			}
			if !transientWarned && time.Since(transientSince) >= 3*time.Second {
				transientWarned = true
				code, msg := transientCaptureWarningForError(err)
				s.sendControlError(code, msg)
			}
			timer := time.NewTimer(transientCaptureRetryDelay(transientAttempts))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-s.videoChanged:
				s.urgentVideoRestart.Store(false)
				timer.Stop()
				transientSince = time.Time{}
				transientWarned = false
				transientAttempts = 0
			case <-timer.C:
			}
			continue
		}
		transientSince = time.Time{}
		transientWarned = false
		transientAttempts = 0
		if err != nil {
			s.agent.log.Warn("RTP video stopped", "codec", codec, "err", err)
		}
		if !s.fallbackVideoFrom(codec, errorText(err), "") {
			return
		}
	}
}

func errorText(err error) string {
	if err == nil {
		return "RTP encoder stopped"
	}
	return err.Error()
}
