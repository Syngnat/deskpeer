package main

import (
	"context"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/display"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestPlayoutPacerFrameConsumedVSyncHandshakeZeroClobber(t *testing.T) {
	cs := &controllerSession{
		bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2, 2))),
	}
	cs.videoPresent.invalidateFn = func() {}
	consumedCh := cs.videoPresent.consumedCh()
	hasPending := func() bool {
		cs.videoPresent.mu.Lock()
		defer cs.videoPresent.mu.Unlock()
		return cs.videoPresent.pending != nil
	}

	makeFrame := func(tag byte) *decodedVideoFrame {
		buf := make([]byte, 2*2*3/2)
		buf[0] = tag
		return &decodedVideoFrame{
			image: &ui.YUVImage{
				Format:  ui.NV12,
				Width:   2,
				Height:  2,
				Planes:  [3][]byte{buf[:4], buf[4:6], nil},
				Strides: [3]int{2, 2, 0},
				Matrix:  ui.BT709,
			},
			buffer: buf,
		}
	}

	var pacer videoPlayoutPacer
	t0 := time.Unix(1_700_000_000, 0)

	// Stage frame 1 into videoPresent.pending without committing yet.
	cs.stageVideoFrame(makeFrame(1), "", nil)
	if !hasPending() {
		t.Fatal("expected pending frame 1 before commit")
	}

	// Push frame 2 into pacer (depth=1) while frame 1 is still pending:
	// nextAction must return (false, 0) to wait on frameConsumed instead of clobbering frame 1!
	if dropped := pacer.push(makeFrame(2)); dropped != nil {
		t.Fatalf("unexpected drop on pacer push: %v", dropped)
	}
	if ready, wait := pacer.nextAction(t0.Add(2*time.Millisecond), 120, hasPending()); ready || wait != 0 {
		t.Fatalf("depth=1 with pending frame = (ready=%v, wait=%v), want (false, 0)", ready, wait)
	}

	// VSync Draw calls commitPendingVideoFrame() -> non-blockingly signals frameConsumed.
	if !cs.commitPendingVideoFrame() {
		t.Fatal("expected commitPendingVideoFrame() = true")
	}
	select {
	case <-consumedCh:
	default:
		t.Fatal("commitPendingVideoFrame did not signal frameConsumed channel")
	}
	if hasPending() {
		t.Fatal("pending should be cleared after commitPendingVideoFrame")
	}

	// Now with hasPending == false and depth == 1, pacer emits frame 2 immediately with 0 clobber.
	if ready, wait := pacer.nextAction(t0.Add(3*time.Millisecond), 120, hasPending()); !ready || wait != 0 {
		t.Fatalf("after frameConsumed = (ready=%v, wait=%v), want (true, 0)", ready, wait)
	}
	f2 := pacer.pop(t0.Add(3 * time.Millisecond))
	if f2 == nil || f2.buffer[0] != 2 {
		t.Fatalf("popped frame = %v, want tag 2", f2)
	}
}

