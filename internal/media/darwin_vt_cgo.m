//go:build darwin && cgo

#include "darwin_vt_cgo.h"

#include <ApplicationServices/ApplicationServices.h>
#include <CoreFoundation/CoreFoundation.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreMedia/CoreMedia.h>
#include <CoreVideo/CoreVideo.h>
#include <IOSurface/IOSurface.h>
#include <VideoToolbox/VideoToolbox.h>
#include <errno.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>
#include <sys/time.h>

typedef struct {
	pthread_mutex_t mu;
	pthread_cond_t cond;
	int refs;
	int done;
	int abandoned;
	OSStatus status;
	uint8_t *buf;
	size_t len;
	int isKeyframe;
	int codec;
} DeskPeerVTEncodeJob;

static void deskpeer_vt_encode_job_release(DeskPeerVTEncodeJob *job) {
	if (!job) return;
	pthread_mutex_lock(&job->mu);
	int rem = --job->refs;
	pthread_mutex_unlock(&job->mu);
	if (rem <= 0) {
		if (job->buf) {
			free(job->buf);
			job->buf = NULL;
		}
		pthread_cond_destroy(&job->cond);
		pthread_mutex_destroy(&job->mu);
		free(job);
	}
}

typedef struct {
	VTCompressionSessionRef session;
	CVPixelBufferPoolRef pool;
	OSType poolFmt;
	int poolW;
	int poolH;
	int codec;
	int width;
	int height;
	int chroma444;
	int fps;
} DeskPeerVTEncoder;

static OSType deskpeer_cv_fmt_for_pix(int pixFmt) {
	switch (pixFmt) {
	case DESKPEER_PIX_BGRA:
		return kCVPixelFormatType_32BGRA;
	case DESKPEER_PIX_RGBA:
		return kCVPixelFormatType_32RGBA;
	case DESKPEER_PIX_NV12:
		return kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange;
	case DESKPEER_PIX_AYUV:
		return kCVPixelFormatType_4444AYpCbCr8;
	case DESKPEER_PIX_Y444:
		return kCVPixelFormatType_444YpCbCr8BiPlanarVideoRange;
	default:
		return 0;
	}
}

int deskpeer_vt_screen_is_locked(void) {
	CFDictionaryRef session = CGSessionCopyCurrentDictionary();
	if (session == NULL) {
		return 0;
	}
	CFTypeRef value = CFDictionaryGetValue(session, CFSTR("CGSSessionScreenIsLocked"));
	int locked = 0;
	if (value != NULL && CFGetTypeID(value) == CFBooleanGetTypeID()) {
		locked = CFBooleanGetValue((CFBooleanRef)value) ? 1 : 0;
	}
	CFRelease(session);
	return locked;
}

int deskpeer_vt_display_pixel_size(int displayIndex, int *widthOut, int *heightOut, double *scaleOut) {
	if (widthOut) *widthOut = 0;
	if (heightOut) *heightOut = 0;
	if (scaleOut) *scaleOut = 1.0;

	CGDirectDisplayID targetID = CGMainDisplayID();
	if (displayIndex > 0) {
		uint32_t count = 0;
		if (CGGetActiveDisplayList(0, NULL, &count) != kCGErrorSuccess || count == 0) {
			return 0;
		}
		CGDirectDisplayID *ids = (CGDirectDisplayID *)calloc((size_t)count, sizeof(CGDirectDisplayID));
		if (!ids) return 0;
		if (CGGetActiveDisplayList(count, ids, &count) == kCGErrorSuccess && (uint32_t)displayIndex < count) {
			targetID = ids[displayIndex];
		} else {
			targetID = 0;
		}
		free(ids);
	}
	if (targetID == 0) {
		return 0;
	}
	CGDisplayModeRef mode = CGDisplayCopyDisplayMode(targetID);
	if (mode == NULL) {
		return 0;
	}
	size_t pw = CGDisplayModeGetPixelWidth(mode);
	size_t ph = CGDisplayModeGetPixelHeight(mode);
	size_t lw = CGDisplayModeGetWidth(mode);
	CGDisplayModeRelease(mode);
	if (pw == 0 || ph == 0) {
		return 0;
	}
	if (widthOut) *widthOut = (int)pw;
	if (heightOut) *heightOut = (int)ph;
	if (scaleOut) *scaleOut = (lw > 0) ? ((double)pw / (double)lw) : 1.0;
	return 1;
}

