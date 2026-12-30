package main

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
)

func Test12TMyDevicesSquareGridCardsAreLargeAndSquare(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)

	for _, tc := range []struct {
		name string
		w    int
		h    int
	}{
		{name: "1060x920", w: 1060, h: 920},
		{name: "1280x820", w: 1280, h: 820},
		{name: "1440x900", w: 1440, h: 900},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "zh-Hans")
			a.accountPrefs.ThemePreset = "12t"
			a.activeNav = navFleet
			a.fleetListView = false
			a.devices = []client.Device{
				{ID: "r-1", Name: "ImmortalWRT", Platform: "linux", Role: "wol_relay", Online: true},
				{ID: "mac-1", Name: "macmini.local", Platform: "darwin", Role: "target", Online: true, GroupName: "家里"},
				{ID: "mob-1", Name: "OPPO PME110", Platform: "android", Role: "target", Online: false},
			}
			a.selected = "mac-1"

			tt := ui.NewTesterWith(a.view, tc.w, tc.h, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			matrixRight := float32(tc.w) - fleetInspectorWidth
			for _, devName := range []string{"ImmortalWRT", "macmini.local", "OPPO PME110"} {
				r, ok := tt.Find(devName)
				if !ok {
					t.Fatalf("missing grid card %q", devName)
				}
				if r.W < 260 || r.H < 260 {
					t.Fatalf("card %q too small: %.1fx%.1f (want >= 260x260)", devName, r.W, r.H)
				}
				if diff := math.Abs(float64(r.W - r.H)); diff > 1.5 {
					t.Fatalf("card %q is not square: %.1fx%.1f (diff %.1f)", devName, r.W, r.H, diff)
				}
				if r.X+r.W > matrixRight+1 {
					t.Fatalf("card %q overflows matrix right edge %.1f > %.1f", devName, r.X+r.W, matrixRight)
				}
			}
		})
	}
}

func Test12TMyDevicesOmitsImmediateConnectAndFourModes(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)

	a := newTestWorkbenchApp(t, "zh-Hans")
	a.accountPrefs.ThemePreset = "12t"
	a.activeNav = navFleet
	a.devices = []client.Device{
		{ID: "mac-1", Name: "macmini.local", Platform: "darwin", Role: "target", Online: true},
	}
	a.selected = "mac-1"

	tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	for _, forbidden := range []string{
		tr("Remote Desktop"),
		tr("AI Agent"),
		tr("Remote Shell"),
		tr("File Transfer"),
		tr("Connect Desktop"),
		tr("Connect now"),
	} {
		if tt.HasText(forbidden) {
			t.Fatalf("12T My Devices should not render %q (belongs in Workbench); texts=%v", forbidden, tt.Texts())
		}
	}

	// Verify Workbench still retains the 4 modes and Connect CTA.
	a.activeNav = navWorkspace
	tt.Frame()
	if !tt.HasText(tr("Remote Desktop")) || !tt.HasText(tr("Connect Desktop")) {
		t.Fatalf("12T Workbench must retain session modes and Connect Desktop CTA; texts=%v", tt.Texts())
	}
}

