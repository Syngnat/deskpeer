package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/guestcode"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func TestUnloggedBackgroundOpticalAnimationPausesDuringActiveRemoteSession(t *testing.T) {
	a := newTestWorkbenchApp(t, "en")
	a.user = client.User{}
	a.accountPrefs.ThemePreset = PresetID12T
	a.activeNav = navQuickConnect
	a.guestShare = guestcode.State{
		Code:      "123456789",
		ExpiresAt: time.Now().Add(5 * time.Minute).Unix(),
		UpdatedAt: time.Now().Unix(),
	}

	opts := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: false}}
	var draws int
	tt := ui.NewTesterWith(func(c *ui.Context) {
		draws++
		a.view(c)
	}, 1280, 800, opts)
	// Let any initial mount/page-transition springs settle (~600ms).
	tt.Advance(600 * time.Millisecond)
	if !tt.FramePending() {
		t.Fatal("idle 12T quickConnectView should keep its optical bridge animation running")
	}

	// 1. Active controller session (e.g. unlogged guest dialed a remote code and
	//    opened sessionWin while main window stayed open on navQuickConnect):
	//    main window MUST pause 60fps AnimationFrameRate so it never contends with
	//    sessionWin on MyGo's shared main UI thread and GPU compositor.
	cs := &controllerSession{app: a, id: "sess-guest-1", guestMode: true}
	a.session = cs
	a.sessions = []*controllerSession{cs}
	// One tick lets the armed optical repaint observe the paused state and disarm.
	tt.Advance(50 * time.Millisecond)
	if tt.FramePending() {
		t.Fatal("background 12T quickConnectView kept 60fps AnimationFrameRate active while a remote control session is open")
	}
	drawsBefore := draws
	tt.Advance(300 * time.Millisecond)
	if draws != drawsBefore || tt.FramePending() {
		t.Fatalf("background 12T quickConnectView kept redrawing during active session: extraDraws=%d pending=%v", draws-drawsBefore, tt.FramePending())
	}

	// 2. Host side being remotely controlled (manual attended approval pops main
	//    window on navQuickConnect on top of the captured desktop):
	//    main window MUST pause 60fps optical animation so DXGI/ScreenCaptureKit
	//    does not capture 60 dirty frames/sec nonstop on an idle host desktop.
	a.session = nil
	a.sessions = nil
	a.hostSessionActive = true
	tt.Frame()
	// Let hostSessionBanner's one-shot collapse mount spring settle (~350-400ms).
	tt.Advance(600 * time.Millisecond)
	if tt.FramePending() {
		t.Fatal("host 12T quickConnectView kept 60fps AnimationFrameRate active on captured desktop while hostSessionActive=true")
	}
	hostDrawsBefore := draws
	tt.Advance(300 * time.Millisecond)
	if draws != hostDrawsBefore || tt.FramePending() {
		t.Fatalf("host 12T quickConnectView kept redrawing during active host session: extraDraws=%d pending=%v", draws-hostDrawsBefore, tt.FramePending())
	}

	// 3. navLocalHost (miniOpticalBridge) and navWorkspace (opticalCorridor) must
	//    also pause during active remote sessions.
	a.activeNav = navLocalHost
	tt.Frame()
	tt.Advance(600 * time.Millisecond)
	if tt.FramePending() {
		t.Fatal("12T guestShareConsoleView miniOpticalBridge kept 60fps AnimationFrameRate active while hostSessionActive=true")
	}
	a.user = client.User{ID: "u-1", Email: "owner@example.com"}
	a.activeNav = navWorkspace
	tt.Frame()
	tt.Advance(600 * time.Millisecond)
	if tt.FramePending() {
		t.Fatal("12T workbenchView opticalCorridor kept 60fps AnimationFrameRate active while hostSessionActive=true")
	}

	// 4. Once the remote session ends, optical bridge animation cleanly resumes.
	a.user = client.User{}
	a.activeNav = navQuickConnect
	a.hostSessionActive = false
	tt.Frame()
	tt.Advance(600 * time.Millisecond)
	if !tt.FramePending() {
		t.Fatal("12T quickConnectView optical bridge animation did not resume after remote session ended")
	}

	// 5. Decorative 1 Hz guest-code countdown tick pauses while hostSessionActive
	//    is true so the captured host screen is not repainted every second.
	if a.shouldPauseGuestShareCountdown() {
		t.Fatal("idle app should allow guest share countdown tick")
	}
	a.hostSessionActiveAtomic.Store(true)
	if !a.shouldPauseGuestShareCountdown() {
		t.Fatal("active host session must pause decorative 1 Hz guest share countdown ticks")
	}
	a.hostSessionActiveAtomic.Store(false)
}

