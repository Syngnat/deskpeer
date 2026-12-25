package main

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func TestCompactSessionMetaFormatting(t *testing.T) {
	cs := &controllerSession{
		resolutionPresets: []protocol.ResolutionPreset{
			{Name: "Native (2560x1440)", Width: 2560, Height: 1440},
			{Name: "1080p", Width: 1920, Height: 1080},
		},
		videoFPSIndex:        1, // 60 fps
		videoResolutionIndex: 1, // 1080p
		pathLabel:            "srflx ↔ prflx",
	}
	cs.activeTab.Store(true)
	if got := compactSessionMeta(cs); got != "1080p · 60fps · P2P" {
		t.Fatalf("compactSessionMeta(P2P) = %q, want %q", got, "1080p · 60fps · P2P")
	}

	cs.videoRelayActive.Store(true)
	if got := compactSessionMeta(cs); got != "1080p · 60fps · TURN" {
		t.Fatalf("compactSessionMeta(TURN) = %q, want %q", got, "1080p · 60fps · TURN")
	}

	cs.hasMeasuredFPS.Store(true)
	cs.renderedFPS.Store(48)
	if got := compactSessionMeta(cs); got != "1080p · 48fps · TURN" {
		t.Fatalf("compactSessionMeta(measured 48fps) = %q, want %q", got, "1080p · 48fps · TURN")
	}

	cs.renderedFPS.Store(0)
	// A genuinely stalled stream (waiting for a keyframe) keeps the 0fps signal.
	cs.firstFrameReady.Store(true)
	cs.videoWaitingKeyframe.Store(true)
	cs.videoWaitingKeyframeSince.Store(time.Now().Add(-3 * time.Second).UnixNano())
	if got := compactSessionMeta(cs); got != "1080p · 0fps · TURN" {
		t.Fatalf("compactSessionMeta(frozen 0fps) = %q, want %q", got, "1080p · 0fps · TURN")
	}
	// An idle desktop (no keyframe wait, no inbound bytes) hides the counter
	// instead of reporting a misleading 0fps.
	cs.videoWaitingKeyframe.Store(false)
	if got := compactSessionMeta(cs); got != "1080p · TURN" {
		t.Fatalf("compactSessionMeta(idle) = %q, want %q", got, "1080p · TURN")
	}
	cs.firstFrameReady.Store(false)

	cs.videoRelayActive.Store(false)
	cs.videoChroma444Active.Store(true)
	cs.renderedFPS.Store(60)
	if got := compactSessionMeta(cs); got != "1080p · 60fps · 4:4:4 · P2P" {
		t.Fatalf("compactSessionMeta(4:4:4 P2P) = %q, want %q", got, "1080p · 60fps · 4:4:4 · P2P")
	}
}

func TestCompactSessionMetaAppendsRTT(t *testing.T) {
	cs := &controllerSession{
		resolutionPresets:    []protocol.ResolutionPreset{{Name: "1080p", Width: 1920, Height: 1080}},
		videoFPSIndex:        1,
		videoResolutionIndex: 0,
		pathLabel:            "srflx ↔ srflx",
	}
	cs.measuredRTTMicros.Store(0)
	if got := compactSessionMeta(cs); got != "1080p · 60fps · P2P" {
		t.Fatalf("compactSessionMeta(no RTT yet) = %q, want no latency segment", got)
	}

	cs.measuredRTTMicros.Store(34_400)
	if got := compactSessionMeta(cs); got != "1080p · 60fps · P2P · RTT 34ms" {
		t.Fatalf("compactSessionMeta(34.4ms) = %q, want %q", got, "1080p · 60fps · P2P · RTT 34ms")
	}
	// The label must refresh when only the latency changes; otherwise the top
	// bar keeps showing the first measured value forever.
	cs.measuredRTTMicros.Store(41_200)
	if got := compactSessionMeta(cs); got != "1080p · 60fps · P2P · RTT 41ms" {
		t.Fatalf("compactSessionMeta(41.2ms) = %q, want %q", got, "1080p · 60fps · P2P · RTT 41ms")
	}
}

