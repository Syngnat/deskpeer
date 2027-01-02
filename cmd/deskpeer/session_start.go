package main

import (
	"context"
	"log"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/buildinfo"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/natprobe"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/unattended"
)

func (a *app) startSessionInTab(params sessionStartParams) {
	if a == nil {
		return
	}
	wantViewOnly := params.viewOnly || a.connectViewOnly
	a.connectViewOnly = false
	guestMode := params.forceGuestMode || a.guestMode
	clearPendingGuest := func() {
		if !params.forceGuestMode && a.guestMode {
			a.guestMode = false
			a.guestTarget = client.Device{}
			a.guestClient = nil
			a.guestLocalID = ""
			a.guestSessionPIN = ""
		}
	}
	if a.user.ID == "" && !guestMode {
		return
	}
	var device client.Device
	var ok bool
	if params.targetOverride != nil && params.targetOverride.ID != "" {
		device = *params.targetOverride
		ok = true
	} else {
		targetID := a.selected
		if params.targetID != "" {
			targetID = params.targetID
		}
		device, ok = a.selectedDeviceByID(targetID)
	}
	if !ok {
		clearPendingGuest()
		a.err = tr("Select a device first.")
		return
	}
	if !a.canConnectTarget(device) {
		clearPendingGuest()
		return
	}
	if a.quitting.Load() {
		clearPendingGuest()
		return
	}

	sessionKind := protocol.NormalizeSessionKind(params.sessionKind)
	if params.replaceTabID == "" {
		focusExisting, blockedMsg, warnMsg := a.checkNewTabPolicy(device, sessionKind)
		if focusExisting != nil {
			clearPendingGuest()
			a.activateSessionTab(focusExisting.id)
			a.ensureSessionWindow("DeskPeer — " + focusExisting.targetName)
			if blockedMsg != "" {
				a.showToast(blockedMsg, badgeAccent)
				focusExisting.showSessionToast(blockedMsg, badgeAccent)
			}
			return
		}
		if blockedMsg != "" {
			clearPendingGuest()
			a.err = blockedMsg
			a.showToast(blockedMsg, badgeDanger)
			return
		}
		if warnMsg != "" {
			a.showToast(warnMsg, badgeAccent)
		}
	}

	useUnattended, pin, normalizeWorkbench := resolveSessionUnattended(
		guestMode, a.guestSessionPIN, params.attempt, params.unattended, params.pinOverride, a.unattendedConnect, a.unattendedPassword,
	)
	if normalizeWorkbench {
		a.unattendedPassword = pin
	}
	a.sessionAuthErr = ""
	if useUnattended {
		if pin == "" {
			clearPendingGuest()
			a.sessionAuthErr = trf("Enter the device's %d-digit unattended PIN.", unattended.PINLength)
			a.err = a.sessionAuthErr
			return
		}
		if err := unattended.ValidatePIN(pin); err != nil {
			clearPendingGuest()
			a.sessionAuthErr = trf("Unattended PIN must be exactly %d digits.", unattended.PINLength)
			a.err = a.sessionAuthErr
			return
		}
		if device.PublicKey == "" {
			clearPendingGuest()
			a.sessionAuthErr = tr("This device has no encryption key. Sign in again on the target PC.")
			a.err = a.sessionAuthErr
			return
		}
	} else {
		pin = ""
	}

	a.err = ""
	initialStatus := "Preparing session…"
	if params.initialStatus != "" {
		initialStatus = params.initialStatus
	}
	forceRelay := params.forceRelayState || envFlag("DESKPEER_FORCE_TURN") || a.transportMode == 1
	p2pOnly := !forceRelay
	previewOwner := a.user.Email
	guestLocalID := params.guestLocalID
	if guestMode && guestLocalID == "" {
		guestLocalID = a.guestLocalID
	}
	var sessionClient *client.Client
	if guestMode {
		if params.guestClient != nil {
			sessionClient = params.guestClient
		} else {
			sessionClient = a.guestClient
			// Detach guest client from workbench so dialing another guest code
			// allocates a clean independent client without wiping this tab's token.
			a.guestClient = nil
			a.guestMode = false
			a.guestLocalID = ""
			a.guestSessionPIN = ""
		}
		if sessionClient == nil {
			sessionClient = a.apiClient()
		}
	} else {
		sessionClient = a.apiClient()
	}
	userID := a.user.ID
	requestedChannels := a.preConnectChannels
	quickPermMode := a.quickPermissionMode
	requestedMonitor := a.selectedMonitorIdx
	initialShellID := a.pendingShellID
	a.pendingShellID = ""
	preferredCodec := protocol.NormalizeVideoCodec(protocol.VideoCodec(strings.ToLower(strings.TrimSpace(a.accountPrefs.DefaultCodec))))
	requestedPerms := protocol.AllPermissions()
	if !requestedChannels.Input {
		requestedPerms.Mouse = false
		requestedPerms.Keyboard = false
		requestedPerms.Terminal = false
	}
	if !requestedChannels.Clipboard {
		requestedPerms.Clipboard = false
		requestedPerms.ClipboardFiles = false
	}
	if !requestedChannels.FileTransfer {
		requestedPerms.Files = false
		requestedPerms.ClipboardFiles = false
	}
	if !requestedChannels.Audio {
		requestedPerms.AudioSystem = false
		requestedPerms.AudioMic = false
	}
	if guestMode {
		switch quickPermMode {
		case 1:
			requestedPerms = protocol.Permissions{Screen: true}
		case 2:
			requestedPerms = protocol.Permissions{Screen: true, Files: true}
		}
	}
	requestedPerms.Screen = true

	initialCodec := normalizePreferredVideoCodec(preferredCodec)
	initialCodecIdx := uiVideoCodecIndex(initialCodec)
	initialMonitor := -1
	if requestedMonitor > 0 {
		initialMonitor = requestedMonitor
	}
	started := time.Now()
	sessionID := protocol.NewID()
	sysPlayer, micPlayer := newSessionAudioPlayers(sessionKind)
	connectCtx, connectCancel := context.WithTimeout(context.Background(), 45*time.Second)

	cs := &controllerSession{
		app: a, id: sessionID, targetID: device.ID, targetName: device.Name, targetPlatform: device.Platform, targetPublicKey: device.PublicKey,
		guestMode: guestMode, guestClient: sessionClient, forceRelay: forceRelay, p2pOnly: p2pOnly, p2pRetryAttempt: params.attempt,
		unattendedPIN: pin, userID: userID, startedAt: started, initialShellID: initialShellID, connectCancel: connectCancel,
		status: initialStatus, agent: newSessionAgentStateForKind(sessionKind), term: newSessionTerminalStateForKind(sessionKind, initialShellID),
		fileMgr:         newSessionFileManager(sessionKind == protocol.SessionKindFiles),
		selectedMonitor: initialMonitor, videoFPSIndex: -1, videoCodecIndex: initialCodecIdx, videoCodecChoices: allDesktopUIVideoCodecs(),
		preferredVideoCodec: initialCodec, activeVideoCodec: protocol.VideoCodecAuto,
		videoTracks: make(map[protocol.VideoCodec]*webrtc.TrackRemote), videoReceivers: make(map[protocol.VideoCodec]*webrtc.RTPReceiver),
		videoFrames: make(chan *decodedVideoFrame, 2), videoFree: make(chan []byte, 3),
		actualPanX: 0.5, actualPanY: 0.5,
		textKeys: make(map[uint32]bool), heldKeys: make(map[heldKey]bool), suppressedShortcutKeys: make(map[uint32]bool), heldButtons: make(map[string]bool),
		lastPointerX: 0.5, lastPointerY: 0.5, sharpText444: a.localPrefs.SharpText444,
		swapCmdCtrl:     resolveSwapCmdCtrl(a.shortcutPrefs().CrossOSKeyMap, runtime.GOOS, device.Platform),
		clipboardWakeCh: make(chan struct{}, 1), done: make(chan struct{}),
		systemPlayer: sysPlayer, micPlayer: micPlayer, previewOwner: previewOwner,
		decoderMode: normalizeDesktopDecoderMode(a.localPrefs.DecoderMode), hardwareDecodeBlocked: make(map[protocol.VideoCodec]bool),
	}
	cs.localViewOnly.Store(wantViewOnly)
	cs.showLocalCursor.Store(a.effectiveShowLocalCursor())
	cs.localIME.Store(normalizeIMEInputMode(a.localPrefs.IMEInputMode) == imeInputModeLocal)
	cs.connecting.Store(true)
	// Mirror fileMgr into the atomic pointer so isFileManagerOpen/isFilesMode can
	// run on the per-frame video hot path without taking cs.mu.
	if cs.fileMgr != nil {
		cs.fileMgrPtr.Store(cs.fileMgr)
	}
	if cwd := strings.TrimSpace(params.initialCwd); cwd != "" {
		if cs.term != nil {
			cs.term.mu.Lock()
			cs.term.desiredCwd = cwd
			cs.term.mu.Unlock()
		}
		if cs.fileMgr != nil {
			cs.fileMgr.mu.Lock()
			cs.fileMgr.initialCwd = cwd
			cs.fileMgr.mu.Unlock()
		}
	}
	cs.audioSystemOn.Store(requestedPerms.AudioSystem && !cs.isNonDesktopMode())
	cs.audioMicOn.Store(false)
	cs.clipboardSyncEnabled.Store(requestedPerms.Clipboard && !cs.isNonDesktopMode())
	initLock := a.effectiveGlobalAutoLockOnDisconnect()
	if params.initialLockOnDisconnect != nil {
		initLock = *params.initialLockOnDisconnect
	}
	cs.lockOnDisconnect.Store(!cs.isNonDesktopMode() && requestedPerms.Keyboard && initLock)
	cs.permissions = requestedPerms
	cs.applyAgentReconnectFromParams(params)
	cs.initDesktopBitmap()
	if !cs.isNonDesktopMode() {
		cs.initNativePresenterBridge()
	}

	a.unattendedPassword = ""
	a.sessionAuthErr = ""
	a.busy = false
	a.status = "Session connecting"
	wasActive := a.addSessionTab(cs, params.replaceTabID)
	if wasActive && (params.agentReconnectAttempt == 0 || a.sessionWin.Load() == nil) {
		a.ensureSessionWindow("DeskPeer — " + device.Name)
	}

	go a.dialSessionTab(connectCtx, connectCancel, cs, device, guestMode, guestLocalID, userID, sessionClient, sessionKind, requestedPerms, initialCodec, initialMonitor, pin, previewOwner, forceRelay, p2pOnly)
}

