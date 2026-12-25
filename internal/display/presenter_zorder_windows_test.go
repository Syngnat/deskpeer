//go:build windows

package display

import (
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
	"syngnat.top/deskpeer/internal/media"
)

func TestWindowsPresenterZOrderSetPosAndSetVisibleParams(t *testing.T) {
	posAfter, posFlags := presenterSetPosParams()
	if posAfter != hwndTop {
		t.Fatalf("SetPos hwndAfter = %v, want HWND_TOP (%v)", posAfter, hwndTop)
	}
	if posFlags&swpNoZOrder != 0 {
		t.Fatalf("SetPos flags 0x%x must not include SWP_NOZORDER", posFlags)
	}
	if posFlags&swpNoActivate == 0 || posFlags&swpAsyncWindowPos == 0 {
		t.Fatalf("SetPos flags 0x%x must include SWP_NOACTIVATE | SWP_ASYNCWINDOWPOS", posFlags)
	}

	showAfter, showFlags := presenterSetVisibleParams(true)
	if showAfter != hwndTop {
		t.Fatalf("SetVisible(true) hwndAfter = %v, want HWND_TOP (%v)", showAfter, hwndTop)
	}
	if showFlags&swpNoZOrder != 0 {
		t.Fatalf("SetVisible(true) flags 0x%x must not include SWP_NOZORDER", showFlags)
	}
	wantShow := swpNoMove | swpNoSize | swpNoActivate | swpShowWindow | swpAsyncWindowPos
	if showFlags != wantShow {
		t.Fatalf("SetVisible(true) flags = 0x%x, want 0x%x", showFlags, wantShow)
	}

	_, hideFlags := presenterSetVisibleParams(false)
	if hideFlags&swpHideWindow == 0 || hideFlags&swpShowWindow != 0 {
		t.Fatalf("SetVisible(false) flags = 0x%x, want SWP_HIDEWINDOW without SWP_SHOWWINDOW", hideFlags)
	}
	if hideFlags&swpNoZOrder == 0 || hideFlags&swpAsyncWindowPos == 0 {
		t.Fatalf("SetVisible(false) flags = 0x%x, want SWP_NOZORDER | SWP_ASYNCWINDOWPOS", hideFlags)
	}
}

func TestResolvePresenterHostHWNDPrefersMyGoSurfaceChild(t *testing.T) {
	if got := resolvePresenterHostHWND(0); got != 0 {
		t.Fatalf("resolvePresenterHostHWND(0) = %v, want 0", got)
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	parentCls, err := windows.UTF16PtrFromString("DeskPeerTestParentHost")
	if err != nil {
		t.Fatal(err)
	}
	surfaceCls, err := windows.UTF16PtrFromString("MyGoSurface")
	if err != nil {
		t.Fatal(err)
	}
	register := func(cls *uint16) {
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   procDefWindowProcW.Addr(),
			HInstance:     hInst,
			LpszClassName: cls,
		}
		_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	}
	register(parentCls)
	register(surfaceCls)

	parentHWND, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(parentCls)), 0,
		0, 0, 0, 320, 240, 0, 0, hInst, 0,
	)
	if parentHWND == 0 {
		t.Skip("headless Windows environment cannot create Win32 HWND")
	}
	defer procDestroyWindow.Call(parentHWND)

	// Without a MyGoSurface child, fall back to the parent HWND itself.
	if got := resolvePresenterHostHWND(parentHWND); got != parentHWND {
		t.Fatalf("resolvePresenterHostHWND without MyGoSurface = 0x%x, want parent 0x%x", got, parentHWND)
	}

	surfaceHWND, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(surfaceCls)), 0,
		wsChild|wsClipSiblings, 0, 0, 320, 240, parentHWND, 0, hInst, 0,
	)
	if surfaceHWND == 0 {
		t.Fatal("failed to create mock MyGoSurface child window")
	}
	defer procDestroyWindow.Call(surfaceHWND)

	if got := resolvePresenterHostHWND(parentHWND); got != surfaceHWND {
		t.Fatalf("resolvePresenterHostHWND with MyGoSurface = 0x%x, want surface 0x%x", got, surfaceHWND)
	}

	// MyGoSurface is created without WS_CLIPCHILDREN; ensureHostClipsChildren
	// must add the bit cleanly and stay idempotent on repeated calls.
	if next, changed := withClipChildrenStyle(wsChild | wsClipSiblings); !changed || next&wsClipChildren == 0 {
		t.Fatalf("withClipChildrenStyle(without bit) = (0x%x, %v), want WS_CLIPCHILDREN added", next, changed)
	}
	if next, changed := withClipChildrenStyle(wsChild | wsClipSiblings | wsClipChildren); changed || next&wsClipChildren == 0 {
		t.Fatalf("withClipChildrenStyle(with bit) = (0x%x, %v), want unchanged", next, changed)
	}
	ensureHostClipsChildren(surfaceHWND)
	styleAfter, _, _ := procGetWindowLongPtrW.Call(surfaceHWND, gwlStyleIndex())
	if styleAfter&wsClipChildren == 0 {
		t.Fatalf("MyGoSurface style after ensureHostClipsChildren = 0x%x, want WS_CLIPCHILDREN (0x%x) set", styleAfter, wsClipChildren)
	}
}

func TestWindowsPresentSyncParamsNeverDoubleWaitVSync(t *testing.T) {
	if si, flags := windowsPresentSyncParams(true, true); si != 0 || flags != dxgiPresentAllowTearing {
		t.Fatalf("VRR tearing params = (%d, 0x%x), want (0, 0x%x)", si, flags, dxgiPresentAllowTearing)
	}
	if si, flags := windowsPresentSyncParams(true, false); si != 0 || flags != 0 {
		t.Fatalf("non-tearing VRR params = (%d, 0x%x), want (0, 0) to avoid serial double-VSync stall", si, flags)
	}
	if si, flags := windowsPresentSyncParams(false, false); si != 0 || flags != 0 {
		t.Fatalf("standard params = (%d, 0x%x), want (0, 0)", si, flags)
	}
}

func TestUploadTextureBindFlagsKeepRenderTargetForVideoProcessorInput(t *testing.T) {
	cases := []struct {
		name    string
		fmtCode uint32
		want    []uint32
	}{
		{"BGRA", dxgiFormatBGRA8UNorm, []uint32{0x28, 0x20, 0}},
		{"NV12", dxgiFormatNV12, []uint32{0x28, 0x20, 0}},
		{"AYUV", dxgiFormatAYUV, []uint32{0x20, 0}},
	}
	for _, tc := range cases {
		got := d3d11UploadTextureBindFlagsOrder(tc.fmtCode)
		if len(got) != len(tc.want) {
			t.Fatalf("%s BindFlags order = %v, want %v", tc.name, got, tc.want)
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Fatalf("%s BindFlags order = %v, want %v", tc.name, got, tc.want)
			}
		}
		if got[0]&d3d11BindRenderTarget == 0 {
			t.Fatalf("%s first BindFlags 0x%x must include D3D11_BIND_RENDER_TARGET (required by CreateVideoProcessorInputView)", tc.name, got[0])
		}
	}
}

var (
	fakeCOMHooksMu    sync.Mutex
	fakeCOMAddRefMap  = map[uintptr]func(){}
	fakeCOMReleaseMap = map[uintptr]func(){}
	fakeCOMCBOnce     sync.Once
	fakeCOMAddRefCB   uintptr
	fakeCOMReleaseCB  uintptr
)

