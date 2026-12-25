package main

import (
	"context"
	"image"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/media"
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

	// Drain order: first flush -> drain MyGo main queue -> second flush.
	var seq []string
	awaitPresenterHideCompositionWithDrain(
		func() { seq = append(seq, "flush") },
		func() { seq = append(seq, "drain") },
		0,
		60*time.Millisecond,
	)
	if len(seq) != 3 || seq[0] != "flush" || seq[1] != "drain" || seq[2] != "flush" {
		t.Fatalf("awaitPresenterHideCompositionWithDrain order = %v, want [flush drain flush]", seq)
	}

	// High-refresh / fast flush (< minWait): repeats bounded drain+flush cycles
	// rather than blind-sleeping after a single drain (closes waitThen race).
	var fastDrainSeq atomic.Int32
	var fastFlushSeq atomic.Int32
	awaitPresenterHideCompositionWithDrain(
		func() {
			fastFlushSeq.Add(1)
			time.Sleep(3 * time.Millisecond)
		},
		func() { fastDrainSeq.Add(1) },
		14*time.Millisecond,
		80*time.Millisecond,
	)
	if fastDrainSeq.Load() < 2 || fastFlushSeq.Load() < 3 {
		t.Fatalf("fast drain+flush counts = (drains=%d, flushes=%d), want >= (2, 3)", fastDrainSeq.Load(), fastFlushSeq.Load())
	}

	// Hung main-thread drain: bounded strictly by maxWait/25ms cap.
	releaseDrain := make(chan struct{})
	defer close(releaseDrain)
	start = time.Now()
	awaitPresenterHideCompositionWithDrain(
		func() {},
		func() { <-releaseDrain },
		1*time.Millisecond,
		20*time.Millisecond,
	)
	if elapsed := time.Since(start); elapsed > 120*time.Millisecond {
		t.Fatalf("hung drain exceeded maxWait bound: elapsed=%v", elapsed)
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

func TestSessionMidBuildActionsDeferPresenterHideAndPreventStaleRePresent(t *testing.T) {
	t.Run("PortForward_FileManager_and_FileDragOver_defer_presenter_hide_on_live_window", func(t *testing.T) {
		cases := []struct {
			name    string
			trigger func(a *app, cs *controllerSession)
		}{
			{
				name: "PortForwardModal",
				trigger: func(a *app, cs *controllerSession) {
					a.openPortForwardModalWithOwner(client.Device{
						ID:       cs.targetID,
						Name:     cs.targetName,
						Platform: "windows",
						Online:   false,
						Role:     "target",
					}, a.sessionPortForwardOwner(cs))
				},
			},
			{
				name: "FileManagerToggle",
				trigger: func(_ *app, cs *controllerSession) {
					cs.toggleFileManager()
				},
			},
			{
				name: "FileDragOver",
				trigger: func(_ *app, cs *controllerSession) {
					cs.setFileDragOver(true)
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)
				pendingCh := make(chan func(), 8)
				cs.presenterBridge.deferHidePostFn = func(fn func()) {
					pendingCh <- fn
				}
				cs.presenterBridge.deferHideComposeWaitFn = func() {}

				tt := ui.NewTester(a.sessionView, 1280, 800)
				if !testFakePresenterVisible(pres) {
					t.Fatal("presenter must start visible")
				}

				tc.trigger(a, cs)
				if !testFakePresenterVisible(pres) {
					t.Fatalf("%s hid native childHWND synchronously mid-build BEFORE MyGoSurface presented fallback frame (causes 1-frame #141117 black flash)", tc.name)
				}
				if tc.name == "FileDragOver" {
					// ui.Tester has no active OS drag, so tt.Frame() would read
					// target.FileDragOver()==false and legitimately cancel the hide.
					// Simulate drawVideoStage completing the fallback frame while the drag remains active.
					cs.markFallbackStageDrawn()
				} else {
					tt.Frame()
				}
				// Drain Stage 1 (which spawns the composeWait goroutine) and Stage 2
				// (posted asynchronously after composeWait finishes).
				deadline := time.NewTimer(2 * time.Second)
				defer deadline.Stop()
				for testFakePresenterVisible(pres) {
					select {
					case next := <-pendingCh:
						next()
					case <-deadline.C:
						t.Fatalf("%s did not hide native childHWND after fallback paint + DWM barrier completed", tc.name)
					}
				}
			})
		}
	})

	t.Run("nativeStageDrawHook_idle_repaint_does_not_re_present_stale_frame_over_fast_path", func(t *testing.T) {
		a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)
		tt := ui.NewTester(a.sessionView, 1280, 800)
		if !testFakePresenterVisible(pres) {
			t.Fatal("presenter must start visible")
		}

		// Simulate videoDisplayLoop fast path presenting newerFrame and updating
		// presenterBridge.presentedFrame right before swapping videoPresent.presented.
		olderSurf := &r2FakeSurface{w: 64, h: 64}
		olderFrame := &decodedVideoFrame{nativeSurface: olderSurf, sourceWidth: 64, sourceHeight: 64}
		newerSurf := &r2FakeSurface{w: 64, h: 64}
		newerFrame := &decodedVideoFrame{nativeSurface: newerSurf, sourceWidth: 64, sourceHeight: 64}

		cs.remoteVideoWidth.Store(64)
		cs.remoteVideoHeight.Store(64)
		cs.videoPresent.mu.Lock()
		cs.videoPresent.presented = olderFrame
		cs.videoPresent.mu.Unlock()
		if !cs.tryPresentNativeFastPath(newerFrame, "") {
			t.Fatal("expected tryPresentNativeFastPath to succeed")
		}
		// Simulate the race window where videoPresent.presented temporarily still holds olderFrame
		// while presenterBridge already presented newerFrame with a higher monotonic sequence.
		cs.remoteVideoWidth.Store(64)
		cs.remoteVideoHeight.Store(64)
		cs.videoPresent.mu.Lock()
		cs.videoPresent.presented = olderFrame
		cs.videoPresent.mu.Unlock()

		beforeCount := pres.Stats().PresentedFrames
		// Ensure viewport matches existing cached VP (bounds, mode, pan) so vpChanged is false.
		cs.presenterBridge.mu.Lock()
		vp := cs.presenterBridge.lastVP
		cs.presenterBridge.mu.Unlock()
		stageRect := ui.Rect{X: float32(vp.X), Y: float32(vp.Y), W: float32(vp.W), H: float32(vp.H)}
		if !cs.nativeStageDrawHook(stageRect, stageRect, 64, 64, 1.0, sessionFitContain, float32(vp.PanX), float32(vp.PanY)) {
			t.Fatal("expected nativeStageDrawHook to stay active")
		}
		_ = tt
		afterCount := pres.Stats().PresentedFrames
		if afterCount != beforeCount {
			t.Fatalf("idle nativeStageDrawHook re-presented stale frame over newer fast-path frame (%d -> %d)", beforeCount, afterCount)
		}
	})
}

