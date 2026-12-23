//go:build darwin && cgo

#include "darwin_vt_cgo.h"

#include <CoreFoundation/CoreFoundation.h>
#include <CoreMedia/CoreMedia.h>
#include <CoreVideo/CoreVideo.h>
#include <IOSurface/IOSurface.h>
#include <VideoToolbox/VideoToolbox.h>
#include <limits.h>
#include <stdlib.h>
#include <string.h>

#ifndef kCMVideoCodecType_AV1
#define kCMVideoCodecType_AV1 ((CMVideoCodecType)0x61763031)
#endif

typedef struct {
	OSStatus status;
	CVImageBufferRef image;
} DeskPeerVTDecodeJob;

typedef struct {
	int codec;
	int width;
	int height;
	int chroma444;
	int lowLatency;
	VTDecompressionSessionRef session;
	CMFormatDescriptionRef fmtDesc;
	uint8_t *sps;
	size_t spsLen;
	uint8_t *pps;
	size_t ppsLen;
	uint8_t *vps;
	size_t vpsLen;
	uint8_t *av1c;
	size_t av1cLen;
} DeskPeerVTDecoder;

static void deskpeer_vt_decode_cb(
	void *decompressionOutputRefCon,
	void *sourceFrameRefCon,
	OSStatus status,
	VTDecodeInfoFlags infoFlags,
	CVImageBufferRef imageBuffer,
	CMTime presentationTimeStamp,
	CMTime presentationDuration
) {
	(void)decompressionOutputRefCon;
	(void)infoFlags;
	(void)presentationTimeStamp;
	(void)presentationDuration;
	DeskPeerVTDecodeJob *job = (DeskPeerVTDecodeJob *)sourceFrameRefCon;
	if (!job) return;
	job->status = status;
	if (status == noErr && imageBuffer != NULL) {
		CFRetain(imageBuffer);
		job->image = imageBuffer;
	}
}

static int deskpeer_vt_session_is_hw(VTDecompressionSessionRef session) {
	if (!session) return 0;
	CFTypeRef usingHW = NULL;
	OSStatus st = VTSessionCopyProperty(session, kVTDecompressionPropertyKey_UsingHardwareAcceleratedVideoDecoder, kCFAllocatorDefault, &usingHW);
	int isHW = (st == noErr && usingHW != NULL && CFGetTypeID(usingHW) == CFBooleanGetTypeID() && CFBooleanGetValue((CFBooleanRef)usingHW));
	if (usingHW != NULL) {
		CFRelease(usingHW);
	}
	return isHW;
}

