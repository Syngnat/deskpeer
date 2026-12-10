package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/netlink"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestThemePresetResolution(t *testing.T) {
	presets := RegisteredThemePresets()
	if len(presets) != 3 {
		t.Fatalf("len(presets) = %d, want 3 (12t, n4 and minimal)", len(presets))
	}
	if presets[0].ID != PresetID12T || presets[1].ID != PresetIDN4 || presets[2].ID != PresetIDMinimal {
		t.Fatalf("preset IDs = [%q, %q, %q], want [%q, %q, %q]", presets[0].ID, presets[1].ID, presets[2].ID, PresetID12T, PresetIDN4, PresetIDMinimal)
	}
	for _, input := range []string{"", "12t", "12T", "classic", "CLASSIC", "unknown-future-preset"} {
		got := ResolveThemePreset(input)
		if got.ID != PresetID12T {
			t.Fatalf("ResolveThemePreset(%q).ID = %q, want %q", input, got.ID, PresetID12T)
		}
	}
	if got := ResolveThemePreset(PresetID12T); got.DefaultAppearance != "system" {
		t.Fatalf("ResolveThemePreset(12t).DefaultAppearance = %q, want system", got.DefaultAppearance)
	}
	if got := ResolveThemePreset("n4"); got.ID != PresetIDN4 || got.DefaultAppearance != "light" {
		t.Fatalf("ResolveThemePreset(n4) = %+v, want id=%q DefaultAppearance=light", got, PresetIDN4)
	}
	if got := ResolveThemePreset("minimal"); got.ID != PresetIDMinimal || got.DefaultAppearance != "light" {
		t.Fatalf("ResolveThemePreset(minimal) = %+v, want id=%q DefaultAppearance=light", got, PresetIDMinimal)
	}
	if got := ResolveThemePreset("Minimal"); got.ID != PresetIDMinimal {
		t.Fatalf("ResolveThemePreset(Minimal).ID = %q, want %q", got.ID, PresetIDMinimal)
	}
	if name := ResolveThemePreset(PresetIDMinimal).DisplayName("zh-Hans"); name != "极简" {
		t.Fatalf("Minimal preset zh-Hans name = %q, want 极简", name)
	}
	if name := ResolveThemePreset(PresetID12T).DisplayName("zh-Hans"); name == "" {
		t.Fatal("expected non-empty zh-Hans display name")
	}
	if name := ResolveThemePreset(PresetID12T).DisplayName("en"); name == "" {
		t.Fatal("expected non-empty en display name")
	}
}

func TestLocalUIPrefsRoundTripAndRecentDial(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ui-prefs.json")

	p := defaultLocalUIPrefs()
	p.ServerURL = "https://custom.example:8443"
	p.Language = "en"
	p.PendingAccountSync = true
	p.AccountPrefs.ThemePreset = "future-unknown"
	p.AccountPrefs.Language = "en"
	p.AccountPrefs.BitrateCapMbps = 500
	p.ReleaseChannel = "Canary"
	p.RecentDialCodes = recordRecentDial(p.RecentDialCodes, "123 456 789", "Lab Mac", "full")
	p.RecentDialCodes = recordRecentDial(p.RecentDialCodes, "987654321", "Studio PC", "view")
	p.RecentDialCodes = recordRecentDial(p.RecentDialCodes, "123456789", "Lab Mac Updated", "full")

	if err := saveLocalPrefsToPath(path, p); err != nil {
		t.Fatalf("saveLocalPrefsToPath: %v", err)
	}
	loaded := loadLocalPrefsFromPath(path)
	if loaded.ServerURL != "https://custom.example:8443" {
		t.Fatalf("ServerURL = %q", loaded.ServerURL)
	}
	if loaded.Language != "en" || loaded.AccountPrefs.Language != "en" {
		t.Fatalf("Language = %q / %q, want en", loaded.Language, loaded.AccountPrefs.Language)
	}
	if !loaded.PendingAccountSync {
		t.Fatal("expected PendingAccountSync to persist")
	}
	if loaded.AccountPrefs.ThemePreset != PresetID12T {
		t.Fatalf("normalized ThemePreset = %q, want %q", loaded.AccountPrefs.ThemePreset, PresetID12T)
	}
	if loaded.AccountPrefs.BitrateCapMbps != 500 {
		t.Fatalf("BitrateCapMbps = %d, want 500", loaded.AccountPrefs.BitrateCapMbps)
	}
	p.AccountPrefs.BitrateCapMbps = 0
	if err := saveLocalPrefsToPath(path, p); err != nil {
		t.Fatalf("saveLocalPrefsToPath auto: %v", err)
	}
	if autoLoaded := loadLocalPrefsFromPath(path); autoLoaded.AccountPrefs.BitrateCapMbps != 0 {
		t.Fatalf("auto BitrateCapMbps = %d, want 0", autoLoaded.AccountPrefs.BitrateCapMbps)
	}
	p.AccountPrefs.BitrateCapMbps = 20000
	if err := saveLocalPrefsToPath(path, p); err != nil {
		t.Fatalf("saveLocalPrefsToPath clamp: %v", err)
	}
	clamped := loadLocalPrefsFromPath(path)
	if clamped.AccountPrefs.BitrateCapMbps != 10000 {
		t.Fatalf("clamped BitrateCapMbps = %d, want 10000", clamped.AccountPrefs.BitrateCapMbps)
	}
	if loaded.ReleaseChannel != "canary" {
		t.Fatalf("ReleaseChannel = %q, want canary", loaded.ReleaseChannel)
	}
	if len(loaded.RecentDialCodes) != 2 {
		t.Fatalf("len(RecentDialCodes) = %d, want 2 (deduplicated)", len(loaded.RecentDialCodes))
	}
	if loaded.RecentDialCodes[0].Code != "123456789" || loaded.RecentDialCodes[0].TargetName != "Lab Mac Updated" {
		t.Fatalf("unexpected head entry: %+v", loaded.RecentDialCodes[0])
	}
}

