//go:build darwin && cgo

#import <AppKit/AppKit.h>
#import <CoreVideo/CoreVideo.h>
#import <Foundation/Foundation.h>
#import <Metal/Metal.h>
#import <QuartzCore/QuartzCore.h>
#include <dispatch/dispatch.h>
#include <malloc/malloc.h>
#include <math.h>
#include <pthread.h>
#include <string.h>
#include <unistd.h>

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
	@autoreleasepool {
		[self.uploadCond lock];
		int slot = self.uploadIdx;
		NSDate *deadline = [[NSDate alloc] initWithTimeIntervalSinceNow:0.25];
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
			MTLTextureDescriptor *td = [[MTLTextureDescriptor alloc] init];
			td.textureType = MTLTextureType2D;
			td.pixelFormat = MTLPixelFormatBGRA8Unorm;
			td.width = (NSUInteger)w;
			td.height = (NSUInteger)h;
			td.mipmapLevelCount = 1;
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
}
- (void)releaseUploadSlot:(int)slot {
	if (slot < 0 || slot >= DESKPEER_UPLOAD_RING_SIZE) return;
	[self.uploadCond lock];
	_slotInFlight[slot] = NO;
	[self.uploadCond signal];
	[self.uploadCond unlock];
}
@end

int deskpeer_display_has_avsamplebuffer_layer(void) {
	return NSClassFromString(@"AVSampleBufferDisplayLayer") != nil ? 1 : 0;
}

