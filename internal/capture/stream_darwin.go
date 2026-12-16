//go:build darwin && cgo

package capture

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework CoreGraphics -framework CoreFoundation -framework CoreMedia -framework CoreVideo -framework Foundation -framework ScreenCaptureKit
#include <Availability.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreMedia/CoreMedia.h>
#include <CoreVideo/CoreVideo.h>
#import <Foundation/Foundation.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#include <dlfcn.h>
#include <errno.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>
#include <sys/time.h>

typedef CGImageRef (*deskpeer_cg_display_create_image_fn)(CGDirectDisplayID);

static CGImageRef deskpeer_cg_display_create_image_legacy(CGDirectDisplayID displayID) {
	deskpeer_cg_display_create_image_fn fn = (deskpeer_cg_display_create_image_fn)dlsym(RTLD_DEFAULT, "CGDisplayCreateImage");
	if (fn == NULL) {
		return NULL;
	}
	return fn(displayID);
}

static CGDirectDisplayID deskpeer_sc_display_id(int displayIndex) {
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

@interface DeskPeerSCStreamRunner : NSObject <SCStreamOutput, SCStreamDelegate> {
@public
	pthread_mutex_t _mu;
	pthread_mutex_t _writeMu;
	pthread_cond_t _cond;
	BOOL _closed;
	BOOL _startDone;
	BOOL _bgra;
	BOOL _zeroCopy;
	BOOL _planarYUV420;
	uint64_t _seq;
	int _width;
	int _height;
	CVPixelBufferRef _latestPB;
	// Lock-free triple buffer: producer writes into _slots[_writeIdx] outside
	// _mu (serialized with one-shot startup seed by _writeMu), then swaps
	// _writeIdx <-> _readyIdx under _mu; consumer swaps _readIdx <-> _readyIdx
	// under _mu and copies _slots[_readIdx] outside _mu.
	unsigned char *_slots[3];
	size_t _slotCap[3];
	size_t _slotLen[3];
	int _writeIdx;
	int _readyIdx;
	int _readIdx;
	NSString *_startError;
	NSString *_errorMessage;
	SCStream *_stream;
	dispatch_queue_t _queue;
}
- (void)finishStartWithError:(NSString *)msg;
- (void)ingestPixelBuffer:(CVImageBufferRef)imageBuffer onlyIfEmpty:(BOOL)onlyIfEmpty;
@end

@implementation DeskPeerSCStreamRunner
- (instancetype)init {
	self = [super init];
	if (self) {
		pthread_mutex_init(&_mu, NULL);
		pthread_mutex_init(&_writeMu, NULL);
		pthread_cond_init(&_cond, NULL);
		_writeIdx = 0;
		_readyIdx = 1;
		_readIdx = 2;
	}
	return self;
}

- (void)dealloc {
	if (_latestPB != NULL) {
		CVPixelBufferRelease(_latestPB);
		_latestPB = NULL;
	}
	for (int i = 0; i < 3; i++) {
		if (_slots[i] != NULL) {
			free(_slots[i]);
			_slots[i] = NULL;
		}
		_slotCap[i] = 0;
		_slotLen[i] = 0;
	}
	pthread_cond_destroy(&_cond);
	pthread_mutex_destroy(&_writeMu);
	pthread_mutex_destroy(&_mu);
}

- (void)finishStartWithError:(NSString *)msg {
	pthread_mutex_lock(&_mu);
	if (msg != nil && _startError == nil) {
		_startError = [msg copy];
	}
	_startDone = YES;
	pthread_cond_broadcast(&_cond);
	pthread_mutex_unlock(&_mu);
}

- (void)failWithMessage:(NSString *)msg {
	pthread_mutex_lock(&_mu);
	if (_errorMessage == nil && msg != nil) {
		_errorMessage = [msg copy];
	}
	pthread_cond_broadcast(&_cond);
	pthread_mutex_unlock(&_mu);
}

- (void)stream:(SCStream *)stream didStopWithError:(NSError *)error {
	(void)stream;
	NSString *desc = error != nil ? [error localizedDescription] : @"stream stopped";
	[self failWithMessage:[NSString stringWithFormat:@"ScreenCaptureKit stream: %@", desc]];
}

- (void)ingestPixelBuffer:(CVImageBufferRef)imageBuffer onlyIfEmpty:(BOOL)onlyIfEmpty {
	if (imageBuffer == NULL) {
		return;
	}
	if (onlyIfEmpty) {
		pthread_mutex_lock(&_mu);
		BOOL skipEarly = _closed || _errorMessage != nil || _seq != 0;
		pthread_mutex_unlock(&_mu);
		if (skipEarly) {
			return;
		}
	}
	if (_zeroCopy) {
		size_t srcW = CVPixelBufferGetWidth(imageBuffer);
		size_t srcH = CVPixelBufferGetHeight(imageBuffer);
		OSType pixFmt = CVPixelBufferGetPixelFormatType(imageBuffer);
		BOOL validFmt = (pixFmt == kCVPixelFormatType_32BGRA) ||
			(CVPixelBufferGetPlaneCount(imageBuffer) >= 2);
		if (!validFmt || srcW < (size_t)_width || srcH < (size_t)_height) {
			return;
		}
		CVPixelBufferRef oldPB = NULL;
		pthread_mutex_lock(&_mu);
		if (!_closed && _errorMessage == nil && (!onlyIfEmpty || _seq == 0)) {
			CVPixelBufferRetain(imageBuffer);
			oldPB = _latestPB;
			_latestPB = imageBuffer;
			_seq++;
			pthread_cond_signal(&_cond);
		}
		pthread_mutex_unlock(&_mu);
		if (oldPB != NULL) {
			CVPixelBufferRelease(oldPB);
		}
		return;
	}
	if (_bgra) {
		if (CVPixelBufferLockBaseAddress(imageBuffer, kCVPixelBufferLock_ReadOnly) != kCVReturnSuccess) {
			return;
		}
		size_t srcW = CVPixelBufferGetWidth(imageBuffer);
		size_t srcH = CVPixelBufferGetHeight(imageBuffer);
		size_t rowBytes = CVPixelBufferGetBytesPerRow(imageBuffer);
		const uint8_t *base = (const uint8_t *)CVPixelBufferGetBaseAddress(imageBuffer);
		size_t targetRowBytes = (size_t)_width * 4;
		size_t totalBytes = targetRowBytes * (size_t)_height;

		if (base != NULL &&
			srcW >= (size_t)_width && srcH >= (size_t)_height &&
			rowBytes >= targetRowBytes) {
			pthread_mutex_lock(&_writeMu);
			pthread_mutex_lock(&_mu);
			BOOL canWrite = !_closed && _errorMessage == nil && (!onlyIfEmpty || _seq == 0);
			int wIdx = _writeIdx;
			pthread_mutex_unlock(&_mu);
			if (canWrite) {
				if (_slotCap[wIdx] < totalBytes) {
					unsigned char *nextBuf = (unsigned char *)realloc(_slots[wIdx], totalBytes);
					if (nextBuf != NULL) {
						_slots[wIdx] = nextBuf;
						_slotCap[wIdx] = totalBytes;
					}
				}
				unsigned char *dst = _slots[wIdx];
				if (dst != NULL && _slotCap[wIdx] >= totalBytes) {
					for (int row = 0; row < _height; row++) {
						memcpy(dst + (size_t)row * targetRowBytes, base + (size_t)row * rowBytes, targetRowBytes);
					}
					pthread_mutex_lock(&_mu);
					if (!_closed && _errorMessage == nil && (!onlyIfEmpty || _seq == 0)) {
						_slotLen[wIdx] = totalBytes;
						int prevReady = _readyIdx;
						_readyIdx = wIdx;
						_writeIdx = prevReady;
						_seq++;
						pthread_cond_signal(&_cond);
					}
					pthread_mutex_unlock(&_mu);
				}
			}
			pthread_mutex_unlock(&_writeMu);
		}
		CVPixelBufferUnlockBaseAddress(imageBuffer, kCVPixelBufferLock_ReadOnly);
		return;
	}
	if (CVPixelBufferGetPlaneCount(imageBuffer) < 2) {
		return;
	}
	if (CVPixelBufferLockBaseAddress(imageBuffer, kCVPixelBufferLock_ReadOnly) != kCVReturnSuccess) {
		return;
	}

	size_t yW = CVPixelBufferGetWidthOfPlane(imageBuffer, 0);
	size_t yH = CVPixelBufferGetHeightOfPlane(imageBuffer, 0);
	size_t yStride = CVPixelBufferGetBytesPerRowOfPlane(imageBuffer, 0);
	const uint8_t *ySrc = (const uint8_t *)CVPixelBufferGetBaseAddressOfPlane(imageBuffer, 0);

	size_t uvW = CVPixelBufferGetWidthOfPlane(imageBuffer, 1);
	size_t uvH = CVPixelBufferGetHeightOfPlane(imageBuffer, 1);
	size_t uvStride = CVPixelBufferGetBytesPerRowOfPlane(imageBuffer, 1);
	const uint8_t *uvSrc = (const uint8_t *)CVPixelBufferGetBaseAddressOfPlane(imageBuffer, 1);

	size_t targetYBytes = (size_t)_width * (size_t)_height;
	size_t targetUVBytes = (size_t)_width * ((size_t)_height / 2);
	size_t totalBytes = targetYBytes + targetUVBytes;

	if (ySrc != NULL && uvSrc != NULL &&
		yW >= (size_t)_width && yH >= (size_t)_height &&
		yStride >= (size_t)_width &&
		uvW >= (size_t)(_width / 2) && uvH >= (size_t)(_height / 2) &&
		uvStride >= (size_t)_width) {
		pthread_mutex_lock(&_writeMu);
		pthread_mutex_lock(&_mu);
		BOOL canWrite = !_closed && _errorMessage == nil && (!onlyIfEmpty || _seq == 0);
		int wIdx = _writeIdx;
		pthread_mutex_unlock(&_mu);
		if (canWrite) {
			if (_slotCap[wIdx] < totalBytes) {
				unsigned char *nextBuf = (unsigned char *)realloc(_slots[wIdx], totalBytes);
				if (nextBuf != NULL) {
					_slots[wIdx] = nextBuf;
					_slotCap[wIdx] = totalBytes;
				}
			}
			unsigned char *dst = _slots[wIdx];
			if (dst != NULL && _slotCap[wIdx] >= totalBytes) {
				for (int row = 0; row < _height; row++) {
					memcpy(dst + (size_t)row * (size_t)_width, ySrc + (size_t)row * yStride, (size_t)_width);
				}
				int halfH = _height / 2;
				if (_planarYUV420) {
					int halfW = _width / 2;
					size_t uvPlaneBytes = (size_t)halfW * (size_t)halfH;
					unsigned char *uDst = dst + targetYBytes;
					unsigned char *vDst = uDst + uvPlaneBytes;
					for (int row = 0; row < halfH; row++) {
						const uint8_t *srcRow = uvSrc + (size_t)row * uvStride;
						unsigned char *uRow = uDst + (size_t)row * (size_t)halfW;
						unsigned char *vRow = vDst + (size_t)row * (size_t)halfW;
						for (int x = 0; x < halfW; x++) {
							uRow[x] = srcRow[x * 2];
							vRow[x] = srcRow[x * 2 + 1];
						}
					}
				} else {
					unsigned char *uvDst = dst + targetYBytes;
					for (int row = 0; row < halfH; row++) {
						memcpy(uvDst + (size_t)row * (size_t)_width, uvSrc + (size_t)row * uvStride, (size_t)_width);
					}
				}
				pthread_mutex_lock(&_mu);
				if (!_closed && _errorMessage == nil && (!onlyIfEmpty || _seq == 0)) {
					_slotLen[wIdx] = totalBytes;
					int prevReady = _readyIdx;
					_readyIdx = wIdx;
					_writeIdx = prevReady;
					_seq++;
					pthread_cond_signal(&_cond);
				}
				pthread_mutex_unlock(&_mu);
			}
		}
		pthread_mutex_unlock(&_writeMu);
	}
	CVPixelBufferUnlockBaseAddress(imageBuffer, kCVPixelBufferLock_ReadOnly);
}

- (void)stream:(SCStream *)stream didOutputSampleBuffer:(CMSampleBufferRef)sampleBuffer ofType:(SCStreamOutputType)type {
	(void)stream;
	if (type != SCStreamOutputTypeScreen || sampleBuffer == NULL || !CMSampleBufferIsValid(sampleBuffer)) {
		return;
	}
	CFArrayRef attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, false);
	if (attachments == NULL || CFArrayGetCount(attachments) == 0) {
		return;
	}
	CFDictionaryRef attachment = (CFDictionaryRef)CFArrayGetValueAtIndex(attachments, 0);
	if (attachment == NULL) {
		return;
	}
	CFTypeRef statusVal = CFDictionaryGetValue(attachment, (__bridge const void *)SCStreamFrameInfoStatus);
	if (statusVal == NULL || CFGetTypeID(statusVal) != CFNumberGetTypeID()) {
		return;
	}
	NSInteger status = -1;
	if (!CFNumberGetValue((CFNumberRef)statusVal, kCFNumberNSIntegerType, &status)) {
		return;
	}
	if (status != SCFrameStatusComplete && status != SCFrameStatusStarted) {
		return;
	}
	CVImageBufferRef imageBuffer = CMSampleBufferGetImageBuffer(sampleBuffer);
	if (imageBuffer == NULL) {
		return;
	}
	[self ingestPixelBuffer:imageBuffer onlyIfEmpty:NO];
}
@end

