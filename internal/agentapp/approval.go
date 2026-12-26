package agentapp

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/consent"
	"syngnat.top/deskpeer/internal/guestcode"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/media"
	"syngnat.top/deskpeer/internal/natprobe"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
	"syngnat.top/deskpeer/internal/unattended"
	"syngnat.top/deskpeer/internal/videostream"
)

type nativeMediaCaps struct {
	hevc     bool
	hevc444  bool
	h264High bool
}

var (
	nativeMediaCapsOnce sync.Once
	cachedNativeCaps    nativeMediaCaps
)

func probeNativeMediaCapabilities() nativeMediaCaps {
	if media.IsNativeDisabled() {
		return nativeMediaCaps{}
	}
	nativeMediaCapsOnce.Do(func() {
		cachedNativeCaps = nativeMediaCaps{
			hevc:     probeNativeEncoderAvailable(media.CodecHEVC, false),
			hevc444:  probeNativeEncoderAvailable(media.CodecHEVC, true),
			h264High: probeNativeEncoderAvailable(media.CodecH264, false),
		}
	})
	return cachedNativeCaps
}

func probeNativeEncoderAvailable(codec media.Codec, chroma444 bool) bool {
	enc, err := media.NewVideoEncoder(media.EncoderConfig{
		Codec:         codec,
		Width:         256,
		Height:        256,
		FPS:           30,
		BitrateBps:    4_000_000,
		MaxBitrateBps: 6_000_000,
		Chroma444:     chroma444,
		LowLatency:    true,
	})
	if err != nil {
		return false
	}
	_ = enc.Close()
	return true
}

func filterAndMergeHostVideoCodecs(ffmpegCodecs []protocol.VideoCodec, nativeCaps nativeMediaCaps) []protocol.VideoCodec {
	out := make([]protocol.VideoCodec, 0, 5)
	if nativeCaps.hevc {
		out = append(out, protocol.VideoCodecHEVC)
	}
	if protocol.VideoCodecSupported(protocol.VideoCodecAV1, ffmpegCodecs) {
		out = append(out, protocol.VideoCodecAV1)
	}
	if nativeCaps.h264High {
		out = append(out, protocol.VideoCodecH264)
	}
	if protocol.VideoCodecSupported(protocol.VideoCodecVP9, ffmpegCodecs) {
		out = append(out, protocol.VideoCodecVP9)
	}
	if protocol.VideoCodecSupported(protocol.VideoCodecVP8, ffmpegCodecs) {
		out = append(out, protocol.VideoCodecVP8)
	}
	return out
}

func hostHardwareEncoders(codecs []protocol.VideoCodec, nativeCaps nativeMediaCaps, encoders map[protocol.VideoCodec]string) []protocol.VideoCodec {
	var hw []protocol.VideoCodec
	for _, c := range codecs {
		switch protocol.NormalizeVideoCodec(c) {
		case protocol.VideoCodecHEVC:
			if nativeCaps.hevc {
				hw = append(hw, protocol.VideoCodecHEVC)
			}
		case protocol.VideoCodecH264:
			if nativeCaps.h264High {
				hw = append(hw, protocol.VideoCodecH264)
			}
		case protocol.VideoCodecAV1:
			if isHardwareAV1Encoder(encoders[protocol.VideoCodecAV1]) {
				hw = append(hw, protocol.VideoCodecAV1)
			}
		}
	}
	return hw
}

func (a *agent) hostVideoCaps(codecs []protocol.VideoCodec) *protocol.VideoCodecCapabilities {
	nativeCaps := probeNativeMediaCapabilities()
	var encoders map[protocol.VideoCodec]string
	if protocol.VideoCodecSupported(protocol.VideoCodecAV1, codecs) {
		encoders = detectVideoCodecSupportWithLogger(a.loggerOrNil()).encoders
	}
	return a.hostVideoCapsWithSupport(codecs, nativeCaps, encoders)
}

func (a *agent) hostVideoCapsWithSupport(codecs []protocol.VideoCodec, nativeCaps nativeMediaCaps, encoders map[protocol.VideoCodec]string) *protocol.VideoCodecCapabilities {
	return &protocol.VideoCodecCapabilities{
		HEVC444:          nativeCaps.hevc444 && protocol.VideoCodecSupported(protocol.VideoCodecHEVC, codecs),
		H264High:         nativeCaps.h264High && protocol.VideoCodecSupported(protocol.VideoCodecH264, codecs),
		FEC:              true,
		RelativeMouse:    true,
		Gamepad:          input.GamepadInjectionSupported(),
		HardwareEncoders: hostHardwareEncoders(codecs, nativeCaps, encoders),
	}
}

func (a *agent) setSessionPeerVideoCaps(sessionID string, caps *protocol.VideoCodecCapabilities) {
	if a == nil || sessionID == "" || caps == nil {
		return
	}
	copyCaps := caps.Clone()
	a.approvalMu.Lock()
	if a.peerVideoCaps == nil {
		a.peerVideoCaps = make(map[string]*protocol.VideoCodecCapabilities)
	}
	a.peerVideoCaps[sessionID] = copyCaps
	a.approvalMu.Unlock()
}

