//go:build darwin && cgo

#import <AppKit/AppKit.h>
#import <CoreVideo/CoreVideo.h>
#import <Foundation/Foundation.h>
#import <Metal/Metal.h>
#import <QuartzCore/QuartzCore.h>
#include <dispatch/dispatch.h>
#include <math.h>
#include <string.h>

#import "presenter_darwin_cgo.h"
#import "presenter_darwin_shader.h"

#define DESKPEER_UPLOAD_RING_SIZE 3
#define DESKPEER_METAL_LAYER_ZPOSITION 1000.0

@interface DeskPeerMetalPresenter : NSObject {
	id<MTLTexture> _uploadRing[DESKPEER_UPLOAD_RING_SIZE];
	int _uploadW[DESKPEER_UPLOAD_RING_SIZE];
	int _uploadH[DESKPEER_UPLOAD_RING_SIZE];
	BOOL _slotInFlight[DESKPEER_UPLOAD_RING_SIZE];
}
@property (nonatomic, weak) NSView *hostView;
@property (nonatomic, strong) CAMetalLayer *metalLayer;
@property (nonatomic, strong) id<MTLDevice> device;
@property (nonatomic, strong) id<MTLCommandQueue> cmdQueue;
@property (nonatomic, strong) id<MTLRenderPipelineState> bgraPipe;
@property (nonatomic, strong) id<MTLRenderPipelineState> biplanarPipe;
@property (nonatomic, strong) id<MTLSamplerState> linearSampler;
@property (nonatomic, strong) NSCondition *uploadCond;
@property (nonatomic, strong) NSLock *layerLock;
@property (nonatomic, assign) BOOL closed;
@property (nonatomic, assign) int uploadIdx;
@property (nonatomic, assign) CVMetalTextureCacheRef texCache;
@property (nonatomic, assign) int vpX;
@property (nonatomic, assign) int vpY;
@property (nonatomic, assign) int vpW;
@property (nonatomic, assign) int vpH;
@property (nonatomic, assign) BOOL vrr;
@property (nonatomic, strong) CAShapeLayer *stageHoleMask;
@property (nonatomic, assign) int stageHoleX;
@property (nonatomic, assign) int stageHoleY;
@property (nonatomic, assign) int stageHoleW;
@property (nonatomic, assign) int stageHoleH;
@end

@implementation DeskPeerMetalPresenter
- (instancetype)init {
	self = [super init];
	if (self) {
		_uploadCond = [[NSCondition alloc] init];
		_layerLock = [[NSLock alloc] init];
	}
	return self;
}
- (int)acquireUploadSlot:(int)w height:(int)h outTexture:(id<MTLTexture> __strong *)texOut {
	[self.uploadCond lock];
	int slot = self.uploadIdx;
	NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:0.25];
	while (_slotInFlight[slot]) {
		if (![self.uploadCond waitUntilDate:deadline]) {
			[self.uploadCond unlock];
			return -1;
		}
	}
	_slotInFlight[slot] = YES;
	self.uploadIdx = (slot + 1) % DESKPEER_UPLOAD_RING_SIZE;
	[self.uploadCond unlock];

	if (!_uploadRing[slot] || _uploadW[slot] != w || _uploadH[slot] != h) {
		MTLTextureDescriptor *td = [MTLTextureDescriptor texture2DDescriptorWithPixelFormat:MTLPixelFormatBGRA8Unorm width:(NSUInteger)w height:(NSUInteger)h mipmapped:NO];
		td.usage = MTLTextureUsageShaderRead;
		_uploadRing[slot] = [self.device newTextureWithDescriptor:td];
		_uploadW[slot] = w;
		_uploadH[slot] = h;
		if (!_uploadRing[slot]) {
			[self releaseUploadSlot:slot];
			return -2;
		}
	}
	*texOut = _uploadRing[slot];
	return slot;
}
- (void)releaseUploadSlot:(int)slot {
	if (slot < 0 || slot >= DESKPEER_UPLOAD_RING_SIZE) return;
	[self.uploadCond lock];
	_slotInFlight[slot] = NO;
	[self.uploadCond signal];
	[self.uploadCond unlock];
}
- (void)dealloc {
	if (_texCache != NULL) {
		CVMetalTextureCacheFlush(_texCache, 0);
		CFRelease(_texCache);
		_texCache = NULL;
	}
}
@end