func TestDecoderFilterThreadsScopeGuardAndRouteBRefusal(t *testing.T) {
	// 1. CRITICAL Scope Guard: -filter_threads MUST be ABSENT on 1:1 rawvideo NV12 decode
	//    (AV1 libdav1d NV12, VP9 NV12, VP8 NV12), and PRESENT ONLY on RGBA or cross-resolution Lanczos!
	nv12SameSize := strings.Join(videoDecoderArgsForOptions(videoDecoderOptions{
		Codec:       protocol.VideoCodecAV1,
		UseLibdav1d: true,
		Width:       2560,
		Height:      1440,
		OutWidth:    2560,
		OutHeight:   1440,
		UseRawVideo: true,
	}), " ")
	if strings.Contains(nv12SameSize, "-filter_threads") {
		t.Fatalf("1:1 rawvideo NV12 decode MUST NOT inject -filter_threads: %s", nv12SameSize)
	}
	if !strings.Contains(nv12SameSize, "-f rawvideo -pix_fmt nv12 pipe:1") {
		t.Fatalf("expected rawvideo nv12 output: %s", nv12SameSize)
	}

	nv12ZeroOut := strings.Join(videoDecoderArgsForOptions(videoDecoderOptions{
		Codec:       protocol.VideoCodecVP9,
		Width:       1920,
		Height:      1080,
		UseRawVideo: true,
	}), " ")
	if strings.Contains(nv12ZeroOut, "-filter_threads") {
		t.Fatalf("1:1 (OutWidth=0) rawvideo NV12 decode MUST NOT inject -filter_threads: %s", nv12ZeroOut)
	}

	// Cross-resolution NV12 Lanczos prescale DOES inject -filter_threads.
	nv12Lanczos := strings.Join(videoDecoderArgsForOptions(videoDecoderOptions{
		Codec:       protocol.VideoCodecVP9,
		Width:       3840,
		Height:      2160,
		OutWidth:    1920,
		OutHeight:   1080,
		UseRawVideo: true,
	}), " ")
	if !strings.Contains(nv12Lanczos, "-filter_threads ") || !strings.Contains(nv12Lanczos, "flags=lanczos") {
		t.Fatalf("cross-resolution NV12 Lanczos decode must inject -filter_threads and flags=lanczos: %s", nv12Lanczos)
	}

	// 4:4:4 RGBA decode DOES inject -filter_threads.
	rgba444 := strings.Join(videoDecoderArgsForOptions(videoDecoderOptions{
		Codec:       protocol.VideoCodecVP9,
		Width:       2560,
		Height:      1440,
		Chroma444:   true,
		UseRawVideo: true,
	}), " ")
	if !strings.Contains(rgba444, "-filter_threads ") || !strings.Contains(rgba444, "-pix_fmt rgba") {
		t.Fatalf("4:4:4 RGBA decode must inject -filter_threads: %s", rgba444)
	}

	// 2. Route B refusal: FFmpeg decoder arg builder and HW probe MUST refuse H.264 and HEVC.
	for _, codec := range []protocol.VideoCodec{protocol.VideoCodecH264, protocol.VideoCodecHEVC} {
		if !isRouteBNativeOnlyCodec(codec) {
			t.Fatalf("isRouteBNativeOnlyCodec(%s) = false, want true", codec)
		}
		if args := videoDecoderArgsForOptions(videoDecoderOptions{
			Codec:       codec,
			Width:       1920,
			Height:      1080,
			UseRawVideo: true,
		}); args != nil {
			t.Fatalf("Route B violated: videoDecoderArgsForOptions(%s) returned %v, want nil", codec, args)
		}
		if devs := listDecoderHardwareDevices(context.Background(), "ffmpeg", codec); devs != nil {
			t.Fatalf("Route B violated: listDecoderHardwareDevices(%s) = %v, want nil", codec, devs)
		}
		if dev := probeDesktopHardwareDecoderForOS(context.Background(), "windows", "ffmpeg", codec); dev != "" {
			t.Fatalf("Route B violated: probeDesktopHardwareDecoderForOS(%s) = %q, want empty", codec, dev)
		}
		if verifyDesktopHardwareDecoderWithRawVideo(context.Background(), "ffmpeg", codec, "d3d11va", true) {
			t.Fatalf("Route B violated: verifyDesktopHardwareDecoderWithRawVideo(%s) returned true", codec)
		}
	}
	for _, rf := range []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8} {
		if isRouteBNativeOnlyCodec(rf) {
			t.Fatalf("royalty-free codec %s wrongly marked Route B native-only", rf)
		}
	}

	// 3. desktopVideoCodecCapabilities includes HEVC444/H264High ONLY when probeNativeDecoderFn succeeds.
	origProbe := probeNativeDecoderFn
	t.Cleanup(func() { probeNativeDecoderFn = origProbe })
	probeNativeDecoderFn = func(codec media.Codec, chroma444 bool) (string, bool) {
		if codec == media.CodecHEVC && chroma444 {
			return "videotoolbox", true
		}
		if codec == media.CodecH264 && !chroma444 {
			return "videotoolbox", true
		}
		return "", false
	}
	caps := desktopVideoCodecCapabilities()
	if !caps.HEVC444 || !caps.H264High {
		t.Fatalf("desktopVideoCodecCapabilities = %+v, want HEVC444=true H264High=true", caps)
	}
}

type mockDecodedSurfaceStub struct {
	w, h   int
	handle uintptr
}

func (s *mockDecodedSurfaceStub) Size() (int, int)              { return s.w, s.h }
func (s *mockDecodedSurfaceStub) Format() media.PixelFormat     { return media.PixelFormatBGRA }
func (s *mockDecodedSurfaceStub) Timestamp() time.Duration      { return 0 }
func (s *mockDecodedSurfaceStub) DirtyRects() []media.DirtyRect { return nil }
func (s *mockDecodedSurfaceStub) NativeHandle() uintptr         { return s.handle }
func (s *mockDecodedSurfaceStub) TextureHandle() uintptr        { return s.handle }
func (s *mockDecodedSurfaceStub) CPUPlanes() ([][]byte, []int, bool) {
	return [][]byte{make([]byte, s.w*s.h*4)}, []int{s.w * 4}, true
}
func (s *mockDecodedSurfaceStub) Release() {}

