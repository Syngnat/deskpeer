package main

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/netlink"
	"syngnat.top/deskpeer/internal/winlock"
)

func setupSettingsTestLocale(t *testing.T, tag string) {
	t.Helper()
	origLocale, origChosen, origSet, origVersion, origIsDev := appLocale, appChosenLocale, appSetLocale, appVersion, appIsDev
	t.Cleanup(func() {
		appLocale = origLocale
		appChosenLocale = origChosen
		appSetLocale = origSet
		appVersion = origVersion
		appIsDev = origIsDev
	})
	appLocale = func() string { return tag }
	appChosenLocale = func() string { return tag }
	appSetLocale = func(string) {}
	appVersion = func() string { return "0.0.2" }
	appIsDev = func() bool { return false }
}

func newSettingsTestApp(appearance int) *app {
	return &app{
		client:                 client.New(defaultServerURL),
		appearance:             appearance,
		activeNav:              navSettings,
		localUnattendedEnabled: true,
		user:                   client.User{ID: "u-1", Email: "tester@example.com"},
		identity:               &identity.Identity{DeviceID: "dev-controller-0000"},
		localLink:              netlink.LinkInfo{Interface: "en0", SpeedMbps: 1000, Detected: true},
		localLinkLoaded:        true,
		settingsBitrateMbps:    500,
		signalOnline:           true,
		signalRTTMs:            28,
		serverURLInput:         "",
		accountPrefs:           client.DefaultAccountPreferences(),
	}
}

