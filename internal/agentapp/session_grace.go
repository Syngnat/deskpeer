package agentapp

import (
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/protocol"
)

// shouldDeferSignalingDropEnd reports whether a session.end carrying the server's
// signaling-drop reason must not tear down the session: the WebRTC peer connection is
// still connected, so the media path is alive and only real ICE failure should end it.
func shouldDeferSignalingDropEnd(reason string, peerState webrtc.PeerConnectionState) bool {
	return reason == protocol.SessionEndReasonSignalingDropped && peerState == webrtc.PeerConnectionStateConnected
}

// peekSession returns the live session for sessionID without unregistering it.
func (a *agent) peekSession(sessionID string) *liveSession {
	if a == nil || sessionID == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureSessionsMapLocked()
	if s := a.sessions[sessionID]; s != nil {
		return s
	}
	if a.current != nil && a.current.id == sessionID {
		return a.current
	}
	return nil
}

// endSessionFromSignaling handles a session.end envelope coming from the signaling
// server. When the server reports that the peer's signaling connection dropped
// (SessionEndReasonSignalingDropped) but our WebRTC peer is still connected, the end is
// deferred: the P2P media path does not use the signaling server, and the peer-state
// handler (PeerConnectionStateFailed/Closed -> liveSession.close) tears the session down
// if the connection really died. Explicit ends (any other reason) close immediately.
func (a *agent) endSessionFromSignaling(sessionID, reason string) {
	if s := a.peekSession(sessionID); s != nil && s.peer != nil && shouldDeferSignalingDropEnd(reason, s.peer.ConnectionState()) {
		if a.log != nil {
			a.log.Info("deferring session end: peer signaling dropped but WebRTC peer still connected", "session_id", sessionID)
		}
		return
	}
	a.endSession(sessionID)
}
