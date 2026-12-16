//go:build darwin

package agentapp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
)

type sckCVPixelBufferSurface struct {
	mu      sync.Mutex
	pb      uintptr
	width   int
	height  int
	isBGRA  bool
	pts     time.Duration
	planes  [][]byte
	strides []int
}

func (s *sckCVPixelBufferSurface) Size() (int, int) { return s.width, s.height }
func (s *sckCVPixelBufferSurface) Format() media.PixelFormat {
	if s.isBGRA {
		return media.PixelFormatBGRA
	}
	return media.PixelFormatNV12
}
func (s *sckCVPixelBufferSurface) Timestamp() time.Duration      { return s.pts }
func (s *sckCVPixelBufferSurface) DirtyRects() []media.DirtyRect { return nil }

func (s *sckCVPixelBufferSurface) NativeHandle() uintptr {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pb
}

func (s *sckCVPixelBufferSurface) CPUPlanes() ([][]byte, []int, bool) {
	if s == nil {
		return nil, nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.planes) > 0 {
		return s.planes, s.strides, true
	}
	if s.pb == 0 || s.width <= 0 || s.height <= 0 {
		return nil, nil, false
	}
	need := s.width * s.height * 4
	if !s.isBGRA {
		need = s.width * s.height * 3 / 2
	}
	buf := make([]byte, need)
	isBGRA, ok := capture.CopyCVPixelBufferPlanes(s.pb, s.width, s.height, buf)
	if !ok {
		return nil, nil, false
	}
	if isBGRA {
		s.planes = [][]byte{buf}
		s.strides = []int{s.width * 4}
	} else {
		yBytes := s.width * s.height
		s.planes = [][]byte{buf[:yBytes], buf[yBytes:]}
		s.strides = []int{s.width, s.width}
	}
	return s.planes, s.strides, true
}

func (s *sckCVPixelBufferSurface) Release() {
	if s == nil {
		return
	}
	s.mu.Lock()
	pb := s.pb
	s.pb = 0
	s.planes = nil
	s.strides = nil
	s.mu.Unlock()
	if pb != 0 {
		capture.ReleaseCVPixelBuffer(pb)
	}
}

type sckNativeCaptureSource struct {
	// mu guards entry and slotPool: SwitchToCPU runs on the encoder goroutine
	// while ReadSurface/Close run on the capture goroutine, and swapping an
	// interface value without a lock is a data race (torn interface → crash).
	mu          sync.Mutex
	entry       *cachedDarwinStream
	monitorID   int
	fps         int
	hideCursor  bool
	chroma444   bool
	zeroCopy    atomic.Bool
	slotPool    cpuFrameSlotPool
	lockMonitor darwinLockMonitor
}

func (s *sckNativeCaptureSource) SwitchToCPU() bool {
	if s == nil {
		return false
	}
	if !s.zeroCopy.Load() {
		return false
	}
	s.mu.Lock()
	entry := s.entry
	s.mu.Unlock()
	if entry == nil || entry.stream == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	w, h := entry.width, entry.height
	cpuEntry, err := openDarwinSCKEntryFn(ctx, s.monitorID, w, h, s.fps, s.hideCursor, s.chroma444, false)
	if err != nil || cpuEntry == nil || cpuEntry.stream == nil || cpuEntry.stream.FrameSize() <= 0 {
		if cpuEntry != nil && cpuEntry.stream != nil {
			_ = cpuEntry.stream.Close()
		}
		// Do not clear zeroCopy until the CPU stream actually exists: ReadSurface
		// would otherwise poll an empty CPU triple buffer forever, turning a
		// recoverable encoder fallback into a permanent 0 fps / black screen.
		return false
	}
	s.mu.Lock()
	if !s.zeroCopy.CompareAndSwap(true, false) {
		s.mu.Unlock()
		_ = cpuEntry.stream.Close()
		return false
	}
	old := s.entry
	s.entry = cpuEntry
	s.slotPool = newCPUFrameSlotPool(3, cpuEntry.stream.FrameSize())
	s.mu.Unlock()
	if old != nil && old.stream != nil {
		_ = old.stream.Close()
	}
	return true
}

type darwinZeroCopyPixelStream interface {
	ReadPixelBuffer(timeoutMs int) (pb uintptr, isBGRA bool, w, h int, got bool, err error)
}

