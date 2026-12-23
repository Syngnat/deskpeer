package main

import (
	"image"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

// TestNativeHardwareDecoderIgnoresViewportPrescale guards L-165:
// Native hardware decoders (VideoToolbox / D3D11VA / MFT) ignore outW/outH and
// scale on GPU during presentation. desiredDecoderOutputSizeLocked must return
// (srcW, srcH) regardless of viewport shrink so resizing the window or opening
// a drawer never triggers syncVideoDecoderLocked restart (reason=init).
func TestNativeHardwareDecoderIgnoresViewportPrescale(t *testing.T) {
	desktopVideoCodecsMu.Lock()
	prevLoaded := desktopVideoCodecsLoaded
	prevNativeAV1 := desktopNativeAV1Decode
	desktopVideoCodecsLoaded = true
	desktopNativeAV1Decode = true
	desktopVideoCodecsMu.Unlock()
	t.Cleanup(func() {
		desktopVideoCodecsMu.Lock()
		desktopVideoCodecsLoaded = prevLoaded
		desktopNativeAV1Decode = prevNativeAV1
		desktopVideoCodecsMu.Unlock()
	})

	newShrunkSession := func(codec protocol.VideoCodec) *controllerSession {
		cs := &controllerSession{
			activeVideoCodec: codec,
			decoderMode:      desktopDecoderModeAuto,
		}
		// 2560x1440 shrunk into 960x540 (2.67x shrink > 1.95x engage threshold).
		cs.viewportPhysW.Store(960)
		cs.viewportPhysH.Store(540)
		cs.fitModeAtomic.Store(sessionFitContain)
		return cs
	}

	for _, codec := range []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecH264, protocol.VideoCodecAV1} {
		cs := newShrunkSession(codec)
		outW, outH := cs.desiredDecoderOutputSizeLocked(2560, 1440)
		if outW != 2560 || outH != 1440 {
			t.Fatalf("native %s desiredDecoderOutputSizeLocked(2560,1440) = %dx%d, want 2560x1440", codec, outW, outH)
		}
	}

	// Active native AV1 backend stays full-resolution even if global probe cache is false.
	desktopVideoCodecsMu.Lock()
	desktopNativeAV1Decode = false
	desktopVideoCodecsMu.Unlock()
	runningNativeAV1 := newShrunkSession(protocol.VideoCodecAV1)
	runningNativeAV1.videoDecoderStarted = true
	runningNativeAV1.setNativeMediaBackend("videotoolbox")
	if outW, outH := runningNativeAV1.desiredDecoderOutputSizeLocked(2560, 1440); outW != 2560 || outH != 1440 {
		t.Fatalf("running native AV1 desiredDecoderOutputSizeLocked = %dx%d, want 2560x1440", outW, outH)
	}

	// Software VP9 and FFmpeg-fallback AV1 still prescale normally.
	swVP9 := newShrunkSession(protocol.VideoCodecVP9)
	if outW, outH := swVP9.desiredDecoderOutputSizeLocked(2560, 1440); outW >= 2560 || outH >= 1440 {
		t.Fatalf("software VP9 should still prescale, got %dx%d", outW, outH)
	}
	fallbackAV1 := newShrunkSession(protocol.VideoCodecAV1)
	fallbackAV1.nativeMedia.av1FFmpegFallback.Store(true)
	if outW, outH := fallbackAV1.desiredDecoderOutputSizeLocked(2560, 1440); outW >= 2560 || outH >= 1440 {
		t.Fatalf("FFmpeg-fallback AV1 should still prescale, got %dx%d", outW, outH)
	}
}

