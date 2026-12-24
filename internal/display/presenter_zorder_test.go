package display

import (
	"os"
	"strings"
	"testing"
)

func TestPlatformPresenterZOrderContracts(t *testing.T) {
	darwinSrc, err := os.ReadFile("presenter_darwin_cgo.m")
	if err != nil {
		t.Fatalf("read presenter_darwin_cgo.m: %v", err)
	}
	if !strings.Contains(string(darwinSrc), "layer.zPosition = DESKPEER_METAL_LAYER_ZPOSITION") {
		t.Fatal("presenter_darwin_cgo.m must elevate CAMetalLayer.zPosition above MyGoSurfaceView")
	}
	darwinText := string(darwinSrc)
	if strings.Contains(darwinText, "CVMetalTextureCacheCreateTextureFromImage") {
		t.Fatal("presenter_darwin_cgo.m must bind IOSurface planes directly with newTextureWithDescriptor:iosurface:plane: instead of CVMetalTextureCacheCreateTextureFromImage (leaks MTLTextureDescriptor/CFString/cache entries on fresh 4:4:4 frames)")
	}
	if !strings.Contains(darwinText, "layer.maximumDrawableCount = 2;") {
		t.Fatal("presenter_darwin_cgo.m must set CAMetalLayer.maximumDrawableCount = 2 to avoid holding an extra 4K IOSurface")
	}
	for _, fn := range []string{
		"\nvoid *deskpeer_display_create(",
		"\nint deskpeer_display_set_viewport(",
		"\nvoid deskpeer_display_set_visible(",
		"\nint deskpeer_display_set_stage_hole(",
		"\nint deskpeer_display_present_cvpixelbuffer(",
		"\nint deskpeer_display_present_bgra(",
		"\nvoid deskpeer_display_destroy(",
	} {
		idx := strings.Index(darwinText, fn)
		if idx < 0 {
			t.Fatalf("presenter_darwin_cgo.m missing expected entry point definition %q", strings.TrimSpace(fn))
		}
		window := darwinText[idx:min(len(darwinText), idx+600)]
		if !strings.Contains(window, "@autoreleasepool") {
			t.Fatalf("presenter_darwin_cgo.m entry point %q must wrap its body in @autoreleasepool for non-RunLoop Go worker threads", strings.TrimSpace(fn))
		}
	}

	winSrc, err := os.ReadFile("presenter_hwnd_windows.go")
	if err != nil {
		t.Fatalf("read presenter_hwnd_windows.go: %v", err)
	}
	for _, want := range []string{
		`resolvePresenterHostHWND(parent)`,
		`ensureHostClipsChildren(hostParent)`,
		`"MyGoSurface"`,
		`childPresenterCreateStyles(`,
		`wsExLayered | wsExTransparent`,
		`procSetLayeredWindowAttributes`,
		`EnsureLegacyFallbackStyle()`,
		`presenterSetPosParams()`,
		`presenterSetVisibleParams(visible)`,
	} {
		if !strings.Contains(string(winSrc), want) {
			t.Fatalf("presenter_hwnd_windows.go missing required Z-order/host guard %s", want)
		}
	}

	comSrc, err := os.ReadFile("presenter_com_windows.go")
	if err != nil {
		t.Fatalf("read presenter_com_windows.go: %v", err)
	}
	for _, want := range []string{
		`DCompositionCreateDevice`,
		`createDirectCompositionSwapChain(`,
		`CreateSwapChainForComposition`,
		`dxgiAlphaModeIgnore`,
	} {
		if !strings.Contains(string(comSrc), want) {
			t.Fatalf("presenter_com_windows.go missing DirectComposition contract %s", want)
		}
	}
}
