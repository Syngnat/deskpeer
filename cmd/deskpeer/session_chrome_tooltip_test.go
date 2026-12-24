package main

import (
	"image"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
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

func newTopBarTooltipClickTestSession(t *testing.T, preset string) (*app, *controllerSession, *r2FakePresenter) {
	t.Helper()
	a := newTestWorkbenchApp(t, "en")
	a.accountPrefs.ThemePreset = preset
	a.localPrefs = defaultLocalUIPrefs()

	surf := &r2FakeSurface{w: 64, h: 64}
	frame := &decodedVideoFrame{nativeSurface: surf, onRecycle: surf.Release, sourceWidth: 64, sourceHeight: 64}
	pres := &r2FakePresenter{stats: display.PresenterStats{Backend: "d3d11-dxgi"}}
	cs := &controllerSession{
		app:              a,
		id:               "sess-click-" + preset,
		targetID:         "win-1",
		targetName:       "WIN-HOST",
		targetPlatform:   "windows",
		activeVideoCodec: protocol.VideoCodecHEVC,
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
		videoCodecChoices:      []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecVP9},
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
	return a, cs, pres
}

func testFakePresenterClearEvents(p *r2FakePresenter) {
	p.mu.Lock()
	p.events = nil
	p.mu.Unlock()
}

func testFakePresenterEvents(p *r2FakePresenter) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.events...)
}

func TestSessionTopBarTooltipClickDoesNotBounceNativePresenter(t *testing.T) {
	for _, preset := range []string{PresetID12T, PresetIDMinimal, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			a, cs, pres := newTopBarTooltipClickTestSession(t, preset)
			tt := ui.NewTester(a.sessionView, 1280, 800)
			tt.Move(640, 420)
			tt.Frame()
			if !testFakePresenterVisible(pres) {
				t.Fatalf("%s: presenter should be visible before hover", preset)
			}

			anchor, tip := testSessionTooltipAnchor(t, tt, preset)
			cx, cy := anchor.X+anchor.W/2, anchor.Y+anchor.H/2
			tt.Move(cx, cy)
			tt.Advance(2 * time.Second)
			if !testSessionTooltipVisible(tt, tip) || testFakePresenterVisible(pres) {
				t.Fatalf("%s: expected tooltip visible and presenter hidden before press (tip=%v vis=%v)",
					preset, testSessionTooltipVisible(tt, tip), testFakePresenterVisible(pres))
			}

			testFakePresenterClearEvents(pres)
			// Press dismisses the tooltip immediately; press-through occlusion hold
			// must keep the native presenter hidden instead of flashing ON before release.
			tt.Press(cx, cy)
			tt.Frame()
			if testFakePresenterVisible(pres) {
				t.Fatalf("%s: presenter bounced ON during mouse press after tooltip dismissal; events=%v",
					preset, testFakePresenterEvents(pres))
			}
			for _, ev := range testFakePresenterEvents(pres) {
				if ev == "set_visible(true)" {
					t.Fatalf("%s: unexpected set_visible(true) bounce during press: %v", preset, testFakePresenterEvents(pres))
				}
			}

			// Releasing opens the popover directly without any presenter visibility bounce.
			tt.Release(cx, cy)
			tt.Frame()
			wantOpen := cs.displayPopoverOpen
			if preset == PresetIDN4 {
				wantOpen = cs.audioPopoverOpen
			}
			if !wantOpen {
				t.Fatalf("%s: expected popover open after release (disp=%v aud=%v)", preset, cs.displayPopoverOpen, cs.audioPopoverOpen)
			}
			if testFakePresenterVisible(pres) {
				t.Fatalf("%s: presenter must remain hidden while popover is open", preset)
			}
			for _, ev := range testFakePresenterEvents(pres) {
				if ev == "set_visible(true)" {
					t.Fatalf("%s: unexpected set_visible(true) bounce across tooltip->click->popover: %v",
						preset, testFakePresenterEvents(pres))
				}
			}

			// Close popover, then hover+click a non-occluding button (Diagnostics):
			// press keeps presenter hidden, release restores it cleanly once.
			cs.closeAllSessionPopovers()
			cs.markUIStateDirty()
			tt.Move(640, 420)
			tt.Advance(2 * time.Second)
			if !testFakePresenterVisible(pres) {
				t.Fatalf("%s: presenter did not restore after closing popover", preset)
			}
			diagName := "Diagnostics / PIN"
			if preset == PresetIDN4 {
				diagName = "Diagnostics"
			}
			diagRect, ok := tt.Find(diagName)
			if !ok {
				t.Fatalf("%s: missing %q button", preset, diagName)
			}
			dx, dy := diagRect.X+diagRect.W/2, diagRect.Y+diagRect.H/2
			tt.Move(dx, dy)
			tt.Advance(2 * time.Second)
			if testFakePresenterVisible(pres) {
				t.Fatalf("%s: presenter should hide while Diagnostics tooltip is visible", preset)
			}
			testFakePresenterClearEvents(pres)
			tt.Press(dx, dy)
			tt.Frame()
			if testFakePresenterVisible(pres) {
				t.Fatalf("%s: presenter bounced ON while pressing Diagnostics; events=%v", preset, testFakePresenterEvents(pres))
			}
			tt.Release(dx, dy)
			tt.Frame()
			if !cs.diagnosticsOpen.Load() {
				t.Fatalf("%s: Diagnostics drawer did not open", preset)
			}
			if cs.chromePressOcclusionHold {
				t.Fatalf("%s: chromePressOcclusionHold leaked after release", preset)
			}
			if !testFakePresenterVisible(pres) {
				t.Fatalf("%s: presenter should restore cleanly after releasing Diagnostics", preset)
			}
		})
	}
}