static int deskpeer_vt_probe_hevc_444_hw_decode(int *statusOut) {
	static const uint8_t vps[] = {
		0x40,0x01,0x0c,0x01,0xff,0xff,0x04,0x08,0x00,0x00,0x03,0x00,0x9e,0x08,0x00,0x00,0x03,0x00,0x00,0x1e,0x95,0x98,0x09
	};
	static const uint8_t sps[] = {
		0x42,0x01,0x01,0x04,0x08,0x00,0x00,0x03,0x00,0x9e,0x08,0x00,0x00,0x03,0x00,0x00,0x1e,0x90,0x04,0x10,0x20,0xb2,0xca,0xcd,0x24,0x99,0x5e,0x02,0xd0,0x10,0x00,0x00,0x03,0x00,0x10,0x00,0x00,0x03,0x01,0x90,0x80
	};
	static const uint8_t pps[] = {
		0x44,0x01,0xc1,0x72,0x86,0x0c,0x42,0x24
	};
	const uint8_t *ptrs[3] = {vps, sps, pps};
	size_t sizes[3] = {sizeof(vps), sizeof(sps), sizeof(pps)};
	CMFormatDescriptionRef fmt = NULL;
	OSStatus st = CMVideoFormatDescriptionCreateFromHEVCParameterSets(kCFAllocatorDefault, 3, ptrs, sizes, 4, NULL, &fmt);
	if (st != noErr || !fmt) {
		if (statusOut) *statusOut = (int)st;
		return 0;
	}

	CFMutableDictionaryRef decSpec = CFDictionaryCreateMutable(kCFAllocatorDefault, 2, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(decSpec, kVTVideoDecoderSpecification_EnableHardwareAcceleratedVideoDecoder, kCFBooleanTrue);
	CFDictionarySetValue(decSpec, kVTVideoDecoderSpecification_RequireHardwareAcceleratedVideoDecoder, kCFBooleanTrue);

	CFMutableDictionaryRef dstAttrs = CFDictionaryCreateMutable(kCFAllocatorDefault, 4, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	OSType outFmt = kCVPixelFormatType_444YpCbCr8BiPlanarVideoRange;
	CFNumberRef fmtNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberSInt32Type, &outFmt);
	CFDictionaryRef ioProps = CFDictionaryCreate(kCFAllocatorDefault, NULL, NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(dstAttrs, kCVPixelBufferPixelFormatTypeKey, fmtNum);
	CFDictionarySetValue(dstAttrs, kCVPixelBufferIOSurfacePropertiesKey, ioProps);
	CFDictionarySetValue(dstAttrs, kCVPixelBufferMetalCompatibilityKey, kCFBooleanTrue);
	CFRelease(fmtNum);
	CFRelease(ioProps);

	VTDecompressionOutputCallbackRecord cbRec;
	cbRec.decompressionOutputCallback = deskpeer_vt_decode_cb;
	cbRec.decompressionOutputRefCon = NULL;

	VTDecompressionSessionRef session = NULL;
	st = VTDecompressionSessionCreate(kCFAllocatorDefault, fmt, decSpec, dstAttrs, &cbRec, &session);
	CFRelease(decSpec);
	CFRelease(dstAttrs);
	CFRelease(fmt);

	if (st != noErr || !session) {
		if (statusOut) *statusOut = (int)st;
		return 0;
	}
	int isHW = deskpeer_vt_session_is_hw(session);
	VTDecompressionSessionInvalidate(session);
	CFRelease(session);
	if (!isHW && statusOut) {
		*statusOut = kVTCouldNotFindVideoDecoderErr;
	}
	return isHW;
}

void *deskpeer_vt_decoder_create(int codec, int width, int height, int chroma444, int lowLatency, int *statusOut) {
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
		} else if (codec == DESKPEER_VT_CODEC_AV1) {
			if (chroma444) {
				if (statusOut) *statusOut = kVTPropertyNotSupportedErr;
				return NULL;
			}
			cmCodec = kCMVideoCodecType_AV1;
		} else {
			if (statusOut) *statusOut = kVTCouldNotFindVideoDecoderErr;
			return NULL;
		}
		if (!VTIsHardwareDecodeSupported(cmCodec)) {
			if (statusOut) *statusOut = kVTCouldNotFindVideoDecoderErr;
			return NULL;
		}
		if (codec == DESKPEER_VT_CODEC_HEVC && chroma444) {
			if (!deskpeer_vt_probe_hevc_444_hw_decode(statusOut)) {
				return NULL;
			}
		}
		DeskPeerVTDecoder *dec = (DeskPeerVTDecoder *)calloc(1, sizeof(DeskPeerVTDecoder));
		dec->codec = codec;
		dec->width = width;
		dec->height = height;
		dec->chroma444 = chroma444;
		dec->lowLatency = lowLatency;
		return dec;
	}
}

static int deskpeer_find_start_code(const uint8_t *data, size_t len, size_t from, size_t *scStart, size_t *scLen) {
	for (size_t i = from; i + 2 < len; i++) {
		if (data[i] == 0 && data[i + 1] == 0) {
			if (data[i + 2] == 1) {
				*scStart = i;
				*scLen = 3;
				return 1;
			}
			if (i + 3 < len && data[i + 2] == 0 && data[i + 3] == 1) {
				*scStart = i;
				*scLen = 4;
				return 1;
			}
		}
	}
	return 0;
}

static int deskpeer_bytes_changed(const uint8_t *oldBuf, size_t oldLen, const uint8_t *newBuf, size_t newLen) {
	if (oldLen != newLen) return 1;
	if (oldLen == 0) return 0;
	return memcmp(oldBuf, newBuf, newLen) != 0;
}

static void deskpeer_replace_buf(uint8_t **dst, size_t *dstLen, const uint8_t *src, size_t srcLen) {
	free(*dst);
	*dst = (uint8_t *)malloc(srcLen);
	if (*dst) {
		memcpy(*dst, src, srcLen);
		*dstLen = srcLen;
	} else {
		*dstLen = 0;
	}
}

