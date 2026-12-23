package main

import (
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"
)

// defaultDesktopGoMemoryLimitBytes sets a soft Go heap ceiling for the desktop
// GUI process when the user has not configured GOMEMLIMIT. It bounds Go arena
// growth after temporary high-resolution frame readback or preview spikes
// without starving 1440p/4K software fallback paths.
const defaultDesktopGoMemoryLimitBytes int64 = 128 << 20

const sessionOSMemoryReleaseDelay = 500 * time.Millisecond

var (
	sessionOSMemoryReleaseScheduled atomic.Bool
	releaseSessionOSMemoryFn        = scheduleSessionOSMemoryRelease
)

func applyDefaultDesktopMemoryLimit(getenv func(string) string, setLimit func(int64) int64) (bool, int64) {
	if getenv != nil && strings.TrimSpace(getenv("GOMEMLIMIT")) != "" {
		return false, 0
	}
	if setLimit != nil {
		setLimit(defaultDesktopGoMemoryLimitBytes)
	}
	return true, defaultDesktopGoMemoryLimitBytes
}

func releaseSessionOSMemory() {
	if releaseSessionOSMemoryFn != nil {
		releaseSessionOSMemoryFn()
	}
}

// scheduleSessionOSMemoryRelease schedules a single coalesced FreeOSMemory pass
// shortly after the last remote session closes, giving async decoder/Peer
// teardown time to drop references before returning freed pages to the OS.
func scheduleSessionOSMemoryRelease() {
	if !sessionOSMemoryReleaseScheduled.CompareAndSwap(false, true) {
		return
	}
	time.AfterFunc(sessionOSMemoryReleaseDelay, func() {
		sessionOSMemoryReleaseScheduled.Store(false)
		debug.FreeOSMemory()
	})
}