func (a *agent) setSessionPeerRequestedCodec(sessionID string, codec protocol.VideoCodec) {
	if a == nil || sessionID == "" {
		return
	}
	norm := protocol.NormalizeVideoCodec(codec)
	if norm == protocol.VideoCodecAuto {
		return
	}
	a.approvalMu.Lock()
	if a.peerRequestedCodec == nil {
		a.peerRequestedCodec = make(map[string]protocol.VideoCodec)
	}
	a.peerRequestedCodec[sessionID] = norm
	a.approvalMu.Unlock()
}

func (a *agent) takeSessionPeerRequestedCodec(sessionID string) protocol.VideoCodec {
	if a == nil || sessionID == "" {
		return protocol.VideoCodecAuto
	}
	a.approvalMu.Lock()
	codec := a.peerRequestedCodec[sessionID]
	delete(a.peerRequestedCodec, sessionID)
	a.approvalMu.Unlock()
	return protocol.NormalizeVideoCodec(codec)
}

func (s *liveSession) effectiveLocalVideoCaps() *protocol.VideoCodecCapabilities {
	if s != nil && s.localVideoCaps != nil {
		return s.localVideoCaps
	}
	if s != nil && s.agent != nil {
		return s.agent.hostVideoCaps(s.snapshotVideoCodecs())
	}
	return nil
}

