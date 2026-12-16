package main

import (
	"encoding/json"
	"fmt"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/protocol"
)

func multiMonitorTestDisplays() []protocol.MonitorInfo {
	return []protocol.MonitorInfo{
		{ID: 0, Name: "Display 1", Width: 1920, Height: 1080, RefreshRate: 60, Primary: true},
		{ID: 1, Name: "Display 2", Width: 2560, Height: 1440, RefreshRate: 60},
	}
}

func newMonitorTabTestSession(a *app, id, name string, monitors []protocol.MonitorInfo, sent *[]protocol.ControlMessage) *controllerSession {
	cs := newTestTabSession(a, id, "dev-"+id, name, protocol.SessionKindDesktop)
	cs.targetPlatform = "darwin"
	cs.bitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720)))
	cs.monitors = append([]protocol.MonitorInfo(nil), monitors...)
	if len(monitors) > 0 {
		cs.selectedMonitor = monitors[0].ID
	}
	cs.resolutionPresets = []protocol.ResolutionPreset{
		{Name: "Native (1920x1080)", Width: 1920, Height: 1080},
		{Name: "720p", Width: 1280, Height: 720},
	}
	cs.videoFPSIndex = 1
	cs.controlSendFn = func(msg protocol.ControlMessage) error {
		if sent != nil {
			*sent = append(*sent, msg)
		}
		return nil
	}
	return cs
}

func hasControlMonitorSelect(msgs []protocol.ControlMessage, monitorID int) bool {
	for _, msg := range msgs {
		if msg.Type == protocol.ControlSelectMonitor && msg.MonitorID == monitorID {
			return true
		}
	}
	return false
}

func TestMultiMonitorDesktopSessionShowsDisplayTabsAcrossThemes(t *testing.T) {
	monitors := multiMonitorTestDisplays()
	for _, preset := range []string{PresetID12T, PresetIDN4, PresetIDMinimal} {
		t.Run(preset, func(t *testing.T) {
			setupSettingsTestLocale(t, "en")
			isolateThemeHooksForTest(t)

			a := newSettingsTestApp(appearanceLight)
			a.user.ID = ""
			a.accountPrefs.ThemePreset = preset
			var sent []protocol.ControlMessage
			cs := newMonitorTabTestSession(a, "sess-multi", "macmini.local", monitors, &sent)
			a.addSessionTab(cs, "")

			tabs := a.buildSessionTabsState()
			if len(tabs.Items) != 2 || tabs.SessionCount != 1 {
				t.Fatalf("%s: tabs = %+v, want 2 display tabs for 1 session", preset, tabs)
			}
			wantTitles := []string{"Display 1", "Display 2"}
			for i, want := range wantTitles {
				item := tabs.Items[i]
				if item.Title != want || !item.IsMonitor || item.MonitorID != i || item.SessionID != cs.id ||
					item.ID != sessionMonitorTabID(cs.id, i) {
					t.Fatalf("%s: tab[%d] = %+v, want monitor tab %q", preset, i, item, want)
				}
			}
			if tabs.ActiveID != sessionMonitorTabID(cs.id, 0) || tabs.ActiveSessionID != cs.id ||
				!tabs.Items[0].Active || tabs.Items[1].Active {
				t.Fatalf("%s: initial active tab state = %+v", preset, tabs)
			}

			tt := ui.NewTesterWith(a.sessionView, 1280, 800, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: true},
			})
			for _, title := range wantTitles {
				if _, ok := tt.Find(title); !ok {
					t.Fatalf("%s: display tab %q not rendered; texts=%v", preset, title, tt.Texts())
				}
			}

			if err := tt.Click("Display 2"); err != nil {
				t.Fatalf("%s: click Display 2 tab: %v", preset, err)
			}
			tt.Frame()
			if cs.selectedMonitor != 1 {
				t.Fatalf("%s: selectedMonitor after clicking Display 2 = %d, want 1", preset, cs.selectedMonitor)
			}
			if a.session != cs || len(a.sessions) != 1 {
				t.Fatalf("%s: display tab switch changed sessions: active=%v sessions=%d", preset, a.session != nil, len(a.sessions))
			}
			if !hasControlMonitorSelect(sent, 1) {
				t.Fatalf("%s: ControlSelectMonitor(1) not sent after Display 2 tab click: %+v", preset, sent)
			}
			tabs = a.buildSessionTabsState()
			if tabs.ActiveID != sessionMonitorTabID(cs.id, 1) || !tabs.Items[1].Active || tabs.Items[0].Active {
				t.Fatalf("%s: active tab after Display 2 click = %+v", preset, tabs)
			}

			if err := tt.Click("Display 1"); err != nil {
				t.Fatalf("%s: click Display 1 tab: %v", preset, err)
			}
			tt.Frame()
			if cs.selectedMonitor != 0 {
				t.Fatalf("%s: selectedMonitor after clicking Display 1 = %d, want 0", preset, cs.selectedMonitor)
			}
			tabs = a.buildSessionTabsState()
			if tabs.ActiveID != sessionMonitorTabID(cs.id, 0) || !tabs.Items[0].Active || tabs.Items[1].Active {
				t.Fatalf("%s: active tab after Display 1 click = %+v", preset, tabs)
			}
		})
	}
}