static inline uint8_t deskpeer_clamp_u8(int v) {
	if (v < 0) return 0;
	if (v > 255) return 255;
	return (uint8_t)v;
}

static void deskpeer_sc_seed_from_cgimage(DeskPeerSCStreamRunner *runner, CGImageRef img) {
	if (runner == nil || img == NULL) {
		return;
	}
	pthread_mutex_lock(&runner->_mu);
	BOOL skipEarly = runner->_closed || runner->_errorMessage != nil || runner->_seq != 0;
	int w = runner->_width;
	int h = runner->_height;
	BOOL bgra = runner->_bgra;
	BOOL zeroCopy = runner->_zeroCopy;
	pthread_mutex_unlock(&runner->_mu);
	if (skipEarly || w <= 1 || h <= 1) {
		return;
	}
	if (zeroCopy) {
		CFDictionaryRef empty = CFDictionaryCreate(kCFAllocatorDefault, NULL, NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
		const void *keys[1] = { kCVPixelBufferIOSurfacePropertiesKey };
		const void *vals[1] = { empty };
		CFDictionaryRef attrs = CFDictionaryCreate(kCFAllocatorDefault, keys, vals, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
		CVPixelBufferRef pb = NULL;
		CVReturn cvrc = CVPixelBufferCreate(kCFAllocatorDefault, (size_t)w, (size_t)h, kCVPixelFormatType_32BGRA, attrs, &pb);
		if (attrs) CFRelease(attrs);
		if (empty) CFRelease(empty);
		if (cvrc != kCVReturnSuccess || pb == NULL) {
			return;
		}
		if (CVPixelBufferLockBaseAddress(pb, 0) == kCVReturnSuccess) {
			void *base = CVPixelBufferGetBaseAddress(pb);
			size_t stride = CVPixelBufferGetBytesPerRow(pb);
			CGColorSpaceRef cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
			if (cs != NULL && base != NULL) {
				CGContextRef ctx = CGBitmapContextCreate(
					base, (size_t)w, (size_t)h, 8, stride, cs,
					(CGBitmapInfo)kCGImageAlphaNoneSkipFirst | (CGBitmapInfo)kCGBitmapByteOrder32Little
				);
				if (ctx != NULL) {
					CGContextSetInterpolationQuality(ctx, kCGInterpolationMedium);
					CGContextDrawImage(ctx, CGRectMake(0, 0, (CGFloat)w, (CGFloat)h), img);
					CGContextRelease(ctx);
				}
			}
			if (cs != NULL) CGColorSpaceRelease(cs);
			CVPixelBufferUnlockBaseAddress(pb, 0);
			[runner ingestPixelBuffer:pb onlyIfEmpty:YES];
		}
		CVPixelBufferRelease(pb);
		return;
	}

	size_t bgraStride = (size_t)w * 4;
	uint8_t *bgraBuf = (uint8_t *)calloc((size_t)h, bgraStride);
	if (bgraBuf == NULL) {
		return;
	}
	CGColorSpaceRef cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
	if (cs == NULL) {
		free(bgraBuf);
		return;
	}
	CGContextRef ctx = CGBitmapContextCreate(
		bgraBuf,
		(size_t)w,
		(size_t)h,
		8,
		bgraStride,
		cs,
		(CGBitmapInfo)kCGImageAlphaNoneSkipFirst | (CGBitmapInfo)kCGBitmapByteOrder32Little
	);
	CGColorSpaceRelease(cs);
	if (ctx == NULL) {
		free(bgraBuf);
		return;
	}
	CGContextSetInterpolationQuality(ctx, kCGInterpolationMedium);
	CGRect dstRect = CGRectMake(0, 0, (CGFloat)w, (CGFloat)h);
	size_t imgW = CGImageGetWidth(img);
	size_t imgH = CGImageGetHeight(img);
	if (imgW > 0 && imgH > 0) {
		CGFloat sx = (CGFloat)w / (CGFloat)imgW;
		CGFloat sy = (CGFloat)h / (CGFloat)imgH;
		CGFloat scale = sx < sy ? sx : sy;
		CGFloat drawW = (CGFloat)imgW * scale;
		CGFloat drawH = (CGFloat)imgH * scale;
		dstRect = CGRectMake(((CGFloat)w - drawW) * 0.5, ((CGFloat)h - drawH) * 0.5, drawW, drawH);
	}
	CGContextDrawImage(ctx, dstRect, img);
	CGContextRelease(ctx);

	size_t targetYBytes = (size_t)w * (size_t)h;
	size_t totalBytes = bgra ? ((size_t)h * bgraStride) : (targetYBytes + (size_t)w * ((size_t)h / 2));

	// Perform any CPU BGRA -> NV12 BT.709 conversion into a local buffer before
	// acquiring runner->_mu so live SCStream callbacks are never blocked.
	uint8_t *srcBuf = bgraBuf;
	uint8_t *nv12Buf = NULL;
	if (!bgra) {
		nv12Buf = (uint8_t *)malloc(totalBytes);
		if (nv12Buf == NULL) {
			free(bgraBuf);
			return;
		}
		uint8_t *yDst = nv12Buf;
		uint8_t *uvDst = nv12Buf + targetYBytes;
		for (int y = 0; y < h; y++) {
			const uint8_t *row = bgraBuf + (size_t)y * bgraStride;
			uint8_t *yRow = yDst + (size_t)y * (size_t)w;
			for (int x = 0; x < w; x++) {
				int b = row[x * 4 + 0];
				int g = row[x * 4 + 1];
				int r = row[x * 4 + 2];
				yRow[x] = deskpeer_clamp_u8(((47 * r + 157 * g + 16 * b + 128) >> 8) + 16);
			}
		}
		int halfH = h / 2;
		int halfW = w / 2;
		size_t uvPlaneBytes = (size_t)halfW * (size_t)halfH;
		uint8_t *uDst = uvDst;
		uint8_t *vDst = uvDst + uvPlaneBytes;
		BOOL planarYUV420 = runner->_planarYUV420;
		for (int y = 0; y < halfH; y++) {
			const uint8_t *row0 = bgraBuf + (size_t)(y * 2) * bgraStride;
			const uint8_t *row1 = bgraBuf + (size_t)(y * 2 + 1) * bgraStride;
			uint8_t *uvRow = uvDst + (size_t)y * (size_t)w;
			uint8_t *uRow = uDst + (size_t)y * (size_t)halfW;
			uint8_t *vRow = vDst + (size_t)y * (size_t)halfW;
			for (int x = 0; x < halfW; x++) {
				int i0 = x * 8;
				int i1 = x * 8 + 4;
				int b = (row0[i0 + 0] + row0[i1 + 0] + row1[i0 + 0] + row1[i1 + 0] + 2) >> 2;
				int g = (row0[i0 + 1] + row0[i1 + 1] + row1[i0 + 1] + row1[i1 + 1] + 2) >> 2;
				int r = (row0[i0 + 2] + row0[i1 + 2] + row1[i0 + 2] + row1[i1 + 2] + 2) >> 2;
				uint8_t uVal = deskpeer_clamp_u8(((-26 * r - 86 * g + 112 * b + 128) >> 8) + 128);
				uint8_t vVal = deskpeer_clamp_u8(((112 * r - 102 * g - 10 * b + 128) >> 8) + 128);
				if (planarYUV420) {
					uRow[x] = uVal;
					vRow[x] = vVal;
				} else {
					uvRow[x * 2 + 0] = uVal;
					uvRow[x * 2 + 1] = vVal;
				}
			}
		}
		free(bgraBuf);
		bgraBuf = NULL;
		srcBuf = nv12Buf;
	}

	pthread_mutex_lock(&runner->_writeMu);
	pthread_mutex_lock(&runner->_mu);
	BOOL canSeed = !runner->_closed && runner->_errorMessage == nil && runner->_seq == 0;
	int wIdx = runner->_writeIdx;
	pthread_mutex_unlock(&runner->_mu);
	if (canSeed) {
		if (runner->_slotCap[wIdx] < totalBytes) {
			unsigned char *nextBuf = (unsigned char *)realloc(runner->_slots[wIdx], totalBytes);
			if (nextBuf != NULL) {
				runner->_slots[wIdx] = nextBuf;
				runner->_slotCap[wIdx] = totalBytes;
			}
		}
		if (runner->_slots[wIdx] != NULL && runner->_slotCap[wIdx] >= totalBytes) {
			memcpy(runner->_slots[wIdx], srcBuf, totalBytes);
			pthread_mutex_lock(&runner->_mu);
			if (!runner->_closed && runner->_errorMessage == nil && runner->_seq == 0) {
				runner->_slotLen[wIdx] = totalBytes;
				int prevReady = runner->_readyIdx;
				runner->_readyIdx = wIdx;
				runner->_writeIdx = prevReady;
				runner->_seq = 1;
				pthread_cond_signal(&runner->_cond);
			}
			pthread_mutex_unlock(&runner->_mu);
		}
	}
	pthread_mutex_unlock(&runner->_writeMu);
	free(srcBuf);
}

static void *deskpeer_sc_begin_start(int displayIndex, int width, int height, int64_t minFrameVal, int32_t minFrameScale, int showCursor, int bgra, int bt601, int zeroCopy, int planarYUV420, int *rcOut, char **errOut) {
	if (rcOut != NULL) {
		*rcOut = -1;
	}
	if (errOut != NULL) {
		*errOut = NULL;
	}
	@autoreleasepool {
		if (@available(macOS 13.0, *)) {
			CGDirectDisplayID targetID = deskpeer_sc_display_id(displayIndex);
			if (targetID == 0) {
				if (errOut != NULL) {
					*errOut = strdup("ScreenCaptureKit stream: display is not available");
				}
				return NULL;
			}
			DeskPeerSCStreamRunner *runner = [[DeskPeerSCStreamRunner alloc] init];
			runner->_width = width;
			runner->_height = height;
			runner->_bgra = bgra != 0;
			runner->_zeroCopy = zeroCopy != 0;
			runner->_planarYUV420 = (bgra == 0 && zeroCopy == 0 && planarYUV420 != 0);
			runner->_queue = dispatch_queue_create("top.syngnat.deskpeer.sck", DISPATCH_QUEUE_SERIAL);

			[SCShareableContent getShareableContentWithCompletionHandler:^(SCShareableContent *content, NSError *error) {
				@autoreleasepool {
					pthread_mutex_lock(&runner->_mu);
					BOOL abortedEarly = runner->_closed;
					pthread_mutex_unlock(&runner->_mu);
					if (abortedEarly) {
						[runner finishStartWithError:nil];
						return;
					}
					if (error != nil || content == nil) {
						NSString *desc = error != nil ? [error localizedDescription] : @"no shareable content";
						[runner finishStartWithError:[NSString stringWithFormat:@"ScreenCaptureKit stream: %@", desc]];
						return;
					}
					SCDisplay *targetDisplay = nil;
					for (SCDisplay *display in content.displays) {
						if (display.displayID == targetID) {
							targetDisplay = display;
							break;
						}
					}
					if (targetDisplay == nil) {
						[runner finishStartWithError:@"ScreenCaptureKit stream: display not found"];
						return;
					}
					SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:targetDisplay excludingWindows:@[]];
					SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
					config.width = (size_t)width;
					config.height = (size_t)height;
					config.pixelFormat = bgra != 0 ? kCVPixelFormatType_32BGRA : kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange;
					if (bgra != 0) {
						config.colorSpaceName = kCGColorSpaceSRGB;
					} else if (bt601 != 0) {
						config.colorSpaceName = kCGColorSpaceSRGB;
						config.colorMatrix = kCGDisplayStreamYCbCrMatrix_ITU_R_601_4;
					} else {
						config.colorSpaceName = kCGColorSpaceITUR_709;
						config.colorMatrix = kCGDisplayStreamYCbCrMatrix_ITU_R_709_2;
					}
					config.minimumFrameInterval = CMTimeMake(minFrameVal > 0 ? minFrameVal : 1000, minFrameScale > 0 ? minFrameScale : 63000);
					config.showsCursor = showCursor != 0;
					config.queueDepth = zeroCopy != 0 ? 6 : 2;

					SCStream *stream = [[SCStream alloc] initWithFilter:filter configuration:config delegate:runner];
					NSError *addErr = nil;
					if (![stream addStreamOutput:runner type:SCStreamOutputTypeScreen sampleHandlerQueue:runner->_queue error:&addErr]) {
						NSString *desc = addErr != nil ? [addErr localizedDescription] : @"addStreamOutput failed";
						[runner finishStartWithError:[NSString stringWithFormat:@"ScreenCaptureKit stream: %@", desc]];
						return;
					}
					pthread_mutex_lock(&runner->_mu);
					if (runner->_closed) {
						pthread_mutex_unlock(&runner->_mu);
						[stream removeStreamOutput:runner type:SCStreamOutputTypeScreen error:nil];
						[runner finishStartWithError:nil];
						return;
					}
					runner->_stream = stream;
					pthread_mutex_unlock(&runner->_mu);
					[stream startCaptureWithCompletionHandler:^(NSError *startErr) {
						@autoreleasepool {
							pthread_mutex_lock(&runner->_mu);
							BOOL abortedBeforeStart = runner->_closed;
							if (startErr != nil || abortedBeforeStart) {
								runner->_closed = YES;
								runner->_stream = nil;
								if (startErr != nil && runner->_startError == nil) {
									runner->_startError = [[NSString stringWithFormat:@"ScreenCaptureKit stream: %@", [startErr localizedDescription]] copy];
								}
								runner->_startDone = YES;
								pthread_cond_broadcast(&runner->_cond);
								pthread_mutex_unlock(&runner->_mu);
								[stream removeStreamOutput:runner type:SCStreamOutputTypeScreen error:nil];
								if (startErr == nil && abortedBeforeStart) {
									[stream stopCaptureWithCompletionHandler:^(NSError *stopErr) {
										(void)stopErr;
									}];
								}
								return;
							}
							runner->_startDone = YES;
							pthread_cond_broadcast(&runner->_cond);
							pthread_mutex_unlock(&runner->_mu);

							if (@available(macOS 14.0, *)) {
								[SCScreenshotManager captureSampleBufferWithFilter:filter
								                                     configuration:config
								                                 completionHandler:^(CMSampleBufferRef sampleBuffer, NSError *shotErr) {
									@autoreleasepool {
										if (shotErr != nil) {
											NSLog(@"DeskPeer SCK initial screenshot seed failed: %@", [shotErr localizedDescription]);
											return;
										}
										if (sampleBuffer == NULL || !CMSampleBufferIsValid(sampleBuffer)) {
											NSLog(@"DeskPeer SCK initial screenshot seed returned invalid sample buffer");
											return;
										}
										CVImageBufferRef imageBuffer = CMSampleBufferGetImageBuffer(sampleBuffer);
										if (imageBuffer != NULL) {
											[runner ingestPixelBuffer:imageBuffer onlyIfEmpty:YES];
										}
									}
								}];
							} else {
								dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
									@autoreleasepool {
										CGImageRef img = deskpeer_cg_display_create_image_legacy(targetID);
										if (img == NULL) {
											NSLog(@"DeskPeer SCK macOS 13 initial CGDisplayCreateImage seed returned NULL");
											return;
										}
										deskpeer_sc_seed_from_cgimage(runner, img);
										CGImageRelease(img);
									}
								});
							}
						}
					}];
				}
			}];

			if (rcOut != NULL) {
				*rcOut = 0;
			}
			return (void *)CFBridgingRetain(runner);
		}
		if (rcOut != NULL) {
			*rcOut = 1;
		}
		return NULL;
	}
}

