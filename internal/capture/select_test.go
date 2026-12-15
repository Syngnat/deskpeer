package capture

import (
	"errors"
	"image"
	"testing"
)

func TestDefaultMonitorPrefersPrimaryOverFirst(t *testing.T) {
	monitors := []Monitor{
		{ID: 0, Name: "Display 1", Bounds: image.Rect(-1920, 0, 0, 1080), Primary: false},
		{ID: 1, Name: "Display 2", Bounds: image.Rect(0, 0, 2560, 1440), Primary: true},
	}
	got, ok := DefaultMonitor(monitors)
	if !ok || got.ID != 1 || !got.Primary {
		t.Fatalf("DefaultMonitor = (%#v, %v), want Display 2 (ID=1, Primary=true)", got, ok)
	}

	noPrimary := []Monitor{
		{ID: 0, Name: "Display 1"},
		{ID: 1, Name: "Display 2"},
	}
	fallback, ok := DefaultMonitor(noPrimary)
	if !ok || fallback.ID != 0 {
		t.Fatalf("DefaultMonitor fallback = (%#v, %v), want ID=0", fallback, ok)
	}

	if _, ok := DefaultMonitor(nil); ok {
		t.Fatal("DefaultMonitor(nil) returned ok=true, want false")
	}
}

func TestClassifyDXGIHRESULTMarksDesktopSwitchErrorsTransient(t *testing.T) {
	for _, hr := range []uint32{
		dxgiHResultAccessLost,
		dxgiHResultAccessDenied,
		dxgiHResultSessionDisconnected,
		dxgiHResultNotCurrentlyAvailable,
	} {
		err := classifyDXGIHRESULT("IDXGIOutput1.DuplicateOutput", hr)
		if !errors.Is(err, ErrDXGIAccessLost) {
			t.Fatalf("classifyDXGIHRESULT(0x%08x) = %v, want wrapping ErrDXGIAccessLost", hr, err)
		}
	}
	unsupported := classifyDXGIHRESULT("IDXGIOutput1.DuplicateOutput", 0x887A0004)
	if errors.Is(unsupported, ErrDXGIAccessLost) {
		t.Fatalf("DXGI_ERROR_UNSUPPORTED must not be classified as transient: %v", unsupported)
	}
	invalidCallAcquire := classifyDXGIHRESULT("AcquireNextFrame", dxgiHResultInvalidCall)
	if !errors.Is(invalidCallAcquire, ErrDXGIAccessLost) {
		t.Fatalf("AcquireNextFrame DXGI_ERROR_INVALID_CALL must be transient during desktop switch: %v", invalidCallAcquire)
	}
	invalidCallInit := classifyDXGIHRESULT("IDXGIOutput1.DuplicateOutput", dxgiHResultInvalidCall)
	if errors.Is(invalidCallInit, ErrDXGIAccessLost) {
		t.Fatalf("DuplicateOutput DXGI_ERROR_INVALID_CALL must stay non-transient: %v", invalidCallInit)
	}
}

func TestSelectMonitorByID(t *testing.T) {
	monitors := []Monitor{
		{ID: 0, Name: "Primary", Primary: true},
		{ID: 1, Name: "Secondary"},
	}
	monitor, err := SelectMonitor(monitors, 1)
	if err != nil || monitor.Name != "Secondary" {
		t.Fatalf("monitor=%#v err=%v", monitor, err)
	}
	if _, err := SelectMonitor(monitors, 9); err == nil {
		t.Fatal("invalid monitor ID was accepted")
	}
}

func TestMonitorCaptureDimensionsPreferPhysicalPixels(t *testing.T) {
	logicalOnly := Monitor{
		ID:     0,
		Bounds: image.Rect(0, 0, 1920, 1080),
	}
	if logicalOnly.CaptureWidth() != 1920 || logicalOnly.CaptureHeight() != 1080 {
		t.Fatalf("fallback capture size = %dx%d, want 1920x1080", logicalOnly.CaptureWidth(), logicalOnly.CaptureHeight())
	}

	retina := Monitor{
		ID:          0,
		Bounds:      image.Rect(0, 0, 1512, 982),
		PixelWidth:  3024,
		PixelHeight: 1964,
	}
	if retina.CaptureWidth() != 3024 || retina.CaptureHeight() != 1964 {
		t.Fatalf("retina capture size = %dx%d, want 3024x1964", retina.CaptureWidth(), retina.CaptureHeight())
	}
	if retina.Bounds.Dx() != 1512 || retina.Bounds.Dy() != 982 {
		t.Fatalf("retina logical bounds changed = %v, want 1512x982", retina.Bounds)
	}
}

