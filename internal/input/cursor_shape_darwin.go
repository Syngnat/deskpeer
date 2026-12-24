//go:build darwin && cgo

package input

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -Wno-deprecated-declarations
#cgo LDFLAGS: -framework AppKit -framework ApplicationServices -framework Foundation
#import <AppKit/AppKit.h>
#import <ApplicationServices/ApplicationServices.h>
#import <Foundation/Foundation.h>
#include <dlfcn.h>
#include <math.h>
#include <stdint.h>
#include <stdlib.h>

typedef int32_t (*deskpeer_cgs_cursor_seed_fn)(void);
typedef int (*deskpeer_cgs_main_conn_fn)(void);
typedef int (*deskpeer_cgs_copy_cursor_images_fn)(
	int cid,
	const char *name,
	CGSize *size,
	CGPoint *hotSpot,
	int *frameCount,
	float *frameDuration,
	CFArrayRef *images
);

static int deskpeer_cursor_seed(int32_t *outSeed) {
	static deskpeer_cgs_cursor_seed_fn fn = NULL;
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		fn = (deskpeer_cgs_cursor_seed_fn)dlsym(RTLD_DEFAULT, "CGSCurrentCursorSeed");
	});
	if (!fn) {
		return 0;
	}
	if (outSeed) {
		*outSeed = fn();
	}
	return 1;
}

static uint64_t deskpeer_hash_cgimage_hotspot(CGImageRef cg, CGPoint hs) {
	if (!cg) {
		return 0;
	}
	size_t w = CGImageGetWidth(cg);
	size_t h = CGImageGetHeight(cg);
	if (w == 0 || h == 0 || w > 256 || h > 256) {
		return 0;
	}
	uint8_t *buf = (uint8_t *)calloc(w * h, 4);
	if (!buf) {
		return 0;
	}
	CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
	if (!cs) {
		free(buf);
		return 0;
	}
	CGContextRef ctx = CGBitmapContextCreate(
		buf, w, h, 8, w * 4, cs,
		kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big
	);
	CGColorSpaceRelease(cs);
	if (!ctx) {
		free(buf);
		return 0;
	}
	CGContextDrawImage(ctx, CGRectMake(0, 0, (CGFloat)w, (CGFloat)h), cg);
	CGContextRelease(ctx);

	uint64_t hv = 14695981039346656037ULL;
	size_t len = w * h * 4;
	for (size_t i = 0; i < len; i++) {
		hv ^= (uint64_t)buf[i];
		hv *= 1099511628211ULL;
	}
	free(buf);

	int32_t meta[4] = {
		(int32_t)w,
		(int32_t)h,
		(int32_t)llround(hs.x),
		(int32_t)llround(hs.y),
	};
	for (int i = 0; i < 4; i++) {
		hv ^= (uint64_t)(uint32_t)meta[i];
		hv *= 1099511628211ULL;
	}
	return hv;
}

static uint64_t deskpeer_hash_cursor(NSCursor *cursor) {
	if (!cursor) {
		return 0;
	}
	NSImage *img = [cursor image];
	if (!img) {
		return 0;
	}
	NSRect rect = NSMakeRect(0, 0, img.size.width, img.size.height);
	CGImageRef cg = [img CGImageForProposedRect:&rect context:nil hints:nil];
	NSPoint hs = [cursor hotSpot];
	return deskpeer_hash_cgimage_hotspot(cg, CGPointMake(hs.x, hs.y));
}

enum {
	DP_CUR_UNKNOWN      = 0,
	DP_CUR_DEFAULT      = 1,
	DP_CUR_TEXT         = 2,
	DP_CUR_POINTER      = 3,
	DP_CUR_CROSSHAIR    = 4,
	DP_CUR_RESIZE_EW    = 5,
	DP_CUR_RESIZE_NS    = 6,
	DP_CUR_NOT_ALLOWED  = 7,
	DP_CUR_MOVE         = 8
};

typedef struct {
	uint64_t hash;
	int shape;
} DeskPeerDarwinCursorEntry;

enum {
	DP_CUR_TABLE_CAP = 64
};