func TestCompactSessionRTTMillis(t *testing.T) {
	cases := []struct {
		micros int64
		want   int
	}{
		{0, 0},
		{-5, 0},
		{200, 0},
		{499, 0},
		{500, 1},
		{34_400, 34},
		{34_600, 35},
	}
	for _, tc := range cases {
		if got := compactSessionRTTMillis(tc.micros); got != tc.want {
			t.Errorf("compactSessionRTTMillis(%d) = %d, want %d", tc.micros, got, tc.want)
		}
	}
}

func TestSessionToolbarPopoversAndCompactLayout(t *testing.T) {
	prevLocale := appLocale
	prevChosen := appChosenLocale
	appLocale = func() string { return "en-US" }
	appChosenLocale = func() string { return "en" }
	t.Cleanup(func() {
		appLocale = prevLocale
		appChosenLocale = prevChosen
	})

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pc.Close()
	ctrlDC, err := pc.CreateDataChannel(protocol.DataChannelControl, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel(control): %v", err)
	}

	a := newSettingsTestApp(appearanceDark)
	a.user.ID = ""
	a.localPrefs = defaultLocalUIPrefs()
	cs := &controllerSession{
		app:             a,
		targetName:      "Work-PC",
		bitmap:          ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
		monitors:        []protocol.MonitorInfo{{ID: 0, Width: 2560, Height: 1440, RefreshRate: 144, Primary: true}, {ID: 1, Width: 1920, Height: 1080, RefreshRate: 60}},
		selectedMonitor: 0,
		resolutionPresets: []protocol.ResolutionPreset{
			{Name: "Native (2560x1440)", Width: 2560, Height: 1440},
			{Name: "1080p", Width: 1920, Height: 1080},
			{Name: "720p", Width: 1280, Height: 720},
		},
		videoFPSIndex:          1,
		videoResolutionIndex:   0,
		videoCodecChoices:      []protocol.VideoCodec{protocol.VideoCodecAuto, protocol.VideoCodecVP8, protocol.VideoCodecVP9},
		videoCodecIndex:        0,
		permissions:            protocol.AllPermissions(),
		channels:               session.Channels{Control: ctrlDC},
		filesReady:             true,
		inputReady:             true,
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	cs.firstFrameReady.Store(true)
	a.session = cs

	tt := ui.NewTester(a.sessionView, 960, 760)

	// 1. Default state: secondary controls are collapsed inside popovers, leaving maximum stage height.
	if cs.displayPopoverOpen || cs.audioPopoverOpen || cs.actionsPopoverOpen {
		t.Fatalf("expected all popovers closed initially")
	}
	if _, ok := tt.Find("1080p"); ok {
		t.Fatal("expected resolution options hidden until Display popover is opened")
	}
	if _, ok := tt.Find("Send Ctrl+Alt+Del"); ok {
		t.Fatal("expected Ctrl+Alt+Del hidden until Controls popover is opened")
	}

	// 2. Open Display popover and switch resolution & monitor.
	if err := tt.Click("Display settings"); err != nil {
		t.Fatalf("click Display settings: %v", err)
	}
	if !cs.displayPopoverOpen {
		t.Fatal("expected displayPopoverOpen=true after clicking Display settings")
	}
	if err := tt.Click("1080p"); err != nil {
		t.Fatalf("click 1080p preset inside Display popover: %v", err)
	}
	if cs.videoResolutionIndex != 1 {
		t.Fatalf("videoResolutionIndex = %d, want 1", cs.videoResolutionIndex)
	}
	if err := tt.Click("90"); err != nil {
		t.Fatalf("click 90 fps inside Display popover: %v", err)
	}
	if cs.videoFPSIndex != protocol.FPSIndex(90) {
		t.Fatalf("videoFPSIndex after 90 = %d, want %d", cs.videoFPSIndex, protocol.FPSIndex(90))
	}
	if err := tt.Click("120"); err != nil {
		t.Fatalf("click 120 fps inside Display popover: %v", err)
	}
	if cs.videoFPSIndex != protocol.FPSIndex(120) {
		t.Fatalf("videoFPSIndex after 120 = %d, want %d", cs.videoFPSIndex, protocol.FPSIndex(120))
	}

	// 3. Clicking Audio settings closes Display popover and opens Sound popover.
	if err := tt.Click("Audio settings"); err != nil {
		t.Fatalf("click Audio settings: %v", err)
	}
	if cs.displayPopoverOpen || !cs.audioPopoverOpen {
		t.Fatalf("expected displayPopoverOpen=false audioPopoverOpen=true, got display=%v audio=%v", cs.displayPopoverOpen, cs.audioPopoverOpen)
	}
	if err := tt.Click("System sound"); err != nil {
		t.Fatalf("click System sound: %v", err)
	}
	if !cs.audioSystemOn.Load() {
		t.Fatal("expected audioSystemOn=true after clicking System sound")
	}

	// 4. Open Controls popover, toggle Local cursor, and trigger Show All Windows, Show Desktop, and Send Ctrl+Alt+Del.
	if err := tt.Click("Control actions"); err != nil {
		t.Fatalf("click Control actions: %v", err)
	}
	if !cs.actionsPopoverOpen || cs.audioPopoverOpen {
		t.Fatalf("expected actionsPopoverOpen=true audioPopoverOpen=false, got actions=%v audio=%v", cs.actionsPopoverOpen, cs.audioPopoverOpen)
	}
	if err := tt.Click("Show All Windows"); err != nil {
		t.Fatalf("click Show All Windows: %v", err)
	}
	if cs.actionsPopoverOpen {
		t.Fatal("expected actionsPopoverOpen=false after clicking Show All Windows")
	}
	if err := tt.Click("Control actions"); err != nil {
		t.Fatalf("reopen Control actions for Show Desktop: %v", err)
	}
	if err := tt.Click("Show Desktop"); err != nil {
		t.Fatalf("click Show Desktop: %v", err)
	}
	if cs.actionsPopoverOpen {
		t.Fatal("expected actionsPopoverOpen=false after clicking Show Desktop")
	}
	if err := tt.Click("Control actions"); err != nil {
		t.Fatalf("reopen Control actions for Local cursor and Ctrl+Alt+Del: %v", err)
	}
	if err := tt.Click("Local cursor"); err != nil {
		t.Fatalf("click Local cursor: %v", err)
	}
	if !cs.showLocalCursor.Load() {
		t.Fatal("expected showLocalCursor=true after clicking Local cursor")
	}
	if err := tt.Click("Send Ctrl+Alt+Del"); err != nil {
		t.Fatalf("click Send Ctrl+Alt+Del: %v", err)
	}
	if cs.actionsPopoverOpen {
		t.Fatal("expected actionsPopoverOpen=false after clicking Send Ctrl+Alt+Del")
	}

	// 5. Opening Display popover and toggling Sharp Text (4:4:4), then Escape dismisses it cleanly.
	if err := tt.Click("Display settings"); err != nil {
		t.Fatalf("reopen Display settings: %v", err)
	}
	if !cs.displayPopoverOpen {
		t.Fatal("expected displayPopoverOpen=true before Escape")
	}
	t.Setenv("DESKPEER_UI_PREFS_PATH", filepath.Join(t.TempDir(), "prefs.json"))
	// The Display popover is scrollable; at 960x600 the last row can sit fully
	// below the fold, so scroll like a user before clicking (L-096).
	tt.Scroll(300, 350, 0, 600)
	if err := tt.Click("Sharp Text (4:4:4)"); err != nil {
		t.Fatalf("click Sharp Text (4:4:4): %v", err)
	}
	if !cs.sharpText444 {
		t.Fatal("expected sharpText444=true after toggle")
	}
	if s, ok := cs.currentVideoSettings(); !ok || s.ChromaSubsampling != protocol.ChromaSubsampling444 {
		t.Fatalf("currentVideoSettings() after 4:4:4 toggle = %+v (ok=%v), want chroma_subsampling=444", s, ok)
	}
	tt.Key(0, ui.KeyEscape)
	if cs.displayPopoverOpen {
		t.Fatal("expected Escape to dismiss Display popover")
	}
}

func TestSessionToolbarClampsOutOfBoundsCodecIndexWhenChoicesShrink(t *testing.T) {
	prevLocale := appLocale
	prevChosen := appChosenLocale
	appLocale = func() string { return "en-US" }
	appChosenLocale = func() string { return "en" }
	t.Cleanup(func() {
		appLocale = prevLocale
		appChosenLocale = prevChosen
	})

	a := newSettingsTestApp(appearanceDark)
	a.user.ID = ""
	a.localPrefs = defaultLocalUIPrefs()
	cs := &controllerSession{
		app:             a,
		targetName:      "Work-PC",
		bitmap:          ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
		monitors:        []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 120, Primary: true}},
		selectedMonitor: 0,
		resolutionPresets: []protocol.ResolutionPreset{
			{Name: "Native (1920x1080)", Width: 1920, Height: 1080},
		},
		videoFPSIndex:          1,
		videoResolutionIndex:   0,
		negotiatedVideoCodecs:  []protocol.VideoCodec{protocol.VideoCodecVP9, protocol.VideoCodecVP8},
		videoCodecChoices:      allDesktopUIVideoCodecs(),
		videoCodecIndex:        9, // out-of-bounds index clamped cleanly
		preferredVideoCodec:    protocol.VideoCodecVP8,
		permissions:            protocol.AllPermissions(),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	cs.firstFrameReady.Store(true)
	a.session = cs

	tt := ui.NewTester(a.sessionView, 960, 760)
	if err := tt.Click("Display settings"); err != nil {
		t.Fatalf("click Display settings with OOB videoCodecIndex: %v", err)
	}
	if err := tt.Click("VP8"); err != nil {
		t.Fatalf("click VP8 codec after clamping: %v", err)
	}
	if cs.videoCodecIndex != uiVideoCodecIndex(protocol.VideoCodecVP8) || cs.preferredVideoCodec != protocol.VideoCodecVP8 {
		t.Fatalf("after clicking VP8: index=%d pref=%q, want index=%d pref=vp8", cs.videoCodecIndex, cs.preferredVideoCodec, uiVideoCodecIndex(protocol.VideoCodecVP8))
	}

	// Reconciling when negotiated codecs shrink preserves preferred VP8 without panicking.
	cs.mu.Lock()
	cs.negotiatedVideoCodecs = []protocol.VideoCodec{protocol.VideoCodecVP8}
	cs.mu.Unlock()
	cs.reconcileVideoCodecIndex(protocol.VideoCodecVP8)
	if cs.videoCodecIndex != uiVideoCodecIndex(protocol.VideoCodecVP8) {
		t.Fatalf("reconcileVideoCodecIndex(VP8) index = %d, want %d", cs.videoCodecIndex, uiVideoCodecIndex(protocol.VideoCodecVP8))
	}

	// ControlVideoStatus shrinking negotiated Codecs keeps fixed 5-codec choices and reconciles active VP8 cleanly.
	desktopVideoCodecsMu.Lock()
	prevLoaded := desktopVideoCodecsLoaded
	prevList := append([]protocol.VideoCodec(nil), desktopVideoCodecsList...)
	desktopVideoCodecsLoaded = true
	desktopVideoCodecsList = []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8}
	desktopVideoCodecsMu.Unlock()
	t.Cleanup(func() {
		desktopVideoCodecsMu.Lock()
		desktopVideoCodecsLoaded = prevLoaded
		desktopVideoCodecsList = prevList
		desktopVideoCodecsMu.Unlock()
	})
	cs.mu.Lock()
	cs.activeVideoCodec = protocol.VideoCodecVP8
	cs.negotiatedVideoCodecs = []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8}
	cs.videoCodecChoices = allDesktopUIVideoCodecs()
	cs.videoCodecIndex = uiVideoCodecIndex(protocol.VideoCodecVP8)
	cs.preferredVideoCodec = protocol.VideoCodecVP8
	cs.mu.Unlock()
	rawStatus, err := json.Marshal(protocol.ControlMessage{
		Type:   protocol.ControlVideoStatus,
		Codec:  protocol.VideoCodecVP8,
		Codecs: []protocol.VideoCodec{protocol.VideoCodecVP9, protocol.VideoCodecVP8},
	})
	if err != nil {
		t.Fatalf("marshal ControlVideoStatus: %v", err)
	}
	cs.handleControl(rawStatus)
	tt.Frame()
	if got := cs.currentVideoCodecPreference(); got != protocol.VideoCodecVP8 {
		t.Fatalf("currentVideoCodecPreference after ControlVideoStatus shrink = %q, want vp8", got)
	}
	// Ensure any background syncVideoDecoder goroutine finishes before cleanup.
	cs.videoRestartMu.Lock()
	cs.videoRestartMu.Unlock()
}

