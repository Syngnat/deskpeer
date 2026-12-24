package main

import (
	"fmt"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

const localRefreshCacheTTL = 3 * time.Second

var (
	localRefreshCacheMu sync.Mutex
	localRefreshCacheHz int
	localRefreshCacheAt time.Time
)

// localDisplayRefreshHzForMonitors returns the highest detected refresh rate
// across all active local displays. Multi-monitor setups commonly pair a 60 Hz
// primary screen (e.g. laptop panel or side monitor) with a 120/165/240 Hz
// secondary screen where the user places the session window; using the primary
// display alone silently clamped explicit 90/120 fps requests down to 60 fps.
// Single 60 Hz setups still return 60 Hz and remain protected from wasted
// decoding above display capability.
func localDisplayRefreshHzForMonitors(monitors []capture.Monitor) int {
	best := 0
	for _, mon := range monitors {
		if mon.RefreshRate > best {
			best = mon.RefreshRate
		}
	}
	return best
}

func cachedLocalDisplayRefreshHz() int {
	now := time.Now()
	localRefreshCacheMu.Lock()
	if !localRefreshCacheAt.IsZero() && now.Sub(localRefreshCacheAt) < localRefreshCacheTTL {
		hz := localRefreshCacheHz
		localRefreshCacheMu.Unlock()
		return hz
	}
	localRefreshCacheMu.Unlock()

	hz := localDisplayRefreshHzForMonitors(capture.New().Monitors())
	localRefreshCacheMu.Lock()
	localRefreshCacheHz = hz
	localRefreshCacheAt = now
	localRefreshCacheMu.Unlock()
	return hz
}

func (cs *controllerSession) selectedHostRefreshHz() int {
	if cs == nil {
		return 0
	}
	if mon, ok := cs.selectedMonitorInfo(); ok && mon.RefreshRate > 0 {
		return mon.RefreshRate
	}
	return 0
}

func (cs *controllerSession) requestedVideoFPS() int {
	if cs == nil {
		return 0
	}
	if cs.videoFPSIndex >= 0 && cs.videoFPSIndex < len(protocol.VideoFPSOptions) {
		return protocol.VideoFPSOptions[cs.videoFPSIndex]
	}
	return 0
}

func (cs *controllerSession) displayRefreshDiagnosticLine() string {
	if cs == nil {
		return ""
	}
	return formatDisplayRefreshDiagnosticLine(
		cs.selectedHostRefreshHz(),
		localDisplayRefreshHz(),
		cs.requestedVideoFPS(),
		int(cs.targetVideoFPSAtomic.Load()),
	)
}

func formatDisplayRefreshDiagnosticLine(hostHz, localHz, requestedFPS, effectiveFPS int) string {
	if hostHz <= 0 && localHz <= 0 {
		return ""
	}
	hostPart := "unknown"
	if hostHz > 0 {
		hostPart = fmt.Sprintf("%d Hz", hostHz)
	}
	localPart := "unknown"
	if localHz > 0 {
		localPart = fmt.Sprintf("%d Hz", localHz)
	}
	line := fmt.Sprintf("- **Display Refresh Rate**: Host `%s` / Controller `%s`", hostPart, localPart)
	if requestedFPS > 0 && effectiveFPS > 0 {
		if requestedFPS != effectiveFPS {
			line += fmt.Sprintf(" (requested `%d fps` → effective `%d fps`)", requestedFPS, effectiveFPS)
		} else {
			line += fmt.Sprintf(" (requested `%d fps`, effective `%d fps`)", requestedFPS, effectiveFPS)
		}
	}
	return line
}

func (cs *controllerSession) displayRefreshDrawerLabel() string {
	if cs == nil {
		return "—"
	}
	return formatDisplayRefreshDrawerLabel(cs.selectedHostRefreshHz(), localDisplayRefreshHz())
}

func formatDisplayRefreshDrawerLabel(hostHz, localHz int) string {
	if hostHz <= 0 && localHz <= 0 {
		return "—"
	}
	hostPart := "—"
	if hostHz > 0 {
		hostPart = fmt.Sprintf("%dHz", hostHz)
	}
	localPart := "—"
	if localHz > 0 {
		localPart = fmt.Sprintf("%dHz", localHz)
	}
	return fmt.Sprintf("%s %s / %s %s", tr("Remote"), hostPart, tr("Local"), localPart)
}
