//go:build darwin && cgo

package capture

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework CoreGraphics -framework CoreFoundation -framework Accelerate
#include <Accelerate/Accelerate.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
#include <dispatch/dispatch.h>
#include <dlfcn.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>

typedef CGImageRef (*deskpeer_locked_cg_image_fn)(CGDirectDisplayID);

static CGDirectDisplayID deskpeer_locked_display_id(int displayIndex) {
	CGDirectDisplayID mainID = CGMainDisplayID();
	if (displayIndex == 0) {
		return mainID;
	}
	uint32_t count = 0;
	if (CGGetActiveDisplayList(0, NULL, &count) != kCGErrorSuccess || count == 0) {
		return 0;
	}
	CGDirectDisplayID *ids = (CGDirectDisplayID *)calloc((size_t)count, sizeof(CGDirectDisplayID));
	if (ids == NULL) {
		return 0;
	}
	CGDirectDisplayID found = 0;
	if (CGGetActiveDisplayList(count, ids, &count) == kCGErrorSuccess) {
		int index = 0;
		for (uint32_t i = 0; i < count; i++) {
			if (ids[i] == mainID) {
				continue;
			}
			index++;
			if (index == displayIndex) {
				found = ids[i];
				break;
			}
		}
	}
	free(ids);
	return found;
}

static inline uint8_t deskpeer_locked_clamp_u8(int v) {
	if (v < 0) return 0;
	if (v > 255) return 255;
	return (uint8_t)v;
}

static int deskpeer_locked_bgra_to_yuv420p_vimage(
	const unsigned char *bgra,
	int width,
	int height,
	unsigned char *outY,
	unsigned char *outU,
	unsigned char *outV
) {
	static vImage_ARGBToYpCbCr info;
	static int infoReady = 0;
	static dispatch_once_t infoOnce;
	dispatch_once(&infoOnce, ^{
		vImage_YpCbCrPixelRange pixelRange = {
			.Yp_bias = 16,
			.CbCr_bias = 128,
			.YpRangeMax = 235,
			.CbCrRangeMax = 240,
			.YpMax = 255,
			.YpMin = 0,
			.CbCrMax = 255,
			.CbCrMin = 0,
		};
		if (vImageConvert_ARGBToYpCbCr_GenerateConversion(
			kvImage_ARGBToYpCbCrMatrix_ITU_R_709_2,
			&pixelRange,
			&info,
			kvImageARGB8888,
			kvImage420Yp8_Cb8_Cr8,
			kvImageNoFlags
		) == kvImageNoError) {
			infoReady = 1;
		}
	});
	if (!infoReady) {
		return 0;
	}
	vImage_Buffer src = {
		.data = (void *)bgra,
		.height = (vImagePixelCount)height,
		.width = (vImagePixelCount)width,
		.rowBytes = (size_t)width * 4,
	};
	vImage_Buffer dstY = {
		.data = (void *)outY,
		.height = (vImagePixelCount)height,
		.width = (vImagePixelCount)width,
		.rowBytes = (size_t)width,
	};
	vImage_Buffer dstU = {
		.data = (void *)outU,
		.height = (vImagePixelCount)(height / 2),
		.width = (vImagePixelCount)(width / 2),
		.rowBytes = (size_t)(width / 2),
	};
	vImage_Buffer dstV = {
		.data = (void *)outV,
		.height = (vImagePixelCount)(height / 2),
		.width = (vImagePixelCount)(width / 2),
		.rowBytes = (size_t)(width / 2),
	};
	// Input bytes are BGRA (B=0, G=1, R=2, A=3); permute to ARGB for vImage.
	const uint8_t permuteMap[4] = {3, 2, 1, 0};
	vImage_Error err = vImageConvert_ARGB8888To420Yp8_Cb8_Cr8(
		&src,
		&dstY,
		&dstU,
		&dstV,
		&info,
		permuteMap,
		kvImageNoFlags
	);
	return err == kvImageNoError ? 1 : 0;
}

