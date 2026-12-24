package capture

import (
	"image"
	"testing"
)

func TestWindowsRefreshRateSnappingAndRationalConversion(t *testing.T) {
	snapCases := []struct {
		in   int
		want int
	}{
		{0, 0},
		{1, 0},
		{15, 0},
		{23, 0},
		{24, 24},
		{59, 60},
		{60, 60},
		{74, 75},
		{99, 100},
		{119, 120},
		{143, 144},
		{164, 165},
		{165, 165},
		{179, 180},
		{239, 240},
		{240, 240},
		{299, 300},
		{359, 360},
		{479, 480},
		{1001, 0},
	}
	for _, tc := range snapCases {
		if got := snapWindowsRefreshRate(tc.in); got != tc.want {
			t.Errorf("snapWindowsRefreshRate(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}

	rationalCases := []struct {
		num, den uint32
		want     int
	}{
		{0, 0, 0},
		{60000, 0, 0},
		{60000, 1001, 60},
		{120000, 1001, 120},
		{144000, 1001, 144},
		{165000, 1000, 165},
		{164998, 1000, 165},
		{240000, 1001, 240},
		{239997, 1000, 240},
		{360000, 1000, 360},
	}
	for _, tc := range rationalCases {
		if got := rationalRefreshHz(tc.num, tc.den); got != tc.want {
			t.Errorf("rationalRefreshHz(%d, %d) = %d, want %d", tc.num, tc.den, got, tc.want)
		}
	}
}

func TestResolveWindowsMonitorRefreshHz(t *testing.T) {
	cases := []struct {
		name               string
		ccd, enum, gdi     int
		want               int
	}{
		{"high refresh CCD and DEVMODE beat legacy 60Hz GDI", 240, 240, 60, 240},
		{"CCD 240Hz wins over DRR/hybrid 60Hz DEVMODE", 240, 60, 60, 240},
		{"DEVMODE 165Hz wins when CCD unavailable", 0, 165, 60, 165},
		{"DEVMODE 165Hz recovers if CCD stuck at 60Hz", 60, 165, 60, 165},
		{"genuine 60Hz display stays 60Hz", 60, 60, 60, 60},
		{"GDI fallback used only when CCD and DEVMODE fail", 0, 0, 144, 144},
		{"sentinel 1Hz default rejected", 0, 1, 1, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveWindowsMonitorRefreshHz(tc.ccd, tc.enum, tc.gdi); got != tc.want {
				t.Fatalf("resolveWindowsMonitorRefreshHz(%d, %d, %d) = %d, want %d", tc.ccd, tc.enum, tc.gdi, got, tc.want)
			}
		})
	}
}

func TestBuildCCDRefreshLookupAndMonitorMatching(t *testing.T) {
	b1 := image.Rect(0, 0, 1920, 1080)
	b2 := image.Rect(1920, 0, 4480, 1440)
	samples := []ccdPathSample{
		{
			gdiDeviceName: `\\.\DISPLAY1`,
			sourceBounds:  b1,
			hasBounds:     true,
			targetRateNum: 60000,
			targetRateDen: 1001,
		},
		{
			// TargetInfo.RefreshRate unset (0/0), falls back to targetVideoSignalInfo.vSyncFreq.
			gdiDeviceName: `\\.\display2`,
			sourceBounds:  b2,
			hasBounds:     true,
			vSyncNum:      240000,
			vSyncDen:      1001,
		},
	}

	byName, byBounds := buildCCDRefreshLookup(samples)
	if got := byName[`\\.\DISPLAY1`]; got != 60 {
		t.Fatalf("DISPLAY1 rate = %d, want 60", got)
	}
	if got := byName[`\\.\DISPLAY2`]; got != 240 {
		t.Fatalf("DISPLAY2 rate = %d, want 240", got)
	}
	if got := byBounds[b2]; got != 240 {
		t.Fatalf("bounds b2 rate = %d, want 240", got)
	}

	monitors := []Monitor{
		{ID: 0, Bounds: b1, Primary: true},
		{ID: 1, Bounds: b2},
	}
	items := []enumeratedMonitor{
		{bounds: b2, refreshRate: 240},
		{bounds: b1, refreshRate: 60},
	}
	rates := matchMonitorRefreshRates(monitors, items)
	if len(rates) != 2 || rates[0] != 60 || rates[1] != 240 {
		t.Fatalf("matchMonitorRefreshRates = %v, want [60 240]", rates)
	}
}

func TestBuildCCDRefreshLookupPrefersHighVSyncOverDRR60HzFloor(t *testing.T) {
	// Windows 11 Dynamic Refresh Rate (DRR) reports 60 Hz in TargetInfo.RefreshRate
	// while idle, while targetVideoSignalInfo.vSyncFreq holds the active 165/240 Hz
	// physical display signal rate. Taking max(targetHz, vSyncHz) recovers the true
	// refresh ceiling instead of clamping explicit 90/120 fps sessions to 60 fps.
	b1 := image.Rect(0, 0, 2560, 1440)
	b2 := image.Rect(2560, 0, 5120, 1440)
	samples := []ccdPathSample{
		{
			gdiDeviceName: `\\.\DISPLAY1`,
			sourceBounds:  b1,
			hasBounds:     true,
			targetRateNum: 60000,
			targetRateDen: 1000,
			vSyncNum:      165000,
			vSyncDen:      1000,
		},
		{
			gdiDeviceName: `\\.\DISPLAY2`,
			sourceBounds:  b2,
			hasBounds:     true,
			targetRateNum: 60000,
			targetRateDen: 1001,
			vSyncNum:      240000,
			vSyncDen:      1001,
		},
	}
	byName, byBounds := buildCCDRefreshLookup(samples)
	if got := byName[`\\.\DISPLAY1`]; got != 165 {
		t.Fatalf("DISPLAY1 DRR rate = %d, want 165", got)
	}
	if got := byName[`\\.\DISPLAY2`]; got != 240 {
		t.Fatalf("DISPLAY2 DRR rate = %d, want 240", got)
	}
	if got := byBounds[b1]; got != 165 {
		t.Fatalf("bounds b1 DRR rate = %d, want 165", got)
	}
	if got := byBounds[b2]; got != 240 {
		t.Fatalf("bounds b2 DRR rate = %d, want 240", got)
	}
}

func TestShouldSkipInputDesktopRefreshProbe(t *testing.T) {
	cases := []struct {
		name      string
		hadItems  bool
		origName  string
		inputName string
		wantSkip  bool
	}{
		{"same interactive desktop with 60Hz items skips worker thread", true, "Default", "Default", true},
		{"case-insensitive same desktop skips worker thread", true, "default", "DEFAULT", true},
		{"different desktop (Winlogon/UAC) probes input desktop", true, "Default", "Winlogon", false},
		{"empty direct results still probes even when names match", false, "Default", "Default", false},
		{"unknown orig desktop name still probes", true, "", "Default", false},
		{"unknown input desktop name still probes", true, "Default", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldSkipInputDesktopRefreshProbe(tc.hadItems, tc.origName, tc.inputName); got != tc.wantSkip {
				t.Fatalf("shouldSkipInputDesktopRefreshProbe(%v, %q, %q) = %v, want %v",
					tc.hadItems, tc.origName, tc.inputName, got, tc.wantSkip)
			}
		})
	}
}
