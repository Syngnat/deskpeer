package server

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/coder/websocket"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/store"
)

const maxSessionsPerClient = 64

// defaultOrphanGrace is how long a session stays mapped after one side's signaling
// WebSocket drops before the server ends it and notifies the surviving peer. P2P media
// does not flow through the signaling server, so a transient WS drop (Wi-Fi power
// save, NAT blip, reconnect race) must not kill a healthy session.
const defaultOrphanGrace = 60 * time.Second

type sessionPeers struct {
	controller string
	target     string
}

type client struct {
	hub          *hub
	conn         *websocket.Conn
	user         store.User
	guest        *guestMember
	share        *shareTarget
	deviceID     string
	deviceName   string
	deviceRole   string
	appVersion   string
	capabilities []string
	writeMu      sync.Mutex
}

type wolRelayReply struct {
	deviceID string
	payload  protocol.WoLResultPayload
}

type wolWaiter struct {
	expected map[string]struct{}
	ch       chan wolRelayReply
}

const remoteUpdateStatusTTL = 15 * time.Minute

type hub struct {
	mu             sync.RWMutex
	clients        map[string]*client
	sessions       map[string]sessionPeers
	wolWaiters     map[string]*wolWaiter
	orphans        map[string]*orphanedSession
	updateStatuses map[string]protocol.DeviceUpdateStatusPayload
	// orphanGrace is how long a dropped connection's sessions survive before the
	// delayed session.end fires; tests shrink it.
	orphanGrace time.Duration
	// notifyOrphanEnd delivers the delayed session.end to the surviving peer;
	// replaceable in tests.
	notifyOrphanEnd func(peer *client, sessionID, fromID, reason string)
}

type orphanedSession struct {
	sessionID string
	timer     *time.Timer
}

func newHub() *hub {
	h := &hub{
		clients:        make(map[string]*client),
		sessions:       make(map[string]sessionPeers),
		wolWaiters:     make(map[string]*wolWaiter),
		orphans:        make(map[string]*orphanedSession),
		updateStatuses: make(map[string]protocol.DeviceUpdateStatusPayload),
		orphanGrace:    defaultOrphanGrace,
	}
	h.notifyOrphanEnd = func(peer *client, sessionID, fromID, reason string) {
		env, err := protocol.NewEnvelope(protocol.TypeSessionEnd, sessionID, fromID, peer.deviceID, protocol.SessionEndPayload{Reason: reason})
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = peer.send(ctx, env)
	}
	return h
}

func (h *hub) add(c *client) *client {
	h.mu.Lock()
	defer h.mu.Unlock()
	old := h.clients[c.deviceID]
	if old != nil && old != c {
		// Same device reconnected while its previous connection was still registered:
		// keep the historical eviction semantics and drop its sessions immediately.
		for sessionID, peers := range h.sessions {
			if peers.controller == c.deviceID || peers.target == c.deviceID {
				delete(h.sessions, sessionID)
				h.cancelOrphanLocked(sessionID)
			}
		}
	} else {
		// The device came back after its WS dropped: revive sessions still inside the
		// orphan grace window instead of letting the delayed end fire.
		for sessionID, peers := range h.sessions {
			if peers.controller == c.deviceID || peers.target == c.deviceID {
				h.cancelOrphanLocked(sessionID)
			}
		}
	}
	h.clients[c.deviceID] = c
	return old
}

func (h *hub) remove(c *client) bool {
	h.mu.Lock()
	if current, ok := h.clients[c.deviceID]; !ok || current != c {
		h.mu.Unlock()
		return false
	}
	delete(h.clients, c.deviceID)
	// Do not end the sessions immediately: keep them mapped during the orphan grace
	// window so a transient WS drop does not kill a healthy P2P session. If the device
	// does not reconnect in time, expireOrphan deletes the session and notifies the peer.
	for sessionID, peers := range h.sessions {
		var otherID string
		if peers.controller == c.deviceID {
			otherID = peers.target
		} else if peers.target == c.deviceID {
			otherID = peers.controller
		}
		if otherID == "" || otherID == c.deviceID {
			continue
		}
		entry := &orphanedSession{sessionID: sessionID}
		h.orphans[sessionID] = entry
		entry.timer = time.AfterFunc(h.orphanGrace, func() { h.expireOrphan(sessionID, c.deviceID) })
	}
	h.mu.Unlock()
	return true
}

// cancelOrphanLocked stops and forgets a pending orphan timer. Caller holds h.mu.
func (h *hub) cancelOrphanLocked(sessionID string) {
	if entry, ok := h.orphans[sessionID]; ok {
		entry.timer.Stop()
		delete(h.orphans, sessionID)
	}
}

