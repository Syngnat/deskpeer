//go:build windows

package agentapp

import "testing"

func TestProcessUsesPerMonitorDpiAwareness(t *testing.T) {
	enablePerMonitorDPIAwareness()
	if awareness := currentDpiAwareness(); awareness < 2 {
		t.Fatalf("DPI awareness = %d, want per-monitor (2)", awareness)
	}
}