func (a *app) dialSessionTab(
	ctx context.Context,
	cancel context.CancelFunc,
	cs *controllerSession,
	device client.Device,
	guestMode bool,
	guestLocalID string,
	userID string,
	sessionClient *client.Client,
	sessionKind string,
	requestedPerms protocol.Permissions,
	initialCodec protocol.VideoCodec,
	initialMonitor int,
	pin string,
	previewOwner string,
	forceRelay bool,
	p2pOnly bool,
) {
	defer cancel()
	failTab := func(err error) {
		if cs.closed.Load() || a.quitting.Load() {
			return
		}
		if cs.tryScheduleAgentAutoReconnect("dial failed") {
			return
		}
		cs.failActiveSession(readableError(err), "Session failed")
	}

	localID, err := a.ensureLocalDeviceWith(ctx, guestMode, guestLocalID, userID)
	if err != nil && !guestMode && sessionInvalid(err) {
		if refreshErr := a.refreshAccessToken(ctx); refreshErr == nil {
			localID, err = a.ensureLocalDeviceWith(ctx, guestMode, guestLocalID, userID)
		}
	}
	if err != nil {
		failTab(err)
		return
	}
	if cs.closed.Load() || ctx.Err() != nil {
		return
	}
	cs.mu.Lock()
	cs.localID = localID
	cs.mu.Unlock()
	log.Printf("session %s local device ready after %s", cs.id, time.Since(cs.startedAt))

	creds, err := sessionClient.ICE(ctx)
	if err != nil && !guestMode && sessionInvalid(err) {
		if refreshErr := a.refreshAccessToken(ctx); refreshErr == nil {
			creds, err = sessionClient.ICE(ctx)
		}
	}
	var chosenTURNHost string
	if err == nil {
		creds = client.OverrideTurnIP(creds, os.Getenv("DESKPEER_TURN_IP"))
		creds = client.RepairFakeTurnDNS(creds)
		creds, chosenTURNHost = a.resolveTURNForSession(ctx, creds, forceRelay)
	}
	if err != nil {
		failTab(err)
		return
	}
	if cs.closed.Load() || ctx.Err() != nil {
		return
	}
	cs.mu.Lock()
	cs.turnHost = chosenTURNHost
	cs.mu.Unlock()
	log.Printf("session %s ICE credentials ready after %s (urls=%d force_turn=%t p2p_only=%t ice_urls=%v)", cs.id, time.Since(cs.startedAt), len(creds.URLs), forceRelay, p2pOnly, creds.URLs)
	if !forceRelay {
		go natprobe.Default().WarmUp(context.Background(), creds.URLs)
	}
	// Round-2 lifecycle fix: overlap the NAT probe with the signaling connect
	// instead of paying it serially right before NewWithOptions. The result only
	// feeds the LocalNATType hint, so starting it here and joining later is
	// behavior-preserving; the 1.2s cap still bounds the join.
	natProbeCh := make(chan natprobe.Result, 1)
	if !forceRelay {
		go func() {
			natProbeCh <- natprobe.Default().WaitOrCached(ctx, creds.URLs, 1200*time.Millisecond)
		}()
	}

	var (
		muxInbox <-chan protocol.Envelope
		muxDrop  <-chan struct{}
		shared   bool
	)
	if !guestMode {
		mux := a.ensureSignalMux()
		if err := mux.EnsureConnected(ctx, localID); err != nil {
			failTab(err)
			return
		}
		muxInbox, muxDrop = mux.Register(cs.id)
		cs.mu.Lock()
		if cs.closed.Load() || ctx.Err() != nil {
			cs.mu.Unlock()
			mux.Unregister(cs.id)
			return
		}
		cs.useSharedSignal = true
		shared = true
		cs.mu.Unlock()
	} else {
		ws, err := sessionClient.DialSignal(ctx)
		if err != nil {
			failTab(err)
			return
		}
		if cs.closed.Load() || ctx.Err() != nil {
			_ = ws.Close()
			return
		}
		hello, err := protocol.NewEnvelope(protocol.TypeClientHello, "", localID, "", protocol.ClientHelloPayload{
			Platform:     runtime.GOOS,
			DeviceName:   "DeskPeer Controller",
			AppVersion:   buildinfo.NormalizeVersion(appVersion()),
			Capabilities: []string{"screen", "input", "clipboard", "files", "audio-system", "audio-mic"},
		})
		if err != nil || ws.Send(ctx, hello) != nil {
			_ = ws.Close()
			if err == nil {
				err = ctx.Err()
			}
			failTab(err)
			return
		}
		cs.mu.Lock()
		if cs.closed.Load() || ctx.Err() != nil {
			cs.mu.Unlock()
			_ = ws.Close()
			return
		}
		cs.ws = ws
		cs.mu.Unlock()
	}
	log.Printf("session %s signaling connected after %s (shared=%v)", cs.id, time.Since(cs.startedAt), shared)

	localNAT := natprobe.Result{Type: natprobe.TypeUnknown}
	if !forceRelay {
		// Join the overlapped probe started right after ICE credentials were
		// ready; on ctx cancellation fall through with TypeUnknown, which the old
		// serial path could also produce on timeout.
		select {
		case localNAT = <-natProbeCh:
		case <-ctx.Done():
		}
	}
	log.Printf("session %s local NAT probe: type=%s step=%d multi_ip=%v", cs.id, localNAT.Type, localNAT.PortStep, localNAT.IsMultiIP())
	peer, err := session.NewWithOptions(creds, session.Options{ForceRelay: forceRelay, P2POnly: p2pOnly, Logger: slog.Default(), LocalNATType: localNAT.Type})
	if err != nil {
		failTab(err)
		return
	}
	channels, err := peer.OpenChannels()
	if err != nil {
		_ = peer.Close()
		failTab(err)
		return
	}
	cs.mu.Lock()
	if cs.closed.Load() || ctx.Err() != nil {
		cs.mu.Unlock()
		_ = peer.Close()
		cs.closeSignalingSync(300 * time.Millisecond)
		return
	}
	cs.peer = peer
	cs.channels = *channels
	cs.localNATType = localNAT.Type
	cs.localNATStep = localNAT.PortStep
	cs.localNATMultiIP = localNAT.IsMultiIP()
	cs.mu.Unlock()

	cs.bindChannels()
	peer.OnTrack(func(track *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
		if session.IsFECTrack(track) {
			cs.attachVideoFECTrack(track)
			return
		}
		cs.attachVideoTrack(track, receiver)
	})
	peer.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		log.Printf("session %s peer state: %s", cs.id, state)
		switch state {
		case webrtc.PeerConnectionStateConnecting:
			cs.updateSessionUI(func() {
				if a.hasSession(cs) && !cs.mediaConnected.Load() {
					cs.status = "Connecting media…"
				}
			})
		case webrtc.PeerConnectionStateConnected:
			cs.connecting.Store(false)
			cs.mediaConnected.Store(true)
			cs.onAgentPeerConnected()
			cs.stopNegotiationTimeout()
			log.Printf("session %s media connected after %s", cs.id, time.Since(cs.startedAt))
			go func() {
				for attempt := 0; attempt < 10; attempt++ {
					pair, pairErr := peer.SelectedCandidatePair()
					if pairErr == nil && pair != nil && pair.Local != nil && pair.Remote != nil {
						cs.wanDirectActive.Store(isWANDirectCandidatePair(pair))
						label := pair.Local.Typ.String() + " ↔ " + pair.Remote.Typ.String()
						cs.mu.Lock()
						cs.pathLabel = label
						cs.mu.Unlock()
						log.Printf("session %s selected candidate pair: %s", cs.id, label)
						return
					}
					time.Sleep(200 * time.Millisecond)
				}
			}()
			cs.applyEffectiveAudioMute()
			a.tabsVersion.Add(1)
			cs.updateSessionUI(cs.applyConnectedStatus)
		case webrtc.PeerConnectionStateDisconnected:
			// Media is not flowing right now; let ICE try to recover instead of
			// letting the channel watchdog act on a dead link.
			cs.mediaConnected.Store(false)
		case webrtc.PeerConnectionStateFailed:
			cs.mediaConnected.Store(false)
			if cs.tryScheduleAgentAutoReconnect("peer state failed") {
				return
			}
			if cs.trySilentP2PRetry("peer state failed") {
				return
			}
			message := tr("WebRTC media connection failed. Check network or firewall settings on both devices.")
			if p2pOnly {
				cs.mu.Lock()
				diag := formatP2PNetDiagDetailed(cs.localNATType, cs.peerNATType, cs.localSrflxCands, cs.remoteSrflxCands, cs.localNATMultiIP, cs.localIPv6Cands, cs.remoteIPv6Cands)
				cs.mu.Unlock()
				message = tr("P2P connection failed. TURN is disabled; select TURN relay manually to retry.") + diag
			} else if forceRelay {
				message = tr("TURN relay connection failed. Check the relay or switch to P2P.")
			}
			cs.failActiveSession(message, "Session failed")
		case webrtc.PeerConnectionStateClosed:
			cs.mediaConnected.Store(false)
			if cs.tryScheduleAgentAutoReconnect("peer state closed") {
				return
			}
			cs.endActiveSessionWithNotice(tr("Remote connection closed unexpectedly."), "Connection lost", "Connection lost")
		}
	})
	peer.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		cs.mu.Lock()
		cs.lastICEState = state.String()
		cs.mu.Unlock()
		log.Printf("session %s ICE state: %s", cs.id, state)
	})
	peer.OnICECandidate(cs.onLocalICECandidate)
	peer.OnExtraICECandidate(cs.onExtraICECandidate)

	trusted := !guestMode && userID != "" && (!device.IsExternal() || device.IsTrustedExternal())
	if !guestMode && device.IsExternal() && !device.IsTrustedExternal() && pin == "" {
		if savedPIN := a.savedExternalDevicePIN(device.ID); savedPIN != "" {
			pin = savedPIN
		}
	}
	requestPayload, err := buildSessionRequestPayload(device, cs.id, localID, pin, trusted)
	if err != nil {
		failTab(err)
		return
	}
	cs.mu.Lock()
	cs.requestMode = requestPayload.Mode
	cs.mu.Unlock()
	requestPayload.VideoCodecs = desktopVideoCodecs()
	if !cs.isNonDesktopMode() {
		caps := desktopRequestVideoCaps()
		requestPayload.VideoCaps = &caps
	}
	requestPayload.VideoCodec = initialCodec
	requestPayload.RequestedPermissions = &requestedPerms
	if initialMonitor >= 0 {
		monCopy := initialMonitor
		requestPayload.MonitorIndex = &monCopy
	}
	cs.applySessionKindToRequest(sessionKind, &requestPayload)
	if cs.term != nil {
		cs.term.mu.Lock()
		if cwd := strings.TrimSpace(cs.term.desiredCwd); cwd != "" {
			requestPayload.InitialCwd = cwd
		}
		cs.term.mu.Unlock()
	}
	if requestPayload.InitialCwd == "" && cs.fileMgr != nil {
		cs.fileMgr.mu.Lock()
		if cwd := strings.TrimSpace(cs.fileMgr.initialCwd); cwd != "" {
			requestPayload.InitialCwd = cwd
		}
		cs.fileMgr.mu.Unlock()
	}
	if name := localHostName(); name != "" {
		requestPayload.ControllerName = name
	}
	requestPayload.ControllerOS = runtime.GOOS
	requestPayload.ControllerEmail = previewOwner
	requestPayload.Transport = protocol.SessionTransportP2P
	if forceRelay {
		requestPayload.Transport = protocol.SessionTransportTURN
		requestPayload.TURNHost = chosenTURNHost
	}
	if localNAT.Type != "" && localNAT.Type != natprobe.TypeUnknown {
		requestPayload.NATType = localNAT.Type
		requestPayload.NATPortStep = localNAT.PortStep
	}
	nextStatus := "Waiting for remote approval…"
	switch requestPayload.Mode {
	case protocol.SessionModeUnattended:
		nextStatus = "Negotiating unattended access…"
	case protocol.SessionModeTrusted:
		nextStatus = "Connecting directly…"
	}
	cs.updateSessionUI(func() {
		if a.hasSession(cs) && !cs.mediaConnected.Load() {
			cs.status = nextStatus
		}
	})

	if cs.closed.Load() || ctx.Err() != nil {
		return
	}
	if !cs.isNonDesktopMode() {
		go cs.videoDisplayLoop()
	}
	if shared {
		go cs.receiveMuxLoop(muxInbox, muxDrop)
	} else {
		go cs.receiveLoop()
	}
	go cs.telemetryLoop()

	if cs.closed.Load() || ctx.Err() != nil {
		return
	}
	if err := cs.sendSignal(protocol.TypeSessionRequest, requestPayload); err != nil {
		failTab(err)
		return
	}
	if !cs.closed.Load() && requestPayload.Mode != protocol.SessionModeAttended {
		cs.startRequestTimeout(sessionRequestTimeout)
	}
	log.Printf("session %s request sent after %s", cs.id, time.Since(cs.startedAt))
}
