package main

import (
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/protocol"
)

func testFakePresenterVisible(p *r2FakePresenter) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.visible
}

func testSessionTooltipVisible(tt *ui.Tester, text string) bool {
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleTooltip {
			continue
		}
		if strings.Contains(info.Name, text) || strings.Contains(info.Value, text) || strings.Contains(info.Description, text) {
			return true
		}
	}
	return false
}

func testSessionTooltipAnchor(t *testing.T, tt *ui.Tester, preset string) (ui.Rect, string) {
	t.Helper()
	if preset == PresetIDN4 {
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleButton && info.Name == "Audio" {
				return info.Bounds, "Audio"
			}
		}
		t.Fatalf("N4 session top bar missing Audio button; texts=%v", tt.Texts())
	}
	rect, ok := tt.Find("Display")
	if !ok {
		t.Fatalf("%s session top bar missing Display button; texts=%v", preset, tt.Texts())
	}
	return rect, "Display settings"
}

func TestSessionTopBarTooltipYieldsNativePresenterInAllDesktopThemes(t *testing.T) {
	for _, preset := range []string{PresetID12T, PresetIDN4, PresetIDMinimal} {
		t.Run(preset, func(t *testing.T) {
			a := newTestWorkbenchApp(t, "en")
			a.accountPrefs.ThemePreset = preset
			a.localPrefs = defaultLocalUIPrefs()

			surf := &r2FakeSurface{w: 64, h: 64}
			frame := &decodedVideoFrame{nativeSurface: surf, onRecycle: surf.Release, sourceWidth: 64, sourceHeight: 64}
			pres := &r2FakePresenter{stats: display.PresenterStats{Backend: "d3d11-dxgi"}}
			cs := &controllerSession{
				app:              a,
				id:               "sess-tooltip-" + preset,
				targetID:         "mac-1",
				targetName:       "macmini.local",
				targetPlatform:   "darwin",
				activeVideoCodec: protocol.VideoCodecAV1,
				videoSettings:    protocol.VideoSettings{Width: 64, Height: 64, FPS: 60},
				bitmap:           ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 64))),
				done:             make(chan struct{}),
				monitors:         []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
				selectedMonitor:  0,
				resolutionPresets: []protocol.ResolutionPreset{
					{Name: "Native", Width: 1920, Height: 1080},
					{Name: "720p", Width: 1280, Height: 720},
				},
				videoFPSIndex:          1,
				videoResolutionIndex:   0,
				videoCodecChoices:      []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
				videoCodecIndex:        0,
				permissions:            protocol.AllPermissions(),
				heldKeys:               make(map[heldKey]bool),
				suppressedShortcutKeys: make(map[uint32]bool),
			}
			cs.mediaConnected.Store(true)
			cs.firstFrameReady.Store(true)
			cs.activeTab.Store(true)
			cs.occludedUIPart.Store(false)
			cs.videoPresent.mu.Lock()
			cs.videoPresent.presented = frame
			cs.videoPresent.mu.Unlock()
			cs.presenterBridge.presenter = pres
			cs.presenterBridge.visible = true
			cs.presenterBridge.bitmapSynced = false
			cs.presenterBridge.presentedFrame = frame
			cs.initNativePresenterBridge()
			pres.SetVisible(true)
			a.session = cs
			a.sessions = []*controllerSession{cs}

			tt := ui.NewTester(a.sessionView, 1280, 800)
			tt.Move(640, 420)
			tt.Frame()
			if !testFakePresenterVisible(pres) {
				t.Fatalf("native presenter should be visible before hovering the top bar: bridgeVisible=%v occludedCache=%v tooltip=%v occluded=%v toast=%q",
					cs.presenterBridge.visible, cs.occludedUIPart.Load(), cs.chromeTooltipVisible, isVideoStageOccluded(cs), cs.sessionToastSnapshot())
			}
			anchor, tip := testSessionTooltipAnchor(t, tt, preset)
			if testSessionTooltipVisible(tt, tip) {
				t.Fatalf("tooltip %q rendered before hovering its anchor; access=%+v", tip, tt.AccessAll())
			}

			tt.Move(anchor.X+anchor.W/2, anchor.Y+anchor.H/2)
			tt.Advance(2 * time.Second)
			if !testSessionTooltipVisible(tt, tip) {
				t.Fatalf("tooltip %q did not appear on hover; access=%+v", tip, tt.AccessAll())
			}
			if !cs.chromeTooltipVisible || !cs.occludedUIPart.Load() {
				t.Fatalf("tooltip didn't mark occlusion: visible=%v occluded=%v", cs.chromeTooltipVisible, cs.occludedUIPart.Load())
			}
			if testFakePresenterVisible(pres) {
				t.Fatal("native presenter must yield while the top-bar tooltip is visible")
			}

			tt.Move(640, 420)
			tt.Advance(2 * time.Second)
			if testSessionTooltipVisible(tt, tip) {
				t.Fatalf("tooltip %q remained after the pointer left; access=%+v", tip, tt.AccessAll())
			}
			if cs.chromeTooltipVisible || cs.occludedUIPart.Load() {
				t.Fatalf("tooltip occlusion didn't clear after pointer left: visible=%v occluded=%v", cs.chromeTooltipVisible, cs.occludedUIPart.Load())
			}
			if !testFakePresenterVisible(pres) {
				cs.presenterBridge.mu.Lock()
				bridgeVisible, needsPresent := cs.presenterBridge.visible, cs.presenterBridge.needsPresent
				cs.presenterBridge.mu.Unlock()
				pres.mu.Lock()
				events := append([]string(nil), pres.events...)
				pres.mu.Unlock()
				t.Fatalf("native presenter did not restore after the top-bar tooltip disappeared: bridgeVisible=%v needsPresent=%v occluded=%v tooltip=%v events=%v",
					bridgeVisible, needsPresent, cs.occludedUIPart.Load(), cs.chromeTooltipVisible, events)
			}
		})
	}
}

func TestSessionTooltipKeepsButtonAccessibleDescription(t *testing.T) {
	a := newTestWorkbenchApp(t, "en")
	a.accountPrefs.ThemePreset = PresetID12T
	a.localPrefs = defaultLocalUIPrefs()
	cs := &controllerSession{
		app:                    a,
		id:                     "sess-tooltip-desc",
		targetName:             "macmini.local",
		targetPlatform:         "darwin",
		bitmap:                 ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 64))),
		done:                   make(chan struct{}),
		permissions:            protocol.AllPermissions(),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	cs.firstFrameReady.Store(true)
	cs.mediaConnected.Store(true)
	cs.activeTab.Store(true)
	a.session = cs
	a.sessions = []*controllerSession{cs}

	tt := ui.NewTester(a.sessionView, 1280, 800)
	found := false
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == "Display settings" {
			if !strings.Contains(info.Description, "Display settings") {
				t.Fatalf("Display button tooltip description = %q, want Display settings", info.Description)
			}
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("Display settings button not found in accessibility tree: %+v", tt.AccessAll())
	}
}
