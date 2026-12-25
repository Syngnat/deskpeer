//go:build windows

package agentapp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/media"
)

type d3d11NativeCaptureSource struct {
	mu            sync.Mutex
	monitor       capture.Monitor
	dstW          int
	dstH          int
	hideCur       bool
	chroma444     bool
	preferBGRA444 atomic.Bool
	stream        *media.D3D11CaptureStream
	cpuSrc        *dxgiScaledNativeSource
	switched      atomic.Bool
}

func (s *d3d11NativeCaptureSource) SetPreferBGRA444(prefer bool) {
	if s == nil {
		return
	}
	s.preferBGRA444.Store(prefer)
	s.mu.Lock()
	cpu := s.cpuSrc
	s.mu.Unlock()
	if cpu != nil {
		cpu.SetPreferBGRA444(prefer)
	}
}

func (s *d3d11NativeCaptureSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	s.mu.Lock()
	cpu := s.cpuSrc
	stream := s.stream
	s.mu.Unlock()
	if cpu != nil {
		return cpu.ReadSurface(ctx, timeoutMs)
	}
	if stream == nil {
		return nil, errors.New("D3D11 capture stream closed")
	}
	surf, err := stream.ReadSurface(ctx, timeoutMs)
	if err != nil {
		if s.switched.Load() {
			return s.ReadSurface(ctx, timeoutMs)
		}
		if errors.Is(err, media.ErrScreenLocked) {
			return nil, fmt.Errorf("%w: %w", errVideoCaptureTransient, err)
		}
		if errors.Is(err, media.ErrNativeUnavailable) {
			if !strings.Contains(err.Error(), "unsupported DXGI desktop pixel format") && s.SwitchToCPU() {
				return s.ReadSurface(ctx, timeoutMs)
			}
			return nil, err
		}
		return nil, err
	}
	return surf, nil
}

func (s *d3d11NativeCaptureSource) SetHideCursor(hide bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.hideCur = hide
	stream := s.stream
	cpu := s.cpuSrc
	s.mu.Unlock()
	if stream != nil {
		stream.SetHideCursor(hide)
	}
	if cpu != nil {
		cpu.SetHideCursor(hide)
	}
}

func (s *d3d11NativeCaptureSource) SwitchToCPU() bool {
	if !s.switched.CompareAndSwap(false, true) {
		return false
	}
	s.mu.Lock()
	hideCur := s.hideCur
	s.mu.Unlock()
	dxgi, err := capture.StartDXGIDisplayStream(s.monitor, hideCur)
	if err != nil {
		return false
	}
	slotBytes := s.dstW * s.dstH * 3 / 2
	if s.chroma444 {
		slotBytes = s.dstW * s.dstH * 4
	}
	cpu := &dxgiScaledNativeSource{
		stream:        dxgi,
		dstW:          s.dstW,
		dstH:          s.dstH,
		chroma444:     s.chroma444,
		preferBGRA444: s.preferBGRA444.Load(),
		srcBuf:        make([]byte, dxgi.FrameSize()),
		slotPool:      newCPUFrameSlotPool(4, slotBytes),
	}
	s.mu.Lock()
	old := s.stream
	s.stream = nil
	s.cpuSrc = cpu
	s.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return true
}

func (s *d3d11NativeCaptureSource) DeviceHandle() uintptr {
	s.mu.Lock()
	stream := s.stream
	s.mu.Unlock()
	if stream != nil {
		return stream.DeviceHandle()
	}
	return 0
}

func (s *d3d11NativeCaptureSource) ProtectedContentMaskedOut() bool {
	s.mu.Lock()
	cpu := s.cpuSrc
	stream := s.stream
	s.mu.Unlock()
	if cpu != nil {
		return cpu.ProtectedContentMaskedOut()
	}
	if stream != nil {
		return stream.ProtectedContentMaskedOut()
	}
	return false
}

func (s *d3d11NativeCaptureSource) SampleFrameMostlyBlack(ctx context.Context) (bool, bool) {
	s.mu.Lock()
	cpu := s.cpuSrc
	stream := s.stream
	s.mu.Unlock()
	if cpu != nil {
		return cpu.SampleFrameMostlyBlack(ctx)
	}
	if stream != nil {
		return stream.SampleLastFrameMostlyBlack(ctx)
	}
	return false, false
}