// Returns: 1 = started successfully; 0 = still starting (timeout slice expired); -1 = failed or closed.
static int deskpeer_sc_wait_start(void *handle, int timeoutMs, char **errOut) {
	if (errOut != NULL) {
		*errOut = NULL;
	}
	if (handle == NULL) {
		return -1;
	}
	DeskPeerSCStreamRunner *runner = (__bridge DeskPeerSCStreamRunner *)handle;
	pthread_mutex_lock(&runner->_mu);

	struct timeval now;
	gettimeofday(&now, NULL);
	struct timespec ts;
	ts.tv_sec = now.tv_sec + timeoutMs / 1000;
	long remMs = timeoutMs % 1000;
	ts.tv_nsec = (long)now.tv_usec * 1000L + remMs * 1000000L;
	if (ts.tv_nsec >= 1000000000L) {
		ts.tv_sec += 1;
		ts.tv_nsec -= 1000000000L;
	}

	while (!runner->_startDone && !runner->_closed && runner->_errorMessage == nil) {
		int rc = pthread_cond_timedwait(&runner->_cond, &runner->_mu, &ts);
		if (rc != 0 && rc != EINTR) {
			break;
		}
	}

	if (runner->_startError != nil || runner->_errorMessage != nil) {
		if (errOut != NULL) {
			@autoreleasepool {
				NSString *msg = runner->_startError != nil ? runner->_startError : runner->_errorMessage;
				const char *utf8 = [msg UTF8String];
				*errOut = strdup(utf8 != NULL ? utf8 : "ScreenCaptureKit stream: init failed");
			}
		}
		pthread_mutex_unlock(&runner->_mu);
		return -1;
	}
	if (runner->_closed) {
		pthread_mutex_unlock(&runner->_mu);
		return -1;
	}
	if (!runner->_startDone) {
		pthread_mutex_unlock(&runner->_mu);
		return 0;
	}
	pthread_mutex_unlock(&runner->_mu);
	return 1;
}