static void deskpeer_locked_bgra_to_yuv420p_scalar(
	const unsigned char *bgra,
	int width,
	int height,
	unsigned char *outY,
	unsigned char *outU,
	unsigned char *outV
) {
	size_t bgraStride = (size_t)width * 4;
	for (int y = 0; y < height; y++) {
		const unsigned char *row = bgra + (size_t)y * bgraStride;
		unsigned char *yRow = outY + (size_t)y * (size_t)width;
		for (int x = 0; x < width; x++) {
			int b = row[x * 4 + 0];
			int g = row[x * 4 + 1];
			int r = row[x * 4 + 2];
			yRow[x] = deskpeer_locked_clamp_u8(((47 * r + 157 * g + 16 * b + 128) >> 8) + 16);
		}
	}
	int halfH = height / 2;
	int halfW = width / 2;
	for (int y = 0; y < halfH; y++) {
		const unsigned char *row0 = bgra + (size_t)(y * 2) * bgraStride;
		const unsigned char *row1 = bgra + (size_t)(y * 2 + 1) * bgraStride;
		unsigned char *uRow = outU + (size_t)y * (size_t)halfW;
		unsigned char *vRow = outV + (size_t)y * (size_t)halfW;
		for (int x = 0; x < halfW; x++) {
			int i0 = x * 8;
			int i1 = x * 8 + 4;
			int b = (row0[i0 + 0] + row0[i1 + 0] + row1[i0 + 0] + row1[i1 + 0] + 2) >> 2;
			int g = (row0[i0 + 1] + row0[i1 + 1] + row1[i0 + 1] + row1[i1 + 1] + 2) >> 2;
			int r = (row0[i0 + 2] + row0[i1 + 2] + row1[i0 + 2] + row1[i1 + 2] + 2) >> 2;
			uRow[x] = deskpeer_locked_clamp_u8(((-26 * r - 86 * g + 112 * b + 128) >> 8) + 128);
			vRow[x] = deskpeer_locked_clamp_u8(((112 * r - 102 * g - 10 * b + 128) >> 8) + 128);
		}
	}
}

static int deskpeer_locked_capture_bgra_frame(
	int displayIndex,
	int width,
	int height,
	unsigned char *outBGRA,
	size_t outCap
) {
	if (outBGRA == NULL || width <= 1 || height <= 1 || (width & 1) != 0 || (height & 1) != 0) {
		return 0;
	}
	size_t stride = (size_t)width * 4;
	size_t needBGRA = stride * (size_t)height;
	if (outCap < needBGRA) {
		return 0;
	}
	CGDirectDisplayID displayID = deskpeer_locked_display_id(displayIndex);
	if (displayID == 0) {
		return 0;
	}
	static deskpeer_locked_cg_image_fn createImage = NULL;
	static dispatch_once_t symOnce;
	dispatch_once(&symOnce, ^{
		createImage = (deskpeer_locked_cg_image_fn)dlsym(RTLD_DEFAULT, "CGDisplayCreateImage");
	});
	if (createImage == NULL) {
		return 0;
	}
	CGImageRef image = createImage(displayID);
	if (image == NULL) {
		return 0;
	}
	static CGColorSpaceRef srgbSpace = NULL;
	static dispatch_once_t csOnce;
	dispatch_once(&csOnce, ^{
		srgbSpace = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
	});
	if (srgbSpace == NULL) {
		CGImageRelease(image);
		return 0;
	}
	CGContextRef context = CGBitmapContextCreate(
		outBGRA,
		(size_t)width,
		(size_t)height,
		8,
		stride,
		srgbSpace,
		(CGBitmapInfo)kCGImageAlphaNoneSkipFirst | (CGBitmapInfo)kCGBitmapByteOrder32Little
	);
	if (context == NULL) {
		CGImageRelease(image);
		return 0;
	}
	CGFloat imageWidth = (CGFloat)CGImageGetWidth(image);
	CGFloat imageHeight = (CGFloat)CGImageGetHeight(image);
	CGRect destination = CGRectMake(0, 0, (CGFloat)width, (CGFloat)height);
	int needsLetterbox = 0;
	if (imageWidth > 0 && imageHeight > 0) {
		CGFloat sx = (CGFloat)width / imageWidth;
		CGFloat sy = (CGFloat)height / imageHeight;
		CGFloat scale = sx < sy ? sx : sy;
		CGFloat drawWidth = imageWidth * scale;
		CGFloat drawHeight = imageHeight * scale;
		if (fabs(drawWidth - (CGFloat)width) >= 1.0 || fabs(drawHeight - (CGFloat)height) >= 1.0) {
			needsLetterbox = 1;
			destination = CGRectMake(
				((CGFloat)width - drawWidth) * 0.5,
				((CGFloat)height - drawHeight) * 0.5,
				drawWidth,
				drawHeight
			);
		}
	}
	if (needsLetterbox) {
		CGContextSetRGBFillColor(context, 0, 0, 0, 1);
		CGContextFillRect(context, CGRectMake(0, 0, (CGFloat)width, (CGFloat)height));
	}
	CGContextSetInterpolationQuality(context, (imageWidth == (CGFloat)width && imageHeight == (CGFloat)height) ? kCGInterpolationNone : kCGInterpolationLow);
	CGContextDrawImage(context, destination, image);
	CGContextRelease(context);
	CGImageRelease(image);
	return 1;
}

