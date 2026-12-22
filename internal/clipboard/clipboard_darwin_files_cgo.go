//go:build darwin && cgo

package clipboard

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework Foundation
#import <AppKit/AppKit.h>
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

static int deskpeerPasteboardHasPNGFrom(NSPasteboard *pb) {
	if (!pb) return 0;
	NSString *avail = [pb availableTypeFromArray:@[
		NSPasteboardTypePNG, @"public.png",
		NSPasteboardTypeTIFF, @"public.tiff"
	]];
	return avail != nil ? 1 : 0;
}

static int deskpeerPasteboardHasPNG(void) {
	@autoreleasepool {
		return deskpeerPasteboardHasPNGFrom([NSPasteboard generalPasteboard]);
	}
}

static int deskpeerPasteboardReadPNGFrom(NSPasteboard *pb, unsigned char **outBuf, size_t *outLen, size_t maxBytes) {
	if (!outBuf || !outLen) return -1;
	*outBuf = NULL;
	*outLen = 0;
	if (!pb) return -2;
	NSData *pngData = [pb dataForType:NSPasteboardTypePNG];
	if (!pngData || pngData.length == 0) {
		pngData = [pb dataForType:@"public.png"];
	}
	if (!pngData || pngData.length == 0) {
		NSData *tiffData = [pb dataForType:NSPasteboardTypeTIFF];
		if (!tiffData || tiffData.length == 0) {
			tiffData = [pb dataForType:@"public.tiff"];
		}
		if (tiffData && tiffData.length > 0) {
			NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithData:tiffData];
			if (rep) {
				pngData = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
			}
		}
	}
	if (!pngData || pngData.length == 0) {
		return 0;
	}
	if (pngData.length > maxBytes) {
		return -4;
	}
	unsigned char *copy = (unsigned char *)malloc(pngData.length);
	if (!copy) return -3;
	memcpy(copy, pngData.bytes, pngData.length);
	*outBuf = copy;
	*outLen = pngData.length;
	return 1;
}

static int deskpeerPasteboardReadPNG(unsigned char **outBuf, size_t *outLen, size_t maxBytes) {
	@autoreleasepool {
		return deskpeerPasteboardReadPNGFrom([NSPasteboard generalPasteboard], outBuf, outLen, maxBytes);
	}
}

static int deskpeerPasteboardWritePNGTo(NSPasteboard *pb, const unsigned char *buf, size_t len) {
	if (!buf || len == 0) return -1;
	if (!pb) return -2;
	NSData *data = [NSData dataWithBytes:buf length:len];
	if (!data) return -3;
	NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
	if (!item) return -3;
	if (![item setData:data forType:NSPasteboardTypePNG]) {
		return -4;
	}
	[pb clearContents];
	BOOL ok = [pb writeObjects:@[item]];
	return ok ? 0 : -4;
}

static int deskpeerPasteboardWritePNG(const unsigned char *buf, size_t len) {
	@autoreleasepool {
		return deskpeerPasteboardWritePNGTo([NSPasteboard generalPasteboard], buf, len);
	}
}

static int deskpeerPasteboardUniquePNGRoundTrip(const unsigned char *buf, size_t len, int viaTIFF, unsigned char **outBuf, size_t *outLen, size_t maxBytes) {
	if (!buf || len == 0 || !outBuf || !outLen) return -1;
	*outBuf = NULL;
	*outLen = 0;
	@autoreleasepool {
		NSPasteboard *pb = [NSPasteboard pasteboardWithUniqueName];
		if (!pb) return -2;
		int rc = 0;
		if (viaTIFF) {
			NSData *pngData = [NSData dataWithBytes:buf length:len];
			NSBitmapImageRep *rep = pngData ? [[NSBitmapImageRep alloc] initWithData:pngData] : nil;
			NSData *tiffData = rep ? [rep TIFFRepresentation] : nil;
			if (!tiffData || tiffData.length == 0) {
				[pb releaseGlobally];
				return -5;
			}
			NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
			if (!item || ![item setData:tiffData forType:NSPasteboardTypeTIFF]) {
				[pb releaseGlobally];
				return -6;
			}
			[pb clearContents];
			if (![pb writeObjects:@[item]]) {
				[pb releaseGlobally];
				return -7;
			}
		} else {
			rc = deskpeerPasteboardWritePNGTo(pb, buf, len);
			if (rc != 0) {
				[pb releaseGlobally];
				return rc;
			}
		}
		if (!deskpeerPasteboardHasPNGFrom(pb)) {
			[pb releaseGlobally];
			return -8;
		}
		rc = deskpeerPasteboardReadPNGFrom(pb, outBuf, outLen, maxBytes);
		[pb releaseGlobally];
		return rc;
	}
}

