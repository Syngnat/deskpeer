package main

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/protocol"
)

func newTestHostAIMCPApp(t *testing.T, locale string) (*app, string) {
	t.Helper()
	a := newTestWorkbenchApp(t, locale)
	a.appearance = appearanceLight
	cmdPath := filepath.Join(t.TempDir(), "host-session-command.json")
	t.Setenv("DESKPEER_HOST_SESSION_COMMAND_PATH", cmdPath)
	a.hostSessionActive = true
	a.hostDockAnchor = defaultHostOverlayAnchor()
	a.hostDockAnchorSet = true
	a.hostSession = hostsession.State{
		Active:         true,
		SessionID:      "sess-ai-mcp-1",
		ControllerID:   "ctrl-mcp-1",
		ControllerName: "DeskPeer MCP (Studio-Mac)",
		Transport:      "p2p",
		RTTMs:          18,
		Permissions:    protocol.AllPermissions(),
		StartedAt:      time.Now().Add(-42 * time.Second).Unix(),
		UpdatedAt:      time.Now().Unix(),
	}
	return a, hostsession.CommandQueueDir(cmdPath)
}

func assertContainsSubstring(t *testing.T, texts []string, want string, surface string) {
	t.Helper()
	for _, txt := range texts {
		if strings.Contains(txt, want) {
			return
		}
	}
	t.Fatalf("%s missing substring %q; texts=%v", surface, want, texts)
}

func assertElementFitsViewport(t *testing.T, tt *ui.Tester, label string, maxW, maxH int, surface string) ui.Rect {
	t.Helper()
	rect, ok := tt.Find(label)
	if !ok {
		t.Fatalf("%s (%dx%d) missing element %q; texts=%v", surface, maxW, maxH, label, tt.Texts())
	}
	if rect.W <= 0 || rect.H <= 0 {
		t.Fatalf("%s element %q has empty bounds: %+v", surface, label, rect)
	}
	if rect.X < 0 || rect.X+rect.W > float32(maxW)+0.5 {
		t.Fatalf("%s element %q overflows width %d: rect=%+v", surface, label, maxW, rect)
	}
	if rect.Y < 0 || rect.Y+rect.H > float32(maxH)+0.5 {
		t.Fatalf("%s element %q overflows height %d: rect=%+v", surface, label, maxH, rect)
	}
	return rect
}

func TestHostAIMCPBridgeStatePopulatesFromHostSession(t *testing.T) {
	a, _ := newTestHostAIMCPApp(t, "en")
	ts := time.Date(2026, 12, 26, 15, 4, 12, 0, time.Local).Unix()
	a.hostSession.AuditEvents = []hostsession.AuditEvent{
		{Timestamp: ts, Kind: "mcp", Summary: "Clicked Allow button at (640, 420)"},
		{Timestamp: ts - 3, Kind: "session", Summary: "已建立端到端加密远程控制会话"},
	}

	st := a.buildN4HostState()
	if !st.IsAIMCP {
		t.Fatal("expected HostState.IsAIMCP = true for DeskPeer MCP controller")
	}
	if want := "15:04:12 · Clicked Allow button at (640, 420)"; st.LatestAIActivity != want {
		t.Fatalf("HostState.LatestAIActivity = %q, want %q", st.LatestAIActivity, want)
	}

	// Regular non-MCP controller clears IsAIMCP.
	a.hostSession.ControllerName = "MacBook-Pro.local"
	if st2 := a.buildN4HostState(); st2.IsAIMCP {
		t.Fatalf("expected HostState.IsAIMCP = false for regular controller, got %+v", st2)
	}

	// Inactive session clears both IsAIMCP and LatestAIActivity.
	a.hostSession.ControllerName = "DeskPeer MCP"
	a.hostSessionActive = false
	st3 := a.buildN4HostState()
	if st3.IsAIMCP || st3.LatestAIActivity != "" {
		t.Fatalf("expected inactive HostState to clear AI MCP fields, got IsAIMCP=%v LatestAIActivity=%q", st3.IsAIMCP, st3.LatestAIActivity)
	}
}

