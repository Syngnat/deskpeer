package main

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
)

func newTestWorkbenchApp(t *testing.T, locale string) *app {
	t.Helper()
	t.Setenv("DESKPEER_UI_PREFS_PATH", filepath.Join(t.TempDir(), "ui-prefs.json"))
	isolateThemeHooksForTest(t)
	prevLocale := appLocale
	prevChosen := appChosenLocale
	prevSet := appSetLocale
	prevVer := appVersion
	prevDev := appIsDev
	appLocale = func() string { return locale }
	appChosenLocale = func() string { return locale }
	appSetLocale = func(string) {}
	appVersion = func() string { return "0.0.64" }
	appIsDev = func() bool { return false }
	a := &app{
		client:    client.New("http://127.0.0.1:0"),
		user:      client.User{ID: "u-1", Email: "owner@example.com"},
		activeNav: navWorkspace,
		selected:  "dev-win-1",
		devices: []client.Device{
			{
				ID:             "dev-win-1",
				Name:           "DESKTOP-P68O8P6",
				Platform:       "windows",
				Online:         true,
				PreferredCodec: "auto",
				PublicKey:      "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			},
		},
	}
	t.Cleanup(func() {
		a.quitting.Store(true)
		appLocale = prevLocale
		appChosenLocale = prevChosen
		appSetLocale = prevSet
		appVersion = prevVer
		appIsDev = prevDev
	})
	return a
}

func TestWorkbenchConnectButtonVisibleAndDuplicateTURNPillsRemoved(t *testing.T) {
	cases := []struct {
		name      string
		lang      string
		width     int
		height    int
		transport int
		mustFit   []string
		forbid    []string
	}{
		{
			name:      "zh-1060-turn",
			lang:      "zh-Hans",
			width:     1060,
			height:    700,
			transport: 1,
			mustFit:   []string{"接入桌面", "文件传输", "远程 Shell", "Agent CLI", "设备详情", "选项 · TURN", "TURN 手动开启"},
			forbid:    []string{"TURN 中继就绪", "TURN 中继 · 已开启", "TURN 中继 · 未开启", "P2P 直连就绪", "P2P 直连", "TURN 中继", "无人值守 PIN", "本机 · "},
		},
		{
			name:      "zh-1280-p2p",
			lang:      "zh-Hans",
			width:     1280,
			height:    800,
			transport: 0,
			mustFit:   []string{"接入桌面", "文件传输", "远程 Shell", "Agent CLI", "设备详情", "选项", "P2P 直连"},
			forbid:    []string{"TURN 中继就绪", "TURN 中继 · 已开启", "TURN 中继 · 未开启", "P2P 直连就绪", "TURN 中继", "TURN 手动开启", "无人值守 PIN", "本机 · "},
		},
		{
			name:      "en-1060-turn",
			lang:      "en",
			width:     1060,
			height:    700,
			transport: 1,
			mustFit:   []string{"Connect Desktop", "File Transfer", "Remote Shell", "Agent CLI", "Device details", "Options · TURN", "TURN Manual"},
			forbid:    []string{"TURN Ready", "TURN · On", "TURN · Off", "P2P Ready", "P2P Direct", "TURN relay", "Unattended", "Local · "},
		},
	}

	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestWorkbenchApp(t, tc.lang)
			a.transportMode = tc.transport
			tt := ui.NewTesterWith(a.view, tc.width, tc.height, opts)
			for _, label := range tc.mustFit {
				rect, ok := tt.Find(label)
				if !ok {
					t.Fatalf("workbench (%dx%d %s) missing %q; texts=%v", tc.width, tc.height, tc.lang, label, tt.Texts())
				}
				if rect.W <= 0 || rect.H <= 0 {
					t.Fatalf("%q has empty bounds: %+v", label, rect)
				}
				if rect.X < 0 || rect.X+rect.W > float32(tc.width) {
					t.Fatalf("%q overflows viewport width %d: rect=%+v", label, tc.width, rect)
				}
				if rect.Y < 0 || rect.Y+rect.H > float32(tc.height) {
					t.Fatalf("%q overflows viewport height %d: rect=%+v", label, tc.height, rect)
				}
			}
			detailsLabel := "设备详情"
			ctaLabel := "接入桌面"
			if tc.lang == "en" {
				detailsLabel = "Device details"
				ctaLabel = "Connect Desktop"
			}
			detailsRect, ok1 := tt.Find(detailsLabel)
			ctaRect, ok2 := tt.Find(ctaLabel)
			if !ok1 || !ok2 {
				t.Fatalf("missing right-dock buttons %q/%q", detailsLabel, ctaLabel)
			}
			if detailsRect.X+detailsRect.W > float32(tc.width) || ctaRect.X+ctaRect.W > float32(tc.width) {
				t.Fatalf("dock buttons clipped at %dpx: details=%+v cta=%+v", tc.width, detailsRect, ctaRect)
			}
			for _, bad := range tc.forbid {
				if tt.HasText(bad) {
					t.Fatalf("workbench unexpectedly still renders removed control %q", bad)
				}
			}
		})
	}
}