func TestMidBuildOcclusionSyncsBitmapBeforeSchedulingHide(t *testing.T) {
	cases := []struct {
		name    string
		trigger func(a *app, cs *controllerSession)
	}{
		{
			name: "FileDragOver",
			trigger: func(_ *app, cs *controllerSession) {
				cs.setFileDragOver(true)
			},
		},
		{
			name: "PortForwardModal",
			trigger: func(a *app, cs *controllerSession) {
				a.openPortForwardModalWithOwner(client.Device{
					ID:       cs.targetID,
					Name:     cs.targetName,
					Platform: "windows",
					Online:   false,
					Role:     "target",
				}, a.sessionPortForwardOwner(cs))
			},
		},
		{
			name: "FileManagerToggle",
			trigger: func(_ *app, cs *controllerSession) {
				cs.toggleFileManager()
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)
			pendingCh := make(chan func(), 8)
			cs.presenterBridge.deferHidePostFn = func(fn func()) {
				pendingCh <- fn
			}
			cs.presenterBridge.deferHideComposeWaitFn = func() {}

			tt := ui.NewTester(a.sessionView, 1280, 800)
			if !testFakePresenterVisible(pres) {
				t.Fatal("presenter must start visible")
			}

			surf := &r2FakeSurface{w: 64, h: 64}
			cs.videoPresent.mu.Lock()
			cs.videoPresent.presented = &decodedVideoFrame{
				nativeSurface: surf,
				sourceWidth:   64,
				sourceHeight:  64,
			}
			cs.videoPresent.mu.Unlock()
			cs.presenterBridge.mu.Lock()
			cs.presenterBridge.bitmapSynced = false
			cs.presenterBridge.mu.Unlock()
			beforeGen := cs.bitmapFrameGen.Load()

			tc.trigger(a, cs)

			cs.presenterBridge.mu.Lock()
			synced := cs.presenterBridge.bitmapSynced
			cs.presenterBridge.mu.Unlock()
			if !synced || cs.bitmapFrameGen.Load() <= beforeGen {
				t.Fatalf("%s did not sync cs.bitmap before scheduling hide: bitmapSynced=%v frameGen=%d (before=%d)",
					tc.name, synced, cs.bitmapFrameGen.Load(), beforeGen)
			}
			if !testFakePresenterVisible(pres) {
				t.Fatalf("%s hid native presenter synchronously before fallback paint", tc.name)
			}
			_ = tt
		})
	}
}

