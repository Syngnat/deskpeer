//go:build windows

package agentapp

import "golang.org/x/sys/windows"

var (
	modWinMM            = windows.NewLazySystemDLL("winmm.dll")
	procTimeBeginPeriod = modWinMM.NewProc("timeBeginPeriod")
	procTimeEndPeriod   = modWinMM.NewProc("timeEndPeriod")
)

// beginVideoHighResTimer requests 1 ms Windows multimedia timer resolution for
// the entire RTP video loop so DXGI, gdigrab, and rtpStreamPacer timers do not
// quantize to the default 15.625 ms Windows tick.
func beginVideoHighResTimer() func() {
	if procTimeBeginPeriod.Find() != nil || procTimeEndPeriod.Find() != nil {
		return func() {}
	}
	// TIMERR_NOERROR == 0
	ret, _, _ := procTimeBeginPeriod.Call(1)
	if ret != 0 {
		return func() {}
	}
	return func() {
		_, _, _ = procTimeEndPeriod.Call(1)
	}
}
