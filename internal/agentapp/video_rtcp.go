package agentapp

import (
	"sync"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
)

func senderActiveSSRC(sender *webrtc.RTPSender) uint32 {
	if sender == nil {
		return 0
	}
	for _, enc := range sender.GetParameters().Encodings {
		if enc.SSRC != 0 {
			return uint32(enc.SSRC)
		}
	}
	return 0
}

func receiverReportFractionLost(packets []rtcp.Packet, expectedSSRC uint32) (uint8, bool, bool) {
	var lossTotal, lossCount int
	var pli bool
	for _, packet := range packets {
		switch report := packet.(type) {
		case *rtcp.ReceiverReport:
			for _, reception := range report.Reports {
				if expectedSSRC != 0 && reception.SSRC != expectedSSRC {
					continue
				}
				lossTotal += int(reception.FractionLost)
				lossCount++
			}
		case *rtcp.PictureLossIndication:
			if expectedSSRC == 0 || report.MediaSSRC == 0 || report.MediaSSRC == expectedSSRC {
				pli = true
			}
		case *rtcp.FullIntraRequest:
			if expectedSSRC == 0 {
				pli = true
			} else {
				matched := report.MediaSSRC == expectedSSRC
				for _, entry := range report.FIR {
					if entry.SSRC == expectedSSRC {
						matched = true
						break
					}
				}
				if matched || (report.MediaSSRC == 0 && len(report.FIR) == 0) {
					pli = true
				}
			}
		}
	}
	if lossCount == 0 {
		return 0, false, pli
	}
	return uint8(lossTotal / lossCount), true, pli
}

func (s *liveSession) readVideoRTCP(codec protocol.VideoCodec, sender *webrtc.RTPSender) {
	if sender == nil {
		return
	}
	buffer := make([]byte, 8192)
	for {
		n, _, err := sender.Read(buffer)
		if err != nil {
			return
		}
		if s.currentVideoCodec() != codec {
			continue
		}
		packets, err := rtcp.Unmarshal(buffer[:n])
		if err != nil {
			continue
		}
		fractionLost, hasLoss, hasPLI := receiverReportFractionLost(packets, senderActiveSSRC(sender))
		if hasLoss {
			s.adjustVideoBitrate(fractionLost)
		}
		if hasPLI {
			s.requestKeyframe()
		}
	}
}

const (
	rtcpMildLossReportsRequired    = 4
	rtcpHighLossReportsRequired    = 3
	rtcpSevereLossReportsRequired  = 2
	rtcpLowLossReportsRequired     = 8
	rtcpBitrateDownCooldown        = 8 * time.Second
	rtcpSevereBitrateDownCooldown  = 5 * time.Second
	rtcpBitrateUpCooldown          = 15 * time.Second
	rtcpBitrateCeilingRelaxWindow  = 90 * time.Second
	rtcpBitrateCeilingRelaxMax     = 360 * time.Second
	rtcpBitrateCeilingDropPct      = 85
	rtcpBitrateCeilingProbeStep    = 10
	rtcpCeilingSnapToFullThreshold = 97
	rtcpMinUpscaleDelta            = 8
	rtcpSoftwareFinalUpscaleMin    = 4
	rtcpHighBitrateThresholdBps    = 32_000_000
	rtcpPLIHighBitrateThresholdBps = 24_000_000
	rtcpPLILossConfirmMinPct       = 5
	rtcpPLILossConfirmWindow       = 10 * time.Second
	// rtcpNoLossP2PPLIFloorBps prevents 0%-RTCP-loss PLI storms from crushing a
	// direct P2P stream below 5 Mbps into blurry sub-1 Mbps quality and
	// narrow-TURN VBV modes; genuine RTCP loss (>= 5%) still steps down freely.
	rtcpNoLossP2PPLIFloorBps = 5_000_000
)

// rtcpEncoderSettleWindow ignores loss reports and software-encoder PLI storms
// right after each encoder (re)start. Receiver reports lag by ~1 s and describe
// the previous process; the controller also PLIs while it waits for the first
// keyframe. Field logs showed every session declaring a "PLI storm" 2.3–2.9 s
// after the encoder started, restarting it and halving the bitrate.
// It is a var so tests can exercise settle-expiry flush without sleeping 3s.
var rtcpEncoderSettleWindow = 3 * time.Second

// rtcpNativeStartupForceIDRWindow bounds how long a freshly started native
// hardware encoder (infinite GOP, ~2 ms in-place ForceIDR with zero restart)
// defers an early cold-start PLI. Keeping 800 ms lets Frame #0 plus one WAN
// NACK round finish without colliding back-to-back IDRs, while avoiding a full
// 3 s blank-screen stall on TURN/WAN links when Frame #0 arrives before the
// controller starts reading RTP. Startup ForceIDRs inside rtcpEncoderSettleWindow
// never count toward PLI storms or ABR halving.
var rtcpNativeStartupForceIDRWindow = 800 * time.Millisecond

func (s *liveSession) resetAdaptiveBitrateCeiling() {
	if s == nil {
		return
	}
	s.bitrateMu.Lock()
	s.highLossStreak = 0
	s.lowLossStreak = 0
	s.bitrateCeilingScale = 0
	s.lastCongestionAt = time.Time{}
	s.ceilingProbePending = false
	s.ceilingProbeFailures = 0
	s.lastLossPct = 0
	s.lastLossRate = 0
	s.lastLossAt = time.Time{}
	s.bitrateMu.Unlock()
	s.pliMu.Lock()
	s.pliStormCount = 0
	s.lastPLIStormAt = time.Time{}
	s.pliMu.Unlock()
}