func TestToggleFileManagerAsyncShortcutWaitsForUIPaintBeforeHiding(t *testing.T) {
	t.Run("waits_for_WM_PAINT_when_stage1_beats_paint", func(t *testing.T) {
		for _, preset := range []string{PresetID12T, PresetIDN4} {
			t.Run(preset, func(t *testing.T) {
				a, cs, pres := newTopBarTooltipClickTestSession(t, preset)
				mainQ := make(chan func(), 8)
				var invalidates atomic.Int32
				var composeCalls atomic.Int32
				cs.presenterBridge.deferHidePostFn = func(fn func()) {
					mainQ <- fn
				}
				cs.presenterBridge.deferHideInvalidateFn = func() {
					invalidates.Add(1)
				}
				cs.presenterBridge.deferHideComposeWaitFn = func() {
					composeCalls.Add(1)
				}

				popMain := func() func() {
					select {
					case fn := <-mainQ:
						return fn
					case <-time.After(time.Second):
						t.Fatal("timed out waiting for deferred hide callback")
						return nil
					}
				}

				tt := ui.NewTester(a.sessionView, 1280, 800)
				if !testFakePresenterVisible(pres) {
					t.Fatal("presenter must start visible")
				}

				// Simulate keyboard shortcut opening File Manager outside WM_PAINT.
				cs.toggleFileManager()
				if !cs.isFileManagerOpen() {
					t.Fatal("expected File Manager open")
				}

				// Stage 1 arrives via high-priority wmAppDispatch BEFORE low-priority WM_PAINT.
				stage1 := popMain()
				stage1()
				if got := invalidates.Load(); got != 1 {
					t.Fatalf("%s: Stage 1 invalidate count = %d, want 1", preset, got)
				}
				if got := composeCalls.Load(); got != 0 {
					t.Fatalf("%s: Stage 1 ran DWM barrier %d times before File Manager painted, want 0", preset, got)
				}
				if !testFakePresenterVisible(pres) {
					t.Fatalf("%s: childHWND hid before File Manager view painted", preset)
				}

				// Now WM_PAINT renders the File Manager view and increments uiPaintGen.
				tt.Frame()
				if !testFakePresenterVisible(pres) {
					t.Fatalf("%s: childHWND hid synchronously during File Manager WM_PAINT", preset)
				}

				// Retry Stage 1 sees uiPaintGen advanced and runs DWM barrier -> Stage 2 hides childHWND.
				popMain()()
				popMain()()
				if got := composeCalls.Load(); got != 1 {
					t.Fatalf("%s: DWM compose barrier calls = %d, want 1", preset, got)
				}
				if testFakePresenterVisible(pres) {
					t.Fatalf("%s: childHWND did not hide after File Manager painted and DWM composed", preset)
				}
			})
		}
	})

	t.Run("repaint_timeout_still_hides_non_video_occlusion_when_WM_PAINT_never_arrives", func(t *testing.T) {
		a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)
		mainQ := make(chan func(), 8)
		var invalidates atomic.Int32
		var composeCalls atomic.Int32
		cs.presenterBridge.deferHidePostFn = func(fn func()) {
			mainQ <- fn
		}
		cs.presenterBridge.deferHideInvalidateFn = func() {
			invalidates.Add(1)
		}
		cs.presenterBridge.deferHideComposeWaitFn = func() {
			composeCalls.Add(1)
		}

		tt := ui.NewTester(a.sessionView, 1280, 800)
		_ = tt
		cs.toggleFileManager()

		// Capture gen assigned by toggleFileManager.
		cs.presenterBridge.mu.Lock()
		gen := cs.presenterBridge.hideGen
		cs.presenterBridge.mu.Unlock()

		// Stage 1 beats WM_PAINT and requests one repaint.
		(<-mainQ)()
		if invalidates.Load() != 1 || composeCalls.Load() != 0 || !testFakePresenterVisible(pres) {
			t.Fatalf("expected wait for repaint: invalidates=%d compose=%d visible=%v",
				invalidates.Load(), composeCalls.Load(), testFakePresenterVisible(pres))
		}

		// Simulate repaint timeout firing without any intervening WM_PAINT.
		cs.retryDeferredHideAfterRepaintTimeout(gen)
		(<-mainQ)()
		(<-mainQ)()
		if composeCalls.Load() != 1 || testFakePresenterVisible(pres) {
			t.Fatalf("timeout fallback failed to hide presenter: compose=%d visible=%v",
				composeCalls.Load(), testFakePresenterVisible(pres))
		}
	})

	t.Run("canceling_before_WM_PAINT_resets_retry_so_reopen_still_waits_for_paint", func(t *testing.T) {
		a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)
		mainQ := make(chan func(), 8)
		var invalidates atomic.Int32
		var composeCalls atomic.Int32
		cs.presenterBridge.deferHidePostFn = func(fn func()) {
			mainQ <- fn
		}
		cs.presenterBridge.deferHideInvalidateFn = func() {
			invalidates.Add(1)
		}
		cs.presenterBridge.deferHideComposeWaitFn = func() {
			composeCalls.Add(1)
		}

		tt := ui.NewTester(a.sessionView, 1280, 800)
		// First open: Stage 1 beats WM_PAINT and requests one repaint (sets hideFallbackRetries=1).
		cs.toggleFileManager()
		cs.presenterBridge.mu.Lock()
		firstGen := cs.presenterBridge.hideGen
		cs.presenterBridge.mu.Unlock()
		(<-mainQ)()
		if invalidates.Load() != 1 || composeCalls.Load() != 0 || !testFakePresenterVisible(pres) {
			t.Fatalf("first open: expected wait for repaint, got invalidates=%d compose=%d visible=%v",
				invalidates.Load(), composeCalls.Load(), testFakePresenterVisible(pres))
		}

		// User closes File Manager before WM_PAINT arrives; timeout sees !occluded and must reset retry budget.
		cs.toggleFileManager()
		if cs.isFileManagerOpen() {
			t.Fatal("expected File Manager closed")
		}
		cs.retryDeferredHideAfterRepaintTimeout(firstGen)

		// User immediately re-opens File Manager before any video frame re-presents:
		// Stage 1 beating WM_PAINT must STILL request a repaint instead of hiding immediately.
		cs.toggleFileManager()
		(<-mainQ)()
		if invalidates.Load() != 2 || composeCalls.Load() != 0 || !testFakePresenterVisible(pres) {
			t.Fatalf("reopen after cancel: expected wait for repaint (retry budget reset), got invalidates=%d compose=%d visible=%v",
				invalidates.Load(), composeCalls.Load(), testFakePresenterVisible(pres))
		}

		// Once WM_PAINT renders the File Manager view, retry proceeds through DWM barrier and hides childHWND.
		tt.Frame()
		(<-mainQ)()
		(<-mainQ)()
		if composeCalls.Load() != 1 || testFakePresenterVisible(pres) {
			t.Fatalf("reopen after WM_PAINT: compose=%d visible=%v, want (1, false)",
				composeCalls.Load(), testFakePresenterVisible(pres))
		}
	})

	t.Run("canceling_during_composeWait_resets_retry_so_reopen_still_waits_for_paint", func(t *testing.T) {
		a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)
		mainQ := make(chan func(), 8)
		var invalidates atomic.Int32
		composeEntered := make(chan struct{}, 4)
		composeRelease := make(chan struct{})
		cs.presenterBridge.deferHidePostFn = func(fn func()) {
			mainQ <- fn
		}
		cs.presenterBridge.deferHideInvalidateFn = func() {
			invalidates.Add(1)
		}
		cs.presenterBridge.deferHideComposeWaitFn = func() {
			composeEntered <- struct{}{}
			<-composeRelease
		}

		tt := ui.NewTester(a.sessionView, 1280, 800)
		// Open -> Stage 1 beats WM_PAINT -> requests repaint (hideFallbackRetries=1) -> WM_PAINT -> Stage 1 enters composeWait.
		cs.toggleFileManager()
		(<-mainQ)()
		if invalidates.Load() != 1 {
			t.Fatalf("expected 1 invalidate, got %d", invalidates.Load())
		}
		tt.Frame()
		(<-mainQ)()
		select {
		case <-composeEntered:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for composeWait")
		}

		// User closes File Manager mid-composeWait; Stage 2 aborts without hiding and retry budget must be 0.
		cs.toggleFileManager()
		close(composeRelease)
		(<-mainQ)()
		if !testFakePresenterVisible(pres) {
			t.Fatal("presenter must stay visible after cancel during composeWait")
		}

		// Immediately re-open File Manager before any video frame presents: Stage 1 must still wait for WM_PAINT.
		cs.presenterBridge.deferHideComposeWaitFn = func() {}
		cs.toggleFileManager()
		(<-mainQ)()
		if invalidates.Load() != 2 || !testFakePresenterVisible(pres) {
			t.Fatalf("reopen after mid-compose cancel: invalidates=%d visible=%v, want (2, true)",
				invalidates.Load(), testFakePresenterVisible(pres))
		}
	})
}