func TestDirectDisplayPresenterBridgeOcclusionAndViewport(t *testing.T) {
	mockP := display.NewMockPresenter()
	if err := mockP.Init(0x1234, 1920, 1080, true); err != nil {
		t.Fatal(err)
	}

	a := &app{}
	cs := &controllerSession{
		app:    a,
		id:     "sess-direct-display",
		bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 4, 4))),
	}
	cs.activeTab.Store(true)
	cs.firstFrameReady.Store(true)
	cs.presenterBridge.presenter = mockP
	cs.presenterBridge.initAttempted = true
	cs.presenterBridge.visible = true

	surf := &mockDecodedSurfaceStub{w: 1920, h: 1080, handle: 0xCAFE}
	df := &decodedVideoFrame{nativeSurface: surf, sourceWidth: 1920, sourceHeight: 1080}
	cs.videoPresent.mu.Lock()
	cs.videoPresent.presented = df
	cs.videoPresent.mu.Unlock()

	// 1. Unoccluded: nativePresentFrameHook presents surface and nativeStageDrawHook sets DPR-scaled viewport.
	if !cs.nativePresentFrameHook(df) {
		t.Fatal("expected nativePresentFrameHook to present unoccluded native surface")
	}
	if !cs.directDisplayActive() {
		t.Fatal("expected directDisplayActive() == true")
	}
	stageRect := ui.Rect{X: 10, Y: 20, W: 800, H: 600}
	if !cs.nativeStageDrawHook(stageRect, stageRect, 1920, 1080, 2.0, sessionFitActual, 0.25, 0.75) {
		t.Fatal("expected nativeStageDrawHook to render when unoccluded")
	}
	vp := mockP.Viewport()
	if vp.X != 20 || vp.Y != 40 || vp.W != 1600 || vp.H != 1200 || vp.Mode != display.ScaleModeActual {
		t.Fatalf("DPR-scaled viewport = %+v, want {20, 40, 1600, 1200, actual}", vp)
	}
	if !mockP.Visible() {
		t.Fatal("expected MockPresenter.Visible() == true when unoccluded")
	}

	// 2. Occlusion: any active overlay must call SetVisible(false) and return false so MyGo draws cleanly.
	checkOccluded := func(name string, setup func(), teardown func()) {
		t.Helper()
		setup()
		if !isVideoStageOccluded(cs) {
			t.Fatalf("%s: expected isVideoStageOccluded == true", name)
		}
		if cs.nativeStageDrawHook(stageRect, stageRect, 1920, 1080, 2.0, sessionFitContain, 0.5, 0.5) {
			t.Fatalf("%s: expected nativeStageDrawHook == false while occluded", name)
		}
		if mockP.Visible() {
			t.Fatalf("%s: expected MockPresenter.Visible() == false while occluded", name)
		}
		if cs.directDisplayActive() {
			t.Fatalf("%s: expected directDisplayActive() == false while occluded", name)
		}
		teardown()
		// Re-show on next unoccluded draw.
		if !cs.nativeStageDrawHook(stageRect, stageRect, 1920, 1080, 2.0, sessionFitContain, 0.5, 0.5) || !mockP.Visible() {
			t.Fatalf("%s: expected presenter to become visible again after overlay closes", name)
		}
	}

	checkOccluded("displayPopoverOpen", func() { cs.displayPopoverOpen = true }, func() { cs.displayPopoverOpen = false })
	checkOccluded("audioPopoverOpen", func() { cs.audioPopoverOpen = true }, func() { cs.audioPopoverOpen = false })
	checkOccluded("actionsPopoverOpen", func() { cs.actionsPopoverOpen = true }, func() { cs.actionsPopoverOpen = false })
	// The diagnostics drawer is deliberately NOT an occluder: it is a sibling of
	// the video stage (ui.Row -> stage.Grow(1) + drawer.Width(368)) and covers no
	// video pixel. Treating it as occlusion disabled the GPU direct path exactly
	// when a user opened it to read fps, presenting through the ~26 ms UI-thread
	// upload path and collapsing the session to 0 fps (2026-12-11 field report).
	// The drawer and the popovers/toasts above must therefore diverge here.
	cs.diagnosticsOpen.Store(true)
	if isVideoStageOccluded(cs) {
		t.Fatal("diagnosticsOpen: the drawer is a layout sibling of the video stage and must not count as occlusion")
	}
	cs.diagnosticsOpen.Store(false)
	checkOccluded("sessionToastText", func() { cs.sessionToastText = "Copied"; cs.sessionToastTextAtomic.Store("Copied") }, func() { cs.sessionToastText = ""; cs.sessionToastTextAtomic.Store("") })
	checkOccluded("fullscreenChromePeek", func() { a.fullscreenChromePeek = true }, func() { a.fullscreenChromePeek = false })
	checkOccluded("fullscreenHandleDragging", func() { a.fullscreenHandleDragging = true }, func() { a.fullscreenHandleDragging = false })
	checkOccluded("sessionClosePromptOpen", func() { a.sessionClosePromptOpen = true }, func() { a.sessionClosePromptOpen = false })
}