func TestNormalizeSettingsCategory(t *testing.T) {
	origOS := currentSettingsOS
	t.Cleanup(func() { currentSettingsOS = origOS })

	currentSettingsOS = func() string { return "darwin" }
	for _, tc := range []struct {
		in   int
		want int
	}{
		{settingsCatAppearance, settingsCatAppearance},
		{settingsCatShortcuts, settingsCatShortcuts},
		{settingsCatNetwork, settingsCatNetwork},
		{settingsCatSecurity, settingsCatSecurity},
		{settingsCatPortForward, settingsCatPortForward},
		{settingsCatAIAgent, settingsCatAIAgent},
		{settingsCatMacPermissions, settingsCatMacPermissions},
		{-1, settingsCatAppearance},
		{-99, settingsCatAppearance},
		{7, settingsCatAppearance},
		{99, settingsCatAppearance},
	} {
		if got := normalizeSettingsCategory(tc.in); got != tc.want {
			t.Fatalf("darwin normalizeSettingsCategory(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}

	for _, osName := range []string{"windows", "linux"} {
		currentSettingsOS = func() string { return osName }
		if got := normalizeSettingsCategory(settingsCatMacPermissions); got != settingsCatAppearance {
			t.Fatalf("%s normalizeSettingsCategory(settingsCatMacPermissions) = %d, want %d", osName, got, settingsCatAppearance)
		}
	}
}

func TestSettingsViewDefaultAndOutOfRangeFallback(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	for _, initialCat := range []int{settingsCatAppearance, -1, 99} {
		a := newSettingsTestApp(appearanceLight)
		a.settingsCategory = initialCat
		tt := ui.NewTester(a.view, 1280, 800)

		if !tt.HasText("Theme Preset & Account Sync") {
			t.Fatalf("cat=%d: expected Appearance & Language control 'Theme Preset & Account Sync'", initialCat)
		}
		if !tt.HasText("Appearance & Display Language") {
			t.Fatalf("cat=%d: expected 'Appearance & Display Language'", initialCat)
		}
		for _, absent := range []string{
			"Video & Channels",
			"Session Channels & Display",
			"Preferred Video Codec",
			"Bitrate Cap",
			"Pre-connect Channels",
			"Signaling Server",
			"Window & Tray Behavior",
			"Identity & Unattended Access",
			"Privacy, Lock & Startup",
		} {
			if tt.HasText(absent) {
				t.Fatalf("cat=%d: unexpected control %q rendered in Appearance category", initialCat, absent)
			}
		}
	}
}

func TestSettingsViewSidebarCategorySwitching(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	a := newSettingsTestApp(appearanceDark)
	tt := ui.NewTester(a.view, 1280, 800)

	if _, ok := tt.Find("Video & Channels"); ok {
		t.Fatalf("Video & Channels category should be removed from Settings; texts=%v", tt.Texts())
	}
	if tt.HasText("Session Channels & Display") || tt.HasText("Pre-connect Channels") {
		t.Fatalf("removed Video & Channels settings content should not render; texts=%v", tt.Texts())
	}

	cases := []struct {
		navLabel    string
		wantCat     int
		wantPresent []string
		wantAbsent  []string
	}{
		{
			navLabel:    "Shortcuts & Keyboard",
			wantCat:     settingsCatShortcuts,
			wantPresent: []string{"Keyboard & Interception Policy", "Remote Session Shortcuts", "Toggle Full Screen"},
			wantAbsent:  []string{"Theme Preset & Account Sync", "Session Channels & Display", "Signaling Server", "Identity & Unattended Access"},
		},
		{
			navLabel:    "Network & Window",
			wantCat:     settingsCatNetwork,
			wantPresent: []string{"Signaling Server", "Window & Tray Behavior", "Update Download Proxy"},
			wantAbsent:  []string{"Theme Preset & Account Sync", "Session Channels & Display", "Identity & Unattended Access", "P2P direct by default; TURN is only enabled manually.", "TURN relay node"},
		},
		{
			navLabel:    "Security & Host",
			wantCat:     settingsCatSecurity,
			wantPresent: []string{"Identity & Unattended Access", "Privacy, Lock & Startup", "Host privacy blackout screen"},
			wantAbsent:  []string{"Theme Preset & Account Sync", "Session Channels & Display", "Signaling Server", "Global Mapping Rules"},
		},
		{
			navLabel:    "Port forwarding",
			wantCat:     settingsCatPortForward,
			wantPresent: []string{"Host Port Forwarding Permissions", "Active Port Forwarding Tunnels", "Global Mapping Rules"},
			wantAbsent:  []string{"Theme Preset & Account Sync", "Signaling Server", "Identity & Unattended Access", "Reset Defaults", "Save & Sync to Account"},
		},
		{
			navLabel:    "Appearance & Language",
			wantCat:     settingsCatAppearance,
			wantPresent: []string{"Theme Preset & Account Sync", "Appearance & Display Language", "Android auto-follows account preset changes."},
			wantAbsent:  []string{"Session Channels & Display", "Signaling Server", "Identity & Unattended Access"},
		},
	}

	for _, tc := range cases {
		if err := tt.Click(tc.navLabel); err != nil {
			t.Fatalf("click %q: %v", tc.navLabel, err)
		}
		if a.settingsCategory != tc.wantCat {
			t.Fatalf("after clicking %q: settingsCategory = %d, want %d", tc.navLabel, a.settingsCategory, tc.wantCat)
		}
		for _, text := range tc.wantPresent {
			if !tt.HasText(text) {
				t.Fatalf("category %q: missing expected text %q", tc.navLabel, text)
			}
		}
		for _, text := range tc.wantAbsent {
			if tt.HasText(text) {
				t.Fatalf("category %q: unexpected text %q from another category", tc.navLabel, text)
			}
		}
	}
}

func TestSettingsViewRenderPreviews(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	outDir := os.Getenv("DESKPEER_UI_PREVIEW_DIR")

	sizes := []struct {
		label string
		w, h  int
	}{
		{"1280", 1280, 800},
		{"1060", 1060, 700},
	}
	modes := []struct {
		suffix string
		mode   int
	}{
		{"light", appearanceLight},
		{"dark", appearanceDark},
	}
	cats := []int{
		settingsCatAppearance,
		settingsCatShortcuts,
		settingsCatNetwork,
		settingsCatSecurity,
	}

	for _, cat := range cats {
		for _, sz := range sizes {
			for _, m := range modes {
				a := newSettingsTestApp(m.mode)
				a.settingsCategory = cat
				img := ui.Render(a.view, sz.w, sz.h, 2)
				if img == nil || img.Bounds().Dx() == 0 || img.Bounds().Dy() == 0 {
					t.Fatalf("render cat=%d size=%s mode=%s produced empty image", cat, sz.label, m.suffix)
				}
				if outDir == "" {
					continue
				}
				if err := os.MkdirAll(outDir, 0o755); err != nil {
					t.Fatalf("mkdir %s: %v", outDir, err)
				}
				name := filepath.Join(outDir, "settings_cat"+string(rune('0'+cat))+"_"+sz.label+"_"+m.suffix+".png")
				f, err := os.Create(name)
				if err != nil {
					t.Fatalf("create %s: %v", name, err)
				}
				if err := png.Encode(f, img); err != nil {
					_ = f.Close()
					t.Fatalf("encode %s: %v", name, err)
				}
				_ = f.Close()
			}
		}
	}
}

func TestDefaultServerURLHiddenInLoginAndSettingsUI(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	if got := signalingDisplayHost(defaultServerURL); got != "Default server" {
		t.Fatalf("signalingDisplayHost(default) = %q, want %q", got, "Default server")
	}
	if got := signalingDisplayHost(""); got != "Default server" {
		t.Fatalf("signalingDisplayHost(\"\") = %q, want %q", got, "Default server")
	}
	if got := signalingDisplayHost("https://custom.example:8443"); got != "custom.example" {
		t.Fatalf("signalingDisplayHost(custom) = %q, want %q", got, "custom.example")
	}

	t.Setenv("DESKPEER_UI_PREFS_PATH", filepath.Join(t.TempDir(), "ui-prefs.json"))
	t.Setenv("DESKPEER_HOST_POLICY_PATH", filepath.Join(t.TempDir(), "host-policy.json"))
	a := newSettingsTestApp(appearanceDark)
	a.settingsCategory = settingsCatNetwork
	a.initLocalUIPrefs("")
	if a.serverURLInput != "" {
		t.Fatalf("serverURLInput = %q, want empty for default server", a.serverURLInput)
	}
	if got := a.apiClient().BaseURL(); got != defaultServerURL {
		t.Fatalf("BaseURL() = %q, want %q", got, defaultServerURL)
	}

	settingsTester := ui.NewTester(a.view, 1280, 800)
	if settingsTester.HasText("43.139.148.5") {
		t.Fatal("default server hostname leaked into Settings UI")
	}
	if !settingsTester.HasText("Default server") {
		t.Fatal("expected 'Default server' label in Settings sidebar")
	}

	loginApp := &app{
		client:      client.New(defaultServerURL),
		appearance:  appearanceDark,
		signalRTTMs: 42,
	}
	loginApp.initLocalUIPrefs("")
	loginTester := ui.NewTester(loginApp.view, 1280, 800)
	if loginTester.HasText("43.139.148.5") {
		t.Fatal("default server hostname leaked into Login UI")
	}

	customApp := newSettingsTestApp(appearanceDark)
	customApp.settingsCategory = settingsCatNetwork
	customApp.setAPIClient(client.New("https://custom.example:8443"))
	customApp.serverURLInput = "https://custom.example:8443"
	customTester := ui.NewTester(customApp.view, 1280, 800)
	if !customTester.HasText("custom.example") {
		t.Fatal("expected custom server host in Settings sidebar")
	}

	switchApp := &app{
		client: client.New(defaultServerURL),
	}
	switchApp.quitting.Store(true)
	switchApp.initLocalUIPrefs("")
	switchApp.applyServerURL("https://custom.example:8443")
	if switchApp.serverURLInput != "https://custom.example:8443" || switchApp.localPrefs.ServerURL != "https://custom.example:8443" {
		t.Fatalf("custom server not retained: input=%q pref=%q", switchApp.serverURLInput, switchApp.localPrefs.ServerURL)
	}
	if got := switchApp.apiClient().BaseURL(); got != "https://custom.example:8443" {
		t.Fatalf("custom BaseURL() = %q", got)
	}

	switchApp.applyServerURL("")
	if switchApp.serverURLInput != "" || switchApp.localPrefs.ServerURL != "" {
		t.Fatalf("clearing server URL did not reset display/pref: input=%q pref=%q", switchApp.serverURLInput, switchApp.localPrefs.ServerURL)
	}
	if got := switchApp.apiClient().BaseURL(); got != defaultServerURL {
		t.Fatalf("cleared BaseURL() = %q, want %q", got, defaultServerURL)
	}
	if got := formatSignalRTTBadge(42, ""); got != "42 ms" {
		t.Fatalf("formatSignalRTTBadge(42, \"\") = %q, want \"42 ms\"", got)
	}
	if got := formatSignalRTTBadge(42, "HKG"); got != "42 ms · HKG" {
		t.Fatalf("formatSignalRTTBadge(42, \"HKG\") = %q, want \"42 ms · HKG\"", got)
	}
}

func TestSyncHostAutoLockPolicyPreservesOtherFlags(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	prevSupported := privacyCurtainSupported
	privacyCurtainSupported = func() bool { return true }
	t.Cleanup(func() { privacyCurtainSupported = prevSupported })
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "host-policy.json")
	prefsPath := filepath.Join(dir, "ui-prefs.json")
	t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)
	t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)

	a := newSettingsTestApp(appearanceDark)
	a.setPersistentHostPrivacyCurtain(true)
	a.setPersistentHostAutoUnlock(true)

	prefs := client.DefaultAccountPreferences()
	prefs.AutoLockOnDisconnect = true
	a.applyAccountPreferences(prefs, true)

	got, err := hostsession.LoadPolicy(policyPath)
	if err != nil {
		t.Fatalf("LoadPolicy(enable): %v", err)
	}
	if !got.AutoLockOnDisconnect || !got.PrivacyCurtain || !got.AutoUnlock {
		t.Fatalf("policy after enable = %#v, want all true", got)
	}

	prefs.AutoLockOnDisconnect = false
	a.applyAccountPreferences(prefs, true)

	got, err = hostsession.LoadPolicy(policyPath)
	if err != nil {
		t.Fatalf("LoadPolicy(disable): %v", err)
	}
	if got.AutoLockOnDisconnect || !got.PrivacyCurtain || !got.AutoUnlock {
		t.Fatalf("policy after disable = %#v, want AutoLockOnDisconnect=false and others true", got)
	}
}

