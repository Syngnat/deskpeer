package main

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
)

type blockingTestWriter struct {
	block   chan struct{}
	unblock chan struct{}
	writes  atomic.Int32
}

func (w *blockingTestWriter) Write(p []byte) (int, error) {
	n := w.writes.Add(1)
	if n == 2 { // let IVF 32-byte header pass, then block on first frame write
		select {
		case w.block <- struct{}{}:
		default:
		}
		<-w.unblock
	}
	return len(p), nil
}

func TestFeedVideoRTPStreamIVFOverflowResetsKeyframeWaitAndRequestsPLI(t *testing.T) {
	cs := &controllerSession{id: "ivf-overflow-test"}
	dst := &blockingTestWriter{
		block:   make(chan struct{}, 1),
		unblock: make(chan struct{}),
	}

	pktCh := make(chan *rtp.Packet, 256)
	var pliCount atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	feedDone := make(chan error, 1)
	go func() {
		feedDone <- cs.feedVideoRTPStream(
			ctx,
			cancel,
			func() (*rtp.Packet, error) {
				select {
				case p, ok := <-pktCh:
					if !ok {
						return nil, io.EOF
					}
					return p, nil
				case <-ctx.Done():
					return nil, io.EOF
				}
			},
			nil,
			func() { pliCount.Add(1) },
			dst,
			protocol.VideoCodecVP8,
			1280, 720,
			false,
			nil,
		)
	}()

	vp8Key := func(seq uint16, ts uint32) *rtp.Packet {
		return &rtp.Packet{Header: rtp.Header{SequenceNumber: seq, Timestamp: ts, Marker: true}, Payload: []byte{0x10, 0x00, 0x01, 0x02}}
	}
	vp8P := func(seq uint16, ts uint32) *rtp.Packet {
		return &rtp.Packet{Header: rtp.Header{SequenceNumber: seq, Timestamp: ts, Marker: true}, Payload: []byte{0x10, 0x01, 0x03, 0x04}}
	}

	// Deliver initial keyframe so assembler leaves waitingForKeyframe and blocks inside dst.Write.
	pktCh <- vp8Key(1, 1000)
	select {
	case <-dst.block:
	case <-time.After(2 * time.Second):
		t.Fatal("writer never received initial keyframe")
	}

	// Flood videoIVFFrameQueueCap + 4 P-frames while writer is blocked -> must overflow.
	seq := uint16(2)
	ts := uint32(2000)
	for i := 0; i < videoIVFFrameQueueCap+4; i++ {
		pktCh <- vp8P(seq, ts)
		seq++
		ts += 1500
	}

	// Wait for overflow to set videoWaitingKeyframe, stamp videoWaitingKeyframeSince, and request PLI.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cs.videoWaitingKeyframe.Load() && cs.videoWaitingKeyframeSince.Load() > 0 && pliCount.Load() >= 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !cs.videoWaitingKeyframe.Load() {
		t.Fatal("IVF P-frame overflow did not reset videoWaitingKeyframe=true")
	}
	if cs.videoWaitingKeyframeSince.Load() <= 0 {
		t.Fatal("setVideoWaitingKeyframe was not wired: videoWaitingKeyframeSince == 0")
	}
	if got := pliCount.Load(); got < 2 {
		t.Fatalf("PLI count after overflow = %d, want >= 2 (initial + overflow)", got)
	}

	// Release writer and send a recovery keyframe -> feed stays alive and clears waiting latch.
	close(dst.unblock)
	pktCh <- vp8Key(seq, ts)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !cs.videoWaitingKeyframe.Load() && cs.videoWaitingKeyframeSince.Load() == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if cs.videoWaitingKeyframe.Load() || cs.videoWaitingKeyframeSince.Load() != 0 {
		t.Fatalf("recovery keyframe did not clear waiting state: waiting=%v since=%d", cs.videoWaitingKeyframe.Load(), cs.videoWaitingKeyframeSince.Load())
	}

	cancel()
	close(pktCh)
	<-feedDone
}

