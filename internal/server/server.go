package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"syngnat.top/deskpeer/internal/config"
	"syngnat.top/deskpeer/internal/mailer"
	"syngnat.top/deskpeer/internal/store"
)

const Version = "0.1.27"

type userContextKey struct{}

type Server struct {
	cfg                             config.Config
	store                           *store.Store
	log                             *slog.Logger
	hub                             *hub
	lifecycleCtx                    context.Context
	lifecycleCancel                 context.CancelFunc
	shutdownMu                      sync.Mutex
	closing                         bool
	wsWG                            sync.WaitGroup
	argonSem                        chan struct{}
	dummyHashOnce                   sync.Once
	dummyPasswordHash               string
	loginLimiter                    *attemptLimiter
	loginAccountLimiter             *attemptLimiter
	registerLimiter                 *attemptLimiter
	iceLimiter                      *attemptLimiter
	codeLimiter                     *attemptLimiter
	guests                          *guestRegistry
	guestJoinLimiter                *attemptLimiter
	unattendedIPLimiter             *attemptLimiter
	unattendedTargetLimiter         *attemptLimiter
	shares                          *shareRegistry
	shareRegisterLimiter            *attemptLimiter
	grants                          *grantRegistry
	grantRequestLimiter             *attemptLimiter
	qrAuth                          *qrAuthRegistry
	qrStartLimiter                  *attemptLimiter
	qrPollLimiter                   *attemptLimiter
	qrApproveLimiter                *attemptLimiter
	agentSessionLimiter             *attemptLimiter
	wolLimiter                      *attemptLimiter
	remoteUpdateLimiter             *attemptLimiter
	passwordResetIPLimiter          *attemptLimiter
	passwordResetAccountLimiter     *attemptLimiter
	passwordResetConfirmIPLimiter   *attemptLimiter
	passwordResetConfirmAcctLimiter *attemptLimiter
	emailCodeIPDailyLimiter         *attemptLimiter
	emailCodeGlobalHourlyLimiter    *attemptLimiter
	registerConfirmAcctLimiter      *attemptLimiter
	changePasswordLimiter           *attemptLimiter
	mailerMu                        sync.RWMutex
	mailer                          mailer.Sender
	trustedProxies                  []netip.Prefix
	cfProxies                       []netip.Prefix
}

func New(cfg config.Config, st *store.Store, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		cfg:                             cfg,
		store:                           st,
		log:                             logger,
		hub:                             newHub(),
		lifecycleCtx:                    ctx,
		lifecycleCancel:                 cancel,
		argonSem:                        make(chan struct{}, 4),
		loginLimiter:                    newAttemptLimiter(loginAttemptLimit, loginAttemptWindow),
		loginAccountLimiter:             newAttemptLimiter(loginAccountAttemptLimit, loginAccountAttemptWindow),
		registerLimiter:                 newAttemptLimiter(registerAttemptLimit, registerAttemptWindow),
		iceLimiter:                      newAttemptLimiter(iceAttemptLimit, iceAttemptWindow),
		codeLimiter:                     newAttemptLimiter(codeAttemptLimit, codeAttemptWindow),
		guests:                          newGuestRegistry(),
		guestJoinLimiter:                newAttemptLimiter(guestJoinAttempt, guestJoinWindow),
		unattendedIPLimiter:             newAttemptLimiter(unattendedIPAttemptLimit, unattendedAttemptWindow),
		unattendedTargetLimiter:         newAttemptLimiter(unattendedTargetAttemptLimit, unattendedAttemptWindow),
		shares:                          newShareRegistry(),
		shareRegisterLimiter:            newAttemptLimiter(shareRegisterAttempt, shareRegisterWindow),
		grants:                          newGrantRegistry(),
		grantRequestLimiter:             newAttemptLimiter(grantRequestAttemptLimit, grantRequestWindow),
		qrAuth:                          newQRAuthRegistry(),
		qrStartLimiter:                  newAttemptLimiter(qrAuthStartLimit, qrAuthStartWindow),
		qrPollLimiter:                   newAttemptLimiter(qrAuthPollLimit, qrAuthPollWindow),
		qrApproveLimiter:                newAttemptLimiter(qrAuthApproveLimit, qrAuthApproveWindow),
		agentSessionLimiter:             newAttemptLimiter(agentSessionAttemptLimit, agentSessionAttemptWindow),
		wolLimiter:                      newAttemptLimiter(wolAttemptLimit, wolAttemptWindow),
		remoteUpdateLimiter:             newAttemptLimiter(remoteUpdateAttemptLimit, remoteUpdateAttemptWindow),
		passwordResetIPLimiter:          newAttemptLimiter(passwordResetIPAttemptLimit, passwordResetIPWindow),
		passwordResetAccountLimiter:     newAttemptLimiter(passwordResetAcctLimit, passwordResetAcctWindow),
		passwordResetConfirmIPLimiter:   newAttemptLimiter(passwordResetConfirmIPLimit, passwordResetConfirmWindow),
		passwordResetConfirmAcctLimiter: newAttemptLimiter(passwordResetConfirmAcctLimit, passwordResetConfirmWindow),
		emailCodeIPDailyLimiter:         newAttemptLimiter(emailCodeIPDailyLimit, emailCodeDailyWindow),
		emailCodeGlobalHourlyLimiter:    newAttemptLimiter(emailCodeGlobalHourlyLimit, emailCodeGlobalHourlyWindow),
		registerConfirmAcctLimiter:      newAttemptLimiter(passwordResetConfirmAcctLimit, passwordResetConfirmWindow),
		changePasswordLimiter:           newAttemptLimiter(changePasswordAttemptLimit, changePasswordAttemptWindow),
		trustedProxies:                  parseTrustedProxyPrefixes(cfg.TrustedProxies, logger),
		cfProxies:                       buildCloudflareProxyPrefixes(cfg.TrustCloudflareProxy),
	}
	if cfg.SMTPConfigured() {
		sender, err := mailer.NewSMTPSender(mailer.SMTPConfig{
			Host:               cfg.SMTPHost,
			Port:               cfg.SMTPPort,
			Username:           cfg.SMTPUsername,
			Password:           cfg.SMTPPassword,
			From:               cfg.SMTPFrom,
			Timeout:            cfg.SMTPTimeout,
			InsecureSkipVerify: cfg.SMTPInsecureSkipVerify,
		})
		if err != nil {
			logger.Error("invalid SMTP configuration; password reset email disabled", "err", err)
		} else {
			s.mailer = sender
			logger.Info("outbound SMTP mailer enabled", "host", cfg.SMTPHost, "port", cfg.SMTPPort)
		}
	}
	s.startPruneLoop()
	return s
}

