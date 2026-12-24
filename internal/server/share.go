package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"syngnat.top/deskpeer/internal/auth"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/store"
)

const (
	shareSessionTTL      = 7 * 24 * time.Hour
	shareRegisterWindow  = 5 * time.Minute
	shareRegisterAttempt = 12
	maxShareTargets      = 4096
	registryPruneEvery   = 30 * time.Second
)

type shareTarget struct {
	target    store.Device
	expiresAt time.Time
}

type shareRegistry struct {
	mu        sync.Mutex
	byToken   map[string]*shareTarget
	lastPrune time.Time
}

type shareRegisterRequest struct {
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	PublicKey string `json:"public_key"`
	DeviceID  string `json:"device_id,omitempty"`
	Token     string `json:"token,omitempty"`
}

type shareRegistration struct {
	DeviceID   string     `json:"device_id"`
	DeviceCode string     `json:"device_code,omitempty"`
	Token      string     `json:"token"`
	ExpiresAt  int64      `json:"expires_at"`
	Target     deviceJSON `json:"target"`
}

type shareContextKey struct{}

func newShareRegistry() *shareRegistry {
	return &shareRegistry{byToken: make(map[string]*shareTarget)}
}

func (r *shareRegistry) create(name, platform, publicKey string) (shareRegistration, error) {
	token, err := auth.NewOpaqueToken()
	if err != nil {
		return shareRegistration{}, err
	}
	deviceToken, err := auth.NewOpaqueToken()
	if err != nil {
		return shareRegistration{}, err
	}
	now := time.Now().UTC()
	device := store.Device{
		ID:        "share-" + deviceToken,
		Name:      name,
		Platform:  platform,
		PublicKey: publicKey,
		Role:      store.DeviceRoleTarget,
		CreatedAt: now,
	}
	expiresAt := now.Add(shareSessionTTL)
	r.mu.Lock()
	if now.Sub(r.lastPrune) >= registryPruneEvery || len(r.byToken) >= maxShareTargets {
		r.pruneLocked(now)
	}
	if len(r.byToken) >= maxShareTargets {
		r.mu.Unlock()
		return shareRegistration{}, errors.New("too many active share targets")
	}
	r.byToken[auth.HashToken(token)] = &shareTarget{target: device, expiresAt: expiresAt}
	r.mu.Unlock()
	return shareRegistration{
		DeviceID:  device.ID,
		Token:     token,
		ExpiresAt: expiresAt.Unix(),
		Target:    toDeviceJSON(device),
	}, nil
}

func (r *shareRegistry) put(token string, device store.Device, expiresAt time.Time) {
	key := auth.HashToken(token)
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	if now.Sub(r.lastPrune) >= registryPruneEvery || len(r.byToken) >= maxShareTargets {
		r.pruneLocked(now)
	}
	r.byToken[key] = &shareTarget{target: device, expiresAt: expiresAt}
}

func (r *shareRegistry) lookup(token string) (*shareTarget, bool) {
	key := auth.HashToken(token)
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	if now.Sub(r.lastPrune) >= registryPruneEvery {
		r.pruneLocked(now)
	}
	target, ok := r.byToken[key]
	if !ok {
		return nil, false
	}
	if !now.Before(target.expiresAt) {
		delete(r.byToken, key)
		return nil, false
	}
	return target, true
}

func (r *shareRegistry) pruneLocked(now time.Time) {
	r.lastPrune = now
	for key, target := range r.byToken {
		if !now.Before(target.expiresAt) {
			delete(r.byToken, key)
		}
	}
}

func (s *Server) requireShare(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r.Header.Get("Authorization"))
		if token == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing share token")
			return
		}
		target, ok := s.shares.lookup(token)
		if !ok && s.store != nil {
			if sh, err := s.store.GetShareDeviceByTokenHash(r.Context(), auth.HashToken(token)); err == nil {
				exp := time.Now().UTC().Add(shareSessionTTL)
				dev := sh.ToDevice()
				s.shares.put(token, dev, exp)
				target = &shareTarget{target: dev, expiresAt: exp}
				ok = true
			}
		}
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired share token")
			return
		}
		ctx := context.WithValue(r.Context(), shareContextKey{}, target)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func shareFromContext(ctx context.Context) (*shareTarget, bool) {
	target, ok := ctx.Value(shareContextKey{}).(*shareTarget)
	return target, ok
}