func TestCodecPolicyDisablesUnnegotiatedAndRevertsFailedDefaultCodec(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	prevLoaded := desktopVideoCodecsLoaded
	prevList := append([]protocol.VideoCodec(nil), desktopVideoCodecsList...)
	prevHW := desktopHardwareDevices
	desktopVideoCodecsMu.Lock()
	desktopVideoCodecsLoaded = true
	desktopVideoCodecsList = []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9}
	desktopHardwareDevices = map[protocol.VideoCodec]string{protocol.VideoCodecHEVC: "videotoolbox"}
	desktopVideoCodecsMu.Unlock()
	t.Cleanup(func() {
		desktopVideoCodecsMu.Lock()
		desktopVideoCodecsLoaded = prevLoaded
		desktopVideoCodecsList = prevList
		desktopHardwareDevices = prevHW
		desktopVideoCodecsMu.Unlock()
	})

	// 1) Even if both local and agent support HEVC, a session that did NOT
	//    negotiate an HEVC track MUST show HEVC as disabled/non-clickable.
	cs := &controllerSession{
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9},
		activeVideoCodec:      protocol.VideoCodecAV1,
		preferredVideoCodec:   protocol.VideoCodecAV1,
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecAV1),
	}
	opts, _, _, _ := cs.codecUIState()
	hevcOpt := opts[uiVideoCodecIndex(protocol.VideoCodecHEVC)]
	if !hevcOpt.Disabled || !strings.Contains(hevcOpt.Tooltip, "not available") {
		t.Fatalf("unnegotiated HEVC option = %+v, want Disabled=true with explanation", hevcOpt)
	}

	// 2) triggerNativeOnlyCodecFallback reverts persisted DefaultCodec from failed HEVC back to fallback target.
	a := newSettingsTestApp(appearanceDark)
	a.user = client.User{}
	a.accountPrefs.DefaultCodec = string(protocol.VideoCodecHEVC)
	cs2 := &controllerSession{
		app:                   a,
		id:                    "fallback-revert",
		activeVideoCodec:      protocol.VideoCodecHEVC,
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC},
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		hardwareDecodeBlocked: make(map[protocol.VideoCodec]bool),
	}
	cs2.triggerNativeOnlyCodecFallback(0, protocol.VideoCodecHEVC, "probe failed")
	if got := a.accountPrefs.DefaultCodec; got != string(protocol.VideoCodecAV1) {
		t.Fatalf("DefaultCodec after HEVC fallback = %q, want av1", got)
	}

	// 3) applyVideoCodecChoice must NOT persist or flip preference if live Control send fails.
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pc.Close()
	unopenDC, err := pc.CreateDataChannel("control", nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}
	_ = unopenDC.Close()

	a.accountPrefs.DefaultCodec = string(protocol.VideoCodecAV1)
	cs3 := &controllerSession{
		app:                   a,
		id:                    "ctrl-closed",
		monitors:              []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
		resolutionPresets:     protocol.ResolutionPresets(1920, 1080),
		videoFPSIndex:         1,
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		activeVideoCodec:      protocol.VideoCodecAV1,
		preferredVideoCodec:   protocol.VideoCodecAV1,
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecAV1),
	}
	cs3.channels.Control = unopenDC
	cs3.applyVideoCodecChoice(uiVideoCodecIndex(protocol.VideoCodecVP9))
	if cs3.preferredVideoCodec != protocol.VideoCodecAV1 {
		t.Fatalf("preferredVideoCodec changed to %q despite failed Control send", cs3.preferredVideoCodec)
	}
	if a.accountPrefs.DefaultCodec != string(protocol.VideoCodecAV1) {
		t.Fatalf("DefaultCodec persisted %q despite failed Control send", a.accountPrefs.DefaultCodec)
	}
}

func TestControlMonitorsPreservesResolutionOnSameMonitorRefresh(t *testing.T) {
	cs := &controllerSession{
		selectedMonitor: 0,
		videoFPSIndex:   1,
	}
	mon4K := protocol.MonitorInfo{ID: 0, Name: "Primary", Width: 3840, Height: 2160, RefreshRate: 60, Primary: true}
	cs.monitors = []protocol.MonitorInfo{mon4K}
	cs.applyMonitorDefaults(mon4K)

	// Pick 1080p preset (non-zero index on a 4K display).
	idx1080 := -1
	for i, p := range cs.resolutionPresets {
		if p.Width == 1920 && p.Height == 1080 {
			idx1080 = i
			break
		}
	}
	if idx1080 <= 0 {
		t.Fatalf("expected 1080p preset at index > 0 for 4K display, presets=%+v", cs.resolutionPresets)
	}
	cs.videoResolutionIndex = idx1080

	// Same-monitor ControlMonitors refresh must keep 1080p selected.
	payload, err := json.Marshal(protocol.ControlMessage{
		Type:      protocol.ControlMonitors,
		MonitorID: 0,
		Monitors:  []protocol.MonitorInfo{mon4K},
	})
	if err != nil {
		t.Fatalf("marshal ControlMonitors: %v", err)
	}
	cs.handleControl(payload)
	if cs.videoResolutionIndex != idx1080 {
		t.Fatalf("same-monitor ControlMonitors reset videoResolutionIndex to %d, want %d (1080p)", cs.videoResolutionIndex, idx1080)
	}
	if cs.lastControlRecvUnixNano.Load() == 0 {
		t.Fatal("handleControl did not stamp lastControlRecvUnixNano")
	}

	// Switching to another monitor resets back to index 0 (Native).
	mon2 := protocol.MonitorInfo{ID: 1, Name: "Secondary", Width: 2560, Height: 1440, RefreshRate: 60}
	cs.selectedMonitor = 1
	cs.applyMonitorDefaultsPreservingResolution(mon2, false)
	if cs.videoResolutionIndex != 0 {
		t.Fatalf("different monitor resolution index = %d, want 0", cs.videoResolutionIndex)
	}
}

