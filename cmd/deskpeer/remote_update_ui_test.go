package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestRemoteUpdateFleetSummaryAndFiltering(t *testing.T) {
	a := newTestWorkbenchApp(t, "zh-Hans")
	origVer := appVersion
	appVersion = func() string { return "0.1.18" }
	t.Cleanup(func() { appVersion = origVer })

	a.localAgent.Configured = true
	a.localAgent.Registered = true
	a.localAgent.Email = a.user.Email
	a.localAgent.DeviceID = "local-1"
	a.devices = []client.Device{
		// Local host must be excluded
		{ID: "local-1", Name: "This PC", Platform: "darwin", Role: "target", Online: true, AppVersion: "0.1.10", RemoteUpdateCapable: true},
		// Outdated, online, remote-update-capable -> counts as outdated & updatable
		{ID: "win-1", Name: "Studio Win", Platform: "windows", Role: "target", Online: true, AppVersion: "0.1.15", RemoteUpdateCapable: true},
		// Outdated, online, currently downloading -> counts as outdated & updating, NOT updatable
		{
			ID: "mac-2", Name: "Build Mac", Platform: "darwin", Role: "target", Online: true, AppVersion: "0.1.16", RemoteUpdateCapable: true,
			UpdateStatus: &protocol.DeviceUpdateStatusPayload{
				DeviceID: "mac-2", Phase: protocol.RemoteUpdatePhaseDownloading, Progress: 60,
			},
		},
		// Outdated, offline -> counts as outdated, NOT updatable
		{ID: "linux-3", Name: "Lab Box", Platform: "linux", Role: "target", Online: false, AppVersion: "0.1.14", RemoteUpdateCapable: false},
		// Outdated, online, legacy (not remote-update-capable) -> counts as outdated, NOT updatable
		{ID: "win-legacy", Name: "Legacy Win", Platform: "windows", Role: "target", Online: true, AppVersion: "0.1.12", RemoteUpdateCapable: false},
		// Up-to-date host -> ignored
		{ID: "mac-new", Name: "Fresh Mac", Platform: "darwin", Role: "target", Online: true, AppVersion: "0.1.18", RemoteUpdateCapable: true},
		// External grant host -> excluded
		{ID: "ext-1", Name: "Friend PC", Platform: "windows", Role: "target", Online: true, AppVersion: "0.1.10", RemoteUpdateCapable: true, AccessScope: "external"},
		// Mobile controller -> excluded
		{ID: "phone-1", Name: "iPhone", Platform: "ios", Role: "controller", Online: true, AppVersion: "0.1.10"},
		// WoL relay (capable) -> counts as outdated & updatable
		{ID: "wol-capable", Name: "Router-New", Platform: "linux", Role: "wol_relay", Online: true, AppVersion: "0.1.15", RemoteUpdateCapable: true},
		// WoL relay (legacy, not yet remote-update-capable) -> counts as outdated, NOT updatable
		{ID: "wol-legacy", Name: "Router-Old", Platform: "linux", Role: "wol_relay", Online: true, AppVersion: "0.1.10", RemoteUpdateCapable: false},
	}

	summary := a.remoteUpdateFleetSummary()
	if summary.TargetVersion != "0.1.18" {
		t.Fatalf("TargetVersion = %q, want 0.1.18", summary.TargetVersion)
	}
	if summary.OutdatedCount != 6 {
		t.Fatalf("OutdatedCount = %d, want 6", summary.OutdatedCount)
	}
	if summary.UpdatableOnlineCount != 2 {
		t.Fatalf("UpdatableOnlineCount = %d, want 2", summary.UpdatableOnlineCount)
	}
	if summary.UpdatingCount != 1 {
		t.Fatalf("UpdatingCount = %d, want 1", summary.UpdatingCount)
	}
}

