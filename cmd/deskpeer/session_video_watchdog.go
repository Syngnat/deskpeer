package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// 24 frames (~200 ms at 120 fps, ~400 ms at 60 fps) absorbs 2K/4K 120fps
	// software/4:4:4 burst decode jitter without tripping a spurious P-frame
	// drop -> waitingForKeyframe -> 3-PLI FFmpeg restart (1 FPS freeze loop).
	videoIVFFrameQueueCap     = 60
	videoWatchdogTickInterval = 250 * time.Millisecond
)

var (
	videoColdStartPLIInterval     = 500 * time.Millisecond
	videoKeyframeRetryPLIInterval = 1050 * time.Millisecond
)

type queuedIVFFrame struct {
	buf        *[]byte
	isKeyframe bool
}

type videoFeedCounters struct {
	framesWritten       atomic.Int64
	firstFrameWrittenAt atomic.Int64
	waitingForKeyframe  atomic.Bool

	errMu    sync.Mutex
	stallErr error
}

func (c *videoFeedCounters) noteFrameSubmitted(now time.Time) {
	c.framesWritten.Add(1)
	c.firstFrameWrittenAt.CompareAndSwap(0, now.UnixNano())
}

func (c *videoFeedCounters) setErr(err error) {
	if err == nil {
		return
	}
	c.errMu.Lock()
	if c.stallErr == nil {
		c.stallErr = err
	}
	c.errMu.Unlock()
}

func (c *videoFeedCounters) err() error {
	c.errMu.Lock()
	defer c.errMu.Unlock()
	return c.stallErr
}

func videoPLIInterval(waitingForKeyframe bool) time.Duration {
	if waitingForKeyframe {
		return videoKeyframeRetryPLIInterval
	}
	return videoPeriodicPLIInterval
}

// enqueueIVFFrame pushes an assembled IVF frame to the bounded writer queue
// without blocking RTP ingestion. On overflow, keyframes evict stale queued
// frames so recovery stays fresh, while non-keyframes are dropped so the
// caller can reset to waiting for a keyframe.
func enqueueIVFFrame(queue chan queuedIVFFrame, frame queuedIVFFrame) (droppedNonKeyframe bool) {
	if frame.buf == nil {
		return false
	}
	select {
	case queue <- frame:
		return false
	default:
	}
	if frame.isKeyframe {
		for {
			select {
			case stale := <-queue:
				releaseIVFFrameBuf(stale.buf)
			default:
				select {
				case queue <- frame:
				default:
					releaseIVFFrameBuf(frame.buf)
				}
				return false
			}
		}
	}
	releaseIVFFrameBuf(frame.buf)
	return true
}

func drainIVFQueue(queue <-chan queuedIVFFrame) {
	for {
		select {
		case stale, ok := <-queue:
			if !ok {
				return
			}
			releaseIVFFrameBuf(stale.buf)
		default:
			return
		}
	}
}

func runVideoIVFStdinWriter(ctx context.Context, writer *ivfStreamWriter, queue <-chan queuedIVFFrame, onErr func(error)) {
	defer drainIVFQueue(queue)
	for {
		select {
		case <-ctx.Done():
			return
		case frame, ok := <-queue:
			if !ok {
				return
			}
			if err := writer.WriteEncodedFrame(frame.buf); err != nil {
				if onErr != nil {
					onErr(err)
				}
				return
			}
		}
	}
}

type videoWatchdogConfig struct {
	hardware           bool
	tickInterval       time.Duration
	startupTimeout     time.Duration
	outputTimeout      time.Duration
	pliWaitingInterval time.Duration
	pliIdleInterval    time.Duration
	firstFrameReady    func() bool
	decodedCount       func() int64
	renderedCount      func() int64
	requestPLI         func()
	cancel             context.CancelFunc
}

func videoWatchdogPLIInterval(waiting, firstReady, customWaiting bool, pliWaiting, pliIdle time.Duration) time.Duration {
	if !waiting {
		return pliIdle
	}
	if !firstReady && !customWaiting {
		return min(pliWaiting, videoColdStartPLIInterval)
	}
	return pliWaiting
}

func runVideoDecoderWatchdog(ctx context.Context, counters *videoFeedCounters, cfg videoWatchdogConfig) {
	tickInterval := cfg.tickInterval
	if tickInterval <= 0 {
		tickInterval = videoWatchdogTickInterval
	}
	startupTimeout := cfg.startupTimeout
	if startupTimeout <= 0 {
		if cfg.hardware {
			startupTimeout = videoHardwareStartupStallTimeout
		} else {
			startupTimeout = videoSoftwareStartupStallTimeout
		}
	}
	outputTimeout := cfg.outputTimeout
	if outputTimeout <= 0 {
		outputTimeout = videoDecoderStallTimeout
	}
	pliWaiting := cfg.pliWaitingInterval
	pliWaitingCustom := pliWaiting > 0
	if pliWaiting <= 0 {
		pliWaiting = videoKeyframeRetryPLIInterval
	}
	pliIdle := cfg.pliIdleInterval
	if pliIdle <= 0 {
		pliIdle = videoPeriodicPLIInterval
	}

	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	progressCount := cfg.decodedCount
	if progressCount == nil {
		progressCount = cfg.renderedCount
	}
	lastProgressCount := int64(0)
	if progressCount != nil {
		lastProgressCount = progressCount()
	}
	lastProgressAt := time.Now()
	framesWrittenAtLastProgress := counters.framesWritten.Load()
	lastPLIAt := time.Now()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			framesWritten := counters.framesWritten.Load()
			curProgress := lastProgressCount
			if progressCount != nil {
				curProgress = progressCount()
			}
			if curProgress != lastProgressCount {
				lastProgressCount = curProgress
				lastProgressAt = now
				framesWrittenAtLastProgress = framesWritten
			}
			firstReady := cfg.firstFrameReady != nil && cfg.firstFrameReady()
			sinceProgress := now.Sub(lastProgressAt)
			var sinceFirstWrite time.Duration
			if firstAt := counters.firstFrameWrittenAt.Load(); firstAt > 0 {
				sinceFirstWrite = now.Sub(time.Unix(0, firstAt))
			}

			waiting := counters.waitingForKeyframe.Load()
			needPLI := shouldRequestPeriodicPLI(waiting, firstReady, sinceProgress) ||
				(!firstReady && framesWritten > 0 && sinceFirstWrite >= videoRenderStallPLIThreshold)
			if needPLI && cfg.requestPLI != nil {
				interval := videoWatchdogPLIInterval(waiting, firstReady, pliWaitingCustom, pliWaiting, pliIdle)
				if now.Sub(lastPLIAt) >= interval {
					lastPLIAt = now
					cfg.requestPLI()
				}
			}

			if !firstReady && framesWritten >= videoDecoderStallMinFrames && sinceFirstWrite >= startupTimeout {
				if cfg.hardware {
					counters.setErr(fmt.Errorf("video hardware decoder produced no output after %d frames", framesWritten))
				} else {
					counters.setErr(fmt.Errorf("video decoder produced no output after %d frames", framesWritten))
				}
				if cfg.cancel != nil {
					cfg.cancel()
				}
				return
			}
			if firstReady && framesWritten-framesWrittenAtLastProgress >= videoDecoderStallMinFrames && sinceProgress >= outputTimeout {
				counters.setErr(errors.New("video decoder stalled without output"))
				if cfg.cancel != nil {
					cfg.cancel()
				}
				return
			}
		}
	}
}