func (s *sckNativeCaptureSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := time.Now()
	if s.lockMonitor.changed(now) {
		return nil, fmt.Errorf("%w: macOS screen lock state changed", errVideoCaptureTransient)
	}
	if s.zeroCopy.Load() {
		s.mu.Lock()
		entry := s.entry
		s.mu.Unlock()
		if entry != nil && entry.stream != nil {
			if zc, ok := entry.stream.(darwinZeroCopyPixelStream); ok {
				pb, isBGRA, pw, ph, got, err := zc.ReadPixelBuffer(int(timeoutMs))
				if err != nil {
					if !s.zeroCopy.Load() {
						// SwitchToCPU swapped the stream while this read was blocked;
						// retry on the fresh CPU triple buffer instead of failing
						// the whole capture loop.
						return s.ReadSurface(ctx, timeoutMs)
					}
					if darwinNativeScreenLockedFn() {
						return nil, fmt.Errorf("%w: %v", errVideoCaptureTransient, err)
					}
					return nil, err
				}
				if !got || pb == 0 {
					return nil, nil
				}
				w, h := entry.width, entry.height
				if pw > 0 && ph > 0 {
					w, h = pw, ph
				}
				return &sckCVPixelBufferSurface{
					pb:     pb,
					width:  w,
					height: h,
					isBGRA: isBGRA,
					pts:    time.Duration(now.UnixNano()),
				}, nil
			}
		}
	}
	s.mu.Lock()
	entry := s.entry
	if entry == nil || entry.stream == nil {
		s.mu.Unlock()
		return nil, errors.New("ScreenCaptureKit stream closed")
	}
	buf, releaseSlot := s.slotPool.acquire()
	s.mu.Unlock()
	got, err := entry.stream.ReadFrame(buf, int(timeoutMs))
	if err != nil {
		if releaseSlot != nil {
			releaseSlot()
		}
		if !s.zeroCopy.Load() && entry != s.currentEntry() {
			return s.ReadSurface(ctx, timeoutMs)
		}
		if darwinNativeScreenLockedFn() {
			return nil, fmt.Errorf("%w: %v", errVideoCaptureTransient, err)
		}
		return nil, err
	}
	if !got {
		if releaseSlot != nil {
			releaseSlot()
		}
		return nil, nil
	}
	w, h := entry.width, entry.height
	pts := time.Duration(now.UnixNano())
	if s.chroma444 {
		return &media.CPUFrameSurface{
			Width:     w,
			Height:    h,
			PixelFmt:  media.PixelFormatBGRA,
			PTS:       pts,
			Planes:    [][]byte{buf},
			Strides:   []int{w * 4},
			ReleaseFn: releaseSlot,
		}, nil
	}
	yBytes := w * h
	return &media.CPUFrameSurface{
		Width:     w,
		Height:    h,
		PixelFmt:  media.PixelFormatNV12,
		PTS:       pts,
		Planes:    [][]byte{buf[:yBytes], buf[yBytes:]},
		Strides:   []int{w, w},
		ReleaseFn: releaseSlot,
	}, nil
}

func (s *sckNativeCaptureSource) DeviceHandle() uintptr { return 0 }
func (s *sckNativeCaptureSource) Backend() string       { return "sck" }
func (s *sckNativeCaptureSource) Desktop() string       { return "" }

func (s *sckNativeCaptureSource) currentEntry() *cachedDarwinStream {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entry
}

func (s *sckNativeCaptureSource) Close() error {
	entry := s.currentEntry()
	if entry == nil || entry.stream == nil {
		return nil
	}
	return entry.stream.Close()
}

type darwinLockedFrameStream interface {
	ReadFrame(buf []byte, timeoutMs int) (bool, error)
	FrameSize() int
	Close() error
}

var (
	darwinNativeScreenLockedFn = func() bool {
		return capture.ScreenLocked() || media.IsScreenLocked()
	}
	startLockedDarwinNativeStreamFn = func(ctx context.Context, displayIndex, width, height, fps int) (darwinLockedFrameStream, int, int, error) {
		stream, err := capture.StartLockedDisplayStreamBGRA(ctx, displayIndex, width, height, fps)
		if err != nil {
			return nil, 0, 0, err
		}
		return stream, stream.Width, stream.Height, nil
	}
)

type lockedDarwinNativeCaptureSource struct {
	stream      darwinLockedFrameStream
	width       int
	height      int
	slotPool    cpuFrameSlotPool
	lockMonitor darwinLockMonitor
	isLockedFn  func() bool
}

func (s *lockedDarwinNativeCaptureSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := time.Now()
	if s.lockStateChanged(now) {
		return nil, fmt.Errorf("%w: macOS screen lock state changed", errVideoCaptureTransient)
	}
	buf, releaseSlot := s.slotPool.acquire()
	got, err := s.stream.ReadFrame(buf, int(timeoutMs))
	if err != nil {
		if releaseSlot != nil {
			releaseSlot()
		}
		return nil, fmt.Errorf("%w: %v", errVideoCaptureTransient, err)
	}
	if !got {
		if releaseSlot != nil {
			releaseSlot()
		}
		return nil, nil
	}
	return &media.CPUFrameSurface{
		Width:     s.width,
		Height:    s.height,
		PixelFmt:  media.PixelFormatBGRA,
		PTS:       time.Duration(now.UnixNano()),
		Planes:    [][]byte{buf},
		Strides:   []int{s.width * 4},
		ReleaseFn: releaseSlot,
	}, nil
}