int deskpeer_display_has_avsamplebuffer_layer(void) {
	return NSClassFromString(@"AVSampleBufferDisplayLayer") != nil ? 1 : 0;
}

// deskpeer_update_stage_hole_mask rebuilds the even-odd mask that keeps the
// video layer opaque everywhere except a capsule-shaped cut-out. MyGo draws
// the collapsed fullscreen pull handle on the surface *below* this layer, so
// without the cut-out the handle is invisible over live video (L-090).
// Hole coordinates are window points with a top-left origin; they are
// converted into the layer's own (bottom-left unless flipped) coordinates.
static void deskpeer_update_stage_hole_mask(DeskPeerMetalPresenter *p) {
	if (!p) return;
	[p.layerLock lock];
	if (p.closed || !p.metalLayer || !p.hostView) {
		[p.layerLock unlock];
		return;
	}
	CAMetalLayer *layer = p.metalLayer;
	NSView *view = p.hostView;
	CAShapeLayer *mask = p.stageHoleMask;
	[p.layerLock unlock];
	if (!mask) return;

	CGRect bounds = layer.bounds;
	CGRect hole = CGRectZero;
	if (p.stageHoleW > 0 && p.stageHoleH > 0) {
		CGRect frame = layer.frame;
		CGFloat x = (CGFloat)p.stageHoleX - frame.origin.x;
		CGFloat y = 0.0;
		if ([view isFlipped]) {
			y = (CGFloat)p.stageHoleY - frame.origin.y;
		} else {
			CGFloat viewH = view.bounds.size.height;
			CGFloat layerTop = viewH - (frame.origin.y + frame.size.height);
			CGFloat holeTopFromLayerTop = (CGFloat)p.stageHoleY - layerTop;
			y = frame.size.height - holeTopFromLayerTop - (CGFloat)p.stageHoleH;
		}
		hole = CGRectMake(x, y, (CGFloat)p.stageHoleW, (CGFloat)p.stageHoleH);
		// Shrink by a point so the pill's anti-aliased edge overlaps video
		// instead of exposing the MyGo stage backdrop around the capsule.
		hole = CGRectInset(hole, 1.0, 1.0);
		if (hole.size.width < 1.0 || hole.size.height < 1.0) hole = CGRectZero;
	}

	[CATransaction begin];
	[CATransaction setDisableActions:YES];
	if (CGRectIsEmpty(hole)) {
		// No hole: detach the mask so QuartzCore can keep the direct
		// scanout path instead of compositing through an offscreen pass.
		if (layer.mask == mask) layer.mask = nil;
	} else {
		mask.frame = bounds;
		CGMutablePathRef path = CGPathCreateMutable();
		CGPathAddRect(path, NULL, bounds);
		CGFloat radius = MIN(hole.size.width, hole.size.height) / 2.0;
		CGPathAddRoundedRect(path, NULL, hole, radius, radius);
		mask.fillRule = kCAFillRuleEvenOdd;
		mask.fillColor = [NSColor blackColor].CGColor;
		mask.path = path;
		CGPathRelease(path);
		if (layer.mask != mask) layer.mask = mask;
	}
	[CATransaction commit];
}