func TestRelativeMouseLockUnlockAndInputDispatch(t *testing.T) {
	var sentControl []protocol.ControlMessage
	var sentInputs []input.Event

	cs := &controllerSession{
		id: "sess-rel-mouse",
		permissions: protocol.Permissions{
			Screen:   true,
			Mouse:    true,
			Keyboard: true,
		},
		controlSendFn: func(msg protocol.ControlMessage) error {
			sentControl = append(sentControl, msg)
			return nil
		},
		inputSender: func(ev input.Event) {
			sentInputs = append(sentInputs, ev)
		},
	}
	cs.activeTab.Store(true)

	if cs.isRelativeMouseLocked() {
		t.Fatal("expected initial relative mouse lock == false")
	}

	// Ctrl+Alt+G toggles relative mouse lock ON.
	if !cs.tryHandleRelativeMouseShortcut(ui.InputEvent{
		Kind: ui.InputKeyDown,
		Mods: ui.Ctrl | ui.Alt,
		Key:  ui.KeyG,
	}) {
		t.Fatal("Ctrl+Alt+G was not handled by tryHandleRelativeMouseShortcut")
	}
	if !cs.isRelativeMouseLocked() {
		t.Fatal("expected relative mouse locked after Ctrl+Alt+G")
	}
	if len(sentControl) != 1 || sentControl[0].Type != protocol.ControlMouseLock || sentControl[0].Locked == nil || !*sentControl[0].Locked {
		t.Fatalf("control messages after lock = %+v, want mouse_lock=true", sentControl)
	}

	// Send relative delta while locked.
	cs.sendRelativeMouseDelta(14.5, -7.25)
	if len(sentInputs) != 1 {
		t.Fatalf("sentInputs len = %d, want 1", len(sentInputs))
	}
	ev := sentInputs[0]
	if ev.Kind != input.KindMouseMove || !ev.Relative || ev.DX != 14.5 || ev.DY != -7.25 {
		t.Fatalf("sent relative input event = %+v", ev)
	}
	if err := ev.Validate(); err != nil {
		t.Fatalf("sent relative event invalid: %v", err)
	}

	// ESC unlocks relative mouse mode.
	if !cs.tryHandleRelativeMouseShortcut(ui.InputEvent{
		Kind: ui.InputKeyDown,
		Key:  ui.KeyEscape,
	}) {
		t.Fatal("ESC was not handled when relative mouse locked")
	}
	if cs.isRelativeMouseLocked() {
		t.Fatal("expected relative mouse unlocked after ESC")
	}
	if len(sentControl) != 2 || sentControl[1].Locked == nil || *sentControl[1].Locked {
		t.Fatalf("control messages after unlock = %+v, want mouse_lock=false", sentControl)
	}

	// Deltas while unlocked are ignored.
	cs.sendRelativeMouseDelta(5, 5)
	if len(sentInputs) != 1 {
		t.Fatalf("expected no delta sent after unlock, got %d", len(sentInputs))
	}
}

func TestN4SessionGamingControlsUIRendersStatusAndToggles(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	a := newSettingsTestApp(appearanceLight)
	a.accountPrefs.ThemePreset = PresetIDN4
	cs := &controllerSession{
		app:                a,
		id:                 "sess-gaming",
		targetName:         "Gaming-Rig",
		bitmap:             ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
		actionsPopoverOpen: true,
		permissions:        protocol.Permissions{Screen: true, Mouse: true, Keyboard: true},
		nativeMedia:        nativeMediaState{backend: "videotoolbox"},
		done:               make(chan struct{}),
	}
	cs.activeTab.Store(true)
	cs.mediaConnected.Store(true)
	cs.firstFrameReady.Store(true)
	cs.relMouse.locked.Store(true)
	cs.gamepad.enabled.Store(true)
	cs.presenterBridge.directActive.Store(true)
	cs.nativeMedia.fecEnabled.Store(true)
	a.session = cs

	tt := ui.NewTesterWith(a.renderN4SessionView, 1280, 800, ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})
	texts := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"Gaming & low latency",
		"Relative mouse lock",
		"Gamepad passthrough",
		"Display path",
		"Direct display",
		"Decode backend",
		"videotoolbox",
		"Packet FEC",
		"On",
	} {
		if !strings.Contains(texts, want) {
			t.Fatalf("N4 actions popover missing %q; texts=%v", want, tt.Texts())
		}
	}
}