func initFakeCOMCallbacks() (addRefCB, releaseCB uintptr) {
	fakeCOMCBOnce.Do(func() {
		fakeCOMAddRefCB = syscall.NewCallback(func(this uintptr) uintptr {
			fakeCOMHooksMu.Lock()
			fn := fakeCOMAddRefMap[this]
			fakeCOMHooksMu.Unlock()
			if fn != nil {
				fn()
			}
			return 1
		})
		fakeCOMReleaseCB = syscall.NewCallback(func(this uintptr) uintptr {
			fakeCOMHooksMu.Lock()
			fn := fakeCOMReleaseMap[this]
			fakeCOMHooksMu.Unlock()
			if fn != nil {
				fn()
			}
			return 0
		})
	})
	return fakeCOMAddRefCB, fakeCOMReleaseCB
}

func newFakeTestCOMObject(t *testing.T, onAddRef, onRelease func()) *comObject {
	t.Helper()
	addRefCB, releaseCB := initFakeCOMCallbacks()
	vtbl := new([128]uintptr)
	vtbl[1] = addRefCB
	vtbl[2] = releaseCB
	obj := &comObject{vtbl: vtbl}
	addr := uintptr(unsafe.Pointer(obj))
	fakeCOMHooksMu.Lock()
	if onAddRef != nil {
		fakeCOMAddRefMap[addr] = onAddRef
	}
	if onRelease != nil {
		fakeCOMReleaseMap[addr] = onRelease
	}
	fakeCOMHooksMu.Unlock()
	t.Cleanup(func() {
		fakeCOMHooksMu.Lock()
		delete(fakeCOMAddRefMap, addr)
		delete(fakeCOMReleaseMap, addr)
		fakeCOMHooksMu.Unlock()
		runtime.KeepAlive(obj)
		runtime.KeepAlive(vtbl)
	})
	return obj
}

type fakeCloseDXGIDeviceLocker struct {
	mu       sync.Mutex // non-reentrant mutex catching self-deadlocks
	evMu     *sync.Mutex
	events   *[]string
	label    string
	locked   *bool
	other    *bool
	overlap  *bool
	lockFail bool
}

func (f *fakeCloseDXGIDeviceLocker) LockDXGIDevice() (func(), bool) {
	evName := "lock"
	unlockName := "unlock"
	if f.label != "" {
		evName = "lock:" + f.label
		unlockName = "unlock:" + f.label
	}
	if f.lockFail {
		f.record(evName)
		return nil, false
	}
	f.mu.Lock()
	f.evMu.Lock()
	if f.locked != nil {
		*f.locked = true
	}
	if f.other != nil && *f.other && f.overlap != nil {
		*f.overlap = true
	}
	*f.events = append(*f.events, evName)
	f.evMu.Unlock()
	return func() {
		f.evMu.Lock()
		*f.events = append(*f.events, unlockName)
		if f.locked != nil {
			*f.locked = false
		}
		f.evMu.Unlock()
		f.mu.Unlock()
	}, true
}

func (f *fakeCloseDXGIDeviceLocker) record(ev string) {
	f.evMu.Lock()
	*f.events = append(*f.events, ev)
	f.evMu.Unlock()
}

type fakeLockableDecodedSurface struct {
	fakeDecodedSurface
	locker   media.DXGIDeviceLocker
	retained media.DXGIDeviceLocker
	onRel    func()
}

func (s *fakeLockableDecodedSurface) LockDXGIDevice() (func(), bool) {
	if s.locker == nil {
		return nil, false
	}
	return s.locker.LockDXGIDevice()
}

func (s *fakeLockableDecodedSurface) RetainDXGIDeviceLocker() (media.DXGIDeviceLocker, func()) {
	ret := s.retained
	if ret == nil {
		ret = s.locker
	}
	return ret, s.onRel
}

func assertEventSliceEqual(t *testing.T, label string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s events = %v, want %v", label, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s event[%d] = %q, want %q (all=%v)", label, i, got[i], want[i], got)
		}
	}
}

func TestWindowsPresenterCloseLocksSharedDevice(t *testing.T) {
	t.Run("serializes COM release under shared device lock before childWin.Close and is idempotent", func(t *testing.T) {
		var evMu sync.Mutex
		var events []string
		var locked bool
		recordUnderLock := func(name string, wantLocked bool) {
			evMu.Lock()
			defer evMu.Unlock()
			if locked != wantLocked {
				t.Errorf("%s observed locked=%v, want %v", name, locked, wantLocked)
			}
			events = append(events, name)
		}

		// Stub childPresenterWindow: closing wakes the waiter, verifies the DXGI
		// lock has already been released, and closes exited without Win32 calls.
		cw := &childPresenterWindow{
			ops:     make(chan func()),
			closing: make(chan struct{}),
			exited:  make(chan struct{}),
		}
		go func() {
			<-cw.closing
			recordUnderLock("childWinClose", false)
			close(cw.exited)
		}()

		p := &windowsPresenter{
			initialized: true,
			visible:     true,
			childWin:    cw,
			childHWND:   1,
			shader: d3d11ShaderPipeline{
				vs: newFakeTestCOMObject(t, nil, func() { recordUnderLock("release:shader.vs", true) }),
			},
			vproc:     newFakeTestCOMObject(t, nil, func() { recordUnderLock("release:vproc", true) }),
			swapChain: newFakeTestCOMObject(t, nil, func() { recordUnderLock("release:swapChain", true) }),
			devCtx:    newFakeTestCOMObject(t, nil, func() { recordUnderLock("release:devCtx", true) }),
			device:    newFakeTestCOMObject(t, nil, func() { recordUnderLock("release:device", true) }),
			devLocker: &fakeCloseDXGIDeviceLocker{
				evMu:   &evMu,
				events: &events,
				locked: &locked,
			},
			releaseDevLocker: func() {
				recordUnderLock("releaseLocker", true)
			},
		}
		if err := p.Close(); err != nil {
			t.Fatalf("first Close() error = %v", err)
		}
		want := []string{
			"lock",
			"release:shader.vs",
			"release:vproc",
			"release:swapChain",
			"release:devCtx",
			"release:device",
			"releaseLocker",
			"unlock",
			"childWinClose",
		}
		evMu.Lock()
		got := append([]string(nil), events...)
		evMu.Unlock()
		assertEventSliceEqual(t, "Close()", got, want)
		if !p.closed || p.visible || p.initialized || p.shader.vs != nil || p.vproc != nil ||
			p.swapChain != nil || p.devCtx != nil || p.device != nil || p.devLocker != nil ||
			p.releaseDevLocker != nil || p.childWin != nil || p.childHWND != 0 {
			t.Fatalf("post-Close state not fully cleared: closed=%v visible=%v init=%v childWin=%v locker=%v",
				p.closed, p.visible, p.initialized, p.childWin != nil, p.devLocker != nil)
		}
		if err := p.Close(); err != nil {
			t.Fatalf("second Close() error = %v", err)
		}
		evMu.Lock()
		gotAfterSecond := append([]string(nil), events...)
		evMu.Unlock()
		assertEventSliceEqual(t, "second Close()", gotAfterSecond, want)
	})

	t.Run("handles failed device lock and nil locker cleanly", func(t *testing.T) {
		var evMu sync.Mutex
		var events []string
		pFail := &windowsPresenter{
			initialized: true,
			device: newFakeTestCOMObject(t, nil, func() {
				evMu.Lock()
				events = append(events, "release:device")
				evMu.Unlock()
			}),
			devLocker: &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, lockFail: true},
			releaseDevLocker: func() {
				evMu.Lock()
				events = append(events, "releaseLocker")
				evMu.Unlock()
			},
		}
		if err := pFail.Close(); err != nil {
			t.Fatalf("Close() with failed lock error = %v", err)
		}
		assertEventSliceEqual(t, "Close() failed lock", events, []string{"lock", "release:device", "releaseLocker"})

		pNil := &windowsPresenter{}
		if err := pNil.Close(); err != nil {
			t.Fatalf("Close() on uninitialized presenter error = %v", err)
		}
	})
}

