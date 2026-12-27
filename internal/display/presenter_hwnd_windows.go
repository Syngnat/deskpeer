//go:build windows

package display

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winPoint struct {
	X, Y int32
}

type winMSG struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

var (
	winClassOnce         sync.Once
	winClassName         *uint16
	winClassErr          error
	presenterWndProcOnce sync.Once
	presenterWndProcCB   uintptr
)

func presenterChildWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmNcHitTest:
		if procGetWindowLongPtrW.Find() == nil {
			exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyleIndex())
			if exStyle&(wsExLayered|wsExTransparent) != 0 {
				return htTransparent
			}
		}
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func ensurePresenterWndProc() uintptr {
	presenterWndProcOnce.Do(func() {
		presenterWndProcCB = syscall.NewCallback(presenterChildWndProc)
	})
	if presenterWndProcCB != 0 {
		return presenterWndProcCB
	}
	return procDefWindowProcW.Addr()
}

func ensurePresenterWindowClass() (*uint16, error) {
	winClassOnce.Do(func() {
		name, err := windows.UTF16PtrFromString("DeskPeerDirectDisplayChild")
		if err != nil {
			winClassErr = err
			return
		}
		hInst, _, _ := procGetModuleHandleW.Call(0)
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   ensurePresenterWndProc(),
			HInstance:     hInst,
			LpszClassName: name,
		}
		atom, _, regErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom == 0 && regErr != windows.ERROR_CLASS_ALREADY_EXISTS {
			winClassErr = fmt.Errorf("%w: RegisterClassExW failed: %v", ErrPresenterUnavailable, regErr)
			return
		}
		winClassName = name
	})
	return winClassName, winClassErr
}

// childPresenterWindow owns a Win32 child HWND on a dedicated LockOSThread
// goroutine with an active GetMessageW/TranslateMessage/DispatchMessageW loop
// so cross-thread window messages never deadlock the host UI thread.
type childPresenterWindow struct {
	hwnd                uintptr
	hwndAtomic          atomic.Uintptr
	hostParent          uintptr
	x, y, w, h          int
	visible             bool
	threadID            uintptr
	layered             atomic.Bool
	noRedirectionBitmap atomic.Bool
	ops                 chan func()
	closing             chan struct{}
	exited              chan struct{}
	closeOnce           sync.Once
}

var recreateLegacyChildHWNDFn = recreateLegacyChildHWND

func recreateLegacyChildHWND(oldHWND, parent uintptr, x, y, w, h int, visible bool) uintptr {
	if parent == 0 && oldHWND != 0 && procGetParent.Find() == nil {
		parent, _, _ = procGetParent.Call(oldHWND)
	}
	if !visible && oldHWND != 0 && procGetWindowLongPtrW.Find() == nil {
		curStyle, _, _ := procGetWindowLongPtrW.Call(oldHWND, gwlStyleIndex())
		visible = curStyle&wsVisible != 0
	}
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	clsName, err := ensurePresenterWindowClass()
	if err != nil || parent == 0 {
		return 0
	}
	if oldHWND != 0 {
		_, _, _ = procShowWindow.Call(oldHWND, swHide)
		_, _, _ = procDestroyWindow.Call(oldHWND)
	}
	exStyle, style := childPresenterCreateStyles(false)
	if visible {
		style |= wsVisible
	}
	hInst, _, _ := procGetModuleHandleW.Call(0)
	newHWND, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(clsName)),
		0,
		style,
		uintptr(int32(x)), uintptr(int32(y)),
		uintptr(int32(w)), uintptr(int32(h)),
		parent,
		0,
		hInst,
		0,
	)
	if newHWND != 0 {
		_, _, _ = procSetWindowPos.Call(newHWND, hwndTop, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	}
	return newHWND
}

func gwlExStyleIndex() uintptr {
	idx := -20
	return uintptr(idx)
}

// childPresenterCreateStyles selects the Win32 window styles for childHWND.
// Under DirectComposition (Windows 8/10/11), WS_EX_LAYERED|WS_EX_TRANSPARENT|
// WS_EX_NOREDIRECTIONBITMAP without WS_DISABLED avoids allocating an opaque
// black GDI redirection surface and makes Win32's kernel hit-test skip
// childHWND cleanly even cross-thread so both mouse input AND
// WM_SETCURSOR(HTCLIENT) land directly on MyGoSurface (allowing ui.CursorNone
// and synced cursor shapes instead of WS_DISABLED forcing HTERROR -> IDC_ARROW).
// Legacy CreateSwapChainForHwnd fallback cannot bind to a WS_EX_LAYERED HWND,
// so it falls back to WS_DISABLED.
func childPresenterCreateStyles(useDirectComposition bool) (exStyle, style uintptr) {
	if useDirectComposition {
		return wsExNoNotify | wsExLayered | wsExTransparent | wsExNoRedirectionBitmap, wsChild | wsClipSiblings
	}
	return wsExNoNotify, wsChild | wsClipSiblings | wsDisabled
}

