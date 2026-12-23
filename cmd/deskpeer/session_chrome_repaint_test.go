package main

import (
	"testing"
	"time"
)

func TestShouldRepaintDirectChromeTelemetryAllowsIdleTrim(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	var st directChromeRepaintState

	// First measured FPS (critical) always repaints immediately.
	if !shouldRepaintDirectChromeTelemetry(&st, t0, true, false, false, true, 60, 14) {
		t.Fatal("initial critical telemetry must repaint immediately")
	}

	// Sub-5s updates and minor ±1-2 fps / ±1-2 ms jitter must NOT repaint so
	// MyGo's 2s Metal idle drawable trim timer can reclaim occluded drawables.
	if shouldRepaintDirectChromeTelemetry(&st, t0.Add(1*time.Second), true, false, false, false, 59, 15) {
		t.Fatal("1s minor FPS/RTT jitter must not repaint while direct display is active")
	}
	if shouldRepaintDirectChromeTelemetry(&st, t0.Add(2*time.Second), true, false, false, false, 50, 30) {
		t.Fatal("sub-5s non-critical change must wait for directChromeTelemetryMinInterval")
	}
	if shouldRepaintDirectChromeTelemetry(&st, t0.Add(6*time.Second), true, false, false, false, 58, 16) {
		t.Fatal("jitter within deadband (<3 fps and <3 ms) must not repaint even after 5s")
	}

	// Meaningful RTT shift after >= 5s repaints once and advances baseline.
	if !shouldRepaintDirectChromeTelemetry(&st, t0.Add(6*time.Second), true, false, false, false, -1, 25) {
		t.Fatal("RTT jump >= 3ms after >= 5s must repaint")
	}
	if shouldRepaintDirectChromeTelemetry(&st, t0.Add(8*time.Second), true, false, false, false, -1, 40) {
		t.Fatal("non-critical RTT jump within 5s of previous repaint must be throttled")
	}

	// Meaningful FPS shift after >= 5s from the last repaint repaints once.
	if !shouldRepaintDirectChromeTelemetry(&st, t0.Add(11*time.Second), true, false, false, false, 45, 0) {
		t.Fatal("FPS shift >= 3fps after >= 5s must repaint")
	}
}

func TestShouldRepaintDirectChromeTelemetryBypassAndFullscreenSuppression(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	var st directChromeRepaintState

	// Prime state.
	_ = shouldRepaintDirectChromeTelemetry(&st, t0, true, false, false, true, 60, 14)

	// Fullscreen with chrome collapsed: routine changes never wake hidden chrome.
	if shouldRepaintDirectChromeTelemetry(&st, t0.Add(30*time.Second), true, false, true, false, 30, 80) {
		t.Fatal("collapsed fullscreen chrome must suppress routine telemetry repaints")
	}
	// Critical stall/recovery always repaints immediately even in collapsed fullscreen.
	if !shouldRepaintDirectChromeTelemetry(&st, t0.Add(31*time.Second), true, false, true, true, 0, 0) {
		t.Fatal("critical stall transition must repaint immediately even when fullscreen chrome is collapsed")
	}

	// Diagnostics drawer open always gets 1 Hz live telemetry repaints.
	if !shouldRepaintDirectChromeTelemetry(&st, t0.Add(32*time.Second), true, true, false, false, 59, 15) {
		t.Fatal("open diagnostics drawer must bypass direct-chrome telemetry throttle")
	}

	// Non-direct (MyGo software/bitmap) path always repaints immediately.
	if !shouldRepaintDirectChromeTelemetry(&st, t0.Add(33*time.Second), false, false, false, false, 58, 16) {
		t.Fatal("non-direct presentation must bypass direct-chrome telemetry throttle")
	}
}

func TestShouldRepaintDirectChromeFirstRTTAndThrottledDriftConvergence(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	var st directChromeRepaintState

	// First FPS repaints immediately at t=0.
	if !shouldRepaintDirectChromeTelemetry(&st, t0, true, false, false, true, 60, 0) {
		t.Fatal("first FPS must repaint immediately")
	}
	// First valid RTT arriving 700ms later (marked critical by telemetryLoop)
	// must NOT be swallowed by the 5s window.
	if !shouldRepaintDirectChromeTelemetry(&st, t0.Add(700*time.Millisecond), true, false, false, true, -1, 14) {
		t.Fatal("first RTT arriving <5s after first FPS must still repaint immediately")
	}
	// RTT spikes 14ms -> 80ms at t=2s (throttled within 5s of t=0.7s).
	if shouldRepaintDirectChromeTelemetry(&st, t0.Add(2*time.Second), true, false, false, false, -1, 80) {
		t.Fatal("RTT spike within 5s of previous repaint should be throttled")
	}
	// RTT stays steady at 80ms; once the 5s window opens (t=5.8s), re-evaluating
	// against st.lastRTTMs (still 14ms) MUST repaint and converge to 80ms.
	if !shouldRepaintDirectChromeTelemetry(&st, t0.Add(5800*time.Millisecond), true, false, false, false, -1, 80) {
		t.Fatal("steady throttled RTT jump must converge once the 5s window opens")
	}
	// Once converged at 80ms, steady 80ms must NOT repaint again.
	if shouldRepaintDirectChromeTelemetry(&st, t0.Add(12*time.Second), true, false, false, false, -1, 80) {
		t.Fatal("steady RTT after convergence must not repaint")
	}
	// Same convergence for FPS drop 60 -> 30 at t=7s (throttled), staying 30 at t=11s.
	if shouldRepaintDirectChromeTelemetry(&st, t0.Add(7*time.Second), true, false, false, false, 30, 0) {
		t.Fatal("FPS drop within 5s of previous repaint should be throttled")
	}
	if !shouldRepaintDirectChromeTelemetry(&st, t0.Add(11*time.Second), true, false, false, false, 30, 0) {
		t.Fatal("steady throttled FPS drop must converge once the 5s window opens")
	}
}

func TestControllerSessionShouldRepaintDirectChromeSyncsBothBaselines(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	cs := &controllerSession{}
	cs.presenterBridge.directActive.Store(true)
	cs.hasMeasuredFPS.Store(true)
	cs.renderedFPS.Store(60)
	cs.measuredRTTMicros.Store(14_000)

	if !cs.shouldRepaintDirectChrome(t0, true, 60, 0) {
		t.Fatal("initial critical FPS repaint must succeed")
	}
	// Both FPS (60 -> 30) and RTT (14 -> 40) drift; RTT tick repaints at t+6s.
	cs.renderedFPS.Store(30)
	cs.measuredRTTMicros.Store(40_000)
	if !cs.shouldRepaintDirectChrome(t0.Add(6*time.Second), false, -1, 40) {
		t.Fatal("RTT shift at t+6s must repaint")
	}
	// Because the t+6s top-bar repaint already rendered live FPS=30, a follow-up
	// FPS tick at t+12s reporting steady 30fps must NOT trigger a redundant repaint.
	if cs.shouldRepaintDirectChrome(t0.Add(12*time.Second), false, 30, 0) {
		t.Fatal("steady FPS=30 already painted by the t+6s RTT repaint must not trigger a redundant repaint")
	}
}
