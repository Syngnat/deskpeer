package agentapp

import (
	"errors"
	"strings"

	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/portforward"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/session"
)

func failClosedHostPolicy() hostsession.Policy {
	p := hostsession.DefaultPolicy()
	p.SetPortForwardEnabled(false)
	p.PortForwardLoopbackOnly = true
	return p
}

func (a *agent) loadHostPolicySafe() hostsession.Policy {
	if a == nil {
		return failClosedHostPolicy()
	}
	path := strings.TrimSpace(a.effectiveHostPolicyPath())
	if path == "" {
		return failClosedHostPolicy()
	}
	policy, err := hostsession.LoadPolicy(path)
	if err != nil {
		if a.log != nil {
			a.log.Warn("load host policy failed; failing closed for port forwarding", "path", path, "err", err)
		}
		return failClosedHostPolicy()
	}
	return policy
}

func (a *agent) validatePortForwardSessionRequest(env protocol.Envelope, req protocol.SessionRequestPayload) error {
	if protocol.NormalizeSessionKind(req.SessionKind) != protocol.SessionKindPortForward {
		return nil
	}
	if envFlag("DESKPEER_DISABLE_PORT_FORWARD") {
		a.sendReject(env, "Port forwarding is disabled on this device.")
		return errors.New("port forwarding is disabled")
	}
	policy := a.loadHostPolicySafe()
	if !policy.EffectivePortForwardEnabled() {
		a.sendReject(env, "Port forwarding is disabled in host settings on this device.")
		return errors.New("port forwarding is disabled in host policy")
	}
	if strings.HasPrefix(env.DeviceID, "guest-") && !a.currentGuestPolicy().DefaultPermissions.PortForward {
		a.sendReject(env, "Port forwarding is disabled for guest sessions on this device.")
		return errors.New("port forwarding is disabled for guest sessions")
	}
	return nil
}

func (s *liveSession) currentPortForwardHostPolicy() portforward.HostPolicy {
	p := portforward.DefaultHostPolicy()
	if s == nil {
		p.Enabled = false
		return p
	}
	if envFlag("DESKPEER_DISABLE_PORT_FORWARD") {
		p.Enabled = false
		return p
	}
	perms := s.currentPermissions()
	if !perms.PortForward {
		p.Enabled = false
		return p
	}
	hostPol := hostsession.DefaultPolicy()
	if s.agent == nil {
		p.Enabled = false
		return p
	}
	hostPol = s.agent.loadHostPolicySafe()
	if !hostPol.EffectivePortForwardEnabled() {
		p.Enabled = false
		return p
	}
	p.Enabled = true
	p.LoopbackOnly = hostPol.PortForwardLoopbackOnly
	p.AllowReverse = true
	// Only same-account owner sessions (trusted && non-guest && non-external)
	// may bind non-loopback reverse listeners when LoopbackOnly is off.
	isOwner := s.trusted && !s.isExternalGuest() && !s.externalGrant
	p.AllowReverseLAN = isOwner && !p.LoopbackOnly
	return p.Normalized()
}

func (s *liveSession) sendPortForwardMode() {
	control := s.controlChannel()
	if control == nil {
		return
	}
	enabled := true
	_ = session.SendControl(control, protocol.ControlMessage{
		Type:    protocol.ControlPortForwardMode,
		Enabled: &enabled,
	})
}

func (s *liveSession) newHostPortForwardMux(dc *webrtc.DataChannel) *portforward.Mux {
	return portforward.NewMux(portforward.MuxOptions{
		Role:           portforward.RoleHost,
		Transport:      portforward.DataChannelTransport{DC: dc},
		PolicyProvider: s.currentPortForwardHostPolicy,
	})
}

