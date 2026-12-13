package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/updatecache"
)

// TestUpdateSourceModeIndexRoundTrip locks the three-way "Download source"
// segmented control to the persisted preference values. A mismatch here silently
// shows the wrong option selected (or pins GitHub when the user chose the
// mirror), so the mapping is asserted in both directions.
func TestUpdateSourceModeIndexRoundTrip(t *testing.T) {
	cases := []struct {
		mode string
		idx  int
	}{
		{"", 0},
		{updatecache.SourceAuto, 0},
		{updatecache.SourceMirror, 1},
		{updatecache.SourceGitHub, 2},
		{"banana", 0},
	}
	for _, tc := range cases {
		if got := updateSourceModeToIdx(tc.mode); got != tc.idx {
			t.Fatalf("updateSourceModeToIdx(%q) = %d, want %d", tc.mode, got, tc.idx)
		}
	}
	for idx, want := range map[int]string{
		0: updatecache.SourceAuto,
		1: updatecache.SourceMirror,
		2: updatecache.SourceGitHub,
		9: updatecache.SourceAuto,
	} {
		if got := updateSourceIdxToMode(idx); got != want {
			t.Fatalf("updateSourceIdxToMode(%d) = %q, want %q", idx, got, want)
		}
	}
}

func TestUpdateSourceProposalBRenderAndProbeIn12TAndN4(t *testing.T) {
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "12t", preset: PresetID12T},
		{name: "n4", preset: PresetIDN4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "zh-Hans")
			a.accountPrefs.ThemePreset = tc.preset
			a.activeNav = navSettings
			a.settingsCategory = settingsCatNetwork

			st := a.ensureUpdateProxyUIState()
			st.sourceProbed = true
			st.mirrorConfigured = true
			st.mirrorReachable = true
			st.mirrorRTTMs = 26
			st.githubReachable = true
			st.githubRTTMs = 186

			tt := ui.NewTesterWith(a.view, 1280, 1400, opts)
			for _, want := range []string{"自动（推荐）", "阿里云深圳镜像", "GitHub 官方源", "首选 · 26 ms", "26 ms", "186 ms", "重新测速"} {
				if !tt.HasText(want) {
					t.Fatalf("%s missing %q; texts=%v", tc.name, want, tt.Texts())
				}
			}
			for _, txt := range tt.Texts() {
				if strings.Contains(strings.ToLower(txt), "tcping") {
					t.Fatalf("%s must not show TCPing label, got %q", tc.name, txt)
				}
			}

			if err := tt.Click("阿里云深圳镜像"); err != nil {
				t.Fatalf("%s click 阿里云深圳镜像: %v", tc.name, err)
			}
			if a.localPrefs.UpdateSource != updatecache.SourceMirror {
				t.Fatalf("%s UpdateSource = %q, want mirror", tc.name, a.localPrefs.UpdateSource)
			}
			if err := tt.Click("GitHub 官方源"); err != nil {
				t.Fatalf("%s click GitHub 官方源: %v", tc.name, err)
			}
			if a.localPrefs.UpdateSource != updatecache.SourceGitHub {
				t.Fatalf("%s UpdateSource = %q, want github", tc.name, a.localPrefs.UpdateSource)
			}

			// Verify async probe updates RTT state cleanly.
			done := make(chan struct{}, 1)
			st.probeSourcesFn = func(_ context.Context) updatecache.SourceProbeSummary {
				defer func() { done <- struct{}{} }()
				return updatecache.SourceProbeSummary{
					Mirror: updatecache.SourceProbeResult{Configured: true, Reachable: false, Err: "timeout"},
					GitHub: updatecache.SourceProbeResult{Configured: true, Reachable: true, RTT: 142 * time.Millisecond},
				}
			}
			a.setUpdateSourceMode(updatecache.SourceAuto)
			a.probeUpdateSourcesAsync(true)
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatalf("%s probeUpdateSourcesAsync timed out", tc.name)
			}
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) {
				if !st.sourceProbing {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			tt.Frame()
			if !tt.HasText("回退 · 142 ms") || !tt.HasText("不可达") {
				t.Fatalf("%s expected fallback badge and unreachable mirror after probe, texts=%v", tc.name, tt.Texts())
			}
		})
	}
}