func TestWorkbenchSessionModeSwitchKeepsBottomDockStable(t *testing.T) {
	a := newTestWorkbenchApp(t, "zh-Hans")
	tt := ui.NewTesterWith(a.view, 1060, 700, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})

	baseOpt, ok := tt.Find("连接选项")
	if !ok {
		t.Fatal("missing 连接选项 in initial workbench")
	}
	baseCTA, ok := tt.Find("接入桌面")
	if !ok {
		t.Fatal("missing 接入桌面 in initial workbench")
	}

	for _, step := range []struct {
		clickTab string
		wantCTA  string
	}{
		{"Agent CLI", "连接 Agent CLI"},
		{"远程 Shell", "连接远程 Shell"},
		{"文件传输", "连接文件传输"},
		{"远程桌面", "接入桌面"},
	} {
		if err := tt.Click(step.clickTab); err != nil {
			t.Fatalf("click %q: %v", step.clickTab, err)
		}
		gotOpt, ok := tt.Find("连接选项")
		if !ok {
			t.Fatalf("missing 连接选项 after switching to %q", step.clickTab)
		}
		gotCTA, ok := tt.Find(step.wantCTA)
		if !ok {
			t.Fatalf("missing CTA %q after switching to %q; texts=%v", step.wantCTA, step.clickTab, tt.Texts())
		}
		if gotCTA.X+gotCTA.W > 1060 {
			t.Fatalf("CTA %q clipped past 1060px after switching to %q: rect=%+v", step.wantCTA, step.clickTab, gotCTA)
		}
		if math.Abs(float64(gotOpt.Y-baseOpt.Y)) > 0.5 {
			t.Fatalf("switching to %q shifted 连接选项 Y from %.1f to %.1f", step.clickTab, baseOpt.Y, gotOpt.Y)
		}
		if math.Abs(float64(gotCTA.Y-baseCTA.Y)) > 0.5 {
			t.Fatalf("switching to %q shifted CTA Y from %.1f to %.1f", step.clickTab, baseCTA.Y, gotCTA.Y)
		}
		gotDetails, ok := tt.Find("设备详情")
		if !ok {
			t.Fatalf("missing 设备详情 after switching to %q", step.clickTab)
		}
		if gotDetails.X+gotDetails.W > 1060 {
			t.Fatalf("设备详情 clipped past 1060px after switching to %q: rect=%+v", step.clickTab, gotDetails)
		}
		if math.Abs(float64(gotCTA.X-baseCTA.X)) > 0.5 || math.Abs(float64(gotCTA.W-baseCTA.W)) > 0.5 {
			t.Fatalf("switching to %q shifted CTA horizontal geometry from %+v to %+v", step.clickTab, baseCTA, gotCTA)
		}
	}
}

