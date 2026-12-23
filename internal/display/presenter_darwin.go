//go:build darwin && cgo

package display

/*
#cgo darwin CFLAGS: -fobjc-arc
#cgo darwin LDFLAGS: -framework Metal -framework QuartzCore -framework CoreVideo -framework AppKit -framework Foundation
#include "presenter_darwin_cgo.h"
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"unsafe"

	"syngnat.top/deskpeer/internal/media"
)

type darwinPresenter struct {
	mu sync.Mutex

	handle      unsafe.Pointer
	initialized bool
	closed      bool
	visible     bool
	vrr         bool
	vp          ViewportState
	rgbaScratch []byte
	stats       PresenterStats
}

func newPlatformPresenter() VideoPresenter {
	return &darwinPresenter{
		stats: PresenterStats{Backend: "metal-cametallayer"},
	}
}

// HasAVSampleBufferDisplayLayer reports whether AVSampleBufferDisplayLayer is
// available in the current macOS runtime.
func HasAVSampleBufferDisplayLayer() bool {
	return C.deskpeer_display_has_avsamplebuffer_layer() != 0
}

func (p *darwinPresenter) Init(nativeHandle uintptr, w, h int, vrr bool) error {
	if w <= 0 || h <= 0 {
		return errors.New("invalid initial presenter dimensions")
	}
	if nativeHandle == 0 {
		return fmt.Errorf("%w: nil NSWindow/NSView handle", ErrPresenterUnavailable)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrPresenterClosed
	}
	if p.initialized {
		return nil
	}
	var errCode C.int
	vrrInt := C.int(0)
	if vrr {
		vrrInt = 1
	}
	hPtr := C.deskpeer_display_create(C.uintptr_t(nativeHandle), C.int(w), C.int(h), vrrInt, &errCode)
	if hPtr == nil {
		return fmt.Errorf("%w: Metal CAMetalLayer init failed (code=%d)", ErrPresenterUnavailable, int(errCode))
	}
	p.handle = hPtr
	p.initialized = true
	p.visible = false
	p.vrr = vrr
	p.vp = ViewportState{W: w, H: h, Mode: ScaleModeFit}
	p.stats = PresenterStats{
		Backend:    "metal-cametallayer",
		VRREnabled: vrr,
	}
	return nil
}

func (p *darwinPresenter) SetViewport(x, y, w, h int, mode ScaleMode, panX, panY float64) error {
	if w <= 0 || h <= 0 {
		return errors.New("invalid viewport dimensions")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrPresenterClosed
	}
	if !p.initialized || p.handle == nil {
		return ErrPresenterNotInitialized
	}
	p.vp = ViewportState{
		X: x, Y: y, W: w, H: h,
		Mode: mode,
		PanX: clamp01(panX),
		PanY: clamp01(panY),
	}
	if rc := C.deskpeer_display_set_viewport(p.handle, C.int(x), C.int(y), C.int(w), C.int(h)); rc != 0 {
		return fmt.Errorf("Metal SetViewport failed (rc=%d)", int(rc))
	}
	return nil
}

func (p *darwinPresenter) SetVisible(visible bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || !p.initialized || p.handle == nil || p.visible == visible {
		return
	}
	p.visible = visible
	vis := C.int(0)
	if visible {
		vis = 1
	}
	C.deskpeer_display_set_visible(p.handle, vis)
}

// SetStageHole punches a transparent capsule-shaped rectangle through the
// native video layer so MyGo chrome beneath it stays visible. Coordinates are
// window points with a top-left origin; a zero size clears the hole.
func (p *darwinPresenter) SetStageHole(x, y, w, h int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || !p.initialized || p.handle == nil {
		return
	}
	C.deskpeer_display_set_stage_hole(p.handle, C.int(x), C.int(y), C.int(w), C.int(h))
}

func (p *darwinPresenter) PresentSurface(ctx context.Context, surface media.DecodedSurface) error {
	return p.presentSurface(ctx, surface, false)
}

// PrimeSurface renders surface into the Metal layer while hidden so the next
// SetVisible(true) reveals the live frame without flashing a stale buffer.
func (p *darwinPresenter) PrimeSurface(ctx context.Context, surface media.DecodedSurface) error {
	return p.presentSurface(ctx, surface, true)
}

func (p *darwinPresenter) presentSurface(ctx context.Context, surface media.DecodedSurface, allowHidden bool) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrPresenterClosed
	}
	if !p.initialized || p.handle == nil {
		return ErrPresenterNotInitialized
	}
	if surface == nil {
		p.stats.DroppedFrames++
		return errors.New("nil decoded surface")
	}
	w, h := surface.Size()
	if w <= 0 || h <= 0 {
		p.stats.DroppedFrames++
		return errors.New("invalid decoded surface dimensions")
	}
	if !p.visible && !allowHidden {
		p.stats.DroppedFrames++
		return nil
	}

	srcRect, dstRect := computeBlitRects(w, h, p.vp.W, p.vp.H, p.vp.Mode, p.vp.PanX, p.vp.PanY)
	sharpen := metalSharpenStrength(srcRect.W, srcRect.H, dstRect.W, dstRect.H)

	if tex := surface.TextureHandle(); tex != 0 {
		rc := C.deskpeer_display_present_cvpixelbuffer(
			p.handle,
			C.uintptr_t(tex),
			C.int(srcRect.X), C.int(srcRect.Y), C.int(srcRect.W), C.int(srcRect.H),
			C.int(dstRect.X), C.int(dstRect.Y), C.int(dstRect.W), C.int(dstRect.H),
			C.float(sharpen),
		)
		if rc == 0 {
			p.stats.ZeroCopyFrames++
			p.stats.PresentedFrames++
			return nil
		}
	}

	planes, strides, ok := surface.CPUPlanes()
	if !ok || len(planes) == 0 {
		p.stats.DroppedFrames++
		return errors.New("decoded surface has neither IOSurface CVPixelBuffer nor CPU planes")
	}
	switch surface.Format() {
	case media.PixelFormatBGRA:
		if err := p.presentBGRALocked(planes[0], strides[0], w, h, srcRect, dstRect, sharpen); err != nil {
			p.stats.DroppedFrames++
			return err
		}
	case media.PixelFormatRGBA:
		if err := p.presentRGBALocked(planes[0], strides[0], w, h, srcRect, dstRect, sharpen); err != nil {
			p.stats.DroppedFrames++
			return err
		}
	default:
		p.stats.DroppedFrames++
		return fmt.Errorf("unsupported CPU surface format %s", surface.Format())
	}
	p.stats.FallbackFrames++
	p.stats.PresentedFrames++
	return nil
}

func (p *darwinPresenter) PresentBGRA(ctx context.Context, pixels []byte, stride, w, h int) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if err := validateBGRAFrame(pixels, stride, w, h); err != nil {
		p.mu.Lock()
		p.stats.DroppedFrames++
		p.mu.Unlock()
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrPresenterClosed
	}
	if !p.initialized || p.handle == nil {
		return ErrPresenterNotInitialized
	}
	if !p.visible {
		p.stats.DroppedFrames++
		return nil
	}
	srcRect, dstRect := computeBlitRects(w, h, p.vp.W, p.vp.H, p.vp.Mode, p.vp.PanX, p.vp.PanY)
	sharpen := metalSharpenStrength(srcRect.W, srcRect.H, dstRect.W, dstRect.H)
	if err := p.presentBGRALocked(pixels, stride, w, h, srcRect, dstRect, sharpen); err != nil {
		p.stats.DroppedFrames++
		return err
	}
	p.stats.FallbackFrames++
	p.stats.PresentedFrames++
	return nil
}

func (p *darwinPresenter) SupportsZeroCopy() bool { return true }

func (p *darwinPresenter) Stats() PresenterStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

func (p *darwinPresenter) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	p.visible = false
	if p.handle != nil {
		C.deskpeer_display_destroy(p.handle)
		p.handle = nil
	}
	return nil
}

func (p *darwinPresenter) presentBGRALocked(pixels []byte, stride, w, h int, srcRect, dstRect rectI, sharpen float32) error {
	if err := validateBGRAFrame(pixels, stride, w, h); err != nil {
		return err
	}
	rc := C.deskpeer_display_present_bgra(
		p.handle,
		(*C.uint8_t)(unsafe.Pointer(&pixels[0])),
		C.int(stride),
		C.int(w), C.int(h),
		C.int(srcRect.X), C.int(srcRect.Y), C.int(srcRect.W), C.int(srcRect.H),
		C.int(dstRect.X), C.int(dstRect.Y), C.int(dstRect.W), C.int(dstRect.H),
		C.float(sharpen),
	)
	if rc != 0 {
		return fmt.Errorf("Metal PresentBGRA failed (rc=%d)", int(rc))
	}
	return nil
}

func (p *darwinPresenter) presentRGBALocked(pixels []byte, stride, w, h int, srcRect, dstRect rectI, sharpen float32) error {
	if stride < w*4 || len(pixels) < stride*(h-1)+w*4 {
		return errors.New("RGBA pixel buffer too small")
	}
	need := w * h * 4
	if cap(p.rgbaScratch) < need {
		p.rgbaScratch = make([]byte, need)
	}
	buf := p.rgbaScratch[:need]
	for y := 0; y < h; y++ {
		srcRow := pixels[y*stride : y*stride+w*4]
		dstRow := buf[y*w*4 : (y+1)*w*4]
		for x := 0; x < w*4; x += 4 {
			dstRow[x+0] = srcRow[x+2]
			dstRow[x+1] = srcRow[x+1]
			dstRow[x+2] = srcRow[x+0]
			dstRow[x+3] = srcRow[x+3]
		}
	}
	return p.presentBGRALocked(buf, w*4, w, h, srcRect, dstRect, sharpen)
}

func metalSharpenStrength(srcW, srcH, dstW, dstH int) float32 {
	if srcW <= 1 || srcH <= 1 || dstW <= 1 || dstH <= 1 {
		return 0
	}
	if math.Abs(float64(dstW-srcW)) <= 1.5 && math.Abs(float64(dstH-srcH)) <= 1.5 {
		return 0
	}
	if dstW > srcW+1 || dstH > srcH+1 {
		return 0.28
	}
	return 0.15
}

func probeDarwinPresenterLayerZOrderForTest() (rc int, layerZ, surfaceZ float64, surfaceSublayers int, hiddenAfterShow, maskNoHole, maskWithHole, maskAfterClear, colorspaceIsSRGB bool) {
	var cLayerZ, cSurfaceZ C.double
	var cSurfSubs, cHidden, cMaskNoHole, cMaskWithHole, cMaskAfterClear, cSRGB C.int
	rc = int(C.deskpeer_display_probe_layer_zorder_for_test(&cLayerZ, &cSurfaceZ, &cSurfSubs, &cHidden, &cMaskNoHole, &cMaskWithHole, &cMaskAfterClear, &cSRGB))
	return rc, float64(cLayerZ), float64(cSurfaceZ), int(cSurfSubs), cHidden != 0,
		cMaskNoHole != 0, cMaskWithHole != 0, cMaskAfterClear != 0, cSRGB != 0
}

func probeDarwinPresenterMemoryForTest(cvIters, bgraIters int) (rc, maxDrawables, cvPresented, bgraPresented int, deltaBlocks, deltaBytes, escapedBytes int64) {
	var cMaxDrawables, cCVPres, cBGRAPres C.int
	var cDeltaBlocks, cDeltaBytes, cEscapedBytes C.int64_t
	rc = int(C.deskpeer_display_probe_present_memory_for_test(
		C.int(cvIters),
		C.int(bgraIters),
		&cMaxDrawables,
		&cCVPres,
		&cBGRAPres,
		&cDeltaBlocks,
		&cDeltaBytes,
		&cEscapedBytes,
	))
	return rc, int(cMaxDrawables), int(cCVPres), int(cBGRAPres), int64(cDeltaBlocks), int64(cDeltaBytes), int64(cEscapedBytes)
}