func TestCodecUIStateMarksHostSoftwareAV1AndRecommendsHEVC(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	newSession := func(caps *protocol.VideoCodecCapabilities) *controllerSession {
		cs := &controllerSession{
			negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264, protocol.VideoCodecVP9},
			agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264, protocol.VideoCodecVP9},
			preferredVideoCodec:   protocol.VideoCodecAV1,
			activeVideoCodec:      protocol.VideoCodecAV1,
		}
		cs.setRemoteVideoCaps(caps)
		return cs
	}

	// RTX 3060 host: HEVC + H.264 hardware, AV1 software.
	softHost := newSession(&protocol.VideoCodecCapabilities{
		HEVC444:          true,
		H264High:         true,
		HardwareEncoders: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecH264},
	})
	opts, _, _, _ := softHost.codecUIState()
	if tip := opts[uiVideoCodecIndex(protocol.VideoCodecAV1)].Tooltip; !strings.Contains(tip, "CPU software encoding") {
		t.Fatalf("AV1 tooltip missing software marker: %q", tip)
	}
	if tip := opts[uiVideoCodecIndex(protocol.VideoCodecHEVC)].Tooltip; !strings.Contains(tip, "hardware encoding") {
		t.Fatalf("HEVC tooltip missing hardware marker: %q", tip)
	}
	rec, msg := softHost.codecRecommendationState()
	if !rec || !strings.Contains(msg, "Hardware HEVC is available") {
		t.Fatalf("expected hardware HEVC recommendation on software AV1 host, got rec=%v msg=%q", rec, msg)
	}

	// RTX 4090 host: AV1 is also hardware-encoded -> no software recommendation.
	hwHost := newSession(&protocol.VideoCodecCapabilities{
		HEVC444:          true,
		H264High:         true,
		HardwareEncoders: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264},
	})
	if rec, msg := hwHost.codecRecommendationState(); rec || msg != "" {
		t.Fatalf("hardware AV1 host must not show HEVC recommendation, got rec=%v msg=%q", rec, msg)
	}

	// Legacy host omitting HardwareEncoders: silent before HostVideoStats arrives,
	// recommends HEVC once HostVideoStats proves libsvtav1.
	legacyHost := newSession(&protocol.VideoCodecCapabilities{HEVC444: true, H264High: true})
	if rec, _ := legacyHost.codecRecommendationState(); rec {
		t.Fatal("legacy host without HardwareEncoders or HostVideoStats must not guess AV1 is software")
	}
	legacyHost.updateHostVideoStats(&protocol.HostVideoStats{Encoder: "libsvtav1/fast"})
	if rec, _ := legacyHost.codecRecommendationState(); !rec {
		t.Fatal("legacy host reporting libsvtav1/fast in HostVideoStats should recommend hardware HEVC")
	}
}

