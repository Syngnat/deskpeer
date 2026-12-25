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
	for _, want := range []string{
		"layer.presentsWithTransaction = YES;",
		"[cmdBuf waitUntilScheduled];",
		"[drawable present];",
		"if (showInTx != 0)",
		"layer.hidden = NO;",
		"layer.presentsWithTransaction = NO;",
		"if (geomAppliedEarly && oldW > 0 && oldH > 0)",
		"if (onMain && layer.presentsWithTransaction)",
	} {
		if !strings.Contains(darwinText, want) {
			t.Fatalf("presenter_darwin_cgo.m missing %s for atomic macOS prime/resize/rollback presentation", want)
		}
	}
	darwinGoSrc, err := os.ReadFile("presenter_darwin.go")
	if err != nil {
		t.Fatalf("read presenter_darwin.go: %v", err)
	}
	for _, want := range []string{
		"pendingGeom",
		"PrimeAndShowSurface(",
		"boundsChanged || (p.pendingGeom && !p.visible)",
	} {
		if !strings.Contains(string(darwinGoSrc), want) {
			t.Fatalf("presenter_darwin.go missing %s for macOS deferred viewport and atomic prime-and-show", want)
		}
	}
	for _, fn := range []string{
		"\nvoid *deskpeer_display_create(",
		"\nint deskpeer_display_set_viewport(",
		"\nvoid deskpeer_display_set_visible(",
		"\nint deskpeer_display_set_stage_hole(",
		"\nint deskpeer_display_present_cvpixelbuffer(",
		"\nint deskpeer_display_present_cvpixelbuffer_sync(",
		"\nint deskpeer_display_present_bgra(",
		"\nint deskpeer_display_present_bgra_sync(",
		"\nvoid deskpeer_display_destroy(",
	} {
		idx := strings.Index(darwinText, fn)
		if idx < 0 {
			t.Fatalf("presenter_darwin_cgo.m missing expected entry point definition %q", strings.TrimSpace(fn))
		}
		window := darwinText[idx:min(len(darwinText), idx+800)]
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

// Regression guard for L-223: Windows DirectComposition child HWND must carry
// WS_EX_NOREDIRECTIONBITMAP (0x00200000) so SetLayeredWindowAttributes never
// allocates an opaque black GDI redirection surface behind the visual tree, and
// DirectComposition Commit() must be deferred until after IDXGISwapChain::Present
// fills the backbuffer (rather than committing an unpresented/resized zeroed swapchain).
func TestWindowsDirectCompositionNoRedirectionBitmapAndDeferredCommit(t *testing.T) {
	winSrc, err := os.ReadFile("presenter_hwnd_windows.go")
	if err != nil {
		t.Fatalf("read presenter_hwnd_windows.go: %v", err)
	}
	comSrc, err := os.ReadFile("presenter_com_windows.go")
	if err != nil {
		t.Fatalf("read presenter_com_windows.go: %v", err)
	}
	d3dSrc, err := os.ReadFile("presenter_d3d11_windows.go")
	if err != nil {
		t.Fatalf("read presenter_d3d11_windows.go: %v", err)
	}

	for _, want := range []string{
		"wsExNoRedirectionBitmap",
		"wmEraseBkgnd",
		"wmNcHitTest",
		"htTransparent",
	} {
		if !strings.Contains(string(winSrc), want) {
			t.Fatalf("presenter_hwnd_windows.go missing %s (required to prevent black GDI redirection surface flash)", want)
		}
	}
	if !strings.Contains(string(comSrc), "needsCommit") || !strings.Contains(string(comSrc), "commitIfNeeded") {
		t.Fatal("presenter_com_windows.go must track needsCommit/commitIfNeeded instead of committing unpresented swapchain buffers")
	}
	if !strings.Contains(string(d3dSrc), "commitIfNeeded()") {
		t.Fatal("presenter_d3d11_windows.go presentSwapChainLocked must call dcomp.commitIfNeeded() immediately after Present")
	}
}

// Regression guard for L-225: DirectComposition visibility toggles must attach
// and detach IDCompositionVisual::SetContent + Commit atomically without
// invoking cross-thread SetWindowPos(SWP_HIDEWINDOW) on WS_EX_NOREDIRECTIONBITMAP
// child HWNDs, and visible SetViewport resizes must defer childWin.SetPos until
// after ResizeBuffers + Present + ID3D11DeviceContext::Flush + DComp Commit.
func TestWindowsDirectCompositionAtomicVisualToggleAndDeferredSetPos(t *testing.T) {
	comSrc, err := os.ReadFile("presenter_com_windows.go")
	if err != nil {
		t.Fatalf("read presenter_com_windows.go: %v", err)
	}
	winSrc, err := os.ReadFile("presenter_windows.go")
	if err != nil {
		t.Fatalf("read presenter_windows.go: %v", err)
	}
	d3dSrc, err := os.ReadFile("presenter_d3d11_windows.go")
	if err != nil {
		t.Fatalf("read presenter_d3d11_windows.go: %v", err)
	}

	for _, want := range []string{
		"contentAttached",
		"setContentVisible(",
	} {
		if !strings.Contains(string(comSrc), want) {
			t.Fatalf("presenter_com_windows.go missing %s for atomic DComp visual toggle", want)
		}
	}
	for _, want := range []string{
		"usesDCompVisibilityLocked()",
		"childShownOnce",
		"pendingPos",
		"flushPendingPosLocked()",
		"dcomp.setContentVisible(nil, false)",
		"dcomp.setContentVisible(p.swapChain, true)",
	} {
		if !strings.Contains(string(winSrc), want) {
			t.Fatalf("presenter_windows.go missing %s for flicker-free DComp visibility/resize", want)
		}
	}
	for _, want := range []string{
		"p.devCtx.vtbl[111]",
		"p.dcomp.setContentVisible(p.swapChain, true)",
	} {
		if !strings.Contains(string(d3dSrc), want) {
			t.Fatalf("presenter_d3d11_windows.go missing %s to flush GPU commands before DComp commit", want)
		}
	}
}