func TestEnvPresetOverrideEndsAfterExplicitSelection(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	dir := t.TempDir()
	t.Setenv("DESKPEER_UI_PREFS_PATH", filepath.Join(dir, "ui-prefs.json"))
	t.Setenv("DESKPEER_HOST_POLICY_PATH", filepath.Join(dir, "host-policy.json"))
	t.Setenv("DESKPEER_UI_PRESET", PresetIDMinimal)
	a := newSettingsTestApp(appearanceLight)

	prefs := client.DefaultAccountPreferences()
	prefs.ThemePreset = PresetID12T

	a.presetOverrideActive = true
	a.applyAccountPreferences(prefs, false)
	if got := a.accountPrefs.ThemePreset; got != PresetIDMinimal {
		t.Fatalf("while the launch override is active theme = %q, want %q", got, PresetIDMinimal)
	}

	a.presetOverrideActive = false
	a.applyAccountPreferences(prefs, false)
	if got := a.accountPrefs.ThemePreset; got != PresetID12T {
		t.Fatalf("after an explicit selection theme = %q, want %q", got, PresetID12T)
	}
}

func TestSetPersistentHostPrivacyCurtainRejectsUnsupportedHost(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	prevSupported := privacyCurtainSupported
	privacyCurtainSupported = func() bool { return false }
	t.Cleanup(func() { privacyCurtainSupported = prevSupported })

	dir := t.TempDir()
	policyPath := filepath.Join(dir, "host-policy.json")
	t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)
	if err := hostsession.SavePolicy(policyPath, hostsession.Policy{PrivacyCurtain: true, AutoUnlock: true}); err != nil {
		t.Fatal(err)
	}

	a := newSettingsTestApp(appearanceDark)
	a.loadLocalHostPolicy()
	if a.hostPrivacyCurtain {
		t.Fatal("loadLocalHostPolicy must clear hostPrivacyCurtain on unsupported OS builds")
	}
	if !a.hostAutoUnlock {
		t.Fatal("loadLocalHostPolicy must preserve AutoUnlock")
	}

	a.setPersistentHostPrivacyCurtain(true)
	if a.hostPrivacyCurtain {
		t.Fatal("setPersistentHostPrivacyCurtain(true) must stay false on unsupported OS builds")
	}
	got, err := hostsession.LoadPolicy(policyPath)
	if err != nil {
		t.Fatalf("LoadPolicy: %v", err)
	}
	if got.PrivacyCurtain {
		t.Fatalf("unsupported OS must clear persisted PrivacyCurtain=true, got %#v", got)
	}
	if !got.AutoUnlock {
		t.Fatalf("unsupported OS refusal must preserve AutoUnlock, got %#v", got)
	}
}