static OSStatus deskpeer_vt_ensure_session(DeskPeerVTDecoder *dec, CMFormatDescriptionRef fmtDesc) {
	if (dec->session != NULL && VTDecompressionSessionCanAcceptFormatDescription(dec->session, fmtDesc)) {
		return noErr;
	}
	if (dec->session != NULL) {
		VTDecompressionSessionWaitForAsynchronousFrames(dec->session);
		VTDecompressionSessionInvalidate(dec->session);
		CFRelease(dec->session);
		dec->session = NULL;
	}

	CFMutableDictionaryRef decSpec = CFDictionaryCreateMutable(kCFAllocatorDefault, 2, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(decSpec, kVTVideoDecoderSpecification_EnableHardwareAcceleratedVideoDecoder, kCFBooleanTrue);
	CFDictionarySetValue(decSpec, kVTVideoDecoderSpecification_RequireHardwareAcceleratedVideoDecoder, kCFBooleanTrue);

	CFMutableDictionaryRef dstAttrs = CFDictionaryCreateMutable(kCFAllocatorDefault, 4, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	BOOL fullRange = NO;
	CFTypeRef fullRangeExt = CMFormatDescriptionGetExtension(fmtDesc, kCMFormatDescriptionExtension_FullRangeVideo);
	if (fullRangeExt != NULL && CFGetTypeID(fullRangeExt) == CFBooleanGetTypeID()) {
		fullRange = CFBooleanGetValue((CFBooleanRef)fullRangeExt);
	}
	OSType outFmt;
	if (dec->chroma444) {
		outFmt = fullRange ? kCVPixelFormatType_444YpCbCr8BiPlanarFullRange : kCVPixelFormatType_444YpCbCr8BiPlanarVideoRange;
	} else {
		outFmt = fullRange ? kCVPixelFormatType_420YpCbCr8BiPlanarFullRange : kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange;
	}
	CFNumberRef fmtNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberSInt32Type, &outFmt);
	CFDictionaryRef ioProps = CFDictionaryCreate(kCFAllocatorDefault, NULL, NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(dstAttrs, kCVPixelBufferPixelFormatTypeKey, fmtNum);
	CFDictionarySetValue(dstAttrs, kCVPixelBufferIOSurfacePropertiesKey, ioProps);
	CFDictionarySetValue(dstAttrs, kCVPixelBufferMetalCompatibilityKey, kCFBooleanTrue);
	CFRelease(fmtNum);
	CFRelease(ioProps);

	VTDecompressionOutputCallbackRecord cbRec;
	cbRec.decompressionOutputCallback = deskpeer_vt_decode_cb;
	cbRec.decompressionOutputRefCon = dec;

	VTDecompressionSessionRef session = NULL;
	OSStatus st = VTDecompressionSessionCreate(
		kCFAllocatorDefault,
		fmtDesc,
		decSpec,
		dstAttrs,
		&cbRec,
		&session
	);
	CFRelease(decSpec);
	CFRelease(dstAttrs);

	if (st == noErr && session != NULL) {
		if (!deskpeer_vt_session_is_hw(session)) {
			VTDecompressionSessionInvalidate(session);
			CFRelease(session);
			return kVTCouldNotFindVideoDecoderErr;
		}
		if (dec->lowLatency) {
			VTSessionSetProperty(session, kVTDecompressionPropertyKey_RealTime, kCFBooleanTrue);
		}
		dec->session = session;
	}
	return st;
}

static CFStringRef deskpeer_vt_av1_primaries(int cp) {
	switch (cp) {
	case 5:
		return kCMFormatDescriptionColorPrimaries_EBU_3213;
	case 6:
		return kCMFormatDescriptionColorPrimaries_SMPTE_C;
	case 9:
		return kCMFormatDescriptionColorPrimaries_ITU_R_2020;
	default:
		return kCMFormatDescriptionColorPrimaries_ITU_R_709_2;
	}
}

static CFStringRef deskpeer_vt_av1_transfer(int tc) {
	switch (tc) {
	case 13:
		return kCMFormatDescriptionTransferFunction_sRGB;
	case 16:
		return kCMFormatDescriptionTransferFunction_SMPTE_ST_2084_PQ;
	case 18:
		return kCMFormatDescriptionTransferFunction_ITU_R_2100_HLG;
	default:
		return kCMFormatDescriptionTransferFunction_ITU_R_709_2;
	}
}

static CFStringRef deskpeer_vt_av1_matrix(int mc) {
	switch (mc) {
	case 5:
	case 6:
		return kCMFormatDescriptionYCbCrMatrix_ITU_R_601_4;
	case 9:
		return kCMFormatDescriptionYCbCrMatrix_ITU_R_2020;
	default:
		return kCMFormatDescriptionYCbCrMatrix_ITU_R_709_2;
	}
}

static OSStatus deskpeer_vt_create_av1_format_desc(
	const uint8_t *av1c,
	size_t av1cLen,
	int width,
	int height,
	int fullRange,
	int cp,
	int tc,
	int mc,
	CMFormatDescriptionRef *fmtOut
) {
	if (!av1c || av1cLen < 4 || width <= 0 || height <= 0 || !fmtOut) {
		return kCMFormatDescriptionError_InvalidParameter;
	}
	CFDataRef av1cData = CFDataCreate(kCFAllocatorDefault, av1c, (CFIndex)av1cLen);
	if (!av1cData) {
		return kCMFormatDescriptionError_AllocationFailed;
	}
	CFMutableDictionaryRef atoms = CFDictionaryCreateMutable(
		kCFAllocatorDefault, 1,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks
	);
	CFDictionarySetValue(atoms, CFSTR("av1C"), av1cData);
	CFRelease(av1cData);

	CFMutableDictionaryRef exts = CFDictionaryCreateMutable(
		kCFAllocatorDefault, 5,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks
	);
	CFDictionarySetValue(exts, kCMFormatDescriptionExtension_SampleDescriptionExtensionAtoms, atoms);
	CFDictionarySetValue(exts, kCMFormatDescriptionExtension_FullRangeVideo, fullRange ? kCFBooleanTrue : kCFBooleanFalse);
	CFDictionarySetValue(exts, kCMFormatDescriptionExtension_ColorPrimaries, deskpeer_vt_av1_primaries(cp));
	CFDictionarySetValue(exts, kCMFormatDescriptionExtension_TransferFunction, deskpeer_vt_av1_transfer(tc));
	CFDictionarySetValue(exts, kCMFormatDescriptionExtension_YCbCrMatrix, deskpeer_vt_av1_matrix(mc));
	CFRelease(atoms);

	OSStatus st = CMVideoFormatDescriptionCreate(
		kCFAllocatorDefault,
		kCMVideoCodecType_AV1,
		(int32_t)width,
		(int32_t)height,
		exts,
		fmtOut
	);
	CFRelease(exts);
	return st;
}

// deskpeer_vt_decode_owned_block decodes a CFAllocatorDefault-allocated sample
// buffer and ALWAYS takes ownership of sampleBuf (freeing it on error or via
// CMBlockBuffer release).
static int deskpeer_vt_decode_owned_block(
	DeskPeerVTDecoder *dec,
	uint8_t *sampleBuf,
	size_t sampleLen,
	int64_t ptsNs,
	uintptr_t *pixelBufferOut,
	int *widthOut,
	int *heightOut,
	int *pixFmtOut,
	int *statusOut
) {
	CMBlockBufferRef block = NULL;
	OSStatus st = CMBlockBufferCreateWithMemoryBlock(
		kCFAllocatorDefault,
		sampleBuf,
		sampleLen,
		kCFAllocatorDefault,
		NULL,
		0,
		sampleLen,
		0,
		&block
	);
	if (st != noErr || !block) {
		CFAllocatorDeallocate(kCFAllocatorDefault, sampleBuf);
		if (statusOut) *statusOut = (int)st;
		return -5;
	}

	CMSampleBufferRef sample = NULL;
	CMSampleTimingInfo timing;
	timing.duration = kCMTimeInvalid;
	timing.presentationTimeStamp = CMTimeMake(ptsNs, 1000000000);
	timing.decodeTimeStamp = kCMTimeInvalid;
	size_t sampleSize = sampleLen;
	st = CMSampleBufferCreateReady(kCFAllocatorDefault, block, dec->fmtDesc, 1, 1, &timing, 1, &sampleSize, &sample);
	CFRelease(block);
	if (st != noErr || !sample) {
		if (statusOut) *statusOut = (int)st;
		return -6;
	}

	DeskPeerVTDecodeJob job;
	job.status = noErr;
	job.image = NULL;
	VTDecodeInfoFlags infoFlags = 0;
	st = VTDecompressionSessionDecodeFrame(dec->session, sample, 0, &job, &infoFlags);
	CFRelease(sample);
	if (st != noErr) {
		if (job.image) CFRelease(job.image);
		if (statusOut) *statusOut = (int)st;
		return -7;
	}
	if (job.status != noErr) {
		if (job.image) CFRelease(job.image);
		if (statusOut) *statusOut = (int)job.status;
		return -8;
	}

	if (job.image != NULL) {
		CVPixelBufferRef pb = (CVPixelBufferRef)job.image;
		if (pixelBufferOut) *pixelBufferOut = (uintptr_t)pb;
		if (widthOut) *widthOut = (int)CVPixelBufferGetWidth(pb);
		if (heightOut) *heightOut = (int)CVPixelBufferGetHeight(pb);
		OSType pf = CVPixelBufferGetPixelFormatType(pb);
		if (pixFmtOut) {
			if (pf == kCVPixelFormatType_32BGRA) *pixFmtOut = DESKPEER_PIX_BGRA;
			else if (pf == kCVPixelFormatType_32RGBA) *pixFmtOut = DESKPEER_PIX_RGBA;
			else if (pf == kCVPixelFormatType_4444AYpCbCr8) *pixFmtOut = DESKPEER_PIX_AYUV;
			else if (pf == kCVPixelFormatType_444YpCbCr8BiPlanarVideoRange || pf == kCVPixelFormatType_444YpCbCr8BiPlanarFullRange) *pixFmtOut = DESKPEER_PIX_Y444;
			else *pixFmtOut = DESKPEER_PIX_NV12;
		}
		return 1;
	}
	return 0;
}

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
) {
	@autoreleasepool {
	(void)isKeyframe;
	if (pixelBufferOut) *pixelBufferOut = 0;
	if (widthOut) *widthOut = 0;
	if (heightOut) *heightOut = 0;
	if (pixFmtOut) *pixFmtOut = DESKPEER_PIX_UNKNOWN;
	if (statusOut) *statusOut = 0;

	DeskPeerVTDecoder *dec = (DeskPeerVTDecoder *)handle;
	if (!dec || !annexB || annexBLen == 0) return -1;
	if (dec->codec == DESKPEER_VT_CODEC_AV1) {
		if (statusOut) *statusOut = kVTCouldNotFindVideoDecoderErr;
		return -2;
	}

	size_t avccCap = annexBLen + (annexBLen / 3) + 64;
	uint8_t *avccBuf = (uint8_t *)CFAllocatorAllocate(kCFAllocatorDefault, (CFIndex)avccCap, 0);
	if (!avccBuf) return -3;
	size_t avccLen = 0;
	int paramChanged = 0;

	size_t pos = 0;
	size_t scStart = 0, scLen = 0;
	while (deskpeer_find_start_code(annexB, annexBLen, pos, &scStart, &scLen)) {
		size_t nalStart = scStart + scLen;
		size_t nextStart = 0, nextScLen = 0;
		size_t nalEnd = annexBLen;
		if (deskpeer_find_start_code(annexB, annexBLen, nalStart, &nextStart, &nextScLen)) {
			nalEnd = nextStart;
		}
		pos = nalEnd;
		if (nalEnd <= nalStart) continue;
		const uint8_t *nal = annexB + nalStart;
		size_t nalLen = nalEnd - nalStart;

		if (dec->codec == DESKPEER_VT_CODEC_H264) {
			uint8_t nType = nal[0] & 0x1F;
			if (nType == 7) {
				if (deskpeer_bytes_changed(dec->sps, dec->spsLen, nal, nalLen)) {
					deskpeer_replace_buf(&dec->sps, &dec->spsLen, nal, nalLen);
					paramChanged = 1;
				}
				continue;
			}
			if (nType == 8) {
				if (deskpeer_bytes_changed(dec->pps, dec->ppsLen, nal, nalLen)) {
					deskpeer_replace_buf(&dec->pps, &dec->ppsLen, nal, nalLen);
					paramChanged = 1;
				}
				continue;
			}
			if (nType == 9) continue;
		} else if (dec->codec == DESKPEER_VT_CODEC_HEVC) {
			uint8_t nType = (nal[0] >> 1) & 0x3F;
			if (nType == 32) {
				if (deskpeer_bytes_changed(dec->vps, dec->vpsLen, nal, nalLen)) {
					deskpeer_replace_buf(&dec->vps, &dec->vpsLen, nal, nalLen);
					paramChanged = 1;
				}
				continue;
			}
			if (nType == 33) {
				if (deskpeer_bytes_changed(dec->sps, dec->spsLen, nal, nalLen)) {
					deskpeer_replace_buf(&dec->sps, &dec->spsLen, nal, nalLen);
					paramChanged = 1;
				}
				continue;
			}
			if (nType == 34) {
				if (deskpeer_bytes_changed(dec->pps, dec->ppsLen, nal, nalLen)) {
					deskpeer_replace_buf(&dec->pps, &dec->ppsLen, nal, nalLen);
					paramChanged = 1;
				}
				continue;
			}
			if (nType == 35) continue;
		}

		if (avccLen + 4 + nalLen > avccCap) {
			size_t newCap = avccLen + 4 + nalLen + (avccCap / 2) + 64;
			uint8_t *grown = (uint8_t *)CFAllocatorReallocate(kCFAllocatorDefault, avccBuf, (CFIndex)newCap, 0);
			if (!grown) {
				CFAllocatorDeallocate(kCFAllocatorDefault, avccBuf);
				return -3;
			}
			avccBuf = grown;
			avccCap = newCap;
		}
		avccBuf[avccLen + 0] = (uint8_t)((nalLen >> 24) & 0xFF);
		avccBuf[avccLen + 1] = (uint8_t)((nalLen >> 16) & 0xFF);
		avccBuf[avccLen + 2] = (uint8_t)((nalLen >> 8) & 0xFF);
		avccBuf[avccLen + 3] = (uint8_t)(nalLen & 0xFF);
		memcpy(avccBuf + avccLen + 4, nal, nalLen);
		avccLen += 4 + nalLen;
	}

	if (paramChanged || dec->fmtDesc == NULL || dec->session == NULL) {
		if (paramChanged || dec->fmtDesc == NULL) {
			CMFormatDescriptionRef newFmt = NULL;
			OSStatus fmtSt = -1;
			if (dec->codec == DESKPEER_VT_CODEC_H264 && dec->sps && dec->pps) {
				const uint8_t *ptrs[2] = {dec->sps, dec->pps};
				size_t sizes[2] = {dec->spsLen, dec->ppsLen};
				fmtSt = CMVideoFormatDescriptionCreateFromH264ParameterSets(kCFAllocatorDefault, 2, ptrs, sizes, 4, &newFmt);
			} else if (dec->codec == DESKPEER_VT_CODEC_HEVC && dec->vps && dec->sps && dec->pps) {
				const uint8_t *ptrs[3] = {dec->vps, dec->sps, dec->pps};
				size_t sizes[3] = {dec->vpsLen, dec->spsLen, dec->ppsLen};
				fmtSt = CMVideoFormatDescriptionCreateFromHEVCParameterSets(kCFAllocatorDefault, 3, ptrs, sizes, 4, NULL, &newFmt);
			}
			if (fmtSt == noErr && newFmt != NULL) {
				if (dec->fmtDesc) CFRelease(dec->fmtDesc);
				dec->fmtDesc = newFmt;
			}
		}
		if (dec->fmtDesc != NULL) {
			OSStatus sesSt = deskpeer_vt_ensure_session(dec, dec->fmtDesc);
			if (sesSt != noErr) {
				if (statusOut) *statusOut = (int)sesSt;
				CFAllocatorDeallocate(kCFAllocatorDefault, avccBuf);
				return -4;
			}
		}
	}

	if (dec->session == NULL || dec->fmtDesc == NULL || avccLen == 0) {
		CFAllocatorDeallocate(kCFAllocatorDefault, avccBuf);
		return 0;
	}

	return deskpeer_vt_decode_owned_block(
		dec, avccBuf, avccLen, ptsNs,
		pixelBufferOut, widthOut, heightOut, pixFmtOut, statusOut
	);
	}
}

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
) {
	@autoreleasepool {
	(void)isKeyframe;
	if (pixelBufferOut) *pixelBufferOut = 0;
	if (widthOut) *widthOut = 0;
	if (heightOut) *heightOut = 0;
	if (pixFmtOut) *pixFmtOut = DESKPEER_PIX_UNKNOWN;
	if (statusOut) *statusOut = 0;

	DeskPeerVTDecoder *dec = (DeskPeerVTDecoder *)handle;
	if (!dec || dec->codec != DESKPEER_VT_CODEC_AV1) {
		if (statusOut) *statusOut = kVTParameterErr;
		return -1;
	}

	int paramChanged = 0;
	if (av1c != NULL && av1cLen >= 4 && seqWidth > 0 && seqHeight > 0) {
		if (deskpeer_bytes_changed(dec->av1c, dec->av1cLen, av1c, av1cLen) || dec->fmtDesc == NULL) {
			CMFormatDescriptionRef newFmt = NULL;
			OSStatus fmtSt = deskpeer_vt_create_av1_format_desc(
				av1c, av1cLen,
				seqWidth, seqHeight, fullRange,
				colorPrimaries, transferCharacteristics, matrixCoefficients,
				&newFmt
			);
			if (fmtSt != noErr || newFmt == NULL) {
				if (statusOut) *statusOut = (int)fmtSt;
				return -4;
			}
			deskpeer_replace_buf(&dec->av1c, &dec->av1cLen, av1c, av1cLen);
			if (!dec->av1c || dec->av1cLen != av1cLen) {
				CFRelease(newFmt);
				return -3;
			}
			if (dec->fmtDesc) CFRelease(dec->fmtDesc);
			dec->fmtDesc = newFmt;
			paramChanged = 1;
		}
	}

	if ((paramChanged || dec->session == NULL) && dec->fmtDesc != NULL) {
		OSStatus sesSt = deskpeer_vt_ensure_session(dec, dec->fmtDesc);
		if (sesSt != noErr) {
			if (statusOut) *statusOut = (int)sesSt;
			return -4;
		}
	}

	if (dec->session == NULL || dec->fmtDesc == NULL || obuSample == NULL || obuSampleLen == 0) {
		return 0;
	}

	uint8_t *sampleBuf = (uint8_t *)CFAllocatorAllocate(kCFAllocatorDefault, (CFIndex)obuSampleLen, 0);
	if (!sampleBuf) {
		return -3;
	}
	memcpy(sampleBuf, obuSample, obuSampleLen);
	return deskpeer_vt_decode_owned_block(
		dec, sampleBuf, obuSampleLen, ptsNs,
		pixelBufferOut, widthOut, heightOut, pixFmtOut, statusOut
	);
	}
}

