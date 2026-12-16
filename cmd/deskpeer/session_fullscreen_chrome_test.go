package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

func newFullscreenChromeTestApp(t *testing.T, preset string, fullscreen *bool) (*app, *controllerSession) {
	t.Helper()
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a := newSettingsTestApp(appearanceDark)
	a.user.ID = ""
	a.accountPrefs.ThemePreset = preset

	cs := &controllerSession{
		id:                     "tab-fs",
		app:                    a,
		targetName:             "DESKTOP-HME4T6D",
		status:                 "Connected",
		bitmap:                 ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
		monitors:               []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
		selectedMonitor:        0,
		resolutionPresets:      []protocol.ResolutionPreset{{Name: "Native", Width: 1920, Height: 1080}},
		videoFPSIndex:          1,
		videoResolutionIndex:   0,
		videoCodecChoices:      []protocol.VideoCodec{protocol.VideoCodecAuto, protocol.VideoCodecVP9},
		videoFree:              make(chan []byte, 4),
		permissions:            protocol.AllPermissions(),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		startedAt:              time.Now(),
	}
	cs.mediaConnected.Store(true)
	cs.firstFrameReady.Store(true)
	cs.n4Cache.fullscreenFn = func() bool { return *fullscreen }
	a.session = cs
	a.sessions = []*controllerSession{cs}
	a.activeSessionID = cs.id
	return a, cs
}

func TestUnifiedSingleRowSessionTopBarIn12TAndN4(t *testing.T) {
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		for _, locale := range []string{"en", "zh-Hans"} {
			t.Run(preset+"_"+locale, func(t *testing.T) {
				fs := false
				a, cs := newFullscreenChromeTestApp(t, preset, &fs)
				setupSettingsTestLocale(t, locale)
				cs.pathLabel = "srflx ↔ prflx"

				tester := ui.NewTesterWith(a.sessionView, 1060, 700, ui.TesterOptions{
					Preferences: ui.Preferences{ReduceMotion: true},
				})

				newTabLabel := tr("New tab")
				displayLabel := tr("Display settings")
				diagLabel := tr("Diagnostics / PIN")
				if preset == PresetIDN4 {
					displayLabel = tr("Display")
					diagLabel = tr("Diagnostics")
				}
				disconnectLabel := tr("Disconnect")

				newTabRect, okNew := tester.Find(newTabLabel)
				displayRect, okDisp := tester.Find(displayLabel)
				diagRect, okDiag := tester.Find(diagLabel)
				discRect, okDisc := tester.Find(disconnectLabel)
				if !okNew || !okDisp || !okDiag || !okDisc {
					t.Fatalf("%s/%s: missing unified top bar controls (new=%v disp=%v diag=%v disc=%v) texts=%v",
						preset, locale, okNew, okDisp, okDiag, okDisc, tester.Texts())
				}

				// All controls must live in the SAME single top row (no 70–84px two-row stack).
				for name, r := range map[string]ui.Rect{
					"display":    displayRect,
					"diag":       diagRect,
					"disconnect": discRect,
				} {
					if diff := r.Y - newTabRect.Y; diff < -4 || diff > 4 {
						t.Fatalf("%s/%s: %s (y=%.1f) not on same single row as New tab (y=%.1f)", preset, locale, name, r.Y, newTabRect.Y)
					}
					if r.Y+r.H > 44 {
						t.Fatalf("%s/%s: %s exceeds single-row top bar height 44px: %+v", preset, locale, name, r)
					}
					if r.X < 0 || r.X+r.W > 1060 {
						t.Fatalf("%s/%s: %s overflows 1060px width: %+v", preset, locale, name, r)
					}
				}

				// Merged telemetry+diagnostics pill shows live meta and opens diagnostics drawer on click.
				if !tester.HasText("1080p · 60fps · P2P") {
					t.Fatalf("%s/%s: expected merged telemetry meta inside diagnostics pill; texts=%v", preset, locale, tester.Texts())
				}
				if err := tester.Click(diagLabel); err != nil {
					t.Fatalf("%s/%s: click merged diagnostics pill: %v", preset, locale, err)
				}
				if !cs.diagnosticsOpen.Load() {
					t.Fatalf("%s/%s: expected diagnostics drawer opened after clicking merged telemetry pill", preset, locale)
				}
			})
		}
	}
}