static void deskpeer_sc_abort_start(void *handle) {
	if (handle == NULL) {
		return;
	}
	@autoreleasepool {
		DeskPeerSCStreamRunner *runner = (DeskPeerSCStreamRunner *)CFBridgingRelease(handle);
		pthread_mutex_lock(&runner->_mu);
		runner->_closed = YES;
		SCStream *stream = runner->_stream;
		runner->_stream = nil;
		CVPixelBufferRef latestPB = runner->_latestPB;
		runner->_latestPB = NULL;
		pthread_cond_broadcast(&runner->_cond);
		pthread_mutex_unlock(&runner->_mu);
		if (latestPB != NULL) {
			CVPixelBufferRelease(latestPB);
		}
		if (stream != nil) {
			[stream removeStreamOutput:runner type:SCStreamOutputTypeScreen error:nil];
			[stream stopCaptureWithCompletionHandler:^(NSError *stopErr) {
				(void)stopErr;
			}];
		}
	}
}

// Returns: 1 = new frame copied into outBuf; 0 = timeout with no new frame; -1 = closed or error.
static int deskpeer_sc_wait_frame(void *handle, uint64_t *lastSeq, unsigned char *outBuf, size_t outCap, size_t *outLen, int timeoutMs, char **errOut) {
	if (errOut != NULL) {
		*errOut = NULL;
	}
	if (outLen != NULL) {
		*outLen = 0;
	}
	if (handle == NULL) {
		return -1;
	}
	DeskPeerSCStreamRunner *runner = (__bridge DeskPeerSCStreamRunner *)handle;
	pthread_mutex_lock(&runner->_mu);

	if (timeoutMs > 0) {
		struct timeval now;
		gettimeofday(&now, NULL);
		struct timespec ts;
		ts.tv_sec = now.tv_sec + timeoutMs / 1000;
		long remMs = timeoutMs % 1000;
		ts.tv_nsec = (long)now.tv_usec * 1000L + remMs * 1000000L;
		if (ts.tv_nsec >= 1000000000L) {
			ts.tv_sec += 1;
			ts.tv_nsec -= 1000000000L;
		}

		while (!runner->_closed && runner->_errorMessage == nil && runner->_seq == *lastSeq) {
			int rc = pthread_cond_timedwait(&runner->_cond, &runner->_mu, &ts);
			if (rc != 0 && rc != EINTR) {
				break;
			}
		}
	}

	if (runner->_errorMessage != nil) {
		if (errOut != NULL) {
			@autoreleasepool {
				const char *utf8 = [runner->_errorMessage UTF8String];
				*errOut = strdup(utf8 != NULL ? utf8 : "ScreenCaptureKit stream error");
			}
		}
		pthread_mutex_unlock(&runner->_mu);
		return -1;
	}
	if (runner->_closed) {
		pthread_mutex_unlock(&runner->_mu);
		return -1;
	}
	int ready = runner->_readyIdx;
	size_t n = runner->_slotLen[ready];
	if (runner->_seq == *lastSeq || n == 0 || runner->_slots[ready] == NULL) {
		pthread_mutex_unlock(&runner->_mu);
		return 0;
	}
	if (outBuf == NULL || outCap < n) {
		pthread_mutex_unlock(&runner->_mu);
		return -1;
	}
	// Swap _readyIdx <-> _readIdx so we copy _slots[_readIdx] completely
	// outside _mu without blocking live SCStream callbacks.
	int prevRead = runner->_readIdx;
	runner->_readIdx = ready;
	runner->_readyIdx = prevRead;
	unsigned char *src = runner->_slots[ready];
	uint64_t seq = runner->_seq;
	pthread_mutex_unlock(&runner->_mu);

	memcpy(outBuf, src, n);
	if (outLen != NULL) {
		*outLen = n;
	}
	*lastSeq = seq;
	return 1;
}