static void deskpeer_apply_layer_geometry(DeskPeerMetalPresenter *p, int x, int y, int w, int h) {
	if (!p) return;
	[p.layerLock lock];
	if (p.closed || !p.metalLayer || !p.hostView) {
		[p.layerLock unlock];
		return;
	}
	CAMetalLayer *layer = p.metalLayer;
	NSView *view = p.hostView;
	[p.layerLock unlock];

	CGFloat scale = view.window ? view.window.backingScaleFactor : 1.0;
	if (scale <= 0.0) scale = 1.0;
	layer.contentsScale = scale;

	CGFloat ptX = (CGFloat)x / scale;
	CGFloat ptY = (CGFloat)y / scale;
	CGFloat ptW = (CGFloat)w / scale;
	CGFloat ptH = (CGFloat)h / scale;
	if (![view isFlipped]) {
		CGFloat viewH = view.bounds.size.height;
		ptY = viewH - ptY - ptH;
	}
	[CATransaction begin];
	[CATransaction setDisableActions:YES];
	layer.frame = CGRectMake(ptX, ptY, ptW, ptH);
	layer.drawableSize = CGSizeMake((CGFloat)w, (CGFloat)h);
	[CATransaction commit];
	deskpeer_update_stage_hole_mask(p);
}

static id<MTLRenderPipelineState> deskpeer_make_pipeline(id<MTLDevice> dev, id<MTLLibrary> lib, NSString *fragName, NSError **errOut) {
	id<MTLFunction> vs = [lib newFunctionWithName:@"deskpeer_vs"];
	id<MTLFunction> fs = [lib newFunctionWithName:fragName];
	if (!vs || !fs) return nil;
	MTLRenderPipelineDescriptor *desc = [[MTLRenderPipelineDescriptor alloc] init];
	desc.vertexFunction = vs;
	desc.fragmentFunction = fs;
	desc.colorAttachments[0].pixelFormat = MTLPixelFormatBGRA8Unorm;
	return [dev newRenderPipelineStateWithDescriptor:desc error:errOut];
}

void *deskpeer_display_create(uintptr_t nativeHandle, int w, int h, int vrr, int *errCode) {
	if (errCode) *errCode = 0;
	if (nativeHandle == 0 || w <= 0 || h <= 0) {
		if (errCode) *errCode = -1;
		return NULL;
	}

	@autoreleasepool {
		id<MTLDevice> dev = MTLCreateSystemDefaultDevice();
		if (!dev) {
			if (errCode) *errCode = -2;
			return NULL;
		}
		id<MTLCommandQueue> q = [dev newCommandQueue];
		if (!q) {
			if (errCode) *errCode = -3;
			return NULL;
		}

		NSString *src = [NSString stringWithUTF8String:kDeskPeerMetalShaderSource];
		NSError *nsErr = nil;
		id<MTLLibrary> lib = [dev newLibraryWithSource:src options:nil error:&nsErr];
		if (!lib) {
			if (errCode) *errCode = -4;
			return NULL;
		}
		id<MTLRenderPipelineState> bgraPipe = deskpeer_make_pipeline(dev, lib, @"deskpeer_fs_bgra", &nsErr);
		id<MTLRenderPipelineState> biPipe = deskpeer_make_pipeline(dev, lib, @"deskpeer_fs_biplanar", &nsErr);
		if (!bgraPipe || !biPipe) {
			if (errCode) *errCode = -5;
			return NULL;
		}

		MTLSamplerDescriptor *sd = [[MTLSamplerDescriptor alloc] init];
		sd.minFilter = MTLSamplerMinMagFilterLinear;
		sd.magFilter = MTLSamplerMinMagFilterLinear;
		sd.sAddressMode = MTLSamplerAddressModeClampToEdge;
		sd.tAddressMode = MTLSamplerAddressModeClampToEdge;
		id<MTLSamplerState> samp = [dev newSamplerStateWithDescriptor:sd];
		if (!samp) {
			if (errCode) *errCode = -6;
			return NULL;
		}

		CVMetalTextureCacheRef cache = NULL;
		if (CVMetalTextureCacheCreate(kCFAllocatorDefault, NULL, dev, NULL, &cache) != kCVReturnSuccess || !cache) {
			if (errCode) *errCode = -7;
			return NULL;
		}

		DeskPeerMetalPresenter *p = [[DeskPeerMetalPresenter alloc] init];
		p.device = dev;
		p.cmdQueue = q;
		p.bgraPipe = bgraPipe;
		p.biplanarPipe = biPipe;
		p.linearSampler = samp;
		p.texCache = cache;
		p.vpW = w;
		p.vpH = h;
		p.vrr = vrr != 0;

		__block int attachRC = 0;
		void (^attachBlock)(void) = ^{
			id rawObj = (__bridge id)(void *)nativeHandle;
			NSView *view = nil;
			if ([rawObj isKindOfClass:[NSWindow class]]) {
				view = [(NSWindow *)rawObj contentView];
			} else if ([rawObj isKindOfClass:[NSView class]]) {
				view = (NSView *)rawObj;
			}
			if (!view) {
				attachRC = -8;
				return;
			}
			[view setWantsLayer:YES];
			CALayer *rootLayer = [view layer];
			if (!rootLayer) {
				attachRC = -9;
				return;
			}
			CAMetalLayer *layer = [CAMetalLayer layer];
			layer.device = p.device;
			layer.pixelFormat = MTLPixelFormatBGRA8Unorm;
			CGColorSpaceRef srgb = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
			if (srgb != NULL) {
				layer.colorspace = srgb;
				CGColorSpaceRelease(srgb);
			}
			layer.framebufferOnly = YES;
			layer.presentsWithTransaction = NO;
			layer.opaque = YES;
			layer.hidden = YES;
			// Sit above MyGo's MyGoSurfaceView subview backing layer (zPosition 0)
			// on contentView.layer without attaching into MyGoSurfaceView.layer.sublayers,
			// which MyGo scans to locate its own renderer CAMetalLayer.
			layer.zPosition = DESKPEER_METAL_LAYER_ZPOSITION;
			if ([layer respondsToSelector:@selector(setDisplaySyncEnabled:)]) {
				layer.displaySyncEnabled = p.vrr ? NO : YES;
			}
			CGFloat scale = view.window ? view.window.backingScaleFactor : 1.0;
			if (scale <= 0.0) scale = 1.0;
			layer.contentsScale = scale;

			CAShapeLayer *holeMask = [CAShapeLayer layer];
			holeMask.fillRule = kCAFillRuleEvenOdd;
			holeMask.fillColor = [NSColor blackColor].CGColor;
			p.stageHoleMask = holeMask;
			p.hostView = view;
			p.metalLayer = layer;
			deskpeer_apply_layer_geometry(p, 0, 0, w, h);
			[rootLayer addSublayer:layer];
		};

		if ([NSThread isMainThread]) {
			attachBlock();
		} else {
			dispatch_sync(dispatch_get_main_queue(), attachBlock);
		}
		if (attachRC != 0) {
			if (errCode) *errCode = attachRC;
			return NULL;
		}
		return (__bridge_retained void *)p;
	}
}