int deskpeer_vt_decoder_reset(void *handle) {
	@autoreleasepool {
		DeskPeerVTDecoder *dec = (DeskPeerVTDecoder *)handle;
		if (!dec) return -1;
		if (dec->session) {
			VTDecompressionSessionWaitForAsynchronousFrames(dec->session);
			VTDecompressionSessionInvalidate(dec->session);
			CFRelease(dec->session);
			dec->session = NULL;
		}
		if (dec->fmtDesc) {
			CFRelease(dec->fmtDesc);
			dec->fmtDesc = NULL;
		}
		free(dec->sps); dec->sps = NULL; dec->spsLen = 0;
		free(dec->pps); dec->pps = NULL; dec->ppsLen = 0;
		free(dec->vps); dec->vps = NULL; dec->vpsLen = 0;
		free(dec->av1c); dec->av1c = NULL; dec->av1cLen = 0;
		return 0;
	}
}

void deskpeer_vt_decoder_destroy(void *handle) {
	@autoreleasepool {
		DeskPeerVTDecoder *dec = (DeskPeerVTDecoder *)handle;
		if (!dec) return;
		deskpeer_vt_decoder_reset(dec);
		free(dec);
	}
}

void deskpeer_vt_pixel_buffer_release(uintptr_t pb) {
	if (pb != 0) {
		CFRelease((CFTypeRef)pb);
	}
}