func TestRenderSessionToolbarShowcase(t *testing.T) {
	outDir := strings.TrimSpace(os.Getenv("DESKPEER_RENDER_DIR"))
	if outDir == "" {
		t.Skip("DESKPEER_RENDER_DIR not set")
	}

	prevLocale, prevChosen, prevSet := appLocale, appChosenLocale, appSetLocale
	appLocale = func() string { return "zh-Hans" }
	appChosenLocale = func() string { return "zh-Hans" }
	appSetLocale = func(string) {}
	t.Cleanup(func() {
		appLocale = prevLocale
		appChosenLocale = prevChosen
		appSetLocale = prevSet
	})

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pc.Close()
	ctrlDC, err := pc.CreateDataChannel(protocol.DataChannelControl, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel(control): %v", err)
	}

	a := newSettingsTestApp(appearanceDark)
	a.user.ID = ""
	a.localPrefs = defaultLocalUIPrefs()
	cs := &controllerSession{
		app:             a,
		targetName:      "Office-Win11",
		bitmap:          ui.NewBitmap(sampleDesktopPreview()),
		monitors:        []protocol.MonitorInfo{{ID: 0, Width: 2560, Height: 1440, RefreshRate: 144, Primary: true}, {ID: 1, Width: 1920, Height: 1080, RefreshRate: 60}},
		selectedMonitor: 0,
		resolutionPresets: []protocol.ResolutionPreset{
			{Name: "Native (2560x1440)", Width: 2560, Height: 1440},
			{Name: "1080p", Width: 1920, Height: 1080},
			{Name: "720p", Width: 1280, Height: 720},
		},
		videoFPSIndex:          1,
		videoResolutionIndex:   1,
		videoCodecChoices:      []protocol.VideoCodec{protocol.VideoCodecAuto, protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8},
		videoCodecIndex:        0,
		pathLabel:              "srflx ↔ prflx",
		permissions:            protocol.AllPermissions(),
		channels:               session.Channels{Control: ctrlDC},
		filesReady:             true,
		inputReady:             true,
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	cs.audioSystemOn.Store(true)
	cs.firstFrameReady.Store(true)
	a.session = cs

	save := func(filename string) {
		img := ui.Render(a.sessionView, 1200, 720, 2)
		if img == nil || img.Bounds().Dx() == 0 {
			t.Fatalf("empty render for %s", filename)
		}
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(outDir, filename))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}

	tt := ui.NewTester(a.sessionView, 1200, 720)
	save("session_compact_default.png")

	if err := tt.Click("画面与显示设置"); err != nil {
		t.Fatalf("click Display: %v", err)
	}
	save("session_popover_display.png")

	if err := tt.Click("声音设置"); err != nil {
		t.Fatalf("click Sound: %v", err)
	}
	save("session_popover_sound.png")

	if err := tt.Click("快捷操作与键鼠"); err != nil {
		t.Fatalf("click Controls: %v", err)
	}
	save("session_popover_controls.png")

	cs.closeAllSessionPopovers()
	cs.updateFileTransfer("send", "f1", "架构设计方案.pdf", "4.2 MB / 12.8 MB · 33%", 4200, 12800, true, badgeAccent, 0)
	save("session_file_transfer.png")

	// Also render Light theme Display popover with TURN relay nodes for visual parity review.
	a.appearance = appearanceLight
	a.turnNodes = []client.TURNNode{
		{Host: "43.139.148.5", Label: "广州 1 (4M)", MaxKbps: 3200},
		{Host: "129.204.155.85", Label: "广州 MH (3M)", MaxKbps: 2400},
		{Host: "35.220.145.10", Label: "Google HK (8M)", MaxKbps: 6400},
	}
	a.turnProbes = map[string]client.TURNProbeResult{
		"43.139.148.5":   {Host: "43.139.148.5", Reachable: true, RTT: 10 * time.Millisecond},
		"129.204.155.85": {Host: "129.204.155.85", Reachable: true, RTT: 10 * time.Millisecond},
		"35.220.145.10":  {Host: "35.220.145.10", Reachable: true, RTT: 328 * time.Millisecond},
	}
	cs.monitors = cs.monitors[:1]
	cs.forceRelay = true
	cs.videoRelayActive.Store(true)
	cs.turnHost = "43.139.148.5"
	cs.displayPopoverOpen = true
	imgLight := ui.Render(a.sessionView, 1200, 820, 2)
	fLight, err := os.Create(filepath.Join(outDir, "session_popover_display_light_turn.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer fLight.Close()
	if err := png.Encode(fLight, imgLight); err != nil {
		t.Fatal(err)
	}
}

func TestSessionDisplayPopoverAdjustsBitrateAndCodecWithout720pRelayCap(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a := newSettingsTestApp(appearanceDark)
	a.quitting.Store(true)
	a.accountPrefs.BitrateCapMbps = 0
	a.accountPrefs.DefaultCodec = "auto"
	a.turnNodes = []client.TURNNode{
		{Host: "10.0.0.200", Label: "High-BW TURN (200M)", MaxKbps: 160000, URLs: []string{"turn:10.0.0.200:3478?transport=udp"}},
		{Host: "129.204.155.85", Label: "Guangzhou MH (3M)", MaxKbps: 2400, URLs: []string{"turn:129.204.155.85:3478?transport=udp"}},
	}

	cs := &controllerSession{
		app:             a,
		targetName:      "Office-Win11",
		bitmap:          ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
		monitors:        []protocol.MonitorInfo{{ID: 0, Width: 2560, Height: 1440, RefreshRate: 60, Primary: true}},
		selectedMonitor: 0,
		resolutionPresets: []protocol.ResolutionPreset{
			{Name: "Native (2560x1440)", Width: 2560, Height: 1440},
			{Name: "1080p", Width: 1920, Height: 1080},
			{Name: "720p", Width: 1280, Height: 720},
		},
		videoFPSIndex:          1,
		videoResolutionIndex:   0,
		videoCodecChoices:      []protocol.VideoCodec{protocol.VideoCodecAuto, protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8},
		videoCodecIndex:        0,
		videoRelay:             true,
		forceRelay:             true,
		turnHost:               "10.0.0.200",
		displayPopoverOpen:     true,
		permissions:            protocol.AllPermissions(),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	cs.videoRelayActive.Store(true)
	cs.firstFrameReady.Store(true)
	a.session = cs

	tt := ui.NewTester(a.sessionView, 1200, 760)
	if !tt.HasText("Bitrate Cap") {
		t.Fatal("expected Bitrate Cap control inside legacy session Display popover")
	}
	if !tt.HasText("Codec") {
		t.Fatal("expected Codec control inside legacy session Display popover")
	}
	if tt.HasText("TURN relay cap 720p") {
		t.Fatal("unexpected stale TURN relay cap 720p badge in Display popover")
	}
	if !tt.HasText("TURN ≤ 100 Mbps") {
		t.Fatal("expected dynamic TURN ≤ 100 Mbps badge on high-bandwidth TURN node")
	}

	if err := tt.Click("24M"); err != nil {
		t.Fatalf("click 24M bitrate preset: %v", err)
	}
	if a.accountPrefs.BitrateCapMbps != 24 {
		t.Fatalf("accountPrefs.BitrateCapMbps = %d, want 24", a.accountPrefs.BitrateCapMbps)
	}
	vs, ok := cs.currentVideoSettings()
	if !ok || vs.MaxBitrateKbps != 24_000 {
		t.Fatalf("currentVideoSettings() = (%+v, %v), want MaxBitrateKbps=24000", vs, ok)
	}

	// Switching to a 3 Mbps TURN node dynamically narrows presets to 1M/2M and hides 24M.
	cs.turnHost = "129.204.155.85"
	ttLow := ui.NewTester(a.sessionView, 1200, 760)
	if !ttLow.HasText("TURN ≤ 2.4 Mbps") {
		t.Fatal("expected TURN ≤ 2.4 Mbps badge on 3M TURN node")
	}
	if ttLow.HasText("24M") {
		t.Fatal("24M preset should not be shown on 3M TURN node")
	}
	if !ttLow.HasText("2M") {
		t.Fatal("expected 2M preset on 3M TURN node")
	}

	cs.applyVideoCodecChoice(uiVideoCodecIndex(protocol.VideoCodecVP9)) // VP9
	if got := cs.currentVideoCodecPreference(); got != protocol.VideoCodecVP9 {
		t.Fatalf("currentVideoCodecPreference = %q, want vp9", got)
	}
	if a.accountPrefs.DefaultCodec != "vp9" {
		t.Fatalf("accountPrefs.DefaultCodec = %q, want vp9", a.accountPrefs.DefaultCodec)
	}
}

func TestClassic12TSessionViewHotPathIsLockFreeAndCachesToolbarShortcuts(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pc.Close()
	inputDC, err := pc.CreateDataChannel(protocol.DataChannelInput, nil)
	if err != nil {
		t.Fatalf("CreateDataChannel(input): %v", err)
	}

	a := newSettingsTestApp(appearanceDark)
	a.user.ID = ""
	a.localPrefs = defaultLocalUIPrefs()
	cs := &controllerSession{
		app:        a,
		targetName: "Work-PC",
		bitmap:     ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1920, 1080))),
		monitors:   []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
		resolutionPresets: []protocol.ResolutionPreset{
			{Name: "1080p", Width: 1920, Height: 1080},
		},
		videoFPSIndex:          1,
		videoResolutionIndex:   0,
		videoCodecChoices:      []protocol.VideoCodec{protocol.VideoCodecAuto, protocol.VideoCodecVP9},
		permissions:            protocol.AllPermissions(),
		channels:               session.Channels{Input: inputDC},
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
		heldButtons:            make(map[string]bool),
	}
	cs.bindAtomicInputChannels()
	cs.setInputReady(true)
	cs.filesReadyBound.Store(true)
	cs.filesReadyAtomic.Store(true)
	cs.pathLabelBound.Store(true)
	cs.pathKnownAtomic.Store(true)
	cs.pathIsRelayAtomic.Store(false)
	cs.remoteWarningBound.Store(true)
	cs.hasRemoteWarningAtomic.Store(false)
	cs.remoteCursorBound.Store(true)
	cs.firstFrameReady.Store(true)
	a.session = cs

	tt := ui.NewTester(a.sessionView, 1280, 800)
	if cs.toolbarCache.builds != 1 {
		t.Fatalf("initial toolbarCache.builds = %d, want 1", cs.toolbarCache.builds)
	}
	if cs.toolbarCache.metaText != "1080p · 60fps · P2P" {
		t.Fatalf("initial cached metaText = %q, want %q", cs.toolbarCache.metaText, "1080p · 60fps · P2P")
	}

	cs.mu.Lock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 10; i++ {
			if got := compactSessionMeta(cs); got != "1080p · 60fps · P2P" {
				t.Errorf("compactSessionMeta = %q, want %q", got, "1080p · 60fps · P2P")
				return
			}
			if !cs.filesChannelReady() {
				t.Error("filesChannelReady() = false, want true")
				return
			}
			if _, warn := cs.activeRemoteWarning(); warn != "" {
				t.Errorf("activeRemoteWarning() = %q, want empty", warn)
				return
			}
			if _, filesTip, diagTip, disconnectTip := a.cachedToolbarShortcuts(cs); filesTip == "" || diagTip == "" || disconnectTip == "" {
				t.Errorf("cachedToolbarShortcuts returned empty tooltips: %q %q %q", filesTip, diagTip, disconnectTip)
				return
			}
		}
	}()
	select {
	case <-done:
		cs.mu.Unlock()
	case <-time.After(2 * time.Second):
		cs.mu.Unlock()
		<-done
		t.Fatal("12T session toolbar/meta/warning hot path deadlocked on cs.mu")
	}
	for i := 0; i < 10; i++ {
		tt.Frame()
	}
	if cs.toolbarCache.builds != 1 {
		t.Fatalf("toolbarCache.builds after 10 unchanged frames = %d, want 1", cs.toolbarCache.builds)
	}

	if a.localPrefs.Shortcuts.Bindings == nil {
		a.localPrefs.Shortcuts.Bindings = make(map[string]string)
	}
	a.localPrefs.Shortcuts.Bindings[shortcutDisconnect] = "ctrl+alt+x"
	tt.Frame()
	if cs.toolbarCache.builds != 2 {
		t.Fatalf("toolbarCache.builds after shortcut change = %d, want 2", cs.toolbarCache.builds)
	}

	appLocale = func() string { return "zh-Hans" }
	tt.Frame()
	if cs.toolbarCache.builds != 3 {
		t.Fatalf("toolbarCache.builds after locale change = %d, want 3", cs.toolbarCache.builds)
	}
}