static int deskpeerPasteboardReadFiles(char **outBuf, size_t *outLen) {
	if (!outBuf || !outLen) return -1;
	*outBuf = NULL;
	*outLen = 0;
	@autoreleasepool {
		NSPasteboard *pb = [NSPasteboard generalPasteboard];
		if (!pb) return -2;
		NSDictionary *opts = @{NSPasteboardURLReadingFileURLsOnlyKey: @YES};
		NSArray *urls = [pb readObjectsForClasses:@[[NSURL class]] options:opts];
		if (!urls || urls.count == 0) {
			return 0;
		}
		NSMutableData *buf = [NSMutableData data];
		for (id obj in urls) {
			if (![obj isKindOfClass:[NSURL class]]) continue;
			NSURL *u = (NSURL *)obj;
			if (![u isFileURL]) continue;
			NSString *path = [u path];
			if (!path || path.length == 0) continue;
			const char *utf8 = [path UTF8String];
			if (!utf8 || utf8[0] == '\0') continue;
			[buf appendBytes:utf8 length:strlen(utf8) + 1];
		}
		if (buf.length == 0) {
			return 0;
		}
		char *copy = (char *)malloc(buf.length);
		if (!copy) return -3;
		memcpy(copy, buf.bytes, buf.length);
		*outBuf = copy;
		*outLen = buf.length;
		return 1;
	}
}

static int deskpeerPasteboardWriteFiles(const char *nulSepPaths, size_t totalLen) {
	if (!nulSepPaths || totalLen == 0) return -1;
	@autoreleasepool {
		NSMutableArray<NSURL *> *urls = [NSMutableArray array];
		size_t pos = 0;
		while (pos < totalLen) {
			size_t end = pos;
			while (end < totalLen && nulSepPaths[end] != '\0') {
				end++;
			}
			if (end > pos) {
				NSString *path = [[NSString alloc] initWithBytes:nulSepPaths + pos length:(end - pos) encoding:NSUTF8StringEncoding];
				if (path && path.length > 0) {
					NSURL *u = [NSURL fileURLWithPath:path];
					if (u) {
						[urls addObject:u];
					}
				}
			}
			pos = end + 1;
		}
		if (urls.count == 0) return -2;
		NSPasteboard *pb = [NSPasteboard generalPasteboard];
		if (!pb) return -3;
		[pb clearContents];
		BOOL ok = [pb writeObjects:urls];
		return ok ? 0 : -4;
	}
}
*/
import "C"

import (
	"bytes"
	"errors"
	"fmt"
	"unsafe"
)

func darwinHasPNG() bool {
	return C.deskpeerPasteboardHasPNG() != 0
}

func readDarwinPNG() ([]byte, error) {
	var buf *C.uchar
	var n C.size_t
	rc := C.deskpeerPasteboardReadPNG(&buf, &n, C.size_t(MaxBytes))
	if buf != nil {
		defer C.free(unsafe.Pointer(buf))
	}
	switch {
	case rc == -4:
		return nil, errors.New("clipboard content exceeds 8 MiB")
	case rc < 0:
		return nil, fmt.Errorf("read macOS pasteboard image failed (%d)", int(rc))
	case rc == 0 || buf == nil || n == 0:
		return nil, errors.New("clipboard image is empty")
	}
	return C.GoBytes(unsafe.Pointer(buf), C.int(n)), nil
}

func writeDarwinPNG(data []byte) error {
	if len(data) == 0 {
		return errors.New("clipboard image is empty")
	}
	if len(data) > MaxBytes {
		return errors.New("clipboard content exceeds 8 MiB")
	}
	rc := C.deskpeerPasteboardWritePNG((*C.uchar)(unsafe.Pointer(&data[0])), C.size_t(len(data)))
	if rc != 0 {
		return fmt.Errorf("write macOS pasteboard image failed (%d)", int(rc))
	}
	return nil
}

func darwinUniquePasteboardPNGRoundTrip(data []byte, viaTIFF bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("clipboard image is empty")
	}
	var buf *C.uchar
	var n C.size_t
	flag := C.int(0)
	if viaTIFF {
		flag = 1
	}
	rc := C.deskpeerPasteboardUniquePNGRoundTrip((*C.uchar)(unsafe.Pointer(&data[0])), C.size_t(len(data)), flag, &buf, &n, C.size_t(MaxBytes))
	if buf != nil {
		defer C.free(unsafe.Pointer(buf))
	}
	if rc != 1 || buf == nil || n == 0 {
		return nil, fmt.Errorf("unique pasteboard PNG round-trip failed (%d)", int(rc))
	}
	return C.GoBytes(unsafe.Pointer(buf), C.int(n)), nil
}

func readDarwinFilePaths() ([]string, error) {
	var buf *C.char
	var n C.size_t
	rc := C.deskpeerPasteboardReadFiles(&buf, &n)
	if buf != nil {
		defer C.free(unsafe.Pointer(buf))
	}
	if rc < 0 {
		return nil, fmt.Errorf("read macOS pasteboard files failed (%d)", int(rc))
	}
	if rc == 0 || buf == nil || n == 0 {
		return nil, nil
	}
	raw := C.GoBytes(unsafe.Pointer(buf), C.int(n))
	parts := bytes.Split(raw, []byte{0})
	paths := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) == 0 {
			continue
		}
		paths = append(paths, string(p))
	}
	return paths, nil
}

func writeDarwinFilePaths(paths []string) error {
	if len(paths) == 0 {
		return errors.New("clipboard file list is empty")
	}
	var buf bytes.Buffer
	for _, p := range paths {
		buf.WriteString(p)
		buf.WriteByte(0)
	}
	raw := buf.Bytes()
	rc := C.deskpeerPasteboardWriteFiles((*C.char)(unsafe.Pointer(&raw[0])), C.size_t(len(raw)))
	if rc != 0 {
		return fmt.Errorf("write macOS pasteboard files failed (%d)", int(rc))
	}
	return nil
}