func TestN4SettingsBridgeExposesAutoUnlockAndLegacyServerPreservesAutoLock(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "host-policy.json")
	prefsPath := filepath.Join(dir, "ui-prefs.json")
	t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)
	t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)

	a := newSettingsTestApp(appearanceDark)
	if a.buildN4SettingsState().HostAutoUnlock {
		t.Fatal("expected HostAutoUnlock=false initially")
	}
	a.buildN4SettingsActions().SetHostAutoUnlock(true)
	if !a.buildN4SettingsState().HostAutoUnlock {
		t.Fatal("expected SetHostAutoUnlock(true) to update N4 SettingsState")
	}
	pol, err := hostsession.LoadPolicy(policyPath)
	if err != nil || !pol.AutoUnlock {
		t.Fatalf("persisted policy after N4 toggle = (%#v, %v), want AutoUnlock=true", pol, err)
	}

	// Legacy server response omitting auto_lock_on_disconnect must NOT clobber local AutoLockOnDisconnect=true.
	local := defaultLocalUIPrefs()
	local.AccountPrefs.AutoLockOnDisconnect = true
	local.AutoLockOnDisconnect = true
	var legacyIncoming client.AccountPreferences
	if err := json.Unmarshal([]byte(`{"theme_preset":"n4","color_mode":"dark"}`), &legacyIncoming); err != nil {
		t.Fatal(err)
	}
	if legacyIncoming.AutoLockKnown {
		t.Fatal("expected AutoLockKnown=false when field omitted by legacy server")
	}
	preserved := preserveLegacyPreferences(legacyIncoming, local, nil)
	if !preserved.AutoLockOnDisconnect {
		t.Fatal("legacy server omitting auto_lock_on_disconnect must preserve local AutoLockOnDisconnect=true")
	}

	// Upgraded server explicitly returning auto_lock_on_disconnect=false MUST take effect.
	var modernIncoming client.AccountPreferences
	if err := json.Unmarshal([]byte(`{"theme_preset":"n4","color_mode":"dark","auto_lock_on_disconnect":false}`), &modernIncoming); err != nil {
		t.Fatal(err)
	}
	if !modernIncoming.AutoLockKnown {
		t.Fatal("expected AutoLockKnown=true when server returns auto_lock_on_disconnect")
	}
	updated := preserveLegacyPreferences(modernIncoming, local, nil)
	if updated.AutoLockOnDisconnect {
		t.Fatal("explicit auto_lock_on_disconnect=false from upgraded server must disable auto-lock")
	}
}

