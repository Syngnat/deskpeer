//go:build windows

package display

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"syscall"
	"time"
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

	parentHWND     uintptr
	childWin       *childPresenterWindow
	childHWND      uintptr
	childShownOnce bool
	vp             ViewportState
	bufW, bufH     int
	pendingPos     bool
	pendingX       int
	pendingY       int
	pendingW       int
	pendingH       int

	device           *comObject
	devCtx           *comObject
	devLocker        media.DXGIDeviceLocker
	releaseDevLocker func()
	factory2         *comObject
	swapChain        *comObject
	dcomp            *dcompChildSurface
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

	shader d3d11ShaderPipeline

	uploadTex   *comObject
	uploadFmt   uint32
	uploadW     int
	uploadH     int
	nv12StgTex  *comObject
	nv12StgW    int
	nv12StgH    int
	rgbaScratch []byte
	stats       PresenterStats

	lastErrLogAt        time.Time
	lastSlowLogAt       time.Time
	lastShaderWarnLogAt time.Time
}

var (
	createPresenterD3D11DeviceFn       = createPresenterD3D11Device
	inspectRebindD3D11DeviceFn         = inspectRebindD3D11Device
	createDirectCompositionSwapChainFn = createDirectCompositionSwapChain
	createSwapChainForChildHWNDFn      = createSwapChainForChildHWND
)

func (p *windowsPresenter) createChildSwapChainLocked(
	device, factory2 *comObject,
	w, h int,
	tearingOK bool,
	lockDevice func() func(),
	addRefOnSuccess bool,
	onFailLocked func(),
) (sc3 *comObject, dcomp *dcompChildSurface, scFlags uint32, waitObj uintptr, usedTearing bool, err error) {
	withDeviceLock := func(fn func()) {
		if lockDevice != nil {
			unlock := lockDevice()
			defer unlock()
		}
		fn()
	}
	if p.childWin != nil && (p.childWin.layered.Load() || p.childWin.noRedirectionBitmap.Load()) {
		if p.childWin.layered.Load() {
			withDeviceLock(func() {
				sc3, dcomp, scFlags, err = createDirectCompositionSwapChainFn(device, factory2, p.childHWND, w, h)
				if err == nil && sc3 != nil && addRefOnSuccess {
					comAddRef(device)
				}
			})
			if err == nil && sc3 != nil {
				return sc3, dcomp, scFlags, 0, false, nil
			}
		}
		// Switch childHWND out of WS_EX_LAYERED (destroying and recreating it if
		// it carries immutable WS_EX_NOREDIRECTIONBITMAP) via cross-thread
		// dispatchSync strictly OUTSIDE any shared MF DXGI device lock so a
		// Win32 message-loop wait can never stall or deadlock against the
		// decoder's MF device lock.
		wasNoRedir := p.childWin.noRedirectionBitmap.Load()
		newHWND := p.childWin.EnsureLegacyFallbackStyle()
		if newHWND != 0 {
			p.childHWND = newHWND
			if !p.visible && p.childShownOnce {
				p.childWin.SetVisible(false)
				p.childShownOnce = false
			}
		} else if wasNoRedir {
			p.childHWND = 0
		}
		if p.childHWND == 0 {
			err = fmt.Errorf("%w: failed to recreate child HWND without WS_EX_NOREDIRECTIONBITMAP", ErrPresenterUnavailable)
			if onFailLocked != nil {
				withDeviceLock(onFailLocked)
			}
			return nil, nil, 0, 0, false, err
		}
	}
	withDeviceLock(func() {
		sc3, scFlags, waitObj, usedTearing, err = createSwapChainForChildHWNDFn(device, factory2, p.childHWND, w, h, tearingOK)
		if err == nil && sc3 != nil {
			if addRefOnSuccess {
				comAddRef(device)
			}
			return
		}
		if err == nil {
			err = errors.New("swapchain creation returned nil")
		}
		if onFailLocked != nil {
			onFailLocked()
		}
	})
	return sc3, nil, scFlags, waitObj, usedTearing, err
}

