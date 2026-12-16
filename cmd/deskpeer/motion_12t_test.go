package main

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func test12TAuthModeSwitchKeepsAnchors(t *testing.T, reduceMotion bool) {
	t.Helper()
	a := newTestWorkbenchApp(t, "en")
	a.user = client.User{}
	a.accountPrefs.ThemePreset = PresetID12T
	a.activeNav = navWorkspace
	a.authMode = authModeSignIn
	a.email = "owner@example.com"

	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduceMotion}}
	tt := ui.NewTesterWith(a.view, 1200, 820, opts)

	findY := func(label string) float32 {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("%q not found; texts=%v", label, tt.Texts())
		}
		return r.Y
	}

	const tol = 0.5
	segY := findY("Account access · Sign in")
	emailY := findY("Email")

	switchAndCheck := func(btnLabel string, wantMode int, anchors map[string]float32) {
		if err := tt.Click(btnLabel); err != nil {
			t.Fatalf("click %q: %v", btnLabel, err)
		}
		if a.authMode != wantMode {
			t.Fatalf("authMode = %d after clicking %q, want %d", a.authMode, btnLabel, wantMode)
		}
		for frame := 0; frame <= 45; frame++ {
			for label, base := range anchors {
				if got := findY(label); math.Abs(float64(got-base)) > tol {
					t.Fatalf("switching to %q (reduceMotion=%v): %q moved from y=%.1f to y=%.1f at frame %d",
						btnLabel, reduceMotion, label, base, got, frame)
				}
			}
			tt.Advance(16 * time.Millisecond)
		}
	}

	switchAndCheck("Account access · Create account", authModeRegister, map[string]float32{
		"Account access · Sign in": segY,
		"Email":                    emailY,
	})
	if !tt.HasText("Confirm password") {
		t.Fatal("register mode should display Confirm password")
	}

	switchAndCheck("Account access · Sign in", authModeSignIn, map[string]float32{
		"Account access · Sign in": segY,
		"Email":                    emailY,
	})
	tt.Advance(time.Second)
	if tt.HasText("Confirm password") {
		t.Fatal("sign-in mode should hide Confirm password after collapse")
	}

	switchAndCheck("Account access · Mobile QR Login", authModeQR, map[string]float32{
		"Account access · Sign in": segY,
	})
	a.cancelQRPolling()

	switchAndCheck("Account access · Sign in", authModeSignIn, map[string]float32{
		"Account access · Sign in": segY,
	})
	tt.Advance(time.Second)
	if got := findY("Email"); math.Abs(float64(got-emailY)) > tol {
		t.Fatalf("after QR round trip Email settled at y=%.1f, want %.1f", got, emailY)
	}
}

func Test12TLoginModeSwitchKeepsCardAndSharedFieldsStill(t *testing.T) {
	test12TAuthModeSwitchKeepsAnchors(t, false)
}

func Test12TLoginModeSwitchKeepsAnchorsWithReduceMotion(t *testing.T) {
	test12TAuthModeSwitchKeepsAnchors(t, true)
}

func Test12TNavigationSettingsAndSessionMotionSettleCleanly(t *testing.T) {
	for _, reduceMotion := range []bool{false, true} {
		name := "animated"
		if reduceMotion {
			name = "reduced_motion"
		}
		t.Run(name, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "en")
			a.accountPrefs.ThemePreset = PresetID12T
			a.devices = append(a.devices, client.Device{
				ID:             "dev-mac-2",
				Name:           "MacBook-Pro",
				Platform:       "darwin",
				Online:         true,
				PreferredCodec: "vp9",
				PublicKey:      "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=",
			})

			opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduceMotion}}
			tt := ui.NewTesterWith(a.view, 1280, 800, opts)

			// 1. Workbench device rail matched-geometry switch + stage content swap
			if err := tt.Click("MacBook-Pro"); err != nil {
				t.Fatalf("click second device: %v", err)
			}
			for i := 0; i < 20; i++ {
				tt.Advance(16 * time.Millisecond)
			}
			if a.selected != "dev-mac-2" {
				t.Fatalf("selected = %q, want dev-mac-2", a.selected)
			}

			// 2. Top nav matched-geometry glide across Fleet -> Remote code -> Settings
			for _, navLabel := range []string{"My devices", "Remote code", "Settings"} {
				if err := tt.Click(navLabel); err != nil {
					t.Fatalf("click nav %q: %v", navLabel, err)
				}
				for i := 0; i < 20; i++ {
					tt.Advance(16 * time.Millisecond)
				}
			}
			if a.activeNav != navSettings {
				t.Fatalf("activeNav = %d, want navSettings (%d)", a.activeNav, navSettings)
			}

			// 3. Settings sidebar matched-geometry indicator + detail page transition + animated toggle pill
			if err := tt.Click("Shortcuts & Keyboard"); err != nil {
				t.Fatalf("click settings category: %v", err)
			}
			for i := 0; i < 20; i++ {
				tt.Advance(16 * time.Millisecond)
			}
			if a.settingsCategory != settingsCatShortcuts {
				t.Fatalf("settingsCategory = %d, want settingsCatShortcuts (%d)", a.settingsCategory, settingsCatShortcuts)
			}
			beforeShortcuts := a.shortcutPrefs().IsEnabled()
			if err := tt.Click("Enable session shortcuts"); err != nil {
				t.Fatalf("click shortcuts toggle: %v", err)
			}
			for i := 0; i < 20; i++ {
				tt.Advance(16 * time.Millisecond)
			}
			if a.shortcutPrefs().IsEnabled() == beforeShortcuts {
				t.Fatal("expected shortcuts toggle to flip")
			}

			// 4. Session window: diagnostics drawer slide + odometer metrics + display popover
			cs := &controllerSession{
				app:              a,
				id:               "sess-motion-12t",
				targetID:         "dev-win-1",
				targetName:       "DESKTOP-P68O8P6",
				targetPlatform:   "windows",
				activeVideoCodec: protocol.VideoCodecVP9,
				videoSettings:    protocol.VideoSettings{Width: 1920, Height: 1080, FPS: 60},
				bitmap:           ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
				telemetry:        session.TelemetrySnapshot{RTTMs: 14.2, JitterMs: 1.1},
				bitrateMbps:      6.4,
				done:             make(chan struct{}),
			}
			cs.mediaConnected.Store(true)
			cs.firstFrameReady.Store(true)
			a.session = cs
			a.sessions = []*controllerSession{cs}

			sessTT := ui.NewTesterWith(a.sessionView, 1280, 800, opts)
			if err := sessTT.Click("Diagnostics / PIN"); err != nil {
				t.Fatalf("click diagnostics toggle: %v", err)
			}
			for i := 0; i < 20; i++ {
				sessTT.Advance(16 * time.Millisecond)
			}
			if !cs.diagnosticsOpen.Load() || !sessTT.HasText("Copy diagnostics") {
				t.Fatalf("expected 12T diagnostics drawer open with Copy diagnostics; texts=%v", sessTT.Texts())
			}

			// Update live telemetry to exercise odometer numeric transition
			cs.telemetryMu.Lock()
			cs.telemetry.RTTMs = 28.6
			cs.bitrateMbps = 12.5
			cs.telemetryMu.Unlock()
			sessTT.Frame()
			for i := 0; i < 15; i++ {
				sessTT.Advance(16 * time.Millisecond)
			}
			if !sessTT.HasText("28.6 ms") {
				t.Fatalf("expected updated RTT 28.6 ms in diagnostics drawer; texts=%v", sessTT.Texts())
			}

			// Open display popover to exercise ApplyPopoverTransition + matched choice bar
			if err := sessTT.Click("Display settings"); err != nil {
				t.Fatalf("click display popover: %v", err)
			}
			for i := 0; i < 15; i++ {
				sessTT.Advance(16 * time.Millisecond)
			}
			if !cs.displayPopoverOpen {
				t.Fatal("expected display popover open")
			}
		})
	}
}