func TestDisplayPopoverNoLongerRendersMonitorPickerAcrossThemes(t *testing.T) {
	monitors := multiMonitorTestDisplays()
	for _, preset := range []string{PresetID12T, PresetIDN4, PresetIDMinimal} {
		t.Run(preset, func(t *testing.T) {
			setupSettingsTestLocale(t, "en")
			isolateThemeHooksForTest(t)

			a := newSettingsTestApp(appearanceLight)
			a.user.ID = ""
			a.accountPrefs.ThemePreset = preset
			cs := newMonitorTabTestSession(a, "sess-display-menu", "macmini.local", monitors, nil)
			a.addSessionTab(cs, "")

			tt := ui.NewTesterWith(a.sessionView, 1280, 800, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: true},
			})
			openLabel := "Display settings"
			heading := "Scaling"
			if preset == PresetIDN4 {
				openLabel = "Display"
				heading = "Display & quality"
			}
			if err := tt.Click(openLabel); err != nil {
				t.Fatalf("%s: open Display menu: %v", preset, err)
			}
			tt.Frame()
			if !tt.HasText(heading) || !tt.HasText("Frame rate") {
				t.Fatalf("%s: Display quality controls missing after menu open; texts=%v", preset, tt.Texts())
			}
			for _, forbidden := range []string{"1920x1080 · 60 Hz", "1 · 1920x1080", "Display 1 (1920x1080)"} {
				if tt.HasText(forbidden) {
					t.Fatalf("%s: stale monitor picker row %q still rendered in Display menu", preset, forbidden)
				}
			}
		})
	}
}