func (s *Server) handleShareRegister(w http.ResponseWriter, r *http.Request) {
	if !s.shareRegisterLimiter.Allow(s.rateLimitIP(r)) {
		writeRateLimited(w, shareRegisterWindow, "too many share registrations; try again later")
		return
	}
	var req shareRegisterRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "DeskPeer PC"
	}
	if len(name) > 128 {
		writeError(w, http.StatusBadRequest, "invalid_request", "device name is too long")
		return
	}
	platform := strings.TrimSpace(req.Platform)
	if platform == "" {
		platform = "unknown"
	}
	if len(platform) > 64 {
		writeError(w, http.StatusBadRequest, "invalid_request", "platform is too long")
		return
	}
	publicKey := strings.TrimSpace(req.PublicKey)
	if publicKey == "" || len(publicKey) > 4096 {
		writeError(w, http.StatusBadRequest, "invalid_request", "public_key is required")
		return
	}
	if s.store != nil {
		resumeToken := strings.TrimSpace(req.Token)
		if resumeToken == "" {
			resumeToken = bearerToken(r.Header.Get("Authorization"))
		}
		if resumeToken != "" {
			if sh, err := s.store.GetShareDeviceByTokenHash(r.Context(), auth.HashToken(resumeToken)); err == nil && sh.PublicKey == publicKey {
				_ = s.store.UpdateShareDeviceMeta(r.Context(), sh.ID, name, platform)
				sh.Name = name
				sh.Platform = platform
				sh.LastSeenAt = time.Now().UTC()
				dev := sh.ToDevice()
				exp := time.Now().UTC().Add(shareSessionTTL)
				s.shares.put(resumeToken, dev, exp)
				writeJSON(w, http.StatusOK, shareRegistration{
					DeviceID:   dev.ID,
					DeviceCode: dev.DeviceCode,
					Token:      resumeToken,
					ExpiresAt:  exp.Unix(),
					Target:     toDeviceJSON(dev),
				})
				return
			}
		}
		token, err := auth.NewOpaqueToken()
		if err != nil {
			s.log.Error("create share token", "err", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "could not create share device")
			return
		}
		deviceToken, err := auth.NewOpaqueToken()
		if err != nil {
			s.log.Error("create share device id", "err", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "could not create share device")
			return
		}
		sh, err := s.store.CreateShareDevice(r.Context(), "share-"+deviceToken, name, platform, publicKey, auth.HashToken(token))
		if err != nil {
			s.log.Error("persist share device", "err", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "could not create share device")
			return
		}
		dev := sh.ToDevice()
		exp := time.Now().UTC().Add(shareSessionTTL)
		s.shares.put(token, dev, exp)
		writeJSON(w, http.StatusCreated, shareRegistration{
			DeviceID:   dev.ID,
			DeviceCode: dev.DeviceCode,
			Token:      token,
			ExpiresAt:  exp.Unix(),
			Target:     toDeviceJSON(dev),
		})
		return
	}
	result, err := s.shares.create(name, platform, publicKey)
	if err != nil {
		s.log.Error("create share device", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not create share device")
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleShareCode(w http.ResponseWriter, r *http.Request) {
	if !s.codeLimiter.Allow(s.rateLimitIP(r)) {
		writeRateLimited(w, codeAttemptWindow, "too many remote code requests; try again later")
		return
	}
	target, ok := shareFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing share target")
		return
	}
	result, err := s.guests.create(target.target, "", s.deviceCodeTakenFunc(r.Context()))
	if err != nil {
		s.log.Error("create share code", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not create remote code")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleShareICE(w http.ResponseWriter, r *http.Request) {
	if !s.iceLimiter.Allow(s.rateLimitIP(r)) {
		writeRateLimited(w, iceAttemptWindow, "too many ICE requests; try again later")
		return
	}
	target, ok := shareFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing share target")
		return
	}
	now := time.Now().UTC()
	ttl := clampTTL(s.cfg.TURNTTL, target.expiresAt, now)
	if ttl <= 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized", "share token expired")
		return
	}
	_, online := s.hub.get(target.target.ID)
	if !online || !s.hub.hasSessionFor(target.target.ID) {
		writeJSON(w, http.StatusOK, iceResponse{
			URLs:      s.stunOnlyURLs(),
			ExpiresAt: now.Add(ttl).Unix(),
		})
		return
	}
	peerUserID := s.hub.activeSessionPeerUserID(target.target.ID)
	writeJSON(w, http.StatusOK, s.buildICEResponseForUser(r.Context(), peerUserID, target.target.ID, ttl, now))
}

func (s *Server) handleShareWebSocket(w http.ResponseWriter, r *http.Request) {
	target, ok := shareFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing share target")
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols: []string{"deskpeer.v1"},
	})
	if err != nil {
		s.log.Warn("share websocket accept failed", "err", err)
		return
	}

	s.wsWG.Add(1)
	defer s.wsWG.Done()

	conn.SetReadLimit(wsReadLimit)
	baseCtx, cancel := context.WithDeadline(s.lifecycleCtx, target.expiresAt)
	defer cancel()
	wsCtx, stopKeepalive := startWSKeepalive(baseCtx, conn)
	defer stopKeepalive()
	helloDeadline := time.Now().Add(wsHelloTimeout)
	c := &client{hub: s.hub, conn: conn, share: target}
	defer func() {
		deviceID := c.deviceID
		s.hub.remove(c)
		if deviceID != "" {
			s.broadcastPresenceToExternalGrants(s.lifecycleCtx, deviceID, false)
		}
		_ = conn.Close(websocket.StatusNormalClosure, "bye")
	}()

	for {
		messageType, data, err := readWSFrame(wsCtx, conn, c, helloDeadline)
		if err != nil {
			return
		}
		if messageType != websocket.MessageText {
			continue
		}
		var env protocol.Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			s.reportWSError(wsCtx, c, env, "invalid_json", "message must be valid JSON", err)
			continue
		}
		if err := env.Validate(); err != nil {
			s.reportWSError(wsCtx, c, env, "invalid_message", err.Error(), err)
			continue
		}
		if err := s.handleShareWSMessage(wsCtx, c, env); err != nil {
			s.reportWSError(wsCtx, c, env, "message_failed", err.Error(), err)
		}
	}
}

