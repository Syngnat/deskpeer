package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/natprobe"
	"syngnat.top/deskpeer/internal/portforward"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/securemsg"
	"syngnat.top/deskpeer/internal/session"
)

func (m *portForwardManager) startStandaloneTunnel(device client.Device, forceRelay bool) {
	if m == nil || m.app == nil {
		return
	}
	a := m.app
	userID := a.user.ID
	userEmail := a.user.Email
	if userID == "" {
		errorTunnel := &pfDeviceTunnel{
			deviceID: device.ID,
			device:   device,
			state:    pfTunnelError,
			errText:  tr("Sign in to establish a standalone port-forwarding tunnel."),
		}
		m.mu.Lock()
		prev := m.tunnels[device.ID]
		m.tunnels[device.ID] = errorTunnel
		m.mu.Unlock()
		if prev != nil {
			m.teardownTunnel(prev)
		}
		m.notifyUI()
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	sessionID := protocol.NewID()
	transportLbl := "P2P"
	if forceRelay {
		transportLbl = "TURN"
	}
	tunnel := &pfDeviceTunnel{
		deviceID:       device.ID,
		device:         device,
		state:          pfTunnelConnecting,
		mode:           pfModeStandalone,
		transportLabel: transportLbl,
		sessionID:      sessionID,
		forceRelay:     forceRelay,
		cancelDial:     cancel,
	}

	m.mu.Lock()
	if cur := m.tunnels[device.ID]; cur != nil && cur.mode == pfModeStandalone && cur.state == pfTunnelConnecting && cur.forceRelay == forceRelay {
		m.mu.Unlock()
		cancel()
		return
	}
	prev := m.tunnels[device.ID]
	m.tunnels[device.ID] = tunnel
	m.mu.Unlock()
	if prev != nil {
		m.teardownTunnel(prev)
	}
	m.notifyUI()

	go m.dialStandaloneTunnel(ctx, cancel, tunnel, device, forceRelay, userID, userEmail)
}

func (m *portForwardManager) dialStandaloneTunnel(ctx context.Context, cancelDial context.CancelFunc, tunnel *pfDeviceTunnel, device client.Device, forceRelay bool, userID, userEmail string) {
	a := m.app
	p2pOnly := !forceRelay
	sessionClient := a.apiClient()

	var (
		cleanupOnce sync.Once
		peer        *session.Peer
		signalMux   *accountSignalMux
		localID     string
		sigMu       sync.Mutex
	)

	sendSignal := func(msgType protocol.Type, payload any) error {
		sigMu.Lock()
		mux := signalMux
		lid := localID
		sigMu.Unlock()
		if mux == nil || lid == "" {
			return fmt.Errorf("signaling is not ready")
		}
		env, err := protocol.NewEnvelope(msgType, tunnel.sessionID, lid, device.ID, payload)
		if err != nil {
			return err
		}
		sendCtx, sendCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer sendCancel()
		return mux.Send(sendCtx, env)
	}

	closeResources := func(notifyPeer bool) {
		cleanupOnce.Do(func() {
			if notifyPeer {
				_ = sendSignal(protocol.TypeSessionEnd, protocol.SessionEndPayload{Reason: "port forward closed"})
			}
			sigMu.Lock()
			p := peer
			sm := signalMux
			sigMu.Unlock()
			if sm != nil {
				sm.Unregister(tunnel.sessionID)
			}
			if p != nil {
				_ = p.Close()
			}
		})
	}

	m.mu.Lock()
	if m.tunnels[device.ID] != tunnel {
		m.mu.Unlock()
		closeResources(false)
		return
	}
	tunnel.closeStandalone = func() { closeResources(true) }
	m.mu.Unlock()

	failTunnel := func(msg string) {
		closeResources(false)
		if cancelDial != nil {
			cancelDial()
		}
		mux := m.finalizeStandaloneTunnel(device.ID, tunnel, pfTunnelError, msg, false)
		if mux != nil {
			mux.Close()
		}
		m.notifyUI()
	}

	dialCtx, dialCancel := context.WithTimeout(ctx, 45*time.Second)
	defer dialCancel()

	lid, err := a.ensureLocalDeviceWith(dialCtx, false, "", userID)
	if err != nil && sessionInvalid(err) {
		if refreshErr := a.refreshAccessToken(dialCtx); refreshErr == nil {
			lid, err = a.ensureLocalDeviceWith(dialCtx, false, "", userID)
		}
	}
	if err != nil {
		failTunnel(readableError(err))
		return
	}
	sigMu.Lock()
	localID = lid
	sigMu.Unlock()

	creds, err := sessionClient.ICE(dialCtx)
	if err != nil && sessionInvalid(err) {
		if refreshErr := a.refreshAccessToken(dialCtx); refreshErr == nil {
			creds, err = sessionClient.ICE(dialCtx)
		}
	}
	var chosenTURNHost string
	if err == nil {
		creds = client.OverrideTurnIP(creds, os.Getenv("DESKPEER_TURN_IP"))
		creds = client.RepairFakeTurnDNS(creds)
		creds, chosenTURNHost = a.resolveTURNForSession(dialCtx, creds, forceRelay)
	}
	if err != nil {
		failTunnel(readableError(err))
		return
	}

	natProbeCh := make(chan natprobe.Result, 1)
	if !forceRelay {
		go func() {
			natProbeCh <- natprobe.Default().WaitOrCached(dialCtx, creds.URLs, 1200*time.Millisecond)
		}()
	}

	mux := a.ensureSignalMux()
	if err := mux.EnsureConnected(dialCtx, lid); err != nil {
		failTunnel(readableError(err))
		return
	}
	inbox, dropCh := mux.Register(tunnel.sessionID)
	sigMu.Lock()
	signalMux = mux
	sigMu.Unlock()

	localNAT := natprobe.Result{Type: natprobe.TypeUnknown}
	if !forceRelay {
		select {
		case localNAT = <-natProbeCh:
		case <-dialCtx.Done():
		}
	}

	p, err := session.NewWithOptions(creds, session.Options{
		ForceRelay:   forceRelay,
		P2POnly:      p2pOnly,
		Logger:       slog.Default(),
		LocalNATType: localNAT.Type,
	})
	if err != nil {
		failTunnel(readableError(err))
		return
	}
	sigMu.Lock()
	peer = p
	sigMu.Unlock()

	ordered := true
	controlDC, err := p.CreateDataChannel(protocol.DataChannelControl, &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		failTunnel(readableError(err))
		return
	}
	pfDC, err := p.CreateDataChannel(protocol.DataChannelPortForward, &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		failTunnel(readableError(err))
		return
	}

	pfMux := portforward.NewMux(portforward.MuxOptions{
		Role:      portforward.RoleController,
		Transport: portforward.DataChannelTransport{DC: pfDC},
		OnCapsChanged: func(caps portforward.HostCapabilities) {
			m.mu.Lock()
			if cur := m.tunnels[device.ID]; cur == tunnel {
				cur.hostCaps = caps
				cur.hostCapsKnown = true
			}
			m.mu.Unlock()
			m.notifyUI()
		},
		OnStateChanged: m.notifyUI,
	})

	var (
		iceMu         sync.Mutex
		remoteSet     bool
		pendingRemICE []webrtc.ICECandidateInit
		offerSent     bool
		pendingLocICE []webrtc.ICECandidateInit
		dcOpened      = make(chan struct{})
		dcOpenOnce    sync.Once
	)

	sendLocalICE := func(init webrtc.ICECandidateInit) {
		init = session.PrioritizeICECandidateInit(init)
		pl := protocol.ICEPayload{Candidate: init.Candidate}
		if init.SDPMid != nil {
			pl.SDPMid = *init.SDPMid
		}
		if init.SDPMLineIndex != nil {
			pl.SDPMLineIndex = *init.SDPMLineIndex
		}
		_ = sendSignal(protocol.TypeSignalICE, pl)
	}

	p.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		init := c.ToJSON()
		iceMu.Lock()
		if !offerSent {
			pendingLocICE = append(pendingLocICE, init)
			iceMu.Unlock()
			return
		}
		iceMu.Unlock()
		sendLocalICE(init)
	})
	p.OnExtraICECandidate(func(init webrtc.ICECandidateInit) {
		iceMu.Lock()
		if !offerSent {
			pendingLocICE = append(pendingLocICE, init)
			iceMu.Unlock()
			return
		}
		iceMu.Unlock()
		sendLocalICE(init)
	})

	controlDC.OnMessage(func(msg webrtc.DataChannelMessage) {
		cm, decErr := session.DecodeControl(msg.Data)
		if decErr != nil {
			return
		}
		if cm.Type == protocol.ControlPing {
			_ = session.SendControl(controlDC, protocol.ControlMessage{Type: protocol.ControlPong, Message: cm.Message})
		}
	})

	pfDC.OnOpen(func() {
		dcOpenOnce.Do(func() { close(dcOpened) })
		m.mu.Lock()
		if cur := m.tunnels[device.ID]; cur == tunnel {
			cur.mux = pfMux
			cur.state = pfTunnelConnected
			cur.errText = ""
			m.ensureRulesLoadedLocked()
			devRules := m.prepareSyncRulesLocked(device.ID)
			m.mu.Unlock()
			pfMux.SyncRules(devRules)
			m.notifyUI()
			return
		}
		m.mu.Unlock()
		pfMux.Close()
	})
	pfDC.OnMessage(func(msg webrtc.DataChannelMessage) {
		pfMux.HandleMessage(msg.Data)
	})
	pfDC.OnClose(func() {
		pfMux.Close()
		mux := m.finalizeStandaloneTunnel(
			device.ID,
			tunnel,
			pfTunnelError,
			tr("Port forwarding channel closed. Reconnect to continue."),
			true,
		)
		if mux != nil && mux != pfMux {
			mux.Close()
		}
		closeResources(false)
		if cancelDial != nil {
			cancelDial()
		}
		m.notifyUI()
	})

	p.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		switch state {
		case webrtc.PeerConnectionStateConnected:
			go func() {
				for attempt := 0; attempt < 8; attempt++ {
					pair, pairErr := p.SelectedCandidatePair()
					if pairErr == nil && pair != nil && pair.Local != nil && pair.Remote != nil {
						lbl := "P2P"
						if pair.Local.Typ == webrtc.ICECandidateTypeRelay || pair.Remote.Typ == webrtc.ICECandidateTypeRelay {
							lbl = "TURN"
						}
						m.mu.Lock()
						if cur := m.tunnels[device.ID]; cur == tunnel {
							cur.transportLabel = lbl
						}
						m.mu.Unlock()
						m.notifyUI()
						return
					}
					time.Sleep(200 * time.Millisecond)
				}
			}()
		case webrtc.PeerConnectionStateFailed:
			msg := tr("Port forwarding P2P connection failed. Try switching to TURN relay.")
			if forceRelay {
				msg = tr("Port forwarding TURN relay connection failed.")
			}
			failTunnel(msg)
		case webrtc.PeerConnectionStateClosed:
			muxToClose := m.finalizeStandaloneTunnel(device.ID, tunnel, pfTunnelDisconnected, "", true)
			if muxToClose != nil {
				muxToClose.Close()
			}
			closeResources(false)
			if cancelDial != nil {
				cancelDial()
			}
			m.notifyUI()
		}
	})

	// External grants always require attended local approval for standalone port
	// forwarding (A3 policy); same-account owned devices connect directly.
	trusted := !device.IsExternal()
	reqPayload, err := buildSessionRequestPayload(device, tunnel.sessionID, lid, "", trusted)
	if err != nil {
		failTunnel(readableError(err))
		return
	}
	reqPayload.SessionKind = protocol.SessionKindPortForward
	reqPayload.Capabilities = []string{protocol.CapabilityPortForward}
	pfPerms := protocol.PortForwardOnlyPermissions()
	reqPayload.RequestedPermissions = &pfPerms
	reqPayload.ControllerName = localHostName()
	reqPayload.ControllerOS = runtime.GOOS
	reqPayload.ControllerEmail = userEmail
	reqPayload.Transport = protocol.SessionTransportP2P
	if forceRelay {
		reqPayload.Transport = protocol.SessionTransportTURN
		reqPayload.TURNHost = chosenTURNHost
	}
	if localNAT.Type != "" && localNAT.Type != natprobe.TypeUnknown {
		reqPayload.NATType = localNAT.Type
		reqPayload.NATPortStep = localNAT.PortStep
	}
	if err := sendSignal(protocol.TypeSessionRequest, reqPayload); err != nil {
		failTunnel(readableError(err))
		return
	}

	// Signaling loop for this standalone tunnel.
	handshakeTimer := time.NewTimer(60 * time.Second)
	defer handshakeTimer.Stop()
	for {
		select {
		case <-ctx.Done():
			if mux := m.finalizeStandaloneTunnel(device.ID, tunnel, pfTunnelDisconnected, "", true); mux != nil {
				mux.Close()
			}
			closeResources(true)
			return
		case <-handshakeTimer.C:
			select {
			case <-dcOpened:
			default:
				failTunnel(tr("Port forwarding handshake timed out. Check that the remote device is online."))
				return
			}
		case <-dropCh:
			// Only fail if DataChannel hasn't connected yet; live WebRTC does not need WS.
			select {
			case <-dcOpened:
			default:
				failTunnel(tr("Signaling connection lost during port-forward handshake."))
				return
			}
		case env, ok := <-inbox:
			if !ok {
				if mux := m.finalizeStandaloneTunnel(device.ID, tunnel, pfTunnelDisconnected, "", true); mux != nil {
					mux.Close()
				}
				closeResources(false)
				if cancelDial != nil {
					cancelDial()
				}
				m.notifyUI()
				return
			}
			switch env.Type {
			case protocol.TypeSessionAccept:
				var accept protocol.SessionAcceptPayload
				if err := env.DecodePayload(&accept); err != nil {
					failTunnel(readableError(err))
					return
				}
				if !accept.Accepted {
					reason := strings.TrimSpace(accept.Reason)
					if reason == "" {
						reason = tr("Remote device rejected the port forwarding request.")
					}
					failTunnel(reason)
					return
				}
				if accept.NATType != "" {
					p.SetPeerNAT(accept.NATType, accept.NATPortStep)
				}
				offerCtx, offerCancel := context.WithTimeout(ctx, 15*time.Second)
				offer, offerErr := p.CreateOffer(offerCtx)
				offerCancel()
				if offerErr != nil {
					failTunnel(readableError(offerErr))
					return
				}
				sigPayload := protocol.SignalPayload{Type: "offer", SDP: offer.SDP}
				if id := a.localIdentity(); id != nil {
					sig, sigErr := securemsg.SignSDPFingerprint(id, tunnel.sessionID, lid, device.ID, "offer", offer.SDP)
					if sigErr != nil {
						failTunnel(readableError(sigErr))
						return
					}
					sigPayload.FingerprintSignature = sig
				}
				if err := sendSignal(protocol.TypeSignalOffer, sigPayload); err != nil {
					failTunnel(readableError(err))
					return
				}
				iceMu.Lock()
				offerSent = true
				queuedLoc := pendingLocICE
				pendingLocICE = nil
				iceMu.Unlock()
				for _, c := range queuedLoc {
					sendLocalICE(c)
				}
			case protocol.TypeSessionReject:
				var rej protocol.SessionAcceptPayload
				_ = env.DecodePayload(&rej)
				reason := strings.TrimSpace(rej.Reason)
				if reason == "" {
					reason = tr("Remote device declined the port forwarding request.")
				}
				failTunnel(reason)
				return
			case protocol.TypeSignalAnswer:
				var ans protocol.SignalPayload
				if err := env.DecodePayload(&ans); err != nil {
					failTunnel(readableError(err))
					return
				}
				if securemsg.HasEd25519PublicKey(device.PublicKey) {
					if err := securemsg.VerifySDPFingerprint(device.PublicKey, tunnel.sessionID, device.ID, lid, "answer", ans.SDP, ans.FingerprintSignature); err != nil {
						failTunnel(fmt.Sprintf("%s: %v", tr("Verify remote fingerprint failed"), err))
						return
					}
				}
				if err := p.SetAnswer(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: ans.SDP}); err != nil {
					failTunnel(readableError(err))
					return
				}
				iceMu.Lock()
				remoteSet = true
				queuedRem := pendingRemICE
				pendingRemICE = nil
				iceMu.Unlock()
				for _, c := range queuedRem {
					_ = p.AddICECandidate(c)
				}
			case protocol.TypeSignalICE:
				var icePl protocol.ICEPayload
				if err := env.DecodePayload(&icePl); err != nil || strings.TrimSpace(icePl.Candidate) == "" {
					continue
				}
				idx := icePl.SDPMLineIndex
				init := webrtc.ICECandidateInit{Candidate: icePl.Candidate, SDPMLineIndex: &idx}
				if icePl.SDPMid != "" {
					mid := icePl.SDPMid
					init.SDPMid = &mid
				}
				iceMu.Lock()
				if !remoteSet {
					pendingRemICE = append(pendingRemICE, init)
					iceMu.Unlock()
					continue
				}
				iceMu.Unlock()
				_ = p.AddICECandidate(init)
			case protocol.TypeSessionEnd:
				var endPl protocol.SessionEndPayload
				_ = env.DecodePayload(&endPl)
				if strings.EqualFold(strings.TrimSpace(endPl.Reason), protocol.SessionEndReasonSignalingDropped) {
					select {
					case <-dcOpened:
						continue
					default:
					}
				}
				closeResources(false)
				if cancelDial != nil {
					cancelDial()
				}
				if mux := m.finalizeStandaloneTunnel(device.ID, tunnel, pfTunnelDisconnected, "", false); mux != nil {
					mux.Close()
				}
				m.notifyUI()
				return
			case protocol.TypeError:
				var ep protocol.ErrorPayload
				_ = env.DecodePayload(&ep)
				log.Printf("port-forward %s signaling error: %s", tunnel.sessionID, ep.Message)
				failTunnel(readableError(fmt.Errorf("%s", ep.Message)))
				return
			}
		}
	}
}

func (m *portForwardManager) finalizeStandaloneTunnel(deviceID string, tunnel *pfDeviceTunnel, state, errText string, onlyIfActive bool) *portforward.Mux {
	if m == nil || tunnel == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur := m.tunnels[deviceID]
	if cur != tunnel {
		return nil
	}
	mux := cur.mux
	cur.mux = nil
	delete(m.claimedPorts, deviceID)
	delete(m.portConflicts, deviceID)
	if !onlyIfActive || cur.state == pfTunnelConnected || cur.state == pfTunnelConnecting {
		if state != "" {
			cur.state = state
		}
		if errText != "" {
			cur.errText = errText
		}
	}
	return mux
}