func TestThemePresetSelectorsOnlyExpose12TAndN4(t *testing.T) {
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	for _, tc := range []struct {
		name   string
		preset string
		lang   string
		want   []string
		forbid []string
	}{
		{
			name:   "12t-settings-zh",
			preset: PresetID12T,
			lang:   "zh-Hans",
			want:   []string{"12T 光学跳线台", "N4 柔光陶瓷"},
			forbid: []string{"Classic 经典精简面板", "Classic Slate Workbench"},
		},
		{
			name:   "n4-settings-zh",
			preset: PresetIDN4,
			lang:   "zh-Hans",
			want:   []string{"12T 光学跳线台", "N4 柔光陶瓷"},
			forbid: []string{"Classic 经典精简面板", "Classic Slate Workbench"},
		},
		{
			name:   "n4-settings-en",
			preset: PresetIDN4,
			lang:   "en",
			want:   []string{"12T Optical Workbench", "N4 Ceramic Neumorphism"},
			forbid: []string{"Classic Slate Workbench", "Classic 经典精简面板"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestWorkbenchApp(t, tc.lang)
			a.accountPrefs.ThemePreset = tc.preset
			a.activeNav = navSettings
			tt := ui.NewTesterWith(a.view, 1280, 800, opts)
			for _, label := range tc.want {
				if !tt.HasText(label) {
					t.Fatalf("%s missing preset %q; texts=%v", tc.name, label, tt.Texts())
				}
			}
			for _, bad := range tc.forbid {
				if tt.HasText(bad) {
					t.Fatalf("%s still renders retired preset %q", tc.name, bad)
				}
			}
		})
	}
}

func TestN4DevicesHideUnattendedPINAndExposeTransportToggle(t *testing.T) {
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	for _, listMode := range []bool{false, true} {
		modeName := "carousel"
		if listMode {
			modeName = "list"
		}
		t.Run(modeName, func(t *testing.T) {
			releaseSrv := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				<-releaseSrv
				var req client.AccountPreferences
				_ = json.NewDecoder(r.Body).Decode(&req)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"preferences":       req,
					"available_presets": []any{},
				})
			}))
			defer srv.Close()

			a := newTestWorkbenchApp(t, "zh-Hans")
			a.client = client.New(srv.URL)
			a.accountPrefs.ThemePreset = PresetIDN4
			a.fleetListView = listMode
			a.unattendedConnect = true
			if listMode {
				a.activeNav = navFleet
			} else {
				a.activeNav = navWorkspace
			}

			tt := ui.NewTesterWith(a.view, 1280, 800, opts)
			for _, want := range []string{"P2P", "TURN", "立即连接"} {
				rect, ok := tt.Find(want)
				if !ok {
					t.Fatalf("N4 %s missing %q; texts=%v", modeName, want, tt.Texts())
				}
				if rect.X < 0 || rect.X+rect.W > 1280 || rect.Y < 0 || rect.Y+rect.H > 800 {
					t.Fatalf("N4 %s control %q out of bounds: %+v", modeName, want, rect)
				}
			}
			for _, forbid := range []string{"手动确认", "PIN", "输入 6 位无人值守 PIN", "无人值守 PIN"} {
				if tt.HasText(forbid) {
					t.Fatalf("N4 %s own-account device view must not render %q", modeName, forbid)
				}
			}
			var afterClick atomic.Bool
			updateCh := make(chan func(), 8)
			a.updateFn = func(fn func()) {
				if !afterClick.Load() {
					fn()
					return
				}
				updateCh <- fn
			}
			if err := tt.Click("TURN"); err != nil {
				close(releaseSrv)
				t.Fatalf("click TURN in N4 %s: %v", modeName, err)
			}
			afterClick.Store(true)
			close(releaseSrv)
			select {
			case fn := <-updateCh:
				fn()
			case <-time.After(2 * time.Second):
				t.Fatalf("N4 %s timed out waiting for preference sync callback", modeName)
			}
			if a.transportMode != 1 {
				t.Fatalf("transportMode = %d after clicking TURN in N4 %s, want 1", a.transportMode, modeName)
			}
		})
	}
}