static int deskpeer_sc_wait_pixel_buffer(void *handle, uint64_t *lastSeq, uintptr_t *outPB, int *outBGRA, int *outW, int *outH, int timeoutMs, char **errOut) {
	if (errOut != NULL) *errOut = NULL;
	if (outPB != NULL) *outPB = 0;
	if (outBGRA != NULL) *outBGRA = 0;
	if (outW != NULL) *outW = 0;
	if (outH != NULL) *outH = 0;
	if (handle == NULL) {
		return -1;
	}
	DeskPeerSCStreamRunner *runner = (__bridge DeskPeerSCStreamRunner *)handle;
	pthread_mutex_lock(&runner->_mu);

	if (timeoutMs > 0) {
		struct timeval now;
		gettimeofday(&now, NULL);
		struct timespec ts;
		ts.tv_sec = now.tv_sec + timeoutMs / 1000;
		long remMs = timeoutMs % 1000;
		ts.tv_nsec = (long)now.tv_usec * 1000L + remMs * 1000000L;
		if (ts.tv_nsec >= 1000000000L) {
			ts.tv_sec += 1;
			ts.tv_nsec -= 1000000000L;
		}
		while (!runner->_closed && runner->_errorMessage == nil && runner->_seq == *lastSeq) {
			int rc = pthread_cond_timedwait(&runner->_cond, &runner->_mu, &ts);
			if (rc != 0 && rc != EINTR) {
				break;
			}
		}
	}

	if (runner->_errorMessage != nil) {
		if (errOut != NULL) {
			@autoreleasepool {
				const char *utf8 = [runner->_errorMessage UTF8String];
				*errOut = strdup(utf8 != NULL ? utf8 : "ScreenCaptureKit stream error");
			}
		}
		pthread_mutex_unlock(&runner->_mu);
		return -1;
	}
	if (runner->_closed) {
		pthread_mutex_unlock(&runner->_mu);
		return -1;
	}
	if (runner->_seq == *lastSeq || runner->_latestPB == NULL) {
		pthread_mutex_unlock(&runner->_mu);
		return 0;
	}
	CVPixelBufferRef pb = runner->_latestPB;
	CVPixelBufferRetain(pb);
	uint64_t seq = runner->_seq;
	pthread_mutex_unlock(&runner->_mu);

	OSType pixFmt = CVPixelBufferGetPixelFormatType(pb);
	if (outPB != NULL) *outPB = (uintptr_t)pb;
	if (outBGRA != NULL) *outBGRA = (pixFmt == kCVPixelFormatType_32BGRA) ? 1 : 0;
	if (outW != NULL) *outW = (int)CVPixelBufferGetWidth(pb);
	if (outH != NULL) *outH = (int)CVPixelBufferGetHeight(pb);
	*lastSeq = seq;
	return 1;
}