func TestControlMonitorsRefreshesDisplayTabsAndFollowsPrimary(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	a := &app{}
	var sent []protocol.ControlMessage
	cs := newMonitorTabTestSession(a, "sess-monitors", "macmini.local", nil, &sent)
	a.addSessionTab(cs, "")
	cs.selectedMonitor = -1

	if tabs := a.buildSessionTabsState(); len(tabs.Items) != 1 || tabs.Items[0].ID != cs.id || tabs.Items[0].IsMonitor {
		t.Fatalf("initial single-display tabs = %+v, want one session tab", tabs)
	}

	before := a.tabsVersion.Load()
	payload, err := json.Marshal(protocol.ControlMessage{
		Type: protocol.ControlMonitors,
		Monitors: []protocol.MonitorInfo{
			{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60},
			{ID: 1, Width: 2560, Height: 1440, RefreshRate: 60, Primary: true},
		},
	})
	if err != nil {
		t.Fatalf("marshal ControlMonitors: %v", err)
	}
	cs.handleControl(payload)
	if a.tabsVersion.Load() == before {
		t.Fatal("ControlMonitors did not bump tabsVersion for the active session")
	}
	if cs.selectedMonitor != 1 {
		t.Fatalf("selectedMonitor after primary ControlMonitors = %d, want 1", cs.selectedMonitor)
	}
	if !hasControlMonitorSelect(sent, 1) {
		t.Fatalf("primary display not requested from host: %+v", sent)
	}
	tabs := a.buildSessionTabsState()
	if len(tabs.Items) != 2 || tabs.ActiveID != sessionMonitorTabID(cs.id, 1) ||
		!tabs.Items[1].Active || tabs.Items[0].Active || tabs.SessionCount != 1 {
		t.Fatalf("tabs after ControlMonitors = %+v, want Display 2 active", tabs)
	}

	singlePayload, err := json.Marshal(protocol.ControlMessage{
		Type:     protocol.ControlMonitors,
		Monitors: []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
	})
	if err != nil {
		t.Fatalf("marshal single ControlMonitors: %v", err)
	}
	cs.handleControl(singlePayload)
	tabs = a.buildSessionTabsState()
	if len(tabs.Items) != 1 || tabs.Items[0].ID != cs.id || tabs.Items[0].IsMonitor || !tabs.Items[0].Active {
		t.Fatalf("tabs after collapsing to one display = %+v, want one host tab", tabs)
	}

	cs.monitors = multiMonitorTestDisplays()
	cs.ended.Store(true)
	tabs = a.buildSessionTabsState()
	if len(tabs.Items) != 1 || tabs.Items[0].ID != cs.id || tabs.Items[0].IsMonitor {
		t.Fatalf("ended multi-monitor session tabs = %+v, want one host tab", tabs)
	}
}

func TestMultiMonitorTabAudioAndCloseMapToOwningSession(t *testing.T) {
	monitors := multiMonitorTestDisplays()
	for _, preset := range []string{PresetID12T, PresetIDN4, PresetIDMinimal} {
		t.Run(preset, func(t *testing.T) {
			setupSettingsTestLocale(t, "en")
			isolateThemeHooksForTest(t)

			a := newSettingsTestApp(appearanceLight)
			a.user.ID = ""
			a.accountPrefs.ThemePreset = preset
			player := &stubAudioPlayer{}
			cs := newMonitorTabTestSession(a, "sess-audio", "macmini.local", monitors, nil)
			cs.systemPlayer = player
			a.addSessionTab(cs, "")

			tt := ui.NewTesterWith(a.sessionView, 1280, 800, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: true},
			})
			if err := tt.Click("Mute tab Display 2"); err != nil {
				t.Fatalf("%s: click Display 2 audio button: %v", preset, err)
			}
			tt.Frame()
			if !player.isMuted() {
				t.Fatalf("%s: Display 2 tab audio toggle did not mute owning session", preset)
			}
			if cs.selectedMonitor != 0 {
				t.Fatalf("%s: audio toggle changed display to %d", preset, cs.selectedMonitor)
			}

			if err := tt.Click("Close session Display 1"); err != nil {
				t.Fatalf("%s: close display tab: %v", preset, err)
			}
			tt.Frame()
			if len(a.sessions) != 0 || a.session != nil {
				t.Fatalf("%s: closing a display tab left session state behind (sessions=%d active=%v)", preset, len(a.sessions), a.session != nil)
			}
		})
	}
}