func (s *Server) startPruneLoop() {
	if s.store == nil {
		return
	}
	s.wsWG.Add(1)
	go func() {
		defer s.wsWG.Done()
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-s.lifecycleCtx.Done():
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(s.lifecycleCtx, 10*time.Second)
				n, err := s.store.PruneExpired(ctx, time.Now().UTC())
				cancel()
				if err != nil && !errors.Is(err, context.Canceled) && s.log != nil {
					s.log.Warn("prune expired records failed", "err", err)
				} else if n > 0 && s.log != nil {
					s.log.Info("pruned expired records", "rows", n)
				}
			}
		}
	}()
}

func (s *Server) Close() {
	if s == nil {
		return
	}
	s.shutdownMu.Lock()
	s.closing = true
	s.shutdownMu.Unlock()
	s.lifecycleCancel()
	s.hub.closeAll()
	s.wsWG.Wait()
}

func (s *Server) spawnBackground(fn func()) {
	s.shutdownMu.Lock()
	if s.closing {
		s.shutdownMu.Unlock()
		return
	}
	s.wsWG.Add(1)
	s.shutdownMu.Unlock()
	go func() {
		defer s.wsWG.Done()
		fn()
	}()
}

func (s *Server) stunOnlyURLs() []string {
	out := make([]string, len(s.cfg.STUNURLs))
	copy(out, s.cfg.STUNURLs)
	return out
}

func clampTTL(ttl time.Duration, expiresAt time.Time, now time.Time) time.Duration {
	remaining := expiresAt.Sub(now)
	if remaining <= 0 {
		return 0
	}
	if ttl > remaining {
		return remaining
	}
	return ttl
}

func (s *Server) iceURLs() []string {
	out := make([]string, 0, len(s.cfg.STUNURLs)+len(s.cfg.TURNURLs))
	out = append(out, s.cfg.STUNURLs...)
	out = append(out, s.cfg.TURNURLs...)
	return out
}