func TestAwaitPresenterHideComposition60HzRunsTwoDrainFlushRounds(t *testing.T) {
	// Simulate Windows 11 DRR 60Hz (16ms/VSync): DwmFlush #1 + drain #1 +
	// DwmFlush #2 already exceeds minWait (24ms), while MyGo's deferred
	// r.presentLater callback only posts right after drain #1. Requiring at
	// least 2 drain+flush rounds when minWait > 0 guarantees drain #2 executes
	// presentLater and DwmFlush #3 composes it before hiding childHWND.
	var drains atomic.Int32
	var flushes atomic.Int32
	var latePresentDrained atomic.Bool
	awaitPresenterHideCompositionWithDrain(
		func() {
			flushes.Add(1)
			time.Sleep(15 * time.Millisecond)
		},
		func() {
			n := drains.Add(1)
			if n >= 2 {
				latePresentDrained.Store(true)
			}
		},
		24*time.Millisecond,
		120*time.Millisecond,
	)
	if !latePresentDrained.Load() || drains.Load() < 2 || flushes.Load() < 3 {
		t.Fatalf("60Hz barrier = (drains=%d flushes=%d lateDrained=%v), want >= (2, 3, true)",
			drains.Load(), flushes.Load(), latePresentDrained.Load())
	}
}

