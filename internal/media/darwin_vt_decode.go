//go:build darwin && cgo

package media

/*
#include "darwin_vt_cgo.h"
*/
import "C"

import (
	"context"
	"fmt"
	"sync"
	"time"
	"unsafe"
)

type darwinDecodedSurface struct {
	mu        sync.Mutex
	pb        C.uintptr_t
	width     int
	height    int
	format    PixelFormat
	pts       time.Duration
	ioSurface bool
}

func (s *darwinDecodedSurface) Size() (int, int) {
	if s == nil {
		return 0, 0
	}
	return s.width, s.height
}

func (s *darwinDecodedSurface) Format() PixelFormat {
	if s == nil {
		return PixelFormatUnknown
	}
	return s.format
}

func (s *darwinDecodedSurface) ColorMetadata() (fullRange, bt601 bool) {
	if s == nil {
		return false, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pb == 0 {
		return false, false
	}
	var full, matrix601 C.int
	C.deskpeer_vt_pixel_buffer_color_info(s.pb, &full, &matrix601)
	return full != 0, matrix601 != 0
}

func (s *darwinDecodedSurface) Timestamp() time.Duration {
	if s == nil {
		return 0
	}
	return s.pts
}

func (s *darwinDecodedSurface) DirtyRects() []DirtyRect { return nil }

func (s *darwinDecodedSurface) NativeHandle() uintptr {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return uintptr(s.pb)
}

func (s *darwinDecodedSurface) TextureHandle() uintptr {
	if s == nil || !s.ioSurface {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return uintptr(s.pb)
}

const maxDarwinCPUPlaneBytes = 128 << 20

func (s *darwinDecodedSurface) CPUPlanes() ([][]byte, []int, bool) {
	if s == nil {
		return nil, nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pb == 0 {
		return nil, nil, false
	}
	var pixFmt, w, h, planeCount C.int
	var needLen C.size_t
	var offsets [3]C.int
	var strides [3]C.int
	// First probe required byte length without C malloc, then copy straight
	// from the locked CVPixelBuffer into a single Go buffer (avoids a 10+ MiB
	// C malloc + GoBytes double copy on 1440p 4:4:4 readbacks).
	rc := C.deskpeer_vt_pixel_buffer_copy_planes_into(
		s.pb,
		nil,
		0,
		&pixFmt,
		&w,
		&h,
		&needLen,
		&planeCount,
		&offsets[0],
		&strides[0],
	)
	if rc < 0 || needLen == 0 || needLen > maxDarwinCPUPlaneBytes || planeCount <= 0 {
		return nil, nil, false
	}
	buf := make([]byte, int(needLen))
	rc = C.deskpeer_vt_pixel_buffer_copy_planes_into(
		s.pb,
		(*C.uint8_t)(unsafe.Pointer(&buf[0])),
		C.size_t(len(buf)),
		&pixFmt,
		&w,
		&h,
		&needLen,
		&planeCount,
		&offsets[0],
		&strides[0],
	)
	if rc != 0 || planeCount <= 0 {
		return nil, nil, false
	}
	n := int(planeCount)
	if n > 3 {
		n = 3
	}
	planes := make([][]byte, n)
	planeStrides := make([]int, n)
	for i := 0; i < n; i++ {
		start := int(offsets[i])
		end := len(buf)
		if i+1 < n {
			end = int(offsets[i+1])
		}
		if start < 0 || end < start || end > len(buf) {
			return nil, nil, false
		}
		planes[i] = buf[start:end]
		planeStrides[i] = int(strides[i])
	}
	return planes, planeStrides, true
}

func (s *darwinDecodedSurface) Release() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pb != 0 {
		C.deskpeer_vt_pixel_buffer_release(s.pb)
		s.pb = 0
	}
}

type darwinVTDecoder struct {
	mu     sync.Mutex
	handle unsafe.Pointer
	cfg    DecoderConfig
	closed bool
}

func newPlatformVideoDecoder(cfg DecoderConfig) (VideoDecoder, error) {
	if !isDarwinBackendAllowed(cfg.PreferBackend) {
		return nil, ErrNativeUnavailable
	}
	codecID, ok := vtCodecCode(cfg.Codec)
	if !ok {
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
	h := C.deskpeer_vt_decoder_create(codecID, C.int(cfg.Width), C.int(cfg.Height), chroma444, lowLat, &st)
	if h == nil {
		return nil, fmt.Errorf("%w: VideoToolbox decoder create failed (osstatus=%d)", ErrNativeUnavailable, int(st))
	}
	return &darwinVTDecoder{
		handle: h,
		cfg:    cfg,
	}, nil
}

func (d *darwinVTDecoder) Backend() string {
	return "videotoolbox"
}

func pixFmtFromC(code C.int) PixelFormat {
	switch code {
	case C.DESKPEER_PIX_BGRA:
		return PixelFormatBGRA
	case C.DESKPEER_PIX_RGBA:
		return PixelFormatRGBA
	case C.DESKPEER_PIX_Y444:
		return PixelFormatY444
	case C.DESKPEER_PIX_AYUV:
		return PixelFormatAYUV
	case C.DESKPEER_PIX_NV12:
		return PixelFormatNV12
	default:
		return PixelFormatUnknown
	}
}

func (d *darwinVTDecoder) Decode(ctx context.Context, accessUnit []byte, pts time.Duration, isKeyframe bool) ([]DecodedSurface, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if len(accessUnit) == 0 {
		return nil, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.handle == nil {
		return nil, errDecoderClosed
	}

	isKey := C.int(0)
	if isKeyframe {
		isKey = 1
	}
	var pb C.uintptr_t
	var w, h, pixFmt, st C.int
	var rc C.int
	if d.cfg.Codec == CodecAV1 {
		seqCfg, hasSeq := ParseAV1SequenceHeader(accessUnit)
		sample, hasFrame := NormalizeAV1AccessUnitForVT(accessUnit)
		if !hasSeq && !hasFrame {
			return nil, nil
		}
		var samplePtr *C.uint8_t
		var sampleLen C.size_t
		if hasFrame && len(sample) > 0 {
			samplePtr = (*C.uint8_t)(unsafe.Pointer(&sample[0]))
			sampleLen = C.size_t(len(sample))
		}
		var av1cPtr *C.uint8_t
		var av1cLen C.size_t
		var seqW, seqH, fullRange, cp, tc, mc C.int
		if hasSeq && len(seqCfg.AV1C) >= 4 {
			av1cPtr = (*C.uint8_t)(unsafe.Pointer(&seqCfg.AV1C[0]))
			av1cLen = C.size_t(len(seqCfg.AV1C))
			seqW = C.int(seqCfg.Width)
			seqH = C.int(seqCfg.Height)
			if seqCfg.FullRange {
				fullRange = 1
			}
			cp = C.int(seqCfg.ColorPrimaries)
			tc = C.int(seqCfg.TransferCharacteristics)
			mc = C.int(seqCfg.MatrixCoefficients)
		}
		rc = C.deskpeer_vt_decoder_decode_av1(
			d.handle,
			samplePtr,
			sampleLen,
			av1cPtr,
			av1cLen,
			seqW,
			seqH,
			fullRange,
			cp,
			tc,
			mc,
			C.int64_t(pts.Nanoseconds()),
			isKey,
			&pb,
			&w,
			&h,
			&pixFmt,
			&st,
		)
	} else {
		rc = C.deskpeer_vt_decoder_decode(
			d.handle,
			(*C.uint8_t)(unsafe.Pointer(&accessUnit[0])),
			C.size_t(len(accessUnit)),
			C.int64_t(pts.Nanoseconds()),
			isKey,
			&pb,
			&w,
			&h,
			&pixFmt,
			&st,
		)
	}
	if rc < 0 {
		if pb != 0 {
			C.deskpeer_vt_pixel_buffer_release(pb)
		}
		return nil, fmt.Errorf("VideoToolbox decode failed (rc=%d, osstatus=%d)", int(rc), int(st))
	}
	if rc == 0 || pb == 0 {
		return nil, nil
	}
	surf := &darwinDecodedSurface{
		pb:        pb,
		width:     int(w),
		height:    int(h),
		format:    pixFmtFromC(pixFmt),
		pts:       pts,
		ioSurface: C.deskpeer_vt_pixel_buffer_is_iosurface(pb) != 0,
	}
	return []DecodedSurface{surf}, nil
}

func (d *darwinVTDecoder) Reset() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.handle == nil {
		return errDecoderClosed
	}
	if rc := C.deskpeer_vt_decoder_reset(d.handle); rc != 0 {
		return fmt.Errorf("VideoToolbox decoder reset failed: %d", int(rc))
	}
	return nil
}

func (d *darwinVTDecoder) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	if d.handle != nil {
		C.deskpeer_vt_decoder_destroy(d.handle)
		d.handle = nil
	}
	return nil
}

func newDarwinTestSurfaceForTest(fmt PixelFormat, w, h int) *darwinDecodedSurface {
	code := C.int(C.DESKPEER_PIX_NV12)
	switch fmt {
	case PixelFormatY444:
		code = C.DESKPEER_PIX_Y444
	case PixelFormatBGRA:
		code = C.DESKPEER_PIX_BGRA
	}
	pb := C.deskpeer_vt_create_test_pixel_buffer_for_test(code, C.int(w), C.int(h))
	if pb == 0 {
		return nil
	}
	return &darwinDecodedSurface{
		pb:        pb,
		width:     w,
		height:    h,
		format:    fmt,
		ioSurface: true,
	}
}