func (s *liveSession) resetPLIBurstState() {
	if s == nil {
		return
	}
	s.pliMu.Lock()
	s.pliBurstCount = 0
	s.pliWindowStart = time.Time{}
	s.pliMu.Unlock()
}

func (s *liveSession) recentPLIStormCount(now time.Time) int {
	if s == nil {
		return 0
	}
	s.pliMu.Lock()
	defer s.pliMu.Unlock()
	if s.pliStormCount <= 0 || s.lastPLIStormAt.IsZero() || now.Sub(s.lastPLIStormAt) > rtcpPLIStormStepDownWindow {
		return 0
	}
	return s.pliStormCount
}

func (s *liveSession) hasActivePLIBurst(now time.Time) bool {
	if s == nil {
		return false
	}
	s.pliMu.Lock()
	defer s.pliMu.Unlock()
	return s.pliBurstCount > 0 && !s.pliWindowStart.IsZero() && now.Sub(s.pliWindowStart) <= rtcpPLIStormWindow
}

func (s *liveSession) ceilingRelaxWindowLocked() time.Duration {
	shift := min(max(s.ceilingProbeFailures, 0), 4)
	window := rtcpBitrateCeilingRelaxWindow << shift
	if window > rtcpBitrateCeilingRelaxMax {
		return rtcpBitrateCeilingRelaxMax
	}
	return window
}

// recordCongestionCeilingLocked lowers the adaptive recovery ceiling below the
// scale that just suffered packet loss or a high-bitrate PLI storm so ABR does
// not sawtooth back into the same uplink wall every 15 seconds (killing and
// restarting FFmpeg + capture on every bounce). Repeated failed ceiling probes
// back off exponentially (90s -> 180s -> 360s).
func (s *liveSession) recordCongestionCeilingLocked(congestedScale, minScale int, now time.Time) {
	if congestedScale <= 0 {
		congestedScale = 100
	}
	if minScale < minVideoBitrateScale {
		minScale = minVideoBitrateScale
	}
	ceiling := max(minScale, min(congestedScale-1, congestedScale*rtcpBitrateCeilingDropPct/100))
	if s.bitrateCeilingScale == 0 || ceiling < s.bitrateCeilingScale {
		s.bitrateCeilingScale = ceiling
	}
	if s.ceilingProbePending {
		if s.ceilingProbeFailures < 4 {
			s.ceilingProbeFailures++
		}
		s.ceilingProbePending = false
	}
	s.lastCongestionAt = now
}

// encoderSettled reports whether the current encoder run produced its first
// frame at least rtcpEncoderSettleWindow ago.
func (s *liveSession) encoderSettled() bool {
	if !s.videoFrameSent.Load() {
		return false
	}
	firstFrameAt := s.videoFrameAt.Load()
	return firstFrameAt != 0 && time.Since(time.Unix(0, firstFrameAt)) >= rtcpEncoderSettleWindow
}

func (s *liveSession) nativeStartupForceIDRWindow() time.Duration {
	if rtcpNativeStartupForceIDRWindow > 0 && rtcpNativeStartupForceIDRWindow < rtcpEncoderSettleWindow {
		return rtcpNativeStartupForceIDRWindow
	}
	return rtcpEncoderSettleWindow
}

func (s *liveSession) nativeStartupSettled() bool {
	if !s.videoFrameSent.Load() {
		return false
	}
	firstFrameAt := s.videoFrameAt.Load()
	return firstFrameAt != 0 && time.Since(time.Unix(0, firstFrameAt)) >= s.nativeStartupForceIDRWindow()
}

func (s *liveSession) currentBaseBitrateBps() int {
	if s == nil {
		return 0
	}
	settings := s.videoSettings.Load()
	if settings == nil {
		return 0
	}
	relay := s.relayTransport.Load()
	relayCapKbps := int(s.relayMaxBitrateKbps.Load())
	codec := s.currentVideoCodec()
	encoder, _ := s.selectVideoEncoder(codec)
	chroma444 := effectiveChroma444WithRelayCap(*settings, codec, encoder, relay, relayCapKbps)
	width, height := videoFrameSizeForCodecWithRelayCap(*settings, relay, codec, relayCapKbps)
	fps := effectiveVideoFPSWithRelayCap(codec, settings.FPS, width, height, relay, s.currentRefreshRate(), relayCapKbps)
	return effectiveVideoBitrateForEncoderWithRelayCap(
		width,
		height,
		fps,
		encoder,
		chroma444,
		relay,
		s.fileTransferActive(),
		100,
		settings.MaxBitrateKbps,
		relayCapKbps,
	)
}

func (s *liveSession) currentEffectiveBitrateBps() int {
	baseBps := s.currentBaseBitrateBps()
	if baseBps <= 0 {
		return 0
	}
	scale := int(s.videoBitrateScale.Load())
	if scale <= 0 {
		scale = 100
	}
	return scaledVideoBitrate(baseBps, scale)
}