func TestDeferredViewportShrinkWaitsForCompositionBeforeShrinkingNativePresenter(t *testing.T) {
	a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)

	var vpMu sync.Mutex
	var lastW int
	var vpCalls int
	pres.setVPFn = func(_, _, w, _ int) error {
		vpMu.Lock()
		lastW = w
		vpCalls++
		vpMu.Unlock()
		return nil
	}

	mainQ := make(chan func(), 8)
	composeEntered := make(chan struct{}, 4)
	composeRelease := make(chan struct{})
	cs.presenterBridge.deferViewportPostFn = func(fn func()) {
		mainQ <- fn
	}
	cs.presenterBridge.deferViewportComposeWaitFn = func() {
		composeEntered <- struct{}{}
		<-composeRelease
	}

	popMain := func(timeout time.Duration) func() {
		select {
		case fn := <-mainQ:
			return fn
		case <-time.After(timeout):
			return nil
		}
	}

	tt := ui.NewTester(a.sessionView, 1280, 800)
	if !testFakePresenterVisible(pres) {
		t.Fatal("presenter must start visible")
	}
	vpMu.Lock()
	initialW := lastW
	vpMu.Unlock()
	if initialW <= 1000 {
		t.Fatalf("initial stage width = %d, want full width > 1000", initialW)
	}

	// Opening the 368px Diagnostics drawer shrinks the video stage: SetViewport
	// must be deferred until after MyGo paints the drawer + DWM composes it.
	cs.diagnosticsOpen.Store(true)
	cs.markUIStateDirty()
	tt.Frame()

	vpMu.Lock()
	midPaintW := lastW
	vpMu.Unlock()
	if midPaintW != initialW {
		t.Fatalf("SetViewport shrank synchronously during WM_PAINT (%d -> %d) before drawer composed", initialW, midPaintW)
	}

	stage1 := popMain(time.Second)
	if stage1 == nil {
		t.Fatal("expected Stage 1 deferred viewport-shrink callback")
	}
	stage1()
	select {
	case <-composeEntered:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for deferred viewport-shrink composeWait")
	}

	beforePresentCount := pres.Stats().PresentedFrames
	close(composeRelease)
	stage2 := popMain(time.Second)
	if stage2 == nil {
		t.Fatal("expected Stage 2 deferred viewport-shrink callback")
	}
	stage2()

	vpMu.Lock()
	shrunkW := lastW
	vpMu.Unlock()
	if shrunkW >= initialW-300 {
		t.Fatalf("Stage 2 did not shrink viewport after composeWait: got %d (initial %d)", shrunkW, initialW)
	}
	if pres.Stats().PresentedFrames <= beforePresentCount {
		t.Fatal("Stage 2 must call PresentSurface immediately after SetViewport to fill resized buffers")
	}

	// Closing the Diagnostics drawer grows the stage: must apply immediately without waiting.
	cs.presenterBridge.deferViewportComposeWaitFn = func() {
		t.Error("growing viewport must not block on deferred shrink composeWait")
	}
	cs.diagnosticsOpen.Store(false)
	cs.markUIStateDirty()
	tt.Frame()

	vpMu.Lock()
	restoredW := lastW
	vpMu.Unlock()
	if restoredW != initialW {
		t.Fatalf("growing viewport did not apply immediately: got %d, want %d", restoredW, initialW)
	}

	// Stale cancellation: opening then closing Diagnostics before Stage 2 runs makes Stage 2 a no-op.
	composeRelease2 := make(chan struct{})
	cs.presenterBridge.deferViewportComposeWaitFn = func() {
		<-composeRelease2
	}
	cs.diagnosticsOpen.Store(true)
	cs.markUIStateDirty()
	tt.Frame()
	if fn := popMain(time.Second); fn != nil {
		fn()
	}
	cs.diagnosticsOpen.Store(false)
	cs.markUIStateDirty()
	tt.Frame()
	close(composeRelease2)
	if fn := popMain(time.Second); fn != nil {
		fn()
	}
	vpMu.Lock()
	finalW := lastW
	vpMu.Unlock()
	if finalW != initialW {
		t.Fatalf("stale deferred viewport shrink mutated restored width (%d != %d)", finalW, initialW)
	}
	_ = vpCalls
}