// countContrastingPixelsInRect counts pixels inside rect whose RGB distance from
// the rect's median/interior background color exceeds minDiff. A solid occluded
// button (e.g. an Absolute matched thumb painted on top of text) yields ~0.
func countContrastingPixelsInRect(img *image.RGBA, r ui.Rect, minDiff int) int {
	b := img.Bounds()
	// Inset by 4px to avoid border strokes.
	x0 := max(b.Min.X, int(r.X)+4)
	y0 := max(b.Min.Y, int(r.Y)+4)
	x1 := min(b.Max.X, int(r.X+r.W)-4)
	y1 := min(b.Max.Y, int(r.Y+r.H)-4)
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	// Sample top-left interior corner (inside inset, away from centered text/icon) as bg reference.
	bg := img.RGBAAt(x0, y0)
	diff := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px := img.RGBAAt(x, y)
			dr := int(px.R) - int(bg.R)
			if dr < 0 {
				dr = -dr
			}
			dg := int(px.G) - int(bg.G)
			if dg < 0 {
				dg = -dg
			}
			db := int(px.B) - int(bg.B)
			if db < 0 {
				db = -db
			}
			if dr+dg+db >= minDiff {
				diff++
			}
		}
	}
	return diff
}

// LESSONS L-083: Absolute() matched-geometry thumbs must sit beneath a ZIndex(1)
// foreground wrapper so active 12T tabs, segmented controls, display switchers,
// and settings sidebar items never paint over their own labels.
func Test12TMatchedThumbButtonsRenderVisibleForegroundText(t *testing.T) {
	a := newTestWorkbenchApp(t, "zh-Hans")
	a.accountPrefs.ThemePreset = PresetID12T
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}

	// 1. Workbench: active top nav tab, Display 1 switcher, Remote Desktop segmented control.
	tt := ui.NewTesterWith(a.view, 1280, 800, opts)
	img := tt.Image()
	for _, label := range []string{"工作台", "主屏 1", "会话类型 · 远程桌面"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("workbench missing %q; texts=%v", label, tt.Texts())
		}
		if px := countContrastingPixelsInRect(img, r, 45); px < 12 {
			t.Fatalf("workbench active matched-thumb control %q appears occluded (contrasting pixels=%d, rect=%+v)", label, px, r)
		}
	}

	// 2. Settings: active top nav tab ("设置") & active settings sidebar item ("快捷键与键盘").
	a.activeNav = navSettings
	a.settingsCategory = settingsCatShortcuts
	ttSettings := ui.NewTesterWith(a.view, 1280, 800, opts)
	imgSettings := ttSettings.Image()
	for _, label := range []string{"设置", "快捷键与键盘"} {
		r, ok := ttSettings.Find(label)
		if !ok {
			t.Fatalf("settings missing %q; texts=%v", label, ttSettings.Texts())
		}
		if px := countContrastingPixelsInRect(imgSettings, r, 45); px < 12 {
			t.Fatalf("settings active matched-thumb control %q appears occluded (contrasting pixels=%d, rect=%+v)", label, px, r)
		}
	}
}