static size_t deskpeer_read_be(const uint8_t *p, int n) {
	size_t v = 0;
	for (int i = 0; i < n; i++) {
		v = (v << 8) | (size_t)p[i];
	}
	return v;
}

static uint8_t *deskpeer_extract_annexb(CMSampleBufferRef sbuf, int codec, int isKey, size_t *outLen) {
	*outLen = 0;
	CMFormatDescriptionRef fmt = CMSampleBufferGetFormatDescription(sbuf);
	int nalHeaderLen = 4;
	size_t paramCount = 0;
	size_t headerBytes = 0;

	if (fmt != NULL) {
		if (codec == DESKPEER_VT_CODEC_H264) {
			if (CMVideoFormatDescriptionGetH264ParameterSetAtIndex(fmt, 0, NULL, NULL, &paramCount, &nalHeaderLen) == noErr && isKey) {
				for (size_t i = 0; i < paramCount; i++) {
					size_t pLen = 0;
					if (CMVideoFormatDescriptionGetH264ParameterSetAtIndex(fmt, i, NULL, &pLen, NULL, NULL) == noErr && pLen > 0) {
						headerBytes += 4 + pLen;
					}
				}
			}
		} else if (codec == DESKPEER_VT_CODEC_HEVC) {
			if (CMVideoFormatDescriptionGetHEVCParameterSetAtIndex(fmt, 0, NULL, NULL, &paramCount, &nalHeaderLen) == noErr && isKey) {
				for (size_t i = 0; i < paramCount; i++) {
					size_t pLen = 0;
					if (CMVideoFormatDescriptionGetHEVCParameterSetAtIndex(fmt, i, NULL, &pLen, NULL, NULL) == noErr && pLen > 0) {
						headerBytes += 4 + pLen;
					}
				}
			}
		}
	}
	if (nalHeaderLen < 1 || nalHeaderLen > 4) {
		nalHeaderLen = 4;
	}

	CMBlockBufferRef block = CMSampleBufferGetDataBuffer(sbuf);
	if (block == NULL) {
		return NULL;
	}
	size_t blockLen = CMBlockBufferGetDataLength(block);
	if (blockLen == 0) {
		return NULL;
	}

	char *ptr = NULL;
	size_t lenAtOffset = 0;
	uint8_t *scratch = NULL;
	const uint8_t *src = NULL;
	if (CMBlockBufferGetDataPointer(block, 0, &lenAtOffset, NULL, &ptr) == noErr && ptr != NULL && lenAtOffset >= blockLen) {
		src = (const uint8_t *)ptr;
	} else {
		scratch = (uint8_t *)malloc(blockLen);
		if (!scratch) return NULL;
		if (CMBlockBufferCopyDataBytes(block, 0, blockLen, scratch) != noErr) {
			free(scratch);
			return NULL;
		}
		src = scratch;
	}

	// Worst-case Annex-B output expands 1/2/3-byte length headers to 4-byte start codes.
	size_t cap = headerBytes + blockLen + (blockLen / 4) * 4 + 64;
	uint8_t *dst = (uint8_t *)malloc(cap);
	if (!dst) {
		free(scratch);
		return NULL;
	}
	size_t pos = 0;
	static const uint8_t startCode[4] = {0x00, 0x00, 0x00, 0x01};

	if (isKey && fmt != NULL) {
		for (size_t i = 0; i < paramCount; i++) {
			const uint8_t *pPtr = NULL;
			size_t pLen = 0;
			OSStatus ps = -1;
			if (codec == DESKPEER_VT_CODEC_H264) {
				ps = CMVideoFormatDescriptionGetH264ParameterSetAtIndex(fmt, i, &pPtr, &pLen, NULL, NULL);
			} else if (codec == DESKPEER_VT_CODEC_HEVC) {
				ps = CMVideoFormatDescriptionGetHEVCParameterSetAtIndex(fmt, i, &pPtr, &pLen, NULL, NULL);
			}
			if (ps == noErr && pPtr != NULL && pLen > 0 && pos + 4 + pLen <= cap) {
				memcpy(dst + pos, startCode, 4);
				pos += 4;
				memcpy(dst + pos, pPtr, pLen);
				pos += pLen;
			}
		}
	}

	size_t off = 0;
	while (off + (size_t)nalHeaderLen <= blockLen) {
		size_t nalLen = deskpeer_read_be(src + off, nalHeaderLen);
		off += (size_t)nalHeaderLen;
		if (nalLen == 0 || off + nalLen > blockLen) {
			break;
		}
		if (pos + 4 + nalLen > cap) {
			size_t newCap = (pos + 4 + nalLen) * 2;
			uint8_t *nb = (uint8_t *)realloc(dst, newCap);
			if (!nb) {
				free(dst);
				free(scratch);
				return NULL;
			}
			dst = nb;
			cap = newCap;
		}
		memcpy(dst + pos, startCode, 4);
		pos += 4;
		memcpy(dst + pos, src + off, nalLen);
		pos += nalLen;
		off += nalLen;
	}

	free(scratch);
	if (pos == 0) {
		free(dst);
		return NULL;
	}
	*outLen = pos;
	return dst;
}