func TestSettingsRemovesVideoAndChannelsCategoryInAllDesktopThemes(t *testing.T) {
	t.Setenv("DESKPEER_UI_PREFS_PATH", t.TempDir()+"/ui-prefs.json")
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "12t", preset: PresetID12T},
		{name: "n4", preset: PresetIDN4},
		{name: "minimal", preset: PresetIDMinimal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "en")
			a.accountPrefs.ThemePreset = tc.preset
			a.activeNav = navSettings

			tt := ui.NewTesterWith(a.view, 1280, 800, opts)
			for _, gone := range []string{
				"Video & Channels",
				"Session Channels & Display",
				"Pre-connect Channels",
				"Sharp Text (4:4:4)",
				"Default pre-connect channels",
			} {
				if _, ok := tt.Find(gone); ok {
					t.Fatalf("%s Settings should not render removed Video & Channels content %q; texts=%v", tc.name, gone, tt.Texts())
				}
			}

			if err := tt.Click("Shortcuts & Keyboard"); err != nil {
				t.Fatalf("%s click Shortcuts & Keyboard: %v", tc.name, err)
			}
			if a.settingsCategory != settingsCatShortcuts {
				t.Fatalf("%s settingsCategory after Shortcuts click = %d, want %d", tc.name, a.settingsCategory, settingsCatShortcuts)
			}
			if !tt.HasText("Toggle Full Screen") {
				t.Fatalf("%s shortcuts panel should render after category switch; texts=%v", tc.name, tt.Texts())
			}
		})
	}
}

func TestUpdateProxySettingsRenderedInBoth12TAndN4(t *testing.T) {
	prefsPath := t.TempDir() + "/ui-prefs.json"
	t.Setenv("DESKPEER_UI_PREFS_PATH", prefsPath)
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}

	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "12t", preset: PresetID12T},
		{name: "n4", preset: PresetIDN4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "zh-Hans")
			a.accountPrefs.ThemePreset = tc.preset
			a.activeNav = navSettings
			a.settingsCategory = settingsCatNetwork

			tt := ui.NewTesterWith(a.view, 1280, 1400, opts)
			for _, want := range []string{"更新下载源与代理", "自动（推荐）", "阿里云深圳镜像", "GitHub 官方源", "重新测速", "跟随系统", "直连", "手动代理", "测试代理"} {
				if !tt.HasText(want) {
					t.Fatalf("%s network settings missing %q; texts=%v", tc.name, want, tt.Texts())
				}
			}
			for _, txt := range tt.Texts() {
				if strings.Contains(strings.ToLower(txt), "tcping") {
					t.Fatalf("%s network settings must not display TCPing copy, found %q", tc.name, txt)
				}
			}
			if err := tt.Click("直连"); err != nil {
				t.Fatalf("%s click 直连: %v", tc.name, err)
			}
			if a.localPrefs.UpdateProxy.Mode != "direct" {
				t.Fatalf("%s UpdateProxy.Mode = %q after clicking 直连, want direct", tc.name, a.localPrefs.UpdateProxy.Mode)
			}
			if err := tt.Click("手动代理"); err != nil {
				t.Fatalf("%s click 手动代理: %v", tc.name, err)
			}
			for _, want := range []string{"HTTP", "SOCKS5", "保存代理"} {
				if !tt.HasText(want) {
					t.Fatalf("%s manual proxy form missing %q; texts=%v", tc.name, want, tt.Texts())
				}
			}
		})
	}
}

func rectsOverlap(a, b ui.Rect) bool {
	return a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y
}