static void deskpeer_sc_release_pixel_buffer(uintptr_t pbAddr) {
	if (pbAddr != 0) {
		CVPixelBufferRelease((CVPixelBufferRef)pbAddr);
	}
}

static int deskpeer_sc_copy_pixel_buffer_cpu(uintptr_t pbAddr, int w, int h, unsigned char *outBuf, size_t outCap, int *outBGRA) {
	if (pbAddr == 0 || outBuf == NULL || w <= 0 || h <= 0) {
		return 0;
	}
	CVPixelBufferRef pb = (CVPixelBufferRef)pbAddr;
	if (CVPixelBufferLockBaseAddress(pb, kCVPixelBufferLock_ReadOnly) != kCVReturnSuccess) {
		return 0;
	}
	OSType pixFmt = CVPixelBufferGetPixelFormatType(pb);
	int ok = 0;
	if (pixFmt == kCVPixelFormatType_32BGRA) {
		size_t rowBytes = CVPixelBufferGetBytesPerRow(pb);
		size_t targetRow = (size_t)w * 4;
		size_t total = targetRow * (size_t)h;
		const uint8_t *base = (const uint8_t *)CVPixelBufferGetBaseAddress(pb);
		if (base != NULL && rowBytes >= targetRow && outCap >= total &&
			CVPixelBufferGetWidth(pb) >= (size_t)w && CVPixelBufferGetHeight(pb) >= (size_t)h) {
			for (int row = 0; row < h; row++) {
				memcpy(outBuf + (size_t)row * targetRow, base + (size_t)row * rowBytes, targetRow);
			}
			if (outBGRA != NULL) *outBGRA = 1;
			ok = 1;
		}
	} else if (CVPixelBufferGetPlaneCount(pb) >= 2) {
		size_t yStride = CVPixelBufferGetBytesPerRowOfPlane(pb, 0);
		size_t uvStride = CVPixelBufferGetBytesPerRowOfPlane(pb, 1);
		const uint8_t *ySrc = (const uint8_t *)CVPixelBufferGetBaseAddressOfPlane(pb, 0);
		const uint8_t *uvSrc = (const uint8_t *)CVPixelBufferGetBaseAddressOfPlane(pb, 1);
		size_t yBytes = (size_t)w * (size_t)h;
		size_t total = yBytes + (size_t)w * ((size_t)h / 2);
		if (ySrc != NULL && uvSrc != NULL && yStride >= (size_t)w && uvStride >= (size_t)w && outCap >= total &&
			CVPixelBufferGetWidthOfPlane(pb, 0) >= (size_t)w && CVPixelBufferGetHeightOfPlane(pb, 0) >= (size_t)h) {
			for (int row = 0; row < h; row++) {
				memcpy(outBuf + (size_t)row * (size_t)w, ySrc + (size_t)row * yStride, (size_t)w);
			}
			unsigned char *uvDst = outBuf + yBytes;
			int halfH = h / 2;
			for (int row = 0; row < halfH; row++) {
				memcpy(uvDst + (size_t)row * (size_t)w, uvSrc + (size_t)row * uvStride, (size_t)w);
			}
			if (outBGRA != NULL) *outBGRA = 0;
			ok = 1;
		}
	}
	CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
	return ok;
}