func (s *liveSession) adjustVideoBitrate(fractionLost uint8) {
	if !s.encoderSettled() {
		return
	}
	loss := int(fractionLost) * 100 / 256
	lossRate := float64(fractionLost) / 256.0
	baseBps := s.currentBaseBitrateBps()
	minScale := minVideoBitrateScaleForBase(baseBps)
	highBitrate := baseBps > 0 && scaledVideoBitrate(baseBps, int(s.videoBitrateScale.Load())) > rtcpHighBitrateThresholdBps
	nowOuter := time.Now()
	recentStorms := s.recentPLIStormCount(nowOuter)
	activePLIBurst := s.hasActivePLIBurst(nowOuter)

	// s.bitrateMu must never be held across requestVideoReconfigure(): that call
	// can reach tryApplyNativeDynamicBitrate -> syncNativeIntraRefresh ->
	// desiredNativeIntraRefreshFrames, which locks s.bitrateMu again. sync.Mutex
	// is not reentrant, so holding it here parked the RTCP reader forever, the
	// RTP pacer stalled behind it and the session froze at a permanent 0 fps
	// with a perfectly healthy encoder in the logs. Everything below mutates
	// state under the lock and reports the decision outside of it.
	_, next, changed := func() (uint32, int, bool) {
		s.bitrateMu.Lock()
		defer s.bitrateMu.Unlock()

		nowTime := time.Now()
		s.lastLossPct = loss
		s.lastLossRate = lossRate
		s.lastLossAt = nowTime

		rawCurrent := s.videoBitrateScale.Load()
		current := int(rawCurrent)
		if current <= 0 {
			current = 100
		}
		next := nextVideoBitrateScale(current, fractionLost)
		if next < current && highBitrate && loss >= 10 {
			next = min(next, max(minScale, current/2))
		}
		if next < minScale {
			next = minScale
		}
		if next == current {
			// Hold highLossStreak across 3-4% deadband reports so alternating
			// 5%/4%/5% loss still converges, while clean (<= 2%) reports reset it.
			if loss <= 2 {
				s.highLossStreak = 0
			}
			s.lowLossStreak = 0
			return rawCurrent, current, false
		}
		if baseBps > 0 {
			oldBps := scaledVideoBitrate(baseBps, current)
			newBps := scaledVideoBitrate(baseBps, next)
			if newBps == oldBps {
				s.highLossStreak = 0
				s.lowLossStreak = 0
				return rawCurrent, current, false
			}
		}

		now := nowTime.UnixNano()
		var cooldown time.Duration
		if next < current {
			s.highLossStreak++
			s.lowLossStreak = 0
			required := rtcpHighLossReportsRequired
			cooldown = rtcpBitrateDownCooldown
			if loss < 10 {
				required = rtcpMildLossReportsRequired
			} else if loss >= 25 || highBitrate {
				required = rtcpSevereLossReportsRequired
				cooldown = rtcpSevereBitrateDownCooldown
			}
			if s.highLossStreak < required {
				return rawCurrent, current, false
			}
		} else {
			// Block ABR upscales during an active PLI burst, repeated PLI storms,
			// or sustained fractional loss (fractionLost >= 2, ~0.78%, or any loss
			// after a recent storm). For an isolated single-packet loss
			// (fractionLost == 1, ~0.39%) on an otherwise clean WAN link (no recent
			// PLIs/storms), gently decay lowLossStreak by 1 instead of hard-zeroing
			// so residential WAN links with ~0.1%-0.3% background loss can still
			// recover from the bitrate floor.
			if activePLIBurst || recentStorms >= rtcpPLIStormStepDownThreshold || fractionLost >= 2 || (recentStorms > 0 && fractionLost > 0) {
				if loss <= 2 {
					s.highLossStreak = 0
				}
				s.lowLossStreak = 0
				return rawCurrent, current, false
			}
			if fractionLost == 1 {
				s.highLossStreak = 0
				if s.lowLossStreak > 0 {
					s.lowLossStreak--
				}
				return rawCurrent, current, false
			}
			ceiling := s.bitrateCeilingScale
			if ceiling > 0 && ceiling < minScale {
				ceiling = minScale
			}
			relaxWindow := s.ceilingRelaxWindowLocked()
			if ceiling > 0 && ceiling < 100 && !s.lastCongestionAt.IsZero() && nowTime.Sub(s.lastCongestionAt) >= relaxWindow {
				ceiling = min(100, ceiling+rtcpBitrateCeilingProbeStep)
				if ceiling >= rtcpCeilingSnapToFullThreshold {
					ceiling = 100
				}
			}
			if ceiling > 0 && next > ceiling {
				next = ceiling
			}
			if baseBps > 0 && scaledVideoBitrate(baseBps, next) == scaledVideoBitrate(baseBps, current) {
				s.highLossStreak = 0
				return rawCurrent, current, false
			}
			// Avoid killing and restarting FFmpeg + capture for tiny upward tweaks
			// (e.g. +1-3% like 99->100 near full scale on a software encoder,
			// where a full FFmpeg restart + keyframe burst hurts far more than a
			// tiny bitrate gain). Native encoders retune in place via SetBitrate.
			if next <= current {
				s.highLossStreak = 0
				return rawCurrent, current, false
			}
			if next-current < rtcpMinUpscaleDelta {
				if next < 100 || (!s.nativeCtrl.hasActive() && next-current < rtcpSoftwareFinalUpscaleMin) {
					s.highLossStreak = 0
					return rawCurrent, current, false
				}
			}
			s.lowLossStreak++
			s.highLossStreak = 0
			if s.lowLossStreak < rtcpLowLossReportsRequired {
				return rawCurrent, current, false
			}
			cooldown = rtcpBitrateUpCooldown
		}

		last := s.lastBitrateChange.Load()
		if last != 0 && now-last < int64(cooldown) {
			return rawCurrent, current, false
		}
		if !s.lastBitrateChange.CompareAndSwap(last, now) {
			return rawCurrent, current, false
		}
		s.highLossStreak = 0
		s.lowLossStreak = 0
		if next < current {
			s.recordCongestionCeilingLocked(current, minScale, nowTime)
		} else if s.bitrateCeilingScale > 0 && next > s.bitrateCeilingScale {
			if s.ceilingProbePending && !s.lastCongestionAt.IsZero() && nowTime.Sub(s.lastCongestionAt) >= s.ceilingRelaxWindowLocked() {
				s.ceilingProbeFailures = 0
			}
			s.bitrateCeilingScale = next
			s.lastCongestionAt = nowTime
			s.ceilingProbePending = true
		}
		if !s.videoBitrateScale.CompareAndSwap(rawCurrent, uint32(next)) {
			return rawCurrent, current, false
		}
		return rawCurrent, next, true
	}()
	if !changed {
		return
	}
	if s.agent != nil {
		s.agent.log.Info("adaptive video bitrate", "fraction_lost", fractionLost, "loss_percent", loss, "scale", next, "ceiling", s.ceilingSnapshotScale())
	}
	// Reported outside bitrateMu: the native dynamic-bitrate path re-enters it.
	s.requestBitrateChangeReconfigure()
}

