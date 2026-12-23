package main

import "time"

const (
	// directChromeTelemetryMinInterval exceeds MyGo's macOS Metal idle
	// drawable trim timer (trimAfter = 2s). Throttling routine top-bar FPS/RTT
	// repaints while Route B direct presentation owns the video viewport lets
	// MyGo trim spare 4K drawables and cached GPU textures instead of keeping
	// an occluded ~98 MB swapchain hot on 1 Hz jitter.
	directChromeTelemetryMinInterval = 5 * time.Second
	directChromeFPSDeadband          = 3
	directChromeRTTDeadbandMs        = 3
)

type directChromeRepaintState struct {
	lastRepaintAt time.Time
	lastFPS       int
	lastRTTMs     int
}

func shouldRepaintDirectChromeTelemetry(
	state *directChromeRepaintState,
	now time.Time,
	directActive bool,
	diagnosticsOpen bool,
	fullscreenCollapsed bool,
	critical bool,
	fps int,
	rttMs int,
) bool {
	if state == nil {
		return true
	}
	record := func() {
		state.lastRepaintAt = now
		if fps >= 0 {
			state.lastFPS = fps
		}
		if rttMs > 0 {
			state.lastRTTMs = rttMs
		}
	}
	if !directActive || diagnosticsOpen || critical {
		record()
		return true
	}
	if fullscreenCollapsed {
		return false
	}
	if !state.lastRepaintAt.IsZero() && now.Sub(state.lastRepaintAt) < directChromeTelemetryMinInterval {
		return false
	}
	fpsDelta := fps >= 0 && (state.lastFPS <= 0 || absInt(fps-state.lastFPS) >= directChromeFPSDeadband)
	rttDelta := rttMs > 0 && (state.lastRTTMs <= 0 || absInt(rttMs-state.lastRTTMs) >= directChromeRTTDeadbandMs)
	if !fpsDelta && !rttDelta {
		return false
	}
	record()
	return true
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (cs *controllerSession) shouldRepaintDirectChrome(now time.Time, critical bool, fps, rttMs int) bool {
	if cs == nil {
		return true
	}
	directActive := cs.directDisplayActive()
	diagOpen := cs.diagnosticsOpen.Load()
	collapsed := cs.app != nil && cs.app.fullscreenChromeCollapsed.Load()
	b := &cs.presenterBridge
	b.mu.Lock()
	defer b.mu.Unlock()
	if !shouldRepaintDirectChromeTelemetry(&b.chromeRepaint, now, directActive, diagOpen, collapsed, critical, fps, rttMs) {
		return false
	}
	// A top-bar repaint renders both live FPS and live RTT simultaneously, so
	// sync both baselines to avoid a redundant follow-up repaint when both
	// drifted during the same throttle window.
	if fps < 0 && cs.hasMeasuredFPS.Load() {
		if curFPS := int(cs.renderedFPS.Load()); curFPS >= 0 {
			b.chromeRepaint.lastFPS = curFPS
		}
	}
	if rttMs <= 0 {
		if curRTT := compactSessionRTTMillis(cs.measuredRTTMicros.Load()); curRTT > 0 {
			b.chromeRepaint.lastRTTMs = curRTT
		}
	}
	return true
}