static int deskpeer_locked_capture_yuv420p_frame(
	int displayIndex,
	int width,
	int height,
	unsigned char *bgraScratch,
	size_t bgraCap,
	unsigned char *outYUV,
	size_t outCap
) {
	if (bgraScratch == NULL || outYUV == NULL || width <= 1 || height <= 1 || (width & 1) != 0 || (height & 1) != 0) {
		return 0;
	}
	size_t yBytes = (size_t)width * (size_t)height;
	size_t uvBytes = yBytes / 4;
	size_t needYUV = yBytes + 2 * uvBytes;
	if (outCap < needYUV) {
		return 0;
	}
	if (!deskpeer_locked_capture_bgra_frame(displayIndex, width, height, bgraScratch, bgraCap)) {
		return 0;
	}
	unsigned char *outY = outYUV;
	unsigned char *outU = outYUV + yBytes;
	unsigned char *outV = outU + uvBytes;
	if (!deskpeer_locked_bgra_to_yuv420p_vimage(bgraScratch, width, height, outY, outU, outV)) {
		deskpeer_locked_bgra_to_yuv420p_scalar(bgraScratch, width, height, outY, outU, outV);
	}
	return 1;
}
*/
import "C"

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const lockedDisplayTransientMissLimit = 1500 * time.Millisecond

type lockedFrameCaptureFn func(out []byte) bool

// LockedDisplayStream captures the current lock screen asynchronously through
// CGDisplayCreateImage and converts fresh frames to YUV420P (BT.709) on a
// background goroutine. ReadFrame never blocks on CGDisplayCreateImage, so the
// encoder pump maintains a steady nominal frame cadence even if WindowServer
// throttles lock-screen snapshots.
type LockedDisplayStream struct {
	Width  int
	Height int

	frameSize  int
	interval   time.Duration
	missLimit  time.Duration
	captureFn  lockedFrameCaptureFn
	mu         sync.Mutex
	slots      [2][]byte
	front      int
	seq        uint64
	readSeq    uint64
	err        error
	notify     chan struct{}
	stopCh     chan struct{}
	doneCh     chan struct{}
	closed     atomic.Bool
	closeOnce  sync.Once
}

type lockedCaptureScheduler struct {
	now  func() time.Time
	wait func(time.Duration, <-chan struct{}) bool
}