func TestSettingsViewMacPermissionsMenuAndNoDuplicateButtons(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	origOS := currentSettingsOS
	t.Cleanup(func() { currentSettingsOS = origOS })

	t.Run("darwin shows menu item and renders single action buttons", func(t *testing.T) {
		currentSettingsOS = func() string { return "darwin" }
		a := newSettingsTestApp(appearanceLight)
		tt := ui.NewTester(a.view, 1280, 800)

		if !tt.HasText("macOS permissions") {
			t.Fatal("expected 'macOS permissions' item inside Settings sidebar menu on darwin")
		}
		if err := tt.Click("macOS permissions"); err != nil {
			t.Fatalf("click 'macOS permissions': %v", err)
		}
		if a.settingsCategory != settingsCatMacPermissions {
			t.Fatalf("settingsCategory = %d, want %d", a.settingsCategory, settingsCatMacPermissions)
		}
		for _, absent := range []string{"Reset Defaults", "Save & Sync to Account"} {
			if tt.HasText(absent) {
				t.Fatalf("unexpected account-settings header button %q on macOS permissions panel", absent)
			}
		}

		reqCount, checkCount := 0, 0
		for _, info := range tt.AccessAll() {
			if info.Role != ui.RoleButton {
				continue
			}
			switch info.Name {
			case "Request access":
				reqCount++
			case "Check again":
				checkCount++
			}
		}
		if reqCount != 1 || checkCount != 1 {
			t.Fatalf("button counts Request access=%d, Check again=%d, want 1 and 1", reqCount, checkCount)
		}
	})

	for _, osName := range []string{"windows", "linux"} {
		t.Run("hides macOS permissions on "+osName, func(t *testing.T) {
			currentSettingsOS = func() string { return osName }
			a := newSettingsTestApp(appearanceDark)
			a.settingsCategory = settingsCatMacPermissions
			tt := ui.NewTester(a.view, 1280, 800)
			if tt.HasText("macOS permissions") {
				t.Fatalf("unexpected 'macOS permissions' shown on %s", osName)
			}
		})
	}
}