func TestHighLoadSoftwareAV1PromptTriggerSwitchDismissAndOcclusion(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	makeSession := func() *controllerSession {
		cs := &controllerSession{
			negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264},
			agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264},
			videoCodecChoices:     allDesktopUIVideoCodecs(),
			preferredVideoCodec:   protocol.VideoCodecHEVC,
			activeVideoCodec:      protocol.VideoCodecHEVC,
			resolutionPresets: []protocol.ResolutionPreset{
				{Name: "1440p", Width: 2560, Height: 1440},
				{Name: "4K", Width: 3840, Height: 2160},
			},
			videoResolutionIndex: 0,
			videoFPSIndex:        protocol.FPSIndex(60),
		}
		cs.firstFrameReady.Store(true)
		cs.sessionWinFocused.Store(true)
		cs.setRemoteVideoCaps(&protocol.VideoCodecCapabilities{
			HEVC444:          true,
			H264High:         true,
			HardwareEncoders: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecH264},
		})
		return cs
	}

	// 1. 2K@60 AV1 stays below high-load threshold -> no modal.
	cs := makeSession()
	cs.displayPopoverOpen = true
	cs.applyVideoCodecChoice(uiVideoCodecIndex(protocol.VideoCodecAV1))
	if cs.codecPrompt.open {
		t.Fatal("2K@60 software AV1 should not open high-load modal")
	}

	// 2. Raising FPS to 90 on 2K AV1 triggers modal, closes popover, occludes Direct Display,
	//    and pauses Windows key hook.
	cs.applyVideoFPSChoice(protocol.FPSIndex(90))
	if !cs.codecPrompt.open {
		t.Fatal("2K@90 software AV1 must open high-load confirmation modal")
	}
	if cs.displayPopoverOpen {
		t.Fatal("opening high-load AV1 modal must close Display popover")
	}
	if !occlusionUIPart(cs) || !isVideoStageOccluded(cs) {
		t.Fatal("open high-load AV1 modal must occlude Direct Display stage")
	}
	if cs.canCaptureWinKey() {
		t.Fatal("open high-load AV1 modal must pause Windows key capture")
	}

	// 3. Dismissing remembers per session so toggling back does not nag again.
	cs.dismissSoftwareAV1Prompt()
	if cs.codecPrompt.open || !cs.codecPrompt.dismissed {
		t.Fatalf("after dismiss: open=%v dismissed=%v, want false/true", cs.codecPrompt.open, cs.codecPrompt.dismissed)
	}
	if occlusionUIPart(cs) {
		t.Fatal("dismissed modal must clear occlusion")
	}
	cs.applyVideoCodecChoice(uiVideoCodecIndex(protocol.VideoCodecHEVC))
	cs.applyVideoCodecChoice(uiVideoCodecIndex(protocol.VideoCodecAV1))
	if cs.codecPrompt.open {
		t.Fatal("dismissed high-load AV1 modal must not re-open in the same session")
	}

	// 4. Fresh session at 4K@60 AV1 triggers modal and 1-click SwitchToHardwareHEVC switches to HEVC.
	cs2 := makeSession()
	cs2.videoResolutionIndex = 1 // 4K
	cs2.videoFPSIndex = protocol.FPSIndex(60)
	cs2.applyVideoCodecChoice(uiVideoCodecIndex(protocol.VideoCodecAV1))
	if !cs2.codecPrompt.open {
		t.Fatal("4K@60 software AV1 must open high-load confirmation modal")
	}
	cs2.switchToHardwareHEVC()
	if cs2.codecPrompt.open {
		t.Fatal("switchToHardwareHEVC must close modal")
	}
	if cs2.preferredVideoCodec != protocol.VideoCodecHEVC {
		t.Fatalf("preferredVideoCodec = %s, want hevc", cs2.preferredVideoCodec)
	}

	// 5. Empty resolutionPresets fallback in currentRequestedStreamMode must never deadlock cs.mu.
	csNoPresets := makeSession()
	csNoPresets.resolutionPresets = nil
	csNoPresets.videoSettings = protocol.VideoSettings{Width: 2560, Height: 1440, FPS: 90}
	csNoPresets.applyVideoCodecChoice(uiVideoCodecIndex(protocol.VideoCodecAV1))
	if !csNoPresets.codecPrompt.open {
		t.Fatal("2K@90 software AV1 without resolutionPresets must trigger modal without deadlocking")
	}
}