func resolvePresenterHostHWND(parent uintptr) uintptr {
	if parent == 0 {
		return 0
	}
	cls, err := windows.UTF16PtrFromString("MyGoSurface")
	if err != nil {
		return parent
	}
	// Attach the direct-display child HWND under MyGo's MyGoSurface child window
	// when present:
	// 1. DWM composites child Flip-model DXGI swapchains above their parent surface,
	//    preventing MyGoSurface from occluding the video with a black stage background.
	// 2. MyGo's title-bar caption buttons and top resize edge stay above MyGoSurface,
	//    so the video window can never cover window controls.
	// 3. Under DirectComposition, childHWND carries WS_EX_LAYERED|WS_EX_TRANSPARENT
	//    (and falls back to WS_DISABLED for legacy HWND swapchains), so Win32 routes
	//    all mouse/wheel input directly to its immediate parent (MyGoSurface),
	//    keeping pointer/click input and cursor shape updates working.
	if surfaceHWND, _, _ := procFindWindowExW.Call(parent, 0, uintptr(unsafe.Pointer(cls)), 0); surfaceHWND != 0 {
		return surfaceHWND
	}
	return parent
}

func gwlStyleIndex() uintptr {
	idx := -16
	return uintptr(idx)
}

func withClipChildrenStyle(style uintptr) (next uintptr, changed bool) {
	if style&wsClipChildren != 0 {
		return style, false
	}
	return style | wsClipChildren, true
}

// ensureHostClipsChildren adds WS_CLIPCHILDREN to the parent HWND hosting
// DeskPeerDirectDisplayChild (MyGoSurface omits WS_CLIPCHILDREN by default).
// Without it, Win32 paint/invalidation on MyGoSurface (triggered by keyboard
// input, cursor updates, or top-bar repaints) does not exclude childHWND's
// client rectangle from the parent's update/clip region.
func ensureHostClipsChildren(hostHWND uintptr) {
	if hostHWND == 0 || procGetWindowLongPtrW.Find() != nil || procSetWindowLongPtrW.Find() != nil {
		return
	}
	style, _, _ := procGetWindowLongPtrW.Call(hostHWND, gwlStyleIndex())
	next, changed := withClipChildrenStyle(style)
	if !changed {
		return
	}
	_, _, _ = procSetWindowLongPtrW.Call(hostHWND, gwlStyleIndex(), next)
}

func presenterSetPosParams() (hwndAfter, flags uintptr) {
	// Keep childHWND at HWND_TOP among siblings while staying non-activating and
	// cross-thread deadlock-safe.
	return hwndTop, swpNoActivate | swpAsyncWindowPos
}

func presenterSetVisibleParams(visible bool) (hwndAfter, flags uintptr) {
	if visible {
		return hwndTop, swpNoMove | swpNoSize | swpNoActivate | swpShowWindow | swpAsyncWindowPos
	}
	return 0, swpNoMove | swpNoSize | swpNoZOrder | swpNoActivate | swpHideWindow | swpAsyncWindowPos
}