// StartLockedDisplayStream probes and starts an asynchronous lock-screen
// YUV420P frame source.
func StartLockedDisplayStream(ctx context.Context, displayIndex, width, height, fps int) (*LockedDisplayStream, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if !ScreenLocked() {
		return nil, errors.New("macOS screen is not locked")
	}
	w := (max(width, 2) + 1) &^ 1
	h := (max(height, 2) + 1) &^ 1
	bgraScratch := make([]byte, w*h*4)
	captureFn := func(out []byte) bool {
		return captureLockedYUV420PFrame(displayIndex, w, h, bgraScratch, out)
	}
	return startLockedDisplayStreamWithCaptureFn(w, h, fps, lockedDisplayTransientMissLimit, captureFn)
}

// StartLockedDisplayStreamBGRA probes and starts an asynchronous lock-screen
// BGRA frame source compatible with native VideoToolbox encoding (both 4:2:0
// and HEVC 4:4:4).
func StartLockedDisplayStreamBGRA(ctx context.Context, displayIndex, width, height, fps int) (*LockedDisplayStream, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if !ScreenLocked() {
		return nil, errors.New("macOS screen is not locked")
	}
	w := (max(width, 2) + 1) &^ 1
	h := (max(height, 2) + 1) &^ 1
	captureFn := func(out []byte) bool {
		return captureLockedBGRAFrame(displayIndex, w, h, out)
	}
	return startLockedDisplayStreamWithFrameSize(w, h, fps, w*h*4, lockedDisplayTransientMissLimit, captureFn)
}

func startLockedDisplayStreamWithCaptureFn(width, height, fps int, missLimit time.Duration, captureFn lockedFrameCaptureFn) (*LockedDisplayStream, error) {
	w := (max(width, 2) + 1) &^ 1
	h := (max(height, 2) + 1) &^ 1
	return startLockedDisplayStreamWithFrameSize(w, h, fps, w*h*3/2, missLimit, captureFn)
}

func startLockedDisplayStreamWithFrameSize(width, height, fps, frameSize int, missLimit time.Duration, captureFn lockedFrameCaptureFn) (*LockedDisplayStream, error) {
	return startLockedDisplayStreamWithScheduler(width, height, fps, frameSize, missLimit, captureFn, lockedCaptureScheduler{})
}

func startLockedDisplayStreamWithScheduler(width, height, fps, frameSize int, missLimit time.Duration, captureFn lockedFrameCaptureFn, sched lockedCaptureScheduler) (*LockedDisplayStream, error) {
	w := (max(width, 2) + 1) &^ 1
	h := (max(height, 2) + 1) &^ 1
	if fps <= 0 {
		fps = 30
	}
	if missLimit <= 0 {
		missLimit = lockedDisplayTransientMissLimit
	}
	if frameSize <= 0 {
		frameSize = w * h * 3 / 2
	}
	slot0 := make([]byte, frameSize)
	if !captureFn(slot0) {
		return nil, errors.New("locked-screen capture returned no image")
	}
	s := &LockedDisplayStream{
		Width:     w,
		Height:    h,
		frameSize: frameSize,
		interval:  time.Second / time.Duration(fps),
		missLimit: missLimit,
		captureFn: captureFn,
		slots:     [2][]byte{slot0, make([]byte, frameSize)},
		front:     0,
		seq:       1,
		notify:    make(chan struct{}, 1),
		stopCh:    make(chan struct{}),
		doneCh:    make(chan struct{}),
	}
	go s.runCaptureLoop(sched)
	return s, nil
}