func TestZeroCopyRemoteFrameSizeSecureInputWarningAndLocalViewOnlyUX(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	// 1) Zero-copy native presenter (cs.bitmap == nil) must still compute
	//    normalized mouse coordinates and IME caret rect via remoteFrameSize().
	cs := &controllerSession{
		fitMode:      sessionFitContain,
		lastPointerX: 0.5,
		lastPointerY: 0.5,
	}
	cs.remoteVideoWidth.Store(1920)
	cs.remoteVideoHeight.Store(1080)
	var viewCtx *ui.Context
	_ = ui.NewTester(func(c *ui.Context) {
		viewCtx = c
		ui.Box(c).Width(960).Height(540).Bind(&cs.screen)
	}, 960, 540)
	gotNX, gotNY, gotInside, gotOK := cs.normalizedBounds(viewCtx, 480, 270)
	gotCaret := cs.imeCaretRect(viewCtx)
	if !gotOK || !gotInside || gotNX < 0.49 || gotNX > 0.51 || gotNY < 0.49 || gotNY > 0.51 {
		t.Fatalf("zero-copy normalizedBounds = (%v,%v,inside=%v,ok=%v), want (0.5,0.5,true,true)", gotNX, gotNY, gotInside, gotOK)
	}
	if gotCaret.X < 470 || gotCaret.X > 490 || gotCaret.Y < 260 || gotCaret.Y > 280 {
		t.Fatalf("zero-copy imeCaretRect = %+v, want near (480,270)", gotCaret)
	}

	// 2) ErrorCodeInputSecureInput marks remoteInputBlockedWarning and yields local cursor.
	cs.setRemoteWarning(protocol.ErrorCodeInputSecureInput, localizeRemoteError(protocol.ErrorCodeInputSecureInput, ""), 15*time.Second)
	if !cs.remoteInputBlockedWarning.Load() {
		t.Fatal("ErrorCodeInputSecureInput must set remoteInputBlockedWarning=true")
	}
	cs.firstFrameReady.Store(true)
	cs.permissions = protocol.AllPermissions()
	if _, hide := cs.activePointerCursor(); hide {
		t.Fatal("activePointerCursor must yield local cursor while ErrorCodeInputSecureInput warning is active")
	}

	// 3) Early return in startSessionInTab must clear a.connectViewOnly so it never leaks.
	a := newSettingsTestApp(appearanceDark)
	a.user = client.User{ID: "u1", Email: "u1@example.com"}
	a.connectViewOnly = true
	a.startSessionInTab(sessionStartParams{targetID: "missing-device"})
	if a.connectViewOnly {
		t.Fatal("failed startSessionInTab leaked a.connectViewOnly=true into future sessions")
	}

	// 4) Classic 12T toolbar renders clickable "View only" button for localViewOnly,
	//    and Display popover no longer renders removed Encoder speed / Latency priority controls.
	a.quitting.Store(true)
	sess := &controllerSession{
		app:                    a,
		targetName:             "Mac-Mini",
		monitors:               []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
		selectedMonitor:        0,
		resolutionPresets:      protocol.ResolutionPresets(1920, 1080),
		videoFPSIndex:          1,
		negotiatedVideoCodecs:  []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		agentVideoCodecs:       []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		videoCodecChoices:      allDesktopUIVideoCodecs(),
		activeVideoCodec:       protocol.VideoCodecAV1,
		preferredVideoCodec:    protocol.VideoCodecAV1,
		permissions:            protocol.AllPermissions(),
		displayPopoverOpen:     true,
		heldKeys:               make(map[heldKey]bool),
		suppressedShortcutKeys: make(map[uint32]bool),
	}
	sess.firstFrameReady.Store(true)
	sess.localViewOnly.Store(true)
	a.session = sess

	a.accountPrefs.ThemePreset = PresetID12T
	tt12T := ui.NewTester(a.sessionView, 1280, 800)
	if !tt12T.HasText("View only") {
		t.Fatal("12T toolbar missing View only button when localViewOnly=true")
	}
	if tt12T.HasText("Encoder speed") || tt12T.HasText("Latency priority") {
		t.Fatal("12T Display popover still renders removed Encoder speed or Latency priority control")
	}
	if err := tt12T.Click("View only"); err != nil {
		t.Fatalf("failed to click View only button in 12T toolbar: %v", err)
	}
	if sess.localViewOnly.Load() {
		t.Fatal("clicking View only in 12T toolbar did not exit localViewOnly")
	}

	// Verify N4 Display popover also omits Encoder speed & Latency priority,
	// and tracks localViewOnly in cache key & SessionState.
	sess.localViewOnly.Store(true)
	a.accountPrefs.ThemePreset = PresetIDN4
	ttN4 := ui.NewTester(a.renderN4SessionView, 1280, 800)
	if ttN4.HasText("Encoder speed") || ttN4.HasText("Latency priority") {
		t.Fatal("N4 Display popover still renders removed Encoder speed or Latency priority control")
	}
	if !sess.n4Cache.state.LocalViewOnly || !sess.n4Cache.state.ViewOnly {
		t.Fatalf("N4 state LocalViewOnly=%v ViewOnly=%v, want (true, true)", sess.n4Cache.state.LocalViewOnly, sess.n4Cache.state.ViewOnly)
	}
	if err := ttN4.Click("View only"); err != nil {
		t.Fatalf("failed to click View only pill in N4 toolbar: %v", err)
	}
	if sess.localViewOnly.Load() {
		t.Fatal("clicking View only pill in N4 toolbar did not exit localViewOnly")
	}
}

