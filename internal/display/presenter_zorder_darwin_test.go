//go:build darwin && cgo

package display

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"syngnat.top/deskpeer/internal/media"
)

type testDarwinBGRASurface struct {
	w, h   int
	pixels []byte
}

func (s *testDarwinBGRASurface) Size() (int, int)            { return s.w, s.h }
func (s *testDarwinBGRASurface) Format() media.PixelFormat   { return media.PixelFormatBGRA }
func (s *testDarwinBGRASurface) Timestamp() time.Duration    { return 0 }
func (s *testDarwinBGRASurface) DirtyRects() []media.DirtyRect { return nil }
func (s *testDarwinBGRASurface) NativeHandle() uintptr       { return 0 }
func (s *testDarwinBGRASurface) TextureHandle() uintptr      { return 0 }
func (s *testDarwinBGRASurface) CPUPlanes() ([][]byte, []int, bool) {
	return [][]byte{s.pixels}, []int{s.w * 4}, true
}
func (s *testDarwinBGRASurface) Release() {}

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

	darwinAtomicProbeRan         bool
	darwinAtomicProbeRC          int
	darwinAtomicPrimeRC          int
	darwinAtomicHiddenAfterPrime bool
	darwinAtomicResizeRC         int
	darwinAtomicFinalW           int
	darwinAtomicFinalH           int
	darwinAtomicSyncFlagAfter    bool

	darwinLifecycleProbeRan        bool
	darwinLifecycleProbeErr        error
	darwinLifecycleVisibleAfterPAS bool
	darwinLifecycleDeferredWhileVis bool
	darwinLifecycleFlushedOnHide   bool
	darwinLifecycleAppliedAfterHide int
	darwinLifecycleFlushedHiddenVP bool
	darwinLifecycleAppliedAfterHVP int
)

func runDarwinLifecycleProbeOnMain() {
	darwinLifecycleProbeRan = true
	view := newDarwinTestNSViewForTest(320, 180)
	if view == 0 {
		return
	}
	defer releaseDarwinTestNSViewForTest(view)

	p := &darwinPresenter{}
	if err := p.Init(view, 320, 180, true); err != nil {
		darwinLifecycleProbeErr = err
		return
	}
	defer p.Close()

	surf := &testDarwinBGRASurface{w: 64, h: 64, pixels: make([]byte, 64*64*4)}
	if err := p.PrimeAndShowSurface(context.Background(), surf); err != nil {
		darwinLifecycleProbeErr = err
		return
	}
	darwinLifecycleVisibleAfterPAS = p.visible

	// Visible shrink defers geometry update until next atomic PresentSurface.
	if err := p.SetViewport(0, 0, 200, 180, ScaleModeFit, 0, 0); err != nil {
		darwinLifecycleProbeErr = err
		return
	}
	darwinLifecycleDeferredWhileVis = p.pendingGeom && p.appliedW == 320

	// Hiding flushes pendingGeom immediately once layer is hidden.
	p.SetVisible(false)
	darwinLifecycleFlushedOnHide = !p.pendingGeom
	darwinLifecycleAppliedAfterHide = p.appliedW

	// Even if pendingGeom is somehow still set while hidden and SetViewport
	// repeats identical coordinates, SetViewport must flush it.
	p.pendingGeom = true
	p.pendingX, p.pendingY, p.pendingW, p.pendingH = 0, 0, 240, 180
	p.vp.W, p.vp.H = 240, 180
	if err := p.SetViewport(0, 0, 240, 180, ScaleModeFit, 0, 0); err != nil {
		darwinLifecycleProbeErr = err
		return
	}
	darwinLifecycleFlushedHiddenVP = !p.pendingGeom
	darwinLifecycleAppliedAfterHVP = p.appliedW
}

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
	darwinAtomicProbeRC,
		darwinAtomicPrimeRC,
		darwinAtomicHiddenAfterPrime,
		darwinAtomicResizeRC,
		darwinAtomicFinalW,
		darwinAtomicFinalH,
		darwinAtomicSyncFlagAfter = probeDarwinPresenterAtomicPrimeAndResizeForTest()
	darwinAtomicProbeRan = true
	runDarwinLifecycleProbeOnMain()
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