int deskpeer_vt_pixel_buffer_is_iosurface(uintptr_t pb) {
	if (pb == 0) return 0;
	return CVPixelBufferGetIOSurface((CVPixelBufferRef)pb) != NULL ? 1 : 0;
}

void deskpeer_vt_pixel_buffer_color_info(uintptr_t pbHandle, int *fullRangeOut, int *bt601Out) {
	@autoreleasepool {
		if (fullRangeOut) *fullRangeOut = 0;
		if (bt601Out) *bt601Out = 0;
		if (pbHandle == 0) return;
		CVPixelBufferRef pb = (CVPixelBufferRef)pbHandle;
		OSType pf = CVPixelBufferGetPixelFormatType(pb);
		if (fullRangeOut) {
			*fullRangeOut = (pf == kCVPixelFormatType_420YpCbCr8BiPlanarFullRange ||
			                 pf == kCVPixelFormatType_444YpCbCr8BiPlanarFullRange) ? 1 : 0;
		}
		if (bt601Out) {
			if (@available(macOS 12.0, *)) {
				CFTypeRef matrix = CVBufferCopyAttachment(pb, kCVImageBufferYCbCrMatrixKey, NULL);
				if (matrix) {
					if (CFEqual(matrix, kCVImageBufferYCbCrMatrix_ITU_R_601_4)) {
						*bt601Out = 1;
					}
					CFRelease(matrix);
				}
			}
		}
	}
}

