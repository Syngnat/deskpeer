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

const (
	sessionOSMemoryReleaseDelay = 500 * time.Millisecond
	startupOSMemoryReleaseDelay = 3500 * time.Millisecond
)

var (
	sessionOSMemoryReleaseScheduled atomic.Bool
	startupOSMemoryReleaseScheduled atomic.Bool
	releaseSessionOSMemoryFn        = scheduleSessionOSMemoryRelease
	releaseStartupOSMemoryFn        = scheduleStartupOSMemoryRelease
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

func releaseStartupOSMemory() {
	if releaseStartupOSMemoryFn != nil {
		releaseStartupOSMemoryFn()
	}
}

// scheduleSessionOSMemoryRelease schedules a single coalesced FreeOSMemory pass
// shortly after the last remote session closes or the main window hides to the
// tray, giving async teardown time to drop references before returning freed
// pages to the OS.
func scheduleSessionOSMemoryRelease() {
	if !sessionOSMemoryReleaseScheduled.CompareAndSwap(false, true) {
		return
	}
	time.AfterFunc(sessionOSMemoryReleaseDelay, func() {
		sessionOSMemoryReleaseScheduled.Store(false)
		debug.FreeOSMemory()
	})
}

// scheduleStartupOSMemoryRelease schedules a one-shot FreeOSMemory pass once
// initial startup allocations (UI boot, font/icon init, device list/preview
// load) settle so Go returns the startup heap spike to the OS promptly instead
// of waiting several minutes for the background scavenger.
func scheduleStartupOSMemoryRelease() {
	if !startupOSMemoryReleaseScheduled.CompareAndSwap(false, true) {
		return
	}
	time.AfterFunc(startupOSMemoryReleaseDelay, func() {
		debug.FreeOSMemory()
	})
}