func TestTransportSwitchToastDoesNotOverlapConnectCTAIn12TAndN4(t *testing.T) {
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	for _, tc := range []struct {
		name   string
		preset string
		nav    int
		cta    string
	}{
		{name: "12t-workbench", preset: PresetID12T, nav: navWorkspace, cta: "接入桌面"},
		{name: "n4-devices", preset: PresetIDN4, nav: navFleet, cta: "立即连接"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			releaseSrv := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				<-releaseSrv
				var req client.AccountPreferences
				_ = json.NewDecoder(r.Body).Decode(&req)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"preferences":       req,
					"available_presets": []any{},
				})
			}))
			defer srv.Close()

			a := newTestWorkbenchApp(t, "zh-Hans")
			a.client = client.New(srv.URL)
			a.accountPrefs.ThemePreset = tc.preset
			a.activeNav = tc.nav
			tt := ui.NewTesterWith(a.view, 1060, 700, opts)

			var afterClick atomic.Bool
			updateCh := make(chan func(), 8)
			a.updateFn = func(fn func()) {
				if !afterClick.Load() {
					fn()
					return
				}
				updateCh <- fn
			}
			if tc.preset == PresetID12T && tc.nav == navWorkspace {
				if err := tt.Click("连接选项"); err != nil {
					close(releaseSrv)
					t.Fatalf("%s click 连接选项: %v", tc.name, err)
				}
				tt.Frame()
			}
			if err := tt.Click("TURN"); err != nil {
				close(releaseSrv)
				t.Fatalf("%s click TURN: %v", tc.name, err)
			}
			toastRect, ok := tt.Find("已手动为下次会话启用 TURN 中继")
			if !ok {
				close(releaseSrv)
				t.Fatalf("%s missing TURN switch toast; texts=%v", tc.name, tt.Texts())
			}
			ctaRect, ok := tt.Find(tc.cta)
			if !ok {
				close(releaseSrv)
				t.Fatalf("%s missing CTA %q; texts=%v", tc.name, tc.cta, tt.Texts())
			}
			if rectsOverlap(toastRect, ctaRect) {
				close(releaseSrv)
				t.Fatalf("%s toast %+v overlaps Connect CTA %q %+v", tc.name, toastRect, tc.cta, ctaRect)
			}
			if detailsRect, ok := tt.Find("设备详情"); ok && rectsOverlap(toastRect, detailsRect) {
				close(releaseSrv)
				t.Fatalf("%s toast %+v overlaps 设备详情 %+v", tc.name, toastRect, detailsRect)
			}
			afterClick.Store(true)
			close(releaseSrv)
			select {
			case fn := <-updateCh:
				fn()
			case <-time.After(2 * time.Second):
				t.Fatalf("%s timed out waiting for TURN update callback", tc.name)
			}
		})
	}
}

func TestTransportStatusAppearsOnceIn12TAndN4(t *testing.T) {
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	countMatching := func(texts []string, substr string) int {
		n := 0
		for _, txt := range texts {
			if strings.Contains(txt, substr) {
				n++
			}
		}
		return n
	}

	for _, tc := range []struct {
		name   string
		preset string
		nav    int
	}{
		{name: "12t-workbench", preset: PresetID12T, nav: navWorkspace},
		{name: "n4-devices", preset: PresetIDN4, nav: navFleet},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "zh-Hans")
			a.accountPrefs.ThemePreset = tc.preset
			a.activeNav = tc.nav
			a.transportMode = 0
			tt := ui.NewTesterWith(a.view, 1280, 800, opts)

			if n := countMatching(tt.Texts(), "P2P 直连"); n != 1 {
				t.Fatalf("%s P2P mode: P2P 直连 count = %d, want 1; texts=%v", tc.name, n, tt.Texts())
			}
			if n := countMatching(tt.Texts(), "TURN 手动开启"); n != 0 {
				t.Fatalf("%s P2P mode: unexpected TURN 手动开启 count = %d", tc.name, n)
			}

			a.transportMode = 1
			ttTurn := ui.NewTesterWith(a.view, 1280, 800, opts)
			if n := countMatching(ttTurn.Texts(), "TURN 手动开启"); n != 1 {
				t.Fatalf("%s TURN mode: TURN 手动开启 count = %d, want 1; texts=%v", tc.name, n, ttTurn.Texts())
			}
			if n := countMatching(ttTurn.Texts(), "P2P 直连"); n != 0 {
				t.Fatalf("%s TURN mode: unexpected P2P 直连 count = %d; texts=%v", tc.name, n, ttTurn.Texts())
			}
			if n := countMatching(ttTurn.Texts(), "TURN 中继"); n != 0 {
				t.Fatalf("%s TURN mode: unexpected duplicate TURN 中继 count = %d; texts=%v", tc.name, n, ttTurn.Texts())
			}
		})
	}
}