func hasSDPParamToken(params, token string) bool {
	for _, part := range strings.Split(params, ";") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

func parseSDPOfferVideoCaps(rawSDP string) (hevc444, h264High, fec bool) {
	parsed := &sdp.SessionDescription{}
	if err := parsed.Unmarshal([]byte(rawSDP)); err != nil {
		return false, false, false
	}
	for _, m := range parsed.MediaDescriptions {
		if !strings.EqualFold(m.MediaName.Media, "video") || m.MediaName.Port.Value == 0 {
			continue
		}
		ptMime := make(map[string]string)
		for _, attr := range m.Attributes {
			if attr.Key != "rtpmap" {
				continue
			}
			pt, enc, ok := strings.Cut(strings.TrimSpace(attr.Value), " ")
			if !ok {
				continue
			}
			name, _, _ := strings.Cut(enc, "/")
			mime := strings.ToLower(strings.TrimSpace(name))
			ptMime[strings.TrimSpace(pt)] = mime
			if mime == "x-deskpeer-fec" {
				fec = true
			}
		}
		for _, attr := range m.Attributes {
			if attr.Key != "fmtp" {
				continue
			}
			pt, params, ok := strings.Cut(strings.TrimSpace(attr.Value), " ")
			if !ok {
				continue
			}
			switch ptMime[strings.TrimSpace(pt)] {
			case "h265", "hevc":
				if hasSDPParamToken(params, session.HEVC444Fmtp) {
					hevc444 = true
				}
			case "h264", "avc":
				if hasSDPParamToken(params, "profile-level-id=640033") {
					h264High = true
				}
			}
		}
	}
	return hevc444, h264High, fec
}

func shouldNegotiateOfferHEVC444(settings *protocol.VideoSettings, localCaps, remoteCaps *protocol.VideoCodecCapabilities, sdpHEVC444 bool) bool {
	if localCaps == nil || !localCaps.HEVC444 || remoteCaps == nil || !remoteCaps.HEVC444 || !sdpHEVC444 {
		return false
	}
	if settings == nil {
		// At SDP Offer time, DataChannel ControlVideo settings have not arrived
		// yet; negotiate HEVC444Fmtp whenever both peers advertise HEVC 4:4:4
		// hardware capability and the offer includes profile-id=4 so live 4:2:0
		// <-> 4:4:4 toggles work without SDP renegotiation.
		return true
	}
	return settings.ChromaSubsampling == protocol.ChromaSubsampling444
}

func negotiatedVideoTrackFmtp(codec protocol.VideoCodec, localCaps, remoteCaps *protocol.VideoCodecCapabilities, sdpHEVC444, sdpH264High, wantHEVC444 bool) string {
	switch protocol.NormalizeVideoCodec(codec) {
	case protocol.VideoCodecHEVC:
		if wantHEVC444 && localCaps != nil && localCaps.HEVC444 && remoteCaps != nil && remoteCaps.HEVC444 && sdpHEVC444 {
			return session.HEVC444Fmtp
		}
		return session.HEVCMainFmtp
	case protocol.VideoCodecH264:
		if localCaps != nil && localCaps.H264High && remoteCaps != nil && remoteCaps.H264High && sdpH264High {
			return session.H264HighFmtp
		}
		return session.H264BaselineFmtp
	default:
		return session.VideoCodecFmtp(codec)
	}
}

func (ls *liveSession) setupOfferVideoTracks(a *agent, sessionID, offerSDP string) {
	if ls == nil || ls.peer == nil || a == nil {
		return
	}
	ls.remoteVideoCaps = a.takeSessionPeerVideoCaps(sessionID)
	support := detectVideoCodecSupportWithLogger(a.log)
	ffmpeg := support.ffmpegPath
	if ffmpeg == "" {
		ffmpeg = a.videoFFmpegPath()
	}
	nativeCaps := probeNativeMediaCapabilities()
	supported := filterAndMergeHostVideoCodecs(support.codecs, nativeCaps)
	if ffmpeg == "" && !nativeCaps.hevc && !nativeCaps.h264High {
		a.log.Warn("video disabled: ffmpeg and native video encoders unavailable", "reason", support.probeErr)
		return
	}
	ls.localVideoCaps = a.hostVideoCapsWithSupport(supported, nativeCaps, support.encoders)
	offered, parseErr := session.VideoCodecsFromSDP(offerSDP)
	if parseErr != nil {
		a.log.Warn("parse video codecs from offer", "err", parseErr)
	}
	sdpHEVC444, sdpH264High, sdpFEC := parseSDPOfferVideoCaps(offerSDP)
	ls.videoTracks = make(map[protocol.VideoCodec]*webrtc.TrackLocalStaticRTP)
	ls.videoSenders = make(map[protocol.VideoCodec]*webrtc.RTPSender)
	ls.videoPacketizers = make(map[protocol.VideoCodec]*videostream.Packetizer)
	for _, codec := range offered {
		if !protocol.VideoCodecSupported(codec, supported) {
			a.log.Warn("video codec offered by controller is not supported; skipping", "codec", codec, "supported", supported)
			continue
		}
		if (codec == protocol.VideoCodecAV1 || codec == protocol.VideoCodecVP9 || codec == protocol.VideoCodecVP8) && ffmpeg == "" {
			continue
		}
		wantHEVC444 := shouldNegotiateOfferHEVC444(ls.videoSettings.Load(), ls.localVideoCaps, ls.remoteVideoCaps, sdpHEVC444)
		fmtp := negotiatedVideoTrackFmtp(codec, ls.localVideoCaps, ls.remoteVideoCaps, sdpHEVC444, sdpH264High, wantHEVC444)
		track, sender, trackErr := ls.peer.AddVideoTrackWithFmtp(codec, fmtp)
		if trackErr != nil {
			a.log.Warn("add RTP video track failed; keeping other codecs", "codec", codec, "fmtp", fmtp, "err", trackErr)
			continue
		}
		if codec == protocol.VideoCodecHEVC && fmtp == session.HEVC444Fmtp {
			ls.hevc444TrackNegotiated.Store(true)
		}
		ls.videoTracks[codec] = track
		ls.videoSenders[codec] = sender
		ls.videoCodecs = append(ls.videoCodecs, codec)
		go ls.readVideoRTCP(codec, sender)
	}
	if len(ls.videoCodecs) > 0 {
		if session.ShouldEnableVideoFEC(ls.localVideoCaps, ls.remoteVideoCaps) && sdpFEC {
			if fecTrack, _, fecErr := ls.peer.AddVideoFECTrack(); fecErr == nil && fecTrack != nil {
				ls.fecSender = session.NewVideoFECSender(ls.peer, fecTrack)
			} else if fecErr != nil {
				a.log.Warn("add RTP video FEC track failed", "err", fecErr)
			}
		}
		initialCodec := protocol.AutoVideoCodec(ls.videoCodecs)
		if reqCodec := a.takeSessionPeerRequestedCodec(sessionID); reqCodec != protocol.VideoCodecAuto && protocol.VideoCodecSupported(reqCodec, ls.videoCodecs) {
			initialCodec = reqCodec
			ls.requestedVideoCodec.Store(reqCodec)
		}
		ls.setVideoCodec(initialCodec)
		ls.ffmpegPath = ffmpeg
		ls.videoRTP.Store(true)
		a.log.Info("video tracks ready", "codecs", ls.videoCodecs, "ffmpeg", ffmpeg, "fec", ls.fecSender != nil, "hevc444", ls.hevc444TrackNegotiated.Load())
	} else {
		a.log.Warn("video disabled: no common RTP codec", "offered", offered, "supported", supported, "reason", support.probeErr)
	}
}

func (a *agent) takeSessionPeerVideoCaps(sessionID string) *protocol.VideoCodecCapabilities {
	if a == nil || sessionID == "" {
		return nil
	}
	a.approvalMu.Lock()
	caps := a.peerVideoCaps[sessionID]
	delete(a.peerVideoCaps, sessionID)
	a.approvalMu.Unlock()
	return caps
}

type pendingApproval struct {
	controllerID          string
	controllerName        string
	controllerOS          string
	controllerEmail       string
	controllerFingerprint string
	transportHint         string
	sessionKind           string
	initialCwd            string
	monitorIndex          int
	permissions           protocol.Permissions
	trusted               bool
	externalGrant         bool
	approved              bool
	expiresAt             time.Time
	offer                 *protocol.Envelope
	ice                   []protocol.Envelope
}

func isViewOnlyPermissions(p protocol.Permissions) bool {
	return p.Screen && !p.AgentCLI && !p.PortForward &&
		!p.Mouse && !p.Keyboard && !p.Clipboard && !p.ClipboardFiles &&
		!p.Files && !p.AudioSystem && !p.AudioMic && !p.Terminal
}

func intersectPermissions(base protocol.Permissions, requested *protocol.Permissions) protocol.Permissions {
	b := sanitizeClipboardFilesPermission(base.Normalized())
	b.Screen = true
	if requested == nil {
		return b
	}
	r := sanitizeClipboardFilesPermission(requested.Normalized())
	return protocol.Permissions{
		Screen:         true,
		Mouse:          b.Mouse && r.Mouse,
		Keyboard:       b.Keyboard && r.Keyboard,
		Clipboard:      b.Clipboard && r.Clipboard,
		Files:          b.Files && r.Files,
		AudioSystem:    b.AudioSystem && r.AudioSystem,
		AudioMic:       b.AudioMic && r.AudioMic,
		ClipboardFiles: b.ClipboardFiles && r.ClipboardFiles,
		Terminal:       b.Terminal && r.Terminal,
		AgentCLI:       b.AgentCLI && r.AgentCLI,
		PortForward:    b.PortForward && r.PortForward,
	}
}

func (a *agent) startAttendedApproval(env protocol.Envelope) error {
	return a.startAttendedApprovalWithPayload(env, protocol.SessionRequestPayload{})
}

func (a *agent) startAttendedApprovalWithPayload(env protocol.Envelope, req protocol.SessionRequestPayload) error {
	isGuest := strings.HasPrefix(env.DeviceID, "guest-")
	if isGuest && a.isGuestCodeLocked() {
		a.sendReject(env, "Guest share code is locked; generate a new code on the host.")
		return errors.New("guest share code is locked")
	}
	if err := a.validateSessionKindRequest(env, req); err != nil {
		return err
	}
	sessionKind := protocol.NormalizeSessionKind(req.SessionKind)
	var initialPerms protocol.Permissions
	if sessionKind == protocol.SessionKindAgent {
		initialPerms = protocol.AgentOnlyPermissions()
	} else if sessionKind == protocol.SessionKindShell {
		initialPerms = protocol.ShellOnlyPermissions()
	} else if sessionKind == protocol.SessionKindFiles {
		initialPerms = protocol.FilesOnlyPermissions()
	} else if sessionKind == protocol.SessionKindPortForward {
		initialPerms = protocol.PortForwardOnlyPermissions()
	} else {
		defaultPerms := protocol.DefaultAttendedPermissions()
		if isGuest {
			if policy, err := guestcode.LoadPolicy(guestcode.PolicyPathFor(a.guestCodePathOrDefault())); err == nil {
				defaultPerms = policy.DefaultPermissions
			}
		}
		initialPerms = intersectPermissions(defaultPerms, req.RequestedPermissions)
	}

	var fp string
	if !isGuest {
		verifyCtx, verifyCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if pubKey, ok := a.controllerPublicKey(verifyCtx, env.DeviceID, false); ok && strings.TrimSpace(pubKey) != "" {
			fp = client.FormatPublicKeyFingerprint(pubKey)
		}
		verifyCancel()
		if sessionKind != protocol.SessionKindPortForward && a.isTrustedController(env.DeviceID) {
			trustedReq := req
			trustedReq.RequestedPermissions = &initialPerms
			return a.acceptTrustedRequestWithPayload(env, protocol.SessionModeAttended, trustedReq)
		}
	}

	if a.prompter == nil {
		reason := "Local approval is unavailable on this device."
		if isHeadlessAgentMode() {
			reason = "Headless host has no display for local approval; connect with the same account or an unattended PIN."
		}
		a.sendReject(env, reason)
		return consent.ErrDialogUnavailable
	}
	if a.signalConn() == nil {
		a.sendReject(env, "Signaling connection is not ready.")
		return errors.New("signaling connection is not ready")
	}
	monitorIdx := -1
	if req.MonitorIndex != nil {
		monitorIdx = *req.MonitorIndex
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.approvalMu.Lock()
	if a.pending == nil {
		a.pending = make(map[string]*pendingApproval)
	}
	now := time.Now()
	for id, pending := range a.pending {
		if !pending.expiresAt.IsZero() && !now.Before(pending.expiresAt) {
			delete(a.pending, id)
			a.gate.Revoke(id)
		}
	}
	var replacedCancel context.CancelFunc
	if a.approvalBusy {
		pendingSession := a.approvalSession
		pending := a.pending[pendingSession]
		pendingController := ""
		if pending != nil {
			pendingController = pending.controllerID
		}
		if pending == nil || pendingController == env.DeviceID {
			replacedCancel = a.approvalCancel
			if pendingSession != "" {
				delete(a.pending, pendingSession)
				a.gate.Revoke(pendingSession)
			}
			a.approvalBusy = false
			a.approvalSession = ""
			a.approvalCancel = nil
			a.log.Info("replacing stale or same-controller pending approval",
				"previous_session_id", pendingSession,
				"controller_device_id", env.DeviceID,
				"new_session_id", env.SessionID,
			)
		} else {
			a.approvalMu.Unlock()
			cancel()
			a.log.Warn("session request rejected; another approval is pending",
				"pending_session_id", pendingSession,
				"pending_controller_device_id", pendingController,
				"requested_session_id", env.SessionID,
				"requested_controller_device_id", env.DeviceID,
			)
			a.sendReject(env, "Another remote approval is already pending.")
			return errors.New("remote approval is already pending")
		}
	}
	a.approvalBusy = true
	a.approvalSession = env.SessionID
	a.approvalCancel = cancel
	a.pending[env.SessionID] = &pendingApproval{
		controllerID:          env.DeviceID,
		controllerName:        strings.TrimSpace(req.ControllerName),
		controllerOS:          strings.TrimSpace(req.ControllerOS),
		controllerEmail:       strings.TrimSpace(req.ControllerEmail),
		controllerFingerprint: fp,
		transportHint:         protocol.NormalizeSessionTransport(req.Transport),
		sessionKind:           sessionKind,
		initialCwd:            strings.TrimSpace(req.InitialCwd),
		monitorIndex:          monitorIdx,
		permissions:           initialPerms,
		externalGrant:         req.ExternalGrant,
	}
	a.approvalMu.Unlock()
	if replacedCancel != nil {
		replacedCancel()
	}

	a.log.Info("awaiting local approval", "session_id", env.SessionID, "controller_device_id", env.DeviceID)
	go func() {
		decision, askErr := a.prompter.Ask(ctx, consent.Request{
			SessionID:             env.SessionID,
			ControllerID:          env.DeviceID,
			ControllerName:        strings.TrimSpace(req.ControllerName),
			ControllerOS:          strings.TrimSpace(req.ControllerOS),
			ControllerEmail:       strings.TrimSpace(req.ControllerEmail),
			ControllerFingerprint: fp,
			TransportHint:         protocol.NormalizeSessionTransport(req.Transport),
			SessionKind:           sessionKind,
			TargetID:              a.localDeviceID(),
			Permissions:           initialPerms,
		})
		a.finishAttendedApproval(env, ctx, decision, askErr)
		cancel()
	}()
	return nil
}

func (a *agent) finishAttendedApproval(env protocol.Envelope, ctx context.Context, decision consent.Decision, askErr error) {
	a.approvalMu.Lock()
	pending := a.pending[env.SessionID]
	if pending != nil && pending.controllerID != env.DeviceID {
		pending = nil
	}
	if a.approvalSession == env.SessionID {
		a.approvalBusy = false
		a.approvalSession = ""
		a.approvalCancel = nil
	}
	viewOnlyRejected := false
	rejectedKind := protocol.SessionKindDesktop
	if pending != nil {
		if decision.Allowed && askErr == nil && ctx.Err() == nil {
			if (pending.sessionKind == protocol.SessionKindAgent || pending.sessionKind == protocol.SessionKindShell || pending.sessionKind == protocol.SessionKindFiles || pending.sessionKind == protocol.SessionKindPortForward) && isViewOnlyPermissions(decision.Permissions) {
				viewOnlyRejected = true
				rejectedKind = pending.sessionKind
				delete(a.pending, env.SessionID)
				pending = nil
			} else {
				pending.approved = true
				switch pending.sessionKind {
				case protocol.SessionKindAgent:
					pending.permissions = protocol.AgentOnlyPermissions()
				case protocol.SessionKindShell:
					pending.permissions = protocol.ShellOnlyPermissions()
				case protocol.SessionKindFiles:
					pending.permissions = protocol.FilesOnlyPermissions()
				case protocol.SessionKindPortForward:
					pending.permissions = protocol.PortForwardOnlyPermissions()
				default:
					pending.permissions = sanitizeClipboardFilesPermission(decision.Normalized().Permissions)
				}
				pending.expiresAt = time.Now().Add(30 * time.Second)
			}
		} else {
			delete(a.pending, env.SessionID)
			pending = nil
		}
	}
	var offer *protocol.Envelope
	approved := pending != nil && pending.approved
	pendingKind := protocol.SessionKindDesktop
	if pending != nil {
		pendingKind = protocol.NormalizeSessionKind(pending.sessionKind)
	}
	if approved {
		if a.gate == nil {
			a.gate = unattended.NewGate()
		}
		a.gate.Approve(env.SessionID, env.DeviceID)
		offer = pending.offer
		pending.offer = nil
	}
	a.approvalMu.Unlock()

	if errors.Is(ctx.Err(), context.Canceled) {
		if approved {
			a.gate.Revoke(env.SessionID)
		}
		return
	}
	if !approved {
		reason := "The remote user declined the session."
		if viewOnlyRejected {
			switch rejectedKind {
			case protocol.SessionKindShell:
				reason = "View-only approval is not supported for Remote Shell sessions."
			case protocol.SessionKindFiles:
				reason = "View-only approval is not supported for File Transfer sessions."
			case protocol.SessionKindPortForward:
				reason = "View-only approval is not supported for Port Forwarding sessions."
			default:
				reason = "View-only approval is not supported for Agent CLI sessions."
			}
		} else if askErr != nil || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			reason = "Remote approval timed out or is unavailable."
		}
		a.sendReject(env, reason)
		a.log.Info("session request denied", "session_id", env.SessionID, "reason", reason)
		return
	}

	if err := a.acceptApprovedRequest(env, protocol.SessionModeAttended); err != nil {
		a.gate.Revoke(env.SessionID)
		a.cancelApproval(env.SessionID)
		a.log.Error("send session approval", "session_id", env.SessionID, "err", err)
		return
	}
	if !strings.HasPrefix(env.DeviceID, "guest-") && decision.TrustController && pendingKind != protocol.SessionKindAgent && pendingKind != protocol.SessionKindShell && pendingKind != protocol.SessionKindFiles && pendingKind != protocol.SessionKindPortForward {
		a.markTrustedController(env.DeviceID)
	}
	if strings.HasPrefix(env.DeviceID, "guest-") {
		a.markGuestCodeLockedIfNeeded()
	}
	if offer != nil {
		a.offerMu.Lock()
		aerr := a.handleOfferLocked(*offer)
		a.offerMu.Unlock()
		if aerr != nil {
			a.log.Error("handle approved offer", "session_id", env.SessionID, "err", aerr)
		}
	}
}

func (a *agent) acceptTrustedRequest(env protocol.Envelope, mode string) error {
	return a.acceptTrustedRequestWithPayload(env, mode, protocol.SessionRequestPayload{})
}

func (a *agent) acceptTrustedRequestWithPayload(env protocol.Envelope, mode string, req protocol.SessionRequestPayload) error {
	if mode == protocol.SessionModeTrusted {
		if err := a.validateSessionKindRequest(env, req); err != nil {
			return err
		}
	}
	if a.signalConn() == nil {
		return errors.New("signaling connection is not ready")
	}
	if a.gate == nil {
		a.gate = unattended.NewGate()
	}
	fp := ""
	if !strings.HasPrefix(env.DeviceID, "guest-") {
		verifyCtx, verifyCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if pubKey, ok := a.controllerPublicKey(verifyCtx, env.DeviceID, false); ok && strings.TrimSpace(pubKey) != "" {
			fp = client.FormatPublicKeyFingerprint(pubKey)
		}
		verifyCancel()
	}
	sessionKind := protocol.NormalizeSessionKind(req.SessionKind)
	isGuest := strings.HasPrefix(env.DeviceID, "guest-")
	isSameAccountTrusted := mode == protocol.SessionModeTrusted && !isGuest && !req.ExternalGrant
	if sessionKind == protocol.SessionKindPortForward && !isSameAccountTrusted {
		a.sendReject(env, "External port forwarding requires local approval on this device.")
		return errors.New("external trusted port forwarding requires local approval")
	}
	baseDesktopPerms := protocol.DefaultAttendedPermissions()
	if isSameAccountTrusted && a.loadHostPolicySafe().EffectivePortForwardEnabled() {
		baseDesktopPerms.PortForward = true
	}
	if isSameAccountTrusted && req.RequestedPermissions != nil && !isViewOnlyPermissions(*req.RequestedPermissions) {
		baseDesktopPerms.Terminal = true
		if req.RequestedPermissions.AgentCLI {
			if policy, err := a.loadAgentCLIPolicy(); err == nil && policy.Enabled {
				baseDesktopPerms.AgentCLI = true
			}
		}
	}
	perms := intersectPermissions(baseDesktopPerms, req.RequestedPermissions)
	trusted := !isGuest && !req.ExternalGrant
	if sessionKind == protocol.SessionKindAgent {
		perms = protocol.AgentOnlyPermissions()
		// Preserve owner trust only for same-account SessionModeTrusted so
		// owner root management works, while never elevating locally-trusted
		// attended controllers and keeping auto-unlock disabled for agentOnly.
		trusted = trusted && mode == protocol.SessionModeTrusted
	} else if sessionKind == protocol.SessionKindShell {
		perms = protocol.ShellOnlyPermissions()
		trusted = trusted && mode == protocol.SessionModeTrusted
	} else if sessionKind == protocol.SessionKindFiles {
		perms = protocol.FilesOnlyPermissions()
		trusted = trusted && mode == protocol.SessionModeTrusted
	} else if sessionKind == protocol.SessionKindPortForward {
		perms = protocol.PortForwardOnlyPermissions()
		trusted = trusted && mode == protocol.SessionModeTrusted
	}
	monitorIdx := -1
	if req.MonitorIndex != nil {
		monitorIdx = *req.MonitorIndex
	}
	a.approvalMu.Lock()
	if a.pending == nil {
		a.pending = make(map[string]*pendingApproval)
	}
	a.pending[env.SessionID] = &pendingApproval{
		controllerID:          env.DeviceID,
		controllerName:        strings.TrimSpace(req.ControllerName),
		controllerOS:          strings.TrimSpace(req.ControllerOS),
		controllerEmail:       strings.TrimSpace(req.ControllerEmail),
		controllerFingerprint: fp,
		transportHint:         protocol.NormalizeSessionTransport(req.Transport),
		sessionKind:           sessionKind,
		initialCwd:            strings.TrimSpace(req.InitialCwd),
		monitorIndex:          monitorIdx,
		permissions:           perms,
		trusted:               trusted,
		externalGrant:         req.ExternalGrant,
		approved:              true,
		expiresAt:             time.Now().Add(30 * time.Second),
	}
	a.approvalMu.Unlock()

	a.gate.Approve(env.SessionID, env.DeviceID)
	if err := a.acceptApprovedRequest(env, mode); err != nil {
		a.gate.Revoke(env.SessionID)
		a.cancelApproval(env.SessionID)
		return err
	}
	return nil
}

func (a *agent) peekPendingMeta(sessionID, controllerID string) (name, osName, email, fingerprint string) {
	a.approvalMu.Lock()
	defer a.approvalMu.Unlock()
	pending := a.pending[sessionID]
	if pending == nil || pending.controllerID != controllerID {
		return "", "", "", ""
	}
	return pending.controllerName, pending.controllerOS, pending.controllerEmail, pending.controllerFingerprint
}

func (a *agent) peekPendingSessionKind(sessionID, controllerID string) string {
	a.approvalMu.Lock()
	defer a.approvalMu.Unlock()
	pending := a.pending[sessionID]
	if pending == nil || pending.controllerID != controllerID {
		return protocol.SessionKindDesktop
	}
	return protocol.NormalizeSessionKind(pending.sessionKind)
}

// peekPendingForOffer returns the approved session kind and permissions along
// with whether a matching pending approval exists, allowing handleOfferLocked
// to fail closed if approval metadata is missing.
func (a *agent) peekPendingForOffer(sessionID, controllerID string) (string, protocol.Permissions, bool) {
	a.approvalMu.Lock()
	defer a.approvalMu.Unlock()
	pending := a.pending[sessionID]
	if pending == nil || pending.controllerID != controllerID || !pending.approved {
		return "", protocol.Permissions{}, false
	}
	kind := protocol.NormalizeSessionKind(pending.sessionKind)
	if kind == protocol.SessionKindAgent {
		return kind, protocol.AgentOnlyPermissions(), true
	}
	if kind == protocol.SessionKindShell {
		return kind, protocol.ShellOnlyPermissions(), true
	}
	if kind == protocol.SessionKindFiles {
		return kind, protocol.FilesOnlyPermissions(), true
	}
	if kind == protocol.SessionKindPortForward {
		return kind, protocol.PortForwardOnlyPermissions(), true
	}
	return kind, sanitizeClipboardFilesPermission(pending.permissions.OrAllWhenEmpty()), true
}

func (a *agent) peekPendingExternalGrant(sessionID, controllerID string) bool {
	a.approvalMu.Lock()
	defer a.approvalMu.Unlock()
	pending := a.pending[sessionID]
	if pending == nil || pending.controllerID != controllerID {
		return false
	}
	return pending.externalGrant
}

func (a *agent) peekPendingPermissions(sessionID, controllerID string) protocol.Permissions {
	a.approvalMu.Lock()
	defer a.approvalMu.Unlock()
	pending := a.pending[sessionID]
	if pending == nil || pending.controllerID != controllerID {
		return protocol.AllPermissions()
	}
	if pending.sessionKind == protocol.SessionKindAgent {
		return protocol.AgentOnlyPermissions()
	}
	if pending.sessionKind == protocol.SessionKindShell {
		return protocol.ShellOnlyPermissions()
	}
	if pending.sessionKind == protocol.SessionKindFiles {
		return protocol.FilesOnlyPermissions()
	}
	if pending.sessionKind == protocol.SessionKindPortForward {
		return protocol.PortForwardOnlyPermissions()
	}
	return sanitizeClipboardFilesPermission(pending.permissions.OrAllWhenEmpty())
}

func (a *agent) peekPendingMonitor(sessionID, controllerID string) int {
	a.approvalMu.Lock()
	defer a.approvalMu.Unlock()
	pending := a.pending[sessionID]
	if pending == nil || pending.controllerID != controllerID {
		return -1
	}
	return pending.monitorIndex
}

func (a *agent) peekPendingInitialCwd(sessionID, controllerID string) string {
	a.approvalMu.Lock()
	defer a.approvalMu.Unlock()
	pending := a.pending[sessionID]
	if pending == nil || pending.controllerID != controllerID {
		return ""
	}
	return pending.initialCwd
}

func (a *agent) markSessionAutoUnlockTrusted(sessionID, controllerID string) {
	if a == nil || strings.TrimSpace(sessionID) == "" || strings.TrimSpace(controllerID) == "" || strings.HasPrefix(controllerID, "guest-") {
		return
	}
	a.approvalMu.Lock()
	if a.autoUnlockTrusted == nil {
		a.autoUnlockTrusted = make(map[string]string)
	}
	a.autoUnlockTrusted[sessionID] = controllerID
	a.approvalMu.Unlock()
}

func (a *agent) clearSessionAutoUnlockTrusted(sessionID string) {
	if a == nil {
		return
	}
	a.approvalMu.Lock()
	if sessionID == "" {
		clear(a.autoUnlockTrusted)
	} else {
		delete(a.autoUnlockTrusted, sessionID)
	}
	a.approvalMu.Unlock()
}

func (a *agent) takeSessionAutoUnlockTrusted(sessionID, controllerID string) bool {
	if a == nil || strings.TrimSpace(sessionID) == "" || strings.TrimSpace(controllerID) == "" || strings.HasPrefix(controllerID, "guest-") {
		return false
	}
	a.approvalMu.Lock()
	defer a.approvalMu.Unlock()
	trusted := false
	if pending := a.pending[sessionID]; pending != nil && pending.controllerID == controllerID && pending.trusted {
		trusted = true
	}
	if a.autoUnlockTrusted[sessionID] == controllerID {
		trusted = true
	}
	delete(a.autoUnlockTrusted, sessionID)
	return trusted
}

func (a *agent) isTrustedController(controllerID string) bool {
	if a == nil || strings.TrimSpace(controllerID) == "" {
		return false
	}
	a.trustedMu.RLock()
	defer a.trustedMu.RUnlock()
	return a.trustedControllers[controllerID]
}

func (a *agent) markTrustedController(controllerID string) {
	if a == nil || strings.TrimSpace(controllerID) == "" {
		return
	}
	a.trustedMu.Lock()
	if a.trustedControllers == nil {
		a.trustedControllers = make(map[string]bool)
	}
	a.trustedControllers[controllerID] = true
	a.trustedMu.Unlock()
}

func (a *agent) acceptApprovedRequest(env protocol.Envelope, mode string) error {
	if a.signalConn() == nil {
		return errors.New("signaling connection is not ready")
	}
	sessionKind := a.peekPendingSessionKind(env.SessionID, env.DeviceID)
	initialCwd := a.peekPendingInitialCwd(env.SessionID, env.DeviceID)
	agentOnly := sessionKind == protocol.SessionKindAgent
	shellOnly := sessionKind == protocol.SessionKindShell
	filesOnly := sessionKind == protocol.SessionKindFiles
	portForwardOnly := sessionKind == protocol.SessionKindPortForward
	headless := isHeadlessAgentMode() || agentOnly || shellOnly || filesOnly || portForwardOnly
	var codecs []protocol.VideoCodec
	var videoCaps *protocol.VideoCodecCapabilities
	if !headless {
		support := detectVideoCodecSupportWithLogger(a.log)
		nativeCaps := probeNativeMediaCapabilities()
		codecs = filterAndMergeHostVideoCodecs(support.codecs, nativeCaps)
		videoCaps = a.hostVideoCapsWithSupport(codecs, nativeCaps, support.encoders)
		if len(codecs) == 0 && a.log != nil {
			a.log.Warn("session accepted with no RTP video codecs", "session_id", env.SessionID, "reason", support.probeErr)
		}
	}
	localNAT := natprobe.Default().Cached()
	if (localNAT.Type == "" || localNAT.Type == natprobe.TypeUnknown) && !a.forceRelay && a.client != nil {
		if stunURLs := natprobe.DefaultWarmUpSTUNURLs(a.client.BaseURL()); len(stunURLs) > 0 {
			ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
			localNAT = natprobe.Default().WaitOrCached(ctx, stunURLs, 1000*time.Millisecond)
			cancel()
		}
	}
	payload := protocol.SessionAcceptPayload{
		Accepted:     true,
		Headless:     headless,
		InitialCwd:   initialCwd,
		VideoCodecs:  codecs,
		VideoCaps:    videoCaps,
		Capabilities: a.sessionAcceptCapabilities(),
	}
	if agentOnly {
		payload.SessionKind = protocol.SessionKindAgent
	} else if shellOnly {
		payload.SessionKind = protocol.SessionKindShell
	} else if filesOnly {
		payload.SessionKind = protocol.SessionKindFiles
	} else if portForwardOnly {
		payload.SessionKind = protocol.SessionKindPortForward
	}
	if localNAT.Type != "" && localNAT.Type != natprobe.TypeUnknown {
		payload.NATType = localNAT.Type
		payload.NATPortStep = localNAT.PortStep
	}
	if len(codecs) > 0 {
		payload.VideoCodec = codecs[0]
	}
	reply, err := protocol.NewEnvelope(protocol.TypeSessionAccept, env.SessionID, a.localDeviceID(), env.DeviceID, payload)
	if err != nil {
		return err
	}
	if err := a.sendSignal(reply); err != nil {
		a.gate.Revoke(env.SessionID)
		return err
	}
	a.log.Info("session request approved", "session_id", env.SessionID, "mode", mode, "controller_device_id", env.DeviceID)
	a.startICEPrefetch(env.SessionID)
	return nil
}

func (a *agent) holdOfferForApproval(env protocol.Envelope) bool {
	a.approvalMu.Lock()
	defer a.approvalMu.Unlock()
	pending := a.pending[env.SessionID]
	if pending == nil || pending.controllerID != env.DeviceID {
		return false
	}
	if pending.approved && !pending.expiresAt.IsZero() && !time.Now().Before(pending.expiresAt) {
		delete(a.pending, env.SessionID)
		a.gate.Revoke(env.SessionID)
		return false
	}
	copyEnv := env
	pending.offer = &copyEnv
	return true
}

func (a *agent) holdICEForApproval(env protocol.Envelope) bool {
	a.approvalMu.Lock()
	defer a.approvalMu.Unlock()
	pending := a.pending[env.SessionID]
	if pending == nil || pending.controllerID != env.DeviceID {
		return false
	}
	if pending.approved && !pending.expiresAt.IsZero() && !time.Now().Before(pending.expiresAt) {
		delete(a.pending, env.SessionID)
		a.gate.Revoke(env.SessionID)
		return false
	}
	pending.ice = append(pending.ice, env)
	return true
}

func (a *agent) takePendingForOffer(sessionID, controllerID string) ([]protocol.Envelope, protocol.Permissions) {
	a.approvalMu.Lock()
	defer a.approvalMu.Unlock()
	pending := a.pending[sessionID]
	if pending == nil || pending.controllerID != controllerID {
		return nil, protocol.AllPermissions()
	}
	var permissions protocol.Permissions
	if pending.sessionKind == protocol.SessionKindAgent {
		permissions = protocol.AgentOnlyPermissions()
	} else if pending.sessionKind == protocol.SessionKindShell {
		permissions = protocol.ShellOnlyPermissions()
	} else if pending.sessionKind == protocol.SessionKindFiles {
		permissions = protocol.FilesOnlyPermissions()
	} else if pending.sessionKind == protocol.SessionKindPortForward {
		permissions = protocol.PortForwardOnlyPermissions()
	} else {
		permissions = sanitizeClipboardFilesPermission(pending.permissions.OrAllWhenEmpty())
	}
	delete(a.pending, sessionID)
	return append([]protocol.Envelope(nil), pending.ice...), permissions
}

func (a *agent) cancelApproval(sessionID string) {
	a.approvalMu.Lock()
	var cancel context.CancelFunc
	if sessionID == "" || a.approvalSession == sessionID {
		cancel = a.approvalCancel
		a.approvalSession = ""
		a.approvalCancel = nil
		a.approvalBusy = false
	}
	if sessionID == "" {
		clear(a.pending)
		clear(a.autoUnlockTrusted)
		clear(a.peerVideoCaps)
		clear(a.peerRequestedCodec)
	} else {
		delete(a.pending, sessionID)
		delete(a.autoUnlockTrusted, sessionID)
		delete(a.peerVideoCaps, sessionID)
		delete(a.peerRequestedCodec, sessionID)
	}
	a.approvalMu.Unlock()
	if sessionID != "" {
		a.clearSessionTransport(sessionID)
	} else {
		a.clearSessionTransport("")
	}
	if cancel != nil {
		cancel()
	}
}