func TestSoftwareDecoderModeStillAllowsNativeOnlyHEVCProbe(t *testing.T) {
	prevProbe := probeNativeDecoderFn
	probeNativeDecoderFn = func(codec media.Codec, chroma444 bool) (string, bool) {
		if codec == media.CodecHEVC && !chroma444 {
			return "d3d11va", true
		}
		return "", false
	}
	t.Cleanup(func() { probeNativeDecoderFn = prevProbe })

	prevLoaded := desktopVideoCodecsLoaded
	prevList := append([]protocol.VideoCodec(nil), desktopVideoCodecsList...)
	prevHW := desktopHardwareDevices
	desktopVideoCodecsMu.Lock()
	desktopVideoCodecsLoaded = true
	desktopVideoCodecsList = []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1}
	desktopHardwareDevices = map[protocol.VideoCodec]string{protocol.VideoCodecHEVC: "d3d11va"}
	desktopVideoCodecsMu.Unlock()
	t.Cleanup(func() {
		desktopVideoCodecsMu.Lock()
		desktopVideoCodecsLoaded = prevLoaded
		desktopVideoCodecsList = prevList
		desktopHardwareDevices = prevHW
		desktopVideoCodecsMu.Unlock()
	})

	// Software decoder mode must still probe native hardware decoding for
	// native-only codecs (HEVC/H.264) instead of skipping the probe and
	// triggering an immediate AV1 fallback + gray-out.
	eval := resolveDesktopDecoderForStart(desktopDecoderModeSoftware, protocol.VideoCodecHEVC, false, false)
	if !eval.AllowStart || eval.HardwareDevice != "d3d11va" {
		t.Fatalf("HEVC in Software mode eval = %+v, want AllowStart=true HardwareDevice=d3d11va", eval)
	}
	// Non-native-only codec (AV1) in Software mode must stay software-only.
	av1Eval := resolveDesktopDecoderForStart(desktopDecoderModeSoftware, protocol.VideoCodecAV1, false, false)
	if !av1Eval.AllowStart || av1Eval.HardwareDevice != "" {
		t.Fatalf("AV1 in Software mode eval = %+v, want AllowStart=true HardwareDevice empty", av1Eval)
	}
}

func TestResolutionFPSAndCodecRollBackWhenControlUnavailableOrFailed(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	// 1) Live session with mediaConnected=true and nil Control channel must roll back
	//    resolution, FPS, and codec choices and toast an error instead of pretending success.
	a := newSettingsTestApp(appearanceDark)
	a.user = client.User{}
	a.accountPrefs.DefaultCodec = string(protocol.VideoCodecAV1)
	cs := &controllerSession{
		app:                   a,
		id:                    "ctrl-nil-live",
		monitors:              []protocol.MonitorInfo{{ID: 0, Width: 3840, Height: 2160, RefreshRate: 60, Primary: true}},
		resolutionPresets:     protocol.ResolutionPresets(3840, 2160),
		videoResolutionIndex:  0,
		videoFPSIndex:         protocol.FPSIndex(60),
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		activeVideoCodec:      protocol.VideoCodecAV1,
		preferredVideoCodec:   protocol.VideoCodecAV1,
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecAV1),
	}
	cs.mediaConnected.Store(true)

	cs.applyVideoResolutionChoice(1)
	if cs.videoResolutionIndex != 0 {
		t.Fatalf("resolution index changed to %d despite missing Control channel", cs.videoResolutionIndex)
	}
	if !strings.Contains(cs.sessionToastText, "Control channel not ready") {
		t.Fatalf("resolution failure toast = %q, want Control channel not ready", cs.sessionToastText)
	}

	cs.sessionToastText = ""
	cs.applyVideoFPSChoice(protocol.FPSIndex(120))
	if cs.videoFPSIndex != protocol.FPSIndex(60) {
		t.Fatalf("FPS index changed to %d despite missing Control channel", cs.videoFPSIndex)
	}
	if !strings.Contains(cs.sessionToastText, "Control channel not ready") {
		t.Fatalf("FPS failure toast = %q, want Control channel not ready", cs.sessionToastText)
	}

	cs.sessionToastText = ""
	cs.applyVideoCodecChoice(uiVideoCodecIndex(protocol.VideoCodecVP9))
	if cs.preferredVideoCodec != protocol.VideoCodecAV1 || a.accountPrefs.DefaultCodec != string(protocol.VideoCodecAV1) {
		t.Fatalf("codec changed/persisted (%q / %q) despite missing Control channel", cs.preferredVideoCodec, a.accountPrefs.DefaultCodec)
	}
	if !strings.Contains(cs.sessionToastText, "Control channel not ready") {
		t.Fatalf("codec failure toast = %q, want Control channel not ready", cs.sessionToastText)
	}

	// 2) Closed Control channel must also roll back resolution and FPS choices and toast.
	pcClosed, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pcClosed.Close()
	closedDC, err := pcClosed.CreateDataChannel("control", nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}
	_ = closedDC.Close()
	cs.mediaConnected.Store(false)
	cs.channels.Control = closedDC
	cs.sessionToastText = ""
	cs.applyVideoResolutionChoice(1)
	if cs.videoResolutionIndex != 0 || !strings.Contains(cs.sessionToastText, "Control channel not ready") {
		t.Fatalf("closed Control resolution rollback failed: idx=%d toast=%q", cs.videoResolutionIndex, cs.sessionToastText)
	}
	cs.sessionToastText = ""
	cs.applyVideoFPSChoice(protocol.FPSIndex(120))
	if cs.videoFPSIndex != protocol.FPSIndex(60) || !strings.Contains(cs.sessionToastText, "Control channel not ready") {
		t.Fatalf("closed Control FPS rollback failed: idx=%d toast=%q", cs.videoFPSIndex, cs.sessionToastText)
	}

	// 3) stopVideoDecoderLocked must clear stale videoWaitingKeyframe state so a
	//    fresh decoder run starts with a clean keyframe-wait clock.
	cs.setVideoWaitingKeyframe(true)
	if !cs.videoWaitingKeyframe.Load() || cs.videoWaitingKeyframeSince.Load() == 0 {
		t.Fatal("expected waiting keyframe timestamp before stopVideoDecoderLocked")
	}
	cs.stopVideoDecoder()
	if cs.videoWaitingKeyframe.Load() || cs.videoWaitingKeyframeSince.Load() != 0 {
		t.Fatalf("stopVideoDecoder left stale waiting state: waiting=%v since=%d", cs.videoWaitingKeyframe.Load(), cs.videoWaitingKeyframeSince.Load())
	}
}

