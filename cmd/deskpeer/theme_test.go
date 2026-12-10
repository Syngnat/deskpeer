package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/guestcode"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/netlink"
	"syngnat.top/deskpeer/internal/permission"
	"syngnat.top/deskpeer/internal/protocol"
)

func relativeLuminance(c ui.Color) float64 {
	channel := func(v uint8) float64 {
		f := float64(v) / 255.0
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
}

func contrastRatio(a, b ui.Color) float64 {
	la := relativeLuminance(a)
	lb := relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestPaletteContrast(t *testing.T) {
	cases := []struct {
		name string
		p    palette
	}{
		{"light", lightPalette(false, false)},
		{"light-hc", lightPalette(true, false)},
		{"dark", darkPalette(false, false)},
		{"dark-hc", darkPalette(true, false)},
		{"minimal-light", minimalLightPalette(false, false)},
		{"minimal-light-hc", minimalLightPalette(true, false)},
		{"minimal-dark", minimalDarkPalette(false, false)},
		{"minimal-dark-hc", minimalDarkPalette(true, false)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.p
			checks := []struct {
				label string
				fg    ui.Color
				bg    ui.Color
				min   float64
			}{
				{"text on opaque bg", p.Text, p.OpaqueBG, 4.5},
				{"text on card", p.Text, p.CardBG, 4.5},
				{"text on input", p.Text, p.InputBG, 4.5},
				{"text on flat nav active", p.Text, p.FlatNavActiveBG, 4.5},
				{"text on flat thumb", p.Text, p.FlatThumbBG, 4.5},
				{"text on flat button", p.Text, p.FlatButtonBG, 4.5},
				{"muted on opaque bg", p.TextMuted, p.OpaqueBG, 4.5},
				{"muted on card", p.TextMuted, p.CardBG, 4.5},
				{"muted on flat track", p.TextMuted, p.FlatTrackBG, 4.5},
				{"muted on neutral badge", p.TextMuted, p.NeutralBadgeBG, 4.5},
				{"accent button text", p.AccentText, p.Accent, 4.5},
				{"accent text on gradient top", p.AccentText, p.AccentTop, 4.5},
				{"accent text on gradient bottom", p.AccentText, p.AccentBottom, 4.5},
				{"brand text on top", p.BrandText, p.BrandTop, 4.5},
				{"brand text on bottom", p.BrandText, p.BrandBottom, 4.5},
				{"brand icon on brand surface", p.BrandIcon, p.BrandSurface, 3.0},
				{"accent text on opaque bg", p.AccentOnSurface, p.OpaqueBG, 4.5},
				{"accent on sidebar bg", p.Accent, p.SidebarBG, 4.5},
				{"accent on accentSoft", p.Accent, p.AccentSoft, 4.5},
				{"accentOnSurface on accentSoft", p.AccentOnSurface, p.AccentSoft, 4.5},
				{"success on successSoft", p.Success, p.SuccessSoft, 4.5},
				{"amethyst on amethystSoft", p.Amethyst, p.AmethystSoft, 4.5},
				{"warning on warningSoft", p.Warning, p.WarningSoft, 4.5},
				{"danger on dangerSoft", p.Danger, p.DangerSoft, 4.5},
				{"control border on input", p.ControlBorder, p.InputBG, 3.0},
				{"control border on card", p.ControlBorder, p.CardBG, 3.0},
			}
			for _, chk := range checks {
				ratio := contrastRatio(chk.fg, chk.bg)
				if ratio < chk.min {
					t.Errorf("%s: contrast %.2f < %.1f", chk.label, ratio, chk.min)
				}
			}
		})
	}
}

func TestMicaPaletteUsesTransparentCanvas(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var micaP, opaqueP palette
		if dark {
			micaP = darkPalette(false, true)
			opaqueP = darkPalette(false, false)
		} else {
			micaP = lightPalette(false, true)
			opaqueP = lightPalette(false, false)
		}
		if micaP.WindowBG != ui.Transparent || micaP.TopBarBG != ui.Transparent {
			t.Fatalf("dark=%v mica expected transparent WindowBG/TopBarBG, got %+v / %+v", dark, micaP.WindowBG, micaP.TopBarBG)
		}
		if opaqueP.WindowBG != opaqueP.OpaqueBG {
			t.Fatalf("dark=%v opaque expected WindowBG == OpaqueBG (%+v), got %+v", dark, opaqueP.OpaqueBG, opaqueP.WindowBG)
		}
	}
}