func TestSession12TPopoverSwitchPressDoesNotBounceNativePresenter(t *testing.T) {
	a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)
	tt := ui.NewTester(a.sessionView, 1280, 800)

	if err := tt.Click("Display settings"); err != nil {
		t.Fatalf("click Display settings: %v", err)
	}
	if !cs.displayPopoverOpen || testFakePresenterVisible(pres) {
		t.Fatalf("expected Display popover open and presenter hidden (open=%v vis=%v)",
			cs.displayPopoverOpen, testFakePresenterVisible(pres))
	}

	ctrlRect, ok := tt.Find("Control actions")
	if !ok {
		t.Fatal("missing Control actions button")
	}
	cx, cy := ctrlRect.X+ctrlRect.W/2, ctrlRect.Y+ctrlRect.H/2
	testFakePresenterClearEvents(pres)

	// Mouse-down triggers Display's PressedOutside(), closing Display before Controls.Clicked() runs.
	tt.Press(cx, cy)
	tt.Frame()
	if testFakePresenterVisible(pres) {
		t.Fatalf("presenter bounced ON while pressing Controls to switch from Display: events=%v", testFakePresenterEvents(pres))
	}

	tt.Release(cx, cy)
	tt.Frame()
	if !cs.actionsPopoverOpen || cs.displayPopoverOpen {
		t.Fatalf("expected Actions popover open and Display closed (disp=%v act=%v)", cs.displayPopoverOpen, cs.actionsPopoverOpen)
	}
	for _, ev := range testFakePresenterEvents(pres) {
		if ev == "set_visible(true)" {
			t.Fatalf("unexpected set_visible(true) bounce during popover switch: %v", testFakePresenterEvents(pres))
		}
	}
}

func TestSessionN4TopBarControlsClickableWhilePopoverOpen(t *testing.T) {
	for _, fullscreen := range []bool{false, true} {
		name := "windowed"
		if fullscreen {
			name = "fullscreen_peek"
		}
		t.Run(name, func(t *testing.T) {
			a, cs, _ := newTopBarTooltipClickTestSession(t, PresetIDN4)
			cs.n4Cache.fullscreenFn = func() bool { return fullscreen }
			tt := ui.NewTester(a.sessionView, 1280, 800)
			if fullscreen {
				if err := tt.Click("Show top bar"); err != nil {
					t.Fatalf("open fullscreen floating capsule: %v", err)
				}
			}

			if err := tt.Click("Display"); err != nil {
				t.Fatalf("click Display: %v", err)
			}
			if !cs.displayPopoverOpen {
				t.Fatal("expected Display popover open")
			}

			// Clicking Actions while Display is open must switch in a single click
			// (session-pop-dismiss must not cover the top bar or floating capsule).
			if err := tt.Click("Actions"); err != nil {
				t.Fatalf("click Actions while Display open: %v", err)
			}
			if !cs.actionsPopoverOpen || cs.displayPopoverOpen {
				t.Fatalf("Display->Actions single-click failed: disp=%v act=%v", cs.displayPopoverOpen, cs.actionsPopoverOpen)
			}

			if err := tt.Click("Audio"); err != nil {
				t.Fatalf("click Audio while Actions open: %v", err)
			}
			if !cs.audioPopoverOpen || cs.actionsPopoverOpen {
				t.Fatalf("Actions->Audio single-click failed: act=%v aud=%v", cs.actionsPopoverOpen, cs.audioPopoverOpen)
			}

			if err := tt.Click("Diagnostics"); err != nil {
				t.Fatalf("click Diagnostics while Audio open: %v", err)
			}
			if !cs.diagnosticsOpen.Load() || cs.audioPopoverOpen {
				t.Fatalf("Audio->Diagnostics single-click failed: diag=%v aud=%v", cs.diagnosticsOpen.Load(), cs.audioPopoverOpen)
			}

			// Clicking the stage below the top bar still dismisses an open popover.
			if err := tt.Click("Display"); err != nil {
				t.Fatalf("reopen Display: %v", err)
			}
			if !cs.displayPopoverOpen {
				t.Fatal("expected Display reopened")
			}
			tt.Press(120, 420)
			tt.Release(120, 420)
			tt.Frame()
			if cs.displayPopoverOpen {
				t.Fatal("clicking stage below top bar must dismiss open popover")
			}
		})
	}
}

