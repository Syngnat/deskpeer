//go:build windows

package agentapp

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

type dxgiWarmStream interface {
	ReadFrame(out []byte, timeoutMs uint32) (bool, error)
	FrameSize() int
	ProtectedContentMaskedOut() bool
	Close() error
}

type dxgiNV12WarmStream struct {
	stream       *media.D3D11CaptureStream
	planarYUV420 bool
}

func (s *dxgiNV12WarmStream) ReadFrame(out []byte, timeoutMs uint32) (bool, error) {
	if s.planarYUV420 {
		return s.stream.ReadYUV420PFrame(out, timeoutMs)
	}
	return s.stream.ReadNV12Frame(out, timeoutMs)
}

func (s *dxgiNV12WarmStream) FrameSize() int {
	return s.stream.NV12FrameSize()
}

func (s *dxgiNV12WarmStream) ProtectedContentMaskedOut() bool {
	return s.stream.ProtectedContentMaskedOut()
}

func (s *dxgiNV12WarmStream) Close() error {
	return s.stream.Close()
}

func (s *dxgiNV12WarmStream) CaptureDiagnostics() string {
	if s == nil || s.stream == nil {
		return ""
	}
	return s.stream.Diagnostics()
}

type cachedDXGIStream struct {
	stream      dxgiWarmStream
	width       int
	height      int
	pixelFormat string
	desktop     string
}

type sessionVideoCaptureCache struct {
	mu        sync.Mutex
	key       warmCaptureKey
	entry     *cachedDXGIStream
	lastFrame []byte
}