func newChildPresenterWindow(parent uintptr, w, h int) (*childPresenterWindow, error) {
	if parent == 0 {
		return nil, fmt.Errorf("%w: nil parent HWND", ErrPresenterUnavailable)
	}
	isWin, _, _ := procIsWindow.Call(parent)
	if isWin == 0 {
		return nil, fmt.Errorf("%w: invalid parent HWND", ErrPresenterUnavailable)
	}
	hostParent := resolvePresenterHostHWND(parent)
	ensureHostClipsChildren(hostParent)
	clsName, err := ensurePresenterWindowClass()
	if err != nil {
		return nil, err
	}

	cw := &childPresenterWindow{
		ops:     make(chan func(), 16),
		closing: make(chan struct{}),
		exited:  make(chan struct{}),
	}
	type initRes struct {
		hwnd     uintptr
		threadID uintptr
		layered  bool
		noRedir  bool
		err      error
	}
	ready := make(chan initRes, 1)
	wantDComp := directCompositionAvailable()

	go func() {
		// Keep this goroutine permanently bound to its Win32 GUI OS thread;
		// when the message loop exits, returning while locked lets the Go
		// runtime terminate the OS thread cleanly.
		runtime.LockOSThread()
		defer close(cw.exited)

		tid, _, _ := procGetCurrentThreadId.Call()
		hInst, _, _ := procGetModuleHandleW.Call(0)
		// Omit WS_VISIBLE so the child surface starts hidden by default.
		var hwnd uintptr
		var cErr error
		layered := false
		noRedir := false
		if wantDComp {
			exStyle, style := childPresenterCreateStyles(true)
			hwnd, _, cErr = procCreateWindowExW.Call(
				exStyle,
				uintptr(unsafe.Pointer(clsName)),
				0,
				style,
				0, 0, uintptr(w), uintptr(h),
				hostParent,
				0,
				hInst,
				0,
			)
			if hwnd != 0 {
				// Best-effort attribute initialization matching MyGo's topEdge /
				// captionBar windows: on WS_EX_NOREDIRECTIONBITMAP windows, do not
				// tear down the HWND if SetLayeredWindowAttributes returns 0.
				_, _, _ = procSetLayeredWindowAttributes.Call(hwnd, 0, 255, lwaAlpha)
				layered = true
				noRedir = true
			} else {
				// Older Windows kernels without WS_EX_NOREDIRECTIONBITMAP: retry
				// layered click-through without that extended style bit.
				hwnd, _, cErr = procCreateWindowExW.Call(
					exStyle &^ wsExNoRedirectionBitmap,
					uintptr(unsafe.Pointer(clsName)),
					0,
					style,
					0, 0, uintptr(w), uintptr(h),
					hostParent,
					0,
					hInst,
					0,
				)
				if hwnd != 0 {
					if ok, _, _ := procSetLayeredWindowAttributes.Call(hwnd, 0, 255, lwaAlpha); ok != 0 {
						layered = true
					} else {
						_, _, _ = procDestroyWindow.Call(hwnd)
						hwnd = 0
					}
				}
			}
		}
		if hwnd == 0 {
			exStyle, style := childPresenterCreateStyles(false)
			hwnd, _, cErr = procCreateWindowExW.Call(
				exStyle,
				uintptr(unsafe.Pointer(clsName)),
				0,
				style,
				0, 0, uintptr(w), uintptr(h),
				hostParent,
				0,
				hInst,
				0,
			)
		}
		if hwnd == 0 {
			ready <- initRes{err: fmt.Errorf("%w: CreateWindowExW failed: %v", ErrPresenterUnavailable, cErr)}
			return
		}
		ready <- initRes{hwnd: hwnd, threadID: tid, layered: layered, noRedir: noRedir}

		var msg winMSG
		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			if uintptr(msg.Message) == wmAppDispatch {
				cw.drainOps()
				continue
			}
			_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
		cw.drainOps()
	}()

	res := <-ready
	if res.err != nil {
		<-cw.exited
		return nil, res.err
	}
	cw.hwnd = res.hwnd
	cw.hwndAtomic.Store(res.hwnd)
	cw.hostParent = hostParent
	cw.w = w
	cw.h = h
	cw.threadID = res.threadID
	cw.layered.Store(res.layered)
	cw.noRedirectionBitmap.Store(res.noRedir)
	return cw, nil
}