func TestWindowsPresenterRebindLocksOldAndNewDevicesSeparately(t *testing.T) {
	origCreateDev := createPresenterD3D11DeviceFn
	origInspect := inspectRebindD3D11DeviceFn
	origCreateSC := createSwapChainForChildHWNDFn
	t.Cleanup(func() {
		createPresenterD3D11DeviceFn = origCreateDev
		inspectRebindD3D11DeviceFn = origInspect
		createSwapChainForChildHWNDFn = origCreateSC
	})
	createPresenterD3D11DeviceFn = func() (*comObject, *comObject, error) {
		return nil, nil, errors.New("mocked fallback device unavailable in unit test")
	}

	t.Run("distinct old and new device locks never overlap", func(t *testing.T) {
		var evMu sync.Mutex
		var events []string
		var oldLocked, newLocked, overlap bool
		record := func(ev string, wantOld, wantNew bool) {
			evMu.Lock()
			defer evMu.Unlock()
			if oldLocked != wantOld || newLocked != wantNew {
				t.Errorf("%s observed (oldLocked=%v, newLocked=%v), want (%v, %v)", ev, oldLocked, newLocked, wantOld, wantNew)
			}
			events = append(events, ev)
		}

		oldLocker := &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, label: "old", locked: &oldLocked, other: &newLocked, overlap: &overlap}
		newLocker := &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, label: "new", locked: &newLocked, other: &oldLocked, overlap: &overlap}
		retainedNew := &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, label: "retainedNew"}

		newDev := newFakeTestCOMObject(t, func() { record("addRef:newDev", false, true) }, nil)
		newCtx := newFakeTestCOMObject(t, nil, func() { record("release:newCtx", false, true) })
		newFactory := newFakeTestCOMObject(t, nil, func() { record("release:newFactory", false, true) })
		newSC := newFakeTestCOMObject(t, nil, nil)

		inspectRebindD3D11DeviceFn = func(dev *comObject) (*comObject, *comObject, bool, error) {
			record("inspectNew", false, true)
			return newCtx, newFactory, false, nil
		}
		createSwapChainForChildHWNDFn = func(dev, factory *comObject, hwnd uintptr, w, h int, _ bool) (*comObject, uint32, uintptr, bool, error) {
			record("createSwapChain", false, true)
			return newSC, 0, 0, false, nil
		}

		p := &windowsPresenter{
			initialized: true,
			childHWND:   1,
			bufW:        1920,
			bufH:        1080,
			shader: d3d11ShaderPipeline{
				vs: newFakeTestCOMObject(t, nil, func() { record("release:oldShader", true, false) }),
			},
			swapChain:        newFakeTestCOMObject(t, nil, func() { record("release:oldSwapChain", true, false) }),
			device:           newFakeTestCOMObject(t, nil, func() { record("release:oldDevice", true, false) }),
			devLocker:        oldLocker,
			releaseDevLocker: func() { record("releaseOldLocker", true, false) },
		}
		surf := &fakeLockableDecodedSurface{
			fakeDecodedSurface: fakeDecodedSurface{w: 1920, h: 1080},
			locker:             newLocker,
			retained:           retainedNew,
		}

		if err := p.rebindToDeviceLocked(newDev, surf); err != nil {
			t.Fatalf("rebindToDeviceLocked() error = %v", err)
		}
		if overlap {
			t.Fatal("old and new DXGI device locks were held simultaneously")
		}
		want := []string{
			"lock:new", "inspectNew", "unlock:new",
			"lock:old", "release:oldShader", "release:oldSwapChain", "release:oldDevice", "releaseOldLocker", "unlock:old",
			"lock:new", "createSwapChain", "addRef:newDev", "unlock:new",
		}
		assertEventSliceEqual(t, "rebind distinct lockers", events, want)
		if !p.initialized || p.device != newDev || p.devCtx != newCtx || p.swapChain != newSC || p.devLocker != retainedNew {
			t.Fatalf("post-rebind presenter state mismatch: init=%v devMatch=%v scMatch=%v lockerMatch=%v",
				p.initialized, p.device == newDev, p.swapChain == newSC, p.devLocker == retainedNew)
		}
	})

	t.Run("same non-reentrant locker for old and new does not self-deadlock", func(t *testing.T) {
		var evMu sync.Mutex
		var events []string
		sharedLocker := &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, label: "shared"}
		newDev := newFakeTestCOMObject(t, nil, nil)
		newCtx := newFakeTestCOMObject(t, nil, nil)
		newFactory := newFakeTestCOMObject(t, nil, nil)
		newSC := newFakeTestCOMObject(t, nil, nil)

		inspectRebindD3D11DeviceFn = func(*comObject) (*comObject, *comObject, bool, error) {
			return newCtx, newFactory, false, nil
		}
		createSwapChainForChildHWNDFn = func(*comObject, *comObject, uintptr, int, int, bool) (*comObject, uint32, uintptr, bool, error) {
			return newSC, 0, 0, false, nil
		}

		p := &windowsPresenter{
			initialized:      true,
			childHWND:        1,
			bufW:             640,
			bufH:             360,
			device:           newFakeTestCOMObject(t, nil, nil),
			devLocker:        sharedLocker,
			releaseDevLocker: func() {},
		}
		surf := &fakeLockableDecodedSurface{
			fakeDecodedSurface: fakeDecodedSurface{w: 640, h: 360},
			locker:             sharedLocker,
		}
		if err := p.rebindToDeviceLocked(newDev, surf); err != nil {
			t.Fatalf("rebindToDeviceLocked with shared non-reentrant locker error = %v", err)
		}
	})

	t.Run("inspect failure preserves old device and swapchain failure cleans up under locks", func(t *testing.T) {
		var evMu sync.Mutex
		var events []string
		var oldLocked, newLocked, overlap bool
		oldLocker := &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, label: "old", locked: &oldLocked, other: &newLocked, overlap: &overlap}
		newLocker := &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, label: "new", locked: &newLocked, other: &oldLocked, overlap: &overlap}

		oldDev := newFakeTestCOMObject(t, nil, func() {
			evMu.Lock()
			events = append(events, "release:oldDev")
			evMu.Unlock()
		})
		inspectRebindD3D11DeviceFn = func(*comObject) (*comObject, *comObject, bool, error) {
			return nil, nil, false, errors.New("inspect failed")
		}
		p := &windowsPresenter{
			initialized: true,
			childHWND:   1,
			device:      oldDev,
			devLocker:   oldLocker,
			releaseDevLocker: func() {
				evMu.Lock()
				events = append(events, "releaseOldLocker")
				evMu.Unlock()
			},
		}
		surf := &fakeLockableDecodedSurface{locker: newLocker}
		if err := p.rebindToDeviceLocked(newFakeTestCOMObject(t, nil, nil), surf); err == nil {
			t.Fatal("expected inspect error")
		}
		if !p.initialized || p.device != oldDev || p.devLocker != oldLocker {
			t.Fatal("inspect failure must leave existing device and devLocker untouched")
		}
		assertEventSliceEqual(t, "inspect fail", events, []string{"lock:new", "unlock:new"})

		// Phase 3 swapchain failure releases newFactory/newCtx under newLocker and oldDev under oldLocker.
		events = nil
		newCtx := newFakeTestCOMObject(t, nil, func() {
			evMu.Lock()
			if !newLocked || oldLocked {
				t.Errorf("release:newCtx expected newLocked=true oldLocked=false, got (%v,%v)", newLocked, oldLocked)
			}
			events = append(events, "release:newCtx")
			evMu.Unlock()
		})
		newFactory := newFakeTestCOMObject(t, nil, func() {
			evMu.Lock()
			if !newLocked || oldLocked {
				t.Errorf("release:newFactory expected newLocked=true oldLocked=false, got (%v,%v)", newLocked, oldLocked)
			}
			events = append(events, "release:newFactory")
			evMu.Unlock()
		})
		inspectRebindD3D11DeviceFn = func(*comObject) (*comObject, *comObject, bool, error) {
			return newCtx, newFactory, false, nil
		}
		createSwapChainForChildHWNDFn = func(*comObject, *comObject, uintptr, int, int, bool) (*comObject, uint32, uintptr, bool, error) {
			return nil, 0, 0, false, errors.New("swapchain failed")
		}
		if err := p.rebindToDeviceLocked(newFakeTestCOMObject(t, nil, nil), surf); err == nil {
			t.Fatal("expected swapchain creation error")
		}
		if overlap {
			t.Fatal("old and new DXGI device locks overlapped during failure path")
		}
		assertEventSliceEqual(t, "swapchain fail", events, []string{
			"lock:new", "unlock:new",
			"lock:old", "release:oldDev", "releaseOldLocker", "unlock:old",
			"lock:new", "release:newFactory", "release:newCtx", "unlock:new",
		})
	})
}

