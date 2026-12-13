//go:build windows

package display

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"syngnat.top/deskpeer/internal/media"
)

type windowsPresenter struct {
	mu sync.Mutex

	initialized bool
	closed      bool
	visible     bool
	vrr         bool

	parentHWND uintptr
	childWin   *childPresenterWindow
	childHWND  uintptr
	vp         ViewportState
	bufW, bufH int

	device           *comObject
	devCtx           *comObject
	factory2         *comObject
	swapChain        *comObject
	swapFlags        uint32
	waitableObj      uintptr
	tearingSupported bool

	videoDev *comObject
	videoCtx *comObject
	vpEnum   *comObject
	vproc    *comObject
	vpInW    int
	vpInH    int
	vpOutW   int
	vpOutH   int

	uploadTex   *comObject
	uploadFmt   uint32
	uploadW     int
	uploadH     int
	nv12StgTex  *comObject
	nv12StgW    int
	nv12StgH    int
	rgbaScratch []byte
	stats       PresenterStats
}

func newPlatformPresenter() VideoPresenter {
	return &windowsPresenter{
		stats: PresenterStats{Backend: "d3d11-dxgi"},
	}
}

func (p *windowsPresenter) Init(nativeHandle uintptr, w, h int, vrr bool) error {
	if w <= 0 || h <= 0 {
		return errors.New("invalid initial presenter dimensions")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrPresenterClosed
	}
	if p.initialized {
		return nil
	}

	childWin, err := newChildPresenterWindow(nativeHandle, w, h)
	if err != nil {
		return err
	}
	p.parentHWND = nativeHandle
	p.childWin = childWin
	p.childHWND = childWin.hwnd
	p.vrr = vrr
	p.bufW = w
	p.bufH = h
	p.vp = ViewportState{W: w, H: h, Mode: ScaleModeFit}

	if err := p.initDefaultDeviceLocked(); err != nil {
		p.childWin.Close()
		p.childWin = nil
		p.childHWND = 0
		return err
	}
	// Start hidden by default until the caller explicitly activates direct presentation.
	p.visible = false
	p.stats = PresenterStats{
		Backend:    "d3d11-dxgi",
		VRREnabled: vrr && p.tearingSupported,
	}
	return nil
}

func (p *windowsPresenter) initDefaultDeviceLocked() error {
	device, devCtx, err := createPresenterD3D11Device()
	if err != nil {
		return err
	}
	factory2, tearingOK, err := queryDXGIFactory2AndTearing(device)
	if err != nil {
		comRelease(devCtx)
		comRelease(device)
		return err
	}
	sc3, scFlags, waitObj, usedTearing, err := createSwapChainForChildHWND(device, factory2, p.childHWND, max(p.bufW, 1), max(p.bufH, 1), tearingOK)
	if err != nil {
		comRelease(factory2)
		comRelease(devCtx)
		comRelease(device)
		return err
	}
	p.device = device
	p.devCtx = devCtx
	p.factory2 = factory2
	p.swapChain = sc3
	p.swapFlags = scFlags
	p.waitableObj = waitObj
	p.tearingSupported = usedTearing
	p.initialized = true
	p.stats.VRREnabled = p.vrr && usedTearing
	return nil
}

func (p *windowsPresenter) SetViewport(x, y, w, h int, mode ScaleMode, panX, panY float64) error {
	if w <= 0 || h <= 0 {
		return errors.New("invalid viewport dimensions")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrPresenterClosed
	}
	if !p.initialized || p.swapChain == nil || p.device == nil || p.devCtx == nil {
		return ErrPresenterNotInitialized
	}
	boundsChanged := p.vp.X != x || p.vp.Y != y || p.vp.W != w || p.vp.H != h
	p.vp = ViewportState{
		X: x, Y: y, W: w, H: h,
		Mode: mode,
		PanX: clamp01(panX),
		PanY: clamp01(panY),
	}
	if boundsChanged && p.childWin != nil {
		p.childWin.SetPos(x, y, w, h)
	}
	if (w != p.bufW || h != p.bufH) && p.swapChain != nil {
		if p.devCtx != nil {
			// ID3D11DeviceContext::Flush is slot 111.
			_, _, _ = syscall.SyscallN(p.devCtx.vtbl[111], uintptr(unsafe.Pointer(p.devCtx)))
		}
		// IDXGISwapChain::ResizeBuffers is slot 13.
		hr, _, _ := syscall.SyscallN(
			p.swapChain.vtbl[13],
			uintptr(unsafe.Pointer(p.swapChain)),
			2,
			uintptr(uint32(w)),
			uintptr(uint32(h)),
			uintptr(dxgiFormatBGRA8UNorm),
			uintptr(p.swapFlags),
		)
		if !hresultOK(hr) {
			return fmt.Errorf("IDXGISwapChain::ResizeBuffers failed: 0x%08x", uint32(hr))
		}
		p.bufW = w
		p.bufH = h
	}
	return nil
}