// deskpeer_vt_pixel_buffer_copy_planes_into inspects or copies a CVPixelBuffer
// directly into a caller-owned buffer without an intermediate C malloc.
// Calling with dst == NULL or dstCap < required sets *requiredLenOut and
// returns 1 so Go can size a single slice and invoke again with dst != NULL.
int deskpeer_vt_pixel_buffer_copy_planes_into(
	uintptr_t pbHandle,
	uint8_t *dst,
	size_t dstCap,
	int *pixFmtOut,
	int *widthOut,
	int *heightOut,
	size_t *requiredLenOut,
	int *planeCountOut,
	int *planeOffsets,
	int *planeStrides
) {
	@autoreleasepool {
		if (pbHandle == 0 || !requiredLenOut) return -1;
		CVPixelBufferRef pb = (CVPixelBufferRef)pbHandle;
		if (CVPixelBufferLockBaseAddress(pb, kCVPixelBufferLock_ReadOnly) != kCVReturnSuccess) {
			return -2;
		}
		int w = (int)CVPixelBufferGetWidth(pb);
		int h = (int)CVPixelBufferGetHeight(pb);
		if (w <= 0 || h <= 0) {
			CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
			return -1;
		}
		if (widthOut) *widthOut = w;
		if (heightOut) *heightOut = h;

		size_t planes = CVPixelBufferGetPlaneCount(pb);
		if (planes == 0) {
			size_t stride = CVPixelBufferGetBytesPerRow(pb);
			if (stride == 0 || stride > (size_t)INT_MAX || stride > SIZE_MAX / (size_t)h) {
				CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
				return -3;
			}
			size_t total = stride * (size_t)h;
			if (total > (size_t)INT_MAX) {
				CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
				return -3;
			}
			*requiredLenOut = total;
			if (planeCountOut) *planeCountOut = 1;
			if (planeOffsets) planeOffsets[0] = 0;
			if (planeStrides) planeStrides[0] = (int)stride;
			if (pixFmtOut) {
				OSType pf = CVPixelBufferGetPixelFormatType(pb);
				if (pf == kCVPixelFormatType_32BGRA) *pixFmtOut = DESKPEER_PIX_BGRA;
				else if (pf == kCVPixelFormatType_32RGBA) *pixFmtOut = DESKPEER_PIX_RGBA;
				else if (pf == kCVPixelFormatType_4444AYpCbCr8) *pixFmtOut = DESKPEER_PIX_AYUV;
				else *pixFmtOut = DESKPEER_PIX_UNKNOWN;
			}
			if (!dst || dstCap < total) {
				CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
				return 1;
			}
			const uint8_t *base = (const uint8_t *)CVPixelBufferGetBaseAddress(pb);
			if (!base) {
				CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
				return -3;
			}
			memcpy(dst, base, total);
			CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
			return 0;
		}

		if (planes > 3) planes = 3;
		size_t total = 0;
		size_t sizes[3] = {0, 0, 0};
		size_t strides[3] = {0, 0, 0};
		for (size_t i = 0; i < planes; i++) {
			strides[i] = CVPixelBufferGetBytesPerRowOfPlane(pb, i);
			size_t ph = CVPixelBufferGetHeightOfPlane(pb, i);
			if (strides[i] > (size_t)INT_MAX || (ph > 0 && strides[i] > SIZE_MAX / ph)) {
				CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
				return -3;
			}
			size_t sz = strides[i] * ph;
			if (sz > (size_t)INT_MAX - total) {
				CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
				return -3;
			}
			sizes[i] = sz;
			if (planeOffsets) planeOffsets[i] = (int)total;
			if (planeStrides) planeStrides[i] = (int)strides[i];
			total += sz;
		}
		*requiredLenOut = total;
		if (planeCountOut) *planeCountOut = (int)planes;
		if (pixFmtOut) {
			OSType pf = CVPixelBufferGetPixelFormatType(pb);
			*pixFmtOut = (pf == kCVPixelFormatType_444YpCbCr8BiPlanarVideoRange || pf == kCVPixelFormatType_444YpCbCr8BiPlanarFullRange)
				? DESKPEER_PIX_Y444
				: DESKPEER_PIX_NV12;
		}
		if (total == 0) {
			CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
			return -3;
		}
		if (!dst || dstCap < total) {
			CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
			return 1;
		}
		size_t off = 0;
		for (size_t i = 0; i < planes; i++) {
			const uint8_t *base = (const uint8_t *)CVPixelBufferGetBaseAddressOfPlane(pb, i);
			if (base && sizes[i] > 0) {
				memcpy(dst + off, base, sizes[i]);
			}
			off += sizes[i];
		}
		CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
		return 0;
	}
}

