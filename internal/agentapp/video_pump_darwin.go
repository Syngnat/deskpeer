//go:build darwin

package agentapp

import (
	"context"
	"fmt"
	"io"
	"time"

	"syngnat.top/deskpeer/internal/capture"
)

type darwinFrameStream interface {
	ReadFrame(buf []byte, timeoutMs int) (bool, error)
	FrameSize() int
}

type darwinLockMonitor struct {
	lastCheck time.Time
	locked    bool
	primed    bool
}

func (m *darwinLockMonitor) changed(now time.Time) bool {
	if m.primed && now.Sub(m.lastCheck) < 250*time.Millisecond {
		return false
	}
	locked := capture.ScreenLocked()
	changed := m.primed && locked != m.locked
	m.locked = locked
	m.primed = true
	m.lastCheck = now
	return changed
}

// pumpDarwinFrames feeds ScreenCaptureKit or lock-screen CGDisplay frames to
// the encoder through a triple-buffered async pipe writer so multi-megabyte
// raw stdin writes never stall capture timing or lock-state polling. The lock
// monitor forces a capture rebuild when the secure session changes, because
// macOS invalidates display capture streams on lock and unlock.
func pumpDarwinFrames(ctx context.Context, stream darwinFrameStream, keepaliveInterval time.Duration, stdin io.WriteCloser, expectedLocked bool) error {
	return pumpDarwinFramesWithRefresh(ctx, stream, keepaliveInterval, 0, 0, stdin, expectedLocked)
}

func pumpDarwinFramesWithRefresh(ctx context.Context, stream darwinFrameStream, keepaliveInterval time.Duration, refreshHz, targetFPS int, stdin io.WriteCloser, expectedLocked bool) error {
	_, _, err := pumpDarwinFramesWithSeed(ctx, stream, keepaliveInterval, refreshHz, targetFPS, stdin, expectedLocked, nil)
	return err
}

// pumpDarwinFramesWithSeed pumps frames from stream into stdin and returns the
// latest captured frame bytes (for warm capture cache seeding on reattach),
// whether any error came from the capture stream itself (as opposed to FFmpeg
// stdin closing), and the terminal pump error.
func pumpDarwinFramesWithSeed(ctx context.Context, stream darwinFrameStream, keepaliveInterval time.Duration, refreshHz, targetFPS int, stdin io.WriteCloser, expectedLocked bool, seedFrame []byte) (lastFrame []byte, captureErr error, err error) {
	return pumpDarwinFramesWithAdaptiveCadence(ctx, stream, keepaliveInterval, refreshHz, targetFPS, stdin, expectedLocked, seedFrame, false)
}

func pumpDarwinFramesWithAdaptiveCadence(ctx context.Context, stream darwinFrameStream, keepaliveInterval time.Duration, refreshHz, targetFPS int, stdin io.WriteCloser, expectedLocked bool, seedFrame []byte, adaptiveCadence bool) (lastFrame []byte, captureErr error, err error) {
	if keepaliveInterval <= 0 {
		keepaliveInterval = time.Second / 60
	}
	if capture.ScreenLocked() != expectedLocked {
		cerr := fmt.Errorf("%w: macOS screen lock state changed before capture started", errVideoCaptureTransient)
		return nil, cerr, cerr
	}
	pacer := newRawFramePacerForRefresh(keepaliveInterval, refreshHz, targetFPS)
	maxReadTimeoutMs := pacer.maxReadTimeoutMs(100)
	cadence := newAdaptivePipeCadence(targetFPS, adaptiveCadence)
	lockMonitor := darwinLockMonitor{lastCheck: time.Now(), locked: expectedLocked, primed: true}

	writer := newAsyncRawPipeWriter(ctx, stream.FrameSize(), stdin)
	if len(seedFrame) == stream.FrameSize() {
		writer.seedLatest(seedFrame)
	}
	defer func() {
		_ = writer.close()
		if captureErr == nil {
			lastFrame = writer.snapshotLatest()
		}
	}()

	pendingSlot := -1
	seededPending := len(seedFrame) == stream.FrameSize()
	for ctx.Err() == nil {
		now := time.Now()
		if lockMonitor.changed(now) {
			cerr := fmt.Errorf("%w: macOS screen lock state changed", errVideoCaptureTransient)
			return nil, cerr, cerr
		}
		if pendingSlot >= 0 {
			if wait := pacer.waitUntilReady(now); wait > 0 {
				if !sleepContext(ctx, wait) {
					return nil, nil, nil
				}
			}
		} else {
			// Sleep until minReady BEFORE calling ReadFrame so refreshHz > targetFPS
			// performs at most 1 GPU->CPU readback per emitted frame.
			if !seededPending {
				if wait := pacer.waitUntilReady(now); wait > 0 {
					if !sleepContext(ctx, wait) {
						return nil, nil, nil
					}
					now = time.Now()
					if lockMonitor.changed(now) {
						cerr := fmt.Errorf("%w: macOS screen lock state changed", errVideoCaptureTransient)
						return nil, cerr, cerr
					}
				}
			}
			slot, buf, werr := writer.captureBuffer()
			if werr != nil {
				if ctx.Err() != nil {
					return nil, nil, nil
				}
				return nil, nil, werr
			}
			readTimeoutMs := pacer.readTimeoutMs(now, maxReadTimeoutMs)
			if seededPending {
				// On warm reattach, peek non-blocking first so a static desktop
				// immediately emits Frame #0 from seedFrame without waiting.
				readTimeoutMs = 0
			}
			got, rerr := stream.ReadFrame(buf, readTimeoutMs)
			if rerr != nil {
				if ctx.Err() != nil {
					return nil, nil, nil
				}
				if expectedLocked || capture.ScreenLocked() {
					cerr := fmt.Errorf("%w: %v", errVideoCaptureTransient, rerr)
					return nil, cerr, cerr
				}
				return nil, rerr, rerr
			}
			if got {
				pendingSlot = slot
				seededPending = false
			} else if seededPending {
				seededPending = false
				if _, repErr := writer.repeatLatest(); repErr != nil {
					if ctx.Err() != nil {
						return nil, nil, nil
					}
					return nil, nil, repErr
				}
				pacer.markEmittedRepeat(time.Now())
				continue
			}
		}
		emitNow := time.Now()
		if !pacer.shouldEmit(emitNow, pendingSlot >= 0) {
			continue
		}
		if pendingSlot >= 0 {
			if werr := writer.submitFresh(pendingSlot); werr != nil {
				if ctx.Err() != nil {
					return nil, nil, nil
				}
				return nil, nil, werr
			}
			pendingSlot = -1
			pacer.markEmitted(emitNow)
			if nextInterval, changed := cadence.observe(emitNow, writer.EnqueuedFrames(), writer.DroppedFrames()); changed {
				pacer.setInterval(nextInterval)
				maxReadTimeoutMs = pacer.maxReadTimeoutMs(100)
			}
			continue
		}
		lastBuf, repErr := writer.repeatLatest()
		if repErr != nil {
			if ctx.Err() != nil {
				return nil, nil, nil
			}
			return nil, nil, repErr
		}
		if lastBuf != nil {
			pacer.markEmittedRepeat(emitNow)
			if nextInterval, changed := cadence.observe(emitNow, writer.EnqueuedFrames(), writer.DroppedFrames()); changed {
				pacer.setInterval(nextInterval)
				maxReadTimeoutMs = pacer.maxReadTimeoutMs(100)
			}
		}
	}
	return nil, nil, nil
}