func (s *Server) handleShareWSMessage(ctx context.Context, c *client, env protocol.Envelope) error {
	if c.share == nil || !time.Now().UTC().Before(c.share.expiresAt) {
		return errors.New("share token expired")
	}
	switch env.Type {
	case protocol.TypeClientHello:
		return s.handleShareHello(c, env)
	case protocol.TypePing:
		pong, err := protocol.NewEnvelope(protocol.TypePong, env.SessionID, c.deviceID, env.DeviceID, nil)
		if err != nil {
			return err
		}
		return c.send(ctx, pong)
	case protocol.TypeSessionAccept, protocol.TypeSignalAnswer, protocol.TypeSignalICE:
		return s.forwardToTarget(ctx, c, env, false)
	case protocol.TypeSessionReject, protocol.TypeSessionEnd:
		err := s.forwardToTarget(ctx, c, env, false)
		s.hub.removeSession(env.SessionID, c.deviceID)
		return err
	case protocol.TypeGrantDecision:
		return s.handleWSGrantDecision(ctx, c, env)
	default:
		return errors.New("unsupported share message type")
	}
}

func (s *Server) handleShareHello(c *client, env protocol.Envelope) error {
	if c.deviceID != "" {
		return errors.New("client already registered")
	}
	if c.share == nil || env.DeviceID != c.share.target.ID {
		return errors.New("share device_id does not match token")
	}
	c.deviceID = c.share.target.ID
	if old := s.hub.add(c); old != nil && old != c {
		old.close(websocket.StatusPolicyViolation, "device connected elsewhere")
	}
	if s.store != nil {
		_ = s.store.TouchShareDevice(s.lifecycleCtx, c.deviceID)
	}
	s.broadcastPresenceToExternalGrants(s.lifecycleCtx, c.deviceID, true)
	return nil
}