func TestAppearanceSyncsNativeThemeSource(t *testing.T) {
	origSet := appSetThemeSource
	origSave := appSaveAppearance
	var got mygo.ThemeSource
	var savedMode int
	appSetThemeSource = func(s mygo.ThemeSource) { got = s }
	appSaveAppearance = func(mode int) error { savedMode = mode; return nil }
	t.Cleanup(func() {
		appSetThemeSource = origSet
		appSaveAppearance = origSave
	})

	for _, tc := range []struct {
		mode     int
		want     mygo.ThemeSource
		wantMode int
	}{
		{appearanceSystem, mygo.ThemeSystem, appearanceSystem},
		{appearanceLight, mygo.ThemeLight, appearanceLight},
		{appearanceDark, mygo.ThemeDark, appearanceDark},
		{99, mygo.ThemeSystem, appearanceSystem},
	} {
		if source := themeSourceForAppearance(tc.mode); source != tc.want {
			t.Fatalf("themeSourceForAppearance(%d) = %q, want %q", tc.mode, source, tc.want)
		}
		a := &app{}
		a.setAppearance(tc.mode)
		if got != tc.want {
			t.Fatalf("setAppearance(%d) synced %q, want %q", tc.mode, got, tc.want)
		}
		if savedMode != tc.wantMode {
			t.Fatalf("setAppearance(%d) saved %d, want %d", tc.mode, savedMode, tc.wantMode)
		}
	}
}

func TestThemePreservesBrandAccentWithSystemPreferences(t *testing.T) {
	prefs := ui.Preferences{
		Accent:       ui.Hex("#3B8D99"), // e.g., Windows teal system accent
		TextScale:    1.25,
		HighContrast: true,
	}
	for _, p := range []palette{lightPalette(true, false), darkPalette(true, false)} {
		theme := p.uiTheme(prefs)
		if theme.Accent != p.Accent {
			t.Fatalf("system accent overwrote brand accent: got %+v, want %+v", theme.Accent, p.Accent)
		}
		if theme.InactiveAccent != p.Accent {
			t.Fatalf("inactive accent mismatch: got %+v, want %+v", theme.InactiveAccent, p.Accent)
		}
		if theme.FontSize <= 13 {
			t.Fatalf("expected TextScale 1.25 to scale FontSize > 13, got %v", theme.FontSize)
		}
	}
}

func TestLogoSVG(t *testing.T) {
	icons := map[string]*ui.SVG{
		"deskpeerLogoSVG":  deskpeerLogoSVG,
		"deskpeerBrandSVG": deskpeerBrandSVG,
		"monitorSVG":       monitorSVG,
		"laptopSVG":        laptopSVG,
		"smartphoneSVG":    smartphoneSVG,
		"shieldSVG":       shieldSVG,
		"keySVG":          keySVG,
		"linkSVG":         linkSVG,
		"alertSVG":        alertSVG,
		"infoSVG":         infoSVG,
		"chevronRightSVG":  chevronRightSVG,
		"chevronLeftSVG":   chevronLeftSVG,
		"settingsSVG":     settingsSVG,
		"refreshSVG":      refreshSVG,
		"logOutSVG":       logOutSVG,
		"mailSVG":         mailSVG,
		"lockSVG":         lockSVG,
		"eyeSVG":          eyeSVG,
		"eyeOffSVG":       eyeOffSVG,
		"arrowRightSVG":   arrowRightSVG,
		"playSVG":         playSVG,
		"searchSVG":       searchSVG,
		"sortSVG":         sortSVG,
		"serverSVG":       serverSVG,
		"plusSVG":         plusSVG,
		"closeSVG":        closeSVG,
		"copySVG":         copySVG,
		"checkSVG":        checkSVG,
		"clockSVG":        clockSVG,
		"moreSVG":         moreSVG,
	}
	for name, icon := range icons {
		if unsupported := icon.Unsupported(); len(unsupported) > 0 {
			t.Fatalf("%s has unsupported SVG features: %v", name, unsupported)
		}
	}
}