int deskpeer_display_set_viewport(void *handle, int x, int y, int w, int h) {
	if (!handle || w <= 0 || h <= 0) return -1;
	DeskPeerMetalPresenter *p = (__bridge DeskPeerMetalPresenter *)handle;
	p.vpX = x;
	p.vpY = y;
	p.vpW = w;
	p.vpH = h;
	if ([NSThread isMainThread]) {
		deskpeer_apply_layer_geometry(p, x, y, w, h);
	} else {
		dispatch_async(dispatch_get_main_queue(), ^{
			deskpeer_apply_layer_geometry(p, x, y, w, h);
		});
	}
	return 0;
}

void deskpeer_display_set_visible(void *handle, int visible) {
	if (!handle) return;
	DeskPeerMetalPresenter *p = (__bridge DeskPeerMetalPresenter *)handle;
	BOOL hidden = visible ? NO : YES;
	void (^visBlock)(void) = ^{
		[p.layerLock lock];
		CAMetalLayer *layer = p.closed ? nil : p.metalLayer;
		[p.layerLock unlock];
		if (!layer) return;
		[CATransaction begin];
		[CATransaction setDisableActions:YES];
		if (!hidden) {
			layer.zPosition = DESKPEER_METAL_LAYER_ZPOSITION;
		}
		layer.hidden = hidden;
		[CATransaction commit];
	};
	if ([NSThread isMainThread]) {
		visBlock();
	} else {
		dispatch_async(dispatch_get_main_queue(), visBlock);
	}
}

