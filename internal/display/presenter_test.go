package display

import (
	"context"
	"errors"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/media"
)

type fakeDecodedSurface struct {
	w, h      int
	texHandle uintptr
	planes    [][]byte
	strides   []int
}

func (f *fakeDecodedSurface) Size() (int, int)             { return f.w, f.h }
func (f *fakeDecodedSurface) Format() media.PixelFormat    { return media.PixelFormatBGRA }
func (f *fakeDecodedSurface) Timestamp() time.Duration     { return 0 }
func (f *fakeDecodedSurface) DirtyRects() []media.DirtyRect { return nil }
func (f *fakeDecodedSurface) NativeHandle() uintptr        { return f.texHandle }
func (f *fakeDecodedSurface) TextureHandle() uintptr       { return f.texHandle }
func (f *fakeDecodedSurface) CPUPlanes() ([][]byte, []int, bool) {
	if len(f.planes) == 0 {
		return nil, nil, false
	}
	return f.planes, f.strides, true
}
func (f *fakeDecodedSurface) Release() {}

func TestFallbackAndEnvDisabledPresenter(t *testing.T) {
	fb := NewFallbackPresenter()
	if err := fb.Init(1234, 1920, 1080, true); !errors.Is(err, ErrPresenterUnavailable) {
		t.Fatalf("FallbackPresenter.Init err = %v, want ErrPresenterUnavailable", err)
	}
	if err := fb.SetViewport(0, 0, 1920, 1080, ScaleModeFit, 0, 0); !errors.Is(err, ErrPresenterUnavailable) {
		t.Fatalf("FallbackPresenter.SetViewport err = %v, want ErrPresenterUnavailable", err)
	}
	if fb.SupportsZeroCopy() {
		t.Fatal("FallbackPresenter.SupportsZeroCopy must be false")
	}
	if st := fb.Stats(); st.Backend != "fallback" {
		t.Fatalf("FallbackPresenter.Stats().Backend = %q, want fallback", st.Backend)
	}
	_ = fb.Close()

	t.Setenv("DESKPEER_DISPLAY_NATIVE", "0")
	if !IsNativeDisabled() {
		t.Fatal("expected IsNativeDisabled() == true when DESKPEER_DISPLAY_NATIVE=0")
	}
	p := NewVideoPresenter()
	if err := p.Init(1234, 1280, 720, true); !errors.Is(err, ErrPresenterUnavailable) {
		t.Fatalf("NewVideoPresenter with DESKPEER_DISPLAY_NATIVE=0 Init err = %v, want ErrPresenterUnavailable", err)
	}
}

func TestPlatformPresenterRejectsZeroHandleCleanly(t *testing.T) {
	p := NewVideoPresenter()
	defer p.Close()
	if err := p.Init(0, 1280, 720, false); err == nil {
		t.Fatal("expected Init with handle=0 to return error cleanly")
	}
}