func TestDeskPeerMarkRendersTwoToneGinkgo(t *testing.T) {
	p := darkPalette(false, false)
	for _, size := range []float32{48, 22} {
		w := int(size) + 16
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Background(p.TopBarBG).TextColor(p.Text).Center().Children(func() {
				deskpeerMark(c, p, size)
			})
		}, w, w)
		img := tt.Image()
		var ivory, charcoal, terracotta int
		for y := 0; y < w; y++ {
			for x := 0; x < w; x++ {
				px := img.RGBAAt(x, y)
				switch {
				case px.R > 240 && px.G > 235 && px.B > 220:
					ivory++
				case px.R >= 35 && px.R < 75 && px.G >= 35 && px.G < 75 && px.B >= 35 && px.B < 75:
					charcoal++
				case px.R > 180 && px.G < 120 && px.B < 75:
					terracotta++
				}
			}
		}
		if ivory == 0 || charcoal == 0 || terracotta == 0 {
			t.Fatalf("deskpeerMark(size=%v) missing FE01 colors: ivory=%d charcoal=%d terracotta=%d", size, ivory, charcoal, terracotta)
		}
	}
}

func TestLocalDeviceSelectionAndTimestamp(t *testing.T) {
	a := &app{
		user:       client.User{ID: "u-1", Email: "user@example.com"},
		identity:   &identity.Identity{DeviceID: "dev-controller"},
		localAgent: localAgentState{Configured: true, Registered: true, DeviceID: "dev-local", Email: "user@example.com"},
		devices: []client.Device{
			{ID: "dev-local", Name: "This-PC"},
			{ID: "dev-remote", Name: "Office-PC"},
		},
	}
	if !a.isLocalDevice(a.devices[0]) || a.isLocalDevice(a.devices[1]) {
		t.Fatalf("unexpected local device match")
	}
	if got := a.preferredDeviceID(a.devices); got != "dev-remote" {
		t.Fatalf("preferredDeviceID = %q, want dev-remote", got)
	}
	if got := a.preferredDeviceID(a.devices[:1]); got != "dev-local" {
		t.Fatalf("preferredDeviceID(local only) = %q, want dev-local", got)
	}
	if got := formatTimestamp(""); got != "—" {
		t.Fatalf("formatTimestamp(\"\") = %q, want —", got)
	}
	if got := formatTimestamp("2026-11-29T04:55:56Z"); len(got) != 16 || got[10] != ' ' {
		t.Fatalf("formatTimestamp(RFC3339) = %q, want YYYY-MM-DD HH:MM", got)
	}
}

func TestClickingDeviceSelectsItForInspector(t *testing.T) {
	origLocale, origChosen, origSet := appLocale, appChosenLocale, appSetLocale
	origVersion, origIsDev := appVersion, appIsDev
	t.Cleanup(func() {
		appLocale = origLocale
		appChosenLocale = origChosen
		appSetLocale = origSet
		appVersion = origVersion
		appIsDev = origIsDev
	})
	appLocale = func() string { return "zh-Hans" }
	appChosenLocale = func() string { return "zh-Hans" }
	appSetLocale = func(string) {}
	appVersion = func() string { return "0.0.2" }
	appIsDev = func() bool { return false }

	a := &app{
		client:   client.New(defaultServerURL),
		user:     client.User{ID: "u-1", Email: "user@example.com"},
		identity: &identity.Identity{DeviceID: "controller-1"},
		localAgent: localAgentState{
			Configured: true,
			Registered: true,
			DeviceID:   "local-1",
			Email:      "user@example.com",
		},
		devices: []client.Device{
			{ID: "local-1", Name: "THIS-PC", Platform: "windows", Role: "target"},
			{ID: "remote-1", Name: "Office-PC", Platform: "windows", Role: "target"},
			{ID: "remote-2", Name: "MacBook-Pro-14", Platform: "darwin", Role: "target"},
		},
		selected:  "remote-1",
		activeNav: navWorkspace,
	}
	tt := ui.NewTester(a.view, 1060, 700)
	if err := tt.Click("MacBook-Pro-14"); err != nil {
		t.Fatalf("click device: %v", err)
	}
	if a.selected != "remote-2" {
		t.Fatalf("selected = %q, want remote-2", a.selected)
	}
}