func TestFullscreenChromeHideAndRevealIn12TAndN4(t *testing.T) {
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			fs := true
			a, cs := newFullscreenChromeTestApp(t, preset, &fs)

			tester := ui.NewTester(a.sessionView, 1280, 800)

			// 1. Entering fullscreen auto-collapses into the tiny Minimal-style top-center pull handle.
			if !a.fullscreenChromeHidden || a.fullscreenChromePeek {
				t.Fatalf("%s: expected fullscreen to auto-collapse (hidden=true peek=false), got hidden=%v peek=%v", preset, a.fullscreenChromeHidden, a.fullscreenChromePeek)
			}
			if tester.HasText("Disconnect") {
				t.Fatalf("%s: Disconnect toolbar button should be hidden while collapsed", preset)
			}
			handle, ok := tester.Find("Show top bar")
			if !ok {
				t.Fatalf("%s: compact Show top bar pull handle must be present when collapsed", preset)
			}
			if handle.Y < uibridge.FullscreenHandleInsetPx-1 || handle.Y > uibridge.FullscreenHandleInsetPx+1 ||
				handle.W < uibridge.FullscreenHandleLongPx-1 || handle.H < uibridge.FullscreenHandleShortPx-1 ||
				handle.H > uibridge.FullscreenHandleShortPx+1 {
				t.Fatalf("%s: pull handle must be a floating capsule (W≈%.0f, H≈%.0f, Y≈%.0f), got %+v",
					preset, uibridge.FullscreenHandleLongPx, uibridge.FullscreenHandleShortPx, uibridge.FullscreenHandleInsetPx, handle)
			}

			// 2. Anti-accidental-trigger: moving near/to top edge OR hovering the handle must NOT pop the bar.
			for _, y := range []float32{0, 2, 6, 12} {
				a.handleFullscreenChromePointerMove(cs, 640, y, 1280, false)
				if a.fullscreenChromePeek {
					t.Fatalf("%s: pointer move at y=%.0f must NOT accidentally reveal fullscreen bar", preset, y)
				}
			}
			a.handleFullscreenChromePointerMove(cs, 640, 2, 1280, true)
			if a.fullscreenChromePeek {
				t.Fatalf("%s: dragging to top edge must not reveal floating top bar", preset)
			}
			tester.Move(handle.X+handle.W/2, handle.Y+handle.H/2)
			tester.Frame()
			if a.fullscreenChromePeek {
				t.Fatalf("%s: hovering over pull handle without clicking must NOT auto-expand floating bar", preset)
			}

			// 3. Deliberate click on pull handle opens the compact centered floating capsule.
			if err := tester.Click("Show top bar"); err != nil {
				t.Fatalf("%s: failed clicking Show top bar handle: %v", preset, err)
			}
			if !a.fullscreenChromePeek {
				t.Fatalf("%s: expected fullscreenChromePeek=true after clicking handle", preset)
			}
			if _, ok := tester.Find("Pin top bar"); !ok {
				t.Fatalf("%s: expected Pin top bar button reachable while peeking", preset)
			}
			discRect, okDisc := tester.Find("Disconnect")
			if !okDisc {
				t.Fatalf("%s: expected Disconnect button reachable while peeking", preset)
			}
			if discRect.Y+discRect.H > 52 {
				t.Fatalf("%s: floating fullscreen capsule should stay compact at top (<=52px), got Disconnect=%+v", preset, discRect)
			}
			if discRect.X+discRect.W > 1280-100 {
				t.Fatalf("%s: floating fullscreen capsule should be centered & shrink-wrapped rather than full-width, got Disconnect=%+v", preset, discRect)
			}
			if _, ok := tester.Find("Exit fullscreen"); !ok {
				t.Fatalf("%s: expected Exit fullscreen button reachable while peeking", preset)
			}

			// 4. Moving pointer slightly below compact capsule (y=80 > 64) auto-hides back to pull handle.
			tester.Move(640, 80)
			a.handleFullscreenChromePointerMove(cs, 640, 80, 1280, false)
			tester.Frame()
			if a.fullscreenChromePeek {
				t.Fatalf("%s: expected peek to auto-hide when pointer moves to y=80 (>64px threshold)", preset)
			}
			if _, ok := tester.Find("Show top bar"); !ok {
				t.Fatalf("%s: expected pull handle after peek auto-hides", preset)
			}

			// 5. Re-open handle, open popover -> keeps floating capsule open even when pointer moves down.
			if err := tester.Click("Show top bar"); err != nil {
				t.Fatalf("%s: reopen pull handle: %v", preset, err)
			}
			cs.displayPopoverOpen = true
			a.handleFullscreenChromePointerMove(cs, 640, 300, 1280, false)
			if !a.fullscreenChromePeek {
				t.Fatalf("%s: floating top bar must stay open while a popover is open", preset)
			}
			cs.displayPopoverOpen = false

			// 6. Clicking "Pin top bar" restores permanent single-row docked chrome in fullscreen.
			if err := tester.Click("Pin top bar"); err != nil {
				t.Fatalf("%s: failed clicking Pin top bar: %v", preset, err)
			}
			if a.fullscreenChromeHidden || a.fullscreenChromePeek {
				t.Fatalf("%s: Pin top bar should restore docked chrome, got hidden=%v peek=%v", preset, a.fullscreenChromeHidden, a.fullscreenChromePeek)
			}
			if _, ok := tester.Find("Hide top bar"); !ok {
				t.Fatalf("%s: expected Hide top bar button after pinning", preset)
			}

			// 7. Clicking "Hide top bar" collapses back to the tiny pull handle.
			if err := tester.Click("Hide top bar"); err != nil {
				t.Fatalf("%s: failed clicking Hide top bar: %v", preset, err)
			}
			if !a.fullscreenChromeHidden || a.fullscreenChromePeek {
				t.Fatalf("%s: Hide top bar should collapse chrome, got hidden=%v peek=%v", preset, a.fullscreenChromeHidden, a.fullscreenChromePeek)
			}

			// 8. Exiting fullscreen MUST automatically restore top bar (never trapped).
			fs = false
			tester.Frame()
			if a.fullscreenChromeHidden || a.fullscreenChromePeek {
				t.Fatalf("%s: exiting fullscreen must clear hidden/peek state", preset)
			}
			if !tester.HasText("Disconnect") {
				t.Fatalf("%s: Disconnect button must be visible after exiting fullscreen", preset)
			}
		})
	}
}

