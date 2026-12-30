//go:build darwin && cgo

package media

/*
#cgo darwin CFLAGS: -fobjc-arc
#cgo darwin LDFLAGS: -framework VideoToolbox -framework CoreMedia -framework CoreVideo -framework CoreGraphics -framework Foundation -framework IOSurface -framework ApplicationServices
#include "darwin_vt_cgo.h"
*/
import "C"

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

func queryPlatformDisplayPixelSize(displayIndex int) (int, int, float64, bool) {
	var w, h C.int
	var scale C.double
	if C.deskpeer_vt_display_pixel_size(C.int(displayIndex), &w, &h, &scale) == 0 {
		return 0, 0, 1.0, false
	}
	return int(w), int(h), float64(scale), true
}

func isPlatformScreenLocked() bool {
	return C.deskpeer_vt_screen_is_locked() != 0
}

func vtCodecCode(codec Codec) (C.int, bool) {
	switch codec {
	case CodecH264:
		return C.DESKPEER_VT_CODEC_H264, true
	case CodecHEVC:
		return C.DESKPEER_VT_CODEC_HEVC, true
	case CodecAV1:
		return C.DESKPEER_VT_CODEC_AV1, true
	default:
		return 0, false
	}
}

func vtPixFmtCode(pf PixelFormat) (C.int, bool) {
	switch pf {
	case PixelFormatBGRA:
		return C.DESKPEER_PIX_BGRA, true
	case PixelFormatNV12:
		return C.DESKPEER_PIX_NV12, true
	case PixelFormatAYUV:
		return C.DESKPEER_PIX_AYUV, true
	case PixelFormatY444:
		return C.DESKPEER_PIX_Y444, true
	case PixelFormatRGBA:
		return C.DESKPEER_PIX_RGBA, true
	default:
		return C.DESKPEER_PIX_UNKNOWN, false
	}
}

func isDarwinBackendAllowed(prefer string) bool {
	switch prefer {
	case "", "auto", "videotoolbox":
		return true
	default:
		return false
	}
}

type darwinVTEncoder struct {
	mu           sync.Mutex
	handle       unsafe.Pointer
	cfg          EncoderConfig
	closed       bool
	forceIDR     atomic.Bool
	intraRefresh atomic.Int32
	frameCount   uint64
	ptsTracker   monotonicEncoderPTS
}

func newPlatformVideoEncoder(cfg EncoderConfig) (VideoEncoder, error) {
	if !isDarwinBackendAllowed(cfg.PreferBackend) {
		return nil, ErrNativeUnavailable
	}
	codecID, ok := vtCodecCode(cfg.Codec)
	if !ok || cfg.Codec == CodecAV1 {
		return nil, ErrNativeUnavailable
	}
	chroma444 := C.int(0)
	if cfg.Chroma444 {
		chroma444 = 1
	}
	lowLat := C.int(0)
	if cfg.LowLatency {
		lowLat = 1
	}
	var st C.int
	gopFrames := gopSizeForPeriodicIntraRefresh(cfg.FPS, cfg.IntraRefreshFrames, true)
	h := C.deskpeer_vt_encoder_create(
		codecID,
		C.int(cfg.Width),
		C.int(cfg.Height),
		C.int(cfg.FPS),
		C.int64_t(cfg.BitrateBps),
		C.int64_t(cfg.MaxBitrateBps),
		chroma444,
		lowLat,
		C.int(gopFrames),
		&st,
	)
	if h == nil {
		return nil, fmt.Errorf("%w: VideoToolbox encoder create failed (osstatus=%d)", ErrNativeUnavailable, int(st))
	}
	enc := &darwinVTEncoder{
		handle: h,
		cfg:    cfg,
	}
	enc.intraRefresh.Store(int32(cfg.IntraRefreshFrames))
	return enc, nil
}

func (e *darwinVTEncoder) Backend() string {
	return "videotoolbox"
}