func TestIsBGRAFrameMostlyBlack(t *testing.T) {
	const w, h = 64, 64
	black := make([]byte, w*h*4)
	for i := 3; i < len(black); i += 4 {
		black[i] = 255
	}
	if !IsBGRAFrameMostlyBlack(black, w, h) {
		t.Fatal("expected pure black BGRA frame to be detected as mostly black")
	}

	// One bright cursor pixel on a grid point must still count as mostly black.
	cursorHit := append([]byte(nil), black...)
	cx, cy := (0*w+w/2)/16, (0*h+h/2)/16
	off := (cy*w + cx) * 4
	cursorHit[off], cursorHit[off+1], cursorHit[off+2] = 255, 255, 255
	if !IsBGRAFrameMostlyBlack(cursorHit, w, h) {
		t.Fatal("expected single bright cursor pixel on black frame to remain mostly black")
	}

	// Even a dark-mode taskbar strip at the bottom must NOT trigger black detection.
	darkDesktop := append([]byte(nil), black...)
	for y := h - 6; y < h; y++ {
		for x := 0; x < w; x++ {
			o := (y*w + x) * 4
			darkDesktop[o], darkDesktop[o+1], darkDesktop[o+2] = 32, 32, 32
		}
	}
	if IsBGRAFrameMostlyBlack(darkDesktop, w, h) {
		t.Fatal("dark desktop with visible taskbar must not trigger black-frame detection")
	}

	// Invalid / short buffers must return false safely.
	if IsBGRAFrameMostlyBlack(make([]byte, 16), w, h) {
		t.Fatal("short buffer must return false")
	}
	if IsBGRAFrameMostlyBlack(nil, 0, 0) {
		t.Fatal("zero dimensions must return false")
	}
}

func TestIsNV12FrameMostlyBlack(t *testing.T) {
	const w, h = 64, 64
	ySize := w * h
	black := make([]byte, ySize+ySize/2)
	for i := 0; i < ySize; i++ {
		black[i] = 16 // BT.709 studio black
	}
	for i := ySize; i < len(black); i++ {
		black[i] = 128
	}
	if !IsNV12FrameMostlyBlack(black, w, h) {
		t.Fatal("expected BT.709 studio-black NV12 frame to be detected as mostly black")
	}

	// Single bright cursor hit must still count as mostly black.
	cursorHit := append([]byte(nil), black...)
	cx, cy := (0*w+w/2)/16, (0*h+h/2)/16
	cursorHit[cy*w+cx] = 235
	if !IsNV12FrameMostlyBlack(cursorHit, w, h) {
		t.Fatal("expected single bright cursor pixel on black NV12 frame to remain mostly black")
	}

	// Dark-mode taskbar strip (Y=37 ~= RGB 24) must NOT trigger black detection.
	darkDesktop := append([]byte(nil), black...)
	for y := h - 6; y < h; y++ {
		for x := 0; x < w; x++ {
			darkDesktop[y*w+x] = 37
		}
	}
	if IsNV12FrameMostlyBlack(darkDesktop, w, h) {
		t.Fatal("dark-mode NV12 desktop with visible taskbar must not trigger black-frame detection")
	}

	if IsNV12FrameMostlyBlack(make([]byte, 16), w, h) {
		t.Fatal("short NV12 buffer must return false")
	}
	if IsNV12FrameMostlyBlack(nil, 0, 0) {
		t.Fatal("zero dimensions must return false")
	}
}

func TestRefreshRateAtDoesNotFabricate60WhenUnknown(t *testing.T) {
	if got := refreshRateAt(nil, 0); got != 0 {
		t.Fatalf("refreshRateAt(nil, 0) = %d, want 0", got)
	}
	if got := refreshRateAt([]int{0, 144}, 0); got != 0 {
		t.Fatalf("refreshRateAt([0,144], 0) = %d, want 0", got)
	}
	if got := refreshRateAt([]int{0, 144}, 1); got != 144 {
		t.Fatalf("refreshRateAt([0,144], 1) = %d, want 144", got)
	}
}