func TestDeferredPresenterHideWaitsUntilAfterPaintPresent(t *testing.T) {
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			a, cs, pres := newTopBarTooltipClickTestSession(t, preset)
			var pendingHide []func()
			cs.presenterBridge.deferHidePostFn = func(fn func()) {
				pendingHide = append(pendingHide, fn)
			}

			tt := ui.NewTester(a.sessionView, 1280, 800)
			if !testFakePresenterVisible(pres) {
				t.Fatalf("%s: presenter should start visible", preset)
			}

			btn := "Display settings"
			if preset == PresetIDN4 {
				btn = "Display"
			}
			if err := tt.Click(btn); err != nil {
				t.Fatalf("%s: click %q: %v", preset, btn, err)
			}
			if !cs.displayPopoverOpen {
				t.Fatalf("%s: expected Display popover open", preset)
			}
			// During Build+Paint+Present, childHWND stays visible so MyGo's swapchain
			// finishes presenting the synced bitmap + popover before hiding childHWND.
			if !testFakePresenterVisible(pres) {
				t.Fatalf("%s: presenter hid synchronously before post-present callback ran", preset)
			}
			if cs.directDisplayActive() {
				t.Fatalf("%s: directDisplayActive should flip false immediately on occlusion", preset)
			}
			if len(pendingHide) != 1 {
				t.Fatalf("%s: scheduled post-present hides = %d, want 1", preset, len(pendingHide))
			}

			// Post-present main-loop callback hides childHWND cleanly onto the painted frame.
			pendingHide[0]()
			if testFakePresenterVisible(pres) {
				t.Fatalf("%s: presenter did not hide when post-present callback ran", preset)
			}

			// Stale callback cancellation: if occlusion clears and direct present resumes
			// before an older deferred hide callback runs, the stale callback must be a no-op.
			pendingHide = nil
			cs.closeAllSessionPopovers()
			cs.markUIStateDirty()
			tt.Frame()
			if !testFakePresenterVisible(pres) {
				t.Fatalf("%s: presenter did not restore after closing popover", preset)
			}
			cs.displayPopoverOpen = true
			cs.markUIStateDirty()
			tt.Frame()
			if len(pendingHide) != 1 {
				t.Fatalf("%s: expected 1 scheduled hide, got %d", preset, len(pendingHide))
			}
			stale := pendingHide[0]
			cs.displayPopoverOpen = false
			cs.markUIStateDirty()
			tt.Frame()
			stale()
			if !testFakePresenterVisible(pres) {
				t.Fatalf("%s: stale deferred hide callback hid an un-occluded presenter", preset)
			}
		})
	}
}

func TestAwaitPresenterHideCompositionWithBoundsAndSecondFlush(t *testing.T) {
	// Fast flush (< minWait, e.g. 120-240Hz or immediate DwmFlush): runs a second
	// flush within budget and waits at least minWait so MyGo's fallback frame is
	// latched by DWM before hiding childHWND.
	var fastCalls atomic.Int32
	start := time.Now()
	awaitPresenterHideCompositionWith(func() {
		fastCalls.Add(1)
	}, 12*time.Millisecond, 60*time.Millisecond)
	elapsed := time.Since(start)
	if got := fastCalls.Load(); got != 2 {
		t.Fatalf("fast flush count = %d, want 2", got)
	}
	if elapsed < 10*time.Millisecond {
		t.Fatalf("fast flush elapsed = %v, want >= ~12ms minWait", elapsed)
	}

	// Normal flush (>= minWait, e.g. 60Hz single refresh): stops after 1 flush.
	var normalCalls atomic.Int32
	awaitPresenterHideCompositionWith(func() {
		normalCalls.Add(1)
		time.Sleep(15 * time.Millisecond)
	}, 8*time.Millisecond, 60*time.Millisecond)
	if got := normalCalls.Load(); got != 1 {
		t.Fatalf("normal flush count = %d, want 1", got)
	}

	// Hung flush: bounded strictly by maxWait so UI hide never stalls forever.
	releaseHung := make(chan struct{})
	defer close(releaseHung)
	start = time.Now()
	awaitPresenterHideCompositionWith(func() {
		<-releaseHung
	}, 8*time.Millisecond, 25*time.Millisecond)
	if elapsed := time.Since(start); elapsed > 120*time.Millisecond {
		t.Fatalf("hung flush exceeded maxWait bound: elapsed=%v", elapsed)
	}
}