int deskpeer_display_set_stage_hole(void *handle, int x, int y, int w, int h) {
	if (!handle) return -1;
	DeskPeerMetalPresenter *p = (__bridge DeskPeerMetalPresenter *)handle;
	void (^holeBlock)(void) = ^{
		p.stageHoleX = x;
		p.stageHoleY = y;
		p.stageHoleW = w;
		p.stageHoleH = h;
		deskpeer_update_stage_hole_mask(p);
	};
	if ([NSThread isMainThread]) {
		holeBlock();
	} else {
		dispatch_async(dispatch_get_main_queue(), holeBlock);
	}
	return 0;
}

static int deskpeer_encode_and_present(
	DeskPeerMetalPresenter *p, id<MTLTexture> tex0, id<MTLTexture> tex1, BOOL biplanar,
	const DeskPeerUniforms *u, void (^onComplete)(void)
) {
	@autoreleasepool {
		[p.layerLock lock];
		CAMetalLayer *layer = p.closed ? nil : p.metalLayer;
		[p.layerLock unlock];
		if (!layer) {
			if (onComplete) onComplete();
			return -9;
		}
		CGSize dSize = layer.drawableSize;
		if (dSize.width <= 0.0 || dSize.height <= 0.0) {
			if (onComplete) onComplete();
			return -10;
		}
		id<CAMetalDrawable> drawable = [layer nextDrawable];
		if (!drawable) {
			if (onComplete) onComplete();
			return -10;
		}
		MTLRenderPassDescriptor *rpd = [MTLRenderPassDescriptor renderPassDescriptor];
		rpd.colorAttachments[0].texture = drawable.texture;
		rpd.colorAttachments[0].loadAction = MTLLoadActionClear;
		rpd.colorAttachments[0].clearColor = MTLClearColorMake(0.0, 0.0, 0.0, 1.0);
		rpd.colorAttachments[0].storeAction = MTLStoreActionStore;

		id<MTLCommandBuffer> cmdBuf = [p.cmdQueue commandBuffer];
		if (!cmdBuf) {
			if (onComplete) onComplete();
			return -11;
		}
		id<MTLRenderCommandEncoder> enc = [cmdBuf renderCommandEncoderWithDescriptor:rpd];
		[enc setRenderPipelineState:(biplanar ? p.biplanarPipe : p.bgraPipe)];
		[enc setVertexBytes:u length:sizeof(*u) atIndex:0];
		[enc setFragmentBytes:u length:sizeof(*u) atIndex:0];
		[enc setFragmentSamplerState:p.linearSampler atIndex:0];
		[enc setFragmentTexture:tex0 atIndex:0];
		if (biplanar && tex1) {
			[enc setFragmentTexture:tex1 atIndex:1];
		}
		[enc drawPrimitives:MTLPrimitiveTypeTriangleStrip vertexStart:0 vertexCount:4];
		[enc endEncoding];

		[cmdBuf presentDrawable:drawable];
		if (onComplete) {
			[cmdBuf addCompletedHandler:^(__unused id<MTLCommandBuffer> cb) {
				onComplete();
			}];
		}
		[cmdBuf commit];
		CVMetalTextureCacheFlush(p.texCache, 0);
		return 0;
	}
}