func (e *darwinVTEncoder) SetBitrate(bps int64) error {
	if bps <= 0 {
		return fmt.Errorf("invalid bitrate %d", bps)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.handle == nil {
		return errEncoderClosed
	}
	maxBps := bps * 3 / 2
	if rc := C.deskpeer_vt_encoder_set_bitrate(e.handle, C.int64_t(bps), C.int64_t(maxBps)); rc != 0 {
		return fmt.Errorf("VideoToolbox SetBitrate failed: %d", int(rc))
	}
	e.cfg.BitrateBps = bps
	e.cfg.MaxBitrateBps = maxBps
	return nil
}

func (e *darwinVTEncoder) ForceIDR() error {
	e.mu.Lock()
	closed := e.closed || e.handle == nil
	e.mu.Unlock()
	if closed {
		return errEncoderClosed
	}
	e.forceIDR.Store(true)
	return nil
}

func (e *darwinVTEncoder) SetIntraRefresh(periodFrames int) error {
	if periodFrames < 0 {
		return fmt.Errorf("invalid intra-refresh period %d", periodFrames)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.handle == nil {
		return errEncoderClosed
	}
	e.intraRefresh.Store(int32(periodFrames))
	gopFrames := gopSizeForPeriodicIntraRefresh(e.cfg.FPS, periodFrames, true)
	if rc := C.deskpeer_vt_encoder_set_max_keyframe_interval(e.handle, C.int(gopFrames)); rc != 0 {
		return fmt.Errorf("VideoToolbox SetIntraRefresh failed: %d", int(rc))
	}
	return nil
}

func (e *darwinVTEncoder) Encode(ctx context.Context, frame FrameSurface) (EncodedPacket, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return EncodedPacket{}, err
		}
	}
	if frame == nil {
		return EncodedPacket{}, fmt.Errorf("nil frame surface")
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.handle == nil {
		return EncodedPacket{}, errEncoderClosed
	}

	w, h := frame.Size()
	if w <= 0 || h <= 0 {
		w, h = e.cfg.Width, e.cfg.Height
	}
	native := frame.NativeHandle()

	var p0, p1, p2 *C.uint8_t
	var s0, s1, s2 C.int
	var pixCode C.int

	if native == 0 {
		if w <= 0 || h <= 0 {
			return EncodedPacket{}, fmt.Errorf("invalid frame dimensions %dx%d", w, h)
		}
		var ok bool
		pixCode, ok = vtPixFmtCode(frame.Format())
		if !ok {
			return EncodedPacket{}, fmt.Errorf("unsupported pixel format %v", frame.Format())
		}
		planes, strides, planesOK := frame.CPUPlanes()
		if !planesOK || len(planes) == 0 || len(strides) < len(planes) || len(planes[0]) == 0 {
			return EncodedPacket{}, fmt.Errorf("frame has neither native handle nor CPU planes")
		}
		if err := validateDarwinCPUPlanes(frame.Format(), planes, strides, w, h); err != nil {
			return EncodedPacket{}, err
		}
		p0 = (*C.uint8_t)(unsafe.Pointer(&planes[0][0]))
		s0 = C.int(strides[0])
		if len(planes) > 1 && len(planes[1]) > 0 {
			p1 = (*C.uint8_t)(unsafe.Pointer(&planes[1][0]))
			s1 = C.int(strides[1])
		}
		if len(planes) > 2 && len(planes[2]) > 0 {
			p2 = (*C.uint8_t)(unsafe.Pointer(&planes[2][0]))
			s2 = C.int(strides[2])
		}
	}

	forceIDR := C.int(0)
	if e.forceIDR.Swap(false) {
		forceIDR = 1
	}
	forceLTR := C.int(0)
	period := int(e.intraRefresh.Load())
	if period > 0 && e.frameCount > 0 && (e.frameCount%uint64(period)) == 0 {
		forceLTR = 1
	}
	e.frameCount++

	normPTS := e.ptsTracker.next(frame.Timestamp(), e.cfg.FPS)
	start := time.Now()
	var outBuf *C.uint8_t
	var outLen C.size_t
	var isKey C.int
	var st C.int
	rc := C.deskpeer_vt_encoder_encode(
		e.handle,
		C.uintptr_t(native),
		pixCode,
		p0, s0,
		p1, s1,
		p2, s2,
		C.int(w),
		C.int(h),
		C.int64_t(normPTS.Nanoseconds()),
		forceIDR,
		forceLTR,
		&outBuf,
		&outLen,
		&isKey,
		&st,
	)
	if outBuf != nil {
		defer C.deskpeer_vt_free(unsafe.Pointer(outBuf))
	}
	if rc != 0 {
		return EncodedPacket{}, fmt.Errorf("VideoToolbox encode failed (rc=%d, osstatus=%d)", int(rc), int(st))
	}
	var data []byte
	if outBuf != nil && outLen > 0 {
		data = C.GoBytes(unsafe.Pointer(outBuf), C.int(outLen))
	}
	return EncodedPacket{
		Data:           data,
		PTS:            normPTS,
		IsKeyframe:     isKey != 0,
		EncodeDuration: time.Since(start),
		Release:        func() {},
	}, nil
}

func validateDarwinCPUPlanes(pf PixelFormat, planes [][]byte, strides []int, w, h int) error {
	if w <= 0 || h <= 0 {
		return fmt.Errorf("invalid frame dimensions %dx%d", w, h)
	}
	switch pf {
	case PixelFormatBGRA, PixelFormatRGBA, PixelFormatAYUV:
		rowBytes := w * 4
		if len(planes) < 1 || len(strides) < 1 || strides[0] < rowBytes {
			return fmt.Errorf("invalid stride %v for %v width %d", strides, pf, w)
		}
		if len(planes[0]) < (h-1)*strides[0]+rowBytes {
			return fmt.Errorf("plane 0 too small (%d < %d)", len(planes[0]), (h-1)*strides[0]+rowBytes)
		}
	case PixelFormatNV12:
		if len(planes) < 2 || len(strides) < 2 {
			return fmt.Errorf("NV12 requires 2 planes")
		}
		if strides[0] < w || len(planes[0]) < (h-1)*strides[0]+w {
			return fmt.Errorf("NV12 Y plane stride/length invalid")
		}
		uvH := (h + 1) / 2
		if strides[1] < w || (uvH > 0 && len(planes[1]) < (uvH-1)*strides[1]+w) {
			return fmt.Errorf("NV12 UV plane stride/length invalid")
		}
	case PixelFormatY444:
		if len(planes) < 2 || len(strides) < 2 {
			return fmt.Errorf("Y444 biplanar requires 2 planes")
		}
		if strides[0] < w || len(planes[0]) < (h-1)*strides[0]+w {
			return fmt.Errorf("Y444 Y plane stride/length invalid")
		}
		if strides[1] < w*2 || len(planes[1]) < (h-1)*strides[1]+w*2 {
			return fmt.Errorf("Y444 UV plane stride/length invalid")
		}
	default:
		return fmt.Errorf("unsupported pixel format %v", pf)
	}
	return nil
}

func (e *darwinVTEncoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	if e.handle != nil {
		C.deskpeer_vt_encoder_destroy(e.handle)
		e.handle = nil
	}
	return nil
}