func TestBitrateAndSharpText444RollBackWhenControlUnavailableOrFailed(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	a := newSettingsTestApp(appearanceDark)
	t.Cleanup(func() { a.quitting.Store(true) })
	a.user = client.User{}
	a.accountPrefs.BitrateCapMbps = 24
	a.settingsBitrateMbps = 24
	a.localPrefs = defaultLocalUIPrefs()
	a.localPrefs.SharpText444 = false
	a.turnNodes = []client.TURNNode{
		{Host: "43.139.148.5", Label: "Official 4M", Custom: false, MaxKbps: 3200},
	}

	cs := &controllerSession{
		app:                   a,
		id:                    "bitrate-sharp-rollback",
		monitors:              []protocol.MonitorInfo{{ID: 0, Width: 1920, Height: 1080, RefreshRate: 60, Primary: true}},
		resolutionPresets:     protocol.ResolutionPresets(1920, 1080),
		videoResolutionIndex:  0,
		videoFPSIndex:         protocol.FPSIndex(60),
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecVP9, protocol.VideoCodecAV1},
		agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecVP9, protocol.VideoCodecAV1},
		activeVideoCodec:      protocol.VideoCodecVP9,
		preferredVideoCodec:   protocol.VideoCodecVP9,
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecVP9),
		sharpText444:          false,
	}
	cs.mediaConnected.Store(true)

	// 1) Live session with nil Control channel: bitrate manual & Auto must roll back and toast.
	cs.applyBitrateCapMbps(50)
	if a.accountPrefs.BitrateCapMbps != 24 || a.settingsBitrateMbps != 24 {
		t.Fatalf("manual bitrate mutated despite nil Control: pref=%d settings=%d, want (24, 24)", a.accountPrefs.BitrateCapMbps, a.settingsBitrateMbps)
	}
	if !strings.Contains(cs.sessionToastText, "Control channel not ready") || cs.sessionToastTone != badgeDanger {
		t.Fatalf("manual bitrate failure toast = (%q, %v), want danger Control channel not ready", cs.sessionToastText, cs.sessionToastTone)
	}

	cs.sessionToastText = ""
	cs.applyBitrateCapMbps(0)
	if a.accountPrefs.BitrateCapMbps != 24 || a.settingsBitrateMbps != 24 {
		t.Fatalf("auto bitrate mutated despite nil Control: pref=%d settings=%d, want (24, 24)", a.accountPrefs.BitrateCapMbps, a.settingsBitrateMbps)
	}
	if !strings.Contains(cs.sessionToastText, "Control channel not ready") || cs.sessionToastTone != badgeDanger {
		t.Fatalf("auto bitrate failure toast = (%q, %v), want danger Control channel not ready", cs.sessionToastText, cs.sessionToastTone)
	}

	// 2) Live session with nil Control channel: Sharp Text 4:4:4 must roll back without saving localPrefs (both OFF->ON and ON->OFF).
	cs.sessionToastText = ""
	cs.toggleSharpText444()
	if cs.sharpText444Enabled() || a.localPrefs.SharpText444 {
		t.Fatalf("sharpText444 mutated despite nil Control: session=%v localPref=%v, want (false, false)", cs.sharpText444Enabled(), a.localPrefs.SharpText444)
	}
	if !strings.Contains(cs.sessionToastText, "Control channel not ready") || cs.sessionToastTone != badgeDanger {
		t.Fatalf("sharpText444 failure toast = (%q, %v), want danger Control channel not ready", cs.sessionToastText, cs.sessionToastTone)
	}
	cs.setSharpText444(true)
	a.localPrefs.SharpText444 = true
	cs.sessionToastText = ""
	cs.toggleSharpText444()
	if !cs.sharpText444Enabled() || !a.localPrefs.SharpText444 {
		t.Fatalf("sharpText444 ON->OFF mutated despite nil Control: session=%v localPref=%v, want (true, true)", cs.sharpText444Enabled(), a.localPrefs.SharpText444)
	}
	if !strings.Contains(cs.sessionToastText, "Control channel not ready") || cs.sessionToastTone != badgeDanger {
		t.Fatalf("sharpText444 ON->OFF failure toast = (%q, %v), want danger Control channel not ready", cs.sessionToastText, cs.sessionToastTone)
	}
	cs.setSharpText444(false)
	a.localPrefs.SharpText444 = false

	// 3) Low-bandwidth TURN session with nil Control channel rolls back relayBitrateCapMbps.
	csTURN := &controllerSession{
		app:                 a,
		id:                  "turn-bitrate-rollback",
		forceRelay:          true,
		turnHost:            "43.139.148.5",
		relayBitrateCapMbps: 2,
	}
	csTURN.mediaConnected.Store(true)
	csTURN.applyBitrateCapMbps(1)
	if csTURN.relayBitrateCapMbps != 2 || a.settingsBitrateMbps != 24 || a.accountPrefs.BitrateCapMbps != 24 {
		t.Fatalf("TURN bitrate rollback failed: relay=%d settings=%d pref=%d, want (2, 24, 24)", csTURN.relayBitrateCapMbps, a.settingsBitrateMbps, a.accountPrefs.BitrateCapMbps)
	}
	if !strings.Contains(csTURN.sessionToastText, "Control channel not ready") || csTURN.sessionToastTone != badgeDanger {
		t.Fatalf("TURN bitrate failure toast = (%q, %v), want danger Control channel not ready", csTURN.sessionToastText, csTURN.sessionToastTone)
	}

	// 4) Closed Control channel (!mediaConnected) must also roll back bitrate & Sharp Text 4:4:4.
	pcClosed, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection: %v", err)
	}
	defer pcClosed.Close()
	closedDC, err := pcClosed.CreateDataChannel("control", nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}
	_ = closedDC.Close()

	cs.mediaConnected.Store(false)
	cs.channels.Control = closedDC
	cs.sessionToastText = ""
	cs.applyBitrateCapMbps(50)
	if a.accountPrefs.BitrateCapMbps != 24 || a.settingsBitrateMbps != 24 || !strings.Contains(cs.sessionToastText, "Control channel not ready") {
		t.Fatalf("closed Control bitrate rollback failed: pref=%d settings=%d toast=%q", a.accountPrefs.BitrateCapMbps, a.settingsBitrateMbps, cs.sessionToastText)
	}
	cs.sessionToastText = ""
	cs.toggleSharpText444()
	if cs.sharpText444 || a.localPrefs.SharpText444 || !strings.Contains(cs.sessionToastText, "Control channel not ready") {
		t.Fatalf("closed Control sharpText444 rollback failed: session=%v localPref=%v toast=%q", cs.sharpText444, a.localPrefs.SharpText444, cs.sessionToastText)
	}

	// 5) Pre-connect (Connecting && !mediaConnected) behavior stays intact: updates local state & prefs cleanly.
	pcPre, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection(pre): %v", err)
	}
	defer pcPre.Close()
	connectingDC, err := pcPre.CreateDataChannel("control", nil)
	if err != nil {
		t.Fatalf("CreateDataChannel(pre): %v", err)
	}
	if connectingDC.ReadyState() != webrtc.DataChannelStateConnecting {
		t.Fatalf("expected Connecting state on fresh DataChannel, got %s", connectingDC.ReadyState())
	}
	cs.mediaConnected.Store(false)
	cs.channels.Control = connectingDC
	cs.sessionToastText = ""
	cs.applyBitrateCapMbps(50)
	if a.accountPrefs.BitrateCapMbps != 50 || a.settingsBitrateMbps != 50 || cs.sessionToastText != "" {
		t.Fatalf("pre-connect bitrate failed: pref=%d settings=%d toast=%q, want (50, 50, empty)", a.accountPrefs.BitrateCapMbps, a.settingsBitrateMbps, cs.sessionToastText)
	}
	cs.toggleSharpText444()
	if !cs.sharpText444 || !a.localPrefs.SharpText444 || cs.sessionToastText != "" {
		t.Fatalf("pre-connect sharpText444 failed: session=%v localPref=%v toast=%q, want (true, true, empty)", cs.sharpText444, a.localPrefs.SharpText444, cs.sessionToastText)
	}
}