func TestDarwinPresenterAtomicPrimeAndResizeTransaction(t *testing.T) {
	if !darwinAtomicProbeRan {
		t.Fatal("TestMain did not run darwin atomic prime/resize probe")
	}
	if darwinAtomicProbeRC == -2 {
		t.Skip("no Metal GPU device available in headless environment")
	}
	if darwinAtomicProbeRC != 0 {
		t.Fatalf("probeDarwinPresenterAtomicPrimeAndResizeForTest rc = %d, want 0", darwinAtomicProbeRC)
	}
	if darwinAtomicPrimeRC != 0 {
		t.Fatalf("single-transaction PrimeAndShow rc = %d, want 0", darwinAtomicPrimeRC)
	}
	if darwinAtomicHiddenAfterPrime {
		t.Fatal("CAMetalLayer remained hidden after single-transaction PrimeAndShow")
	}
	if darwinAtomicResizeRC != 0 {
		t.Fatalf("atomic deferred-geometry resize PresentSurface rc = %d, want 0", darwinAtomicResizeRC)
	}
	if darwinAtomicFinalW != 200 || darwinAtomicFinalH != 180 {
		t.Fatalf("final CAMetalLayer.drawableSize = %dx%d, want 200x180", darwinAtomicFinalW, darwinAtomicFinalH)
	}
	if darwinAtomicSyncFlagAfter {
		t.Fatal("CAMetalLayer.presentsWithTransaction remained YES after atomic commit; background fast-path frames would stall")
	}
}

func TestDarwinPresenterPrimeAndShowAndHiddenPendingGeomFlush(t *testing.T) {
	if !darwinLifecycleProbeRan {
		t.Fatal("TestMain did not run darwin lifecycle probe")
	}
	if darwinAtomicProbeRC == -2 {
		t.Skip("no Metal GPU device available in headless environment")
	}
	if darwinLifecycleProbeErr != nil {
		t.Fatalf("darwin lifecycle probe failed: %v", darwinLifecycleProbeErr)
	}
	if !darwinLifecycleVisibleAfterPAS {
		t.Fatal("PrimeAndShowSurface did not mark darwinPresenter visible")
	}
	if !darwinLifecycleDeferredWhileVis {
		t.Fatal("visible SetViewport shrink did not defer pendingGeom while keeping appliedW=320")
	}
	if !darwinLifecycleFlushedOnHide || darwinLifecycleAppliedAfterHide != 200 {
		t.Fatalf("SetVisible(false) did not flush pendingGeom: flushed=%v appliedW=%d, want true / 200",
			darwinLifecycleFlushedOnHide, darwinLifecycleAppliedAfterHide)
	}
	if !darwinLifecycleFlushedHiddenVP || darwinLifecycleAppliedAfterHVP != 240 {
		t.Fatalf("hidden same-bounds SetViewport did not flush pendingGeom: flushed=%v appliedW=%d, want true / 240",
			darwinLifecycleFlushedHiddenVP, darwinLifecycleAppliedAfterHVP)
	}
}

func TestDarwinPresenterSetViewportDefersResizeWhileVisible(t *testing.T) {
	var sentinel byte
	p := &darwinPresenter{
		initialized: true,
		handle:      unsafe.Pointer(&sentinel),
		visible:     true,
		vp:          ViewportState{X: 0, Y: 34, W: 1280, H: 766},
	}
	if err := p.SetViewport(0, 34, 912, 766, ScaleModeFit, 0, 0); err != nil {
		t.Fatalf("SetViewport shrink while visible error = %v", err)
	}
	if !p.pendingGeom || p.pendingW != 912 || p.pendingH != 766 {
		t.Fatalf("expected deferred pendingGeom=(912x766), got pendingGeom=%v (%dx%d)", p.pendingGeom, p.pendingW, p.pendingH)
	}
	// Pure move while a resize is still pending must stay deferred with updated coordinates.
	if err := p.SetViewport(12, 46, 912, 766, ScaleModeFit, 0, 0); err != nil {
		t.Fatalf("pure-move SetViewport while pendingGeom error = %v", err)
	}
	if !p.pendingGeom || p.pendingX != 12 || p.pendingY != 46 {
		t.Fatalf("pure-move lost deferred pendingGeom: pendingGeom=%v (%d,%d)", p.pendingGeom, p.pendingX, p.pendingY)
	}
}
