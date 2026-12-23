//go:build darwin && cgo

#ifndef DESKPEER_PRESENTER_DARWIN_CGO_H
#define DESKPEER_PRESENTER_DARWIN_CGO_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

int deskpeer_display_has_avsamplebuffer_layer(void);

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

int deskpeer_display_present_bgra(
	void *handle,
	const uint8_t *pixels,
	int stride,
	int srcW, int srcH,
	int srcX, int srcY, int srcCropW, int srcCropH,
	int dstX, int dstY, int dstW, int dstH,
	float sharpen
);

void deskpeer_display_destroy(void *handle);

// Test-only probe executed on the main thread to verify real CAMetalLayer
// attachment, zPosition above a sibling surface subview, sRGB colorspace, and
// stage-hole mask lifecycle (detached with no hole, attached with a hole,
// detached on clear).
int deskpeer_display_probe_layer_zorder_for_test(double *layerZOut, double *surfaceZOut, int *surfaceSublayersOut, int *hiddenAfterShowOut,
	int *maskNoHoleOut, int *maskWithHoleOut, int *maskAfterClearOut, int *colorspaceIsSRGBOut);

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