func TestDeferredPresenterHideTwoStageDWMComposeBarrierAndFirstKeystrokeIME(t *testing.T) {
	prevHold := imeComposeHoldDuration
	imeComposeHoldDuration = 200 * time.Millisecond
	t.Cleanup(func() { imeComposeHoldDuration = prevHold })

	a, cs, pres := newTopBarTooltipClickTestSession(t, PresetIDN4)
	t.Cleanup(cs.clearIMEOccludeHold)
	cs.localIME.Store(true)

	mainQ := make(chan func(), 8)
	enqueueMain := func(fn func()) {
		mainQ <- fn
	}
	popMain := func(timeout time.Duration) func() {
		select {
		case fn := <-mainQ:
			return fn
		case <-time.After(timeout):
			return nil
		}
	}

	composeEntered := make(chan struct{}, 4)
	composeRelease := make(chan struct{})
	cs.presenterBridge.deferHidePostFn = enqueueMain
	cs.presenterBridge.deferHideComposeWaitFn = func() {
		composeEntered <- struct{}{}
		<-composeRelease
	}

	tt := ui.NewTester(a.sessionView, 1280, 800)
	if !testFakePresenterVisible(pres) {
		t.Fatal("presenter must start visible")
	}

	// First keystroke of Local IME composition starts occlusion.
	cs.handleComposeInput("ni", 2)
	tt.Frame()
	if !testFakePresenterVisible(pres) {
		t.Fatal("childHWND hid during WM_PAINT before Stage 1 ran (causes 1-frame black flash on first keystroke)")
	}

	// Stage 1 runs after WM_PAINT and starts the off-main-thread DWM barrier.
	stage1 := popMain(time.Second)
	if stage1 == nil {
		t.Fatal("expected Stage 1 post-present callback queued")
	}
	stage1()
	select {
	case <-composeEntered:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for DWM composition barrier to start")
	}
	if !testFakePresenterVisible(pres) {
		t.Fatal("childHWND hid BEFORE DwmFlush finished composing MyGoSurface")
	}

	// Once DWM finishes composing MyGoSurface's fallback video+preedit frame,
	// Stage 2 runs on the main loop and hides childHWND cleanly.
	close(composeRelease)
	stage2 := popMain(time.Second)
	if stage2 == nil {
		t.Fatal("expected Stage 2 callback after DwmFlush")
	}
	stage2()
	if testFakePresenterVisible(pres) {
		t.Fatal("childHWND did not hide after Stage 2 completed")
	}

	// Early un-occlusion before Stage 1 must skip DwmFlush completely.
	cs.clearIMEOccludeHold()
	cs.handleComposeInput("", 0)
	cs.clearIMEOccludeHold()
	tt.Frame()
	if !testFakePresenterVisible(pres) {
		t.Fatal("presenter should restore once IME hold clears")
	}
	var skippedCompose atomic.Int32
	cs.presenterBridge.deferHideComposeWaitFn = func() {
		skippedCompose.Add(1)
	}
	cs.displayPopoverOpen = true
	cs.markUIStateDirty()
	tt.Frame()
	cs.displayPopoverOpen = false
	cs.markUIStateDirty()
	tt.Frame()
	if fn := popMain(100 * time.Millisecond); fn != nil {
		fn()
	}
	time.Sleep(15 * time.Millisecond)
	if got := skippedCompose.Load(); got != 0 {
		t.Fatalf("cancelled hide still ran DwmFlush barrier %d times, want 0", got)
	}
	if !testFakePresenterVisible(pres) {
		t.Fatal("cancelled hide unexpectedly hid restored presenter")
	}
}