func (p *windowsPresenter) lockSharedDeviceLocked() func() {
	if p.devLocker == nil {
		return func() {}
	}
	if unlock, locked := p.devLocker.LockDXGIDevice(); locked && unlock != nil {
		return unlock
	}
	return func() {}
}

func lockSurfaceDXGIDevice(surface media.DecodedSurface) func() {
	if locker, ok := surface.(media.DXGIDeviceLocker); ok {
		if unlock, locked := locker.LockDXGIDevice(); locked && unlock != nil {
			return unlock
		}
	}
	return func() {}
}

func (p *windowsPresenter) clearDevLockerLocked() {
	rel := p.releaseDevLocker
	p.devLocker = nil
	p.releaseDevLocker = nil
	if rel != nil {
		rel()
	}
}

func (p *windowsPresenter) recordShaderFallbackLocked(err error) {
	if err == nil {
		return
	}
	now := time.Now()
	if now.Sub(p.lastShaderWarnLogAt) >= 10*time.Second {
		p.lastShaderWarnLogAt = now
		log.Printf("windowsPresenter: 3D shader blit fell back to VideoProcessorBlt: %v", err)
	}
}

func (p *windowsPresenter) recordErrLocked(op string, err error) {
	if err == nil {
		return
	}
	p.stats.LastError = fmt.Sprintf("%s: %v", op, err)
	now := time.Now()
	if now.Sub(p.lastErrLogAt) >= 2*time.Second {
		p.lastErrLogAt = now
		log.Printf("windowsPresenter: %s failed: %v", op, err)
	}
}

func (p *windowsPresenter) recordSlowLocked(op string, dur time.Duration) {
	if dur < 16*time.Millisecond {
		return
	}
	now := time.Now()
	if now.Sub(p.lastSlowLogAt) >= 2*time.Second {
		p.lastSlowLogAt = now
		log.Printf("windowsPresenter: slow %s took %s", op, dur.Round(time.Microsecond))
	}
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
	device, devCtx, err := createPresenterD3D11DeviceFn()
	if err != nil {
		return err
	}
	factory2, tearingOK, err := queryDXGIFactory2AndTearing(device)
	if err != nil {
		comRelease(devCtx)
		comRelease(device)
		return err
	}
	sc3, dcomp, scFlags, waitObj, usedTearing, err := p.createChildSwapChainLocked(device, factory2, max(p.bufW, 1), max(p.bufH, 1), tearingOK, nil, false, nil)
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
	p.dcomp = dcomp
	p.swapFlags = scFlags
	p.waitableObj = waitObj
	p.tearingSupported = usedTearing
	p.initialized = true
	p.stats.VRREnabled = p.vrr && usedTearing
	return nil
}

func (p *windowsPresenter) usesDCompVisibilityLocked() bool {
	return p.dcomp != nil && p.childWin != nil && p.childWin.noRedirectionBitmap.Load()
}