static void deskpeer_sc_wake_stream(void *handle) {
	if (handle == NULL) {
		return;
	}
	DeskPeerSCStreamRunner *runner = (__bridge DeskPeerSCStreamRunner *)handle;
	pthread_mutex_lock(&runner->_mu);
	runner->_closed = YES;
	pthread_cond_broadcast(&runner->_cond);
	pthread_mutex_unlock(&runner->_mu);
}

static void deskpeer_sc_stop_stream(void *handle) {
	if (handle == NULL) {
		return;
	}
	@autoreleasepool {
		DeskPeerSCStreamRunner *runner = (DeskPeerSCStreamRunner *)CFBridgingRelease(handle);
		pthread_mutex_lock(&runner->_mu);
		runner->_closed = YES;
		SCStream *stream = runner->_stream;
		runner->_stream = nil;
		CVPixelBufferRef latestPB = runner->_latestPB;
		runner->_latestPB = NULL;
		pthread_cond_broadcast(&runner->_cond);
		pthread_mutex_unlock(&runner->_mu);
		if (latestPB != NULL) {
			CVPixelBufferRelease(latestPB);
		}
		if (stream != nil) {
			[stream removeStreamOutput:runner type:SCStreamOutputTypeScreen error:nil];
			dispatch_semaphore_t done = dispatch_semaphore_create(0);
			[stream stopCaptureWithCompletionHandler:^(NSError *error) {
				(void)error;
				dispatch_semaphore_signal(done);
			}];
			dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 1500 * NSEC_PER_MSEC));
		}
	}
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

const (
	sckStartTimeout   = 4500 * time.Millisecond
	sckStartPollSlice = 50 * time.Millisecond
)

// DisplayStream delivers contiguous NV12 frames from a continuous macOS
// ScreenCaptureKit capture stream.
type DisplayStream struct {
	Width  int
	Height int

	mu         sync.Mutex
	wakeMu     sync.Mutex
	handle     unsafe.Pointer
	wakeHandle unsafe.Pointer
	closed     atomic.Bool
	lastSeq    C.uint64_t
	frameSize  int
}

// StartDisplayStream opens a ScreenCaptureKit SCStream delivering even-aligned
// NV12 frames sized to width x height.
func StartDisplayStream(ctx context.Context, displayIndex, width, height, fps int, hideCursor bool) (*DisplayStream, error) {
	return StartDisplayStreamWithFormat(ctx, displayIndex, width, height, fps, hideCursor, false)
}

// StartDisplayStreamWithFormat opens a ScreenCaptureKit SCStream delivering
// either NV12 (bgra=false, BT.709) or 32-bit BGRA (bgra=true, sRGB) frames sized to width x height.
func StartDisplayStreamWithFormat(ctx context.Context, displayIndex, width, height, fps int, hideCursor, bgra bool) (*DisplayStream, error) {
	return StartDisplayStreamWithOptions(ctx, displayIndex, width, height, fps, hideCursor, bgra, false)
}

// sckMinimumFrameInterval returns a CMTime (value, timescale) with ~5% headroom
// below 1/fps (1000 / (fps*1050)) so macOS WindowServer VSync jitter never
// causes ScreenCaptureKit to halve 60fps capture down to 30fps.
func sckMinimumFrameInterval(fps int) (int64, int32) {
	if fps <= 0 {
		fps = 60
	}
	if fps > 120 {
		fps = 120
	}
	return 1000, int32(fps * 1050)
}

// StartDisplayStreamWithOptions opens a ScreenCaptureKit SCStream delivering
// either NV12 (bgra=false) or 32-bit BGRA (bgra=true) frames. When bt601 is
// true (for VP8), NV12 uses ITU-R BT.601 YCbCr matrix instead of BT.709.
func StartDisplayStreamWithOptions(ctx context.Context, displayIndex, width, height, fps int, hideCursor, bgra, bt601 bool) (*DisplayStream, error) {
	return startDisplayStreamInternal(ctx, displayIndex, width, height, fps, hideCursor, bgra, bt601, false, false)
}

// StartDisplayStreamPlanarYUV420 opens a ScreenCaptureKit SCStream delivering
// contiguous BT.709 planar YUV420P (I420) frames (de-interleaved from SCK NV12
// during the CVPixelBuffer readback) so planar FFmpeg encoders skip swscale.
func StartDisplayStreamPlanarYUV420(ctx context.Context, displayIndex, width, height, fps int, hideCursor bool) (*DisplayStream, error) {
	return startDisplayStreamInternal(ctx, displayIndex, width, height, fps, hideCursor, false, false, false, true)
}

// StartDisplayStreamZeroCopy opens a ScreenCaptureKit SCStream retaining
// IOSurface-backed CVPixelBufferRef frames directly for zero-copy VideoToolbox
// hardware encoding without CPU plane memcpy.
func StartDisplayStreamZeroCopy(ctx context.Context, displayIndex, width, height, fps int, hideCursor, bgra bool) (*DisplayStream, error) {
	return startDisplayStreamInternal(ctx, displayIndex, width, height, fps, hideCursor, bgra, false, true, false)
}