// expireOrphan fires when the grace window elapsed without the device reconnecting:
// it deletes the session and sends the surviving peer a session.end carrying
// SessionEndReasonSignalingDropped so receivers can tell it apart from an explicit end.
func (h *hub) expireOrphan(sessionID, fromID string) {
	h.mu.Lock()
	if _, ok := h.orphans[sessionID]; !ok {
		h.mu.Unlock()
		return
	}
	delete(h.orphans, sessionID)
	peers, ok := h.sessions[sessionID]
	if !ok {
		h.mu.Unlock()
		return
	}
	delete(h.sessions, sessionID)
	peerID := peers.controller
	if peerID == fromID {
		peerID = peers.target
	}
	peer := h.clients[peerID]
	notify := h.notifyOrphanEnd
	h.mu.Unlock()
	if peer != nil && peerID != "" && peerID != fromID {
		notify(peer, sessionID, fromID, protocol.SessionEndReasonSignalingDropped)
	}
}

func (h *hub) get(deviceID string) (*client, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	c, ok := h.clients[deviceID]
	return c, ok
}

func (h *hub) addSession(sessionID, controller, target string) error {
	if sessionID == "" {
		return errors.New("session_id is required")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if existing, ok := h.sessions[sessionID]; ok {
		if existing.controller != controller || existing.target != target {
			return errors.New("session_id is already active for other devices")
		}
		h.cancelOrphanLocked(sessionID)
		return nil
	}
	activeForController := 0
	for _, peers := range h.sessions {
		if peers.controller == controller || peers.target == controller {
			activeForController++
		}
	}
	if activeForController >= maxSessionsPerClient {
		return errors.New("too many active sessions for device")
	}
	h.sessions[sessionID] = sessionPeers{controller: controller, target: target}
	return nil
}

func (h *hub) peer(sessionID, deviceID string) (string, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	peers, ok := h.sessions[sessionID]
	if !ok {
		return "", false
	}
	switch deviceID {
	case peers.controller:
		return peers.target, true
	case peers.target:
		return peers.controller, true
	default:
		return "", false
	}
}

func (h *hub) hasSessionFor(deviceID string) bool {
	if deviceID == "" {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, peers := range h.sessions {
		if peers.controller == deviceID || peers.target == deviceID {
			return true
		}
	}
	return false
}

// activeSessionPeerUserID returns the signed-in user ID of the peer currently
// connected to deviceID when every active session for deviceID belongs to a
// single signed-in user (no anonymous guest or multi-account ambiguity).
func (h *hub) activeSessionPeerUserID(deviceID string) string {
	if deviceID == "" {
		return ""
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	var matchedUserID string
	for _, peers := range h.sessions {
		var peerID string
		if peers.target == deviceID {
			peerID = peers.controller
		} else if peers.controller == deviceID {
			peerID = peers.target
		} else {
			continue
		}
		peer, ok := h.clients[peerID]
		if !ok || peer.guest != nil || peer.share != nil || peer.user.ID == "" {
			return ""
		}
		if matchedUserID == "" {
			matchedUserID = peer.user.ID
		} else if matchedUserID != peer.user.ID {
			return ""
		}
	}
	return matchedUserID
}

func (h *hub) removeSession(sessionID, requesterDeviceID string) {
	if sessionID == "" || requesterDeviceID == "" {
		return
	}
	h.mu.Lock()
	if peers, ok := h.sessions[sessionID]; ok && (peers.controller == requesterDeviceID || peers.target == requesterDeviceID) {
		delete(h.sessions, sessionID)
		h.cancelOrphanLocked(sessionID)
	}
	h.mu.Unlock()
}

func (h *hub) closeAll() {
	h.mu.Lock()
	clients := make([]*client, 0, len(h.clients))
	for _, c := range h.clients {
		clients = append(clients, c)
	}
	h.clients = make(map[string]*client)
	h.sessions = make(map[string]sessionPeers)
	for _, entry := range h.orphans {
		entry.timer.Stop()
	}
	h.orphans = make(map[string]*orphanedSession)
	h.mu.Unlock()
	for _, c := range clients {
		c.close(websocket.StatusGoingAway, "server shutting down")
	}
}

func (h *hub) userClients(userID string) []*client {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*client, 0)
	for _, c := range h.clients {
		if c.guest == nil && c.share == nil && c.user.ID == userID {
			out = append(out, c)
		}
	}
	return out
}

func (h *hub) onlineWoLRelays(userID, excludeDeviceID string) []*client {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*client, 0)
	for _, c := range h.clients {
		if c.guest != nil || c.share != nil || c.user.ID != userID {
			continue
		}
		if c.deviceID == "" || c.deviceID == excludeDeviceID {
			continue
		}
		if !protocol.HasCapability(c.capabilities, protocol.CapabilityWoLRelay) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (h *hub) onlineUpdateTargets(userID, excludeDeviceID string) []*client {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*client, 0)
	for _, c := range h.clients {
		if c.guest != nil || c.share != nil || c.user.ID != userID {
			continue
		}
		if c.deviceID == "" || c.deviceID == excludeDeviceID {
			continue
		}
		if !roleSupportsRemoteUpdate(c.deviceRole) {
			continue
		}
		if !protocol.HasCapability(c.capabilities, protocol.CapabilityRemoteUpdate) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (h *hub) setUpdateStatus(deviceID string, status protocol.DeviceUpdateStatusPayload) {
	if deviceID == "" {
		return
	}
	if status.UpdatedAt <= 0 {
		status.UpdatedAt = time.Now().UTC().Unix()
	}
	status.DeviceID = deviceID
	h.mu.Lock()
	if h.updateStatuses == nil {
		h.updateStatuses = make(map[string]protocol.DeviceUpdateStatusPayload)
	}
	h.updateStatuses[deviceID] = status
	h.mu.Unlock()
}

func (h *hub) getUpdateStatus(deviceID string) (protocol.DeviceUpdateStatusPayload, bool) {
	if deviceID == "" {
		return protocol.DeviceUpdateStatusPayload{}, false
	}
	h.mu.RLock()
	st, ok := h.updateStatuses[deviceID]
	h.mu.RUnlock()
	if !ok {
		return protocol.DeviceUpdateStatusPayload{}, false
	}
	if st.UpdatedAt > 0 && time.Since(time.Unix(st.UpdatedAt, 0)) > remoteUpdateStatusTTL {
		h.clearUpdateStatus(deviceID)
		return protocol.DeviceUpdateStatusPayload{}, false
	}
	return st, true
}

func (h *hub) clearUpdateStatus(deviceID string) {
	if deviceID == "" {
		return
	}
	h.mu.Lock()
	delete(h.updateStatuses, deviceID)
	h.mu.Unlock()
}

func (h *hub) registerWoLWaiter(requestID string, expectedDeviceIDs []string) (<-chan wolRelayReply, func()) {
	expected := make(map[string]struct{}, len(expectedDeviceIDs))
	for _, id := range expectedDeviceIDs {
		if id != "" {
			expected[id] = struct{}{}
		}
	}
	w := &wolWaiter{
		expected: expected,
		ch:       make(chan wolRelayReply, len(expected)+1),
	}
	h.mu.Lock()
	if h.wolWaiters == nil {
		h.wolWaiters = make(map[string]*wolWaiter)
	}
	h.wolWaiters[requestID] = w
	h.mu.Unlock()
	cleanup := func() {
		h.mu.Lock()
		if cur, ok := h.wolWaiters[requestID]; ok && cur == w {
			delete(h.wolWaiters, requestID)
		}
		h.mu.Unlock()
	}
	return w.ch, cleanup
}

func (h *hub) resolveWoLResult(deviceID string, payload protocol.WoLResultPayload) bool {
	if deviceID == "" || payload.RequestID == "" {
		return false
	}
	h.mu.Lock()
	w, ok := h.wolWaiters[payload.RequestID]
	if !ok {
		h.mu.Unlock()
		return false
	}
	if _, expected := w.expected[deviceID]; !expected {
		h.mu.Unlock()
		return false
	}
	delete(w.expected, deviceID)
	ch := w.ch
	h.mu.Unlock()
	select {
	case ch <- wolRelayReply{deviceID: deviceID, payload: payload}:
	default:
	}
	return true
}

func (c *client) send(ctx context.Context, env protocol.Envelope) error {
	data, err := json.Marshal(env)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return c.conn.Write(writeCtx, websocket.MessageText, data)
}

func (c *client) sendError(ctx context.Context, request protocol.Envelope, code, message string) {
	env, err := protocol.NewEnvelope(protocol.TypeError, request.SessionID, c.deviceID, request.DeviceID, protocol.ErrorPayload{
		Code:    code,
		Message: message,
	})
	if err != nil {
		return
	}
	_ = c.send(ctx, env)
}

func (c *client) close(code websocket.StatusCode, reason string) {
	_ = c.conn.Close(code, reason)
}