func (p *windowsPresenter) SetVisible(visible bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || !p.initialized || p.visible == visible {
		return
	}
	p.visible = visible
	if p.childWin != nil {
		p.childWin.SetVisible(visible)
	}
}

func (p *windowsPresenter) PresentSurface(ctx context.Context, surface media.DecodedSurface) error {
	return p.presentSurface(ctx, surface, false)
}

// PrimeSurface renders surface into the DXGI swapchain even while the child
// HWND is hidden so the next SetVisible(true) displays the current frame
// immediately instead of flashing the pre-occlusion back buffer.
func (p *windowsPresenter) PrimeSurface(ctx context.Context, surface media.DecodedSurface) error {
	return p.presentSurface(ctx, surface, true)
}

func (p *windowsPresenter) presentSurface(ctx context.Context, surface media.DecodedSurface, allowHidden bool) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrPresenterClosed
	}
	if !p.initialized || p.swapChain == nil || p.device == nil || p.devCtx == nil {
		return ErrPresenterNotInitialized
	}
	if surface == nil {
		p.stats.DroppedFrames++
		return errors.New("nil decoded surface")
	}
	w, h := surface.Size()
	if w <= 0 || h <= 0 {
		p.stats.DroppedFrames++
		return errors.New("invalid decoded surface dimensions")
	}
	if !p.visible && !allowHidden {
		p.stats.DroppedFrames++
		return nil
	}

	if texPtr := surface.TextureHandle(); texPtr != 0 {
		if p.tryEnsureSameDeviceLocked(texPtr) {
			if err := p.presentTextureLocked(texPtr, w, h); err == nil {
				p.stats.ZeroCopyFrames++
				p.stats.PresentedFrames++
				return nil
			}
		}
		if !p.initialized || p.swapChain == nil || p.device == nil || p.devCtx == nil {
			p.stats.DroppedFrames++
			return ErrPresenterNotInitialized
		}
	}

	planes, strides, ok := surface.CPUPlanes()
	if !ok || len(planes) == 0 || len(strides) == 0 {
		p.stats.DroppedFrames++
		return errors.New("decoded surface has no usable GPU texture or CPU planes")
	}
	switch surface.Format() {
	case media.PixelFormatBGRA:
		if err := validateBGRAFrame(planes[0], strides[0], w, h); err != nil {
			p.stats.DroppedFrames++
			return err
		}
		if err := p.presentBGRALocked(planes[0], strides[0], w, h); err != nil {
			p.stats.DroppedFrames++
			return err
		}
	case media.PixelFormatRGBA:
		if err := p.presentRGBALocked(planes[0], strides[0], w, h); err != nil {
			p.stats.DroppedFrames++
			return err
		}
	case media.PixelFormatNV12:
		if len(planes) < 2 || len(strides) < 2 {
			p.stats.DroppedFrames++
			return errors.New("NV12 surface missing UV plane")
		}
		if err := p.presentNV12CPULocked(planes[0], strides[0], planes[1], strides[1], w, h); err != nil {
			p.stats.DroppedFrames++
			return err
		}
	case media.PixelFormatAYUV:
		if err := p.presentAYUVCPULocked(planes[0], strides[0], w, h); err != nil {
			p.stats.DroppedFrames++
			return err
		}
	case media.PixelFormatY444:
		if len(planes) < 3 || len(strides) < 3 {
			p.stats.DroppedFrames++
			return errors.New("Y444 surface requires 3 planes")
		}
		if err := p.presentY444CPULocked(planes[0], strides[0], planes[1], strides[1], planes[2], strides[2], w, h); err != nil {
			p.stats.DroppedFrames++
			return err
		}
	default:
		p.stats.DroppedFrames++
		return fmt.Errorf("unsupported CPU surface format %s", surface.Format())
	}
	p.stats.FallbackFrames++
	p.stats.PresentedFrames++
	return nil
}