func TestFullscreenHandleDragTopLeftRightNeverBottomAndSideExpandIn12TAndN4(t *testing.T) {
	// 1. Pure snap geometry never docks to Bottom even when dragged near bottom center.
	if edge, _ := uibridge.SnapFullscreenHandle(900, 10, 1280, 800); edge != uibridge.FullscreenHandleEdgeTop {
		t.Fatalf("expected Top edge near top, got %d", edge)
	}
	if edge, _ := uibridge.SnapFullscreenHandle(20, 400, 1280, 800); edge != uibridge.FullscreenHandleEdgeLeft {
		t.Fatalf("expected Left edge near left, got %d", edge)
	}
	if edge, _ := uibridge.SnapFullscreenHandle(1260, 400, 1280, 800); edge != uibridge.FullscreenHandleEdgeRight {
		t.Fatalf("expected Right edge near right, got %d", edge)
	}
	for _, bx := range []float32{200, 640, 1080} {
		edge, pos := uibridge.SnapFullscreenHandle(bx, 798, 1280, 800)
		if edge != uibridge.FullscreenHandleEdgeLeft && edge != uibridge.FullscreenHandleEdgeRight {
			t.Fatalf("bottom drag at x=%.0f must snap to Left or Right (never Bottom), got edge=%d", bx, edge)
		}
		_, y, _, h := uibridge.FullscreenHandleRect(edge, pos, 1280, 800)
		if y+h > 800-uibridge.FullscreenHandleMarginBottom+1 {
			t.Fatalf("side handle must stay above bottom taskbar margin, got y=%.1f h=%.1f", y, h)
		}
	}

	// 2. End-to-end drag & side-expansion in both 12T and N4.
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			fs := true
			a, cs := newFullscreenChromeTestApp(t, preset, &fs)
			tester := ui.NewTester(a.sessionView, 1280, 800)

			// Drag handle from top-center to Left edge (x=15, y=380).
			h0, ok := tester.Find("Show top bar")
			if !ok {
				t.Fatalf("%s: initial handle not found", preset)
			}
			tester.Press(h0.X+h0.W/2, h0.Y+h0.H/2)
			tester.Move(200, 200)
			tester.Move(15, 380)
			tester.Release(15, 380)
			tester.Frame()

			if a.fullscreenChromePeek {
				t.Fatalf("%s: dragging handle must NOT accidentally open floating capsule", preset)
			}
			if a.fullscreenHandleEdge != uibridge.FullscreenHandleEdgeLeft {
				t.Fatalf("%s: expected handle snapped to Left edge, got edge=%d", preset, a.fullscreenHandleEdge)
			}
			hLeft, ok := tester.Find("Show top bar")
			if !ok || hLeft.X < uibridge.FullscreenHandleInsetPx-1 || hLeft.X > uibridge.FullscreenHandleInsetPx+1 ||
				hLeft.W < uibridge.FullscreenHandleShortPx-1 || hLeft.W > uibridge.FullscreenHandleShortPx+1 ||
				hLeft.H < uibridge.FullscreenHandleLongPx-1 {
				t.Fatalf("%s: expected vertical Left-docked capsule (X≈%.0f, W≈%.0f, H≈%.0f), got ok=%v rect=%+v",
					preset, uibridge.FullscreenHandleInsetPx, uibridge.FullscreenHandleShortPx, uibridge.FullscreenHandleLongPx, ok, hLeft)
			}

			// Clicking Left-docked handle expands full vertical panel ON THE LEFT SIDE.
			cs.pathLabel = "srflx ↔ prflx"
			if err := tester.Click("Show top bar"); err != nil {
				t.Fatalf("%s: click Left handle: %v", preset, err)
			}
			if !a.fullscreenChromePeek {
				t.Fatalf("%s: expected peek=true after clicking Left handle", preset)
			}
			for _, wantText := range []string{"DESKTOP-HME4T6D", "1080p · 60fps · P2P", "Display", "Pin top bar", "Exit fullscreen", "Disconnect"} {
				if !tester.HasText(wantText) {
					t.Fatalf("%s: Left side vertical panel missing full label %q; texts=%v", preset, wantText, tester.Texts())
				}
			}
			discLeft, ok := tester.Find("Disconnect")
			if !ok || discLeft.X > 40 || discLeft.X+discLeft.W > 260 {
				t.Fatalf("%s: expected Disconnect inside Left side panel (X<=40, right<=260), got ok=%v rect=%+v", preset, ok, discLeft)
			}
			// Pointer inside Left side panel (x=140 <= 258) keeps it open; moving away (x=300 > 258) auto-collapses.
			a.handleFullscreenChromePointerMove(cs, 140, 380, 1280, false)
			if !a.fullscreenChromePeek {
				t.Fatalf("%s: pointer inside Left side panel (x=140) must keep panel open", preset)
			}
			a.handleFullscreenChromePointerMove(cs, 300, 380, 1280, false)
			tester.Frame()
			if a.fullscreenChromePeek {
				t.Fatalf("%s: moving away from Left side panel (x=300) must auto-collapse", preset)
			}

			// Drag handle from Left edge to Right edge (x=1268, y=320).
			hLeft2, _ := tester.Find("Show top bar")
			tester.Press(hLeft2.X+hLeft2.W/2, hLeft2.Y+hLeft2.H/2)
			tester.Move(640, 340)
			tester.Move(1268, 320)
			tester.Release(1268, 320)
			tester.Frame()
			if a.fullscreenHandleEdge != uibridge.FullscreenHandleEdgeRight {
				t.Fatalf("%s: expected handle snapped to Right edge, got edge=%d", preset, a.fullscreenHandleEdge)
			}
			hRight, ok := tester.Find("Show top bar")
			wantRightX := float32(1280) - uibridge.FullscreenHandleShortPx - uibridge.FullscreenHandleInsetPx
			if !ok || hRight.X < wantRightX-1 || hRight.X > wantRightX+1 ||
				hRight.W < uibridge.FullscreenHandleShortPx-1 || hRight.W > uibridge.FullscreenHandleShortPx+1 ||
				hRight.H < uibridge.FullscreenHandleLongPx-1 {
				t.Fatalf("%s: expected vertical Right-docked capsule (X≈%.0f, W≈%.0f, H≈%.0f), got ok=%v rect=%+v",
					preset, wantRightX, uibridge.FullscreenHandleShortPx, uibridge.FullscreenHandleLongPx, ok, hRight)
			}

			// Clicking Right-docked handle expands full vertical panel ON THE RIGHT SIDE.
			if err := tester.Click("Show top bar"); err != nil {
				t.Fatalf("%s: click Right handle: %v", preset, err)
			}
			for _, wantText := range []string{"DESKTOP-HME4T6D", "1080p · 60fps · P2P", "Display", "Pin top bar", "Exit fullscreen", "Disconnect"} {
				if !tester.HasText(wantText) {
					t.Fatalf("%s: Right side vertical panel missing full label %q; texts=%v", preset, wantText, tester.Texts())
				}
			}
			discRight, ok := tester.Find("Disconnect")
			if !ok || discRight.X < 1020 {
				t.Fatalf("%s: expected Disconnect inside Right side panel (X>=1020), got ok=%v rect=%+v", preset, ok, discRight)
			}
			// Moving pointer away from Right side panel (x=960 < 1280-258) auto-collapses.
			a.handleFullscreenChromePointerMove(cs, 960, 320, 1280, false)
			tester.Frame()
			if a.fullscreenChromePeek {
				t.Fatalf("%s: moving away from Right side panel (x=960) must auto-collapse", preset)
			}
		})
	}
}