func TestHostAIMCPBannerAndFloatingOverlayRenderWithoutOverflowIn12TAndN4(t *testing.T) {
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	ts := time.Date(2026, 12, 26, 16, 18, 33, 0, time.Local).Unix()

	locales := []struct {
		tag            string
		wantActive     string
		wantPaused     string
		wantFallback   string
		wantPausedHint string
	}{
		{
			tag:            "en",
			wantActive:     "AI MCP controlling",
			wantPaused:     "AI MCP input paused",
			wantFallback:   "End-to-end encrypted AI automation · Press Ctrl+Alt+P to pause input",
			wantPausedHint: "Remote AI mouse & keyboard paused · Press Ctrl+Alt+P to resume",
		},
		{
			tag:            "zh-Hans",
			wantActive:     "AI 正在远程操作",
			wantPaused:     "AI 键鼠操作已暂停",
			wantFallback:   "端到端加密 AI 自动控制 · 按 Ctrl+Alt+P 一键暂停键鼠",
			wantPausedHint: "AI 键鼠操作已暂停 · 按 Ctrl+Alt+P 恢复控制",
		},
	}

	for _, loc := range locales {
		for _, preset := range []string{PresetID12T, PresetIDN4} {
			t.Run(loc.tag+"-"+preset, func(t *testing.T) {
				a, _ := newTestHostAIMCPApp(t, loc.tag)
				a.accountPrefs.ThemePreset = preset
				a.hostOverlayExpanded = true

				// 1. Active state with no specific action yet -> fallback trail + "AI MCP" badge + active title.
				ttBanner := ui.NewTesterWith(a.view, 1060, 700, opts)
				assertElementFitsViewport(t, ttBanner, "AI MCP", 1060, 700, "active-banner")
				assertElementFitsViewport(t, ttBanner, tr("Kill Switch"), 1060, 700, "active-banner")
				assertContainsSubstring(t, ttBanner.Texts(), loc.wantActive, "active-banner")
				assertContainsSubstring(t, ttBanner.Texts(), loc.wantFallback, "active-banner")

				// 2. Active state with live AI action trail.
				a.hostSession.AuditEvents = []hostsession.AuditEvent{
					{Timestamp: ts, Kind: "mcp", Summary: "Clicked Submit (640, 420)"},
				}
				ttBannerLive := ui.NewTesterWith(a.view, 1060, 700, opts)
				assertElementFitsViewport(t, ttBannerLive, "AI MCP", 1060, 700, "active-banner-live")
				assertContainsSubstring(t, ttBannerLive.Texts(), loc.wantActive, "active-banner-live")
				assertContainsSubstring(t, ttBannerLive.Texts(), "16:18:33 · Clicked Submit (640, 420)", "active-banner-live")

				if preset == PresetIDN4 {
					ttN4Overlay := ui.NewTesterWith(a.renderN4HostOverlay, 660, 82, opts)
					assertElementFitsViewport(t, ttN4Overlay, "AI MCP", 660, 82, "n4-overlay-live")
					assertElementFitsViewport(t, ttN4Overlay, tr("Pause"), 660, 82, "n4-overlay-live")
					assertElementFitsViewport(t, ttN4Overlay, tr("Kill Switch"), 660, 82, "n4-overlay-live")
					assertContainsSubstring(t, ttN4Overlay.Texts(), loc.wantActive, "n4-overlay-live")
					assertContainsSubstring(t, ttN4Overlay.Texts(), "16:18:33 · Clicked Submit (640, 420)", "n4-overlay-live")
				}

				ttDockLive := ui.NewTesterWith(a.hostSessionOverlayView, hostSessionPanelWidth, hostSessionPanelCompactHeight, opts)
				assertElementFitsViewport(t, ttDockLive, "AI MCP", hostSessionPanelWidth, hostSessionPanelCompactHeight, "dock-overlay-live")
				assertElementFitsViewport(t, ttDockLive, tr("Pause Remote Input"), hostSessionPanelWidth, hostSessionPanelCompactHeight, "dock-overlay-live")
				assertElementFitsViewport(t, ttDockLive, tr("Kill Switch"), hostSessionPanelWidth, hostSessionPanelCompactHeight, "dock-overlay-live")
				assertContainsSubstring(t, ttDockLive.Texts(), loc.wantActive, "dock-overlay-live")
				assertContainsSubstring(t, ttDockLive.Texts(), "16:18:33 · Clicked Submit (640, 420)", "dock-overlay-live")

				// 3. Paused state (both with empty trail fallback and with live action trail).
				a.hostSession.Paused = true
				a.hostSession.AuditEvents = nil
				ttBannerPausedFallback := ui.NewTesterWith(a.view, 1060, 700, opts)
				assertElementFitsViewport(t, ttBannerPausedFallback, "AI MCP", 1060, 700, "paused-banner-fallback")
				assertContainsSubstring(t, ttBannerPausedFallback.Texts(), loc.wantPaused, "paused-banner-fallback")
				assertContainsSubstring(t, ttBannerPausedFallback.Texts(), loc.wantPausedHint, "paused-banner-fallback")

				a.hostSession.AuditEvents = []hostsession.AuditEvent{
					{Timestamp: ts, Kind: "mcp", Summary: "Typed `npm test` into terminal"},
				}
				ttBannerPausedLive := ui.NewTesterWith(a.view, 1060, 700, opts)
				assertContainsSubstring(t, ttBannerPausedLive.Texts(), loc.wantPaused, "paused-banner-live")
				assertContainsSubstring(t, ttBannerPausedLive.Texts(), "16:18:33 · Typed `npm test` into terminal", "paused-banner-live")

				if preset == PresetIDN4 {
					ttN4Paused := ui.NewTesterWith(a.renderN4HostOverlay, 660, 82, opts)
					assertElementFitsViewport(t, ttN4Paused, "AI MCP", 660, 82, "n4-overlay-paused")
					assertElementFitsViewport(t, ttN4Paused, tr("Resume"), 660, 82, "n4-overlay-paused")
					assertContainsSubstring(t, ttN4Paused.Texts(), loc.wantPaused, "n4-overlay-paused")
					assertContainsSubstring(t, ttN4Paused.Texts(), "16:18:33 · Typed `npm test` into terminal", "n4-overlay-paused")
				}

				ttDockPaused := ui.NewTesterWith(a.hostSessionOverlayView, hostSessionPanelWidth, hostSessionPanelCompactHeight, opts)
				assertElementFitsViewport(t, ttDockPaused, "AI MCP", hostSessionPanelWidth, hostSessionPanelCompactHeight, "dock-overlay-paused")
				assertElementFitsViewport(t, ttDockPaused, tr("Resume Remote Input"), hostSessionPanelWidth, hostSessionPanelCompactHeight, "dock-overlay-paused")
				assertContainsSubstring(t, ttDockPaused.Texts(), loc.wantPaused, "dock-overlay-paused")
			})
		}
	}
}

