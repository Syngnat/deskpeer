//go:build darwin

package agentapp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

var (
	startDarwinDisplayStream        = capture.StartDisplayStream
	startDarwinDisplayStreamFormat  = capture.StartDisplayStreamWithFormat
	startDarwinDisplayStreamOptions = capture.StartDisplayStreamWithOptions
	startDarwinDisplayStreamPlanar  = capture.StartDisplayStreamPlanarYUV420
	darwinSCKRetryDelay             = 300 * time.Millisecond
	darwinSCKRetryElapsedLimit      = 2500 * time.Millisecond
)

type darwinWarmStream interface {
	darwinFrameStream
	Close() error
}

type cachedDarwinStream struct {
	stream darwinWarmStream
	width  int
	height int
}

type sessionVideoCaptureCache struct {
	mu        sync.Mutex
	key       warmCaptureKey
	entry     *cachedDarwinStream
	lastFrame []byte
}

func (c *sessionVideoCaptureCache) getIfMatch(key warmCaptureKey) (*cachedDarwinStream, []byte) {
	if c == nil {
		return nil, nil
	}
	c.mu.Lock()
	if c.entry != nil && c.key == key {
		entry := c.entry
		seed := c.lastFrame
		c.mu.Unlock()
		return entry, seed
	}
	old := c.entry
	c.entry = nil
	c.lastFrame = nil
	c.mu.Unlock()
	if old != nil && old.stream != nil {
		_ = old.stream.Close()
	}
	return nil, nil
}

func (c *sessionVideoCaptureCache) store(key warmCaptureKey, entry *cachedDarwinStream) {
	if c == nil || entry == nil {
		return
	}
	c.mu.Lock()
	old := c.entry
	c.key = key
	c.entry = entry
	c.lastFrame = nil
	c.mu.Unlock()
	if old != nil && old != entry && old.stream != nil {
		_ = old.stream.Close()
	}
}

func (c *sessionVideoCaptureCache) saveLastFrame(entry *cachedDarwinStream, frame []byte) {
	if c == nil || entry == nil || len(frame) == 0 {
		return
	}
	c.mu.Lock()
	if c.entry == entry {
		c.lastFrame = frame
	}
	c.mu.Unlock()
}

func (c *sessionVideoCaptureCache) invalidate(target *cachedDarwinStream) {
	if c == nil {
		return
	}
	c.mu.Lock()
	var old *cachedDarwinStream
	if c.entry != nil && (target == nil || c.entry == target) {
		old = c.entry
		c.entry = nil
		c.lastFrame = nil
	}
	c.mu.Unlock()
	if old != nil && old.stream != nil {
		_ = old.stream.Close()
	}
}

func (c *sessionVideoCaptureCache) Release() {
	c.invalidate(nil)
}

func shouldUseScreenCaptureKitStream() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("DESKPEER_CAPTURE_BACKEND")), "avfoundation")
}

func sckKeepaliveInterval(encoder string, fps int) time.Duration {
	return rawPipeKeepaliveInterval(encoder, fps)
}

func shouldRetryDarwinSCKError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	lower := strings.ToLower(err.Error())
	for _, permanent := range []string{
		"timed out",
		"timeout",
		"requires macos 13",
		"requires cgo",
		"unsupported",
		"declined",
		"not permitted",
		"permission",
		"denied",
		"unauthorized",
		"not authorized",
		"tcc",
	} {
		if strings.Contains(lower, permanent) {
			return false
		}
	}
	return true
}

func openDarwinSCKEntry(ctx context.Context, monitorID, width, height, fps int, hideCursor, chroma444, bt601 bool) (*cachedDarwinStream, error) {
	return openDarwinSCKEntryWithPlanar(ctx, monitorID, width, height, fps, hideCursor, chroma444, bt601, false)
}