func TestUnloggedDefaultAV1PrefersHostHardwareHEVCWithoutClobberingExplicitAV1(t *testing.T) {
	setupSettingsTestLocale(t, "en")

	desktopVideoCodecsMu.Lock()
	prevLoaded := desktopVideoCodecsLoaded
	prevList := append([]protocol.VideoCodec(nil), desktopVideoCodecsList...)
	prevHW := desktopHardwareDevices
	prevNativeAV1 := desktopNativeAV1Decode
	desktopVideoCodecsLoaded = true
	desktopVideoCodecsList = []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264, protocol.VideoCodecVP9}
	desktopHardwareDevices = map[protocol.VideoCodec]string{
		protocol.VideoCodecHEVC: "d3d11va",
		protocol.VideoCodecH264: "d3d11va",
		protocol.VideoCodecAV1:  "d3d11va",
	}
	desktopNativeAV1Decode = true
	desktopVideoCodecsMu.Unlock()

	prevProbe := probeNativeDecoderFn
	probeNativeDecoderFn = func(codec media.Codec, chroma444 bool) (string, bool) {
		switch codec {
		case media.CodecHEVC, media.CodecH264, media.CodecAV1:
			return "d3d11va", true
		}
		return "", false
	}
	t.Cleanup(func() {
		probeNativeDecoderFn = prevProbe
		desktopVideoCodecsMu.Lock()
		desktopVideoCodecsLoaded = prevLoaded
		desktopVideoCodecsList = prevList
		desktopHardwareDevices = prevHW
		desktopNativeAV1Decode = prevNativeAV1
		desktopVideoCodecsMu.Unlock()
	})

	newPeerSession := func(t *testing.T, a *app, remoteCaps *protocol.VideoCodecCapabilities) *controllerSession {
		t.Helper()
		peer, err := session.NewWithOptions(client.ICECredentials{}, session.Options{P2POnly: true, DisableNATMap: true, DisableNATPunch: true})
		if err != nil {
			t.Fatalf("new peer: %v", err)
		}
		t.Cleanup(func() { _ = peer.Close() })
		cs := &controllerSession{
			app:                   a,
			id:                    "sess-codec-test",
			guestMode:             a.user.ID == "",
			peer:                  peer,
			preferredVideoCodec:   normalizePreferredVideoCodec(protocol.VideoCodec(a.accountPrefs.DefaultCodec)),
			videoCodecIndex:       uiVideoCodecIndex(protocol.VideoCodec(a.accountPrefs.DefaultCodec)),
			videoCodecChoices:     allDesktopUIVideoCodecs(),
			videoTracks:           make(map[protocol.VideoCodec]*webrtc.TrackRemote),
			videoReceivers:        make(map[protocol.VideoCodec]*webrtc.RTPReceiver),
			hardwareDecodeBlocked: make(map[protocol.VideoCodec]bool),
			done:                  make(chan struct{}),
		}
		cs.setRemoteVideoCaps(remoteCaps)
		return cs
	}

	agentCodecs := []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264, protocol.VideoCodecVP9}

	// 1. Fresh unlogged client (default "av1", never explicitly chosen) connecting
	//    to a host whose AV1 is CPU software (HardwareEncoders=[hevc, h264]):
	//    must automatically select hardware HEVC instead of CPU libsvtav1, while
	//    leaving accountPrefs.DefaultCodec intact.
	a := newTestWorkbenchApp(t, "en")
	a.user = client.User{}
	a.accountPrefs.DefaultCodec = string(protocol.VideoCodecAV1)
	softAV1Host := &protocol.VideoCodecCapabilities{
		HEVC444:          true,
		H264High:         true,
		HardwareEncoders: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecH264},
	}
	cs := newPeerSession(t, a, softAV1Host)
	if !cs.setupOfferVideoCodecs(agentCodecs) {
		t.Fatal("setupOfferVideoCodecs failed")
	}
	if cs.preferredVideoCodec != protocol.VideoCodecHEVC {
		t.Fatalf("unlogged default AV1 against software-AV1 host chose %s, want hevc (hardware)", cs.preferredVideoCodec)
	}
	if a.accountPrefs.DefaultCodec != string(protocol.VideoCodecAV1) {
		t.Fatalf("accountPrefs.DefaultCodec clobbered to %q, want av1", a.accountPrefs.DefaultCodec)
	}

	// 2. Same unlogged client against an RTX 40/50 host (HardwareEncoders includes
	//    AV1) with local hardware AV1 decode: keeps hardware AV1.
	hwAV1Host := &protocol.VideoCodecCapabilities{
		HEVC444:          true,
		H264High:         true,
		HardwareEncoders: []protocol.VideoCodec{protocol.VideoCodecHEVC, protocol.VideoCodecAV1, protocol.VideoCodecH264},
	}
	csHW := newPeerSession(t, a, hwAV1Host)
	if !csHW.setupOfferVideoCodecs(agentCodecs) {
		t.Fatal("setupOfferVideoCodecs failed")
	}
	if csHW.preferredVideoCodec != protocol.VideoCodecAV1 {
		t.Fatalf("unlogged default AV1 against hardware-AV1 host with local HW AV1 decode chose %s, want av1", csHW.preferredVideoCodec)
	}

	// 3. Unlogged client WITHOUT local hardware AV1 decode against hardware-AV1
	//    host: prefers hardware HEVC so Route B zero-copy Direct Display works.
	desktopVideoCodecsMu.Lock()
	delete(desktopHardwareDevices, protocol.VideoCodecAV1)
	desktopNativeAV1Decode = false
	desktopVideoCodecsMu.Unlock()
	probeNativeDecoderFn = func(codec media.Codec, chroma444 bool) (string, bool) {
		if codec == media.CodecHEVC || codec == media.CodecH264 {
			return "d3d11va", true
		}
		return "", false
	}
	csNoLocalAV1 := newPeerSession(t, a, hwAV1Host)
	if !csNoLocalAV1.setupOfferVideoCodecs(agentCodecs) {
		t.Fatal("setupOfferVideoCodecs failed")
	}
	if csNoLocalAV1.preferredVideoCodec != protocol.VideoCodecHEVC {
		t.Fatalf("unlogged default AV1 without local HW AV1 decode chose %s, want hevc", csNoLocalAV1.preferredVideoCodec)
	}

	// 4. Explicit user choice of AV1 (via applyVideoCodecChoice) must still be
	//    honored on a software-AV1 host, AND when HostVideoStats reports software
	//    AV1 starvation on startup, maybeOpenSoftwareAV1Prompt must open the
	//    one-click HEVC switch modal automatically.
	csExplicit := newPeerSession(t, a, softAV1Host)
	csExplicit.negotiatedVideoCodecs = agentCodecs
	csExplicit.agentVideoCodecs = agentCodecs
	csExplicit.resolutionPresets = []protocol.ResolutionPreset{{Name: "1440p", Width: 2560, Height: 1440}}
	csExplicit.videoResolutionIndex = 0
	csExplicit.videoFPSIndex = protocol.FPSIndex(60)
	csExplicit.applyVideoCodecChoice(uiVideoCodecIndex(protocol.VideoCodecAV1))

	csAfterExplicit := newPeerSession(t, a, softAV1Host)
	if !csAfterExplicit.setupOfferVideoCodecs(agentCodecs) {
		t.Fatal("setupOfferVideoCodecs after explicit AV1 failed")
	}
	if csAfterExplicit.preferredVideoCodec != protocol.VideoCodecAV1 {
		t.Fatalf("explicitly chosen AV1 was overridden to %s, want av1", csAfterExplicit.preferredVideoCodec)
	}

	csAfterExplicit.resolutionPresets = []protocol.ResolutionPreset{{Name: "1440p", Width: 2560, Height: 1440}}
	csAfterExplicit.videoResolutionIndex = 0
	csAfterExplicit.videoFPSIndex = protocol.FPSIndex(60)
	csAfterExplicit.activeVideoCodec = protocol.VideoCodecAV1
	csAfterExplicit.updateHostVideoStats(&protocol.HostVideoStats{
		Encoder:   "libsvtav1/fast",
		EncodeFPS: 24.0,
		TargetFPS: 60,
	})
	if !csAfterExplicit.codecPrompt.open {
		t.Fatal("severe software AV1 frame starvation (24/60 fps) in HostVideoStats did not open HEVC switch prompt")
	}
}