static void deskpeer_append_cursor_entry(DeskPeerDarwinCursorEntry *table, size_t *count, uint64_t hash, int shape) {
	if (hash == 0 || *count >= DP_CUR_TABLE_CAP) {
		return;
	}
	for (size_t i = 0; i < *count; i++) {
		if (table[i].hash == hash) {
			return;
		}
	}
	table[*count].hash = hash;
	table[*count].shape = shape;
	(*count)++;
}

// When headless DeskPeer --agent skips shared NSApplication init (L-209),
// AppKit's [NSCursor arrowCursor] and [NSCursor IBeamCursor] return nil while
// [NSCursor currentSystemCursor] still returns live CGImage-backed cursors.
// Loading all scale variants from WindowServer's registered CGS cursor table
// yields bit-exact pixel hashes without checking into LaunchServices.
static void deskpeer_add_cgs_registered_cursor(
	DeskPeerDarwinCursorEntry *table,
	size_t *count,
	const char *name,
	int shape
) {
	static deskpeer_cgs_main_conn_fn mainConn = NULL;
	static deskpeer_cgs_copy_cursor_images_fn copyImgs = NULL;
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		mainConn = (deskpeer_cgs_main_conn_fn)dlsym(RTLD_DEFAULT, "CGSMainConnectionID");
		copyImgs = (deskpeer_cgs_copy_cursor_images_fn)dlsym(RTLD_DEFAULT, "CGSCopyRegisteredCursorImages");
	});
	if (!mainConn || !copyImgs || !name) {
		return;
	}
	CGSize sz = CGSizeZero;
	CGPoint hs = CGPointZero;
	int frameCount = 0;
	float frameDuration = 0;
	CFArrayRef images = NULL;
	if (copyImgs(mainConn(), name, &sz, &hs, &frameCount, &frameDuration, &images) != 0 || !images) {
		return;
	}
	CFIndex n = CFArrayGetCount(images);
	for (CFIndex i = 0; i < n; i++) {
		CGImageRef cg = (CGImageRef)CFArrayGetValueAtIndex(images, i);
		deskpeer_append_cursor_entry(table, count, deskpeer_hash_cgimage_hotspot(cg, hs), shape);
	}
	CFRelease(images);
}

static const DeskPeerDarwinCursorEntry *deskpeer_darwin_std_cursors(size_t *outCount) {
	static DeskPeerDarwinCursorEntry table[DP_CUR_TABLE_CAP];
	static size_t count = 0;
	static dispatch_once_t onceToken;
	dispatch_once(&onceToken, ^{
		@autoreleasepool {
			NSCursor *arrow = [NSCursor arrowCursor];
			NSCursor *ibeam = [NSCursor IBeamCursor];
			struct {
				NSCursor *cursor;
				int shape;
			} candidates[] = {
				{arrow, DP_CUR_DEFAULT},
				{ibeam, DP_CUR_TEXT},
				{[NSCursor IBeamCursorForVerticalLayout], DP_CUR_TEXT},
				{[NSCursor pointingHandCursor], DP_CUR_POINTER},
				{[NSCursor crosshairCursor], DP_CUR_CROSSHAIR},
				{[NSCursor resizeLeftRightCursor], DP_CUR_RESIZE_EW},
				{[NSCursor resizeLeftCursor], DP_CUR_RESIZE_EW},
				{[NSCursor resizeRightCursor], DP_CUR_RESIZE_EW},
				{[NSCursor resizeUpDownCursor], DP_CUR_RESIZE_NS},
				{[NSCursor resizeUpCursor], DP_CUR_RESIZE_NS},
				{[NSCursor resizeDownCursor], DP_CUR_RESIZE_NS},
				{[NSCursor operationNotAllowedCursor], DP_CUR_NOT_ALLOWED},
				{[NSCursor openHandCursor], DP_CUR_MOVE},
				{[NSCursor closedHandCursor], DP_CUR_MOVE},
			};
			size_t n = sizeof(candidates) / sizeof(candidates[0]);
			for (size_t i = 0; i < n; i++) {
				deskpeer_append_cursor_entry(table, &count, deskpeer_hash_cursor(candidates[i].cursor), candidates[i].shape);
			}
			if (!arrow) {
				deskpeer_add_cgs_registered_cursor(table, &count, "com.apple.coregraphics.Arrow", DP_CUR_DEFAULT);
			}
			if (!ibeam) {
				deskpeer_add_cgs_registered_cursor(table, &count, "com.apple.coregraphics.IBeam", DP_CUR_TEXT);
			}
		}
	});
	if (outCount) {
		*outCount = count;
	}
	return table;
}