func (p *windowsPresenter) PresentBGRA(ctx context.Context, pixels []byte, stride, w, h int) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if err := validateBGRAFrame(pixels, stride, w, h); err != nil {
		p.mu.Lock()
		p.stats.DroppedFrames++
		p.mu.Unlock()
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrPresenterClosed
	}
	if !p.initialized || p.swapChain == nil || p.device == nil || p.devCtx == nil {
		return ErrPresenterNotInitialized
	}
	if !p.visible {
		p.stats.DroppedFrames++
		return nil
	}
	if err := p.presentBGRALocked(pixels, stride, w, h); err != nil {
		p.stats.DroppedFrames++
		return err
	}
	p.stats.FallbackFrames++
	p.stats.PresentedFrames++
	return nil
}

func (p *windowsPresenter) SupportsZeroCopy() bool { return true }

func (p *windowsPresenter) Stats() PresenterStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

func (p *windowsPresenter) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	p.visible = false
	p.releaseDeviceResourcesLocked()
	if p.waitableObj != 0 {
		_ = windows.CloseHandle(windows.Handle(p.waitableObj))
		p.waitableObj = 0
	}
	if p.childWin != nil {
		p.childWin.Close()
		p.childWin = nil
	}
	p.childHWND = 0
	return nil
}

func (p *windowsPresenter) tryEnsureSameDeviceLocked(srcTexPtr uintptr) bool {
	fnGetDevice, ok := readCOMSlot(srcTexPtr, 3)
	if !ok {
		return false
	}
	var texDev *comObject
	// ID3D11DeviceChild::GetDevice is slot 3.
	_, _, _ = syscall.SyscallN(fnGetDevice, srcTexPtr, uintptr(unsafe.Pointer(&texDev)))
	if texDev == nil {
		return false
	}
	defer comRelease(texDev)
	if texDev == p.device {
		return true
	}
	return p.rebindToDeviceLocked(texDev) == nil
}

func (p *windowsPresenter) rebindToDeviceLocked(newDev *comObject) error {
	var newCtx *comObject
	// ID3D11Device::GetImmediateContext is slot 40.
	_, _, _ = syscall.SyscallN(newDev.vtbl[40], uintptr(unsafe.Pointer(newDev)), uintptr(unsafe.Pointer(&newCtx)))
	if newCtx == nil {
		return errors.New("GetImmediateContext returned nil")
	}
	enableD3D11Multithread(newDev)

	newFactory2, tearingOK, err := queryDXGIFactory2AndTearing(newDev)
	if err != nil {
		comRelease(newCtx)
		return err
	}

	// Release existing swapchain and device-bound objects before binding a new swapchain to childHWND.
	p.initialized = false
	p.releaseDeviceResourcesLocked()
	if p.waitableObj != 0 {
		_ = windows.CloseHandle(windows.Handle(p.waitableObj))
		p.waitableObj = 0
	}

	sc3, scFlags, waitObj, usedTearing, err := createSwapChainForChildHWND(newDev, newFactory2, p.childHWND, max(p.bufW, 1), max(p.bufH, 1), tearingOK)
	if err != nil {
		comRelease(newFactory2)
		comRelease(newCtx)
		// Recover a fallback device + swapchain so CPU fallback presentation continues working.
		_ = p.initDefaultDeviceLocked()
		return err
	}

	comAddRef(newDev)
	p.device = newDev
	p.devCtx = newCtx
	p.factory2 = newFactory2
	p.swapChain = sc3
	p.swapFlags = scFlags
	p.waitableObj = waitObj
	p.tearingSupported = usedTearing
	p.initialized = true
	p.stats.VRREnabled = p.vrr && usedTearing
	return nil
}