func TestRenderUIViews(t *testing.T) {
	origLocale, origChosen, origSet, origVersion, origIsDev := appLocale, appChosenLocale, appSetLocale, appVersion, appIsDev
	t.Cleanup(func() {
		appLocale = origLocale
		appChosenLocale = origChosen
		appSetLocale = origSet
		appVersion = origVersion
		appIsDev = origIsDev
	})
	appLocale = func() string { return "zh-Hans" }
	appChosenLocale = func() string { return "zh-Hans" }
	appSetLocale = func(string) {}
	appVersion = func() string { return "0.0.2" }
	appIsDev = func() bool { return false }

	outDir := os.Getenv("DESKPEER_UI_PREVIEW_DIR")

	newSampleApp := func(appearance int) *app {
		return &app{
			client:                 client.New(defaultServerURL),
			appearance:             appearance,
			status:                 "已登录：yangguofeng919@gmail.com",
			settingsStatus:         "Unattended access is on for this PC's Agent.",
			localUnattendedEnabled: true,
			closeBehavior:          0,
			email:                  "yangguofeng919@gmail.com",
			user:                   client.User{ID: "u-1", Email: "yangguofeng919@gmail.com"},
			identity:               &identity.Identity{DeviceID: "dev-controller-0000"},
			localAgent:             localAgentState{Configured: true, Registered: true, DeviceID: "dev-local-1111", Email: "yangguofeng919@gmail.com"},
			devices: []client.Device{
				{ID: "dev-local-1111", Name: "DESKTOP-P68O8P6", Platform: "windows", CreatedAt: "2026-11-29T04:55:56Z", LastSeenAt: ""},
				{ID: "dev-9a8b7c6d-1001", Name: "Office-Workstation", Platform: "windows", CreatedAt: "2026-11-28T09:10:00Z", LastSeenAt: "2026-11-29T05:10:00Z"},
				{ID: "dev-4f3e2d1c-2222", Name: "MacBook-Pro-14", Platform: "darwin", CreatedAt: "2026-11-27T13:40:00Z", LastSeenAt: "2026-11-29T04:50:00Z"},
				{ID: "dev-7b6a5c4d-3333", Name: "Ubuntu-Build-Box", Platform: "linux", CreatedAt: "2026-11-25T06:05:00Z", LastSeenAt: "2026-11-29T02:15:00Z"},
			},
			selected: "dev-9a8b7c6d-1001",
			devicePreviews: map[string]devicePreviewState{
				"dev-9a8b7c6d-1001": {
					Bitmap:     ui.NewBitmap(sampleDesktopPreview()),
					CapturedAt: time.Date(2026, 11, 30, 9, 42, 0, 0, time.Local),
				},
			},
		}
	}

	renderAndSave := func(name string, view func(*ui.Context), w, h int) {
		img := ui.Render(view, w, h, 2)
		if img == nil || img.Bounds().Dx() == 0 || img.Bounds().Dy() == 0 {
			t.Fatalf("render %s produced empty image", name)
		}
		if outDir == "" {
			return
		}
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", outDir, err)
		}
		f, err := os.Create(filepath.Join(outDir, name+".png"))
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode %s: %v", name, err)
		}
	}

	for _, mode := range []struct {
		suffix string
		mode   int
	}{{"light", appearanceLight}, {"dark", appearanceDark}} {
		wsApp := newSampleApp(mode.mode)
		wsApp.user = client.User{}
		wsApp.activeNav = navWorkspace
		renderAndSave("workspace_"+mode.suffix, wsApp.view, 1060, 700)

		devApp := newSampleApp(mode.mode)
		devApp.activeNav = navWorkspace
		renderAndSave("devices_"+mode.suffix, devApp.view, 1060, 700)

		wbApp := newSampleApp(mode.mode)
		wbApp.activeNav = navWorkspace
		wbApp.signalOnline = true
		wbApp.signalRTTMs = 28
		wbApp.devices[1].Online = true
		wbApp.devices[1].GroupName = "办公主力"
		wbApp.devices[1].LastIP = "192.168.1.108"
		wbApp.devices[1].Favorite = true
		wbApp.devices[2].Online = true
		wbApp.guestShare = guestcode.State{
			Code:      "482910374",
			UpdatedAt: time.Now().Unix() - 120,
			ExpiresAt: time.Now().Unix() + 480,
		}
		renderAndSave("workbench_1280_"+mode.suffix, wbApp.view, 1280, 800)
		renderAndSave("workbench_1060_"+mode.suffix, wbApp.view, 1060, 700)

		fleetApp := newSampleApp(mode.mode)
		fleetApp.activeNav = navFleet
		fleetApp.signalOnline = true
		fleetApp.signalRTTMs = 28
		fleetApp.devices[1].Online = true
		fleetApp.devices[1].GroupName = "办公主力"
		fleetApp.devices[1].LastIP = "192.168.1.108"
		fleetApp.devices[1].Favorite = true
		fleetApp.devices[2].Online = true
		fleetApp.devices[2].GroupName = "算力机房"
		renderAndSave("fleet_"+mode.suffix, fleetApp.view, 1280, 800)

		qcApp := newSampleApp(mode.mode)
		qcApp.activeNav = navQuickConnect
		qcApp.signalOnline = true
		qcApp.signalRTTMs = 28
		qcApp.guestCodeInput = "839 402 118"
		qcApp.guestShare = guestcode.State{
			Code:      "482910374",
			UpdatedAt: time.Now().Unix() - 120,
			ExpiresAt: time.Now().Unix() + 480,
		}
		qcApp.localPrefs.RecentDialCodes = []RecentDialEntry{
			{Code: "839402118", TargetName: "Office-Workstation", LastUsedUnix: time.Now().Unix() - 3600},
			{Code: "621084593", TargetName: "MacBook-Pro-14", LastUsedUnix: time.Now().Unix() - 7200},
		}
		renderAndSave("quickcode_"+mode.suffix, qcApp.view, 1280, 800)

		settingsApp := newSampleApp(mode.mode)
		settingsApp.activeNav = navSettings
		settingsApp.signalOnline = true
		settingsApp.signalRTTMs = 28
		settingsApp.localLink = netlink.LinkInfo{Interface: "en0", SpeedMbps: 1000, Detected: true}
		settingsApp.localLinkLoaded = true
		settingsApp.settingsBitrateMbps = 500
		renderAndSave("settings_1280_"+mode.suffix, settingsApp.view, 1280, 800)
		renderAndSave("settings_"+mode.suffix, settingsApp.view, 1060, 700)

		approvalApp := newSampleApp(mode.mode)
		approvalApp.activeNav = navQuickConnect
		approvalApp.hostApprovalOpen = true
		approvalApp.hostApprovalPermissions = protocol.DefaultAttendedPermissions()
		approvalApp.hostApproval = hostsession.ApprovalState{
			SessionID:      "80325dfe-1122-3344",
			ControllerID:   "guest-DM1234",
			ControllerName: "设备 guest-DM",
			TransportHint:  "p2p",
			Permissions:    protocol.DefaultAttendedPermissions(),
			RequestedAt:    time.Now().Unix(),
		}
		renderAndSave("host_approval_"+mode.suffix, approvalApp.view, 1060, 700)
	}

	regApp := newSampleApp(appearanceLight)
	regApp.user = client.User{}
	regApp.authMode = authModeRegister
	regApp.availableUpdateVersion = "v0.0.7"
	renderAndSave("register_light", regApp.view, 1060, 700)

	hostApp := newSampleApp(appearanceLight)
	hostApp.user = client.User{}
	hostApp.activeNav = navLocalHost
	hostApp.macPermissionsLoaded = true
	hostApp.macPermissions = permission.Report{
		ScreenRecording: permission.StatusGranted,
		Accessibility:   permission.StatusGranted,
		Microphone:      permission.StatusNotDetermined,
		CheckedAt:       time.Date(2026, 11, 30, 14, 46, 0, 0, time.Local),
	}
	renderAndSave("localhost_light", hostApp.view, 1060, 700)
	renderAndSave("mac_permissions_light", func(c *ui.Context) {
		p := hostApp.resolvePalette(c, false)
		ui.Column(c).Fill().Background(p.WindowBG).Padding(24).Children(func() {
			hostApp.macPermissionsCard(c, p)
		})
	}, 720, 640)
	attentionApp := newSampleApp(appearanceLight)
	attentionApp.macPermissionsLoaded = true
	attentionApp.macPermissions = permission.Report{
		ScreenRecording: permission.StatusGranted,
		Accessibility:   permission.StatusDenied,
		Microphone:      permission.StatusNotDetermined,
		CaptureError:    "cannot capture display",
		InputError:      "macOS Accessibility permission is required for DeskPeer input",
		CheckedAt:       time.Date(2026, 11, 30, 14, 46, 0, 0, time.Local),
	}
	renderAndSave("mac_permissions_attention_light", func(c *ui.Context) {
		p := attentionApp.resolvePalette(c, false)
		ui.Column(c).Fill().Background(p.WindowBG).Padding(24).Children(func() {
			attentionApp.macPermissionsCard(c, p)
		})
	}, 720, 760)

	localOnlyApp := newSampleApp(appearanceLight)
	localOnlyApp.devices = localOnlyApp.devices[:1]
	localOnlyApp.selected = "dev-local-1111"
	localOnlyApp.copyStatus = "copied"
	localOnlyApp.copiedDeviceID = "dev-local-1111"
	renderAndSave("devices_local_light", localOnlyApp.view, 1060, 700)

	unattendedApp := newSampleApp(appearanceDark)
	unattendedApp.unattendedConnect = true
	unattendedApp.expandedDeviceID = "dev-4f3e2d1c-2222"
	unattendedApp.availableUpdateVersion = "v0.0.7"
	renderAndSave("devices_unattended_dark", unattendedApp.view, 1060, 700)

	// Session dark stage
	sessApp := newSampleApp(appearanceLight)
	cs := &controllerSession{
		app:    sessApp,
		status: "60 fps · 1920x1080 · P2P",
		monitors: []protocol.MonitorInfo{
			{ID: 0, Width: 2560, Height: 1440, RefreshRate: 165, Primary: true},
			{ID: 1, Width: 1920, Height: 1080, RefreshRate: 60},
		},
		selectedMonitor: 0,
		resolutionPresets: []protocol.ResolutionPreset{
			{Name: "Native (2560x1440)", Width: 2560, Height: 1440},
			{Name: "1080p", Width: 1920, Height: 1080},
			{Name: "720p", Width: 1280, Height: 720},
		},
		videoFPSIndex:        1,
		videoResolutionIndex: 0,
		filesReady:           true,
	}
	cs.audioSystemOn.Store(true)
	sessApp.session = cs
	renderAndSave("session_dark", sessApp.sessionView, 1120, 720)
}

func sampleDesktopPreview() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 640; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(29 + y/18), G: uint8(39 + y/15), B: uint8(36 + y/24), A: 255})
		}
	}
	fill := func(x0, y0, x1, y1 int, c color.RGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
	fill(54, 42, 586, 304, color.RGBA{R: 236, G: 232, B: 222, A: 255})
	fill(54, 42, 586, 68, color.RGBA{R: 247, G: 244, B: 238, A: 255})
	fill(76, 88, 170, 284, color.RGBA{R: 225, G: 219, B: 207, A: 255})
	fill(188, 92, 540, 112, color.RGBA{R: 72, G: 101, B: 88, A: 255})
	fill(188, 132, 480, 142, color.RGBA{R: 173, G: 168, B: 158, A: 255})
	fill(188, 158, 520, 168, color.RGBA{R: 194, G: 189, B: 179, A: 255})
	fill(188, 184, 450, 194, color.RGBA{R: 194, G: 189, B: 179, A: 255})
	fill(188, 226, 350, 270, color.RGBA{R: 223, G: 235, B: 227, A: 255})
	fill(365, 226, 528, 270, color.RGBA{R: 239, G: 230, B: 214, A: 255})
	return img
}