func (s *d3d11NativeCaptureSource) Backend() string { return "dxgi" }
func (s *d3d11NativeCaptureSource) CaptureMode() string {
	s.mu.Lock()
	cpu := s.cpuSrc
	stream := s.stream
	s.mu.Unlock()
	if cpu != nil {
		return "dxgi-cpu"
	}
	if stream != nil {
		return "dxgi-d3d11-zerocopy"
	}
	return "dxgi"
}
func (s *d3d11NativeCaptureSource) CaptureDiagnostics() string {
	s.mu.Lock()
	stream := s.stream
	s.mu.Unlock()
	if stream != nil {
		return stream.Diagnostics()
	}
	return ""
}
func (s *d3d11NativeCaptureSource) Desktop() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cpuSrc != nil {
		return s.cpuSrc.Desktop()
	}
	if s.stream != nil {
		return s.stream.Desktop
	}
	return ""
}
func (s *d3d11NativeCaptureSource) Close() error {
	s.mu.Lock()
	stream := s.stream
	cpu := s.cpuSrc
	s.stream = nil
	s.cpuSrc = nil
	s.mu.Unlock()
	if cpu != nil {
		return cpu.Close()
	}
	if stream != nil {
		return stream.Close()
	}
	return nil
}

type dxgiScaledNativeSource struct {
	stream        *capture.DXGIDisplayStream
	dstW          int
	dstH          int
	chroma444     bool
	preferBGRA444 bool
	srcBuf        []byte
	slotPool      cpuFrameSlotPool
	hasSrcFrame   bool
	mu            sync.Mutex
}

func (s *dxgiScaledNativeSource) SetPreferBGRA444(prefer bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.preferBGRA444 = prefer
	s.mu.Unlock()
}

func (s *dxgiScaledNativeSource) SetHideCursor(hide bool) {
	if s == nil || s.stream == nil {
		return
	}
	s.stream.SetHideCursor(hide)
}

func (s *dxgiScaledNativeSource) ReadSurface(ctx context.Context, timeoutMs uint32) (media.FrameSurface, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	preferBGRA := s.chroma444 && s.preferBGRA444
	if preferBGRA && s.stream.Width == s.dstW && s.stream.Height == s.dstH {
		outBuf, releaseSlot := s.slotPool.acquire()
		got, err := s.stream.ReadFrame(outBuf, timeoutMs)
		if err != nil {
			s.mu.Unlock()
			if releaseSlot != nil {
				releaseSlot()
			}
			if errors.Is(err, capture.ErrDXGIAccessLost) {
				return nil, fmt.Errorf("%w: %w", errVideoCaptureTransient, err)
			}
			if strings.Contains(err.Error(), "unsupported DXGI desktop pixel format") {
				return nil, fmt.Errorf("%w: %v", media.ErrNativeUnavailable, err)
			}
			return nil, err
		}
		if !got {
			s.mu.Unlock()
			if releaseSlot != nil {
				releaseSlot()
			}
			return nil, nil
		}
		copy(s.srcBuf, outBuf)
		s.hasSrcFrame = true
		s.mu.Unlock()
		return &media.CPUFrameSurface{
			Width:     s.dstW,
			Height:    s.dstH,
			PixelFmt:  media.PixelFormatBGRA,
			PTS:       time.Duration(time.Now().UnixNano()),
			Planes:    [][]byte{outBuf},
			Strides:   []int{s.dstW * 4},
			ReleaseFn: releaseSlot,
		}, nil
	}

	got, err := s.stream.ReadFrame(s.srcBuf, timeoutMs)
	if err != nil {
		s.mu.Unlock()
		if errors.Is(err, capture.ErrDXGIAccessLost) {
			return nil, fmt.Errorf("%w: %w", errVideoCaptureTransient, err)
		}
		if strings.Contains(err.Error(), "unsupported DXGI desktop pixel format") {
			return nil, fmt.Errorf("%w: %v", media.ErrNativeUnavailable, err)
		}
		return nil, err
	}
	if !got {
		s.mu.Unlock()
		return nil, nil
	}
	s.hasSrcFrame = true
	outBuf, releaseSlot := s.slotPool.acquire()
	pts := time.Duration(time.Now().UnixNano())
	if s.chroma444 {
		if preferBGRA {
			scaleBGRAScaled(s.srcBuf, s.stream.Width, s.stream.Height, outBuf, s.dstW, s.dstH)
			s.mu.Unlock()
			return &media.CPUFrameSurface{
				Width:     s.dstW,
				Height:    s.dstH,
				PixelFmt:  media.PixelFormatBGRA,
				PTS:       pts,
				Planes:    [][]byte{outBuf},
				Strides:   []int{s.dstW * 4},
				ReleaseFn: releaseSlot,
			}, nil
		}
		bgraToAYUVScaled(s.srcBuf, s.stream.Width, s.stream.Height, outBuf, s.dstW, s.dstH)
		s.mu.Unlock()
		return &media.CPUFrameSurface{
			Width:     s.dstW,
			Height:    s.dstH,
			PixelFmt:  media.PixelFormatAYUV,
			PTS:       pts,
			Planes:    [][]byte{outBuf},
			Strides:   []int{s.dstW * 4},
			ReleaseFn: releaseSlot,
		}, nil
	}
	bgraToNV12Scaled(s.srcBuf, s.stream.Width, s.stream.Height, outBuf, s.dstW, s.dstH)
	s.mu.Unlock()
	yBytes := s.dstW * s.dstH
	return &media.CPUFrameSurface{
		Width:     s.dstW,
		Height:    s.dstH,
		PixelFmt:  media.PixelFormatNV12,
		PTS:       pts,
		Planes:    [][]byte{outBuf[:yBytes], outBuf[yBytes:]},
		Strides:   []int{s.dstW, s.dstW},
		ReleaseFn: releaseSlot,
	}, nil
}