func TestChildPresenterCreateStylesSelectsClickThroughLayeredForDComp(t *testing.T) {
	exDComp, stDComp := childPresenterCreateStyles(true)
	wantEx := wsExLayered | wsExTransparent | wsExNoRedirectionBitmap
	if exDComp&wantEx != wantEx {
		t.Fatalf("DirectComposition exStyle = 0x%x, want WS_EX_LAYERED|WS_EX_TRANSPARENT|WS_EX_NOREDIRECTIONBITMAP", exDComp)
	}
	if stDComp&wsDisabled != 0 {
		t.Fatalf("DirectComposition style = 0x%x must omit WS_DISABLED so WM_SETCURSOR delivers HTCLIENT", stDComp)
	}
	if stDComp&(wsChild|wsClipSiblings) != (wsChild | wsClipSiblings) {
		t.Fatalf("DirectComposition style = 0x%x, want WS_CHILD|WS_CLIPSIBLINGS", stDComp)
	}

	exLegacy, stLegacy := childPresenterCreateStyles(false)
	if exLegacy&(wsExLayered|wsExNoRedirectionBitmap) != 0 {
		t.Fatalf("legacy CreateSwapChainForHwnd fallback exStyle = 0x%x must omit WS_EX_LAYERED and WS_EX_NOREDIRECTIONBITMAP", exLegacy)
	}
	if stLegacy&wsDisabled == 0 {
		t.Fatalf("legacy CreateSwapChainForHwnd fallback style = 0x%x must include WS_DISABLED", stLegacy)
	}
}

func TestWindowsPresenterDirectCompositionTeardownAndFallback(t *testing.T) {
	origDComp := createDirectCompositionSwapChainFn
	origHWND := createSwapChainForChildHWNDFn
	t.Cleanup(func() {
		createDirectCompositionSwapChainFn = origDComp
		createSwapChainForChildHWNDFn = origHWND
	})

	t.Run("DirectComposition release runs under device lock before swapChain", func(t *testing.T) {
		var evMu sync.Mutex
		var events []string
		var locked bool
		rec := func(name string) {
			evMu.Lock()
			if !locked {
				t.Errorf("%s called outside DXGI device lock", name)
			}
			events = append(events, name)
			evMu.Unlock()
		}
		dcomp := &dcompChildSurface{
			visual: newFakeTestCOMObject(t, nil, func() { rec("release:dcompVisual") }),
			target: newFakeTestCOMObject(t, nil, func() { rec("release:dcompTarget") }),
			dev:    newFakeTestCOMObject(t, nil, func() { rec("release:dcompDev") }),
		}
		p := &windowsPresenter{
			initialized: true,
			dcomp:       dcomp,
			swapChain:   newFakeTestCOMObject(t, nil, func() { rec("release:swapChain") }),
			device:      newFakeTestCOMObject(t, nil, func() { rec("release:device") }),
			devLocker:   &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, locked: &locked},
		}
		if err := p.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		assertEventSliceEqual(t, "dcomp Close", events, []string{
			"lock",
			"release:dcompVisual",
			"release:dcompTarget",
			"release:dcompDev",
			"release:swapChain",
			"release:device",
			"unlock",
		})
		if p.dcomp != nil {
			t.Fatal("expected p.dcomp to be cleared on Close")
		}
	})

	t.Run("failed DirectComposition switches childWin out of layered mode before HWND fallback", func(t *testing.T) {
		exited := make(chan struct{})
		close(exited)
		cw := &childPresenterWindow{closing: make(chan struct{}), exited: exited}
		cw.layered.Store(true)
		p := &windowsPresenter{childWin: cw, childHWND: 1}
		fallbackSC := newFakeTestCOMObject(t, nil, nil)
		sawNonLayered := false
		createDirectCompositionSwapChainFn = func(*comObject, *comObject, uintptr, int, int) (*comObject, *dcompChildSurface, uint32, error) {
			return nil, nil, 0, errors.New("dcomp unavailable")
		}
		createSwapChainForChildHWNDFn = func(*comObject, *comObject, uintptr, int, int, bool) (*comObject, uint32, uintptr, bool, error) {
			sawNonLayered = !cw.layered.Load()
			return fallbackSC, 0, 0, false, nil
		}
		sc3, dcomp, _, _, _, err := p.createChildSwapChainLocked(newFakeTestCOMObject(t, nil, nil), newFakeTestCOMObject(t, nil, nil), 1920, 1080, false, nil, false, nil)
		if err != nil {
			t.Fatalf("createChildSwapChainLocked fallback error = %v", err)
		}
		if sc3 != fallbackSC || dcomp != nil || !sawNonLayered {
			t.Fatalf("fallback state mismatch: scMatch=%v dcompNil=%v sawNonLayered=%v", sc3 == fallbackSC, dcomp == nil, sawNonLayered)
		}
	})

	t.Run("rebind DirectComposition fallback releases device lock before EnsureLegacyFallbackStyle", func(t *testing.T) {
		origInspect := inspectRebindD3D11DeviceFn
		t.Cleanup(func() { inspectRebindD3D11DeviceFn = origInspect })

		var evMu sync.Mutex
		var events []string
		var oldLocked, newLocked bool
		record := func(ev string, wantOld, wantNew bool) {
			evMu.Lock()
			defer evMu.Unlock()
			if oldLocked != wantOld || newLocked != wantNew {
				t.Errorf("%s observed (oldLocked=%v, newLocked=%v), want (%v, %v)", ev, oldLocked, newLocked, wantOld, wantNew)
			}
			events = append(events, ev)
		}

		ops := make(chan func())
		exited := make(chan struct{})
		cw := &childPresenterWindow{ops: ops, closing: make(chan struct{}), exited: exited}
		cw.layered.Store(true)
		go func() {
			defer close(exited)
			for fn := range ops {
				record("ensureLegacyFallback", false, false)
				fn()
			}
		}()
		t.Cleanup(func() {
			close(ops)
			<-exited
		})

		oldLocker := &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, label: "old", locked: &oldLocked}
		newLocker := &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, label: "new", locked: &newLocked}
		newDev := newFakeTestCOMObject(t, func() { record("addRef:newDev", false, true) }, nil)
		newCtx := newFakeTestCOMObject(t, nil, nil)
		newFactory := newFakeTestCOMObject(t, nil, nil)
		fallbackSC := newFakeTestCOMObject(t, nil, nil)

		inspectRebindD3D11DeviceFn = func(*comObject) (*comObject, *comObject, bool, error) {
			record("inspectNew", false, true)
			return newCtx, newFactory, false, nil
		}
		createDirectCompositionSwapChainFn = func(*comObject, *comObject, uintptr, int, int) (*comObject, *dcompChildSurface, uint32, error) {
			record("dcompFail", false, true)
			return nil, nil, 0, errors.New("dcomp unavailable on rebind")
		}
		createSwapChainForChildHWNDFn = func(*comObject, *comObject, uintptr, int, int, bool) (*comObject, uint32, uintptr, bool, error) {
			record("hwndFallback", false, true)
			if cw.layered.Load() {
				t.Error("expected childWin layered cleared before HWND fallback")
			}
			return fallbackSC, 0, 0, false, nil
		}

		p := &windowsPresenter{
			initialized:      true,
			childWin:         cw,
			childHWND:        1,
			bufW:             1920,
			bufH:             1080,
			device:           newFakeTestCOMObject(t, nil, func() { record("release:oldDevice", true, false) }),
			devLocker:        oldLocker,
			releaseDevLocker: func() { record("releaseOldLocker", true, false) },
		}
		surf := &fakeLockableDecodedSurface{
			fakeDecodedSurface: fakeDecodedSurface{w: 1920, h: 1080},
			locker:             newLocker,
		}
		if err := p.rebindToDeviceLocked(newDev, surf); err != nil {
			t.Fatalf("rebindToDeviceLocked() error = %v", err)
		}
		assertEventSliceEqual(t, "rebind dcomp fallback", events, []string{
			"lock:new", "inspectNew", "unlock:new",
			"lock:old", "release:oldDevice", "releaseOldLocker", "unlock:old",
			"lock:new", "dcompFail", "unlock:new",
			"ensureLegacyFallback",
			"lock:new", "hwndFallback", "addRef:newDev", "unlock:new",
		})
		if p.swapChain != fallbackSC || p.dcomp != nil {
			t.Fatalf("post-fallback presenter state mismatch: scMatch=%v dcompNil=%v", p.swapChain == fallbackSC, p.dcomp == nil)
		}
	})
}