func TestAgentFallbackCodecShrinkReconcilesPreferenceAndRevertsDefaultCodec(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	desktopVideoCodecsMu.Lock()
	prevLoaded := desktopVideoCodecsLoaded
	prevList := append([]protocol.VideoCodec(nil), desktopVideoCodecsList...)
	desktopVideoCodecsLoaded = true
	desktopVideoCodecsList = []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9, protocol.VideoCodecVP8}
	desktopVideoCodecsMu.Unlock()
	t.Cleanup(func() {
		desktopVideoCodecsMu.Lock()
		desktopVideoCodecsLoaded = prevLoaded
		desktopVideoCodecsList = prevList
		desktopVideoCodecsMu.Unlock()
	})

	// 1) reconcileVideoCodecIndex with 5-codec choices must reconcile away from dropped or native-blocked codecs.
	csRec := &controllerSession{
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		preferredVideoCodec:   protocol.VideoCodecHEVC,
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecHEVC),
	}
	csRec.reconcileVideoCodecIndex(protocol.VideoCodecAV1)
	if csRec.preferredVideoCodec != protocol.VideoCodecAV1 || csRec.videoCodecIndex != uiVideoCodecIndex(protocol.VideoCodecAV1) {
		t.Fatalf("reconcileVideoCodecIndex dropped HEVC -> got (%q, %d), want (av1, %d)", csRec.preferredVideoCodec, csRec.videoCodecIndex, uiVideoCodecIndex(protocol.VideoCodecAV1))
	}

	csBlocked := &controllerSession{
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9},
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		preferredVideoCodec:   protocol.VideoCodecHEVC,
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecHEVC),
	}
	csBlocked.markNativeDecodeBlocked(protocol.VideoCodecHEVC)
	// codecUIState and effectiveSelectedOrActiveCodec must move selection off native-blocked HEVC.
	if got := csBlocked.effectiveSelectedOrActiveCodec(); got != protocol.VideoCodecAV1 {
		t.Fatalf("effectiveSelectedOrActiveCodec with native-blocked HEVC = %q, want av1", got)
	}
	optsBlocked, _, selBlocked, _ := csBlocked.codecUIState()
	if selBlocked != uiVideoCodecIndex(protocol.VideoCodecAV1) || !optsBlocked[uiVideoCodecIndex(protocol.VideoCodecHEVC)].Disabled {
		t.Fatalf("codecUIState with native-blocked HEVC: sel=%d hevcDisabled=%v, want (%d, true)", selBlocked, optsBlocked[uiVideoCodecIndex(protocol.VideoCodecHEVC)].Disabled, uiVideoCodecIndex(protocol.VideoCodecAV1))
	}
	csBlocked.reconcileVideoCodecIndex(protocol.VideoCodecAV1)
	if csBlocked.preferredVideoCodec != protocol.VideoCodecAV1 || csBlocked.videoCodecIndex != uiVideoCodecIndex(protocol.VideoCodecAV1) {
		t.Fatalf("reconcileVideoCodecIndex native-blocked HEVC -> got (%q, %d), want (av1, %d)", csBlocked.preferredVideoCodec, csBlocked.videoCodecIndex, uiVideoCodecIndex(protocol.VideoCodecAV1))
	}

	// 1b) triggerNativeOnlyCodecFallback on [hevc, vp9, vp8] (NO AV1 negotiated) must fall back
	//     to negotiated VP9 (never unnegotiated AV1!) and mark HEVC native-blocked.
	aFB := newSettingsTestApp(appearanceDark)
	t.Cleanup(func() { aFB.quitting.Store(true) })
	aFB.user = client.User{}
	aFB.accountPrefs.DefaultCodec = string(protocol.VideoCodecHEVC)
	csFB := &controllerSession{
		app:                   aFB,
		id:                    "fallback-negotiated-only",
		activeVideoCodec:      protocol.VideoCodecHEVC,
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecVP9, protocol.VideoCodecVP8},
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		hardwareDecodeBlocked: make(map[protocol.VideoCodec]bool),
	}
	csFB.triggerNativeOnlyCodecFallback(0, protocol.VideoCodecHEVC, "d3d11va failed")
	if !csFB.isNativeDecodeBlocked(protocol.VideoCodecHEVC) {
		t.Fatal("triggerNativeOnlyCodecFallback did not mark HEVC as native-decode-blocked")
	}
	if aFB.accountPrefs.DefaultCodec != string(protocol.VideoCodecVP9) {
		t.Fatalf("DefaultCodec after HEVC fallback without AV1 = %q, want vp9 (must not pick unnegotiated av1)", aFB.accountPrefs.DefaultCodec)
	}
	if gotAvail := csFB.availableVideoCodecs(); len(gotAvail) != 2 || gotAvail[0] != protocol.VideoCodecVP9 || gotAvail[1] != protocol.VideoCodecVP8 {
		t.Fatalf("availableVideoCodecs after HEVC block = %v, want [vp9 vp8]", gotAvail)
	}

	// 2) ControlVideoStatus shrinking Codecs (dropping HEVC while active stays AV1):
	//    must reconcile preferredVideoCodec/videoCodecIndex AND roll back persisted DefaultCodec.
	a := newSettingsTestApp(appearanceDark)
	t.Cleanup(func() { a.quitting.Store(true) })
	a.user = client.User{}
	a.accountPrefs.DefaultCodec = string(protocol.VideoCodecHEVC)
	a.settingsCodecIdx = codecIndex(string(protocol.VideoCodecHEVC))

	cs := &controllerSession{
		app:                   a,
		id:                    "agent-shrink-same-active",
		activeVideoCodec:      protocol.VideoCodecAV1,
		preferredVideoCodec:   protocol.VideoCodecHEVC,
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9},
		agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9},
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecHEVC),
	}
	raw, err := json.Marshal(protocol.ControlMessage{
		Type:   protocol.ControlVideoStatus,
		Codec:  protocol.VideoCodecAV1,
		Codecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
	})
	if err != nil {
		t.Fatalf("marshal ControlVideoStatus: %v", err)
	}
	cs.handleControl(raw)
	cs.mu.Lock()
	gotPref, gotIdx := cs.preferredVideoCodec, cs.videoCodecIndex
	cs.mu.Unlock()
	if gotPref != protocol.VideoCodecAV1 || gotIdx != uiVideoCodecIndex(protocol.VideoCodecAV1) {
		t.Fatalf("ControlVideoStatus shrink did not reconcile preference: pref=%q idx=%d, want (av1, %d)", gotPref, gotIdx, uiVideoCodecIndex(protocol.VideoCodecAV1))
	}
	if a.accountPrefs.DefaultCodec != string(protocol.VideoCodecAV1) {
		t.Fatalf("ControlVideoStatus shrink did not roll back DefaultCodec: got %q, want av1", a.accountPrefs.DefaultCodec)
	}

	// 3) ControlVideoStatus shrinking Codecs when active switches HEVC -> AV1:
	//    must adopt AV1 AND roll back DefaultCodec from hevc -> av1.
	a.accountPrefs.DefaultCodec = string(protocol.VideoCodecHEVC)
	csSwitch := &controllerSession{
		app:                   a,
		id:                    "agent-shrink-active-switch",
		activeVideoCodec:      protocol.VideoCodecHEVC,
		preferredVideoCodec:   protocol.VideoCodecHEVC,
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9},
		agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9},
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecHEVC),
	}
	csSwitch.handleControl(raw)
	csSwitch.mu.Lock()
	switchPref, switchIdx := csSwitch.preferredVideoCodec, csSwitch.videoCodecIndex
	csSwitch.mu.Unlock()
	if switchPref != protocol.VideoCodecAV1 || switchIdx != uiVideoCodecIndex(protocol.VideoCodecAV1) {
		t.Fatalf("ControlVideoStatus fallback switch did not adopt AV1: pref=%q idx=%d", switchPref, switchIdx)
	}
	if a.accountPrefs.DefaultCodec != string(protocol.VideoCodecAV1) {
		t.Fatalf("ControlVideoStatus fallback switch did not roll back DefaultCodec: got %q, want av1", a.accountPrefs.DefaultCodec)
	}

	// 4) Unrelated DefaultCodec that was NOT in prevNegotiated must NOT be clobbered when another codec drops.
	a.accountPrefs.DefaultCodec = string(protocol.VideoCodecHEVC)
	csUnrelated := &controllerSession{
		app:                   a,
		id:                    "agent-shrink-unrelated-default",
		activeVideoCodec:      protocol.VideoCodecVP9,
		preferredVideoCodec:   protocol.VideoCodecAV1,
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9},
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecAV1),
	}
	rawDropAV1, err := json.Marshal(protocol.ControlMessage{
		Type:   protocol.ControlVideoStatus,
		Codec:  protocol.VideoCodecVP9,
		Codecs: []protocol.VideoCodec{protocol.VideoCodecVP9},
	})
	if err != nil {
		t.Fatalf("marshal ControlVideoStatus(drop av1): %v", err)
	}
	csUnrelated.handleControl(rawDropAV1)
	csUnrelated.mu.Lock()
	unrelatedPref := csUnrelated.preferredVideoCodec
	csUnrelated.mu.Unlock()
	if a.accountPrefs.DefaultCodec != string(protocol.VideoCodecHEVC) {
		t.Fatalf("unrelated DefaultCodec clobbered to %q, want hevc", a.accountPrefs.DefaultCodec)
	}
	if unrelatedPref != protocol.VideoCodecVP9 {
		t.Fatalf("preferredVideoCodec = %q, want vp9 after AV1 dropped", unrelatedPref)
	}

	// 5) ControlVideoStatus with Codec=auto (video stopped) must NOT overwrite preferredVideoCodec to AV1.
	csStopped := &controllerSession{
		app:                   a,
		id:                    "agent-video-stopped",
		activeVideoCodec:      protocol.VideoCodecVP9,
		preferredVideoCodec:   protocol.VideoCodecVP9,
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecVP9, protocol.VideoCodecVP8},
		agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecVP9, protocol.VideoCodecVP8},
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecVP9),
	}
	rawStopped, err := json.Marshal(protocol.ControlMessage{
		Type:   protocol.ControlVideoStatus,
		Codec:  protocol.VideoCodecAuto,
		Codecs: []protocol.VideoCodec{protocol.VideoCodecVP9, protocol.VideoCodecVP8},
	})
	if err != nil {
		t.Fatalf("marshal ControlVideoStatus(stopped): %v", err)
	}
	csStopped.handleControl(rawStopped)
	csStopped.mu.Lock()
	stoppedPref := csStopped.preferredVideoCodec
	csStopped.mu.Unlock()
	if stoppedPref != protocol.VideoCodecVP9 {
		t.Fatalf("ControlVideoStatus(Codec=auto) corrupted preferredVideoCodec to %q, want vp9", stoppedPref)
	}
}

