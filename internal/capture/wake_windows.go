//go:build windows

package capture

import (
	"context"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	winESContinuous      uintptr = 0x80000000
	winESSystemRequired  uintptr = 0x00000001
	winESDisplayRequired uintptr = 0x00000002

	winInputMouse      uint32 = 0
	winMouseEventMove  uint32 = 0x0001
	winHoldAwakePeriod        = 30 * time.Second

	wakeRDWInvalidate     uintptr = 0x0001
	wakeRDWNoErase        uintptr = 0x0020
	wakeWSPopup           uintptr = 0x80000000
	wakeWSDisabled        uintptr = 0x08000000
	wakeWSExTopMost       uintptr = 0x00000008
	wakeWSExTransparent   uintptr = 0x00000020
	wakeWSExToolWindow    uintptr = 0x00000080
	wakeWSExLayered       uintptr = 0x00080000
	wakeWSExNoActivate    uintptr = 0x08000000
	wakeLWAAlpha          uintptr = 0x00000002
	wakeSWShowNoActivate  uintptr = 4
)

var (
	wakeKernel32DLL               = windows.NewLazySystemDLL("kernel32.dll")
	procSetThreadExecutionState   = wakeKernel32DLL.NewProc("SetThreadExecutionState")
	procWakeSendInput             = dxgiUser32DLL.NewProc("SendInput")
	procWakeGetForegroundWindow   = dxgiUser32DLL.NewProc("GetForegroundWindow")
	procWakeGetShellWindow        = dxgiUser32DLL.NewProc("GetShellWindow")
	procWakeRedrawWindow          = dxgiUser32DLL.NewProc("RedrawWindow")
	procWakeCreateWindowExW       = dxgiUser32DLL.NewProc("CreateWindowExW")
	procWakeSetLayeredWindowAttrs = dxgiUser32DLL.NewProc("SetLayeredWindowAttributes")
	procWakeShowWindow            = dxgiUser32DLL.NewProc("ShowWindow")
	procWakeDestroyWindow         = dxgiUser32DLL.NewProc("DestroyWindow")
)

type wakeRect struct {
	left   int32
	top    int32
	right  int32
	bottom int32
}

type winMouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type winInputEvent struct {
	inputType uint32
	_         uint32
	mi        winMouseInput
}

// wakeDisplayPlatform wakes a powered-off Windows monitor (熄屏) and nudges
// DWM on a static LockApp / Winlogon desktop so DXGI Desktop Duplication
// receives a fresh present immediately.
func wakeDisplayPlatform() bool {
	if err := procSetThreadExecutionState.Find(); err == nil {
		_, _, _ = procSetThreadExecutionState.Call(winESDisplayRequired | winESSystemRequired)
	}
	done := make(chan bool, 1)
	go func() {
		runtime.LockOSThread()
		desktopAttached := false
		taintedGUIThread := false
		defer func() {
			if !desktopAttached && !taintedGUIThread {
				runtime.UnlockOSThread()
			}
		}()

		origDesk, _, _ := procDXGIGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
		hDesk, _, _ := procDXGIOpenInputDesktop.Call(0, 0, uintptr(windows.MAXIMUM_ALLOWED))
		if hDesk != 0 {
			if ok, _, _ := procDXGISetThreadDesktop.Call(hDesk); ok != 0 {
				desktopAttached = true
				defer func() {
					if origDesk != 0 && origDesk != hDesk {
						_, _, _ = procDXGISetThreadDesktop.Call(origDesk)
					}
					if ok, _, _ := procDXGICloseDesktop.Call(hDesk); ok == 0 {
						go closeDeferredDXGIDesktop(hDesk)
					}
				}()
			} else {
				_, _, _ = procDXGICloseDesktop.Call(hDesk)
			}
		}

		sent := sendWakeMouseNudge()
		nudged, createdHWND := nudgeDWMPresent()
		if createdHWND {
			taintedGUIThread = true
		}
		done <- sent || nudged
	}()

	select {
	case ok := <-done:
		return ok || procSetThreadExecutionState.Find() == nil
	case <-time.After(250 * time.Millisecond):
		return true
	}
}