// requestBitrateChangeReconfigure applies a bitrate scale change to the running
// encoder, pacing software-encoder restarts.
//
// A native encoder takes the change in place (SetBitrate + ForceIDR) and is
// called straight through. A software encoder can only retune by restarting
// FFmpeg, and every restart emits a fresh keyframe burst, so letting a fast walk
// down the scale ladder restart on every step turns ABR into its own packet-loss
// source. Steps inside rtcpSoftwareBitrateRestartCooldown are therefore coalesced
// into a single trailing restart at the deadline: the final bitrate is always
// applied, just once instead of once per step.
func (s *liveSession) requestBitrateChangeReconfigure() {
	if s == nil {
		return
	}
	if s.nativeCtrl.hasActive() {
		s.requestVideoReconfigure()
		return
	}
	now := time.Now()
	applyNow, wait := s.softwareBitrateGate.admit(now, rtcpSoftwareBitrateRestartCooldown)
	if applyNow {
		s.requestVideoReconfigure()
		return
	}
	if s.softwareBitrateGate.schedule(wait, s.flushSoftwareBitrateReconfigure) {
		if s.agent != nil {
			s.agent.log.Info(
				"deferring software bitrate reconfigure until the restart cooldown ends",
				"wait_ms", wait.Milliseconds(),
				"cooldown_ms", rtcpSoftwareBitrateRestartCooldown.Milliseconds(),
			)
		}
	}
}

// flushSoftwareBitrateReconfigure is the trailing edge of the coalesced restart:
// it re-applies whatever scale ABR settled on while the cooldown was running.
func (s *liveSession) flushSoftwareBitrateReconfigure() {
	if s == nil {
		return
	}
	applyNow, wait := s.softwareBitrateGate.admit(time.Now(), rtcpSoftwareBitrateRestartCooldown)
	if !applyNow {
		// L-104 trailing-merge: a suppressed scale change must never be dropped.
		// Another restart landed inside this window but may have read the scale
		// before the latest CAS, so re-arm for the cooldown deadline instead of
		// assuming the pending restart already carries it.
		s.softwareBitrateGate.schedule(wait, s.flushSoftwareBitrateReconfigure)
		return
	}
	if s.agent != nil {
		s.agent.log.Info("applying coalesced software bitrate reconfigure", "scale", int(s.videoBitrateScale.Load()))
	}
	s.requestVideoReconfigure()
}

var (
	rtcpSoftwareKeyframeRescueDelay = 3 * time.Second
	// rtcpKeyframeRescuePLIMaxAge must be wider than the desktop controller's
	// 2s periodic PLI ticker plus WAN jitter, yet strictly narrower than the 3s
	// rescue delay so an isolated PLI that already recovered never false-fires
	// on OS timer jitter.
	rtcpKeyframeRescuePLIMaxAge = 2750 * time.Millisecond
)

// armKeyframeRescue restarts the software encoder after a short delay when a
// PLI-storm cooldown suppressed the restart: the controller is waiting for a
// keyframe and every extra second is 0 fps. Only one rescue is armed at a
// time; a storm that arrives while one is pending is covered by it.
func (s *liveSession) armKeyframeRescue() {
	if s == nil {
		return
	}
	s.keyframeRescueMu.Lock()
	defer s.keyframeRescueMu.Unlock()
	if s.keyframeRescueTimer != nil {
		return
	}
	armedGen := s.videoEncoderRunGen.Load()
	s.keyframeRescueTimer = time.AfterFunc(rtcpSoftwareKeyframeRescueDelay, func() {
		s.keyframeRescueMu.Lock()
		s.keyframeRescueTimer = nil
		s.keyframeRescueMu.Unlock()
		select {
		case <-s.done:
			return
		default:
		}
		if s.currentVideoCodec() == "" {
			return
		}
		// If any encoder restart (PLI storm, trailing ABR apply, settings or
		// codec switch) already ran since arming, this rescue is stale and must
		// NOT kill the fresh encoder 500ms after startup.
		if s.videoEncoderRunGen.Load() != armedGen {
			return
		}
		// The PLI stream is the only signal that the controller is still
		// waiting; if it stopped, the periodic GOP already recovered it and a
		// restart would only add an unnecessary keyframe burst. Check before
		// logging so skipped rescues never emit misleading warnings.
		if lastPLI := s.lastKeyframeRequest.Load(); lastPLI > 0 && time.Since(time.Unix(0, lastPLI)) > rtcpKeyframeRescuePLIMaxAge {
			return
		}
		now := time.Now()
		s.pliMu.Lock()
		if !s.lastSoftwareKeyframeAt.IsZero() && now.Sub(s.lastSoftwareKeyframeAt) < rtcpSoftwareKeyframeRestartCooldown {
			s.pliMu.Unlock()
			return
		}
		s.lastSoftwareKeyframeAt = now
		s.lastPLIRecovery = now
		s.pliBurstCount = 0
		s.pliWindowStart = time.Time{}
		s.pliMu.Unlock()
		if s.agent != nil {
			s.agent.log.Warn("keyframe rescue: restarting software encoder because the controller is still waiting for a keyframe")
		}
		// Must be urgent: a plain reconfigure with an unchanged encoder
		// fingerprint is a no-op (video_rtp_common.go fingerprint dedup), which
		// would leave the controller at 0 fps until the 20s cooldown ends.
		s.requestUrgentVideoReconfigure()
	})
}