func TestChromeOverlayExitAndTooltipGapHoldOnLiveWindow(t *testing.T) {
	t.Run("popover_close_holds_fallback_across_exit_animation_then_restores", func(t *testing.T) {
		a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)
		cs.presenterBridge.forceChromeExitHold = true

		tt := ui.NewTester(a.sessionView, 1280, 800)
		tt.Move(640, 420)
		tt.Frame()
		if !testFakePresenterVisible(pres) {
			t.Fatal("presenter must start visible")
		}

		if err := tt.Click("Display settings"); err != nil {
			t.Fatalf("open Display popover: %v", err)
		}
		if !cs.displayPopoverOpen || testFakePresenterVisible(pres) {
			t.Fatalf("expected Display popover open and presenter hidden (open=%v vis=%v)",
				cs.displayPopoverOpen, testFakePresenterVisible(pres))
		}

		// Closing popover arms the exit transition hold (~130ms) so Direct Display
		// does not snap on top of the exiting popover on Frame 0.
		cs.closeAllSessionPopovers()
		cs.markUIStateDirty()
		tt.Frame()
		if !cs.presenterBridge.chromeExitHoldActive.Load() || testFakePresenterVisible(pres) {
			t.Fatalf("presenter snapped ON immediately when popover closed (hold=%v vis=%v)",
				cs.presenterBridge.chromeExitHoldActive.Load(), testFakePresenterVisible(pres))
		}

		tt.Advance(60 * time.Millisecond)
		if testFakePresenterVisible(pres) {
			t.Fatal("presenter restored before popover exit transition finished (60ms)")
		}

		tt.Advance(100 * time.Millisecond)
		if cs.presenterBridge.chromeExitHoldActive.Load() || !testFakePresenterVisible(pres) {
			t.Fatalf("presenter did not restore after popover exit hold expired (hold=%v vis=%v)",
				cs.presenterBridge.chromeExitHoldActive.Load(), testFakePresenterVisible(pres))
		}
	})

	t.Run("port_forward_modal_close_holds_fallback_across_pop_out_then_restores", func(t *testing.T) {
		a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)
		cs.presenterBridge.forceChromeExitHold = true

		tt := ui.NewTester(a.sessionView, 1280, 800)
		a.openPortForwardModalWithOwner(client.Device{
			ID:       cs.targetID,
			Name:     cs.targetName,
			Platform: "windows",
			Online:   true,
			Role:     "target",
		}, a.sessionPortForwardOwner(cs))
		tt.Frame()
		if testFakePresenterVisible(pres) {
			t.Fatal("presenter must hide while Port Forward modal is open")
		}

		a.closePortForwardModal()
		cs.markUIStateDirty()
		tt.Frame()
		if !cs.presenterBridge.chromeExitHoldActive.Load() || testFakePresenterVisible(pres) {
			t.Fatalf("presenter snapped ON over exiting Port Forward modal (hold=%v vis=%v)",
				cs.presenterBridge.chromeExitHoldActive.Load(), testFakePresenterVisible(pres))
		}
		tt.Advance(180 * time.Millisecond)
		if cs.presenterBridge.chromeExitHoldActive.Load() || !testFakePresenterVisible(pres) {
			t.Fatalf("presenter did not restore after modal exit hold expired (hold=%v vis=%v)",
				cs.presenterBridge.chromeExitHoldActive.Load(), testFakePresenterVisible(pres))
		}
	})

	t.Run("tooltip_gap_between_buttons_holds_fallback_without_bouncing_on", func(t *testing.T) {
		a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)
		cs.presenterBridge.forceChromeExitHold = true

		tt := ui.NewTester(a.sessionView, 1280, 800)
		dispRect, ok := tt.Find("Display")
		if !ok {
			t.Fatal("missing Display button")
		}
		ctrlRect, ok := tt.Find("Controls")
		if !ok {
			t.Fatal("missing Controls button")
		}

		// Hover Display until tooltip appears and hides Direct Display.
		tt.Move(dispRect.X+dispRect.W/2, dispRect.Y+dispRect.H/2)
		tt.Advance(2 * time.Second)
		if testFakePresenterVisible(pres) {
			t.Fatal("presenter should hide while Display tooltip is visible")
		}

		// Move across the 6px gap between Display and Controls: must NOT bounce ON.
		testFakePresenterClearEvents(pres)
		gapX := (dispRect.X + dispRect.W + ctrlRect.X) / 2
		gapY := dispRect.Y + dispRect.H/2
		tt.Move(gapX, gapY)
		tt.Advance(40 * time.Millisecond)
		if testFakePresenterVisible(pres) {
			t.Fatalf("presenter bounced ON in the 6px gap between top-bar buttons; events=%v", testFakePresenterEvents(pres))
		}
		for _, ev := range testFakePresenterEvents(pres) {
			if ev == "set_visible(true)" {
				t.Fatalf("unexpected set_visible(true) bounce across tooltip gap: %v", testFakePresenterEvents(pres))
			}
		}

		// Leaving the top bar altogether restores Direct Display cleanly once after the gap hold.
		tt.Move(640, 420)
		tt.Advance(200 * time.Millisecond)
		if !testFakePresenterVisible(pres) {
			t.Fatal("presenter did not restore after leaving top bar and gap hold expired")
		}
	})

	t.Run("cancelled_pending_hide_while_visible_does_not_arm_exit_hold", func(t *testing.T) {
		a, cs, pres := newTopBarTooltipClickTestSession(t, PresetID12T)
		cs.presenterBridge.forceChromeExitHold = true
		var pending []func()
		cs.presenterBridge.deferHidePostFn = func(fn func()) {
			pending = append(pending, fn)
		}

		tt := ui.NewTester(a.sessionView, 1280, 800)
		cs.displayPopoverOpen = true
		cs.markUIStateDirty()
		tt.Frame()
		if !testFakePresenterVisible(pres) {
			t.Fatal("presenter should still be visible while deferred hide is pending")
		}

		// Popover closes before Stage 2 ever hid the presenter: must NOT arm exit hold.
		cs.displayPopoverOpen = false
		cs.markUIStateDirty()
		tt.Frame()
		if cs.presenterBridge.chromeExitHoldActive.Load() {
			t.Fatal("exit hold armed even though presenter was never hidden (b.visible == true)")
		}
		for _, fn := range pending {
			fn()
		}
		if !testFakePresenterVisible(pres) {
			t.Fatal("cancelled pending hide unexpectedly hid visible presenter")
		}
	})
}

