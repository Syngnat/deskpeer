package main

import (
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
)

// shouldDeferSignalingDropSessionEnd reports whether a session.end carrying the
// server's signaling-drop reason (SessionEndReasonSignalingDropped) must not end the
// session: P2P media does not flow through the signaling server, so while the WebRTC
// peer connection is still connected the session is healthy and only real ICE failure
// (PeerConnectionStateFailed/Closed handlers) should end it.
func shouldDeferSignalingDropSessionEnd(reason string, cs *controllerSession) bool {
	if reason != protocol.SessionEndReasonSignalingDropped || cs == nil {
		return false
	}
	cs.mu.Lock()
	peer := cs.peer
	cs.mu.Unlock()
	return cs.mediaConnected.Load() && peer != nil && peer.ConnectionState() == webrtc.PeerConnectionStateConnected
}