int deskpeer_display_present_cvpixelbuffer(
	void *handle, uintptr_t pbHandle,
	int srcX, int srcY, int srcCropW, int srcCropH,
	int dstX, int dstY, int dstW, int dstH, float sharpen
) {
	if (!handle || pbHandle == 0) return -1;
	DeskPeerMetalPresenter *p = (__bridge DeskPeerMetalPresenter *)handle;
	CVPixelBufferRef pb = (CVPixelBufferRef)pbHandle;
	if (CVPixelBufferGetIOSurface(pb) == NULL) return -2;

	int srcW = (int)CVPixelBufferGetWidth(pb);
	int srcH = (int)CVPixelBufferGetHeight(pb);
	if (srcW <= 0 || srcH <= 0) return -3;

	OSType pf = CVPixelBufferGetPixelFormatType(pb);
	size_t planes = CVPixelBufferGetPlaneCount(pb);
	CFRetain(pb);

	DeskPeerUniforms u;
	if (planes == 0) {
		MTLPixelFormat mtlFmt = (pf == kCVPixelFormatType_32RGBA) ? MTLPixelFormatRGBA8Unorm : MTLPixelFormatBGRA8Unorm;
		CVMetalTextureRef cv0 = NULL;
		CVReturn cvr = CVMetalTextureCacheCreateTextureFromImage(
			kCFAllocatorDefault, p.texCache, pb, NULL, mtlFmt, (size_t)srcW, (size_t)srcH, 0, &cv0
		);
		if (cvr != kCVReturnSuccess || !cv0) {
			CFRelease(pb);
			return -4;
		}
		id<MTLTexture> tex0 = CVMetalTextureGetTexture(cv0);
		deskpeer_fill_uniforms(&u, p.vpW, p.vpH, srcW, srcH, srcX, srcY, srcCropW, srcCropH, dstX, dstY, dstW, dstH, sharpen, 1, 0);
		return deskpeer_encode_and_present(p, tex0, nil, NO, &u, ^{
			CFRelease(cv0);
			CFRelease(pb);
		});
	}

	if (planes < 2) {
		CFRelease(pb);
		return -5;
	}
	size_t yW = CVPixelBufferGetWidthOfPlane(pb, 0);
	size_t yH = CVPixelBufferGetHeightOfPlane(pb, 0);
	size_t uvW = CVPixelBufferGetWidthOfPlane(pb, 1);
	size_t uvH = CVPixelBufferGetHeightOfPlane(pb, 1);

	CVMetalTextureRef cvY = NULL, cvUV = NULL;
	CVReturn r0 = CVMetalTextureCacheCreateTextureFromImage(kCFAllocatorDefault, p.texCache, pb, NULL, MTLPixelFormatR8Unorm, yW, yH, 0, &cvY);
	CVReturn r1 = CVMetalTextureCacheCreateTextureFromImage(kCFAllocatorDefault, p.texCache, pb, NULL, MTLPixelFormatRG8Unorm, uvW, uvH, 1, &cvUV);
	if (r0 != kCVReturnSuccess || r1 != kCVReturnSuccess || !cvY || !cvUV) {
		if (cvY) CFRelease(cvY);
		if (cvUV) CFRelease(cvUV);
		CFRelease(pb);
		return -6;
	}
	int isFull = (pf == kCVPixelFormatType_420YpCbCr8BiPlanarFullRange ||
	              pf == kCVPixelFormatType_444YpCbCr8BiPlanarFullRange) ? 1 : 0;
	int isBT601 = 0;
	if (@available(macOS 12.0, *)) {
		CFTypeRef matrix = CVBufferCopyAttachment(pb, kCVImageBufferYCbCrMatrixKey, NULL);
		if (matrix) {
			if (CFEqual(matrix, kCVImageBufferYCbCrMatrix_ITU_R_601_4)) {
				isBT601 = 1;
			}
			CFRelease(matrix);
		}
	}
	id<MTLTexture> texY = CVMetalTextureGetTexture(cvY);
	id<MTLTexture> texUV = CVMetalTextureGetTexture(cvUV);
	deskpeer_fill_uniforms(&u, p.vpW, p.vpH, srcW, srcH, srcX, srcY, srcCropW, srcCropH, dstX, dstY, dstW, dstH, sharpen, isFull, isBT601);
	return deskpeer_encode_and_present(p, texY, texUV, YES, &u, ^{
		CFRelease(cvY);
		CFRelease(cvUV);
		CFRelease(pb);
	});
}

