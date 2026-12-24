package main

import (
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestLocalDisplayRefreshHzMultiMonitorUsesHighestRefreshRate(t *testing.T) {
	cases := []struct {
		name     string
		monitors []capture.Monitor
		wantHz   int
	}{
		{
			name: "60Hz primary plus 165Hz secondary must not clamp to 60Hz",
			monitors: []capture.Monitor{
				{ID: 0, Primary: true, RefreshRate: 60},
				{ID: 1, Primary: false, RefreshRate: 165},
			},
			wantHz: 165,
		},
		{
			name: "single 60Hz display remains clamped to 60Hz",
			monitors: []capture.Monitor{
				{ID: 0, Primary: true, RefreshRate: 60},
			},
			wantHz: 60,
		},
		{
			name: "single 165Hz display allows 120fps",
			monitors: []capture.Monitor{
				{ID: 0, Primary: true, RefreshRate: 165},
			},
			wantHz: 165,
		},
		{
			name: "unknown refresh rates do not fabricate 60Hz",
			monitors: []capture.Monitor{
				{ID: 0, Primary: true, RefreshRate: 0},
			},
			wantHz: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := localDisplayRefreshHzForMonitors(tc.monitors)
			if got != tc.wantHz {
				t.Fatalf("localDisplayRefreshHzForMonitors = %d, want %d", got, tc.wantHz)
			}
		})
	}

	multiHz := localDisplayRefreshHzForMonitors([]capture.Monitor{
		{ID: 0, Primary: true, RefreshRate: 60},
		{ID: 1, Primary: false, RefreshRate: 165},
	})
	if got := clampFPSForLocalDisplay(90, multiHz); got != 90 {
		t.Fatalf("clampFPSForLocalDisplay(90, %d) = %d, want 90", multiHz, got)
	}
	if got := clampFPSForLocalDisplay(120, multiHz); got != 120 {
		t.Fatalf("clampFPSForLocalDisplay(120, %d) = %d, want 120", multiHz, got)
	}
	single60 := localDisplayRefreshHzForMonitors([]capture.Monitor{
		{ID: 0, Primary: true, RefreshRate: 60},
	})
	if got := clampFPSForLocalDisplay(120, single60); got != 60 {
		t.Fatalf("clampFPSForLocalDisplay(120, %d) = %d, want 60", single60, got)
	}
}

func TestSessionDiagnosticsIncludesHostAndControllerRefreshRates(t *testing.T) {
	origLocalHz := localDisplayRefreshHz
	t.Cleanup(func() { localDisplayRefreshHz = origLocalHz })
	localDisplayRefreshHz = func() int { return 165 }

	if got := formatDisplayRefreshDiagnosticLine(240, 165, 90, 90); got != "- **Display Refresh Rate**: Host `240 Hz` / Controller `165 Hz` (requested `90 fps`, effective `90 fps`)" {
		t.Fatalf("unclamped line = %q", got)
	}
	if got := formatDisplayRefreshDiagnosticLine(240, 60, 90, 60); got != "- **Display Refresh Rate**: Host `240 Hz` / Controller `60 Hz` (requested `90 fps` → effective `60 fps`)" {
		t.Fatalf("clamped line = %q", got)
	}
	if got := formatDisplayRefreshDiagnosticLine(0, 0, 90, 60); got != "" {
		t.Fatalf("both-unknown line = %q, want empty", got)
	}

	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "zh-Hans")
			a.accountPrefs.ThemePreset = preset
			cs := &controllerSession{
				app:              a,
				id:               "sess-refresh-diag",
				targetID:         "win-240",
				targetName:       "Gaming-PC",
				targetPlatform:   "windows",
				activeVideoCodec: protocol.VideoCodecHEVC,
				monitors:         []protocol.MonitorInfo{{ID: 0, Width: 2560, Height: 1440, RefreshRate: 240, Primary: true}},
				selectedMonitor:  0,
				videoFPSIndex:    protocol.FPSIndex(90),
				videoSettings:    protocol.VideoSettings{Width: 2560, Height: 1440, FPS: 90},
				bitmap:           ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2560, 1440))),
				done:             make(chan struct{}),
			}
			cs.mediaConnected.Store(true)
			cs.firstFrameReady.Store(true)
			cs.targetVideoFPSAtomic.Store(90)
			cs.diagnosticsOpen.Store(true)
			a.session = cs
			a.sessions = []*controllerSession{cs}

			md := cs.diagnosticsMarkdownReport()
			wantLine := "- **Display Refresh Rate**: Host `240 Hz` / Controller `165 Hz` (requested `90 fps`, effective `90 fps`)"
			if !strings.Contains(md, wantLine) {
				t.Fatalf("%s markdown report missing %q:\n%s", preset, wantLine, md)
			}

			tt := ui.NewTester(a.sessionView, 1280, 800)
			if !tt.HasText(tr("Refresh rate")) {
				t.Fatalf("%s diagnostics drawer missing %q; texts=%v", preset, tr("Refresh rate"), tt.Texts())
			}
			wantDrawer := "远端 240Hz / 本机 165Hz"
			if !tt.HasText(wantDrawer) {
				t.Fatalf("%s diagnostics drawer missing %q; texts=%v", preset, wantDrawer, tt.Texts())
			}
		})
	}
}