func TestRemoteUpdateUIRendersAcross12TN4AndMinimal(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)

	origVer := appVersion
	appVersion = func() string { return "0.1.18" }
	t.Cleanup(func() { appVersion = origVer })

	makeDevices := func() []client.Device {
		return []client.Device{
			{
				ID: "win-outdated", Name: "WinHost", Platform: "windows", Role: "target",
				Online: true, AppVersion: "0.1.15", RemoteUpdateCapable: true,
			},
			{
				ID: "mac-updating", Name: "MacHost", Platform: "darwin", Role: "target",
				Online: true, AppVersion: "0.1.16", RemoteUpdateCapable: true,
				UpdateStatus: &protocol.DeviceUpdateStatusPayload{
					DeviceID: "mac-updating", Phase: protocol.RemoteUpdatePhaseDownloading, Progress: 65,
				},
			},
		}
	}

	t.Run("12T-workbench-and-fleet", func(t *testing.T) {
		a := newTestWorkbenchApp(t, "zh-Hans")
		appVersion = func() string { return "0.1.18" }
		a.accountPrefs.ThemePreset = PresetID12T
		a.activeNav = navWorkspace
		a.devices = makeDevices()
		a.selected = "win-outdated"

		tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		if !tt.HasText("一键更新全部 (1)") {
			t.Fatalf("12T workbench missing batch update CTA; texts=%v", tt.Texts())
		}
		if !tt.HasText("更新至 v0.1.18") {
			t.Fatalf("12T workbench missing single-host update CTA; texts=%v", tt.Texts())
		}
		if !tt.HasText("更新中 65%") {
			t.Fatalf("12T workbench missing live download progress badge; texts=%v", tt.Texts())
		}

		a.activeNav = navFleet
		tt.Frame()
		if !tt.HasText("一键更新全部 (1)") {
			t.Fatalf("12T fleet missing batch update CTA; texts=%v", tt.Texts())
		}
		if !tt.HasText("更新至 v0.1.18") {
			t.Fatalf("12T fleet inspector missing single-host update CTA; texts=%v", tt.Texts())
		}
	})

	t.Run("N4-devices-list-and-carousel", func(t *testing.T) {
		a := newTestWorkbenchApp(t, "zh-Hans")
		appVersion = func() string { return "0.1.18" }
		a.accountPrefs.ThemePreset = PresetIDN4
		a.activeNav = navWorkspace
		a.devices = makeDevices()
		a.selected = "win-outdated"
		a.fleetListView = true

		tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		if !tt.HasText("一键更新全部 (1)") {
			t.Fatalf("N4 list view missing batch update CTA; texts=%v", tt.Texts())
		}
		if !tt.HasText("更新至 v0.1.18") {
			t.Fatalf("N4 inspector missing single-host update CTA; texts=%v", tt.Texts())
		}
		if !tt.HasText("更新中 65%") {
			t.Fatalf("N4 list missing live downloading progress; texts=%v", tt.Texts())
		}

		a.fleetListView = false
		tt.Frame()
		if !tt.HasText("一键更新全部 (1)") {
			t.Fatalf("N4 carousel view missing batch update CTA; texts=%v", tt.Texts())
		}
	})

	t.Run("Minimal-home-and-devices", func(t *testing.T) {
		a := newTestWorkbenchApp(t, "zh-Hans")
		appVersion = func() string { return "0.1.18" }
		a.accountPrefs.ThemePreset = PresetIDMinimal
		a.activeNav = navWorkspace
		a.devices = makeDevices()
		a.selected = "win-outdated"

		tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		if !tt.HasText("一键更新全部 (1)") {
			t.Fatalf("Minimal home missing batch update CTA; texts=%v", tt.Texts())
		}
		if !tt.HasText("更新至 v0.1.18") {
			t.Fatalf("Minimal hero missing single-host update CTA; texts=%v", tt.Texts())
		}

		a.activeNav = navFleet
		tt.Frame()
		if !tt.HasText("一键更新全部 (1)") {
			t.Fatalf("Minimal devices page missing batch update CTA; texts=%v", tt.Texts())
		}
	})
}