func TestLegacyDefaultServerURLAutoMigration(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	legacyCases := []string{
		"https://signal.syngnat.top:8443",
		"HTTPS://SIGNAL.SYNGNAT.TOP:8443/",
		"https://signal.syngnat.top",
		"https://signal-direct.syngnat.top:8443",
		"https://signal-direct.syngnat.top/",
	}
	for _, raw := range legacyCases {
		if !isDefaultServerURL(raw) {
			t.Fatalf("isDefaultServerURL(%q) = false, want true", raw)
		}
		if got := effectiveServerURL(raw); got != defaultServerURL {
			t.Fatalf("effectiveServerURL(%q) = %q, want %q", raw, got, defaultServerURL)
		}
		if got := editableServerURL(raw); got != "" {
			t.Fatalf("editableServerURL(%q) = %q, want empty", raw, got)
		}
		if got := signalingDisplayHost(raw); got != "Default server" {
			t.Fatalf("signalingDisplayHost(%q) = %q, want %q", raw, got, "Default server")
		}
	}
	if isDefaultServerURL("https://custom.example:8443") {
		t.Fatal("custom server URL was treated as default")
	}
	if got := effectiveServerURL("https://custom.example:8443/"); got != "https://custom.example:8443" {
		t.Fatalf("effectiveServerURL(custom) = %q, want %q", got, "https://custom.example:8443")
	}

	dir := t.TempDir()
	prefsPath := filepath.Join(dir, "ui-prefs.json")
	legacyPayload := `{
  "server_url": "https://signal.syngnat.top:8443",
  "language": "zh-Hans"
}`
	if err := os.WriteFile(prefsPath, []byte(legacyPayload), 0o600); err != nil {
		t.Fatalf("write legacy prefs: %v", err)
	}
	t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)
	t.Setenv("DESKPEER_HOST_POLICY_PATH", filepath.Join(dir, "host-policy.json"))

	a := &app{client: client.New(defaultServerURL)}
	a.initLocalUIPrefs("")
	if a.serverURLInput != "" {
		t.Fatalf("serverURLInput = %q, want empty after migration", a.serverURLInput)
	}
	if a.localPrefs.ServerURL != "" {
		t.Fatalf("localPrefs.ServerURL = %q, want empty after migration", a.localPrefs.ServerURL)
	}
	if got := a.apiClient().BaseURL(); got != defaultServerURL {
		t.Fatalf("BaseURL() = %q, want %q", got, defaultServerURL)
	}

	rawDisk, err := os.ReadFile(prefsPath)
	if err != nil {
		t.Fatalf("read migrated prefs: %v", err)
	}
	var persisted map[string]any
	if err := json.Unmarshal(rawDisk, &persisted); err != nil {
		t.Fatalf("unmarshal migrated prefs: %v", err)
	}
	if got, _ := persisted["server_url"].(string); got != "" {
		t.Fatalf("persisted server_url = %q, want empty", got)
	}
	if strings.Contains(string(rawDisk), "signal.syngnat.top") {
		t.Fatalf("legacy server URL still present on disk: %s", string(rawDisk))
	}
}

func TestPrivacyCurtainNeedsVDDGuidesLTSC2019AndUnlocksWhenInstalled(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	prevSupported := privacyCurtainSupported
	prevNeedsVDD := privacyCurtainNeedsVDD
	prevUsesVDD := privacyCurtainUsesVDD
	t.Cleanup(func() {
		privacyCurtainSupported = prevSupported
		privacyCurtainNeedsVDD = prevNeedsVDD
		privacyCurtainUsesVDD = prevUsesVDD
	})

	dir := t.TempDir()
	policyPath := filepath.Join(dir, "host-policy.json")
	t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)

	// Simulate Win10 LTSC 2019 (1809) before VDD install.
	privacyCurtainSupported = func() bool { return false }
	privacyCurtainNeedsVDD = func() bool { return true }
	privacyCurtainUsesVDD = func() bool { return false }

	a := newSettingsTestApp(appearanceDark)
	st := a.buildN4SettingsState()
	if st.PrivacyCurtainSupported || !st.PrivacyCurtainNeedsVDD || st.PrivacyCurtainUsesVDD {
		t.Fatalf("unexpected pre-VDD state: supported=%v needsVDD=%v usesVDD=%v", st.PrivacyCurtainSupported, st.PrivacyCurtainNeedsVDD, st.PrivacyCurtainUsesVDD)
	}
	a.setPersistentHostPrivacyCurtain(true)
	if !strings.Contains(a.toastText, "Virtual Display Driver") {
		t.Fatalf("expected VDD install guidance toast, got %q", a.toastText)
	}
	if a.hostPrivacyCurtain {
		t.Fatal("hostPrivacyCurtain must remain false before VDD is installed")
	}

	// Simulate Win10 LTSC 2019 after DeskPeerIddDriver installation.
	privacyCurtainSupported = func() bool { return true }
	privacyCurtainNeedsVDD = func() bool { return false }
	privacyCurtainUsesVDD = func() bool { return true }

	a.setPersistentHostPrivacyCurtain(true)
	if !a.hostPrivacyCurtain {
		t.Fatal("hostPrivacyCurtain should succeed once VDD is installed")
	}
	st = a.buildN4SettingsState()
	if !st.PrivacyCurtainSupported || st.PrivacyCurtainNeedsVDD || !st.PrivacyCurtainUsesVDD || !st.PrivacyCurtainDefault {
		t.Fatalf("unexpected post-VDD state: supported=%v needsVDD=%v usesVDD=%v default=%v", st.PrivacyCurtainSupported, st.PrivacyCurtainNeedsVDD, st.PrivacyCurtainUsesVDD, st.PrivacyCurtainDefault)
	}
}

