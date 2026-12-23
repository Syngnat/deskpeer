//go:build darwin && cgo

#ifndef DESKPEER_DARWIN_VT_CGO_H
#define DESKPEER_DARWIN_VT_CGO_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

enum {
	DESKPEER_VT_CODEC_H264 = 1,
	DESKPEER_VT_CODEC_HEVC = 2,
	DESKPEER_VT_CODEC_AV1  = 3
};

enum {
	DESKPEER_PIX_UNKNOWN = 0,
	DESKPEER_PIX_BGRA    = 1,
	DESKPEER_PIX_NV12    = 2,
	DESKPEER_PIX_AYUV    = 3,
	DESKPEER_PIX_Y444    = 4,
	DESKPEER_PIX_RGBA    = 5
};

int deskpeer_vt_screen_is_locked(void);
int deskpeer_vt_display_pixel_size(int displayIndex, int *widthOut, int *heightOut, double *scaleOut);

void *deskpeer_vt_encoder_create(
	int codec,
	int width,
	int height,
	int fps,
	int64_t bitrateBps,
	int64_t maxBitrateBps,
	int chroma444,
	int lowLatency,
	int intraRefreshFrames,
	int *statusOut
);

int deskpeer_vt_encoder_set_bitrate(void *handle, int64_t bitrateBps, int64_t maxBitrateBps);
int deskpeer_vt_encoder_set_max_keyframe_interval(void *handle, int periodFrames);

int deskpeer_vt_encoder_encode(
	void *handle,
	uintptr_t nativePixelBuffer,
	int pixFmt,
	const uint8_t *plane0, int stride0,
	const uint8_t *plane1, int stride1,
	const uint8_t *plane2, int stride2,
	int width,
	int height,
	int64_t ptsNs,
	int forceIDR,
	int forceLTRRefresh,
	uint8_t **outBuf,
	size_t *outLen,
	int *isKeyframeOut,
	int *statusOut
);

void deskpeer_vt_encoder_destroy(void *handle);

void *deskpeer_vt_decoder_create(int codec, int width, int height, int chroma444, int lowLatency, int *statusOut);
int deskpeer_vt_decoder_decode(
	void *handle,
	const uint8_t *annexB,
	size_t annexBLen,
	int64_t ptsNs,
	int isKeyframe,
	uintptr_t *pixelBufferOut,
	int *widthOut,
	int *heightOut,
	int *pixFmtOut,
	int *statusOut
);
int deskpeer_vt_decoder_decode_av1(
	void *handle,
	const uint8_t *obuSample,
	size_t obuSampleLen,
	const uint8_t *av1c,
	size_t av1cLen,
	int seqWidth,
	int seqHeight,
	int fullRange,
	int colorPrimaries,
	int transferCharacteristics,
	int matrixCoefficients,
	int64_t ptsNs,
	int isKeyframe,
	uintptr_t *pixelBufferOut,
	int *widthOut,
	int *heightOut,
	int *pixFmtOut,
	int *statusOut
);
int deskpeer_vt_decoder_reset(void *handle);
void deskpeer_vt_decoder_destroy(void *handle);

void deskpeer_vt_pixel_buffer_release(uintptr_t pb);
int deskpeer_vt_pixel_buffer_is_iosurface(uintptr_t pb);
void deskpeer_vt_pixel_buffer_color_info(uintptr_t pb, int *fullRangeOut, int *bt601Out);
int deskpeer_vt_pixel_buffer_copy_planes_into(
	uintptr_t pb,
	uint8_t *dst,
	size_t dstCap,
	int *pixFmtOut,
	int *widthOut,
	int *heightOut,
	size_t *requiredLenOut,
	int *planeCountOut,
	int *planeOffsets,
	int *planeStrides
);

void deskpeer_vt_free(void *ptr);

// Test-only helper creating a filled IOSurface-backed CVPixelBuffer for
// CPUPlanes direct-copy verification (pixFmt: DESKPEER_PIX_Y444/NV12/BGRA).
uintptr_t deskpeer_vt_create_test_pixel_buffer_for_test(int pixFmt, int w, int h);

#ifdef __cplusplus
}
#endif

#endif