func (s *liveSession) bindPortForwardChannel(dc *webrtc.DataChannel, mux *portforward.Mux) {
	if dc == nil || mux == nil {
		return
	}
	dc.OnOpen(func() {
		sendPortForwardHelloAsync(mux)
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		mux.HandleMessage(msg.Data)
	})
	dc.OnClose(func() {
		s.channelsMu.Lock()
		wasCurrent := s.channels.PortForward == dc
		if wasCurrent {
			s.channels.PortForward = nil
		}
		s.channelsMu.Unlock()
		if wasCurrent {
			go s.stopPortForwardMux(mux)
		}
	})
}

func (s *liveSession) installHostPortForwardMux(dc *webrtc.DataChannel) {
	if s == nil || dc == nil {
		return
	}
	mux := s.newHostPortForwardMux(dc)
	s.pfMu.Lock()
	if s.pfClosed {
		s.pfMu.Unlock()
		mux.Close()
		return
	}
	old := s.pfMux
	s.pfMux = mux
	s.pfMu.Unlock()
	if old != nil && old != mux {
		old.Close()
	}
	s.bindPortForwardChannel(dc, mux)
	if dc.ReadyState() == webrtc.DataChannelStateOpen {
		sendPortForwardHelloAsync(mux)
	}
}

func (s *liveSession) ensurePortForwardMux() {
	if s == nil {
		return
	}
	s.pfMu.Lock()
	if s.pfClosed || s.pfMux != nil {
		s.pfMu.Unlock()
		return
	}
	s.pfMu.Unlock()
	s.channelsMu.RLock()
	dc := s.channels.PortForward
	s.channelsMu.RUnlock()
	if dc == nil {
		return
	}
	state := dc.ReadyState()
	if state == webrtc.DataChannelStateClosing || state == webrtc.DataChannelStateClosed {
		return
	}
	s.installHostPortForwardMux(dc)
}

func (s *liveSession) attachPortForwardChannel(dc *webrtc.DataChannel) {
	if dc == nil {
		return
	}
	if s.agentOnly || s.shellOnly || s.filesOnly {
		return
	}
	s.pfMu.Lock()
	if s.pfClosed {
		s.pfMu.Unlock()
		return
	}
	s.pfMu.Unlock()
	s.channelsMu.Lock()
	s.channels.PortForward = dc
	s.channelsMu.Unlock()
	s.installHostPortForwardMux(dc)
}

func (s *liveSession) notifyPortForwardCapsChanged() {
	if s == nil {
		return
	}
	if s.currentPermissions().PortForward {
		s.ensurePortForwardMux()
	}
	s.pfMu.Lock()
	mux := s.pfMux
	s.pfMu.Unlock()
	sendPortForwardHelloAsync(mux)
}

func (s *liveSession) refreshPortForwardPolicy() {
	if s == nil {
		return
	}
	s.pfMu.Lock()
	mux := s.pfMux
	s.pfMu.Unlock()
	if mux != nil && !mux.Closed() {
		mux.ApplyHostPolicy(s.currentPortForwardHostPolicy())
	}
	s.notifyPortForwardCapsChanged()
}

func (s *liveSession) stopPortForward() {
	if s == nil {
		return
	}
	s.pfMu.Lock()
	mux := s.pfMux
	s.pfMux = nil
	s.pfMu.Unlock()
	if mux != nil {
		mux.Close()
	}
}

func (s *liveSession) stopPortForwardMux(target *portforward.Mux) {
	if s == nil || target == nil {
		return
	}
	s.pfMu.Lock()
	if s.pfMux != target {
		s.pfMu.Unlock()
		return
	}
	s.pfMux = nil
	s.pfMu.Unlock()
	target.Close()
}

func (s *liveSession) closePortForward() {
	if s == nil {
		return
	}
	s.pfMu.Lock()
	s.pfClosed = true
	mux := s.pfMux
	s.pfMux = nil
	s.pfMu.Unlock()
	if mux != nil {
		mux.Close()
	}
}

func sendPortForwardHelloAsync(mux *portforward.Mux) {
	if mux == nil || mux.Closed() {
		return
	}
	go func() {
		if !mux.Closed() {
			_ = mux.SendHello()
		}
	}()
}