func (s *lockedDarwinNativeCaptureSource) lockStateChanged(now time.Time) bool {
	if s.isLockedFn == nil {
		return s.lockMonitor.changed(now)
	}
	if s.lockMonitor.primed && now.Sub(s.lockMonitor.lastCheck) < 250*time.Millisecond {
		return false
	}
	locked := s.isLockedFn()
	changed := s.lockMonitor.primed && locked != s.lockMonitor.locked
	s.lockMonitor.locked = locked
	s.lockMonitor.primed = true
	s.lockMonitor.lastCheck = now
	return changed
}

func (s *lockedDarwinNativeCaptureSource) DeviceHandle() uintptr { return 0 }
func (s *lockedDarwinNativeCaptureSource) Backend() string       { return "cgdisplay" }
func (s *lockedDarwinNativeCaptureSource) Desktop() string       { return "" }
func (s *lockedDarwinNativeCaptureSource) Close() error          { return s.stream.Close() }

// IsPollingCapture marks lock-screen CGDisplayCreateImage snapshots as a
// self-paced polling source. Like Windows GDI polling, it delivers ~25-30 fps
// fresh frames and must not be padded to 60 fps with synthetic repeat frames
// (L-171/L-177); VideoToolbox would otherwise spend most of its encode budget
// on duplicate frames and delay newly captured ones.
func (s *lockedDarwinNativeCaptureSource) IsPollingCapture() bool { return true }

func openNativeVideoCaptureSource(ctx context.Context, monitor capture.Monitor, width, height, fps int, chroma444, hideCursor bool) (nativeVideoCaptureSource, error) {
	if darwinNativeScreenLockedFn() {
		freshFPS := lockedDarwinCaptureFPS(fps)
		stream, sw, sh, err := startLockedDarwinNativeStreamFn(ctx, monitor.ID, width, height, freshFPS)
		if err != nil {
			return nil, fmt.Errorf("%w: macOS locked-screen capture failed: %v", errVideoCaptureTransient, err)
		}
		frameSize := stream.FrameSize()
		if frameSize <= 0 || sw <= 0 || sh <= 0 {
			_ = stream.Close()
			return nil, fmt.Errorf("%w: macOS locked-screen capture returned empty frame", errVideoCaptureTransient)
		}
		return &lockedDarwinNativeCaptureSource{
			stream:   stream,
			width:    sw,
			height:   sh,
			slotPool: newCPUFrameSlotPool(3, frameSize),
			lockMonitor: darwinLockMonitor{
				lastCheck: time.Now(),
				locked:    true,
				primed:    true,
			},
			isLockedFn: darwinNativeScreenLockedFn,
		}, nil
	}
	if !shouldUseScreenCaptureKitStream() {
		return nil, media.ErrNativeUnavailable
	}
	if zcStream, zcErr := capture.StartDisplayStreamZeroCopy(ctx, monitor.ID, width, height, fps, hideCursor, chroma444); zcErr == nil && zcStream != nil {
		if zcStream.FrameSize() > 0 {
			src := &sckNativeCaptureSource{
				entry: &cachedDarwinStream{
					stream: zcStream,
					width:  zcStream.Width,
					height: zcStream.Height,
				},
				monitorID:  monitor.ID,
				fps:        fps,
				hideCursor: hideCursor,
				chroma444:  chroma444,
				lockMonitor: darwinLockMonitor{
					lastCheck: time.Now(),
					locked:    false,
					primed:    true,
				},
			}
			src.zeroCopy.Store(true)
			return src, nil
		}
		// Never leak a successfully opened SCK stream when falling back to the
		// CPU triple-buffer path (FrameSize<=0 means it cannot deliver frames).
		_ = zcStream.Close()
	}
	entry, err := openDarwinSCKEntry(ctx, monitor.ID, width, height, fps, hideCursor, chroma444, false)
	if err != nil {
		if darwinNativeScreenLockedFn() {
			return nil, fmt.Errorf("%w: macOS screen locked during SCK open: %v", errVideoCaptureTransient, err)
		}
		return nil, fmt.Errorf("%w: %v", media.ErrNativeUnavailable, err)
	}
	frameSize := entry.stream.FrameSize()
	if frameSize <= 0 {
		_ = entry.stream.Close()
		return nil, media.ErrNativeUnavailable
	}
	return &sckNativeCaptureSource{
		entry:      entry,
		monitorID:  monitor.ID,
		fps:        fps,
		hideCursor: hideCursor,
		chroma444:  chroma444,
		slotPool:   newCPUFrameSlotPool(3, frameSize),
		lockMonitor: darwinLockMonitor{
			lastCheck: time.Now(),
			locked:    false,
			primed:    true,
		},
	}, nil
}