func TestSessionLockOnDisconnectGlobalAndPerSessionIn12TN4AndMinimal(t *testing.T) {
	for _, preset := range []string{PresetID12T, PresetIDN4, PresetIDMinimal} {
		t.Run(preset, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("DESKPEER_UI_PREFS_PATH", filepath.Join(dir, "ui-prefs.json"))
			policyPath := filepath.Join(dir, "host-policy.json")
			t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)

			fs := false
			a, cs := newFullscreenChromeTestApp(t, preset, &fs)
			a.localPrefs.AutoLockScope = autoLockScopeGlobal
			a.activeNav = navSettings
			a.settingsCategory = settingsCatSecurity

			var sent []protocol.ControlMessage
			cs.controlSendFn = func(msg protocol.ControlMessage) error {
				sent = append(sent, msg)
				return nil
			}

			// 1. Settings Security & Hosting exposes scope selector + Auto-lock screen on disconnect.
			settingsTT := ui.NewTesterWith(a.view, 1180, 760, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: true},
			})
			for _, wantText := range []string{"Auto-lock scope", "Global", "Per session", "Auto-lock screen on disconnect"} {
				if !settingsTT.HasText(wantText) {
					t.Fatalf("%s: expected %q in Settings; texts=%v", preset, wantText, settingsTT.Texts())
				}
			}

			// Toggle global auto-lock ON in Settings -> updates account pref, host policy, and active session.
			if err := settingsTT.Click("Auto-lock screen on disconnect"); err != nil {
				t.Fatalf("%s: toggle Settings Auto-lock ON: %v", preset, err)
			}
			if !a.accountPrefs.AutoLockOnDisconnect || !a.effectiveGlobalAutoLockOnDisconnect() {
				t.Fatalf("%s: expected global AutoLockOnDisconnect=true after Settings toggle", preset)
			}
			if !cs.lockOnDisconnect.Load() {
				t.Fatalf("%s: expected active desktop session to sync lockOnDisconnect=true in global mode", preset)
			}
			if len(sent) != 1 || sent[0].Type != protocol.ControlLockOnDisconnect || sent[0].Enabled == nil || !*sent[0].Enabled {
				t.Fatalf("%s: sent after Settings ON = %+v, want [ControlLockOnDisconnect(true)]", preset, sent)
			}
			pol, err := hostsession.LoadPolicy(policyPath)
			if err != nil || !pol.AutoLockOnDisconnect {
				t.Fatalf("%s: host policy after global ON = (%+v, %v), want AutoLockOnDisconnect=true", preset, pol, err)
			}

			// Layout stability (L-028): switching Per session <-> Global in Settings
			// (which flips the auto-lock toggle between disabled/OFF and enabled/ON)
			// must not shift sibling rows vertically.
			siblingLabel := "Host privacy blackout screen"
			if preset == PresetIDN4 {
				siblingLabel = "Default privacy blackout curtain"
			}
			if err := settingsTT.Click("Per session"); err != nil {
				t.Fatalf("%s: click Per session in Settings: %v", preset, err)
			}
			if a.autoLockScope() != autoLockScopeSession {
				t.Fatalf("%s: autoLockScope = %q, want %q", preset, a.autoLockScope(), autoLockScopeSession)
			}
			sibSession, ok := settingsTT.Find(siblingLabel)
			if !ok {
				t.Fatalf("%s: missing sibling label %q in Per session mode", preset, siblingLabel)
			}
			pol, err = hostsession.LoadPolicy(policyPath)
			if err != nil || pol.AutoLockOnDisconnect {
				t.Fatalf("%s: host policy after Per session = (%+v, %v), want AutoLockOnDisconnect=false", preset, pol, err)
			}
			// Switch back to Global from Settings so session popover starts in Global mode.
			if err := settingsTT.Click("Global"); err != nil {
				t.Fatalf("%s: click Global in Settings: %v", preset, err)
			}
			if !a.effectiveGlobalAutoLockOnDisconnect() {
				t.Fatalf("%s: switching back to Global should restore effective global ON", preset)
			}
			sibGlobal, ok := settingsTT.Find(siblingLabel)
			if !ok {
				t.Fatalf("%s: missing sibling label %q in Global mode", preset, siblingLabel)
			}
			if sibSession.Y != sibGlobal.Y {
				t.Fatalf("%s: sibling %q shifted vertically on scope switch: %.1f -> %.1f", preset, siblingLabel, sibSession.Y, sibGlobal.Y)
			}

			// 2. Session Controls/Actions popover exposes Auto-lock on disconnect + [Global | This session].
			sessionTT := ui.NewTesterWith(a.sessionView, 1280, 800, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: true},
			})
			controlsLabel := "Control actions"
			if preset == PresetIDN4 {
				controlsLabel = "Actions"
			}
			if err := sessionTT.Click(controlsLabel); err != nil {
				t.Fatalf("%s: open session controls popover: %v", preset, err)
			}
			for _, wantText := range []string{"Auto-lock on disconnect", "Global", "This session"} {
				if !sessionTT.HasText(wantText) {
					t.Fatalf("%s: expected %q inside session controls popover; texts=%v", preset, wantText, sessionTT.Texts())
				}
			}

			// Toggle OFF in Global mode inside Session Controls -> turns off both session and global setting.
			if err := sessionTT.Click("Auto-lock on disconnect"); err != nil {
				t.Fatalf("%s: toggle Auto-lock OFF in global mode: %v", preset, err)
			}
			if cs.lockOnDisconnect.Load() || a.accountPrefs.AutoLockOnDisconnect {
				t.Fatalf("%s: expected both session and global AutoLockOnDisconnect=false", preset)
			}
			if len(sent) != 2 || sent[1].Type != protocol.ControlLockOnDisconnect || sent[1].Enabled == nil || *sent[1].Enabled {
				t.Fatalf("%s: sent after global OFF = %+v, want second ControlLockOnDisconnect(false)", preset, sent)
			}

			// Switch to "This session" inside Session Controls -> toggling ON only affects this session.
			if err := sessionTT.Click("This session"); err != nil {
				t.Fatalf("%s: click This session in popover: %v", preset, err)
			}
			if a.autoLockScope() != autoLockScopeSession {
				t.Fatalf("%s: expected scope=session after clicking This session", preset)
			}
			if err := sessionTT.Click("Auto-lock on disconnect"); err != nil {
				t.Fatalf("%s: toggle Auto-lock ON in per-session mode: %v", preset, err)
			}
			if !cs.lockOnDisconnect.Load() {
				t.Fatalf("%s: expected cs.lockOnDisconnect=true in per-session mode", preset)
			}
			if a.accountPrefs.AutoLockOnDisconnect || a.effectiveGlobalAutoLockOnDisconnect() {
				t.Fatalf("%s: per-session toggle must not mutate global AutoLockOnDisconnect", preset)
			}
			if len(sent) != 3 || sent[2].Type != protocol.ControlLockOnDisconnect || sent[2].Enabled == nil || !*sent[2].Enabled {
				t.Fatalf("%s: sent after per-session ON = %+v, want third ControlLockOnDisconnect(true)", preset, sent)
			}

			// Switching from "This session" (ON) -> "Global" promotes ON to global so it doesn't silently flip off.
			if err := sessionTT.Click("Global"); err != nil {
				t.Fatalf("%s: switch back to Global from session popover: %v", preset, err)
			}
			if a.autoLockScope() != autoLockScopeGlobal || !a.accountPrefs.AutoLockOnDisconnect || !cs.lockOnDisconnect.Load() {
				t.Fatalf("%s: expected Global promotion to keep ON globally (scope=%q global=%v session=%v)",
					preset, a.autoLockScope(), a.accountPrefs.AutoLockOnDisconnect, cs.lockOnDisconnect.Load())
			}

			// Initial Control.OnOpen sync must NOT send false (preserves host host-policy.json),
			// and view-only (!Keyboard) permission changes must clear and later re-sync global ON.
			sent = nil
			cs.lockOnDisconnect.Store(false)
			cs.syncInitialLockOnDisconnectControl()
			if len(sent) != 0 {
				t.Fatalf("%s: initial sync with lockOnDisconnect=false must not override host policy, got %+v", preset, sent)
			}
			cs.lockOnDisconnect.Store(true)
			cs.syncInitialLockOnDisconnectControl()
			if len(sent) != 1 || sent[0].Enabled == nil || !*sent[0].Enabled {
				t.Fatalf("%s: initial sync with lockOnDisconnect=true got %+v, want [true]", preset, sent)
			}
			cs.setPermissions(protocol.Permissions{Screen: true, Keyboard: false})
			if cs.lockOnDisconnect.Load() {
				t.Fatalf("%s: revoking Keyboard permission must clear lockOnDisconnect", preset)
			}
			sent = nil
			cs.setPermissions(protocol.Permissions{Screen: true, Keyboard: true})
			if !cs.lockOnDisconnect.Load() || len(sent) != 1 || sent[0].Enabled == nil || !*sent[0].Enabled {
				t.Fatalf("%s: restoring Keyboard permission under global ON must re-sync lockOnDisconnect=true, got lock=%v sent=%+v",
					preset, cs.lockOnDisconnect.Load(), sent)
			}
		})
	}
}