func (c *sessionVideoCaptureCache) getIfMatch(key warmCaptureKey) (*cachedDXGIStream, []byte) {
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

func (c *sessionVideoCaptureCache) store(key warmCaptureKey, entry *cachedDXGIStream) {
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

func (c *sessionVideoCaptureCache) saveLastFrame(entry *cachedDXGIStream, frame []byte) {
	if c == nil || entry == nil || len(frame) == 0 {
		return
	}
	c.mu.Lock()
	if c.entry == entry {
		c.lastFrame = frame
	}
	c.mu.Unlock()
}

func (c *sessionVideoCaptureCache) invalidate(target *cachedDXGIStream) {
	if c == nil {
		return
	}
	c.mu.Lock()
	var old *cachedDXGIStream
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

func shouldUseDXGICapture() bool {
	// DXGIDisplayStream attaches its dedicated capture thread to the active
	// input desktop (Default or Winlogon), so it works under LocalSystem as
	// well as standard user sessions, with gdigrab remaining as fallback.
	return shouldUseDXGICaptureForEnv(os.Getenv("DESKPEER_CAPTURE_BACKEND"))
}

func dxgiKeepaliveInterval(encoder string, fps int) time.Duration {
	return rawPipeKeepaliveInterval(encoder, fps)
}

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
	if allowNativeCapture && shouldUseDXGICapture() {
		var entry *cachedDXGIStream
		var seedFrame []byte
		var err error
		if pipeFmt := windowsDXGIRawPipeFormat(encoder, chroma444, width, height); pipeFmt != "bgra" {
			planar := pipeFmt == "yuv420p"
			nv12Key := warmCaptureKey{
				monitorID:   monitor.ID,
				bounds:      monitor.Bounds,
				width:       width,
				height:      height,
				fps:         fps,
				hideCursor:  hideCursor,
				pixelFormat: pipeFmt,
			}
			entry, seedFrame = cache.getIfMatch(nv12Key)
			if entry == nil {
				var d3dStream *media.D3D11CaptureStream
				d3dStream, err = media.StartD3D11CaptureStreamWithOptions(media.D3D11CaptureOptions{
					DisplayIndex: monitor.ID,
					Bounds:       monitor.Bounds,
					OutputWidth:  width,
					OutputHeight: height,
					FPS:          fps,
					HideCursor:   hideCursor,
					Chroma444:    false,
				})
				if err == nil {
					entry = &cachedDXGIStream{
						stream:      &dxgiNV12WarmStream{stream: d3dStream, planarYUV420: planar},
						width:       d3dStream.Width,
						height:      d3dStream.Height,
						pixelFormat: pipeFmt,
						desktop:     d3dStream.Desktop,
					}
					if cache != nil {
						cache.store(nv12Key, entry)
					}
				} else if !shouldFallbackFromD3D11NV12StartError(err) {
					return nil, "", fmt.Errorf("%w: %w", errVideoCaptureTransient, err)
				} else if logger != nil {
					logger.Warn("DXGI GPU NV12 capture unavailable; falling back to BGRA DXGI", "err", err)
				}
			}
		}
		if entry == nil {
			key := warmCaptureKey{
				monitorID:   monitor.ID,
				bounds:      monitor.Bounds,
				width:       monitor.Bounds.Dx(),
				height:      monitor.Bounds.Dy(),
				hideCursor:  hideCursor,
				pixelFormat: "bgra",
			}
			entry, seedFrame = cache.getIfMatch(key)
			if entry == nil {
				var stream *capture.DXGIDisplayStream
				stream, err = capture.StartDXGIDisplayStream(monitor, hideCursor)
				if err == nil {
					entry = &cachedDXGIStream{
						stream:      stream,
						width:       stream.Width,
						height:      stream.Height,
						pixelFormat: "bgra",
						desktop:     stream.Desktop,
					}
					if cache != nil {
						cache.store(key, entry)
					}
				}
			} else {
				err = nil
			}
		}
		if entry != nil {
			pixFmt := entry.pixelFormat
			if pixFmt == "" {
				pixFmt = "bgra"
			}
			backendName := "dxgi"
			switch pixFmt {
			case "yuv420p":
				backendName = "dxgi-yuv420p"
			case "nv12":
				backendName = "dxgi-nv12"
			}
			args := applyEncoderSpeed(videoRawStdinArgsWithRelayCap(pixFmt, entry.width, entry.height, codec, encoder, width, height, fps, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps, chroma444), encoder, speed)
			keepaliveInterval := dxgiKeepaliveInterval(encoder, fps)
			pumpCtx, pumpCancel := context.WithCancel(ctx)
			stopFn := func() {
				pumpCancel()
				if cache == nil {
					_ = entry.stream.Close()
				}
			}
			proc, encErr := startRawPipeEncoderWithDiag(pumpCtx, ffmpegPath, args, stderr, entry.desktop, func(stdin io.WriteCloser) error {
				lastFrame, readErr, pumpErr := pumpDXGIFramesWithAdaptiveCadence(pumpCtx, entry.stream, entry.width, entry.height, pixFmt, monitor.RefreshRate, fps, keepaliveInterval, stdin, seedFrame, isSoftwareVideoEncoder(encoder))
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
			}, stopFn, func() string {
				return nativeCaptureDiagnostics(entry.stream)
			})
			if encErr == nil {
				return proc, backendName, nil
			}
			pumpCancel()
			if cache == nil {
				_ = entry.stream.Close()
			}
			return nil, "", encErr
		}
		if !shouldFallbackFromDXGIStartError(err) {
			return nil, "", fmt.Errorf("%w: %w", errVideoCaptureTransient, err)
		}
		if logger != nil {
			logger.Warn("DXGI desktop duplication unavailable; falling back to gdigrab", "err", err)
		}
	} else if shouldUseWindowsGDINV12Pipe(allowNativeCapture, shouldUseDXGICapture(), encoder, chroma444, width, height) {
		pipeFmt := windowsDXGIRawPipeFormat(encoder, chroma444, width, height)
		planar := pipeFmt == "yuv420p"
		gdiBackend := "gdi-nv12"
		if planar {
			gdiBackend = "gdi-yuv420p"
		}
		gdiKey := warmCaptureKey{
			monitorID:   monitor.ID,
			bounds:      monitor.Bounds,
			width:       width,
			height:      height,
			hideCursor:  hideCursor,
			pixelFormat: gdiBackend,
		}
		entry, seedFrame := cache.getIfMatch(gdiKey)
		var gdiErr error
		if entry == nil {
			var gdiStream *gdiNV12WarmStream
			gdiStream, gdiErr = startGDIWarmStreamWithFormat(monitor, width, height, hideCursor, planar)
			if gdiErr == nil {
				entry = &cachedDXGIStream{
					stream:      gdiStream,
					width:       width,
					height:      height,
					pixelFormat: pipeFmt,
					desktop:     gdiStream.Desktop(),
				}
				if cache != nil {
					cache.store(gdiKey, entry)
				}
			} else if logger != nil {
				logger.Warn("GDI parallel NV12 capture unavailable; falling back to gdigrab", "err", gdiErr)
			}
		}
		if entry != nil {
			args := applyEncoderSpeed(videoRawStdinArgsWithRelayCap(entry.pixelFormat, entry.width, entry.height, codec, encoder, width, height, fps, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps, chroma444), encoder, speed)
			keepaliveInterval := dxgiKeepaliveInterval(encoder, fps)
			pumpCtx, pumpCancel := context.WithCancel(ctx)
			stopFn := func() {
				pumpCancel()
				if cache == nil {
					_ = entry.stream.Close()
				}
			}
			proc, encErr := startRawPipeEncoder(pumpCtx, ffmpegPath, args, stderr, entry.desktop, func(stdin io.WriteCloser) error {
				lastFrame, readErr, pumpErr := pumpDXGIFramesWithAdaptiveCadence(pumpCtx, entry.stream, entry.width, entry.height, entry.pixelFormat, monitor.RefreshRate, fps, keepaliveInterval, stdin, seedFrame, isSoftwareVideoEncoder(encoder))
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
				return proc, gdiBackend, nil
			}
			pumpCancel()
			if cache == nil {
				_ = entry.stream.Close()
			}
			return nil, "", encErr
		}
	} else {
		cache.Release()
	}

	args := applyEncoderSpeed(videoCaptureArgsWithRelayCap(codec, encoder, monitor, width, height, fps, relay, fileActive, scale, maxBitrateKbps, relayNodeMaxKbps, chroma444, hideCursor), encoder, speed)
	proc, err := startCaptureProcess(ctx, ffmpegPath, args, stderr)
	if err != nil {
		return nil, "", err
	}
	return proc, "gdigrab", nil
}

func pumpDXGIFrames(ctx context.Context, stream *capture.DXGIDisplayStream, refreshHz, fps int, keepaliveInterval time.Duration, stdin io.WriteCloser) error {
	_, _, err := pumpDXGIFramesWithSeed(ctx, stream, stream.Width, stream.Height, refreshHz, fps, keepaliveInterval, stdin, nil)
	return err
}

func pumpDXGIFramesWithSeed(ctx context.Context, stream dxgiWarmStream, width, height, refreshHz, fps int, keepaliveInterval time.Duration, stdin io.WriteCloser, seedFrame []byte) (lastFrame []byte, captureErr error, err error) {
	return pumpDXGIFramesWithSeedFormat(ctx, stream, width, height, "bgra", refreshHz, fps, keepaliveInterval, stdin, seedFrame)
}

func pumpDXGIFramesWithSeedFormat(ctx context.Context, stream dxgiWarmStream, width, height int, pixelFormat string, refreshHz, fps int, keepaliveInterval time.Duration, stdin io.WriteCloser, seedFrame []byte) (lastFrame []byte, captureErr error, err error) {
	return pumpDXGIFramesWithAdaptiveCadence(ctx, stream, width, height, pixelFormat, refreshHz, fps, keepaliveInterval, stdin, seedFrame, false)
}

func pumpDXGIFramesWithAdaptiveCadence(ctx context.Context, stream dxgiWarmStream, width, height int, pixelFormat string, refreshHz, fps int, keepaliveInterval time.Duration, stdin io.WriteCloser, seedFrame []byte, adaptiveCadence bool) (lastFrame []byte, captureErr error, err error) {
	frameInterval := time.Second / time.Duration(max(fps, 1))
	if keepaliveInterval <= 0 || keepaliveInterval > frameInterval {
		keepaliveInterval = frameInterval
	}
	pacer := newRawFramePacerForRefresh(keepaliveInterval, refreshHz, fps)
	maxTimeoutMs := pacer.maxReadTimeoutMs(40)
	cadence := newAdaptivePipeCadence(fps, adaptiveCadence)
	observer := rawFrameObserverFromContext(ctx)
	if pixelFormat == "nv12" || pixelFormat == "yuv420p" {
		observer = rawNV12FrameObserverFromContext(ctx)
	}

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

	if isPollingCapture(stream) {
		captureErr, err = pumpPollingWarmStreamFrames(ctx, stream, width, height, fps, observer, writer, &cadence)
		return
	}

	pendingSlot := -1
	seededPending := len(seedFrame) == stream.FrameSize()
	var wakeTracker staticFirstFrameWakeTracker
	for ctx.Err() == nil {
		if pendingSlot >= 0 {
			if wait := pacer.waitUntilReady(time.Now()); wait > 0 {
				if !sleepContext(ctx, wait) {
					return nil, nil, nil
				}
			}
		} else {
			// Sleep until minReady BEFORE calling ReadFrame so refreshHz > targetFPS
			// performs at most 1 GPU->CPU readback per emitted frame.
			if !seededPending {
				if wait := pacer.waitUntilReady(time.Now()); wait > 0 {
					if !sleepContext(ctx, wait) {
						return nil, nil, nil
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
			timeoutMs := uint32(pacer.readTimeoutMs(time.Now(), maxTimeoutMs))
			if seededPending {
				timeoutMs = 0
			}
			got, rerr := stream.ReadFrame(buf, timeoutMs)
			if rerr != nil {
				if ctx.Err() != nil {
					return nil, nil, nil
				}
				return nil, rerr, rerr
			}
			if got {
				pendingSlot = slot
				seededPending = false
			} else if seededPending {
				seededPending = false
				lastBuf, repErr := writer.repeatLatest()
				if repErr != nil {
					if ctx.Err() != nil {
						return nil, nil, nil
					}
					return nil, nil, repErr
				}
				if lastBuf != nil {
					if observer != nil {
						observer(lastBuf, width, height, stream.ProtectedContentMaskedOut())
					}
					pacer.markEmittedRepeat(time.Now())
				}
				continue
			} else if pendingSlot < 0 && !pacer.hasFrame && wakeTracker.observeEmpty(time.Now()) {
				go wakeDisplayForCaptureFn()
			}
		}
		emitNow := time.Now()
		if !pacer.shouldEmit(emitNow, pendingSlot >= 0) {
			continue
		}
		if pendingSlot >= 0 {
			if observer != nil {
				observer(writer.slots[pendingSlot], width, height, stream.ProtectedContentMaskedOut())
			}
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
				maxTimeoutMs = pacer.maxReadTimeoutMs(40)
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
			if observer != nil {
				observer(lastBuf, width, height, stream.ProtectedContentMaskedOut())
			}
			pacer.markEmittedRepeat(emitNow)
			if nextInterval, changed := cadence.observe(emitNow, writer.EnqueuedFrames(), writer.DroppedFrames()); changed {
				pacer.setInterval(nextInterval)
				maxTimeoutMs = pacer.maxReadTimeoutMs(40)
			}
		}
	}
	return nil, nil, nil
}
