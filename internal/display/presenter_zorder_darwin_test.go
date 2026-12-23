//go:build darwin && cgo

package display

import (
	"os"
	"runtime"
	"testing"
)

var (
	darwinLayerProbeRan              bool
	darwinLayerProbeRC               int
	darwinLayerProbeZ                float64
	darwinLayerProbeSurfaceZ         float64
	darwinLayerProbeSurfaceSublayers int
	darwinLayerProbeHiddenAfterShow  bool
	darwinMaskProbeNoHole            bool
	darwinMaskProbeWithHole          bool
	darwinMaskProbeAfterClear        bool
	darwinLayerColorspaceIsSRGB      bool

	darwinMemProbeRan           bool
	darwinMemProbeRC            int
	darwinMemProbeMaxDrawables  int
	darwinMemProbeCVPresented   int
	darwinMemProbeBGRAPresented int
	darwinMemProbeDeltaBlocks   int64
	darwinMemProbeDeltaBytes    int64
	darwinMemProbeEscapedBytes  int64
)

func TestMain(m *testing.M) {
	// TestMain runs on the OS main thread, allowing real AppKit NSView +
	// Metal CAMetalLayer verification without pumping NSRunLoop.
	runtime.LockOSThread()
	darwinLayerProbeRC,
		darwinLayerProbeZ,
		darwinLayerProbeSurfaceZ,
		darwinLayerProbeSurfaceSublayers,
		darwinLayerProbeHiddenAfterShow,
		darwinMaskProbeNoHole,
		darwinMaskProbeWithHole,
		darwinMaskProbeAfterClear,
		darwinLayerColorspaceIsSRGB = probeDarwinPresenterLayerZOrderForTest()
	darwinLayerProbeRan = true
	darwinMemProbeRC,
		darwinMemProbeMaxDrawables,
		darwinMemProbeCVPresented,
		darwinMemProbeBGRAPresented,
		darwinMemProbeDeltaBlocks,
		darwinMemProbeDeltaBytes,
		darwinMemProbeEscapedBytes = probeDarwinPresenterMemoryForTest(2000, 100)
	darwinMemProbeRan = true
	os.Exit(m.Run())
}

func TestDarwinPresenterMetalLayerUsesDoubleBuffering(t *testing.T) {
	if !darwinMemProbeRan {
		t.Fatal("TestMain did not run darwin memory probe")
	}
	if darwinMemProbeRC == -2 {
		t.Skip("no Metal GPU device available in headless environment")
	}
	if darwinMemProbeRC != 0 {
		t.Fatalf("deskpeer_display_probe_present_memory_for_test rc = %d, want 0", darwinMemProbeRC)
	}
	if darwinMemProbeMaxDrawables != 2 {
		t.Fatalf("CAMetalLayer.maximumDrawableCount = %d, want 2 (double-buffered to avoid holding an extra 4K IOSurface)",
			darwinMemProbeMaxDrawables)
	}
}

func TestDarwinPresenterBackgroundPresentDoesNotLeakAutoreleaseObjects(t *testing.T) {
	if !darwinMemProbeRan {
		t.Fatal("TestMain did not run darwin memory probe")
	}
	if darwinMemProbeRC == -2 {
		t.Skip("no Metal GPU device available in headless environment")
	}
	if darwinMemProbeRC != 0 {
		t.Fatalf("deskpeer_display_probe_present_memory_for_test rc = %d, want 0", darwinMemProbeRC)
	}
	// 8 end-to-end CV + 2000 fresh 4:4:4 binds; 4 end-to-end BGRA + 100 upload slot acquires.
	if darwinMemProbeCVPresented != 2008 || darwinMemProbeBGRAPresented != 104 {
		t.Fatalf("presented/bound counts = (%d CV, %d BGRA), want (2008, 104)",
			darwinMemProbeCVPresented, darwinMemProbeBGRAPresented)
	}
	// Prior to replacing CVMetalTextureCache with direct IOSurface Metal
	// textures and wrapping entry points in @autoreleasepool, 2000 fresh 4:4:4
	// CVPixelBuffers leaked ~17 MiB inside CVMetalTextureCache (even with
	// @autoreleasepool) and >1 MiB into the worker thread's root autorelease
	// pool when @autoreleasepool was missing. CoreVideo/libmalloc slab rounding
	// on macOS (both arm64 and x86_64) can step by ~32-133 KiB, so 512 KiB total
	// and 32 KiB escaped-autorelease across 2000 frames give >30x margin against
	// both real regressions without flakiness across macOS allocators.
	if darwinMemProbeDeltaBytes > 512*1024 || darwinMemProbeEscapedBytes > 32*1024 {
		t.Fatalf("background present/bind leaked ObjC/malloc memory across 2000 fresh 4:4:4 CV + 100 BGRA ops: total %+d bytes, escaped autorelease %+d bytes (%+d blocks)",
			darwinMemProbeDeltaBytes, darwinMemProbeEscapedBytes, darwinMemProbeDeltaBlocks)
	}
	t.Logf("background present/bind delta across 2000 fresh 4:4:4 CV + 100 BGRA ops: total %+d bytes, escaped autorelease %+d bytes (%+d blocks)",
		darwinMemProbeDeltaBytes, darwinMemProbeEscapedBytes, darwinMemProbeDeltaBlocks)
}

func TestDarwinPresenterMetalLayerZOrderAboveSurfaceSubview(t *testing.T) {
	if !darwinLayerProbeRan {
		t.Fatal("TestMain did not run darwin CAMetalLayer z-order probe")
	}
	if darwinLayerProbeRC == -2 {
		t.Skip("no Metal GPU device available in headless environment")
	}
	if darwinLayerProbeRC != 0 {
		t.Fatalf("deskpeer_display_probe_layer_zorder_for_test rc = %d, want 0", darwinLayerProbeRC)
	}
	if darwinLayerProbeZ <= darwinLayerProbeSurfaceZ || darwinLayerProbeZ < 1000.0 {
		t.Fatalf("CAMetalLayer zPosition = %.1f (surface subview zPosition = %.1f), want >= 1000.0 above surface subview",
			darwinLayerProbeZ, darwinLayerProbeSurfaceZ)
	}
	if darwinLayerProbeSurfaceSublayers != 0 {
		t.Fatalf("surface subview layer acquired %d sublayers, want 0 (must not pollute MyGoSurfaceView.layer.sublayers)",
			darwinLayerProbeSurfaceSublayers)
	}
	if darwinLayerProbeHiddenAfterShow {
		t.Fatal("CAMetalLayer remained hidden after deskpeer_display_set_visible(1)")
	}
	if darwinMaskProbeNoHole {
		t.Fatal("CAMetalLayer.mask attached with no stage hole; direct scanout would fall back to offscreen compositing")
	}
	if !darwinMaskProbeWithHole {
		t.Fatal("CAMetalLayer.mask not attached after SetStageHole")
	}
	if darwinMaskProbeAfterClear {
		t.Fatal("CAMetalLayer.mask not detached after clearing the stage hole")
	}
	if !darwinLayerColorspaceIsSRGB {
		t.Fatal("CAMetalLayer.colorspace is not kCGColorSpaceSRGB; Display P3/XDR panels would misrender BT.709/sRGB video")
	}
}