func TestFullscreenHandlePunchesStageHoleIn12TAndN4(t *testing.T) {
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			fs := true
			a, cs := newFullscreenChromeTestApp(t, preset, &fs)
			mock := display.NewMockPresenter()
			if err := mock.Init(0x1234, 1280, 800, false); err != nil {
				t.Fatalf("%s: init mock presenter: %v", preset, err)
			}
			cs.presenterBridge.mu.Lock()
			cs.presenterBridge.presenter = mock
			cs.presenterBridge.mu.Unlock()

			tester := ui.NewTester(a.sessionView, 1280, 800)
			tester.Frame()

			x, y, w, h := mock.StageHole()
			if w <= 0 || h <= 0 {
				t.Fatalf("%s: expected stage hole while fullscreen chrome is collapsed, got (%d,%d,%d,%d)", preset, x, y, w, h)
			}
			if w < int(uibridge.FullscreenHandleLongPx)-1 || h < int(uibridge.FullscreenHandleShortPx)-1 {
				t.Fatalf("%s: stage hole must match the capsule size (W≈%.0f, H≈%.0f), got (%d,%d,%d,%d)",
					preset, uibridge.FullscreenHandleLongPx, uibridge.FullscreenHandleShortPx, x, y, w, h)
			}
			if y < int(uibridge.FullscreenHandleInsetPx)-1 || y > int(uibridge.FullscreenHandleInsetPx)+1 {
				t.Fatalf("%s: stage hole must float below the top edge (Y≈%.0f), got y=%d", preset, uibridge.FullscreenHandleInsetPx, y)
			}

			// Peeking opens the floating capsule and hides the video layer; the
			// hole must be cleared so a later re-present has no stale cut-out.
			if err := tester.Click("Show top bar"); err != nil {
				t.Fatalf("%s: click pull handle: %v", preset, err)
			}
			if _, _, w, h = mock.StageHole(); w != 0 || h != 0 {
				t.Fatalf("%s: expected stage hole cleared while peeking, got (%d,%d)", preset, w, h)
			}

			// Exit fullscreen restores the docked bar; no hole may survive.
			a.fullscreenChromePeek = false
			fs = false
			tester.Frame()
			if _, _, w, h = mock.StageHole(); w != 0 || h != 0 {
				t.Fatalf("%s: expected stage hole cleared outside fullscreen, got (%d,%d)", preset, w, h)
			}
		})
	}
}