// armPendingKeyframeFlush schedules a one-shot native ForceIDR right when the
// encoder settle window expires so a PLI that arrived during startup is served
// promptly instead of waiting for another controller PLI cycle.
func (s *liveSession) armPendingKeyframeFlush(wait time.Duration) {
	if s == nil {
		return
	}
	if wait < 0 {
		wait = 0
	}
	s.pendingKeyframeMu.Lock()
	defer s.pendingKeyframeMu.Unlock()
	if s.pendingKeyframeTimer != nil {
		return
	}
	armedGen := s.videoEncoderRunGen.Load()
	s.pendingKeyframeTimer = time.AfterFunc(wait, func() {
		s.pendingKeyframeMu.Lock()
		s.pendingKeyframeTimer = nil
		s.pendingKeyframeMu.Unlock()
		select {
		case <-s.done:
			return
		default:
		}
		// Match armKeyframeRescue: if an encoder restart already advanced
		// videoEncoderRunGen before stopPendingKeyframeTimer ran, this callback
		// belongs to the previous encoder run and must not fire or clear the
		// new run's pendingKeyframe.
		if s.videoEncoderRunGen.Load() != armedGen {
			return
		}
		if !s.pendingKeyframe.Load() {
			return
		}
		// Check native startup guard BEFORE consuming pendingKeyframe: OS timer
		// jitter can wake slightly early; re-arm instead of dropping the deferred PLI.
		if !s.nativeCtrl.hasActive() {
			return
		}
		if !s.nativeStartupSettled() {
			if firstFrameAt := s.videoFrameAt.Load(); firstFrameAt != 0 {
				rem := s.nativeStartupForceIDRWindow() - time.Since(time.Unix(0, firstFrameAt))
				if rem < time.Millisecond {
					rem = time.Millisecond
				}
				s.armPendingKeyframeFlush(rem)
			}
			return
		}
		if !s.pendingKeyframe.Swap(false) {
			return
		}
		nativeActive, nativeTriggered, nativeErr := s.nativeCtrl.tryForceIDRRateLimited(time.Now(), rtcpNativeForceIDRCooldown)
		if nativeActive && nativeTriggered && s.agent != nil {
			s.agent.log.Debug(
				"native video encoder ForceIDR triggered for deferred settle-window PLI",
				"codec", s.currentVideoCodec(),
			)
		} else if nativeActive && nativeErr != nil && s.agent != nil {
			s.agent.log.Debug(
				"deferred native video encoder ForceIDR failed",
				"codec", s.currentVideoCodec(),
				"err", nativeErr,
			)
		}
	})
}

// stopPendingKeyframeTimer disarms a pending settle-window PLI flush timer.
func (s *liveSession) stopPendingKeyframeTimer() {
	if s == nil {
		return
	}
	s.pendingKeyframeMu.Lock()
	defer s.pendingKeyframeMu.Unlock()
	if s.pendingKeyframeTimer != nil {
		s.pendingKeyframeTimer.Stop()
		s.pendingKeyframeTimer = nil
	}
}

// stopKeyframeRescueTimer disarms a pending rescue, called from close so the
// timer cannot restart a torn-down session.
func (s *liveSession) stopKeyframeRescueTimer() {
	if s == nil {
		return
	}
	s.keyframeRescueMu.Lock()
	defer s.keyframeRescueMu.Unlock()
	if s.keyframeRescueTimer != nil {
		s.keyframeRescueTimer.Stop()
		s.keyframeRescueTimer = nil
	}
}

// stopScaleApplyTimer disarms the pending PLI-storm trailing apply timer.
// Called from liveSession.close: after teardown the timer closure must not run
// requestBitrateChangeReconfigure into a dead session.
func (s *liveSession) stopScaleApplyTimer() {
	if s == nil {
		return
	}
	s.scaleApplyMu.Lock()
	defer s.scaleApplyMu.Unlock()
	if s.scaleApplyTimer != nil {
		s.scaleApplyTimer.Stop()
		s.scaleApplyTimer = nil
		s.scaleApplyAt = time.Time{}
	}
}

// scheduleSoftwareBitrateApply arms a one-shot trailing reconfigure that applies
// the current videoBitrateScale when the PLI-storm skip window expires.
//
// Why it exists: a software encoder can only change bitrate by restarting, and
// requestKeyframe deliberately skips that restart inside
// rtcpSoftwareKeyframeRestartCooldown to stop restart storms. Without this
// trailing apply the stepped-down scale is only stored in videoBitrateScale and
// never requested, so the running FFmpeg keeps flooding the congested path at the
// old bitrate and the PLI storm that caused the step-down never ends. Field
// evidence 2026-12-11: P2P Direct VP8 at 24.88 Mbps, PLI storm every ~8.75s,
// controller 0 fps, while the same pair over TURN ran smooth at 24.88 Mbps.
// L-104: a suppressed change must still be flushed when the cooldown expires.
func (s *liveSession) scheduleSoftwareBitrateApply(wait time.Duration) {
	if s == nil || wait <= 0 {
		return
	}
	deadline := time.Now().Add(wait)
	s.scaleApplyMu.Lock()
	defer s.scaleApplyMu.Unlock()
	if s.scaleApplyTimer != nil {
		if !s.scaleApplyAt.Before(deadline) {
			// An earlier storm armed a later deadline; when it fires it reads
			// the latest scale, so it already covers this step-down.
			return
		}
		s.scaleApplyTimer.Stop()
	}
	s.scaleApplyAt = deadline
	s.scaleApplyTimer = time.AfterFunc(wait, func() {
		s.scaleApplyMu.Lock()
		s.scaleApplyTimer = nil
		s.scaleApplyAt = time.Time{}
		s.scaleApplyMu.Unlock()
		// At fire time the skip window has expired; route through the 12s
		// software restart gate so the restart itself stays coalesced.
		s.requestBitrateChangeReconfigure()
	})
}

