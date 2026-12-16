//go:build windows

package agentapp

import "golang.org/x/sys/windows"

var (
	user32                                  = windows.NewLazySystemDLL("user32.dll")
	procSetProcessDpiAwarenessContext       = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetThreadDpiAwarenessContext        = user32.NewProc("GetThreadDpiAwarenessContext")
	procGetAwarenessFromDpiAwarenessContext = user32.NewProc("GetAwarenessFromDpiAwarenessContext")
)

const dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3)

func enablePerMonitorDPIAwareness() {
	if err := procSetProcessDpiAwarenessContext.Find(); err != nil {
		return
	}
	_, _, _ = procSetProcessDpiAwarenessContext.Call(dpiAwarenessContextPerMonitorAwareV2)
}

func currentDpiAwareness() uintptr {
	if err := procGetThreadDpiAwarenessContext.Find(); err != nil {
		return 0
	}
	context, _, _ := procGetThreadDpiAwarenessContext.Call()
	if err := procGetAwarenessFromDpiAwarenessContext.Find(); err != nil {
		return 0
	}
	awareness, _, _ := procGetAwarenessFromDpiAwarenessContext.Call(context)
	return awareness
}
