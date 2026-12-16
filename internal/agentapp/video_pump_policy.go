package agentapp

import (
	"context"
	"strings"
	"time"
)

// shouldUseDXGICaptureForEnv decides whether Windows DXGI Desktop Duplication
// should be attempted first (for both user-mode and LocalSystem service agents)
// unless DESKPEER_CAPTURE_BACKEND explicitly forces "gdigrab".
func shouldUseDXGICaptureForEnv(backendEnv string) bool {
	return !strings.EqualFold(strings.TrimSpace(backendEnv), "gdigrab")
}

// encoderRateControlUsesWallclock reports whether the encoder's rate control
// follows real frame timestamps when fed from an event-driven external stream
// (such as Linux Wayland PipeWire yuv4mpegpipe) where the agent does not run
// its own raw-pipe frame pacer.
func encoderRateControlUsesWallclock(encoder string) bool {
	switch encoder {
	case "libvpx", "libvpx-vp9":
		return true
	default:
		return false
	}
}

// rawPipeKeepaliveInterval is the longest gap between two frames written to
// the encoder's raw stdin pipe. All raw-pipe encoders (SVT-AV1, hardware AV1,
// libvpx-vp9, and libvpx) now receive a steady nominal frame cadence so
// ScreenCaptureKit and DXGI (which only deliver frames on screen damage) never
// cause the remote FPS counter to collapse to 2 fps on idle screens or jump
// wildly between 5 and 60 fps. Repeated static frames encode to tiny skip
// frames (~30–100 bytes on VP9 with -static-thresh 1) while refining sharp text.
func rawPipeKeepaliveInterval(_ string, fps int) time.Duration {
	if fps <= 0 {
		fps = 60
	}
	return time.Second / time.Duration(fps)
}

// keepaliveDue reports whether the last frame must be repeated now. A small
// slack absorbs timer jitter so frame-interval keepalives do not slip a whole
// interval when the wake-up lands a few microseconds early.
func keepaliveDue(lastWrite time.Time, interval time.Duration, now time.Time) bool {
	slack := min(2*time.Millisecond, interval/8)
	return now.Sub(lastWrite) >= interval-slack
}

// rawFramePacer schedules steady nominal-FPS frame emission on top of
// damage-driven native capture streams (macOS ScreenCaptureKit and Windows
// DXGI) without cumulative timer drift or ReadFrame/sleep double-waits.
type rawFramePacer struct {
	interval      time.Duration
	nextTick      time.Time
	lastEmitAt    time.Time
	hasFrame      bool
	lastWasRepeat bool
	tightMinReady bool
}

func newRawFramePacer(interval time.Duration) *rawFramePacer {
	if interval <= 0 {
		interval = time.Second / 60
	}
	return &rawFramePacer{interval: interval}
}

// newRawFramePacerForRefresh tightens minReadyAt when capturing a higher-Hz
// display (e.g. 120/144 Hz) at a lower target FPS (e.g. 60 fps) so VSync
// decimation stays phase-aligned instead of locking 3.3ms early.
func newRawFramePacerForRefresh(interval time.Duration, refreshHz, targetFPS int) *rawFramePacer {
	p := newRawFramePacer(interval)
	if refreshHz > 0 && targetFPS > 0 && refreshHz > targetFPS {
		p.tightMinReady = true
	}
	return p
}

func (p *rawFramePacer) minReadyAt() time.Time {
	if p.tightMinReady {
		return p.nextTick.Add(-min(2*time.Millisecond, p.interval/8))
	}
	return p.nextTick.Add(-p.interval * 3 / 10)
}

// repeatGrace defers keepalive duplicate emission slightly past nextTick while
// active fresh frames are flowing (e.g. +3 ms -> 19.67 ms at 60 fps) so 59.94/60 Hz
// VSync jitter and 125 Hz mouse-move DXGI wakes never trigger premature DUPs
// right before the real DWM present.
func (p *rawFramePacer) repeatGrace() time.Duration {
	return min(3*time.Millisecond, p.interval/4)
}

func (p *rawFramePacer) repeatDeadline() time.Time {
	if !p.hasFrame {
		return time.Time{}
	}
	if p.lastWasRepeat {
		return p.nextTick
	}
	return p.nextTick.Add(p.repeatGrace())
}