func TestDCompChildSurfaceDeferredCommit(t *testing.T) {
	var commits int
	vtbl := new([128]uintptr)
	vtbl[3] = syscall.NewCallback(func(this uintptr) uintptr {
		commits++
		return 0 // S_OK
	})
	dev := &comObject{vtbl: vtbl}
	defer runtime.KeepAlive(dev)
	defer runtime.KeepAlive(vtbl)

	d := &dcompChildSurface{dev: dev}
	if err := d.commitIfNeeded(); err != nil || commits != 0 {
		t.Fatalf("commitIfNeeded when clean = (%v, commits=%d), want (nil, 0)", err, commits)
	}
	d.markNeedsCommit()
	if err := d.commitIfNeeded(); err != nil || commits != 1 {
		t.Fatalf("commitIfNeeded after markNeedsCommit = (%v, commits=%d), want (nil, 1)", err, commits)
	}
	if err := d.commitIfNeeded(); err != nil || commits != 1 {
		t.Fatalf("second commitIfNeeded = (%v, commits=%d), want (nil, 1)", err, commits)
	}
}

func TestWindowsPresenterLegacyFallbackUpdatesChildHWNDBeforeSwapChain(t *testing.T) {
	origDComp := createDirectCompositionSwapChainFn
	origHWND := createSwapChainForChildHWNDFn
	origRecreate := recreateLegacyChildHWNDFn
	t.Cleanup(func() {
		createDirectCompositionSwapChainFn = origDComp
		createSwapChainForChildHWNDFn = origHWND
		recreateLegacyChildHWNDFn = origRecreate
	})

	startFakeWindowLoop := func(t *testing.T, initialHWND uintptr) *childPresenterWindow {
		t.Helper()
		ops := make(chan func())
		exited := make(chan struct{})
		cw := &childPresenterWindow{
			hwnd:       initialHWND,
			hostParent: 0xAA00,
			x:          12,
			y:          24,
			w:          640,
			h:          360,
			visible:    true,
			ops:        ops,
			closing:    make(chan struct{}),
			exited:     exited,
		}
		cw.hwndAtomic.Store(initialHWND)
		cw.layered.Store(true)
		cw.noRedirectionBitmap.Store(true)
		go func() {
			defer close(exited)
			for fn := range ops {
				fn()
			}
		}()
		t.Cleanup(func() {
			close(ops)
			<-exited
		})
		return cw
	}

	t.Run("recreates WS_EX_NOREDIRECTIONBITMAP HWND and updates childHWND before CreateSwapChainForHwnd", func(t *testing.T) {
		const oldHWND uintptr = 0x1001
		const newHWND uintptr = 0x2002
		cw := startFakeWindowLoop(t, oldHWND)
		p := &windowsPresenter{childWin: cw, childHWND: oldHWND}
		fallbackSC := newFakeTestCOMObject(t, nil, nil)

		var gotOld, gotParent uintptr
		var gotX, gotY, gotW, gotH int
		var gotVisible bool
		var sawHWND uintptr
		recreateLegacyChildHWNDFn = func(old, parent uintptr, x, y, w, h int, visible bool) uintptr {
			gotOld, gotParent, gotX, gotY, gotW, gotH, gotVisible = old, parent, x, y, w, h, visible
			return newHWND
		}
		createDirectCompositionSwapChainFn = func(*comObject, *comObject, uintptr, int, int) (*comObject, *dcompChildSurface, uint32, error) {
			return nil, nil, 0, errors.New("dcomp unavailable")
		}
		createSwapChainForChildHWNDFn = func(_ *comObject, _ *comObject, hwnd uintptr, _, _ int, _ bool) (*comObject, uint32, uintptr, bool, error) {
			sawHWND = hwnd
			if p.childHWND != newHWND {
				t.Errorf("p.childHWND during CreateSwapChainForHwnd = 0x%x, want 0x%x", p.childHWND, newHWND)
			}
			return fallbackSC, 0, 0, false, nil
		}

		sc3, dcomp, _, _, _, err := p.createChildSwapChainLocked(newFakeTestCOMObject(t, nil, nil), newFakeTestCOMObject(t, nil, nil), 640, 360, false, nil, false, nil)
		if err != nil {
			t.Fatalf("createChildSwapChainLocked error = %v", err)
		}
		if gotOld != oldHWND || gotParent != 0xAA00 || gotX != 12 || gotY != 24 || gotW != 640 || gotH != 360 || !gotVisible {
			t.Fatalf("recreate args = (old=0x%x parent=0x%x rect=%d,%d %dx%d vis=%v), want (0x%x 0xAA00 12,24 640x360 true)",
				gotOld, gotParent, gotX, gotY, gotW, gotH, gotVisible, oldHWND)
		}
		if sc3 != fallbackSC || dcomp != nil || sawHWND != newHWND || p.childHWND != newHWND {
			t.Fatalf("post-fallback mismatch: scMatch=%v dcompNil=%v sawHWND=0x%x p.childHWND=0x%x",
				sc3 == fallbackSC, dcomp == nil, sawHWND, p.childHWND)
		}
		if cw.layered.Load() || cw.noRedirectionBitmap.Load() {
			t.Fatalf("expected layered and noRedirectionBitmap cleared, got layered=%v noRedir=%v",
				cw.layered.Load(), cw.noRedirectionBitmap.Load())
		}
	})

	t.Run("recreation failure clears childHWND and invokes onFailLocked without calling CreateSwapChainForHwnd", func(t *testing.T) {
		const oldHWND uintptr = 0x3003
		cw := startFakeWindowLoop(t, oldHWND)
		p := &windowsPresenter{childWin: cw, childHWND: oldHWND}

		recreateLegacyChildHWNDFn = func(uintptr, uintptr, int, int, int, int, bool) uintptr {
			return 0
		}
		createDirectCompositionSwapChainFn = func(*comObject, *comObject, uintptr, int, int) (*comObject, *dcompChildSurface, uint32, error) {
			return nil, nil, 0, errors.New("dcomp unavailable")
		}
		calledCreateSC := false
		createSwapChainForChildHWNDFn = func(*comObject, *comObject, uintptr, int, int, bool) (*comObject, uint32, uintptr, bool, error) {
			calledCreateSC = true
			return nil, 0, 0, false, errors.New("should not be called")
		}
		calledOnFail := false
		_, _, _, _, _, err := p.createChildSwapChainLocked(newFakeTestCOMObject(t, nil, nil), newFakeTestCOMObject(t, nil, nil), 640, 360, false, nil, false, func() {
			calledOnFail = true
		})
		if !errors.Is(err, ErrPresenterUnavailable) {
			t.Fatalf("error = %v, want ErrPresenterUnavailable", err)
		}
		if calledCreateSC || !calledOnFail || p.childHWND != 0 {
			t.Fatalf("failure state = (calledCreateSC=%v calledOnFail=%v childHWND=0x%x), want (false, true, 0)",
				calledCreateSC, calledOnFail, p.childHWND)
		}
	})

	t.Run("closing childWin with WS_EX_NOREDIRECTIONBITMAP returns 0 instead of stale HWND", func(t *testing.T) {
		const oldHWND uintptr = 0x4004
		cw := startFakeWindowLoop(t, oldHWND)
		close(cw.closing)
		p := &windowsPresenter{childWin: cw, childHWND: oldHWND}

		createDirectCompositionSwapChainFn = func(*comObject, *comObject, uintptr, int, int) (*comObject, *dcompChildSurface, uint32, error) {
			return nil, nil, 0, errors.New("dcomp unavailable")
		}
		calledCreateSC := false
		createSwapChainForChildHWNDFn = func(*comObject, *comObject, uintptr, int, int, bool) (*comObject, uint32, uintptr, bool, error) {
			calledCreateSC = true
			return nil, 0, 0, false, errors.New("should not be called with stale WS_EX_NOREDIRECTIONBITMAP HWND")
		}
		calledOnFail := false
		_, _, _, _, _, err := p.createChildSwapChainLocked(newFakeTestCOMObject(t, nil, nil), newFakeTestCOMObject(t, nil, nil), 640, 360, false, nil, false, func() {
			calledOnFail = true
		})
		if !errors.Is(err, ErrPresenterUnavailable) {
			t.Fatalf("error = %v, want ErrPresenterUnavailable", err)
		}
		if calledCreateSC || !calledOnFail || p.childHWND != 0 {
			t.Fatalf("closing state = (calledCreateSC=%v calledOnFail=%v childHWND=0x%x), want (false, true, 0)",
				calledCreateSC, calledOnFail, p.childHWND)
		}
	})
}

