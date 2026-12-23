package main

import (
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

func TestDesktopDecoderModeAlwaysExposesHardwareAndSoftwareDefaultingToHardware(t *testing.T) {
	if got := normalizeDesktopDecoderMode(""); got != desktopDecoderModeHardware {
		t.Fatalf("normalizeDesktopDecoderMode(\"\") = %q, want hardware", got)
	}
	if got := normalizeDesktopDecoderMode("auto"); got != desktopDecoderModeHardware {
		t.Fatalf("normalizeDesktopDecoderMode(\"auto\") = %q, want hardware", got)
	}
	if got := normalizeDesktopDecoderMode("software"); got != desktopDecoderModeSoftware {
		t.Fatalf("normalizeDesktopDecoderMode(\"software\") = %q, want software", got)
	}

	withoutHardware := strings.Join(desktopDecoderModeChoices(false), ",")
	if withoutHardware != "hardware,software" {
		t.Fatalf("choices without hardware = %q, want hardware,software (must never hide hardware)", withoutHardware)
	}
	withHardware := strings.Join(desktopDecoderModeChoices(true), ",")
	if withHardware != "hardware,software" {
		t.Fatalf("choices with hardware = %q, want hardware,software", withHardware)
	}
}

func TestEvaluateDesktopDecoderForCodecGraysOutUnavailableOptionWithReason(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	// 1. AV1 with GPU hardware decoder: Hardware active, both Hardware and Software enabled.
	av1HW := evaluateDesktopDecoderForCodec(desktopDecoderModeHardware, protocol.VideoCodecAV1, false, false, "d3d11va", true)
	if !av1HW.AllowStart || av1HW.EffectiveMode != desktopDecoderModeHardware || av1HW.HardwareDevice != "d3d11va" || !av1HW.HardwareAvailable || !av1HW.SoftwareAvailable {
		t.Fatalf("AV1 with HW decode = %+v", av1HW)
	}

	// 2. AV1 on GPU without AV1 hardware decode: Hardware stays visible as disabled with reason, Software runs cleanly.
	av1NoHW := evaluateDesktopDecoderForCodec(desktopDecoderModeHardware, protocol.VideoCodecAV1, false, false, "", false)
	if !av1NoHW.AllowStart || av1NoHW.EffectiveMode != desktopDecoderModeSoftware || av1NoHW.HardwareDevice != "" {
		t.Fatalf("AV1 without HW decode failed to run software fallback cleanly: %+v", av1NoHW)
	}
	if av1NoHW.HardwareAvailable || !av1NoHW.SoftwareAvailable || !strings.Contains(av1NoHW.Hint, "AV1 hardware decoding") {
		t.Fatalf("AV1 without HW decode expected disabled Hardware + reason, got %+v", av1NoHW)
	}

	// 3. HEVC (Route B native-only): Hardware active, Software disabled with
	// explicit native-only reason on the option's tooltip. The inline hint stays
	// empty because the running mode is available and nothing needs explaining
	// (a permanent grey paragraph under every popover read as clutter).
	hevcHW := evaluateDesktopDecoderForCodec(desktopDecoderModeHardware, protocol.VideoCodecHEVC, false, false, "d3d11va", true)
	if !hevcHW.AllowStart || hevcHW.EffectiveMode != desktopDecoderModeHardware || !hevcHW.HardwareAvailable || hevcHW.SoftwareAvailable {
		t.Fatalf("HEVC native-only decoder evaluation = %+v", hevcHW)
	}
	if hevcHW.Hint != "" {
		t.Fatalf("HEVC native-only hint = %q, want empty (reason belongs on the disabled Software tooltip)", hevcHW.Hint)
	}
	if !strings.Contains(hevcHW.SoftwareReason, "native hardware decoding only") {
		t.Fatalf("HEVC native-only software reason = %q", hevcHW.SoftwareReason)
	}

	// 4. VP9 4:4:4 full-chroma: Hardware disabled with 4:4:4 reason, Software active.
	vp9444 := evaluateDesktopDecoderForCodec(desktopDecoderModeHardware, protocol.VideoCodecVP9, true, false, "d3d11va", true)
	if !vp9444.AllowStart || vp9444.EffectiveMode != desktopDecoderModeSoftware || vp9444.HardwareAvailable || !strings.Contains(vp9444.Hint, "4:4:4") {
		t.Fatalf("VP9 4:4:4 decoder evaluation = %+v", vp9444)
	}
}

func TestSwitchHardwareModeToAutoPreservesHardwarePreferenceForOtherCodecs(t *testing.T) {
	cs := &controllerSession{
		activeVideoCodec:      protocol.VideoCodecVP8,
		decoderMode:           desktopDecoderModeHardware,
		hardwareDecodeBlocked: make(map[protocol.VideoCodec]bool),
	}
	if !cs.switchHardwareModeToAuto("test fallback", true) {
		t.Fatal("expected hardware failure handler to record codec block")
	}
	cs.mu.Lock()
	mode := cs.decoderMode
	blocked := cs.hardwareDecodeBlocked[protocol.VideoCodecVP8]
	cs.mu.Unlock()
	cs.closed.Store(true)
	if mode != desktopDecoderModeHardware || !blocked {
		t.Fatalf("fallback state mode=%q blocked=%v, want mode=hardware (preserved) and blocked=true", mode, blocked)
	}
}

func TestConcreteVideoCodecsAndDecodersNeverDisappearIn12TAndN4(t *testing.T) {
	setupSettingsTestLocale(t, "en")
	isolateThemeHooksForTest(t)

	prevProbe := probeNativeDecoderFn
	probeNativeDecoderFn = func(codec media.Codec, chroma444 bool) (string, bool) {
		return "", false
	}
	desktopVideoCodecsMu.Lock()
	prevLoaded := desktopVideoCodecsLoaded
	prevList := append([]protocol.VideoCodec(nil), desktopVideoCodecsList...)
	prevHW := desktopHardwareDevices
	desktopVideoCodecsLoaded = true
	desktopVideoCodecsList = []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8}
	desktopHardwareDevices = map[protocol.VideoCodec]string{
		protocol.VideoCodecVP9: "d3d11va", // VP9 has HW decode; AV1 does NOT on this simulated GPU
	}
	desktopVideoCodecsMu.Unlock()
	t.Cleanup(func() {
		probeNativeDecoderFn = prevProbe
		desktopVideoCodecsMu.Lock()
		desktopVideoCodecsLoaded = prevLoaded
		desktopVideoCodecsList = prevList
		desktopHardwareDevices = prevHW
		desktopVideoCodecsMu.Unlock()
	})

	a := newSettingsTestApp(appearanceDark)
	a.quitting.Store(true)
	cs := &controllerSession{
		app:               a,
		targetName:        "Mac-Mini",
		bitmap:            ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1280, 720))),
		monitors:          []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
		selectedMonitor:   0,
		resolutionPresets: []protocol.ResolutionPreset{{Name: "Native", Width: 1920, Height: 1080}},
		videoFPSIndex:     1,
		agentVideoCodecs:  []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8},
		negotiatedVideoCodecs: []protocol.VideoCodec{
			protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8,
		},
		videoCodecChoices:      allDesktopUIVideoCodecs(),
		videoCodecIndex:        uiVideoCodecIndex(protocol.VideoCodecAV1),
		preferredVideoCodec:    protocol.VideoCodecAV1,
		activeVideoCodec:       protocol.VideoCodecAV1,
		decoderMode:            desktopDecoderModeHardware,
		displayPopoverOpen:     true,
		permissions:            protocol.AllPermissions(),
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	cs.firstFrameReady.Store(true)
	a.session = cs

	for _, preset := range []string{PresetID12T, PresetIDN4} {
		a.accountPrefs.ThemePreset = preset
		renderFn := a.sessionView
		if preset == PresetIDN4 {
			renderFn = a.renderN4SessionView
		}
		tt := ui.NewTester(renderFn, 1280, 800)

		// All 5 concrete codecs and both Hardware & Software decoders must remain visible; Auto must not exist in codec/decoder bars.
		for _, want := range []string{"AV1", "HEVC", "H.264", "VP9", "VP8", "Hardware", "Software"} {
			if !tt.HasText(want) {
				t.Fatalf("[%s] expected %q to stay visible (never disappear) in Display popover", preset, want)
			}
		}
		if !tt.HasText("This GPU does not support AV1 hardware decoding; using software decoding.") {
			t.Fatalf("[%s] expected clear reason explaining why AV1 hardware decoding is grayed out", preset)
		}

		// Clicking disabled HEVC must be ignored and keep AV1 selected.
		_ = tt.Click("HEVC")
		if got := cs.currentVideoCodecPreference(); got != protocol.VideoCodecAV1 {
			t.Fatalf("[%s] clicking disabled HEVC changed codec preference to %q, want av1", preset, got)
		}
	}
}