func TestRemoteUpdateTriggerAllAndLiveStatusSync(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)

	origVer := appVersion
	appVersion = func() string { return "0.1.18" }
	t.Cleanup(func() { appVersion = origVer })

	var mu sync.Mutex
	var gotPath string
	var gotTargetVer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPath = r.URL.Path
		var body struct {
			TargetVersion string `json:"target_version"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotTargetVer = body.TargetVersion
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(client.RemoteUpdateAllResponse{
			RequestID:  "req-batch-1",
			Dispatched: 1,
			Skipped:    0,
			Results: []client.RemoteUpdateDeviceResult{
				{
					RequestID:      "req-batch-1",
					DeviceID:       "win-1",
					DeviceName:     "WinHost",
					CurrentVersion: "0.1.15",
					Accepted:       true,
				},
			},
		})
	}))
	defer srv.Close()

	uiCh := make(chan func(), 64)
	drainUI := func() {
		for {
			select {
			case fn := <-uiCh:
				fn()
			default:
				return
			}
		}
	}
	a := newTestWorkbenchApp(t, "zh-Hans")
	appVersion = func() string { return "0.1.18" }
	a.updateFn = func(fn func()) {
		uiCh <- fn
	}
	a.client = client.New(srv.URL)
	a.client.SetTokens("test-token", "")
	a.devices = []client.Device{
		{ID: "win-1", Name: "WinHost", Platform: "windows", Role: "target", Online: true, AppVersion: "0.1.15", RemoteUpdateCapable: true},
	}

	a.triggerAllRemoteUpdates()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drainUI()
		mu.Lock()
		p := gotPath
		mu.Unlock()
		if p != "" && !a.remoteUpdateAllBusy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if gotPath != "/api/v1/devices/update-all" {
		t.Fatalf("got HTTP path %q, want /api/v1/devices/update-all", gotPath)
	}
	if gotTargetVer != buildinfo.NormalizeVersion("0.1.18") {
		t.Fatalf("got target_version %q, want 0.1.18", gotTargetVer)
	}
	if st := a.devices[0].UpdateStatus; st == nil || st.Phase != protocol.RemoteUpdatePhaseQueued {
		t.Fatalf("expected queued status after triggerAll, got %+v", st)
	}

	// Simulate live device.update.status push
	statusEnv, err := protocol.NewEnvelope(protocol.TypeDeviceUpdateStatus, "", "win-1", "", protocol.DeviceUpdateStatusPayload{
		RequestID:      "req-batch-1",
		DeviceID:       "win-1",
		Phase:          protocol.RemoteUpdatePhaseDownloading,
		CurrentVersion: "0.1.15",
		TargetVersion:  "0.1.18",
		Progress:       72,
	})
	if err != nil {
		t.Fatalf("build status envelope: %v", err)
	}
	a.handleAccountSyncEnvelope(statusEnv)
	drainUI()
	if st := a.devices[0].UpdateStatus; st == nil || st.Progress != 72 {
		t.Fatalf("expected progress 72, got %+v", st)
	}

	// Simulate presence.update after host restarts into v0.1.18
	presEnv, err := protocol.NewEnvelope(protocol.TypePresenceUpdate, "", "win-1", "", protocol.PresencePayload{
		DeviceID:            "win-1",
		Online:              true,
		AppVersion:          "0.1.18",
		RemoteUpdateCapable: true,
	})
	if err != nil {
		t.Fatalf("build presence envelope: %v", err)
	}
	a.handleAccountSyncEnvelope(presEnv)
	drainUI()
	if ver := a.devices[0].AppVersion; ver != "0.1.18" {
		t.Fatalf("expected AppVersion 0.1.18 after presence update, got %q", ver)
	}
	if st := a.devices[0].UpdateStatus; st != nil {
		t.Fatalf("expected UpdateStatus cleared after upgrading to latest version, got %+v", st)
	}
	// Mark quitting so background toast timer goroutines no-op cleanly before test exit.
	a.quitting.Store(true)
}

func TestRemoteUpdateWoLGatewayRendersAcross12TN4AndMinimal(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)

	origVer := appVersion
	appVersion = func() string { return "0.1.43" }
	t.Cleanup(func() { appVersion = origVer })

	makeDevices := func() []client.Device {
		return []client.Device{
			{
				ID: "wol-1", Name: "iStoreOS", Platform: "linux", Role: "wol_relay",
				Online: true, AppVersion: "0.1.42", RemoteUpdateCapable: true,
			},
		}
	}

	t.Run("12T-fleet-inspector", func(t *testing.T) {
		a := newTestWorkbenchApp(t, "zh-Hans")
		appVersion = func() string { return "0.1.43" }
		a.accountPrefs.ThemePreset = PresetID12T
		a.activeNav = navFleet
		a.devices = makeDevices()
		a.selected = "wol-1"

		tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		if !tt.HasText("一键更新全部 (1)") {
			t.Fatalf("12T fleet missing batch update CTA for WoL gateway; texts=%v", tt.Texts())
		}
		if !tt.HasText("更新至 v0.1.43") {
			t.Fatalf("12T fleet inspector missing single-gateway update CTA; texts=%v", tt.Texts())
		}
	})

	t.Run("N4-list-and-carousel", func(t *testing.T) {
		a := newTestWorkbenchApp(t, "zh-Hans")
		appVersion = func() string { return "0.1.43" }
		a.accountPrefs.ThemePreset = PresetIDN4
		a.activeNav = navWorkspace
		a.devices = makeDevices()
		a.selected = "wol-1"
		a.fleetListView = true

		tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		if !tt.HasText("一键更新全部 (1)") {
			t.Fatalf("N4 list missing batch update CTA for WoL gateway; texts=%v", tt.Texts())
		}
		if !tt.HasText("更新至 v0.1.43") {
			t.Fatalf("N4 list inspector missing single-gateway update CTA; texts=%v", tt.Texts())
		}

		a.fleetListView = false
		tt.Frame()
		if !tt.HasText("更新至 v0.1.43") {
			t.Fatalf("N4 carousel missing single-gateway update CTA; texts=%v", tt.Texts())
		}
	})

	t.Run("Minimal-home-and-devices", func(t *testing.T) {
		a := newTestWorkbenchApp(t, "zh-Hans")
		appVersion = func() string { return "0.1.43" }
		a.accountPrefs.ThemePreset = PresetIDMinimal
		a.activeNav = navWorkspace
		a.devices = makeDevices()
		a.selected = "wol-1"

		tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		if !tt.HasText("一键更新全部 (1)") {
			t.Fatalf("Minimal home missing batch update CTA for WoL gateway; texts=%v", tt.Texts())
		}
		if !tt.HasText("更新至 v0.1.43") {
			t.Fatalf("Minimal hero missing single-gateway update CTA; texts=%v", tt.Texts())
		}
	})
}

func TestRemoteUpdateSuppressedOnDevBuild(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)

	for _, tc := range []struct {
		name    string
		isDev   bool
		version string
	}{
		{name: "appIsDev-true", isDev: true, version: "0.1.52"},
		{name: "version-suffix-dev", isDev: false, version: "0.1.52-dev"},
		{name: "version-bare-dev", isDev: false, version: "dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			httpHits := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				httpHits++
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer srv.Close()

			for _, preset := range []string{PresetID12T, PresetIDN4, PresetIDMinimal} {
				a := newTestWorkbenchApp(t, "zh-Hans")
				origVer, origDev := appVersion, appIsDev
				appVersion = func() string { return tc.version }
				appIsDev = func() bool { return tc.isDev }
				t.Cleanup(func() {
					appVersion = origVer
					appIsDev = origDev
				})

				a.accountPrefs.ThemePreset = preset
				a.activeNav = navWorkspace
				a.availableUpdateVersion = "0.1.52"
				a.client = client.New(srv.URL)
				a.client.SetTokens("tok", "")
				a.devices = []client.Device{
					{
						ID: "win-1", Name: "DESKTOP-P68O8P6", Platform: "windows", Role: "target",
						Online: true, AppVersion: "0.1.51", RemoteUpdateCapable: true,
					},
					{
						ID: "wol-1", Name: "ImmortalWRT", Platform: "linux", Role: "wol_relay",
						Online: true, AppVersion: "0.1.51", RemoteUpdateCapable: true,
					},
				}
				a.selected = "win-1"

				if got := a.latestKnownHostVersion(); got != "" {
					t.Fatalf("preset=%s latestKnownHostVersion() = %q, want empty on dev build", preset, got)
				}
				if a.isRemoteHostOutdated(a.devices[0]) {
					t.Fatalf("preset=%s isRemoteHostOutdated should be false on dev build", preset)
				}
				summary := a.remoteUpdateFleetSummary()
				if summary.OutdatedCount != 0 || summary.UpdatableOnlineCount != 0 || summary.TargetVersion != "" {
					t.Fatalf("preset=%s dev build summary = %+v, want zero outdated/updatable and empty target", preset, summary)
				}

				tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
				for _, forbidden := range []string{"一键更新全部 (2)", "更新至 v0.1.52", "可更新", "发现 2 台被控端有新版本"} {
					if tt.HasText(forbidden) {
						t.Fatalf("preset=%s dev build must not show %q; texts=%v", preset, forbidden, tt.Texts())
					}
				}

				a.triggerSingleRemoteUpdate("win-1")
				a.triggerAllRemoteUpdates()
				a.quitting.Store(true)
			}
			time.Sleep(50 * time.Millisecond)
			if httpHits != 0 {
				t.Fatalf("dev build dispatched %d remote update HTTP requests, want 0", httpHits)
			}
		})
	}
}
