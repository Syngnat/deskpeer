package capture

import (
	"image"
	"math"
	"strings"
)

const (
	minValidRefreshHz = 24
	maxValidRefreshHz = 1000
)

type enumeratedMonitor struct {
	bounds      image.Rectangle
	refreshRate int
}

type ccdPathSample struct {
	gdiDeviceName string
	sourceBounds  image.Rectangle
	hasBounds     bool
	targetRateNum uint32
	targetRateDen uint32
	vSyncNum      uint32
	vSyncDen      uint32
}

// snapWindowsRefreshRate normalizes Windows integer-truncated refresh rates
// (e.g. 59.94 -> 59, 239.76 -> 239) and rejects sentinel/bogus values such as
// 0 or 1 ("hardware default" from DEVMODE / GetDeviceCaps).
func snapWindowsRefreshRate(rate int) int {
	if rate < minValidRefreshHz || rate > maxValidRefreshHz {
		return 0
	}
	switch rate {
	case 59:
		return 60
	case 74:
		return 75
	case 99:
		return 100
	case 119:
		return 120
	case 143:
		return 144
	case 164:
		return 165
	case 179:
		return 180
	case 239:
		return 240
	case 299:
		return 300
	case 359:
		return 360
	case 479:
		return 480
	default:
		return rate
	}
}

// rationalRefreshHz converts a Win32 DISPLAYCONFIG_RATIONAL (Numerator/Denominator)
// into a snapped integer refresh rate in Hz, or 0 if unset/out of range.
func rationalRefreshHz(num, den uint32) int {
	if num == 0 || den == 0 {
		return 0
	}
	hz := int(math.Round(float64(num) / float64(den)))
	return snapWindowsRefreshRate(hz)
}

// resolveWindowsMonitorRefreshHz combines refresh rates probed from
// QueryDisplayConfig (CCD), EnumDisplaySettingsExW (DEVMODE), and legacy GDI
// GetDeviceCaps(VREFRESH). Both CCD and EnumDisplaySettings reflect only the
// currently active Windows display mode, so when both succeed and one API is
// stuck at 60 Hz under DRR/hybrid-GPU/virtual-display quirks while the other
// reads the true high-refresh mode (e.g. 165/240 Hz), taking their max recovers
// the real mode without ever reporting an inactive capability mode.
func resolveWindowsMonitorRefreshHz(ccdHz, enumHz, gdiHz int) int {
	ccd := snapWindowsRefreshRate(ccdHz)
	enum := snapWindowsRefreshRate(enumHz)
	if ccd > 0 && enum > 0 {
		if enum > ccd {
			return enum
		}
		return ccd
	}
	if ccd > 0 {
		return ccd
	}
	if enum > 0 {
		return enum
	}
	return snapWindowsRefreshRate(gdiHz)
}

func buildCCDRefreshLookup(samples []ccdPathSample) (map[string]int, map[image.Rectangle]int) {
	byName := make(map[string]int, len(samples))
	byBounds := make(map[image.Rectangle]int, len(samples))
	for _, s := range samples {
		// On Windows 11 Dynamic Refresh Rate (DRR), targetRate may idle at the
		// 60 Hz DRR floor while vSyncFreq reports the active physical signal
		// refresh rate (e.g. 165/240 Hz). Taking max of both active-path rates
		// recovers the true high-refresh ceiling without reading inactive modes.
		targetHz := rationalRefreshHz(s.targetRateNum, s.targetRateDen)
		vSyncHz := rationalRefreshHz(s.vSyncNum, s.vSyncDen)
		hz := max(targetHz, vSyncHz)
		if hz == 0 {
			continue
		}
		if key := strings.ToUpper(strings.TrimSpace(s.gdiDeviceName)); key != "" && hz > byName[key] {
			byName[key] = hz
		}
		if s.hasBounds && !s.sourceBounds.Empty() && hz > byBounds[s.sourceBounds] {
			byBounds[s.sourceBounds] = hz
		}
	}
	return byName, byBounds
}

func matchMonitorRefreshRates(monitors []Monitor, items []enumeratedMonitor) []int {
	rates := make([]int, len(monitors))
	for i, mon := range monitors {
		for _, item := range items {
			if item.bounds == mon.Bounds && item.refreshRate > 0 {
				rates[i] = item.refreshRate
				break
			}
		}
		if rates[i] == 0 && i < len(items) && items[i].refreshRate > 0 {
			rates[i] = items[i].refreshRate
		}
	}
	return rates
}

// shouldSkipInputDesktopRefreshProbe reports whether the caller thread is
// already attached to the active WinSta0 input desktop and already obtained
// monitor entries, avoiding redundant LockOSThread worker churn on ordinary
// 60 Hz interactive Windows desktops.
func shouldSkipInputDesktopRefreshProbe(hadItems bool, origName, inputName string) bool {
	if !hadItems {
		return false
	}
	orig := strings.TrimSpace(origName)
	input := strings.TrimSpace(inputName)
	return orig != "" && input != "" && strings.EqualFold(orig, input)
}