func TestSecurityCredentialStatusIndicatorsClearInClassicAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "zh-Hans")
	origOS := currentSettingsOS
	currentSettingsOS = func() string { return "windows" }
	t.Cleanup(func() { currentSettingsOS = origOS })

	for _, preset := range []struct {
		id            string
		enablePINBtn  string
		updatePINBtn  string
		saveCredBtn   string
		updateCredBtn string
	}{
		{
			id:            "12t",
			enablePINBtn:  "保存并启用 PIN",
			updatePINBtn:  "更新无人值守 PIN",
			saveCredBtn:   "保存并启用解锁凭据",
			updateCredBtn: "更新解锁凭据",
		},
		{
			id:            "n4",
			enablePINBtn:  "保存并启用 PIN",
			updatePINBtn:  "更新 PIN",
			saveCredBtn:   "保存并启用",
			updateCredBtn: "更新凭据",
		},
	} {
		t.Run(preset.id+"/unset_shows_not_set_and_save_enable_cta", func(t *testing.T) {
			a := newSettingsTestApp(appearanceLight)
			a.accountPrefs.ThemePreset = preset.id
			a.settingsCategory = settingsCatSecurity
			a.localUnattendedEnabled = false
			a.hostAutoUnlock = true
			a.unlockCredConfigured = false
			a.winServiceStatus = winlock.ServiceRunning

			tt := ui.NewTester(a.view, 1280, 1400)
			for _, want := range []string{"未设置", preset.enablePINBtn, preset.saveCredBtn} {
				if !tt.HasText(want) {
					t.Fatalf("preset=%s unset: missing expected text %q", preset.id, want)
				}
			}
			if tt.HasText("已保存 · 已启用") {
				t.Fatalf("preset=%s unset: unexpected active badge '已保存 · 已启用'", preset.id)
			}
		})

		t.Run(preset.id+"/saved_and_active_shows_explicit_enabled_badges_and_update_buttons", func(t *testing.T) {
			a := newSettingsTestApp(appearanceLight)
			a.accountPrefs.ThemePreset = preset.id
			a.settingsCategory = settingsCatSecurity
			a.localUnattendedEnabled = true
			a.hostAutoUnlock = true
			a.unlockCredConfigured = true
			a.winServiceStatus = winlock.ServiceRunning

			tt := ui.NewTester(a.view, 1280, 1400)
			for _, want := range []string{
				"已保存 · 已启用",
				preset.updatePINBtn,
				preset.updateCredBtn,
				"无人值守 PIN 已启用并在本地以 Argon2id 加密保存；输入新 6 位数字并保存可替换。",
				"解锁凭据已本地 DPAPI 加密保存并生效（绝不上传服务器）；输入新密码并保存可替换。",
			} {
				if !tt.HasText(want) {
					t.Fatalf("preset=%s active: missing expected text %q", preset.id, want)
				}
			}
			for _, absent := range []string{preset.enablePINBtn, preset.saveCredBtn} {
				if tt.HasText(absent) {
					t.Fatalf("preset=%s active: stale setup CTA %q should become update action", preset.id, absent)
				}
			}
		})

		t.Run(preset.id+"/saved_credential_without_service_warns_service_required", func(t *testing.T) {
			a := newSettingsTestApp(appearanceLight)
			a.accountPrefs.ThemePreset = preset.id
			a.settingsCategory = settingsCatSecurity
			a.localUnattendedEnabled = false
			a.hostAutoUnlock = true
			a.unlockCredConfigured = true
			a.winServiceStatus = winlock.ServiceNotInstalled

			tt := ui.NewTester(a.view, 1280, 1400)
			if !tt.HasText("已保存 · 需启服务") {
				t.Fatalf("preset=%s: expected '已保存 · 需启服务' when service is not running", preset.id)
			}
		})

		t.Run(preset.id+"/saved_credential_with_toggle_off_shows_toggle_off", func(t *testing.T) {
			a := newSettingsTestApp(appearanceLight)
			a.accountPrefs.ThemePreset = preset.id
			a.settingsCategory = settingsCatSecurity
			a.localUnattendedEnabled = false
			a.hostAutoUnlock = false
			a.unlockCredConfigured = true
			a.winServiceStatus = winlock.ServiceRunning

			tt := ui.NewTester(a.view, 1280, 1400)
			if !tt.HasText("已保存 · 开关未开") {
				t.Fatalf("preset=%s: expected '已保存 · 开关未开' when auto-unlock toggle is off", preset.id)
			}
		})
	}
}