static void deskpeer_vt_encode_cb(
	void *outputCallbackRefCon,
	void *sourceFrameRefCon,
	OSStatus status,
	VTEncodeInfoFlags infoFlags,
	CMSampleBufferRef sampleBuffer
) {
	(void)outputCallbackRefCon;
	DeskPeerVTEncodeJob *job = (DeskPeerVTEncodeJob *)sourceFrameRefCon;
	if (!job) return;
	uint8_t *buf = NULL;
	size_t len = 0;
	int isKey = 0;
	if (status == noErr && sampleBuffer != NULL && !(infoFlags & kVTEncodeInfo_FrameDropped)) {
		isKey = 1;
		CFArrayRef attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, false);
		if (attachments != NULL && CFArrayGetCount(attachments) > 0) {
			CFDictionaryRef dict = (CFDictionaryRef)CFArrayGetValueAtIndex(attachments, 0);
			if (dict != NULL && CFDictionaryContainsKey(dict, kCMSampleAttachmentKey_NotSync)) {
				CFBooleanRef notSync = (CFBooleanRef)CFDictionaryGetValue(dict, kCMSampleAttachmentKey_NotSync);
				if (notSync != NULL && CFBooleanGetValue(notSync)) {
					isKey = 0;
				}
			}
		}
		buf = deskpeer_extract_annexb(sampleBuffer, job->codec, isKey, &len);
	}
	pthread_mutex_lock(&job->mu);
	if (job->abandoned) {
		pthread_mutex_unlock(&job->mu);
		if (buf) free(buf);
		deskpeer_vt_encode_job_release(job);
		return;
	}
	job->status = status;
	job->isKeyframe = isKey;
	job->buf = buf;
	job->len = len;
	job->done = 1;
	pthread_cond_signal(&job->cond);
	pthread_mutex_unlock(&job->mu);
	deskpeer_vt_encode_job_release(job);
}

static OSStatus deskpeer_set_cf_int(VTSessionRef s, CFStringRef key, int val) {
	CFNumberRef n = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &val);
	if (!n) return -1;
	OSStatus st = VTSessionSetProperty(s, key, n);
	CFRelease(n);
	return st;
}