func TestRenderSessionTopBarAndFullscreenShowcase(t *testing.T) {
	outDir := strings.TrimSpace(os.Getenv("DESKPEER_RENDER_DIR"))
	if outDir == "" {
		t.Skip("DESKPEER_RENDER_DIR not set")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(name string, view func(*ui.Context)) {
		img := ui.Render(view, 1280, 720, 2)
		f, err := os.Create(filepath.Join(outDir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}

	modes := []struct {
		name string
		val  int
	}{
		{name: "light", val: appearanceLight},
		{name: "dark", val: appearanceDark},
	}
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		for _, mode := range modes {
			fs := false
			a, cs := newFullscreenChromeTestApp(t, preset, &fs)
			setupSettingsTestLocale(t, "zh-Hans")
			a.appearance = mode.val
			cs.targetName = "暗影精灵 8Pro"
			cs.bitmap = ui.NewBitmap(sampleDesktopPreview())
			cs.resolutionPresets = []protocol.ResolutionPreset{{Name: "Native", Width: 2560, Height: 1440}}
			cs.hasMeasuredFPS.Store(true)
			cs.renderedFPS.Store(99)
			cs.videoChroma444Active.Store(true)
			cs.pathLabel = "srflx ↔ prflx"
			cs.audioSystemOn.Store(true)
			cs.filesReady = true
			cs.filesReadyBound.Store(true)
			cs.filesReadyAtomic.Store(true)

			prefix := preset + "_" + mode.name
			save(prefix+"_windowed.png", a.sessionView)

			fs = true
			save(prefix+"_fs_collapsed.png", a.sessionView)

			a.fullscreenChromePeek = true
			save(prefix+"_fs_capsule.png", a.sessionView)

			a.fullscreenHandleEdge = uibridge.FullscreenHandleEdgeLeft
			a.fullscreenHandlePos = 0.45
			a.fullscreenHandlePosInit = true
			a.fullscreenChromePeek = false
			save(prefix+"_fs_left_handle.png", a.sessionView)

			a.fullscreenChromePeek = true
			save(prefix+"_fs_left_capsule.png", a.sessionView)

			a.fullscreenHandleEdge = uibridge.FullscreenHandleEdgeRight
			save(prefix+"_fs_right_capsule.png", a.sessionView)
		}
	}
}