func TestHostPrivacyCurtainDefaultsOnWhenSupportedAndPersistsDisable(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	prevSupported := privacyCurtainSupported
	t.Cleanup(func() { privacyCurtainSupported = prevSupported })

	t.Run("missing_policy_supported_defaults_on", func(t *testing.T) {
		privacyCurtainSupported = func() bool { return true }
		dir := t.TempDir()
		policyPath := filepath.Join(dir, "host-policy.json")
		t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)

		a := newSettingsTestApp(appearanceDark)
		a.autostartLoaded = true
		a.loadLocalHostPolicy()
		if !a.hostPrivacyCurtain {
			t.Fatal("expected hostPrivacyCurtain=true on supported host without policy file")
		}
		if !a.buildN4SettingsState().PrivacyCurtainDefault {
			t.Fatal("expected N4 PrivacyCurtainDefault=true on supported host without policy file")
		}
	})

	t.Run("missing_policy_unsupported_stays_off", func(t *testing.T) {
		privacyCurtainSupported = func() bool { return false }
		dir := t.TempDir()
		policyPath := filepath.Join(dir, "host-policy.json")
		t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)

		a := newSettingsTestApp(appearanceDark)
		a.autostartLoaded = true
		a.loadLocalHostPolicy()
		if a.hostPrivacyCurtain {
			t.Fatal("expected hostPrivacyCurtain=false on unsupported host")
		}
		if a.buildN4SettingsState().PrivacyCurtainDefault {
			t.Fatal("expected N4 PrivacyCurtainDefault=false on unsupported host")
		}
	})

	t.Run("legacy_v1_upgrades_and_explicit_disable_persists", func(t *testing.T) {
		privacyCurtainSupported = func() bool { return true }
		dir := t.TempDir()
		policyPath := filepath.Join(dir, "host-policy.json")
		t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)
		if err := os.WriteFile(policyPath, []byte(`{"version":1,"privacy_curtain":false,"auto_unlock":true}`), 0o600); err != nil {
			t.Fatal(err)
		}

		a := newSettingsTestApp(appearanceDark)
		a.loadLocalHostPolicy()
		if !a.hostPrivacyCurtain || !a.hostAutoUnlock {
			t.Fatalf("expected legacy v1 upgrade to set curtain=true and preserve autoUnlock=true, got curtain=%v autoUnlock=%v", a.hostPrivacyCurtain, a.hostAutoUnlock)
		}

		a.setPersistentHostPrivacyCurtain(false)
		reloaded := newSettingsTestApp(appearanceDark)
		reloaded.loadLocalHostPolicy()
		if reloaded.hostPrivacyCurtain {
			t.Fatal("explicit disable must persist as false across reload")
		}
		if !reloaded.hostAutoUnlock {
			t.Fatal("explicit privacy curtain disable must preserve autoUnlock=true")
		}
	})

	t.Run("other_policy_writes_preserve_default_curtain_on_fresh_host", func(t *testing.T) {
		privacyCurtainSupported = func() bool { return true }
		dir := t.TempDir()
		policyPath := filepath.Join(dir, "host-policy.json")
		t.Setenv("DESKPEER_HOST_POLICY_PATH", policyPath)

		a := newSettingsTestApp(appearanceDark)
		a.setPersistentHostAutoUnlock(true)
		a.setPersistentHostDefaultShell("pwsh")
		got, err := hostsession.LoadPolicy(policyPath)
		if err != nil {
			t.Fatalf("LoadPolicy: %v", err)
		}
		if !got.PrivacyCurtain || !got.AutoUnlock || got.DefaultShell != "pwsh" {
			t.Fatalf("expected PrivacyCurtain=true preserved after saving other fields, got %#v", got)
		}
	})
}