func Test12TAndN4MyDevicesAliasSaveAndAutoManualMAC(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	isolateThemeHooksForTest(t)

	var mu sync.Mutex
	var patches []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/api/v1/devices/") {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			patches = append(patches, body)
			mu.Unlock()
			resp := client.Device{
				ID:       "mac-1",
				Name:     "macmini.local",
				Platform: "darwin",
				Role:     "target",
				Online:   true,
				MACCandidates: []client.DeviceMACCandidate{
					{MAC: "70:85:C2:AA:BB:CC", Interface: "en0", IPv4: "192.168.1.10", Wired: true, Primary: true},
					{MAC: "AC:DE:48:11:22:33", Interface: "en1", IPv4: "192.168.1.20", Wired: false},
				},
			}
			if v, ok := body["name"].(string); ok && v != "" {
				resp.Name = v
			}
			if v, ok := body["group_name"].(string); ok {
				resp.GroupName = v
			}
			if v, ok := body["mac_address"].(string); ok {
				resp.MACAddress = v
			}
			if v, ok := body["auth_policy"].(string); ok {
				resp.AuthPolicy = v
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.setAPIClient(client.New(srv.URL))
	a.user = client.User{ID: "u-1", Email: "dev@example.com"}
	a.accountPrefs.ThemePreset = "12t"
	a.activeNav = navFleet
	a.devices = []client.Device{
		{
			ID:         "mac-1",
			Name:       "macmini.local",
			Platform:   "darwin",
			Role:       "target",
			Online:     true,
			MACAddress: "70:85:C2:AA:BB:CC",
			MACCandidates: []client.DeviceMACCandidate{
				{MAC: "70:85:C2:AA:BB:CC", Interface: "en0", IPv4: "192.168.1.10", Wired: true, Primary: true},
				{MAC: "AC:DE:48:11:22:33", Interface: "en1", IPv4: "192.168.1.20", Wired: false},
			},
		},
	}
	a.selected = "mac-1"

	tt := ui.NewTesterWith(func(c *ui.Context) {
		drain()
		a.view(c)
	}, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})

	// 1. Default MAC mode is Auto-detect and both detected adapters are shown and selectable.
	if a.fleetInspectorMACMode != fleetMACModeAuto {
		t.Fatalf("default MAC mode = %d, want Auto (%d)", a.fleetInspectorMACMode, fleetMACModeAuto)
	}
	if !tt.HasText(tr("Auto-detect")) || !tt.HasText(tr("Manual input")) {
		t.Fatalf("missing Auto-detect / Manual input switcher; texts=%v", tt.Texts())
	}
	if !tt.HasText("en0") || !tt.HasText("en1") {
		t.Fatalf("expected both auto-detected NICs en0 and en1; texts=%v", tt.Texts())
	}
	if err := tt.Click("en1 AC:DE:48:11:22:33"); err != nil {
		t.Fatalf("select second detected NIC: %v", err)
	}
	if a.fleetInspectorMAC != "AC:DE:48:11:22:33" {
		t.Fatalf("selecting en1 set fleetInspectorMAC=%q, want AC:DE:48:11:22:33", a.fleetInspectorMAC)
	}

	// 2. Alias inline Save button saves device Name cleanly.
	a.fleetInspectorName = "家里 Mac mini"
	tt.Frame()
	if err := tt.Click(tr("Save")); err != nil {
		t.Fatalf("click inline alias Save button: %v", err)
	}
	waitForPatchCount := func(want int) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			drain()
			mu.Lock()
			n := len(patches)
			mu.Unlock()
			if n >= want && !a.fleetInspectorSaving {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %d PATCH requests", want)
	}
	waitForPatchCount(1)
	if a.devices[0].Name != "家里 Mac mini" {
		t.Fatalf("alias save did not update device name: got %q", a.devices[0].Name)
	}

	// 3. Switch to Manual input, enter custom MAC, and save metadata.
	if err := tt.Click(tr("Manual input")); err != nil {
		t.Fatalf("click Manual input: %v", err)
	}
	if a.fleetInspectorMACMode != fleetMACModeManual {
		t.Fatalf("expected manual MAC mode after clicking Manual input, got %d", a.fleetInspectorMACMode)
	}
	a.fleetInspectorMAC = "11-22-33-44-55-aa"
	a.fleetInspectorGroup = "家里"
	tt.Frame()
	if err := tt.Click(tr("Save Device Metadata")); err != nil {
		t.Fatalf("click Save Device Metadata: %v", err)
	}
	waitForPatchCount(2)
	if a.devices[0].MACAddress != "11:22:33:44:55:AA" || a.devices[0].GroupName != "家里" {
		t.Fatalf("metadata save mismatch: mac=%q group=%q", a.devices[0].MACAddress, a.devices[0].GroupName)
	}
	// Custom MAC not in candidates keeps mode on Manual input when re-synced.
	if resolveDefaultMACMode(a.devices[0]) != fleetMACModeManual {
		t.Fatal("custom saved MAC should default inspector mode to Manual input")
	}

	// 4. Switch to N4 List Inspector edit mode and verify Alias + Auto/Manual MAC switcher.
	a.accountPrefs.ThemePreset = PresetIDN4
	a.fleetListView = true
	a.fleetInspectorEditing = "mac-1"
	a.fleetInspectorMACMode = fleetMACModeAuto
	tt.Frame()
	if !tt.HasText(tr("Device Alias")) || !tt.HasText(tr("Auto-detect")) || !tt.HasText(tr("Manual input")) {
		t.Fatalf("N4 inspector edit form missing Alias / Auto-detect / Manual input; texts=%v", tt.Texts())
	}
}

func TestDeviceAuthPolicyLabelsRenderedIn12TAndN4(t *testing.T) {
	isolateThemeHooksForTest(t)

	for _, locale := range []string{"en", "zh-Hans"} {
		for _, preset := range []string{PresetID12T, PresetIDN4} {
			for _, tc := range []struct {
				policy string
				wantEn string
				wantZh string
			}{
				{policy: "pin", wantEn: "Unattended", wantZh: "无人值守 PIN"},
				{policy: "attended", wantEn: "Approval", wantZh: "需确认"},
				{policy: "trusted", wantEn: "Trusted", wantZh: "信任直连"},
				{policy: "", wantEn: "Trusted", wantZh: "信任直连"},
			} {
				name := locale + "/" + preset + "/" + tc.policy
				if tc.policy == "" {
					name += "empty"
				}
				t.Run(name, func(t *testing.T) {
					setupSettingsTestLocale(t, locale)
					a := newTestWorkbenchApp(t, locale)
					a.accountPrefs.ThemePreset = preset
					a.activeNav = navFleet
					a.fleetListView = preset == PresetIDN4
					a.devices = []client.Device{
						{ID: "dev-1", Name: "PolicyHost", Platform: "linux", Role: "target", Online: true, AuthPolicy: tc.policy},
					}
					if preset == PresetIDN4 {
						a.selected = "dev-1"
					} else {
						a.selected = ""
					}

					tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
					want := tc.wantEn
					if locale == "zh-Hans" {
						want = tc.wantZh
					}
					texts := tt.Texts()
					if preset == PresetID12T {
						onlineLabel := "Online"
						if locale == "zh-Hans" {
							onlineLabel = "在线"
						}
						foundCardBadge := false
						for i := 0; i+2 < len(texts); i++ {
							if texts[i] == "Ed25519" && texts[i+1] == want && texts[i+2] == onlineLabel {
								foundCardBadge = true
								break
							}
						}
						if !foundCardBadge {
							t.Fatalf("locale=%s 12t policy=%q missing exact card footer badge [Ed25519 %q %q]; texts=%v", locale, tc.policy, want, onlineLabel, texts)
						}
					} else {
						foundExact := false
						for _, s := range texts {
							if s == want {
								foundExact = true
								break
							}
						}
						if !foundExact {
							t.Fatalf("locale=%s n4 policy=%q missing exact rendered label %q; texts=%v", locale, tc.policy, want, texts)
						}
					}
				})
			}
		}
	}
}
