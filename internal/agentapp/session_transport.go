package agentapp

import "syngnat.top/deskpeer/internal/protocol"

const maxSessionTransports = 128

type peerNATHint struct {
	natType  string
	portStep int
}

func (a *agent) setSessionTransport(sessionID, transport string) {
	if sessionID == "" {
		return
	}
	a.transportMu.Lock()
	if a.transports == nil {
		a.transports = make(map[string]string)
	}
	if len(a.transports) >= maxSessionTransports {
		for k := range a.transports {
			if k != sessionID {
				delete(a.transports, k)
				break
			}
		}
	}
	a.transports[sessionID] = protocol.NormalizeSessionTransport(transport)
	a.transportMu.Unlock()
}

func (a *agent) takeSessionTransport(sessionID string) string {
	a.transportMu.Lock()
	defer a.transportMu.Unlock()
	transport := protocol.NormalizeSessionTransport(a.transports[sessionID])
	delete(a.transports, sessionID)
	return transport
}

func (a *agent) setSessionTURNHost(sessionID, turnHost string) {
	if sessionID == "" {
		return
	}
	norm := protocol.NormalizeTURNHost(turnHost)
	a.transportMu.Lock()
	if norm == "" {
		delete(a.turnHosts, sessionID)
		a.transportMu.Unlock()
		return
	}
	if a.turnHosts == nil {
		a.turnHosts = make(map[string]string)
	}
	if len(a.turnHosts) >= maxSessionTransports {
		for k := range a.turnHosts {
			if k != sessionID {
				delete(a.turnHosts, k)
				break
			}
		}
	}
	a.turnHosts[sessionID] = norm
	a.transportMu.Unlock()
}

func (a *agent) takeSessionTURNHost(sessionID string) string {
	a.transportMu.Lock()
	defer a.transportMu.Unlock()
	host := protocol.NormalizeTURNHost(a.turnHosts[sessionID])
	delete(a.turnHosts, sessionID)
	return host
}

func (a *agent) setSessionPeerNAT(sessionID, natType string, portStep int) {
	if sessionID == "" {
		return
	}
	normType := protocol.NormalizeNATType(natType)
	normStep := protocol.ClampNATPortStep(portStep)
	if normType == "" && normStep == 0 {
		return
	}
	a.transportMu.Lock()
	if a.peerNATs == nil {
		a.peerNATs = make(map[string]peerNATHint)
	}
	if len(a.peerNATs) >= maxSessionTransports {
		for k := range a.peerNATs {
			if k != sessionID {
				delete(a.peerNATs, k)
				break
			}
		}
	}
	a.peerNATs[sessionID] = peerNATHint{natType: normType, portStep: normStep}
	a.transportMu.Unlock()
}

func (a *agent) takeSessionPeerNAT(sessionID string) (string, int) {
	a.transportMu.Lock()
	defer a.transportMu.Unlock()
	hint := a.peerNATs[sessionID]
	delete(a.peerNATs, sessionID)
	return hint.natType, hint.portStep
}

func (a *agent) clearSessionTransport(sessionID string) {
	a.transportMu.Lock()
	if sessionID == "" {
		clear(a.transports)
		clear(a.turnHosts)
		clear(a.peerNATs)
	} else {
		delete(a.transports, sessionID)
		delete(a.turnHosts, sessionID)
		delete(a.peerNATs, sessionID)
	}
	a.transportMu.Unlock()
}

// agentSessionICEPolicy returns the ICE policy for a session on the host agent.
// When the controller selects TURN mode (transport=="turn"), the controller
// already runs ICETransportPolicyRelay (local relay-only), so letting the agent
// gather both direct (host/srflx) and relay candidates allows ICE to pick a
// single-leg relay path (controller-relay <-> agent-srflx) that halves TURN
// server bandwidth while keeping relay <-> relay as fallback if direct UDP to
// the TURN server is blocked or the controller is an older release. Setting
// DESKPEER_FORCE_TURN on the agent still enforces local relay-only on both sides.
func agentSessionICEPolicy(transport string, envForceRelay bool) (turnRequested, forceRelay, p2pOnly bool) {
	turnRequested = envForceRelay || protocol.NormalizeSessionTransport(transport) == protocol.SessionTransportTURN
	forceRelay = envForceRelay
	p2pOnly = !turnRequested
	return turnRequested, forceRelay, p2pOnly
}