func TestSoftwareAV1PromptAndPopoverRenderAcrossN412TAndMinimal(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	for _, preset := range []string{PresetIDN4, PresetID12T, PresetIDMinimal} {
		t.Run(preset, func(t *testing.T) {
			a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
			a.accountPrefs.ThemePreset = preset
			cs := &controllerSession{
				app:                   a,
				id:                    "sess-" + preset,
				targetName:            "DESKTOP-P68O8P6",
				negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264},
				agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264},
				videoCodecChoices:     allDesktopUIVideoCodecs(),
				preferredVideoCodec:   protocol.VideoCodecAV1,
				activeVideoCodec:      protocol.VideoCodecAV1,
				resolutionPresets: []protocol.ResolutionPreset{
					{Name: "1440p", Width: 2560, Height: 1440},
				},
				videoResolutionIndex: 0,
				videoFPSIndex:        protocol.FPSIndex(90),
				displayPopoverOpen:   true,
				permissions:          protocol.AllPermissions(),
				bitmap:               ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 320, 180))),
				done:                 make(chan struct{}),
			}
			cs.firstFrameReady.Store(true)
			cs.setRemoteVideoCaps(&protocol.VideoCodecCapabilities{
				HEVC444:          true,
				H264High:         true,
				HardwareEncoders: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecH264},
			})
			a.session = cs
			a.sessions = []*controllerSession{cs}
			a.activeSessionID = cs.id

			// 1. Display popover renders inline recommendation + 1-click Switch button,
			//    and keeps Codec anchor Y stable when recommendation collapses (L-028).
			tt := ui.NewTester(a.sessionView, 1200, 760)
			tt.Frame()
			if _, ok := tt.Find("Switch to hardware HEVC"); !ok {
				t.Fatalf("%s Display popover missing 'Switch to hardware HEVC' button", preset)
			}
			codecLabelBefore, ok := tt.Find("Codec")
			if !ok {
				t.Fatalf("%s Display popover missing Codec label", preset)
			}
			beforeY := codecLabelBefore.Y

			// Clicking the 1-click button switches to HEVC and collapses recommendation cleanly.
			if err := tt.Click("Switch to hardware HEVC"); err != nil {
				t.Fatalf("%s click Switch to hardware HEVC: %v", preset, err)
			}
			drain()
			tt.Frame()
			if cs.preferredVideoCodec != protocol.VideoCodecHEVC {
				t.Fatalf("%s clicking Switch to hardware HEVC left preferredVideoCodec=%s", preset, cs.preferredVideoCodec)
			}
			if cs.sessionToastText != "Switched to hardware HEVC" {
				t.Fatalf("%s toast = %q, want %q", preset, cs.sessionToastText, "Switched to hardware HEVC")
			}
			cs.displayPopoverOpen = true
			cs.markUIStateDirty()
			tt.Frame()
			if codecLabelAfter, ok := tt.Find("Codec"); ok {
				if math.Abs(float64(codecLabelAfter.Y-beforeY)) > 1.0 {
					t.Fatalf("%s Codec label Y shifted after collapsing recommendation: before=%.1f after=%.1f", preset, beforeY, codecLabelAfter.Y)
				}
			}

			// 2. High-load modal renders with both actions across all 3 themes.
			cs.preferredVideoCodec = protocol.VideoCodecAV1
			cs.activeVideoCodec = protocol.VideoCodecAV1
			cs.displayPopoverOpen = false
			cs.codecPrompt.open = true
			cs.codecPrompt.width = 2560
			cs.codecPrompt.height = 1440
			cs.codecPrompt.fps = 90
			cs.markUIStateDirty()
			tt.Frame()
			if _, ok := tt.Find("AV1 software encoding at high load"); !ok {
				t.Fatalf("%s high-load AV1 modal title missing", preset)
			}
			if _, ok := tt.Find("Keep AV1 software"); !ok {
				t.Fatalf("%s high-load AV1 modal Keep button missing", preset)
			}
			if _, ok := tt.Find("Switch to hardware HEVC"); !ok {
				t.Fatalf("%s high-load AV1 modal Switch button missing", preset)
			}
			if err := tt.Click("Keep AV1 software"); err != nil {
				t.Fatalf("%s click Keep AV1 software: %v", preset, err)
			}
			drain()
			tt.Frame()
			if cs.codecPrompt.open || !cs.codecPrompt.dismissed {
				t.Fatalf("%s clicking Keep AV1 software did not dismiss modal", preset)
			}
		})
	}
}

func TestSoftwareAV1StarvationThresholdsAndEncoderClassification(t *testing.T) {
	for _, tc := range []struct {
		name  string
		stats *protocol.HostVideoStats
		want  bool
	}{
		{name: "nil", stats: nil, want: false},
		{name: "vp9 software is not AV1", stats: &protocol.HostVideoStats{Encoder: "libvpx-vp9", TargetFPS: 60, EncodeFPS: 8}, want: false},
		{name: "libvpx is not AV1", stats: &protocol.HostVideoStats{Encoder: "libvpx", TargetFPS: 60, EncodeFPS: 8}, want: false},
		{name: "idle static desktop", stats: &protocol.HostVideoStats{Encoder: "libsvtav1", TargetFPS: 60, EncodeFPS: 0}, want: false},
		{name: "low target fps", stats: &protocol.HostVideoStats{Encoder: "libsvtav1", TargetFPS: 20, EncodeFPS: 10}, want: false},
		{name: "4K60 at 5-9 fps", stats: &protocol.HostVideoStats{Encoder: "libsvtav1/fast", TargetFPS: 60, EncodeFPS: 8}, want: true},
		{name: "active capture low encode", stats: &protocol.HostVideoStats{Encoder: "libsvtav1", TargetFPS: 60, EncodeFPS: 2, CaptureFPS: 30}, want: true},
		{name: "pipe drops below 85 percent", stats: &protocol.HostVideoStats{Encoder: "libsvtav1", TargetFPS: 60, EncodeFPS: 45, PipeDropped: 2}, want: true},
		{name: "healthy encode cadence", stats: &protocol.HostVideoStats{Encoder: "libsvtav1", TargetFPS: 60, EncodeFPS: 55, CaptureFPS: 60}, want: false},
	} {
		if got := isSoftwareAV1Starving(tc.stats); got != tc.want {
			t.Errorf("%s: isSoftwareAV1Starving = %v, want %v", tc.name, got, tc.want)
		}
	}

	a := newTestWorkbenchApp(t, "en")
	cs := &controllerSession{
		app:                   a,
		id:                    "sess-starve",
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264},
		agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264},
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecAV1),
		preferredVideoCodec:   protocol.VideoCodecAV1,
		activeVideoCodec:      protocol.VideoCodecAV1,
		resolutionPresets:     []protocol.ResolutionPreset{{Name: "1440p", Width: 2560, Height: 1440}},
		videoResolutionIndex:  0,
		videoFPSIndex:         protocol.FPSIndex(60),
		hardwareDecodeBlocked: make(map[protocol.VideoCodec]bool),
	}
	cs.setRemoteVideoCaps(&protocol.VideoCodecCapabilities{
		HEVC444:          true,
		H264High:         true,
		HardwareEncoders: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecH264},
	})
	cs.updateHostVideoStats(&protocol.HostVideoStats{Encoder: "libvpx-vp9", TargetFPS: 60, EncodeFPS: 8})
	if cs.codecPrompt.open || cs.codecPrompt.startupChecked.Load() {
		t.Fatal("software VP9 stats must not consume the software AV1 startup prompt check")
	}
	cs.updateHostVideoStats(&protocol.HostVideoStats{Encoder: "libsvtav1/fast", TargetFPS: 60, EncodeFPS: 8})
	if !cs.codecPrompt.open {
		t.Fatal("software AV1 at 8/60 fps must open the one-click HEVC prompt")
	}
}