func TestSettingsNetworkOmitsRedundantTURNToggleAndNodeSelectorIn12TAndN4(t *testing.T) {
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	for _, tc := range []struct {
		name   string
		preset string
	}{
		{name: "12t", preset: PresetID12T},
		{name: "n4", preset: PresetIDN4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "zh-Hans")
			a.accountPrefs.ThemePreset = tc.preset
			a.activeNav = navSettings
			a.settingsCategory = settingsCatNetwork
			a.turnNodes = []client.TURNNode{{Host: "43.139.148.5", Label: "广州 1 (4M)"}}

			tt := ui.NewTesterWith(a.view, 1280, 1400, opts)
			for _, want := range []string{"信令服务器", "自定义 STUN / TURN 中继", "更新下载源与代理"} {
				if !tt.HasText(want) {
					t.Fatalf("%s network settings missing %q; texts=%v", tc.name, want, tt.Texts())
				}
			}
			for _, forbid := range []string{"默认采用 P2P 直连，仅在手动选择时启用 TURN 中继。", "默认使用 TURN 中继", "TURN 中继节点", "自动选择 (最低延迟)", "测速刷新节点", "广州 1 (4M)"} {
				if tt.HasText(forbid) {
					t.Fatalf("%s network settings still renders removed control %q", tc.name, forbid)
				}
			}
		})
	}
}

func TestTransportToggleDefaultsToP2PAndPersistsAcrossRestart(t *testing.T) {
	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			var (
				mu            sync.Mutex
				savedOnServer []bool
			)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req client.AccountPreferences
				_ = json.NewDecoder(r.Body).Decode(&req)
				mu.Lock()
				savedOnServer = append(savedOnServer, req.DefaultTurn)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"preferences":       req,
					"available_presets": []any{},
				})
			}))
			defer srv.Close()

			a := newTestWorkbenchApp(t, "zh-Hans")
			t.Cleanup(func() { a.quitting.Store(true) })
			updateCh := make(chan func(), 16)
			a.updateFn = func(fn func()) {
				updateCh <- fn
			}
			waitAndDrainUpdate := func() {
				t.Helper()
				select {
				case fn := <-updateCh:
					fn()
				case <-time.After(3 * time.Second):
					t.Fatalf("%s timed out waiting for async preference save callback", preset)
				}
				for {
					select {
					case fn := <-updateCh:
						fn()
					default:
						return
					}
				}
			}
			a.initLocalUIPrefs("")
			a.client = client.New(srv.URL)
			a.accountPrefs.ThemePreset = preset
			a.activeNav = navWorkspace
			if a.transportMode != 0 || a.accountPrefs.DefaultTurn {
				t.Fatalf("%s fresh startup transportMode=%d DefaultTurn=%v, want P2P (0, false)", preset, a.transportMode, a.accountPrefs.DefaultTurn)
			}

			tt := ui.NewTesterWith(a.view, 1280, 800, opts)
			if preset == PresetID12T {
				if err := tt.Click("连接选项"); err != nil {
					t.Fatalf("%s click 连接选项: %v", preset, err)
				}
				tt.Frame()
			}
			if err := tt.Click("TURN"); err != nil {
				t.Fatalf("%s click TURN: %v", preset, err)
			}
			waitAndDrainUpdate()
			if a.transportMode != 1 || !a.accountPrefs.DefaultTurn {
				t.Fatalf("%s after TURN click: transportMode=%d DefaultTurn=%v, want (1, true)", preset, a.transportMode, a.accountPrefs.DefaultTurn)
			}

			restartedTurn := &app{}
			restartedTurn.initLocalUIPrefs("")
			if restartedTurn.transportMode != 1 || !restartedTurn.accountPrefs.DefaultTurn {
				t.Fatalf("%s after restart with TURN saved: transportMode=%d DefaultTurn=%v, want (1, true)", preset, restartedTurn.transportMode, restartedTurn.accountPrefs.DefaultTurn)
			}

			if err := tt.Click("P2P"); err != nil {
				t.Fatalf("%s click P2P: %v", preset, err)
			}
			waitAndDrainUpdate()
			if a.transportMode != 0 || a.accountPrefs.DefaultTurn {
				t.Fatalf("%s after P2P click: transportMode=%d DefaultTurn=%v, want (0, false)", preset, a.transportMode, a.accountPrefs.DefaultTurn)
			}

			restartedP2P := &app{}
			restartedP2P.initLocalUIPrefs("")
			if restartedP2P.transportMode != 0 || restartedP2P.accountPrefs.DefaultTurn {
				t.Fatalf("%s after restart with P2P saved: transportMode=%d DefaultTurn=%v, want (0, false)", preset, restartedP2P.transportMode, restartedP2P.accountPrefs.DefaultTurn)
			}
		})
	}
}
