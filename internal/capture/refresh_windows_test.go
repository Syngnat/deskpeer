//go:build windows

package capture

import (
	"testing"
	"unsafe"

	"github.com/kbinani/screenshot"
	"github.com/lxn/win"
)

func TestWindowsRefreshStructABISizes(t *testing.T) {
	if got := unsafe.Sizeof(win.DEVMODE{}); got != 220 {
		t.Fatalf("sizeof(win.DEVMODE) = %d, want 220", got)
	}
	if got := unsafe.Sizeof(ccdPathInfo{}); got != 72 {
		t.Fatalf("sizeof(ccdPathInfo) = %d, want 72", got)
	}
	if got := unsafe.Sizeof(ccdModeInfo{}); got != 64 {
		t.Fatalf("sizeof(ccdModeInfo) = %d, want 64", got)
	}
	if got := unsafe.Sizeof(ccdSourceDeviceName{}); got != 84 {
		t.Fatalf("sizeof(ccdSourceDeviceName) = %d, want 84", got)
	}
}

func TestDisplayRefreshRatesSmoke(t *testing.T) {
	count := screenshot.NumActiveDisplays()
	if count <= 0 {
		t.Skip("no active displays")
	}
	rates := displayRefreshRates(count)
	if len(rates) != count {
		t.Fatalf("rates = %v, displays = %d", rates, count)
	}
	t.Logf("display refresh rates: %v", rates)
}