static OSStatus deskpeer_set_cf_i64(VTSessionRef s, CFStringRef key, int64_t val) {
	CFNumberRef n = CFNumberCreate(kCFAllocatorDefault, kCFNumberSInt64Type, &val);
	if (!n) return -1;
	OSStatus st = VTSessionSetProperty(s, key, n);
	CFRelease(n);
	return st;
}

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
) {
	@autoreleasepool {
	if (statusOut) *statusOut = 0;
	CMVideoCodecType cmCodec = 0;
	if (codec == DESKPEER_VT_CODEC_H264) {
		if (chroma444) {
			if (statusOut) *statusOut = kVTPropertyNotSupportedErr;
			return NULL;
		}
		cmCodec = kCMVideoCodecType_H264;
	} else if (codec == DESKPEER_VT_CODEC_HEVC) {
		cmCodec = kCMVideoCodecType_HEVC;
	} else {
		if (statusOut) *statusOut = kVTCouldNotFindVideoEncoderErr;
		return NULL;
	}

	CFMutableDictionaryRef encSpec = CFDictionaryCreateMutable(kCFAllocatorDefault, 4, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(encSpec, kVTVideoEncoderSpecification_EnableHardwareAcceleratedVideoEncoder, kCFBooleanTrue);
	CFDictionarySetValue(encSpec, kVTVideoEncoderSpecification_RequireHardwareAcceleratedVideoEncoder, kCFBooleanTrue);

	CFMutableDictionaryRef srcAttrs = CFDictionaryCreateMutable(kCFAllocatorDefault, 4, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	OSType srcFmt = chroma444 ? kCVPixelFormatType_444YpCbCr8BiPlanarVideoRange : kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange;
	CFNumberRef fmtNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberSInt32Type, &srcFmt);
	CFDictionaryRef ioProps = CFDictionaryCreate(kCFAllocatorDefault, NULL, NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(srcAttrs, kCVPixelBufferPixelFormatTypeKey, fmtNum);
	CFDictionarySetValue(srcAttrs, kCVPixelBufferIOSurfacePropertiesKey, ioProps);
	CFDictionarySetValue(srcAttrs, kCVPixelBufferMetalCompatibilityKey, kCFBooleanTrue);
	CFRelease(fmtNum);
	CFRelease(ioProps);

	VTCompressionSessionRef session = NULL;
	OSStatus st = VTCompressionSessionCreate(
		kCFAllocatorDefault,
		(int32_t)width,
		(int32_t)height,
		cmCodec,
		encSpec,
		srcAttrs,
		kCFAllocatorDefault,
		deskpeer_vt_encode_cb,
		NULL,
		&session
	);
	CFRelease(encSpec);
	CFRelease(srcAttrs);

	if (st != noErr || session == NULL) {
		if (statusOut) *statusOut = (int)st;
		return NULL;
	}

	CFTypeRef usingHW = NULL;
	OSStatus hwSt = VTSessionCopyProperty(session, kVTCompressionPropertyKey_UsingHardwareAcceleratedVideoEncoder, kCFAllocatorDefault, &usingHW);
	int isHW = (hwSt == noErr && usingHW != NULL && CFGetTypeID(usingHW) == CFBooleanGetTypeID() && CFBooleanGetValue((CFBooleanRef)usingHW));
	if (usingHW != NULL) {
		CFRelease(usingHW);
	}
	if (!isHW) {
		VTCompressionSessionInvalidate(session);
		CFRelease(session);
		if (statusOut) *statusOut = kVTCouldNotFindVideoEncoderErr;
		return NULL;
	}

	if (chroma444) {
		OSStatus pSt = VTSessionSetProperty(session, kVTCompressionPropertyKey_ProfileLevel, CFSTR("HEVC_Main444_AutoLevel"));
		if (pSt != noErr) {
			VTCompressionSessionInvalidate(session);
			CFRelease(session);
			if (statusOut) *statusOut = (int)pSt;
			return NULL;
		}
	} else if (codec == DESKPEER_VT_CODEC_H264) {
		VTSessionSetProperty(session, kVTCompressionPropertyKey_ProfileLevel, kVTProfileLevel_H264_High_AutoLevel);
	} else {
		VTSessionSetProperty(session, kVTCompressionPropertyKey_ProfileLevel, kVTProfileLevel_HEVC_Main_AutoLevel);
	}

	VTSessionSetProperty(session, kVTCompressionPropertyKey_RealTime, kCFBooleanTrue);
	VTSessionSetProperty(session, kVTCompressionPropertyKey_AllowFrameReordering, kCFBooleanFalse);
	if (lowLatency) {
		deskpeer_set_cf_int(session, kVTCompressionPropertyKey_MaxFrameDelayCount, 0);
		if (@available(macOS 11.0, *)) {
			VTSessionSetProperty(session, kVTCompressionPropertyKey_PrioritizeEncodingSpeedOverQuality, kCFBooleanTrue);
		}
	}
	if (fps > 0) {
		deskpeer_set_cf_int(session, kVTCompressionPropertyKey_ExpectedFrameRate, fps);
	}
	if (intraRefreshFrames > 0) {
		deskpeer_set_cf_int(session, kVTCompressionPropertyKey_MaxKeyFrameInterval, intraRefreshFrames);
	}

	DeskPeerVTEncoder *enc = (DeskPeerVTEncoder *)calloc(1, sizeof(DeskPeerVTEncoder));
	enc->session = session;
	enc->codec = codec;
	enc->width = width;
	enc->height = height;
	enc->chroma444 = chroma444;
	enc->fps = fps > 0 ? fps : 60;

	if (bitrateBps > 0) {
		deskpeer_vt_encoder_set_bitrate(enc, bitrateBps, maxBitrateBps);
	}

	st = VTCompressionSessionPrepareToEncodeFrames(session);
	if (st != noErr) {
		deskpeer_vt_encoder_destroy(enc);
		if (statusOut) *statusOut = (int)st;
		return NULL;
	}
	return enc;
	}
}

int deskpeer_vt_encoder_set_bitrate(void *handle, int64_t bitrateBps, int64_t maxBitrateBps) {
	@autoreleasepool {
		DeskPeerVTEncoder *enc = (DeskPeerVTEncoder *)handle;
		if (!enc || !enc->session || bitrateBps <= 0) return -1;
		OSStatus st = deskpeer_set_cf_i64(enc->session, kVTCompressionPropertyKey_AverageBitRate, bitrateBps);
		int64_t peak = maxBitrateBps > bitrateBps ? maxBitrateBps : bitrateBps;
		int64_t bytesPerSec = peak / 8;
		if (bytesPerSec < 16384) bytesPerSec = 16384;
		double sec = 1.0;
		CFNumberRef nBytes = CFNumberCreate(kCFAllocatorDefault, kCFNumberSInt64Type, &bytesPerSec);
		CFNumberRef nSec = CFNumberCreate(kCFAllocatorDefault, kCFNumberDoubleType, &sec);
		const void *vals[2] = {nBytes, nSec};
		CFArrayRef limits = CFArrayCreate(kCFAllocatorDefault, vals, 2, &kCFTypeArrayCallBacks);
		if (limits) {
			VTSessionSetProperty(enc->session, kVTCompressionPropertyKey_DataRateLimits, limits);
			CFRelease(limits);
		}
		if (nBytes) CFRelease(nBytes);
		if (nSec) CFRelease(nSec);
		return (int)st;
	}
}

int deskpeer_vt_encoder_set_max_keyframe_interval(void *handle, int periodFrames) {
	@autoreleasepool {
		DeskPeerVTEncoder *enc = (DeskPeerVTEncoder *)handle;
		if (!enc || !enc->session) return -1;
		if (periodFrames <= 0) {
			return (int)deskpeer_set_cf_int(enc->session, kVTCompressionPropertyKey_MaxKeyFrameInterval, 0);
		}
		return (int)deskpeer_set_cf_int(enc->session, kVTCompressionPropertyKey_MaxKeyFrameInterval, periodFrames);
	}
}

static CVPixelBufferRef deskpeer_wrap_cpu_planes(
	DeskPeerVTEncoder *enc,
	int pixFmt,
	const uint8_t *p0, int s0,
	const uint8_t *p1, int s1,
	int w, int h
) {
	OSType cvFmt = deskpeer_cv_fmt_for_pix(pixFmt);
	if (cvFmt == 0 || !p0 || s0 <= 0) return NULL;
	if (enc->pool == NULL || enc->poolFmt != cvFmt || enc->poolW != w || enc->poolH != h) {
		if (enc->pool != NULL) {
			CVPixelBufferPoolRelease(enc->pool);
			enc->pool = NULL;
		}
		CFMutableDictionaryRef pbAttrs = CFDictionaryCreateMutable(kCFAllocatorDefault, 5, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
		CFNumberRef numW = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &w);
		CFNumberRef numH = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &h);
		CFNumberRef numF = CFNumberCreate(kCFAllocatorDefault, kCFNumberSInt32Type, &cvFmt);
		CFDictionaryRef ioProps = CFDictionaryCreate(kCFAllocatorDefault, NULL, NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
		CFDictionarySetValue(pbAttrs, kCVPixelBufferWidthKey, numW);
		CFDictionarySetValue(pbAttrs, kCVPixelBufferHeightKey, numH);
		CFDictionarySetValue(pbAttrs, kCVPixelBufferPixelFormatTypeKey, numF);
		CFDictionarySetValue(pbAttrs, kCVPixelBufferIOSurfacePropertiesKey, ioProps);
		CFDictionarySetValue(pbAttrs, kCVPixelBufferMetalCompatibilityKey, kCFBooleanTrue);
		CFRelease(numW);
		CFRelease(numH);
		CFRelease(numF);
		CFRelease(ioProps);
		CVPixelBufferPoolCreate(kCFAllocatorDefault, NULL, pbAttrs, &enc->pool);
		CFRelease(pbAttrs);
		enc->poolFmt = cvFmt;
		enc->poolW = w;
		enc->poolH = h;
	}
	if (!enc->pool) return NULL;

	CVPixelBufferRef pb = NULL;
	if (CVPixelBufferPoolCreatePixelBuffer(kCFAllocatorDefault, enc->pool, &pb) != kCVReturnSuccess || !pb) {
		return NULL;
	}
	if (CVPixelBufferLockBaseAddress(pb, 0) != kCVReturnSuccess) {
		CVPixelBufferRelease(pb);
		return NULL;
	}
	int copyOK = 0;
	if (pixFmt == DESKPEER_PIX_BGRA || pixFmt == DESKPEER_PIX_RGBA || pixFmt == DESKPEER_PIX_AYUV) {
		uint8_t *dst = (uint8_t *)CVPixelBufferGetBaseAddress(pb);
		size_t dstStride = CVPixelBufferGetBytesPerRow(pb);
		size_t rowBytes = (size_t)w * 4;
		if (dst && dstStride >= rowBytes && (size_t)s0 >= rowBytes) {
			for (int y = 0; y < h; y++) {
				memcpy(dst + (size_t)y * dstStride, p0 + (size_t)y * (size_t)s0, rowBytes);
			}
			copyOK = 1;
		}
	} else if (pixFmt == DESKPEER_PIX_NV12 || pixFmt == DESKPEER_PIX_Y444) {
		uint8_t *yDst = (uint8_t *)CVPixelBufferGetBaseAddressOfPlane(pb, 0);
		size_t yDstStride = CVPixelBufferGetBytesPerRowOfPlane(pb, 0);
		uint8_t *uvDst = (CVPixelBufferGetPlaneCount(pb) >= 2) ? (uint8_t *)CVPixelBufferGetBaseAddressOfPlane(pb, 1) : NULL;
		size_t uvDstStride = (CVPixelBufferGetPlaneCount(pb) >= 2) ? CVPixelBufferGetBytesPerRowOfPlane(pb, 1) : 0;
		int uvH = (pixFmt == DESKPEER_PIX_NV12) ? ((h + 1) / 2) : h;
		size_t uvRowBytes = (pixFmt == DESKPEER_PIX_NV12) ? (size_t)w : (size_t)w * 2;
		if (yDst && yDstStride >= (size_t)w && (size_t)s0 >= (size_t)w &&
		    p1 && s1 > 0 && uvDst && uvDstStride >= uvRowBytes && (size_t)s1 >= uvRowBytes) {
			for (int y = 0; y < h; y++) {
				memcpy(yDst + (size_t)y * yDstStride, p0 + (size_t)y * (size_t)s0, (size_t)w);
			}
			for (int y = 0; y < uvH; y++) {
				memcpy(uvDst + (size_t)y * uvDstStride, p1 + (size_t)y * (size_t)s1, uvRowBytes);
			}
			copyOK = 1;
		}
	}
	CVPixelBufferUnlockBaseAddress(pb, 0);
	if (!copyOK) {
		CVPixelBufferRelease(pb);
		return NULL;
	}
	return pb;
}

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
) {
	@autoreleasepool {
	(void)plane2;
	(void)stride2;
	if (outBuf) *outBuf = NULL;
	if (outLen) *outLen = 0;
	if (isKeyframeOut) *isKeyframeOut = 0;
	if (statusOut) *statusOut = 0;

	DeskPeerVTEncoder *enc = (DeskPeerVTEncoder *)handle;
	if (!enc || !enc->session) return -1;

	CVPixelBufferRef pb = NULL;
	int releasePB = 0;
	if (nativePixelBuffer != 0) {
		CFTypeRef ref = (CFTypeRef)nativePixelBuffer;
		if (CFGetTypeID(ref) != CVPixelBufferGetTypeID()) {
			return -2;
		}
		pb = (CVPixelBufferRef)ref;
	} else {
		pb = deskpeer_wrap_cpu_planes(enc, pixFmt, plane0, stride0, plane1, stride1, width, height);
		if (!pb) return -3;
		releasePB = 1;
	}

	(void)forceLTRRefresh;
	CFMutableDictionaryRef frameProps = NULL;
	if (forceIDR) {
		frameProps = CFDictionaryCreateMutable(kCFAllocatorDefault, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
		CFDictionarySetValue(frameProps, kVTEncodeFrameOptionKey_ForceKeyFrame, kCFBooleanTrue);
	}

	DeskPeerVTEncodeJob *job = (DeskPeerVTEncodeJob *)calloc(1, sizeof(DeskPeerVTEncodeJob));
	if (!job) {
		if (releasePB) CVPixelBufferRelease(pb);
		if (frameProps) CFRelease(frameProps);
		return -3;
	}
	pthread_mutex_init(&job->mu, NULL);
	pthread_cond_init(&job->cond, NULL);
	job->refs = 2;
	job->codec = enc->codec;

	CMTime pts = CMTimeMake(ptsNs, 1000000000);
	CMTime dur = CMTimeMake(1, enc->fps > 0 ? enc->fps : 60);
	VTEncodeInfoFlags flags = 0;
	OSStatus st = VTCompressionSessionEncodeFrame(enc->session, pb, pts, dur, frameProps, job, &flags);
	if (frameProps) CFRelease(frameProps);
	if (releasePB) CVPixelBufferRelease(pb);
	if (st != noErr) {
		if (statusOut) *statusOut = (int)st;
		// Callback will not fire on synchronous submission failure; drop callback ref too.
		pthread_mutex_lock(&job->mu);
		job->refs--;
		pthread_mutex_unlock(&job->mu);
		deskpeer_vt_encode_job_release(job);
		return -4;
	}

	// Ensure synchronous completion before returning.
	VTCompressionSessionCompleteFrames(enc->session, pts);
	pthread_mutex_lock(&job->mu);
	if (!job->done) {
		struct timeval tv;
		gettimeofday(&tv, NULL);
		struct timespec ts;
		ts.tv_sec = tv.tv_sec + 2;
		ts.tv_nsec = (long)tv.tv_usec * 1000L;
		while (!job->done) {
			int wrc = pthread_cond_timedwait(&job->cond, &job->mu, &ts);
			if (wrc == ETIMEDOUT) break;
		}
	}
	int rc = 0;
	if (!job->done) {
		job->abandoned = 1;
		rc = -6;
	} else if (job->status != noErr) {
		if (statusOut) *statusOut = (int)job->status;
		rc = -5;
	} else if (job->buf != NULL && job->len > 0) {
		if (outBuf) {
			*outBuf = job->buf;
			job->buf = NULL;
		}
		if (outLen) *outLen = job->len;
		if (isKeyframeOut) *isKeyframeOut = job->isKeyframe;
	}
	pthread_mutex_unlock(&job->mu);
	deskpeer_vt_encode_job_release(job);
	return rc;
	}
}

void deskpeer_vt_encoder_destroy(void *handle) {
	@autoreleasepool {
		DeskPeerVTEncoder *enc = (DeskPeerVTEncoder *)handle;
		if (!enc) return;
		if (enc->session) {
			VTCompressionSessionCompleteFrames(enc->session, kCMTimeInvalid);
			VTCompressionSessionInvalidate(enc->session);
			CFRelease(enc->session);
			enc->session = NULL;
		}
		if (enc->pool) {
			CVPixelBufferPoolRelease(enc->pool);
			enc->pool = NULL;
		}
		free(enc);
	}
}

void deskpeer_vt_free(void *ptr) {
	free(ptr);
}