func (s *LockedDisplayStream) runCaptureLoop(sched lockedCaptureScheduler) {
	defer close(s.doneCh)
	nowFn := sched.now
	if nowFn == nil {
		nowFn = time.Now
	}
	var firstMiss time.Time
	pacer := newLockedCapturePacerForInterval(s.interval)
	pacer.markCaptured(nowFn())
	timer := time.NewTimer(time.Hour)
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	defer timer.Stop()
	waitFn := sched.wait
	if waitFn == nil {
		waitFn = func(d time.Duration, stopCh <-chan struct{}) bool {
			timer.Reset(d)
			select {
			case <-stopCh:
				return false
			case <-timer.C:
				return true
			}
		}
	}
	for {
		if wait := pacer.waitDuration(nowFn()); wait > 0 {
			if !waitFn(wait, s.stopCh) {
				return
			}
		} else {
			select {
			case <-s.stopCh:
				return
			default:
			}
		}

		s.mu.Lock()
		back := 1 - s.front
		s.mu.Unlock()

		captureStart := nowFn()
		ok := s.captureFn(s.slots[back])
		captureEnd := nowFn()
		pacer.markCapturedAt(captureStart, captureEnd)

		if ok {
			firstMiss = time.Time{}
			s.mu.Lock()
			if s.closed.Load() {
				s.mu.Unlock()
				return
			}
			s.front = back
			s.seq++
			s.mu.Unlock()
			select {
			case s.notify <- struct{}{}:
			default:
			}
			continue
		}

		if firstMiss.IsZero() {
			firstMiss = captureEnd
		}
		if captureEnd.Sub(firstMiss) >= s.missLimit {
			s.mu.Lock()
			if s.err == nil {
				s.err = errors.New("locked-screen capture returned no image")
			}
			s.mu.Unlock()
			select {
			case s.notify <- struct{}{}:
			default:
			}
			return
		}
	}
}

// ReadFrame copies the latest available YUV420P lock-screen frame into buf or
// returns (false, nil) when timeoutMs elapses without a new frame.
func (s *LockedDisplayStream) ReadFrame(buf []byte, timeoutMs int) (bool, error) {
	if s == nil || s.closed.Load() {
		return false, errors.New("locked-screen capture closed")
	}
	if len(buf) < s.frameSize {
		return false, errors.New("locked-screen frame buffer too small")
	}

	tryRead := func() (bool, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed.Load() {
			return false, errors.New("locked-screen capture closed")
		}
		if s.err != nil {
			return false, s.err
		}
		if s.seq != s.readSeq {
			copy(buf[:s.frameSize], s.slots[s.front])
			s.readSeq = s.seq
			return true, nil
		}
		return false, nil
	}

	if got, err := tryRead(); got || err != nil {
		return got, err
	}
	if timeoutMs <= 0 {
		return false, nil
	}

	timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-s.stopCh:
			return false, errors.New("locked-screen capture closed")
		case <-s.doneCh:
			if got, err := tryRead(); got || err != nil {
				return got, err
			}
			return false, errors.New("locked-screen capture stopped")
		case <-s.notify:
			if got, err := tryRead(); got || err != nil {
				return got, err
			}
		case <-timer.C:
			return tryRead()
		}
	}
}

// FrameSize returns the byte size of one contiguous YUV420P frame.
func (s *LockedDisplayStream) FrameSize() int {
	if s == nil {
		return 0
	}
	return s.frameSize
}

// Close stops the background lock-screen capture loop.
func (s *LockedDisplayStream) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		close(s.stopCh)
	})
	<-s.doneCh
	return nil
}

func captureLockedBGRAFrame(displayIndex, width, height int, outBGRA []byte) bool {
	if len(outBGRA) < width*height*4 || len(outBGRA) == 0 {
		return false
	}
	return C.deskpeer_locked_capture_bgra_frame(
		C.int(displayIndex),
		C.int(width),
		C.int(height),
		(*C.uchar)(unsafe.Pointer(&outBGRA[0])),
		C.size_t(len(outBGRA)),
	) != 0
}

func captureLockedYUV420PFrame(displayIndex, width, height int, bgraScratch, outYUV []byte) bool {
	if len(bgraScratch) < width*height*4 || len(outYUV) < width*height*3/2 || len(outYUV) == 0 {
		return false
	}
	return C.deskpeer_locked_capture_yuv420p_frame(
		C.int(displayIndex),
		C.int(width),
		C.int(height),
		(*C.uchar)(unsafe.Pointer(&bgraScratch[0])),
		C.size_t(len(bgraScratch)),
		(*C.uchar)(unsafe.Pointer(&outYUV[0])),
		C.size_t(len(outYUV)),
	) != 0
}