func startDisplayStreamInternal(ctx context.Context, displayIndex, width, height, fps int, hideCursor, bgra, bt601, zeroCopy, planarYUV420 bool) (*DisplayStream, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	w := (max(width, 2) + 1) &^ 1
	h := (max(height, 2) + 1) &^ 1
	minFrameVal, minFrameScale := sckMinimumFrameInterval(fps)
	showCursor := C.int(1)
	if hideCursor {
		showCursor = 0
	}
	bgraFlag := C.int(0)
	frameSize := w * h * 3 / 2
	if bgra {
		bgraFlag = 1
		frameSize = w * h * 4
	}
	bt601Flag := C.int(0)
	if bt601 && !bgra {
		bt601Flag = 1
	}
	zeroCopyFlag := C.int(0)
	if zeroCopy {
		zeroCopyFlag = 1
	}
	planarFlag := C.int(0)
	if planarYUV420 && !bgra && !zeroCopy {
		planarFlag = 1
	}
	var rc C.int
	var errPtr *C.char
	handle := C.deskpeer_sc_begin_start(
		C.int(max(displayIndex, 0)),
		C.int(w),
		C.int(h),
		C.int64_t(minFrameVal),
		C.int32_t(minFrameScale),
		showCursor,
		bgraFlag,
		bt601Flag,
		zeroCopyFlag,
		planarFlag,
		&rc,
		&errPtr,
	)
	if errPtr != nil {
		defer C.free(unsafe.Pointer(errPtr))
	}
	if handle == nil || rc != 0 {
		if rc == 1 {
			return nil, errors.New("ScreenCaptureKit stream requires macOS 13 or newer")
		}
		if errPtr != nil {
			return nil, errors.New(C.GoString(errPtr))
		}
		return nil, errors.New("ScreenCaptureKit stream failed to start")
	}

	deadline := time.Now().Add(sckStartTimeout)
	for {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				C.deskpeer_sc_abort_start(handle)
				return nil, err
			}
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			C.deskpeer_sc_abort_start(handle)
			return nil, errors.New("ScreenCaptureKit stream: startup timed out")
		}
		slice := min(remaining, sckStartPollSlice)
		sliceMs := max(int(slice.Milliseconds()), 1)
		var waitErrPtr *C.char
		status := C.deskpeer_sc_wait_start(handle, C.int(sliceMs), &waitErrPtr)
		if waitErrPtr != nil {
			msg := C.GoString(waitErrPtr)
			C.free(unsafe.Pointer(waitErrPtr))
			C.deskpeer_sc_abort_start(handle)
			return nil, errors.New(msg)
		}
		if status == 1 {
			break
		}
		if status < 0 {
			C.deskpeer_sc_abort_start(handle)
			return nil, errors.New("ScreenCaptureKit stream failed to start")
		}
	}

	stream := &DisplayStream{
		Width:      w,
		Height:     h,
		handle:     handle,
		wakeHandle: handle,
		frameSize:  frameSize,
	}
	return stream, nil
}

// ReadFrame blocks up to timeoutMs waiting for a new NV12 frame into buf.
// It returns (true, nil) when buf was filled, (false, nil) on timeout without a
// new frame, or an error if the stream closed or errored.
func (s *DisplayStream) ReadFrame(buf []byte, timeoutMs int) (bool, error) {
	if s == nil || s.closed.Load() {
		return false, errors.New("ScreenCaptureKit stream closed")
	}
	if len(buf) < s.frameSize {
		return false, errors.New("ScreenCaptureKit frame buffer too small")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() || s.handle == nil {
		return false, errors.New("ScreenCaptureKit stream closed")
	}
	var outLen C.size_t
	var errPtr *C.char
	rc := C.deskpeer_sc_wait_frame(
		s.handle,
		&s.lastSeq,
		(*C.uchar)(unsafe.Pointer(&buf[0])),
		C.size_t(len(buf)),
		&outLen,
		C.int(max(timeoutMs, 0)),
		&errPtr,
	)
	if errPtr != nil {
		defer C.free(unsafe.Pointer(errPtr))
		return false, errors.New(C.GoString(errPtr))
	}
	switch int(rc) {
	case 1:
		return int(outLen) == s.frameSize, nil
	case 0:
		return false, nil
	default:
		return false, errors.New("ScreenCaptureKit stream stopped")
	}
}

// FrameSize returns the byte size of one contiguous NV12 frame.
func (s *DisplayStream) FrameSize() int {
	return s.frameSize
}

// ReadPixelBuffer blocks up to timeoutMs waiting for a retained zero-copy
// CVPixelBufferRef from a stream opened with StartDisplayStreamZeroCopy.
// Callers MUST call ReleaseCVPixelBuffer(pb) exactly once when finished.
func (s *DisplayStream) ReadPixelBuffer(timeoutMs int) (pb uintptr, isBGRA bool, w, h int, got bool, err error) {
	if s == nil || s.closed.Load() {
		return 0, false, 0, 0, false, errors.New("ScreenCaptureKit stream closed")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed.Load() || s.handle == nil {
		return 0, false, 0, 0, false, errors.New("ScreenCaptureKit stream closed")
	}
	var cPB C.uintptr_t
	var cBGRA, cW, cH C.int
	var errPtr *C.char
	rc := C.deskpeer_sc_wait_pixel_buffer(
		s.handle,
		&s.lastSeq,
		&cPB,
		&cBGRA,
		&cW,
		&cH,
		C.int(max(timeoutMs, 0)),
		&errPtr,
	)
	if errPtr != nil {
		defer C.free(unsafe.Pointer(errPtr))
		return 0, false, 0, 0, false, errors.New(C.GoString(errPtr))
	}
	switch int(rc) {
	case 1:
		return uintptr(cPB), cBGRA != 0, int(cW), int(cH), cPB != 0, nil
	case 0:
		return 0, false, 0, 0, false, nil
	default:
		return 0, false, 0, 0, false, errors.New("ScreenCaptureKit stream stopped")
	}
}

// ReleaseCVPixelBuffer releases a retained CVPixelBufferRef returned by ReadPixelBuffer.
func ReleaseCVPixelBuffer(pb uintptr) {
	if pb != 0 {
		C.deskpeer_sc_release_pixel_buffer(C.uintptr_t(pb))
	}
}

// CopyCVPixelBufferPlanes copies a retained CVPixelBufferRef into dst (either
// BGRA w*h*4 or NV12 w*h*3/2) for lazy CPU readback (e.g. privacy curtain checks).
func CopyCVPixelBufferPlanes(pb uintptr, w, h int, dst []byte) (isBGRA bool, ok bool) {
	if pb == 0 || w <= 0 || h <= 0 || len(dst) == 0 {
		return false, false
	}
	var cBGRA C.int
	rc := C.deskpeer_sc_copy_pixel_buffer_cpu(
		C.uintptr_t(pb),
		C.int(w),
		C.int(h),
		(*C.uchar)(unsafe.Pointer(&dst[0])),
		C.size_t(len(dst)),
		&cBGRA,
	)
	return cBGRA != 0, rc != 0
}

// Close stops the underlying ScreenCaptureKit SCStream and frees its resources.
func (s *DisplayStream) Close() error {
	if s == nil || !s.closed.CompareAndSwap(false, true) {
		return nil
	}
	s.wakeMu.Lock()
	wake := s.wakeHandle
	s.wakeHandle = nil
	if wake != nil {
		C.deskpeer_sc_wake_stream(wake)
	}
	s.wakeMu.Unlock()

	s.mu.Lock()
	h := s.handle
	s.handle = nil
	s.mu.Unlock()
	if h != nil {
		C.deskpeer_sc_stop_stream(h)
	}
	return nil
}