func TestDefaultVideoCodecPrefersHEVCWithAV1Fallback(t *testing.T) {
	if got := client.DefaultAccountPreferences().DefaultCodec; got != string(protocol.VideoCodecHEVC) {
		t.Fatalf("client.DefaultAccountPreferences().DefaultCodec = %q, want hevc", got)
	}
	for _, raw := range []string{"", "auto", "AUTO", "hevc", "h265"} {
		if got := normalizePreferredCodecName(raw); got != string(protocol.VideoCodecHEVC) {
			t.Fatalf("normalizePreferredCodecName(%q) = %q, want hevc", raw, got)
		}
	}
	if got := normalizePreferredCodecName("av1"); got != string(protocol.VideoCodecAV1) {
		t.Fatalf("normalizePreferredCodecName(av1) = %q, want av1", got)
	}
	all := allDesktopUIVideoCodecs()
	if len(all) != 5 || all[0] != protocol.VideoCodecHEVC || all[1] != protocol.VideoCodecAV1 {
		t.Fatalf("desktopUIVideoCodecOrder = %v, want [hevc av1 ...]", all)
	}
	for i, c := range all {
		if idx := codecIndex(string(c)); idx != i {
			t.Fatalf("codecIndex(%q) = %d, want %d", c, idx, i)
		}
		if name := codecNameForIdx(i); name != string(c) {
			t.Fatalf("codecNameForIdx(%d) = %q, want %q", i, name, c)
		}
	}
	// When HEVC is negotiated, default chooses hardware HEVC; when host lacks HEVC (e.g. headless Linux), it falls back to AV1.
	if got := selectBestNegotiatedCodec(protocol.VideoCodecAuto, []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9}); got != protocol.VideoCodecHEVC {
		t.Fatalf("selectBestNegotiatedCodec(auto, [av1 hevc vp9]) = %q, want hevc", got)
	}
	if got := selectBestNegotiatedCodec(protocol.VideoCodecHEVC, []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9, protocol.VideoCodecVP8}); got != protocol.VideoCodecAV1 {
		t.Fatalf("selectBestNegotiatedCodec(hevc, [av1 vp9 vp8]) = %q, want av1 fallback", got)
	}
}