func TestChildPresenterWindowEnsureLegacyFallbackRecreatesNoRedirectionBitmapHWND(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	parentCls, err := windows.UTF16PtrFromString("DeskPeerTestLegacyFallbackParent")
	if err != nil {
		t.Fatal(err)
	}
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   procDefWindowProcW.Addr(),
		HInstance:     hInst,
		LpszClassName: parentCls,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	parentHWND, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(parentCls)), 0,
		0, 0, 0, 400, 300, 0, 0, hInst, 0,
	)
	if parentHWND == 0 {
		t.Skip("headless Windows environment cannot create Win32 HWND")
	}
	defer procDestroyWindow.Call(parentHWND)

	cw, err := newChildPresenterWindow(parentHWND, 320, 200)
	if err != nil {
		t.Fatalf("newChildPresenterWindow: %v", err)
	}
	defer cw.Close()
	if !cw.noRedirectionBitmap.Load() {
		t.Skip("OS/kernel did not create child HWND with WS_EX_NOREDIRECTIONBITMAP")
	}

	cw.SetPos(12, 24, 200, 150)
	cw.SetVisible(true)

	oldHWND := cw.hwnd
	oldEx, _, _ := procGetWindowLongPtrW.Call(oldHWND, gwlExStyleIndex())
	if oldEx&wsExNoRedirectionBitmap == 0 {
		t.Fatalf("oldHWND exStyle = 0x%x, expected WS_EX_NOREDIRECTIONBITMAP set", oldEx)
	}
	getThreadID := modUser32.NewProc("GetWindowThreadProcessId")
	getWindowRect := modUser32.NewProc("GetWindowRect")
	screenToClient := modUser32.NewProc("ScreenToClient")
	type winRect struct{ Left, Top, Right, Bottom int32 }
	oldTID, _, _ := getThreadID.Call(oldHWND, 0)

	newHWND := cw.EnsureLegacyFallbackStyle()
	if newHWND == 0 || newHWND == oldHWND {
		t.Fatalf("EnsureLegacyFallbackStyle() = 0x%x (old=0x%x), want distinct non-zero HWND", newHWND, oldHWND)
	}
	if newTID, _, _ := getThreadID.Call(newHWND, 0); newTID != oldTID || newTID != cw.threadID {
		t.Fatalf("newHWND threadID = %d, want same message-loop thread %d (cw.threadID=%d)", newTID, oldTID, cw.threadID)
	}
	if alive, _, _ := procIsWindow.Call(oldHWND); alive != 0 {
		t.Fatalf("oldHWND 0x%x is still valid after recreation", oldHWND)
	}
	if alive, _, _ := procIsWindow.Call(newHWND); alive == 0 {
		t.Fatalf("newHWND 0x%x is not a valid window", newHWND)
	}
	newEx, _, _ := procGetWindowLongPtrW.Call(newHWND, gwlExStyleIndex())
	if newEx&(wsExNoRedirectionBitmap|wsExLayered) != 0 {
		t.Fatalf("newHWND exStyle = 0x%x must omit WS_EX_NOREDIRECTIONBITMAP and WS_EX_LAYERED", newEx)
	}
	newStyle, _, _ := procGetWindowLongPtrW.Call(newHWND, gwlStyleIndex())
	if newStyle&wsDisabled == 0 || newStyle&wsVisible == 0 {
		t.Fatalf("newHWND style = 0x%x must preserve WS_VISIBLE and set WS_DISABLED", newStyle)
	}
	if gotParent, _, _ := procGetParent.Call(newHWND); gotParent != parentHWND {
		t.Fatalf("newHWND parent = 0x%x, want 0x%x", gotParent, parentHWND)
	}
	var rc winRect
	if ok, _, _ := getWindowRect.Call(newHWND, uintptr(unsafe.Pointer(&rc))); ok != 0 {
		tl := winPoint{X: rc.Left, Y: rc.Top}
		br := winPoint{X: rc.Right, Y: rc.Bottom}
		_, _, _ = screenToClient.Call(parentHWND, uintptr(unsafe.Pointer(&tl)))
		_, _, _ = screenToClient.Call(parentHWND, uintptr(unsafe.Pointer(&br)))
		if tl.X != 12 || tl.Y != 24 || br.X-tl.X != 200 || br.Y-tl.Y != 150 {
			t.Fatalf("newHWND bounds = (%d,%d %dx%d), want (12,24 200x150)", tl.X, tl.Y, br.X-tl.X, br.Y-tl.Y)
		}
	}
	if cw.layered.Load() || cw.noRedirectionBitmap.Load() {
		t.Fatalf("expected layered=false and noRedirectionBitmap=false after recreation")
	}
	if again := cw.EnsureLegacyFallbackStyle(); again != newHWND {
		t.Fatalf("idempotent second EnsureLegacyFallbackStyle() = 0x%x, want 0x%x", again, newHWND)
	}
}