// softwareBitrateRestartGate paces software-encoder FFmpeg restarts triggered by
// ABR scale steps. Every step inside the window resolves to the same deadline
// (lastRestart + cooldown), so at most one trailing restart needs to be armed and
// an already armed timer is always the correct one.
type softwareBitrateRestartGate struct {
	mu    sync.Mutex
	last  time.Time
	timer *time.Timer
}

// admit reports whether a restart may run now. When it may not, wait is the
// exact remaining time until it can; the caller must then schedule the trailing
// restart instead of dropping the bitrate change.
func (g *softwareBitrateRestartGate) admit(now time.Time, cooldown time.Duration) (applyNow bool, wait time.Duration) {
	if g == nil {
		return true, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if cooldown <= 0 || g.last.IsZero() || now.Sub(g.last) >= cooldown {
		g.last = now
		return true, 0
	}
	remaining := cooldown - now.Sub(g.last)
	if remaining < 0 {
		remaining = 0
	}
	return false, remaining
}

// schedule arms the single trailing restart. Returns false when one is already
// armed, in which case the existing timer covers this step.
func (g *softwareBitrateRestartGate) schedule(wait time.Duration, fn func()) bool {
	if g == nil || fn == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.timer != nil {
		return false
	}
	if wait < 0 {
		wait = 0
	}
	g.timer = time.AfterFunc(wait, func() {
		g.mu.Lock()
		g.timer = nil
		g.mu.Unlock()
		fn()
	})
	return true
}

// ceilingSnapshotScale reads bitrateCeilingScale under bitrateMu for logging
// outside the ABR critical section.
func (s *liveSession) ceilingSnapshotScale() int {
	if s == nil {
		return 0
	}
	s.bitrateMu.Lock()
	defer s.bitrateMu.Unlock()
	return s.bitrateCeilingScale
}

// nextVideoBitrateScale is a multiplicative-decrease / multiplicative-increase
// step (like libwebrtc's loss-based controller): loss >= 10% cuts the scale
// proportionally to the loss (at most half per step), sustained 5–9% loss
// trims gently by 10%, and low-loss candidates (<= 2% integer loss; further
// gated in adjustVideoBitrate on zero fractional loss / no PLI storms) grow by 25%.
func nextVideoBitrateScale(current int, fractionLost uint8) int {
	if current <= 0 {
		current = 100
	}
	loss := int(fractionLost) * 100 / 256
	switch {
	case loss >= 10:
		factor := max(50, 100-loss)
		next := min(current*factor/100, current-1)
		return max(minVideoBitrateScale, next)
	case loss >= 5:
		next := min(current*90/100, current-1)
		return max(minVideoBitrateScale, next)
	case loss <= 2:
		return min(100, current*5/4+5)
	default:
		return current
	}
}

const (
	// Coordinated with the 20-second periodic GOP: when unrecoverable packet
	// loss puts a receiver into waitingForKeyframe, 3 sustained PLIs (~4s on
	// desktop's 2s periodic PLI ticker, ~2-3s on mobile libwebrtc) trigger a
	// clean keyframe recovery without waiting 20s, while recentLoss gating
	// prevents spurious bitrate halving on isolated single packet drops.
	rtcpPLIStormWindow    = 8 * time.Second
	rtcpPLIStormThreshold = 3
	// When a native hardware encoder is active and handles PLIs in-place via
	// ForceIDR(), require more sustained PLIs before tearing down & restarting
	// the encoder pipeline so transient drops never thrash hardware sessions.
	rtcpNativePLIStormThreshold = 5
	rtcpPLIStormRecoveryBackoff = 8 * time.Second
	// Consecutive PLI-storm restarts within a rolling 40s window prove the
	// stream is in a self-reinforcing freeze loop even when NACK masks late
	// packet losses from Pion's ReceiverReport FractionLost (lastLossPct == 0).
	rtcpPLIStormStepDownWindow    = 40 * time.Second
	rtcpPLIStormStepDownThreshold = 2
	rtcpPLIStormHighStepNum       = 70
	rtcpPLIStormStepNum           = 75
	rtcpPLIStormStepDen           = 100
	// Cooldown >= 2s prevents PLI-driven ForceIDR bursts from flooding P2P
	// uplinks with back-to-back 200-500 KB keyframes (which caused continuous
	// UDP drops and 120fps collapse when set to 500ms).
	rtcpNativeForceIDRCooldown = 2 * time.Second
)

// rtcpSoftwareKeyframeRestartCooldown is a var, not a const, because tests
// shrink the window to assert both sides of it (skip inside the window vs.
// restart after it).
//
// Software encoders restart to emit a keyframe; if a restart cannot stop the
// PLI storm, more restarts only deepen the freeze. Only one restart per
// window is allowed before the stream waits for its periodic GOP instead.
var rtcpSoftwareKeyframeRestartCooldown = 20 * time.Second

// rtcpSoftwareBitrateRestartCooldown bounds how often an ABR scale change may
// restart a software encoder. It is a var, not a const, because tests assert
// both sides of the window (immediate restart vs. one coalesced trailing
// restart at the deadline).
//
// Why it exists: libsvtav1 / libvpx / libaom cannot retune a running process, so
// every ABR step costs a full capture + FFmpeg restart and a fresh keyframe
// burst. Field log 2026-12-11 00:15:29-00:16:03 shows six restarts in 34s as ABR
// walked 50 -> 43 -> 21 -> 12 -> 6 -> 3, each corrective keyframe landing on an
// already congested uplink and feeding the loss it was answering.
//
// Steps inside the window are not dropped: softwareBitrateRestartGate coalesces
// them into one trailing restart at the cooldown deadline so the final bitrate
// is always applied. Native encoders retune in place and never use this gate.
var rtcpSoftwareBitrateRestartCooldown = 12 * time.Second

// stop disarms the pending trailing restart timer, if any. Called from
// liveSession.close so a timer armed inside the PLI-storm skip window never
// fires into a torn-down session (post-close native/bitrate call hazard).
func (g *softwareBitrateRestartGate) stop() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.timer != nil {
		g.timer.Stop()
		g.timer = nil
	}
}