func TestCloseAllTabsModalCountsSessionsNotDisplayTabs(t *testing.T) {
	monitors := multiMonitorTestDisplays()
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			setupSettingsTestLocale(t, "en")
			isolateThemeHooksForTest(t)

			a := newSettingsTestApp(appearanceLight)
			a.user.ID = ""
			a.accountPrefs.ThemePreset = preset
			desktop := newMonitorTabTestSession(a, "sess-desktop", "macmini.local", monitors, nil)
			shell := newTestTabSession(a, "sess-shell", "dev-shell", "build-host", protocol.SessionKindShell)
			a.addSessionTab(desktop, "")
			a.addSessionTab(shell, "")
			a.sessionClosePromptOpen = true
			a.tabsVersion.Add(1)

			tabs := a.buildSessionTabsState()
			if len(tabs.Items) != 3 || tabs.SessionCount != 2 {
				t.Fatalf("%s: tabs = %d sessions=%d, want 3 visual tabs / 2 sessions", preset, len(tabs.Items), tabs.SessionCount)
			}
			if tabs.Items[0].Title != "macmini.local · Display 1" || tabs.Items[1].Title != "macmini.local · Display 2" {
				t.Fatalf("%s: multi-session display tab titles lost host prefix: %+v", preset, tabs.Items[:2])
			}
			tt := ui.NewTesterWith(a.sessionView, 1280, 800, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: true},
			})
			want := fmt.Sprintf("You currently have %d open remote sessions. Closing this window will disconnect all of them.", 2)
			if !tt.HasText(want) {
				t.Fatalf("%s: close-all modal did not report 2 sessions; texts=%v", preset, tt.Texts())
			}
		})
	}
}

func TestSelectingBackgroundDisplayTabActivatesSessionAndDisplay(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	a := &app{}
	desktop := newMonitorTabTestSession(a, "sess-background", "macmini.local", multiMonitorTestDisplays(), nil)
	shell := newTestTabSession(a, "sess-active-shell", "dev-shell", "build-host", protocol.SessionKindShell)
	a.addSessionTab(desktop, "")
	a.addSessionTab(shell, "")
	if a.session != shell {
		t.Fatal("expected shell session active before clicking background display tab")
	}

	a.selectSessionTab(sessionMonitorTabID(desktop.id, 1))
	if a.session != desktop || desktop.selectedMonitor != 1 || !desktop.isActiveTab() || shell.isActiveTab() {
		t.Fatalf("background display tab switch: active=%v selected=%d", a.session == desktop, desktop.selectedMonitor)
	}
	tabs := a.buildSessionTabsState()
	if tabs.ActiveSessionID != desktop.id || tabs.ActiveID != sessionMonitorTabID(desktop.id, 1) {
		t.Fatalf("active tab identity after background display click = %+v", tabs)
	}
}

func TestMultiMonitorDisplayTabsWorkInFullscreenCapsules(t *testing.T) {
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		for _, side := range []bool{false, true} {
			name := preset + "_floating"
			if side {
				name = preset + "_side"
			}
			t.Run(name, func(t *testing.T) {
				fs := true
				a, cs := newFullscreenChromeTestApp(t, preset, &fs)
				cs.monitors = multiMonitorTestDisplays()
				cs.selectedMonitor = 0
				var sent []protocol.ControlMessage
				cs.controlSendFn = func(msg protocol.ControlMessage) error {
					sent = append(sent, msg)
					return nil
				}
				if side {
					a.fullscreenHandleEdge = uibridge.FullscreenHandleEdgeLeft
					a.fullscreenHandlePos = 0.45
					a.fullscreenHandlePosInit = true
				}
				tester := ui.NewTester(a.sessionView, 1280, 800)
				if err := tester.Click("Show top bar"); err != nil {
					t.Fatalf("%s: open fullscreen capsule: %v", name, err)
				}
				tester.Frame()
				if err := tester.Click("Display 2"); err != nil {
					t.Fatalf("%s: click Display 2 tab in fullscreen capsule: %v", name, err)
				}
				tester.Frame()
				if cs.selectedMonitor != 1 || a.session != cs {
					t.Fatalf("%s: fullscreen display click selected=%d activeSameSession=%v", name, cs.selectedMonitor, a.session == cs)
				}
				if !hasControlMonitorSelect(sent, 1) {
					t.Fatalf("%s: fullscreen tab click did not send ControlSelectMonitor(1): %+v", name, sent)
				}
			})
		}
	}
}
