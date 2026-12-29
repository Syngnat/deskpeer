package main

import (
	"image"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func TestLocalCursorLagHintPolicy(t *testing.T) {
	stubTestLocale(t, "en")

	// Already enabled -> never show hint, even over high-RTT TURN.
	if got := localCursorLagHintForState(true, true, false, false, true, 121.8); got != "" {
		t.Fatalf("localCursor=true should produce empty hint, got %q", got)
	}
	// Low-latency P2P (< 50 ms) -> stay quiet.
	if got := localCursorLagHintForState(false, true, false, false, false, 12.1); got != "" {
		t.Fatalf("low-latency P2P should produce empty hint, got %q", got)
	}
	// Non-interactive / view-only / relative mouse lock -> stay quiet.
	if got := localCursorLagHintForState(false, false, false, false, true, 120); got != "" {
		t.Fatalf("mouseAllowed=false should produce empty hint, got %q", got)
	}
	if got := localCursorLagHintForState(false, true, true, false, true, 120); got != "" {
		t.Fatalf("localViewOnly=true should produce empty hint, got %q", got)
	}
	if got := localCursorLagHintForState(false, true, false, true, true, 120); got != "" {
		t.Fatalf("relativeLocked=true should produce empty hint, got %q", got)
	}

	// High-RTT P2P (>= 50 ms) -> mention rounded RTT.
	if got := localCursorLagHintForState(false, true, false, false, false, 64.6); !strings.Contains(got, "~65 ms") {
		t.Fatalf("high-RTT P2P hint = %q, want ~65 ms", got)
	}
	// TURN relay with measured RTT -> mention rounded RTT.
	if got := localCursorLagHintForState(false, true, false, false, true, 121.8); !strings.Contains(got, "~122 ms") {
		t.Fatalf("TURN 121.8ms hint = %q, want ~122 ms", got)
	}
	// TURN relay before RTT sample arrives -> relay-specific guidance.
	if got := localCursorLagHintForState(false, true, false, false, true, 0); !strings.Contains(got, "relay") {
		t.Fatalf("TURN 0ms hint = %q, want relay guidance", got)
	}
}

func TestLocalCursorHighLatencyBannerAndDiagnosticsOneClickEnableIn12TAndN4(t *testing.T) {
	for _, locale := range []string{"zh-Hans", "en"} {
		for _, preset := range []string{PresetID12T, PresetIDN4} {
			t.Run(locale+"_"+preset, func(t *testing.T) {
				prefsPath := filepath.Join(t.TempDir(), "ui-prefs.json")
				t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)

				a := newTestWorkbenchApp(t, locale)
				a.accountPrefs.ThemePreset = preset
				off := false
				a.localPrefs.ShowLocalCursor = &off

				cs := &controllerSession{
					app:              a,
					id:               "sess-local-cursor-hint",
					targetID:         "win-cky",
					targetName:       "cky",
					targetPlatform:   "windows",
					forceRelay:       true,
					activeVideoCodec: protocol.VideoCodecHEVC,
					permissions:      protocol.Permissions{Mouse: true, Keyboard: true},
					videoSettings: protocol.VideoSettings{
						Width:  2560,
						Height: 1440,
						FPS:    60,
					},
					bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2560, 1440))),
					telemetry: session.TelemetrySnapshot{
						RelayActive: true,
						RTTMs:       121.8,
					},
					done: make(chan struct{}),
				}
				cs.mediaConnected.Store(true)
				cs.firstFrameReady.Store(true)
				cs.videoRelayActive.Store(true)
				cs.showLocalCursor.Store(false)
				cs.diagnosticsOpen.Store(true)
				a.session = cs
				a.sessions = []*controllerSession{cs}

				// 1. Verify Actions popover renders the updated clearer Local cursor subtitle.
				cs.actionsPopoverOpen = true
				ttPop := ui.NewTester(a.sessionView, 1280, 820)
				if !ttPop.HasText(tr(localCursorToggleSubtitle)) {
					t.Fatalf("%s (%s) actions popover missing updated local cursor subtitle %q; texts=%v",
						preset, locale, tr(localCursorToggleSubtitle), ttPop.Texts())
				}
				cs.actionsPopoverOpen = false

				// 2. While remote screen lock banner is active, local cursor banner yields (no banner stacking).
				cs.remoteScreenLocked.Store(true)
				if got := cs.localCursorBannerHint(); got != "" {
					t.Fatalf("%s (%s) local cursor banner should yield to screen lock banner, got %q", preset, locale, got)
				}
				cs.remoteScreenLocked.Store(false)

				// 3. Banner + Diagnostics card + Markdown report all surface the ~122 ms cursor hint.
				tt := ui.NewTester(a.sessionView, 1280, 820)
				if !tt.HasText(tr("Local cursor is off")) {
					t.Fatalf("%s (%s) missing %q banner/card; texts=%v", preset, locale, tr("Local cursor is off"), tt.Texts())
				}
				if !tt.HasText(tr("Enable local cursor")) {
					t.Fatalf("%s (%s) missing %q button; texts=%v", preset, locale, tr("Enable local cursor"), tt.Texts())
				}
				md := cs.diagnosticsMarkdownReport()
				if !strings.Contains(md, "- **Cursor Hint**:") || !strings.Contains(md, "122 ms") {
					t.Fatalf("%s (%s) diagnostics markdown missing Cursor Hint:\n%s", preset, locale, md)
				}

				// 4. Dismissing the top banner hides the banner while preserving the diagnostics card.
				if err := tt.Click(tr("Dismiss")); err != nil {
					t.Fatalf("%s (%s) click Dismiss failed: %v", preset, locale, err)
				}
				if !cs.localCursorHintDismissed.Load() {
					t.Fatalf("%s (%s) Dismiss did not set localCursorHintDismissed", preset, locale)
				}
				if cs.localCursorBannerHint() != "" {
					t.Fatalf("%s (%s) banner hint still non-empty after Dismiss", preset, locale)
				}
				if cs.localCursorDiagnosticHint() == "" {
					t.Fatalf("%s (%s) diagnostics hint should remain visible after banner Dismiss", preset, locale)
				}

				// 5. Clicking "Enable local cursor" in the diagnostics drawer turns local cursor ON,
				//    persists show_local_cursor=true, clears both hints, and removes Cursor Hint from markdown.
				tt.Frame()
				if !tt.HasText(tr("Enable local cursor")) {
					t.Fatalf("%s (%s) diagnostics drawer missing %q after banner dismiss; texts=%v",
						preset, locale, tr("Enable local cursor"), tt.Texts())
				}
				if err := tt.Click(tr("Enable local cursor")); err != nil {
					t.Fatalf("%s (%s) click Enable local cursor failed: %v", preset, locale, err)
				}
				if !cs.localCursorEnabled() {
					t.Fatalf("%s (%s) Enable local cursor did not enable showLocalCursor", preset, locale)
				}
				if !loadLocalPrefsFromPath(prefsPath).effectiveShowLocalCursor() {
					t.Fatalf("%s (%s) Enable local cursor did not persist show_local_cursor=true", preset, locale)
				}
				if cs.localCursorDiagnosticHint() != "" || cs.localCursorBannerHint() != "" {
					t.Fatalf("%s (%s) hints remained non-empty after enabling local cursor", preset, locale)
				}
				tt.Frame()
				if tt.HasText(tr("Local cursor is off")) {
					t.Fatalf("%s (%s) hint still rendered after enabling local cursor", preset, locale)
				}
				if strings.Contains(cs.diagnosticsMarkdownReport(), "- **Cursor Hint**:") {
					t.Fatalf("%s (%s) markdown still contains Cursor Hint after enabling local cursor", preset, locale)
				}
			})
		}
	}
}