func TestActiveGuestSessionCanProbeTURNNodes(t *testing.T) {
	var iceHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/guest/ice" {
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer guest-tok-123" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		iceHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(client.ICECredentials{
			URLs: []string{"turn:127.0.0.1:3478?transport=udp"},
			TurnNodes: []client.TURNNode{{
				Host:    "127.0.0.1",
				Label:   "Guest Test Relay",
				URLs:    []string{"turn:127.0.0.1:3478?transport=udp"},
				MaxKbps: 100000,
			}},
			Username:   "u",
			Credential: "c",
			ExpiresAt:  time.Now().Add(time.Hour).Unix(),
		})
	}))
	defer srv.Close()

	a, drain := makeTestAppWithUpdateQueue(t, appearanceLight)
	a.user = client.User{}
	a.guestMode = false
	a.guestClient = nil

	guestAPI := client.New(srv.URL)
	guestAPI.SetTokens("guest-tok-123", "")
	guestAPI.SetGuestSignal(true)

	cs := &controllerSession{
		app:         a,
		id:          "sess-guest-turn",
		guestMode:   true,
		guestClient: guestAPI,
	}
	a.session = cs
	a.sessions = []*controllerSession{cs}

	a.refreshTURNNodesAsync(true)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		a.turnNodesMu.RLock()
		busy := a.turnProbeBusy
		nodes := len(a.turnNodes)
		a.turnNodesMu.RUnlock()
		if !busy && (iceHits.Load() > 0 || nodes > 0) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if iceHits.Load() == 0 {
		t.Fatal("refreshTURNNodesAsync ignored active guest session client after a.guestMode was cleared")
	}
	a.turnNodesMu.RLock()
	nodeCount := len(a.turnNodes)
	a.turnNodesMu.RUnlock()
	if nodeCount != 1 {
		t.Fatalf("discovered TURN nodes during active guest session = %d, want 1", nodeCount)
	}
}