// flushPendingPosLocked applies a deferred childHWND SetPos outside the shared
// MF DXGI device lock after ResizeBuffers + Present + DComp Commit completed.
func (p *windowsPresenter) flushPendingPosLocked() {
	if !p.pendingPos || p.childWin == nil {
		return
	}
	x, y, w, h := p.pendingX, p.pendingY, p.pendingW, p.pendingH
	p.pendingPos = false
	p.childWin.SetPos(x, y, w, h)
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
	sizeChanged := (w != p.bufW || h != p.bufH) && p.swapChain != nil
	p.vp = ViewportState{
		X: x, Y: y, W: w, H: h,
		Mode: mode,
		PanX: clamp01(panX),
		PanY: clamp01(panY),
	}
	if boundsChanged && p.childWin != nil {
		if (sizeChanged || p.pendingPos || (p.dcomp != nil && p.dcomp.needsCommit)) && p.visible {
			// Defer SetPos until the resized swapchain backbuffer is rendered,
			// presented, and committed so DXGI_SCALING_STRETCH never stretches
			// the previous-size buffer or exposes cleared buffers during drawer
			// or window resizes.
			p.pendingPos = true
			p.pendingX, p.pendingY, p.pendingW, p.pendingH = x, y, w, h
		} else {
			p.pendingPos = false
			p.childWin.SetPos(x, y, w, h)
		}
	}
	if sizeChanged {
		unlockDev := p.lockSharedDeviceLocked()
		defer unlockDev()
		if p.devCtx != nil && p.devCtx.vtbl != nil && p.devCtx.vtbl[111] != 0 {
			// ID3D11DeviceContext::Flush is slot 111.
			_, _, _ = syscall.SyscallN(p.devCtx.vtbl[111], uintptr(unsafe.Pointer(p.devCtx)))
		}
		// IDXGISwapChain::ResizeBuffers is slot 13 (BufferCount=0 preserves existing count).
		hr, _, _ := syscall.SyscallN(
			p.swapChain.vtbl[13],
			uintptr(unsafe.Pointer(p.swapChain)),
			0,
			uintptr(uint32(w)),
			uintptr(uint32(h)),
			uintptr(dxgiFormatBGRA8UNorm),
			uintptr(p.swapFlags),
		)
		if !hresultOK(hr) {
			p.pendingPos = false
			err := fmt.Errorf("IDXGISwapChain::ResizeBuffers(%dx%d) failed: 0x%08x", w, h, uint32(hr))
			p.recordErrLocked("SetViewport", err)
			return err
		}
		p.bufW = w
		p.bufH = h
		if p.dcomp != nil {
			// Defer Commit until the next Present fills the resized backbuffer.
			p.dcomp.markNeedsCommit()
		}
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
	if p.usesDCompVisibilityLocked() {
		if visible {
			// Perform cross-thread Win32 SetPos / one-time SetVisible strictly
			// OUTSIDE the shared MF DXGI device lock. Because childHWND carries
			// WS_EX_NOREDIRECTIONBITMAP and visual content is still NULL, showing
			// the HWND once reveals zero pixels until DComp Commit below.
			p.flushPendingPosLocked()
			if !p.childShownOnce {
				p.childWin.SetVisible(true)
				p.childShownOnce = true
			}
			var dcompErr error
			func() {
				unlockDev := p.lockSharedDeviceLocked()
				defer unlockDev()
				if p.devCtx != nil && p.devCtx.vtbl != nil && p.devCtx.vtbl[111] != 0 {
					_, _, _ = syscall.SyscallN(p.devCtx.vtbl[111], uintptr(unsafe.Pointer(p.devCtx)))
				}
				dcompErr = p.dcomp.setContentVisible(p.swapChain, true)
			}()
			if dcompErr != nil {
				p.recordErrLocked("DCompShow", dcompErr)
				p.childWin.SetVisible(true)
			}
			return
		}
		var dcompErr error
		func() {
			unlockDev := p.lockSharedDeviceLocked()
			defer unlockDev()
			dcompErr = p.dcomp.setContentVisible(nil, false)
		}()
		if dcompErr != nil {
			p.recordErrLocked("DCompHide", dcompErr)
			p.childWin.SetVisible(false)
			p.childShownOnce = false
		}
		return
	}
	if p.childWin != nil {
		if visible {
			p.flushPendingPosLocked()
		}
		p.childWin.SetVisible(visible)
		p.childShownOnce = visible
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

	var fullRange, bt601 bool
	if cms, ok := surface.(media.ColorMetadataSurface); ok {
		fullRange, bt601 = cms.ColorMetadata()
	}

	if texPtr := surface.TextureHandle(); texPtr != 0 {
		if p.presentNativeTextureLocked(texPtr, surface, w, h, fullRange, bt601) == nil {
			p.flushPendingPosLocked()
			p.stats.ZeroCopyFrames++
			p.stats.PresentedFrames++
			p.stats.LastError = ""
			return nil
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
	// Re-acquire the shared MF DXGI device lock AFTER surface.CPUPlanes() returns
	// (CPUPlanes acquires the lock internally) so CPU fallback uploads on an
	// adopted MF device stay serialized with MF D3D11VA decoding; release it
	// before flushing any deferred childHWND SetPos.
	var cpuErr error
	func() {
		unlockCPUDev := p.lockSharedDeviceLocked()
		defer unlockCPUDev()
		switch surface.Format() {
		case media.PixelFormatBGRA:
			if err := validateBGRAFrame(planes[0], strides[0], w, h); err != nil {
				cpuErr = err
				return
			}
			cpuErr = p.presentBGRALocked(planes[0], strides[0], w, h)
		case media.PixelFormatRGBA:
			cpuErr = p.presentRGBALocked(planes[0], strides[0], w, h)
		case media.PixelFormatNV12:
			if len(planes) < 2 || len(strides) < 2 {
				cpuErr = errors.New("NV12 surface missing UV plane")
				return
			}
			cpuErr = p.presentNV12CPULocked(planes[0], strides[0], planes[1], strides[1], w, h, fullRange, bt601)
		case media.PixelFormatAYUV:
			cpuErr = p.presentAYUVCPULocked(planes[0], strides[0], w, h, fullRange, bt601)
		case media.PixelFormatY444:
			if len(planes) < 3 || len(strides) < 3 {
				cpuErr = errors.New("Y444 surface requires 3 planes")
				return
			}
			cpuErr = p.presentY444CPULocked(planes[0], strides[0], planes[1], strides[1], planes[2], strides[2], w, h, fullRange, bt601)
		default:
			cpuErr = fmt.Errorf("unsupported CPU surface format %s", surface.Format())
		}
	}()
	if cpuErr != nil {
		p.stats.DroppedFrames++
		return cpuErr
	}
	p.flushPendingPosLocked()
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
	var bgraErr error
	func() {
		unlockDev := p.lockSharedDeviceLocked()
		defer unlockDev()
		bgraErr = p.presentBGRALocked(pixels, stride, w, h)
	}()
	if bgraErr != nil {
		p.stats.DroppedFrames++
		return bgraErr
	}
	p.flushPendingPosLocked()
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
	p.childShownOnce = false
	p.pendingPos = false
	// Serialize D3D11/DXGI resource teardown against concurrent MF D3D11VA
	// decode/shutdown on the shared MF DXGI device, then release the device
	// lock before cross-thread child HWND teardown. Safe even though
	// releaseDeviceResourcesLocked calls clearDevLockerLocked, because
	// mfDXGIDeviceGuard.lock holds its own guard ref until unlockDev runs.
	func() {
		unlockDev := p.lockSharedDeviceLocked()
		defer unlockDev()
		p.releaseDeviceResourcesLocked()
	}()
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

func (p *windowsPresenter) presentNativeTextureLocked(
	texPtr uintptr,
	surface media.DecodedSurface,
	w, h int,
	fullRange, bt601 bool,
) error {
	if !p.tryEnsureSameDeviceLocked(texPtr, surface) {
		texErr := errors.New("unable to bind presenter to decoded texture device")
		p.recordErrLocked("tryEnsureSameDevice", texErr)
		return texErr
	}
	// p.device now matches texPtr's D3D11 device; acquire the device lock with
	// defer so it is released before any CPUPlanes() fallback and on panic.
	var unlockDev func()
	if _, ok := surface.(media.DXGIDeviceLocker); ok {
		unlockDev = lockSurfaceDXGIDevice(surface)
	} else {
		unlockDev = p.lockSharedDeviceLocked()
	}
	defer unlockDev()

	start := time.Now()
	texErr := p.presentTextureWithColorLocked(texPtr, w, h, fullRange, bt601)
	p.recordSlowLocked("presentTexture", time.Since(start))
	if texErr != nil {
		p.recordErrLocked("presentTexture", texErr)
	}
	return texErr
}

func inspectRebindD3D11Device(newDev *comObject) (newCtx, newFactory2 *comObject, tearingOK bool, err error) {
	if newDev == nil || newDev.vtbl == nil {
		return nil, nil, false, errors.New("nil target D3D11 device")
	}
	// ID3D11Device::GetImmediateContext is slot 40.
	_, _, _ = syscall.SyscallN(newDev.vtbl[40], uintptr(unsafe.Pointer(newDev)), uintptr(unsafe.Pointer(&newCtx)))
	if newCtx == nil {
		return nil, nil, false, errors.New("GetImmediateContext returned nil")
	}
	enableD3D11Multithread(newDev)
	newFactory2, tearingOK, err = queryDXGIFactory2AndTearing(newDev)
	if err != nil {
		comRelease(newCtx)
		return nil, nil, false, err
	}
	return newCtx, newFactory2, tearingOK, nil
}

func (p *windowsPresenter) tryEnsureSameDeviceLocked(srcTexPtr uintptr, surface media.DecodedSurface) bool {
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
		if p.devLocker == nil {
			if ret, ok := surface.(media.DXGIDeviceLockerRetainer); ok {
				p.devLocker, p.releaseDevLocker = ret.RetainDXGIDeviceLocker()
			}
		}
		return true
	}
	return p.rebindToDeviceLocked(texDev, surface) == nil
}

func (p *windowsPresenter) rebindToDeviceLocked(newDev *comObject, surface media.DecodedSurface) error {
	var newCtx, newFactory2 *comObject
	var tearingOK bool
	var err error
	// Phase 1: inspect newDev under its own shared MF DXGI device lock (if any),
	// then unlock BEFORE acquiring the previous device's lock so two DXGI device
	// locks are never held simultaneously (preventing AB-BA or shared-locker
	// self-deadlock).
	func() {
		unlockNew := lockSurfaceDXGIDevice(surface)
		defer unlockNew()
		newCtx, newFactory2, tearingOK, err = inspectRebindD3D11DeviceFn(newDev)
	}()
	if err != nil {
		return err
	}

	// Phase 2: serialize old swapchain and device-bound COM teardown under the
	// previous device's shared MF DXGI device lock before binding a new swapchain
	// to childHWND. Safe even though releaseDeviceResourcesLocked calls
	// clearDevLockerLocked, because mfDXGIDeviceGuard.lock holds its own guard
	// ref until unlockOld runs.
	func() {
		unlockOld := p.lockSharedDeviceLocked()
		defer unlockOld()
		p.releaseDeviceResourcesLocked()
	}()
	if p.waitableObj != 0 {
		_ = windows.CloseHandle(windows.Handle(p.waitableObj))
		p.waitableObj = 0
	}

	// Phase 3: bind the new swapchain on newDev under newDev's device lock,
	// releasing the device lock before any cross-thread childHWND style fallback.
	sc3, dcomp, scFlags, waitObj, usedTearing, err := p.createChildSwapChainLocked(
		newDev,
		newFactory2,
		max(p.bufW, 1),
		max(p.bufH, 1),
		tearingOK,
		func() func() { return lockSurfaceDXGIDevice(surface) },
		true,
		func() {
			comRelease(newFactory2)
			comRelease(newCtx)
		},
	)
	if err != nil {
		// Recover a fallback device + swapchain so CPU fallback presentation continues working.
		_ = p.initDefaultDeviceLocked()
		return err
	}

	p.device = newDev
	p.devCtx = newCtx
	if ret, ok := surface.(media.DXGIDeviceLockerRetainer); ok {
		p.devLocker, p.releaseDevLocker = ret.RetainDXGIDeviceLocker()
	}
	p.factory2 = newFactory2
	p.swapChain = sc3
	p.dcomp = dcomp
	p.swapFlags = scFlags
	p.waitableObj = waitObj
	p.tearingSupported = usedTearing
	p.initialized = true
	p.stats.VRREnabled = p.vrr && usedTearing
	return nil
}