func TestHostAIMCPHeartbeatTrailUpdatesKeepLayoutHeightStable(t *testing.T) {
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	now := time.Now().Unix()

	mutations := []struct {
		name   string
		paused bool
		events []hostsession.AuditEvent
	}{
		{
			name:   "initial-fallback",
			paused: false,
			events: nil,
		},
		{
			name:   "short-action",
			paused: false,
			events: []hostsession.AuditEvent{{Timestamp: now, Kind: "mcp", Summary: "Screenshot"}},
		},
		{
			name:   "very-long-action",
			paused: false,
			events: []hostsession.AuditEvent{{
				Timestamp: now + 2,
				Kind:      "mcp",
				Summary:   "Clicked 'Confirm Production Rollout & Restart Service' inside Chrome window at (1420, 780) after scrolling 640px",
			}},
		},
		{
			name:   "paused-long-action",
			paused: true,
			events: []hostsession.AuditEvent{{
				Timestamp: now + 3,
				Kind:      "mcp",
				Summary:   "Clicked 'Confirm Production Rollout & Restart Service' inside Chrome window at (1420, 780) after scrolling 640px",
			}},
		},
		{
			name:   "paused-empty-fallback",
			paused: true,
			events: nil,
		},
	}

	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			a, _ := newTestHostAIMCPApp(t, "en")
			a.accountPrefs.ThemePreset = preset
			a.hostOverlayExpanded = true

			ttMain := ui.NewTesterWith(a.view, 1060, 700, opts)
			baseBannerKill := assertElementFitsViewport(t, ttMain, "Kill Switch", 1060, 700, preset+"-main")

			ttDock := ui.NewTesterWith(a.hostSessionOverlayView, hostSessionPanelWidth, hostSessionPanelCompactHeight, opts)
			baseDockKill := assertElementFitsViewport(t, ttDock, "Kill Switch", hostSessionPanelWidth, hostSessionPanelCompactHeight, preset+"-dock")

			var baseN4Kill ui.Rect
			if preset == PresetIDN4 {
				ttN4 := ui.NewTesterWith(a.renderN4HostOverlay, 660, 82, opts)
				baseN4Kill = assertElementFitsViewport(t, ttN4, "Kill Switch", 660, 82, "n4-overlay")
			}

			for i, step := range mutations {
				a.hostSession.Paused = step.paused
				a.hostSession.AuditEvents = step.events
				a.hostSession.RTTMs = float64(15 + i*7)

				ttStepMain := ui.NewTesterWith(a.view, 1060, 700, opts)
				curMainKill := assertElementFitsViewport(t, ttStepMain, "Kill Switch", 1060, 700, preset+"-main-"+step.name)
				if dy := math.Abs(float64(curMainKill.Y - baseBannerKill.Y)); dy > 0.5 {
					t.Fatalf("%s main banner jumped Y by %.2fpx on %s (base=%.2f cur=%.2f)", preset, dy, step.name, baseBannerKill.Y, curMainKill.Y)
				}

				ttStepDock := ui.NewTesterWith(a.hostSessionOverlayView, hostSessionPanelWidth, hostSessionPanelCompactHeight, opts)
				curDockKill := assertElementFitsViewport(t, ttStepDock, "Kill Switch", hostSessionPanelWidth, hostSessionPanelCompactHeight, preset+"-dock-"+step.name)
				if dy := math.Abs(float64(curDockKill.Y - baseDockKill.Y)); dy > 0.5 {
					t.Fatalf("%s dock overlay jumped Y by %.2fpx on %s (base=%.2f cur=%.2f)", preset, dy, step.name, baseDockKill.Y, curDockKill.Y)
				}

				if preset == PresetIDN4 {
					ttStepN4 := ui.NewTesterWith(a.renderN4HostOverlay, 660, 82, opts)
					curN4Kill := assertElementFitsViewport(t, ttStepN4, "Kill Switch", 660, 82, "n4-overlay-"+step.name)
					if dy := math.Abs(float64(curN4Kill.Y - baseN4Kill.Y)); dy > 0.5 {
						t.Fatalf("N4 floating overlay jumped Y by %.2fpx on %s (base=%.2f cur=%.2f)", dy, step.name, baseN4Kill.Y, curN4Kill.Y)
					}
				}
			}
		})
	}
}

