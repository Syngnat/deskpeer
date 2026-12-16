package main

import (
	"image"
	"time"
)

// gdiCapturePacer limits polling GDI BitBlt capture to the target FPS so GDI
// never spins faster than the requested video rate while delivering frame 0
// immediately with zero cold-start delay.
type gdiCapturePacer struct {
	interval time.Duration
	nextAt   time.Time
}

func newGDICapturePacer(fps int) gdiCapturePacer {
	if fps <= 0 {
		fps = 60
	}
	return gdiCapturePacer{interval: time.Second / time.Duration(fps)}
}

// waitDuration returns how long the caller should wait before capturing the
// next GDI frame at now. Frame 0 returns 0 immediately.
func (p *gdiCapturePacer) waitDuration(now time.Time) time.Duration {
	if p == nil || p.interval <= 0 || p.nextAt.IsZero() {
		return 0
	}
	if !now.Before(p.nextAt) {
		return 0
	}
	return p.nextAt.Sub(now)
}

// markCaptured advances the monotonic next-capture deadline after a frame is
// captured at now, clamping drift if capture fell behind by more than 2 frames.
func (p *gdiCapturePacer) markCaptured(now time.Time) {
	if p == nil || p.interval <= 0 {
		return
	}
	if p.nextAt.IsZero() || now.Sub(p.nextAt) > 2*p.interval {
		p.nextAt = now.Add(p.interval)
		return
	}
	p.nextAt = p.nextAt.Add(p.interval)
}

// gdiCursorDrawPos maps a virtual-screen cursor position and icon hotspot into
// monitor-local coordinates and reports whether the cursor overlaps the monitor.
func gdiCursorDrawPos(screenX, screenY, hotX, hotY int, bounds image.Rectangle) (x, y int, visible bool) {
	if bounds.Empty() {
		return 0, 0, false
	}
	// Cursor graphics can extend up to ~128px past the hotspot, so allow a
	// generous margin around bounds to keep edge-straddling cursors visible.
	const margin = 128
	x = screenX - bounds.Min.X - hotX
	y = screenY - bounds.Min.Y - hotY
	if x+margin < 0 || y+margin < 0 || x >= bounds.Dx()+margin || y >= bounds.Dy()+margin {
		return 0, 0, false
	}
	return x, y, true
}

// shouldUseWindowsGDINV12Pipe reports whether an FFmpeg software-encoder run
// whose DXGI capture was disabled should use DeskPeer's parallel GDI BitBlt ->
// NV12 raw pipe instead of FFmpeg's single-threaded gdigrab + swscale.
// Explicit DESKPEER_CAPTURE_BACKEND=gdigrab overrides continue to honor gdigrab.
func shouldUseWindowsGDINV12Pipe(allowNativeCapture, allowDXGIEnv bool, encoder string, chroma444 bool, width, height int) bool {
	if allowNativeCapture || !allowDXGIEnv {
		return false
	}
	return shouldUseWindowsDXGINV12Pipe(encoder, chroma444, width, height)
}