func TestWANP2PColdStartReorderTimeoutAnd4KSoftwarePrescale(t *testing.T) {
	// Cold-start WAN P2P (srflx/prflx, rtt=0, jitter=0) gives 140ms NACK headroom,
	// while LAN host P2P keeps 50ms and TURN relay keeps 180ms.
	if got := videoReorderTimeoutForPath(false, false, 0, 0); got != 50*1e6 {
		t.Fatalf("LAN cold-start reorder timeout = %s, want 50ms", got)
	}
	if got := videoReorderTimeoutForPath(false, true, 0, 0); got != 140*1e6 {
		t.Fatalf("WAN cold-start reorder timeout = %s, want 140ms", got)
	}
	if got := videoReorderTimeoutForPath(true, true, 0, 0); got != 180*1e6 {
		t.Fatalf("TURN cold-start reorder timeout = %s, want 180ms", got)
	}
	// The cold-start floor must also cover the window where RTCP has already
	// measured a small RTT/jitter but Frame 0 has not rendered yet (the live
	// 0 fps field report showed jitter 55ms right at entry).
	if got := videoReorderTimeoutForPathColdStart(false, true, true, 5*time.Millisecond, 0); got != 140*1e6 {
		t.Fatalf("WAN cold-start with measured 5ms RTT = %s, want 140ms floor", got)
	}
	if got := videoReorderTimeoutForPathColdStart(false, true, true, 36*time.Millisecond, 55*time.Millisecond); got != 237*1e6 {
		t.Fatalf("WAN cold-start with RTT 36ms/jitter 55ms = %s, want dynamic 237ms", got)
	}
	if got := videoReorderTimeoutForPathColdStart(false, true, false, 5*time.Millisecond, 0); got != 50*1e6 {
		t.Fatalf("WAN after first frame with 5ms RTT = %s, want dynamic 50ms", got)
	}
	if got := videoReorderTimeoutForPathColdStart(false, false, true, 5*time.Millisecond, 0); got != 50*1e6 {
		t.Fatalf("LAN cold-start with 5ms RTT = %s, want 50ms", got)
	}
	if got := videoReorderTimeoutForPathColdStart(true, true, true, 5*time.Millisecond, 0); got != 180*1e6 {
		t.Fatalf("TURN cold-start with 5ms RTT = %s, want 180ms", got)
	}

	// 4K (3840x2160) in a 53% (2053x1155, shrink 1.87x) viewport:
	// hardware decode keeps native 3840x2160 (< 1.95x), while software decode
	// prescales to 2054x1156 (>= 1.35x) to eliminate 3.5x raw pipe/upload load.
	if w, h, scaled := computePrescaleTargetForStream(3840, 2160, 2053, 1155, 0, 0, sessionFitContain, false); scaled || w != 3840 || h != 2160 {
		t.Fatalf("HW 4K@53%% prescale = (%dx%d, %v), want (3840x2160, false)", w, h, scaled)
	}
	if w, h, scaled := computePrescaleTargetForStream(3840, 2160, 2053, 1155, 0, 0, sessionFitContain, true); !scaled || w != 2054 || h != 1156 {
		t.Fatalf("SW 4K@53%% prescale = (%dx%d, %v), want (2054x1156, true)", w, h, scaled)
	}
}