func sendWakeMouseNudge() bool {
	if err := procWakeSendInput.Find(); err != nil {
		return false
	}
	ev := winInputEvent{
		inputType: winInputMouse,
		mi: winMouseInput{
			dx:      1,
			dy:      0,
			dwFlags: winMouseEventMove,
		},
	}
	r1, _, _ := procWakeSendInput.Call(1, uintptr(unsafe.Pointer(&ev)), unsafe.Sizeof(ev))
	time.Sleep(15 * time.Millisecond)
	ev.mi.dx = -1
	r2, _, _ := procWakeSendInput.Call(1, uintptr(unsafe.Pointer(&ev)), unsafe.Sizeof(ev))
	return r1 != 0 || r2 != 0
}

// nudgeDWMPresent forces a genuine DWM desktop composition present
// (LastPresentTime != 0) on a static screen where a hardware-cursor mouse move
// only updates LastMouseUpdateTime. Uses non-blocking 1x1 RedrawWindow plus an
// invisible 1x1 alpha=1 click-through layered STATIC pixel destroyed before the
// worker thread restores its desktop.
func nudgeDWMPresent() (nudged bool, createdHWND bool) {
	rc := wakeRect{left: 0, top: 0, right: 1, bottom: 1}
	if procWakeRedrawWindow.Find() == nil {
		if procWakeGetForegroundWindow.Find() == nil {
			if fg, _, _ := procWakeGetForegroundWindow.Call(); fg != 0 {
				if ok, _, _ := procWakeRedrawWindow.Call(fg, uintptr(unsafe.Pointer(&rc)), 0, wakeRDWInvalidate|wakeRDWNoErase); ok != 0 {
					nudged = true
				}
			}
		}
		if procWakeGetShellWindow.Find() == nil {
			if shell, _, _ := procWakeGetShellWindow.Call(); shell != 0 {
				if ok, _, _ := procWakeRedrawWindow.Call(shell, uintptr(unsafe.Pointer(&rc)), 0, wakeRDWInvalidate|wakeRDWNoErase); ok != 0 {
					nudged = true
				}
			}
		}
	}
	if procWakeCreateWindowExW.Find() != nil || procWakeSetLayeredWindowAttrs.Find() != nil ||
		procWakeShowWindow.Find() != nil || procWakeDestroyWindow.Find() != nil {
		return nudged, false
	}
	cls, err := windows.UTF16PtrFromString("STATIC")
	if err != nil {
		return nudged, false
	}
	title, err := windows.UTF16PtrFromString("")
	if err != nil {
		return nudged, false
	}
	exStyle := wakeWSExTopMost | wakeWSExTransparent | wakeWSExToolWindow | wakeWSExLayered | wakeWSExNoActivate
	style := wakeWSPopup | wakeWSDisabled
	hwnd, _, _ := procWakeCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(title)),
		style,
		0, 0, 1, 1,
		0, 0, 0, 0,
	)
	if hwnd == 0 {
		return nudged, false
	}
	_, _, _ = procWakeSetLayeredWindowAttrs.Call(hwnd, 0, 1, wakeLWAAlpha)
	_, _, _ = procWakeShowWindow.Call(hwnd, wakeSWShowNoActivate)
	time.Sleep(20 * time.Millisecond)
	_, _, _ = procWakeDestroyWindow.Call(hwnd)
	return true, true
}

// holdDisplayAwakePlatform keeps the Windows display powered on for the life of
// ctx using a dedicated locked OS thread because SetThreadExecutionState is
// per-thread.
func holdDisplayAwakePlatform(ctx context.Context) {
	if err := procSetThreadExecutionState.Find(); err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)

		flags := winESContinuous | winESDisplayRequired | winESSystemRequired
		_, _, _ = procSetThreadExecutionState.Call(flags)
		defer func() {
			_, _, _ = procSetThreadExecutionState.Call(winESContinuous)
		}()

		ticker := time.NewTicker(winHoldAwakePeriod)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _, _ = procSetThreadExecutionState.Call(flags)
			}
		}
	}()
	<-done
	_ = syscall.Errno(0)
}