func TestMockPresenterLifecycleViewportAndOcclusion(t *testing.T) {
	m := NewMockPresenter()
	if err := m.SetViewport(0, 0, 1920, 1080, ScaleModeFit, 0, 0); !errors.Is(err, ErrPresenterNotInitialized) {
		t.Fatalf("SetViewport before Init = %v, want ErrPresenterNotInitialized", err)
	}
	if err := m.Init(0xABCD, 1920, 1080, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if !m.Visible() || !m.SupportsZeroCopy() {
		t.Fatal("expected visible=true and ZeroCopy=true after Init")
	}

	for _, mode := range []ScaleMode{ScaleModeFit, ScaleModeFill, ScaleModeActual} {
		if err := m.SetViewport(10, 20, 1280, 720, mode, 1.5, -0.5); err != nil {
			t.Fatalf("SetViewport(%v): %v", mode, err)
		}
		vp := m.Viewport()
		if vp.X != 10 || vp.Y != 20 || vp.W != 1280 || vp.H != 720 || vp.Mode != mode {
			t.Fatalf("Viewport(%v) = %+v", mode, vp)
		}
		if vp.PanX != 1.0 || vp.PanY != 0.0 {
			t.Fatalf("Viewport(%v) pan clamping = (%v, %v), want (1, 0)", mode, vp.PanX, vp.PanY)
		}
	}

	// Zero-copy GPU surface presentation.
	gpuSurf := &fakeDecodedSurface{w: 2560, h: 1440, texHandle: 0xDEAD}
	if err := m.PresentSurface(context.Background(), gpuSurf); err != nil {
		t.Fatalf("PresentSurface(GPU): %v", err)
	}
	// CPU fallback surface presentation.
	cpuSurf := &fakeDecodedSurface{
		w:       64,
		h:       64,
		planes:  [][]byte{make([]byte, 64*64*4)},
		strides: []int{64 * 4},
	}
	if err := m.PresentSurface(context.Background(), cpuSurf); err != nil {
		t.Fatalf("PresentSurface(CPU): %v", err)
	}

	// Occlusion: SetVisible(false) skips rendering without error and increments DroppedFrames.
	m.SetVisible(false)
	if m.Visible() {
		t.Fatal("expected Visible() == false after SetVisible(false)")
	}
	if err := m.PresentSurface(context.Background(), gpuSurf); err != nil {
		t.Fatalf("PresentSurface while occluded: %v", err)
	}
	if err := m.PresentBGRA(context.Background(), make([]byte, 64*64*4), 64*4, 64, 64); err != nil {
		t.Fatalf("PresentBGRA while occluded: %v", err)
	}

	// Restore visibility and present BGRA.
	m.SetVisible(true)
	if err := m.PresentBGRA(context.Background(), make([]byte, 128*64*4), 128*4, 128, 64); err != nil {
		t.Fatalf("PresentBGRA visible: %v", err)
	}
	w, h := m.LastFrameSize()
	if w != 128 || h != 64 {
		t.Fatalf("LastFrameSize = %dx%d, want 128x64", w, h)
	}

	st := m.Stats()
	if st.ZeroCopyFrames != 1 || st.FallbackFrames != 2 || st.PresentedFrames != 3 || st.DroppedFrames != 2 || !st.VRREnabled {
		t.Fatalf("unexpected Stats = %+v", st)
	}

	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if err := m.PresentSurface(context.Background(), gpuSurf); !errors.Is(err, ErrPresenterClosed) {
		t.Fatalf("PresentSurface after Close = %v, want ErrPresenterClosed", err)
	}
}

func TestMockPresenterPrimeSurfaceRendersWhileHidden(t *testing.T) {
	m := NewMockPresenter()
	if err := m.Init(0x5678, 1920, 1080, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	m.SetVisible(false)
	gpuSurf := &fakeDecodedSurface{w: 1920, h: 1080, texHandle: 0xBEEF}
	if err := m.PrimeSurface(context.Background(), gpuSurf); err != nil {
		t.Fatalf("PrimeSurface while hidden: %v", err)
	}
	st := m.Stats()
	if st.PresentedFrames != 1 || st.ZeroCopyFrames != 1 || st.DroppedFrames != 0 {
		t.Fatalf("PrimeSurface stats = %+v, want Presented=1 ZeroCopy=1 Dropped=0", st)
	}
	if got := m.PrimedWhileHidden(); got != 1 {
		t.Fatalf("PrimedWhileHidden = %d, want 1", got)
	}
	// Regular PresentSurface while still hidden keeps the existing drop-while-hidden contract.
	if err := m.PresentSurface(context.Background(), gpuSurf); err != nil {
		t.Fatalf("PresentSurface while hidden: %v", err)
	}
	if got := m.Stats().DroppedFrames; got != 1 {
		t.Fatalf("DroppedFrames after hidden PresentSurface = %d, want 1", got)
	}
}

func TestComputeBlitRectsModes(t *testing.T) {
	// Fit: 1920x1080 into 1000x1000 -> 1000x563 centered vertically.
	src, dst := computeBlitRects(1920, 1080, 1000, 1000, ScaleModeFit, 0, 0)
	if src != (rectI{0, 0, 1920, 1080}) || dst.W != 1000 || dst.H != 563 || dst.Y != 218 {
		t.Fatalf("Fit rects = src:%+v dst:%+v", src, dst)
	}
	// Fill: full source -> full viewport.
	src, dst = computeBlitRects(1920, 1080, 1000, 1000, ScaleModeFill, 0, 0)
	if src != (rectI{0, 0, 1920, 1080}) || dst != (rectI{0, 0, 1000, 1000}) {
		t.Fatalf("Fill rects = src:%+v dst:%+v", src, dst)
	}
	// Actual: 1920x1080 into 800x600 at pan=(1.0, 0.5).
	src, dst = computeBlitRects(1920, 1080, 800, 600, ScaleModeActual, 1.0, 0.5)
	if src != (rectI{1120, 240, 800, 600}) || dst != (rectI{0, 0, 800, 600}) {
		t.Fatalf("Actual rects = src:%+v dst:%+v", src, dst)
	}
}
