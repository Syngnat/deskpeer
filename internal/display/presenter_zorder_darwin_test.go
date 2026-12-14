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
	os.Exit(m.Run())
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