func (s *Server) turnNodes() []iceTURNNode {
	if len(s.cfg.TURNURLs) == 0 {
		return nil
	}
	indexByHost := make(map[string]int, len(s.cfg.TURNURLs))
	nodes := make([]iceTURNNode, 0, len(s.cfg.TURNURLs))
	for _, raw := range s.cfg.TURNURLs {
		host := extractTURNURLHost(raw)
		if host == "" {
			continue
		}
		if idx, ok := indexByHost[host]; ok {
			nodes[idx].URLs = append(nodes[idx].URLs, raw)
			continue
		}
		indexByHost[host] = len(nodes)
		nodes = append(nodes, iceTURNNode{
			Host:    host,
			Label:   s.cfg.TURNLabels[host],
			URLs:    []string{raw},
			MaxKbps: s.cfg.TURNMaxKbps[host],
		})
	}
	if len(nodes) == 0 {
		return nil
	}
	return nodes
}

func extractTURNURLHost(raw string) string {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	var rest string
	switch {
	case strings.HasPrefix(lower, "turns:"):
		rest = trimmed[len("turns:"):]
	case strings.HasPrefix(lower, "turn:"):
		rest = trimmed[len("turn:"):]
	default:
		return ""
	}
	hostPort, _, _ := strings.Cut(rest, "?")
	hostPort = strings.TrimSpace(hostPort)
	if hostPort == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(hostPort); err == nil {
		return strings.ToLower(strings.TrimSpace(strings.Trim(host, "[]")))
	}
	clean := strings.ToLower(strings.TrimSpace(strings.Trim(hostPort, "[]")))
	if strings.ContainsAny(clean, "/?#@") {
		return ""
	}
	return clean
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/v1/auth/capabilities", s.handleAuthCapabilities)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/register/request-code", s.handleRegisterRequestCode)
	mux.HandleFunc("POST /api/v1/auth/register", s.handleRegister)
	mux.HandleFunc("POST /api/v1/auth/refresh", s.handleRefresh)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("POST /api/v1/auth/password-reset/request", s.handlePasswordResetRequest)
	mux.HandleFunc("POST /api/v1/auth/password-reset/confirm", s.handlePasswordResetConfirm)
	mux.Handle("POST /api/v1/auth/change-password", s.requireUser(http.HandlerFunc(s.handleChangePassword)))
	mux.Handle("POST /api/v1/auth/agent-session", s.requireUser(http.HandlerFunc(s.handleAgentSession)))
	mux.HandleFunc("POST /api/v1/auth/qr/start", s.handleQRAuthStart)
	mux.HandleFunc("POST /api/v1/auth/qr/{id}/poll", s.handleQRAuthPoll)
	mux.Handle("POST /api/v1/auth/qr/{id}/approve", s.requireUser(http.HandlerFunc(s.handleQRAuthApprove)))
	mux.Handle("POST /api/v1/guest/codes", s.requireUser(http.HandlerFunc(s.handleGuestCode)))
	mux.HandleFunc("POST /api/v1/guest/join", s.handleGuestJoin)
	mux.Handle("GET /api/v1/guest/ice", s.requireGuest(http.HandlerFunc(s.handleGuestICE)))
	mux.Handle("GET /ws/guest", s.requireGuest(http.HandlerFunc(s.handleGuestWebSocket)))
	mux.HandleFunc("POST /api/v1/share/register", s.handleShareRegister)
	mux.Handle("POST /api/v1/share/codes", s.requireShare(http.HandlerFunc(s.handleShareCode)))
	mux.Handle("GET /api/v1/share/grants", s.requireShare(http.HandlerFunc(s.handleListShareIncomingGrants)))
	mux.Handle("DELETE /api/v1/share/grants/{id}", s.requireShare(http.HandlerFunc(s.handleRevokeShareGrant)))
	mux.Handle("GET /api/v1/share/ice", s.requireShare(http.HandlerFunc(s.handleShareICE)))
	mux.Handle("GET /ws/share", s.requireShare(http.HandlerFunc(s.handleShareWebSocket)))
	mux.Handle("GET /api/v1/me", s.requireUser(http.HandlerFunc(s.handleMe)))
	mux.Handle("GET /api/v1/account/preferences", s.requireUser(http.HandlerFunc(s.handleGetPreferences)))
	mux.Handle("PUT /api/v1/account/preferences", s.requireUser(http.HandlerFunc(s.handleUpdatePreferences)))
	mux.Handle("GET /api/v1/devices", s.requireUser(http.HandlerFunc(s.handleListDevices)))
	mux.Handle("POST /api/v1/devices", s.requireUser(http.HandlerFunc(s.handleCreateDevice)))
	mux.Handle("POST /api/v1/devices/external", s.requireUser(http.HandlerFunc(s.handleAddExternalDevice)))
	mux.Handle("POST /api/v1/grants/request", s.requireUser(http.HandlerFunc(s.handleCreateGrantRequest)))
	mux.Handle("GET /api/v1/grants/request/{id}", s.requireUser(http.HandlerFunc(s.handleGetGrantRequest)))
	mux.Handle("GET /api/v1/grants/incoming", s.requireUser(http.HandlerFunc(s.handleListIncomingGrants)))
	mux.Handle("DELETE /api/v1/grants/{id}", s.requireUser(http.HandlerFunc(s.handleRevokeGrant)))
	mux.Handle("GET /api/v1/devices/{id}", s.requireUser(http.HandlerFunc(s.handleGetDevice)))
	mux.Handle("PATCH /api/v1/devices/{id}", s.requireUser(http.HandlerFunc(s.handleUpdateDevice)))
	mux.Handle("DELETE /api/v1/devices/{id}", s.requireUser(http.HandlerFunc(s.handleDeleteDevice)))
	mux.Handle("POST /api/v1/devices/{id}/wake", s.requireUser(http.HandlerFunc(s.handleWakeDevice)))
	mux.Handle("POST /api/v1/devices/update-all", s.requireUser(http.HandlerFunc(s.handleUpdateAllDevices)))
	mux.Handle("POST /api/v1/devices/{id}/update", s.requireUser(http.HandlerFunc(s.handleUpdateDeviceRemote)))
	mux.Handle("GET /api/v1/ice", s.requireUser(http.HandlerFunc(s.handleICE)))
	mux.Handle("GET /api/v1/ice/custom", s.requireUser(http.HandlerFunc(s.handleGetCustomICE)))
	mux.Handle("PUT /api/v1/ice/custom", s.requireUser(http.HandlerFunc(s.handleUpdateCustomICE)))
	mux.Handle("DELETE /api/v1/ice/custom", s.requireUser(http.HandlerFunc(s.handleDeleteCustomICE)))
	mux.Handle("GET /ws", s.requireUser(http.HandlerFunc(s.handleWebSocket)))
	return withSecurityHeadersForTLS(mux, s.cfg.TLSConfigured())
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"service": "deskpeer-server",
		"version": Version,
	})
}