int deskpeer_display_present_bgra(
	void *handle, const uint8_t *pixels, int stride, int srcW, int srcH,
	int srcX, int srcY, int srcCropW, int srcCropH,
	int dstX, int dstY, int dstW, int dstH, float sharpen
) {
	if (!handle || !pixels || srcW <= 0 || srcH <= 0 || stride < srcW * 4) return -1;
	DeskPeerMetalPresenter *p = (__bridge DeskPeerMetalPresenter *)handle;
	id<MTLTexture> uploadTex = nil;
	int slot = [p acquireUploadSlot:srcW height:srcH outTexture:&uploadTex];
	if (slot < 0 || !uploadTex) return -2;

	[uploadTex replaceRegion:MTLRegionMake2D(0, 0, (NSUInteger)srcW, (NSUInteger)srcH) mipmapLevel:0 withBytes:pixels bytesPerRow:(NSUInteger)stride];

	DeskPeerUniforms u;
	deskpeer_fill_uniforms(&u, p.vpW, p.vpH, srcW, srcH, srcX, srcY, srcCropW, srcCropH, dstX, dstY, dstW, dstH, sharpen, 1, 0);
	return deskpeer_encode_and_present(p, uploadTex, nil, NO, &u, ^{
		[p releaseUploadSlot:slot];
	});
}

void deskpeer_display_destroy(void *handle) {
	if (!handle) return;
	DeskPeerMetalPresenter *p = (__bridge_transfer DeskPeerMetalPresenter *)handle;
	[p.layerLock lock];
	p.closed = YES;
	CAMetalLayer *layer = p.metalLayer;
	p.metalLayer = nil;
	[p.layerLock unlock];
	if (layer) {
		void (^rmBlock)(void) = ^{
			[CATransaction begin];
			[CATransaction setDisableActions:YES];
			layer.hidden = YES;
			[layer removeFromSuperlayer];
			[CATransaction commit];
		};
		if ([NSThread isMainThread]) {
			rmBlock();
		} else {
			dispatch_sync(dispatch_get_main_queue(), rmBlock);
		}
	}
}

int deskpeer_display_probe_layer_zorder_for_test(double *layerZOut, double *surfaceZOut, int *surfaceSublayersOut, int *hiddenAfterShowOut,
	int *maskNoHoleOut, int *maskWithHoleOut, int *maskAfterClearOut, int *colorspaceIsSRGBOut) {
	if (![NSThread isMainThread]) {
		return -100;
	}
	@autoreleasepool {
		NSView *content = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 640, 360)];
		[content setWantsLayer:YES];
		NSView *surface = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 640, 360)];
		[surface setWantsLayer:YES];
		[content addSubview:surface];

		int errCode = 0;
		void *handle = deskpeer_display_create((uintptr_t)(__bridge void *)content, 640, 360, 1, &errCode);
		if (!handle) {
			return errCode != 0 ? errCode : -101;
		}
		deskpeer_display_set_visible(handle, 1);

		CAMetalLayer *found = nil;
		for (CALayer *sub in content.layer.sublayers) {
			if ([sub isKindOfClass:[CAMetalLayer class]]) {
				found = (CAMetalLayer *)sub;
				break;
			}
		}
		if (!found) {
			deskpeer_display_destroy(handle);
			return -102;
		}
		if (layerZOut) *layerZOut = (double)found.zPosition;
		if (surfaceZOut) *surfaceZOut = surface.layer ? (double)surface.layer.zPosition : 0.0;
		if (surfaceSublayersOut) *surfaceSublayersOut = surface.layer ? (int)surface.layer.sublayers.count : 0;
		if (hiddenAfterShowOut) *hiddenAfterShowOut = found.hidden ? 1 : 0;
		if (maskNoHoleOut) *maskNoHoleOut = found.mask != nil ? 1 : 0;
		deskpeer_display_set_stage_hole(handle, 20, 20, 120, 24);
		if (maskWithHoleOut) *maskWithHoleOut = found.mask != nil ? 1 : 0;
		deskpeer_display_set_stage_hole(handle, 0, 0, 0, 0);
		if (maskAfterClearOut) *maskAfterClearOut = found.mask != nil ? 1 : 0;
		if (colorspaceIsSRGBOut) {
			CFStringRef csName = found.colorspace != NULL ? CGColorSpaceGetName(found.colorspace) : NULL;
			*colorspaceIsSRGBOut = (csName != NULL && CFEqual(csName, kCGColorSpaceSRGB)) ? 1 : 0;
		}

		deskpeer_display_destroy(handle);
		return 0;
	}
}
