//go:build windows

package main

import (
	"syscall"
	"time"

	"github.com/egoist/mygo"
)

const (
	presenterHideNeedsCompositionBarrier = true
	presenterHideComposeMinWait          = 24 * time.Millisecond
	presenterHideComposeMaxWait          = 120 * time.Millisecond
)

var (
	presenterDwmapiDLL = syscall.NewLazyDLL("dwmapi.dll")
	procDwmFlushHide   = presenterDwmapiDLL.NewProc("DwmFlush")
)

// awaitPresenterHideComposition waits off the UI thread until MyGo's deferred
// presentPending queue drains (when d3d11.Renderer deferred Present1 because
// !r.lat.ready()) and Windows DWM has composed the freshly presented
// MyGoSurface fallback frame onto the display before hiding childHWND.
func awaitPresenterHideComposition() {
	awaitPresenterHideCompositionWithDrain(dwmFlushOnce, drainMyGoMainOnce, presenterHideComposeMinWait, presenterHideComposeMaxWait)
}

func drainMyGoMainOnce() {
	mygo.RunOnMain(func() {})
}

func dwmFlushOnce() {
	if procDwmFlushHide.Find() == nil {
		_, _, _ = procDwmFlushHide.Call()
	}
}