int deskpeer_display_is_main_thread(void) {
	return [NSThread isMainThread] ? 1 : 0;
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

		DeskPeerMetalPresenter *p = [[DeskPeerMetalPresenter alloc] init];
		p.device = dev;
		p.cmdQueue = q;
		p.bgraPipe = bgraPipe;
		p.biplanarPipe = biPipe;
		p.linearSampler = samp;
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
			if ([layer respondsToSelector:@selector(setMaximumDrawableCount:)]) {
				layer.maximumDrawableCount = 2;
			}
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
	@autoreleasepool {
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
}

void deskpeer_display_set_visible(void *handle, int visible) {
	if (!handle) return;
	@autoreleasepool {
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
}

int deskpeer_display_set_stage_hole(void *handle, int x, int y, int w, int h) {
	if (!handle) return -1;
	@autoreleasepool {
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
}

static int deskpeer_encode_and_present_ex(
	DeskPeerMetalPresenter *p, id<MTLTexture> tex0, id<MTLTexture> tex1, BOOL biplanar,
	const DeskPeerUniforms *u,
	int applyGeom, int geomX, int geomY, int geomW, int geomH,
	int syncTx,
	int showInTx,
	void (^onComplete)(void)
) {
	@autoreleasepool {
		[p.layerLock lock];
		CAMetalLayer *layer = p.closed ? nil : p.metalLayer;
		[p.layerLock unlock];
		if (!layer) {
			if (onComplete) onComplete();
			return -9;
		}
		BOOL onMain = [NSThread isMainThread];
		BOOL wantGeom = (applyGeom != 0 && geomW > 0 && geomH > 0);
		BOOL useTransaction = ((syncTx != 0 || showInTx != 0) && onMain);
		int oldX = p.vpX, oldY = p.vpY, oldW = p.vpW, oldH = p.vpH;
		BOOL geomAppliedEarly = NO;

		if (useTransaction) {
			[CATransaction begin];
			[CATransaction setDisableActions:YES];
			if (wantGeom) {
				deskpeer_apply_layer_geometry(p, geomX, geomY, geomW, geomH);
				geomAppliedEarly = YES;
			}
			layer.presentsWithTransaction = YES;
		} else {
			if (wantGeom && onMain) {
				deskpeer_apply_layer_geometry(p, geomX, geomY, geomW, geomH);
				geomAppliedEarly = YES;
			}
			if (onMain && layer.presentsWithTransaction) {
				[CATransaction begin];
				[CATransaction setDisableActions:YES];
				layer.presentsWithTransaction = NO;
				[CATransaction commit];
			}
		}

		void (^abortPresent)(void) = ^{
			if (useTransaction) {
				if (geomAppliedEarly && oldW > 0 && oldH > 0) {
					deskpeer_apply_layer_geometry(p, oldX, oldY, oldW, oldH);
				}
				layer.presentsWithTransaction = NO;
				[CATransaction commit];
			} else if (geomAppliedEarly && onMain && oldW > 0 && oldH > 0) {
				deskpeer_apply_layer_geometry(p, oldX, oldY, oldW, oldH);
			}
			if (onComplete) onComplete();
		};

		CGSize dSize = layer.drawableSize;
		if (dSize.width <= 0.0 || dSize.height <= 0.0) {
			abortPresent();
			return -10;
		}
		id<CAMetalDrawable> drawable = [layer nextDrawable];
		if (!drawable) {
			abortPresent();
			return -10;
		}
		MTLRenderPassDescriptor *rpd = [MTLRenderPassDescriptor renderPassDescriptor];
		rpd.colorAttachments[0].texture = drawable.texture;
		rpd.colorAttachments[0].loadAction = MTLLoadActionClear;
		rpd.colorAttachments[0].clearColor = MTLClearColorMake(0.0, 0.0, 0.0, 1.0);
		rpd.colorAttachments[0].storeAction = MTLStoreActionStore;

		id<MTLCommandBuffer> cmdBuf = [p.cmdQueue commandBuffer];
		if (!cmdBuf) {
			abortPresent();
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

		if (onComplete) {
			[cmdBuf addCompletedHandler:^(__unused id<MTLCommandBuffer> cb) {
				onComplete();
			}];
		}
		if (useTransaction) {
			[cmdBuf commit];
			[cmdBuf waitUntilScheduled];
			[drawable present];
			if (showInTx != 0) {
				layer.zPosition = DESKPEER_METAL_LAYER_ZPOSITION;
				layer.hidden = NO;
			}
			[CATransaction commit];
			// Reset presentsWithTransaction inside its own explicit transaction
			// so the change commits immediately instead of lingering in the
			// AppKit RunLoop's implicit transaction when background frames arrive.
			[CATransaction begin];
			[CATransaction setDisableActions:YES];
			layer.presentsWithTransaction = NO;
			[CATransaction commit];
			if (wantGeom) {
				p.vpX = geomX;
				p.vpY = geomY;
				p.vpW = geomW;
				p.vpH = geomH;
			}
			return 0;
		}
		[cmdBuf presentDrawable:drawable];
		[cmdBuf commit];
		if (syncTx != 0 || showInTx != 0) {
			[cmdBuf waitUntilCompleted];
		}
		if (wantGeom) {
			p.vpX = geomX;
			p.vpY = geomY;
			p.vpW = geomW;
			p.vpH = geomH;
			if (!geomAppliedEarly) {
				dispatch_async(dispatch_get_main_queue(), ^{
					deskpeer_apply_layer_geometry(p, geomX, geomY, geomW, geomH);
				});
			}
		}
		if (showInTx != 0) {
			deskpeer_display_set_visible((__bridge void *)p, 1);
		}
		return 0;
	}
}

static id<MTLTexture> deskpeer_new_iosurface_plane_texture(
	id<MTLDevice> dev, IOSurfaceRef surf, MTLPixelFormat fmt, size_t w, size_t h, size_t plane
) __attribute__((ns_returns_retained));

static id<MTLTexture> deskpeer_new_iosurface_plane_texture(
	id<MTLDevice> dev, IOSurfaceRef surf, MTLPixelFormat fmt, size_t w, size_t h, size_t plane
) {
	if (!dev || !surf || w == 0 || h == 0) return nil;
	MTLTextureDescriptor *td = [[MTLTextureDescriptor alloc] init];
	if (!td) return nil;
	td.textureType = MTLTextureType2D;
	td.pixelFormat = fmt;
	td.width = (NSUInteger)w;
	td.height = (NSUInteger)h;
	td.mipmapLevelCount = 1;
	td.usage = MTLTextureUsageShaderRead;
	return [dev newTextureWithDescriptor:td iosurface:surf plane:(NSUInteger)plane];
}

// deskpeer_bind_cvpixelbuffer_textures wraps a CVPixelBuffer's backing
// IOSurface directly as zero-copy Metal plane textures without
// CVMetalTextureCache, avoiding both CoreVideo's cached texture/CFString
// retention on fresh 4:4:4 decoded buffers and autoreleased
// MTLTextureDescriptorInternal leaks on non-RunLoop Go worker threads.
static int deskpeer_bind_cvpixelbuffer_textures(
	id<MTLDevice> dev,
	CVPixelBufferRef pb,
	id<MTLTexture> __strong *tex0Out,
	id<MTLTexture> __strong *tex1Out,
	BOOL *biplanarOut,
	int *srcWOut,
	int *srcHOut,
	int *isFullOut,
	int *isBT601Out
) {
	if (!dev || !pb || !tex0Out || !tex1Out || !biplanarOut) return -1;
	@autoreleasepool {
		IOSurfaceRef surf = CVPixelBufferGetIOSurface(pb);
		if (surf == NULL) return -2;

		int srcW = (int)CVPixelBufferGetWidth(pb);
		int srcH = (int)CVPixelBufferGetHeight(pb);
		if (srcW <= 0 || srcH <= 0) return -3;
		if (srcWOut) *srcWOut = srcW;
		if (srcHOut) *srcHOut = srcH;

		OSType pf = CVPixelBufferGetPixelFormatType(pb);
		size_t planes = CVPixelBufferGetPlaneCount(pb);
		if (planes == 0) {
			MTLPixelFormat mtlFmt = (pf == kCVPixelFormatType_32RGBA) ? MTLPixelFormatRGBA8Unorm : MTLPixelFormatBGRA8Unorm;
			id<MTLTexture> tex0 = deskpeer_new_iosurface_plane_texture(dev, surf, mtlFmt, (size_t)srcW, (size_t)srcH, 0);
			if (!tex0) return -4;
			*tex0Out = tex0;
			*tex1Out = nil;
			*biplanarOut = NO;
			if (isFullOut) *isFullOut = 1;
			if (isBT601Out) *isBT601Out = 0;
			return 0;
		}
		if (planes < 2) {
			return -5;
		}
		size_t yW = CVPixelBufferGetWidthOfPlane(pb, 0);
		size_t yH = CVPixelBufferGetHeightOfPlane(pb, 0);
		size_t uvW = CVPixelBufferGetWidthOfPlane(pb, 1);
		size_t uvH = CVPixelBufferGetHeightOfPlane(pb, 1);
		id<MTLTexture> texY = deskpeer_new_iosurface_plane_texture(dev, surf, MTLPixelFormatR8Unorm, yW, yH, 0);
		id<MTLTexture> texUV = deskpeer_new_iosurface_plane_texture(dev, surf, MTLPixelFormatRG8Unorm, uvW, uvH, 1);
		if (!texY || !texUV) {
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
		*tex0Out = texY;
		*tex1Out = texUV;
		*biplanarOut = YES;
		if (isFullOut) *isFullOut = isFull;
		if (isBT601Out) *isBT601Out = isBT601;
		return 0;
	}
}

int deskpeer_display_present_cvpixelbuffer_sync(
	void *handle, uintptr_t pbHandle,
	int vpW, int vpH,
	int srcX, int srcY, int srcCropW, int srcCropH,
	int dstX, int dstY, int dstW, int dstH, float sharpen,
	int applyGeom, int geomX, int geomY, int geomW, int geomH,
	int syncTx,
	int showInTx
) {
	if (!handle || pbHandle == 0) return -1;
	// Go worker M threads have no AppKit RunLoop or outer autorelease pool;
	// wrap the full entry point so autoreleased MTLTextureDescriptor and Metal
	// command objects drain on every frame instead of accumulating in the
	// thread root pool.
	@autoreleasepool {
		DeskPeerMetalPresenter *p = (__bridge DeskPeerMetalPresenter *)handle;
		CVPixelBufferRef pb = (CVPixelBufferRef)pbHandle;

		id<MTLTexture> tex0 = nil;
		id<MTLTexture> tex1 = nil;
		BOOL biplanar = NO;
		int srcW = 0, srcH = 0, isFull = 1, isBT601 = 0;
		int bindRC = deskpeer_bind_cvpixelbuffer_textures(p.device, pb, &tex0, &tex1, &biplanar, &srcW, &srcH, &isFull, &isBT601);
		if (bindRC != 0) {
			return bindRC;
		}
		CFRetain(pb);
		int uW = vpW > 0 ? vpW : ((applyGeom && geomW > 0) ? geomW : p.vpW);
		int uH = vpH > 0 ? vpH : ((applyGeom && geomH > 0) ? geomH : p.vpH);
		DeskPeerUniforms u;
		deskpeer_fill_uniforms(&u, uW, uH, srcW, srcH, srcX, srcY, srcCropW, srcCropH, dstX, dstY, dstW, dstH, sharpen, isFull, isBT601);
		return deskpeer_encode_and_present_ex(p, tex0, tex1, biplanar, &u, applyGeom, geomX, geomY, geomW, geomH, syncTx, showInTx, ^{
			CFRelease(pb);
		});
	}
}

int deskpeer_display_present_cvpixelbuffer(
	void *handle, uintptr_t pbHandle,
	int srcX, int srcY, int srcCropW, int srcCropH,
	int dstX, int dstY, int dstW, int dstH, float sharpen
) {
	@autoreleasepool {
		return deskpeer_display_present_cvpixelbuffer_sync(
			handle, pbHandle, 0, 0, srcX, srcY, srcCropW, srcCropH, dstX, dstY, dstW, dstH, sharpen,
			0, 0, 0, 0, 0, 0, 0
		);
	}
}

int deskpeer_display_present_bgra_sync(
	void *handle, const uint8_t *pixels, int stride, int srcW, int srcH,
	int vpW, int vpH,
	int srcX, int srcY, int srcCropW, int srcCropH,
	int dstX, int dstY, int dstW, int dstH, float sharpen,
	int applyGeom, int geomX, int geomY, int geomW, int geomH,
	int syncTx,
	int showInTx
) {
	if (!handle || !pixels || srcW <= 0 || srcH <= 0 || stride < srcW * 4) return -1;
	@autoreleasepool {
		DeskPeerMetalPresenter *p = (__bridge DeskPeerMetalPresenter *)handle;
		id<MTLTexture> uploadTex = nil;
		int slot = [p acquireUploadSlot:srcW height:srcH outTexture:&uploadTex];
		if (slot < 0 || !uploadTex) return -2;

		[uploadTex replaceRegion:MTLRegionMake2D(0, 0, (NSUInteger)srcW, (NSUInteger)srcH) mipmapLevel:0 withBytes:pixels bytesPerRow:(NSUInteger)stride];

		int uW = vpW > 0 ? vpW : ((applyGeom && geomW > 0) ? geomW : p.vpW);
		int uH = vpH > 0 ? vpH : ((applyGeom && geomH > 0) ? geomH : p.vpH);
		DeskPeerUniforms u;
		deskpeer_fill_uniforms(&u, uW, uH, srcW, srcH, srcX, srcY, srcCropW, srcCropH, dstX, dstY, dstW, dstH, sharpen, 1, 0);
		return deskpeer_encode_and_present_ex(p, uploadTex, nil, NO, &u, applyGeom, geomX, geomY, geomW, geomH, syncTx, showInTx, ^{
			[p releaseUploadSlot:slot];
		});
	}
}

int deskpeer_display_present_bgra(
	void *handle, const uint8_t *pixels, int stride, int srcW, int srcH,
	int srcX, int srcY, int srcCropW, int srcCropH,
	int dstX, int dstY, int dstW, int dstH, float sharpen
) {
	@autoreleasepool {
		return deskpeer_display_present_bgra_sync(
			handle, pixels, stride, srcW, srcH, 0, 0, srcX, srcY, srcCropW, srcCropH, dstX, dstY, dstW, dstH, sharpen,
			0, 0, 0, 0, 0, 0, 0
		);
	}
}

void deskpeer_display_destroy(void *handle) {
	if (!handle) return;
	@autoreleasepool {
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

typedef struct {
	void *handle;
	CVPixelBufferRef pb;
	int cvIters;
	int bgraIters;
	int cvPresented;
	int bgraPresented;
	int64_t deltaBlocks;
	int64_t deltaBytes;
	int64_t escapedBytes;
} DeskPeerPresentMemProbeCtx;

static void *deskpeer_present_mem_probe_worker(void *arg) {
	DeskPeerPresentMemProbeCtx *ctx = (DeskPeerPresentMemProbeCtx *)arg;
	DeskPeerMetalPresenter *p = (__bridge DeskPeerMetalPresenter *)ctx->handle;
	id<MTLDevice> dev = p.device;
	uint8_t bgra[64 * 64 * 4];
	memset(bgra, 0x80, sizeof(bgra));

	// Use pure CoreFoundation attributes so the measurement loop below creates
	// zero test-side autoreleased ObjC objects.
	CFMutableDictionaryRef cfAttrs = CFDictionaryCreateMutable(kCFAllocatorDefault, 2, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionaryRef emptyIO = CFDictionaryCreate(kCFAllocatorDefault, NULL, NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(cfAttrs, kCVPixelBufferIOSurfacePropertiesKey, emptyIO);
	CFDictionarySetValue(cfAttrs, kCVPixelBufferMetalCompatibilityKey, kCFBooleanTrue);
	CFRelease(emptyIO);

	// Exercise real end-to-end Metal present paths (420v + 444v CVPixelBuffer and BGRA).
	// Drain the command queue between batches (and after each BGRA submit) so
	// headless virtualized CI GPUs cannot saturate the 3-slot upload ring before
	// the 250ms acquireUploadSlot timeout.
	void (^drainGPU)(void) = ^{
		@autoreleasepool {
			id<MTLCommandBuffer> barrier = [p.cmdQueue commandBuffer];
			[barrier commit];
			[barrier waitUntilCompleted];
		}
	};
	for (int i = 0; i < 4; i++) {
		if (deskpeer_display_present_cvpixelbuffer(ctx->handle, (uintptr_t)ctx->pb, 0, 0, 64, 64, 0, 0, 64, 64, 0.0f) == 0) {
			ctx->cvPresented++;
		}
	}
	drainGPU();
	CVPixelBufferRef pb444 = NULL;
	if (CVPixelBufferCreate(kCFAllocatorDefault, 64, 64, kCVPixelFormatType_444YpCbCr8BiPlanarVideoRange, cfAttrs, &pb444) == kCVReturnSuccess && pb444) {
		for (int i = 0; i < 4; i++) {
			if (deskpeer_display_present_cvpixelbuffer(ctx->handle, (uintptr_t)pb444, 0, 0, 64, 64, 0, 0, 64, 64, 0.0f) == 0) {
				ctx->cvPresented++;
			}
		}
		drainGPU();
		CFRelease(pb444);
	}
	for (int i = 0; i < 4; i++) {
		if (deskpeer_display_present_bgra(ctx->handle, bgra, 64 * 4, 64, 64, 0, 0, 64, 64, 0, 0, 64, 64, 0.0f) == 0) {
			ctx->bgraPresented++;
		}
		drainGPU();
	}
	usleep(20000);

	// Warm up fresh 4:4:4 IOSurface binding and BGRA slot paths on this worker
	// pthread so one-time CoreVideo/IOSurface/Metal slab growth settles before
	// measuring the steady-state leak window.
	for (int i = 0; i < 64; i++) {
		CVPixelBufferRef fresh = NULL;
		if (CVPixelBufferCreate(kCFAllocatorDefault, 64, 64, kCVPixelFormatType_444YpCbCr8BiPlanarVideoRange, cfAttrs, &fresh) == kCVReturnSuccess && fresh) {
			id<MTLTexture> t0 = nil, t1 = nil;
			BOOL bi = NO;
			(void)deskpeer_bind_cvpixelbuffer_textures(dev, fresh, &t0, &t1, &bi, NULL, NULL, NULL, NULL);
			CFRelease(fresh);
		}
	}
	for (int i = 0; i < 8; i++) {
		id<MTLTexture> uploadTex = nil;
		int slot = [p acquireUploadSlot:64 height:64 outTexture:&uploadTex];
		if (slot >= 0) {
			[p releaseUploadSlot:slot];
		}
	}

	malloc_statistics_t before = {0};
	malloc_statistics_t beforeDrain = {0};
	malloc_statistics_t afterDrain = {0};
	malloc_zone_statistics(NULL, &before);

	// Push one sentinel outer pool solely to catch & quantify any autoreleased
	// objects that escape our internal @autoreleasepool scopes:
	// - beforeDrain - before measures total retained bytes on a non-RunLoop Go
	//   worker thread (catching both missing @autoreleasepool AND persistent
	//   cache leaks such as CVMetalTextureCache).
	// - beforeDrain - afterDrain isolates bytes that escaped into the outer pool.
	@autoreleasepool {
		for (int i = 0; i < ctx->cvIters; i++) {
			CVPixelBufferRef fresh = NULL;
			if (CVPixelBufferCreate(kCFAllocatorDefault, 64, 64, kCVPixelFormatType_444YpCbCr8BiPlanarVideoRange, cfAttrs, &fresh) == kCVReturnSuccess && fresh) {
				id<MTLTexture> t0 = nil, t1 = nil;
				BOOL bi = NO;
				if (deskpeer_bind_cvpixelbuffer_textures(dev, fresh, &t0, &t1, &bi, NULL, NULL, NULL, NULL) == 0 && t0 && t1 && bi) {
					ctx->cvPresented++;
				}
				CFRelease(fresh);
			}
		}
		for (int i = 0; i < ctx->bgraIters; i++) {
			id<MTLTexture> uploadTex = nil;
			int slot = [p acquireUploadSlot:64 height:64 outTexture:&uploadTex];
			if (slot >= 0 && uploadTex) {
				ctx->bgraPresented++;
				[p releaseUploadSlot:slot];
			}
		}
		malloc_zone_statistics(NULL, &beforeDrain);
	}
	malloc_zone_statistics(NULL, &afterDrain);
	CFRelease(cfAttrs);

	ctx->deltaBlocks = (int64_t)beforeDrain.blocks_in_use - (int64_t)before.blocks_in_use;
	ctx->deltaBytes = (int64_t)beforeDrain.size_in_use - (int64_t)before.size_in_use;
	ctx->escapedBytes = (int64_t)beforeDrain.size_in_use - (int64_t)afterDrain.size_in_use;
	return NULL;
}

int deskpeer_display_probe_present_memory_for_test(
	int cvIters,
	int bgraIters,
	int *maxDrawablesOut,
	int *cvPresentedOut,
	int *bgraPresentedOut,
	int64_t *deltaBlocksOut,
	int64_t *deltaBytesOut,
	int64_t *escapedBytesOut
) {
	if (![NSThread isMainThread]) {
		return -100;
	}
	@autoreleasepool {
		NSView *content = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 64, 64)];
		[content setWantsLayer:YES];
		int errCode = 0;
		void *handle = deskpeer_display_create((uintptr_t)(__bridge void *)content, 64, 64, 1, &errCode);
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
		if (maxDrawablesOut) {
			if (found && [found respondsToSelector:@selector(maximumDrawableCount)]) {
				*maxDrawablesOut = (int)found.maximumDrawableCount;
			} else {
				*maxDrawablesOut = 0;
			}
		}

		NSDictionary *attrs = @{
			(id)kCVPixelBufferIOSurfacePropertiesKey: @{},
			(id)kCVPixelBufferMetalCompatibilityKey: @YES,
		};
		CVPixelBufferRef pb = NULL;
		CVReturn cvr = CVPixelBufferCreate(
			kCFAllocatorDefault,
			64,
			64,
			kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange,
			(__bridge CFDictionaryRef)attrs,
			&pb
		);
		if (cvr != kCVReturnSuccess || !pb) {
			deskpeer_display_destroy(handle);
			return -103;
		}

		DeskPeerPresentMemProbeCtx ctx;
		memset(&ctx, 0, sizeof(ctx));
		ctx.handle = handle;
		ctx.pb = pb;
		ctx.cvIters = cvIters;
		ctx.bgraIters = bgraIters;

		pthread_t tid;
		if (pthread_create(&tid, NULL, deskpeer_present_mem_probe_worker, &ctx) != 0) {
			CFRelease(pb);
			deskpeer_display_destroy(handle);
			return -104;
		}
		pthread_join(tid, NULL);

		if (cvPresentedOut) *cvPresentedOut = ctx.cvPresented;
		if (bgraPresentedOut) *bgraPresentedOut = ctx.bgraPresented;
		if (deltaBlocksOut) *deltaBlocksOut = ctx.deltaBlocks;
		if (deltaBytesOut) *deltaBytesOut = ctx.deltaBytes;
		if (escapedBytesOut) *escapedBytesOut = ctx.escapedBytes;

		CFRelease(pb);
		deskpeer_display_destroy(handle);
		return 0;
	}
}

int deskpeer_display_probe_atomic_prime_and_resize_for_test(
	int *primeRCOut,
	int *hiddenAfterPrimeShowOut,
	int *resizeRCOut,
	int *finalDrawableWOut,
	int *finalDrawableHOut,
	int *syncFlagAfterOut
) {
	if (![NSThread isMainThread]) {
		return -100;
	}
	@autoreleasepool {
		NSView *content = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 320, 180)];
		[content setWantsLayer:YES];
		int errCode = 0;
		void *handle = deskpeer_display_create((uintptr_t)(__bridge void *)content, 320, 180, 1, &errCode);
		if (!handle) {
			return errCode != 0 ? errCode : -101;
		}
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

		uint8_t bgra[64 * 64 * 4];
		memset(bgra, 0x90, sizeof(bgra));

		// 1. PrimeAndShow while hidden: presents drawable AND flips hidden=NO
		// inside the exact same CATransaction (no separate SetVisible call).
		int primeRC = deskpeer_display_present_bgra_sync(
			handle, bgra, 64 * 4, 64, 64,
			320, 180,
			0, 0, 64, 64, 0, 0, 320, 180, 0.0f,
			0, 0, 0, 0, 0, 1, 1
		);
		int hiddenAfterPrime = found.hidden ? 1 : 0;

		// 2. Atomic deferred-geometry resize + present in one CATransaction.
		int resizeRC = deskpeer_display_present_bgra_sync(
			handle, bgra, 64 * 4, 64, 64,
			200, 180,
			0, 0, 64, 64, 0, 0, 200, 180, 0.0f,
			1, 0, 0, 200, 180, 1, 0
		);

		if (primeRCOut) *primeRCOut = primeRC;
		if (hiddenAfterPrimeShowOut) *hiddenAfterPrimeShowOut = hiddenAfterPrime;
		if (resizeRCOut) *resizeRCOut = resizeRC;
		if (finalDrawableWOut) *finalDrawableWOut = (int)llround(found.drawableSize.width);
		if (finalDrawableHOut) *finalDrawableHOut = (int)llround(found.drawableSize.height);
		if (syncFlagAfterOut) *syncFlagAfterOut = found.presentsWithTransaction ? 1 : 0;

		deskpeer_display_destroy(handle);
		return 0;
	}
}

uintptr_t deskpeer_display_new_test_nsview_for_test(int w, int h) {
	if (![NSThread isMainThread] || w <= 0 || h <= 0) {
		return 0;
	}
	@autoreleasepool {
		NSView *view = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, (CGFloat)w, (CGFloat)h)];
		[view setWantsLayer:YES];
		return (uintptr_t)(__bridge_retained void *)view;
	}
}

void deskpeer_display_release_test_nsview_for_test(uintptr_t viewHandle) {
	if (viewHandle == 0) return;
	@autoreleasepool {
		NSView *view = (__bridge_transfer NSView *)(void *)viewHandle;
		(void)view;
	}
}