uintptr_t deskpeer_vt_create_test_pixel_buffer_for_test(int pixFmt, int w, int h) {
	if (w <= 0 || h <= 0) return 0;
	OSType cvFmt = kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange;
	if (pixFmt == DESKPEER_PIX_Y444) {
		cvFmt = kCVPixelFormatType_444YpCbCr8BiPlanarVideoRange;
	} else if (pixFmt == DESKPEER_PIX_BGRA) {
		cvFmt = kCVPixelFormatType_32BGRA;
	}
	CFMutableDictionaryRef attrs = CFDictionaryCreateMutable(kCFAllocatorDefault, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionaryRef empty = CFDictionaryCreate(kCFAllocatorDefault, NULL, NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(attrs, kCVPixelBufferIOSurfacePropertiesKey, empty);
	CFRelease(empty);

	CVPixelBufferRef pb = NULL;
	CVReturn r = CVPixelBufferCreate(kCFAllocatorDefault, (size_t)w, (size_t)h, cvFmt, attrs, &pb);
	CFRelease(attrs);
	if (r != kCVReturnSuccess || !pb) return 0;

	if (CVPixelBufferLockBaseAddress(pb, 0) == kCVReturnSuccess) {
		size_t planes = CVPixelBufferGetPlaneCount(pb);
		if (planes == 0) {
			uint8_t *base = (uint8_t *)CVPixelBufferGetBaseAddress(pb);
			size_t stride = CVPixelBufferGetBytesPerRow(pb);
			for (int y = 0; y < h; y++) {
				memset(base + (size_t)y * stride, 0x3C, (size_t)w * 4);
			}
		} else {
			uint8_t *yBase = (uint8_t *)CVPixelBufferGetBaseAddressOfPlane(pb, 0);
			size_t yStride = CVPixelBufferGetBytesPerRowOfPlane(pb, 0);
			size_t yH = CVPixelBufferGetHeightOfPlane(pb, 0);
			for (size_t r0 = 0; r0 < yH; r0++) {
				memset(yBase + r0 * yStride, 0xA1, CVPixelBufferGetWidthOfPlane(pb, 0));
			}
			uint8_t *uvBase = (uint8_t *)CVPixelBufferGetBaseAddressOfPlane(pb, 1);
			size_t uvStride = CVPixelBufferGetBytesPerRowOfPlane(pb, 1);
			size_t uvH = CVPixelBufferGetHeightOfPlane(pb, 1);
			for (size_t r1 = 0; r1 < uvH; r1++) {
				memset(uvBase + r1 * uvStride, 0x5B, CVPixelBufferGetWidthOfPlane(pb, 1) * 2);
			}
		}
		CVPixelBufferUnlockBaseAddress(pb, 0);
	}
	return (uintptr_t)pb;
}
