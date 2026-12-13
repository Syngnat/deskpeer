package display

import (
	"context"
	"errors"
	"sync"

	"syngnat.top/deskpeer/internal/media"
)

// MockPresenter is an in-memory deterministic VideoPresenter for unit tests.
type MockPresenter struct {
	mu                sync.Mutex
	ZeroCopySupported bool

	initialized bool
	closed      bool
	visible     bool
	handle      uintptr
	vrr         bool
	viewport    ViewportState
	lastW       int
	lastH       int
	stats       PresenterStats
	stageHoleX        int
	stageHoleY        int
	stageHoleW        int
	stageHoleH        int
	primedWhileHidden uint64
	visibilityToggles uint64
}

// NewMockPresenter returns a deterministic VideoPresenter for testing.
func NewMockPresenter() *MockPresenter {
	return &MockPresenter{
		ZeroCopySupported: true,
		stats: PresenterStats{
			Backend: "mock",
		},
	}
}

func (m *MockPresenter) Init(nativeHandle uintptr, w, h int, vrr bool) error {
	if w <= 0 || h <= 0 {
		return errors.New("invalid initial dimensions")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrPresenterClosed
	}
	m.initialized = true
	m.visible = true
	m.handle = nativeHandle
	m.vrr = vrr
	m.viewport = ViewportState{W: w, H: h, Mode: ScaleModeFit}
	m.stats.Backend = "mock"
	m.stats.VRREnabled = vrr
	return nil
}

func (m *MockPresenter) SetViewport(x, y, w, h int, mode ScaleMode, panX, panY float64) error {
	if w <= 0 || h <= 0 {
		return errors.New("invalid viewport dimensions")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrPresenterClosed
	}
	if !m.initialized {
		return ErrPresenterNotInitialized
	}
	m.viewport = ViewportState{
		X: x, Y: y, W: w, H: h,
		Mode: mode,
		PanX: clamp01(panX),
		PanY: clamp01(panY),
	}
	return nil
}

func (m *MockPresenter) SetVisible(visible bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.closed {
		if m.visible != visible {
			m.visibilityToggles++
		}
		m.visible = visible
	}
}

// PrimedWhileHidden reports how many times PrimeSurface rendered into the
// backing surface while hidden before SetVisible(true).
func (m *MockPresenter) PrimedWhileHidden() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.primedWhileHidden
}

// VisibilityToggles reports how many times SetVisible actually changed state.
func (m *MockPresenter) VisibilityToggles() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.visibilityToggles
}

// SetStageHole records the capsule cut-out requested by the session chrome.
func (m *MockPresenter) SetStageHole(x, y, w, h int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	m.stageHoleX, m.stageHoleY, m.stageHoleW, m.stageHoleH = x, y, w, h
}

// StageHole returns the last stage hole set on the presenter.
func (m *MockPresenter) StageHole() (x, y, w, h int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stageHoleX, m.stageHoleY, m.stageHoleW, m.stageHoleH
}

func (m *MockPresenter) PresentSurface(ctx context.Context, surface media.DecodedSurface) error {
	return m.presentSurface(ctx, surface, false)
}

func (m *MockPresenter) PrimeSurface(ctx context.Context, surface media.DecodedSurface) error {
	return m.presentSurface(ctx, surface, true)
}

func (m *MockPresenter) presentSurface(ctx context.Context, surface media.DecodedSurface, allowHidden bool) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrPresenterClosed
	}
	if !m.initialized {
		return ErrPresenterNotInitialized
	}
	if surface == nil {
		m.stats.DroppedFrames++
		return errors.New("nil decoded surface")
	}
	w, h := surface.Size()
	if w <= 0 || h <= 0 {
		m.stats.DroppedFrames++
		return errors.New("invalid decoded surface dimensions")
	}
	if !m.visible && !allowHidden {
		m.stats.DroppedFrames++
		return nil
	}
	if !m.visible && allowHidden {
		m.primedWhileHidden++
	}
	m.lastW = w
	m.lastH = h
	if m.ZeroCopySupported && surface.TextureHandle() != 0 {
		m.stats.ZeroCopyFrames++
		m.stats.PresentedFrames++
		return nil
	}
	if _, _, ok := surface.CPUPlanes(); ok {
		m.stats.FallbackFrames++
		m.stats.PresentedFrames++
		return nil
	}
	m.stats.DroppedFrames++
	return errors.New("surface has neither texture handle nor CPU planes")
}

func (m *MockPresenter) PresentBGRA(ctx context.Context, pixels []byte, stride, w, h int) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if err := validateBGRAFrame(pixels, stride, w, h); err != nil {
		m.mu.Lock()
		m.stats.DroppedFrames++
		m.mu.Unlock()
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrPresenterClosed
	}
	if !m.initialized {
		return ErrPresenterNotInitialized
	}
	if !m.visible {
		m.stats.DroppedFrames++
		return nil
	}
	m.lastW = w
	m.lastH = h
	m.stats.FallbackFrames++
	m.stats.PresentedFrames++
	return nil
}

func (m *MockPresenter) SupportsZeroCopy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ZeroCopySupported
}

func (m *MockPresenter) Stats() PresenterStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stats
}

func (m *MockPresenter) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	m.visible = false
	return nil
}

// Visible reports the mock presenter's current visibility state.
func (m *MockPresenter) Visible() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.visible
}

// Viewport returns the mock presenter's last configured viewport state.
func (m *MockPresenter) Viewport() ViewportState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.viewport
}

// LastFrameSize returns the dimensions of the most recently presented frame.
func (m *MockPresenter) LastFrameSize() (int, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastW, m.lastH
}