func TestHostAIMCPCtrlAltPEmergencyShortcutTogglesPauseAcrossAllSurfaces(t *testing.T) {
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}

	surfaces := []struct {
		name   string
		preset string
		build  func(a *app) *ui.Tester
	}{
		{
			name:   "12t-main-banner",
			preset: PresetID12T,
			build:  func(a *app) *ui.Tester { return ui.NewTesterWith(a.view, 1060, 700, opts) },
		},
		{
			name:   "n4-main-banner",
			preset: PresetIDN4,
			build:  func(a *app) *ui.Tester { return ui.NewTesterWith(a.view, 1060, 700, opts) },
		},
		{
			name:   "floating-dock-collapsed",
			preset: PresetID12T,
			build: func(a *app) *ui.Tester {
				a.hostOverlayExpanded = false
				return ui.NewTesterWith(a.hostSessionOverlayView, hostSessionDockWidth, hostSessionDockHeight, opts)
			},
		},
		{
			name:   "floating-dock-expanded",
			preset: PresetID12T,
			build: func(a *app) *ui.Tester {
				a.hostOverlayExpanded = true
				return ui.NewTesterWith(a.hostSessionOverlayView, hostSessionPanelWidth, hostSessionPanelCompactHeight, opts)
			},
		},
		{
			name:   "n4-floating-overlay",
			preset: PresetIDN4,
			build:  func(a *app) *ui.Tester { return ui.NewTesterWith(a.renderN4HostOverlay, 660, 82, opts) },
		},
	}

	for _, sf := range surfaces {
		t.Run(sf.name, func(t *testing.T) {
			a, cmdDir := newTestHostAIMCPApp(t, "en")
			a.accountPrefs.ThemePreset = sf.preset

			tt := sf.build(a)
			if a.hostSession.Paused {
				t.Fatal("precondition: expected session initially unpaused")
			}

			// First Ctrl+Alt+P freezes remote mouse & keyboard input.
			tt.Key(ui.Ctrl|ui.Alt, ui.KeyP)
			if !a.hostSession.Paused {
				t.Fatalf("%s: expected first Ctrl+Alt+P to pause remote input", sf.name)
			}

			// Second Ctrl+Alt+P resumes remote mouse & keyboard input.
			tt.Key(ui.Ctrl|ui.Alt, ui.KeyP)
			if a.hostSession.Paused {
				t.Fatalf("%s: expected second Ctrl+Alt+P to resume remote input", sf.name)
			}

			cmds, err := hostsession.LoadQueuedCommands(cmdDir)
			if err != nil {
				t.Fatalf("%s: LoadQueuedCommands: %v", sf.name, err)
			}
			if len(cmds) != 2 {
				t.Fatalf("%s: queued commands count = %d, want 2 (%+v)", sf.name, len(cmds), cmds)
			}
			if cmds[0].Command.Action != hostsession.ActionPauseInput || cmds[0].Command.Enabled == nil || !*cmds[0].Command.Enabled {
				t.Fatalf("%s: first command = %+v, want ActionPauseInput(true)", sf.name, cmds[0].Command)
			}
			if cmds[1].Command.Action != hostsession.ActionResumeInput || cmds[1].Command.Enabled == nil || *cmds[1].Command.Enabled {
				t.Fatalf("%s: second command = %+v, want ActionResumeInput(false)", sf.name, cmds[1].Command)
			}
		})
	}

	t.Run("non-desktop sessions ignore Ctrl+Alt+P", func(t *testing.T) {
		for _, kind := range []string{
			protocol.SessionKindAgent,
			protocol.SessionKindShell,
			protocol.SessionKindFiles,
			protocol.SessionKindPortForward,
		} {
			a := &app{
				client:            client.New("http://127.0.0.1:0"),
				appearance:        appearanceLight,
				hostSessionActive: true,
				hostSession: hostsession.State{
					Active:         true,
					SessionID:      "sess-non-desktop-" + kind,
					SessionKind:    kind,
					ControllerName: "DeskPeer MCP",
					StartedAt:      time.Now().Unix(),
					UpdatedAt:      time.Now().Unix(),
				},
			}
			cmdPath := filepath.Join(t.TempDir(), "host-session-command.json")
			t.Setenv("DESKPEER_HOST_SESSION_COMMAND_PATH", cmdPath)
			a.accountPrefs.ThemePreset = PresetIDN4

			tt := ui.NewTesterWith(a.renderN4HostOverlay, 660, 82, opts)
			tt.Key(ui.Ctrl|ui.Alt, ui.KeyP)
			if a.hostSession.Paused {
				t.Fatalf("kind=%s: Ctrl+Alt+P must not pause non-desktop session", kind)
			}
			cmds, err := hostsession.LoadQueuedCommands(hostsession.CommandQueueDir(cmdPath))
			if err != nil || len(cmds) != 0 {
				t.Fatalf("kind=%s: expected 0 queued commands, got %+v err=%v", kind, cmds, err)
			}
		}
	})
}