static int deskpeer_darwin_table_has_shape(int shape) {
	size_t count = 0;
	const DeskPeerDarwinCursorEntry *table = deskpeer_darwin_std_cursors(&count);
	for (size_t i = 0; i < count; i++) {
		if (table[i].shape == shape) {
			return 1;
		}
	}
	return 0;
}

static int deskpeer_darwin_cursor_supported(void) {
	@autoreleasepool {
		NSCursor *cur = [NSCursor currentSystemCursor];
		return (cur != nil && [cur image] != nil) ? 1 : 0;
	}
}

static int deskpeer_darwin_current_cursor_shape(int *outShape) {
	static int hasCachedSeed = 0;
	static int32_t cachedSeed = 0;
	static int cachedShape = DP_CUR_DEFAULT;

	int32_t seed = 0;
	int hasSeed = deskpeer_cursor_seed(&seed);
	if (hasSeed && hasCachedSeed && seed == cachedSeed) {
		if (outShape) *outShape = cachedShape;
		return 1;
	}

	@autoreleasepool {
		NSCursor *cur = [NSCursor currentSystemCursor];
		if (!cur) {
			return 0;
		}
		uint64_t h = deskpeer_hash_cursor(cur);
		int matched = DP_CUR_DEFAULT;
		if (h != 0) {
			size_t count = 0;
			const DeskPeerDarwinCursorEntry *table = deskpeer_darwin_std_cursors(&count);
			for (size_t i = 0; i < count; i++) {
				if (table[i].hash == h) {
					matched = table[i].shape;
					break;
				}
			}
		}
		if (hasSeed) {
			cachedSeed = seed;
			hasCachedSeed = 1;
		}
		cachedShape = matched;
		if (outShape) *outShape = matched;
		return 1;
	}
}
*/
import "C"

import "sync"

const (
	cursorShapeCodeDefault = int(C.DP_CUR_DEFAULT)
	cursorShapeCodeText    = int(C.DP_CUR_TEXT)
)

var (
	darwinCursorSuppOnce sync.Once
	darwinCursorSupp     bool
	darwinCursorMu       sync.Mutex
)

func darwinCursorTableHasShape(code int) bool {
	return C.deskpeer_darwin_table_has_shape(C.int(code)) != 0
}

// CurrentCursorShapeSupported probes once at runtime whether macOS exposes the
// system cursor for low-latency local hardware cursor rendering.
func CurrentCursorShapeSupported() bool {
	darwinCursorSuppOnce.Do(func() {
		darwinCursorSupp = C.deskpeer_darwin_cursor_supported() != 0
	})
	return darwinCursorSupp
}

// CurrentCursorShape returns the current macOS system cursor token using an
// O(1) cursor-seed fast path when the cursor has not changed.
func CurrentCursorShape() (string, bool) {
	if !CurrentCursorShapeSupported() {
		return "", false
	}
	darwinCursorMu.Lock()
	var code C.int
	ok := C.deskpeer_darwin_current_cursor_shape(&code) != 0
	darwinCursorMu.Unlock()
	if !ok {
		return "", false
	}
	switch int(code) {
	case C.DP_CUR_TEXT:
		return CursorText, true
	case C.DP_CUR_POINTER:
		return CursorPointer, true
	case C.DP_CUR_CROSSHAIR:
		return CursorCrosshair, true
	case C.DP_CUR_RESIZE_EW:
		return CursorResizeEW, true
	case C.DP_CUR_RESIZE_NS:
		return CursorResizeNS, true
	case C.DP_CUR_NOT_ALLOWED:
		return CursorNotAllowed, true
	case C.DP_CUR_MOVE:
		return CursorMove, true
	default:
		return CursorDefault, true
	}
}
