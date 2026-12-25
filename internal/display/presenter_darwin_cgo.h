//go:build darwin && cgo

#ifndef DESKPEER_PRESENTER_DARWIN_CGO_H
#define DESKPEER_PRESENTER_DARWIN_CGO_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

int deskpeer_display_has_avsamplebuffer_layer(void);
int deskpeer_display_is_main_thread(void);

void *deskpeer_display_create(uintptr_t nativeHandle, int w, int h, int vrr, int *errCode);

int deskpeer_display_set_viewport(void *handle, int x, int y, int w, int h);
void deskpeer_display_set_visible(void *handle, int visible);
int deskpeer_display_set_stage_hole(void *handle, int x, int y, int w, int h);

int deskpeer_display_present_cvpixelbuffer(
	void *handle,
	uintptr_t pbHandle,
	int srcX, int srcY, int srcCropW, int srcCropH,
	int dstX, int dstY, int dstW, int dstH,
	float sharpen
);

int deskpeer_display_present_cvpixelbuffer_sync(
	void *handle,
	uintptr_t pbHandle,
	int vpW, int vpH,
	int srcX, int srcY, int srcCropW, int srcCropH,
	int dstX, int dstY, int dstW, int dstH,
	float sharpen,
	int applyGeom, int geomX, int geomY, int geomW, int geomH,
	int syncTx,
	int showInTx
);

int deskpeer_display_present_bgra(
	void *handle,
	const uint8_t *pixels,
	int stride,
	int srcW, int srcH,
	int srcX, int srcY, int srcCropW, int srcCropH,
	int dstX, int dstY, int dstW, int dstH,
	float sharpen
);

int deskpeer_display_present_bgra_sync(
	void *handle,
	const uint8_t *pixels,
	int stride,
	int srcW, int srcH,
	int vpW, int vpH,
	int srcX, int srcY, int srcCropW, int srcCropH,
	int dstX, int dstY, int dstW, int dstH,
	float sharpen,
	int applyGeom, int geomX, int geomY, int geomW, int geomH,
	int syncTx,
	int showInTx
);

void deskpeer_display_destroy(void *handle);

// Test-only probe executed on the main thread to verify real CAMetalLayer
// attachment, zPosition above a sibling surface subview, sRGB colorspace, and
// stage-hole mask lifecycle (detached with no hole, attached with a hole,
// detached on clear).
int deskpeer_display_probe_layer_zorder_for_test(double *layerZOut, double *surfaceZOut, int *surfaceSublayersOut, int *hiddenAfterShowOut,
	int *maskNoHoleOut, int *maskWithHoleOut, int *maskAfterClearOut, int *colorspaceIsSRGBOut);

// Test-only probe executed on the main thread that exercises single-transaction
// PrimeAndShow while hidden and atomic deferred-geometry resize PresentSurface,
// verifying visibility flips atomically, drawableSize updates, and
// presentsWithTransaction returns to NO.
int deskpeer_display_probe_atomic_prime_and_resize_for_test(
	int *primeRCOut,
	int *hiddenAfterPrimeShowOut,
	int *resizeRCOut,
	int *finalDrawableWOut,
	int *finalDrawableHOut,
	int *syncFlagAfterOut
);

// Test-only NSView lifecycle helpers for driving darwinPresenter end-to-end on
// the OS main thread in TestMain.
uintptr_t deskpeer_display_new_test_nsview_for_test(int w, int h);
void deskpeer_display_release_test_nsview_for_test(uintptr_t viewHandle);

// Test-only probe executed on the main thread that spawns a raw worker pthread
// (matching a Go worker M thread without an AppKit RunLoop or outer
// @autoreleasepool) and presents cvIters IOSurface CVPixelBuffer frames plus
// bgraIters BGRA frames, reporting CAMetalLayer.maximumDrawableCount and the
// live malloc block/byte delta measured before the worker thread exits.
int deskpeer_display_probe_present_memory_for_test(
	int cvIters,
	int bgraIters,
	int *maxDrawablesOut,
	int *cvPresentedOut,
	int *bgraPresentedOut,
	int64_t *deltaBlocksOut,
	int64_t *deltaBytesOut,
	int64_t *escapedBytesOut
);

#ifdef __cplusplus
}
#endif

#endif