func TestCodecUIExplainsAV1SoftwareFallbackToHardware(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	prevLoaded := desktopVideoCodecsLoaded
	prevList := append([]protocol.VideoCodec(nil), desktopVideoCodecsList...)
	prevHW := desktopHardwareDevices
	desktopVideoCodecsMu.Lock()
	desktopVideoCodecsLoaded = true
	desktopVideoCodecsList = []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecVP9}
	desktopHardwareDevices = map[protocol.VideoCodec]string{protocol.VideoCodecHEVC: "videotoolbox"}
	desktopVideoCodecsMu.Unlock()
	t.Cleanup(func() {
		desktopVideoCodecsMu.Lock()
		desktopVideoCodecsLoaded = prevLoaded
		desktopVideoCodecsList = prevList
		desktopHardwareDevices = prevHW
		desktopVideoCodecsMu.Unlock()
	})

	cs := &controllerSession{
		preferredVideoCodec:   protocol.VideoCodecAV1,
		activeVideoCodec:      protocol.VideoCodecHEVC,
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecHEVC),
	}
	_, _, selectedIdx, hint := cs.codecUIState()
	if selectedIdx != uiVideoCodecIndex(protocol.VideoCodecHEVC) {
		t.Fatalf("selected codec index = %d, want HEVC (active codec)", selectedIdx)
	}
	want := "Using HEVC hardware encoding for this session because AV1 software encoding cannot sustain the current resolution and frame rate."
	if hint != want {
		t.Fatalf("codec hint = %q, want %q", hint, want)
	}

	// A genuinely unsupported AV1 (not in the negotiated list) keeps the
	// negotiation reason instead of claiming a software-encoding fallback.
	cs.negotiatedVideoCodecs = []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecVP9}
	cs.agentVideoCodecs = []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecVP9}
	_, _, _, hint = cs.codecUIState()
	if strings.Contains(hint, "AV1 software encoding") {
		t.Fatalf("hint = %q must explain the negotiation gap, not software encoding", hint)
	}
}