func TestConcurrentVideoCodecPreferenceAccessHasNoDataRace(t *testing.T) {
	cs := &controllerSession{
		negotiatedVideoCodecs: []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9, protocol.VideoCodecVP8},
		agentVideoCodecs:      []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9, protocol.VideoCodecVP8},
		activeVideoCodec:      protocol.VideoCodecVP9,
		preferredVideoCodec:   protocol.VideoCodecVP9,
		videoCodecChoices:     allDesktopUIVideoCodecs(),
		videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodecVP9),
	}

	const iters = 200
	var wg sync.WaitGroup
	wg.Add(7)
	go func() {
		defer wg.Done()
		codecs := []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecHEVC, protocol.VideoCodecVP9, protocol.VideoCodecVP8}
		for i := 0; i < iters; i++ {
			cs.adoptActiveVideoCodec(codecs[i%len(codecs)])
		}
	}()
	go func() {
		defer wg.Done()
		codecs := []protocol.VideoCodec{protocol.VideoCodecAV1, protocol.VideoCodecVP9}
		for i := 0; i < iters; i++ {
			cs.reconcileVideoCodecIndex(codecs[i%len(codecs)])
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < iters; i++ {
			_, _, _, _ = cs.codecUIState()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < iters; i++ {
			_ = cs.currentVideoCodecPreference()
		}
	}()
	go func() {
		defer wg.Done()
		idxs := []int{uiVideoCodecIndex(protocol.VideoCodecAV1), uiVideoCodecIndex(protocol.VideoCodecVP9)}
		for i := 0; i < iters; i++ {
			cs.applyVideoCodecChoice(idxs[i%len(idxs)])
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < iters; i++ {
			cs.setSharpText444(i%2 == 0)
			_ = cs.sharpText444Enabled()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < iters; i++ {
			_ = cs.effectiveSharpText444()
		}
	}()
	wg.Wait()
}