func TestClientUpdatePreferencesLegacyServerFallback(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/account/preferences" || r.Method != http.MethodPut {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		calls++
		var body struct {
			ThemePreset           string `json:"theme_preset"`
			ColorMode             string `json:"color_mode"`
			DefaultCodec          string `json:"default_codec"`
			BitrateCapMbps        int    `json:"bitrate_cap_mbps"`
			DefaultTurn           bool   `json:"default_turn"`
			AutoLockOnDisconnect  bool   `json:"auto_lock_on_disconnect"`
			DefaultAllowClipboard bool   `json:"default_allow_clipboard"`
			DefaultAllowFiles     bool   `json:"default_allow_files"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"invalid_request","message":"unknown field"}}`))
			return
		}
		if body.BitrateCapMbps > 50 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"invalid_bitrate_cap","message":"max 50"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"preferences": body,
		})
	}))
	defer srv.Close()

	c := client.New(srv.URL)
	c.SetTokens("tok", "")
	want := client.AccountPreferences{
		ThemePreset:           "12t",
		ColorMode:             "light",
		Language:              "en",
		DefaultCodec:          "av1",
		BitrateCapMbps:        500,
		DefaultTurn:           true,
		AutoLockOnDisconnect:  true,
		DefaultAllowClipboard: false,
		DefaultAllowFiles:     true,
	}
	resp, err := c.UpdatePreferences(t.Context(), want)
	if err != nil {
		t.Fatalf("UpdatePreferences fallback failed: %v", err)
	}
	if calls != 2 {
		t.Fatalf("expected 2 requests (modern + legacy fallback), got %d", calls)
	}
	if !strings.EqualFold(resp.Preferences.Language, "en") || resp.Preferences.BitrateCapMbps != 500 {
		t.Fatalf("expected preserved local language & 500Mbps bitrate, got %+v", resp.Preferences)
	}
}

func TestQRMatrixEncodingFinderPatterns(t *testing.T) {
	mat := encodeQRMatrix("deskpeer://qr-approve?id=test-qr-id-123456")
	if mat.Size != 29 {
		t.Fatalf("QR size = %d, want 29 for v3", mat.Size)
	}
	// Top-left finder corner (0,0) and center (3,3) must be dark, (1,1) must be light
	if !mat.At(0, 0) || !mat.At(3, 3) || mat.At(1, 1) {
		t.Fatalf("top-left finder pattern malformed: (0,0)=%v (3,3)=%v (1,1)=%v", mat.At(0, 0), mat.At(3, 3), mat.At(1, 1))
	}
	// Dark module always set at (size-8, 8)
	if !mat.At(mat.Size-8, 8) {
		t.Fatal("dark module missing")
	}
}

func TestDesktopBitrateSliderBoundsAndVideoSettings(t *testing.T) {
	if desktopBitrateMaxMbps != 100 {
		t.Fatalf("desktopBitrateMaxMbps = %d, want 100", desktopBitrateMaxMbps)
	}
	a := &app{
		localLink: netlink.LinkInfo{SpeedMbps: 518, Interface: "en1"},
	}
	if got := a.effectiveMaxBitrateMbps(); got != 100 {
		t.Fatalf("effectiveMaxBitrateMbps(518) = %d, want 100", got)
	}
	a.localLink = netlink.LinkInfo{SpeedMbps: 1000, Interface: "en0"}
	if got := a.effectiveMaxBitrateMbps(); got != 100 {
		t.Fatalf("effectiveMaxBitrateMbps(1000) = %d, want 100", got)
	}
	if got := a.effectiveBitrateForPref(0); got != desktopBitrateAutoMbps {
		t.Fatalf("effectiveBitrateForPref(0) = %d, want %d", got, desktopBitrateAutoMbps)
	}
	if got := a.effectiveBitrateForPref(261); got != 100 {
		t.Fatalf("effectiveBitrateForPref(261) = %d, want 100", got)
	}
	a.localLink.SpeedMbps = 20
	if got := a.effectiveMaxBitrateMbps(); got != 20 {
		t.Fatalf("effectiveMaxBitrateMbps(20) = %d, want 20", got)
	}

	a.accountPrefs.BitrateCapMbps = 24
	cs := &controllerSession{
		app:               a,
		resolutionPresets: []protocol.ResolutionPreset{{Name: "Native", Width: 1920, Height: 1080}},
		videoFPSIndex:     protocol.FPSIndex(60),
	}
	settings, ok := cs.currentVideoSettings()
	if !ok {
		t.Fatal("expected currentVideoSettings ok=true")
	}
	if settings.MaxBitrateKbps != 24_000 {
		t.Fatalf("settings.MaxBitrateKbps = %d, want 24000", settings.MaxBitrateKbps)
	}
}