func TestLateOcclusionWaitsForFallbackBitmapDrawBeforeSchedulingHide(t *testing.T) {
	a, cs, pres := newTopBarTooltipClickTestSession(t, PresetIDN4)

	mainQ := make(chan func(), 8)
	enqueueMain := func(fn func()) {
		mainQ <- fn
	}
	popMain := func(timeout time.Duration) func() {
		select {
		case fn := <-mainQ:
			return fn
		case <-time.After(timeout):
			return nil
		}
	}

	var invalidates atomic.Int32
	var composeCalls atomic.Int32
	cs.presenterBridge.deferHidePostFn = enqueueMain
	cs.presenterBridge.deferHideInvalidateFn = func() {
		invalidates.Add(1)
	}
	cs.presenterBridge.deferHideComposeWaitFn = func() {
		composeCalls.Add(1)
	}

	tt := ui.NewTester(a.sessionView, 1280, 800)
	if !testFakePresenterVisible(pres) {
		t.Fatal("presenter must start visible after unoccluded direct paint")
	}

	// Simulate occlusion engaging AFTER drawVideoStage already skipped MyGo
	// bitmap painting (fallbackDrawn == false).
	cs.displayPopoverOpen = true
	cs.markUIStateDirty()
	cs.handleOccludedPresenterBeforeHide()

	stage1 := popMain(time.Second)
	if stage1 == nil {
		t.Fatal("expected Stage 1 callback queued")
	}
	stage1()
	if got := invalidates.Load(); got != 1 {
		t.Fatalf("Stage 1 invalidate count = %d, want 1", got)
	}
	if got := composeCalls.Load(); got != 0 {
		t.Fatalf("Stage 1 ran DWM compose barrier %d times before fallback bitmap painted, want 0", got)
	}
	if !testFakePresenterVisible(pres) {
		t.Fatal("childHWND hid before fallback bitmap painted onto MyGoSurface")
	}

	// Next WM_PAINT runs drawVideoStage with occlusion active, painting
	// cs.bitmap onto MyGoSurface and arming Stage 1 -> Stage 2 cleanly.
	tt.Frame()
	if !testFakePresenterVisible(pres) {
		t.Fatal("childHWND hid synchronously during fallback WM_PAINT")
	}
	retryStage1 := popMain(time.Second)
	if retryStage1 == nil {
		t.Fatal("expected Stage 1 callback after fallback bitmap draw")
	}
	retryStage1()
	stage2 := popMain(time.Second)
	if stage2 == nil {
		t.Fatal("expected Stage 2 callback after DWM compose barrier")
	}
	stage2()
	if got := composeCalls.Load(); got != 1 {
		t.Fatalf("DWM compose barrier calls = %d, want 1", got)
	}
	if testFakePresenterVisible(pres) {
		t.Fatal("childHWND did not hide after fallback bitmap painted and DWM composed")
	}
}

func TestClosingSessionPopoverRestoresStageKeyboardFocus(t *testing.T) {
	for _, preset := range []string{PresetID12T, PresetIDN4} {
		t.Run(preset, func(t *testing.T) {
			a, cs, _ := newTopBarTooltipClickTestSession(t, preset)
			pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
			if err != nil {
				t.Fatalf("NewPeerConnection: %v", err)
			}
			t.Cleanup(func() { _ = pc.Close() })
			dc, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
			if err != nil {
				t.Fatalf("CreateDataChannel: %v", err)
			}
			cs.channels = session.Channels{Input: dc}
			cs.inputReady = true
			var sent []input.Event
			cs.inputSender = func(ev input.Event) {
				sent = append(sent, ev)
			}

			tt := ui.NewTester(a.sessionView, 1280, 800)
			btn := "Display settings"
			if preset == PresetIDN4 {
				btn = "Display"
			}
			if err := tt.Click(btn); err != nil {
				t.Fatalf("%s: open Display popover: %v", preset, err)
			}
			if !cs.displayPopoverOpen {
				t.Fatalf("%s: expected Display popover open", preset)
			}

			// Close popover by clicking the toggle button again: focus must return to
			// the remote video stage so typing Space forwards to remote instead of
			// re-activating the top-bar Display button (and flashing the stage).
			if err := tt.Click(btn); err != nil {
				t.Fatalf("%s: close Display popover: %v", preset, err)
			}
			if cs.displayPopoverOpen {
				t.Fatalf("%s: expected Display popover closed", preset)
			}
			tt.Frame()

			tt.Key(0, ui.KeySpace)
			tt.Frame()
			if cs.displayPopoverOpen {
				t.Fatalf("%s: pressing Space after closing popover re-opened Display instead of typing into remote stage", preset)
			}
			foundSpace := false
			for _, ev := range sent {
				if ev.Type == "key" && ev.Action == "down" && (ev.Key == "space" || ev.Code == uint32(ui.CodeSpace)) {
					foundSpace = true
					break
				}
			}
			if !foundSpace {
				t.Fatalf("%s: Space key after closing popover did not reach remote stage; sent=%#v", preset, sent)
			}
		})
	}
}