func TestDCompChildSurfaceSetContentVisibleAtomicToggle(t *testing.T) {
	var events []string
	var lastContent uintptr
	var commitErr uintptr

	visVtbl := new([128]uintptr)
	visVtbl[15] = syscall.NewCallback(func(this, content uintptr) uintptr {
		lastContent = content
		if content == 0 {
			events = append(events, "SetContent(nil)")
		} else {
			events = append(events, "SetContent(sc)")
		}
		return 0 // S_OK
	})
	devVtbl := new([128]uintptr)
	devVtbl[3] = syscall.NewCallback(func(this uintptr) uintptr {
		events = append(events, "Commit")
		return commitErr
	})
	vis := &comObject{vtbl: visVtbl}
	dev := &comObject{vtbl: devVtbl}
	sc := &comObject{vtbl: new([128]uintptr)}
	defer runtime.KeepAlive(vis)
	defer runtime.KeepAlive(visVtbl)
	defer runtime.KeepAlive(dev)
	defer runtime.KeepAlive(devVtbl)
	defer runtime.KeepAlive(sc)

	d := &dcompChildSurface{dev: dev, visual: vis}

	// Hide when already detached is a no-op.
	if err := d.setContentVisible(nil, false); err != nil {
		t.Fatalf("initial hide error = %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("initial hide events = %v, want none", events)
	}

	// Show attaches swapChain and commits atomically.
	if err := d.setContentVisible(sc, true); err != nil {
		t.Fatalf("show error = %v", err)
	}
	if !d.contentAttached || d.needsCommit || lastContent != uintptr(unsafe.Pointer(sc)) {
		t.Fatalf("post-show state: attached=%v needsCommit=%v content=0x%x", d.contentAttached, d.needsCommit, lastContent)
	}
	assertEventSliceEqual(t, "show", events, []string{"SetContent(sc)", "Commit"})

	// Repeated show when already attached and clean is a no-op.
	if err := d.setContentVisible(sc, true); err != nil {
		t.Fatalf("repeat show error = %v", err)
	}
	assertEventSliceEqual(t, "repeat show", events, []string{"SetContent(sc)", "Commit"})

	// Hide detaches visual content and commits atomically.
	if err := d.setContentVisible(nil, false); err != nil {
		t.Fatalf("hide error = %v", err)
	}
	if d.contentAttached || d.needsCommit || lastContent != 0 {
		t.Fatalf("post-hide state: attached=%v needsCommit=%v content=0x%x", d.contentAttached, d.needsCommit, lastContent)
	}
	assertEventSliceEqual(t, "hide", events, []string{"SetContent(sc)", "Commit", "SetContent(nil)", "Commit"})

	// Failed Commit during hide must leave needsCommit=true so a retry commits cleanly.
	if err := d.setContentVisible(sc, true); err != nil {
		t.Fatalf("re-show error = %v", err)
	}
	commitErr = 0x80004005 // E_FAIL
	if err := d.setContentVisible(nil, false); err == nil {
		t.Fatal("expected hide Commit failure")
	}
	if d.contentAttached || !d.needsCommit {
		t.Fatalf("failed hide Commit must keep needsCommit=true: attached=%v needsCommit=%v", d.contentAttached, d.needsCommit)
	}
	commitErr = 0
	if err := d.setContentVisible(nil, false); err != nil {
		t.Fatalf("retry hide after Commit failure error = %v", err)
	}
	if d.contentAttached || d.needsCommit {
		t.Fatalf("post-retry hide state: attached=%v needsCommit=%v, want (false, false)", d.contentAttached, d.needsCommit)
	}
}

func TestWindowsPresenterDCompVisibilityTogglesVisualWithoutHideWindowAndDefersResizeSetPos(t *testing.T) {
	t.Run("SetVisible uses DComp SetContent+Commit without SWP_HIDEWINDOW and shows childWin once", func(t *testing.T) {
		var evMu sync.Mutex
		var events []string
		var locked bool
		rec := func(name string, wantLocked bool) {
			evMu.Lock()
			if locked != wantLocked {
				t.Errorf("%s observed locked=%v, want %v", name, locked, wantLocked)
			}
			events = append(events, name)
			evMu.Unlock()
		}

		var childOps atomic.Int32
		opDone := make(chan struct{}, 8)
		ops := make(chan func())
		exited := make(chan struct{})
		cw := &childPresenterWindow{ops: ops, closing: make(chan struct{}), exited: exited}
		cw.noRedirectionBitmap.Store(true)
		go func() {
			defer close(exited)
			for fn := range ops {
				fn()
				childOps.Add(1)
				opDone <- struct{}{}
			}
		}()
		t.Cleanup(func() {
			close(ops)
			<-exited
		})

		ctxVtbl := new([128]uintptr)
		ctxVtbl[111] = syscall.NewCallback(func(this uintptr) uintptr {
			rec("devCtx.Flush", true)
			return 0
		})
		visVtbl := new([128]uintptr)
		visVtbl[15] = syscall.NewCallback(func(this, content uintptr) uintptr {
			if content == 0 {
				rec("SetContent(nil)", true)
			} else {
				rec("SetContent(sc)", true)
			}
			return 0
		})
		devVtbl := new([128]uintptr)
		devVtbl[3] = syscall.NewCallback(func(this uintptr) uintptr {
			rec("DComp.Commit", true)
			return 0
		})
		devCtx := &comObject{vtbl: ctxVtbl}
		vis := &comObject{vtbl: visVtbl}
		dcompDev := &comObject{vtbl: devVtbl}
		sc := &comObject{vtbl: new([128]uintptr)}
		defer runtime.KeepAlive(ctxVtbl)
		defer runtime.KeepAlive(visVtbl)
		defer runtime.KeepAlive(devVtbl)
		defer runtime.KeepAlive(devCtx)
		defer runtime.KeepAlive(vis)
		defer runtime.KeepAlive(dcompDev)
		defer runtime.KeepAlive(sc)

		p := &windowsPresenter{
			initialized: true,
			childWin:    cw,
			devCtx:      devCtx,
			swapChain:   sc,
			dcomp:       &dcompChildSurface{dev: dcompDev, visual: vis},
			devLocker:   &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, locked: &locked},
		}

		// First show: reveals HWND once (while content is NULL), then flushes and attaches swapChain.
		p.SetVisible(true)
		<-opDone
		if got := childOps.Load(); got != 1 || !p.childShownOnce {
			t.Fatalf("first show childWin ops=%d childShownOnce=%v, want (1, true)", got, p.childShownOnce)
		}

		// Hide: detaches DComp content atomically with ZERO childWin SetWindowPos(SWP_HIDEWINDOW).
		p.SetVisible(false)
		if got := childOps.Load(); got != 1 {
			t.Fatalf("hide invoked childWin ops=%d (expected 1; must not call SWP_HIDEWINDOW under DComp)", got)
		}

		// Second show: re-attaches DComp content atomically with ZERO additional childWin ops.
		p.SetVisible(true)
		if got := childOps.Load(); got != 1 {
			t.Fatalf("second show invoked childWin ops=%d (expected 1; HWND already shown)", got)
		}

		evMu.Lock()
		gotEvents := append([]string(nil), events...)
		evMu.Unlock()
		assertEventSliceEqual(t, "DComp visibility sequence", gotEvents, []string{
			"lock", "devCtx.Flush", "SetContent(sc)", "DComp.Commit", "unlock",
			"lock", "SetContent(nil)", "DComp.Commit", "unlock",
			"lock", "devCtx.Flush", "SetContent(sc)", "DComp.Commit", "unlock",
		})
	})

	t.Run("SetViewport while visible defers SetPos until Present completes ResizeBuffers+Present+Flush+Commit", func(t *testing.T) {
		var evMu sync.Mutex
		var events []string
		var locked bool
		rec := func(name string, wantLocked bool) {
			evMu.Lock()
			if locked != wantLocked {
				t.Errorf("%s observed locked=%v, want %v", name, locked, wantLocked)
			}
			events = append(events, name)
			evMu.Unlock()
		}

		var childOps atomic.Int32
		opDone := make(chan struct{}, 8)
		ops := make(chan func())
		exited := make(chan struct{})
		cw := &childPresenterWindow{ops: ops, closing: make(chan struct{}), exited: exited}
		cw.noRedirectionBitmap.Store(true)
		go func() {
			defer close(exited)
			for fn := range ops {
				fn()
				childOps.Add(1)
				opDone <- struct{}{}
			}
		}()
		t.Cleanup(func() {
			close(ops)
			<-exited
		})

		ctxVtbl := new([128]uintptr)
		ctxVtbl[111] = syscall.NewCallback(func(this uintptr) uintptr {
			rec("devCtx.Flush", true)
			return 0
		})
		scVtbl := new([128]uintptr)
		scVtbl[8] = syscall.NewCallback(func(this, syncInterval, flags uintptr) uintptr {
			rec("SwapChain.Present", true)
			return 0
		})
		scVtbl[13] = syscall.NewCallback(func(this, bufCount, w, h, format, flags uintptr) uintptr {
			rec("SwapChain.ResizeBuffers", true)
			return 0
		})
		devVtbl := new([128]uintptr)
		devVtbl[3] = syscall.NewCallback(func(this uintptr) uintptr {
			rec("DComp.Commit", true)
			return 0
		})
		devCtx := &comObject{vtbl: ctxVtbl}
		sc := &comObject{vtbl: scVtbl}
		dcompDev := &comObject{vtbl: devVtbl}
		dev := &comObject{vtbl: new([128]uintptr)}
		defer runtime.KeepAlive(ctxVtbl)
		defer runtime.KeepAlive(scVtbl)
		defer runtime.KeepAlive(devVtbl)
		defer runtime.KeepAlive(devCtx)
		defer runtime.KeepAlive(sc)
		defer runtime.KeepAlive(dcompDev)
		defer runtime.KeepAlive(dev)

		p := &windowsPresenter{
			initialized: true,
			visible:     true,
			bufW:        1280,
			bufH:        760,
			vp:          ViewportState{X: 0, Y: 40, W: 1280, H: 760},
			childWin:    cw,
			device:      dev,
			devCtx:      devCtx,
			swapChain:   sc,
			dcomp:       &dcompChildSurface{dev: dcompDev, contentAttached: true},
			devLocker:   &fakeCloseDXGIDeviceLocker{evMu: &evMu, events: &events, locked: &locked},
		}

		if err := p.SetViewport(0, 40, 912, 760, ScaleModeFit, 0, 0); err != nil {
			t.Fatalf("SetViewport error = %v", err)
		}
		if !p.pendingPos || p.pendingW != 912 || p.pendingH != 760 {
			t.Fatalf("expected deferred pendingPos=(912x760), got pendingPos=%v (%dx%d)", p.pendingPos, p.pendingW, p.pendingH)
		}
		// A pure-move SetViewport before Present must keep deferring SetPos with updated coordinates.
		if err := p.SetViewport(16, 48, 912, 760, ScaleModeFit, 0, 0); err != nil {
			t.Fatalf("pure-move SetViewport error = %v", err)
		}
		if !p.pendingPos || p.pendingX != 16 || p.pendingY != 48 {
			t.Fatalf("pure-move before Present lost deferred pendingPos: pendingPos=%v (%d,%d)", p.pendingPos, p.pendingX, p.pendingY)
		}
		if got := childOps.Load(); got != 0 {
			t.Fatalf("SetViewport called childWin.SetPos eagerly (%d times) before Present filled resized buffers", got)
		}
		if !p.dcomp.needsCommit {
			t.Fatal("expected dcomp.needsCommit=true after ResizeBuffers")
		}

		// Present fills the resized buffer, flushes GPU commands, and commits DComp;
		// then flushPendingPosLocked moves childWin outside the shared DXGI device lock.
		p.mu.Lock()
		func() {
			unlockDev := p.lockSharedDeviceLocked()
			defer unlockDev()
			if err := p.presentSwapChainLocked(); err != nil {
				t.Fatalf("presentSwapChainLocked error = %v", err)
			}
		}()
		p.flushPendingPosLocked()
		p.mu.Unlock()
		<-opDone

		if p.pendingPos || childOps.Load() != 1 {
			t.Fatalf("post-flush state: pendingPos=%v childOps=%d, want (false, 1)", p.pendingPos, childOps.Load())
		}
		if cw.x != 16 || cw.y != 48 || cw.w != 912 || cw.h != 760 {
			t.Fatalf("childWin resized bounds = (%d,%d %dx%d), want (16,48 912x760)", cw.x, cw.y, cw.w, cw.h)
		}
		evMu.Lock()
		gotEvents := append([]string(nil), events...)
		evMu.Unlock()
		assertEventSliceEqual(t, "deferred SetPos resize sequence", gotEvents, []string{
			"lock", "devCtx.Flush", "SwapChain.ResizeBuffers", "unlock",
			"lock", "SwapChain.Present", "devCtx.Flush", "DComp.Commit", "unlock",
		})
	})
}