type flakyReadbackSurface struct {
	r2FakeSurface
	allowReadback atomic.Bool
}

func (s *flakyReadbackSurface) CPUPlanes() ([][]byte, []int, bool) {
	if !s.allowReadback.Load() {
		return nil, nil, false
	}
	return s.r2FakeSurface.CPUPlanes()
}

func TestSyncPresentedSurfaceToBitmapDoesNotLatchOnFailedReadback(t *testing.T) {
	a, cs, _ := newTopBarTooltipClickTestSession(t, PresetID12T)
	_ = a
	surf := &flakyReadbackSurface{r2FakeSurface: r2FakeSurface{w: 64, h: 64}}
	frame := &decodedVideoFrame{nativeSurface: surf, sourceWidth: 64, sourceHeight: 64}
	cs.videoPresent.mu.Lock()
	cs.videoPresent.presented = frame
	cs.videoPresent.mu.Unlock()
	cs.presenterBridge.mu.Lock()
	cs.presenterBridge.bitmapSynced = false
	cs.presenterBridge.mu.Unlock()

	var _ media.DecodedSurface = surf
	beforeGen := cs.bitmapFrameGen.Load()

	// Failed CPUPlanes() must return false and leave bitmapSynced == false so the next frame retries.
	cs.displayPopoverOpen = true
	cs.handleOccludedPresenterBeforeHide()
	cs.presenterBridge.mu.Lock()
	syncedAfterFail := cs.presenterBridge.bitmapSynced
	cs.presenterBridge.mu.Unlock()
	if syncedAfterFail || cs.bitmapFrameGen.Load() != beforeGen {
		t.Fatalf("failed readback latched bitmapSynced=%v frameGen=%d (before=%d)", syncedAfterFail, cs.bitmapFrameGen.Load(), beforeGen)
	}

	// Once CPUPlanes() succeeds, bitmapSynced latches true and frameGen advances.
	surf.allowReadback.Store(true)
	cs.handleOccludedPresenterBeforeHide()
	cs.presenterBridge.mu.Lock()
	syncedAfterOK := cs.presenterBridge.bitmapSynced
	cs.presenterBridge.mu.Unlock()
	if !syncedAfterOK || cs.bitmapFrameGen.Load() <= beforeGen {
		t.Fatalf("successful readback did not latch bitmapSynced=%v frameGen=%d (before=%d)", syncedAfterOK, cs.bitmapFrameGen.Load(), beforeGen)
	}
}