func (s *liveSession) requestKeyframe() {
	if !s.videoFrameSent.Load() {
		if s.agent != nil {
			s.agent.log.Debug(
				"remote requested video keyframe before first frame",
				"codec", s.currentVideoCodec(),
			)
		}
		return
	}
	if !s.encoderSettled() {
		// The fresh encoder run is still delivering its first keyframe.
		// Software encoders defer for the full 3s settle window to prevent
		// restart storms; native hardware encoders (infinite GOP, ~2 ms
		// in-place ForceIDR) only defer through the short startup guard
		// (800 ms) and then serve a rate-limited ForceIDR without counting
		// toward PLI storms or ABR halving.
		if firstFrameAt := s.videoFrameAt.Load(); firstFrameAt != 0 && s.nativeCtrl.hasActive() {
			nativeWindow := s.nativeStartupForceIDRWindow()
			if rem := nativeWindow - time.Since(time.Unix(0, firstFrameAt)); rem > 0 {
				s.pendingKeyframe.Store(true)
				s.armPendingKeyframeFlush(rem + 2*time.Millisecond)
				return
			}
			s.pendingKeyframe.Swap(false)
			s.stopPendingKeyframeTimer()
			nativeActive, nativeTriggered, nativeErr := s.nativeCtrl.tryForceIDRRateLimited(time.Now(), rtcpNativeForceIDRCooldown)
			if nativeActive && nativeTriggered && s.agent != nil {
				s.agent.log.Debug(
					"native video encoder startup ForceIDR triggered by PLI",
					"codec", s.currentVideoCodec(),
				)
			} else if nativeActive && nativeErr != nil && s.agent != nil {
				s.agent.log.Debug(
					"native video encoder startup ForceIDR failed",
					"codec", s.currentVideoCodec(),
					"err", nativeErr,
				)
			}
			return
		}
		s.pendingKeyframe.Store(true)
		return
	}
	// A PLI that arrived during the settle window is served now.
	wasPending := s.pendingKeyframe.Swap(false)
	s.stopPendingKeyframeTimer()
	nowTime := time.Now()
	nativeActive, nativeTriggered, nativeErr := s.nativeCtrl.tryForceIDRRateLimited(nowTime, rtcpNativeForceIDRCooldown)
	if nativeActive {
		if nativeTriggered && s.agent != nil {
			s.agent.log.Debug(
				"native video encoder ForceIDR triggered by PLI",
				"codec", s.currentVideoCodec(),
			)
		} else if nativeErr != nil && s.agent != nil {
			s.agent.log.Debug(
				"native video encoder ForceIDR failed",
				"codec", s.currentVideoCodec(),
				"err", nativeErr,
			)
		}
	}
	now := nowTime.UnixNano()
	last := s.lastKeyframeRequest.Load()
	if now-last < int64(time.Second) || !s.lastKeyframeRequest.CompareAndSwap(last, now) {
		return
	}
	stormThreshold := rtcpPLIStormThreshold
	if nativeActive && nativeErr == nil {
		stormThreshold = rtcpNativePLIStormThreshold
	}
	s.pliMu.Lock()
	if s.pliWindowStart.IsZero() || nowTime.Sub(s.pliWindowStart) > rtcpPLIStormWindow {
		s.pliWindowStart = nowTime
		s.pliBurstCount = 1
	} else {
		s.pliBurstCount++
	}
	burstCount := s.pliBurstCount
	softwareKeyframeCooldownActive := !s.lastSoftwareKeyframeAt.IsZero() && nowTime.Sub(s.lastSoftwareKeyframeAt) < rtcpSoftwareKeyframeRestartCooldown
	backoffElapsed := s.lastPLIRecovery.IsZero() || nowTime.Sub(s.lastPLIRecovery) >= rtcpPLIStormRecoveryBackoff
	// If an earlier storm restart was suppressed during the 20s software
	// cooldown, allow the first post-cooldown storm to restart immediately
	// instead of stretching recovery by another 8s of lastPLIRecovery backoff.
	cooldownClearedRecovery := !nativeActive && !softwareKeyframeCooldownActive && s.pliSkippedDuringCooldown
	shouldRecover := burstCount >= stormThreshold && (backoffElapsed || cooldownClearedRecovery)
	stormCount := 0
	skipSoftwareRestart := false
	sinceSoftwareRestart := time.Duration(0)
	if shouldRecover {
		s.pliBurstCount = 0
		s.pliWindowStart = time.Time{}
		s.lastPLIRecovery = nowTime
		if s.lastPLIStormAt.IsZero() || nowTime.Sub(s.lastPLIStormAt) > rtcpPLIStormStepDownWindow {
			s.pliStormCount = 1
		} else {
			s.pliStormCount++
		}
		s.lastPLIStormAt = nowTime
		stormCount = s.pliStormCount
		if !nativeActive {
			// A software encoder can only emit a keyframe by restarting, and each
			// restart discards the reference frames the controller needs. When that
			// restart keeps provoking the next storm (field logs: loss 0% yet a
			// restart every ~20s on AV1), stop restarting: the controller's next
			// PLI is then served by the periodic GOP instead of tearing the stream
			// down forever, which is what produced a permanent 0 fps. The bitrate
			// step-down below still applies: lowering the keyframe burst is the
			// remedy that actually ends the loop.
			if softwareKeyframeCooldownActive {
				skipSoftwareRestart = true
				s.pliSkippedDuringCooldown = true
				sinceSoftwareRestart = nowTime.Sub(s.lastSoftwareKeyframeAt)
			} else {
				s.lastSoftwareKeyframeAt = nowTime
				s.pliSkippedDuringCooldown = false
			}
		} else {
			s.pliSkippedDuringCooldown = false
		}
	}
	s.pliMu.Unlock()

	if shouldRecover {
		baseBps := s.currentBaseBitrateBps()
		rawCurrent := s.videoBitrateScale.Load()
		current := int(rawCurrent)
		if current <= 0 {
			current = 100
		}
		effectiveBps := 0
		if baseBps > 0 {
			effectiveBps = scaledVideoBitrate(baseBps, current)
		}
		highBitrate := baseBps > 0 && effectiveBps >= rtcpPLIHighBitrateThresholdBps
		minScale := minVideoBitrateScaleForBase(baseBps)

		s.bitrateMu.Lock()
		recentLoss := !s.lastLossAt.IsZero() &&
			nowTime.Sub(s.lastLossAt) <= rtcpPLILossConfirmWindow &&
			s.lastLossPct >= rtcpPLILossConfirmMinPct
		next := current
		reason := ""
		switch {
		case highBitrate && recentLoss:
			next = max(minScale, current/2)
			reason = "halving high video bitrate scale during sustained PLI storm"
		case highBitrate && s.relayTransport.Load():
			next = max(minScale, min(current-1, current*rtcpPLIStormHighStepNum/rtcpPLIStormStepDen))
			reason = "stepping down high video bitrate scale during sustained relay PLI storm"
		case stormCount >= rtcpPLIStormStepDownThreshold:
			stepNum := rtcpPLIStormStepNum
			if highBitrate {
				stepNum = rtcpPLIStormHighStepNum
			}
			floorScale := minScale
			if !recentLoss && !s.relayTransport.Load() && baseBps > rtcpNoLossP2PPLIFloorBps {
				noLossFloor := (rtcpNoLossP2PPLIFloorBps*100 + baseBps - 1) / baseBps
				floorScale = max(floorScale, min(100, noLossFloor))
			}
			next = max(floorScale, min(current-1, current*stepNum/rtcpPLIStormStepDen))
			reason = "stepping down video bitrate scale after repeated PLI storms"
		}
		scaleChanged := false
		if next < current && (baseBps <= 0 || scaledVideoBitrate(baseBps, next) != scaledVideoBitrate(baseBps, current)) &&
			s.videoBitrateScale.CompareAndSwap(rawCurrent, uint32(next)) {
			scaleChanged = true
			s.lastBitrateChange.Store(now)
			s.highLossStreak = 0
			s.lowLossStreak = 0
			s.recordCongestionCeilingLocked(current, minScale, nowTime)
			if s.agent != nil {
				s.agent.log.Warn(
					reason,
					"codec", s.currentVideoCodec(),
					"prev_scale", current,
					"next_scale", next,
					"storm_count", stormCount,
					"loss_percent", s.lastLossPct,
					"ceiling", s.bitrateCeilingScale,
				)
			}
		}
		s.bitrateMu.Unlock()

		if skipSoftwareRestart {
			if s.agent != nil {
				s.agent.log.Warn(
					"skipping PLI storm encoder restart: software keyframe restarts keep re-triggering the storm",
					"codec", s.currentVideoCodec(),
					"burst_count", burstCount,
					"storm_count", stormCount,
					"since_last_restart", sinceSoftwareRestart.Round(time.Millisecond),
				)
			}
			// Only schedule the trailing software bitrate apply when the scale
			// actually changed from the active bitrate; firing no-op floor
			// applies burns softwareBitrateGate.last without changing bitrate.
			// Do NOT unconditionally arm keyframeRescue here, which previously
			// bypassed rtcpSoftwareKeyframeRestartCooldown (20s) into ~6s loops.
			if scaleChanged {
				s.scheduleSoftwareBitrateApply(rtcpSoftwareKeyframeRestartCooldown - sinceSoftwareRestart)
			}
			return
		}

		if s.agent != nil {
			s.agent.log.Warn(
				"sustained PLI storm received; restarting video encoder for immediate keyframe",
				"codec", s.currentVideoCodec(),
				"burst_count", burstCount,
				"storm_count", stormCount,
			)
		}
		s.requestUrgentVideoReconfigure()
		return
	}
	if wasPending && !nativeActive && s.currentVideoCodec() != "" && !softwareKeyframeCooldownActive {
		// A software encoder absorbed an earlier PLI during the settle window
		// and the controller is still requesting keyframes now that the window
		// ended; arm rescue ONLY outside rtcpSoftwareKeyframeRestartCooldown so
		// a dropped initial keyframe heals promptly without turning post-restart
		// settle PLIs into an infinite 6.2s restart loop.
		s.armKeyframeRescue()
	}
	if s.agent != nil {
		s.agent.log.Debug(
			"remote requested video keyframe",
			"codec", s.currentVideoCodec(),
			"burst_count", burstCount,
		)
	}
}