func (s *dxgiScaledNativeSource) ProtectedContentMaskedOut() bool {
	if s == nil || s.stream == nil {
		return false
	}
	return s.stream.ProtectedContentMaskedOut()
}

func (s *dxgiScaledNativeSource) SampleFrameMostlyBlack(_ context.Context) (bool, bool) {
	if s == nil || s.stream == nil {
		return false, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasSrcFrame {
		return false, false
	}
	return capture.IsBGRAFrameMostlyBlack(s.srcBuf, s.stream.Width, s.stream.Height), true
}

func (s *dxgiScaledNativeSource) DeviceHandle() uintptr { return 0 }
func (s *dxgiScaledNativeSource) Backend() string       { return "dxgi" }
func (s *dxgiScaledNativeSource) CaptureMode() string   { return "dxgi-cpu" }
func (s *dxgiScaledNativeSource) Desktop() string       { return s.stream.Desktop }
func (s *dxgiScaledNativeSource) Close() error          { return s.stream.Close() }

func openNativeVideoCaptureSource(_ context.Context, monitor capture.Monitor, width, height, fps int, chroma444, hideCursor bool) (nativeVideoCaptureSource, error) {
	if !shouldUseDXGICapture() {
		return nil, media.ErrNativeUnavailable
	}
	stream, err := media.StartD3D11CaptureStreamWithOptions(media.D3D11CaptureOptions{
		DisplayIndex: monitor.ID,
		Bounds:       monitor.Bounds,
		OutputWidth:  width,
		OutputHeight: height,
		FPS:          fps,
		HideCursor:   hideCursor,
		Chroma444:    chroma444,
	})
	if err == nil {
		if stream.Width == width && stream.Height == height {
			return &d3d11NativeCaptureSource{
				monitor:   monitor,
				dstW:      width,
				dstH:      height,
				hideCur:   hideCursor,
				chroma444: chroma444,
				stream:    stream,
			}, nil
		}
		_ = stream.Close()
	} else if errors.Is(err, media.ErrScreenLocked) || !shouldFallbackFromDXGIStartError(err) {
		return nil, fmt.Errorf("%w: %w", errVideoCaptureTransient, err)
	}
	dxgi, err := capture.StartDXGIDisplayStream(monitor, hideCursor)
	if err != nil {
		if !shouldFallbackFromDXGIStartError(err) {
			return nil, fmt.Errorf("%w: %w", errVideoCaptureTransient, err)
		}
		return nil, fmt.Errorf("%w: %v", media.ErrNativeUnavailable, err)
	}
	slotBytes := width * height * 3 / 2
	if chroma444 {
		slotBytes = width * height * 4
	}
	return &dxgiScaledNativeSource{
		stream:    dxgi,
		dstW:      width,
		dstH:      height,
		chroma444: chroma444,
		srcBuf:    make([]byte, dxgi.FrameSize()),
		slotPool:  newCPUFrameSlotPool(4, slotBytes),
	}, nil
}