func TestChromeExitHoldConcurrentCloseNativePresenterRaceFree(t *testing.T) {
	a, cs, _ := newTopBarTooltipClickTestSession(t, PresetID12T)
	cs.presenterBridge.forceChromeExitHold = true
	tt := ui.NewTester(a.sessionView, 1280, 800)

	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				cs.closeNativePresenter()
			}
		}
	}()
	for i := 0; i < 20; i++ {
		cs.displayPopoverOpen = i%2 == 0
		cs.markUIStateDirty()
		tt.Frame()
	}
	close(stop)
	wg.Wait()
}

func TestPlatformCompositionBarrierEnabledOnDarwinAndWindows(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if !presenterHideNeedsCompositionBarrier {
			t.Fatalf("presenterHideNeedsCompositionBarrier = false on %s, want true to drain MyGo async present queue before hiding native layer", runtime.GOOS)
		}
	}
}

type fakePrimeAndShowPresenter struct {
	mu           sync.Mutex
	visible      bool
	primeAndShow int
	primeOnly    int
	setVisTrue   int
	presentOnly  int
}

func (f *fakePrimeAndShowPresenter) Init(uintptr, int, int, bool) error { return nil }
func (f *fakePrimeAndShowPresenter) SetViewport(int, int, int, int, display.ScaleMode, float64, float64) error {
	return nil
}
func (f *fakePrimeAndShowPresenter) SetVisible(v bool) {
	f.mu.Lock()
	f.visible = v
	if v {
		f.setVisTrue++
	}
	f.mu.Unlock()
}
func (f *fakePrimeAndShowPresenter) PresentSurface(context.Context, media.DecodedSurface) error {
	f.mu.Lock()
	f.presentOnly++
	f.mu.Unlock()
	return nil
}
func (f *fakePrimeAndShowPresenter) PrimeSurface(context.Context, media.DecodedSurface) error {
	f.mu.Lock()
	f.primeOnly++
	f.mu.Unlock()
	return nil
}
func (f *fakePrimeAndShowPresenter) PrimeAndShowSurface(context.Context, media.DecodedSurface) error {
	f.mu.Lock()
	f.primeAndShow++
	f.visible = true
	f.mu.Unlock()
	return nil
}
func (f *fakePrimeAndShowPresenter) PresentBGRA(context.Context, []byte, int, int, int) error {
	return nil
}
func (f *fakePrimeAndShowPresenter) SupportsZeroCopy() bool          { return true }
func (f *fakePrimeAndShowPresenter) Stats() display.PresenterStats { return display.PresenterStats{} }
func (f *fakePrimeAndShowPresenter) Close() error                  { return nil }

func TestNativeStageDrawHookPrefersAtomicPrimeAndShowPresenter(t *testing.T) {
	_, cs, _ := newTopBarTooltipClickTestSession(t, PresetID12T)
	fp := &fakePrimeAndShowPresenter{}
	var _ display.PrimeAndShowPresenter = fp
	surf := &r2FakeSurface{w: 64, h: 64}
	frame := &decodedVideoFrame{nativeSurface: surf, sourceWidth: 64, sourceHeight: 64}
	cs.videoPresent.mu.Lock()
	cs.videoPresent.presented = frame
	cs.videoPresent.mu.Unlock()

	cs.presenterBridge.mu.Lock()
	cs.presenterBridge.presenter = fp
	cs.presenterBridge.visible = false
	cs.presenterBridge.needsPresent = true
	cs.presenterBridge.mu.Unlock()

	rect := ui.Rect{X: 0, Y: 34, W: 640, H: 360}
	if ok := cs.nativeStageDrawHook(rect, rect, 64, 64, 1.0, sessionFitContain, 0.5, 0.5); !ok {
		t.Fatal("nativeStageDrawHook returned false, want true")
	}
	fp.mu.Lock()
	defer fp.mu.Unlock()
	if fp.primeAndShow != 1 || !fp.visible {
		t.Fatalf("PrimeAndShowSurface count=%d visible=%v, want 1 / true", fp.primeAndShow, fp.visible)
	}
	if fp.primeOnly != 0 || fp.setVisTrue != 0 {
		t.Fatalf("expected atomic PrimeAndShow without separate PrimeSurface/SetVisible(true), got primeOnly=%d setVisTrue=%d",
			fp.primeOnly, fp.setVisTrue)
	}
}
