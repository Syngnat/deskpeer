//go:build windows

package main

import (
	"syscall"
	"time"
)

const (
	presenterHideNeedsCompositionBarrier = true
	presenterHideComposeMinWait          = time.Second / 120
	presenterHideComposeMaxWait          = 45 * time.Millisecond
)

var (
	presenterDwmapiDLL = syscall.NewLazyDLL("dwmapi.dll")
	procDwmFlushHide   = presenterDwmapiDLL.NewProc("DwmFlush")
)

// awaitPresenterHideComposition waits off the UI thread until Windows DWM has
// composed the freshly presented MyGoSurface fallback frame onto the display
// before hiding the native D3D11 child HWND.
func awaitPresenterHideComposition() {
	awaitPresenterHideCompositionWith(dwmFlushOnce, presenterHideComposeMinWait, presenterHideComposeMaxWait)
}

func dwmFlushOnce() {
	if procDwmFlushHide.Find() == nil {
		_, _, _ = procDwmFlushHide.Call()
	}
}