func (s *Server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r.Header.Get("Authorization"))
		if token == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
			return
		}
		user, err := s.store.LookupAuthToken(r.Context(), token, store.TokenAccess)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}
		ctx := context.WithValue(r.Context(), userContextKey{}, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func userFromContext(ctx context.Context) (store.User, bool) {
	user, ok := ctx.Value(userContextKey{}).(store.User)
	return user, ok
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	var body errorBody
	body.Error.Code = code
	body.Error.Message = message
	writeJSON(w, status, body)
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return withSecurityHeadersForTLS(next, false)
}

func withSecurityHeadersForTLS(next http.Handler, tlsConfigured bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		if r.TLS != nil || tlsConfigured {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func rateLimitIP(r *http.Request) string {
	return rateLimitKeyForHost(clientIP(r))
}

func rateLimitKeyForHost(host string) string {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	if addr.Is6() && !addr.Is4In6() {
		prefix, err := addr.Prefix(64)
		if err == nil {
			return prefix.Masked().String()
		}
	}
	return addr.Unmap().String()
}

func (s *Server) audit(r *http.Request, userID, deviceID, kind, metadata string) {
	if err := s.store.AddAudit(r.Context(), userID, deviceID, kind, s.clientIP(r), metadata); err != nil {
		s.log.Warn("audit write failed", "kind", kind, "err", err)
	}
}

func (s *Server) tokenResponse(ctx context.Context, user store.User) (map[string]any, error) {
	access, _, err := s.store.CreateAuthToken(ctx, user.ID, store.TokenAccess, s.cfg.AccessTTL)
	if err != nil {
		return nil, err
	}
	refresh, _, err := s.store.CreateAuthToken(ctx, user.ID, store.TokenRefresh, s.cfg.RefreshTTL)
	if err != nil {
		return nil, err
	}
	resp := map[string]any{
		"access_token":  access,
		"refresh_token": refresh,
		"token_type":    "Bearer",
		"expires_in":    int64(s.cfg.AccessTTL.Seconds()),
		"user":          publicUser(user),
	}
	if prefs, err := s.store.GetUserPreferences(ctx, user.ID); err == nil {
		resp["preferences"] = prefs
	}
	return resp, nil
}

func publicUser(user store.User) map[string]any {
	return map[string]any{
		"id":         user.ID,
		"email":      user.Email,
		"role":       user.Role,
		"created_at": user.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func isNotFound(err error) bool {
	return errors.Is(err, store.ErrNotFound)
}