// maxReadTimeoutMs rounds the capture wait ceiling UP past interval + repeatGrace
// so AcquireNextFrame / SCK waits never truncate 16.67 ms to 16 ms and wake up
// 0.5–0.7 ms ahead of every 60 Hz VSync.
func (p *rawFramePacer) maxReadTimeoutMs(capMs int) int {
	if capMs <= 0 {
		capMs = 40
	}
	need := int((p.interval+p.repeatGrace()+time.Millisecond-1)/time.Millisecond) + 1
	return min(capMs, max(8, need))
}

// freshReadyAt returns the earliest wall-clock time a fresh frame may be
// emitted: on or after minReadyAt(), and always spaced at least interval/2
// after the previous emission so post-repeat fresh frames never burst at <3ms.
func (p *rawFramePacer) freshReadyAt() time.Time {
	ready := p.minReadyAt()
	if !p.lastEmitAt.IsZero() {
		minGap := p.lastEmitAt.Add(p.interval / 2)
		if minGap.After(ready) {
			ready = minGap
		}
	}
	return ready
}

// waitUntilReady returns how long the capture loop should sleep before calling
// ReadFrame / emitting the next fresh frame (0 when ready now or before Frame #0).
func (p *rawFramePacer) waitUntilReady(now time.Time) time.Duration {
	if !p.hasFrame {
		return 0
	}
	rem := p.freshReadyAt().Sub(now)
	if rem <= 0 {
		return 0
	}
	return rem
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// readTimeoutMs returns how long the capture backend should wait for a new
// damaged frame before waking up to emit the scheduled keepalive frame.
func (p *rawFramePacer) readTimeoutMs(now time.Time, maxTimeoutMs int) int {
	if maxTimeoutMs <= 0 {
		maxTimeoutMs = 33
	}
	if !p.hasFrame {
		return maxTimeoutMs
	}
	rem := p.repeatDeadline().Sub(now)
	if rem <= 0 {
		return 0
	}
	ms := int((rem + time.Millisecond - 1) / time.Millisecond)
	if ms < 1 {
		ms = 1
	}
	if ms > maxTimeoutMs {
		ms = maxTimeoutMs
	}
	return ms
}

// shouldEmit reports whether a frame should be written to the encoder now.
// Fresh damaged frames wait until freshReadyAt() (next phase slot minReadyAt
// and at least interval/2 after the previous emission), eliminating both
// 120/144 Hz over-feeding and post-repeat sub-target bimodal bursts (e.g.
// 45 Hz content targeting 60 fps). Static duplicate keepalives wait until
// nextTick + repeatGrace during active motion to eliminate 59.94/60 Hz
// pre-VSync DUP resonance, and hold a steady nominal cadence once in idle.
func (p *rawFramePacer) shouldEmit(now time.Time, gotNewFrame bool) bool {
	if !p.hasFrame {
		return gotNewFrame
	}
	if gotNewFrame {
		return !now.Before(p.freshReadyAt())
	}
	if p.lastWasRepeat {
		slack := min(time.Millisecond, p.interval/8)
		return !now.Before(p.nextTick.Add(-slack))
	}
	return !now.Before(p.repeatDeadline())
}

// markEmitted advances the monotonic deadline after emitting a fresh frame.
func (p *rawFramePacer) markEmitted(now time.Time) {
	p.markEmittedFrame(now, false)
}

// markEmittedRepeat advances the monotonic deadline after repeating the last
// frame.
func (p *rawFramePacer) markEmittedRepeat(now time.Time) {
	p.markEmittedFrame(now, true)
}

func (p *rawFramePacer) markEmittedFrame(now time.Time, isRepeat bool) {
	p.lastEmitAt = now
	if !p.hasFrame {
		p.hasFrame = true
		p.nextTick = now.Add(p.interval)
		p.lastWasRepeat = isRepeat
		return
	}
	if now.Sub(p.nextTick) > 2*p.interval {
		p.nextTick = now.Add(p.interval)
	} else {
		p.nextTick = p.nextTick.Add(p.interval)
	}
	p.lastWasRepeat = isRepeat
}

// setInterval updates the target emission interval in place (used by
// adaptivePipeCadence to eliminate irregular raw-pipe frame drops without
// restarting FFmpeg). Preserves monotonic scheduling from lastEmitAt.
func (p *rawFramePacer) setInterval(interval time.Duration) {
	if p == nil || interval <= 0 || p.interval == interval {
		return
	}
	p.interval = interval
	if p.hasFrame && !p.lastEmitAt.IsZero() {
		p.nextTick = p.lastEmitAt.Add(interval)
	}
}

const (
	adaptivePipeCadenceWindow      = time.Second
	adaptivePipeCadenceMinSamples  = 10
	adaptivePipeCadenceMinDrops    = 4
	adaptivePipeCadenceDropPct     = 8
	adaptivePipeCadenceDownWindows = 2
	adaptivePipeCadenceUpWindows   = 3
	adaptivePipeCadenceStepFPS     = 5
	adaptivePipeCadenceFloorFPS    = 30
)

// adaptivePipeCadence observes asyncRawPipeWriter drop ratios over 1-second
// windows and smoothly converges the raw capture pacer down toward the
// sustainable software-encoder drain rate (and back up once clean) without
// restarting FFmpeg. Eliminates 30%+ irregular pipeDrop judder during high-FPS
// scrolling on CPU software encoders (L-165).
type adaptivePipeCadence struct {
	enabled        bool
	targetFPS      int
	minFPS         int
	currentFPS     int
	windowStart    time.Time
	windowEnqueued uint64
	windowDropped  uint64
	highDropStreak int
	cleanStreak    int
}

func newAdaptivePipeCadence(targetFPS int, enabled bool) adaptivePipeCadence {
	if targetFPS <= adaptivePipeCadenceFloorFPS || !enabled {
		return adaptivePipeCadence{targetFPS: targetFPS, currentFPS: targetFPS}
	}
	return adaptivePipeCadence{
		enabled:    true,
		targetFPS:  targetFPS,
		minFPS:     adaptivePipeCadenceFloorFPS,
		currentFPS: targetFPS,
	}
}

// observe records the cumulative enqueued/dropped counts from asyncRawPipeWriter
// and returns (newInterval, true) whenever the capture cadence should step.
func (c *adaptivePipeCadence) observe(now time.Time, enqueued, dropped uint64) (time.Duration, bool) {
	if c == nil || !c.enabled || c.targetFPS <= c.minFPS {
		return 0, false
	}
	if c.windowStart.IsZero() {
		c.windowStart = now
		c.windowEnqueued = enqueued
		c.windowDropped = dropped
		return 0, false
	}
	elapsed := now.Sub(c.windowStart)
	if elapsed < adaptivePipeCadenceWindow {
		return 0, false
	}
	dEnq := uint64(0)
	if enqueued >= c.windowEnqueued {
		dEnq = enqueued - c.windowEnqueued
	}
	dDrop := uint64(0)
	if dropped >= c.windowDropped {
		dDrop = dropped - c.windowDropped
	}
	c.windowStart = now
	c.windowEnqueued = enqueued
	c.windowDropped = dropped
	if dEnq < adaptivePipeCadenceMinSamples {
		return 0, false
	}
	if dDrop >= adaptivePipeCadenceMinDrops && dDrop*100 >= dEnq*adaptivePipeCadenceDropPct {
		c.cleanStreak = 0
		c.highDropStreak++
		if c.highDropStreak < adaptivePipeCadenceDownWindows {
			return 0, false
		}
		c.highDropStreak = 0
		drained := uint64(0)
		if dEnq > dDrop {
			drained = dEnq - dDrop
		}
		drainFPS := int(float64(drained) / elapsed.Seconds())
		// Leave ~2 fps headroom and align to 5 fps steps so the pipe drains cleanly.
		target := ((drainFPS - 2) / adaptivePipeCadenceStepFPS) * adaptivePipeCadenceStepFPS
		if target > c.currentFPS-adaptivePipeCadenceStepFPS {
			target = c.currentFPS - adaptivePipeCadenceStepFPS
		}
		if target < c.minFPS {
			target = c.minFPS
		}
		if target < c.currentFPS {
			c.currentFPS = target
			return time.Second / time.Duration(c.currentFPS), true
		}
		return 0, false
	}
	if dDrop == 0 {
		c.highDropStreak = 0
		if c.currentFPS < c.targetFPS {
			c.cleanStreak++
			if c.cleanStreak >= adaptivePipeCadenceUpWindows {
				c.cleanStreak = 0
				c.currentFPS = min(c.targetFPS, c.currentFPS+adaptivePipeCadenceStepFPS)
				return time.Second / time.Duration(c.currentFPS), true
			}
		}
		return 0, false
	}
	c.highDropStreak = 0
	c.cleanStreak = 0
	return 0, false
}