func openDarwinSCKEntryWithPlanar(ctx context.Context, monitorID, width, height, fps int, hideCursor, chroma444, bt601, planarYUV420 bool) (*cachedDarwinStream, error) {
	var (
		stream *capture.DisplayStream
		err    error
	)
	const maxSCKAttempts = 2
	for attempt := 0; attempt < maxSCKAttempts; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		attemptStart := time.Now()
		if chroma444 {
			stream, err = startDarwinDisplayStreamFormat(ctx, monitorID, width, height, fps, hideCursor, true)
		} else if bt601 {
			stream, err = startDarwinDisplayStreamOptions(ctx, monitorID, width, height, fps, hideCursor, false, true)
		} else if planarYUV420 {
			stream, err = startDarwinDisplayStreamPlanar(ctx, monitorID, width, height, fps, hideCursor)
		} else {
			stream, err = startDarwinDisplayStream(ctx, monitorID, width, height, fps, hideCursor)
		}
		if err == nil {
			return &cachedDarwinStream{
				stream: stream,
				width:  stream.Width,
				height: stream.Height,
			}, nil
		}
		if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		if attempt+1 >= maxSCKAttempts || !shouldRetryDarwinSCKError(err) || time.Since(attemptStart) >= darwinSCKRetryElapsedLimit {
			break
		}
		if darwinSCKRetryDelay > 0 {
			timer := time.NewTimer(darwinSCKRetryDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return nil, err
}

// openDarwinSCKEntryFn is a test seam; production always uses openDarwinSCKEntry.
// SwitchToCPU must open the CPU stream before giving up the zero-copy one, so
// tests need to observe the failure path without starting a real SCK stream.
var openDarwinSCKEntryFn = openDarwinSCKEntry

func startVideoCapture(
	ctx context.Context,
	logger *slog.Logger,
	ffmpegPath string,
	codec protocol.VideoCodec,
	encoder, speed string,
	monitor capture.Monitor,
	width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps int,
	chroma444, hideCursor, allowNativeCapture bool,
	stderr io.Writer,
) (captureProcess, string, error) {
	return startVideoCaptureWithRelayCap(ctx, logger, ffmpegPath, codec, encoder, speed, monitor, width, height, fps, relay, fileActive, scale, maxBitrateKbps, 0, chroma444, hideCursor, allowNativeCapture, stderr)
}

func startVideoCaptureWithRelayCap(
	ctx context.Context,
	logger *slog.Logger,
	ffmpegPath string,
	codec protocol.VideoCodec,
	encoder, speed string,
	monitor capture.Monitor,
	width, height, fps int,
	relay, fileActive bool,
	scale, maxBitrateKbps, relayNodeMaxKbps int,
	chroma444, hideCursor, allowNativeCapture bool,
	stderr io.Writer,
) (captureProcess, string, error) {
	cache := videoCaptureCacheFromContext(ctx)
	screenLocked := capture.ScreenLocked()
	backendEnv := os.Getenv("DESKPEER_CAPTURE_BACKEND")
	if shouldTryLockedDarwinCapture(screenLocked, backendEnv, allowNativeCapture) {
		cache.Release()
		if proc, backend, lockedErr := startDarwinLockedCapture(ctx, logger, ffmpegPath, codec, encoder, speed, monitor, width, height, fps, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps, chroma444, stderr); lockedErr == nil {
			return proc, backend, nil
		} else if logger != nil {
			logger.Warn("locked-screen display capture unavailable; trying ScreenCaptureKit", "err", lockedErr)
		}
	}
	if allowNativeCapture && shouldUseScreenCaptureKitStream() {
		inputPixFmt := darwinSCKRawPipeFormat(encoder, chroma444)
		bt601 := !chroma444 && encoder == "libvpx"
		planarYUV420 := inputPixFmt == "yuv420p"
		key := warmCaptureKey{
			monitorID:   monitor.ID,
			bounds:      monitor.Bounds,
			width:       width,
			height:      height,
			fps:         fps,
			hideCursor:  hideCursor,
			pixelFormat: inputPixFmt,
			bt601:       bt601,
		}
		entry, seedFrame := cache.getIfMatch(key)
		var err error
		if entry == nil {
			entry, err = openDarwinSCKEntryWithPlanar(ctx, monitor.ID, width, height, fps, hideCursor, chroma444, bt601, planarYUV420)
			if err == nil && cache != nil {
				cache.store(key, entry)
			}
		}
		if err == nil && entry != nil {
			args := applyEncoderSpeed(videoRawStdinArgsWithRelayCap(inputPixFmt, entry.width, entry.height, codec, encoder, width, height, fps, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps, chroma444), encoder, speed)
			keepaliveInterval := sckKeepaliveInterval(encoder, fps)
			pumpCtx, pumpCancel := context.WithCancel(ctx)
			stopFn := func() {
				pumpCancel()
				if cache == nil {
					_ = entry.stream.Close()
				}
			}
			proc, encErr := startRawPipeEncoder(pumpCtx, ffmpegPath, args, stderr, "", func(stdin io.WriteCloser) error {
				lastFrame, readErr, pumpErr := pumpDarwinFramesWithAdaptiveCadence(pumpCtx, entry.stream, keepaliveInterval, monitor.RefreshRate, fps, stdin, screenLocked, seedFrame, isSoftwareVideoEncoder(encoder))
				if readErr != nil {
					if cache != nil {
						cache.invalidate(entry)
					} else {
						_ = entry.stream.Close()
					}
				} else if cache != nil {
					cache.saveLastFrame(entry, lastFrame)
				}
				return pumpErr
			}, stopFn)
			if encErr == nil {
				return proc, "sck", nil
			}
			pumpCancel()
			if cache == nil {
				_ = entry.stream.Close()
			}
			return nil, "", encErr
		}
		if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, "", err
		}
		if logger != nil {
			logger.Warn("ScreenCaptureKit stream unavailable; falling back to avfoundation", "err", err)
		}
	} else {
		cache.Release()
	}

	args := applyEncoderSpeed(videoCaptureArgsWithRelayCap(codec, encoder, monitor, width, height, fps, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps, chroma444, hideCursor), encoder, speed)
	proc, err := startCaptureProcess(ctx, ffmpegPath, args, stderr)
	if err != nil {
		return nil, "", err
	}
	return proc, "avfoundation", nil
}