func TestApplyAccountPreferencesSyncsExplicitCodecFlag(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	t.Setenv("DESKPEER_HOST_POLICY_PATH", filepath.Join(t.TempDir(), "host-policy.json"))
	t.Setenv("DESKPEER_UI_PREFS_PATH", filepath.Join(t.TempDir(), "ui-prefs.json"))
	a := &app{
		client:       client.New(defaultServerURL),
		accountPrefs: client.DefaultAccountPreferences(),
		localPrefs:   defaultLocalUIPrefs(),
	}
	a.accountPrefs.DefaultCodec = string(protocol.VideoCodecAV1)
	a.localPrefs.CodecExplicitlySet = false
	a.codecExplicitlySet.Store(false)
	prefs := client.DefaultAccountPreferences()
	prefs.DefaultCodec = string(protocol.VideoCodecAV1)
	a.applyAccountPreferences(prefs, false)
	if !a.localPrefs.CodecExplicitlySet || !a.codecExplicitlySet.Load() {
		t.Fatal("synced account AV1 preference must mark codec as explicitly set even when value was unchanged")
	}
	cs := &controllerSession{
		app:                   a,
		preferredVideoCodec:   protocol.VideoCodecAV1,
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264},
	}
	cs.setRemoteVideoCaps(&protocol.VideoCodecCapabilities{
		HEVC444:          true,
		H264High:         true,
		HardwareEncoders: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecH264},
	})
	if got := cs.selectInitialSessionCodec(protocol.VideoCodecAV1, cs.negotiatedVideoCodecs); got != protocol.VideoCodecAV1 {
		t.Fatalf("synced explicit AV1 was overridden to %s", got)
	}
	a.applyAccountPreferences(client.DefaultAccountPreferences(), false)
	if a.localPrefs.CodecExplicitlySet || a.codecExplicitlySet.Load() {
		t.Fatal("reset defaults must clear the explicit AV1 flag")
	}
}

func TestSelectInitialCodecUsesAtomicExplicitFlag(t *testing.T) {
	a := &app{}
	cs := &controllerSession{
		app:                   a,
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecAV1},
	}
	cs.setRemoteVideoCaps(&protocol.VideoCodecCapabilities{
		HardwareEncoders: []protocol.VideoCodec{protocol.VideoCodecAV1},
	})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			a.setCodecExplicitPreference("av1")
			a.setCodecExplicitPreference("hevc")
		}
	}()
	for i := 0; i < 500; i++ {
		_ = cs.selectInitialSessionCodec(protocol.VideoCodecAV1, cs.negotiatedVideoCodecs)
	}
	wg.Wait()
}