// EnsureLegacyFallbackStyle switches a layered DirectComposition child HWND back
// to non-layered WS_DISABLED before falling back to CreateSwapChainForHwnd
// (DXGI rejects Flip-model CreateSwapChainForHwnd on WS_EX_LAYERED HWNDs).
// Because WS_EX_NOREDIRECTIONBITMAP is immutable after CreateWindowExW on
// Windows, when cw carries WS_EX_NOREDIRECTIONBITMAP this destroys and recreates
// the child HWND on the same message-loop thread without WS_EX_NOREDIRECTIONBITMAP
// or WS_EX_LAYERED (preserving parent, bounds, and visibility) and returns the
// active HWND so callers update windowsPresenter.childHWND before swapchain creation.
func (cw *childPresenterWindow) EnsureLegacyFallbackStyle() uintptr {
	if cw == nil {
		return 0
	}
	wasNoRedir := cw.noRedirectionBitmap.Load()
	if !cw.layered.Load() && !wasNoRedir {
		return cw.hwndAtomic.Load()
	}
	nextHWND := cw.hwndAtomic.Load()
	ran := false
	cw.dispatchSync(func() {
		ran = true
		if cw.hwnd == 0 {
			nextHWND = 0
			return
		}
		if cw.noRedirectionBitmap.Load() {
			newHWND := recreateLegacyChildHWNDFn(cw.hwnd, cw.hostParent, cw.x, cw.y, cw.w, cw.h, cw.visible)
			cw.hwnd = newHWND
			cw.hwndAtomic.Store(newHWND)
			cw.layered.Store(false)
			cw.noRedirectionBitmap.Store(false)
			if newHWND == 0 {
				cw.visible = false
			}
			nextHWND = newHWND
			return
		}
		exStyle, style := childPresenterCreateStyles(false)
		if cw.visible {
			style |= wsVisible
		}
		if procSetWindowLongPtrW.Find() == nil {
			_, _, _ = procSetWindowLongPtrW.Call(cw.hwnd, gwlExStyleIndex(), exStyle)
			_, _, _ = procSetWindowLongPtrW.Call(cw.hwnd, gwlStyleIndex(), style)
		}
		_, _, _ = procSetWindowPos.Call(cw.hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
		cw.layered.Store(false)
		nextHWND = cw.hwnd
	})
	if !wasNoRedir {
		cw.layered.Store(false)
	} else if !ran {
		return 0
	}
	return nextHWND
}

func (cw *childPresenterWindow) drainOps() {
	for {
		select {
		case fn := <-cw.ops:
			if fn != nil {
				fn()
			}
		default:
			return
		}
	}
}

func (cw *childPresenterWindow) wakeThread() bool {
	if hwnd := cw.hwndAtomic.Load(); hwnd != 0 {
		ok, _, _ := procPostMessageW.Call(hwnd, wmAppDispatch, 0, 0)
		if ok != 0 {
			return true
		}
	}
	if cw.threadID != 0 {
		ok, _, _ := procPostThreadMessageW.Call(cw.threadID, wmAppDispatch, 0, 0)
		return ok != 0
	}
	return false
}

func (cw *childPresenterWindow) dispatchSync(fn func()) {
	if cw == nil {
		return
	}
	done := make(chan struct{})
	wrapped := func() {
		defer close(done)
		fn()
	}
	select {
	case <-cw.closing:
		return
	case <-cw.exited:
		return
	case cw.ops <- wrapped:
	}
	if cw.threadID != 0 && !cw.wakeThread() {
		// Thread already gone or invalid; don't block forever.
		select {
		case <-done:
		case <-cw.exited:
		default:
		}
		return
	}
	select {
	case <-done:
	case <-cw.exited:
	}
}

func (cw *childPresenterWindow) SetPos(x, y, w, h int) {
	hwndAfter, flags := presenterSetPosParams()
	cw.dispatchSync(func() {
		cw.x, cw.y, cw.w, cw.h = x, y, w, h
		if cw.hwnd != 0 {
			_, _, _ = procSetWindowPos.Call(
				cw.hwnd, hwndAfter,
				uintptr(int32(x)), uintptr(int32(y)),
				uintptr(int32(w)), uintptr(int32(h)),
				flags,
			)
		}
	})
}

func (cw *childPresenterWindow) SetVisible(visible bool) {
	hwndAfter, flags := presenterSetVisibleParams(visible)
	cw.dispatchSync(func() {
		cw.visible = visible
		if cw.hwnd != 0 {
			_, _, _ = procSetWindowPos.Call(
				cw.hwnd, hwndAfter,
				0, 0, 0, 0,
				flags,
			)
		}
	})
}

func (cw *childPresenterWindow) Close() {
	if cw == nil {
		return
	}
	cw.closeOnce.Do(func() {
		close(cw.closing)
		select {
		case cw.ops <- func() {
			if cw.hwnd != 0 {
				_, _, _ = procShowWindow.Call(cw.hwnd, swHide)
				_, _, _ = procDestroyWindow.Call(cw.hwnd)
				cw.hwnd = 0
				cw.hwndAtomic.Store(0)
			}
			_, _, _ = procPostQuitMessage.Call(0)
		}:
			if !cw.wakeThread() && cw.threadID != 0 {
				_, _, _ = procPostThreadMessageW.Call(cw.threadID, wmQuit, 0, 0)
			}
		case <-cw.exited:
			return
		}
		<-cw.exited
	})
}
