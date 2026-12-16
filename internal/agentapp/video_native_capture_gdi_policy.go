package agentapp

import (
	"context"
	"image"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
)

// pollingNativeKeepaliveInterval is the low-rate safety keepalive floor used
// when a polling capture backend (Windows GDI fallback) is momentarily paused.
// While GDI delivers continuous fresh frames (~25-30 fps on 2K), emitting zero
// synthetic repeats between frames avoids head-of-line blocking fresh frames
// behind slow repeat encodes and keeps the viewer FPS readout honest.
var pollingNativeKeepaliveInterval = 250 * time.Millisecond

type pollingCaptureSource interface {
	IsPollingCapture() bool
}

func isPollingCapture(src any) bool {
	if src == nil {
		return false
	}
	p, ok := src.(pollingCaptureSource)
	return ok && p.IsPollingCapture()
}

// nativeEncoderBelowTargetFPS reports whether a sustained encode rate is low
// enough to warn about. Polling capture sources (Windows GDI fallback, macOS
// lock-screen snapshots) are self-paced below the nominal target by design and
// emit only low-rate keepalives when idle, so they must not trip the warning.
func nativeEncoderBelowTargetFPS(src any, snap protocol.HostVideoStats) bool {
	if snap.TargetFPS <= 0 || snap.EncodeFPS <= 0 || snap.EncodeFPS >= float64(snap.TargetFPS)*0.75 {
		return false
	}
	return !isPollingCapture(src)
}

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
	interval := time.Second / time.Duration(fps)
	if interval <= 0 {
		interval = time.Millisecond
	}
	return gdiCapturePacer{interval: interval}
}

func (p *gdiCapturePacer) setInterval(interval time.Duration) {
	if p == nil || interval <= 0 || p.interval == interval {
		return
	}
	p.interval = interval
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

// markCaptured advances the monotonic next-capture deadline after an instant
// capture at now. Prefer markCapturedAt(captureStart, captureEnd) so slow
// BitBlt frames never incur an extra idle sleep after capture finishes.
func (p *gdiCapturePacer) markCaptured(now time.Time) {
	p.markCapturedAt(now, now)
}

// markCapturedAt advances the next capture deadline from captureStart rather
// than captureEnd. When a slow BitBlt capture already exceeded interval (e.g.
// 35ms at 2560x1440 targeting 60fps), clamping nextAt to captureEnd starts the
// next capture immediately (0ms idle penalty) without accumulating burst credit.
func (p *gdiCapturePacer) markCapturedAt(captureStart, captureEnd time.Time) {
	if p == nil || p.interval <= 0 {
		return
	}
	if captureStart.IsZero() || captureEnd.Before(captureStart) {
		captureStart = captureEnd
	}
	var next time.Time
	if p.nextAt.IsZero() || captureStart.Sub(p.nextAt) > 2*p.interval {
		next = captureStart.Add(p.interval)
	} else {
		next = p.nextAt.Add(p.interval)
	}
	if !next.After(captureEnd) {
		p.nextAt = captureEnd
		return
	}
	p.nextAt = next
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

// pollingRawWarmStream matches dxgiWarmStream for cross-platform testing of
// slow polling raw-pipe capture (Windows gdi-nv12 / gdi-yuv420p).
type pollingRawWarmStream interface {
	ReadFrame(out []byte, timeoutMs uint32) (bool, error)
	FrameSize() int
	ProtectedContentMaskedOut() bool
}

// pumpPollingWarmStreamFrames drives a self-blocking polling capture stream
// (e.g. Windows GDI BitBlt -> NV12/YUV420P) into asyncRawPipeWriter without
// rawFramePacer's pre-read waitUntilReady() idle sleep. Fast hosts stay capped
// at target FPS via gdiCapturePacer, while slow 2K/4K BitBlt captures start
// their next frame with 0ms idle penalty.
func pumpPollingWarmStreamFrames(
	ctx context.Context,
	stream pollingRawWarmStream,
	width, height, fps int,
	observer rawFrameObserver,
	writer *asyncRawPipeWriter,
	cadence *adaptivePipeCadence,
) (captureErr error, err error) {
	pacer := newGDICapturePacer(fps)
	for ctx.Err() == nil {
		if wait := pacer.waitDuration(time.Now()); wait > 0 {
			if !sleepContext(ctx, wait) {
				return nil, nil
			}
		}
		slot, buf, werr := writer.captureBuffer()
		if werr != nil {
			if ctx.Err() != nil {
				return nil, nil
			}
			return nil, werr
		}
		capStart := time.Now()
		got, rerr := stream.ReadFrame(buf, 0)
		if rerr != nil {
			if ctx.Err() != nil {
				return nil, nil
			}
			return rerr, rerr
		}
		if !got {
			if !sleepContext(ctx, 2*time.Millisecond) {
				return nil, nil
			}
			continue
		}
		emitNow := time.Now()
		pacer.markCapturedAt(capStart, emitNow)
		if observer != nil {
			observer(writer.slots[slot], width, height, stream.ProtectedContentMaskedOut())
		}
		if werr := writer.submitFresh(slot); werr != nil {
			if ctx.Err() != nil {
				return nil, nil
			}
			return nil, werr
		}
		if cadence != nil {
			if nextInterval, changed := cadence.observe(emitNow, writer.EnqueuedFrames(), writer.DroppedFrames()); changed {
				pacer.setInterval(nextInterval)
			}
		}
	}
	return nil, nil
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
