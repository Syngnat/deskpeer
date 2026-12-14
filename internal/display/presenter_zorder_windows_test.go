//go:build windows

package display

import (
	"errors"
	"runtime"
	"sync"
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
